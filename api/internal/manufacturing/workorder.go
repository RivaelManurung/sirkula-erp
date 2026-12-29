package manufacturing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type WOMaterial struct {
	ID           string `json:"id"`
	LineNo       int    `json:"lineNo"`
	ItemID       string `json:"itemId"`
	ItemSKU      string `json:"itemSku"`
	ItemName     string `json:"itemName"`
	UomID        string `json:"uomId"`
	BomQty       string `json:"bomQty"`
	ScrapPercent string `json:"scrapPercent"`
	RequiredQty  string `json:"requiredQty"`
	IssuedQty    string `json:"issuedQty"`
	StdUnitCost  string `json:"stdUnitCost"`
}

type WOOperation struct {
	ID                  string `json:"id"`
	Sequence            int    `json:"sequence"`
	WorkCenterID        string `json:"workCenterId"`
	WorkCenterCode      string `json:"workCenterCode"`
	OperationName       string `json:"operationName"`
	StdHours            string `json:"stdHours"`
	ActualHours         string `json:"actualHours"`
	CompletedQty        string `json:"completedQty"`
	ScrapQty            string `json:"scrapQty"`
	PendingQty          string `json:"pendingQty"`
	LaborRatePerHour    string `json:"laborRatePerHour"`
	OverheadRatePerHour string `json:"overheadRatePerHour"`
}

type MaterialIssueLine struct {
	ID        string  `json:"id"`
	ItemID    string  `json:"itemId"`
	ItemSKU   string  `json:"itemSku"`
	ItemName  string  `json:"itemName"`
	UomID     string  `json:"uomId"`
	Qty       string  `json:"qty"`
	UnitCost  string  `json:"unitCost"`
	TotalCost string  `json:"totalCost"`
	BatchID   *string `json:"batchId"`
	BatchNo   *string `json:"batchNo"`
}

type MaterialIssue struct {
	ID             string              `json:"id"`
	DocNo          string              `json:"docNo"`
	BranchID       string              `json:"branchId"`
	WorkOrderID    string              `json:"workOrderId"`
	WarehouseID    string              `json:"warehouseId"`
	PostingDate    string              `json:"postingDate"`
	IsBackflush    bool                `json:"isBackflush"`
	TotalCost      string              `json:"totalCost"`
	JournalEntryID *string             `json:"journalEntryId"`
	Status         string              `json:"status"`
	Notes          string              `json:"notes"`
	CancelReason   string              `json:"cancelReason,omitempty"`
	Lines          []MaterialIssueLine `json:"lines"`
	CreatedAt      time.Time           `json:"createdAt"`
}

type ProductionOutput struct {
	ID               string    `json:"id"`
	DocNo            string    `json:"docNo"`
	BranchID         string    `json:"branchId"`
	WorkOrderID      string    `json:"workOrderId"`
	WarehouseID      string    `json:"warehouseId"`
	ItemID           string    `json:"itemId"`
	UomID            string    `json:"uomId"`
	Qty              string    `json:"qty"`
	StdUnitCost      string    `json:"stdUnitCost"`
	TotalCost        string    `json:"totalCost"`
	BatchID          *string   `json:"batchId"`
	BatchNo          *string   `json:"batchNo"`
	BackflushIssueID *string   `json:"backflushIssueId"`
	JournalEntryID   *string   `json:"journalEntryId"`
	PostingDate      string    `json:"postingDate"`
	RequireQC        bool      `json:"requireQc"`
	Status           string    `json:"status"`
	Notes            string    `json:"notes"`
	CancelReason     string    `json:"cancelReason,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
}

type WorkOrder struct {
	ID                 string             `json:"id"`
	DocNo              *string            `json:"docNo"`
	BranchID           string             `json:"branchId"`
	ItemID             string             `json:"itemId"`
	ItemSKU            string             `json:"itemSku"`
	ItemName           string             `json:"itemName"`
	BomID              string             `json:"bomId"`
	BomVersion         int                `json:"bomVersion"`
	RoutingID          *string            `json:"routingId"`
	SourceWarehouseID  string             `json:"sourceWarehouseId"`
	TargetWarehouseID  string             `json:"targetWarehouseId"`
	ConsumptionMode    string             `json:"consumptionMode"`
	PlannedQty         string             `json:"plannedQty"`
	ProducedQty        string             `json:"producedQty"`
	UomID              string             `json:"uomId"`
	PostingDate        string             `json:"postingDate"`
	PlannedStartDate   *string            `json:"plannedStartDate"`
	PlannedEndDate     *string            `json:"plannedEndDate"`
	Status             string             `json:"status"`
	StdMaterialCost    string             `json:"stdMaterialCost"`
	StdLaborCost       string             `json:"stdLaborCost"`
	StdOverheadCost    string             `json:"stdOverheadCost"`
	StdTotalCost       string             `json:"stdTotalCost"`
	StdUnitCost        string             `json:"stdUnitCost"`
	ActualMaterialCost string             `json:"actualMaterialCost"`
	ActualLaborCost    string             `json:"actualLaborCost"`
	ActualOverheadCost string             `json:"actualOverheadCost"`
	ActualTotalCost    string             `json:"actualTotalCost"`
	FinishedGoodsCost  string             `json:"finishedGoodsCost"`
	WipBalance         string             `json:"wipBalance"`
	VarianceCost       string             `json:"varianceCost"`
	Notes              string             `json:"notes"`
	Version            int                `json:"version"`
	Materials          []WOMaterial       `json:"materials"`
	Operations         []WOOperation      `json:"operations"`
	Issues             []MaterialIssue    `json:"issues"`
	Outputs            []ProductionOutput `json:"outputs"`
	JobCards           []JobCard          `json:"jobCards"`
	CreatedAt          time.Time          `json:"createdAt"`
	UpdatedAt          time.Time          `json:"updatedAt"`
}

type WorkOrderInput struct {
	BranchID          string  `json:"branchId"`
	BomID             string  `json:"bomId"`
	SourceWarehouseID string  `json:"sourceWarehouseId"`
	TargetWarehouseID string  `json:"targetWarehouseId"`
	ConsumptionMode   string  `json:"consumptionMode"`
	PlannedQty        string  `json:"plannedQty"`
	PostingDate       string  `json:"postingDate"`
	PlannedStartDate  *string `json:"plannedStartDate"`
	PlannedEndDate    *string `json:"plannedEndDate"`
	Notes             string  `json:"notes"`
	Version           *int    `json:"version"`
}

type AllocInput struct {
	BatchID    *string `json:"batchId,omitempty"`
	BatchNo    *string `json:"batchNo,omitempty"`
	MfgDate    *string `json:"mfgDate,omitempty"`
	ExpiryDate *string `json:"expiryDate,omitempty"`
	BaseQty    string  `json:"baseQty"`
}

type IssueLineInput struct {
	ItemID      string       `json:"itemId"`
	UomID       string       `json:"uomId"`
	Qty         string       `json:"qty"`
	Allocations []AllocInput `json:"allocations"`
}

type IssueInput struct {
	PostingDate string           `json:"postingDate"`
	WarehouseID string           `json:"warehouseId"`
	Notes       string           `json:"notes"`
	IsExtra     bool             `json:"isExtra"`
	ExtraReason string           `json:"extraReason"`
	Lines       []IssueLineInput `json:"lines"`
}

type BackflushAllocInput struct {
	ItemID      string       `json:"itemId"`
	Allocations []AllocInput `json:"allocations"`
}

type OutputInput struct {
	PostingDate          string                `json:"postingDate"`
	WarehouseID          string                `json:"warehouseId"`
	Qty                  string                `json:"qty"`
	UomID                string                `json:"uomId"`
	RequireQC            bool                  `json:"requireQc"`
	Allocations          []AllocInput          `json:"allocations"`
	BackflushAllocations []BackflushAllocInput `json:"backflushAllocations"`
	Notes                string                `json:"notes"`
}

type OutputResult struct {
	Output     ProductionOutput `json:"data"`
	WorkOrder  WorkOrder        `json:"workOrder"`
	Inspection any              `json:"inspection"`
}

type IssueResult struct {
	Issue     MaterialIssue `json:"data"`
	WorkOrder WorkOrder     `json:"workOrder"`
}

func scanWOHeader(row pgx.Row) (WorkOrder, error) {
	var wo WorkOrder
	err := row.Scan(
		&wo.ID, &wo.DocNo, &wo.BranchID, &wo.ItemID, &wo.ItemSKU, &wo.ItemName,
		&wo.BomID, &wo.BomVersion, &wo.RoutingID, &wo.SourceWarehouseID, &wo.TargetWarehouseID,
		&wo.ConsumptionMode, &wo.PlannedQty, &wo.ProducedQty, &wo.UomID,
		&wo.PostingDate, &wo.PlannedStartDate, &wo.PlannedEndDate, &wo.Status,
		&wo.StdMaterialCost, &wo.StdLaborCost, &wo.StdOverheadCost, &wo.StdTotalCost, &wo.StdUnitCost,
		&wo.ActualMaterialCost, &wo.ActualLaborCost, &wo.ActualOverheadCost, &wo.ActualTotalCost,
		&wo.FinishedGoodsCost, &wo.WipBalance, &wo.VarianceCost,
		&wo.Notes, &wo.Version, &wo.CreatedAt, &wo.UpdatedAt,
	)
	return wo, err
}

const woSelectCols = `
	w.id, w.doc_no, w.branch_id, w.item_id, i.sku, i.name,
	w.bom_id, w.bom_version, w.routing_id, w.source_warehouse_id, w.target_warehouse_id,
	w.consumption_mode, w.planned_qty::text, w.produced_qty::text, w.uom_id,
	w.posting_date::text, w.planned_start_date::text, w.planned_end_date::text, w.status,
	w.std_material_cost::text, w.std_labor_cost::text, w.std_overhead_cost::text, w.std_total_cost::text, w.std_unit_cost::text,
	w.actual_material_cost::text, w.actual_labor_cost::text, w.actual_overhead_cost::text, w.actual_total_cost::text,
	w.finished_goods_cost::text, w.wip_balance::text, w.variance_cost::text,
	w.notes, w.version, w.created_at, w.updated_at
`

func loadWODetailsTx(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, wo *WorkOrder) error {
	// Materials
	mrows, err := q.Query(ctx, `
		SELECT m.id, m.line_no, m.item_id, i.sku, i.name, m.uom_id,
		       m.bom_qty::text, m.scrap_percent::text, m.required_qty::text, m.issued_qty::text, m.std_unit_cost::text
		FROM mfg_wo_material m JOIN item i ON i.id = m.item_id
		WHERE m.work_order_id = $1 ORDER BY m.line_no ASC
	`, wo.ID)
	if err != nil {
		return err
	}
	mats := []WOMaterial{}
	for mrows.Next() {
		var m WOMaterial
		if err := mrows.Scan(&m.ID, &m.LineNo, &m.ItemID, &m.ItemSKU, &m.ItemName, &m.UomID, &m.BomQty, &m.ScrapPercent, &m.RequiredQty, &m.IssuedQty, &m.StdUnitCost); err != nil {
			mrows.Close()
			return err
		}
		mats = append(mats, m)
	}
	mrows.Close()
	wo.Materials = mats

	// Operations
	orows, err := q.Query(ctx, `
		SELECT o.id, o.sequence, o.work_center_id, wc.code, o.operation_name,
		       o.std_hours::text, o.actual_hours::text, o.completed_qty::text, o.scrap_qty::text, o.pending_qty::text,
		       o.labor_rate_per_hour::text, o.overhead_rate_per_hour::text
		FROM mfg_wo_operation o JOIN mfg_work_center wc ON wc.id = o.work_center_id
		WHERE o.work_order_id = $1 ORDER BY o.sequence ASC
	`, wo.ID)
	if err != nil {
		return err
	}
	ops := []WOOperation{}
	for orows.Next() {
		var op WOOperation
		if err := orows.Scan(&op.ID, &op.Sequence, &op.WorkCenterID, &op.WorkCenterCode, &op.OperationName, &op.StdHours, &op.ActualHours, &op.CompletedQty, &op.ScrapQty, &op.PendingQty, &op.LaborRatePerHour, &op.OverheadRatePerHour); err != nil {
			orows.Close()
			return err
		}
		ops = append(ops, op)
	}
	orows.Close()
	wo.Operations = ops

	// Issues
	irows, err := q.Query(ctx, `
		SELECT id, doc_no, branch_id, work_order_id, warehouse_id, posting_date::text,
		       is_backflush, total_cost::text, journal_entry_id, status, notes, cancel_reason, created_at
		FROM mfg_material_issue WHERE work_order_id = $1 ORDER BY created_at ASC
	`, wo.ID)
	if err != nil {
		return err
	}
	issues := []MaterialIssue{}
	for irows.Next() {
		var mi MaterialIssue
		if err := irows.Scan(&mi.ID, &mi.DocNo, &mi.BranchID, &mi.WorkOrderID, &mi.WarehouseID, &mi.PostingDate, &mi.IsBackflush, &mi.TotalCost, &mi.JournalEntryID, &mi.Status, &mi.Notes, &mi.CancelReason, &mi.CreatedAt); err != nil {
			irows.Close()
			return err
		}
		issues = append(issues, mi)
	}
	irows.Close()
	for i := range issues {
		lrows, err := q.Query(ctx, `
			SELECT l.id, l.item_id, it.sku, it.name, l.uom_id, l.qty::text, l.unit_cost::text, l.total_cost::text, l.batch_id, l.batch_no
			FROM mfg_material_issue_line l JOIN item it ON it.id = l.item_id
			WHERE l.issue_id = $1 ORDER BY l.id ASC
		`, issues[i].ID)
		if err != nil {
			return err
		}
		lines := []MaterialIssueLine{}
		for lrows.Next() {
			var ml MaterialIssueLine
			if err := lrows.Scan(&ml.ID, &ml.ItemID, &ml.ItemSKU, &ml.ItemName, &ml.UomID, &ml.Qty, &ml.UnitCost, &ml.TotalCost, &ml.BatchID, &ml.BatchNo); err != nil {
				lrows.Close()
				return err
			}
			lines = append(lines, ml)
		}
		lrows.Close()
		issues[i].Lines = lines
	}
	wo.Issues = issues

	// Outputs
	outRows, err := q.Query(ctx, `
		SELECT id, doc_no, branch_id, work_order_id, warehouse_id, item_id, uom_id,
		       qty::text, std_unit_cost::text, total_cost::text, batch_id, batch_no,
		       backflush_issue_id, journal_entry_id, posting_date::text, require_qc,
		       status, notes, cancel_reason, created_at
		FROM mfg_production_output WHERE work_order_id = $1 ORDER BY created_at ASC
	`, wo.ID)
	if err != nil {
		return err
	}
	outputs := []ProductionOutput{}
	for outRows.Next() {
		var po ProductionOutput
		if err := outRows.Scan(&po.ID, &po.DocNo, &po.BranchID, &po.WorkOrderID, &po.WarehouseID, &po.ItemID, &po.UomID, &po.Qty, &po.StdUnitCost, &po.TotalCost, &po.BatchID, &po.BatchNo, &po.BackflushIssueID, &po.JournalEntryID, &po.PostingDate, &po.RequireQC, &po.Status, &po.Notes, &po.CancelReason, &po.CreatedAt); err != nil {
			outRows.Close()
			return err
		}
		outputs = append(outputs, po)
	}
	outRows.Close()
	wo.Outputs = outputs

	// Job Cards
	jcs, err := loadJobCardsByWO(ctx, q, wo.ID)
	if err != nil {
		return err
	}
	wo.JobCards = jcs
	return nil
}

func (s *Service) ListWorkOrders(ctx context.Context, actor *auth.Actor, branchID, status, itemID, bomID, q string, limit, offset int) ([]WorkOrder, int, error) {
	if err := auth.Authorize(actor, "production:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if branchID != "" {
		where = append(where, "w.branch_id = $"+itoa(idx))
		args = append(args, branchID)
		idx++
	} else {
		where = append(where, "w.branch_id = ANY($"+itoa(idx)+")")
		args = append(args, actor.BranchIDs)
		idx++
	}
	if status != "" {
		where = append(where, "w.status = $"+itoa(idx))
		args = append(args, status)
		idx++
	}
	if itemID != "" {
		where = append(where, "w.item_id = $"+itoa(idx))
		args = append(args, itemID)
		idx++
	}
	if bomID != "" {
		where = append(where, "w.bom_id = $"+itoa(idx))
		args = append(args, bomID)
		idx++
	}
	if strings.TrimSpace(q) != "" {
		where = append(where, "(COALESCE(w.doc_no,'') ILIKE $"+itoa(idx)+" OR i.sku ILIKE $"+itoa(idx)+" OR i.name ILIKE $"+itoa(idx)+")")
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		idx++
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE `+cond+` ORDER BY w.created_at DESC LIMIT $`+itoa(idx)+` OFFSET $`+itoa(idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []WorkOrder{}
	for rows.Next() {
		wo, err := scanWOHeader(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, wo)
	}
	return out, total, rows.Err()
}

func (s *Service) GetWorkOrder(ctx context.Context, actor *auth.Actor, id string) (*WorkOrder, error) {
	wo, err := scanWOHeader(s.pool.QueryRow(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE w.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Work order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:view", wo.BranchID); err != nil {
		return nil, err
	}
	if err := loadWODetailsTx(ctx, s.pool, &wo); err != nil {
		return nil, err
	}
	return &wo, nil
}

func (s *Service) CreateWorkOrder(ctx context.Context, actor *auth.Actor, in WorkOrderInput, meta system.AuditMeta) (*WorkOrder, error) {
	if err := auth.Authorize(actor, "production:create", in.BranchID); err != nil {
		return nil, err
	}
	if in.BranchID == "" || in.BomID == "" || in.SourceWarehouseID == "" || in.TargetWarehouseID == "" {
		return nil, shared.BadRequest("Cabang, BOM, gudang asal, dan gudang tujuan wajib diisi.")
	}
	plannedQty, err := parsePosDec(in.PlannedQty, "plannedQty")
	if err != nil {
		return nil, err
	}
	// D-18: cegah overflow numeric di Postgres.
	if plannedQty.GreaterThan(decimal.NewFromInt(1_000_000_000)) {
		return nil, shared.BadRequest("plannedQty terlalu besar.")
	}
	// D-17: validasi tanggal selesai >= tanggal mulai.
	if in.PlannedStartDate != nil && in.PlannedEndDate != nil && *in.PlannedStartDate != "" && *in.PlannedEndDate != "" && *in.PlannedEndDate < *in.PlannedStartDate {
		return nil, shared.BadRequest("Tanggal selesai rencana tidak boleh sebelum tanggal mulai.")
	}
	// D-18: validasi format postingDate jika diisi.
	if pd := strings.TrimSpace(in.PostingDate); pd != "" {
		if _, err := time.Parse("2006-01-02", pd); err != nil {
			return nil, shared.BadRequest("Format tanggal posting tidak valid (gunakan YYYY-MM-DD).")
		}
	}
	mode := strings.TrimSpace(in.ConsumptionMode)
	if mode == "" {
		mode = "manual"
	}
	if mode != "manual" && mode != "backflush" {
		return nil, shared.BadRequest("consumptionMode harus 'manual' atau 'backflush'.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var bom BOM
	err = tx.QueryRow(ctx, `
		SELECT id, item_id, bom_version, output_qty::text, uom_id, routing_id,
		       std_material_cost::text, std_labor_cost::text, std_overhead_cost::text, std_total_cost::text, std_unit_cost::text, branch_id, status
		FROM mfg_bom WHERE id = $1
	`, in.BomID).Scan(&bom.ID, &bom.ItemID, &bom.BomVersion, &bom.OutputQty, &bom.UomID, &bom.RoutingID, &bom.StdMaterialCost, &bom.StdLaborCost, &bom.StdOverheadCost, &bom.StdTotalCost, &bom.StdUnitCost, &bom.BranchID, &bom.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("BOM tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if bom.BranchID != in.BranchID {
		return nil, shared.BadRequest("BOM bukan milik cabang work order.")
	}
	if bom.Status != "active" {
		return nil, shared.Conflict("BOM tidak aktif.")
	}
	// D-16: tolak qty pecahan untuk satuan bulat.
	var isIntOnly bool
	_ = tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, bom.UomID).Scan(&isIntOnly)
	if isIntOnly && !plannedQty.Equal(plannedQty.Truncate(0)) {
		return nil, shared.BadRequest("Kuantitas perintah kerja harus bilangan bulat untuk satuan ini.")
	}
	for _, wh := range []string{in.SourceWarehouseID, in.TargetWarehouseID} {
		if err := RequireWarehouseTx(ctx, tx, wh, in.BranchID); err != nil {
			return nil, err
		}
	}
	bomOutQty, _ := decimal.NewFromString(bom.OutputQty)
	ratio := plannedQty.Div(bomOutQty)
	stdMat, _ := decimal.NewFromString(bom.StdMaterialCost)
	stdLab, _ := decimal.NewFromString(bom.StdLaborCost)
	stdOvh, _ := decimal.NewFromString(bom.StdOverheadCost)
	stdMat = stdMat.Mul(ratio).Round(2)
	stdLab = stdLab.Mul(ratio).Round(2)
	stdOvh = stdOvh.Mul(ratio).Round(2)
	stdTot := stdMat.Add(stdLab).Add(stdOvh).Round(2)
	stdUnit := stdTot.Div(plannedQty).Round(2)

	woID := shared.NewID("wo")
	pDate := defaultDate(in.PostingDate)
	if _, err := tx.Exec(ctx, `
		INSERT INTO mfg_work_order (
			id, branch_id, item_id, bom_id, bom_version, routing_id,
			source_warehouse_id, target_warehouse_id, consumption_mode,
			planned_qty, uom_id, posting_date, planned_start_date, planned_end_date,
			status, std_material_cost, std_labor_cost, std_overhead_cost, std_total_cost, std_unit_cost,
			notes, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'draft',$15,$16,$17,$18,$19,$20,$21)
	`, woID, in.BranchID, bom.ItemID, bom.ID, bom.BomVersion, bom.RoutingID,
		in.SourceWarehouseID, in.TargetWarehouseID, mode,
		fmtQty(plannedQty), bom.UomID, pDate, in.PlannedStartDate, in.PlannedEndDate,
		fmtMoney(stdMat), fmtMoney(stdLab), fmtMoney(stdOvh), fmtMoney(stdTot), fmtMoney(stdUnit),
		strings.TrimSpace(in.Notes), actor.ID); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, in.BranchID, "create", "mfg_work_order", woID, nil, in, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetWorkOrder(ctx, actor, woID)
}

func (s *Service) UpdateWorkOrder(ctx context.Context, actor *auth.Actor, id string, in WorkOrderInput, meta system.AuditMeta) (*WorkOrder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var branchID, status string
	var version int
	err = tx.QueryRow(ctx, `SELECT branch_id, status, version FROM mfg_work_order WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &status, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Work order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:create", branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya work order draft yang dapat diubah.")
	}
	if in.Version != nil && *in.Version != version {
		return nil, shared.Conflict("Versi work order tidak cocok.")
	}
	if strings.TrimSpace(in.PlannedQty) != "" {
		pq, err := parsePosDec(in.PlannedQty, "plannedQty")
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE mfg_work_order SET planned_qty = $2 WHERE id = $1`, id, fmtQty(pq)); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(in.ConsumptionMode) != "" {
		if in.ConsumptionMode != "manual" && in.ConsumptionMode != "backflush" {
			return nil, shared.BadRequest("consumptionMode harus 'manual' atau 'backflush'.")
		}
		if _, err := tx.Exec(ctx, `UPDATE mfg_work_order SET consumption_mode = $2 WHERE id = $1`, id, in.ConsumptionMode); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE mfg_work_order SET notes = COALESCE(NULLIF($2,''), notes), version = version + 1, updated_at = now() WHERE id = $1`, id, strings.TrimSpace(in.Notes)); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetWorkOrder(ctx, actor, id)
}

func (s *Service) ReleaseWorkOrder(ctx context.Context, actor *auth.Actor, id string, version *int, postingDate, idempotencyKey string, meta system.AuditMeta) (*WorkOrder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var wo WorkOrder
	err = tx.QueryRow(ctx, `
		SELECT w.id, w.doc_no, w.branch_id, w.item_id, i.sku, i.name,
		       w.bom_id, w.bom_version, w.routing_id, w.source_warehouse_id, w.target_warehouse_id,
		       w.consumption_mode, w.planned_qty::text, w.produced_qty::text, w.uom_id,
		       w.posting_date::text, w.planned_start_date::text, w.planned_end_date::text, w.status,
		       w.std_material_cost::text, w.std_labor_cost::text, w.std_overhead_cost::text, w.std_total_cost::text, w.std_unit_cost::text,
		       w.actual_material_cost::text, w.actual_labor_cost::text, w.actual_overhead_cost::text, w.actual_total_cost::text,
		       w.finished_goods_cost::text, w.wip_balance::text, w.variance_cost::text,
		       w.notes, w.version, w.created_at, w.updated_at
		FROM mfg_work_order w JOIN item i ON i.id = w.item_id
		WHERE w.id = $1 FOR UPDATE OF w
	`, id).Scan(
		&wo.ID, &wo.DocNo, &wo.BranchID, &wo.ItemID, &wo.ItemSKU, &wo.ItemName,
		&wo.BomID, &wo.BomVersion, &wo.RoutingID, &wo.SourceWarehouseID, &wo.TargetWarehouseID,
		&wo.ConsumptionMode, &wo.PlannedQty, &wo.ProducedQty, &wo.UomID,
		&wo.PostingDate, &wo.PlannedStartDate, &wo.PlannedEndDate, &wo.Status,
		&wo.StdMaterialCost, &wo.StdLaborCost, &wo.StdOverheadCost, &wo.StdTotalCost, &wo.StdUnitCost,
		&wo.ActualMaterialCost, &wo.ActualLaborCost, &wo.ActualOverheadCost, &wo.ActualTotalCost,
		&wo.FinishedGoodsCost, &wo.WipBalance, &wo.VarianceCost,
		&wo.Notes, &wo.Version, &wo.CreatedAt, &wo.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Work order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:post", wo.BranchID); err != nil {
		return nil, err
	}
	reqHash := hashRequest("release_wo", id, defaultDate(postingDate))
	if cached, claimed, err := ClaimIdempotencyTx(ctx, tx, idempotencyKey, "wo_release", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res WorkOrder
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	if wo.Status != "draft" {
		return nil, shared.Conflict("Work order sudah dirilis atau tidak dalam status draft.")
	}
	if version != nil && *version != wo.Version {
		return nil, shared.Conflict("Versi work order tidak cocok.")
	}
	pDate := defaultDate(postingDate)
	if strings.TrimSpace(postingDate) == "" {
		pDate = wo.PostingDate
	}
	docNo, err := accounting.NextDocNumberTx(ctx, tx, "WO", wo.BranchID, pDate, "WO")
	if err != nil {
		return nil, err
	}
	// Snapshot BOM materials & routing operations at release time (AC-F8-01)
	var bomOutQtyStr string
	var bomRoutingID *string
	if err := tx.QueryRow(ctx, `SELECT output_qty::text, routing_id FROM mfg_bom WHERE id = $1`, wo.BomID).Scan(&bomOutQtyStr, &bomRoutingID); err != nil {
		return nil, err
	}
	bomOutQty, _ := decimal.NewFromString(bomOutQtyStr)
	plannedQty, _ := decimal.NewFromString(wo.PlannedQty)
	ratio := plannedQty.Div(bomOutQty)

	bomRows, err := tx.Query(ctx, `
		SELECT line_no, item_id, uom_id, qty::text, scrap_percent::text, std_unit_cost::text
		FROM mfg_bom_line WHERE bom_id = $1 ORDER BY line_no ASC
	`, wo.BomID)
	if err != nil {
		return nil, err
	}
	type bl struct {
		lineNo        int
		itemID, uomID string
		qty, scrap    decimal.Decimal
		unitCost      decimal.Decimal
	}
	var blines []bl
	for bomRows.Next() {
		var b bl
		var qs, ss, cs string
		if err := bomRows.Scan(&b.lineNo, &b.itemID, &b.uomID, &qs, &ss, &cs); err != nil {
			bomRows.Close()
			return nil, err
		}
		b.qty, _ = decimal.NewFromString(qs)
		b.scrap, _ = decimal.NewFromString(ss)
		b.unitCost, _ = decimal.NewFromString(cs)
		blines = append(blines, b)
	}
	bomRows.Close()

	_, _ = tx.Exec(ctx, `DELETE FROM mfg_wo_material WHERE work_order_id = $1`, wo.ID)
	stdMat := decimal.Zero
	for _, b := range blines {
		scaledQty := b.qty.Mul(ratio).Round(6)
		reqQty := EffectiveQty(scaledQty, b.scrap)
		stdMat = stdMat.Add(reqQty.Mul(b.unitCost).Round(2))
		if _, err := tx.Exec(ctx, `
			INSERT INTO mfg_wo_material (id, work_order_id, line_no, item_id, uom_id, bom_qty, scrap_percent, required_qty, issued_qty, std_unit_cost)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,0,$9)
		`, shared.NewID("wom"), wo.ID, b.lineNo, b.itemID, b.uomID, fmtQty(scaledQty), fmtPct(b.scrap), fmtQty(reqQty), fmtMoney(b.unitCost)); err != nil {
			return nil, err
		}
	}

	_, _ = tx.Exec(ctx, `DELETE FROM mfg_wo_operation WHERE work_order_id = $1`, wo.ID)
	stdLab := decimal.Zero
	stdOvh := decimal.Zero
	if bomRoutingID != nil && *bomRoutingID != "" {
		rops, err := loadRoutingOps(ctx, tx, *bomRoutingID)
		if err != nil {
			return nil, err
		}
		for _, op := range rops {
			h, _ := decimal.NewFromString(op.StdHours)
			scaledH := h.Mul(ratio).Round(6)
			lr, _ := decimal.NewFromString(op.LaborRatePerHour)
			or, _ := decimal.NewFromString(op.OverheadRatePerHour)
			stdLab = stdLab.Add(scaledH.Mul(lr).Round(2))
			stdOvh = stdOvh.Add(scaledH.Mul(or).Round(2))
			if _, err := tx.Exec(ctx, `
				INSERT INTO mfg_wo_operation (id, work_order_id, sequence, work_center_id, operation_name, std_hours, labor_rate_per_hour, overhead_rate_per_hour)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			`, shared.NewID("woo"), wo.ID, op.Sequence, op.WorkCenterID, op.OperationName, fmtQty(scaledH), fmtMoney(lr), fmtMoney(or)); err != nil {
				return nil, err
			}
		}
	}
	stdTot := stdMat.Add(stdLab).Add(stdOvh).Round(2)
	stdUnit := stdTot.Div(plannedQty).Round(2)

	if _, err := tx.Exec(ctx, `
		UPDATE mfg_work_order
		SET doc_no = $2, status = 'released', routing_id = $3,
		    std_material_cost = $4, std_labor_cost = $5, std_overhead_cost = $6,
		    std_total_cost = $7, std_unit_cost = $8,
		    released_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, wo.ID, docNo, bomRoutingID, fmtMoney(stdMat), fmtMoney(stdLab), fmtMoney(stdOvh), fmtMoney(stdTot), fmtMoney(stdUnit)); err != nil {
		return nil, err
	}
	wo.DocNo = &docNo
	wo.Status = "released"
	wo.StdMaterialCost = fmtMoney(stdMat)
	wo.StdLaborCost = fmtMoney(stdLab)
	wo.StdOverheadCost = fmtMoney(stdOvh)
	wo.StdTotalCost = fmtMoney(stdTot)
	wo.StdUnitCost = fmtMoney(stdUnit)
	wo.Version++
	if err := loadWODetailsTx(ctx, tx, &wo); err != nil {
		return nil, err
	}
	if err := CompleteIdempotencyTx(ctx, tx, idempotencyKey, 200, wo); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, wo.BranchID, "release", "mfg_work_order", wo.ID, nil, map[string]any{"docNo": docNo, "status": "released"}, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &wo, nil
}

func convertAllocs(in []AllocInput) ([]inventory.StockAllocation, error) {
	out := make([]inventory.StockAllocation, 0, len(in))
	for _, a := range in {
		q, err := parsePosDec(a.BaseQty, "allocations.baseQty")
		if err != nil {
			return nil, err
		}
		out = append(out, inventory.StockAllocation{
			BatchID:    a.BatchID,
			BatchNo:    a.BatchNo,
			MfgDate:    a.MfgDate,
			ExpiryDate: a.ExpiryDate,
			BaseQty:    q,
		})
	}
	return out, nil
}

func (s *Service) postMaterialIssueTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, woID string, in IssueInput, isBackflush bool, meta system.AuditMeta) (*MaterialIssue, *WorkOrder, error) {
	if len(in.Lines) == 0 {
		return nil, nil, shared.BadRequest("Minimal satu baris bahan wajib diisi.")
	}
	var wo WorkOrder
	err := tx.QueryRow(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE w.id = $1 FOR UPDATE OF w`, woID).Scan(
		&wo.ID, &wo.DocNo, &wo.BranchID, &wo.ItemID, &wo.ItemSKU, &wo.ItemName,
		&wo.BomID, &wo.BomVersion, &wo.RoutingID, &wo.SourceWarehouseID, &wo.TargetWarehouseID,
		&wo.ConsumptionMode, &wo.PlannedQty, &wo.ProducedQty, &wo.UomID,
		&wo.PostingDate, &wo.PlannedStartDate, &wo.PlannedEndDate, &wo.Status,
		&wo.StdMaterialCost, &wo.StdLaborCost, &wo.StdOverheadCost, &wo.StdTotalCost, &wo.StdUnitCost,
		&wo.ActualMaterialCost, &wo.ActualLaborCost, &wo.ActualOverheadCost, &wo.ActualTotalCost,
		&wo.FinishedGoodsCost, &wo.WipBalance, &wo.VarianceCost,
		&wo.Notes, &wo.Version, &wo.CreatedAt, &wo.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, shared.NotFound("Work order tidak ditemukan.")
	}
	if err != nil {
		return nil, nil, err
	}
	if wo.Status != "released" && wo.Status != "in_progress" && wo.Status != "partial" && wo.Status != "completed" {
		return nil, nil, shared.Conflict("Work order belum dirilis atau sudah ditutup/dibatalkan.")
	}
	whID := strings.TrimSpace(in.WarehouseID)
	if whID == "" {
		whID = wo.SourceWarehouseID
	}
	if err := RequireWarehouseTx(ctx, tx, whID, wo.BranchID); err != nil {
		return nil, nil, err
	}
	pDate := defaultDate(in.PostingDate)
	postingAt := parsePostingAt(pDate)
	docNo, err := accounting.NextDocNumberTx(ctx, tx, "WOI", wo.BranchID, pDate, "WOI")
	if err != nil {
		return nil, nil, err
	}
	issueID := shared.NewID("woi")
	if _, err := tx.Exec(ctx, `
		INSERT INTO mfg_material_issue (id, doc_no, branch_id, work_order_id, warehouse_id, posting_date, is_backflush, total_cost, status, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,0,'posted',$8,$9)
	`, issueID, docNo, wo.BranchID, wo.ID, whID, pDate, isBackflush, strings.TrimSpace(in.Notes), actor.ID); err != nil {
		return nil, nil, err
	}

	wipAccID, err := ResolveProdAccountTx(ctx, tx, "wip_account")
	if err != nil {
		return nil, nil, err
	}
	stockAccID, err := inventory.ResolveStockAccountTx(ctx, tx, whID)
	if err != nil {
		return nil, nil, err
	}

	totalCost := decimal.Zero
	issueLines := make([]MaterialIssueLine, 0, len(in.Lines))
	for _, li := range in.Lines {
		qty, err := parsePosDec(li.Qty, "lines.qty")
		if err != nil {
			return nil, nil, err
		}
		var sku, name, baseUom string
		var hasBatch bool
		if err := tx.QueryRow(ctx, `SELECT sku, name, base_uom_id, has_batch FROM item WHERE id = $1`, li.ItemID).Scan(&sku, &name, &baseUom, &hasBatch); err != nil {
			return nil, nil, shared.NotFound("Bahan tidak ditemukan.")
		}
		uomID := strings.TrimSpace(li.UomID)
		if uomID == "" {
			uomID = baseUom
		}
		if uomID != baseUom {
			return nil, nil, shared.BadRequest("Pemakaian bahan " + sku + " harus memakai satuan dasar barang.")
		}
		// D-07: larang barang jadi dipakai sebagai bahan baku work order sendiri.
		if li.ItemID == wo.ItemID {
			return nil, nil, shared.BadRequest("Barang hasil produksi (" + sku + ") tidak boleh dipakai sebagai bahan baku.")
		}
		// D-07: validasi keanggotaan BOM dan sisa kebutuhan bahan kecuali pemakaian tambahan berizin.
		if !isBackflush {
			var reqStr, issStr string
			bomErr := tx.QueryRow(ctx, `
				SELECT required_qty::text, issued_qty::text
				FROM mfg_wo_material
				WHERE work_order_id = $1 AND item_id = $2
			`, wo.ID, li.ItemID).Scan(&reqStr, &issStr)
			needsExtra := false
			extraMsg := ""
			if errors.Is(bomErr, pgx.ErrNoRows) {
				needsExtra = true
				extraMsg = "Bahan " + sku + " tidak ada dalam BOM work order."
			} else if bomErr != nil {
				return nil, nil, bomErr
			} else {
				reqQty, _ := decimal.NewFromString(reqStr)
				issQty, _ := decimal.NewFromString(issStr)
				if issQty.Add(qty).GreaterThan(reqQty) {
					needsExtra = true
					extraMsg = fmt.Sprintf("Pemakaian bahan %s melebihi sisa kebutuhan BOM (sisa %s, diminta %s).", sku, reqQty.Sub(issQty).String(), qty.String())
				}
			}
			if needsExtra {
				if !in.IsExtra {
					return nil, nil, shared.BadRequest(extraMsg + " Tandai sebagai pemakaian tambahan dengan alasan dan izin persetujuan produksi.")
				}
				if strings.TrimSpace(in.ExtraReason) == "" {
					return nil, nil, shared.BadRequest("Alasan pemakaian bahan tambahan wajib diisi.")
				}
				if err := auth.Authorize(actor, "production:approve", wo.BranchID); err != nil {
					return nil, nil, shared.Forbidden("Pemakaian bahan tambahan atau di luar BOM memerlukan izin persetujuan produksi.")
				}
			}
		}
		allocs, err := convertAllocs(li.Allocations)
		if err != nil {
			return nil, nil, err
		}
		// If batch item and no explicit allocations provided (e.g. backflush), pick FEFO/available batches automatically.
		if hasBatch && len(allocs) == 0 {
			rem := qty
			brows, err := tx.Query(ctx, `
				SELECT sbb.batch_id, b.batch_no, sbb.qty
				FROM stock_batch_balance sbb
				JOIN batch b ON b.id = sbb.batch_id
				WHERE sbb.item_id = $1 AND sbb.warehouse_id = $2 AND sbb.qty > 0
				  AND b.quality_status = 'tersedia' AND b.active = true
				  AND (b.expiry_date IS NULL OR b.expiry_date >= $3::date)
				ORDER BY b.expiry_date ASC NULLS LAST, b.created_at ASC
			`, li.ItemID, whID, pDate)
			if err != nil {
				return nil, nil, err
			}
			for brows.Next() && rem.IsPositive() {
				var bid, bno string
				var bq decimal.Decimal
				if err := brows.Scan(&bid, &bno, &bq); err != nil {
					brows.Close()
					return nil, nil, err
				}
				take := rem
				if bq.LessThan(take) {
					take = bq
				}
				idCopy, noCopy := bid, bno
				allocs = append(allocs, inventory.StockAllocation{BatchID: &idCopy, BatchNo: &noCopy, BaseQty: take})
				rem = rem.Sub(take)
			}
			brows.Close()
			if rem.IsPositive() {
				return nil, nil, shared.Conflict("Stok batch bahan " + sku + " tidak mencukupi.")
			}
		}
		lineID := shared.NewID("woil")
		mv, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:       li.ItemID,
			WarehouseID:  whID,
			BranchID:     wo.BranchID,
			PostingAt:    postingAt,
			PostingDate:  pDate,
			SourceType:   "mfg_material_issue",
			SourceID:     issueID,
			SourceLineID: lineID,
			QtyDelta:     qty.Neg(),
			BlockExpired: true,
			Allocations:  allocs,
		})
		if err != nil {
			return nil, nil, err
		}
		lineCost := mv.ValueDelta.Abs().Round(2)
		totalCost = totalCost.Add(lineCost)

		var primaryBatchID, primaryBatchNo *string
		if len(allocs) > 0 {
			for _, a := range allocs {
				bID := ""
				bNo := ""
				if a.BatchID != nil && *a.BatchID != "" {
					bID = *a.BatchID
				}
				if a.BatchNo != nil && *a.BatchNo != "" {
					bNo = *a.BatchNo
				}
				if bID == "" && bNo != "" {
					_ = tx.QueryRow(ctx, `SELECT id FROM batch WHERE item_id = $1 AND batch_no = $2`, li.ItemID, bNo).Scan(&bID)
				}
				if bID != "" {
					if bNo == "" {
						_ = tx.QueryRow(ctx, `SELECT batch_no FROM batch WHERE id = $1`, bID).Scan(&bNo)
					}
					if primaryBatchID == nil {
						bc, nc := bID, bNo
						primaryBatchID, primaryBatchNo = &bc, &nc
					}
					if _, err := tx.Exec(ctx, `
						INSERT INTO mfg_batch_link (id, work_order_id, issue_id, input_item_id, input_batch_id, qty, active)
						VALUES ($1,$2,$3,$4,$5,$6,true)
					`, shared.NewID("mbl"), wo.ID, issueID, li.ItemID, bID, fmtQty(a.BaseQty)); err != nil {
						return nil, nil, err
					}
				}
			}
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO mfg_material_issue_line (id, issue_id, item_id, uom_id, qty, unit_cost, total_cost, batch_id, batch_no)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		`, lineID, issueID, li.ItemID, uomID, fmtQty(qty), mv.UnitCost.StringFixed(6), fmtMoney(lineCost), primaryBatchID, primaryBatchNo); err != nil {
			return nil, nil, err
		}
		_, _ = tx.Exec(ctx, `
			UPDATE mfg_wo_material SET issued_qty = issued_qty + $3
			WHERE work_order_id = $1 AND item_id = $2
		`, wo.ID, li.ItemID, fmtQty(qty))

		issueLines = append(issueLines, MaterialIssueLine{
			ID: lineID, ItemID: li.ItemID, ItemSKU: sku, ItemName: name, UomID: uomID,
			Qty: fmtQty(qty), UnitCost: mv.UnitCost.StringFixed(6), TotalCost: fmtMoney(lineCost),
			BatchID: primaryBatchID, BatchNo: primaryBatchNo,
		})
	}

	var jeIDPtr *string
	if totalCost.IsPositive() {
		jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "WOI",
			DefaultPrefix: "WOI",
			BranchID:      wo.BranchID,
			PostingDate:   pDate,
			SourceType:    "mfg_material_issue",
			SourceID:      issueID,
			Purpose:       "post",
			Memo:          "Pemakaian bahan produksi " + docNo,
			Lines: []accounting.JournalLineInput{
				{AccountID: wipAccID, BranchID: wo.BranchID, Debit: totalCost, Credit: decimal.Zero, Memo: "WIP " + docNo},
				{AccountID: stockAccID, BranchID: wo.BranchID, Debit: decimal.Zero, Credit: totalCost, Memo: "Persediaan bahan " + docNo},
			},
		}, meta)
		if err != nil {
			return nil, nil, err
		}
		jeIDPtr = &jeID
	}

	if _, err := tx.Exec(ctx, `UPDATE mfg_material_issue SET total_cost = $2, journal_entry_id = $3 WHERE id = $1`, issueID, fmtMoney(totalCost), jeIDPtr); err != nil {
		return nil, nil, err
	}

	newStatus := wo.Status
	if newStatus == "released" {
		newStatus = "in_progress"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mfg_work_order
		SET actual_material_cost = actual_material_cost + $2,
		    actual_total_cost = actual_total_cost + $2,
		    wip_balance = wip_balance + $2,
		    status = $3,
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, wo.ID, fmtMoney(totalCost), newStatus); err != nil {
		return nil, nil, err
	}

	mi := &MaterialIssue{
		ID: issueID, DocNo: docNo, BranchID: wo.BranchID, WorkOrderID: wo.ID, WarehouseID: whID,
		PostingDate: pDate, IsBackflush: isBackflush, TotalCost: fmtMoney(totalCost),
		JournalEntryID: jeIDPtr, Status: "posted", Notes: strings.TrimSpace(in.Notes), Lines: issueLines,
	}
	updatedWO, err := scanWOHeader(tx.QueryRow(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE w.id = $1`, wo.ID))
	if err != nil {
		return nil, nil, err
	}
	if err := loadWODetailsTx(ctx, tx, &updatedWO); err != nil {
		return nil, nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, wo.BranchID, "issue", "mfg_work_order", wo.ID, nil, map[string]any{"issueId": issueID, "docNo": docNo, "totalCost": fmtMoney(totalCost)}, "", meta); err != nil {
		return nil, nil, err
	}
	return mi, &updatedWO, nil
}

func (s *Service) IssueMaterial(ctx context.Context, actor *auth.Actor, woID string, in IssueInput, idempotencyKey string, meta system.AuditMeta) (*IssueResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var branchID string
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM mfg_work_order WHERE id = $1`, woID).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Work order tidak ditemukan.")
		}
		return nil, err
	}
	if err := auth.Authorize(actor, "production:post", branchID); err != nil {
		return nil, err
	}
	rawLines, _ := json.Marshal(in.Lines)
	reqHash := hashRequest("wo_issue", woID, defaultDate(in.PostingDate), string(rawLines))
	if cached, claimed, err := ClaimIdempotencyTx(ctx, tx, idempotencyKey, "wo_issue", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res IssueResult
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	mi, wo, err := s.postMaterialIssueTx(ctx, tx, actor, woID, in, false, meta)
	if err != nil {
		return nil, err
	}
	res := &IssueResult{Issue: *mi, WorkOrder: *wo}
	if err := CompleteIdempotencyTx(ctx, tx, idempotencyKey, 201, res); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Service) cancelIssueTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, issueID, postingDate, reason string, meta system.AuditMeta) (*MaterialIssue, error) {
	var mi MaterialIssue
	err := tx.QueryRow(ctx, `
		SELECT id, doc_no, branch_id, work_order_id, warehouse_id, posting_date::text,
		       is_backflush, total_cost::text, journal_entry_id, status, notes, created_at
		FROM mfg_material_issue WHERE id = $1 FOR UPDATE
	`, issueID).Scan(&mi.ID, &mi.DocNo, &mi.BranchID, &mi.WorkOrderID, &mi.WarehouseID, &mi.PostingDate, &mi.IsBackflush, &mi.TotalCost, &mi.JournalEntryID, &mi.Status, &mi.Notes, &mi.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Dokumen pemakaian bahan tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if mi.Status == "cancelled" {
		return nil, shared.Conflict("Pemakaian bahan sudah dibatalkan.")
	}
	pDate := defaultDate(postingDate)
	postingAt := parsePostingAt(pDate)

	rows, err := tx.Query(ctx, `
		SELECT id, item_id, uom_id, qty::text, unit_cost::text, total_cost::text, batch_id, batch_no
		FROM mfg_material_issue_line WHERE issue_id = $1
	`, mi.ID)
	if err != nil {
		return nil, err
	}
	var lines []MaterialIssueLine
	for rows.Next() {
		var l MaterialIssueLine
		if err := rows.Scan(&l.ID, &l.ItemID, &l.UomID, &l.Qty, &l.UnitCost, &l.TotalCost, &l.BatchID, &l.BatchNo); err != nil {
			rows.Close()
			return nil, err
		}
		lines = append(lines, l)
	}
	rows.Close()

	for _, l := range lines {
		qty, _ := decimal.NewFromString(l.Qty)
		uc, _ := decimal.NewFromString(l.UnitCost)
		tc, _ := decimal.NewFromString(l.TotalCost)
		allocs, err := allocationsFromLedgerTx(ctx, tx, "mfg_material_issue", mi.ID, l.ID)
		if err != nil {
			return nil, err
		}
		if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:       l.ItemID,
			WarehouseID:  mi.WarehouseID,
			BranchID:     mi.BranchID,
			PostingAt:    postingAt,
			PostingDate:  pDate,
			SourceType:   "mfg_material_issue_cancel",
			SourceID:     mi.ID,
			SourceLineID: l.ID,
			QtyDelta:     qty,
			UnitCost:     uc,
			ValueDelta:   &tc,
			Allocations:  allocs,
		}); err != nil {
			return nil, err
		}
		_, _ = tx.Exec(ctx, `
			UPDATE mfg_wo_material SET issued_qty = GREATEST(issued_qty - $3, 0)
			WHERE work_order_id = $1 AND item_id = $2
		`, mi.WorkOrderID, l.ItemID, fmtQty(qty))
	}

	_, _ = tx.Exec(ctx, `UPDATE mfg_batch_link SET active = false WHERE issue_id = $1`, mi.ID)

	totalCost, _ := decimal.NewFromString(mi.TotalCost)
	var revJEID *string
	if totalCost.IsPositive() {
		wipAccID, err := ResolveProdAccountTx(ctx, tx, "wip_account")
		if err != nil {
			return nil, err
		}
		stockAccID, err := inventory.ResolveStockAccountTx(ctx, tx, mi.WarehouseID)
		if err != nil {
			return nil, err
		}
		reversesID := ""
		if mi.JournalEntryID != nil {
			reversesID = *mi.JournalEntryID
		}
		jid, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "WOI",
			DefaultPrefix: "WOI",
			BranchID:      mi.BranchID,
			PostingDate:   pDate,
			SourceType:    "mfg_material_issue_cancel",
			SourceID:      mi.ID,
			Purpose:       "reverse",
			ReversesID:    reversesID,
			Memo:          "Batal pemakaian bahan " + mi.DocNo + ": " + reason,
			Lines: []accounting.JournalLineInput{
				{AccountID: stockAccID, BranchID: mi.BranchID, Debit: totalCost, Credit: decimal.Zero, Memo: "Balik persediaan " + mi.DocNo},
				{AccountID: wipAccID, BranchID: mi.BranchID, Debit: decimal.Zero, Credit: totalCost, Memo: "Balik WIP " + mi.DocNo},
			},
		}, meta)
		if err != nil {
			return nil, err
		}
		revJEID = &jid
	}

	if _, err := tx.Exec(ctx, `
		UPDATE mfg_material_issue
		SET status = 'cancelled', cancel_reason = $2, cancelled_at = now(), reversal_journal_entry_id = $3
		WHERE id = $1
	`, mi.ID, reason, revJEID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mfg_work_order
		SET actual_material_cost = actual_material_cost - $2,
		    actual_total_cost = actual_total_cost - $2,
		    wip_balance = wip_balance - $2,
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, mi.WorkOrderID, fmtMoney(totalCost)); err != nil {
		return nil, err
	}
	mi.Status = "cancelled"
	mi.CancelReason = reason
	mi.Lines = lines
	return &mi, nil
}

func (s *Service) CancelIssue(ctx context.Context, actor *auth.Actor, woID, issueID, postingDate, reason, idempotencyKey string, meta system.AuditMeta) (*IssueResult, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var branchID string
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM mfg_work_order WHERE id = $1`, woID).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Work order tidak ditemukan.")
		}
		return nil, err
	}
	if err := auth.Authorize(actor, "production:cancel", branchID); err != nil {
		return nil, err
	}
	reqHash := hashRequest("wo_issue_cancel", woID, issueID, reason)
	if cached, claimed, err := ClaimIdempotencyTx(ctx, tx, idempotencyKey, "wo_issue_cancel", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res IssueResult
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	if err := lockOpenWorkOrderTx(ctx, tx, woID); err != nil {
		return nil, err
	}
	// The issue must belong to the work order whose branch was just authorised.
	var isBackflush bool
	err = tx.QueryRow(ctx, `SELECT is_backflush FROM mfg_material_issue WHERE id = $1 AND work_order_id = $2`, issueID, woID).Scan(&isBackflush)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Dokumen pemakaian bahan tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if isBackflush {
		return nil, shared.Conflict("Pemakaian backflush dibatalkan lewat pembatalan hasil produksinya.")
	}
	mi, err := s.cancelIssueTx(ctx, tx, actor, issueID, postingDate, reason, meta)
	if err != nil {
		return nil, err
	}
	wo, err := scanWOHeader(tx.QueryRow(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE w.id = $1`, woID))
	if err != nil {
		return nil, err
	}
	if err := loadWODetailsTx(ctx, tx, &wo); err != nil {
		return nil, err
	}
	res := &IssueResult{Issue: *mi, WorkOrder: wo}
	if err := CompleteIdempotencyTx(ctx, tx, idempotencyKey, 200, res); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, branchID, "cancel", "mfg_material_issue", issueID, nil, res.Issue, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Service) RecordOutput(ctx context.Context, actor *auth.Actor, woID string, in OutputInput, idempotencyKey string, meta system.AuditMeta) (*OutputResult, error) {
	qty, err := parsePosDec(in.Qty, "qty")
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var wo WorkOrder
	err = tx.QueryRow(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE w.id = $1 FOR UPDATE OF w`, woID).Scan(
		&wo.ID, &wo.DocNo, &wo.BranchID, &wo.ItemID, &wo.ItemSKU, &wo.ItemName,
		&wo.BomID, &wo.BomVersion, &wo.RoutingID, &wo.SourceWarehouseID, &wo.TargetWarehouseID,
		&wo.ConsumptionMode, &wo.PlannedQty, &wo.ProducedQty, &wo.UomID,
		&wo.PostingDate, &wo.PlannedStartDate, &wo.PlannedEndDate, &wo.Status,
		&wo.StdMaterialCost, &wo.StdLaborCost, &wo.StdOverheadCost, &wo.StdTotalCost, &wo.StdUnitCost,
		&wo.ActualMaterialCost, &wo.ActualLaborCost, &wo.ActualOverheadCost, &wo.ActualTotalCost,
		&wo.FinishedGoodsCost, &wo.WipBalance, &wo.VarianceCost,
		&wo.Notes, &wo.Version, &wo.CreatedAt, &wo.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Work order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:post", wo.BranchID); err != nil {
		return nil, err
	}
	rawIn, _ := json.Marshal(in)
	reqHash := hashRequest("wo_output", woID, string(rawIn))
	if cached, claimed, err := ClaimIdempotencyTx(ctx, tx, idempotencyKey, "wo_output", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res OutputResult
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	if wo.Status != "released" && wo.Status != "in_progress" && wo.Status != "partial" {
		return nil, shared.Conflict("Work order tidak dapat menerima hasil pada status saat ini.")
	}
	planned, _ := decimal.NewFromString(wo.PlannedQty)
	produced, _ := decimal.NewFromString(wo.ProducedQty)
	if produced.Add(qty).GreaterThan(planned) {
		return nil, shared.Conflict("Hasil melebihi sisa rencana work order (" + fmtQty(planned.Sub(produced)) + ").")
	}
	if u := strings.TrimSpace(in.UomID); u != "" && u != wo.UomID {
		return nil, shared.BadRequest("Hasil produksi harus memakai satuan work order.")
	}
	var fgHasBatch, fgHasSerial bool
	if err := tx.QueryRow(ctx, `SELECT has_batch, has_serial FROM item WHERE id = $1`, wo.ItemID).Scan(&fgHasBatch, &fgHasSerial); err != nil {
		return nil, err
	}
	if in.RequireQC && (!fgHasBatch || fgHasSerial) {
		return nil, shared.BadRequest("Inspeksi hasil produksi hanya bisa menahan barang ber-batch tanpa nomor seri.")
	}
	if fgHasBatch {
		for _, a := range in.Allocations[min(1, len(in.Allocations)):] {
			if !sameText(a.BatchNo, in.Allocations[0].BatchNo) || !sameText(a.BatchID, in.Allocations[0].BatchID) {
				return nil, shared.BadRequest("Satu hasil produksi hanya boleh satu batch.")
			}
		}
	}
	pDate := defaultDate(in.PostingDate)
	postingAt := parsePostingAt(pDate)
	whID := strings.TrimSpace(in.WarehouseID)
	if whID == "" {
		whID = wo.TargetWarehouseID
	}
	if err := RequireWarehouseTx(ctx, tx, whID, wo.BranchID); err != nil {
		return nil, err
	}

	// If backflush mode, consume materials atomically before posting output (AC-F8-05)
	var backflushIssueID *string
	if wo.ConsumptionMode == "backflush" {
		plannedQty, _ := decimal.NewFromString(wo.PlannedQty)
		ratio := qty.Div(plannedQty)
		allocMap := map[string][]AllocInput{}
		for _, ba := range in.BackflushAllocations {
			allocMap[ba.ItemID] = ba.Allocations
		}
		mrows, err := tx.Query(ctx, `SELECT item_id, uom_id, required_qty::text FROM mfg_wo_material WHERE work_order_id = $1 ORDER BY line_no ASC`, wo.ID)
		if err != nil {
			return nil, err
		}
		var bLines []IssueLineInput
		for mrows.Next() {
			var mid, muom, rqStr string
			if err := mrows.Scan(&mid, &muom, &rqStr); err != nil {
				mrows.Close()
				return nil, err
			}
			rq, _ := decimal.NewFromString(rqStr)
			need := rq.Mul(ratio).Round(6)
			if need.IsPositive() {
				bLines = append(bLines, IssueLineInput{
					ItemID:      mid,
					UomID:       muom,
					Qty:         fmtQty(need),
					Allocations: allocMap[mid],
				})
			}
		}
		mrows.Close()
		if len(bLines) > 0 {
			bfIssue, _, err := s.postMaterialIssueTx(ctx, tx, actor, wo.ID, IssueInput{
				PostingDate: pDate,
				WarehouseID: wo.SourceWarehouseID,
				Notes:       "Backflush hasil produksi",
				Lines:       bLines,
			}, true, meta)
			if err != nil {
				return nil, err // rolls back entire transaction (AC-F8-05)
			}
			bfID := bfIssue.ID
			backflushIssueID = &bfID
		}
	}

	stdUnitCost, _ := decimal.NewFromString(wo.StdUnitCost)
	totalCost := qty.Mul(stdUnitCost).Round(2)

	docNo, err := accounting.NextDocNumberTx(ctx, tx, "WOO", wo.BranchID, pDate, "WOO")
	if err != nil {
		return nil, err
	}
	outputID := shared.NewID("woout")
	uomID := strings.TrimSpace(in.UomID)
	if uomID == "" {
		uomID = wo.UomID
	}
	allocs, err := convertAllocs(in.Allocations)
	if err != nil {
		return nil, err
	}

	mv, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
		ItemID:       wo.ItemID,
		WarehouseID:  whID,
		BranchID:     wo.BranchID,
		PostingAt:    postingAt,
		PostingDate:  pDate,
		SourceType:   "mfg_production_output",
		SourceID:     outputID,
		SourceLineID: outputID,
		QtyDelta:     qty,
		UnitCost:     stdUnitCost,
		ValueDelta:   &totalCost,
		Allocations:  allocs,
	})
	if err != nil {
		return nil, err
	}
	_ = mv

	var outBatchID, outBatchNo *string
	if len(allocs) > 0 {
		for _, a := range allocs {
			bNo := ""
			if a.BatchNo != nil {
				bNo = strings.TrimSpace(*a.BatchNo)
			}
			bID := ""
			if a.BatchID != nil && *a.BatchID != "" {
				bID = *a.BatchID
			}
			if bID == "" && bNo != "" {
				_ = tx.QueryRow(ctx, `SELECT id FROM batch WHERE item_id = $1 AND batch_no = $2`, wo.ItemID, bNo).Scan(&bID)
			}
			if bID != "" {
				if bNo == "" {
					_ = tx.QueryRow(ctx, `SELECT batch_no FROM batch WHERE id = $1`, bID).Scan(&bNo)
				}
				bc, nc := bID, bNo
				outBatchID, outBatchNo = &bc, &nc
				var quality string
				if err := tx.QueryRow(ctx, `SELECT quality_status FROM batch WHERE id = $1 FOR UPDATE`, bID).Scan(&quality); err != nil {
					return nil, err
				}
				if in.RequireQC {
					if quality == "ditolak" {
						return nil, shared.Conflict("Batch " + bNo + " sudah ditolak inspeksi. Pakai nomor batch baru.")
					}
					if _, err := tx.Exec(ctx, `UPDATE batch SET quality_status = 'ditahan', updated_at = now() WHERE id = $1`, bID); err != nil {
						return nil, err
					}
				}
				break
			}
		}
	}

	wipAccID, err := ResolveProdAccountTx(ctx, tx, "wip_account")
	if err != nil {
		return nil, err
	}
	fgStockAccID, err := inventory.ResolveStockAccountTx(ctx, tx, whID)
	if err != nil {
		return nil, err
	}
	var jeIDPtr *string
	if totalCost.IsPositive() {
		jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "WOO",
			DefaultPrefix: "WOO",
			BranchID:      wo.BranchID,
			PostingDate:   pDate,
			SourceType:    "mfg_production_output",
			SourceID:      outputID,
			Purpose:       "post",
			Memo:          "Hasil produksi " + docNo,
			Lines: []accounting.JournalLineInput{
				{AccountID: fgStockAccID, BranchID: wo.BranchID, Debit: totalCost, Credit: decimal.Zero, Memo: "Barang jadi " + docNo},
				{AccountID: wipAccID, BranchID: wo.BranchID, Debit: decimal.Zero, Credit: totalCost, Memo: "WIP " + docNo},
			},
		}, meta)
		if err != nil {
			return nil, err
		}
		jeIDPtr = &jeID
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO mfg_production_output (
			id, doc_no, branch_id, work_order_id, warehouse_id, item_id, uom_id,
			qty, std_unit_cost, total_cost, batch_id, batch_no, backflush_issue_id,
			journal_entry_id, posting_date, require_qc, status, notes, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,'posted',$17,$18)
	`, outputID, docNo, wo.BranchID, wo.ID, whID, wo.ItemID, uomID,
		fmtQty(qty), fmtMoney(stdUnitCost), fmtMoney(totalCost), outBatchID, outBatchNo, backflushIssueID,
		jeIDPtr, pDate, in.RequireQC, strings.TrimSpace(in.Notes), actor.ID); err != nil {
		return nil, err
	}

	// Link output batch to all active input batches consumed in this WO (AC-F8-08)
	if outBatchID != nil && *outBatchID != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO mfg_batch_link (id, work_order_id, issue_id, output_id, input_item_id, input_batch_id, output_item_id, output_batch_id, qty, active)
			SELECT 'mbl-' || md5(random()::text || clock_timestamp()::text || id), work_order_id, issue_id, $2, input_item_id, input_batch_id, $3, $4, qty, true
			FROM (
				SELECT DISTINCT ON (input_batch_id) id, work_order_id, issue_id, input_item_id, input_batch_id, qty
				FROM mfg_batch_link
				WHERE work_order_id = $1 AND output_batch_id IS NULL AND active = true
				ORDER BY input_batch_id, created_at ASC
			) src
		`, wo.ID, outputID, wo.ItemID, *outBatchID); err != nil {
			return nil, err
		}
	}

	prevProduced, _ := decimal.NewFromString(wo.ProducedQty)
	plannedQty, _ := decimal.NewFromString(wo.PlannedQty)
	newProduced := prevProduced.Add(qty)
	newStatus := "partial"
	if newProduced.GreaterThanOrEqual(plannedQty) {
		newStatus = "completed"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mfg_work_order
		SET produced_qty = produced_qty + $2,
		    finished_goods_cost = finished_goods_cost + $3,
		    wip_balance = wip_balance - $3,
		    status = $4,
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, wo.ID, fmtQty(qty), fmtMoney(totalCost), newStatus); err != nil {
		return nil, err
	}

	var qiObj any
	if in.RequireQC {
		qiID := shared.NewID("qi")
		qiNo, err := accounting.NextDocNumberTx(ctx, tx, "QI", wo.BranchID, pDate, "QI")
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO quality_inspection (
				id, doc_no, branch_id, source_type, source_id, source_doc_no,
				item_id, batch_id, warehouse_id, target_warehouse_id,
				qty, unit_cost, status, inspection_date, created_by
			) VALUES ($1,$2,$3,'production_output',$4,$5,$6,$7,$8,$8,$9,$10,'draft',$11,$12)
		`, qiID, qiNo, wo.BranchID, outputID, docNo, wo.ItemID, outBatchID, whID, fmtQty(qty), fmtMoney(stdUnitCost), pDate, actor.ID); err != nil {
			return nil, err
		}
		qiObj = map[string]any{"id": qiID, "docNo": qiNo, "status": "draft", "sourceType": "production_output", "sourceId": outputID}
	}

	po := ProductionOutput{
		ID: outputID, DocNo: docNo, BranchID: wo.BranchID, WorkOrderID: wo.ID, WarehouseID: whID,
		ItemID: wo.ItemID, UomID: uomID, Qty: fmtQty(qty), StdUnitCost: fmtMoney(stdUnitCost),
		TotalCost: fmtMoney(totalCost), BatchID: outBatchID, BatchNo: outBatchNo,
		BackflushIssueID: backflushIssueID, JournalEntryID: jeIDPtr, PostingDate: pDate,
		RequireQC: in.RequireQC, Status: "posted", Notes: strings.TrimSpace(in.Notes),
	}
	updatedWO, err := scanWOHeader(tx.QueryRow(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE w.id = $1`, wo.ID))
	if err != nil {
		return nil, err
	}
	if err := loadWODetailsTx(ctx, tx, &updatedWO); err != nil {
		return nil, err
	}
	res := &OutputResult{Output: po, WorkOrder: updatedWO, Inspection: qiObj}
	if err := CompleteIdempotencyTx(ctx, tx, idempotencyKey, 201, res); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, wo.BranchID, "output", "mfg_work_order", wo.ID, nil, map[string]any{"outputId": outputID, "docNo": docNo, "qty": fmtQty(qty)}, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return res, nil
}

func sameText(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return strings.TrimSpace(*a) == strings.TrimSpace(*b)
}

func (s *Service) CancelOutput(ctx context.Context, actor *auth.Actor, woID, outputID, postingDate, reason, idempotencyKey string, meta system.AuditMeta) (*OutputResult, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var po ProductionOutput
	err = tx.QueryRow(ctx, `
		SELECT id, doc_no, branch_id, work_order_id, warehouse_id, item_id, uom_id,
		       qty::text, std_unit_cost::text, total_cost::text, batch_id, batch_no,
		       backflush_issue_id, journal_entry_id, posting_date::text, require_qc, status, notes, created_at
		FROM mfg_production_output WHERE id = $1 AND work_order_id = $2 FOR UPDATE
	`, outputID, woID).Scan(&po.ID, &po.DocNo, &po.BranchID, &po.WorkOrderID, &po.WarehouseID, &po.ItemID, &po.UomID,
		&po.Qty, &po.StdUnitCost, &po.TotalCost, &po.BatchID, &po.BatchNo,
		&po.BackflushIssueID, &po.JournalEntryID, &po.PostingDate, &po.RequireQC, &po.Status, &po.Notes, &po.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Hasil produksi tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:cancel", po.BranchID); err != nil {
		return nil, err
	}
	reqHash := hashRequest("wo_output_cancel", woID, outputID, reason)
	if cached, claimed, err := ClaimIdempotencyTx(ctx, tx, idempotencyKey, "wo_output_cancel", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res OutputResult
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	if po.Status == "cancelled" {
		return nil, shared.Conflict("Hasil produksi sudah dibatalkan.")
	}
	if err := lockOpenWorkOrderTx(ctx, tx, woID); err != nil {
		return nil, err
	}
	pDate := defaultDate(postingDate)
	postingAt := parsePostingAt(pDate)
	qty, _ := decimal.NewFromString(po.Qty)
	tc, _ := decimal.NewFromString(po.TotalCost)
	negTC := tc.Neg()

	allocs, err := allocationsFromLedgerTx(ctx, tx, "mfg_production_output", po.ID, po.ID)
	if err != nil {
		return nil, err
	}
	mv, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
		ItemID:           po.ItemID,
		WarehouseID:      po.WarehouseID,
		BranchID:         po.BranchID,
		PostingAt:        postingAt,
		PostingDate:      pDate,
		SourceType:       "mfg_production_output_cancel",
		SourceID:         po.ID,
		SourceLineID:     po.ID,
		QtyDelta:         qty.Neg(),
		ValueDelta:       &negTC,
		AllowHoldQuality: true,
		Allocations:      allocs,
	})
	if err != nil {
		return nil, err
	}
	_, _ = tx.Exec(ctx, `UPDATE mfg_batch_link SET active = false WHERE output_id = $1`, po.ID)

	var revJEID *string
	if tc.IsPositive() {
		wipAccID, err := ResolveProdAccountTx(ctx, tx, "wip_account")
		if err != nil {
			return nil, err
		}
		fgStockAccID, err := inventory.ResolveStockAccountTx(ctx, tx, po.WarehouseID)
		if err != nil {
			return nil, err
		}
		reversesID := ""
		if po.JournalEntryID != nil {
			reversesID = *po.JournalEntryID
		}
		// The ledger may release less or more than the standard value once the
		// moving average has moved; WIP gets the standard back, the rest is variance.
		stockValue := mv.ValueDelta.Abs()
		lines := []accounting.JournalLineInput{
			{AccountID: wipAccID, BranchID: po.BranchID, Debit: tc, Credit: decimal.Zero, Memo: "Balik WIP " + po.DocNo},
		}
		if stockValue.IsPositive() {
			lines = append(lines, accounting.JournalLineInput{AccountID: fgStockAccID, BranchID: po.BranchID, Debit: decimal.Zero, Credit: stockValue, Memo: "Balik barang jadi " + po.DocNo})
		}
		if diff := tc.Sub(stockValue); !diff.IsZero() {
			varAccID, err := ResolveProdAccountTx(ctx, tx, "variance_account")
			if err != nil {
				return nil, err
			}
			line := accounting.JournalLineInput{AccountID: varAccID, BranchID: po.BranchID, Debit: decimal.Zero, Credit: diff, Memo: "Selisih rata-rata " + po.DocNo}
			if diff.IsNegative() {
				line.Debit, line.Credit = diff.Neg(), decimal.Zero
			}
			lines = append(lines, line)
		}
		jid, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "WOO",
			DefaultPrefix: "WOO",
			BranchID:      po.BranchID,
			PostingDate:   pDate,
			SourceType:    "mfg_production_output_cancel",
			SourceID:      po.ID,
			Purpose:       "reverse",
			ReversesID:    reversesID,
			Memo:          "Batal hasil produksi " + po.DocNo + ": " + reason,
			Lines:         lines,
		}, meta)
		if err != nil {
			return nil, err
		}
		revJEID = &jid
	}

	if _, err := tx.Exec(ctx, `
		UPDATE mfg_production_output
		SET status = 'cancelled', cancel_reason = $2, cancelled_at = now(), reversal_journal_entry_id = $3
		WHERE id = $1
	`, po.ID, reason, revJEID); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE mfg_work_order
		SET produced_qty = GREATEST(produced_qty - $2, 0),
		    finished_goods_cost = finished_goods_cost - $3,
		    wip_balance = wip_balance + $3,
		    status = CASE WHEN GREATEST(produced_qty - $2, 0) > 0 THEN 'partial' ELSE 'in_progress' END,
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, po.WorkOrderID, fmtQty(qty), fmtMoney(tc)); err != nil {
		return nil, err
	}

	// A pending inspection of this output must not be decidable any more.
	voided, err := tx.Exec(ctx, `DELETE FROM quality_inspection WHERE source_type = 'production_output' AND source_id = $1 AND status = 'draft'`, po.ID)
	if err != nil {
		return nil, err
	}
	if voided.RowsAffected() > 0 && po.BatchID != nil {
		if _, err := tx.Exec(ctx, `
			UPDATE batch SET quality_status = 'tersedia', updated_at = now()
			WHERE id = $1 AND quality_status = 'ditahan'
			  AND NOT EXISTS (SELECT 1 FROM quality_inspection WHERE batch_id = $1 AND status IN ('draft', 'failed', 'returned'))
		`, *po.BatchID); err != nil {
			return nil, err
		}
	}

	// Cancel paired backflush issue atomically if present
	if po.BackflushIssueID != nil && *po.BackflushIssueID != "" {
		if _, err := s.cancelIssueTx(ctx, tx, actor, *po.BackflushIssueID, pDate, "Batal otomatis dari hasil produksi "+po.DocNo, meta); err != nil {
			return nil, err
		}
	}

	po.Status = "cancelled"
	po.CancelReason = reason
	wo, err := scanWOHeader(tx.QueryRow(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE w.id = $1`, woID))
	if err != nil {
		return nil, err
	}
	if err := loadWODetailsTx(ctx, tx, &wo); err != nil {
		return nil, err
	}
	res := &OutputResult{Output: po, WorkOrder: wo}
	if err := CompleteIdempotencyTx(ctx, tx, idempotencyKey, 200, res); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, po.BranchID, "cancel", "mfg_production_output", outputID, nil, po, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Service) CloseWorkOrder(ctx context.Context, actor *auth.Actor, woID, postingDate, reason, idempotencyKey string, meta system.AuditMeta) (*WorkOrder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var wo WorkOrder
	err = tx.QueryRow(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE w.id = $1 FOR UPDATE OF w`, woID).Scan(
		&wo.ID, &wo.DocNo, &wo.BranchID, &wo.ItemID, &wo.ItemSKU, &wo.ItemName,
		&wo.BomID, &wo.BomVersion, &wo.RoutingID, &wo.SourceWarehouseID, &wo.TargetWarehouseID,
		&wo.ConsumptionMode, &wo.PlannedQty, &wo.ProducedQty, &wo.UomID,
		&wo.PostingDate, &wo.PlannedStartDate, &wo.PlannedEndDate, &wo.Status,
		&wo.StdMaterialCost, &wo.StdLaborCost, &wo.StdOverheadCost, &wo.StdTotalCost, &wo.StdUnitCost,
		&wo.ActualMaterialCost, &wo.ActualLaborCost, &wo.ActualOverheadCost, &wo.ActualTotalCost,
		&wo.FinishedGoodsCost, &wo.WipBalance, &wo.VarianceCost,
		&wo.Notes, &wo.Version, &wo.CreatedAt, &wo.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Work order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:post", wo.BranchID); err != nil {
		return nil, err
	}
	reqHash := hashRequest("wo_close", woID, defaultDate(postingDate))
	if cached, claimed, err := ClaimIdempotencyTx(ctx, tx, idempotencyKey, "wo_close", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res WorkOrder
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	if wo.Status == "closed" || wo.Status == "cancelled" || wo.Status == "draft" {
		return nil, shared.Conflict("Work order tidak dapat ditutup pada status saat ini.")
	}
	pDate := defaultDate(postingDate)
	actualTot, _ := decimal.NewFromString(wo.ActualTotalCost)
	fgCost, _ := decimal.NewFromString(wo.FinishedGoodsCost)
	variance := actualTot.Sub(fgCost).Round(2)

	var closeJEID *string
	if !variance.IsZero() {
		wipAccID, err := ResolveProdAccountTx(ctx, tx, "wip_account")
		if err != nil {
			return nil, err
		}
		varAccID, err := ResolveProdAccountTx(ctx, tx, "variance_account")
		if err != nil {
			return nil, err
		}
		var lines []accounting.JournalLineInput
		if variance.IsPositive() {
			// Loss: Dr Variance / Cr WIP
			lines = []accounting.JournalLineInput{
				{AccountID: varAccID, BranchID: wo.BranchID, Debit: variance, Credit: decimal.Zero, Memo: "Selisih rugi produksi"},
				{AccountID: wipAccID, BranchID: wo.BranchID, Debit: decimal.Zero, Credit: variance, Memo: "Tutup WIP"},
			}
		} else {
			absVar := variance.Abs()
			lines = []accounting.JournalLineInput{
				{AccountID: wipAccID, BranchID: wo.BranchID, Debit: absVar, Credit: decimal.Zero, Memo: "Tutup WIP"},
				{AccountID: varAccID, BranchID: wo.BranchID, Debit: decimal.Zero, Credit: absVar, Memo: "Selisih untung produksi"},
			}
		}
		jid, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "WOC",
			DefaultPrefix: "WOC",
			BranchID:      wo.BranchID,
			PostingDate:   pDate,
			SourceType:    "mfg_work_order_close",
			SourceID:      wo.ID,
			Purpose:       "close",
			Memo:          "Tutup work order: " + reason,
			Lines:         lines,
		}, meta)
		if err != nil {
			return nil, err
		}
		closeJEID = &jid
	}

	if _, err := tx.Exec(ctx, `
		UPDATE mfg_work_order
		SET status = 'closed', variance_cost = $2, wip_balance = 0.00,
		    close_journal_entry_id = $3, closed_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, wo.ID, fmtMoney(variance), closeJEID); err != nil {
		return nil, err
	}
	wo.Status = "closed"
	wo.VarianceCost = fmtMoney(variance)
	wo.WipBalance = "0.00"
	wo.Version++
	if err := loadWODetailsTx(ctx, tx, &wo); err != nil {
		return nil, err
	}
	if err := CompleteIdempotencyTx(ctx, tx, idempotencyKey, 200, wo); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, wo.BranchID, "close", "mfg_work_order", wo.ID, nil, map[string]any{"variance": fmtMoney(variance), "status": "closed"}, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &wo, nil
}

func (s *Service) CancelWorkOrder(ctx context.Context, actor *auth.Actor, woID, reason, idempotencyKey string, meta system.AuditMeta) (*WorkOrder, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var branchID, status string
	if err := tx.QueryRow(ctx, `SELECT branch_id, status FROM mfg_work_order WHERE id = $1 FOR UPDATE`, woID).Scan(&branchID, &status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Work order tidak ditemukan.")
		}
		return nil, err
	}
	if err := auth.Authorize(actor, "production:cancel", branchID); err != nil {
		return nil, err
	}
	if status == "closed" || status == "cancelled" {
		return nil, shared.Conflict("Work order sudah ditutup atau dibatalkan.")
	}
	var activeCards int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mfg_job_card WHERE work_order_id = $1 AND status <> 'cancelled'`, woID).Scan(&activeCards); err != nil {
		return nil, err
	}
	if activeCards > 0 {
		return nil, shared.Conflict("Batalkan dulu semua kartu kerja sebelum membatalkan work order.")
	}
	var activeIssues, activeOutputs int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mfg_material_issue WHERE work_order_id = $1 AND status = 'posted'`, woID).Scan(&activeIssues); err != nil {
		return nil, shared.Internal("Gagal memeriksa konsumsi bahan work order.", err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mfg_production_output WHERE work_order_id = $1 AND status = 'posted'`, woID).Scan(&activeOutputs); err != nil {
		return nil, shared.Internal("Gagal memeriksa hasil produksi work order.", err)
	}
	if activeIssues > 0 || activeOutputs > 0 {
		return nil, shared.Conflict("Batalkan dulu semua konsumsi bahan dan hasil produksi sebelum membatalkan work order.")
	}
	if _, err := tx.Exec(ctx, `UPDATE mfg_work_order SET status = 'cancelled', cancel_reason = $2, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, woID, reason); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetWorkOrder(ctx, actor, woID)
}
