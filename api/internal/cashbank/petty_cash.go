package cashbank

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// PettyCashFund represents a petty cash imprest fund per branch (FIN-09).
type PettyCashFund struct {
	ID              string    `json:"id"`
	Code            string    `json:"code"`
	Name            string    `json:"name"`
	BranchID        string    `json:"branchId"`
	BranchCode      string    `json:"branchCode,omitempty"`
	BranchName      string    `json:"branchName,omitempty"`
	BankAccountID   string    `json:"bankAccountId"`
	BankAccountName string    `json:"bankAccountName,omitempty"`
	GLAccountID     string    `json:"glAccountId,omitempty"`
	ImprestAmount   string    `json:"imprestAmount"`
	CustodianID     *string   `json:"custodianId"`
	Active          bool      `json:"active"`
	CreatedBy       *string   `json:"createdBy"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// PettyCashCustodianOption is a lightweight user option for petty cash fund custodian dropdowns (B-20).
type PettyCashCustodianOption struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// ListPettyCashCustodianOptions returns active users in the caller's allowed branches
// without requiring admin user-management permission (B-20).
func (s *Service) ListPettyCashCustodianOptions(ctx context.Context, actor *auth.Actor, branchID string) ([]PettyCashCustodianOption, error) {
	perms := []string{"invoices_payments:view", "invoices_payments:create", "invoices_payments:update"}
	branchID = strings.TrimSpace(branchID)
	if err := auth.AuthorizeAny(actor, perms, branchID); err != nil {
		return nil, err
	}
	allowed := actor.AllowedBranchIDsForAny(perms...)
	if branchID != "" {
		allowed = []string{branchID}
	}
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT u.id, u.name, u.email
		FROM app_user u
		JOIN user_branch ub ON ub.user_id = u.id
		WHERE u.active = true
		  AND ub.branch_id = ANY($1)
		ORDER BY u.name ASC, u.email ASC
	`, allowed)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar pemegang dana.", err)
	}
	defer rows.Close()
	out := []PettyCashCustodianOption{}
	for rows.Next() {
		var o PettyCashCustodianOption
		if err := rows.Scan(&o.ID, &o.Name, &o.Email); err != nil {
			return nil, shared.Internal("Gagal memindai daftar pemegang dana.", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// PettyCashFundInput creates or updates a petty cash fund.
type PettyCashFundInput struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	BranchID      string `json:"branchId"`
	BankAccountID string `json:"bankAccountId"`
	ImprestAmount string `json:"imprestAmount"`
	CustodianID   string `json:"custodianId"`
	Active        *bool  `json:"active"`
}

// ExpenseClaimLine represents a single line in an expense claim.
type ExpenseClaimLine struct {
	ID                 string  `json:"id"`
	ClaimID            string  `json:"claimId"`
	LineNo             int     `json:"lineNo"`
	ExpenseAccountID   string  `json:"expenseAccountId"`
	ExpenseAccountCode string  `json:"expenseAccountCode,omitempty"`
	ExpenseAccountName string  `json:"expenseAccountName,omitempty"`
	Description        string  `json:"description"`
	Amount             string  `json:"amount"`
	TaxCodeID          *string `json:"taxCodeId"`
	TaxAmount          string  `json:"taxAmount"`
	DepartmentID       *string `json:"departmentId"`
	ProjectID          *string `json:"projectId"`
}

// ExpenseClaimLineInput is the input payload for an expense claim line.
type ExpenseClaimLineInput struct {
	ExpenseAccountID string `json:"expenseAccountId"`
	Description      string `json:"description"`
	Amount           string `json:"amount"`
	TaxCodeID        string `json:"taxCodeId"`
	TaxAmount        string `json:"taxAmount"`
	DepartmentID     string `json:"departmentId"`
	ProjectID        string `json:"projectId"`
}

// ExpenseClaim represents an expense claim, petty cash replenishment, petty cash count, or reimbursement (FIN-09).
type ExpenseClaim struct {
	ID             string             `json:"id"`
	Number         *string            `json:"number"`
	Kind           string             `json:"kind"`
	BranchID       string             `json:"branchId"`
	BranchCode     string             `json:"branchCode,omitempty"`
	FundID         *string            `json:"fundId"`
	FundName       *string            `json:"fundName,omitempty"`
	BankAccountID  *string            `json:"bankAccountId"`
	ClaimantID     *string            `json:"claimantId"`
	DocDate        string             `json:"docDate"`
	PostingDate    string             `json:"postingDate"`
	TotalAmount    string             `json:"totalAmount"`
	TaxAmount      string             `json:"taxAmount"`
	GrandTotal     string             `json:"grandTotal"`
	BookBalance    *string            `json:"bookBalance"`
	CountedAmount  *string            `json:"countedAmount"`
	VarianceAmount *string            `json:"varianceAmount"`
	JournalEntryID *string            `json:"journalEntryId"`
	Status         string             `json:"status"`
	Version        int                `json:"version"`
	Notes          *string            `json:"notes"`
	CancelReason   *string            `json:"cancelReason"`
	CreatedBy      string             `json:"createdBy"`
	PostedBy       *string            `json:"postedBy"`
	PostedAt       *time.Time         `json:"postedAt"`
	CancelledBy    *string            `json:"cancelledBy"`
	CancelledAt    *time.Time         `json:"cancelledAt"`
	CreatedAt      time.Time          `json:"createdAt"`
	UpdatedAt      time.Time          `json:"updatedAt"`
	Lines          []ExpenseClaimLine `json:"lines"`
}

// ExpenseClaimInput is the input payload for creating or updating an expense claim.
type ExpenseClaimInput struct {
	Version       int                     `json:"version"`
	Kind          string                  `json:"kind"`
	BranchID      string                  `json:"branchId"`
	FundID        string                  `json:"fundId"`
	BankAccountID string                  `json:"bankAccountId"`
	ClaimantID    string                  `json:"claimantId"`
	DocDate       string                  `json:"docDate"`
	PostingDate   string                  `json:"postingDate"`
	CountedAmount string                  `json:"countedAmount"`
	Notes         string                  `json:"notes"`
	Lines         []ExpenseClaimLineInput `json:"lines"`
}

// ExpenseClaimFilter filters expense claim listings.
type ExpenseClaimFilter struct {
	BranchID string
	Kind     string
	Status   string
	FundID   string
	FromDate string
	ToDate   string
	Limit    int
	Offset   int
}

func validExpenseKind(kind string) bool {
	switch kind {
	case "expense", "petty_cash_replenishment", "petty_cash_count", "reimbursement":
		return true
	}
	return false
}

// ListPettyCashFunds lists petty cash funds within actor's accessible branches.
func (s *Service) ListPettyCashFunds(ctx context.Context, actor *auth.Actor, branchID string) ([]PettyCashFund, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:view", "accounting:view"}, branchID); err != nil {
		return nil, err
	}
	where := `WHERE f.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	if strings.TrimSpace(branchID) != "" {
		where += ` AND f.branch_id = $2`
		args = append(args, branchID)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.code, f.name, f.branch_id, b.code, b.name,
		       f.bank_account_id, ba.name, ba.account_id,
		       f.imprest_amount::text, f.custodian_id, f.active,
		       f.created_by, f.created_at, f.updated_at
		FROM petty_cash_fund f
		JOIN branch b ON b.id = f.branch_id
		JOIN bank_account ba ON ba.id = f.bank_account_id
		`+where+`
		ORDER BY f.code ASC
	`, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar dana kas kecil.", err)
	}
	defer rows.Close()

	out := []PettyCashFund{}
	for rows.Next() {
		var f PettyCashFund
		if err := rows.Scan(
			&f.ID, &f.Code, &f.Name, &f.BranchID, &f.BranchCode, &f.BranchName,
			&f.BankAccountID, &f.BankAccountName, &f.GLAccountID,
			&f.ImprestAmount, &f.CustodianID, &f.Active,
			&f.CreatedBy, &f.CreatedAt, &f.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai dana kas kecil.", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetPettyCashFund fetches a single petty cash fund by ID.
func (s *Service) GetPettyCashFund(ctx context.Context, actor *auth.Actor, id string) (*PettyCashFund, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:view", "accounting:view"}, ""); err != nil {
		return nil, err
	}
	var f PettyCashFund
	err := s.pool.QueryRow(ctx, `
		SELECT f.id, f.code, f.name, f.branch_id, b.code, b.name,
		       f.bank_account_id, ba.name, ba.account_id,
		       f.imprest_amount::text, f.custodian_id, f.active,
		       f.created_by, f.created_at, f.updated_at
		FROM petty_cash_fund f
		JOIN branch b ON b.id = f.branch_id
		JOIN bank_account ba ON ba.id = f.bank_account_id
		WHERE f.id = $1
	`, id).Scan(
		&f.ID, &f.Code, &f.Name, &f.BranchID, &f.BranchCode, &f.BranchName,
		&f.BankAccountID, &f.BankAccountName, &f.GLAccountID,
		&f.ImprestAmount, &f.CustodianID, &f.Active,
		&f.CreatedBy, &f.CreatedAt, &f.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Dana kas kecil tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca dana kas kecil.", err)
	}
	if err := requireBranchAccess(actor, f.BranchID); err != nil {
		return nil, err
	}
	return &f, nil
}

// CreatePettyCashFund creates a new petty cash fund.
func (s *Service) CreatePettyCashFund(ctx context.Context, actor *auth.Actor, in PettyCashFundInput, meta system.AuditMeta) (*PettyCashFund, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.BankAccountID = strings.TrimSpace(in.BankAccountID)
	if in.Code == "" || in.Name == "" || in.BranchID == "" || in.BankAccountID == "" {
		return nil, shared.BadRequest("Kode, nama, cabang, dan akun bank/kas wajib diisi.")
	}
	imprest, err := parseOptionalMoney(in.ImprestAmount)
	if err != nil {
		return nil, err
	}
	if imprest.IsNegative() {
		return nil, shared.BadRequest("Dana tetap tidak boleh negatif.")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("pcf")
	_, err = tx.Exec(ctx, `
		INSERT INTO petty_cash_fund (id, code, name, branch_id, bank_account_id, imprest_amount, custodian_id, active, created_by)
		VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9)
	`, id, in.Code, in.Name, in.BranchID, in.BankAccountID, shared.FormatMoney(imprest), emptyToNil(in.CustodianID), active, actor.ID)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode dana kas kecil sudah digunakan.")
		}
		return nil, shared.Internal("Gagal membuat dana kas kecil.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "petty_cash_fund_create", "petty_cash_fund", &id, &in.BranchID, nil, in, "Buat dana kas kecil", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan dana kas kecil.", err)
	}
	return s.GetPettyCashFund(ctx, actor, id)
}

// UpdatePettyCashFund updates an existing petty cash fund.
func (s *Service) UpdatePettyCashFund(ctx context.Context, actor *auth.Actor, id string, in PettyCashFundInput, meta system.AuditMeta) (*PettyCashFund, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	existing, err := s.GetPettyCashFund(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchAccess(actor, existing.BranchID); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = existing.Name
	}
	code := strings.TrimSpace(in.Code)
	if code == "" {
		code = existing.Code
	}
	bankAccountID := strings.TrimSpace(in.BankAccountID)
	if bankAccountID == "" {
		bankAccountID = existing.BankAccountID
	}
	imprestStr := existing.ImprestAmount
	if strings.TrimSpace(in.ImprestAmount) != "" {
		imprest, err := shared.ParseMoney(in.ImprestAmount)
		if err != nil {
			return nil, err
		}
		if imprest.IsNegative() {
			return nil, shared.BadRequest("Dana tetap tidak boleh negatif.")
		}
		imprestStr = shared.FormatMoney(imprest)
	}
	active := existing.Active
	if in.Active != nil {
		active = *in.Active
	}
	var custodianID *string
	if strings.TrimSpace(in.CustodianID) != "" {
		custodianID = emptyToNil(in.CustodianID)
	} else {
		custodianID = existing.CustodianID
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		UPDATE petty_cash_fund
		SET code = $2, name = $3, bank_account_id = $4, imprest_amount = $5::numeric,
		    custodian_id = $6, active = $7, updated_at = now()
		WHERE id = $1
	`, id, code, name, bankAccountID, imprestStr, custodianID, active)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode dana kas kecil sudah digunakan.")
		}
		return nil, shared.Internal("Gagal memperbarui dana kas kecil.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "petty_cash_fund_update", "petty_cash_fund", &id, &existing.BranchID, existing, in, "Perbarui dana kas kecil", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan dana kas kecil.", err)
	}
	return s.GetPettyCashFund(ctx, actor, id)
}

// ListExpenseClaims lists expense claims filtered by branch, kind, status, fund, and date.
func (s *Service) ListExpenseClaims(ctx context.Context, actor *auth.Actor, f ExpenseClaimFilter) ([]ExpenseClaim, int, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:view", "accounting:view"}, f.BranchID); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	where := `WHERE ec.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND ec.branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.Kind != "" {
		where += fmt.Sprintf(" AND ec.kind = $%d", idx)
		args = append(args, f.Kind)
		idx++
	}
	if f.Status != "" {
		where += fmt.Sprintf(" AND ec.status = $%d", idx)
		args = append(args, f.Status)
		idx++
	}
	if f.FundID != "" {
		where += fmt.Sprintf(" AND ec.fund_id = $%d", idx)
		args = append(args, f.FundID)
		idx++
	}
	if f.FromDate != "" {
		where += fmt.Sprintf(" AND ec.posting_date >= $%d::date", idx)
		args = append(args, f.FromDate)
		idx++
	}
	if f.ToDate != "" {
		where += fmt.Sprintf(" AND ec.posting_date <= $%d::date", idx)
		args = append(args, f.ToDate)
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM expense_claim ec "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung klaim biaya.", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT ec.id, ec.number, ec.kind, ec.branch_id, b.code,
		       ec.fund_id, f.name, ec.bank_account_id, ec.claimant_id,
		       ec.doc_date::text, ec.posting_date::text,
		       ec.total_amount::text, ec.tax_amount::text, ec.grand_total::text,
		       ec.book_balance::text, ec.counted_amount::text, ec.variance_amount::text,
		       ec.journal_entry_id, ec.status, ec.version, ec.notes, ec.cancel_reason,
		       ec.created_by, ec.posted_by, ec.posted_at, ec.cancelled_by, ec.cancelled_at,
		       ec.created_at, ec.updated_at
		FROM expense_claim ec
		JOIN branch b ON b.id = ec.branch_id
		LEFT JOIN petty_cash_fund f ON f.id = ec.fund_id
		%s
		ORDER BY ec.posting_date DESC, ec.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar klaim biaya.", err)
	}
	defer rows.Close()

	out := []ExpenseClaim{}
	for rows.Next() {
		var c ExpenseClaim
		if err := rows.Scan(
			&c.ID, &c.Number, &c.Kind, &c.BranchID, &c.BranchCode,
			&c.FundID, &c.FundName, &c.BankAccountID, &c.ClaimantID,
			&c.DocDate, &c.PostingDate,
			&c.TotalAmount, &c.TaxAmount, &c.GrandTotal,
			&c.BookBalance, &c.CountedAmount, &c.VarianceAmount,
			&c.JournalEntryID, &c.Status, &c.Version, &c.Notes, &c.CancelReason,
			&c.CreatedBy, &c.PostedBy, &c.PostedAt, &c.CancelledBy, &c.CancelledAt,
			&c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai klaim biaya.", err)
		}
		c.Lines = []ExpenseClaimLine{}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// GetExpenseClaim fetches a single expense claim with its lines.
func (s *Service) GetExpenseClaim(ctx context.Context, actor *auth.Actor, id string) (*ExpenseClaim, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:view", "accounting:view"}, ""); err != nil {
		return nil, err
	}
	var c ExpenseClaim
	err := s.pool.QueryRow(ctx, `
		SELECT ec.id, ec.number, ec.kind, ec.branch_id, b.code,
		       ec.fund_id, f.name, ec.bank_account_id, ec.claimant_id,
		       ec.doc_date::text, ec.posting_date::text,
		       ec.total_amount::text, ec.tax_amount::text, ec.grand_total::text,
		       ec.book_balance::text, ec.counted_amount::text, ec.variance_amount::text,
		       ec.journal_entry_id, ec.status, ec.version, ec.notes, ec.cancel_reason,
		       ec.created_by, ec.posted_by, ec.posted_at, ec.cancelled_by, ec.cancelled_at,
		       ec.created_at, ec.updated_at
		FROM expense_claim ec
		JOIN branch b ON b.id = ec.branch_id
		LEFT JOIN petty_cash_fund f ON f.id = ec.fund_id
		WHERE ec.id = $1
	`, id).Scan(
		&c.ID, &c.Number, &c.Kind, &c.BranchID, &c.BranchCode,
		&c.FundID, &c.FundName, &c.BankAccountID, &c.ClaimantID,
		&c.DocDate, &c.PostingDate,
		&c.TotalAmount, &c.TaxAmount, &c.GrandTotal,
		&c.BookBalance, &c.CountedAmount, &c.VarianceAmount,
		&c.JournalEntryID, &c.Status, &c.Version, &c.Notes, &c.CancelReason,
		&c.CreatedBy, &c.PostedBy, &c.PostedAt, &c.CancelledBy, &c.CancelledAt,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Klaim biaya tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca klaim biaya.", err)
	}
	if err := requireBranchAccess(actor, c.BranchID); err != nil {
		return nil, err
	}

	lineRows, err := s.pool.Query(ctx, `
		SELECT l.id, l.claim_id, l.line_no, l.expense_account_id, a.code, a.name,
		       l.description, l.amount::text, l.tax_code_id, l.tax_amount::text,
		       l.department_id, l.project_id
		FROM expense_claim_line l
		JOIN account a ON a.id = l.expense_account_id
		WHERE l.claim_id = $1
		ORDER BY l.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris klaim biaya.", err)
	}
	defer lineRows.Close()

	c.Lines = []ExpenseClaimLine{}
	for lineRows.Next() {
		var l ExpenseClaimLine
		if err := lineRows.Scan(
			&l.ID, &l.ClaimID, &l.LineNo, &l.ExpenseAccountID, &l.ExpenseAccountCode, &l.ExpenseAccountName,
			&l.Description, &l.Amount, &l.TaxCodeID, &l.TaxAmount,
			&l.DepartmentID, &l.ProjectID,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris klaim biaya.", err)
		}
		c.Lines = append(c.Lines, l)
	}
	return &c, lineRows.Err()
}

type parsedClaimLine struct {
	expenseAccountID string
	description      string
	amount           decimal.Decimal
	taxCodeID        *string
	taxAmount        decimal.Decimal
	departmentID     *string
	projectID        *string
}

func validateExpenseClaimInput(in ExpenseClaimInput) (total, taxTotal, grandTotal decimal.Decimal, counted *decimal.Decimal, lines []parsedClaimLine, err error) {
	in.Kind = strings.TrimSpace(in.Kind)
	if !validExpenseKind(in.Kind) {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest("Jenis klaim biaya tidak valid.")
	}
	if strings.TrimSpace(in.BranchID) == "" {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest("Cabang wajib diisi.")
	}
	if strings.TrimSpace(in.PostingDate) == "" {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest("Tanggal posting wajib diisi.")
	}
	if in.Kind == "petty_cash_count" {
		if strings.TrimSpace(in.FundID) == "" {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest("Dana kas kecil wajib dipilih untuk hitung fisik.")
		}
		c, err := shared.ParseMoney(in.CountedAmount)
		if err != nil {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, err
		}
		if c.IsNegative() {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest("Nominal hitung fisik tidak boleh negatif.")
		}
		return decimal.Zero, decimal.Zero, decimal.Zero, &c, nil, nil
	}

	if in.Kind == "petty_cash_replenishment" {
		if strings.TrimSpace(in.FundID) == "" || strings.TrimSpace(in.BankAccountID) == "" {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest("Dana kas kecil dan rekening bank sumber wajib dipilih untuk pengisian kembali.")
		}
	}

	if len(in.Lines) == 0 {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest("Minimal 1 baris biaya wajib diisi.")
	}
	lines = make([]parsedClaimLine, 0, len(in.Lines))
	for i, l := range in.Lines {
		if strings.TrimSpace(l.ExpenseAccountID) == "" {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest(fmt.Sprintf("Baris %d: akun biaya wajib dipilih.", i+1))
		}
		amt, err := shared.ParseMoney(l.Amount)
		if err != nil {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, err
		}
		if !amt.IsPositive() {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest(fmt.Sprintf("Baris %d: nominal harus lebih dari 0.", i+1))
		}
		tAmt, err := parseOptionalMoney(l.TaxAmount)
		if err != nil {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, err
		}
		if tAmt.IsNegative() {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, shared.BadRequest(fmt.Sprintf("Baris %d: nilai pajak tidak boleh negatif.", i+1))
		}
		total = total.Add(amt)
		taxTotal = taxTotal.Add(tAmt)
		lines = append(lines, parsedClaimLine{
			expenseAccountID: strings.TrimSpace(l.ExpenseAccountID),
			description:      strings.TrimSpace(l.Description),
			amount:           amt,
			taxCodeID:        emptyToNil(l.TaxCodeID),
			taxAmount:        tAmt,
			departmentID:     emptyToNil(l.DepartmentID),
			projectID:        emptyToNil(l.ProjectID),
		})
	}
	grandTotal = total.Add(taxTotal)
	return total, taxTotal, grandTotal, nil, lines, nil
}

// CreateExpenseClaim creates a draft expense claim.
func (s *Service) CreateExpenseClaim(ctx context.Context, actor *auth.Actor, in ExpenseClaimInput, meta system.AuditMeta) (*ExpenseClaim, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	in.Kind = strings.TrimSpace(in.Kind)
	if strings.TrimSpace(in.DocDate) == "" {
		in.DocDate = in.PostingDate
	}
	total, taxTotal, grandTotal, counted, lines, err := validateExpenseClaimInput(in)
	if err != nil {
		return nil, err
	}

	var countedPtr *string
	if counted != nil {
		v := shared.FormatMoney(*counted)
		countedPtr = &v
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("exc")
	claimantID := emptyToNil(in.ClaimantID)
	if claimantID == nil && actor != nil {
		claimantID = &actor.ID
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO expense_claim (
			id, kind, branch_id, fund_id, bank_account_id, claimant_id,
			doc_date, posting_date, total_amount, tax_amount, grand_total,
			counted_amount, status, version, notes, created_by
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7::date, $8::date, $9::numeric, $10::numeric, $11::numeric,
			$12::numeric, 'draft', 1, $13, $14
		)
	`, id, in.Kind, strings.TrimSpace(in.BranchID), emptyToNil(in.FundID), emptyToNil(in.BankAccountID), claimantID,
		strings.TrimSpace(in.DocDate), strings.TrimSpace(in.PostingDate),
		shared.FormatMoney(total), shared.FormatMoney(taxTotal), shared.FormatMoney(grandTotal),
		countedPtr, emptyToNil(in.Notes), actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membuat klaim biaya.", err)
	}

	for i, l := range lines {
		_, err = tx.Exec(ctx, `
			INSERT INTO expense_claim_line (
				id, claim_id, line_no, expense_account_id, description, amount,
				tax_code_id, tax_amount, department_id, project_id
			) VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8::numeric, $9, $10)
		`, shared.NewID("ecl"), id, i+1, l.expenseAccountID, l.description,
			shared.FormatMoney(l.amount), l.taxCodeID, shared.FormatMoney(l.taxAmount),
			l.departmentID, l.projectID)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris klaim biaya.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "expense_claim_create", "expense_claim", &id, &in.BranchID, nil, in, "Buat klaim biaya", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan klaim biaya.", err)
	}
	return s.GetExpenseClaim(ctx, actor, id)
}

// UpdateExpenseClaim updates a draft expense claim with optimistic locking.
func (s *Service) UpdateExpenseClaim(ctx context.Context, actor *auth.Actor, id string, in ExpenseClaimInput, meta system.AuditMeta) (*ExpenseClaim, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.DocDate) == "" {
		in.DocDate = in.PostingDate
	}
	total, taxTotal, grandTotal, counted, lines, err := validateExpenseClaimInput(in)
	if err != nil {
		return nil, err
	}

	var countedPtr *string
	if counted != nil {
		v := shared.FormatMoney(*counted)
		countedPtr = &v
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	var version int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM expense_claim WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Klaim biaya tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci klaim biaya.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya klaim biaya berstatus draft yang dapat diubah.")
	}
	if in.Version > 0 && in.Version != version {
		return nil, shared.Conflict("Versi dokumen sudah berubah. Muat ulang dan coba lagi.")
	}

	_, err = tx.Exec(ctx, `
		UPDATE expense_claim
		SET kind = $2, fund_id = $3, bank_account_id = $4, claimant_id = COALESCE($5, claimant_id),
		    doc_date = $6::date, posting_date = $7::date,
		    total_amount = $8::numeric, tax_amount = $9::numeric, grand_total = $10::numeric,
		    counted_amount = $11::numeric, notes = $12, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, strings.TrimSpace(in.Kind), emptyToNil(in.FundID), emptyToNil(in.BankAccountID), emptyToNil(in.ClaimantID),
		strings.TrimSpace(in.DocDate), strings.TrimSpace(in.PostingDate),
		shared.FormatMoney(total), shared.FormatMoney(taxTotal), shared.FormatMoney(grandTotal),
		countedPtr, emptyToNil(in.Notes))
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui klaim biaya.", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM expense_claim_line WHERE claim_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama klaim biaya.", err)
	}
	for i, l := range lines {
		_, err = tx.Exec(ctx, `
			INSERT INTO expense_claim_line (
				id, claim_id, line_no, expense_account_id, description, amount,
				tax_code_id, tax_amount, department_id, project_id
			) VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8::numeric, $9, $10)
		`, shared.NewID("ecl"), id, i+1, l.expenseAccountID, l.description,
			shared.FormatMoney(l.amount), l.taxCodeID, shared.FormatMoney(l.taxAmount),
			l.departmentID, l.projectID)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris klaim biaya.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "expense_claim_update", "expense_claim", &id, &branchID, nil, in, "Perbarui klaim biaya", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan klaim biaya.", err)
	}
	return s.GetExpenseClaim(ctx, actor, id)
}

// SubmitExpenseClaim moves a draft claim to pending_approval.
func (s *Service) SubmitExpenseClaim(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*ExpenseClaim, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:create", "invoices_payments:post"}, ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM expense_claim WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Klaim biaya tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci klaim biaya.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya klaim berstatus draft yang dapat diajukan.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	if _, err := tx.Exec(ctx, `UPDATE expense_claim SET status = 'pending_approval', version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal mengajukan klaim biaya.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "expense_claim_submit", "expense_claim", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "pending_approval"}, "Ajukan klaim biaya", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pengajuan klaim biaya.", err)
	}
	return s.GetExpenseClaim(ctx, actor, id)
}

// ApproveExpenseClaim menyetujui klaim biaya (pembuat tidak boleh menyetujui sendiri, D-12).
func (s *Service) ApproveExpenseClaim(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*ExpenseClaim, error) {
	if err := auth.Authorize(actor, "invoices_payments:approve", ""); err != nil {
		if err2 := auth.Authorize(actor, "invoices_payments:post", ""); err2 != nil {
			return nil, err
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID, createdBy string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, created_by, version FROM expense_claim WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &createdBy, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Klaim biaya tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci klaim biaya.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "pending_approval" {
		return nil, shared.Conflict("Hanya klaim berstatus menunggu persetujuan yang dapat disetujui.")
	}
	if createdBy == actor.ID {
		return nil, shared.Forbidden("Pembuat klaim biaya tidak boleh menyetujui klaimnya sendiri.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}
	if _, err := tx.Exec(ctx, `UPDATE expense_claim SET status = 'approved', version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menyetujui klaim biaya.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "expense_claim_approve", "expense_claim", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "approved"}, "Setujui klaim biaya", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit persetujuan klaim biaya.", err)
	}
	return s.GetExpenseClaim(ctx, actor, id)
}

// RejectExpenseClaim menolak klaim biaya menunggu persetujuan dan mengembalikannya ke draft (D-12).
func (s *Service) RejectExpenseClaim(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*ExpenseClaim, error) {
	if err := auth.Authorize(actor, "invoices_payments:approve", ""); err != nil {
		if err2 := auth.Authorize(actor, "invoices_payments:post", ""); err2 != nil {
			return nil, err
		}
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan penolakan klaim biaya wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM expense_claim WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Klaim biaya tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci klaim biaya.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "pending_approval" {
		return nil, shared.Conflict("Hanya klaim berstatus menunggu persetujuan yang dapat ditolak.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}
	if _, err := tx.Exec(ctx, `UPDATE expense_claim SET status = 'draft', version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menolak klaim biaya.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "expense_claim_reject", "expense_claim", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "draft", "reason": reason}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penolakan klaim biaya.", err)
	}
	return s.GetExpenseClaim(ctx, actor, id)
}

// PostExpenseClaim posts a claim to the general ledger in one DB transaction (FIN-09).
func (s *Service) PostExpenseClaim(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*ExpenseClaim, error) {
	if err := auth.Authorize(actor, "invoices_payments:post", ""); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	reqHash := hashParts("expense_claim_post", id, fmt.Sprintf("%d", version))
	cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "expense_claim_post", actor.ID, reqHash)
	if err != nil {
		return nil, err
	}
	if !claimed && len(cached) > 0 {
		var out ExpenseClaim
		if err := json.Unmarshal(cached, &out); err == nil {
			return &out, nil
		}
	}

	var (
		kind, branchID, postingDate, status string
		fundID, bankAccountID, countedStr   *string
		grandTotalStr                       string
		curVer                              int
	)
	err = tx.QueryRow(ctx, `
		SELECT kind, branch_id, fund_id, bank_account_id, posting_date::text,
		       grand_total::text, counted_amount::text, status, version
		FROM expense_claim
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&kind, &branchID, &fundID, &bankAccountID, &postingDate, &grandTotalStr, &countedStr, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Klaim biaya tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci klaim biaya.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	// D-12: klaim biaya wajib disetujui sebelum diposting.
	if status != "approved" {
		return nil, shared.Conflict("Klaim biaya harus disetujui terlebih dahulu sebelum diposting (status saat ini: " + status + ").")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	// Ensure accounting period is open before allocating number/posting.
	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	grandTotal, _ := decimal.NewFromString(grandTotalStr)

	var (
		jeLines        []accounting.JournalLineInput
		jeMemo         string
		bookBalancePtr *string
		variancePtr    *string
		journalEntryID *string
	)

	bankGL := func(baID string) (string, error) {
		var gl string
		if err := tx.QueryRow(ctx, `SELECT account_id FROM bank_account WHERE id = $1`, baID).Scan(&gl); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", shared.BadRequest("Akun kas/bank tidak ditemukan.")
			}
			return "", shared.Internal("Gagal membaca akun kas/bank.", err)
		}
		return gl, nil
	}

	fundGL := func(fID string) (string, error) {
		var gl string
		if err := tx.QueryRow(ctx, `
			SELECT ba.account_id
			FROM petty_cash_fund f
			JOIN bank_account ba ON ba.id = f.bank_account_id
			WHERE f.id = $1
		`, fID).Scan(&gl); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", shared.BadRequest("Dana kas kecil tidak ditemukan.")
			}
			return "", shared.Internal("Gagal membaca akun GL dana kas kecil.", err)
		}
		return gl, nil
	}

	switch kind {
	case "expense", "reimbursement":
		lineRows, err := tx.Query(ctx, `
			SELECT expense_account_id, description, amount::text, tax_amount::text, department_id, project_id
			FROM expense_claim_line
			WHERE claim_id = $1
			ORDER BY line_no ASC
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca baris klaim biaya.", err)
		}
		totalTax := decimal.Zero
		for lineRows.Next() {
			var accID, desc, amtStr, taxStr string
			var deptID, projID *string
			if err := lineRows.Scan(&accID, &desc, &amtStr, &taxStr, &deptID, &projID); err != nil {
				lineRows.Close()
				return nil, shared.Internal("Gagal memindai baris klaim biaya.", err)
			}
			amt, _ := decimal.NewFromString(amtStr)
			taxAmt, _ := decimal.NewFromString(taxStr)
			totalTax = totalTax.Add(taxAmt)
			jeLines = append(jeLines, accounting.JournalLineInput{
				AccountID:    accID,
				BranchID:     branchID,
				DepartmentID: derefStr(deptID),
				ProjectID:    derefStr(projID),
				Debit:        amt,
				Credit:       decimal.Zero,
				Memo:         desc,
			})
		}
		lineRows.Close()
		if err := lineRows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca baris klaim biaya.", err)
		}
		if len(jeLines) == 0 {
			return nil, shared.BadRequest("Klaim biaya tidak memiliki baris.")
		}
		if totalTax.IsPositive() {
			taxAccID, err := resolveMappingAccountTx(ctx, tx, "default", "tax_input")
			if err != nil {
				return nil, err
			}
			if taxAccID == "" {
				taxAccID, err = lookupAccountByTypeTx(ctx, tx, "tax_input")
				if err != nil {
					return nil, err
				}
			}
			if taxAccID == "" {
				return nil, shared.BadRequest("Akun PPN Masukan belum dikonfigurasi.")
			}
			jeLines = append(jeLines, accounting.JournalLineInput{
				AccountID: taxAccID,
				BranchID:  branchID,
				Debit:     totalTax,
				Credit:    decimal.Zero,
				Memo:      "PPN Masukan klaim biaya",
			})
		}

		// Credit side: fund GL, or bank account GL, or reimbursement payable mapping.
		var creditAccID string
		if fundID != nil && *fundID != "" {
			creditAccID, err = fundGL(*fundID)
		} else if bankAccountID != nil && *bankAccountID != "" {
			creditAccID, err = bankGL(*bankAccountID)
		} else {
			creditAccID, err = resolveMappingAccountTx(ctx, tx, "petty_cash", "reimbursement_payable")
		}
		if err != nil {
			return nil, err
		}
		if creditAccID == "" {
			return nil, shared.BadRequest("Pilih dana kas kecil atau rekening bank pembayaran, atau konfigurasikan pemetaan akun utang reimbursement.")
		}
		jeLines = append(jeLines, accounting.JournalLineInput{
			AccountID: creditAccID,
			BranchID:  branchID,
			Debit:     decimal.Zero,
			Credit:    grandTotal,
			Memo:      "Klaim biaya / reimbursement",
		})
		jeMemo = "Posting klaim biaya " + kind

	case "petty_cash_replenishment":
		if fundID == nil || *fundID == "" || bankAccountID == nil || *bankAccountID == "" {
			return nil, shared.BadRequest("Dana kas kecil dan rekening bank sumber wajib dipilih.")
		}
		fAcc, err := fundGL(*fundID)
		if err != nil {
			return nil, err
		}
		bAcc, err := bankGL(*bankAccountID)
		if err != nil {
			return nil, err
		}
		jeLines = []accounting.JournalLineInput{
			{AccountID: fAcc, BranchID: branchID, Debit: grandTotal, Credit: decimal.Zero, Memo: "Pengisian kembali kas kecil"},
			{AccountID: bAcc, BranchID: branchID, Debit: decimal.Zero, Credit: grandTotal, Memo: "Transfer keluar pengisian kas kecil"},
		}
		jeMemo = "Pengisian kembali kas kecil"

	case "petty_cash_count":
		if fundID == nil || *fundID == "" {
			return nil, shared.BadRequest("Dana kas kecil wajib dipilih untuk hitung fisik.")
		}
		if countedStr == nil {
			return nil, shared.BadRequest("Nominal hitung fisik wajib diisi.")
		}
		counted, err := decimal.NewFromString(*countedStr)
		if err != nil {
			return nil, shared.BadRequest("Nominal hitung fisik tidak valid.")
		}
		fAcc, err := fundGL(*fundID)
		if err != nil {
			return nil, err
		}
		bookBal, err := accountBookBalanceTx(ctx, tx, fAcc, postingDate, branchID)
		if err != nil {
			return nil, err
		}
		variance := counted.Sub(bookBal)
		bb := shared.FormatMoney(bookBal)
		vv := shared.FormatMoney(variance)
		bookBalancePtr = &bb
		variancePtr = &vv

		if !variance.IsZero() {
			varAcc, err := resolveMappingAccountTx(ctx, tx, "petty_cash", "cash_variance")
			if err != nil {
				return nil, err
			}
			if varAcc == "" {
				varAcc, err = resolveMappingAccountTx(ctx, tx, "default", "rounding")
				if err != nil {
					return nil, err
				}
			}
			if varAcc == "" {
				varAcc, err = lookupAccountByTypeTx(ctx, tx, "rounding")
				if err != nil {
					return nil, err
				}
			}
			if varAcc == "" {
				return nil, shared.BadRequest("Akun selisih kas kecil (account_mapping petty_cash.cash_variance) belum dikonfigurasi.")
			}
			absVar := variance.Abs()
			if variance.IsPositive() {
				// Counted > book: Dr Cash Fund / Cr Variance
				jeLines = []accounting.JournalLineInput{
					{AccountID: fAcc, BranchID: branchID, Debit: absVar, Credit: decimal.Zero, Memo: "Selisih lebih kas kecil"},
					{AccountID: varAcc, BranchID: branchID, Debit: decimal.Zero, Credit: absVar, Memo: "Selisih lebih kas kecil"},
				}
			} else {
				// Counted < book: Dr Variance / Cr Cash Fund
				jeLines = []accounting.JournalLineInput{
					{AccountID: varAcc, BranchID: branchID, Debit: absVar, Credit: decimal.Zero, Memo: "Selisih kurang kas kecil"},
					{AccountID: fAcc, BranchID: branchID, Debit: decimal.Zero, Credit: absVar, Memo: "Selisih kurang kas kecil"},
				}
			}
			jeMemo = "Penyesuaian selisih hitung fisik kas kecil"
		}
	}

	docNum, err := accounting.NextDocNumberTx(ctx, tx, "EXP", branchID, postingDate, "EXP")
	if err != nil {
		return nil, err
	}

	if len(jeLines) > 0 {
		jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "JE",
			DefaultPrefix: "JE",
			BranchID:      branchID,
			PostingDate:   postingDate,
			SourceType:    "expense_claim",
			SourceID:      id,
			Purpose:       "post",
			Memo:          jeMemo,
			Lines:         jeLines,
		}, meta)
		if err != nil {
			return nil, err
		}
		journalEntryID = &jeID
	}

	_, err = tx.Exec(ctx, `
		UPDATE expense_claim
		SET number = COALESCE(number, $2),
		    book_balance = COALESCE($3::numeric, book_balance),
		    variance_amount = COALESCE($4::numeric, variance_amount),
		    journal_entry_id = $5,
		    status = 'posted',
		    version = version + 1,
		    posted_by = $6,
		    posted_at = now(),
		    updated_at = now()
		WHERE id = $1
	`, id, docNum, bookBalancePtr, variancePtr, journalEntryID, actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal memposting klaim biaya.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "expense_claim_post", "expense_claim", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "posted", "number": docNum, "journalEntryId": derefStr(journalEntryID)}, jeMemo, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit posting klaim biaya.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting klaim biaya.", err)
	}
	res, err := s.GetExpenseClaim(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		if body, mErr := json.Marshal(res); mErr == nil {
			if tx2, bErr := s.pool.Begin(ctx); bErr == nil {
				_ = completeIdempotencyTx(ctx, tx2, idempotencyKey, 200, body)
				_ = tx2.Commit(ctx)
			}
		}
	}
	return res, nil
}

// CancelExpenseClaim cancels a draft, pending, approved, or posted expense claim (reversing its journal if posted).
func (s *Service) CancelExpenseClaim(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*ExpenseClaim, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:cancel", "invoices_payments:create"}, ""); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		status, branchID, postingDate string
		jeID                          *string
		curVer                        int
	)
	err = tx.QueryRow(ctx, `
		SELECT status, branch_id, posting_date::text, journal_entry_id, version
		FROM expense_claim
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&status, &branchID, &postingDate, &jeID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Klaim biaya tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci klaim biaya.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status == "posted" {
		if err := auth.Authorize(actor, "invoices_payments:cancel", branchID); err != nil {
			return nil, err
		}
	}
	if status == "cancelled" {
		return nil, shared.Conflict("Klaim biaya sudah dibatalkan.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	if status == "posted" && jeID != nil && *jeID != "" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
			return nil, err
		}
		if err := reverseJournalEntryTx(ctx, tx, actor, *jeID, "expense_claim", id, branchID, postingDate, "Pembatalan klaim biaya: "+reason, meta); err != nil {
			return nil, err
		}
	}

	_, err = tx.Exec(ctx, `
		UPDATE expense_claim
		SET status = 'cancelled', cancel_reason = $2, version = version + 1,
		    cancelled_by = $3, cancelled_at = now(), updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membatalkan klaim biaya.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "expense_claim_cancel", "expense_claim", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "cancelled"}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan klaim biaya.", err)
	}
	return s.GetExpenseClaim(ctx, actor, id)
}

// DeleteExpenseClaim permanently deletes a draft expense claim without touching the ledger (C-15).
func (s *Service) DeleteExpenseClaim(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) error {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:create", "invoices_payments:cancel"}, ""); err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		status, branchID string
		jeID             *string
		grandTotal       string
	)
	err = tx.QueryRow(ctx, `
		SELECT status, branch_id, journal_entry_id, grand_total::text
		FROM expense_claim
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&status, &branchID, &jeID, &grandTotal)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.NotFound("Klaim biaya tidak ditemukan.")
	}
	if err != nil {
		return shared.Internal("Gagal mengunci klaim biaya.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return err
	}
	if status != "draft" || (jeID != nil && *jeID != "") {
		return shared.Conflict("Hanya klaim biaya draf yang dapat dihapus.")
	}

	if _, err := tx.Exec(ctx, `DELETE FROM expense_claim_line WHERE claim_id = $1`, id); err != nil {
		return shared.Internal("Gagal menghapus baris klaim biaya.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM expense_claim WHERE id = $1`, id); err != nil {
		return shared.Internal("Gagal menghapus klaim biaya.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "expense_claim_delete", "expense_claim", &id, &branchID, map[string]any{"status": status, "grandTotal": grandTotal}, nil, "Hapus draf klaim biaya", meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal commit penghapusan klaim biaya.", err)
	}
	return nil
}

// reverseJournalEntryTx posts an exact debit/credit reversal of an existing journal entry.
func reverseJournalEntryTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, origEntryID, sourceType, sourceID, branchID, postingDate, memo string, meta system.AuditMeta) error {
	rows, err := tx.Query(ctx, `
		SELECT account_id, branch_id, party_id, department_id, project_id,
		       currency, exchange_rate::text, amount_currency::text, debit::text, credit::text, memo
		FROM journal_line
		WHERE entry_id = $1
		ORDER BY line_no ASC
	`, origEntryID)
	if err != nil {
		return shared.Internal("Gagal membaca baris jurnal asal untuk pembalikan.", err)
	}
	var revLines []accounting.JournalLineInput
	for rows.Next() {
		var (
			accID, bID, curr, exRate, amtCurr, dStr, cStr string
			partyID, deptID, projID, lMemo                *string
		)
		if err := rows.Scan(&accID, &bID, &partyID, &deptID, &projID, &curr, &exRate, &amtCurr, &dStr, &cStr, &lMemo); err != nil {
			rows.Close()
			return shared.Internal("Gagal memindai baris jurnal asal.", err)
		}
		d, _ := decimal.NewFromString(dStr)
		c, _ := decimal.NewFromString(cStr)
		revLines = append(revLines, accounting.JournalLineInput{
			AccountID:      accID,
			BranchID:       bID,
			PartyID:        derefStr(partyID),
			DepartmentID:   derefStr(deptID),
			ProjectID:      derefStr(projID),
			Currency:       curr,
			ExchangeRate:   exRate,
			AmountCurrency: amtCurr,
			Debit:          c, // swapped
			Credit:         d, // swapped
			Memo:           "Balik: " + derefStr(lMemo),
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return shared.Internal("Gagal membaca baris jurnal asal.", err)
	}
	if len(revLines) == 0 {
		return shared.BadRequest("Jurnal asal tidak memiliki baris untuk dibalik.")
	}
	var isClosing bool
	if err := tx.QueryRow(ctx, `SELECT COALESCE(is_closing, false) FROM journal_entry WHERE id = $1`, origEntryID).Scan(&isClosing); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return shared.Internal("Gagal memeriksa status jurnal penutup.", err)
	}
	_, _, err = accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       "JE",
		DefaultPrefix: "JE",
		BranchID:      branchID,
		PostingDate:   postingDate,
		SourceType:    sourceType,
		SourceID:      sourceID,
		Purpose:       "reverse",
		ReversesID:    origEntryID,
		IsClosing:     isClosing,
		Memo:          memo,
		Lines:         revLines,
	}, meta)
	return err
}
