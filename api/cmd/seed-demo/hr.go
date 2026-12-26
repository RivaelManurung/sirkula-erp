package main

import (
	"fmt"
	"strings"
)

func seedHR(t team, m masters) {
	h := t.hr
	h.module("hr-and-payroll")

	// Departments (HR-01)
	depts := map[string]string{}
	h.run("departments", func() {
		for _, d := range [][2]string{
			{"OPS", "Operasional & Gudang"},
			{"SLS", "Penjualan & Pemasaran"},
			{"FIN", "Keuangan & Akuntansi"},
			{"SDM", "Sumber Daya Manusia"},
			{"PRD", "Produksi & Mutu"},
		} {
			depts[d[0]] = h.ensure("/api/hr/departments", "code", d[0], obj{"name": d[1]})
		}
	})

	// Employees (HR-01, HR-02)
	empSpecs := []struct {
		code, name, dept, title string
		branchIdx               int
		salary                  string
	}{
		{"EMP-001", "Hendra Wijaya", "OPS", "Direktur Utama", 0, "22000000"},
		{"EMP-002", "Siti Rahmawati", "FIN", "Manajer Keuangan", 0, "14000000"},
		{"EMP-003", "Dewi Lestari", "FIN", "Akuntan Senior", 0, "11000000"},
		{"EMP-004", "Budi Santoso", "OPS", "Staf Pembelian", 0, "8500000"},
		{"EMP-005", "Agus Prasetyo", "OPS", "Kepala Gudang Jakarta", 0, "9000000"},
		{"EMP-006", "Slamet Riyadi", "OPS", "Pengemudi Ekspedisi", 1, "6200000"},
		{"EMP-007", "Tono Gunawan", "SLS", "Manajer Penjualan", 0, "15000000"},
		{"EMP-008", "Fajar Nugroho", "SLS", "Sales Executive", 0, "7500000"},
		{"EMP-009", "Lina Marlina", "SLS", "Kasir Toko", 0, "5800000"},
		{"EMP-010", "Nadia Putri", "SDM", "Staf SDM & Payroll", 0, "8200000"},
		{"EMP-011", "Darmawan Putra", "PRD", "Supervisor Produksi", 0, "9500000"},
		{"EMP-012", "Eko Saputra", "OPS", "Kepala Gudang Surabaya", 1, "8800000"},
	}

	empIDs := map[string]string{}
	h.run("employees", func() {
		for i, e := range empSpecs {
			body := obj{
				"fullName":        e.name,
				"branchId":        m.branches[e.branchIdx],
				"jobTitle":        e.title,
				"joinDate":        "2024-01-02", // sudah >1 tahun, berhak cuti tahunan
				"status":          "active",
				"ptkpStatus":      "TK/0",
				"workDaysPerWeek": 5,
				"email":           fmt.Sprintf("%s@karyawan.sirkula.example", strings.ToLower(e.code)),
				"phone":           fmt.Sprintf("08150000%04d", i+1),
			}
			if did := depts[e.dept]; did != "" {
				body["departmentId"] = did
			}
			id := h.ensure("/api/hr/employees", "employeeNumber", e.code, body)
			empIDs[e.code] = id
		}
	})

	// Contracts (HR-03)
	h.run("contracts", func() {
		for i, e := range empSpecs {
			eid := empIDs[e.code]
			if eid == "" {
				continue
			}
			cType := "pkwtt"
			if i%3 == 1 {
				cType = "pkwt"
			}
			body := obj{
				"employeeId":     eid,
				"contractType":   cType,
				"contractNumber": fmt.Sprintf("PK-%s-2026", e.code),
				"startDate":      monthDay(1, 2),
				"baseSalary":     e.salary,
				"notes":          "Kontrak kerja aktif tahun 2026",
			}
			if cType == "pkwt" {
				body["endDate"] = later(90)
			}
			h.ensureBy("/api/hr/contracts?employeeId="+eid, func(row obj) bool {
				return str(row, "employeeId") == eid
			}, body)
		}
	})

	// Attendance logs (HR-04) — last 5 days for first 5 employees
	h.run("attendance", func() {
		fromDate, toDate := day(5), day(0)
		for d := 0; d < 5; d++ {
			dt := day(d)
			for _, code := range []string{"EMP-004", "EMP-005", "EMP-008", "EMP-009", "EMP-011"} {
				eid := empIDs[code]
				if eid == "" {
					continue
				}
				h.ensureBy("/api/hr/attendance?from="+fromDate+"&to="+toDate+"&employeeId="+eid, func(row obj) bool {
					return str(row, "employeeId") == eid && strings.HasPrefix(str(row, "workDate"), dt)
				}, obj{
					"employeeId": eid,
					"workDate":   dt,
					"checkIn":    "08:00",
					"checkOut":   "17:00",
					"status":     "present",
				})
			}
		}
	})

	// Leave requests (HR-05)
	h.run("leave", func() {
		if eid := empIDs["EMP-008"]; eid != "" {
			h.run("leave-accrue", func() {
				h.send("POST", "/api/hr/leave/accrue", obj{"asOf": day(0)}, "")
			})
			h.ensureBy("/api/hr/leave/requests", func(row obj) bool {
				return str(row, "employeeId") == eid && strings.Contains(str(row, "reason"), "Urusan keluarga")
			}, obj{
				"employeeId": eid,
				"leaveType":  "annual",
				"startDate":  later(10),
				"endDate":    later(11),
				"reason":     "Urusan keluarga di luar kota",
			})
		}
	})

	// Overtime requests (HR-06)
	h.run("overtime", func() {
		if eid := empIDs["EMP-005"]; eid != "" {
			h.ensureBy("/api/hr/overtime", func(row obj) bool {
				return str(row, "employeeId") == eid && strings.HasPrefix(str(row, "workDate"), day(2))
			}, obj{
				"employeeId":  eid,
				"workDate":    day(2),
				"hours":       "2.5",
				"instruction": "SPL-2026-12-001: Stok opname akhir tahun gudang Jakarta",
			})
		}
	})

	// Employee loan / kasbon (HR-13)
	h.run("loans", func() {
		if eid := empIDs["EMP-006"]; eid != "" {
			h.ensureBy("/api/payroll/loans", func(row obj) bool {
				return str(row, "employeeId") == eid
			}, obj{
				"employeeId":  eid,
				"amount":      "3000000",
				"installment": "500000",
				"startPeriod": "2026-10",
			})
		}
	})

	// Payroll salary setup (HR-07)
	h.run("payroll-salaries", func() {
		var basicCompID string
		for _, comp := range h.list("/api/payroll/components") {
			if str(comp, "kind") == "earning" || strings.Contains(strings.ToLower(str(comp, "name")), "pokok") {
				basicCompID = str(comp, "id")
				break
			}
		}
		if basicCompID == "" {
			return
		}
		for _, e := range empSpecs {
			eid := empIDs[e.code]
			if eid == "" {
				continue
			}
			h.ensureBy("/api/payroll/employees/"+eid+"/salaries", func(row obj) bool {
				return str(row, "componentId") == basicCompID
			}, obj{
				"componentId":   basicCompID,
				"effectiveFrom": monthDay(1, 1),
				"amount":        e.salary,
			})
		}
	})

	// Payroll runs for Oct, Nov (HR-08)
	h.run("payroll-runs", func() {
		for _, mo := range []int{10, 11} {
			period := monthDay(mo, 1)[:7]
			h.ensureBy("/api/payroll/runs", func(row obj) bool {
				return str(row, "period") == period && str(row, "branchId") == m.branches[0]
			}, obj{
				"branchId": m.branches[0],
				"period":   period,
				"payDate":  monthDay(mo, 25),
				"notes":    fmt.Sprintf("Penggajian karyawan Jakarta %s", period),
			})
		}
	})
}
