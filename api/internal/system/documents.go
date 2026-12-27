package system

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

type DocRecord struct {
	ID            string           `json:"id"`
	DocType       string           `json:"docType"`
	Number        *string          `json:"number"`
	BranchID      string           `json:"branchId"`
	DocDate       string           `json:"docDate"`
	PostingDate   string           `json:"postingDate"`
	PeriodID      *string          `json:"periodId"`
	Status        string           `json:"status"`
	Version       int              `json:"version"`
	Currency      string           `json:"currency"`
	ExchangeRate  string           `json:"exchangeRate"`
	TotalAmount   string           `json:"totalAmount"`
	Notes         *string          `json:"notes"`
	CancelReason  *string          `json:"cancelReason"`
	AmendedFromID *string          `json:"amendedFromId"`
	CreatedBy     string           `json:"createdBy"`
	ApprovedBy    *string          `json:"approvedBy"`
	ApprovedAt    *time.Time       `json:"approvedAt"`
	PostedBy      *string          `json:"postedBy"`
	PostedAt      *time.Time       `json:"postedAt"`
	CancelledBy   *string          `json:"cancelledBy"`
	CancelledAt   *time.Time       `json:"cancelledAt"`
	CreatedAt     time.Time        `json:"createdAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
	LedgerEvents  []DocLedgerEvent `json:"ledgerEvents,omitempty"`
}

type DocLedgerEvent struct {
	ID          string    `json:"id"`
	DocID       string    `json:"docId"`
	DocType     string    `json:"docType"`
	BranchID    string    `json:"branchId"`
	PostingDate string    `json:"postingDate"`
	PeriodID    string    `json:"periodId"`
	Purpose     string    `json:"purpose"`
	Debit       string    `json:"debit"`
	Credit      string    `json:"credit"`
	ReversesID  *string   `json:"reversesId"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
}

const docSelectCols = `
	id, doc_type, number, branch_id, doc_date::text, posting_date::text, period_id,
	status, version, currency, exchange_rate::text, total_amount::text, notes, cancel_reason,
	amended_from_id, created_by, approved_by, approved_at, posted_by, posted_at,
	cancelled_by, cancelled_at, created_at, updated_at
`

func scanDoc(row pgx.Row) (DocRecord, error) {
	var d DocRecord
	err := row.Scan(
		&d.ID, &d.DocType, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate, &d.PeriodID,
		&d.Status, &d.Version, &d.Currency, &d.ExchangeRate, &d.TotalAmount, &d.Notes, &d.CancelReason,
		&d.AmendedFromID, &d.CreatedBy, &d.ApprovedBy, &d.ApprovedAt, &d.PostedBy, &d.PostedAt,
		&d.CancelledBy, &d.CancelledAt, &d.CreatedAt, &d.UpdatedAt,
	)
	return d, err
}

type DocFilter struct {
	BranchID string
	Status   string
	DocType  string
	Query    string
	Limit    int
	Offset   int
}

func (s *Service) ListDocuments(ctx context.Context, actor *auth.Actor, f DocFilter) ([]DocRecord, int, error) {
	if err := auth.Authorize(actor, "documents:view", f.BranchID); err != nil {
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
	where := `WHERE branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.Status != "" {
		where += fmt.Sprintf(" AND status = $%d", idx)
		args = append(args, f.Status)
		idx++
	}
	if f.DocType != "" {
		where += fmt.Sprintf(" AND doc_type = $%d", idx)
		args = append(args, f.DocType)
		idx++
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where += fmt.Sprintf(" AND (COALESCE(number,'') ILIKE $%d OR COALESCE(notes,'') ILIKE $%d)", idx, idx)
		args = append(args, "%"+q+"%")
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM doc_record "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung dokumen.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM doc_record %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d", docSelectCols, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar dokumen.", err)
	}
	defer rows.Close()
	out := []DocRecord{}
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, nil
}

func (s *Service) GetDocumentByID(ctx context.Context, actor *auth.Actor, docID string) (*DocRecord, error) {
	if err := auth.Authorize(actor, "documents:view", ""); err != nil {
		return nil, err
	}
	d, err := scanDoc(s.pool.QueryRow(ctx, "SELECT "+docSelectCols+" FROM doc_record WHERE id = $1", docID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "documents:view", d.BranchID); err != nil {
		return nil, err
	}
	evRows, err := s.pool.Query(ctx, `
		SELECT id, doc_id, doc_type, branch_id, posting_date::text, period_id, purpose, debit::text, credit::text, reverses_id, created_by, created_at
		FROM doc_ledger_event
		WHERE doc_id = $1
		ORDER BY created_at ASC
	`, docID)
	if err == nil {
		defer evRows.Close()
		d.LedgerEvents = []DocLedgerEvent{}
		for evRows.Next() {
			var ev DocLedgerEvent
			if err := evRows.Scan(&ev.ID, &ev.DocID, &ev.DocType, &ev.BranchID, &ev.PostingDate, &ev.PeriodID, &ev.Purpose, &ev.Debit, &ev.Credit, &ev.ReversesID, &ev.CreatedBy, &ev.CreatedAt); err == nil {
				d.LedgerEvents = append(d.LedgerEvents, ev)
			}
		}
	}
	return &d, nil
}

type CreateDocInput struct {
	DocType     string  `json:"docType"`
	BranchID    string  `json:"branchId"`
	DocDate     string  `json:"docDate"`
	PostingDate string  `json:"postingDate"`
	TotalAmount string  `json:"totalAmount"`
	Notes       *string `json:"notes"`
}

func (s *Service) CreateDraftDocument(ctx context.Context, actor *auth.Actor, in CreateDocInput, meta AuditMeta) (*DocRecord, error) {
	if err := auth.Authorize(actor, "documents:create", in.BranchID); err != nil {
		return nil, err
	}
	in.DocType = strings.ToUpper(strings.TrimSpace(in.DocType))
	if in.DocType == "" {
		in.DocType = "DOC_TEST"
	}
	in.DocDate = strings.TrimSpace(in.DocDate)
	if in.DocDate == "" {
		in.DocDate = shared.TodayDate(shared.DefaultTimezone)
	}
	in.PostingDate = strings.TrimSpace(in.PostingDate)
	if in.PostingDate == "" {
		in.PostingDate = in.DocDate
	}
	amt, err := shared.ParseMoney(in.TotalAmount)
	if err != nil {
		return nil, err
	}
	if amt.IsNegative() {
		return nil, shared.BadRequest("Nilai dokumen tidak boleh negatif.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("doc")
	d, err := scanDoc(tx.QueryRow(ctx, `
		INSERT INTO doc_record (id, doc_type, branch_id, doc_date, posting_date, status, version, currency, exchange_rate, total_amount, notes, created_by)
		VALUES ($1, $2, $3, $4::date, $5::date, 'draft', 1, 'IDR', 1.00000000, $6::numeric, $7, $8)
		RETURNING `+docSelectCols, id, in.DocType, in.BranchID, in.DocDate, in.PostingDate, shared.FormatMoney(amt), in.Notes, actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal membuat draft dokumen.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "doc_create", "doc_record", &d.ID, &d.BranchID, nil, d, "Buat draft dokumen", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit draft dokumen.", err)
	}
	return &d, nil
}

type UpdateDocInput struct {
	Version     int     `json:"version"`
	DocDate     string  `json:"docDate"`
	PostingDate string  `json:"postingDate"`
	TotalAmount string  `json:"totalAmount"`
	Notes       *string `json:"notes"`
}

func (s *Service) UpdateDraftDocument(ctx context.Context, actor *auth.Actor, docID string, in UpdateDocInput, meta AuditMeta) (*DocRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanDoc(tx.QueryRow(ctx, "SELECT "+docSelectCols+" FROM doc_record WHERE id = $1 FOR UPDATE", docID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "documents:create", prev.BranchID); err != nil {
		return nil, err
	}
	if in.Version <= 0 || prev.Version != in.Version {
		return nil, shared.Conflict("Dokumen telah diubah pengguna lain. Muat ulang dan coba lagi.")
	}
	if prev.Status == "posted" || prev.Status == "cancelled" {
		return nil, shared.Conflict("Hanya dokumen draft/pending/approved yang bisa diubah.")
	}

	docDate := prev.DocDate
	if strings.TrimSpace(in.DocDate) != "" {
		docDate = strings.TrimSpace(in.DocDate)
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	totalStr := prev.TotalAmount
	if strings.TrimSpace(in.TotalAmount) != "" {
		amt, err := shared.ParseMoney(in.TotalAmount)
		if err != nil {
			return nil, err
		}
		if amt.IsNegative() {
			return nil, shared.BadRequest("Nilai dokumen tidak boleh negatif.")
		}
		totalStr = shared.FormatMoney(amt)
	}

	notes := prev.Notes
	if in.Notes != nil {
		notes = in.Notes
	}

	// PRD §4.1: editing pending_approval or approved resets back to draft and clears approval.
	updated, err := scanDoc(tx.QueryRow(ctx, `
		UPDATE doc_record
		SET doc_date = $2::date, posting_date = $3::date, total_amount = $4::numeric, notes = $5,
		    status = 'draft', approved_by = NULL, approved_at = NULL,
		    version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+docSelectCols, docID, docDate, postingDate, totalStr, notes))
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui dokumen.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "doc_update", "doc_record", &updated.ID, &updated.BranchID, prev, updated, "Ubah draft dokumen", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan dokumen.", err)
	}
	return &updated, nil
}

func (s *Service) SubmitDocument(ctx context.Context, actor *auth.Actor, docID string, version int, meta AuditMeta) (*DocRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanDoc(tx.QueryRow(ctx, "SELECT "+docSelectCols+" FROM doc_record WHERE id = $1 FOR UPDATE", docID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "documents:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang bisa diajukan persetujuan.")
	}
	updated, err := scanDoc(tx.QueryRow(ctx, `
		UPDATE doc_record SET status = 'pending_approval', version = version + 1, updated_at = now()
		WHERE id = $1 RETURNING `+docSelectCols, docID))
	if err != nil {
		return nil, shared.Internal("Gagal mengajukan dokumen.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "doc_submit", "doc_record", &updated.ID, &updated.BranchID, prev, updated, "Ajukan persetujuan", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pengajuan.", err)
	}
	return &updated, nil
}

func (s *Service) ApproveDocument(ctx context.Context, actor *auth.Actor, docID string, version int, meta AuditMeta) (*DocRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanDoc(tx.QueryRow(ctx, "SELECT "+docSelectCols+" FROM doc_record WHERE id = $1 FOR UPDATE", docID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "documents:approve", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "pending_approval" {
		return nil, shared.Conflict("Hanya dokumen pending_approval yang bisa disetujui.")
	}
	// SoD (PRD §2, AC-10): creator cannot approve their own document.
	if prev.CreatedBy == actor.ID {
		return nil, shared.Forbidden("Pembuat dokumen tidak boleh menyetujui dokumennya sendiri (pemisahan tugas).")
	}
	updated, err := scanDoc(tx.QueryRow(ctx, `
		UPDATE doc_record SET status = 'approved', approved_by = $2, approved_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1 RETURNING `+docSelectCols, docID, actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal menyetujui dokumen.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "doc_approve", "doc_record", &updated.ID, &updated.BranchID, prev, updated, "Setujui dokumen", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit persetujuan.", err)
	}
	return &updated, nil
}

func (s *Service) RejectDocument(ctx context.Context, actor *auth.Actor, docID string, version int, reason string, meta AuditMeta) (*DocRecord, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan penolakan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanDoc(tx.QueryRow(ctx, "SELECT "+docSelectCols+" FROM doc_record WHERE id = $1 FOR UPDATE", docID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "documents:approve", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "pending_approval" {
		return nil, shared.Conflict("Hanya dokumen pending_approval yang bisa ditolak.")
	}
	updated, err := scanDoc(tx.QueryRow(ctx, `
		UPDATE doc_record SET status = 'draft', approved_by = NULL, approved_at = NULL, version = version + 1, updated_at = now()
		WHERE id = $1 RETURNING `+docSelectCols, docID))
	if err != nil {
		return nil, shared.Internal("Gagal menolak dokumen.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "doc_reject", "doc_record", &updated.ID, &updated.BranchID, prev, updated, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penolakan.", err)
	}
	return &updated, nil
}

func hashRequest(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])
}

// claimIdempotencyTx atomically claims an idempotency key inside the current transaction.
// It MUST be called BEFORE locking doc_record to avoid deadlocks.
// When a conflict occurs, SELECT ... FOR UPDATE blocks until the winning transaction commits or rolls back.
func claimIdempotencyTx(ctx context.Context, tx pgx.Tx, key, scope, actorID, reqHash string) (cached []byte, claimed bool, err error) {
	for attempt := 0; attempt < 2; attempt++ {
		tag, err := tx.Exec(ctx, `
			INSERT INTO idempotency_key (key, scope, actor_id, request_hash, status, expires_at)
			VALUES ($1, $2, $3, $4, 'processing', now() + interval '24 hours')
			ON CONFLICT (key) DO NOTHING
		`, key, scope, actorID, reqHash)
		if err != nil {
			return nil, false, shared.Internal("Gagal mengklaim idempotency key.", err)
		}
		if tag.RowsAffected() == 1 {
			return nil, true, nil
		}

		var existingScope, existingActorID, existingHash, existingStatus string
		var existingBody []byte
		err = tx.QueryRow(ctx, `
			SELECT scope, COALESCE(actor_id, ''), request_hash, status, response_body
			FROM idempotency_key
			WHERE key = $1
			FOR UPDATE
		`, key).Scan(&existingScope, &existingActorID, &existingHash, &existingStatus, &existingBody)
		if errors.Is(err, pgx.ErrNoRows) {
			// Winning concurrent transaction rolled back; retry insert once.
			continue
		}
		if err != nil {
			return nil, false, shared.Internal("Gagal memeriksa idempotency key.", err)
		}
		if existingScope != scope || existingActorID != actorID || existingHash != reqHash {
			return nil, false, shared.Conflict("Idempotency-Key sudah digunakan untuk permintaan atau pengguna berbeda.")
		}
		if existingStatus == "completed" {
			return existingBody, false, nil
		}
		return nil, false, shared.Conflict("Permintaan dengan Idempotency-Key ini sedang diproses.")
	}
	return nil, false, shared.Conflict("Gagal mengklaim Idempotency-Key karena konflik bersamaan. Silakan coba lagi.")
}

func completeIdempotencyTx(ctx context.Context, tx pgx.Tx, key string, responseCode int, body []byte) error {
	if _, err := tx.Exec(ctx, `
		UPDATE idempotency_key
		SET status = 'completed', response_code = $2, response_body = $3
		WHERE key = $1
	`, key, responseCode, body); err != nil {
		return shared.Internal("Gagal menyimpan hasil idempotency key.", err)
	}
	return nil
}

func (s *Service) PostDocument(ctx context.Context, actor *auth.Actor, docID string, version int, idempotencyKey string, meta AuditMeta) (*DocRecord, error) {
	// 1. Check permission and document branch access BEFORE touching/returning any idempotency cache (REV-A3).
	if err := auth.Authorize(actor, "documents:post", ""); err != nil {
		return nil, err
	}
	var docBranchID string
	if err := s.pool.QueryRow(ctx, "SELECT branch_id FROM doc_record WHERE id = $1", docID).Scan(&docBranchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "documents:post", docBranchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 2. Atomically claim idempotency key BEFORE locking doc_record (PRD §8.2, AC-09, REV-A4).
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("post", docID, fmt.Sprintf("%d", version))
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "doc_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached DocRecord
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			if cached.BranchID != "" {
				if err := auth.Authorize(actor, "documents:post", cached.BranchID); err != nil {
					return nil, err
				}
			}
			return &cached, nil
		}
	}

	// 3. Lock document & check branch, status + version.
	prev, err := scanDoc(tx.QueryRow(ctx, "SELECT "+docSelectCols+" FROM doc_record WHERE id = $1 FOR UPDATE", docID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}

	// 4. Re-check permission & branch & open period.
	if err := auth.Authorize(actor, "documents:post", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" && prev.Status != "approved" {
		return nil, shared.Conflict("Dokumen tidak dapat diposting dari status " + prev.Status + ".")
	}
	periodID, err := RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}

	// 5. Write ledger event (INV-T08).
	evID := shared.NewID("dle")
	if _, err := tx.Exec(ctx, `
		INSERT INTO doc_ledger_event (id, doc_id, doc_type, branch_id, posting_date, period_id, purpose, debit, credit, created_by)
		VALUES ($1, $2, $3, $4, $5::date, $6, 'post', $7::numeric, $7::numeric, $8)
	`, evID, prev.ID, prev.DocType, prev.BranchID, prev.PostingDate, periodID, prev.TotalAmount, actor.ID); err != nil {
		return nil, shared.Internal("Gagal menulis ledger dokumen.", err)
	}

	// 6. Allocate official document number last inside tx (BR-10).
	number, err := NextDocNumberTx(ctx, tx, prev.DocType, prev.BranchID, prev.PostingDate)
	if err != nil {
		return nil, err
	}

	updated, err := scanDoc(tx.QueryRow(ctx, `
		UPDATE doc_record
		SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(),
		    version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+docSelectCols, docID, number, periodID, actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui status posting.", err)
	}

	// 7. Audit log.
	if err := WriteAuditTx(ctx, tx, actor, "doc_post", "doc_record", &updated.ID, &updated.BranchID, prev, updated, "Posting dokumen", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit posting.", err)
	}

	// 8. Complete idempotency record in the same transaction.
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
		return nil, shared.Internal("Gagal commit posting dokumen.", err)
	}
	return &updated, nil
}

func (s *Service) CancelDocument(ctx context.Context, actor *auth.Actor, docID string, version int, reason, idempotencyKey string, meta AuditMeta) (*DocRecord, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	// 1. Check permission and document branch access BEFORE touching/returning any idempotency cache (REV-A3).
	if err := auth.Authorize(actor, "documents:cancel", ""); err != nil {
		return nil, err
	}
	var docBranchID string
	if err := s.pool.QueryRow(ctx, "SELECT branch_id FROM doc_record WHERE id = $1", docID).Scan(&docBranchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "documents:cancel", docBranchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 2. Atomically claim idempotency key BEFORE locking doc_record (REV-A4).
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("cancel", docID, fmt.Sprintf("%d", version), reason)
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "doc_cancel", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached DocRecord
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			if cached.BranchID != "" {
				if err := auth.Authorize(actor, "documents:cancel", cached.BranchID); err != nil {
					return nil, err
				}
			}
			return &cached, nil
		}
	}

	prev, err := scanDoc(tx.QueryRow(ctx, "SELECT "+docSelectCols+" FROM doc_record WHERE id = $1 FOR UPDATE", docID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "documents:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "posted" {
		return nil, shared.Conflict("Hanya dokumen posted yang bisa dibatalkan.")
	}
	periodID, err := RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}

	var origEventID string
	err = tx.QueryRow(ctx, `SELECT id FROM doc_ledger_event WHERE doc_id = $1 AND purpose = 'post'`, prev.ID).Scan(&origEventID)
	if err != nil {
		return nil, shared.Internal("Event ledger asli tidak ditemukan.", err)
	}
	revID := shared.NewID("dle")
	if _, err := tx.Exec(ctx, `
		INSERT INTO doc_ledger_event (id, doc_id, doc_type, branch_id, posting_date, period_id, purpose, debit, credit, reverses_id, created_by)
		VALUES ($1, $2, $3, $4, $5::date, $6, 'reverse', $7::numeric, $7::numeric, $8, $9)
	`, revID, prev.ID, prev.DocType, prev.BranchID, prev.PostingDate, periodID, prev.TotalAmount, origEventID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal menulis pembalik ledger.", err)
	}

	updated, err := scanDoc(tx.QueryRow(ctx, `
		UPDATE doc_record
		SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(),
		    version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+docSelectCols, docID, reason, actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal membatalkan dokumen.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "doc_cancel", "doc_record", &updated.ID, &updated.BranchID, prev, updated, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit pembatalan.", err)
	}
	if idempotencyKey != "" {
		respBytes, err := json.Marshal(updated)
		if err != nil {
			return nil, shared.Internal("Gagal serialisasi respons pembatalan.", err)
		}
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, respBytes); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan dokumen.", err)
	}
	return &updated, nil
}

func (s *Service) AmendDocument(ctx context.Context, actor *auth.Actor, docID string, meta AuditMeta) (*DocRecord, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	orig, err := scanDoc(tx.QueryRow(ctx, "SELECT "+docSelectCols+" FROM doc_record WHERE id = $1", docID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen asal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen asal.", err)
	}
	if err := auth.Authorize(actor, "documents:create", orig.BranchID); err != nil {
		return nil, err
	}
	if orig.Status != "cancelled" {
		return nil, shared.Conflict("Amend hanya dapat dibuat dari dokumen yang sudah dibatalkan.")
	}
	newID := shared.NewID("doc")
	amended, err := scanDoc(tx.QueryRow(ctx, `
		INSERT INTO doc_record (id, doc_type, branch_id, doc_date, posting_date, status, version, currency, exchange_rate, total_amount, notes, amended_from_id, created_by)
		VALUES ($1, $2, $3, $4::date, $5::date, 'draft', 1, $6, $7::numeric, $8::numeric, $9, $10, $11)
		RETURNING `+docSelectCols, newID, orig.DocType, orig.BranchID, orig.DocDate, orig.PostingDate, orig.Currency, orig.ExchangeRate, orig.TotalAmount, orig.Notes, orig.ID, actor.ID))
	if err != nil {
		return nil, shared.Internal("Gagal membuat amend dokumen.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "doc_amend", "doc_record", &amended.ID, &amended.BranchID, orig, amended, "Amend dari dokumen batal", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit amend.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit amend dokumen.", err)
	}
	return &amended, nil
}
