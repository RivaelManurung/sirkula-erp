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

func setupF2TestEnv(t *testing.T) *testEnv {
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
	if err := db.SeedF0(ctx, migConn, db.SeedOptions{
		AdminName:     "Admin Sirkula",
		AdminEmail:    adminEmail,
		AdminPassword: adminPass,
	}); err != nil {
		t.Fatalf("seed f0: %v", err)
	}
	if err := db.SeedF1(ctx, migConn); err != nil {
		t.Fatalf("seed f1: %v", err)
	}
	// Run SeedF2 twice to verify idempotency.
	if err := db.SeedF2(ctx, migConn); err != nil {
		t.Fatalf("seed f2 first: %v", err)
	}
	if err := db.SeedF2(ctx, migConn); err != nil {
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

func f2CreateUser(t *testing.T, env *testEnv, admin *http.Cookie, name, email, pass string, roles, branches []string) *http.Cookie {
	t.Helper()
	mustDataMap(t, doF1Req(t, env.router, http.MethodPost, "/api/users", map[string]any{
		"name": name, "email": email, "password": pass, "roleIds": roles, "branchIds": branches, "reason": "uji F2",
	}, admin, nil), http.StatusCreated)
	return loginCookie(t, env.router, email, pass)
}

func f2Field(t *testing.T, m map[string]any, key string) string {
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

func f2Sub(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("object %s missing in %+v", key, m)
	}
	return v
}

func f2List(t *testing.T, m map[string]any, key string) []any {
	t.Helper()
	v, ok := m[key].([]any)
	if !ok {
		t.Fatalf("array %s missing in %+v", key, m)
	}
	return v
}

func f2Post(t *testing.T, env *testEnv, path string, body any, cookie *http.Cookie) map[string]any {
	t.Helper()
	return mustDataMap(t, doF1Req(t, env.router, http.MethodPost, path, body, cookie, nil), http.StatusOK)
}

func f2PostCreated(t *testing.T, env *testEnv, path string, body any, cookie *http.Cookie) map[string]any {
	t.Helper()
	return mustDataMap(t, doF1Req(t, env.router, http.MethodPost, path, body, cookie, nil), http.StatusCreated)
}

func f2PostIdem(t *testing.T, env *testEnv, path string, body any, cookie *http.Cookie, key string) map[string]any {
	t.Helper()
	return mustDataMap(t, doF1Req(t, env.router, http.MethodPost, path, body, cookie, map[string]string{"Idempotency-Key": key}), http.StatusOK)
}

func f2Expect(t *testing.T, env *testEnv, method, path string, body any, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
	t.Helper()
	rec := doF1Req(t, env.router, method, path, body, cookie, nil)
	if rec.Code != want {
		t.Fatalf("%s %s: want %d got %d: %s", method, path, want, rec.Code, rec.Body.String())
	}
	return rec
}

func f2Int(t *testing.T, m map[string]any, key string) int {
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

func f2InvariantsOK(t *testing.T, env *testEnv, cookie *http.Cookie) {
	t.Helper()
	rec := doF1Req(t, env.router, http.MethodGet, "/api/system/invariants", nil, cookie, nil)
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

func f2ApprovePending(t *testing.T, env *testEnv, approver *http.Cookie, docType, docID string) {
	t.Helper()
	rec := doF1Req(t, env.router, http.MethodGet, "/api/approvals?status=menunggu&docType="+docType, nil, approver, nil)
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
			f2Post(t, env, "/api/approvals/"+id+"/decide", map[string]any{"decision": "setujui", "reason": "ok"}, approver)
			return
		}
	}
	t.Fatalf("no pending approval for %s %s", docType, docID)
}

func f2DocPost(t *testing.T, env *testEnv, base string, doc map[string]any, cookie *http.Cookie, idem string) map[string]any {
	t.Helper()
	id := f2Field(t, doc, "id")
	sub := f2Post(t, env, base+"/"+id+"/submit", map[string]any{"version": f2Int(t, doc, "version")}, cookie)
	return f2PostIdem(t, env, base+"/"+id+"/post", map[string]any{"version": f2Int(t, sub, "version")}, cookie, idem)
}

func f2Balance(t *testing.T, env *testEnv, cookie *http.Cookie, itemID, warehouseID string) map[string]any {
	t.Helper()
	rec := doF1Req(t, env.router, http.MethodGet, "/api/inventory/balances?itemId="+itemID+"&warehouseId="+warehouseID, nil, cookie, nil)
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

func TestPhaseF2_Acceptance(t *testing.T) {
	env := setupF2TestEnv(t)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	pembelian := f2CreateUser(t, env, admin, "Staf Pembelian", "pembelian.f2@sirkula.local", "BeliPass123!", []string{"role-pembelian"}, []string{"branch-jkt", "branch-sby"})
	gudang := f2CreateUser(t, env, admin, "Staf Gudang", "gudang.f2@sirkula.local", "GudangPass123!", []string{"role-gudang"}, []string{"branch-jkt", "branch-sby"})
	finance := f2CreateUser(t, env, admin, "Staf Finance", "finance.f2@sirkula.local", "FinPass123!", []string{"role-finance"}, []string{"branch-jkt", "branch-sby"})
	pemilik := f2CreateUser(t, env, admin, "Pemilik", "pemilik.f2@sirkula.local", "OwnerPass123!", []string{"role-pemilik"}, []string{"branch-jkt", "branch-sby"})
	akuntan := f2CreateUser(t, env, admin, "Akuntan", "akuntan.f2@sirkula.local", "AkunPass123!", []string{"role-akuntan"}, []string{"branch-jkt", "branch-sby"})

	itemA := f2PostCreated(t, env, "/api/items", map[string]any{"sku": "SKU-F2-A", "name": "Barang F2 A", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	vendor := f2PostCreated(t, env, "/api/parties", map[string]any{"code": "PEM-F2", "name": "PT Pemasok Uji F2", "isSupplier": true}, admin)["id"].(string)

	// Approval rule for purchase orders above 15.000.000 must be approved by pemilik.
	f2PostCreated(t, env, "/api/approval-rules", map[string]any{"docType": "purchase_order", "minAmount": "15000000", "roleId": "role-pemilik"}, admin)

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
		return f2PostCreated(t, env, poBase, body, pembelian)
	}

	t.Run("AC42_ChargeAddsToStock", func(t *testing.T) {
		po := createPO(t, "10", "100000", map[string]any{"charges": []map[string]any{{"description": "Ongkir", "amount": "50000", "addsToStock": true, "addsToPayable": true}}})
		if f2Field(t, po, "grandTotal") != "1050000.00" {
			t.Fatalf("po grandTotal: %v", po["grandTotal"])
		}
		po = f2DocPost(t, env, poBase, po, pembelian, "po-ac42")
		lines := f2List(t, po, "lines")
		lineID := lines[0].(map[string]any)["id"].(string)
		gr := f2PostCreated(t, env, grBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-05", "postingDate": "2026-12-05", "vendorId": vendor,
			"poId": f2Field(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": lineID, "qtyReceived": "10"}},
		}, gudang)
		gr = f2DocPost(t, env, grBase, gr, gudang, "gr-ac42")
		bal := f2Balance(t, env, finance, itemA, "wh-jkt-utama")
		if bal == nil || bal["qty"] != "10.000000" {
			t.Fatalf("balance: %+v", bal)
		}
		if bal["value"] != "1050000.00" || bal["avgCost"] != "105000.000000" {
			t.Fatalf("AC-42 value/avg: %+v", bal)
		}
		f2InvariantsOK(t, env, admin)
	})

	t.Run("AC05_PartialReceipt_ThreeWayMatch", func(t *testing.T) {
		po := f2DocPost(t, env, poBase, createPO(t, "100", "100000", nil), pembelian, "po-ac05")
		lineID := f2List(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := f2PostCreated(t, env, grBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-06", "postingDate": "2026-12-06", "vendorId": vendor,
			"poId": f2Field(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": lineID, "qtyReceived": "60"}},
		}, gudang)
		f2DocPost(t, env, grBase, gr, gudang, "gr-ac05")
		bal := f2Balance(t, env, finance, itemA, "wh-jkt-utama")
		if bal["qty"] != "70.000000" {
			t.Fatalf("stock after receive 60: %+v", bal)
		}
		bill := f2PostCreated(t, env, vbBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-06", "postingDate": "2026-12-06", "vendorId": vendor,
			"vendorBillNo": "VB-AC05", "poId": f2Field(t, po, "id"), "paymentTermId": "term-net30",
			"lines": []map[string]any{{"itemId": itemA, "uomId": "uom-pcs", "qty": "100", "unitPrice": "100000", "poLineId": lineID}},
		}, finance)
		if f2Field(t, bill, "matchStatus") != "selisih" {
			t.Fatalf("expected selisih: %+v", bill)
		}
		// Cannot post before approval.
		sub := f2Post(t, env, vbBase+"/"+f2Field(t, bill, "id")+"/submit", map[string]any{"version": f2Int(t, bill, "version")}, finance)
		if f2Field(t, sub, "status") != "pending_approval" {
			t.Fatalf("expected pending_approval: %+v", sub)
		}
		f2Expect(t, env, http.MethodPost, vbBase+"/"+f2Field(t, bill, "id")+"/post", map[string]any{"version": f2Int(t, sub, "version")}, finance, http.StatusConflict)
		f2ApprovePending(t, env, pemilik, "vendor_bill", f2Field(t, bill, "id"))
		billNow := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, vbBase+"/"+f2Field(t, bill, "id"), nil, finance, nil), http.StatusOK)
		billNow = f2PostIdem(t, env, vbBase+"/"+f2Field(t, bill, "id")+"/post", map[string]any{"version": f2Int(t, billNow, "version")}, finance, "vb-ac05")
		if f2Field(t, billNow, "status") != "posted" || f2Field(t, billNow, "amountPayable") != "10000000.00" {
			t.Fatalf("bill posted: %+v", billNow)
		}
		// Stock not changed by the bill.
		bal = f2Balance(t, env, finance, itemA, "wh-jkt-utama")
		if bal["qty"] != "70.000000" {
			t.Fatalf("stock changed by bill: %+v", bal)
		}
		poNow := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, poBase+"/"+f2Field(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		if f2Field(t, poNow, "receiveStatus") != "sebagian" {
			t.Fatalf("PO receiveStatus: %+v", poNow)
		}
		// Remaining PO qty = 40.
		pl := f2List(t, poNow, "lines")[0].(map[string]any)
		if pl["qtyReceived"] != "60.000000" {
			t.Fatalf("PO line qtyReceived: %+v", pl)
		}
		f2InvariantsOK(t, env, admin)
	})

	t.Run("AC14_AC15_TaxSnapshot", func(t *testing.T) {
		po := createPO(t, "1", "1000000", map[string]any{"lines": []map[string]any{{"itemId": itemA, "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000000", "taxCodeId": "tax-ppn-umum"}}})
		ln := f2List(t, po, "lines")[0].(map[string]any)
		if ln["taxBase"] != "916666.67" || ln["taxAmount"] != "110000.00" || f2Field(t, po, "grandTotal") != "1110000.00" {
			t.Fatalf("AC-14 tax: %+v", ln)
		}
		po = f2DocPost(t, env, poBase, po, pembelian, "po-ac14")
		// AC-15: add a new rate effective later; existing PO must keep its snapshot.
		f2PostCreated(t, env, "/api/tax-codes/tax-ppn-umum/rates", map[string]any{"ratePercent": "15", "dppNumerator": 1, "dppDenominator": 1, "effectiveFrom": "2027-01-01", "verified": false}, akuntan)
		poNow := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, poBase+"/"+f2Field(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		ln2 := f2List(t, poNow, "lines")[0].(map[string]any)
		if ln2["taxAmount"] != "110000.00" || f2Field(t, poNow, "grandTotal") != "1110000.00" {
			t.Fatalf("AC-15 old PO changed: %+v", ln2)
		}
	})

	t.Run("AC41_ReviseLinesAndReapproval", func(t *testing.T) {
		po := createPO(t, "200", "100000", nil) // 20.000.000 > threshold
		po = f2Post(t, env, poBase+"/"+f2Field(t, po, "id")+"/submit", map[string]any{"version": f2Int(t, po, "version")}, pembelian)
		if f2Field(t, po, "status") != "pending_approval" {
			t.Fatalf("expected pending approval for big PO: %+v", po)
		}
		f2ApprovePending(t, env, pemilik, "purchase_order", f2Field(t, po, "id"))
		po = mustDataMap(t, doF1Req(t, env.router, http.MethodGet, poBase+"/"+f2Field(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		po = f2PostIdem(t, env, poBase+"/"+f2Field(t, po, "id")+"/post", map[string]any{"version": f2Int(t, po, "version")}, pembelian, "po-ac41")
		lineID := f2List(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := f2PostCreated(t, env, grBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-07", "postingDate": "2026-12-07", "vendorId": vendor,
			"poId": f2Field(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": lineID, "qtyReceived": "60"}},
		}, gudang)
		f2DocPost(t, env, grBase, gr, gudang, "gr-ac41")
		po = mustDataMap(t, doF1Req(t, env.router, http.MethodGet, poBase+"/"+f2Field(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		revise := func(qty string) *httptest.ResponseRecorder {
			return doF1Req(t, env.router, http.MethodPost, poBase+"/"+f2Field(t, po, "id")+"/revise-lines", map[string]any{
				"version": f2Int(t, po, "version"), "reason": "ubah qty",
				"lines": []map[string]any{{"id": lineID, "itemId": itemA, "uomId": "uom-pcs", "qty": qty, "unitPrice": "100000"}},
			}, pembelian, nil)
		}
		if rec := revise("50"); rec.Code != http.StatusConflict {
			t.Fatalf("revise below received must fail: %d %s", rec.Code, rec.Body.String())
		}
		rev := mustDataMap(t, revise("160"), http.StatusOK)
		if f2Field(t, rev, "status") != "pending_approval" || f2Field(t, rev, "grandTotal") != "16000000.00" {
			t.Fatalf("revise 160: %+v", rev)
		}
		f2ApprovePending(t, env, pemilik, "purchase_order", f2Field(t, po, "id"))
		poNow := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, poBase+"/"+f2Field(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		if f2Field(t, poNow, "status") != "posted" {
			t.Fatalf("PO should be posted after reapproval: %+v", poNow)
		}
		f2InvariantsOK(t, env, admin)
	})

	t.Run("AC40_PaymentWithPPhAndRelease", func(t *testing.T) {
		po := f2DocPost(t, env, poBase, createPO(t, "1", "1000000", nil), pembelian, "po-ac40")
		lineID := f2List(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := f2PostCreated(t, env, grBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-08", "postingDate": "2026-12-08", "vendorId": vendor,
			"poId": f2Field(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": lineID, "qtyReceived": "1"}},
		}, gudang)
		f2DocPost(t, env, grBase, gr, gudang, "gr-ac40")
		bill := f2PostCreated(t, env, vbBase, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-08", "postingDate": "2026-12-08", "vendorId": vendor,
			"vendorBillNo": "VB-AC40", "poId": f2Field(t, po, "id"), "paymentTermId": "term-net30",
			"lines": []map[string]any{{"itemId": itemA, "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000000", "poLineId": lineID}},
		}, finance)
		if f2Field(t, bill, "matchStatus") != "cocok" {
			t.Fatalf("expected cocok: %+v", bill)
		}
		bill = f2DocPost(t, env, vbBase, bill, finance, "vb-ac40")
		// Withholding type (PPh) created by akuntan.
		wt := f2PostCreated(t, env, "/api/withholding-types", map[string]any{"code": "PPh23", "name": "PPh Pasal 23", "ratePercent": "2", "accountId": "acc-2-1310", "effectiveFrom": "2026-01-01"}, akuntan)
		pay := f2PostCreated(t, env, "/api/payments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-08", "postingDate": "2026-12-08", "vendorId": vendor,
			"kind": "payment", "bankAccountId": "bank-JKT-bank", "amount": "1000000",
			"deductions": []map[string]any{
				{"type": "pph", "amount": "20000", "withholdingTypeId": f2Field(t, wt, "id")},
				{"type": "bank_fee", "amount": "5000", "accountId": "acc-5-9000"},
			},
			"allocations": []map[string]any{{"billId": f2Field(t, bill, "id"), "amount": "1000000"}},
		}, finance)
		if f2Field(t, pay, "bankAmount") != "985000.00" {
			t.Fatalf("bankAmount: %+v", pay)
		}
		pay = f2DocPost(t, env, "/api/payments", pay, finance, "pay-ac40")
		billNow := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, vbBase+"/"+f2Field(t, bill, "id"), nil, finance, nil), http.StatusOK)
		if f2Field(t, billNow, "outstandingAmount") != "0.00" || f2Field(t, billNow, "paymentStatus") != "lunas" {
			t.Fatalf("bill after payment: %+v", billNow)
		}
		f2InvariantsOK(t, env, admin)
		alloc := f2List(t, pay, "allocations")[0].(map[string]any)
		payAfter := f2Post(t, env, "/api/payment-allocations/"+alloc["id"].(string)+"/release", map[string]any{"reason": "salah alokasi"}, finance)
		if f2Field(t, payAfter, "unallocatedAmount") != "1000000.00" {
			t.Fatalf("payment after release: %+v", payAfter)
		}
		billNow = mustDataMap(t, doF1Req(t, env.router, http.MethodGet, vbBase+"/"+f2Field(t, bill, "id"), nil, finance, nil), http.StatusOK)
		if f2Field(t, billNow, "outstandingAmount") != "1000000.00" {
			t.Fatalf("bill after release: %+v", billNow)
		}
		f2InvariantsOK(t, env, admin)
		// Alokasi ulang setelah pelepasan memakai uang muka yang dikembalikan.
		realloc := f2Post(t, env, "/api/payments/"+f2Field(t, pay, "id")+"/allocate", map[string]any{
			"version":     f2Int(t, payAfter, "version"),
			"allocations": []map[string]any{{"billId": f2Field(t, bill, "id"), "amount": "1000000"}},
		}, finance)
		if f2Field(t, realloc, "unallocatedAmount") != "0.00" {
			t.Fatalf("payment after reallocate: %+v", realloc)
		}
		billNow = mustDataMap(t, doF1Req(t, env.router, http.MethodGet, vbBase+"/"+f2Field(t, bill, "id"), nil, finance, nil), http.StatusOK)
		if f2Field(t, billNow, "outstandingAmount") != "0.00" || f2Field(t, billNow, "paymentStatus") != "lunas" {
			t.Fatalf("bill after reallocate: %+v", billNow)
		}
		f2InvariantsOK(t, env, admin)
	})

	t.Run("AC10_SelfApprovalRejected", func(t *testing.T) {
		both := f2CreateUser(t, env, admin, "Pembelian Pemilik", "both.f2@sirkula.local", "BothPass123!", []string{"role-pembelian", "role-pemilik"}, []string{"branch-jkt"})
		po := createPO(t, "200", "100000", nil)
		sub := f2Post(t, env, poBase+"/"+f2Field(t, po, "id")+"/submit", map[string]any{"version": f2Int(t, po, "version")}, both)
		if f2Field(t, sub, "status") != "pending_approval" {
			t.Fatalf("expected pending: %+v", sub)
		}
		rec := doF1Req(t, env.router, http.MethodGet, "/api/approvals?status=menunggu&docType=purchase_order", nil, both, nil)
		var out struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		var apprID string
		for _, a := range out.Data {
			if a["docId"] == f2Field(t, po, "id") {
				apprID, _ = a["id"].(string)
			}
		}
		if apprID == "" {
			t.Fatalf("approval request not listed for creator: %s", rec.Body.String())
		}
		dec := doF1Req(t, env.router, http.MethodPost, "/api/approvals/"+apprID+"/decide", map[string]any{"decision": "setujui", "reason": "sendiri"}, both, nil)
		if dec.Code != http.StatusForbidden {
			t.Fatalf("self approval must be forbidden: %d %s", dec.Code, dec.Body.String())
		}
	})
}

func TestPhaseF2_FlowAndPermissions(t *testing.T) {
	env := setupF2TestEnv(t)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	pembelian := f2CreateUser(t, env, admin, "Staf Pembelian", "pembelian.f2@sirkula.local", "BeliPass123!", []string{"role-pembelian"}, []string{"branch-jkt", "branch-sby"})
	gudang := f2CreateUser(t, env, admin, "Staf Gudang", "gudang.f2@sirkula.local", "GudangPass123!", []string{"role-gudang"}, []string{"branch-jkt", "branch-sby"})
	finance := f2CreateUser(t, env, admin, "Staf Finance", "finance.f2@sirkula.local", "FinPass123!", []string{"role-finance"}, []string{"branch-jkt", "branch-sby"})
	pemilik := f2CreateUser(t, env, admin, "Pemilik", "pemilik.f2@sirkula.local", "OwnerPass123!", []string{"role-pemilik"}, []string{"branch-jkt", "branch-sby"})
	akuntan := f2CreateUser(t, env, admin, "Akuntan", "akuntan.f2@sirkula.local", "AkunPass123!", []string{"role-akuntan"}, []string{"branch-jkt", "branch-sby"})
	sbyOnly := f2CreateUser(t, env, admin, "Pembelian SBY", "sby.f2@sirkula.local", "SbyPass123!", []string{"role-pembelian"}, []string{"branch-sby"})

	itemB := f2PostCreated(t, env, "/api/items", map[string]any{"sku": "SKU-F2-B", "name": "Barang Batch F2", "itemType": "stock", "baseUomId": "uom-pcs", "hasBatch": true, "hasExpiry": true}, admin)["id"].(string)
	itemC := f2PostCreated(t, env, "/api/items", map[string]any{"sku": "SKU-F2-C", "name": "Barang Seri F2", "itemType": "stock", "baseUomId": "uom-pcs", "hasBatch": true, "hasExpiry": true, "hasSerial": true}, admin)["id"].(string)
	vendor := f2PostCreated(t, env, "/api/parties", map[string]any{"code": "PEM-FLOW", "name": "PT Pemasok Alur", "isSupplier": true}, admin)["id"].(string)

	// --- Permissions ---
	t.Run("Permissions", func(t *testing.T) {
		f2Expect(t, env, http.MethodGet, "/api/purchase-orders", nil, nil, http.StatusUnauthorized)
		f2Expect(t, env, http.MethodGet, "/api/reports/ap-aging", nil, nil, http.StatusUnauthorized)
		f2Expect(t, env, http.MethodPost, "/api/purchase-orders", map[string]any{"branchId": "branch-jkt"}, gudang, http.StatusForbidden)
		f2Expect(t, env, http.MethodPost, "/api/payments", map[string]any{"branchId": "branch-jkt"}, pembelian, http.StatusForbidden)
		f2Expect(t, env, http.MethodPost, "/api/vendor-bills", map[string]any{"branchId": "branch-jkt"}, pembelian, http.StatusForbidden)
		f2Expect(t, env, http.MethodGet, "/api/reports/ap-aging", nil, pembelian, http.StatusForbidden)
		f2Expect(t, env, http.MethodGet, "/api/approval-rules", nil, pembelian, http.StatusForbidden)
		f2Expect(t, env, http.MethodGet, "/api/approvals", nil, pembelian, http.StatusOK)
	})

	// --- Full flow: request -> PO -> receive (batch/serial) -> bill -> pay -> return ---
	var poID, grID, billID, receiptLineB, poLineB, poLineC string
	t.Run("Flow_RequestToReturn", func(t *testing.T) {
		pr := f2PostCreated(t, env, "/api/purchase-requests", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-10", "neededDate": "2026-12-20",
			"lines": []map[string]any{{"itemId": itemB, "uomId": "uom-pcs", "qty": "5"}},
		}, pembelian)
		pr = f2DocPost(t, env, "/api/purchase-requests", pr, pembelian, "pr-flow")
		if f2Field(t, pr, "status") != "posted" || f2Field(t, pr, "orderStatus") != "belum" {
			t.Fatalf("PR posted: %+v", pr)
		}
		prLineID := f2List(t, pr, "lines")[0].(map[string]any)["id"].(string)
		po := f2PostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-10", "postingDate": "2026-12-10", "vendorId": vendor,
			"paymentTermId": "term-net30", "warehouseId": "wh-jkt-utama", "purchaseRequestId": f2Field(t, pr, "id"),
			"lines": []map[string]any{
				{"itemId": itemB, "uomId": "uom-pcs", "qty": "5", "unitPrice": "20000", "sourceLineId": prLineID},
				{"itemId": itemC, "uomId": "uom-pcs", "qty": "2", "unitPrice": "50000"},
			},
		}, pembelian)
		po = f2DocPost(t, env, "/api/purchase-orders", po, pembelian, "po-flow")
		poID = f2Field(t, po, "id")
		prNow := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, "/api/purchase-requests/"+f2Field(t, pr, "id"), nil, pembelian, nil), http.StatusOK)
		if f2Field(t, prNow, "orderStatus") != "penuh" {
			t.Fatalf("PR orderStatus: %+v", prNow)
		}
		poLines := f2List(t, po, "lines")
		poLineB = poLines[0].(map[string]any)["id"].(string)
		poLineC = poLines[1].(map[string]any)["id"].(string)
		gr := f2PostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-10", "postingDate": "2026-12-10", "vendorId": vendor,
			"poId": poID, "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{
				{"poLineId": poLineB, "qtyReceived": "5", "allocations": []map[string]any{{"batchNo": "B1", "expiryDate": "2027-12-31", "baseQty": "5"}}},
				{"poLineId": poLineC, "qtyReceived": "2", "allocations": []map[string]any{{"batchNo": "C1", "serialNo": "SN1", "expiryDate": "2027-12-31", "baseQty": "1"}, {"batchNo": "C1", "serialNo": "SN2", "expiryDate": "2027-12-31", "baseQty": "1"}}},
			},
		}, gudang)
		gr = f2DocPost(t, env, "/api/goods-receipts", gr, gudang, "gr-flow")
		grID = f2Field(t, gr, "id")
		grLines := f2List(t, gr, "lines")
		receiptLineB = grLines[0].(map[string]any)["id"].(string)
		receiptLineC := grLines[1].(map[string]any)["id"].(string)
		balB := f2Balance(t, env, finance, itemB, "wh-jkt-utama")
		balC := f2Balance(t, env, finance, itemC, "wh-jkt-utama")
		if balB == nil || balB["qty"] != "5.000000" || balC == nil || balC["qty"] != "2.000000" {
			t.Fatalf("stock after receipt B=%+v C=%+v", balB, balC)
		}
		f2InvariantsOK(t, env, admin)
		bill := f2PostCreated(t, env, "/api/vendor-bills", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-11", "postingDate": "2026-12-11", "vendorId": vendor,
			"vendorBillNo": "VB-FLOW", "poId": poID, "paymentTermId": "term-net30",
			"lines": []map[string]any{
				{"itemId": itemB, "uomId": "uom-pcs", "qty": "5", "unitPrice": "20000", "poLineId": poLineB, "receiptLineId": receiptLineB},
				{"itemId": itemC, "uomId": "uom-pcs", "qty": "2", "unitPrice": "50000", "poLineId": poLineC, "receiptLineId": receiptLineC},
			},
		}, finance)
		if f2Field(t, bill, "matchStatus") != "cocok" || f2Field(t, bill, "amountPayable") != "200000.00" {
			t.Fatalf("bill: %+v", bill)
		}
		// Pembelian staff cannot post bills.
		f2Expect(t, env, http.MethodPost, "/api/vendor-bills/"+f2Field(t, bill, "id")+"/post", map[string]any{"version": f2Int(t, bill, "version")}, pembelian, http.StatusForbidden)
		bill = f2DocPost(t, env, "/api/vendor-bills", bill, finance, "vb-flow")
		billID = f2Field(t, bill, "id")
		pay := f2PostCreated(t, env, "/api/payments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-11", "postingDate": "2026-12-11", "vendorId": vendor,
			"kind": "payment", "bankAccountId": "bank-JKT-bank", "amount": "200000",
			"allocations": []map[string]any{{"billId": billID, "amount": "200000"}},
		}, finance)
		f2DocPost(t, env, "/api/payments", pay, finance, "pay-flow")
		billNow := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, "/api/vendor-bills/"+billID, nil, finance, nil), http.StatusOK)
		if f2Field(t, billNow, "outstandingAmount") != "0.00" {
			t.Fatalf("bill outstanding after pay: %+v", billNow)
		}
		ret := f2PostCreated(t, env, "/api/purchase-returns", map[string]any{
			"receiptId": grID, "reason": "barang rusak", "lines": []map[string]any{{"receiptLineId": receiptLineB, "qty": "2"}},
		}, finance)
		ret = f2DocPost(t, env, "/api/purchase-returns", ret, finance, "ret-flow")
		if f2Field(t, ret, "status") != "posted" {
			t.Fatalf("return: %+v", ret)
		}
		balB = f2Balance(t, env, finance, itemB, "wh-jkt-utama")
		if balB["qty"] != "3.000000" {
			t.Fatalf("stock after return: %+v", balB)
		}
		f2InvariantsOK(t, env, admin)
	})

	t.Run("PrintChainReports", func(t *testing.T) {
		rec := doF1Req(t, env.router, http.MethodGet, "/api/purchase-orders/"+poID+"/print", nil, pembelian, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "PESANAN PEMBELIAN") || !strings.Contains(rec.Body.String(), "Terbilang") {
			t.Fatalf("print PO: %d %s", rec.Code, rec.Body.String()[:min(200, rec.Body.Len())])
		}
		rec = doF1Req(t, env.router, http.MethodGet, "/api/goods-receipts/"+grID+"/print", nil, gudang, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "PENERIMAAN BARANG") {
			t.Fatalf("print GR: %d", rec.Code)
		}
		rec = doF1Req(t, env.router, http.MethodGet, "/api/vendor-bills/"+billID+"/print", nil, finance, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "TAGIHAN PEMASOK") {
			t.Fatalf("print VB: %d", rec.Code)
		}
		// Draft document shows DRAF watermark.
		draft := f2PostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-12", "postingDate": "2026-12-12", "vendorId": vendor,
			"warehouseId": "wh-jkt-utama", "lines": []map[string]any{{"itemId": itemB, "uomId": "uom-pcs", "qty": "1", "unitPrice": "20000"}},
		}, pembelian)
		rec = doF1Req(t, env.router, http.MethodGet, "/api/purchase-orders/"+f2Field(t, draft, "id")+"/print", nil, pembelian, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DRAF") {
			t.Fatalf("draft print watermark missing: %d", rec.Code)
		}
		// Chain.
		ch := doF1Req(t, env.router, http.MethodGet, "/api/document-chain/purchase_order/"+poID, nil, pembelian, nil)
		if ch.Code != http.StatusOK || !strings.Contains(ch.Body.String(), "goods_receipt") || !strings.Contains(ch.Body.String(), "vendor_bill") {
			t.Fatalf("chain: %d %s", ch.Code, ch.Body.String())
		}
		// Reports.
		f2Expect(t, env, http.MethodGet, "/api/reports/ap-aging?asOf=2026-12-31", nil, akuntan, http.StatusOK)
		f2Expect(t, env, http.MethodGet, "/api/reports/purchasing?from=2026-12-01&to=2026-12-31", nil, akuntan, http.StatusOK)
		f2Expect(t, env, http.MethodGet, "/api/reports/received-not-billed", nil, akuntan, http.StatusOK)
		f2Expect(t, env, http.MethodGet, "/api/reports/ordered-not-received", nil, akuntan, http.StatusOK)
		// Branch restriction: SBY-only user cannot read a Jakarta document.
		f2Expect(t, env, http.MethodGet, "/api/purchase-orders/"+poID, nil, sbyOnly, http.StatusForbidden)
		f2Expect(t, env, http.MethodGet, "/api/vendor-bills/"+billID, nil, sbyOnly, http.StatusForbidden)
	})

	t.Run("PartyBankAccount_NeedsApproval", func(t *testing.T) {
		ap := f2PostCreated(t, env, "/api/parties/"+vendor+"/bank-accounts", map[string]any{
			"bankName": "Bank Contoh", "accountNumber": "1234567890", "accountHolder": "PT Pemasok Alur", "isDefault": true,
		}, admin)
		if f2Field(t, ap, "status") != "menunggu" {
			t.Fatalf("bank account approval: %+v", ap)
		}
		rec := doF1Req(t, env.router, http.MethodGet, "/api/parties/"+vendor+"/bank-accounts", nil, admin, nil)
		var out struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if len(out.Data) != 0 {
			t.Fatalf("bank account must not exist before approval: %+v", out.Data)
		}
		f2Post(t, env, "/api/approvals/"+f2Field(t, ap, "id")+"/decide", map[string]any{"decision": "setujui", "reason": "ok"}, pemilik)
		rec = doF1Req(t, env.router, http.MethodGet, "/api/parties/"+vendor+"/bank-accounts", nil, admin, nil)
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if len(out.Data) != 1 || out.Data[0]["bankName"] != "Bank Contoh" {
			t.Fatalf("bank account after approval: %s", rec.Body.String())
		}
	})
}

func TestPhaseF2_AdditionalFlows(t *testing.T) {
	env := setupF2TestEnv(t)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	pembelian := f2CreateUser(t, env, admin, "Staf Pembelian", "pembelian.f2x@sirkula.local", "BeliPass123!", []string{"role-pembelian"}, []string{"branch-jkt", "branch-sby"})
	gudang := f2CreateUser(t, env, admin, "Staf Gudang", "gudang.f2x@sirkula.local", "GudangPass123!", []string{"role-gudang"}, []string{"branch-jkt", "branch-sby"})
	finance := f2CreateUser(t, env, admin, "Staf Finance", "finance.f2x@sirkula.local", "FinPass123!", []string{"role-finance"}, []string{"branch-jkt", "branch-sby"})
	akuntan := f2CreateUser(t, env, admin, "Akuntan", "akuntan.f2x@sirkula.local", "AkunPass123!", []string{"role-akuntan"}, []string{"branch-jkt", "branch-sby"})

	item := f2PostCreated(t, env, "/api/items", map[string]any{"sku": "SKU-F2X-A", "name": "Barang Tambahan F2", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	vendor := f2PostCreated(t, env, "/api/parties", map[string]any{"code": "PEM-F2X", "name": "PT Pemasok Tambahan", "isSupplier": true}, admin)["id"].(string)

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
		return f2PostCreated(t, env, "/api/purchase-orders", body, pembelian)
	}

	t.Run("TermsTemplate_Snapshot", func(t *testing.T) {
		tpl := f2PostCreated(t, env, "/api/terms-templates", map[string]any{"code": "TT-F2X", "name": "Syarat F2", "content": "Barang tidak dapat dikembalikan tanpa surat jalan."}, admin)
		po := createPO(t, "1", "10000", map[string]any{"termsTemplateId": f2Field(t, tpl, "id")})
		if f2Field(t, po, "termsText") != "Barang tidak dapat dikembalikan tanpa surat jalan." {
			t.Fatalf("terms snapshot: %+v", po)
		}
		// Mengubah template tidak mengubah dokumen lama.
		f2Expect(t, env, http.MethodPut, "/api/terms-templates/"+f2Field(t, tpl, "id"), map[string]any{"code": "TT-F2X", "name": "Syarat F2", "content": "Isi baru"}, admin, http.StatusOK)
		poNow := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, "/api/purchase-orders/"+f2Field(t, po, "id"), nil, pembelian, nil), http.StatusOK)
		if f2Field(t, poNow, "termsText") != "Barang tidak dapat dikembalikan tanpa surat jalan." {
			t.Fatalf("terms must stay snapshot: %+v", poNow)
		}
	})

	t.Run("PO_Copy_ShortClose_Reopen_LastPrice", func(t *testing.T) {
		po := createPO(t, "3", "25000", nil)
		po = f2DocPost(t, env, "/api/purchase-orders", po, pembelian, "po-f2x")
		copied := f2PostCreated(t, env, "/api/purchase-orders/"+f2Field(t, po, "id")+"/copy", map[string]any{}, pembelian)
		if f2Field(t, copied, "status") != "draft" || f2Field(t, copied, "id") == f2Field(t, po, "id") {
			t.Fatalf("copy PO: %+v", copied)
		}
		sc := f2Post(t, env, "/api/purchase-orders/"+f2Field(t, po, "id")+"/short-close", map[string]any{"version": f2Int(t, po, "version"), "reason": "sisa tidak diterima"}, pembelian)
		if sc["shortClosed"] != true {
			t.Fatalf("short close: %+v", sc)
		}
		ro := f2Post(t, env, "/api/purchase-orders/"+f2Field(t, po, "id")+"/reopen", map[string]any{"version": f2Int(t, sc, "version"), "reason": "dibuka lagi"}, pembelian)
		if ro["shortClosed"] != false {
			t.Fatalf("reopen: %+v", ro)
		}
		lp := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, "/api/purchase-orders/last-price?vendorId="+vendor+"&itemId="+item, nil, pembelian, nil), http.StatusOK)
		if lp["found"] != true || lp["unitPrice"] != "25000.00" {
			t.Fatalf("last price: %+v", lp)
		}
	})

	t.Run("GR_Inspect_Quarantine", func(t *testing.T) {
		po := createPO(t, "3", "12000", nil)
		po = f2DocPost(t, env, "/api/purchase-orders", po, pembelian, "po-insp")
		poLine := f2List(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := f2PostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"poId": f2Field(t, po, "id"), "warehouseId": "wh-jkt-utama", "inspectionRequired": true, "inspectionWarehouseId": "wh-jkt-karantina",
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "3"}},
		}, gudang)
		gr = f2DocPost(t, env, "/api/goods-receipts", gr, gudang, "gr-insp")
		balQ := f2Balance(t, env, finance, item, "wh-jkt-karantina")
		if balQ == nil || balQ["qty"] != "3.000000" {
			t.Fatalf("quarantine stock after GR: %+v", balQ)
		}
		lineID := f2List(t, gr, "lines")[0].(map[string]any)["id"].(string)
		insp := f2Post(t, env, "/api/goods-receipts/"+f2Field(t, gr, "id")+"/inspect", map[string]any{
			"version": f2Int(t, gr, "version"), "postingDate": "2026-12-15",
			"lines": []map[string]any{{"lineId": lineID, "decision": "lulus", "reason": "sesuai"}},
		}, gudang)
		if f2Field(t, insp, "status") != "posted" {
			t.Fatalf("inspect: %+v", insp)
		}
		balU := f2Balance(t, env, finance, item, "wh-jkt-utama")
		if balU == nil || balU["qty"] != "3.000000" {
			t.Fatalf("stock after inspect: %+v", balU)
		}
		balQ = f2Balance(t, env, finance, item, "wh-jkt-karantina")
		if balQ != nil && balQ["qty"] != "0.000000" {
			t.Fatalf("quarantine must be empty: %+v", balQ)
		}
		f2InvariantsOK(t, env, admin)
	})

	t.Run("Bill_Hold_DebitNote", func(t *testing.T) {
		po := createPO(t, "2", "50000", nil)
		po = f2DocPost(t, env, "/api/purchase-orders", po, pembelian, "po-dn")
		poLine := f2List(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := f2PostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"poId": f2Field(t, po, "id"), "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "2"}},
		}, gudang)
		gr = f2DocPost(t, env, "/api/goods-receipts", gr, gudang, "gr-dn")
		bill := f2PostCreated(t, env, "/api/vendor-bills", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"vendorBillNo": "VB-F2X-DN", "poId": f2Field(t, po, "id"),
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "2", "unitPrice": "50000", "poLineId": poLine, "receiptLineId": f2List(t, gr, "lines")[0].(map[string]any)["id"].(string)}},
		}, finance)
		bill = f2DocPost(t, env, "/api/vendor-bills", bill, finance, "vb-dn")
		held := f2Post(t, env, "/api/vendor-bills/"+f2Field(t, bill, "id")+"/hold", map[string]any{"version": f2Int(t, bill, "version"), "hold": true, "reason": "cek mutu"}, finance)
		if held["paymentHold"] != true {
			t.Fatalf("bill hold: %+v", held)
		}
		// Tagihan ditahan tidak dapat dialokasikan.
		f2Expect(t, env, http.MethodPost, "/api/payments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"kind": "payment", "bankAccountId": "bank-JKT-bank", "amount": "100000",
			"allocations": []map[string]any{{"billId": f2Field(t, bill, "id"), "amount": "100000"}},
		}, finance, http.StatusConflict)
		// Debit note mengurangi utang tagihan.
		dn := f2PostCreated(t, env, "/api/debit-notes", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"billId": f2Field(t, bill, "id"), "direction": "debit", "reason": "koreksi harga",
			"lines": []map[string]any{{"description": "Koreksi harga", "qty": "1", "unitPrice": "10000"}},
		}, finance)
		dn = f2DocPost(t, env, "/api/debit-notes", dn, finance, "dn-f2x")
		if f2Field(t, dn, "grandTotal") != "10000.00" {
			t.Fatalf("debit note: %+v", dn)
		}
		billNow := mustDataMap(t, doF1Req(t, env.router, http.MethodGet, "/api/vendor-bills/"+f2Field(t, bill, "id"), nil, finance, nil), http.StatusOK)
		if f2Field(t, billNow, "outstandingAmount") != "90000.00" {
			t.Fatalf("bill after debit note: %+v", billNow)
		}
		f2InvariantsOK(t, env, admin)
	})

	t.Run("SupplierBlock_Payments", func(t *testing.T) {
		st := mustDataMap(t, doF1Req(t, env.router, http.MethodPut, "/api/parties/"+vendor+"/supplier-setting", map[string]any{
			"requirePo": true, "requireReceipt": true, "matchTolerance": "0.00", "blockType": "payments", "blockReason": "tunggu klarifikasi", "blockUntil": "",
		}, admin, nil), http.StatusOK)
		if f2Field(t, st, "blockType") != "payments" {
			t.Fatalf("supplier setting: %+v", st)
		}
		pay := f2PostCreated(t, env, "/api/payments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"kind": "advance", "bankAccountId": "bank-JKT-bank", "amount": "50000",
		}, finance)
		f2Expect(t, env, http.MethodPost, "/api/payments/"+f2Field(t, pay, "id")+"/post", map[string]any{"version": f2Int(t, pay, "version")}, finance, http.StatusConflict)
		f2Expect(t, env, http.MethodPut, "/api/parties/"+vendor+"/supplier-setting", map[string]any{
			"requirePo": true, "requireReceipt": true, "matchTolerance": "0.00", "blockType": "none", "blockReason": "", "blockUntil": "",
		}, admin, http.StatusOK)
		f2PostIdem(t, env, "/api/payments/"+f2Field(t, pay, "id")+"/post", map[string]any{"version": f2Int(t, pay, "version")}, finance, "pay-block")
		f2InvariantsOK(t, env, admin)
	})

	t.Run("CashAndTransferRequest", func(t *testing.T) {
		ct := f2PostCreated(t, env, "/api/cash-transfers", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15",
			"fromBankAccountId": "bank-JKT-kas", "toBankAccountId": "bank-JKT-bank", "amount": "100000", "fee": "0", "feeAccountId": "", "description": "setor kas",
		}, finance)
		ct = f2DocPost(t, env, "/api/cash-transfers", ct, finance, "ct-f2x")
		if f2Field(t, ct, "status") != "posted" {
			t.Fatalf("cash transfer: %+v", ct)
		}
		cx := f2PostCreated(t, env, "/api/cash-transactions", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15",
			"bankAccountId": "bank-JKT-bank", "direction": "masuk", "amount": "50000", "offsetAccountId": "acc-4-9000", "description": "pendapatan lain",
		}, finance)
		cx = f2DocPost(t, env, "/api/cash-transactions", cx, finance, "cx-f2x")
		if f2Field(t, cx, "status") != "posted" {
			t.Fatalf("cash transaction: %+v", cx)
		}
		tr := f2PostCreated(t, env, "/api/transfer-requests", map[string]any{
			"requesterBranchId": "branch-jkt", "sourceBranchId": "branch-jkt", "fromWarehouseId": "wh-jkt-utama", "toWarehouseId": "wh-jkt-karantina",
			"docDate": "2026-12-15", "lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "1"}},
		}, gudang)
		tr = f2DocPost(t, env, "/api/transfer-requests", tr, gudang, "tr-f2x")
		if f2Field(t, tr, "status") != "posted" {
			t.Fatalf("transfer request: %+v", tr)
		}
		st := f2PostCreated(t, env, "/api/transfer-requests/"+f2Field(t, tr, "id")+"/create-transfer", map[string]any{}, gudang)
		if f2Field(t, st, "status") != "draft" {
			t.Fatalf("stock transfer from request: %+v", st)
		}
		f2InvariantsOK(t, env, admin)
	})

	t.Run("ApprovalRule_Update", func(t *testing.T) {
		rule := f2PostCreated(t, env, "/api/approval-rules", map[string]any{"docType": "cash_transfer", "minAmount": "1000000000", "roleId": "role-pemilik"}, admin)
		updated := mustDataMap(t, doF1Req(t, env.router, http.MethodPut, "/api/approval-rules/"+f2Field(t, rule, "id"), map[string]any{
			"docType": "cash_transfer", "minAmount": "2000000000", "roleId": "role-pemilik", "active": true,
		}, admin, nil), http.StatusOK)
		if f2Field(t, updated, "minAmount") != "2000000000.00" {
			t.Fatalf("approval rule update: %+v", updated)
		}
		_ = akuntan
	})

	t.Run("PUR08_ServiceBill_Withholding", func(t *testing.T) {
		wt := f2PostCreated(t, env, "/api/withholding-types", map[string]any{
			"code": "PPh23-SVC", "name": "PPh 23 Jasa", "ratePercent": "2", "accountId": "acc-2-1310", "effectiveFrom": "2026-01-01",
		}, akuntan)
		bill := f2PostCreated(t, env, "/api/vendor-bills", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-15", "postingDate": "2026-12-15", "vendorId": vendor,
			"vendorBillNo": "VB-SVC-01", "paymentTermId": "term-net30", "withholdingTypeId": f2Field(t, wt, "id"),
			"lines": []map[string]any{{"description": "Jasa konsultasi", "qty": "1", "unitPrice": "1000000", "accountId": "acc-5-9000"}},
		}, finance)
		if f2Field(t, bill, "matchStatus") != "tidak_berlaku" || f2Field(t, bill, "withholdingAmount") != "20000.00" || f2Field(t, bill, "amountPayable") != "980000.00" {
			t.Fatalf("service bill with PPh: %+v", bill)
		}
		bill = f2DocPost(t, env, "/api/vendor-bills", bill, finance, "vb-svc-01")
		if f2Field(t, bill, "status") != "posted" || f2Field(t, bill, "outstandingAmount") != "980000.00" {
			t.Fatalf("service bill posted: %+v", bill)
		}
		f2InvariantsOK(t, env, admin)
	})
}
