package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Regresi bug penjualan dan POS: penerimaan, piutang, tagih/retur melebihi kirim,
// batal retur, void POS, persetujuan, dan filter cabang.
func TestFixSales(t *testing.T) {
	env := setupEnterpriseEnv(t, "fixsales", 54380)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	ctx := context.Background()
	db, err := pgx.Connect(ctx, env.migConn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)

	users := []*http.Cookie{admin}
	for i, role := range []string{"role-gudang", "role-pembelian", "role-finance", "role-pemilik", "role-manajer_penjualan", "role-sales", "role-kasir"} {
		users = append(users, testCreateUser(t, env, admin, "u"+role, "fx"+string(rune('a'+i))+"@sirkula.local", "PassAman123!", []string{role}, []string{"branch-jkt", "branch-sby"}))
	}
	sbyOnly := testCreateUser(t, env, admin, "Mgr SBY", "fx-sby@sirkula.local", "PassAman123!", []string{"role-manajer_penjualan", "role-gudang"}, []string{"branch-sby"})

	const P = http.MethodPost
	now := time.Now().UTC()
	today := now.Format("2006-01-02")
	br, wh := "branch-jkt", "wh-jkt-utama"

	// call memakai peran pertama yang tidak ditolak 403.
	call := func(method, path string, body any) (int, string, map[string]any) {
		rec := doCoreReq(t, env.router, method, path, body, users[0], nil)
		for _, c := range users[1:] {
			if rec.Code != http.StatusForbidden {
				break
			}
			rec = doCoreReq(t, env.router, method, path, body, c, nil)
		}
		if rec.Code >= 300 {
			return rec.Code, rec.Body.String(), nil
		}
		return rec.Code, rec.Body.String(), mustDataMap(t, rec, rec.Code)
	}
	ok := func(t *testing.T, path string, body any) map[string]any {
		t.Helper()
		code, s, data := call(P, path, body)
		if code >= 300 {
			t.Fatalf("POST %s: %d %s", path, code, s)
		}
		return data
	}
	refused := func(t *testing.T, path string, body any) {
		t.Helper()
		if code, s, _ := call(P, path, body); code != http.StatusConflict && code != http.StatusBadRequest {
			t.Fatalf("POST %s: harus ditolak, dapat %d %s", path, code, s)
		}
	}
	ver := func(t *testing.T, d map[string]any) map[string]any {
		return map[string]any{"version": testInt(t, d, "version"), "reason": "uji"}
	}
	verOf := func(t *testing.T, table string, id any) map[string]any {
		t.Helper()
		var v int
		if err := db.QueryRow(ctx, `select version from `+table+` where id=$1`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return map[string]any{"version": v, "reason": "uji"}
	}
	id := func(d map[string]any) string { return d["id"].(string) }
	post := func(t *testing.T, base string, d map[string]any) map[string]any {
		t.Helper()
		return ok(t, base+"/"+id(d)+"/post", ver(t, d))
	}
	eq := func(t *testing.T, label, want, q string, args ...any) {
		t.Helper()
		var got string
		if err := db.QueryRow(ctx, q, args...).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: want %s got %s", label, want, got)
		}
	}
	const oiQ = `select coalesce(sum(amount),0)::numeric(20,2)::text from open_item_entry where target_type=$1 and target_id=$2`
	const stockGapQ = `select ((select coalesce(sum(value_delta),0) from stock_ledger) -
		(select coalesce(sum(l.debit-l.credit),0) from journal_line l join account a on a.id=l.account_id where a.account_type in ('stock','stock_transit')))::numeric(20,2)::text`

	// Periode bulan ini bisa sudah ada dari seed; bentrok tidak masalah.
	call(P, "/api/periods", map[string]any{"code": "FX", "name": "FX", "startDate": now.Format("2006-01") + "-01",
		"endDate": time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")})

	var bank, cashAcc, expAcc string
	for q, dst := range map[string]*string{
		`select id from bank_account where branch_id='branch-jkt' limit 1`:                           &bank,
		`select id from account where account_type='cash' and not is_group order by code limit 1`:    &cashAcc,
		`select id from account where account_type='expense' and not is_group order by code limit 1`: &expAcc,
	} {
		if err := db.QueryRow(ctx, q).Scan(dst); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	item := func(sku, typ string) string {
		return id(testPostCreated(t, env, "/api/items", map[string]any{"sku": sku, "name": sku, "itemType": typ, "baseUomId": "uom-pcs"}, admin))
	}
	party := func(code string, extra string) string {
		return id(testPostCreated(t, env, "/api/parties", map[string]any{"code": code, "name": code, extra: true}, admin))
	}
	svc := item("FX-SVC", "service")
	cust, other := party("FX-C", "isCustomer"), party("FX-C2", "isCustomer")
	// Satu pihak yang sekaligus pelanggan dan pemasok untuk kompensasi.
	both := id(testPostCreated(t, env, "/api/parties", map[string]any{"code": "FX-B", "name": "FX-B", "isCustomer": true, "isSupplier": true}, admin))

	doc := func(t *testing.T, path string, extra map[string]any) map[string]any {
		t.Helper()
		body := map[string]any{"branchId": br, "customerId": cust, "docDate": today, "postingDate": today}
		for k, v := range extra {
			body[k] = v
		}
		return ok(t, path, body)
	}
	svcLines := []map[string]any{{"itemId": svc, "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000000.00"}}
	invoice := func(t *testing.T, party string) string {
		t.Helper()
		return id(post(t, "/api/sales-invoices", doc(t, "/api/sales-invoices", map[string]any{"customerId": party, "lines": svcLines})))
	}
	receiptBody := func(amount string, allocs []map[string]any) map[string]any {
		return map[string]any{"branchId": br, "customerId": cust, "kind": "receipt", "bankAccountId": bank,
			"docDate": today, "postingDate": today, "amount": amount, "allocations": allocs}
	}
	receipt := func(t *testing.T, amount string, allocs []map[string]any) map[string]any {
		t.Helper()
		return post(t, "/api/customer-receipts", ok(t, "/api/customer-receipts", receiptBody(amount, allocs)))
	}
	alloc := func(inv, amount string) map[string]any { return map[string]any{"invoiceId": inv, "amount": amount} }
	allocate := func(t *testing.T, r map[string]any, inv, amount string) {
		t.Helper()
		body := verOf(t, "customer_receipt", r["id"])
		body["allocations"] = []map[string]any{alloc(inv, amount)}
		ok(t, "/api/customer-receipts/"+id(r)+"/allocate", body)
	}
	release := func(t *testing.T, receiptID, inv string) {
		t.Helper()
		var a string
		if err := db.QueryRow(ctx, `select id from customer_receipt_allocation where receipt_id=$1 and invoice_id=$2 and status='aktif'`, receiptID, inv).Scan(&a); err != nil {
			t.Fatal(err)
		}
		ok(t, "/api/customer-receipt-allocations/"+a+"/release", map[string]any{"reason": "uji"})
	}
	cancelReceipt := func(t *testing.T, r map[string]any) {
		t.Helper()
		ok(t, "/api/customer-receipts/"+id(r)+"/cancel", verOf(t, "customer_receipt", r["id"]))
	}

	t.Run("BatalPenerimaanSetelahLepas", func(t *testing.T) {
		i1 := invoice(t, cust)
		r := receipt(t, "1000000.00", []map[string]any{alloc(i1, "1000000.00")})
		release(t, id(r), i1)
		cancelReceipt(t, r)
		eq(t, "sisa faktur", "1000000.00", oiQ, "sales_invoice", i1)
		eq(t, "uang muka", "0.00", oiQ, "customer_receipt", id(r))
		testInvariantsOK(t, env, admin)
	})

	t.Run("UangMukaBerulang", func(t *testing.T) {
		i2, i3 := invoice(t, cust), invoice(t, cust)
		r := receipt(t, "2000000.00", nil)
		allocate(t, r, i2, "1000000.00")
		allocate(t, r, i3, "1000000.00")
		release(t, id(r), i2)
		release(t, id(r), i3)
		allocate(t, r, i2, "1000000.00")
		cancelReceipt(t, r)
		eq(t, "faktur 2", "1000000.00", oiQ, "sales_invoice", i2)
		eq(t, "faktur 3", "1000000.00", oiQ, "sales_invoice", i3)
		eq(t, "uang muka", "0.00", oiQ, "customer_receipt", id(r))
		testInvariantsOK(t, env, admin)
	})

	t.Run("AlokasiGanda", func(t *testing.T) {
		i := invoice(t, cust)
		refused(t, "/api/customer-receipts", receiptBody("2000000.00", []map[string]any{alloc(i, "1000000.00"), alloc(i, "1000000.00")}))
		r := receipt(t, "2000000.00", nil)
		body := ver(t, r)
		body["allocations"] = []map[string]any{alloc(i, "1000000.00"), alloc(i, "1000000.00")}
		refused(t, "/api/customer-receipts/"+id(r)+"/allocate", body)
		eq(t, "sisa faktur", "1000000.00", oiQ, "sales_invoice", i)
	})

	creditNote := func(party, inv, price string) map[string]any {
		return map[string]any{"branchId": br, "customerId": party, "direction": "credit", "kind": "price_adjustment", "salesInvoiceId": inv,
			"docDate": today, "postingDate": today, "reason": "uji", "lines": []map[string]any{{"description": "x", "qty": "1", "unitPrice": price}}}
	}
	t.Run("NotaKredit", func(t *testing.T) {
		i := invoice(t, cust)
		refused(t, "/api/credit-notes", creditNote(other, i, "1000.00"))
		big := ok(t, "/api/credit-notes", creditNote(cust, i, "5000000.00"))
		refused(t, "/api/credit-notes/"+id(big)+"/post", ver(t, big))
		eq(t, "sisa faktur", "1000000.00", oiQ, "sales_invoice", i)

		// Faktur yang sudah lunas: nota kredit menjadi saldo kredit, piutang tidak minus.
		receipt(t, "1000000.00", []map[string]any{alloc(i, "1000000.00")})
		cn := post(t, "/api/credit-notes", ok(t, "/api/credit-notes", creditNote(cust, i, "200000.00")))
		eq(t, "faktur lunas", "0.00", oiQ, "sales_invoice", i)
		eq(t, "saldo kredit", "-200000.00", oiQ, "credit_note", id(cn))
		i2 := invoice(t, cust)
		body := ver(t, cn)
		body["allocations"] = []map[string]any{alloc(i2, "300000.00")}
		refused(t, "/api/credit-notes/"+id(cn)+"/allocate", body)
		body["allocations"] = []map[string]any{alloc(i2, "200000.00")}
		cn = ok(t, "/api/credit-notes/"+id(cn)+"/allocate", body)
		eq(t, "faktur 2", "800000.00", oiQ, "sales_invoice", i2)
		refused(t, "/api/credit-notes/"+id(cn)+"/cancel", ver(t, cn))
		testInvariantsOK(t, env, admin)
	})

	offset := func(party, kind, arID, apID, amount string) map[string]any {
		return ok(t, "/api/ar-ap-offsets", map[string]any{"branchId": br, "partyId": party, "kind": kind, "postingDate": today,
			"arDocId": arID, "apDocId": apID, "amount": amount, "reason": "uji"})
	}
	refuseOffset := func(t *testing.T, d map[string]any) {
		t.Helper()
		refused(t, "/api/ar-ap-offsets/"+id(d)+"/post", ver(t, d))
	}
	cancelInvoiceRefused := func(t *testing.T, inv string) {
		t.Helper()
		refused(t, "/api/sales-invoices/"+inv+"/cancel", verOf(t, "sales_invoice", inv))
	}
	t.Run("KompensasiDanSelisihKecil", func(t *testing.T) {
		i := invoice(t, both)
		bill := post(t, "/api/vendor-bills", ok(t, "/api/vendor-bills", map[string]any{"branchId": br, "docDate": today, "postingDate": today,
			"vendorId": both, "vendorBillNo": "FX1", "lines": []map[string]any{{"itemId": svc, "uomId": "uom-pcs", "qty": "1", "unitPrice": "500000", "accountId": expAcc}}}))
		refuseOffset(t, offset(both, "offset", "", "", "1000.00"))
		refuseOffset(t, offset(both, "offset", i, "", "1000.00"))
		refuseOffset(t, offset(both, "offset", i, id(bill), "600000.00"))
		refuseOffset(t, offset(cust, "offset", i, id(bill), "1000.00"))
		post(t, "/api/ar-ap-offsets", offset(both, "offset", i, id(bill), "400000.00"))
		eq(t, "sisa faktur", "600000.00", oiQ, "sales_invoice", i)
		cancelInvoiceRefused(t, i)

		// Tanpa konfigurasi batas, selisih kecil tidak boleh menghapus piutang.
		j := invoice(t, cust)
		refuseOffset(t, offset(cust, "small_diff", j, "", "1000.00"))
		if _, err := db.Exec(ctx, `insert into app_config (id, category, key, label, value, effective_from)
			values ('cfg-fx-diff','sales','small_diff_max_amount','Batas selisih kecil','"5000"', date '2020-01-01')`); err != nil {
			t.Fatal(err)
		}
		post(t, "/api/ar-ap-offsets", offset(cust, "small_diff", j, "", "1000.00"))
		refuseOffset(t, offset(cust, "small_diff", j, "", "4500.00"))
		eq(t, "sisa faktur selisih", "999000.00", oiQ, "sales_invoice", j)
		cancelInvoiceRefused(t, j)
	})

	open := func(t *testing.T, it, qty, cost string) {
		t.Helper()
		d := ok(t, "/api/stock-openings", map[string]any{"branchId": br, "postingDate": today,
			"lines": []map[string]any{{"itemId": it, "warehouseId": wh, "uomId": "uom-pcs", "qty": qty, "unitCost": cost}}})
		post(t, "/api/stock-openings", d)
	}
	// deliver membuat pesanan lalu surat jalan terposting.
	deliver := func(t *testing.T, it, qty string) (soID, soLine, dnID, dnLine string) {
		t.Helper()
		so := post(t, "/api/sales-orders", doc(t, "/api/sales-orders", map[string]any{
			"lines": []map[string]any{{"itemId": it, "warehouseId": wh, "uomId": "uom-pcs", "qty": qty, "unitPrice": "20000.00"}}}))
		soLine = id(testList(t, so, "lines")[0].(map[string]any))
		dn := post(t, "/api/delivery-notes", doc(t, "/api/delivery-notes", map[string]any{"salesOrderId": so["id"],
			"lines": []map[string]any{{"salesOrderLineId": soLine, "itemId": it, "warehouseId": wh, "uomId": "uom-pcs", "qty": qty}}}))
		return id(so), soLine, id(dn), id(testList(t, dn, "lines")[0].(map[string]any))
	}
	returnBody := func(it, dnID, dnLine string, qtys ...string) map[string]any {
		lines := []map[string]any{}
		for _, q := range qtys {
			lines = append(lines, map[string]any{"deliveryNoteLineId": dnLine, "itemId": it, "uomId": "uom-pcs", "qty": q})
		}
		return map[string]any{"branchId": br, "customerId": cust, "deliveryNoteId": dnID, "warehouseId": wh,
			"docDate": today, "postingDate": today, "reason": "uji", "lines": lines}
	}

	t.Run("TagihMelebihiKirim", func(t *testing.T) {
		it := item("FX-ST1", "stock")
		open(t, it, "10", "1000.00")
		soID, soLine, dnID, dnLine := deliver(t, it, "5")
		body := func(qtys ...string) map[string]any {
			lines := []map[string]any{}
			for _, q := range qtys {
				lines = append(lines, map[string]any{"salesOrderLineId": soLine, "deliveryNoteLineId": dnLine, "itemId": it,
					"warehouseId": wh, "uomId": "uom-pcs", "qty": q, "unitPrice": "20000.00"})
			}
			return map[string]any{"branchId": br, "customerId": cust, "deliveryNoteId": dnID, "salesOrderId": soID,
				"docDate": today, "postingDate": today, "lines": lines}
		}
		refused(t, "/api/sales-invoices", body("3", "3"))
		a, b := ok(t, "/api/sales-invoices", body("5")), ok(t, "/api/sales-invoices", body("5"))
		post(t, "/api/sales-invoices", a)
		refused(t, "/api/sales-invoices/"+id(b)+"/post", ver(t, b))
		refused(t, "/api/sales-invoices", body("1"))
		eq(t, "qty tertagih", "5.000000", `select qty_invoiced_base::text from delivery_note_line where id=$1`, dnLine)
	})

	t.Run("ReturMelebihiKirim", func(t *testing.T) {
		it := item("FX-ST2", "stock")
		open(t, it, "20", "1000.00")
		_, _, dnID, dnLine := deliver(t, it, "5")
		refused(t, "/api/sales-returns", returnBody(it, dnID, dnLine, "5", "5"))
		drafts := []map[string]any{ok(t, "/api/sales-returns", returnBody(it, dnID, dnLine, "5")), ok(t, "/api/sales-returns", returnBody(it, dnID, dnLine, "5"))}
		var wg sync.WaitGroup
		codes := make([]int, len(drafts))
		for i, d := range drafts {
			path, body := "/api/sales-returns/"+id(d)+"/post", ver(t, d)
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes[i], _, _ = call(P, path, body)
			}()
		}
		wg.Wait()
		if (codes[0] == http.StatusOK) == (codes[1] == http.StatusOK) {
			t.Errorf("tepat satu retur harus berhasil: %v", codes)
		}
		eq(t, "qty retur", "5.000000", `select qty_returned_base::text from delivery_note_line where id=$1`, dnLine)
	})

	t.Run("BatalRetur", func(t *testing.T) {
		it := item("FX-ST3", "stock")
		open(t, it, "10", "1000.00")
		_, _, dnID, dnLine := deliver(t, it, "5")
		open(t, it, "5", "9000.00")
		r := post(t, "/api/sales-returns", ok(t, "/api/sales-returns", returnBody(it, dnID, dnLine, "5")))
		ok(t, "/api/sales-returns/"+id(r)+"/cancel", ver(t, r))
		eq(t, "kartu stok vs GL", "0.00", stockGapQ)

		// Stok habis saat batal: sisa nilai masuk Selisih Persediaan, GL tetap cocok.
		it2 := item("FX-ST4", "stock")
		open(t, it2, "5", "1000.00")
		_, _, dnID2, dnLine2 := deliver(t, it2, "5")
		r = post(t, "/api/sales-returns", ok(t, "/api/sales-returns", returnBody(it2, dnID2, dnLine2, "5")))
		open(t, it2, "5", "9000.00")
		deliver(t, it2, "5")
		ok(t, "/api/sales-returns/"+id(r)+"/cancel", ver(t, r))
		eq(t, "kartu stok vs GL (habis)", "0.00", stockGapQ)
		testInvariantsOK(t, env, admin)
	})

	t.Run("VoidPOS", func(t *testing.T) {
		it := item("FX-POS", "stock")
		open(t, it, "10", "1000.00")
		sess := ok(t, "/api/pos/sessions", map[string]any{"branchId": br, "warehouseId": wh, "cashAccountId": cashAcc, "openingFloat": "100000.00"})
		sale := func(t *testing.T) map[string]any {
			t.Helper()
			d := ok(t, "/api/pos/sales", map[string]any{"sessionId": sess["id"], "branchId": br, "warehouseId": wh, "docDate": today, "postingDate": today,
				"lines":    []map[string]any{{"itemId": it, "uomId": "uom-pcs", "qty": "1", "unitPrice": "5000"}},
				"payments": []map[string]any{{"method": "cash", "amount": "5000.00"}}})
			return post(t, "/api/pos/sales", d)
		}
		returned, kept := sale(t), sale(t)
		ok(t, "/api/pos/sales/"+id(returned)+"/return", map[string]any{"postingDate": today, "lines": []map[string]any{{"itemId": it, "qty": "1"}}})
		refused(t, "/api/pos/sales/"+id(returned)+"/void", verOf(t, "pos_sale", returned["id"]))

		ok(t, "/api/pos/sessions/"+id(sess)+"/close", map[string]any{"countedCash": "105000.00"})
		refused(t, "/api/pos/sales/"+id(kept)+"/void", verOf(t, "pos_sale", kept["id"]))
	})

	t.Run("FilterCabang", func(t *testing.T) {
		it := item("FX-ST5", "stock")
		open(t, it, "10", "1000.00")
		post(t, "/api/sales-orders", doc(t, "/api/sales-orders", map[string]any{
			"lines": []map[string]any{{"itemId": it, "warehouseId": wh, "uomId": "uom-pcs", "qty": "2", "unitPrice": "20000.00"}}}))
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/stock-reservations?itemId="+it, nil, sbyOnly, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("reservasi: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Data []any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Data) != 0 {
			t.Errorf("reservasi cabang lain terlihat: %s", rec.Body.String())
		}
		testExpect(t, env, http.MethodGet, "/api/delivery-notes/suggest-batches?itemId="+it+"&warehouseId="+wh+"&qty=1", nil, sbyOnly, http.StatusForbidden)
	})

	// Terakhir: aturan persetujuan memengaruhi semua dokumen sesudahnya.
	t.Run("PostingWajibDisetujui", func(t *testing.T) {
		for _, dt := range []string{"sales_order", "quotation", "customer_receipt"} {
			// API aturan persetujuan belum menerima jenis penjualan, jadi ditulis langsung.
			if _, err := db.Exec(ctx, `insert into approval_rule (id, doc_type, min_amount, role_id) values ($1, $2, 1000, 'role-pemilik')`, "apr-fx-"+dt, dt); err != nil {
				t.Fatal(err)
			}
		}
		lines := []map[string]any{{"itemId": svc, "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000000.00"}}
		for _, c := range []struct {
			path, docType string
			body          map[string]any
		}{
			{"/api/sales-orders", "sales_order", map[string]any{"branchId": br, "customerId": cust, "docDate": today, "postingDate": today, "lines": lines}},
			{"/api/quotations", "quotation", map[string]any{"branchId": br, "customerId": cust, "docDate": today, "validUntil": today, "lines": lines}},
			{"/api/customer-receipts", "customer_receipt", receiptBody("1000000.00", nil)},
		} {
			d := ok(t, c.path, c.body)
			refused(t, c.path+"/"+id(d)+"/post", ver(t, d))
			// Yang sudah disetujui tetap bisa diposting.
			d = ok(t, c.path+"/"+id(d)+"/submit", ver(t, d))
			purchasingApprovePending(t, env, users[4], c.docType, id(d)) // users[4] = pemilik
			ok(t, c.path+"/"+id(d)+"/post", verOf(t, c.docType, d["id"]))
		}
	})
}
