package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"sirkula/api/internal/db"
	"sirkula/api/internal/shared"
)

func TestAuditFixRound2(t *testing.T) {
	env := setupCoreTestEnv(t)
	ctx := context.Background()
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	// Run F2-F8 seeds on the test database.
	migPool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer migPool.Close()
	for _, fn := range []func(context.Context, string) error{db.SeedSales, db.SeedFinance, db.SeedCommerce, db.SeedEnterprise} {
		if err := fn(ctx, env.migConn); err != nil {
			t.Fatalf("seed failed: %v", err)
		}
	}

	// Create helper users.
	mkUser := func(name, email string, roles []string) (*http.Cookie, string) {
		r := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/users", map[string]any{
			"name": name, "email": email, "password": "TestPass123!",
			"roleIds": roles, "branchIds": []string{"branch-jkt"},
		}, admin, nil), http.StatusCreated)
		return loginCookie(t, env.router, email, "TestPass123!"), r["id"].(string)
	}
	sales, _ := mkUser("Sales R2", "sales.r2@sirkula.local", []string{"role-sales"})
	otherSales, otherSalesID := mkUser("Other Sales R2", "sales2.r2@sirkula.local", []string{"role-sales"})
	_ = otherSales
	gudang, _ := mkUser("Gudang R2", "gudang.r2@sirkula.local", []string{"role-gudang"})
	hr, _ := mkUser("HR R2", "hr.r2@sirkula.local", []string{"role-pemilik"})

	// Create test item & warehouse setup.
	item := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
		"sku": "R2-ITEM", "name": "Barang R2", "itemType": "stock", "baseUomId": "uom-pcs", "hasBatch": true,
	}, admin, nil), http.StatusCreated)
	itemID := item["id"].(string)

	// B-07 correction: sales CAN use customer with owner_id = NULL, REJECTED on customer owned by someone else.
	t.Run("B07_NullOwnerAllowed_OtherOwnerRejected", func(t *testing.T) {
		custNull := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/parties", map[string]any{
			"code": "R2-C-NULL", "name": "Pelanggan Tanpa Pemilik", "isCustomer": true,
		}, admin, nil), http.StatusCreated)["id"].(string)
		custOther := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/parties", map[string]any{
			"code": "R2-C-OTH", "name": "Pelanggan Milik Lain", "isCustomer": true, "ownerId": otherSalesID,
		}, admin, nil), http.StatusCreated)["id"].(string)
		today := shared.TodayDate("Asia/Jakarta")
		// Allowed for unowned customer.
		if rec := doCoreReq(t, env.router, http.MethodPost, "/api/quotations", map[string]any{
			"branchId": "branch-jkt", "customerId": custNull, "docDate": today, "validUntil": today,
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000.00"}},
		}, sales, nil); rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 for unowned customer (B-07), got %d: %s", rec.Code, rec.Body.String())
		}
		// Rejected for customer owned by another sales user.
		if rec := doCoreReq(t, env.router, http.MethodPost, "/api/quotations", map[string]any{
			"branchId": "branch-jkt", "customerId": custOther, "docDate": today, "validUntil": today,
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000.00"}},
		}, sales, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for other user's customer (B-07), got %d: %s", rec.Code, rec.Body.String())
		}
	})

	// A-20: NPWP/NIK/NITKU digit validation.
	t.Run("A20_PartyTaxIDs", func(t *testing.T) {
		for _, body := range []map[string]any{
			{"code": "R2-BAD-NPWP", "name": "Bad NPWP", "isCustomer": true, "npwp": "abc"},
			{"code": "R2-BAD-NIK", "name": "Bad NIK", "isCustomer": true, "nik": "12"},
			{"code": "R2-BAD-NITKU", "name": "Bad NITKU", "isCustomer": true, "nitku": "12345"},
		} {
			if rec := doCoreReq(t, env.router, http.MethodPost, "/api/parties", body, admin, nil); rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for %v, got %d: %s", body, rec.Code, rec.Body.String())
			}
		}
		if rec := doCoreReq(t, env.router, http.MethodPost, "/api/parties", map[string]any{
			"code": "R2-OK-NPWP", "name": "OK NPWP", "isCustomer": true, "npwp": "01.234.567.8-901.000", "nik": "3171010101010001",
		}, admin, nil); rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 for valid NPWP/NIK, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	// D-02: Fake goods_receipt sourceId rejected.
	t.Run("D02_FakeInspectionSource", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/quality-inspections", map[string]any{
			"branchId": "branch-jkt", "sourceType": "goods_receipt", "sourceId": "gr-tidak-ada",
			"itemId": itemID, "warehouseId": "wh-jkt-utama", "qty": "3",
		}, gudang, nil)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 404/400 for fake GR source (D-02), got %d: %s", rec.Code, rec.Body.String())
		}
	})

	// D-03: Warehouse cannot release a rejected batch directly.
	t.Run("D03_RejectedBatchLocked", func(t *testing.T) {
		batchID := "batch-r2-rej"
		if _, err := migPool.Exec(ctx, `
			INSERT INTO batch (id, item_id, batch_no, quality_status) VALUES ($1, $2, 'LOT-R2-REJ', 'ditolak')
		`, batchID, itemID); err != nil {
			t.Fatalf("insert rejected batch: %v", err)
		}
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/inventory/batches/"+batchID+"/quality", map[string]any{
			"qualityStatus": "tersedia", "reason": "coba lepas paksa",
		}, gudang, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("expected 409 releasing rejected batch (D-03), got %d: %s", rec.Code, rec.Body.String())
		}
	})

	// D-04: K/I/0 rejected at employee creation.
	t.Run("D04_PTKP_KI_Rejected", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/hr/employees", map[string]any{
			"employeeNo": "R2-E1", "name": "Uji KI", "branchId": "branch-jkt", "joinDate": "2026-01-01",
			"ptkpStatus": "K/I/0",
		}, hr, nil)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
			t.Fatalf("expected 400 for K/I/0 PTKP (D-04), got %d: %s", rec.Code, rec.Body.String())
		}
	})

	// D-06: Cost fields stripped from /api/mfg responses for user without costing:view.
	prodRole := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/roles", map[string]any{
		"code": "r2_prod", "name": "Produksi R2", "reason": "Uji R2",
		"permissions": []map[string]string{
			{"resource": "production", "action": "view"},
			{"resource": "production", "action": "create"},
			{"resource": "production", "action": "post"},
			{"resource": "costing", "action": "view"},
		},
	}, admin, nil), http.StatusCreated)["id"].(string)
	prodUser, _ := mkUser("Prod R2", "prod.r2@sirkula.local", []string{prodRole})

	t.Run("D06_CostFieldsStripped", func(t *testing.T) {
		wc := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/mfg/work-centers", map[string]any{
			"branchId": "branch-jkt", "code": "WC-R2", "name": "Mesin R2", "laborRatePerHour": "50000", "overheadRatePerHour": "25000",
		}, prodUser, nil), http.StatusCreated)
		_ = wc
		// User WITH costing:view sees cost keys.
		recWith := doCoreReq(t, env.router, http.MethodGet, "/api/mfg/work-centers?branchId=branch-jkt", nil, prodUser, nil)
		if recWith.Code != http.StatusOK || !strings.Contains(recWith.Body.String(), "laborRatePerHour") {
			t.Fatalf("expected costing:view user to see cost keys, got %d: %s", recWith.Code, recWith.Body.String())
		}
		// User WITHOUT costing:view must NOT see cost keys.
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/mfg/work-centers?branchId=branch-jkt", nil, gudang, nil)
		if rec.Code == http.StatusOK {
			body := rec.Body.String()
			if strings.Contains(body, "laborRatePerHour") || strings.Contains(body, "overheadRatePerHour") {
				t.Fatalf("cost keys leaked to warehouse role (D-06): %s", body)
			}
		}
	})

	// D-18 / D-19: Forecast bad period and nonexistent item rejected with 400/404.
	t.Run("D18_D19_ForecastValidation", func(t *testing.T) {
		if rec := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/demand-forecasts", map[string]any{
			"branchId": "branch-jkt", "itemId": itemID, "period": "abc", "forecastQty": "10",
		}, prodUser, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad forecast period, got %d: %s", rec.Code, rec.Body.String())
		}
		if rec := doCoreReq(t, env.router, http.MethodPost, "/api/mfg/demand-forecasts", map[string]any{
			"branchId": "branch-jkt", "itemId": "item-tidak-ada", "period": "2026-12", "forecastQty": "10",
		}, prodUser, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for nonexistent forecast item, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	// D-31: CRM lead invalid email / phone rejected.
	t.Run("D31_LeadValidation", func(t *testing.T) {
		if rec := doCoreReq(t, env.router, http.MethodPost, "/api/crm/leads", map[string]any{
			"name": "Lead R2 Bad Email", "email": "bukan-email", "branchId": "branch-jkt",
		}, sales, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad lead email (D-31), got %d: %s", rec.Code, rec.Body.String())
		}
		if rec := doCoreReq(t, env.router, http.MethodPost, "/api/crm/leads", map[string]any{
			"name": "Lead R2 Bad Phone", "phone": "abc", "branchId": "branch-jkt",
		}, sales, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad lead phone (D-31), got %d: %s", rec.Code, rec.Body.String())
		}
	})
}
