package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sirkula/api/internal/shared"
	"strings"
	"testing"

	dbfiles "sirkula/api/db"
	"sirkula/api/internal/db"
)

// Regresi temuan uji peramban: tagihan draft, kartu stok, nomor dokumen, struk kasir.
func TestFixFlowPurchasing(t *testing.T) {
	env := setupEnterpriseEnv(t, "fixflowpurch", 54392)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, role string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "FixFlowPass123!", []string{role}, []string{"branch-jkt"})
	}
	fin := user("ff.fin", "role-finance")
	buyer := user("ff.buyer", "role-pembelian")
	gudang := user("ff.gudang", "role-gudang")
	kasir := user("ff.kasir", "role-kasir")

	const br, wh = "branch-jkt", "wh-jkt-utama"
	today := shared.TodayDate(shared.DefaultTimezone)
	head := func(extra map[string]any) map[string]any {
		m := map[string]any{"branchId": br, "docDate": today, "postingDate": today}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	post := func(base string, d map[string]any, c *http.Cookie) map[string]any {
		t.Helper()
		return testPost(t, env, base+"/"+d["id"].(string)+"/post", map[string]any{"version": testInt(t, d, "version")}, c)
	}
	prefix := func(d map[string]any, want string) {
		t.Helper()
		if n, _ := d["number"].(string); !strings.HasPrefix(n, want+"-JKT-") {
			t.Errorf("nomor dokumen: mau awalan %s, dapat %q", want, n)
		}
	}
	money := func(d map[string]any, paid, outstanding string) {
		t.Helper()
		if d["paidAmount"] != paid || d["outstandingAmount"] != outstanding {
			t.Errorf("tagihan %v: mau dibayar %s sisa %s, dapat %v / %v", d["status"], paid, outstanding, d["paidAmount"], d["outstandingAmount"])
		}
	}

	vendor := testPostCreated(t, env, "/api/parties", map[string]any{"code": "FF-V", "name": "Pemasok Alur", "isSupplier": true}, admin)["id"].(string)
	item := testPostCreated(t, env, "/api/items", map[string]any{"sku": "FF-1", "name": "Barang Alur", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)

	po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{"vendorId": vendor, "warehouseId": wh,
		"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "12000"}}}), buyer)
	po = post("/api/purchase-orders", po, buyer)
	prefix(po, "PO")
	poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)

	gr := testPostCreated(t, env, "/api/goods-receipts", head(map[string]any{"vendorId": vendor, "poId": po["id"], "warehouseId": wh,
		"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "10"}}}), gudang)
	gr = post("/api/goods-receipts", gr, gudang)

	// Daftar harus membawa status turunan yang sama dengan halaman rincian.
	listed := func(url, id, field, want string) {
		t.Helper()
		rec := doCoreReq(t, env.router, http.MethodGet, url, nil, admin, nil)
		var body struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %d %s", url, rec.Code, rec.Body.String())
		}
		for _, d := range body.Data {
			if d["id"] == id {
				if d[field] != want {
					t.Errorf("%s: %s mau %q, dapat %v", url, field, want, d[field])
				}
				return
			}
		}
		t.Errorf("%s: dokumen %s tidak ada di daftar", url, id)
	}
	listed("/api/purchase-orders", po["id"].(string), "receiveStatus", "penuh")
	listed("/api/purchase-orders", po["id"].(string), "billStatus", "belum")
	listed("/api/goods-receipts", gr["id"].(string), "billStatus", "belum")
	prefix(gr, "GR")

	t.Run("TagihanDraftBelumDibayar", func(t *testing.T) {
		bill := testPostCreated(t, env, "/api/vendor-bills", head(map[string]any{"vendorId": vendor, "vendorBillNo": "FF-INV-1", "poId": po["id"],
			"lines": []map[string]any{{"itemId": item, "poLineId": poLine, "uomId": "uom-pcs", "qty": "10", "unitPrice": "12000"}}}), fin)
		money(bill, "0.00", "120000.00")
		bill = post("/api/vendor-bills", bill, fin)
		prefix(bill, "VB")
		money(bill, "0.00", "120000.00")
		listed("/api/vendor-bills", bill["id"].(string), "outstandingAmount", "120000.00")
		listed("/api/vendor-bills", bill["id"].(string), "paymentStatus", "belum")
		bill = testPost(t, env, "/api/vendor-bills/"+bill["id"].(string)+"/cancel", map[string]any{"version": testInt(t, bill, "version"), "reason": "uji"}, fin)
		money(bill, "0.00", "0.00")
	})

	t.Run("KartuStokMenampilkanDokumen", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/card?itemId="+item, nil, gudang, nil)
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Data) == 0 {
			t.Fatalf("kartu stok: %d %s", rec.Code, rec.Body.String())
		}
		row := out.Data[0]
		if row["docNumber"] != gr["number"] || row["itemSku"] != "FF-1" || row["warehouseCode"] == nil || row["warehouseCode"] == "" {
			t.Errorf("baris kartu stok: mau dokumen %v, dapat %v", gr["number"], row)
		}
	})

	t.Run("AwalanCounterLamaDiganti", func(t *testing.T) {
		var bad int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM doc_counter WHERE prefix IN ('PURCHASE_ORDER', 'GOODS_RECEIPT', 'VENDOR_BILL')`).Scan(&bad); err != nil {
			t.Fatal(err)
		}
		if bad != 0 {
			t.Errorf("masih ada %d counter berawalan nama tipe", bad)
		}
	})

	t.Run("MigrasiAwalanCounter", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `INSERT INTO doc_counter (id, doc_type, branch_id, period, prefix, next_seq, padding, format)
			VALUES ('ctr-lama', 'PAYMENT', $1, '2501', 'PAYMENT', 7, 4, '{PREFIX}-{SERIES}-{PERIOD}-{SEQ}')`, br); err != nil {
			t.Fatal(err)
		}
		raw, err := dbfiles.MigrationsFS.ReadFile("migrations/0005_document_prefix_migration.sql")
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		if _, err := pool.Exec(ctx, up); err != nil {
			t.Fatal(err)
		}
		var got string
		var seq int
		if err := pool.QueryRow(ctx, `SELECT prefix, next_seq FROM doc_counter WHERE id = 'ctr-lama'`).Scan(&got, &seq); err != nil {
			t.Fatal(err)
		}
		if got != "PAY" || seq != 7 {
			t.Errorf("counter lama: mau PAY/7, dapat %s/%d", got, seq)
		}
	})

	t.Run("StrukKasirBerbahasaIndonesia", func(t *testing.T) {
		var cash string
		if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type='cash' AND NOT is_group ORDER BY code LIMIT 1`).Scan(&cash); err != nil {
			t.Fatal(err)
		}
		session := testPostCreated(t, env, "/api/pos/sessions", map[string]any{"branchId": br, "warehouseId": wh, "cashAccountId": cash, "openingFloat": "0.00"}, kasir)
		sale := testPostCreated(t, env, "/api/pos/sales", head(map[string]any{"sessionId": session["id"], "warehouseId": wh,
			"lines":    []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "1", "unitPrice": "12000"}},
			"payments": []map[string]any{{"method": "cash", "amount": "15000.00"}}}), kasir)
		posted := doCoreReq(t, env.router, http.MethodPost, "/api/pos/sales/"+sale["id"].(string)+"/post", map[string]any{"version": testInt(t, sale, "version")}, kasir,
			map[string]string{"Idempotency-Key": "ff-pos-post"})
		if posted.Code != http.StatusOK {
			t.Fatalf("posting struk: %d %s", posted.Code, posted.Body.String())
		}
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/pos/sales/"+sale["id"].(string)+"/receipt", nil, kasir, nil)
		body := rec.Body.String()
		for _, want := range []string{"1 PCS x 12.000<", "Bayar (Tunai)", ">15.000<", "Kembali</td><td class=\"r\">3.000<", "Jenis: Penjualan"} {
			if !strings.Contains(body, want) {
				t.Errorf("struk tidak memuat %q: %s", want, body)
			}
		}
	})
}
