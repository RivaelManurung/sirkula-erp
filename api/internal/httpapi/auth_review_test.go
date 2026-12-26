package httpapi_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
	"sirkula/api/internal/httpapi"
	"sirkula/api/internal/jobs"
	"sirkula/api/internal/system"
)

func setupReviewTestEnv(t *testing.T) (*testEnv, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	projectRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	pgDataDir := filepath.Join(projectRoot, ".pgdata-rev-test")
	_ = os.RemoveAll(pgDataDir)
	t.Cleanup(func() { _ = os.RemoveAll(pgDataDir) })

	backupDir := filepath.Join(projectRoot, ".backups-rev-test")
	_ = os.RemoveAll(backupDir)
	t.Cleanup(func() { _ = os.RemoveAll(backupDir) })

	offsiteDir := filepath.Join(projectRoot, ".backups-offsite-rev-test")
	_ = os.RemoveAll(offsiteDir)
	t.Cleanup(func() { _ = os.RemoveAll(offsiteDir) })

	const (
		port       = uint32(54341)
		dbName     = "sirkula_rev_test"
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
		BackupOffsiteDir:    offsiteDir,
		BackupPassphrase:    bkpPass,
	}

	// REV-A1: server startup uses insert-only River client (workers == nil).
	jobSvc, err := jobs.NewService(appPool, nil)
	if err != nil {
		t.Fatalf("REV-A1 failed: jobs.NewService(pool, nil) returned error: %v", err)
	}

	authSvc := auth.NewService(appPool, cfg.SessionTTL)
	sysSvc := system.NewService(appPool, authSvc, backupDir, bkpPass)
	sysSvc.SetBackupOffsiteDir(offsiteDir)

	router := httpapi.NewRouter(cfg, appPool, authSvc, sysSvc, jobSvc)
	return &testEnv{
		pg:         pg,
		router:     router,
		adminEmail: adminEmail,
		adminPass:  adminPass,
		appConn:    appConn,
		migConn:    migConn,
		backupDir:  backupDir,
	}, offsiteDir
}

func TestAuthReviewFixes(t *testing.T) {
	env, offsiteDir := setupReviewTestEnv(t)
	ctx := context.Background()

	appPool, err := db.OpenPool(ctx, env.appConn)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	defer appPool.Close()

	migPool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer migPool.Close()

	_, adminCookie := login(t, env.router, env.adminEmail, env.adminPass)
	if adminCookie == nil {
		t.Fatal("admin login failed")
	}

	// Helper: create users
	createUser := func(name, email, pass string, roleIDs, branchIDs []string) string {
		rec := doJSON(t, env.router, "POST", "/api/users", map[string]any{
			"name":      name,
			"email":     email,
			"password":  pass,
			"roleIds":   roleIDs,
			"branchIds": branchIDs,
			"reason":    "Setup test",
		}, adminCookie, nil)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create user %s failed: %d %s", email, rec.Code, rec.Body.String())
		}
		var resp struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return resp.Data.ID
	}

	hrID := createUser("HR JKT", "hr-jkt@sirkula.local", "HrPass123!", []string{"role-hr"}, []string{"branch-jkt"})
	_, hrCookie := login(t, env.router, "hr-jkt@sirkula.local", "HrPass123!")
	_ = createUser("Admin JKT", "adm-jkt@sirkula.local", "AdmJkt123!", []string{"role-admin_sistem"}, []string{"branch-jkt"})
	_, admJktCookie := login(t, env.router, "adm-jkt@sirkula.local", "AdmJkt123!")
	_ = createUser("Akuntan JKT", "akt-jkt@sirkula.local", "AktJkt123!", []string{"role-akuntan"}, []string{"branch-jkt"})
	_, aktJktCookie := login(t, env.router, "akt-jkt@sirkula.local", "AktJkt123!")

	// REV-A12: HR gets basic company profile without NPWP/taxRegime/address/phone/email.
	t.Run("REV-A12_CompanyBasicForNonAdmin", func(t *testing.T) {
		hrRec := doJSON(t, env.router, "GET", "/api/company", nil, hrCookie, nil)
		if hrRec.Code != http.StatusOK {
			t.Fatalf("HR GET /api/company failed: %d %s", hrRec.Code, hrRec.Body.String())
		}
		for _, forbidden := range []string{`"npwp"`, `"taxRegime"`, `"address"`, `"phone"`, `"email"`} {
			if strings.Contains(hrRec.Body.String(), forbidden) {
				t.Fatalf("non-admin leaked %s: %s", forbidden, hrRec.Body.String())
			}
		}
		admRec := doJSON(t, env.router, "GET", "/api/company", nil, adminCookie, nil)
		if admRec.Code != http.StatusOK || !strings.Contains(admRec.Body.String(), `"npwp"`) {
			t.Fatalf("admin should receive full company profile, got %d %s", admRec.Code, admRec.Body.String())
		}
	})

	// REV-A13: UpdateBranch preserves omitted optional fields.
	t.Run("REV-A13_UpdateBranchPreservesOmitted", func(t *testing.T) {
		if _, err := migPool.Exec(ctx, `UPDATE branch SET default_warehouse_id = 'wh-jkt-main', nitku = '0123456789012345678901' WHERE id = 'branch-jkt'`); err != nil {
			t.Fatalf("set default warehouse: %v", err)
		}
		rec := doJSON(t, env.router, "PUT", "/api/branches/branch-jkt", map[string]any{
			"name": "Cabang Jakarta Pusat",
		}, adminCookie, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("update branch failed: %d %s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Data system.Branch `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		if resp.Data.DefaultWarehouseID == nil || *resp.Data.DefaultWarehouseID != "wh-jkt-main" {
			t.Fatalf("expected defaultWarehouseId preserved, got %v", resp.Data.DefaultWarehouseID)
		}
		if resp.Data.NITKU == nil || *resp.Data.NITKU != "0123456789012345678901" {
			t.Fatalf("expected nitku preserved, got %v", resp.Data.NITKU)
		}
	})

	// REV-A2: Overlapping period rejected (HTTP 409 and DB exclusion constraint 23P01); posting in locked period rejected (422).
	t.Run("REV-A2_NoOverlappingPeriodsAndPostLocked", func(t *testing.T) {
		rec := doJSON(t, env.router, "POST", "/api/periods", map[string]any{
			"code":      "2026-12-overlap",
			"name":      "Des Overlap",
			"startDate": "2026-12-15",
			"endDate":   "2026-12-25",
		}, adminCookie, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("overlapping period expected 409, got %d: %s", rec.Code, rec.Body.String())
		}
		// Direct DB insert must also fail due to exclusion constraint.
		if _, err := migPool.Exec(ctx, `INSERT INTO accounting_period (id, code, name, start_date, end_date, status) VALUES ('p-ov', '2026-12-ov', 'OV', '2026-12-10', '2026-12-20', 'open')`); err == nil {
			t.Fatal("DB exclusion constraint failed to block overlapping period")
		}
		// Create draft in 2026-12, lock 2026-12, then POST must fail 422.
		dRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
			"docType": "DOC_TEST", "branchId": "branch-jkt", "docDate": "2026-12-20", "postingDate": "2026-12-20", "totalAmount": "100000.00",
		}, aktJktCookie, nil)
		if dRec.Code != http.StatusCreated {
			t.Fatalf("create draft failed: %d %s", dRec.Code, dRec.Body.String())
		}
		var docResp struct {
			Data system.DocRecord `json:"data"`
		}
		_ = json.Unmarshal(dRec.Body.Bytes(), &docResp)

		if r := doJSON(t, env.router, "POST", "/api/periods/period-2026-12/lock", map[string]string{"reason": "Lock test"}, aktJktCookie, nil); r.Code != http.StatusOK {
			t.Fatalf("lock failed: %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, env.router, "POST", "/api/documents/"+docResp.Data.ID+"/post", map[string]any{"version": docResp.Data.Version}, aktJktCookie, nil); r.Code != http.StatusUnprocessableEntity {
			t.Fatalf("post in locked period expected 422, got %d: %s", r.Code, r.Body.String())
		}
		// Reopen for remaining tests.
		if r := doJSON(t, env.router, "POST", "/api/periods/period-2026-12/reopen", map[string]string{"reason": "Open again"}, aktJktCookie, nil); r.Code != http.StatusOK {
			t.Fatalf("reopen failed: %d %s", r.Code, r.Body.String())
		}
	})

	// REV-A3 & REV-A4: Idempotency auth check before replay + concurrent identical post.
	t.Run("REV-A3_A4_IdempotencyAuthAndConcurrency", func(t *testing.T) {
		sbyRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
			"docType": "DOC_TEST", "branchId": "branch-sby", "docDate": "2026-12-20", "postingDate": "2026-12-20", "totalAmount": "750000.00", "notes": "Rahasia SBY",
		}, adminCookie, nil)
		if sbyRec.Code != http.StatusCreated {
			t.Fatalf("create sby doc failed: %d %s", sbyRec.Code, sbyRec.Body.String())
		}
		var sbyDoc struct {
			Data system.DocRecord `json:"data"`
		}
		_ = json.Unmarshal(sbyRec.Body.Bytes(), &sbyDoc)

		idemKey := "idem-shared-sby-key"
		// Concurrent post by admin with identical key -> all 200 and same number.
		var wg sync.WaitGroup
		codes := make([]int, 5)
		nums := make([]string, 5)
		for i := 0; i < 5; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				r := doJSON(t, env.router, "POST", "/api/documents/"+sbyDoc.Data.ID+"/post", map[string]any{"version": sbyDoc.Data.Version}, adminCookie, map[string]string{"Idempotency-Key": idemKey})
				codes[idx] = r.Code
				var pr struct {
					Data system.DocRecord `json:"data"`
				}
				_ = json.Unmarshal(r.Body.Bytes(), &pr)
				if pr.Data.Number != nil {
					nums[idx] = *pr.Data.Number
				}
			}(i)
		}
		wg.Wait()
		for i, c := range codes {
			if c != http.StatusOK {
				t.Fatalf("concurrent post %d expected 200, got %d", i, c)
			}
			if nums[i] == "" || nums[i] != nums[0] {
				t.Fatalf("concurrent post %d number mismatch: %q vs %q", i, nums[i], nums[0])
			}
		}

		// HR JKT replaying admin's key MUST get 403.
		if r := doJSON(t, env.router, "POST", "/api/documents/"+sbyDoc.Data.ID+"/post", map[string]any{"version": sbyDoc.Data.Version}, hrCookie, map[string]string{"Idempotency-Key": idemKey}); r.Code != http.StatusForbidden {
			t.Fatalf("REV-A3 failed: HR got %d replaying SBY idempotency key", r.Code)
		}
		// Akuntan JKT (has documents:post, wrong branch) replaying admin's key MUST get 403.
		if r := doJSON(t, env.router, "POST", "/api/documents/"+sbyDoc.Data.ID+"/post", map[string]any{"version": sbyDoc.Data.Version}, aktJktCookie, map[string]string{"Idempotency-Key": idemKey}); r.Code != http.StatusForbidden {
			t.Fatalf("REV-A3 failed: JKT akuntan got %d replaying SBY idempotency key", r.Code)
		}
		// Cross-branch checks on other document actions.
		if r := doJSON(t, env.router, "POST", "/api/documents/"+sbyDoc.Data.ID+"/cancel", map[string]any{"version": 2, "reason": "x"}, aktJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("cross-branch cancel expected 403, got %d", r.Code)
		}
		if r := doJSON(t, env.router, "POST", "/api/documents/"+sbyDoc.Data.ID+"/amend", nil, aktJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("cross-branch amend expected 403, got %d", r.Code)
		}
	})

	// REV-A5 & REV-A6: Concurrent wrong passwords lock account cleanly; wrong password always returns 401.
	t.Run("REV-A5_A6_ConcurrentLockoutAndNoEnum", func(t *testing.T) {
		email := "conc-lock@sirkula.local"
		pass := "BenarBanget123!"
		_ = createUser("Conc Lock", email, pass, []string{"role-sales"}, []string{"branch-jkt"})

		var wg sync.WaitGroup
		unauthCount := make(chan int, 12)
		for i := 0; i < 12; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": email, "password": "Salah!"}, nil, nil)
				if r.Code != http.StatusUnauthorized && r.Code != http.StatusTooManyRequests {
					t.Errorf("wrong password expected 401 or 429 (once locked), got %d", r.Code)
				}
				if r.Code == http.StatusUnauthorized {
					unauthCount <- 1
				}
			}()
		}
		wg.Wait()
		close(unauthCount)
		if len(unauthCount) > auth.MaxFailedLoginAttempts {
			t.Errorf("expected at most %d unauthorized responses before lock, got %d", auth.MaxFailedLoginAttempts, len(unauthCount))
		}

		// Now correct password MUST return 429.
		r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": email, "password": pass}, nil, nil)
		if r.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429 after concurrent wrong passwords, got %d: %s", r.Code, r.Body.String())
		}
		// Unknown email returns 401.
		if r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": "nope@sirkula.local", "password": "x"}, nil, nil); r.Code != http.StatusUnauthorized {
			t.Fatalf("unknown email expected 401, got %d", r.Code)
		}
	})

	// REV-A7 & REV-A8: Numbering branch filter, format validation, prefix inheritance, no 4-char collision.
	t.Run("REV-A7_A8_NumberingFixes", func(t *testing.T) {
		// Branch filter for JKT admin
		rec := doJSON(t, env.router, "GET", "/api/numbering", nil, admJktCookie, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list numbering failed: %d %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "branch-sby") {
			t.Fatalf("REV-A7 failed: JKT admin saw SBY numbering: %s", rec.Body.String())
		}
		if r := doJSON(t, env.router, "GET", "/api/numbering?branchId=branch-sby", nil, admJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("REV-A7 failed: expected 403 on SBY filter, got %d", r.Code)
		}
		// Invalid format rejected
		if r := doJSON(t, env.router, "PUT", "/api/numbering", map[string]any{
			"docType": "DOC_TEST", "branchId": "branch-jkt", "period": "2703", "prefix": "DOC", "padding": 4, "format": "{PREFIX}-FIXED",
		}, adminCookie, nil); r.Code != http.StatusBadRequest {
			t.Fatalf("invalid numbering format expected 400, got %d", r.Code)
		}
		// Create open period 2027-02 and post DOC_TEST -> should inherit prefix DOC -> DOC-JKT-2702-0001
		if r := doJSON(t, env.router, "POST", "/api/periods", map[string]any{
			"code": "2027-02", "name": "Februari 2027", "startDate": "2027-02-01", "endDate": "2027-02-28",
		}, adminCookie, nil); r.Code != http.StatusCreated {
			t.Fatalf("create 2027-02 failed: %d %s", r.Code, r.Body.String())
		}
		postDoc := func(docType string) string {
			dRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
				"docType": docType, "branchId": "branch-jkt", "docDate": "2027-02-10", "postingDate": "2027-02-10", "totalAmount": "50000.00",
			}, aktJktCookie, nil)
			var dr struct {
				Data system.DocRecord `json:"data"`
			}
			_ = json.Unmarshal(dRec.Body.Bytes(), &dr)
			pRec := doJSON(t, env.router, "POST", "/api/documents/"+dr.Data.ID+"/post", map[string]any{"version": dr.Data.Version}, aktJktCookie, nil)
			if pRec.Code != http.StatusOK {
				t.Fatalf("post %s failed: %d %s", docType, pRec.Code, pRec.Body.String())
			}
			var pr struct {
				Data system.DocRecord `json:"data"`
			}
			_ = json.Unmarshal(pRec.Body.Bytes(), &pr)
			return *pr.Data.Number
		}
		numTest := postDoc("DOC_TEST")
		if !strings.HasPrefix(numTest, "DOC-JKT-2702-") {
			t.Fatalf("REV-A8 failed: expected prefix DOC-JKT-2702-, got %s", numTest)
		}
		numLain := postDoc("DOC_LAIN")
		if numLain == numTest {
			t.Fatalf("REV-A8 failed: DOC_LAIN collided with DOC_TEST: %s", numLain)
		}
	})

	// REV-A9: Create and update role with reason + SoD warnings.
	t.Run("REV-A9_CreateAndUpdateRole", func(t *testing.T) {
		if r := doJSON(t, env.router, "POST", "/api/roles", map[string]any{
			"code": "staf_uji", "name": "Staf Uji", "permissions": []map[string]string{{"resource": "items", "action": "view"}},
		}, adminCookie, nil); r.Code != http.StatusBadRequest {
			t.Fatalf("create role without reason expected 400, got %d", r.Code)
		}
		cRec := doJSON(t, env.router, "POST", "/api/roles", map[string]any{
			"code":        "staf_uji",
			"name":        "Staf Uji",
			"description": "Peran uji",
			"permissions": []map[string]string{{"resource": "items", "action": "view"}},
			"reason":      "Tambah peran uji",
		}, adminCookie, nil)
		if cRec.Code != http.StatusCreated {
			t.Fatalf("create role failed: %d %s", cRec.Code, cRec.Body.String())
		}
		var roleResp struct {
			Data system.RoleDTO `json:"data"`
		}
		_ = json.Unmarshal(cRec.Body.Bytes(), &roleResp)

		uRec := doJSON(t, env.router, "PUT", "/api/roles/"+roleResp.Data.ID, map[string]any{
			"name": "Staf Uji v2",
			"permissions": []map[string]string{
				{"resource": "contacts", "action": "create"},
				{"resource": "invoices_payments", "action": "post"},
			},
			"reason": "Ubah izin uji",
		}, adminCookie, nil)
		if uRec.Code != http.StatusOK || !strings.Contains(uRec.Body.String(), "vendor_create_pay") {
			t.Fatalf("update role expected 200 with SoD warning, got %d %s", uRec.Code, uRec.Body.String())
		}
	})

	// REV-A10: Trusted proxy IP spoofing blocked; UpdateUserAccess audit has before/after + returns {data, warnings}.
	t.Run("REV-A10_TrustedProxyAndAccessAudit", func(t *testing.T) {
		updRec := doJSON(t, env.router, "PUT", "/api/users/"+hrID+"/access", map[string]any{
			"roleIds":   []string{"role-hr", "role-auditor"},
			"branchIds": []string{"branch-jkt"},
			"reason":    "Tambah peran auditor",
		}, adminCookie, map[string]string{"X-Forwarded-For": "6.6.6.6"})
		if updRec.Code != http.StatusOK {
			t.Fatalf("update access failed: %d %s", updRec.Code, updRec.Body.String())
		}
		if !strings.Contains(updRec.Body.String(), `"data"`) || !strings.Contains(updRec.Body.String(), `"warnings"`) {
			t.Fatalf("expected {data, warnings} response, got %s", updRec.Body.String())
		}
		var ip, beforeJSON, afterJSON string
		if err := appPool.QueryRow(ctx, `SELECT coalesce(ip,''), before::text, after::text FROM audit_log WHERE entity_id = $1 ORDER BY at DESC LIMIT 1`, hrID).Scan(&ip, &beforeJSON, &afterJSON); err != nil {
			t.Fatalf("query audit_log failed: %v", err)
		}
		if ip == "6.6.6.6" {
			t.Fatalf("REV-A10 failed: X-Forwarded-For spoofed IP recorded as %q", ip)
		}
		if !strings.Contains(beforeJSON, "role-hr") || !strings.Contains(afterJSON, "role-auditor") {
			t.Fatalf("REV-A10 failed: audit before/after missing roles: before=%s after=%s", beforeJSON, afterJSON)
		}
	})

	// REV-A11: Audit CSV export does not truncate silently at 200 rows.
	t.Run("REV-A11_AuditExportNoSilentCap", func(t *testing.T) {
		_ = createUser("Auditor JKT", "aud-jkt@sirkula.local", "AudJkt123!", []string{"role-auditor"}, []string{"branch-jkt", "branch-sby"})
		_, audCookie := login(t, env.router, "aud-jkt@sirkula.local", "AudJkt123!")
		for i := 0; i < 210; i++ {
			id := fmt.Sprintf("audit-bulk-%d", i)
			if _, err := appPool.Exec(ctx, `INSERT INTO audit_log (id, action, entity, entity_id, branch_id, reason) VALUES ($1, 'bulk.test', 'test', $2, 'branch-jkt', 'bulk')`, id, id); err != nil {
				t.Fatalf("insert bulk audit: %v", err)
			}
		}
		expRec := doJSON(t, env.router, "GET", "/api/audit/export?action=bulk.test", nil, audCookie, nil)
		if expRec.Code != http.StatusOK {
			t.Fatalf("export audit failed: %d %s", expRec.Code, expRec.Body.String())
		}
		cnt, _ := strconv.Atoi(expRec.Header().Get("X-Export-Count"))
		if cnt != 210 {
			t.Fatalf("REV-A11 failed: expected X-Export-Count=210, got %d", cnt)
		}
		rows, err := csv.NewReader(strings.NewReader(expRec.Body.String())).ReadAll()
		if err != nil {
			t.Fatalf("parse csv: %v", err)
		}
		if len(rows) != 211 { // header + 210 rows
			t.Fatalf("REV-A11 failed: expected 211 CSV rows, got %d", len(rows))
		}
	})

	// REV-A14: Backup creates unique filenames and syncs to offsite dir.
	t.Run("REV-A14_BackupUniqueAndOffsite", func(t *testing.T) {
		b1 := doJSON(t, env.router, "POST", "/api/system/backups", nil, adminCookie, nil)
		b2 := doJSON(t, env.router, "POST", "/api/system/backups", nil, adminCookie, nil)
		if b1.Code != http.StatusCreated || b2.Code != http.StatusCreated {
			t.Fatalf("backups failed: %d %d", b1.Code, b2.Code)
		}
		var r1, r2 struct {
			Data system.BackupLog `json:"data"`
		}
		_ = json.Unmarshal(b1.Body.Bytes(), &r1)
		_ = json.Unmarshal(b2.Body.Bytes(), &r2)
		if r1.Data.FileName == r2.Data.FileName {
			t.Fatalf("expected unique backup filenames, got identical %s", r1.Data.FileName)
		}
		if r1.Data.OffsiteStatus != "synced" {
			t.Fatalf("expected offsiteStatus=synced, got %s", r1.Data.OffsiteStatus)
		}
		if _, err := os.Stat(filepath.Join(offsiteDir, r1.Data.FileName)); err != nil {
			t.Fatalf("expected offsite backup file to exist: %v", err)
		}
	})

	// REV-A15: Re-running SeedF0 does not restore revoked admin role/branch.
	t.Run("REV-A15_SeedDoesNotRestoreRevokedAccess", func(t *testing.T) {
		if _, err := migPool.Exec(ctx, `DELETE FROM user_branch WHERE user_id = 'user-admin' AND branch_id = 'branch-sby'`); err != nil {
			t.Fatalf("delete branch: %v", err)
		}
		if err := db.SeedCore(ctx, env.migConn, db.SeedOptions{
			AdminName:     "Admin Sirkula",
			AdminEmail:    env.adminEmail,
			AdminPassword: env.adminPass,
		}); err != nil {
			t.Fatalf("re-seed failed: %v", err)
		}
		var count int
		if err := migPool.QueryRow(ctx, `SELECT count(*) FROM user_branch WHERE user_id = 'user-admin' AND branch_id = 'branch-sby'`).Scan(&count); err != nil {
			t.Fatalf("count user_branch: %v", err)
		}
		if count != 0 {
			t.Fatalf("REV-A15 failed: SeedF0 restored revoked branch-sby for user-admin")
		}
	})

	// REV-A17: 403 insufficient permissions, stale version 409, ledger reversal net-zero, and River worker execution.
	t.Run("REV-A17_PermissionsVersionLedgerAndWorker", func(t *testing.T) {
		_ = createUser("HR Only", "hr-only@sirkula.local", "HrOnly123!", []string{"role-hr"}, []string{"branch-jkt"})
		_, hrOnlyCookie := login(t, env.router, "hr-only@sirkula.local", "HrOnly123!")
		for _, ep := range []string{"/api/documents", "/api/users", "/api/roles"} {
			if r := doJSON(t, env.router, "GET", ep, nil, hrOnlyCookie, nil); r.Code != http.StatusForbidden {
				t.Fatalf("HR GET %s expected 403, got %d", ep, r.Code)
			}
		}
		// Stale version 409 + ledger reversal net zero
		dRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
			"docType": "DOC_TEST", "branchId": "branch-jkt", "docDate": "2026-12-22", "postingDate": "2026-12-22", "totalAmount": "321000.00",
		}, aktJktCookie, nil)
		var dr struct {
			Data system.DocRecord `json:"data"`
		}
		_ = json.Unmarshal(dRec.Body.Bytes(), &dr)
		if r := doJSON(t, env.router, "POST", "/api/documents/"+dr.Data.ID+"/submit", map[string]any{"version": 999}, aktJktCookie, nil); r.Code != http.StatusConflict {
			t.Fatalf("stale version submit expected 409, got %d", r.Code)
		}
		pRec := doJSON(t, env.router, "POST", "/api/documents/"+dr.Data.ID+"/post", map[string]any{"version": dr.Data.Version}, aktJktCookie, nil)
		var pr struct {
			Data system.DocRecord `json:"data"`
		}
		_ = json.Unmarshal(pRec.Body.Bytes(), &pr)
		cRec := doJSON(t, env.router, "POST", "/api/documents/"+dr.Data.ID+"/cancel", map[string]any{"version": pr.Data.Version, "reason": "Batal uji"}, aktJktCookie, nil)
		if cRec.Code != http.StatusOK {
			t.Fatalf("cancel failed: %d %s", cRec.Code, cRec.Body.String())
		}
		var netDebit, netCredit string
		if err := appPool.QueryRow(ctx, `
			SELECT
				COALESCE(SUM(CASE WHEN purpose = 'post' THEN debit ELSE -debit END), 0)::text,
				COALESCE(SUM(CASE WHEN purpose = 'post' THEN credit ELSE -credit END), 0)::text
			FROM doc_ledger_event WHERE doc_id = $1`, dr.Data.ID).Scan(&netDebit, &netCredit); err != nil {
			t.Fatalf("query ledger net: %v", err)
		}
		if netDebit != "0.00" || netCredit != "0.00" {
			t.Fatalf("ledger reversal not net zero: debit=%s credit=%s", netDebit, netCredit)
		}

		// River worker executes invariant_check job to completion.
		workers := river.NewWorkers()
		river.AddWorker(workers, &jobs.InvariantCheckWorker{Pool: appPool})
		workerSvc, err := jobs.NewService(appPool, workers)
		if err != nil {
			t.Fatalf("init worker service: %v", err)
		}
		if err := workerSvc.Client().Start(ctx); err != nil {
			t.Fatalf("start worker: %v", err)
		}
		defer func() { _ = workerSvc.Client().Stop(context.Background()) }()

		jRec := doJSON(t, env.router, "POST", "/api/system/jobs/invariant-check", nil, adminCookie, nil)
		if jRec.Code != http.StatusAccepted {
			t.Fatalf("enqueue job failed: %d %s", jRec.Code, jRec.Body.String())
		}
		var jr struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(jRec.Body.Bytes(), &jr)

		deadline := time.Now().Add(10 * time.Second)
		status := ""
		for time.Now().Before(deadline) {
			_ = appPool.QueryRow(ctx, `SELECT status FROM job_record WHERE id = $1`, jr.Data.ID).Scan(&status)
			if status == "completed" {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		if status != "completed" {
			t.Fatalf("expected River worker to complete job %s, got status=%q", jr.Data.ID, status)
		}
	})
}
