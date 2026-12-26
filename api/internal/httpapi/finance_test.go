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

func setupFinanceTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	projectRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	pgDataDir := filepath.Join(projectRoot, ".pgdata-f4-test")
	_ = os.RemoveAll(pgDataDir)
	t.Cleanup(func() { _ = os.RemoveAll(pgDataDir) })

	uploadDir := filepath.Join(projectRoot, ".uploads-f4-test")
	_ = os.RemoveAll(uploadDir)
	t.Cleanup(func() { _ = os.RemoveAll(uploadDir) })

	backupDir := filepath.Join(projectRoot, ".backups-f4-test")
	_ = os.RemoveAll(backupDir)
	t.Cleanup(func() { _ = os.RemoveAll(backupDir) })

	const (
		port       = uint32(54344)
		dbName     = "sirkula_f4_test"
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
	// Run SeedF4 twice to verify idempotency.
	if err := db.SeedFinance(ctx, migConn); err != nil {
		t.Fatalf("seed f4 first: %v", err)
	}
	if err := db.SeedFinance(ctx, migConn); err != nil {
		t.Fatalf("seed f4 second: %v", err)
	}

	appPool, err := db.OpenPool(ctx, appConn)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	t.Cleanup(appPool.Close)

	cfg := &config.Config{
		Env:                 "test",
		APIAddr:             "127.0.0.1:4604",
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

func extractID(t *testing.T, body []byte) string {
	t.Helper()
	var wrap struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil || wrap.Data.ID == "" {
		t.Fatalf("extract data.id failed from %s: %v", string(body), err)
	}
	return wrap.Data.ID
}

func TestFinanceAndTaxOperations(t *testing.T) {
	env := setupFinanceTestEnv(t)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	ctx := context.Background()
	appPool, err := db.OpenPool(ctx, env.appConn)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer appPool.Close()

	var branchJKT string
	if err := appPool.QueryRow(ctx, `SELECT id FROM branch WHERE code = 'JKT' LIMIT 1`).Scan(&branchJKT); err != nil {
		t.Fatalf("find branch JKT: %v", err)
	}

	// Find or create essential accounts for F4 tests.
	findOrCreateAcc := func(code, name, rootType, accType, cfCat string) string {
		var id string
		if err := appPool.QueryRow(ctx, `SELECT id FROM account WHERE code = $1 LIMIT 1`, code).Scan(&id); err == nil {
			return id
		}
		w := doCoreReq(t, env.router, http.MethodPost, "/api/accounts", map[string]any{
			"code":             code,
			"name":             name,
			"rootType":         rootType,
			"accountType":      accType,
			"isGroup":          false,
			"currency":         "IDR",
			"cashFlowCategory": cfCat,
		}, admin, nil)
		if w.Code != http.StatusCreated {
			t.Fatalf("create account %s failed: %d %s", code, w.Code, w.Body.String())
		}
		return extractID(t, w.Body.Bytes())
	}

	accCash := findOrCreateAcc("1110-F4", "Kas Bank F4", "asset", "bank", "")
	accPetty := findOrCreateAcc("1111-F4", "Kas Kecil F4", "asset", "cash", "")
	accEquity := findOrCreateAcc("3200-F4", "Laba Ditahan F4", "equity", "retained_earnings", "financing")
	accRevenue := findOrCreateAcc("4100-F4", "Penjualan F4", "income", "revenue", "operating")
	accExpense := findOrCreateAcc("6100-F4", "Beban Operasional F4", "expense", "expense", "operating")

	// Upsert retained_earnings mapping for closing test.
	w := doCoreReq(t, env.router, http.MethodPut, "/api/account-mappings", map[string]any{
		"scopeType":  "transaction",
		"scopeKey":   "closing",
		"mappingKey": "retained_earnings",
		"accountId":  accEquity,
		"reason":     "Test F4 closing",
	}, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("upsert retained_earnings mapping: %d %s", w.Code, w.Body.String())
	}

	// Ensure FY2026 & period 2026-12 exist.
	w = doCoreReq(t, env.router, http.MethodPost, "/api/fiscal-years", map[string]any{
		"code":      "FY2026",
		"name":      "Tahun Buku 2026",
		"startDate": "2026-01-01",
		"endDate":   "2026-12-31",
	}, admin, nil)
	if w.Code != http.StatusCreated && w.Code != http.StatusConflict {
		t.Fatalf("create FY2026: %d %s", w.Code, w.Body.String())
	}
	var fyID string
	if err := appPool.QueryRow(ctx, `SELECT id FROM fiscal_year WHERE code = 'FY2026' LIMIT 1`).Scan(&fyID); err != nil {
		t.Fatalf("lookup FY2026: %v", err)
	}
	w = doCoreReq(t, env.router, http.MethodPost, "/api/periods", map[string]any{
		"code":      "2026-12",
		"name":      "Desember 2026",
		"startDate": "2026-12-01",
		"endDate":   "2026-12-31",
	}, admin, nil)
	if w.Code != http.StatusCreated && w.Code != http.StatusConflict {
		t.Fatalf("create period 2026-12: %d %s", w.Code, w.Body.String())
	}
	var periodID string
	if err := appPool.QueryRow(ctx, `SELECT id FROM accounting_period WHERE code = '2026-12' LIMIT 1`).Scan(&periodID); err != nil {
		t.Fatalf("lookup period 2026-12: %v", err)
	}

	// Create bank accounts.
	w = doCoreReq(t, env.router, http.MethodPost, "/api/bank-accounts", map[string]any{
		"code":          "BCA-F4",
		"name":          "Bank BCA Operasional",
		"branchId":      branchJKT,
		"accountId":     accCash,
		"bankName":      "BCA",
		"accountNumber": "1234567890",
		"active":        true,
	}, admin, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create bank account: %d %s", w.Code, w.Body.String())
	}
	bankID := extractID(t, w.Body.Bytes())

	w = doCoreReq(t, env.router, http.MethodPost, "/api/bank-accounts", map[string]any{
		"code":      "PETTY-F4",
		"name":      "Kas Kecil Cabang JKT",
		"branchId":  branchJKT,
		"accountId": accPetty,
		"bankName":  "Kas Kecil",
		"active":    true,
	}, admin, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create petty cash bank account: %d %s", w.Code, w.Body.String())
	}
	pettyBankID := extractID(t, w.Body.Bytes())

	// --- 1. Post revenue journal (profit = 1,000,000.00) so Financial Reports & Closing work ---
	w = doCoreReq(t, env.router, http.MethodPost, "/api/journals", map[string]any{
		"branchId":    branchJKT,
		"docDate":     "2026-12-10",
		"postingDate": "2026-12-10",
		"memo":        "Penjualan tunai F4",
		"lines": []map[string]any{
			{"accountId": accCash, "branchId": branchJKT, "debit": "1000000.00", "credit": "0.00", "memo": "Kas masuk"},
			{"accountId": accRevenue, "branchId": branchJKT, "debit": "0.00", "credit": "1000000.00", "memo": "Pendapatan"},
		},
	}, admin, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create revenue journal: %d %s", w.Code, w.Body.String())
	}
	jvID := extractID(t, w.Body.Bytes())
	w = doCoreReq(t, env.router, http.MethodPost, "/api/journals/"+jvID+"/post", map[string]any{"version": 1}, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("post revenue journal: %d %s", w.Code, w.Body.String())
	}

	// --- 2. FIN-09: Petty Cash Fund & Expense Claim ---
	t.Run("FIN09_PettyCashAndExpense", func(t *testing.T) {
		w := doCoreReq(t, env.router, http.MethodPost, "/api/petty-cash-funds", map[string]any{
			"code":          "PC-JKT-01",
			"name":          "Kas Kecil Jakarta",
			"branchId":      branchJKT,
			"bankAccountId": pettyBankID,
			"imprestAmount": "2000000.00",
			"active":        true,
		}, admin, nil)
		if w.Code != http.StatusCreated {
			t.Fatalf("create petty cash fund: %d %s", w.Code, w.Body.String())
		}
		fundID := extractID(t, w.Body.Bytes())

		w = doCoreReq(t, env.router, http.MethodPost, "/api/expense-claims", map[string]any{
			"kind":          "expense",
			"branchId":      branchJKT,
			"fundId":        fundID,
			"bankAccountId": bankID,
			"docDate":       "2026-12-12",
			"postingDate":   "2026-12-12",
			"notes":         "ATK kantor",
			"lines": []map[string]any{
				{"expenseAccountId": accExpense, "description": "Kertas A4", "amount": "250000.00"},
			},
		}, admin, nil)
		if w.Code != http.StatusCreated {
			t.Fatalf("create expense claim: %d %s", w.Code, w.Body.String())
		}
		claimID := extractID(t, w.Body.Bytes())

		// D-12: direct post from draft must be rejected (409).
		w = doCoreReq(t, env.router, http.MethodPost, "/api/expense-claims/"+claimID+"/post", map[string]any{"version": 1}, admin, nil)
		if w.Code != http.StatusConflict {
			t.Fatalf("expected 409 posting draft expense claim (D-12), got %d: %s", w.Code, w.Body.String())
		}
		// Submit -> pending_approval.
		w = doCoreReq(t, env.router, http.MethodPost, "/api/expense-claims/"+claimID+"/submit", map[string]any{"version": 1}, admin, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("submit expense claim: %d %s", w.Code, w.Body.String())
		}
		// Self-approve must be rejected (403).
		w = doCoreReq(t, env.router, http.MethodPost, "/api/expense-claims/"+claimID+"/approve", map[string]any{"version": 2}, admin, nil)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 self-approve expense claim (D-12), got %d: %s", w.Code, w.Body.String())
		}
		// Second user approves and posts.
		w = doCoreReq(t, env.router, http.MethodPost, "/api/users", map[string]any{
			"name": "Approver F4", "email": "approver.f4@sirkula.local", "password": "TestPass123!",
			"roleIds": []string{"role-finance", "role-pemilik"}, "branchIds": []string{branchJKT},
		}, admin, nil)
		if w.Code != http.StatusCreated {
			t.Fatalf("create approver: %d %s", w.Code, w.Body.String())
		}
		approver := loginCookie(t, env.router, "approver.f4@sirkula.local", "TestPass123!")
		w = doCoreReq(t, env.router, http.MethodPost, "/api/expense-claims/"+claimID+"/approve", map[string]any{"version": 2}, approver, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("approve expense claim: %d %s", w.Code, w.Body.String())
		}
		w = doCoreReq(t, env.router, http.MethodPost, "/api/expense-claims/"+claimID+"/post", map[string]any{"version": 3}, approver, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("post expense claim: %d %s", w.Code, w.Body.String())
		}
	})

	// --- 3. FIN-10: Bank Reconciliation (anti-duplicate hash, match, report, HTML print) ---
	t.Run("FIN10_BankReconciliation", func(t *testing.T) {
		payload := map[string]any{
			"bankAccountId":  bankID,
			"branchId":       branchJKT,
			"periodStart":    "2026-12-01",
			"periodEnd":      "2026-12-31",
			"openingBalance": "0.00",
			"closingBalance": "1000000.00",
			"fileName":       "bca-2026-12.csv",
			"contentHash":    "sha256-test-f4-bca-202612",
			"lines": []map[string]any{
				{"txDate": "2026-12-10", "description": "Setoran tunai F4", "reference": "REF-01", "debit": "0.00", "credit": "1000000.00"},
			},
		}
		w := doCoreReq(t, env.router, http.MethodPost, "/api/bank-statements/import", payload, admin, nil)
		if w.Code != http.StatusCreated {
			t.Fatalf("import bank statement: %d %s", w.Code, w.Body.String())
		}
		stmtID := extractID(t, w.Body.Bytes())

		// Duplicate hash must be rejected 409.
		wDup := doCoreReq(t, env.router, http.MethodPost, "/api/bank-statements/import", payload, admin, nil)
		if wDup.Code != http.StatusConflict {
			t.Fatalf("expected 409 for duplicate bank statement hash, got %d %s", wDup.Code, wDup.Body.String())
		}

		// Get statement line ID.
		var stmtResp struct {
			Data struct {
				Lines []struct {
					ID string `json:"id"`
				} `json:"lines"`
			} `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &stmtResp)
		if len(stmtResp.Data.Lines) == 0 {
			t.Fatalf("expected statement lines in response")
		}
		lineID := stmtResp.Data.Lines[0].ID

		wCand := doCoreReq(t, env.router, http.MethodGet, "/api/bank-statements/"+stmtID+"/candidates?lineId="+lineID, nil, admin, nil)
		if wCand.Code != http.StatusOK {
			t.Fatalf("list candidates: %d %s", wCand.Code, wCand.Body.String())
		}
		wPrint := doCoreReq(t, env.router, http.MethodGet, "/api/bank-statements/"+stmtID+"/print", nil, admin, nil)
		if wPrint.Code != http.StatusOK || !strings.Contains(wPrint.Body.String(), "<html") {
			t.Fatalf("print reconciliation html: %d %s", wPrint.Code, wPrint.Body.String())
		}
	})

	// --- 4. FIN-11 & FIN-12: Financial Reports ---
	t.Run("FIN11_FIN12_FinancialReports", func(t *testing.T) {
		wBS := doCoreReq(t, env.router, http.MethodGet, "/api/reports/balance-sheet?asOf=2026-12-31&branchId="+branchJKT, nil, admin, nil)
		if wBS.Code != http.StatusOK {
			t.Fatalf("balance sheet: %d %s", wBS.Code, wBS.Body.String())
		}
		var bsResp struct {
			Data struct {
				Balanced bool `json:"balanced"`
			} `json:"data"`
		}
		_ = json.Unmarshal(wBS.Body.Bytes(), &bsResp)
		if !bsResp.Data.Balanced {
			t.Fatalf("expected balanced balance sheet, got %s", wBS.Body.String())
		}

		wIS := doCoreReq(t, env.router, http.MethodGet, "/api/reports/income-statement?from=2026-12-01&to=2026-12-31&branchId="+branchJKT, nil, admin, nil)
		if wIS.Code != http.StatusOK {
			t.Fatalf("income statement: %d %s", wIS.Code, wIS.Body.String())
		}

		wCF := doCoreReq(t, env.router, http.MethodGet, "/api/reports/cash-flow?from=2026-12-01&to=2026-12-31&branchId="+branchJKT, nil, admin, nil)
		if wCF.Code != http.StatusOK {
			t.Fatalf("cash flow: %d %s", wCF.Code, wCF.Body.String())
		}
		var cfResp struct {
			Data struct {
				Verified bool `json:"verified"`
			} `json:"data"`
		}
		_ = json.Unmarshal(wCF.Body.Bytes(), &cfResp)
		if cfResp.Data.Verified {
			t.Fatalf("expected cash flow verified=false (Lampiran A V-02)")
		}
	})

	// --- 5. TAX-07, TAX-09, TAX-10, TAX-13, TAX-05 ---
	t.Run("TAX_Coretax_PPN_Calendar_StampDuty", func(t *testing.T) {
		wStamp := doCoreReq(t, env.router, http.MethodGet, "/api/tax/stamp-duty/check?amount=6000000.00&docType=sales_invoice&referenceDate=2026-12-15", nil, admin, nil)
		if wStamp.Code != http.StatusOK {
			t.Fatalf("stamp duty check: %d %s", wStamp.Code, wStamp.Body.String())
		}
		if !strings.Contains(wStamp.Body.String(), `"required":true`) || !strings.Contains(wStamp.Body.String(), `"verified":false`) {
			t.Fatalf("unexpected stamp duty response: %s", wStamp.Body.String())
		}

		wCal := doCoreReq(t, env.router, http.MethodGet, "/api/tax/calendar?year=2026&month=12", nil, admin, nil)
		if wCal.Code != http.StatusOK || !strings.Contains(wCal.Body.String(), `"verified":false`) {
			t.Fatalf("tax calendar: %d %s", wCal.Code, wCal.Body.String())
		}

		wHol := doCoreReq(t, env.router, http.MethodPost, "/api/tax/holidays", map[string]any{
			"date": "2026-12-25",
			"name": "Hari Raya Natal",
		}, admin, nil)
		if wHol.Code != http.StatusCreated {
			t.Fatalf("create tax holiday: %d %s", wHol.Code, wHol.Body.String())
		}

		wLock := doCoreReq(t, env.router, http.MethodPost, "/api/tax/ppn-periods/2026-12/lock", map[string]any{
			"reason": "SPT Masa PPN Desember sudah lapor",
		}, admin, nil)
		if wLock.Code != http.StatusOK {
			t.Fatalf("lock PPN period: %d %s", wLock.Code, wLock.Body.String())
		}

		wSum := doCoreReq(t, env.router, http.MethodGet, "/api/tax/ppn-summary?period=2026-12&branchId="+branchJKT, nil, admin, nil)
		if wSum.Code != http.StatusOK || !strings.Contains(wSum.Body.String(), `"locked"`) {
			t.Fatalf("ppn summary: %d %s", wSum.Code, wSum.Body.String())
		}

		wUni := doCoreReq(t, env.router, http.MethodGet, "/api/tax/unification/export?period=2026-12&branchId="+branchJKT, nil, admin, nil)
		if wUni.Code != http.StatusOK {
			t.Fatalf("unification export: %d %s", wUni.Code, wUni.Body.String())
		}

		wReopen := doCoreReq(t, env.router, http.MethodPost, "/api/tax/ppn-periods/2026-12/reopen", map[string]any{
			"reason": "Pembetulan masa pajak",
		}, admin, nil)
		if wReopen.Code != http.StatusOK {
			t.Fatalf("reopen PPN period: %d %s", wReopen.Code, wReopen.Body.String())
		}

		wXML := doCoreReq(t, env.router, http.MethodPost, "/api/tax/coretax/export", map[string]any{
			"period":   "2026-12",
			"branchId": branchJKT,
		}, admin, nil)
		if wXML.Code != http.StatusOK || !strings.Contains(wXML.Body.String(), "VERIFIED=false") {
			t.Fatalf("coretax xml export: %d %s", wXML.Code, wXML.Body.String())
		}
	})

	// --- 6. Collab: Notifications, Comments, Search, Saved Views, Staging Status ---
	t.Run("Collab_Notifications_Comments_Search_Views_Staging", func(t *testing.T) {
		wGen := doCoreReq(t, env.router, http.MethodPost, "/api/notifications/generate", map[string]any{}, admin, nil)
		if wGen.Code != http.StatusOK {
			t.Fatalf("generate notifications: %d %s", wGen.Code, wGen.Body.String())
		}
		wNotif := doCoreReq(t, env.router, http.MethodGet, "/api/notifications", nil, admin, nil)
		if wNotif.Code != http.StatusOK {
			t.Fatalf("list notifications: %d %s", wNotif.Code, wNotif.Body.String())
		}
		wReadAll := doCoreReq(t, env.router, http.MethodPost, "/api/notifications/read-all", map[string]any{}, admin, nil)
		if wReadAll.Code != http.StatusOK {
			t.Fatalf("read all notifications: %d %s", wReadAll.Code, wReadAll.Body.String())
		}

		wCom := doCoreReq(t, env.router, http.MethodPost, "/api/comments", map[string]any{
			"entity":   "journal_entry",
			"entityId": jvID,
			"branchId": branchJKT,
			"body":     "Catatan pemeriksaan internal",
		}, admin, nil)
		if wCom.Code != http.StatusCreated {
			t.Fatalf("create comment: %d %s", wCom.Code, wCom.Body.String())
		}
		wTL := doCoreReq(t, env.router, http.MethodGet, "/api/comments?entity=journal_entry&entityId="+jvID, nil, admin, nil)
		if wTL.Code != http.StatusOK || !strings.Contains(wTL.Body.String(), "Catatan pemeriksaan internal") {
			t.Fatalf("list comments timeline: %d %s", wTL.Code, wTL.Body.String())
		}

		wSearch := doCoreReq(t, env.router, http.MethodGet, "/api/search/related-entries?q=JV-", nil, admin, nil)
		if wSearch.Code != http.StatusOK {
			t.Fatalf("search related entries: %d %s", wSearch.Code, wSearch.Body.String())
		}

		wSV := doCoreReq(t, env.router, http.MethodPost, "/api/saved-views", map[string]any{
			"entity":   "sales_orders",
			"name":     "Pesanan Aktif",
			"filters":  map[string]any{"status": "posted"},
			"columns":  []string{"number", "docDate"},
			"sortBy":   "docDate",
			"sortDir":  "desc",
			"isShared": false,
		}, admin, nil)
		if wSV.Code != http.StatusCreated {
			t.Fatalf("create saved view: %d %s", wSV.Code, wSV.Body.String())
		}
		svID := extractID(t, wSV.Body.Bytes())
		wDel := doCoreReq(t, env.router, http.MethodDelete, "/api/saved-views/"+svID, nil, admin, nil)
		if wDel.Code != http.StatusOK {
			t.Fatalf("delete saved view: %d %s", wDel.Code, wDel.Body.String())
		}

		wStg := doCoreReq(t, env.router, http.MethodGet, "/api/system/staging-status", nil, admin, nil)
		if wStg.Code != http.StatusOK || !strings.Contains(wStg.Body.String(), `"allowDirectWipe":false`) {
			t.Fatalf("staging status: %d %s", wStg.Code, wStg.Body.String())
		}
	})

	// --- 7. FIN-13 & AC-46: Close Period, Close Fiscal Year, Reopen Fiscal Year ---
	t.Run("FIN13_AC46_PeriodAndYearClosing", func(t *testing.T) {
		wChk := doCoreReq(t, env.router, http.MethodGet, "/api/closing/period-checklist?periodId="+periodID+"&branchId="+branchJKT, nil, admin, nil)
		if wChk.Code != http.StatusOK {
			t.Fatalf("period checklist: %d %s", wChk.Code, wChk.Body.String())
		}

		wCloseP := doCoreReq(t, env.router, http.MethodPost, "/api/closing/periods/"+periodID+"/close", map[string]any{
			"force":  true,
			"reason": "Tutup buku Desember 2026",
		}, admin, nil)
		if wCloseP.Code != http.StatusOK {
			t.Fatalf("close period: %d %s", wCloseP.Code, wCloseP.Body.String())
		}

		wCloseY := doCoreReq(t, env.router, http.MethodPost, "/api/closing/years/"+fyID+"/close", map[string]any{
			"branchId": branchJKT,
			"reason":   "Tutup tahun buku 2026",
		}, admin, nil)
		if wCloseY.Code != http.StatusOK {
			t.Fatalf("close fiscal year: %d %s", wCloseY.Code, wCloseY.Body.String())
		}

		wBS := doCoreReq(t, env.router, http.MethodGet, "/api/reports/balance-sheet?asOf=2026-12-31&branchId="+branchJKT, nil, admin, nil)
		if wBS.Code != http.StatusOK || !strings.Contains(wBS.Body.String(), `"balanced":true`) {
			t.Fatalf("balance sheet after year close: %d %s", wBS.Code, wBS.Body.String())
		}

		wReopenBad := doCoreReq(t, env.router, http.MethodPost, "/api/closing/years/"+fyID+"/reopen", map[string]any{"reason": ""}, admin, nil)
		if wReopenBad.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when reopening FY without reason, got %d", wReopenBad.Code)
		}
		wReopenOK := doCoreReq(t, env.router, http.MethodPost, "/api/closing/years/"+fyID+"/reopen", map[string]any{"reason": "Penyesuaian audit akhir tahun"}, admin, nil)
		if wReopenOK.Code != http.StatusOK {
			t.Fatalf("reopen fiscal year: %d %s", wReopenOK.Code, wReopenOK.Body.String())
		}
	})

	// --- 8. Final Invariant Check ---
	t.Run("Invariants_AllGreen", func(t *testing.T) {
		wInv := doCoreReq(t, env.router, http.MethodGet, "/api/system/invariants", nil, admin, nil)
		if wInv.Code != http.StatusOK {
			t.Fatalf("invariants check: %d %s", wInv.Code, wInv.Body.String())
		}
		var rep struct {
			OK bool `json:"ok"`
		}
		_ = json.Unmarshal(wInv.Body.Bytes(), &rep)
		if !rep.OK {
			t.Fatalf("expected all invariants OK, got: %s", wInv.Body.String())
		}
	})
}
