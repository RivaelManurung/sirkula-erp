package f7hr

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const (
	DayWorkday      = "workday"
	DayHoliday      = "holiday"
	DayHolidayShort = "holiday_short" // libur pada hari kerja terpendek (6 hari kerja)
)

// OvertimeUnits mengembalikan jumlah "jam upah" untuk lembur: Σ jam × pengali.
func OvertimeUnits(p OvertimeParams, dayType string, workDaysPerWeek int, hours decimal.Decimal) (decimal.Decimal, error) {
	tiers := p.Workday
	switch {
	case dayType == DayWorkday:
		if hours.GreaterThan(p.WorkdayMaxPerDay) {
			return decimal.Zero, shared.BadRequest(fmt.Sprintf("Lembur hari kerja paling lama %s jam per hari.", p.WorkdayMaxPerDay))
		}
	case workDaysPerWeek == 5:
		tiers = p.HolidayFiveDay
	case dayType == DayHolidayShort:
		tiers = p.HolidaySixDayShort
	default:
		tiers = p.HolidaySixDay
	}
	units, done := decimal.Zero, decimal.Zero
	for _, t := range tiers {
		step := decimal.Min(hours, decimal.NewFromInt(int64(t.UpTo))).Sub(done)
		if !step.IsPositive() {
			break
		}
		units = units.Add(step.Mul(t.Multiplier))
		done = done.Add(step)
	}
	if done.LessThan(hours) {
		return decimal.Zero, shared.BadRequest("Jam lembur melebihi batas tabel pengali.")
	}
	return units, nil
}

// HourlyWage = dasar / divisor; dasar = pokok + tunjangan tetap, minimal minBaseShare × total upah.
// Tidak dibulatkan.
func HourlyWage(p OvertimeParams, base, fixed, total decimal.Decimal) decimal.Decimal {
	wage := base.Add(fixed)
	if floor := total.Mul(p.MinBaseShare); wage.LessThan(floor) {
		wage = floor
	}
	return wage.Div(p.HourlyDivisor)
}

// OvertimePay membulatkan hanya hasil akhir ke 2 desimal.
func OvertimePay(p OvertimeParams, units, base, fixed, total decimal.Decimal) decimal.Decimal {
	wage := base.Add(fixed)
	if floor := total.Mul(p.MinBaseShare); wage.LessThan(floor) {
		wage = floor
	}
	return shared.RoundMoney(units.Mul(wage).Div(p.HourlyDivisor))
}

type Overtime struct {
	ID              string `json:"id"`
	EmployeeID      string `json:"employeeId"`
	EmployeeName    string `json:"employeeName"`
	WorkDate        string `json:"workDate"`
	Hours           string `json:"hours"`
	DayType         string `json:"dayType"`
	MultiplierUnits string `json:"multiplierUnits"`
	Instruction     string `json:"instruction"`
	ConsentMethod   string `json:"consentMethod"`
	Status          string `json:"status"`
}

type OvertimeInput struct {
	EmployeeID  string `json:"employeeId"`
	WorkDate    string `json:"workDate"`
	Hours       string `json:"hours"`
	Instruction string `json:"instruction"`
}

const overtimeSelect = `SELECT o.id, o.employee_id, e.full_name, o.work_date::text, o.hours::text, o.day_type, o.multiplier_units::text,
	o.instruction, COALESCE(o.consent_method,''), o.status FROM hr_overtime o JOIN hr_employee e ON e.id=o.employee_id`

func scanOvertime(r pgx.Rows, o *Overtime) error {
	return r.Scan(&o.ID, &o.EmployeeID, &o.EmployeeName, &o.WorkDate, &o.Hours, &o.DayType, &o.MultiplierUnits, &o.Instruction, &o.ConsentMethod, &o.Status)
}

func (s *Service) ListOvertime(ctx context.Context, actor *auth.Actor, branchID, status string) ([]Overtime, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, scanOvertime, overtimeSelect+` WHERE o.branch_id = ANY($1) AND ($2='' OR o.status=$2) ORDER BY o.work_date DESC, e.employee_number`, branches, status)
}

// MyOvertime: daftar lembur milik pengguna yang tertaut ke data karyawan (tanpa izin SDM).
func (s *Service) MyOvertime(ctx context.Context, actor *auth.Actor) ([]Overtime, error) {
	if actor == nil {
		return nil, shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	return collect(ctx, s.pool, scanOvertime, overtimeSelect+` WHERE e.user_id = $1 ORDER BY o.work_date DESC`, actor.ID)
}

func dayTypeOf(ctx context.Context, q Querier, d time.Time, emp *Employee) (string, error) {
	holidays, err := holidaySet(ctx, q, d, d)
	if err != nil {
		return "", err
	}
	switch {
	case holidays[iso(d)] && emp.WorkDaysPerWeek == 6 && int(d.Weekday()) == emp.ShortestWeekday:
		return DayHolidayShort, nil
	case holidays[iso(d)] || isRestDay(d, emp.WorkDaysPerWeek):
		return DayHoliday, nil
	}
	return DayWorkday, nil
}

func (s *Service) CreateOvertime(ctx context.Context, actor *auth.Actor, in OvertimeInput, meta system.AuditMeta) (*Overtime, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	d, err := parseDate(in.WorkDate, "Tanggal lembur")
	if err != nil {
		return nil, err
	}
	hours, err := decimal.NewFromString(strings.TrimSpace(in.Hours))
	if err != nil || !hours.IsPositive() || !hours.Equal(hours.Round(2)) || hours.GreaterThan(decimal.NewFromInt(24)) {
		return nil, shared.BadRequest("Jam lembur tidak valid.")
	}
	if strings.TrimSpace(in.Instruction) == "" {
		return nil, shared.BadRequest("Perintah lembur tertulis wajib diisi.")
	}
	id := shared.NewID("ovt")
	var out *Overtime
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		emp, err := s.employeeFor(ctx, tx, actor, in.EmployeeID, false)
		if err != nil {
			return err
		}
		if err := requireOpen(ctx, tx, emp.BranchID, d, d); err != nil {
			return err
		}
		if _, err := s.employeeFor(ctx, tx, actor, emp.ID, true); err != nil {
			return err
		}
		if iso(d) < emp.JoinDate || (emp.EndDate != "" && iso(d) > emp.EndDate) {
			return shared.BadRequest("Tanggal di luar masa kerja karyawan.")
		}
		var p OvertimeParams
		if err := LoadParams(ctx, tx, "overtime", d, &p); err != nil {
			return err
		}
		dayType, err := dayTypeOf(ctx, tx, d, emp)
		if err != nil {
			return err
		}
		// Batas harian dan mingguan (Senin-Minggu) dihitung atas semua pengajuan yang belum ditolak.
		monday := d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
		var sameDay, rawWeek string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(hours) FILTER (WHERE work_date=$2),0)::text,
			COALESCE(SUM(hours) FILTER (WHERE day_type='workday'),0)::text FROM hr_overtime
			WHERE employee_id=$1 AND status IN ('pending','approved') AND work_date BETWEEN $3 AND $4`,
			emp.ID, iso(d), iso(monday), iso(monday.AddDate(0, 0, 6))).Scan(&sameDay, &rawWeek); err != nil {
			return err
		}
		if sameDay != "0" {
			return shared.Conflict("Sudah ada pengajuan lembur pada tanggal ini.")
		}
		units, err := OvertimeUnits(p, dayType, emp.WorkDaysPerWeek, hours)
		if err != nil {
			return err
		}
		week, err := decimal.NewFromString(rawWeek)
		if err != nil {
			return err
		}
		if dayType == DayWorkday && week.Add(hours).GreaterThan(p.WorkdayMaxPerWeek) {
			return shared.BadRequest(fmt.Sprintf("Lembur hari kerja paling lama %s jam per minggu.", p.WorkdayMaxPerWeek))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hr_overtime (id, employee_id, branch_id, work_date, hours, day_type, multiplier_units, instruction, requested_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, emp.ID, emp.BranchID, iso(d), hours.String(), dayType, units.String(), strings.TrimSpace(in.Instruction), actor.ID); err != nil {
			return err
		}
		out = &Overtime{ID: id, EmployeeID: emp.ID, EmployeeName: emp.FullName, WorkDate: iso(d), Hours: hours.StringFixed(2), DayType: dayType,
			MultiplierUnits: units.StringFixed(4), Instruction: strings.TrimSpace(in.Instruction), Status: "pending"}
		return audit(ctx, tx, actor, "hr_overtime.create", "hr_overtime", id, emp.BranchID, map[string]any{"workDate": iso(d), "hours": hours.String()}, "", meta)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type OvertimeAction struct {
	// Evidence: rujukan persetujuan tertulis bila dicatat oleh SDM, bukan oleh pekerja sendiri.
	Evidence string `json:"evidence"`
}

// DecideOvertime: consent | approve | reject | cancel. Tanpa persetujuan pekerja tidak bisa disetujui (AC-29).
func (s *Service) DecideOvertime(ctx context.Context, actor *auth.Actor, id, action string, in OvertimeAction, meta system.AuditMeta) (map[string]string, error) {
	if actor == nil {
		return nil, shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	status := map[string]string{"consent": "pending", "approve": "approved", "reject": "rejected", "cancel": "cancelled"}[action]
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var branch, current, requestedBy, subject string
		var date time.Time
		var consented bool
		if err := tx.QueryRow(ctx, `SELECT o.branch_id, o.status, o.requested_by, COALESCE(e.user_id,''), o.work_date, o.consent_at IS NOT NULL
			FROM hr_overtime o JOIN hr_employee e ON e.id=o.employee_id WHERE o.id=$1`, id).
			Scan(&branch, &current, &requestedBy, &subject, &date, &consented); err != nil {
			return err
		}
		self := subject != "" && subject == actor.ID
		var err error
		switch {
		case action == "consent" && self:
		case action == "consent":
			err = access(actor, branch, PermCreate)
		case action == "cancel":
			err = access(actor, branch, PermCancel)
		default:
			err = access(actor, branch, PermApprove, PermPost)
		}
		if err != nil {
			return err
		}
		if err := lockBranchAttendance(ctx, tx, branch); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT status, consent_at IS NOT NULL FROM hr_overtime WHERE id=$1 FOR UPDATE`, id).Scan(&current, &consented); err != nil {
			return err
		}
		if current != "pending" && !(action == "cancel" && current == "approved") {
			return shared.Conflict("Pengajuan sudah diputuskan.")
		}
		if action != "reject" {
			if err := requireOpen(ctx, tx, branch, date, date); err != nil {
				return err
			}
		}
		switch action {
		case "consent":
			if consented {
				return shared.Conflict("Persetujuan pekerja sudah dicatat.")
			}
			method, evidence := "self", ""
			if !self {
				method, evidence = "written", strings.TrimSpace(in.Evidence)
				if evidence == "" {
					return shared.BadRequest("Rujukan persetujuan tertulis pekerja wajib diisi.")
				}
			}
			_, err = tx.Exec(ctx, `UPDATE hr_overtime SET consent_at=now(), consent_by=$2, consent_method=$3, consent_evidence=$4 WHERE id=$1`, id, actor.ID, method, evidence)
		case "approve", "reject":
			if err := refuseSelf(actor, requestedBy, subject); err != nil {
				return err
			}
			if action == "approve" && !consented {
				return shared.Conflict("Lembur belum mendapat persetujuan pekerja.")
			}
			_, err = tx.Exec(ctx, `UPDATE hr_overtime SET status=$2, decided_by=$3, decided_at=now() WHERE id=$1`, id, status, actor.ID)
		case "cancel":
			_, err = tx.Exec(ctx, `UPDATE hr_overtime SET status=$2, decided_by=$3, decided_at=now() WHERE id=$1`, id, status, actor.ID)
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_overtime."+action, "hr_overtime", id, branch, nil, "", meta)
	})
	return map[string]string{"id": id, "status": status}, err
}

type CalculateInput struct {
	OvertimeID     string `json:"overtimeId"`
	BaseSalary     string `json:"baseSalary"`
	FixedAllowance string `json:"fixedAllowance"`
	TotalWage      string `json:"totalWage"`
}

// Calculate menghitung upah lembur yang sudah disetujui; upah tidak disimpan.
func (s *Service) Calculate(ctx context.Context, actor *auth.Actor, in CalculateInput) (map[string]any, error) {
	if err := access(actor, "", PermCreate, PermApprove); err != nil {
		return nil, err
	}
	var amounts [3]decimal.Decimal
	for i, raw := range []string{in.BaseSalary, in.FixedAllowance, in.TotalWage} {
		if strings.TrimSpace(raw) == "" && i > 0 {
			continue
		}
		v, err := shared.ParseMoney(raw)
		if err != nil || v.IsNegative() {
			return nil, shared.BadRequest("Nilai upah tidak valid.")
		}
		amounts[i] = v
	}
	var branch, status, rawUnits string
	var date time.Time
	if err := s.pool.QueryRow(ctx, `SELECT branch_id, status, multiplier_units::text, work_date FROM hr_overtime WHERE id=$1`, in.OvertimeID).
		Scan(&branch, &status, &rawUnits, &date); err != nil {
		return nil, dbErr(err)
	}
	if !actor.HasBranch(branch) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if status != "approved" {
		return nil, shared.Conflict("Hanya lembur yang disetujui yang dapat dihitung.")
	}
	var p OvertimeParams
	if err := LoadParams(ctx, s.pool, "overtime", date, &p); err != nil {
		return nil, err
	}
	units, err := decimal.NewFromString(rawUnits)
	if err != nil {
		return nil, dbErr(err)
	}
	return map[string]any{
		"multiplierUnits": units.String(),
		"hourlyWage":      HourlyWage(p, amounts[0], amounts[1], amounts[2]).StringFixed(6),
		"amount":          shared.FormatMoney(OvertimePay(p, units, amounts[0], amounts[1], amounts[2])),
		"verified":        false,
	}, nil
}
