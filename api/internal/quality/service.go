package quality

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/manufacturing"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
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
	d = strings.TrimSpace(d)
	if d == "" {
		return shared.TodayDate(shared.DefaultTimezone)
	}
	return d
}

func parsePostingAt(postingDate string) time.Time {
	t, err := shared.ResolvePostingAt(defaultDate(postingDate), shared.DefaultTimezone)
	if err != nil {
		return shared.NowFunc().UTC()
	}
	return t
}

func parsePosDec(s, field string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil || !d.IsPositive() {
		return decimal.Zero, shared.BadRequest(field + " harus angka positif.")
	}
	return d, nil
}

func parseNonNegDec(s, field string) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero, nil
	}
	d, err := decimal.NewFromString(s)
	if err != nil || d.IsNegative() {
		return decimal.Zero, shared.BadRequest(field + " tidak boleh negatif.")
	}
	return d, nil
}

func fmtMoney(d decimal.Decimal) string { return d.Round(2).StringFixed(2) }
func fmtQty(d decimal.Decimal) string   { return d.Round(6).StringFixed(6) }

func authorizeAny(actor *auth.Actor, branchID string, perms ...string) error {
	var lastErr error
	for _, p := range perms {
		if err := auth.Authorize(actor, p, branchID); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return lastErr
}

// --- Quality Inspection (MFG-09, INV-16) ---

type QCParameter struct {
	Name     string `json:"name"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	Passed   bool   `json:"passed"`
}

type QualityInspection struct {
	ID                string        `json:"id"`
	DocNo             string        `json:"docNo"`
	BranchID          string        `json:"branchId"`
	SourceType        string        `json:"sourceType"`
	SourceID          string        `json:"sourceId"`
	SourceDocNo       string        `json:"sourceDocNo"`
	ItemID            string        `json:"itemId"`
	ItemSKU           string        `json:"itemSku"`
	ItemName          string        `json:"itemName"`
	BatchID           *string       `json:"batchId"`
	BatchNo           *string       `json:"batchNo"`
	WarehouseID       string        `json:"warehouseId"`
	TargetWarehouseID *string       `json:"targetWarehouseId"`
	Qty               string        `json:"qty"`
	UnitCost          string        `json:"unitCost"`
	Status            string        `json:"status"`
	InspectorName     string        `json:"inspectorName"`
	InspectionDate    string        `json:"inspectionDate"`
	Parameters        []QCParameter `json:"parameters"`
	Notes             string        `json:"notes"`
	DecisionReason    string        `json:"decisionReason,omitempty"`
	Version           int           `json:"version"`
	CreatedAt         time.Time     `json:"createdAt"`
	UpdatedAt         time.Time     `json:"updatedAt"`
}

type CreateQIInput struct {
	BranchID          string        `json:"branchId"`
	SourceType        string        `json:"sourceType"`
	SourceID          string        `json:"sourceId"`
	SourceDocNo       string        `json:"sourceDocNo"`
	ItemID            string        `json:"itemId"`
	BatchID           *string       `json:"batchId"`
	WarehouseID       string        `json:"warehouseId"`
	TargetWarehouseID *string       `json:"targetWarehouseId"`
	Qty               string        `json:"qty"`
	UnitCost          string        `json:"unitCost"`
	InspectionDate    string        `json:"inspectionDate"`
	InspectorName     string        `json:"inspectorName"`
	Parameters        []QCParameter `json:"parameters"`
	Notes             string        `json:"notes"`
}

type DecideQIInput struct {
	Decision      string        `json:"decision"`
	PostingDate   string        `json:"postingDate"`
	InspectorName string        `json:"inspectorName"`
	Parameters    []QCParameter `json:"parameters"`
	Reason        string        `json:"reason"`
}

func scanQI(row pgx.Row) (QualityInspection, error) {
	var qi QualityInspection
	var paramsRaw []byte
	err := row.Scan(
		&qi.ID, &qi.DocNo, &qi.BranchID, &qi.SourceType, &qi.SourceID, &qi.SourceDocNo,
		&qi.ItemID, &qi.ItemSKU, &qi.ItemName, &qi.BatchID, &qi.BatchNo,
		&qi.WarehouseID, &qi.TargetWarehouseID, &qi.Qty, &qi.UnitCost,
		&qi.Status, &qi.InspectorName, &qi.InspectionDate, &paramsRaw,
		&qi.Notes, &qi.DecisionReason, &qi.Version, &qi.CreatedAt, &qi.UpdatedAt,
	)
	if err == nil && len(paramsRaw) > 0 {
		_ = json.Unmarshal(paramsRaw, &qi.Parameters)
	}
	if qi.Parameters == nil {
		qi.Parameters = []QCParameter{}
	}
	return qi, err
}

const qiSelect = `
	SELECT qi.id, qi.doc_no, qi.branch_id, qi.source_type, qi.source_id, qi.source_doc_no,
	       qi.item_id, i.sku, i.name, qi.batch_id, b.batch_no,
	       qi.warehouse_id, qi.target_warehouse_id, qi.qty::text, qi.unit_cost::text,
	       qi.status, qi.inspector_name, qi.inspection_date::text, qi.parameters,
	       qi.notes, qi.decision_reason, qi.version, qi.created_at, qi.updated_at
	FROM quality_inspection qi
	JOIN item i ON i.id = qi.item_id
	LEFT JOIN batch b ON b.id = qi.batch_id
`

func (s *Service) ListInspections(ctx context.Context, actor *auth.Actor, branchID, sourceType, status, batchID, itemID string, limit, offset int) ([]QualityInspection, int, error) {
	if err := authorizeAny(actor, branchID, "production:view", "goods_receipts:view", "inventory:view"); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if branchID != "" {
		where = append(where, "qi.branch_id = $"+itoa(idx))
		args = append(args, branchID)
		idx++
	} else {
		where = append(where, "qi.branch_id = ANY($"+itoa(idx)+")")
		args = append(args, actor.BranchIDs)
		idx++
	}
	if sourceType != "" {
		where = append(where, "qi.source_type = $"+itoa(idx))
		args = append(args, sourceType)
		idx++
	}
	if status != "" {
		where = append(where, "qi.status = $"+itoa(idx))
		args = append(args, status)
		idx++
	}
	if batchID != "" {
		where = append(where, "qi.batch_id = $"+itoa(idx))
		args = append(args, batchID)
		idx++
	}
	if itemID != "" {
		where = append(where, "qi.item_id = $"+itoa(idx))
		args = append(args, itemID)
		idx++
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM quality_inspection qi WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, qiSelect+` WHERE `+cond+` ORDER BY qi.created_at DESC LIMIT $`+itoa(idx)+` OFFSET $`+itoa(idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []QualityInspection{}
	for rows.Next() {
		qi, err := scanQI(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, qi)
	}
	return out, total, rows.Err()
}

func (s *Service) GetInspection(ctx context.Context, actor *auth.Actor, id string) (*QualityInspection, error) {
	qi, err := scanQI(s.pool.QueryRow(ctx, qiSelect+` WHERE qi.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Dokumen inspeksi mutu tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := authorizeAny(actor, qi.BranchID, "production:view", "goods_receipts:view", "inventory:view"); err != nil {
		return nil, err
	}
	return &qi, nil
}

func (s *Service) CreateInspection(ctx context.Context, actor *auth.Actor, in CreateQIInput, meta system.AuditMeta) (*QualityInspection, error) {
	if err := authorizeAny(actor, in.BranchID, "production:create", "goods_receipts:post", "inventory:post"); err != nil {
		return nil, err
	}
	if in.SourceType != "goods_receipt" && in.SourceType != "production_output" {
		return nil, shared.BadRequest("sourceType harus 'goods_receipt' atau 'production_output'.")
	}
	qty, err := parsePosDec(in.Qty, "qty")
	if err != nil {
		return nil, err
	}
	unitCost, err := parseNonNegDec(in.UnitCost, "unitCost")
	if err != nil {
		return nil, err
	}
	if in.Parameters == nil {
		in.Parameters = []QCParameter{}
	}
	paramsBytes, _ := json.Marshal(in.Parameters)
	pDate := defaultDate(in.InspectionDate)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := validateInspectionSourceTx(ctx, tx, &in, qty); err != nil {
		return nil, err
	}
	docNo, err := accounting.NextDocNumberTx(ctx, tx, "QI", in.BranchID, pDate, "QI")
	if err != nil {
		return nil, err
	}
	id := shared.NewID("qi")
	targetWH := in.TargetWarehouseID
	if targetWH == nil || strings.TrimSpace(*targetWH) == "" {
		whCopy := in.WarehouseID
		targetWH = &whCopy
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO quality_inspection (
			id, doc_no, branch_id, source_type, source_id, source_doc_no,
			item_id, batch_id, warehouse_id, target_warehouse_id,
			qty, unit_cost, status, inspector_name, inspection_date, parameters, notes, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'draft',$13,$14,$15,$16,$17)
	`, id, docNo, in.BranchID, in.SourceType, in.SourceID, strings.TrimSpace(in.SourceDocNo),
		in.ItemID, in.BatchID, in.WarehouseID, targetWH,
		fmtQty(qty), fmtMoney(unitCost), strings.TrimSpace(in.InspectorName), pDate, paramsBytes, strings.TrimSpace(in.Notes), actor.ID); err != nil {
		return nil, err
	}
	if in.BatchID != nil && *in.BatchID != "" {
		_, _ = tx.Exec(ctx, `UPDATE batch SET quality_status = 'ditahan', updated_at = now() WHERE id = $1`, *in.BatchID)
	}
	eid, bid := id, in.BranchID
	if err := system.WriteAuditTx(ctx, tx, actor, "create", "quality_inspection", &eid, &bid, nil, in, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetInspection(ctx, actor, id)
}

// validateInspectionSourceTx keeps a manual inspection from holding, releasing or
// moving stock that does not belong to its branch and source document.
func validateInspectionSourceTx(ctx context.Context, tx pgx.Tx, in *CreateQIInput, qty decimal.Decimal) error {
	if in.SourceType == "production_output" {
		var itemID, warehouseID string
		var batchID *string
		var outQty decimal.Decimal
		err := tx.QueryRow(ctx, `
			SELECT item_id, warehouse_id, batch_id, qty::text FROM mfg_production_output
			WHERE id = $1 AND branch_id = $2 AND status = 'posted' FOR UPDATE
		`, in.SourceID, in.BranchID).Scan(&itemID, &warehouseID, &batchID, &outQty)
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Hasil produksi sumber inspeksi tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		if itemID != in.ItemID || qty.GreaterThan(outQty) || batchID == nil {
			return shared.BadRequest("Barang, batch, atau kuantitas tidak sesuai hasil produksi.")
		}
		in.BatchID, in.WarehouseID, in.TargetWarehouseID = batchID, warehouseID, nil
	} else if in.SourceType == "goods_receipt" {
		var grBranch, grStatus string
		var required bool
		err := tx.QueryRow(ctx, `
			SELECT branch_id, status, inspection_required
			FROM goods_receipt WHERE id = $1 FOR UPDATE
		`, in.SourceID).Scan(&grBranch, &grStatus, &required)
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Penerimaan barang sumber inspeksi tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		if grBranch != in.BranchID {
			return shared.BadRequest("Penerimaan barang bukan milik cabang dokumen inspeksi.")
		}
		if grStatus != "posted" {
			return shared.Conflict("Penerimaan barang sumber inspeksi belum diposting.")
		}
		if required {
			return shared.Conflict("Penerimaan ini diperiksa lewat tombol Inspeksi di penerimaan barang.")
		}
		// Ensure item/warehouse exist on the goods receipt and qty does not exceed uninspected qty (D-02).
		var grQtyStr string
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(l.base_qty), 0)::text
			FROM goods_receipt_line l
			JOIN goods_receipt g ON g.id = l.receipt_id
			WHERE l.receipt_id = $1 AND l.item_id = $2
			  AND COALESCE(l.stock_warehouse_id, g.inspection_warehouse_id, g.warehouse_id) = $3
		`, in.SourceID, in.ItemID, in.WarehouseID).Scan(&grQtyStr); err != nil {
			return err
		}
		grQty, _ := decimal.NewFromString(grQtyStr)
		if !grQty.IsPositive() {
			return shared.BadRequest("Barang dan gudang tidak ditemukan pada penerimaan barang sumber.")
		}
		var usedQtyStr string
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(qty), 0)::text
			FROM quality_inspection
			WHERE source_type = 'goods_receipt' AND source_id = $1 AND item_id = $2 AND warehouse_id = $3
		`, in.SourceID, in.ItemID, in.WarehouseID).Scan(&usedQtyStr); err != nil {
			return err
		}
		usedQty, _ := decimal.NewFromString(usedQtyStr)
		if usedQty.Add(qty).GreaterThan(grQty) {
			return shared.BadRequest("Kuantitas inspeksi melebihi sisa barang yang belum diinspeksi pada penerimaan sumber.")
		}
	} else {
		return shared.BadRequest("sourceType inspeksi tidak valid.")
	}
	if err := manufacturing.RequireWarehouseTx(ctx, tx, in.WarehouseID, in.BranchID); err != nil {
		return err
	}
	if t := in.TargetWarehouseID; t != nil && strings.TrimSpace(*t) != "" && *t != in.WarehouseID {
		if err := manufacturing.RequireWarehouseTx(ctx, tx, *t, in.BranchID); err != nil {
			return err
		}
		var kind string
		if err := tx.QueryRow(ctx, `SELECT type FROM warehouse WHERE id = $1`, in.WarehouseID).Scan(&kind); err != nil {
			return err
		}
		if kind != "quarantine" {
			return shared.BadRequest("Pemindahan hasil inspeksi hanya dari gudang karantina.")
		}
	}
	if in.BatchID != nil && *in.BatchID != "" {
		var quality string
		err := tx.QueryRow(ctx, `SELECT quality_status FROM batch WHERE id = $1 AND item_id = $2 FOR UPDATE`, *in.BatchID, in.ItemID).Scan(&quality)
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.BadRequest("Batch tidak sesuai barang.")
		}
		if err != nil {
			return err
		}
		if quality == "ditolak" {
			return shared.Conflict("Batch sudah ditolak inspeksi.")
		}
	}
	return nil
}

func (s *Service) DecideInspection(ctx context.Context, actor *auth.Actor, id string, in DecideQIInput, idempotencyKey string, meta system.AuditMeta) (*QualityInspection, error) {
	if in.Decision != "passed" && in.Decision != "failed" {
		return nil, shared.BadRequest("decision harus 'passed' atau 'failed'.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qi, err := scanQI(tx.QueryRow(ctx, qiSelect+` WHERE qi.id = $1 FOR UPDATE OF qi`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Dokumen inspeksi mutu tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := authorizeAny(actor, qi.BranchID, "production:post", "goods_receipts:post", "inventory:post"); err != nil {
		return nil, err
	}
	reqHash := idempotencyKey + "|" + id + "|" + in.Decision
	if cached, claimed, err := manufacturing.ClaimIdempotencyTx(ctx, tx, idempotencyKey, "qi_decide", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res QualityInspection
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	if qi.Status != "draft" {
		return nil, shared.Conflict("Inspeksi mutu sudah diputuskan.")
	}

	pDate := defaultDate(in.PostingDate)
	postingAt := parsePostingAt(pDate)
	qty, _ := decimal.NewFromString(qi.Qty)

	if in.Decision == "passed" {
		if qi.BatchID != nil && *qi.BatchID != "" {
			var quality string
			if err := tx.QueryRow(ctx, `SELECT quality_status FROM batch WHERE id = $1 FOR UPDATE`, *qi.BatchID).Scan(&quality); err != nil {
				return nil, err
			}
			if quality == "ditolak" {
				return nil, shared.Conflict("Batch sudah ditolak inspeksi lain.")
			}
			// Stay on hold while another inspection of this batch is still pending.
			if _, err := tx.Exec(ctx, `
				UPDATE batch SET quality_status = 'tersedia', updated_at = now()
				WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM quality_inspection WHERE batch_id = $1 AND status = 'draft' AND id <> $2)
			`, *qi.BatchID, qi.ID); err != nil {
				return nil, err
			}
		}
		// Move from quarantine to target warehouse if different (INV-16, AC-F8-10)
		if qi.TargetWarehouseID != nil && *qi.TargetWarehouseID != "" && *qi.TargetWarehouseID != qi.WarehouseID {
			var allocs []inventory.StockAllocation
			if qi.BatchID != nil && *qi.BatchID != "" {
				allocs = append(allocs, inventory.StockAllocation{BatchID: qi.BatchID, BatchNo: qi.BatchNo, BaseQty: qty})
			}
			mvOut, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
				ItemID:           qi.ItemID,
				WarehouseID:      qi.WarehouseID,
				BranchID:         qi.BranchID,
				PostingAt:        postingAt,
				PostingDate:      pDate,
				SourceType:       "quality_inspection_release",
				SourceID:         qi.ID,
				SourceLineID:     qi.ID,
				QtyDelta:         qty.Neg(),
				AllowHoldQuality: true,
				Allocations:      allocs,
			})
			if err != nil {
				return nil, err
			}
			val := mvOut.ValueDelta.Abs().Round(2)
			if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
				ItemID:       qi.ItemID,
				WarehouseID:  *qi.TargetWarehouseID,
				BranchID:     qi.BranchID,
				PostingAt:    postingAt,
				PostingDate:  pDate,
				SourceType:   "quality_inspection_release",
				SourceID:     qi.ID,
				SourceLineID: qi.ID,
				QtyDelta:     qty,
				UnitCost:     mvOut.UnitCost,
				ValueDelta:   &val,
				Allocations:  allocs,
			}); err != nil {
				return nil, err
			}
			srcAcc, _ := inventory.ResolveStockAccountTx(ctx, tx, qi.WarehouseID)
			dstAcc, _ := inventory.ResolveStockAccountTx(ctx, tx, *qi.TargetWarehouseID)
			if srcAcc != "" && dstAcc != "" && srcAcc != dstAcc && val.IsPositive() {
				_, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
					DocType:       "QI",
					DefaultPrefix: "QI",
					BranchID:      qi.BranchID,
					PostingDate:   pDate,
					SourceType:    "quality_inspection_release",
					SourceID:      qi.ID,
					Purpose:       "post",
					Memo:          "Lulus inspeksi " + qi.DocNo,
					Lines: []accounting.JournalLineInput{
						{AccountID: dstAcc, BranchID: qi.BranchID, Debit: val, Credit: decimal.Zero, Memo: "Masuk gudang tersedia"},
						{AccountID: srcAcc, BranchID: qi.BranchID, Debit: decimal.Zero, Credit: val, Memo: "Keluar gudang karantina"},
					},
				}, meta)
				if err != nil {
					return nil, err
				}
			}
		}
	} else {
		// Failed: reject batch so it cannot be delivered/sold (AC-F8-09, AC-F8-10)
		if qi.BatchID != nil && *qi.BatchID != "" {
			if _, err := tx.Exec(ctx, `UPDATE batch SET quality_status = 'ditolak', updated_at = now() WHERE id = $1`, *qi.BatchID); err != nil {
				return nil, err
			}
		}
	}

	params := qi.Parameters
	if in.Parameters != nil {
		params = in.Parameters
	}
	paramsBytes, _ := json.Marshal(params)
	inspName := qi.InspectorName
	if strings.TrimSpace(in.InspectorName) != "" {
		inspName = strings.TrimSpace(in.InspectorName)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE quality_inspection
		SET status = $2, inspector_name = $3, parameters = $4, decision_reason = $5,
		    decided_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, qi.ID, in.Decision, inspName, paramsBytes, strings.TrimSpace(in.Reason)); err != nil {
		return nil, err
	}
	updated, err := scanQI(tx.QueryRow(ctx, qiSelect+` WHERE qi.id = $1`, qi.ID))
	if err != nil {
		return nil, err
	}
	eid, bid := qi.ID, qi.BranchID
	if err := system.WriteAuditTx(ctx, tx, actor, "decide_"+in.Decision, "quality_inspection", &eid, &bid, qi, updated, strings.TrimSpace(in.Reason), meta); err != nil {
		return nil, err
	}
	if err := manufacturing.CompleteIdempotencyTx(ctx, tx, idempotencyKey, 200, updated); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &updated, nil
}

func (s *Service) ReturnRejectedInspection(ctx context.Context, actor *auth.Actor, id, postingDate, reason, idempotencyKey string, meta system.AuditMeta) (*QualityInspection, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan retur wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qi, err := scanQI(tx.QueryRow(ctx, qiSelect+` WHERE qi.id = $1 FOR UPDATE OF qi`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Dokumen inspeksi mutu tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := authorizeAny(actor, qi.BranchID, "goods_receipts:post", "inventory:post", "production:post"); err != nil {
		return nil, err
	}
	if qi.Status != "failed" {
		return nil, shared.Conflict("Hanya inspeksi berstatus gagal (ditolak) yang dapat diretur.")
	}
	if qi.SourceType != "goods_receipt" {
		return nil, shared.Conflict("Hasil produksi tidak dapat diretur ke pemasok. Batalkan hasil produksinya.")
	}
	// D-02: re-verify goods_receipt source exists and belongs to the same branch and is posted.
	var grStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM goods_receipt WHERE id = $1 AND branch_id = $2 FOR UPDATE`, qi.SourceID, qi.BranchID).Scan(&grStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penerimaan barang sumber inspeksi tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if grStatus != "posted" {
		return nil, shared.Conflict("Penerimaan barang sumber inspeksi belum diposting atau sudah dibatalkan.")
	}
	pDate := defaultDate(postingDate)
	postingAt := parsePostingAt(pDate)
	qty, _ := decimal.NewFromString(qi.Qty)
	var allocs []inventory.StockAllocation
	if qi.BatchID != nil && *qi.BatchID != "" {
		allocs = append(allocs, inventory.StockAllocation{BatchID: qi.BatchID, BatchNo: qi.BatchNo, BaseQty: qty})
	}
	mv, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
		ItemID:           qi.ItemID,
		WarehouseID:      qi.WarehouseID,
		BranchID:         qi.BranchID,
		PostingAt:        postingAt,
		PostingDate:      pDate,
		SourceType:       "quality_inspection_return",
		SourceID:         qi.ID,
		SourceLineID:     qi.ID,
		QtyDelta:         qty.Neg(),
		AllowHoldQuality: true,
		Allocations:      allocs,
	})
	if err != nil {
		return nil, err
	}
	val := mv.ValueDelta.Abs().Round(2)
	var jeIDPtr *string
	if val.IsPositive() {
		stockAcc, err := inventory.ResolveStockAccountTx(ctx, tx, qi.WarehouseID)
		if err != nil {
			return nil, err
		}
		grniAcc, err := inventory.ResolveAccountByTypeTx(ctx, tx, "grni")
		if err != nil {
			grniAcc, err = manufacturing.ResolveProdAccountTx(ctx, tx, "variance_account")
			if err != nil {
				return nil, err
			}
		}
		jid, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "QIR",
			DefaultPrefix: "QIR",
			BranchID:      qi.BranchID,
			PostingDate:   pDate,
			SourceType:    "quality_inspection_return",
			SourceID:      qi.ID,
			Purpose:       "return",
			Memo:          "Retur barang ditolak inspeksi " + qi.DocNo + ": " + reason,
			Lines: []accounting.JournalLineInput{
				{AccountID: grniAcc, BranchID: qi.BranchID, Debit: val, Credit: decimal.Zero, Memo: "Retur inspeksi " + qi.DocNo},
				{AccountID: stockAcc, BranchID: qi.BranchID, Debit: decimal.Zero, Credit: val, Memo: "Keluar karantina " + qi.DocNo},
			},
		}, meta)
		if err != nil {
			return nil, err
		}
		jeIDPtr = &jid
	}
	if _, err := tx.Exec(ctx, `
		UPDATE quality_inspection
		SET status = 'returned', decision_reason = $2, journal_entry_id = $3,
		    returned_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, qi.ID, reason, jeIDPtr); err != nil {
		return nil, err
	}
	updated, err := scanQI(tx.QueryRow(ctx, qiSelect+` WHERE qi.id = $1`, qi.ID))
	if err != nil {
		return nil, err
	}
	eid, bid := qi.ID, qi.BranchID
	if err := system.WriteAuditTx(ctx, tx, actor, "return", "quality_inspection", &eid, &bid, qi, updated, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &updated, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
