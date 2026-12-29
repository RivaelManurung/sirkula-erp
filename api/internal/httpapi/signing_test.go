package httpapi_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/signing"
)

func signingCode(t *testing.T, secret string, offset int64) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatalf("decode secret: %v", err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(time.Now().Unix()/30+offset))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	o := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[o:o+4])&0x7fffffff)%1000000)
}

func TestElectronicSignature(t *testing.T) {
	env := setupEnterpriseEnv(t, "signing", 54477)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, env.appConn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	signing.Configure(pool, "kunci-uji-kunci-uji-kunci-uji-32", "http://erp.test")
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	const pass = "TandaTangan123!"
	sales := testCreateUser(t, env, admin, "ttd.manajer", "ttd.manajer@sirkula.local", pass, []string{"role-manajer_penjualan"}, []string{"branch-jkt"})

	// Tidak ada peran yang otomatis boleh menandatangani; berikan untuk uji ini.
	grant, err := pgxpool.New(ctx, env.migConn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	if _, err := grant.Exec(ctx, `INSERT INTO role_permission (id, role_id, resource, action, permission_key)
		VALUES ('rp-test-sign', 'role-manajer_penjualan', 'signatures', 'approve', 'signatures:approve')`); err != nil {
		t.Fatalf("grant: %v", err)
	}
	grant.Close()

	item := testPostCreated(t, env, "/api/items", map[string]any{"sku": "TTD-01", "name": "Barang TTD", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)
	customer := testPostCreated(t, env, "/api/parties", map[string]any{"code": "TTD-CUST", "name": "Pelanggan Rahasia", "isCustomer": true, "branchId": "branch-jkt"}, admin)
	quote := testPostCreated(t, env, "/api/quotations", map[string]any{
		"branchId": "branch-jkt", "customerId": customer["id"], "docDate": "2026-12-28",
		"lines": []map[string]any{{"itemId": item["id"], "uomId": "uom-pcs", "qty": "2", "unitPrice": "1000.00"}},
	}, sales)
	id := quote["id"].(string)
	path := "/api/signatures/quotation/" + id
	call := func(method, url string, body any, cookie *http.Cookie) (int, string) {
		t.Helper()
		res := doCoreReq(t, env.router, method, url, body, cookie, nil)
		return res.Code, res.Body.String()
	}

	code, body := call(http.MethodPost, "/api/signing/enroll", map[string]any{"password": "salah"}, sales)
	if code != http.StatusBadRequest {
		t.Fatalf("enroll with wrong password: %d %s", code, body)
	}
	enrollment := testPost(t, env, "/api/signing/enroll", map[string]any{"password": pass}, sales)
	secret := enrollment["secret"].(string)
	testPost(t, env, "/api/signing/confirm", map[string]any{"code": signingCode(t, secret, -1)}, sales)

	fingerprint := func() string {
		_, listed := call(http.MethodGet, path, nil, sales)
		i := strings.Index(listed, `"documentHash":"`)
		if i < 0 {
			t.Fatalf("no document hash: %s", listed)
		}
		return listed[i+16:][:64]
	}
	sign := func(offset int64) (int, string) {
		return call(http.MethodPost, path, map[string]any{"password": pass, "code": signingCode(t, secret, offset), "documentHash": fingerprint()}, sales)
	}
	if code, body = sign(0); code != http.StatusConflict {
		t.Fatalf("draft must be rejected: %d %s", code, body)
	}
	testPost(t, env, "/api/quotations/"+id+"/post", map[string]any{"version": testInt(t, quote, "version")}, sales)

	if code, body = sign(-1); code != http.StatusBadRequest {
		t.Fatalf("used code must be rejected: %d %s", code, body)
	}
	if code, body = call(http.MethodPost, path, map[string]any{"password": pass, "code": signingCode(t, secret, 0), "documentHash": strings.Repeat("0", 64)}, sales); code != http.StatusConflict {
		t.Fatalf("stale document must be rejected: %d %s", code, body)
	}
	if code, body = sign(0); code != http.StatusOK {
		t.Fatalf("sign: %d %s", code, body)
	}
	if code, body = sign(1); code != http.StatusConflict {
		t.Fatalf("second signature must be rejected: %d %s", code, body)
	}

	code, body = call(http.MethodGet, path, nil, sales)
	if code != http.StatusOK || !strings.Contains(body, `"state":"valid"`) || strings.Contains(body, secret) {
		t.Fatalf("list: %d %s", code, body)
	}
	token := body[strings.Index(body, "/api/verify/")+len("/api/verify/"):][:32]

	code, body = call(http.MethodGet, "/api/verify/"+token, nil, nil)
	if code != http.StatusOK || !strings.Contains(body, "Berlaku") {
		t.Fatalf("verify: %d %s", code, body)
	}
	for _, private := range []string{"Pelanggan Rahasia", "Barang TTD", id, "ttd.manajer@sirkula.local"} {
		if strings.Contains(body, private) {
			t.Fatalf("verify page leaks %q", private)
		}
	}
	if code, _ = call(http.MethodGet, "/api/verify/"+strings.Repeat("0", 32), nil, nil); code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", code)
	}

	// Cetakan memuat kotak elektronik beserta QR.
	code, body = call(http.MethodGet, "/api/quotations/"+id+"/print", nil, sales)
	if code != http.StatusOK || !strings.Contains(body, "Disetujui secara elektronik") || !strings.Contains(body, "data:image/png;base64,") {
		t.Fatalf("print: %d", code)
	}

	mig, err := pgxpool.New(ctx, env.migConn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer mig.Close()
	if _, err := mig.Exec(ctx, `DELETE FROM document_signature`); err == nil {
		t.Fatal("signature record must be append-only")
	}
	var leaked int
	if err := mig.QueryRow(ctx, `SELECT count(*) FROM audit_log a WHERE to_jsonb(a)::text LIKE '%' || $1 || '%'`, secret).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("secret in audit log: %d %v", leaked, err)
	}
	// Isi dokumen diubah di bawah aplikasi: verifikasi harus mengatakannya.
	if _, err := mig.Exec(ctx, `UPDATE quotation SET grand_total = grand_total + 1 WHERE id = $1`, id); err != nil {
		t.Fatalf("tamper: %v", err)
	}
	if _, body = call(http.MethodGet, "/api/verify/"+token, nil, nil); !strings.Contains(body, "Dokumen berubah") || strings.Contains(body, "IDR") {
		t.Fatalf("changed document: %s", body)
	}
	if _, err := mig.Exec(ctx, `UPDATE quotation SET status = 'cancelled' WHERE id = $1`, id); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, body = call(http.MethodGet, "/api/verify/"+token, nil, nil); !strings.Contains(body, "Dibatalkan") {
		t.Fatalf("cancelled document: %s", body)
	}

	// Pengguna cabang lain tidak bisa melihat maupun menandatangani.
	other := testCreateUser(t, env, admin, "ttd.sby", "ttd.sby@sirkula.local", pass, []string{"role-manajer_penjualan"}, []string{"branch-sby"})
	if code, body = call(http.MethodGet, path, nil, other); code != http.StatusForbidden && code != http.StatusNotFound {
		t.Fatalf("other branch list: %d %s", code, body)
	}
	if code, body = call(http.MethodPost, path, map[string]any{"password": pass, "code": "000000"}, other); code != http.StatusForbidden && code != http.StatusNotFound {
		t.Fatalf("other branch sign: %d %s", code, body)
	}
	var signerID string
	if err := mig.QueryRow(ctx, `SELECT signer_id FROM document_signature LIMIT 1`).Scan(&signerID); err != nil {
		t.Fatalf("signer: %v", err)
	}
	testPost(t, env, "/api/users/"+signerID+"/signing/reset", map[string]any{"reason": "ponsel hilang"}, admin)
	if _, body = call(http.MethodGet, "/api/signing/status", nil, sales); !strings.Contains(body, `"enrolled":false`) || !strings.Contains(body, "resetAt") {
		t.Fatalf("status after reset: %s", body)
	}

	// Lima percobaan gagal mengunci penandatanganan.
	for i := 0; i < 5; i++ {
		call(http.MethodPost, "/api/signing/enroll", map[string]any{"password": "salah"}, sales)
	}
	if code, body = call(http.MethodPost, "/api/signing/enroll", map[string]any{"password": pass}, sales); code != http.StatusForbidden {
		t.Fatalf("lockout: %d %s", code, body)
	}
}
