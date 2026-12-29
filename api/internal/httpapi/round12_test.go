package httpapi_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"sirkula/api/internal/db"
)

func TestRound12Fixes(t *testing.T) {
	env := setupEnterpriseEnv(t, "round12", 54453)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	salesMgr := testCreateUser(t, env, admin, "r12.smgr", "r12.smgr@sirkula.local", "Round12Pass123!", []string{"role-manajer_penjualan"}, []string{"branch-jkt"})
	buyer := testCreateUser(t, env, admin, "r12.buyer", "r12.buyer@sirkula.local", "Round12Pass123!", []string{"role-pembelian"}, []string{"branch-jkt"})
	gudang := testCreateUser(t, env, admin, "r12.gudang", "r12.gudang@sirkula.local", "Round12Pass123!", []string{"role-gudang"}, []string{"branch-jkt"})
	kasir := testCreateUser(t, env, admin, "r12.kasir", "r12.kasir@sirkula.local", "Round12Pass123!", []string{"role-kasir"}, []string{"branch-jkt"})
	const br, whMain = "branch-jkt", "wh-jkt-utama"

	vendorID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "SUP-R12", "name": "Pemasok R12", "isSupplier": true, "branchId": br,
	}, admin)["id"].(string)
	custID := testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "CUS-R12", "name": "Pelanggan R12", "isCustomer": true, "branchId": br, "paymentTermId": "term-net30",
	}, admin)["id"].(string)
	itemID := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "SKU-R12-01", "name": "Barang Uji R12", "itemType": "stock",
		"baseUomId": "uom-pcs", "defaultSalesPrice": "10000.00", "active": true,
	}, admin)["id"].(string)
	serviceItemID := testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "SVC-R12-01", "name": "Jasa Uji R12", "itemType": "service",
		"baseUomId": "uom-pcs", "defaultSalesPrice": "10000.00", "active": true,
	}, admin)["id"].(string)

	var revAccID, expAccID, cashAccID, taxCodeID string
	if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type = 'revenue' AND is_group = false LIMIT 1`).Scan(&revAccID); err != nil {
		t.Fatalf("find revenue account: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type = 'expense' AND is_group = false LIMIT 1`).Scan(&expAccID); err != nil {
		t.Fatalf("find expense account: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type IN ('cash','bank') AND is_group = false LIMIT 1`).Scan(&cashAccID); err != nil {
		t.Fatalf("find cash account: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM tax_code WHERE active = true ORDER BY code LIMIT 1`).Scan(&taxCodeID); err != nil {
		t.Fatalf("find tax code: %v", err)
	}

	assertBadRequestAs := func(t *testing.T, label, method, path string, body map[string]any, cookie *http.Cookie) {
		t.Helper()
		rec := doJSON(t, env.router, method, path, body, cookie, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400 Bad Request, got %d: %s", label, rec.Code, rec.Body.String())
		}
	}
	assertBadRequest := func(t *testing.T, label, method, path string, body map[string]any) {
		t.Helper()
		assertBadRequestAs(t, label, method, path, body, admin)
	}

	t.Run("Item1_SalesQuotation_CreateUpdatePost", func(t *testing.T) {
		validLine := map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "taxCodeId": taxCodeID}
		basePayload := func(line map[string]any, docDiscPct, docDiscAmt string) map[string]any {
			return map[string]any{
				"branchId": br, "customerId": custID, "docDate": "2026-12-15",
				"docDiscountPercent": docDiscPct, "docDiscountAmount": docDiscAmt,
				"lines": []map[string]any{line},
			}
		}

		// Create rejections
		assertBadRequestAs(t, "create discPct > 100", "POST", "/api/quotations", basePayload(
			map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountPercent": "105", "taxCodeId": taxCodeID}, "", ""), salesMgr)
		assertBadRequestAs(t, "create discPct < 0", "POST", "/api/quotations", basePayload(
			map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountPercent": "-1", "taxCodeId": taxCodeID}, "", ""), salesMgr)
		assertBadRequestAs(t, "create discAmt > gross", "POST", "/api/quotations", basePayload(
			map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountAmount": "25000.00", "taxCodeId": taxCodeID}, "", ""), salesMgr)
		assertBadRequestAs(t, "create qty <= 0", "POST", "/api/quotations", basePayload(
			map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "-2", "unitPrice": "10000.00", "taxCodeId": taxCodeID}, "", ""), salesMgr)
		assertBadRequestAs(t, "create unitPrice < 0", "POST", "/api/quotations", basePayload(
			map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "-100.00", "taxCodeId": taxCodeID}, "", ""), salesMgr)
		assertBadRequestAs(t, "create docDiscAmt > net", "POST", "/api/quotations", basePayload(validLine, "", "50000.00"), salesMgr)

		// Valid create
		q := testPostCreated(t, env, "/api/quotations", basePayload(validLine, "", ""), salesMgr)
		qid := q["id"].(string)

		// Update rejections
		upd := basePayload(map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountPercent": "150", "taxCodeId": taxCodeID}, "", "")
		upd["version"] = 1
		assertBadRequestAs(t, "update discPct > 100", "PUT", "/api/quotations/"+qid, upd, salesMgr)

		upd2 := basePayload(map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountAmount": "99999.00", "taxCodeId": taxCodeID}, "", "")
		upd2["version"] = 1
		assertBadRequestAs(t, "update discAmt > gross", "PUT", "/api/quotations/"+qid, upd2, salesMgr)

		// Post rejection when DB draft row is corrupted
		if _, err := pool.Exec(ctx, `UPDATE quotation_line SET discount_percent = 120 WHERE quotation_id = $1`, qid); err != nil {
			t.Fatalf("corrupt quotation line: %v", err)
		}
		assertBadRequestAs(t, "post corrupted discPct > 100", "POST", "/api/quotations/"+qid+"/post", map[string]any{"version": 1}, salesMgr)
	})

	t.Run("Item1_SalesOrder_CreateUpdatePost", func(t *testing.T) {
		validLine := map[string]any{"itemId": itemID, "warehouseId": whMain, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "taxCodeId": taxCodeID}
		basePayload := func(line map[string]any, docDiscPct, docDiscAmt string) map[string]any {
			return map[string]any{
				"branchId": br, "customerId": custID, "docDate": "2026-12-15",
				"docDiscountPercent": docDiscPct, "docDiscountAmount": docDiscAmt,
				"lines": []map[string]any{line},
			}
		}

		assertBadRequestAs(t, "create discPct > 100", "POST", "/api/sales-orders", basePayload(
			map[string]any{"itemId": itemID, "warehouseId": whMain, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountPercent": "101", "taxCodeId": taxCodeID}, "", ""), salesMgr)
		assertBadRequestAs(t, "create discAmt > gross", "POST", "/api/sales-orders", basePayload(
			map[string]any{"itemId": itemID, "warehouseId": whMain, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountAmount": "20000.01", "taxCodeId": taxCodeID}, "", ""), salesMgr)
		assertBadRequestAs(t, "create qty 0", "POST", "/api/sales-orders", basePayload(
			map[string]any{"itemId": itemID, "warehouseId": whMain, "uomId": "uom-pcs", "qty": "0", "unitPrice": "10000.00", "taxCodeId": taxCodeID}, "", ""), salesMgr)
		assertBadRequestAs(t, "create price < 0", "POST", "/api/sales-orders", basePayload(
			map[string]any{"itemId": itemID, "warehouseId": whMain, "uomId": "uom-pcs", "qty": "2", "unitPrice": "-1.00", "taxCodeId": taxCodeID}, "", ""), salesMgr)

		so := testPostCreated(t, env, "/api/sales-orders", basePayload(validLine, "", ""), salesMgr)
		soID := so["id"].(string)

		upd := basePayload(map[string]any{"itemId": itemID, "warehouseId": whMain, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountPercent": "-5", "taxCodeId": taxCodeID}, "", "")
		upd["version"] = 1
		assertBadRequestAs(t, "update discPct < 0", "PUT", "/api/sales-orders/"+soID, upd, salesMgr)

		if _, err := pool.Exec(ctx, `UPDATE sales_order_line SET discount_amount = 50000.00 WHERE sales_order_id = $1`, soID); err != nil {
			t.Fatalf("corrupt so line: %v", err)
		}
		assertBadRequestAs(t, "post corrupted discAmt > gross", "POST", "/api/sales-orders/"+soID+"/post", map[string]any{"version": 1}, salesMgr)
	})

	t.Run("Item1_SalesInvoice_CreateUpdatePost", func(t *testing.T) {
		validLine := map[string]any{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "revenueAccountId": revAccID, "taxCodeId": taxCodeID}
		basePayload := func(line map[string]any, docDiscPct, docDiscAmt string) map[string]any {
			return map[string]any{
				"branchId": br, "customerId": custID, "docDate": "2026-12-15", "postingDate": "2026-12-15",
				"docDiscountPercent": docDiscPct, "docDiscountAmount": docDiscAmt,
				"lines": []map[string]any{line},
			}
		}

		assertBadRequest(t, "create discPct > 100", "POST", "/api/sales-invoices", basePayload(
			map[string]any{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountPercent": "120", "revenueAccountId": revAccID, "taxCodeId": taxCodeID}, "", ""))
		assertBadRequest(t, "create discAmt > gross", "POST", "/api/sales-invoices", basePayload(
			map[string]any{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountAmount": "30000.00", "revenueAccountId": revAccID, "taxCodeId": taxCodeID}, "", ""))
		assertBadRequest(t, "create qty < 0", "POST", "/api/sales-invoices", basePayload(
			map[string]any{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "-1", "unitPrice": "10000.00", "revenueAccountId": revAccID, "taxCodeId": taxCodeID}, "", ""))
		assertBadRequest(t, "create price < 0", "POST", "/api/sales-invoices", basePayload(
			map[string]any{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "1", "unitPrice": "-10.00", "revenueAccountId": revAccID, "taxCodeId": taxCodeID}, "", ""))

		inv := testPostCreated(t, env, "/api/sales-invoices", basePayload(validLine, "", ""), admin)
		invID := inv["id"].(string)

		upd := basePayload(map[string]any{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountAmount": "99999.00", "revenueAccountId": revAccID, "taxCodeId": taxCodeID}, "", "")
		upd["version"] = 1
		assertBadRequest(t, "update discAmt > gross", "PUT", "/api/sales-invoices/"+invID, upd)

		if _, err := pool.Exec(ctx, `UPDATE sales_invoice_line SET discount_percent = 150 WHERE sales_invoice_id = $1`, invID); err != nil {
			t.Fatalf("corrupt invoice line: %v", err)
		}
		assertBadRequest(t, "post corrupted discPct > 100", "POST", "/api/sales-invoices/"+invID+"/post", map[string]any{"version": 1})
	})

	t.Run("Item1_DeliveryNote_And_CreditNote", func(t *testing.T) {
		assertBadRequestAs(t, "delivery create qty <= 0", "POST", "/api/delivery-notes", map[string]any{
			"branchId": br, "customerId": custID, "docDate": "2026-12-15", "postingDate": "2026-12-15",
			"lines": []map[string]any{{"itemId": itemID, "warehouseId": whMain, "uomId": "uom-pcs", "qty": "0"}},
		}, gudang)
		assertBadRequest(t, "credit note create qty <= 0", "POST", "/api/credit-notes", map[string]any{
			"branchId": br, "customerId": custID, "direction": "credit", "kind": "price_adjustment",
			"docDate": "2026-12-15", "postingDate": "2026-12-15", "reason": "Uji R12",
			"lines": []map[string]any{{"description": "Koreksi", "qty": "-1", "unitPrice": "1000.00", "taxCodeId": taxCodeID}},
		})
		assertBadRequest(t, "credit note create price < 0", "POST", "/api/credit-notes", map[string]any{
			"branchId": br, "customerId": custID, "direction": "credit", "kind": "price_adjustment",
			"docDate": "2026-12-15", "postingDate": "2026-12-15", "reason": "Uji R12",
			"lines": []map[string]any{{"description": "Koreksi", "qty": "1", "unitPrice": "-1000.00", "taxCodeId": taxCodeID}},
		})
		cn := testPostCreated(t, env, "/api/credit-notes", map[string]any{
			"branchId": br, "customerId": custID, "direction": "credit", "kind": "price_adjustment",
			"docDate": "2026-12-15", "postingDate": "2026-12-15", "reason": "Uji R12",
			"lines": []map[string]any{{"description": "Koreksi", "qty": "1", "unitPrice": "1000.00", "taxCodeId": taxCodeID}},
		}, admin)
		cnID := cn["id"].(string)
		// Verify DB check constraint also guards credit_note_line against negative unit_price.
		if _, err := pool.Exec(ctx, `UPDATE credit_note_line SET unit_price = -500 WHERE credit_note_id = $1`, cnID); err == nil {
			// If DB allowed negative price, post must reject it with 400.
			assertBadRequest(t, "credit note post corrupted price < 0", "POST", "/api/credit-notes/"+cnID+"/post", map[string]any{"version": 1})
		}
	})

	t.Run("Item1_PurchaseOrder_CreateUpdatePost", func(t *testing.T) {
		validLine := map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "taxCodeId": taxCodeID}
		basePayload := func(line map[string]any, hdrPct, hdrAmt string) map[string]any {
			return map[string]any{
				"branchId": br, "warehouseId": whMain, "vendorId": vendorID,
				"docDate": "2026-12-15", "postingDate": "2026-12-15",
				"headerDiscountPercent": hdrPct, "headerDiscountAmount": hdrAmt,
				"lines": []map[string]any{line},
			}
		}

		assertBadRequestAs(t, "po create discPct > 100", "POST", "/api/purchase-orders", basePayload(
			map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountPercent": "105", "taxCodeId": taxCodeID}, "", ""), buyer)
		assertBadRequestAs(t, "po create discPct < 0", "POST", "/api/purchase-orders", basePayload(
			map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountPercent": "-2", "taxCodeId": taxCodeID}, "", ""), buyer)
		assertBadRequestAs(t, "po create qty <= 0", "POST", "/api/purchase-orders", basePayload(
			map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "0", "unitPrice": "10000.00", "taxCodeId": taxCodeID}, "", ""), buyer)
		assertBadRequestAs(t, "po create price < 0", "POST", "/api/purchase-orders", basePayload(
			map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "-100.00", "taxCodeId": taxCodeID}, "", ""), buyer)
		assertBadRequestAs(t, "po create hdrDiscAmt > net", "POST", "/api/purchase-orders", basePayload(validLine, "", "99999.00"), buyer)

		po := testPostCreated(t, env, "/api/purchase-orders", basePayload(validLine, "", ""), buyer)
		poID := po["id"].(string)

		upd := basePayload(map[string]any{"itemId": itemID, "uomId": "uom-pcs", "qty": "2", "unitPrice": "10000.00", "discountPercent": "130", "taxCodeId": taxCodeID}, "", "")
		upd["version"] = 1
		assertBadRequestAs(t, "po update discPct > 100", "PUT", "/api/purchase-orders/"+poID, upd, buyer)

		if _, err := pool.Exec(ctx, `UPDATE purchase_order_line SET discount_percent = 125 WHERE po_id = $1`, poID); err != nil {
			t.Fatalf("corrupt po line: %v", err)
		}
		assertBadRequestAs(t, "po post corrupted discPct > 100", "POST", "/api/purchase-orders/"+poID+"/post", map[string]any{"version": 1}, buyer)
	})

	t.Run("Item1_VendorBill_CreateUpdatePost", func(t *testing.T) {
		validLine := map[string]any{"description": "Jasa R12", "accountId": expAccID, "qty": "2", "unitPrice": "10000.00", "taxCodeId": taxCodeID}
		basePayload := func(billNo string, line map[string]any) map[string]any {
			return map[string]any{
				"branchId": br, "vendorId": vendorID, "vendorBillNo": billNo,
				"docDate": "2026-12-15", "postingDate": "2026-12-15",
				"lines": []map[string]any{line},
			}
		}

		assertBadRequest(t, "bill create discPct > 100", "POST", "/api/vendor-bills", basePayload("VB-R12-1",
			map[string]any{"description": "Jasa R12", "accountId": expAccID, "qty": "2", "unitPrice": "10000.00", "discountPercent": "110", "taxCodeId": taxCodeID}))
		assertBadRequest(t, "bill create qty <= 0", "POST", "/api/vendor-bills", basePayload("VB-R12-2",
			map[string]any{"description": "Jasa R12", "accountId": expAccID, "qty": "-1", "unitPrice": "10000.00", "taxCodeId": taxCodeID}))
		assertBadRequest(t, "bill create price < 0", "POST", "/api/vendor-bills", basePayload("VB-R12-3",
			map[string]any{"description": "Jasa R12", "accountId": expAccID, "qty": "1", "unitPrice": "-50.00", "taxCodeId": taxCodeID}))

		vb := testPostCreated(t, env, "/api/vendor-bills", basePayload("VB-R12-OK", validLine), admin)
		vbID := vb["id"].(string)

		upd := basePayload("VB-R12-OK", map[string]any{"description": "Jasa R12", "accountId": expAccID, "qty": "2", "unitPrice": "10000.00", "discountPercent": "150", "taxCodeId": taxCodeID})
		upd["version"] = 1
		assertBadRequest(t, "bill update discPct > 100", "PUT", "/api/vendor-bills/"+vbID, upd)

		if _, err := pool.Exec(ctx, `UPDATE vendor_bill_line SET line_discount = 99999.00 WHERE bill_id = $1`, vbID); err != nil {
			t.Fatalf("corrupt bill line: %v", err)
		}
		assertBadRequest(t, "bill post corrupted discAmt > gross", "POST", "/api/vendor-bills/"+vbID+"/post", map[string]any{"version": 1})
	})

	t.Run("Item1_GoodsReceipt_And_DebitNote", func(t *testing.T) {
		assertBadRequestAs(t, "gr create qty <= 0", "POST", "/api/goods-receipts", map[string]any{
			"branchId": br, "warehouseId": whMain, "vendorId": vendorID,
			"docDate": "2026-12-15", "postingDate": "2026-12-15",
			"lines": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "0", "unitCost": "10000.00"}},
		}, gudang)
		assertBadRequestAs(t, "gr create cost < 0", "POST", "/api/goods-receipts", map[string]any{
			"branchId": br, "warehouseId": whMain, "vendorId": vendorID,
			"docDate": "2026-12-15", "postingDate": "2026-12-15",
			"lines": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "1", "unitCost": "-100.00"}},
		}, gudang)
		gr := testPostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId": br, "warehouseId": whMain, "vendorId": vendorID,
			"docDate": "2026-12-15", "postingDate": "2026-12-15",
			"lines": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qtyReceived": "2", "unitCost": "10000.00"}},
		}, gudang)
		grID := gr["id"].(string)
		if _, err := pool.Exec(ctx, `UPDATE goods_receipt_line SET unit_cost = -10 WHERE receipt_id = $1`, grID); err != nil {
			t.Fatalf("corrupt gr line: %v", err)
		}
		assertBadRequestAs(t, "gr post corrupted unit_cost < 0", "POST", "/api/goods-receipts/"+grID+"/post", map[string]any{"version": 1}, gudang)

		// Debit note requires a posted vendor bill.
		vb := testPostCreated(t, env, "/api/vendor-bills", map[string]any{
			"branchId": br, "vendorId": vendorID, "vendorBillNo": "VB-R12-DN",
			"docDate": "2026-12-15", "postingDate": "2026-12-15",
			"lines": []map[string]any{{"description": "Jasa DN", "accountId": expAccID, "qty": "1", "unitPrice": "10000.00", "taxCodeId": taxCodeID}},
		}, admin)
		vbID := vb["id"].(string)
		postVB := doJSON(t, env.router, "POST", "/api/vendor-bills/"+vbID+"/post", map[string]any{"version": 1}, admin, nil)
		if postVB.Code != http.StatusOK {
			t.Fatalf("post vb for dn: %d %s", postVB.Code, postVB.Body.String())
		}

		assertBadRequest(t, "dn create qty <= 0", "POST", "/api/debit-notes", map[string]any{
			"branchId": br, "vendorId": vendorID, "billId": vbID, "direction": "debit",
			"docDate": "2026-12-15", "postingDate": "2026-12-15", "reason": "Uji R12",
			"lines": []map[string]any{{"description": "Koreksi", "qty": "0", "unitPrice": "1000.00", "taxCodeId": taxCodeID}},
		})
		assertBadRequest(t, "dn create price < 0", "POST", "/api/debit-notes", map[string]any{
			"branchId": br, "vendorId": vendorID, "billId": vbID, "direction": "debit",
			"docDate": "2026-12-15", "postingDate": "2026-12-15", "reason": "Uji R12",
			"lines": []map[string]any{{"description": "Koreksi", "qty": "1", "unitPrice": "-1000.00", "taxCodeId": taxCodeID}},
		})
		dn := testPostCreated(t, env, "/api/debit-notes", map[string]any{
			"branchId": br, "vendorId": vendorID, "billId": vbID, "direction": "debit",
			"docDate": "2026-12-15", "postingDate": "2026-12-15", "reason": "Uji R12",
			"lines": []map[string]any{{"description": "Koreksi", "qty": "1", "unitPrice": "1000.00", "taxCodeId": taxCodeID}},
		}, admin)
		dnID := dn["id"].(string)
		if _, err := pool.Exec(ctx, `UPDATE debit_note_line SET unit_price = -500 WHERE debit_note_id = $1`, dnID); err != nil {
			t.Fatalf("corrupt dn line: %v", err)
		}
		assertBadRequest(t, "dn post corrupted price < 0", "POST", "/api/debit-notes/"+dnID+"/post", map[string]any{"version": 1})
	})

	t.Run("Item1_POS_CreateAndPost", func(t *testing.T) {
		sess := testPostCreated(t, env, "/api/pos/sessions", map[string]any{
			"branchId": br, "warehouseId": whMain, "cashAccountId": cashAccID, "openingCash": "100000.00",
		}, kasir)
		sessID := sess["id"].(string)

		assertBadRequestAs(t, "pos create discPct > 100", "POST", "/api/pos/sales", map[string]any{
			"sessionId": sessID, "branchId": br, "warehouseId": whMain,
			"lines": []map[string]any{{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "1", "unitPrice": "10000.00", "discountPercent": "101"}},
		}, kasir)
		assertBadRequestAs(t, "pos create discAmt > gross", "POST", "/api/pos/sales", map[string]any{
			"sessionId": sessID, "branchId": br, "warehouseId": whMain,
			"lines": []map[string]any{{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "1", "unitPrice": "10000.00", "discountAmount": "15000.00"}},
		}, kasir)
		assertBadRequestAs(t, "pos create qty <= 0", "POST", "/api/pos/sales", map[string]any{
			"sessionId": sessID, "branchId": br, "warehouseId": whMain,
			"lines": []map[string]any{{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "-1", "unitPrice": "10000.00"}},
		}, kasir)
		assertBadRequestAs(t, "pos create price < 0", "POST", "/api/pos/sales", map[string]any{
			"sessionId": sessID, "branchId": br, "warehouseId": whMain,
			"lines": []map[string]any{{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "1", "unitPrice": "-100.00"}},
		}, kasir)

		sale := testPostCreated(t, env, "/api/pos/sales", map[string]any{
			"sessionId": sessID, "branchId": br, "warehouseId": whMain,
			"lines": []map[string]any{{"itemId": serviceItemID, "uomId": "uom-pcs", "qty": "1", "unitPrice": "10000.00"}},
			"payments": []map[string]any{
				{"method": "cash", "amount": "10000.00"},
			},
		}, kasir)
		saleID := sale["id"].(string)
		if _, err := pool.Exec(ctx, `UPDATE pos_sale_line SET discount_amount = 99999.00 WHERE sale_id = $1`, saleID); err != nil {
			t.Fatalf("corrupt pos line: %v", err)
		}
		assertBadRequestAs(t, "pos post corrupted discAmt > gross", "POST", "/api/pos/sales/"+saleID+"/post", map[string]any{"version": 1}, kasir)
	})

	t.Run("Item2_NoSpecCodesInErrorResponses", func(t *testing.T) {
		specRe := regexp.MustCompile(`\b(BR|INV|PUR|SAL|AC|FIN|TAX|MD|APR)-[A-Z0-9]+`)
		checkNoSpec := func(label string, body string) {
			t.Helper()
			if m := specRe.FindString(body); m != "" {
				t.Fatalf("%s: response leaked spec code %q in %s", label, m, body)
			}
		}

		// Control account manual journal error (previously contained AC-38)
		var arAccID string
		if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type = 'receivable' AND is_group = false LIMIT 1`).Scan(&arAccID); err != nil {
			t.Fatalf("find AR account: %v", err)
		}
		je := doJSON(t, env.router, "POST", "/api/journals", map[string]any{
			"branchId": br, "postingDate": "2026-12-15", "memo": "uji R12 kontrol",
			"lines": []map[string]any{
				{"accountId": arAccID, "branchId": br, "debit": "1000.00", "credit": "0.00"},
				{"accountId": expAccID, "branchId": br, "debit": "0.00", "credit": "1000.00"},
			},
		}, admin, nil)
		checkNoSpec("control account journal", je.Body.String())

		// Unbalanced journal error (previously contained INV-T01)
		je2 := doJSON(t, env.router, "POST", "/api/journals", map[string]any{
			"branchId": br, "postingDate": "2026-12-15", "memo": "uji R12 tidak seimbang",
			"lines": []map[string]any{
				{"accountId": revAccID, "branchId": br, "debit": "1000.00", "credit": "0.00"},
				{"accountId": expAccID, "branchId": br, "debit": "0.00", "credit": "900.00"},
			},
		}, admin, nil)
		checkNoSpec("unbalanced journal", je2.Body.String())
	})

	t.Run("Item3_ReportsAndPrintEndpointsReturnOK", func(t *testing.T) {
		for _, path := range []string{
			"/api/dashboard/queues?branchId=" + br,
			"/api/reports/customer-statement?customerId=" + custID + "&from=2026-12-01&to=2026-12-31&branchId=" + br,
			"/api/reports/general-ledger?from=2026-12-01&to=2026-12-31&branchId=" + br,
		} {
			rec := doJSON(t, env.router, "GET", path, nil, admin, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s expected 200, got %d: %s", path, rec.Code, strings.TrimSpace(rec.Body.String()))
			}
		}
	})
}
