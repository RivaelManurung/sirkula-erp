package httpapi_test

import (
	"context"
	"net/http"
	"testing"

	"sirkula/api/internal/db"
)

type crmOpp struct {
	ID, LeadID, PartyID, SubjectName, Title, StageID, StageName, Value, Probability, WeightedValue string
	OwnerID, QuotationID, LossReason                                                               string
	Version                                                                                        int
}

type crmLead struct {
	ID, Name, Status, PartyID, OwnerID string
	Version                            int
}

type crmTarget struct {
	ID, PaidBaseAmount, CommissionAmount, AchievementPercent string
	Version                                                  int
}

func TestCRM(t *testing.T) {
	env := setupEnterpriseEnv(t, "f7crm", 54370)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ('period-2026-12', '2026-12', 'Desember 2026', DATE '2026-12-01', DATE '2026-12-31', 'open')
		ON CONFLICT (code) DO UPDATE SET status = 'open'`); err != nil {
		t.Fatalf("period: %v", err)
	}
	one := func(q string, args ...any) string {
		t.Helper()
		return testCount(t, pool, q, args...)
	}
	branchA := one(`SELECT id FROM branch WHERE code='JKT'`)
	branchB := one(`SELECT id FROM branch WHERE code<>'JKT' ORDER BY code LIMIT 1`)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, email, role, branch string) *http.Cookie {
		t.Helper()
		return testCreateUser(t, env, admin, name, email, "CrmTestPass123!", []string{one(`SELECT id FROM role WHERE code=$1`, role)}, []string{branch})
	}
	salesA := user("Sales Uji A", "sales.a.f7@sirkula.local", "sales", branchA)
	salesA2 := user("Sales Uji Dua", "sales.a2.f7@sirkula.local", "sales", branchA)
	mgr := user("Manajer Uji A", "mgr.a.f7@sirkula.local", "manajer_penjualan", branchA)
	mgrB := user("Manajer Uji B", "mgr.b.f7@sirkula.local", "manajer_penjualan", branchB)
	fin := user("Finance Uji", "fin.f7@sirkula.local", "finance", branchA)
	gudang := user("Gudang Uji", "gudang.f7@sirkula.local", "gudang", branchA)
	salesAID := one(`SELECT id FROM app_user WHERE email='sales.a.f7@sirkula.local'`)

	create := func(path string, body map[string]any) string {
		t.Helper()
		return testField(t, testPostCreated(t, env, path, body, admin), "id")
	}
	uomID := create("/api/uoms", map[string]any{"code": "PC7", "name": "Pieces F7", "isIntegerOnly": true, "active": true})
	svcItem := create("/api/items", map[string]any{"sku": "SKU-F7-S", "name": "Jasa F7", "itemType": "service", "baseUomId": uomID, "active": true})

	call := func(method, path string, body any, c *http.Cookie, want int, out any) {
		t.Helper()
		testData(t, env, method, path, body, c, want, out)
	}

	if rec := doJSON(t, env.router, "GET", "/api/crm/leads", nil, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth: %d", rec.Code)
	}

	leadBody := map[string]any{
		"branchId": branchA, "name": "Kontak Contoh", "companyName": "PT Contoh Sejahtera",
		"phone": "0812-0000-1111", "email": "beli@contoh.test", "npwp": "00.000.000.0-000.000", "source": "Pameran",
	}
	var lead crmLead

	t.Run("Izin", func(t *testing.T) {
		call("POST", "/api/crm/leads", leadBody, gudang, http.StatusForbidden, nil)
		call("POST", "/api/crm/stages", map[string]any{"name": "X", "probability": "10"}, salesA, http.StatusForbidden, nil)
		call("POST", "/api/crm/targets", map[string]any{}, salesA, http.StatusForbidden, nil)
		call("POST", "/api/crm/leads", leadBody, mgrB, http.StatusForbidden, nil)
	})

	t.Run("CRM01_Lead_Duplikat", func(t *testing.T) {
		call("POST", "/api/crm/leads", leadBody, salesA, http.StatusCreated, &lead)
		if lead.Status != "new" || lead.OwnerID != salesAID {
			t.Fatalf("lead: %+v", lead)
		}
		dup := map[string]any{"branchId": branchA, "name": "Orang Lain", "phone": "+62 812 0000 1111"}
		call("POST", "/api/crm/leads", dup, salesA2, http.StatusConflict, nil)
		var hits []struct {
			ID, Name  string
			MatchedOn []string
		}
		call("POST", "/api/crm/leads/check-duplicates", map[string]any{"name": "contoh sejahtera, CV"}, mgr, http.StatusOK, &hits)
		if len(hits) != 1 || hits[0].ID != lead.ID || hits[0].MatchedOn[0] != "nama" {
			t.Fatalf("duplikat nama: %+v", hits)
		}
		// Sales lain tahu ada duplikat tanpa melihat datanya.
		call("POST", "/api/crm/leads/check-duplicates", dup, salesA2, http.StatusOK, &hits)
		if len(hits) != 1 || hits[0].ID != "" || hits[0].Name == "PT Contoh Sejahtera" {
			t.Fatalf("data sales lain bocor: %+v", hits)
		}
		dup["allowDuplicate"] = true
		call("POST", "/api/crm/leads", dup, salesA2, http.StatusCreated, nil)

		var list []crmLead
		call("GET", "/api/crm/leads", nil, salesA, http.StatusOK, &list)
		if len(list) != 1 {
			t.Fatalf("sales hanya melihat miliknya: %+v", list)
		}
		call("GET", "/api/crm/leads", nil, mgrB, http.StatusOK, &list)
		if len(list) != 0 {
			t.Fatalf("cabang lain melihat lead: %+v", list)
		}
		call("GET", "/api/crm/leads?branchId="+branchA, nil, mgrB, http.StatusForbidden, nil)
		body := map[string]any{"name": "Ubah", "version": lead.Version}
		call("PUT", "/api/crm/leads/"+lead.ID, body, mgrB, http.StatusForbidden, nil)
		call("PUT", "/api/crm/leads/"+lead.ID, body, salesA2, http.StatusForbidden, nil)
	})

	var opp crmOpp
	t.Run("CRM05_Konversi_TanpaKetikUlang", func(t *testing.T) {
		call("POST", "/api/crm/opportunities", map[string]any{"leadId": lead.ID, "value": "5000000.00", "expectedCloseDate": "2027-01-15"}, salesA, http.StatusCreated, &opp)
		if opp.Title != "PT Contoh Sejahtera" || opp.SubjectName != "PT Contoh Sejahtera" || opp.OwnerID != salesAID ||
			opp.Probability != "10.00" || opp.WeightedValue != "500000.00" {
			t.Fatalf("peluang tidak diturunkan dari lead: %+v", opp)
		}
		call("GET", "/api/crm/opportunities/"+opp.ID, nil, salesA2, http.StatusForbidden, nil)
		call("GET", "/api/crm/opportunities/"+opp.ID, nil, mgrB, http.StatusForbidden, nil)

		quote := map[string]any{"docDate": "2026-12-12", "lines": []map[string]any{{"itemId": svcItem, "uomId": uomID, "qty": "1", "unitPrice": "5000000.00"}}}
		call("POST", "/api/crm/opportunities/"+opp.ID+"/quotation", quote, mgrB, http.StatusForbidden, nil)
		var q struct {
			ID, CustomerID, CustomerName, GrandTotal, Status string
		}
		call("POST", "/api/crm/opportunities/"+opp.ID+"/quotation", quote, salesA, http.StatusCreated, &q)
		if q.CustomerName != "PT Contoh Sejahtera" || q.GrandTotal != "5000000.00" || q.Status != "draft" {
			t.Fatalf("penawaran: %+v", q)
		}
		call("POST", "/api/crm/opportunities/"+opp.ID+"/quotation", quote, salesA, http.StatusConflict, nil)
		if got := one(`SELECT count(*) FROM party WHERE name='PT Contoh Sejahtera'`); got != "1" {
			t.Fatalf("pelanggan ganda: %s", got)
		}
		if got := one(`SELECT c.name||'|'||c.phone||'|'||c.email||'|'||p.npwp FROM party p JOIN party_contact c ON c.party_id=p.id WHERE p.id=$1`, q.CustomerID); got != "Kontak Contoh|0812-0000-1111|beli@contoh.test|00.000.000.0-000.000" {
			t.Fatalf("data pelanggan tidak diturunkan: %s", got)
		}
		call("GET", "/api/crm/opportunities/"+opp.ID, nil, salesA, http.StatusOK, &opp)
		if opp.QuotationID != q.ID || opp.PartyID != q.CustomerID || opp.StageName != "Penawaran" || opp.Probability != "50.00" {
			t.Fatalf("peluang setelah penawaran: %+v", opp)
		}
		var converted crmLead
		call("POST", "/api/crm/leads/"+lead.ID+"/customer", map[string]any{}, salesA, http.StatusOK, &converted)
		if converted.Status != "converted" || converted.PartyID != q.CustomerID {
			t.Fatalf("lead: %+v", converted)
		}
	})

	t.Run("CRM03_Aktivitas", func(t *testing.T) {
		var a struct {
			ID, PartyID, BranchID string
			Done                  bool
			Version               int
		}
		body := map[string]any{"type": "call", "subject": "Telepon tindak lanjut", "opportunityId": opp.ID, "dueDate": "2026-12-20", "remindDate": "2026-12-19"}
		call("POST", "/api/crm/activities", body, mgrB, http.StatusForbidden, nil)
		call("POST", "/api/crm/activities", body, salesA, http.StatusCreated, &a)
		if a.PartyID != opp.PartyID || a.BranchID != branchA {
			t.Fatalf("tautan aktivitas: %+v", a)
		}
		var list []map[string]any
		call("GET", "/api/crm/activities?due=reminder&today=2026-12-19", nil, salesA, http.StatusOK, &list)
		if len(list) != 1 {
			t.Fatalf("pengingat: %+v", list)
		}
		call("PUT", "/api/crm/activities/"+a.ID, map[string]any{"type": "call", "subject": "Selesai", "done": true, "version": a.Version}, salesA, http.StatusOK, &a)
		call("GET", "/api/crm/activities?due=overdue&today=2026-12-26", nil, salesA, http.StatusOK, &list)
		if len(list) != 0 || !a.Done {
			t.Fatalf("aktivitas selesai masih jatuh tempo: %+v", list)
		}
	})

	t.Run("CRM02_Tahap_CRM08_Forecast", func(t *testing.T) {
		var stages []struct {
			ID, Name, Kind, Probability string
			Version                     int
		}
		call("GET", "/api/crm/stages", nil, salesA, http.StatusOK, &stages)
		if len(stages) != 6 {
			t.Fatalf("tahap awal: %+v", stages)
		}
		id := map[string]string{}
		for _, s := range stages {
			id[s.Name] = s.ID
		}
		add := func(title, value, stage string) crmOpp {
			t.Helper()
			var o crmOpp
			call("POST", "/api/crm/opportunities", map[string]any{"branchId": branchA, "partyId": opp.PartyID, "title": title, "value": value, "stageId": id[stage], "expectedCloseDate": "2027-03-01"}, mgr, http.StatusCreated, &o)
			return o
		}
		add("F1", "1000000.10", "Prospek")    // 10% = 100000.01
		add("F2", "333333.33", "Kualifikasi") // 25% = 83333.33
		add("F3", "0.05", "Negosiasi")        // 75% = 0.0375 -> 0.04
		lost := add("F4", "9000000.00", "Prospek")

		move := "/api/crm/opportunities/" + lost.ID + "/move"
		call("POST", move, map[string]any{"stageId": id["Kalah"], "version": lost.Version}, mgr, http.StatusBadRequest, nil)
		call("POST", move, map[string]any{"stageId": id["Kalah"], "lossReason": "Harga", "version": lost.Version}, mgrB, http.StatusForbidden, nil)
		call("POST", move, map[string]any{"stageId": id["Kalah"], "lossReason": "Harga", "version": lost.Version}, mgr, http.StatusOK, &lost)
		if lost.LossReason != "Harga" || lost.Probability != "0.00" {
			t.Fatalf("kalah: %+v", lost)
		}
		call("POST", move, map[string]any{"stageId": id["Prospek"], "version": 1}, mgr, http.StatusConflict, nil)

		var f struct {
			Count                     int
			TotalValue, WeightedValue string
			Stages                    []struct{ StageName, WeightedValue string }
		}
		call("GET", "/api/crm/forecast?from=2027-03-01&to=2027-03-31", nil, mgr, http.StatusOK, &f)
		if f.Count != 3 || f.TotalValue != "1333333.48" || f.WeightedValue != "183333.38" || len(f.Stages) != 3 || f.Stages[0].WeightedValue != "100000.01" {
			t.Fatalf("forecast: %+v", f)
		}
		call("GET", "/api/crm/forecast?branchId="+branchA, nil, mgrB, http.StatusForbidden, nil)
		call("GET", "/api/crm/forecast", nil, mgrB, http.StatusOK, &f)
		if f.Count != 0 || f.WeightedValue != "0.00" {
			t.Fatalf("forecast cabang lain: %+v", f)
		}

		// Probabilitas tahap bisa diatur; tahap terpakai tidak bisa dinonaktifkan.
		call("PUT", "/api/crm/stages/"+id["Negosiasi"], map[string]any{"name": "Negosiasi", "sortOrder": 40, "probability": "80", "active": false, "version": 1}, mgr, http.StatusConflict, nil)
		call("PUT", "/api/crm/stages/"+id["Negosiasi"], map[string]any{"name": "Nego", "sortOrder": 40, "probability": "80", "version": 1}, mgr, http.StatusOK, nil)
		call("POST", "/api/crm/stages", map[string]any{"name": "Demo", "sortOrder": 35, "probability": "60"}, mgr, http.StatusCreated, nil)
	})

	t.Run("CRM07_Komisi_FakturLunas", func(t *testing.T) {
		tb := map[string]any{"branchId": branchA, "userId": salesAID, "periodStart": "2026-12-01", "periodEnd": "2026-12-31", "targetAmount": "10000000.00", "commissionPercent": "2.5"}
		var target crmTarget
		call("POST", "/api/crm/targets", tb, mgrB, http.StatusForbidden, nil)
		call("POST", "/api/crm/targets", tb, mgr, http.StatusCreated, &target)
		call("POST", "/api/crm/targets", tb, mgr, http.StatusConflict, nil)

		taxID := one(`SELECT c.id FROM tax_code c JOIN tax_rate r ON r.tax_code_id=c.id
			WHERE c.active AND NOT c.price_inclusive AND r.rate_percent > 0 AND r.effective_from <= DATE '2026-12-10'
			AND c.code ILIKE '%PPN%' ORDER BY c.code LIMIT 1`)
		invoice := func(price, tax string) (string, string) {
			t.Helper()
			si := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
				"branchId": branchA, "customerId": opp.PartyID, "docDate": "2026-12-10", "postingDate": "2026-12-10", "salespersonId": salesAID,
				"lines": []map[string]any{{"itemId": svcItem, "uomId": uomID, "qty": "1", "unitPrice": price, "taxCodeId": tax}},
			}, fin)
			id := testField(t, si, "id")
			testPostIdem(t, env, "/api/sales-invoices/"+id+"/post", map[string]any{"version": testInt(t, si, "version")}, fin, "f7c-si-"+id)
			return id, one(`SELECT amount_receivable FROM sales_invoice WHERE id=$1`, id)
		}
		bank := one(`SELECT id FROM bank_account WHERE code='BANK-JKT'`)
		pay := func(invID, amount, key string) map[string]any {
			t.Helper()
			r := testPostCreated(t, env, "/api/customer-receipts", map[string]any{
				"branchId": branchA, "customerId": opp.PartyID, "kind": "receipt", "bankAccountId": bank,
				"docDate": "2026-12-20", "postingDate": "2026-12-20", "amount": amount,
				"allocations": []map[string]any{{"invoiceId": invID, "amount": amount}},
			}, fin)
			return testPostIdem(t, env, "/api/customer-receipts/"+testField(t, r, "id")+"/post", map[string]any{"version": testInt(t, r, "version")}, fin, key)
		}
		get := func() crmTarget {
			t.Helper()
			var list []crmTarget
			call("GET", "/api/crm/targets", nil, salesA, http.StatusOK, &list)
			if len(list) != 1 {
				t.Fatalf("target: %+v", list)
			}
			return list[0]
		}

		inv1, due1 := invoice("1234567.89", "")
		inv2, _ := invoice("1000000.00", "")
		invoice("7000000.00", "") // belum dibayar
		if got := get(); got.PaidBaseAmount != "0.00" || got.CommissionAmount != "0.00" {
			t.Fatalf("faktur belum lunas ikut dihitung: %+v", got)
		}
		pay(inv1, due1, "f7c-r1")
		pay(inv2, "400000.00", "f7c-r2")
		if got := get(); got.PaidBaseAmount != "1234567.89" || got.CommissionAmount != "30864.20" || got.AchievementPercent != "12.35" {
			t.Fatalf("komisi faktur lunas: %+v", got)
		}
		rest := pay(inv2, "600000.00", "f7c-r3")
		if got := get(); got.PaidBaseAmount != "2234567.89" || got.CommissionAmount != "55864.20" {
			t.Fatalf("komisi setelah pelunasan: %+v", got)
		}
		// Faktur berpajak: dasar komisi di luar PPN.
		inv4, due4 := invoice("100000.00", taxID)
		if due4 == "100000.00" {
			t.Fatalf("pajak tidak terhitung: %s", due4)
		}
		pay(inv4, due4, "f7c-r4")
		if got := get(); got.PaidBaseAmount != "2334567.89" {
			t.Fatalf("dasar komisi memuat pajak: %+v", got)
		}
		// Pembatalan penerimaan mencabut komisinya.
		testPostIdem(t, env, "/api/customer-receipts/"+testField(t, rest, "id")+"/cancel", map[string]any{"version": testInt(t, rest, "version"), "reason": "salah"}, fin, "f7c-r3x")
		if got := get(); got.PaidBaseAmount != "1334567.89" {
			t.Fatalf("komisi setelah batal terima: %+v", got)
		}
		var invoices []struct{ ID, BaseAmount string }
		call("GET", "/api/crm/targets/"+target.ID+"/invoices", nil, salesA, http.StatusOK, &invoices)
		if len(invoices) != 2 {
			t.Fatalf("rincian: %+v", invoices)
		}
		call("GET", "/api/crm/targets/"+target.ID+"/invoices", nil, salesA2, http.StatusForbidden, nil)
		var none []crmTarget
		call("GET", "/api/crm/targets", nil, gudang, http.StatusOK, &none)
		if len(none) != 0 {
			t.Fatalf("gudang melihat komisi: %+v", none)
		}
	})

	t.Run("CRM04_Pelanggan360", func(t *testing.T) {
		var c struct {
			Name, Outstanding string
			Documents         []struct{ DocType string }
			Invoices          []struct{ Outstanding string }
			Opportunities     []crmOpp
			Activities        []map[string]any
			Contacts          []map[string]any
		}
		call("GET", "/api/crm/customers/"+opp.PartyID, nil, mgr, http.StatusOK, &c)
		kinds := map[string]int{}
		for _, d := range c.Documents {
			kinds[d.DocType]++
		}
		if kinds["quotation"] != 1 || kinds["sales_invoice"] != 4 || kinds["customer_receipt"] != 4 || len(c.Invoices) != 4 ||
			c.Outstanding != "7600000.00" || len(c.Opportunities) != 5 || len(c.Activities) != 1 || len(c.Contacts) != 1 {
			t.Fatalf("360: kinds=%v outstanding=%s opp=%d act=%d", kinds, c.Outstanding, len(c.Opportunities), len(c.Activities))
		}
		call("GET", "/api/crm/customers/"+opp.PartyID, nil, mgrB, http.StatusForbidden, nil)
		// Sales lain tidak melihat penawaran, faktur, dan peluang milik sales pertama.
		call("GET", "/api/crm/customers/"+opp.PartyID, nil, salesA2, http.StatusOK, &c)
		if len(c.Invoices) != 0 || len(c.Opportunities) != 0 || len(c.Documents) != 0 {
			t.Fatalf("360 sales lain: docs=%+v invoices=%+v", c.Documents, c.Invoices)
		}
		// Gudang tidak punya izin faktur: tagihan tidak ikut.
		call("GET", "/api/crm/customers/"+opp.PartyID, nil, gudang, http.StatusOK, &c)
		if len(c.Invoices) != 0 || c.Outstanding != "0.00" {
			t.Fatalf("360 tanpa izin faktur: %+v", c)
		}
	})
}
