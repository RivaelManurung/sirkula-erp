package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sirkula/api/internal/shared"
	"testing"
	"time"

	"sirkula/api/internal/db"
)

func TestPOGapStage1_UnitPriceMatch(t *testing.T) {
	env := setupEnterpriseEnv(t, "pogap1", 54411)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, role string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "PoGapPass123!", []string{role}, []string{"branch-jkt"})
	}
	fin := user("pg1.fin", "role-finance")
	buyer := user("pg1.buyer", "role-pembelian")
	gudang := user("pg1.gudang", "role-gudang")

	const br, wh = "branch-jkt", "wh-jkt-utama"
	today := shared.TodayDate(shared.DefaultTimezone)
	testGetData := func(url string, c *http.Cookie) map[string]any {
		t.Helper()
		rec := doCoreReq(t, env.router, http.MethodGet, url, nil, c, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", url, rec.Code, rec.Body.String())
		}
		var out struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("GET %s decode: %v", url, err)
		}
		return out.Data
	}
	head := func(extra map[string]any) map[string]any {
		m := map[string]any{"branchId": br, "docDate": today, "postingDate": today}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	vendor := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PG1-V", "name": "Pemasok Gap 1", "isSupplier": true}, admin)["id"].(string)
	// Create item with base UoM pcs and alternate UoM dus (1 dus = 12 pcs).
	item := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "PG1-ITEM", "name": "Barang Gap 1", "itemType": "stock", "baseUomId": "uom-pcs",
	}, admin)["id"].(string)
	// Ensure uom-box exists (or create one).
	var boxUOM string
	err = pool.QueryRow(ctx, `SELECT id FROM uom WHERE lower(code) IN ('dus','box') LIMIT 1`).Scan(&boxUOM)
	if err != nil {
		boxUOM = testPostCreated(t, env, "/api/uoms", map[string]any{"code": "DUS1", "name": "Dus Gap 1"}, admin)["id"].(string)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO item_uom (id, item_id, uom_id, conversion_factor) VALUES ('iu-pg1-box', $1, $2, 12) ON CONFLICT DO NOTHING`, item, boxUOM); err != nil {
		t.Fatalf("insert item_uom: %v", err)
	}

	t.Run("PO03_RFQAwardConversionFactor", func(t *testing.T) {
		rfq := testPostCreated(t, env, "/api/rfqs", map[string]any{
			"branchId": br, "docDate": today, "vendorIds": []string{vendor},
			"lines": []map[string]any{
				{"itemId": item, "warehouseId": wh, "uomId": boxUOM, "qty": "2"},
			},
		}, buyer)
		rfqID := rfq["id"].(string)
		rfqLineID := testList(t, rfq, "lines")[0].(map[string]any)["id"].(string)
		testPost(t, env, "/api/rfqs/"+rfqID+"/send", map[string]any{"version": testInt(t, rfq, "version")}, buyer)
		testPostCreated(t, env, "/api/rfqs/"+rfqID+"/quotes", map[string]any{
			"vendorId": vendor, "quoteDate": today, "leadTimeDays": 3, "paymentTerms": "NET30",
			"lines": []map[string]any{
				{"rfqLineId": rfqLineID, "unitPrice": "120000", "leadTimeDays": 3},
			},
		}, buyer)
		rfq = testGetData("/api/rfqs/"+rfqID, buyer)
		award := testPost(t, env, "/api/rfqs/"+rfqID+"/award", map[string]any{
			"version": testInt(t, rfq, "version"), "vendorId": vendor, "warehouseId": wh,
		}, buyer)
		poID := award["poId"].(string)
		po := testGetData("/api/purchase-orders/"+poID, buyer)
		line := testList(t, po, "lines")[0].(map[string]any)
		if line["conversionFactor"] != "12.000000000" {
			t.Errorf("PO-03: conversionFactor mau 12.000000000, dapat %v", line["conversionFactor"])
		}
	})

	t.Run("PO04_LastPriceUOMConversion", func(t *testing.T) {
		po1 := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{
				{"itemId": item, "uomId": boxUOM, "qty": "1", "unitPrice": "120000"},
			},
		}), buyer)
		testPost(t, env, "/api/purchase-orders/"+po1["id"].(string)+"/post", map[string]any{"version": testInt(t, po1, "version")}, buyer)

		// Endpoint last-price with uomId=uom-pcs must convert 120000/dus -> 10000/pcs.
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/last-price?vendorId="+vendor+"&itemId="+item+"&uomId=uom-pcs", nil, buyer, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("last-price: %d %s", rec.Code, rec.Body.String())
		}
		var lp struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &lp)
		if lp.Data["unitPrice"] != "10000.00" {
			t.Errorf("PO-04 endpoint: unitPrice untuk pcs mau 10000.00, dapat %v", lp.Data["unitPrice"])
		}

		// Creating PO with empty unitPrice in uom-pcs must convert 120000/dus -> 10000/pcs.
		po2 := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{
				{"itemId": item, "uomId": "uom-pcs", "qty": "5"},
			},
		}), buyer)
		if po2["grandTotal"] != "50000.00" {
			t.Errorf("PO-04 auto-fill: grandTotal untuk 5 pcs mau 50000.00, dapat %v", po2["grandTotal"])
		}
	})

	t.Run("PO02_ThreeWayMatchSameRawPriceDiffUOM", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{
				{"itemId": item, "uomId": boxUOM, "qty": "1", "unitPrice": "12000"},
			},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)

		gr := testPostCreated(t, env, "/api/goods-receipts", head(map[string]any{
			"vendorId": vendor, "poId": po["id"], "warehouseId": wh,
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "1"}},
		}), gudang)
		testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/post", map[string]any{"version": testInt(t, gr, "version")}, gudang)

		// Bill with same raw price 12000, but uom-pcs instead of uom-box (12x higher!)
		bill := testPostCreated(t, env, "/api/vendor-bills", head(map[string]any{
			"vendorId": vendor, "vendorBillNo": "PG1-UOM-1", "poId": po["id"],
			"lines": []map[string]any{{"itemId": item, "poLineId": poLine, "uomId": "uom-pcs", "qty": "12", "unitPrice": "12000"}},
		}), fin)
		if bill["matchStatus"] != "selisih" {
			t.Errorf("PO-02 UOM: matchStatus mau selisih, dapat %v (notes=%v)", bill["matchStatus"], bill["matchNotes"])
		}
	})

	t.Run("PO02_ThreeWayMatchDiscountAndTax", func(t *testing.T) {
		taxID := testPostCreated(t, env, "/api/tax-codes", map[string]any{
			"code": "PG1-PPN", "name": "PPN Gap 1", "direction": "both", "treatment": "taxable", "priceInclusive": false,
		}, admin)["id"].(string)
		testPostCreated(t, env, "/api/tax-codes/"+taxID+"/rates", map[string]any{
			"effectiveFrom": "2020-01-01", "ratePercent": "11", "dppNumerator": 1, "dppDenominator": 1,
		}, admin)
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{
				{"itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000", "discountPercent": "10", "taxCodeId": taxID},
			},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)

		gr := testPostCreated(t, env, "/api/goods-receipts", head(map[string]any{
			"vendorId": vendor, "poId": po["id"], "warehouseId": wh,
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "10"}},
		}), gudang)
		testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/post", map[string]any{"version": testInt(t, gr, "version")}, gudang)

		// Discount mismatch: PO 10%, Bill 0%
		billDisc := testPostCreated(t, env, "/api/vendor-bills", head(map[string]any{
			"vendorId": vendor, "vendorBillNo": "PG1-DISC-1", "poId": po["id"],
			"lines": []map[string]any{{"itemId": item, "poLineId": poLine, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000", "discountPercent": "0", "taxCodeId": taxID}},
		}), fin)
		if billDisc["matchStatus"] != "selisih" {
			t.Errorf("PO-02 Diskon: matchStatus mau selisih, dapat %v", billDisc["matchStatus"])
		}

		// Tax mismatch: PO PPN 11%, Bill different tax rate 5%
		taxID2 := testPostCreated(t, env, "/api/tax-codes", map[string]any{
			"code": "PG1-PPN5", "name": "PPN 5 Gap 1", "direction": "both", "treatment": "taxable", "priceInclusive": false,
		}, admin)["id"].(string)
		testPostCreated(t, env, "/api/tax-codes/"+taxID2+"/rates", map[string]any{
			"effectiveFrom": "2020-01-01", "ratePercent": "5", "dppNumerator": 1, "dppDenominator": 1,
		}, admin)
		billTax := testPostCreated(t, env, "/api/vendor-bills", head(map[string]any{
			"vendorId": vendor, "vendorBillNo": "PG1-TAX-1", "poId": po["id"],
			"lines": []map[string]any{{"itemId": item, "poLineId": poLine, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000", "discountPercent": "10", "taxCodeId": taxID2}},
		}), fin)
		if billTax["matchStatus"] != "selisih" {
			t.Errorf("PO-02 Pajak: matchStatus mau selisih, dapat %v", billTax["matchStatus"])
		}
	})
}

func TestPOGapStage2_RevisionsAndDraft(t *testing.T) {
	env := setupEnterpriseEnv(t, "pogap2", 54412)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, role string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "PoGapPass123!", []string{role}, []string{"branch-jkt"})
	}
	buyer := user("pg2.buyer", "role-pembelian")
	gudang := user("pg2.gudang", "role-gudang")
	owner := user("pg2.owner", "role-pemilik")

	const br, wh = "branch-jkt", "wh-jkt-utama"
	today := shared.TodayDate(shared.DefaultTimezone)
	head := func(extra map[string]any) map[string]any {
		m := map[string]any{"branchId": br, "docDate": today, "postingDate": today}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	wh2 := testPostCreated(t, env, "/api/warehouses", map[string]any{"branchId": br, "code": "WH-PG2", "name": "Gudang PG2"}, admin)["id"].(string)
	vendor1 := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PG2-V1", "name": "Pemasok 1", "isSupplier": true}, admin)["id"].(string)
	vendor2 := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PG2-V2", "name": "Pemasok 2", "isSupplier": true}, admin)["id"].(string)
	item1 := testPostCreated(t, env, "/api/items", map[string]any{"sku": "PG2-I1", "name": "Barang 1", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	item2 := testPostCreated(t, env, "/api/items", map[string]any{"sku": "PG2-I2", "name": "Barang 2", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)

	t.Run("PO06_BlockChangingReceivedLineItemUOMPrice", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor1, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": item1, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000"}},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, "/api/goods-receipts", head(map[string]any{
			"vendorId": vendor1, "poId": po["id"], "warehouseId": wh,
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "5"}},
		}), gudang)
		testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/post", map[string]any{"version": testInt(t, gr, "version")}, gudang)

		// Attempt to change item on received line -> must be rejected (409/400).
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/purchase-orders/"+po["id"].(string)+"/revise-lines", map[string]any{
			"version": testInt(t, po, "version"), "reason": "ganti barang",
			"lines": []map[string]any{{"id": poLine, "itemId": item2, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000"}},
		}, buyer, nil)
		if rec.Code < 400 {
			t.Errorf("PO-06 ganti barang: mau ditolak 4xx, dapat %d", rec.Code)
		}
		// Attempt to change price on received line -> must be rejected (409/400).
		rec2 := doCoreReq(t, env.router, http.MethodPost, "/api/purchase-orders/"+po["id"].(string)+"/revise-lines", map[string]any{
			"version": testInt(t, po, "version"), "reason": "ganti harga",
			"lines": []map[string]any{{"id": poLine, "itemId": item1, "uomId": "uom-pcs", "qty": "10", "unitPrice": "15000"}},
		}, buyer, nil)
		if rec2.Code < 400 {
			t.Errorf("PO-06 ganti harga: mau ditolak 4xx, dapat %d", rec2.Code)
		}
	})

	t.Run("PO12_RevisePreservesOmittedLineFields", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor1, "warehouseId": wh,
			"lines": []map[string]any{{
				"itemId": item1, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000",
				"description": "Deskripsi khusus", "notes": "Catatan khusus", "warehouseId": wh2,
			}},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)

		rev := testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/revise-lines", map[string]any{
			"version": testInt(t, po, "version"), "reason": "tambah qty",
			"lines": []map[string]any{{"id": poLine, "itemId": item1, "uomId": "uom-pcs", "qty": "12", "unitPrice": "10000"}},
		}, buyer)
		line := testList(t, rev, "lines")[0].(map[string]any)
		if line["description"] != "Deskripsi khusus" {
			t.Errorf("PO-12 description hilang: dapat %v", line["description"])
		}
		if line["notes"] != "Catatan khusus" {
			t.Errorf("PO-12 notes hilang: dapat %v", line["notes"])
		}
		if line["warehouseId"] != wh2 {
			t.Errorf("PO-12 warehouseId berubah: mau %s, dapat %v", wh2, line["warehouseId"])
		}
	})

	t.Run("PO11_UpdateDraftHeaderFields", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor1, "warehouseId": wh, "notes": "Catatan awal",
			"lines": []map[string]any{{"itemId": item1, "uomId": "uom-pcs", "qty": "2", "unitPrice": "5000"}},
		}), buyer)
		rec := doCoreReq(t, env.router, http.MethodPut, "/api/purchase-orders/"+po["id"].(string), head(map[string]any{
			"version": testInt(t, po, "version"), "vendorId": vendor2, "warehouseId": wh2, "notes": "",
			"lines": []map[string]any{{"itemId": item1, "uomId": "uom-pcs", "qty": "2", "unitPrice": "5000"}},
		}), buyer, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT PO draft: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out.Data["vendorId"] != vendor2 {
			t.Errorf("PO-11 vendorId tidak berubah: mau %s, dapat %v", vendor2, out.Data["vendorId"])
		}
		if out.Data["warehouseId"] != wh2 {
			t.Errorf("PO-11 warehouseId tidak berubah: mau %s, dapat %v", wh2, out.Data["warehouseId"])
		}
		if out.Data["notes"] != nil && out.Data["notes"] != "" {
			t.Errorf("PO-11 notes tidak dikosongkan: dapat %v", out.Data["notes"])
		}
	})

	t.Run("PO10_RejectRevisionKeepsPostedAndNumber", func(t *testing.T) {
		// Add an approval rule for PO >= 1,000,000 requiring role-pemilik.
		testPostCreated(t, env, "/api/approval-rules", map[string]any{
			"docType": "purchase_order", "branchId": br, "minAmount": "1000000", "roleId": "role-pemilik",
		}, admin)
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor1, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": item1, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000"}},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		origNumber := po["number"].(string)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)

		// Revise qty up so grandTotal = 2,000,000 -> pending_approval.
		rev := testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/revise-lines", map[string]any{
			"version": testInt(t, po, "version"), "reason": "naik qty besar",
			"lines": []map[string]any{{"id": poLine, "itemId": item1, "uomId": "uom-pcs", "qty": "200", "unitPrice": "10000"}},
		}, buyer)
		if rev["status"] != "pending_approval" {
			t.Fatalf("expected pending_approval, got %v", rev["status"])
		}
		aprID := rev["approval"].(map[string]any)["id"].(string)
		testPost(t, env, "/api/approvals/"+aprID+"/decide", map[string]any{"decision": "tolak", "reason": "terlalu mahal"}, owner)

		rec := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/"+po["id"].(string), nil, buyer, nil)
		var out struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out.Data["status"] != "posted" {
			t.Errorf("PO-10 status setelah revisi ditolak: mau posted, dapat %v", out.Data["status"])
		}
		if out.Data["number"] != origNumber {
			t.Errorf("PO-10 number berubah: mau %s, dapat %v", origNumber, out.Data["number"])
		}
		if out.Data["grandTotal"] != "100000.00" {
			t.Errorf("PO-10 grandTotal harus kembali ke 100000.00, dapat %v", out.Data["grandTotal"])
		}
	})
}

func TestPOGapStage3_ReturnsInspectionJournals(t *testing.T) {
	env := setupEnterpriseEnv(t, "pogap3", 54413)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, role string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "PoGapPass123!", []string{role}, []string{"branch-jkt"})
	}
	fin := user("pg3.fin", "role-finance")
	buyer := user("pg3.buyer", "role-pembelian")
	gudang := user("pg3.gudang", "role-gudang")

	const br, wh = "branch-jkt", "wh-jkt-utama"
	today := shared.TodayDate(shared.DefaultTimezone)
	head := func(extra map[string]any) map[string]any {
		m := map[string]any{"branchId": br, "docDate": today, "postingDate": today}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	vendor := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PG3-V", "name": "Pemasok 3", "isSupplier": true}, admin)["id"].(string)
	item := testPostCreated(t, env, "/api/items", map[string]any{"sku": "PG3-I", "name": "Barang 3", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)

	// Create distinct stock account and quarantine warehouse for PO-09.
	var invParent *string
	var tmp string
	_ = pool.QueryRow(ctx, `SELECT parent_id FROM account WHERE account_type = 'stock' AND is_group = false LIMIT 1`).Scan(&tmp)
	if tmp != "" {
		invParent = &tmp
	}
	qAcc := testPostCreated(t, env, "/api/accounts", map[string]any{
		"code": "1499-PG3", "name": "Persediaan Karantina PG3", "rootType": "asset", "accountType": "stock",
		"parentId": invParent, "isGroup": false, "currency": "IDR",
	}, admin)["id"].(string)
	qWh := testPostCreated(t, env, "/api/warehouses", map[string]any{
		"branchId": br, "code": "WH-KAR-PG3", "name": "Karantina PG3", "warehouseType": "quarantine", "inventoryAccountId": qAcc,
	}, admin)["id"].(string)

	t.Run("PO01_ReturnGRNINotDoubleReversed", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000"}},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)

		gr := testPostCreated(t, env, "/api/goods-receipts", head(map[string]any{
			"vendorId": vendor, "poId": po["id"], "warehouseId": wh,
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "10"}},
		}), gudang)
		gr = testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/post", map[string]any{"version": testInt(t, gr, "version")}, gudang)
		grLine := testList(t, gr, "lines")[0].(map[string]any)["id"].(string)

		// Bill 6 of 10 -> 4 unbilled.
		bill := testPostCreated(t, env, "/api/vendor-bills", head(map[string]any{
			"vendorId": vendor, "vendorBillNo": "PG3-B1", "poId": po["id"],
			"lines": []map[string]any{{"itemId": item, "poLineId": poLine, "receiptLineId": grLine, "uomId": "uom-pcs", "qty": "6", "unitPrice": "10000"}},
		}), fin)
		testPost(t, env, "/api/vendor-bills/"+bill["id"].(string)+"/post", map[string]any{"version": testInt(t, bill, "version")}, fin)

		// Return 4 -> consumes all 4 unbilled (GRNI = 40000, net = 0).
		ret1 := testPostCreated(t, env, "/api/purchase-returns", head(map[string]any{
			"receiptId": gr["id"], "reason": "retur unbilled",
			"lines": []map[string]any{{"receiptLineId": grLine, "qty": "4"}},
		}), fin)
		ret1 = testPost(t, env, "/api/purchase-returns/"+ret1["id"].(string)+"/post", map[string]any{"version": testInt(t, ret1, "version")}, fin)
		r1Line := testList(t, ret1, "lines")[0].(map[string]any)
		if r1Line["grniAmount"] != "40000.00" {
			t.Errorf("PO-01 retur 1: grniAmount mau 40000.00, dapat %v", r1Line["grniAmount"])
		}

		// Return 4 more -> MUST reduce payable (grniAmount = 0, netAmount = 40000), NOT GRNI again!
		ret2 := testPostCreated(t, env, "/api/purchase-returns", head(map[string]any{
			"receiptId": gr["id"], "reason": "retur billed",
			"lines": []map[string]any{{"receiptLineId": grLine, "qty": "4"}},
		}), fin)
		r2Line := testList(t, ret2, "lines")[0].(map[string]any)
		if r2Line["grniAmount"] != "0.00" {
			t.Errorf("PO-01 retur 2: grniAmount mau 0.00 (jangan balik dobel), dapat %v", r2Line["grniAmount"])
		}
		if r2Line["netAmount"] != "40000.00" {
			t.Errorf("PO-01 retur 2: netAmount mau 40000.00, dapat %v", r2Line["netAmount"])
		}
	})

	t.Run("PO07_ReturnTaxInclusiveNoDoubleExtract", func(t *testing.T) {
		taxInc := testPostCreated(t, env, "/api/tax-codes", map[string]any{
			"code": "PG3-INC", "name": "PPN Inklusif PG3", "direction": "both", "treatment": "taxable", "priceInclusive": true,
		}, admin)["id"].(string)
		testPostCreated(t, env, "/api/tax-codes/"+taxInc+"/rates", map[string]any{
			"effectiveFrom": "2020-01-01", "ratePercent": "11", "dppNumerator": 1, "dppDenominator": 1,
		}, admin)
		// 10 pcs @ 11100 (tax inclusive 11%) -> net = 100000.00, tax = 11000.00, total = 111000.00.
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "11100", "taxCodeId": taxInc}},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)

		gr := testPostCreated(t, env, "/api/goods-receipts", head(map[string]any{
			"vendorId": vendor, "poId": po["id"], "warehouseId": wh,
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "10"}},
		}), gudang)
		gr = testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/post", map[string]any{"version": testInt(t, gr, "version")}, gudang)
		grLine := testList(t, gr, "lines")[0].(map[string]any)["id"].(string)

		bill := testPostCreated(t, env, "/api/vendor-bills", head(map[string]any{
			"vendorId": vendor, "vendorBillNo": "PG3-INC-1", "poId": po["id"],
			"lines": []map[string]any{{"itemId": item, "poLineId": poLine, "receiptLineId": grLine, "uomId": "uom-pcs", "qty": "10", "unitPrice": "11100", "taxCodeId": taxInc}},
		}), fin)
		testPost(t, env, "/api/vendor-bills/"+bill["id"].(string)+"/post", map[string]any{"version": testInt(t, bill, "version")}, fin)

		ret := testPostCreated(t, env, "/api/purchase-returns", head(map[string]any{
			"receiptId": gr["id"], "reason": "retur inklusif",
			"lines": []map[string]any{{"receiptLineId": grLine, "qty": "10"}},
		}), fin)
		rLine := testList(t, ret, "lines")[0].(map[string]any)
		if rLine["netAmount"] != "100000.00" || rLine["taxAmount"] != "11000.00" {
			t.Errorf("PO-07 retur inklusif: mau net=100000.00 tax=11000.00, dapat net=%v tax=%v", rLine["netAmount"], rLine["taxAmount"])
		}
	})

	t.Run("PO08_BillBlocksPendingInspectionReceipt", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "5", "unitPrice": "10000"}},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)

		gr := testPostCreated(t, env, "/api/goods-receipts", head(map[string]any{
			"vendorId": vendor, "poId": po["id"], "warehouseId": wh, "inspectionRequired": true, "quarantineWarehouseId": qWh,
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "5"}},
		}), gudang)
		gr = testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/post", map[string]any{"version": testInt(t, gr, "version")}, gudang)
		grLine := testList(t, gr, "lines")[0].(map[string]any)["id"].(string)

		rec := doCoreReq(t, env.router, http.MethodPost, "/api/vendor-bills", head(map[string]any{
			"vendorId": vendor, "vendorBillNo": "PG3-INSP-1", "poId": po["id"],
			"lines": []map[string]any{{"itemId": item, "poLineId": poLine, "receiptLineId": grLine, "uomId": "uom-pcs", "qty": "5", "unitPrice": "10000"}},
		}), fin, nil)
		if rec.Code < 400 {
			t.Errorf("PO-08: tagihan ke GR menunggu inspeksi harus ditolak 4xx, dapat %d", rec.Code)
		}
	})

	t.Run("PO09_InspectionJournalBalancesPerAccount", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "5", "unitPrice": "20000"}},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)

		gr := testPostCreated(t, env, "/api/goods-receipts", head(map[string]any{
			"vendorId": vendor, "poId": po["id"], "warehouseId": wh, "inspectionRequired": true, "quarantineWarehouseId": qWh,
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "5"}},
		}), gudang)
		gr = testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/post", map[string]any{"version": testInt(t, gr, "version")}, gudang)
		grLine := testList(t, gr, "lines")[0].(map[string]any)["id"].(string)

		// Reject all 5 -> quarantine stock account must net to 0 across receipt + inspect journals!
		testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/inspect", map[string]any{
			"version": testInt(t, gr, "version"), "postingDate": today,
			"lines": []map[string]any{{"lineId": grLine, "decision": "tolak", "reason": "rusak"}},
		}, gudang)

		var qNet string
		if err := pool.QueryRow(ctx, `
			SELECT COALESCE(SUM(jl.debit - jl.credit), 0)::numeric(18,2)::text
			FROM journal_line jl JOIN journal_entry je ON je.id = jl.entry_id
			WHERE je.source_id = $1 AND jl.account_id = $2
		`, gr["id"].(string), qAcc).Scan(&qNet); err != nil {
			t.Fatalf("query quarantine account net: %v", err)
		}
		if qNet != "0.00" {
			t.Errorf("PO-09 tolak: saldo akun karantina (%s) mau 0.00, dapat %s", qAcc, qNet)
		}
	})
}

func TestPOGapStage456_ApprovalChainAndExtras(t *testing.T) {
	env := setupEnterpriseEnv(t, "pogap456", 54414)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, role string, branches ...string) *http.Cookie {
		if len(branches) == 0 {
			branches = []string{"branch-jkt"}
		}
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "PoGapPass123!", []string{role}, branches)
	}
	fin := user("pg4.fin", "role-finance")
	buyer := user("pg4.buyer", "role-pembelian")
	buyerSby := user("pg4.buyersby", "role-pembelian", "branch-sby")
	gudang := user("pg4.gudang", "role-gudang")
	owner := user("pg4.owner", "role-pemilik")

	const br, wh = "branch-jkt", "wh-jkt-utama"
	today := shared.TodayDate(shared.DefaultTimezone)
	nextWeek := time.Now().UTC().AddDate(0, 0, 7).Format("2006-01-02")
	head := func(extra map[string]any) map[string]any {
		m := map[string]any{"branchId": br, "docDate": today, "postingDate": today}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	vendor := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "PG4-V", "name": "Pemasok 4", "isSupplier": true,
	}, admin)["id"].(string)
	if _, err := pool.Exec(ctx, `INSERT INTO party_address (id, party_id, label, address_type, address, city, is_default) VALUES ('pa-pg4-1', $1, 'Kantor', 'billing', 'Jl. Sudirman No. 99', 'Jakarta', true)`, vendor); err != nil {
		t.Fatalf("insert party_address: %v", err)
	}
	item := testPostCreated(t, env, "/api/items", map[string]any{"sku": "PG4-I", "name": "Barang 4", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)

	t.Run("PO16_PROverOrderBlocked", func(t *testing.T) {
		pr := testPostCreated(t, env, "/api/purchase-requests", map[string]any{
			"branchId": br, "docDate": today, "neededDate": nextWeek,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "10"}},
		}, buyer)
		pr = testPost(t, env, "/api/purchase-requests/"+pr["id"].(string)+"/post", map[string]any{"version": testInt(t, pr, "version")}, buyer)
		prLine := testList(t, pr, "lines")[0].(map[string]any)["id"].(string)

		// First PO orders 6 -> OK.
		testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh, "purchaseRequestId": pr["id"],
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "6", "unitPrice": "10000", "sourceLineId": prLine}},
		}), buyer)

		// Second PO tries to order 5 (6 + 5 > 10) -> must be rejected!
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh, "purchaseRequestId": pr["id"],
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "5", "unitPrice": "10000", "sourceLineId": prLine}},
		}), buyer, nil)
		if rec.Code < 400 {
			t.Errorf("PO-16: pesanan melebihi sisa PR harus ditolak 4xx, dapat %d", rec.Code)
		}
	})

	t.Run("PO28_PRListTotalAndReportDefaultDate", func(t *testing.T) {
		// Create one PR in branch-jkt, check branch-sby user's meta.total.
		testPostCreated(t, env, "/api/purchase-requests", map[string]any{
			"branchId": br, "docDate": today, "neededDate": nextWeek,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "3"}},
		}, buyer)
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-requests", nil, buyerSby, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET PR sby: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Data []map[string]any `json:"data"`
			Meta map[string]any   `json:"meta"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if int(out.Meta["total"].(float64)) != len(out.Data) {
			t.Errorf("PO-28 B18: meta.total (%v) tidak cocok dengan jumlah baris cabang sendiri (%d)", out.Meta["total"], len(out.Data))
		}

		// Purchasing report without 'from' param must succeed (no YYYY-MM-MM bug).
		recRep := doCoreReq(t, env.router, http.MethodGet, "/api/reports/purchasing", nil, fin, nil)
		if recRep.Code != http.StatusOK {
			t.Errorf("PO-28 B20: GET /api/reports/purchasing tanpa 'from' mau 200, dapat %d: %s", recRep.Code, recRep.Body.String())
		}
	})

	t.Run("PO15_DebitNotePriceIncreaseOnPaidBill", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "2", "unitPrice": "50000"}},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)
		poLine := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, "/api/goods-receipts", head(map[string]any{
			"vendorId": vendor, "poId": po["id"], "warehouseId": wh,
			"lines": []map[string]any{{"poLineId": poLine, "qtyReceived": "2"}},
		}), gudang)
		testPost(t, env, "/api/goods-receipts/"+gr["id"].(string)+"/post", map[string]any{"version": testInt(t, gr, "version")}, gudang)
		bill := testPostCreated(t, env, "/api/vendor-bills", head(map[string]any{
			"vendorId": vendor, "vendorBillNo": "PG4-PAID-1", "poId": po["id"],
			"lines": []map[string]any{{"itemId": item, "poLineId": poLine, "uomId": "uom-pcs", "qty": "2", "unitPrice": "50000"}},
		}), fin)
		bill = testPost(t, env, "/api/vendor-bills/"+bill["id"].(string)+"/post", map[string]any{"version": testInt(t, bill, "version")}, fin)

		// Pay bill in full using bank account.
		var bankAcc string
		if err := pool.QueryRow(ctx, `SELECT id FROM bank_account WHERE active = true LIMIT 1`).Scan(&bankAcc); err == nil && bankAcc != "" {
			pay := testPostCreated(t, env, "/api/payments", head(map[string]any{
				"vendorId": vendor, "bankAccountId": bankAcc, "method": "transfer", "amount": "100000",
				"allocations": []map[string]any{{"billId": bill["id"], "amount": "100000"}},
			}), fin)
			testPost(t, env, "/api/payments/"+pay["id"].(string)+"/post", map[string]any{"version": testInt(t, pay, "version")}, fin)
		}
		// Now create & post a credit-direction debit note (price increase of 10000).
		dn := testPostCreated(t, env, "/api/debit-notes", head(map[string]any{
			"vendorId": vendor, "billId": bill["id"], "direction": "credit", "reason": "koreksi naik",
			"lines": []map[string]any{{"description": "Selisih harga naik", "qty": "1", "unitPrice": "10000"}},
		}), fin)
		rec := doCoreReq(t, env.router, http.MethodPost, "/api/debit-notes/"+dn["id"].(string)+"/post", map[string]any{"version": testInt(t, dn, "version")}, fin, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("PO-15: debit note naik harga pada tagihan lunas mau 200, dapat %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("PO27_PO30_PO32_PO38_PrintNeededDateConfirmationPriceList", func(t *testing.T) {
		term := testPostCreated(t, env, "/api/terms-templates", map[string]any{
			"code": "PG4-SY", "name": "Syarat PG4", "content": "Barang dikirim dalam 7 hari kerja.",
		}, admin)["id"].(string)
		payTerm := testPostCreated(t, env, "/api/payment-terms", map[string]any{
			"code": "PG4-NET15", "name": "Net 15 Hari",
			"lines": []map[string]any{{"days": 15, "portionPercent": "100", "base": "invoice_date"}},
		}, admin)["id"].(string)

		// Vendor price list (PO-38)
		testPostCreated(t, env, "/api/vendor-price-lists", map[string]any{
			"vendorId": vendor, "code": "VPL-PG4", "name": "Daftar Harga PG4", "effectiveFrom": "2020-01-01",
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "minQty": "1", "unitPrice": "77000"}},
		}, buyer)

		// last-price returns vendor_price_list price
		lpRec := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/last-price?vendorId="+vendor+"&itemId="+item+"&uomId=uom-pcs", nil, buyer, nil)
		var lp struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(lpRec.Body.Bytes(), &lp)
		if lp.Data["unitPrice"] != "77000.00" || lp.Data["source"] != "vendor_price_list" {
			t.Errorf("PO-38 last-price: mau 77000.00 dari vendor_price_list, dapat %v", lp.Data)
		}

		// Create PO omitting unitPrice -> auto-filled from vendor price list (PO-38) + neededDate (PO-30) + terms/payTerm (PO-27)
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh, "neededDate": nextWeek,
			"termsTemplateId": term, "paymentTermId": payTerm,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "2", "neededDate": nextWeek}},
		}), buyer)
		if po["grandTotal"] != "154000.00" {
			t.Errorf("PO-38 auto-fill PO: mau 154000.00, dapat %v", po["grandTotal"])
		}
		if po["neededDate"] != nextWeek {
			t.Errorf("PO-30 header neededDate: mau %s, dapat %v", nextWeek, po["neededDate"])
		}
		if testList(t, po, "lines")[0].(map[string]any)["neededDate"] != nextWeek {
			t.Errorf("PO-30 line neededDate: mau %s", nextWeek)
		}
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)

		// PO-32: set vendor confirmation after posting
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/vendor-confirmation", map[string]any{
			"version": testInt(t, po, "version"), "vendorConfirmationNo": "VCONF-2026-01", "vendorConfirmationDate": today,
		}, buyer)
		if po["vendorConfirmationNo"] != "VCONF-2026-01" || po["vendorConfirmationDate"] != today {
			t.Errorf("PO-32: konfirmasi pemasok tidak tersimpan: %v / %v", po["vendorConfirmationNo"], po["vendorConfirmationDate"])
		}

		// PO-27 / PO-21: Print HTML contains vendor address, payment term, warehouse, terms text
		recPrint := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/"+po["id"].(string)+"/print", nil, buyer, nil)
		body := recPrint.Body.String()
		for _, want := range []string{"Jl. Sudirman No. 99", "Jakarta", "Net 15 Hari", "Barang dikirim dalam 7 hari kerja.", "Gudang"} {
			if !containsStr(body, want) {
				t.Errorf("PO-27 cetak PO tidak mengandung %q", want)
			}
		}
	})

	t.Run("PO13_MultiLevelApproval", func(t *testing.T) {
		// Level 1: role-finance (>= 100000), Level 2: role-pemilik (>= 500000)
		testPostCreated(t, env, "/api/approval-rules/multi-level", map[string]any{
			"docType": "purchase_order", "branchId": br, "level": 1, "triggerKind": "amount", "thresholdValue": "100000", "roleId": "role-finance",
		}, admin)
		testPostCreated(t, env, "/api/approval-rules/multi-level", map[string]any{
			"docType": "purchase_order", "branchId": br, "level": 2, "triggerKind": "amount", "thresholdValue": "500000", "roleId": "role-pemilik",
		}, admin)
		po := testPostCreated(t, env, "/api/purchase-orders", head(map[string]any{
			"vendorId": vendor, "warehouseId": wh,
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "100000"}},
		}), buyer)
		po = testPost(t, env, "/api/purchase-orders/"+po["id"].(string)+"/submit", map[string]any{"version": testInt(t, po, "version")}, buyer)
		if po["status"] != "pending_approval" {
			t.Fatalf("expected pending_approval, got %v", po["status"])
		}
		aprID := po["approval"].(map[string]any)["id"].(string)
		var stepCount int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM approval_step WHERE request_id = $1`, aprID).Scan(&stepCount)
		if stepCount != 2 {
			t.Fatalf("PO-13: diharapkan 2 approval_step, dapat %d", stepCount)
		}
		// Level 1 approve (finance) -> still pending_approval!
		testPost(t, env, "/api/approvals/"+aprID+"/decide", map[string]any{"decision": "setujui", "reason": "ok level 1"}, fin)
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/"+po["id"].(string), nil, buyer, nil)
		var mid struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &mid)
		if mid.Data["status"] != "pending_approval" {
			t.Errorf("PO-13: setelah level 1 setujui harus tetap pending_approval, dapat %v", mid.Data["status"])
		}
		// Level 2 approve (owner) -> approved!
		testPost(t, env, "/api/approvals/"+aprID+"/decide", map[string]any{"decision": "setujui", "reason": "ok level 2"}, owner)
		rec2 := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/"+po["id"].(string), nil, buyer, nil)
		var done struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(rec2.Body.Bytes(), &done)
		if done.Data["status"] != "approved" {
			t.Errorf("PO-13: setelah level 2 setujui harus approved, dapat %v", done.Data["status"])
		}
	})
}

func containsStr(haystack, needle string) bool {
	return len(needle) == 0 || (len(haystack) >= len(needle) && (func() bool {
		for i := 0; i <= len(haystack)-len(needle); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})())
}
