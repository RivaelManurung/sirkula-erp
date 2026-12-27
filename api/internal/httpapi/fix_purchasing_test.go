package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sirkula/api/internal/shared"
	"strings"
	"testing"

	"sirkula/api/internal/db"
)

// Regresi temuan review pembelian, payroll, landed cost, dan invariant.
func TestFixPurchasing(t *testing.T) {
	env := setupEnterpriseEnv(t, "fixpurch", 54381)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()
	q := func(t *testing.T, query string, args ...any) string {
		t.Helper()
		return testCount(t, pool, query, args...)
	}
	exec := func(t *testing.T, query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatalf("sql: %v", err)
		}
	}
	want := func(t *testing.T, got, expected, label string) {
		t.Helper()
		if got != expected {
			t.Errorf("%s: mau %s, dapat %s", label, expected, got)
		}
	}

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	both := []string{"branch-jkt", "branch-sby"}
	user := func(name, role string, branches []string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "FixPurchPass123!", []string{role}, branches)
	}
	fin := user("fx.fin", "role-finance", both)
	finB := user("fx.finb", "role-finance", both)
	finC := user("fx.finc", "role-finance", both)
	owner := user("fx.owner", "role-pemilik", both)
	buyer := user("fx.buyer", "role-pembelian", both)
	gudang := user("fx.gudang", "role-gudang", both)
	sbyOnly := user("fx.sby", "role-pembelian", []string{"branch-sby"})
	sales := user("fx.sales", "role-sales", both)

	const br, wh, bank, kas = "branch-jkt", "wh-jkt-utama", "bank-JKT-bank", "bank-JKT-kas"
	today := shared.TodayDate(shared.DefaultTimezone)

	vendor := testPostCreated(t, env, "/api/parties", map[string]any{"code": "FX-V", "name": "Pemasok Fix", "isSupplier": true}, admin)["id"].(string)
	svc := testPostCreated(t, env, "/api/items", map[string]any{"sku": "FX-SVC", "name": "Jasa", "itemType": "service", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	newItem := func(sku string) string {
		return testPostCreated(t, env, "/api/items", map[string]any{"sku": sku, "name": sku, "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	}
	expense := q(t, `SELECT id FROM account WHERE account_type='expense' AND NOT is_group ORDER BY code LIMIT 1`)

	head := func(extra map[string]any) map[string]any {
		m := map[string]any{"branchId": br, "docDate": today, "postingDate": today}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	ver := func(t *testing.T, d map[string]any) map[string]any {
		return map[string]any{"version": testInt(t, d, "version")}
	}
	cancelBody := func(t *testing.T, d map[string]any) map[string]any {
		return map[string]any{"version": testInt(t, d, "version"), "reason": "uji"}
	}
	// post memposting draft tanpa pengajuan.
	post := func(t *testing.T, base string, d map[string]any, c *http.Cookie) map[string]any {
		t.Helper()
		return testPost(t, env, base+"/"+d["id"].(string)+"/post", ver(t, d), c)
	}
	create := func(t *testing.T, base string, body map[string]any, c *http.Cookie) map[string]any {
		t.Helper()
		return testPostCreated(t, env, base, body, c)
	}
	serviceBill := func(t *testing.T, no, amount string) map[string]any {
		return create(t, "/api/vendor-bills", head(map[string]any{"vendorId": vendor, "vendorBillNo": no,
			"lines": []map[string]any{{"itemId": svc, "uomId": "uom-pcs", "qty": "1", "unitPrice": amount, "accountId": expense}}}), fin)
	}
	approvalID := func(t *testing.T, docID string) string {
		return q(t, `SELECT id FROM approval_request WHERE doc_id=$1 AND status='menunggu'`, docID)
	}
	decide := map[string]any{"decision": "setujui", "reason": "ok"}
	invariants := func(t *testing.T) map[string]bool {
		t.Helper()
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/system/invariants", nil, admin, nil)
		var out struct {
			Checks []struct {
				ID string `json:"id"`
				OK bool   `json:"ok"`
			} `json:"checks"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("invariants: %v %s", err, rec.Body.String())
		}
		m := map[string]bool{}
		for _, c := range out.Checks {
			m[c.ID] = c.OK
		}
		return m
	}
	allGreen := func(t *testing.T) {
		t.Helper()
		for id, ok := range invariants(t) {
			if !ok {
				t.Errorf("%s merah", id)
			}
		}
	}

	t.Run("B1_B2_Approval", func(t *testing.T) {
		rules := map[string]string{"payment": "role-finance", "cash_transfer": "role-pemilik", "cash_transaction": "role-pemilik",
			"vendor_bill": "role-pemilik", "purchase_order": "role-pemilik"}
		for doc, role := range rules {
			testPostCreated(t, env, "/api/approval-rules", map[string]any{"docType": doc, "minAmount": "900000000", "roleId": role}, admin)
		}
		const big = "900000000"
		pay := create(t, "/api/payments", head(map[string]any{"vendorId": vendor, "kind": "advance", "bankAccountId": bank, "amount": big}), fin)
		docs := []struct {
			base string
			doc  map[string]any
			by   *http.Cookie
		}{
			{"/api/payments", pay, fin},
			{"/api/cash-transfers", create(t, "/api/cash-transfers", head(map[string]any{"fromBankAccountId": kas, "toBankAccountId": bank, "amount": big, "fee": "0", "description": "x"}), fin), fin},
			{"/api/cash-transactions", create(t, "/api/cash-transactions", head(map[string]any{"bankAccountId": bank, "direction": "keluar", "amount": big, "offsetAccountId": expense, "description": "x"}), fin), fin},
			{"/api/vendor-bills", serviceBill(t, "FX-BIG", big), fin},
			{"/api/purchase-orders", create(t, "/api/purchase-orders", head(map[string]any{"vendorId": vendor, "warehouseId": wh,
				"lines": []map[string]any{{"itemId": newItem("FX-PO"), "uomId": "uom-pcs", "qty": "1", "unitPrice": big}}}), buyer), buyer},
		}
		for _, d := range docs {
			rec := doCoreReq(t, env.router, http.MethodPost, d.base+"/"+d.doc["id"].(string)+"/post", ver(t, d.doc), d.by, nil)
			if rec.Code != http.StatusConflict {
				t.Errorf("%s draft tanpa persetujuan: %d %s", d.base, rec.Code, rec.Body.String())
			}
		}
		if t.Failed() {
			return
		}
		// Dibuat A, diajukan B: A tetap tidak boleh menyetujui.
		id := pay["id"].(string)
		testPost(t, env, "/api/payments/"+id+"/submit", ver(t, pay), finB)
		apr := approvalID(t, id)
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/approvals/"+apr, nil, fin, nil)
		if !strings.Contains(rec.Body.String(), `"canDecide":false`) {
			t.Errorf("canDecide pembuat: %s", rec.Body.String())
		}
		testExpect(t, env, http.MethodPost, "/api/approvals/"+apr+"/decide", decide, fin, http.StatusForbidden)
		testPost(t, env, "/api/approvals/"+apr+"/decide", decide, finC)
		version := q(t, `SELECT version::int FROM payment WHERE id=$1`, id)
		testPost(t, env, "/api/payments/"+id+"/post", json.RawMessage(`{"version":`+version+`}`), fin)
	})

	t.Run("B3_BatalPenerimaanSetelahTolakInspeksi", func(t *testing.T) {
		item := newItem("FX-QC")
		gr := create(t, "/api/goods-receipts", head(map[string]any{"vendorId": vendor, "warehouseId": wh, "inspectionRequired": true,
			"inspectionWarehouseId": "wh-jkt-karantina",
			"lines":                 []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qtyReceived": "4", "unitCost": "100000"}}}), gudang)
		gr = post(t, "/api/goods-receipts", gr, gudang)
		line := testList(t, gr, "lines")[0].(map[string]any)["id"].(string)
		gr = testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/inspect", map[string]any{"version": testInt(t, gr, "version"),
			"lines": []map[string]any{{"lineId": line, "decision": "tolak", "reason": "rusak"}}}, gudang)
		testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/cancel", cancelBody(t, gr), gudang)
		for _, typ := range []string{"stock", "grni"} {
			want(t, q(t, `SELECT COALESCE(sum(l.debit-l.credit),0)::numeric(20,2) FROM journal_line l JOIN journal_entry e ON e.id=l.entry_id
				JOIN account a ON a.id=l.account_id WHERE e.source_id=$1 AND a.account_type=$2`, gr["id"], typ), "0.00", "saldo "+typ)
		}
		allGreen(t)
	})

	t.Run("B4_OngkirTidakDobel", func(t *testing.T) {
		charge := []map[string]any{{"description": "Ongkir", "amount": "50000", "addsToStock": true, "addsToPayable": true}}
		run := func(sku string, billQty ...string) {
			item := newItem(sku)
			po := create(t, "/api/purchase-orders", head(map[string]any{"vendorId": vendor, "warehouseId": wh, "charges": charge,
				"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "100000"}}}), buyer)
			po = post(t, "/api/purchase-orders", po, buyer)
			pl := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
			gr := create(t, "/api/goods-receipts", head(map[string]any{"vendorId": vendor, "poId": po["id"], "warehouseId": wh,
				"lines": []map[string]any{{"poLineId": pl, "qtyReceived": "10"}}}), gudang)
			post(t, "/api/goods-receipts", gr, gudang)
			var ids []string
			for i, qty := range billQty {
				body := head(map[string]any{"vendorId": vendor, "vendorBillNo": sku + qty + string(rune('a'+i)), "poId": po["id"],
					"lines": []map[string]any{{"itemId": item, "poLineId": pl, "uomId": "uom-pcs", "qty": qty, "unitPrice": "100000"}}})
				if i == 0 {
					body["charges"] = charge
				}
				bill := create(t, "/api/vendor-bills", body, fin)
				id := bill["id"].(string)
				// Ongkir membuat 3-way match bisa selisih; ajukan lalu setujui bila diminta.
				sub := testPost(t, env, "/api/vendor-bills/"+id+"/submit", ver(t, bill), fin)
				if sub["status"] == "pending_approval" {
					testPost(t, env, "/api/approvals/"+approvalID(t, id)+"/decide", decide, owner)
				}
				v := q(t, `SELECT version::int FROM vendor_bill WHERE id=$1`, id)
				testPost(t, env, "/api/vendor-bills/"+id+"/post", json.RawMessage(`{"version":`+v+`}`), fin)
				ids = append(ids, id)
			}
			want(t, q(t, `SELECT value::text FROM stock_balance WHERE item_id=$1 AND warehouse_id=$2`, item, wh), "1050000.00", sku+" nilai stok")
			want(t, q(t, `SELECT COALESCE(sum(l.debit-l.credit),0)::numeric(20,2) FROM journal_line l JOIN journal_entry e ON e.id=l.entry_id
				WHERE e.source_id = ANY($1) AND l.memo='Selisih harga/3-way match'`, ids), "0.00", sku+" selisih harga")
		}
		run("FX-FRT", "10")
		run("FX-FRT2", "6", "4")
		allGreen(t)
	})

	t.Run("B5_BatalPembayaranPosted", func(t *testing.T) {
		bill := post(t, "/api/vendor-bills", serviceBill(t, "FX-PAY", "1000000"), fin)
		billID := bill["id"].(string)
		pay := create(t, "/api/payments", head(map[string]any{"vendorId": vendor, "bankAccountId": bank, "amount": "1500000",
			"allocations": []map[string]any{{"billId": billID, "amount": "1000000"}}}), fin)
		pay = post(t, "/api/payments", pay, fin)
		id := pay["id"].(string)
		alloc := q(t, `SELECT id FROM payment_allocation WHERE payment_id=$1 AND bill_id IS NOT NULL`, id)
		pay = testPost(t, env, "/api/payment-allocations/"+alloc+"/release", map[string]any{"reason": "uji"}, fin)
		// Alokasi ulang dari uang muka lalu lepas lagi: ada jurnal posting, lepas, dan alokasi.
		pay = testPost(t, env, "/api/payments/"+id+"/allocate", map[string]any{"version": testInt(t, pay, "version"),
			"allocations": []map[string]any{{"billId": billID, "amount": "400000"}}}, fin)
		alloc = q(t, `SELECT id FROM payment_allocation WHERE payment_id=$1 AND bill_id IS NOT NULL AND status='aktif'`, id)
		pay = testPost(t, env, "/api/payment-allocations/"+alloc+"/release", map[string]any{"reason": "uji"}, fin)
		testPost(t, env, "/api/payments/"+id+"/cancel", cancelBody(t, pay), fin)
		want(t, q(t, `SELECT sum(amount)::text FROM open_item_entry WHERE target_type='vendor_bill' AND target_id=$1`, billID), "1000000.00", "sisa tagihan")
		want(t, q(t, `SELECT COALESCE(sum(amount),0)::numeric(20,2) FROM open_item_entry WHERE target_type='advance' AND target_id=$1`, id), "0.00", "uang muka")
		want(t, q(t, `SELECT count(*) FROM journal_entry e WHERE (e.source_id=$1 OR e.source_id IN (SELECT id FROM payment_allocation WHERE payment_id=$1))
			AND e.reverses_id IS NULL AND NOT EXISTS (SELECT 1 FROM journal_entry r WHERE r.reverses_id=e.id)`, id), "0", "jurnal belum dibalik")
		allGreen(t)
	})

	t.Run("B6_BatalTagihanSudahDikoreksi", func(t *testing.T) {
		bill := post(t, "/api/vendor-bills", serviceBill(t, "FX-DN", "1000000"), fin)
		note := create(t, "/api/debit-notes", head(map[string]any{"vendorId": vendor, "billId": bill["id"], "direction": "debit", "reason": "potongan",
			"lines": []map[string]any{{"description": "x", "qty": "1", "unitPrice": "100000"}}}), fin)
		post(t, "/api/debit-notes", note, fin)
		testExpect(t, env, http.MethodPost, "/api/vendor-bills/"+bill["id"].(string)+"/cancel", cancelBody(t, bill), fin, http.StatusConflict)
	})

	t.Run("B7_BatalPencairanKasbonSudahDipotong", func(t *testing.T) {
		offset := q(t, `SELECT id FROM account WHERE code='1-1700'`)
		cash := create(t, "/api/cash-transactions", head(map[string]any{"bankAccountId": bank, "direction": "keluar", "amount": "1000000", "offsetAccountId": offset, "description": "kasbon"}), fin)
		cash = post(t, "/api/cash-transactions", cash, fin)
		exec(t, `INSERT INTO hr_employee (id, employee_number, full_name, branch_id, join_date, work_days_per_week, created_by)
			VALUES ('fx-emp','FX-1','Karyawan Uji',$1,'2025-01-01',5,'seed')`, br)
		exec(t, `INSERT INTO payroll_run (id, number, branch_id, run_type, period, posting_date, created_by) VALUES ('fx-run','FX-RUN',$1,'regular','2026-01','2026-01-31','seed')`, br)
		exec(t, `INSERT INTO payroll_loan (id, number, employee_id, branch_id, amount, installment, start_period, status, cash_transaction_id, requested_by)
			VALUES ('fx-loan','FX-KSB','fx-emp',$1,1000000,300000,'2026-01','approved',$2,'seed')`, br, cash["id"])
		exec(t, `INSERT INTO payroll_loan_repayment (id, loan_id, run_id, employee_id, amount) VALUES ('fx-rep','fx-loan','fx-run','fx-emp',300000)`)
		path := "/api/cash-transactions/" + cash["id"].(string) + "/cancel"
		testExpect(t, env, http.MethodPost, path, cancelBody(t, cash), fin, http.StatusConflict)
		// Potongan yang sudah dibalik payroll tidak menghalangi.
		exec(t, `INSERT INTO payroll_loan_repayment (id, loan_id, run_id, employee_id, amount) VALUES ('fx-rep2','fx-loan','fx-run','fx-emp',-300000)`)
		testPost(t, env, path, cancelBody(t, cash), fin)
	})

	t.Run("B8_BatalLandedCostSetelahBarangKeluar", func(t *testing.T) {
		item := newItem("FX-LC")
		gr := create(t, "/api/goods-receipts", head(map[string]any{"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qtyReceived": "10", "unitCost": "1000"}}}), gudang)
		gr = post(t, "/api/goods-receipts", gr, gudang)
		lc := create(t, "/api/landed-costs", head(map[string]any{"receiptIds": []string{gr["id"].(string)},
			"charges": []map[string]any{{"description": "Bea", "expenseAccountId": expense, "amount": "500000"}}}), admin)
		lcRec := doCoreReq(t, env.router, http.MethodPost, "/api/landed-costs/"+lc["id"].(string)+"/post", ver(t, lc), admin, nil)
		lc = mustDataMap(t, lcRec, http.StatusOK)
		adj := create(t, "/api/stock-adjustments", head(map[string]any{"reason": "uji",
			"lines": []map[string]any{{"itemId": item, "warehouseId": wh, "uomId": "uom-pcs", "qtyDelta": "-9"}}}), gudang)
		post(t, "/api/stock-adjustments", adj, gudang)
		testExpect(t, env, http.MethodPost, "/api/landed-costs/"+lc["id"].(string)+"/cancel", cancelBody(t, lc), admin, http.StatusConflict)
		allGreen(t)
	})

	t.Run("B10_RekeningDanPengaturanPemasok", func(t *testing.T) {
		party := create(t, "/api/parties", map[string]any{"code": "FX-JKT", "name": "Pemasok JKT", "isSupplier": true, "branchId": br}, admin)["id"].(string)
		exec(t, `INSERT INTO party_bank_account (id, party_id, bank_name, account_number, account_holder, created_by, updated_by)
			VALUES ('fx-pba',$1,'Bank Contoh','1234567890','PT X','seed','seed')`, party)
		accounts, setting := "/api/parties/"+party+"/bank-accounts", "/api/parties/"+party+"/supplier-setting"
		for _, path := range []string{accounts, setting} {
			testExpect(t, env, http.MethodGet, path, nil, sbyOnly, http.StatusForbidden)
			testExpect(t, env, http.MethodGet, path, nil, sales, http.StatusForbidden)
		}
		rec := testExpect(t, env, http.MethodGet, accounts, nil, buyer, http.StatusOK)
		if strings.Contains(rec.Body.String(), "1234567890") || !strings.Contains(rec.Body.String(), "7890") {
			t.Errorf("nomor harus tersamar: %s", rec.Body.String())
		}
		rec = testExpect(t, env, http.MethodGet, accounts, nil, fin, http.StatusOK)
		if !strings.Contains(rec.Body.String(), "1234567890") {
			t.Errorf("finance harus melihat nomor: %s", rec.Body.String())
		}
	})

	t.Run("B11_PemisahanTugasPayroll", func(t *testing.T) {
		boss := func(name string) (*http.Cookie, string) {
			c := testCreateUser(t, env, admin, name, name+"@sirkula.local", "FixPurchPass123!", []string{"role-pemilik"}, both)
			return c, q(t, `SELECT id FROM app_user WHERE email=$1`, name+"@sirkula.local")
		}
		payee, payeeID := boss("fx.payee")
		adjuster, adjusterID := boss("fx.adjuster")
		setter, setterID := boss("fx.setter")
		clean, _ := boss("fx.clean")
		exec(t, `INSERT INTO hr_employee (id, employee_number, full_name, branch_id, join_date, work_days_per_week, user_id, created_by)
			VALUES ('fx-emp2','FX-2','Karyawan Uji',$1,'2025-01-01',5,$2,'seed')`, br, payeeID)
		exec(t, `INSERT INTO payroll_component (id, code, name, kind) VALUES ('fx-comp','FXC','Komponen','earning')`)
		exec(t, `INSERT INTO payroll_run (id, number, branch_id, run_type, period, posting_date, created_by) VALUES ('fx-run2','FX-RUN2',$1,'regular','2026-02','2026-02-28','seed')`, br)
		exec(t, `INSERT INTO payroll_salary (id, employee_id, component_id, effective_from, amount, created_by) VALUES ('fx-sal','fx-emp2','fx-comp','2026-02-01',1,$1)`, setterID)
		exec(t, `INSERT INTO payroll_adjustment (id, run_id, employee_id, component_id, amount, created_by) VALUES ('fx-adj','fx-run2','fx-emp2','fx-comp',1,$1)`, adjusterID)
		exec(t, `INSERT INTO payroll_line (id, run_id, employee_id, earnings, tax_allowance, taxable_gross, pension_deductible, tax, bpjs_employee, bpjs_employer,
			other_deductions, loan_deduction, net, last_period, items, tax_detail, basis_stamp) VALUES ('fx-line','fx-run2','fx-emp2',1,0,1,0,0,0,0,0,0,1,false,'[]','{}','x')`)
		exec(t, `UPDATE payroll_run SET status='calculated' WHERE id='fx-run2'`)
		for name, c := range map[string]*http.Cookie{"penerima": payee, "penyesuaian": adjuster, "gaji": setter} {
			rec := doCoreReq(t, env.router, http.MethodPost, "/api/payroll/runs/fx-run2/approve", nil, c, nil)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s menyetujui: %d %s", name, rec.Code, rec.Body.String())
			}
		}
		if !t.Failed() {
			testPost(t, env, "/api/payroll/runs/fx-run2/approve", nil, clean)
		}
	})

	// Terakhir: sengaja merusak data lewat koneksi migrasi untuk membuktikan invariant mendeteksinya.
	// Baris jasa di PO tidak boleh ditagih dua kali.
	t.Run("JasaTidakDitagihDuaKali", func(t *testing.T) {
		po := create(t, "/api/purchase-orders", head(map[string]any{"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": svc, "uomId": "uom-pcs", "qty": "1", "unitPrice": "500000"}}}), buyer)
		po = post(t, "/api/purchase-orders", po, buyer)
		lineID := po["lines"].([]any)[0].(map[string]any)["id"].(string)
		bill := func(no string) map[string]any {
			return create(t, "/api/vendor-bills", head(map[string]any{"vendorId": vendor, "vendorBillNo": no, "poId": po["id"],
				"lines": []map[string]any{{"poLineId": lineID, "itemId": svc, "uomId": "uom-pcs", "qty": "1", "unitPrice": "500000", "accountId": expense}}}), fin)
		}
		first, twin := bill("FX-SVC-1"), bill("FX-SVC-2")
		post(t, "/api/vendor-bills", first, fin)
		want(t, q(t, `SELECT qty_billed::numeric(20,0)::text FROM purchase_order_line WHERE id=$1`, lineID), "1", "qty tertagih PO")
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/vendor-bills/"+twin["id"].(string)+"/post", ver(t, twin), fin, nil)
		if rec.Code != http.StatusConflict {
			t.Errorf("tagihan jasa kedua harus ditolak, dapat %d %s", rec.Code, rec.Body.String())
		}
		want(t, bill("FX-SVC-3")["matchStatus"].(string), "selisih", "match tagihan jasa berlebih")
	})

	t.Run("B9_Invariant", func(t *testing.T) {
		account := func(typ string) string {
			return q(t, `SELECT id FROM account WHERE account_type=$1 AND NOT is_group ORDER BY code LIMIT 1`, typ)
		}
		entry := q(t, `SELECT id FROM journal_entry ORDER BY created_at LIMIT 1`)
		draft := serviceBill(t, "FX-DRAFT", "1000")["id"].(string)
		if before := invariants(t); !before["INV-T07"] || !before["INV-T08"] || !before["INV-T09"] || !before["INV-T10"] {
			t.Fatalf("harus hijau sebelum dirusak: %v", before)
		}
		exec(t, `INSERT INTO open_item_entry (id, kind, party_id, account_id, branch_id, source_type, source_id, target_type, target_id, amount_currency, amount, posting_date, journal_entry_id, created_by)
			VALUES ('fx-oi','advance',$1,$2,$3,'vendor_bill',$4,'advance',$4,1,1,$5,$6,'seed')`, vendor, account("advance_supplier"), br, draft, today, entry)
		exec(t, `UPDATE accounting_period SET status='locked', locked_at=now() - interval '1 day' WHERE $1::date BETWEEN start_date AND end_date`, today)
		exec(t, `ALTER TABLE journal_line DISABLE TRIGGER trg_journal_line_append_only`)
		after := invariants(t)
		for _, id := range []string{"INV-T07", "INV-T08", "INV-T09", "INV-T10"} {
			if after[id] {
				t.Errorf("%s tidak mendeteksi kerusakan", id)
			}
		}
	})
}
