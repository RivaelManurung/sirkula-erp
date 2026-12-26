package httpapi_test

import (
	"context"
	"encoding/csv"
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

func setupR2TestEnv(t *testing.T, trustedProxies []string) (*testEnv, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	projectRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	pgDataDir := filepath.Join(projectRoot, ".pgdata-r2-test")
	_ = os.RemoveAll(pgDataDir)
	t.Cleanup(func() { _ = os.RemoveAll(pgDataDir) })

	backupDir := filepath.Join(projectRoot, ".backups-r2-test")
	_ = os.RemoveAll(backupDir)
	t.Cleanup(func() { _ = os.RemoveAll(backupDir) })

	const (
		port       = uint32(54343)
		dbName     = "sirkula_r2_test"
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
		TrustedProxies:      trustedProxies,
		BackupDir:           backupDir,
		BackupPassphrase:    bkpPass,
	}

	jobSvc, err := jobs.NewService(appPool, nil)
	if err != nil {
		t.Fatalf("jobs.NewService: %v", err)
	}
	authSvc := auth.NewService(appPool, cfg.SessionTTL)
	sysSvc := system.NewService(appPool, authSvc, backupDir, bkpPass)
	router := httpapi.NewRouter(cfg, appPool, authSvc, sysSvc, jobSvc)

	return &testEnv{
		pg:         pg,
		router:     router,
		adminEmail: adminEmail,
		adminPass:  adminPass,
		appConn:    appConn,
		migConn:    migConn,
		backupDir:  backupDir,
	}, appConn
}

func TestAuthReviewR2Fixes(t *testing.T) {
	env, appConn := setupR2TestEnv(t, []string{"192.0.2.0/24"})
	ctx := context.Background()

	appPool, err := db.OpenPool(ctx, appConn)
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

	createUser := func(name, email, pass string, roleIDs, branchIDs []string) string {
		rec := doJSON(t, env.router, "POST", "/api/users", map[string]any{
			"name":      name,
			"email":     email,
			"password":  pass,
			"roleIds":   roleIDs,
			"branchIds": branchIDs,
			"reason":    "Setup R2 test",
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

	admJktID := createUser("Admin JKT", "adm-jkt@sirkula.local", "AdmJkt123!", []string{"role-admin_sistem"}, []string{"branch-jkt"})
	_, admJktCookie := login(t, env.router, "adm-jkt@sirkula.local", "AdmJkt123!")

	aktJktID := createUser("Akuntan JKT", "akt-jkt@sirkula.local", "AktJkt123!", []string{"role-akuntan"}, []string{"branch-jkt"})
	_, aktJktCookie := login(t, env.router, "akt-jkt@sirkula.local", "AktJkt123!")

	_ = createUser("Auditor JKT", "aud-jkt@sirkula.local", "AudJkt123!", []string{"role-auditor"}, []string{"branch-jkt"})
	_, audJktCookie := login(t, env.router, "aud-jkt@sirkula.local", "AudJkt123!")

	// REV2-A1: Lockout stops guessing (429 for both wrong and right password), expired lockout resets counter, unlock works.
	t.Run("REV2-A1_LockoutExpiredResetAndUnlock", func(t *testing.T) {
		email := "r2-lock@sirkula.local"
		pass := "BenarR2Pass123!"
		uid := createUser("R2 Lock", email, pass, []string{"role-sales"}, []string{"branch-jkt"})

		for i := 0; i < auth.MaxFailedLoginAttempts; i++ {
			r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": email, "password": "Salah"}, nil, nil)
			if r.Code != http.StatusUnauthorized {
				t.Fatalf("attempt %d expected 401, got %d", i+1, r.Code)
			}
		}
		// While locked: wrong password AND right password both get 429.
		if r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": email, "password": "SalahLain"}, nil, nil); r.Code != http.StatusTooManyRequests {
			t.Fatalf("locked wrong password expected 429, got %d", r.Code)
		}
		if r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": email, "password": pass}, nil, nil); r.Code != http.StatusTooManyRequests {
			t.Fatalf("locked right password expected 429, got %d", r.Code)
		}
		// Simulate expired lockout -> one typo must NOT immediately re-lock (returns 401, count resets to 1).
		if _, err := migPool.Exec(ctx, `UPDATE app_user SET locked_until = now() - interval '1 minute' WHERE id = $1`, uid); err != nil {
			t.Fatalf("expire lockout: %v", err)
		}
		if r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": email, "password": "SalahSatuKali"}, nil, nil); r.Code != http.StatusUnauthorized {
			t.Fatalf("first typo after expiry expected 401, got %d", r.Code)
		}
		if r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": email, "password": pass}, nil, nil); r.Code != http.StatusOK {
			t.Fatalf("right password after single typo post-expiry expected 200, got %d", r.Code)
		}

		// Re-lock and test POST /api/users/:id/unlock.
		for i := 0; i < auth.MaxFailedLoginAttempts; i++ {
			_ = doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": email, "password": "Salah"}, nil, nil)
		}
		if r := doJSON(t, env.router, "POST", "/api/users/"+uid+"/unlock", map[string]string{"reason": "Buka kunci uji"}, adminCookie, nil); r.Code != http.StatusOK {
			t.Fatalf("unlock failed: %d %s", r.Code, r.Body.String())
		}
		if r := doJSON(t, env.router, "POST", "/api/auth/login", map[string]string{"email": email, "password": pass}, nil, nil); r.Code != http.StatusOK {
			t.Fatalf("login after unlock expected 200, got %d", r.Code)
		}
	})

	// REV2-A2: Strict money validation on document creation/update.
	t.Run("REV2-A2_StrictMoneyRejection", func(t *testing.T) {
		for _, bad := range []string{"150.000", "1.500", "10.005", "1e5", "999999999999999999999"} {
			r := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
				"docType": "DOC_TEST", "branchId": "branch-jkt", "docDate": "2026-12-20", "postingDate": "2026-12-20", "totalAmount": bad,
			}, aktJktCookie, nil)
			if r.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for bad money %q, got %d: %s", bad, r.Code, r.Body.String())
			}
		}
		good := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
			"docType": "DOC_TEST", "branchId": "branch-jkt", "docDate": "2026-12-20", "postingDate": "2026-12-20", "totalAmount": "150000.00",
		}, aktJktCookie, nil)
		if good.Code != http.StatusCreated {
			t.Fatalf("expected 201 for valid money, got %d: %s", good.Code, good.Body.String())
		}
	})

	// REV2-A3: Branch-scoped admin cannot grant/revoke foreign branches or modify own branchIds.
	t.Run("REV2-A3_BranchAdminEscalationBlocked", func(t *testing.T) {
		// Self-escalation to SBY blocked.
		if r := doJSON(t, env.router, "PUT", "/api/users/"+admJktID+"/access", map[string]any{
			"branchIds": []string{"branch-jkt", "branch-sby"},
			"reason":    "Coba eskalasi",
		}, admJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("self branch escalation expected 403, got %d: %s", r.Code, r.Body.String())
		}
		// Granting SBY to another user blocked.
		if r := doJSON(t, env.router, "PUT", "/api/users/"+aktJktID+"/access", map[string]any{
			"branchIds": []string{"branch-jkt", "branch-sby"},
			"reason":    "Coba tambah SBY",
		}, admJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("foreign branch grant expected 403, got %d: %s", r.Code, r.Body.String())
		}
		// Creating a user in SBY blocked for JKT admin.
		if r := doJSON(t, env.router, "POST", "/api/users", map[string]any{
			"name": "Bad SBY", "email": "badsby@sirkula.local", "password": "Password123!", "roleIds": []string{"role-sales"}, "branchIds": []string{"branch-sby"},
		}, admJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("creating user in foreign branch expected 403, got %d", r.Code)
		}
		// Plain branch admin cannot update an akuntan user (KEPUTUSAN #3).
		if r := doJSON(t, env.router, "PUT", "/api/users/"+aktJktID+"/access", map[string]any{
			"branchIds": []string{"branch-jkt"},
			"reason":    "Tetap JKT",
		}, admJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("admin_sistem updating akuntan expected 403 (KEPUTUSAN #3), got %d: %s", r.Code, r.Body.String())
		}
		// Owner (adminCookie) CAN manage the akuntan user normally.
		if r := doJSON(t, env.router, "PUT", "/api/users/"+aktJktID+"/access", map[string]any{
			"branchIds": []string{"branch-jkt"},
			"reason":    "Tetap JKT oleh pemilik",
		}, adminCookie, nil); r.Code != http.StatusOK {
			t.Fatalf("owner updating akuntan expected 200, got %d: %s", r.Code, r.Body.String())
		}
	})

	// REV2-A4: Duplicate docSeries across branches and duplicate prefix across docTypes rejected with 409; missing {PREFIX} rejected with 400.
	t.Run("REV2-A4_NumberingCollisionsBlocked", func(t *testing.T) {
		dupSeries := doJSON(t, env.router, "POST", "/api/branches", map[string]any{
			"code": "JKT2", "name": "Cabang Duplikat", "docSeries": "jkt",
		}, adminCookie, nil)
		if dupSeries.Code != http.StatusConflict {
			t.Fatalf("duplicate docSeries expected 409, got %d: %s", dupSeries.Code, dupSeries.Body.String())
		}
		noPrefix := doJSON(t, env.router, "PUT", "/api/numbering", map[string]any{
			"docType": "DOC_NEW", "branchId": "branch-jkt", "period": "2612", "prefix": "NEW", "padding": 4, "format": "{SERIES}-{PERIOD}-{SEQ}",
		}, adminCookie, nil)
		if noPrefix.Code != http.StatusBadRequest {
			t.Fatalf("format without {PREFIX} expected 400, got %d: %s", noPrefix.Code, noPrefix.Body.String())
		}
		dupPrefix := doJSON(t, env.router, "PUT", "/api/numbering", map[string]any{
			"docType": "DOC_X", "branchId": "branch-jkt", "period": "2612", "prefix": "DOC", "padding": 4, "format": "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}",
		}, adminCookie, nil)
		if dupPrefix.Code != http.StatusConflict {
			t.Fatalf("duplicate prefix across docType expected 409, got %d: %s", dupPrefix.Code, dupPrefix.Body.String())
		}
	})

	// REV2-A5: Partial updates preserve omitted fields on roles, company, and documents.
	t.Run("REV2-A5_PartialUpdatesPreserveOmitted", func(t *testing.T) {
		// Role: omit permissions -> keep existing permissions.
		cRole := doJSON(t, env.router, "POST", "/api/roles", map[string]any{
			"code": "r2_role", "name": "Role R2", "description": "Desk awal",
			"permissions": []map[string]string{{"resource": "items", "action": "view"}},
			"reason":      "Buat role R2",
		}, adminCookie, nil)
		if cRole.Code != http.StatusCreated {
			t.Fatalf("create role failed: %d %s", cRole.Code, cRole.Body.String())
		}
		var rr struct {
			Data system.RoleDTO `json:"data"`
		}
		_ = json.Unmarshal(cRole.Body.Bytes(), &rr)
		uRole := doJSON(t, env.router, "PUT", "/api/roles/"+rr.Data.ID, map[string]any{
			"name": "Role R2 Renamed", "reason": "Ganti nama saja",
		}, adminCookie, nil)
		if uRole.Code != http.StatusOK {
			t.Fatalf("update role failed: %d %s", uRole.Code, uRole.Body.String())
		}
		var ur struct {
			Data system.RoleDTO `json:"data"`
		}
		_ = json.Unmarshal(uRole.Body.Bytes(), &ur)
		if len(ur.Data.Permissions) != 1 || ur.Data.Permissions[0].Resource != "items" {
			t.Fatalf("role permissions wiped on partial update: %+v", ur.Data.Permissions)
		}

		// Company: update name only -> keep NPWP/address/phone/email.
		compFull := doJSON(t, env.router, "PUT", "/api/company", map[string]any{
			"name": "Sirkula Awal", "legalName": "PT Sirkula Awal", "npwp": "01.234.567.8-901.000", "address": "Jl. Sudirman", "phone": "021-555", "email": "hi@sirkula.local",
		}, adminCookie, nil)
		if compFull.Code != http.StatusOK {
			t.Fatalf("set full company failed: %d %s", compFull.Code, compFull.Body.String())
		}
		compPart := doJSON(t, env.router, "PUT", "/api/company", map[string]any{
			"name": "Sirkula Baru",
		}, adminCookie, nil)
		if compPart.Code != http.StatusOK {
			t.Fatalf("partial company update failed: %d %s", compPart.Code, compPart.Body.String())
		}
		var cp struct {
			Data system.Company `json:"data"`
		}
		_ = json.Unmarshal(compPart.Body.Bytes(), &cp)
		if cp.Data.NPWP == nil || *cp.Data.NPWP != "01.234.567.8-901.000" ||
			cp.Data.Address == nil || *cp.Data.Address != "Jl. Sudirman" ||
			cp.Data.Phone == nil || *cp.Data.Phone != "021-555" ||
			cp.Data.Email == nil || *cp.Data.Email != "hi@sirkula.local" {
			t.Fatalf("company partial update wiped omitted fields: %+v", cp.Data)
		}

		// Document: omit notes -> keep existing notes; stale version -> 409.
		dRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
			"docType": "DOC_TEST", "branchId": "branch-jkt", "docDate": "2026-12-20", "postingDate": "2026-12-20", "totalAmount": "100000.00", "notes": "Catatan Penting",
		}, aktJktCookie, nil)
		var dr struct {
			Data system.DocRecord `json:"data"`
		}
		_ = json.Unmarshal(dRec.Body.Bytes(), &dr)
		dUpd := doJSON(t, env.router, "PUT", "/api/documents/"+dr.Data.ID, map[string]any{
			"version": dr.Data.Version, "totalAmount": "120000.00",
		}, aktJktCookie, nil)
		if dUpd.Code != http.StatusOK {
			t.Fatalf("partial doc update failed: %d %s", dUpd.Code, dUpd.Body.String())
		}
		var du struct {
			Data system.DocRecord `json:"data"`
		}
		_ = json.Unmarshal(dUpd.Body.Bytes(), &du)
		if du.Data.Notes == nil || *du.Data.Notes != "Catatan Penting" {
			t.Fatalf("document notes wiped on partial update: %v", du.Data.Notes)
		}
		if r := doJSON(t, env.router, "PUT", "/api/documents/"+dr.Data.ID, map[string]any{
			"version": dr.Data.Version, "totalAmount": "130000.00",
		}, aktJktCookie, nil); r.Code != http.StatusConflict {
			t.Fatalf("stale version PUT /documents/:id expected 409, got %d", r.Code)
		}
	})

	// REV2-A7: Trusted proxy accepts X-Forwarded-For ONLY from trusted CIDR.
	t.Run("REV2-A7_TrustedProxyCIDR", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"email":"unknown@sirkula.local","password":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "203.0.113.55")
		req.RemoteAddr = "192.0.2.10:12345" // inside trusted 192.0.2.0/24
		rec := doRawRequest(t, env.router, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
		var ip string
		if err := appPool.QueryRow(ctx, `SELECT coalesce(ip,'') FROM audit_log WHERE actor_email = 'unknown@sirkula.local' ORDER BY at DESC LIMIT 1`).Scan(&ip); err != nil {
			t.Fatalf("query audit ip: %v", err)
		}
		if ip != "203.0.113.55" {
			t.Fatalf("expected forwarded client IP 203.0.113.55 from trusted proxy, got %q", ip)
		}
	})

	// REV2-A8: UpsertNumbering stores previous row in audit_log.before.
	t.Run("REV2-A8_NumberingAuditBefore", func(t *testing.T) {
		first := doJSON(t, env.router, "PUT", "/api/numbering", map[string]any{
			"docType": "DOC_TEST", "branchId": "branch-jkt", "period": "2612", "prefix": "DOC", "padding": 5, "format": "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}",
		}, adminCookie, nil)
		if first.Code != http.StatusOK {
			t.Fatalf("first upsert numbering failed: %d %s", first.Code, first.Body.String())
		}
		var beforeJSON string
		if err := appPool.QueryRow(ctx, `SELECT coalesce(before::text,'') FROM audit_log WHERE action = 'numbering_upsert' ORDER BY at DESC LIMIT 1`).Scan(&beforeJSON); err != nil {
			t.Fatalf("query numbering audit: %v", err)
		}
		var before struct {
			Padding int `json:"padding"`
		}
		if err := json.Unmarshal([]byte(beforeJSON), &before); err != nil || before.Padding != 4 {
			t.Fatalf("expected previous counter padding=4 in audit before, got %q (err=%v)", beforeJSON, err)
		}
	})

	// REV2-A9: Branch CSV export includes branch documents.
	t.Run("REV2-A9_BranchExportIncludesDocuments", func(t *testing.T) {
		dRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
			"docType": "DOC_EXP", "branchId": "branch-jkt", "docDate": "2026-12-21", "postingDate": "2026-12-21", "totalAmount": "456000.00", "notes": "Ekspor Cabang",
		}, aktJktCookie, nil)
		if dRec.Code != http.StatusCreated {
			t.Fatalf("create export doc failed: %d %s", dRec.Code, dRec.Body.String())
		}
		exp := doJSON(t, env.router, "GET", "/api/branches/branch-jkt/export", nil, adminCookie, nil)
		if exp.Code != http.StatusOK {
			t.Fatalf("branch export failed: %d %s", exp.Code, exp.Body.String())
		}
		rows, err := csv.NewReader(strings.NewReader(exp.Body.String())).ReadAll()
		if err != nil {
			t.Fatalf("parse branch csv: %v", err)
		}
		if len(rows) < 3 {
			t.Fatalf("expected header + branch row + document row(s), got %d rows", len(rows))
		}
		if !strings.Contains(exp.Body.String(), "DOC_EXP") {
			t.Fatalf("expected branch export CSV to include DOC_EXP document, got:\n%s", exp.Body.String())
		}
	})

	// REV2-A10: Cross-branch coverage for submit/approve/reject/PUT/GET list/audit/audit export, plus reject, logout, expired session, INV-T12.
	t.Run("REV2-A10_CompleteSecurityCoverage", func(t *testing.T) {
		// Create SBY doc and submit it as admin.
		sbyRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
			"docType": "DOC_TEST", "branchId": "branch-sby", "docDate": "2026-12-20", "postingDate": "2026-12-20", "totalAmount": "999000.00", "notes": "SBY Only",
		}, adminCookie, nil)
		var sr struct {
			Data system.DocRecord `json:"data"`
		}
		_ = json.Unmarshal(sbyRec.Body.Bytes(), &sr)

		// Cross-branch PUT, submit, approve, reject all 403 for JKT akuntan.
		if r := doJSON(t, env.router, "PUT", "/api/documents/"+sr.Data.ID, map[string]any{"version": sr.Data.Version, "totalAmount": "1.00"}, aktJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("cross-branch PUT doc expected 403, got %d", r.Code)
		}
		if r := doJSON(t, env.router, "POST", "/api/documents/"+sr.Data.ID+"/submit", map[string]any{"version": sr.Data.Version}, aktJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("cross-branch submit expected 403, got %d", r.Code)
		}
		if r := doJSON(t, env.router, "POST", "/api/documents/"+sr.Data.ID+"/approve", map[string]any{"version": sr.Data.Version}, aktJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("cross-branch approve expected 403, got %d", r.Code)
		}
		if r := doJSON(t, env.router, "POST", "/api/documents/"+sr.Data.ID+"/reject", map[string]any{"version": sr.Data.Version, "reason": "no"}, aktJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("cross-branch reject expected 403, got %d", r.Code)
		}

		// GET /api/documents without branchId filter must NOT leak SBY doc to JKT user.
		listRec := doJSON(t, env.router, "GET", "/api/documents", nil, aktJktCookie, nil)
		if listRec.Code != http.StatusOK || strings.Contains(listRec.Body.String(), sr.Data.ID) {
			t.Fatalf("GET /api/documents leaked SBY doc to JKT user: %d %s", listRec.Code, listRec.Body.String())
		}

		// GET /api/audit & /api/audit/export must NOT leak SBY rows to JKT-only auditor.
		audList := doJSON(t, env.router, "GET", "/api/audit", nil, audJktCookie, nil)
		if audList.Code != http.StatusOK || strings.Contains(audList.Body.String(), sr.Data.ID) {
			t.Fatalf("GET /api/audit leaked SBY doc audit to JKT auditor: %d %s", audList.Code, audList.Body.String())
		}
		audExp := doJSON(t, env.router, "GET", "/api/audit/export", nil, audJktCookie, nil)
		if audExp.Code != http.StatusOK || strings.Contains(audExp.Body.String(), sr.Data.ID) {
			t.Fatalf("GET /api/audit/export leaked SBY doc audit to JKT auditor: %d", audExp.Code)
		}
		if r := doJSON(t, env.router, "GET", "/api/audit/export?branchId=branch-sby", nil, audJktCookie, nil); r.Code != http.StatusForbidden {
			t.Fatalf("GET /api/audit/export?branchId=branch-sby expected 403, got %d", r.Code)
		}

		// Submit + reject workflow on JKT doc.
		jktRec := doJSON(t, env.router, "POST", "/api/documents", map[string]any{
			"docType": "DOC_TEST", "branchId": "branch-jkt", "docDate": "2026-12-20", "postingDate": "2026-12-20", "totalAmount": "50000.00",
		}, aktJktCookie, nil)
		var jr struct {
			Data system.DocRecord `json:"data"`
		}
		_ = json.Unmarshal(jktRec.Body.Bytes(), &jr)
		subRec := doJSON(t, env.router, "POST", "/api/documents/"+jr.Data.ID+"/submit", map[string]any{"version": jr.Data.Version}, aktJktCookie, nil)
		_ = json.Unmarshal(subRec.Body.Bytes(), &jr)
		if r := doJSON(t, env.router, "POST", "/api/documents/"+jr.Data.ID+"/reject", map[string]any{"version": jr.Data.Version, "reason": ""}, adminCookie, nil); r.Code != http.StatusBadRequest {
			t.Fatalf("reject without reason expected 400, got %d", r.Code)
		}
		rejRec := doJSON(t, env.router, "POST", "/api/documents/"+jr.Data.ID+"/reject", map[string]any{"version": jr.Data.Version, "reason": "Perlu koreksi"}, adminCookie, nil)
		if rejRec.Code != http.StatusOK || !strings.Contains(rejRec.Body.String(), `"status":"draft"`) {
			t.Fatalf("reject failed: %d %s", rejRec.Code, rejRec.Body.String())
		}

		// Logout revokes session.
		_, tempCookie := login(t, env.router, "akt-jkt@sirkula.local", "AktJkt123!")
		if r := doJSON(t, env.router, "POST", "/api/auth/logout", nil, tempCookie, nil); r.Code != http.StatusOK {
			t.Fatalf("logout failed: %d", r.Code)
		}
		if r := doJSON(t, env.router, "GET", "/api/auth/me", nil, tempCookie, nil); r.Code != http.StatusUnauthorized {
			t.Fatalf("logged-out cookie expected 401, got %d", r.Code)
		}

		// Expired session rejected with 401.
		_, expCookie := login(t, env.router, "akt-jkt@sirkula.local", "AktJkt123!")
		if _, err := migPool.Exec(ctx, `UPDATE session SET expires_at = now() - interval '1 minute' WHERE user_id = $1 AND revoked_at IS NULL`, aktJktID); err != nil {
			t.Fatalf("expire session: %v", err)
		}
		if r := doJSON(t, env.router, "GET", "/api/auth/me", nil, expCookie, nil); r.Code != http.StatusUnauthorized {
			t.Fatalf("expired cookie expected 401, got %d", r.Code)
		}

		// Strengthened INV-T12 green on all docs and ledger events.
		report, err := system.RunCoreInvariants(ctx, appPool)
		if err != nil || !report.OK {
			t.Fatalf("invariants failed: err=%v report=%+v", err, report)
		}
	})
}

func doRawRequest(t *testing.T, router http.Handler, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}
