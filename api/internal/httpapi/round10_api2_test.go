package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sirkula/api/internal/db"
)

func TestRound10API2Fixes(t *testing.T) {
	env := setupEnterpriseEnv(t, "round10_api2", 54451)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	gudang := testCreateUser(t, env, admin, "r10b.gudang", "r10b.gudang@sirkula.local", "Round10Pass123!", []string{"role-gudang"}, []string{"branch-jkt"})
	fin := testCreateUser(t, env, admin, "r10b.fin", "r10b.fin@sirkula.local", "Round10Pass123!", []string{"role-finance"}, []string{"branch-jkt"})
	salesUser := testCreateUser(t, env, admin, "r10b.sales", "r10b.sales@sirkula.local", "Round10Pass123!", []string{"role-sales"}, []string{"branch-jkt"})
	salesMgr := testCreateUser(t, env, admin, "r10b.smgr", "r10b.smgr@sirkula.local", "Round10Pass123!", []string{"role-manajer_penjualan"}, []string{"branch-jkt"})
	buyer := testCreateUser(t, env, admin, "r10b.buyer", "r10b.buyer@sirkula.local", "Round10Pass123!", []string{"role-pembelian"}, []string{"branch-jkt"})

	const br, whMain = "branch-jkt", "wh-jkt-utama"

	t.Run("C01_C06_B22_SeedAccountMappings", func(t *testing.T) {
		check := func(scopeKey, mappingKey, wantCode string) {
			t.Helper()
			var got string
			err := pool.QueryRow(ctx, `
				SELECT a.code FROM account_mapping m
				JOIN account a ON a.id = m.account_id
				WHERE m.scope_type = 'transaction' AND m.scope_key = $1 AND m.mapping_key = $2
			`, scopeKey, mappingKey).Scan(&got)
			if err != nil {
				t.Fatalf("missing mapping %s.%s: %v", scopeKey, mappingKey, err)
			}
			if got != wantCode {
				t.Fatalf("mapping %s.%s = %s, want %s", scopeKey, mappingKey, got, wantCode)
			}
		}
		check("inventory", "variance_account", "5-2900")
		check("production", "labor_applied_account", "5-1140")
		check("closing", "retained_earnings", "3-2000")
		check("petty_cash", "cash_variance", "5-9000")
		check("petty_cash", "reimbursement_payable", "2-1440")
	})

	t.Run("C01_ExpenseClaimWithoutFundUsesReimbursementPayable", func(t *testing.T) {
		var expAccID, adminUserID string
		if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE code = '5-2200' LIMIT 1`).Scan(&expAccID); err != nil {
			t.Fatalf("find expense acc: %v", err)
		}
		if err := pool.QueryRow(ctx, `SELECT id FROM app_user WHERE email = $1`, env.adminEmail).Scan(&adminUserID); err != nil {
			t.Fatalf("find admin user: %v", err)
		}
		claim := testPostCreated(t, env, "/api/expense-claims", map[string]any{
			"branchId":    br,
			"kind":        "reimbursement",
			"docDate":     "2026-12-10",
			"postingDate": "2026-12-10",
			"employeeId":  adminUserID,
			"notes":       "Reimbursement R10",
			"lines": []map[string]any{
				{"expenseAccountId": expAccID, "description": "Tol", "amount": "150000.00"},
			},
		}, admin)
		claimID := claim["id"].(string)
		submitted := testPost(t, env, "/api/expense-claims/"+claimID+"/submit", map[string]any{"version": testInt(t, claim, "version")}, admin)
		approved := testPost(t, env, "/api/expense-claims/"+claimID+"/approve", map[string]any{"version": testInt(t, submitted, "version")}, fin)
		posted := testPost(t, env, "/api/expense-claims/"+claimID+"/post", map[string]any{"version": testInt(t, approved, "version")}, fin)
		jeID, _ := posted["journalEntryId"].(string)
		if jeID == "" {
			t.Fatalf("expected journalEntryId on posted claim: %+v", posted)
		}
		var creditCode string
		if err := pool.QueryRow(ctx, `
			SELECT a.code FROM journal_line jl JOIN account a ON a.id = jl.account_id
			WHERE jl.entry_id = $1 AND jl.credit > 0 LIMIT 1
		`, jeID).Scan(&creditCode); err != nil {
			t.Fatalf("query credit line: %v", err)
		}
		if creditCode != "2-1440" {
			t.Fatalf("expense claim credited %s, want 2-1440", creditCode)
		}

		// Removing the mapping must return 400 instead of falling back to 5-1100.
		if _, err := pool.Exec(ctx, `DELETE FROM account_mapping WHERE scope_key = 'petty_cash' AND mapping_key = 'reimbursement_payable'`); err != nil {
			t.Fatalf("delete mapping: %v", err)
		}
		claim2 := testPostCreated(t, env, "/api/expense-claims", map[string]any{
			"branchId":    br,
			"kind":        "reimbursement",
			"docDate":     "2026-12-11",
			"postingDate": "2026-12-11",
			"employeeId":  adminUserID,
			"lines": []map[string]any{
				{"expenseAccountId": expAccID, "description": "Parkir", "amount": "50000.00"},
			},
		}, admin)
		id2 := claim2["id"].(string)
		sub2 := testPost(t, env, "/api/expense-claims/"+id2+"/submit", map[string]any{"version": testInt(t, claim2, "version")}, admin)
		app2 := testPost(t, env, "/api/expense-claims/"+id2+"/approve", map[string]any{"version": testInt(t, sub2, "version")}, fin)
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/expense-claims/"+id2+"/post", map[string]any{"version": testInt(t, app2, "version")}, fin, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when reimbursement_payable mapping missing, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("A03_RejectStockCountWithoutCounts", func(t *testing.T) {
		itemID := testPostCreated(t, env, "/api/items", map[string]any{
			"sku": "R10-OPN-01", "name": "Item Opname", "itemType": "stock", "baseUomId": "uom-pcs",
		}, admin)["id"].(string)
		sc := testPostCreated(t, env, "/api/stock-counts", map[string]any{
			"branchId": br, "warehouseId": whMain, "postingDate": "2026-12-12",
			"lines": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs"}},
		}, gudang)
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/stock-counts/"+sc["id"].(string)+"/post", map[string]any{"version": testInt(t, sc, "version")}, gudang, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 posting stock count with no countedBaseQty, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("A04_RestockSuggestionsScopeAndWarehouses", func(t *testing.T) {
		// Create quarantine warehouse (should be excluded).
		testPostCreated(t, env, "/api/warehouses", map[string]any{
			"code": "WH-JKT-QUAR-R10", "name": "Karantina R10", "branchId": br, "type": "quarantine", "isActive": true,
		}, admin)
		itemID := testPostCreated(t, env, "/api/items", map[string]any{
			"sku": "R10-RST-01", "name": "Item Restock R10", "itemType": "stock", "baseUomId": "uom-pcs",
		}, admin)["id"].(string)
		if _, err := pool.Exec(ctx, `UPDATE item SET min_stock_qty = 500, reorder_qty = 600, max_stock_qty = 0 WHERE id = $1`, itemID); err != nil {
			t.Fatalf("update item min stock: %v", err)
		}
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/restock-suggestions?branchId="+br, nil, gudang, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET restock-suggestions: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		matches := 0
		for _, row := range out.Data {
			if row["itemId"] == itemID {
				matches++
				if row["scope"] != "global" {
					t.Fatalf("expected scope=global, got %v", row["scope"])
				}
				if row["suggestedQty"] != "600.000000" {
					t.Fatalf("expected suggestedQty=600.000000 (reorderQty), got %v", row["suggestedQty"])
				}
			}
			if row["warehouseName"] == "Karantina R10" {
				t.Fatalf("quarantine warehouse must be excluded: %+v", row)
			}
		}
		if matches != 1 {
			t.Fatalf("expected exactly 1 global restock row for item, got %d", matches)
		}
	})

	t.Run("B20_PettyCashCustodianOptions", func(t *testing.T) {
		// Finance must NOT access full /api/users list.
		rUsers := doCoreReq(t, env.router, http.MethodGet, "/api/users", nil, fin, nil)
		if rUsers.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for finance on /api/users, got %d", rUsers.Code)
		}
		rOpt := doCoreReq(t, env.router, http.MethodGet, "/api/petty-cash-funds/custodian-options?branchId="+br, nil, fin, nil)
		if rOpt.Code != http.StatusOK {
			t.Fatalf("expected 200 on custodian-options, got %d: %s", rOpt.Code, rOpt.Body.String())
		}
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rOpt.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(out.Data) == 0 {
			t.Fatalf("expected non-empty custodian options")
		}
		for _, u := range out.Data {
			if _, hasRoles := u["roles"]; hasRoles {
				t.Fatalf("custodian-options must not leak roles: %+v", u)
			}
		}
	})

	t.Run("B17_PivotMetadata", func(t *testing.T) {
		data := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/reports/pivot?source=sales&rowDim=branch&colDim=month&metric=amount&from=2026-01-01&to=2026-12-31", nil, fin, nil), http.StatusOK)
		if data["metricLabel"] == "" || data["metricLabel"] == nil {
			t.Fatalf("expected metricLabel on pivot sales response: %+v", data)
		}
		if data["basisNote"] == "" || data["basisNote"] == nil {
			t.Fatalf("expected basisNote on pivot sales response: %+v", data)
		}
	})

	t.Run("B02_B03_B04_C13_C17_A31", func(t *testing.T) {
		// Create supplier & customer & stock item for PO/GR/SO/Invoice checks.
		sup := testPostCreated(t, env, "/api/parties", map[string]any{
			"code": "SUP-R10", "name": "Pemasok R10", "isSupplier": true, "branchId": br,
		}, admin)["id"].(string)
		cust := testPostCreated(t, env, "/api/parties", map[string]any{
			"code": "CUS-R10", "name": "Pelanggan R10", "isCustomer": true, "branchId": br, "paymentTermId": "term-net30",
		}, admin)["id"].(string)
		item := testPostCreated(t, env, "/api/items", map[string]any{
			"sku": "R10-DOC-01", "name": "Barang Dok R10", "itemType": "stock", "baseUomId": "uom-pcs",
		}, admin)["id"].(string)

		// Opening stock so SO/invoice can post cleanly.
		op := testPostCreated(t, env, "/api/stock-openings", map[string]any{
			"branchId": br, "postingDate": "2026-12-01",
			"lines": []map[string]any{{"itemId": item, "warehouseId": whMain, "qty": "50", "unitCost": "1000"}},
		}, gudang)
		testPost(t, env, "/api/stock-openings/"+op["id"].(string)+"/post", map[string]any{"version": testInt(t, op, "version")}, gudang)

		// A-31: SO dated 2026-08-15 should get number with 2608.
		so := testPostCreated(t, env, "/api/sales-orders", map[string]any{
			"branchId": br, "customerId": cust, "docDate": "2026-08-15", "warehouseId": whMain,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "2", "unitPrice": "100000"}},
		}, salesUser)
		soPosted := testPost(t, env, "/api/sales-orders/"+so["id"].(string)+"/post", map[string]any{"version": testInt(t, so, "version")}, salesMgr)
		soNum, _ := soPosted["docNumber"].(string)
		if !strings.Contains(soNum, "2608") {
			t.Fatalf("expected SO docNumber to use docDate 2026-08 (2608), got %q", soNum)
		}

		// B-02: approval request on PO carries partyName & docDate.
		po := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId": br, "vendorId": sup, "docDate": "2026-12-05", "warehouseId": whMain,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000"}},
		}, buyer)
		testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		var arID string
		if err := pool.QueryRow(ctx, `
			INSERT INTO approval_request (id, doc_type, doc_id, doc_number, branch_id, amount, required_role_id, on_approve_status, status, requested_by)
			VALUES ('apr-r10-b02', 'purchase_order', $1, $2, $3, 100000, 'role-pemilik', 'approved', 'menunggu', (SELECT id FROM app_user WHERE email = $4 LIMIT 1))
			RETURNING id
		`, po["id"].(string), po["number"], br, env.adminEmail).Scan(&arID); err != nil {
			t.Fatalf("insert approval_request: %v", err)
		}
		apr := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/approvals/"+arID, nil, admin, nil), http.StatusOK)
		if apr["partyName"] != "Pemasok R10" || apr["docDate"] != "2026-12-05" {
			t.Fatalf("expected partyName='Pemasok R10' docDate='2026-12-05', got partyName=%v docDate=%v", apr["partyName"], apr["docDate"])
		}

		// C-13: warehouse can read document-chain for goods_receipt without 403 and without vendor_bill nodes.
		gr := testPostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId": br, "vendorId": sup, "poId": po["id"].(string), "docDate": "2026-12-06", "postingDate": "2026-12-06", "warehouseId": whMain,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qtyReceived": "5", "unitCost": "10000"}},
		}, gudang)
		recChain := doCoreReq(t, env.router, http.MethodGet, "/api/document-chain/goods_receipt/"+gr["id"].(string), nil, gudang, nil)
		if recChain.Code != http.StatusOK {
			t.Fatalf("expected 200 for warehouse on goods_receipt document-chain, got %d: %s", recChain.Code, recChain.Body.String())
		}
		var chainOut struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(recChain.Body.Bytes(), &chainOut); err != nil {
			t.Fatalf("unmarshal chain: %v", err)
		}
		for _, n := range chainOut.Data {
			if n["type"] == "vendor_bill" || n["type"] == "payment" || n["type"] == "debit_note" {
				t.Fatalf("warehouse must not see financial chain node: %+v", n)
			}
		}

		// B-03: unification slip derives DPP from payment_deduction and rate_percent.
		var wtID string
		if err := pool.QueryRow(ctx, `SELECT id FROM withholding_tax WHERE rate_percent = 2 LIMIT 1`).Scan(&wtID); err != nil {
			wtID = "wt-r10-pph23"
			if _, err := pool.Exec(ctx, `
				INSERT INTO withholding_tax (id, code, name, rate_percent, account_id, effective_from, active)
				VALUES ($1, 'R10-PPH23', 'PPh 23 2%', 2.0000, (SELECT id FROM account WHERE code = '2-1310' LIMIT 1), '2025-01-01', true)
			`, wtID); err != nil {
				t.Fatalf("insert withholding_tax: %v", err)
			}
		}
		var bankID string
		if err := pool.QueryRow(ctx, `SELECT id FROM bank_account LIMIT 1`).Scan(&bankID); err != nil {
			t.Fatalf("find bank account: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO payment (id, number, branch_id, vendor_id, bank_account_id, doc_date, posting_date, kind, amount, status, created_by)
			VALUES ('pay-r10-b03', 'PAY-R10-B03', $1, $2, $3, '2026-12-10', '2026-12-10', 'payment', 98000, 'posted', (SELECT id FROM app_user WHERE email = $4 LIMIT 1))
		`, br, sup, bankID, env.adminEmail); err != nil {
			t.Fatalf("insert payment: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO payment_deduction (id, payment_id, line_no, deduction_type, account_id, withholding_type_id, amount, description)
			VALUES ('pd-r10-b03', 'pay-r10-b03', 1, 'pph', (SELECT id FROM account WHERE code = '2-1310' LIMIT 1), $1, 2000.00, 'PPh 23 R10')
		`, wtID); err != nil {
			t.Fatalf("insert payment_deduction: %v", err)
		}
		recUni := doCoreReq(t, env.router, http.MethodGet, "/api/tax/unification?period=2026-12&branchId="+br, nil, fin, nil)
		if recUni.Code != http.StatusOK {
			t.Fatalf("GET unification: %d %s", recUni.Code, recUni.Body.String())
		}
		var uniOut struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(recUni.Body.Bytes(), &uniOut); err != nil {
			t.Fatalf("unmarshal unification: %v", err)
		}
		foundUni := false
		for _, s := range uniOut.Data {
			if s["id"] == "pd-r10-b03" {
				foundUni = true
				if s["baseAmount"] != "100000.00" {
					t.Fatalf("expected derived baseAmount=100000.00, got %v", s["baseAmount"])
				}
			}
		}
		if !foundUni {
			t.Fatalf("expected pd-r10-b03 in unification slips: %+v", uniOut.Data)
		}

		// B-04: e-Faktur returns DPP from sum(sales_invoice_line.tax_base) plus netAmount.
		if _, err := pool.Exec(ctx, `UPDATE sales_setting SET require_so_before_invoice = false, require_delivery_before_invoice = false WHERE id = 'default'`); err != nil {
			t.Fatalf("update sales_setting: %v", err)
		}
		inv := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
			"branchId": br, "customerId": cust, "docDate": "2026-12-10", "postingDate": "2026-12-10", "warehouseId": whMain,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "1", "unitPrice": "195000", "taxCodeId": "tax-ppn-umum"}},
		}, fin)
		testPost(t, env, "/api/sales-invoices/"+inv["id"].(string)+"/post", map[string]any{"version": testInt(t, inv, "version")}, fin)
		recEF := doCoreReq(t, env.router, http.MethodGet, "/api/tax/efaktur?period=2026-12&branchId="+br, nil, fin, nil)
		if recEF.Code != http.StatusOK {
			t.Fatalf("GET efaktur: %d %s", recEF.Code, recEF.Body.String())
		}
		var efOut struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(recEF.Body.Bytes(), &efOut); err != nil {
			t.Fatalf("unmarshal efaktur: %v", err)
		}
		foundEF := false
		for _, r := range efOut.Data {
			if r["invoiceId"] == inv["id"].(string) {
				foundEF = true
				if r["dpp"] != "178750.00" {
					t.Fatalf("expected DPP nilai lain 178750.00 (11/12 of 195000), got %v", r["dpp"])
				}
				if r["netAmount"] != "195000.00" {
					t.Fatalf("expected netAmount 195000.00, got %v", r["netAmount"])
				}
			}
		}
		if !foundEF {
			t.Fatalf("expected posted invoice in efaktur list")
		}

		// C-17: stock card resolves docNumber for mfg_material_issue.
		if _, err := pool.Exec(ctx, `
			INSERT INTO mfg_bom (id, branch_id, code, item_id, bom_version, output_qty, uom_id, status, created_by)
			VALUES ('bom-r10-c17', $1, 'BOM-R10-C17', $2, 1, 1, 'uom-pcs', 'active', (SELECT id FROM app_user WHERE email = $3 LIMIT 1))
		`, br, item, env.adminEmail); err != nil {
			t.Fatalf("insert bom: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO mfg_work_order (id, doc_no, branch_id, item_id, bom_id, bom_version, uom_id, planned_qty, status, source_warehouse_id, target_warehouse_id, posting_date, created_by)
			VALUES ('wo-r10-c17', 'WO-R10-C17', $1, $2, 'bom-r10-c17', 1, 'uom-pcs', 1, 'released', $3, $3, '2026-12-10', (SELECT id FROM app_user WHERE email = $4 LIMIT 1))
		`, br, item, whMain, env.adminEmail); err != nil {
			t.Fatalf("insert work order: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO mfg_material_issue (id, doc_no, branch_id, work_order_id, warehouse_id, posting_date, is_backflush, total_cost, status, created_by)
			VALUES ('mi-r10-c17', 'MI-R10-C17', $1, 'wo-r10-c17', $2, '2026-12-11', false, 1000, 'posted', (SELECT id FROM app_user WHERE email = $3 LIMIT 1))
		`, br, whMain, env.adminEmail); err != nil {
			t.Fatalf("insert material issue: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO stock_ledger (id, branch_id, item_id, warehouse_id, posting_date, posting_at, source_type, source_id, source_line_id, qty_delta, unit_cost, value_delta, created_by)
			VALUES ('sl-r10-c17', $1, $2, $3, '2026-12-11', now(), 'mfg_material_issue', 'mi-r10-c17', 'mil-1', -1, 1000, -1000, 'seed')
		`, br, item, whMain); err != nil {
			t.Fatalf("insert stock_ledger: %v", err)
		}
		recCard := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/card?itemId="+item, nil, gudang, nil)
		if recCard.Code != http.StatusOK {
			t.Fatalf("GET stock card: %d %s", recCard.Code, recCard.Body.String())
		}
		var cardOut struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(recCard.Body.Bytes(), &cardOut); err != nil {
			t.Fatalf("unmarshal card: %v", err)
		}
		foundMI := false
		for _, r := range cardOut.Data {
			if r["sourceId"] == "mi-r10-c17" {
				foundMI = true
				if r["docNumber"] != "MI-R10-C17" {
					t.Fatalf("expected docNumber=MI-R10-C17, got %v", r["docNumber"])
				}
			}
		}
		if !foundMI {
			t.Fatalf("expected mi-r10-c17 in stock card")
		}
	})
}
