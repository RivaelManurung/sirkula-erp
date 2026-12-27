package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sirkula/api/internal/shared"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Regresi alur penjualan: persen diskon menentukan nominal, diskon dokumen di faktur,
// dan daftar sales untuk pengguna tanpa hak admin.
func TestFixFlowSales(t *testing.T) {
	env := setupEnterpriseEnv(t, "fixflowsales", 54391)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	ctx := context.Background()
	db, err := pgx.Connect(ctx, env.migConn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)

	mgr := testCreateUser(t, env, admin, "Mgr Flow", "flow-mgr@sirkula.local", "PassAman123!", []string{"role-manajer_penjualan"}, []string{"branch-jkt"})
	finance := testCreateUser(t, env, admin, "Fin Flow", "flow-fin@sirkula.local", "PassAman123!", []string{"role-finance"}, []string{"branch-jkt"})
	sales := testCreateUser(t, env, admin, "Sales Flow", "flow-sales@sirkula.local", "PassAman123!", []string{"role-sales"}, []string{"branch-jkt"})
	kasir := testCreateUser(t, env, admin, "Kasir Flow", "flow-kasir@sirkula.local", "PassAman123!", []string{"role-kasir"}, []string{"branch-jkt"})
	testCreateUser(t, env, admin, "Orang SBY", "flow-sby@sirkula.local", "PassAman123!", []string{"role-sales"}, []string{"branch-sby"})

	if _, err := db.Exec(ctx, `update sales_setting set require_so_before_invoice=false, require_delivery_before_invoice=false`); err != nil {
		t.Fatal(err)
	}
	id := func(d map[string]any) string { return d["id"].(string) }
	item := id(testPostCreated(t, env, "/api/items", map[string]any{"sku": "FL-SVC", "name": "FL-SVC", "itemType": "service", "baseUomId": "uom-pcs"}, admin))
	cust := id(testPostCreated(t, env, "/api/parties", map[string]any{"code": "FL-C", "name": "FL-C", "isCustomer": true}, admin))
	today := shared.TodayDate(shared.DefaultTimezone)

	body := func(qty, pct, amt, docPct, docAmt, tax string) map[string]any {
		return map[string]any{"branchId": "branch-jkt", "customerId": cust, "docDate": today, "postingDate": today,
			"docDiscountPercent": docPct, "docDiscountAmount": docAmt,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": qty, "unitPrice": "12000.00",
				"discountPercent": pct, "discountAmount": amt, "taxCodeId": tax}}}
	}
	send := func(t *testing.T, method, path string, b any, c *http.Cookie, want int) map[string]any {
		t.Helper()
		rec := doCoreReq(t, env.router, method, path, b, c, nil)
		return mustDataMap(t, rec, want)
	}
	amounts := func(t *testing.T, d map[string]any, line, doc, grand string) {
		t.Helper()
		ln := d["lines"].([]any)[0].(map[string]any)
		if ln["discountAmount"] != line || d["docDiscountAmount"] != doc || d["grandTotal"] != grand {
			t.Errorf("diskon baris=%v dokumen=%v total=%v; want %s %s %s", ln["discountAmount"], d["docDiscountAmount"], d["grandTotal"], line, doc, grand)
		}
	}

	for name, c := range map[string]struct {
		path  string
		actor *http.Cookie
	}{"SO": {"/api/sales-orders", mgr}, "Penawaran": {"/api/quotations", mgr}, "Faktur": {"/api/sales-invoices", finance}} {
		t.Run("PersenMenentukanNominal"+name, func(t *testing.T) {
			d := send(t, http.MethodPost, c.path, body("10", "5", "", "2", "", ""), c.actor, http.StatusCreated)
			amounts(t, d, "6000.00", "2280.00", "111720.00")
			// Layar mengirim balik nominal tersimpan bersama persennya.
			b := body("20", "5", "6000.00", "2", "2280.00", "")
			b["version"] = d["version"]
			d = send(t, http.MethodPut, c.path+"/"+id(d), b, c.actor, http.StatusOK)
			amounts(t, d, "12000.00", "4560.00", "223440.00")
			// Nominal tanpa persen tetap dipakai.
			b = body("20", "0", "1000.00", "", "500.00", "")
			b["version"] = d["version"]
			d = send(t, http.MethodPut, c.path+"/"+id(d), b, c.actor, http.StatusOK)
			amounts(t, d, "1000.00", "500.00", "238500.00")
		})
	}

	t.Run("RevisiBarisMenghitungUlangDiskonDokumen", func(t *testing.T) {
		d := send(t, http.MethodPost, "/api/sales-orders", body("10", "0", "", "2", "", ""), mgr, http.StatusCreated)
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/sales-orders/"+id(d)+"/post", map[string]any{"version": d["version"]}, mgr, map[string]string{"Idempotency-Key": "flow-rev"})
		d = mustDataMap(t, rec, http.StatusOK)
		line := body("20", "0", "", "", "", "")["lines"]
		d = send(t, http.MethodPost, "/api/sales-orders/"+id(d)+"/revise-lines", map[string]any{"version": d["version"], "reason": "uji", "lines": line}, mgr, http.StatusOK)
		if d["docDiscountAmount"] != "4800.00" || d["grandTotal"] != "235200.00" {
			t.Errorf("dokumen=%v total=%v; want 4800.00 235200.00", d["docDiscountAmount"], d["grandTotal"])
		}
	})

	t.Run("PajakFakturSetelahDiskonDokumenSamaDenganPesanan", func(t *testing.T) {
		b := body("10", "0", "", "2", "", "tax-ppn-umum")
		so := send(t, http.MethodPost, "/api/sales-orders", b, mgr, http.StatusCreated)
		inv := send(t, http.MethodPost, "/api/sales-invoices", b, finance, http.StatusCreated)
		for _, key := range []string{"docDiscountAmount", "taxTotal", "grandTotal"} {
			if so[key] != inv[key] {
				t.Errorf("%s: pesanan %v faktur %v", key, so[key], inv[key])
			}
		}
	})

	t.Run("DaftarSales", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/salespeople", nil, sales, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("salespeople: %d %s", rec.Code, rec.Body.String())
		}
		var names []string
		var list struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		for _, row := range list.Data {
			if len(row) != 2 || row["id"] == "" {
				t.Errorf("hanya id dan name: %v", row)
			}
			names = append(names, row["name"].(string))
		}
		sort.Strings(names)
		got := strings.Join(names, ",")
		if !strings.Contains(got, "Mgr Flow") || !strings.Contains(got, "Sales Flow") || strings.Contains(got, "Orang SBY") {
			t.Errorf("daftar harus dibatasi cabang: %s", got)
		}
		if rec := doCoreReq(t, env.router, http.MethodGet, "/api/salespeople", nil, kasir, nil); rec.Code != http.StatusForbidden {
			t.Errorf("kasir: want 403 got %d %s", rec.Code, rec.Body.String())
		}
	})

	// Harga sudah termasuk pajak: pajak tidak boleh ditambahkan lagi di faktur.
	t.Run("FakturHargaTermasukPajak", func(t *testing.T) {
		for _, q := range []string{
			`insert into tax_code (id, code, name, treatment, price_inclusive, account_id)
				select 'tax-fx-incl', 'FX-INCL', 'PPN termasuk', treatment, true, account_id from tax_code where code='PPN_UMUM'`,
			`insert into tax_rate (id, tax_code_id, rate_percent, dpp_numerator, dpp_denominator, effective_from)
				values ('rate-fx-incl', 'tax-fx-incl', 11, 1, 1, date '2020-01-01')`,
		} {
			if _, err := db.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		call := func(path string, b any, want int) map[string]any {
			return send(t, http.MethodPost, path, b, finance, want)
		}
		// Periode bisa sudah ada dari seed; bentrok tidak masalah.
		doCoreReq(t, env.router, http.MethodPost, "/api/periods", map[string]any{"code": "FL", "name": "FL",
			"startDate": today[:8] + "01", "endDate": today}, admin, nil)
		b := body("1", "", "", "", "", "tax-fx-incl")
		b["lines"].([]map[string]any)[0]["unitPrice"] = "111000.00"
		d := call("/api/sales-invoices", b, http.StatusCreated)
		if d["grandTotal"] != "111000.00" || d["taxTotal"] != "11000.00" {
			t.Fatalf("total=%v pajak=%v; want 111000.00 11000.00", d["grandTotal"], d["taxTotal"])
		}
		call("/api/sales-invoices/"+id(d)+"/post", map[string]any{"version": d["version"]}, http.StatusOK)
		var got string
		if err := db.QueryRow(ctx, `select string_agg((l.debit)::numeric(20,2)::text || '/' || (l.credit)::numeric(20,2)::text, ' ' order by l.debit desc, l.credit desc)
			from journal_line l join journal_entry e on e.id=l.entry_id where e.source_type='sales_invoice' and e.source_id=$1`, id(d)).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := "111000.00/0.00 0.00/100000.00 0.00/11000.00"; got != want {
			t.Errorf("jurnal: want %s got %s", want, got)
		}

		// Nota kredit memakai aturan yang sama.
		cn := call("/api/credit-notes", map[string]any{"branchId": "branch-jkt", "customerId": cust, "salesInvoiceId": id(d), "reason": "uji",
			"docDate": today, "postingDate": today, "direction": "credit", "kind": "price_adjustment",
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "1", "unitPrice": "111000.00", "taxCodeId": "tax-fx-incl"}}}, http.StatusCreated)
		if cn["grandTotal"] != "111000.00" || cn["taxTotal"] != "11000.00" {
			t.Fatalf("nota kredit total=%v pajak=%v; want 111000.00 11000.00", cn["grandTotal"], cn["taxTotal"])
		}
		call("/api/credit-notes/"+id(cn)+"/post", map[string]any{"version": cn["version"]}, http.StatusOK)
		if err := db.QueryRow(ctx, `select string_agg((l.debit)::numeric(20,2)::text || '/' || (l.credit)::numeric(20,2)::text, ' ' order by l.debit desc, l.credit desc)
			from journal_line l join journal_entry e on e.id=l.entry_id where e.source_type='credit_note' and e.source_id=$1`, id(cn)).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := "100000.00/0.00 11000.00/0.00 0.00/111000.00"; got != want {
			t.Errorf("jurnal nota kredit: want %s got %s", want, got)
		}
	})
}
