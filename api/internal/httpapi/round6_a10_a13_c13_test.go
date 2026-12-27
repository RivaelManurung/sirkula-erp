package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sirkula/api/internal/shared"
	"testing"

	"sirkula/api/internal/db"
)

func TestRound6A10A13C13(t *testing.T) {
	env := setupEnterpriseEnv(t, "r6ac", 54433)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	gudangRoleID := testCount(t, pool, `SELECT id FROM role WHERE code = 'gudang'`)
	gudang := testCreateUser(t, env, admin, "Gudang R6AC", "r6ac.gudang@sirkula.local", "Round6Pass123!", []string{gudangRoleID}, []string{"branch-jkt"})
	pembelianRoleID := testCount(t, pool, `SELECT id FROM role WHERE code = 'pembelian'`)
	pembelian := testCreateUser(t, env, admin, "Pembelian R6AC", "r6ac.beli@sirkula.local", "Round6Pass123!", []string{pembelianRoleID}, []string{"branch-jkt"})
	akuntanRoleID := testCount(t, pool, `SELECT id FROM role WHERE code = 'akuntan'`)
	akuntan := testCreateUser(t, env, admin, "Akuntan R6AC", "r6ac.akuntan@sirkula.local", "Round6Pass123!", []string{akuntanRoleID}, []string{"branch-jkt"})

	const br, wh = "branch-jkt", "wh-jkt-utama"
	today := shared.TodayDate(shared.DefaultTimezone)

	t.Run("A10_IntegerOnlyUOMRejectedOnPOAndTransfer", func(t *testing.T) {
		vendorID := testPostCreated(t, env, "/api/parties", map[string]any{
			"code": "VND-A10", "name": "Vendor A10", "isSupplier": true,
		}, admin)["id"].(string)
		itemID := testPostCreated(t, env, "/api/items", map[string]any{
			"sku": "A10-INT-01", "name": "Barang Bulat A10", "itemType": "stock", "baseUomId": "uom-pcs",
		}, admin)["id"].(string)
		_, _ = pool.Exec(ctx, `UPDATE uom SET is_integer_only = true WHERE id = 'uom-pcs'`)

		// Fractional PO qty rejected
		poRec := doCoreReq(t, env.router, http.MethodPost, "/api/purchase-orders", map[string]any{
			"branchId": br, "vendorId": vendorID, "warehouseId": wh, "docDate": today,
			"lines": []map[string]any{
				{"itemId": itemID, "uomId": "uom-pcs", "warehouseId": wh, "qty": "1.5", "unitPrice": "10000"},
			},
		}, pembelian, nil)
		if poRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for fractional qty on PO with is_integer_only UOM, got %d: %s", poRec.Code, poRec.Body.String())
		}

		// Exact integer decimal (1.000) accepted on PO
		poOK := doCoreReq(t, env.router, http.MethodPost, "/api/purchase-orders", map[string]any{
			"branchId": br, "vendorId": vendorID, "warehouseId": wh, "docDate": today,
			"lines": []map[string]any{
				{"itemId": itemID, "uomId": "uom-pcs", "warehouseId": wh, "qty": "1.000", "unitPrice": "10000"},
			},
		}, pembelian, nil)
		mustDataMap(t, poOK, http.StatusCreated)

		// Fractional stock transfer qty rejected
		wh2 := testPostCreated(t, env, "/api/warehouses", map[string]any{
			"code": "GDG-A10-2", "name": "Gudang A10 2", "branchId": br, "type": "regular",
		}, admin)["id"].(string)
		trRec := doCoreReq(t, env.router, http.MethodPost, "/api/stock-transfers", map[string]any{
			"branchId": br, "sourceWarehouseId": wh, "targetWarehouseId": wh2, "docDate": today, "postingDate": today,
			"lines": []map[string]any{
				{"itemId": itemID, "uomId": "uom-pcs", "qty": "0.5"},
			},
		}, gudang, nil)
		if trRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for fractional qty on transfer with is_integer_only UOM, got %d: %s", trRec.Code, trRec.Body.String())
		}
	})

	t.Run("A13_PartyAddressesAndContactsCRUD", func(t *testing.T) {
		partyID := testPostCreated(t, env, "/api/parties", map[string]any{
			"code": "PTY-A13-01", "name": "PT Kontak Lengkap", "isCustomer": true, "isSupplier": true,
		}, admin)["id"].(string)

		// Create address
		addr := testPostCreated(t, env, "/api/parties/"+partyID+"/addresses", map[string]any{
			"label": "Kantor Pusat", "addressType": "billing", "address": "Jl. Merdeka 1", "city": "Jakarta", "isDefault": true,
		}, admin)
		addrID := addr["id"].(string)

		// List addresses
		listAddr := doCoreReq(t, env.router, http.MethodGet, "/api/parties/"+partyID+"/addresses", nil, admin, nil)
		if listAddr.Code != http.StatusOK {
			t.Fatalf("list addresses expected 200, got %d: %s", listAddr.Code, listAddr.Body.String())
		}

		// Update address
		updAddr := doCoreReq(t, env.router, http.MethodPut, "/api/parties/"+partyID+"/addresses/"+addrID, map[string]any{
			"label": "Kantor Baru", "addressType": "billing", "address": "Jl. Merdeka 2", "city": "Jakarta", "isDefault": true,
		}, admin, nil)
		updAddrData := mustDataMap(t, updAddr, http.StatusOK)
		if updAddrData["label"] != "Kantor Baru" {
			t.Fatalf("expected updated label Kantor Baru, got %v", updAddrData["label"])
		}

		// Delete address
		delAddr := doCoreReq(t, env.router, http.MethodDelete, "/api/parties/"+partyID+"/addresses/"+addrID, nil, admin, nil)
		if delAddr.Code != http.StatusOK {
			t.Fatalf("delete address expected 200, got %d: %s", delAddr.Code, delAddr.Body.String())
		}

		// Create, update, list, delete contact
		cnt := testPostCreated(t, env, "/api/parties/"+partyID+"/contacts", map[string]any{
			"name": "Budi Santoso", "roleTitle": "Purchasing", "phone": "081200001234", "email": "budi@contoh.test", "isPrimary": true,
		}, admin)
		cntID := cnt["id"].(string)
		updCnt := doCoreReq(t, env.router, http.MethodPut, "/api/parties/"+partyID+"/contacts/"+cntID, map[string]any{
			"name": "Budi S.", "roleTitle": "Manager", "phone": "081200001234", "email": "budi@contoh.test", "isPrimary": true,
		}, admin, nil)
		mustDataMap(t, updCnt, http.StatusOK)
		listCnt := doCoreReq(t, env.router, http.MethodGet, "/api/parties/"+partyID+"/contacts", nil, admin, nil)
		if listCnt.Code != http.StatusOK {
			t.Fatalf("list contacts expected 200, got %d", listCnt.Code)
		}
		delCnt := doCoreReq(t, env.router, http.MethodDelete, "/api/parties/"+partyID+"/contacts/"+cntID, nil, admin, nil)
		if delCnt.Code != http.StatusOK {
			t.Fatalf("delete contact expected 200, got %d", delCnt.Code)
		}
	})

	t.Run("C13_LockAndCloseFiscalYearCheckChecklistDetails", func(t *testing.T) {
		var periodID string
		if err := pool.QueryRow(ctx, `SELECT id FROM accounting_period WHERE status = 'open' ORDER BY start_date DESC LIMIT 1`).Scan(&periodID); err != nil {
			t.Fatalf("find open period: %v", err)
		}
		// Seed a draft pos_sale in the current period so GetPeriodChecklist fails.
		cashAccID := testCount(t, pool, `SELECT id FROM account WHERE account_type = 'cash' AND is_group = false LIMIT 1`)
		cashierID := testCount(t, pool, `SELECT id FROM app_user LIMIT 1`)
		if _, err := pool.Exec(ctx, `
			INSERT INTO pos_session (id, branch_id, warehouse_id, cash_account_id, cashier_id, opening_float, opened_at, status)
			VALUES ('possess-c13', $1, $2, $3, $4, 0, now(), 'open')
			ON CONFLICT (id) DO NOTHING
		`, br, wh, cashAccID, cashierID); err != nil {
			t.Fatalf("seed pos_session: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO pos_sale (id, session_id, branch_id, warehouse_id, kind, doc_date, posting_date, status, version, created_by)
			VALUES ('poss-c13-draft', 'possess-c13', $1, $2, 'sale', $3::date, $3::date, 'draft', 1, 'system')
			ON CONFLICT (id) DO NOTHING
		`, br, wh, today); err != nil {
			t.Fatalf("seed draft pos_sale: %v", err)
		}

		rec := doCoreReq(t, env.router, http.MethodPost, "/api/periods/"+periodID+"/lock", map[string]any{
			"reason": "Kunci C13", "checkChecklist": true,
		}, akuntan, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("expected 409 lock period with checkChecklist, got %d: %s", rec.Code, rec.Body.String())
		}
		var envErr struct {
			Error struct {
				Details any `json:"details"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &envErr)
		if envErr.Error.Details == nil {
			t.Fatalf("expected error.details checklist on 409 lock period, got %s", rec.Body.String())
		}

		var fyID string
		if err := pool.QueryRow(ctx, `
			SELECT fy.id FROM fiscal_year fy
			WHERE fy.status = 'open'
			  AND EXISTS (
			    SELECT 1 FROM accounting_period p
			    WHERE p.start_date >= fy.start_date AND p.end_date <= fy.end_date AND p.id = $1
			  )
			LIMIT 1
		`, periodID).Scan(&fyID); err != nil {
			t.Skipf("no open fiscal year covering period %s: %v", periodID, err)
		}
		fyRec := doCoreReq(t, env.router, http.MethodPost, "/api/closing/years/"+fyID+"/close", map[string]any{
			"branchId": br, "reason": "Tutup tahun C13",
		}, akuntan, nil)
		if fyRec.Code != http.StatusConflict {
			t.Fatalf("expected 409 CloseFiscalYear with failing period checklist, got %d: %s", fyRec.Code, fyRec.Body.String())
		}
	})
}
