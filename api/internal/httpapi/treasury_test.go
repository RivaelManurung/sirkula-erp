package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func treasuryList(t *testing.T, env *testEnv, path string, cookie *http.Cookie) []map[string]any {
	t.Helper()
	rec := testExpect(t, env, http.MethodGet, path, nil, cookie, http.StatusOK)
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v: %s", path, err, rec.Body.String())
	}
	return out.Data
}

func treasuryRows(t *testing.T, env *testEnv, method, path string, body any, cookie *http.Cookie) []map[string]any {
	t.Helper()
	rec := testExpect(t, env, method, path, body, cookie, http.StatusOK)
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v: %s", path, err, rec.Body.String())
	}
	return out.Data
}

func treasuryWant(t *testing.T, m map[string]any, key, want string) {
	t.Helper()
	if got := testField(t, m, key); got != want {
		t.Fatalf("%s: want %q got %q (%v)", key, want, got, m)
	}
}

func TestTreasuryFinance(t *testing.T) {
	env := setupEnterpriseEnv(t, "finance", 54361)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	now := time.Now().UTC()
	today := now.Format("2006-01-02")
	period := now.Format("2006-01")
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthEnd := monthStart.AddDate(0, 1, -1).Format("2006-01-02")
	_ = doCoreReq(t, env.router, http.MethodPost, "/api/periods", map[string]any{
		"code": period, "name": "Periode " + period, "startDate": monthStart.Format("2006-01-02"), "endDate": monthEnd,
	}, admin, nil)

	branches := treasuryList(t, env, "/api/branches", admin)
	branchA, branchB := testField(t, branches[0], "id"), testField(t, branches[1], "id")

	user := func(name, email, role string, br ...string) *http.Cookie {
		return testCreateUser(t, env, admin, name, email, "PassAman123!", []string{role}, br)
	}
	finA := user("Finance A", "f6-fin-a@sirkula.local", "role-finance", branchA)
	accA := user("Akuntan A", "f6-acc-a@sirkula.local", "role-akuntan", branchA)
	accB := user("Akuntan B", "f6-acc-b@sirkula.local", "role-akuntan", branchB)
	owner := user("Pemilik", "f6-owner@sirkula.local", "role-pemilik", branchA, branchB)
	both := testCreateUser(t, env, admin, "Rangkap", "f6-both@sirkula.local", "PassAman123!", []string{"role-finance", "role-pemilik"}, []string{branchA})
	sales := user("Sales", "f6-sales@sirkula.local", "role-sales", branchA)

	// Akun dari COA bawaan menurut jenisnya.
	accounts := treasuryList(t, env, "/api/accounts", admin)
	pick := func(rootType, accountType string, skip ...string) string {
		for _, a := range accounts {
			if a["isGroup"] == true || a["rootType"] != rootType || (accountType != "" && a["accountType"] != accountType) {
				continue
			}
			id := a["id"].(string)
			used := false
			for _, s := range skip {
				used = used || s == id
			}
			if !used {
				return id
			}
		}
		t.Fatalf("akun %s/%s tidak ada", rootType, accountType)
		return ""
	}
	expense := pick("expense", "expense")
	expense2 := pick("expense", "expense", expense)
	income := pick("income", "")
	bank := pick("asset", "bank")
	liability := pick("liability", "interbranch")

	journal := func(debit, credit, amount string, want int) {
		t.Helper()
		draft := testPostCreated(t, env, "/api/journals", map[string]any{
			"branchId": branchA, "docDate": today, "postingDate": today, "memo": "uji",
			"lines": []map[string]any{{"accountId": debit, "debit": amount, "credit": "0"}, {"accountId": credit, "debit": "0", "credit": amount}},
		}, admin)
		testExpect(t, env, http.MethodPost, "/api/journals/"+testField(t, draft, "id")+"/post", map[string]any{"version": testInt(t, draft, "version")}, admin, want)
	}
	journalCount := func() int {
		return len(treasuryList(t, env, "/api/journals?status=draft&limit=200", admin))
	}

	t.Run("FIN-15 jurnal berulang membuat draft idempoten", func(t *testing.T) {
		body := map[string]any{
			"name": "Sewa", "branchId": branchA, "kind": "accrual", "frequency": "monthly", "nextRunDate": today,
			"lines": []map[string]any{{"accountId": expense, "debit": "1500000.55", "credit": "0"}, {"accountId": liability, "debit": "0", "credit": "1500000.55"}},
		}
		testExpect(t, env, http.MethodPost, "/api/recurring-journals", body, sales, http.StatusForbidden)
		testExpect(t, env, http.MethodPost, "/api/recurring-journals", body, accB, http.StatusForbidden)
		tmpl := testPostCreated(t, env, "/api/recurring-journals", body, accA)
		treasuryWant(t, tmpl, "totalAmount", "1500000.55")
		if len(treasuryList(t, env, "/api/recurring-journals", accB)) != 0 {
			t.Fatal("cabang lain tidak boleh melihat template")
		}
		testExpect(t, env, http.MethodGet, "/api/recurring-journals/"+testField(t, tmpl, "id"), nil, accB, http.StatusForbidden)

		unbalanced := map[string]any{"name": "x", "branchId": branchA, "frequency": "monthly", "nextRunDate": today,
			"lines": []map[string]any{{"accountId": expense, "debit": "10"}, {"accountId": liability, "credit": "9.99"}}}
		testExpect(t, env, http.MethodPost, "/api/recurring-journals", unbalanced, accA, http.StatusBadRequest)

		before := journalCount()
		run := map[string]any{"branchId": branchA, "asOfDate": today}
		testExpect(t, env, http.MethodPost, "/api/recurring-journals/run", run, finA, http.StatusForbidden)
		if n := len(treasuryRows(t, env, http.MethodPost, "/api/recurring-journals/run", run, accA)); n != 1 {
			t.Fatalf("want 1 run got %d", n)
		}
		if n := len(treasuryRows(t, env, http.MethodPost, "/api/recurring-journals/run", run, accA)); n != 0 {
			t.Fatalf("run kedua harus kosong, got %d", n)
		}
		if journalCount() != before+1 {
			t.Fatalf("harus tepat satu draft baru")
		}
		// Draft belum masuk ledger, tetapi bisa diposting seimbang lewat Jurnal Umum.
		for _, d := range treasuryList(t, env, "/api/journals?status=draft&limit=200", admin) {
			testExpect(t, env, http.MethodPost, "/api/journals/"+testField(t, d, "id")+"/post", map[string]any{"version": testInt(t, d, "version")}, accA, http.StatusOK)
		}
	})

	t.Run("FIN-27 pengakuan tepat sampai sen", func(t *testing.T) {
		start := monthStart
		s := testPostCreated(t, env, "/api/deferred-schedules", map[string]any{
			"name": "Langganan", "kind": "revenue", "branchId": branchA, "totalAmount": "100.00",
			"startDate": start.Format("2006-01-02"), "endDate": start.AddDate(0, 3, -1).Format("2006-01-02"),
			"deferredAccountId": liability, "targetAccountId": income,
		}, accA)
		if testInt(t, s, "totalPeriods") != 3 {
			t.Fatalf("periods: %v", s)
		}
		recognize := func(month time.Time) []map[string]any {
			return treasuryRows(t, env, http.MethodPost, "/api/deferred-schedules/recognize",
				map[string]any{"branchId": branchA, "period": month.Format("2006-01")}, accA)
		}
		r1 := recognize(start)
		treasuryWant(t, r1[0], "amount", "33.33")
		if len(recognize(start)) != 0 {
			t.Fatal("pengakuan ulang harus kosong")
		}
		// Bulan kedua dilewati: bulan ketiga mengambil seluruh sisa.
		r3 := recognize(start.AddDate(0, 2, 0))
		treasuryWant(t, r3[0], "amount", "66.67")
		// C-17: selama jurnal masih draft, recognizedAmount belum bertambah dan status belum completed.
		gotDraft := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/deferred-schedules/"+testField(t, s, "id"), nil, accA, nil), http.StatusOK)
		treasuryWant(t, gotDraft, "recognizedAmount", "0.00")
		if testField(t, gotDraft, "status") == "completed" {
			t.Fatalf("C-17: schedule should not be completed while journals are draft: %v", gotDraft)
		}
		// Pastikan periode bulan ketiga tersedia lalu posting kedua draft pengakuan.
		m3 := start.AddDate(0, 2, 0)
		m3End := m3.AddDate(0, 1, -1)
		_ = doCoreReq(t, env.router, http.MethodPost, "/api/periods", map[string]any{
			"code": m3.Format("2006-01"), "name": m3.Format("Jan 2006"),
			"startDate": m3.Format("2006-01-02"), "endDate": m3End.Format("2006-01-02"),
		}, admin, nil)
		for _, d := range treasuryList(t, env, "/api/journals?status=draft&limit=200", admin) {
			testExpect(t, env, http.MethodPost, "/api/journals/"+testField(t, d, "id")+"/post", map[string]any{"version": testInt(t, d, "version")}, accA, http.StatusOK)
		}
		got := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/deferred-schedules/"+testField(t, s, "id"), nil, accA, nil), http.StatusOK)
		treasuryWant(t, got, "recognizedAmount", "100.00")
		treasuryWant(t, got, "status", "completed")
		testExpect(t, env, http.MethodGet, "/api/deferred-schedules/"+testField(t, s, "id"), nil, accB, http.StatusForbidden)
	})

	t.Run("FIN-16 anggaran blokir benar-benar menolak posting", func(t *testing.T) {
		body := map[string]any{"fiscalYearId": "fy-2026", "branchId": branchA, "accountId": expense2, "annualAmount": "1000.00", "controlMode": "block"}
		if now.Year() != 2026 {
			t.Skip("tahun buku bawaan hanya 2026")
		}
		testExpect(t, env, http.MethodPost, "/api/budgets", body, accB, http.StatusForbidden)
		company := map[string]any{"fiscalYearId": "fy-2026", "accountId": expense2, "annualAmount": "1", "controlMode": "warn"}
		testExpect(t, env, http.MethodPost, "/api/budgets", company, accA, http.StatusForbidden)
		testExpect(t, env, http.MethodPost, "/api/budgets", map[string]any{"fiscalYearId": "fy-2026", "branchId": branchA, "accountId": income, "annualAmount": "1", "controlMode": "block"}, accA, http.StatusBadRequest)
		b := testPostCreated(t, env, "/api/budgets", body, accA)

		journal(expense2, bank, "900.00", http.StatusOK)
		journal(expense2, bank, "100.01", http.StatusConflict)
		journal(expense2, bank, "100.00", http.StatusOK)
		rows := treasuryList(t, env, "/api/budgets/vs-actual?accountId="+expense2, accA)
		treasuryWant(t, rows[0], "actualAmount", "1000.00")
		treasuryWant(t, rows[0], "variance", "0.00")
		treasuryWant(t, rows[0], "status", "ok")

		// Mode peringatan: posting lolos, laporan menandai.
		testExpect(t, env, http.MethodPut, "/api/budgets/"+testField(t, b, "id"), map[string]any{"controlMode": "warn"}, accA, http.StatusOK)
		journal(expense2, bank, "0.01", http.StatusOK)
		rows = treasuryList(t, env, "/api/budgets/vs-actual?accountId="+expense2, accA)
		treasuryWant(t, rows[0], "status", "warn")
		if len(treasuryList(t, env, "/api/budgets/vs-actual", accB)) != 0 {
			t.Fatal("anggaran cabang A tidak boleh terlihat cabang B")
		}
	})

	cust := testPostCreated(t, env, "/api/parties", map[string]any{"code": "F6-C1", "name": "Pelanggan F6", "isCustomer": true}, admin)
	custID := testField(t, cust, "id")
	uoms := treasuryList(t, env, "/api/uoms", admin)
	uom := testField(t, uoms[0], "id")
	item := testPostCreated(t, env, "/api/items", map[string]any{"sku": "F6-JASA", "name": "Jasa F6", "itemType": "service", "baseUomId": uom}, admin)
	invoice := func(price string) string {
		t.Helper()
		si := testPostCreated(t, env, "/api/sales-invoices", map[string]any{
			"branchId": branchA, "customerId": custID, "docDate": today, "postingDate": today,
			"lines": []map[string]any{{"itemId": testField(t, item, "id"), "uomId": uom, "qty": "1", "unitPrice": price}},
		}, finA)
		id := testField(t, si, "id")
		testPost(t, env, "/api/sales-invoices/"+id+"/post", map[string]any{"version": testInt(t, si, "version")}, finA)
		return id
	}

	t.Run("FIN-19 penghapusan piutang dengan pemisahan tugas", func(t *testing.T) {
		inv := invoice("500000.00")
		body := map[string]any{"salesInvoiceId": inv, "postingDate": today, "reason": "Pelanggan pailit", "expenseAccountId": expense}
		testExpect(t, env, http.MethodPost, "/api/bad-debt-writeoffs", body, sales, http.StatusForbidden)
		testExpect(t, env, http.MethodPost, "/api/bad-debt-writeoffs", body, accB, http.StatusForbidden)
		w := testPostCreated(t, env, "/api/bad-debt-writeoffs", body, both)
		id := testField(t, w, "id")
		amount := testField(t, w, "amount")
		base := "/api/bad-debt-writeoffs/" + id
		// Belum disetujui: tidak bisa diposting. Pengaju tidak boleh menyetujui (AC-10).
		testExpect(t, env, http.MethodPost, base+"/post", map[string]any{"version": 1}, finA, http.StatusConflict)
		testExpect(t, env, http.MethodPost, base+"/approve", map[string]any{"version": 1}, both, http.StatusForbidden)
		testExpect(t, env, http.MethodPost, base+"/approve", map[string]any{"version": 1}, finA, http.StatusForbidden)
		testExpect(t, env, http.MethodPost, base+"/cancel", map[string]any{"version": 1, "reason": "ulang"}, finA, http.StatusOK)

		w = testPostCreated(t, env, "/api/bad-debt-writeoffs", body, finA)
		base = "/api/bad-debt-writeoffs/" + testField(t, w, "id")
		testPost(t, env, base+"/approve", map[string]any{"version": 1}, owner)
		posted := testPost(t, env, base+"/post", map[string]any{"version": 2}, finA)
		treasuryWant(t, posted, "status", "posted")
		again := testPost(t, env, base+"/post", map[string]any{"version": 2}, finA)
		treasuryWant(t, again, "journalId", testField(t, posted, "journalId"))
		testExpect(t, env, http.MethodPost, "/api/bad-debt-writeoffs", body, finA, http.StatusConflict) // sisa 0
		testInvariantsOK(t, env, admin)

		si := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/sales-invoices/"+inv, nil, admin, nil), http.StatusOK)
		testExpect(t, env, http.MethodPost, "/api/sales-invoices/"+inv+"/cancel", map[string]any{"version": testInt(t, si, "version"), "reason": "x"}, finA, http.StatusConflict)

		testPost(t, env, base+"/cancel", map[string]any{"version": 3, "reason": "Pelanggan membayar"}, finA)
		testInvariantsOK(t, env, admin)
		w2 := testPostCreated(t, env, "/api/bad-debt-writeoffs", body, finA)
		treasuryWant(t, w2, "amount", amount)
	})

	t.Run("FIN-20 dan FIN-21 giro dan proyeksi kas", func(t *testing.T) {
		invoice("300000.00")
		banks := treasuryList(t, env, "/api/bank-accounts?branchId="+branchA, admin)
		before := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/reports/cash-projection?branchId="+branchA, nil, finA, nil), http.StatusOK)
		body := map[string]any{"number": "BG-001", "branchId": branchA, "partyId": custID, "chequeDate": today,
			"dueDate": now.AddDate(0, 0, 14).Format("2006-01-02"), "amount": "100000.25"}
		c := testPostCreated(t, env, "/api/post-dated-cheques", body, finA)
		testExpect(t, env, http.MethodPost, "/api/post-dated-cheques", body, finA, http.StatusConflict)
		// Giro memindahkan jadwal uang masuk, tidak menambah total.
		after := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/reports/cash-projection?branchId="+branchA, nil, finA, nil), http.StatusOK)
		treasuryWant(t, after, "totalInflow", testField(t, before, "totalInflow"))
		testExpect(t, env, http.MethodGet, "/api/reports/cash-projection?branchId="+branchA, nil, accB, http.StatusForbidden)

		base := "/api/post-dated-cheques/" + testField(t, c, "id")
		testExpect(t, env, http.MethodPost, base+"/clear", map[string]any{"version": 1, "date": today}, finA, http.StatusConflict)
		testExpect(t, env, http.MethodPost, base+"/deposit", map[string]any{"version": 1, "date": today}, finA, http.StatusBadRequest)
		testExpect(t, env, http.MethodGet, base, nil, accB, http.StatusForbidden)
		dep := testPost(t, env, base+"/deposit", map[string]any{"version": 1, "date": today, "bankAccountId": testField(t, banks[0], "id")}, finA)
		treasuryWant(t, dep, "status", "deposited")
		testExpect(t, env, http.MethodPost, base+"/bounce", map[string]any{"version": 2, "date": today}, finA, http.StatusBadRequest)
		bounced := testPost(t, env, base+"/bounce", map[string]any{"version": 2, "date": today, "reason": "Saldo tidak cukup"}, finA)
		treasuryWant(t, bounced, "status", "bounced")
	})

	t.Run("FIN-17 dan FIN-18 kurs dan revaluasi", func(t *testing.T) {
		testExpect(t, env, http.MethodPost, "/api/exchange-rates", map[string]any{"currencyCode": "USD", "rateDate": today, "rate": "1.123456789"}, accA, http.StatusBadRequest)
		testExpect(t, env, http.MethodPost, "/api/exchange-rates", map[string]any{"currencyCode": "USD", "rateDate": today, "rate": "16000"}, finA, http.StatusForbidden)
		r := testPostCreated(t, env, "/api/exchange-rates", map[string]any{"currencyCode": "USD", "rateDate": today, "rate": "16250.12345678"}, accA)
		treasuryWant(t, r, "rate", "16250.12345678")
		latest := mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, "/api/exchange-rates/latest?currency=USD", nil, accA, nil), http.StatusOK)
		treasuryWant(t, latest, "rate", "16250.12345678")

		journal(bank, income, "1600000.00", http.StatusOK)
		balanceOf := func() string {
			for _, row := range treasuryList(t, env, "/api/fx/revaluations", accA) {
				return testField(t, row, "totalFxDiff")
			}
			return ""
		}
		// Saldo bank cabang A sebelum revaluasi.
		bankBefore := treasuryBankBalance(t, env, bank, branchA)
		body := map[string]any{"branchId": branchA, "period": period, "currencyCode": "USD", "gainLossAccountId": expense,
			"balances": []map[string]any{{"accountId": bank, "amountCurrency": "1000.37"}}}
		testExpect(t, env, http.MethodPost, "/api/fx/revaluations/run", body, accB, http.StatusForbidden)
		first := testPost(t, env, "/api/fx/revaluations/run", body, accA)
		// 1000,37 x 16250,12345678 = 16256136.00... dibulatkan 2 desimal.
		details := testList(t, first, "details")
		treasuryWant(t, details[0].(map[string]any), "revaluedAmount", "16256136.00")
		if got := treasuryBankBalance(t, env, bank, branchA); got != "16256136.00" {
			t.Fatalf("saldo bank setelah revaluasi %s (sebelum %s)", got, bankBefore)
		}
		second := testPost(t, env, "/api/fx/revaluations/run", body, accA)
		if second["alreadyRun"] != true || second["id"] != first["id"] || balanceOf() != testField(t, first, "totalFxDiff") {
			t.Fatalf("revaluasi harus idempoten: %v", second)
		}

		// Selisih terealisasi pada piutang: kurs naik menambah piutang, idempoten per referensi.
		inv := invoice("160000.00")
		var accountID string
		for _, oi := range treasuryList(t, env, "/api/open-items?targetId="+inv, admin) {
			accountID = testField(t, oi, "accountId")
		}
		diff := map[string]any{"branchId": branchA, "postingDate": today, "currencyCode": "USD", "reference": "PL-1",
			"accountId": accountID, "partyId": custID, "targetType": "sales_invoice", "targetId": inv,
			"amountCurrency": "10", "originalRate": "16000", "settlementRate": "16100.5", "gainLossAccountId": expense}
		res := testPost(t, env, "/api/fx/realized-diff", diff, accA)
		treasuryWant(t, res, "gainAmount", "1005.00")
		res2 := testPost(t, env, "/api/fx/realized-diff", diff, accA)
		treasuryWant(t, res2, "journalId", testField(t, res, "journalId"))
		diff["settlementRate"] = "16200"
		testExpect(t, env, http.MethodPost, "/api/fx/realized-diff", diff, accA, http.StatusConflict)
		testInvariantsOK(t, env, admin)

		// Revaluasi piutang valas menjaga open item = buku besar (INV-T07).
		eur := testPost(t, env, "/api/fx/revaluations/run", map[string]any{"branchId": branchA, "period": period, "currencyCode": "EUR",
			"closingRate": "18000", "gainLossAccountId": expense, "balances": []map[string]any{{"accountId": accountID, "partyId": custID,
				"targetType": "sales_invoice", "targetId": inv, "amountCurrency": "10"}}}, accA)
		treasuryWant(t, eur, "totalFxDiff", "18995.00") // 180.000 - (160.000 + 1.005)
		testInvariantsOK(t, env, admin)
	})
}

// f6fBankBalance membaca saldo GL akun per cabang langsung dari database.
func treasuryBankBalance(t *testing.T, env *testEnv, accountID, branchID string) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, env.migConn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var out string
	if err := conn.QueryRow(ctx, `SELECT COALESCE(sum(debit - credit), 0)::numeric(20,2)::text FROM journal_line WHERE account_id = $1 AND branch_id = $2`,
		accountID, branchID).Scan(&out); err != nil {
		t.Fatalf("saldo: %v", err)
	}
	return out
}
