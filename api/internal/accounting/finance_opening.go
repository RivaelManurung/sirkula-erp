package accounting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// FinanceOpening represents an opening balance document for GL, AR, AP, and advances (FIN-04, AC-36).
type FinanceOpening struct {
	ID             string               `json:"id"`
	Number         *string              `json:"number"`
	BranchID       string               `json:"branchId"`
	DocDate        string               `json:"docDate"`
	PostingDate    string               `json:"postingDate"`
	PeriodID       *string              `json:"periodId"`
	Status         string               `json:"status"`
	Version        int                  `json:"version"`
	Notes          *string              `json:"notes"`
	CancelReason   *string              `json:"cancelReason"`
	JournalEntryID *string              `json:"journalEntryId"`
	CreatedBy      string               `json:"createdBy"`
	PostedBy       *string              `json:"postedBy"`
	PostedAt       *time.Time           `json:"postedAt"`
	CancelledBy    *string              `json:"cancelledBy"`
	CancelledAt    *time.Time           `json:"cancelledAt"`
	CreatedAt      time.Time            `json:"createdAt"`
	UpdatedAt      time.Time            `json:"updatedAt"`
	Lines          []FinanceOpeningLine `json:"lines,omitempty"`
}

// FinanceOpeningLine represents a line inside a FinanceOpening document.
type FinanceOpeningLine struct {
	ID           string  `json:"id"`
	OpeningID    string  `json:"openingId"`
	LineNo       int     `json:"lineNo"`
	Kind         string  `json:"kind"` // 'receivable', 'payable', 'advance', 'gl'
	PartyID      *string `json:"partyId"`
	PartyCode    string  `json:"partyCode,omitempty"`
	PartyName    string  `json:"partyName,omitempty"`
	AccountID    string  `json:"accountId"`
	AccountCode  string  `json:"accountCode,omitempty"`
	AccountName  string  `json:"accountName,omitempty"`
	RefNumber    *string `json:"refNumber"`
	OriginalDate *string `json:"originalDate"`
	DueDate      *string `json:"dueDate"`
	Debit        string  `json:"debit"`
	Credit       string  `json:"credit"`
	Memo         *string `json:"memo"`
}

// FinanceOpeningLineInput describes an input line for creating/updating a finance opening.
type FinanceOpeningLineInput struct {
	Kind         string `json:"kind"`
	PartyID      string `json:"partyId"`
	AccountID    string `json:"accountId"`
	RefNumber    string `json:"refNumber"`
	OriginalDate string `json:"originalDate"`
	DueDate      string `json:"dueDate"`
	Debit        string `json:"debit"`
	Credit       string `json:"credit"`
	Memo         string `json:"memo"`
}

// FinanceOpeningInput is the input for creating a FinanceOpening draft.
type FinanceOpeningInput struct {
	BranchID    string                    `json:"branchId"`
	DocDate     string                    `json:"docDate"`
	PostingDate string                    `json:"postingDate"`
	Notes       string                    `json:"notes"`
	Lines       []FinanceOpeningLineInput `json:"lines"`
}

// UpdateFinanceOpeningInput is the input for updating a FinanceOpening draft with optimistic locking.
type UpdateFinanceOpeningInput struct {
	Version     int                       `json:"version"`
	DocDate     string                    `json:"docDate"`
	PostingDate string                    `json:"postingDate"`
	Notes       *string                   `json:"notes"`
	Lines       []FinanceOpeningLineInput `json:"lines"`
}

// FinanceOpeningFilter filters FinanceOpening queries.
type FinanceOpeningFilter struct {
	BranchID string
	Status   string
	Limit    int
	Offset   int
}

const finOpeningCols = `
	id, number, branch_id, doc_date::text, posting_date::text, period_id,
	status, version, notes, cancel_reason, journal_entry_id,
	created_by, posted_by, posted_at, cancelled_by, cancelled_at, created_at, updated_at
`

func scanFinanceOpening(row pgx.Row) (FinanceOpening, error) {
	var fo FinanceOpening
	err := row.Scan(
		&fo.ID, &fo.Number, &fo.BranchID, &fo.DocDate, &fo.PostingDate, &fo.PeriodID,
		&fo.Status, &fo.Version, &fo.Notes, &fo.CancelReason, &fo.JournalEntryID,
		&fo.CreatedBy, &fo.PostedBy, &fo.PostedAt, &fo.CancelledBy, &fo.CancelledAt, &fo.CreatedAt, &fo.UpdatedAt,
	)
	return fo, err
}

func validateFinanceOpeningLines(payloads []FinanceOpeningLineInput) ([]struct {
	kind         string
	partyID      string
	accountID    string
	refNumber    string
	originalDate string
	dueDate      string
	debit        decimal.Decimal
	credit       decimal.Decimal
	memo         string
}, error) {
	if len(payloads) == 0 {
		return nil, shared.BadRequest("Minimal 1 baris saldo awal keuangan wajib diisi.")
	}
	type parsedLine struct {
		kind         string
		partyID      string
		accountID    string
		refNumber    string
		originalDate string
		dueDate      string
		debit        decimal.Decimal
		credit       decimal.Decimal
		memo         string
	}
	out := make([]struct {
		kind         string
		partyID      string
		accountID    string
		refNumber    string
		originalDate string
		dueDate      string
		debit        decimal.Decimal
		credit       decimal.Decimal
		memo         string
	}, 0, len(payloads))

	for i, p := range payloads {
		lineNo := i + 1
		kind := strings.TrimSpace(p.Kind)
		if kind != "receivable" && kind != "payable" && kind != "advance" && kind != "gl" {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: jenis saldo awal harus receivable, payable, advance, atau gl.", lineNo))
		}
		accID := strings.TrimSpace(p.AccountID)
		if accID == "" {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: akun wajib dipilih.", lineNo))
		}
		partyID := strings.TrimSpace(p.PartyID)
		if kind != "gl" && partyID == "" {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: pihak (pelanggan/pemasok) wajib diisi untuk jenis %s.", lineNo, kind))
		}
		debitStr := strings.TrimSpace(p.Debit)
		if debitStr == "" {
			debitStr = "0.00"
		}
		creditStr := strings.TrimSpace(p.Credit)
		if creditStr == "" {
			creditStr = "0.00"
		}
		debit, err := shared.ParseMoney(debitStr)
		if err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: %s", lineNo, err.Error()))
		}
		credit, err := shared.ParseMoney(creditStr)
		if err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: %s", lineNo, err.Error()))
		}
		if debit.IsNegative() || credit.IsNegative() {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: debit dan kredit tidak boleh negatif.", lineNo))
		}
		if debit.IsPositive() == credit.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: isi salah satu debit atau kredit lebih dari 0.", lineNo))
		}
		out = append(out, parsedLine{
			kind:         kind,
			partyID:      partyID,
			accountID:    accID,
			refNumber:    strings.TrimSpace(p.RefNumber),
			originalDate: strings.TrimSpace(p.OriginalDate),
			dueDate:      strings.TrimSpace(p.DueDate),
			debit:        debit,
			credit:       credit,
			memo:         strings.TrimSpace(p.Memo),
		})
	}
	return out, nil
}

func loadFinanceOpeningLines(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, openingID string) ([]FinanceOpeningLine, error) {
	rows, err := q.Query(ctx, `
		SELECT fl.id, fl.opening_id, fl.line_no, fl.kind,
		       fl.party_id, COALESCE(p.code, ''), COALESCE(p.name, ''),
		       fl.account_id, a.code, a.name,
		       fl.ref_number, fl.original_date::text, fl.due_date::text,
		       fl.debit::text, fl.credit::text, fl.memo
		FROM finance_opening_line fl
		JOIN account a ON a.id = fl.account_id
		LEFT JOIN party p ON p.id = fl.party_id
		WHERE fl.opening_id = $1
		ORDER BY fl.line_no ASC
	`, openingID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris saldo awal keuangan.", err)
	}
	defer rows.Close()
	out := []FinanceOpeningLine{}
	for rows.Next() {
		var l FinanceOpeningLine
		if err := rows.Scan(
			&l.ID, &l.OpeningID, &l.LineNo, &l.Kind,
			&l.PartyID, &l.PartyCode, &l.PartyName,
			&l.AccountID, &l.AccountCode, &l.AccountName,
			&l.RefNumber, &l.OriginalDate, &l.DueDate,
			&l.Debit, &l.Credit, &l.Memo,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris saldo awal keuangan.", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListFinanceOpenings lists finance opening balance documents scoped to actor branches (FIN-04).
func (s *Service) ListFinanceOpenings(ctx context.Context, actor *auth.Actor, filter FinanceOpeningFilter) ([]FinanceOpening, int, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view"}, filter.BranchID); err != nil {
		return nil, 0, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	where := `WHERE branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if filter.BranchID != "" {
		where += fmt.Sprintf(" AND branch_id = $%d", idx)
		args = append(args, filter.BranchID)
		idx++
	}
	if filter.Status != "" {
		where += fmt.Sprintf(" AND status = $%d", idx)
		args = append(args, filter.Status)
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM finance_opening "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung dokumen saldo awal keuangan.", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM finance_opening %s ORDER BY posting_date DESC, created_at DESC LIMIT $%d OFFSET $%d", finOpeningCols, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca dokumen saldo awal keuangan.", err)
	}
	defer rows.Close()

	out := []FinanceOpening{}
	for rows.Next() {
		fo, err := scanFinanceOpening(rows)
		if err != nil {
			return nil, 0, shared.Internal("Gagal memindai saldo awal keuangan.", err)
		}
		out = append(out, fo)
	}
	return out, total, rows.Err()
}

// GetFinanceOpeningByID retrieves a FinanceOpening document with its lines.
func (s *Service) GetFinanceOpeningByID(ctx context.Context, actor *auth.Actor, id string) (*FinanceOpening, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view"}, ""); err != nil {
		return nil, err
	}
	fo, err := scanFinanceOpening(s.pool.QueryRow(ctx, "SELECT "+finOpeningCols+" FROM finance_opening WHERE id = $1", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen saldo awal keuangan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca saldo awal keuangan.", err)
	}
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view"}, fo.BranchID); err != nil {
		return nil, err
	}
	lines, err := loadFinanceOpeningLines(ctx, s.pool, fo.ID)
	if err != nil {
		return nil, err
	}
	fo.Lines = lines
	return &fo, nil
}

// CreateFinanceOpening creates a draft FinanceOpening document (FIN-04).
func (s *Service) CreateFinanceOpening(ctx context.Context, actor *auth.Actor, in FinanceOpeningInput, meta system.AuditMeta) (*FinanceOpening, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "accounting:create", in.BranchID); err != nil {
		return nil, err
	}
	if in.BranchID == "" {
		return nil, shared.BadRequest("Cabang wajib dipilih.")
	}
	in.DocDate = strings.TrimSpace(in.DocDate)
	if in.DocDate == "" {
		in.DocDate = shared.TodayDate(shared.DefaultTimezone)
	}
	in.PostingDate = strings.TrimSpace(in.PostingDate)
	if in.PostingDate == "" {
		in.PostingDate = in.DocDate
	}
	lines, err := validateFinanceOpeningLines(in.Lines)
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("fop")
	fo, err := scanFinanceOpening(tx.QueryRow(ctx, `
		INSERT INTO finance_opening (id, branch_id, doc_date, posting_date, status, version, notes, created_by)
		VALUES ($1, $2, $3::date, $4::date, 'draft', 1, $5, $6)
		RETURNING `+finOpeningCols, id, in.BranchID, in.DocDate, in.PostingDate, emptyToNil(in.Notes), actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal membuat dokumen saldo awal keuangan.", err)
	}

	for i, l := range lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO finance_opening_line (
				id, opening_id, line_no, kind, party_id, account_id, ref_number, original_date, due_date, debit, credit, memo
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9::date, $10::numeric, $11::numeric, $12)
		`, shared.NewID("fol"), fo.ID, i+1, l.kind, emptyToNil(l.partyID), l.accountID,
			emptyToNil(l.refNumber), emptyToNil(l.originalDate), emptyToNil(l.dueDate),
			shared.FormatMoney(l.debit), shared.FormatMoney(l.credit), emptyToNil(l.memo)); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris saldo awal keuangan.", err)
		}
	}

	fo.Lines, err = loadFinanceOpeningLines(ctx, tx, fo.ID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "finance_opening_create", "finance_opening", &fo.ID, &fo.BranchID, nil, fo, "Buat draft saldo awal keuangan", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit saldo awal keuangan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit saldo awal keuangan.", err)
	}
	return &fo, nil
}

// UpdateFinanceOpening updates a draft FinanceOpening document with optimistic locking.
func (s *Service) UpdateFinanceOpening(ctx context.Context, actor *auth.Actor, id string, in UpdateFinanceOpeningInput, meta system.AuditMeta) (*FinanceOpening, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanFinanceOpening(tx.QueryRow(ctx, "SELECT "+finOpeningCols+" FROM finance_opening WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen saldo awal keuangan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci saldo awal keuangan.", err)
	}
	if err := auth.Authorize(actor, "accounting:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen saldo awal berstatus draft yang dapat diubah.")
	}
	if in.Version <= 0 || prev.Version != in.Version {
		return nil, shared.Conflict("Dokumen telah diubah pengguna lain. Muat ulang dan coba lagi.")
	}

	docDate := prev.DocDate
	if d := strings.TrimSpace(in.DocDate); d != "" {
		docDate = d
	}
	postingDate := prev.PostingDate
	if d := strings.TrimSpace(in.PostingDate); d != "" {
		postingDate = d
	}
	notes := prev.Notes
	if in.Notes != nil {
		notes = emptyToNil(*in.Notes)
	}
	lines, err := validateFinanceOpeningLines(in.Lines)
	if err != nil {
		return nil, err
	}

	updated, err := scanFinanceOpening(tx.QueryRow(ctx, `
		UPDATE finance_opening
		SET doc_date = $2::date, posting_date = $3::date, notes = $4, version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+finOpeningCols, id, docDate, postingDate, notes))
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui saldo awal keuangan.", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM finance_opening_line WHERE opening_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama saldo awal keuangan.", err)
	}
	for i, l := range lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO finance_opening_line (
				id, opening_id, line_no, kind, party_id, account_id, ref_number, original_date, due_date, debit, credit, memo
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9::date, $10::numeric, $11::numeric, $12)
		`, shared.NewID("fol"), id, i+1, l.kind, emptyToNil(l.partyID), l.accountID,
			emptyToNil(l.refNumber), emptyToNil(l.originalDate), emptyToNil(l.dueDate),
			shared.FormatMoney(l.debit), shared.FormatMoney(l.credit), emptyToNil(l.memo)); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris baru saldo awal keuangan.", err)
		}
	}

	updated.Lines, err = loadFinanceOpeningLines(ctx, tx, updated.ID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "finance_opening_update", "finance_opening", &updated.ID, &updated.BranchID, prev, updated, "Ubah draft saldo awal keuangan", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit perubahan saldo awal keuangan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan saldo awal keuangan.", err)
	}
	return &updated, nil
}

// resolveOpeningClearingAccountTx finds the active non-group opening_clearing account.
func resolveOpeningClearingAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	var accID string
	err := tx.QueryRow(ctx, `
		SELECT account_id
		FROM account_mapping
		WHERE scope_type = 'transaction' AND mapping_key = 'opening_clearing'
		LIMIT 1
	`).Scan(&accID)
	if err == nil && accID != "" {
		return accID, nil
	}
	err = tx.QueryRow(ctx, `
		SELECT id
		FROM account
		WHERE account_type = 'opening_clearing' AND is_group = false AND active = true AND frozen = false
		ORDER BY code ASC
		LIMIT 1
	`).Scan(&accID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.BadRequest("Akun opening_clearing aktif belum tersedia di COA. Buat akun tipe opening_clearing terlebih dahulu.")
	}
	if err != nil {
		return "", shared.Internal("Gagal mencari akun opening_clearing.", err)
	}
	return accID, nil
}

// PostFinanceOpening posts a FinanceOpening document with automatic balancing to opening_clearing
// and writes open_item_entry rows with original dates and due dates (FIN-04, AC-36).
func (s *Service) PostFinanceOpening(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*FinanceOpening, error) {
	if err := auth.Authorize(actor, "accounting:post", ""); err != nil {
		return nil, err
	}
	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM finance_opening WHERE id = $1`, id).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen saldo awal keuangan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca saldo awal keuangan.", err)
	}
	if err := auth.Authorize(actor, "accounting:post", branchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("finance_opening_post", id, fmt.Sprintf("%d", version))
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "finance_opening_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached FinanceOpening
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			if err := auth.Authorize(actor, "accounting:post", cached.BranchID); err != nil {
				return nil, err
			}
			return &cached, nil
		}
	}

	prev, err := scanFinanceOpening(tx.QueryRow(ctx, "SELECT "+finOpeningCols+" FROM finance_opening WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen saldo awal keuangan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci saldo awal keuangan.", err)
	}
	if err := auth.Authorize(actor, "accounting:post", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen saldo awal berstatus draft yang dapat diposting.")
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}

	clearingAccID, err := resolveOpeningClearingAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}

	lines, err := loadFinanceOpeningLines(ctx, tx, prev.ID)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, shared.BadRequest("Dokumen saldo awal keuangan tidak memiliki baris.")
	}

	jeLines := make([]JournalLineInput, 0, len(lines)+1)
	totalDebit := decimal.Zero
	totalCredit := decimal.Zero
	for _, l := range lines {
		d, err := shared.ParseMoney(l.Debit)
		if err != nil {
			return nil, err
		}
		c, err := shared.ParseMoney(l.Credit)
		if err != nil {
			return nil, err
		}
		totalDebit = totalDebit.Add(d)
		totalCredit = totalCredit.Add(c)
		jeLines = append(jeLines, JournalLineInput{
			AccountID: l.AccountID,
			BranchID:  prev.BranchID,
			PartyID:   derefStr(l.PartyID),
			Debit:     d,
			Credit:    c,
			Memo:      derefStr(l.Memo),
		})
	}

	// Auto-balance to opening_clearing if lines are unbalanced.
	diff := totalDebit.Sub(totalCredit)
	if diff.IsPositive() {
		jeLines = append(jeLines, JournalLineInput{
			AccountID: clearingAccID,
			BranchID:  prev.BranchID,
			Debit:     decimal.Zero,
			Credit:    diff,
			Memo:      "Penyeimbang saldo awal (opening clearing)",
		})
	} else if diff.IsNegative() {
		jeLines = append(jeLines, JournalLineInput{
			AccountID: clearingAccID,
			BranchID:  prev.BranchID,
			Debit:     diff.Abs(),
			Credit:    decimal.Zero,
			Memo:      "Penyeimbang saldo awal (opening clearing)",
		})
	}

	memo := derefStr(prev.Notes)
	if memo == "" {
		memo = "Saldo awal keuangan"
	}
	entryID, number, err := PostJournalTx(ctx, tx, actor, PostJournalInput{
		DocType:       "FOP",
		DefaultPrefix: "FOP",
		BranchID:      prev.BranchID,
		PostingDate:   prev.PostingDate,
		SourceType:    "finance_opening",
		SourceID:      prev.ID,
		Purpose:       "post",
		IsOpening:     true,
		IsManual:      false,
		Memo:          memo,
		Lines:         jeLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	// Build open_item_entry rows for receivable, payable, and advance lines.
	openItems := make([]OpenItemInput, 0)
	for _, l := range lines {
		if l.Kind == "gl" {
			continue
		}
		d, err := shared.ParseMoney(l.Debit)
		if err != nil {
			return nil, err
		}
		c, err := shared.ParseMoney(l.Credit)
		if err != nil {
			return nil, err
		}
		amt := d.Sub(c) // positive for debit (AR), negative for credit (AP)
		origDate := derefStr(l.OriginalDate)
		if origDate == "" {
			origDate = prev.PostingDate
		}
		openItems = append(openItems, OpenItemInput{
			Kind:           l.Kind,
			PartyID:        derefStr(l.PartyID),
			AccountID:      l.AccountID,
			BranchID:       prev.BranchID,
			SourceType:     "finance_opening",
			SourceID:       prev.ID,
			TargetType:     "finance_opening_line",
			TargetID:       l.ID,
			Currency:       "IDR",
			ExchangeRate:   "1.00000000",
			AmountCurrency: amt,
			Amount:         amt,
			PostingDate:    origDate,
			DueDate:        derefStr(l.DueDate),
			JournalEntryID: entryID,
		})
	}
	if len(openItems) > 0 {
		if err := PostOpenItemsTx(ctx, tx, actor, openItems); err != nil {
			return nil, err
		}
	}

	periodID, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}

	updated, err := scanFinanceOpening(tx.QueryRow(ctx, `
		UPDATE finance_opening
		SET number = $2, period_id = $3, status = 'posted', journal_entry_id = $4,
		    posted_by = $5, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+finOpeningCols, prev.ID, number, periodID, entryID, actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui status posting saldo awal keuangan.", err)
	}
	updated.Lines = lines

	if err := system.WriteAuditTx(ctx, tx, actor, "finance_opening_post", "finance_opening", &updated.ID, &updated.BranchID, prev, updated, "Posting saldo awal keuangan", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit posting saldo awal keuangan.", err)
	}
	if idempotencyKey != "" {
		respBytes, err := json.Marshal(updated)
		if err != nil {
			return nil, shared.Internal("Gagal serialisasi respons posting.", err)
		}
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, respBytes); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting saldo awal keuangan.", err)
	}
	return &updated, nil
}

// CancelFinanceOpening reverses the opening journal and open_item_entry rows in an open period (FIN-04).
func (s *Service) CancelFinanceOpening(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*FinanceOpening, error) {
	if err := auth.Authorize(actor, "accounting:cancel", ""); err != nil {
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

	prev, err := scanFinanceOpening(tx.QueryRow(ctx, "SELECT "+finOpeningCols+" FROM finance_opening WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen saldo awal keuangan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci saldo awal keuangan.", err)
	}
	if err := auth.Authorize(actor, "accounting:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Status != "posted" || prev.JournalEntryID == nil {
		return nil, shared.Conflict("Hanya dokumen saldo awal yang sudah diposting yang dapat dibatalkan.")
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}

	// Read original journal lines to reverse them faithfully (including clearing line).
	jRows, err := tx.Query(ctx, `
		SELECT account_id, branch_id, party_id, department_id, project_id, debit::text, credit::text, memo
		FROM journal_line
		WHERE entry_id = $1
		ORDER BY line_no ASC
	`, *prev.JournalEntryID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris jurnal saldo awal.", err)
	}
	revLines := make([]JournalLineInput, 0)
	for jRows.Next() {
		var accID, bID, debitStr, creditStr string
		var partyID, deptID, projID, lineMemo *string
		if err := jRows.Scan(&accID, &bID, &partyID, &deptID, &projID, &debitStr, &creditStr, &lineMemo); err != nil {
			jRows.Close()
			return nil, shared.Internal("Gagal memindai baris jurnal saldo awal.", err)
		}
		d, err := shared.ParseMoney(debitStr)
		if err != nil {
			jRows.Close()
			return nil, err
		}
		c, err := shared.ParseMoney(creditStr)
		if err != nil {
			jRows.Close()
			return nil, err
		}
		revLines = append(revLines, JournalLineInput{
			AccountID:    accID,
			BranchID:     bID,
			PartyID:      derefStr(partyID),
			DepartmentID: derefStr(deptID),
			ProjectID:    derefStr(projID),
			Debit:        c,
			Credit:       d,
			Memo:         derefStr(lineMemo),
		})
	}
	jRows.Close()
	if err := jRows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris jurnal saldo awal.", err)
	}

	revEntryID, _, err := PostJournalTx(ctx, tx, actor, PostJournalInput{
		DocType:       "FOP",
		DefaultPrefix: "FOP",
		BranchID:      prev.BranchID,
		PostingDate:   prev.PostingDate,
		SourceType:    "finance_opening",
		SourceID:      prev.ID,
		Purpose:       "reverse",
		IsOpening:     true,
		IsManual:      false,
		ReversesID:    *prev.JournalEntryID,
		Memo:          fmt.Sprintf("Pembatalan saldo awal %s: %s", derefStr(prev.Number), reason),
		Lines:         revLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	// Reverse open_item_entry rows linked to this finance opening.
	oiRows, err := tx.Query(ctx, `
		SELECT id, kind, party_id, account_id, branch_id, target_type, target_id,
		       currency, exchange_rate::text, amount_currency::text, amount::text,
		       posting_date::text, due_date::text
		FROM open_item_entry
		WHERE source_type = 'finance_opening' AND source_id = $1 AND reverses_id IS NULL
	`, prev.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca open item saldo awal.", err)
	}
	revOpenItems := make([]OpenItemInput, 0)
	for oiRows.Next() {
		var oiID, kind, partyID, accID, bID, targetType, targetID, currency, exRate, amtCurrStr, amtStr, postDate string
		var dueDate *string
		if err := oiRows.Scan(&oiID, &kind, &partyID, &accID, &bID, &targetType, &targetID, &currency, &exRate, &amtCurrStr, &amtStr, &postDate, &dueDate); err != nil {
			oiRows.Close()
			return nil, shared.Internal("Gagal memindai open item saldo awal.", err)
		}
		amtCurr, err := shared.ParseMoney(amtCurrStr)
		if err != nil {
			oiRows.Close()
			return nil, err
		}
		amt, err := shared.ParseMoney(amtStr)
		if err != nil {
			oiRows.Close()
			return nil, err
		}
		revOpenItems = append(revOpenItems, OpenItemInput{
			Kind:           kind,
			PartyID:        partyID,
			AccountID:      accID,
			BranchID:       bID,
			SourceType:     "finance_opening",
			SourceID:       prev.ID,
			TargetType:     targetType,
			TargetID:       targetID,
			Currency:       currency,
			ExchangeRate:   exRate,
			AmountCurrency: amtCurr.Neg(),
			Amount:         amt.Neg(),
			PostingDate:    postDate,
			DueDate:        derefStr(dueDate),
			JournalEntryID: revEntryID,
			ReversesID:     oiID,
		})
	}
	oiRows.Close()
	if err := oiRows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca open item saldo awal.", err)
	}
	if len(revOpenItems) > 0 {
		if err := PostOpenItemsTx(ctx, tx, actor, revOpenItems); err != nil {
			return nil, err
		}
	}

	updated, err := scanFinanceOpening(tx.QueryRow(ctx, `
		UPDATE finance_opening
		SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(),
		    version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+finOpeningCols, prev.ID, reason, actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal membatalkan saldo awal keuangan.", err)
	}
	updated.Lines, err = loadFinanceOpeningLines(ctx, tx, updated.ID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "finance_opening_cancel", "finance_opening", &updated.ID, &updated.BranchID, prev, updated, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit pembatalan saldo awal keuangan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan saldo awal keuangan.", err)
	}
	return &updated, nil
}
