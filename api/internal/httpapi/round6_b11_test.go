package httpapi_test

import (
	"context"
	"net/http"
	"sirkula/api/internal/shared"
	"testing"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/db"
)

func TestRound6B11SalesReturnBatchSerialAllocation(t *testing.T) {
	env := setupEnterpriseEnv(t, "r6b11", 54432)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	gudangRoleID := testCount(t, pool, `SELECT id FROM role WHERE code = 'gudang'`)
	salesRoleID := testCount(t, pool, `SELECT id FROM role WHERE code = 'sales'`)
	gudang := testCreateUser(t, env, admin, "Gudang B11", "r6.b11.gudang@sirkula.local", "Round6Pass123!", []string{gudangRoleID, salesRoleID}, []string{"branch-jkt"})

	const br, wh = "branch-jkt", "wh-jkt-utama"
	today := shared.TodayDate(shared.DefaultTimezone)

	custID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "CST-B11-01", "name": "Toko B11", "isCustomer": true, "isSupplier": false,
	}, admin)["id"].(string)

	// 1. Batch-tracked item
	itemBatch := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "B11-BATCH-01", "name": "Produk Batch B11", "itemType": "stock", "baseUomId": "uom-pcs", "hasBatch": true,
	}, admin)["id"].(string)

	adj := testPostCreated(t, env, "/api/stock-adjustments", map[string]any{
		"branchId": br, "docDate": today, "postingDate": today, "reason": "Stok awal B11 batch",
		"lines": []map[string]any{{
			"itemId": itemBatch, "warehouseId": wh, "uomId": "uom-pcs", "qtyDelta": "10", "unitCost": "5000",
			"allocations": []map[string]any{{"batchNo": "B11-LOT-1", "baseQty": "10"}},
		}},
	}, gudang)
	mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments/"+adj["id"].(string)+"/post", map[string]any{"version": testInt(t, adj, "version")}, gudang, nil), http.StatusOK)

	var batchID string
	if err := pool.QueryRow(ctx, `SELECT id FROM batch WHERE item_id = $1 AND batch_no = 'B11-LOT-1'`, itemBatch).Scan(&batchID); err != nil {
		t.Fatalf("find batch: %v", err)
	}

	// Deliver 4 pcs via DN
	dn := testPostCreated(t, env, "/api/delivery-notes", map[string]any{
		"branchId": br, "customerId": custID, "warehouseId": wh, "docDate": today, "postingDate": today,
		"lines": []map[string]any{{
			"itemId": itemBatch, "warehouseId": wh, "uomId": "uom-pcs", "qty": "4",
			"allocations": []map[string]any{{"batchId": batchID, "batchNo": "B11-LOT-1", "baseQty": "4"}},
		}},
	}, gudang)
	dnPosted := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/delivery-notes/"+dn["id"].(string)+"/post", map[string]any{"version": testInt(t, dn, "version")}, gudang, nil), http.StatusOK)
	dnLineID := dnPosted["lines"].([]any)[0].(map[string]any)["id"].(string)

	// Return 2 pcs WITH explicit batch allocation
	sr := testPostCreated(t, env, "/api/sales-returns", map[string]any{
		"branchId": br, "customerId": custID, "deliveryNoteId": dn["id"].(string), "warehouseId": wh,
		"docDate": today, "postingDate": today, "reason": "Rusak kemasan",
		"lines": []map[string]any{{
			"deliveryNoteLineId": dnLineID, "itemId": itemBatch, "uomId": "uom-pcs", "qty": "2",
			"allocations": []map[string]any{{"batchId": batchID, "batchNo": "B11-LOT-1", "baseQty": "2"}},
		}},
	}, gudang)
	srPosted := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/sales-returns/"+sr["id"].(string)+"/post", map[string]any{"version": testInt(t, sr, "version")}, gudang, nil), http.StatusOK)

	// Verify response returns allocations
	srLines := srPosted["lines"].([]any)
	srAllocs, ok := srLines[0].(map[string]any)["allocations"].([]any)
	if !ok || len(srAllocs) != 1 {
		t.Fatalf("expected 1 saved allocation on sales return line, got %v", srLines[0].(map[string]any)["allocations"])
	}

	// Verify batch balance is restored: 10 - 4 + 2 = 8
	var batchQty string
	if err := pool.QueryRow(ctx, `SELECT qty::text FROM stock_batch_balance WHERE item_id=$1 AND warehouse_id=$2 AND batch_id=$3`, itemBatch, wh, batchID).Scan(&batchQty); err != nil {
		t.Fatalf("query stock_batch_balance: %v", err)
	}
	if got, _ := decimal.NewFromString(batchQty); !got.Equal(decimal.NewFromInt(8)) {
		t.Fatalf("expected batch balance=8 after sales return, got %s", batchQty)
	}

	// 2. Auto-fallback from delivery_note_line when allocations omitted on sales return
	sr2 := testPostCreated(t, env, "/api/sales-returns", map[string]any{
		"branchId": br, "customerId": custID, "deliveryNoteId": dn["id"].(string), "warehouseId": wh,
		"docDate": today, "postingDate": today, "reason": "Retur otomatis batch",
		"lines": []map[string]any{{
			"deliveryNoteLineId": dnLineID, "itemId": itemBatch, "uomId": "uom-pcs", "qty": "1",
		}},
	}, gudang)
	mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/sales-returns/"+sr2["id"].(string)+"/post", map[string]any{"version": testInt(t, sr2, "version")}, gudang, nil), http.StatusOK)
	if err := pool.QueryRow(ctx, `SELECT qty::text FROM stock_batch_balance WHERE item_id=$1 AND warehouse_id=$2 AND batch_id=$3`, itemBatch, wh, batchID).Scan(&batchQty); err != nil {
		t.Fatalf("query stock_batch_balance after auto-fallback: %v", err)
	}
	if got, _ := decimal.NewFromString(batchQty); !got.Equal(decimal.NewFromInt(9)) {
		t.Fatalf("expected batch balance=9 after auto-fallback sales return, got %s", batchQty)
	}
}
