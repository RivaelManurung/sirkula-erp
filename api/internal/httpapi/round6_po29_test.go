package httpapi_test

import (
	"context"
	"net/http"
	"sirkula/api/internal/shared"
	"testing"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/db"
)

func TestRound6PO29ImportPurchaseOrders(t *testing.T) {
	env := setupEnterpriseEnv(t, "r6po29", 54434)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	adminRoleID := testCount(t, pool, `SELECT id FROM role WHERE code = 'admin_sistem'`)
	beliRoleID := testCount(t, pool, `SELECT id FROM role WHERE code = 'pembelian'`)
	beli := testCreateUser(t, env, admin, "Beli PO29", "r6.po29@sirkula.local", "Round6Pass123!", []string{adminRoleID, beliRoleID}, []string{"branch-jkt"})
	today := shared.TodayDate(shared.DefaultTimezone)

	// Seed vendor & 2 items
	testPostCreated(t, env, "/api/parties", map[string]any{
		"code": "VND-PO29", "name": "Pemasok Impor PO29", "isSupplier": true,
	}, admin)
	testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "SKU-PO29-A", "name": "Kertas PO29 A", "itemType": "stock", "baseUomId": "uom-pcs",
	}, admin)
	testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "SKU-PO29-B", "name": "Tinta PO29 B", "itemType": "stock", "baseUomId": "uom-pcs",
	}, admin)

	// 1. Template CSV & XLSX must return 200
	tplCSV := doCoreReq(t, env.router, http.MethodGet, "/api/imports/templates/purchase_orders?format=csv", nil, beli, nil)
	if tplCSV.Code != http.StatusOK {
		t.Fatalf("expected 200 for PO import CSV template, got %d: %s", tplCSV.Code, tplCSV.Body.String())
	}
	tplXLSX := doCoreReq(t, env.router, http.MethodGet, "/api/imports/templates/purchase_orders?format=xlsx", nil, beli, nil)
	if tplXLSX.Code != http.StatusOK {
		t.Fatalf("expected 200 for PO import XLSX template, got %d: %s", tplXLSX.Code, tplXLSX.Body.String())
	}

	// 2. Preview with invalid row reports per-row errors
	badCSV := "po_group,vendor_code,branch_code,doc_date,item_sku,uom_code,qty,unit_price\n" +
		"G1,VND-PO29,JKT," + today + ",SKU-PO29-A,PCS,0,10000\n" +
		"G1,VND-PO29,JKT,bukan-tanggal,SKU-PO29-A,PCS,5,10000\n"
	badPrev := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/imports/preview", map[string]any{
		"kind": "purchase_orders", "mode": "create", "fileName": "bad_po.csv", "csv": badCSV,
	}, beli, nil), http.StatusOK)
	if int(badPrev["errorRows"].(float64)) != 2 {
		t.Fatalf("expected 2 error rows in PO import preview, got %v", badPrev["errorRows"])
	}

	// 3. Valid CSV with 2 lines in 1 PO group -> commit creates 1 draft PO with 2 lines
	goodCSV := "po_group,vendor_code,branch_code,doc_date,item_sku,uom_code,qty,unit_price,discount_percent,warehouse_code,notes\n" +
		"PO-IMP-1,VND-PO29,JKT," + today + ",SKU-PO29-A,PCS,10,5000,10,WH-JKT-UTAMA,Impor uji\n" +
		"PO-IMP-1,VND-PO29,JKT," + today + ",SKU-PO29-B,PCS,2,20000,0,WH-JKT-UTAMA,Impor uji\n"
	prev := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/imports/preview", map[string]any{
		"kind": "purchase_orders", "mode": "create", "fileName": "good_po.csv", "csv": goodCSV,
	}, beli, nil), http.StatusOK)
	if int(prev["errorRows"].(float64)) != 0 || int(prev["validRows"].(float64)) != 2 {
		t.Fatalf("expected 0 errors / 2 valid rows, got errors=%v valid=%v data=%v", prev["errorRows"], prev["validRows"], prev["errors"])
	}
	batchID := prev["id"].(string)

	// Commit
	committed := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/imports/"+batchID+"/commit", map[string]any{}, beli, nil), http.StatusOK)
	ids := committed["committedIds"].([]any)
	if len(ids) != 1 {
		t.Fatalf("expected 1 draft PO created from 2 grouped rows, got %d (%v)", len(ids), ids)
	}
	poID := ids[0].(string)

	// Verify PO status is ALWAYS draft, 2 lines, grandTotal = (10*5000 - 10%) + (2*20000) = 45000 + 40000 = 85000
	var status, grandTotal string
	var lineCount int
	if err := pool.QueryRow(ctx, `SELECT status, grand_total::text FROM purchase_order WHERE id = $1`, poID).Scan(&status, &grandTotal); err != nil {
		t.Fatalf("query imported PO: %v", err)
	}
	if status != "draft" {
		t.Fatalf("imported PO MUST be draft, got %s", status)
	}
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM purchase_order_line WHERE po_id = $1`, poID).Scan(&lineCount)
	if lineCount != 2 {
		t.Fatalf("expected 2 PO lines, got %d", lineCount)
	}
	if gt, _ := decimal.NewFromString(grandTotal); !gt.Equal(decimal.NewFromInt(85000)) {
		t.Fatalf("expected grandTotal=85000, got %s", grandTotal)
	}
}
