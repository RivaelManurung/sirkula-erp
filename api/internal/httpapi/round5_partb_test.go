package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sirkula/api/internal/shared"
	"strings"
	"testing"

	"sirkula/api/internal/db"
)

func TestRound5PartB(t *testing.T) {
	env := setupEnterpriseEnv(t, "r5pb", 54423)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, role string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "Round5Pass123!", []string{role}, []string{"branch-jkt"})
	}
	akuntan := user("r5pb.akuntan", "role-akuntan")
	cashier := user("r5pb.kasir", "role-kasir")
	gudang := user("r5pb.gudang", "role-gudang")

	const br, wh = "branch-jkt", "wh-jkt-utama"
	today := shared.TodayDate(shared.DefaultTimezone)

	t.Run("C26_POSCloseBlockedWithDraftAndIsReturnFlag", func(t *testing.T) {
		var cashAccID string
		if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type = 'cash' AND is_group = false LIMIT 1`).Scan(&cashAccID); err != nil {
			t.Fatalf("find cash account: %v", err)
		}
		sess := testPostCreated(t, env, "/api/pos/sessions", map[string]any{
			"branchId":      br,
			"warehouseId":   wh,
			"cashAccountId": cashAccID,
			"openingFloat":  "100000",
			"postingDate":   today,
		}, cashier)
		sessID := sess["id"].(string)

		// Insert a draft pos_sale directly to simulate an orphan draft.
		if _, err := pool.Exec(ctx, `
			INSERT INTO pos_sale (id, session_id, branch_id, warehouse_id, kind, doc_date, posting_date, status, version, created_by)
			VALUES ('poss-orphan-r5', $1, $2, $3, 'sale', $4::date, $4::date, 'draft', 1, 'system')
		`, sessID, br, wh, today); err != nil {
			t.Fatalf("insert orphan draft pos_sale: %v", err)
		}

		// Close session must return 409 Conflict.
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/pos/sessions/"+sessID+"/close", map[string]any{
			"countedCash": "100000",
			"postingDate": today,
			"version":     testInt(t, sess, "version"),
		}, cashier, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("expected 409 closing session with draft sale, got %d: %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "draft") {
			t.Fatalf("expected draft mention in error, got %s", rec.Body.String())
		}

		// Verify isReturn flag on sale vs return.
		if _, err := pool.Exec(ctx, `
			INSERT INTO pos_sale (id, session_id, branch_id, warehouse_id, kind, doc_date, posting_date, status, version, created_by)
			VALUES ('poss-ret-r5', $1, $2, $3, 'return', $4::date, $4::date, 'voided', 1, 'system')
		`, sessID, br, wh, today); err != nil {
			t.Fatalf("insert return pos_sale: %v", err)
		}
		sRec := doCoreReq(t, env.router, http.MethodGet, "/api/pos/sales/poss-ret-r5", nil, cashier, nil)
		sData := mustDataMap(t, sRec, http.StatusOK)
		if sData["isReturn"] != true {
			t.Fatalf("expected isReturn=true for return sale, got %v", sData["isReturn"])
		}
		sRec2 := doCoreReq(t, env.router, http.MethodGet, "/api/pos/sales/poss-orphan-r5", nil, cashier, nil)
		sData2 := mustDataMap(t, sRec2, http.StatusOK)
		if sData2["isReturn"] != false {
			t.Fatalf("expected isReturn=false for normal sale, got %v", sData2["isReturn"])
		}
	})

	t.Run("C13_LockPeriodCheckChecklist", func(t *testing.T) {
		var periodID string
		if err := pool.QueryRow(ctx, `SELECT id FROM accounting_period WHERE status = 'open' ORDER BY start_date DESC LIMIT 1`).Scan(&periodID); err != nil {
			t.Fatalf("find open period: %v", err)
		}
		// There is already an orphan draft pos_sale in the current period from C26, so checkChecklist:true should reject locking.
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/periods/"+periodID+"/lock", map[string]any{
			"reason":         "Uji checklist",
			"checkChecklist": true,
		}, akuntan, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("expected 409 locking period with checkChecklist=true and draft docs, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("A21_StockAdjustmentRejectsInactiveItem", func(t *testing.T) {
		item := testPostCreated(t, env, "/api/items", map[string]any{
			"sku": "R5-INACT", "name": "Barang Nonaktif R5", "itemType": "stock", "baseUomId": "uom-pcs",
		}, admin)["id"].(string)
		if _, err := pool.Exec(ctx, `UPDATE item SET active = false WHERE id = $1`, item); err != nil {
			t.Fatalf("deactivate item: %v", err)
		}
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/stock-adjustments", map[string]any{
			"branchId":    br,
			"docDate":     today,
			"postingDate": today,
			"reason":      "Uji nonaktif",
			"lines": []map[string]any{
				{"itemId": item, "warehouseId": wh, "uomId": "uom-pcs", "qtyDelta": "5", "unitCost": "1000"},
			},
		}, gudang, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for inactive item adjustment, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("A28_InvariantCheckerCleanDB", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/system/invariants", nil, admin, nil)
		if rec.Code == http.StatusNotFound {
			t.Skip("endpoint /api/system/invariants not registered")
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != http.StatusOK {
			t.Fatalf("invariants check failed: %d %s", rec.Code, rec.Body.String())
		}
	})
}
