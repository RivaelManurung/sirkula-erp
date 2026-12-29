package pos

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Quote menghitung total seperti saat disimpan (harga, diskon, pajak) tanpa menulis apa pun.
func (s *Service) Quote(ctx context.Context, actor *auth.Actor, in CreateSaleInput, meta system.AuditMeta) (*POSSale, error) {
	in.dryRun, in.IdempotencyKey, in.Payments = true, "", nil
	return s.createSale(ctx, s.pool, actor, in, meta)
}

// Checkout menyimpan dan memposting dalam satu transaksi: bila posting gagal, tidak ada draf tertinggal.
func (s *Service) Checkout(ctx context.Context, actor *auth.Actor, in CreateSaleInput, meta system.AuditMeta) (*POSSale, error) {
	if err := auth.Authorize(actor, "pos:post", strings.TrimSpace(in.BranchID)); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(in.IdempotencyKey)
	if key == "" {
		return nil, shared.BadRequest("Idempotency-Key wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Sesi dikunci sejak awal agar dua kasir bersamaan antre, bukan deadlock.
	var locked string
	if err := tx.QueryRow(ctx, `SELECT id FROM pos_session WHERE id = $1 FOR UPDATE`, strings.TrimSpace(in.SessionID)).Scan(&locked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Sesi kasir tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci sesi kasir.", err)
	}

	sale, err := s.createSale(ctx, tx, actor, in, meta)
	if err != nil {
		return nil, err
	}
	if sale.Status == "draft" {
		if sale, err = s.postSale(ctx, tx, actor, sale.ID, sale.Version, "checkout:"+key, meta); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi POS.", err)
	}
	return sale, nil
}

// DiscardDraft membatalkan draf yang belum pernah diposting. Barisnya tetap ada untuk jejak audit.
func (s *Service) DiscardDraft(ctx context.Context, actor *auth.Actor, saleID string, meta system.AuditMeta) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var branchID, status string
	if err := tx.QueryRow(ctx, `SELECT branch_id, status FROM pos_sale WHERE id = $1 FOR UPDATE`, saleID).Scan(&branchID, &status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Transaksi POS tidak ditemukan.")
		}
		return shared.Internal("Gagal mengunci transaksi POS.", err)
	}
	if err := auth.Authorize(actor, "pos:create", branchID); err != nil {
		return err
	}
	if !actor.HasBranch(branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if status != "draft" {
		return shared.Conflict("Hanya transaksi draf yang dapat dihapus.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE pos_sale SET status = 'voided', void_reason = 'Draf dihapus', voided_by = $2, voided_at = now(),
		       version = version + 1, updated_at = now()
		WHERE id = $1
	`, saleID, actor.ID); err != nil {
		return shared.Internal("Gagal menghapus draf.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "pos_sale_discard", "pos_sale", &saleID, &branchID, nil, nil, "Hapus draf POS", meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal menghapus draf.", err)
	}
	return nil
}

// BankOption adalah satu-satunya keterangan rekening yang dibutuhkan kasir.
type BankOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListBankOptions memberi nama rekening aktif satu cabang, tanpa nomor rekening maupun akun.
func (s *Service) ListBankOptions(ctx context.Context, actor *auth.Actor, branchID string) ([]BankOption, error) {
	branchID = strings.TrimSpace(branchID)
	if branchID == "" {
		return nil, shared.BadRequest("Cabang wajib diisi.")
	}
	if err := auth.Authorize(actor, "pos:create", branchID); err != nil {
		return nil, err
	}
	if !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM bank_account WHERE branch_id = $1 AND active ORDER BY name`, branchID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca rekening.", err)
	}
	defer rows.Close()
	out := []BankOption{}
	for rows.Next() {
		var option BankOption
		if err := rows.Scan(&option.ID, &option.Name); err != nil {
			return nil, shared.Internal("Gagal membaca rekening.", err)
		}
		out = append(out, option)
	}
	return out, rows.Err()
}
