package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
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

func setupCommerceTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	projectRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	pgDataDir := filepath.Join(projectRoot, ".pgdata-f5-test")
	_ = os.RemoveAll(pgDataDir)
	t.Cleanup(func() { _ = os.RemoveAll(pgDataDir) })

	uploadDir := filepath.Join(projectRoot, ".uploads-f5-test")
	_ = os.RemoveAll(uploadDir)
	t.Cleanup(func() { _ = os.RemoveAll(uploadDir) })

	backupDir := filepath.Join(projectRoot, ".backups-f5-test")
	_ = os.RemoveAll(backupDir)
	t.Cleanup(func() { _ = os.RemoveAll(backupDir) })

	const (
		port       = uint32(54345)
		dbName     = "sirkula_f5_test"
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
	if err := db.SeedPurchasing(ctx, migConn); err != nil {
		t.Fatalf("seed f2: %v", err)
	}
	if err := db.SeedSales(ctx, migConn); err != nil {
		t.Fatalf("seed f3: %v", err)
	}
	if err := db.SeedFinance(ctx, migConn); err != nil {
		t.Fatalf("seed f4: %v", err)
	}
	// Run SeedF5 twice to verify idempotency.
	if err := db.SeedCommerce(ctx, migConn); err != nil {
		t.Fatalf("seed f5 first: %v", err)
	}
	if err := db.SeedCommerce(ctx, migConn); err != nil {
		t.Fatalf("seed f5 second: %v", err)
	}

	appPool, err := db.OpenPool(ctx, appConn)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	t.Cleanup(appPool.Close)

	cfg := &config.Config{
		Env:                 "test",
		APIAddr:             "127.0.0.1:4605",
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

func extractField(t *testing.T, body []byte, field string) string {
	t.Helper()
	var wrap struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		t.Fatalf("unmarshal %s failed: %v (%s)", field, err, string(body))
	}
	v, ok := wrap.Data[field]
	if !ok || v == nil {
		t.Fatalf("field %q missing in %s", field, string(body))
	}
	s, ok := v.(string)
	if !ok {
		b, _ := json.Marshal(v)
		return string(b)
	}
	return s
}

func TestCommerceAndDistribution(t *testing.T) {
	env := setupCommerceTestEnv(t)
	ctx := context.Background()

	migPool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer migPool.Close()

	// Ensure accounting period for 2026-12 is open
	_, _ = migPool.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ('period-2026-12', '2026-12', 'Desember 2026', DATE '2026-12-01', DATE '2026-12-31', 'open')
		ON CONFLICT (code) DO UPDATE SET status = 'open'
	`)

	var branchJKT string
	if err := migPool.QueryRow(ctx, `SELECT id FROM branch WHERE code = 'JKT' LIMIT 1`).Scan(&branchJKT); err != nil {
		t.Fatalf("find branch JKT: %v", err)
	}

	// Unauthenticated check on F5 endpoint -> 401
	unauth := doJSON(t, env.router, "GET", "/api/pos/sessions", nil, nil, nil)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauth, got %d: %s", unauth.Code, unauth.Body.String())
	}

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	// Create operational user scoped to JKT with all needed operational roles
	var roleIDs []string
	rows, err := migPool.Query(ctx, `SELECT id FROM role WHERE code IN ('pemilik', 'manajer_penjualan', 'akuntan', 'gudang', 'kasir', 'pembelian', 'penjualan', 'finance')`)
	if err != nil {
		t.Fatalf("query roles: %v", err)
	}
	for rows.Next() {
		var rid string
		if err := rows.Scan(&rid); err != nil {
			t.Fatalf("scan role: %v", err)
		}
		roleIDs = append(roleIDs, rid)
	}
	rows.Close()
	if len(roleIDs) == 0 {
		t.Fatalf("expected operational roles to exist")
	}

	var branchSBY string
	_ = migPool.QueryRow(ctx, `SELECT id FROM branch WHERE code <> 'JKT' LIMIT 1`).Scan(&branchSBY)

	ops := testCreateUser(t, env, admin, "Ops JKT F5", "ops.f5@sirkula.local", "OpsTestPass123!", roleIDs, []string{branchJKT})

	// Setup base master data for F5 tests: UOM, warehouse (JKT), items, vendor, customer, cash account
	res := doJSON(t, env.router, "POST", "/api/uoms", map[string]any{
		"code": "PCS5", "name": "Pieces F5", "isIntegerOnly": true, "active": true,
	}, ops, nil)
	if res.Code != http.StatusCreated {
		t.Fatalf("create uom failed: %d %s", res.Code, res.Body.String())
	}
	uomID := extractField(t, res.Body.Bytes(), "id")

	res = doJSON(t, env.router, "POST", "/api/warehouses", map[string]any{
		"branchId": branchJKT, "code": "WH-F5", "name": "Gudang F5 Jakarta", "type": "regular", "active": true,
	}, ops, nil)
	if res.Code != http.StatusCreated {
		t.Fatalf("create warehouse failed: %d %s", res.Code, res.Body.String())
	}
	whID := extractField(t, res.Body.Bytes(), "id")

	res = doJSON(t, env.router, "POST", "/api/items", map[string]any{
		"sku": "SKU-F5-TPL", "name": "Kaos Polos F5", "itemType": "stock", "baseUomId": uomID, "active": true,
	}, ops, nil)
	if res.Code != http.StatusCreated {
		t.Fatalf("create template item failed: %d %s", res.Code, res.Body.String())
	}
	tplItemID := extractField(t, res.Body.Bytes(), "id")
	if _, err := migPool.Exec(ctx, `
		UPDATE item SET is_template = true, min_stock_qty = 10, max_stock_qty = 50, lead_time_days = 5, default_sales_price = 50000.00
		WHERE id = $1
	`, tplItemID); err != nil {
		t.Fatalf("update template item: %v", err)
	}

	res = doJSON(t, env.router, "POST", "/api/items", map[string]any{
		"sku": "SKU-F5-A", "name": "Produk A F5", "itemType": "stock", "baseUomId": uomID, "active": true,
	}, ops, nil)
	if res.Code != http.StatusCreated {
		t.Fatalf("create item A failed: %d %s", res.Code, res.Body.String())
	}
	itemAID := extractField(t, res.Body.Bytes(), "id")
	_, _ = migPool.Exec(ctx, `UPDATE item SET default_sales_price = 100000.00, min_stock_qty = 5, max_stock_qty = 20, lead_time_days = 3 WHERE id = $1`, itemAID)

	res = doJSON(t, env.router, "POST", "/api/items", map[string]any{
		"sku": "SKU-F5-B", "name": "Produk B F5", "itemType": "stock", "baseUomId": uomID, "active": true,
	}, ops, nil)
	if res.Code != http.StatusCreated {
		t.Fatalf("create item B failed: %d %s", res.Code, res.Body.String())
	}
	itemBID := extractField(t, res.Body.Bytes(), "id")
	_, _ = migPool.Exec(ctx, `UPDATE item SET default_sales_price = 25000.00 WHERE id = $1`, itemBID)

	// Stock opening for itemA (qty 20 @ 60000)
	res = doJSON(t, env.router, "POST", "/api/stock-openings", map[string]any{
		"branchId": branchJKT, "docDate": "2026-12-26", "postingDate": "2026-12-26", "notes": "Saldo awal F5",
		"lines": []map[string]any{
			{"itemId": itemAID, "warehouseId": whID, "uomId": uomID, "qty": "20.000000", "unitCost": "60000.000000"},
		},
	}, ops, nil)
	if res.Code != http.StatusCreated {
		t.Fatalf("create stock opening failed: %d %s", res.Code, res.Body.String())
	}
	soOpenID := extractField(t, res.Body.Bytes(), "id")
	res = doJSON(t, env.router, "POST", "/api/stock-openings/"+soOpenID+"/post", map[string]any{"version": 1}, ops, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("post stock opening failed: %d %s", res.Code, res.Body.String())
	}

	// Vendor & customer
	res = doJSON(t, env.router, "POST", "/api/parties", map[string]any{
		"code": "VEND-F5", "name": "Pemasok F5", "isSupplier": true, "isCustomer": false, "active": true,
	}, ops, nil)
	if res.Code != http.StatusCreated {
		t.Fatalf("create vendor failed: %d %s", res.Code, res.Body.String())
	}
	vendorID := extractField(t, res.Body.Bytes(), "id")

	res = doJSON(t, env.router, "POST", "/api/parties", map[string]any{
		"code": "CUST-F5", "name": "Pelanggan F5", "isSupplier": false, "isCustomer": true, "active": true,
	}, ops, nil)
	if res.Code != http.StatusCreated {
		t.Fatalf("create customer failed: %d %s", res.Code, res.Body.String())
	}
	customerID := extractField(t, res.Body.Bytes(), "id")

	var cashAccID string
	if err := migPool.QueryRow(ctx, `SELECT id FROM account WHERE is_group = false AND active = true AND account_type = 'cash' ORDER BY code LIMIT 1`).Scan(&cashAccID); err != nil {
		if err := migPool.QueryRow(ctx, `SELECT id FROM account WHERE is_group = false AND active = true AND root_type = 'asset' ORDER BY code LIMIT 1`).Scan(&cashAccID); err != nil {
			t.Fatalf("find cash account: %v", err)
		}
	}

	// Cross-branch check (AC-11) if a second branch exists
	if branchSBY != "" {
		other := testCreateUser(t, env, admin, "Ops SBY F5", "ops.sby.f5@sirkula.local", "OpsTestPass123!", roleIDs, []string{branchSBY})
		r := doJSON(t, env.router, "GET", "/api/inventory/restock-suggestions?branchId="+branchJKT, nil, other, nil)
		if r.Code != http.StatusForbidden {
			t.Fatalf("expected 403 cross-branch on restock-suggestions, got %d: %s", r.Code, r.Body.String())
		}
	}

	// 1. Procurement (INV-09, PUR-09, PUR-10)
	t.Run("Procurement_Restock_RFQ_VendorPriceList", func(t *testing.T) {
		res := doJSON(t, env.router, "GET", "/api/inventory/restock-suggestions?branchId="+branchJKT, nil, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("restock suggestions: %d %s", res.Code, res.Body.String())
		}

		res = doJSON(t, env.router, "POST", "/api/inventory/restock-suggestions/generate-pr", map[string]any{
			"branchId": branchJKT,
			"notes":    "PR dari saran restock F5",
			"lines": []map[string]any{
				{"itemId": tplItemID, "warehouseId": whID, "qty": "25.000000", "uomId": uomID},
			},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("generate PR: %d %s", res.Code, res.Body.String())
		}
		if got := extractField(t, res.Body.Bytes(), "status"); got != "draft" {
			t.Fatalf("expected PR draft status, got %q", got)
		}

		// RFQ lifecycle
		res = doJSON(t, env.router, "POST", "/api/rfqs", map[string]any{
			"branchId":  branchJKT,
			"docDate":   "2026-12-26",
			"vendorIds": []string{vendorID},
			"lines": []map[string]any{
				{"itemId": itemAID, "warehouseId": whID, "uomId": uomID, "qty": "10.000000"},
			},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create rfq: %d %s", res.Code, res.Body.String())
		}
		rfqID := extractField(t, res.Body.Bytes(), "id")

		var rfqWrap struct {
			Data struct {
				Lines []struct {
					ID string `json:"id"`
				} `json:"lines"`
			} `json:"data"`
		}
		_ = json.Unmarshal(res.Body.Bytes(), &rfqWrap)
		rfqLineID := rfqWrap.Data.Lines[0].ID

		res = doJSON(t, env.router, "POST", "/api/rfqs/"+rfqID+"/send", map[string]any{"version": 1}, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("send rfq: %d %s", res.Code, res.Body.String())
		}

		res = doJSON(t, env.router, "POST", "/api/rfqs/"+rfqID+"/quotes", map[string]any{
			"vendorId": vendorID, "quoteDate": "2026-12-26", "leadTimeDays": 4, "paymentTerms": "NET30",
			"lines": []map[string]any{
				{"rfqLineId": rfqLineID, "unitPrice": "55000.000000", "leadTimeDays": 4},
			},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("record quote: %d %s", res.Code, res.Body.String())
		}

		res = doJSON(t, env.router, "GET", "/api/rfqs/"+rfqID+"/compare", nil, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("compare rfq: %d %s", res.Code, res.Body.String())
		}

		res = doJSON(t, env.router, "POST", "/api/rfqs/"+rfqID+"/award", map[string]any{
			"version": 2, "vendorId": vendorID, "notes": "Penawaran terbaik",
		}, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("award rfq: %d %s", res.Code, res.Body.String())
		}

		// Vendor Price List & import
		res = doJSON(t, env.router, "POST", "/api/vendor-price-lists", map[string]any{
			"vendorId": vendorID, "code": "VPL-F5-01", "name": "Harga Pemasok F5",
			"effectiveFrom": "2026-01-01",
			"lines": []map[string]any{
				{"itemId": itemAID, "uomId": uomID, "minQty": "1.000000", "unitPrice": "58000.000000", "leadTimeDays": 3},
			},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create vendor price list: %d %s", res.Code, res.Body.String())
		}

		res = doJSON(t, env.router, "POST", "/api/vendor-price-lists/import", map[string]any{
			"items": []map[string]any{
				{
					"vendorId": vendorID, "code": "VPL-F5-02", "name": "Harga Import F5",
					"effectiveFrom": "2026-01-01",
					"lines": []map[string]any{
						{"itemId": itemBID, "uomId": uomID, "minQty": "1.000000", "unitPrice": "15000.000000", "leadTimeDays": 2},
					},
				},
			},
		}, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("import vendor price list: %d %s", res.Code, res.Body.String())
		}
	})

	// 2. Catalog (MD-12, MD-17, MD-18, MD-19, SAL-13, MFG-07)
	t.Run("Catalog_Variants_Bundles_Substitutes_PartnerCodes_Promos_Repack", func(t *testing.T) {
		res := doJSON(t, env.router, "POST", "/api/items/"+tplItemID+"/variants", map[string]any{
			"sku": "SKU-F5-TPL-RED-M", "name": "Kaos Polos F5 Merah M",
			"variantAttributes": map[string]string{"color": "red", "size": "M"},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create variant: %d %s", res.Code, res.Body.String())
		}
		res = doJSON(t, env.router, "GET", "/api/items/"+tplItemID+"/variants", nil, ops, nil)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "SKU-F5-TPL-RED-M") {
			t.Fatalf("list variants: %d %s", res.Code, res.Body.String())
		}

		// Bundle (service parent item)
		res = doJSON(t, env.router, "POST", "/api/items", map[string]any{
			"sku": "SKU-F5-BND", "name": "Paket Hemat F5", "itemType": "service", "baseUomId": uomID, "active": true,
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create bundle item: %d %s", res.Code, res.Body.String())
		}
		bndItemID := extractField(t, res.Body.Bytes(), "id")

		res = doJSON(t, env.router, "POST", "/api/bundles", map[string]any{
			"itemId": bndItemID, "name": "Paket Hemat A+B",
			"components": []map[string]any{
				{"componentItemId": itemAID, "uomId": uomID, "qty": "1.000000"},
				{"componentItemId": itemBID, "uomId": uomID, "qty": "2.000000"},
			},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create bundle: %d %s", res.Code, res.Body.String())
		}
		bundleID := extractField(t, res.Body.Bytes(), "id")

		res = doJSON(t, env.router, "GET", "/api/bundles/"+bundleID+"/expand?qty=3", nil, ops, nil)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "6.000000") {
			t.Fatalf("expand bundle: %d %s", res.Code, res.Body.String())
		}

		// Substitutes
		res = doJSON(t, env.router, "POST", "/api/items/"+itemAID+"/substitutes", map[string]any{
			"substituteItemId": itemBID, "isBidirectional": true, "priority": 1,
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("add substitute: %d %s", res.Code, res.Body.String())
		}
		res = doJSON(t, env.router, "GET", "/api/items/"+itemBID+"/substitutes", nil, ops, nil)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), itemAID) {
			t.Fatalf("bidirectional substitute missing: %d %s", res.Code, res.Body.String())
		}

		// Partner Item Code
		res = doJSON(t, env.router, "POST", "/api/partner-item-codes", map[string]any{
			"partyId": customerID, "itemId": itemAID, "kind": "customer", "partnerSku": "CUST-SKU-99", "partnerName": "Alias Pelanggan A",
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create partner code: %d %s", res.Code, res.Body.String())
		}

		// Promo rule + evaluation
		res = doJSON(t, env.router, "POST", "/api/promos", map[string]any{
			"code": "PROMO-F5-10", "name": "Diskon 10%", "promoType": "percent_discount",
			"minQty": "2.000000", "minAmount": "0.00", "discountPercent": "10.0000",
			"priority": 1, "stackable": false, "startDate": "2026-01-01", "active": true,
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create promo: %d %s", res.Code, res.Body.String())
		}
		res = doJSON(t, env.router, "POST", "/api/promos/evaluate", map[string]any{
			"branchId": branchJKT, "date": "2026-12-26",
			"lines": []map[string]any{
				{"itemId": itemAID, "qty": "3.000000", "amount": "300000.00"},
			},
		}, ops, nil)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "30000.00") {
			t.Fatalf("evaluate promo: %d %s", res.Code, res.Body.String())
		}

		// Repack: 2 itemA out -> 4 itemB in (preserves total value)
		res = doJSON(t, env.router, "POST", "/api/repacks", map[string]any{
			"branchId": branchJKT, "docDate": "2026-12-26", "postingDate": "2026-12-26", "notes": "Pecah paket",
			"lines": []map[string]any{
				{"direction": "in", "itemId": itemAID, "warehouseId": whID, "uomId": uomID, "qty": "2.000000"},
				{"direction": "out", "itemId": itemBID, "warehouseId": whID, "uomId": uomID, "qty": "4.000000"},
			},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create repack: %d %s", res.Code, res.Body.String())
		}
		repackID := extractField(t, res.Body.Bytes(), "id")
		res = doJSON(t, env.router, "POST", "/api/repacks/"+repackID+"/post", map[string]any{"version": 1}, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("post repack: %d %s", res.Code, res.Body.String())
		}
	})

	// 3. Fulfillment (SAL-16, SAL-17, SAL-18, INV-13, INV-14)
	t.Run("Fulfillment_ATP_Picking_Shipment_Mobile_Labels", func(t *testing.T) {
		res := doJSON(t, env.router, "GET", "/api/inventory/atp?itemId="+itemAID+"&warehouseId="+whID+"&branchId="+branchJKT+"&requiredQty=5", nil, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("get ATP: %d %s", res.Code, res.Body.String())
		}

		res = doJSON(t, env.router, "POST", "/api/pick-lists", map[string]any{
			"branchId": branchJKT, "warehouseId": whID, "docDate": "2026-12-26", "pickerName": "Budi",
			"lines": []map[string]any{
				{"itemId": itemAID, "uomId": uomID, "requestedQty": "2.000000"},
			},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create pick list: %d %s", res.Code, res.Body.String())
		}
		pickID := extractField(t, res.Body.Bytes(), "id")

		res = doJSON(t, env.router, "POST", "/api/pick-lists/"+pickID+"/confirm", nil, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("confirm pick list: %d %s", res.Code, res.Body.String())
		}
		res = doJSON(t, env.router, "POST", "/api/pick-lists/"+pickID+"/pack", map[string]any{
			"packages": []map[string]any{
				{"packageNo": "KOLI-1", "weightKg": "2.500000", "dimensions": "30x20x10"},
			},
		}, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("pack pick list: %d %s", res.Code, res.Body.String())
		}
		res = doJSON(t, env.router, "GET", "/api/pick-lists/"+pickID+"/label", nil, ops, nil)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "KOLI-1") {
			t.Fatalf("pick list label: %d %s", res.Code, res.Body.String())
		}

		// Shipment lifecycle
		res = doJSON(t, env.router, "POST", "/api/shipments", map[string]any{
			"branchId": branchJKT, "pickListId": pickID, "courierName": "JNE",
			"driverName": "Andi", "vehicleNo": "B 1234 XY", "trackingNo": "RESI-F5-001",
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create shipment: %d %s", res.Code, res.Body.String())
		}
		shipID := extractField(t, res.Body.Bytes(), "id")
		if r := doJSON(t, env.router, "POST", "/api/shipments/"+shipID+"/dispatch", nil, ops, nil); r.Code != http.StatusOK {
			t.Fatalf("dispatch shipment: %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, env.router, "POST", "/api/shipments/"+shipID+"/deliver", map[string]any{
			"receiverName": "Siti", "podNotes": "Diterima baik",
		}, ops, nil); r.Code != http.StatusOK {
			t.Fatalf("deliver shipment: %d %s", r.Code, r.Body.String())
		}

		// Mobile lookup & barcode labels
		if r := doJSON(t, env.router, "GET", "/api/warehouse/mobile/lookup?code=SKU-F5-A&branchId="+branchJKT, nil, ops, nil); r.Code != http.StatusOK {
			t.Fatalf("mobile lookup: %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, env.router, "GET", "/api/labels/items?ids="+itemAID+"&copies=2", nil, ops, nil); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "SKU-F5-A") {
			t.Fatalf("item labels: %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, env.router, "GET", "/api/labels/locations?warehouseId="+whID+"&rack=R-A1", nil, ops, nil); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "R-A1") {
			t.Fatalf("location labels: %d %s", r.Code, r.Body.String())
		}
	})

	// 4. POS Full-Day Balanced Session (POS-01..POS-07)
	t.Run("POS_FullDay_Balanced_Session", func(t *testing.T) {
		res := doJSON(t, env.router, "POST", "/api/pos/sessions", map[string]any{
			"branchId": branchJKT, "warehouseId": whID, "cashAccountId": cashAccID,
			"openingFloat": "500000.00", "notes": "Shift Pagi F5",
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("open pos session: %d %s", res.Code, res.Body.String())
		}
		sessID := extractField(t, res.Body.Bytes(), "id")

		// C-05: cash movement without counterAccountId must be rejected (400)
		if r := doJSON(t, env.router, "POST", "/api/pos/sessions/"+sessID+"/cash-movement", map[string]any{
			"direction": "in", "amount": "100000.00", "reason": "Tanpa akun lawan",
		}, ops, nil); r.Code != http.StatusBadRequest {
			t.Fatalf("cash in without counterAccountId expected 400 (C-05), got %d: %s", r.Code, r.Body.String())
		}
		var counterAccID string
		if err := migPool.QueryRow(ctx, `SELECT id FROM account WHERE is_group = false AND active = true AND id <> $1 AND root_type = 'asset' ORDER BY code LIMIT 1`, cashAccID).Scan(&counterAccID); err != nil {
			t.Fatalf("find counter account: %v", err)
		}

		// Cash in +100000, Cash out -50000 with counterAccountId
		if r := doJSON(t, env.router, "POST", "/api/pos/sessions/"+sessID+"/cash-movement", map[string]any{
			"direction": "in", "amount": "100000.00", "reason": "Tambah modal receh", "counterAccountId": counterAccID,
		}, ops, nil); r.Code != http.StatusCreated {
			t.Fatalf("cash in: %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, env.router, "POST", "/api/pos/sessions/"+sessID+"/cash-movement", map[string]any{
			"direction": "out", "amount": "50000.00", "reason": "Beli kantong plastik", "counterAccountId": counterAccID,
		}, ops, nil); r.Code != http.StatusCreated {
			t.Fatalf("cash out: %d %s", r.Code, r.Body.String())
		}

		// Catalog search
		if r := doJSON(t, env.router, "GET", "/api/pos/catalog?q=Produk&branchId="+branchJKT+"&warehouseId="+whID, nil, ops, nil); r.Code != http.StatusOK {
			t.Fatalf("pos catalog: %d %s", r.Code, r.Body.String())
		}

		// Sale: 2 x itemA @ 100000 = 200000 (cash 150000 + qris 50000 with MDR 350)
		// Omit docDate/postingDate so the server uses today's WIB date (consistent with opening stock posting_at).
		res = doJSON(t, env.router, "POST", "/api/pos/sales", map[string]any{
			"sessionId": sessID, "branchId": branchJKT, "warehouseId": whID,
			"lines": []map[string]any{
				{"itemId": itemAID, "uomId": uomID, "qty": "2.000000", "unitPrice": "100000.000000"},
			},
			"payments": []map[string]any{
				{"method": "cash", "amount": "150000.00"},
				{"method": "qris", "amount": "50000.00", "mdrAmount": "350.00", "reference": "QRIS-001"},
			},
		}, ops, nil)
		if res.Code != http.StatusCreated {
			t.Fatalf("create pos sale: %d %s", res.Code, res.Body.String())
		}
		saleID := extractField(t, res.Body.Bytes(), "id")

		// Post idempotently twice with same Idempotency-Key
		r1 := doJSON(t, env.router, "POST", "/api/pos/sales/"+saleID+"/post", map[string]any{"version": 1}, ops, map[string]string{
			"Idempotency-Key": "pos-post-f5-001",
		})
		if r1.Code != http.StatusOK {
			t.Fatalf("post pos sale: %d %s", r1.Code, r1.Body.String())
		}
		r2 := doJSON(t, env.router, "POST", "/api/pos/sales/"+saleID+"/post", map[string]any{"version": 1}, ops, map[string]string{
			"Idempotency-Key": "pos-post-f5-001",
		})
		if r2.Code != http.StatusOK {
			t.Fatalf("idempotent repost pos sale: %d %s", r2.Code, r2.Body.String())
		}

		// Thermal receipt
		recRes := doJSON(t, env.router, "GET", "/api/pos/sales/"+saleID+"/receipt?width=58mm", nil, ops, nil)
		if recRes.Code != http.StatusOK || !strings.Contains(recRes.Body.String(), "58mm") {
			t.Fatalf("pos receipt: %d %s", recRes.Code, recRes.Body.String())
		}

		// Close session with exact expected cash: 500000 + 100000 - 50000 + 150000 = 700000.00
		closeRes := doJSON(t, env.router, "POST", "/api/pos/sessions/"+sessID+"/close", map[string]any{
			"countedCash": "700000.00", "notes": "Tutup shift seimbang",
		}, ops, nil)
		if closeRes.Code != http.StatusOK {
			t.Fatalf("close pos session: %d %s", closeRes.Code, closeRes.Body.String())
		}
		if v := extractField(t, closeRes.Body.Bytes(), "varianceAmount"); v != "0.00" {
			t.Fatalf("expected 0.00 variance, got %s (%s)", v, closeRes.Body.String())
		}
	})

	// 5. Collections & Email (SAL-19, ADM-15, DOC-07)
	t.Run("Collections_And_Email", func(t *testing.T) {
		res := doJSON(t, env.router, "GET", "/api/collections/overdue?branchId="+branchJKT, nil, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("list overdue: %d %s", res.Code, res.Body.String())
		}

		// Email settings: password never returned
		res = doJSON(t, env.router, "PUT", "/api/settings/email", map[string]any{
			"enabled": false, "host": "smtp.internal.local", "port": 587,
			"username": "erp", "password": "SuperSecretSMTPPassword!",
			"fromEmail": "erp@sirkula.local", "fromName": "Sirkula ERP", "useTls": true,
		}, admin, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("update email settings: %d %s", res.Code, res.Body.String())
		}
		if strings.Contains(res.Body.String(), "SuperSecretSMTPPassword") {
			t.Fatalf("SMTP password leaked in PUT response!")
		}

		res = doJSON(t, env.router, "GET", "/api/settings/email", nil, admin, nil)
		if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "SuperSecretSMTPPassword") {
			t.Fatalf("SMTP password leaked or GET failed: %d %s", res.Code, res.Body.String())
		}

		// Send document email for a real quotation while SMTP disabled -> skipped_smtp_disabled cleanly
		qRes := doJSON(t, env.router, "POST", "/api/quotations", map[string]any{
			"customerId": customerID, "branchId": branchJKT, "docDate": "2026-12-26", "validUntil": "2027-01-25",
			"lines": []map[string]any{
				{"itemId": itemAID, "uomId": uomID, "qty": "1.000000", "unitPrice": "100000.000000"},
			},
		}, ops, nil)
		if qRes.Code != http.StatusCreated {
			t.Fatalf("create quotation for email test: %d %s", qRes.Code, qRes.Body.String())
		}
		realQuoteID := extractField(t, qRes.Body.Bytes(), "id")

		res = doJSON(t, env.router, "POST", "/api/email/send-document", map[string]any{
			"entity": "quotation", "entityId": realQuoteID, "branchId": branchJKT,
			"to": []string{"pelanggan@contoh.id"}, "subject": "Penawaran Uji F5", "body": "Terlampir.",
		}, ops, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("send document email: %d %s", res.Code, res.Body.String())
		}
		if st := extractField(t, res.Body.Bytes(), "status"); st != "skipped_smtp_disabled" {
			t.Fatalf("expected skipped_smtp_disabled, got %q", st)
		}
	})

	// 6. System Invariants (INV-T01..INV-T17)
	t.Run("Invariants_AllGreen", func(t *testing.T) {
		res := doJSON(t, env.router, "GET", "/api/system/invariants", nil, admin, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("invariants endpoint failed: %d %s", res.Code, res.Body.String())
		}
		var out struct {
			OK     bool `json:"ok"`
			Checks []struct {
				ID     string `json:"id"`
				OK     bool   `json:"ok"`
				Detail string `json:"detail"`
			} `json:"checks"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode invariants: %v", err)
		}
		if !out.OK {
			for _, ch := range out.Checks {
				if !ch.OK {
					t.Errorf("invariant %s FAILED: %s", ch.ID, ch.Detail)
				}
			}
			t.Fatalf("one or more invariants failed after F5 operations")
		}
	})
}
