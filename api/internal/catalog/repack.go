package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// RepackOrder represents a repack/assembly/disassembly document without a work order (MFG-07).
type RepackOrder struct {
	ID            string       `json:"id"`
	Number        *string      `json:"number"`
	BranchID      string       `json:"branchId"`
	DocDate       string       `json:"docDate"`
	PostingDate   string       `json:"postingDate"`
	TotalInValue  string       `json:"totalInValue,omitempty"`
	TotalOutValue string       `json:"totalOutValue,omitempty"`
	Status        string       `json:"status"` // draft | posted | cancelled
	Version       int          `json:"version"`
	Notes         *string      `json:"notes"`
	CancelReason  *string      `json:"cancelReason"`
	CreatedBy     string       `json:"createdBy"`
	PostedBy      *string      `json:"postedBy"`
	PostedAt      *time.Time   `json:"postedAt"`
	CancelledBy   *string      `json:"cancelledBy"`
	CancelledAt   *time.Time   `json:"cancelledAt"`
	CreatedAt     time.Time    `json:"createdAt"`
	UpdatedAt     time.Time    `json:"updatedAt"`
	Lines         []RepackLine `json:"lines"`
}

// RepackLine represents one input (consumed from stock) or output (received into stock) line.
type RepackLine struct {
	ID            string  `json:"id"`
	RepackID      string  `json:"repackId"`
	LineNo        int     `json:"lineNo"`
	Direction     string  `json:"direction"` // in | out
	ItemID        string  `json:"itemId"`
	ItemSKU       string  `json:"itemSku"`
	ItemName      string  `json:"itemName"`
	WarehouseID   string  `json:"warehouseId"`
	WarehouseCode string  `json:"warehouseCode"`
	UOMID         string  `json:"uomId"`
	UOMCode       string  `json:"uomCode"`
	Qty           string  `json:"qty"`
	BaseQty       string  `json:"baseQty"`
	UnitCost      string  `json:"unitCost,omitempty"`
	ValueAmount   string  `json:"valueAmount,omitempty"`
	BatchNo       *string `json:"batchNo"`
	ExpiryDate    *string `json:"expiryDate"`
	SerialNo      *string `json:"serialNo"`
}

// RepackLineInput holds input for creating or updating a repack line.
type RepackLineInput struct {
	Direction   string `json:"direction"`
	ItemID      string `json:"itemId"`
	WarehouseID string `json:"warehouseId"`
	UOMID       string `json:"uomId"`
	Qty         string `json:"qty"`
	BatchNo     string `json:"batchNo"`
	ExpiryDate  string `json:"expiryDate"`
	SerialNo    string `json:"serialNo"`
}

// CreateRepackInput holds fields for creating a draft repack order (MFG-07).
type CreateRepackInput struct {
	BranchID    string            `json:"branchId"`
	DocDate     string            `json:"docDate"`
	PostingDate string            `json:"postingDate"`
	Notes       string            `json:"notes"`
	Lines       []RepackLineInput `json:"lines"`
}

// UpdateRepackInput holds fields for updating a draft repack order (MFG-07).
type UpdateRepackInput struct {
	Version     int               `json:"version"`
	DocDate     string            `json:"docDate"`
	PostingDate string            `json:"postingDate"`
	Notes       string            `json:"notes"`
	Lines       []RepackLineInput `json:"lines"`
}

// RepackFilter filters ListRepacks.
type RepackFilter struct {
	BranchID string
	Status   string
}

func validateRepackLines(lines []RepackLineInput) error {
	if len(lines) < 2 {
		return shared.BadRequest("Repack minimal membutuhkan 1 baris bahan (in) dan 1 baris hasil (out).")
	}
	hasIn := false
	hasOut := false
	for _, l := range lines {
		dir := strings.TrimSpace(l.Direction)
		if dir != "in" && dir != "out" {
			return shared.BadRequest("Arah baris repack harus 'in' atau 'out'.")
		}
		if dir == "in" {
			hasIn = true
		} else {
			hasOut = true
		}
		if strings.TrimSpace(l.ItemID) == "" || strings.TrimSpace(l.WarehouseID) == "" || strings.TrimSpace(l.UOMID) == "" {
			return shared.BadRequest("Barang, gudang, dan satuan wajib diisi pada setiap baris repack.")
		}
		q, err := shared.ParseQty(l.Qty)
		if err != nil || !q.IsPositive() {
			return shared.BadRequest("Kuantitas baris repack harus lebih dari 0.")
		}
	}
	if !hasIn || !hasOut {
		return shared.BadRequest("Repack minimal membutuhkan 1 baris bahan (in) dan 1 baris hasil (out).")
	}
	return nil
}

func (s *Service) insertRepackLinesTx(ctx context.Context, tx pgx.Tx, repackID, branchID string, lines []RepackLineInput) error {
	for idx, l := range lines {
		dir := strings.TrimSpace(l.Direction)
		itemID := strings.TrimSpace(l.ItemID)
		whID := strings.TrimSpace(l.WarehouseID)
		uomID := strings.TrimSpace(l.UOMID)

		var whBranchID string
		if err := tx.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1`, whID).Scan(&whBranchID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return shared.NotFound("Gudang tidak ditemukan: " + whID)
			}
			return shared.Internal("Gagal memeriksa gudang.", err)
		}
		if whBranchID != branchID {
			return shared.BadRequest("Gudang pada baris repack harus berasal dari cabang yang sama dengan dokumen.")
		}

		qty, err := shared.ParseQty(l.Qty)
		if err != nil || !qty.IsPositive() {
			return shared.BadRequest("Kuantitas baris repack harus lebih dari 0.")
		}
		factor, err := resolveConversionFactorTx(ctx, tx, itemID, uomID)
		if err != nil {
			return err
		}
		baseQty := qty.Mul(factor).Round(6)

		if _, err := tx.Exec(ctx, `
			INSERT INTO repack_line (
				id, repack_id, line_no, direction, item_id, warehouse_id, uom_id,
				qty, base_qty, unit_cost, value_amount, batch_no, expiry_date, serial_no
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7,
				$8::numeric, $9::numeric, 0.000000, 0.00, $10, $11::date, $12
			)
		`, shared.NewID("rpl"), repackID, idx+1, dir, itemID, whID, uomID,
			shared.FormatQty(qty), shared.FormatQty(baseQty),
			emptyToNil(l.BatchNo), emptyToNil(l.ExpiryDate), emptyToNil(l.SerialNo)); err != nil {
			if isForeignKeyViolation(err) {
				return shared.BadRequest("Referensi barang, gudang, atau satuan tidak valid.")
			}
			return shared.Internal("Gagal menyimpan baris repack.", err)
		}
	}
	return nil
}

func (s *Service) getRepackWithQuerier(ctx context.Context, q rowQuerier, id string) (*RepackOrder, error) {
	var r RepackOrder
	err := q.QueryRow(ctx, `
		SELECT id, number, branch_id, doc_date::text, posting_date::text,
		       total_in_value::text, total_out_value::text, status, version,
		       notes, cancel_reason, created_by, posted_by, posted_at,
		       cancelled_by, cancelled_at, created_at, updated_at
		FROM repack_order
		WHERE id = $1
	`, id).Scan(
		&r.ID, &r.Number, &r.BranchID, &r.DocDate, &r.PostingDate,
		&r.TotalInValue, &r.TotalOutValue, &r.Status, &r.Version,
		&r.Notes, &r.CancelReason, &r.CreatedBy, &r.PostedBy, &r.PostedAt,
		&r.CancelledBy, &r.CancelledAt, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen repack tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen repack.", err)
	}

	rows, err := q.Query(ctx, `
		SELECT l.id, l.repack_id, l.line_no, l.direction, l.item_id, i.sku, i.name,
		       l.warehouse_id, w.code, l.uom_id, u.code,
		       l.qty::text, l.base_qty::text, l.unit_cost::text, l.value_amount::text,
		       l.batch_no, l.expiry_date::text, l.serial_no
		FROM repack_line l
		JOIN item i ON i.id = l.item_id
		JOIN warehouse w ON w.id = l.warehouse_id
		JOIN uom u ON u.id = l.uom_id
		WHERE l.repack_id = $1
		ORDER BY l.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris repack.", err)
	}
	defer rows.Close()

	r.Lines = []RepackLine{}
	for rows.Next() {
		var l RepackLine
		if err := rows.Scan(
			&l.ID, &l.RepackID, &l.LineNo, &l.Direction, &l.ItemID, &l.ItemSKU, &l.ItemName,
			&l.WarehouseID, &l.WarehouseCode, &l.UOMID, &l.UOMCode,
			&l.Qty, &l.BaseQty, &l.UnitCost, &l.ValueAmount,
			&l.BatchNo, &l.ExpiryDate, &l.SerialNo,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris repack.", err)
		}
		r.Lines = append(r.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris repack.", err)
	}
	return &r, nil
}

// ListRepacks lists repack orders visible to the actor (MFG-07).
func scrubRepackCost(actor *auth.Actor, r *RepackOrder) {
	if actor.ShouldHideCost("inventory:view") {
		r.TotalInValue, r.TotalOutValue = "", ""
		for i := range r.Lines {
			r.Lines[i].UnitCost, r.Lines[i].ValueAmount = "", ""
		}
	}
}

func (s *Service) ListRepacks(ctx context.Context, actor *auth.Actor, f RepackFilter) ([]RepackOrder, error) {
	if err := auth.Authorize(actor, "inventory:view", strings.TrimSpace(f.BranchID)); err != nil {
		return nil, err
	}
	conds := []string{"branch_id = ANY($1)"}
	args := []any{actor.AllowedBranchIDs("inventory:view")}
	idx := 2
	if v := strings.TrimSpace(f.BranchID); v != "" {
		conds = append(conds, fmt.Sprintf("branch_id = $%d", idx))
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.Status); v != "" {
		conds = append(conds, fmt.Sprintf("status = $%d", idx))
		args = append(args, v)
		idx++
	}

	sql := `
		SELECT id, number, branch_id, doc_date::text, posting_date::text,
		       total_in_value::text, total_out_value::text, status, version,
		       notes, cancel_reason, created_by, posted_by, posted_at,
		       cancelled_by, cancelled_at, created_at, updated_at
		FROM repack_order
		WHERE ` + strings.Join(conds, " AND ") + `
		ORDER BY doc_date DESC, created_at DESC
	`
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar repack.", err)
	}
	defer rows.Close()

	out := []RepackOrder{}
	for rows.Next() {
		var r RepackOrder
		if err := rows.Scan(
			&r.ID, &r.Number, &r.BranchID, &r.DocDate, &r.PostingDate,
			&r.TotalInValue, &r.TotalOutValue, &r.Status, &r.Version,
			&r.Notes, &r.CancelReason, &r.CreatedBy, &r.PostedBy, &r.PostedAt,
			&r.CancelledBy, &r.CancelledAt, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai dokumen repack.", err)
		}
		r.Lines = []RepackLine{}
		scrubRepackCost(actor, &r)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca daftar repack.", err)
	}
	return out, nil
}

// GetRepack retrieves a repack order with its lines and checks branch access (MFG-07).
func (s *Service) GetRepack(ctx context.Context, actor *auth.Actor, id string) (*RepackOrder, error) {
	if err := auth.Authorize(actor, "inventory:view", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID repack wajib diisi.")
	}
	r, err := s.getRepackWithQuerier(ctx, s.pool, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:view", r.BranchID); err != nil {
		return nil, err
	}
	scrubRepackCost(actor, r)
	return r, nil
}

// CreateRepack creates a new draft repack order (MFG-07).
func (s *Service) CreateRepack(ctx context.Context, actor *auth.Actor, in CreateRepackInput, meta system.AuditMeta) (*RepackOrder, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "inventory:create", in.BranchID); err != nil {
		return nil, err
	}
	if in.BranchID == "" {
		return nil, shared.BadRequest("Cabang wajib dipilih.")
	}
	if err := validateRepackLines(in.Lines); err != nil {
		return nil, err
	}
	docDate := strings.TrimSpace(in.DocDate)
	if docDate == "" {
		docDate = shared.TodayDate(shared.DefaultTimezone)
	}
	postingDate := strings.TrimSpace(in.PostingDate)
	if postingDate == "" {
		postingDate = docDate
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("rpk")
	if _, err := tx.Exec(ctx, `
		INSERT INTO repack_order (id, branch_id, doc_date, posting_date, status, version, notes, created_by)
		VALUES ($1, $2, $3::date, $4::date, 'draft', 1, $5, $6)
	`, id, in.BranchID, docDate, postingDate, emptyToNil(in.Notes), actor.ID); err != nil {
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Cabang tidak valid.")
		}
		return nil, shared.Internal("Gagal membuat dokumen repack.", err)
	}

	if err := s.insertRepackLinesTx(ctx, tx, id, in.BranchID, in.Lines); err != nil {
		return nil, err
	}

	r, err := s.getRepackWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "repack_create", "repack_order", &r.ID, &r.BranchID, nil, r, "Buat dokumen repack", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan dokumen repack.", err)
	}
	return r, nil
}

// UpdateRepack updates a draft repack order with optimistic locking (MFG-07).
func (s *Service) UpdateRepack(ctx context.Context, actor *auth.Actor, id string, in UpdateRepackInput, meta system.AuditMeta) (*RepackOrder, error) {
	if err := auth.Authorize(actor, "inventory:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID repack wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := s.getRepackWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchAccess(actor, before.BranchID); err != nil {
		return nil, err
	}
	if before.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen repack berstatus draft yang dapat diubah.")
	}
	if in.Version > 0 && in.Version != before.Version {
		return nil, shared.Conflict("Versi dokumen telah berubah. Muat ulang halaman sebelum menyimpan.")
	}

	docDate := strings.TrimSpace(in.DocDate)
	if docDate == "" {
		docDate = before.DocDate
	}
	postingDate := strings.TrimSpace(in.PostingDate)
	if postingDate == "" {
		postingDate = before.PostingDate
	}
	notes := before.Notes
	if in.Notes != "" {
		notes = emptyToNil(in.Notes)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE repack_order
		SET doc_date = $2::date, posting_date = $3::date, notes = $4, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, postingDate, notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui dokumen repack.", err)
	}

	if in.Lines != nil {
		if err := validateRepackLines(in.Lines); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM repack_line WHERE repack_id = $1`, id); err != nil {
			return nil, shared.Internal("Gagal menghapus baris repack lama.", err)
		}
		if err := s.insertRepackLinesTx(ctx, tx, id, before.BranchID, in.Lines); err != nil {
			return nil, err
		}
	}

	after, err := s.getRepackWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "repack_update", "repack_order", &after.ID, &after.BranchID, before, after, "Ubah dokumen repack", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan repack.", err)
	}
	return after, nil
}

func buildLineAllocation(l RepackLine, baseQty decimal.Decimal) []inventory.StockAllocation {
	if (l.BatchNo == nil || strings.TrimSpace(*l.BatchNo) == "") && (l.SerialNo == nil || strings.TrimSpace(*l.SerialNo) == "") {
		return nil
	}
	return []inventory.StockAllocation{
		{
			BatchNo:    l.BatchNo,
			ExpiryDate: l.ExpiryDate,
			SerialNo:   l.SerialNo,
			BaseQty:    baseQty,
		},
	}
}

// PostRepack atomically consumes all direction='in' lines at moving-average cost and distributes
// the exact total input value across direction='out' lines by base_qty proportion with remainder on the last line
// so that total_out_value == total_in_value (MFG-07, INV-T04, INV-T05, INV-T06).
func (s *Service) PostRepack(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*RepackOrder, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID repack wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	reqHash := hashParts("repack_post", id, fmt.Sprintf("%d", version))
	cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "repack_post", actor.ID, reqHash)
	if err != nil {
		return nil, err
	}
	if !claimed && len(cached) > 0 {
		var r RepackOrder
		if err := json.Unmarshal(cached, &r); err == nil {
			if err := requireBranchAccess(actor, r.BranchID); err != nil {
				return nil, err
			}
			return &r, nil
		}
	}

	// Lock header row first.
	var curStatus, branchID, postingDate string
	var curVersion int
	err = tx.QueryRow(ctx, `
		SELECT status, branch_id, posting_date::text, version
		FROM repack_order
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&curStatus, &branchID, &postingDate, &curVersion)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen repack tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen repack.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if curStatus != "draft" {
		return nil, shared.Conflict("Hanya dokumen repack berstatus draft yang dapat diposting.")
	}
	if version > 0 && version != curVersion {
		return nil, shared.Conflict("Versi dokumen telah berubah. Muat ulang halaman sebelum posting.")
	}

	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	doc, err := s.getRepackWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}

	var inLines, outLines []RepackLine
	for _, l := range doc.Lines {
		if l.Direction == "in" {
			inLines = append(inLines, l)
		} else {
			outLines = append(outLines, l)
		}
	}
	if len(inLines) == 0 || len(outLines) == 0 {
		return nil, shared.BadRequest("Repack minimal membutuhkan 1 baris bahan (in) dan 1 baris hasil (out).")
	}

	postingAt := time.Now().UTC()

	// Sort in lines deterministically to prevent deadlocks when locking stock_balance.
	sort.Slice(inLines, func(i, j int) bool {
		if inLines[i].ItemID != inLines[j].ItemID {
			return inLines[i].ItemID < inLines[j].ItemID
		}
		if inLines[i].WarehouseID != inLines[j].WarehouseID {
			return inLines[i].WarehouseID < inLines[j].WarehouseID
		}
		return inLines[i].LineNo < inLines[j].LineNo
	})

	totalInValue := decimal.Zero
	for _, l := range inLines {
		baseQty, err := decimal.NewFromString(l.BaseQty)
		if err != nil || !baseQty.IsPositive() {
			return nil, shared.Internal("Kuantitas dasar baris bahan repack tidak valid.", err)
		}
		res, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:       l.ItemID,
			WarehouseID:  l.WarehouseID,
			BranchID:     branchID,
			PostingAt:    postingAt,
			PostingDate:  postingDate,
			SourceType:   "repack",
			SourceID:     id,
			SourceLineID: l.ID,
			QtyDelta:     baseQty.Neg(),
			Allocations:  buildLineAllocation(l, baseQty),
		})
		if err != nil {
			return nil, err
		}
		lineVal := res.ValueDelta.Abs()
		totalInValue = totalInValue.Add(lineVal)
		if _, err := tx.Exec(ctx, `
			UPDATE repack_line
			SET unit_cost = $2::numeric, value_amount = $3::numeric
			WHERE id = $1
		`, l.ID, res.UnitCost.StringFixed(6), shared.FormatMoney(lineVal)); err != nil {
			return nil, shared.Internal("Gagal memperbarui nilai baris bahan repack.", err)
		}
	}

	// Calculate proportional allocation across outLines by baseQty, remainder on last line.
	totalOutBaseQty := decimal.Zero
	outBaseQtys := make([]decimal.Decimal, len(outLines))
	for i, l := range outLines {
		bq, err := decimal.NewFromString(l.BaseQty)
		if err != nil || !bq.IsPositive() {
			return nil, shared.Internal("Kuantitas dasar baris hasil repack tidak valid.", err)
		}
		outBaseQtys[i] = bq
		totalOutBaseQty = totalOutBaseQty.Add(bq)
	}

	type outWorkItem struct {
		line       RepackLine
		baseQty    decimal.Decimal
		valueAlloc decimal.Decimal
	}
	workOut := make([]outWorkItem, len(outLines))
	remaining := totalInValue
	totalOutValue := decimal.Zero
	for i, l := range outLines {
		var alloc decimal.Decimal
		if i == len(outLines)-1 {
			alloc = remaining
		} else {
			alloc = shared.RoundMoney(totalInValue.Mul(outBaseQtys[i]).DivRound(totalOutBaseQty, 12))
			remaining = remaining.Sub(alloc)
		}
		totalOutValue = totalOutValue.Add(alloc)
		workOut[i] = outWorkItem{line: l, baseQty: outBaseQtys[i], valueAlloc: alloc}
	}

	// Sort output lines deterministically for deadlock-free locking.
	sort.Slice(workOut, func(i, j int) bool {
		if workOut[i].line.ItemID != workOut[j].line.ItemID {
			return workOut[i].line.ItemID < workOut[j].line.ItemID
		}
		if workOut[i].line.WarehouseID != workOut[j].line.WarehouseID {
			return workOut[i].line.WarehouseID < workOut[j].line.WarehouseID
		}
		return workOut[i].line.LineNo < workOut[j].line.LineNo
	})

	for _, w := range workOut {
		val := w.valueAlloc
		res, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:        w.line.ItemID,
			WarehouseID:   w.line.WarehouseID,
			BranchID:      branchID,
			PostingAt:     postingAt,
			PostingDate:   postingDate,
			SourceType:    "repack",
			SourceID:      id,
			SourceLineID:  w.line.ID,
			QtyDelta:      w.baseQty,
			ValueDelta:    &val,
			IsBonusSample: val.IsZero(),
			Allocations:   buildLineAllocation(w.line, w.baseQty),
		})
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE repack_line
			SET unit_cost = $2::numeric, value_amount = $3::numeric
			WHERE id = $1
		`, w.line.ID, res.UnitCost.StringFixed(6), shared.FormatMoney(val)); err != nil {
			return nil, shared.Internal("Gagal memperbarui nilai baris hasil repack.", err)
		}
	}

	docNum, err := system.NextDocNumberTx(ctx, tx, "repack", branchID, postingDate)
	if err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE repack_order
		SET number = $2,
		    total_in_value = $3::numeric,
		    total_out_value = $4::numeric,
		    status = 'posted',
		    version = version + 1,
		    posted_by = $5,
		    posted_at = now(),
		    updated_at = now()
		WHERE id = $1
	`, id, docNum, shared.FormatMoney(totalInValue), shared.FormatMoney(totalOutValue), actor.ID); err != nil {
		return nil, shared.Internal("Gagal memposting dokumen repack.", err)
	}

	after, err := s.getRepackWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "repack_post", "repack_order", &after.ID, &after.BranchID, map[string]any{"status": "draft"}, after, "Posting dokumen repack", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}

	if body, err := json.Marshal(after); err == nil {
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, body); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting repack.", err)
	}
	return after, nil
}

// CancelRepack cancels a draft or posted repack order (MFG-07).
// Posted repacks require an open period and reverse all stock ledger movements.
func (s *Service) CancelRepack(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*RepackOrder, error) {
	if err := auth.Authorize(actor, "inventory:cancel", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	reason = strings.TrimSpace(reason)
	if id == "" {
		return nil, shared.BadRequest("ID repack wajib diisi.")
	}
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := s.getRepackWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchAccess(actor, before.BranchID); err != nil {
		return nil, err
	}
	if before.Status == "cancelled" {
		return nil, shared.Conflict("Dokumen repack sudah dibatalkan.")
	}
	if version > 0 && version != before.Version {
		return nil, shared.Conflict("Versi dokumen telah berubah. Muat ulang halaman sebelum membatalkan.")
	}

	if before.Status == "posted" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, before.PostingDate); err != nil {
			return nil, err
		}

		// Load original stock_ledger IDs per source_line_id for reverses_id linkage.
		ledgerByLine := map[string]string{}
		rows, err := tx.Query(ctx, `
			SELECT id, source_line_id
			FROM stock_ledger
			WHERE source_type = 'repack' AND source_id = $1 AND reverses_id IS NULL
			ORDER BY posting_at ASC, id ASC
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca buku stok repack.", err)
		}
		for rows.Next() {
			var lid, lineID string
			if err := rows.Scan(&lid, &lineID); err != nil {
				rows.Close()
				return nil, shared.Internal("Gagal memindai buku stok repack.", err)
			}
			ledgerByLine[lineID] = lid
		}
		rows.Close()

		// Reverse order: first take out 'out' lines, then restore 'in' lines.
		var outLines, inLines []RepackLine
		for _, l := range before.Lines {
			if l.Direction == "out" {
				outLines = append(outLines, l)
			} else {
				inLines = append(inLines, l)
			}
		}
		sortLines := func(ls []RepackLine) {
			sort.Slice(ls, func(i, j int) bool {
				if ls[i].ItemID != ls[j].ItemID {
					return ls[i].ItemID < ls[j].ItemID
				}
				if ls[i].WarehouseID != ls[j].WarehouseID {
					return ls[i].WarehouseID < ls[j].WarehouseID
				}
				return ls[i].LineNo < ls[j].LineNo
			})
		}
		sortLines(outLines)
		sortLines(inLines)

		postingAt := time.Now().UTC()

		for _, l := range outLines {
			baseQty, _ := decimal.NewFromString(l.BaseQty)
			val, _ := decimal.NewFromString(l.ValueAmount)
			negVal := val.Neg()
			var revID *string
			if lid, ok := ledgerByLine[l.ID]; ok {
				revID = &lid
			}
			if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
				ItemID:       l.ItemID,
				WarehouseID:  l.WarehouseID,
				BranchID:     before.BranchID,
				PostingAt:    postingAt,
				PostingDate:  before.PostingDate,
				SourceType:   "repack_cancel",
				SourceID:     id,
				SourceLineID: l.ID,
				QtyDelta:     baseQty.Neg(),
				ValueDelta:   &negVal,
				ReversesID:   revID,
				Allocations:  buildLineAllocation(l, baseQty),
			}); err != nil {
				return nil, err
			}
		}

		for _, l := range inLines {
			baseQty, _ := decimal.NewFromString(l.BaseQty)
			val, _ := decimal.NewFromString(l.ValueAmount)
			var revID *string
			if lid, ok := ledgerByLine[l.ID]; ok {
				revID = &lid
			}
			if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
				ItemID:        l.ItemID,
				WarehouseID:   l.WarehouseID,
				BranchID:      before.BranchID,
				PostingAt:     postingAt,
				PostingDate:   before.PostingDate,
				SourceType:    "repack_cancel",
				SourceID:      id,
				SourceLineID:  l.ID,
				QtyDelta:      baseQty,
				ValueDelta:    &val,
				IsBonusSample: val.IsZero(),
				ReversesID:    revID,
				Allocations:   buildLineAllocation(l, baseQty),
			}); err != nil {
				return nil, err
			}
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE repack_order
		SET status = 'cancelled',
		    cancel_reason = $2,
		    cancelled_by = $3,
		    cancelled_at = now(),
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan dokumen repack.", err)
	}

	after, err := s.getRepackWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "repack_cancel", "repack_order", &after.ID, &after.BranchID, before, after, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan repack.", err)
	}
	return after, nil
}
