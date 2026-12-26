package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"sirkula/api/internal/db"
	"sirkula/api/internal/shared"
)

// Regresi bug yang ditemukan seeder (docs/review/HASIL-SEED.md §4–5 & AUDIT C-07):
// 1. POST/PUT /api/items menerima dan mengembalikan isTemplate sehingga varian bisa dibuat.
// 2. Peran role-kasir bisa memakai POS (pos:view/create/post), sementara finance hanya view/approve.
// 3. POST /api/hr/leave/accrue menerima field "asOf" (YYYY-MM-DD).
// 4. Nota kredit standalone yang belum dialokasikan tidak memicu INV-T16.
func TestFixSeedBugs(t *testing.T) {
	env := setupEnterpriseEnv(t, "fixseedbugs", 54395)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	mkUser := func(name, role string) *http.Cookie {
		t.Helper()
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "SeedFixPass123!", []string{role}, []string{"branch-jkt"})
	}

	today := shared.TodayDate(shared.DefaultTimezone)
	now, _ := time.Parse("2006-01-02", today)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	monthEnd := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	_, _ = pool.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ($1, $2, $3, $4::date, $5::date, 'open')
		ON CONFLICT (code) DO UPDATE SET status = 'open'
	`, "period-"+now.Format("2006-01"), now.Format("2006-01"), now.Format("2006-01"), monthStart, monthEnd)

	t.Run("ItemIsTemplateAndVariants", func(t *testing.T) {
		created := testPostCreated(t, env, "/api/items", map[string]any{
			"sku":        "TPL-FIX-1",
			"name":       "Kaos Template Uji",
			"itemType":   "stock",
			"baseUomId":  "uom-pcs",
			"isTemplate": true,
		}, admin)
		if got, _ := created["isTemplate"].(bool); !got {
			t.Fatalf("expected isTemplate=true on create, got %v", created["isTemplate"])
		}
		tplID := created["id"].(string)

		// Creating a variant must succeed for template item.
		testPostCreated(t, env, "/api/items/"+tplID+"/variants", map[string]any{
			"sku":               "TPL-FIX-1-M",
			"name":              "Kaos Template Uji M",
			"defaultSalesPrice": "75000",
			"variantAttributes": map[string]any{"ukuran": "M"},
		}, admin)

		// Turning off isTemplate once variants exist must be refused (409).
		rec := doCoreReq(t, env.router, http.MethodPut, "/api/items/"+tplID, map[string]any{
			"isTemplate": false,
		}, admin, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("expected 409 disabling isTemplate with variants, got %d %s", rec.Code, rec.Body.String())
		}

		// Non-template item can be promoted to template via PUT /api/items/:id.
		plain := testPostCreated(t, env, "/api/items", map[string]any{
			"sku":       "TPL-FIX-2",
			"name":      "Topi Biasa",
			"itemType":  "stock",
			"baseUomId": "uom-pcs",
		}, admin)
		if got, _ := plain["isTemplate"].(bool); got {
			t.Fatalf("expected isTemplate=false by default, got true")
		}
		plainID := plain["id"].(string)
		upd := doCoreReq(t, env.router, http.MethodPut, "/api/items/"+plainID, map[string]any{
			"isTemplate": true,
		}, admin, nil)
		if upd.Code != http.StatusOK {
			t.Fatalf("PUT isTemplate=true failed: %d %s", upd.Code, upd.Body.String())
		}
		updData := mustDataMap(t, upd, http.StatusOK)
		if got, _ := updData["isTemplate"].(bool); !got {
			t.Fatalf("expected isTemplate=true after PUT, got %v", updData["isTemplate"])
		}
		testPostCreated(t, env, "/api/items/"+plainID+"/variants", map[string]any{
			"sku":               "TPL-FIX-2-HT",
			"name":              "Topi Biasa Hitam",
			"defaultSalesPrice": "45000",
			"variantAttributes": map[string]any{"warna": "Hitam"},
		}, admin)
	})

	t.Run("CashierPOSPermissions", func(t *testing.T) {
		kasir := mkUser("seed.kasir", "role-kasir")
		finance := mkUser("seed.finance", "role-finance")
		gudang := mkUser("seed.gudang", "role-gudang")

		var cashAcc string
		if err := pool.QueryRow(ctx, `SELECT id FROM account WHERE account_type='cash' AND NOT is_group ORDER BY code LIMIT 1`).Scan(&cashAcc); err != nil {
			t.Fatalf("find cash account: %v", err)
		}
		it := testPostCreated(t, env, "/api/items", map[string]any{
			"sku":       "POS-FIX-SVC",
			"name":      "Jasa Uji Kasir",
			"itemType":  "service",
			"baseUomId": "uom-pcs",
		}, admin)
		itemID := it["id"].(string)

		// Cashier can open session, list catalog, create & post sale, view receipt, close session.
		sess := testPostCreated(t, env, "/api/pos/sessions", map[string]any{
			"branchId": "branch-jkt", "warehouseId": "wh-jkt-utama", "cashAccountId": cashAcc, "openingFloat": "100000.00",
		}, kasir)
		sessID := sess["id"].(string)

		if r := doCoreReq(t, env.router, http.MethodGet, "/api/pos/sessions", nil, kasir, nil); r.Code != http.StatusOK {
			t.Fatalf("kasir GET /api/pos/sessions: %d %s", r.Code, r.Body.String())
		}
		if r := doCoreReq(t, env.router, http.MethodGet, "/api/pos/catalog?q=POS-FIX-SVC&branchId=branch-jkt&warehouseId=wh-jkt-utama", nil, kasir, nil); r.Code != http.StatusOK {
			t.Fatalf("kasir GET /api/pos/catalog: %d %s", r.Code, r.Body.String())
		}

		sale := testPostCreated(t, env, "/api/pos/sales", map[string]any{
			"sessionId": sessID, "branchId": "branch-jkt", "warehouseId": "wh-jkt-utama",
			"docDate": today, "postingDate": today,
			"lines":    []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "qty": "1", "unitPrice": "10000"}},
			"payments": []map[string]any{{"method": "cash", "amount": "10000.00"}},
		}, kasir)
		saleID := sale["id"].(string)

		posted := testPost(t, env, "/api/pos/sales/"+saleID+"/post", map[string]any{"version": testInt(t, sale, "version")}, kasir)
		if r := doCoreReq(t, env.router, http.MethodGet, "/api/pos/sales/"+saleID+"/receipt", nil, kasir, nil); r.Code != http.StatusOK {
			t.Fatalf("kasir GET receipt: %d %s", r.Code, r.Body.String())
		}

		// Cashier CANNOT void a posted sale (lacks pos:approve / pos:cancel).
		if r := doCoreReq(t, env.router, http.MethodPost, "/api/pos/sales/"+saleID+"/void", map[string]any{
			"version": testInt(t, posted, "version"), "reason": "Coba void sendiri",
		}, kasir, nil); r.Code != http.StatusForbidden {
			t.Fatalf("kasir void expected 403, got %d %s", r.Code, r.Body.String())
		}

		// Finance CANNOT open session or create POS sales (pos:view + pos:approve only).
		if r := doCoreReq(t, env.router, http.MethodPost, "/api/pos/sessions", map[string]any{
			"branchId": "branch-jkt", "warehouseId": "wh-jkt-utama", "cashAccountId": cashAcc, "openingFloat": "0.00",
		}, finance, nil); r.Code != http.StatusForbidden {
			t.Fatalf("finance open session expected 403, got %d %s", r.Code, r.Body.String())
		}
		if r := doCoreReq(t, env.router, http.MethodGet, "/api/pos/sessions", nil, finance, nil); r.Code != http.StatusOK {
			t.Fatalf("finance view sessions expected 200, got %d %s", r.Code, r.Body.String())
		}

		// Gudang CANNOT access POS sessions/sales.
		if r := doCoreReq(t, env.router, http.MethodGet, "/api/pos/sessions", nil, gudang, nil); r.Code != http.StatusForbidden {
			t.Fatalf("gudang view sessions expected 403, got %d %s", r.Code, r.Body.String())
		}

		// Finance CAN void the posted sale (pos:approve).
		if r := doCoreReq(t, env.router, http.MethodPost, "/api/pos/sales/"+saleID+"/void", map[string]any{
			"version": testInt(t, posted, "version"), "reason": "Koreksi supervisor finance",
		}, finance, nil); r.Code != http.StatusOK {
			t.Fatalf("finance void expected 200, got %d %s", r.Code, r.Body.String())
		}

		// Cashier CAN close their session.
		testPost(t, env, "/api/pos/sessions/"+sessID+"/close", map[string]any{"countedCash": "100000.00"}, kasir)
	})

	t.Run("HRLeaveAccrueField", func(t *testing.T) {
		hrUser := mkUser("seed.hr", "role-hr")
		// Wrong key ("asOfDate") must be rejected.
		if r := doCoreReq(t, env.router, http.MethodPost, "/api/hr/leave/accrue", map[string]any{"asOfDate": today}, hrUser, nil); r.Code != http.StatusBadRequest {
			t.Fatalf("accrue with asOfDate expected 400, got %d %s", r.Code, r.Body.String())
		}
		// Correct key ("asOf") must succeed.
		if r := doCoreReq(t, env.router, http.MethodPost, "/api/hr/leave/accrue", map[string]any{"asOf": today}, hrUser, nil); r.Code != http.StatusOK {
			t.Fatalf("accrue with asOf expected 200, got %d %s", r.Code, r.Body.String())
		}
	})

	t.Run("UnallocatedCreditNoteInvariantT16", func(t *testing.T) {
		fin := mkUser("seed.cn.fin", "role-finance")
		cust := testPostCreated(t, env, "/api/parties", map[string]any{
			"code": "CN-FIX-C1", "name": "Pelanggan Nota Kredit Uji", "isCustomer": true,
		}, admin)
		custID := cust["id"].(string)

		cn := testPostCreated(t, env, "/api/credit-notes", map[string]any{
			"branchId":    "branch-jkt",
			"customerId":  custID,
			"direction":   "credit",
			"docDate":     today,
			"postingDate": today,
			"reason":      "Koreksi harga standalone tanpa faktur",
			"lines": []map[string]any{
				{"description": "Potongan harga", "qty": "1", "unitPrice": "50000.00"},
			},
		}, fin)
		testPost(t, env, "/api/credit-notes/"+cn["id"].(string)+"/post", map[string]any{"version": testInt(t, cn, "version")}, fin)

		// All system invariants (including INV-T16 and INV-T07) must pass.
		testInvariantsOK(t, env, admin)
	})
}
