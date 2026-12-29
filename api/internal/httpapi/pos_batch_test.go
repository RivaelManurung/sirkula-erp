package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"sirkula/api/internal/db"
	"sirkula/api/internal/shared"
)

// Kasir tidak mengisi nomor batch: batch layak jual dipilih otomatis (FEFO).
func TestPOSPostAllocatesBatch(t *testing.T) {
	env := setupEnterpriseEnv(t, "posbatch", 54479)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	today := shared.TodayDate(shared.DefaultTimezone)
	now, _ := time.Parse("2006-01-02", today)
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ($1, $2, $2, $3::date, $4::date, 'open')
		ON CONFLICT (code) DO UPDATE SET status = 'open'
	`, "period-"+now.Format("2006-01"), now.Format("2006-01"), start.Format("2006-01-02"), start.AddDate(0, 1, -1).Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	mkUser := func(name, role string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "PosBatchPass123!", []string{role}, []string{"branch-jkt"})
	}
	gudang := mkUser("batch.gudang", "role-gudang")
	kasir := mkUser("batch.kasir", "role-kasir")

	itemID := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "POS-BATCH", "name": "Barang Batch Kasir", "itemType": "stock", "baseUomId": "uom-pcs", "hasBatch": true,
	}, admin)["id"].(string)
	opening := testPostCreated(t, env, "/api/stock-openings", map[string]any{
		"branchId": "branch-jkt", "docDate": today, "postingDate": today,
		"lines": []map[string]any{{
			"itemId": itemID, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "5", "unitCost": "50",
			"allocations": []map[string]any{{"batchNo": "B1", "baseQty": "5"}},
		}},
	}, gudang)
	testPost(t, env, "/api/stock-openings/"+opening["id"].(string)+"/post", map[string]any{"version": 1}, gudang)

	var cashAcc string
	if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type='cash' AND NOT is_group ORDER BY code LIMIT 1`).Scan(&cashAcc); err != nil {
		t.Fatal(err)
	}
	session := testPostCreated(t, env, "/api/pos/sessions", map[string]any{
		"branchId": "branch-jkt", "warehouseId": "wh-jkt-utama", "cashAccountId": cashAcc, "openingFloat": "0.00",
	}, kasir)
	sale := testPostCreated(t, env, "/api/pos/sales", map[string]any{
		"sessionId": session["id"], "branchId": "branch-jkt", "warehouseId": "wh-jkt-utama",
		"docDate": today, "postingDate": today,
		"lines":    []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000"}},
		"payments": []map[string]any{{"method": "cash", "amount": "20000.00"}},
	}, kasir)
	testPost(t, env, "/api/pos/sales/"+sale["id"].(string)+"/post", map[string]any{"version": testInt(t, sale, "version")}, kasir)
}
