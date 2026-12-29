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
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type BillLine struct {
	ID               string  `json:"id"`
	LineNo           int     `json:"lineNo"`
	ItemID           *string `json:"itemId"`
	ItemSku          string  `json:"itemSku,omitempty"`
	ItemName         string  `json:"itemName,omitempty"`
	ItemType         string  `json:"itemType,omitempty"`
	Description      string  `json:"description"`
	UOMID            *string `json:"uomId"`
	ConversionFactor string  `json:"conversionFactor"`
	Qty              string  `json:"qty"`
	UnitPrice        string  `json:"unitPrice"`
	DiscountPercent  string  `json:"discountPercent"`
	AccountID        *string `json:"accountId"`
	POLineID         *string `json:"poLineId"`
	ReceiptLineID    *string `json:"receiptLineId"`
	TaxCodeID        *string `json:"taxCodeId"`
	TaxRatePercent   string  `json:"taxRatePercent"`
	DPPNumerator     int     `json:"dppNumerator"`
	DPPDenominator   int     `json:"dppDenominator"`
	TaxTreatment     *string `json:"taxTreatment"`
	PriceInclusive   bool    `json:"priceInclusive"`
	TaxBase          string  `json:"taxBase"`
	TaxAmount        string  `json:"taxAmount"`
	LineSubtotal     string  `json:"lineSubtotal"`
	LineDiscount     string  `json:"lineDiscount"`
	LineNet          string  `json:"lineNet"`
	LineTotal        string  `json:"lineTotal"`
	GrniAmount       string  `json:"grniAmount"`
	BilledBaseQty    string  `json:"billedBaseQty"`
	IsService        bool    `json:"isService"`
	Notes            *string `json:"notes"`
}

type BillCharge struct {
	ID            string  `json:"id"`
	LineNo        int     `json:"lineNo"`
	Description   string  `json:"description"`
	Amount        string  `json:"amount"`
	AddsToStock   bool    `json:"addsToStock"`
	AddsToPayable bool    `json:"addsToPayable"`
	AccountID     *string `json:"accountId"`
}

type VendorBill struct {
	ID                string        `json:"id"`
	Number            *string       `json:"number"`
	VendorBillNo      string        `json:"vendorBillNo"`
	BranchID          string        `json:"branchId"`
	DocDate           string        `json:"docDate"`
	PostingDate       string        `json:"postingDate"`
	VendorID          string        `json:"vendorId"`
	VendorName        string        `json:"vendorName,omitempty"`
	POID              *string       `json:"poId"`
	PONumber          *string       `json:"poNumber,omitempty"`
	PaymentTermID     *string       `json:"paymentTermId"`
	DueDate           *string       `json:"dueDate"`
	Currency          string        `json:"currency"`
	ExchangeRate      string        `json:"exchangeRate"`
	Status            string        `json:"status"`
	MatchStatus       string        `json:"matchStatus"`
	MatchNotes        *string       `json:"matchNotes"`
	PaymentHold       bool          `json:"paymentHold"`
	PaymentHoldReason *string       `json:"paymentHoldReason"`
	WithholdingTypeID *string       `json:"withholdingTypeId"`
	WithholdingBase   string        `json:"withholdingBase"`
	WithholdingAmount string        `json:"withholdingAmount"`
	Subtotal          string        `json:"subtotal"`
	DiscountTotal     string        `json:"discountTotal"`
	TaxTotal          string        `json:"taxTotal"`
	ChargesTotal      string        `json:"chargesTotal"`
	GrandTotal        string        `json:"grandTotal"`
	AmountPayable     string        `json:"amountPayable"`
	PaidAmount        string        `json:"paidAmount"`
	OutstandingAmount string        `json:"outstandingAmount"`
	PaymentStatus     string        `json:"paymentStatus"`
	Version           int           `json:"version"`
	TermsTemplateID   *string       `json:"termsTemplateId"`
	TermsText         *string       `json:"termsText"`
	Notes             *string       `json:"notes"`
	CancelReason      *string       `json:"cancelReason"`
	PeriodID          *string       `json:"periodId"`
	PrintCount        int           `json:"printCount"`
	CreatedBy         string        `json:"createdBy"`
	ApprovedBy        *string       `json:"approvedBy"`
	PostedBy          *string       `json:"postedBy"`
	PostedAt          *string       `json:"postedAt"`
	CreatedAt         string        `json:"createdAt"`
	UpdatedAt         string        `json:"updatedAt"`
	Lines             []BillLine    `json:"lines,omitempty"`
	Charges           []BillCharge  `json:"charges,omitempty"`
	Approval          *approvalInfo `json:"approval,omitempty"`
}

type BillLineInput struct {
	ItemID          string `json:"itemId"`
	Description     string `json:"description"`
	UOMID           string `json:"uomId"`
	Qty             string `json:"qty"`
	UnitPrice       string `json:"unitPrice"`
	DiscountPercent string `json:"discountPercent"`
	TaxCodeID       string `json:"taxCodeId"`
	AccountID       string `json:"accountId"`
	POLineID        string `json:"poLineId"`
	ReceiptLineID   string `json:"receiptLineId"`
	Notes           string `json:"notes"`
}

type BillChargeInput struct {
	Description   string `json:"description"`
	Amount        string `json:"amount"`
	AddsToStock   *bool  `json:"addsToStock"`
	AddsToPayable *bool  `json:"addsToPayable"`
	AccountID     string `json:"accountId"`
}

type BillInput struct {
	Version           int               `json:"version"`
	BranchID          string            `json:"branchId"`
	DocDate           string            `json:"docDate"`
	PostingDate       string            `json:"postingDate"`
	VendorID          string            `json:"vendorId"`
	VendorBillNo      string            `json:"vendorBillNo"`
	POID              string            `json:"poId"`
	PaymentTermID     string            `json:"paymentTermId"`
	WithholdingTypeID string            `json:"withholdingTypeId"`
	TermsTemplateID   string            `json:"termsTemplateId"`
	Notes             string            `json:"notes"`
	Lines             []BillLineInput   `json:"lines"`
	Charges           []BillChargeInput `json:"charges"`
}

const billCols = `b.id, b.number, b.vendor_bill_no, b.branch_id, b.doc_date::text, b.posting_date::text, b.vendor_id, COALESCE(v.name, ''),
	b.po_id, COALESCE(po.number, ''), b.payment_term_id, b.due_date::text, b.currency, b.exchange_rate::text, b.status,
	b.match_status, b.match_notes, b.payment_hold, b.payment_hold_reason, b.withholding_type_id, b.withholding_base::text,
	b.withholding_amount::text, b.subtotal::text, b.discount_total::text, b.tax_total::text, b.charges_total::text,
	b.grand_total::text, b.amount_payable::text, b.terms_template_id, b.terms_text, b.notes, b.cancel_reason, b.period_id,
	b.version, b.print_count, b.created_by, b.approved_by, b.posted_by, b.posted_at::text, b.created_at::text, b.updated_at::text`

func scanBill(row pgx.Row) (*VendorBill, error) {
	var b VendorBill
	err := row.Scan(&b.ID, &b.Number, &b.VendorBillNo, &b.BranchID, &b.DocDate, &b.PostingDate, &b.VendorID, &b.VendorName,
		&b.POID, &b.PONumber, &b.PaymentTermID, &b.DueDate, &b.Currency, &b.ExchangeRate, &b.Status,
		&b.MatchStatus, &b.MatchNotes, &b.PaymentHold, &b.PaymentHoldReason, &b.WithholdingTypeID, &b.WithholdingBase,
		&b.WithholdingAmount, &b.Subtotal, &b.DiscountTotal, &b.TaxTotal, &b.ChargesTotal,
		&b.GrandTotal, &b.AmountPayable, &b.TermsTemplateID, &b.TermsText, &b.Notes, &b.CancelReason, &b.PeriodID,
		&b.Version, &b.PrintCount, &b.CreatedBy, &b.ApprovedBy, &b.PostedBy, &b.PostedAt, &b.CreatedAt, &b.UpdatedAt)
	return &b, err
}

func billSelect() string {
	return `SELECT ` + billCols + ` FROM vendor_bill b
		LEFT JOIN party v ON v.id = b.vendor_id
		LEFT JOIN purchase_order po ON po.id = b.po_id`
}

func (s *Service) loadBillTx(ctx context.Context, tx pgx.Tx, id string) (*VendorBill, error) {
	b, err := scanBill(tx.QueryRow(ctx, billSelect()+` WHERE b.id = $1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT l.id, l.line_no, l.item_id, COALESCE(i.sku, ''), COALESCE(i.name, ''), COALESCE(i.item_type, ''), l.description,
			l.uom_id, l.conversion_factor::text, l.qty::text, l.unit_price::text, l.discount_percent::text, l.account_id,
			l.po_line_id, l.receipt_line_id, l.tax_code_id, l.tax_rate_percent::text, l.dpp_numerator, l.dpp_denominator,
			l.tax_treatment, l.price_inclusive, l.tax_base::text, l.tax_amount::text, l.line_subtotal::text, l.line_discount::text,
			l.line_net::text, l.line_total::text, l.grni_amount::text, l.billed_base_qty::text, l.is_service, l.notes
		FROM vendor_bill_line l LEFT JOIN item i ON i.id = l.item_id
		WHERE l.bill_id = $1 ORDER BY l.line_no
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris tagihan.", err)
	}
	defer rows.Close()
	b.Lines = []BillLine{}
	for rows.Next() {
		var l BillLine
		if err := rows.Scan(&l.ID, &l.LineNo, &l.ItemID, &l.ItemSku, &l.ItemName, &l.ItemType, &l.Description,
			&l.UOMID, &l.ConversionFactor, &l.Qty, &l.UnitPrice, &l.DiscountPercent, &l.AccountID,
			&l.POLineID, &l.ReceiptLineID, &l.TaxCodeID, &l.TaxRatePercent, &l.DPPNumerator, &l.DPPDenominator,
			&l.TaxTreatment, &l.PriceInclusive, &l.TaxBase, &l.TaxAmount, &l.LineSubtotal, &l.LineDiscount,
			&l.LineNet, &l.LineTotal, &l.GrniAmount, &l.BilledBaseQty, &l.IsService, &l.Notes); err != nil {
			return nil, shared.Internal("Gagal memindai baris tagihan.", err)
		}
		b.Lines = append(b.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris tagihan.", err)
	}
	rows2, err := tx.Query(ctx, `SELECT id, line_no, description, amount::text, adds_to_stock, adds_to_payable, account_id FROM vendor_bill_charge WHERE bill_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca biaya tagihan.", err)
	}
	defer rows2.Close()
	b.Charges = []BillCharge{}
	for rows2.Next() {
		var c BillCharge
		if err := rows2.Scan(&c.ID, &c.LineNo, &c.Description, &c.Amount, &c.AddsToStock, &c.AddsToPayable, &c.AccountID); err != nil {
			return nil, shared.Internal("Gagal memindai biaya tagihan.", err)
		}
		b.Charges = append(b.Charges, c)
	}
	if err := rows2.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca biaya tagihan.", err)
	}
	open := decimal.Zero
	if b.Status == "posted" {
		var openStr string
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(sum(amount), 0)::text FROM open_item_entry
			WHERE kind = 'payable' AND target_type = 'vendor_bill' AND target_id = $1
		`, id).Scan(&openStr); err != nil {
			return nil, shared.Internal("Gagal membaca saldo utang tagihan.", err)
		}
		open, _ = decimal.NewFromString(openStr)
	}
	computeBillPayment(b, open)
	return b, nil
}

// computeBillPayment menurunkan status bayar dari saldo open item. Utang baru ada setelah posting:
// sebelum itu belum ada yang dibayar, dan tagihan batal tidak punya utang.
func computeBillPayment(b *VendorBill, open decimal.Decimal) {
	payable, _ := decimal.NewFromString(b.AmountPayable)
	paid, outstanding := decimal.Zero, payable
	switch b.Status {
	case "posted":
		outstanding = decimal.Max(open, decimal.Zero)
		paid = decimal.Max(payable.Sub(open), decimal.Zero)
	case "cancelled":
		outstanding = decimal.Zero
	}
	b.PaidAmount = shared.FormatMoney(paid)
	b.OutstandingAmount = shared.FormatMoney(outstanding)
	switch {
	case paid.IsZero():
		b.PaymentStatus = "belum"
	case outstanding.IsZero():
		b.PaymentStatus = "lunas"
	default:
		b.PaymentStatus = "sebagian"
	}
}

// fillBillPayments mengisi status bayar untuk daftar, dengan rumus yang sama dengan halaman rincian.
func (s *Service) fillBillPayments(ctx context.Context, bills []VendorBill) error {
	ids := make([]string, len(bills))
	for i := range bills {
		ids[i] = bills[i].ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT target_id, sum(amount)::text FROM open_item_entry
		WHERE kind = 'payable' AND target_type = 'vendor_bill' AND target_id = ANY($1) GROUP BY target_id
	`, ids)
	if err != nil {
		return shared.Internal("Gagal membaca saldo utang tagihan.", err)
	}
	defer rows.Close()
	open := map[string]decimal.Decimal{}
	for rows.Next() {
		var id, amount string
		if err := rows.Scan(&id, &amount); err != nil {
			return shared.Internal("Gagal memindai saldo utang tagihan.", err)
		}
		open[id], _ = decimal.NewFromString(amount)
	}
	if err := rows.Err(); err != nil {
		return shared.Internal("Gagal membaca saldo utang tagihan.", err)
	}
	for i := range bills {
		computeBillPayment(&bills[i], open[bills[i].ID])
	}
	return nil
}

func (s *Service) ListVendorBills(ctx context.Context, actor *auth.Actor, branchID, vendorID, status, q string, limit, offset int, qparams ...shared.ListQueryParams) ([]VendorBill, int, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	like := "%" + strings.ToLower(strings.TrimSpace(q)) + "%"
	where := `WHERE ($1 = '' OR b.branch_id = $1) AND ($2 = '' OR b.vendor_id = $2) AND ($3 = '' OR b.status = $3)
		  AND ($4 = '%%' OR lower(b.vendor_bill_no) LIKE $4 OR lower(COALESCE(b.number, '')) LIKE $4 OR lower(COALESCE(v.name, '')) LIKE $4)`
	args := []any{strings.TrimSpace(branchID), strings.TrimSpace(vendorID), strings.TrimSpace(status), like}
	idx := 5
	orderSQL := "b.created_at DESC, b.id DESC"
	if len(qparams) > 0 {
		qp := qparams[0]
		extraSQL, extraArgs, nextIdx, err := shared.BuildFilterSQL(qp.Filters, map[string]shared.FilterFieldSpec{
			"number":       {Column: "b.number", Type: shared.FieldText},
			"vendorBillNo": {Column: "b.vendor_bill_no", Type: shared.FieldText},
			"status":       {Column: "b.status", Type: shared.FieldText},
			"branchId":     {Column: "b.branch_id", Type: shared.FieldText},
			"supplierId":   {Column: "b.vendor_id", Type: shared.FieldText},
			"docDate":      {Column: "b.doc_date", Type: shared.FieldDate},
			"dueDate":      {Column: "b.due_date", Type: shared.FieldDate},
			"grandTotal":   {Column: "b.grand_total", Type: shared.FieldNumeric},
			"createdAt":    {Column: "b.created_at", Type: shared.FieldTimestamp},
			"updatedAt":    {Column: "b.updated_at", Type: shared.FieldTimestamp},
		}, idx)
		if err != nil {
			return nil, 0, err
		}
		where += extraSQL
		args = append(args, extraArgs...)
		idx = nextIdx
		orderSQL, err = shared.BuildSortSQL(qp.SortBy, qp.SortDir, map[string]string{
			"number":     "b.number",
			"docDate":    "b.doc_date",
			"dueDate":    "b.due_date",
			"status":     "b.status",
			"grandTotal": "b.grand_total",
			"createdAt":  "b.created_at",
			"updatedAt":  "b.updated_at",
		}, orderSQL)
		if err != nil {
			return nil, 0, err
		}
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s, count(*) OVER()
		FROM vendor_bill b LEFT JOIN party v ON v.id = b.vendor_id LEFT JOIN purchase_order po ON po.id = b.po_id
		%s
		ORDER BY %s LIMIT $%d OFFSET $%d
	`, billCols, where, orderSQL, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca tagihan pemasok.", err)
	}
	defer rows.Close()
	out := []VendorBill{}
	total := 0
	for rows.Next() {
		var b VendorBill
		var c int
		if err := rows.Scan(&b.ID, &b.Number, &b.VendorBillNo, &b.BranchID, &b.DocDate, &b.PostingDate, &b.VendorID, &b.VendorName,
			&b.POID, &b.PONumber, &b.PaymentTermID, &b.DueDate, &b.Currency, &b.ExchangeRate, &b.Status,
			&b.MatchStatus, &b.MatchNotes, &b.PaymentHold, &b.PaymentHoldReason, &b.WithholdingTypeID, &b.WithholdingBase,
			&b.WithholdingAmount, &b.Subtotal, &b.DiscountTotal, &b.TaxTotal, &b.ChargesTotal,
			&b.GrandTotal, &b.AmountPayable, &b.TermsTemplateID, &b.TermsText, &b.Notes, &b.CancelReason, &b.PeriodID,
			&b.Version, &b.PrintCount, &b.CreatedBy, &b.ApprovedBy, &b.PostedBy, &b.PostedAt, &b.CreatedAt, &b.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai tagihan pemasok.", err)
		}
		total = c
		if actor.HasBranch(b.BranchID) {
			out = append(out, b)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, shared.Internal("Gagal membaca tagihan pemasok.", err)
	}
	if err := s.fillBillPayments(ctx, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (s *Service) GetVendorBill(ctx context.Context, actor *auth.Actor, id string) (*VendorBill, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	b, err := s.loadBillTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Tagihan pemasok tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:view", b.BranchID); err != nil {
		return nil, err
	}
	b.Approval, _ = latestApprovalTx(ctx, tx, "vendor_bill", id)
	return b, nil
}

type receiptLineInfo struct {
	ID               string
	ReceiptID        string
	POID             *string
	POLineID         *string
	ItemID           string
	UOMID            string
	ConversionFactor string
	BaseQty          decimal.Decimal
	UnitCost         decimal.Decimal
	LineValue        decimal.Decimal
	QtyBilled        decimal.Decimal
	QtyReturned      decimal.Decimal
	InspectionStatus string
	StockWarehouseID string
	TaxCodeID        *string
	TaxRateID        *string
	TaxTreatment     *string
	PriceInclusive   bool
	TaxRatePercent   decimal.Decimal
	DPPNum           int
	DPPDen           int
	ReceiptStatus    string
}

func loadReceiptLineInfoTx(ctx context.Context, tx pgx.Tx, id string) (*receiptLineInfo, error) {
	var r receiptLineInfo
	var unitCost, lineValue, baseQty, billed, returned, rate string
	err := tx.QueryRow(ctx, `
		SELECT l.id, l.receipt_id, g.po_id, l.po_line_id, l.item_id, l.uom_id, l.conversion_factor::text, l.base_qty::text,
			l.unit_cost::text, l.line_value::text, l.qty_billed::text, l.qty_returned::text, l.inspection_status,
			COALESCE(l.stock_warehouse_id, g.warehouse_id), l.tax_code_id, l.tax_rate_id, l.tax_treatment, l.price_inclusive,
			l.tax_rate_percent::text, l.dpp_numerator, l.dpp_denominator, g.status
		FROM goods_receipt_line l JOIN goods_receipt g ON g.id = l.receipt_id WHERE l.id = $1
	`, id).Scan(&r.ID, &r.ReceiptID, &r.POID, &r.POLineID, &r.ItemID, &r.UOMID, &r.ConversionFactor, &baseQty,
		&unitCost, &lineValue, &billed, &returned, &r.InspectionStatus, &r.StockWarehouseID, &r.TaxCodeID, &r.TaxRateID, &r.TaxTreatment, &r.PriceInclusive,
		&rate, &r.DPPNum, &r.DPPDen, &r.ReceiptStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.BadRequest("Baris penerimaan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris penerimaan.", err)
	}
	r.BaseQty, _ = decimal.NewFromString(baseQty)
	r.UnitCost, _ = decimal.NewFromString(unitCost)
	r.LineValue, _ = decimal.NewFromString(lineValue)
	r.QtyBilled, _ = decimal.NewFromString(billed)
	r.QtyReturned, _ = decimal.NewFromString(returned)
	r.TaxRatePercent, _ = decimal.NewFromString(rate)
	return &r, nil
}

func (r *receiptLineInfo) available() decimal.Decimal {
	avail := r.BaseQty.Sub(r.QtyBilled).Sub(r.QtyReturned)
	if avail.IsNegative() {
		return decimal.Zero
	}
	return avail
}

// dueDateForTermTx computes the due date of the first payment term line (PUR-04).
func dueDateForTermTx(ctx context.Context, tx pgx.Tx, paymentTermID, docDate string) (string, error) {
	if strings.TrimSpace(paymentTermID) == "" {
		return docDate, nil
	}
	var days int
	var base string
	err := tx.QueryRow(ctx, `SELECT days, base FROM payment_term_line WHERE payment_term_id = $1 ORDER BY line_no LIMIT 1`, paymentTermID).Scan(&days, &base)
	if errors.Is(err, pgx.ErrNoRows) {
		return docDate, nil
	}
	if err != nil {
		return "", shared.Internal("Gagal membaca termin pembayaran.", err)
	}
	d, err := time.Parse("2006-01-02", docDate)
	if err != nil {
		return docDate, nil
	}
	if base == "end_of_month" {
		d = time.Date(d.Year(), d.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	}
	return d.AddDate(0, 0, days).Format("2006-01-02"), nil
}

type billLineCalc struct {
	Input         BillLineInput
	LineID        string
	ItemID        string
	IsService     bool
	Description   string
	UOMID         string
	Factor        decimal.Decimal
	Qty           decimal.Decimal
	BaseQty       decimal.Decimal
	BilledBaseQty decimal.Decimal
	UnitPrice     decimal.Decimal
	DiscPct       decimal.Decimal
	AccountID     string
	POLineID      string
	ReceiptLineID string
	ReceiptInfo   *receiptLineInfo
	Snap          *taxSnapshot
	Amounts       lineAmounts
	GrniAmount    decimal.Decimal
	MatchMismatch []string
}

// computeBillMatchTx evaluates 3-way match (PUR-05) and PUR-16 document-order control.
func computeBillMatchTx(ctx context.Context, tx pgx.Tx, vendorID, branchID, poID string, lines []billLineCalc) (matchStatus, notes string, err error) {
	st, err := loadSupplierSettingTx(ctx, tx, vendorID)
	if err != nil {
		return "", "", err
	}
	tolerance, _ := decimal.NewFromString(st.MatchTolerance)
	var issues []string
	anyStock := false
	for i := range lines {
		l := &lines[i]
		if l.IsService {
			if l.POLineID == "" {
				continue
			}
			pl, err := loadPOLineTx(ctx, tx, l.POLineID)
			if err != nil {
				return "", "", err
			}
			left := mustDec(pl.Qty).Mul(mustDec(pl.ConversionFactor)).Sub(mustDec(pl.QtyBilled))
			if l.BaseQty.GreaterThan(left) {
				issues = append(issues, fmt.Sprintf("Baris %d: qty jasa ditagih melebihi sisa PO (%s > %s)", i+1, l.BaseQty.StringFixed(6), left.StringFixed(6)))
			}
			continue
		}
		anyStock = true
		// PUR-16: PO and receipt required for stock item bills (configurable per supplier).
		if st.RequirePo && l.POLineID == "" {
			return "", "", shared.Conflict("Baris " + itoa(i+1) + ": tagihan barang wajib merujuk PO. Pengecualian dapat diatur per pemasok.")
		}
		if st.RequireReceipt && l.ReceiptInfo == nil {
			return "", "", shared.Conflict("Baris " + itoa(i+1) + ": tagihan barang wajib merujuk penerimaan yang sudah diposting.")
		}
		if l.POLineID != "" && poID == "" {
			return "", "", shared.BadRequest("Baris " + itoa(i+1) + ": baris PO dipilih tanpa header PO.")
		}
		if l.ReceiptInfo != nil {
			avail := l.ReceiptInfo.available()
			if l.BaseQty.GreaterThan(avail) {
				issues = append(issues, fmt.Sprintf("Baris %d: qty ditagih melebihi qty diterima yang belum ditagih (%s > %s)", i+1, l.BaseQty.StringFixed(6), avail.StringFixed(6)))
			}
			if l.ReceiptInfo.POLineID != nil && l.POLineID != "" && *l.ReceiptInfo.POLineID != l.POLineID {
				return "", "", shared.BadRequest("Baris " + itoa(i+1) + ": baris penerimaan tidak cocok dengan baris PO.")
			}
		}
		if l.POLineID != "" {
			pl, err := loadPOLineTx(ctx, tx, l.POLineID)
			if err != nil {
				return "", "", err
			}
			poPrice, _ := decimal.NewFromString(pl.UnitPrice)
			poDiscPct, _ := decimal.NewFromString(pl.DiscountPercent)
			poFactor, _ := decimal.NewFromString(pl.ConversionFactor)
			if poFactor.IsZero() {
				poFactor = decimal.NewFromInt(1)
			}
			poQty, _ := decimal.NewFromString(pl.Qty)
			poOrderedBase := poQty.Mul(poFactor)
			poLineNet, _ := decimal.NewFromString(pl.LineNet)
			poAllocDisc, _ := decimal.NewFromString(pl.AllocatedHeaderDiscount)
			poEffLineNet := poLineNet.Sub(poAllocDisc)
			if poEffLineNet.IsNegative() {
				poEffLineNet = decimal.Zero
			}

			// Normalize both PO and bill net unit prices (excl. tax, after line + header discount) to base UOM.
			var poBaseNet decimal.Decimal
			if (pl.PriceInclusive || poAllocDisc.IsPositive()) && poOrderedBase.IsPositive() && poEffLineNet.IsPositive() {
				poBaseNet = poEffLineNet.DivRound(poOrderedBase, 6)
			} else {
				poDiscFactor := decimal.NewFromInt(100).Sub(poDiscPct).Div(decimal.NewFromInt(100))
				poBaseNet = poPrice.Mul(poDiscFactor).DivRound(poFactor, 6)
			}
			billBaseNet := decimal.Zero
			if l.BaseQty.IsPositive() {
				billBaseNet = l.Amounts.Net.DivRound(l.BaseQty, 6)
			}
			lineDiff := billBaseNet.Sub(poBaseNet).Abs().Mul(l.BaseQty)
			if lineDiff.GreaterThan(tolerance) {
				if !l.DiscPct.Equal(poDiscPct) {
					issues = append(issues, fmt.Sprintf("Baris %d: harga/diskon tagihan berbeda dari PO (diskon %s%% vs %s%%, selisih %s > toleransi %s)", i+1, l.DiscPct.String(), poDiscPct.String(), shared.FormatMoney(lineDiff), shared.FormatMoney(tolerance)))
				} else {
					issues = append(issues, fmt.Sprintf("Baris %d: harga tagihan berbeda dari PO (selisih %s > toleransi %s)", i+1, shared.FormatMoney(lineDiff), shared.FormatMoney(tolerance)))
				}
			}

			// Compare tax rate / amount against PO line snapshot.
			poTaxRate, _ := decimal.NewFromString(pl.TaxRatePercent)
			poTreatment := deref(pl.TaxTreatment)
			billTaxRate := decimal.Zero
			billTreatment := ""
			if l.Snap != nil {
				billTaxRate = l.Snap.RatePercent
				billTreatment = l.Snap.Treatment
			}
			if !billTaxRate.Equal(poTaxRate) || (billTreatment != poTreatment && (billTaxRate.IsPositive() || poTaxRate.IsPositive())) {
				poDPP := l.Amounts.Net
				if pl.DPPDenominator > 0 && pl.DPPNumerator > 0 {
					poDPP = poDPP.Mul(decimal.NewFromInt(int64(pl.DPPNumerator))).Div(decimal.NewFromInt(int64(pl.DPPDenominator)))
				}
				expectedTax := shared.RoundMoney(poDPP.Mul(poTaxRate).Div(decimal.NewFromInt(100)))
				taxDiff := l.Amounts.Tax.Sub(expectedTax).Abs()
				if taxDiff.GreaterThan(tolerance) || !billTaxRate.Equal(poTaxRate) {
					issues = append(issues, fmt.Sprintf("Baris %d: pajak tagihan berbeda dari PO (%s%% vs %s%%, selisih %s)", i+1, billTaxRate.String(), poTaxRate.String(), shared.FormatMoney(taxDiff)))
				}
			}
		}
	}
	if len(issues) > 0 {
		return "selisih", strings.Join(issues, "; "), nil
	}
	if !anyStock {
		return "tidak_berlaku", "", nil
	}
	return "cocok", "", nil
}

func saveBillLinesTx(ctx context.Context, tx pgx.Tx, billID, vendorID, branchID, poID, docDate string, inputs []BillLineInput, charges []BillChargeInput, replace bool) (lines []billLineCalc, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal decimal.Decimal, matchStatus, matchNotes string, err error) {
	if len(inputs) == 0 {
		return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Tagihan harus memiliki minimal satu baris.")
	}
	if replace {
		if _, err := tx.Exec(ctx, `DELETE FROM vendor_bill_line WHERE bill_id = $1`, billID); err != nil {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.Internal("Gagal mengganti baris tagihan.", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM vendor_bill_charge WHERE bill_id = $1`, billID); err != nil {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.Internal("Gagal mengganti biaya tagihan.", err)
		}
	}
	// Used receipt qty tracker for multiple lines referencing the same receipt line.
	usedByReceipt := map[string]decimal.Decimal{}
	for i, in := range inputs {
		lineNo := i + 1
		calc := billLineCalc{Input: in, LineID: shared.NewID("vbl"), ItemID: strings.TrimSpace(in.ItemID), POLineID: strings.TrimSpace(in.POLineID), ReceiptLineID: strings.TrimSpace(in.ReceiptLineID)}
		qty, err := shared.ParseQty(in.Qty)
		if err != nil || !qty.IsPositive() {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Baris " + itoa(lineNo) + ": jumlah harus lebih dari 0.")
		}
		unitPrice, err := shared.ParseQty(in.UnitPrice)
		if err != nil || unitPrice.IsNegative() {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Baris " + itoa(lineNo) + ": harga satuan tidak valid.")
		}
		discPct := decimal.Zero
		if strings.TrimSpace(in.DiscountPercent) != "" {
			discPct, err = shared.ParseRate(in.DiscountPercent)
			if err != nil || discPct.IsNegative() || discPct.GreaterThan(decimal.NewFromInt(100)) {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Baris " + itoa(lineNo) + ": diskon tidak valid.")
			}
		}
		calc.Qty, calc.UnitPrice, calc.DiscPct = qty, unitPrice, discPct
		if calc.ItemID != "" {
			var itemType string
			if err := tx.QueryRow(ctx, `SELECT item_type FROM item WHERE id = $1 AND active = true`, calc.ItemID).Scan(&itemType); err != nil {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Baris " + itoa(lineNo) + ": barang tidak ditemukan.")
			}
			calc.IsService = itemType == "service"
		} else {
			calc.IsService = true
		}
		if calc.POLineID != "" {
			pl, err := loadPOLineTx(ctx, tx, calc.POLineID)
			if err != nil {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
			}
			if poID == "" || pl.POID != poID {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Baris " + itoa(lineNo) + ": baris PO bukan milik PO yang dipilih.")
			}
			if calc.ItemID == "" {
				calc.ItemID = pl.ItemID
			} else if calc.ItemID != pl.ItemID {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Baris " + itoa(lineNo) + ": barang tidak cocok dengan baris PO.")
			}
		}
		uomID := strings.TrimSpace(in.UOMID)
		if uomID == "" && calc.POLineID != "" {
			if pl, _ := loadPOLineTx(ctx, tx, calc.POLineID); pl != nil {
				uomID = pl.UOMID
			}
		}
		if calc.ItemID != "" {
			factor, err := conversionFactorTx(ctx, tx, calc.ItemID, uomID)
			if err != nil {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
			}
			if uomID == "" {
				_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, calc.ItemID).Scan(&uomID)
			}
			calc.Factor = factor
			calc.UOMID = uomID
		} else {
			calc.Factor = decimal.NewFromInt(1)
			calc.UOMID = uomID
		}
		calc.BaseQty = qty.Mul(calc.Factor)
		// Resolve receipt line: explicit or auto FIFO by PO line (or item for vendor).
		if !calc.IsService {
			if calc.ReceiptLineID != "" {
				info, err := loadReceiptLineInfoTx(ctx, tx, calc.ReceiptLineID)
				if err != nil {
					return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
				}
				if info.ReceiptStatus != "posted" {
					return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.Conflict("Baris " + itoa(lineNo) + ": penerimaan belum diposting.")
				}
				if info.InspectionStatus != "lulus" {
					return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.Conflict("Baris " + itoa(lineNo) + ": baris penerimaan belum lulus inspeksi.")
				}
				if info.ItemID != calc.ItemID {
					return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Baris " + itoa(lineNo) + ": baris penerimaan bukan untuk barang ini.")
				}
				calc.ReceiptInfo = info
				if calc.POLineID == "" && info.POLineID != nil {
					calc.POLineID = *info.POLineID
				}
			} else {
				// Auto-select receipt lines FIFO with remaining billable qty.
				query := `
					SELECT l.id FROM goods_receipt_line l JOIN goods_receipt g ON g.id = l.receipt_id
					WHERE g.status = 'posted' AND g.vendor_id = $1 AND l.item_id = $2 AND l.inspection_status = 'lulus'
					  AND ($3 = '' OR l.po_line_id = $3)
					  AND (l.base_qty - l.qty_billed - l.qty_returned) > 0
					ORDER BY g.posting_date, g.created_at, l.line_no LIMIT 20
				`
				rows, err := tx.Query(ctx, query, vendorID, calc.ItemID, calc.POLineID)
				if err != nil {
					return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.Internal("Gagal mencari penerimaan.", err)
				}
				var ids []string
				for rows.Next() {
					var rid string
					if err := rows.Scan(&rid); err != nil {
						rows.Close()
						return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.Internal("Gagal memindai penerimaan.", err)
					}
					ids = append(ids, rid)
				}
				rows.Close()
				for _, rid := range ids {
					info, err := loadReceiptLineInfoTx(ctx, tx, rid)
					if err != nil {
						return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
					}
					avail := info.available().Sub(usedByReceipt[rid])
					if avail.IsPositive() {
						calc.ReceiptInfo = info
						calc.ReceiptLineID = rid
						break
					}
				}
				if calc.ReceiptInfo != nil && calc.POLineID == "" && calc.ReceiptInfo.POLineID != nil {
					calc.POLineID = *calc.ReceiptInfo.POLineID
				}
			}
			if calc.ReceiptInfo != nil {
				avail := calc.ReceiptInfo.available().Sub(usedByReceipt[calc.ReceiptLineID])
				if avail.IsNegative() {
					avail = decimal.Zero
				}
				if calc.BaseQty.LessThan(avail) {
					calc.BilledBaseQty = calc.BaseQty
				} else {
					calc.BilledBaseQty = avail
				}
				usedByReceipt[calc.ReceiptLineID] = usedByReceipt[calc.ReceiptLineID].Add(calc.BilledBaseQty)
				if calc.ReceiptInfo.POLineID != nil && calc.POLineID == "" {
					calc.POLineID = *calc.ReceiptInfo.POLineID
				}
			}
		}
		if calc.IsService {
			calc.AccountID = strings.TrimSpace(in.AccountID)
			if calc.AccountID == "" {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Baris " + itoa(lineNo) + ": akun beban wajib dipilih untuk tagihan jasa/beban.")
			}
			if err := validatePostingAccountTx(ctx, tx, calc.AccountID, "Akun beban"); err != nil {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
			}
		}
		// Tax snapshot: use bill date (PUR-04: supplier bill date is reference for tax rate).
		taxCodeID := strings.TrimSpace(in.TaxCodeID)
		if taxCodeID == "" {
			if calc.POLineID != "" {
				if pl, _ := loadPOLineTx(ctx, tx, calc.POLineID); pl != nil {
					taxCodeID = deref(pl.TaxCodeID)
				}
			} else if calc.ReceiptInfo != nil {
				taxCodeID = deref(calc.ReceiptInfo.TaxCodeID)
			}
		}
		snap, err := resolveTaxTx(ctx, tx, taxCodeID, docDate)
		if err != nil {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
		}
		calc.Snap = snap
		amt, err := computeLineAmounts(qty, unitPrice, discPct, snap)
		if err != nil {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
		}
		calc.Amounts = amt
		// GRNI relief: proportional receipt value for matched qty.
		if calc.ReceiptInfo != nil && calc.ReceiptInfo.BaseQty.IsPositive() && calc.BilledBaseQty.IsPositive() {
			relief := calc.ReceiptInfo.LineValue.Mul(calc.BilledBaseQty).Div(calc.ReceiptInfo.BaseQty)
			calc.GrniAmount = shared.RoundMoney(relief)
		}
		desc := strings.TrimSpace(in.Description)
		if desc == "" {
			if calc.ItemID != "" {
				_ = tx.QueryRow(ctx, `SELECT name FROM item WHERE id = $1`, calc.ItemID).Scan(&desc)
			}
		}
		if desc == "" {
			desc = "Baris " + itoa(lineNo)
		}
		calc.Description = desc
		if _, err := tx.Exec(ctx, `
			INSERT INTO vendor_bill_line (
				id, bill_id, line_no, item_id, description, uom_id, conversion_factor, qty, unit_price, discount_percent, account_id,
				po_line_id, receipt_line_id, tax_code_id, tax_rate_id, tax_treatment, price_inclusive, tax_rate_percent,
				dpp_numerator, dpp_denominator, tax_base, tax_amount, line_subtotal, line_discount, line_net, line_total,
				grni_amount, billed_base_qty, is_service, notes
			) VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8::numeric,$9::numeric,$10::numeric,$11,$12,$13,$14,$15,$16,$17,$18::numeric,
				$19,$20,$21::numeric,$22::numeric,$23::numeric,$24::numeric,$25::numeric,$26::numeric,$27::numeric,$28::numeric,$29,$30)
		`, calc.LineID, billID, lineNo, strPtr(calc.ItemID), calc.Description, strPtr(calc.UOMID), shared.FormatFactor(calc.Factor),
			shared.FormatQty(qty), unitPrice.StringFixed(6), discPct.StringFixed(4), strPtr(calc.AccountID),
			strPtr(calc.POLineID), strPtr(calc.ReceiptLineID), strPtr(snap.TaxCodeID), strPtr(snap.TaxRateID), strPtr(snap.Treatment), snap.PriceInclusive,
			snap.RatePercent.StringFixed(4), snap.DPPNum, snap.DPPDen, shared.FormatMoney(amt.TaxBase), shared.FormatMoney(amt.Tax),
			shared.FormatMoney(amt.Subtotal), shared.FormatMoney(amt.Discount), shared.FormatMoney(amt.Net), shared.FormatMoney(amt.Total),
			shared.FormatMoney(calc.GrniAmount), shared.FormatQty(calc.BilledBaseQty), calc.IsService, strPtr(in.Notes)); err != nil {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.Internal("Gagal menyimpan baris tagihan.", err)
		}
		lines = append(lines, calc)
		subtotal = subtotal.Add(amt.Subtotal)
		discountTotal = discountTotal.Add(amt.Discount)
		taxTotal = taxTotal.Add(amt.Tax)
		grandTotal = grandTotal.Add(amt.Total)
	}
	for i, c := range charges {
		lineNo := i + 1
		desc := strings.TrimSpace(c.Description)
		if desc == "" {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Biaya " + itoa(lineNo) + ": keterangan wajib diisi.")
		}
		amt, err := shared.ParseMoney(c.Amount)
		if err != nil || !amt.IsPositive() {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Biaya " + itoa(lineNo) + ": nominal harus lebih dari 0.")
		}
		addsStock := false
		if c.AddsToStock != nil {
			addsStock = *c.AddsToStock
		}
		addsPayable := true
		if c.AddsToPayable != nil {
			addsPayable = *c.AddsToPayable
		}
		if !addsStock && !addsPayable {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Biaya " + itoa(lineNo) + ": pilih tambah nilai barang dan/atau tambah utang.")
		}
		accID := strings.TrimSpace(c.AccountID)
		if !addsStock {
			if accID == "" {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.BadRequest("Biaya " + itoa(lineNo) + ": akun beban wajib dipilih.")
			}
			if err := validatePostingAccountTx(ctx, tx, accID, "Akun beban"); err != nil {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
			}
		} else if accID != "" {
			if err := validatePostingAccountTx(ctx, tx, accID, "Akun biaya"); err != nil {
				return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO vendor_bill_charge (id, bill_id, line_no, description, amount, adds_to_stock, adds_to_payable, account_id)
			VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8)
		`, shared.NewID("vbc"), billID, lineNo, desc, shared.FormatMoney(amt), addsStock, addsPayable, strPtr(accID)); err != nil {
			return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", shared.Internal("Gagal menyimpan biaya tagihan.", err)
		}
		chargesTotal = chargesTotal.Add(amt)
		grandTotal = grandTotal.Add(amt)
	}
	matchStatus, matchNotes, err = computeBillMatchTx(ctx, tx, vendorID, branchID, poID, lines)
	if err != nil {
		return nil, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, "", "", err
	}
	return lines, subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, matchStatus, matchNotes, nil
}

func withholdingAmountTx(ctx context.Context, tx pgx.Tx, withholdingTypeID, docDate string, base decimal.Decimal) (decimal.Decimal, string, string, error) {
	if strings.TrimSpace(withholdingTypeID) == "" {
		return decimal.Zero, "", "", nil
	}
	var rateStr, accountID string
	err := tx.QueryRow(ctx, `
		SELECT rate_percent::text, account_id FROM withholding_tax
		WHERE id = $1 AND active = true AND effective_from <= $2::date AND (effective_to IS NULL OR effective_to >= $2::date)
	`, withholdingTypeID, docDate).Scan(&rateStr, &accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return decimal.Zero, "", "", shared.BadRequest("Jenis potongan pajak tidak berlaku pada tanggal tagihan.")
	}
	if err != nil {
		return decimal.Zero, "", "", shared.Internal("Gagal membaca jenis potongan pajak.", err)
	}
	rate, _ := decimal.NewFromString(rateStr)
	amt := shared.RoundMoney(base.Mul(rate).Div(decimal.NewFromInt(100)))
	return amt, accountID, rateStr, nil
}

func (s *Service) CreateVendorBill(ctx context.Context, actor *auth.Actor, in BillInput, meta system.AuditMeta) (*VendorBill, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.BranchID) == "" || strings.TrimSpace(in.VendorID) == "" || strings.TrimSpace(in.VendorBillNo) == "" {
		return nil, shared.BadRequest("Cabang, pemasok, dan nomor tagihan pemasok wajib diisi.")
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
	var isSupplier, active bool
	err = tx.QueryRow(ctx, `SELECT is_supplier, active FROM party WHERE id = $1`, in.VendorID).Scan(&isSupplier, &active)
	if errors.Is(err, pgx.ErrNoRows) || !isSupplier || !active {
		return nil, shared.BadRequest("Pemasok tidak ditemukan atau tidak aktif.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca pemasok.", err)
	}
	if strings.TrimSpace(in.POID) != "" {
		if err := ensurePONotOnHoldTx(ctx, tx, in.POID, "ditagih"); err != nil {
			return nil, err
		}
		var poBranch, poVendor, poStatus string
		err := tx.QueryRow(ctx, `SELECT branch_id, vendor_id, status FROM purchase_order WHERE id = $1`, in.POID).Scan(&poBranch, &poVendor, &poStatus)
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
			return nil, shared.Conflict("PO belum terkonfirmasi.")
		}
	}
	var dup bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendor_bill WHERE vendor_id = $1 AND lower(vendor_bill_no) = lower($2))`, in.VendorID, strings.TrimSpace(in.VendorBillNo)).Scan(&dup); err != nil {
		return nil, shared.Internal("Gagal memeriksa nomor tagihan.", err)
	}
	if dup {
		return nil, shared.Conflict("Nomor tagihan pemasok sudah dipakai untuk pemasok ini.")
	}
	ttID, termsText, err := resolveTermsTx(ctx, tx, in.TermsTemplateID)
	if err != nil {
		return nil, err
	}
	dueDate, err := dueDateForTermTx(ctx, tx, in.PaymentTermID, docDate)
	if err != nil {
		return nil, err
	}
	id := shared.NewID("vb")
	if _, err := tx.Exec(ctx, `
		INSERT INTO vendor_bill (id, vendor_bill_no, branch_id, doc_date, posting_date, vendor_id, po_id, payment_term_id, due_date,
			status, withholding_type_id, terms_template_id, terms_text, notes, created_by)
		VALUES ($1, $2, $3, $4::date, $5::date, $6, $7, $8, $9::date, 'draft', $10, $11, $12, $13, $14)
	`, id, strings.TrimSpace(in.VendorBillNo), in.BranchID, docDate, postingDate, in.VendorID, strPtr(in.POID), strPtr(in.PaymentTermID), dueDate,
		strPtr(in.WithholdingTypeID), strPtr(ttID), strPtr(termsText), strPtr(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat tagihan pemasok.", err)
	}
	lines, sub, disc, tax, chg, grand, matchStatus, matchNotes, err := saveBillLinesTx(ctx, tx, id, in.VendorID, in.BranchID, in.POID, docDate, in.Lines, in.Charges, false)
	if err != nil {
		return nil, err
	}
	netBase := sub.Sub(disc)
	withholding, _, _, err := withholdingAmountTx(ctx, tx, in.WithholdingTypeID, docDate, netBase)
	if err != nil {
		return nil, err
	}
	_ = lines
	payable := grand.Sub(withholding)
	if _, err := tx.Exec(ctx, `
		UPDATE vendor_bill SET subtotal = $2::numeric, discount_total = $3::numeric, tax_total = $4::numeric, charges_total = $5::numeric,
			grand_total = $6::numeric, withholding_base = $7::numeric, withholding_amount = $8::numeric, amount_payable = $9::numeric,
			match_status = $10, match_notes = $11 WHERE id = $1
	`, id, shared.FormatMoney(sub), shared.FormatMoney(disc), shared.FormatMoney(tax), shared.FormatMoney(chg),
		shared.FormatMoney(grand), shared.FormatMoney(netBase), shared.FormatMoney(withholding), shared.FormatMoney(payable),
		matchStatus, strPtr(matchNotes)); err != nil {
		return nil, shared.Internal("Gagal menghitung total tagihan.", err)
	}
	out, err := s.loadBillTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "vendor_bill_create", "vendor_bill", out.ID, out.BranchID, nil, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit tagihan pemasok.", err)
	}
	return out, nil
}

func (s *Service) UpdateVendorBill(ctx context.Context, actor *auth.Actor, id string, in BillInput, meta system.AuditMeta) (*VendorBill, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id FROM vendor_bill WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci tagihan.", err)
	}
	prev, err := s.loadBillTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Tagihan pemasok tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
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
	vendorBillNo := prev.VendorBillNo
	if strings.TrimSpace(in.VendorBillNo) != "" {
		vendorBillNo = strings.TrimSpace(in.VendorBillNo)
	}
	var dup bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendor_bill WHERE vendor_id = $1 AND lower(vendor_bill_no) = lower($2) AND id <> $3)`, prev.VendorID, vendorBillNo, id).Scan(&dup); err != nil {
		return nil, shared.Internal("Gagal memeriksa nomor tagihan.", err)
	}
	if dup {
		return nil, shared.Conflict("Nomor tagihan pemasok sudah dipakai untuk pemasok ini.")
	}
	paymentTerm := deref(prev.PaymentTermID)
	if strings.TrimSpace(in.PaymentTermID) != "" {
		paymentTerm = strings.TrimSpace(in.PaymentTermID)
	}
	poID := deref(prev.POID)
	if strings.TrimSpace(in.POID) != "" {
		poID = strings.TrimSpace(in.POID)
	}
	withholdingID := deref(prev.WithholdingTypeID)
	if strings.TrimSpace(in.WithholdingTypeID) != "" {
		withholdingID = strings.TrimSpace(in.WithholdingTypeID)
	}
	ttID, termsText := deref(prev.TermsTemplateID), deref(prev.TermsText)
	if strings.TrimSpace(in.TermsTemplateID) != "" && in.TermsTemplateID != ttID {
		ttID, termsText, err = resolveTermsTx(ctx, tx, in.TermsTemplateID)
		if err != nil {
			return nil, err
		}
	}
	dueDate, err := dueDateForTermTx(ctx, tx, paymentTerm, docDate)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE vendor_bill SET vendor_bill_no = $2, doc_date = $3::date, posting_date = $4::date, po_id = $5, payment_term_id = $6,
			due_date = $7::date, withholding_type_id = $8, terms_template_id = $9, terms_text = $10, notes = $11,
			version = version + 1, updated_at = now() WHERE id = $1
	`, id, vendorBillNo, docDate, postingDate, strPtr(poID), strPtr(paymentTerm), dueDate, strPtr(withholdingID), strPtr(ttID), strPtr(termsText), strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui tagihan pemasok.", err)
	}
	_, sub, disc, tax, chg, grand, matchStatus, matchNotes, err := saveBillLinesTx(ctx, tx, id, prev.VendorID, prev.BranchID, poID, docDate, in.Lines, in.Charges, true)
	if err != nil {
		return nil, err
	}
	netBase := sub.Sub(disc)
	withholding, _, _, err := withholdingAmountTx(ctx, tx, withholdingID, docDate, netBase)
	if err != nil {
		return nil, err
	}
	payable := grand.Sub(withholding)
	if _, err := tx.Exec(ctx, `
		UPDATE vendor_bill SET subtotal = $2::numeric, discount_total = $3::numeric, tax_total = $4::numeric, charges_total = $5::numeric,
			grand_total = $6::numeric, withholding_base = $7::numeric, withholding_amount = $8::numeric, amount_payable = $9::numeric,
			match_status = $10, match_notes = $11 WHERE id = $1
	`, id, shared.FormatMoney(sub), shared.FormatMoney(disc), shared.FormatMoney(tax), shared.FormatMoney(chg),
		shared.FormatMoney(grand), shared.FormatMoney(netBase), shared.FormatMoney(withholding), shared.FormatMoney(payable),
		matchStatus, strPtr(matchNotes)); err != nil {
		return nil, shared.Internal("Gagal menghitung total tagihan.", err)
	}
	out, err := s.loadBillTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "vendor_bill_update", "vendor_bill", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan tagihan.", err)
	}
	return out, nil
}

func (s *Service) SubmitVendorBill(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*VendorBill, error) {
	prev, err := s.GetVendorBill(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := scanBill(tx.QueryRow(ctx, billSelect()+` WHERE b.id = $1 FOR UPDATE OF b`, id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci tagihan.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diajukan.")
	}
	amount, _ := decimal.NewFromString(d.GrandTotal)
	ruleType := "vendor_bill"
	if d.MatchStatus == "selisih" {
		ruleType = "vendor_bill_match"
	}
	rule, err := findApprovalRuleTx(ctx, tx, ruleType, d.BranchID, amount)
	if err != nil {
		return nil, err
	}
	if rule == nil && ruleType == "vendor_bill_match" {
		// Fallback to a configured vendor_bill rule, otherwise block submission.
		rule, err = findApprovalRuleTx(ctx, tx, "vendor_bill", d.BranchID, amount)
		if err != nil {
			return nil, err
		}
		if rule == nil {
			return nil, shared.Conflict("Aturan persetujuan untuk selisih 3-way match belum dikonfigurasi.")
		}
	}
	newStatus := "approved"
	if rule != nil {
		newStatus = "pending_approval"
		if _, err := createApprovalRequestTx(ctx, tx, actor, "vendor_bill", id, deref(d.Number), d.BranchID, "approved", amount, rule); err != nil {
			return nil, err
		}
	} else if d.MatchStatus == "selisih" {
		return nil, shared.Conflict("Aturan persetujuan untuk selisih 3-way match belum dikonfigurasi.")
	}
	if _, err := tx.Exec(ctx, `UPDATE vendor_bill SET status = $2, approved_by = CASE WHEN $2 = 'approved' THEN $3 ELSE approved_by END,
		approved_at = CASE WHEN $2 = 'approved' THEN now() ELSE approved_at END, version = version + 1, updated_at = now() WHERE id = $1`, id, newStatus, actor.ID); err != nil {
		return nil, shared.Internal("Gagal mengajukan tagihan.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "vendor_bill_submit", "vendor_bill", id, d.BranchID, map[string]any{"status": "draft"}, map[string]any{"status": newStatus}, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pengajuan tagihan.", err)
	}
	return s.GetVendorBill(ctx, actor, id)
}

// applyStockValueDeltaTx adjusts stock value without qty (bill charge that adds to stock value).
func applyStockValueDeltaTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, itemID, warehouseID, branchID, sourceType, sourceID, sourceLineID, postingDate string, postingAt time.Time, delta decimal.Decimal) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_balance (item_id, warehouse_id, qty, value, reserved_qty)
		VALUES ($1, $2, 0, 0, 0) ON CONFLICT (item_id, warehouse_id) DO NOTHING
	`, itemID, warehouseID); err != nil {
		return shared.Internal("Gagal menyiapkan saldo stok.", err)
	}
	var qtyStr, valStr string
	var lastPosting *time.Time
	if err := tx.QueryRow(ctx, `SELECT qty::text, value::text, last_posting_at FROM stock_balance WHERE item_id = $1 AND warehouse_id = $2 FOR UPDATE`, itemID, warehouseID).Scan(&qtyStr, &valStr, &lastPosting); err != nil {
		return shared.Internal("Gagal mengunci saldo stok.", err)
	}
	qty, _ := decimal.NewFromString(qtyStr)
	val, _ := decimal.NewFromString(valStr)
	if qty.IsZero() {
		return shared.Conflict("Tidak dapat menambah nilai stok pada barang yang jumlah-nya nol.")
	}
	if lastPosting != nil && postingAt.Before(*lastPosting) {
		return shared.Conflict("Posting mundur ditolak untuk barang ini.")
	}
	newVal := val.Add(delta)
	if newVal.IsNegative() {
		return shared.Conflict("Nilai stok tidak boleh negatif.")
	}
	unitCost := newVal.DivRound(qty, 6)
	if _, err := tx.Exec(ctx, `UPDATE stock_balance SET value = $3::numeric, last_posting_at = $4, updated_at = now() WHERE item_id = $1 AND warehouse_id = $2`,
		itemID, warehouseID, shared.FormatMoney(newVal), postingAt); err != nil {
		return shared.Internal("Gagal memperbarui nilai stok.", err)
	}
	actorID := "system"
	if actor != nil && actor.ID != "" {
		actorID = actor.ID
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_ledger (id, item_id, warehouse_id, branch_id, posting_at, posting_date, source_type, source_id, source_line_id,
			qty_delta, unit_cost, value_delta, created_by)
		VALUES ($1, $2, $3, $4, $5, $6::date, $7, $8, $9, 0, $10::numeric, $11::numeric, $12)
	`, shared.NewID("slg"), itemID, warehouseID, branchID, postingAt, postingDate, sourceType, sourceID, sourceLineID,
		unitCost.StringFixed(6), shared.FormatMoney(delta), actorID); err != nil {
		return shared.Internal("Gagal menulis buku stok.", err)
	}
	return nil
}

func (s *Service) PostVendorBill(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*VendorBill, error) {
	prev, err := s.GetVendorBill(ctx, actor, id)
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
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "vendor_bill_post", actor.ID, hashRequest("vendor_bill_post", id, itoa(version)))
		if err != nil {
			return nil, err
		}
		if !claimed {
			var out VendorBill
			if err := json.Unmarshal(cached, &out); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &out, nil
		}
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM vendor_bill WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci tagihan.", err)
	}
	b, err := s.loadBillTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci tagihan.", err)
	}
	if b.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if b.Status == "pending_approval" {
		return nil, shared.Conflict("Tagihan masih menunggu persetujuan dan belum dapat diposting atau dibayar.")
	}
	if b.MatchStatus == "selisih" && b.Status == "draft" {
		return nil, shared.Conflict("Tagihan selisih 3-way match harus diajukan dan disetujui sebelum diposting.")
	}
	if b.Status != "draft" && b.Status != "approved" {
		return nil, shared.Conflict("Tagihan tidak dapat diposting pada status saat ini.")
	}
	for _, ln := range b.Lines {
		qty := mustDec(ln.Qty)
		up := mustDec(ln.UnitPrice)
		dp := mustDec(ln.DiscountPercent)
		ld := mustDec(ln.LineDiscount)
		ls := mustDec(ln.LineSubtotal)
		if !qty.IsPositive() {
			return nil, shared.BadRequest("Baris " + itoa(ln.LineNo) + ": jumlah harus lebih dari 0.")
		}
		if up.IsNegative() {
			return nil, shared.BadRequest("Baris " + itoa(ln.LineNo) + ": harga satuan tidak boleh negatif.")
		}
		if dp.IsNegative() || dp.GreaterThan(decimal.NewFromInt(100)) {
			return nil, shared.BadRequest("Baris " + itoa(ln.LineNo) + ": persen diskon harus antara 0 dan 100.")
		}
		if ld.IsNegative() || ld.GreaterThan(ls) {
			return nil, shared.BadRequest("Baris " + itoa(ln.LineNo) + ": diskon melebihi nilai baris.")
		}
	}
	if deref(b.POID) != "" {
		if err := ensurePONotOnHoldTx(ctx, tx, deref(b.POID), "ditagih"); err != nil {
			return nil, err
		}
	}
	if err := requireApprovalTx(ctx, tx, "vendor_bill", b.BranchID, b.Status, mustDec(b.GrandTotal)); err != nil {
		return nil, err
	}
	if err := checkSupplierBlockTx(ctx, tx, b.VendorID, "bills", b.PostingDate); err != nil {
		return nil, err
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, b.PostingDate)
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
	postingAt := time.Now().UTC()
	grniTotal := decimal.Zero
	stockLineNet := decimal.Zero
	expenseByAcc := map[string]decimal.Decimal{}
	var expenseOrder []string
	addExpense := func(acc string, amt decimal.Decimal) {
		if amt.IsZero() {
			return
		}
		if _, ok := expenseByAcc[acc]; !ok {
			expenseOrder = append(expenseOrder, acc)
		}
		expenseByAcc[acc] = expenseByAcc[acc].Add(amt)
	}
	for i := range b.Lines {
		l := &b.Lines[i]
		lineNet := mustDec(l.LineNet)
		grni := mustDec(l.GrniAmount)
		if l.IsService {
			addExpense(deref(l.AccountID), lineNet)
			if _, err := tx.Exec(ctx, `UPDATE vendor_bill_line SET grni_amount = 0 WHERE id = $1`, l.ID); err != nil {
				return nil, shared.Internal("Gagal memperbarui baris tagihan.", err)
			}
		} else {
			grniTotal = grniTotal.Add(grni)
			stockLineNet = stockLineNet.Add(lineNet)
		}
		if l.ReceiptLineID != nil {
			billed := mustDec(l.BilledBaseQty)
			if billed.IsPositive() {
				tag, err := tx.Exec(ctx, `UPDATE goods_receipt_line SET qty_billed = qty_billed + $2::numeric
					WHERE id = $1 AND qty_billed + $2::numeric <= base_qty - qty_returned`,
					*l.ReceiptLineID, shared.FormatQty(billed))
				if err != nil {
					return nil, shared.Internal("Gagal memperbarui qty ditagih penerimaan.", err)
				}
				if tag.RowsAffected() != 1 {
					return nil, shared.Conflict("Baris " + itoa(l.LineNo) + ": jumlah ditagih melebihi sisa penerimaan yang belum ditagih.")
				}
			}
		}
		if l.POLineID != nil && l.IsService {
			tag, err := tx.Exec(ctx, `UPDATE purchase_order_line SET qty_billed = qty_billed + $2::numeric
				WHERE id = $1 AND ($3 OR qty_billed + $2::numeric <= qty * conversion_factor)`,
				*l.POLineID, shared.FormatQty(mustDec(l.Qty).Mul(mustDec(l.ConversionFactor))), b.Status == "approved")
			if err != nil {
				return nil, shared.Internal("Gagal memperbarui qty ditagih PO.", err)
			}
			if tag.RowsAffected() != 1 {
				return nil, shared.Conflict("Jasa pada baris " + itoa(l.LineNo) + " sudah ditagih penuh di PO ini.")
			}
		} else if l.POLineID != nil {
			billed := mustDec(l.BilledBaseQty)
			if billed.IsPositive() {
				tag, err := tx.Exec(ctx, `UPDATE purchase_order_line SET qty_billed = qty_billed + $2::numeric
					WHERE id = $1 AND ($3 OR qty_billed + $2::numeric <= qty * conversion_factor)`,
					*l.POLineID, shared.FormatQty(billed), b.Status == "approved")
				if err != nil {
					return nil, shared.Internal("Gagal memperbarui qty ditagih PO.", err)
				}
				if tag.RowsAffected() != 1 {
					return nil, shared.Conflict("Baris " + itoa(l.LineNo) + ": jumlah ditagih melebihi jumlah PO.")
				}
			}
		}
	}
	taxTotal := mustDec(b.TaxTotal)
	// Biaya PO yang sudah dikapitalisasi saat penerimaan ada di GRNI; hanya sisanya yang menambah stok.
	capitalisedLeft, err := capitalisedChargeLeftTx(ctx, tx, b.ID)
	if err != nil {
		return nil, err
	}
	absorbed := decimal.Zero
	// Bill charges: addsToStock -> stock value adjustment allocated by line net; otherwise expense.
	stockChargeByLine := map[string]decimal.Decimal{}
	for _, c := range b.Charges {
		amt := mustDec(c.Amount)
		if !c.AddsToStock {
			addExpense(deref(c.AccountID), amt)
			continue
		}
		take := decimal.Min(amt, capitalisedLeft)
		capitalisedLeft = capitalisedLeft.Sub(take)
		absorbed = absorbed.Add(take)
		amt = amt.Sub(take)
		if amt.IsZero() {
			continue
		}
		if stockLineNet.IsZero() {
			return nil, shared.BadRequest("Biaya yang menambah nilai barang memerlukan baris barang stok.")
		}
		remaining := amt
		stockIdx := 0
		var stockLines []*BillLine
		for i := range b.Lines {
			if !b.Lines[i].IsService && b.Lines[i].ReceiptLineID != nil && mustDec(b.Lines[i].LineNet).IsPositive() {
				stockLines = append(stockLines, &b.Lines[i])
			}
		}
		for idx, l := range stockLines {
			var share decimal.Decimal
			if idx == len(stockLines)-1 {
				share = remaining
			} else {
				share = shared.RoundMoney(amt.Mul(mustDec(l.LineNet)).Div(stockLineNet))
				remaining = remaining.Sub(share)
			}
			stockChargeByLine[l.ID] = stockChargeByLine[l.ID].Add(share)
			stockIdx++
		}
		_ = stockIdx
	}
	// Apply stock value adjustments grouped by (item, warehouse).
	type swKey struct{ item, wh string }
	chargeBySW := map[swKey]decimal.Decimal{}
	for i := range b.Lines {
		l := &b.Lines[i]
		share := stockChargeByLine[l.ID]
		if !share.IsPositive() || l.ReceiptLineID == nil {
			continue
		}
		info, err := loadReceiptLineInfoTx(ctx, tx, *l.ReceiptLineID)
		if err != nil {
			return nil, err
		}
		key := swKey{item: info.ItemID, wh: info.StockWarehouseID}
		chargeBySW[key] = chargeBySW[key].Add(share)
	}
	var jLines []accounting.JournalLineInput
	if grniTotal.IsPositive() {
		jLines = append(jLines, jLine(grniAcc, b.BranchID, b.VendorID, grniTotal, decimal.Zero, "GRNI ditagih"))
	}
	if taxTotal.IsPositive() {
		jLines = append(jLines, jLine(taxInputAcc, b.BranchID, b.VendorID, taxTotal, decimal.Zero, "PPN masukan"))
	}
	for _, acc := range expenseOrder {
		if amt := expenseByAcc[acc]; amt.IsPositive() {
			jLines = append(jLines, jLine(acc, b.BranchID, "", amt, decimal.Zero, "Beban tagihan"))
		}
	}
	// Stock charges: debit stock account and adjust stock value.
	for key, share := range chargeBySW {
		if err := applyStockValueDeltaTx(ctx, tx, actor, key.item, key.wh, b.BranchID, "VENDOR_BILL", b.ID, b.ID, b.PostingDate, postingAt, share); err != nil {
			return nil, err
		}
		stockAcc, err := resolveStockAccountTx(ctx, tx, key.wh)
		if err != nil {
			return nil, err
		}
		jLines = append(jLines, jLine(stockAcc, b.BranchID, "", share, decimal.Zero, "Ongkir/biaya menambah nilai barang"))
	}
	diff := stockLineNet.Add(absorbed).Sub(grniTotal)
	if diff.IsPositive() {
		jLines = append(jLines, jLine(varianceAcc, b.BranchID, b.VendorID, diff, decimal.Zero, "Selisih harga/3-way match"))
	} else if diff.IsNegative() {
		jLines = append(jLines, jLine(varianceAcc, b.BranchID, b.VendorID, decimal.Zero, diff.Neg(), "Selisih harga/3-way match"))
	}
	withholding := mustDec(b.WithholdingAmount)
	if withholding.IsPositive() {
		var whAcc string
		if err := tx.QueryRow(ctx, `SELECT account_id FROM withholding_tax WHERE id = $1`, deref(b.WithholdingTypeID)).Scan(&whAcc); err != nil {
			return nil, shared.Internal("Gagal membaca akun potongan pajak.", err)
		}
		jLines = append(jLines, jLine(whAcc, b.BranchID, b.VendorID, decimal.Zero, withholding, "Potongan PPh dipungut"))
	}
	amountPayable := mustDec(b.AmountPayable)
	jLines = append(jLines, jLine(payableAcc, b.BranchID, b.VendorID, decimal.Zero, amountPayable, "Utang usaha"))
	if err := accounting.ValidateJournalBalance(jLines); err != nil {
		return nil, shared.Internal("Jurnal tagihan tidak seimbang: "+err.Error(), err)
	}
	number, err := system.NextDocNumberTx(ctx, tx, "VENDOR_BILL", b.BranchID, b.PostingDate)
	if err != nil {
		return nil, err
	}
	entryID, _, err := postJournalTx(ctx, tx, actor, "VB", "VB", b.BranchID, b.PostingDate, "vendor_bill", b.ID, "post", "Tagihan pemasok "+number+" ("+b.VendorBillNo+")", jLines, meta)
	if err != nil {
		return nil, err
	}
	openItems := []accounting.OpenItemInput{{
		Kind: "payable", PartyID: b.VendorID, AccountID: payableAcc, BranchID: b.BranchID,
		SourceType: "vendor_bill", SourceID: b.ID, TargetType: "vendor_bill", TargetID: b.ID,
		Amount: amountPayable, PostingDate: b.PostingDate, DueDate: deref(b.DueDate), JournalEntryID: entryID,
	}}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, openItems); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE vendor_bill SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui tagihan pemasok.", err)
	}
	out, err := s.loadBillTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "vendor_bill_post", "vendor_bill", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		bb, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, bb); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting tagihan.", err)
	}
	return out, nil
}

func (s *Service) SetVendorBillHold(ctx context.Context, actor *auth.Actor, id string, version int, hold bool, reason string, meta system.AuditMeta) (*VendorBill, error) {
	prev, err := s.GetVendorBill(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:post", prev.BranchID); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if hold && reason == "" {
		return nil, shared.BadRequest("Alasan penahanan pembayaran wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := scanBill(tx.QueryRow(ctx, billSelect()+` WHERE b.id = $1 FOR UPDATE OF b`, id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci tagihan.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status == "cancelled" {
		return nil, shared.Conflict("Tagihan sudah dibatalkan.")
	}
	if _, err := tx.Exec(ctx, `UPDATE vendor_bill SET payment_hold = $2, payment_hold_reason = $3, version = version + 1, updated_at = now() WHERE id = $1`, id, hold, strPtr(reason)); err != nil {
		return nil, shared.Internal("Gagal memperbarui penahanan pembayaran.", err)
	}
	out, err := s.loadBillTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	action := "vendor_bill_hold"
	if !hold {
		action = "vendor_bill_unhold"
	}
	if err := writeDocAuditTx(ctx, tx, actor, action, "vendor_bill", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penahanan pembayaran.", err)
	}
	return out, nil
}

func (s *Service) CancelVendorBill(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*VendorBill, error) {
	prev, err := s.GetVendorBill(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:cancel", prev.BranchID); err != nil {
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
	if _, err := tx.Exec(ctx, `SELECT id FROM vendor_bill WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci tagihan.", err)
	}
	b, err := s.loadBillTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci tagihan.", err)
	}
	if b.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if b.Status == "cancelled" {
		return nil, shared.Conflict("Tagihan sudah dibatalkan.")
	}
	if b.Status == "posted" {
		var activeAlloc int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM payment_allocation WHERE bill_id = $1 AND status = 'aktif'`, id).Scan(&activeAlloc); err != nil {
			return nil, shared.Internal("Gagal memeriksa alokasi pembayaran.", err)
		}
		if activeAlloc > 0 {
			return nil, shared.Conflict("Tagihan memiliki alokasi pembayaran aktif; lepas alokasi terlebih dahulu.")
		}
		var adjusted bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM debit_note WHERE bill_id = $1 AND status = 'posted')
				OR COALESCE((SELECT sum(amount) FROM open_item_entry
					WHERE kind = 'payable' AND target_type = 'vendor_bill' AND target_id = $1 AND source_id <> $1), 0) < 0
		`, id).Scan(&adjusted); err != nil {
			return nil, shared.Internal("Gagal memeriksa koreksi tagihan.", err)
		}
		if adjusted {
			return nil, shared.Conflict("Tagihan sudah dikurangi nota koreksi, retur, atau kompensasi; batalkan dokumen tersebut terlebih dahulu.")
		}
		today := shared.TodayDate(shared.DefaultTimezone)
		if _, err := system.RequireOpenPeriodTx(ctx, tx, today); err != nil {
			return nil, err
		}
		// Reverse open item (payable).
		var oiID, oiAmt, payableAcc string
		err := tx.QueryRow(ctx, `
			SELECT id, amount::text, account_id FROM open_item_entry
			WHERE kind = 'payable' AND target_type = 'vendor_bill' AND target_id = $1 AND amount > 0
			ORDER BY created_at LIMIT 1
		`, id).Scan(&oiID, &oiAmt, &payableAcc)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Internal("Gagal membaca open item tagihan.", err)
		}
		if err == nil {
			amt, _ := decimal.NewFromString(oiAmt)
			entryID, _ := entryIDBySourceTx(ctx, tx, "vendor_bill", id, "post")
			if err := accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{{
				Kind: "payable", PartyID: b.VendorID, AccountID: payableAcc, BranchID: b.BranchID,
				SourceType: "vendor_bill_cancel", SourceID: id, TargetType: "vendor_bill", TargetID: id,
				Amount: amt.Neg(), PostingDate: today, DueDate: deref(b.DueDate), JournalEntryID: entryID, ReversesID: oiID,
			}}); err != nil {
				return nil, err
			}
		}
		if err := reverseBySourceTx(ctx, tx, actor, "vendor_bill", id, today, "Pembatalan tagihan "+deref(b.Number), meta); err != nil {
			return nil, err
		}
		// Revert receipt/PO billed quantities.
		for _, l := range b.Lines {
			billed := mustDec(l.BilledBaseQty)
			if l.ReceiptLineID != nil && billed.IsPositive() {
				if _, err := tx.Exec(ctx, `UPDATE goods_receipt_line SET qty_billed = GREATEST(qty_billed - $2::numeric, 0) WHERE id = $1`, *l.ReceiptLineID, shared.FormatQty(billed)); err != nil {
					return nil, shared.Internal("Gagal mengembalikan qty ditagih penerimaan.", err)
				}
			}
			if l.IsService {
				billed = mustDec(l.Qty).Mul(mustDec(l.ConversionFactor))
			}
			if l.POLineID != nil && billed.IsPositive() {
				if _, err := tx.Exec(ctx, `UPDATE purchase_order_line SET qty_billed = GREATEST(qty_billed - $2::numeric, 0) WHERE id = $1`, *l.POLineID, shared.FormatQty(billed)); err != nil {
					return nil, shared.Internal("Gagal mengembalikan qty ditagih PO.", err)
				}
			}
		}
		// Reverse stock value adjustments from charges (if any).
		rows, err := tx.Query(ctx, `
			SELECT item_id, warehouse_id, sum(value_delta)::text FROM stock_ledger
			WHERE source_type = 'VENDOR_BILL' AND source_id = $1 GROUP BY item_id, warehouse_id HAVING sum(value_delta) <> 0
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca penyesuaian nilai tagihan.", err)
		}
		type sw struct{ item, wh, val string }
		var sws []sw
		for rows.Next() {
			var x sw
			if err := rows.Scan(&x.item, &x.wh, &x.val); err != nil {
				rows.Close()
				return nil, shared.Internal("Gagal memindai penyesuaian nilai tagihan.", err)
			}
			sws = append(sws, x)
		}
		rows.Close()
		for _, x := range sws {
			val := mustDec(x.val)
			if val.IsPositive() {
				if err := applyStockValueDeltaTx(ctx, tx, actor, x.item, x.wh, b.BranchID, "VENDOR_BILL_CANCEL", id, id, today, time.Now().UTC(), val.Neg()); err != nil {
					return nil, err
				}
			}
		}
	} else if b.Status != "draft" && b.Status != "pending_approval" && b.Status != "approved" {
		return nil, shared.Conflict("Tagihan tidak dapat dibatalkan pada status saat ini.")
	}
	if err := expirePendingApprovalsTx(ctx, tx, "vendor_bill", id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE vendor_bill SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan tagihan.", err)
	}
	out, err := s.loadBillTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "vendor_bill_cancel", "vendor_bill", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan tagihan.", err)
	}
	return out, nil
}
