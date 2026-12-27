package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"sirkula/api/internal/shared"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/db"
)

func TestPORound5Features(t *testing.T) {
	env := setupEnterpriseEnv(t, "por5", 54421)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, role string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "PoRound5Pass123!", []string{role}, []string{"branch-jkt"})
	}
	buyer := user("r5.buyer", "role-pembelian")
	gudang := user("r5.gudang", "role-gudang")
	fin := user("r5.fin", "role-finance")
	const br, wh = "branch-jkt", "wh-jkt-utama"
	today := shared.TodayDate(shared.DefaultTimezone)

	vendor := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "R5-V", "name": "Pemasok Putaran 5", "isSupplier": true,
	}, admin)["id"].(string)
	item := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "R5-ITEM", "name": "Barang Putaran 5", "itemType": "stock", "baseUomId": "uom-pcs",
	}, admin)["id"].(string)
	var boxUOM string
	if err := pool.QueryRow(ctx, `SELECT id FROM uom WHERE lower(code) IN ('dus','box') LIMIT 1`).Scan(&boxUOM); err != nil {
		boxUOM = testPostCreated(t, env, "/api/uoms", map[string]any{"code": "DUSR5", "name": "Dus R5"}, admin)["id"].(string)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO item_uom (id, item_id, uom_id, conversion_factor) VALUES ('iu-r5-box', $1, $2, 12) ON CONFLICT DO NOTHING`, item, boxUOM); err != nil {
		t.Fatalf("insert item_uom: %v", err)
	}

	mustDecEq := func(t *testing.T, label, a, b string) {
		t.Helper()
		da, err1 := decimal.NewFromString(strings.TrimSpace(a))
		dbv, err2 := decimal.NewFromString(strings.TrimSpace(b))
		if err1 != nil || err2 != nil || !da.Equal(dbv) {
			t.Fatalf("%s: expected %s, got %s", label, b, a)
		}
	}

	t.Run("PO31_QuoteLinesToPO", func(t *testing.T) {
		rfqID := "rfq-r5-001"
		rfqLineID := "rfql-r5-001"
		quoteID := "rfqq-r5-001"
		quoteLineID := "rfqql-r5-001"

		if _, err := pool.Exec(ctx, `
			INSERT INTO rfq (id, number, branch_id, doc_date, status, created_by)
			VALUES ($1, 'RFQ-R5-001', $2, $3::date, 'sent', 'system')
		`, rfqID, br, today); err != nil {
			t.Fatalf("insert rfq: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO rfq_line (id, rfq_id, line_no, item_id, uom_id, qty, warehouse_id, notes)
			VALUES ($1, $2, 1, $3, $4, 5, $5, 'Dari penawaran')
		`, rfqLineID, rfqID, item, boxUOM, wh); err != nil {
			t.Fatalf("insert rfq_line: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO rfq_quote (id, rfq_id, vendor_id, quote_date, payment_terms, total_amount, notes, created_by)
			VALUES ($1, $2, $3, $4::date, 'NET 30', 600000, 'Penawaran A', 'system')
		`, quoteID, rfqID, vendor, today); err != nil {
			t.Fatalf("insert rfq_quote: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO rfq_quote_line (id, quote_id, rfq_line_id, unit_price, line_total, notes)
			VALUES ($1, $2, $3, 120000, 600000, 'Harga khusus dus')
		`, quoteLineID, quoteID, rfqLineID); err != nil {
			t.Fatalf("insert rfq_quote_line: %v", err)
		}

		res := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/quote-lines/"+quoteID, nil, buyer, nil)
		prev := mustDataMap(t, res, http.StatusOK)
		lines := testList(t, prev, "lines")
		if len(lines) != 1 {
			t.Fatalf("expected 1 quote line, got %d", len(lines))
		}
		l0 := lines[0].(map[string]any)
		if l0["uomId"].(string) != boxUOM {
			t.Fatalf("expected uomId %s, got %v", boxUOM, l0["uomId"])
		}
		mustDecEq(t, "conversionFactor", l0["conversionFactor"].(string), "12")
		mustDecEq(t, "unitPrice", l0["unitPrice"].(string), "120000")

		po := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId":         br,
			"vendorId":         vendor,
			"warehouseId":      wh,
			"docDate":          today,
			"sourceRfqQuoteId": quoteID,
			"lines": []map[string]any{
				{
					"itemId":            l0["itemId"],
					"uomId":             l0["uomId"],
					"qty":               l0["qty"],
					"unitPrice":         l0["unitPrice"],
					"sourceQuoteLineId": l0["sourceQuoteLineId"],
				},
			},
		}, buyer)
		if po["sourceRfqQuoteId"] != quoteID {
			t.Fatalf("expected sourceRfqQuoteId %s, got %v", quoteID, po["sourceRfqQuoteId"])
		}
		poLines := testList(t, po, "lines")
		if poLines[0].(map[string]any)["sourceQuoteLineId"] != quoteLineID {
			t.Fatalf("expected sourceQuoteLineId %s, got %v", quoteLineID, poLines[0].(map[string]any)["sourceQuoteLineId"])
		}
	})

	t.Run("PO34_AddressesAndContactsSnapshotAndPrint", func(t *testing.T) {
		addrID := "paddr-r5-001"
		contID := "pcont-r5-001"
		if _, err := pool.Exec(ctx, `
			INSERT INTO party_address (id, party_id, label, address_type, address, city, postal_code, is_default)
			VALUES ($1, $2, 'Kantor Utama', 'billing', 'Jl. Sudirman No. 10', 'Jakarta', '10220', true)
		`, addrID, vendor); err != nil {
			t.Fatalf("insert party_address: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO party_contact (id, party_id, name, role_title, phone, email, is_primary)
			VALUES ($1, $2, 'Budi Pemasok', 'Sales', '08123456789', 'budi@vendor.test', true)
		`, contID, vendor); err != nil {
			t.Fatalf("insert party_contact: %v", err)
		}

		po := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId":                br,
			"vendorId":                vendor,
			"warehouseId":             wh,
			"docDate":                 today,
			"vendorAddressId":         addrID,
			"vendorContactId":         contID,
			"shippingAddressSnapshot": "Gudang Kirim Blok B, Bekasi",
			"billingAddressSnapshot":  "Kantor Pusat Menara 1, Jakarta",
			"lines": []map[string]any{
				{"itemId": item, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000"},
			},
		}, buyer)
		poID := po["id"].(string)
		if !strings.Contains(fmt.Sprint(po["vendorAddressSnapshot"]), "Jl. Sudirman No. 10") {
			t.Fatalf("expected vendorAddressSnapshot, got %v", po["vendorAddressSnapshot"])
		}
		if !strings.Contains(fmt.Sprint(po["vendorContactSnapshot"]), "Budi Pemasok") {
			t.Fatalf("expected vendorContactSnapshot, got %v", po["vendorContactSnapshot"])
		}

		// Mutate master address after PO creation to verify snapshot immutability.
		_, _ = pool.Exec(ctx, `UPDATE party_address SET address = 'Jl. Berubah Total' WHERE id = $1`, addrID)

		res := doCoreReq(t, env.router, http.MethodGet, "/api/purchase-orders/"+poID+"/print", nil, buyer, nil)
		if res.Code != http.StatusOK {
			t.Fatalf("print failed: %d %s", res.Code, res.Body.String())
		}
		html := res.Body.String()
		for _, want := range []string{"Jl. Sudirman No. 10", "Budi Pemasok", "Gudang Kirim Blok B", "Kantor Pusat Menara 1"} {
			if !strings.Contains(html, want) {
				t.Fatalf("print HTML missing %q", want)
			}
		}
	})

	t.Run("PO35_PaymentSchedule100PercentAndRounding", func(t *testing.T) {
		testExpect(t, env, http.MethodPost, "/api/purchase-orders", map[string]any{
			"branchId":    br,
			"vendorId":    vendor,
			"warehouseId": wh,
			"docDate":     today,
			"paymentSchedule": []map[string]any{
				{"dueDate": "2027-01-10", "portionPercent": "30"},
				{"dueDate": "2027-02-10", "portionPercent": "60"},
			},
			"lines": []map[string]any{
				{"itemId": item, "uomId": "uom-pcs", "qty": "1", "unitPrice": "100"},
			},
		}, buyer, http.StatusBadRequest)

		po := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId":    br,
			"vendorId":    vendor,
			"warehouseId": wh,
			"docDate":     today,
			"paymentSchedule": []map[string]any{
				{"dueDate": "2027-01-10", "portionPercent": "33.3333", "description": "Tahap 1"},
				{"dueDate": "2027-02-10", "portionPercent": "33.3333", "description": "Tahap 2"},
				{"dueDate": "2027-03-10", "portionPercent": "33.3334", "description": "Pelunasan"},
			},
			"lines": []map[string]any{
				{"itemId": item, "uomId": "uom-pcs", "qty": "1", "unitPrice": "100"},
			},
		}, buyer)
		sched := testList(t, po, "paymentSchedule")
		if len(sched) != 3 {
			t.Fatalf("expected 3 schedule lines, got %d", len(sched))
		}
		a0, _ := decimal.NewFromString(sched[0].(map[string]any)["amount"].(string))
		a1, _ := decimal.NewFromString(sched[1].(map[string]any)["amount"].(string))
		a2, _ := decimal.NewFromString(sched[2].(map[string]any)["amount"].(string))
		if !a0.Add(a1).Add(a2).Equal(decimal.NewFromInt(100)) {
			t.Fatalf("schedule amounts do not sum to 100: %s + %s + %s", a0, a1, a2)
		}
		if !a2.Equal(decimal.RequireFromString("33.34")) {
			t.Fatalf("expected rounding on last line 33.34, got %s", a2)
		}
	})

	t.Run("PO36_HoldAndReleaseBlocksGRAndBill", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId":    br,
			"vendorId":    vendor,
			"warehouseId": wh,
			"docDate":     today,
			"lines": []map[string]any{
				{"itemId": item, "uomId": "uom-pcs", "qty": "5", "unitPrice": "10000"},
			},
		}, buyer)
		poID := po["id"].(string)
		poLineID := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
		po = testPost(t, env, "/api/purchase-orders/"+poID+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)

		testExpect(t, env, http.MethodPost, "/api/purchase-orders/"+poID+"/hold", map[string]any{"version": testInt(t, po, "version"), "reason": ""}, buyer, http.StatusBadRequest)

		po = testPost(t, env, "/api/purchase-orders/"+poID+"/hold", map[string]any{"version": testInt(t, po, "version"), "reason": "Cek mutu dulu"}, buyer)
		if po["onHold"] != true {
			t.Fatalf("expected onHold=true, got %v", po["onHold"])
		}

		testExpect(t, env, http.MethodPost, "/api/goods-receipts", map[string]any{
			"branchId":    br,
			"vendorId":    vendor,
			"poId":        poID,
			"warehouseId": wh,
			"docDate":     today,
			"lines": []map[string]any{
				{"poLineId": poLineID, "itemId": item, "uomId": "uom-pcs", "qtyReceived": "1"},
			},
		}, gudang, http.StatusConflict)

		testExpect(t, env, http.MethodPost, "/api/vendor-bills", map[string]any{
			"branchId":     br,
			"vendorId":     vendor,
			"vendorBillNo": "INV-HOLD-001",
			"poId":         poID,
			"docDate":      today,
			"lines": []map[string]any{
				{"poLineId": poLineID, "itemId": item, "uomId": "uom-pcs", "qty": "1", "unitPrice": "10000"},
			},
		}, fin, http.StatusConflict)

		po = testPost(t, env, "/api/purchase-orders/"+poID+"/release", map[string]any{"version": testInt(t, po, "version"), "reason": "Mutu oke"}, buyer)
		if po["onHold"] != false {
			t.Fatalf("expected onHold=false, got %v", po["onHold"])
		}
		gr := testPostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId":    br,
			"vendorId":    vendor,
			"poId":        poID,
			"warehouseId": wh,
			"docDate":     today,
			"lines": []map[string]any{
				{"poLineId": poLineID, "itemId": item, "uomId": "uom-pcs", "qtyReceived": "2"},
			},
		}, gudang)
		if gr["id"] == "" {
			t.Fatalf("expected GR created after release")
		}
	})

	t.Run("PO37_HeaderDiscountRoundingFlowsToGRBillReturn", func(t *testing.T) {
		po := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId":             br,
			"vendorId":             vendor,
			"warehouseId":          wh,
			"docDate":              today,
			"headerDiscountAmount": "20000",
			"roundingAdjustment":   "-50",
			"lines": []map[string]any{
				{"itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "10000"},
			},
		}, buyer)
		poID := po["id"].(string)
		poLine := testList(t, po, "lines")[0].(map[string]any)
		poLineID := poLine["id"].(string)

		mustDecEq(t, "allocatedHeaderDiscount", poLine["allocatedHeaderDiscount"].(string), "20000")
		mustDecEq(t, "grandTotal", po["grandTotal"].(string), "79950")

		po = testPost(t, env, "/api/purchase-orders/"+poID+"/post", map[string]any{"version": testInt(t, po, "version")}, buyer)

		gr := testPostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId":    br,
			"vendorId":    vendor,
			"poId":        poID,
			"warehouseId": wh,
			"docDate":     today,
			"lines": []map[string]any{
				{"poLineId": poLineID, "itemId": item, "uomId": "uom-pcs", "qtyReceived": "10"},
			},
		}, gudang)
		grID := gr["id"].(string)
		grLine := testList(t, gr, "lines")[0].(map[string]any)
		grLineID := grLine["id"].(string)
		mustDecEq(t, "GR unitCost", grLine["unitCost"].(string), "8000")
		testPost(t, env, "/api/goods-receipts/"+grID+"/post", map[string]any{"version": testInt(t, gr, "version")}, gudang)

		bill := testPostCreated(t, env, "/api/vendor-bills", map[string]any{
			"branchId":     br,
			"vendorId":     vendor,
			"vendorBillNo": "INV-DISC-001",
			"poId":         poID,
			"docDate":      today,
			"lines": []map[string]any{
				{"poLineId": poLineID, "receiptLineId": grLineID, "itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "8000"},
			},
		}, fin)
		if bill["matchStatus"] != "cocok" {
			t.Fatalf("expected matchStatus cocok, got %v (%v)", bill["matchStatus"], bill["matchNotes"])
		}
		billID := bill["id"].(string)
		testPost(t, env, "/api/vendor-bills/"+billID+"/post", map[string]any{"version": testInt(t, bill, "version")}, fin)

		ret := testPostCreated(t, env, "/api/purchase-returns", map[string]any{
			"branchId":    br,
			"vendorId":    vendor,
			"warehouseId": wh,
			"receiptId":   grID,
			"billId":      billID,
			"docDate":     today,
			"reason":      "Uji alokasi diskon header",
			"lines": []map[string]any{
				{"receiptLineId": grLineID, "itemId": item, "uomId": "uom-pcs", "qty": "2"},
			},
		}, fin)
		retID := ret["id"].(string)
		retLine := testList(t, ret, "lines")[0].(map[string]any)
		mustDecEq(t, "return unitCost", retLine["unitCost"].(string), "8000")
		retPosted := testPost(t, env, "/api/purchase-returns/"+retID+"/post", map[string]any{"version": testInt(t, ret, "version")}, fin)
		retPostedLine := testList(t, retPosted, "lines")[0].(map[string]any)
		mustDecEq(t, "return stockValue", retPostedLine["stockValue"].(string), "16000")
	})

	t.Run("PO38_ForeignCurrencyRequiresRateAndShowsV33Warning", func(t *testing.T) {
		_, _ = pool.Exec(ctx, `INSERT INTO currency (code, name, symbol, decimal_places, active) VALUES ('JPY', 'Yen Jepang', '¥', 0, true) ON CONFLICT (code) DO NOTHING`)
		_, _ = pool.Exec(ctx, `DELETE FROM exchange_rate WHERE currency_code = 'JPY'`)

		testExpect(t, env, http.MethodPost, "/api/purchase-orders", map[string]any{
			"branchId":    br,
			"vendorId":    vendor,
			"warehouseId": wh,
			"docDate":     today,
			"currency":    "JPY",
			"lines": []map[string]any{
				{"itemId": item, "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000"},
			},
		}, buyer, http.StatusBadRequest)

		if _, err := pool.Exec(ctx, `
			INSERT INTO exchange_rate (id, currency_code, rate_date, rate, source, created_by)
			VALUES ('fxr-jpy-r5', 'JPY', $1::date, 105.50000000, 'manual', 'system')
		`, today); err != nil {
			t.Fatalf("insert exchange_rate: %v", err)
		}
		po := testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId":    br,
			"vendorId":    vendor,
			"warehouseId": wh,
			"docDate":     today,
			"currency":    "JPY",
			"lines": []map[string]any{
				{"itemId": item, "uomId": "uom-pcs", "qty": "1", "unitPrice": "1000"},
			},
		}, buyer)
		if po["currency"] != "JPY" {
			t.Fatalf("expected JPY, got %v", po["currency"])
		}
		mustDecEq(t, "exchangeRate", po["exchangeRate"].(string), "105.5")
		if po["fxVatWarning"] == nil || !strings.Contains(fmt.Sprint(po["fxVatWarning"]), "V-33") {
			t.Fatalf("expected V-33 warning, got %v", po["fxVatWarning"])
		}
	})
}
