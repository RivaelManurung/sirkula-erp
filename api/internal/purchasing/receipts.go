package purchasing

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

type GRLine struct {
	ID                   string                      `json:"id"`
	LineNo               int                         `json:"lineNo"`
	POLineID             *string                     `json:"poLineId"`
	ItemID               string                      `json:"itemId"`
	ItemSku              string                      `json:"itemSku,omitempty"`
	ItemName             string                      `json:"itemName,omitempty"`
	HasBatch             bool                        `json:"hasBatch,omitempty"`
	HasSerial            bool                        `json:"hasSerial,omitempty"`
	Description          *string                     `json:"description"`
	UOMID                string                      `json:"uomId"`
	UOMName              string                      `json:"uomName,omitempty"`
	ConversionFactor     string                      `json:"conversionFactor"`
	QtyReceived          string                      `json:"qtyReceived"`
	QtyRejected          string                      `json:"qtyRejected"`
	BaseQty              string                      `json:"baseQty"`
	UnitCost             string                      `json:"unitCost"`
	LineValue            string                      `json:"lineValue"`
	QtyBilled            string                      `json:"qtyBilled"`
	QtyReturned          string                      `json:"qtyReturned"`
	QtyInspectedRejected string                      `json:"qtyInspectedRejected"`
	InspectionStatus     string                      `json:"inspectionStatus"`
	StockWarehouseID     *string                     `json:"stockWarehouseId"`
	TaxCodeID            *string                     `json:"taxCodeId"`
	TaxRatePercent       string                      `json:"taxRatePercent"`
	DPPNumerator         int                         `json:"dppNumerator"`
	DPPDenominator       int                         `json:"dppDenominator"`
	TaxTreatment         *string                     `json:"taxTreatment"`
	TaxBase              string                      `json:"taxBase"`
	TaxAmount            string                      `json:"taxAmount"`
	PriceInclusive       bool                        `json:"priceInclusive"`
	Notes                *string                     `json:"notes"`
	Allocations          []inventory.StockAllocation `json:"allocations,omitempty"`
}

type GoodsReceipt struct {
	ID                    string        `json:"id"`
	Number                *string       `json:"number"`
	BranchID              string        `json:"branchId"`
	DocDate               string        `json:"docDate"`
	PostingDate           string        `json:"postingDate"`
	VendorID              string        `json:"vendorId"`
	VendorName            string        `json:"vendorName,omitempty"`
	POID                  *string       `json:"poId"`
	PONumber              *string       `json:"poNumber,omitempty"`
	WarehouseID           string        `json:"warehouseId"`
	WarehouseName         string        `json:"warehouseName,omitempty"`
	InspectionWarehouseID *string       `json:"inspectionWarehouseId"`
	InspectionRequired    bool          `json:"inspectionRequired"`
	Status                string        `json:"status"`
	Version               int           `json:"version"`
	Notes                 *string       `json:"notes"`
	CancelReason          *string       `json:"cancelReason"`
	PeriodID              *string       `json:"periodId"`
	PrintCount            int           `json:"printCount"`
	CreatedBy             string        `json:"createdBy"`
	ApprovedBy            *string       `json:"approvedBy"`
	PostedBy              *string       `json:"postedBy"`
	PostedAt              *string       `json:"postedAt"`
	CancelledAt           *string       `json:"cancelledAt"`
	CreatedAt             string        `json:"createdAt"`
	UpdatedAt             string        `json:"updatedAt"`
	BillStatus            string        `json:"billStatus,omitempty"`
	Lines                 []GRLine      `json:"lines,omitempty"`
	Approval              *approvalInfo `json:"approval,omitempty"`
}

type GRLineInput struct {
	POLineID         string                      `json:"poLineId"`
	ItemID           string                      `json:"itemId"`
	Description      string                      `json:"description"`
	UOMID            string                      `json:"uomId"`
	QtyReceived      string                      `json:"qtyReceived"`
	QtyRejected      string                      `json:"qtyRejected"`
	UnitCost         string                      `json:"unitCost"`
	TaxCodeID        string                      `json:"taxCodeId"`
	InspectionStatus string                      `json:"inspectionStatus"`
	Allocations      []inventory.StockAllocation `json:"allocations"`
	Notes            string                      `json:"notes"`
}

type GRInput struct {
	Version               int           `json:"version"`
	BranchID              string        `json:"branchId"`
	DocDate               string        `json:"docDate"`
	PostingDate           string        `json:"postingDate"`
	VendorID              string        `json:"vendorId"`
	POID                  string        `json:"poId"`
	WarehouseID           string        `json:"warehouseId"`
	InspectionWarehouseID string        `json:"inspectionWarehouseId"`
	InspectionRequired    bool          `json:"inspectionRequired"`
	Notes                 string        `json:"notes"`
	Lines                 []GRLineInput `json:"lines"`
}

const grCols = `g.id, g.number, g.branch_id, g.doc_date::text, g.posting_date::text, g.vendor_id, COALESCE(v.name, ''), g.po_id,
	COALESCE(po.number, ''), g.warehouse_id, COALESCE(w.name, ''), g.inspection_warehouse_id, g.inspection_required, g.status,
	g.version, g.notes, g.cancel_reason, g.period_id, g.print_count, g.created_by, g.approved_by, g.posted_by, g.posted_at::text,
	g.cancelled_at::text, g.created_at::text, g.updated_at::text`

func scanGR(row pgx.Row) (*GoodsReceipt, error) {
	var g GoodsReceipt
	err := row.Scan(&g.ID, &g.Number, &g.BranchID, &g.DocDate, &g.PostingDate, &g.VendorID, &g.VendorName, &g.POID,
		&g.PONumber, &g.WarehouseID, &g.WarehouseName, &g.InspectionWarehouseID, &g.InspectionRequired, &g.Status,
		&g.Version, &g.Notes, &g.CancelReason, &g.PeriodID, &g.PrintCount, &g.CreatedBy, &g.ApprovedBy, &g.PostedBy, &g.PostedAt,
		&g.CancelledAt, &g.CreatedAt, &g.UpdatedAt)
	return &g, err
}

func grSelect() string {
	return `SELECT ` + grCols + ` FROM goods_receipt g
		LEFT JOIN party v ON v.id = g.vendor_id
		LEFT JOIN purchase_order po ON po.id = g.po_id
		LEFT JOIN warehouse w ON w.id = g.warehouse_id`
}

func (s *Service) loadGRTx(ctx context.Context, tx pgx.Tx, id string) (*GoodsReceipt, error) {
	g, err := scanGR(tx.QueryRow(ctx, grSelect()+` WHERE g.id = $1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT l.id, l.line_no, l.po_line_id, l.item_id, COALESCE(i.sku, ''), COALESCE(i.name, ''), COALESCE(i.has_batch, false), COALESCE(i.has_serial, false),
			l.description, l.uom_id, COALESCE(u.name, ''), l.conversion_factor::text, l.qty_received::text, l.qty_rejected::text,
			l.base_qty::text, l.unit_cost::text, l.line_value::text, l.qty_billed::text, l.qty_returned::text, l.qty_inspected_rejected::text,
			l.inspection_status, l.stock_warehouse_id, l.tax_code_id, l.tax_rate_percent::text, l.dpp_numerator, l.dpp_denominator,
			l.tax_treatment, l.tax_base::text, l.tax_amount::text, l.price_inclusive, l.notes
		FROM goods_receipt_line l
		LEFT JOIN item i ON i.id = l.item_id
		LEFT JOIN uom u ON u.id = l.uom_id
		WHERE l.receipt_id = $1 ORDER BY l.line_no
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris penerimaan.", err)
	}
	defer rows.Close()
	g.Lines = []GRLine{}
	for rows.Next() {
		var l GRLine
		if err := rows.Scan(&l.ID, &l.LineNo, &l.POLineID, &l.ItemID, &l.ItemSku, &l.ItemName, &l.HasBatch, &l.HasSerial,
			&l.Description, &l.UOMID, &l.UOMName, &l.ConversionFactor, &l.QtyReceived, &l.QtyRejected,
			&l.BaseQty, &l.UnitCost, &l.LineValue, &l.QtyBilled, &l.QtyReturned, &l.QtyInspectedRejected,
			&l.InspectionStatus, &l.StockWarehouseID, &l.TaxCodeID, &l.TaxRatePercent, &l.DPPNumerator, &l.DPPDenominator,
			&l.TaxTreatment, &l.TaxBase, &l.TaxAmount, &l.PriceInclusive, &l.Notes); err != nil {
			rows.Close()
			return nil, shared.Internal("Gagal memindai baris penerimaan.", err)
		}
		g.Lines = append(g.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris penerimaan.", err)
	}
	rows.Close()
	for i := range g.Lines {
		allocs, err := loadGRAllocsTx(ctx, tx, g.Lines[i].ID)
		if err != nil {
			return nil, err
		}
		g.Lines[i].Allocations = allocs
	}
	computeGRBillStatus(g)
	return g, nil
}

func computeGRBillStatus(g *GoodsReceipt) {
	// Bill status derived from receipt lines: billed base qty vs base qty.
	billedAll, billedAny, hasAny := true, false, false
	for _, l := range g.Lines {
		base, _ := decimal.NewFromString(l.BaseQty)
		billed, _ := decimal.NewFromString(l.QtyBilled)
		if base.IsPositive() {
			hasAny = true
		}
		if billed.IsPositive() {
			billedAny = true
		}
		if billed.LessThan(base) {
			billedAll = false
		}
	}
	switch {
	case !hasAny || !billedAny:
		g.BillStatus = "belum"
	case billedAll:
		g.BillStatus = "penuh"
	default:
		g.BillStatus = "sebagian"
	}
}

// fillGRBillStatuses mengisi status tagih untuk daftar, dengan rumus yang sama dengan halaman rincian.
func (s *Service) fillGRBillStatuses(ctx context.Context, receipts []GoodsReceipt) error {
	ids := make([]string, len(receipts))
	for i := range receipts {
		ids[i] = receipts[i].ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT receipt_id, base_qty::text, qty_billed::text
		FROM goods_receipt_line WHERE receipt_id = ANY($1)
	`, ids)
	if err != nil {
		return shared.Internal("Gagal membaca baris penerimaan.", err)
	}
	defer rows.Close()
	lines := map[string][]GRLine{}
	for rows.Next() {
		var id string
		var l GRLine
		if err := rows.Scan(&id, &l.BaseQty, &l.QtyBilled); err != nil {
			return shared.Internal("Gagal memindai baris penerimaan.", err)
		}
		lines[id] = append(lines[id], l)
	}
	if err := rows.Err(); err != nil {
		return shared.Internal("Gagal membaca baris penerimaan.", err)
	}
	for i := range receipts {
		g := &receipts[i]
		g.Lines = lines[g.ID]
		computeGRBillStatus(g)
		g.Lines = nil // daftar tidak mengirim baris
	}
	return nil
}

func loadGRAllocsTx(ctx context.Context, tx pgx.Tx, lineID string) ([]inventory.StockAllocation, error) {
	rows, err := tx.Query(ctx, `
		SELECT batch_id, serial_id, batch_no, serial_no, mfg_date::text, expiry_date::text, base_qty::text
		FROM doc_line_allocation WHERE doc_type = 'goods_receipt' AND doc_line_id = $1 ORDER BY created_at, id
	`, lineID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alokasi batch/seri.", err)
	}
	defer rows.Close()
	out := []inventory.StockAllocation{}
	for rows.Next() {
		var a inventory.StockAllocation
		var qty string
		if err := rows.Scan(&a.BatchID, &a.SerialID, &a.BatchNo, &a.SerialNo, &a.MfgDate, &a.ExpiryDate, &qty); err != nil {
			return nil, shared.Internal("Gagal memindai alokasi batch/seri.", err)
		}
		a.QtyStr = qty
		a.BaseQty, _ = decimal.NewFromString(qty)
		out = append(out, a)
	}
	return out, rows.Err()
}

func saveGRAllocsTx(ctx context.Context, tx pgx.Tx, lineID string, allocs []inventory.StockAllocation) error {
	if _, err := tx.Exec(ctx, `DELETE FROM doc_line_allocation WHERE doc_type = 'goods_receipt' AND doc_line_id = $1`, lineID); err != nil {
		return shared.Internal("Gagal mengganti alokasi batch/seri.", err)
	}
	for _, a := range allocs {
		qty := a.BaseQty
		if qty.IsZero() && strings.TrimSpace(a.QtyStr) != "" {
			qty, _ = decimal.NewFromString(strings.TrimSpace(a.QtyStr))
		}
		if !qty.IsPositive() {
			return shared.BadRequest("Kuantitas alokasi batch/seri harus lebih dari 0.")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO doc_line_allocation (id, doc_type, doc_line_id, batch_no, serial_no, mfg_date, expiry_date, base_qty)
			VALUES ($1, 'goods_receipt', $2, $3, $4, $5::date, $6::date, $7::numeric)
		`, shared.NewID("dla"), lineID, a.BatchNo, a.SerialNo, dateOrNil(deref(a.MfgDate)), dateOrNil(deref(a.ExpiryDate)), shared.FormatQty(qty)); err != nil {
			return shared.Internal("Gagal menyimpan alokasi batch/seri.", err)
		}
	}
	return nil
}

func dateOrNil(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func (s *Service) ListGoodsReceipts(ctx context.Context, actor *auth.Actor, branchID, vendorID, poID, status string, limit, offset int, qparams ...shared.ListQueryParams) ([]GoodsReceipt, int, error) {
	if err := auth.Authorize(actor, "goods_receipts:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := `WHERE ($1 = '' OR g.branch_id = $1) AND ($2 = '' OR g.vendor_id = $2) AND ($3 = '' OR g.po_id = $3) AND ($4 = '' OR g.status = $4)`
	args := []any{strings.TrimSpace(branchID), strings.TrimSpace(vendorID), strings.TrimSpace(poID), strings.TrimSpace(status)}
	idx := 5
	orderSQL := "g.created_at DESC, g.id DESC"
	if len(qparams) > 0 {
		qp := qparams[0]
		extraSQL, extraArgs, nextIdx, err := shared.BuildFilterSQL(qp.Filters, map[string]shared.FilterFieldSpec{
			"number":     {Column: "g.number", Type: shared.FieldText},
			"status":     {Column: "g.status", Type: shared.FieldText},
			"branchId":   {Column: "g.branch_id", Type: shared.FieldText},
			"supplierId": {Column: "g.vendor_id", Type: shared.FieldText},
			"docDate":    {Column: "g.doc_date", Type: shared.FieldDate},
			"createdAt":  {Column: "g.created_at", Type: shared.FieldTimestamp},
			"updatedAt":  {Column: "g.updated_at", Type: shared.FieldTimestamp},
		}, idx)
		if err != nil {
			return nil, 0, err
		}
		where += extraSQL
		args = append(args, extraArgs...)
		idx = nextIdx
		orderSQL, err = shared.BuildSortSQL(qp.SortBy, qp.SortDir, map[string]string{
			"number":    "g.number",
			"docDate":   "g.doc_date",
			"status":    "g.status",
			"createdAt": "g.created_at",
			"updatedAt": "g.updated_at",
		}, orderSQL)
		if err != nil {
			return nil, 0, err
		}
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s, count(*) OVER()
		FROM goods_receipt g
		LEFT JOIN party v ON v.id = g.vendor_id
		LEFT JOIN purchase_order po ON po.id = g.po_id
		LEFT JOIN warehouse w ON w.id = g.warehouse_id
		%s
		ORDER BY %s LIMIT $%d OFFSET $%d
	`, grCols, where, orderSQL, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca penerimaan barang.", err)
	}
	defer rows.Close()
	out := []GoodsReceipt{}
	total := 0
	for rows.Next() {
		var g GoodsReceipt
		var c int
		if err := rows.Scan(&g.ID, &g.Number, &g.BranchID, &g.DocDate, &g.PostingDate, &g.VendorID, &g.VendorName, &g.POID,
			&g.PONumber, &g.WarehouseID, &g.WarehouseName, &g.InspectionWarehouseID, &g.InspectionRequired, &g.Status,
			&g.Version, &g.Notes, &g.CancelReason, &g.PeriodID, &g.PrintCount, &g.CreatedBy, &g.ApprovedBy, &g.PostedBy, &g.PostedAt,
			&g.CancelledAt, &g.CreatedAt, &g.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai penerimaan barang.", err)
		}
		total = c
		if actor.HasBranch(g.BranchID) {
			out = append(out, g)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, shared.Internal("Gagal membaca penerimaan barang.", err)
	}
	if err := s.fillGRBillStatuses(ctx, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (s *Service) GetGoodsReceipt(ctx context.Context, actor *auth.Actor, id string) (*GoodsReceipt, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	g, err := s.loadGRTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penerimaan barang tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "goods_receipts:view", g.BranchID); err != nil {
		return nil, err
	}
	g.Approval, _ = latestApprovalTx(ctx, tx, "goods_receipt", id)
	return g, nil
}

func saveGRLinesTx(ctx context.Context, tx pgx.Tx, receiptID, branchID, warehouseID, poID, docDate string, inspectionRequired bool, inputs []GRLineInput, replace bool) error {
	if len(inputs) == 0 {
		return shared.BadRequest("Penerimaan barang harus memiliki minimal satu baris.")
	}
	if replace {
		if _, err := tx.Exec(ctx, `DELETE FROM goods_receipt_line WHERE receipt_id = $1`, receiptID); err != nil {
			return shared.Internal("Gagal mengganti baris penerimaan.", err)
		}
	}
	for i, in := range inputs {
		lineNo := i + 1
		qtyRecv, err := shared.ParseQty(in.QtyReceived)
		if err != nil || qtyRecv.IsNegative() {
			return shared.BadRequest("Jumlah diterima pada baris " + itoa(lineNo) + " tidak valid.")
		}
		qtyRej := decimal.Zero
		if strings.TrimSpace(in.QtyRejected) != "" {
			qtyRej, err = shared.ParseQty(in.QtyRejected)
			if err != nil || qtyRej.IsNegative() {
				return shared.BadRequest("Jumlah ditolak pada baris " + itoa(lineNo) + " tidak valid.")
			}
		}
		if !qtyRecv.IsPositive() && !qtyRej.IsPositive() {
			return shared.BadRequest("Jumlah diterima atau ditolak pada baris " + itoa(lineNo) + " harus lebih dari 0.")
		}
		itemID := strings.TrimSpace(in.ItemID)
		var poLine *POLine
		if strings.TrimSpace(in.POLineID) != "" {
			pl, err := loadPOLineTx(ctx, tx, in.POLineID)
			if err != nil {
				return err
			}
			poLine = pl
			if itemID == "" {
				itemID = pl.ItemID
			} else if itemID != pl.ItemID {
				return shared.BadRequest("Baris " + itoa(lineNo) + ": barang tidak cocok dengan baris PO.")
			}
			if poID == "" || poLine.POID != poID {
				return shared.BadRequest("Baris " + itoa(lineNo) + ": baris PO bukan milik PO yang dipilih.")
			}
		}
		if itemID == "" {
			return shared.BadRequest("Baris " + itoa(lineNo) + ": barang wajib dipilih.")
		}
		uomID := strings.TrimSpace(in.UOMID)
		if uomID == "" && poLine != nil {
			uomID = poLine.UOMID
		}
		factor, err := conversionFactorTx(ctx, tx, itemID, uomID)
		if err != nil {
			return err
		}
		if uomID == "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, itemID).Scan(&uomID)
		}
		baseQty := qtyRecv.Mul(factor)
		if poLine != nil {
			orderedBase, _ := decimal.NewFromString(poLine.Qty)
			of, _ := decimal.NewFromString(poLine.ConversionFactor)
			if of.IsZero() {
				of = decimal.NewFromInt(1)
			}
			orderedBase = orderedBase.Mul(of)
			received, _ := decimal.NewFromString(poLine.QtyReceived)
			if received.Add(baseQty).GreaterThan(orderedBase) {
				return shared.Conflict("Baris " + itoa(lineNo) + ": jumlah diterima melebihi sisa PO (" + orderedBase.Sub(received).StringFixed(6) + ").")
			}
		}
		unitCostBase := decimal.Zero
		if poLine != nil {
			orderedBase, _ := decimal.NewFromString(poLine.Qty)
			pf, _ := decimal.NewFromString(poLine.ConversionFactor)
			if pf.IsZero() {
				pf = decimal.NewFromInt(1)
			}
			orderedBase = orderedBase.Mul(pf)
			lineNet, _ := decimal.NewFromString(poLine.LineNet)
			allocDisc, _ := decimal.NewFromString(poLine.AllocatedHeaderDiscount)
			effLineNet := lineNet.Sub(allocDisc)
			if effLineNet.IsNegative() {
				effLineNet = decimal.Zero
			}
			if orderedBase.IsPositive() && effLineNet.IsPositive() {
				// B-04 / PO-37: gunakan DPP baris PO (setelah diskon baris dan alokasi diskon header).
				unitCostBase = effLineNet.DivRound(orderedBase, 6)
			} else {
				price, _ := decimal.NewFromString(poLine.UnitPrice)
				unitCostBase = price.DivRound(pf, 6)
			}
			if strings.TrimSpace(in.UnitCost) != "" {
				uc, err := shared.ParseQty(in.UnitCost)
				if err != nil || uc.IsNegative() {
					return shared.BadRequest("Baris " + itoa(lineNo) + ": harga pokok tidak valid.")
				}
				unitCostBase = uc
			}
		} else {
			uc, err := shared.ParseQty(in.UnitCost)
			if err != nil || !uc.IsPositive() {
				return shared.BadRequest("Baris " + itoa(lineNo) + ": harga pokok satuan wajib diisi untuk penerimaan tanpa PO.")
			}
			unitCostBase = uc
		}
		var snap *taxSnapshot
		if poLine != nil {
			snap = snapshotFromLine(deref(poLine.TaxCodeID), poLine.TaxRateID, poLine.TaxTreatment, poLine.PriceInclusive, mustDec(poLine.TaxRatePercent), poLine.DPPNumerator, poLine.DPPDenominator)
		} else {
			taxCode := strings.TrimSpace(in.TaxCodeID)
			snap, err = resolveTaxTx(ctx, tx, taxCode, docDate)
			if err != nil {
				return err
			}
		}
		// unitCostBase is already tax-exclusive (PO line_net / ordered_base), so compute tax snapshot as exclusive (PO-07).
		snapExcl := *snap
		snapExcl.PriceInclusive = false
		amt, err := computeLineAmounts(baseQty, unitCostBase, decimal.Zero, &snapExcl)
		if err != nil {
			return err
		}
		inspection := strings.TrimSpace(in.InspectionStatus)
		if inspection == "" {
			if inspectionRequired {
				inspection = "menunggu"
			} else {
				inspection = "lulus"
			}
		}
		if inspection != "lulus" && inspection != "menunggu" && inspection != "ditolak" {
			return shared.BadRequest("Baris " + itoa(lineNo) + ": status inspeksi tidak dikenal.")
		}
		if !inspectionRequired && inspection == "menunggu" {
			inspection = "lulus"
		}
		if inspection == "ditolak" {
			qtyRej = qtyRej.Add(qtyRecv)
			baseQty = decimal.Zero
		}
		lineID := shared.NewID("grl")
		desc := strings.TrimSpace(in.Description)
		if desc == "" {
			if poLine != nil {
				desc = deref(poLine.Description)
			}
			if desc == "" {
				_ = tx.QueryRow(ctx, `SELECT name FROM item WHERE id = $1`, itemID).Scan(&desc)
			}
		}
		stockWH := warehouseID
		if _, err := tx.Exec(ctx, `
			INSERT INTO goods_receipt_line (
				id, receipt_id, line_no, po_line_id, item_id, description, uom_id, conversion_factor,
				qty_received, qty_rejected, base_qty, unit_cost, inspection_status, stock_warehouse_id,
				tax_code_id, tax_rate_id, tax_treatment, price_inclusive, tax_rate_percent, dpp_numerator, dpp_denominator,
				tax_base, tax_amount, notes
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::numeric,$9::numeric,$10::numeric,$11::numeric,$12::numeric,$13,$14,$15,$16,$17,$18,$19::numeric,$20,$21,$22::numeric,$23::numeric,$24)
		`, lineID, receiptID, lineNo, strPtr(in.POLineID), itemID, desc, uomID, shared.FormatFactor(factor),
			shared.FormatQty(qtyRecv), shared.FormatQty(qtyRej), shared.FormatQty(baseQty), unitCostBase.StringFixed(6), inspection, stockWH,
			strPtr(snap.TaxCodeID), strPtr(snap.TaxRateID), strPtr(snap.Treatment), snap.PriceInclusive, snap.RatePercent.StringFixed(4), snap.DPPNum, snap.DPPDen,
			shared.FormatMoney(amt.TaxBase), shared.FormatMoney(amt.Tax), strPtr(in.Notes)); err != nil {
			return shared.Internal("Gagal menyimpan baris penerimaan.", err)
		}
		if err := saveGRAllocsTx(ctx, tx, lineID, in.Allocations); err != nil {
			return err
		}
	}
	return nil
}

func mustDec(s string) decimal.Decimal {
	d, _ := decimal.NewFromString(strings.TrimSpace(s))
	return d
}

func loadPOLineTx(ctx context.Context, tx pgx.Tx, id string) (*POLine, error) {
	var l POLine
	var poID string
	err := tx.QueryRow(ctx, `
		SELECT l.id, l.po_id, l.line_no, l.item_id, l.description, l.uom_id, l.conversion_factor::text, l.qty::text,
			l.qty_received::text, l.qty_billed::text, l.unit_price::text, l.discount_percent::text, l.tax_code_id, l.tax_rate_id,
			l.tax_treatment, l.price_inclusive, l.tax_rate_percent::text, l.dpp_numerator, l.dpp_denominator,
			l.tax_base::text, l.tax_amount::text, l.line_subtotal::text, l.line_discount::text, l.allocated_header_discount::text, l.line_net::text, l.line_total::text
		FROM purchase_order_line l WHERE l.id = $1
	`, id).Scan(&l.ID, &poID, &l.LineNo, &l.ItemID, &l.Description, &l.UOMID, &l.ConversionFactor, &l.Qty,
		&l.QtyReceived, &l.QtyBilled, &l.UnitPrice, &l.DiscountPercent, &l.TaxCodeID, &l.TaxRateID,
		&l.TaxTreatment, &l.PriceInclusive, &l.TaxRatePercent, &l.DPPNumerator, &l.DPPDenominator,
		&l.TaxBase, &l.TaxAmount, &l.LineSubtotal, &l.LineDiscount, &l.AllocatedHeaderDiscount, &l.LineNet, &l.LineTotal)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.BadRequest("Baris PO tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris PO.", err)
	}
	l.POID = poID
	return &l, nil
}

func (s *Service) CreateGoodsReceipt(ctx context.Context, actor *auth.Actor, in GRInput, meta system.AuditMeta) (*GoodsReceipt, error) {
	if err := auth.Authorize(actor, "goods_receipts:create", in.BranchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.BranchID) == "" || strings.TrimSpace(in.VendorID) == "" || strings.TrimSpace(in.WarehouseID) == "" {
		return nil, shared.BadRequest("Cabang, pemasok, dan gudang wajib diisi.")
	}
	docDate := defaultDate(in.DocDate)
	postingDate := strings.TrimSpace(in.PostingDate)
	if postingDate == "" {
		postingDate = docDate
	}
	if !validDate(docDate) || !validDate(postingDate) {
		return nil, shared.BadRequest("Tanggal dokumen atau tanggal posting tidak valid.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := validatePOVendorWarehouseTx(ctx, tx, in.BranchID, in.VendorID, in.WarehouseID, ""); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.POID) != "" {
		if err := ensurePONotOnHoldTx(ctx, tx, in.POID, "diterima"); err != nil {
			return nil, err
		}
		var poBranch, poVendor, poStatus string
		var shortClosed bool
		err := tx.QueryRow(ctx, `SELECT branch_id, vendor_id, status, short_closed FROM purchase_order WHERE id = $1`, in.POID).Scan(&poBranch, &poVendor, &poStatus, &shortClosed)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.BadRequest("Purchase order tidak ditemukan.")
		}
		if err != nil {
			return nil, shared.Internal("Gagal membaca PO.", err)
		}
		if poBranch != in.BranchID || poVendor != in.VendorID {
			return nil, shared.BadRequest("PO bukan milik cabang atau pemasok ini.")
		}
		if poStatus != "posted" {
			return nil, shared.Conflict("PO belum terkonfirmasi atau sedang menunggu persetujuan.")
		}
		if shortClosed {
			return nil, shared.Conflict("PO sudah ditutup (short-close).")
		}
	} else {
		for i, l := range in.Lines {
			if strings.TrimSpace(l.POLineID) != "" {
				return nil, shared.BadRequest("Baris " + itoa(i+1) + ": baris PO dipilih tanpa header PO.")
			}
		}
	}
	id := shared.NewID("gr")
	if _, err := tx.Exec(ctx, `
		INSERT INTO goods_receipt (id, branch_id, doc_date, posting_date, vendor_id, po_id, warehouse_id, inspection_warehouse_id,
			inspection_required, status, version, notes, created_by)
		VALUES ($1, $2, $3::date, $4::date, $5, $6, $7, $8, $9, 'draft', 1, $10, $11)
	`, id, in.BranchID, docDate, postingDate, in.VendorID, strPtr(in.POID), in.WarehouseID, strPtr(in.InspectionWarehouseID), in.InspectionRequired, strPtr(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat penerimaan barang.", err)
	}
	if err := saveGRLinesTx(ctx, tx, id, in.BranchID, in.WarehouseID, in.POID, docDate, in.InspectionRequired, in.Lines, false); err != nil {
		return nil, err
	}
	out, err := s.loadGRTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "goods_receipt_create", "goods_receipt", out.ID, out.BranchID, nil, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penerimaan barang.", err)
	}
	return out, nil
}

func (s *Service) UpdateGoodsReceipt(ctx context.Context, actor *auth.Actor, id string, in GRInput, meta system.AuditMeta) (*GoodsReceipt, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id FROM goods_receipt WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan barang.", err)
	}
	prev, err := s.loadGRTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penerimaan barang tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "goods_receipts:create", prev.BranchID); err != nil {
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
		if !validDate(in.DocDate) {
			return nil, shared.BadRequest("Tanggal dokumen tidak valid.")
		}
		docDate = strings.TrimSpace(in.DocDate)
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		if !validDate(in.PostingDate) {
			return nil, shared.BadRequest("Tanggal posting tidak valid.")
		}
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	whID := prev.WarehouseID
	if strings.TrimSpace(in.WarehouseID) != "" {
		whID = strings.TrimSpace(in.WarehouseID)
	}
	inspection := prev.InspectionRequired
	if in.InspectionRequired {
		inspection = true
	}
	if _, err := tx.Exec(ctx, `
		UPDATE goods_receipt SET doc_date = $2::date, posting_date = $3::date, warehouse_id = $4, inspection_warehouse_id = $5,
			inspection_required = $6, notes = $7, version = version + 1, updated_at = now() WHERE id = $1
	`, id, docDate, postingDate, whID, strPtr(in.InspectionWarehouseID), inspection, strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui penerimaan barang.", err)
	}
	if err := saveGRLinesTx(ctx, tx, id, prev.BranchID, whID, deref(prev.POID), docDate, inspection, in.Lines, true); err != nil {
		return nil, err
	}
	out, err := s.loadGRTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "goods_receipt_update", "goods_receipt", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan penerimaan.", err)
	}
	return out, nil
}

func (s *Service) SubmitGoodsReceipt(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*GoodsReceipt, error) {
	prev, err := s.GetGoodsReceipt(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "goods_receipts:create", prev.BranchID); err != nil {
		return nil, err
	}
	if err := submitGeneric(ctx, s, actor, "goods_receipt", id, version, prev.BranchID, "0.00", meta); err != nil {
		return nil, err
	}
	return s.GetGoodsReceipt(ctx, actor, id)
}

func resolveQuarantineWarehouseTx(ctx context.Context, tx pgx.Tx, branchID, preferred string) (string, error) {
	if strings.TrimSpace(preferred) != "" {
		var whBranch string
		err := tx.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1 AND active = true`, preferred).Scan(&whBranch)
		if errors.Is(err, pgx.ErrNoRows) || whBranch != branchID {
			return "", shared.BadRequest("Gudang karantina tidak ditemukan atau bukan milik cabang.")
		}
		if err != nil {
			return "", shared.Internal("Gagal membaca gudang karantina.", err)
		}
		return preferred, nil
	}
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM warehouse WHERE branch_id = $1 AND type = 'quarantine' AND active = true ORDER BY code LIMIT 1`, branchID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.BadRequest("Gudang karantina untuk cabang ini belum tersedia.")
	}
	if err != nil {
		return "", shared.Internal("Gagal membaca gudang karantina.", err)
	}
	return id, nil
}

func (s *Service) PostGoodsReceipt(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*GoodsReceipt, error) {
	prev, err := s.GetGoodsReceipt(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "goods_receipts:post", prev.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if idempotencyKey = strings.TrimSpace(idempotencyKey); idempotencyKey != "" {
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "goods_receipt_post", actor.ID, hashRequest("goods_receipt_post", id, itoa(version)))
		if err != nil {
			return nil, err
		}
		if !claimed {
			var out GoodsReceipt
			if err := json.Unmarshal(cached, &out); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &out, nil
		}
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM goods_receipt WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan barang.", err)
	}
	g, err := s.loadGRTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan barang.", err)
	}
	if g.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if g.Status == "pending_approval" {
		return nil, shared.Conflict("Penerimaan masih menunggu persetujuan.")
	}
	if g.Status != "draft" && g.Status != "approved" {
		return nil, shared.Conflict("Penerimaan tidak dapat diposting pada status saat ini.")
	}
	for _, ln := range g.Lines {
		if !mustDec(ln.BaseQty).IsPositive() {
			return nil, shared.BadRequest("Baris " + itoa(ln.LineNo) + ": jumlah harus lebih dari 0.")
		}
		if mustDec(ln.UnitCost).IsNegative() {
			return nil, shared.BadRequest("Baris " + itoa(ln.LineNo) + ": harga pokok satuan tidak boleh negatif.")
		}
	}
	if err := requireApprovalTx(ctx, tx, "goods_receipt", g.BranchID, g.Status, decimal.Zero); err != nil {
		return nil, err
	}
	if deref(g.POID) != "" {
		if err := ensurePONotOnHoldTx(ctx, tx, deref(g.POID), "diterima"); err != nil {
			return nil, err
		}
		var poStatus string
		var shortClosed bool
		if err := tx.QueryRow(ctx, `SELECT status, short_closed FROM purchase_order WHERE id = $1`, deref(g.POID)).Scan(&poStatus, &shortClosed); err != nil {
			return nil, shared.Internal("Gagal membaca PO.", err)
		}
		if poStatus != "posted" {
			return nil, shared.Conflict("PO belum terkonfirmasi atau sedang menunggu persetujuan.")
		}
		if shortClosed {
			return nil, shared.Conflict("PO sudah ditutup (short-close).")
		}
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, g.PostingDate)
	if err != nil {
		return nil, err
	}
	quarantineWH := ""
	if g.InspectionRequired {
		quarantineWH, err = resolveQuarantineWarehouseTx(ctx, tx, g.BranchID, deref(g.InspectionWarehouseID))
		if err != nil {
			return nil, err
		}
	}
	grniAcc, err := resolveGRNIAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	// Stock charges on the PO that add value (PUR-15, AC-42): allocate proportionally by received line value.
	stockChargeTotal := decimal.Zero
	poNetTotal := decimal.Zero
	var poLines []POLine
	if deref(g.POID) != "" {
		rows, err := tx.Query(ctx, `
			SELECT id, line_no, item_id, description, uom_id, conversion_factor::text, qty::text, qty_received::text, qty_billed::text,
				unit_price::text, discount_percent::text, tax_code_id, tax_rate_id, tax_treatment, price_inclusive, tax_rate_percent::text,
				dpp_numerator, dpp_denominator, tax_base::text, tax_amount::text, line_subtotal::text, line_discount::text, line_net::text, line_total::text
			FROM purchase_order_line WHERE po_id = $1 ORDER BY line_no FOR UPDATE
		`, deref(g.POID))
		if err != nil {
			return nil, shared.Internal("Gagal membaca baris PO.", err)
		}
		for rows.Next() {
			var l POLine
			if err := rows.Scan(&l.ID, &l.LineNo, &l.ItemID, &l.Description, &l.UOMID, &l.ConversionFactor, &l.Qty, &l.QtyReceived, &l.QtyBilled,
				&l.UnitPrice, &l.DiscountPercent, &l.TaxCodeID, &l.TaxRateID, &l.TaxTreatment, &l.PriceInclusive, &l.TaxRatePercent,
				&l.DPPNumerator, &l.DPPDenominator, &l.TaxBase, &l.TaxAmount, &l.LineSubtotal, &l.LineDiscount, &l.LineNet, &l.LineTotal); err != nil {
				rows.Close()
				return nil, shared.Internal("Gagal memindai baris PO.", err)
			}
			poLines = append(poLines, l)
			net, _ := decimal.NewFromString(l.LineNet)
			poNetTotal = poNetTotal.Add(net)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca baris PO.", err)
		}
		var chStr string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::text FROM purchase_order_charge WHERE po_id = $1 AND adds_to_stock = true`, deref(g.POID)).Scan(&chStr); err != nil {
			return nil, shared.Internal("Gagal membaca biaya PO.", err)
		}
		stockChargeTotal, _ = decimal.NewFromString(chStr)
	}
	poByID := map[string]*POLine{}
	for i := range poLines {
		poByID[poLines[i].ID] = &poLines[i]
	}
	postingAt := parsePostingAt(g.PostingDate)
	journalByAccount := map[string]decimal.Decimal{}
	var journalOrder []string
	totalValue := decimal.Zero
	for i := range g.Lines {
		l := &g.Lines[i]
		baseQty, _ := decimal.NewFromString(l.BaseQty)
		if !baseQty.IsPositive() {
			continue
		}
		var itemType string
		var hasBatch, hasSerial, hasExpiry bool
		var baseUOM string
		if err := tx.QueryRow(ctx, `SELECT item_type, has_batch, has_serial, has_expiry, base_uom_id FROM item WHERE id = $1`, l.ItemID).Scan(&itemType, &hasBatch, &hasSerial, &hasExpiry, &baseUOM); err != nil {
			return nil, shared.Internal("Gagal membaca barang.", err)
		}
		if itemType != "stock" {
			return nil, shared.BadRequest("Baris " + itoa(l.LineNo) + ": barang jasa tidak dapat diterima ke stok.")
		}
		stockWH := g.WarehouseID
		if g.InspectionRequired && l.InspectionStatus == "menunggu" {
			stockWH = quarantineWH
		}
		allocInputs := l.Allocations
		if !hasBatch && !hasSerial {
			allocInputs = nil
		}
		// Parse allocation base qty from QtyStr when needed.
		allocs := make([]inventory.StockAllocation, 0, len(allocInputs))
		for _, a := range allocInputs {
			if a.BaseQty.IsZero() && strings.TrimSpace(a.QtyStr) != "" {
				a.BaseQty, _ = decimal.NewFromString(strings.TrimSpace(a.QtyStr))
			}
			if !hasBatch {
				a.BatchNo, a.MfgDate, a.ExpiryDate = nil, nil, nil
			}
			if !hasSerial {
				a.SerialNo = nil
			}
			allocs = append(allocs, a)
		}
		unitCostBase, _ := decimal.NewFromString(l.UnitCost)
		baseValue := shared.RoundMoney(baseQty.Mul(unitCostBase))
		chargeShare := decimal.Zero
		if stockChargeTotal.IsPositive() && poNetTotal.IsPositive() && l.POLineID != nil {
			if pl, ok := poByID[*l.POLineID]; ok {
				plNet, _ := decimal.NewFromString(pl.LineNet)
				ordered, _ := decimal.NewFromString(pl.Qty)
				f, _ := decimal.NewFromString(pl.ConversionFactor)
				if f.IsZero() {
					f = decimal.NewFromInt(1)
				}
				orderedBase := ordered.Mul(f)
				if orderedBase.IsPositive() {
					share := stockChargeTotal.Mul(plNet).Mul(baseQty).Div(orderedBase).Div(poNetTotal)
					chargeShare = shared.RoundMoney(share)
				}
			}
		}
		lineValue := baseValue.Add(chargeShare)
		effectiveUnitCost := lineValue.DivRound(baseQty, 6)
		if _, err := ApplyReceiptMovement(ctx, tx, actor, l.ItemID, stockWH, g.BranchID, postingAt, g.PostingDate, g.ID, l.ID, baseQty, effectiveUnitCost, lineValue, g.VendorID, allocs); err != nil {
			return nil, err
		}
		stockAcc, err := resolveStockAccountTx(ctx, tx, stockWH)
		if err != nil {
			return nil, err
		}
		if _, ok := journalByAccount[stockAcc]; !ok {
			journalOrder = append(journalOrder, stockAcc)
		}
		journalByAccount[stockAcc] = journalByAccount[stockAcc].Add(lineValue)
		totalValue = totalValue.Add(lineValue)
		if _, err := tx.Exec(ctx, `UPDATE goods_receipt_line SET unit_cost = $2::numeric, line_value = $3::numeric, stock_warehouse_id = $4 WHERE id = $1`,
			l.ID, effectiveUnitCost.StringFixed(6), shared.FormatMoney(lineValue), stockWH); err != nil {
			return nil, shared.Internal("Gagal memperbarui nilai baris penerimaan.", err)
		}
		if l.POLineID != nil {
			// B-02: kunci baris PO dan validasi ulang sisa qty saat posting agar penerimaan paralel/ganda tidak melebihi PO.
			tag, err := tx.Exec(ctx, `UPDATE purchase_order_line
				SET qty_received = qty_received + $2::numeric
				WHERE id = $1 AND qty_received + $2::numeric <= qty * conversion_factor`,
				*l.POLineID, shared.FormatQty(baseQty))
			if err != nil {
				return nil, shared.Internal("Gagal memperbarui qty diterima PO.", err)
			}
			if tag.RowsAffected() != 1 {
				return nil, shared.Conflict("Baris " + itoa(l.LineNo) + ": jumlah diterima melebihi sisa jumlah PO.")
			}
			if pl, ok := poByID[*l.POLineID]; ok {
				recv, _ := decimal.NewFromString(pl.QtyReceived)
				recv = recv.Add(baseQty)
				pl.QtyReceived = shared.FormatQty(recv)
			}
		}
	}
	var jLines []accounting.JournalLineInput
	for _, acc := range journalOrder {
		amt := journalByAccount[acc]
		if amt.IsPositive() {
			jLines = append(jLines, jLine(acc, g.BranchID, "", amt, decimal.Zero, "Penerimaan barang"))
		}
	}
	if totalValue.IsPositive() {
		jLines = append(jLines, jLine(grniAcc, g.BranchID, g.VendorID, decimal.Zero, totalValue, "Barang diterima belum ditagih"))
	}
	number, err := system.NextDocNumberTx(ctx, tx, "GOODS_RECEIPT", g.BranchID, g.PostingDate)
	if err != nil {
		return nil, err
	}
	if len(jLines) >= 2 {
		if _, _, err := postJournalTx(ctx, tx, actor, "GR", "GR", g.BranchID, g.PostingDate, "goods_receipt", g.ID, "post", "Penerimaan barang "+number, jLines, meta); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE goods_receipt SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui penerimaan barang.", err)
	}
	out, err := s.loadGRTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "goods_receipt_post", "goods_receipt", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting penerimaan.", err)
	}
	return out, nil
}

// ApplyReceiptMovement wraps inventory.ApplyStockMovementTx for goods receipt lines.
func ApplyReceiptMovement(ctx context.Context, tx pgx.Tx, actor *auth.Actor, itemID, warehouseID, branchID string, postingAt time.Time, postingDate, receiptID, lineID string, baseQty, unitCost, value decimal.Decimal, vendorID string, allocs []inventory.StockAllocation) (*inventory.StockMovementResult, error) {
	vd := value
	return inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
		ItemID: itemID, WarehouseID: warehouseID, BranchID: branchID,
		PostingAt: postingAt, PostingDate: postingDate,
		SourceType: "GOODS_RECEIPT", SourceID: receiptID, SourceLineID: lineID,
		QtyDelta: baseQty, UnitCost: unitCost, ValueDelta: &vd,
		SupplierID: strPtr(vendorID), Allocations: allocs,
	})
}

type InspectLineInput struct {
	LineID   string `json:"lineId"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

type InspectInput struct {
	Version     int                `json:"version"`
	PostingDate string             `json:"postingDate"`
	Lines       []InspectLineInput `json:"lines"`
}

// InspectGoodsReceipt implements INV-27: pass moves stock from quarantine to destination; reject removes it and reverses GRNI.
func (s *Service) InspectGoodsReceipt(ctx context.Context, actor *auth.Actor, id string, in InspectInput, meta system.AuditMeta) (*GoodsReceipt, error) {
	prev, err := s.GetGoodsReceipt(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "goods_receipts:post", prev.BranchID); err != nil {
		return nil, err
	}
	if !prev.InspectionRequired {
		return nil, shared.BadRequest("Penerimaan ini tidak memerlukan inspeksi.")
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Keputusan inspeksi minimal satu baris.")
	}
	postingDate := strings.TrimSpace(in.PostingDate)
	if postingDate == "" {
		postingDate = shared.TodayDate(shared.DefaultTimezone)
	}
	if !validDate(postingDate) {
		return nil, shared.BadRequest("Tanggal posting inspeksi tidak valid.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id FROM goods_receipt WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan barang.", err)
	}
	g, err := s.loadGRTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan barang.", err)
	}
	if g.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if g.Status != "posted" {
		return nil, shared.Conflict("Inspeksi hanya untuk penerimaan yang sudah diposting.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}
	lineByID := map[string]*GRLine{}
	for i := range g.Lines {
		lineByID[g.Lines[i].ID] = &g.Lines[i]
	}
	grniAcc, err := resolveGRNIAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	postingAt := parsePostingAt(g.PostingDate)
	rejectByAcc := map[string]decimal.Decimal{}
	reclassLines := []accounting.JournalLineInput{}
	for _, dec := range in.Lines {
		l, ok := lineByID[dec.LineID]
		if !ok {
			return nil, shared.BadRequest("Baris penerimaan tidak ditemukan: " + dec.LineID)
		}
		if l.InspectionStatus != "menunggu" {
			return nil, shared.Conflict("Baris " + itoa(l.LineNo) + " sudah diputuskan inspeksinya.")
		}
		decision := strings.TrimSpace(dec.Decision)
		if decision != "lulus" && decision != "tolak" {
			return nil, shared.BadRequest("Keputusan inspeksi harus lulus atau tolak.")
		}
		if decision == "tolak" && strings.TrimSpace(dec.Reason) == "" {
			return nil, shared.BadRequest("Alasan wajib diisi untuk menolak baris inspeksi.")
		}
		if decision == "tolak" {
			if mustDec(l.QtyBilled).IsPositive() || mustDec(l.QtyReturned).IsPositive() {
				return nil, shared.Conflict("Baris " + itoa(l.LineNo) + " tidak dapat ditolak karena sudah ditagih atau diretur.")
			}
		}
		// Load original stock ledger rows for this line to reverse/move them exactly.
		rows, err := tx.Query(ctx, `
			SELECT item_id, warehouse_id, COALESCE(batch_id, ''), COALESCE(serial_id, ''), qty_delta::text, value_delta::text
			FROM stock_ledger WHERE source_type = 'GOODS_RECEIPT' AND source_id = $1 AND source_line_id = $2 AND qty_delta > 0
			ORDER BY seq
		`, id, l.ID)
		if err != nil {
			return nil, shared.Internal("Gagal membaca buku stok penerimaan.", err)
		}
		type leg struct {
			itemID, whID, batchID, serialID string
			qty, value                      decimal.Decimal
		}
		var legs []leg
		for rows.Next() {
			var lg leg
			var qty, val string
			if err := rows.Scan(&lg.itemID, &lg.whID, &lg.batchID, &lg.serialID, &qty, &val); err != nil {
				rows.Close()
				return nil, shared.Internal("Gagal memindai buku stok penerimaan.", err)
			}
			lg.qty, _ = decimal.NewFromString(qty)
			lg.value, _ = decimal.NewFromString(val)
			legs = append(legs, lg)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca buku stok penerimaan.", err)
		}
		for _, lg := range legs {
			alloc := inventory.StockAllocation{BaseQty: lg.qty}
			if lg.batchID != "" {
				alloc.BatchID = &lg.batchID
			}
			if lg.serialID != "" {
				alloc.SerialID = &lg.serialID
				var sn string
				_ = tx.QueryRow(ctx, `SELECT serial_no FROM serial WHERE id = $1`, lg.serialID).Scan(&sn)
				if sn != "" {
					alloc.SerialNo = &sn
				}
			}
			negVal := lg.value.Neg()
			if decision == "lulus" {
				// Out from quarantine with in-transit serial status.
				if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
					ItemID: lg.itemID, WarehouseID: lg.whID, BranchID: g.BranchID, PostingAt: postingAt, PostingDate: postingDate,
					SourceType: "GOODS_RECEIPT_INSPECT", SourceID: g.ID, SourceLineID: l.ID,
					QtyDelta: lg.qty.Neg(), UnitCost: decimal.Zero, ValueDelta: &negVal,
					Allocations: []inventory.StockAllocation{alloc}, SerialStatusOut: "dalam_perjalanan",
				}); err != nil {
					return nil, err
				}
				posVal := lg.value
				if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
					ItemID: lg.itemID, WarehouseID: g.WarehouseID, BranchID: g.BranchID, PostingAt: postingAt, PostingDate: postingDate,
					SourceType: "GOODS_RECEIPT_INSPECT", SourceID: g.ID, SourceLineID: l.ID,
					QtyDelta: lg.qty, UnitCost: lg.value.DivRound(lg.qty, 6), ValueDelta: &posVal,
					SupplierID: strPtr(g.VendorID), Allocations: []inventory.StockAllocation{alloc}, SerialStatusIn: "di_gudang",
				}); err != nil {
					return nil, err
				}
				// Reclassify stock value if quarantine and destination warehouses use different inventory accounts (PO-09).
				fromAcc, err := resolveStockAccountTx(ctx, tx, lg.whID)
				if err != nil {
					return nil, err
				}
				toAcc, err := resolveStockAccountTx(ctx, tx, g.WarehouseID)
				if err != nil {
					return nil, err
				}
				if fromAcc != toAcc && lg.value.IsPositive() {
					reclassLines = append(reclassLines,
						jLine(toAcc, g.BranchID, "", lg.value, decimal.Zero, "Transfer nilai stok lulus inspeksi ke gudang tujuan"),
						jLine(fromAcc, g.BranchID, "", decimal.Zero, lg.value, "Transfer nilai stok keluar karantina lulus inspeksi"),
					)
				}
			} else {
				if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
					ItemID: lg.itemID, WarehouseID: lg.whID, BranchID: g.BranchID, PostingAt: postingAt, PostingDate: postingDate,
					SourceType: "GOODS_RECEIPT_INSPECT", SourceID: g.ID, SourceLineID: l.ID,
					QtyDelta: lg.qty.Neg(), UnitCost: decimal.Zero, ValueDelta: &negVal,
					Allocations: []inventory.StockAllocation{alloc}, SerialStatusOut: "dimusnahkan",
				}); err != nil {
					return nil, err
				}
				fromAcc, err := resolveStockAccountTx(ctx, tx, lg.whID)
				if err != nil {
					return nil, err
				}
				rejectByAcc[fromAcc] = rejectByAcc[fromAcc].Add(lg.value)
			}
		}
		baseQty, _ := decimal.NewFromString(l.BaseQty)
		lineValue, _ := decimal.NewFromString(l.LineValue)
		factor, _ := decimal.NewFromString(l.ConversionFactor)
		if factor.IsZero() {
			factor = decimal.NewFromInt(1)
		}
		if decision == "lulus" {
			if _, err := tx.Exec(ctx, `UPDATE goods_receipt_line SET inspection_status = 'lulus', stock_warehouse_id = $2 WHERE id = $1`, l.ID, g.WarehouseID); err != nil {
				return nil, shared.Internal("Gagal memperbarui status inspeksi.", err)
			}
		} else {
			newBase := baseQty.Sub(l.BaseQtyDec())
			newValue := lineValue.Sub(l.LineValueDec())
			rejectedInUOM := baseQty.Sub(newBase).Div(factor)
			if _, err := tx.Exec(ctx, `
				UPDATE goods_receipt_line SET inspection_status = 'ditolak', base_qty = $2::numeric, line_value = $3::numeric,
					qty_rejected = qty_rejected + $4::numeric, qty_inspected_rejected = qty_inspected_rejected + $5::numeric WHERE id = $1
			`, l.ID, shared.FormatQty(newBase), shared.FormatMoney(newValue), shared.FormatQty(rejectedInUOM), shared.FormatQty(baseQty)); err != nil {
				return nil, shared.Internal("Gagal memperbarui baris ditolak inspeksi.", err)
			}
			if l.POLineID != nil {
				if _, err := tx.Exec(ctx, `UPDATE purchase_order_line SET qty_received = GREATEST(qty_received - $2::numeric, 0) WHERE id = $1`, *l.POLineID, shared.FormatQty(baseQty)); err != nil {
					return nil, shared.Internal("Gagal mengembalikan qty diterima PO.", err)
				}
			}
		}
	}
	jLines := append([]accounting.JournalLineInput{}, reclassLines...)
	rejectTotal := decimal.Zero
	for _, amt := range rejectByAcc {
		rejectTotal = rejectTotal.Add(amt)
	}
	if rejectTotal.IsPositive() {
		jLines = append(jLines, jLine(grniAcc, g.BranchID, g.VendorID, rejectTotal, decimal.Zero, "Pembatalan GRNI barang ditolak inspeksi"))
		for stockAcc, amt := range rejectByAcc {
			if amt.IsPositive() {
				jLines = append(jLines, jLine(stockAcc, g.BranchID, "", decimal.Zero, amt, "Pengurangan stok barang ditolak inspeksi"))
			}
		}
	}
	if len(jLines) > 0 {
		if _, _, err := postJournalTx(ctx, tx, actor, "JV", "JV", g.BranchID, postingDate, "goods_receipt_inspect", g.ID, "inspect:"+itoa(len(in.Lines))+":"+time.Now().UTC().Format("150405.000000"), "Inspeksi penerimaan "+deref(g.Number), jLines, meta); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE goods_receipt SET version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal memperbarui penerimaan barang.", err)
	}
	out, err := s.loadGRTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "goods_receipt_inspect", "goods_receipt", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit inspeksi penerimaan.", err)
	}
	return out, nil
}

func (l *GRLine) BaseQtyDec() decimal.Decimal   { return mustDec(l.BaseQty) }
func (l *GRLine) LineValueDec() decimal.Decimal { return mustDec(l.LineValue) }

func (s *Service) CancelGoodsReceipt(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*GoodsReceipt, error) {
	prev, err := s.GetGoodsReceipt(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "goods_receipts:cancel", prev.BranchID); err != nil {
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
	if _, err := tx.Exec(ctx, `SELECT id FROM goods_receipt WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan barang.", err)
	}
	g, err := s.loadGRTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan barang.", err)
	}
	if g.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if g.Status == "cancelled" {
		return nil, shared.Conflict("Penerimaan sudah dibatalkan.")
	}
	if g.Status == "posted" {
		var childCount int
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM vendor_bill_line bl JOIN vendor_bill b ON b.id = bl.bill_id WHERE bl.receipt_line_id IN (SELECT id FROM goods_receipt_line WHERE receipt_id = $1) AND b.status <> 'cancelled')
			     + (SELECT count(*) FROM purchase_return WHERE receipt_id = $1 AND status <> 'cancelled')
		`, id).Scan(&childCount); err != nil {
			return nil, shared.Internal("Gagal memeriksa dokumen turunan penerimaan.", err)
		}
		if childCount > 0 {
			return nil, shared.Conflict("Penerimaan sudah ditagih atau diretur; batalkan dokumen turunan terlebih dahulu.")
		}
		today := shared.TodayDate(shared.DefaultTimezone)
		if _, err := system.RequireOpenPeriodTx(ctx, tx, today); err != nil {
			return nil, err
		}
		postingAt := parsePostingAt(g.PostingDate)
		for _, l := range g.Lines {
			rows, err := tx.Query(ctx, `
				SELECT item_id, warehouse_id, COALESCE(batch_id, ''), COALESCE(serial_id, ''),
					sum(qty_delta)::text, sum(value_delta)::text
				FROM stock_ledger WHERE source_type IN ('GOODS_RECEIPT', 'GOODS_RECEIPT_INSPECT') AND source_id = $1 AND source_line_id = $2
				GROUP BY item_id, warehouse_id, COALESCE(batch_id, ''), COALESCE(serial_id, '')
				HAVING sum(qty_delta) > 0
				ORDER BY item_id, warehouse_id, COALESCE(batch_id, ''), COALESCE(serial_id, '')
			`, id, l.ID)
			if err != nil {
				return nil, shared.Internal("Gagal membaca buku stok penerimaan.", err)
			}
			type leg struct {
				itemID, whID, batchID, serialID string
				qty, value                      decimal.Decimal
			}
			var legs []leg
			for rows.Next() {
				var lg leg
				var qty, val string
				if err := rows.Scan(&lg.itemID, &lg.whID, &lg.batchID, &lg.serialID, &qty, &val); err != nil {
					rows.Close()
					return nil, shared.Internal("Gagal memindai buku stok penerimaan.", err)
				}
				lg.qty, _ = decimal.NewFromString(qty)
				lg.value, _ = decimal.NewFromString(val)
				legs = append(legs, lg)
			}
			rows.Close()
			for _, lg := range legs {
				// Only reverse legs that still have positive stock effect (inspection pass moves are separate; reverse final legs).
				alloc := inventory.StockAllocation{BaseQty: lg.qty}
				if lg.batchID != "" {
					alloc.BatchID = &lg.batchID
				}
				if lg.serialID != "" {
					alloc.SerialID = &lg.serialID
					var sn string
					_ = tx.QueryRow(ctx, `SELECT serial_no FROM serial WHERE id = $1`, lg.serialID).Scan(&sn)
					if sn != "" {
						alloc.SerialNo = &sn
					}
				}
				negVal := lg.value.Neg()
				if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
					ItemID: lg.itemID, WarehouseID: lg.whID, BranchID: g.BranchID, PostingAt: postingAt, PostingDate: today,
					SourceType: "GOODS_RECEIPT_CANCEL", SourceID: g.ID, SourceLineID: l.ID,
					QtyDelta: lg.qty.Neg(), UnitCost: decimal.Zero, ValueDelta: &negVal,
					Allocations: []inventory.StockAllocation{alloc}, SerialStatusOut: "dimusnahkan",
				}); err != nil {
					return nil, err
				}
			}
		}
		if err := reverseBySourceTx(ctx, tx, actor, "goods_receipt", g.ID, today, "Pembatalan penerimaan "+deref(g.Number), meta); err != nil {
			return nil, err
		}
		// Jurnal tolak inspeksi ikut dibalik: nilai yang ditolak sudah dikeluarkan sekali di sana.
		inspections, err := originalEntriesTx(ctx, tx, `source_type = 'goods_receipt_inspect' AND source_id = $1`, g.ID)
		if err != nil {
			return nil, err
		}
		for _, j := range inspections {
			if _, err := reverseEntryTx(ctx, tx, actor, j.id, j.sourceType, j.sourceID, reversePurpose(j.purpose), today, "Pembatalan inspeksi "+deref(g.Number), meta); err != nil {
				return nil, err
			}
		}
		if deref(g.POID) != "" {
			for _, l := range g.Lines {
				if l.POLineID != nil {
					base, _ := decimal.NewFromString(l.BaseQty)
					if _, err := tx.Exec(ctx, `UPDATE purchase_order_line SET qty_received = GREATEST(qty_received - $2::numeric, 0) WHERE id = $1`, *l.POLineID, shared.FormatQty(base)); err != nil {
						return nil, shared.Internal("Gagal mengembalikan qty diterima PO.", err)
					}
				}
			}
		}
	} else if g.Status != "draft" && g.Status != "pending_approval" && g.Status != "approved" {
		return nil, shared.Conflict("Penerimaan tidak dapat dibatalkan pada status saat ini.")
	}
	if err := expirePendingApprovalsTx(ctx, tx, "goods_receipt", g.ID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE goods_receipt SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan penerimaan.", err)
	}
	out, err := s.loadGRTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "goods_receipt_cancel", "goods_receipt", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan penerimaan.", err)
	}
	return out, nil
}
