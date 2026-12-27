package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sirkula/api/internal/shared"
	"strings"
	"sync"
	"testing"
	"time"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
	"sirkula/api/internal/httpapi"
	"sirkula/api/internal/jobs"
	"sirkula/api/internal/system"
)

func setupSalesTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	projectRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	pgDataDir := filepath.Join(projectRoot, ".pgdata-f3-test")
	_ = os.RemoveAll(pgDataDir)
	t.Cleanup(func() { _ = os.RemoveAll(pgDataDir) })

	uploadDir := filepath.Join(projectRoot, ".uploads-f3-test")
	_ = os.RemoveAll(uploadDir)
	t.Cleanup(func() { _ = os.RemoveAll(uploadDir) })

	backupDir := filepath.Join(projectRoot, ".backups-f3-test")
	_ = os.RemoveAll(backupDir)
	t.Cleanup(func() { _ = os.RemoveAll(backupDir) })

	const (
		port       = uint32(54343)
		dbName     = "sirkula_f3_test"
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
	// Run SeedF3 twice to verify idempotency.
	if err := db.SeedSales(ctx, migConn); err != nil {
		t.Fatalf("seed f3 first: %v", err)
	}
	if err := db.SeedSales(ctx, migConn); err != nil {
		t.Fatalf("seed f3 second: %v", err)
	}

	appPool, err := db.OpenPool(ctx, appConn)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	t.Cleanup(appPool.Close)

	cfg := &config.Config{
		Env:                 "test",
		APIAddr:             "127.0.0.1:4603",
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

func TestSalesAndInventory(t *testing.T) {
	env := setupSalesTestEnv(t)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	// Open current period for posting dates.
	today := shared.TodayDate(shared.DefaultTimezone)
	monthStart := time.Now().UTC().Format("2006-01") + "-01"
	y, m, _ := time.Now().UTC().Date()
	monthEnd := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	periodCode := time.Now().UTC().Format("2006-01")

	branchesRes := doCoreReq(t, env.router, http.MethodGet, "/api/branches", nil, admin, nil)
	if branchesRes.Code != http.StatusOK {
		t.Fatalf("list branches: %d %s", branchesRes.Code, branchesRes.Body.String())
	}
	var brWrap struct {
		Data []map[string]any `json:"data"`
	}
	_ = json.Unmarshal(branchesRes.Body.Bytes(), &brWrap)
	if len(brWrap.Data) < 2 {
		t.Fatalf("expected at least 2 seeded branches, got %d", len(brWrap.Data))
	}
	branchA := brWrap.Data[0]["id"].(string)
	branchB := brWrap.Data[1]["id"].(string)

	// Ensure accounting period exists covering today.
	_ = doCoreReq(t, env.router, http.MethodPost, "/api/periods", map[string]any{
		"code": periodCode, "name": "Periode Uji " + periodCode,
		"startDate": monthStart, "endDate": monthEnd,
	}, admin, nil)

	// Create actors for RBAC & SoD.
	salesA := testCreateUser(t, env, admin, "Sales JKT", "sales-jkt@sirkula.local", "PassAman123!", []string{"role-sales"}, []string{branchA})
	mgrA := testCreateUser(t, env, admin, "Mgr Jual JKT", "mgr-jkt@sirkula.local", "PassAman123!", []string{"role-manajer_penjualan"}, []string{branchA})
	gudangA := testCreateUser(t, env, admin, "Gudang JKT", "gudang-jkt@sirkula.local", "PassAman123!", []string{"role-gudang"}, []string{branchA})
	finA := testCreateUser(t, env, admin, "Finance JKT", "fin-jkt@sirkula.local", "PassAman123!", []string{"role-finance"}, []string{branchA})
	owner := testCreateUser(t, env, admin, "Pemilik", "pemilik-f3@sirkula.local", "PassAman123!", []string{"role-pemilik"}, []string{branchA, branchB})
	finB := testCreateUser(t, env, admin, "Finance SBY", "fin-sby@sirkula.local", "PassAman123!", []string{"role-finance"}, []string{branchB})
	_ = finB

	// Get warehouses for branchA and branchB.
	whAResp := doCoreReq(t, env.router, http.MethodGet, "/api/warehouses?branchId="+branchA+"&type=regular", nil, admin, nil)
	var whWrap struct {
		Data []map[string]any `json:"data"`
	}
	_ = json.Unmarshal(whAResp.Body.Bytes(), &whWrap)
	if len(whWrap.Data) == 0 {
		t.Fatalf("expected regular warehouse in branchA")
	}
	whA := whWrap.Data[0]["id"].(string)

	whBResp := doCoreReq(t, env.router, http.MethodGet, "/api/warehouses?branchId="+branchB+"&type=regular", nil, admin, nil)
	var whBWrap struct {
		Data []map[string]any `json:"data"`
	}
	_ = json.Unmarshal(whBResp.Body.Bytes(), &whBWrap)
	whB := whBWrap.Data[0]["id"].(string)

	// Get base UOM (pcs).
	uomResp := doCoreReq(t, env.router, http.MethodGet, "/api/uoms", nil, admin, nil)
	var uomWrap struct {
		Data []map[string]any `json:"data"`
	}
	_ = json.Unmarshal(uomResp.Body.Bytes(), &uomWrap)
	uomPCS := uomWrap.Data[0]["id"].(string)

	// Get bank account for branchA.
	bankResp := doCoreReq(t, env.router, http.MethodGet, "/api/bank-accounts?branchId="+branchA, nil, finA, nil)
	var bankWrap struct {
		Data []map[string]any `json:"data"`
	}
	_ = json.Unmarshal(bankResp.Body.Bytes(), &bankWrap)
	if len(bankWrap.Data) == 0 {
		t.Fatalf("expected bank account in branchA: %s", bankResp.Body.String())
	}
	bankA := bankWrap.Data[0]["id"].(string)

	// Create items: regular item (AC-06/07/08/13/39/43) and batch+expiry item (AC-18/44/45).
	itemReg := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "F3-REG-01", "name": "Beras Reguler", "itemType": "stock",
		"baseUomId": uomPCS, "hasBatch": false, "hasSerial": false, "hasExpiry": false, "active": true,
	}, admin)
	itemRegID := testField(t, itemReg, "id")

	itemConc := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "F3-CONC-01", "name": "Barang Rebutan", "itemType": "stock",
		"baseUomId": uomPCS, "hasBatch": false, "hasSerial": false, "hasExpiry": false, "active": true,
	}, admin)
	itemConcID := testField(t, itemConc, "id")

	itemCount := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "F3-CNT-01", "name": "Barang Opname AC39", "itemType": "stock",
		"baseUomId": uomPCS, "hasBatch": false, "hasSerial": false, "hasExpiry": false, "active": true,
	}, admin)
	itemCountID := testField(t, itemCount, "id")

	itemBatch := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "F3-LOT-01", "name": "Susu Ber-batch", "itemType": "stock",
		"baseUomId": uomPCS, "hasBatch": true, "hasSerial": false, "hasExpiry": true, "active": true,
	}, admin)
	itemBatchID := testField(t, itemBatch, "id")

	// Create customers and supplier.
	cust1 := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "PLG-F3-01", "name": "PT Pelanggan Satu", "isCustomer": true, "isSupplier": false, "active": true,
	}, mgrA)
	cust1ID := testField(t, cust1, "id")

	cust2 := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "PLG-F3-02", "name": "PT Pelanggan Dua", "isCustomer": true, "isSupplier": false, "active": true,
	}, mgrA)
	cust2ID := testField(t, cust2, "id")

	custCredit := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "PLG-F3-CR", "name": "PT Pelanggan Kredit", "isCustomer": true, "isSupplier": false,
		"creditLimit": "10000000.00", "active": true,
	}, mgrA)
	custCreditID := testField(t, custCredit, "id")

	// Create opening stock:
	// - itemReg: 60 @ 100.000 (AC-06)
	// - itemConc: 1 @ 50.000 (AC-08)
	// - itemCount: 10 @ 20.000 (AC-39)
	op := testPostCreated(t, env, "/api/stock-openings", map[string]any{
		"branchId": branchA, "postingDate": today, "notes": "Saldo awal F3",
		"lines": []map[string]any{
			{"itemId": itemRegID, "warehouseId": whA, "uomId": uomPCS, "qty": "60", "unitCost": "100000.00"},
			{"itemId": itemConcID, "warehouseId": whA, "uomId": uomPCS, "qty": "1", "unitCost": "50000.00"},
			{"itemId": itemCountID, "warehouseId": whA, "uomId": uomPCS, "qty": "10", "unitCost": "20000.00"},
		},
	}, gudangA)
	_ = testPostIdem(t, env, "/api/stock-openings/"+testField(t, op, "id")+"/post", map[string]any{"version": testInt(t, op, "version")}, gudangA, "f3-op-1")

	// Batch opening stock for AC-44/45/18:
	expPast := time.Now().UTC().AddDate(0, 0, -5).Format("2006-01-02")
	expSoon := time.Now().UTC().AddDate(0, 0, 15).Format("2006-01-02")
	expLater := time.Now().UTC().AddDate(0, 0, 90).Format("2006-01-02")
	opBatch := testPostCreated(t, env, "/api/stock-openings", map[string]any{
		"branchId": branchA, "postingDate": today, "notes": "Saldo awal batch F3",
		"lines": []map[string]any{
			{
				"itemId": itemBatchID, "warehouseId": whA, "uomId": uomPCS, "qty": "30", "unitCost": "10000.00",
				"allocations": []map[string]any{
					{"batchNo": "LOT-EXP", "expiryDate": expPast, "baseQty": "10"},
					{"batchNo": "LOT-SOON", "expiryDate": expSoon, "baseQty": "10"},
					{"batchNo": "LOT-LATER", "expiryDate": expLater, "baseQty": "10"},
				},
			},
		},
	}, gudangA)
	_ = testPostIdem(t, env, "/api/stock-openings/"+testField(t, opBatch, "id")+"/post", map[string]any{"version": testInt(t, opBatch, "version")}, gudangA, "f3-op-batch")

	// --- Subtest 1: SAL-03 Price List & SAL-01 Quotation -> SO ---
	t.Run("PriceList_And_Quotation", func(t *testing.T) {
		pl := testPostCreated(t, env, "/api/price-lists", map[string]any{
			"code": "PL-F3-C1", "name": "Harga Khusus PLG-1", "partyId": cust1ID,
			"effectiveFrom": monthStart, "priority": 10, "active": true,
			"items": []map[string]any{
				{"itemId": itemRegID, "uomId": uomPCS, "minQty": "1", "unitPrice": "150000.00"},
			},
		}, mgrA)
		_ = testField(t, pl, "id")

		res := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/price-lists/resolve?customerId="+cust1ID+"&itemId="+itemRegID+"&uomId="+uomPCS+"&qty=5&date="+today, nil, salesA, nil), http.StatusOK)
		if !strings.HasPrefix(testField(t, res, "unitPrice"), "150000") {
			t.Fatalf("expected resolved price 150000, got %+v", res)
		}

		q := testPostCreated(t, env, "/api/quotations", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "docDate": today, "validUntil": monthEnd,
			"lines": []map[string]any{
				{"itemId": itemRegID, "warehouseId": whA, "uomId": uomPCS, "qty": "5", "unitPrice": "150000.00"},
			},
		}, salesA)
		qID := testField(t, q, "id")
		q = testPost(t, env, "/api/quotations/"+qID+"/post", map[string]any{"version": testInt(t, q, "version")}, salesA)
		q = testPost(t, env, "/api/quotations/"+qID+"/status", map[string]any{"version": testInt(t, q, "version"), "outcome": "menang"}, salesA)
		soFromQ := testPostCreated(t, env, "/api/quotations/"+qID+"/to-order", nil, salesA)
		if testField(t, soFromQ, "customerId") != cust1ID {
			t.Fatalf("expected SO customer %s, got %+v", cust1ID, soFromQ)
		}
		// Print quotation & proforma (SAL-28)
		testExpect(t, env, http.MethodGet, "/api/quotations/"+qID+"/print", nil, salesA, http.StatusOK)
		testExpect(t, env, http.MethodGet, "/api/sales-orders/"+testField(t, soFromQ, "id")+"/proforma", nil, salesA, http.StatusOK)
	})

	// --- Subtest 2: AC-06 Full Sales Cycle ---
	t.Run("AC06_FullCycle", func(t *testing.T) {
		so := testPostCreated(t, env, "/api/sales-orders", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "docDate": today,
			"lines": []map[string]any{
				{"itemId": itemRegID, "warehouseId": whA, "uomId": uomPCS, "qty": "30", "unitPrice": "150000.00"},
			},
		}, mgrA)
		soID := testField(t, so, "id")
		so = testPostIdem(t, env, "/api/sales-orders/"+soID+"/post", map[string]any{"version": testInt(t, so, "version")}, mgrA, "ac06-so")
		soLines := testList(t, so, "lines")
		soLineID := testField(t, soLines[0].(map[string]any), "id")

		dn := testPostCreated(t, env, "/api/delivery-notes", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "salesOrderId": soID,
			"docDate": today, "postingDate": today,
			"lines": []map[string]any{
				{"salesOrderLineId": soLineID, "itemId": itemRegID, "warehouseId": whA, "uomId": uomPCS, "qty": "30"},
			},
		}, gudangA)
		dnID := testField(t, dn, "id")
		dn = testPostIdem(t, env, "/api/delivery-notes/"+dnID+"/post", map[string]any{"version": testInt(t, dn, "version")}, gudangA, "ac06-dn")
		dnLines := testList(t, dn, "lines")
		dnLineID := testField(t, dnLines[0].(map[string]any), "id")

		// Verify delivery note print has NO prices (DOC-02).
		dnPrint := testExpect(t, env, http.MethodGet, "/api/delivery-notes/"+dnID+"/print", nil, gudangA, http.StatusOK)
		if strings.Contains(dnPrint.Body.String(), "150000") || strings.Contains(dnPrint.Body.String(), "4500000") {
			t.Fatalf("delivery note print MUST NOT contain prices")
		}

		// Sales invoice from DN.
		si := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "salesOrderId": soID, "deliveryNoteId": dnID,
			"docDate": today, "postingDate": today,
			"lines": []map[string]any{
				{"salesOrderLineId": soLineID, "deliveryNoteLineId": dnLineID, "itemId": itemRegID, "warehouseId": whA, "uomId": uomPCS, "qty": "30", "unitPrice": "150000.00"},
			},
		}, finA)
		siID := testField(t, si, "id")
		si = testPostIdem(t, env, "/api/sales-invoices/"+siID+"/post", map[string]any{"version": testInt(t, si, "version")}, finA, "ac06-si")

		// Return 2 sellable items.
		ret := testPostCreated(t, env, "/api/sales-returns", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "deliveryNoteId": dnID, "salesInvoiceId": siID,
			"warehouseId": whA, "docDate": today, "postingDate": today, "reason": "Retur layak jual",
			"lines": []map[string]any{
				{"deliveryNoteLineId": dnLineID, "itemId": itemRegID, "uomId": uomPCS, "qty": "2"},
			},
		}, gudangA)
		retID := testField(t, ret, "id")
		_ = testPost(t, env, "/api/sales-returns/"+retID+"/post", map[string]any{"version": testInt(t, ret, "version")}, gudangA)

		// Credit note for the 2 returned items (2 * 150.000 = 300.000).
		cn := testPostCreated(t, env, "/api/credit-notes", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "direction": "credit", "kind": "return",
			"salesInvoiceId": siID, "salesReturnId": retID,
			"docDate": today, "postingDate": today, "reason": "Nota kredit retur",
			"lines": []map[string]any{
				{"itemId": itemRegID, "description": "Retur 2 pcs", "qty": "2", "unitPrice": "150000.00"},
			},
		}, finA)
		_ = testPost(t, env, "/api/credit-notes/"+testField(t, cn, "id")+"/post", map[string]any{"version": testInt(t, cn, "version")}, finA)

		// Customer pays 2.000.000.
		rec := testPostCreated(t, env, "/api/customer-receipts", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "kind": "receipt", "bankAccountId": bankA,
			"docDate": today, "postingDate": today, "amount": "2000000.00",
			"allocations": []map[string]any{
				{"invoiceId": siID, "amount": "2000000.00"},
			},
		}, finA)
		_ = testPostIdem(t, env, "/api/customer-receipts/"+testField(t, rec, "id")+"/post", map[string]any{"version": testInt(t, rec, "version")}, finA, "ac06-rcpt")

		// Verify stock balance = 32.
		balResp := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/balances?itemId="+itemRegID+"&warehouseId="+whA, nil, owner, nil)
		var balWrap struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal(balResp.Body.Bytes(), &balWrap)
		if len(balWrap.Data) == 0 || !strings.HasPrefix(balWrap.Data[0]["qty"].(string), "32.000") {
			t.Fatalf("AC-06: expected stock 32, got %s", balResp.Body.String())
		}

		// Verify AR aging shows 2.200.000 remaining.
		arResp := doCoreReq(t, env.router, http.MethodGet, "/api/reports/ar-aging?asOf="+today+"&branchId="+branchA+"&customerId="+cust1ID, nil, finA, nil)
		if arResp.Code != http.StatusOK || !strings.Contains(arResp.Body.String(), "2200000.00") {
			t.Fatalf("AC-06: expected AR outstanding 2200000.00, got %d %s", arResp.Code, arResp.Body.String())
		}

		// Verify sales report & AC-47 cost hiding for Sales role.
		rptOwner := doCoreReq(t, env.router, http.MethodGet, "/api/reports/sales?from="+monthStart+"&to="+monthEnd+"&branchId="+branchA+"&groupBy=item", nil, owner, nil)
		if rptOwner.Code != http.StatusOK || !strings.Contains(rptOwner.Body.String(), "4200000.00") || !strings.Contains(rptOwner.Body.String(), "2800000.00") {
			t.Fatalf("AC-06: expected netSales 4200000 & cogs 2800000 for owner, got %d %s", rptOwner.Code, rptOwner.Body.String())
		}
		rptSales := doCoreReq(t, env.router, http.MethodGet, "/api/reports/sales?from="+monthStart+"&to="+monthEnd+"&branchId="+branchA+"&groupBy=item", nil, salesA, nil)
		if rptSales.Code == http.StatusOK && (strings.Contains(rptSales.Body.String(), "cogs") || strings.Contains(rptSales.Body.String(), "grossMargin")) {
			t.Fatalf("AC-47: sales report MUST hide cogs/margin for role without costing:view: %s", rptSales.Body.String())
		}

		// Verify document chain (DOC-03) and dashboard queues (RPT-01).
		testExpect(t, env, http.MethodGet, "/api/document-chain/sales_invoice/"+siID, nil, finA, http.StatusOK)
		testExpect(t, env, http.MethodGet, "/api/dashboard/queues?branchId="+branchA, nil, owner, http.StatusOK)
		testExpect(t, env, http.MethodGet, "/api/reports/customer-statement?customerId="+cust1ID+"&from="+monthStart+"&to="+monthEnd+"&branchId="+branchA, nil, finA, http.StatusOK)
		testExpect(t, env, http.MethodGet, "/api/reports/customer-statement/print?customerId="+cust1ID+"&from="+monthStart+"&to="+monthEnd+"&branchId="+branchA, nil, finA, http.StatusOK)
	})

	// --- Subtest 3: AC-07 Partial Delivery & Reservation ---
	t.Run("AC07_PartialDelivery_Reservation", func(t *testing.T) {
		so := testPostCreated(t, env, "/api/sales-orders", map[string]any{
			"branchId": branchA, "customerId": cust2ID, "docDate": today,
			"lines": []map[string]any{
				{"itemId": itemRegID, "warehouseId": whA, "uomId": uomPCS, "qty": "10", "unitPrice": "150000.00"},
			},
		}, mgrA)
		soID := testField(t, so, "id")
		so = testPost(t, env, "/api/sales-orders/"+soID+"/post", map[string]any{"version": testInt(t, so, "version")}, mgrA)
		soLineID := testField(t, testList(t, so, "lines")[0].(map[string]any), "id")

		dn := testPostCreated(t, env, "/api/delivery-notes", map[string]any{
			"branchId": branchA, "customerId": cust2ID, "salesOrderId": soID,
			"docDate": today, "postingDate": today,
			"lines": []map[string]any{
				{"salesOrderLineId": soLineID, "itemId": itemRegID, "warehouseId": whA, "uomId": uomPCS, "qty": "6"},
			},
		}, gudangA)
		dnID := testField(t, dn, "id")
		_ = testPost(t, env, "/api/delivery-notes/"+dnID+"/post", map[string]any{"version": testInt(t, dn, "version")}, gudangA)

		soAfter := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/sales-orders/"+soID, nil, mgrA, nil), http.StatusOK)
		if testField(t, soAfter, "deliveryStatus") != "sebagian" {
			t.Fatalf("AC-07: expected deliveryStatus=sebagian, got %+v", soAfter["deliveryStatus"])
		}
		if !strings.HasPrefix(testField(t, soAfter, "reservedQty"), "4.000") {
			t.Fatalf("AC-07: expected reservedQty=4, got %+v", soAfter["reservedQty"])
		}
	})

	// --- Subtest 4: AC-08 Concurrent Delivery Notes ---
	t.Run("AC08_ConcurrentDelivery", func(t *testing.T) {
		dn1 := testPostCreated(t, env, "/api/delivery-notes", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "docDate": today, "postingDate": today,
			"lines": []map[string]any{
				{"itemId": itemConcID, "warehouseId": whA, "uomId": uomPCS, "qty": "1"},
			},
		}, gudangA)
		dn2 := testPostCreated(t, env, "/api/delivery-notes", map[string]any{
			"branchId": branchA, "customerId": cust2ID, "docDate": today, "postingDate": today,
			"lines": []map[string]any{
				{"itemId": itemConcID, "warehouseId": whA, "uomId": uomPCS, "qty": "1"},
			},
		}, gudangA)

		var wg sync.WaitGroup
		codes := make([]int, 2)
		wg.Add(2)
		for idx, d := range []map[string]any{dn1, dn2} {
			go func(i int, doc map[string]any) {
				defer wg.Done()
				rec := doCoreReq(t, env.router, http.MethodPost, "/api/delivery-notes/"+testField(t, doc, "id")+"/post", map[string]any{"version": testInt(t, doc, "version")}, gudangA, nil)
				codes[i] = rec.Code
			}(idx, d)
		}
		wg.Wait()
		okCount, conflictCount := 0, 0
		for _, c := range codes {
			if c == http.StatusOK {
				okCount++
			} else if c == http.StatusConflict {
				conflictCount++
			}
		}
		if okCount != 1 || conflictCount != 1 {
			t.Fatalf("AC-08: expected exactly 1 OK and 1 CONFLICT, got codes=%v", codes)
		}
	})

	// --- Subtest 5: AC-13 Credit Limit & Override ---
	t.Run("AC13_CreditLimit_Override", func(t *testing.T) {
		so1 := testPostCreated(t, env, "/api/sales-orders", map[string]any{
			"branchId": branchA, "customerId": custCreditID, "docDate": today,
			"lines": []map[string]any{
				{"itemId": itemRegID, "warehouseId": whA, "uomId": uomPCS, "qty": "8", "unitPrice": "1000000.00"},
			},
		}, mgrA)
		_ = testPost(t, env, "/api/sales-orders/"+testField(t, so1, "id")+"/post", map[string]any{"version": testInt(t, so1, "version")}, mgrA)

		so2 := testPostCreated(t, env, "/api/sales-orders", map[string]any{
			"branchId": branchA, "customerId": custCreditID, "docDate": today,
			"lines": []map[string]any{
				{"itemId": itemRegID, "warehouseId": whA, "uomId": uomPCS, "qty": "3", "unitPrice": "1000000.00"},
			},
		}, mgrA)
		so2ID := testField(t, so2, "id")
		// Without override -> 409 CONFLICT.
		testExpect(t, env, http.MethodPost, "/api/sales-orders/"+so2ID+"/post", map[string]any{"version": testInt(t, so2, "version")}, mgrA, http.StatusConflict)
		// With manager override reason -> 200 OK.
		_ = testPost(t, env, "/api/sales-orders/"+so2ID+"/post", map[string]any{
			"version": testInt(t, so2, "version"), "overrideCreditReason": "Persetujuan direktur untuk pelanggan VIP",
		}, mgrA)
	})

	// --- Subtest 6: AC-39 Opname Shortage Releases Reservation ---
	t.Run("AC39_OpnameShortage_ReleasesReservation", func(t *testing.T) {
		so := testPostCreated(t, env, "/api/sales-orders", map[string]any{
			"branchId": branchA, "customerId": cust2ID, "docDate": today,
			"lines": []map[string]any{
				{"itemId": itemCountID, "warehouseId": whA, "uomId": uomPCS, "qty": "8", "unitPrice": "30000.00"},
			},
		}, mgrA)
		soID := testField(t, so, "id")
		_ = testPost(t, env, "/api/sales-orders/"+soID+"/post", map[string]any{"version": testInt(t, so, "version")}, mgrA)

		sc := testPostCreated(t, env, "/api/stock-counts", map[string]any{
			"branchId": branchA, "warehouseId": whA, "docDate": today, "postingDate": today, "notes": "Opname berkala AC-39",
			"lines": []map[string]any{
				{"itemId": itemCountID, "uomId": uomPCS, "countedBaseQty": "5"},
			},
		}, gudangA)
		_ = testPost(t, env, "/api/stock-counts/"+testField(t, sc, "id")+"/post", map[string]any{"version": testInt(t, sc, "version")}, gudangA)

		soAfter := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/sales-orders/"+soID, nil, mgrA, nil), http.StatusOK)
		line := testList(t, soAfter, "lines")[0].(map[string]any)
		if !strings.HasPrefix(testField(t, line, "shortageQty"), "3.000") {
			t.Fatalf("AC-39: expected shortageQty=3, got %+v", line)
		}
	})

	// --- Subtest 7: AC-44 FEFO/Expired & AC-45 Recall Hold & INV-24 Trace ---
	t.Run("AC44_AC45_AC18_BatchFEFO_Recall_Trace", func(t *testing.T) {
		sugResp := doCoreReq(t, env.router, http.MethodGet, "/api/delivery-notes/suggest-batches?itemId="+itemBatchID+"&warehouseId="+whA+"&qty=5&postingDate="+today, nil, gudangA, nil)
		if sugResp.Code != http.StatusOK {
			t.Fatalf("suggest-batches: %d %s", sugResp.Code, sugResp.Body.String())
		}
		var sugWrap struct {
			Data []map[string]any `json:"data"`
		}
		_ = json.Unmarshal(sugResp.Body.Bytes(), &sugWrap)
		if len(sugWrap.Data) == 0 || testField(t, sugWrap.Data[0], "batchNo") != "LOT-SOON" {
			t.Fatalf("AC-44: expected FEFO first suggestion LOT-SOON, got %+v", sugWrap.Data)
		}
		lotSoonID := testField(t, sugWrap.Data[0], "batchId")

		// Trying to ship expired batch MUST fail.
		dnExp := testPostCreated(t, env, "/api/delivery-notes", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "docDate": today, "postingDate": today,
			"lines": []map[string]any{
				{
					"itemId": itemBatchID, "warehouseId": whA, "uomId": uomPCS, "qty": "2",
					"allocations": []map[string]any{{"batchNo": "LOT-EXP", "baseQty": "2"}},
				},
			},
		}, gudangA)
		testExpect(t, env, http.MethodPost, "/api/delivery-notes/"+testField(t, dnExp, "id")+"/post", map[string]any{"version": testInt(t, dnExp, "version")}, gudangA, http.StatusConflict)

		// Ship 2 units of LOT-SOON to cust1.
		dnOK := testPostCreated(t, env, "/api/delivery-notes", map[string]any{
			"branchId": branchA, "customerId": cust1ID, "docDate": today, "postingDate": today,
			"lines": []map[string]any{
				{
					"itemId": itemBatchID, "warehouseId": whA, "uomId": uomPCS, "qty": "2",
					"allocations": []map[string]any{{"batchId": lotSoonID, "baseQty": "2"}},
				},
			},
		}, gudangA)
		_ = testPost(t, env, "/api/delivery-notes/"+testField(t, dnOK, "id")+"/post", map[string]any{"version": testInt(t, dnOK, "version")}, gudangA)

		// Recall hold LOT-SOON (AC-45).
		hold := testPost(t, env, "/api/inventory/batches/"+lotSoonID+"/recall-hold", map[string]any{"reason": "Indikasi kerusakan kemasan"}, gudangA)
		if !strings.Contains(string(mustJSON(hold)), cust1ID) {
			t.Fatalf("AC-45: expected affectedCustomers to include %s, got %+v", cust1ID, hold)
		}

		// Trace batch (INV-24, AC-18).
		trace := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/inventory/trace/batch/"+lotSoonID, nil, owner, nil), http.StatusOK)
		if !strings.Contains(string(mustJSON(trace)), cust1ID) {
			t.Fatalf("INV-24: expected trace to contain customer %s", cust1ID)
		}
		// Shipping remaining LOT-SOON while held MUST fail.
		dnHeld := testPostCreated(t, env, "/api/delivery-notes", map[string]any{
			"branchId": branchA, "customerId": cust2ID, "docDate": today, "postingDate": today,
			"lines": []map[string]any{
				{
					"itemId": itemBatchID, "warehouseId": whA, "uomId": uomPCS, "qty": "1",
					"allocations": []map[string]any{{"batchId": lotSoonID, "baseQty": "1"}},
				},
			},
		}, gudangA)
		testExpect(t, env, http.MethodPost, "/api/delivery-notes/"+testField(t, dnHeld, "id")+"/post", map[string]any{"version": testInt(t, dnHeld, "version")}, gudangA, http.StatusConflict)
	})

	// --- Subtest 8: Branch isolation & Invariants (incl. INV-T17) ---
	t.Run("BranchIsolation_And_Invariants", func(t *testing.T) {
		testExpect(t, env, http.MethodGet, "/api/sales-orders?branchId="+branchB, nil, salesA, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/reports/ar-aging?asOf="+today+"&branchId="+branchB, nil, finA, http.StatusForbidden)
		_ = whB

		invResp := doCoreReq(t, env.router, http.MethodGet, "/api/system/invariants", nil, owner, nil)
		if invResp.Code != http.StatusOK {
			t.Fatalf("invariants HTTP %d: %s", invResp.Code, invResp.Body.String())
		}
		var report struct {
			OK     bool `json:"ok"`
			Checks []struct {
				ID     string `json:"id"`
				OK     bool   `json:"ok"`
				Detail string `json:"detail"`
			} `json:"checks"`
		}
		if err := json.Unmarshal(invResp.Body.Bytes(), &report); err != nil {
			t.Fatalf("decode invariants: %v", err)
		}
		foundT17 := false
		for _, chk := range report.Checks {
			if chk.ID == "INV-T17" {
				foundT17 = true
			}
			if !chk.OK {
				t.Fatalf("invariant %s failed: %s", chk.ID, chk.Detail)
			}
		}
		if !foundT17 {
			t.Fatalf("expected INV-T17 in invariants report")
		}
	})
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
