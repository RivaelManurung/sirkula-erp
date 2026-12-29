package cashbank

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
	"sirkula/api/internal/workflow/printtpl"
)

// BankStatement represents an imported or manual bank statement header (FIN-10).
type BankStatement struct {
	ID              string              `json:"id"`
	BankAccountID   string              `json:"bankAccountId"`
	BankAccountName string              `json:"bankAccountName,omitempty"`
	GLAccountID     string              `json:"glAccountId,omitempty"`
	BranchID        string              `json:"branchId"`
	BranchCode      string              `json:"branchCode,omitempty"`
	PeriodStart     string              `json:"periodStart"`
	PeriodEnd       string              `json:"periodEnd"`
	OpeningBalance  string              `json:"openingBalance"`
	ClosingBalance  string              `json:"closingBalance"`
	FileName        *string             `json:"fileName"`
	ContentHash     string              `json:"contentHash"`
	Status          string              `json:"status"`
	FinalizedBy     *string             `json:"finalizedBy"`
	FinalizedAt     *time.Time          `json:"finalizedAt"`
	FinalizeReason  *string             `json:"finalizeReason"`
	Version         int                 `json:"version"`
	CreatedBy       string              `json:"createdBy"`
	CreatedAt       time.Time           `json:"createdAt"`
	UpdatedAt       time.Time           `json:"updatedAt"`
	Lines           []BankStatementLine `json:"lines"`
}

// BankStatementLine represents a single transaction line on a bank statement.
type BankStatementLine struct {
	ID             string                    `json:"id"`
	StatementID    string                    `json:"statementId"`
	LineNo         int                       `json:"lineNo"`
	TxDate         string                    `json:"txDate"`
	Description    string                    `json:"description"`
	Reference      *string                   `json:"reference"`
	Debit          string                    `json:"debit"`
	Credit         string                    `json:"credit"`
	SignedAmount   string                    `json:"signedAmount"`
	RunningBalance *string                   `json:"runningBalance"`
	LineHash       string                    `json:"lineHash"`
	MatchedAmount  string                    `json:"matchedAmount"`
	MatchStatus    string                    `json:"matchStatus"`
	Matches        []BankReconciliationMatch `json:"matches,omitempty"`
}

// BankReconciliationMatch links a statement line to a journal line.
type BankReconciliationMatch struct {
	ID              string     `json:"id"`
	StatementID     string     `json:"statementId"`
	StatementLineID string     `json:"statementLineId"`
	JournalLineID   string     `json:"journalLineId"`
	MatchedAmount   string     `json:"matchedAmount"`
	MatchedBy       string     `json:"matchedBy"`
	MatchedAt       time.Time  `json:"matchedAt"`
	UnmatchedBy     *string    `json:"unmatchedBy"`
	UnmatchedAt     *time.Time `json:"unmatchedAt"`
	UnmatchReason   *string    `json:"unmatchReason"`
	Active          bool       `json:"active"`
}

// BankStatementLineInput is a single line submitted for creation or CSV import.
type BankStatementLineInput struct {
	TxDate         string `json:"txDate"`
	Description    string `json:"description"`
	Reference      string `json:"reference"`
	Debit          string `json:"debit"`
	Credit         string `json:"credit"`
	Amount         string `json:"amount"`
	Direction      string `json:"direction"` // 'in'/'masuk'/'credit' or 'out'/'keluar'/'debit'
	RunningBalance string `json:"runningBalance"`
}

// BankStatementInput creates or imports a bank statement.
type BankStatementInput struct {
	BankAccountID  string                   `json:"bankAccountId"`
	BranchID       string                   `json:"branchId"`
	PeriodStart    string                   `json:"periodStart"`
	PeriodEnd      string                   `json:"periodEnd"`
	OpeningBalance string                   `json:"openingBalance"`
	ClosingBalance string                   `json:"closingBalance"`
	FileName       string                   `json:"fileName"`
	ContentHash    string                   `json:"contentHash"`
	Lines          []BankStatementLineInput `json:"lines"`
}

// BankStatementFilter filters bank statement listings.
type BankStatementFilter struct {
	BankAccountID string
	BranchID      string
	Status        string
	Limit         int
	Offset        int
}

// MatchCandidate represents an unreconciled journal_line on the bank account's GL account.
type MatchCandidate struct {
	JournalLineID string `json:"journalLineId"`
	EntryID       string `json:"entryId"`
	EntryNumber   string `json:"entryNumber"`
	PostingDate   string `json:"postingDate"`
	SourceType    string `json:"sourceType"`
	SourceID      string `json:"sourceId"`
	Debit         string `json:"debit"`
	Credit        string `json:"credit"`
	SignedAmount  string `json:"signedAmount"`
	MatchedAmount string `json:"matchedAmount"`
	Remaining     string `json:"remaining"`
	Memo          string `json:"memo"`
}

// MatchItemInput pairs a journal line with a matched amount.
type MatchItemInput struct {
	JournalLineID string `json:"journalLineId"`
	MatchedAmount string `json:"matchedAmount"`
}

// MatchStatementLineInput matches one statement line to one or more journal lines.
type MatchStatementLineInput struct {
	StatementLineID string           `json:"statementLineId"`
	Matches         []MatchItemInput `json:"matches"`
}

// UnmatchStatementLineInput deactivates a match with a reason.
type UnmatchStatementLineInput struct {
	StatementLineID string `json:"statementLineId"`
	JournalLineID   string `json:"journalLineId"`
	Reason          string `json:"reason"`
}

// BankReconciliationReport summarizes book vs bank statement balances and differences.
type BankReconciliationReport struct {
	StatementID     string              `json:"statementId"`
	BankAccountID   string              `json:"bankAccountId"`
	BankAccountName string              `json:"bankAccountName"`
	BranchID        string              `json:"branchId"`
	PeriodStart     string              `json:"periodStart"`
	PeriodEnd       string              `json:"periodEnd"`
	Status          string              `json:"status"`
	OpeningBalance  string              `json:"openingBalance"`
	ClosingBalance  string              `json:"closingBalance"`
	BookBalance     string              `json:"bookBalance"`
	MatchedTotal    string              `json:"matchedTotal"`
	UnmatchedLines  []BankStatementLine `json:"unmatchedLines"`
	UnmatchedTotal  string              `json:"unmatchedTotal"`
	Difference      string              `json:"difference"`
	IsBalanced      bool                `json:"isBalanced"`
	FinalizeReason  *string             `json:"finalizeReason"`
	GeneratedAt     time.Time           `json:"generatedAt"`
}

func computeContentHash(in BankStatementInput) string {
	if strings.TrimSpace(in.ContentHash) != "" {
		return strings.TrimSpace(in.ContentHash)
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(in.BankAccountID))
	b.WriteString("|")
	b.WriteString(strings.TrimSpace(in.PeriodStart))
	b.WriteString("|")
	b.WriteString(strings.TrimSpace(in.PeriodEnd))
	b.WriteString("|")
	b.WriteString(strings.TrimSpace(in.OpeningBalance))
	b.WriteString("|")
	b.WriteString(strings.TrimSpace(in.ClosingBalance))
	for _, l := range in.Lines {
		b.WriteString("|")
		b.WriteString(strings.TrimSpace(l.TxDate))
		b.WriteString(",")
		b.WriteString(strings.TrimSpace(l.Description))
		b.WriteString(",")
		b.WriteString(strings.TrimSpace(l.Reference))
		b.WriteString(",")
		b.WriteString(strings.TrimSpace(l.Debit))
		b.WriteString(",")
		b.WriteString(strings.TrimSpace(l.Credit))
		b.WriteString(",")
		b.WriteString(strings.TrimSpace(l.Amount))
		b.WriteString(",")
		b.WriteString(strings.TrimSpace(l.Direction))
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func parseStatementLine(l BankStatementLineInput, lineNo int) (debit, credit, signed decimal.Decimal, runBal *string, lineHash string, err error) {
	if strings.TrimSpace(l.TxDate) == "" {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, "", shared.BadRequest(fmt.Sprintf("Baris %d: tanggal transaksi wajib diisi.", lineNo))
	}
	if strings.TrimSpace(l.Debit) != "" || strings.TrimSpace(l.Credit) != "" {
		debit, err = parseOptionalMoney(l.Debit)
		if err != nil {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, "", err
		}
		credit, err = parseOptionalMoney(l.Credit)
		if err != nil {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, "", err
		}
		if debit.IsNegative() || credit.IsNegative() {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, "", shared.BadRequest(fmt.Sprintf("Baris %d: debit/kredit tidak boleh negatif.", lineNo))
		}
		// Bank statement convention: credit = cash in (+), debit = cash out (-)
		signed = credit.Sub(debit)
	} else if strings.TrimSpace(l.Amount) != "" {
		amt, err := shared.ParseMoney(l.Amount)
		if err != nil {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, "", err
		}
		dir := strings.ToLower(strings.TrimSpace(l.Direction))
		switch dir {
		case "in", "masuk", "credit", "cr":
			credit = amt.Abs()
			signed = credit
		case "out", "keluar", "debit", "db", "dr":
			debit = amt.Abs()
			signed = debit.Neg()
		default:
			if amt.IsNegative() {
				debit = amt.Abs()
				signed = amt
			} else {
				credit = amt
				signed = amt
			}
		}
	} else {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, "", shared.BadRequest(fmt.Sprintf("Baris %d: isi debit/kredit atau nominal transaksi.", lineNo))
	}

	if strings.TrimSpace(l.RunningBalance) != "" {
		rb, err := shared.ParseMoney(l.RunningBalance)
		if err != nil {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, "", err
		}
		s := shared.FormatMoney(rb)
		runBal = &s
	}
	lh := sha256.Sum256([]byte(fmt.Sprintf("%d|%s|%s|%s|%s", lineNo, strings.TrimSpace(l.TxDate), strings.TrimSpace(l.Reference), strings.TrimSpace(l.Description), shared.FormatMoney(signed))))
	return debit, credit, signed, runBal, hex.EncodeToString(lh[:]), nil
}

// ListBankStatements lists bank statements within actor's branches.
func (s *Service) ListBankStatements(ctx context.Context, actor *auth.Actor, f BankStatementFilter) ([]BankStatement, int, error) {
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
	where := `WHERE bs.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND bs.branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.BankAccountID != "" {
		where += fmt.Sprintf(" AND bs.bank_account_id = $%d", idx)
		args = append(args, f.BankAccountID)
		idx++
	}
	if f.Status != "" {
		where += fmt.Sprintf(" AND bs.status = $%d", idx)
		args = append(args, f.Status)
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM bank_statement bs "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung rekening koran.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT bs.id, bs.bank_account_id, ba.name, ba.account_id, bs.branch_id, b.code,
		       bs.period_start::text, bs.period_end::text,
		       bs.opening_balance::text, bs.closing_balance::text,
		       bs.file_name, bs.content_hash, bs.status,
		       bs.finalized_by, bs.finalized_at, bs.finalize_reason,
		       bs.version, bs.created_by, bs.created_at, bs.updated_at
		FROM bank_statement bs
		JOIN bank_account ba ON ba.id = bs.bank_account_id
		JOIN branch b ON b.id = bs.branch_id
		%s
		ORDER BY bs.period_end DESC, bs.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca rekening koran.", err)
	}
	defer rows.Close()

	out := []BankStatement{}
	for rows.Next() {
		var bs BankStatement
		if err := rows.Scan(
			&bs.ID, &bs.BankAccountID, &bs.BankAccountName, &bs.GLAccountID, &bs.BranchID, &bs.BranchCode,
			&bs.PeriodStart, &bs.PeriodEnd,
			&bs.OpeningBalance, &bs.ClosingBalance,
			&bs.FileName, &bs.ContentHash, &bs.Status,
			&bs.FinalizedBy, &bs.FinalizedAt, &bs.FinalizeReason,
			&bs.Version, &bs.CreatedBy, &bs.CreatedAt, &bs.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai rekening koran.", err)
		}
		bs.Lines = []BankStatementLine{}
		out = append(out, bs)
	}
	return out, total, rows.Err()
}

// GetBankStatement fetches a bank statement with its lines and active matches.
func (s *Service) GetBankStatement(ctx context.Context, actor *auth.Actor, id string) (*BankStatement, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:view", "accounting:view"}, ""); err != nil {
		return nil, err
	}
	var bs BankStatement
	err := s.pool.QueryRow(ctx, `
		SELECT bs.id, bs.bank_account_id, ba.name, ba.account_id, bs.branch_id, b.code,
		       bs.period_start::text, bs.period_end::text,
		       bs.opening_balance::text, bs.closing_balance::text,
		       bs.file_name, bs.content_hash, bs.status,
		       bs.finalized_by, bs.finalized_at, bs.finalize_reason,
		       bs.version, bs.created_by, bs.created_at, bs.updated_at
		FROM bank_statement bs
		JOIN bank_account ba ON ba.id = bs.bank_account_id
		JOIN branch b ON b.id = bs.branch_id
		WHERE bs.id = $1
	`, id).Scan(
		&bs.ID, &bs.BankAccountID, &bs.BankAccountName, &bs.GLAccountID, &bs.BranchID, &bs.BranchCode,
		&bs.PeriodStart, &bs.PeriodEnd,
		&bs.OpeningBalance, &bs.ClosingBalance,
		&bs.FileName, &bs.ContentHash, &bs.Status,
		&bs.FinalizedBy, &bs.FinalizedAt, &bs.FinalizeReason,
		&bs.Version, &bs.CreatedBy, &bs.CreatedAt, &bs.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Rekening koran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca rekening koran.", err)
	}
	if err := requireBranchAccess(actor, bs.BranchID); err != nil {
		return nil, err
	}

	lineRows, err := s.pool.Query(ctx, `
		SELECT id, statement_id, line_no, tx_date::text, description, reference,
		       debit::text, credit::text, signed_amount::text, running_balance::text,
		       line_hash, matched_amount::text, match_status
		FROM bank_statement_line
		WHERE statement_id = $1
		ORDER BY line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris rekening koran.", err)
	}
	defer lineRows.Close()

	bs.Lines = []BankStatementLine{}
	lineIdx := make(map[string]int)
	for lineRows.Next() {
		var l BankStatementLine
		if err := lineRows.Scan(
			&l.ID, &l.StatementID, &l.LineNo, &l.TxDate, &l.Description, &l.Reference,
			&l.Debit, &l.Credit, &l.SignedAmount, &l.RunningBalance,
			&l.LineHash, &l.MatchedAmount, &l.MatchStatus,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris rekening koran.", err)
		}
		lineIdx[l.ID] = len(bs.Lines)
		bs.Lines = append(bs.Lines, l)
	}
	if err := lineRows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris rekening koran.", err)
	}

	matchRows, err := s.pool.Query(ctx, `
		SELECT id, statement_id, statement_line_id, journal_line_id,
		       matched_amount::text, matched_by, matched_at,
		       unmatched_by, unmatched_at, unmatch_reason, active
		FROM bank_reconciliation_match
		WHERE statement_id = $1 AND active = true
		ORDER BY matched_at ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pencocokan rekening koran.", err)
	}
	defer matchRows.Close()

	for matchRows.Next() {
		var m BankReconciliationMatch
		if err := matchRows.Scan(
			&m.ID, &m.StatementID, &m.StatementLineID, &m.JournalLineID,
			&m.MatchedAmount, &m.MatchedBy, &m.MatchedAt,
			&m.UnmatchedBy, &m.UnmatchedAt, &m.UnmatchReason, &m.Active,
		); err != nil {
			return nil, shared.Internal("Gagal memindai pencocokan rekening koran.", err)
		}
		if idx, ok := lineIdx[m.StatementLineID]; ok {
			bs.Lines[idx].Matches = append(bs.Lines[idx].Matches, m)
		}
	}
	return &bs, matchRows.Err()
}

// CreateBankStatement creates a new bank statement with anti-duplicate contentHash check.
func (s *Service) CreateBankStatement(ctx context.Context, actor *auth.Actor, in BankStatementInput, meta system.AuditMeta) (*BankStatement, error) {
	return s.insertBankStatement(ctx, actor, in, "bank_statement_create", meta)
}

// ImportBankStatement imports a bank statement CSV/payload with SHA-256 anti-duplicate check (409 CONFLICT).
func (s *Service) ImportBankStatement(ctx context.Context, actor *auth.Actor, in BankStatementInput, meta system.AuditMeta) (*BankStatement, error) {
	return s.insertBankStatement(ctx, actor, in, "bank_statement_import", meta)
}

func (s *Service) insertBankStatement(ctx context.Context, actor *auth.Actor, in BankStatementInput, auditAction string, meta system.AuditMeta) (*BankStatement, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	in.BankAccountID = strings.TrimSpace(in.BankAccountID)
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.PeriodStart = strings.TrimSpace(in.PeriodStart)
	in.PeriodEnd = strings.TrimSpace(in.PeriodEnd)
	if in.BankAccountID == "" || in.BranchID == "" || in.PeriodStart == "" || in.PeriodEnd == "" {
		return nil, shared.BadRequest("Rekening bank, cabang, dan periode wajib diisi.")
	}
	if in.PeriodEnd < in.PeriodStart {
		return nil, shared.BadRequest("Tanggal akhir periode tidak boleh sebelum tanggal mulai.")
	}
	openBal, err := parseOptionalMoney(in.OpeningBalance)
	if err != nil {
		return nil, err
	}
	closeBal, err := parseOptionalMoney(in.ClosingBalance)
	if err != nil {
		return nil, err
	}
	contentHash := computeContentHash(in)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existingID string
	err = tx.QueryRow(ctx, `SELECT id FROM bank_statement WHERE content_hash = $1`, contentHash).Scan(&existingID)
	if err == nil {
		return nil, shared.Conflict("Rekening koran dengan isi/hash yang sama sudah pernah diimpor.")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal memeriksa duplikasi rekening koran.", err)
	}

	id := shared.NewID("bst")
	_, err = tx.Exec(ctx, `
		INSERT INTO bank_statement (
			id, bank_account_id, branch_id, period_start, period_end,
			opening_balance, closing_balance, file_name, content_hash,
			status, version, created_by
		) VALUES (
			$1, $2, $3, $4::date, $5::date,
			$6::numeric, $7::numeric, $8, $9,
			'draft', 1, $10
		)
	`, id, in.BankAccountID, in.BranchID, in.PeriodStart, in.PeriodEnd,
		shared.FormatMoney(openBal), shared.FormatMoney(closeBal), emptyToNil(in.FileName), contentHash, actor.ID)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Rekening koran dengan isi/hash yang sama sudah pernah diimpor.")
		}
		return nil, shared.Internal("Gagal menyimpan rekening koran.", err)
	}

	// C-16: validasi rentang tanggal mutasi dan rekonsiliasi saldo awal + mutasi = saldo akhir.
	netSigned := decimal.Zero
	for i, l := range in.Lines {
		debit, credit, signed, runBal, lineHash, err := parseStatementLine(l, i+1)
		if err != nil {
			return nil, err
		}
		txDate := strings.TrimSpace(l.TxDate)
		if txDate < in.PeriodStart || txDate > in.PeriodEnd {
			return nil, shared.BadRequest(fmt.Sprintf("Tanggal mutasi baris %d (%s) di luar periode rekening koran (%s s.d. %s).", i+1, txDate, in.PeriodStart, in.PeriodEnd))
		}
		netSigned = netSigned.Add(signed)
		_, err = tx.Exec(ctx, `
			INSERT INTO bank_statement_line (
				id, statement_id, line_no, tx_date, description, reference,
				debit, credit, signed_amount, running_balance, line_hash,
				matched_amount, match_status
			) VALUES (
				$1, $2, $3, $4::date, $5, $6,
				$7::numeric, $8::numeric, $9::numeric, $10::numeric, $11,
				0.00, 'unmatched'
			)
		`, shared.NewID("bsl"), id, i+1, txDate, strings.TrimSpace(l.Description), emptyToNil(l.Reference),
			shared.FormatMoney(debit), shared.FormatMoney(credit), shared.FormatMoney(signed), runBal, lineHash)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris rekening koran.", err)
		}
	}
	if len(in.Lines) > 0 && !openBal.Add(netSigned).Equal(closeBal) {
		return nil, shared.BadRequest(fmt.Sprintf("Saldo akhir rekening koran tidak sesuai (awal %s + mutasi %s = %s, tertulis %s).",
			shared.FormatMoney(openBal), shared.FormatMoney(netSigned), shared.FormatMoney(openBal.Add(netSigned)), shared.FormatMoney(closeBal)))
	}

	if err := system.WriteAuditTx(ctx, tx, actor, auditAction, "bank_statement", &id, &in.BranchID, nil, map[string]any{"contentHash": contentHash, "lineCount": len(in.Lines)}, "Simpan rekening koran", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit rekening koran.", err)
	}
	return s.GetBankStatement(ctx, actor, id)
}

// ListMatchCandidates returns unreconciled journal lines on the bank account's GL account.
func (s *Service) ListMatchCandidates(ctx context.Context, actor *auth.Actor, statementID, lineID string) ([]MatchCandidate, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:view", "accounting:view"}, ""); err != nil {
		return nil, err
	}
	var glAccountID, branchID, periodEnd string
	err := s.pool.QueryRow(ctx, `
		SELECT ba.account_id, bs.branch_id, bs.period_end::text
		FROM bank_statement bs
		JOIN bank_account ba ON ba.id = bs.bank_account_id
		WHERE bs.id = $1
	`, statementID).Scan(&glAccountID, &branchID, &periodEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Rekening koran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca rekening koran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	dirFilter := ""
	if strings.TrimSpace(lineID) != "" {
		var signedStr string
		if err := s.pool.QueryRow(ctx, `SELECT signed_amount::text FROM bank_statement_line WHERE id = $1 AND statement_id = $2`, strings.TrimSpace(lineID), statementID).Scan(&signedStr); err == nil {
			sAmt, _ := decimal.NewFromString(signedStr)
			if sAmt.IsPositive() {
				dirFilter = " AND (jl.debit - jl.credit) > 0"
			} else if sAmt.IsNegative() {
				dirFilter = " AND (jl.debit - jl.credit) < 0"
			}
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT jl.id, je.id, je.number, je.posting_date::text, je.source_type, je.source_id,
		       jl.debit::text, jl.credit::text, (jl.debit - jl.credit)::text,
		       COALESCE(m.matched, 0)::text,
		       GREATEST(abs(jl.debit - jl.credit) - COALESCE(m.matched, 0), 0)::text,
		       COALESCE(jl.memo, je.memo, '')
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		LEFT JOIN (
			SELECT journal_line_id, sum(matched_amount) AS matched
			FROM bank_reconciliation_match
			WHERE active = true
			GROUP BY journal_line_id
		) m ON m.journal_line_id = jl.id
		WHERE jl.account_id = $1
		  AND jl.branch_id = $2
		  AND je.posting_date <= $3::date
		  AND abs(jl.debit - jl.credit) > COALESCE(m.matched, 0)`+dirFilter+`
		ORDER BY je.posting_date DESC, je.number DESC
		LIMIT 200
	`, glAccountID, branchID, periodEnd)
	if err != nil {
		return nil, shared.Internal("Gagal mencari kandidat jurnal rekonsiliasi.", err)
	}
	defer rows.Close()

	out := []MatchCandidate{}
	for rows.Next() {
		var c MatchCandidate
		if err := rows.Scan(
			&c.JournalLineID, &c.EntryID, &c.EntryNumber, &c.PostingDate, &c.SourceType, &c.SourceID,
			&c.Debit, &c.Credit, &c.SignedAmount, &c.MatchedAmount, &c.Remaining, &c.Memo,
		); err != nil {
			return nil, shared.Internal("Gagal memindai kandidat jurnal.", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// MatchStatementLine matches one bank statement line to one or more journal lines (FIN-10).
func (s *Service) MatchStatementLine(ctx context.Context, actor *auth.Actor, statementID string, in MatchStatementLineInput, meta system.AuditMeta) (*BankStatement, error) {
	if err := auth.Authorize(actor, "invoices_payments:post", ""); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.StatementLineID) == "" || len(in.Matches) == 0 {
		return nil, shared.BadRequest("Baris rekening koran dan minimal satu baris jurnal wajib dipilih.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	err = tx.QueryRow(ctx, `SELECT status, branch_id FROM bank_statement WHERE id = $1 FOR UPDATE`, statementID).Scan(&status, &branchID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Rekening koran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci rekening koran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status == "finalized" {
		return nil, shared.Conflict("Rekening koran sudah difinalisasi dan tidak dapat diubah.")
	}

	var signedStr, curMatchedStr string
	err = tx.QueryRow(ctx, `
		SELECT signed_amount::text, matched_amount::text
		FROM bank_statement_line
		WHERE id = $1 AND statement_id = $2
		FOR UPDATE
	`, in.StatementLineID, statementID).Scan(&signedStr, &curMatchedStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Baris rekening koran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci baris rekening koran.", err)
	}
	signed, _ := decimal.NewFromString(signedStr)
	absSigned := signed.Abs()
	curMatched, _ := decimal.NewFromString(curMatchedStr)

	addTotal := decimal.Zero
	for _, m := range in.Matches {
		if strings.TrimSpace(m.JournalLineID) == "" {
			return nil, shared.BadRequest("ID baris jurnal wajib diisi.")
		}
		amt, err := shared.ParseMoney(m.MatchedAmount)
		if err != nil {
			return nil, err
		}
		if !amt.IsPositive() {
			return nil, shared.BadRequest("Nominal pencocokan harus lebih dari 0.")
		}
		addTotal = addTotal.Add(amt)
	}
	newTotal := curMatched.Add(addTotal)
	if newTotal.GreaterThan(absSigned) {
		return nil, shared.BadRequest(fmt.Sprintf(
			"Total pencocokan (%s) melebihi nominal mutasi (%s).",
			shared.FormatMoney(newTotal), shared.FormatMoney(absSigned),
		))
	}

	for _, m := range in.Matches {
		jlID := strings.TrimSpace(m.JournalLineID)
		// C-08: tolak pencocokan bila arah jurnal berlawanan dengan mutasi bank.
		var jlSignedStr string
		if err := tx.QueryRow(ctx, `SELECT (debit - credit)::text FROM journal_line WHERE id = $1`, jlID).Scan(&jlSignedStr); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest("Baris jurnal tidak ditemukan.")
			}
			return nil, shared.Internal("Gagal memeriksa arah baris jurnal.", err)
		}
		jlSigned, _ := decimal.NewFromString(jlSignedStr)
		if (signed.IsPositive() && !jlSigned.IsPositive()) || (signed.IsNegative() && !jlSigned.IsNegative()) {
			return nil, shared.BadRequest("Arah baris jurnal tidak sesuai dengan arah mutasi rekening koran (masuk/keluar).")
		}
		amt, _ := shared.ParseMoney(m.MatchedAmount)
		_, err = tx.Exec(ctx, `
			INSERT INTO bank_reconciliation_match (
				id, statement_id, statement_line_id, journal_line_id, matched_amount, matched_by, active
			) VALUES ($1, $2, $3, $4, $5::numeric, $6, true)
		`, shared.NewID("brm"), statementID, in.StatementLineID, jlID, shared.FormatMoney(amt), actor.ID)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan pencocokan bank.", err)
		}
	}

	matchStatus := "partial"
	if newTotal.Equal(absSigned) {
		matchStatus = "matched"
	} else if newTotal.IsZero() {
		matchStatus = "unmatched"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE bank_statement_line
		SET matched_amount = $2::numeric, match_status = $3
		WHERE id = $1
	`, in.StatementLineID, shared.FormatMoney(newTotal), matchStatus); err != nil {
		return nil, shared.Internal("Gagal memperbarui status pencocokan baris.", err)
	}
	if status == "draft" {
		if _, err := tx.Exec(ctx, `UPDATE bank_statement SET status = 'reconciling', version = version + 1, updated_at = now() WHERE id = $1`, statementID); err != nil {
			return nil, shared.Internal("Gagal memperbarui status rekening koran.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "bank_statement_match", "bank_statement", &statementID, &branchID, nil, in, "Cocokkan mutasi bank", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pencocokan bank.", err)
	}
	return s.GetBankStatement(ctx, actor, statementID)
}

// UnmatchStatementLine deactivates a match with a reason and updates matched_amount/match_status.
func (s *Service) UnmatchStatementLine(ctx context.Context, actor *auth.Actor, statementID string, in UnmatchStatementLineInput, meta system.AuditMeta) (*BankStatement, error) {
	if err := auth.Authorize(actor, "invoices_payments:post", ""); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan cocok wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	err = tx.QueryRow(ctx, `SELECT status, branch_id FROM bank_statement WHERE id = $1 FOR UPDATE`, statementID).Scan(&status, &branchID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Rekening koran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci rekening koran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status == "finalized" {
		return nil, shared.Conflict("Rekening koran sudah difinalisasi dan tidak dapat diubah.")
	}

	tag, err := tx.Exec(ctx, `
		UPDATE bank_reconciliation_match
		SET active = false, unmatched_by = $4, unmatched_at = now(), unmatch_reason = $5
		WHERE statement_id = $1 AND statement_line_id = $2 AND journal_line_id = $3 AND active = true
	`, statementID, strings.TrimSpace(in.StatementLineID), strings.TrimSpace(in.JournalLineID), actor.ID, reason)
	if err != nil {
		return nil, shared.Internal("Gagal melepas pencocokan bank.", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, shared.NotFound("Pencocokan aktif tidak ditemukan.")
	}

	var signedStr, newMatchedStr string
	err = tx.QueryRow(ctx, `
		SELECT l.signed_amount::text, COALESCE((
			SELECT sum(m.matched_amount)
			FROM bank_reconciliation_match m
			WHERE m.statement_line_id = l.id AND m.active = true
		), 0)::text
		FROM bank_statement_line l
		WHERE l.id = $1 AND l.statement_id = $2
	`, strings.TrimSpace(in.StatementLineID), statementID).Scan(&signedStr, &newMatchedStr)
	if err != nil {
		return nil, shared.Internal("Gagal menghitung ulang saldo cocok.", err)
	}
	signed, _ := decimal.NewFromString(signedStr)
	newMatched, _ := decimal.NewFromString(newMatchedStr)
	matchStatus := "unmatched"
	if newMatched.Equal(signed.Abs()) && newMatched.IsPositive() {
		matchStatus = "matched"
	} else if newMatched.IsPositive() {
		matchStatus = "partial"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE bank_statement_line
		SET matched_amount = $2::numeric, match_status = $3
		WHERE id = $1
	`, strings.TrimSpace(in.StatementLineID), shared.FormatMoney(newMatched), matchStatus); err != nil {
		return nil, shared.Internal("Gagal memperbarui baris rekening koran.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "bank_statement_unmatch", "bank_statement", &statementID, &branchID, nil, in, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pelepasan cocok.", err)
	}
	return s.GetBankStatement(ctx, actor, statementID)
}

// FinalizeBankStatement finalizes reconciliation if difference is zero or a reason is provided.
func (s *Service) FinalizeBankStatement(ctx context.Context, actor *auth.Actor, statementID, reason string, meta system.AuditMeta) (*BankStatement, error) {
	if err := auth.Authorize(actor, "invoices_payments:post", ""); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID, periodEnd, closeBalStr, glAccountID string
	err = tx.QueryRow(ctx, `
		SELECT bs.status, bs.branch_id, bs.period_end::text, bs.closing_balance::text, ba.account_id
		FROM bank_statement bs
		JOIN bank_account ba ON ba.id = bs.bank_account_id
		WHERE bs.id = $1
		FOR UPDATE OF bs
	`, statementID).Scan(&status, &branchID, &periodEnd, &closeBalStr, &glAccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Rekening koran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci rekening koran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status == "finalized" {
		return nil, shared.Conflict("Rekening koran sudah difinalisasi.")
	}

	bookBal, err := accountBookBalanceTx(ctx, tx, glAccountID, periodEnd, branchID)
	if err != nil {
		return nil, err
	}
	closeBal, _ := decimal.NewFromString(closeBalStr)
	diff := closeBal.Sub(bookBal)
	if !diff.IsZero() && reason == "" {
		return nil, shared.BadRequest(fmt.Sprintf(
			"Terdapat selisih saldo akhir (%s); isi alasan untuk tetap memfinalisasi.",
			shared.FormatMoney(diff),
		))
	}

	if _, err := tx.Exec(ctx, `
		UPDATE bank_statement
		SET status = 'finalized', finalized_by = $2, finalized_at = now(),
		    finalize_reason = $3, version = version + 1, updated_at = now()
		WHERE id = $1
	`, statementID, actor.ID, emptyToNil(reason)); err != nil {
		return nil, shared.Internal("Gagal memfinalisasi rekening koran.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "bank_statement_finalize", "bank_statement", &statementID, &branchID, map[string]any{"status": status}, map[string]any{"status": "finalized", "difference": shared.FormatMoney(diff)}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit finalisasi rekening koran.", err)
	}
	return s.GetBankStatement(ctx, actor, statementID)
}

// GetBankReconciliationReport builds the reconciliation difference report (FIN-10).
func (s *Service) GetBankReconciliationReport(ctx context.Context, actor *auth.Actor, statementID string) (*BankReconciliationReport, error) {
	bs, err := s.GetBankStatement(ctx, actor, statementID)
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi baca.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	bookBal, err := accountBookBalanceTx(ctx, tx, bs.GLAccountID, bs.PeriodEnd, bs.BranchID)
	if err != nil {
		return nil, err
	}
	closeBal, _ := decimal.NewFromString(bs.ClosingBalance)
	matchedTotal := decimal.Zero
	unmatchedTotal := decimal.Zero
	unmatched := []BankStatementLine{}
	for _, l := range bs.Lines {
		m, _ := decimal.NewFromString(l.MatchedAmount)
		signed, _ := decimal.NewFromString(l.SignedAmount)
		matchedTotal = matchedTotal.Add(m)
		if l.MatchStatus != "matched" {
			unmatched = append(unmatched, l)
			unmatchedTotal = unmatchedTotal.Add(signed.Abs().Sub(m))
		}
	}
	diff := closeBal.Sub(bookBal)
	return &BankReconciliationReport{
		StatementID:     bs.ID,
		BankAccountID:   bs.BankAccountID,
		BankAccountName: bs.BankAccountName,
		BranchID:        bs.BranchID,
		PeriodStart:     bs.PeriodStart,
		PeriodEnd:       bs.PeriodEnd,
		Status:          bs.Status,
		OpeningBalance:  bs.OpeningBalance,
		ClosingBalance:  bs.ClosingBalance,
		BookBalance:     shared.FormatMoney(bookBal),
		MatchedTotal:    shared.FormatMoney(matchedTotal),
		UnmatchedLines:  unmatched,
		UnmatchedTotal:  shared.FormatMoney(unmatchedTotal),
		Difference:      shared.FormatMoney(diff),
		IsBalanced:      diff.IsZero(),
		FinalizeReason:  bs.FinalizeReason,
		GeneratedAt:     time.Now().UTC(),
	}, nil
}

// RenderBankReconciliationHTML renders an escaped A4 HTML bank reconciliation report.
func (s *Service) RenderBankReconciliationHTML(ctx context.Context, actor *auth.Actor, statementID string) ([]byte, error) {
	rep, err := s.GetBankReconciliationReport(ctx, actor, statementID)
	if err != nil {
		return nil, err
	}
	company := companyNamePool(ctx, s.pool)
	branch := branchNamePool(ctx, s.pool, rep.BranchID)
	headers := []string{"Tanggal", "Deskripsi", "Referensi", "Mutasi", "Cocok", "Status"}
	rows := make([][]string, 0, len(rep.UnmatchedLines))
	for _, l := range rep.UnmatchedLines {
		rows = append(rows, []string{
			l.TxDate,
			l.Description,
			derefStr(l.Reference),
			l.SignedAmount,
			l.MatchedAmount,
			l.MatchStatus,
		})
	}
	notes := []string{
		fmt.Sprintf("Rekening: %s (%s)", rep.BankAccountName, branch),
		fmt.Sprintf("Periode: %s s/d %s | Status: %s", rep.PeriodStart, rep.PeriodEnd, printtpl.Cell(rep.Status)),
		fmt.Sprintf("Saldo Akhir Rekening Koran: %s | Saldo Buku: %s | Selisih: %s", rep.ClosingBalance, rep.BookBalance, rep.Difference),
		fmt.Sprintf("Total Cocok: %s | Total Belum Cocok: %s", rep.MatchedTotal, rep.UnmatchedTotal),
	}
	if rep.FinalizeReason != nil && *rep.FinalizeReason != "" {
		notes = append(notes, "Alasan Finalisasi: "+*rep.FinalizeReason)
	}
	return buildReportHTML("Laporan Rekonsiliasi Bank", company, fmt.Sprintf("%s · %s s/d %s", rep.BankAccountName, rep.PeriodStart, rep.PeriodEnd), headers, rows, notes), nil
}

// DeleteBankStatement deletes a bank statement that has not been finalized and has no matched lines (C-16).
func (s *Service) DeleteBankStatement(ctx context.Context, actor *auth.Actor, statementID string, meta system.AuditMeta) error {
	if err := auth.AuthorizeAny(actor, []string{"accounting:delete", "accounting:post"}, ""); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var branchID, status, bankAccountID string
	var periodStart, periodEnd string
	err = tx.QueryRow(ctx, `
		SELECT branch_id, status, bank_account_id, period_start::text, period_end::text
		FROM bank_statement
		WHERE id = $1 FOR UPDATE
	`, statementID).Scan(&branchID, &status, &bankAccountID, &periodStart, &periodEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.NotFound("Rekening koran tidak ditemukan.")
	}
	if err != nil {
		return shared.Internal("Gagal membaca rekening koran.", err)
	}
	if !actor.HasBranch(branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang rekening koran ini.")
	}
	if status == "finalized" {
		return shared.Conflict("Rekening koran yang sudah difinalisasi tidak dapat dihapus.")
	}

	var matchedCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM bank_statement_line
		WHERE statement_id = $1 AND match_status = 'matched'
	`, statementID).Scan(&matchedCount); err != nil {
		return shared.Internal("Gagal memeriksa status pencocokan baris.", err)
	}
	if matchedCount > 0 {
		return shared.Conflict(fmt.Sprintf("Rekening koran masih memiliki %d baris yang sudah dicocokkan; batalkan pencocokan terlebih dahulu.", matchedCount))
	}

	if _, err := tx.Exec(ctx, `DELETE FROM bank_statement WHERE id = $1`, statementID); err != nil {
		return shared.Internal("Gagal menghapus rekening koran.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "bank_statement.deleted", "bank_statement", &statementID, &branchID,
		map[string]any{"bankAccountId": bankAccountID, "periodStart": periodStart, "periodEnd": periodEnd, "status": status},
		nil, "Hapus rekening koran belum final", meta); err != nil {
		return shared.Internal("Gagal mencatat audit hapus rekening koran.", err)
	}
	return tx.Commit(ctx)
}
