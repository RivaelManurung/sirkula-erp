package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// Kasir harus memakai harga dari daftar harga umum, bukan hanya harga bawaan barang.
func TestFixPOSCatalogPrice(t *testing.T) {
	env := setupEnterpriseEnv(t, "fixposprice", 54386)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	owner := testCreateUser(t, env, admin, "Pemilik", "fxp@sirkula.local", "PassAman123!", []string{"role-pemilik", "role-manajer_penjualan"}, []string{"branch-jkt"})

	itemID := testPostCreated(t, env, "/api/items", map[string]any{"sku": "FXP-1", "name": "FXP-1", "itemType": "service", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	testPostCreated(t, env, "/api/price-lists", map[string]any{
		"code": "FXP-UMUM", "name": "Harga Umum", "effectiveFrom": "2020-01-01",
		"items": []map[string]any{{"itemId": itemID, "uomId": "uom-pcs", "minQty": "1", "unitPrice": "12500"}},
	}, owner)

	rec := doCoreReq(t, env.router, http.MethodGet, "/api/pos/catalog?q=FXP-1&branchId=branch-jkt", nil, owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("pos catalog: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 1 {
		t.Fatalf("want 1 row, got %s", rec.Body.String())
	}
	got := body.Data[0]["defaultSalesPrice"]
	if got != "12500.000000" && got != "12500.00" {
		t.Fatalf("harga katalog: want 12500 got %v", got)
	}
}
