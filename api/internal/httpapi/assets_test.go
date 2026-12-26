package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestFixedAssets(t *testing.T) {
	env := setupEnterpriseEnv(t, "assets", 54360)
	ctx := context.Background()
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)

	mig, err := pgx.Connect(ctx, env.migConn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = mig.Close(context.Background()) })

	get := func(path string) map[string]any {
		t.Helper()
		return mustDataMap(t, doCoreReq(t, env.router, http.MethodGet, path, nil, admin, nil), http.StatusOK)
	}
	list := func(path string) []map[string]any {
		t.Helper()
		rec := testExpect(t, env, http.MethodGet, path, nil, admin, http.StatusOK)
		var out struct{ Data []map[string]any }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out.Data
	}
	want := func(m map[string]any, key, value string) {
		t.Helper()
		if got, _ := m[key].(string); got != value {
			t.Fatalf("%s: want %q got %q in %v", key, value, got, m)
		}
	}
	// lines returns "branch|account|debit|credit" totals of the journal(s) of a source type.
	journalLines := func(sourceType, sourceID string) map[string]string {
		t.Helper()
		rows, err := mig.Query(ctx, `
			SELECT jl.branch_id || '|' || jl.account_id, SUM(jl.debit)::text || '|' || SUM(jl.credit)::text
			FROM journal_entry je JOIN journal_line jl ON jl.entry_id = je.id
			WHERE je.source_type = $1 AND ($2 = '' OR je.source_id = $2)
			GROUP BY 1`, sourceType, sourceID)
		if err != nil {
			t.Fatalf("journal lines: %v", err)
		}
		out := map[string]string{}
		var k, v string
		if _, err := pgx.ForEachRow(rows, []any{&k, &v}, func() error { out[k] = v; return nil }); err != nil {
			t.Fatalf("journal lines: %v", err)
		}
		return out
	}
	wantLines := func(sourceType, sourceID string, expected map[string]string) {
		t.Helper()
		got := journalLines(sourceType, sourceID)
		if len(got) != len(expected) {
			t.Fatalf("%s: want %v got %v", sourceType, expected, got)
		}
		for k, v := range expected {
			if got[k] != v {
				t.Fatalf("%s %s: want %s got %s (%v)", sourceType, k, v, got[k], got)
			}
		}
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := mig.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}

	for _, p := range [][3]string{{"2026-10", "2026-10-01", "2026-10-31"}, {"2026-11", "2026-11-01", "2026-11-30"}, {"2027-01", "2027-01-01", "2027-01-31"}} {
		if count(`SELECT count(*) FROM accounting_period WHERE start_date <= $1::date AND end_date >= $1::date`, p[1]) == 0 {
			testPostCreated(t, env, "/api/periods", map[string]any{"code": p[0], "name": p[0], "startDate": p[1], "endDate": p[2]}, admin)
		}
	}
	newAccount := func(code, name, root, accountType string) string {
		t.Helper()
		return testPostCreated(t, env, "/api/accounts", map[string]any{
			"code": code, "name": name, "rootType": root, "accountType": accountType, "currency": "IDR",
		}, admin)["id"].(string)
	}
	depExpense := newAccount("5-2400", "Beban Penyusutan", "expense", "expense")
	gainLoss := newAccount("4-9100", "Laba Rugi Pelepasan Aset", "income", "other")
	clearing := newAccount("1-2900", "Aset Dalam Penyelesaian", "asset", "other")
	const (
		assetAcc = "acc-1-2100"
		accumAcc = "acc-1-2190"
		bankAcc  = "acc-1-1200"
		interAcc = "acc-2-1900"
		jkt      = "branch-jkt"
		sby      = "branch-sby"
	)
	bankID := testPostCreated(t, env, "/api/bank-accounts", map[string]any{
		"branchId": jkt, "code": "BCA-AST", "name": "BCA Aset", "accountId": bankAcc,
	}, admin)["id"].(string)

	catBody := map[string]any{
		"code": "PRL", "name": "Peralatan", "assetAccountId": assetAcc, "accumDepAccountId": accumAcc,
		"depExpenseAccountId": depExpense, "defaultUsefulLifeMonths": 48, "defaultMethod": "straight_line", "fiscalGroup": "kelompok_1",
	}
	bad := map[string]any{}
	for k, v := range catBody {
		bad[k] = v
	}
	bad["assetAccountId"] = bankAcc
	testExpect(t, env, http.MethodPost, "/api/asset-categories", bad, admin, http.StatusBadRequest)
	category := testPostCreated(t, env, "/api/asset-categories", catBody, admin)["id"].(string)

	create := func(code, branch, cost string, extra map[string]any) string {
		t.Helper()
		body := map[string]any{"code": code, "name": "Aset " + code, "categoryId": category, "branchId": branch,
			"acquisitionDate": "2026-10-15", "acquisitionCost": cost}
		for k, v := range extra {
			body[k] = v
		}
		return testPostCreated(t, env, "/api/fixed-assets", body, admin)["id"].(string)
	}
	capBody := func(extra map[string]any) map[string]any {
		body := map[string]any{"version": 1, "postingDate": "2026-10-15", "sourceType": "direct", "offsetAccountId": clearing}
		for k, v := range extra {
			body[k] = v
		}
		return body
	}
	capitalize := func(id string) {
		t.Helper()
		testPostIdem(t, env, "/api/fixed-assets/"+id+"/capitalize", capBody(nil), admin, "cap-"+id)
	}

	// A1: 12.000.000 / 48 = 250.000 per bulan (komersial), fiskal kel.1 25% = 250.000.
	a1 := create("A1", jkt, "12000000.00", nil)
	// A2: 1.000 / 3 bulan = 333,33 + 333,33 + 333,34.
	a2 := create("A2", jkt, "1000.00", map[string]any{"usefulLifeMonths": 3})
	// A3: saldo menurun. Komersial 2/4 th = 50%; fiskal kel.2 25%.
	a3 := create("A3", jkt, "48000000.00", map[string]any{"method": "declining_balance", "fiscalGroup": "kelompok_2", "fiscalMethod": "declining_balance"})
	testExpect(t, env, http.MethodPost, "/api/fixed-assets", map[string]any{"code": "A1", "name": "dup", "categoryId": category,
		"branchId": jkt, "acquisitionDate": "2026-10-15", "acquisitionCost": "1.00"}, admin, http.StatusConflict)

	first := testPostIdem(t, env, "/api/fixed-assets/"+a1+"/capitalize", capBody(nil), admin, "cap-a1")
	replay := testPostIdem(t, env, "/api/fixed-assets/"+a1+"/capitalize", capBody(nil), admin, "cap-a1")
	want(first, "status", "active")
	want(replay, "capitalizationDate", "2026-10-15")
	if count(`SELECT count(*) FROM journal_entry WHERE source_type='fixed_asset_capitalization' AND source_id=$1`, a1) != 1 {
		t.Fatal("capitalization must post exactly one journal")
	}
	testExpect(t, env, http.MethodPost, "/api/fixed-assets/"+a1+"/capitalize", capBody(map[string]any{"version": 2}), admin, http.StatusConflict)
	wantLines("fixed_asset_capitalization", a1, map[string]string{
		jkt + "|" + assetAcc: "12000000.00|0.00", jkt + "|" + clearing: "0.00|12000000.00",
	})
	capitalize(a2)
	capitalize(a3)

	// Sumber jurnal: debit 5.000.000 hanya bisa dikapitalisasi sekali.
	draft := testPostCreated(t, env, "/api/journals", map[string]any{"branchId": jkt, "docDate": "2026-10-15", "postingDate": "2026-10-15",
		"lines": []map[string]any{{"accountId": clearing, "debit": "5000000.00"}, {"accountId": bankAcc, "credit": "5000000.00"}}}, admin)
	testPostIdem(t, env, "/api/journals/"+draft["id"].(string)+"/post", map[string]any{"version": 1}, admin, "je-src")
	fromJE := map[string]any{"sourceType": "journal", "sourceId": draft["id"]}
	j1 := create("J1", sby, "5000000.00", nil)
	// Jurnal sumber di JKT tidak boleh mengkapitalisasi aset SBY.
	testExpect(t, env, http.MethodPost, "/api/fixed-assets/"+j1+"/capitalize", capBody(fromJE), admin, http.StatusConflict)
	j2 := create("J2", jkt, "5000000.00", nil)
	testPostIdem(t, env, "/api/fixed-assets/"+j2+"/capitalize", capBody(fromJE), admin, "cap-j2")
	j3 := create("J3", jkt, "1.00", nil)
	testExpect(t, env, http.MethodPost, "/api/fixed-assets/"+j3+"/capitalize", capBody(fromJE), admin, http.StatusConflict)
	testExpect(t, env, http.MethodPost, "/api/fixed-assets/"+j3+"/capitalize",
		capBody(map[string]any{"sourceType": "vendor_bill", "sourceId": "tidak-ada"}), admin, http.StatusBadRequest)

	run := func(branch, period, date, book, total string) {
		t.Helper()
		res := mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/fixed-assets/depreciation/run",
			map[string]any{"branchId": branch, "period": period, "postingDate": date, "book": book}, admin, nil), http.StatusOK)
		want(res, "totalAmount", total)
	}
	// J2: 5.000.000/48 = 104.166,67. Total Okt = 250.000 + 333,33 + 2.000.000 + 104.166,67.
	run(jkt, "2026-10", "2026-10-31", "commercial", "2354500.00")
	run(jkt, "2026-10", "2026-10-31", "commercial", "0.00")
	testExpect(t, env, http.MethodPost, "/api/fixed-assets/depreciation/run",
		map[string]any{"branchId": jkt, "period": "2026-11", "postingDate": "2026-12-01", "book": "commercial"}, admin, http.StatusBadRequest)

	// Dua permintaan bersamaan: hanya satu yang memposting (INV-T11).
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := doCoreReq(t, env.router, http.MethodPost, "/api/fixed-assets/depreciation/run",
				map[string]any{"branchId": jkt, "period": "2026-11", "postingDate": "2026-11-30", "book": "commercial"}, admin, nil)
			if rec.Code != http.StatusOK {
				t.Errorf("concurrent run: %d %s", rec.Code, rec.Body.String())
			}
		}()
	}
	wg.Wait()
	if n := count(`SELECT count(*) FROM asset_depreciation_entry WHERE period='2026-11' AND book='commercial'`); n != 4 {
		t.Fatalf("want 4 entries for 2026-11, got %d", n)
	}
	run(jkt, "2026-12", "2026-12-31", "commercial", "2354500.01") // A2 bulan terakhir 333,34
	run(jkt, "2026-10", "2026-10-31", "commercial", "0.00")

	if _, err := mig.Exec(ctx, `INSERT INTO asset_depreciation_entry (id, asset_id, branch_id, period, posting_date, book, amount, book_value_after)
		VALUES ('dup', $1, $2, '2026-10', '2026-10-31', 'commercial', 1, 1)`, a1, jkt); err == nil {
		t.Fatal("database must reject a second depreciation for the same asset and period")
	}

	// Fiskal: tidak membuat jurnal, dan run pertama di Desember mengejar Okt–Des.
	// A1 750.000; A2 (kel.1) 3×20,83=62,49; A3 3×1.000.000; J2 3×104.166,67.
	journalsBefore := count(`SELECT count(*) FROM journal_entry`)
	run(jkt, "2026-12", "2026-12-31", "fiscal", "4062562.50")
	run(jkt, "2026-12", "2026-12-31", "fiscal", "0.00")
	if count(`SELECT count(*) FROM journal_entry`) != journalsBefore {
		t.Fatal("fiscal book must not post journals")
	}
	want(get("/api/fixed-assets/"+a2), "accumulatedDepreciation", "1000.00")
	want(get("/api/fixed-assets/"+a2), "bookValue", "0.00")
	want(get("/api/fixed-assets/"+a3), "accumulatedDepreciation", "6000000.00")
	want(get("/api/fixed-assets/"+a3), "accumulatedFiscalDepreciation", "3000000.00")

	// 2027: dasar saldo menurun berganti ke nilai buku awal tahun.
	run(jkt, "2027-01", "2027-01-31", "fiscal", "1291687.50")
	history := list("/api/fixed-assets/" + a3 + "/depreciation")
	last := history[len(history)-1]
	want(last, "amount", "937500.00") // (48jt − 3jt) × 25% / 12
	want(last, "accumulatedAfter", "3937500.00")

	wantLines("asset_depreciation", "", map[string]string{
		jkt + "|" + depExpense: "7063500.01|0.00", jkt + "|" + accumAcc: "0.00|7063500.01",
	})
	if count(`SELECT count(*) FROM (SELECT je.id, jl.branch_id FROM journal_entry je JOIN journal_line jl ON jl.entry_id=je.id
		GROUP BY 1,2 HAVING SUM(jl.debit) <> SUM(jl.credit)) x`) != 0 {
		t.Fatal("unbalanced journal")
	}

	// Kunci periode menolak kedua buku dan tidak meninggalkan baris.
	var periodID string
	if err := mig.QueryRow(ctx, `SELECT id FROM accounting_period WHERE start_date = '2027-01-01'`).Scan(&periodID); err != nil {
		t.Fatalf("period: %v", err)
	}
	testExpect(t, env, http.MethodPost, "/api/periods/"+periodID+"/lock", map[string]any{"reason": "uji kunci periode"}, admin, http.StatusOK)
	testExpect(t, env, http.MethodPost, "/api/fixed-assets/depreciation/run",
		map[string]any{"branchId": jkt, "period": "2027-01", "postingDate": "2027-01-31", "book": "commercial"}, admin, http.StatusUnprocessableEntity)
	if count(`SELECT count(*) FROM asset_depreciation_entry WHERE period='2027-01' AND book='commercial'`) != 0 {
		t.Fatal("locked period left depreciation behind")
	}
	v := func(id string) int { t.Helper(); return testInt(t, get("/api/fixed-assets/"+id), "version") }
	testExpect(t, env, http.MethodPost, "/api/fixed-assets/"+a1+"/dispose", map[string]any{"version": v(a1), "disposalDate": "2027-01-10",
		"disposalType": "scrap", "gainLossAccountId": gainLoss, "reason": "rusak"}, admin, http.StatusUnprocessableEntity)
	want(get("/api/fixed-assets/"+a1), "status", "active")

	// Hak akses dan cabang (AC-11).
	mkUser := func(email, role, branch string) *http.Cookie {
		t.Helper()
		mustDataMap(t, doCoreReq(t, env.router, http.MethodPost, "/api/users", map[string]any{
			"name": email, "email": email, "password": "UjiAsetKuat123!", "roleIds": []string{role}, "branchIds": []string{branch},
		}, admin, nil), http.StatusCreated)
		return loginCookie(t, env.router, email, "UjiAsetKuat123!")
	}
	sales := mkUser("sales.aset@sirkula.local", "role-sales", jkt)
	acctSby := mkUser("akuntan.sby@sirkula.local", "role-akuntan", sby)
	for _, path := range []string{"/api/fixed-assets", "/api/asset-categories", "/api/fixed-assets/fiscal-groups", "/api/fixed-assets/" + a1 + "/depreciation"} {
		testExpect(t, env, http.MethodGet, path, nil, sales, http.StatusForbidden)
	}
	runBody := map[string]any{"branchId": jkt, "period": "2026-12", "postingDate": "2026-12-31", "book": "commercial"}
	testExpect(t, env, http.MethodPost, "/api/fixed-assets/depreciation/run", runBody, sales, http.StatusForbidden)
	testExpect(t, env, http.MethodPost, "/api/fixed-assets/depreciation/run", runBody, acctSby, http.StatusForbidden)
	testExpect(t, env, http.MethodGet, "/api/fixed-assets/"+a1, nil, acctSby, http.StatusForbidden)
	testExpect(t, env, http.MethodGet, "/api/fixed-assets/"+a1+"/depreciation", nil, acctSby, http.StatusForbidden)
	testExpect(t, env, http.MethodGet, "/api/fixed-assets?branchId="+jkt, nil, acctSby, http.StatusForbidden)
	for _, action := range []string{"capitalize", "transfer", "dispose"} {
		testExpect(t, env, http.MethodPost, "/api/fixed-assets/"+a1+"/"+action, map[string]any{"version": 1}, acctSby, http.StatusForbidden)
	}
	// Kunci idempotensi milik admin tidak bisa diputar ulang oleh cabang lain.
	rec := doCoreReq(t, env.router, http.MethodPost, "/api/fixed-assets/"+a1+"/capitalize", capBody(nil), acctSby, map[string]string{"Idempotency-Key": "cap-a1"})
	if rec.Code == http.StatusOK {
		t.Fatalf("foreign idempotency replay must fail: %s", rec.Body.String())
	}
	rec = testExpect(t, env, http.MethodGet, "/api/fixed-assets", nil, acctSby, http.StatusOK)
	var scoped struct{ Data []map[string]any }
	_ = json.Unmarshal(rec.Body.Bytes(), &scoped)
	if len(scoped.Data) != 1 || scoped.Data[0]["code"] != "J1" {
		t.Fatalf("SBY accountant must only see J1: %v", scoped.Data)
	}

	// AST-05 transfer JKT → SBY: nilai dan akumulasi pindah lewat rekening antar cabang.
	transfer := map[string]any{"version": v(a3), "transferDate": "2026-12-31", "toBranchId": sby, "toLocation": "Gudang SBY", "reason": "kebutuhan cabang"}
	moved := testPostIdem(t, env, "/api/fixed-assets/"+a3+"/transfer", transfer, admin, "trf-a3")
	want(moved, "branchId", sby)
	testPostIdem(t, env, "/api/fixed-assets/"+a3+"/transfer", transfer, admin, "trf-a3")
	if count(`SELECT count(*) FROM asset_transfer WHERE asset_id=$1`, a3) != 1 {
		t.Fatal("transfer replay must not duplicate")
	}
	wantLines("fixed_asset_transfer", "", map[string]string{
		jkt + "|" + assetAcc: "0.00|48000000.00", jkt + "|" + accumAcc: "6000000.00|0.00", jkt + "|" + interAcc: "42000000.00|0.00",
		sby + "|" + assetAcc: "48000000.00|0.00", sby + "|" + accumAcc: "0.00|6000000.00", sby + "|" + interAcc: "0.00|42000000.00",
	})
	// Sudah disusutkan Desember di JKT: run SBY untuk periode sama tidak menggandakan.
	run(sby, "2026-12", "2026-12-31", "commercial", "0.00")

	// AST-06 jual A1: nilai buku 11.250.000, dijual 12.000.000 → laba 750.000.
	sale := map[string]any{"version": v(a1), "disposalDate": "2026-12-31", "disposalType": "sale", "proceedsAmount": "12000000.00",
		"bankAccountId": bankID, "gainLossAccountId": gainLoss, "reason": "dijual"}
	sold := testPostIdem(t, env, "/api/fixed-assets/"+a1+"/dispose", sale, admin, "disp-a1")
	want(sold, "status", "disposed")
	want(sold, "disposalGainLoss", "750000.00")
	want(sold, "bookValue", "0.00")
	testPostIdem(t, env, "/api/fixed-assets/"+a1+"/dispose", sale, admin, "disp-a1")
	wantLines("fixed_asset_disposal", a1, map[string]string{
		jkt + "|" + accumAcc: "750000.00|0.00", jkt + "|" + bankAcc: "12000000.00|0.00",
		jkt + "|" + gainLoss: "0.00|750000.00", jkt + "|" + assetAcc: "0.00|12000000.00",
	})
	// Buang J2: akumulasi 3 × 104.166,67 = 312.500,01 → rugi 4.687.499,99.
	scrapped := testPostIdem(t, env, "/api/fixed-assets/"+j2+"/dispose", map[string]any{"version": v(j2), "disposalDate": "2026-12-31",
		"disposalType": "scrap", "gainLossAccountId": gainLoss, "reason": "rusak"}, admin, "disp-j2")
	want(scrapped, "disposalGainLoss", "-4687499.99")
	wantLines("fixed_asset_disposal", j2, map[string]string{
		jkt + "|" + accumAcc: "312500.01|0.00", jkt + "|" + gainLoss: "4687499.99|0.00", jkt + "|" + assetAcc: "0.00|5000000.00",
	})

	// Aset terkapitalisasi tidak bisa diubah nilainya.
	testExpect(t, env, http.MethodPut, "/api/fixed-assets/"+a3, map[string]any{"version": v(a3), "code": "A3", "name": "x", "categoryId": category,
		"branchId": sby, "acquisitionDate": "2026-10-15", "acquisitionCost": "1.00"}, admin, http.StatusConflict)
	groups := list("/api/fixed-assets/fiscal-groups")
	if len(groups) != 7 || groups[0]["verified"] != false {
		t.Fatalf("fiscal groups must be 7 unverified rows: %v", groups)
	}
}
