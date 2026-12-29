package inventory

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
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// =========================================================================
// Shared Document Helpers
// =========================================================================

func hashRequest(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])
}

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

type DocFilter struct {
	BranchID string
	Status   string
	Limit    int
	Offset   int
}

func normalizePaging(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func defaultDate(d string) string {
	t := strings.TrimSpace(d)
	if t == "" {
		return shared.TodayDate(shared.DefaultTimezone)
	}
	return t
}

func parsePostingAt(postingDate string) time.Time {
	t, err := shared.ResolvePostingAt(postingDate, shared.DefaultTimezone)
	if err != nil {
		return shared.NowFunc().UTC()
	}
	return t
}

func resolvePostingAtTx(ctx context.Context, tx pgx.Tx, postingDate string) (time.Time, error) {
	return shared.ResolvePostingAt(postingDate, shared.LookupTimezoneTx(ctx, tx))
}

func resolveWarehouseBranchTx(ctx context.Context, tx pgx.Tx, warehouseID string) (string, string, error) {
	var branchID, whType string
	err := tx.QueryRow(ctx, `SELECT branch_id, type FROM warehouse WHERE id = $1 AND active = true`, warehouseID).Scan(&branchID, &whType)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", shared.NotFound("Gudang tidak ditemukan atau tidak aktif.")
		}
		return "", "", shared.Internal("Gagal membaca gudang.", err)
	}
	return branchID, whType, nil
}

func resolveTransitWarehouseTx(ctx context.Context, tx pgx.Tx, branchID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		SELECT id FROM warehouse
		WHERE branch_id = $1 AND type = 'transit' AND active = true
		LIMIT 1
	`, branchID).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", shared.BadRequest("Gudang transit untuk cabang tujuan belum dikonfigurasi.")
		}
		return "", shared.Internal("Gagal mencari gudang transit.", err)
	}
	return id, nil
}

func resolveConversionFactorTx(ctx context.Context, tx pgx.Tx, itemID, uomID string) (decimal.Decimal, error) {
	var baseUOMID string
	if err := tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, itemID).Scan(&baseUOMID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return decimal.Zero, shared.NotFound("Barang tidak ditemukan.")
		}
		return decimal.Zero, shared.Internal("Gagal membaca barang.", err)
	}
	if uomID == "" || uomID == baseUOMID {
		return decimal.NewFromInt(1), nil
	}
	var factorStr string
	err := tx.QueryRow(ctx, `
		SELECT conversion_factor::text FROM item_uom WHERE item_id = $1 AND uom_id = $2
	`, itemID, uomID).Scan(&factorStr)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return decimal.Zero, shared.BadRequest("Satuan tidak terdaftar untuk barang ini.")
		}
		return decimal.Zero, shared.Internal("Gagal membaca konversi satuan.", err)
	}
	f, err := decimal.NewFromString(factorStr)
	if err != nil || !f.IsPositive() {
		return decimal.Zero, shared.BadRequest("Faktor konversi satuan tidak valid.")
	}
	return f, nil
}

func parseAllocations(in []StockAllocation) ([]StockAllocation, error) {
	out := make([]StockAllocation, 0, len(in))
	for _, a := range in {
		qStr := strings.TrimSpace(a.QtyStr)
		if qStr == "" && a.BaseQty.IsPositive() {
			qStr = shared.FormatQty(a.BaseQty)
		}
		q, err := shared.ParseQty(qStr)
		if err != nil {
			return nil, err
		}
		if !q.IsPositive() {
			return nil, shared.BadRequest("Kuantitas alokasi harus lebih dari 0.")
		}
		a.BaseQty = q
		a.QtyStr = shared.FormatQty(q)
		out = append(out, a)
	}
	return out, nil
}

func saveDocAllocationsTx(ctx context.Context, tx pgx.Tx, docType, docLineID string, allocs []StockAllocation) error {
	if _, err := tx.Exec(ctx, `DELETE FROM doc_line_allocation WHERE doc_type = $1 AND doc_line_id = $2`, docType, docLineID); err != nil {
		return shared.Internal("Gagal menghapus alokasi lama.", err)
	}
	for _, a := range allocs {
		id := shared.NewID("dla")
		if _, err := tx.Exec(ctx, `
			INSERT INTO doc_line_allocation (id, doc_type, doc_line_id, batch_id, serial_id, batch_no, serial_no, mfg_date, expiry_date, base_qty)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9::date, $10::numeric)
		`, id, docType, docLineID, nullIfEmptyPtr(a.BatchID), nullIfEmptyPtr(a.SerialID), nullIfEmptyPtr(a.BatchNo), nullIfEmptyPtr(a.SerialNo), nullIfEmptyPtr(a.MfgDate), nullIfEmptyPtr(a.ExpiryDate), shared.FormatQty(a.BaseQty)); err != nil {
			return shared.Internal("Gagal menyimpan alokasi batch/serial.", err)
		}
	}
	return nil
}

func loadDocAllocationsTx(ctx context.Context, tx pgx.Tx, docType, docLineID string) ([]StockAllocation, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, batch_id, serial_id, batch_no, serial_no, mfg_date::text, expiry_date::text, base_qty::text
		FROM doc_line_allocation
		WHERE doc_type = $1 AND doc_line_id = $2
		ORDER BY created_at ASC, id ASC
	`, docType, docLineID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alokasi batch/serial.", err)
	}
	defer rows.Close()
	out := []StockAllocation{}
	for rows.Next() {
		var a StockAllocation
		if err := rows.Scan(&a.ID, &a.BatchID, &a.SerialID, &a.BatchNo, &a.SerialNo, &a.MfgDate, &a.ExpiryDate, &a.QtyStr); err != nil {
			return nil, shared.Internal("Gagal memindai alokasi batch/serial.", err)
		}
		a.BaseQty, _ = decimal.NewFromString(a.QtyStr)
		out = append(out, a)
	}
	return out, nil
}

func (s *Service) postJournalIfConfigured(
	ctx context.Context,
	tx pgx.Tx,
	actor *auth.Actor,
	docType, docID, purpose, postingDate, memo string,
	isOpening bool,
	lines []LedgerJournalLine,
	meta system.AuditMeta,
) error {
	if s.journal == nil {
		return nil
	}
	// Aggregate by (accountID, branchID) and strip zero lines.
	type key struct{ acct, branch string }
	agg := map[key]decimal.Decimal{} // positive = debit, negative = credit
	order := []key{}
	for _, l := range lines {
		net := l.Debit.Sub(l.Credit)
		if net.IsZero() {
			continue
		}
		k := key{acct: l.AccountID, branch: l.BranchID}
		if _, exists := agg[k]; !exists {
			order = append(order, k)
		}
		agg[k] = agg[k].Add(net)
	}
	finalLines := make([]LedgerJournalLine, 0, len(order))
	for _, k := range order {
		net := shared.RoundMoney(agg[k])
		if net.IsZero() {
			continue
		}
		if net.IsPositive() {
			finalLines = append(finalLines, LedgerJournalLine{AccountID: k.acct, BranchID: k.branch, Debit: net, Credit: decimal.Zero, Memo: memo})
		} else {
			finalLines = append(finalLines, LedgerJournalLine{AccountID: k.acct, BranchID: k.branch, Debit: decimal.Zero, Credit: net.Abs(), Memo: memo})
		}
	}
	if len(finalLines) < 2 {
		return nil
	}
	_, err := s.journal.PostJournalTx(ctx, tx, actor, docType, docID, purpose, postingDate, memo, isOpening, finalLines, meta)
	return err
}

// =========================================================================
// 1. Stock Opening (INV-03, AC-34, AC-35)
// =========================================================================

type StockOpeningLine struct {
	ID               string            `json:"id"`
	OpeningID        string            `json:"openingId"`
	LineNo           int               `json:"lineNo"`
	ItemID           string            `json:"itemId"`
	WarehouseID      string            `json:"warehouseId"`
	UOMID            string            `json:"uomId"`
	Qty              string            `json:"qty"`
	ConversionFactor string            `json:"conversionFactor"`
	BaseQty          string            `json:"baseQty"`
	UnitCost         string            `json:"unitCost,omitempty"`
	TotalValue       string            `json:"totalValue,omitempty"`
	Allocations      []StockAllocation `json:"allocations,omitempty"`
}

type StockOpening struct {
	ID           string             `json:"id"`
	Number       *string            `json:"number"`
	BranchID     string             `json:"branchId"`
	DocDate      string             `json:"docDate"`
	PostingDate  string             `json:"postingDate"`
	PeriodID     *string            `json:"periodId"`
	Status       string             `json:"status"`
	Version      int                `json:"version"`
	Notes        *string            `json:"notes"`
	CancelReason *string            `json:"cancelReason"`
	CreatedBy    string             `json:"createdBy"`
	PostedBy     *string            `json:"postedBy"`
	PostedAt     *time.Time         `json:"postedAt"`
	CancelledBy  *string            `json:"cancelledBy"`
	CancelledAt  *time.Time         `json:"cancelledAt"`
	CreatedAt    time.Time          `json:"createdAt"`
	UpdatedAt    time.Time          `json:"updatedAt"`
	Lines        []StockOpeningLine `json:"lines,omitempty"`
}

type StockOpeningLineInput struct {
	ItemID      string            `json:"itemId"`
	WarehouseID string            `json:"warehouseId"`
	UOMID       string            `json:"uomId"`
	Qty         string            `json:"qty"`
	UnitCost    string            `json:"unitCost"`
	Allocations []StockAllocation `json:"allocations,omitempty"`
}

type StockOpeningInput struct {
	Version     int                     `json:"version,omitempty"`
	BranchID    string                  `json:"branchId"`
	DocDate     string                  `json:"docDate"`
	PostingDate string                  `json:"postingDate"`
	Notes       *string                 `json:"notes"`
	Lines       []StockOpeningLineInput `json:"lines"`
}

const openingCols = `
	id, number, branch_id, doc_date::text, posting_date::text, period_id,
	status, version, notes, cancel_reason, created_by, posted_by, posted_at,
	cancelled_by, cancelled_at, created_at, updated_at
`

func scanOpening(row pgx.Row) (StockOpening, error) {
	var d StockOpening
	err := row.Scan(
		&d.ID, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate, &d.PeriodID,
		&d.Status, &d.Version, &d.Notes, &d.CancelReason, &d.CreatedBy, &d.PostedBy, &d.PostedAt,
		&d.CancelledBy, &d.CancelledAt, &d.CreatedAt, &d.UpdatedAt,
	)
	return d, err
}

func (s *Service) ListStockOpenings(ctx context.Context, actor *auth.Actor, f DocFilter) ([]StockOpening, int, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := `WHERE branch_id = ANY($1)`
	args := []any{actor.AllowedBranchIDs("inventory:view")}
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
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM stock_opening "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung saldo awal stok.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM stock_opening %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d", openingCols, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar saldo awal stok.", err)
	}
	defer rows.Close()
	out := []StockOpening{}
	for rows.Next() {
		d, err := scanOpening(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, nil
}

func (s *Service) GetStockOpeningByID(ctx context.Context, actor *auth.Actor, id string) (*StockOpening, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := loadOpeningTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:view", d.BranchID); err != nil {
		return nil, err
	}
	if actor.ShouldHideCost("inventory:view") {
		for i := range d.Lines {
			d.Lines[i].UnitCost = ""
			d.Lines[i].TotalValue = ""
		}
	}
	return d, nil
}

func loadOpeningTx(ctx context.Context, tx pgx.Tx, id string) (*StockOpening, error) {
	d, err := scanOpening(tx.QueryRow(ctx, "SELECT "+openingCols+" FROM stock_opening WHERE id = $1", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen saldo awal stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca saldo awal stok.", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, opening_id, line_no, item_id, warehouse_id, uom_id, qty::text, conversion_factor::text, base_qty::text, unit_cost::text, total_value::text
		FROM stock_opening_line WHERE opening_id = $1 ORDER BY line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris saldo awal stok.", err)
	}
	defer rows.Close()
	lines := []StockOpeningLine{}
	for rows.Next() {
		var l StockOpeningLine
		if err := rows.Scan(&l.ID, &l.OpeningID, &l.LineNo, &l.ItemID, &l.WarehouseID, &l.UOMID, &l.Qty, &l.ConversionFactor, &l.BaseQty, &l.UnitCost, &l.TotalValue); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	for i := range lines {
		allocs, err := loadDocAllocationsTx(ctx, tx, "STOCK_OPENING", lines[i].ID)
		if err != nil {
			return nil, err
		}
		lines[i].Allocations = allocs
	}
	d.Lines = lines
	return &d, nil
}

func insertOpeningLinesTx(ctx context.Context, tx pgx.Tx, openingID, branchID string, inputs []StockOpeningLineInput) error {
	if len(inputs) == 0 {
		return shared.BadRequest("Minimal 1 baris barang wajib diisi.")
	}
	for i, in := range inputs {
		qty, err := shared.ParseQty(in.Qty)
		if err != nil || !qty.IsPositive() {
			return shared.BadRequest(fmt.Sprintf("Jumlah baris %d harus lebih dari 0.", i+1))
		}
		unitCost, err := shared.ParseQty(in.UnitCost)
		if err != nil || unitCost.IsNegative() {
			return shared.BadRequest(fmt.Sprintf("Harga pokok baris %d tidak boleh negatif.", i+1))
		}
		whBranch, _, err := resolveWarehouseBranchTx(ctx, tx, in.WarehouseID)
		if err != nil {
			return err
		}
		if whBranch != branchID {
			return shared.BadRequest(fmt.Sprintf("Gudang baris %d tidak berada di cabang dokumen.", i+1))
		}
		factor, err := resolveConversionFactorTx(ctx, tx, in.ItemID, in.UOMID)
		if err != nil {
			return err
		}
		baseQty := qty.Mul(factor).Round(6)
		totalVal := shared.RoundMoney(baseQty.Mul(unitCost))
		uomID := in.UOMID
		if uomID == "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&uomID)
		}
		// A-10: reject fractional quantity for integer-only UOMs.
		var isIntOnly bool
		if err := tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, uomID).Scan(&isIntOnly); err == nil && isIntOnly && !qty.Equal(qty.Truncate(0)) {
			return shared.BadRequest(fmt.Sprintf("Baris %d: satuan ini hanya menerima jumlah bilangan bulat.", i+1))
		}
		lineID := shared.NewID("sol")
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_opening_line (id, opening_id, line_no, item_id, warehouse_id, uom_id, qty, conversion_factor, base_qty, unit_cost, total_value)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, $10::numeric, $11::numeric)
		`, lineID, openingID, i+1, in.ItemID, in.WarehouseID, uomID, shared.FormatQty(qty), shared.FormatFactor(factor), shared.FormatQty(baseQty), unitCost.StringFixed(6), shared.FormatMoney(totalVal)); err != nil {
			return shared.Internal("Gagal menyimpan baris saldo awal stok.", err)
		}
		if len(in.Allocations) > 0 {
			allocs, err := parseAllocations(in.Allocations)
			if err != nil {
				return err
			}
			if err := saveDocAllocationsTx(ctx, tx, "STOCK_OPENING", lineID, allocs); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) CreateStockOpening(ctx context.Context, actor *auth.Actor, in StockOpeningInput, meta system.AuditMeta) (*StockOpening, error) {
	if err := auth.Authorize(actor, "inventory:create", in.BranchID); err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	postingDate := in.PostingDate
	if strings.TrimSpace(postingDate) == "" {
		postingDate = docDate
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("sop")
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_opening (id, branch_id, doc_date, posting_date, status, version, notes, created_by)
		VALUES ($1, $2, $3::date, $4::date, 'draft', 1, $5, $6)
	`, id, in.BranchID, docDate, postingDate, in.Notes, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat dokumen saldo awal stok.", err)
	}
	if err := insertOpeningLinesTx(ctx, tx, id, in.BranchID, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadOpeningTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_opening_create", "stock_opening", &out.ID, &out.BranchID, nil, out, "Buat draft saldo awal stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit saldo awal stok.", err)
	}
	return out, nil
}

func (s *Service) UpdateStockOpening(ctx context.Context, actor *auth.Actor, id string, in StockOpeningInput, meta system.AuditMeta) (*StockOpening, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanOpening(tx.QueryRow(ctx, "SELECT "+openingCols+" FROM stock_opening WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen saldo awal stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diubah.")
	}
	docDate := prev.DocDate
	if strings.TrimSpace(in.DocDate) != "" {
		docDate = strings.TrimSpace(in.DocDate)
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_opening SET doc_date = $2::date, posting_date = $3::date, notes = $4, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, postingDate, in.Notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui saldo awal stok.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stock_opening_line WHERE opening_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama.", err)
	}
	if err := insertOpeningLinesTx(ctx, tx, id, prev.BranchID, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadOpeningTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_opening_update", "stock_opening", &out.ID, &out.BranchID, prev, out, "Ubah draft saldo awal stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan saldo awal stok.", err)
	}
	return out, nil
}

func (s *Service) PostStockOpening(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*StockOpening, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM stock_opening WHERE id = $1`, id).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen saldo awal stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:post", branchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("stock_opening_post", id, fmt.Sprintf("%d", version))
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "stock_opening_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached StockOpening
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &cached, nil
		}
	}

	prev, err := scanOpening(tx.QueryRow(ctx, "SELECT "+openingCols+" FROM stock_opening WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diposting.")
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}

	doc, err := loadOpeningTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	postingAt := parsePostingAt(prev.PostingDate)
	var journalLines []LedgerJournalLine
	openingClearingAcct, err := ResolveAccountByTypeTx(ctx, tx, "opening_clearing")
	if err != nil && s.journal != nil {
		return nil, err
	}

	for _, l := range doc.Lines {
		baseQty, _ := decimal.NewFromString(l.BaseQty)
		unitCost, _ := decimal.NewFromString(l.UnitCost)
		res, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:        l.ItemID,
			WarehouseID:   l.WarehouseID,
			BranchID:      prev.BranchID,
			PostingAt:     postingAt,
			PostingDate:   prev.PostingDate,
			SourceType:    "STOCK_OPENING",
			SourceID:      prev.ID,
			SourceLineID:  l.ID,
			QtyDelta:      baseQty,
			UnitCost:      unitCost,
			IsBonusSample: unitCost.IsZero(),
			Allocations:   l.Allocations,
		})
		if err != nil {
			return nil, err
		}
		if s.journal != nil && res.ValueDelta.IsPositive() {
			stockAcct, err := ResolveStockAccountTx(ctx, tx, l.WarehouseID)
			if err != nil {
				return nil, err
			}
			journalLines = append(journalLines,
				LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: res.ValueDelta, Credit: decimal.Zero},
				LedgerJournalLine{AccountID: openingClearingAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: res.ValueDelta},
			)
		}
	}

	number, err := system.NextDocNumberTx(ctx, tx, "STOCK_OPENING", prev.BranchID, prev.PostingDate)
	if err != nil {
		return nil, err
	}
	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_OPENING", prev.ID, "post", prev.PostingDate, "Saldo awal stok "+number, true, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_opening SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status saldo awal stok.", err)
	}
	out, err := loadOpeningTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_opening_post", "stock_opening", &out.ID, &out.BranchID, prev, out, "Posting saldo awal stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting saldo awal stok.", err)
	}
	return out, nil
}

func (s *Service) CancelStockOpening(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*StockOpening, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanOpening(tx.QueryRow(ctx, "SELECT "+openingCols+" FROM stock_opening WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen saldo awal stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "posted" {
		return nil, shared.Conflict("Hanya dokumen posted yang dapat dibatalkan.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate); err != nil {
		return nil, err
	}

	// AC-34: ensure batches received via this stock opening have not been moved out.
	var movedBatchCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)
		FROM stock_ledger sl_out
		WHERE sl_out.qty_delta < 0
		  AND sl_out.batch_id IN (
			SELECT DISTINCT batch_id FROM stock_ledger
			WHERE source_type = 'STOCK_OPENING' AND source_id = $1 AND batch_id IS NOT NULL
		  )
	`, prev.ID).Scan(&movedBatchCount); err != nil {
		return nil, shared.Internal("Gagal memeriksa pergerakan batch saldo awal.", err)
	}
	if movedBatchCount > 0 {
		return nil, shared.Conflict("Saldo awal tidak dapat dibatalkan karena sebagian batch sudah keluar.")
	}

	doc, err := loadOpeningTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	postingAt := time.Now().UTC()
	var journalLines []LedgerJournalLine
	var clearingAcct, varianceAcct string
	if s.journal != nil {
		clearingAcct, err = ResolveAccountByTypeTx(ctx, tx, "opening_clearing")
		if err != nil {
			return nil, err
		}
		varianceAcct, err = ResolveVarianceAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
	}

	for _, l := range doc.Lines {
		baseQty, _ := decimal.NewFromString(l.BaseQty)
		origVal, _ := decimal.NewFromString(l.TotalValue)
		res, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:           l.ItemID,
			WarehouseID:      l.WarehouseID,
			BranchID:         prev.BranchID,
			PostingAt:        postingAt,
			PostingDate:      prev.PostingDate,
			SourceType:       "STOCK_OPENING",
			SourceID:         prev.ID,
			SourceLineID:     l.ID,
			QtyDelta:         baseQty.Neg(),
			BlockExpired:     false,
			AllowHoldQuality: true,
			SerialStatusOut:  "dimusnahkan",
			Allocations:      l.Allocations,
		})
		if err != nil {
			return nil, err
		}
		if s.journal != nil {
			actualOutVal := res.ValueDelta.Abs()
			stockAcct, err := ResolveStockAccountTx(ctx, tx, l.WarehouseID)
			if err != nil {
				return nil, err
			}
			// AC-35: reverse original value to opening_clearing, route any rounding/remaining diff to variance.
			journalLines = append(journalLines,
				LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: actualOutVal},
				LedgerJournalLine{AccountID: clearingAcct, BranchID: prev.BranchID, Debit: origVal, Credit: decimal.Zero},
			)
			diff := actualOutVal.Sub(origVal)
			if diff.IsPositive() {
				journalLines = append(journalLines, LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: diff, Credit: decimal.Zero})
			} else if diff.IsNegative() {
				journalLines = append(journalLines, LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: diff.Abs()})
			}
		}
	}

	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_OPENING", prev.ID, "reverse", prev.PostingDate, "Batal saldo awal: "+reason, true, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_opening SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan saldo awal stok.", err)
	}
	out, err := loadOpeningTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_opening_cancel", "stock_opening", &out.ID, &out.BranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan saldo awal stok.", err)
	}
	return out, nil
}

// =========================================================================
// 2. Stock Adjustment Qty (INV-04)
// =========================================================================

type StockAdjustmentLine struct {
	ID               string            `json:"id"`
	AdjustmentID     string            `json:"adjustmentId"`
	LineNo           int               `json:"lineNo"`
	ItemID           string            `json:"itemId"`
	WarehouseID      string            `json:"warehouseId"`
	UOMID            string            `json:"uomId"`
	QtyDelta         string            `json:"qtyDelta"`
	ConversionFactor string            `json:"conversionFactor"`
	BaseQtyDelta     string            `json:"baseQtyDelta"`
	UnitCost         *string           `json:"unitCost,omitempty"`
	IsBonusSample    bool              `json:"isBonusSample"`
	LineReason       *string           `json:"lineReason"`
	Allocations      []StockAllocation `json:"allocations,omitempty"`
}

type StockAdjustment struct {
	ID           string                `json:"id"`
	Number       *string               `json:"number"`
	BranchID     string                `json:"branchId"`
	DocDate      string                `json:"docDate"`
	PostingDate  string                `json:"postingDate"`
	PeriodID     *string               `json:"periodId"`
	Status       string                `json:"status"`
	Version      int                   `json:"version"`
	Reason       string                `json:"reason"`
	Notes        *string               `json:"notes"`
	CancelReason *string               `json:"cancelReason"`
	CreatedBy    string                `json:"createdBy"`
	PostedBy     *string               `json:"postedBy"`
	PostedAt     *time.Time            `json:"postedAt"`
	CancelledBy  *string               `json:"cancelledBy"`
	CancelledAt  *time.Time            `json:"cancelledAt"`
	CreatedAt    time.Time             `json:"createdAt"`
	UpdatedAt    time.Time             `json:"updatedAt"`
	Lines        []StockAdjustmentLine `json:"lines,omitempty"`
}

type StockAdjustmentLineInput struct {
	ItemID        string            `json:"itemId"`
	WarehouseID   string            `json:"warehouseId"`
	UOMID         string            `json:"uomId"`
	QtyDelta      string            `json:"qtyDelta"`
	UnitCost      *string           `json:"unitCost"`
	IsBonusSample bool              `json:"isBonusSample"`
	LineReason    *string           `json:"lineReason"`
	Allocations   []StockAllocation `json:"allocations,omitempty"`
}

type StockAdjustmentInput struct {
	Version     int                        `json:"version,omitempty"`
	BranchID    string                     `json:"branchId"`
	DocDate     string                     `json:"docDate"`
	PostingDate string                     `json:"postingDate"`
	Reason      string                     `json:"reason"`
	Notes       *string                    `json:"notes"`
	Lines       []StockAdjustmentLineInput `json:"lines"`
}

const adjCols = `
	id, number, branch_id, doc_date::text, posting_date::text, period_id,
	status, version, reason, notes, cancel_reason, created_by, posted_by, posted_at,
	cancelled_by, cancelled_at, created_at, updated_at
`

func scanAdj(row pgx.Row) (StockAdjustment, error) {
	var d StockAdjustment
	err := row.Scan(
		&d.ID, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate, &d.PeriodID,
		&d.Status, &d.Version, &d.Reason, &d.Notes, &d.CancelReason, &d.CreatedBy, &d.PostedBy, &d.PostedAt,
		&d.CancelledBy, &d.CancelledAt, &d.CreatedAt, &d.UpdatedAt,
	)
	return d, err
}

func loadAdjTx(ctx context.Context, tx pgx.Tx, id string) (*StockAdjustment, error) {
	d, err := scanAdj(tx.QueryRow(ctx, "SELECT "+adjCols+" FROM stock_adjustment WHERE id = $1", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen penyesuaian stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca penyesuaian stok.", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, adjustment_id, line_no, item_id, warehouse_id, uom_id, qty_delta::text, conversion_factor::text, base_qty_delta::text, unit_cost::text, is_bonus_sample, line_reason
		FROM stock_adjustment_line WHERE adjustment_id = $1 ORDER BY line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris penyesuaian stok.", err)
	}
	defer rows.Close()
	lines := []StockAdjustmentLine{}
	for rows.Next() {
		var l StockAdjustmentLine
		if err := rows.Scan(&l.ID, &l.AdjustmentID, &l.LineNo, &l.ItemID, &l.WarehouseID, &l.UOMID, &l.QtyDelta, &l.ConversionFactor, &l.BaseQtyDelta, &l.UnitCost, &l.IsBonusSample, &l.LineReason); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	for i := range lines {
		allocs, err := loadDocAllocationsTx(ctx, tx, "STOCK_ADJUSTMENT", lines[i].ID)
		if err != nil {
			return nil, err
		}
		lines[i].Allocations = allocs
	}
	d.Lines = lines
	return &d, nil
}

func insertAdjLinesTx(ctx context.Context, tx pgx.Tx, adjID, branchID string, inputs []StockAdjustmentLineInput) error {
	if len(inputs) == 0 {
		return shared.BadRequest("Minimal 1 baris penyesuaian wajib diisi.")
	}
	for i, in := range inputs {
		qd, err := shared.ParseQty(in.QtyDelta)
		if err != nil || qd.IsZero() {
			return shared.BadRequest(fmt.Sprintf("Selisih jumlah baris %d tidak boleh nol.", i+1))
		}
		whBranch, _, err := resolveWarehouseBranchTx(ctx, tx, in.WarehouseID)
		if err != nil {
			return err
		}
		if whBranch != branchID {
			return shared.BadRequest(fmt.Sprintf("Gudang baris %d tidak berada di cabang dokumen.", i+1))
		}
		var itemActive bool
		if err := tx.QueryRow(ctx, `SELECT active FROM item WHERE id = $1`, in.ItemID).Scan(&itemActive); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return shared.BadRequest(fmt.Sprintf("Barang baris %d tidak ditemukan.", i+1))
			}
			return shared.Internal("Gagal memeriksa status barang.", err)
		}
		if !itemActive {
			return shared.BadRequest(fmt.Sprintf("Barang baris %d sudah nonaktif dan tidak dapat disesuaikan.", i+1))
		}
		factor, err := resolveConversionFactorTx(ctx, tx, in.ItemID, in.UOMID)
		if err != nil {
			return err
		}
		baseQD := qd.Mul(factor).Round(6)
		// A-10: tolak qty pecahan untuk satuan bulat.
		var baseUomID string
		_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&baseUomID)
		var baseIntOnly bool
		_ = tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, baseUomID).Scan(&baseIntOnly)
		if baseIntOnly && !baseQD.Equal(baseQD.Truncate(0)) {
			return shared.BadRequest(fmt.Sprintf("Selisih jumlah baris %d harus bilangan bulat untuk satuan dasar barang.", i+1))
		}
		if in.UOMID != "" && in.UOMID != baseUomID {
			var lineIntOnly bool
			_ = tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, in.UOMID).Scan(&lineIntOnly)
			if lineIntOnly && !qd.Equal(qd.Truncate(0)) {
				return shared.BadRequest(fmt.Sprintf("Selisih jumlah baris %d harus bilangan bulat untuk satuan yang dipilih.", i+1))
			}
		}
		var ucPtr *string
		if in.UnitCost != nil && strings.TrimSpace(*in.UnitCost) != "" {
			uc, err := shared.ParseQty(*in.UnitCost)
			if err != nil || uc.IsNegative() {
				return shared.BadRequest(fmt.Sprintf("Harga pokok baris %d tidak valid.", i+1))
			}
			s := uc.StringFixed(6)
			ucPtr = &s
		}
		uomID := in.UOMID
		if uomID == "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&uomID)
		}
		lineID := shared.NewID("sal")
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_adjustment_line (id, adjustment_id, line_no, item_id, warehouse_id, uom_id, qty_delta, conversion_factor, base_qty_delta, unit_cost, is_bonus_sample, line_reason)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, $10::numeric, $11, $12)
		`, lineID, adjID, i+1, in.ItemID, in.WarehouseID, uomID, shared.FormatQty(qd), shared.FormatFactor(factor), shared.FormatQty(baseQD), ucPtr, in.IsBonusSample, in.LineReason); err != nil {
			return shared.Internal("Gagal menyimpan baris penyesuaian stok.", err)
		}
		if len(in.Allocations) > 0 {
			allocs, err := parseAllocations(in.Allocations)
			if err != nil {
				return err
			}
			if err := saveDocAllocationsTx(ctx, tx, "STOCK_ADJUSTMENT", lineID, allocs); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) ListStockAdjustments(ctx context.Context, actor *auth.Actor, f DocFilter) ([]StockAdjustment, int, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := `WHERE branch_id = ANY($1)`
	args := []any{actor.AllowedBranchIDs("inventory:view")}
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
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM stock_adjustment "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung penyesuaian stok.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM stock_adjustment %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d", adjCols, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar penyesuaian stok.", err)
	}
	defer rows.Close()
	out := []StockAdjustment{}
	for rows.Next() {
		d, err := scanAdj(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, nil
}

func (s *Service) GetStockAdjustmentByID(ctx context.Context, actor *auth.Actor, id string) (*StockAdjustment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := loadAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:view", d.BranchID); err != nil {
		return nil, err
	}
	if actor.ShouldHideCost("inventory:view") {
		for i := range d.Lines {
			d.Lines[i].UnitCost = nil
		}
	}
	return d, nil
}

func (s *Service) CreateStockAdjustment(ctx context.Context, actor *auth.Actor, in StockAdjustmentInput, meta system.AuditMeta) (*StockAdjustment, error) {
	if err := auth.Authorize(actor, "inventory:create", in.BranchID); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan penyesuaian stok wajib diisi.")
	}
	docDate := defaultDate(in.DocDate)
	postingDate := in.PostingDate
	if strings.TrimSpace(postingDate) == "" {
		postingDate = docDate
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("sadj")
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_adjustment (id, branch_id, doc_date, posting_date, status, version, reason, notes, created_by)
		VALUES ($1, $2, $3::date, $4::date, 'draft', 1, $5, $6, $7)
	`, id, in.BranchID, docDate, postingDate, reason, in.Notes, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat penyesuaian stok.", err)
	}
	if err := insertAdjLinesTx(ctx, tx, id, in.BranchID, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_adjustment_create", "stock_adjustment", &out.ID, &out.BranchID, nil, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penyesuaian stok.", err)
	}
	return out, nil
}

func (s *Service) UpdateStockAdjustment(ctx context.Context, actor *auth.Actor, id string, in StockAdjustmentInput, meta system.AuditMeta) (*StockAdjustment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanAdj(tx.QueryRow(ctx, "SELECT "+adjCols+" FROM stock_adjustment WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen penyesuaian stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diubah.")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = prev.Reason
	}
	docDate := prev.DocDate
	if strings.TrimSpace(in.DocDate) != "" {
		docDate = strings.TrimSpace(in.DocDate)
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_adjustment SET doc_date = $2::date, posting_date = $3::date, reason = $4, notes = $5, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, postingDate, reason, in.Notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui penyesuaian stok.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stock_adjustment_line WHERE adjustment_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama.", err)
	}
	if err := insertAdjLinesTx(ctx, tx, id, prev.BranchID, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_adjustment_update", "stock_adjustment", &out.ID, &out.BranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan penyesuaian stok.", err)
	}
	return out, nil
}

func (s *Service) PostStockAdjustment(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*StockAdjustment, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM stock_adjustment WHERE id = $1`, id).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen penyesuaian stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:post", branchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("stock_adjustment_post", id, fmt.Sprintf("%d", version))
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "stock_adjustment_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached StockAdjustment
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &cached, nil
		}
	}

	prev, err := scanAdj(tx.QueryRow(ctx, "SELECT "+adjCols+" FROM stock_adjustment WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diposting.")
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}

	doc, err := loadAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var varianceAcct string
	if s.journal != nil {
		varianceAcct, err = ResolveVarianceAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
	}

	postingAt := parsePostingAt(prev.PostingDate)
	var journalLines []LedgerJournalLine
	for _, l := range doc.Lines {
		qd, _ := decimal.NewFromString(l.BaseQtyDelta)
		unitCost := decimal.Zero
		if l.UnitCost != nil && *l.UnitCost != "" {
			unitCost, _ = decimal.NewFromString(*l.UnitCost)
		}
		if qd.IsNegative() {
			var curQtyStr string
			if err := tx.QueryRow(ctx, `SELECT qty::text FROM stock_balance WHERE item_id = $1 AND warehouse_id = $2 FOR UPDATE`, l.ItemID, l.WarehouseID).Scan(&curQtyStr); err == nil {
				curQty, _ := decimal.NewFromString(curQtyStr)
				newQty := curQty.Add(qd)
				if !newQty.IsNegative() {
					if _, err := ReleaseReservationsOnShortageTx(ctx, tx, actor, l.ItemID, l.WarehouseID, newQty, meta); err != nil {
						return nil, err
					}
				}
			}
		}
		res, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:           l.ItemID,
			WarehouseID:      l.WarehouseID,
			BranchID:         prev.BranchID,
			PostingAt:        postingAt,
			PostingDate:      prev.PostingDate,
			SourceType:       "STOCK_ADJUSTMENT",
			SourceID:         prev.ID,
			SourceLineID:     l.ID,
			QtyDelta:         qd,
			UnitCost:         unitCost,
			IsBonusSample:    l.IsBonusSample,
			BlockExpired:     false,
			AllowHoldQuality: true,
			SerialStatusOut:  "dimusnahkan",
			Allocations:      l.Allocations,
		})
		if err != nil {
			return nil, err
		}
		if s.journal != nil && !res.ValueDelta.IsZero() {
			stockAcct, err := ResolveStockAccountTx(ctx, tx, l.WarehouseID)
			if err != nil {
				return nil, err
			}
			if res.ValueDelta.IsPositive() {
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: res.ValueDelta, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: res.ValueDelta},
				)
			} else {
				amt := res.ValueDelta.Abs()
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: amt, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: amt},
				)
			}
		}
	}

	number, err := system.NextDocNumberTx(ctx, tx, "STOCK_ADJUSTMENT", prev.BranchID, prev.PostingDate)
	if err != nil {
		return nil, err
	}
	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_ADJUSTMENT", prev.ID, "post", prev.PostingDate, "Penyesuaian stok "+number+": "+prev.Reason, false, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_adjustment SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status penyesuaian stok.", err)
	}
	out, err := loadAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_adjustment_post", "stock_adjustment", &out.ID, &out.BranchID, prev, out, prev.Reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting penyesuaian stok.", err)
	}
	return out, nil
}

func (s *Service) CancelStockAdjustment(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*StockAdjustment, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanAdj(tx.QueryRow(ctx, "SELECT "+adjCols+" FROM stock_adjustment WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen penyesuaian stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "posted" {
		return nil, shared.Conflict("Hanya dokumen posted yang dapat dibatalkan.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate); err != nil {
		return nil, err
	}

	doc, err := loadAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var varianceAcct string
	if s.journal != nil {
		varianceAcct, err = ResolveVarianceAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
	}

	postingAt := time.Now().UTC()
	var journalLines []LedgerJournalLine
	for _, l := range doc.Lines {
		qd, _ := decimal.NewFromString(l.BaseQtyDelta)
		revQD := qd.Neg()
		unitCost := decimal.Zero
		if l.UnitCost != nil && *l.UnitCost != "" {
			unitCost, _ = decimal.NewFromString(*l.UnitCost)
		}
		if revQD.IsPositive() && unitCost.IsZero() && !l.IsBonusSample {
			// Use ledger unit cost from original movement if reversing an outward adjustment.
			var origCostStr string
			if err := tx.QueryRow(ctx, `
				SELECT unit_cost::text FROM stock_ledger
				WHERE source_type = 'STOCK_ADJUSTMENT' AND source_id = $1 AND source_line_id = $2
				ORDER BY seq DESC LIMIT 1
			`, prev.ID, l.ID).Scan(&origCostStr); err == nil {
				unitCost, _ = decimal.NewFromString(origCostStr)
			}
		}
		res, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:           l.ItemID,
			WarehouseID:      l.WarehouseID,
			BranchID:         prev.BranchID,
			PostingAt:        postingAt,
			PostingDate:      prev.PostingDate,
			SourceType:       "STOCK_ADJUSTMENT",
			SourceID:         prev.ID,
			SourceLineID:     l.ID,
			QtyDelta:         revQD,
			UnitCost:         unitCost,
			IsBonusSample:    l.IsBonusSample,
			AllowHoldQuality: true,
			Allocations:      l.Allocations,
		})
		if err != nil {
			return nil, err
		}
		if s.journal != nil && !res.ValueDelta.IsZero() {
			stockAcct, err := ResolveStockAccountTx(ctx, tx, l.WarehouseID)
			if err != nil {
				return nil, err
			}
			if res.ValueDelta.IsPositive() {
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: res.ValueDelta, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: res.ValueDelta},
				)
			} else {
				amt := res.ValueDelta.Abs()
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: amt, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: amt},
				)
			}
		}
	}

	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_ADJUSTMENT", prev.ID, "reverse", prev.PostingDate, "Batal penyesuaian stok: "+reason, false, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_adjustment SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan penyesuaian stok.", err)
	}
	out, err := loadAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_adjustment_cancel", "stock_adjustment", &out.ID, &out.BranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan penyesuaian stok.", err)
	}
	return out, nil
}

// =========================================================================
// 3. Stock Value Adjustment (INV-21, AC-37)
// =========================================================================

type StockValueAdjustmentLine struct {
	ID           string `json:"id"`
	AdjustmentID string `json:"adjustmentId"`
	LineNo       int    `json:"lineNo"`
	ItemID       string `json:"itemId"`
	WarehouseID  string `json:"warehouseId"`
	ValueDelta   string `json:"valueDelta,omitempty"`
}

type StockValueAdjustment struct {
	ID           string                     `json:"id"`
	Number       *string                    `json:"number"`
	BranchID     string                     `json:"branchId"`
	DocDate      string                     `json:"docDate"`
	PostingDate  string                     `json:"postingDate"`
	PeriodID     *string                    `json:"periodId"`
	Status       string                     `json:"status"`
	Version      int                        `json:"version"`
	Reason       string                     `json:"reason"`
	Notes        *string                    `json:"notes"`
	CancelReason *string                    `json:"cancelReason"`
	CreatedBy    string                     `json:"createdBy"`
	PostedBy     *string                    `json:"postedBy"`
	PostedAt     *time.Time                 `json:"postedAt"`
	CancelledBy  *string                    `json:"cancelledBy"`
	CancelledAt  *time.Time                 `json:"cancelledAt"`
	CreatedAt    time.Time                  `json:"createdAt"`
	UpdatedAt    time.Time                  `json:"updatedAt"`
	Lines        []StockValueAdjustmentLine `json:"lines,omitempty"`
}

type StockValueAdjustmentLineInput struct {
	ItemID      string `json:"itemId"`
	WarehouseID string `json:"warehouseId"`
	ValueDelta  string `json:"valueDelta"`
}

type StockValueAdjustmentInput struct {
	Version     int                             `json:"version,omitempty"`
	BranchID    string                          `json:"branchId"`
	DocDate     string                          `json:"docDate"`
	PostingDate string                          `json:"postingDate"`
	Reason      string                          `json:"reason"`
	Notes       *string                         `json:"notes"`
	Lines       []StockValueAdjustmentLineInput `json:"lines"`
}

func scanValAdj(row pgx.Row) (StockValueAdjustment, error) {
	var d StockValueAdjustment
	err := row.Scan(
		&d.ID, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate, &d.PeriodID,
		&d.Status, &d.Version, &d.Reason, &d.Notes, &d.CancelReason, &d.CreatedBy, &d.PostedBy, &d.PostedAt,
		&d.CancelledBy, &d.CancelledAt, &d.CreatedAt, &d.UpdatedAt,
	)
	return d, err
}

func loadValAdjTx(ctx context.Context, tx pgx.Tx, id string) (*StockValueAdjustment, error) {
	d, err := scanValAdj(tx.QueryRow(ctx, "SELECT "+adjCols+" FROM stock_value_adjustment WHERE id = $1", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen penyesuaian nilai stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca penyesuaian nilai stok.", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, adjustment_id, line_no, item_id, warehouse_id, value_delta::text
		FROM stock_value_adjustment_line WHERE adjustment_id = $1 ORDER BY line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris penyesuaian nilai stok.", err)
	}
	defer rows.Close()
	lines := []StockValueAdjustmentLine{}
	for rows.Next() {
		var l StockValueAdjustmentLine
		if err := rows.Scan(&l.ID, &l.AdjustmentID, &l.LineNo, &l.ItemID, &l.WarehouseID, &l.ValueDelta); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	d.Lines = lines
	return &d, nil
}

func insertValAdjLinesTx(ctx context.Context, tx pgx.Tx, adjID, branchID string, inputs []StockValueAdjustmentLineInput) error {
	if len(inputs) == 0 {
		return shared.BadRequest("Minimal 1 baris penyesuaian nilai wajib diisi.")
	}
	for i, in := range inputs {
		vd, err := shared.ParseMoney(in.ValueDelta)
		if err != nil || vd.IsZero() {
			return shared.BadRequest(fmt.Sprintf("Selisih nilai baris %d tidak boleh nol.", i+1))
		}
		whBranch, _, err := resolveWarehouseBranchTx(ctx, tx, in.WarehouseID)
		if err != nil {
			return err
		}
		if whBranch != branchID {
			return shared.BadRequest(fmt.Sprintf("Gudang baris %d tidak berada di cabang dokumen.", i+1))
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_value_adjustment_line (id, adjustment_id, line_no, item_id, warehouse_id, value_delta)
			VALUES ($1, $2, $3, $4, $5, $6::numeric)
		`, shared.NewID("svl"), adjID, i+1, in.ItemID, in.WarehouseID, shared.FormatMoney(vd)); err != nil {
			return shared.Internal("Gagal menyimpan baris penyesuaian nilai.", err)
		}
	}
	return nil
}

func (s *Service) ListStockValueAdjustments(ctx context.Context, actor *auth.Actor, f DocFilter) ([]StockValueAdjustment, int, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := `WHERE branch_id = ANY($1)`
	args := []any{actor.AllowedBranchIDs("inventory:view")}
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
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM stock_value_adjustment "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung penyesuaian nilai stok.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM stock_value_adjustment %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d", adjCols, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar penyesuaian nilai stok.", err)
	}
	defer rows.Close()
	out := []StockValueAdjustment{}
	for rows.Next() {
		d, err := scanValAdj(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, nil
}

func (s *Service) GetStockValueAdjustmentByID(ctx context.Context, actor *auth.Actor, id string) (*StockValueAdjustment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := loadValAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:view", d.BranchID); err != nil {
		return nil, err
	}
	if actor.ShouldHideCost("inventory:view") {
		for i := range d.Lines {
			d.Lines[i].ValueDelta = ""
		}
	}
	return d, nil
}

func (s *Service) CreateStockValueAdjustment(ctx context.Context, actor *auth.Actor, in StockValueAdjustmentInput, meta system.AuditMeta) (*StockValueAdjustment, error) {
	if err := auth.Authorize(actor, "inventory:create", in.BranchID); err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "costing:view", in.BranchID); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan penyesuaian nilai wajib diisi.")
	}
	docDate := defaultDate(in.DocDate)
	postingDate := in.PostingDate
	if strings.TrimSpace(postingDate) == "" {
		postingDate = docDate
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("sva")
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_value_adjustment (id, branch_id, doc_date, posting_date, status, version, reason, notes, created_by)
		VALUES ($1, $2, $3::date, $4::date, 'draft', 1, $5, $6, $7)
	`, id, in.BranchID, docDate, postingDate, reason, in.Notes, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat penyesuaian nilai stok.", err)
	}
	if err := insertValAdjLinesTx(ctx, tx, id, in.BranchID, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadValAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_value_adj_create", "stock_value_adjustment", &out.ID, &out.BranchID, nil, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penyesuaian nilai stok.", err)
	}
	return out, nil
}

func (s *Service) UpdateStockValueAdjustment(ctx context.Context, actor *auth.Actor, id string, in StockValueAdjustmentInput, meta system.AuditMeta) (*StockValueAdjustment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanValAdj(tx.QueryRow(ctx, "SELECT "+adjCols+" FROM stock_value_adjustment WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen penyesuaian nilai stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:create", prev.BranchID); err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "costing:view", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diubah.")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = prev.Reason
	}
	docDate := prev.DocDate
	if strings.TrimSpace(in.DocDate) != "" {
		docDate = strings.TrimSpace(in.DocDate)
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_value_adjustment SET doc_date = $2::date, posting_date = $3::date, reason = $4, notes = $5, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, postingDate, reason, in.Notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui penyesuaian nilai stok.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stock_value_adjustment_line WHERE adjustment_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama.", err)
	}
	if err := insertValAdjLinesTx(ctx, tx, id, prev.BranchID, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadValAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_value_adj_update", "stock_value_adjustment", &out.ID, &out.BranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan penyesuaian nilai stok.", err)
	}
	return out, nil
}

func applyValueAdjustmentLineTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, itemID, warehouseID, branchID, sourceID, sourceLineID, postingDate string, postingAt time.Time, valueDelta decimal.Decimal) error {
	var balQtyStr, balValStr string
	var lastPostingAt *time.Time
	err := tx.QueryRow(ctx, `
		SELECT qty::text, value::text, last_posting_at
		FROM stock_balance
		WHERE item_id = $1 AND warehouse_id = $2
		FOR UPDATE
	`, itemID, warehouseID).Scan(&balQtyStr, &balValStr, &lastPostingAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.Conflict("Tidak ada saldo stok untuk dilakukan penyesuaian nilai.")
		}
		return shared.Internal("Gagal mengunci saldo stok.", err)
	}
	balQty, _ := decimal.NewFromString(balQtyStr)
	balVal, _ := decimal.NewFromString(balValStr)
	if !balQty.IsPositive() {
		return shared.Conflict("Penyesuaian nilai tidak diizinkan saat kuantitas stok adalah nol.")
	}
	if lastPostingAt != nil && postingAt.Before(*lastPostingAt) {
		return shared.Conflict("Posting mundur ditolak untuk penyesuaian nilai.")
	}
	newVal := balVal.Add(valueDelta)
	if newVal.IsNegative() {
		return shared.Conflict("Nilai persediaan setelah penyesuaian tidak boleh negatif.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_balance SET value = $3::numeric, last_posting_at = $4, updated_at = now()
		WHERE item_id = $1 AND warehouse_id = $2
	`, itemID, warehouseID, shared.FormatMoney(newVal), postingAt); err != nil {
		return shared.Internal("Gagal memperbarui nilai stok.", err)
	}
	unitCost := newVal.DivRound(balQty, 6)
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_ledger (
			id, item_id, warehouse_id, branch_id, posting_at, posting_date,
			source_type, source_id, source_line_id, qty_delta, unit_cost, value_delta, created_by
		) VALUES (
			$1, $2, $3, $4, $5, $6::date,
			'STOCK_VALUE_ADJUSTMENT', $7, $8, 0.000000, $9::numeric, $10::numeric, $11
		)
	`, shared.NewID("slg"), itemID, warehouseID, branchID, postingAt, postingDate, sourceID, sourceLineID, unitCost.StringFixed(6), shared.FormatMoney(valueDelta), actor.ID); err != nil {
		return shared.Internal("Gagal menulis buku stok penyesuaian nilai.", err)
	}
	return nil
}

func (s *Service) PostStockValueAdjustment(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*StockValueAdjustment, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM stock_value_adjustment WHERE id = $1`, id).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen penyesuaian nilai stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:post", branchID); err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "costing:view", branchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("stock_value_adj_post", id, fmt.Sprintf("%d", version))
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "stock_value_adj_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached StockValueAdjustment
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &cached, nil
		}
	}

	prev, err := scanValAdj(tx.QueryRow(ctx, "SELECT "+adjCols+" FROM stock_value_adjustment WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diposting.")
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}
	doc, err := loadValAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var varianceAcct string
	if s.journal != nil {
		varianceAcct, err = ResolveVarianceAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
	}
	postingAt := parsePostingAt(prev.PostingDate)
	var journalLines []LedgerJournalLine
	for _, l := range doc.Lines {
		vd, _ := decimal.NewFromString(l.ValueDelta)
		if err := applyValueAdjustmentLineTx(ctx, tx, actor, l.ItemID, l.WarehouseID, prev.BranchID, prev.ID, l.ID, prev.PostingDate, postingAt, vd); err != nil {
			return nil, err
		}
		if s.journal != nil {
			stockAcct, err := ResolveStockAccountTx(ctx, tx, l.WarehouseID)
			if err != nil {
				return nil, err
			}
			if vd.IsPositive() {
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: vd, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: vd},
				)
			} else {
				amt := vd.Abs()
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: amt, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: amt},
				)
			}
		}
	}

	number, err := system.NextDocNumberTx(ctx, tx, "STOCK_VALUE_ADJUSTMENT", prev.BranchID, prev.PostingDate)
	if err != nil {
		return nil, err
	}
	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_VALUE_ADJUSTMENT", prev.ID, "post", prev.PostingDate, "Penyesuaian nilai stok "+number+": "+prev.Reason, false, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_value_adjustment SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status penyesuaian nilai stok.", err)
	}
	out, err := loadValAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_value_adj_post", "stock_value_adjustment", &out.ID, &out.BranchID, prev, out, prev.Reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting penyesuaian nilai stok.", err)
	}
	return out, nil
}

func (s *Service) CancelStockValueAdjustment(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*StockValueAdjustment, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanValAdj(tx.QueryRow(ctx, "SELECT "+adjCols+" FROM stock_value_adjustment WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen penyesuaian nilai stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "posted" {
		return nil, shared.Conflict("Hanya dokumen posted yang dapat dibatalkan.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate); err != nil {
		return nil, err
	}
	doc, err := loadValAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var varianceAcct string
	if s.journal != nil {
		varianceAcct, err = ResolveVarianceAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
	}
	postingAt := time.Now().UTC()
	var journalLines []LedgerJournalLine
	for _, l := range doc.Lines {
		vd, _ := decimal.NewFromString(l.ValueDelta)
		revVD := vd.Neg()
		if err := applyValueAdjustmentLineTx(ctx, tx, actor, l.ItemID, l.WarehouseID, prev.BranchID, prev.ID, l.ID, prev.PostingDate, postingAt, revVD); err != nil {
			return nil, err
		}
		if s.journal != nil {
			stockAcct, err := ResolveStockAccountTx(ctx, tx, l.WarehouseID)
			if err != nil {
				return nil, err
			}
			if revVD.IsPositive() {
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: revVD, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: revVD},
				)
			} else {
				amt := revVD.Abs()
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: amt, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: amt},
				)
			}
		}
	}
	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_VALUE_ADJUSTMENT", prev.ID, "reverse", prev.PostingDate, "Batal penyesuaian nilai: "+reason, false, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_value_adjustment SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan penyesuaian nilai stok.", err)
	}
	out, err := loadValAdjTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_value_adj_cancel", "stock_value_adjustment", &out.ID, &out.BranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan penyesuaian nilai stok.", err)
	}
	return out, nil
}

// =========================================================================
// 4. Stock Transfer Two-Step (INV-05, INV-22, AC-03)
// =========================================================================

type StockTransferLine struct {
	ID               string            `json:"id"`
	TransferID       string            `json:"transferId"`
	LineNo           int               `json:"lineNo"`
	ItemID           string            `json:"itemId"`
	UOMID            string            `json:"uomId"`
	Qty              string            `json:"qty"`
	ConversionFactor string            `json:"conversionFactor"`
	BaseQty          string            `json:"baseQty"`
	DispatchedValue  string            `json:"dispatchedValue,omitempty"`
	ReceivedBaseQty  string            `json:"receivedBaseQty"`
	ResolvedBaseQty  string            `json:"resolvedBaseQty"`
	ReceivedValue    string            `json:"receivedValue,omitempty"`
	ResolvedValue    string            `json:"resolvedValue,omitempty"`
	Allocations      []StockAllocation `json:"allocations,omitempty"`
}

type StockTransfer struct {
	ID                 string              `json:"id"`
	Number             *string             `json:"number"`
	BranchID           string              `json:"branchId"`
	ToBranchID         string              `json:"toBranchId"`
	SourceWarehouseID  string              `json:"sourceWarehouseId"`
	TransitWarehouseID string              `json:"transitWarehouseId"`
	DestWarehouseID    string              `json:"destWarehouseId"`
	DocDate            string              `json:"docDate"`
	PostingDate        string              `json:"postingDate"`
	PeriodID           *string             `json:"periodId"`
	Status             string              `json:"status"`
	Version            int                 `json:"version"`
	Notes              *string             `json:"notes"`
	CancelReason       *string             `json:"cancelReason"`
	CreatedBy          string              `json:"createdBy"`
	DispatchedBy       *string             `json:"dispatchedBy"`
	DispatchedAt       *time.Time          `json:"dispatchedAt"`
	ReceivedBy         *string             `json:"receivedBy"`
	ReceivedAt         *time.Time          `json:"receivedAt"`
	CancelledBy        *string             `json:"cancelledBy"`
	CancelledAt        *time.Time          `json:"cancelledAt"`
	CreatedAt          time.Time           `json:"createdAt"`
	UpdatedAt          time.Time           `json:"updatedAt"`
	HasVariance        bool                `json:"hasVariance"`
	Lines              []StockTransferLine `json:"lines,omitempty"`
}

type StockTransferLineInput struct {
	ItemID      string            `json:"itemId"`
	UOMID       string            `json:"uomId"`
	Qty         string            `json:"qty"`
	Allocations []StockAllocation `json:"allocations,omitempty"`
}

type StockTransferInput struct {
	Version           int                      `json:"version,omitempty"`
	SourceWarehouseID string                   `json:"sourceWarehouseId"`
	DestWarehouseID   string                   `json:"destWarehouseId"`
	DocDate           string                   `json:"docDate"`
	PostingDate       string                   `json:"postingDate"`
	Notes             *string                  `json:"notes"`
	Lines             []StockTransferLineInput `json:"lines"`
}

type ReceiveTransferLineInput struct {
	LineID          string            `json:"lineId"`
	ReceivedBaseQty string            `json:"receivedBaseQty"`
	Allocations     []StockAllocation `json:"allocations,omitempty"`
}

type ReceiveTransferInput struct {
	Version     int                        `json:"version"`
	PostingDate string                     `json:"postingDate"`
	Lines       []ReceiveTransferLineInput `json:"lines"`
}

type ResolveTransferVarianceInput struct {
	Version     int    `json:"version"`
	LineID      string `json:"lineId"`
	Action      string `json:"action"` // receive_later | return_to_source | write_off_loss
	Qty         string `json:"qty"`
	PostingDate string `json:"postingDate"`
	Reason      string `json:"reason"`
}

const transferCols = `
	id, number, branch_id, to_branch_id, source_warehouse_id, transit_warehouse_id, dest_warehouse_id,
	doc_date::text, posting_date::text, period_id, status, version, notes, cancel_reason,
	created_by, dispatched_by, dispatched_at, received_by, received_at, cancelled_by, cancelled_at,
	created_at, updated_at,
	EXISTS (
		SELECT 1 FROM stock_transfer_line stl
		WHERE stl.transfer_id = stock_transfer.id
		  AND (
			COALESCE(stl.resolved_base_qty, 0) > 0
			OR (stock_transfer.received_at IS NOT NULL AND COALESCE(stl.received_base_qty, 0) + COALESCE(stl.resolved_base_qty, 0) < stl.base_qty)
		  )
	) AS has_variance
`

func scanTransfer(row pgx.Row) (StockTransfer, error) {
	var d StockTransfer
	err := row.Scan(
		&d.ID, &d.Number, &d.BranchID, &d.ToBranchID, &d.SourceWarehouseID, &d.TransitWarehouseID, &d.DestWarehouseID,
		&d.DocDate, &d.PostingDate, &d.PeriodID, &d.Status, &d.Version, &d.Notes, &d.CancelReason,
		&d.CreatedBy, &d.DispatchedBy, &d.DispatchedAt, &d.ReceivedBy, &d.ReceivedAt, &d.CancelledBy, &d.CancelledAt,
		&d.CreatedAt, &d.UpdatedAt, &d.HasVariance,
	)
	return d, err
}

func loadTransferTx(ctx context.Context, tx pgx.Tx, id string) (*StockTransfer, error) {
	d, err := scanTransfer(tx.QueryRow(ctx, "SELECT "+transferCols+" FROM stock_transfer WHERE id = $1", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen transfer stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca transfer stok.", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, transfer_id, line_no, item_id, uom_id, qty::text, conversion_factor::text, base_qty::text,
		       dispatched_value::text, received_base_qty::text, resolved_base_qty::text, received_value::text, resolved_value::text
		FROM stock_transfer_line WHERE transfer_id = $1 ORDER BY line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris transfer stok.", err)
	}
	defer rows.Close()
	lines := []StockTransferLine{}
	for rows.Next() {
		var l StockTransferLine
		if err := rows.Scan(&l.ID, &l.TransferID, &l.LineNo, &l.ItemID, &l.UOMID, &l.Qty, &l.ConversionFactor, &l.BaseQty,
			&l.DispatchedValue, &l.ReceivedBaseQty, &l.ResolvedBaseQty, &l.ReceivedValue, &l.ResolvedValue); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	for i := range lines {
		allocs, err := loadDocAllocationsTx(ctx, tx, "STOCK_TRANSFER", lines[i].ID)
		if err != nil {
			return nil, err
		}
		lines[i].Allocations = allocs
	}
	d.Lines = lines
	return &d, nil
}

func insertTransferLinesTx(ctx context.Context, tx pgx.Tx, transferID string, inputs []StockTransferLineInput) error {
	if len(inputs) == 0 {
		return shared.BadRequest("Minimal 1 baris barang wajib diisi.")
	}
	for i, in := range inputs {
		qty, err := shared.ParseQty(in.Qty)
		if err != nil || !qty.IsPositive() {
			return shared.BadRequest(fmt.Sprintf("Jumlah baris %d harus lebih dari 0.", i+1))
		}
		factor, err := resolveConversionFactorTx(ctx, tx, in.ItemID, in.UOMID)
		if err != nil {
			return err
		}
		baseQty := qty.Mul(factor).Round(6)
		uomID := in.UOMID
		if uomID == "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&uomID)
		}
		// A-10: reject fractional quantity for integer-only UOMs.
		var isIntOnly bool
		if err := tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, uomID).Scan(&isIntOnly); err == nil && isIntOnly && !qty.Equal(qty.Truncate(0)) {
			return shared.BadRequest(fmt.Sprintf("Baris %d: satuan ini hanya menerima jumlah bilangan bulat.", i+1))
		}
		lineID := shared.NewID("stl")
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_transfer_line (id, transfer_id, line_no, item_id, uom_id, qty, conversion_factor, base_qty)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7::numeric, $8::numeric)
		`, lineID, transferID, i+1, in.ItemID, uomID, shared.FormatQty(qty), shared.FormatFactor(factor), shared.FormatQty(baseQty)); err != nil {
			return shared.Internal("Gagal menyimpan baris transfer stok.", err)
		}
		if len(in.Allocations) > 0 {
			allocs, err := parseAllocations(in.Allocations)
			if err != nil {
				return err
			}
			if err := saveDocAllocationsTx(ctx, tx, "STOCK_TRANSFER", lineID, allocs); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) ListStockTransfers(ctx context.Context, actor *auth.Actor, f DocFilter) ([]StockTransfer, int, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := `WHERE (branch_id = ANY($1) OR to_branch_id = ANY($1))`
	args := []any{actor.AllowedBranchIDs("inventory:view")}
	idx := 2
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND (branch_id = $%d OR to_branch_id = $%d)", idx, idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.Status != "" {
		where += fmt.Sprintf(" AND status = $%d", idx)
		args = append(args, f.Status)
		idx++
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM stock_transfer "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung transfer stok.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM stock_transfer %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d", transferCols, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar transfer stok.", err)
	}
	defer rows.Close()
	out := []StockTransfer{}
	for rows.Next() {
		d, err := scanTransfer(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, nil
}

func (s *Service) GetStockTransferByID(ctx context.Context, actor *auth.Actor, id string) (*StockTransfer, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if auth.Authorize(actor, "inventory:view", d.BranchID) != nil && auth.Authorize(actor, "inventory:view", d.ToBranchID) != nil {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang transfer ini.")
	}
	if actor.ShouldHideCost("inventory:view") {
		for i := range d.Lines {
			d.Lines[i].DispatchedValue = ""
			d.Lines[i].ReceivedValue = ""
			d.Lines[i].ResolvedValue = ""
		}
	}
	return d, nil
}

func (s *Service) CreateStockTransfer(ctx context.Context, actor *auth.Actor, in StockTransferInput, meta system.AuditMeta) (*StockTransfer, error) {
	if in.SourceWarehouseID == "" || in.DestWarehouseID == "" {
		return nil, shared.BadRequest("Gudang asal dan gudang tujuan wajib diisi.")
	}
	if in.SourceWarehouseID == in.DestWarehouseID {
		return nil, shared.BadRequest("Gudang asal dan tujuan tidak boleh sama.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	srcBranch, _, err := resolveWarehouseBranchTx(ctx, tx, in.SourceWarehouseID)
	if err != nil {
		return nil, err
	}
	dstBranch, _, err := resolveWarehouseBranchTx(ctx, tx, in.DestWarehouseID)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:create", srcBranch); err != nil {
		return nil, err
	}
	transitWH, err := resolveTransitWarehouseTx(ctx, tx, dstBranch)
	if err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	postingDate := in.PostingDate
	if strings.TrimSpace(postingDate) == "" {
		postingDate = docDate
	}

	id := shared.NewID("stf")
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_transfer (
			id, branch_id, to_branch_id, source_warehouse_id, transit_warehouse_id, dest_warehouse_id,
			doc_date, posting_date, status, version, notes, created_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7::date, $8::date, 'draft', 1, $9, $10)
	`, id, srcBranch, dstBranch, in.SourceWarehouseID, transitWH, in.DestWarehouseID, docDate, postingDate, in.Notes, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat transfer stok.", err)
	}
	if err := insertTransferLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_transfer_create", "stock_transfer", &out.ID, &out.BranchID, nil, out, "Buat draft transfer stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit transfer stok.", err)
	}
	return out, nil
}

func (s *Service) UpdateStockTransfer(ctx context.Context, actor *auth.Actor, id string, in StockTransferInput, meta system.AuditMeta) (*StockTransfer, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanTransfer(tx.QueryRow(ctx, "SELECT "+transferCols+" FROM stock_transfer WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen transfer stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diubah.")
	}
	docDate := prev.DocDate
	if strings.TrimSpace(in.DocDate) != "" {
		docDate = strings.TrimSpace(in.DocDate)
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_transfer SET doc_date = $2::date, posting_date = $3::date, notes = $4, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, postingDate, in.Notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui transfer stok.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stock_transfer_line WHERE transfer_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama.", err)
	}
	if err := insertTransferLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_transfer_update", "stock_transfer", &out.ID, &out.BranchID, prev, out, "Ubah draft transfer stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan transfer stok.", err)
	}
	return out, nil
}

func (s *Service) DispatchStockTransfer(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*StockTransfer, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM stock_transfer WHERE id = $1`, id).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen transfer stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:post", branchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("stock_transfer_dispatch", id, fmt.Sprintf("%d", version))
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "stock_transfer_dispatch", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached StockTransfer
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &cached, nil
		}
	}

	prev, err := scanTransfer(tx.QueryRow(ctx, "SELECT "+transferCols+" FROM stock_transfer WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya transfer draft yang dapat dikirim.")
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}
	doc, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	postingAt := parsePostingAt(prev.PostingDate)
	var journalLines []LedgerJournalLine

	for _, l := range doc.Lines {
		baseQty, _ := decimal.NewFromString(l.BaseQty)
		outRes, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:          l.ItemID,
			WarehouseID:     prev.SourceWarehouseID,
			BranchID:        prev.BranchID,
			PostingAt:       postingAt,
			PostingDate:     prev.PostingDate,
			SourceType:      "STOCK_TRANSFER",
			SourceID:        prev.ID,
			SourceLineID:    l.ID,
			QtyDelta:        baseQty.Neg(),
			BlockExpired:    true,
			SerialStatusOut: "dalam_perjalanan",
			Allocations:     l.Allocations,
		})
		if err != nil {
			return nil, err
		}
		dispatchedVal := outRes.ValueDelta.Abs()
		inRes, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:         l.ItemID,
			WarehouseID:    prev.TransitWarehouseID,
			BranchID:       prev.ToBranchID,
			PostingAt:      postingAt.Add(time.Millisecond),
			PostingDate:    prev.PostingDate,
			SourceType:     "STOCK_TRANSFER",
			SourceID:       prev.ID,
			SourceLineID:   l.ID,
			QtyDelta:       baseQty,
			ValueDelta:     &dispatchedVal,
			IsBonusSample:  dispatchedVal.IsZero(),
			SerialStatusIn: "dalam_perjalanan",
			Allocations:    l.Allocations,
		})
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_transfer_line SET dispatched_value = $2::numeric WHERE id = $1`, l.ID, shared.FormatMoney(inRes.ValueDelta)); err != nil {
			return nil, shared.Internal("Gagal mencatat nilai kirim transfer.", err)
		}
		if s.journal != nil && dispatchedVal.IsPositive() {
			srcAcct, err := ResolveStockAccountTx(ctx, tx, prev.SourceWarehouseID)
			if err != nil {
				return nil, err
			}
			transitAcct, err := ResolveAccountByTypeTx(ctx, tx, "stock_transit")
			if err != nil {
				transitAcct, err = ResolveStockAccountTx(ctx, tx, prev.TransitWarehouseID)
				if err != nil {
					return nil, err
				}
			}
			journalLines = append(journalLines,
				LedgerJournalLine{AccountID: transitAcct, BranchID: prev.BranchID, Debit: dispatchedVal, Credit: decimal.Zero},
				LedgerJournalLine{AccountID: srcAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: dispatchedVal},
			)
		}
	}

	number, err := system.NextDocNumberTx(ctx, tx, "STOCK_TRANSFER", prev.BranchID, prev.PostingDate)
	if err != nil {
		return nil, err
	}
	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_TRANSFER", prev.ID, "dispatch", prev.PostingDate, "Kirim transfer stok "+number, false, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_transfer SET number = $2, period_id = $3, status = 'dispatched', dispatched_by = $4, dispatched_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status kirim transfer.", err)
	}
	out, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_transfer_dispatch", "stock_transfer", &out.ID, &out.BranchID, prev, out, "Kirim transfer stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit kirim transfer stok.", err)
	}
	return out, nil
}

func (s *Service) ReceiveStockTransfer(ctx context.Context, actor *auth.Actor, id string, in ReceiveTransferInput, idempotencyKey string, meta system.AuditMeta) (*StockTransfer, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	var toBranchID string
	if err := s.pool.QueryRow(ctx, `SELECT to_branch_id FROM stock_transfer WHERE id = $1`, id).Scan(&toBranchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen transfer stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:post", toBranchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("stock_transfer_receive", id, fmt.Sprintf("%d", in.Version), in.PostingDate)
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "stock_transfer_receive", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached StockTransfer
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &cached, nil
		}
	}

	prev, err := scanTransfer(tx.QueryRow(ctx, "SELECT "+transferCols+" FROM stock_transfer WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "dispatched" && prev.Status != "partially_received" {
		return nil, shared.Conflict("Hanya transfer berstatus dispatched atau partially_received yang dapat diterima.")
	}
	postingDate := defaultDate(in.PostingDate)
	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}
	doc, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	lineByID := map[string]StockTransferLine{}
	for _, l := range doc.Lines {
		lineByID[l.ID] = l
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Minimal 1 baris penerimaan wajib diisi.")
	}

	postingAt := time.Now().UTC()
	var journalLines []LedgerJournalLine
	for _, rl := range in.Lines {
		line, ok := lineByID[rl.LineID]
		if !ok {
			return nil, shared.NotFound("Baris transfer tidak ditemukan: " + rl.LineID)
		}
		recQty, err := shared.ParseQty(rl.ReceivedBaseQty)
		if err != nil || !recQty.IsPositive() {
			return nil, shared.BadRequest("Kuantitas terima harus lebih dari 0.")
		}
		totalBase, _ := decimal.NewFromString(line.BaseQty)
		alreadyRec, _ := decimal.NewFromString(line.ReceivedBaseQty)
		alreadyRes, _ := decimal.NewFromString(line.ResolvedBaseQty)
		remQty := totalBase.Sub(alreadyRec).Sub(alreadyRes)
		if recQty.GreaterThan(remQty) {
			return nil, shared.Conflict(fmt.Sprintf("Jumlah terima (%s) melebihi sisa dalam perjalanan (%s).", recQty.StringFixed(6), remQty.StringFixed(6)))
		}
		dispVal, _ := decimal.NewFromString(line.DispatchedValue)
		recValPrev, _ := decimal.NewFromString(line.ReceivedValue)
		resValPrev, _ := decimal.NewFromString(line.ResolvedValue)
		remVal := dispVal.Sub(recValPrev).Sub(resValPrev)

		var chunkVal decimal.Decimal
		if recQty.Equal(remQty) {
			chunkVal = remVal
		} else {
			chunkVal = shared.RoundMoney(dispVal.Mul(recQty).DivRound(totalBase, 12))
			if chunkVal.GreaterThan(remVal) {
				chunkVal = remVal
			}
		}

		allocs := line.Allocations
		if len(rl.Allocations) > 0 {
			allocs, err = parseAllocations(rl.Allocations)
			if err != nil {
				return nil, err
			}
		}
		if _, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:          line.ItemID,
			WarehouseID:     prev.TransitWarehouseID,
			BranchID:        prev.ToBranchID,
			PostingAt:       postingAt,
			PostingDate:     postingDate,
			SourceType:      "STOCK_TRANSFER",
			SourceID:        prev.ID,
			SourceLineID:    line.ID,
			QtyDelta:        recQty.Neg(),
			ValueDelta:      &chunkVal,
			BlockExpired:    false,
			SerialStatusOut: "dalam_perjalanan",
			Allocations:     allocs,
		}); err != nil {
			return nil, err
		}
		if _, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:         line.ItemID,
			WarehouseID:    prev.DestWarehouseID,
			BranchID:       prev.ToBranchID,
			PostingAt:      postingAt.Add(time.Millisecond),
			PostingDate:    postingDate,
			SourceType:     "STOCK_TRANSFER",
			SourceID:       prev.ID,
			SourceLineID:   line.ID,
			QtyDelta:       recQty,
			ValueDelta:     &chunkVal,
			IsBonusSample:  chunkVal.IsZero(),
			SerialStatusIn: "di_gudang",
			Allocations:    allocs,
		}); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE stock_transfer_line
			SET received_base_qty = received_base_qty + $2::numeric,
			    received_value = received_value + $3::numeric
			WHERE id = $1
		`, line.ID, shared.FormatQty(recQty), shared.FormatMoney(chunkVal)); err != nil {
			return nil, shared.Internal("Gagal memperbarui progres penerimaan transfer.", err)
		}
		if s.journal != nil && chunkVal.IsPositive() {
			dstAcct, err := ResolveStockAccountTx(ctx, tx, prev.DestWarehouseID)
			if err != nil {
				return nil, err
			}
			transitAcct, err := ResolveAccountByTypeTx(ctx, tx, "stock_transit")
			if err != nil {
				transitAcct, err = ResolveStockAccountTx(ctx, tx, prev.TransitWarehouseID)
				if err != nil {
					return nil, err
				}
			}
			journalLines = append(journalLines,
				LedgerJournalLine{AccountID: dstAcct, BranchID: prev.ToBranchID, Debit: chunkVal, Credit: decimal.Zero},
				LedgerJournalLine{AccountID: transitAcct, BranchID: prev.ToBranchID, Debit: decimal.Zero, Credit: chunkVal},
			)
		}
	}

	var openLines int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM stock_transfer_line
		WHERE transfer_id = $1 AND (received_base_qty + resolved_base_qty) < base_qty
	`, prev.ID).Scan(&openLines); err != nil {
		return nil, shared.Internal("Gagal memeriksa sisa transfer.", err)
	}
	nextStatus := "partially_received"
	if openLines == 0 {
		nextStatus = "received"
	}
	purpose := fmt.Sprintf("receive_v%d", prev.Version+1)
	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_TRANSFER", prev.ID, purpose, postingDate, "Terima transfer stok", false, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_transfer SET status = $2, received_by = $3, received_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, nextStatus, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status penerimaan transfer.", err)
	}
	out, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_transfer_receive", "stock_transfer", &out.ID, &out.ToBranchID, prev, out, "Terima transfer stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penerimaan transfer stok.", err)
	}
	return out, nil
}

func (s *Service) ResolveTransferVariance(ctx context.Context, actor *auth.Actor, id string, in ResolveTransferVarianceInput, meta system.AuditMeta) (*StockTransfer, error) {
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan penyelesaian selisih transfer wajib diisi.")
	}
	if in.Action != "receive_later" && in.Action != "return_to_source" && in.Action != "write_off_loss" {
		return nil, shared.BadRequest("Aksi selisih tidak valid. Pilih: receive_later, return_to_source, atau write_off_loss.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanTransfer(tx.QueryRow(ctx, "SELECT "+transferCols+" FROM stock_transfer WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen transfer stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:post", prev.ToBranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "dispatched" && prev.Status != "partially_received" {
		return nil, shared.Conflict("Selisih hanya dapat diselesaikan untuk transfer dispatched atau partially_received.")
	}
	postingDate := defaultDate(in.PostingDate)
	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}
	if in.Action == "receive_later" {
		if err := system.WriteAuditTx(ctx, tx, actor, "stock_transfer_variance_defer", "stock_transfer", &prev.ID, &prev.ToBranchID, prev, map[string]any{"action": in.Action, "lineId": in.LineID}, reason, meta); err != nil {
			return nil, shared.Internal("Gagal mencatat audit.", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return &prev, nil
	}

	doc, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var line *StockTransferLine
	for i := range doc.Lines {
		if doc.Lines[i].ID == in.LineID {
			line = &doc.Lines[i]
			break
		}
	}
	if line == nil {
		return nil, shared.NotFound("Baris transfer tidak ditemukan.")
	}
	qty, err := shared.ParseQty(in.Qty)
	if err != nil || !qty.IsPositive() {
		return nil, shared.BadRequest("Kuantitas penyelesaian selisih harus lebih dari 0.")
	}
	totalBase, _ := decimal.NewFromString(line.BaseQty)
	alreadyRec, _ := decimal.NewFromString(line.ReceivedBaseQty)
	alreadyRes, _ := decimal.NewFromString(line.ResolvedBaseQty)
	remQty := totalBase.Sub(alreadyRec).Sub(alreadyRes)
	if qty.GreaterThan(remQty) {
		return nil, shared.Conflict("Jumlah penyelesaian melebihi sisa dalam perjalanan.")
	}
	dispVal, _ := decimal.NewFromString(line.DispatchedValue)
	recValPrev, _ := decimal.NewFromString(line.ReceivedValue)
	resValPrev, _ := decimal.NewFromString(line.ResolvedValue)
	remVal := dispVal.Sub(recValPrev).Sub(resValPrev)
	chunkVal := shared.RoundMoney(dispVal.Mul(qty).DivRound(totalBase, 12))
	if qty.Equal(remQty) || chunkVal.GreaterThan(remVal) {
		chunkVal = remVal
	}

	postingAt := time.Now().UTC()
	if _, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
		ItemID:           line.ItemID,
		WarehouseID:      prev.TransitWarehouseID,
		BranchID:         prev.ToBranchID,
		PostingAt:        postingAt,
		PostingDate:      postingDate,
		SourceType:       "STOCK_TRANSFER",
		SourceID:         prev.ID,
		SourceLineID:     line.ID,
		QtyDelta:         qty.Neg(),
		ValueDelta:       &chunkVal,
		AllowHoldQuality: true,
		SerialStatusOut:  "dimusnahkan",
		Allocations:      line.Allocations,
	}); err != nil {
		return nil, err
	}

	var journalLines []LedgerJournalLine
	if in.Action == "return_to_source" {
		if _, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:           line.ItemID,
			WarehouseID:      prev.SourceWarehouseID,
			BranchID:         prev.BranchID,
			PostingAt:        postingAt.Add(time.Millisecond),
			PostingDate:      postingDate,
			SourceType:       "STOCK_TRANSFER",
			SourceID:         prev.ID,
			SourceLineID:     line.ID,
			QtyDelta:         qty,
			ValueDelta:       &chunkVal,
			IsBonusSample:    chunkVal.IsZero(),
			AllowHoldQuality: true,
			SerialStatusIn:   "di_gudang",
			Allocations:      line.Allocations,
		}); err != nil {
			return nil, err
		}
		if s.journal != nil && chunkVal.IsPositive() {
			srcAcct, _ := ResolveStockAccountTx(ctx, tx, prev.SourceWarehouseID)
			transitAcct, err := ResolveAccountByTypeTx(ctx, tx, "stock_transit")
			if err != nil {
				transitAcct, _ = ResolveStockAccountTx(ctx, tx, prev.TransitWarehouseID)
			}
			journalLines = append(journalLines,
				LedgerJournalLine{AccountID: srcAcct, BranchID: prev.BranchID, Debit: chunkVal, Credit: decimal.Zero},
				LedgerJournalLine{AccountID: transitAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: chunkVal},
			)
		}
	} else if s.journal != nil && chunkVal.IsPositive() {
		varianceAcct, err := ResolveVarianceAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
		transitAcct, err := ResolveAccountByTypeTx(ctx, tx, "stock_transit")
		if err != nil {
			transitAcct, _ = ResolveStockAccountTx(ctx, tx, prev.TransitWarehouseID)
		}
		journalLines = append(journalLines,
			LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.ToBranchID, Debit: chunkVal, Credit: decimal.Zero},
			LedgerJournalLine{AccountID: transitAcct, BranchID: prev.ToBranchID, Debit: decimal.Zero, Credit: chunkVal},
		)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE stock_transfer_line
		SET resolved_base_qty = resolved_base_qty + $2::numeric,
		    resolved_value = resolved_value + $3::numeric
		WHERE id = $1
	`, line.ID, shared.FormatQty(qty), shared.FormatMoney(chunkVal)); err != nil {
		return nil, shared.Internal("Gagal memperbarui penyelesaian selisih.", err)
	}
	var openLines int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM stock_transfer_line
		WHERE transfer_id = $1 AND (received_base_qty + resolved_base_qty) < base_qty
	`, prev.ID).Scan(&openLines); err != nil {
		return nil, shared.Internal("Gagal memeriksa sisa transfer.", err)
	}
	nextStatus := "partially_received"
	if openLines == 0 {
		nextStatus = "received"
	}
	purpose := fmt.Sprintf("resolve_v%d", prev.Version+1)
	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_TRANSFER", prev.ID, purpose, postingDate, "Selisih transfer ("+in.Action+"): "+reason, false, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_transfer SET status = $2, version = version + 1, updated_at = now() WHERE id = $1`, id, nextStatus); err != nil {
		return nil, shared.Internal("Gagal memperbarui status transfer.", err)
	}
	out, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_transfer_resolve_variance", "stock_transfer", &out.ID, &out.ToBranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penyelesaian selisih transfer.", err)
	}
	return out, nil
}

func (s *Service) CancelStockTransfer(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*StockTransfer, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanTransfer(tx.QueryRow(ctx, "SELECT "+transferCols+" FROM stock_transfer WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen transfer stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" && prev.Status != "dispatched" {
		return nil, shared.Conflict("Transfer yang sudah diterima tidak dapat dibatalkan; gunakan penyelesaian selisih.")
	}
	if prev.Status == "dispatched" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate); err != nil {
			return nil, err
		}
		doc, err := loadTransferTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		postingAt := time.Now().UTC()
		var journalLines []LedgerJournalLine
		for _, l := range doc.Lines {
			qty, _ := decimal.NewFromString(l.BaseQty)
			dispVal, _ := decimal.NewFromString(l.DispatchedValue)
			if _, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
				ItemID:           l.ItemID,
				WarehouseID:      prev.TransitWarehouseID,
				BranchID:         prev.ToBranchID,
				PostingAt:        postingAt,
				PostingDate:      prev.PostingDate,
				SourceType:       "STOCK_TRANSFER",
				SourceID:         prev.ID,
				SourceLineID:     l.ID,
				QtyDelta:         qty.Neg(),
				ValueDelta:       &dispVal,
				AllowHoldQuality: true,
				SerialStatusOut:  "dalam_perjalanan",
				Allocations:      l.Allocations,
			}); err != nil {
				return nil, err
			}
			if _, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
				ItemID:           l.ItemID,
				WarehouseID:      prev.SourceWarehouseID,
				BranchID:         prev.BranchID,
				PostingAt:        postingAt.Add(time.Millisecond),
				PostingDate:      prev.PostingDate,
				SourceType:       "STOCK_TRANSFER",
				SourceID:         prev.ID,
				SourceLineID:     l.ID,
				QtyDelta:         qty,
				ValueDelta:       &dispVal,
				IsBonusSample:    dispVal.IsZero(),
				AllowHoldQuality: true,
				SerialStatusIn:   "di_gudang",
				Allocations:      l.Allocations,
			}); err != nil {
				return nil, err
			}
			if s.journal != nil && dispVal.IsPositive() {
				srcAcct, _ := ResolveStockAccountTx(ctx, tx, prev.SourceWarehouseID)
				transitAcct, err := ResolveAccountByTypeTx(ctx, tx, "stock_transit")
				if err != nil {
					transitAcct, _ = ResolveStockAccountTx(ctx, tx, prev.TransitWarehouseID)
				}
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: srcAcct, BranchID: prev.BranchID, Debit: dispVal, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: transitAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: dispVal},
				)
			}
		}
		if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_TRANSFER", prev.ID, "reverse", prev.PostingDate, "Batal transfer stok: "+reason, false, journalLines, meta); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_transfer SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan transfer stok.", err)
	}
	out, err := loadTransferTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_transfer_cancel", "stock_transfer", &out.ID, &out.BranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan transfer stok.", err)
	}
	return out, nil
}

// =========================================================================
// 5. Stock Count / Opname (INV-06, AC-04, AC-48)
// =========================================================================

type StockCountLine struct {
	ID             string     `json:"id"`
	CountID        string     `json:"countId"`
	LineNo         int        `json:"lineNo"`
	ItemID         string     `json:"itemId"`
	UOMID          string     `json:"uomId"`
	BatchID        *string    `json:"batchId"`
	BatchNo        *string    `json:"batchNo"`
	ExpiryDate     *string    `json:"expiryDate"`
	SerialNo       *string    `json:"serialNo"`
	CountedAt      *time.Time `json:"countedAt"`
	SystemBaseQty  *string    `json:"systemBaseQty"`
	CountedBaseQty *string    `json:"countedBaseQty"`
	DiffBaseQty    *string    `json:"diffBaseQty"`
	UnitCost       *string    `json:"unitCost,omitempty"`
}

type StockCount struct {
	ID           string           `json:"id"`
	Number       *string          `json:"number"`
	BranchID     string           `json:"branchId"`
	WarehouseID  string           `json:"warehouseId"`
	DocDate      string           `json:"docDate"`
	PostingDate  string           `json:"postingDate"`
	PeriodID     *string          `json:"periodId"`
	IsBlind      bool             `json:"isBlind"`
	Status       string           `json:"status"`
	Version      int              `json:"version"`
	Notes        *string          `json:"notes"`
	CancelReason *string          `json:"cancelReason"`
	CreatedBy    string           `json:"createdBy"`
	PostedBy     *string          `json:"postedBy"`
	PostedAt     *time.Time       `json:"postedAt"`
	CancelledBy  *string          `json:"cancelledBy"`
	CancelledAt  *time.Time       `json:"cancelledAt"`
	CreatedAt    time.Time        `json:"createdAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	Lines        []StockCountLine `json:"lines,omitempty"`
}

type StockCountLineInput struct {
	ItemID         string  `json:"itemId"`
	UOMID          string  `json:"uomId"`
	BatchID        *string `json:"batchId"`
	BatchNo        *string `json:"batchNo"`
	ExpiryDate     *string `json:"expiryDate"`
	SerialNo       *string `json:"serialNo"`
	CountedAt      *string `json:"countedAt"` // RFC3339
	CountedBaseQty *string `json:"countedBaseQty"`
	UnitCost       *string `json:"unitCost"`
}

type StockCountInput struct {
	Version     int                   `json:"version,omitempty"`
	WarehouseID string                `json:"warehouseId"`
	DocDate     string                `json:"docDate"`
	PostingDate string                `json:"postingDate"`
	IsBlind     bool                  `json:"isBlind"`
	Notes       *string               `json:"notes"`
	Lines       []StockCountLineInput `json:"lines"`
}

const countCols = `
	id, number, branch_id, warehouse_id, doc_date::text, posting_date::text, period_id,
	is_blind, status, version, notes, cancel_reason, created_by, posted_by, posted_at,
	cancelled_by, cancelled_at, created_at, updated_at
`

func scanCount(row pgx.Row) (StockCount, error) {
	var d StockCount
	err := row.Scan(
		&d.ID, &d.Number, &d.BranchID, &d.WarehouseID, &d.DocDate, &d.PostingDate, &d.PeriodID,
		&d.IsBlind, &d.Status, &d.Version, &d.Notes, &d.CancelReason, &d.CreatedBy, &d.PostedBy, &d.PostedAt,
		&d.CancelledBy, &d.CancelledAt, &d.CreatedAt, &d.UpdatedAt,
	)
	return d, err
}

func loadCountTx(ctx context.Context, tx pgx.Tx, id string) (*StockCount, error) {
	d, err := scanCount(tx.QueryRow(ctx, "SELECT "+countCols+" FROM stock_count WHERE id = $1", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen opname stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca opname stok.", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, count_id, line_no, item_id, uom_id, batch_id, batch_no, expiry_date::text, serial_no,
		       counted_at, system_base_qty::text, counted_base_qty::text, diff_base_qty::text, unit_cost::text
		FROM stock_count_line WHERE count_id = $1 ORDER BY line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris opname stok.", err)
	}
	defer rows.Close()
	lines := []StockCountLine{}
	for rows.Next() {
		var l StockCountLine
		if err := rows.Scan(&l.ID, &l.CountID, &l.LineNo, &l.ItemID, &l.UOMID, &l.BatchID, &l.BatchNo, &l.ExpiryDate, &l.SerialNo,
			&l.CountedAt, &l.SystemBaseQty, &l.CountedBaseQty, &l.DiffBaseQty, &l.UnitCost); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	d.Lines = lines
	return &d, nil
}

func insertCountLinesTx(ctx context.Context, tx pgx.Tx, countID string, inputs []StockCountLineInput) error {
	if len(inputs) == 0 {
		return shared.BadRequest("Minimal 1 baris barang wajib diisi.")
	}
	for i, in := range inputs {
		uomID := in.UOMID
		if uomID == "" {
			if err := tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&uomID); err != nil {
				return shared.NotFound(fmt.Sprintf("Barang baris %d tidak ditemukan.", i+1))
			}
		}
		var countedAt *time.Time
		if in.CountedAt != nil && strings.TrimSpace(*in.CountedAt) != "" {
			t, err := time.Parse(time.RFC3339, strings.TrimSpace(*in.CountedAt))
			if err != nil {
				return shared.BadRequest(fmt.Sprintf("Format waktu hitung baris %d tidak valid (gunakan RFC3339).", i+1))
			}
			countedAt = &t
		}
		var countedPtr *string
		if in.CountedBaseQty != nil && strings.TrimSpace(*in.CountedBaseQty) != "" {
			cq, err := shared.ParseQty(*in.CountedBaseQty)
			if err != nil || cq.IsNegative() {
				return shared.BadRequest(fmt.Sprintf("Jumlah fisik baris %d tidak boleh negatif.", i+1))
			}
			s := shared.FormatQty(cq)
			countedPtr = &s
		}
		var ucPtr *string
		if in.UnitCost != nil && strings.TrimSpace(*in.UnitCost) != "" {
			uc, err := shared.ParseQty(*in.UnitCost)
			if err != nil || uc.IsNegative() {
				return shared.BadRequest(fmt.Sprintf("Harga pokok baris %d tidak valid.", i+1))
			}
			s := uc.StringFixed(6)
			ucPtr = &s
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_count_line (
				id, count_id, line_no, item_id, uom_id, batch_id, batch_no, expiry_date, serial_no,
				counted_at, counted_base_qty, unit_cost
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9, $10, $11::numeric, $12::numeric)
		`, shared.NewID("scl"), countID, i+1, in.ItemID, uomID, nullIfEmptyPtr(in.BatchID), nullIfEmptyPtr(in.BatchNo),
			nullIfEmptyPtr(in.ExpiryDate), nullIfEmptyPtr(in.SerialNo), countedAt, countedPtr, ucPtr); err != nil {
			return shared.Internal("Gagal menyimpan baris opname stok.", err)
		}
	}
	return nil
}

func (s *Service) ListStockCounts(ctx context.Context, actor *auth.Actor, f DocFilter) ([]StockCount, int, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := `WHERE branch_id = ANY($1)`
	args := []any{actor.AllowedBranchIDs("inventory:view")}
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
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM stock_count "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung opname stok.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM stock_count %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d", countCols, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar opname stok.", err)
	}
	defer rows.Close()
	out := []StockCount{}
	for rows.Next() {
		d, err := scanCount(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, nil
}

func (s *Service) GetStockCountByID(ctx context.Context, actor *auth.Actor, id string) (*StockCount, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := loadCountTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:view", d.BranchID); err != nil {
		return nil, err
	}
	if actor.ShouldHideCost("inventory:view") {
		for i := range d.Lines {
			d.Lines[i].UnitCost = nil
		}
	}
	return d, nil
}

func (s *Service) CreateStockCount(ctx context.Context, actor *auth.Actor, in StockCountInput, meta system.AuditMeta) (*StockCount, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	branchID, _, err := resolveWarehouseBranchTx(ctx, tx, in.WarehouseID)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:create", branchID); err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	postingDate := in.PostingDate
	if strings.TrimSpace(postingDate) == "" {
		postingDate = docDate
	}

	id := shared.NewID("scn")
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_count (id, branch_id, warehouse_id, doc_date, posting_date, is_blind, status, version, notes, created_by)
		VALUES ($1, $2, $3, $4::date, $5::date, $6, 'draft', 1, $7, $8)
	`, id, branchID, in.WarehouseID, docDate, postingDate, in.IsBlind, in.Notes, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat opname stok.", err)
	}
	if err := insertCountLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadCountTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_count_create", "stock_count", &out.ID, &out.BranchID, nil, out, "Buat draft opname stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit opname stok.", err)
	}
	return out, nil
}

func (s *Service) UpdateStockCount(ctx context.Context, actor *auth.Actor, id string, in StockCountInput, meta system.AuditMeta) (*StockCount, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanCount(tx.QueryRow(ctx, "SELECT "+countCols+" FROM stock_count WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen opname stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" && prev.Status != "counting" && prev.Status != "reviewed" {
		return nil, shared.Conflict("Opname yang sudah diposting atau dibatalkan tidak dapat diubah.")
	}
	docDate := prev.DocDate
	if strings.TrimSpace(in.DocDate) != "" {
		docDate = strings.TrimSpace(in.DocDate)
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_count SET doc_date = $2::date, posting_date = $3::date, is_blind = $4, notes = $5, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, postingDate, in.IsBlind, in.Notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui opname stok.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stock_count_line WHERE count_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama.", err)
	}
	if err := insertCountLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadCountTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_count_update", "stock_count", &out.ID, &out.BranchID, prev, out, "Ubah opname stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan opname stok.", err)
	}
	return out, nil
}

func (s *Service) PostStockCount(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*StockCount, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM stock_count WHERE id = $1`, id).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen opname stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:post", branchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("stock_count_post", id, fmt.Sprintf("%d", version))
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "stock_count_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached StockCount
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &cached, nil
		}
	}

	prev, err := scanCount(tx.QueryRow(ctx, "SELECT "+countCols+" FROM stock_count WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" && prev.Status != "counting" && prev.Status != "reviewed" {
		return nil, shared.Conflict("Opname tidak dapat diposting dari status " + prev.Status + ".")
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}
	doc, err := loadCountTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var varianceAcct string
	if s.journal != nil {
		varianceAcct, err = ResolveVarianceAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
	}

	postingAt := time.Now().UTC()
	var journalLines []LedgerJournalLine
	countedLines := 0

	for _, l := range doc.Lines {
		// AC-48: blank counted_base_qty means untouched (not zero).
		if l.CountedBaseQty == nil || strings.TrimSpace(*l.CountedBaseQty) == "" {
			continue
		}
		countedLines++
		countedQty, err := decimal.NewFromString(*l.CountedBaseQty)
		if err != nil {
			return nil, shared.BadRequest("Nilai jumlah fisik tidak valid.")
		}
		countedAt := postingAt
		if l.CountedAt != nil {
			countedAt = *l.CountedAt
		}

		// AC-04: compute book qty AT counted_at from stock_ledger.
		var bookQtyStr string
		if l.BatchID != nil && *l.BatchID != "" {
			err = tx.QueryRow(ctx, `
				SELECT COALESCE(sum(qty_delta), 0)::text
				FROM stock_ledger
				WHERE item_id = $1 AND warehouse_id = $2 AND batch_id = $3 AND posting_at <= $4
			`, l.ItemID, prev.WarehouseID, *l.BatchID, countedAt).Scan(&bookQtyStr)
		} else {
			err = tx.QueryRow(ctx, `
				SELECT COALESCE(sum(qty_delta), 0)::text
				FROM stock_ledger
				WHERE item_id = $1 AND warehouse_id = $2 AND posting_at <= $3
			`, l.ItemID, prev.WarehouseID, countedAt).Scan(&bookQtyStr)
		}
		if err != nil {
			return nil, shared.Internal("Gagal menghitung saldo buku saat waktu hitung.", err)
		}
		bookQty, _ := decimal.NewFromString(bookQtyStr)
		diffQty := countedQty.Sub(bookQty)

		if _, err := tx.Exec(ctx, `
			UPDATE stock_count_line
			SET system_base_qty = $2::numeric, diff_base_qty = $3::numeric, counted_at = $4
			WHERE id = $1
		`, l.ID, shared.FormatQty(bookQty), shared.FormatQty(diffQty), countedAt); err != nil {
			return nil, shared.Internal("Gagal memperbarui selisih opname.", err)
		}
		if diffQty.IsZero() {
			continue
		}

		var hasBatch, hasExpiry bool
		_ = tx.QueryRow(ctx, `SELECT has_batch, has_expiry FROM item WHERE id = $1`, l.ItemID).Scan(&hasBatch, &hasExpiry)

		unitCost := decimal.Zero
		if l.UnitCost != nil && *l.UnitCost != "" {
			unitCost, _ = decimal.NewFromString(*l.UnitCost)
		}
		if diffQty.IsPositive() {
			// Found batch requires expiryDate if has_expiry and unitCost (INV-06).
			if hasBatch && (l.BatchID == nil || *l.BatchID == "") {
				if l.BatchNo == nil || strings.TrimSpace(*l.BatchNo) == "" {
					return nil, shared.BadRequest("Nomor batch wajib diisi untuk temuan lebih stok barang berbatch.")
				}
				if hasExpiry && (l.ExpiryDate == nil || strings.TrimSpace(*l.ExpiryDate) == "") {
					return nil, shared.BadRequest("Tanggal kedaluwarsa wajib diisi untuk temuan batch baru.")
				}
				if unitCost.IsZero() {
					return nil, shared.BadRequest("Harga pokok wajib diisi untuk temuan lebih stok.")
				}
			}
		}

		var allocs []StockAllocation
		if hasBatch {
			allocs = append(allocs, StockAllocation{
				BatchID:    l.BatchID,
				BatchNo:    l.BatchNo,
				ExpiryDate: l.ExpiryDate,
				SerialNo:   l.SerialNo,
				BaseQty:    diffQty.Abs(),
			})
		}

		if diffQty.IsNegative() {
			var curQtyStr string
			if err := tx.QueryRow(ctx, `SELECT qty::text FROM stock_balance WHERE item_id = $1 AND warehouse_id = $2 FOR UPDATE`, l.ItemID, prev.WarehouseID).Scan(&curQtyStr); err == nil {
				curQty, _ := decimal.NewFromString(curQtyStr)
				newQty := curQty.Add(diffQty)
				if !newQty.IsNegative() {
					if _, err := ReleaseReservationsOnShortageTx(ctx, tx, actor, l.ItemID, prev.WarehouseID, newQty, meta); err != nil {
						return nil, err
					}
				}
			}
		}

		// A-15: untuk kelebihan barang tanpa batch/saldo yang sudah ada, gunakan HPP rata-rata saat ini bila biaya kosong.
		if diffQty.IsPositive() && unitCost.IsZero() && l.BatchNo == nil && l.SerialNo == nil {
			var curQtyStr, curValStr string
			if err := tx.QueryRow(ctx, `SELECT qty::text, value::text FROM stock_balance WHERE item_id = $1 AND warehouse_id = $2`, l.ItemID, prev.WarehouseID).Scan(&curQtyStr, &curValStr); err == nil {
				curQty, _ := decimal.NewFromString(curQtyStr)
				curVal, _ := decimal.NewFromString(curValStr)
				if curQty.IsPositive() && curVal.IsPositive() {
					unitCost = curVal.DivRound(curQty, 6)
				}
			}
		}

		res, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:           l.ItemID,
			WarehouseID:      prev.WarehouseID,
			BranchID:         prev.BranchID,
			PostingAt:        postingAt,
			PostingDate:      prev.PostingDate,
			SourceType:       "STOCK_COUNT",
			SourceID:         prev.ID,
			SourceLineID:     l.ID,
			QtyDelta:         diffQty,
			UnitCost:         unitCost,
			IsBonusSample:    false,
			BlockExpired:     false,
			AllowHoldQuality: true,
			Allocations:      allocs,
		})
		if err != nil {
			return nil, err
		}
		if s.journal != nil && !res.ValueDelta.IsZero() {
			stockAcct, err := ResolveStockAccountTx(ctx, tx, prev.WarehouseID)
			if err != nil {
				return nil, err
			}
			if res.ValueDelta.IsPositive() {
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: res.ValueDelta, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: res.ValueDelta},
				)
			} else {
				amt := res.ValueDelta.Abs()
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: amt, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: amt},
				)
			}
		}
	}
	if countedLines == 0 {
		return nil, shared.BadRequest("Isi minimal satu hitungan fisik sebelum memposting stok opname.")
	}

	number, err := system.NextDocNumberTx(ctx, tx, "STOCK_COUNT", prev.BranchID, prev.PostingDate)
	if err != nil {
		return nil, err
	}
	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_COUNT", prev.ID, "post", prev.PostingDate, "Opname stok "+number, false, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_count SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status opname stok.", err)
	}
	out, err := loadCountTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_count_post", "stock_count", &out.ID, &out.BranchID, prev, out, "Posting opname stok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting opname stok.", err)
	}
	return out, nil
}

func (s *Service) CancelStockCount(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*StockCount, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanCount(tx.QueryRow(ctx, "SELECT "+countCols+" FROM stock_count WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen opname stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "posted" {
		return nil, shared.Conflict("Hanya opname posted yang dapat dibatalkan.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate); err != nil {
		return nil, err
	}
	doc, err := loadCountTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var varianceAcct string
	if s.journal != nil {
		varianceAcct, err = ResolveVarianceAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
	}

	postingAt := time.Now().UTC()
	var journalLines []LedgerJournalLine
	for _, l := range doc.Lines {
		if l.DiffBaseQty == nil {
			continue
		}
		diffQty, _ := decimal.NewFromString(*l.DiffBaseQty)
		if diffQty.IsZero() {
			continue
		}
		revQty := diffQty.Neg()
		unitCost := decimal.Zero
		if l.UnitCost != nil && *l.UnitCost != "" {
			unitCost, _ = decimal.NewFromString(*l.UnitCost)
		}
		if revQty.IsPositive() && unitCost.IsZero() {
			var origCostStr string
			if err := tx.QueryRow(ctx, `
				SELECT unit_cost::text FROM stock_ledger
				WHERE source_type = 'STOCK_COUNT' AND source_id = $1 AND source_line_id = $2
				ORDER BY seq DESC LIMIT 1
			`, prev.ID, l.ID).Scan(&origCostStr); err == nil {
				unitCost, _ = decimal.NewFromString(origCostStr)
			}
		}
		var allocs []StockAllocation
		if l.BatchID != nil || (l.BatchNo != nil && *l.BatchNo != "") {
			allocs = append(allocs, StockAllocation{
				BatchID:    l.BatchID,
				BatchNo:    l.BatchNo,
				ExpiryDate: l.ExpiryDate,
				SerialNo:   l.SerialNo,
				BaseQty:    revQty.Abs(),
			})
		}
		// A-15: untuk kelebihan barang tanpa batch/saldo yang sudah ada, gunakan HPP rata-rata saat ini bila biaya kosong.
		if diffQty.IsPositive() && unitCost.IsZero() && l.BatchNo == nil && l.SerialNo == nil {
			var curQtyStr, curValStr string
			if err := tx.QueryRow(ctx, `SELECT qty::text, value::text FROM stock_balance WHERE item_id = $1 AND warehouse_id = $2`, l.ItemID, prev.WarehouseID).Scan(&curQtyStr, &curValStr); err == nil {
				curQty, _ := decimal.NewFromString(curQtyStr)
				curVal, _ := decimal.NewFromString(curValStr)
				if curQty.IsPositive() && curVal.IsPositive() {
					unitCost = curVal.DivRound(curQty, 6)
				}
			}
		}

		res, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:           l.ItemID,
			WarehouseID:      prev.WarehouseID,
			BranchID:         prev.BranchID,
			PostingAt:        postingAt,
			PostingDate:      prev.PostingDate,
			SourceType:       "STOCK_COUNT",
			SourceID:         prev.ID,
			SourceLineID:     l.ID,
			QtyDelta:         revQty,
			UnitCost:         unitCost,
			AllowHoldQuality: true,
			Allocations:      allocs,
		})
		if err != nil {
			return nil, err
		}
		if s.journal != nil && !res.ValueDelta.IsZero() {
			stockAcct, err := ResolveStockAccountTx(ctx, tx, prev.WarehouseID)
			if err != nil {
				return nil, err
			}
			if res.ValueDelta.IsPositive() {
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: res.ValueDelta, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: res.ValueDelta},
				)
			} else {
				amt := res.ValueDelta.Abs()
				journalLines = append(journalLines,
					LedgerJournalLine{AccountID: varianceAcct, BranchID: prev.BranchID, Debit: amt, Credit: decimal.Zero},
					LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: amt},
				)
			}
		}
	}

	if err := s.postJournalIfConfigured(ctx, tx, actor, "STOCK_COUNT", prev.ID, "reverse", prev.PostingDate, "Batal opname stok: "+reason, false, journalLines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_count SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan opname stok.", err)
	}
	out, err := loadCountTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_count_cancel", "stock_count", &out.ID, &out.BranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan opname stok.", err)
	}
	return out, nil
}
