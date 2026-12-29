package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

// Ubah status e-Faktur harus berhasil dan mengembalikan baris yang baru.
func TestEFakturStatusUpdate(t *testing.T) {
	env := setupEnterpriseEnv(t, "efaktur", 54478)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	const pass = "EfakturUji123!"
	fin := testCreateUser(t, env, admin, "efk.fin", "efk.fin@sirkula.local", pass, []string{"role-finance", "role-akuntan"}, []string{"branch-jkt"})

	item := testPostCreated(t, env, "/api/items", map[string]any{"sku": "EFK-01", "name": "Jasa e-Faktur", "itemType": "service", "baseUomId": "uom-pcs"}, admin)
	customer := testPostCreated(t, env, "/api/parties", map[string]any{"code": "EFK-CUST", "name": "Pelanggan e-Faktur", "isCustomer": true, "branchId": "branch-jkt"}, admin)
	invoice := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
		"branchId": "branch-jkt", "customerId": customer["id"], "docDate": "2026-12-10", "postingDate": "2026-12-10",
		"lines": []map[string]any{{"itemId": item["id"], "uomId": "uom-pcs", "qty": "1", "unitPrice": "100000.00"}},
	}, fin)
	id := testField(t, invoice, "id")
	testPostIdem(t, env, "/api/sales-invoices/"+id+"/post", map[string]any{"version": testInt(t, invoice, "version")}, fin, "efk-"+id)

	res := doCoreReq(t, env.router, http.MethodPost, "/api/tax/efaktur/"+id+"/status",
		map[string]any{"status": "disetujui_djp", "efakturNumber": "0400012600000001", "taxTransactionCode": "04"}, fin, nil)
	body := res.Body.String()
	if res.Code != http.StatusOK || !strings.Contains(body, `"efakturStatus":"disetujui_djp"`) || !strings.Contains(body, `"netAmount":"100000.00"`) {
		t.Fatalf("status update: %d %s", res.Code, body)
	}
}
