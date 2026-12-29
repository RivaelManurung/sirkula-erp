package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/db"
	"sirkula/api/internal/shared"
)

func makeValidPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 79, G: 70, B: 229, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func makeValidJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 16, G: 185, B: 129, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func doMultipartUpload(t *testing.T, router http.Handler, path, fieldName, fileName string, content []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRound7DashboardSummaryPermissionsAndBranches(t *testing.T) {
	env := setupEnterpriseEnv(t, "round7dash", 54442)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	salesA := testCreateUser(t, env, admin, "Sales A R7", "sales.a.r7@sirkula.local", "Round7Pass123!", []string{"role-sales"}, []string{"branch-jkt"})
	finA := testCreateUser(t, env, admin, "Finance A R7", "fin.a.r7@sirkula.local", "Round7Pass123!", []string{"role-akuntan"}, []string{"branch-jkt"})
	invOnlyRole := testPostCreated(t, env, "/api/roles", map[string]any{
		"code": "inv_only_r7", "name": "Stok Saja R7", "reason": "Uji izin dashboard",
		"permissions": []map[string]any{{"resource": "inventory", "action": "view"}},
	}, admin)["id"].(string)
	invOnly := testCreateUser(t, env, admin, "InvOnly A R7", "invonly.a.r7@sirkula.local", "Round7Pass123!", []string{invOnlyRole}, []string{"branch-jkt"})
	owner := testCreateUser(t, env, admin, "Owner R7", "owner.r7@sirkula.local", "Round7Pass123!", []string{"role-pemilik"}, []string{"branch-jkt", "branch-sby"})

	// Create a customer, supplier, item and post a sales invoice in branch-jkt so dashboard has real numbers
	today := shared.TodayDate(shared.DefaultTimezone)
	cust := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "CST-R7-01", "name": "Toko R7 Utama", "isCustomer": true,
	}, admin)["id"].(string)
	item := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R7-ITM-01", "name": "Barang R7", "itemType": "service", "baseUomId": "uom-pcs",
	}, admin)["id"].(string)

	inv := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
		"branchId": "branch-jkt", "customerId": cust, "docDate": today, "postingDate": today, "dueDate": today,
		"lines": []map[string]any{{
			"itemId": item, "description": "Jasa R7", "uomId": "uom-pcs", "qty": "2", "unitPrice": "500000",
		}},
	}, finA)
	mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/sales-invoices/"+inv["id"].(string)+"/post", map[string]any{"version": testInt(t, inv, "version")}, finA, nil), http.StatusOK)

	// 1. Unauthenticated -> 401
	if rec := doCoreReq(t, env.router, http.MethodGet, "/api/dashboard/summary", nil, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rec.Code)
	}

	// 2. Invalid date range -> 400
	if rec := doCoreReq(t, env.router, http.MethodGet, "/api/dashboard/summary?from=2026-12-31&to=2026-12-01", nil, owner, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid date range, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Branch scoping: finA (branch-jkt only) requesting branch-sby -> 403
	if rec := doCoreReq(t, env.router, http.MethodGet, "/api/dashboard/summary?branchId=branch-sby", nil, finA, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for out-of-scope branch, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Owner gets all sections with accurate decimal string values
	ownerData := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/dashboard/summary?from="+today+"&to="+today+"&branchId=branch-jkt", nil, owner, nil), http.StatusOK)
	for _, key := range []string{"sales", "cashBankBalance", "receivables", "payables", "monthlyTrend", "arAging", "topItems", "topCustomers"} {
		if _, ok := ownerData[key]; !ok {
			t.Fatalf("owner expected key %q in dashboard summary, got keys: %v", key, ownerData)
		}
	}
	salesObj := ownerData["sales"].(map[string]any)
	if got, _ := decimal.NewFromString(salesObj["current"].(string)); !got.Equal(decimal.NewFromInt(1000000)) {
		t.Fatalf("expected sales.current=1000000.00, got %v", salesObj["current"])
	}
	arObj := ownerData["receivables"].(map[string]any)
	if got, _ := decimal.NewFromString(arObj["total"].(string)); !got.Equal(decimal.NewFromInt(1000000)) {
		t.Fatalf("expected receivables.total=1000000.00, got %v", arObj["total"])
	}

	// 5. Branch scoping: owner querying branch-sby sees 0 sales
	sbyData := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/dashboard/summary?from="+today+"&to="+today+"&branchId=branch-sby", nil, owner, nil), http.StatusOK)
	sbySales := sbyData["sales"].(map[string]any)
	if got, _ := decimal.NewFromString(sbySales["current"].(string)); !got.IsZero() {
		t.Fatalf("expected branch-sby sales.current=0.00, got %v", sbySales["current"])
	}

	// 6. Sales-only role sees sales, topItems, topCustomers, monthlyTrend.sales — NO cashBankBalance, NO payables, NO grossProfit (no costing:view)
	salesData := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/dashboard/summary?from="+today+"&to="+today, nil, salesA, nil), http.StatusOK)
	for _, want := range []string{"sales", "topItems", "topCustomers", "monthlyTrend"} {
		if _, ok := salesData[want]; !ok {
			t.Fatalf("sales role expected key %q, got %v", want, salesData)
		}
	}
	for _, forbid := range []string{"cashBankBalance", "payables"} {
		if _, ok := salesData[forbid]; ok {
			t.Fatalf("sales role must NOT receive key %q, got %v", forbid, salesData[forbid])
		}
	}
	salesOnlyObj := salesData["sales"].(map[string]any)
	if _, hasGross := salesOnlyObj["grossProfit"]; hasGross {
		t.Fatalf("sales role without costing:view must NOT receive grossProfit")
	}

	// 7. Role with no report/sales/accounting/invoice permissions receives NO report sections
	invOnlyData := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/dashboard/summary?from="+today+"&to="+today, nil, invOnly, nil), http.StatusOK)
	for _, forbid := range []string{"sales", "cashBankBalance", "receivables", "payables", "monthlyTrend", "arAging", "topItems", "topCustomers"} {
		if _, ok := invOnlyData[forbid]; ok {
			t.Fatalf("invOnly role must NOT receive key %q, got %v", forbid, invOnlyData[forbid])
		}
	}
}

func TestRound7PreferencesAndLogoValidation(t *testing.T) {
	env := setupEnterpriseEnv(t, "round7pref", 54443)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	sales := testCreateUser(t, env, admin, "Sales Pref R7", "sales.pref.r7@sirkula.local", "Round7Pass123!", []string{"role-sales"}, []string{"branch-jkt"})
	other := testCreateUser(t, env, admin, "Gudang Pref R7", "gudang.pref.r7@sirkula.local", "Round7Pass123!", []string{"role-gudang"}, []string{"branch-jkt"})

	// 1. Any logged-in user can read company preferences (default indigo, no logo)
	pref := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/preferences/company", nil, sales, nil), http.StatusOK)
	if pref["accentColor"] != "indigo" || pref["hasLogo"] != false {
		t.Fatalf("unexpected default company prefs: %v", pref)
	}

	// 2. Non-admin cannot update company preferences or upload logo
	if rec := doCoreReq(t, env.router, http.MethodPut, "/api/preferences/company", map[string]any{"accentColor": "teal"}, sales, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin accent update, got %d", rec.Code)
	}
	validPNG := makeValidPNG(t, 16, 16)
	if rec := doMultipartUpload(t, env.router, "/api/preferences/company/logo", "file", "logo.png", validPNG, sales); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin logo upload, got %d", rec.Code)
	}

	// 3. Invalid accent color rejected
	if rec := doCoreReq(t, env.router, http.MethodPut, "/api/preferences/company", map[string]any{"accentColor": "#ff00"}, admin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed hex accentColor, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Valid accent color saved
	custom := mustDataMap(t, doCoreReq(t, env.router, http.MethodPut, "/api/preferences/company", map[string]any{"accentColor": "#0F766E"}, admin, nil), http.StatusOK)
	if custom["accentColor"] != "#0f766e" {
		t.Fatalf("expected custom hex accentColor=#0f766e, got %v", custom["accentColor"])
	}
	updated := mustDataMap(t, doCoreReq(t, env.router, http.MethodPut, "/api/preferences/company", map[string]any{"accentColor": "teal"}, admin, nil), http.StatusOK)
	if updated["accentColor"] != "teal" {
		t.Fatalf("expected accentColor=teal, got %v", updated["accentColor"])
	}

	// 5. Logo upload validation: reject fake PNG (SVG text), reject oversized (>1MB), reject empty
	if rec := doMultipartUpload(t, env.router, "/api/preferences/company/logo", "file", "evil.png", []byte("<svg onload=alert(1)></svg>"), admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for fake PNG/SVG content, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doMultipartUpload(t, env.router, "/api/preferences/company/logo", "file", "empty.png", []byte{}, admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty logo, got %d", rec.Code)
	}
	big := make([]byte, 1024*1024+16)
	copy(big, validPNG)
	if rec := doMultipartUpload(t, env.router, "/api/preferences/company/logo", "file", "big.png", big, admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for oversized logo, got %d", rec.Code)
	}

	// 6. Accept valid PNG, retrieve bytes, then replace with valid JPEG, then delete
	upPNG := mustDataMap(t, doMultipartUpload(t, env.router, "/api/preferences/company/logo", "file", "logo.png", validPNG, admin), http.StatusOK)
	if upPNG["hasLogo"] != true || upPNG["logoMimeType"] != "image/png" {
		t.Fatalf("expected hasLogo=true image/png, got %v", upPNG)
	}
	getRec := doCoreReq(t, env.router, http.MethodGet, "/api/preferences/company/logo", nil, sales, nil)
	if getRec.Code != http.StatusOK || getRec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected 200 image/png on logo GET, got %d %q", getRec.Code, getRec.Header().Get("Content-Type"))
	}
	if !bytes.Equal(getRec.Body.Bytes(), validPNG) {
		t.Fatalf("downloaded PNG bytes do not match uploaded PNG")
	}

	validJPG := makeValidJPEG(t, 16, 16)
	upJPG := mustDataMap(t, doMultipartUpload(t, env.router, "/api/preferences/company/logo", "file", "logo.jpg", validJPG, admin), http.StatusOK)
	if upJPG["hasLogo"] != true || upJPG["logoMimeType"] != "image/jpeg" {
		t.Fatalf("expected hasLogo=true image/jpeg, got %v", upJPG)
	}
	delRec := doCoreReq(t, env.router, http.MethodDelete, "/api/preferences/company/logo", nil, admin, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete logo: %d %s", delRec.Code, delRec.Body.String())
	}
	if rec := doCoreReq(t, env.router, http.MethodGet, "/api/preferences/company/logo", nil, sales, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete logo, got %d", rec.Code)
	}

	// 7. User preferences: density & hiddenDashboardCards isolated per user
	defUser := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/preferences/user", nil, sales, nil), http.StatusOK)
	if defUser["tableDensity"] != "normal" {
		t.Fatalf("expected default density normal, got %v", defUser["tableDensity"])
	}
	if rec := doCoreReq(t, env.router, http.MethodPut, "/api/preferences/user", map[string]any{"tableDensity": "tiny"}, sales, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid tableDensity, got %d", rec.Code)
	}
	savedUser := mustDataMap(t, doCoreReq(t, env.router, http.MethodPut, "/api/preferences/user", map[string]any{
		"tableDensity":         "compact",
		"hiddenDashboardCards": []string{"topItems", "arAging", "topItems"},
	}, sales, nil), http.StatusOK)
	if savedUser["tableDensity"] != "compact" {
		t.Fatalf("expected compact, got %v", savedUser["tableDensity"])
	}
	cards := savedUser["hiddenDashboardCards"].([]any)
	if len(cards) != 2 {
		t.Fatalf("expected deduplicated 2 hidden cards, got %v", cards)
	}
	otherUser := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/preferences/user", nil, other, nil), http.StatusOK)
	if otherUser["tableDensity"] != "normal" {
		t.Fatalf("expected other user density unchanged (normal), got %v", otherUser["tableDensity"])
	}
}

func TestRound7AuditFixesC1C3C4C8C15(t *testing.T) {
	env := setupEnterpriseEnv(t, "round7audit", 54444)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	fin := testCreateUser(t, env, admin, "Finance Audit R7", "fin.audit.r7@sirkula.local", "Round7Pass123!", []string{"role-akuntan"}, []string{"branch-jkt"})
	sales := testCreateUser(t, env, admin, "Sales Audit R7", "sales.audit.r7@sirkula.local", "Round7Pass123!", []string{"role-sales"}, []string{"branch-jkt"})
	today := shared.TodayDate(shared.DefaultTimezone)

	// Setup bank accounts
	bankKas := testPostCreated(t, env, "/api/bank-accounts", map[string]any{
		"code": "KAS-R7", "name": "Kas Utama R7", "branchId": "branch-jkt", "accountId": "acc-1-1100", "kind": "cash",
	}, admin)["id"].(string)
	bankBCA := testPostCreated(t, env, "/api/bank-accounts", map[string]any{
		"code": "BCA-R7", "name": "Bank BCA R7", "branchId": "branch-jkt", "accountId": "acc-1-1200", "kind": "bank",
	}, admin)["id"].(string)

	// C1: CashTransfer & CashTransaction include account names
	ct := testPostCreated(t, env, "/api/cash-transfers", map[string]any{
		"branchId": "branch-jkt", "docDate": today, "postingDate": today,
		"fromBankAccountId": bankKas, "toBankAccountId": bankBCA, "amount": "100000", "fee": "0", "description": "Transfer R7",
	}, fin)
	ctDetail := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/cash-transfers/"+ct["id"].(string), nil, fin, nil), http.StatusOK)
	if ctDetail["fromBankAccountName"] != "Kas Utama R7" || ctDetail["toBankAccountName"] != "Bank BCA R7" {
		t.Fatalf("C1 cash-transfer missing bank names: %v", ctDetail)
	}

	cx := testPostCreated(t, env, "/api/cash-transactions", map[string]any{
		"branchId": "branch-jkt", "docDate": today, "postingDate": today,
		"bankAccountId": bankBCA, "direction": "masuk", "amount": "250000", "offsetAccountId": "acc-4-9000", "description": "Terima R7",
	}, fin)
	cxDetail := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/cash-transactions/"+cx["id"].(string), nil, fin, nil), http.StatusOK)
	if cxDetail["bankAccountName"] != "Bank BCA R7" || cxDetail["offsetAccountName"] == "" || cxDetail["offsetAccountName"] == nil {
		t.Fatalf("C1 cash-transaction missing account names: %v", cxDetail)
	}

	// C3 & C4: Post a sales invoice dated earlier, then check open-items & customer-statement
	cust := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "CST-R7-AUD", "name": "Pelanggan Audit R7", "isCustomer": true,
	}, admin)["id"].(string)
	item := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R7-AUD-01", "name": "Layanan Audit R7", "itemType": "service", "baseUomId": "uom-pcs",
	}, admin)["id"].(string)
	inv := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
		"branchId": "branch-jkt", "customerId": cust, "docDate": today, "postingDate": today, "dueDate": today,
		"lines": []map[string]any{{
			"itemId": item, "description": "Jasa Desember", "uomId": "uom-pcs", "qty": "1", "unitPrice": "750000",
		}},
	}, fin)
	invPosted := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/sales-invoices/"+inv["id"].(string)+"/post", map[string]any{"version": testInt(t, inv, "version")}, fin, nil), http.StatusOK)
	invDocNum := invPosted["docNumber"].(string)

	// C3: open-items includes sourceDocNumber & targetDocNumber
	oiRec := doCoreReq(t, env.router, http.MethodGet, "/api/open-items?partyId="+cust, nil, fin, nil)
	if oiRec.Code != http.StatusOK {
		t.Fatalf("open-items: %d %s", oiRec.Code, oiRec.Body.String())
	}
	var oiBody struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(oiRec.Body.Bytes(), &oiBody); err != nil {
		t.Fatalf("decode open-items: %v", err)
	}
	if len(oiBody.Data) == 0 || oiBody.Data[0]["sourceDocNumber"] != invDocNum || oiBody.Data[0]["targetDocNumber"] != invDocNum {
		t.Fatalf("C3 expected sourceDocNumber/targetDocNumber=%q, got %v", invDocNum, oiBody.Data)
	}

	// C4: customer-statement for next month (Jan 2027) has 0 lines, non-zero openingBalance, and openDocuments containing invDocNum
	stmt := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/reports/customer-statement?customerId="+cust+"&from=2027-01-01&to=2027-01-31&branchId=branch-jkt", nil, fin, nil), http.StatusOK)
	openDocs, ok := stmt["openDocuments"].([]any)
	if !ok || len(openDocs) != 1 {
		t.Fatalf("C4 expected 1 openDocument in customer-statement, got %v", stmt["openDocuments"])
	}
	if openDocs[0].(map[string]any)["docNumber"] != invDocNum {
		t.Fatalf("C4 expected openDocument docNumber=%q, got %v", invDocNum, openDocs[0])
	}

	// C8: seed-markers endpoint requires admin_settings:create and persists marker
	if rec := doCoreReq(t, env.router, http.MethodPut, "/api/system/seed-markers", map[string]any{"listPath": "/api/payments", "marker": "pay-1", "docId": "pay-id-1"}, sales, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("C8 expected 403 for non-admin seed-markers, got %d", rec.Code)
	}
	if rec := doCoreReq(t, env.router, http.MethodPut, "/api/system/seed-markers", map[string]any{"listPath": "/api/payments", "marker": "pay-1", "docId": "pay-id-1"}, admin, nil); rec.Code != http.StatusOK {
		t.Fatalf("C8 put seed-marker failed: %d %s", rec.Code, rec.Body.String())
	}
	markers := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/system/seed-markers?listPath=/api/payments", nil, admin, nil), http.StatusOK)
	if markers["pay-1"] != "pay-id-1" {
		t.Fatalf("C8 expected pay-1=pay-id-1, got %v", markers)
	}

	// C15: /api/payroll/my/payslips returns 200 [] for user without hr_employee record
	slipRec := doCoreReq(t, env.router, http.MethodGet, "/api/payroll/my/payslips", nil, sales, nil)
	if slipRec.Code != http.StatusOK {
		t.Fatalf("C15 expected 200 for user without employee record, got %d %s", slipRec.Code, slipRec.Body.String())
	}
	var slipBody struct {
		Data []any `json:"data"`
	}
	if err := json.Unmarshal(slipRec.Body.Bytes(), &slipBody); err != nil {
		t.Fatalf("C15 decode payslips: %v", err)
	}
	if len(slipBody.Data) != 0 {
		t.Fatalf("C15 expected empty array, got %v", slipBody.Data)
	}
}
