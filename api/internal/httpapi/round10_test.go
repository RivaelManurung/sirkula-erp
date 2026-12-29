package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/shopspring/decimal"
)

func TestRound10RunningBalances(t *testing.T) {
	env := setupEnterpriseEnv(t, "round10", 54450)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	gudang := testCreateUser(t, env, admin, "r10.gudang", "r10.gudang@sirkula.local", "Round10Pass123!", []string{"role-gudang"}, []string{"branch-jkt"})
	fin := testCreateUser(t, env, admin, "r10.fin", "r10.fin@sirkula.local", "Round10Pass123!", []string{"role-finance"}, []string{"branch-jkt"})

	const br, wh1 = "branch-jkt", "wh-jkt-utama"
	wh2 := testPostCreated(t, env, "/api/warehouses", map[string]any{
		"code":     "WH-JKT-02",
		"name":     "Gudang Kedua R10",
		"branchId": br,
		"isActive": true,
	}, admin)["id"].(string)

	item1 := testPostCreated(t, env, "/api/items", map[string]any{
		"sku":       "R10-MKN-001",
		"name":      "Makanan 001",
		"itemType":  "stock",
		"baseUomId": "uom-pcs",
	}, admin)["id"].(string)
	item2 := testPostCreated(t, env, "/api/items", map[string]any{
		"sku":       "R10-MKN-002",
		"name":      "Makanan 002",
		"itemType":  "stock",
		"baseUomId": "uom-pcs",
	}, admin)["id"].(string)

	postDoc := func(base string, payload map[string]any, c *http.Cookie) map[string]any {
		t.Helper()
		d := testPostCreated(t, env, base, payload, c)
		return testPost(t, env, base+"/"+d["id"].(string)+"/post", map[string]any{"version": testInt(t, d, "version")}, c)
	}

	// Opening stock on 2026-12-01 across two items and two warehouses.
	postDoc("/api/stock-openings", map[string]any{
		"branchId":    br,
		"postingDate": "2026-12-01",
		"memo":        "Saldo awal R10",
		"lines": []map[string]any{
			{"itemId": item1, "warehouseId": wh1, "qty": "100", "unitCost": "1000"},
			{"itemId": item2, "warehouseId": wh1, "qty": "143", "unitCost": "2000"},
			{"itemId": item1, "warehouseId": wh2, "qty": "50", "unitCost": "1000"},
		},
	}, gudang)

	// Later movements in December 2026.
	postDoc("/api/stock-adjustments", map[string]any{
		"branchId":    br,
		"postingDate": "2026-12-10",
		"reason":      "Masuk MKN-001 WH1",
		"lines": []map[string]any{
			{"itemId": item1, "warehouseId": wh1, "qtyDelta": "20", "unitCost": "1000"},
		},
	}, gudang)
	postDoc("/api/stock-adjustments", map[string]any{
		"branchId":    br,
		"postingDate": "2026-12-15",
		"reason":      "Keluar MKN-002 WH1 dan MKN-001 WH2",
		"lines": []map[string]any{
			{"itemId": item2, "warehouseId": wh1, "qtyDelta": "-13"},
			{"itemId": item1, "warehouseId": wh2, "qtyDelta": "-10"},
		},
	}, gudang)

	getCard := func(q url.Values) []map[string]any {
		t.Helper()
		path := "/api/inventory/card"
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		rec := doCoreReq(t, env.router, http.MethodGet, path, nil, gudang, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body.String())
		}
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal %s: %v", path, err)
		}
		return out.Data
	}

	assertPerItemWarehouse := func(t *testing.T, rows []map[string]any, initial map[string]decimal.Decimal) {
		t.Helper()
		running := make(map[string]decimal.Decimal, len(initial))
		for k, v := range initial {
			running[k] = v
		}
		for i, row := range rows {
			key := row["itemId"].(string) + "|" + row["warehouseId"].(string)
			qd, err := decimal.NewFromString(row["qtyDelta"].(string))
			if err != nil {
				t.Fatalf("row %d bad qtyDelta %v: %v", i, row["qtyDelta"], err)
			}
			got, err := decimal.NewFromString(row["runningQty"].(string))
			if err != nil {
				t.Fatalf("row %d bad runningQty %v: %v", i, row["runningQty"], err)
			}
			running[key] = running[key].Add(qd)
			if !got.Equal(running[key]) {
				t.Errorf("row %d (%s %s @ %s): qtyDelta=%s, want runningQty=%s, got=%s",
					i, row["itemSku"], row["warehouseCode"], row["postingDate"], qd.StringFixed(6), running[key].StringFixed(6), got.StringFixed(6))
			}
		}
	}

	t.Run("StockCardAllItemsAllWarehouses", func(t *testing.T) {
		rows := getCard(nil)
		if len(rows) != 6 {
			t.Fatalf("expected 6 stock card rows, got %d", len(rows))
		}
		assertPerItemWarehouse(t, rows, nil)
	})

	t.Run("StockCardSingleItemMultipleWarehouses", func(t *testing.T) {
		rows := getCard(url.Values{"itemId": {item1}})
		if len(rows) != 4 {
			t.Fatalf("expected 4 rows for item1, got %d", len(rows))
		}
		assertPerItemWarehouse(t, rows, nil)
	})

	t.Run("StockCardSingleWarehouseMultipleItems", func(t *testing.T) {
		rows := getCard(url.Values{"warehouseId": {wh1}})
		if len(rows) != 4 {
			t.Fatalf("expected 4 rows for wh1, got %d", len(rows))
		}
		assertPerItemWarehouse(t, rows, nil)
	})

	t.Run("StockCardDateRangeOpeningBalance", func(t *testing.T) {
		rows := getCard(url.Values{"fromDate": {"2026-12-10"}, "toDate": {"2026-12-31"}})
		if len(rows) != 3 {
			t.Fatalf("expected 3 rows in Dec 2026, got %d", len(rows))
		}
		assertPerItemWarehouse(t, rows, map[string]decimal.Decimal{
			item1 + "|" + wh1: decimal.NewFromInt(100),
			item2 + "|" + wh1: decimal.NewFromInt(143),
			item1 + "|" + wh2: decimal.NewFromInt(50),
		})
	})

	t.Run("StockCardPagingPreservesRunningQty", func(t *testing.T) {
		all := getCard(nil)
		page := getCard(url.Values{"limit": {"2"}, "offset": {"3"}})
		if len(page) != 2 {
			t.Fatalf("expected 2 rows on page, got %d", len(page))
		}
		for i := range page {
			if page[i]["id"] != all[3+i]["id"] {
				t.Errorf("page[%d] id=%v, want %v", i, page[i]["id"], all[3+i]["id"])
			}
			if page[i]["runningQty"] != all[3+i]["runningQty"] {
				t.Errorf("page[%d] runningQty=%v, want %v", i, page[i]["runningQty"], all[3+i]["runningQty"])
			}
		}
	})

	t.Run("GeneralLedgerAllAccountsPerAccountBalance", func(t *testing.T) {
		rec := doCoreReq(t, env.router, http.MethodGet, "/api/reports/general-ledger", nil, fin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET general-ledger: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Data struct {
				Rows []map[string]any `json:"rows"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal general-ledger: %v", err)
		}
		if len(out.Data.Rows) < 2 {
			t.Fatalf("expected at least 2 GL rows, got %d", len(out.Data.Rows))
		}
		running := make(map[string]decimal.Decimal)
		seenAccounts := make(map[string]bool)
		for i, row := range out.Data.Rows {
			acc := row["accountCode"].(string)
			seenAccounts[acc] = true
			d, err := decimal.NewFromString(row["debit"].(string))
			if err != nil {
				t.Fatalf("GL row %d bad debit: %v", i, err)
			}
			cr, err := decimal.NewFromString(row["credit"].(string))
			if err != nil {
				t.Fatalf("GL row %d bad credit: %v", i, err)
			}
			got, err := decimal.NewFromString(row["balance"].(string))
			if err != nil {
				t.Fatalf("GL row %d bad balance: %v", i, err)
			}
			running[acc] = running[acc].Add(d).Sub(cr)
			if !got.Equal(running[acc]) {
				t.Errorf("GL row %d acc=%s: want balance=%s, got=%s", i, acc, running[acc].StringFixed(2), got.StringFixed(2))
			}
		}
		if len(seenAccounts) < 2 {
			t.Fatalf("expected multiple accounts in GL test, got %d", len(seenAccounts))
		}
	})
}
