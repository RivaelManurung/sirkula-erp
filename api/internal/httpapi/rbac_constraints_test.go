package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
)

// enforcedConstraintTests maps every declared (permission, constraint) pair in the
// registry to the HTTP enforcement test that verifies it. Any pair declared in
// SupportsConstraints without an entry here fails TestRegistryConstraintsAllHaveEnforcementTest.
var enforcedConstraintTests = map[string]string{
	"purchase_orders:approve|maxAmount": "TestRBACConstraintsEnforcedHTTP/purchase_orders_approve_maxAmount",
	"purchase_orders:approve|branchIds": "TestRBACConstraintsEnforcedHTTP/purchase_orders_approve_branchIds",
	"purchase_orders:view|branchIds":    "TestRBACConstraintsEnforcedHTTP/purchase_orders_view_branchIds",
	"purchase_orders:view|hideCost":     "TestRBACConstraintsEnforcedHTTP/purchase_orders_view_hideCost",
	"items:view|hideCost":               "TestRBACConstraintsEnforcedHTTP/items_view_hideCost",
	"inventory:view|branchIds":          "TestRBACConstraintsEnforcedHTTP/inventory_view_branchIds",
	"inventory:view|hideCost":           "TestRBACConstraintsEnforcedHTTP/inventory_view_hideCost",
	"costing:view|hideCost":             "TestRBACConstraintsEnforcedHTTP/costing_view_hideCost",
	"sales_orders:view|branchIds":       "TestRBACConstraintsEnforcedHTTP/sales_orders_view_branchIds",
	"sales_orders:view|ownOnly":         "TestRBACConstraintsEnforcedHTTP/sales_orders_view_ownOnly",
}

func TestRegistryConstraintsAllHaveEnforcementTest(t *testing.T) {
	seen := map[string]bool{}
	for _, def := range auth.AllPermissions() {
		for _, c := range def.SupportsConstraints {
			pair := def.Key + "|" + c
			seen[pair] = true
			if testName, ok := enforcedConstraintTests[pair]; !ok || strings.TrimSpace(testName) == "" {
				t.Errorf("registry declares (%s, %s) without an HTTP enforcement test in enforcedConstraintTests", def.Key, c)
			}
		}
	}
	for pair := range enforcedConstraintTests {
		if !seen[pair] {
			t.Errorf("enforcedConstraintTests references %s which is no longer declared in the registry", pair)
		}
	}
}

func TestRBACConstraintsEnforcedHTTP(t *testing.T) {
	env := setupEnterpriseEnv(t, "rbac8b", 54378)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	both := []string{"branch-jkt", "branch-sby"}

	db, err := pgx.Connect(context.Background(), env.migConn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	scalar := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := db.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
			t.Fatalf("query %s: %v", sql, err)
		}
		return v
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(context.Background(), sql, args...); err != nil {
			t.Fatalf("exec %s: %v", sql, err)
		}
	}

	createRole := func(code, name string, perms []map[string]any) string {
		t.Helper()
		r := testPostCreated(t, env, "/api/roles", map[string]any{
			"code":        code,
			"name":        name,
			"description": "Peran uji batasan RBAC 8B",
			"reason":      "Uji penegakan batasan Putaran 8B",
			"permissions": perms,
		}, admin)
		return testField(t, r, "id")
	}

	// Unsupported constraint must be rejected with 400 Bad Request.
	t.Run("reject_unsupported_constraint", func(t *testing.T) {
		testExpect(t, env, http.MethodPost, "/api/roles", map[string]any{
			"code":   "bad_8b_role",
			"name":   "Bad 8B",
			"reason": "uji penolakan batasan tidak didukung",
			"permissions": []map[string]any{
				{"key": "contacts:view", "constraints": map[string]any{"ownOnly": true}},
			},
		}, admin, http.StatusBadRequest)
		testExpect(t, env, http.MethodPost, "/api/roles", map[string]any{
			"code":   "bad_8b_role_2",
			"name":   "Bad 8B 2",
			"reason": "uji penolakan batasan maxAmount tidak didukung",
			"permissions": []map[string]any{
				{"key": "items:view", "constraints": map[string]any{"maxAmount": "500000"}},
			},
		}, admin, http.StatusBadRequest)
	})

	// Shared master fixtures.
	itemID := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "SKU-8B", "name": "Barang Uji 8B", "itemType": "stock", "baseUomId": "uom-pcs",
	}, admin)["id"].(string)
	vendorID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "PEM-8B", "name": "Pemasok Uji 8B", "isSupplier": true,
	}, admin)["id"].(string)
	custID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "PEL-8B", "name": "Pelanggan Uji 8B", "isCustomer": true,
	}, admin)["id"].(string)

	// Constrained roles.
	poApproverRole := createRole("po_approver_limited_8b", "Penyetuju PO Terbatas 8B", []map[string]any{
		{"key": "branches:view"},
		{"key": "items:view", "constraints": map[string]any{"hideCost": true}},
		{"key": "purchase_orders:view", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}, "hideCost": true}},
		{"key": "purchase_orders:approve", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}, "maxAmount": "10000000.00"}},
	})
	invLimitedRole := createRole("inv_limited_8b", "Stok Terbatas 8B", []map[string]any{
		{"key": "branches:view"},
		{"key": "costing:view", "constraints": map[string]any{"hideCost": true}},
		{"key": "inventory:view", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}, "hideCost": true}},
		{"key": "inventory:export"},
	})
	soLimitedRole := createRole("so_limited_8b", "SO Terbatas 8B", []map[string]any{
		{"key": "branches:view"},
		{"key": "contacts:view"},
		{"key": "items:view"},
		{"key": "sales_orders:view", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}, "ownOnly": true}},
		{"key": "sales_orders:create"},
	})
	costViewerRole := createRole("cost_viewer_8b", "Lihat Costing 8B", []map[string]any{
		{"key": "branches:view"},
		{"key": "costing:view"},
		{"key": "inventory:view"},
	})

	// Approval rules so PO and PR require the constrained approver role (or pemilik for unrestricted comparison).
	testPostCreated(t, env, "/api/approval-rules", map[string]any{"docType": "purchase_order", "minAmount": "0", "roleId": poApproverRole}, admin)
	testPostCreated(t, env, "/api/approval-rules", map[string]any{"docType": "purchase_request", "minAmount": "0", "roleId": poApproverRole}, admin)

	// Users.
	requester := testCreateUser(t, env, admin, "Pembuat PO", "req.8b@sirkula.local", "ReqPass12345!", []string{"role-pembelian"}, both)
	limitedApprover := testCreateUser(t, env, admin, "Approver Terbatas", "apr.lim.8b@sirkula.local", "AprLimPass123!", []string{poApproverRole}, both)
	unlimApprover := testCreateUser(t, env, admin, "Approver Penuh", "apr.full.8b@sirkula.local", "AprFullPass123!", []string{poApproverRole, "role-pemilik"}, both)
	invLimited := testCreateUser(t, env, admin, "Inv Terbatas", "inv.lim.8b@sirkula.local", "InvLimPass123!", []string{invLimitedRole}, both)
	invUnlim := testCreateUser(t, env, admin, "Inv Penuh", "inv.full.8b@sirkula.local", "InvFullPass123!", []string{costViewerRole}, both)
	soLimited := testCreateUser(t, env, admin, "SO Terbatas", "so.lim.8b@sirkula.local", "SoLimPass123!", []string{soLimitedRole}, both)
	soOther := testCreateUser(t, env, admin, "SO Lain", "so.oth.8b@sirkula.local", "SoOthPass123!", []string{"role-manajer_penjualan"}, both)

	// Note: grant role-pemilik ALSO gives unrestricted purchase_orders:approve (combined union = unrestricted!).
	createPO := func(branchID, warehouseID, qty, unitPrice string) (string, int) {
		t.Helper()
		po := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId": branchID, "docDate": "2026-12-05", "postingDate": "2026-12-05",
			"vendorId": vendorID, "paymentTermId": "term-net30", "warehouseId": warehouseID,
			"lines": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": qty, "unitPrice": unitPrice}},
		}, requester)
		return testField(t, po, "id"), testInt(t, po, "version")
	}
	submitPO := func(poID string, version int) string {
		t.Helper()
		testPost(t, env, "/api/purchase-orders/"+poID+"/submit", map[string]any{"version": version}, requester)
		return scalar(`SELECT id FROM approval_request WHERE doc_id = $1 AND status = 'menunggu'`, poID)
	}

	poSmallID, poSmallVer := createPO("branch-jkt", "wh-jkt-utama", "80", "100000")
	aprSmallID := submitPO(poSmallID, poSmallVer)

	poBigID, poBigVer := createPO("branch-jkt", "wh-jkt-utama", "150", "100000")
	aprBigID := submitPO(poBigID, poBigVer)

	poBig2ID, poBig2Ver := createPO("branch-jkt", "wh-jkt-utama", "150", "100000")
	aprBig2ID := submitPO(poBig2ID, poBig2Ver)

	// Foreign-currency PO: 1000 USD * 16000 = 16,000,000 IDR (> 10,000,000 maxAmount).
	poFXID, poFXVer := createPO("branch-jkt", "wh-jkt-utama", "1", "1000")
	exec(`UPDATE purchase_order SET currency = 'USD', exchange_rate = 16000 WHERE id = $1`, poFXID)
	aprFXID := submitPO(poFXID, poFXVer)

	// Branch SBY PO (within amount, wrong branch for limitedApprover).
	poSbyID, poSbyVer := createPO("branch-sby", "wh-sby-utama", "50", "100000")
	aprSbyID := submitPO(poSbyID, poSbyVer)

	// Purchase request.
	pr := testPostCreated(t, env, "/api/purchase-requests", map[string]any{
		"branchId": "branch-jkt", "docDate": "2026-12-05",
		"lines": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "5"}},
	}, requester)
	prID := testField(t, pr, "id")
	testPost(t, env, "/api/purchase-requests/"+prID+"/submit", map[string]any{"version": testInt(t, pr, "version")}, requester)
	aprPRID := scalar(`SELECT id FROM approval_request WHERE doc_id = $1 AND status = 'menunggu'`, prID)

	t.Run("purchase_orders_approve_maxAmount", func(t *testing.T) {
		// Within maxAmount (8jt <= 10jt): allowed.
		testExpect(t, env, http.MethodPost, "/api/approvals/"+aprSmallID+"/decide", map[string]any{"decision": "setujui", "reason": "ok"}, limitedApprover, http.StatusOK)
		// Purchase request within maxAmount: allowed.
		testExpect(t, env, http.MethodPost, "/api/approvals/"+aprPRID+"/decide", map[string]any{"decision": "setujui", "reason": "ok pr"}, limitedApprover, http.StatusOK)
		// Above maxAmount (15jt > 10jt): denied 403.
		testExpect(t, env, http.MethodPost, "/api/approvals/"+aprBigID+"/decide", map[string]any{"decision": "setujui", "reason": "coba"}, limitedApprover, http.StatusForbidden)
		// FX PO converted to base currency (1000 * 16000 = 16jt > 10jt): denied 403.
		testExpect(t, env, http.MethodPost, "/api/approvals/"+aprFXID+"/decide", map[string]any{"decision": "setujui", "reason": "coba fx"}, limitedApprover, http.StatusForbidden)
		// Bulk decide respects maxAmount per item.
		bulkRec := testExpect(t, env, http.MethodPost, "/api/approvals/bulk-decide", map[string]any{
			"docType": "purchase_order", "ids": []string{aprBig2ID}, "decision": "setujui", "reason": "bulk",
		}, limitedApprover, http.StatusOK)
		if !strings.Contains(bulkRec.Body.String(), `"failedCount":1`) || !strings.Contains(bulkRec.Body.String(), `"successCount":0`) {
			t.Fatalf("expected bulk decide to reject over-limit PO, got %s", bulkRec.Body.String())
		}
		// Unrestricted approver can approve 15jt PO.
		testExpect(t, env, http.MethodPost, "/api/approvals/"+aprBigID+"/decide", map[string]any{"decision": "setujui", "reason": "ok unlim"}, unlimApprover, http.StatusOK)
	})

	t.Run("purchase_orders_approve_branchIds", func(t *testing.T) {
		// Limited approver assigned to both branches, but permission constrained to branch-jkt -> denied for SBY.
		testExpect(t, env, http.MethodPost, "/api/approvals/"+aprSbyID+"/decide", map[string]any{"decision": "setujui", "reason": "coba sby"}, limitedApprover, http.StatusForbidden)
		// Unrestricted approver can approve SBY.
		testExpect(t, env, http.MethodPost, "/api/approvals/"+aprSbyID+"/decide", map[string]any{"decision": "setujui", "reason": "ok sby"}, unlimApprover, http.StatusOK)
	})

	t.Run("purchase_orders_view_branchIds", func(t *testing.T) {
		// Constrained viewer cannot fetch SBY PO detail.
		testExpect(t, env, http.MethodGet, "/api/purchase-orders/"+poSbyID, nil, limitedApprover, http.StatusForbidden)
		// Constrained viewer list only returns JKT POs.
		listRec := testExpect(t, env, http.MethodGet, "/api/purchase-orders", nil, limitedApprover, http.StatusOK)
		if strings.Contains(listRec.Body.String(), poSbyID) {
			t.Fatalf("expected SBY PO to be filtered out from constrained list: %s", listRec.Body.String())
		}
		if !strings.Contains(listRec.Body.String(), poSmallID) {
			t.Fatalf("expected JKT PO to be present in constrained list")
		}
		// Unrestricted viewer sees SBY PO.
		testExpect(t, env, http.MethodGet, "/api/purchase-orders/"+poSbyID, nil, unlimApprover, http.StatusOK)
	})

	t.Run("purchase_orders_view_hideCost", func(t *testing.T) {
		detailRec := testExpect(t, env, http.MethodGet, "/api/purchase-orders/"+poSmallID, nil, limitedApprover, http.StatusOK)
		var detail struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil {
			t.Fatalf("decode po detail: %v", err)
		}
		for _, k := range []string{"grandTotal", "subtotal", "taxTotal", "discountTotal", "chargesTotal"} {
			if _, exists := detail.Data[k]; exists {
				t.Errorf("expected key %q omitted when hideCost=true, got %v", k, detail.Data[k])
			}
		}
		lines, _ := detail.Data["lines"].([]any)
		if len(lines) > 0 {
			ln := lines[0].(map[string]any)
			for _, k := range []string{"unitPrice", "lineTotal", "lineSubtotal"} {
				if _, exists := ln[k]; exists {
					t.Errorf("expected line key %q omitted when hideCost=true, got %v", k, ln[k])
				}
			}
		}
		// List also omits grandTotal.
		listRec := testExpect(t, env, http.MethodGet, "/api/purchase-orders", nil, limitedApprover, http.StatusOK)
		if strings.Contains(listRec.Body.String(), `"grandTotal"`) {
			t.Errorf("expected grandTotal omitted from PO list when hideCost=true")
		}
		// Print HTML omits price/total.
		printRec := testExpect(t, env, http.MethodGet, "/api/purchase-orders/"+poSmallID+"/print", nil, limitedApprover, http.StatusOK)
		if strings.Contains(printRec.Body.String(), "8000000.00") || strings.Contains(printRec.Body.String(), "100000.00") {
			t.Errorf("expected PO print HTML to hide prices when hideCost=true")
		}
		// Last purchase price endpoint denied.
		testExpect(t, env, http.MethodGet, "/api/purchase-orders/last-price?vendorId="+vendorID+"&itemId="+itemID, nil, limitedApprover, http.StatusForbidden)
		// Unrestricted viewer sees grandTotal.
		unlimDetail := testExpect(t, env, http.MethodGet, "/api/purchase-orders/"+poSmallID, nil, unlimApprover, http.StatusOK)
		if !strings.Contains(unlimDetail.Body.String(), `"grandTotal"`) {
			t.Errorf("expected unrestricted viewer to see grandTotal")
		}
	})

	t.Run("items_view_hideCost", func(t *testing.T) {
		rec := testExpect(t, env, http.MethodGet, "/api/items/"+itemID, nil, limitedApprover, http.StatusOK)
		for _, forbiddenKey := range []string{`"avgCost"`, `"unitCost"`, `"costPrice"`, `"hpp"`, `"margin"`} {
			if strings.Contains(rec.Body.String(), forbiddenKey) {
				t.Errorf("expected no cost key %s in item JSON, got %s", forbiddenKey, rec.Body.String())
			}
		}
	})

	// Seed a stock balance row in both branches so we can test inventory:view & costing:view hideCost + branchIds.
	exec(`INSERT INTO stock_balance (item_id, warehouse_id, qty, value) VALUES ($1, 'wh-jkt-utama', 10, 1000000), ($1, 'wh-sby-utama', 5, 500000) ON CONFLICT DO NOTHING`, itemID)

	t.Run("inventory_view_branchIds", func(t *testing.T) {
		// Constrained user cannot query SBY branch directly.
		testExpect(t, env, http.MethodGet, "/api/inventory/balances?branchId=branch-sby", nil, invLimited, http.StatusForbidden)
		// Constrained user list only includes JKT.
		rec := testExpect(t, env, http.MethodGet, "/api/inventory/balances", nil, invLimited, http.StatusOK)
		if strings.Contains(rec.Body.String(), "wh-sby-utama") {
			t.Errorf("expected SBY warehouse filtered out for branch-limited user: %s", rec.Body.String())
		}
		// Unrestricted user sees SBY.
		recUnlim := testExpect(t, env, http.MethodGet, "/api/inventory/balances?branchId=branch-sby", nil, invUnlim, http.StatusOK)
		if !strings.Contains(recUnlim.Body.String(), "wh-sby-utama") {
			t.Errorf("expected unrestricted user to see SBY warehouse")
		}
	})

	t.Run("inventory_view_hideCost", func(t *testing.T) {
		rec := testExpect(t, env, http.MethodGet, "/api/inventory/balances", nil, invLimited, http.StatusOK)
		if strings.Contains(rec.Body.String(), `"avgCost"`) {
			t.Errorf("expected avgCost omitted when inventory:view hideCost=true: %s", rec.Body.String())
		}
		csvRec := testExpect(t, env, http.MethodGet, "/api/inventory/balances/export", nil, invLimited, http.StatusOK)
		if strings.Contains(strings.ToLower(csvRec.Body.String()), "nilai") || strings.Contains(strings.ToLower(csvRec.Body.String()), "rata-rata") {
			t.Errorf("expected stock balances CSV to omit cost columns when hideCost=true: %s", csvRec.Body.String())
		}
	})

	t.Run("costing_view_hideCost", func(t *testing.T) {
		recLim := testExpect(t, env, http.MethodGet, "/api/inventory/balances", nil, invLimited, http.StatusOK)
		if strings.Contains(recLim.Body.String(), `"avgCost"`) {
			t.Errorf("expected avgCost omitted when costing:view hideCost=true")
		}
		recUnlim := testExpect(t, env, http.MethodGet, "/api/inventory/balances", nil, invUnlim, http.StatusOK)
		if !strings.Contains(recUnlim.Body.String(), `"avgCost"`) {
			t.Errorf("expected avgCost visible for unconstrained costing:view user: %s", recUnlim.Body.String())
		}
	})

	// Sales orders for branchIds + ownOnly.
	createSO := func(branchID, whID string, cookie *http.Cookie) string {
		t.Helper()
		so := testPostCreated(t, env, "/api/sales-orders", map[string]any{
			"branchId": branchID, "docDate": "2026-12-05", "customerId": custID,
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": whID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "150000"}},
		}, cookie)
		return testField(t, so, "id")
	}
	soOwnJKT := createSO("branch-jkt", "wh-jkt-utama", soLimited)
	soOwnSBY := createSO("branch-sby", "wh-sby-utama", soLimited)
	soOtherJKT := createSO("branch-jkt", "wh-jkt-utama", soOther)

	t.Run("sales_orders_view_branchIds", func(t *testing.T) {
		testExpect(t, env, http.MethodGet, "/api/sales-orders/"+soOwnSBY, nil, soLimited, http.StatusForbidden)
		listRec := testExpect(t, env, http.MethodGet, "/api/sales-orders", nil, soLimited, http.StatusOK)
		if strings.Contains(listRec.Body.String(), soOwnSBY) {
			t.Errorf("expected SBY SO filtered out when sales_orders:view branchIds=[branch-jkt]")
		}
		// Unrestricted manager sees SBY SO.
		testExpect(t, env, http.MethodGet, "/api/sales-orders/"+soOwnSBY, nil, soOther, http.StatusOK)
	})

	t.Run("sales_orders_view_ownOnly", func(t *testing.T) {
		// Own JKT order: allowed.
		testExpect(t, env, http.MethodGet, "/api/sales-orders/"+soOwnJKT, nil, soLimited, http.StatusOK)
		// Other user's JKT order: denied 403.
		testExpect(t, env, http.MethodGet, "/api/sales-orders/"+soOtherJKT, nil, soLimited, http.StatusForbidden)
		// List excludes other user's order.
		listRec := testExpect(t, env, http.MethodGet, "/api/sales-orders", nil, soLimited, http.StatusOK)
		if strings.Contains(listRec.Body.String(), soOtherJKT) {
			t.Errorf("expected other user SO filtered out when ownOnly=true")
		}
		// Unrestricted manager sees both.
		testExpect(t, env, http.MethodGet, "/api/sales-orders/"+soOwnJKT, nil, soOther, http.StatusOK)
	})
}
