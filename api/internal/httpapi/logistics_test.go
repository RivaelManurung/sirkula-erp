package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/db"
)

func testCount(t *testing.T, pool *pgxpool.Pool, query string, args ...any) string {
	t.Helper()
	var v string
	if err := pool.QueryRow(context.Background(), `SELECT (`+query+`)::text`, args...).Scan(&v); err != nil {
		t.Fatalf("query %s: %v", query, err)
	}
	return v
}

func testData(t *testing.T, env *testEnv, method, path string, body any, cookie *http.Cookie, want int, out any) {
	t.Helper()
	rec := doJSON(t, env.router, method, path, body, cookie, nil)
	if rec.Code != want {
		t.Fatalf("%s %s: want %d got %d: %s", method, path, want, rec.Code, rec.Body.String())
	}
	if out != nil {
		var wrap struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &wrap); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if err := json.Unmarshal(wrap.Data, out); err != nil {
			t.Fatalf("unmarshal data: %v (%s)", err, rec.Body.String())
		}
	}
}

func TestLogisticsOps(t *testing.T) {
	env := setupEnterpriseEnv(t, "ops", 54362)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ('period-2026-12', '2026-12', 'Desember 2026', DATE '2026-12-01', DATE '2026-12-31', 'open')
		ON CONFLICT (code) DO UPDATE SET status = 'open'`); err != nil {
		t.Fatalf("period: %v", err)
	}

	branchA := testCount(t, pool, `SELECT id FROM branch WHERE code='JKT'`)
	branchB := testCount(t, pool, `SELECT id FROM branch WHERE code<>'JKT' ORDER BY code LIMIT 1`)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	var roles []string
	rows, err := pool.Query(ctx, `SELECT id FROM role WHERE code IN ('pemilik','manajer_penjualan','akuntan','gudang','pembelian','penjualan','finance')`)
	if err != nil {
		t.Fatalf("roles: %v", err)
	}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			t.Fatalf("scan role: %v", err)
		}
		roles = append(roles, r)
	}
	rows.Close()
	ops := testCreateUser(t, env, admin, "Ops A F6", "ops.a.f6@sirkula.local", "OpsTestPass123!", roles, []string{branchA})
	other := testCreateUser(t, env, admin, "Ops B F6", "ops.b.f6@sirkula.local", "OpsTestPass123!", roles, []string{branchB})
	var gudangRole []string
	gudangRole = append(gudangRole, testCount(t, pool, `SELECT id FROM role WHERE code='gudang'`))
	gudang := testCreateUser(t, env, admin, "Gudang F6", "gudang.f6@sirkula.local", "OpsTestPass123!", gudangRole, []string{branchA})

	create := func(path string, body map[string]any) string {
		t.Helper()
		return testField(t, testPostCreated(t, env, path, body, ops), "id")
	}
	uomID := create("/api/uoms", map[string]any{"code": "PC6", "name": "Pieces F6", "isIntegerOnly": true, "active": true})
	whID := create("/api/warehouses", map[string]any{"branchId": branchA, "code": "WH-F6O", "name": "Gudang F6", "type": "regular", "active": true})
	itemID := create("/api/items", map[string]any{"sku": "SKU-F6-A", "name": "Barang F6", "itemType": "stock", "baseUomId": uomID, "active": true})
	svcItemID := create("/api/items", map[string]any{"sku": "SKU-F6-S", "name": "Jasa F6", "itemType": "service", "baseUomId": uomID, "active": true})
	vendorID := create("/api/parties", map[string]any{"code": "V-F6O", "name": "Pemasok F6", "isSupplier": true, "active": true})
	customerID := create("/api/parties", map[string]any{"code": "C-F6O", "name": "Marketplace F6", "isCustomer": true, "active": true})

	if rec := doJSON(t, env.router, "GET", "/api/drop-ships", nil, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth: %d", rec.Code)
	}

	t.Run("DropShip_TanpaMutasiStok", func(t *testing.T) {
		body := map[string]any{
			"branchId": branchA, "vendorId": vendorID, "customerId": customerID, "docDate": "2026-12-20",
			"lines": []map[string]any{{"itemId": itemID, "qty": "5"}},
		}
		testData(t, env, "POST", "/api/drop-ships", body, gudang, http.StatusForbidden, nil)
		testData(t, env, "POST", "/api/drop-ships", body, other, http.StatusForbidden, nil)

		ledger := testCount(t, pool, `SELECT count(*) FROM stock_ledger`)
		journals := testCount(t, pool, `SELECT count(*) FROM journal_entry`)
		var ds struct {
			ID, Number, Status string
			Version            int
		}
		testData(t, env, "POST", "/api/drop-ships", body, ops, http.StatusCreated, &ds)
		if ds.Number == "" || ds.Status != "draft" {
			t.Fatalf("drop-ship: %+v", ds)
		}
		testData(t, env, "GET", "/api/drop-ships/"+ds.ID, nil, other, http.StatusForbidden, nil)
		var list []map[string]any
		testData(t, env, "GET", "/api/drop-ships", nil, other, http.StatusOK, &list)
		if len(list) != 0 {
			t.Fatalf("cabang lain melihat drop-ship: %v", list)
		}
		testData(t, env, "POST", "/api/drop-ships/"+ds.ID+"/deliver", map[string]any{"version": 1, "receiverName": "A", "deliveredAt": "2026-12-21"}, ops, http.StatusConflict, nil)
		testData(t, env, "POST", "/api/drop-ships/"+ds.ID+"/dispatch", map[string]any{"version": 1, "trackingNumber": "R1"}, ops, http.StatusOK, &ds)
		testData(t, env, "POST", "/api/drop-ships/"+ds.ID+"/dispatch", map[string]any{"version": 1}, ops, http.StatusConflict, nil)
		testData(t, env, "POST", "/api/drop-ships/"+ds.ID+"/deliver", map[string]any{"version": ds.Version, "receiverName": "Andi", "deliveredAt": "2026-12-21"}, ops, http.StatusOK, &ds)
		if ds.Status != "delivered" {
			t.Fatalf("status %s", ds.Status)
		}
		testData(t, env, "POST", "/api/drop-ships/"+ds.ID+"/cancel", map[string]any{"version": ds.Version, "reason": "x"}, ops, http.StatusConflict, nil)
		if got := testCount(t, pool, `SELECT count(*) FROM stock_ledger`); got != ledger {
			t.Fatalf("drop-ship membuat mutasi stok: %s -> %s", ledger, got)
		}
		if got := testCount(t, pool, `SELECT count(*) FROM journal_entry`); got != journals {
			t.Fatalf("drop-ship membuat jurnal: %s -> %s", journals, got)
		}
	})

	invoice := func(qty string) (string, string) {
		t.Helper()
		si := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
			"branchId": branchA, "customerId": customerID, "docDate": "2026-12-10", "postingDate": "2026-12-10",
			"lines": []map[string]any{{"itemId": svcItemID, "uomId": uomID, "qty": qty, "unitPrice": "1000000.00"}},
		}, ops)
		id := testField(t, si, "id")
		testPostIdem(t, env, "/api/sales-invoices/"+id+"/post", map[string]any{"version": testInt(t, si, "version")}, ops, "f6o-si-"+id)
		return id, testCount(t, pool, `SELECT doc_number FROM sales_invoice WHERE id=$1`, id)
	}
	inv1, no1 := invoice("1")
	_, no2 := invoice("2")

	t.Run("Settlement_Rekonsiliasi_PPh22", func(t *testing.T) {
		bankID := testCount(t, pool, `SELECT id FROM bank_account WHERE code='BANK-JKT'`)
		body := func() map[string]any {
			return map[string]any{
				"branchId": branchA, "customerId": customerID, "platform": "Tokopedia", "period": "2026-12", "payoutDate": "2026-12-15",
				"bankAccountId": bankID, "grossAmount": "3000000.00", "feeAmount": "90000.00", "shippingAmount": "20000.00",
				"taxAmount": "9900.00", "pph22Amount": "15000.00", "netPayout": "2865100.00",
				"lines": []map[string]any{
					{"orderRef": no1, "grossAmount": "1000000.00", "feeAmount": "30000.00", "shippingAmount": "20000.00", "taxAmount": "3300.00", "pph22Amount": "5000.00"},
					{"orderRef": no2, "grossAmount": "2000000.00", "feeAmount": "60000.00", "taxAmount": "6600.00", "pph22Amount": "10000.00"},
				},
			}
		}
		bad := body()
		bad["netPayout"] = "2865100.01"
		testData(t, env, "POST", "/api/marketplace-settlements", bad, ops, http.StatusBadRequest, nil)
		testData(t, env, "POST", "/api/marketplace-settlements", body(), other, http.StatusForbidden, nil)
		testData(t, env, "POST", "/api/marketplace-settlements", body(), gudang, http.StatusForbidden, nil)

		var m struct {
			ID, Status, JournalNumber string
			Version                   int
		}
		testData(t, env, "POST", "/api/marketplace-settlements", body(), ops, http.StatusCreated, &m)
		testData(t, env, "POST", "/api/marketplace-settlements", body(), ops, http.StatusConflict, nil)
		testData(t, env, "GET", "/api/marketplace-settlements/"+m.ID, nil, other, http.StatusForbidden, nil)

		path := "/api/marketplace-settlements/" + m.ID + "/reconcile"
		req := map[string]any{"version": m.Version}
		testData(t, env, "POST", path, req, other, http.StatusForbidden, nil)
		// Tanpa pemetaan akun fee, tidak ada yang boleh terposting.
		if _, err := pool.Exec(ctx, `DELETE FROM account_mapping WHERE scope_key='marketplace'`); err != nil {
			t.Fatal(err)
		}
		testData(t, env, "POST", path, req, ops, http.StatusConflict, nil)
		if got := testCount(t, pool, `SELECT count(*) FROM journal_entry WHERE source_type='marketplace_settlement'`); got != "0" {
			t.Fatalf("jurnal parsial: %s", got)
		}
		for key, code := range map[string]string{"fee_expense": "5-2200", "tax_expense": "1-1600"} {
			rec := doJSON(t, env.router, "PUT", "/api/account-mappings", map[string]any{
				"scopeType": "transaction", "scopeKey": "marketplace", "mappingKey": key,
				"accountId": testCount(t, pool, `SELECT id FROM account WHERE code=$1`, code),
			}, admin, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("mapping: %d %s", rec.Code, rec.Body.String())
			}
		}

		hdr := map[string]string{"Idempotency-Key": "f6o-rec-1"}
		for i := 0; i < 2; i++ { // kunci sama: hasil sama, tanpa posting ganda
			rec := doJSON(t, env.router, "POST", path, req, ops, hdr)
			if rec.Code != http.StatusOK {
				t.Fatalf("reconcile %d: %d %s", i, rec.Code, rec.Body.String())
			}
		}
		rec := doJSON(t, env.router, "POST", path, map[string]any{"version": 2}, ops, map[string]string{"Idempotency-Key": "f6o-rec-2"})
		if rec.Code != http.StatusConflict {
			t.Fatalf("reconcile ulang: %d %s", rec.Code, rec.Body.String())
		}

		const je = `FROM journal_line l JOIN journal_entry e ON e.id=l.entry_id WHERE e.source_type='marketplace_settlement'`
		for query, want := range map[string]string{
			`SELECT count(*) FROM journal_entry WHERE source_type='marketplace_settlement'`: "1",
			`SELECT sum(l.debit) ` + je:                         "3000000.00",
			`SELECT sum(l.credit) ` + je:                        "3000000.00",
			`SELECT count(*) FROM pph22_withholding_record`:     "1",
			`SELECT tax_amount FROM pph22_withholding_record`:   "15000.00",
			`SELECT rate_percent FROM pph22_withholding_record`: "0.5000",
			`SELECT verified FROM pph22_withholding_record`:     "false",
		} {
			if got := testCount(t, pool, query); got != want {
				t.Fatalf("%s = %s, want %s", query, got, want)
			}
		}
		for code, want := range map[string]string{"1-1200": "2865100.00", "5-2200": "90000.00", "5-2300": "20000.00", "1-1600": "9900.00", "1-1610": "15000.00"} {
			if got := testCount(t, pool, `SELECT sum(l.debit) `+je+` AND l.account_id=(SELECT id FROM account WHERE code=$1)`, code); got != want {
				t.Fatalf("debit %s = %s want %s", code, got, want)
			}
		}
		if got := testCount(t, pool, `SELECT sum(amount) FROM open_item_entry WHERE target_id=$1`, inv1); got != "0.00" {
			t.Fatalf("sisa piutang = %s", got)
		}
		// Faktur yang sudah lunas lewat settlement tidak dapat dibatalkan.
		cancel := doJSON(t, env.router, "POST", "/api/sales-invoices/"+inv1+"/cancel", map[string]any{"version": 2, "reason": "x"}, ops, nil)
		if cancel.Code == http.StatusOK {
			t.Fatalf("cancel faktur terlunasi diterima: %s", cancel.Body.String())
		}

		// Faktur yang sudah lunas tidak dapat diselesaikan dua kali.
		again := body()
		again["platform"] = "Shopee"
		var m2 struct {
			ID      string
			Version int
		}
		testData(t, env, "POST", "/api/marketplace-settlements", again, ops, http.StatusCreated, &m2)
		testData(t, env, "POST", "/api/marketplace-settlements/"+m2.ID+"/reconcile", map[string]any{"version": m2.Version}, ops, http.StatusConflict, nil)

		var rep struct {
			Rows                              []map[string]any
			TotalBaseAmount, TotalPph22Amount string
		}
		testData(t, env, "GET", "/api/tax/pph22-marketplace?period=2026-12", nil, ops, http.StatusOK, &rep)
		if len(rep.Rows) != 1 || rep.TotalPph22Amount != "15000.00" || rep.TotalBaseAmount != "3000000.00" {
			t.Fatalf("laporan pph22: %+v", rep)
		}
		testData(t, env, "GET", "/api/tax/pph22-marketplace?period=2026-12", nil, other, http.StatusOK, &rep)
		if len(rep.Rows) != 0 {
			t.Fatalf("cabang lain melihat pph22: %+v", rep)
		}
		testData(t, env, "GET", "/api/tax/pph22-marketplace?branchId="+branchA, nil, other, http.StatusForbidden, nil)
	})

	t.Run("UMKM_DariKonfigurasiBertanggal", func(t *testing.T) {
		type summary struct {
			Rows                                          []struct{ Month, Turnover, Rate, TaxAmount string }
			TotalTurnover, TotalTax, Threshold, Remaining string
			Exceeded, Verified                            bool
		}
		var s summary
		testData(t, env, "GET", "/api/tax/umkm-summary?year=2026", nil, ops, http.StatusOK, &s)
		if s.TotalTurnover != "3000000.00" || s.TotalTax != "15000.00" || s.Threshold != "4800000000.00" || s.Verified || s.Exceeded {
			t.Fatalf("umkm: %+v", s)
		}
		// Konfigurasi baru bertanggal efektif mengubah hasil tanpa perubahan kode.
		if _, err := pool.Exec(ctx, `
			INSERT INTO app_config (id, category, key, label, value, effective_from, verified)
			VALUES ('cfg-umkm-test','tax','tax.pph_final_umkm','uji','{"ratePercent":"1.00","thresholdAmount":"2000000.00"}', DATE '2026-12-01', false)`); err != nil {
			t.Fatal(err)
		}
		testData(t, env, "GET", "/api/tax/umkm-summary?year=2026", nil, ops, http.StatusOK, &s)
		if s.TotalTax != "30000.00" || !s.Exceeded || s.Remaining != "0.00" {
			t.Fatalf("umkm config baru: %+v", s)
		}
		testData(t, env, "GET", "/api/tax/umkm-summary?year=2026", nil, other, http.StatusOK, &s)
		if s.TotalTurnover != "0.00" {
			t.Fatalf("cabang lain: %+v", s)
		}
		testData(t, env, "GET", "/api/tax/umkm-summary?year=2026&branchId="+branchA, nil, other, http.StatusForbidden, nil)
		testData(t, env, "GET", "/api/tax/umkm-summary?year=2026", nil, gudang, http.StatusForbidden, nil)
	})

	t.Run("BinRak_Putaway_SaranAmbil", func(t *testing.T) {
		res := doJSON(t, env.router, "POST", "/api/stock-openings", map[string]any{
			"branchId": branchA, "docDate": "2026-12-05", "postingDate": "2026-12-05",
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": whID, "uomId": uomID, "qty": "10", "unitCost": "1000"}},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("opening: %d %s", res.Code, res.Body.String())
		}
		openID := extractField(t, res.Body.Bytes(), "id")
		if res = doJSON(t, env.router, "POST", "/api/stock-openings/"+openID+"/post", map[string]any{"version": 1}, ops, nil); res.Code != http.StatusOK {
			t.Fatalf("post opening: %d %s", res.Code, res.Body.String())
		}
		ledger := testCount(t, pool, `SELECT count(*) FROM stock_ledger`)

		var b1, b2 struct{ ID, StockQty string }
		testData(t, env, "POST", "/api/warehouse-bins", map[string]any{"warehouseId": whID, "code": "A-01"}, other, http.StatusForbidden, nil)
		testData(t, env, "POST", "/api/warehouse-bins", map[string]any{"warehouseId": whID, "code": "A-01", "capacityQty": "6"}, ops, http.StatusCreated, &b1)
		testData(t, env, "POST", "/api/warehouse-bins", map[string]any{"warehouseId": whID, "code": "A-01"}, ops, http.StatusConflict, nil)
		testData(t, env, "POST", "/api/warehouse-bins", map[string]any{"warehouseId": whID, "code": "A-02"}, ops, http.StatusCreated, &b2)

		put := func(bin, qty string) map[string]any {
			return map[string]any{"binId": bin, "itemId": itemID, "qty": qty}
		}
		testData(t, env, "POST", "/api/warehouse-bins/putaway", put(b1.ID, "7"), ops, http.StatusConflict, nil) // kapasitas
		hdr := map[string]string{"Idempotency-Key": "f6o-put"}
		for i := 0; i < 2; i++ {
			rec := doJSON(t, env.router, "POST", "/api/warehouse-bins/putaway", put(b1.ID, "6"), ops, hdr)
			if rec.Code != http.StatusOK || extractField(t, rec.Body.Bytes(), "stockQty") != "6.000000" {
				t.Fatalf("putaway %d: %d %s", i, rec.Code, rec.Body.String())
			}
		}
		testData(t, env, "POST", "/api/warehouse-bins/putaway", put(b2.ID, "5"), ops, http.StatusConflict, nil) // melebihi stok
		testData(t, env, "POST", "/api/warehouse-bins/putaway", put(b2.ID, "4"), other, http.StatusForbidden, nil)
		testData(t, env, "POST", "/api/warehouse-bins/putaway", put(b2.ID, "4"), ops, http.StatusOK, nil)

		var plan struct {
			Suggestions []struct{ BinCode, PickQty string }
			ShortageQty string
		}
		url := "/api/warehouse-bins/suggest-pick?warehouseId=" + whID + "&itemId=" + itemID + "&qty=12"
		testData(t, env, "GET", url, nil, ops, http.StatusOK, &plan)
		if len(plan.Suggestions) != 2 || plan.Suggestions[0].BinCode != "A-01" || plan.ShortageQty != "2.000000" {
			t.Fatalf("saran: %+v", plan)
		}
		testData(t, env, "GET", url, nil, other, http.StatusForbidden, nil)
		testData(t, env, "POST", "/api/warehouse-bins/pick", put(b1.ID, "7"), ops, http.StatusConflict, nil)
		testData(t, env, "POST", "/api/warehouse-bins/pick", put(b1.ID, "6"), ops, http.StatusOK, &b1)
		if b1.StockQty != "0.000000" {
			t.Fatalf("isi bin: %s", b1.StockQty)
		}
		if got := testCount(t, pool, `SELECT count(*) FROM stock_ledger`); got != ledger {
			t.Fatalf("bin mengubah stok gudang")
		}
	})
}
