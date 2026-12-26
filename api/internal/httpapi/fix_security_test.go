package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
	"sirkula/api/internal/httpapi"
	"sirkula/api/internal/system"
)

// Regression tests for the verified access-control holes.
func TestFixSecurity(t *testing.T) {
	env := setupEnterpriseEnv(t, "fixsec", 54382)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	ctx := context.Background()
	mig, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(mig.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := mig.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("exec %s: %v", sql, err)
		}
	}

	userIDs := map[string]string{}
	mk := func(name, role string, branches ...string) *http.Cookie {
		t.Helper()
		email := name + "@x.local"
		d := testPostCreated(t, env, "/api/users", map[string]any{
			"name": name, "email": email, "password": "PassWord123!x", "roleIds": []string{role}, "branchIds": branches, "reason": "uji",
		}, admin)
		userIDs[name] = d["id"].(string)
		return loginCookie(t, env.router, email, "PassWord123!x")
	}
	fin := mk("fin", "role-finance", "branch-jkt")
	finSby := mk("finsby", "role-finance", "branch-sby")
	akSby := mk("aksby", "role-akuntan", "branch-sby")
	kas := mk("kas", "role-kasir", "branch-jkt")
	gud := mk("gud", "role-gudang", "branch-jkt")
	aud := mk("aud", "role-auditor", "branch-jkt")
	sales := mk("sales", "role-sales", "branch-jkt")
	sysadm := mk("sysadm", "role-admin_sistem", "branch-jkt", "branch-sby")
	sysadmJkt := mk("sysjkt", "role-admin_sistem", "branch-jkt")
	mk("own", "role-pemilik", "branch-jkt")

	vendor := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PEM-X", "name": "Vendor X", "isSupplier": true}, admin)["id"].(string)
	pay := testPostCreated(t, env, "/api/payments", map[string]any{"branchId": "branch-jkt", "docDate": "2026-12-08", "postingDate": "2026-12-08", "vendorId": vendor,
		"kind": "advance", "bankAccountId": "bank-JKT-bank", "amount": "5000000"}, fin)["id"].(string)
	exec(`INSERT INTO audit_log (id, actor_id, action, entity, entity_id, branch_id, after)
		VALUES ('aud-fixsec', $1, 'payment_post', 'payment', $2, 'branch-jkt', '{"amount":"5000000"}')`, userIDs["fin"], pay)

	want := func(t *testing.T, code int, method, path string, body any, c *http.Cookie, headers ...map[string]string) string {
		t.Helper()
		var h map[string]string
		if len(headers) > 0 {
			h = headers[0]
		}
		r := doCoreReq(t, env.router, method, path, body, c, h)
		if r.Code != code {
			t.Errorf("%s %s: want %d got %d: %s", method, path, code, r.Code, r.Body.String())
		}
		return r.Body.String()
	}

	t.Run("comments", func(t *testing.T) {
		q := "/api/comments?entity=payment&entityId=" + pay
		body := map[string]any{"entity": "payment", "entityId": pay, "body": "catatan"}
		want(t, 403, "GET", q, nil, kas)
		want(t, 403, "POST", "/api/comments", body, kas)
		want(t, 403, "GET", q, nil, finSby)
		want(t, 403, "POST", "/api/comments", body, finSby)
		want(t, 400, "GET", "/api/comments?entity=nope&entityId=1", nil, fin)
		want(t, 201, "POST", "/api/comments", body, fin)
		if s := want(t, 200, "GET", q, nil, fin); !strings.Contains(s, "catatan") || strings.Contains(s, `"after"`) {
			t.Errorf("timeline for finance: comment missing or audit values leaked: %s", s)
		}
		if s := want(t, 200, "GET", q, nil, aud); !strings.Contains(s, `"after"`) {
			t.Errorf("auditor must still see audit values: %s", s)
		}
	})

	upload := func(t *testing.T, c *http.Cookie, entity, id, branch string) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("entity", entity)
		_ = w.WriteField("entityId", id)
		_ = w.WriteField("branchId", branch)
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="bukti.pdf"`)
		h.Set("Content-Type", "application/pdf")
		f, _ := w.CreatePart(h)
		_, _ = f.Write([]byte("%PDF-1.4 secret"))
		_ = w.Close()
		req := httptest.NewRequest("POST", "/api/attachments", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		env.router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("attachments", func(t *testing.T) {
		att := mustDataMap(t, upload(t, fin, "payment", pay, ""), 201)
		if att["branchId"] != "branch-jkt" {
			t.Errorf("upload must inherit parent branch, got %v", att["branchId"])
		}
		id := att["id"].(string)
		list := "/api/attachments?entity=payment&entityId=" + pay
		for name, c := range map[string]*http.Cookie{"kasir": kas, "other branch": finSby} {
			want(t, 403, "GET", list, nil, c)
			want(t, 403, "GET", "/api/attachments/"+id+"/download", nil, c)
			want(t, 403, "DELETE", "/api/attachments/"+id, map[string]string{"reason": "x"}, c)
			if r := upload(t, c, "payment", pay, ""); r.Code != 403 {
				t.Errorf("%s upload: %d %s", name, r.Code, r.Body.String())
			}
		}
		// Read-only role: may read, may not change.
		want(t, 200, "GET", list, nil, aud)
		want(t, 403, "DELETE", "/api/attachments/"+id, map[string]string{"reason": "x"}, aud)
		if r := upload(t, fin, "nope", "1", ""); r.Code != 400 {
			t.Errorf("unknown entity: %d %s", r.Code, r.Body.String())
		}
		if r := upload(t, fin, "payment", "missing", ""); r.Code != 404 {
			t.Errorf("unknown parent: %d %s", r.Code, r.Body.String())
		}
		want(t, 200, "GET", "/api/attachments/"+id+"/download", nil, fin)
	})

	t.Run("history", func(t *testing.T) {
		want(t, 403, "GET", "/api/history/payment/"+pay, nil, kas)
		want(t, 403, "GET", "/api/history/payment/"+pay, nil, finSby)
		want(t, 403, "GET", "/api/history/app_user/"+userIDs["fin"], nil, kas)
		want(t, 400, "GET", "/api/history/nope/1", nil, fin)
		s := want(t, 200, "GET", "/api/history/payment/"+pay, nil, fin)
		if !strings.Contains(s, `"action"`) || strings.Contains(s, `"after":{`) {
			t.Errorf("finance history must list actions without stored values: %s", s)
		}
		if s := want(t, 200, "GET", "/api/history/app_user/"+userIDs["fin"], nil, aud); !strings.Contains(s, `"after":{`) {
			t.Errorf("auditor history must keep values: %s", s)
		}
	})

	t.Run("tax branch scope", func(t *testing.T) {
		exec(`INSERT INTO tax_withholding_slip (id, party_id, branch_id, slip_number, slip_date, base_amount, tax_amount, withholding_type_id, created_by)
			SELECT 'slip-jkt', $1, 'branch-jkt', 'SLIP-JKT', '2026-12-05', 1000, 20, (SELECT id FROM withholding_tax LIMIT 1), $2`, vendor, userIDs["fin"])
		cust := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PEL-T", "name": "Pelanggan T", "isCustomer": true}, admin)["id"].(string)
		exec(`INSERT INTO sales_invoice (id, doc_number, branch_id, customer_id, doc_date, posting_date, due_date, status, subtotal, tax_total, grand_total, created_by)
			VALUES ('si-jkt', 'SI-JKT-SECRET', 'branch-jkt', $1, '2026-12-05', '2026-12-05', '2026-12-05', 'posted', 1000, 110, 1110, $2)`, cust, userIDs["fin"])
		for _, path := range []string{"/api/tax/efaktur?period=2026-12", "/api/tax/unification?period=2026-12", "/api/tax/unification/export?period=2026-12"} {
			if s := want(t, 200, "GET", path, nil, akSby); strings.Contains(s, "JKT") {
				t.Errorf("%s leaks another branch: %s", path, s)
			}
		}
		if s := want(t, 200, "GET", "/api/tax/efaktur?period=2026-12", nil, fin); !strings.Contains(s, "SI-JKT-SECRET") {
			t.Errorf("own branch must still be listed: %s", s)
		}
		if s := want(t, 200, "GET", "/api/tax/ppn-summary?period=2026-12", nil, akSby); !strings.Contains(s, `"outputVat":"0.00"`) {
			t.Errorf("ppn summary leaks another branch: %s", s)
		}
		if s := want(t, 200, "POST", "/api/tax/coretax/export", map[string]any{"period": "2026-12"}, akSby); strings.Contains(s, "SI-JKT-SECRET") {
			t.Errorf("coretax export leaks another branch: %s", s)
		}
		want(t, 403, "POST", "/api/tax/efaktur/si-jkt/status", map[string]any{"status": "batal", "reason": "x"}, akSby)
	})

	t.Run("related entries", func(t *testing.T) {
		exec(`INSERT INTO sales_order (id, doc_number, branch_id, customer_id, doc_date, status, owner_id, created_by)
			SELECT 'so-fin', 'SO-SECRET-1', 'branch-jkt', id, '2026-12-05', 'draft', $1, $1 FROM party WHERE code = 'PEL-T'`, userIDs["fin"])
		for _, src := range []string{"payroll_run", "journal_draft"} {
			id, number := "je-"+src, "JE-SECRET-"+src
			exec(`INSERT INTO journal_entry (id, number, posting_date, period_id, source_type, source_id, created_by)
				SELECT $1, $2, '2026-12-05', id, $3, $1, $4 FROM accounting_period LIMIT 1`, id, number, src, userIDs["fin"])
			// Both lines in one statement: a deferred trigger requires a balanced entry.
			exec(`INSERT INTO journal_line (id, entry_id, line_no, account_id, branch_id, debit, credit)
				SELECT v.id, $1, v.n, a.id, 'branch-jkt', v.d, v.c
				FROM (VALUES ($1 || '-1', 1, 1, 0), ($1 || '-2', 2, 0, 1)) v(id, n, d, c),
				     (SELECT id FROM account WHERE NOT is_group LIMIT 1) a`, id)
		}
		find := func(c *http.Cookie, q string) string {
			return want(t, 200, "GET", "/api/search/related-entries?q="+q, nil, c)
		}
		if s := find(kas, "SECRET"); strings.Contains(s, "SO-SECRET") || strings.Contains(s, "JE-SECRET") {
			t.Errorf("kasir sees documents without permission: %s", s)
		}
		if s := find(sales, "SO-SECRET"); strings.Contains(s, `"number":"SO-SECRET-1"`) {
			t.Errorf("sales sees another owner's order: %s", s)
		}
		if s := find(finSby, "SECRET"); strings.Contains(s, "branch-jkt") {
			t.Errorf("other branch leaked: %s", s)
		}
		if s := find(fin, "SO-SECRET"); !strings.Contains(s, `"number":"SO-SECRET-1"`) {
			t.Errorf("finance must find the order: %s", s)
		}
		// akuntan: accounting + hr_payroll:view; gudang: neither.
		s := find(admin, "JE-SECRET")
		if !strings.Contains(s, "JE-SECRET-payroll_run") || !strings.Contains(s, "JE-SECRET-journal_draft") {
			t.Errorf("admin (with akuntan) must see both journals: %s", s)
		}
		if s := find(aud, "JE-SECRET"); strings.Contains(s, "JE-SECRET-payroll_run") || !strings.Contains(s, "JE-SECRET-journal_draft") {
			t.Errorf("auditor has accounting but not hr_payroll: %s", s)
		}
		if s := find(gud, "JE-SECRET"); strings.Contains(s, `"number":"JE-SECRET`) {
			t.Errorf("gudang must see no journals: %s", s)
		}
		want(t, 403, "GET", "/api/comments?entity=journal_entry&entityId=je-payroll_run", nil, aud)
	})

	t.Run("assignments", func(t *testing.T) {
		a := testPostCreated(t, env, "/api/assignments", map[string]any{"entity": "payment", "entityId": pay, "branchId": "branch-jkt", "assigneeId": userIDs["fin"]}, admin)["id"].(string)
		body := map[string]any{"status": "done"}
		want(t, 403, "PUT", "/api/assignments/"+a, body, kas)
		want(t, 403, "PUT", "/api/assignments/"+a, body, finSby)
		want(t, 200, "PUT", "/api/assignments/"+a, body, fin)
		want(t, 200, "PUT", "/api/assignments/"+a, body, admin)
	})

	t.Run("email", func(t *testing.T) {
		send := func(entity, id string) map[string]any {
			return map[string]any{"entity": entity, "entityId": id, "to": []string{"a@contoh.id"}}
		}
		want(t, 403, "POST", "/api/email/send-document", send("sales_invoice", "si-jkt"), gud)
		want(t, 403, "POST", "/api/email/send-document", send("sales_order", "so-fin"), sales)
		want(t, 200, "POST", "/api/email/send-document", send("sales_order", "so-fin"), fin)
	})

	t.Run("admin escalation", func(t *testing.T) {
		reset := map[string]any{"newPassword": "BaruSekali123!", "reason": "uji"}
		access := func(body map[string]any) map[string]any { body["reason"] = "uji"; return body }
		// A plain admin_sistem cannot take over or mint the owner.
		want(t, 403, "POST", "/api/users/"+userIDs["own"]+"/reset-password", reset, sysadm)
		want(t, 403, "PUT", "/api/users/"+userIDs["own"]+"/access", access(map[string]any{"active": false}), sysadm)
		want(t, 403, "PUT", "/api/users/"+userIDs["kas"]+"/access", access(map[string]any{"roleIds": []string{"role-pemilik"}}), sysadm)
		want(t, 403, "POST", "/api/users", map[string]any{"name": "o2", "email": "o2@x.local", "password": "PassWord123!x", "roleIds": []string{"role-pemilik"}, "branchIds": []string{"branch-jkt"}}, sysadm)
		want(t, 403, "PUT", "/api/roles/role-pemilik", map[string]any{"name": "Pemilik", "reason": "uji"}, sysadm)
		// Branches beyond the admin's own.
		want(t, 403, "POST", "/api/users/"+userIDs["finsby"]+"/reset-password", reset, sysadmJkt)
		want(t, 403, "PUT", "/api/users/"+userIDs["finsby"]+"/access", access(map[string]any{"roleIds": []string{"role-akuntan"}}), sysadmJkt)
		// Own roles, directly or through a held role.
		want(t, 403, "PUT", "/api/users/"+userIDs["sysadm"]+"/access", access(map[string]any{"roleIds": []string{"role-admin_sistem", "role-finance"}}), sysadm)
		want(t, 403, "PUT", "/api/roles/role-admin_sistem", map[string]any{"reason": "uji",
			"permissions": []map[string]string{{"resource": "invoices_payments", "action": "post"}}}, sysadm)
		// Ordinary administration still works.
		want(t, 200, "POST", "/api/users/"+userIDs["kas"]+"/reset-password", reset, sysadm)
		// KEPUTUSAN #3: only pemilik may grant finance/akuntan roles.
		want(t, 403, "PUT", "/api/users/"+userIDs["gud"]+"/access", access(map[string]any{"roleIds": []string{"role-gudang", "role-finance"}}), sysadm)
		want(t, 403, "POST", "/api/users", map[string]any{"name": "f2", "email": "f2@x.local", "password": "PassWord123!x", "roleIds": []string{"role-finance"}, "branchIds": []string{"branch-jkt"}}, sysadm)
		want(t, 200, "PUT", "/api/users/"+userIDs["gud"]+"/access", access(map[string]any{"roleIds": []string{"role-gudang", "role-finance"}}), admin)
		want(t, 201, "POST", "/api/users", map[string]any{"name": "f2", "email": "f2@x.local", "password": "PassWord123!x", "roleIds": []string{"role-finance"}, "branchIds": []string{"branch-jkt"}}, admin)
		want(t, 200, "POST", "/api/users/"+userIDs["own"]+"/reset-password", reset, admin)
	})

	t.Run("origin", func(t *testing.T) {
		login, _ := json.Marshal(map[string]string{"email": env.adminEmail, "password": env.adminPass})
		post := func(path string, headers map[string]string, c *http.Cookie) int {
			req := httptest.NewRequest("POST", path, bytes.NewReader(login))
			req.Host = "127.0.0.1:4600"
			req.Header.Set("Content-Type", "application/json")
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			if c != nil {
				req.AddCookie(c)
			}
			rec := httptest.NewRecorder()
			env.router.ServeHTTP(rec, req)
			return rec.Code
		}
		for _, h := range []map[string]string{{"Origin": "https://evil.example"}, {"Origin": "null"}, {"Referer": "https://evil.example/x"}} {
			if code := post("/api/notifications/read-all", h, sales); code != 403 {
				t.Errorf("%v: want 403 got %d", h, code)
			}
			if code := post("/api/auth/login", h, nil); code != 403 {
				t.Errorf("login %v: want 403 got %d", h, code)
			}
		}
		for _, h := range []map[string]string{{}, {"Origin": "http://127.0.0.1:4600"}} {
			if code := post("/api/notifications/read-all", h, sales); code != 200 {
				t.Errorf("%v: want 200 got %d", h, code)
			}
		}
		// A bearer request carries no cookie credential and is judged by its token.
		if code := post("/api/notifications/read-all", map[string]string{"Origin": "https://evil.example", "Authorization": "Bearer bad"}, nil); code != 401 {
			t.Errorf("bearer: want 401 got %d", code)
		}
		// The configured web origin, as forwarded by the Next.js proxy, stays allowed.
		pool, err := db.OpenPool(ctx, env.appConn)
		if err != nil {
			t.Fatalf("open pool: %v", err)
		}
		defer pool.Close()
		authSvc := auth.NewService(pool, time.Hour)
		configured := httpapi.NewRouter(&config.Config{Env: "test", TrustedOrigins: []string{"http://127.0.0.1:4500/"}},
			pool, authSvc, system.NewService(pool, authSvc, t.TempDir(), ""), nil)
		proxied := httptest.NewRequest("POST", "/api/auth/login", bytes.NewReader(login))
		proxied.Header.Set("Content-Type", "application/json")
		proxied.Header.Set("Origin", "http://127.0.0.1:4500")
		out := httptest.NewRecorder()
		configured.ServeHTTP(out, proxied)
		if out.Code != 200 {
			t.Errorf("trusted origin: want 200 got %d: %s", out.Code, out.Body.String())
		}

		req := httptest.NewRequest("GET", "/api/auth/me", nil)
		req.Header.Set("Origin", "https://evil.example")
		req.AddCookie(sales)
		rec := httptest.NewRecorder()
		env.router.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("GET must not be blocked: %d", rec.Code)
		}
	})
}
