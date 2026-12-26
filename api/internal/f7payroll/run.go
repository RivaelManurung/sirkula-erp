package f7payroll

// Alur payroll (HR-08): draft → hitung → tinjau selisih → setujui → kunci → posting → bayar,
// dengan reversal sebagai pengganti ubah.

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/f7hr"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Run hanya memuat total; aman untuk Finance dan Akuntan.
type Run struct {
	ID            string `json:"id"`
	Number        string `json:"number"`
	BranchID      string `json:"branchId"`
	BranchName    string `json:"branchName"`
	RunType       string `json:"runType"`
	Period        string `json:"period"`
	PostingDate   string `json:"postingDate"`
	HolidayName   string `json:"holidayName"`
	HolidayDate   string `json:"holidayDate"`
	Status        string `json:"status"`
	Version       int    `json:"version"`
	PaidDate      string `json:"paidDate"`
	EmployeeCount int    `json:"employeeCount"`
	Gross         string `json:"gross"`
	Tax           string `json:"tax"`
	BPJSEmployee  string `json:"bpjsEmployee"`
	BPJSEmployer  string `json:"bpjsEmployer"`
	Deductions    string `json:"deductions"`
	Net           string `json:"net"`
}

const runSelect = `SELECT r.id, r.number, r.branch_id, b.name, r.run_type, r.period, r.posting_date::text,
	COALESCE(h.name,''), COALESCE(h.holiday_date::text,''), r.status, r.version, COALESCE(r.paid_date::text,''),
	count(l.id), COALESCE(sum(l.earnings+l.tax_allowance),0)::numeric(20,2)::text, COALESCE(sum(l.tax),0)::numeric(20,2)::text,
	COALESCE(sum(l.bpjs_employee),0)::numeric(20,2)::text, COALESCE(sum(l.bpjs_employer),0)::numeric(20,2)::text,
	COALESCE(sum(l.other_deductions+l.loan_deduction),0)::numeric(20,2)::text, COALESCE(sum(l.net),0)::numeric(20,2)::text
	FROM payroll_run r JOIN branch b ON b.id=r.branch_id LEFT JOIN payroll_thr_holiday h ON h.id=r.thr_holiday_id
	LEFT JOIN payroll_line l ON l.run_id=r.id`

const runGroup = ` GROUP BY r.id, b.name, h.name, h.holiday_date`

func scanRun(r pgx.Rows, v *Run) error {
	return r.Scan(&v.ID, &v.Number, &v.BranchID, &v.BranchName, &v.RunType, &v.Period, &v.PostingDate, &v.HolidayName, &v.HolidayDate,
		&v.Status, &v.Version, &v.PaidDate, &v.EmployeeCount, &v.Gross, &v.Tax, &v.BPJSEmployee, &v.BPJSEmployer, &v.Deductions, &v.Net)
}

// totalsAccess: pengelola payroll, atau pemegang izin total jurnal.
func totalsAccess(actor *auth.Actor, branchID string) error {
	return auth.AuthorizeAny(actor, []string{PermView, PermCreate, PermApprove, PermPost}, branchID)
}

func (s *Service) ListRuns(ctx context.Context, actor *auth.Actor, branchID string) ([]Run, error) {
	if err := totalsAccess(actor, branchID); err != nil {
		return nil, err
	}
	branches := append([]string{}, actor.BranchIDs...)
	if branchID != "" {
		branches = []string{branchID}
	}
	return collect(ctx, s.pool, scanRun, runSelect+` WHERE r.branch_id = ANY($1)`+runGroup+` ORDER BY r.period DESC, r.number DESC`, branches)
}

type RunLine struct {
	ID              string `json:"id"`
	EmployeeID      string `json:"employeeId"`
	EmployeeNumber  string `json:"employeeNumber"`
	EmployeeName    string `json:"employeeName"`
	Earnings        string `json:"earnings"`
	TaxAllowance    string `json:"taxAllowance"`
	TaxableGross    string `json:"taxableGross"`
	Tax             string `json:"tax"`
	BPJSEmployee    string `json:"bpjsEmployee"`
	BPJSEmployer    string `json:"bpjsEmployer"`
	OtherDeductions string `json:"otherDeductions"`
	LoanDeduction   string `json:"loanDeduction"`
	Net             string `json:"net"`
	PreviousNet     string `json:"previousNet"`
	Difference      string `json:"difference"`
	LastPeriod      bool   `json:"lastPeriod"`
}

type RunDetail struct {
	Run
	Lines []RunLine `json:"lines"`
	// Karyawan yang ada di payroll bulan lalu tetapi tidak di run ini.
	Missing []string `json:"missing"`
	// Denda keterlambatan THR (Permenaker 6/2016); ditampilkan, tidak dijurnal otomatis.
	LatePenalty string `json:"latePenalty"`
}

func (s *Service) runSummary(ctx context.Context, q querier, id string) (*Run, error) {
	rows, err := collect(ctx, q, scanRun, runSelect+` WHERE r.id=$1`+runGroup, id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, shared.NotFound("Payroll tidak ditemukan.")
	}
	return &rows[0], nil
}

// GetRun mengembalikan rincian per orang hanya untuk pengelola payroll.
func (s *Service) GetRun(ctx context.Context, actor *auth.Actor, id string) (*RunDetail, error) {
	if err := totalsAccess(actor, ""); err != nil {
		return nil, err
	}
	run, err := s.runSummary(ctx, s.pool, id)
	if err != nil {
		return nil, err
	}
	if err := totalsAccess(actor, run.BranchID); err != nil {
		return nil, err
	}
	out := &RunDetail{Run: *run, Lines: []RunLine{}, Missing: []string{}, LatePenalty: "0.00"}
	if manage(actor, run.BranchID) != nil {
		return out, nil
	}
	period, _, err := parsePeriod(run.Period)
	if err != nil {
		return nil, err
	}
	previous := period.AddDate(0, -1, 0).Format("2006-01")
	const prior = `SELECT l.employee_id, sum(l.net) AS net FROM payroll_line l JOIN payroll_run r ON r.id=l.run_id
		WHERE r.period=$2 AND r.branch_id=$3 AND r.run_type='regular' AND r.status NOT IN ('cancelled','reversed','draft') GROUP BY l.employee_id`
	out.Lines, err = collect(ctx, s.pool, func(r pgx.Rows, v *RunLine) error {
		return r.Scan(&v.ID, &v.EmployeeID, &v.EmployeeNumber, &v.EmployeeName, &v.Earnings, &v.TaxAllowance, &v.TaxableGross, &v.Tax,
			&v.BPJSEmployee, &v.BPJSEmployer, &v.OtherDeductions, &v.LoanDeduction, &v.Net, &v.LastPeriod, &v.PreviousNet, &v.Difference)
	}, `SELECT l.id, e.id, e.employee_number, e.full_name, l.earnings::text, l.tax_allowance::text, l.taxable_gross::text, l.tax::text,
		l.bpjs_employee::text, l.bpjs_employer::text, l.other_deductions::text, l.loan_deduction::text, l.net::text, l.last_period,
		COALESCE(p.net::numeric(20,2)::text,''), COALESCE((l.net - p.net)::numeric(20,2)::text,'')
		FROM payroll_line l JOIN hr_employee e ON e.id=l.employee_id LEFT JOIN (`+prior+`) p ON p.employee_id=l.employee_id
		WHERE l.run_id=$1 ORDER BY e.employee_number`, id, previous, run.BranchID)
	if err != nil {
		return nil, err
	}
	if run.RunType == "regular" && run.EmployeeCount > 0 {
		out.Missing, err = collect(ctx, s.pool, func(r pgx.Rows, v *string) error { return r.Scan(v) },
			`SELECT e.employee_number || ' · ' || e.full_name FROM (`+prior+`) p JOIN hr_employee e ON e.id=p.employee_id
			WHERE NOT EXISTS (SELECT 1 FROM payroll_line l WHERE l.run_id=$1 AND l.employee_id=p.employee_id) ORDER BY 1`, id, previous, run.BranchID)
		if err != nil {
			return nil, err
		}
	}
	if run.RunType == "thr" && run.HolidayDate != "" {
		var cfg THRConfig
		day, err := parseDate(run.HolidayDate, "Hari raya")
		if err != nil {
			return nil, err
		}
		if err := loadConfig(ctx, s.pool, "thr", day, &cfg); err != nil {
			return nil, err
		}
		paid := today()
		if run.PaidDate != "" {
			if paid, err = parseDate(run.PaidDate, "Tanggal bayar"); err != nil {
				return nil, err
			}
		}
		if paid.After(day.AddDate(0, 0, -cfg.PayDaysBefore)) {
			out.LatePenalty = fm(shared.RoundMoney(dec(run.Gross).Mul(cfg.LatePenaltyRate).Div(hundred)))
		}
	}
	return out, nil
}

type RunInput struct {
	BranchID     string `json:"branchId"`
	RunType      string `json:"runType"`
	Period       string `json:"period"`
	PostingDate  string `json:"postingDate"`
	THRHolidayID string `json:"thrHolidayId"`
	ExitID       string `json:"exitId"`
}

func (s *Service) CreateRun(ctx context.Context, actor *auth.Actor, in RunInput, meta system.AuditMeta) (map[string]string, error) {
	if err := manage(actor, in.BranchID, PermCreate); err != nil {
		return nil, err
	}
	if in.BranchID == "" {
		return nil, shared.BadRequest("Cabang wajib dipilih.")
	}
	if in.RunType == "" {
		in.RunType = "regular"
	}
	var holiday, exit *string
	switch in.RunType {
	case "regular":
	case "thr":
		if in.THRHolidayID == "" {
			return nil, shared.BadRequest("Hari raya wajib dipilih.")
		}
		holiday = &in.THRHolidayID
	case "final":
		if in.ExitID == "" {
			return nil, shared.BadRequest("Data keluar wajib dipilih.")
		}
		exit = &in.ExitID
	default:
		return nil, shared.BadRequest("Jenis payroll tidak dikenal.")
	}
	_, end, err := parsePeriod(in.Period)
	if err != nil {
		return nil, err
	}
	posting := end
	if in.PostingDate != "" {
		if posting, err = parseDate(in.PostingDate, "Tanggal jurnal"); err != nil {
			return nil, err
		}
	}
	if posting.Format("2006-01") != in.Period {
		return nil, shared.BadRequest("Tanggal jurnal harus di dalam masa pajak.")
	}
	id := shared.NewID("pyr")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if exit != nil {
			var branch string
			var day time.Time
			if err := tx.QueryRow(ctx, `SELECT branch_id, exit_date FROM payroll_exit WHERE id=$1`, *exit).Scan(&branch, &day); err != nil {
				return shared.BadRequest("Data keluar tidak ditemukan.")
			}
			if branch != in.BranchID || day.Format("2006-01") != in.Period {
				return shared.BadRequest("Cabang dan masa harus sama dengan data keluar.")
			}
		}
		number, err := system.NextDocNumberTx(ctx, tx, "PAYROLL", in.BranchID, iso(posting))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_run (id, number, branch_id, run_type, period, posting_date, thr_holiday_id, exit_id, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, number, in.BranchID, in.RunType, in.Period, iso(posting), holiday, exit, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_run.create", "payroll_run", id, in.BranchID,
			map[string]any{"number": number, "period": in.Period, "runType": in.RunType}, "", meta)
	})
	return map[string]string{"id": id}, err
}

// lockRun mengunci run dan memeriksa izin pada cabangnya.
func lockRun(ctx context.Context, tx pgx.Tx, actor *auth.Actor, id string, perm string) (runInfo, error) {
	var r runInfo
	if err := auth.Authorize(actor, perm, ""); err != nil {
		return r, err
	}
	err := tx.QueryRow(ctx, `SELECT id, number, branch_id, run_type, period, status, COALESCE(thr_holiday_id,''), COALESCE(exit_id,''),
		created_by, COALESCE(calculated_by,''), COALESCE(journal_entry_id,''), posting_date, version FROM payroll_run WHERE id=$1 FOR UPDATE`, id).
		Scan(&r.id, &r.number, &r.branchID, &r.runType, &r.period, &r.status, &r.holidayID, &r.exitID, &r.createdBy, &r.calculatedBy, &r.journalID, &r.postingDate, &r.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, shared.NotFound("Payroll tidak ditemukan.")
	}
	if err != nil {
		return r, dbErr(err)
	}
	return r, auth.Authorize(actor, perm, r.branchID)
}

func (r runInfo) expect(states ...string) error {
	for _, s := range states {
		if r.status == s {
			return nil
		}
	}
	return shared.Conflict("Aksi tidak bisa dilakukan pada status payroll saat ini.")
}

func runAudit(ctx context.Context, tx pgx.Tx, actor *auth.Actor, r runInfo, action, reason string, meta system.AuditMeta) error {
	return audit(ctx, tx, actor, "payroll_run."+action, "payroll_run", r.id, r.branchID,
		map[string]any{"number": r.number, "period": r.period}, reason, meta)
}

type AdjustmentInput struct {
	EmployeeID  string `json:"employeeId"`
	ComponentID string `json:"componentId"`
	Amount      string `json:"amount"`
}

// AddAdjustment menambah komponen sekali bayar; hasil hitung sebelumnya dibuang.
func (s *Service) AddAdjustment(ctx context.Context, actor *auth.Actor, runID string, in AdjustmentInput, meta system.AuditMeta) (map[string]string, error) {
	amount, err := money(in.Amount, "Nilai")
	if err != nil {
		return nil, err
	}
	if !amount.IsPositive() {
		return nil, shared.BadRequest("Nilai harus lebih dari 0.")
	}
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockRun(ctx, tx, actor, runID, PermCreate)
		if err != nil {
			return err
		}
		if err := r.expect("draft", "calculated"); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hr_employee WHERE id=$1 AND branch_id=$2)`, in.EmployeeID, r.branchID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return shared.BadRequest("Karyawan bukan milik cabang payroll ini.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM payroll_line WHERE run_id=$1`, runID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_adjustment (id, run_id, employee_id, component_id, amount, created_by)
			VALUES ($1,$2,$3,$4,$5::numeric,$6) ON CONFLICT (run_id, employee_id, component_id) DO UPDATE SET amount=$5::numeric, created_by=$6`,
			shared.NewID("pya"), runID, in.EmployeeID, in.ComponentID, fm(amount), actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE payroll_run SET status='draft', version=version+1 WHERE id=$1`, runID); err != nil {
			return err
		}
		return runAudit(ctx, tx, actor, r, "adjust", "", meta)
	})
	return map[string]string{"id": runID}, err
}

// Calculate menghitung ulang semua baris run yang belum disetujui.
func (s *Service) Calculate(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) (*Run, error) {
	var out *Run
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockRun(ctx, tx, actor, id, PermCreate)
		if err != nil {
			return err
		}
		if err := r.expect("draft", "calculated"); err != nil {
			return err
		}
		c, err := s.newCalc(ctx, tx, r)
		if err != nil {
			return err
		}
		var lines []line
		switch r.runType {
		case "thr":
			lines, err = s.computeTHR(c)
		case "final":
			lines, err = s.computeFinal(c)
		default:
			lines, err = s.computeRegular(c)
		}
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			return shared.Conflict("Tidak ada karyawan yang bisa dihitung.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM payroll_line WHERE run_id=$1`, id); err != nil {
			return err
		}
		for _, l := range lines {
			if err := insertLine(ctx, tx, id, l); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE payroll_run SET status='calculated', calculated_by=$2, version=version+1 WHERE id=$1`, id, actor.ID); err != nil {
			return err
		}
		if out, err = s.runSummary(ctx, tx, id); err != nil {
			return err
		}
		return runAudit(ctx, tx, actor, r, "calculate", "", meta)
	})
	return out, err
}

type ActionInput struct {
	Reason        string `json:"reason"`
	Date          string `json:"date"`
	BankAccountID string `json:"bankAccountId"`
}

// Act menjalankan approve, lock, reopen, cancel, post, pay, atau reverse. Posting idempoten.
func (s *Service) Act(ctx context.Context, actor *auth.Actor, id, action string, in ActionInput, meta system.AuditMeta) (*Run, error) {
	perms := map[string]string{"approve": PermApprove, "lock": PermPost, "reopen": PermCreate, "cancel": PermCreate,
		"post": PermPost, "pay": PermPay, "reverse": PermCancel}
	perm, ok := perms[action]
	if !ok {
		return nil, shared.BadRequest("Aksi tidak dikenal.")
	}
	var out *Run
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		// Posting, bayar, dan reversal diserialkan agar akumulasi pajak dan kasbon konsisten.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('f7payroll:ledger', 0))`); err != nil {
			return err
		}
		r, err := lockRun(ctx, tx, actor, id, perm)
		if err != nil {
			return err
		}
		done := func() error {
			out, err = s.runSummary(ctx, tx, id)
			return err
		}
		// Pengulangan aksi yang sudah berhasil tidak menulis apa pun.
		if (action == "post" && (r.status == "posted" || r.status == "paid")) || (action == "pay" && r.status == "paid") ||
			(action == "reverse" && r.status == "reversed") {
			return done()
		}
		set := ""
		args := []any{id}
		switch action {
		case "approve":
			if err := r.expect("calculated"); err != nil {
				return err
			}
			if actor.ID == r.createdBy || actor.ID == r.calculatedBy {
				return shared.Forbidden("Pembuat atau penghitung payroll tidak boleh menyetujuinya.")
			}
			if err := checkApproverDuties(ctx, tx, actor.ID, r); err != nil {
				return err
			}
			set, args = "status='approved', approved_by=$2, approved_at=now()", append(args, actor.ID)
		case "lock":
			if err := r.expect("approved"); err != nil {
				return err
			}
			set, args = "status='locked', locked_by=$2", append(args, actor.ID)
		case "reopen", "cancel":
			if err := r.expect("draft", "calculated", "approved", "locked"); err != nil {
				return err
			}
			if strings.TrimSpace(in.Reason) == "" {
				return shared.BadRequest("Alasan wajib diisi.")
			}
			if action == "cancel" {
				set = "status='cancelled'"
			} else {
				set = "status='draft', approved_by=NULL, approved_at=NULL, locked_by=NULL"
			}
		case "post":
			if err := r.expect("locked"); err != nil {
				return err
			}
			entry, err := s.post(ctx, tx, actor, r, meta)
			if err != nil {
				return err
			}
			set, args = "status='posted', journal_entry_id=$2, posted_by=$3, posted_at=now()", append(args, entry, actor.ID)
		case "pay":
			if err := r.expect("posted"); err != nil {
				return err
			}
			entry, date, err := s.pay(ctx, tx, actor, r, in, meta)
			if err != nil {
				return err
			}
			set, args = "status='paid', payment_journal_id=NULLIF($2,''), paid_date=$3, paid_by=$4", append(args, entry, date, actor.ID)
		case "unpay":
			if err := r.expect("paid"); err != nil {
				return err
			}
			if _, err := s.unpay(ctx, tx, actor, r, in, meta); err != nil {
				return err
			}
			set = "status='posted', payment_journal_id=NULL, paid_date=NULL, paid_by=NULL"
		case "reverse":
			if err := r.expect("posted"); err != nil {
				return err
			}
			entry, err := s.reverse(ctx, tx, actor, r, in, meta)
			if err != nil {
				return err
			}
			set, args = "status='reversed', reversal_journal_id=$2, reverse_reason=$3", append(args, entry, strings.TrimSpace(in.Reason))
		}
		if _, err := tx.Exec(ctx, `UPDATE payroll_run SET `+set+`, version=version+1 WHERE id=$1`, args...); err != nil {
			return err
		}
		if action == "reopen" {
			if _, err := tx.Exec(ctx, `DELETE FROM payroll_line WHERE run_id=$1`, id); err != nil {
				return err
			}
		}
		if err := runAudit(ctx, tx, actor, r, action, strings.TrimSpace(in.Reason), meta); err != nil {
			return err
		}
		return done()
	})
	return out, err
}

// checkApproverDuties: penerima gaji, pengisi penyesuaian, dan pengisi perubahan gaji yang
// baru pertama berlaku di run ini tidak boleh menyetujui run tersebut.
func checkApproverDuties(ctx context.Context, tx pgx.Tx, userID string, r runInfo) error {
	_, periodEnd, err := parsePeriod(r.period)
	if err != nil {
		return err
	}
	var payee, adjusted, salaried bool
	if err := tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM payroll_line l JOIN hr_employee e ON e.id=l.employee_id WHERE l.run_id=$1 AND e.user_id=$2),
		EXISTS (SELECT 1 FROM payroll_adjustment WHERE run_id=$1 AND created_by=$2)
			OR EXISTS (SELECT 1 FROM audit_log WHERE entity='payroll_run' AND entity_id=$1 AND action='payroll_run.adjust' AND actor_id=$2),
		EXISTS (SELECT 1 FROM payroll_line l JOIN payroll_salary s ON s.employee_id=l.employee_id
			WHERE l.run_id=$1 AND s.created_by=$2 AND s.effective_from <= $3::date
				AND s.created_at > COALESCE((SELECT max(p.approved_at) FROM payroll_run p JOIN payroll_line pl ON pl.run_id=p.id
					WHERE pl.employee_id=l.employee_id AND p.id<>$1 AND p.status IN ('approved','locked','posted','paid')), '-infinity'))`,
		r.id, userID, iso(periodEnd)).Scan(&payee, &adjusted, &salaried); err != nil {
		return err
	}
	switch {
	case payee:
		return shared.Forbidden("Penerima gaji dalam run ini tidak boleh menyetujuinya.")
	case adjusted:
		return shared.Forbidden("Pengisi penyesuaian di run ini tidak boleh menyetujuinya.")
	case salaried:
		return shared.Forbidden("Pengisi perubahan gaji yang dipakai run ini tidak boleh menyetujuinya.")
	}
	return nil
}

// account mencari akun dari pemetaan transaksi payroll, lalu kode template.
func account(ctx context.Context, q querier, key, code string) (string, error) {
	var id string
	err := q.QueryRow(ctx, `SELECT account_id FROM account_mapping WHERE scope_type='transaction' AND scope_key='payroll' AND mapping_key=$1`, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = q.QueryRow(ctx, `SELECT id FROM account WHERE code=$1 AND NOT is_group AND active`, code).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.Conflict("Akun payroll " + code + " belum ada; petakan akun \"" + key + "\" lebih dulu.")
	}
	return id, dbErr(err)
}

// signed membuat baris debit (positif) atau kredit (negatif).
func signed(accountID, branchID string, amount decimal.Decimal, memo string) accounting.JournalLineInput {
	l := accounting.JournalLineInput{AccountID: accountID, BranchID: branchID, Memo: memo}
	if amount.IsPositive() {
		l.Debit = amount
	} else {
		l.Credit = amount.Neg()
	}
	return l
}

type totals struct{ earnings, allowance, tax, bpjsEmployee, bpjsEmployer, other, loan, net decimal.Decimal }

func runTotals(ctx context.Context, q querier, id string) (totals, error) {
	var v [8]string
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(earnings),0)::text, COALESCE(sum(tax_allowance),0)::text, COALESCE(sum(tax),0)::text,
		COALESCE(sum(bpjs_employee),0)::text, COALESCE(sum(bpjs_employer),0)::text, COALESCE(sum(other_deductions),0)::text,
		COALESCE(sum(loan_deduction),0)::text, COALESCE(sum(net),0)::text FROM payroll_line WHERE run_id=$1`, id).
		Scan(&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7])
	return totals{dec(v[0]), dec(v[1]), dec(v[2]), dec(v[3]), dec(v[4]), dec(v[5]), dec(v[6]), dec(v[7])}, dbErr(err)
}

// journalLines menyusun jurnal agregat per akun; tidak ada nama atau nilai per orang.
func journalLines(ctx context.Context, q querier, r runInfo, t totals) ([]accounting.JournalLineInput, error) {
	memo := "Payroll " + r.number + " " + r.period
	var out []accounting.JournalLineInput
	for _, part := range []struct {
		key, code string
		amount    decimal.Decimal // positif = debit
	}{
		{"salary_expense", "5-2100", t.earnings.Add(t.allowance)},
		{"bpjs_expense", "5-2110", t.bpjsEmployer},
		{"pph21_payable", "2-1410", t.tax.Neg()},
		{"bpjs_payable", "2-1420", t.bpjsEmployee.Add(t.bpjsEmployer).Neg()},
		{"deduction_payable", "2-1430", t.other.Neg()},
		{"employee_receivable", "1-1700", t.loan.Neg()},
		{"salary_payable", "2-1400", t.net.Neg()},
	} {
		if part.amount.IsZero() {
			continue
		}
		acc, err := account(ctx, q, part.key, part.code)
		if err != nil {
			return nil, err
		}
		out = append(out, signed(acc, r.branchID, part.amount, memo))
	}
	return out, nil
}

func (s *Service) post(ctx context.Context, tx pgx.Tx, actor *auth.Actor, r runInfo, meta system.AuditMeta) (string, error) {
	start, end, err := parsePeriod(r.period)
	if err != nil {
		return "", err
	}
	if r.runType == "regular" {
		locked, err := f7hr.PeriodFullyLocked(ctx, tx, r.branchID, start, end)
		if err != nil {
			return "", dbErr(err)
		}
		if !locked {
			return "", shared.Conflict("Periode absensi sudah dibuka lagi; kunci dan hitung ulang.")
		}
	}
	type row struct{ employeeID, stamp, loan string }
	lines, err := collect(ctx, tx, func(rows pgx.Rows, v *row) error { return rows.Scan(&v.employeeID, &v.stamp, &v.loan) },
		`SELECT employee_id, basis_stamp, loan_deduction::text FROM payroll_line WHERE run_id=$1 ORDER BY employee_id`, r.id)
	if err != nil {
		return "", err
	}
	stale := shared.Conflict("Data payroll lain berubah sejak dihitung; buka kembali lalu hitung ulang.")
	for _, l := range lines {
		h, err := loadHistory(ctx, tx, l.employeeID, r.id, start)
		if err != nil {
			return "", err
		}
		if h.stamp() != l.stamp {
			return "", stale
		}
		if err := repay(ctx, tx, r, l.employeeID, dec(l.loan)); err != nil {
			return "", err
		}
	}
	t, err := runTotals(ctx, tx, r.id)
	if err != nil {
		return "", err
	}
	jl, err := journalLines(ctx, tx, r, t)
	if err != nil {
		return "", err
	}
	entry, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "PYR", DefaultPrefix: "PYR", BranchID: r.branchID, PostingDate: iso(r.postingDate),
		SourceType: "payroll_run", SourceID: r.id, Purpose: "post", Memo: "Payroll " + r.number + " " + r.period, Lines: jl,
	}, meta)
	return entry, err
}

func (s *Service) pay(ctx context.Context, tx pgx.Tx, actor *auth.Actor, r runInfo, in ActionInput, meta system.AuditMeta) (string, string, error) {
	date, err := parseDate(in.Date, "Tanggal bayar")
	if err != nil {
		return "", "", err
	}
	if date.Before(r.postingDate.AddDate(0, 0, -31)) {
		return "", "", shared.BadRequest("Tanggal bayar terlalu jauh sebelum tanggal jurnal.")
	}
	t, err := runTotals(ctx, tx, r.id)
	if err != nil {
		return "", "", err
	}
	if t.net.IsZero() {
		return "", iso(date), nil
	}
	var bank string
	if err := tx.QueryRow(ctx, `SELECT account_id FROM bank_account WHERE id=$1 AND branch_id=$2 AND active`, in.BankAccountID, r.branchID).Scan(&bank); err != nil {
		return "", "", shared.BadRequest("Rekening kas/bank cabang ini tidak ditemukan atau tidak aktif.")
	}
	payable, err := account(ctx, tx, "salary_payable", "2-1400")
	if err != nil {
		return "", "", err
	}
	memo := "Pembayaran payroll " + r.number
	entry, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "PYR", DefaultPrefix: "PYR", BranchID: r.branchID, PostingDate: iso(date),
		SourceType: "payroll_run", SourceID: r.id, Purpose: "pay", Memo: memo,
		Lines: []accounting.JournalLineInput{signed(payable, r.branchID, t.net, memo), signed(bank, r.branchID, t.net.Neg(), memo)},
	}, meta)
	return entry, iso(date), err
}

// D-11: batalkan pembayaran payroll (jurnal balik bayar) agar run paid dapat dibalik/dikoreksi.
func (s *Service) unpay(ctx context.Context, tx pgx.Tx, actor *auth.Actor, r runInfo, in ActionInput, meta system.AuditMeta) (string, error) {
	if strings.TrimSpace(in.Reason) == "" {
		return "", shared.BadRequest("Alasan pembatalan pembayaran wajib diisi.")
	}
	var payJEID *string
	if err := tx.QueryRow(ctx, `SELECT payment_journal_id FROM payroll_run WHERE id=$1`, r.id).Scan(&payJEID); err != nil {
		return "", err
	}
	if payJEID == nil || strings.TrimSpace(*payJEID) == "" {
		return "", nil
	}
	date := today()
	if in.Date != "" {
		var err error
		if date, err = parseDate(in.Date, "Tanggal batal bayar"); err != nil {
			return "", err
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT account_id, branch_id, debit::text, credit::text, COALESCE(memo,'')
		FROM journal_line WHERE journal_entry_id = $1 ORDER BY line_no
	`, *payJEID)
	if err != nil {
		return "", err
	}
	var lines []accounting.JournalLineInput
	for rows.Next() {
		var accID, branchID, dStr, cStr, memo string
		if err := rows.Scan(&accID, &branchID, &dStr, &cStr, &memo); err != nil {
			rows.Close()
			return "", err
		}
		lines = append(lines, accounting.JournalLineInput{
			AccountID: accID,
			BranchID:  branchID,
			Debit:     dec(cStr),
			Credit:    dec(dStr),
			Memo:      "Batal bayar: " + memo,
		})
	}
	rows.Close()
	if len(lines) == 0 {
		return "", shared.Conflict("Jurnal pembayaran payroll tidak ditemukan.")
	}
	entry, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "PYR", DefaultPrefix: "PYR", BranchID: r.branchID, PostingDate: iso(date), ReversesID: *payJEID,
		SourceType: "payroll_run", SourceID: r.id, Purpose: "unpay", Memo: "Batal bayar payroll " + r.number + ": " + strings.TrimSpace(in.Reason), Lines: lines,
	}, meta)
	return entry, err
}

func (s *Service) reverse(ctx context.Context, tx pgx.Tx, actor *auth.Actor, r runInfo, in ActionInput, meta system.AuditMeta) (string, error) {
	if strings.TrimSpace(in.Reason) == "" {
		return "", shared.BadRequest("Alasan reversal wajib diisi.")
	}
	date := today()
	if in.Date != "" {
		var err error
		if date, err = parseDate(in.Date, "Tanggal reversal"); err != nil {
			return "", err
		}
	}
	if date.Before(r.postingDate) {
		return "", shared.BadRequest("Tanggal reversal tidak boleh sebelum tanggal jurnal asli.")
	}
	var later []string
	later, err := collect(ctx, tx, func(rows pgx.Rows, v *string) error { return rows.Scan(v) },
		`SELECT DISTINCT o.number FROM payroll_run o JOIN payroll_line ol ON ol.run_id=o.id JOIN payroll_run me ON me.id=$1
		WHERE o.id<>me.id AND o.status IN ('posted','paid') AND left(o.period,4)=left(me.period,4)
			AND (o.period > me.period OR (o.period = me.period AND o.posted_at > me.posted_at))
			AND EXISTS (SELECT 1 FROM payroll_line ml WHERE ml.run_id=me.id AND ml.employee_id=ol.employee_id)`, r.id)
	if err != nil {
		return "", err
	}
	if len(later) > 0 {
		sort.Strings(later)
		return "", shared.Conflict("Reversal dulu payroll yang dihitung sesudahnya: " + strings.Join(later, ", ") + ".")
	}
	t, err := runTotals(ctx, tx, r.id)
	if err != nil {
		return "", err
	}
	jl, err := journalLines(ctx, tx, r, t)
	if err != nil {
		return "", err
	}
	for i := range jl {
		jl[i].Debit, jl[i].Credit = jl[i].Credit, jl[i].Debit
	}
	if _, err := tx.Exec(ctx, `INSERT INTO payroll_loan_repayment (id, loan_id, run_id, employee_id, amount)
		SELECT 'plr-' || gen_random_uuid(), loan_id, run_id, employee_id, -sum(amount) FROM payroll_loan_repayment
		WHERE run_id=$1 GROUP BY loan_id, run_id, employee_id HAVING sum(amount) <> 0`, r.id); err != nil {
		return "", err
	}
	entry, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "PYR", DefaultPrefix: "PYR", BranchID: r.branchID, PostingDate: iso(date), ReversesID: r.journalID,
		SourceType: "payroll_run", SourceID: r.id, Purpose: "reverse", Memo: "Reversal payroll " + r.number, Lines: jl,
	}, meta)
	return entry, err
}
