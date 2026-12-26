package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/db"
)

func TestManufacturingProduction(t *testing.T) {
	env := setupEnterpriseEnv(t, "f8prod", 54380)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	// Ensure accounting period is open for 2026-12 and 2027-01
	_, err = pool.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ('period-2026-12', '2026-12', 'Desember 2026', DATE '2026-12-01', DATE '2026-12-31', 'open'),
		       ('period-2027-01', '2027-01', 'Januari 2027', DATE '2027-01-01', DATE '2027-01-31', 'open')
		ON CONFLICT (code) DO UPDATE SET status = 'open'
	`)
	if err != nil {
		t.Fatalf("seed periods: %v", err)
	}

	one := func(q string, args ...any) string {
		t.Helper()
		return testCount(t, pool, q, args...)
	}

	// Ensure dedicated F8 accounts & mappings exist so WIP, Labor, Overhead, Variance, Subcontract are clean and unambiguous
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("exec %s: %v", q, err)
		}
	}
	mustExec(`
		INSERT INTO account (id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen)
		VALUES
			('acc-f8-wip',  '1320', 'Barang Dalam Proses (WIP)', 'asset', 'stock', false, 'IDR', 'operating', true, false),
			('acc-f8-lab',  '5210', 'Upah Dibebankan Produksi',  'expense', 'expense', false, 'IDR', 'operating', true, false),
			('acc-f8-ovh',  '5220', 'Overhead Dibebankan',       'expense', 'expense', false, 'IDR', 'operating', true, false),
			('acc-f8-var',  '5230', 'Selisih Produksi',          'expense', 'expense', false, 'IDR', 'operating', true, false),
			('acc-f8-sub',  '5240', 'Beban Jasa Subkontrak',     'expense', 'expense', false, 'IDR', 'operating', true, false)
		ON CONFLICT (code) DO NOTHING
	`)
	wipAccID := one(`SELECT id FROM account WHERE code = '1320'`)
	labAccID := one(`SELECT id FROM account WHERE code = '5210'`)
	ovhAccID := one(`SELECT id FROM account WHERE code = '5220'`)
	varAccID := one(`SELECT id FROM account WHERE code = '5230'`)
	subAccID := one(`SELECT id FROM account WHERE code = '5240'`)
	for k, aid := range map[string]string{
		"wip_account":                 wipAccID,
		"labor_applied_account":       labAccID,
		"overhead_applied_account":    ovhAccID,
		"variance_account":            varAccID,
		"subcontract_expense_account": subAccID,
	} {
		mustExec(`
			INSERT INTO account_mapping (id, scope_type, scope_key, mapping_key, account_id, updated_by)
			VALUES ($1, 'transaction', 'production', $2, $3, 'test')
			ON CONFLICT (scope_type, scope_key, mapping_key) DO UPDATE SET account_id = EXCLUDED.account_id
		`, "map-f8-"+k, k, aid)
	}

	branchA := one(`SELECT id FROM branch WHERE code = 'JKT'`)
	branchB := one(`SELECT id FROM branch WHERE code <> 'JKT' ORDER BY code LIMIT 1`)
	stockAccID := one(`SELECT account_id FROM account_mapping WHERE scope_type='transaction' AND scope_key='inventory' AND mapping_key='stock_account'`)

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, email, role, branch string) *http.Cookie {
		t.Helper()
		return testCreateUser(t, env, admin, name, email, "MfgTestPass123!", []string{one(`SELECT id FROM role WHERE code=$1`, role)}, []string{branch})
	}
	prodRoleID := one(`SELECT id FROM role WHERE code = 'produksi'`)
	gudangRoleID := one(`SELECT id FROM role WHERE code = 'gudang'`)
	prodA := testCreateUser(t, env, admin, "Prod Uji A", "prod.a.f8@sirkula.local", "MfgTestPass123!", []string{prodRoleID, gudangRoleID}, []string{branchA})
	prodB := user("Prod Uji B", "prod.b.f8@sirkula.local", "produksi", branchB)
	salesA := user("Sales Uji A", "sales.a.f8@sirkula.local", "sales", branchA)

	createMaster := func(path string, body map[string]any) string {
		t.Helper()
		return testField(t, testPostCreated(t, env, path, body, admin), "id")
	}

	// Unauthenticated check
	if rec := doJSON(t, env.router, "GET", "/api/mfg/work-centers", nil, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth expected 401, got %d", rec.Code)
	}

	// Create warehouses: RM/FG regular, Quarantine, Subcontract
	whRM := createMaster("/api/warehouses", map[string]any{"branchId": branchA, "code": "WH-F8-RM", "name": "Gudang Bahan F8", "type": "regular", "stockAccountId": stockAccID, "active": true})
	whFG := createMaster("/api/warehouses", map[string]any{"branchId": branchA, "code": "WH-F8-FG", "name": "Gudang Jadi F8", "type": "regular", "stockAccountId": stockAccID, "active": true})
	whQ := createMaster("/api/warehouses", map[string]any{"branchId": branchA, "code": "WH-F8-Q", "name": "Gudang Karantina F8", "type": "quarantine", "stockAccountId": stockAccID, "active": true})
	whSub := createMaster("/api/warehouses", map[string]any{"branchId": branchA, "code": "WH-F8-SUB", "name": "Gudang Subkontrak F8", "type": "regular", "stockAccountId": stockAccID, "active": true})

	// Create UOM and Items per checklist Data Contoh:
	// Bahan A (ber-batch), Bahan B, Barang jadi FG (ber-batch)
	uomPCS := createMaster("/api/uoms", map[string]any{"code": "PC8", "name": "Pieces F8", "isIntegerOnly": true, "active": true})
	itemA := createMaster("/api/items", map[string]any{"sku": "F8-A", "name": "Bahan A", "itemType": "stock", "baseUomId": uomPCS, "hasBatch": true, "active": true})
	itemB := createMaster("/api/items", map[string]any{"sku": "F8-B", "name": "Bahan B", "itemType": "stock", "baseUomId": uomPCS, "hasBatch": false, "active": true})
	itemFG := createMaster("/api/items", map[string]any{"sku": "F8-FG", "name": "Barang Jadi FG", "itemType": "stock", "baseUomId": uomPCS, "hasBatch": true, "active": true})
	vendorID := createMaster("/api/parties", map[string]any{"code": "V-F8-01", "name": "PT Subkontrak Uji", "isSupplier": true, "isCustomer": false, "active": true})

	// Seed opening stock: A 100 pcs @10.000 (batch A1), B 50 pcs @4.000
	soBody := map[string]any{
		"branchId":    branchA,
		"postingDate": "2026-12-01",
		"lines": []map[string]any{
			{
				"itemId":      itemA,
				"warehouseId": whRM,
				"uomId":       uomPCS,
				"qty":         "100.000000",
				"unitCost":    "10000.000000",
				"allocations": []map[string]any{{"batchNo": "A1", "mfgDate": "2026-12-01", "baseQty": "100.000000"}},
			},
			{
				"itemId":      itemB,
				"warehouseId": whRM,
				"uomId":       uomPCS,
				"qty":         "50.000000",
				"unitCost":    "4000.000000",
			},
		},
	}
	soRaw := testPostCreated(t, env, "/api/stock-openings", soBody, prodA)
	soID := testField(t, soRaw, "id")
	if rec := doJSON(t, env.router, "POST", "/api/stock-openings/"+soID+"/post", map[string]any{"version": 1}, prodA, nil); rec.Code != http.StatusOK {
		t.Fatalf("post stock opening failed: %d %s", rec.Code, rec.Body.String())
	}

	call := func(method, path string, body any, c *http.Cookie, want int, out any) []byte {
		t.Helper()
		rec := doJSON(t, env.router, method, path, body, c, nil)
		if rec.Code != want {
			t.Fatalf("%s %s expected %d, got %d: %s", method, path, want, rec.Code, rec.Body.String())
		}
		if out != nil {
			var envResp struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envResp); err != nil {
				t.Fatalf("unmarshal envelope: %v", err)
			}
			if err := json.Unmarshal(envResp.Data, out); err != nil {
				t.Fatalf("unmarshal data: %v", err)
			}
		}
		return rec.Body.Bytes()
	}

	decEq := func(t *testing.T, label, gotStr, wantStr string) {
		t.Helper()
		g, err1 := decimal.NewFromString(gotStr)
		w, err2 := decimal.NewFromString(wantStr)
		if err1 != nil || err2 != nil || !g.Equal(w) {
			t.Fatalf("%s: got %s, want %s", label, gotStr, wantStr)
		}
	}

	// Setup WC1 (upah 60.000/jam, overhead 30.000/jam), Routing RT-FG (2 jam), BOM v1 (hasil 10 pcs; A 20, B 5)
	var wc struct {
		ID string `json:"id"`
	}
	// Permission check: sales cannot create work center; cross-branch prodB cannot create in branchA
	call("POST", "/api/mfg/work-centers", map[string]any{"branchId": branchA, "code": "WC-DENY", "name": "Deny"}, salesA, http.StatusForbidden, nil)
	call("POST", "/api/mfg/work-centers", map[string]any{"branchId": branchA, "code": "WC-DENY", "name": "Deny"}, prodB, http.StatusForbidden, nil)
	call("POST", "/api/mfg/work-centers", map[string]any{
		"branchId": branchA, "code": "WC1", "name": "Work Center 1",
		"laborRatePerHour": "60000.00", "overheadRatePerHour": "30000.00",
	}, prodA, http.StatusCreated, &wc)

	var rt struct {
		ID string `json:"id"`
	}
	call("POST", "/api/mfg/routings", map[string]any{
		"branchId": branchA, "code": "RT-FG", "name": "Routing FG",
		"operations": []map[string]any{{"sequence": 1, "workCenterId": wc.ID, "operationName": "Perakitan", "stdHours": "2.000000"}},
	}, prodA, http.StatusCreated, &rt)

	var bomV1 struct {
		ID              string `json:"id"`
		StdMaterialCost string `json:"stdMaterialCost"`
		StdLaborCost    string `json:"stdLaborCost"`
		StdOverheadCost string `json:"stdOverheadCost"`
		StdTotalCost    string `json:"stdTotalCost"`
		StdUnitCost     string `json:"stdUnitCost"`
	}
	call("POST", "/api/mfg/boms", map[string]any{
		"branchId": branchA, "code": "BOM-FG-V1", "itemId": itemFG,
		"outputQty": "10.000000", "uomId": uomPCS, "routingId": rt.ID,
		"lines": []map[string]any{
			{"itemId": itemA, "uomId": uomPCS, "qty": "20.000000", "scrapPercent": "0", "stdUnitCost": "10000.00"},
			{"itemId": itemB, "uomId": uomPCS, "qty": "5.000000", "scrapPercent": "0", "stdUnitCost": "4000.00"},
		},
	}, prodA, http.StatusCreated, &bomV1)
	decEq(t, "BOM stdMaterialCost", bomV1.StdMaterialCost, "220000.00")
	decEq(t, "BOM stdLaborCost", bomV1.StdLaborCost, "120000.00")
	decEq(t, "BOM stdOverheadCost", bomV1.StdOverheadCost, "60000.00")
	decEq(t, "BOM stdTotalCost", bomV1.StdTotalCost, "400000.00")
	decEq(t, "BOM stdUnitCost", bomV1.StdUnitCost, "40000.00")

	stockQty := func(itemID, whID string) string {
		return one(`SELECT COALESCE(qty,0)::text FROM stock_balance WHERE item_id=$1 AND warehouse_id=$2`, itemID, whID)
	}
	stockVal := func(itemID, whID string) string {
		return one(`SELECT COALESCE(value,0)::text FROM stock_balance WHERE item_id=$1 AND warehouse_id=$2`, itemID, whID)
	}

	// AC-F8-01: WO released with BOM v1, then BOM v2 changes A to 25 → old WO keeps 20, new WO gets 25
	t.Run("AC-F8-01_BOM_Versioning", func(t *testing.T) {
		var wo1 struct {
			ID string `json:"id"`
		}
		call("POST", "/api/mfg/work-orders", map[string]any{
			"branchId": branchA, "bomId": bomV1.ID, "sourceWarehouseId": whRM, "targetWarehouseId": whFG,
			"consumptionMode": "manual", "plannedQty": "10.000000", "postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, &wo1)
		var wo1Rel struct {
			Materials []struct {
				ItemID      string `json:"itemId"`
				RequiredQty string `json:"requiredQty"`
			} `json:"materials"`
		}
		call("POST", "/api/mfg/work-orders/"+wo1.ID+"/release", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, &wo1Rel)

		var bomV2 struct {
			ID         string `json:"id"`
			BomVersion int    `json:"bomVersion"`
		}
		call("POST", "/api/mfg/boms/"+bomV1.ID+"/new-version", map[string]any{
			"code": "BOM-FG-V2",
			"lines": []map[string]any{
				{"itemId": itemA, "uomId": uomPCS, "qty": "25.000000", "scrapPercent": "0", "stdUnitCost": "10000.00"},
				{"itemId": itemB, "uomId": uomPCS, "qty": "5.000000", "scrapPercent": "0", "stdUnitCost": "4000.00"},
			},
		}, prodA, http.StatusCreated, &bomV2)
		if bomV2.BomVersion != 2 {
			t.Fatalf("expected bomVersion 2, got %d", bomV2.BomVersion)
		}

		// Check old WO still requires 20 of A
		call("GET", "/api/mfg/work-orders/"+wo1.ID, nil, prodA, http.StatusOK, &wo1Rel)
		for _, m := range wo1Rel.Materials {
			if m.ItemID == itemA {
				decEq(t, "WO1 keeps 20", m.RequiredQty, "20")
			}
		}

		// New WO on BOM v2 requires 25 of A
		var wo2 struct {
			ID string `json:"id"`
		}
		call("POST", "/api/mfg/work-orders", map[string]any{
			"branchId": branchA, "bomId": bomV2.ID, "sourceWarehouseId": whRM, "targetWarehouseId": whFG,
			"consumptionMode": "manual", "plannedQty": "10.000000", "postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, &wo2)
		var wo2Rel struct {
			Materials []struct {
				ItemID      string `json:"itemId"`
				RequiredQty string `json:"requiredQty"`
			} `json:"materials"`
		}
		call("POST", "/api/mfg/work-orders/"+wo2.ID+"/release", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, &wo2Rel)
		for _, m := range wo2Rel.Materials {
			if m.ItemID == itemA {
				decEq(t, "WO2 uses 25", m.RequiredQty, "25")
			}
		}
		// Cancel both clean WOs so subsequent tests start cleanly
		call("POST", "/api/mfg/work-orders/"+wo1.ID+"/cancel", map[string]any{"reason": "cleanup"}, prodA, http.StatusOK, nil)
		call("POST", "/api/mfg/work-orders/"+wo2.ID+"/cancel", map[string]any{"reason": "cleanup"}, prodA, http.StatusOK, nil)
	})

	// AC-F8-02: Full WO cycle 10 pcs, issue A=20 B=5, JC 2h, output 10 FG-001, close → A=80, B=45, FG=10 @40.000, variance=0, WIP=0
	t.Run("AC-F8-02_Full_WO_Cycle", func(t *testing.T) {
		var wo struct {
			ID         string `json:"id"`
			Operations []struct {
				ID string `json:"id"`
			} `json:"operations"`
		}
		call("POST", "/api/mfg/work-orders", map[string]any{
			"branchId": branchA, "bomId": bomV1.ID, "sourceWarehouseId": whRM, "targetWarehouseId": whFG,
			"consumptionMode": "manual", "plannedQty": "10.000000", "postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, &wo)
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/release", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, &wo)

		call("POST", "/api/mfg/work-orders/"+wo.ID+"/issues", map[string]any{
			"postingDate": "2026-12-26",
			"lines": []map[string]any{
				{"itemId": itemA, "qty": "20.000000", "allocations": []map[string]any{{"batchNo": "A1", "baseQty": "20.000000"}}},
				{"itemId": itemB, "qty": "5.000000"},
			},
		}, prodA, http.StatusCreated, nil)

		call("POST", "/api/mfg/job-cards", map[string]any{
			"workOrderId": wo.ID, "operationId": wo.Operations[0].ID, "employeeName": "Budi",
			"hours": "2.000000", "completedQty": "10.000000", "scrapQty": "0", "pendingQty": "0",
			"postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, nil)

		call("POST", "/api/mfg/work-orders/"+wo.ID+"/outputs", map[string]any{
			"postingDate": "2026-12-26", "qty": "10.000000",
			"allocations": []map[string]any{{"batchNo": "FG-001", "mfgDate": "2026-12-26", "baseQty": "10.000000"}},
		}, prodA, http.StatusCreated, nil)

		var closed struct {
			Status       string `json:"status"`
			VarianceCost string `json:"varianceCost"`
			WipBalance   string `json:"wipBalance"`
		}
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/close", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, &closed)
		if closed.Status != "closed" {
			t.Fatalf("expected closed, got %s", closed.Status)
		}
		decEq(t, "variance", closed.VarianceCost, "0")
		decEq(t, "wip", closed.WipBalance, "0")
		decEq(t, "stock A", stockQty(itemA, whRM), "80")
		decEq(t, "stock B", stockQty(itemB, whRM), "45")
		decEq(t, "stock FG qty", stockQty(itemFG, whFG), "10")
		decEq(t, "stock FG val", stockVal(itemFG, whFG), "400000")

		// AC-F8-08: bidirectional batch traceability FG-001 <-> A1
		var trFG struct {
			Inputs []struct {
				BatchNo string `json:"batchNo"`
			} `json:"inputs"`
		}
		call("GET", "/api/mfg/traceability?batchNo=FG-001&itemId="+itemFG, nil, prodA, http.StatusOK, &trFG)
		if len(trFG.Inputs) == 0 || trFG.Inputs[0].BatchNo != "A1" {
			t.Fatalf("expected FG-001 input batch A1, got %+v", trFG.Inputs)
		}
		var trA1 struct {
			Outputs []struct {
				BatchNo string `json:"batchNo"`
			} `json:"outputs"`
		}
		call("GET", "/api/mfg/traceability?batchNo=A1&itemId="+itemA, nil, prodA, http.StatusOK, &trA1)
		if len(trA1.Outputs) == 0 || trA1.Outputs[0].BatchNo != "FG-001" {
			t.Fatalf("expected A1 output batch FG-001, got %+v", trA1.Outputs)
		}
	})

	// AC-F8-03 & AC-F8-04: partial output 6 pcs -> WIP 160.000, status partial; then extra A=1, output 4, close -> variance 10.000, WIP 0
	t.Run("AC-F8-03_04_Partial_And_Variance", func(t *testing.T) {
		var wo struct {
			ID         string `json:"id"`
			Status     string `json:"status"`
			WipBalance string `json:"wipBalance"`
			Operations []struct {
				ID string `json:"id"`
			} `json:"operations"`
		}
		call("POST", "/api/mfg/work-orders", map[string]any{
			"branchId": branchA, "bomId": bomV1.ID, "sourceWarehouseId": whRM, "targetWarehouseId": whFG,
			"consumptionMode": "manual", "plannedQty": "10.000000", "postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, &wo)
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/release", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, &wo)
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/issues", map[string]any{
			"postingDate": "2026-12-26",
			"lines": []map[string]any{
				{"itemId": itemA, "qty": "20.000000", "allocations": []map[string]any{{"batchNo": "A1", "baseQty": "20.000000"}}},
				{"itemId": itemB, "qty": "5.000000"},
			},
		}, prodA, http.StatusCreated, nil)
		call("POST", "/api/mfg/job-cards", map[string]any{
			"workOrderId": wo.ID, "operationId": wo.Operations[0].ID, "hours": "2.000000",
			"completedQty": "6.000000", "scrapQty": "0", "pendingQty": "4.000000", "postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, nil)

		// AC-F8-07 / D-09: completed + scrap > operation qty must be rejected (pending is not permanent consumption).
		call("POST", "/api/mfg/job-cards", map[string]any{
			"workOrderId": wo.ID, "operationId": wo.Operations[0].ID, "hours": "0.5",
			"completedQty": "5.000000", "scrapQty": "0", "pendingQty": "0", "postingDate": "2026-12-26",
		}, prodA, http.StatusBadRequest, nil)

		call("POST", "/api/mfg/work-orders/"+wo.ID+"/outputs", map[string]any{
			"postingDate": "2026-12-26", "qty": "6.000000",
			"allocations": []map[string]any{{"batchNo": "FG-002", "mfgDate": "2026-12-26", "baseQty": "6.000000"}},
		}, prodA, http.StatusCreated, nil)

		call("GET", "/api/mfg/work-orders/"+wo.ID, nil, prodA, http.StatusOK, &wo)
		if wo.Status != "partial" {
			t.Fatalf("expected partial status, got %s", wo.Status)
		}
		decEq(t, "WIP partial", wo.WipBalance, "160000")

		// Check WIP summary invariant while WO is open
		var wipSum struct {
			TotalWipWorkOrders string `json:"totalWipWorkOrders"`
			WipAccountBalance  string `json:"wipAccountBalance"`
			Balanced           bool   `json:"balanced"`
		}
		call("GET", "/api/mfg/wip-summary?branchId="+branchA, nil, prodA, http.StatusOK, &wipSum)
		if !wipSum.Balanced {
			t.Fatalf("WIP not balanced: WO=%s ACC=%s", wipSum.TotalWipWorkOrders, wipSum.WipAccountBalance)
		}

		// AC-F8-04 / D-07: extra A=1 without isExtra must be rejected (400).
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/issues", map[string]any{
			"postingDate": "2026-12-26",
			"lines":       []map[string]any{{"itemId": itemA, "qty": "1.000000", "allocations": []map[string]any{{"batchNo": "A1", "baseQty": "1.000000"}}}},
		}, prodA, http.StatusBadRequest, nil)
		// Extra A=1 with isExtra by user WITHOUT production:approve must be rejected (403).
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/issues", map[string]any{
			"postingDate": "2026-12-26", "isExtra": true, "extraReason": "Tambahan susut proses uji",
			"lines": []map[string]any{{"itemId": itemA, "qty": "1.000000", "allocations": []map[string]any{{"batchNo": "A1", "baseQty": "1.000000"}}}},
		}, prodA, http.StatusForbidden, nil)
		// Approver with production:approve + production:post succeeds -> output 4, close -> variance 10.000, WIP 0.
		apprRole := mustDataMap(t, doJSON(t, env.router, "POST", "/api/roles", map[string]any{
			"code": "f8_prod_appr", "name": "Approver Produksi F8", "reason": "Uji D-07",
			"permissions": []map[string]string{
				{"resource": "production", "action": "view"},
				{"resource": "production", "action": "post"},
				{"resource": "production", "action": "approve"},
			},
		}, admin, nil), http.StatusCreated)["id"].(string)
		prodAppr := testCreateUser(t, env, admin, "Prod Approver F8", "prod.appr@sirkula.local", "TestPass123!", []string{apprRole}, []string{branchA})
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/issues", map[string]any{
			"postingDate": "2026-12-26", "isExtra": true, "extraReason": "Tambahan susut proses uji",
			"lines": []map[string]any{{"itemId": itemA, "qty": "1.000000", "allocations": []map[string]any{{"batchNo": "A1", "baseQty": "1.000000"}}}},
		}, prodAppr, http.StatusCreated, nil)
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/outputs", map[string]any{
			"postingDate": "2026-12-26", "qty": "4.000000",
			"allocations": []map[string]any{{"batchNo": "FG-003", "mfgDate": "2026-12-26", "baseQty": "4.000000"}},
		}, prodA, http.StatusCreated, nil)
		var closed struct {
			VarianceCost string `json:"varianceCost"`
			WipBalance   string `json:"wipBalance"`
		}
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/close", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, &closed)
		decEq(t, "variance loss", closed.VarianceCost, "10000")
		decEq(t, "wip after close", closed.WipBalance, "0")
	})

	// AC-F8-05: backflush with insufficient stock rejects entire output
	t.Run("AC-F8-05_Backflush_Atomic", func(t *testing.T) {
		beforeA := stockQty(itemA, whRM)
		beforeFG := stockQty(itemFG, whFG)
		var wo struct {
			ID string `json:"id"`
		}
		call("POST", "/api/mfg/work-orders", map[string]any{
			"branchId": branchA, "bomId": bomV1.ID, "sourceWarehouseId": whRM, "targetWarehouseId": whFG,
			"consumptionMode": "backflush", "plannedQty": "100.000000", "postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, &wo)
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/release", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, &wo)
		rec := doJSON(t, env.router, "POST", "/api/mfg/work-orders/"+wo.ID+"/outputs", map[string]any{
			"postingDate": "2026-12-26", "qty": "100.000000",
			"allocations": []map[string]any{{"batchNo": "FG-BF-FAIL", "baseQty": "100.000000"}},
		}, prodA, nil)
		if rec.Code < 400 {
			t.Fatalf("expected backflush to fail on insufficient stock, got %d", rec.Code)
		}
		decEq(t, "A unchanged", stockQty(itemA, whRM), beforeA)
		decEq(t, "FG unchanged", stockQty(itemFG, whFG), beforeFG)
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/cancel", map[string]any{"reason": "cleanup"}, prodA, http.StatusOK, nil)
	})

	// AC-F8-06: scrap 5% on A -> required 21 for 10 pcs
	t.Run("AC-F8-06_Scrap_Percent", func(t *testing.T) {
		var bomScrap struct {
			Lines []struct {
				ItemID       string `json:"itemId"`
				EffectiveQty string `json:"effectiveQty"`
			} `json:"lines"`
		}
		call("POST", "/api/mfg/boms", map[string]any{
			"branchId": branchA, "code": "BOM-FG-SCRAP", "itemId": itemFG,
			"outputQty": "10.000000", "uomId": uomPCS, "isDefault": false,
			"lines": []map[string]any{
				{"itemId": itemA, "uomId": uomPCS, "qty": "20.000000", "scrapPercent": "5", "stdUnitCost": "10000.00"},
			},
		}, prodA, http.StatusCreated, &bomScrap)
		decEq(t, "effectiveQty with 5% scrap", bomScrap.Lines[0].EffectiveQty, "21")
	})

	// AC-F8-09: production QC fails -> batch FG-QC-FAIL marked 'ditolak'
	t.Run("AC-F8-09_Production_QC_Fail", func(t *testing.T) {
		var wo struct {
			ID string `json:"id"`
		}
		call("POST", "/api/mfg/work-orders", map[string]any{
			"branchId": branchA, "bomId": bomV1.ID, "sourceWarehouseId": whRM, "targetWarehouseId": whFG,
			"consumptionMode": "manual", "plannedQty": "5.000000", "postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, &wo)
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/release", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, &wo)
		rec := doJSON(t, env.router, "POST", "/api/mfg/work-orders/"+wo.ID+"/outputs", map[string]any{
			"postingDate": "2026-12-26", "qty": "5.000000", "requireQc": true,
			"allocations": []map[string]any{{"batchNo": "FG-QC-FAIL", "mfgDate": "2026-12-26", "baseQty": "5.000000"}},
		}, prodA, nil)
		if rec.Code != http.StatusCreated {
			t.Fatalf("output with QC failed: %d %s", rec.Code, rec.Body.String())
		}
		var outEnv struct {
			Inspection struct {
				ID string `json:"id"`
			} `json:"inspection"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &outEnv)
		call("POST", "/api/mfg/quality-inspections/"+outEnv.Inspection.ID+"/decide", map[string]any{
			"decision": "failed", "postingDate": "2026-12-26", "reason": "Cacat visual",
		}, prodA, http.StatusOK, nil)
		qs := one(`SELECT quality_status FROM batch WHERE item_id=$1 AND batch_no='FG-QC-FAIL'`, itemFG)
		if qs != "ditolak" {
			t.Fatalf("expected quality_status=ditolak, got %s", qs)
		}
	})

	// AC-F8-10: incoming goods inspection quarantine -> passed (available) or failed (returned)
	t.Run("AC-F8-10_Incoming_QI", func(t *testing.T) {
		// Create stock opening into quarantine for batch IN-Q1 and IN-Q2
		for _, bn := range []string{"IN-Q1", "IN-Q2"} {
			so := testPostCreated(t, env, "/api/stock-openings", map[string]any{
				"branchId": branchA, "postingDate": "2026-12-26",
				"lines": []map[string]any{{
					"itemId": itemA, "warehouseId": whQ, "uomId": uomPCS,
					"qty": "5.000000", "unitCost": "10000.000000",
					"allocations": []map[string]any{{"batchNo": bn, "mfgDate": "2026-12-26", "baseQty": "5.000000"}},
				}},
			}, prodA)
			sid := testField(t, so, "id")
			if rec := doJSON(t, env.router, "POST", "/api/stock-openings/"+sid+"/post", map[string]any{"version": 1}, prodA, nil); rec.Code != http.StatusOK {
				t.Fatalf("post quarantine opening failed: %d %s", rec.Code, rec.Body.String())
			}
		}
		b1 := one(`SELECT id FROM batch WHERE item_id=$1 AND batch_no='IN-Q1'`, itemA)
		b2 := one(`SELECT id FROM batch WHERE item_id=$1 AND batch_no='IN-Q2'`, itemA)
		// D-02: fake goods_receipt sourceId must be rejected (404).
		call("POST", "/api/mfg/quality-inspections", map[string]any{
			"branchId": branchA, "sourceType": "goods_receipt", "sourceId": "gr-fake-999",
			"itemId": itemA, "batchId": b1, "warehouseId": whQ, "targetWarehouseId": whRM,
			"qty": "5.000000", "unitCost": "10000.00", "inspectionDate": "2026-12-26",
		}, prodA, http.StatusNotFound, nil)
		// Seed real posted goods receipts matching D-02 source validation.
		suppID := one(`SELECT id FROM party WHERE is_supplier = true LIMIT 1`)
		for _, grID := range []string{"gr-test-1", "gr-test-2"} {
			mustExec(`
				INSERT INTO goods_receipt (id, branch_id, vendor_id, warehouse_id, doc_date, posting_date, status, inspection_required, created_by)
				VALUES ($1, $2, $3, $4, '2026-12-26', '2026-12-26', 'posted', false, 'test')
				ON CONFLICT (id) DO NOTHING
			`, grID, branchA, suppID, whQ)
			mustExec(`
				INSERT INTO goods_receipt_line (id, receipt_id, line_no, item_id, stock_warehouse_id, uom_id, qty_received, conversion_factor, base_qty, unit_cost, line_value)
				VALUES ($1, $2, 1, $3, $4, $5, 5.000000, 1.000000000, 5.000000, 10000.000000, 50000.00)
				ON CONFLICT (id) DO NOTHING
			`, grID+"-l1", grID, itemA, whQ, uomPCS)
		}
		var qi1, qi2 struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		call("POST", "/api/mfg/quality-inspections", map[string]any{
			"branchId": branchA, "sourceType": "goods_receipt", "sourceId": "gr-test-1",
			"itemId": itemA, "batchId": b1, "warehouseId": whQ, "targetWarehouseId": whRM,
			"qty": "5.000000", "unitCost": "10000.00", "inspectionDate": "2026-12-26",
		}, prodA, http.StatusCreated, &qi1)
		call("POST", "/api/mfg/quality-inspections/"+qi1.ID+"/decide", map[string]any{
			"decision": "passed", "postingDate": "2026-12-26", "reason": "OK",
		}, prodA, http.StatusOK, &qi1)
		if qs := one(`SELECT quality_status FROM batch WHERE id=$1`, b1); qs != "tersedia" {
			t.Fatalf("expected IN-Q1 tersedia, got %s", qs)
		}

		call("POST", "/api/mfg/quality-inspections", map[string]any{
			"branchId": branchA, "sourceType": "goods_receipt", "sourceId": "gr-test-2",
			"itemId": itemA, "batchId": b2, "warehouseId": whQ, "targetWarehouseId": whRM,
			"qty": "5.000000", "unitCost": "10000.00", "inspectionDate": "2026-12-26",
		}, prodA, http.StatusCreated, &qi2)
		call("POST", "/api/mfg/quality-inspections/"+qi2.ID+"/decide", map[string]any{
			"decision": "failed", "postingDate": "2026-12-26", "reason": "Rusak",
		}, prodA, http.StatusOK, &qi2)
		call("POST", "/api/mfg/quality-inspections/"+qi2.ID+"/return", map[string]any{
			"postingDate": "2026-12-26", "reason": "Retur pemasok",
		}, prodA, http.StatusOK, &qi2)
		if qi2.Status != "returned" {
			t.Fatalf("expected returned, got %s", qi2.Status)
		}
	})

	// AC-F8-11: subcontract send A 20 (200.000), fee 50.000, receive 10 pcs -> value 250.000 (25.000/pcs)
	t.Run("AC-F8-11_Subcontract", func(t *testing.T) {
		var sub struct {
			ID                string `json:"id"`
			Status            string `json:"status"`
			TotalReceivedCost string `json:"totalReceivedCost"`
		}
		call("POST", "/api/mfg/subcontract-orders", map[string]any{
			"branchId": branchA, "vendorId": vendorID, "outputItemId": itemFG,
			"plannedOutputQty": "10.000000", "sourceWarehouseId": whRM,
			"vendorWarehouseId": whSub, "targetWarehouseId": whFG,
			"serviceFee": "50000.00", "postingDate": "2026-12-26",
			"materials": []map[string]any{{"itemId": itemA, "uomId": uomPCS, "plannedQty": "20.000000"}},
		}, prodA, http.StatusCreated, &sub)
		call("POST", "/api/mfg/subcontract-orders/"+sub.ID+"/send", map[string]any{
			"postingDate": "2026-12-26",
			"materials":   []map[string]any{{"itemId": itemA, "qty": "20.000000", "allocations": []map[string]any{{"batchNo": "A1", "baseQty": "20.000000"}}}},
		}, prodA, http.StatusOK, &sub)
		decEq(t, "stock A in vendor WH", stockQty(itemA, whSub), "20")
		call("POST", "/api/mfg/subcontract-orders/"+sub.ID+"/receive", map[string]any{
			"postingDate": "2026-12-26", "receivedQty": "10.000000", "serviceFee": "50000.00",
			"allocations": []map[string]any{{"batchNo": "SC-FG-01", "mfgDate": "2026-12-26", "baseQty": "10.000000"}},
		}, prodA, http.StatusOK, &sub)
		decEq(t, "subcontract totalReceivedCost", sub.TotalReceivedCost, "250000")
		decEq(t, "vendor WH emptied", stockQty(itemA, whSub), "0")
	})

	// AC-F8-12: demand forecast upsert/import without duplication
	t.Run("AC-F8-12_Demand_Forecast", func(t *testing.T) {
		call("POST", "/api/mfg/demand-forecasts", map[string]any{
			"branchId": branchA, "itemId": itemFG, "period": "2027-01", "forecastQty": "20.000000",
		}, prodA, http.StatusOK, nil)
		call("POST", "/api/mfg/demand-forecasts/import", map[string]any{
			"branchId": branchA,
			"rows":     []map[string]any{{"itemId": itemFG, "period": "2027-01", "forecastQty": "30.000000"}},
		}, prodA, http.StatusOK, nil)
		if cnt := one(`SELECT count(*) FROM demand_forecast WHERE branch_id=$1 AND item_id=$2 AND period='2027-01'`, branchA, itemFG); cnt != "1" {
			t.Fatalf("expected 1 forecast row, got %s", cnt)
		}
		decEq(t, "updated forecast", one(`SELECT forecast_qty::text FROM demand_forecast WHERE branch_id=$1 AND item_id=$2 AND period='2027-01'`, branchA, itemFG), "30")
	})

	// AC-F8-13: MRP netting idempotent (run twice doesn't duplicate proposals)
	t.Run("AC-F8-13_MRP_Idempotent", func(t *testing.T) {
		// D-19: stok tersedia MRP mengecualikan batch ditolak/ditahan/kedaluwarsa.
		onHandFG, _ := decimal.NewFromString(one(`SELECT COALESCE(SUM(sbb.qty),0)::text FROM stock_batch_balance sbb JOIN batch b ON b.id=sbb.batch_id JOIN warehouse w ON w.id=sbb.warehouse_id WHERE sbb.item_id=$1 AND w.branch_id=$2 AND w.type='regular' AND b.quality_status='tersedia' AND b.active=true`, itemFG, branchA))
		openWO, _ := decimal.NewFromString(one(`SELECT COALESCE(SUM(GREATEST(planned_qty-produced_qty,0)),0)::text FROM mfg_work_order WHERE item_id=$1 AND branch_id=$2 AND status IN ('released','in_progress','partial')`, itemFG, branchA))
		demandFG := onHandFG.Add(openWO).Add(decimal.NewFromInt(15))
		// Run twice on 2027-01
		var mrpRes struct {
			Proposals []struct {
				ProposalType string `json:"proposalType"`
				ItemID       string `json:"itemId"`
				NetQty       string `json:"netQty"`
			} `json:"proposals"`
		}
		for i := 0; i < 2; i++ {
			call("POST", "/api/mfg/mrp/run", map[string]any{
				"branchId": branchA, "period": "2027-01", "ignoreScrap": true,
				"demands": []map[string]any{{"itemId": itemFG, "qty": demandFG.StringFixed(6)}},
			}, prodA, http.StatusOK, &mrpRes)
		}
		if cnt := one(`SELECT count(*) FROM mfg_mrp_proposal WHERE branch_id=$1 AND period='2027-01' AND proposal_type='work_order' AND item_id=$2`, branchA, itemFG); cnt != "1" {
			t.Fatalf("expected 1 WO proposal after 2 runs, got %s", cnt)
		}
		for _, p := range mrpRes.Proposals {
			if p.ProposalType == "work_order" && p.ItemID == itemFG {
				decEq(t, "MRP WO net qty", p.NetQty, "15")
			}
		}
	})

	// AC-F8-14: idempotency key on release returns 1 doc
	t.Run("AC-F8-14_Idempotency", func(t *testing.T) {
		var wo struct {
			ID string `json:"id"`
		}
		call("POST", "/api/mfg/work-orders", map[string]any{
			"branchId": branchA, "bomId": bomV1.ID, "sourceWarehouseId": whRM, "targetWarehouseId": whFG,
			"consumptionMode": "manual", "plannedQty": "5.000000", "postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, &wo)
		hdr := map[string]string{"Idempotency-Key": "f8-idem-issue-1"}
		body := map[string]any{
			"postingDate": "2026-12-26",
			"lines":       []map[string]any{{"itemId": itemB, "qty": "1.000000"}},
		}
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/release", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, nil)
		r1 := doJSON(t, env.router, "POST", "/api/mfg/work-orders/"+wo.ID+"/issues", body, prodA, hdr)
		r2 := doJSON(t, env.router, "POST", "/api/mfg/work-orders/"+wo.ID+"/issues", body, prodA, hdr)
		if r1.Code != http.StatusCreated || r2.Code != http.StatusCreated {
			t.Fatalf("idem expected 201/201, got %d/%d", r1.Code, r2.Code)
		}
		if cnt := one(`SELECT count(*) FROM mfg_material_issue WHERE work_order_id=$1`, wo.ID); cnt != "1" {
			t.Fatalf("expected 1 issue doc, got %s", cnt)
		}
	})

	// AC-F8-15: cancel posted material issue restores stock and batch
	t.Run("AC-F8-15_Cancel_Issue_Restores", func(t *testing.T) {
		beforeA := stockQty(itemA, whRM)
		var wo struct {
			ID string `json:"id"`
		}
		call("POST", "/api/mfg/work-orders", map[string]any{
			"branchId": branchA, "bomId": bomV1.ID, "sourceWarehouseId": whRM, "targetWarehouseId": whFG,
			"consumptionMode": "manual", "plannedQty": "5.000000", "postingDate": "2026-12-26",
		}, prodA, http.StatusCreated, &wo)
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/release", map[string]any{"postingDate": "2026-12-26"}, prodA, http.StatusOK, nil)
		var iss struct {
			ID string `json:"id"`
		}
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/issues", map[string]any{
			"postingDate": "2026-12-26",
			"lines":       []map[string]any{{"itemId": itemA, "qty": "2.000000", "allocations": []map[string]any{{"batchNo": "A1", "baseQty": "2.000000"}}}},
		}, prodA, http.StatusCreated, &iss)
		call("POST", "/api/mfg/work-orders/"+wo.ID+"/issues/"+iss.ID+"/cancel", map[string]any{
			"postingDate": "2026-12-26", "reason": "Salah input",
		}, prodA, http.StatusOK, nil)
		decEq(t, "stock A restored", stockQty(itemA, whRM), beforeA)
	})

	// Invariant: Stock ledger sum == stock balance sum
	ledgerSum := one(`SELECT COALESCE(SUM(value_delta),0)::text FROM stock_ledger WHERE branch_id=$1`, branchA)
	balSum := one(`SELECT COALESCE(SUM(sb.value),0)::text FROM stock_balance sb JOIN warehouse w ON w.id=sb.warehouse_id WHERE w.branch_id=$1`, branchA)
	decEq(t, "stock ledger == stock balance", ledgerSum, balSum)
}
