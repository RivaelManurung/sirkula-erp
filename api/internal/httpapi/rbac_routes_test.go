package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/config"
	"sirkula/api/internal/httpapi"
)

// publicOrSessionRoutes lists routes that do not require a module permission key.
var publicOrSessionRoutes = map[string]bool{
	"/api/health":               true,
	"/api/auth/login":           true,
	"/api/auth/sign-in/email":   true,
	"/api/auth/logout":          true,
	"/api/auth/me":              true,
	"/api/auth/change-password": true,
	// Tanda tangan: milik akun sendiri, dan halaman verifikasi publik.
	"/api/signing/status":  true,
	"/api/signing/enroll":  true,
	"/api/signing/confirm": true,
	"/api/verify/:token":   true,
}

// routePrefixPermission maps every protected API prefix to a registered permission key.
// Adding a new protected route outside these prefixes fails TestAllProtectedRoutesHaveRegisteredPermission.
var routePrefixPermission = []struct {
	prefix string
	perm   string
}{
	// System & Admin
	{"/api/company", "admin_settings:view"},
	{"/api/branches", "branches:view"},
	{"/api/roles", "admin_settings:view"},
	{"/api/users", "admin_settings:view"},
	{"/api/rbac/", "admin_settings:view"},
	{"/api/numbering", "admin_settings:view"},
	{"/api/periods", "accounting:view"},
	{"/api/documents", "documents:view"},
	{"/api/audit", "audit_log:view"},
	{"/api/system/", "admin_settings:view"},
	{"/api/settings", "admin_settings:view"},
	{"/api/custom-fields", "admin_settings:view"},
	{"/api/api-tokens", "admin_settings:view"},
	{"/api/webhooks", "admin_settings:view"},
	{"/api/print-templates", "admin_settings:view"},
	{"/api/delegations", "admin_settings:view"},
	{"/api/approval", "admin_settings:view"},
	{"/api/approvals", "admin_settings:view"},
	{"/api/workflows", "admin_settings:view"},
	{"/api/bulk-approvals", "admin_settings:view"},
	{"/api/attachments", "documents:view"},
	{"/api/imports", "admin_settings:create"},
	{"/api/notifications", "documents:view"},
	{"/api/comments", "documents:view"},
	{"/api/saved-views", "documents:view"},
	{"/api/search", "items:view"},
	{"/api/dashboard", "financial_reports:view"},
	{"/api/tags", "items:view"},
	{"/api/email", "admin_settings:view"},
	{"/api/preferences", "documents:view"},
	{"/api/my-approvals", "documents:view"},

	// Master data
	{"/api/items", "items:view"},
	{"/api/item-categories", "items:view"},
	{"/api/uoms", "items:view"},
	{"/api/brands", "items:view"},
	{"/api/parties", "contacts:view"},
	{"/api/customers", "contacts:view"},
	{"/api/suppliers", "contacts:view"},
	{"/api/warehouses", "inventory:view"},
	{"/api/payment-terms", "invoices_payments:view"},
	{"/api/currencies", "accounting:view"},
	{"/api/fx-", "accounting:view"},
	{"/api/exchange-rates", "accounting:view"},
	{"/api/bins", "inventory:view"},
	{"/api/bundles", "items:view"},
	{"/api/substitutes", "items:view"},

	// Sales & CRM
	{"/api/price-lists", "price_lists:view"},
	{"/api/pricing", "pricing:view"},
	{"/api/promos", "pricing:view"},
	{"/api/quotations", "sales_orders:view"},
	{"/api/signatures/", "sales_orders:view"},
	{"/api/sales-orders", "sales_orders:view"},
	{"/api/sales/", "sales_orders:view"},
	{"/api/salespersons", "sales_orders:view"},
	{"/api/delivery-notes", "delivery_notes:view"},
	{"/api/sales-invoices", "invoices_payments:view"},
	{"/api/customer-receipts", "invoices_payments:view"},
	{"/api/sales-returns", "deliveries:view"},
	{"/api/credit-notes", "invoices_payments:view"},
	{"/api/ar-ap-offsets", "invoices_payments:view"},
	{"/api/collections", "invoices_payments:view"},
	{"/api/crm/", "sales_orders:view"},

	// Purchasing
	{"/api/purchase-requests", "purchase_orders:view"},
	{"/api/purchase-orders", "purchase_orders:view"},
	{"/api/purchasing/", "purchase_orders:view"},
	{"/api/rfqs", "purchase_orders:view"},
	{"/api/vendor-pricelists", "purchase_orders:view"},
	{"/api/goods-receipts", "goods_receipts:view"},
	{"/api/vendor-bills", "invoices_payments:view"},
	{"/api/vendor-payments", "invoices_payments:view"},
	{"/api/purchase-returns", "goods_receipts:view"},
	{"/api/debit-notes", "invoices_payments:view"},
	{"/api/landed-costs", "goods_receipts:view"},
	{"/api/dropship", "purchase_orders:view"},

	// Inventory & Logistics
	{"/api/stock", "inventory:view"},
	{"/api/inventory", "inventory:view"},
	{"/api/transfer", "inventory:view"},
	{"/api/opening-stock", "inventory:view"},
	{"/api/batches", "inventory:view"},
	{"/api/serials", "inventory:view"},
	{"/api/pick", "inventory:view"},
	{"/api/pack", "inventory:view"},
	{"/api/shipments", "deliveries:view"},
	{"/api/couriers", "deliveries:view"},
	{"/api/marketplace", "invoices_payments:view"},

	// POS
	{"/api/pos", "pos:view"},

	// Finance, Cash/Bank, Assets, Tax, Reports
	{"/api/accounts", "accounting:view"},
	{"/api/journals", "accounting:view"},
	{"/api/journal-", "accounting:view"},
	{"/api/recurring-journals", "accounting:view"},
	{"/api/deferred-", "accounting:view"},
	{"/api/finance", "accounting:view"},
	{"/api/fiscal-years", "accounting:view"},
	{"/api/tax", "tax:view"},
	{"/api/ppn", "tax:view"},
	{"/api/open-items", "invoices_payments:view"},
	{"/api/bank-", "invoices_payments:view"},
	{"/api/cash", "invoices_payments:view"},
	{"/api/petty-cash", "invoices_payments:view"},
	{"/api/expenses", "invoices_payments:view"},
	{"/api/payment-batches", "invoices_payments:view"},
	{"/api/cheques", "invoices_payments:view"},
	{"/api/budgets", "accounting:view"},
	{"/api/bad-debt", "invoices_payments:view"},
	{"/api/writeoffs", "invoices_payments:view"},
	{"/api/assets", "accounting:view"},
	{"/api/fixed-assets", "accounting:view"},
	{"/api/reports/", "financial_reports:view"},

	// HR & Payroll
	{"/api/hr/", "hr_payroll:view"},
	{"/api/payroll/", "hr_payroll:view"},

	// Manufacturing, Quality, MRP
	{"/api/work-centers", "production:view"},
	{"/api/routings", "production:view"},
	{"/api/boms", "production:view"},
	{"/api/work-orders", "production:view"},
	{"/api/job-cards", "production:view"},
	{"/api/quality", "production:view"},
	{"/api/subcontract", "mfg_subcontract:view"},
	{"/api/forecasts", "production:view"},
	{"/api/mrp", "production:view"},
	{"/api/mfg/", "production:view"},
	{"/api/manufacturing/", "production:view"},
	{"/api/payments", "invoices_payments:view"},
	{"/api/payment-allocations", "invoices_payments:post"},
	{"/api/customer-receipt-allocations", "invoices_payments:post"},
	{"/api/party-groups", "contacts:view"},
	{"/api/partner-item-codes", "items:view"},
	{"/api/repacks", "inventory:view"},
	{"/api/related-documents", "documents:view"},
	{"/api/sales-settings", "sales_orders:view"},
	{"/api/salespeople", "sales_orders:view"},
	{"/api/custom-values/", "documents:view"},
	{"/api/custom-links/", "documents:view"},
	{"/api/custom-export/", "documents:export"},
	{"/api/closing/", "accounting:view"},
	{"/api/account-mappings", "accounting:view"},
	{"/api/archive/", "audit_log:view"},
	{"/api/asset-categories", "accounting:view"},
	{"/api/assignments", "documents:view"},
	{"/api/history/", "audit_log:view"},
	{"/api/territories", "sales_orders:view"},
	{"/api/terms-templates", "documents:view"},
	{"/api/document-chain/", "documents:view"},
	{"/api/doc-meta", "documents:view"},
	{"/api/drop-ships", "purchase_orders:view"},
	{"/api/dimensions", "accounting:view"},
	{"/api/fx/", "accounting:view"},
	{"/api/warehouse-bins", "inventory:view"},
	{"/api/warehouse/mobile/", "inventory:view"},
	{"/api/withholding-types", "tax:view"},
	{"/api/exports/", "documents:export"},
	{"/api/expense-claims", "invoices_payments:view"},
	{"/api/vendor-price-lists", "purchase_orders:view"},
	{"/api/user/defaults", "documents:view"},
	{"/api/labels/", "items:view"},
}

func TestAllProtectedRoutesHaveRegisteredPermission(t *testing.T) {
	// Ensure every declared permission key is in the registry.
	for _, m := range routePrefixPermission {
		if !auth.IsKnownPermission(m.perm) {
			t.Errorf("route prefix %s references unregistered permission %s", m.prefix, m.perm)
		}
	}

	cfg := &config.Config{Env: "test"}
	router := httpapi.NewRouter(cfg, nil, nil, nil, nil)
	routes := router.Routes()
	if len(routes) == 0 {
		t.Fatal("expected routes to be registered")
	}

	var unmapped []string
	seen := map[string]bool{}
	for _, rt := range routes {
		if !strings.HasPrefix(rt.Path, "/api/") {
			continue
		}
		if publicOrSessionRoutes[rt.Path] {
			continue
		}
		matched := false
		for _, m := range routePrefixPermission {
			if strings.HasPrefix(rt.Path, m.prefix) {
				matched = true
				break
			}
		}
		if !matched && !seen[rt.Path] {
			seen[rt.Path] = true
			unmapped = append(unmapped, rt.Method+" "+rt.Path)
		}
	}
	if len(unmapped) > 0 {
		t.Errorf("found %d protected routes without registered permission mapping:\n%s", len(unmapped), strings.Join(unmapped, "\n"))
	}
}

func TestRBACEndpointsAndAuditTrail(t *testing.T) {
	env := setupTestEnv(t)
	_, cookie := login(t, env.router, env.adminEmail, env.adminPass)

	// 1. Registry endpoint & search
	rec := doJSON(t, env.router, http.MethodGet, "/api/rbac/registry?q=permintaan", nil, cookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/rbac/registry failed: %d %s", rec.Code, rec.Body.String())
	}
	var regResp struct {
		Modules     []auth.RegistryModuleGroup `json:"modules"`
		Permissions []auth.PermissionDef       `json:"permissions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &regResp); err != nil {
		t.Fatalf("decode registry: %v", err)
	}
	if len(regResp.Permissions) == 0 || len(regResp.Modules) == 0 {
		t.Fatalf("expected non-empty registry search result, got %d perms", len(regResp.Permissions))
	}

	// 2. Reject unknown permission key (default deny)
	badRole := map[string]any{
		"code":   "bad_role",
		"name":   "Bad Role",
		"reason": "test default deny",
		"permissions": []map[string]any{
			{"key": "tidak_dikenal:aksi"},
		},
	}
	rec = doJSON(t, env.router, http.MethodPost, "/api/roles", badRole, cookie, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown permission, got %d %s", rec.Code, rec.Body.String())
	}

	// 2b. Reject unsupported constraint on a permission (400 Bad Request, Putaran 8B)
	badConstraintRole := map[string]any{
		"code":   "bad_constraint_role",
		"name":   "Bad Constraint Role",
		"reason": "test unsupported constraint rejection",
		"permissions": []map[string]any{
			{
				"key": "purchase_orders:approve",
				"constraints": map[string]any{
					"hideCost": true,
				},
			},
		},
	}
	rec = doJSON(t, env.router, http.MethodPost, "/api/roles", badConstraintRole, cookie, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported constraint, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Create role with decimal maxAmount constraint and branchIds
	createBody := map[string]any{
		"code":        "kepala_po_jkt",
		"name":        "Kepala PO Jakarta",
		"description": "Peran uji dengan batasan nominal dan cabang",
		"reason":      "Pembagian wewenang cabang Jakarta",
		"permissions": []map[string]any{
			{
				"key": "purchase_orders:view",
				"constraints": map[string]any{
					"hideCost": true,
				},
			},
			{
				"resource": "purchase_orders",
				"action":   "approve",
				"constraints": map[string]any{
					"branchIds": []string{"branch-jkt"},
					"maxAmount": "10000000.00",
				},
			},
		},
	}
	rec = doJSON(t, env.router, http.MethodPost, "/api/roles", createBody, cookie, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/roles failed: %d %s", rec.Code, rec.Body.String())
	}
	var roleResp struct {
		Data struct {
			ID          string `json:"id"`
			Permissions []struct {
				Key     string `json:"key"`
				Summary string `json:"summary"`
			} `json:"permissions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &roleResp); err != nil {
		t.Fatalf("decode create role: %v", err)
	}
	roleID := roleResp.Data.ID
	foundSummary := false
	for _, p := range roleResp.Data.Permissions {
		if p.Key == "purchase_orders:approve" && strings.Contains(p.Summary, "Rp 10.000.000") && strings.Contains(p.Summary, "Cabang Jakarta") {
			foundSummary = true
		}
	}
	if !foundSummary {
		t.Errorf("expected readable Indonesian summary with Rp 10.000.000 and Cabang Jakarta, got %+v", roleResp.Data.Permissions)
	}

	// 4. Preview diff before updating
	diffReq := map[string]any{
		"roleId": roleID,
		"permissions": []map[string]any{
			{
				"key": "purchase_orders:view",
				"constraints": map[string]any{
					"hideCost": true,
				},
			},
			{
				"key": "purchase_orders:approve",
				"constraints": map[string]any{
					"branchIds": []string{"branch-jkt"},
					"maxAmount": "25000000.00",
				},
			},
			{"key": "inventory:view"},
		},
	}
	rec = doJSON(t, env.router, http.MethodPost, "/api/roles/preview-diff", diffReq, cookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/roles/preview-diff failed: %d %s", rec.Code, rec.Body.String())
	}
	var diffResp struct {
		Added    []map[string]any `json:"added"`
		Removed  []map[string]any `json:"removed"`
		Modified []map[string]any `json:"modified"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &diffResp); err != nil {
		t.Fatalf("decode diff: %v", err)
	}
	if len(diffResp.Added) != 1 || len(diffResp.Modified) != 1 || len(diffResp.Removed) != 0 {
		t.Fatalf("unexpected diff counts: added=%d modified=%d removed=%d", len(diffResp.Added), len(diffResp.Modified), len(diffResp.Removed))
	}

	// 5. Copy role
	copyBody := map[string]any{
		"code":   "kepala_po_jkt_copy",
		"name":   "Salinan Kepala PO Jakarta",
		"reason": "Salin peran untuk uji",
	}
	raw, _ := json.Marshal(copyBody)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/roles/"+roleID+"/copy", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	env.router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST /api/roles/:id/copy failed: %d %s", w.Code, w.Body.String())
	}
	var copiedResp struct {
		Data struct {
			ID       string `json:"id"`
			IsSystem bool   `json:"isSystem"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &copiedResp); err != nil {
		t.Fatalf("decode copy role: %v", err)
	}
	if copiedResp.Data.IsSystem {
		t.Error("copied role must not be a system role")
	}

	// 6. Audit trail for source role and copied role
	rec = doJSON(t, env.router, http.MethodGet, "/api/roles/"+roleID+"/audit", nil, cookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/roles/:id/audit failed: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"role_create"`) {
		t.Errorf("expected role_create audit log, got %s", rec.Body.String())
	}

	// 7. Create user assigned to roleID, test who-can, effective-permissions, and /auth/me constraints
	userBody := map[string]any{
		"name":      "Uji Pembelian",
		"email":     "uji.pembelian@sirkula.local",
		"password":  "UjiPass12345!",
		"roleIds":   []string{roleID},
		"branchIds": []string{"branch-jkt"},
		"reason":    "Uji who-can dan izin efektif",
	}
	rec = doJSON(t, env.router, http.MethodPost, "/api/users", userBody, cookie, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/users failed: %d %s", rec.Code, rec.Body.String())
	}
	var userResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &userResp)

	// who-can
	rec = doJSON(t, env.router, http.MethodGet, "/api/rbac/who-can?permission=purchase_orders:approve&branchId=branch-jkt", nil, cookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/rbac/who-can failed: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "uji.pembelian@sirkula.local") {
		t.Errorf("expected uji.pembelian@sirkula.local in who-can, got %s", rec.Body.String())
	}

	// effective-permissions
	rec = doJSON(t, env.router, http.MethodGet, "/api/users/"+userResp.Data.ID+"/effective-permissions", nil, cookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/users/:id/effective-permissions failed: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Rp 10.000.000") {
		t.Errorf("expected formatted constraint in effective-permissions, got %s", rec.Body.String())
	}

	// /auth/me includes permissionConstraints for the constrained user
	_, userCookie := login(t, env.router, "uji.pembelian@sirkula.local", "UjiPass12345!")
	rec = doJSON(t, env.router, http.MethodGet, "/api/auth/me", nil, userCookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/me failed: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"permissionConstraints"`) || !strings.Contains(rec.Body.String(), `"10000000.00"`) {
		t.Errorf("expected permissionConstraints in /auth/me, got %s", rec.Body.String())
	}
}
