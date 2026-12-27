package purchasing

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
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// PurchaseReturn returns received goods to the supplier (PUR-06).
type PurchaseReturn struct {
	ID           string        `json:"id"`
	Number       *string       `json:"number"`
	BranchID     string        `json:"branchId"`
	DocDate      string        `json:"docDate"`
	PostingDate  string        `json:"postingDate"`
	VendorID     string        `json:"vendorId"`
	VendorName   string        `json:"vendorName,omitempty"`
	ReceiptID    string        `json:"receiptId"`
	ReceiptNo    string        `json:"receiptNumber,omitempty"`
	WarehouseID  string        `json:"warehouseId"`
	BillID       *string       `json:"billId"`
	Reason       string        `json:"reason"`
	Status       string        `json:"status"`
	Version      int           `json:"version"`
	Notes        *string       `json:"notes"`
	CancelReason *string       `json:"cancelReason"`
	PeriodID     *string       `json:"periodId"`
	PrintCount   int           `json:"printCount"`
	CreatedBy    string        `json:"createdBy"`
	PostedBy     *string       `json:"postedBy"`
	PostedAt     *string       `json:"postedAt"`
	CreatedAt    string        `json:"createdAt"`
	UpdatedAt    string        `json:"updatedAt"`
	Lines        []ReturnLine  `json:"lines,omitempty"`
	Approval     *approvalInfo `json:"approval,omitempty"`
}

type ReturnLine struct {
	ID            string  `json:"id"`
	LineNo        int     `json:"lineNo"`
	ReceiptLineID string  `json:"receiptLineId"`
	ItemID        string  `json:"itemId"`
	ItemName      string  `json:"itemName,omitempty"`
	UOMID         string  `json:"uomId"`
	Qty           string  `json:"qty"`
	BaseQty       string  `json:"baseQty"`
	UnitCost      string  `json:"unitCost"`
	StockValue    string  `json:"stockValue"`
	NetAmount     string  `json:"netAmount"`
	TaxAmount     string  `json:"taxAmount"`
	TotalAmount   string  `json:"totalAmount"`
	GrniAmount    string  `json:"grniAmount"`
	Billed        bool    `json:"billed"`
	TaxCodeID     *string `json:"taxCodeId"`
	Notes         *string `json:"notes"`
}

type ReturnLineInput struct {
	ReceiptLineID string `json:"receiptLineId"`
	Qty           string `json:"qty"`
	Notes         string `json:"notes"`
}

type ReturnInput struct {
	BranchID    string            `json:"branchId"`
	DocDate     string            `json:"docDate"`
	PostingDate string            `json:"postingDate"`
	ReceiptID   string            `json:"receiptId"`
	WarehouseID string            `json:"warehouseId"`
	BillID      string            `json:"billId"`
	Reason      string            `json:"reason"`
	Notes       string            `json:"notes"`
	Lines       []ReturnLineInput `json:"lines"`
}

const returnCols = `r.id, r.number, r.branch_id, r.doc_date::text, r.posting_date::text, r.vendor_id, COALESCE(v.name, ''),
	r.receipt_id, COALESCE(g.number, ''), r.warehouse_id, r.bill_id, r.reason, r.status, r.version, r.notes, r.cancel_reason,
	r.period_id, r.print_count, r.created_by, r.posted_by, r.posted_at::text, r.created_at::text, r.updated_at::text`

func returnSelect() string {
	return `SELECT ` + returnCols + ` FROM purchase_return r
		LEFT JOIN party v ON v.id = r.vendor_id LEFT JOIN goods_receipt g ON g.id = r.receipt_id`
}

func scanReturn(row pgx.Row) (*PurchaseReturn, error) {
	var r PurchaseReturn
	err := row.Scan(&r.ID, &r.Number, &r.BranchID, &r.DocDate, &r.PostingDate, &r.VendorID, &r.VendorName,
		&r.ReceiptID, &r.ReceiptNo, &r.WarehouseID, &r.BillID, &r.Reason, &r.Status, &r.Version, &r.Notes, &r.CancelReason,
		&r.PeriodID, &r.PrintCount, &r.CreatedBy, &r.PostedBy, &r.PostedAt, &r.CreatedAt, &r.UpdatedAt)
	return &r, err
}

func (s *Service) loadReturnTx(ctx context.Context, tx pgx.Tx, id string) (*PurchaseReturn, error) {
	r, err := scanReturn(tx.QueryRow(ctx, returnSelect()+` WHERE r.id = $1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT l.id, l.line_no, l.receipt_line_id, l.item_id, COALESCE(i.name, ''), l.uom_id, l.qty::text, l.base_qty::text,
		l.unit_cost::text, l.stock_value::text, l.net_amount::text, l.tax_amount::text, l.total_amount::text, l.grni_amount::text,
		l.billed, l.tax_code_id, l.notes
		FROM purchase_return_line l LEFT JOIN item i ON i.id = l.item_id WHERE l.return_id = $1 ORDER BY l.line_no`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris retur.", err)
	}
	defer rows.Close()
	r.Lines = []ReturnLine{}
	for rows.Next() {
		var l ReturnLine
		if err := rows.Scan(&l.ID, &l.LineNo, &l.ReceiptLineID, &l.ItemID, &l.ItemName, &l.UOMID, &l.Qty, &l.BaseQty,
			&l.UnitCost, &l.StockValue, &l.NetAmount, &l.TaxAmount, &l.TotalAmount, &l.GrniAmount, &l.Billed, &l.TaxCodeID, &l.Notes); err != nil {
			return nil, shared.Internal("Gagal memindai baris retur.", err)
		}
		r.Lines = append(r.Lines, l)
	}
	return r, rows.Err()
}

func (s *Service) ListPurchaseReturns(ctx context.Context, actor *auth.Actor, branchID, vendorID, status string, limit, offset int) ([]PurchaseReturn, int, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", ""); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	rows, err := s.pool.Query(ctx, `SELECT `+returnCols+`, count(*) OVER()
		FROM purchase_return r LEFT JOIN party v ON v.id = r.vendor_id LEFT JOIN goods_receipt g ON g.id = r.receipt_id
		WHERE ($1 = '' OR r.branch_id = $1) AND ($2 = '' OR r.vendor_id = $2) AND ($3 = '' OR r.status = $3)
		ORDER BY r.created_at DESC, r.id DESC LIMIT $4 OFFSET $5`,
		strings.TrimSpace(branchID), strings.TrimSpace(vendorID), strings.TrimSpace(status), limit, offset)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca retur pembelian.", err)
	}
	defer rows.Close()
	out := []PurchaseReturn{}
	total := 0
	for rows.Next() {
		var r PurchaseReturn
		var c int
		if err := rows.Scan(&r.ID, &r.Number, &r.BranchID, &r.DocDate, &r.PostingDate, &r.VendorID, &r.VendorName,
			&r.ReceiptID, &r.ReceiptNo, &r.WarehouseID, &r.BillID, &r.Reason, &r.Status, &r.Version, &r.Notes, &r.CancelReason,
			&r.PeriodID, &r.PrintCount, &r.CreatedBy, &r.PostedBy, &r.PostedAt, &r.CreatedAt, &r.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai retur pembelian.", err)
		}
		total = c
		if actor.HasBranch(r.BranchID) {
			out = append(out, r)
		}
	}
	return out, total, rows.Err()
}

func (s *Service) GetPurchaseReturn(ctx context.Context, actor *auth.Actor, id string) (*PurchaseReturn, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", ""); err != nil {
		return nil, err
	}
	r, err := scanReturn(s.pool.QueryRow(ctx, returnSelect()+` WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Retur pembelian tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca retur pembelian.", err)
	}
	if err := auth.Authorize(actor, "invoices_payments:view", r.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	out, err := s.loadReturnTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca retur pembelian.", err)
	}
	out.Approval, _ = latestApprovalTx(ctx, tx, "purchase_return", id)
	return out, nil
}

type returnLineCalc struct {
	ReceiptLineID string
	ItemID        string
	UOMID         string
	Factor        decimal.Decimal
	Qty           decimal.Decimal
	BaseQty       decimal.Decimal
	UnitCost      decimal.Decimal
	Net           decimal.Decimal
	Tax           decimal.Decimal
	Total         decimal.Decimal
	Grni          decimal.Decimal
	Billed        bool
	TaxCodeID     *string
	TaxRate       decimal.Decimal
	DPPNum        int
	DPPDen        int
	Treatment     string
	Inclusive     bool
	Notes         *string
	WarehouseID   string
	POLineID      *string
}

type receiptLineRow struct {
	ReceiptID        string
	ReceiptStatus    string
	ReceiptBranch    string
	ReceiptVendor    string
	ReceiptWarehouse string
	ReceiptDate      string
	ItemID           string
	UOMID            string
	Factor           decimal.Decimal
	BaseQty          decimal.Decimal
	QtyBilled        decimal.Decimal
	QtyReturned      decimal.Decimal
	UnitCost         decimal.Decimal
	StockWarehouseID string
	POLineID         *string
	TaxCodeID        *string
	TaxRatePercent   decimal.Decimal
	DPPNum           int
	DPPDen           int
	Treatment        string
	Inclusive        bool
}

func loadReturnReceiptLineTx(ctx context.Context, tx pgx.Tx, lineID string) (*receiptLineRow, error) {
	var r receiptLineRow
	err := tx.QueryRow(ctx, `SELECT g.id, g.status, g.branch_id, g.vendor_id, g.warehouse_id, g.posting_date::text,
		l.item_id, l.uom_id, l.conversion_factor::text, l.base_qty::text, l.qty_billed::text, l.qty_returned::text, l.unit_cost::text,
		COALESCE(l.stock_warehouse_id, g.warehouse_id), l.po_line_id, l.tax_code_id, l.tax_rate_percent::text, l.dpp_numerator, l.dpp_denominator,
		COALESCE(l.tax_treatment, ''), l.price_inclusive
		FROM goods_receipt_line l JOIN goods_receipt g ON g.id = l.receipt_id WHERE l.id = $1`, lineID).Scan(
		&r.ReceiptID, &r.ReceiptStatus, &r.ReceiptBranch, &r.ReceiptVendor, &r.ReceiptWarehouse, &r.ReceiptDate,
		&r.ItemID, &r.UOMID, &r.Factor, &r.BaseQty, &r.QtyBilled, &r.QtyReturned, &r.UnitCost,
		&r.StockWarehouseID, &r.POLineID, &r.TaxCodeID, &r.TaxRatePercent, &r.DPPNum, &r.DPPDen, &r.Treatment, &r.Inclusive)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.BadRequest("Baris penerimaan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris penerimaan.", err)
	}
	return &r, nil
}

func computeReturnLinesTx(ctx context.Context, tx pgx.Tx, receiptID string, inputs []ReturnLineInput) ([]returnLineCalc, error) {
	if len(inputs) == 0 {
		return nil, shared.BadRequest("Minimal satu baris retur harus diisi.")
	}
	seen := map[string]decimal.Decimal{}
	var out []returnLineCalc
	for i, in := range inputs {
		lineNo := i + 1
		qty, err := shared.ParseQty(strings.TrimSpace(in.Qty))
		if err != nil || !qty.IsPositive() {
			return nil, shared.BadRequest("Baris " + itoa(lineNo) + ": jumlah retur tidak valid.")
		}
		rl, err := loadReturnReceiptLineTx(ctx, tx, strings.TrimSpace(in.ReceiptLineID))
		if err != nil {
			return nil, err
		}
		if receiptID != "" && rl.ReceiptID != receiptID {
			return nil, shared.BadRequest("Baris " + itoa(lineNo) + ": baris penerimaan bukan milik penerimaan ini.")
		}
		if rl.ReceiptStatus != "posted" {
			return nil, shared.Conflict("Baris " + itoa(lineNo) + ": penerimaan belum diposting.")
		}
		baseQty := qty.Mul(rl.Factor)
		avail := rl.BaseQty.Sub(rl.QtyReturned)
		seen[rl.ReceiptID+":"+in.ReceiptLineID] = seen[rl.ReceiptID+":"+in.ReceiptLineID].Add(baseQty)
		if baseQty.GreaterThan(avail) {
			return nil, shared.Conflict("Baris " + itoa(lineNo) + ": jumlah retur melebihi sisa yang dapat diretur.")
		}
		if baseQty.GreaterThan(rl.BaseQty) {
			return nil, shared.Conflict("Baris " + itoa(lineNo) + ": jumlah retur melebihi jumlah diterima.")
		}
		unbilled := rl.BaseQty.Sub(rl.QtyBilled).Sub(rl.QtyReturned)
		if unbilled.IsNegative() {
			unbilled = decimal.Zero
		}
		grniQty := baseQty
		if grniQty.GreaterThan(unbilled) {
			grniQty = unbilled
		}
		billedQty := baseQty.Sub(grniQty)
		// rl.UnitCost is already tax-exclusive (PO line_net / ordered_base), so do not extract inclusive tax again (PO-07).
		snap := snapshotFromLine(deref(rl.TaxCodeID), nil, strPtr(rl.Treatment), false, rl.TaxRatePercent, rl.DPPNum, rl.DPPDen)
		net := decimal.Zero
		tax := decimal.Zero
		if billedQty.IsPositive() {
			la, err := computeLineAmounts(billedQty, rl.UnitCost, decimal.Zero, snap)
			if err != nil {
				return nil, err
			}
			net = la.Net
			tax = la.Tax
		}
		grni := shared.RoundMoney(grniQty.Mul(rl.UnitCost))
		out = append(out, returnLineCalc{
			ReceiptLineID: in.ReceiptLineID, ItemID: rl.ItemID, UOMID: rl.UOMID, Factor: rl.Factor, Qty: qty, BaseQty: baseQty,
			UnitCost: rl.UnitCost, Net: net, Tax: tax, Total: net.Add(tax), Grni: grni, Billed: billedQty.IsPositive(),
			TaxCodeID: rl.TaxCodeID, TaxRate: rl.TaxRatePercent, DPPNum: rl.DPPNum, DPPDen: rl.DPPDen, Treatment: rl.Treatment,
			Inclusive: rl.Inclusive, Notes: strPtr(in.Notes), WarehouseID: rl.StockWarehouseID, POLineID: rl.POLineID,
		})
	}
	return out, nil
}

func saveReturnLinesTx(ctx context.Context, tx pgx.Tx, returnID string, lines []returnLineCalc) error {
	if _, err := tx.Exec(ctx, `DELETE FROM purchase_return_line WHERE return_id = $1`, returnID); err != nil {
		return shared.Internal("Gagal mengganti baris retur.", err)
	}
	for i, l := range lines {
		if _, err := tx.Exec(ctx, `INSERT INTO purchase_return_line (id, return_id, line_no, receipt_line_id, item_id, uom_id, conversion_factor,
			qty, base_qty, unit_cost, stock_value, net_amount, tax_amount, total_amount, grni_amount, billed, tax_code_id, tax_rate_percent,
			dpp_numerator, dpp_denominator, notes)
			VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8::numeric,$9::numeric,$10::numeric,0,$11::numeric,$12::numeric,$13::numeric,$14::numeric,$15,$16,$17::numeric,$18,$19,$20)`,
			shared.NewID("prl"), returnID, i+1, l.ReceiptLineID, l.ItemID, l.UOMID, l.Factor.String(), l.Qty.String(), l.BaseQty.String(),
			l.UnitCost.String(), shared.FormatMoney(l.Net), shared.FormatMoney(l.Tax), shared.FormatMoney(l.Total), shared.FormatMoney(l.Grni),
			l.Billed, l.TaxCodeID, l.TaxRate.String(), l.DPPNum, l.DPPDen, l.Notes); err != nil {
			return shared.Internal("Gagal menyimpan baris retur.", err)
		}
	}
	return nil
}

func (s *Service) resolveReturnReceiptTx(ctx context.Context, tx pgx.Tx, receiptID string) (branchID, vendorID, warehouseID, status string, err error) {
	err = tx.QueryRow(ctx, `SELECT branch_id, vendor_id, warehouse_id, status FROM goods_receipt WHERE id = $1`, receiptID).Scan(&branchID, &vendorID, &warehouseID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", "", shared.BadRequest("Penerimaan tidak ditemukan.")
	}
	if err != nil {
		return "", "", "", "", shared.Internal("Gagal membaca penerimaan.", err)
	}
	return
}

func (s *Service) CreatePurchaseReturn(ctx context.Context, actor *auth.Actor, in ReturnInput, meta system.AuditMeta) (*PurchaseReturn, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	if in.DocDate == "" {
		in.DocDate = shared.TodayDate(shared.DefaultTimezone)
	}
	if in.PostingDate == "" {
		in.PostingDate = in.DocDate
	}
	if !validDate(in.DocDate) || !validDate(in.PostingDate) {
		return nil, shared.BadRequest("Tanggal tidak valid.")
	}
	if strings.TrimSpace(in.ReceiptID) == "" || strings.TrimSpace(in.Reason) == "" {
		return nil, shared.BadRequest("Penerimaan dan alasan retur wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	branchID, vendorID, warehouseID, status, err := s.resolveReturnReceiptTx(ctx, tx, in.ReceiptID)
	if err != nil {
		return nil, err
	}
	if status != "posted" {
		return nil, shared.Conflict("Retur hanya dapat dibuat dari penerimaan yang sudah diposting.")
	}
	if in.BranchID != "" && in.BranchID != branchID {
		return nil, shared.BadRequest("Cabang dokumen tidak sesuai cabang penerimaan.")
	}
	if in.WarehouseID != "" && in.WarehouseID != warehouseID {
		return nil, shared.BadRequest("Gudang retur harus sama dengan gudang penerimaan.")
	}
	lines, err := computeReturnLinesTx(ctx, tx, in.ReceiptID, in.Lines)
	if err != nil {
		return nil, err
	}
	id := shared.NewID("pret")
	var billID *string
	if strings.TrimSpace(in.BillID) != "" {
		b := in.BillID
		billID = &b
	}
	if _, err := tx.Exec(ctx, `INSERT INTO purchase_return (id, branch_id, doc_date, posting_date, vendor_id, receipt_id, warehouse_id, bill_id, reason, notes, status, created_by)
		VALUES ($1,$2,$3::date,$4::date,$5,$6,$7,$8,$9,$10,'draft',$11)`,
		id, branchID, in.DocDate, in.PostingDate, vendorID, in.ReceiptID, warehouseID, billID, strings.TrimSpace(in.Reason), strPtr(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan retur pembelian.", err)
	}
	if err := saveReturnLinesTx(ctx, tx, id, lines); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit retur pembelian.", err)
	}
	_ = meta
	return s.GetPurchaseReturn(ctx, actor, id)
}

func (s *Service) UpdatePurchaseReturn(ctx context.Context, actor *auth.Actor, id string, version int, in ReturnInput, meta system.AuditMeta) (*PurchaseReturn, error) {
	prev, err := s.GetPurchaseReturn(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	if in.DocDate == "" {
		in.DocDate = prev.DocDate
	}
	if in.PostingDate == "" {
		in.PostingDate = prev.PostingDate
	}
	if in.Reason == "" {
		in.Reason = prev.Reason
	}
	if !validDate(in.DocDate) || !validDate(in.PostingDate) {
		return nil, shared.BadRequest("Tanggal tidak valid.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	var v int
	if err := tx.QueryRow(ctx, `SELECT status, version FROM purchase_return WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		return nil, shared.Internal("Gagal mengunci retur.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya retur draft yang dapat diubah.")
	}
	lines, err := computeReturnLinesTx(ctx, tx, prev.ReceiptID, in.Lines)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_return SET doc_date = $2::date, posting_date = $3::date, reason = $4, notes = $5, version = version + 1, updated_at = now() WHERE id = $1`,
		id, in.DocDate, in.PostingDate, strings.TrimSpace(in.Reason), strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui retur.", err)
	}
	if err := saveReturnLinesTx(ctx, tx, id, lines); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit retur.", err)
	}
	_ = meta
	return s.GetPurchaseReturn(ctx, actor, id)
}

func (s *Service) SubmitPurchaseReturn(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*PurchaseReturn, error) {
	prev, err := s.GetPurchaseReturn(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	total := decimal.Zero
	for _, l := range prev.Lines {
		total = total.Add(mustDec(l.TotalAmount)).Add(mustDec(l.GrniAmount))
	}
	if err := submitGeneric(ctx, s, actor, "purchase_return", id, version, prev.BranchID, shared.FormatMoney(total), meta); err != nil {
		return nil, err
	}
	return s.GetPurchaseReturn(ctx, actor, id)
}

func (s *Service) PostPurchaseReturn(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*PurchaseReturn, error) {
	prev, err := s.GetPurchaseReturn(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:post", prev.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if idempotencyKey = strings.TrimSpace(idempotencyKey); idempotencyKey != "" {
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "purchase_return_post", actor.ID, hashRequest("purchase_return_post", id, itoa(version)))
		if err != nil {
			return nil, err
		}
		if !claimed {
			var out PurchaseReturn
			if err := json.Unmarshal(cached, &out); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &out, nil
		}
	}
	r, err := s.loadReturnTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci retur.", err)
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM purchase_return WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci retur.", err)
	}
	if r.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if r.Status != "draft" && r.Status != "approved" {
		return nil, shared.Conflict("Retur tidak dapat diposting pada status saat ini.")
	}
	returnTotal := decimal.Zero
	for _, l := range r.Lines {
		returnTotal = returnTotal.Add(mustDec(l.TotalAmount)).Add(mustDec(l.GrniAmount))
	}
	if err := requireApprovalTx(ctx, tx, "purchase_return", r.BranchID, r.Status, returnTotal); err != nil {
		return nil, err
	}
	if r.Approval != nil {
		// reload under lock
	}
	if r.Status == "draft" {
		app, _ := latestApprovalTx(ctx, tx, "purchase_return", id)
		if app != nil && app.Status == "menunggu" {
			return nil, shared.Conflict("Retur masih menunggu persetujuan.")
		}
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, r.PostingDate)
	if err != nil {
		return nil, err
	}
	grniAcc, err := resolveGRNIAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	payableAcc, err := resolvePayableAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	taxInputAcc, err := resolveTaxInputAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	varianceAcc, err := resolveVarianceAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	advanceAcc, err := resolveAdvanceSupplierAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	postingAt := time.Now().UTC()
	grniTotal := decimal.Zero
	payableTotal := decimal.Zero
	netTotal := decimal.Zero
	advanceTotal := decimal.Zero
	payableByBill := map[string]decimal.Decimal{}
	taxTotal := decimal.Zero
	stockTotal := decimal.Zero
	stockByWh := map[string]decimal.Decimal{}
	for _, l := range r.Lines {
		rl, err := loadReturnReceiptLineTx(ctx, tx, l.ReceiptLineID)
		if err != nil {
			return nil, err
		}
		baseQty := mustDec(l.BaseQty)
		avail := rl.BaseQty.Sub(rl.QtyReturned)
		if baseQty.GreaterThan(avail) {
			return nil, shared.Conflict("Baris " + itoa(l.LineNo) + ": jumlah retur melebihi sisa yang dapat diretur.")
		}
		allocs, err := buildReturnAllocationsTx(ctx, tx, l.ReceiptLineID, rl.ItemID, baseQty)
		if err != nil {
			return nil, err
		}
		unitCost := mustDec(l.UnitCost)
		res, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID: l.ItemID, WarehouseID: rl.StockWarehouseID, BranchID: r.BranchID, PostingAt: postingAt, PostingDate: r.PostingDate,
			SourceType: "PURCHASE_RETURN", SourceID: r.ID, SourceLineID: l.ID, QtyDelta: baseQty.Neg(), UnitCost: unitCost,
			Allocations: allocs,
		})
		if err != nil {
			return nil, err
		}
		stockValue := res.ValueDelta.Neg()
		if stockValue.IsNegative() {
			stockValue = decimal.Zero
		}
		if _, err := tx.Exec(ctx, `UPDATE purchase_return_line SET stock_value = $2::numeric WHERE id = $1`, l.ID, shared.FormatMoney(stockValue)); err != nil {
			return nil, shared.Internal("Gagal memperbarui nilai stok retur.", err)
		}
		grniTotal = grniTotal.Add(mustDec(l.GrniAmount))
		netAmt := mustDec(l.NetAmount)
		taxAmt := mustDec(l.TaxAmount)
		grossAmt := netAmt.Add(taxAmt)
		netTotal = netTotal.Add(netAmt)
		if grossAmt.IsPositive() {
			// Billed portion: reduce payable by DPP + PPN if the bill still has outstanding; otherwise it becomes a supplier advance (credit).
			var billID string
			errBill := tx.QueryRow(ctx, `SELECT b.id FROM vendor_bill_line bl JOIN vendor_bill b ON b.id = bl.bill_id
				WHERE bl.receipt_line_id = $1 AND b.status = 'posted' ORDER BY b.created_at, b.id LIMIT 1`, l.ReceiptLineID).Scan(&billID)
			applied := decimal.Zero
			if errBill == nil {
				outstanding, err := billOutstandingTx(ctx, tx, billID)
				if err != nil {
					return nil, err
				}
				applied = grossAmt
				if applied.GreaterThan(outstanding) {
					applied = outstanding
				}
				if applied.IsPositive() {
					payableByBill[billID] = payableByBill[billID].Add(applied)
					payableTotal = payableTotal.Add(applied)
				}
			} else if !errors.Is(errBill, pgx.ErrNoRows) {
				return nil, shared.Internal("Gagal mencari tagihan baris penerimaan.", errBill)
			}
			if rest := grossAmt.Sub(applied); rest.IsPositive() {
				advanceTotal = advanceTotal.Add(rest)
			}
		}
		taxTotal = taxTotal.Add(taxAmt)
		stockTotal = stockTotal.Add(stockValue)
		stockByWh[rl.StockWarehouseID] = stockByWh[rl.StockWarehouseID].Add(stockValue)
		if _, err := tx.Exec(ctx, `UPDATE goods_receipt_line SET qty_returned = qty_returned + $2::numeric WHERE id = $1`, l.ReceiptLineID, baseQty.String()); err != nil {
			return nil, shared.Internal("Gagal memperbarui jumlah diretur.", err)
		}
		if rl.POLineID != nil {
			if _, err := tx.Exec(ctx, `UPDATE purchase_order_line SET qty_returned = qty_returned + $2::numeric WHERE id = $1`, *rl.POLineID, baseQty.String()); err != nil {
				return nil, shared.Internal("Gagal memperbarui jumlah diretur PO.", err)
			}
		}
	}
	var jLines []accounting.JournalLineInput
	if grniTotal.IsPositive() {
		jLines = append(jLines, jLine(grniAcc, r.BranchID, r.VendorID, grniTotal, decimal.Zero, "Retur mengurangi GRNI"))
	}
	if payableTotal.IsPositive() {
		jLines = append(jLines, jLine(payableAcc, r.BranchID, r.VendorID, payableTotal, decimal.Zero, "Retur mengurangi utang usaha"))
	}
	if advanceTotal.IsPositive() {
		jLines = append(jLines, jLine(advanceAcc, r.BranchID, r.VendorID, advanceTotal, decimal.Zero, "Retur menjadi uang muka/piutang pemasok"))
	}
	if taxTotal.IsPositive() {
		jLines = append(jLines, jLine(taxInputAcc, r.BranchID, r.VendorID, decimal.Zero, taxTotal, "Koreksi PPN masukan"))
	}
	for wh, val := range stockByWh {
		if !val.IsPositive() {
			continue
		}
		stockAcc, err := resolveStockAccountTx(ctx, tx, wh)
		if err != nil {
			return nil, err
		}
		jLines = append(jLines, jLine(stockAcc, r.BranchID, "", decimal.Zero, val, "Stok keluar karena retur"))
	}
	variance := stockTotal.Sub(grniTotal).Sub(netTotal)
	if variance.IsPositive() {
		jLines = append(jLines, jLine(varianceAcc, r.BranchID, r.VendorID, variance, decimal.Zero, "Selisih nilai stok retur"))
	} else if variance.IsNegative() {
		jLines = append(jLines, jLine(varianceAcc, r.BranchID, r.VendorID, decimal.Zero, variance.Neg(), "Selisih nilai stok retur"))
	}
	if err := accounting.ValidateJournalBalance(jLines); err != nil {
		return nil, shared.Internal("Jurnal retur tidak seimbang: "+err.Error(), err)
	}
	number, err := system.NextDocNumberTx(ctx, tx, "PURCHASE_RETURN", r.BranchID, r.PostingDate)
	if err != nil {
		return nil, err
	}
	entryID, _, err := postJournalTx(ctx, tx, actor, "PRT", "PRT", r.BranchID, r.PostingDate, "purchase_return", r.ID, "post", "Retur pembelian "+number, jLines, meta)
	if err != nil {
		return nil, err
	}
	var oi []accounting.OpenItemInput
	for billID, amt := range payableByBill {
		oi = append(oi, accounting.OpenItemInput{Kind: "payable", PartyID: r.VendorID, AccountID: payableAcc, BranchID: r.BranchID,
			SourceType: "purchase_return", SourceID: r.ID, TargetType: "vendor_bill", TargetID: billID,
			Amount: amt.Neg(), PostingDate: r.PostingDate, JournalEntryID: entryID})
	}
	if advanceTotal.IsPositive() {
		oi = append(oi, accounting.OpenItemInput{Kind: "advance", PartyID: r.VendorID, AccountID: advanceAcc, BranchID: r.BranchID,
			SourceType: "purchase_return", SourceID: r.ID, TargetType: "advance", TargetID: r.ID,
			Amount: advanceTotal, PostingDate: r.PostingDate, JournalEntryID: entryID})
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, oi); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_return SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui retur.", err)
	}
	out, err := s.loadReturnTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_return_post", "purchase_return", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		bb, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, bb); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting retur.", err)
	}
	return out, nil
}

// buildReturnAllocationsTx splits the return quantity over the receipt line's tracked batch/serial allocations.
func buildReturnAllocationsTx(ctx context.Context, tx pgx.Tx, receiptLineID, itemID string, baseQty decimal.Decimal) ([]inventory.StockAllocation, error) {
	var hasBatch, hasSerial bool
	if err := tx.QueryRow(ctx, `SELECT has_batch, has_serial FROM item WHERE id = $1`, itemID).Scan(&hasBatch, &hasSerial); err != nil {
		return nil, shared.Internal("Gagal membaca pelacakan barang.", err)
	}
	track := "none"
	if hasBatch {
		track = "batch"
	}
	if hasSerial {
		track = "serial"
	}
	rows, err := tx.Query(ctx, `SELECT batch_no, serial_no, mfg_date::text, expiry_date::text, base_qty::text FROM doc_line_allocation
		WHERE doc_type = 'goods_receipt' AND doc_line_id = $1 ORDER BY created_at, id`, receiptLineID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alokasi penerimaan.", err)
	}
	var allocs []inventory.StockAllocation
	for rows.Next() {
		var batchNo, serialNo *string
		var mfg, exp *string
		var qtyStr string
		if err := rows.Scan(&batchNo, &serialNo, &mfg, &exp, &qtyStr); err != nil {
			rows.Close()
			return nil, shared.Internal("Gagal memindai alokasi penerimaan.", err)
		}
		if track == "none" {
			continue
		}
		allocs = append(allocs, inventory.StockAllocation{BatchNo: batchNo, SerialNo: serialNo, MfgDate: mfg, ExpiryDate: exp, BaseQty: mustDec(qtyStr)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca alokasi penerimaan.", err)
	}
	if track == "none" || len(allocs) == 0 {
		if track != "none" && len(allocs) == 0 {
			return nil, shared.Conflict("Penerimaan tidak memiliki data batch/seri untuk diretur.")
		}
		return nil, nil
	}
	remaining := baseQty
	out := []inventory.StockAllocation{}
	for _, a := range allocs {
		if !remaining.IsPositive() {
			break
		}
		take := a.BaseQty
		if take.GreaterThan(remaining) {
			take = remaining
		}
		na := a
		na.BaseQty = take
		na.QtyStr = shared.FormatQty(take)
		out = append(out, na)
		remaining = remaining.Sub(take)
	}
	if remaining.IsPositive() {
		return nil, shared.Conflict("Jumlah retur melebihi batch/seri yang tercatat pada penerimaan.")
	}
	return out, nil
}

func (s *Service) CancelPurchaseReturn(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*PurchaseReturn, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	prev, err := s.GetPurchaseReturn(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	var v int
	if err := tx.QueryRow(ctx, `SELECT status, version FROM purchase_return WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		return nil, shared.Internal("Gagal mengunci retur.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status == "cancelled" {
		return nil, shared.Conflict("Retur sudah dibatalkan.")
	}
	today := shared.TodayDate(shared.DefaultTimezone)
	if status == "posted" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, today); err != nil {
			return nil, err
		}
		postingAt := time.Now().UTC()
		for _, l := range prev.Lines {
			rl, err := loadReturnReceiptLineTx(ctx, tx, l.ReceiptLineID)
			if err != nil {
				return nil, err
			}
			allocs, err := buildReturnAllocationsTx(ctx, tx, l.ReceiptLineID, rl.ItemID, mustDec(l.BaseQty))
			if err != nil {
				return nil, err
			}
			val := mustDec(l.StockValue)
			if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
				ItemID: l.ItemID, WarehouseID: rl.StockWarehouseID, BranchID: prev.BranchID, PostingAt: postingAt, PostingDate: today,
				SourceType: "PURCHASE_RETURN_CANCEL", SourceID: prev.ID, SourceLineID: l.ID, QtyDelta: mustDec(l.BaseQty), UnitCost: mustDec(l.UnitCost),
				ValueDelta: &val, Allocations: allocs,
			}); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(ctx, `UPDATE goods_receipt_line SET qty_returned = GREATEST(qty_returned - $2::numeric, 0) WHERE id = $1`, l.ReceiptLineID, mustDec(l.BaseQty).String()); err != nil {
				return nil, shared.Internal("Gagal mengembalikan jumlah diretur.", err)
			}
			if rl.POLineID != nil {
				if _, err := tx.Exec(ctx, `UPDATE purchase_order_line SET qty_returned = GREATEST(qty_returned - $2::numeric, 0) WHERE id = $1`, *rl.POLineID, mustDec(l.BaseQty).String()); err != nil {
					return nil, shared.Internal("Gagal mengembalikan jumlah diretur PO.", err)
				}
			}
		}
		oiRows, err := tx.Query(ctx, `SELECT id, kind, party_id, account_id, branch_id, target_type, target_id, amount::text, due_date::text FROM open_item_entry WHERE source_type = 'purchase_return' AND source_id = $1`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca open item retur.", err)
		}
		var oi []accounting.OpenItemInput
		for oiRows.Next() {
			var oid, kind, party, acc, br, tt, tid, amt string
			var due *string
			if err := oiRows.Scan(&oid, &kind, &party, &acc, &br, &tt, &tid, &amt, &due); err != nil {
				oiRows.Close()
				return nil, shared.Internal("Gagal memindai open item retur.", err)
			}
			oi = append(oi, accounting.OpenItemInput{Kind: kind, PartyID: party, AccountID: acc, BranchID: br,
				SourceType: "purchase_return_cancel", SourceID: id, TargetType: tt, TargetID: tid, Amount: mustDec(amt).Neg(),
				PostingDate: today, DueDate: deref(due), ReversesID: oid})
		}
		oiRows.Close()
		if err := oiRows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca open item retur.", err)
		}
		if len(oi) > 0 {
			if err := accounting.PostOpenItemsTx(ctx, tx, actor, oi); err != nil {
				return nil, err
			}
		}
		if err := reverseBySourceTx(ctx, tx, actor, "purchase_return", id, today, "Pembatalan retur "+deref(prev.Number), meta); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_return SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan retur.", err)
	}
	out, err := s.loadReturnTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_return_cancel", "purchase_return", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan retur.", err)
	}
	return out, nil
}
