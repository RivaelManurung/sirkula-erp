package f7hr

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type LeaveTypeOption struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Label  string `json:"label"`
	Ledger bool   `json:"ledger"`
}

func (s *Service) LeaveTypes(ctx context.Context, actor *auth.Actor) ([]LeaveTypeOption, error) {
	if err := access(actor, ""); err != nil {
		return nil, err
	}
	var p LeaveParams
	if err := LoadParams(ctx, s.pool, "leave", today(), &p); err != nil {
		return nil, err
	}
	out := []LeaveTypeOption{}
	for code, t := range p.Types {
		out = append(out, LeaveTypeOption{ID: code, Code: code, Label: t.Label, Ledger: t.Ledger})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out, nil
}

type LeaveBalance struct {
	ID             string `json:"id"`
	EmployeeID     string `json:"employeeId"`
	EmployeeNumber string `json:"employeeNumber"`
	EmployeeName   string `json:"employeeName"`
	LeaveType      string `json:"leaveType"`
	Balance        string `json:"balance"`
}

func (s *Service) Balances(ctx context.Context, actor *auth.Actor, branchID string) ([]LeaveBalance, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, b *LeaveBalance) error {
		if err := r.Scan(&b.EmployeeID, &b.EmployeeNumber, &b.EmployeeName, &b.LeaveType, &b.Balance); err != nil {
			return err
		}
		b.ID = b.EmployeeID + ":" + b.LeaveType
		return nil
	}, `SELECT e.id, e.employee_number, e.full_name, l.leave_type, SUM(l.days)::text FROM hr_leave_ledger l
		JOIN hr_employee e ON e.id=l.employee_id WHERE e.branch_id = ANY($1) GROUP BY e.id, l.leave_type ORDER BY e.employee_number, l.leave_type`, branches)
}

type LedgerEntry struct {
	ID        string    `json:"id"`
	LeaveType string    `json:"leaveType"`
	EntryType string    `json:"entryType"`
	Days      string    `json:"days"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Service) Ledger(ctx context.Context, actor *auth.Actor, employeeID string) ([]LedgerEntry, error) {
	if err := access(actor, ""); err != nil {
		return nil, err
	}
	if _, err := s.employeeFor(ctx, s.pool, actor, employeeID, false); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, l *LedgerEntry) error {
		return r.Scan(&l.ID, &l.LeaveType, &l.EntryType, &l.Days, &l.Reason, &l.CreatedAt)
	}, `SELECT id, leave_type, entry_type, days::text, reason, created_at FROM hr_leave_ledger WHERE employee_id=$1 ORDER BY created_at, id`, employeeID)
}

type AccrueInput struct {
	AsOf string `json:"asOf"`
}

// Accrue memberi hak cuti untuk ulang tahun masa kerja terakhir sampai asOf; aman diulang.
// Pada tahun istirahat panjang, cuti tahunan tidak diberikan (UU 27/2026 Ps. 118).
func (s *Service) Accrue(ctx context.Context, actor *auth.Actor, in AccrueInput, meta system.AuditMeta) (map[string]int, error) {
	if err := access(actor, "", PermPost); err != nil {
		return nil, err
	}
	asOf, err := parseDate(in.AsOf, "Per tanggal")
	if err != nil {
		return nil, err
	}
	if asOf.After(today()) {
		return nil, shared.BadRequest("Hak cuti tidak boleh diberikan untuk masa depan.")
	}
	granted := 0
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var p LeaveParams
		if err := LoadParams(ctx, tx, "leave", asOf, &p); err != nil {
			return err
		}
		annual, long := p.Types["annual"], p.Types["long_rest"]
		type emp struct {
			id   string
			join time.Time
		}
		list, err := collect(ctx, tx, func(r pgx.Rows, e *emp) error { return r.Scan(&e.id, &e.join) },
			`SELECT id, join_date FROM hr_employee WHERE branch_id = ANY($1) AND (end_date IS NULL OR end_date >= $2) ORDER BY id`, actor.BranchIDs, iso(asOf))
		if err != nil {
			return err
		}
		for _, e := range list {
			months := fullMonths(e.join, asOf.AddDate(0, 0, -1))
			if months < annual.AfterMonths || annual.AfterMonths == 0 {
				continue
			}
			year := months / 12
			leaveType, days := "annual", annual.GrantDays
			if long.EveryYears > 0 && year%long.EveryYears == 0 {
				leaveType, days = "long_rest", long.GrantDays
			}
			tag, err := tx.Exec(ctx, `INSERT INTO hr_leave_ledger (id, employee_id, leave_type, entry_type, days, period_key, reason, created_by)
				VALUES ($1,$2,$3,'grant',$4,$5,$6,$7) ON CONFLICT DO NOTHING`,
				shared.NewID("lvl"), e.id, leaveType, days, iso(addMonths(e.join, year*12)), fmt.Sprintf("Hak tahun masa kerja ke-%d", year), actor.ID)
			if err != nil {
				return err
			}
			granted += int(tag.RowsAffected())
		}
		return audit(ctx, tx, actor, "hr_leave.accrue", "hr_leave_ledger", shared.NewID("acr"), "", map[string]any{"asOf": iso(asOf), "granted": granted}, "", meta)
	})
	return map[string]int{"granted": granted}, err
}

type AdjustInput struct {
	EmployeeID string `json:"employeeId"`
	LeaveType  string `json:"leaveType"`
	Days       string `json:"days"`
	Reason     string `json:"reason"`
}

// Adjust menambah entri penyesuaian (saldo awal, hangus sesuai peraturan perusahaan).
func (s *Service) Adjust(ctx context.Context, actor *auth.Actor, in AdjustInput, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermPost, PermApprove); err != nil {
		return nil, err
	}
	days, err := decimal.NewFromString(strings.TrimSpace(in.Days))
	if err != nil || days.IsZero() || !days.Equal(days.Round(2)) || days.Abs().GreaterThan(decimal.NewFromInt(366)) {
		return nil, shared.BadRequest("Jumlah hari tidak valid.")
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, shared.BadRequest("Alasan penyesuaian wajib diisi.")
	}
	id := shared.NewID("lvl")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var p LeaveParams
		if err := LoadParams(ctx, tx, "leave", today(), &p); err != nil {
			return err
		}
		if !p.Types[in.LeaveType].Ledger {
			return shared.BadRequest("Jenis cuti ini tidak memakai saldo.")
		}
		emp, err := s.employeeFor(ctx, tx, actor, in.EmployeeID, true)
		if err != nil {
			return err
		}
		if emp.userID == actor.ID {
			return shared.Forbidden("Anda tidak boleh mengubah saldo cuti sendiri.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hr_leave_ledger (id, employee_id, leave_type, entry_type, days, reason, created_by) VALUES ($1,$2,$3,'adjust',$4,$5,$6)`,
			id, emp.ID, in.LeaveType, days.String(), in.Reason, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_leave.adjust", "hr_leave_ledger", id, emp.BranchID, map[string]any{"days": days.String()}, in.Reason, meta)
	})
	return map[string]string{"id": id}, err
}

type LeaveRequest struct {
	ID           string `json:"id"`
	EmployeeID   string `json:"employeeId"`
	EmployeeName string `json:"employeeName"`
	LeaveType    string `json:"leaveType"`
	StartDate    string `json:"startDate"`
	EndDate      string `json:"endDate"`
	Days         string `json:"days"`
	Note         string `json:"note"`
	Status       string `json:"status"`
}

type LeaveInput struct {
	EmployeeID string `json:"employeeId"`
	LeaveType  string `json:"leaveType"`
	StartDate  string `json:"startDate"`
	EndDate    string `json:"endDate"`
	Note       string `json:"note"`
}

func (s *Service) ListLeave(ctx context.Context, actor *auth.Actor, branchID, status string) ([]LeaveRequest, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	// Keterangan (bisa berisi data kesehatan) hanya untuk pengelola data karyawan.
	showNote := actor.HasPermission(PermCreate)
	return collect(ctx, s.pool, func(r pgx.Rows, v *LeaveRequest) error {
		var enc string
		if err := r.Scan(&v.ID, &v.EmployeeID, &v.EmployeeName, &v.LeaveType, &v.StartDate, &v.EndDate, &v.Days, &enc, &v.Status); err != nil {
			return err
		}
		if !showNote {
			return nil
		}
		note, err := s.open(enc, v.ID+":note")
		v.Note = note
		return err
	}, `SELECT l.id, l.employee_id, e.full_name, l.leave_type, l.start_date::text, l.end_date::text, l.days::text, l.note_enc, l.status
		FROM hr_leave_request l JOIN hr_employee e ON e.id=l.employee_id
		WHERE l.branch_id = ANY($1) AND ($2 = '' OR l.status = $2) ORDER BY l.start_date DESC, e.employee_number`, branches, status)
}

// countDays menghitung hari cuti; libur dan hari istirahat (termasuk cuti bersama) tidak mengurangi.
func countDays(ctx context.Context, q Querier, start, end time.Time, unit string, workDays int) (int, error) {
	holidays, err := holidaySet(ctx, q, start, end)
	if err != nil {
		return 0, err
	}
	n := 0
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if unit == "calendar_days" || (!isRestDay(d, workDays) && !holidays[iso(d)]) {
			n++
		}
	}
	return n, nil
}

// checkLimit menegakkan batas per kejadian. Kelebihan atas batas dasar butuh keterangan.
func checkLimit(t LeaveType, start, end time.Time, days int, hasNote bool) error {
	over := func(msg string) error { return shared.BadRequest(t.Label + ": " + msg) }
	if t.MaxDays > 0 && days > t.MaxDays {
		if days > t.MaxDays+t.ExtraDays {
			return over(fmt.Sprintf("paling lama %d hari.", t.MaxDays+t.ExtraDays))
		}
		if !hasNote {
			return over(fmt.Sprintf("lebih dari %d hari wajib diberi keterangan.", t.MaxDays))
		}
	}
	if t.MaxMonths > 0 || t.MaxExtraDays > 0 {
		limit := func(months int) time.Time { return addMonths(start, months).AddDate(0, 0, t.MaxExtraDays-1) }
		if end.After(limit(t.MaxMonths + t.ExtraMonths)) {
			return over("melebihi lama yang diizinkan.")
		}
		if end.After(limit(t.MaxMonths)) && !hasNote {
			return over("perpanjangan kondisi khusus wajib diberi keterangan.")
		}
	}
	return nil
}

func (s *Service) CreateLeave(ctx context.Context, actor *auth.Actor, in LeaveInput, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	start, err := parseDate(in.StartDate, "Dari tanggal")
	if err != nil {
		return nil, err
	}
	end, err := parseDate(in.EndDate, "Sampai tanggal")
	if err != nil {
		return nil, err
	}
	if end.Before(start) || end.Sub(start) > 400*24*time.Hour {
		return nil, shared.BadRequest("Rentang tanggal tidak valid.")
	}
	id := shared.NewID("lvr")
	var days int
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var p LeaveParams
		if err := LoadParams(ctx, tx, "leave", start, &p); err != nil {
			return err
		}
		t, ok := p.Types[in.LeaveType]
		if !ok {
			return shared.BadRequest("Jenis cuti tidak dikenal.")
		}
		emp, err := s.employeeFor(ctx, tx, actor, in.EmployeeID, false)
		if err != nil {
			return err
		}
		if err := requireOpen(ctx, tx, emp.BranchID, start, end); err != nil {
			return err
		}
		if _, err := s.employeeFor(ctx, tx, actor, emp.ID, true); err != nil {
			return err
		}
		if iso(start) < emp.JoinDate || (emp.EndDate != "" && iso(end) > emp.EndDate) {
			return shared.BadRequest("Tanggal di luar masa kerja karyawan.")
		}
		if days, err = countDays(ctx, tx, start, end, t.Unit, emp.WorkDaysPerWeek); err != nil {
			return err
		}
		if days == 0 {
			return shared.BadRequest("Rentang ini tidak memuat hari kerja.")
		}
		if err := checkLimit(t, start, end, days, strings.TrimSpace(in.Note) != ""); err != nil {
			return err
		}
		var overlap bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hr_leave_request WHERE employee_id=$1 AND status IN ('pending','approved') AND start_date <= $3 AND end_date >= $2)`,
			emp.ID, iso(start), iso(end)).Scan(&overlap); err != nil {
			return err
		}
		if overlap {
			return shared.Conflict("Tanggal bertumpang tindih dengan pengajuan lain.")
		}
		if t.MaxDaysPerMonth > 0 {
			if start.Month() != end.Month() || start.Year() != end.Year() {
				return shared.BadRequest(t.Label + " harus dalam satu bulan.")
			}
			var used decimal.Decimal
			var raw string
			if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(days),0)::text FROM hr_leave_request WHERE employee_id=$1 AND leave_type=$2
				AND status IN ('pending','approved') AND date_trunc('month', start_date) = date_trunc('month', $3::date)`, emp.ID, in.LeaveType, iso(start)).Scan(&raw); err != nil {
				return err
			}
			used, err = decimal.NewFromString(raw)
			if err != nil {
				return err
			}
			if used.Add(decimal.NewFromInt(int64(days))).GreaterThan(decimal.NewFromInt(int64(t.MaxDaysPerMonth))) {
				return shared.BadRequest(fmt.Sprintf("%s: paling lama %d hari per bulan.", t.Label, t.MaxDaysPerMonth))
			}
		}
		if t.Ledger {
			if err := requireBalance(ctx, tx, emp.ID, in.LeaveType, decimal.NewFromInt(int64(days))); err != nil {
				return err
			}
		}
		enc, err := s.seal(strings.TrimSpace(in.Note), id+":note")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hr_leave_request (id, employee_id, branch_id, leave_type, start_date, end_date, days, note_enc, requested_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, emp.ID, emp.BranchID, in.LeaveType, iso(start), iso(end), days, enc, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_leave_request.create", "hr_leave_request", id, emp.BranchID, nil, "", meta)
	})
	return map[string]string{"id": id}, err
}

func requireBalance(ctx context.Context, tx pgx.Tx, employeeID, leaveType string, days decimal.Decimal) error {
	var raw string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(days),0)::text FROM hr_leave_ledger WHERE employee_id=$1 AND leave_type=$2`, employeeID, leaveType).Scan(&raw); err != nil {
		return err
	}
	balance, err := decimal.NewFromString(raw)
	if err != nil {
		return err
	}
	if balance.LessThan(days) {
		return shared.Conflict("Saldo cuti tidak cukup.")
	}
	return nil
}

// DecideLeave: approve | reject (pending), cancel (pending atau approved).
func (s *Service) DecideLeave(ctx context.Context, actor *auth.Actor, id, action string, meta system.AuditMeta) (map[string]string, error) {
	perms := []string{PermApprove, PermPost}
	if action == "cancel" {
		perms = []string{PermCancel}
	}
	if err := access(actor, "", perms...); err != nil {
		return nil, err
	}
	status := map[string]string{"approve": "approved", "reject": "rejected", "cancel": "cancelled"}[action]
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var branch, employeeID, leaveType, rawDays, current, requestedBy, subject string
		var start, end time.Time
		read := func(suffix string) error {
			return tx.QueryRow(ctx, `SELECT l.branch_id, l.employee_id, l.leave_type, l.days::text, l.status, l.requested_by, COALESCE(e.user_id,''), l.start_date, l.end_date
				FROM hr_leave_request l JOIN hr_employee e ON e.id=l.employee_id WHERE l.id=$1`+suffix, id).
				Scan(&branch, &employeeID, &leaveType, &rawDays, &current, &requestedBy, &subject, &start, &end)
		}
		if err := read(""); err != nil {
			return err
		}
		if !actor.HasBranch(branch) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		// Urutan kunci: absensi cabang, karyawan, pengajuan.
		if err := lockBranchAttendance(ctx, tx, branch); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM hr_employee WHERE id=$1 FOR UPDATE`, employeeID); err != nil {
			return err
		}
		if err := read(" FOR UPDATE OF l"); err != nil {
			return err
		}
		if current != "pending" && !(action == "cancel" && current == "approved") {
			return shared.Conflict("Pengajuan sudah diputuskan.")
		}
		if action != "cancel" {
			if err := refuseSelf(actor, requestedBy, subject); err != nil {
				return err
			}
		}
		if action != "reject" {
			if err := requireOpen(ctx, tx, branch, start, end); err != nil {
				return err
			}
		}
		var p LeaveParams
		if err := LoadParams(ctx, tx, "leave", start, &p); err != nil {
			return err
		}
		days, err := decimal.NewFromString(rawDays)
		if err != nil {
			return err
		}
		if p.Types[leaveType].Ledger && (action == "approve" || (action == "cancel" && current == "approved")) {
			entry, signed := "use", days.Neg()
			if action == "approve" {
				if err := requireBalance(ctx, tx, employeeID, leaveType, days); err != nil {
					return err
				}
			} else {
				entry, signed = "reversal", days
			}
			if _, err := tx.Exec(ctx, `INSERT INTO hr_leave_ledger (id, employee_id, leave_type, entry_type, days, request_id, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
				shared.NewID("lvl"), employeeID, leaveType, entry, signed.String(), id, actor.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE hr_leave_request SET status=$2, decided_by=$3, decided_at=now() WHERE id=$1`, id, status, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_leave_request."+action, "hr_leave_request", id, branch, nil, "", meta)
	})
	return map[string]string{"id": id, "status": status}, err
}
