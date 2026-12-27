package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sirkula/api/internal/shared"
	"testing"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/db"
	"sirkula/api/internal/inventory"
)

func TestFixManufacturing(t *testing.T) {
	env := setupEnterpriseEnv(t, "fixf8", 54395)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ('period-now', to_char(now(),'YYYY-MM'), 'Kini', date_trunc('month', now())::date,
		        (date_trunc('month', now()) + interval '1 month - 1 day')::date, 'open')
		ON CONFLICT (code) DO UPDATE SET status = 'open'`); err != nil {
		t.Fatalf("period: %v", err)
	}
	today := shared.TodayDate(shared.DefaultTimezone)

	one := func(q string, args ...any) string { t.Helper(); return testCount(t, pool, q, args...) }
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	branchA := one(`SELECT id FROM branch WHERE code = 'JKT'`)
	branchB := one(`SELECT id FROM branch WHERE code <> 'JKT' ORDER BY code LIMIT 1`)
	stockAcc := one(`SELECT account_id FROM account_mapping WHERE scope_type='transaction' AND scope_key='inventory' AND mapping_key='stock_account'`)
	prodRole := one(`SELECT id FROM role WHERE code='produksi'`)
	gudangRole := one(`SELECT id FROM role WHERE code='gudang'`)
	prod := testCreateUser(t, env, admin, "Fix Prod A", "fix.prod.a@sirkula.local", "MfgTestPass123!", []string{prodRole, gudangRole}, []string{branchA})
	prodB := testCreateUser(t, env, admin, "Fix Prod B", "fix.prod.b@sirkula.local", "MfgTestPass123!", []string{prodRole}, []string{branchB})
	prodOnly := testCreateUser(t, env, admin, "Fix Prod C", "fix.prod.c@sirkula.local", "MfgTestPass123!", []string{prodRole}, []string{branchA})

	master := func(path string, body map[string]any) string {
		t.Helper()
		return testField(t, testPostCreated(t, env, path, body, admin), "id")
	}
	wh := func(branch, code, typ, acc string) string {
		return master("/api/warehouses", map[string]any{"branchId": branch, "code": code, "name": code, "type": typ, "stockAccountId": acc, "active": true})
	}
	whRM := wh(branchA, "FX-RM", "regular", stockAcc)
	whFG := wh(branchA, "FX-FG", "regular", stockAcc)
	whQ := wh(branchA, "FX-Q", "quarantine", stockAcc)
	whSub := wh(branchA, "FX-SUB", "regular", stockAcc)
	whOther := wh(branchB, "FX-B", "regular", stockAcc)
	uom := master("/api/uoms", map[string]any{"code": "FXP", "name": "Pcs FX", "isIntegerOnly": false, "active": true})
	item := func(sku string, batch bool) string {
		return master("/api/items", map[string]any{"sku": sku, "name": sku, "itemType": "stock", "baseUomId": uom, "hasBatch": batch, "active": true})
	}
	a := item("FX-A", true)
	b := item("FX-B", false)
	fg := item("FX-FG", true)
	plain := item("FX-PLAIN", false)
	vendor := master("/api/parties", map[string]any{"code": "FX-V", "name": "PT Uji Subkon", "isSupplier": true, "active": true})

	so := testPostCreated(t, env, "/api/stock-openings", map[string]any{
		"branchId": branchA, "postingDate": today,
		"lines": []map[string]any{
			{"itemId": a, "warehouseId": whRM, "uomId": uom, "qty": "100", "unitCost": "10000", "allocations": []map[string]any{{"batchNo": "XA1", "baseQty": "100"}}},
			{"itemId": a, "warehouseId": whRM, "uomId": uom, "qty": "100", "unitCost": "10000", "allocations": []map[string]any{{"batchNo": "XA2", "baseQty": "100"}}},
			{"itemId": b, "warehouseId": whRM, "uomId": uom, "qty": "100", "unitCost": "4000"},
			{"itemId": b, "warehouseId": whQ, "uomId": uom, "qty": "10", "unitCost": "4000"},
		},
	}, prod)
	if rec := doJSON(t, env.router, "POST", "/api/stock-openings/"+testField(t, so, "id")+"/post", map[string]any{"version": 1}, prod, nil); rec.Code != 200 {
		t.Fatalf("opening: %s", rec.Body.String())
	}

	type obj = map[string]any
	req := func(method, path string, body any, c *http.Cookie) (int, obj) {
		t.Helper()
		rec := doJSON(t, env.router, method, path, body, c, nil)
		var out obj
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	ok := func(method, path string, body any, c *http.Cookie) obj {
		t.Helper()
		code, out := req(method, path, body, c)
		if code >= 300 {
			t.Fatalf("%s %s: %d %v", method, path, code, out)
		}
		if d, is := out["data"].(obj); is {
			if i, has := out["inspection"].(obj); has {
				d["inspection"] = i
			}
			return d
		}
		return out
	}
	deny := func(label, method, path string, body any, c *http.Cookie) {
		t.Helper()
		code, out := req(method, path, body, c)
		if code < 400 || code >= 500 {
			t.Errorf("%s: expected 4xx, got %d %v", label, code, out)
		}
	}
	eq := func(label, got, want string) {
		t.Helper()
		g, e1 := decimal.NewFromString(got)
		w, e2 := decimal.NewFromString(want)
		if e1 != nil || e2 != nil || !g.Equal(w) {
			t.Errorf("%s: got %q want %s", label, got, want)
		}
	}
	str := func(o obj, k string) string { s, _ := o[k].(string); return s }
	first := func(o obj, k string) obj { return o[k].([]any)[0].(obj) }
	batchQty := func(no, whID string) string {
		return one(`SELECT COALESCE((SELECT s.qty FROM stock_batch_balance s JOIN batch t ON t.id=s.batch_id WHERE t.batch_no=$1 AND s.warehouse_id=$2),0)::text`, no, whID)
	}
	stockGL := func() string {
		return one(`SELECT ((SELECT COALESCE(SUM(value),0) FROM stock_balance) - (SELECT COALESCE(SUM(debit-credit),0) FROM journal_line WHERE account_id=$1))::text`, stockAcc)
	}
	wipBalanced := func(label string) {
		t.Helper()
		s := ok("GET", "/api/mfg/wip-summary?branchId="+branchA, nil, prod)
		if s["balanced"] != true {
			t.Errorf("%s: WIP unbalanced wo=%v acc=%v", label, s["totalWipWorkOrders"], s["wipAccountBalance"])
		}
	}

	// Default chart: WIP and variance must be their own accounts without any manual mapping.
	if n := one(`SELECT count(*)::text FROM account_mapping WHERE scope_type='transaction' AND scope_key='production'`); n != "5" {
		t.Errorf("default production mappings: got %s want 5", n)
	}

	wc := str(ok("POST", "/api/mfg/work-centers", obj{"branchId": branchA, "code": "FX-WC", "name": "WC", "laborRatePerHour": "60000", "overheadRatePerHour": "30000"}, prod), "id")
	rt := str(ok("POST", "/api/mfg/routings", obj{"branchId": branchA, "code": "FX-RT", "name": "RT", "operations": []obj{{"sequence": 1, "workCenterId": wc, "operationName": "Rakit", "stdHours": "2"}}}, prod), "id")
	bom := str(ok("POST", "/api/mfg/boms", obj{"branchId": branchA, "code": "FX-BOM", "itemId": fg, "outputQty": "10", "routingId": rt,
		"lines": []obj{{"itemId": a, "qty": "20", "stdUnitCost": "10000"}, {"itemId": b, "qty": "5", "stdUnitCost": "4000"}}}, prod), "id")
	bomPlain := str(ok("POST", "/api/mfg/boms", obj{"branchId": branchA, "code": "FX-BOMP", "itemId": plain, "outputQty": "1",
		"lines": []obj{{"itemId": b, "qty": "1", "stdUnitCost": "4000"}}}, prod), "id")

	newWO := func(bomID, src, mode, qty string) obj {
		t.Helper()
		wo := ok("POST", "/api/mfg/work-orders", obj{"branchId": branchA, "bomId": bomID, "sourceWarehouseId": src, "targetWarehouseId": whFG, "consumptionMode": mode, "plannedQty": qty, "postingDate": today}, prod)
		return ok("POST", "/api/mfg/work-orders/"+str(wo, "id")+"/release", obj{"postingDate": today}, prod)
	}
	woPath := func(wo obj) string { return "/api/mfg/work-orders/" + str(wo, "id") }
	issueA := func(wo obj, batches ...string) obj {
		t.Helper()
		al := []obj{}
		for _, no := range batches {
			al = append(al, obj{"batchNo": no, "baseQty": "10"})
		}
		return ok("POST", woPath(wo)+"/issues", obj{"postingDate": today, "lines": []obj{{"itemId": a, "qty": decimal.NewFromInt(int64(10 * len(batches))).String(), "allocations": al}}}, prod)
	}
	outputBody := func(qty, batch string, qc bool) obj {
		return obj{"postingDate": today, "qty": qty, "requireQc": qc, "allocations": []obj{{"batchNo": batch, "baseQty": qty}}}
	}

	// Branch scope of referenced records.
	deny("WO source warehouse of another branch", "POST", "/api/mfg/work-orders", obj{"branchId": branchA, "bomId": bom, "sourceWarehouseId": whOther, "targetWarehouseId": whFG, "plannedQty": "10", "postingDate": today}, prod)
	deny("WO using another branch BOM", "POST", "/api/mfg/work-orders", obj{"branchId": branchB, "bomId": bom, "sourceWarehouseId": whOther, "targetWarehouseId": whOther, "plannedQty": "10", "postingDate": today}, prodB)
	deny("subcontract warehouse of another branch", "POST", "/api/mfg/subcontract-orders", obj{"branchId": branchA, "vendorId": vendor, "outputItemId": fg, "plannedOutputQty": "1", "sourceWarehouseId": whOther, "vendorWarehouseId": whSub, "targetWarehouseId": whFG, "materials": []obj{{"itemId": a, "plannedQty": "1"}}}, prod)
	deny("forecast import row for another branch", "POST", "/api/mfg/demand-forecasts/import", obj{"branchId": branchA, "rows": []obj{{"branchId": branchB, "itemId": fg, "period": "2027-03", "forecastQty": "1"}}}, prod)

	// Multi-batch issue cancel puts each batch back where it came from.
	wo1 := newWO(bom, whRM, "manual", "10")
	iss := issueA(wo1, "XA1", "XA2")
	deny("issue line for another branch warehouse", "POST", woPath(wo1)+"/issues", obj{"postingDate": today, "warehouseId": whOther, "lines": []obj{{"itemId": b, "qty": "1"}}}, prod)
	wo2 := newWO(bom, whRM, "manual", "10")
	deny("cancel issue through another work order", "POST", woPath(wo2)+"/issues/"+str(iss, "id")+"/cancel", obj{"postingDate": today, "reason": "x"}, prod)
	ok("POST", woPath(wo1)+"/issues/"+str(iss, "id")+"/cancel", obj{"postingDate": today, "reason": "x"}, prod)
	eq("XA1 restored", batchQty("XA1", whRM), "100")
	eq("XA2 restored", batchQty("XA2", whRM), "100")

	// Over-output, then cancel paths on a closed work order.
	issueA(wo1, "XA1")
	deny("output above planned qty", "POST", woPath(wo1)+"/outputs", outputBody("11", "FX-OVER", false), prod)
	op := str(first(wo1, "operations"), "id")
	jc := ok("POST", "/api/mfg/job-cards", obj{"workOrderId": str(wo1, "id"), "operationId": op, "hours": "1", "completedQty": "1", "postingDate": today}, prod)
	deny("cancel work order with live job card (and issue)", "POST", woPath(wo2)+"/cancel", obj{}, prod)
	wo3 := newWO(bom, whRM, "manual", "10")
	ok("POST", "/api/mfg/job-cards", obj{"workOrderId": str(wo3, "id"), "operationId": str(first(wo3, "operations"), "id"), "hours": "1", "postingDate": today}, prod)
	deny("cancel work order with posted job card", "POST", woPath(wo3)+"/cancel", obj{"reason": "x"}, prod)
	o1 := ok("POST", woPath(wo1)+"/outputs", outputBody("2", "FX-O1", false), prod)
	ok("POST", woPath(wo1)+"/close", obj{"postingDate": today}, prod)
	closedIssue := str(one2(t, ok("GET", woPath(wo1), nil, prod), "issues", "posted"), "id")
	deny("cancel issue on closed WO", "POST", woPath(wo1)+"/issues/"+closedIssue+"/cancel", obj{"postingDate": today, "reason": "x"}, prod)
	deny("cancel output on closed WO", "POST", woPath(wo1)+"/outputs/"+str(o1, "id")+"/cancel", obj{"postingDate": today, "reason": "x"}, prod)
	deny("cancel job card on closed WO", "POST", "/api/mfg/job-cards/"+str(jc, "id")+"/cancel", obj{"reason": "x"}, prod)
	deny("cancel closed WO", "POST", woPath(wo1)+"/cancel", obj{"reason": "x"}, prod)
	wipBalanced("after close")

	// Backflush issue can only be cancelled through its output; FEFO cancel restores both batches.
	wob := newWO(bom, whRM, "backflush", "60")
	bfOut := ok("POST", woPath(wob)+"/outputs", outputBody("60", "FX-BF", false), prod)
	bfIssue := str(bfOut, "backflushIssueId")
	deny("cancel backflush issue directly", "POST", woPath(wob)+"/issues/"+bfIssue+"/cancel", obj{"postingDate": today, "reason": "x"}, prod)
	before1, before2 := batchQty("XA1", whRM), batchQty("XA2", whRM)
	ok("POST", woPath(wob)+"/outputs/"+str(bfOut, "id")+"/cancel", obj{"postingDate": today, "reason": "x"}, prod)
	used := decimal.RequireFromString(batchQty("XA1", whRM)).Sub(decimal.RequireFromString(before1)).
		Add(decimal.RequireFromString(batchQty("XA2", whRM)).Sub(decimal.RequireFromString(before2)))
	eq("backflush restored qty", used.String(), "120")
	eq("XA2 never exceeds opening", batchQty("XA2", whRM), "100")

	// QC: needs a batch, rejected batch cannot be re-inspected into availability.
	wop := newWO(bomPlain, whRM, "backflush", "5")
	deny("QC output for item without batch", "POST", woPath(wop)+"/outputs", obj{"postingDate": today, "qty": "1", "requireQc": true}, prod)
	woq := newWO(bom, whRM, "manual", "10")
	q1 := ok("POST", woPath(woq)+"/outputs", outputBody("2", "FX-QC", true), prod)
	ok("POST", "/api/mfg/quality-inspections/"+str(q1["inspection"].(obj), "id")+"/decide", obj{"decision": "failed", "postingDate": today, "reason": "x"}, prod)
	deny("return production output to supplier", "POST", "/api/mfg/quality-inspections/"+str(q1["inspection"].(obj), "id")+"/return", obj{"postingDate": today, "reason": "x"}, prod)
	deny("QC output into rejected batch", "POST", woPath(woq)+"/outputs", outputBody("1", "FX-QC", true), prod)
	fxqc := one(`SELECT id FROM batch WHERE batch_no='FX-QC'`)
	deny("new inspection on rejected batch", "POST", "/api/mfg/quality-inspections", obj{"branchId": branchA, "sourceType": "production_output", "sourceId": str(q1, "id"), "itemId": fg, "batchId": fxqc, "warehouseId": whFG, "qty": "2"}, prod)
	deny("inspection moving stock to another branch", "POST", "/api/mfg/quality-inspections", obj{"branchId": branchA, "sourceType": "goods_receipt", "sourceId": "x", "itemId": b, "warehouseId": whQ, "targetWarehouseId": whOther, "qty": "2"}, prod)

	// Cancelling an output voids its pending inspection.
	q2 := ok("POST", woPath(woq)+"/outputs", outputBody("2", "FX-QC2", true), prod)
	ok("POST", woPath(woq)+"/outputs/"+str(q2, "id")+"/cancel", obj{"postingDate": today, "reason": "x"}, prod)
	eq("pending inspections of cancelled output", one(`SELECT count(*)::text FROM quality_inspection WHERE source_id=$1 AND status='draft'`, str(q2, "id")), "0")
	if s := one(`SELECT quality_status FROM batch WHERE batch_no='FX-QC2'`); s != "tersedia" {
		t.Errorf("batch of cancelled output stays %s", s)
	}

	// Quarantine stock cannot be sold or consumed.
	for _, src := range []string{"delivery_note", "sales_invoice", "pos_sale"} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = inventory.ApplyStockMovementTx(ctx, tx, nil, inventory.StockMovementInput{ItemID: b, WarehouseID: whQ, BranchID: branchA,
			SourceType: src, SourceID: "x", SourceLineID: "x", QtyDelta: decimal.NewFromInt(-1)})
		if err == nil {
			t.Errorf("%s from quarantine warehouse was accepted", src)
		}
		_ = tx.Rollback(ctx)
	}
	woQ := newWO(bom, whQ, "manual", "10")
	deny("issue from quarantine", "POST", woPath(woQ)+"/issues", obj{"postingDate": today, "lines": []obj{{"itemId": b, "qty": "1"}}}, prod)

	// Goods receipt inspection: default quarantine warehouse is found, and only one inspection flow decides it.
	gr := testPostCreated(t, env, "/api/goods-receipts", map[string]any{"branchId": branchA, "vendorId": vendor, "warehouseId": whRM, "postingDate": today, "inspectionRequired": true,
		"lines": []obj{{"itemId": b, "uomId": uom, "qtyReceived": "3", "unitCost": "4000"}}}, prod)
	grID := testField(t, gr, "id")
	code, out := req("POST", "/api/goods-receipts/"+grID+"/post", obj{"version": 1}, prod)
	if code != 200 {
		t.Errorf("post GR with inspection (default quarantine): %d %v", code, out)
	}
	deny("second inspection flow for GR", "POST", "/api/mfg/quality-inspections", obj{"branchId": branchA, "sourceType": "goods_receipt", "sourceId": grID, "itemId": b, "warehouseId": whRM, "qty": "3"}, prod)

	// Subcontract: two partial receipts, caps, ledger = GL.
	sub := ok("POST", "/api/mfg/subcontract-orders", obj{"branchId": branchA, "vendorId": vendor, "outputItemId": fg, "plannedOutputQty": "10",
		"sourceWarehouseId": whRM, "vendorWarehouseId": whSub, "targetWarehouseId": whFG, "serviceFee": "50000", "postingDate": today,
		"materials": []obj{{"itemId": b, "plannedQty": "10"}}}, prod)
	sp := "/api/mfg/subcontract-orders/" + str(sub, "id")
	deny("send above planned", "POST", sp+"/send", obj{"postingDate": today, "materials": []obj{{"itemId": b, "qty": "11"}}}, prod)
	deny("send item not on order", "POST", sp+"/send", obj{"postingDate": today, "materials": []obj{{"itemId": a, "qty": "1", "allocations": []obj{{"batchNo": "XA1", "baseQty": "1"}}}}}, prod)
	ok("POST", sp+"/send", obj{"postingDate": today}, prod)
	recv := func(q, batch string) obj {
		return obj{"postingDate": today, "receivedQty": q, "allocations": []obj{{"batchNo": batch, "baseQty": q}}}
	}
	deny("receive above planned", "POST", sp+"/receive", recv("11", "FX-SC0"), prod)
	ok("POST", sp+"/receive", recv("3", "FX-SC1"), prod)
	code, out = req("POST", sp+"/receive", recv("7", "FX-SC2"), prod)
	if code != 200 {
		t.Errorf("second partial receipt: %d %v", code, out)
	}
	eq("subcontract value", one(`SELECT total_received_cost::text FROM mfg_subcontract_order WHERE id=$1`, str(sub, "id")), "90000")

	// Cancelling an output after the average moved keeps stock ledger = GL.
	woa := newWO(bomPlain, whRM, "backflush", "1")
	first1 := ok("POST", woPath(woa)+"/outputs", obj{"postingDate": today, "qty": "1"}, prod)
	bomDear := str(ok("POST", "/api/mfg/boms", obj{"branchId": branchA, "code": "FX-BOMD", "itemId": plain, "outputQty": "1",
		"lines": []obj{{"itemId": b, "qty": "1", "stdUnitCost": "9000"}}}, prod), "id")
	wod := newWO(bomDear, whRM, "backflush", "1")
	ok("POST", woPath(wod)+"/outputs", obj{"postingDate": today, "qty": "1"}, prod)
	ok("POST", woPath(woa)+"/outputs/"+str(first1, "id")+"/cancel", obj{"postingDate": today, "reason": "x"}, prod)
	eq("stock ledger - GL", stockGL(), "0")
	wipBalanced("end")

	// MRP drops proposals that are no longer needed.
	run := obj{"branchId": branchA, "period": "2027-05", "demands": []obj{{"itemId": fg, "qty": "100000"}}}
	ok("POST", "/api/mfg/mrp/run", run, prod)
	run["demands"] = []obj{{"itemId": fg, "qty": "1"}}
	ok("POST", "/api/mfg/mrp/run", run, prod)
	eq("stale MRP proposals", one(`SELECT count(*)::text FROM mfg_mrp_proposal WHERE period='2027-05' AND status='open'`), "0")

	// Traceability stays inside the caller's branches.
	tr := ok("GET", "/api/mfg/traceability?batchNo=XA1&itemId="+a, nil, prodB)
	if n := len(tr["outputs"].([]any)); n != 0 {
		t.Errorf("trace leaks %d rows to another branch", n)
	}

	// Production role can load the vendor list the subcontract form needs.
	if code, _ := req("GET", "/api/parties", nil, prodOnly); code != 200 {
		t.Errorf("produksi cannot list parties: %d", code)
	}
}

func one2(t *testing.T, wo map[string]any, key, status string) map[string]any {
	t.Helper()
	for _, r := range wo[key].([]any) {
		if m := r.(map[string]any); m["status"] == status {
			return m
		}
	}
	t.Fatalf("no %s row with status %s", key, status)
	return nil
}
