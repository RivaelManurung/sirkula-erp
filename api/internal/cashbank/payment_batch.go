package cashbank

import (
	"context"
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

// PaymentBatchItem represents a vendor bill included in a payment batch (FIN-26).
type PaymentBatchItem struct {
	ID                 string  `json:"id"`
	BatchID            string  `json:"batchId"`
	BillID             string  `json:"billId"`
	BillNumber         *string `json:"billNumber,omitempty"`
	VendorID           string  `json:"vendorId"`
	VendorName         string  `json:"vendorName,omitempty"`
	Amount             string  `json:"amount"`
	GeneratedPaymentID *string `json:"generatedPaymentId"`
}

// PaymentBatch represents a supplier payment batch header (FIN-26).
type PaymentBatch struct {
	ID              string             `json:"id"`
	Number          *string            `json:"number"`
	BranchID        string             `json:"branchId"`
	BranchCode      string             `json:"branchCode,omitempty"`
	BankAccountID   string             `json:"bankAccountId"`
	BankAccountName string             `json:"bankAccountName,omitempty"`
	PaymentDate     string             `json:"paymentDate"`
	TotalAmount     string             `json:"totalAmount"`
	Status          string             `json:"status"`
	Version         int                `json:"version"`
	Notes           *string            `json:"notes"`
	RejectReason    *string            `json:"rejectReason"`
	CancelReason    *string            `json:"cancelReason"`
	CreatedBy       string             `json:"createdBy"`
	ApprovedBy      *string            `json:"approvedBy"`
	ApprovedAt      *time.Time         `json:"approvedAt"`
	GeneratedBy     *string            `json:"generatedBy"`
	GeneratedAt     *time.Time         `json:"generatedAt"`
	CancelledBy     *string            `json:"cancelledBy"`
	CancelledAt     *time.Time         `json:"cancelledAt"`
	CreatedAt       time.Time          `json:"createdAt"`
	UpdatedAt       time.Time          `json:"updatedAt"`
	Items           []PaymentBatchItem `json:"items"`
}

// PaymentBatchItemInput is an item submitted when creating/updating a payment batch.
type PaymentBatchItemInput struct {
	BillID   string `json:"billId"`
	VendorID string `json:"vendorId"`
	Amount   string `json:"amount"`
}

// PaymentBatchInput creates or updates a payment batch.
type PaymentBatchInput struct {
	Version       int                     `json:"version"`
	BranchID      string                  `json:"branchId"`
	BankAccountID string                  `json:"bankAccountId"`
	PaymentDate   string                  `json:"paymentDate"`
	Notes         string                  `json:"notes"`
	Items         []PaymentBatchItemInput `json:"items"`
}

// PaymentBatchFilter filters payment batch listings.
type PaymentBatchFilter struct {
	BranchID string
	Status   string
	Limit    int
	Offset   int
}

func validatePaymentBatchInput(in PaymentBatchInput) (decimal.Decimal, []parsedBatchItem, error) {
	if strings.TrimSpace(in.BranchID) == "" || strings.TrimSpace(in.BankAccountID) == "" || strings.TrimSpace(in.PaymentDate) == "" {
		return decimal.Zero, nil, shared.BadRequest("Cabang, rekening bank, dan tanggal pembayaran wajib diisi.")
	}
	if len(in.Items) == 0 {
		return decimal.Zero, nil, shared.BadRequest("Minimal 1 tagihan pemasok wajib dipilih.")
	}
	seen := make(map[string]bool, len(in.Items))
	total := decimal.Zero
	items := make([]parsedBatchItem, 0, len(in.Items))
	for i, it := range in.Items {
		billID := strings.TrimSpace(it.BillID)
		vendorID := strings.TrimSpace(it.VendorID)
		if billID == "" || vendorID == "" {
			return decimal.Zero, nil, shared.BadRequest(fmt.Sprintf("Baris %d: tagihan dan pemasok wajib diisi.", i+1))
		}
		if seen[billID] {
			return decimal.Zero, nil, shared.BadRequest(fmt.Sprintf("Baris %d: tagihan %s duplikat dalam batch.", i+1, billID))
		}
		seen[billID] = true
		amt, err := shared.ParseMoney(it.Amount)
		if err != nil {
			return decimal.Zero, nil, err
		}
		if !amt.IsPositive() {
			return decimal.Zero, nil, shared.BadRequest(fmt.Sprintf("Baris %d: nominal harus lebih dari 0.", i+1))
		}
		total = total.Add(amt)
		items = append(items, parsedBatchItem{
			billID:   billID,
			vendorID: vendorID,
			amount:   amt,
		})
	}
	return total, items, nil
}

type parsedBatchItem struct {
	billID   string
	vendorID string
	amount   decimal.Decimal
}

// ListPaymentBatches lists payment batches within actor's accessible branches.
func (s *Service) ListPaymentBatches(ctx context.Context, actor *auth.Actor, f PaymentBatchFilter) ([]PaymentBatch, int, error) {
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
	where := `WHERE pb.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND pb.branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.Status != "" {
		where += fmt.Sprintf(" AND pb.status = $%d", idx)
		args = append(args, f.Status)
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM payment_batch pb "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung batch pembayaran.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT pb.id, pb.number, pb.branch_id, b.code, pb.bank_account_id, ba.name,
		       pb.payment_date::text, pb.total_amount::text, pb.status, pb.version,
		       pb.notes, pb.reject_reason, pb.cancel_reason, pb.created_by,
		       pb.approved_by, pb.approved_at, pb.generated_by, pb.generated_at,
		       pb.cancelled_by, pb.cancelled_at, pb.created_at, pb.updated_at
		FROM payment_batch pb
		JOIN branch b ON b.id = pb.branch_id
		JOIN bank_account ba ON ba.id = pb.bank_account_id
		%s
		ORDER BY pb.payment_date DESC, pb.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar batch pembayaran.", err)
	}
	defer rows.Close()

	out := []PaymentBatch{}
	for rows.Next() {
		var pb PaymentBatch
		if err := rows.Scan(
			&pb.ID, &pb.Number, &pb.BranchID, &pb.BranchCode, &pb.BankAccountID, &pb.BankAccountName,
			&pb.PaymentDate, &pb.TotalAmount, &pb.Status, &pb.Version,
			&pb.Notes, &pb.RejectReason, &pb.CancelReason, &pb.CreatedBy,
			&pb.ApprovedBy, &pb.ApprovedAt, &pb.GeneratedBy, &pb.GeneratedAt,
			&pb.CancelledBy, &pb.CancelledAt, &pb.CreatedAt, &pb.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai batch pembayaran.", err)
		}
		pb.Items = []PaymentBatchItem{}
		out = append(out, pb)
	}
	return out, total, rows.Err()
}

// GetPaymentBatch fetches a payment batch with all items.
func (s *Service) GetPaymentBatch(ctx context.Context, actor *auth.Actor, id string) (*PaymentBatch, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:view", "accounting:view"}, ""); err != nil {
		return nil, err
	}
	var pb PaymentBatch
	err := s.pool.QueryRow(ctx, `
		SELECT pb.id, pb.number, pb.branch_id, b.code, pb.bank_account_id, ba.name,
		       pb.payment_date::text, pb.total_amount::text, pb.status, pb.version,
		       pb.notes, pb.reject_reason, pb.cancel_reason, pb.created_by,
		       pb.approved_by, pb.approved_at, pb.generated_by, pb.generated_at,
		       pb.cancelled_by, pb.cancelled_at, pb.created_at, pb.updated_at
		FROM payment_batch pb
		JOIN branch b ON b.id = pb.branch_id
		JOIN bank_account ba ON ba.id = pb.bank_account_id
		WHERE pb.id = $1
	`, id).Scan(
		&pb.ID, &pb.Number, &pb.BranchID, &pb.BranchCode, &pb.BankAccountID, &pb.BankAccountName,
		&pb.PaymentDate, &pb.TotalAmount, &pb.Status, &pb.Version,
		&pb.Notes, &pb.RejectReason, &pb.CancelReason, &pb.CreatedBy,
		&pb.ApprovedBy, &pb.ApprovedAt, &pb.GeneratedBy, &pb.GeneratedAt,
		&pb.CancelledBy, &pb.CancelledAt, &pb.CreatedAt, &pb.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Batch pembayaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca batch pembayaran.", err)
	}
	if err := requireBranchAccess(actor, pb.BranchID); err != nil {
		return nil, err
	}

	itemRows, err := s.pool.Query(ctx, `
		SELECT i.id, i.batch_id, i.bill_id, vb.number, i.vendor_id, p.name, i.amount::text, i.generated_payment_id
		FROM payment_batch_item i
		JOIN vendor_bill vb ON vb.id = i.bill_id
		JOIN party p ON p.id = i.vendor_id
		WHERE i.batch_id = $1
		ORDER BY i.id ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris batch pembayaran.", err)
	}
	defer itemRows.Close()

	pb.Items = []PaymentBatchItem{}
	for itemRows.Next() {
		var it PaymentBatchItem
		if err := itemRows.Scan(&it.ID, &it.BatchID, &it.BillID, &it.BillNumber, &it.VendorID, &it.VendorName, &it.Amount, &it.GeneratedPaymentID); err != nil {
			return nil, shared.Internal("Gagal memindai baris batch pembayaran.", err)
		}
		pb.Items = append(pb.Items, it)
	}
	return &pb, itemRows.Err()
}

// CreatePaymentBatch creates a new draft payment batch.
func (s *Service) CreatePaymentBatch(ctx context.Context, actor *auth.Actor, in PaymentBatchInput, meta system.AuditMeta) (*PaymentBatch, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	total, items, err := validatePaymentBatchInput(in)
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("pbt")
	_, err = tx.Exec(ctx, `
		INSERT INTO payment_batch (
			id, branch_id, bank_account_id, payment_date, total_amount,
			status, version, notes, created_by
		) VALUES (
			$1, $2, $3, $4::date, $5::numeric,
			'draft', 1, $6, $7
		)
	`, id, strings.TrimSpace(in.BranchID), strings.TrimSpace(in.BankAccountID), strings.TrimSpace(in.PaymentDate), shared.FormatMoney(total), emptyToNil(in.Notes), actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membuat batch pembayaran.", err)
	}
	for _, it := range items {
		_, err = tx.Exec(ctx, `
			INSERT INTO payment_batch_item (id, batch_id, bill_id, vendor_id, amount)
			VALUES ($1, $2, $3, $4, $5::numeric)
		`, shared.NewID("pbi"), id, it.billID, it.vendorID, shared.FormatMoney(it.amount))
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris batch pembayaran.", err)
		}
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "payment_batch_create", "payment_batch", &id, &in.BranchID, nil, in, "Buat batch pembayaran", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit batch pembayaran.", err)
	}
	return s.GetPaymentBatch(ctx, actor, id)
}

// UpdatePaymentBatch updates a draft payment batch with optimistic locking.
func (s *Service) UpdatePaymentBatch(ctx context.Context, actor *auth.Actor, id string, in PaymentBatchInput, meta system.AuditMeta) (*PaymentBatch, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	total, items, err := validatePaymentBatchInput(in)
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM payment_batch WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Batch pembayaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci batch pembayaran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya batch pembayaran berstatus draft yang dapat diubah.")
	}
	if in.Version > 0 && in.Version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	_, err = tx.Exec(ctx, `
		UPDATE payment_batch
		SET bank_account_id = $2, payment_date = $3::date, total_amount = $4::numeric,
		    notes = $5, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, strings.TrimSpace(in.BankAccountID), strings.TrimSpace(in.PaymentDate), shared.FormatMoney(total), emptyToNil(in.Notes))
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui batch pembayaran.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM payment_batch_item WHERE batch_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama batch.", err)
	}
	for _, it := range items {
		_, err = tx.Exec(ctx, `
			INSERT INTO payment_batch_item (id, batch_id, bill_id, vendor_id, amount)
			VALUES ($1, $2, $3, $4, $5::numeric)
		`, shared.NewID("pbi"), id, it.billID, it.vendorID, shared.FormatMoney(it.amount))
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris batch pembayaran.", err)
		}
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "payment_batch_update", "payment_batch", &id, &branchID, nil, in, "Perbarui batch pembayaran", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan batch.", err)
	}
	return s.GetPaymentBatch(ctx, actor, id)
}

// SubmitPaymentBatch transitions a draft payment batch to pending_approval.
func (s *Service) SubmitPaymentBatch(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*PaymentBatch, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:create", "invoices_payments:post"}, ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID, payDate string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, payment_date::text, version FROM payment_batch WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &payDate, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Batch pembayaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci batch pembayaran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya batch berstatus draft yang dapat diajukan.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	num, err := accounting.NextDocNumberTx(ctx, tx, "PBT", branchID, payDate, "PBT")
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE payment_batch
		SET number = COALESCE(number, $2), status = 'pending_approval', version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, num); err != nil {
		return nil, shared.Internal("Gagal mengajukan batch pembayaran.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "payment_batch_submit", "payment_batch", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "pending_approval"}, "Ajukan batch pembayaran", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pengajuan batch.", err)
	}
	return s.GetPaymentBatch(ctx, actor, id)
}

// ApprovePaymentBatch approves a pending payment batch; rejects self-approval.
func (s *Service) ApprovePaymentBatch(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*PaymentBatch, error) {
	if err := auth.Authorize(actor, "invoices_payments:post", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID, createdBy string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, created_by, version FROM payment_batch WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &createdBy, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Batch pembayaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci batch pembayaran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "pending_approval" {
		return nil, shared.Conflict("Hanya batch berstatus pending_approval yang dapat disetujui.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}
	if createdBy == actor.ID {
		return nil, shared.Forbidden("Pembuat batch pembayaran tidak boleh menyetujui batch sendiri (pemisahan tugas).")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE payment_batch
		SET status = 'approved', approved_by = $2, approved_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyetujui batch pembayaran.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "payment_batch_approve", "payment_batch", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "approved"}, "Setujui batch pembayaran", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit persetujuan batch.", err)
	}
	return s.GetPaymentBatch(ctx, actor, id)
}

// RejectPaymentBatch rejects a pending payment batch back to draft with a reason.
func (s *Service) RejectPaymentBatch(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*PaymentBatch, error) {
	if err := auth.Authorize(actor, "invoices_payments:post", ""); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan penolakan wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM payment_batch WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Batch pembayaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci batch pembayaran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "pending_approval" {
		return nil, shared.Conflict("Hanya batch berstatus pending_approval yang dapat ditolak.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE payment_batch
		SET status = 'draft', reject_reason = $2, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason); err != nil {
		return nil, shared.Internal("Gagal menolak batch pembayaran.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "payment_batch_reject", "payment_batch", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "draft"}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penolakan batch.", err)
	}
	return s.GetPaymentBatch(ctx, actor, id)
}

// CancelPaymentBatch cancels a payment batch with a reason.
func (s *Service) CancelPaymentBatch(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*PaymentBatch, error) {
	if err := auth.Authorize(actor, "invoices_payments:cancel", ""); err != nil {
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

	var status, branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM payment_batch WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Batch pembayaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci batch pembayaran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status == "cancelled" {
		return nil, shared.Conflict("Batch pembayaran sudah dibatalkan.")
	}
	if status == "generated" {
		return nil, shared.Conflict("Batch yang sudah menghasilkan draf pembayaran tidak dapat dibatalkan.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE payment_batch
		SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(),
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan batch pembayaran.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "payment_batch_cancel", "payment_batch", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "cancelled"}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan batch.", err)
	}
	return s.GetPaymentBatch(ctx, actor, id)
}

// GeneratePaymentBatchDrafts creates payment rows in DRAFT status only (never posts them) and links generated_payment_id (FIN-26).
func (s *Service) GeneratePaymentBatchDrafts(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*PaymentBatch, error) {
	if err := auth.Authorize(actor, "invoices_payments:post", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID, bankAccountID, paymentDate string
	var batchNumber *string
	var curVer int
	err = tx.QueryRow(ctx, `
		SELECT number, status, branch_id, bank_account_id, payment_date::text, version
		FROM payment_batch
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&batchNumber, &status, &branchID, &bankAccountID, &paymentDate, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Batch pembayaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci batch pembayaran.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "approved" {
		return nil, shared.Conflict("Hanya batch berstatus approved yang dapat membuat draf pembayaran.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	itemRows, err := tx.Query(ctx, `
		SELECT id, bill_id, vendor_id, amount::text
		FROM payment_batch_item
		WHERE batch_id = $1 AND generated_payment_id IS NULL
		ORDER BY id ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris batch pembayaran.", err)
	}
	type itemRow struct {
		id       string
		billID   string
		vendorID string
		amount   string
	}
	var items []itemRow
	for itemRows.Next() {
		var r itemRow
		if err := itemRows.Scan(&r.id, &r.billID, &r.vendorID, &r.amount); err != nil {
			itemRows.Close()
			return nil, shared.Internal("Gagal memindai baris batch.", err)
		}
		items = append(items, r)
	}
	itemRows.Close()
	if err := itemRows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris batch.", err)
	}

	ref := "Batch " + derefStr(batchNumber)
	if strings.TrimSpace(derefStr(batchNumber)) == "" {
		ref = "Batch " + id
	}
	generatedIDs := make([]string, 0, len(items))
	for _, it := range items {
		payID := shared.NewID("pay")
		_, err = tx.Exec(ctx, `
			INSERT INTO payment (
				id, branch_id, doc_date, posting_date, vendor_id, kind,
				bank_account_id, amount, allocated_amount, pph_amount, fee_amount, bank_amount,
				reference, notes, status, version, created_by
			) VALUES (
				$1, $2, $3::date, $3::date, $4, 'payment',
				$5, $6::numeric, 0.00, 0.00, 0.00, $6::numeric,
				$7, $8, 'draft', 1, $9
			)
		`, payID, branchID, paymentDate, it.vendorID, bankAccountID, it.amount, ref, "Draf dari batch pembayaran untuk tagihan "+it.billID, actor.ID)
		if err != nil {
			return nil, shared.Internal("Gagal membuat draf pembayaran.", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE payment_batch_item SET generated_payment_id = $2 WHERE id = $1
		`, it.id, payID); err != nil {
			return nil, shared.Internal("Gagal menautkan draf pembayaran ke batch.", err)
		}
		generatedIDs = append(generatedIDs, payID)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE payment_batch
		SET status = 'generated', generated_by = $2, generated_at = now(),
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status batch pembayaran.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "payment_batch_generate_drafts", "payment_batch", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "generated", "draftPaymentIds": generatedIDs}, "Buat draf pembayaran dari batch", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembuatan draf pembayaran.", err)
	}
	return s.GetPaymentBatch(ctx, actor, id)
}
