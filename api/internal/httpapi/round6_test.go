package httpapi_test

import (
	"context"
	"net/http"
	"sirkula/api/internal/shared"
	"testing"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/db"
)

func TestRound6D08AndD20SubcontractAndTrace(t *testing.T) {
	env := setupEnterpriseEnv(t, "r6d08", 54431)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	mkUser := func(name, role, branch string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "Round6Pass123!", []string{role}, []string{branch})
	}
	prodRoleID := testCount(t, pool, `SELECT id FROM role WHERE code = 'produksi'`)
	gudangRoleID := testCount(t, pool, `SELECT id FROM role WHERE code = 'gudang'`)
	prodA := testCreateUser(t, env, admin, "Prod R6 A", "r6.proda@sirkula.local", "Round6Pass123!", []string{prodRoleID, gudangRoleID}, []string{"branch-jkt"})
	gudangA := mkUser("r6.gudanga", gudangRoleID, "branch-jkt")
	branchB := testCount(t, pool, `SELECT id FROM branch WHERE code <> 'JKT' ORDER BY code LIMIT 1`)
	prodB := mkUser("r6.prodb", prodRoleID, branchB)

	const brA = "branch-jkt"
	today := shared.TodayDate(shared.DefaultTimezone)

	// Resolve accounts for warehouses & subcontract expense (same mapping convention as manufacturing_test.go).
	var rmAccID, wipSubAccID, fgAccID, expAccID string
	rmAccID = testCount(t, pool, `SELECT account_id FROM account_mapping WHERE scope_type='transaction' AND scope_key='inventory' AND mapping_key='stock_account'`)
	fgAccID = rmAccID
	_, _ = pool.Exec(ctx, `
		INSERT INTO account (id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen)
		VALUES
			('acc-r6-wip', '1320', 'Barang Dalam Proses R6', 'asset', 'stock', false, 'IDR', 'operating', true, false),
			('acc-r6-sub', '5240', 'Beban Jasa Subkontrak R6', 'expense', 'expense', false, 'IDR', 'operating', true, false)
		ON CONFLICT (code) DO NOTHING
	`)
	wipSubAccID = testCount(t, pool, `SELECT id FROM account WHERE code = '1320'`)
	expAccID = testCount(t, pool, `SELECT id FROM account WHERE code = '5240'`)
	_, _ = pool.Exec(ctx, `
		INSERT INTO account_mapping (id, scope_type, scope_key, mapping_key, account_id, notes)
		VALUES ('map-r6-sub', 'transaction', 'production', 'subcontract_expense_account', $1, 'test'),
		       ('map-r6-wip', 'transaction', 'production', 'wip_account', $2, 'test')
		ON CONFLICT (scope_type, scope_key, mapping_key) DO UPDATE SET account_id = EXCLUDED.account_id
	`, expAccID, wipSubAccID)

	whSrc := testPostCreated(t, env, "/api/warehouses", map[string]any{
		"code": "GDG-R6-RM", "name": "Gudang Bahan R6", "branchId": brA, "type": "regular", "stockAccountId": rmAccID,
	}, admin)["id"].(string)
	whVendor := testPostCreated(t, env, "/api/warehouses", map[string]any{
		"code": "GDG-R6-SUB", "name": "Gudang Vendor R6", "branchId": brA, "type": "regular", "stockAccountId": wipSubAccID,
	}, admin)["id"].(string)
	whFG := testPostCreated(t, env, "/api/warehouses", map[string]any{
		"code": "GDG-R6-FG", "name": "Gudang Hasil R6", "branchId": brA, "type": "regular", "stockAccountId": fgAccID,
	}, admin)["id"].(string)

	vendorID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "VND-R6-01", "name": "CV Maklon R6", "isSupplier": true, "isCustomer": false,
	}, admin)["id"].(string)
	itemRM := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R6-RM-01", "name": "Kain Katun R6", "itemType": "stock", "baseUomId": "uom-pcs", "hasBatch": true,
	}, admin)["id"].(string)
	itemFG := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R6-FG-01", "name": "Kemeja Jadi R6", "itemType": "stock", "baseUomId": "uom-pcs", "hasBatch": true,
	}, admin)["id"].(string)

	// Opening stock for raw material with batch R6-LOT-A: 20 pcs @ Rp 10.000
	adj := testPostCreated(t, env, "/api/stock-adjustments", map[string]any{
		"branchId": brA, "docDate": today, "postingDate": today, "reason": "Stok awal bahan R6",
		"lines": []map[string]any{{
			"itemId": itemRM, "warehouseId": whSrc, "uomId": "uom-pcs", "qtyDelta": "20", "unitCost": "10000",
			"allocations": []map[string]any{{"batchNo": "R6-LOT-A", "baseQty": "20"}},
		}},
	}, gudangA)
	mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments/"+adj["id"].(string)+"/post", map[string]any{"version": testInt(t, adj, "version")}, gudangA, nil), http.StatusOK)

	var batchRMID string
	if err := pool.QueryRow(ctx, `SELECT id FROM batch WHERE item_id = $1 AND batch_no = 'R6-LOT-A'`, itemRM).Scan(&batchRMID); err != nil {
		t.Fatalf("find rm batch: %v", err)
	}

	// Create subcontract order: planned 10 FG, 20 RM, serviceFee 50.000
	sub := testPostCreated(t, env, "/api/mfg/subcontract-orders", map[string]any{
		"branchId": brA, "vendorId": vendorID, "outputItemId": itemFG, "plannedOutputQty": "10",
		"sourceWarehouseId": whSrc, "vendorWarehouseId": whVendor, "targetWarehouseId": whFG,
		"serviceFee": "50000", "postingDate": today,
		"materials": []map[string]any{{"itemId": itemRM, "uomId": "uom-pcs", "plannedQty": "20"}},
	}, prodA)
	subID := sub["id"].(string)

	// Send 20 pcs batch R6-LOT-A
	sendRec := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/subcontract-orders/"+subID+"/send", map[string]any{
		"postingDate": today,
		"materials": []map[string]any{{
			"itemId": itemRM, "qty": "20",
			"allocations": []map[string]any{{"batchId": batchRMID, "batchNo": "R6-LOT-A", "baseQty": "20"}},
		}},
	}, prodA, map[string]string{"Idempotency-Key": "r6-sub-send-1"})
	mustDataMap(t, sendRec, http.StatusOK)

	// Return 4 pcs back to source warehouse (idempotent, branch-checked)
	t.Run("D08_ReturnMaterials_AuthBranchIdempotentStockJournal", func(t *testing.T) {
		// Wrong branch user rejected
		recB := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/subcontract-orders/"+subID+"/return-materials", map[string]any{
			"postingDate": today,
			"lines":       []map[string]any{{"itemId": itemRM, "qty": "4", "batchId": batchRMID}},
		}, prodB, map[string]string{"Idempotency-Key": "r6-sub-ret-b"})
		if recB.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for other branch, got %d: %s", recB.Code, recB.Body.String())
		}

		// Valid return
		retRec := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/subcontract-orders/"+subID+"/return-materials", map[string]any{
			"postingDate": today, "notes": "Sisa bahan uji",
			"lines": []map[string]any{{"itemId": itemRM, "qty": "4", "batchId": batchRMID}},
		}, prodA, map[string]string{"Idempotency-Key": "r6-sub-ret-1"})
		retData := mustDataMap(t, retRec, http.StatusOK)

		mats := retData["materials"].([]any)
		m0 := mats[0].(map[string]any)
		if got, _ := decimal.NewFromString(m0["returnedQty"].(string)); !got.Equal(decimal.NewFromInt(4)) {
			t.Fatalf("expected returnedQty=4, got %s", got.String())
		}

		// Check stock balances: source=4, vendor=16
		var srcQty, vndQty string
		_ = pool.QueryRow(ctx, `SELECT COALESCE(qty,0)::text FROM stock_balance WHERE item_id=$1 AND warehouse_id=$2`, itemRM, whSrc).Scan(&srcQty)
		_ = pool.QueryRow(ctx, `SELECT COALESCE(qty,0)::text FROM stock_balance WHERE item_id=$1 AND warehouse_id=$2`, itemRM, whVendor).Scan(&vndQty)
		if sq, _ := decimal.NewFromString(srcQty); !sq.Equal(decimal.NewFromInt(4)) {
			t.Fatalf("expected source wh qty=4, got %s", srcQty)
		}
		if vq, _ := decimal.NewFromString(vndQty); !vq.Equal(decimal.NewFromInt(16)) {
			t.Fatalf("expected vendor wh qty=16, got %s", vndQty)
		}

		// Idempotent replay does NOT double-return
		retRec2 := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/subcontract-orders/"+subID+"/return-materials", map[string]any{
			"postingDate": today, "notes": "Sisa bahan uji",
			"lines": []map[string]any{{"itemId": itemRM, "qty": "4", "batchId": batchRMID}},
		}, prodA, map[string]string{"Idempotency-Key": "r6-sub-ret-1"})
		mustDataMap(t, retRec2, http.StatusOK)
		_ = pool.QueryRow(ctx, `SELECT COALESCE(qty,0)::text FROM stock_balance WHERE item_id=$1 AND warehouse_id=$2`, itemRM, whSrc).Scan(&srcQty)
		if sq, _ := decimal.NewFromString(srcQty); !sq.Equal(decimal.NewFromInt(4)) {
			t.Fatalf("idempotent replay doubled return! source wh qty=%s", srcQty)
		}

		// Exceeding remaining (sent 20 - returned 4 = 16) rejected with 409
		overRec := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/subcontract-orders/"+subID+"/return-materials", map[string]any{
			"postingDate": today,
			"lines":       []map[string]any{{"itemId": itemRM, "qty": "20", "batchId": batchRMID}},
		}, prodA, map[string]string{"Idempotency-Key": "r6-sub-ret-over"})
		if overRec.Code != http.StatusConflict {
			t.Fatalf("expected 409 exceeding remaining, got %d: %s", overRec.Code, overRec.Body.String())
		}
	})

	// Receive 5 FG (partial), then cancel receipt
	t.Run("D08_CancelReceipt_ReversesStockAndJournal", func(t *testing.T) {
		recvRec := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/subcontract-orders/"+subID+"/receive", map[string]any{
			"postingDate": today, "receivedQty": "5",
			"allocations": []map[string]any{{"batchNo": "R6-FG-LOT1", "baseQty": "5"}},
		}, prodA, map[string]string{"Idempotency-Key": "r6-sub-recv-1"})
		recvData := mustDataMap(t, recvRec, http.StatusOK)
		receipts, ok := recvData["receipts"].([]any)
		if !ok || len(receipts) == 0 {
			t.Fatalf("expected receipts array populated, got %v", recvData["receipts"])
		}
		movID := receipts[0].(map[string]any)["movementId"].(string)

		// Wrong branch user rejected
		recB := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/subcontract-orders/"+subID+"/cancel-receipt", map[string]any{
			"reason": "Coba cabang lain", "movementId": movID,
		}, prodB, map[string]string{"Idempotency-Key": "r6-sub-cncl-b"})
		if recB.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for other branch cancel-receipt, got %d: %s", recB.Code, recB.Body.String())
		}

		// Cancel receipt
		cnclRec := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/subcontract-orders/"+subID+"/cancel-receipt", map[string]any{
			"reason": "Salah qty terima", "movementId": movID,
		}, prodA, map[string]string{"Idempotency-Key": "r6-sub-cncl-1"})
		cnclData := mustDataMap(t, cnclRec, http.StatusOK)
		if got, _ := decimal.NewFromString(cnclData["receivedOutputQty"].(string)); !got.IsZero() {
			t.Fatalf("expected receivedOutputQty=0 after cancel, got %s", got.String())
		}
		if cnclData["status"] != "sent" {
			t.Fatalf("expected status=sent after cancelling only receipt, got %v", cnclData["status"])
		}

		// FG stock back to 0, vendor RM stock back to 16
		var fgQty, vndQty string
		_ = pool.QueryRow(ctx, `SELECT COALESCE(qty,0)::text FROM stock_balance WHERE item_id=$1 AND warehouse_id=$2`, itemFG, whFG).Scan(&fgQty)
		_ = pool.QueryRow(ctx, `SELECT COALESCE(qty,0)::text FROM stock_balance WHERE item_id=$1 AND warehouse_id=$2`, itemRM, whVendor).Scan(&vndQty)
		if fq, _ := decimal.NewFromString(fgQty); !fq.IsZero() {
			t.Fatalf("expected fg qty=0 after cancel-receipt, got %s", fgQty)
		}
		if vq, _ := decimal.NewFromString(vndQty); !vq.Equal(decimal.NewFromInt(16)) {
			t.Fatalf("expected vendor rm qty=16 after cancel-receipt, got %s", vndQty)
		}

		// Reversal journal exists
		var revCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM journal_entry WHERE source_type='mfg_subcontract_cancel_receive' AND source_id=$1`, subID).Scan(&revCount)
		if revCount == 0 {
			t.Fatalf("expected reversal journal entry for cancel_receive")
		}

		// Cancelling same movementId again rejected with 409
		againRec := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/subcontract-orders/"+subID+"/cancel-receipt", map[string]any{
			"reason": "Ulang batal", "movementId": movID,
		}, prodA, map[string]string{"Idempotency-Key": "r6-sub-cncl-2"})
		if againRec.Code != http.StatusConflict {
			t.Fatalf("expected 409 double cancel-receipt, got %d: %s", againRec.Code, againRec.Body.String())
		}
	})

	// D-20: Batch traceability shows allocatedQty and subcontractMovements
	t.Run("D20_TraceabilityShowsSubcontractMovements", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/mfg/traceability?batchNo=R6-LOT-A&itemId="+itemRM, nil, prodA, nil)
		tr := mustDataMap(t, rec, http.StatusOK)
		movs, ok := tr["subcontractMovements"].([]any)
		if !ok || len(movs) < 2 {
			t.Fatalf("expected at least send+return subcontractMovements in trace, got %v", tr["subcontractMovements"])
		}
		// Other branch should NOT see branchA subcontract movements
		recB := doCoreReq(t, env.router, http.MethodGet, "/api/mfg/traceability?batchNo=R6-LOT-A&itemId="+itemRM, nil, prodB, nil)
		trB := mustDataMap(t, recB, http.StatusOK)
		if movsB, ok := trB["subcontractMovements"].([]any); ok && len(movsB) > 0 {
			t.Fatalf("expected branchB to see 0 subcontractMovements, got %d", len(movsB))
		}
	})
}
