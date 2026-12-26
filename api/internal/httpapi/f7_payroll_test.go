package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/db"
	"sirkula/api/internal/f7payroll"
)

func TestPhaseF7_Payroll(t *testing.T) {
	env := setupF6Env(t, "f7payroll", 54372)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()

	q := func(query string, args ...any) string {
		t.Helper()
		return f6oCount(t, pool, query, args...)
	}
	// Seed hanya membuat periode bulan berjalan; contoh AC-28 butuh setahun penuh.
	if _, err := pool.Exec(ctx, `INSERT INTO accounting_period (id, code, name, start_date, end_date, status, fiscal_year_id)
		SELECT 'period-' || to_char(m,'YYYY-MM'), to_char(m,'YYYY-MM'), 'Periode ' || to_char(m,'YYYY-MM'), m::date,
			(m + interval '1 month - 1 day')::date, 'open', (SELECT fiscal_year_id FROM accounting_period WHERE code='2026-12')
		FROM generate_series(DATE '2026-01-01', DATE '2026-11-01', interval '1 month') m
		WHERE NOT EXISTS (SELECT 1 FROM accounting_period p WHERE p.code=to_char(m,'YYYY-MM'))`); err != nil {
		t.Fatalf("periode akuntansi: %v", err)
	}
	branchA := q(`SELECT id FROM branch WHERE code='JKT'`)
	branchB := q(`SELECT id FROM branch WHERE code<>'JKT' ORDER BY code LIMIT 1`)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	user := func(name, codes string, branches ...string) *http.Cookie {
		var roles []string
		for _, code := range strings.Split(codes, ",") {
			roles = append(roles, q(`SELECT id FROM role WHERE code=$1`, code))
		}
		return f2CreateUser(t, env, admin, name, name+"@sirkula.local", "PayTestPass123!", roles, branches)
	}
	hr := user("pay.hr", "hr", branchA, branchB)
	hrA := user("pay.hra", "hr", branchA)
	boss := user("pay.boss", "hr,pemilik", branchA, branchB)
	owner := user("pay.owner", "pemilik", branchA, branchB)
	finance := user("pay.finance", "finance", branchA, branchB)
	worker := user("pay.worker", "sales", branchA)
	worker2 := user("pay.worker2", "sales", branchB)
	sysAdmin := user("pay.sysadmin", "admin_sistem", branchA)

	call := func(method, path string, body any, cookie *http.Cookie, want int) hrRow {
		t.Helper()
		var out hrRow
		if want < 300 {
			f6oData(t, env, method, path, body, cookie, want, &out)
		} else {
			f6oData(t, env, method, path, body, cookie, want, nil)
		}
		return out
	}
	list := func(path string, cookie *http.Cookie) []hrRow {
		t.Helper()
		var out []hrRow
		f6oData(t, env, "GET", path, nil, cookie, http.StatusOK, &out)
		return out
	}
	create := func(path string, body any, cookie *http.Cookie) string {
		t.Helper()
		id, _ := call("POST", path, body, cookie, http.StatusCreated)["id"].(string)
		if id == "" {
			t.Fatalf("%s: tanpa id", path)
		}
		return id
	}
	want := func(got any, expected, label string) {
		t.Helper()
		if fmt.Sprint(got) != expected {
			t.Fatalf("%s: mau %s, dapat %v", label, expected, got)
		}
	}
	employee := func(number, branch, join, ptkp, email, religion string) string {
		t.Helper()
		body := hrRow{"employeeNumber": number, "fullName": "Karyawan Uji " + number, "branchId": branch, "joinDate": join,
			"workDaysPerWeek": 5, "ptkpStatus": ptkp, "userEmail": email}
		if religion != "" {
			body["sensitive"] = hrRow{"religion": religion}
		}
		return create("/api/hr/employees", body, hr)
	}
	component := func(code, kind string, flags hrRow) string {
		t.Helper()
		body := hrRow{"code": code, "name": "Komponen " + code, "kind": kind}
		for k, v := range flags {
			body[k] = v
		}
		return create("/api/payroll/components", body, hr)
	}
	salary := func(emp, comp, amount string) {
		t.Helper()
		create("/api/payroll/employees/"+emp+"/salaries", hrRow{"componentId": comp, "effectiveFrom": "2026-01-01", "amount": amount}, hr)
	}
	lockMonth := func(branch string, month int) {
		t.Helper()
		start := time.Date(2026, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
		create("/api/hr/attendance/periods", hrRow{"branchId": branch, "startDate": start.Format("2006-01-02"),
			"endDate": start.AddDate(0, 1, -1).Format("2006-01-02")}, hr)
	}
	newRun := func(body hrRow) string {
		t.Helper()
		return create("/api/payroll/runs", body, hr)
	}
	act := func(run, action string, body any, cookie *http.Cookie, status int) hrRow {
		t.Helper()
		return call("POST", "/api/payroll/runs/"+run+"/"+action, body, cookie, status)
	}
	postRun := func(run string) {
		t.Helper()
		act(run, "calculate", nil, hr, 200)
		act(run, "approve", nil, owner, 200)
		act(run, "lock", nil, hr, 200)
		act(run, "post", nil, hr, 200)
	}
	lineOf := func(run, emp string) hrRow {
		t.Helper()
		lines, _ := call("GET", "/api/payroll/runs/"+run, nil, hr, 200)["lines"].([]any)
		for _, raw := range lines {
			if l := raw.(hrRow); l["employeeId"] == emp {
				return l
			}
		}
		t.Fatalf("baris karyawan tidak ada di run %s: %v", run, lines)
		return nil
	}

	emp := employee("P-001", branchA, "2025-01-01", "K/0", "pay.worker@sirkula.local", "Islam")
	base := component("GP", "earning", hrRow{"isBase": true, "fixed": true, "taxable": true, "bpjsHealth": true, "bpjsEmployment": true, "overtimeBase": true, "thrBase": true})
	pension := component("PENSIUN", "pension", hrRow{"fixed": true})
	bonus := component("KOMPENSASI", "earning", hrRow{"taxable": true})

	bankA := create("/api/bank-accounts", hrRow{"branchId": branchA, "code": "BKA", "name": "Bank Uji A",
		"accountId": q(`SELECT id FROM account WHERE code='1-1200'`)}, admin)
	bankB := create("/api/bank-accounts", hrRow{"branchId": branchB, "code": "BKB", "name": "Bank Uji B",
		"accountId": q(`SELECT id FROM account WHERE code='1-1200'`)}, admin)

	var januaryRun, januarySlip string

	t.Run("AC28_PPh21Setahun", func(t *testing.T) {
		januaryRun = newRun(hrRow{"branchId": branchA, "period": "2026-01"})
		act(januaryRun, "calculate", nil, hr, 409) // absensi belum dikunci
		lockMonth(branchA, 1)
		act(januaryRun, "calculate", nil, hr, 409) // belum ada komponen gaji
		salary(emp, base, "10000000")
		salary(emp, pension, "100000")

		year := decimal.Zero
		for month := 1; month <= 12; month++ {
			run := januaryRun
			if month > 1 {
				lockMonth(branchA, month)
				run = newRun(hrRow{"branchId": branchA, "period": fmt.Sprintf("2026-%02d", month)})
			}
			act(run, "calculate", nil, hr, 200)
			l := lineOf(run, emp)
			tax, net := "200000.00", "9700000.00"
			if month == 12 {
				tax, net = "515000.00", "9385000.00"
			}
			want(l["tax"], tax, fmt.Sprintf("PPh bulan %d", month))
			want(l["net"], net, fmt.Sprintf("bersih bulan %d", month))
			if month == 2 {
				want(l["difference"], "0.00", "selisih dengan bulan lalu")
			}
			year = year.Add(decimal.RequireFromString(l["tax"].(string)))

			act(run, "post", nil, hr, 409) // belum disetujui
			act(run, "approve", nil, hr, 403)
			act(run, "approve", nil, owner, 200)
			act(run, "lock", nil, hr, 200)
			act(run, "post", nil, finance, 403)
			want(act(run, "post", nil, hr, 200)["status"], "posted", "status")
			act(run, "post", nil, hr, 200) // idempoten
			paidOn := time.Date(2026, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
			act(run, "pay", hrRow{"date": paidOn, "bankAccountId": bankB}, finance, 400) // rekening cabang lain
			act(run, "pay", hrRow{"date": paidOn, "bankAccountId": bankA}, finance, 200)
			act(run, "pay", hrRow{"date": paidOn, "bankAccountId": bankA}, finance, 200)
			want(q(`SELECT count(*) FROM journal_entry WHERE source_type='payroll_run' AND source_id=$1`, run), "2", "jurnal per run")
		}
		want(year.StringFixed(2), "2715000.00", "PPh 21 setahun")

		slip := call("GET", "/api/payroll/tax-slip?year=2026", nil, worker, 200)
		for key, value := range map[string]string{"gross": "120000000.00", "occupationalExpense": "6000000.00", "pension": "1200000.00",
			"netIncome": "112800000.00", "ptkp": "58500000.00", "taxableIncome": "54300000.00", "annualTax": "2715000.00", "taxWithheld": "2715000.00"} {
			want(slip[key], value, "bukti potong "+key)
		}
	})

	t.Run("HR12_SlipPribadiDanTotalUntukFinance", func(t *testing.T) {
		mine := list("/api/payroll/my/payslips", worker)
		if len(mine) != 12 {
			t.Fatalf("slip sendiri: %d", len(mine))
		}
		januarySlip = mine[11]["id"].(string)
		detail := call("GET", "/api/payroll/payslips/"+januarySlip, nil, worker, 200)
		want(detail["net"], "9700000.00", "slip")
		rec := doJSON(t, env.router, "GET", "/api/payroll/payslips/"+januarySlip+"/print", nil, worker, nil)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "9.700.000,00") {
			t.Fatalf("cetak slip: %d %s", rec.Code, rec.Body.String())
		}
		for _, other := range []*http.Cookie{worker2, finance, sysAdmin} {
			call("GET", "/api/payroll/payslips/"+januarySlip, nil, other, 404)
			if rec := doJSON(t, env.router, "GET", "/api/payroll/payslips/"+januarySlip+"/print", nil, other, nil); rec.Code != 404 {
				t.Fatalf("cetak slip orang lain: %d", rec.Code)
			}
		}
		call("GET", "/api/payroll/tax-slip?year=2026&employeeId="+emp, nil, finance, 403)
		call("GET", "/api/payroll/tax-slip?year=2026&employeeId="+emp, nil, worker2, 403)

		total := call("GET", "/api/payroll/runs/"+januaryRun, nil, finance, 200)
		want(total["net"], "9700000.00", "total finance")
		if lines, _ := total["lines"].([]any); len(lines) != 0 {
			t.Fatalf("finance menerima rincian: %v", lines)
		}
		for _, path := range []string{"/api/payroll/employees", "/api/payroll/employees/" + emp + "/salaries", "/api/payroll/components", "/api/payroll/exits"} {
			call("GET", path, nil, finance, 403)
			call("GET", path, nil, worker, 403)
		}
		call("GET", "/api/payroll/runs", nil, sysAdmin, 403)
		call("GET", "/api/payroll/runs", nil, worker, 403)
	})

	// Cabang B: BPJS, kasbon, THR, keluar, reversal.
	emp2 := employee("P-002", branchB, "2025-01-01", "K/0", "pay.worker2@sirkula.local", "Islam")
	emp3 := employee("P-003", branchB, "2025-01-01", "TK/0", "", "Islam")
	salary(emp2, base, "10000000")
	salary(emp3, base, "5000000")
	call("PUT", "/api/payroll/employees/"+emp2+"/profile", hrRow{"taxMethod": "gross", "bpjsHealth": true, "bpjsJht": true, "bpjsJp": true, "bpjsJkk": true, "bpjsJkm": true}, hr, 200)
	call("PUT", "/api/payroll/employees/"+emp3+"/opening", hrRow{"taxYear": 2026, "throughMonth": 2, "gross": "10000000", "pension": "0", "tax": "0"}, hr, 200)
	var march string

	t.Run("HR10_BPJSDanReversal", func(t *testing.T) {
		call("GET", "/api/payroll/runs/"+januaryRun, nil, hrA, 200)
		call("POST", "/api/payroll/runs", hrRow{"branchId": branchB, "period": "2026-03"}, hrA, 403)
		lockMonth(branchB, 3)
		march = newRun(hrRow{"branchId": branchB, "period": "2026-03"})
		act(march, "calculate", nil, hr, 409) // tingkat risiko JKK belum diatur
		call("PUT", "/api/payroll/branch-settings/"+branchB, hrRow{"jkkRiskClass": "very_low", "prorationMethod": "working_days"}, hr, 200)
		act(march, "calculate", nil, hr, 200)
		l := lineOf(march, emp2)
		want(l["bpjsEmployee"], "400000.00", "iuran karyawan")
		want(l["bpjsEmployer"], "1024000.00", "iuran perusahaan")
		want(l["taxableGross"], "10454000.00", "bruto pajak")
		want(l["tax"], "261350.00", "PPh")
		want(l["net"], "9338650.00", "bersih")
		want(lineOf(march, emp3)["tax"], "0.00", "PPh TK/0")

		act(march, "approve", nil, boss, 200)
		act(march, "reopen", hrRow{"reason": "uji pembuat"}, hr, 200)
		own := create("/api/payroll/runs", hrRow{"branchId": branchB, "period": "2026-04"}, boss)
		lockMonth(branchB, 4)
		act(own, "calculate", nil, hr, 200)
		act(own, "approve", nil, boss, 403) // pembuat
		act(own, "cancel", hrRow{"reason": "uji"}, hr, 200)

		postRun(march)
		hrSlip := lineOf(march, emp2)["id"].(string)
		call("GET", "/api/payroll/payslips/"+hrSlip, nil, worker2, 200)
		call("GET", "/api/payroll/payslips/"+hrSlip, nil, worker, 404)
		call("GET", "/api/payroll/payslips/"+hrSlip, nil, hrA, 404)

		act(march, "reverse", hrRow{"date": "2026-03-31"}, hr, 400) // tanpa alasan
		act(march, "reverse", hrRow{"date": "2026-03-31", "reason": "salah input"}, owner, 403)
		want(act(march, "reverse", hrRow{"date": "2026-03-31", "reason": "salah input"}, hr, 200)["status"], "reversed", "status")
		act(march, "reverse", hrRow{"date": "2026-03-31", "reason": "salah input"}, hr, 200)
		want(q(`SELECT count(*) FROM journal_entry WHERE source_type='payroll_run' AND source_id=$1`, march), "2", "jurnal reversal")
		want(q(`SELECT COALESCE(sum(l.debit-l.credit),0)::numeric(20,2) FROM journal_line l JOIN journal_entry e ON e.id=l.entry_id
			WHERE e.source_id=$1 AND l.account_id=(SELECT id FROM account WHERE code='5-2100')`, march), "0.00", "beban setelah reversal")
		call("GET", "/api/payroll/payslips/"+hrSlip, nil, worker2, 404) // slip run yang dibatalkan

		march = newRun(hrRow{"branchId": branchB, "period": "2026-03"})
		postRun(march)
	})

	t.Run("HR13_Kasbon", func(t *testing.T) {
		loan := create("/api/payroll/loans", hrRow{"employeeId": emp3, "amount": "1000000", "installment": "300000", "startPeriod": "2026-04"}, hr)
		call("POST", "/api/payroll/loans/"+loan+"/disburse", hrRow{"bankAccountId": bankB, "date": "2026-04-01"}, finance, 409)
		call("POST", "/api/payroll/loans/"+loan+"/approve", nil, hr, 403)
		own := create("/api/payroll/loans", hrRow{"employeeId": emp2, "amount": "500000", "installment": "500000", "startPeriod": "2026-04"}, boss)
		call("POST", "/api/payroll/loans/"+own+"/approve", nil, boss, 403)
		call("POST", "/api/payroll/loans/"+own+"/cancel", nil, hr, 200)
		call("POST", "/api/payroll/loans/"+loan+"/approve", nil, owner, 200)

		queue := list("/api/payroll/loans", finance)
		if len(queue) != 1 || queue[0]["employeeName"] != "" || queue[0]["employeeId"] != "" {
			t.Fatalf("antrean finance: %v", queue)
		}
		cash := call("POST", "/api/payroll/loans/"+loan+"/disburse", hrRow{"bankAccountId": bankB, "date": "2026-04-01"}, finance, 200)["id"].(string)
		want(call("POST", "/api/payroll/loans/"+loan+"/disburse", hrRow{"bankAccountId": bankB, "date": "2026-04-01"}, finance, 200)["id"], cash, "pencairan ulang")
		want(q(`SELECT count(*) FROM cash_transaction`), "1", "satu transaksi kas")
		version := call("GET", "/api/cash-transactions/"+cash, nil, finance, 200)["version"]
		call("POST", "/api/cash-transactions/"+cash+"/post", hrRow{"version": version}, finance, 200)

		april := newRun(hrRow{"branchId": branchB, "period": "2026-04"})
		postRun(april)
		want(lineOf(april, emp3)["loanDeduction"], "300000.00", "cicilan")
		want(lineOf(april, emp3)["net"], "4700000.00", "bersih setelah cicilan")
		for _, row := range list("/api/payroll/loans", hr) {
			if row["id"] == loan {
				want(row["outstanding"], "700000.00", "sisa kasbon")
			}
		}
		want(q(`SELECT COALESCE(sum(l.debit-l.credit),0)::numeric(20,2) FROM journal_line l JOIN account a ON a.id=l.account_id WHERE a.code='1-1700'`), "700000.00", "buku piutang karyawan")
	})

	t.Run("HR11_THR", func(t *testing.T) {
		emp4 := employee("P-004", branchB, "2026-01-20", "TK/0", "", "Islam")
		salary(emp4, base, "6000000")
		holiday := create("/api/payroll/thr/holidays", hrRow{"name": "Hari Raya Uji", "holidayDate": "2026-05-20", "religions": []string{"Islam"}}, hr)
		list("/api/payroll/thr/reminders", hr)
		run := newRun(hrRow{"branchId": branchB, "runType": "thr", "period": "2026-05", "thrHolidayId": holiday})
		act(run, "calculate", nil, hr, 200)
		want(lineOf(run, emp2)["earnings"], "10000000.00", "THR penuh")
		want(lineOf(run, emp2)["tax"], "200000.00", "PPh THR")
		want(lineOf(run, emp3)["earnings"], "5000000.00", "THR penuh")
		want(lineOf(run, emp4)["earnings"], "2000000.00", "THR proporsional 4 bulan")
		act(run, "approve", nil, owner, 200)
		act(run, "lock", nil, hr, 200)
		act(run, "post", nil, hr, 200)
		detail := call("GET", "/api/payroll/runs/"+run, nil, hr, 200)
		want(detail["latePenalty"], "850000.00", "denda terlambat 5%")
	})

	t.Run("HR16_KeluarDanFinal", func(t *testing.T) {
		lockMonth(branchB, 5)
		may := newRun(hrRow{"branchId": branchB, "period": "2026-05"})
		postRun(may)

		call("POST", "/api/payroll/exits", hrRow{"employeeId": emp3, "exitType": "resign", "reason": "uji"}, hr, 409)
		if _, err := pool.Exec(ctx, `UPDATE hr_employee SET end_date='2026-06-30' WHERE id=$1`, emp3); err != nil {
			t.Fatal(err)
		}
		exit := create("/api/payroll/exits", hrRow{"employeeId": emp3, "exitType": "resign", "reason": "uji"}, hr)
		lockMonth(branchB, 6)
		june := newRun(hrRow{"branchId": branchB, "period": "2026-06"})
		postRun(june)
		want(lineOf(june, emp3)["loanDeduction"], "400000.00", "sisa kasbon dipotong saat keluar")
		want(lineOf(june, emp3)["lastPeriod"], "true", "masa pajak terakhir")
		want(lineOf(june, emp3)["tax"], "-200000.00", "kelebihan potong dikembalikan (PMK 168/2023)")
		want(lineOf(june, emp3)["net"], "4800000.00", "bersih masa terakhir")

		final := newRun(hrRow{"branchId": branchB, "runType": "final", "period": "2026-06", "exitId": exit})
		extra := hrRow{"employeeId": emp3, "componentId": bonus, "amount": "1000000"}
		act(final, "adjustments", extra, hr, 200)
		act(final, "calculate", nil, hr, 409) // serah terima belum dikonfirmasi
		call("POST", "/api/payroll/exits/"+exit+"/handover", hrRow{"note": "Aset dan pekerjaan diserahkan"}, hr, 200)
		act(final, "calculate", nil, hr, 200)
		want(lineOf(final, emp3)["net"], "1000000.00", "penyelesaian akhir")
		rows := list("/api/payroll/exits", hr)
		want(rows[0]["loanOutstanding"], "0.00", "kasbon lunas")
		act(june, "reverse", hrRow{"date": "2026-06-30", "reason": "uji urutan"}, hr, 200)
		for _, row := range list("/api/payroll/exits", hr) {
			want(row["loanOutstanding"], "400000.00", "kasbon kembali setelah reversal")
		}
		// Run yang dihitung sebelum reversal tidak boleh diposting.
		act(final, "approve", nil, owner, 200)
		act(final, "lock", nil, hr, 200)
		act(final, "post", nil, hr, 409)
	})

	t.Run("HR15_Pesangon", func(t *testing.T) {
		body := hrRow{"employeeId": emp, "date": "2026-12-31", "wage": "10000000", "reason": "uji"}
		call("POST", "/api/payroll/severance/calculate", body, hr, 409) // pengali tidak dikarang
		body["multiplier"], body["serviceMultiplier"] = "1", "1"
		got := call("POST", "/api/payroll/severance/calculate", body, hr, 200)
		want(got["severanceMonths"], "3", "bulan pesangon untuk 2 tahun")
		want(got["total"], "30000000.00", "total pesangon")

		accrual := hrRow{"branchId": branchA, "period": "2026-12", "amount": "2500000"}
		first := create("/api/payroll/severance/accruals", accrual, hr)
		want(create("/api/payroll/severance/accruals", accrual, hr), first, "akrual idempoten")
		call("POST", "/api/payroll/severance/accruals", hrRow{"branchId": branchA, "period": "2026-12", "amount": "1"}, hr, 409)
		call("POST", "/api/payroll/severance/accruals", accrual, finance, 403)
	})

	t.Run("DaftarLayarDanVersiTarif", func(t *testing.T) {
		for _, path := range []string{"configs", "components", "employees", "employees/" + emp + "/salaries", "branch-settings", "runs",
			"loans", "thr/holidays", "thr/reminders", "exits", "severance/accruals"} {
			if rows := list("/api/payroll/"+path, boss); len(rows) == 0 && path != "thr/reminders" {
				t.Fatalf("daftar %s kosong", path)
			}
		}
		version := hrRow{"code": "thr", "effectiveFrom": "2027-01-01", "basis": "uji",
			"params": hrRow{"minMonths": 1, "fullMonths": 12, "payDaysBefore": 7, "latePenaltyRate": "5"}}
		call("POST", "/api/payroll/configs", version, hr, 403)
		create("/api/payroll/configs", version, boss)
		version["effectiveFrom"], version["params"] = "2027-02-01", hrRow{}
		call("POST", "/api/payroll/configs", version, boss, 400)
	})

	t.Run("JurnalSeimbangDanTanpaDataPribadi", func(t *testing.T) {
		want(q(`SELECT count(*) FROM (SELECT e.id FROM journal_entry e JOIN journal_line l ON l.entry_id=e.id
			WHERE e.source_type IN ('payroll_run','payroll_severance') GROUP BY e.id HAVING sum(l.debit)<>sum(l.credit)) x`), "0", "jurnal tidak seimbang")
		text := q(`SELECT string_agg(COALESCE(e.memo,'') || ' ' || COALESCE(l.memo,''), ' ') FROM journal_entry e JOIN journal_line l ON l.entry_id=e.id
			WHERE e.source_type IN ('payroll_run','payroll_severance')`)
		logs := q(`SELECT COALESCE(string_agg(COALESCE(before::text,'') || COALESCE(after::text,'') || COALESCE(reason,''), ' '),'') FROM audit_log WHERE entity LIKE 'payroll%'`)
		for _, secret := range []string{"Karyawan Uji", "P-001", "P-002", "10000000", "9700000", "261350", "9338650"} {
			if strings.Contains(text, secret) || strings.Contains(logs, secret) {
				t.Fatalf("jurnal/audit memuat %q", secret)
			}
		}
		if _, err := pool.Exec(ctx, `UPDATE payroll_salary SET amount=1`); err == nil {
			t.Fatal("riwayat gaji harus append-only")
		}
		if _, err := pool.Exec(ctx, `UPDATE payroll_line SET net=1 WHERE run_id=$1`, januaryRun); err == nil {
			t.Fatal("baris payroll terposting tidak boleh diubah")
		}
	})

	t.Run("HR09_AturanPajak", func(t *testing.T) {
		var pph f7payroll.PPhConfig
		var ter f7payroll.TERConfig
		for code, out := range map[string]any{"pph21": &pph, "ter": &ter} {
			raw := q(`SELECT params::text FROM payroll_config WHERE code=$1 ORDER BY effective_from DESC LIMIT 1`, code)
			if err := json.Unmarshal([]byte(raw), out); err != nil {
				t.Fatal(err)
			}
		}
		for _, c := range []struct{ status, gross, tax, category string }{
			{"K/0", "5400000", "0", "A"}, {"K/0", "5400001", "13500", "A"}, {"K/1", "6200000", "0", "B"}, {"K/3", "6600000", "0", "C"},
		} {
			tax, _, category, err := f7payroll.MonthlyTER(ter, c.status, decimal.RequireFromString(c.gross))
			if err != nil || category != c.category || !tax.Equal(decimal.RequireFromString(c.tax)) {
				t.Fatalf("TER %s %s: %s %s %v", c.status, c.gross, tax, category, err)
			}
		}
		// PMK 168/2023 Lampiran I.4: gross-up TK/0.
		res, err := f7payroll.ComputeTax(pph, ter, f7payroll.TaxInput{PTKP: "TK/0", CompanyPay: true, Months: 1, Gross: decimal.NewFromInt(51827997)})
		if err != nil || res.Allowance.StringFixed(0) != "13777062" || res.Tax.StringFixed(0) != "13777062" {
			t.Fatalf("gross-up: %+v %v", res, err)
		}
		if _, err := f7payroll.PTKP(pph, "K/I/0"); err == nil {
			t.Fatal("K/I harus ditolak")
		}
		if tax, err := f7payroll.DailyTax(pph, ter, decimal.NewFromInt(2500000)); err != nil || !tax.Equal(decimal.NewFromInt(12500)) {
			t.Fatalf("harian: %s %v", tax, err)
		}
		// Tanpa konfigurasi TER yang berlaku, hitungan ditolak.
		if _, err := pool.Exec(ctx, `UPDATE payroll_config SET effective_from='2030-01-01' WHERE code='ter'`); err != nil {
			t.Fatal(err)
		}
		run := newRun(hrRow{"branchId": branchB, "period": "2026-07"})
		act(run, "calculate", nil, hr, 409)
	})
}
