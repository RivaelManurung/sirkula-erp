package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"sirkula/api/internal/db"
	"sirkula/api/internal/hr"
)

type hrRow = map[string]any

func TestHR(t *testing.T) {
	env := setupEnterpriseEnv(t, "f7hr", 54371)
	ctx := context.Background()
	pool, err := db.OpenPool(ctx, env.migConn)
	if err != nil {
		t.Fatalf("open mig pool: %v", err)
	}
	defer pool.Close()
	appPool, err := db.OpenPool(ctx, env.appConn)
	if err != nil {
		t.Fatalf("open app pool: %v", err)
	}
	defer appPool.Close()

	branchA := testCount(t, pool, `SELECT id FROM branch WHERE code='JKT'`)
	branchB := testCount(t, pool, `SELECT id FROM branch WHERE code<>'JKT' ORDER BY code LIMIT 1`)
	admin := loginCookie(t, env.router, env.adminEmail, env.adminPass)
	role := func(code string) []string {
		return []string{testCount(t, pool, `SELECT id FROM role WHERE code=$1`, code)}
	}
	user := func(name, code string, branches ...string) *http.Cookie {
		return testCreateUser(t, env, admin, name, name+"@sirkula.local", "HrTestPass123!", role(code), branches)
	}
	hrCookie := user("hr.a", "hr", branchA, branchB)
	hr2 := user("hr.a2", "hr", branchA)
	hrB := user("hr.b", "hr", branchB)
	owner := user("owner", "pemilik", branchA, branchB)
	finance := user("finance.hr", "finance", branchA)
	worker := user("worker", "sales", branchA)
	sysAdmin := user("sysadmin", "admin_sistem", branchA)

	call := func(method, path string, body any, cookie *http.Cookie, want int) hrRow {
		t.Helper()
		var out hrRow
		if want < 300 {
			testData(t, env, method, path, body, cookie, want, &out)
		} else {
			testData(t, env, method, path, body, cookie, want, nil)
		}
		return out
	}
	list := func(path string, cookie *http.Cookie) []hrRow {
		t.Helper()
		var out []hrRow
		testData(t, env, "GET", path, nil, cookie, http.StatusOK, &out)
		return out
	}
	post := func(path string, body any, cookie *http.Cookie) string {
		t.Helper()
		id, _ := call("POST", path, body, cookie, http.StatusCreated)["id"].(string)
		if id == "" {
			t.Fatalf("%s: tanpa id", path)
		}
		return id
	}

	const nik, account = "9999000011112222", "0000123456789"
	newEmployee := func(number, branch, join, email string, extra hrRow) string {
		t.Helper()
		body := hrRow{"employeeNumber": number, "fullName": "Karyawan Uji " + number, "branchId": branch, "joinDate": join,
			"workDaysPerWeek": 5, "ptkpStatus": "K/0", "userEmail": email}
		for k, v := range extra {
			body[k] = v
		}
		return post("/api/hr/employees", body, hrCookie)
	}
	emp := newEmployee("K-001", branchA, "2024-01-15", "worker@sirkula.local", hrRow{"sensitive": hrRow{
		"nik": nik, "npwp": "99.999.999.9-999.000", "bankName": "Bank Uji", "bankAccount": account, "bankHolder": "Uji", "religion": "Islam"}})
	old := newEmployee("K-002", branchA, "2021-03-01", "", nil)
	empB := newEmployee("K-003", branchB, "2025-01-01", "", nil)
	hrSelf := newEmployee("K-004", branchA, "2024-01-01", "hr.a2@sirkula.local", nil)

	t.Run("HR01_SensitifDanCabang", func(t *testing.T) {
		stored := testCount(t, pool, `SELECT nik_enc||npwp_enc||bank_account_enc||religion_enc FROM hr_employee WHERE id=$1`, emp)
		if strings.Contains(stored, nik) || strings.Contains(stored, account) || strings.Contains(stored, "Islam") {
			t.Fatal("data sensitif tersimpan polos")
		}
		audit := testCount(t, pool, `SELECT string_agg(COALESCE(after::text,'') || COALESCE(reason,''), ' ') FROM audit_log WHERE entity LIKE 'hr_%'`)
		if strings.Contains(audit, nik) || strings.Contains(audit, account) {
			t.Fatalf("audit memuat data sensitif: %s", audit)
		}
		detail := call("GET", "/api/hr/employees/"+emp, nil, hrCookie, 200)
		sens, _ := detail["sensitive"].(hrRow)
		if sens["nik"] != nik || sens["bankAccount"] != account {
			t.Fatalf("dekripsi: %v", sens)
		}
		if got := call("GET", "/api/hr/employees/"+emp, nil, owner, 200); got["sensitive"] != nil {
			t.Fatal("pemilik tidak boleh menerima data sensitif")
		}
		for _, row := range list("/api/hr/employees", hrCookie) {
			if row["sensitive"] != nil {
				t.Fatal("daftar memuat data sensitif")
			}
		}
		call("GET", "/api/hr/employees", nil, finance, 403)
		call("GET", "/api/hr/employees/"+emp, nil, finance, 403)
		call("GET", "/api/hr/employees", nil, worker, 403)
		call("GET", "/api/hr/employees", nil, sysAdmin, 403)
		call("GET", "/api/hr/employees/"+emp, nil, hrB, 403)
		call("GET", "/api/hr/employees?branchId="+branchA, nil, hrB, 403)
		if rows := list("/api/hr/employees", hrB); len(rows) != 1 || rows[0]["id"] != empB {
			t.Fatalf("cabang B: %v", rows)
		}
		call("POST", "/api/hr/employees", hrRow{"employeeNumber": "K-009", "fullName": "X", "branchId": branchA, "joinDate": "2026-01-01", "workDaysPerWeek": 5}, hrB, 403)
		call("POST", "/api/hr/employees", hrRow{"employeeNumber": "K-010", "fullName": "X", "branchId": branchA, "joinDate": "2026-01-01", "workDaysPerWeek": 5,
			"sensitive": hrRow{"nik": nik}}, hrCookie, 409)
	})

	t.Run("HR02_Organisasi", func(t *testing.T) {
		parent := post("/api/hr/departments", hrRow{"code": "OPS", "name": "Operasional"}, hrCookie)
		child := post("/api/hr/departments", hrRow{"code": "WH", "name": "Gudang", "parentId": parent}, hrCookie)
		call("PUT", "/api/hr/departments/"+parent, hrRow{"code": "OPS", "name": "Operasional", "parentId": child}, hrCookie, 400)
		call("POST", "/api/hr/employees/"+empB+"/changes", hrRow{"changeType": "transfer", "effectiveDate": "2026-12-01", "branchId": branchA, "departmentId": child}, hr2, 403)
		moved := call("POST", "/api/hr/employees/"+empB+"/changes", hrRow{"changeType": "promotion", "effectiveDate": "2026-12-01", "position": "Supervisor", "departmentId": child}, hrCookie, 201)
		if moved["position"] != "Supervisor" || moved["departmentName"] != "Gudang" {
			t.Fatalf("mutasi: %v", moved)
		}
		if n := len(list("/api/hr/employees/"+empB+"/changes", hrCookie)); n != 2 {
			t.Fatalf("riwayat: %d", n)
		}
		a := call("GET", "/api/hr/employees/"+emp, nil, hrCookie, 200)
		call("PUT", "/api/hr/employees/"+old, hrRow{"employeeNumber": "K-002", "fullName": "Karyawan Uji K-002", "joinDate": "2021-03-01", "workDaysPerWeek": 5, "managerId": emp, "version": 1}, hrCookie, 200)
		call("PUT", "/api/hr/employees/"+emp, hrRow{"employeeNumber": "K-001", "fullName": a["fullName"], "joinDate": "2024-01-15", "workDaysPerWeek": 5,
			"userEmail": "worker@sirkula.local", "ptkpStatus": "K/0", "managerId": old, "version": a["version"]}, hrCookie, 400)
	})

	t.Run("HR03_AC30_Kontrak", func(t *testing.T) {
		base := hrRow{"employeeId": emp, "contractNumber": "PKWT-1", "contractType": "pkwt", "startDate": "2026-01-01", "endDate": "2026-12-31"}
		with := func(k string, v any) hrRow {
			m := hrRow{}
			for key, val := range base {
				m[key] = val
			}
			m[k] = v
			return m
		}
		call("POST", "/api/hr/contracts", with("probationEndDate", "2026-03-01"), hrCookie, 400)
		call("POST", "/api/hr/contracts", with("endDate", "2028-01-01"), hrCookie, 400)
		call("POST", "/api/hr/contracts", base, finance, 403)
		call("POST", "/api/hr/contracts", base, hrB, 403)
		id := post("/api/hr/contracts", base, hrCookie)
		call("POST", "/api/hr/contracts", with("contractNumber", "PKWT-1B"), hrCookie, 409)
		call("POST", "/api/hr/contracts", hrRow{"employeeId": emp, "contractNumber": "PKWT-2", "contractType": "pkwt", "startDate": "2027-01-01", "endDate": "2027-06-30"}, hrCookie, 409)

		ext := "/api/hr/contracts/" + id + "/extensions"
		call("POST", ext, hrRow{"endDate": "2028-01-31"}, hrCookie, 400)
		call("POST", ext, hrRow{"endDate": "2027-12-31"}, hrCookie, 201)
		call("POST", ext, hrRow{"endDate": "2028-12-31"}, hrCookie, 201)
		call("POST", ext, hrRow{"endDate": "2029-06-30"}, hrCookie, 409) // AC-30

		comp := call("POST", "/api/hr/contracts/"+id+"/compensation", hrRow{"monthlyWage": "6000000"}, hrCookie, 200)
		if comp["months"] != float64(36) || comp["amount"] != "18000000.00" {
			t.Fatalf("kompensasi: %v", comp)
		}
		end := time.Now().AddDate(0, 0, 10).Format("2006-01-02")
		post("/api/hr/contracts", hrRow{"employeeId": old, "contractNumber": "PKWT-R", "contractType": "pkwt",
			"startDate": time.Now().AddDate(0, -6, 0).Format("2006-01-02"), "endDate": end}, hrCookie)
		soon := list("/api/hr/contracts?endingWithinDays=30", hrCookie)
		if len(soon) != 1 || soon[0]["daysLeft"] == nil || soon[0]["notifyBy"] != time.Now().AddDate(0, 0, 3).Format("2006-01-02") {
			t.Fatalf("pengingat: %v", soon)
		}
	})

	t.Run("HR04_AbsensiDanKunciPeriode", func(t *testing.T) {
		shift := post("/api/hr/shifts", hrRow{"branchId": branchA, "code": "P", "name": "Pagi", "startTime": "08:00", "endTime": "17:00", "breakMinutes": 60, "active": true}, hrCookie)
		att := post("/api/hr/attendance", hrRow{"employeeId": emp, "workDate": "2026-11-02", "shiftId": shift, "clockIn": "08:00", "clockOut": "17:00"}, hrCookie)
		call("POST", "/api/hr/attendance", hrRow{"employeeId": emp, "workDate": "2026-11-02", "clockIn": "09:00"}, hrCookie, 409)

		rows := hrRow{"rows": []hrRow{{"employeeNumber": "K-001", "workDate": "2026-11-03", "clockIn": "08:01", "clockOut": "17:02"}}}
		if got := call("POST", "/api/hr/attendance/import", rows, hrCookie, 200); got["imported"] != float64(1) {
			t.Fatalf("impor: %v", got)
		}
		if got := call("POST", "/api/hr/attendance/import", rows, hrCookie, 200); got["skipped"] != float64(1) {
			t.Fatalf("impor ulang: %v", got)
		}
		call("POST", "/api/hr/attendance/import", hrRow{"rows": []hrRow{
			{"employeeNumber": "K-001", "workDate": "2026-11-04", "clockIn": "08:00"}, {"employeeNumber": "TIDAK-ADA", "workDate": "2026-11-04"}}}, hrCookie, 400)
		if n := testCount(t, pool, `SELECT count(*) FROM hr_attendance WHERE work_date='2026-11-04'`); n != "0" {
			t.Fatalf("impor gagal tersimpan sebagian: %s", n)
		}

		cor := post("/api/hr/attendance/corrections", hrRow{"attendanceId": att, "clockIn": "07:30", "clockOut": "17:00", "status": "present", "reason": "mesin mati"}, hrCookie)
		call("POST", "/api/hr/attendance/periods", hrRow{"branchId": branchA, "startDate": "2026-11-01", "endDate": "2026-11-30"}, hrCookie, 409)
		approve := "/api/hr/attendance/corrections/" + cor + "/approve"
		call("POST", approve, nil, hrCookie, 403) // pembuat sendiri
		call("POST", approve, nil, finance, 403)
		call("POST", approve, nil, hrB, 403)
		call("POST", approve, nil, owner, 200)
		call("POST", approve, nil, owner, 409)
		if v := testCount(t, pool, `SELECT to_char(clock_in,'HH24:MI')||source FROM hr_attendance WHERE id=$1`, att); v != "07:30correction" {
			t.Fatalf("koreksi: %s", v)
		}

		period := post("/api/hr/attendance/periods", hrRow{"branchId": branchA, "startDate": "2026-11-01", "endDate": "2026-11-30"}, hrCookie)
		call("POST", "/api/hr/attendance", hrRow{"employeeId": emp, "workDate": "2026-11-05", "clockIn": "08:00"}, hrCookie, http.StatusUnprocessableEntity)
		call("POST", "/api/hr/attendance/import", hrRow{"rows": []hrRow{{"employeeNumber": "K-001", "workDate": "2026-11-05", "clockIn": "08:00"}}}, hrCookie, http.StatusUnprocessableEntity)
		call("POST", "/api/hr/attendance/corrections", hrRow{"attendanceId": att, "clockIn": "08:00", "status": "present", "reason": "x"}, hrCookie, http.StatusUnprocessableEntity)
		call("POST", "/api/hr/leave/requests", hrRow{"employeeId": emp, "leaveType": "unpaid", "startDate": "2026-11-09", "endDate": "2026-11-09"}, hrCookie, http.StatusUnprocessableEntity)
		call("POST", "/api/hr/overtime", hrRow{"employeeId": emp, "workDate": "2026-11-09", "hours": "1", "instruction": "SPL"}, hrCookie, http.StatusUnprocessableEntity)
		if _, err := appPool.Exec(ctx, `UPDATE hr_attendance SET status='absent' WHERE id=$1`, att); err == nil {
			t.Fatal("database menerima ubahan periode terkunci")
		}
		call("POST", "/api/hr/attendance/periods/"+period+"/reopen", hrRow{"reason": "salah"}, hrCookie, 403)
		call("POST", "/api/hr/attendance/periods/"+period+"/reopen", hrRow{"reason": ""}, owner, 400)
		call("POST", "/api/hr/attendance/periods/"+period+"/reopen", hrRow{"reason": "susulan"}, owner, 200)
		post("/api/hr/attendance", hrRow{"employeeId": emp, "workDate": "2026-11-05", "clockIn": "08:00"}, hrCookie)
	})

	t.Run("HR05_CutiLedger", func(t *testing.T) {
		call("POST", "/api/hr/leave/accrue", hrRow{"asOf": "2026-12-20"}, hrCookie, 200)
		if again := call("POST", "/api/hr/leave/accrue", hrRow{"asOf": "2026-12-20"}, hrCookie, 200); again["granted"] != float64(0) {
			t.Fatalf("akrual tidak idempoten: %v", again)
		}
		balance := func(id, leaveType string) string {
			return testCount(t, pool, `SELECT COALESCE(SUM(days),0)::numeric(8,2) FROM hr_leave_ledger WHERE employee_id=$1 AND leave_type=$2`, id, leaveType)
		}
		if balance(emp, "annual") != "12.00" || balance(old, "long_rest") != "30.00" || balance(old, "annual") != "0.00" {
			t.Fatalf("saldo: %s %s %s", balance(emp, "annual"), balance(old, "long_rest"), balance(old, "annual"))
		}
		// Cuti bersama 24 Des tidak mengurangi; 26-27 akhir pekan.
		post("/api/hr/holidays", hrRow{"holidayDate": "2026-12-24", "name": "Cuti bersama uji", "kind": "joint_leave"}, hrCookie)
		id := post("/api/hr/leave/requests", hrRow{"employeeId": emp, "leaveType": "annual", "startDate": "2026-12-23", "endDate": "2026-12-28", "note": "keluarga"}, hrCookie)
		call("POST", "/api/hr/leave/requests", hrRow{"employeeId": emp, "leaveType": "unpaid", "startDate": "2026-12-28", "endDate": "2026-12-28"}, hrCookie, 409)
		approve := "/api/hr/leave/requests/" + id + "/approve"
		call("POST", approve, nil, hrCookie, 403)
		call("POST", approve, nil, worker, 403)
		call("POST", approve, nil, owner, 200)
		call("POST", approve, nil, owner, 409)
		if balance(emp, "annual") != "9.00" {
			t.Fatalf("setelah cuti: %s", balance(emp, "annual"))
		}
		call("POST", "/api/hr/leave/requests/"+id+"/cancel", nil, hrCookie, 200)
		if balance(emp, "annual") != "12.00" {
			t.Fatalf("setelah batal: %s", balance(emp, "annual"))
		}
		if n := len(list("/api/hr/leave/ledger?employeeId="+emp, hrCookie)); n != 3 {
			t.Fatalf("ledger: %d", n)
		}
		if _, err := pool.Exec(ctx, `UPDATE hr_leave_ledger SET days=99 WHERE employee_id=$1`, emp); err == nil {
			t.Fatal("ledger bisa diubah")
		}
		if _, err := pool.Exec(ctx, `DELETE FROM hr_leave_ledger WHERE employee_id=$1`, emp); err == nil {
			t.Fatal("ledger bisa dihapus")
		}
		call("POST", "/api/hr/leave/requests", hrRow{"employeeId": emp, "leaveType": "annual", "startDate": "2027-01-04", "endDate": "2027-01-29"}, hrCookie, 409)
		call("POST", "/api/hr/leave/requests", hrRow{"employeeId": emp, "leaveType": "menstrual", "startDate": "2026-12-01", "endDate": "2026-12-03"}, hrCookie, 400)
		call("POST", "/api/hr/leave/requests", hrRow{"employeeId": emp, "leaveType": "marriage", "startDate": "2027-02-01", "endDate": "2027-02-04"}, hrCookie, 400)
		call("POST", "/api/hr/leave/requests", hrRow{"employeeId": emp, "leaveType": "maternity", "startDate": "2027-03-01", "endDate": "2027-07-30"}, hrCookie, 400)

		const note = "surat dokter rahasia"
		sick := post("/api/hr/leave/requests", hrRow{"employeeId": emp, "leaveType": "sick", "startDate": "2026-12-14", "endDate": "2026-12-15", "note": note}, hrCookie)
		if strings.Contains(testCount(t, pool, `SELECT note_enc FROM hr_leave_request WHERE id=$1`, sick), note) {
			t.Fatal("keterangan sakit polos")
		}
		if a := testCount(t, pool, `SELECT string_agg(COALESCE(after::text,''), ' ') FROM audit_log WHERE entity='hr_leave_request'`); strings.Contains(a, "sick") || strings.Contains(a, note) {
			t.Fatalf("audit memuat data kesehatan: %s", a)
		}
		seen := func(c *http.Cookie) string {
			for _, r := range list("/api/hr/leave/requests?status=pending", c) {
				if r["id"] == sick {
					v, _ := r["note"].(string)
					return v
				}
			}
			t.Fatal("pengajuan sakit tidak ada")
			return ""
		}
		if seen(hrCookie) != note || seen(owner) != "" {
			t.Fatal("akses keterangan kesehatan salah")
		}
		call("POST", "/api/hr/leave/requests/"+sick+"/reject", nil, owner, 200)

		// Karyawan yang bersangkutan tidak boleh menyetujui cutinya.
		own := post("/api/hr/leave/requests", hrRow{"employeeId": hrSelf, "leaveType": "unpaid", "startDate": "2026-12-07", "endDate": "2026-12-07"}, hrCookie)
		call("POST", "/api/hr/leave/requests/"+own+"/approve", nil, hr2, 403)
		call("POST", "/api/hr/leave/adjustments", hrRow{"employeeId": hrSelf, "leaveType": "annual", "days": "5", "reason": "saldo awal"}, hr2, 403)
		call("POST", "/api/hr/leave/requests/"+own+"/approve", nil, owner, 200)
	})

	t.Run("HR06_AC29_Lembur", func(t *testing.T) {
		ot := call("POST", "/api/hr/overtime", hrRow{"employeeId": emp, "workDate": "2026-12-01", "hours": "3", "instruction": "SPL-001"}, hrCookie, 201)
		if ot["dayType"] != "workday" || ot["multiplierUnits"] != "5.5000" {
			t.Fatalf("AC-29: %v", ot)
		}
		id := ot["id"].(string)
		path := "/api/hr/overtime/" + id
		call("POST", path+"/approve", nil, owner, 409) // tanpa persetujuan pekerja
		call("POST", "/api/hr/overtime/calculate", hrRow{"overtimeId": id, "baseSalary": "1730000"}, hrCookie, 409)
		call("POST", path+"/consent", nil, hrCookie, 400) // SDM wajib menyertakan rujukan tertulis
		call("POST", path+"/consent", nil, hrB, 403)
		if mine := list("/api/hr/my/overtime", worker); len(mine) != 1 {
			t.Fatalf("lembur saya: %v", mine)
		}
		call("POST", path+"/consent", nil, worker, 200)
		call("POST", path+"/approve", nil, worker, 403)
		call("POST", path+"/approve", nil, hrCookie, 403)
		call("POST", path+"/approve", nil, owner, 200)
		pay := call("POST", "/api/hr/overtime/calculate", hrRow{"overtimeId": id, "baseSalary": "1500000", "fixedAllowance": "230000"}, hrCookie, 200)
		if pay["amount"] != "55000.00" { // U = 10.000
			t.Fatalf("upah lembur: %v", pay)
		}
		low := call("POST", "/api/hr/overtime/calculate", hrRow{"overtimeId": id, "baseSalary": "1000000", "totalWage": "2000000"}, hrCookie, 200)
		if low["amount"] != "47687.86" { // dasar 75% x 2.000.000
			t.Fatalf("opsi 75%%: %v", low)
		}

		// Batas 4 jam/hari dan 18 jam/minggu pada hari kerja.
		call("POST", "/api/hr/overtime", hrRow{"employeeId": emp, "workDate": "2026-12-02", "hours": "4.5", "instruction": "SPL"}, hrCookie, 400)
		for _, d := range []string{"2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10"} {
			call("POST", "/api/hr/overtime", hrRow{"employeeId": emp, "workDate": d, "hours": "4", "instruction": "SPL"}, hrCookie, 201)
		}
		call("POST", "/api/hr/overtime", hrRow{"employeeId": emp, "workDate": "2026-12-11", "hours": "3", "instruction": "SPL"}, hrCookie, 400)
		call("POST", "/api/hr/overtime", hrRow{"employeeId": emp, "workDate": "2026-12-11", "hours": "2", "instruction": "SPL"}, hrCookie, 201)
		weekend := call("POST", "/api/hr/overtime", hrRow{"employeeId": emp, "workDate": "2026-12-12", "hours": "10", "instruction": "SPL"}, hrCookie, 201)
		if weekend["dayType"] != "holiday" || weekend["multiplierUnits"] != "23.0000" { // 8x2 + 3 + 4
			t.Fatalf("lembur libur: %v", weekend)
		}
		raw, _ := json.Marshal(list("/api/hr/overtime", hrB))
		if string(raw) != "[]" {
			t.Fatalf("cabang lain melihat lembur: %s", raw)
		}
	})

	t.Run("FungsiPayroll", func(t *testing.T) {
		from, _ := time.Parse("2006-01-02", "2026-12-01")
		to := from.AddDate(0, 0, 30)
		rows, err := hr.ApprovedOvertime(ctx, appPool, branchA, from, to)
		if err != nil || len(rows) != 1 || rows[0].MultiplierUnits.String() != "5.5" {
			t.Fatalf("lembur payroll: %v %v", rows, err)
		}
		people, err := hr.PayrollEmployees(ctx, appPool, branchA, from, to)
		if err != nil || len(people) != 3 {
			t.Fatalf("karyawan payroll: %v %v", people, err)
		}
		if locked, err := hr.PeriodFullyLocked(ctx, appPool, branchA, from, to); err != nil || locked {
			t.Fatalf("kunci: %v %v", locked, err)
		}
		if _, err := hr.ApprovedLeave(ctx, appPool, branchA, from, to); err != nil {
			t.Fatal(err)
		}
		if _, err := hr.AttendanceSummary(ctx, appPool, branchA, from, to); err != nil {
			t.Fatal(err)
		}
		var p hr.LeaveParams
		if err := hr.LoadParams(ctx, appPool, "leave", from, &p); err != nil {
			t.Fatal(err)
		}
		for month, want := range map[int]string{1: "100", 5: "75", 9: "50", 13: "25"} {
			if got := hr.PayPercent(p, "sick", month).String(); got != want {
				t.Fatalf("sakit bulan %d: %s", month, got)
			}
		}
		if n := testCount(t, pool, `SELECT count(*) FROM hr_labor_param WHERE verified`); n != "0" {
			t.Fatalf("parameter tidak boleh verified: %s", n)
		}
		params := list("/api/hr/parameters", hrCookie)
		if len(params) != 4 {
			t.Fatalf("parameter: %d", len(params))
		}
		call("POST", "/api/hr/parameters", hrRow{"code": "pkwt", "effectiveFrom": "2027-10-01", "basis": "uji", "params": hrRow{"salah": 1}}, owner, 400)
		call("POST", "/api/hr/parameters", hrRow{"code": "pkwt", "effectiveFrom": "2027-10-01", "basis": "uji", "params": hrRow{}}, hrCookie, 403)
	})
}
