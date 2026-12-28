package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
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

func setupCoreTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	projectRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	pgDataDir := filepath.Join(projectRoot, ".pgdata-f1-test")
	_ = os.RemoveAll(pgDataDir)
	t.Cleanup(func() { _ = os.RemoveAll(pgDataDir) })

	uploadDir := filepath.Join(projectRoot, ".uploads-f1-test")
	_ = os.RemoveAll(uploadDir)
	t.Cleanup(func() { _ = os.RemoveAll(uploadDir) })

	backupDir := filepath.Join(projectRoot, ".backups-f1-test")
	_ = os.RemoveAll(backupDir)
	t.Cleanup(func() { _ = os.RemoveAll(backupDir) })

	const (
		port       = uint32(54341)
		dbName     = "sirkula_f1_test"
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
	// Run SeedF1 twice to verify idempotency.
	if err := db.SeedMaster(ctx, migConn); err != nil {
		t.Fatalf("seed f1 first: %v", err)
	}
	if err := db.SeedMaster(ctx, migConn); err != nil {
		t.Fatalf("seed f1 second: %v", err)
	}

	appPool, err := db.OpenPool(ctx, appConn)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	t.Cleanup(appPool.Close)

	cfg := &config.Config{
		Env:                 "test",
		APIAddr:             "127.0.0.1:4600",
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

func doCoreReq(t *testing.T, router http.Handler, method, path string, body any, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("marshal body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func loginCookie(t *testing.T, router http.Handler, email, pass string) *http.Cookie {
	t.Helper()
	rec := doCoreReq(t, router, http.MethodPost, "/api/auth/login", map[string]string{
		"email":    email,
		"password": pass,
	}, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s failed: %d %s", email, rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookieName {
			return c
		}
	}
	t.Fatalf("missing session cookie for %s", email)
	return nil
}

func mustDataMap(t *testing.T, rec *httptest.ResponseRecorder, wantCode int) map[string]any {
	t.Helper()
	if rec.Code != wantCode {
		t.Fatalf("want status %d, got %d: %s", wantCode, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode json: %v body=%s", err, rec.Body.String())
	}
	data, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("missing data object: %s", rec.Body.String())
	}
	return data
}

func TestCoreEndToEndAndAcceptance(t *testing.T) {
	env := setupCoreTestEnv(t)
	ctx := context.Background()
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	// 1. Verify INV-T10: sirkula_app cannot UPDATE/DELETE core ledger tables.
	t.Run("INV-T10_AppendOnlyLedgerRole", func(t *testing.T) {
		appPool, err := db.OpenPool(ctx, env.appConn)
		if err != nil {
			t.Fatalf("open app pool: %v", err)
		}
		defer appPool.Close()
		for _, tbl := range []string{"journal_entry", "journal_line", "stock_ledger", "open_item_entry"} {
			if _, err := appPool.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE id = 'nope'", tbl)); err == nil {
				t.Fatalf("expected DELETE on %s to fail for sirkula_app", tbl)
			}
			if _, err := appPool.Exec(ctx, fmt.Sprintf("UPDATE %s SET id = 'nope' WHERE id = 'nope'", tbl)); err == nil {
				t.Fatalf("expected UPDATE on %s to fail for sirkula_app", tbl)
			}
		}
	})

	// 2. Platform F1 (ADM-22, ADM-23, ADM-24, ADM-25, DOC-01, DOC-08)
	t.Run("Platform_Defaults_Settings_History_Attachments", func(t *testing.T) {
		eff := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/users/me/effective-access", nil, admin, nil), http.StatusOK)
		if eff["hasCostingAccess"] != true {
			t.Fatalf("admin should have costing access: %+v", eff)
		}

		// ADM-23 defaults
		def := mustDataMap(t, doCoreReq(t, env.router, http.MethodPut, "/api/user/defaults", map[string]any{
			"defaultBranchId":    "branch-jkt",
			"defaultWarehouseId": "wh-jkt-utama",
		}, admin, nil), http.StatusOK)
		if def["resolvedBranchId"] != "branch-jkt" {
			t.Fatalf("unexpected resolvedBranchId: %+v", def)
		}

		// ADM-24 settings
		rec := doCoreReq(t, env.router, http.MethodPut, "/api/settings", map[string]any{
			"timezone":          "Asia/Jakarta",
			"passwordMinLength": 10,
			"reason":            "Kebijakan keamanan F1",
		}, admin, nil)
		mustDataMap(t, rec, http.StatusOK)

		// ADM-25 numbering preview & migrate
		mig := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/numbering/migrate", map[string]any{
			"docType":  "JV",
			"branchId": "branch-jkt",
			"period":   "2612",
			"prefix":   "JV",
			"lastSeq":  10,
			"padding":  4,
			"format":   "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}",
			"reason":   "Migrasi nomor awal",
		}, admin, nil), http.StatusOK)
		if mig["sampleNumber"] != "JV-JKT-2612-0011" {
			t.Fatalf("unexpected preview: %+v", mig)
		}

		// DOC-01 attachment upload/list/download/delete
		var mp bytes.Buffer
		w := multipart.NewWriter(&mp)
		_ = w.WriteField("entity", "branch")
		_ = w.WriteField("entityId", "branch-jkt")
		_ = w.WriteField("branchId", "branch-jkt")
		hdr := make(textproto.MIMEHeader)
		hdr.Set("Content-Disposition", `form-data; name="file"; filename="uji.csv"`)
		hdr.Set("Content-Type", "text/csv")
		fw, err := w.CreatePart(hdr)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		_, _ = fw.Write([]byte("lampiran uji f1"))
		_ = w.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/attachments", &mp)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.AddCookie(admin)
		upRec := httptest.NewRecorder()
		env.router.ServeHTTP(upRec, req)
		att := mustDataMap(t, upRec, http.StatusCreated)
		attID := att["id"].(string)

		dlRec := doCoreReq(t, env.router, http.MethodGet, "/api/attachments/"+attID+"/download", nil, admin, nil)
		if dlRec.Code != http.StatusOK || dlRec.Body.String() != "lampiran uji f1" {
			t.Fatalf("download mismatch: %d %q", dlRec.Code, dlRec.Body.String())
		}
		delRec := doCoreReq(t, env.router, http.MethodDelete, "/api/attachments/"+attID, map[string]string{"reason": "hapus uji"}, admin, nil)
		if delRec.Code != http.StatusOK {
			t.Fatalf("delete attachment failed: %d %s", delRec.Code, delRec.Body.String())
		}
	})

	// 3. Tax Engine (TAX-01, MD-10) & Payment Terms (MD-07)
	t.Run("TaxCalculate_And_PaymentTermSchedule", func(t *testing.T) {
		tax := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/tax/calculate", map[string]any{
			"taxCode":        "PPN_UMUM",
			"referenceDate":  "2026-12-26",
			"amount":         "1000000.00",
			"priceInclusive": false,
		}, admin, nil), http.StatusOK)
		if tax["taxAmount"] != "110000.00" || tax["dppAmount"] != "916666.67" || tax["totalAmount"] != "1110000.00" {
			t.Fatalf("unexpected tax calculation: %+v", tax)
		}
		if tax["verified"] != false {
			t.Fatalf("seeded tax must be verified=false: %+v", tax)
		}

		// Payment term schedule
		schRec := doCoreReq(t, env.router, http.MethodPost, "/api/payment-terms/term-net30/schedule", map[string]any{
			"invoiceDate": "2026-12-01",
			"totalAmount": "1000000.00",
		}, admin, nil)
		if schRec.Code != http.StatusOK {
			t.Fatalf("schedule failed: %d %s", schRec.Code, schRec.Body.String())
		}
	})

	// 4. Create Masters: Items (regular, batch, batch+serial+expiry) & Party
	itemAC01 := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
		"sku":           "SKU-AC01",
		"name":          "Barang UOM AC-01",
		"itemType":      "stock",
		"baseUomId":     "uom-pcs",
		"purchaseUomId": "uom-dus",
		"salesUomId":    "uom-pcs",
	}, admin, nil), http.StatusCreated)["id"].(string)
	doCoreReq(t, env.router, http.MethodPut, "/api/items/"+itemAC01+"/uoms", map[string]any{
		"uoms": []map[string]any{{"uomId": "uom-dus", "conversionFactor": "12.000000000"}},
	}, admin, nil)

	itemAC02 := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
		"sku":       "SKU-AC02",
		"name":      "Barang Moving Avg AC-02",
		"itemType":  "stock",
		"baseUomId": "uom-pcs",
	}, admin, nil), http.StatusCreated)["id"].(string)

	itemBatch := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
		"sku":       "SKU-BATCH",
		"name":      "Barang Batch AC-31/33/34",
		"itemType":  "stock",
		"baseUomId": "uom-pcs",
		"hasBatch":  true,
		"hasExpiry": true,
	}, admin, nil), http.StatusCreated)["id"].(string)

	itemSerial := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
		"sku":       "SKU-SERIAL",
		"name":      "Barang Seri AC-32",
		"itemType":  "stock",
		"baseUomId": "uom-pcs",
		"hasBatch":  true,
		"hasExpiry": true,
		"hasSerial": true,
	}, admin, nil), http.StatusCreated)["id"].(string)

	partyAR := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/parties", map[string]any{
		"code":       "PLG-AC36",
		"name":       "PT Pelanggan Uji",
		"isCustomer": true,
	}, admin, nil), http.StatusCreated)["id"].(string)

	// Create gudang user for inventory operations (per PRD §2 admin does not post inventory)
	mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/users", map[string]any{
		"name":      "Staf Gudang",
		"email":     "gudang.f1@sirkula.local",
		"password":  "GudangPass123!",
		"roleIds":   []string{"role-gudang"},
		"branchIds": []string{"branch-jkt", "branch-sby"},
		"reason":    "uji F1 gudang",
	}, admin, nil), http.StatusCreated)
	gudang := loginCookie(t, env.router, "gudang.f1@sirkula.local", "GudangPass123!")

	// Verify admin cannot create stock opening (403 FORBIDDEN per PRD §2)
	adminInvDeny := doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
		"branchId": "branch-jkt", "docDate": "2026-12-01", "postingDate": "2026-12-01",
		"lines": []map[string]any{{"itemId": itemAC01, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "1.000000", "unitCost": "10.000000"}},
	}, admin, nil)
	if adminInvDeny.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for admin creating stock opening, got %d", adminInvDeny.Code)
	}

	// Verify duplicate transit warehouse rejected (MD-02)
	dupTransit := doCoreReq(t, env.router, http.MethodPost, "/api/warehouses", map[string]any{
		"branchId": "branch-jkt",
		"code":     "WH-JKT-TRANSIT-2",
		"name":     "Transit Kedua",
		"type":     "transit",
	}, admin, nil)
	if dupTransit.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate transit warehouse, got %d: %s", dupTransit.Code, dupTransit.Body.String())
	}

	// 5. AC-01: Receive 1 DUS (= 12 PCS), adjust -3 PCS => remaining 9 PCS
	t.Run("AC-01_UOMConversion", func(t *testing.T) {
		op := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-01",
			"postingDate": "2026-12-01",
			"lines": []map[string]any{{
				"itemId":      itemAC01,
				"warehouseId": "wh-jkt-utama",
				"uomId":       "uom-dus",
				"qty":         "1.000000",
				"unitCost":    "1200.000000",
			}},
		}, gudang, nil), http.StatusCreated)
		opID := op["id"].(string)

		// AC-09 idempotency test on stock opening post
		idemKey := "ac01-post-key-1"
		p1 := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+opID+"/post", map[string]any{"version": 1}, gudang, map[string]string{"Idempotency-Key": idemKey}), http.StatusOK)
		p2 := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+opID+"/post", map[string]any{"version": 1}, gudang, map[string]string{"Idempotency-Key": idemKey}), http.StatusOK)
		if p1["number"] != p2["number"] {
			t.Fatalf("idempotency mismatch: %v vs %v", p1["number"], p2["number"])
		}

		// Out 3 PCS
		adj := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments", map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-02",
			"postingDate": "2026-12-02",
			"reason":      "rusak",
			"lines": []map[string]any{{
				"itemId":      itemAC01,
				"warehouseId": "wh-jkt-utama",
				"uomId":       "uom-pcs",
				"qtyDelta":    "-3.000000",
			}},
		}, gudang, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments/"+adj["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)

		balRec := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/balances?itemId="+itemAC01, nil, admin, nil)
		if balRec.Code != http.StatusOK || !strings.Contains(balRec.Body.String(), `"9.000000"`) {
			t.Fatalf("expected remaining 9.000000 pcs: %s", balRec.Body.String())
		}
	})

	// 6. AC-02: Moving Average (in 8@10, in 4@16, out 10 => out 120, rem 2@24)
	t.Run("AC-02_MovingAverage", func(t *testing.T) {
		for _, step := range []struct {
			date, qty, cost string
		}{
			{"2026-12-01", "8.000000", "10.000000"},
			{"2026-12-02", "4.000000", "16.000000"},
		} {
			adj := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments", map[string]any{
				"branchId":    "branch-jkt",
				"docDate":     step.date,
				"postingDate": step.date,
				"reason":      "temuan",
				"lines": []map[string]any{{
					"itemId":      itemAC02,
					"warehouseId": "wh-jkt-utama",
					"uomId":       "uom-pcs",
					"qtyDelta":    step.qty,
					"unitCost":    step.cost,
				}},
			}, gudang, nil), http.StatusCreated)
			mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments/"+adj["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)
		}
		adjOut := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments", map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-03",
			"postingDate": "2026-12-03",
			"reason":      "rusak",
			"lines": []map[string]any{{
				"itemId":      itemAC02,
				"warehouseId": "wh-jkt-utama",
				"uomId":       "uom-pcs",
				"qtyDelta":    "-10.000000",
			}},
		}, gudang, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments/"+adjOut["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)

		balRec := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/balances?itemId="+itemAC02, nil, admin, nil)
		body := balRec.Body.String()
		if !strings.Contains(body, `"2.000000"`) || !strings.Contains(body, `"24.00"`) {
			t.Fatalf("AC-02 expected qty 2.000000 value 24.00, got: %s", body)
		}
	})

	// 7. AC-37: Stock Value Adjustment +100 without changing qty
	// A-08: warehouse role without costing:view is rejected (403); user with costing:view + inventory:create/post succeeds.
	t.Run("AC-37_ValueAdjustment", func(t *testing.T) {
		valBody := map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-04",
			"postingDate": "2026-12-04",
			"reason":      "koreksi nilai uji",
			"lines": []map[string]any{{
				"itemId":      itemAC02,
				"warehouseId": "wh-jkt-utama",
				"valueDelta":  "100.00",
			}},
		}
		if rec := doCoreReq(t, env.router, http.MethodPost, "/api/stock-value-adjustments", valBody, gudang, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for warehouse without costing:view, got %d: %s", rec.Code, rec.Body.String())
		}
		// Grant a user with both inventory:create/post and costing:view (role-gudang + role-akuntan).
		costUserRec := doCoreReq(t, env.router, http.MethodPost, "/api/users", map[string]any{
			"name":      "Gudang Biaya F1",
			"email":     "gudang.biaya@sirkula.local",
			"password":  "TestPass123!",
			"roleIds":   []string{"role-gudang", "role-akuntan"},
			"branchIds": []string{"branch-jkt"},
		}, admin, nil)
		mustDataMap(t, costUserRec, http.StatusCreated)
		costUser := loginCookie(t, env.router, "gudang.biaya@sirkula.local", "TestPass123!")

		valAdj := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-value-adjustments", valBody, costUser, nil), http.StatusCreated)
		// Warehouse without costing:view cannot post it either.
		if rec := doCoreReq(t, env.router, http.MethodPost, "/api/stock-value-adjustments/"+valAdj["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 posting value adj without costing:view, got %d: %s", rec.Code, rec.Body.String())
		}
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-value-adjustments/"+valAdj["id"].(string)+"/post", map[string]any{"version": 1}, costUser, nil), http.StatusOK)

		balRec := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/balances?itemId="+itemAC02, nil, admin, nil)
		body := balRec.Body.String()
		if !strings.Contains(body, `"2.000000"`) || !strings.Contains(body, `"124.00"`) {
			t.Fatalf("AC-37 expected qty 2.000000 value 124.00, got: %s", body)
		}
	})

	// 8. AC-31, AC-33, AC-34: Batch tracking, split allocation, negative batch rejected, cancel rejected after move
	t.Run("AC-31_AC-33_AC-34_BatchAndAllocations", func(t *testing.T) {
		op := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-01",
			"postingDate": "2026-12-01",
			"lines": []map[string]any{{
				"itemId":      itemBatch,
				"warehouseId": "wh-jkt-utama",
				"uomId":       "uom-pcs",
				"qty":         "10.000000",
				"unitCost":    "50.000000",
				"allocations": []map[string]any{
					{"batchNo": "L1", "expiryDate": "2027-06-01", "baseQty": "5.000000"},
					{"batchNo": "L2", "expiryDate": "2027-12-01", "baseQty": "5.000000"},
				},
			}},
		}, gudang, nil), http.StatusCreated)
		opID := op["id"].(string)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+opID+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)

		// AC-31: try taking 6 from L1 (only 5 available even though total is 10)
		badAdj := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments", map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-02",
			"postingDate": "2026-12-02",
			"reason":      "rusak",
			"lines": []map[string]any{{
				"itemId":      itemBatch,
				"warehouseId": "wh-jkt-utama",
				"uomId":       "uom-pcs",
				"qtyDelta":    "-6.000000",
				"allocations": []map[string]any{{"batchNo": "L1", "baseQty": "6.000000"}},
			}},
		}, gudang, nil), http.StatusCreated)
		badPost := doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments/"+badAdj["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil)
		if badPost.Code < 400 {
			t.Fatalf("AC-31 expected batch overdraw to fail, got %d: %s", badPost.Code, badPost.Body.String())
		}

		// Valid take 2 from L1
		okAdj := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments", map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-02",
			"postingDate": "2026-12-02",
			"reason":      "rusak",
			"lines": []map[string]any{{
				"itemId":      itemBatch,
				"warehouseId": "wh-jkt-utama",
				"uomId":       "uom-pcs",
				"qtyDelta":    "-2.000000",
				"allocations": []map[string]any{{"batchNo": "L1", "baseQty": "2.000000"}},
			}},
		}, gudang, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments/"+okAdj["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)

		// AC-34: cancel opening after batch L1 moved out => rejected
		cancelRec := doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+opID+"/cancel", map[string]any{"version": 2, "reason": "batal"}, gudang, nil)
		if cancelRec.Code < 400 {
			t.Fatalf("AC-34 expected cancel after movement to fail, got %d: %s", cancelRec.Code, cancelRec.Body.String())
		}
	})

	// 9. AC-32: Serial + Batch + Expiry validation
	t.Run("AC-32_SerialBatchExpiry", func(t *testing.T) {
		badOp := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-01",
			"postingDate": "2026-12-01",
			"lines": []map[string]any{{
				"itemId":      itemSerial,
				"warehouseId": "wh-jkt-utama",
				"uomId":       "uom-pcs",
				"qty":         "3.000000",
				"unitCost":    "100.000000",
				"allocations": []map[string]any{
					{"batchNo": "SB-1", "expiryDate": "2028-01-01", "serialNo": "SN-001", "baseQty": "1.000000"},
					{"batchNo": "SB-1", "expiryDate": "2028-01-01", "serialNo": "SN-002", "baseQty": "1.000000"},
				},
			}},
		}, gudang, nil), http.StatusCreated)
		badPost := doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+badOp["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil)
		if badPost.Code < 400 {
			t.Fatalf("AC-32 expected mismatch allocation sum to fail, got %d", badPost.Code)
		}

		goodOp := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-01",
			"postingDate": "2026-12-01",
			"lines": []map[string]any{{
				"itemId":      itemSerial,
				"warehouseId": "wh-jkt-utama",
				"uomId":       "uom-pcs",
				"qty":         "3.000000",
				"unitCost":    "100.000000",
				"allocations": []map[string]any{
					{"batchNo": "SB-1", "expiryDate": "2028-01-01", "serialNo": "SN-001", "baseQty": "1.000000"},
					{"batchNo": "SB-1", "expiryDate": "2028-01-01", "serialNo": "SN-002", "baseQty": "1.000000"},
					{"batchNo": "SB-1", "expiryDate": "2028-01-01", "serialNo": "SN-003", "baseQty": "1.000000"},
				},
			}},
		}, gudang, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+goodOp["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)

		// Duplicate serial rejected
		dupOp := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
			"branchId":    "branch-jkt",
			"docDate":     "2026-12-02",
			"postingDate": "2026-12-02",
			"lines": []map[string]any{{
				"itemId":      itemSerial,
				"warehouseId": "wh-jkt-utama",
				"uomId":       "uom-pcs",
				"qty":         "1.000000",
				"unitCost":    "100.000000",
				"allocations": []map[string]any{
					{"batchNo": "SB-2", "expiryDate": "2028-01-01", "serialNo": "SN-001", "baseQty": "1.000000"},
				},
			}},
		}, gudang, nil), http.StatusCreated)
		dupPost := doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+dupOp["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil)
		if dupPost.Code < 400 {
			t.Fatalf("AC-32 expected duplicate serial to fail, got %d", dupPost.Code)
		}
	})

	// 10. AC-03: Two-step transfer 20 sent, 18 received, 2 in transit -> resolved
	t.Run("AC-03_TransferTwoStepAndVariance", func(t *testing.T) {
		itemTr := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
			"sku": "SKU-AC03", "name": "Barang Transfer", "itemType": "stock", "baseUomId": "uom-pcs",
		}, admin, nil), http.StatusCreated)["id"].(string)
		op := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-01", "postingDate": "2026-12-01",
			"lines": []map[string]any{{"itemId": itemTr, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "20.000000", "unitCost": "10.000000"}},
		}, gudang, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+op["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)

		tr := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-transfers", map[string]any{
			"branchId":          "branch-jkt",
			"toBranchId":        "branch-jkt",
			"sourceWarehouseId": "wh-jkt-utama",
			"destWarehouseId":   "wh-jkt-karantina",
			"docDate":           "2026-12-02",
			"postingDate":       "2026-12-02",
			"lines":             []map[string]any{{"itemId": itemTr, "uomId": "uom-pcs", "qty": "20.000000"}},
		}, gudang, nil), http.StatusCreated)
		trID := tr["id"].(string)
		trLineID := tr["lines"].([]any)[0].(map[string]any)["id"].(string)

		disp := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-transfers/"+trID+"/dispatch", map[string]any{"version": 1}, gudang, nil), http.StatusOK)
		rcv := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-transfers/"+trID+"/receive", map[string]any{
			"version":     disp["version"],
			"postingDate": "2026-12-03",
			"lines":       []map[string]any{{"lineId": trLineID, "receivedBaseQty": "18.000000"}},
		}, gudang, nil), http.StatusOK)
		if rcv["status"] != "partially_received" {
			t.Fatalf("expected partially_received, got %v", rcv["status"])
		}

		// Resolve remaining 2 as write_off_loss
		res := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-transfers/"+trID+"/resolve-variance", map[string]any{
			"version":     rcv["version"],
			"lineId":      trLineID,
			"qty":         "2.000000",
			"action":      "write_off_loss",
			"postingDate": "2026-12-04",
			"reason":      "hilang di perjalanan",
		}, gudang, nil), http.StatusOK)
		if res["status"] != "received" {
			t.Fatalf("expected received after variance resolved, got %v", res["status"])
		}
	})

	// 11. AC-38 & FIN-02/FIN-14: Manual journal rejects control/group; valid journal posts & reverses once
	t.Run("AC-38_FIN-02_FIN-14_Journals", func(t *testing.T) {
		// Reject posting to AR control account
		bad := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/journals", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-05", "postingDate": "2026-12-05", "memo": "uji kontrol",
			"lines": []map[string]any{
				{"accountId": "acc-1-1300", "branchId": "branch-jkt", "partyId": partyAR, "debit": "100.00", "credit": "0.00"},
				{"accountId": "acc-1-1100", "branchId": "branch-jkt", "debit": "0.00", "credit": "100.00"},
			},
		}, admin, nil), http.StatusCreated)
		badPost := doCoreReq(t, env.router, http.MethodPost, "/api/journals/"+bad["id"].(string)+"/post", map[string]any{"version": 1}, admin, nil)
		if badPost.Code < 400 {
			t.Fatalf("AC-38 expected control account manual journal rejected, got %d", badPost.Code)
		}

		// Valid manual journal
		jv := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/journals", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-05", "postingDate": "2026-12-05", "memo": "setor kas",
			"lines": []map[string]any{
				{"accountId": "acc-1-1100", "branchId": "branch-jkt", "debit": "50000.00", "credit": "0.00"},
				{"accountId": "acc-3-1000", "branchId": "branch-jkt", "debit": "0.00", "credit": "50000.00"},
			},
		}, admin, nil), http.StatusCreated)
		jvID := jv["id"].(string)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/journals/"+jvID+"/post", map[string]any{"version": 1}, admin, nil), http.StatusOK)

		// Reverse once succeeds; second reverse fails with 409
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/journals/"+jvID+"/reverse", map[string]any{
			"postingDate": "2026-12-06", "reason": "koreksi jurnal",
		}, admin, nil), http.StatusOK)
		rev2 := doCoreReq(t, env.router, http.MethodPost, "/api/journals/"+jvID+"/reverse", map[string]any{
			"postingDate": "2026-12-06", "reason": "koreksi ulang",
		}, admin, nil)
		if rev2.Code != http.StatusConflict {
			t.Fatalf("FIN-14 expected 409 on second reverse, got %d: %s", rev2.Code, rev2.Body.String())
		}
	})

	// 12. AC-36: Finance Opening AR invoices + open items
	t.Run("AC-36_FinanceOpeningOpenItems", func(t *testing.T) {
		fo := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/finance-openings", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-01", "postingDate": "2026-12-01",
			"lines": []map[string]any{
				{"kind": "receivable", "partyId": partyAR, "accountId": "acc-1-1300", "refNumber": "OLD-001", "originalDate": "2026-11-15", "dueDate": "2026-12-15", "debit": "100000.00", "credit": "0.00"},
				{"kind": "receivable", "partyId": partyAR, "accountId": "acc-1-1300", "refNumber": "OLD-002", "originalDate": "2026-11-20", "dueDate": "2026-12-20", "debit": "200000.00", "credit": "0.00"},
			},
		}, admin, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/finance-openings/"+fo["id"].(string)+"/post", map[string]any{"version": 1}, admin, nil), http.StatusOK)

		oiRec := doCoreReq(t, env.router, http.MethodGet, "/api/open-items?partyId="+partyAR, nil, admin, nil)
		if oiRec.Code != http.StatusOK || !strings.Contains(oiRec.Body.String(), "2026-12-15") {
			t.Fatalf("AC-36 expected open items with due date 2026-12-15: %s", oiRec.Body.String())
		}
	})

	// 13. AC-16: Duplicate CSV import rejected
	t.Run("AC-16_DuplicateImportRejected", func(t *testing.T) {
		csvData := "code,name,is_customer,is_supplier\nIMP-001,PT Impor Uji,true,false\n"
		prev1 := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/imports/preview", map[string]any{
			"kind": "parties", "fileName": "parties.csv", "csv": csvData,
		}, admin, nil), http.StatusOK)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/imports/"+prev1["id"].(string)+"/commit", map[string]any{}, admin, nil), http.StatusOK)

		// Exact same file preview again => 409 CONFLICT
		prev2 := doCoreReq(t, env.router, http.MethodPost, "/api/imports/preview", map[string]any{
			"kind": "parties", "fileName": "parties.csv", "csv": csvData,
		}, admin, nil)
		if prev2.Code != http.StatusConflict {
			t.Fatalf("AC-16 expected 409 on duplicate CSV import, got %d: %s", prev2.Code, prev2.Body.String())
		}
	})

	// 14. AC-47: Sales user without costing:view gets NO cost/value fields
	t.Run("AC-47_CostingFieldStripped", func(t *testing.T) {
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/users", map[string]any{
			"name":      "Sales Uji",
			"email":     "sales.f1@sirkula.local",
			"password":  "SalesPass123!",
			"roleIds":   []string{"role-sales"},
			"branchIds": []string{"branch-jkt"},
			"reason":    "uji AC-47",
		}, admin, nil), http.StatusCreated)
		sales := loginCookie(t, env.router, "sales.f1@sirkula.local", "SalesPass123!")

		balRec := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/balances", nil, sales, nil)
		if balRec.Code != http.StatusOK {
			t.Fatalf("sales balance list failed: %d %s", balRec.Code, balRec.Body.String())
		}
		body := balRec.Body.String()
		if strings.Contains(body, `"avgCost"`) || strings.Contains(body, `"value"`) {
			t.Fatalf("AC-47 costing fields leaked to sales user: %s", body)
		}

		// Sales cannot see another user's costing in HTML print either
		htmlRec := doCoreReq(t, env.router, http.MethodGet, "/api/reports/stock-valuation/print", nil, sales, nil)
		if htmlRec.Code != http.StatusOK || strings.Contains(htmlRec.Body.String(), "Harga Rata-Rata") {
			t.Fatalf("AC-47 costing column leaked in print HTML: %d %s", htmlRec.Code, htmlRec.Body.String())
		}
	})

	// 15. AC-04 & AC-48: Opname with countedAt cutoff
	t.Run("AC-04_AC-48_StockCountCutoff", func(t *testing.T) {
		itemOpn := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
			"sku": "SKU-AC48", "name": "Barang Opname AC-48", "itemType": "stock", "baseUomId": "uom-pcs",
		}, admin, nil), http.StatusCreated)["id"].(string)

		// Opening 20 @ 10 on 2026-12-01
		op := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-01", "postingDate": "2026-12-01",
			"lines": []map[string]any{{"itemId": itemOpn, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "20.000000", "unitCost": "10.000000"}},
		}, gudang, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+op["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)

		// Record count timestamp between 2026-12-01 opening (20) and 2026-12-02 adjustment (-3)
		countedAt := "2026-12-01T18:00:00Z"

		// Adjust -3 after countedAt
		adj := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-02", "postingDate": "2026-12-02", "reason": "keluar",
			"lines": []map[string]any{{"itemId": itemOpn, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qtyDelta": "-3.000000"}},
		}, gudang, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments/"+adj["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)

		// Opname counted 18 at countedAt (system was 20 => diff -2; final stock = 17 - 2 = 15!)
		sc := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-counts", map[string]any{
			"branchId": "branch-jkt", "warehouseId": "wh-jkt-utama",
			"docDate": "2026-12-02", "postingDate": "2026-12-02",
			"lines": []map[string]any{{
				"itemId":         itemOpn,
				"uomId":          "uom-pcs",
				"countedAt":      countedAt,
				"countedBaseQty": "18.000000",
			}},
		}, gudang, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-counts/"+sc["id"].(string)+"/post", map[string]any{"version": 1}, gudang, nil), http.StatusOK)

		balRec := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/balances?itemId="+itemOpn, nil, admin, nil)
		if balRec.Code != http.StatusOK || !strings.Contains(balRec.Body.String(), `"15.000000"`) {
			t.Fatalf("AC-48 expected final stock 15.000000, got: %s", balRec.Body.String())
		}
	})

	// 16. AC-35: Non-batch cancel with value variance drains to 0/0
	t.Run("AC-35_NonBatchCancelValueDrain", func(t *testing.T) {
		// Verify gudang without inventory:cancel gets 403, then use supervisor role with inventory:cancel
		supRole := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/roles", map[string]any{
			"code": "spv_gudang_f1", "name": "Supervisor Gudang F1",
			"permissions": []map[string]string{
				{"resource": "inventory", "action": "view"},
				{"resource": "inventory", "action": "create"},
				{"resource": "inventory", "action": "post"},
				{"resource": "inventory", "action": "cancel"},
			},
			"reason": "uji AC-35",
		}, admin, nil), http.StatusCreated)["id"].(string)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/users", map[string]any{
			"name": "SPV Gudang", "email": "spv.gudang@sirkula.local", "password": "SpvPassword123!",
			"roleIds": []string{supRole}, "branchIds": []string{"branch-jkt"}, "reason": "uji AC-35",
		}, admin, nil), http.StatusCreated)
		spv := loginCookie(t, env.router, "spv.gudang@sirkula.local", "SpvPassword123!")

		itemAC35 := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
			"sku": "SKU-AC35", "name": "Barang AC-35", "itemType": "stock", "baseUomId": "uom-pcs",
		}, admin, nil), http.StatusCreated)["id"].(string)

		opA := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-01", "postingDate": "2026-12-01",
			"lines": []map[string]any{{"itemId": itemAC35, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "10.000000", "unitCost": "10.000000"}},
		}, spv, nil), http.StatusCreated)
		opAID := opA["id"].(string)
		opAPosted := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+opAID+"/post", map[string]any{"version": 1}, spv, nil), http.StatusOK)

		opB := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-01", "postingDate": "2026-12-01",
			"lines": []map[string]any{{"itemId": itemAC35, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "10.000000", "unitCost": "20.000000"}},
		}, spv, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+opB["id"].(string)+"/post", map[string]any{"version": 1}, spv, nil), http.StatusOK)

		adj := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-02", "postingDate": "2026-12-02", "reason": "keluar",
			"lines": []map[string]any{{"itemId": itemAC35, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qtyDelta": "-10.000000"}},
		}, spv, nil), http.StatusCreated)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments/"+adj["id"].(string)+"/post", map[string]any{"version": 1}, spv, nil), http.StatusOK)

		// sales (no inventory:cancel) denied 403; gudang now holds inventory:cancel per A-06 / migration 0076.
		salesNoCancel := loginCookie(t, env.router, "sales.f1@sirkula.local", "SalesPass123!")
		if deny := doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+opAID+"/cancel", map[string]any{
			"version": opAPosted["version"], "reason": "batal A",
		}, salesNoCancel, nil); deny.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for sales cancel without inventory:cancel, got %d", deny.Code)
		}

		// Cancel A with supervisor => qty 0, value 0 (50 variance to inventory variance account)
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-openings/"+opAID+"/cancel", map[string]any{
			"version": opAPosted["version"], "reason": "batal A",
		}, spv, nil), http.StatusOK)

		balRec := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/balances?itemId="+itemAC35, nil, admin, nil)
		body := balRec.Body.String()
		if !strings.Contains(body, `"0.000000"`) || !strings.Contains(body, `"0.00"`) {
			t.Fatalf("AC-35 expected qty 0.000000 value 0.00, got: %s", body)
		}
	})

	// 17. General Ledger & Trial Balance Reports (RPT-09, FIN-03, INV-T02)
	t.Run("Reports_GL_And_TrialBalance", func(t *testing.T) {
		tb := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/reports/trial-balance?asOfDate=2026-12-31", nil, admin, nil), http.StatusOK)
		if tb["totals"] == nil {
			t.Fatalf("expected totals in trial balance: %+v", tb)
		}
		glRec := doCoreReq(t, env.router, http.MethodGet, "/api/reports/general-ledger?fromDate=2026-12-01&toDate=2026-12-31", nil, admin, nil)
		if glRec.Code != http.StatusOK {
			t.Fatalf("GL failed: %d %s", glRec.Code, glRec.Body.String())
		}
	})

	// 16. All F1 Invariants green! (INV-T01..T06, T08..T10, T12..T16)
	t.Run("Invariants_AllGreen", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/system/invariants", nil, admin, nil)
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
		if !report.OK {
			t.Fatalf("invariants failed: %s", rec.Body.String())
		}
		if len(report.Checks) < 14 {
			t.Fatalf("expected at least 14 invariant checks (F0+F1), got %d: %+v", len(report.Checks), report.Checks)
		}
	})
}
