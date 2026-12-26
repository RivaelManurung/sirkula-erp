package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
	"sirkula/api/internal/httpapi"
	"sirkula/api/internal/jobs"
	"sirkula/api/internal/system"
)

func setupPurchasingTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	projectRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	pgDataDir := filepath.Join(projectRoot, ".pgdata-f2-test")
	_ = os.RemoveAll(pgDataDir)
	t.Cleanup(func() { _ = os.RemoveAll(pgDataDir) })

	uploadDir := filepath.Join(projectRoot, ".uploads-f2-test")
	_ = os.RemoveAll(uploadDir)
	t.Cleanup(func() { _ = os.RemoveAll(uploadDir) })

	backupDir := filepath.Join(projectRoot, ".backups-f2-test")
	_ = os.RemoveAll(backupDir)
	t.Cleanup(func() { _ = os.RemoveAll(backupDir) })

	const (
		port       = uint32(54342)
		dbName     = "sirkula_f2_test"
		pgUser     = "postgres"
		pgPass     = "test-pg-pass-123456"
		appPass    = "test-app-pass-123456"
		adminEmail = "admin@sirkula.local"
		adminPass  = "AdminTestPass123!"
		bkpPass    = "test-backup-passphrase-at-least-32-chars"
	)

	pg, err := db.StartEmbeddedV17(pgDataDir, port, dbName, pgUser, pgPass)
	if err != nil {
		t.Fatalf("start embedded postgres: %v", err)
	}
	t.Cleanup(func() { _ = pg.Stop() })

	migConn := pg.ConnString()
	appConn := pg.AppConnString("sirkula_app", appPass)

	if err := db.RunMigrations(ctx, migConn); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	if err := db.EnsureAppRole(ctx, migConn, appPass); err != nil {
		t.Fatalf("ensure app role: %v", err)
	}
	if err := db.SeedCore(ctx, migConn, db.SeedOptions{
		AdminName:     "Admin Sirkula",
		AdminEmail:    adminEmail,
		AdminPassword: adminPass,
	}); err != nil {
		t.Fatalf("seed f0: %v", err)
	}
	if err := db.SeedMaster(ctx, migConn); err != nil {
		t.Fatalf("seed f1: %v", err)
	}
	// Run SeedF2 twice to verify idempotency.
	if err := db.SeedPurchasing(ctx, migConn); err != nil {
		t.Fatalf("seed f2 first: %v", err)
	}
	if err := db.SeedPurchasing(ctx, migConn); err != nil {
		t.Fatalf("seed f2 second: %v", err)
	}

	appPool, err := db.OpenPool(ctx, appConn)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	t.Cleanup(appPool.Close)

	cfg := &config.Config{
		Env:                 "test",
		APIAddr:             "127.0.0.1:4601",
		DatabaseURL:         appConn,
		SessionCookieSecure: false,
		SessionTTL:          2 * time.Hour,
		BackupDir:           backupDir,
		BackupPassphrase:    bkpPass,
		UploadDir:           uploadDir,
	}

	authSvc := auth.NewService(appPool, cfg.SessionTTL)
	sysSvc := system.NewService(appPool, authSvc, backupDir, bkpPass)
	jobSvc, err := jobs.NewService(appPool, nil)
	if err != nil {
		t.Fatalf("init jobs service: %v", err)
	}

	return &testEnv{
		pg:         pg,
		router:     httpapi.NewRouter(cfg, appPool, authSvc, sysSvc, jobSvc),
		adminEmail: adminEmail,
		adminPass:  adminPass,
		appConn:    appConn,
		migConn:    migConn,
		backupDir:  backupDir,
	}
}

func testCreateUser(t *testing.T, env *testEnv, admin *http.Cookie, name, email, pass string, roles, branches []string) *http.Cookie {
	t.Helper()
	mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/users", map[string]any{
		"name": name, "email": email, "password": pass, "roleIds": roles, "branchIds": branches, "reason": "uji F2",
	}, admin, nil), http.StatusCreated)
	return loginCookie(t, env.router, email, pass)
}

func testField(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("field %s missing in %+v", key, m)
	}
	if s, ok := v.(string); ok {
		return s
	}
	t.Fatalf("field %s is not string: %T", key, v)
	return ""
}

func testSub(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("object %s missing in %+v", key, m)
	}
	return v
}

func testList(t *testing.T, m map[string]any, key string) []any {
	t.Helper()
	v, ok := m[key].([]any)
	if !ok {
		t.Fatalf("array %s missing in %+v", key, m)
	}
	return v
}

func testPost(t *testing.T, env *testEnv, path string, body any, cookie *http.Cookie) map[string]any {
	t.Helper()
	return mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, path, body, cookie, nil), http.StatusOK)
}

func testPostCreated(t *testing.T, env *testEnv, path string, body any, cookie *http.Cookie) map[string]any {
	t.Helper()
	return mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, path, body, cookie, nil), http.StatusCreated)
}

func testPostIdem(t *testing.T, env *testEnv, path string, body any, cookie *http.Cookie, key string) map[string]any {
	t.Helper()
	return mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, path, body, cookie, map[string]string{"Idempotency-Key": key}), http.StatusOK)
}

func testExpect(t *testing.T, env *testEnv, method, path string, body any, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
	t.Helper()
	rec := doCoreReq(t, env.router, method, path, body, cookie, nil)
	if rec.Code != want {
		t.Fatalf("%s %s: want %d got %d: %s", method, path, want, rec.Code, rec.Body.String())
	}
	return rec
}

func testInt(t *testing.T, m map[string]any, key string) int {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("field %s missing in %+v", key, m)
	}
	f, ok := v.(float64)
	if !ok {
		t.Fatalf("field %s is not number: %T", key, v)
	}
	return int(f)
}

func testInvariantsOK(t *testing.T, env *testEnv, cookie *http.Cookie) {
	t.Helper()
	rec := doCoreReq(t, env.router, http.MethodGet, "/api/system/invariants", nil, cookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("invariants failed: %d %s", rec.Code, rec.Body.String())
	}
	var report struct {
		OK     bool `json:"ok"`
		Checks []struct {
			ID     string `json:"id"`
			OK     bool   `json:"ok"`
			Detail string `json:"detail"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode invariants: %v", err)
	}
	foundT07 := false
	for _, c := range report.Checks {
		if c.ID == "INV-T07" {
			foundT07 = true
		}
	}
	if !foundT07 {
		t.Fatalf("INV-T07 check missing: %s", rec.Body.String())
	}
	if !report.OK {
		t.Fatalf("invariants not OK: %s", rec.Body.String())
	}
}

func purchasingApprovePending(t *testing.T, env *testEnv, approver *http.Cookie, docType, docID string) {
	t.Helper()
	rec := doCoreReq(t, env.router, http.MethodGet, "/api/approvals?status=menunggu&docType="+docType, nil, approver, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list approvals: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode approvals: %v", err)
	}
	for _, a := range out.Data {
		if a["docId"] == docID {
			id, _ := a["id"].(string)
			testPost(t, env, "/api/approvals/"+id+"/decide", map[string]any{"decision": "setujui", "reason": "ok"}, approver)
			return
		}
	}
	t.Fatalf("no pending approval for %s %s", docType, docID)
}

func testDocPost(t *testing.T, env *testEnv, base string, doc map[string]any, cookie *http.Cookie, idem string) map[string]any {
	t.Helper()
	id := testField(t, doc, "id")
	sub := testPost(t, env, base+"/"+id+"/submit", map[string]any{"version": testInt(t, doc, "version")}, cookie)
	return testPostIdem(t, env, base+"/"+id+"/post", map[string]any{"version": testInt(t, sub, "version")}, cookie, idem)
}

func purchasingBalance(t *testing.T, env *testEnv, cookie *http.Cookie, itemID, warehouseID string) map[string]any {
	t.Helper()
	rec := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/balances?itemId="+itemID+"&warehouseId="+warehouseID, nil, cookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("balances: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode balances: %v", err)
	}
	for _, b := range out.Data {
		if b["itemId"] == itemID && b["warehouseId"] == warehouseID {
			return b
		}
	}
	return nil
}

func TestPurchasingAcceptance(t *testing.T) {
	env := setupPurchasingTestEnv(t)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	pembelian := testCreateUser(t, env, admin, "Staf Pembelian", "pembelian.f2@sirkula.local", "BeliPass123!", []string{"role-pembelian"}, []string{"branch-jkt", "branch-sby"})
	gudang := testCreateUser(t, env, admin, "Staf Gudang", "gudang.f2@sirkula.local", "GudangPass123!", []string{"role-gudang"}, []string{"branch-jkt", "branch-sby"})
	finance := testCreateUser(t, env, admin, "Staf Finance", "finance.f2@sirkula.local", "FinPass123!", []string{"role-finance"}, []string{"branch-jkt", "branch-sby"})
	pemilik := testCreateUser(t, env, admin, "Pemilik", "pemilik.f2@sirkula.local", "OwnerPass123!", []string{"role-pemilik"}, []string{"branch-jkt", "branch-sby"})
	akuntan := testCreateUser(t, env, admin, "Akuntan", "akuntan.f2@sirkula.local", "AkunPass123!", []string{"role-akuntan"}, []string{"branch-jkt", "branch-sby"})

	itemA := testPostCreated(t, env, "/api/items", map[string]any{"sku": "SKU-F2-A", "name": "Barang F2 A", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	vendor := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PEM-F2", "name": "PT Pemasok Uji F2", "isSupplier": true}, admin)["id"].(string)

	// Approval rule for purchase orders above 15.000.000 must be approved by pemilik.
	testPostCreated(t, env, "/api/approval-rules", map[string]any{"docType": "purchase_order", "minAmount": "15000000", "roleId": "role-pemilik"}, admin)

	poBase := "/api/purchase-orders"
	grBase := "/api/goods-receipts"
	vbBase := "/api/vendor-bills"

	createPO := func(t *testing.T, qty, price string, extra map[string]any) map[string]any {
		t.Helper()
		body := map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-05", "postingDate": "2026-12-05", "vendorId": vendor,
			"paymentTermId": "term-net30", "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"itemId": itemA, "uomId": "uom-pcs", "qty": qty, "unitPrice": price}},
		}
		for k, v := range extra {
			body[k] = v
		}
		return testPostCreated(t, env, poBase, body, pembelian)
	}

	t.Run("AC42_ChargeAddsToStock", func(t *testing.T) {
		po := createPO(t, "10", "100000", map[string]any{"charges": []map[string]any{{"description": "Ongkir", "amount": "50000", "addsToStock": true, "addsToPayable": true}}})
		if testField(t, po, "grandTotal") != "1050000.00" {
			t.Fatalf("po grandTotal: %v", po["grandTotal"])
		}
		po = testDocPost(t, env, poBase, po, pembelian, "po-ac42")
		lines := testList(t, po, "lines")
		lineID := lines[0].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, grBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-05", "postingDate": "2026-12-05", "vendorId": vendor,
			"poId": testField(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": lineID, "qtyReceived": "10"}},
		}, gudang)
		gr = testDocPost(t, env, grBase, gr, gudang, "gr-ac42")
		bal := purchasingBalance(t, env, finance, itemA, "wh-jkt-utama")
		if bal == nil || bal["qty"] != "10.000000" {
			t.Fatalf("balance: %+v", bal)
		}
		if bal["value"] != "1050000.00" || bal["avgCost"] != "105000.000000" {
			t.Fatalf("AC-42 value/avg: %+v", bal)
		}
		testInvariantsOK(t, env, admin)
	})

	t.Run("AC05_PartialReceipt_ThreeWayMatch", func(t *testing.T) {
		po := testDocPost(t, env, poBase, createPO(t, "100", "100000", nil), pembelian, "po-ac05")
		lineID := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, grBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-06", "postingDate": "2026-12-06", "vendorId": vendor,
			"poId": testField(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": lineID, "qtyReceived": "60"}},
		}, gudang)
		testDocPost(t, env, grBase, gr, gudang, "gr-ac05")
		bal := purchasingBalance(t, env, finance, itemA, "wh-jkt-utama")
		if bal["qty"] != "70.000000" {
			t.Fatalf("stock after receive 60: %+v", bal)
		}
		bill := testPostCreated(t, env, vbBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-06", "postingDate": "2026-12-06", "vendorId": vendor,
			"vendorBillNo": "VB-AC05", "poId": testField(t, po, "id"), "paymentTermId": "term-net30",
			"lines": []map[string]any{{"itemId": itemA, "uomId": "uom-pcs", "qty": "100", "unitPrice": "100000", "poLineId": lineID}},
		}, finance)
		if testField(t, bill, "matchStatus") != "selisih" {
			t.Fatalf("expected selisih: %+v", bill)
		}
		// Cannot post before approval.
		sub := testPost(t, env, vbBase+"/"+testField(t, bill, "id")+"/submit", map[string]any{"version": testInt(t, bill, "version")}, finance)
		if testField(t, sub, "status") != "pending_approval" {
			t.Fatalf("expected pending_approval: %+v", sub)
		}
		testExpect(t, env, http.MethodPost, vbBase+"/"+testField(t, bill, "id")+"/post", map[string]any{"version": testInt(t, sub, "version")}, finance, http.StatusConflict)
		purchasingApprovePending(t, env, pemilik, "vendor_bill", testField(t, bill, "id"))
		billNow := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, vbBase+"/"+testField(t, bill, "id"), nil, finance, nil), http.StatusOK)
		billNow = testPostIdem(t, env, vbBase+"/"+testField(t, bill, "id")+"/post", map[string]any{"version": testInt(t, billNow, "version")}, finance, "vb-ac05")
		if testField(t, billNow, "status") != "posted" || testField(t, billNow, "amountPayable") != "10000000.00" {
			t.Fatalf("bill posted: %+v", billNow)
		}
		// Stock not changed by the bill.
		bal = purchasingBalance(t, env, finance, itemA, "wh-jkt-utama")
		if bal["qty"] != "70.000000" {
			t.Fatalf("stock changed by bill: %+v", bal)
		}
		poNow := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, poBase+"/"+testField(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		if testField(t, poNow, "receiveStatus") != "sebagian" {
			t.Fatalf("PO receiveStatus: %+v", poNow)
		}
		// Remaining PO qty = 40.
		pl := testList(t, poNow, "lines")[0].(map[string]any)
		if pl["qtyReceived"] != "60.000000" {
			t.Fatalf("PO line qtyReceived: %+v", pl)
		}
		testInvariantsOK(t, env, admin)
	})

	t.Run("AC14_AC15_TaxSnapshot", func(t *testing.T) {
		po := createPO(t, "1", "1000000", map[string]any{"lines": []map[string]any{{"itemId": itemA, "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000000", "taxCodeId": "tax-ppn-umum"}}})
		ln := testList(t, po, "lines")[0].(map[string]any)
		if ln["taxBase"] != "916666.67" || ln["taxAmount"] != "110000.00" || testField(t, po, "grandTotal") != "1110000.00" {
			t.Fatalf("AC-14 tax: %+v", ln)
		}
		po = testDocPost(t, env, poBase, po, pembelian, "po-ac14")
		// AC-15: add a new rate effective later; existing PO must keep its snapshot.
		testPostCreated(t, env, "/api/tax-codes/tax-ppn-umum/rates", map[string]any{"ratePercent": "15", "dppNumerator": 1, "dppDenominator": 1, "effectiveFrom": "2027-01-01", "verified": false}, akuntan)
		poNow := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, poBase+"/"+testField(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		ln2 := testList(t, poNow, "lines")[0].(map[string]any)
		if ln2["taxAmount"] != "110000.00" || testField(t, poNow, "grandTotal") != "1110000.00" {
			t.Fatalf("AC-15 old PO changed: %+v", ln2)
		}
	})

	t.Run("AC41_ReviseLinesAndReapproval", func(t *testing.T) {
		po := createPO(t, "200", "100000", nil) // 20.000.000 > threshold
		po = testPost(t, env, poBase+"/"+testField(t, po, "id")+"/submit", map[string]any{"version": testInt(t, po, "version")}, pembelian)
		if testField(t, po, "status") != "pending_approval" {
			t.Fatalf("expected pending approval for big PO: %+v", po)
		}
		purchasingApprovePending(t, env, pemilik, "purchase_order", testField(t, po, "id"))
		po = mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, poBase+"/"+testField(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		po = testPostIdem(t, env, poBase+"/"+testField(t, po, "id")+"/post", map[string]any{"version": testInt(t, po, "version")}, pembelian, "po-ac41")
		lineID := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, grBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-07", "postingDate": "2026-12-07", "vendorId": vendor,
			"poId": testField(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": lineID, "qtyReceived": "60"}},
		}, gudang)
		testDocPost(t, env, grBase, gr, gudang, "gr-ac41")
		po = mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, poBase+"/"+testField(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		revise := func(qty string) *httptest.ResponseRecorder {
			return doCoreReq(t, env.router, http.MethodPost, poBase+"/"+testField(t, po, "id")+"/revise-lines", map[string]any{
				"version": testInt(t, po, "version"), "reason": "ubah qty",
				"lines": []map[string]any{{"id": lineID, "itemId": itemA, "uomId": "uom-pcs", "qty": qty, "unitPrice": "100000"}},
			}, pembelian, nil)
		}
		if rec := revise("50"); rec.Code != http.StatusConflict {
			t.Fatalf("revise below received must fail: %d %s", rec.Code, rec.Body.String())
		}
		rev := mustDataMap(t, revise("160"), http.StatusOK)
		if testField(t, rev, "status") != "pending_approval" || testField(t, rev, "grandTotal") != "16000000.00" {
			t.Fatalf("revise 160: %+v", rev)
		}
		purchasingApprovePending(t, env, pemilik, "purchase_order", testField(t, po, "id"))
		poNow := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, poBase+"/"+testField(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		if testField(t, poNow, "status") != "posted" {
			t.Fatalf("PO should be posted after reapproval: %+v", poNow)
		}
		testInvariantsOK(t, env, admin)
	})

	t.Run("AC40_PaymentWithPPhAndRelease", func(t *testing.T) {
		po := testDocPost(t, env, poBase, createPO(t, "1", "1000000", nil), pembelian, "po-ac40")
		lineID := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, grBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-08", "postingDate": "2026-12-08", "vendorId": vendor,
			"poId": testField(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": lineID, "qtyReceived": "1"}},
		}, gudang)
		testDocPost(t, env, grBase, gr, gudang, "gr-ac40")
		bill := testPostCreated(t, env, vbBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-08", "postingDate": "2026-12-08", "vendorId": vendor,
			"vendorBillNo": "VB-AC40", "poId": testField(t, po, "id"), "paymentTermId": "term-net30",
			"lines": []map[string]any{{"itemId": itemA, "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000000", "poLineId": lineID}},
		}, finance)
		if testField(t, bill, "matchStatus") != "cocok" {
			t.Fatalf("expected cocok: %+v", bill)
		}
		bill = testDocPost(t, env, vbBase, bill, finance, "vb-ac40")
		// Withholding type (PPh) created by akuntan.
		wt := testPostCreated(t, env, "/api/withholding-types", map[string]any{"code": "PPh23", "name": "PPh Pasal 23", "ratePercent": "2", "accountId": "acc-2-1310", "effectiveFrom": "2026-01-01"}, akuntan)
		pay := testPostCreated(t, env, "/api/payments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-08", "postingDate": "2026-12-08", "vendorId": vendor,
			"kind": "payment", "bankAccountId": "bank-JKT-bank", "amount": "1000000",
			"deductions": []map[string]any{
				{"type": "pph", "amount": "20000", "withholdingTypeId": testField(t, wt, "id")},
				{"type": "bank_fee", "amount": "5000", "accountId": "acc-5-9000"},
			},
			"allocations": []map[string]any{{"billId": testField(t, bill, "id"), "amount": "1000000"}},
		}, finance)
		if testField(t, pay, "bankAmount") != "985000.00" {
			t.Fatalf("bankAmount: %+v", pay)
		}
		pay = testDocPost(t, env, "/api/payments", pay, finance, "pay-ac40")
		billNow := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, vbBase+"/"+testField(t, bill, "id"), nil, finance, nil), http.StatusOK)
		if testField(t, billNow, "outstandingAmount") != "0.00" || testField(t, billNow, "paymentStatus") != "lunas" {
			t.Fatalf("bill after payment: %+v", billNow)
		}
		testInvariantsOK(t, env, admin)
		alloc := testList(t, pay, "allocations")[0].(map[string]any)
		payAfter := testPost(t, env, "/api/payment-allocations/"+alloc["id"].(string)+"/release", map[string]any{"reason": "salah alokasi"}, finance)
		if testField(t, payAfter, "unallocatedAmount") != "1000000.00" {
			t.Fatalf("payment after release: %+v", payAfter)
		}
		billNow = mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, vbBase+"/"+testField(t, bill, "id"), nil, finance, nil), http.StatusOK)
		if testField(t, billNow, "outstandingAmount") != "1000000.00" {
			t.Fatalf("bill after release: %+v", billNow)
		}
		testInvariantsOK(t, env, admin)
		// Alokasi ulang setelah pelepasan memakai uang muka yang dikembalikan.
		realloc := testPost(t, env, "/api/payments/"+testField(t, pay, "id")+"/allocate", map[string]any{
			"version":     testInt(t, payAfter, "version"),
			"allocations": []map[string]any{{"billId": testField(t, bill, "id"), "amount": "1000000"}},
		}, finance)
		if testField(t, realloc, "unallocatedAmount") != "0.00" {
			t.Fatalf("payment after reallocate: %+v", realloc)
		}
		billNow = mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, vbBase+"/"+testField(t, bill, "id"), nil, finance, nil), http.StatusOK)
		if testField(t, billNow, "outstandingAmount") != "0.00" || testField(t, billNow, "paymentStatus") != "lunas" {
			t.Fatalf("bill after reallocate: %+v", billNow)
		}
		testInvariantsOK(t, env, admin)
	})

	t.Run("AC10_SelfApprovalRejected", func(t *testing.T) {
		both := testCreateUser(t, env, admin, "Pembelian Pemilik", "both.f2@sirkula.local", "BothPass123!", []string{"role-pembelian", "role-pemilik"}, []string{"branch-jkt"})
		po := createPO(t, "200", "100000", nil)
		sub := testPost(t, env, poBase+"/"+testField(t, po, "id")+"/submit", map[string]any{"version": testInt(t, po, "version")}, both)
		if testField(t, sub, "status") != "pending_approval" {
			t.Fatalf("expected pending: %+v", sub)
		}
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/approvals?status=menunggu&docType=purchase_order", nil, both, nil)
		var out struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		var apprID string
		for _, a := range out.Data {
			if a["docId"] == testField(t, po, "id") {
				apprID, _ = a["id"].(string)
			}
		}
		if apprID == "" {
			t.Fatalf("approval request not listed for creator: %s", rec.Body.String())
		}
		dec := doCoreReq(t, env.router, http.MethodPost, "/api/approvals/"+apprID+"/decide", map[string]any{"decision": "setujui", "reason": "sendiri"}, both, nil)
		if dec.Code != http.StatusForbidden {
			t.Fatalf("self approval must be forbidden: %d %s", dec.Code, dec.Body.String())
		}
	})
}

func TestPurchasingFlowAndPermissions(t *testing.T) {
	env := setupPurchasingTestEnv(t)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	pembelian := testCreateUser(t, env, admin, "Staf Pembelian", "pembelian.f2@sirkula.local", "BeliPass123!", []string{"role-pembelian"}, []string{"branch-jkt", "branch-sby"})
	gudang := testCreateUser(t, env, admin, "Staf Gudang", "gudang.f2@sirkula.local", "GudangPass123!", []string{"role-gudang"}, []string{"branch-jkt", "branch-sby"})
	finance := testCreateUser(t, env, admin, "Staf Finance", "finance.f2@sirkula.local", "FinPass123!", []string{"role-finance"}, []string{"branch-jkt", "branch-sby"})
	pemilik := testCreateUser(t, env, admin, "Pemilik", "pemilik.f2@sirkula.local", "OwnerPass123!", []string{"role-pemilik"}, []string{"branch-jkt", "branch-sby"})
	akuntan := testCreateUser(t, env, admin, "Akuntan", "akuntan.f2@sirkula.local", "AkunPass123!", []string{"role-akuntan"}, []string{"branch-jkt", "branch-sby"})
	sbyOnly := testCreateUser(t, env, admin, "Pembelian SBY", "sby.f2@sirkula.local", "SbyPass123!", []string{"role-pembelian"}, []string{"branch-sby"})

	itemB := testPostCreated(t, env, "/api/items", map[string]any{"sku": "SKU-F2-B", "name": "Barang Batch F2", "itemType": "stock", "baseUomId": "uom-pcs", "hasBatch": true, "hasExpiry": true}, admin)["id"].(string)
	itemC := testPostCreated(t, env, "/api/items", map[string]any{"sku": "SKU-F2-C", "name": "Barang Seri F2", "itemType": "stock", "baseUomId": "uom-pcs", "hasBatch": true, "hasExpiry": true, "hasSerial": true}, admin)["id"].(string)
	vendor := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PEM-FLOW", "name": "PT Pemasok Alur", "isSupplier": true}, admin)["id"].(string)

	// --- Permissions ---
	t.Run("Permissions", func(t *testing.T) {
		testExpect(t, env, http.MethodGet, "/api/purchase-orders", nil, nil, http.StatusUnauthorized)
		testExpect(t, env, http.MethodGet, "/api/reports/ap-aging", nil, nil, http.StatusUnauthorized)
		testExpect(t, env, http.MethodPost, "/api/purchase-orders", map[string]any{"branchId": "branch-jkt"}, gudang, http.StatusForbidden)
		testExpect(t, env, http.MethodPost, "/api/payments", map[string]any{"branchId": "branch-jkt"}, pembelian, http.StatusForbidden)
		testExpect(t, env, http.MethodPost, "/api/vendor-bills", map[string]any{"branchId": "branch-jkt"}, pembelian, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/reports/ap-aging", nil, pembelian, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/approval-rules", nil, pembelian, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/approvals", nil, pembelian, http.StatusOK)
	})

	// --- Full flow: request -> PO -> receive (batch/serial) -> bill -> pay -> return ---
	var poID, grID, billID, receiptLineB, poLineB, poLineC string
	t.Run("Flow_RequestToReturn", func(t *testing.T) {
		pr := testPostCreated(t, env, "/api/purchase-requests", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-10", "neededDate": "2026-12-20",
			"lines": []map[string]any{{"itemId": itemB, "uomId": "uom-pcs", "qty": "5"}},
		}, pembelian)
		pr = testDocPost(t, env, "/api/purchase-requests", pr, pembelian, "pr-flow")
		if testField(t, pr, "status") != "posted" || testField(t, pr, "orderStatus") != "belum" {
			t.Fatalf("PR posted: %+v", pr)
		}
		prLineID := testList(t, pr, "lines")[0].(map[string]any)["id"].(string)
		po := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-10", "postingDate": "2026-12-10", "vendorId": vendor,
			"paymentTermId": "term-net30", "warehouseId": "wh-jkt-utama", "purchaseRequestId": testField(t, pr, "id"),
			"lines": []map[string]any{
				{"itemId": itemB, "uomId": "uom-pcs", "qty": "5", "unitPrice": "20000", "sourceLineId": prLineID},
				{"itemId": itemC, "uomId": "uom-pcs", "qty": "2", "unitPrice": "50000"},
			},
		}, pembelian)
		po = testDocPost(t, env, "/api/purchase-orders", po, pembelian, "po-flow")
		poID = testField(t, po, "id")
		prNow := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/purchase-requests/"+testField(t, pr, "id"), nil, pembelian, nil), http.StatusOK)
		if testField(t, prNow, "orderStatus") != "penuh" {
			t.Fatalf("PR orderStatus: %+v", prNow)
		}
		poLines := testList(t, po, "lines")
		poLineB = poLines[0].(map[string]any)["id"].(string)
		poLineC = poLines[1].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-10", "postingDate": "2026-12-10", "vendorId": vendor,
			"poId": poID, "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{
				{"poLineId": poLineB, "qtyReceived": "5", "allocations": []map[string]any{{"batchNo": "B1", "expiryDate": "2027-12-31", "baseQty": "5"}}},
				{"poLineId": poLineC, "qtyReceived": "2", "allocations": []map[string]any{{"batchNo": "C1", "serialNo": "SN1", "expiryDate": "2027-12-31", "baseQty": "1"}, {"batchNo": "C1", "serialNo": "SN2", "expiryDate": "2027-12-31", "baseQty": "1"}}},
			},
		}, gudang)
		gr = testDocPost(t, env, "/api/goods-receipts", gr, gudang, "gr-flow")
		grID = testField(t, gr, "id")
		grLines := testList(t, gr, "lines")
		receiptLineB = grLines[0].(map[string]any)["id"].(string)
		receiptLineC := grLines[1].(map[string]any)["id"].(string)
		balB := purchasingBalance(t, env, finance, itemB, "wh-jkt-utama")
		balC := purchasingBalance(t, env, finance, itemC, "wh-jkt-utama")
		if balB == nil || balB["qty"] != "5.000000" || balC == nil || balC["qty"] != "2.000000" {
			t.Fatalf("stock after receipt B=%+v C=%+v", balB, balC)
		}
		testInvariantsOK(t, env, admin)
		bill := testPostCreated(t, env, "/api/vendor-bills", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-11", "postingDate": "2026-12-11", "vendorId": vendor,
			"vendorBillNo": "VB-FLOW", "poId": poID, "paymentTermId": "term-net30",
			"lines": []map[string]any{
				{"itemId": itemB, "uomId": "uom-pcs", "qty": "5", "unitPrice": "20000", "poLineId": poLineB, "receiptLineId": receiptLineB},
				{"itemId": itemC, "uomId": "uom-pcs", "qty": "2", "unitPrice": "50000", "poLineId": poLineC, "receiptLineId": receiptLineC},
			},
		}, finance)
		if testField(t, bill, "matchStatus") != "cocok" || testField(t, bill, "amountPayable") != "200000.00" {
			t.Fatalf("bill: %+v", bill)
		}
		// Pembelian staff cannot post bills.
		testExpect(t, env, http.MethodPost, "/api/vendor-bills/"+testField(t, bill, "id")+"/post", map[string]any{"version": testInt(t, bill, "version")}, pembelian, http.StatusForbidden)
		bill = testDocPost(t, env, "/api/vendor-bills", bill, finance, "vb-flow")
		billID = testField(t, bill, "id")
		pay := testPostCreated(t, env, "/api/payments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-11", "postingDate": "2026-12-11", "vendorId": vendor,
			"kind": "payment", "bankAccountId": "bank-JKT-bank", "amount": "200000",
			"allocations": []map[string]any{{"billId": billID, "amount": "200000"}},
		}, finance)
		testDocPost(t, env, "/api/payments", pay, finance, "pay-flow")
		billNow := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/vendor-bills/"+billID, nil, finance, nil), http.StatusOK)
		if testField(t, billNow, "outstandingAmount") != "0.00" {
			t.Fatalf("bill outstanding after pay: %+v", billNow)
		}
		ret := testPostCreated(t, env, "/api/purchase-returns", map[string]any{
			"receiptId": grID, "reason": "barang rusak", "lines": []map[string]any{{"receiptLineId": receiptLineB, "qty": "2"}},
		}, finance)
		ret = testDocPost(t, env, "/api/purchase-returns", ret, finance, "ret-flow")
		if testField(t, ret, "status") != "posted" {
			t.Fatalf("return: %+v", ret)
		}
		balB = purchasingBalance(t, env, finance, itemB, "wh-jkt-utama")
		if balB["qty"] != "3.000000" {
			t.Fatalf("stock after return: %+v", balB)
		}
		testInvariantsOK(t, env, admin)
	})

	t.Run("PrintChainReports", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/"+poID+"/print", nil, pembelian, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "PESANAN PEMBELIAN") || !strings.Contains(rec.Body.String(), "Terbilang") {
			t.Fatalf("print PO: %d %s", rec.Code, rec.Body.String()[:min(200, rec.Body.Len())])
		}
		rec = doCoreReq(t, env.router, http.MethodGet, "/api/goods-receipts/"+grID+"/print", nil, gudang, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "PENERIMAAN BARANG") {
			t.Fatalf("print GR: %d", rec.Code)
		}
		rec = doCoreReq(t, env.router, http.MethodGet, "/api/vendor-bills/"+billID+"/print", nil, finance, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "TAGIHAN PEMASOK") {
			t.Fatalf("print VB: %d", rec.Code)
		}
		// Draft document shows DRAF watermark.
		draft := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-12", "postingDate": "2026-12-12", "vendorId": vendor,
			"warehouseId": "wh-jkt-utama", "lines": []map[string]any{{"itemId": itemB, "uomId": "uom-pcs", "qty": "1", "unitPrice": "20000"}},
		}, pembelian)
		rec = doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/"+testField(t, draft, "id")+"/print", nil, pembelian, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DRAF") {
			t.Fatalf("draft print watermark missing: %d", rec.Code)
		}
		// Chain.
		ch := doCoreReq(t, env.router, http.MethodGet, "/api/document-chain/purchase_order/"+poID, nil, pembelian, nil)
		if ch.Code != http.StatusOK || !strings.Contains(ch.Body.String(), "goods_receipt") || !strings.Contains(ch.Body.String(), "vendor_bill") {
			t.Fatalf("chain: %d %s", ch.Code, ch.Body.String())
		}
		// Reports.
		testExpect(t, env, http.MethodGet, "/api/reports/ap-aging?asOf=2026-12-31", nil, akuntan, http.StatusOK)
		testExpect(t, env, http.MethodGet, "/api/reports/purchasing?from=2026-12-01&to=2026-12-31", nil, akuntan, http.StatusOK)
		testExpect(t, env, http.MethodGet, "/api/reports/received-not-billed", nil, akuntan, http.StatusOK)
		testExpect(t, env, http.MethodGet, "/api/reports/ordered-not-received", nil, akuntan, http.StatusOK)
		// Branch restriction: SBY-only user cannot read a Jakarta document.
		testExpect(t, env, http.MethodGet, "/api/purchase-orders/"+poID, nil, sbyOnly, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/vendor-bills/"+billID, nil, sbyOnly, http.StatusForbidden)
	})

	t.Run("PartyBankAccount_NeedsApproval", func(t *testing.T) {
		ap := testPostCreated(t, env, "/api/parties/"+vendor+"/bank-accounts", map[string]any{
			"bankName": "Bank Contoh", "accountNumber": "1234567890", "accountHolder": "PT Pemasok Alur", "isDefault": true,
		}, admin)
		if testField(t, ap, "status") != "menunggu" {
			t.Fatalf("bank account approval: %+v", ap)
		}
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/parties/"+vendor+"/bank-accounts", nil, admin, nil)
		var out struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if len(out.Data) != 0 {
			t.Fatalf("bank account must not exist before approval: %+v", out.Data)
		}
		testPost(t, env, "/api/approvals/"+testField(t, ap, "id")+"/decide", map[string]any{"decision": "setujui", "reason": "ok"}, pemilik)
		rec = doCoreReq(t, env.router, http.MethodGet, "/api/parties/"+vendor+"/bank-accounts", nil, admin, nil)
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if len(out.Data) != 1 || out.Data[0]["bankName"] != "Bank Contoh" {
			t.Fatalf("bank account after approval: %s", rec.Body.String())
		}
	})
}

func TestPurchasingAdditionalFlows(t *testing.T) {
	env := setupPurchasingTestEnv(t)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	pembelian := testCreateUser(t, env, admin, "Staf Pembelian", "pembelian.f2x@sirkula.local", "BeliPass123!", []string{"role-pembelian"}, []string{"branch-jkt", "branch-sby"})
	gudang := testCreateUser(t, env, admin, "Staf Gudang", "gudang.f2x@sirkula.local", "GudangPass123!", []string{"role-gudang"}, []string{"branch-jkt", "branch-sby"})
	finance := testCreateUser(t, env, admin, "Staf Finance", "finance.f2x@sirkula.local", "FinPass123!", []string{"role-finance"}, []string{"branch-jkt", "branch-sby"})
	akuntan := testCreateUser(t, env, admin, "Akuntan", "akuntan.f2x@sirkula.local", "AkunPass123!", []string{"role-akuntan"}, []string{"branch-jkt", "branch-sby"})

	item := testPostCreated(t, env, "/api/items", map[string]any{"sku": "SKU-F2X-A", "name": "Barang Tambahan F2", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	vendor := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PEM-F2X", "name": "PT Pemasok Tambahan", "isSupplier": true}, admin)["id"].(string)

	createPO := func(t *testing.T, qty, price string, extra map[string]any) map[string]any {
		t.Helper()
		body := map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"paymentTermId": "term-net30", "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": qty, "unitPrice": price}},
		}
		for k, v := range extra {
			body[k] = v
		}
		return testPostCreated(t, env, "/api/purchase-orders", body, pembelian)
	}

	t.Run("TermsTemplate_Snapshot", func(t *testing.T) {
		tpl := testPostCreated(t, env, "/api/terms-templates", map[string]any{"code": "TT-F2X", "name": "Syarat F2", "content": "Barang tidak dapat dikembalikan tanpa surat jalan."}, admin)
		po := createPO(t, "1", "10000", map[string]any{"termsTemplateId": testField(t, tpl, "id")})
		if testField(t, po, "termsText") != "Barang tidak dapat dikembalikan tanpa surat jalan." {
			t.Fatalf("terms snapshot: %+v", po)
		}
		// Mengubah template tidak mengubah dokumen lama.
		testExpect(t, env, http.MethodPut, "/api/terms-templates/"+testField(t, tpl, "id"), map[string]any{"code": "TT-F2X", "name": "Syarat F2", "content": "Isi baru"}, admin, http.StatusOK)
		poNow := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/"+testField(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		if testField(t, poNow, "termsText") != "Barang tidak dapat dikembalikan tanpa surat jalan." {
			t.Fatalf("terms must stay snapshot: %+v", poNow)
		}
	})

	t.Run("PO_Copy_ShortClose_Reopen_LastPrice", func(t *testing.T) {
		po := createPO(t, "3", "25000", nil)
		po = testDocPost(t, env, "/api/purchase-orders", po, pembelian, "po-f2x")
		copied := testPostCreated(t, env, "/api/purchase-orders/"+testField(t, po, "id")+"/copy", map[string]any{}, pembelian)
		if testField(t, copied, "status") != "draft" || testField(t, copied, "id") == testField(t, po, "id") {
			t.Fatalf("copy PO: %+v", copied)
		}
		sc := testPost(t, env, "/api/purchase-orders/"+testField(t, po, "id")+"/short-close", map[string]any{"version": testInt(t, po, "version"), "reason": "sisa tidak diterima"}, pembelian)
		if sc["shortClosed"] != true {
			t.Fatalf("short close: %+v", sc)
		}
		ro := testPost(t, env, "/api/purchase-orders/"+testField(t, po, "id")+"/reopen", map[string]any{"version": testInt(t, sc, "version"), "reason": "dibuka lagi"}, pembelian)
		if ro["shortClosed"] != false {
			t.Fatalf("reopen: %+v", ro)
		}
		lp := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/last-price?vendorId="+vendor+"&itemId="+item, nil, pembelian, nil), http.StatusOK)
		if lp["found"] != true || lp["unitPrice"] != "25000.00" {
			t.Fatalf("last price: %+v", lp)
		}
	})

	t.Run("GR_Inspect_Quarantine", func(t *testing.T) {
		po := createPO(t, "3", "12000", nil)
		po = testDocPost(t, env, "/api/purchase-orders", po, pembelian, "po-insp")
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"poId": testField(t, po, "id"), "warehouseId": "wh-jkt-utama", "inspectionRequired": true, "inspectionWarehouseId": "wh-jkt-karantina",
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "3"}},
		}, gudang)
		gr = testDocPost(t, env, "/api/goods-receipts", gr, gudang, "gr-insp")
		balQ := purchasingBalance(t, env, finance, item, "wh-jkt-karantina")
		if balQ == nil || balQ["qty"] != "3.000000" {
			t.Fatalf("quarantine stock after GR: %+v", balQ)
		}
		lineID := testList(t, gr, "lines")[0].(map[string]any)["id"].(string)
		insp := testPost(t, env, "/api/goods-receipts/"+testField(t, gr, "id")+"/inspect", map[string]any{
			"version": testInt(t, gr, "version"), "postingDate": "2026-12-15",
			"lines": []map[string]any{{"lineId": lineID, "decision": "lulus", "reason": "sesuai"}},
		}, gudang)
		if testField(t, insp, "status") != "posted" {
			t.Fatalf("inspect: %+v", insp)
		}
		balU := purchasingBalance(t, env, finance, item, "wh-jkt-utama")
		if balU == nil || balU["qty"] != "3.000000" {
			t.Fatalf("stock after inspect: %+v", balU)
		}
		balQ = purchasingBalance(t, env, finance, item, "wh-jkt-karantina")
		if balQ != nil && balQ["qty"] != "0.000000" {
			t.Fatalf("quarantine must be empty: %+v", balQ)
		}
		testInvariantsOK(t, env, admin)
	})

	t.Run("Bill_Hold_DebitNote", func(t *testing.T) {
		po := createPO(t, "2", "50000", nil)
		po = testDocPost(t, env, "/api/purchase-orders", po, pembelian, "po-dn")
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"poId": testField(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "2"}},
		}, gudang)
		gr = testDocPost(t, env, "/api/goods-receipts", gr, gudang, "gr-dn")
		bill := testPostCreated(t, env, "/api/vendor-bills", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"vendorBillNo": "VB-F2X-DN", "poId": testField(t, po, "id"),
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "2", "unitPrice": "50000", "poLineId": poLine, "receiptLineId": testList(t, gr, "lines")[0].(map[string]any)["id"].(string)}},
		}, finance)
		bill = testDocPost(t, env, "/api/vendor-bills", bill, finance, "vb-dn")
		held := testPost(t, env, "/api/vendor-bills/"+testField(t, bill, "id")+"/hold", map[string]any{"version": testInt(t, bill, "version"), "hold": true, "reason": "cek mutu"}, finance)
		if held["paymentHold"] != true {
			t.Fatalf("bill hold: %+v", held)
		}
		// Tagihan ditahan tidak dapat dialokasikan.
		testExpect(t, env, http.MethodPost, "/api/payments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"kind": "payment", "bankAccountId": "bank-JKT-bank", "amount": "100000",
			"allocations": []map[string]any{{"billId": testField(t, bill, "id"), "amount": "100000"}},
		}, finance, http.StatusConflict)
		// Debit note mengurangi utang tagihan.
		dn := testPostCreated(t, env, "/api/debit-notes", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"billId": testField(t, bill, "id"), "direction": "debit", "reason": "koreksi harga",
			"lines": []map[string]any{{"description": "Koreksi harga", "qty": "1", "unitPrice": "10000"}},
		}, finance)
		dn = testDocPost(t, env, "/api/debit-notes", dn, finance, "dn-f2x")
		if testField(t, dn, "grandTotal") != "10000.00" {
			t.Fatalf("debit note: %+v", dn)
		}
		billNow := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/vendor-bills/"+testField(t, bill, "id"), nil, finance, nil), http.StatusOK)
		if testField(t, billNow, "outstandingAmount") != "90000.00" {
			t.Fatalf("bill after debit note: %+v", billNow)
		}
		testInvariantsOK(t, env, admin)
	})

	t.Run("SupplierBlock_Payments", func(t *testing.T) {
		st := mustDataMap(t, doCoreReq(t, env.router, http.MethodPut, "/api/parties/"+vendor+"/supplier-setting", map[string]any{
			"requirePo": true, "requireReceipt": true, "matchTolerance": "0.00", "blockType": "payments", "blockReason": "tunggu klarifikasi", "blockUntil": "",
		}, admin, nil), http.StatusOK)
		if testField(t, st, "blockType") != "payments" {
			t.Fatalf("supplier setting: %+v", st)
		}
		pay := testPostCreated(t, env, "/api/payments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"kind": "advance", "bankAccountId": "bank-JKT-bank", "amount": "50000",
		}, finance)
		testExpect(t, env, http.MethodPost, "/api/payments/"+testField(t, pay, "id")+"/post", map[string]any{"version": testInt(t, pay, "version")}, finance, http.StatusConflict)
		testExpect(t, env, http.MethodPut, "/api/parties/"+vendor+"/supplier-setting", map[string]any{
			"requirePo": true, "requireReceipt": true, "matchTolerance": "0.00", "blockType": "none", "blockReason": "", "blockUntil": "",
		}, admin, http.StatusOK)
		testPostIdem(t, env, "/api/payments/"+testField(t, pay, "id")+"/post", map[string]any{"version": testInt(t, pay, "version")}, finance, "pay-block")
		testInvariantsOK(t, env, admin)
	})

	t.Run("CashAndTransferRequest", func(t *testing.T) {
		ct := testPostCreated(t, env, "/api/cash-transfers", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15",
			"fromBankAccountId": "bank-JKT-kas", "toBankAccountId": "bank-JKT-bank", "amount": "100000", "fee": "0", "feeAccountId": "", "description": "setor kas",
		}, finance)
		ct = testDocPost(t, env, "/api/cash-transfers", ct, finance, "ct-f2x")
		if testField(t, ct, "status") != "posted" {
			t.Fatalf("cash transfer: %+v", ct)
		}
		cx := testPostCreated(t, env, "/api/cash-transactions", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15",
			"bankAccountId": "bank-JKT-bank", "direction": "masuk", "amount": "50000", "offsetAccountId": "acc-4-9000", "description": "pendapatan lain",
		}, finance)
		cx = testDocPost(t, env, "/api/cash-transactions", cx, finance, "cx-f2x")
		if testField(t, cx, "status") != "posted" {
			t.Fatalf("cash transaction: %+v", cx)
		}
		tr := testPostCreated(t, env, "/api/transfer-requests", map[string]any{
			"requesterBranchId": "branch-jkt", "sourceBranchId": "branch-jkt", "fromWarehouseId": "wh-jkt-utama", "toWarehouseId": "wh-jkt-karantina",
			"docDate": "2026-12-15", "lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "1"}},
		}, gudang)
		tr = testDocPost(t, env, "/api/transfer-requests", tr, gudang, "tr-f2x")
		if testField(t, tr, "status") != "posted" {
			t.Fatalf("transfer request: %+v", tr)
		}
		st := testPostCreated(t, env, "/api/transfer-requests/"+testField(t, tr, "id")+"/create-transfer", map[string]any{}, gudang)
		if testField(t, st, "status") != "draft" {
			t.Fatalf("stock transfer from request: %+v", st)
		}
		testInvariantsOK(t, env, admin)
	})

	t.Run("ApprovalRule_Update", func(t *testing.T) {
		rule := testPostCreated(t, env, "/api/approval-rules", map[string]any{"docType": "cash_transfer", "minAmount": "1000000000", "roleId": "role-pemilik"}, admin)
		updated := mustDataMap(t, doCoreReq(t, env.router, http.MethodPut, "/api/approval-rules/"+testField(t, rule, "id"), map[string]any{
			"docType": "cash_transfer", "minAmount": "2000000000", "roleId": "role-pemilik", "active": true,
		}, admin, nil), http.StatusOK)
		if testField(t, updated, "minAmount") != "2000000000.00" {
			t.Fatalf("approval rule update: %+v", updated)
		}
		_ = akuntan
	})

	t.Run("PUR08_ServiceBill_Withholding", func(t *testing.T) {
		wt := testPostCreated(t, env, "/api/withholding-types", map[string]any{
			"code": "PPh23-SVC", "name": "PPh 23 Jasa", "ratePercent": "2", "accountId": "acc-2-1310", "effectiveFrom": "2026-01-01",
		}, akuntan)
		bill := testPostCreated(t, env, "/api/vendor-bills", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"vendorBillNo": "VB-SVC-01", "paymentTermId": "term-net30", "withholdingTypeId": testField(t, wt, "id"),
			"lines": []map[string]any{{"description": "Jasa konsultasi", "qty": "1", "unitPrice": "1000000", "accountId": "acc-5-9000"}},
		}, finance)
		if testField(t, bill, "matchStatus") != "tidak_berlaku" || testField(t, bill, "withholdingAmount") != "20000.00" || testField(t, bill, "amountPayable") != "980000.00" {
			t.Fatalf("service bill with PPh: %+v", bill)
		}
		bill = testDocPost(t, env, "/api/vendor-bills", bill, finance, "vb-svc-01")
		if testField(t, bill, "status") != "posted" || testField(t, bill, "outstandingAmount") != "980000.00" {
			t.Fatalf("service bill posted: %+v", bill)
		}
		testInvariantsOK(t, env, admin)
	})
}
