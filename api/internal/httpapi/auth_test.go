package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

type testEnv struct {
	pg         *db.EmbeddedInstance
	router     http.Handler
	adminEmail string
	adminPass  string
	appConn    string
	migConn    string
	backupDir  string
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Stay inside project directory for embedded Postgres data.
	projectRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	pgDataDir := filepath.Join(projectRoot, ".pgdata-test")
	_ = os.RemoveAll(pgDataDir)
	t.Cleanup(func() { _ = os.RemoveAll(pgDataDir) })

	backupDir := filepath.Join(projectRoot, ".backups-test")
	_ = os.RemoveAll(backupDir)
	t.Cleanup(func() { _ = os.RemoveAll(backupDir) })

	const (
		port       = uint32(54344)
		dbName     = "sirkula_test"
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
		BackupPassphrase:    bkpPass,
	}

	authSvc := auth.NewService(appPool, cfg.SessionTTL)
	sysSvc := system.NewService(appPool, authSvc, backupDir, bkpPass)
	workers := river.NewWorkers()
	river.AddWorker(workers, &jobs.InvariantCheckWorker{Pool: appPool})
	jobSvc, err := jobs.NewService(appPool, workers)
	if err != nil {
		t.Fatalf("init river: %v", err)
	}

	router := httpapi.NewRouter(cfg, appPool, authSvc, sysSvc, jobSvc)
	return &testEnv{
		pg:         pg,
		router:     router,
		adminEmail: adminEmail,
		adminPass:  adminPass,
		appConn:    appConn,
		migConn:    migConn,
		backupDir:  backupDir,
	}
}

func doJSON(t *testing.T, router http.Handler, method, path string, body any, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode json: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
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

func login(t *testing.T, router http.Handler, email, password string) (*httptest.ResponseRecorder, *http.Cookie) {
	t.Helper()
	rec := doJSON(t, router, "POST", "/api/auth/login", map[string]string{"email": email, "password": password}, nil, nil)
	var sessCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookieName {
			sessCookie = c
		}
	}
	return rec, sessCookie
}

func TestConfigRejectsDefaultSecretsInProduction(t *testing.T) {
	if err := config.ValidateSecret("SESSION_SECRET", "", true); err == nil {
		t.Fatal("expected empty secret to be rejected in production")
	}
	if err := config.ValidateSecret("SESSION_SECRET", "changeme", true); err == nil {
		t.Fatal("expected placeholder secret to be rejected in production")
	}
	if err := config.ValidateSecret("SESSION_SECRET", "too-short", true); err == nil {
		t.Fatal("expected short secret to be rejected in production")
	}
	if err := config.ValidateSecret("SESSION_SECRET", "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8", true); err != nil {
		t.Fatalf("expected strong secret to pass: %v", err)
	}
}

func TestRiskyPermissionPairsSoD(t *testing.T) {
	warnings := auth.DetectRiskyPairs([]auth.PermissionPair{
		{Resource: "contacts", Action: auth.ActionCreate},
		{Resource: "invoices_payments", Action: auth.ActionPost},
		{Resource: "purchase_orders", Action: auth.ActionCreate},
		{Resource: "goods_receipts", Action: auth.ActionPost},
	})
	if len(warnings) != 2 {
		t.Fatalf("expected 2 risky pair warnings, got %d", len(warnings))
	}
}

func TestAuthEndToEndAndSecurity(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()

	// 1. Public health endpoint
	hRec := doJSON(t, env.router, "GET", "/api/health", nil, nil, nil)
	if hRec.Code != http.StatusOK {
		t.Fatalf("expected /api/health 200, got %d: %s", hRec.Code, hRec.Body.String())
	}

	// 2. Protected routes must reject unauthenticated requests with 401
	for _, ep := range []string{"/api/auth/me", "/api/branches", "/api/documents", "/api/audit", "/api/system/config", "/api/system/invariants", "/api/users"} {
		rec := doJSON(t, env.router, "GET", ep, nil, nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected %s to return 401 without session, got %d", ep, rec.Code)
		}
	}

	// 3. Login as seeded admin
	loginRec, adminCookie := login(t, env.router, env.adminEmail, env.adminPass)
	if loginRec.Code != http.StatusOK || adminCookie == nil {
		t.Fatalf("admin login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}

	// 4. Create branch-jkt-only user (akuntan)
	jktEmail := "staf-jkt@sirkula.local"
	jktPass := "PasswordAman123!"
	cuRec := doJSON(t, env.router, "POST", "/api/users", map[string]any{
		"name":      "Staf Jakarta",
		"email":     jktEmail,
		"password":  jktPass,
		"roleIds":   []string{"role-akuntan"},
		"branchIds": []string{"branch-jkt"},
		"reason":    "Uji AC-11",
	}, adminCookie, nil)
	if cuRec.Code != http.StatusCreated {
		t.Fatalf("create jkt user failed: %d %s", cuRec.Code, cuRec.Body.String())
	}
	var cuResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(cuRec.Body.Bytes(), &cuResp)

	// 5. AC-11 via HTTP: JKT user can view/export/print JKT, rejected on SBY (403)
	_, jktCookie := login(t, env.router, jktEmail, jktPass)
	if jktCookie == nil {
		t.Fatal("expected jkt cookie")
	}
	for _, ep := range []string{"/api/branches/branch-jkt", "/api/branches/branch-jkt/pdf"} {
		rec := doJSON(t, env.router, "GET", ep, nil, jktCookie, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected JKT user 200 on %s, got %d: %s", ep, rec.Code, rec.Body.String())
		}
	}
	for _, ep := range []string{"/api/branches/branch-sby", "/api/branches/branch-sby/export", "/api/branches/branch-sby/pdf"} {
		rec := doJSON(t, env.router, "GET", ep, nil, jktCookie, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected JKT user 403 on %s, got %d", ep, rec.Code)
		}
	}

	// Admin creates SBY doc; JKT user must get 403
	sbyDocRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
		"docType":     "DOC_TEST",
		"branchId":    "branch-sby",
		"docDate":     "2026-12-20",
		"postingDate": "2026-12-20",
		"totalAmount": "500000.00",
		"notes":       "Rahasia SBY",
	}, adminCookie, nil)
	if sbyDocRec.Code != http.StatusCreated {
		t.Fatalf("create sby doc failed: %d %s", sbyDocRec.Code, sbyDocRec.Body.String())
	}
	var sbyDocResp struct {
		Data system.DocRecord `json:"data"`
	}
	_ = json.Unmarshal(sbyDocRec.Body.Bytes(), &sbyDocResp)
	if rec := doJSON(t, env.router, "GET", "/api/documents/"+sbyDocResp.Data.ID, nil, jktCookie, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("AC-11 failed: JKT user read SBY doc, got %d", rec.Code)
	}

	// 6. Lockout across ALL login paths (/api/auth/login AND /api/auth/sign-in/email)
	lockEmail := "lock-test@sirkula.local"
	lockPass := "PasswordBenar123!"
	recCreate := doJSON(t, env.router, "POST", "/api/users", map[string]any{
		"name":      "Lock User",
		"email":     lockEmail,
		"password":  lockPass,
		"roleIds":   []string{"role-sales"},
		"branchIds": []string{"branch-jkt"},
	}, adminCookie, nil)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create lock user failed: %d", recCreate.Code)
	}
	for i := 0; i < auth.MaxFailedLoginAttempts; i++ {
		r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": lockEmail, "password": "Salah!"}, nil, nil)
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, r.Code)
		}
	}
	// REV2-A1: while locked, WRONG password MUST also return 429 identically (no guessing during lockout).
	if r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": lockEmail, "password": "MasihSalah!"}, nil, nil); r.Code != http.StatusTooManyRequests {
		t.Fatalf("locked login with wrong password expected 429, got %d", r.Code)
	}
	// Correct password on /api/auth/login MUST return 429
	if r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": lockEmail, "password": lockPass}, nil, nil); r.Code != http.StatusTooManyRequests {
		t.Fatalf("locked login expected 429, got %d", r.Code)
	}
	// Correct password on /api/auth/sign-in/email MUST return 429 and NO cookie
	aliasRec := doJSON(t, env.router, "POST", "/api/auth/sign-in/email", map[string]string{"email": lockEmail, "password": lockPass}, nil, nil)
	if aliasRec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked sign-in/email expected 429, got %d", aliasRec.Code)
	}
	if len(aliasRec.Result().Cookies()) > 0 {
		t.Fatal("expected no session cookie on locked sign-in/email")
	}

	// REV2-A1: inactive user MUST return identical 401 on login paths (no status leak via 403).
	inactiveEmail := "inactive@sirkula.local"
	inRec := doJSON(t, env.router, "POST", "/api/users", map[string]any{
		"name":      "Inactive User",
		"email":     inactiveEmail,
		"password":  lockPass,
		"roleIds":   []string{"role-sales"},
		"branchIds": []string{"branch-jkt"},
	}, adminCookie, nil)
	var inResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(inRec.Body.Bytes(), &inResp)
	activeFalse := false
	updRec := doJSON(t, env.router, "PUT", "/api/users/"+inResp.Data.ID+"/access", map[string]any{
		"active": activeFalse,
		"reason": "Nonaktifkan untuk uji",
	}, adminCookie, nil)
	if updRec.Code != http.StatusOK {
		t.Fatalf("deactivate user failed: %d %s", updRec.Code, updRec.Body.String())
	}
	if r := doJSON(t, env.router, "POST", "/api/auth/sign-in/email", map[string]string{"email": inactiveEmail, "password": lockPass}, nil, nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("inactive sign-in/email expected 401, got %d", r.Code)
	}

	// 7. Session revocation immediately invalidates active session
	revRec := doJSON(t, env.router, "POST", "/api/users/"+cuResp.Data.ID+"/revoke-sessions", map[string]string{"reason": "Test cabut sesi"}, adminCookie, nil)
	if revRec.Code != http.StatusOK {
		t.Fatalf("revoke sessions failed: %d", revRec.Code)
	}
	if r := doJSON(t, env.router, "GET", "/api/auth/me", nil, jktCookie, nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("revoked cookie expected 401, got %d", r.Code)
	}

	// Re-login JKT akuntan for document lifecycle tests
	_, jktCookie = login(t, env.router, jktEmail, jktPass)

	// 8. ADM-07 Document Lifecycle, SoD self-approval rejection, Idempotency (AC-09), Period Lock (INV-T09)
	dRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
		"docType":     "DOC_TEST",
		"branchId":    "branch-jkt",
		"docDate":     "2026-12-20",
		"postingDate": "2026-12-20",
		"totalAmount": "150000.00",
		"notes":       "Uji siklus F0",
	}, jktCookie, nil)
	if dRec.Code != http.StatusCreated {
		t.Fatalf("create doc failed: %d %s", dRec.Code, dRec.Body.String())
	}
	var docResp struct {
		Data system.DocRecord `json:"data"`
	}
	_ = json.Unmarshal(dRec.Body.Bytes(), &docResp)
	doc := docResp.Data

	// Submit
	subRec := doJSON(t, env.router, "POST", "/api/documents/"+doc.ID+"/submit", map[string]any{"version": doc.Version}, jktCookie, nil)
	if subRec.Code != http.StatusOK {
		t.Fatalf("submit failed: %d %s", subRec.Code, subRec.Body.String())
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &docResp)
	doc = docResp.Data

	// Self-approval MUST fail (403)
	if r := doJSON(t, env.router, "POST", "/api/documents/"+doc.ID+"/approve", map[string]any{"version": doc.Version}, jktCookie, nil); r.Code != http.StatusForbidden {
		t.Fatalf("self-approval expected 403, got %d", r.Code)
	}

	// Approve by admin
	appRec := doJSON(t, env.router, "POST", "/api/documents/"+doc.ID+"/approve", map[string]any{"version": doc.Version}, adminCookie, nil)
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve failed: %d %s", appRec.Code, appRec.Body.String())
	}
	_ = json.Unmarshal(appRec.Body.Bytes(), &docResp)
	doc = docResp.Data

	// Post with Idempotency-Key twice -> exact same response & doc number
	idemHeaders := map[string]string{"Idempotency-Key": "idem-post-doc-f0-1"}
	post1 := doJSON(t, env.router, "POST", "/api/documents/"+doc.ID+"/post", map[string]any{"version": doc.Version}, jktCookie, idemHeaders)
	if post1.Code != http.StatusOK {
		t.Fatalf("post1 failed: %d %s", post1.Code, post1.Body.String())
	}
	var p1Resp, p2Resp struct {
		Data system.DocRecord `json:"data"`
	}
	_ = json.Unmarshal(post1.Body.Bytes(), &p1Resp)
	post2 := doJSON(t, env.router, "POST", "/api/documents/"+doc.ID+"/post", map[string]any{"version": doc.Version}, jktCookie, idemHeaders)
	if post2.Code != http.StatusOK {
		t.Fatalf("post2 idempotent replay failed: %d %s", post2.Code, post2.Body.String())
	}
	_ = json.Unmarshal(post2.Body.Bytes(), &p2Resp)
	if p1Resp.Data.Number == nil || p2Resp.Data.Number == nil || *p1Resp.Data.Number != *p2Resp.Data.Number {
		t.Fatalf("idempotent post mismatch: %v vs %v", p1Resp.Data.Number, p2Resp.Data.Number)
	}

	// Lock period 2026-12 -> cancel MUST fail with 422 PERIOD_LOCKED
	if r := doJSON(t, env.router, "POST", "/api/periods/period-2026-12/lock", map[string]string{"reason": "Tutup Des"}, jktCookie, nil); r.Code != http.StatusOK {
		t.Fatalf("lock period failed: %d %s", r.Code, r.Body.String())
	}
	if r := doJSON(t, env.router, "POST", "/api/documents/"+doc.ID+"/cancel", map[string]any{"version": p1Resp.Data.Version, "reason": "Coba batal"}, jktCookie, nil); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("cancel in locked period expected 422, got %d: %s", r.Code, r.Body.String())
	}

	// Reopen without reason MUST fail (400); with reason succeeds (200)
	if r := doJSON(t, env.router, "POST", "/api/periods/period-2026-12/reopen", map[string]string{"reason": ""}, jktCookie, nil); r.Code != http.StatusBadRequest {
		t.Fatalf("reopen without reason expected 400, got %d", r.Code)
	}
	if r := doJSON(t, env.router, "POST", "/api/periods/period-2026-12/reopen", map[string]string{"reason": "Koreksi F0"}, jktCookie, nil); r.Code != http.StatusOK {
		t.Fatalf("reopen with reason failed: %d %s", r.Code, r.Body.String())
	}

	// Cancel succeeds now & amend creates new draft linked to cancelled doc
	cancelRec := doJSON(t, env.router, "POST", "/api/documents/"+doc.ID+"/cancel", map[string]any{"version": p1Resp.Data.Version, "reason": "Revisi nilai"}, jktCookie, nil)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel failed: %d %s", cancelRec.Code, cancelRec.Body.String())
	}
	amendRec := doJSON(t, env.router, "POST", "/api/documents/"+doc.ID+"/amend", nil, jktCookie, nil)
	if amendRec.Code != http.StatusCreated {
		t.Fatalf("amend failed: %d %s", amendRec.Code, amendRec.Body.String())
	}

	// 9. INV-T10: UPDATE and DELETE on audit_log and doc_ledger_event MUST fail for sirkula_app
	appPool, err := db.OpenPool(ctx, env.appConn)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	defer appPool.Close()
	for _, q := range []string{
		"UPDATE audit_log SET reason = 'tamper'",
		"DELETE FROM audit_log",
		"UPDATE doc_ledger_event SET debit = 999",
		"DELETE FROM doc_ledger_event",
	} {
		if _, err := appPool.Exec(ctx, q); err == nil {
			t.Fatalf("INV-T10 violated: expected error for query %q", q)
		}
	}

	// 10. All F0 invariants green
	invRec := doJSON(t, env.router, "GET", "/api/system/invariants", nil, adminCookie, nil)
	if invRec.Code != http.StatusOK {
		t.Fatalf("invariants endpoint failed: %d %s", invRec.Code, invRec.Body.String())
	}
	var invResp system.InvariantReport
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	if !invResp.OK {
		t.Fatalf("expected all F0 invariants OK, got %+v", invResp.Checks)
	}

	// 11. AC-19: Encrypted backup + restore into empty DB + invariants green
	bkpRec := doJSON(t, env.router, "POST", "/api/system/backups", nil, adminCookie, nil)
	if bkpRec.Code != http.StatusCreated {
		t.Fatalf("backup failed: %d %s", bkpRec.Code, bkpRec.Body.String())
	}
	var bkpResp struct {
		Data system.BackupLog `json:"data"`
	}
	_ = json.Unmarshal(bkpRec.Body.Bytes(), &bkpResp)
	bkpPath := filepath.Join(env.backupDir, bkpResp.Data.FileName)

	migPool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open migrate pool: %v", err)
	}
	defer migPool.Close()
	if _, err := migPool.Exec(ctx, `CREATE DATABASE sirkula_restore_test`); err != nil {
		t.Fatalf("create restore db: %v", err)
	}
	restoreConn := strings.Replace(env.migConn, "/sirkula_test", "/sirkula_restore_test", 1)
	if err := db.RunMigrations(ctx, restoreConn); err != nil {
		t.Fatalf("migrate restore db: %v", err)
	}
	restorePool, err := db.OpenPool(ctx, restoreConn)
	if err != nil {
		t.Fatalf("open restore pool: %v", err)
	}
	defer restorePool.Close()
	if err := system.RestoreEncryptedBackup(ctx, restorePool, bkpPath, "test-backup-passphrase-at-least-32-chars", *bkpResp.Data.SHA256); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	restoredInv, err := system.RunCoreInvariants(ctx, restorePool)
	if err != nil || !restoredInv.OK {
		t.Fatalf("AC-19 failed after restore: err=%v report=%+v", err, restoredInv)
	}

	// 12. Lampiran A config marked unverified
	cfgRec := doJSON(t, env.router, "GET", "/api/system/config", nil, adminCookie, nil)
	if cfgRec.Code != http.StatusOK || !strings.Contains(cfgRec.Body.String(), `"verified":false`) {
		t.Fatalf("expected unverified Lampiran A config, got %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	// 13. Enqueue invariant check job via River (ADM-10)
	jobRec := doJSON(t, env.router, "POST", "/api/system/jobs/invariant-check", nil, adminCookie, nil)
	if jobRec.Code != http.StatusAccepted {
		t.Fatalf("enqueue job failed: %d %s", jobRec.Code, jobRec.Body.String())
	}
}
