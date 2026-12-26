package f7payroll

// Keluar dan penyelesaian akhir (HR-16), kalkulator pesangon dan akrual cadangan (HR-15),
// jadwal dan pengingat THR (HR-11).

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type Exit struct {
	ID              string `json:"id"`
	EmployeeID      string `json:"employeeId"`
	EmployeeNumber  string `json:"employeeNumber"`
	EmployeeName    string `json:"employeeName"`
	BranchID        string `json:"branchId"`
	BranchName      string `json:"branchName"`
	ExitType        string `json:"exitType"`
	ExitDate        string `json:"exitDate"`
	Reason          string `json:"reason"`
	HandoverDone    bool   `json:"handoverDone"`
	HandoverNote    string `json:"handoverNote"`
	Assets          string `json:"assets"`
	LoanOutstanding string `json:"loanOutstanding"`
	LeaveBalance    string `json:"leaveBalance"`
}

func (s *Service) ListExits(ctx context.Context, actor *auth.Actor, branchID string) ([]Exit, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, e *Exit) error {
		return r.Scan(&e.ID, &e.EmployeeID, &e.EmployeeNumber, &e.EmployeeName, &e.BranchID, &e.BranchName, &e.ExitType, &e.ExitDate,
			&e.Reason, &e.HandoverDone, &e.HandoverNote, &e.Assets, &e.LoanOutstanding, &e.LeaveBalance)
	}, `SELECT x.id, e.id, e.employee_number, e.full_name, x.branch_id, b.name, x.exit_type, x.exit_date::text, x.reason,
		x.handover_done_at IS NOT NULL, x.handover_note,
		COALESCE((SELECT string_agg(f.code || ' ' || f.name, ', ' ORDER BY f.code) FROM fixed_asset f
			WHERE lower(f.custodian_name)=lower(e.full_name) AND f.branch_id=e.branch_id),''),
		COALESCE((SELECT sum(l.amount - COALESCE((SELECT sum(p.amount) FROM payroll_loan_repayment p WHERE p.loan_id=l.id),0))
			FROM payroll_loan l JOIN cash_transaction t ON t.id=l.cash_transaction_id AND t.status='posted'
			WHERE l.employee_id=e.id AND l.status='approved'),0)::numeric(20,2)::text,
		COALESCE((SELECT sum(days) FROM hr_leave_ledger g WHERE g.employee_id=e.id AND g.leave_type='annual'),0)::text
		FROM payroll_exit x JOIN hr_employee e ON e.id=x.employee_id JOIN branch b ON b.id=x.branch_id
		WHERE x.branch_id = ANY($1) ORDER BY x.exit_date DESC`, branches)
}

type ExitInput struct {
	EmployeeID string `json:"employeeId"`
	ExitType   string `json:"exitType"`
	Reason     string `json:"reason"`
}

// CreateExit memakai tanggal keluar di data karyawan (dikelola di layar Karyawan).
func (s *Service) CreateExit(ctx context.Context, actor *auth.Actor, in ExitInput, meta system.AuditMeta) (map[string]string, error) {
	branch, err := s.employeeBranch(ctx, s.pool, actor, in.EmployeeID, PermCreate)
	if err != nil {
		return nil, err
	}
	if in.ExitType != "resign" && in.ExitType != "phk" && in.ExitType != "retire" && in.ExitType != "contract_end" {
		return nil, shared.BadRequest("Jenis keluar tidak dikenal.")
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, shared.BadRequest("Alasan wajib diisi.")
	}
	id := shared.NewID("pyx")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var end string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(end_date::text,'') FROM hr_employee WHERE id=$1`, in.EmployeeID).Scan(&end); err != nil {
			return err
		}
		if end == "" {
			return shared.Conflict("Isi tanggal keluar di data karyawan lebih dulu.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_exit (id, employee_id, branch_id, exit_type, exit_date, reason, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, id, in.EmployeeID, branch, in.ExitType, end, strings.TrimSpace(in.Reason), actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_exit.create", "payroll_exit", id, branch, map[string]any{"exitType": in.ExitType}, "", meta)
	})
	return map[string]string{"id": id}, err
}

// ConfirmHandover menandai serah terima aset dan pekerjaan selesai.
func (s *Service) ConfirmHandover(ctx context.Context, actor *auth.Actor, id, note string, meta system.AuditMeta) (map[string]string, error) {
	if err := manage(actor, "", PermCreate); err != nil {
		return nil, err
	}
	if strings.TrimSpace(note) == "" {
		return nil, shared.BadRequest("Catatan serah terima wajib diisi.")
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var branch string
		if err := tx.QueryRow(ctx, `SELECT branch_id FROM payroll_exit WHERE id=$1 FOR UPDATE`, id).Scan(&branch); err != nil {
			return err
		}
		if err := manage(actor, branch, PermCreate); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE payroll_exit SET handover_note=$2, handover_done_by=$3, handover_done_at=now() WHERE id=$1`,
			id, strings.TrimSpace(note), actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_exit.handover", "payroll_exit", id, branch, nil, "", meta)
	})
	return map[string]string{"id": id}, err
}

func stepMonths(steps []YearStep, years int) int {
	months, from := 0, -1
	for _, s := range steps {
		if years >= s.FromYears && s.FromYears > from {
			months, from = s.Months, s.FromYears
		}
	}
	return months
}

type SeveranceInput struct {
	EmployeeID        string `json:"employeeId"`
	Date              string `json:"date"`
	Wage              string `json:"wage"`
	Reason            string `json:"reason"`
	Multiplier        string `json:"multiplier"`
	ServiceMultiplier string `json:"serviceMultiplier"`
}

type SeveranceResult struct {
	ServiceYears      int    `json:"serviceYears"`
	SeveranceMonths   int    `json:"severanceMonths"`
	ServiceMonths     int    `json:"serviceMonths"`
	Multiplier        string `json:"multiplier"`
	ServiceMultiplier string `json:"serviceMultiplier"`
	Severance         string `json:"severance"`
	ServicePay        string `json:"servicePay"`
	Total             string `json:"total"`
	Verified          bool   `json:"verified"`
	Note              string `json:"note"`
}

// Severance menghitung uang pesangon dan penghargaan masa kerja; tidak menyimpan apa pun.
func (s *Service) Severance(ctx context.Context, actor *auth.Actor, in SeveranceInput) (*SeveranceResult, error) {
	if _, err := s.employeeBranch(ctx, s.pool, actor, in.EmployeeID, PermCreate, PermApprove); err != nil {
		return nil, err
	}
	date, err := parseDate(in.Date, "Tanggal keluar")
	if err != nil {
		return nil, err
	}
	wage, err := money(in.Wage, "Upah sebulan")
	if err != nil || !wage.IsPositive() {
		return nil, shared.BadRequest("Upah sebulan wajib diisi.")
	}
	var cfg SeveranceConfig
	if err := loadConfig(ctx, s.pool, "severance", date, &cfg); err != nil {
		return nil, err
	}
	factor := func(raw, label string) (decimal.Decimal, error) {
		if raw == "" {
			if v, ok := cfg.ReasonMultipliers[in.Reason]; ok {
				return v, nil
			}
			return decimal.Zero, shared.Conflict("Pengali " + label + " untuk alasan ini belum dikonfigurasi; isi sesuai dasar hukumnya.")
		}
		v, err := decimal.NewFromString(raw)
		if err != nil || v.IsNegative() || v.GreaterThan(decimal.NewFromInt(10)) {
			return v, shared.BadRequest("Pengali " + label + " tidak valid.")
		}
		return v, nil
	}
	m1, err := factor(in.Multiplier, "pesangon")
	if err != nil {
		return nil, err
	}
	m2, err := factor(in.ServiceMultiplier, "penghargaan masa kerja")
	if err != nil {
		return nil, err
	}
	out := &SeveranceResult{Multiplier: m1.String(), ServiceMultiplier: m2.String(),
		Note: "Belum termasuk uang penggantian hak dan PPh atas pesangon."}
	var join string
	if err := s.pool.QueryRow(ctx, `SELECT join_date::text FROM hr_employee WHERE id=$1`, in.EmployeeID).Scan(&join); err != nil {
		return nil, dbErr(err)
	}
	start, err := parseDate(join, "Tanggal masuk")
	if err != nil {
		return nil, err
	}
	out.ServiceYears = serviceMonths(start, date) / 12
	out.SeveranceMonths, out.ServiceMonths = stepMonths(cfg.Severance, out.ServiceYears), stepMonths(cfg.Service, out.ServiceYears)
	severance := shared.RoundMoney(wage.Mul(decimal.NewFromInt(int64(out.SeveranceMonths))).Mul(m1))
	service := shared.RoundMoney(wage.Mul(decimal.NewFromInt(int64(out.ServiceMonths))).Mul(m2))
	out.Severance, out.ServicePay, out.Total = fm(severance), fm(service), fm(severance.Add(service))
	return out, nil
}

type Accrual struct {
	ID         string `json:"id"`
	BranchName string `json:"branchName"`
	Period     string `json:"period"`
	Amount     string `json:"amount"`
}

func (s *Service) ListAccruals(ctx context.Context, actor *auth.Actor) ([]Accrual, error) {
	if err := totalsAccess(actor, ""); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, a *Accrual) error { return r.Scan(&a.ID, &a.BranchName, &a.Period, &a.Amount) },
		`SELECT a.id, b.name, a.period, a.amount::text FROM payroll_severance_accrual a JOIN branch b ON b.id=a.branch_id
		WHERE a.branch_id = ANY($1) ORDER BY a.period DESC, b.name`, actor.BranchIDs)
}

type AccrualInput struct {
	BranchID string `json:"branchId"`
	Period   string `json:"period"`
	Amount   string `json:"amount"`
}

// PostAccrual membukukan akrual cadangan pesangon sebesar nilai yang diisi (rincian menunggu PP,
// PRD V-28). Sekali per cabang per masa.
func (s *Service) PostAccrual(ctx context.Context, actor *auth.Actor, in AccrualInput, meta system.AuditMeta) (map[string]string, error) {
	if err := manage(actor, in.BranchID, PermPost); err != nil {
		return nil, err
	}
	amount, err := money(in.Amount, "Nilai akrual")
	if err != nil || !amount.IsPositive() || in.BranchID == "" {
		return nil, shared.BadRequest("Cabang dan nilai akrual wajib diisi.")
	}
	_, end, err := parsePeriod(in.Period)
	if err != nil {
		return nil, err
	}
	id := shared.NewID("psa")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('f7payroll:ledger', 0))`); err != nil {
			return err
		}
		var existing, stored string
		err := tx.QueryRow(ctx, `SELECT id, amount::text FROM payroll_severance_accrual WHERE branch_id=$1 AND period=$2`, in.BranchID, in.Period).Scan(&existing, &stored)
		if err == nil {
			if !dec(stored).Equal(amount) {
				return shared.Conflict("Akrual masa ini sudah dibukukan; koreksi lewat jurnal manual.")
			}
			id = existing
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		expense, err := account(ctx, tx, "severance_expense", "5-2120")
		if err != nil {
			return err
		}
		liability, err := account(ctx, tx, "severance_liability", "2-1500")
		if err != nil {
			return err
		}
		memo := "Akrual cadangan pesangon " + in.Period
		entry, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType: "PYR", DefaultPrefix: "PYR", BranchID: in.BranchID, PostingDate: iso(end),
			SourceType: "payroll_severance", SourceID: id, Purpose: "post", Memo: memo,
			Lines: []accounting.JournalLineInput{signed(expense, in.BranchID, amount, memo), signed(liability, in.BranchID, amount.Neg(), memo)},
		}, meta)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_severance_accrual (id, branch_id, period, amount, journal_entry_id, created_by)
			VALUES ($1,$2,$3,$4::numeric,$5,$6)`, id, in.BranchID, in.Period, fm(amount), entry, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_severance.accrue", "payroll_severance_accrual", id, in.BranchID,
			map[string]any{"period": in.Period}, "", meta)
	})
	return map[string]string{"id": id}, err
}

type THRHoliday struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	HolidayDate string   `json:"holidayDate"`
	Religions   []string `json:"religions"`
}

func (s *Service) ListTHRHolidays(ctx context.Context, actor *auth.Actor) ([]THRHoliday, error) {
	if err := manage(actor, ""); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, h *THRHoliday) error { return r.Scan(&h.ID, &h.Name, &h.HolidayDate, &h.Religions) },
		`SELECT id, name, holiday_date::text, religions FROM payroll_thr_holiday ORDER BY holiday_date DESC`)
}

func (s *Service) AddTHRHoliday(ctx context.Context, actor *auth.Actor, in THRHoliday, meta system.AuditMeta) (map[string]string, error) {
	if err := manage(actor, "", PermCreate); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	religions := []string{}
	for _, r := range in.Religions {
		if r = strings.TrimSpace(r); r != "" {
			religions = append(religions, r)
		}
	}
	if in.Name == "" || len(religions) == 0 {
		return nil, shared.BadRequest("Nama hari raya dan agama wajib diisi.")
	}
	day, err := parseDate(in.HolidayDate, "Tanggal hari raya")
	if err != nil {
		return nil, err
	}
	id := shared.NewID("thr")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_thr_holiday (id, name, holiday_date, religions, created_by) VALUES ($1,$2,$3,$4,$5)`,
			id, in.Name, iso(day), religions, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_thr_holiday.create", "payroll_thr_holiday", id, "", map[string]any{"name": in.Name}, "", meta)
	})
	return map[string]string{"id": id}, err
}

type THRReminder struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	HolidayDate string `json:"holidayDate"`
	DueDate     string `json:"dueDate"`
	BranchName  string `json:"branchName"`
	Status      string `json:"status"` // status run, atau "none"
	Late        bool   `json:"late"`
}

// THRReminders: hari raya dalam 30 hari ke depan atau sudah lewat tenggat yang THR-nya belum dibayar.
func (s *Service) THRReminders(ctx context.Context, actor *auth.Actor) ([]THRReminder, error) {
	branches, err := scope(actor, "")
	if err != nil {
		return nil, err
	}
	var cfg THRConfig
	if err := loadConfig(ctx, s.pool, "thr", today(), &cfg); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, v *THRReminder) error {
		return r.Scan(&v.ID, &v.Name, &v.HolidayDate, &v.DueDate, &v.BranchName, &v.Status, &v.Late)
	}, `SELECT h.id || ':' || b.id, h.name, h.holiday_date::text, (h.holiday_date - $3::int)::text, b.name, COALESCE(r.status,'none'),
			(h.holiday_date - $3::int) < $2::date
		FROM payroll_thr_holiday h CROSS JOIN branch b
		LEFT JOIN payroll_run r ON r.thr_holiday_id=h.id AND r.branch_id=b.id AND r.status NOT IN ('cancelled','reversed')
		WHERE b.id = ANY($1) AND b.active AND h.holiday_date <= $2::date + 30 AND h.holiday_date >= $2::date - 60
			AND COALESCE(r.status,'none') <> 'paid'
		ORDER BY h.holiday_date, b.name`, branches, iso(today()), cfg.PayDaysBefore)
}
