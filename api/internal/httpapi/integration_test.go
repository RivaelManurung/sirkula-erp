package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sirkula/api/internal/shared"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/db"
	"sirkula/api/internal/integration"
)

func TestIntegrationPlatform(t *testing.T) {
	env := setupEnterpriseEnv(t, "platform", 54363)
	ctx := context.Background()
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	sqlConn, err := pgx.Connect(ctx, env.migConn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = sqlConn.Close(context.Background()) })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := sqlConn.Exec(ctx, q, args...); err != nil {
			t.Fatalf("sql: %v", err)
		}
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := sqlConn.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("sql count: %v", err)
		}
		return n
	}

	list := func(path string, c *http.Cookie) []map[string]any {
		t.Helper()
		rec := testExpect(t, env, http.MethodGet, path, nil, c, http.StatusOK)
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		return out.Data
	}
	branches := list("/api/branches", admin)
	if len(branches) < 2 {
		t.Fatalf("need two branches")
	}
	branchA, branchB := branches[0]["id"].(string), branches[1]["id"].(string)
	uom := list("/api/uoms", admin)[0]["id"].(string)

	user := func(name, role string, br ...string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "PassAman123!", []string{role}, br)
	}
	seller := user("mgr-f6", "role-manajer_penjualan", branchA)
	buyer := user("beli-f6", "role-pembelian", branchA)

	define := func(body map[string]any) string {
		t.Helper()
		return testField(t, testPostCreated(t, env, "/api/custom-fields", body, admin), "id")
	}
	newItem := func(sku string, custom map[string]any, want int) *httptest.ResponseRecorder {
		t.Helper()
		body := map[string]any{"sku": sku, "name": "Barang " + sku, "itemType": "stock", "baseUomId": uom, "active": true}
		if custom != nil {
			body["custom"] = custom
		}
		return testExpect(t, env, http.MethodPost, "/api/items", body, admin, want)
	}
	values := func(entity, id string, c *http.Cookie) map[string]any {
		t.Helper()
		data := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/custom-values/"+entity+"/"+id, nil, c, nil), http.StatusOK)
		return data["custom"].(map[string]any)
	}
	setValues := func(entity, id string, custom map[string]any, c *http.Cookie, want int) string {
		t.Helper()
		return testExpect(t, env, http.MethodPut, "/api/custom-values/"+entity+"/"+id, map[string]any{"custom": custom}, c, want).Body.String()
	}

	var bpomDef, itemID string

	t.Run("AC20_required_field", func(t *testing.T) {
		bpomDef = define(map[string]any{"entity": "item", "key": "no_bpom", "label": "No. BPOM", "type": "text", "required": true, "showInList": true})
		defs := list("/api/custom-fields?entity=item", admin)
		if len(defs) != 1 || defs[0]["label"] != "No. BPOM" || defs[0]["showInList"] != true {
			t.Fatalf("definitions: %+v", defs)
		}
		newItem("CF-1", nil, http.StatusBadRequest)
		newItem("CF-1", map[string]any{"no_bpom": "  "}, http.StatusBadRequest)
		if n := count(`SELECT count(*) FROM item WHERE sku = 'CF-1'`); n != 0 {
			t.Fatalf("rejected item was saved")
		}
		itemID = testField(t, mustDataMap(t, newItem("CF-1", map[string]any{"no_bpom": "MD-123"}, http.StatusCreated), http.StatusCreated), "id")
		if got := values("item", itemID, admin); got["no_bpom"] != "MD-123" {
			t.Fatalf("values: %+v", got)
		}
		// Required applies again on re-save of older data.
		exec(`UPDATE item SET custom = '{}' WHERE id = $1`, itemID)
		testExpect(t, env, http.MethodPut, "/api/items/"+itemID, map[string]any{"name": "Ganti"}, admin, http.StatusBadRequest)
		testExpect(t, env, http.MethodPut, "/api/items/"+itemID, map[string]any{"name": "Ganti", "custom": map[string]any{"no_bpom": "MD-123"}}, admin, http.StatusOK)
		csv := testExpect(t, env, http.MethodGet, "/api/custom-export/item", nil, admin, http.StatusOK).Body.String()
		if !strings.Contains(csv, "No. BPOM") || !strings.Contains(csv, "MD-123") {
			t.Fatalf("export: %s", csv)
		}
		one := testExpect(t, env, http.MethodGet, "/api/custom-values/item/"+itemID+"/export", nil, admin, http.StatusOK).Body.String()
		if !strings.Contains(one, "MD-123") {
			t.Fatalf("single export: %s", one)
		}
		bulk := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/custom-values/item?ids="+itemID, nil, admin, nil), http.StatusOK)
		if _, ok := bulk[itemID]; !ok {
			t.Fatalf("bulk: %+v", bulk)
		}
	})

	t.Run("AC21_invalid_values_rejected", func(t *testing.T) {
		define(map[string]any{"entity": "item", "key": "golongan", "label": "Golongan", "type": "select", "options": []string{"A", "B"}})
		define(map[string]any{"entity": "item", "key": "isi", "label": "Isi", "type": "number"})
		define(map[string]any{"entity": "item", "key": "halal", "label": "Halal", "type": "boolean"})
		define(map[string]any{"entity": "item", "key": "daftar", "label": "Tanggal daftar", "type": "date"})
		define(map[string]any{"entity": "item", "key": "tanda", "label": "Tanda", "type": "multiselect", "options": []string{"x", "y"}})
		for _, bad := range []map[string]any{
			{"tak_dikenal": "1"}, {"golongan": "C"}, {"isi": "abc"}, {"isi": true}, {"halal": "ya"},
			{"daftar": "31-12-2026"}, {"tanda": []string{"z"}}, {"tanda": "x"}, {"no_bpom": 5}, {"no_bpom": nil},
		} {
			setValues("item", itemID, bad, admin, http.StatusBadRequest)
			testExpect(t, env, http.MethodPut, "/api/items/"+itemID, map[string]any{"name": "Tidak boleh", "custom": bad}, admin, http.StatusBadRequest)
		}
		if got := values("item", itemID, admin); len(got) != 1 || got["no_bpom"] != "MD-123" {
			t.Fatalf("data changed: %+v", got)
		}
		if n := count(`SELECT count(*) FROM item WHERE id = $1 AND name = 'Tidak boleh'`, itemID); n != 0 {
			t.Fatalf("core data changed by rejected request")
		}
		setValues("item", itemID, map[string]any{"golongan": "A", "isi": 12.5, "halal": false, "daftar": "2026-12-01", "tanda": []string{"x", "y"}}, admin, http.StatusOK)
		if got := values("item", itemID, admin); got["isi"] != "12.5" || got["halal"] != false {
			t.Fatalf("normalized: %+v", got)
		}
	})

	t.Run("AC22_label_change_keeps_key", func(t *testing.T) {
		d := mustDataMap(t, doCoreReq(t, env.router, http.MethodPut, "/api/custom-fields/"+bpomDef, map[string]any{"label": "Nomor izin edar"}, admin, nil), http.StatusOK)
		if d["key"] != "no_bpom" || d["label"] != "Nomor izin edar" {
			t.Fatalf("definition: %+v", d)
		}
		testExpect(t, env, http.MethodPut, "/api/custom-fields/"+bpomDef, map[string]any{"key": "lain"}, admin, http.StatusConflict)
		if got := values("item", itemID, admin); got["no_bpom"] != "MD-123" {
			t.Fatalf("old value: %+v", got)
		}
	})

	t.Run("AC23_deactivate_and_reactivate", func(t *testing.T) {
		testExpect(t, env, http.MethodPut, "/api/custom-fields/"+bpomDef, map[string]any{"active": false}, admin, http.StatusOK)
		if got := values("item", itemID, admin); got["no_bpom"] != nil {
			t.Fatalf("inactive field still shown: %+v", got)
		}
		setValues("item", itemID, map[string]any{"golongan": "B"}, admin, http.StatusOK)
		setValues("item", itemID, map[string]any{"no_bpom": "lain"}, admin, http.StatusBadRequest)
		testExpect(t, env, http.MethodPut, "/api/custom-fields/"+bpomDef, map[string]any{"active": true}, admin, http.StatusOK)
		if got := values("item", itemID, admin); got["no_bpom"] != "MD-123" {
			t.Fatalf("value lost: %+v", got)
		}
		testExpect(t, env, http.MethodDelete, "/api/custom-fields/"+bpomDef, nil, admin, http.StatusNotFound)
		testExpect(t, env, http.MethodPost, "/api/custom-fields", map[string]any{"entity": "item", "key": "no_bpom", "label": "Lagi", "type": "text"}, admin, http.StatusConflict)
	})

	t.Run("AC24_type_locked", func(t *testing.T) {
		testExpect(t, env, http.MethodPut, "/api/custom-fields/"+bpomDef, map[string]any{"type": "number"}, admin, http.StatusConflict)
		if n := count(`SELECT count(*) FROM custom_field_definition WHERE id = $1 AND type = 'text'`, bpomDef); n != 1 {
			t.Fatalf("type changed")
		}
		testExpect(t, env, http.MethodPost, "/api/custom-fields", map[string]any{"entity": "item", "key": "x1", "label": "X", "type": "text"}, seller, http.StatusForbidden)
	})

	party := func(code string, supplier bool, branch string, custom map[string]any, c *http.Cookie) string {
		t.Helper()
		body := map[string]any{"code": code, "name": "Kontak " + code, "isCustomer": !supplier, "isSupplier": supplier, "active": true}
		if branch != "" {
			body["branchId"] = branch
		}
		if custom != nil {
			body["custom"] = custom
		}
		return testField(t, testPostCreated(t, env, "/api/parties", body, c), "id")
	}

	t.Run("AC25_link_targets", func(t *testing.T) {
		define(map[string]any{"entity": "party", "key": "induk", "label": "Kontak induk", "type": "link", "linkEntity": "party"})
		exec(`INSERT INTO party (id, code, name, is_customer, is_supplier, branch_id) VALUES ('pty-b', 'CAB-B', 'Cabang lain', true, false, $1)`, branchB)
		own := party("LNK-A", false, branchA, nil, seller)
		child := party("LNK-C", false, branchA, map[string]any{"induk": own}, seller)
		setValues("party", child, map[string]any{"induk": "pty-tidak-ada"}, seller, http.StatusBadRequest)
		setValues("party", child, map[string]any{"induk": "pty-b"}, seller, http.StatusBadRequest)
		setValues("party", "pty-b", map[string]any{"induk": own}, seller, http.StatusForbidden)
		testExpect(t, env, http.MethodPost, "/api/parties", map[string]any{
			"code": "LNK-X", "name": "X", "isCustomer": true, "branchId": branchA, "custom": map[string]any{"induk": "pty-b"},
		}, seller, http.StatusBadRequest)
		for _, o := range list("/api/custom-links/party", seller) {
			if o["id"] == "pty-b" {
				t.Fatalf("other branch offered as link option")
			}
		}
		if got := values("party", child, seller); got["induk"] != own {
			t.Fatalf("link changed: %+v", got)
		}
	})

	t.Run("AC26_size_limit", func(t *testing.T) {
		define(map[string]any{"entity": "item", "key": "catatan", "label": "Catatan", "type": "textarea"})
		big := strings.Repeat("a", 70_000)
		body := setValues("item", itemID, map[string]any{"catatan": big}, admin, http.StatusBadRequest)
		if !strings.Contains(body, "64 KB") {
			t.Fatalf("message: %s", body)
		}
		rec := newItem("CF-BIG", map[string]any{"no_bpom": "1", "catatan": big}, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), "64 KB") || count(`SELECT count(*) FROM item WHERE sku = 'CF-BIG'`) != 0 {
			t.Fatalf("create: %s", rec.Body.String())
		}
		_, err := sqlConn.Exec(ctx, `UPDATE item SET custom = jsonb_build_object('catatan', repeat('a', 70000)) WHERE id = $1`, itemID)
		if err == nil || !strings.Contains(err.Error(), "item_custom_max_size") {
			t.Fatalf("database CHECK must reject: %v", err)
		}
	})

	t.Run("AC27_posted_locked_master_audited", func(t *testing.T) {
		if n := count(`SELECT count(*) FROM audit_log WHERE action = 'custom_values_update' AND entity = 'item' AND entity_id = $1 AND after->'custom'->>'golongan' = 'B'`, itemID); n != 1 {
			t.Fatalf("master change not audited: %d", n)
		}
		define(map[string]any{"entity": "sales_order", "key": "rute", "label": "Rute kirim", "type": "text", "required": true})
		define(map[string]any{"entity": "purchase_order", "key": "ref", "label": "Referensi", "type": "text"})
		wh := list("/api/warehouses?branchId="+branchA+"&type=regular", admin)[0]["id"].(string)
		cust := party("SO-CUST", false, "", nil, seller)
		vendor := party("PO-VEND", true, "", nil, admin)
		today := shared.TodayDate(shared.DefaultTimezone)
		soBody := map[string]any{
			"branchId": branchA, "customerId": cust, "docDate": today,
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": wh, "uomId": uom, "qty": "1", "unitPrice": "1000.00"}},
		}
		testExpect(t, env, http.MethodPost, "/api/sales-orders", soBody, seller, http.StatusBadRequest)
		soBody["custom"] = map[string]any{"rute": "Utara"}
		so := testField(t, testPostCreated(t, env, "/api/sales-orders", soBody, seller), "id")
		po := testField(t, testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId": branchA, "vendorId": vendor, "warehouseId": wh, "docDate": today, "custom": map[string]any{"ref": "R-1"},
			"lines": []map[string]any{{"itemId": itemID, "uomId": uom, "qty": "1", "unitPrice": "900.00"}},
		}, buyer), "id")
		setValues("sales_order", so, map[string]any{"rute": "Selatan"}, seller, http.StatusOK)

		exec(`UPDATE sales_order SET status = 'posted' WHERE id = $1`, so)
		exec(`UPDATE purchase_order SET status = 'posted' WHERE id = $1`, po)
		setValues("sales_order", so, map[string]any{"rute": "Barat"}, seller, http.StatusConflict)
		setValues("purchase_order", po, map[string]any{"ref": "R-2"}, buyer, http.StatusConflict)
		testExpect(t, env, http.MethodPut, "/api/sales-orders/"+so, map[string]any{"custom": map[string]any{"rute": "Barat"}}, seller, http.StatusConflict)
		if values("sales_order", so, seller)["rute"] != "Selatan" || values("purchase_order", po, buyer)["ref"] != "R-1" {
			t.Fatalf("posted custom values changed")
		}
	})

	owner := user("owner-f6", "role-admin_sistem", branchA)
	bearer := func(token, method, path string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := doCoreReq(t, env.router, method, path, body, nil, map[string]string{"Authorization": "Bearer " + token})
		if rec.Code != want {
			t.Fatalf("bearer %s %s: want %d got %d: %s", method, path, want, rec.Code, rec.Body.String())
		}
		return rec
	}
	newToken := func(scopes, br []string, c *http.Cookie) map[string]any {
		t.Helper()
		return testPostCreated(t, env, "/api/api-tokens", map[string]any{"name": "uji", "scopes": scopes, "branchIds": br}, c)
	}

	t.Run("ADM17_tokens", func(t *testing.T) {
		// Never more than the creator holds.
		for _, body := range []map[string]any{
			{"name": "t", "scopes": []string{"accounting:post"}, "branchIds": []string{branchA}},
			{"name": "t", "scopes": []string{"items:view"}, "branchIds": []string{branchB}},
			{"name": "t", "scopes": []string{"items:view"}, "branchIds": []string{branchA}, "expiresAt": "2020-01-01"},
		} {
			rec := doCoreReq(t, env.router, http.MethodPost, "/api/api-tokens", body, owner, nil)
			if rec.Code != http.StatusForbidden && rec.Code != http.StatusBadRequest {
				t.Fatalf("over-scoped token accepted: %d %s", rec.Code, rec.Body.String())
			}
		}
		created := newToken([]string{"items:view", "contacts:view"}, []string{branchA}, owner)
		raw, id := testField(t, created, "token"), testField(t, created, "id")
		if !strings.HasPrefix(raw, "sk_live_") {
			t.Fatalf("prefix: %s", raw)
		}
		if n := count(`SELECT count(*) FROM api_token WHERE token_hash = $1 OR prefix = $1`, raw); n != 0 {
			t.Fatalf("raw token stored")
		}
		if n := count(`SELECT count(*) FROM audit_log WHERE after::text LIKE '%' || $1 || '%'`, raw); n != 0 {
			t.Fatalf("raw token in audit log")
		}
		if body := testExpect(t, env, http.MethodGet, "/api/api-tokens", nil, admin, http.StatusOK).Body.String(); strings.Contains(body, raw) || strings.Contains(body, "Hash") {
			t.Fatalf("token leaked in list")
		}
		bearer(raw, http.MethodGet, "/api/items", nil, http.StatusOK)
		bearer(raw, http.MethodGet, "/api/custom-values/item/"+itemID, nil, http.StatusOK)
		bearer(raw, http.MethodPost, "/api/items", map[string]any{"sku": "TOK-1"}, http.StatusForbidden)
		bearer(raw, http.MethodGet, "/api/users", nil, http.StatusForbidden)
		bearer(raw, http.MethodGet, "/api/api-tokens", nil, http.StatusForbidden)
		bearer(raw, http.MethodGet, "/api/custom-values/party/pty-b", nil, http.StatusForbidden)
		bearer("sk_live_salah", http.MethodGet, "/api/items", nil, http.StatusUnauthorized)
		// A bad Bearer header never falls back to the cookie.
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/items", nil, admin, map[string]string{"Authorization": "Bearer sk_live_salah"})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("cookie fallback: %d", rec.Code)
		}

		// Write token: same domain functions and validation, but no account management.
		w := testField(t, newToken([]string{"items:view", "items:create", "admin_settings:view", "admin_settings:create"}, []string{branchA}, owner), "token")
		bearer(w, http.MethodPost, "/api/items", map[string]any{"sku": "TOK-2", "name": "Via token", "baseUomId": uom}, http.StatusBadRequest)
		bearer(w, http.MethodPost, "/api/items", map[string]any{"sku": "TOK-2", "name": "Via token", "baseUomId": uom, "custom": map[string]any{"no_bpom": "T"}}, http.StatusCreated)
		bearer(w, http.MethodPost, "/api/users", map[string]any{"name": "x"}, http.StatusForbidden)
		bearer(w, http.MethodPost, "/api/roles", map[string]any{"name": "x"}, http.StatusForbidden)
		bearer(w, http.MethodPost, "/api/api-tokens", map[string]any{"name": "anak"}, http.StatusForbidden)
		bearer(w, http.MethodPost, "/api/webhooks", map[string]any{"name": "x"}, http.StatusForbidden)
		bearer(w, http.MethodPost, "/api/auth/change-password", map[string]any{}, http.StatusForbidden)
		bearer(w, http.MethodPost, "/api/documents/x/approve", map[string]any{}, http.StatusForbidden)

		// Expiry, revocation, and a creator who lost access.
		exec(`UPDATE api_token SET expires_at = now() - interval '1 second' WHERE id = $1`, id)
		bearer(raw, http.MethodGet, "/api/items", nil, http.StatusUnauthorized)
		exec(`UPDATE api_token SET expires_at = NULL WHERE id = $1`, id)
		bearer(raw, http.MethodGet, "/api/items", nil, http.StatusOK)
		testExpect(t, env, http.MethodPost, "/api/api-tokens/"+id+"/revoke", nil, admin, http.StatusOK)
		bearer(raw, http.MethodGet, "/api/items", nil, http.StatusUnauthorized)
		exec(`DELETE FROM user_role WHERE user_id = (SELECT id FROM app_user WHERE email = 'owner-f6@sirkula.local')`)
		bearer(w, http.MethodGet, "/api/items", nil, http.StatusForbidden)
		exec(`UPDATE app_user SET active = false WHERE email = 'owner-f6@sirkula.local'`)
		bearer(w, http.MethodGet, "/api/items", nil, http.StatusUnauthorized)
	})

	t.Run("ADM18_webhooks", func(t *testing.T) {
		hook := func(url string) map[string]any {
			return map[string]any{"name": "Uji", "url": url, "events": []string{"item.created"}}
		}
		for _, url := range []string{
			"http://127.0.0.1:9/x", "http://localhost/x", "http://[::1]/x", "http://10.0.0.5/x", "http://192.168.1.1/x",
			"http://169.254.169.254/latest/meta-data", "http://[::ffff:127.0.0.1]/x", "http://100.64.0.1/x",
			"http://0.0.0.0/x", "http://2130706433/x", "file:///etc/passwd", "http://user:pw@93.184.215.14/x",
		} {
			testExpect(t, env, http.MethodPost, "/api/webhooks", hook(url), admin, http.StatusBadRequest)
		}
		testExpect(t, env, http.MethodPost, "/api/webhooks", hook("http://93.184.215.14/x"), seller, http.StatusForbidden)

		var mu sync.Mutex
		var bodies [][]byte
		var signatures []string
		fail, redirected := true, false
		receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch r.URL.Path {
			case "/internal":
				redirected = true
			case "/redirect":
				http.Redirect(w, r, "/internal", http.StatusTemporaryRedirect)
			default:
				b, _ := io.ReadAll(r.Body)
				bodies = append(bodies, b)
				signatures = append(signatures, r.Header.Get(integration.SignatureHeader))
				if fail {
					w.WriteHeader(http.StatusInternalServerError)
				}
			}
		}))
		defer receiver.Close()
		integration.AllowAddr = func(a netip.Addr) bool { return a.IsLoopback() }
		defer func() { integration.AllowAddr = nil }()

		created := testPostCreated(t, env, "/api/webhooks", hook(receiver.URL+"/hook"), admin)
		id, secret := testField(t, created, "id"), testField(t, created, "secret")
		if body := testExpect(t, env, http.MethodGet, "/api/webhooks", nil, admin, http.StatusOK).Body.String(); strings.Contains(body, secret) || strings.Contains(body, "secret") {
			t.Fatalf("secret leaked: %s", body)
		}
		if n := count(`SELECT count(*) FROM webhook_subscription WHERE secret_enc = '' OR secret_enc LIKE '%' || $1 || '%'`, secret); n != 0 {
			t.Fatalf("secret stored in clear")
		}

		pool, err := db.OpenPool(ctx, env.appConn)
		if err != nil {
			t.Fatalf("pool: %v", err)
		}
		defer pool.Close()
		svc := integration.NewService(pool, "", "test-backup-passphrase-at-least-32-chars")
		process := func() {
			t.Helper()
			if err := svc.Process(ctx); err != nil {
				t.Fatalf("process: %v", err)
			}
		}
		newItem("HOOK-1", map[string]any{"no_bpom": "H"}, http.StatusCreated)
		process()
		log := list("/api/webhooks/"+id+"/deliveries", admin)
		if len(log) != 1 || log[0]["status"] != "pending" || log[0]["attempts"] != float64(1) || log[0]["httpStatus"] != float64(500) || log[0]["nextRetryAt"] == nil {
			t.Fatalf("first attempt log: %+v", log)
		}
		process() // not due yet
		mu.Lock()
		fail = false
		mu.Unlock()
		exec(`UPDATE webhook_delivery SET next_retry_at = now() WHERE subscription_id = $1`, id)
		process()
		log = list("/api/webhooks/"+id+"/deliveries", admin)
		if len(log) != 1 || log[0]["status"] != "delivered" || log[0]["attempts"] != float64(2) {
			t.Fatalf("retry log: %+v", log)
		}
		if len(bodies) != 2 || signatures[1] != integration.Sign(secret, bodies[1]) || !strings.Contains(string(bodies[1]), `item.created`) {
			t.Fatalf("delivery/signature: %d %v", len(bodies), signatures)
		}

		// Redirects are never followed.
		testExpect(t, env, http.MethodPut, "/api/webhooks/"+id, map[string]any{"url": receiver.URL + "/redirect"}, admin, http.StatusOK)
		sent := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/webhooks/dispatch-test", map[string]any{"webhookId": id}, admin, nil), http.StatusOK)
		if sent["status"] != "pending" || sent["httpStatus"] != float64(307) || redirected {
			t.Fatalf("redirect: %+v followed=%v", sent, redirected)
		}
		// A target that became internal after creation is refused at connect time.
		integration.AllowAddr = nil
		sent = mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/webhooks/dispatch-test", map[string]any{"webhookId": id}, admin, nil), http.StatusOK)
		if sent["status"] == "delivered" || sent["httpStatus"] != nil || !strings.Contains(sent["lastError"].(string), "ditolak") {
			t.Fatalf("connect-time guard: %+v", sent)
		}
		testExpect(t, env, http.MethodPut, "/api/webhooks/"+id, map[string]any{"active": false}, admin, http.StatusOK)
	})
}
