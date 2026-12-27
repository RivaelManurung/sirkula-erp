package httpapi_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sirkula/api/internal/shared"
)

func doMultipartReq(t *testing.T, router http.Handler, path string, fields map[string]string, fileField, fileName string, fileData []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	fw, err := mw.CreateFormFile(fileField, fileName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(fileData); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRound2ImportExportAndAuditFixes(t *testing.T) {
	env := setupEnterpriseEnv(t, "round2", 54391)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	// 1. A: Export columns & XLSX & security
	t.Run("A_ExportColumnsAndXLSX", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/exports/items/columns", nil, admin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("items columns: %d %s", rec.Code, rec.Body.String())
		}
		// Employees export columns must never contain encrypted columns (pemilik has hr_payroll:view)
		empUser := testCreateUser(t, env, admin, "Pemilik R2", "pemilik.r2@sirkula.local", "PassAman123!", []string{"role-pemilik"}, []string{"branch-jkt"})
		empRec := doCoreReq(t, env.router, http.MethodGet, "/api/exports/employees/columns", nil, empUser, nil)
		if empRec.Code != http.StatusOK {
			t.Fatalf("employees columns: %d %s", empRec.Code, empRec.Body.String())
		}
		for _, forbidden := range []string{"nik_enc", "npwp_enc", "bank_account_enc", "bank_holder_enc", "religion_enc", "nik_hash"} {
			if strings.Contains(empRec.Body.String(), forbidden) {
				t.Fatalf("forbidden encrypted field %s exposed in employees export metadata", forbidden)
			}
		}

		// Export items as XLSX template with selected columns
		xlsxRec := doCoreReq(t, env.router, http.MethodGet, "/api/exports/items?format=xlsx&scope=template&columns=sku,name,brand", nil, admin, nil)
		if xlsxRec.Code != http.StatusOK {
			t.Fatalf("items xlsx template: %d %s", xlsxRec.Code, xlsxRec.Body.String())
		}
		if ct := xlsxRec.Header().Get("Content-Type"); !strings.Contains(ct, "spreadsheetml.sheet") {
			t.Fatalf("unexpected content-type: %s", ct)
		}
		rows, err := shared.ParseXLSX(xlsxRec.Body.Bytes())
		if err != nil {
			t.Fatalf("ParseXLSX failed: %v", err)
		}
		if len(rows) != 1 || len(rows[0]) != 3 {
			t.Fatalf("expected 1 header row with 3 cols, got %#v", rows)
		}

		// Fixed assets export returns 200
		faRec := doCoreReq(t, env.router, http.MethodGet, "/api/exports/fixed_assets?format=xlsx", nil, admin, nil)
		if faRec.Code != http.StatusOK {
			t.Fatalf("fixed_assets xlsx: %d %s", faRec.Code, faRec.Body.String())
		}

		// User without costing:view cannot export stock_balances value column
		gudang := testCreateUser(t, env, admin, "Gudang R2", "gudang.r2@sirkula.local", "PassAman123!", []string{"role-gudang"}, []string{"branch-jkt"})
		sbDenied := doCoreReq(t, env.router, http.MethodGet, "/api/exports/stock_balances?columns=sku,value", nil, gudang, nil)
		if sbDenied.Code != http.StatusForbidden {
			t.Fatalf("expected 403 exporting value without costing:view, got %d %s", sbDenied.Code, sbDenied.Body.String())
		}
	})

	// 2. B: Import kinds, XLSX create, CSV partial update (empty cells keep existing value)
	t.Run("B_ImportXLSXCreateAndPartialUpdate", func(t *testing.T) {
		kindsRec := doCoreReq(t, env.router, http.MethodGet, "/api/imports/kinds", nil, admin, nil)
		if kindsRec.Code != http.StatusOK {
			t.Fatalf("imports kinds: %d %s", kindsRec.Code, kindsRec.Body.String())
		}

		xlsxData, err := shared.BuildSafeXLSX("Barang",
			[]string{"sku", "name", "item_type", "base_uom_code", "brand"},
			[][]string{{"R2-IMP-01", "Barang Awal", "stock", "PCS", "MerkAsli"}},
		)
		if err != nil {
			t.Fatal(err)
		}
		prev := doMultipartReq(t, env.router, "/api/imports/preview", map[string]string{
			"kind": "items",
			"mode": "create",
		}, "file", "items.xlsx", xlsxData, admin)
		if prev.Code != http.StatusOK {
			t.Fatalf("preview xlsx create: %d %s", prev.Code, prev.Body.String())
		}
		prevData := mustDataMap(t, prev, http.StatusOK)
		batchID := prevData["id"].(string)
		if prevData["fileFormat"] != "xlsx" || prevData["mode"] != "create" {
			t.Fatalf("unexpected batch metadata: %#v", prevData)
		}
		commitRec := doCoreReq(t, env.router, http.MethodPost, "/api/imports/"+batchID+"/commit", map[string]any{}, admin, nil)
		commitData := mustDataMap(t, commitRec, http.StatusOK)
		if commitData["status"] != "committed" {
			t.Fatalf("expected committed, got %#v", commitData)
		}

		// Now partial update via CSV: update name only, leave brand empty -> brand MUST remain "MerkAsli"
		updateCSV := "sku,name,brand\nR2-IMP-01,Barang Diperbarui,\n"
		prevUpd := doCoreReq(t, env.router, http.MethodPost, "/api/imports/preview", map[string]any{
			"kind":     "items",
			"mode":     "update",
			"fileName": "items_upd.csv",
			"csv":      updateCSV,
		}, admin, nil)
		updData := mustDataMap(t, prevUpd, http.StatusOK)
		if int(updData["errorRows"].(float64)) != 0 {
			t.Fatalf("expected 0 errors in update preview, got %#v", updData)
		}
		updBatchID := updData["id"].(string)
		doCoreReq(t, env.router, http.MethodPost, "/api/imports/"+updBatchID+"/commit", map[string]any{}, admin, nil)

		// Verify via HTTP API: name updated, brand preserved!
		itemRec := doCoreReq(t, env.router, http.MethodGet, "/api/items?q=R2-IMP-01", nil, admin, nil)
		if itemRec.Code != http.StatusOK {
			t.Fatalf("get items: %d %s", itemRec.Code, itemRec.Body.String())
		}
		var itemResp struct {
			Data []struct {
				SKU   string `json:"sku"`
				Name  string `json:"name"`
				Brand string `json:"brand"`
			} `json:"data"`
		}
		if err := json.Unmarshal(itemRec.Body.Bytes(), &itemResp); err != nil {
			t.Fatal(err)
		}
		if len(itemResp.Data) != 1 || itemResp.Data[0].Name != "Barang Diperbarui" || itemResp.Data[0].Brand != "MerkAsli" {
			t.Fatalf("partial update failed: got %#v (want Barang Diperbarui / MerkAsli)", itemResp.Data)
		}
	})

	// 3. C-04: POS sale idempotency key on create
	t.Run("C04_POSSaleCreateIdempotency", func(t *testing.T) {
		kasir := testCreateUser(t, env, admin, "Kasir R2", "kasir.r2@sirkula.local", "PassAman123!", []string{"role-kasir"}, []string{"branch-jkt"})
		itemID := testPostCreated(t, env, "/api/items", map[string]any{
			"sku": "R2-POS-01", "name": "Item POS", "itemType": "service", "baseUomId": "uom-pcs", "defaultSalesPrice": "15000",
		}, admin)["id"].(string)
		accRec := doCoreReq(t, env.router, http.MethodGet, "/api/accounts?accountType=cash", nil, admin, nil)
		var accResp struct {
			Data []struct {
				ID          string `json:"id"`
				AccountType string `json:"accountType"`
				IsGroup     bool   `json:"isGroup"`
			} `json:"data"`
		}
		_ = json.Unmarshal(accRec.Body.Bytes(), &accResp)
		cashAcc := ""
		for _, a := range accResp.Data {
			if a.AccountType == "cash" && !a.IsGroup {
				cashAcc = a.ID
				break
			}
		}
		if cashAcc == "" {
			t.Fatalf("no cash GL account found: %s", accRec.Body.String())
		}
		whRec := doCoreReq(t, env.router, http.MethodGet, "/api/warehouses?branchId=branch-jkt", nil, admin, nil)
		var whResp struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(whRec.Body.Bytes(), &whResp)
		if len(whResp.Data) == 0 {
			t.Fatalf("no warehouse found for branch-jkt: %s", whRec.Body.String())
		}
		whID := whResp.Data[0].ID
		sessRec := doCoreReq(t, env.router, http.MethodPost, "/api/pos/sessions", map[string]any{
			"branchId": "branch-jkt", "warehouseId": whID, "cashAccountId": cashAcc, "openingCash": "100000",
		}, kasir, nil)
		sess := mustDataMap(t, sessRec, http.StatusCreated)
		body := map[string]any{
			"sessionId":   sess["id"],
			"branchId":    "branch-jkt",
			"warehouseId": whID,
			"lines":       []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "1"}},
		}
		headers := map[string]string{"Idempotency-Key": "idem-r2-pos-001"}
		r1 := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/pos/sales", body, kasir, headers), http.StatusCreated)
		r2 := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/pos/sales", body, kasir, headers), http.StatusCreated)
		if r1["id"] != r2["id"] {
			t.Fatalf("idempotency failed: first=%v second=%v", r1["id"], r2["id"])
		}
	})

	// 4. C-10: PPN Summary includes multi-source breakdown
	t.Run("C10_PPNSummarySources", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/tax/ppn-summary?period=2026-12&branchId=branch-jkt", nil, admin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("ppn-summary: %d %s", rec.Code, rec.Body.String())
		}
		data := mustDataMap(t, rec, http.StatusOK)
		sources, ok := data["sources"].(map[string]any)
		if !ok {
			t.Fatalf("expected sources map in ppn-summary, got %#v", data)
		}
		for _, k := range []string{"salesInvoice", "posSale", "posReturn", "creditNote", "vendorBill", "debitNote"} {
			if _, exists := sources[k]; !exists {
				t.Fatalf("missing source key %s in ppn-summary", k)
			}
		}
	})

	// 5. C-16: Delete unmatched bank statement
	t.Run("C16_DeleteBankStatement", func(t *testing.T) {
		accRec := doCoreReq(t, env.router, http.MethodGet, "/api/accounts?accountType=bank", nil, admin, nil)
		var accResp struct {
			Data []struct {
				ID          string `json:"id"`
				AccountType string `json:"accountType"`
				IsGroup     bool   `json:"isGroup"`
			} `json:"data"`
		}
		_ = json.Unmarshal(accRec.Body.Bytes(), &accResp)
		bankGL := ""
		for _, a := range accResp.Data {
			if a.AccountType == "bank" && !a.IsGroup {
				bankGL = a.ID
				break
			}
		}
		if bankGL == "" {
			t.Fatalf("no bank GL account found in seed: %s", accRec.Body.String())
		}
		bankAccID := testPostCreated(t, env, "/api/bank-accounts", map[string]any{
			"branchId": "branch-jkt", "code": "BCA-R2", "name": "BCA Test R2",
			"accountId": bankGL, "bankName": "BCA", "accountNumber": "99887766", "currency": "IDR",
		}, admin)["id"].(string)
		stmt := testPostCreated(t, env, "/api/bank-statements", map[string]any{
			"bankAccountId": bankAccID, "branchId": "branch-jkt",
			"periodStart": "2026-12-01", "periodEnd": "2026-12-31",
			"openingBalance": "1000.00", "closingBalance": "1500.00",
			"lines": []map[string]any{
				{"txDate": "2026-12-05", "description": "Setoran", "debit": "0.00", "credit": "500.00"},
			},
		}, admin)
		stmtID := stmt["id"].(string)
		delRec := doCoreReq(t, env.router, http.MethodDelete, "/api/bank-statements/"+stmtID, nil, admin, nil)
		if delRec.Code != http.StatusOK {
			t.Fatalf("delete bank statement: %d %s", delRec.Code, delRec.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(delRec.Body.Bytes(), &out)
	})
}
