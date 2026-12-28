package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"time"

	"sirkula/api/internal/db"
)

// baselineEffectiveRolePermissions records the exact effective permission keys
// for all 12 built-in roles after all migrations up to 0074 and SeedCore.
// This snapshot must NOT change when applying migration 0075 or switching to
// the modular RBAC registry (SPEC-PUTARAN-8-RBAC).
var baselineEffectiveRolePermissions = map[string][]string{
	"admin_sistem": {
		"admin_settings:cancel",
		"admin_settings:create",
		"admin_settings:post",
		"admin_settings:view",
		"audit_log:view",
		"branches:cancel",
		"branches:create",
		"branches:post",
		"branches:view",
		"contacts:create",
		"contacts:export",
		"contacts:view",
		"deliveries:view",
		"documents:create",
		"documents:view",
		"goods_receipts:view",
		"inventory:view",
		"items:create",
		"items:export",
		"items:view",
		"pos:view",
		"pricing:view",
		"production:view",
		"purchase_orders:view",
		"sales_orders:view",
	},
	"akuntan": {
		"accounting:cancel",
		"accounting:create",
		"accounting:export",
		"accounting:post",
		"accounting:view",
		"branches:view",
		"contacts:view",
		"costing:export",
		"costing:view",
		"deliveries:view",
		"documents:approve",
		"documents:cancel",
		"documents:create",
		"documents:export",
		"documents:post",
		"documents:view",
		"financial_reports:export",
		"financial_reports:view",
		"goods_receipts:view",
		"hr_payroll:view",
		"inventory:view",
		"invoices_payments:cancel",
		"invoices_payments:create",
		"invoices_payments:export",
		"invoices_payments:post",
		"invoices_payments:view",
		"items:view",
		"pos:view",
		"pricing:view",
		"production:view",
		"purchase_orders:view",
		"sales_orders:view",
		"tax:create",
		"tax:export",
		"tax:post",
		"tax:view",
	},
	"auditor": {
		"accounting:view",
		"admin_settings:view",
		"audit_log:export",
		"audit_log:view",
		"branches:view",
		"contacts:view",
		"costing:view",
		"deliveries:view",
		"documents:export",
		"documents:view",
		"financial_reports:export",
		"financial_reports:view",
		"goods_receipts:view",
		"inventory:view",
		"invoices_payments:view",
		"items:view",
		"pos:view",
		"pricing:view",
		"production:view",
		"purchase_orders:view",
		"sales_orders:view",
		"tax:view",
	},
	"finance": {
		"accounting:view",
		"branches:view",
		"contacts:create",
		"contacts:export",
		"contacts:view",
		"costing:export",
		"costing:view",
		"deliveries:view",
		"documents:cancel",
		"documents:create",
		"documents:export",
		"documents:post",
		"documents:view",
		"financial_reports:export",
		"financial_reports:view",
		"goods_receipts:view",
		"hr_payroll:view",
		"inventory:view",
		"invoices_payments:cancel",
		"invoices_payments:create",
		"invoices_payments:export",
		"invoices_payments:post",
		"invoices_payments:view",
		"items:view",
		"pos:approve",
		"pos:view",
		"pricing:view",
		"production:view",
		"purchase_orders:view",
		"sales_orders:view",
		"tax:create",
		"tax:view",
	},
	"gudang": {
		"branches:view",
		"contacts:view",
		"deliveries:cancel",
		"deliveries:create",
		"deliveries:post",
		"deliveries:view",
		"goods_receipts:cancel",
		"goods_receipts:create",
		"goods_receipts:post",
		"goods_receipts:view",
		"inventory:create",
		"inventory:export",
		"inventory:post",
		"inventory:view",
		"items:create",
		"items:view",
		"production:create",
		"production:view",
		"purchase_orders:view",
		"sales_orders:view",
	},
	"hr": {
		"branches:view",
		"hr_payroll:cancel",
		"hr_payroll:create",
		"hr_payroll:export",
		"hr_payroll:post",
		"hr_payroll:view",
	},
	"kasir": {
		"branches:view",
		"contacts:create",
		"contacts:view",
		"inventory:view",
		"items:view",
		"pos:create",
		"pos:post",
		"pos:view",
		"pricing:view",
	},
	"manajer_penjualan": {
		"branches:view",
		"contacts:create",
		"contacts:export",
		"contacts:view",
		"costing:view",
		"deliveries:view",
		"documents:approve",
		"documents:cancel",
		"documents:create",
		"documents:export",
		"documents:post",
		"documents:view",
		"inventory:view",
		"invoices_payments:view",
		"items:view",
		"pos:view",
		"pricing:approve",
		"pricing:create",
		"pricing:post",
		"pricing:view",
		"purchase_orders:view",
		"sales_orders:approve",
		"sales_orders:cancel",
		"sales_orders:create",
		"sales_orders:export",
		"sales_orders:post",
		"sales_orders:view",
	},
	"pembelian": {
		"branches:view",
		"contacts:create",
		"contacts:view",
		"costing:view",
		"documents:create",
		"documents:view",
		"goods_receipts:view",
		"inventory:view",
		"invoices_payments:view",
		"items:create",
		"items:view",
		"production:view",
		"purchase_orders:cancel",
		"purchase_orders:create",
		"purchase_orders:export",
		"purchase_orders:post",
		"purchase_orders:view",
		"sales_orders:view",
	},
	"pemilik": {
		"accounting:export",
		"accounting:view",
		"admin_settings:view",
		"audit_log:view",
		"branches:view",
		"contacts:export",
		"contacts:view",
		"costing:export",
		"costing:view",
		"deliveries:view",
		"documents:approve",
		"documents:cancel",
		"documents:create",
		"documents:export",
		"documents:post",
		"documents:view",
		"financial_reports:export",
		"financial_reports:view",
		"goods_receipts:view",
		"hr_payroll:approve",
		"hr_payroll:view",
		"inventory:approve",
		"inventory:export",
		"inventory:view",
		"invoices_payments:approve",
		"invoices_payments:export",
		"invoices_payments:view",
		"items:export",
		"items:view",
		"pos:view",
		"pricing:approve",
		"pricing:view",
		"production:export",
		"production:view",
		"purchase_orders:approve",
		"purchase_orders:export",
		"purchase_orders:view",
		"sales_orders:approve",
		"sales_orders:export",
		"sales_orders:view",
		"tax:export",
		"tax:view",
	},
	"produksi": {
		"branches:view",
		"contacts:view",
		"costing:view",
		"inventory:create",
		"inventory:view",
		"items:view",
		"production:cancel",
		"production:create",
		"production:export",
		"production:post",
		"production:view",
		"purchase_orders:create",
		"purchase_orders:view",
		"sales_orders:view",
	},
	"sales": {
		"branches:view",
		"contacts:create",
		"contacts:view",
		"deliveries:view",
		"documents:create",
		"documents:view",
		"inventory:view",
		"invoices_payments:view",
		"items:view",
		"pricing:view",
		"sales_orders:create",
		"sales_orders:export",
		"sales_orders:post",
		"sales_orders:view",
	},
}

func TestRBACBaselineEffectiveAccess(t *testing.T) {
	env := setupTestEnv(t)
	_, cookie := login(t, env.router, env.adminEmail, env.adminPass)

	// Create one custom role to verify custom roles also keep identical effective access.
	customRoleBody := map[string]any{
		"code":        "peran_kustom_uji",
		"name":        "Peran Kustom Uji",
		"description": "Peran buatan untuk menguji kesetaraan izin sebelum dan sesudah migrasi RBAC.",
		"reason":      "Baseline uji putaran 8",
		"permissions": []map[string]any{
			{"resource": "purchase_orders", "action": "view"},
			{"resource": "purchase_orders", "action": "create"},
			{"resource": "inventory", "action": "view"},
		},
	}
	raw, _ := json.Marshal(customRoleBody)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/roles", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	env.router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("create custom role failed: %d %s", w.Code, w.Body.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	rows, err := pool.Query(ctx, `
		SELECT r.code, rp.resource || ':' || rp.action AS perm_key
		FROM role r
		JOIN role_permission rp ON rp.role_id = r.id
		ORDER BY r.code, perm_key
	`)
	if err != nil {
		t.Fatalf("query role permissions: %v", err)
	}
	defer rows.Close()

	got := map[string][]string{}
	for rows.Next() {
		var code, key string
		if err := rows.Scan(&code, &key); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got[code] = append(got[code], key)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}

	expected := make(map[string][]string, len(baselineEffectiveRolePermissions)+1)
	for k, v := range baselineEffectiveRolePermissions {
		expected[k] = slices.Clone(v)
	}
	expected["peran_kustom_uji"] = []string{
		"inventory:view",
		"purchase_orders:create",
		"purchase_orders:view",
	}

	if len(got) != len(expected) {
		t.Fatalf("role count mismatch: got %d, want %d", len(got), len(expected))
	}
	for roleCode, wantPerms := range expected {
		gotPerms := got[roleCode]
		slices.Sort(gotPerms)
		slices.Sort(wantPerms)
		if !reflect.DeepEqual(gotPerms, wantPerms) {
			t.Errorf("effective access mismatch for role %q:\n got: %v\nwant: %v", roleCode, gotPerms, wantPerms)
		}
	}
}
