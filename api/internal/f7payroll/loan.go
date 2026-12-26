package f7payroll

// Kasbon karyawan (HR-13). Pencairan memakai transaksi kas/bank F2; cicilan dipotong payroll.

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/purchasing"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type Loan struct {
	ID             string `json:"id"`
	Number         string `json:"number"`
	EmployeeID     string `json:"employeeId"`
	EmployeeNumber string `json:"employeeNumber"`
	EmployeeName   string `json:"employeeName"`
	BranchID       string `json:"branchId"`
	BranchName     string `json:"branchName"`
	Amount         string `json:"amount"`
	Installment    string `json:"installment"`
	StartPeriod    string `json:"startPeriod"`
	Outstanding    string `json:"outstanding"`
	// requested | approved | disbursing (menunggu posting Finance) | active | settled | rejected | cancelled
	Status string `json:"status"`
}

const loanSelect = `SELECT l.id, l.number, l.employee_id, e.employee_number, e.full_name, l.branch_id, b.name, l.amount::text, l.installment::text,
	l.start_period, CASE WHEN t.status='posted' THEN (l.amount - COALESCE((SELECT sum(p.amount) FROM payroll_loan_repayment p WHERE p.loan_id=l.id),0))::numeric(20,2) ELSE 0 END::text,
	CASE WHEN l.status <> 'approved' THEN l.status
		WHEN t.status = 'posted' AND l.amount <= COALESCE((SELECT sum(p.amount) FROM payroll_loan_repayment p WHERE p.loan_id=l.id),0) THEN 'settled'
		WHEN t.status = 'posted' THEN 'active'
		WHEN t.status IS NOT NULL AND t.status <> 'cancelled' THEN 'disbursing'
		ELSE 'approved' END
	FROM payroll_loan l JOIN hr_employee e ON e.id=l.employee_id JOIN branch b ON b.id=l.branch_id
	LEFT JOIN cash_transaction t ON t.id=l.cash_transaction_id`

func scanLoan(r pgx.Rows, l *Loan) error {
	return r.Scan(&l.ID, &l.Number, &l.EmployeeID, &l.EmployeeNumber, &l.EmployeeName, &l.BranchID, &l.BranchName, &l.Amount,
		&l.Installment, &l.StartPeriod, &l.Outstanding, &l.Status)
}

// ListLoans: pengelola payroll melihat lengkap. Finance hanya melihat antrean pencairan tanpa nama.
func (s *Service) ListLoans(ctx context.Context, actor *auth.Actor, branchID string) ([]Loan, error) {
	err := manage(actor, branchID)
	finance := err != nil
	if finance {
		if err := auth.AuthorizeAny(actor, []string{PermPayPrepare, PermPay}, branchID); err != nil {
			return nil, err
		}
	}
	branches := append([]string{}, actor.BranchIDs...)
	if branchID != "" {
		branches = []string{branchID}
	}
	rows, err := collect(ctx, s.pool, scanLoan, loanSelect+` WHERE l.branch_id = ANY($1) ORDER BY l.number DESC`, branches)
	if err != nil || !finance {
		return rows, err
	}
	out := []Loan{}
	for _, l := range rows {
		if l.Status == "approved" || l.Status == "disbursing" {
			out = append(out, Loan{ID: l.ID, Number: l.Number, BranchID: l.BranchID, BranchName: l.BranchName, Amount: l.Amount, Status: l.Status})
		}
	}
	return out, nil
}

type LoanInput struct {
	EmployeeID  string `json:"employeeId"`
	Amount      string `json:"amount"`
	Installment string `json:"installment"`
	StartPeriod string `json:"startPeriod"`
}

func (s *Service) CreateLoan(ctx context.Context, actor *auth.Actor, in LoanInput, meta system.AuditMeta) (map[string]string, error) {
	branch, err := s.employeeBranch(ctx, s.pool, actor, in.EmployeeID, PermCreate)
	if err != nil {
		return nil, err
	}
	amount, err := money(in.Amount, "Nilai kasbon")
	if err != nil {
		return nil, err
	}
	installment, err := money(in.Installment, "Cicilan")
	if err != nil {
		return nil, err
	}
	if !amount.IsPositive() || !installment.IsPositive() || installment.GreaterThan(amount) {
		return nil, shared.BadRequest("Nilai kasbon dan cicilan harus lebih dari 0; cicilan tidak melebihi kasbon.")
	}
	if _, _, err := parsePeriod(in.StartPeriod); err != nil {
		return nil, err
	}
	id := shared.NewID("ksb")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		number, err := system.NextDocNumberTx(ctx, tx, "KASBON", branch, iso(today()))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_loan (id, number, employee_id, branch_id, amount, installment, start_period, requested_by)
			VALUES ($1,$2,$3,$4,$5::numeric,$6::numeric,$7,$8)`, id, number, in.EmployeeID, branch, fm(amount), fm(installment), in.StartPeriod, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_loan.request", "payroll_loan", id, branch, map[string]any{"number": number}, "", meta)
	})
	return map[string]string{"id": id}, err
}

// DecideLoan menyetujui, menolak, atau membatalkan pengajuan kasbon.
func (s *Service) DecideLoan(ctx context.Context, actor *auth.Actor, id, action string, meta system.AuditMeta) (map[string]string, error) {
	status := map[string]string{"approve": "approved", "reject": "rejected", "cancel": "cancelled"}[action]
	if status == "" {
		return nil, shared.BadRequest("Aksi tidak dikenal.")
	}
	perm := PermApprove
	if action == "cancel" {
		perm = PermCreate
	}
	if err := auth.Authorize(actor, perm, ""); err != nil {
		return nil, err
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var branch, current, requester, subject, cashTx string
		err := tx.QueryRow(ctx, `SELECT l.branch_id, l.status, l.requested_by, COALESCE(e.user_id,''), COALESCE(t.status,'')
			FROM payroll_loan l JOIN hr_employee e ON e.id=l.employee_id LEFT JOIN cash_transaction t ON t.id=l.cash_transaction_id
			WHERE l.id=$1 FOR UPDATE OF l`, id).Scan(&branch, &current, &requester, &subject, &cashTx)
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Kasbon tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		if err := auth.Authorize(actor, perm, branch); err != nil {
			return err
		}
		if action == "cancel" {
			if current != "requested" && !(current == "approved" && (cashTx == "" || cashTx == "cancelled")) {
				return shared.Conflict("Kasbon yang sudah diproses Finance tidak bisa dibatalkan.")
			}
		} else {
			if current != "requested" {
				return shared.Conflict("Kasbon sudah diputuskan.")
			}
			if actor.ID == requester || (subject != "" && actor.ID == subject) {
				return shared.Forbidden("Pembuat atau peminjam tidak boleh memutuskan kasbon ini.")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE payroll_loan SET status=$2, decided_by=$3, decided_at=now() WHERE id=$1`, id, status, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_loan."+action, "payroll_loan", id, branch, nil, "", meta)
	})
	return map[string]string{"id": id}, err
}

type DisburseInput struct {
	BankAccountID string `json:"bankAccountId"`
	Date          string `json:"date"`
}

// DisburseLoan membuat draft transaksi kas/bank keluar (F2) ke akun piutang karyawan;
// kasbon aktif setelah Finance mempostingnya di Kas/Bank.
func (s *Service) DisburseLoan(ctx context.Context, actor *auth.Actor, id string, in DisburseInput, meta system.AuditMeta) (map[string]string, error) {
	if err := auth.Authorize(actor, PermPayPrepare, ""); err != nil {
		return nil, err
	}
	var cashID string
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var branch, status, number, amount, existing string
		err := tx.QueryRow(ctx, `SELECT l.branch_id, l.status, l.number, l.amount::text, COALESCE(CASE WHEN t.status <> 'cancelled' THEN t.id END,'')
			FROM payroll_loan l LEFT JOIN cash_transaction t ON t.id=l.cash_transaction_id WHERE l.id=$1 FOR UPDATE OF l`, id).
			Scan(&branch, &status, &number, &amount, &existing)
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Kasbon tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		if err := auth.Authorize(actor, PermPayPrepare, branch); err != nil {
			return err
		}
		if status != "approved" {
			return shared.Conflict("Kasbon belum disetujui.")
		}
		if existing != "" {
			cashID = existing
			return nil
		}
		offset, err := account(ctx, tx, "employee_receivable", "1-1700")
		if err != nil {
			return err
		}
		doc, err := s.pur.CreateCashTransaction(ctx, actor, purchasing.CashTransactionInput{
			BranchID: branch, DocDate: strings.TrimSpace(in.Date), BankAccountID: in.BankAccountID, Direction: "keluar",
			Amount: amount, OffsetAccountID: offset, Description: "Pencairan kasbon " + number, Reference: number,
		}, meta)
		if err != nil {
			return err
		}
		cashID = doc.ID
		if _, err := tx.Exec(ctx, `UPDATE payroll_loan SET cash_transaction_id=$2 WHERE id=$1`, id, cashID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_loan.disburse", "payroll_loan", id, branch, map[string]any{"number": number}, "", meta)
	})
	return map[string]string{"id": cashID}, err
}

type loanBalance struct {
	id                       string
	installment, outstanding decimal.Decimal
}

// loanBalances: kasbon yang sudah dicairkan dan belum lunas, terlama dulu.
func loanBalances(ctx context.Context, q querier, employeeID, period string) ([]loanBalance, error) {
	return collect(ctx, q, func(r pgx.Rows, v *loanBalance) error {
		var i, o string
		if err := r.Scan(&v.id, &i, &o); err != nil {
			return err
		}
		v.installment, v.outstanding = dec(i), dec(o)
		return nil
	}, `SELECT id, installment::text, outstanding::text FROM (
		SELECT l.id, l.number, l.installment, l.amount - COALESCE((SELECT sum(p.amount) FROM payroll_loan_repayment p WHERE p.loan_id=l.id),0) AS outstanding
		FROM payroll_loan l JOIN cash_transaction t ON t.id=l.cash_transaction_id AND t.status='posted'
		WHERE l.employee_id=$1 AND l.status='approved' AND l.start_period <= $2) x WHERE outstanding > 0 ORDER BY number`, employeeID, period)
}

// repay mencatat potongan payroll ke kasbon saat posting.
func repay(ctx context.Context, tx pgx.Tx, r runInfo, employeeID string, amount decimal.Decimal) error {
	if !amount.IsPositive() {
		return nil
	}
	balances, err := loanBalances(ctx, tx, employeeID, r.period)
	if err != nil {
		return err
	}
	for _, b := range balances {
		part := decimal.Min(amount, b.outstanding)
		if !part.IsPositive() {
			break
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_loan_repayment (id, loan_id, run_id, employee_id, amount) VALUES ($1,$2,$3,$4,$5::numeric)`,
			shared.NewID("plr"), b.id, r.id, employeeID, fm(part)); err != nil {
			return err
		}
		amount = amount.Sub(part)
	}
	if amount.IsPositive() {
		return shared.Conflict("Saldo kasbon berubah sejak dihitung; buka kembali lalu hitung ulang.")
	}
	return nil
}
