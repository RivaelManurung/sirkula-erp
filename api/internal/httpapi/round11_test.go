package httpapi_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"sirkula/api/internal/db"
)

func TestRound11Fixes(t *testing.T) {
	env := setupEnterpriseEnv(t, "round11", 54452)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	fin := testCreateUser(t, env, admin, "r11.fin", "r11.fin@sirkula.local", "Round11Pass123!", []string{"role-finance"}, []string{"branch-jkt"})
	gudang := testCreateUser(t, env, admin, "r11.gudang", "r11.gudang@sirkula.local", "Round11Pass123!", []string{"role-gudang"}, []string{"branch-jkt"})

	const br, whMain = "branch-jkt", "wh-jkt-utama"

	var adminID string
	if err := pool.QueryRow(ctx, `SELECT id FROM app_user WHERE email = $1`, env.adminEmail).Scan(&adminID); err != nil {
		t.Fatalf("find admin user: %v", err)
	}
	vendorID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "SUP-R11", "name": "Pemasok R11", "isSupplier": true, "branchId": br,
	}, admin)["id"].(string)
	custID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "CUS-R11", "name": "Pelanggan R11", "isCustomer": true, "branchId": br, "paymentTermId": "term-net30",
	}, admin)["id"].(string)
	var accCashID, expAccID, periodID, wh2ID string
	if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type IN ('cash','bank') AND is_group = false LIMIT 1`).Scan(&accCashID); err != nil {
		t.Fatalf("find cash account: %v", err)
	}
	bankAccID := testPostCreated(t, env, "/api/bank-accounts", map[string]any{
		"code": "BCA-R11", "name": "Bank BCA R11", "branchId": br, "accountId": accCashID,
		"bankName": "BCA", "accountNumber": "111222333", "active": true,
	}, admin)["id"].(string)
	bank2ID := testPostCreated(t, env, "/api/bank-accounts", map[string]any{
		"code": "MDR-R11", "name": "Bank Mandiri R11", "branchId": br, "accountId": accCashID,
		"bankName": "Mandiri", "accountNumber": "444555666", "active": true,
	}, admin)["id"].(string)
	if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE code = '5-2200' LIMIT 1`).Scan(&expAccID); err != nil {
		t.Fatalf("find expense account: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM accounting_period WHERE start_date <= '2026-12-15'::date AND end_date >= '2026-12-15'::date LIMIT 1`).Scan(&periodID); err != nil {
		t.Fatalf("find period: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM warehouse WHERE branch_id = $1 AND type = 'regular' AND id <> $2 LIMIT 1`, br, whMain).Scan(&wh2ID); err != nil {
		wh2 := testPostCreated(t, env, "/api/warehouses", map[string]any{
			"code": "WH-R11-02", "name": "Gudang R11 Kedua", "branchId": br, "type": "regular",
		}, admin)
		wh2ID = wh2["id"].(string)
	}

	t.Run("B02_A18_ApprovalEnrichmentAllDocTypes", func(t *testing.T) {

		// Create minimal source records for each doc type that previously failed or was missing.
		if _, err := pool.Exec(ctx, `
			INSERT INTO stock_disposal (id, branch_id, posting_date, reason, status, created_by)
			VALUES ('sd-r11', $1, '2026-12-14', 'Barang rusak uji B-02', 'pending_approval', $2)
		`, br, adminID); err != nil {
			t.Fatalf("insert stock_disposal: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO payment (id, branch_id, doc_date, posting_date, vendor_id, kind, bank_account_id, amount, notes, status, created_by)
			VALUES ('pay-r11-apr', $1, '2026-12-14', '2026-12-14', $2, 'payment', $3, 10000.00, 'Bayar pemasok R11', 'pending_approval', $4)
		`, br, vendorID, bankAccID, adminID); err != nil {
			t.Fatalf("insert payment: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO goods_receipt (id, branch_id, warehouse_id, doc_date, posting_date, vendor_id, notes, status, created_by)
			VALUES ('gr-r11-apr', $1, $2, '2026-12-14', '2026-12-14', $3, 'Terima barang R11', 'pending_approval', $4)
		`, br, whMain, vendorID, adminID); err != nil {
			t.Fatalf("insert goods_receipt: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO purchase_return (id, branch_id, warehouse_id, receipt_id, doc_date, posting_date, vendor_id, reason, status, created_by)
			VALUES ('pret-r11-apr', $1, $2, 'gr-r11-apr', '2026-12-14', '2026-12-14', $3, 'Retur barang R11', 'pending_approval', $4)
		`, br, whMain, vendorID, adminID); err != nil {
			t.Fatalf("insert purchase_return: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO debit_note (id, branch_id, doc_date, posting_date, vendor_id, direction, reason, status, created_by)
			VALUES ('dn-r11-apr', $1, '2026-12-14', '2026-12-14', $2, 'debit', 'Nota debit R11', 'pending_approval', $3)
		`, br, vendorID, adminID); err != nil {
			t.Fatalf("insert debit_note: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO cash_transfer (id, branch_id, from_bank_account_id, to_bank_account_id, doc_date, posting_date, amount, description, status, created_by)
			VALUES ('ct-r11-apr', $1, $2, $3, '2026-12-14', '2026-12-14', 50000.00, 'Transfer kas R11', 'pending_approval', $4)
		`, br, bankAccID, bank2ID, adminID); err != nil {
			t.Fatalf("insert cash_transfer: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO cash_transaction (id, branch_id, bank_account_id, doc_date, posting_date, direction, party_id, offset_account_id, amount, description, status, created_by)
			VALUES ('ctx-r11-apr', $1, $2, '2026-12-14', '2026-12-14', 'keluar', $3, $4, 25000.00, 'Kas keluar R11', 'pending_approval', $5)
		`, br, bankAccID, vendorID, expAccID, adminID); err != nil {
			t.Fatalf("insert cash_transaction: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO transfer_request (id, requester_branch_id, source_branch_id, from_warehouse_id, to_warehouse_id, doc_date, notes, status, requester_id, created_by)
			VALUES ('trq-r11-apr', $1, $1, $2, $3, '2026-12-14', 'Minta transfer R11', 'pending_approval', $4, $4)
		`, br, wh2ID, whMain, adminID); err != nil {
			t.Fatalf("insert transfer_request: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO customer_receipt (id, branch_id, doc_date, posting_date, customer_id, bank_account_id, amount, notes, status, created_by)
			VALUES ('cr-r11-apr', $1, '2026-12-14', '2026-12-14', $2, $3, 75000.00, 'Terima pelanggan R11', 'pending_approval', $4)
		`, br, custID, bankAccID, adminID); err != nil {
			t.Fatalf("insert customer_receipt: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO expense_claim (id, kind, branch_id, claimant_id, doc_date, posting_date, total_amount, grand_total, notes, status, created_by)
			VALUES ('ec-r11-apr', 'reimbursement', $1, $2, '2026-12-14', '2026-12-14', 30000.00, 30000.00, 'Klaim R11', 'pending_approval', $2)
		`, br, adminID); err != nil {
			t.Fatalf("insert expense_claim: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO payment_batch (id, branch_id, bank_account_id, payment_date, total_amount, notes, status, created_by)
			VALUES ('pb-r11-apr', $1, $2, '2026-12-14', 100000.00, 'Batch bayar R11', 'pending_approval', $3)
		`, br, bankAccID, adminID); err != nil {
			t.Fatalf("insert payment_batch: %v", err)
		}

		cases := []struct {
			aprID     string
			docType   string
			docID     string
			wantNote  string
			wantDate  string
			wantParty bool
		}{
			{"apr-r11-sd", "stock_disposal", "sd-r11", "Barang rusak uji B-02", "2026-12-14", false},
			{"apr-r11-pay", "payment", "pay-r11-apr", "Bayar pemasok R11", "2026-12-14", true},
			{"apr-r11-gr", "goods_receipt", "gr-r11-apr", "Terima barang R11", "2026-12-14", true},
			{"apr-r11-pret", "purchase_return", "pret-r11-apr", "Retur barang R11", "2026-12-14", true},
			{"apr-r11-dn", "debit_note", "dn-r11-apr", "Nota debit R11", "2026-12-14", true},
			{"apr-r11-ct", "cash_transfer", "ct-r11-apr", "Transfer kas R11", "2026-12-14", false},
			{"apr-r11-ctx", "cash_transaction", "ctx-r11-apr", "Kas keluar R11", "2026-12-14", true},
			{"apr-r11-trq", "transfer_request", "trq-r11-apr", "Minta transfer R11", "2026-12-14", false},
			{"apr-r11-cr", "customer_receipt", "cr-r11-apr", "Terima pelanggan R11", "2026-12-14", true},
			{"apr-r11-ec", "expense_claim", "ec-r11-apr", "Klaim R11", "2026-12-14", true},
			{"apr-r11-pb", "payment_batch", "pb-r11-apr", "Batch bayar R11", "2026-12-14", false},
		}

		for _, tc := range cases {
			if _, err := pool.Exec(ctx, `
				INSERT INTO approval_request (id, doc_type, doc_id, doc_number, branch_id, amount, required_role_id, on_approve_status, status, requested_by)
				VALUES ($1, $2, $3, $4, $5, 10000.00, 'role-finance', 'approved', 'menunggu', $6)
			`, tc.aprID, tc.docType, tc.docID, strings.ToUpper(tc.aprID), br, adminID); err != nil {
				t.Fatalf("insert approval_request %s: %v", tc.docType, err)
			}
			w := doCoreReq(t, env.router, http.MethodGet, "/api/approvals/"+tc.aprID, nil, admin, nil)
			if w.Code != http.StatusOK {
				t.Fatalf("GET /api/approvals/%s (%s): status %d body %s", tc.aprID, tc.docType, w.Code, w.Body.String())
			}
			var resp struct {
				Data struct {
					DocDate   string `json:"docDate"`
					DocStatus string `json:"docStatus"`
					Notes     string `json:"notes"`
					PartyName string `json:"partyName"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode %s: %v", tc.docType, err)
			}
			if resp.Data.DocDate != tc.wantDate {
				t.Fatalf("%s docDate = %q, want %q", tc.docType, resp.Data.DocDate, tc.wantDate)
			}
			if resp.Data.DocStatus != "pending_approval" {
				t.Fatalf("%s docStatus = %q, want pending_approval", tc.docType, resp.Data.DocStatus)
			}
			if resp.Data.Notes != tc.wantNote {
				t.Fatalf("%s notes = %q, want %q", tc.docType, resp.Data.Notes, tc.wantNote)
			}
			if tc.wantParty && strings.TrimSpace(resp.Data.PartyName) == "" {
				t.Fatalf("%s expected non-empty partyName", tc.docType)
			}
		}
	})

	t.Run("A04_RestockWarehouseDoesNotApplyGlobalMin", func(t *testing.T) {
		item := testPostCreated(t, env, "/api/items", map[string]any{
			"sku": "R11-RST-01", "name": "Barang Min Global", "itemType": "stock",
			"baseUomId": "uom-pcs",
		}, admin)
		itemID := item["id"].(string)
		if _, err := pool.Exec(ctx, `UPDATE item SET min_stock_qty = 500 WHERE id = $1`, itemID); err != nil {
			t.Fatalf("set min_stock_qty: %v", err)
		}

		// Global view (no warehouseId) includes the item with minStockQty 500
		wGlobal := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/restock-suggestions", nil, admin, nil)
		if wGlobal.Code != http.StatusOK {
			t.Fatalf("global restock status %d: %s", wGlobal.Code, wGlobal.Body.String())
		}
		var gResp struct {
			Data []struct {
				ItemID      string `json:"itemId"`
				Scope       string `json:"scope"`
				MinStockQty string `json:"minStockQty"`
			} `json:"data"`
		}
		if err := json.Unmarshal(wGlobal.Body.Bytes(), &gResp); err != nil {
			t.Fatalf("decode global restock: %v", err)
		}
		foundGlobal := false
		for _, r := range gResp.Data {
			if r.ItemID == itemID {
				foundGlobal = true
				if r.Scope != "global" || r.MinStockQty != "500.000000" {
					t.Fatalf("unexpected global suggestion: %+v", r)
				}
			}
		}
		if !foundGlobal {
			t.Fatalf("expected item %s in global restock suggestions", itemID)
		}

		// Filtered by a single warehouse: global min 500 must NOT be applied to that warehouse.
		wWH := doCoreReq(t, env.router, http.MethodGet, "/api/inventory/restock-suggestions?warehouseId="+whMain, nil, admin, nil)
		if wWH.Code != http.StatusOK {
			t.Fatalf("warehouse restock status %d: %s", wWH.Code, wWH.Body.String())
		}
		var whResp struct {
			Data []struct {
				ItemID      string `json:"itemId"`
				Scope       string `json:"scope"`
				MinStockQty string `json:"minStockQty"`
			} `json:"data"`
		}
		if err := json.Unmarshal(wWH.Body.Bytes(), &whResp); err != nil {
			t.Fatalf("decode warehouse restock: %v", err)
		}
		for _, r := range whResp.Data {
			if r.ItemID == itemID {
				t.Fatalf("global min stock must not surface item %s in single-warehouse view: %+v", itemID, r)
			}
		}
	})

	t.Run("B13_CSVExportIndonesianLabelsAndFormats", func(t *testing.T) {
		testPostCreated(t, env, "/api/items", map[string]any{
			"sku": "R11-CSV-01", "name": "Barang Ekspor CSV", "itemType": "stock",
			"baseUomId": "uom-pcs", "hasBatch": true, "hasSerial": false,
		}, admin)
		w := doCoreReq(t, env.router, http.MethodGet, "/api/exports/items?q=R11-CSV-01&format=csv", nil, admin, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("export items status %d: %s", w.Code, w.Body.String())
		}
		records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff"))).ReadAll()
		if err != nil || len(records) < 2 {
			t.Fatalf("parse items csv err=%v rows=%d", err, len(records))
		}
		row := strings.Join(records[1], "|")
		if strings.Contains(row, "|true|") || strings.Contains(row, "|false|") {
			t.Fatalf("items CSV still contains raw boolean: %s", row)
		}
		if !strings.Contains(row, "|Ya|") || !strings.Contains(row, "|Tidak|") || !strings.Contains(row, "|Stok|") {
			t.Fatalf("items CSV missing Indonesian labels: %s", row)
		}

		// Employees CSV: date must be DD-MM-YYYY and boolean Ya/Tidak
		wEmp := doCoreReq(t, env.router, http.MethodGet, "/api/exports/employees?format=csv", nil, admin, nil)
		if wEmp.Code != http.StatusOK {
			t.Fatalf("export employees status %d: %s", wEmp.Code, wEmp.Body.String())
		}
		empRows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(wEmp.Body.String(), "\ufeff"))).ReadAll()
		if err != nil {
			t.Fatalf("parse employees csv: %v", err)
		}
		isoDateRe := regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
		idDateRe := regexp.MustCompile(`^\d{2}-\d{2}-\d{4}$`)
		for i, r := range empRows[1:] {
			for _, cell := range r {
				if cell == "true" || cell == "false" {
					t.Fatalf("employees CSV row %d has raw boolean %q", i+1, cell)
				}
				if isoDateRe.MatchString(cell) {
					t.Fatalf("employees CSV row %d has ISO date %q", i+1, cell)
				}
			}
			// join_date is column index 5
			if len(r) > 5 && r[5] != "" && !idDateRe.MatchString(r[5]) {
				t.Fatalf("employees CSV row %d join_date %q not DD-MM-YYYY", i+1, r[5])
			}
		}
	})

	t.Run("B15_ClosingChecklistNoSpecCode", func(t *testing.T) {
		w := doCoreReq(t, env.router, http.MethodGet, "/api/closing/period-checklist?periodId="+periodID+"&branchId="+br, nil, admin, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("checklist status %d: %s", w.Code, w.Body.String())
		}
		body := w.Body.String()
		if strings.Contains(body, "INV-T06") {
			t.Fatalf("checklist still exposes spec code INV-T06: %s", body)
		}
		if strings.Contains(body, "Saldo opening_clearing") {
			t.Fatalf("checklist still exposes raw term opening_clearing: %s", body)
		}
	})

	t.Run("C12_PaymentCreateUpdateAudit", func(t *testing.T) {
		pay := testPostCreated(t, env, "/api/payments", map[string]any{
			"branchId": br, "vendorId": vendorID, "bankAccountId": bankAccID,
			"kind": "advance", "docDate": "2026-12-15", "postingDate": "2026-12-15",
			"amount": "250000.00", "notes": "Uji audit create",
		}, fin)
		payID := pay["id"].(string)
		ver := testInt(t, pay, "version")

		var createCount int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'payment' AND entity_id = $1 AND action = 'payment_create'`, payID).Scan(&createCount); err != nil {
			t.Fatalf("query payment_create audit: %v", err)
		}
		if createCount != 1 {
			t.Fatalf("payment_create audit count = %d, want 1", createCount)
		}

		wUpd := doCoreReq(t, env.router, http.MethodPut, "/api/payments/"+payID, map[string]any{
			"version": ver, "bankAccountId": bankAccID,
			"docDate": "2026-12-15", "postingDate": "2026-12-15",
			"amount": "300000.00", "notes": "Uji audit update",
		}, fin, nil)
		if wUpd.Code != http.StatusOK {
			t.Fatalf("update payment status %d: %s", wUpd.Code, wUpd.Body.String())
		}
		var updateCount int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'payment' AND entity_id = $1 AND action = 'payment_update'`, payID).Scan(&updateCount); err != nil {
			t.Fatalf("query payment_update audit: %v", err)
		}
		if updateCount != 1 {
			t.Fatalf("payment_update audit count = %d, want 1", updateCount)
		}
	})

	t.Run("C18_StockTransferListHasVariance", func(t *testing.T) {
		item := testPostCreated(t, env, "/api/items", map[string]any{
			"sku": "R11-TRF-01", "name": "Barang Transfer R11", "itemType": "stock", "baseUomId": "uom-pcs",
		}, admin)
		itemID := item["id"].(string)

		// Opening stock 10 pcs at whMain
		op := testPostCreated(t, env, "/api/stock-openings", map[string]any{
			"branchId": br, "postingDate": "2026-12-28",
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": whMain, "uomId": "uom-pcs", "qty": "10", "unitCost": "1000.00"}},
		}, gudang)
		testPost(t, env, "/api/stock-openings/"+op["id"].(string)+"/post", map[string]any{"version": testInt(t, op, "version")}, gudang)

		// Transfer 1: dispatch 5, receive 3 (variance)
		trVar := testPostCreated(t, env, "/api/stock-transfers", map[string]any{
			"sourceWarehouseId": whMain, "destWarehouseId": wh2ID,
			"docDate": "2026-12-28", "postingDate": "2026-12-28",
			"lines": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "5"}},
		}, gudang)
		trVarID := trVar["id"].(string)
		trVar = testPost(t, env, "/api/stock-transfers/"+trVarID+"/dispatch", map[string]any{"version": testInt(t, trVar, "version")}, gudang)
		lineVarID := trVar["lines"].([]any)[0].(map[string]any)["id"].(string)
		testPost(t, env, "/api/stock-transfers/"+trVarID+"/receive", map[string]any{
			"version": testInt(t, trVar, "version"), "postingDate": "2026-12-28",
			"lines": []map[string]any{{"lineId": lineVarID, "receivedBaseQty": "3"}},
		}, gudang)

		// Transfer 2: dispatch 2, receive 2 (no variance)
		trOK := testPostCreated(t, env, "/api/stock-transfers", map[string]any{
			"sourceWarehouseId": whMain, "destWarehouseId": wh2ID,
			"docDate": "2026-12-28", "postingDate": "2026-12-28",
			"lines": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "2"}},
		}, gudang)
		trOKID := trOK["id"].(string)
		trOK = testPost(t, env, "/api/stock-transfers/"+trOKID+"/dispatch", map[string]any{"version": testInt(t, trOK, "version")}, gudang)
		lineOKID := trOK["lines"].([]any)[0].(map[string]any)["id"].(string)
		testPost(t, env, "/api/stock-transfers/"+trOKID+"/receive", map[string]any{
			"version": testInt(t, trOK, "version"), "postingDate": "2026-12-28",
			"lines": []map[string]any{{"lineId": lineOKID, "receivedBaseQty": "2"}},
		}, gudang)

		wList := doCoreReq(t, env.router, http.MethodGet, "/api/stock-transfers?limit=50", nil, gudang, nil)
		if wList.Code != http.StatusOK {
			t.Fatalf("list transfers status %d: %s", wList.Code, wList.Body.String())
		}
		var listResp struct {
			Data []struct {
				ID          string `json:"id"`
				HasVariance bool   `json:"hasVariance"`
			} `json:"data"`
		}
		if err := json.Unmarshal(wList.Body.Bytes(), &listResp); err != nil {
			t.Fatalf("decode transfers: %v", err)
		}
		got := map[string]bool{}
		for _, r := range listResp.Data {
			got[r.ID] = r.HasVariance
		}
		if !got[trVarID] {
			t.Fatalf("transfer %s expected hasVariance=true", trVarID)
		}
		if got[trOKID] {
			t.Fatalf("transfer %s expected hasVariance=false", trOKID)
		}
	})

	t.Run("C15_ExpenseClaimDraftCancelAndDelete", func(t *testing.T) {
		mkClaim := func(note string) map[string]any {
			return testPostCreated(t, env, "/api/expense-claims", map[string]any{
				"branchId": br, "kind": "reimbursement",
				"docDate": "2026-12-15", "postingDate": "2026-12-15",
				"employeeId": adminID, "notes": note,
				"lines": []map[string]any{
					{"expenseAccountId": expAccID, "description": note, "amount": "15000.00"},
				},
			}, fin)
		}

		// 1. Cancel draft claim without touching ledger
		c1 := mkClaim("Uji batal draf C-15")
		c1ID := c1["id"].(string)
		cancelled := testPost(t, env, "/api/expense-claims/"+c1ID+"/cancel", map[string]any{
			"version": testInt(t, c1, "version"), "reason": "Salah input",
		}, fin)
		if cancelled["status"] != "cancelled" {
			t.Fatalf("expected cancelled status, got %v", cancelled["status"])
		}
		var jeCount int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entry WHERE source_type = 'expense_claim' AND source_id = $1`, c1ID).Scan(&jeCount); err != nil {
			t.Fatalf("count journal entries: %v", err)
		}
		if jeCount != 0 {
			t.Fatalf("cancelling draft claim created %d journal entries, want 0", jeCount)
		}

		// 2. Delete draft claim permanently without touching ledger
		c2 := mkClaim("Uji hapus draf C-15")
		c2ID := c2["id"].(string)
		wDel := doCoreReq(t, env.router, http.MethodDelete, "/api/expense-claims/"+c2ID, nil, fin, nil)
		if wDel.Code != http.StatusOK {
			t.Fatalf("delete draft claim status %d: %s", wDel.Code, wDel.Body.String())
		}
		wGet := doCoreReq(t, env.router, http.MethodGet, "/api/expense-claims/"+c2ID, nil, fin, nil)
		if wGet.Code != http.StatusNotFound {
			t.Fatalf("expected 404 after deleting draft claim, got %d", wGet.Code)
		}

		// 3. Reject DELETE on non-draft claim
		wDelCancelled := doCoreReq(t, env.router, http.MethodDelete, "/api/expense-claims/"+c1ID, nil, fin, nil)
		if wDelCancelled.Code != http.StatusConflict {
			t.Fatalf("expected 409 deleting non-draft claim, got %d: %s", wDelCancelled.Code, wDelCancelled.Body.String())
		}
		_ = fmt.Sprintf("done")
	})
}
