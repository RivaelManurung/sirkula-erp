package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/db"
	"sirkula/api/internal/shared"
)

func r7bDataSlice(t *testing.T, rec *httptest.ResponseRecorder, wantCode int) []any {
	t.Helper()
	if rec.Code != wantCode {
		t.Fatalf("expected status %d, got %d body=%s", wantCode, rec.Code, rec.Body.String())
	}
	var env struct {
		Data []any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode data slice: %v body=%s", err, rec.Body.String())
	}
	return env.Data
}

func TestRound7BSalesReportIncludesPOSAndMatchesGL(t *testing.T) {
	env := setupEnterpriseEnv(t, "round7b_pos", 54443)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	cashier := testCreateUser(t, env, admin, "Kasir R7B", "kasir.r7b@sirkula.local", "Round7BPass123!", []string{"role-kasir"}, []string{"branch-jkt"})
	today := shared.TodayDate(shared.DefaultTimezone)

	var cashAccountID, whID string
	if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE code = '1-1100'`).Scan(&cashAccountID); err != nil {
		t.Fatalf("find cash account 1-1100: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM warehouse WHERE branch_id = 'branch-jkt' ORDER BY id LIMIT 1`).Scan(&whID); err != nil {
		t.Fatalf("find warehouse: %v", err)
	}

	cust := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "CST-R7B-01", "name": "Toko R7B Faktur", "isCustomer": true,
	}, admin)["id"].(string)
	invItem := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R7B-INV-01", "name": "Jasa Faktur R7B", "itemType": "service", "baseUomId": "uom-pcs",
	}, admin)["id"].(string)
	posItem := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R7B-POS-01", "name": "Jasa Kasir R7B", "itemType": "service", "baseUomId": "uom-pcs",
	}, admin)["id"].(string)

	// 1. Sales invoice: 195000.00
	inv := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
		"branchId": "branch-jkt", "customerId": cust, "docDate": today, "postingDate": today, "dueDate": today,
		"lines": []map[string]any{{
			"itemId": invItem, "description": "Jasa Faktur R7B", "uomId": "uom-pcs", "qty": "1", "unitPrice": "195000",
		}},
	}, admin)
	mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/sales-invoices/"+inv["id"].(string)+"/post", map[string]any{
		"version": testInt(t, inv, "version"),
	}, admin, nil), http.StatusOK)

	// 2. Open POS session & post walk-in sale: 61500.00 (no customer -> "Penjualan kasir")
	sess := testPostCreated(t, env, "/api/pos/sessions", map[string]any{
		"branchId":      "branch-jkt",
		"warehouseId":   whID,
		"cashAccountId": cashAccountID,
		"openingFloat":  "100000",
		"notes":         "Sesi uji R7B",
	}, cashier)
	sessID := sess["id"].(string)

	posSale := testPostCreated(t, env, "/api/pos/sales", map[string]any{
		"sessionId":   sessID,
		"branchId":    "branch-jkt",
		"warehouseId": whID,
		"docDate":     today,
		"postingDate": today,
		"lines": []map[string]any{{
			"itemId": posItem, "uomId": "uom-pcs", "qty": "1", "unitPrice": "61500",
		}},
		"payments": []map[string]any{{
			"method": "cash", "amount": "61500",
		}},
	}, cashier)
	posSaleID := posSale["id"].(string)
	postedSale := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/pos/sales/"+posSaleID+"/post", map[string]any{
		"version": testInt(t, posSale, "version"),
	}, cashier, nil), http.StatusOK)
	if postedSale["status"] != "posted" {
		t.Fatalf("expected pos sale posted, got %v", postedSale["status"])
	}

	// 3. Query GL net sales revenue for the same period & branch
	var glRevStr string
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(sum(jl.credit - jl.debit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		WHERE a.root_type = 'income'
		  AND jl.branch_id = 'branch-jkt'
		  AND je.posting_date BETWEEN $1::date AND $2::date
	`, today, today).Scan(&glRevStr); err != nil {
		t.Fatalf("query GL sales revenue: %v", err)
	}
	glRev, err := decimal.NewFromString(glRevStr)
	if err != nil {
		t.Fatalf("parse GL revenue %q: %v", glRevStr, err)
	}
	expectedTotal := decimal.RequireFromString("256500.00")
	if !glRev.Equal(expectedTotal) {
		t.Fatalf("expected GL sales revenue %s, got %s", expectedTotal, glRev)
	}

	// 4. Verify GET /api/reports/sales for all groupings matches GL total
	for _, groupBy := range []string{"customer", "item", "salesperson", "branch"} {
		rec := doCoreReq(t, env.router, http.MethodGet,
			"/api/reports/sales?from="+today+"&to="+today+"&branchId=branch-jkt&groupBy="+groupBy,
			nil, admin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("groupBy=%s expected 200, got %d %s", groupBy, rec.Code, rec.Body.String())
		}
		rows := r7bDataSlice(t, rec, http.StatusOK)
		sum := decimal.Zero
		foundWalkin := false
		foundPosItem := false
		for _, raw := range rows {
			m := raw.(map[string]any)
			ns, _ := decimal.NewFromString(m["netSales"].(string))
			sum = sum.Add(ns)
			if groupBy == "customer" && m["key"] == "pos_walkin" && m["label"] == "Penjualan kasir" && ns.Equal(decimal.RequireFromString("61500.00")) {
				foundWalkin = true
			}
			if groupBy == "item" && m["key"] == posItem && ns.Equal(decimal.RequireFromString("61500.00")) {
				foundPosItem = true
			}
		}
		if !sum.Equal(glRev) {
			t.Fatalf("groupBy=%s: report netSales sum %s != GL revenue %s (rows=%v)", groupBy, sum.StringFixed(2), glRev.StringFixed(2), rows)
		}
		if groupBy == "customer" && !foundWalkin {
			t.Fatalf("groupBy=customer: expected walk-in POS row 'Penjualan kasir' with 61500.00, got %v", rows)
		}
		if groupBy == "item" && !foundPosItem {
			t.Fatalf("groupBy=item: expected POS-only item row with 61500.00, got %v", rows)
		}
	}

	// 5. Verify dashboard/summary sales.current == GL revenue & topItems includes POS item
	dash := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet,
		"/api/dashboard/summary?from="+today+"&to="+today+"&branchId=branch-jkt", nil, admin, nil), http.StatusOK)
	salesMap := dash["sales"].(map[string]any)
	if salesMap["current"] != "256500.00" {
		t.Fatalf("dashboard sales.current = %v, want 256500.00", salesMap["current"])
	}
	foundTopCust := false
	for _, raw := range dash["topCustomers"].([]any) {
		m := raw.(map[string]any)
		if m["name"] == "Penjualan kasir" && m["netSales"] == "61500.00" {
			foundTopCust = true
		}
	}
	if !foundTopCust {
		t.Fatalf("dashboard topCustomers missing 'Penjualan kasir': %v", dash["topCustomers"])
	}
}

func TestRound7BCustomerStatementMarketplaceDocNumber(t *testing.T) {
	env := setupEnterpriseEnv(t, "round7b_stmt", 54444)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	today := shared.TodayDate(shared.DefaultTimezone)
	period := today[:7]

	var bankID string
	if err := pool.QueryRow(ctx, `SELECT id FROM bank_account WHERE branch_id = 'branch-jkt' AND active ORDER BY id LIMIT 1`).Scan(&bankID); err != nil {
		t.Fatalf("find bank account: %v", err)
	}
	// Ensure tax_config for pph22 exists if needed, though our test uses pph22Amount=0.
	cust := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "CST-R7B-MP", "name": "Pelanggan Shopee Uji", "isCustomer": true,
	}, admin)["id"].(string)
	item := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R7B-MP-01", "name": "Barang Shopee R7B", "itemType": "service", "baseUomId": "uom-pcs",
	}, admin)["id"].(string)

	inv := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
		"branchId": "branch-jkt", "customerId": cust, "docDate": today, "postingDate": today, "dueDate": today,
		"lines": []map[string]any{{
			"itemId": item, "description": "Barang Shopee R7B", "uomId": "uom-pcs", "qty": "1", "unitPrice": "500000",
		}},
	}, admin)
	invPosted := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/sales-invoices/"+inv["id"].(string)+"/post", map[string]any{
		"version": testInt(t, inv, "version"),
	}, admin, nil), http.StatusOK)
	invDocNum := invPosted["docNumber"].(string)

	mps := testPostCreated(t, env, "/api/marketplace-settlements", map[string]any{
		"branchId":        "branch-jkt",
		"customerId":      cust,
		"platform":        "Shopee",
		"period":          period,
		"payoutDate":      today,
		"bankAccountId":   bankID,
		"grossAmount":     "500000",
		"feeAmount":       "0",
		"shippingAmount":  "0",
		"taxAmount":       "0",
		"pph22Amount":     "0",
		"pph22BaseAmount": "0",
		"netPayout":       "500000",
		"notes":           "Settlement uji R7B",
		"lines": []map[string]any{{
			"orderRef":    invDocNum,
			"orderDate":   today,
			"grossAmount": "500000",
			"feeAmount":   "0",
			"netAmount":   "500000",
		}},
	}, admin)
	mpsID := mps["id"].(string)
	reconciled := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/marketplace-settlements/"+mpsID+"/reconcile", map[string]any{
		"version": testInt(t, mps, "version"),
	}, admin, nil), http.StatusOK)
	mpsNum, _ := reconciled["number"].(string)
	if !strings.HasPrefix(mpsNum, "MPS") {
		t.Fatalf("expected reconciled settlement number starting with MPS, got %q", mpsNum)
	}

	// Verify customer statement returns MPS number and Indonesian sourceTypeLabel (never raw id)
	stmt := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet,
		"/api/reports/customer-statement?customerId="+cust+"&from="+today+"&to="+today+"&branchId=branch-jkt",
		nil, admin, nil), http.StatusOK)
	lines := stmt["lines"].([]any)
	foundMPS := false
	for _, raw := range lines {
		ln := raw.(map[string]any)
		if ln["sourceType"] == "marketplace_settlement" {
			foundMPS = true
			docNum, _ := ln["docNumber"].(string)
			if docNum != mpsNum {
				t.Fatalf("expected marketplace_settlement docNumber=%q, got %q (raw id leaked?)", mpsNum, docNum)
			}
			label, _ := ln["sourceTypeLabel"].(string)
			if label != "Settlement marketplace" {
				t.Fatalf("expected sourceTypeLabel='Settlement marketplace', got %q", label)
			}
		}
	}
	if !foundMPS {
		t.Fatalf("expected marketplace_settlement line in customer statement, got %v", lines)
	}

	// Verify open-items also returns MPS sourceDocNumber
	oiList := r7bDataSlice(t, doCoreReq(t, env.router, http.MethodGet,
		"/api/open-items?partyId="+cust+"&kind=receivable", nil, admin, nil), http.StatusOK)
	foundOI := false
	for _, raw := range oiList {
		m := raw.(map[string]any)
		if m["sourceType"] == "marketplace_settlement" && m["sourceId"] == mpsID {
			foundOI = true
			if m["sourceDocNumber"] != mpsNum {
				t.Fatalf("expected open-items sourceDocNumber=%q, got %v", mpsNum, m["sourceDocNumber"])
			}
		}
	}
	if !foundOI {
		t.Fatalf("expected marketplace_settlement in open-items, got %v", oiList)
	}
}

func TestRound7BDashboardSummaryPreviousPeriod(t *testing.T) {
	env := setupEnterpriseEnv(t, "round7b_prev", 54445)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	cases := []struct {
		from, to             string
		wantPrevF, wantPrevT string
	}{
		{"2026-12-01", "2026-12-28", "2026-11-01", "2026-11-28"},
		{"2026-03-01", "2026-03-31", "2026-02-01", "2026-02-28"},
		{"2026-10-01", "2026-12-31", "2026-07-01", "2026-09-30"},
		{"2026-12-10", "2026-12-19", "2026-11-30", "2026-12-09"},
	}
	for _, tc := range cases {
		data := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet,
			"/api/dashboard/summary?from="+tc.from+"&to="+tc.to, nil, admin, nil), http.StatusOK)
		gotF := data["previousFrom"].(string)
		gotT := data["previousTo"].(string)
		if gotF != tc.wantPrevF || gotT != tc.wantPrevT {
			t.Fatalf("range %s..%s: got prev %s..%s, want %s..%s", tc.from, tc.to, gotF, gotT, tc.wantPrevF, tc.wantPrevT)
		}
	}
}
