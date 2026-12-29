package sales

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// CreditExposure summarizes customer credit utilization (SAL-10, AC-13, AC-43).
type CreditExposure struct {
	CustomerID            string `json:"customerId"`
	CreditLimit           string `json:"creditLimit"`
	AROutstanding         string `json:"arOutstanding"`
	DeliveredNotInvoiced  string `json:"deliveredNotInvoiced"`
	OpenOrdersNotInvoiced string `json:"openOrdersNotInvoiced"`
	UnallocatedAdvances   string `json:"unallocatedAdvances"`
	TotalExposure         string `json:"totalExposure"`
	OverdueCount          int    `json:"overdueCount"`
	OverdueAmount         string `json:"overdueAmount"`
	Available             string `json:"available"`
	Blocked               bool   `json:"blocked"`
	BlockReason           string `json:"blockReason,omitempty"`
}

// SalesLineInput is shared by quotation and sales order line inputs.
type SalesLineInput struct {
	ItemID          string `json:"itemId"`
	WarehouseID     string `json:"warehouseId"`
	UomID           string `json:"uomId"`
	Qty             string `json:"qty"`
	UnitPrice       string `json:"unitPrice"`
	DiscountPercent string `json:"discountPercent"`
	DiscountAmount  string `json:"discountAmount"`
	TaxCodeID       string `json:"taxCodeId"`
	DeliveryDate    string `json:"deliveryDate"`
	Notes           string `json:"notes"`
}

type computedSalesLine struct {
	LineNo           int
	ItemID           string
	WarehouseID      *string
	UomID            string
	ConversionFactor decimal.Decimal
	Qty              decimal.Decimal
	BaseQty          decimal.Decimal
	UnitPrice        decimal.Decimal
	DiscountPercent  decimal.Decimal
	DiscountAmount   decimal.Decimal
	LineSubtotal     decimal.Decimal
	Tax              taxSnapshot
	DeliveryDate     *string
	Notes            *string
}

type computedSalesDoc struct {
	Lines             []computedSalesLine
	Subtotal          decimal.Decimal
	DocDiscountPct    decimal.Decimal
	DocDiscountAmount decimal.Decimal
	DiscountTotal     decimal.Decimal
	TaxTotal          decimal.Decimal
	GrandTotal        decimal.Decimal
	MaxLineDiscount   decimal.Decimal
}

func computeSalesLinesTx(ctx context.Context, tx pgx.Tx, refDate string, docDiscPctStr, docDiscAmtStr string, inputs []SalesLineInput) (*computedSalesDoc, error) {
	if len(inputs) == 0 {
		return nil, shared.BadRequest("Minimal harus ada satu baris barang.")
	}
	res := &computedSalesDoc{}
	grossSum := decimal.Zero
	lineDiscSum := decimal.Zero
	for i, in := range inputs {
		itemID := strings.TrimSpace(in.ItemID)
		uomID := strings.TrimSpace(in.UomID)
		if itemID == "" {
			return nil, shared.BadRequest(fmt.Sprintf("Barang wajib dipilih pada baris %d.", i+1))
		}
		if uomID == "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, itemID).Scan(&uomID)
		}
		qty, err := parseStrictQty(in.Qty, fmt.Sprintf("Jumlah pada baris %d", i+1))
		if err != nil || !qty.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Jumlah pada baris %d harus lebih dari 0.", i+1))
		}
		price, err := decimal.NewFromString(strings.TrimSpace(in.UnitPrice))
		if err != nil || price.IsNegative() {
			return nil, shared.BadRequest(fmt.Sprintf("Harga satuan pada baris %d harus berupa angka desimal >= 0.", i+1))
		}
		factor, err := resolveUomFactorTx(ctx, tx, itemID, uomID)
		if err != nil {
			return nil, err
		}
		baseQty := qty.Mul(factor).Round(6)

		gross := shared.RoundMoney(qty.Mul(price))
		discPct := decimal.Zero
		if strings.TrimSpace(in.DiscountPercent) != "" {
			discPct, err = decimal.NewFromString(strings.TrimSpace(in.DiscountPercent))
			if err != nil || discPct.IsNegative() || discPct.GreaterThan(decimal.NewFromInt(100)) {
				return nil, shared.BadRequest(fmt.Sprintf("Persen diskon pada baris %d harus antara 0 dan 100.", i+1))
			}
		}
		discAmt := decimal.Zero
		if strings.TrimSpace(in.DiscountAmount) != "" {
			discAmt, err = shared.ParseMoney(in.DiscountAmount)
			if err != nil || discAmt.IsNegative() {
				return nil, shared.BadRequest(fmt.Sprintf("Nominal diskon pada baris %d harus >= 0.", i+1))
			}
		}
		// Persen menentukan nominal; nominal kiriman hanya dipakai bila persen nol.
		if discPct.IsPositive() {
			discAmt = shared.RoundMoney(gross.Mul(discPct).Div(decimal.NewFromInt(100)))
		}
		if discAmt.GreaterThan(gross) {
			return nil, shared.BadRequest(fmt.Sprintf("Diskon baris %d melebihi subtotal baris.", i+1))
		}
		effectivePct := discPct
		if gross.IsPositive() && discAmt.IsPositive() && effectivePct.IsZero() {
			effectivePct = discAmt.Mul(decimal.NewFromInt(100)).DivRound(gross, 4)
		}
		if effectivePct.GreaterThan(res.MaxLineDiscount) {
			res.MaxLineDiscount = effectivePct
		}
		lineNet := gross.Sub(discAmt)
		var delivDate *string
		if d := strings.TrimSpace(in.DeliveryDate); d != "" {
			if !validDate(d) {
				return nil, shared.BadRequest(fmt.Sprintf("Format tanggal kirim pada baris %d harus YYYY-MM-DD.", i+1))
			}
			delivDate = &d
		}
		res.Lines = append(res.Lines, computedSalesLine{
			LineNo:           i + 1,
			ItemID:           itemID,
			WarehouseID:      strPtr(in.WarehouseID),
			UomID:            uomID,
			ConversionFactor: factor,
			Qty:              qty,
			BaseQty:          baseQty,
			UnitPrice:        price,
			DiscountPercent:  discPct,
			DiscountAmount:   discAmt,
			LineSubtotal:     lineNet,
			DeliveryDate:     delivDate,
			Notes:            strPtr(in.Notes),
		})
		grossSum = grossSum.Add(gross)
		lineDiscSum = lineDiscSum.Add(discAmt)
	}

	netAfterLines := grossSum.Sub(lineDiscSum)
	docDiscPct := decimal.Zero
	if strings.TrimSpace(docDiscPctStr) != "" {
		d, err := decimal.NewFromString(strings.TrimSpace(docDiscPctStr))
		if err != nil || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) {
			return nil, shared.BadRequest("Persen diskon dokumen harus antara 0 dan 100.")
		}
		docDiscPct = d
	}
	docDiscAmt := decimal.Zero
	if strings.TrimSpace(docDiscAmtStr) != "" {
		d, err := shared.ParseMoney(docDiscAmtStr)
		if err != nil || d.IsNegative() {
			return nil, shared.BadRequest("Nominal diskon dokumen harus >= 0.")
		}
		docDiscAmt = d
	}
	if docDiscPct.IsPositive() {
		docDiscAmt = shared.RoundMoney(netAfterLines.Mul(docDiscPct).Div(decimal.NewFromInt(100)))
	}
	if docDiscAmt.GreaterThan(netAfterLines) {
		return nil, shared.BadRequest("Diskon dokumen melebihi total setelah diskon baris.")
	}

	// Allocate doc discount proportionally for tax calculation, adjusting last line for rounding.
	taxSum := decimal.Zero
	grandSum := decimal.Zero
	allocatedDocDisc := decimal.Zero
	for i := range res.Lines {
		ln := &res.Lines[i]
		share := decimal.Zero
		if docDiscAmt.IsPositive() && netAfterLines.IsPositive() {
			if i == len(res.Lines)-1 {
				share = docDiscAmt.Sub(allocatedDocDisc)
			} else {
				share = shared.RoundMoney(docDiscAmt.Mul(ln.LineSubtotal).Div(netAfterLines))
			}
			allocatedDocDisc = allocatedDocDisc.Add(share)
		}
		taxableNet := ln.LineSubtotal.Sub(share)
		snap, err := computeLineTaxTx(ctx, tx, strings.TrimSpace(inputs[i].TaxCodeID), refDate, taxableNet)
		if err != nil {
			return nil, err
		}
		ln.Tax = snap
		taxSum = taxSum.Add(snap.TaxAmount)
		grandSum = grandSum.Add(snap.LineTotal)
	}

	res.Subtotal = shared.RoundMoney(grossSum)
	res.DocDiscountPct = docDiscPct
	res.DocDiscountAmount = shared.RoundMoney(docDiscAmt)
	res.DiscountTotal = shared.RoundMoney(lineDiscSum.Add(docDiscAmt))
	res.TaxTotal = shared.RoundMoney(taxSum)
	res.GrandTotal = shared.RoundMoney(grandSum)
	return res, nil
}

// =========================================================================
// Credit Exposure (SAL-10, AC-13, AC-43)
// =========================================================================

func computeCreditExposureTx(ctx context.Context, tx pgx.Tx, customerID, excludeOrderID, branchID string, addAmount decimal.Decimal) (*CreditExposure, error) {
	return computeCreditExposureScopedTx(ctx, tx, customerID, excludeOrderID, branchID, nil, addAmount)
}

func computeCreditExposureScopedTx(ctx context.Context, tx pgx.Tx, customerID, excludeOrderID, branchID string, allowedBranches []string, addAmount decimal.Decimal) (*CreditExposure, error) {
	var partyLimitStr, groupLimitStr string
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(p.credit_limit, 0)::text, COALESCE(pg.default_credit_limit, 0)::text
		FROM party p
		LEFT JOIN party_group pg ON pg.id = p.group_id
		WHERE p.id = $1
	`, customerID).Scan(&partyLimitStr, &groupLimitStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Pelanggan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca plafon kredit pelanggan.", err)
	}

	cs, err := loadCustomerSettingTx(ctx, tx, customerID)
	if err != nil {
		return nil, err
	}
	ss, err := loadSalesSettingTx(ctx, tx)
	if err != nil {
		return nil, err
	}

	creditLimit := decimal.Zero
	if cs.CreditLimitOverride != nil && mustDec(*cs.CreditLimitOverride).IsPositive() {
		creditLimit = mustDec(*cs.CreditLimitOverride)
	} else if mustDec(partyLimitStr).IsPositive() {
		creditLimit = mustDec(partyLimitStr)
	} else if mustDec(groupLimitStr).IsPositive() {
		creditLimit = mustDec(groupLimitStr)
	} else {
		creditLimit = mustDec(ss.DefaultCreditLimit)
	}

	overdueBlockDays := ss.OverdueDaysBlock
	if cs.OverdueDaysBlock != nil {
		overdueBlockDays = *cs.OverdueDaysBlock
	}

	// 1. AR outstanding from open_item_entry (kind='receivable')
	arArgs := []any{customerID}
	arCond := "party_id = $1 AND kind = 'receivable'"
	if strings.TrimSpace(branchID) != "" {
		arArgs = append(arArgs, branchID)
		arCond += " AND branch_id = $2"
	} else if allowedBranches != nil {
		arArgs = append(arArgs, allowedBranches)
		arCond += " AND branch_id = ANY($2::text[])"
	}
	var arStr string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(amount), 0)::text FROM open_item_entry WHERE `+arCond, arArgs...).Scan(&arStr); err != nil {
		return nil, shared.Internal("Gagal menghitung piutang berjalan.", err)
	}
	arOutstanding := mustDec(arStr)
	if arOutstanding.IsNegative() {
		arOutstanding = decimal.Zero
	}

	// 2. Delivered not invoiced (posted delivery_note_line)
	dniArgs := []any{customerID}
	dniCond := "dn.customer_id = $1 AND dn.status = 'posted'"
	if strings.TrimSpace(branchID) != "" {
		dniArgs = append(dniArgs, branchID)
		dniCond += " AND dn.branch_id = $2"
	} else if allowedBranches != nil {
		dniArgs = append(dniArgs, allowedBranches)
		dniCond += " AND dn.branch_id = ANY($2::text[])"
	}
	var dniStr string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(
			GREATEST(dnl.base_qty - dnl.qty_invoiced_base - dnl.qty_returned_base, 0) *
			CASE
				WHEN sol.id IS NOT NULL AND sol.base_qty > 0 THEN sol.line_total / sol.base_qty
				ELSE dnl.unit_cost_out
			END
		), 0)::text
		FROM delivery_note_line dnl
		JOIN delivery_note dn ON dn.id = dnl.delivery_note_id
		LEFT JOIN sales_order_line sol ON sol.id = dnl.sales_order_line_id
		WHERE `+dniCond, dniArgs...).Scan(&dniStr); err != nil {
		return nil, shared.Internal("Gagal menghitung barang terkirim belum difakturkan.", err)
	}
	deliveredNotInvoiced := shared.RoundMoney(mustDec(dniStr))

	// 3. Open orders not delivered / short-closed (posted sales_order_line)
	ooArgs := []any{customerID}
	ooCond := "so.customer_id = $1 AND so.status = 'posted' AND so.is_short_closed = false"
	if strings.TrimSpace(excludeOrderID) != "" {
		ooArgs = append(ooArgs, excludeOrderID)
		ooCond += fmt.Sprintf(" AND so.id <> $%d", len(ooArgs))
	}
	if strings.TrimSpace(branchID) != "" {
		ooArgs = append(ooArgs, branchID)
		ooCond += fmt.Sprintf(" AND so.branch_id = $%d", len(ooArgs))
	} else if allowedBranches != nil {
		ooArgs = append(ooArgs, allowedBranches)
		ooCond += fmt.Sprintf(" AND so.branch_id = ANY($%d::text[])", len(ooArgs))
	}
	var ooStr string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(
			GREATEST(sol.base_qty - sol.qty_delivered_base - sol.qty_short_closed_base, 0) *
			CASE WHEN sol.base_qty > 0 THEN sol.line_total / sol.base_qty ELSE 0 END
		), 0)::text
		FROM sales_order_line sol
		JOIN sales_order so ON so.id = sol.sales_order_id
		WHERE `+ooCond, ooArgs...).Scan(&ooStr); err != nil {
		return nil, shared.Internal("Gagal menghitung pesanan terbuka.", err)
	}
	openOrdersNotInvoiced := shared.RoundMoney(mustDec(ooStr))

	// 4. Unallocated advances (customer receipts + credit notes)
	advArgs := []any{customerID}
	advBranchCond := ""
	cnBranchCond := ""
	if strings.TrimSpace(branchID) != "" {
		advArgs = append(advArgs, branchID)
		advBranchCond = " AND cr.branch_id = $2"
		cnBranchCond = " AND cn.branch_id = $2"
	} else if allowedBranches != nil {
		advArgs = append(advArgs, allowedBranches)
		advBranchCond = " AND cr.branch_id = ANY($2::text[])"
		cnBranchCond = " AND cn.branch_id = ANY($2::text[])"
	}
	var unallocRcptStr, unallocCNStr string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(GREATEST(cr.amount - COALESCE(a.used, 0), 0)), 0)::text
		FROM customer_receipt cr
		LEFT JOIN (
			SELECT receipt_id, SUM(amount) AS used
			FROM customer_receipt_allocation WHERE status = 'aktif'
			GROUP BY receipt_id
		) a ON a.receipt_id = cr.id
		WHERE cr.customer_id = $1 AND cr.status = 'posted'`+advBranchCond, advArgs...).Scan(&unallocRcptStr); err != nil {
		return nil, shared.Internal("Gagal menghitung uang muka pelanggan.", err)
	}
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(GREATEST(cn.grand_total - cn.refunded_amount - COALESCE(a.used, 0), 0)), 0)::text
		FROM credit_note cn
		LEFT JOIN (
			SELECT credit_note_id, SUM(amount) AS used
			FROM credit_note_allocation WHERE status = 'aktif'
			GROUP BY credit_note_id
		) a ON a.credit_note_id = cn.id
		WHERE cn.customer_id = $1 AND cn.status = 'posted' AND cn.direction = 'credit'`+cnBranchCond, advArgs...).Scan(&unallocCNStr); err != nil {
		return nil, shared.Internal("Gagal menghitung nota kredit terbuka.", err)
	}
	unallocatedAdvances := shared.RoundMoney(mustDec(unallocRcptStr).Add(mustDec(unallocCNStr)))

	// 5. Overdue invoices
	odArgs := []any{customerID}
	odCond := "si.customer_id = $1 AND si.status = 'posted' AND si.due_date IS NOT NULL AND si.due_date < " + shared.TodaySQL
	if strings.TrimSpace(branchID) != "" {
		odArgs = append(odArgs, branchID)
		odCond += " AND si.branch_id = $2"
	} else if allowedBranches != nil {
		odArgs = append(odArgs, allowedBranches)
		odCond += " AND si.branch_id = ANY($2::text[])"
	}
	var overdueCount int
	var overdueAmtStr string
	var maxOverdueDays int
	if err := tx.QueryRow(ctx, `
		WITH inv_out AS (
			SELECT si.id,
			       si.due_date,
			       GREATEST(si.amount_receivable - COALESCE(ra.used, 0) - COALESCE(ca.used, 0), 0) AS outstanding
			FROM sales_invoice si
			LEFT JOIN (
				SELECT invoice_id, SUM(amount) AS used
				FROM customer_receipt_allocation WHERE status = 'aktif'
				GROUP BY invoice_id
			) ra ON ra.invoice_id = si.id
			LEFT JOIN (
				SELECT invoice_id, SUM(amount) AS used
				FROM credit_note_allocation WHERE status = 'aktif'
				GROUP BY invoice_id
			) ca ON ca.invoice_id = si.id
			WHERE `+odCond+`
		)
		SELECT count(*) FILTER (WHERE outstanding > 0),
		       COALESCE(SUM(outstanding) FILTER (WHERE outstanding > 0), 0)::text,
		       COALESCE(MAX((`+shared.TodaySQL+` - due_date)) FILTER (WHERE outstanding > 0), 0)
		FROM inv_out
	`, odArgs...).Scan(&overdueCount, &overdueAmtStr, &maxOverdueDays); err != nil {
		return nil, shared.Internal("Gagal menghitung faktur jatuh tempo.", err)
	}
	overdueAmount := shared.RoundMoney(mustDec(overdueAmtStr))

	totalExposure := shared.RoundMoney(arOutstanding.Add(deliveredNotInvoiced).Add(openOrdersNotInvoiced).Sub(unallocatedAdvances))
	if totalExposure.IsNegative() {
		totalExposure = decimal.Zero
	}

	available := decimal.Zero
	if creditLimit.IsPositive() {
		available = creditLimit.Sub(totalExposure)
	}

	blocked := false
	reasons := []string{}
	if cs.Frozen {
		blocked = true
		r := "Pelanggan sedang dibekukan."
		if cs.FrozenReason != nil && *cs.FrozenReason != "" {
			r += " Alasan: " + *cs.FrozenReason
		}
		reasons = append(reasons, r)
	}
	if creditLimit.IsPositive() && totalExposure.Add(addAmount).GreaterThan(creditLimit) {
		blocked = true
		reasons = append(reasons, fmt.Sprintf("Eksposur kredit (%s) melebihi plafon (%s).", moneyStr(totalExposure.Add(addAmount)), moneyStr(creditLimit)))
	}
	if overdueBlockDays > 0 && maxOverdueDays > overdueBlockDays {
		blocked = true
		reasons = append(reasons, fmt.Sprintf("Terdapat faktur jatuh tempo %d hari (batas blokir %d hari).", maxOverdueDays, overdueBlockDays))
	}

	return &CreditExposure{
		CustomerID:            customerID,
		CreditLimit:           moneyStr(creditLimit),
		AROutstanding:         moneyStr(arOutstanding),
		DeliveredNotInvoiced:  moneyStr(deliveredNotInvoiced),
		OpenOrdersNotInvoiced: moneyStr(openOrdersNotInvoiced),
		UnallocatedAdvances:   moneyStr(unallocatedAdvances),
		TotalExposure:         moneyStr(totalExposure),
		OverdueCount:          overdueCount,
		OverdueAmount:         moneyStr(overdueAmount),
		Available:             moneyStr(available),
		Blocked:               blocked,
		BlockReason:           strings.Join(reasons, " "),
	}, nil
}

func requireSalesOrderOwner(actor *auth.Actor, branchID string, ownerID *string) error {
	if ptrStr(ownerID) != actor.ID && (isOwnerScoped(actor) || !slices.Contains(actor.OtherOwnerBranchIDs("sales_orders:view"), branchID)) {
		return shared.Forbidden("Anda hanya dapat mengakses data milik sendiri.")
	}
	return nil
}

// GetCreditExposure returns customer credit exposure details.
func (s *Service) GetCreditExposure(ctx context.Context, actor *auth.Actor, customerID, excludeOrderID, branchID string) (*CreditExposure, error) {
	perms := []string{"sales_orders:view", "contacts:view"}
	if err := auth.AuthorizeAny(actor, perms, branchID); err != nil {
		return nil, err
	}
	var allowedBranches []string
	if !actor.HasPermission("contacts:view") {
		if branchID != "" {
			if actor.RequiresOwnerScope("sales_orders:view") && !slices.Contains(actor.OtherOwnerBranchIDs("sales_orders:view"), branchID) {
				return nil, shared.Forbidden("Anda hanya dapat mengakses data milik sendiri.")
			}
		} else {
			if actor.RequiresOwnerScope("sales_orders:view") {
				return nil, shared.Forbidden("Anda hanya dapat mengakses data milik sendiri.")
			}
			allowedBranches = actor.AllowedBranchIDs("sales_orders:view")
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	return computeCreditExposureScopedTx(ctx, tx, customerID, excludeOrderID, branchID, allowedBranches, decimal.Zero)
}

func canOverrideSalesControls(actor *auth.Actor) bool {
	if actor == nil {
		return false
	}
	if actor.HasPermission("sales_orders:approve") {
		return true
	}
	for _, r := range actor.Roles {
		if r.Code == "pemilik" || r.Code == "manajer_penjualan" || r.Code == "admin_sistem" {
			return true
		}
	}
	return false
}

func actorMaxDiscountLimit(actor *auth.Actor, ss *SalesSetting) (decimal.Decimal, bool) {
	if actor == nil || ss == nil || len(ss.RoleDiscountLimits) == 0 {
		return decimal.Zero, false
	}
	found := false
	maxLimit := decimal.Zero
	for _, r := range actor.Roles {
		if raw, ok := ss.RoleDiscountLimits[r.Code]; ok {
			d := mustDec(raw)
			if !found || d.GreaterThan(maxLimit) {
				maxLimit = d
				found = true
			}
		}
	}
	return maxLimit, found
}

// =========================================================================
// Quotations (SAL-01)
// =========================================================================

// Quotation represents a sales quotation header.
type Quotation struct {
	ID                 string          `json:"id"`
	DocNumber          *string         `json:"docNumber,omitempty"`
	BranchID           string          `json:"branchId"`
	BranchName         string          `json:"branchName,omitempty"`
	CustomerID         string          `json:"customerId"`
	CustomerName       string          `json:"customerName,omitempty"`
	DocDate            string          `json:"docDate"`
	ValidUntil         *string         `json:"validUntil,omitempty"`
	Outcome            string          `json:"outcome"`
	LossReason         *string         `json:"lossReason,omitempty"`
	RevisionNo         int             `json:"revisionNo"`
	RevisedFromID      *string         `json:"revisedFromId,omitempty"`
	ConvertedOrderID   *string         `json:"convertedOrderId,omitempty"`
	BillingAddressID   *string         `json:"billingAddressId,omitempty"`
	ShippingAddressID  *string         `json:"shippingAddressId,omitempty"`
	SalespersonID      *string         `json:"salespersonId,omitempty"`
	SalespersonName    *string         `json:"salespersonName,omitempty"`
	OwnerID            *string         `json:"ownerId,omitempty"`
	PaymentTermID      *string         `json:"paymentTermId,omitempty"`
	PriceListID        *string         `json:"priceListId,omitempty"`
	TermsTemplateID    *string         `json:"termsTemplateId,omitempty"`
	TermsSnapshot      *string         `json:"termsSnapshot,omitempty"`
	Currency           string          `json:"currency"`
	Subtotal           string          `json:"subtotal"`
	DocDiscountPercent string          `json:"docDiscountPercent"`
	DocDiscountAmount  string          `json:"docDiscountAmount"`
	DiscountTotal      string          `json:"discountTotal"`
	TaxTotal           string          `json:"taxTotal"`
	GrandTotal         string          `json:"grandTotal"`
	Status             string          `json:"status"`
	Version            int             `json:"version"`
	PrintCount         int             `json:"printCount"`
	Notes              *string         `json:"notes,omitempty"`
	CancelReason       *string         `json:"cancelReason,omitempty"`
	CreatedBy          string          `json:"createdBy"`
	PostedBy           *string         `json:"postedBy,omitempty"`
	PostedAt           *time.Time      `json:"postedAt,omitempty"`
	CancelledBy        *string         `json:"cancelledBy,omitempty"`
	CancelledAt        *time.Time      `json:"cancelledAt,omitempty"`
	CreatedAt          time.Time       `json:"createdAt"`
	UpdatedAt          time.Time       `json:"updatedAt"`
	Lines              []QuotationLine `json:"lines,omitempty"`
}

// QuotationLine represents a single line on a quotation.
type QuotationLine struct {
	ID               string  `json:"id"`
	QuotationID      string  `json:"quotationId"`
	LineNo           int     `json:"lineNo"`
	ItemID           string  `json:"itemId"`
	ItemSKU          string  `json:"itemSku,omitempty"`
	ItemName         string  `json:"itemName,omitempty"`
	WarehouseID      *string `json:"warehouseId,omitempty"`
	UomID            string  `json:"uomId"`
	UomCode          string  `json:"uomCode,omitempty"`
	ConversionFactor string  `json:"conversionFactor"`
	Qty              string  `json:"qty"`
	BaseQty          string  `json:"baseQty"`
	UnitPrice        string  `json:"unitPrice"`
	DiscountPercent  string  `json:"discountPercent"`
	DiscountAmount   string  `json:"discountAmount"`
	LineSubtotal     string  `json:"lineSubtotal"`
	TaxCodeID        *string `json:"taxCodeId,omitempty"`
	TaxRatePercent   string  `json:"taxRatePercent"`
	TaxBase          string  `json:"taxBase"`
	TaxAmount        string  `json:"taxAmount"`
	LineTotal        string  `json:"lineTotal"`
	DeliveryDate     *string `json:"deliveryDate,omitempty"`
	Notes            *string `json:"notes,omitempty"`
}

// QuotationInput creates or updates a quotation.
type QuotationInput struct {
	BranchID           string           `json:"branchId"`
	CustomerID         string           `json:"customerId"`
	DocDate            string           `json:"docDate"`
	ValidUntil         string           `json:"validUntil"`
	BillingAddressID   string           `json:"billingAddressId"`
	ShippingAddressID  string           `json:"shippingAddressId"`
	SalespersonID      string           `json:"salespersonId"`
	PaymentTermID      string           `json:"paymentTermId"`
	PriceListID        string           `json:"priceListId"`
	TermsTemplateID    string           `json:"termsTemplateId"`
	DocDiscountPercent string           `json:"docDiscountPercent"`
	DocDiscountAmount  string           `json:"docDiscountAmount"`
	Notes              string           `json:"notes"`
	Version            int              `json:"version"`
	Lines              []SalesLineInput `json:"lines"`
}

// QuotationFilter filters ListQuotations.
type QuotationFilter struct {
	BranchID   string
	CustomerID string
	Status     string
	Outcome    string
	Search     string
	From       string
	To         string
	Limit      int
	Offset     int
}

// QuotationOutcomeInput updates quotation outcome (menang|kalah|kedaluwarsa).
type QuotationOutcomeInput struct {
	Version int    `json:"version"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
}

func loadQuotationTx(ctx context.Context, tx pgx.Tx, id string) (*Quotation, error) {
	var q Quotation
	var sub, dPct, dAmt, dTot, tTot, gTot string
	err := tx.QueryRow(ctx, `
		SELECT q.id, q.doc_number, q.branch_id, b.name, q.customer_id, p.name,
		       q.doc_date::text, q.valid_until::text, q.outcome, q.loss_reason,
		       q.revision_no, q.revised_from_id, q.converted_order_id,
		       q.billing_address_id, q.shipping_address_id,
		       q.salesperson_id, u.name, q.owner_id,
		       q.payment_term_id, q.price_list_id, q.terms_template_id, q.terms_snapshot,
		       q.currency, q.subtotal::text, q.doc_discount_percent::text, q.doc_discount_amount::text,
		       q.discount_total::text, q.tax_total::text, q.grand_total::text,
		       q.status, q.version, q.print_count, q.notes, q.cancel_reason,
		       q.created_by, q.posted_by, q.posted_at, q.cancelled_by, q.cancelled_at,
		       q.created_at, q.updated_at
		FROM quotation q
		JOIN branch b ON b.id = q.branch_id
		JOIN party p ON p.id = q.customer_id
		LEFT JOIN app_user u ON u.id = q.salesperson_id
		WHERE q.id = $1
	`, id).Scan(
		&q.ID, &q.DocNumber, &q.BranchID, &q.BranchName, &q.CustomerID, &q.CustomerName,
		&q.DocDate, &q.ValidUntil, &q.Outcome, &q.LossReason,
		&q.RevisionNo, &q.RevisedFromID, &q.ConvertedOrderID,
		&q.BillingAddressID, &q.ShippingAddressID,
		&q.SalespersonID, &q.SalespersonName, &q.OwnerID,
		&q.PaymentTermID, &q.PriceListID, &q.TermsTemplateID, &q.TermsSnapshot,
		&q.Currency, &sub, &dPct, &dAmt, &dTot, &tTot, &gTot,
		&q.Status, &q.Version, &q.PrintCount, &q.Notes, &q.CancelReason,
		&q.CreatedBy, &q.PostedBy, &q.PostedAt, &q.CancelledBy, &q.CancelledAt,
		&q.CreatedAt, &q.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penawaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca penawaran.", err)
	}
	q.Subtotal = moneyStr(mustDec(sub))
	q.DocDiscountPercent = mustDec(dPct).StringFixed(4)
	q.DocDiscountAmount = moneyStr(mustDec(dAmt))
	q.DiscountTotal = moneyStr(mustDec(dTot))
	q.TaxTotal = moneyStr(mustDec(tTot))
	q.GrandTotal = moneyStr(mustDec(gTot))

	rows, err := tx.Query(ctx, `
		SELECT ql.id, ql.quotation_id, ql.line_no, ql.item_id, i.sku, i.name,
		       ql.warehouse_id, ql.uom_id, u.code, ql.conversion_factor::text,
		       ql.qty::text, ql.base_qty::text, ql.unit_price::text,
		       ql.discount_percent::text, ql.discount_amount::text, ql.line_subtotal::text,
		       ql.tax_code_id, ql.tax_rate_percent::text, ql.tax_base::text,
		       ql.tax_amount::text, ql.line_total::text, ql.delivery_date::text, ql.notes
		FROM quotation_line ql
		JOIN item i ON i.id = ql.item_id
		JOIN uom u ON u.id = ql.uom_id
		WHERE ql.quotation_id = $1
		ORDER BY ql.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris penawaran.", err)
	}
	defer rows.Close()

	q.Lines = []QuotationLine{}
	for rows.Next() {
		var ln QuotationLine
		var cf, qStr, bq, up, dp, da, ls, trp, tb, ta, lt string
		if err := rows.Scan(
			&ln.ID, &ln.QuotationID, &ln.LineNo, &ln.ItemID, &ln.ItemSKU, &ln.ItemName,
			&ln.WarehouseID, &ln.UomID, &ln.UomCode, &cf, &qStr, &bq, &up,
			&dp, &da, &ls, &ln.TaxCodeID, &trp, &tb, &ta, &lt, &ln.DeliveryDate, &ln.Notes,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris penawaran.", err)
		}
		ln.ConversionFactor = cf
		ln.Qty = qtyStr(mustDec(qStr))
		ln.BaseQty = qtyStr(mustDec(bq))
		ln.UnitPrice = mustDec(up).StringFixed(6)
		ln.DiscountPercent = mustDec(dp).StringFixed(4)
		ln.DiscountAmount = moneyStr(mustDec(da))
		ln.LineSubtotal = moneyStr(mustDec(ls))
		ln.TaxRatePercent = mustDec(trp).StringFixed(4)
		ln.TaxBase = moneyStr(mustDec(tb))
		ln.TaxAmount = moneyStr(mustDec(ta))
		ln.LineTotal = moneyStr(mustDec(lt))
		q.Lines = append(q.Lines, ln)
	}
	return &q, nil
}

// ListQuotations returns paginated quotations respecting branch and owner scope.
func (s *Service) ListQuotations(ctx context.Context, actor *auth.Actor, f QuotationFilter) ([]Quotation, int, error) {
	if err := requirePerm(actor, "sales_orders", "view"); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := []string{"1=1"}
	args := []any{}
	add := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if f.BranchID != "" {
		if err := requireBranchFor(actor, "sales_orders:view", f.BranchID); err != nil {
			return nil, 0, err
		}
		where = append(where, "q.branch_id = "+add(f.BranchID))
	} else if len(actor.AllowedBranchIDs("sales_orders:view")) > 0 {
		where = append(where, "q.branch_id = ANY("+add(actor.AllowedBranchIDs("sales_orders:view"))+")")
	} else {
		where = append(where, "1=0")
	}
	if isOwnerScoped(actor) {
		where = append(where, "q.owner_id = "+add(actor.ID))
	} else if actor.RequiresOwnerScope("sales_orders:view") {
		where = append(where, "(q.owner_id = "+add(actor.ID)+" OR q.branch_id = ANY("+add(actor.OtherOwnerBranchIDs("sales_orders:view"))+"))")
	}
	if f.CustomerID != "" {
		where = append(where, "q.customer_id = "+add(f.CustomerID))
	}
	if f.Status != "" {
		where = append(where, "q.status = "+add(f.Status))
	}
	if f.Outcome != "" {
		where = append(where, "q.outcome = "+add(f.Outcome))
	}
	if f.From != "" {
		where = append(where, "q.doc_date >= "+add(f.From)+"::date")
	}
	if f.To != "" {
		where = append(where, "q.doc_date <= "+add(f.To)+"::date")
	}
	if sr := strings.TrimSpace(f.Search); sr != "" {
		ph := add("%" + sr + "%")
		where = append(where, "(COALESCE(q.doc_number, '') ILIKE "+ph+" OR p.name ILIKE "+ph+")")
	}
	cond := strings.Join(where, " AND ")

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM quotation q JOIN party p ON p.id = q.customer_id WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung penawaran.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT q.id, q.doc_number, q.branch_id, b.name, q.customer_id, p.name,
		       q.doc_date::text, q.valid_until::text, q.outcome, q.loss_reason,
		       q.revision_no, q.converted_order_id, q.currency,
		       q.subtotal::text, q.discount_total::text, q.tax_total::text, q.grand_total::text,
		       q.status, q.version, q.owner_id, q.created_by, q.created_at, q.updated_at
		FROM quotation q
		JOIN branch b ON b.id = q.branch_id
		JOIN party p ON p.id = q.customer_id
		WHERE `+cond+`
		ORDER BY q.doc_date DESC, q.created_at DESC
		LIMIT `+fmt.Sprintf("$%d", len(args)-1)+` OFFSET `+fmt.Sprintf("$%d", len(args)), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar penawaran.", err)
	}
	defer rows.Close()

	list := []Quotation{}
	for rows.Next() {
		var q Quotation
		var sub, dTot, tTot, gTot string
		if err := rows.Scan(
			&q.ID, &q.DocNumber, &q.BranchID, &q.BranchName, &q.CustomerID, &q.CustomerName,
			&q.DocDate, &q.ValidUntil, &q.Outcome, &q.LossReason,
			&q.RevisionNo, &q.ConvertedOrderID, &q.Currency,
			&sub, &dTot, &tTot, &gTot,
			&q.Status, &q.Version, &q.OwnerID, &q.CreatedBy, &q.CreatedAt, &q.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai penawaran.", err)
		}
		q.Subtotal = moneyStr(mustDec(sub))
		q.DiscountTotal = moneyStr(mustDec(dTot))
		q.TaxTotal = moneyStr(mustDec(tTot))
		q.GrandTotal = moneyStr(mustDec(gTot))
		list = append(list, q)
	}
	return list, total, nil
}

// GetQuotation returns a single quotation with its lines.
func (s *Service) GetQuotation(ctx context.Context, actor *auth.Actor, id string) (*Quotation, error) {
	if err := requirePerm(actor, "sales_orders", "view"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	q, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", q.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, q.BranchID, q.OwnerID); err != nil {
		return nil, err
	}
	if ptrStr(q.OwnerID) != actor.ID && (isOwnerScoped(actor) || !slices.Contains(actor.OtherOwnerBranchIDs("sales_orders:view"), q.BranchID)) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke penawaran ini.")
	}
	return q, nil
}

// CreateQuotation creates a new draft quotation.
func (s *Service) CreateQuotation(ctx context.Context, actor *auth.Actor, in QuotationInput, meta system.AuditMeta) (*Quotation, error) {
	if err := requirePerm(actor, "sales_orders", "create"); err != nil {
		return nil, err
	}
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.CustomerID) == "" {
		return nil, shared.BadRequest("Pelanggan wajib dipilih.")
	}
	docDate := defaultDate(in.DocDate)
	if !validDate(docDate) {
		return nil, shared.BadRequest("Format tanggal dokumen harus YYYY-MM-DD.")
	}
	var validUntil *string
	if v := strings.TrimSpace(in.ValidUntil); v != "" {
		if !validDate(v) {
			return nil, shared.BadRequest("Format tanggal berlaku sampai harus YYYY-MM-DD.")
		}
		if v < docDate {
			return nil, shared.BadRequest("Tanggal berlaku sampai tidak boleh lebih awal dari tanggal dokumen.")
		}
		validUntil = &v
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	if err := requireCustomerOwnerIfScopedTx(ctx, tx, actor, in.CustomerID); err != nil {
		return nil, err
	}
	for _, ln := range in.Lines {
		if err := requireWarehouseInBranchTx(ctx, tx, ln.WarehouseID, in.BranchID); err != nil {
			return nil, err
		}
	}
	comp, err := computeSalesLinesTx(ctx, tx, docDate, in.DocDiscountPercent, in.DocDiscountAmount, in.Lines)
	if err != nil {
		return nil, err
	}
	termsSnap, err := loadTermsSnapshotTx(ctx, tx, in.TermsTemplateID)
	if err != nil {
		return nil, err
	}

	salespersonID := strings.TrimSpace(in.SalespersonID)
	if salespersonID == "" {
		salespersonID = actor.ID
	}
	id := shared.NewID("quo")
	if _, err := tx.Exec(ctx, `
		INSERT INTO quotation (
			id, branch_id, customer_id, doc_date, valid_until,
			billing_address_id, shipping_address_id, salesperson_id, owner_id,
			payment_term_id, price_list_id, terms_template_id, terms_snapshot,
			subtotal, doc_discount_percent, doc_discount_amount, discount_total,
			tax_total, grand_total, notes, created_by
		) VALUES (
			$1, $2, $3, $4::date, $5::date,
			$6, $7, $8, $9,
			$10, $11, $12, $13,
			$14::numeric, $15::numeric, $16::numeric, $17::numeric,
			$18::numeric, $19::numeric, $20, $21
		)
	`, id, in.BranchID, in.CustomerID, docDate, validUntil,
		strPtr(in.BillingAddressID), strPtr(in.ShippingAddressID), strPtr(salespersonID), actor.ID,
		strPtr(in.PaymentTermID), strPtr(in.PriceListID), strPtr(in.TermsTemplateID), strPtr(termsSnap),
		moneyStr(comp.Subtotal), comp.DocDiscountPct.StringFixed(4), moneyStr(comp.DocDiscountAmount), moneyStr(comp.DiscountTotal),
		moneyStr(comp.TaxTotal), moneyStr(comp.GrandTotal), strPtr(in.Notes), actor.ID); err != nil {
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Data referensi (cabang/pelanggan/termin/alamat) tidak valid.")
		}
		return nil, shared.Internal("Gagal membuat penawaran.", err)
	}
	for _, ln := range comp.Lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO quotation_line (
				id, quotation_id, line_no, item_id, warehouse_id, uom_id,
				conversion_factor, qty, base_qty, unit_price,
				discount_percent, discount_amount, line_subtotal,
				tax_code_id, tax_rate_id, tax_rate_percent, tax_dpp_numerator, tax_dpp_denominator,
				tax_price_inclusive, tax_base, tax_amount, line_total, delivery_date, notes
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7::numeric, $8::numeric, $9::numeric, $10::numeric,
				$11::numeric, $12::numeric, $13::numeric,
				$14, $15, $16::numeric, $17, $18,
				$19, $20::numeric, $21::numeric, $22::numeric, $23::date, $24
			)
		`, shared.NewID("qln"), id, ln.LineNo, ln.ItemID, ln.WarehouseID, ln.UomID,
			ln.ConversionFactor.StringFixed(9), qtyStr(ln.Qty), qtyStr(ln.BaseQty), ln.UnitPrice.StringFixed(6),
			ln.DiscountPercent.StringFixed(4), moneyStr(ln.DiscountAmount), moneyStr(ln.LineSubtotal),
			strPtr(ln.Tax.TaxCodeID), strPtr(ln.Tax.TaxRateID), ln.Tax.RatePercent.StringFixed(4), ln.Tax.DPPNum, ln.Tax.DPPDen,
			ln.Tax.PriceInclusive, moneyStr(ln.Tax.TaxBase), moneyStr(ln.Tax.TaxAmount), moneyStr(ln.Tax.LineTotal), ln.DeliveryDate, ln.Notes); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris penawaran.", err)
		}
	}
	res, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "quotation.create", "quotation", &id, &res.BranchID, nil, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// UpdateQuotation updates a draft quotation.
func (s *Service) UpdateQuotation(ctx context.Context, actor *auth.Actor, id string, in QuotationInput, meta system.AuditMeta) (*Quotation, error) {
	if err := requirePerm(actor, "sales_orders", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", before.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, before.BranchID, before.OwnerID); err != nil {
		return nil, err
	}
	if before.Status != "draft" {
		return nil, shared.Conflict("Hanya penawaran berstatus draf yang dapat diubah.")
	}
	if in.Version > 0 && before.Version != in.Version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	docDate := before.DocDate
	if strings.TrimSpace(in.DocDate) != "" {
		docDate = strings.TrimSpace(in.DocDate)
		if !validDate(docDate) {
			return nil, shared.BadRequest("Format tanggal dokumen harus YYYY-MM-DD.")
		}
	}
	validUntil := before.ValidUntil
	if v := strings.TrimSpace(in.ValidUntil); v != "" {
		if !validDate(v) {
			return nil, shared.BadRequest("Format tanggal berlaku sampai harus YYYY-MM-DD.")
		}
		validUntil = &v
	}
	custID := strings.TrimSpace(in.CustomerID)
	if custID == "" {
		custID = before.CustomerID
	}
	if err := requireCustomerOwnerIfScopedTx(ctx, tx, actor, in.CustomerID); err != nil {
		return nil, err
	}
	for _, ln := range in.Lines {
		if err := requireWarehouseInBranchTx(ctx, tx, ln.WarehouseID, in.BranchID); err != nil {
			return nil, err
		}
	}
	comp, err := computeSalesLinesTx(ctx, tx, docDate, in.DocDiscountPercent, in.DocDiscountAmount, in.Lines)
	if err != nil {
		return nil, err
	}
	termsSnap := ptrStr(before.TermsSnapshot)
	if in.TermsTemplateID != "" {
		termsSnap, err = loadTermsSnapshotTx(ctx, tx, in.TermsTemplateID)
		if err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE quotation
		SET customer_id = $2, doc_date = $3::date, valid_until = $4::date,
		    billing_address_id = $5, shipping_address_id = $6,
		    salesperson_id = $7, payment_term_id = $8, price_list_id = $9,
		    terms_template_id = $10, terms_snapshot = $11,
		    subtotal = $12::numeric, doc_discount_percent = $13::numeric,
		    doc_discount_amount = $14::numeric, discount_total = $15::numeric,
		    tax_total = $16::numeric, grand_total = $17::numeric,
		    notes = $18, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, custID, docDate, validUntil,
		strPtr(in.BillingAddressID), strPtr(in.ShippingAddressID),
		strPtr(in.SalespersonID), strPtr(in.PaymentTermID), strPtr(in.PriceListID),
		strPtr(in.TermsTemplateID), strPtr(termsSnap),
		moneyStr(comp.Subtotal), comp.DocDiscountPct.StringFixed(4),
		moneyStr(comp.DocDiscountAmount), moneyStr(comp.DiscountTotal),
		moneyStr(comp.TaxTotal), moneyStr(comp.GrandTotal),
		strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui penawaran.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM quotation_line WHERE quotation_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris penawaran lama.", err)
	}
	for _, ln := range comp.Lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO quotation_line (
				id, quotation_id, line_no, item_id, warehouse_id, uom_id,
				conversion_factor, qty, base_qty, unit_price,
				discount_percent, discount_amount, line_subtotal,
				tax_code_id, tax_rate_id, tax_rate_percent, tax_dpp_numerator, tax_dpp_denominator,
				tax_price_inclusive, tax_base, tax_amount, line_total, delivery_date, notes
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7::numeric, $8::numeric, $9::numeric, $10::numeric,
				$11::numeric, $12::numeric, $13::numeric,
				$14, $15, $16::numeric, $17, $18,
				$19, $20::numeric, $21::numeric, $22::numeric, $23::date, $24
			)
		`, shared.NewID("qln"), id, ln.LineNo, ln.ItemID, ln.WarehouseID, ln.UomID,
			ln.ConversionFactor.StringFixed(9), qtyStr(ln.Qty), qtyStr(ln.BaseQty), ln.UnitPrice.StringFixed(6),
			ln.DiscountPercent.StringFixed(4), moneyStr(ln.DiscountAmount), moneyStr(ln.LineSubtotal),
			strPtr(ln.Tax.TaxCodeID), strPtr(ln.Tax.TaxRateID), ln.Tax.RatePercent.StringFixed(4), ln.Tax.DPPNum, ln.Tax.DPPDen,
			ln.Tax.PriceInclusive, moneyStr(ln.Tax.TaxBase), moneyStr(ln.Tax.TaxAmount), moneyStr(ln.Tax.LineTotal), ln.DeliveryDate, ln.Notes); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris penawaran.", err)
		}
	}
	res, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "quotation.update", "quotation", &id, &res.BranchID, before, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// SubmitQuotation submits a draft quotation (for approval if configured, else approved).
func (s *Service) SubmitQuotation(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*Quotation, error) {
	if err := requirePerm(actor, "sales_orders", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	q, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", q.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, q.BranchID, q.OwnerID); err != nil {
		return nil, err
	}
	if q.Status != "draft" {
		return nil, shared.Conflict("Hanya penawaran draf yang dapat diajukan.")
	}
	if version > 0 && q.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	newStatus := "approved"
	req, ruleID, roleID, err := checkApprovalRequiredTx(ctx, tx, "quotation", q.BranchID, mustDec(q.GrandTotal))
	if err != nil {
		return nil, err
	}
	if req {
		newStatus = "pending_approval"
		if _, err := createApprovalRequestTx(ctx, tx, actor, "quotation", q.ID, ptrStr(q.DocNumber), q.BranchID, ruleID, roleID, mustDec(q.GrandTotal), "", nil); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE quotation SET status = $2, version = version + 1, updated_at = now() WHERE id = $1`, id, newStatus); err != nil {
		return nil, shared.Internal("Gagal mengajukan penawaran.", err)
	}
	res, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "quotation.submit", "quotation", &id, &res.BranchID, q, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// PostQuotation posts a draft/approved quotation and assigns its document number.
func (s *Service) PostQuotation(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*Quotation, error) {
	if err := requirePerm(actor, "sales_orders", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	q, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", q.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, q.BranchID, q.OwnerID); err != nil {
		return nil, err
	}
	if q.Status == "posted" {
		return q, nil
	}
	if q.Status != "draft" && q.Status != "approved" {
		return nil, shared.Conflict("Penawaran tidak dapat diposting pada status " + q.Status + ".")
	}
	if err := requireDraftApprovalFreeTx(ctx, tx, q.Status, "quotation", q.BranchID, mustDec(q.GrandTotal)); err != nil {
		return nil, err
	}
	if version > 0 && q.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	grossSum := decimal.Zero
	lineDiscSum := decimal.Zero
	for i, ln := range q.Lines {
		qty := mustDec(ln.Qty)
		up := mustDec(ln.UnitPrice)
		dp := mustDec(ln.DiscountPercent)
		da := mustDec(ln.DiscountAmount)
		if err := validateSalesLineValues(i+1, qty, up, dp, da); err != nil {
			return nil, err
		}
		grossSum = grossSum.Add(shared.RoundMoney(qty.Mul(up)))
		lineDiscSum = lineDiscSum.Add(da)
	}
	if err := validateSalesDocDiscount(mustDec(q.DocDiscountPercent), mustDec(q.DocDiscountAmount), grossSum.Sub(lineDiscSum)); err != nil {
		return nil, err
	}
	docNo := ptrStr(q.DocNumber)
	if docNo == "" {
		docNo, err = nextDocNumberTx(ctx, tx, "QT", q.BranchID, q.DocDate, "QT")
		if err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE quotation
		SET doc_number = $2, status = 'posted', posted_by = $3, posted_at = now(),
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docNo, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memposting penawaran.", err)
	}
	res, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "quotation.post", "quotation", &id, &res.BranchID, q, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// CancelQuotation cancels a quotation with a mandatory reason.
func (s *Service) CancelQuotation(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*Quotation, error) {
	if err := requirePerm(actor, "sales_orders", "cancel"); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	q, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", q.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, q.BranchID, q.OwnerID); err != nil {
		return nil, err
	}
	if q.Status == "cancelled" {
		return nil, shared.Conflict("Penawaran sudah dibatalkan.")
	}
	if version > 0 && q.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE quotation
		SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(),
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan penawaran.", err)
	}
	expireApprovalRequestsTx(ctx, tx, "quotation", id)
	res, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "quotation.cancel", "quotation", &id, &res.BranchID, q, res, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// UpdateQuotationOutcome updates outcome to menang|kalah|kedaluwarsa (SAL-01).
func (s *Service) UpdateQuotationOutcome(ctx context.Context, actor *auth.Actor, id string, in QuotationOutcomeInput, meta system.AuditMeta) (*Quotation, error) {
	if err := requirePerm(actor, "sales_orders", "create"); err != nil {
		return nil, err
	}
	outcome := strings.ToLower(strings.TrimSpace(in.Outcome))
	if outcome != "menang" && outcome != "kalah" && outcome != "kedaluwarsa" && outcome != "terbuka" {
		return nil, shared.BadRequest("outcome harus menang, kalah, kedaluwarsa, atau terbuka.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	q, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", q.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, q.BranchID, q.OwnerID); err != nil {
		return nil, err
	}
	if in.Version > 0 && q.Version != in.Version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE quotation
		SET outcome = $2, loss_reason = $3, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, outcome, strPtr(in.Reason)); err != nil {
		return nil, shared.Internal("Gagal memperbarui hasil penawaran.", err)
	}
	res, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "quotation.outcome", "quotation", &id, &res.BranchID, q, res, in.Reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// ConvertQuotationToOrder converts a posted quotation into a draft sales order (SAL-01).
func (s *Service) ConvertQuotationToOrder(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	q, err := loadQuotationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", q.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, q.BranchID, q.OwnerID); err != nil {
		return nil, err
	}
	if q.Status != "posted" {
		return nil, shared.Conflict("Hanya penawaran yang sudah diposting yang dapat dikonversi ke pesanan penjualan.")
	}
	if q.ConvertedOrderID != nil && *q.ConvertedOrderID != "" {
		return nil, shared.Conflict("Penawaran sudah dikonversi ke pesanan penjualan.")
	}

	soLines := make([]SalesLineInput, 0, len(q.Lines))
	for _, ln := range q.Lines {
		soLines = append(soLines, SalesLineInput{
			ItemID:          ln.ItemID,
			WarehouseID:     ptrStr(ln.WarehouseID),
			UomID:           ln.UomID,
			Qty:             ln.Qty,
			UnitPrice:       ln.UnitPrice,
			DiscountPercent: ln.DiscountPercent,
			DiscountAmount:  ln.DiscountAmount,
			TaxCodeID:       ptrStr(ln.TaxCodeID),
			DeliveryDate:    ptrStr(ln.DeliveryDate),
			Notes:           ptrStr(ln.Notes),
		})
	}
	so, err := createSalesOrderTx(ctx, tx, actor, SalesOrderInput{
		BranchID:           q.BranchID,
		CustomerID:         q.CustomerID,
		QuotationID:        q.ID,
		DocDate:            defaultDate(""),
		BillingAddressID:   ptrStr(q.BillingAddressID),
		ShippingAddressID:  ptrStr(q.ShippingAddressID),
		SalespersonID:      ptrStr(q.SalespersonID),
		PaymentTermID:      ptrStr(q.PaymentTermID),
		PriceListID:        ptrStr(q.PriceListID),
		TermsTemplateID:    ptrStr(q.TermsTemplateID),
		DocDiscountPercent: q.DocDiscountPercent,
		DocDiscountAmount:  q.DocDiscountAmount,
		Notes:              ptrStr(q.Notes),
		Lines:              soLines,
	}, meta)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE quotation
		SET converted_order_id = $2, outcome = 'menang', version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, so.ID); err != nil {
		return nil, shared.Internal("Gagal menautkan penawaran ke pesanan penjualan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return so, nil
}

// =========================================================================
// Sales Orders (SAL-02, SAL-04, SAL-05, SAL-10..12, SAL-22, SAL-26..29)
// =========================================================================

// SalesOrder represents a sales order header.
type SalesOrder struct {
	ID                     string           `json:"id"`
	DocNumber              *string          `json:"docNumber,omitempty"`
	BranchID               string           `json:"branchId"`
	BranchName             string           `json:"branchName,omitempty"`
	CustomerID             string           `json:"customerId"`
	CustomerName           string           `json:"customerName,omitempty"`
	QuotationID            *string          `json:"quotationId,omitempty"`
	AmendedFromID          *string          `json:"amendedFromId,omitempty"`
	DocDate                string           `json:"docDate"`
	PostingDate            *string          `json:"postingDate,omitempty"`
	DeliveryDate           *string          `json:"deliveryDate,omitempty"`
	BillingAddressID       *string          `json:"billingAddressId,omitempty"`
	ShippingAddressID      *string          `json:"shippingAddressId,omitempty"`
	SalespersonID          *string          `json:"salespersonId,omitempty"`
	SalespersonName        *string          `json:"salespersonName,omitempty"`
	OwnerID                *string          `json:"ownerId,omitempty"`
	PaymentTermID          *string          `json:"paymentTermId,omitempty"`
	PriceListID            *string          `json:"priceListId,omitempty"`
	TermsTemplateID        *string          `json:"termsTemplateId,omitempty"`
	TermsSnapshot          *string          `json:"termsSnapshot,omitempty"`
	Currency               string           `json:"currency"`
	Subtotal               string           `json:"subtotal"`
	DocDiscountPercent     string           `json:"docDiscountPercent"`
	DocDiscountAmount      string           `json:"docDiscountAmount"`
	DiscountTotal          string           `json:"discountTotal"`
	TaxTotal               string           `json:"taxTotal"`
	GrandTotal             string           `json:"grandTotal"`
	IsHeld                 bool             `json:"isHeld"`
	HoldReason             *string          `json:"holdReason,omitempty"`
	IsShortClosed          bool             `json:"isShortClosed"`
	ShortCloseReason       *string          `json:"shortCloseReason,omitempty"`
	CreditOverrideBy       *string          `json:"creditOverrideBy,omitempty"`
	CreditOverrideReason   *string          `json:"creditOverrideReason,omitempty"`
	DiscountOverrideBy     *string          `json:"discountOverrideBy,omitempty"`
	DiscountOverrideReason *string          `json:"discountOverrideReason,omitempty"`
	PriceOverrideBy        *string          `json:"priceOverrideBy,omitempty"`
	PriceOverrideReason    *string          `json:"priceOverrideReason,omitempty"`
	DeliveryStatus         string           `json:"deliveryStatus"`
	InvoiceStatus          string           `json:"invoiceStatus"`
	ReservedQty            string           `json:"reservedQty"`
	ShortageQty            string           `json:"shortageQty"`
	CreditWarning          string           `json:"creditWarning,omitempty"`
	PriceWarning           string           `json:"priceWarning,omitempty"`
	Status                 string           `json:"status"`
	Version                int              `json:"version"`
	PrintCount             int              `json:"printCount"`
	Notes                  *string          `json:"notes,omitempty"`
	CancelReason           *string          `json:"cancelReason,omitempty"`
	CreatedBy              string           `json:"createdBy"`
	PostedBy               *string          `json:"postedBy,omitempty"`
	PostedAt               *time.Time       `json:"postedAt,omitempty"`
	CancelledBy            *string          `json:"cancelledBy,omitempty"`
	CancelledAt            *time.Time       `json:"cancelledAt,omitempty"`
	CreatedAt              time.Time        `json:"createdAt"`
	UpdatedAt              time.Time        `json:"updatedAt"`
	Lines                  []SalesOrderLine `json:"lines,omitempty"`
}

// SalesOrderLine represents a single line on a sales order.
type SalesOrderLine struct {
	ID                 string  `json:"id"`
	SalesOrderID       string  `json:"salesOrderId"`
	LineNo             int     `json:"lineNo"`
	ItemID             string  `json:"itemId"`
	ItemSKU            string  `json:"itemSku,omitempty"`
	ItemName           string  `json:"itemName,omitempty"`
	WarehouseID        *string `json:"warehouseId,omitempty"`
	UomID              string  `json:"uomId"`
	UomCode            string  `json:"uomCode,omitempty"`
	ConversionFactor   string  `json:"conversionFactor"`
	Qty                string  `json:"qty"`
	BaseQty            string  `json:"baseQty"`
	QtyDeliveredBase   string  `json:"qtyDeliveredBase"`
	QtyInvoicedBase    string  `json:"qtyInvoicedBase"`
	QtyShortClosedBase string  `json:"qtyShortClosedBase"`
	ReservedQty        string  `json:"reservedQty"`
	ShortageQty        string  `json:"shortageQty"`
	UnitPrice          string  `json:"unitPrice"`
	UnitCost           string  `json:"unitCost,omitempty"` // omitted when !costing:view
	DiscountPercent    string  `json:"discountPercent"`
	DiscountAmount     string  `json:"discountAmount"`
	LineSubtotal       string  `json:"lineSubtotal"`
	TaxCodeID          *string `json:"taxCodeId,omitempty"`
	TaxRatePercent     string  `json:"taxRatePercent"`
	TaxBase            string  `json:"taxBase"`
	TaxAmount          string  `json:"taxAmount"`
	LineTotal          string  `json:"lineTotal"`
	DeliveryDate       *string `json:"deliveryDate,omitempty"`
	Notes              *string `json:"notes,omitempty"`
}

// SalesOrderInput creates or updates a sales order.
type SalesOrderInput struct {
	BranchID               string           `json:"branchId"`
	CustomerID             string           `json:"customerId"`
	QuotationID            string           `json:"quotationId"`
	DocDate                string           `json:"docDate"`
	DeliveryDate           string           `json:"deliveryDate"`
	BillingAddressID       string           `json:"billingAddressId"`
	ShippingAddressID      string           `json:"shippingAddressId"`
	SalespersonID          string           `json:"salespersonId"`
	PaymentTermID          string           `json:"paymentTermId"`
	PriceListID            string           `json:"priceListId"`
	TermsTemplateID        string           `json:"termsTemplateId"`
	DocDiscountPercent     string           `json:"docDiscountPercent"`
	DocDiscountAmount      string           `json:"docDiscountAmount"`
	OverrideCreditReason   string           `json:"overrideCreditReason"`
	OverrideDiscountReason string           `json:"overrideDiscountReason"`
	OverridePriceReason    string           `json:"overridePriceReason"`
	Notes                  string           `json:"notes"`
	Version                int              `json:"version"`
	Lines                  []SalesLineInput `json:"lines"`
}

// SalesOrderPostInput carries optional override reasons when posting an SO.
type SalesOrderPostInput struct {
	Version                int    `json:"version"`
	OverrideCreditReason   string `json:"overrideCreditReason"`
	OverrideDiscountReason string `json:"overrideDiscountReason"`
	OverridePriceReason    string `json:"overridePriceReason"`
}

// SalesOrderFilter filters ListSalesOrders.
type SalesOrderFilter struct {
	BranchID       string
	CustomerID     string
	Status         string
	DeliveryStatus string
	Search         string
	From           string
	To             string
	Limit          int
	Offset         int
	Filters        []shared.ListFilter
	SortBy         string
	SortDir        string
}

// ReviseSalesOrderLinesInput updates lines on a posted SO (SAL-22).
type ReviseSalesOrderLinesInput struct {
	Version int              `json:"version"`
	Reason  string           `json:"reason"`
	Lines   []SalesLineInput `json:"lines"`
}

// ReleaseReservationInput releases active stock reservations on an SO.
type ReleaseReservationInput struct {
	Version int    `json:"version"`
	LineID  string `json:"lineId"`
	Qty     string `json:"qty"`
	Reason  string `json:"reason"`
}

func loadSalesOrderTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, id string) (*SalesOrder, error) {
	var so SalesOrder
	var sub, dPct, dAmt, dTot, tTot, gTot string
	err := tx.QueryRow(ctx, `
		SELECT so.id, so.doc_number, so.branch_id, b.name, so.customer_id, p.name,
		       so.quotation_id, so.amended_from_id, so.doc_date::text, so.posting_date::text, so.delivery_date::text,
		       so.billing_address_id, so.shipping_address_id,
		       so.salesperson_id, u.name, so.owner_id,
		       so.payment_term_id, so.price_list_id, so.terms_template_id, so.terms_snapshot,
		       so.currency, so.subtotal::text, so.doc_discount_percent::text, so.doc_discount_amount::text,
		       so.discount_total::text, so.tax_total::text, so.grand_total::text,
		       so.is_held, so.hold_reason, so.is_short_closed, so.short_close_reason,
		       so.credit_override_by, so.credit_override_reason,
		       so.discount_override_by, so.discount_override_reason,
		       so.price_override_by, so.price_override_reason,
		       so.status, so.version, so.print_count, so.notes, so.cancel_reason,
		       so.created_by, so.posted_by, so.posted_at, so.cancelled_by, so.cancelled_at,
		       so.created_at, so.updated_at
		FROM sales_order so
		JOIN branch b ON b.id = so.branch_id
		JOIN party p ON p.id = so.customer_id
		LEFT JOIN app_user u ON u.id = so.salesperson_id
		WHERE so.id = $1
	`, id).Scan(
		&so.ID, &so.DocNumber, &so.BranchID, &so.BranchName, &so.CustomerID, &so.CustomerName,
		&so.QuotationID, &so.AmendedFromID, &so.DocDate, &so.PostingDate, &so.DeliveryDate,
		&so.BillingAddressID, &so.ShippingAddressID,
		&so.SalespersonID, &so.SalespersonName, &so.OwnerID,
		&so.PaymentTermID, &so.PriceListID, &so.TermsTemplateID, &so.TermsSnapshot,
		&so.Currency, &sub, &dPct, &dAmt, &dTot, &tTot, &gTot,
		&so.IsHeld, &so.HoldReason, &so.IsShortClosed, &so.ShortCloseReason,
		&so.CreditOverrideBy, &so.CreditOverrideReason,
		&so.DiscountOverrideBy, &so.DiscountOverrideReason,
		&so.PriceOverrideBy, &so.PriceOverrideReason,
		&so.Status, &so.Version, &so.PrintCount, &so.Notes, &so.CancelReason,
		&so.CreatedBy, &so.PostedBy, &so.PostedAt, &so.CancelledBy, &so.CancelledAt,
		&so.CreatedAt, &so.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Pesanan penjualan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca pesanan penjualan.", err)
	}
	so.Subtotal = moneyStr(mustDec(sub))
	so.DocDiscountPercent = mustDec(dPct).StringFixed(4)
	so.DocDiscountAmount = moneyStr(mustDec(dAmt))
	so.DiscountTotal = moneyStr(mustDec(dTot))
	so.TaxTotal = moneyStr(mustDec(tTot))
	so.GrandTotal = moneyStr(mustDec(gTot))

	rows, err := tx.Query(ctx, `
		SELECT sol.id, sol.sales_order_id, sol.line_no, sol.item_id, i.sku, i.name,
		       sol.warehouse_id, sol.uom_id, u.code, sol.conversion_factor::text,
		       sol.qty::text, sol.base_qty::text,
		       sol.qty_delivered_base::text, sol.qty_invoiced_base::text,
		       sol.qty_short_closed_base::text, sol.shortage_base_qty::text,
		       COALESCE((
		           SELECT SUM(GREATEST(sr.qty - sr.qty_delivered, 0))
		           FROM stock_reservation sr
		           WHERE sr.sales_order_line_id = sol.id AND sr.status = 'aktif'
		       ), 0)::text,
		       sol.unit_price::text, sol.discount_percent::text, sol.discount_amount::text,
		       sol.line_subtotal::text, sol.tax_code_id, sol.tax_rate_percent::text,
		       sol.tax_base::text, sol.tax_amount::text, sol.line_total::text,
		       sol.delivery_date::text, sol.notes
		FROM sales_order_line sol
		JOIN item i ON i.id = sol.item_id
		JOIN uom u ON u.id = sol.uom_id
		WHERE sol.sales_order_id = $1
		ORDER BY sol.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris pesanan penjualan.", err)
	}
	defer rows.Close()

	showCost := canSeeCost(actor)
	totalBase := decimal.Zero
	totalDeliv := decimal.Zero
	totalInv := decimal.Zero
	totalSC := decimal.Zero
	totalRes := decimal.Zero
	totalShort := decimal.Zero

	so.Lines = []SalesOrderLine{}
	for rows.Next() {
		var ln SalesOrderLine
		var cf, qStr, bq, qDel, qInv, qSC, qShort, qRes, up, dp, da, ls, trp, tb, ta, lt string
		if err := rows.Scan(
			&ln.ID, &ln.SalesOrderID, &ln.LineNo, &ln.ItemID, &ln.ItemSKU, &ln.ItemName,
			&ln.WarehouseID, &ln.UomID, &ln.UomCode, &cf,
			&qStr, &bq, &qDel, &qInv, &qSC, &qShort, &qRes,
			&up, &dp, &da, &ls, &ln.TaxCodeID, &trp, &tb, &ta, &lt,
			&ln.DeliveryDate, &ln.Notes,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris pesanan penjualan.", err)
		}
		bqD := mustDec(bq)
		delD := mustDec(qDel)
		invD := mustDec(qInv)
		scD := mustDec(qSC)
		resD := mustDec(qRes)
		shortD := mustDec(qShort)

		ln.ConversionFactor = cf
		ln.Qty = qtyStr(mustDec(qStr))
		ln.BaseQty = qtyStr(bqD)
		ln.QtyDeliveredBase = qtyStr(delD)
		ln.QtyInvoicedBase = qtyStr(invD)
		ln.QtyShortClosedBase = qtyStr(scD)
		ln.ReservedQty = qtyStr(resD)
		ln.ShortageQty = qtyStr(shortD)
		ln.UnitPrice = mustDec(up).StringFixed(6)
		ln.DiscountPercent = mustDec(dp).StringFixed(4)
		ln.DiscountAmount = moneyStr(mustDec(da))
		ln.LineSubtotal = moneyStr(mustDec(ls))
		ln.TaxRatePercent = mustDec(trp).StringFixed(4)
		ln.TaxBase = moneyStr(mustDec(tb))
		ln.TaxAmount = moneyStr(mustDec(ta))
		ln.LineTotal = moneyStr(mustDec(lt))

		totalBase = totalBase.Add(bqD)
		totalDeliv = totalDeliv.Add(delD)
		totalInv = totalInv.Add(invD)
		totalSC = totalSC.Add(scD)
		totalRes = totalRes.Add(resD)
		totalShort = totalShort.Add(shortD)
		so.Lines = append(so.Lines, ln)
	}
	if showCost {
		for i := range so.Lines {
			if so.Lines[i].WarehouseID != nil && *so.Lines[i].WarehouseID != "" {
				avg := getItemAvgCostTx(ctx, tx, so.Lines[i].ItemID, *so.Lines[i].WarehouseID)
				so.Lines[i].UnitCost = avg.StringFixed(6)
			}
		}
	}
	so.DeliveryStatus = getFulfillmentStatus(totalBase, totalDeliv, totalSC)
	so.InvoiceStatus = getFulfillmentStatus(totalBase, totalInv, totalSC)
	so.ReservedQty = qtyStr(totalRes)
	so.ShortageQty = qtyStr(totalShort)
	return &so, nil
}

func createSalesOrderTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, in SalesOrderInput, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.CustomerID) == "" {
		return nil, shared.BadRequest("Pelanggan wajib dipilih.")
	}
	docDate := defaultDate(in.DocDate)
	if !validDate(docDate) {
		return nil, shared.BadRequest("Format tanggal dokumen harus YYYY-MM-DD.")
	}
	var delivDate *string
	if v := strings.TrimSpace(in.DeliveryDate); v != "" {
		if !validDate(v) {
			return nil, shared.BadRequest("Format tanggal kirim harus YYYY-MM-DD.")
		}
		delivDate = &v
	}
	if err := requireCustomerOwnerIfScopedTx(ctx, tx, actor, in.CustomerID); err != nil {
		return nil, err
	}
	for _, ln := range in.Lines {
		if err := requireWarehouseInBranchTx(ctx, tx, ln.WarehouseID, in.BranchID); err != nil {
			return nil, err
		}
	}
	comp, err := computeSalesLinesTx(ctx, tx, docDate, in.DocDiscountPercent, in.DocDiscountAmount, in.Lines)
	if err != nil {
		return nil, err
	}
	termsSnap, err := loadTermsSnapshotTx(ctx, tx, in.TermsTemplateID)
	if err != nil {
		return nil, err
	}
	salespersonID := strings.TrimSpace(in.SalespersonID)
	if salespersonID == "" {
		salespersonID = actor.ID
	}
	id := shared.NewID("so")
	if _, err := tx.Exec(ctx, `
		INSERT INTO sales_order (
			id, branch_id, customer_id, quotation_id, doc_date, delivery_date,
			billing_address_id, shipping_address_id, salesperson_id, owner_id,
			payment_term_id, price_list_id, terms_template_id, terms_snapshot,
			subtotal, doc_discount_percent, doc_discount_amount, discount_total,
			tax_total, grand_total, credit_override_reason, discount_override_reason,
			price_override_reason, notes, created_by
		) VALUES (
			$1, $2, $3, $4, $5::date, $6::date,
			$7, $8, $9, $10,
			$11, $12, $13, $14,
			$15::numeric, $16::numeric, $17::numeric, $18::numeric,
			$19::numeric, $20::numeric, $21, $22,
			$23, $24, $25
		)
	`, id, in.BranchID, in.CustomerID, strPtr(in.QuotationID), docDate, delivDate,
		strPtr(in.BillingAddressID), strPtr(in.ShippingAddressID), strPtr(salespersonID), actor.ID,
		strPtr(in.PaymentTermID), strPtr(in.PriceListID), strPtr(in.TermsTemplateID), strPtr(termsSnap),
		moneyStr(comp.Subtotal), comp.DocDiscountPct.StringFixed(4), moneyStr(comp.DocDiscountAmount), moneyStr(comp.DiscountTotal),
		moneyStr(comp.TaxTotal), moneyStr(comp.GrandTotal),
		strPtr(in.OverrideCreditReason), strPtr(in.OverrideDiscountReason), strPtr(in.OverridePriceReason),
		strPtr(in.Notes), actor.ID); err != nil {
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Data referensi (cabang/pelanggan/termin/alamat) tidak valid.")
		}
		return nil, shared.Internal("Gagal membuat pesanan penjualan.", err)
	}
	for _, ln := range comp.Lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO sales_order_line (
				id, sales_order_id, line_no, item_id, warehouse_id, uom_id,
				conversion_factor, qty, base_qty, unit_price,
				discount_percent, discount_amount, line_subtotal,
				tax_code_id, tax_rate_id, tax_rate_percent, tax_dpp_numerator, tax_dpp_denominator,
				tax_price_inclusive, tax_base, tax_amount, line_total, delivery_date, notes
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7::numeric, $8::numeric, $9::numeric, $10::numeric,
				$11::numeric, $12::numeric, $13::numeric,
				$14, $15, $16::numeric, $17, $18,
				$19, $20::numeric, $21::numeric, $22::numeric, $23::date, $24
			)
		`, shared.NewID("sol"), id, ln.LineNo, ln.ItemID, ln.WarehouseID, ln.UomID,
			ln.ConversionFactor.StringFixed(9), qtyStr(ln.Qty), qtyStr(ln.BaseQty), ln.UnitPrice.StringFixed(6),
			ln.DiscountPercent.StringFixed(4), moneyStr(ln.DiscountAmount), moneyStr(ln.LineSubtotal),
			strPtr(ln.Tax.TaxCodeID), strPtr(ln.Tax.TaxRateID), ln.Tax.RatePercent.StringFixed(4), ln.Tax.DPPNum, ln.Tax.DPPDen,
			ln.Tax.PriceInclusive, moneyStr(ln.Tax.TaxBase), moneyStr(ln.Tax.TaxAmount), moneyStr(ln.Tax.LineTotal), ln.DeliveryDate, ln.Notes); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris pesanan penjualan.", err)
		}
	}
	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_order.create", "sales_order", &id, &res.BranchID, nil, res, "", meta); err != nil {
		return nil, err
	}
	return res, nil
}

// ListSalesOrders returns paginated sales orders respecting branch and owner scope.
func (s *Service) ListSalesOrders(ctx context.Context, actor *auth.Actor, f SalesOrderFilter) ([]SalesOrder, int, error) {
	if err := requirePerm(actor, "sales_orders", "view"); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := []string{"1=1"}
	args := []any{}
	add := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if f.BranchID != "" {
		if err := requireBranchFor(actor, "sales_orders:view", f.BranchID); err != nil {
			return nil, 0, err
		}
		where = append(where, "so.branch_id = "+add(f.BranchID))
	} else if len(actor.AllowedBranchIDs("sales_orders:view")) > 0 {
		where = append(where, "so.branch_id = ANY("+add(actor.AllowedBranchIDs("sales_orders:view"))+")")
	} else {
		where = append(where, "1=0")
	}
	if isOwnerScoped(actor) {
		where = append(where, "so.owner_id = "+add(actor.ID))
	} else if actor.RequiresOwnerScope("sales_orders:view") {
		where = append(where, "(so.owner_id = "+add(actor.ID)+" OR so.branch_id = ANY("+add(actor.OtherOwnerBranchIDs("sales_orders:view"))+"))")
	}
	if f.CustomerID != "" {
		where = append(where, "so.customer_id = "+add(f.CustomerID))
	}
	if f.Status != "" {
		where = append(where, "so.status = "+add(f.Status))
	}
	if f.From != "" {
		where = append(where, "so.doc_date >= "+add(f.From)+"::date")
	}
	if f.To != "" {
		where = append(where, "so.doc_date <= "+add(f.To)+"::date")
	}
	if sr := strings.TrimSpace(f.Search); sr != "" {
		ph := add("%" + sr + "%")
		where = append(where, "(COALESCE(so.doc_number, '') ILIKE "+ph+" OR p.name ILIKE "+ph+")")
	}
	extraSQL, extraArgs, _, err := shared.BuildFilterSQL(f.Filters, map[string]shared.FilterFieldSpec{
		"docNumber":  {Column: "so.doc_number", Type: shared.FieldText},
		"status":     {Column: "so.status", Type: shared.FieldText},
		"branchId":   {Column: "so.branch_id", Type: shared.FieldText},
		"customerId": {Column: "so.customer_id", Type: shared.FieldText},
		"docDate":    {Column: "so.doc_date", Type: shared.FieldDate},
		"grandTotal": {Column: "so.grand_total", Type: shared.FieldNumeric},
		"createdAt":  {Column: "so.created_at", Type: shared.FieldTimestamp},
		"updatedAt":  {Column: "so.updated_at", Type: shared.FieldTimestamp},
	}, len(args)+1)
	if err != nil {
		return nil, 0, err
	}
	if extraSQL != "" {
		where = append(where, strings.TrimPrefix(extraSQL, " AND "))
		args = append(args, extraArgs...)
	}
	orderSQL, err := shared.BuildSortSQL(f.SortBy, f.SortDir, map[string]string{
		"docNumber":  "so.doc_number",
		"docDate":    "so.doc_date",
		"status":     "so.status",
		"grandTotal": "so.grand_total",
		"createdAt":  "so.created_at",
		"updatedAt":  "so.updated_at",
	}, "so.doc_date DESC, so.created_at DESC")
	if err != nil {
		return nil, 0, err
	}
	cond := strings.Join(where, " AND ")

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM sales_order so JOIN party p ON p.id = so.customer_id WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung pesanan penjualan.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT so.id, so.doc_number, so.branch_id, b.name, so.customer_id, p.name,
		       so.doc_date::text, so.delivery_date::text, so.currency,
		       so.subtotal::text, so.discount_total::text, so.tax_total::text, so.grand_total::text,
		       so.is_held, so.hold_reason, so.is_short_closed, so.status, so.version,
		       so.owner_id, so.created_by, so.created_at, so.updated_at,
		       COALESCE((SELECT SUM(base_qty) FROM sales_order_line WHERE sales_order_id = so.id), 0)::text,
		       COALESCE((SELECT SUM(qty_delivered_base) FROM sales_order_line WHERE sales_order_id = so.id), 0)::text,
		       COALESCE((SELECT SUM(qty_invoiced_base) FROM sales_order_line WHERE sales_order_id = so.id), 0)::text,
		       COALESCE((SELECT SUM(qty_short_closed_base) FROM sales_order_line WHERE sales_order_id = so.id), 0)::text,
		       COALESCE((SELECT SUM(shortage_base_qty) FROM sales_order_line WHERE sales_order_id = so.id), 0)::text,
		       COALESCE((SELECT SUM(GREATEST(sr.qty - sr.qty_delivered, 0)) FROM stock_reservation sr JOIN sales_order_line sol ON sol.id = sr.sales_order_line_id WHERE sol.sales_order_id = so.id AND sr.status = 'aktif'), 0)::text
		FROM sales_order so
		JOIN branch b ON b.id = so.branch_id
		JOIN party p ON p.id = so.customer_id
		WHERE `+cond+`
		ORDER BY `+orderSQL+`
		LIMIT `+fmt.Sprintf("$%d", len(args)-1)+` OFFSET `+fmt.Sprintf("$%d", len(args)), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar pesanan penjualan.", err)
	}
	defer rows.Close()

	list := []SalesOrder{}
	for rows.Next() {
		var so SalesOrder
		var sub, dTot, tTot, gTot, tBase, tDel, tInv, tSC, tShort, tRes string
		if err := rows.Scan(
			&so.ID, &so.DocNumber, &so.BranchID, &so.BranchName, &so.CustomerID, &so.CustomerName,
			&so.DocDate, &so.DeliveryDate, &so.Currency,
			&sub, &dTot, &tTot, &gTot,
			&so.IsHeld, &so.HoldReason, &so.IsShortClosed, &so.Status, &so.Version,
			&so.OwnerID, &so.CreatedBy, &so.CreatedAt, &so.UpdatedAt,
			&tBase, &tDel, &tInv, &tSC, &tShort, &tRes,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai pesanan penjualan.", err)
		}
		so.Subtotal = moneyStr(mustDec(sub))
		so.DiscountTotal = moneyStr(mustDec(dTot))
		so.TaxTotal = moneyStr(mustDec(tTot))
		so.GrandTotal = moneyStr(mustDec(gTot))
		so.DeliveryStatus = getFulfillmentStatus(mustDec(tBase), mustDec(tDel), mustDec(tSC))
		so.InvoiceStatus = getFulfillmentStatus(mustDec(tBase), mustDec(tInv), mustDec(tSC))
		so.ShortageQty = qtyStr(mustDec(tShort))
		so.ReservedQty = qtyStr(mustDec(tRes))
		if f.DeliveryStatus != "" && so.DeliveryStatus != f.DeliveryStatus {
			continue
		}
		list = append(list, so)
	}
	return list, total, nil
}

// GetSalesOrder returns a single sales order with its lines.
func (s *Service) GetSalesOrder(ctx context.Context, actor *auth.Actor, id string) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "view"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	so, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", so.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, so.BranchID, so.OwnerID); err != nil {
		return nil, err
	}
	if ptrStr(so.OwnerID) != actor.ID && (isOwnerScoped(actor) || !slices.Contains(actor.OtherOwnerBranchIDs("sales_orders:view"), so.BranchID)) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke pesanan penjualan ini.")
	}
	return so, nil
}

// CreateSalesOrder creates a new draft sales order.
func (s *Service) CreateSalesOrder(ctx context.Context, actor *auth.Actor, in SalesOrderInput, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	res, err := createSalesOrderTx(ctx, tx, actor, in, meta)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// UpdateSalesOrder updates a draft sales order.
func (s *Service) UpdateSalesOrder(ctx context.Context, actor *auth.Actor, id string, in SalesOrderInput, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", before.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, before.BranchID, before.OwnerID); err != nil {
		return nil, err
	}
	if before.Status != "draft" {
		return nil, shared.Conflict("Hanya pesanan penjualan draf yang dapat diubah.")
	}
	if in.Version > 0 && before.Version != in.Version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	docDate := before.DocDate
	if v := strings.TrimSpace(in.DocDate); v != "" {
		if !validDate(v) {
			return nil, shared.BadRequest("Format tanggal dokumen harus YYYY-MM-DD.")
		}
		docDate = v
	}
	delivDate := before.DeliveryDate
	if v := strings.TrimSpace(in.DeliveryDate); v != "" {
		if !validDate(v) {
			return nil, shared.BadRequest("Format tanggal kirim harus YYYY-MM-DD.")
		}
		delivDate = &v
	}
	custID := strings.TrimSpace(in.CustomerID)
	if custID == "" {
		custID = before.CustomerID
	}
	if err := requireCustomerOwnerIfScopedTx(ctx, tx, actor, in.CustomerID); err != nil {
		return nil, err
	}
	for _, ln := range in.Lines {
		if err := requireWarehouseInBranchTx(ctx, tx, ln.WarehouseID, in.BranchID); err != nil {
			return nil, err
		}
	}
	comp, err := computeSalesLinesTx(ctx, tx, docDate, in.DocDiscountPercent, in.DocDiscountAmount, in.Lines)
	if err != nil {
		return nil, err
	}
	termsSnap := ptrStr(before.TermsSnapshot)
	if in.TermsTemplateID != "" {
		termsSnap, err = loadTermsSnapshotTx(ctx, tx, in.TermsTemplateID)
		if err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE sales_order
		SET customer_id = $2, doc_date = $3::date, delivery_date = $4::date,
		    billing_address_id = $5, shipping_address_id = $6,
		    salesperson_id = $7, payment_term_id = $8, price_list_id = $9,
		    terms_template_id = $10, terms_snapshot = $11,
		    subtotal = $12::numeric, doc_discount_percent = $13::numeric,
		    doc_discount_amount = $14::numeric, discount_total = $15::numeric,
		    tax_total = $16::numeric, grand_total = $17::numeric,
		    credit_override_reason = COALESCE($18, credit_override_reason),
		    discount_override_reason = COALESCE($19, discount_override_reason),
		    price_override_reason = COALESCE($20, price_override_reason),
		    notes = $21, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, custID, docDate, delivDate,
		strPtr(in.BillingAddressID), strPtr(in.ShippingAddressID),
		strPtr(in.SalespersonID), strPtr(in.PaymentTermID), strPtr(in.PriceListID),
		strPtr(in.TermsTemplateID), strPtr(termsSnap),
		moneyStr(comp.Subtotal), comp.DocDiscountPct.StringFixed(4),
		moneyStr(comp.DocDiscountAmount), moneyStr(comp.DiscountTotal),
		moneyStr(comp.TaxTotal), moneyStr(comp.GrandTotal),
		strPtr(in.OverrideCreditReason), strPtr(in.OverrideDiscountReason), strPtr(in.OverridePriceReason),
		strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui pesanan penjualan.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sales_order_line WHERE sales_order_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris pesanan lama.", err)
	}
	for _, ln := range comp.Lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO sales_order_line (
				id, sales_order_id, line_no, item_id, warehouse_id, uom_id,
				conversion_factor, qty, base_qty, unit_price,
				discount_percent, discount_amount, line_subtotal,
				tax_code_id, tax_rate_id, tax_rate_percent, tax_dpp_numerator, tax_dpp_denominator,
				tax_price_inclusive, tax_base, tax_amount, line_total, delivery_date, notes
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7::numeric, $8::numeric, $9::numeric, $10::numeric,
				$11::numeric, $12::numeric, $13::numeric,
				$14, $15, $16::numeric, $17, $18,
				$19, $20::numeric, $21::numeric, $22::numeric, $23::date, $24
			)
		`, shared.NewID("sol"), id, ln.LineNo, ln.ItemID, ln.WarehouseID, ln.UomID,
			ln.ConversionFactor.StringFixed(9), qtyStr(ln.Qty), qtyStr(ln.BaseQty), ln.UnitPrice.StringFixed(6),
			ln.DiscountPercent.StringFixed(4), moneyStr(ln.DiscountAmount), moneyStr(ln.LineSubtotal),
			strPtr(ln.Tax.TaxCodeID), strPtr(ln.Tax.TaxRateID), ln.Tax.RatePercent.StringFixed(4), ln.Tax.DPPNum, ln.Tax.DPPDen,
			ln.Tax.PriceInclusive, moneyStr(ln.Tax.TaxBase), moneyStr(ln.Tax.TaxAmount), moneyStr(ln.Tax.LineTotal), ln.DeliveryDate, ln.Notes); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris pesanan penjualan.", err)
		}
	}
	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_order.update", "sales_order", &id, &res.BranchID, before, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// SubmitSalesOrder submits a draft SO for approval (or marks approved if no rule matches).
func (s *Service) SubmitSalesOrder(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	so, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", so.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, so.BranchID, so.OwnerID); err != nil {
		return nil, err
	}
	if so.Status != "draft" {
		return nil, shared.Conflict("Hanya pesanan draf yang dapat diajukan.")
	}
	if version > 0 && so.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	newStatus := "approved"
	req, ruleID, roleID, err := checkApprovalRequiredTx(ctx, tx, "sales_order", so.BranchID, mustDec(so.GrandTotal))
	if err != nil {
		return nil, err
	}
	if req {
		newStatus = "pending_approval"
		if _, err := createApprovalRequestTx(ctx, tx, actor, "sales_order", so.ID, ptrStr(so.DocNumber), so.BranchID, ruleID, roleID, mustDec(so.GrandTotal), "", nil); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_order SET status = $2, version = version + 1, updated_at = now() WHERE id = $1`, id, newStatus); err != nil {
		return nil, shared.Internal("Gagal mengajukan pesanan penjualan.", err)
	}
	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_order.submit", "sales_order", &id, &res.BranchID, so, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

type resKey struct {
	ItemID      string
	WarehouseID string
}

func reserveOrderLinesTx(ctx context.Context, tx pgx.Tx, so *SalesOrder) error {
	// Release any previous active reservations first? No, only call on fresh post or after release.
	// Gather stock lines and lock stock_balance in sorted (item_id, warehouse_id) order to prevent deadlocks.
	type lineItem struct {
		LineID      string
		ItemID      string
		WarehouseID string
		BaseQty     decimal.Decimal
	}
	var targets []lineItem
	keySet := map[resKey]bool{}
	for _, ln := range so.Lines {
		if ln.WarehouseID == nil || *ln.WarehouseID == "" {
			continue
		}
		var itemType string
		if err := tx.QueryRow(ctx, `SELECT item_type FROM item WHERE id = $1`, ln.ItemID).Scan(&itemType); err != nil {
			continue
		}
		if itemType != "stock" {
			continue
		}
		need := mustDec(ln.BaseQty).Sub(mustDec(ln.QtyDeliveredBase)).Sub(mustDec(ln.QtyShortClosedBase))
		if !need.IsPositive() {
			continue
		}
		targets = append(targets, lineItem{LineID: ln.ID, ItemID: ln.ItemID, WarehouseID: *ln.WarehouseID, BaseQty: need})
		keySet[resKey{ItemID: ln.ItemID, WarehouseID: *ln.WarehouseID}] = true
	}
	if len(targets) == 0 {
		return nil
	}
	keys := make([]resKey, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].ItemID != keys[j].ItemID {
			return keys[i].ItemID < keys[j].ItemID
		}
		return keys[i].WarehouseID < keys[j].WarehouseID
	})
	availMap := map[resKey]decimal.Decimal{}
	for _, k := range keys {
		var qStr, rStr string
		err := tx.QueryRow(ctx, `
			SELECT qty::text, reserved_qty::text
			FROM stock_balance
			WHERE item_id = $1 AND warehouse_id = $2
			FOR UPDATE
		`, k.ItemID, k.WarehouseID).Scan(&qStr, &rStr)
		if errors.Is(err, pgx.ErrNoRows) {
			availMap[k] = decimal.Zero
			continue
		}
		if err != nil {
			return shared.Internal("Gagal mengunci saldo stok untuk reservasi.", err)
		}
		avail := mustDec(qStr).Sub(mustDec(rStr))
		if avail.IsNegative() {
			avail = decimal.Zero
		}
		availMap[k] = avail
	}
	for _, t := range targets {
		k := resKey{ItemID: t.ItemID, WarehouseID: t.WarehouseID}
		avail := availMap[k]
		reserveQty := t.BaseQty
		if reserveQty.GreaterThan(avail) {
			reserveQty = avail
		}
		shortage := t.BaseQty.Sub(reserveQty)
		if reserveQty.IsPositive() {
			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_reservation (id, sales_order_line_id, item_id, warehouse_id, qty, qty_delivered, status)
				VALUES ($1, $2, $3, $4, $5::numeric, 0, 'aktif')
			`, shared.NewID("res"), t.LineID, t.ItemID, t.WarehouseID, qtyStr(reserveQty)); err != nil {
				return shared.Internal("Gagal membuat reservasi stok.", err)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE stock_balance SET reserved_qty = reserved_qty + $3::numeric, updated_at = now()
				WHERE item_id = $1 AND warehouse_id = $2
			`, t.ItemID, t.WarehouseID, qtyStr(reserveQty)); err != nil {
				return shared.Internal("Gagal memperbarui reserved_qty pada saldo stok.", err)
			}
			availMap[k] = avail.Sub(reserveQty)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE sales_order_line SET shortage_base_qty = $2::numeric WHERE id = $1
		`, t.LineID, qtyStr(shortage)); err != nil {
			return shared.Internal("Gagal memperbarui kekurangan stok baris pesanan.", err)
		}
	}
	return nil
}

func releaseAllOrderReservationsTx(ctx context.Context, tx pgx.Tx, soID, reason string) error {
	rows, err := tx.Query(ctx, `
		SELECT sr.id, sr.item_id, sr.warehouse_id, GREATEST(sr.qty - sr.qty_delivered, 0)::text
		FROM stock_reservation sr
		JOIN sales_order_line sol ON sol.id = sr.sales_order_line_id
		WHERE sol.sales_order_id = $1 AND sr.status = 'aktif'
		ORDER BY sr.item_id ASC, sr.warehouse_id ASC, sr.id ASC
		FOR UPDATE OF sr
	`, soID)
	if err != nil {
		return shared.Internal("Gagal membaca reservasi aktif.", err)
	}
	type relItem struct {
		ID, ItemID, WarehouseID string
		Rem                     decimal.Decimal
	}
	var items []relItem
	for rows.Next() {
		var r relItem
		var remStr string
		if err := rows.Scan(&r.ID, &r.ItemID, &r.WarehouseID, &remStr); err != nil {
			rows.Close()
			return shared.Internal("Gagal memindai reservasi aktif.", err)
		}
		r.Rem = mustDec(remStr)
		items = append(items, r)
	}
	rows.Close()

	for _, r := range items {
		if _, err := tx.Exec(ctx, `
			UPDATE stock_reservation SET status = 'dilepas', release_reason = $2, updated_at = now()
			WHERE id = $1
		`, r.ID, strPtr(reason)); err != nil {
			return shared.Internal("Gagal melepas reservasi stok.", err)
		}
		if r.Rem.IsPositive() {
			if _, err := tx.Exec(ctx, `
				UPDATE stock_balance
				SET reserved_qty = GREATEST(reserved_qty - $3::numeric, 0), updated_at = now()
				WHERE item_id = $1 AND warehouse_id = $2
			`, r.ItemID, r.WarehouseID, qtyStr(r.Rem)); err != nil {
				return shared.Internal("Gagal memperbarui reserved_qty saat melepas reservasi.", err)
			}
		}
	}
	return nil
}

// PostSalesOrder posts a sales order, enforces credit/discount/below-cost controls, and reserves stock.
func (s *Service) PostSalesOrder(ctx context.Context, actor *auth.Actor, id string, in SalesOrderPostInput, idempotencyKey string, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	if strings.TrimSpace(idempotencyKey) != "" {
		reqHash := hashRequest("sales_order.post", id, fmt.Sprintf("%d", in.Version))
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "sales_order.post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed && len(cached) > 0 {
			so, err := loadSalesOrderTx(ctx, tx, actor, id)
			return so, err
		}
	}

	so, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", so.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, so.BranchID, so.OwnerID); err != nil {
		return nil, err
	}
	if so.Status == "posted" {
		return so, nil
	}
	if so.Status != "draft" && so.Status != "approved" {
		return nil, shared.Conflict("Pesanan penjualan tidak dapat diposting pada status " + so.Status + ".")
	}
	if err := requireDraftApprovalFreeTx(ctx, tx, so.Status, "sales_order", so.BranchID, mustDec(so.GrandTotal)); err != nil {
		return nil, err
	}
	if in.Version > 0 && so.Version != in.Version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	grossSum := decimal.Zero
	lineDiscSum := decimal.Zero
	for i, ln := range so.Lines {
		qty := mustDec(ln.Qty)
		up := mustDec(ln.UnitPrice)
		dp := mustDec(ln.DiscountPercent)
		da := mustDec(ln.DiscountAmount)
		if err := validateSalesLineValues(i+1, qty, up, dp, da); err != nil {
			return nil, err
		}
		grossSum = grossSum.Add(shared.RoundMoney(qty.Mul(up)))
		lineDiscSum = lineDiscSum.Add(da)
	}
	if err := validateSalesDocDiscount(mustDec(so.DocDiscountPercent), mustDec(so.DocDiscountAmount), grossSum.Sub(lineDiscSum)); err != nil {
		return nil, err
	}

	// 1. Frozen customer check (SAL-29)
	cs, err := loadCustomerSettingTx(ctx, tx, so.CustomerID)
	if err != nil {
		return nil, err
	}
	if cs.Frozen {
		msg := "Pelanggan sedang dibekukan; pesanan tidak dapat diposting."
		if cs.FrozenReason != nil && *cs.FrozenReason != "" {
			msg += " Alasan: " + *cs.FrozenReason
		}
		return nil, shared.Conflict(msg)
	}

	// 2. Credit exposure check (SAL-10, AC-13, AC-43)
	exp, err := computeCreditExposureTx(ctx, tx, so.CustomerID, so.ID, so.BranchID, mustDec(so.GrandTotal))
	if err != nil {
		return nil, err
	}
	creditOverrideBy := ptrStr(so.CreditOverrideBy)
	creditOverrideReason := strings.TrimSpace(in.OverrideCreditReason)
	if creditOverrideReason == "" {
		creditOverrideReason = ptrStr(so.CreditOverrideReason)
	}
	creditWarning := ""
	if exp.Blocked {
		if creditOverrideReason != "" && canOverrideSalesControls(actor) {
			creditOverrideBy = actor.ID
			creditWarning = "Override kredit: " + exp.BlockReason
		} else {
			return nil, shared.Conflict(exp.BlockReason)
		}
	}

	// 3. Role discount limit check (SAL-04)
	ss, err := loadSalesSettingTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	maxDisc := mustDec(so.DocDiscountPercent)
	for _, ln := range so.Lines {
		d := mustDec(ln.DiscountPercent)
		if d.GreaterThan(maxDisc) {
			maxDisc = d
		}
		gross := mustDec(ln.Qty).Mul(mustDec(ln.UnitPrice))
		if gross.IsPositive() && mustDec(ln.DiscountAmount).IsPositive() {
			eff := mustDec(ln.DiscountAmount).Mul(decimal.NewFromInt(100)).DivRound(gross, 4)
			if eff.GreaterThan(maxDisc) {
				maxDisc = eff
			}
		}
	}
	discOverrideBy := ptrStr(so.DiscountOverrideBy)
	discOverrideReason := strings.TrimSpace(in.OverrideDiscountReason)
	if discOverrideReason == "" {
		discOverrideReason = ptrStr(so.DiscountOverrideReason)
	}
	if limit, ok := actorMaxDiscountLimit(actor, ss); ok && maxDisc.GreaterThan(limit) {
		if discOverrideReason != "" && canOverrideSalesControls(actor) {
			discOverrideBy = actor.ID
		} else {
			return nil, shared.Conflict(fmt.Sprintf("Diskon %s%% melebihi batas peran Anda (%s%%).", maxDisc.StringFixed(2), limit.StringFixed(2)))
		}
	}

	// 4. Below-cost check (SAL-27)
	priceOverrideBy := ptrStr(so.PriceOverrideBy)
	priceOverrideReason := strings.TrimSpace(in.OverridePriceReason)
	if priceOverrideReason == "" {
		priceOverrideReason = ptrStr(so.PriceOverrideReason)
	}
	priceWarning := ""
	if ss.BelowCostPolicy != "allow" {
		belowItems := []string{}
		for _, ln := range so.Lines {
			if ln.WarehouseID == nil || *ln.WarehouseID == "" {
				continue
			}
			var itemType string
			if err := tx.QueryRow(ctx, `SELECT item_type FROM item WHERE id = $1`, ln.ItemID).Scan(&itemType); err != nil || itemType != "stock" {
				continue
			}
			avgCost := getItemAvgCostTx(ctx, tx, ln.ItemID, *ln.WarehouseID)
			cf := mustDec(ln.ConversionFactor)
			if !cf.IsPositive() {
				cf = decimal.NewFromInt(1)
			}
			netBasePrice := mustDec(ln.LineSubtotal).DivRound(mustDec(ln.BaseQty), 6)
			if avgCost.IsPositive() && netBasePrice.LessThan(avgCost) {
				belowItems = append(belowItems, ln.ItemSKU)
			}
		}
		if len(belowItems) > 0 {
			msg := "Harga jual di bawah HPP untuk barang: " + strings.Join(belowItems, ", ") + "."
			if ss.BelowCostPolicy == "block" {
				if priceOverrideReason != "" && canOverrideSalesControls(actor) {
					priceOverrideBy = actor.ID
					priceWarning = msg
				} else {
					return nil, shared.Conflict(msg)
				}
			} else {
				priceWarning = msg
			}
		}
	}

	// 5. Assign document number & update status (A-31: number follows docDate, matching quotation)
	docNo := ptrStr(so.DocNumber)
	postingDate := defaultDate("")
	if docNo == "" {
		docNo, err = nextDocNumberTx(ctx, tx, "SO", so.BranchID, so.DocDate, "SO")
		if err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_order
		SET doc_number = $2, posting_date = $3::date, status = 'posted',
		    credit_override_by = $4, credit_override_reason = $5,
		    discount_override_by = $6, discount_override_reason = $7,
		    price_override_by = $8, price_override_reason = $9,
		    posted_by = $10, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docNo, postingDate,
		strPtr(creditOverrideBy), strPtr(creditOverrideReason),
		strPtr(discOverrideBy), strPtr(discOverrideReason),
		strPtr(priceOverrideBy), strPtr(priceOverrideReason),
		actor.ID); err != nil {
		return nil, shared.Internal("Gagal memposting pesanan penjualan.", err)
	}

	// 6. Reserve available stock (SAL-05, AC-07)
	if err := reserveOrderLinesTx(ctx, tx, so); err != nil {
		return nil, err
	}

	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	res.CreditWarning = creditWarning
	res.PriceWarning = priceWarning

	if err := system.WriteAuditTx(ctx, tx, actor, "sales_order.post", "sales_order", &id, &res.BranchID, so, res, "", meta); err != nil {
		return nil, err
	}
	if strings.TrimSpace(idempotencyKey) != "" {
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, marshalJSON(res)); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// CancelSalesOrder cancels an SO if no posted delivery note or invoice references it, and releases reservations.
func (s *Service) CancelSalesOrder(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "cancel"); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	so, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", so.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, so.BranchID, so.OwnerID); err != nil {
		return nil, err
	}
	if so.Status == "cancelled" {
		return nil, shared.Conflict("Pesanan penjualan sudah dibatalkan.")
	}
	if version > 0 && so.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	var dnCount, invCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM delivery_note WHERE sales_order_id = $1 AND status = 'posted'`, id).Scan(&dnCount); err != nil {
		return nil, shared.Internal("Gagal memeriksa surat jalan terkait pesanan.", err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM sales_invoice WHERE sales_order_id = $1 AND status = 'posted'`, id).Scan(&invCount); err != nil {
		return nil, shared.Internal("Gagal memeriksa faktur terkait pesanan.", err)
	}
	if dnCount > 0 || invCount > 0 {
		return nil, shared.Conflict("Pesanan penjualan tidak dapat dibatalkan karena sudah memiliki surat jalan atau faktur terposting.")
	}
	if err := releaseAllOrderReservationsTx(ctx, tx, id, "Pembatalan pesanan: "+reason); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_order
		SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(),
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan pesanan penjualan.", err)
	}
	expireApprovalRequestsTx(ctx, tx, "sales_order", id)
	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_order.cancel", "sales_order", &id, &res.BranchID, so, res, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// HoldSalesOrder toggles hold status on a sales order (SAL-29).
func (s *Service) HoldSalesOrder(ctx context.Context, actor *auth.Actor, id string, version int, hold bool, reason string, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "post"); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if hold && reason == "" {
		return nil, shared.BadRequest("Alasan penahanan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	so, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", so.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, so.BranchID, so.OwnerID); err != nil {
		return nil, err
	}
	if err := requireOwnerIfScoped(actor, ptrStr(so.OwnerID)); err != nil {
		return nil, err
	}
	if version > 0 && so.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_order SET is_held = $2, hold_reason = $3, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, hold, strPtr(reason)); err != nil {
		return nil, shared.Internal("Gagal memperbarui status tahan pesanan.", err)
	}
	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	action := "sales_order.unhold"
	if hold {
		action = "sales_order.hold"
	}
	if err := system.WriteAuditTx(ctx, tx, actor, action, "sales_order", &id, &res.BranchID, so, res, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// ShortCloseSalesOrder closes remaining undelivered quantity and releases active reservations (SAL-11).
func (s *Service) ShortCloseSalesOrder(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "post"); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan tutup pendek wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	so, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", so.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, so.BranchID, so.OwnerID); err != nil {
		return nil, err
	}
	if err := requireOwnerIfScoped(actor, ptrStr(so.OwnerID)); err != nil {
		return nil, err
	}
	if so.Status != "posted" {
		return nil, shared.Conflict("Hanya pesanan penjualan terposting yang dapat ditutup pendek.")
	}
	if version > 0 && so.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	if err := releaseAllOrderReservationsTx(ctx, tx, id, "Tutup pendek: "+reason); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_order_line
		SET qty_short_closed_base = GREATEST(base_qty - qty_delivered_base, 0),
		    shortage_base_qty = 0
		WHERE sales_order_id = $1
	`, id); err != nil {
		return nil, shared.Internal("Gagal memperbarui sisa tutup pendek baris pesanan.", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_order
		SET is_short_closed = true, short_close_reason = $2, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason); err != nil {
		return nil, shared.Internal("Gagal menutup pendek pesanan penjualan.", err)
	}
	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_order.short_close", "sales_order", &id, &res.BranchID, so, res, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// ReopenSalesOrder reopens a short-closed sales order.
func (s *Service) ReopenSalesOrder(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	so, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", so.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, so.BranchID, so.OwnerID); err != nil {
		return nil, err
	}
	if so.Status != "posted" || !so.IsShortClosed {
		return nil, shared.Conflict("Hanya pesanan penjualan yang ditutup pendek yang dapat dibuka kembali.")
	}
	if version > 0 && so.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_order_line SET qty_short_closed_base = 0 WHERE sales_order_id = $1
	`, id); err != nil {
		return nil, shared.Internal("Gagal membuka kembali baris pesanan.", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_order SET is_short_closed = false, short_close_reason = NULL, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id); err != nil {
		return nil, shared.Internal("Gagal membuka kembali pesanan penjualan.", err)
	}
	reloaded, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := reserveOrderLinesTx(ctx, tx, reloaded); err != nil {
		return nil, err
	}
	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_order.reopen", "sales_order", &id, &res.BranchID, so, res, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// ReviseSalesOrderLines revises quantities/prices on a posted SO while protecting delivered/invoiced quantities (SAL-22).
func (s *Service) ReviseSalesOrderLines(ctx context.Context, actor *auth.Actor, id string, in ReviseSalesOrderLinesInput, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "post"); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan revisi baris wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	so, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", so.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, so.BranchID, so.OwnerID); err != nil {
		return nil, err
	}
	if err := requireOwnerIfScoped(actor, ptrStr(so.OwnerID)); err != nil {
		return nil, err
	}
	if so.Status != "posted" {
		return nil, shared.Conflict("Revisi baris hanya untuk pesanan penjualan terposting.")
	}
	if in.Version > 0 && so.Version != in.Version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	comp, err := computeSalesLinesTx(ctx, tx, so.DocDate, so.DocDiscountPercent, so.DocDiscountAmount, in.Lines)
	if err != nil {
		return nil, err
	}
	if len(comp.Lines) < len(so.Lines) {
		for i := len(comp.Lines); i < len(so.Lines); i++ {
			if mustDec(so.Lines[i].QtyDeliveredBase).IsPositive() || mustDec(so.Lines[i].QtyInvoicedBase).IsPositive() {
				return nil, shared.Conflict(fmt.Sprintf("Baris %d tidak dapat dihapus karena sudah dikirim atau difakturkan.", so.Lines[i].LineNo))
			}
		}
	}
	for i, ln := range comp.Lines {
		if i < len(so.Lines) {
			old := so.Lines[i]
			deliv := mustDec(old.QtyDeliveredBase)
			inv := mustDec(old.QtyInvoicedBase)
			if ln.BaseQty.LessThan(deliv) {
				return nil, shared.Conflict(fmt.Sprintf("Jumlah baris %d (%s) tidak boleh kurang dari jumlah terkirim (%s).", i+1, qtyStr(ln.BaseQty), qtyStr(deliv)))
			}
			if ln.BaseQty.LessThan(inv) {
				return nil, shared.Conflict(fmt.Sprintf("Jumlah baris %d (%s) tidak boleh kurang dari jumlah difakturkan (%s).", i+1, qtyStr(ln.BaseQty), qtyStr(inv)))
			}
		}
	}

	// Re-check credit exposure for new total
	exp, err := computeCreditExposureTx(ctx, tx, so.CustomerID, so.ID, so.BranchID, comp.GrandTotal)
	if err != nil {
		return nil, err
	}
	if exp.Blocked && !canOverrideSalesControls(actor) {
		return nil, shared.Conflict(exp.BlockReason)
	}

	if err := releaseAllOrderReservationsTx(ctx, tx, id, "Revisi baris SO: "+reason); err != nil {
		return nil, err
	}
	for i, ln := range comp.Lines {
		if i < len(so.Lines) {
			oldID := so.Lines[i].ID
			if _, err := tx.Exec(ctx, `
				UPDATE sales_order_line
				SET item_id = $2, warehouse_id = $3, uom_id = $4, conversion_factor = $5::numeric,
				    qty = $6::numeric, base_qty = $7::numeric, unit_price = $8::numeric,
				    discount_percent = $9::numeric, discount_amount = $10::numeric, line_subtotal = $11::numeric,
				    tax_code_id = $12, tax_rate_id = $13, tax_rate_percent = $14::numeric,
				    tax_dpp_numerator = $15, tax_dpp_denominator = $16, tax_price_inclusive = $17,
				    tax_base = $18::numeric, tax_amount = $19::numeric, line_total = $20::numeric,
				    delivery_date = $21::date, notes = $22
				WHERE id = $1
			`, oldID, ln.ItemID, ln.WarehouseID, ln.UomID, ln.ConversionFactor.StringFixed(9),
				qtyStr(ln.Qty), qtyStr(ln.BaseQty), ln.UnitPrice.StringFixed(6),
				ln.DiscountPercent.StringFixed(4), moneyStr(ln.DiscountAmount), moneyStr(ln.LineSubtotal),
				strPtr(ln.Tax.TaxCodeID), strPtr(ln.Tax.TaxRateID), ln.Tax.RatePercent.StringFixed(4),
				ln.Tax.DPPNum, ln.Tax.DPPDen, ln.Tax.PriceInclusive,
				moneyStr(ln.Tax.TaxBase), moneyStr(ln.Tax.TaxAmount), moneyStr(ln.Tax.LineTotal),
				ln.DeliveryDate, ln.Notes); err != nil {
				return nil, shared.Internal("Gagal merevisi baris pesanan.", err)
			}
		} else {
			if _, err := tx.Exec(ctx, `
				INSERT INTO sales_order_line (
					id, sales_order_id, line_no, item_id, warehouse_id, uom_id,
					conversion_factor, qty, base_qty, unit_price,
					discount_percent, discount_amount, line_subtotal,
					tax_code_id, tax_rate_id, tax_rate_percent, tax_dpp_numerator, tax_dpp_denominator,
					tax_price_inclusive, tax_base, tax_amount, line_total, delivery_date, notes
				) VALUES (
					$1, $2, $3, $4, $5, $6,
					$7::numeric, $8::numeric, $9::numeric, $10::numeric,
					$11::numeric, $12::numeric, $13::numeric,
					$14, $15, $16::numeric, $17, $18,
					$19, $20::numeric, $21::numeric, $22::numeric, $23::date, $24
				)
			`, shared.NewID("sol"), id, ln.LineNo, ln.ItemID, ln.WarehouseID, ln.UomID,
				ln.ConversionFactor.StringFixed(9), qtyStr(ln.Qty), qtyStr(ln.BaseQty), ln.UnitPrice.StringFixed(6),
				ln.DiscountPercent.StringFixed(4), moneyStr(ln.DiscountAmount), moneyStr(ln.LineSubtotal),
				strPtr(ln.Tax.TaxCodeID), strPtr(ln.Tax.TaxRateID), ln.Tax.RatePercent.StringFixed(4), ln.Tax.DPPNum, ln.Tax.DPPDen,
				ln.Tax.PriceInclusive, moneyStr(ln.Tax.TaxBase), moneyStr(ln.Tax.TaxAmount), moneyStr(ln.Tax.LineTotal), ln.DeliveryDate, ln.Notes); err != nil {
				return nil, shared.Internal("Gagal menambah baris revisi pesanan.", err)
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_order
		SET subtotal = $2::numeric, discount_total = $3::numeric, tax_total = $4::numeric,
		    grand_total = $5::numeric, doc_discount_amount = $6::numeric, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, moneyStr(comp.Subtotal), moneyStr(comp.DiscountTotal), moneyStr(comp.TaxTotal), moneyStr(comp.GrandTotal), moneyStr(comp.DocDiscountAmount)); err != nil {
		return nil, shared.Internal("Gagal memperbarui total pesanan.", err)
	}
	reloaded, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := reserveOrderLinesTx(ctx, tx, reloaded); err != nil {
		return nil, err
	}
	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_order.revise_lines", "sales_order", &id, &res.BranchID, so, res, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// ReleaseSalesOrderReservations releases active reservations for a sales order or specific line.
func (s *Service) ReleaseSalesOrderReservations(ctx context.Context, actor *auth.Actor, id string, in ReleaseReservationInput, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "post"); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "Pelepasan reservasi manual"
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	so, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", so.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, so.BranchID, so.OwnerID); err != nil {
		return nil, err
	}
	if err := requireOwnerIfScoped(actor, ptrStr(so.OwnerID)); err != nil {
		return nil, err
	}
	if in.Version > 0 && so.Version != in.Version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	if strings.TrimSpace(in.LineID) == "" {
		if err := releaseAllOrderReservationsTx(ctx, tx, id, reason); err != nil {
			return nil, err
		}
	} else {
		rows, err := tx.Query(ctx, `
			SELECT id, item_id, warehouse_id, GREATEST(qty - qty_delivered, 0)::text
			FROM stock_reservation
			WHERE sales_order_line_id = $1 AND status = 'aktif'
			ORDER BY id ASC
			FOR UPDATE
		`, in.LineID)
		if err != nil {
			return nil, shared.Internal("Gagal membaca reservasi baris.", err)
		}
		type rr struct {
			ID, ItemID, WarehouseID string
			Rem                     decimal.Decimal
		}
		var list []rr
		for rows.Next() {
			var r rr
			var sRem string
			if err := rows.Scan(&r.ID, &r.ItemID, &r.WarehouseID, &sRem); err != nil {
				rows.Close()
				return nil, shared.Internal("Gagal memindai reservasi baris.", err)
			}
			r.Rem = mustDec(sRem)
			list = append(list, r)
		}
		rows.Close()

		toRelease := decimal.Zero
		if strings.TrimSpace(in.Qty) != "" {
			toRelease, err = parseStrictQty(in.Qty, "Jumlah")
			if err != nil || !toRelease.IsPositive() {
				return nil, shared.BadRequest("Jumlah harus lebih dari 0.")
			}
		}
		for _, r := range list {
			if !r.Rem.IsPositive() {
				continue
			}
			take := r.Rem
			if toRelease.IsPositive() && take.GreaterThan(toRelease) {
				take = toRelease
			}
			if take.Equal(r.Rem) {
				_, err = tx.Exec(ctx, `UPDATE stock_reservation SET status = 'dilepas', release_reason = $2, updated_at = now() WHERE id = $1`, r.ID, reason)
			} else {
				_, err = tx.Exec(ctx, `UPDATE stock_reservation SET qty = qty - $2::numeric, release_reason = $3, updated_at = now() WHERE id = $1`, r.ID, qtyStr(take), reason)
			}
			if err != nil {
				return nil, shared.Internal("Gagal memperbarui reservasi stok.", err)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE stock_balance SET reserved_qty = GREATEST(reserved_qty - $3::numeric, 0), updated_at = now()
				WHERE item_id = $1 AND warehouse_id = $2
			`, r.ItemID, r.WarehouseID, qtyStr(take)); err != nil {
				return nil, shared.Internal("Gagal memperbarui reserved_qty.", err)
			}
			if toRelease.IsPositive() {
				toRelease = toRelease.Sub(take)
				if !toRelease.IsPositive() {
					break
				}
			}
		}
	}
	res, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_order.release_reservations", "sales_order", &id, &res.BranchID, so, res, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// CopySalesOrder duplicates an existing sales order into a new draft.
func (s *Service) CopySalesOrder(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) (*SalesOrder, error) {
	if err := requirePerm(actor, "sales_orders", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	src, err := loadSalesOrderTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranchFor(actor, "sales_orders:view", src.BranchID); err != nil {
		return nil, err
	}
	if err := requireSalesOrderOwner(actor, src.BranchID, src.OwnerID); err != nil {
		return nil, err
	}
	lines := make([]SalesLineInput, 0, len(src.Lines))
	for _, ln := range src.Lines {
		lines = append(lines, SalesLineInput{
			ItemID:          ln.ItemID,
			WarehouseID:     ptrStr(ln.WarehouseID),
			UomID:           ln.UomID,
			Qty:             ln.Qty,
			UnitPrice:       ln.UnitPrice,
			DiscountPercent: ln.DiscountPercent,
			DiscountAmount:  ln.DiscountAmount,
			TaxCodeID:       ptrStr(ln.TaxCodeID),
			DeliveryDate:    ptrStr(ln.DeliveryDate),
			Notes:           ptrStr(ln.Notes),
		})
	}
	res, err := createSalesOrderTx(ctx, tx, actor, SalesOrderInput{
		BranchID:           src.BranchID,
		CustomerID:         src.CustomerID,
		DocDate:            defaultDate(""),
		DeliveryDate:       ptrStr(src.DeliveryDate),
		BillingAddressID:   ptrStr(src.BillingAddressID),
		ShippingAddressID:  ptrStr(src.ShippingAddressID),
		SalespersonID:      ptrStr(src.SalespersonID),
		PaymentTermID:      ptrStr(src.PaymentTermID),
		PriceListID:        ptrStr(src.PriceListID),
		TermsTemplateID:    ptrStr(src.TermsTemplateID),
		DocDiscountPercent: src.DocDiscountPercent,
		DocDiscountAmount:  src.DocDiscountAmount,
		Notes:              ptrStr(src.Notes),
		Lines:              lines,
	}, meta)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}
