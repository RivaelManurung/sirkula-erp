package f7hr

// Fungsi baca untuk payroll (HR-07+). Pemanggil wajib memeriksa izin dan akses cabang.

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// PeriodLockedOverlap: ada periode absensi terkunci yang menyentuh rentang.
func PeriodLockedOverlap(ctx context.Context, q Querier, branchID string, from, to time.Time) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hr_attendance_period WHERE branch_id=$1 AND status='locked' AND start_date <= $3 AND end_date >= $2)`,
		branchID, iso(from), iso(to)).Scan(&ok)
	return ok, err
}

// PeriodFullyLocked: setiap hari dalam rentang sudah terkunci (syarat sebelum hitung payroll).
func PeriodFullyLocked(ctx context.Context, q Querier, branchID string, from, to time.Time) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM generate_series($2::date, $3::date, interval '1 day') d
		WHERE NOT EXISTS (SELECT 1 FROM hr_attendance_period p WHERE p.branch_id=$1 AND p.status='locked' AND d::date BETWEEN p.start_date AND p.end_date))`,
		branchID, iso(from), iso(to)).Scan(&ok)
	return ok, err
}

// SensitiveData membuka data terenkripsi (rekening, NPWP, agama untuk jadwal THR). Jangan dicatat di log.
func (s *Service) SensitiveData(ctx context.Context, q Querier, employeeID string) (*Sensitive, error) {
	return s.sensitiveOf(ctx, q, employeeID)
}

type PayrollEmployee struct {
	ID, EmployeeNumber, FullName, BranchID, PtkpStatus string
	JoinDate                                           time.Time
	EndDate                                            *time.Time
	WorkDaysPerWeek                                    int
	ContractType                                       string // kosong bila belum ada kontrak
}

// PayrollEmployees: karyawan cabang yang bekerja pada sebagian rentang.
func PayrollEmployees(ctx context.Context, q Querier, branchID string, from, to time.Time) ([]PayrollEmployee, error) {
	return collect(ctx, q, func(r pgx.Rows, e *PayrollEmployee) error {
		return r.Scan(&e.ID, &e.EmployeeNumber, &e.FullName, &e.BranchID, &e.PtkpStatus, &e.JoinDate, &e.EndDate, &e.WorkDaysPerWeek, &e.ContractType)
	}, `SELECT e.id, e.employee_number, e.full_name, e.branch_id, e.ptkp_status, e.join_date, e.end_date, e.work_days_per_week,
		COALESCE((SELECT contract_type FROM hr_contract c WHERE c.employee_id=e.id AND c.start_date <= $3 AND COALESCE(c.ended_at, c.end_date, 'infinity') >= $2
			ORDER BY c.start_date DESC LIMIT 1), '')
		FROM hr_employee e WHERE e.branch_id=$1 AND e.join_date <= $3 AND (e.end_date IS NULL OR e.end_date >= $2) ORDER BY e.employee_number`,
		branchID, iso(from), iso(to))
}

type ApprovedOvertimeRow struct {
	ID, EmployeeID, DayType string
	WorkDate                time.Time
	Hours, MultiplierUnits  decimal.Decimal
}

func ApprovedOvertime(ctx context.Context, q Querier, branchID string, from, to time.Time) ([]ApprovedOvertimeRow, error) {
	return collect(ctx, q, func(r pgx.Rows, o *ApprovedOvertimeRow) error {
		var h, u string
		if err := r.Scan(&o.ID, &o.EmployeeID, &o.DayType, &o.WorkDate, &h, &u); err != nil {
			return err
		}
		var err error
		if o.Hours, err = decimal.NewFromString(h); err != nil {
			return err
		}
		o.MultiplierUnits, err = decimal.NewFromString(u)
		return err
	}, `SELECT id, employee_id, day_type, work_date, hours::text, multiplier_units::text FROM hr_overtime
		WHERE branch_id=$1 AND status='approved' AND work_date BETWEEN $2 AND $3 ORDER BY employee_id, work_date`, branchID, iso(from), iso(to))
}

type ApprovedLeaveRow struct {
	ID, EmployeeID, LeaveType string
	StartDate, EndDate        time.Time
	Days                      decimal.Decimal
}

// ApprovedLeave mengembalikan cuti/izin yang menyentuh rentang; StartDate bisa sebelum rentang.
func ApprovedLeave(ctx context.Context, q Querier, branchID string, from, to time.Time) ([]ApprovedLeaveRow, error) {
	return collect(ctx, q, func(r pgx.Rows, l *ApprovedLeaveRow) error {
		var d string
		if err := r.Scan(&l.ID, &l.EmployeeID, &l.LeaveType, &l.StartDate, &l.EndDate, &d); err != nil {
			return err
		}
		var err error
		l.Days, err = decimal.NewFromString(d)
		return err
	}, `SELECT id, employee_id, leave_type, start_date, end_date, days::text FROM hr_leave_request
		WHERE branch_id=$1 AND status='approved' AND start_date <= $3 AND end_date >= $2 ORDER BY employee_id, start_date`, branchID, iso(from), iso(to))
}

type AttendanceTotals struct {
	EmployeeID            string
	Present, Absent, Away int
}

func AttendanceSummary(ctx context.Context, q Querier, branchID string, from, to time.Time) ([]AttendanceTotals, error) {
	return collect(ctx, q, func(r pgx.Rows, a *AttendanceTotals) error {
		return r.Scan(&a.EmployeeID, &a.Present, &a.Absent, &a.Away)
	},
		`SELECT employee_id, count(*) FILTER (WHERE status='present'), count(*) FILTER (WHERE status='absent'), count(*) FILTER (WHERE status='leave')
		FROM hr_attendance WHERE branch_id=$1 AND work_date BETWEEN $2 AND $3 GROUP BY employee_id ORDER BY employee_id`, branchID, iso(from), iso(to))
}

// PayPercent: persentase upah pada bulan ke-monthIndex (mulai 1) untuk jenis dengan tingkatan (sakit, melahirkan).
// Jenis tanpa tingkatan: 100, kecuali "unpaid" 0.
func PayPercent(p LeaveParams, leaveType string, monthIndex int) decimal.Decimal {
	if leaveType == "unpaid" {
		return decimal.Zero
	}
	tiers := p.Types[leaveType].PayTiers
	end := 0
	for _, t := range tiers {
		end += t.Months
		if t.Months == 0 || monthIndex <= end {
			return t.Percent
		}
	}
	if len(tiers) > 0 {
		return tiers[len(tiers)-1].Percent
	}
	return decimal.NewFromInt(100)
}
