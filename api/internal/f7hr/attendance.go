package f7hr

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type Holiday struct {
	ID          string `json:"id"`
	HolidayDate string `json:"holidayDate"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
}

func (s *Service) ListHolidays(ctx context.Context, actor *auth.Actor) ([]Holiday, error) {
	if err := access(actor, ""); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, h *Holiday) error { return r.Scan(&h.ID, &h.HolidayDate, &h.Name, &h.Kind) },
		`SELECT id, holiday_date::text, name, kind FROM hr_holiday ORDER BY holiday_date DESC`)
}

func (s *Service) AddHoliday(ctx context.Context, actor *auth.Actor, in Holiday, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	d, err := parseDate(in.HolidayDate, "Tanggal libur")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Name) == "" || (in.Kind != "national" && in.Kind != "joint_leave") {
		return nil, shared.BadRequest("Nama dan jenis libur wajib diisi.")
	}
	id := shared.NewID("hol")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO hr_holiday (id, holiday_date, name, kind) VALUES ($1,$2,$3,$4)`, id, iso(d), strings.TrimSpace(in.Name), in.Kind); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_holiday.create", "hr_holiday", id, "", in, "", meta)
	})
	return map[string]string{"id": id}, err
}

type Shift struct {
	ID           string `json:"id"`
	BranchID     string `json:"branchId"`
	BranchName   string `json:"branchName"`
	Code         string `json:"code"`
	Name         string `json:"name"`
	StartTime    string `json:"startTime"`
	EndTime      string `json:"endTime"`
	BreakMinutes int    `json:"breakMinutes"`
	Active       bool   `json:"active"`
}

func parseClock(raw, label string) (*string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if _, err := time.Parse("15:04", raw); err != nil {
		return nil, shared.BadRequest(label + " wajib berformat JJ:MM.")
	}
	return &raw, nil
}

func (s *Service) ListShifts(ctx context.Context, actor *auth.Actor, branchID string) ([]Shift, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, v *Shift) error {
		return r.Scan(&v.ID, &v.BranchID, &v.BranchName, &v.Code, &v.Name, &v.StartTime, &v.EndTime, &v.BreakMinutes, &v.Active)
	}, `SELECT s.id, s.branch_id, b.name, s.code, s.name, to_char(s.start_time,'HH24:MI'), to_char(s.end_time,'HH24:MI'), s.break_minutes, s.active
		FROM hr_shift s JOIN branch b ON b.id = s.branch_id WHERE s.branch_id = ANY($1) ORDER BY b.name, s.code`, branches)
}

func (s *Service) SaveShift(ctx context.Context, actor *auth.Actor, id string, in Shift, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	start, err := parseClock(in.StartTime, "Jam mulai")
	if err != nil {
		return nil, err
	}
	end, err := parseClock(in.EndTime, "Jam selesai")
	if err != nil {
		return nil, err
	}
	if start == nil || end == nil || strings.TrimSpace(in.Code) == "" || strings.TrimSpace(in.Name) == "" || in.BreakMinutes < 0 {
		return nil, shared.BadRequest("Kode, nama, dan jam shift wajib diisi.")
	}
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if id == "" {
			if err := access(actor, in.BranchID, PermCreate); err != nil {
				return err
			}
			id = shared.NewID("shf")
			if _, err := tx.Exec(ctx, `INSERT INTO hr_shift (id, branch_id, code, name, start_time, end_time, break_minutes, active) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
				id, in.BranchID, strings.TrimSpace(in.Code), strings.TrimSpace(in.Name), start, end, in.BreakMinutes, in.Active); err != nil {
				return err
			}
		} else {
			if err := tx.QueryRow(ctx, `SELECT branch_id FROM hr_shift WHERE id=$1 FOR UPDATE`, id).Scan(&in.BranchID); err != nil {
				return err
			}
			if err := access(actor, in.BranchID, PermCreate); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE hr_shift SET code=$2, name=$3, start_time=$4, end_time=$5, break_minutes=$6, active=$7 WHERE id=$1`,
				id, strings.TrimSpace(in.Code), strings.TrimSpace(in.Name), start, end, in.BreakMinutes, in.Active); err != nil {
				return err
			}
		}
		return audit(ctx, tx, actor, "hr_shift.save", "hr_shift", id, in.BranchID, in, "", meta)
	})
	return map[string]string{"id": id}, err
}

// lockBranchAttendance menyerialkan penulisan dan penguncian absensi per cabang.
func lockBranchAttendance(ctx context.Context, tx pgx.Tx, branchID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('f7hr:att:' || $1, 0))`, branchID)
	return err
}

// requireOpen menolak perubahan pada rentang yang menyentuh periode absensi terkunci.
func requireOpen(ctx context.Context, tx pgx.Tx, branchID string, from, to time.Time) error {
	if err := lockBranchAttendance(ctx, tx, branchID); err != nil {
		return err
	}
	locked, err := PeriodLockedOverlap(ctx, tx, branchID, from, to)
	if err != nil {
		return err
	}
	if locked {
		return shared.PeriodLocked("Periode absensi terkunci.")
	}
	return nil
}

type Attendance struct {
	ID             string `json:"id"`
	EmployeeID     string `json:"employeeId"`
	EmployeeNumber string `json:"employeeNumber"`
	EmployeeName   string `json:"employeeName"`
	WorkDate       string `json:"workDate"`
	ShiftName      string `json:"shiftName"`
	ClockIn        string `json:"clockIn"`
	ClockOut       string `json:"clockOut"`
	Status         string `json:"status"`
	Source         string `json:"source"`
}

type AttendanceInput struct {
	EmployeeID     string `json:"employeeId"`
	EmployeeNumber string `json:"employeeNumber"` // dipakai impor
	WorkDate       string `json:"workDate"`
	ShiftID        string `json:"shiftId"`
	ClockIn        string `json:"clockIn"`
	ClockOut       string `json:"clockOut"`
	Status         string `json:"status"`
}

func validStatus(v string) bool {
	return v == "present" || v == "absent" || v == "leave" || v == "rest_day"
}

func (s *Service) ListAttendance(ctx context.Context, actor *auth.Actor, branchID, from, to string) ([]Attendance, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	f, err := parseDate(from, "Dari tanggal")
	if err != nil {
		return nil, err
	}
	t, err := parseDate(to, "Sampai tanggal")
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, a *Attendance) error {
		return r.Scan(&a.ID, &a.EmployeeID, &a.EmployeeNumber, &a.EmployeeName, &a.WorkDate, &a.ShiftName, &a.ClockIn, &a.ClockOut, &a.Status, &a.Source)
	}, `SELECT a.id, a.employee_id, e.employee_number, e.full_name, a.work_date::text, COALESCE(s.name,''),
			COALESCE(to_char(a.clock_in,'HH24:MI'),''), COALESCE(to_char(a.clock_out,'HH24:MI'),''), a.status, a.source
		FROM hr_attendance a JOIN hr_employee e ON e.id = a.employee_id LEFT JOIN hr_shift s ON s.id = a.shift_id
		WHERE a.branch_id = ANY($1) AND a.work_date BETWEEN $2 AND $3 ORDER BY a.work_date DESC, e.employee_number`, branches, iso(f), iso(t))
}

// insertAttendance; duplicate=true bila catatan identik sudah ada (impor ulang aman).
func (s *Service) insertAttendance(ctx context.Context, tx pgx.Tx, actor *auth.Actor, in AttendanceInput, source string) (id, branchID string, duplicate bool, err error) {
	d, err := parseDate(in.WorkDate, "Tanggal")
	if err != nil {
		return "", "", false, err
	}
	if d.After(today()) {
		return "", "", false, shared.BadRequest("Absensi tidak boleh bertanggal masa depan.")
	}
	clockIn, err := parseClock(in.ClockIn, "Jam masuk")
	if err != nil {
		return "", "", false, err
	}
	clockOut, err := parseClock(in.ClockOut, "Jam keluar")
	if err != nil {
		return "", "", false, err
	}
	if in.Status == "" {
		in.Status = "present"
	}
	if !validStatus(in.Status) {
		return "", "", false, shared.BadRequest("Status absensi tidak valid.")
	}
	emp, err := s.employeeFor(ctx, tx, actor, in.EmployeeID, false)
	if err != nil {
		return "", "", false, err
	}
	if iso(d) < emp.JoinDate || (emp.EndDate != "" && iso(d) > emp.EndDate) {
		return "", "", false, shared.BadRequest("Tanggal di luar masa kerja karyawan.")
	}
	if err := requireOpen(ctx, tx, emp.BranchID, d, d); err != nil {
		return "", "", false, err
	}
	if in.ShiftID != "" {
		var shiftBranch string
		if err := tx.QueryRow(ctx, `SELECT branch_id FROM hr_shift WHERE id=$1`, in.ShiftID).Scan(&shiftBranch); err != nil || shiftBranch != emp.BranchID {
			return "", "", false, shared.BadRequest("Shift tidak tersedia di cabang karyawan.")
		}
	}
	var same bool
	err = tx.QueryRow(ctx, `SELECT clock_in IS NOT DISTINCT FROM $3::time AND clock_out IS NOT DISTINCT FROM $4::time AND status = $5
		FROM hr_attendance WHERE employee_id=$1 AND work_date=$2`, emp.ID, iso(d), clockIn, clockOut, in.Status).Scan(&same)
	switch {
	case err == nil && same && source == "import":
		return "", emp.BranchID, true, nil
	case err == nil:
		return "", "", false, shared.Conflict("Absensi tanggal ini sudah ada; ajukan koreksi.")
	case err != pgx.ErrNoRows:
		return "", "", false, err
	}
	id = shared.NewID("att")
	_, err = tx.Exec(ctx, `INSERT INTO hr_attendance (id, employee_id, branch_id, work_date, shift_id, clock_in, clock_out, status, source, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, id, emp.ID, emp.BranchID, iso(d), nilIfEmpty(in.ShiftID), clockIn, clockOut, in.Status, source, actor.ID)
	return id, emp.BranchID, false, err
}

func (s *Service) CreateAttendance(ctx context.Context, actor *auth.Actor, in AttendanceInput, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	var id string
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		newID, branch, _, err := s.insertAttendance(ctx, tx, actor, in, "manual")
		if err != nil {
			return err
		}
		id = newID
		return audit(ctx, tx, actor, "hr_attendance.create", "hr_attendance", id, branch, map[string]any{"workDate": in.WorkDate}, "", meta)
	})
	return map[string]string{"id": id}, err
}

type ImportInput struct {
	Rows []AttendanceInput `json:"rows"`
}

// ImportAttendance memuat data mesin absen; semua baris masuk atau tidak sama sekali.
func (s *Service) ImportAttendance(ctx context.Context, actor *auth.Actor, in ImportInput, meta system.AuditMeta) (map[string]int, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	if len(in.Rows) == 0 || len(in.Rows) > 5000 {
		return nil, shared.BadRequest("Impor harus berisi 1 sampai 5000 baris.")
	}
	imported, skipped := 0, 0
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		for i, row := range in.Rows {
			if err := tx.QueryRow(ctx, `SELECT id FROM hr_employee WHERE employee_number=$1 AND branch_id = ANY($2)`,
				strings.TrimSpace(row.EmployeeNumber), actor.BranchIDs).Scan(&row.EmployeeID); err != nil {
				return shared.BadRequest(fmt.Sprintf("Baris %d: nomor induk tidak ditemukan.", i+1))
			}
			_, _, dup, err := s.insertAttendance(ctx, tx, actor, row, "import")
			if err != nil {
				if app := shared.AsAppError(err); app != nil {
					app.Message = fmt.Sprintf("Baris %d: %s", i+1, app.Message)
				}
				return err
			}
			if dup {
				skipped++
			} else {
				imported++
			}
		}
		return audit(ctx, tx, actor, "hr_attendance.import", "hr_attendance", shared.NewID("imp"), "", map[string]any{"imported": imported, "skipped": skipped}, "", meta)
	})
	return map[string]int{"imported": imported, "skipped": skipped}, err
}

type Correction struct {
	ID           string `json:"id"`
	AttendanceID string `json:"attendanceId"`
	EmployeeName string `json:"employeeName"`
	WorkDate     string `json:"workDate"`
	OldClockIn   string `json:"oldClockIn"`
	OldClockOut  string `json:"oldClockOut"`
	OldStatus    string `json:"oldStatus"`
	NewClockIn   string `json:"newClockIn"`
	NewClockOut  string `json:"newClockOut"`
	NewStatus    string `json:"newStatus"`
	Reason       string `json:"reason"`
	Status       string `json:"status"`
}

type CorrectionInput struct {
	AttendanceID string `json:"attendanceId"`
	ClockIn      string `json:"clockIn"`
	ClockOut     string `json:"clockOut"`
	Status       string `json:"status"`
	Reason       string `json:"reason"`
}

func (s *Service) ListCorrections(ctx context.Context, actor *auth.Actor, branchID string) ([]Correction, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, c *Correction) error {
		return r.Scan(&c.ID, &c.AttendanceID, &c.EmployeeName, &c.WorkDate, &c.OldClockIn, &c.OldClockOut, &c.OldStatus, &c.NewClockIn, &c.NewClockOut, &c.NewStatus, &c.Reason, &c.Status)
	}, `SELECT c.id, c.attendance_id, e.full_name, a.work_date::text,
			COALESCE(to_char(c.old_clock_in,'HH24:MI'),''), COALESCE(to_char(c.old_clock_out,'HH24:MI'),''), c.old_status,
			COALESCE(to_char(c.new_clock_in,'HH24:MI'),''), COALESCE(to_char(c.new_clock_out,'HH24:MI'),''), c.new_status, c.reason, c.status
		FROM hr_attendance_correction c JOIN hr_attendance a ON a.id = c.attendance_id JOIN hr_employee e ON e.id = a.employee_id
		WHERE a.branch_id = ANY($1) ORDER BY c.requested_at DESC`, branches)
}

func (s *Service) RequestCorrection(ctx context.Context, actor *auth.Actor, in CorrectionInput, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	clockIn, err := parseClock(in.ClockIn, "Jam masuk")
	if err != nil {
		return nil, err
	}
	clockOut, err := parseClock(in.ClockOut, "Jam keluar")
	if err != nil {
		return nil, err
	}
	if !validStatus(in.Status) || strings.TrimSpace(in.Reason) == "" {
		return nil, shared.BadRequest("Status dan alasan koreksi wajib diisi.")
	}
	id := shared.NewID("cor")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var branch string
		var date time.Time
		if err := tx.QueryRow(ctx, `SELECT branch_id, work_date FROM hr_attendance WHERE id=$1`, in.AttendanceID).Scan(&branch, &date); err != nil {
			return err
		}
		if err := access(actor, branch, PermCreate); err != nil {
			return err
		}
		if err := requireOpen(ctx, tx, branch, date, date); err != nil {
			return err
		}
		var pending bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hr_attendance_correction WHERE attendance_id=$1 AND status='pending')`, in.AttendanceID).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return shared.Conflict("Masih ada koreksi yang menunggu keputusan.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hr_attendance_correction (id, attendance_id, old_clock_in, old_clock_out, old_status, new_clock_in, new_clock_out, new_status, reason, requested_by)
			SELECT $1, id, clock_in, clock_out, status, $3, $4, $5, $6, $7 FROM hr_attendance WHERE id=$2`,
			id, in.AttendanceID, clockIn, clockOut, in.Status, strings.TrimSpace(in.Reason), actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_attendance_correction.create", "hr_attendance_correction", id, branch, nil, in.Reason, meta)
	})
	return map[string]string{"id": id}, err
}

func (s *Service) DecideCorrection(ctx context.Context, actor *auth.Actor, id, action string, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermApprove, PermPost); err != nil {
		return nil, err
	}
	status := map[string]string{"approve": "approved", "reject": "rejected"}[action]
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var branch, current, requestedBy, subject, attID string
		var date time.Time
		if err := tx.QueryRow(ctx, `SELECT a.branch_id, c.status, c.requested_by, COALESCE(e.user_id,''), a.id, a.work_date
			FROM hr_attendance_correction c JOIN hr_attendance a ON a.id=c.attendance_id JOIN hr_employee e ON e.id=a.employee_id
			WHERE c.id=$1 FOR UPDATE OF c`, id).Scan(&branch, &current, &requestedBy, &subject, &attID, &date); err != nil {
			return err
		}
		if !actor.HasBranch(branch) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		if current != "pending" {
			return shared.Conflict("Koreksi sudah diputuskan.")
		}
		if err := refuseSelf(actor, requestedBy, subject); err != nil {
			return err
		}
		if status == "approved" {
			if err := requireOpen(ctx, tx, branch, date, date); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE hr_attendance a SET clock_in=c.new_clock_in, clock_out=c.new_clock_out, status=c.new_status, source='correction', updated_at=now()
				FROM hr_attendance_correction c WHERE c.id=$1 AND a.id=$2`, id, attID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE hr_attendance_correction SET status=$2, decided_by=$3, decided_at=now() WHERE id=$1`, id, status, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_attendance_correction."+action, "hr_attendance_correction", id, branch, nil, "", meta)
	})
	return map[string]string{"id": id, "status": status}, err
}

type Period struct {
	ID           string `json:"id"`
	BranchID     string `json:"branchId"`
	BranchName   string `json:"branchName"`
	StartDate    string `json:"startDate"`
	EndDate      string `json:"endDate"`
	Status       string `json:"status"`
	ReopenReason string `json:"reopenReason"`
}

func (s *Service) ListPeriods(ctx context.Context, actor *auth.Actor, branchID string) ([]Period, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, p *Period) error {
		return r.Scan(&p.ID, &p.BranchID, &p.BranchName, &p.StartDate, &p.EndDate, &p.Status, &p.ReopenReason)
	}, `SELECT p.id, p.branch_id, b.name, p.start_date::text, p.end_date::text, p.status, p.reopen_reason
		FROM hr_attendance_period p JOIN branch b ON b.id=p.branch_id WHERE p.branch_id = ANY($1) ORDER BY p.start_date DESC, b.name`, branches)
}

// LockPeriod mengunci absensi; ditolak bila masih ada koreksi, cuti, atau lembur yang menunggu.
func (s *Service) LockPeriod(ctx context.Context, actor *auth.Actor, in Period, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, in.BranchID, PermPost); err != nil {
		return nil, err
	}
	if in.BranchID == "" {
		return nil, shared.BadRequest("Cabang wajib dipilih.")
	}
	start, err := parseDate(in.StartDate, "Dari tanggal")
	if err != nil {
		return nil, err
	}
	end, err := parseDate(in.EndDate, "Sampai tanggal")
	if err != nil {
		return nil, err
	}
	if end.Before(start) {
		return nil, shared.BadRequest("Rentang tanggal tidak valid.")
	}
	id := shared.NewID("hap")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if err := requireOpen(ctx, tx, in.BranchID, start, end); err != nil {
			return err
		}
		var pending int
		if err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM hr_attendance_correction c JOIN hr_attendance a ON a.id=c.attendance_id WHERE c.status='pending' AND a.branch_id=$1 AND a.work_date BETWEEN $2 AND $3)
			+ (SELECT count(*) FROM hr_leave_request WHERE status='pending' AND branch_id=$1 AND start_date <= $3 AND end_date >= $2)
			+ (SELECT count(*) FROM hr_overtime WHERE status='pending' AND branch_id=$1 AND work_date BETWEEN $2 AND $3)`,
			in.BranchID, iso(start), iso(end)).Scan(&pending); err != nil {
			return err
		}
		if pending > 0 {
			return shared.Conflict(fmt.Sprintf("Masih ada %d pengajuan yang menunggu keputusan.", pending))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hr_attendance_period (id, branch_id, start_date, end_date, locked_by) VALUES ($1,$2,$3,$4,$5)`,
			id, in.BranchID, iso(start), iso(end), actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_attendance_period.lock", "hr_attendance_period", id, in.BranchID, map[string]any{"startDate": iso(start), "endDate": iso(end)}, "", meta)
	})
	return map[string]string{"id": id}, err
}

func (s *Service) ReopenPeriod(ctx context.Context, actor *auth.Actor, id, reason string, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermApprove); err != nil {
		return nil, err
	}
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan membuka periode wajib diisi.")
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var branch string
		var pStart, pEnd time.Time
		if err := tx.QueryRow(ctx, `SELECT branch_id, start_date, end_date FROM hr_attendance_period WHERE id=$1`, id).Scan(&branch, &pStart, &pEnd); err != nil {
			return err
		}
		if err := access(actor, branch, PermApprove); err != nil {
			return err
		}
		if err := lockBranchAttendance(ctx, tx, branch); err != nil {
			return err
		}
		// D-28: tolak buka ulang periode jika sudah ada payroll run posted/paid pada masa yang beririsan.
		var payrollPosted bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM payroll_run
				WHERE branch_id = $1 AND status IN ('posted', 'paid')
				  AND period >= $2 AND period <= $3
			)
		`, branch, pStart.Format("2006-01"), pEnd.Format("2006-01")).Scan(&payrollPosted); err != nil {
			return err
		}
		if payrollPosted {
			return shared.Conflict("Periode absensi tidak dapat dibuka karena payroll untuk masa ini sudah diposting atau dibayar.")
		}
		tag, err := tx.Exec(ctx, `UPDATE hr_attendance_period SET status='open', reopened_by=$2, reopened_at=now(), reopen_reason=$3 WHERE id=$1 AND status='locked'`, id, actor.ID, reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return shared.Conflict("Periode sudah terbuka.")
		}
		return audit(ctx, tx, actor, "hr_attendance_period.reopen", "hr_attendance_period", id, branch, nil, reason, meta)
	})
	return map[string]string{"id": id}, err
}
