package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/workflow/printtpl"
)

func TestWorkflow(t *testing.T) {
	env := setupEnterpriseEnv(t, "workflow", 54364)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	both := []string{"branch-jkt", "branch-sby"}
	pembelian := testCreateUser(t, env, admin, "Staf Beli", "beli.wf@sirkula.local", "BeliPass123!", []string{"role-pembelian"}, both)
	gudang := testCreateUser(t, env, admin, "Staf Gudang", "gudang.wf@sirkula.local", "GudangPass123!", []string{"role-gudang"}, both)
	finance := testCreateUser(t, env, admin, "Staf Finance", "fin.wf@sirkula.local", "FinPass123!", []string{"role-finance"}, both)
	pemilik := testCreateUser(t, env, admin, "Pemilik", "owner.wf@sirkula.local", "OwnerPass123!", []string{"role-pemilik"}, both)
	pemilikSby := testCreateUser(t, env, admin, "Pemilik SBY", "owner2.wf@sirkula.local", "OwnerPass123!", []string{"role-pemilik"}, []string{"branch-sby"})
	rangkap := testCreateUser(t, env, admin, "Rangkap", "rangkap.wf@sirkula.local", "RangkapPass123!", []string{"role-pembelian", "role-pemilik"}, both)
	sbyOnly := testCreateUser(t, env, admin, "Akuntan SBY", "sby.wf@sirkula.local", "SbyPass1234!", []string{"role-akuntan"}, []string{"branch-sby"})

	db, err := pgx.Connect(context.Background(), env.migConn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	scalar := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := db.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
			t.Fatalf("query %s: %v", sql, err)
		}
		return v
	}
	userID := func(email string) string { return scalar(`SELECT id FROM app_user WHERE email = $1`, email) }
	financeID, ownerID, buyerID := userID("fin.wf@sirkula.local"), userID("owner.wf@sirkula.local"), userID("beli.wf@sirkula.local")
	adminID := userID(env.adminEmail)

	list := func(path string, cookie *http.Cookie) []map[string]any {
		t.Helper()
		rec := testExpect(t, env, http.MethodGet, path, nil, cookie, http.StatusOK)
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		return out.Data
	}

	item := testPostCreated(t, env, "/api/items", map[string]any{"sku": "SKU-WF", "name": "Barang WF", "itemType": "stock", "baseUomId": "uom-pcs"}, admin)["id"].(string)
	vendor := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PEM-WF", "name": "=HYPERLINK(\"x\") <b>Pemasok</b>", "isSupplier": true}, admin)["id"].(string)
	testPostCreated(t, env, "/api/approval-rules", map[string]any{"docType": "purchase_order", "minAmount": "15000000", "roleId": "role-pemilik"}, admin)

	createPO := func(qty string, cookie *http.Cookie) map[string]any {
		t.Helper()
		return testPostCreated(t, env, "/api/purchase-orders", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-05", "postingDate": "2026-12-05", "vendorId": vendor,
			"paymentTermId": "term-net30", "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": qty, "unitPrice": "100000"}},
		}, cookie)
	}
	// pending membuat PO di atas ambang dan mengembalikan id PO serta id permintaan.
	pending := func(cookie *http.Cookie) (string, string) {
		t.Helper()
		po := createPO("200", cookie)
		poID := testField(t, po, "id")
		testPost(t, env, "/api/purchase-orders/"+poID+"/submit", map[string]any{"version": testInt(t, po, "version")}, cookie)
		return poID, scalar(`SELECT id FROM approval_request WHERE doc_id = $1 AND status = 'menunggu'`, poID)
	}
	decide := func(req string, cookie *http.Cookie, want int) {
		t.Helper()
		testExpect(t, env, http.MethodPost, "/api/approvals/"+req+"/decide", map[string]any{"decision": "setujui", "reason": "ok"}, cookie, want)
	}
	delegate := func(cookie *http.Cookie, from, to, start, end string) string {
		t.Helper()
		return testField(t, testPostCreated(t, env, "/api/approval-delegations", map[string]any{"delegatorId": from, "delegateId": to, "startDate": start, "endDate": end, "reason": "cuti"}, cookie), "id")
	}
	revoke := func(cookie *http.Cookie, id string) {
		t.Helper()
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPut, "/api/approval-delegations/"+id, map[string]any{"active": false}, cookie, nil), http.StatusOK)
	}
	today := scalar(`SELECT (now() AT TIME ZONE 'Asia/Jakarta')::date::text`)
	day := func(offset int) string {
		return scalar(`SELECT ($1::date + $2::int)::text`, today, offset)
	}

	t.Run("APR05_Delegation", func(t *testing.T) {
		_, req := pending(pembelian)
		decide(req, finance, http.StatusForbidden)

		// Orang lain tidak boleh membuat delegasi atas nama pemilik; admin tidak boleh ke dirinya sendiri.
		body := map[string]any{"delegatorId": ownerID, "delegateId": financeID, "startDate": today, "endDate": today}
		testExpect(t, env, http.MethodPost, "/api/approval-delegations", body, finance, http.StatusForbidden)
		body["delegateId"] = adminID
		testExpect(t, env, http.MethodPost, "/api/approval-delegations", body, admin, http.StatusForbidden)

		// Di luar rentang tanggal tidak berlaku.
		old := delegate(pemilik, ownerID, financeID, day(-10), day(-1))
		future := delegate(pemilik, ownerID, financeID, day(1), day(10))
		decide(req, finance, http.StatusForbidden)
		revoke(pemilik, old)
		revoke(admin, future)

		// Delegator tanpa cabang dokumen tidak memberi wewenang.
		sby := delegate(pemilikSby, userID("owner2.wf@sirkula.local"), financeID, today, today)
		decide(req, finance, http.StatusForbidden)
		revoke(pemilikSby, sby)

		// AC-10: delegasi tidak membuat pembuat boleh menyetujui dokumennya sendiri.
		self := delegate(pemilik, ownerID, buyerID, today, today)
		decide(req, pembelian, http.StatusForbidden)
		revoke(pemilik, self)

		// AC-10: bila delegator adalah pembuat, penerima tidak mendapat wewenang atasnya.
		_, ownReq := pending(rangkap)
		fromMaker := delegate(rangkap, userID("rangkap.wf@sirkula.local"), financeID, today, today)
		decide(ownReq, finance, http.StatusForbidden)
		revoke(rangkap, fromMaker)

		// Dicabut = tidak berlaku.
		revoked := delegate(pemilik, ownerID, financeID, today, today)
		revoke(pemilik, revoked)
		decide(req, finance, http.StatusForbidden)

		valid := delegate(pemilik, ownerID, financeID, today, today)
		// Pihak ketiga tidak boleh mengubah, penerima juga tidak.
		testExpect(t, env, http.MethodPut, "/api/approval-delegations/"+valid, map[string]any{"endDate": day(30)}, finance, http.StatusForbidden)
		found := false
		for _, a := range list("/api/approvals?status=menunggu", finance) {
			if a["id"] == req {
				found = a["canDecide"] == true
			}
		}
		if !found {
			t.Fatal("canDecide harus true untuk penerima delegasi")
		}
		decide(req, finance, http.StatusOK)
		if got := scalar(`SELECT decided_by FROM approval_request WHERE id = $1`, req); got != financeID {
			t.Fatalf("decided_by = %s", got)
		}
		if got := scalar(`SELECT count(*)::text FROM audit_log WHERE action = 'approval_delegated' AND entity_id = $1`, req); got != "1" {
			t.Fatalf("audit delegasi: %s", got)
		}
		revoke(pemilik, valid)
	})

	t.Run("APR05_DelegationMultiLevel", func(t *testing.T) {
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := db.Exec(context.Background(), sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(`INSERT INTO approval_request (id, doc_type, doc_id, branch_id, amount, required_role_id, status, requested_by, current_level, max_level)
			VALUES ('apr-wf-ml', 'purchase_order', 'doc-ml', 'branch-jkt', 1, 'role-pemilik', 'menunggu', $1, 1, 2)`, buyerID)
		exec(`INSERT INTO approval_step (id, request_id, level, role_id, status) VALUES ('st-wf-1', 'apr-wf-ml', 1, 'role-pemilik', 'menunggu'), ('st-wf-2', 'apr-wf-ml', 2, 'role-akuntan', 'menunggu')`)
		akuntan := testCreateUser(t, env, admin, "Akuntan JKT", "akun.wf@sirkula.local", "AkunPass123!", []string{"role-akuntan"}, both)
		step := func(want int) {
			t.Helper()
			testExpect(t, env, http.MethodPost, "/api/approvals/apr-wf-ml/decide-step", map[string]any{"decision": "setujui"}, finance, want)
		}
		step(http.StatusForbidden)
		a := delegate(pemilik, ownerID, financeID, today, today)
		defer revoke(pemilik, a)
		step(http.StatusOK)
		// Orang yang sama tidak boleh memutuskan tahap berikutnya lewat delegasi lain.
		b := delegate(akuntan, userID("akun.wf@sirkula.local"), financeID, today, today)
		defer revoke(akuntan, b)
		step(http.StatusForbidden)
		// Baris buatan uji dibuang agar tidak mengganggu subtest lain.
		exec(`DELETE FROM approval_request WHERE id = 'apr-wf-ml'`)
	})

	t.Run("APR06_BulkDecide", func(t *testing.T) {
		_, r1 := pending(pembelian)
		_, r2 := pending(pembelian)
		body := map[string]any{"docType": "vendor_bill", "ids": []string{r1, r2}, "decision": "setujui"}
		testExpect(t, env, http.MethodPost, "/api/approvals/bulk-decide", body, pemilik, http.StatusBadRequest)
		if got := scalar(`SELECT count(*)::text FROM approval_request WHERE id = ANY($1) AND status = 'menunggu'`, []string{r1, r2}); got != "2" {
			t.Fatalf("tidak boleh ada yang diputuskan: %s", got)
		}
		body["docType"] = "purchase_order"
		own := testPost(t, env, "/api/approvals/bulk-decide", body, pembelian)
		if testInt(t, own, "successCount") != 0 || testField(t, own, "totalAmount") != "0.00" {
			t.Fatalf("pembuat tidak boleh menyetujui massal: %+v", own)
		}
		res := testPost(t, env, "/api/approvals/bulk-decide", body, pemilik)
		if testInt(t, res, "successCount") != 2 || testField(t, res, "totalAmount") != "40000000.00" {
			t.Fatalf("bulk: %+v", res)
		}
	})

	t.Run("APR07_Escalate", func(t *testing.T) {
		_, req := pending(pembelian)
		if _, err := db.Exec(context.Background(), `UPDATE approval_request SET requested_at = now() - interval '100 hours' WHERE id = $1`, req); err != nil {
			t.Fatal(err)
		}
		d := delegate(pemilik, ownerID, financeID, today, today)
		defer revoke(pemilik, d)
		rows := list("/api/approvals/overdue?hours=24", pemilik)
		if len(rows) == 0 || rows[0]["id"] != req {
			t.Fatalf("overdue: %+v", rows)
		}
		if got := list("/api/approvals/overdue?hours=24", pemilikSby); len(got) != 0 {
			t.Fatalf("cabang lain tidak boleh tampil: %+v", got)
		}
		kasir := testCreateUser(t, env, admin, "Kasir", "kasir.wf@sirkula.local", "KasirPass123!", []string{"role-kasir"}, both)
		testExpect(t, env, http.MethodGet, "/api/approvals/overdue", nil, kasir, http.StatusForbidden)
		first := testPost(t, env, "/api/approvals/escalate", map[string]any{"hours": 24}, pemilik)
		if testInt(t, first, "reminders") == 0 || testInt(t, first, "escalations") == 0 {
			t.Fatalf("escalate: %+v", first)
		}
		if got := scalar(`SELECT count(*)::text FROM app_notification WHERE kind = 'approval_reminder' AND entity_id = $1 AND user_id = $2`, req, financeID); got != "1" {
			t.Fatalf("penerima delegasi harus diingatkan: %s", got)
		}
		again := testPost(t, env, "/api/approvals/escalate", map[string]any{"hours": 24}, pemilik)
		if testInt(t, again, "reminders") != 0 || testInt(t, again, "escalations") != 0 {
			t.Fatalf("harus idempoten per hari: %+v", again)
		}
	})

	// Satu PO terposting dipakai untuk cetak, arsip, dan pivot.
	po := testDocPost(t, env, "/api/purchase-orders", createPO("10", pembelian), pembelian, "po-wf")
	poID := testField(t, po, "id")

	t.Run("DOC05_Template", func(t *testing.T) {
		body := map[string]any{
			"docType": "purchase_order", "name": "Standar", "isDefault": true,
			"headerHtml":  `<p onclick="x()">Kop <b>Resmi</b></p><script>alert(1)</script><img src=x onerror=alert(2)><a href="javascript:alert(3)">tautan</a>`,
			"footerNotes": "<script>alert(4)</script> Barang tidak dapat ditukar.",
			"columnsJson": []map[string]any{{"key": "description", "label": "Nama <Barang>", "visible": true}, {"key": "qty", "label": "Qty", "visible": true}},
		}
		testExpect(t, env, http.MethodPost, "/api/print-templates", body, finance, http.StatusForbidden)
		tpl := testPostCreated(t, env, "/api/print-templates", body, admin)
		if got := testField(t, tpl, "headerHtml"); got != `<p>Kop <b>Resmi</b></p>tautan` {
			t.Fatalf("sanitasi: %q", got)
		}
		rec := testExpect(t, env, http.MethodGet, "/api/purchase-orders/"+poID+"/print", nil, pembelian, http.StatusOK)
		html := rec.Body.String()
		for _, want := range []string{"Kop <b>Resmi</b>", "Nama &lt;Barang&gt;", "Barang tidak dapat ditukar.", "&lt;script&gt;alert(4)"} {
			if !strings.Contains(html, want) {
				t.Fatalf("cetak tanpa %q: %s", want, html)
			}
		}
		for _, bad := range []string{"<script", "onerror", "onclick", "javascript:", "<th class=\"num\">Harga</th>"} {
			if strings.Contains(html, bad) {
				t.Fatalf("cetak memuat %q", bad)
			}
		}
		if rec.Header().Get("Content-Security-Policy") == "" {
			t.Fatal("CSP hilang")
		}
		second := testPostCreated(t, env, "/api/print-templates", map[string]any{"docType": "purchase_order", "name": "Baru", "isDefault": true}, admin)
		if second["isDefault"] != true {
			t.Fatalf("default: %+v", second)
		}
		if got := scalar(`SELECT count(*)::text FROM print_template WHERE doc_type = 'purchase_order' AND is_default`); got != "1" {
			t.Fatalf("hanya satu default: %s", got)
		}
		// Perender dokumen penjualan juga memakai template.
		customer := testPostCreated(t, env, "/api/parties", map[string]any{"code": "PEL-WF", "name": "Pelanggan WF", "isCustomer": true}, admin)["id"].(string)
		testPostCreated(t, env, "/api/print-templates", map[string]any{"docType": "quotation", "name": "Penawaran", "isDefault": true,
			"footerNotes": "Harga berlaku 14 hari.", "columnsJson": []map[string]any{{"key": "description", "label": "Produk", "visible": true}, {"key": "total", "label": "Jumlah Rp", "visible": true}}}, admin)
		sales := testCreateUser(t, env, admin, "Manajer Jual", "mj.wf@sirkula.local", "JualPass123!", []string{"role-manajer_penjualan"}, both)
		q := testPostCreated(t, env, "/api/quotations", map[string]any{"branchId": "branch-jkt", "customerId": customer, "docDate": today, "validUntil": day(14),
			"lines": []map[string]any{{"itemId": item, "warehouseId": "wh-jkt-utama", "uomId": "uom-pcs", "qty": "2", "unitPrice": "150000.00"}}}, sales)
		out := testExpect(t, env, http.MethodGet, "/api/quotations/"+testField(t, q, "id")+"/print", nil, sales, http.StatusOK).Body.String()
		for _, want := range []string{"<th>Produk</th>", "Jumlah Rp", "Harga berlaku 14 hari.", "Terbilang"} {
			if !strings.Contains(out, want) {
				t.Fatalf("cetak penawaran tanpa %q: %s", want, out)
			}
		}

		// Template tidak bisa memunculkan harga pada dokumen tanpa harga.
		hidden := (&printtpl.Template{Columns: printtpl.DefaultColumns()}).LineTable(true, []printtpl.Line{{No: 1, Price: "150000", Total: "300000"}})
		if strings.Contains(hidden, "150000") || strings.Contains(hidden, "300000") {
			t.Fatalf("harga bocor: %s", hidden)
		}
	})

	t.Run("DOC06_Archive", func(t *testing.T) {
		rows := list("/api/archive/search?docType=purchase_order&q=Pemasok", finance)
		if len(rows) != 1 || rows[0]["docId"] != poID || rows[0]["amount"] != "1000000.00" {
			t.Fatalf("arsip: %+v", rows)
		}
		if got := list("/api/archive/search", sbyOnly); len(got) != 0 {
			t.Fatalf("cabang lain bocor: %+v", got)
		}
		testExpect(t, env, http.MethodGet, "/api/archive/search?branchId=branch-jkt", nil, sbyOnly, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/archive/search", nil, gudang, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/archive/export", nil, pembelian, http.StatusForbidden)
		csv := testExpect(t, env, http.MethodGet, "/api/archive/export?docType=purchase_order", nil, finance, http.StatusOK).Body.String()
		if !strings.Contains(csv, `'=HYPERLINK`) {
			t.Fatalf("formula tidak dinetralkan: %s", csv)
		}
		testExpect(t, env, http.MethodGet, "/api/archive/export?format=json", nil, finance, http.StatusOK)
		if got := scalar(`SELECT count(*)::text FROM audit_log WHERE action = 'archive_export'`); got != "2" {
			t.Fatalf("audit ekspor: %s", got)
		}
	})

	t.Run("RPT07_Pivot", func(t *testing.T) {
		lineID := testList(t, po, "lines")[0].(map[string]any)["id"].(string)
		gr := testPostCreated(t, env, "/api/goods-receipts", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-06", "postingDate": "2026-12-06", "vendorId": vendor,
			"poId": poID, "warehouseId": "wh-jkt-utama",
			"lines": []map[string]any{{"poLineId": lineID, "qtyReceived": "10"}},
		}, gudang)
		testDocPost(t, env, "/api/goods-receipts", gr, gudang, "gr-wf")
		bill := testPostCreated(t, env, "/api/vendor-bills", map[string]any{
			"branchId": "branch-jkt", "docDate": "2026-12-06", "postingDate": "2026-12-06", "vendorId": vendor,
			"vendorBillNo": "VB-WF", "poId": poID, "paymentTermId": "term-net30",
			"lines": []map[string]any{{"itemId": item, "uomId": "uom-pcs", "qty": "10", "unitPrice": "100000", "poLineId": lineID}},
		}, finance)
		testDocPost(t, env, "/api/vendor-bills", bill, finance, "vb-wf")

		pivot := func(query string, cookie *http.Cookie) map[string]any {
			t.Helper()
			return mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/reports/pivot?from=2026-01-01&to=2026-12-31&"+query, nil, cookie, nil), http.StatusOK)
		}
		p := pivot("source=purchases&rowDim=party&colDim=month&metric=amount", finance)
		if testField(t, p, "grandTotal") != "1000000.00" || len(testList(t, p, "rows")) != 1 {
			t.Fatalf("pivot pembelian: %+v", p)
		}
		if got := testSub(t, p, "columnTotals")["2026-12"]; got != "1000000.00" {
			t.Fatalf("total kolom: %+v", p)
		}
		pivot("source=stock&rowDim=category&colDim=branch&metric=qty", finance)
		pivot("source=gl&rowDim=account&colDim=rootType&metric=amount", finance)
		pivot("source=sales&rowDim=branch&colDim=month&metric=count", finance)
		if got := pivot("source=purchases&rowDim=branch&colDim=month&metric=count", sbyOnly); len(testList(t, got, "rows")) != 0 {
			t.Fatalf("cabang lain bocor: %+v", got)
		}
		testExpect(t, env, http.MethodGet, "/api/reports/pivot?source=purchases&branchId=branch-jkt", nil, sbyOnly, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/reports/pivot?source=gl&rowDim=account", nil, gudang, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/reports/pivot?source=stock&metric=amount", nil, gudang, http.StatusForbidden)
		testExpect(t, env, http.MethodGet, "/api/reports/pivot?source=purchases&rowDim=account", nil, finance, http.StatusBadRequest)
	})
}
