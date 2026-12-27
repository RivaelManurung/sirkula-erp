package accounting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// JournalDraft represents a manual journal document (FIN-02, FIN-14, AC-38).
type JournalDraft struct {
	ID                  string             `json:"id"`
	Number              *string            `json:"number"`
	BranchID            string             `json:"branchId"`
	DocDate             string             `json:"docDate"`
	PostingDate         string             `json:"postingDate"`
	PeriodID            *string            `json:"periodId"`
	Status              string             `json:"status"`
	Version             int                `json:"version"`
	Memo                *string            `json:"memo"`
	JournalEntryID      *string            `json:"journalEntryId"`
	ReversesJournalID   *string            `json:"reversesJournalId"`
	ReversedByJournalID *string            `json:"reversedByJournalId"`
	CreatedBy           string             `json:"createdBy"`
	PostedBy            *string            `json:"postedBy"`
	PostedAt            *time.Time         `json:"postedAt"`
	CreatedAt           time.Time          `json:"createdAt"`
	UpdatedAt           time.Time          `json:"updatedAt"`
	Lines               []JournalDraftLine `json:"lines,omitempty"`
}

// JournalDraftLine represents a line inside a manual journal document.
type JournalDraftLine struct {
	ID           string  `json:"id"`
	DraftID      string  `json:"draftId"`
	LineNo       int     `json:"lineNo"`
	AccountID    string  `json:"accountId"`
	AccountCode  string  `json:"accountCode,omitempty"`
	AccountName  string  `json:"accountName,omitempty"`
	BranchID     string  `json:"branchId"`
	BranchCode   string  `json:"branchCode,omitempty"`
	PartyID      *string `json:"partyId"`
	DepartmentID *string `json:"departmentId"`
	ProjectID    *string `json:"projectId"`
	Debit        string  `json:"debit"`
	Credit       string  `json:"credit"`
	Memo         *string `json:"memo"`
}

// JournalLinePayload is the input payload for creating/updating journal draft lines.
type JournalLinePayload struct {
	AccountID    string `json:"accountId"`
	BranchID     string `json:"branchId"`
	PartyID      string `json:"partyId"`
	DepartmentID string `json:"departmentId"`
	ProjectID    string `json:"projectId"`
	Debit        string `json:"debit"`
	Credit       string `json:"credit"`
	Memo         string `json:"memo"`
}

// JournalDraftInput is the input for creating a manual journal draft.
type JournalDraftInput struct {
	BranchID    string               `json:"branchId"`
	DocDate     string               `json:"docDate"`
	PostingDate string               `json:"postingDate"`
	Memo        string               `json:"memo"`
	Lines       []JournalLinePayload `json:"lines"`
}

// UpdateJournalDraftInput is the input for updating a manual journal draft with optimistic locking.
type UpdateJournalDraftInput struct {
	Version     int                  `json:"version"`
	DocDate     string               `json:"docDate"`
	PostingDate string               `json:"postingDate"`
	Memo        *string              `json:"memo"`
	Lines       []JournalLinePayload `json:"lines"`
}

// JournalFilter filters journal draft queries.
type JournalFilter struct {
	BranchID string
	Status   string
	FromDate string
	ToDate   string
	Query    string
	Limit    int
	Offset   int
}

// JournalTemplate represents a reusable journal template (FIN-23).
type JournalTemplate struct {
	ID        string                `json:"id"`
	Code      string                `json:"code"`
	Name      string                `json:"name"`
	Memo      *string               `json:"memo"`
	Active    bool                  `json:"active"`
	CreatedAt time.Time             `json:"createdAt"`
	UpdatedAt time.Time             `json:"updatedAt"`
	Lines     []JournalTemplateLine `json:"lines,omitempty"`
}

// JournalTemplateLine represents a line inside a journal template.
type JournalTemplateLine struct {
	ID          string  `json:"id"`
	TemplateID  string  `json:"templateId"`
	LineNo      int     `json:"lineNo"`
	AccountID   string  `json:"accountId"`
	AccountCode string  `json:"accountCode,omitempty"`
	AccountName string  `json:"accountName,omitempty"`
	Side        string  `json:"side"` // 'debit' or 'credit'
	Memo        *string `json:"memo"`
}

// JournalTemplateLineInput is the input for a journal template line.
type JournalTemplateLineInput struct {
	AccountID string `json:"accountId"`
	Side      string `json:"side"`
	Memo      string `json:"memo"`
}

// JournalTemplateInput is the input for creating/updating a journal template.
type JournalTemplateInput struct {
	Code   string                     `json:"code"`
	Name   string                     `json:"name"`
	Memo   string                     `json:"memo"`
	Active *bool                      `json:"active"`
	Lines  []JournalTemplateLineInput `json:"lines"`
}

const journalDraftCols = `
	id, number, branch_id, doc_date::text, posting_date::text, period_id,
	status, version, memo, journal_entry_id, reverses_journal_id, reversed_by_journal_id,
	created_by, posted_by, posted_at, created_at, updated_at
`

func scanJournalDraft(row pgx.Row) (JournalDraft, error) {
	var j JournalDraft
	err := row.Scan(
		&j.ID, &j.Number, &j.BranchID, &j.DocDate, &j.PostingDate, &j.PeriodID,
		&j.Status, &j.Version, &j.Memo, &j.JournalEntryID, &j.ReversesJournalID, &j.ReversedByJournalID,
		&j.CreatedBy, &j.PostedBy, &j.PostedAt, &j.CreatedAt, &j.UpdatedAt,
	)
	return j, err
}

func parseDraftLines(defaultBranchID string, payloads []JournalLinePayload) ([]JournalLineInput, error) {
	if len(payloads) == 0 {
		return nil, shared.BadRequest("Minimal 1 baris jurnal wajib diisi.")
	}
	out := make([]JournalLineInput, 0, len(payloads))
	for i, p := range payloads {
		lineNo := i + 1
		accID := strings.TrimSpace(p.AccountID)
		if accID == "" {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: akun wajib dipilih.", lineNo))
		}
		bID := strings.TrimSpace(p.BranchID)
		if bID == "" {
			bID = defaultBranchID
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
		out = append(out, JournalLineInput{
			AccountID:    accID,
			BranchID:     bID,
			PartyID:      strings.TrimSpace(p.PartyID),
			DepartmentID: strings.TrimSpace(p.DepartmentID),
			ProjectID:    strings.TrimSpace(p.ProjectID),
			Debit:        debit,
			Credit:       credit,
			Memo:         strings.TrimSpace(p.Memo),
		})
	}
	return out, nil
}

func loadJournalDraftLines(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, draftID string) ([]JournalDraftLine, error) {
	rows, err := q.Query(ctx, `
		SELECT jl.id, jl.draft_id, jl.line_no, jl.account_id, a.code, a.name,
		       jl.branch_id, b.code, jl.party_id, jl.department_id, jl.project_id,
		       jl.debit::text, jl.credit::text, jl.memo
		FROM journal_draft_line jl
		JOIN account a ON a.id = jl.account_id
		JOIN branch b ON b.id = jl.branch_id
		WHERE jl.draft_id = $1
		ORDER BY jl.line_no ASC
	`, draftID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris jurnal.", err)
	}
	defer rows.Close()

	lines := []JournalDraftLine{}
	for rows.Next() {
		var l JournalDraftLine
		if err := rows.Scan(
			&l.ID, &l.DraftID, &l.LineNo, &l.AccountID, &l.AccountCode, &l.AccountName,
			&l.BranchID, &l.BranchCode, &l.PartyID, &l.DepartmentID, &l.ProjectID,
			&l.Debit, &l.Credit, &l.Memo,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris jurnal.", err)
		}
		lines = append(lines, l)
	}
	return lines, rows.Err()
}

// ListJournals lists manual journal drafts scoped to actor branches (FIN-02).
func (s *Service) ListJournals(ctx context.Context, actor *auth.Actor, filter JournalFilter) ([]JournalDraft, int, error) {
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
	if filter.FromDate != "" {
		where += fmt.Sprintf(" AND posting_date >= $%d::date", idx)
		args = append(args, filter.FromDate)
		idx++
	}
	if filter.ToDate != "" {
		where += fmt.Sprintf(" AND posting_date <= $%d::date", idx)
		args = append(args, filter.ToDate)
		idx++
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		where += fmt.Sprintf(" AND (COALESCE(number,'') ILIKE $%d OR COALESCE(memo,'') ILIKE $%d)", idx, idx)
		args = append(args, "%"+q+"%")
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM journal_draft "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung jurnal.", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM journal_draft %s ORDER BY posting_date DESC, created_at DESC LIMIT $%d OFFSET $%d", journalDraftCols, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar jurnal.", err)
	}
	defer rows.Close()

	out := []JournalDraft{}
	for rows.Next() {
		j, err := scanJournalDraft(rows)
		if err != nil {
			return nil, 0, shared.Internal("Gagal memindai jurnal.", err)
		}
		out = append(out, j)
	}
	return out, total, rows.Err()
}

// GetJournalByID retrieves a single manual journal draft with its lines.
func (s *Service) GetJournalByID(ctx context.Context, actor *auth.Actor, id string) (*JournalDraft, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view"}, ""); err != nil {
		return nil, err
	}
	j, err := scanJournalDraft(s.pool.QueryRow(ctx, "SELECT "+journalDraftCols+" FROM journal_draft WHERE id = $1", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Jurnal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca jurnal.", err)
	}
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view"}, j.BranchID); err != nil {
		return nil, err
	}
	lines, err := loadJournalDraftLines(ctx, s.pool, j.ID)
	if err != nil {
		return nil, err
	}
	j.Lines = lines
	return &j, nil
}

// CreateJournalDraft creates a new manual journal draft (FIN-02).
func (s *Service) CreateJournalDraft(ctx context.Context, actor *auth.Actor, in JournalDraftInput, meta system.AuditMeta) (*JournalDraft, error) {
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
	lines, err := parseDraftLines(in.BranchID, in.Lines)
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("jrd")
	j, err := scanJournalDraft(tx.QueryRow(ctx, `
		INSERT INTO journal_draft (id, branch_id, doc_date, posting_date, status, version, memo, created_by)
		VALUES ($1, $2, $3::date, $4::date, 'draft', 1, $5, $6)
		RETURNING `+journalDraftCols, id, in.BranchID, in.DocDate, in.PostingDate, emptyToNil(in.Memo), actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal membuat draft jurnal.", err)
	}

	for i, l := range lines {
		lineID := shared.NewID("jrl")
		if _, err := tx.Exec(ctx, `
			INSERT INTO journal_draft_line (
				id, draft_id, line_no, account_id, branch_id, party_id, department_id, project_id, debit, credit, memo
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10::numeric, $11)
		`, lineID, j.ID, i+1, l.AccountID, l.BranchID, emptyToNil(l.PartyID), emptyToNil(l.DepartmentID), emptyToNil(l.ProjectID),
			shared.FormatMoney(l.Debit), shared.FormatMoney(l.Credit), emptyToNil(l.Memo)); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris draft jurnal.", err)
		}
	}

	j.Lines, err = loadJournalDraftLines(ctx, tx, j.ID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "journal_draft_create", "journal_draft", &j.ID, &j.BranchID, nil, j, "Buat draft jurnal manual", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit draft jurnal.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit draft jurnal.", err)
	}
	return &j, nil
}

// UpdateJournalDraft updates a draft manual journal with optimistic locking.
func (s *Service) UpdateJournalDraft(ctx context.Context, actor *auth.Actor, id string, in UpdateJournalDraftInput, meta system.AuditMeta) (*JournalDraft, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanJournalDraft(tx.QueryRow(ctx, "SELECT "+journalDraftCols+" FROM journal_draft WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Jurnal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci jurnal.", err)
	}
	if err := auth.Authorize(actor, "accounting:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya jurnal berstatus draft yang dapat diubah.")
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
	memo := prev.Memo
	if in.Memo != nil {
		memo = emptyToNil(*in.Memo)
	}

	lines, err := parseDraftLines(prev.BranchID, in.Lines)
	if err != nil {
		return nil, err
	}

	updated, err := scanJournalDraft(tx.QueryRow(ctx, `
		UPDATE journal_draft
		SET doc_date = $2::date, posting_date = $3::date, memo = $4, version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+journalDraftCols, id, docDate, postingDate, memo))
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui draft jurnal.", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM journal_draft_line WHERE draft_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama draft jurnal.", err)
	}
	for i, l := range lines {
		lineID := shared.NewID("jrl")
		if _, err := tx.Exec(ctx, `
			INSERT INTO journal_draft_line (
				id, draft_id, line_no, account_id, branch_id, party_id, department_id, project_id, debit, credit, memo
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10::numeric, $11)
		`, lineID, id, i+1, l.AccountID, l.BranchID, emptyToNil(l.PartyID), emptyToNil(l.DepartmentID), emptyToNil(l.ProjectID),
			shared.FormatMoney(l.Debit), shared.FormatMoney(l.Credit), emptyToNil(l.Memo)); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris baru draft jurnal.", err)
		}
	}

	updated.Lines, err = loadJournalDraftLines(ctx, tx, updated.ID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "journal_draft_update", "journal_draft", &updated.ID, &updated.BranchID, prev, updated, "Ubah draft jurnal manual", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit perubahan draft jurnal.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan draft jurnal.", err)
	}
	return &updated, nil
}

// PostJournalDraft posts a manual journal draft into the core ledger with Idempotency-Key support (FIN-02, AC-38).
func (s *Service) PostJournalDraft(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*JournalDraft, error) {
	if err := auth.Authorize(actor, "accounting:post", ""); err != nil {
		return nil, err
	}
	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM journal_draft WHERE id = $1`, id).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Jurnal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca jurnal.", err)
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
		reqHash := hashRequest("journal_post", id, fmt.Sprintf("%d", version))
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "journal_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached JournalDraft
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			if err := auth.Authorize(actor, "accounting:post", cached.BranchID); err != nil {
				return nil, err
			}
			return &cached, nil
		}
	}

	prev, err := scanJournalDraft(tx.QueryRow(ctx, "SELECT "+journalDraftCols+" FROM journal_draft WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Jurnal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci jurnal.", err)
	}
	if err := auth.Authorize(actor, "accounting:post", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya jurnal berstatus draft yang dapat diposting.")
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}

	draftLines, err := loadJournalDraftLines(ctx, tx, prev.ID)
	if err != nil {
		return nil, err
	}
	jeLines := make([]JournalLineInput, 0, len(draftLines))
	for _, dl := range draftLines {
		d, err := shared.ParseMoney(dl.Debit)
		if err != nil {
			return nil, err
		}
		c, err := shared.ParseMoney(dl.Credit)
		if err != nil {
			return nil, err
		}
		jeLines = append(jeLines, JournalLineInput{
			AccountID:    dl.AccountID,
			BranchID:     dl.BranchID,
			PartyID:      derefStr(dl.PartyID),
			DepartmentID: derefStr(dl.DepartmentID),
			ProjectID:    derefStr(dl.ProjectID),
			Debit:        d,
			Credit:       c,
			Memo:         derefStr(dl.Memo),
		})
	}

	entryID, number, err := PostJournalTx(ctx, tx, actor, PostJournalInput{
		DocType:       "JE",
		DefaultPrefix: "JE",
		BranchID:      prev.BranchID,
		PostingDate:   prev.PostingDate,
		SourceType:    "journal_draft",
		SourceID:      prev.ID,
		Purpose:       "post",
		IsManual:      true,
		Memo:          derefStr(prev.Memo),
		Lines:         jeLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	periodID, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}

	updated, err := scanJournalDraft(tx.QueryRow(ctx, `
		UPDATE journal_draft
		SET number = $2, period_id = $3, status = 'posted', journal_entry_id = $4,
		    posted_by = $5, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+journalDraftCols, prev.ID, number, periodID, entryID, actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui status posting jurnal.", err)
	}
	updated.Lines = draftLines

	if err := system.WriteAuditTx(ctx, tx, actor, "journal_draft_post", "journal_draft", &updated.ID, &updated.BranchID, prev, updated, "Posting jurnal manual", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit posting jurnal.", err)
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
		return nil, shared.Internal("Gagal commit posting jurnal.", err)
	}
	return &updated, nil
}

// ReverseJournal creates and posts a reversing manual journal entry in an open period (FIN-14).
func (s *Service) ReverseJournal(ctx context.Context, actor *auth.Actor, id string, postingDate, reason string, meta system.AuditMeta) (*JournalDraft, error) {
	if err := auth.Authorize(actor, "accounting:cancel", ""); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembalikan jurnal wajib diisi.")
	}
	postingDate = strings.TrimSpace(postingDate)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	orig, err := scanJournalDraft(tx.QueryRow(ctx, "SELECT "+journalDraftCols+" FROM journal_draft WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Jurnal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci jurnal.", err)
	}
	if err := auth.Authorize(actor, "accounting:cancel", orig.BranchID); err != nil {
		return nil, err
	}
	if orig.Status == "reversed" || orig.ReversedByJournalID != nil {
		return nil, shared.Conflict("Jurnal sudah pernah dibalik.")
	}
	if orig.Status != "posted" || orig.JournalEntryID == nil {
		return nil, shared.Conflict("Hanya jurnal yang sudah diposting yang dapat dibalik.")
	}
	if postingDate == "" {
		postingDate = orig.PostingDate
	}

	origLines, err := loadJournalDraftLines(ctx, tx, orig.ID)
	if err != nil {
		return nil, err
	}
	revLines := make([]JournalLineInput, 0, len(origLines))
	for _, ol := range origLines {
		d, err := shared.ParseMoney(ol.Debit)
		if err != nil {
			return nil, err
		}
		c, err := shared.ParseMoney(ol.Credit)
		if err != nil {
			return nil, err
		}
		// Swap debit and credit to reverse.
		revLines = append(revLines, JournalLineInput{
			AccountID:    ol.AccountID,
			BranchID:     ol.BranchID,
			PartyID:      derefStr(ol.PartyID),
			DepartmentID: derefStr(ol.DepartmentID),
			ProjectID:    derefStr(ol.ProjectID),
			Debit:        c,
			Credit:       d,
			Memo:         derefStr(ol.Memo),
		})
	}

	revDraftID := shared.NewID("jrd")
	revMemo := fmt.Sprintf("Pembalikan jurnal %s: %s", derefStr(orig.Number), reason)
	revEntryID, revNumber, err := PostJournalTx(ctx, tx, actor, PostJournalInput{
		DocType:       "JE",
		DefaultPrefix: "JE",
		BranchID:      orig.BranchID,
		PostingDate:   postingDate,
		SourceType:    "journal_draft",
		SourceID:      orig.ID,
		Purpose:       "reverse",
		IsManual:      true,
		ReversesID:    *orig.JournalEntryID,
		Memo:          revMemo,
		Lines:         revLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	periodID, err := system.RequireOpenPeriodTx(ctx, tx, postingDate)
	if err != nil {
		return nil, err
	}

	revDraft, err := scanJournalDraft(tx.QueryRow(ctx, `
		INSERT INTO journal_draft (
			id, number, branch_id, doc_date, posting_date, period_id, status, version,
			memo, journal_entry_id, reverses_journal_id, created_by, posted_by, posted_at
		) VALUES (
			$1, $2, $3, $4::date, $4::date, $5, 'posted', 1,
			$6, $7, $8, $9, $9, now()
		) RETURNING `+journalDraftCols,
		revDraftID, revNumber, orig.BranchID, postingDate, periodID,
		revMemo, revEntryID, orig.ID, actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal membuat dokumen jurnal pembalik.", err)
	}

	for i, l := range revLines {
		lineID := shared.NewID("jrl")
		if _, err := tx.Exec(ctx, `
			INSERT INTO journal_draft_line (
				id, draft_id, line_no, account_id, branch_id, party_id, department_id, project_id, debit, credit, memo
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10::numeric, $11)
		`, lineID, revDraft.ID, i+1, l.AccountID, l.BranchID, emptyToNil(l.PartyID), emptyToNil(l.DepartmentID), emptyToNil(l.ProjectID),
			shared.FormatMoney(l.Debit), shared.FormatMoney(l.Credit), emptyToNil(l.Memo)); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris jurnal pembalik.", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE journal_draft
		SET status = 'reversed', reversed_by_journal_id = $2, version = version + 1, updated_at = now()
		WHERE id = $1
	`, orig.ID, revDraft.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status jurnal asal.", err)
	}

	revDraft.Lines, err = loadJournalDraftLines(ctx, tx, revDraft.ID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "journal_reverse", "journal_draft", &orig.ID, &orig.BranchID, orig, revDraft, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit pembalikan jurnal.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembalikan jurnal.", err)
	}
	return &revDraft, nil
}

// --- Journal Templates (FIN-23) ---

func loadTemplateLines(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, templateID string) ([]JournalTemplateLine, error) {
	rows, err := q.Query(ctx, `
		SELECT tl.id, tl.template_id, tl.line_no, tl.account_id, a.code, a.name, tl.side, tl.memo
		FROM journal_template_line tl
		JOIN account a ON a.id = tl.account_id
		WHERE tl.template_id = $1
		ORDER BY tl.line_no ASC
	`, templateID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris template jurnal.", err)
	}
	defer rows.Close()
	out := []JournalTemplateLine{}
	for rows.Next() {
		var l JournalTemplateLine
		if err := rows.Scan(&l.ID, &l.TemplateID, &l.LineNo, &l.AccountID, &l.AccountCode, &l.AccountName, &l.Side, &l.Memo); err != nil {
			return nil, shared.Internal("Gagal memindai baris template jurnal.", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func validateTemplateLines(lines []JournalTemplateLineInput) error {
	if len(lines) < 2 {
		return shared.BadRequest("Template jurnal minimal harus memiliki 2 baris.")
	}
	for i, l := range lines {
		lineNo := i + 1
		if strings.TrimSpace(l.AccountID) == "" {
			return shared.BadRequest(fmt.Sprintf("Baris %d: akun wajib dipilih.", lineNo))
		}
		side := strings.TrimSpace(l.Side)
		if side != "debit" && side != "credit" {
			return shared.BadRequest(fmt.Sprintf("Baris %d: sisi harus debit atau credit.", lineNo))
		}
	}
	return nil
}

// ListJournalTemplates lists reusable journal templates (FIN-23).
func (s *Service) ListJournalTemplates(ctx context.Context, actor *auth.Actor, activeOnly bool) ([]JournalTemplate, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view"}, ""); err != nil {
		return nil, err
	}
	query := `SELECT id, code, name, memo, active, created_at, updated_at FROM journal_template`
	if activeOnly {
		query += ` WHERE active = true`
	}
	query += ` ORDER BY code ASC`

	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, shared.Internal("Gagal membaca template jurnal.", err)
	}
	defer rows.Close()

	out := []JournalTemplate{}
	for rows.Next() {
		var t JournalTemplate
		if err := rows.Scan(&t.ID, &t.Code, &t.Name, &t.Memo, &t.Active, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai template jurnal.", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca hasil template jurnal.", err)
	}
	for i := range out {
		lines, err := loadTemplateLines(ctx, s.pool, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Lines = lines
	}
	return out, nil
}

// CreateJournalTemplate creates a new reusable journal template (FIN-23).
func (s *Service) CreateJournalTemplate(ctx context.Context, actor *auth.Actor, in JournalTemplateInput, meta system.AuditMeta) (*JournalTemplate, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if in.Code == "" || in.Name == "" {
		return nil, shared.BadRequest("Kode dan nama template wajib diisi.")
	}
	if err := validateTemplateLines(in.Lines); err != nil {
		return nil, err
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

	id := shared.NewID("jtp")
	var t JournalTemplate
	err = tx.QueryRow(ctx, `
		INSERT INTO journal_template (id, code, name, memo, active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, code, name, memo, active, created_at, updated_at
	`, id, in.Code, in.Name, emptyToNil(in.Memo), active).Scan(&t.ID, &t.Code, &t.Name, &t.Memo, &t.Active, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, shared.Conflict("Kode template jurnal sudah ada.")
		}
		return nil, shared.Internal("Gagal membuat template jurnal.", err)
	}

	for i, l := range in.Lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO journal_template_line (id, template_id, line_no, account_id, side, memo)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, shared.NewID("jtl"), t.ID, i+1, strings.TrimSpace(l.AccountID), strings.TrimSpace(l.Side), emptyToNil(l.Memo)); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris template jurnal.", err)
		}
	}

	t.Lines, err = loadTemplateLines(ctx, tx, t.ID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "journal_template_create", "journal_template", &t.ID, nil, nil, t, "Buat template jurnal", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit template jurnal.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit template jurnal.", err)
	}
	return &t, nil
}

// UpdateJournalTemplate updates an existing journal template (FIN-23).
func (s *Service) UpdateJournalTemplate(ctx context.Context, actor *auth.Actor, id string, in JournalTemplateInput, meta system.AuditMeta) (*JournalTemplate, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prev JournalTemplate
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, memo, active, created_at, updated_at
		FROM journal_template WHERE id = $1 FOR UPDATE
	`, id).Scan(&prev.ID, &prev.Code, &prev.Name, &prev.Memo, &prev.Active, &prev.CreatedAt, &prev.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Template jurnal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci template jurnal.", err)
	}

	code := prev.Code
	if c := strings.ToUpper(strings.TrimSpace(in.Code)); c != "" {
		code = c
	}
	name := prev.Name
	if n := strings.TrimSpace(in.Name); n != "" {
		name = n
	}
	active := prev.Active
	if in.Active != nil {
		active = *in.Active
	}
	memo := prev.Memo
	if in.Memo != "" {
		memo = emptyToNil(in.Memo)
	}
	if len(in.Lines) > 0 {
		if err := validateTemplateLines(in.Lines); err != nil {
			return nil, err
		}
	}

	var updated JournalTemplate
	err = tx.QueryRow(ctx, `
		UPDATE journal_template
		SET code = $2, name = $3, memo = $4, active = $5, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, memo, active, created_at, updated_at
	`, id, code, name, memo, active).Scan(&updated.ID, &updated.Code, &updated.Name, &updated.Memo, &updated.Active, &updated.CreatedAt, &updated.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, shared.Conflict("Kode template jurnal sudah ada.")
		}
		return nil, shared.Internal("Gagal memperbarui template jurnal.", err)
	}

	if len(in.Lines) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM journal_template_line WHERE template_id = $1`, id); err != nil {
			return nil, shared.Internal("Gagal menghapus baris lama template jurnal.", err)
		}
		for i, l := range in.Lines {
			if _, err := tx.Exec(ctx, `
				INSERT INTO journal_template_line (id, template_id, line_no, account_id, side, memo)
				VALUES ($1, $2, $3, $4, $5, $6)
			`, shared.NewID("jtl"), id, i+1, strings.TrimSpace(l.AccountID), strings.TrimSpace(l.Side), emptyToNil(l.Memo)); err != nil {
				return nil, shared.Internal("Gagal menyimpan baris baru template jurnal.", err)
			}
		}
	}

	updated.Lines, err = loadTemplateLines(ctx, tx, updated.ID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "journal_template_update", "journal_template", &updated.ID, nil, prev, updated, "Ubah template jurnal", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit perubahan template jurnal.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan template jurnal.", err)
	}
	return &updated, nil
}

// CreateDraftFromTemplate instantiates a new manual journal draft from a template with optional amounts (FIN-23).
func (s *Service) CreateDraftFromTemplate(ctx context.Context, actor *auth.Actor, templateID, branchID, postingDate string, amounts []string, meta system.AuditMeta) (*JournalDraft, error) {
	branchID = strings.TrimSpace(branchID)
	if err := auth.Authorize(actor, "accounting:create", branchID); err != nil {
		return nil, err
	}
	if branchID == "" {
		return nil, shared.BadRequest("Cabang wajib dipilih.")
	}
	postingDate = strings.TrimSpace(postingDate)
	if postingDate == "" {
		postingDate = shared.TodayDate(shared.DefaultTimezone)
	}

	var t JournalTemplate
	err := s.pool.QueryRow(ctx, `
		SELECT id, code, name, memo, active, created_at, updated_at
		FROM journal_template WHERE id = $1
	`, templateID).Scan(&t.ID, &t.Code, &t.Name, &t.Memo, &t.Active, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Template jurnal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca template jurnal.", err)
	}
	if !t.Active {
		return nil, shared.Conflict("Template jurnal tidak aktif.")
	}
	tLines, err := loadTemplateLines(ctx, s.pool, t.ID)
	if err != nil {
		return nil, err
	}
	if len(tLines) == 0 {
		return nil, shared.BadRequest("Template jurnal tidak memiliki baris.")
	}

	payloads := make([]JournalLinePayload, 0, len(tLines))
	for i, tl := range tLines {
		amt := decimal.NewFromInt(1)
		if i < len(amounts) && strings.TrimSpace(amounts[i]) != "" {
			parsed, err := shared.ParseMoney(amounts[i])
			if err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: %s", i+1, err.Error()))
			}
			if !parsed.IsPositive() {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: nominal harus lebih dari 0.", i+1))
			}
			amt = parsed
		}
		p := JournalLinePayload{
			AccountID: tl.AccountID,
			BranchID:  branchID,
			Memo:      derefStr(tl.Memo),
		}
		if tl.Side == "debit" {
			p.Debit = shared.FormatMoney(amt)
			p.Credit = "0.00"
		} else {
			p.Debit = "0.00"
			p.Credit = shared.FormatMoney(amt)
		}
		payloads = append(payloads, p)
	}

	memo := derefStr(t.Memo)
	if memo == "" {
		memo = t.Name
	}
	return s.CreateJournalDraft(ctx, actor, JournalDraftInput{
		BranchID:    branchID,
		DocDate:     postingDate,
		PostingDate: postingDate,
		Memo:        memo,
		Lines:       payloads,
	}, meta)
}
