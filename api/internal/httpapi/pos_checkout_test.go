package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"sirkula/api/internal/db"
	"sirkula/api/internal/shared"
)

// Checkout sekali jalan, pajak kasir dari profil perusahaan, buang draf, dan rekening untuk kasir.
func TestPOSCheckout(t *testing.T) {
	env := setupEnterpriseEnv(t, "poscheckout", 54480)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	today := shared.TodayDate(shared.DefaultTimezone)
	now, _ := time.Parse("2006-01-02", today)
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ($1, $2, $2, $3::date, $4::date, 'open')
		ON CONFLICT (code) DO UPDATE SET status = 'open'
	`, "period-"+now.Format("2006-01"), now.Format("2006-01"), start.Format("2006-01-02"), start.AddDate(0, 1, -1).Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	mkUser := func(name, role string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "PosCheckout123!", []string{role}, []string{"branch-jkt"})
	}
	kasir := mkUser("co.kasir", "role-kasir")

	var cashAcc string
	if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type='cash' AND NOT is_group ORDER BY code LIMIT 1`).Scan(&cashAcc); err != nil {
		t.Fatal(err)
	}
	itemID := testPostCreated(t, env, "/api/items", map[string]any{"sku": "CO-SVC", "name": "Jasa Checkout", "itemType": "service", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	session := testPostCreated(t, env, "/api/pos/sessions", map[string]any{
		"branchId": "branch-jkt", "warehouseId": "wh-jkt-utama", "cashAccountId": cashAcc, "openingFloat": "0.00",
	}, kasir)

	body := func(paid string) map[string]any {
		return map[string]any{
			"sessionId": session["id"], "branchId": "branch-jkt", "warehouseId": "wh-jkt-utama", "docDate": today, "postingDate": today,
			"lines":    []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "1", "unitPrice": "10000"}},
			"payments": []map[string]any{{"method": "cash", "amount": paid}},
		}
	}
	countSales := func() (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pos_sale`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	call := func(path string, payload any, key string) (int, map[string]any) {
		rec := doCoreReq(t, env.router, http.MethodPost, path, payload, kasir, map[string]string{"Idempotency-Key": key})
		var out struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out.Data
	}

	// Bayar kurang: ditolak tanpa meninggalkan draf.
	if code, _ := call("/api/pos/checkout", body("5000.00"), "co-short"); code < 400 || countSales() != 0 {
		t.Fatalf("bayar kurang: code=%d draf=%d", code, countSales())
	}

	// Berhasil, dan permintaan ulang dengan kunci sama tidak menggandakan.
	code, first := call("/api/pos/checkout", body("10000.00"), "co-ok")
	if code != http.StatusCreated || first["status"] != "posted" {
		t.Fatalf("checkout: %d %v", code, first)
	}
	if _, again := call("/api/pos/checkout", body("10000.00"), "co-ok"); again["id"] != first["id"] || countSales() != 1 {
		t.Fatalf("ulang: %v draf=%d", again["id"], countSales())
	}

	// Dengan kode pajak kasir: 10.000 + PPN 12% x 11/12 = 11.100.
	if rec := doCoreReq(t, env.router, http.MethodPut, "/api/company", map[string]any{"isPkp": true, "posTaxCodeId": "tax-ppn-umum"}, admin, nil); rec.Code != http.StatusOK {
		t.Fatalf("atur pajak kasir: %d %s", rec.Code, rec.Body.String())
	}
	before := countSales()
	if code, quote := call("/api/pos/quote", body("0"), ""); code != http.StatusOK || quote["taxTotal"] != "1100.00" || quote["grandTotal"] != "11100.00" || countSales() != before {
		t.Fatalf("quote: %d %v", code, quote)
	}
	if code, taxed := call("/api/pos/checkout", body("11100.00"), "co-tax"); code != http.StatusCreated || taxed["grandTotal"] != "11100.00" {
		t.Fatalf("checkout berpajak: %d %v", code, taxed)
	}

	// Draf bisa dibuang sekali; yang sudah diposting tidak.
	draft := testPostCreated(t, env, "/api/pos/sales", body("11100.00"), kasir)
	if code, _ := call("/api/pos/sales/"+draft["id"].(string)+"/discard", nil, ""); code != http.StatusOK {
		t.Fatalf("buang draf: %d", code)
	}
	if code, _ := call("/api/pos/sales/"+first["id"].(string)+"/discard", nil, ""); code != http.StatusConflict {
		t.Fatalf("buang yang sudah posting: %d", code)
	}

	// Rincian sesi harus menjelaskan angka kas seharusnya: 10.000 + 11.100 tunai.
	rec0 := doCoreReq(t, env.router, http.MethodGet, "/api/pos/sessions/"+session["id"].(string), nil, kasir, nil)
	var detail struct {
		Data struct {
			ExpectedCash string         `json:"expectedCash"`
			Summary      map[string]any `json:"summary"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec0.Body.Bytes(), &detail); err != nil || rec0.Code != http.StatusOK {
		t.Fatalf("rincian sesi: %d %s", rec0.Code, rec0.Body.String())
	}
	got := detail.Data.Summary
	if detail.Data.ExpectedCash != "21100.00" || got["cashReceived"] != "21100.00" || got["changeGiven"] != "0.00" || got["saleCount"] != float64(2) || got["taxTotal"] != "1100.00" || got["draftCount"] != float64(0) {
		t.Fatalf("rincian sesi: kas=%s %v", detail.Data.ExpectedCash, got)
	}

	// Selisih kas wajib dijelaskan.
	closePath := "/api/pos/sessions/" + session["id"].(string) + "/close"
	if code, _ := call(closePath, map[string]any{"countedCash": "20000.00"}, ""); code != http.StatusBadRequest {
		t.Fatalf("tutup dengan selisih tanpa catatan: %d", code)
	}
	wrong := map[string]any{"countedCash": "20000.00", "notes": "Kurang kembalian", "denominations": map[string]int{"10000": 1}}
	if code, _ := call(closePath, wrong, ""); code != http.StatusBadRequest {
		t.Fatalf("pecahan tidak cocok dengan total: %d", code)
	}
	if code, closed := call(closePath, map[string]any{"countedCash": "20000.00", "notes": "Kurang kembalian", "denominations": map[string]int{"10000": 2}}, ""); code != http.StatusOK || closed["varianceAmount"] != "-1100.00" {
		t.Fatalf("tutup sesi: %d %v", code, closed)
	}

	printed := doCoreReq(t, env.router, http.MethodGet, "/api/pos/sessions/"+session["id"].(string)+"/report", nil, kasir, nil)
	for _, want := range []string{"LAPORAN PENUTUPAN SESI KASIR", "Selisih kurang", "1.100,00", "10.000,00", first["number"].(string)} {
		if printed.Code != http.StatusOK || !strings.Contains(printed.Body.String(), want) {
			t.Fatalf("laporan sesi %d tanpa %q", printed.Code, want)
		}
	}

	// Kasir hanya mendapat id dan nama rekening cabangnya.
	rec := doCoreReq(t, env.router, http.MethodGet, "/api/pos/bank-accounts?branchId=branch-jkt", nil, kasir, nil)
	var banks struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &banks); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("rekening kasir: %d %s", rec.Code, rec.Body.String())
	}
	for _, bank := range banks.Data {
		if len(bank) != 2 {
			t.Fatalf("rekening kasir membocorkan kolom lain: %v", bank)
		}
	}
	if rec := doCoreReq(t, env.router, http.MethodGet, "/api/pos/bank-accounts?branchId=branch-sby", nil, kasir, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("cabang lain: %d", rec.Code)
	}
}
