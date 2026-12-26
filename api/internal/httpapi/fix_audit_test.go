package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"sirkula/api/internal/imports"
	"sirkula/api/internal/shared"
)

func TestAuditFixTimezoneHelpers(t *testing.T) {
	orig := shared.NowFunc
	defer func() { shared.NowFunc = orig }()

	// 2026-12-26 17:30:00 UTC == 2026-12-27 00:30:00 WIB
	fixed := time.Date(2026, 12, 26, 17, 30, 0, 0, time.UTC)
	shared.NowFunc = func() time.Time { return fixed }

	if got := shared.TodayDate("Asia/Jakarta"); got != "2026-12-27" {
		t.Fatalf("TodayDate WIB: want 2026-12-27 got %s", got)
	}
	pa, err := shared.ResolvePostingAt("2026-12-27", "Asia/Jakarta")
	if err != nil {
		t.Fatalf("ResolvePostingAt today: unexpected err: %v", err)
	}
	if pa.After(fixed) {
		t.Fatalf("posting_at %v must be <= now %v", pa, fixed)
	}
	if _, err := shared.ResolvePostingAt("2026-12-28", "Asia/Jakarta"); err == nil {
		t.Fatalf("ResolvePostingAt future date must fail with 400")
	}
	past, err := shared.ResolvePostingAt("2026-12-26", "Asia/Jakarta")
	if err != nil {
		t.Fatalf("ResolvePostingAt past: unexpected err: %v", err)
	}
	if !past.Before(pa) {
		t.Fatalf("past posting_at %v must be before today %v", past, pa)
	}
}

func TestAuditFixImportValidation(t *testing.T) {
	// A-01: ambiguous 1.000 rejected
	csvAmbiguous := []byte("branch_code,doc_date,item_sku,warehouse_code,uom_code,qty,unit_cost\nJKT,2026-12-01,BRG-001,GDG-JKT-UTAMA,PCS,1.000,2.500\n")
	res, err := imports.ValidateImportCSV(imports.KindStockOpening, csvAmbiguous)
	if err != nil {
		t.Fatalf("ValidateImportCSV ambiguous: %v", err)
	}
	if res.ErrorRows != 1 || len(res.Errors) < 2 {
		t.Fatalf("expected ambiguous qty & unit_cost errors, got %+v", res)
	}
	// A-26: semicolon delimiter supported
	csvSemi := []byte("branch_code;doc_date;item_sku;warehouse_code;uom_code;qty;unit_cost;batch_no;mfg_date;expiry_date;serial_no\nJKT;2026-12-01;BRG-001;GDG-JKT-UTAMA;PCS;10;25000;;;;\n")
	resSemi, err := imports.ValidateImportCSV(imports.KindStockOpening, csvSemi)
	if err != nil {
		t.Fatalf("ValidateImportCSV semicolon: %v", err)
	}
	if resSemi.ValidRows != 1 || resSemi.ErrorRows != 0 {
		t.Fatalf("expected 1 valid semicolon row, got %+v", resSemi)
	}
	// A-02: template has batch/serial columns and real codes
	_, tpl, err := imports.GetTemplateCSV(imports.KindStockOpening)
	if err != nil {
		t.Fatalf("GetTemplateCSV: %v", err)
	}
	s := string(tpl)
	for _, want := range []string{"batch_no", "mfg_date", "expiry_date", "serial_no", "JKT", "GDG-JKT-UTAMA"} {
		if !strings.Contains(s, want) {
			t.Fatalf("template missing %q: %s", want, s)
		}
	}
}

func TestAuditFixA04ToA30(t *testing.T) {
	env := setupEnterpriseEnv(t, "auditfixa", 54610)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	// A-04: admin cannot deactivate self
	var me struct {
		ID   string `json:"id"`
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	meRec := doCoreReq(t, env.router, http.MethodGet, "/api/auth/me", nil, admin, nil)
	if meRec.Code != http.StatusOK {
		t.Fatalf("auth/me: %d %s", meRec.Code, meRec.Body.String())
	}
	_ = json.Unmarshal(meRec.Body.Bytes(), &me)
	adminID := me.ID
	if adminID == "" {
		adminID = me.Data.ID
	}
	if adminID == "" {
		adminID = me.User.ID
	}
	if adminID == "" {
		t.Fatalf("auth/me missing id: %s", meRec.Body.String())
	}
	deactRec := doCoreReq(t, env.router, http.MethodPut, "/api/users/"+adminID+"/access", map[string]any{
		"active": false,
		"reason": "uji blokir nonaktif diri",
	}, admin, nil)
	if deactRec.Code != http.StatusForbidden {
		t.Fatalf("A-04 self deactivate: want 403 got %d %s", deactRec.Code, deactRec.Body.String())
	}

	// A-05: invalid email rejected
	badEmail := doCoreReq(t, env.router, http.MethodPost, "/api/users", map[string]any{
		"name":      "Bad Email",
		"email":     "bukan-email",
		"password":  "PassAman123!",
		"roleIds":   []string{"role-gudang"},
		"branchIds": []string{"branch-jkt"},
	}, admin, nil)
	if badEmail.Code != http.StatusBadRequest {
		t.Fatalf("A-05 bad email: want 400 got %d %s", badEmail.Code, badEmail.Body.String())
	}

	// A-06 & A-07: verify role permissions
	rolesRec := doCoreReq(t, env.router, http.MethodGet, "/api/roles", nil, admin, nil)
	if rolesRec.Code != http.StatusOK {
		t.Fatalf("get roles: %d %s", rolesRec.Code, rolesRec.Body.String())
	}
	var rolesBody struct {
		Data []struct {
			Code        string            `json:"code"`
			Permissions []json.RawMessage `json:"permissions"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rolesRec.Body.Bytes(), &rolesBody)
	hasPerm := func(roleCode, perm string) bool {
		parts := strings.SplitN(perm, ":", 2)
		for _, r := range rolesBody.Data {
			if r.Code == roleCode {
				for _, raw := range r.Permissions {
					var s string
					if json.Unmarshal(raw, &s) == nil && s == perm {
						return true
					}
					var obj struct {
						Resource string `json:"resource"`
						Action   string `json:"action"`
					}
					if json.Unmarshal(raw, &obj) == nil && len(parts) == 2 && obj.Resource == parts[0] && obj.Action == parts[1] {
						return true
					}
				}
			}
		}
		return false
	}
	if !hasPerm("gudang", "inventory:cancel") {
		t.Fatalf("A-06: role gudang must have inventory:cancel")
	}
	if !hasPerm("pemilik", "inventory:cancel") {
		t.Fatalf("A-06: role pemilik must have inventory:cancel")
	}
	if hasPerm("manajer_penjualan", "inventory:post") {
		t.Fatalf("A-07: role manajer_penjualan must NOT have inventory:post")
	}

	// A-08: warehouse cannot create stock value adjustment
	whUser := testCreateUser(t, env, admin, "Gudang Uji", "wh.audit@sirkula.local", "PassAman123!", []string{"role-gudang"}, []string{"branch-jkt"})
	svaRec := doCoreReq(t, env.router, http.MethodPost, "/api/stock-value-adjustments", map[string]any{
		"branchId": "branch-jkt",
		"docDate":  shared.TodayDate("Asia/Jakarta"),
		"reason":   "uji tanpa hak costing",
	}, whUser, nil)
	if svaRec.Code != http.StatusForbidden {
		t.Fatalf("A-08 stock value adj by gudang: want 403 got %d %s", svaRec.Code, svaRec.Body.String())
	}

	// A-17: invalid timezone & numberFormat rejected
	badTZ := doCoreReq(t, env.router, http.MethodPut, "/api/settings", map[string]any{
		"timezone": "Mars/Base",
		"reason":   "uji tz",
	}, admin, nil)
	if badTZ.Code != http.StatusBadRequest {
		t.Fatalf("A-17 bad timezone: want 400 got %d %s", badTZ.Code, badTZ.Body.String())
	}
	badNF := doCoreReq(t, env.router, http.MethodPut, "/api/settings", map[string]any{
		"numberFormat": "zzz",
		"reason":       "uji nf",
	}, admin, nil)
	if badNF.Code != http.StatusBadRequest {
		t.Fatalf("A-17 bad numberFormat: want 400 got %d %s", badNF.Code, badNF.Body.String())
	}

	// A-19: negative weight / shelfLifeDays rejected
	badItem := doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
		"sku":           "AUD-NEG-1",
		"name":          "Barang Negatif",
		"itemType":      "stock",
		"baseUomId":     "uom-pcs",
		"weight":        "-5",
		"shelfLifeDays": -3,
	}, admin, nil)
	if badItem.Code != http.StatusBadRequest {
		t.Fatalf("A-19 negative weight: want 400 got %d %s", badItem.Code, badItem.Body.String())
	}

	// A-18: case-insensitive duplicate SKU rejected
	_ = testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "AUD-DUP-1", "name": "Dup 1", "itemType": "service", "baseUomId": "uom-pcs",
	}, admin)
	dupItem := doCoreReq(t, env.router, http.MethodPost, "/api/items", map[string]any{
		"sku": "aud-dup-1", "name": "Dup 2", "itemType": "service", "baseUomId": "uom-pcs",
	}, admin, nil)
	if dupItem.Code != http.StatusConflict {
		t.Fatalf("A-18 case-insensitive duplicate SKU: want 409 got %d %s", dupItem.Code, dupItem.Body.String())
	}

	// A-30: GET /api/exports/items?q=... filters rows
	_ = testPostCreated(t, env, "/api/items", map[string]any{
		"sku": "UNIQ-EXP-99", "name": "Unik Ekspor", "itemType": "service", "baseUomId": "uom-pcs",
	}, admin)
	expRec := doCoreReq(t, env.router, http.MethodGet, "/api/exports/items?q=UNIQ-EXP-99", nil, admin, nil)
	if expRec.Code != http.StatusOK {
		t.Fatalf("A-30 export items: %d %s", expRec.Code, expRec.Body.String())
	}
	csvLines := strings.Split(strings.TrimSpace(string(bytes.TrimPrefix(expRec.Body.Bytes(), []byte{0xEF, 0xBB, 0xBF}))), "\n")
	if len(csvLines) != 2 {
		t.Fatalf("A-30 export filter: want header + 1 row, got %d lines:\n%s", len(csvLines), expRec.Body.String())
	}
}
