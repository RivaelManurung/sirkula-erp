package quality

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/manufacturing"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// --- Subcontract Order (MFG-08, AC-F8-11) ---

type SubcontractMaterial struct {
	ID          string `json:"id"`
	ItemID      string `json:"itemId"`
	ItemSKU     string `json:"itemSku"`
	ItemName    string `json:"itemName"`
	UomID       string `json:"uomId"`
	PlannedQty  string `json:"plannedQty"`
	SentQty     string `json:"sentQty"`
	ConsumedQty string `json:"consumedQty"`
	SentCost    string `json:"sentCost"`
}

type SubcontractOrder struct {
	ID                string                `json:"id"`
	DocNo             string                `json:"docNo"`
	BranchID          string                `json:"branchId"`
	VendorID          string                `json:"vendorId"`
	VendorName        string                `json:"vendorName"`
	OutputItemID      string                `json:"outputItemId"`
	OutputItemSKU     string                `json:"outputItemSku"`
	OutputItemName    string                `json:"outputItemName"`
	OutputUomID       string                `json:"outputUomId"`
	PlannedOutputQty  string                `json:"plannedOutputQty"`
	ReceivedOutputQty string                `json:"receivedOutputQty"`
	SourceWarehouseID string                `json:"sourceWarehouseId"`
	VendorWarehouseID string                `json:"vendorWarehouseId"`
	TargetWarehouseID string                `json:"targetWarehouseId"`
	ServiceFee        string                `json:"serviceFee"`
	MaterialCostSent  string                `json:"materialCostSent"`
	TotalReceivedCost string                `json:"totalReceivedCost"`
	Status            string                `json:"status"`
	PostingDate       string                `json:"postingDate"`
	Notes             string                `json:"notes"`
	Materials         []SubcontractMaterial `json:"materials"`
	Version           int                   `json:"version"`
	CreatedAt         time.Time             `json:"createdAt"`
	UpdatedAt         time.Time             `json:"updatedAt"`
}

type SubcontractMatInput struct {
	ItemID     string `json:"itemId"`
	UomID      string `json:"uomId"`
	PlannedQty string `json:"plannedQty"`
}

type CreateSubcontractInput struct {
	BranchID          string                `json:"branchId"`
	VendorID          string                `json:"vendorId"`
	OutputItemID      string                `json:"outputItemId"`
	OutputUomID       string                `json:"outputUomId"`
	PlannedOutputQty  string                `json:"plannedOutputQty"`
	SourceWarehouseID string                `json:"sourceWarehouseId"`
	VendorWarehouseID string                `json:"vendorWarehouseId"`
	TargetWarehouseID string                `json:"targetWarehouseId"`
	ServiceFee        string                `json:"serviceFee"`
	PostingDate       string                `json:"postingDate"`
	Notes             string                `json:"notes"`
	Materials         []SubcontractMatInput `json:"materials"`
}

type SubAllocInput struct {
	BatchID    *string `json:"batchId,omitempty"`
	BatchNo    *string `json:"batchNo,omitempty"`
	MfgDate    *string `json:"mfgDate,omitempty"`
	ExpiryDate *string `json:"expiryDate,omitempty"`
	BaseQty    string  `json:"baseQty"`
}

type SendSubcontractMatInput struct {
	ItemID      string          `json:"itemId"`
	Qty         string          `json:"qty"`
	Allocations []SubAllocInput `json:"allocations"`
}

type SendSubcontractInput struct {
	PostingDate string                    `json:"postingDate"`
	Materials   []SendSubcontractMatInput `json:"materials"`
}

type ReceiveSubcontractInput struct {
	PostingDate string          `json:"postingDate"`
	ReceivedQty string          `json:"receivedQty"`
	ServiceFee  string          `json:"serviceFee"`
	Allocations []SubAllocInput `json:"allocations"`
	Notes       string          `json:"notes"`
}

const subSelect = `
	SELECT s.id, s.doc_no, s.branch_id, s.vendor_id, p.name,
	       s.output_item_id, i.sku, i.name, s.output_uom_id,
	       s.planned_output_qty::text, s.received_output_qty::text,
	       s.source_warehouse_id, s.vendor_warehouse_id, s.target_warehouse_id,
	       s.service_fee::text, s.material_cost_sent::text, s.total_received_cost::text,
	       s.status, s.posting_date::text, s.notes, s.version, s.created_at, s.updated_at
	FROM mfg_subcontract_order s
	JOIN party p ON p.id = s.vendor_id
	JOIN item i ON i.id = s.output_item_id
`

func scanSub(row pgx.Row) (SubcontractOrder, error) {
	var o SubcontractOrder
	err := row.Scan(
		&o.ID, &o.DocNo, &o.BranchID, &o.VendorID, &o.VendorName,
		&o.OutputItemID, &o.OutputItemSKU, &o.OutputItemName, &o.OutputUomID,
		&o.PlannedOutputQty, &o.ReceivedOutputQty,
		&o.SourceWarehouseID, &o.VendorWarehouseID, &o.TargetWarehouseID,
		&o.ServiceFee, &o.MaterialCostSent, &o.TotalReceivedCost,
		&o.Status, &o.PostingDate, &o.Notes, &o.Version, &o.CreatedAt, &o.UpdatedAt,
	)
	return o, err
}

func loadSubMats(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, subID string) ([]SubcontractMaterial, error) {
	rows, err := q.Query(ctx, `
		SELECT m.id, m.item_id, i.sku, i.name, m.uom_id,
		       m.planned_qty::text, m.sent_qty::text, m.consumed_qty::text, m.sent_cost::text
		FROM mfg_subcontract_material m JOIN item i ON i.id = m.item_id
		WHERE m.subcontract_order_id = $1 ORDER BY m.id ASC
	`, subID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SubcontractMaterial{}
	for rows.Next() {
		var m SubcontractMaterial
		if err := rows.Scan(&m.ID, &m.ItemID, &m.ItemSKU, &m.ItemName, &m.UomID, &m.PlannedQty, &m.SentQty, &m.ConsumedQty, &m.SentCost); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func toInvAllocs(in []SubAllocInput) ([]inventory.StockAllocation, error) {
	out := make([]inventory.StockAllocation, 0, len(in))
	for _, a := range in {
		q, err := parsePosDec(a.BaseQty, "allocations.baseQty")
		if err != nil {
			return nil, err
		}
		out = append(out, inventory.StockAllocation{
			BatchID: a.BatchID, BatchNo: a.BatchNo, MfgDate: a.MfgDate, ExpiryDate: a.ExpiryDate, BaseQty: q,
		})
	}
	return out, nil
}

func (s *Service) ListSubcontractOrders(ctx context.Context, actor *auth.Actor, branchID, vendorID, status, q string, limit, offset int) ([]SubcontractOrder, int, error) {
	if err := auth.Authorize(actor, "production:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if branchID != "" {
		where = append(where, "s.branch_id = $"+itoa(idx))
		args = append(args, branchID)
		idx++
	} else {
		where = append(where, "s.branch_id = ANY($"+itoa(idx)+")")
		args = append(args, actor.BranchIDs)
		idx++
	}
	if vendorID != "" {
		where = append(where, "s.vendor_id = $"+itoa(idx))
		args = append(args, vendorID)
		idx++
	}
	if status != "" {
		where = append(where, "s.status = $"+itoa(idx))
		args = append(args, status)
		idx++
	}
	if strings.TrimSpace(q) != "" {
		where = append(where, "(s.doc_no ILIKE $"+itoa(idx)+" OR p.name ILIKE $"+itoa(idx)+" OR i.sku ILIKE $"+itoa(idx)+")")
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		idx++
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM mfg_subcontract_order s JOIN party p ON p.id = s.vendor_id JOIN item i ON i.id = s.output_item_id WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, subSelect+` WHERE `+cond+` ORDER BY s.created_at DESC LIMIT $`+itoa(idx)+` OFFSET $`+itoa(idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	out := []SubcontractOrder{}
	for rows.Next() {
		o, err := scanSub(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, o)
	}
	rows.Close()
	for i := range out {
		mats, err := loadSubMats(ctx, s.pool, out[i].ID)
		if err != nil {
			return nil, 0, err
		}
		out[i].Materials = mats
	}
	return out, total, nil
}

func (s *Service) GetSubcontractOrder(ctx context.Context, actor *auth.Actor, id string) (*SubcontractOrder, error) {
	o, err := scanSub(s.pool.QueryRow(ctx, subSelect+` WHERE s.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Order subkontrak tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:view", o.BranchID); err != nil {
		return nil, err
	}
	mats, err := loadSubMats(ctx, s.pool, o.ID)
	if err != nil {
		return nil, err
	}
	o.Materials = mats
	return &o, nil
}

func (s *Service) CreateSubcontractOrder(ctx context.Context, actor *auth.Actor, in CreateSubcontractInput, meta system.AuditMeta) (*SubcontractOrder, error) {
	if err := auth.Authorize(actor, "production:create", in.BranchID); err != nil {
		return nil, err
	}
	if len(in.Materials) == 0 {
		return nil, shared.BadRequest("Minimal satu baris bahan subkontrak wajib diisi.")
	}
	plannedOut, err := parsePosDec(in.PlannedOutputQty, "plannedOutputQty")
	if err != nil {
		return nil, err
	}
	serviceFee, err := parseNonNegDec(in.ServiceFee, "serviceFee")
	if err != nil {
		return nil, err
	}
	pDate := defaultDate(in.PostingDate)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var isSupplier bool
	if err := tx.QueryRow(ctx, `SELECT is_supplier FROM party WHERE id = $1`, in.VendorID).Scan(&isSupplier); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Pemasok subkontrak tidak ditemukan.")
		}
		return nil, err
	}
	if !isSupplier {
		return nil, shared.BadRequest("Pihak yang dipilih bukan pemasok.")
	}
	var outBaseUom string
	if err := tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.OutputItemID).Scan(&outBaseUom); err != nil {
		return nil, shared.NotFound("Barang hasil subkontrak tidak ditemukan.")
	}
	outUom := strings.TrimSpace(in.OutputUomID)
	if outUom == "" {
		outUom = outBaseUom
	}
	for _, wh := range []string{in.SourceWarehouseID, in.VendorWarehouseID, in.TargetWarehouseID} {
		if err := manufacturing.RequireWarehouseTx(ctx, tx, wh, in.BranchID); err != nil {
			return nil, err
		}
	}
	if in.VendorWarehouseID == in.SourceWarehouseID {
		return nil, shared.BadRequest("Gudang pemasok harus berbeda dari gudang bahan.")
	}
	docNo, err := accounting.NextDocNumberTx(ctx, tx, "SC", in.BranchID, pDate, "SC")
	if err != nil {
		return nil, err
	}
	id := shared.NewID("sub")
	if _, err := tx.Exec(ctx, `
		INSERT INTO mfg_subcontract_order (
			id, doc_no, branch_id, vendor_id, output_item_id, output_uom_id,
			planned_output_qty, source_warehouse_id, vendor_warehouse_id, target_warehouse_id,
			service_fee, posting_date, status, notes, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'draft',$13,$14)
	`, id, docNo, in.BranchID, in.VendorID, in.OutputItemID, outUom,
		fmtQty(plannedOut), in.SourceWarehouseID, in.VendorWarehouseID, in.TargetWarehouseID,
		fmtMoney(serviceFee), pDate, strings.TrimSpace(in.Notes), actor.ID); err != nil {
		return nil, err
	}
	for _, m := range in.Materials {
		pq, err := parsePosDec(m.PlannedQty, "materials.plannedQty")
		if err != nil {
			return nil, err
		}
		var mBaseUom string
		if err := tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, m.ItemID).Scan(&mBaseUom); err != nil {
			return nil, shared.NotFound("Bahan subkontrak tidak ditemukan.")
		}
		mUom := strings.TrimSpace(m.UomID)
		if mUom == "" {
			mUom = mBaseUom
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO mfg_subcontract_material (id, subcontract_order_id, item_id, uom_id, planned_qty)
			VALUES ($1,$2,$3,$4,$5)
		`, shared.NewID("subm"), id, m.ItemID, mUom, fmtQty(pq)); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetSubcontractOrder(ctx, actor, id)
}

func (s *Service) SendSubcontractMaterials(ctx context.Context, actor *auth.Actor, id string, in SendSubcontractInput, idempotencyKey string, meta system.AuditMeta) (*SubcontractOrder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	o, err := scanSub(tx.QueryRow(ctx, subSelect+` WHERE s.id = $1 FOR UPDATE OF s`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Order subkontrak tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:post", o.BranchID); err != nil {
		return nil, err
	}
	reqHash := idempotencyKey + "|send|" + id
	if cached, claimed, err := manufacturing.ClaimIdempotencyTx(ctx, tx, idempotencyKey, "sub_send", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res SubcontractOrder
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	if o.Status != "draft" && o.Status != "sent" {
		return nil, shared.Conflict("Order subkontrak tidak dapat mengirim bahan pada status saat ini.")
	}
	pDate := defaultDate(in.PostingDate)
	postingAt := parsePostingAt(pDate)
	mats := in.Materials
	if len(mats) == 0 {
		dbMats, err := loadSubMats(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		for _, m := range dbMats {
			mats = append(mats, SendSubcontractMatInput{ItemID: m.ItemID, Qty: m.PlannedQty})
		}
	}
	totalSentCost := decimal.Zero
	var srcAcc, vendorAcc string
	if srcAcc, err = inventory.ResolveStockAccountTx(ctx, tx, o.SourceWarehouseID); err != nil {
		return nil, err
	}
	if vendorAcc, err = inventory.ResolveStockAccountTx(ctx, tx, o.VendorWarehouseID); err != nil {
		return nil, err
	}
	for _, m := range mats {
		qty, err := parsePosDec(m.Qty, "materials.qty")
		if err != nil {
			return nil, err
		}
		allocs, err := toInvAllocs(m.Allocations)
		if err != nil {
			return nil, err
		}
		var remaining decimal.Decimal
		err = tx.QueryRow(ctx, `
			SELECT (COALESCE(SUM(planned_qty - sent_qty), 0))::text FROM mfg_subcontract_material
			WHERE subcontract_order_id = $1 AND item_id = $2`, o.ID, m.ItemID).Scan(&remaining)
		if err != nil {
			return nil, err
		}
		if qty.GreaterThan(remaining) {
			return nil, shared.Conflict("Bahan tidak ada di order atau melebihi sisa rencana kirim.")
		}
		mvOut, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:       m.ItemID,
			WarehouseID:  o.SourceWarehouseID,
			BranchID:     o.BranchID,
			PostingAt:    postingAt,
			PostingDate:  pDate,
			SourceType:   "mfg_subcontract_send",
			SourceID:     o.ID,
			SourceLineID: m.ItemID,
			QtyDelta:     qty.Neg(),
			BlockExpired: true,
			Allocations:  allocs,
		})
		if err != nil {
			return nil, err
		}
		cost := mvOut.ValueDelta.Abs().Round(2)
		if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:       m.ItemID,
			WarehouseID:  o.VendorWarehouseID,
			BranchID:     o.BranchID,
			PostingAt:    postingAt,
			PostingDate:  pDate,
			SourceType:   "mfg_subcontract_send",
			SourceID:     o.ID,
			SourceLineID: m.ItemID,
			QtyDelta:     qty,
			UnitCost:     mvOut.UnitCost,
			ValueDelta:   &cost,
			Allocations:  allocs,
		}); err != nil {
			return nil, err
		}
		totalSentCost = totalSentCost.Add(cost)
		if _, err := tx.Exec(ctx, `
			UPDATE mfg_subcontract_material
			SET sent_qty = sent_qty + $3, sent_cost = sent_cost + $4
			WHERE id = (SELECT id FROM mfg_subcontract_material WHERE subcontract_order_id = $1 AND item_id = $2 ORDER BY id LIMIT 1)
		`, o.ID, m.ItemID, fmtQty(qty), fmtMoney(cost)); err != nil {
			return nil, err
		}
	}
	if srcAcc != vendorAcc && totalSentCost.IsPositive() {
		if _, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType: "SC", DefaultPrefix: "SC", BranchID: o.BranchID, PostingDate: pDate,
			SourceType: "mfg_subcontract_send", SourceID: o.ID, Purpose: shared.NewID("send"),
			Memo: "Kirim bahan subkontrak " + o.DocNo,
			Lines: []accounting.JournalLineInput{
				{AccountID: vendorAcc, BranchID: o.BranchID, Debit: totalSentCost, Credit: decimal.Zero},
				{AccountID: srcAcc, BranchID: o.BranchID, Debit: decimal.Zero, Credit: totalSentCost},
			},
		}, meta); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mfg_subcontract_order
		SET status = 'sent', material_cost_sent = material_cost_sent + $2, version = version + 1, updated_at = now()
		WHERE id = $1
	`, o.ID, fmtMoney(totalSentCost)); err != nil {
		return nil, err
	}
	updated, err := scanSub(tx.QueryRow(ctx, subSelect+` WHERE s.id = $1`, id))
	if err != nil {
		return nil, err
	}
	updated.Materials, _ = loadSubMats(ctx, tx, id)
	eid, bid := o.ID, o.BranchID
	if err := system.WriteAuditTx(ctx, tx, actor, "send_materials", "mfg_subcontract_order", &eid, &bid, o, updated, "", meta); err != nil {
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

func (s *Service) ReceiveSubcontractOutput(ctx context.Context, actor *auth.Actor, id string, in ReceiveSubcontractInput, idempotencyKey string, meta system.AuditMeta) (*SubcontractOrder, error) {
	recvQty, err := parsePosDec(in.ReceivedQty, "receivedQty")
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	o, err := scanSub(tx.QueryRow(ctx, subSelect+` WHERE s.id = $1 FOR UPDATE OF s`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Order subkontrak tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:post", o.BranchID); err != nil {
		return nil, err
	}
	reqHash := idempotencyKey + "|recv|" + id + "|" + in.ReceivedQty
	if cached, claimed, err := manufacturing.ClaimIdempotencyTx(ctx, tx, idempotencyKey, "sub_recv", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res SubcontractOrder
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	if o.Status != "sent" && o.Status != "partial" {
		return nil, shared.Conflict("Bahan belum dikirim ke subkontraktor.")
	}
	pDate := defaultDate(in.PostingDate)
	postingAt := parsePostingAt(pDate)
	plannedOut, _ := decimal.NewFromString(o.PlannedOutputQty)
	prevRecv, _ := decimal.NewFromString(o.ReceivedOutputQty)
	ratio := recvQty.Div(plannedOut)
	if prevRecv.Add(recvQty).GreaterThan(plannedOut) {
		return nil, shared.Conflict("Kuantitas diterima melebihi sisa order subkontrak.")
	}
	final := prevRecv.Add(recvQty).Equal(plannedOut)

	orderSvcFee, _ := decimal.NewFromString(o.ServiceFee)
	svcFee := orderSvcFee
	if strings.TrimSpace(in.ServiceFee) != "" {
		svcFee, err = parseNonNegDec(in.ServiceFee, "serviceFee")
		if err != nil {
			return nil, err
		}
		// D-05: reject service fee exceeding the subcontract order fee.
		if svcFee.GreaterThan(orderSvcFee) {
			return nil, shared.BadRequest("Biaya jasa penerimaan tidak boleh melebihi biaya jasa pada order subkontrak.")
		}
	}
	feePortion := svcFee.Mul(ratio).Round(2)

	dbMats, err := loadSubMats(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	matCostUsed := decimal.Zero
	for _, m := range dbMats {
		sentQty, _ := decimal.NewFromString(m.SentQty)
		usedQty, _ := decimal.NewFromString(m.ConsumedQty)
		consumeQty := decimal.Min(sentQty.Mul(ratio).Round(6), sentQty.Sub(usedQty))
		if final {
			consumeQty = sentQty.Sub(usedQty)
		}
		if !consumeQty.IsPositive() {
			continue
		}
		var hasBatch bool
		_ = tx.QueryRow(ctx, `SELECT has_batch FROM item WHERE id = $1`, m.ItemID).Scan(&hasBatch)
		var allocs []inventory.StockAllocation
		if hasBatch {
			rem := consumeQty
			brows, err := tx.Query(ctx, `
				SELECT sbb.batch_id, b.batch_no, sbb.qty
				FROM stock_batch_balance sbb JOIN batch b ON b.id = sbb.batch_id
				WHERE sbb.item_id = $1 AND sbb.warehouse_id = $2 AND sbb.qty > 0
				ORDER BY b.expiry_date ASC NULLS LAST, b.created_at ASC
			`, m.ItemID, o.VendorWarehouseID)
			if err != nil {
				return nil, err
			}
			for brows.Next() && rem.IsPositive() {
				var bid, bno string
				var bq decimal.Decimal
				if err := brows.Scan(&bid, &bno, &bq); err != nil {
					brows.Close()
					return nil, err
				}
				take := rem
				if bq.LessThan(take) {
					take = bq
				}
				bc, nc := bid, bno
				allocs = append(allocs, inventory.StockAllocation{BatchID: &bc, BatchNo: &nc, BaseQty: take})
				rem = rem.Sub(take)
			}
			brows.Close()
		}
		mvOut, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:       m.ItemID,
			WarehouseID:  o.VendorWarehouseID,
			BranchID:     o.BranchID,
			PostingAt:    postingAt,
			PostingDate:  pDate,
			SourceType:   "mfg_subcontract_consume",
			SourceID:     o.ID,
			SourceLineID: m.ID,
			QtyDelta:     consumeQty.Neg(),
			Allocations:  allocs,
		})
		if err != nil {
			return nil, err
		}
		matCostUsed = matCostUsed.Add(mvOut.ValueDelta.Abs().Round(2))
		_, _ = tx.Exec(ctx, `UPDATE mfg_subcontract_material SET consumed_qty = consumed_qty + $2 WHERE id = $1`, m.ID, fmtQty(consumeQty))
	}

	fgTotalCost := matCostUsed.Add(feePortion).Round(2)
	fgUnitCost := fgTotalCost.Div(recvQty).Round(6)
	outAllocs, err := toInvAllocs(in.Allocations)
	if err != nil {
		return nil, err
	}
	if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
		ItemID:       o.OutputItemID,
		WarehouseID:  o.TargetWarehouseID,
		BranchID:     o.BranchID,
		PostingAt:    postingAt,
		PostingDate:  pDate,
		SourceType:   "mfg_subcontract_receive",
		SourceID:     o.ID,
		SourceLineID: o.ID,
		QtyDelta:     recvQty,
		UnitCost:     fgUnitCost,
		ValueDelta:   &fgTotalCost,
		Allocations:  outAllocs,
	}); err != nil {
		return nil, err
	}

	if fgTotalCost.IsPositive() {
		fgAcc, err := inventory.ResolveStockAccountTx(ctx, tx, o.TargetWarehouseID)
		if err != nil {
			return nil, err
		}
		rmAcc, err := inventory.ResolveStockAccountTx(ctx, tx, o.VendorWarehouseID)
		if err != nil {
			return nil, err
		}
		svcAcc, err := manufacturing.ResolveProdAccountTx(ctx, tx, "subcontract_expense_account")
		if err != nil {
			return nil, err
		}
		lines := []accounting.JournalLineInput{
			{AccountID: fgAcc, BranchID: o.BranchID, Debit: fgTotalCost, Credit: decimal.Zero, Memo: "Hasil subkontrak " + o.DocNo},
		}
		if matCostUsed.IsPositive() {
			lines = append(lines, accounting.JournalLineInput{AccountID: rmAcc, BranchID: o.BranchID, Debit: decimal.Zero, Credit: matCostUsed, Memo: "Bahan subkontrak " + o.DocNo})
		}
		if feePortion.IsPositive() {
			lines = append(lines, accounting.JournalLineInput{AccountID: svcAcc, BranchID: o.BranchID, Debit: decimal.Zero, Credit: feePortion, Memo: "Jasa subkontrak " + o.DocNo})
		}
		if _, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "SC",
			DefaultPrefix: "SC",
			BranchID:      o.BranchID,
			PostingDate:   pDate,
			SourceType:    "mfg_subcontract_receive",
			SourceID:      o.ID,
			Purpose:       shared.NewID("receive"),
			Memo:          "Terima hasil subkontrak " + o.DocNo,
			Lines:         lines,
		}, meta); err != nil {
			return nil, err
		}
	}

	newRecv := prevRecv.Add(recvQty)
	newStatus := "partial"
	if newRecv.GreaterThanOrEqual(plannedOut) {
		newStatus = "received"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mfg_subcontract_order
		SET received_output_qty = received_output_qty + $2,
		    total_received_cost = total_received_cost + $3,
		    status = $4, version = version + 1, updated_at = now()
		WHERE id = $1
	`, o.ID, fmtQty(recvQty), fmtMoney(fgTotalCost), newStatus); err != nil {
		return nil, err
	}
	updated, err := scanSub(tx.QueryRow(ctx, subSelect+` WHERE s.id = $1`, id))
	if err != nil {
		return nil, err
	}
	updated.Materials, _ = loadSubMats(ctx, tx, id)
	eid, bid := o.ID, o.BranchID
	if err := system.WriteAuditTx(ctx, tx, actor, "receive", "mfg_subcontract_order", &eid, &bid, o, updated, strings.TrimSpace(in.Notes), meta); err != nil {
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

func (s *Service) CancelSubcontractOrder(ctx context.Context, actor *auth.Actor, id, reason string, meta system.AuditMeta) (*SubcontractOrder, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var branchID, status string
	if err := tx.QueryRow(ctx, `SELECT branch_id, status FROM mfg_subcontract_order WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Order subkontrak tidak ditemukan.")
		}
		return nil, err
	}
	if err := auth.Authorize(actor, "production:cancel", branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya order subkontrak draft yang dapat dibatalkan.")
	}
	if _, err := tx.Exec(ctx, `UPDATE mfg_subcontract_order SET status = 'cancelled', cancel_reason = $2, version = version + 1, updated_at = now() WHERE id = $1`, id, reason); err != nil {
		return nil, err
	}
	eid, bid := id, branchID
	if err := system.WriteAuditTx(ctx, tx, actor, "cancel", "mfg_subcontract_order", &eid, &bid, map[string]any{"status": status}, map[string]any{"status": "cancelled", "reason": reason}, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetSubcontractOrder(ctx, actor, id)
}
