package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestRBACConstraints8CGapsHTTP(t *testing.T) {
	env := setupEnterpriseEnv(t, "rbac8c", 54381)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	both := []string{"branch-jkt", "branch-sby"}

	db, err := pgx.Connect(context.Background(), env.migConn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })

	createRole := func(code, name string, perms []map[string]any) string {
		t.Helper()
		r := testPostCreated(t, env, "/api/roles", map[string]any{
			"code":        code,
			"name":        name,
			"description": "Peran uji batasan RBAC 8C",
			"reason":      "Uji celah Putaran 8C",
			"permissions": perms,
		}, admin)
		return testField(t, r, "id")
	}

	// Shared master fixtures.
	itemID := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "SKU-8C", "name": "Barang Uji 8C", "itemType": "stock", "baseUomId": "uom-pcs",
	}, admin)["id"].(string)
	vendorID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "PEM-8C", "name": "Pemasok Uji 8C", "isSupplier": true,
	}, admin)["id"].(string)
	custID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "PEL-8C", "name": "Pelanggan Uji 8C", "isCustomer": true,
	}, admin)["id"].(string)

	// 1. Per-role / per-branch grants summary (no misleading merge of maxAmount and branchIds).
	t.Run("effective_permissions_per_grant", func(t *testing.T) {
		roleJKT := createRole("po_apr_jkt_8c", "Penyetuju JKT 8C", []map[string]any{
			{"key": "branches:view"},
			{"key": "purchase_orders:approve", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}, "maxAmount": "10000000.00"}},
		})
		roleSBY := createRole("po_apr_sby_8c", "Penyetuju SBY 8C", []map[string]any{
			{"key": "branches:view"},
			{"key": "purchase_orders:approve", "constraints": map[string]any{"branchIds": []string{"branch-sby"}, "maxAmount": "50000000.00"}},
		})
		_ = testCreateUser(t, env, admin, "Dual Approver 8C", "dual.8c@sirkula.local", "DualPass12345!", []string{roleJKT, roleSBY}, both)
		var userID string
		if err := db.QueryRow(context.Background(), `SELECT id FROM app_user WHERE email = 'dual.8c@sirkula.local'`).Scan(&userID); err != nil {
			t.Fatalf("find dual user: %v", err)
		}

		rec := testExpect(t, env, http.MethodGet, "/api/users/"+userID+"/effective-permissions", nil, admin, http.StatusOK)
		var resp struct {
			Permissions []struct {
				Key         string `json:"key"`
				Constraints *struct {
					BranchIDs []string `json:"branchIds"`
					MaxAmount *string  `json:"maxAmount"`
				} `json:"constraints"`
				Summary string `json:"summary"`
				Grants  []struct {
					RoleCode    string `json:"roleCode"`
					Constraints *struct {
						BranchIDs []string `json:"branchIds"`
						MaxAmount *string  `json:"maxAmount"`
					} `json:"constraints"`
					Summary string `json:"summary"`
				} `json:"grants"`
			} `json:"permissions"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode effective permissions: %v", err)
		}
		found := false
		for _, p := range resp.Permissions {
			if p.Key != "purchase_orders:approve" {
				continue
			}
			found = true
			if p.Constraints != nil && p.Constraints.MaxAmount != nil && len(p.Constraints.BranchIDs) == 2 {
				t.Errorf("merged constraints falsely combine maxAmount=%s with both branches %v", *p.Constraints.MaxAmount, p.Constraints.BranchIDs)
			}
			if len(p.Grants) != 2 {
				t.Fatalf("expected 2 separate per-role grants, got %d (body: %s)", len(p.Grants), rec.Body.String())
			}
			if !strings.Contains(p.Summary, "10.000.000") || !strings.Contains(p.Summary, "50.000.000") {
				t.Errorf("expected summary to retain both per-role limits (10jt and 50jt), got %q", p.Summary)
			}
		}
		if !found {
			t.Fatalf("purchase_orders:approve not found in effective permissions")
		}

		whoRec := testExpect(t, env, http.MethodGet, "/api/rbac/who-can?permission=purchase_orders:approve&branchId=branch-jkt", nil, admin, http.StatusOK)
		if !strings.Contains(whoRec.Body.String(), "10.000.000") {
			t.Errorf("expected who-can for branch-jkt to show 10.000.000 grant, got %s", whoRec.Body.String())
		}
		if strings.Contains(whoRec.Body.String(), `"maxAmount":"50000000.00"`) {
			// Check top-level constraints isn't falsely reporting 50jt for branch-jkt
			var who struct {
				Data []struct {
					Email       string `json:"email"`
					Constraints *struct {
						BranchIDs []string `json:"branchIds"`
						MaxAmount *string  `json:"maxAmount"`
					} `json:"constraints"`
				} `json:"data"`
			}
			if err := json.Unmarshal(whoRec.Body.Bytes(), &who); err == nil {
				for _, e := range who.Data {
					if e.Email == "dual.8c@sirkula.local" && e.Constraints != nil && e.Constraints.MaxAmount != nil && *e.Constraints.MaxAmount == "50000000.00" {
						t.Errorf("who-can top-level constraints falsely reports 50jt for dual user on branch-jkt")
					}
				}
			}
		}
	})

	// 2. RFQ quote lines for PO must respect purchase_orders:view hideCost.
	t.Run("rfq_quote_lines_hideCost", func(t *testing.T) {
		buyer := testCreateUser(t, env, admin, "Buyer RFQ 8C", "buyer.8c@sirkula.local", "BuyerPass1234!", []string{"role-pembelian"}, both)
		rfq := testPostCreated(t, env, "/api/rfqs", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-05", "vendorIds": []string{vendorID},
			"lines": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "5"}},
		}, buyer)
		rfqID := testField(t, rfq, "id")
		rfqVer := testInt(t, rfq, "version")
		testPost(t, env, "/api/rfqs/"+rfqID+"/send", map[string]any{"version": rfqVer}, buyer)
		rfqLineID := rfq["lines"].([]any)[0].(map[string]any)["id"].(string)
		quoted := testPostCreated(t, env, "/api/rfqs/"+rfqID+"/quotes", map[string]any{
			"vendorId": vendorID, "quoteDate": "2026-12-05",
			"lines": []map[string]any{{"rfqLineId": rfqLineID, "unitPrice": "123456.00"}},
		}, buyer)
		var quoteID string
		if err := db.QueryRow(context.Background(), `SELECT id FROM rfq_quote WHERE rfq_id = $1 LIMIT 1`, testField(t, quoted, "id")).Scan(&quoteID); err != nil {
			t.Fatalf("find quote: %v", err)
		}

		poHideRole := createRole("po_hide_cost_8c", "PO Hide Cost 8C", []map[string]any{
			{"key": "branches:view"},
			{"key": "purchase_orders:view", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}, "hideCost": true}},
		})
		poHideUser := testCreateUser(t, env, admin, "PO Hide 8C", "pohide.8c@sirkula.local", "PoHidePass123!", []string{poHideRole}, both)

		rec := testExpect(t, env, http.MethodGet, "/api/purchase-orders/quote-lines/"+quoteID, nil, poHideUser, http.StatusOK)
		body := rec.Body.String()
		for _, forbidden := range []string{"123456", `"unitPrice"`, `"lineTotal"`, `"totalAmount"`} {
			if strings.Contains(body, forbidden) {
				t.Errorf("expected quote-lines to omit %s when hideCost=true, got %s", forbidden, body)
			}
		}
		// Unrestricted admin still sees unitPrice.
		adminRec := testExpect(t, env, http.MethodGet, "/api/purchase-orders/quote-lines/"+quoteID, nil, admin, http.StatusOK)
		if !strings.Contains(adminRec.Body.String(), "123456") {
			t.Errorf("expected admin to see quote price, got %s", adminRec.Body.String())
		}
	})

	// Shared sales users for tests 3, 4, 5.
	soBranchRole := createRole("so_branch_only_8c", "SO Cabang JKT 8C", []map[string]any{
		{"key": "branches:view"},
		{"key": "sales_orders:view", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}}},
	})
	soOwnRole := createRole("so_own_only_8c", "SO Own Only 8C", []map[string]any{
		{"key": "branches:view"},
		{"key": "sales_orders:view", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}, "ownOnly": true}},
		{"key": "sales_orders:create"},
	})
	soBranchUser := testCreateUser(t, env, admin, "SO JKT Only", "sojkt.8c@sirkula.local", "SoJktPass1234!", []string{soBranchRole}, both)
	soOwnUser := testCreateUser(t, env, admin, "SO Own Only", "soown.8c@sirkula.local", "SoOwnPass1234!", []string{soOwnRole}, both)
	soOtherUser := testCreateUser(t, env, admin, "SO Other 8C", "sooth.8c@sirkula.local", "SoOthPass1234!", []string{"role-manajer_penjualan"}, both)

	// 3. Credit exposure must respect sales_orders:view branchIds and ownOnly.
	t.Run("credit_exposure_constraints", func(t *testing.T) {
		// Create a posted SO in SBY for custID by soOtherUser.
		soSby := testPostCreated(t, env, "/api/sales-orders", map[string]any{
			"branchId": "branch-sby", "docDate": "2026-12-05", "customerId": custID,
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": "wh-sby-utama", "uomId": "uom-pcs", "qty": "3", "unitPrice": "250000"}},
		}, soOtherUser)
		soSbyID := testField(t, soSby, "id")
		testPost(t, env, "/api/sales-orders/"+soSbyID+"/submit", map[string]any{"version": testInt(t, soSby, "version")}, soOtherUser)
		soSbyVer := 0
		_ = db.QueryRow(context.Background(), `SELECT version FROM sales_order WHERE id = $1`, soSbyID).Scan(&soSbyVer)
		testPost(t, env, "/api/sales-orders/"+soSbyID+"/post", map[string]any{"version": soSbyVer}, soOtherUser)

		// Branch-limited viewer (no contacts:view) cannot ask for SBY credit exposure.
		testExpect(t, env, http.MethodGet, "/api/customers/"+custID+"/credit-exposure?branchId=branch-sby", nil, soBranchUser, http.StatusForbidden)
		// Without branchId, SBY open order (750,000) must NOT leak into exposure.
		expRec := testExpect(t, env, http.MethodGet, "/api/customers/"+custID+"/credit-exposure", nil, soBranchUser, http.StatusOK)
		if strings.Contains(expRec.Body.String(), "750000") {
			t.Errorf("expected SBY open order amount excluded from branch-limited credit exposure, got %s", expRec.Body.String())
		}
		// Own-only viewer (no contacts:view) cannot read customer-wide credit exposure aggregate.
		testExpect(t, env, http.MethodGet, "/api/customers/"+custID+"/credit-exposure", nil, soOwnUser, http.StatusForbidden)
	})

	// 4. CRM endpoints must respect sales_orders:view branchIds and ownOnly.
	t.Run("crm_constraints", func(t *testing.T) {
		crmBranchRole := createRole("crm_branch_only_8c", "CRM Cabang JKT 8C", []map[string]any{
			{"key": "branches:view"},
			{"key": "contacts:view"},
			{"key": "sales_orders:view", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}}},
		})
		crmOwnRole := createRole("crm_own_only_8c", "CRM Own Only 8C", []map[string]any{
			{"key": "branches:view"},
			{"key": "contacts:view"},
			{"key": "sales_orders:view", "constraints": map[string]any{"branchIds": []string{"branch-jkt"}, "ownOnly": true}},
		})
		crmBranchUser := testCreateUser(t, env, admin, "CRM JKT Only", "crmjkt.8c@sirkula.local", "CrmJktPass1234!", []string{crmBranchRole}, both)
		crmOwnUser := testCreateUser(t, env, admin, "CRM Own Only", "crmown.8c@sirkula.local", "CrmOwnPass1234!", []string{crmOwnRole}, both)

		leadOtherJKT := testPostCreated(t, env, "/api/crm/leads", map[string]any{
			"branchId": "branch-jkt", "name": "Lead Orang Lain JKT 8C", "companyName": "PT Lain JKT",
		}, soOtherUser)
		leadOtherSBY := testPostCreated(t, env, "/api/crm/leads", map[string]any{
			"branchId": "branch-sby", "name": "Lead Cabang SBY 8C", "companyName": "PT SBY 8C",
		}, soOtherUser)
		leadJKTID := testField(t, leadOtherJKT, "id")
		leadSBYID := testField(t, leadOtherSBY, "id")

		oppOtherJKT := testPostCreated(t, env, "/api/crm/opportunities", map[string]any{
			"branchId": "branch-jkt", "partyId": custID, "title": "Peluang Orang Lain JKT 8C", "estimatedValue": "5000000.00",
		}, soOtherUser)
		oppOtherSBY := testPostCreated(t, env, "/api/crm/opportunities", map[string]any{
			"branchId": "branch-sby", "partyId": custID, "title": "Peluang SBY 8C", "estimatedValue": "9000000.00",
		}, soOtherUser)
		oppJKTID := testField(t, oppOtherJKT, "id")
		oppSBYID := testField(t, oppOtherSBY, "id")

		// Branch-limited viewer: must not see SBY lead or opportunity.
		leadsRec := testExpect(t, env, http.MethodGet, "/api/crm/leads", nil, crmBranchUser, http.StatusOK)
		if strings.Contains(leadsRec.Body.String(), leadSBYID) {
			t.Errorf("expected SBY lead filtered out for branch-limited CRM user: %s", leadsRec.Body.String())
		}
		testExpect(t, env, http.MethodGet, "/api/crm/opportunities/"+oppSBYID, nil, crmBranchUser, http.StatusForbidden)
		oppsRec := testExpect(t, env, http.MethodGet, "/api/crm/opportunities", nil, crmBranchUser, http.StatusOK)
		if strings.Contains(oppsRec.Body.String(), oppSBYID) {
			t.Errorf("expected SBY opportunity filtered out for branch-limited CRM user: %s", oppsRec.Body.String())
		}

		// Own-only viewer: must not see other user's JKT lead or opportunity.
		leadsOwnRec := testExpect(t, env, http.MethodGet, "/api/crm/leads", nil, crmOwnUser, http.StatusOK)
		if strings.Contains(leadsOwnRec.Body.String(), leadJKTID) {
			t.Errorf("expected other user's lead filtered out for ownOnly CRM user: %s", leadsOwnRec.Body.String())
		}
		testExpect(t, env, http.MethodGet, "/api/crm/opportunities/"+oppJKTID, nil, crmOwnUser, http.StatusForbidden)
		oppsOwnRec := testExpect(t, env, http.MethodGet, "/api/crm/opportunities", nil, crmOwnUser, http.StatusOK)
		if strings.Contains(oppsOwnRec.Body.String(), oppJKTID) {
			t.Errorf("expected other user's opportunity filtered out for ownOnly CRM user: %s", oppsOwnRec.Body.String())
		}
	})

	// 5. Sales order & quotation mutations must enforce ownOnly so responses cannot leak other users' docs.
	t.Run("sales_order_mutation_ownOnly", func(t *testing.T) {
		soOtherJKT := testPostCreated(t, env, "/api/sales-orders", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-05", "customerId": custID,
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "2", "unitPrice": "150000"}},
		}, soOtherUser)
		soOtherID := testField(t, soOtherJKT, "id")
		soOtherVer := testInt(t, soOtherJKT, "version")

		testExpect(t, env, http.MethodPost, "/api/sales-orders/"+soOtherID+"/submit", map[string]any{"version": soOtherVer}, soOwnUser, http.StatusForbidden)
		testExpect(t, env, http.MethodPost, "/api/sales-orders/"+soOtherID+"/copy", map[string]any{}, soOwnUser, http.StatusForbidden)
		testExpect(t, env, http.MethodPut, "/api/sales-orders/"+soOtherID, map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-05", "customerId": custID, "version": soOtherVer,
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "2", "unitPrice": "150000"}},
		}, soOwnUser, http.StatusForbidden)
	})
}
