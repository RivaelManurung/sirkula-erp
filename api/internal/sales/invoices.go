package sales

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

// SalesInvoiceFilter filters ListSalesInvoices queries.
type SalesInvoiceFilter struct {
	BranchID   string
	CustomerID string
	Status     string
	Query      string
	From       string
	To         string
	Limit      int
	Offset     int
	Filters    []shared.ListFilter
	SortBy     string
	SortDir    string
}

// SalesInvoiceLineInput represents a line when creating or updating a sales invoice.
type SalesInvoiceLineInput struct {
	SalesOrderLineID   string                      `json:"salesOrderLineId,omitempty"`
	DeliveryNoteLineID string                      `json:"deliveryNoteLineId,omitempty"`
	ItemID             string                      `json:"itemId"`
	WarehouseID        string                      `json:"warehouseId,omitempty"`
	RevenueAccountID   string                      `json:"revenueAccountId,omitempty"`
	UomID              string                      `json:"uomId"`
	Qty                string                      `json:"qty"`
	UnitPrice          string                      `json:"unitPrice"`
	DiscountPercent    string                      `json:"discountPercent,omitempty"`
	DiscountAmount     string                      `json:"discountAmount,omitempty"`
	TaxCodeID          string                      `json:"taxCodeId,omitempty"`
	ServicePeriodStart string                      `json:"servicePeriodStart,omitempty"`
	ServicePeriodEnd   string                      `json:"servicePeriodEnd,omitempty"`
	Allocations        []inventory.StockAllocation `json:"allocations,omitempty"`
	Notes              string                      `json:"notes,omitempty"`
}

// SalesInvoiceInput represents a sales invoice create/update payload (SAL-07, SAL-24).
type SalesInvoiceInput struct {
	BranchID            string                  `json:"branchId"`
	CustomerID          string                  `json:"customerId"`
	SalesOrderID        string                  `json:"salesOrderId,omitempty"`
	DeliveryNoteID      string                  `json:"deliveryNoteId,omitempty"`
	DeliveryNoteIDs     []string                `json:"deliveryNoteIds,omitempty"`
	DocDate             string                  `json:"docDate,omitempty"`
	PostingDate         string                  `json:"postingDate,omitempty"`
	DueDate             string                  `json:"dueDate,omitempty"`
	UpdateStock         bool                    `json:"updateStock,omitempty"`
	BillingAddressID    string                  `json:"billingAddressId,omitempty"`
	ShippingAddressID   string                  `json:"shippingAddressId,omitempty"`
	SalespersonID       string                  `json:"salespersonId,omitempty"`
	OwnerID             string                  `json:"ownerId,omitempty"`
	PaymentTermID       string                  `json:"paymentTermId,omitempty"`
	TermsTemplateID     string                  `json:"termsTemplateId,omitempty"`
	WithholdingTypeID   string                  `json:"withholdingTypeId,omitempty"`
	WithholdingAmount   string                  `json:"withholdingAmount,omitempty"`
	Currency            string                  `json:"currency,omitempty"`
	DocDiscountPercent  string                  `json:"docDiscountPercent,omitempty"`
	DocDiscountAmount   string                  `json:"docDiscountAmount,omitempty"`
	PriceOverrideReason string                  `json:"priceOverrideReason,omitempty"`
	Notes               string                  `json:"notes,omitempty"`
	Lines               []SalesInvoiceLineInput `json:"lines"`
}

// SalesInvoiceLine is a stored sales invoice line.
type SalesInvoiceLine struct {
	ID                 string  `json:"id"`
	LineNo             int     `json:"lineNo"`
	SalesOrderLineID   *string `json:"salesOrderLineId"`
	DeliveryNoteLineID *string `json:"deliveryNoteLineId"`
	ItemID             string  `json:"itemId"`
	ItemSKU            string  `json:"itemSku,omitempty"`
	ItemName           string  `json:"itemName,omitempty"`
	ItemType           string  `json:"itemType,omitempty"`
	WarehouseID        *string `json:"warehouseId"`
	WarehouseName      string  `json:"warehouseName,omitempty"`
	RevenueAccountID   *string `json:"revenueAccountId"`
	UomID              string  `json:"uomId"`
	UomName            string  `json:"uomName,omitempty"`
	ConversionFactor   string  `json:"conversionFactor"`
	Qty                string  `json:"qty"`
	BaseQty            string  `json:"baseQty"`
	QtyReturnedBase    string  `json:"qtyReturnedBase"`
	UnitPrice          string  `json:"unitPrice"`
	DiscountPercent    string  `json:"discountPercent"`
	DiscountAmount     string  `json:"discountAmount"`
	LineSubtotal       string  `json:"lineSubtotal"`
	TaxCodeID          *string `json:"taxCodeId"`
	TaxRateID          *string `json:"taxRateId"`
	TaxRatePercent     string  `json:"taxRatePercent"`
	TaxDPPNum          int     `json:"taxDppNumerator"`
	TaxDPPDen          int     `json:"taxDppDenominator"`
	TaxPriceInclusive  bool    `json:"taxPriceInclusive"`
	TaxBase            string  `json:"taxBase"`
	TaxAmount          string  `json:"taxAmount"`
	LineTotal          string  `json:"lineTotal"`
	UnitCostOut        string  `json:"unitCostOut,omitempty"`
	TotalCostOut       string  `json:"totalCostOut,omitempty"`
	ServicePeriodStart *string `json:"servicePeriodStart"`
	ServicePeriodEnd   *string `json:"servicePeriodEnd"`
	Notes              *string `json:"notes"`
}

// SalesInvoiceSchedule is a payment term installment on a sales invoice.
type SalesInvoiceSchedule struct {
	ID             string `json:"id"`
	Seq            int    `json:"seq"`
	DueDate        string `json:"dueDate"`
	PortionPercent string `json:"portionPercent"`
	Amount         string `json:"amount"`
}

// SalesInvoice is the full sales invoice DTO (SAL-07, SAL-24).
type SalesInvoice struct {
	ID                     string                 `json:"id"`
	DocNumber              *string                `json:"docNumber"`
	BranchID               string                 `json:"branchId"`
	BranchName             string                 `json:"branchName,omitempty"`
	CustomerID             string                 `json:"customerId"`
	CustomerCode           string                 `json:"customerCode,omitempty"`
	CustomerName           string                 `json:"customerName,omitempty"`
	SalesOrderID           *string                `json:"salesOrderId"`
	DeliveryNoteID         *string                `json:"deliveryNoteId"`
	AmendedFromID          *string                `json:"amendedFromId"`
	DocDate                string                 `json:"docDate"`
	PostingDate            string                 `json:"postingDate"`
	DueDate                *string                `json:"dueDate"`
	UpdateStock            bool                   `json:"updateStock"`
	BillingAddressID       *string                `json:"billingAddressId"`
	ShippingAddressID      *string                `json:"shippingAddressId"`
	SalespersonID          *string                `json:"salespersonId"`
	OwnerID                *string                `json:"ownerId"`
	PaymentTermID          *string                `json:"paymentTermId"`
	TermsTemplateID        *string                `json:"termsTemplateId"`
	TermsSnapshot          *string                `json:"termsSnapshot"`
	WithholdingTypeID      *string                `json:"withholdingTypeId"`
	WithholdingAmount      string                 `json:"withholdingAmount"`
	Currency               string                 `json:"currency"`
	Subtotal               string                 `json:"subtotal"`
	DocDiscountPercent     string                 `json:"docDiscountPercent"`
	DocDiscountAmount      string                 `json:"docDiscountAmount"`
	DiscountTotal          string                 `json:"discountTotal"`
	TaxTotal               string                 `json:"taxTotal"`
	GrandTotal             string                 `json:"grandTotal"`
	AmountReceivable       string                 `json:"amountReceivable"`
	PaidAmount             string                 `json:"paidAmount"`
	OutstandingAmount      string                 `json:"outstandingAmount"`
	PaymentStatus          string                 `json:"paymentStatus"`
	PaymentHold            bool                   `json:"paymentHold"`
	PaymentHoldReason      *string                `json:"paymentHoldReason"`
	PriceOverrideBy        *string                `json:"priceOverrideBy"`
	PriceOverrideReason    *string                `json:"priceOverrideReason"`
	JournalEntryID         *string                `json:"journalEntryId"`
	ReversalJournalEntryID *string                `json:"reversalJournalEntryId"`
	Status                 string                 `json:"status"`
	Version                int                    `json:"version"`
	PrintCount             int                    `json:"printCount"`
	Notes                  *string                `json:"notes"`
	CancelReason           *string                `json:"cancelReason"`
	CreatedBy              string                 `json:"createdBy"`
	PostedBy               *string                `json:"postedBy"`
	PostedAt               *time.Time             `json:"postedAt"`
	CancelledBy            *string                `json:"cancelledBy"`
	CancelledAt            *time.Time             `json:"cancelledAt"`
	CreatedAt              time.Time              `json:"createdAt"`
	UpdatedAt              time.Time              `json:"updatedAt"`
	Lines                  []SalesInvoiceLine     `json:"lines"`
	Schedules              []SalesInvoiceSchedule `json:"schedules"`
}

func stripInvoiceCosts(inv *SalesInvoice, actor *auth.Actor) {
	if canSeeCost(actor) || inv == nil {
		return
	}
	for i := range inv.Lines {
		inv.Lines[i].UnitCostOut = ""
		inv.Lines[i].TotalCostOut = ""
	}
}

func resolveSalesSeqPolicyTx(ctx context.Context, tx pgx.Tx, customerID string) (requireSO, requireDelivery bool) {
	requireSO = true
	requireDelivery = true
	_ = tx.QueryRow(ctx, `
		SELECT require_so_before_invoice, require_delivery_before_invoice
		FROM sales_setting WHERE id = 'default'
	`).Scan(&requireSO, &requireDelivery)

	var custSO, custDel *bool
	_ = tx.QueryRow(ctx, `
		SELECT require_so, require_delivery FROM customer_setting WHERE party_id = $1
	`, customerID).Scan(&custSO, &custDel)
	if custSO != nil {
		requireSO = *custSO
	}
	if custDel != nil {
		requireDelivery = *custDel
	}
	return requireSO, requireDelivery
}

type computedInvoiceLine struct {
	input            SalesInvoiceLineInput
	itemType         string
	conversionFactor decimal.Decimal
	qty              decimal.Decimal
	baseQty          decimal.Decimal
	unitPrice        decimal.Decimal
	discountPct      decimal.Decimal
	discountAmt      decimal.Decimal
	lineSubtotal     decimal.Decimal
	tax              taxSnapshot
	revenueAccountID string
}

func prepareSalesInvoiceLinesTx(ctx context.Context, tx pgx.Tx, in SalesInvoiceInput, docDate string) (
	lines []computedInvoiceLine,
	subtotal, docDiscPct, docDiscAmt, discountTotal, taxTotal, grandTotal decimal.Decimal,
	err error,
) {
	if len(in.Lines) == 0 {
		return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
			shared.BadRequest("Faktur penjualan wajib memiliki minimal 1 baris.")
	}
	if in.UpdateStock && (strings.TrimSpace(in.DeliveryNoteID) != "" || len(in.DeliveryNoteIDs) > 0) {
		return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
			shared.BadRequest("Faktur langsung potong stok tidak boleh merujuk surat jalan.")
	}

	requireSO, requireDelivery := resolveSalesSeqPolicyTx(ctx, tx, in.CustomerID)

	docDiscPct, err = parseOptionalMoney(in.DocDiscountPercent)
	if err != nil {
		return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
			shared.BadRequest("Persen diskon dokumen tidak valid.")
	}
	docDiscAmt, err = parseOptionalMoney(in.DocDiscountAmount)
	if err != nil {
		return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
			shared.BadRequest("Nominal diskon dokumen tidak valid.")
	}
	if docDiscPct.IsNegative() || docDiscPct.GreaterThan(decimal.NewFromInt(100)) {
		return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
			shared.BadRequest("Persen diskon dokumen harus antara 0 dan 100.")
	}
	if docDiscAmt.IsNegative() {
		return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
			shared.BadRequest("Nominal diskon dokumen tidak boleh negatif.")
	}

	lines = make([]computedInvoiceLine, 0, len(in.Lines))
	lineDiscTotal := decimal.Zero
	for i, l := range in.Lines {
		lineNo := i + 1
		l.ItemID = strings.TrimSpace(l.ItemID)
		l.UomID = strings.TrimSpace(l.UomID)
		if l.ItemID == "" {
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
				shared.BadRequest(fmt.Sprintf("Baris %d: barang wajib dipilih.", lineNo))
		}
		var itemType string
		if err := tx.QueryRow(ctx, `SELECT item_type FROM item WHERE id = $1 AND active = true`, l.ItemID).Scan(&itemType); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
					shared.BadRequest(fmt.Sprintf("Baris %d: barang tidak ditemukan atau nonaktif.", lineNo))
			}
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
				shared.Internal("Gagal membaca barang.", err)
		}

		// SAL-23, SAL-24, SAL-29 document sequence enforcement.
		if in.UpdateStock && strings.TrimSpace(l.DeliveryNoteLineID) != "" {
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
				shared.BadRequest(fmt.Sprintf("Baris %d: faktur langsung potong stok tidak boleh merujuk baris surat jalan.", lineNo))
		}
		if itemType == "stock" {
			if in.UpdateStock {
				if strings.TrimSpace(l.WarehouseID) == "" {
					return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
						shared.BadRequest(fmt.Sprintf("Baris %d: gudang wajib dipilih untuk faktur langsung potong stok.", lineNo))
				}
			} else {
				if requireSO && strings.TrimSpace(l.SalesOrderLineID) == "" && strings.TrimSpace(in.SalesOrderID) == "" {
					return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
						shared.BadRequest(fmt.Sprintf("Baris %d: pengaturan mewajibkan pesanan penjualan sebelum faktur.", lineNo))
				}
				if requireDelivery && strings.TrimSpace(l.DeliveryNoteLineID) == "" {
					return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
						shared.BadRequest(fmt.Sprintf("Baris %d: pengaturan mewajibkan surat jalan sebelum faktur.", lineNo))
				}
			}
		}

		qty, err := parseStrictQty(l.Qty, fmt.Sprintf("Jumlah pada baris %d", lineNo))
		if err != nil || !qty.IsPositive() {
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
				shared.BadRequest(fmt.Sprintf("Jumlah pada baris %d harus lebih dari 0.", lineNo))
		}
		unitPrice, err := shared.ParseMoney(l.UnitPrice)
		if err != nil || unitPrice.IsNegative() {
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
				shared.BadRequest(fmt.Sprintf("Baris %d: harga satuan tidak valid.", lineNo))
		}
		discPct, err := parseOptionalMoney(l.DiscountPercent)
		if err != nil || discPct.IsNegative() || discPct.GreaterThan(decimal.NewFromInt(100)) {
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
				shared.BadRequest(fmt.Sprintf("Baris %d: persen diskon harus 0-100.", lineNo))
		}
		discAmt, err := parseOptionalMoney(l.DiscountAmount)
		if err != nil || discAmt.IsNegative() {
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
				shared.BadRequest(fmt.Sprintf("Baris %d: nominal diskon tidak valid.", lineNo))
		}

		factor, err := resolveUomFactorTx(ctx, tx, l.ItemID, l.UomID)
		if err != nil {
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, err
		}
		baseQty := qty.Mul(factor).Round(6)
		gross := shared.RoundMoney(qty.Mul(unitPrice))
		// Persen menentukan nominal; nominal kiriman hanya dipakai bila persen nol.
		if discPct.IsPositive() {
			discAmt = shared.RoundMoney(gross.Mul(discPct).Div(decimal.NewFromInt(100)))
		}
		if discAmt.GreaterThan(gross) {
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
				shared.BadRequest(fmt.Sprintf("Baris %d: diskon melebihi nilai baris.", lineNo))
		}
		netLine := gross.Sub(discAmt)
		revAccID := strings.TrimSpace(l.RevenueAccountID)
		if revAccID == "" {
			revAccID, err = resolveItemRevenueAccountTx(ctx, tx, l.ItemID)
			if err != nil {
				return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, err
			}
		}

		subtotal = subtotal.Add(gross)
		lineDiscTotal = lineDiscTotal.Add(discAmt)
		lines = append(lines, computedInvoiceLine{
			input:            l,
			itemType:         itemType,
			conversionFactor: factor,
			qty:              qty,
			baseQty:          baseQty,
			unitPrice:        unitPrice,
			discountPct:      discPct,
			discountAmt:      discAmt,
			lineSubtotal:     netLine,
			revenueAccountID: revAccID,
		})
	}

	netAfterLineDisc := subtotal.Sub(lineDiscTotal)
	if docDiscPct.IsPositive() {
		docDiscAmt = shared.RoundMoney(netAfterLineDisc.Mul(docDiscPct).Div(decimal.NewFromInt(100)))
	}
	if docDiscAmt.GreaterThan(netAfterLineDisc) {
		return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero,
			shared.BadRequest("Diskon dokumen melebihi subtotal setelah diskon baris.")
	}
	// Pajak dihitung setelah bagian diskon dokumen, sama seperti pesanan penjualan.
	allocated := decimal.Zero
	for i := range lines {
		share := decimal.Zero
		if docDiscAmt.IsPositive() && netAfterLineDisc.IsPositive() {
			if i == len(lines)-1 {
				share = docDiscAmt.Sub(allocated)
			} else {
				share = shared.RoundMoney(docDiscAmt.Mul(lines[i].lineSubtotal).Div(netAfterLineDisc))
			}
			allocated = allocated.Add(share)
		}
		lines[i].tax, err = computeLineTaxTx(ctx, tx, lines[i].input.TaxCodeID, docDate, lines[i].lineSubtotal.Sub(share))
		if err != nil {
			return nil, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, err
		}
		taxTotal = taxTotal.Add(lines[i].tax.TaxAmount)
		// LineTotal sudah memperhitungkan harga yang termasuk pajak.
		grandTotal = grandTotal.Add(lines[i].tax.LineTotal)
	}
	discountTotal = lineDiscTotal.Add(docDiscAmt)
	grandTotal = shared.RoundMoney(grandTotal)
	return lines, subtotal, docDiscPct, docDiscAmt, discountTotal, taxTotal, grandTotal, nil
}

func invoiceDeliveryRefs(lines []computedInvoiceLine) []deliveryLineRef {
	var refs []deliveryLineRef
	for _, l := range lines {
		if id := strings.TrimSpace(l.input.DeliveryNoteLineID); id != "" {
			refs = append(refs, deliveryLineRef{id, l.input.ItemID, l.baseQty})
		}
	}
	return refs
}

func buildInvoiceScheduleTx(ctx context.Context, tx pgx.Tx, invoiceID, paymentTermID, docDate, explicitDue string, amountReceivable decimal.Decimal) (string, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM sales_invoice_schedule WHERE sales_invoice_id = $1`, invoiceID); err != nil {
		return "", shared.Internal("Gagal menghapus jadwal lama faktur.", err)
	}
	if strings.TrimSpace(paymentTermID) == "" {
		due := strings.TrimSpace(explicitDue)
		if due == "" {
			due = docDate
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO sales_invoice_schedule (id, sales_invoice_id, seq, due_date, portion_percent, amount)
			VALUES ($1, $2, 1, $3::date, 100.0000, $4::numeric)
		`, shared.NewID("sis"), invoiceID, due, moneyStr(amountReceivable)); err != nil {
			return "", shared.Internal("Gagal menyimpan jadwal faktur.", err)
		}
		return due, nil
	}

	rows, err := tx.Query(ctx, `
		SELECT line_no, portion_percent::text, days, base
		FROM payment_term_line
		WHERE payment_term_id = $1
		ORDER BY line_no ASC
	`, paymentTermID)
	if err != nil {
		return "", shared.Internal("Gagal membaca termin pembayaran.", err)
	}
	defer rows.Close()

	type termLine struct {
		lineNo  int
		portion decimal.Decimal
		days    int
		base    string
	}
	var tlines []termLine
	for rows.Next() {
		var tl termLine
		var pStr string
		if err := rows.Scan(&tl.lineNo, &pStr, &tl.days, &tl.base); err != nil {
			return "", shared.Internal("Gagal memindai termin pembayaran.", err)
		}
		tl.portion = mustDec(pStr)
		tlines = append(tlines, tl)
	}
	if err := rows.Err(); err != nil {
		return "", shared.Internal("Gagal membaca termin pembayaran.", err)
	}
	if len(tlines) == 0 {
		due := strings.TrimSpace(explicitDue)
		if due == "" {
			due = docDate
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO sales_invoice_schedule (id, sales_invoice_id, seq, due_date, portion_percent, amount)
			VALUES ($1, $2, 1, $3::date, 100.0000, $4::numeric)
		`, shared.NewID("sis"), invoiceID, due, moneyStr(amountReceivable))
		return due, err
	}

	baseDate, err := time.Parse("2006-01-02", docDate)
	if err != nil {
		baseDate = time.Now().UTC()
	}
	allocated := decimal.Zero
	maxDue := docDate
	for i, tl := range tlines {
		start := baseDate
		if tl.base == "end_of_month" {
			start = time.Date(baseDate.Year(), baseDate.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		}
		dueStr := start.AddDate(0, 0, tl.days).Format("2006-01-02")
		if dueStr > maxDue {
			maxDue = dueStr
		}
		amt := shared.RoundMoney(amountReceivable.Mul(tl.portion).Div(decimal.NewFromInt(100)))
		if i == len(tlines)-1 {
			amt = amountReceivable.Sub(allocated)
		}
		allocated = allocated.Add(amt)
		if _, err := tx.Exec(ctx, `
			INSERT INTO sales_invoice_schedule (id, sales_invoice_id, seq, due_date, portion_percent, amount)
			VALUES ($1, $2, $3, $4::date, $5::numeric, $6::numeric)
		`, shared.NewID("sis"), invoiceID, i+1, dueStr, tl.portion.StringFixed(4), moneyStr(amt)); err != nil {
			return "", shared.Internal("Gagal menyimpan jadwal termin faktur.", err)
		}
	}
	return maxDue, nil
}

// ListSalesInvoices lists sales invoices scoped to actor branches and ownership (SAL-07).
func (s *Service) ListSalesInvoices(ctx context.Context, actor *auth.Actor, f SalesInvoiceFilter) ([]SalesInvoice, int, error) {
	if err := requirePerm(actor, "invoices_payments", "view"); err != nil {
		return nil, 0, err
	}
	if f.BranchID != "" {
		if err := requireBranch(actor, f.BranchID); err != nil {
			return nil, 0, err
		}
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := `WHERE si.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if isOwnerScoped(actor) {
		where += fmt.Sprintf(" AND si.owner_id = $%d", idx)
		args = append(args, actor.ID)
		idx++
	}
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND si.branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.CustomerID != "" {
		where += fmt.Sprintf(" AND si.customer_id = $%d", idx)
		args = append(args, f.CustomerID)
		idx++
	}
	if f.Status != "" {
		where += fmt.Sprintf(" AND si.status = $%d", idx)
		args = append(args, f.Status)
		idx++
	}
	if f.From != "" {
		where += fmt.Sprintf(" AND si.posting_date >= $%d::date", idx)
		args = append(args, f.From)
		idx++
	}
	if f.To != "" {
		where += fmt.Sprintf(" AND si.posting_date <= $%d::date", idx)
		args = append(args, f.To)
		idx++
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where += fmt.Sprintf(" AND (COALESCE(si.doc_number,'') ILIKE $%d OR COALESCE(p.name,'') ILIKE $%d)", idx, idx)
		args = append(args, "%"+q+"%")
		idx++
	}
	extraSQL, extraArgs, nextIdx, err := shared.BuildFilterSQL(f.Filters, map[string]shared.FilterFieldSpec{
		"docNumber":  {Column: "si.doc_number", Type: shared.FieldText},
		"status":     {Column: "si.status", Type: shared.FieldText},
		"branchId":   {Column: "si.branch_id", Type: shared.FieldText},
		"customerId": {Column: "si.customer_id", Type: shared.FieldText},
		"docDate":    {Column: "si.doc_date", Type: shared.FieldDate},
		"dueDate":    {Column: "si.due_date", Type: shared.FieldDate},
		"grandTotal": {Column: "si.grand_total", Type: shared.FieldNumeric},
		"createdAt":  {Column: "si.created_at", Type: shared.FieldTimestamp},
		"updatedAt":  {Column: "si.updated_at", Type: shared.FieldTimestamp},
	}, idx)
	if err != nil {
		return nil, 0, err
	}
	where += extraSQL
	args = append(args, extraArgs...)
	idx = nextIdx
	orderSQL, err := shared.BuildSortSQL(f.SortBy, f.SortDir, map[string]string{
		"docNumber":  "si.doc_number",
		"docDate":    "si.doc_date",
		"dueDate":    "si.due_date",
		"status":     "si.status",
		"grandTotal": "si.grand_total",
		"createdAt":  "si.created_at",
		"updatedAt":  "si.updated_at",
	}, "si.posting_date DESC, si.created_at DESC")
	if err != nil {
		return nil, 0, err
	}

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoice si LEFT JOIN party p ON p.id = si.customer_id `+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung faktur penjualan.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT si.id, si.doc_number, si.branch_id, COALESCE(b.name,''), si.customer_id, COALESCE(p.code,''), COALESCE(p.name,''),
		       si.sales_order_id, si.delivery_note_id, si.amended_from_id,
		       si.doc_date::text, si.posting_date::text, si.due_date::text, si.update_stock,
		       si.billing_address_id, si.shipping_address_id, si.salesperson_id, si.owner_id,
		       si.payment_term_id, si.terms_template_id, si.terms_snapshot,
		       si.withholding_type_id, si.withholding_amount::text, si.currency,
		       si.subtotal::text, si.doc_discount_percent::text, si.doc_discount_amount::text,
		       si.discount_total::text, si.tax_total::text, si.grand_total::text, si.amount_receivable::text,
		       si.payment_hold, si.payment_hold_reason, si.price_override_by, si.price_override_reason,
		       si.journal_entry_id, si.reversal_journal_entry_id, si.status, si.version, si.print_count,
		       si.notes, si.cancel_reason, si.created_by, si.posted_by, si.posted_at, si.cancelled_by, si.cancelled_at,
		       si.created_at, si.updated_at,
		       COALESCE((SELECT sum(o.amount) FROM open_item_entry o WHERE o.kind='receivable' AND o.target_type='sales_invoice' AND o.target_id=si.id), 0)::text
		FROM sales_invoice si
		LEFT JOIN branch b ON b.id = si.branch_id
		LEFT JOIN party p ON p.id = si.customer_id
		%s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, where, orderSQL, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar faktur penjualan.", err)
	}
	defer rows.Close()

	out := []SalesInvoice{}
	for rows.Next() {
		var inv SalesInvoice
		var oiBalStr string
		if err := rows.Scan(
			&inv.ID, &inv.DocNumber, &inv.BranchID, &inv.BranchName, &inv.CustomerID, &inv.CustomerCode, &inv.CustomerName,
			&inv.SalesOrderID, &inv.DeliveryNoteID, &inv.AmendedFromID,
			&inv.DocDate, &inv.PostingDate, &inv.DueDate, &inv.UpdateStock,
			&inv.BillingAddressID, &inv.ShippingAddressID, &inv.SalespersonID, &inv.OwnerID,
			&inv.PaymentTermID, &inv.TermsTemplateID, &inv.TermsSnapshot,
			&inv.WithholdingTypeID, &inv.WithholdingAmount, &inv.Currency,
			&inv.Subtotal, &inv.DocDiscountPercent, &inv.DocDiscountAmount,
			&inv.DiscountTotal, &inv.TaxTotal, &inv.GrandTotal, &inv.AmountReceivable,
			&inv.PaymentHold, &inv.PaymentHoldReason, &inv.PriceOverrideBy, &inv.PriceOverrideReason,
			&inv.JournalEntryID, &inv.ReversalJournalEntryID, &inv.Status, &inv.Version, &inv.PrintCount,
			&inv.Notes, &inv.CancelReason, &inv.CreatedBy, &inv.PostedBy, &inv.PostedAt, &inv.CancelledBy, &inv.CancelledAt,
			&inv.CreatedAt, &inv.UpdatedAt, &oiBalStr,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai faktur penjualan.", err)
		}
		recv := mustDec(inv.AmountReceivable)
		outstanding := decimal.Zero
		if inv.Status == "posted" {
			outstanding = mustDec(oiBalStr)
			if outstanding.IsNegative() {
				outstanding = decimal.Zero
			}
		}
		paid := recv.Sub(outstanding)
		if paid.IsNegative() {
			paid = decimal.Zero
		}
		inv.OutstandingAmount = moneyStr(outstanding)
		inv.PaidAmount = moneyStr(paid)
		inv.PaymentStatus = getPaymentStatus(recv, paid)
		if inv.Status != "posted" {
			inv.PaymentStatus = "belum"
		}
		out = append(out, inv)
	}
	return out, total, rows.Err()
}

// GetSalesInvoice returns one sales invoice with lines and schedules.
func (s *Service) GetSalesInvoice(ctx context.Context, actor *auth.Actor, id string) (*SalesInvoice, error) {
	if err := requirePerm(actor, "invoices_payments", "view"); err != nil {
		return nil, err
	}
	var inv SalesInvoice
	var oiBalStr string
	err := s.pool.QueryRow(ctx, `
		SELECT si.id, si.doc_number, si.branch_id, COALESCE(b.name,''), si.customer_id, COALESCE(p.code,''), COALESCE(p.name,''),
		       si.sales_order_id, si.delivery_note_id, si.amended_from_id,
		       si.doc_date::text, si.posting_date::text, si.due_date::text, si.update_stock,
		       si.billing_address_id, si.shipping_address_id, si.salesperson_id, si.owner_id,
		       si.payment_term_id, si.terms_template_id, si.terms_snapshot,
		       si.withholding_type_id, si.withholding_amount::text, si.currency,
		       si.subtotal::text, si.doc_discount_percent::text, si.doc_discount_amount::text,
		       si.discount_total::text, si.tax_total::text, si.grand_total::text, si.amount_receivable::text,
		       si.payment_hold, si.payment_hold_reason, si.price_override_by, si.price_override_reason,
		       si.journal_entry_id, si.reversal_journal_entry_id, si.status, si.version, si.print_count,
		       si.notes, si.cancel_reason, si.created_by, si.posted_by, si.posted_at, si.cancelled_by, si.cancelled_at,
		       si.created_at, si.updated_at,
		       COALESCE((SELECT sum(o.amount) FROM open_item_entry o WHERE o.kind='receivable' AND o.target_type='sales_invoice' AND o.target_id=si.id), 0)::text
		FROM sales_invoice si
		LEFT JOIN branch b ON b.id = si.branch_id
		LEFT JOIN party p ON p.id = si.customer_id
		WHERE si.id = $1
	`, id).Scan(
		&inv.ID, &inv.DocNumber, &inv.BranchID, &inv.BranchName, &inv.CustomerID, &inv.CustomerCode, &inv.CustomerName,
		&inv.SalesOrderID, &inv.DeliveryNoteID, &inv.AmendedFromID,
		&inv.DocDate, &inv.PostingDate, &inv.DueDate, &inv.UpdateStock,
		&inv.BillingAddressID, &inv.ShippingAddressID, &inv.SalespersonID, &inv.OwnerID,
		&inv.PaymentTermID, &inv.TermsTemplateID, &inv.TermsSnapshot,
		&inv.WithholdingTypeID, &inv.WithholdingAmount, &inv.Currency,
		&inv.Subtotal, &inv.DocDiscountPercent, &inv.DocDiscountAmount,
		&inv.DiscountTotal, &inv.TaxTotal, &inv.GrandTotal, &inv.AmountReceivable,
		&inv.PaymentHold, &inv.PaymentHoldReason, &inv.PriceOverrideBy, &inv.PriceOverrideReason,
		&inv.JournalEntryID, &inv.ReversalJournalEntryID, &inv.Status, &inv.Version, &inv.PrintCount,
		&inv.Notes, &inv.CancelReason, &inv.CreatedBy, &inv.PostedBy, &inv.PostedAt, &inv.CancelledBy, &inv.CancelledAt,
		&inv.CreatedAt, &inv.UpdatedAt, &oiBalStr,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Faktur penjualan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca faktur penjualan.", err)
	}
	if err := requireBranch(actor, inv.BranchID); err != nil {
		return nil, err
	}
	if isOwnerScoped(actor) && ptrStr(inv.OwnerID) != actor.ID {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke faktur penjualan ini.")
	}

	recv := mustDec(inv.AmountReceivable)
	outstanding := decimal.Zero
	if inv.Status == "posted" {
		outstanding = mustDec(oiBalStr)
		if outstanding.IsNegative() {
			outstanding = decimal.Zero
		}
	}
	paid := recv.Sub(outstanding)
	if paid.IsNegative() {
		paid = decimal.Zero
	}
	inv.OutstandingAmount = moneyStr(outstanding)
	inv.PaidAmount = moneyStr(paid)
	inv.PaymentStatus = getPaymentStatus(recv, paid)
	if inv.Status != "posted" {
		inv.PaymentStatus = "belum"
	}

	// Lines
	lrows, err := s.pool.Query(ctx, `
		SELECT l.id, l.line_no, l.sales_order_line_id, l.delivery_note_line_id,
		       l.item_id, COALESCE(i.sku,''), COALESCE(i.name,''), COALESCE(i.item_type,''),
		       l.warehouse_id, COALESCE(w.name,''), l.revenue_account_id,
		       l.uom_id, COALESCE(u.name,''), l.conversion_factor::text,
		       l.qty::text, l.base_qty::text, l.qty_returned_base::text,
		       l.unit_price::text, l.discount_percent::text, l.discount_amount::text, l.line_subtotal::text,
		       l.tax_code_id, l.tax_rate_id, l.tax_rate_percent::text,
		       l.tax_dpp_numerator, l.tax_dpp_denominator, l.tax_price_inclusive,
		       l.tax_base::text, l.tax_amount::text, l.line_total::text,
		       l.unit_cost_out::text, l.total_cost_out::text,
		       l.service_period_start::text, l.service_period_end::text, l.notes
		FROM sales_invoice_line l
		LEFT JOIN item i ON i.id = l.item_id
		LEFT JOIN warehouse w ON w.id = l.warehouse_id
		LEFT JOIN uom u ON u.id = l.uom_id
		WHERE l.sales_invoice_id = $1
		ORDER BY l.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris faktur penjualan.", err)
	}
	defer lrows.Close()
	inv.Lines = []SalesInvoiceLine{}
	for lrows.Next() {
		var l SalesInvoiceLine
		if err := lrows.Scan(
			&l.ID, &l.LineNo, &l.SalesOrderLineID, &l.DeliveryNoteLineID,
			&l.ItemID, &l.ItemSKU, &l.ItemName, &l.ItemType,
			&l.WarehouseID, &l.WarehouseName, &l.RevenueAccountID,
			&l.UomID, &l.UomName, &l.ConversionFactor,
			&l.Qty, &l.BaseQty, &l.QtyReturnedBase,
			&l.UnitPrice, &l.DiscountPercent, &l.DiscountAmount, &l.LineSubtotal,
			&l.TaxCodeID, &l.TaxRateID, &l.TaxRatePercent,
			&l.TaxDPPNum, &l.TaxDPPDen, &l.TaxPriceInclusive,
			&l.TaxBase, &l.TaxAmount, &l.LineTotal,
			&l.UnitCostOut, &l.TotalCostOut,
			&l.ServicePeriodStart, &l.ServicePeriodEnd, &l.Notes,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris faktur penjualan.", err)
		}
		inv.Lines = append(inv.Lines, l)
	}

	// Schedules
	srows, err := s.pool.Query(ctx, `
		SELECT id, seq, due_date::text, portion_percent::text, amount::text
		FROM sales_invoice_schedule
		WHERE sales_invoice_id = $1
		ORDER BY seq ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca jadwal faktur penjualan.", err)
	}
	defer srows.Close()
	inv.Schedules = []SalesInvoiceSchedule{}
	for srows.Next() {
		var sc SalesInvoiceSchedule
		if err := srows.Scan(&sc.ID, &sc.Seq, &sc.DueDate, &sc.PortionPercent, &sc.Amount); err != nil {
			return nil, shared.Internal("Gagal memindai jadwal faktur penjualan.", err)
		}
		inv.Schedules = append(inv.Schedules, sc)
	}

	stripInvoiceCosts(&inv, actor)
	return &inv, nil
}

// CreateSalesInvoice creates a draft sales invoice (SAL-07, SAL-24).
func (s *Service) CreateSalesInvoice(ctx context.Context, actor *auth.Actor, in SalesInvoiceInput, meta system.AuditMeta) (*SalesInvoice, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.CustomerID = strings.TrimSpace(in.CustomerID)
	if in.BranchID == "" || in.CustomerID == "" {
		return nil, shared.BadRequest("Cabang dan pelanggan wajib diisi.")
	}
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	postingDate := defaultDate(in.PostingDate)
	if !validDate(docDate) || !validDate(postingDate) {
		return nil, shared.BadRequest("Format tanggal tidak valid.")
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "IDR"
	}
	ownerID := strings.TrimSpace(in.OwnerID)
	if ownerID == "" {
		ownerID = actor.ID
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	lines, subtotal, docDiscPct, docDiscAmt, discTotal, taxTotal, grandTotal, err := prepareSalesInvoiceLinesTx(ctx, tx, in, docDate)
	if err != nil {
		return nil, err
	}
	if err := checkDeliveryInvoiceTx(ctx, tx, in.BranchID, in.CustomerID, invoiceDeliveryRefs(lines)); err != nil {
		return nil, err
	}
	whtAmt, err := parseOptionalMoney(in.WithholdingAmount)
	if err != nil || whtAmt.IsNegative() || whtAmt.GreaterThan(grandTotal) {
		return nil, shared.BadRequest("Nominal potongan PPh tidak valid.")
	}
	amountReceivable := grandTotal.Sub(whtAmt)
	termsSnap, err := loadTermsSnapshotTx(ctx, tx, in.TermsTemplateID)
	if err != nil {
		return nil, err
	}

	dnID := strings.TrimSpace(in.DeliveryNoteID)
	if dnID == "" && len(in.DeliveryNoteIDs) > 0 {
		dnID = strings.TrimSpace(in.DeliveryNoteIDs[0])
	}
	id := shared.NewID("si")
	_, err = tx.Exec(ctx, `
		INSERT INTO sales_invoice (
			id, branch_id, customer_id, sales_order_id, delivery_note_id,
			doc_date, posting_date, due_date, update_stock,
			billing_address_id, shipping_address_id, salesperson_id, owner_id,
			payment_term_id, terms_template_id, terms_snapshot,
			withholding_type_id, withholding_amount, currency,
			subtotal, doc_discount_percent, doc_discount_amount, discount_total,
			tax_total, grand_total, amount_receivable,
			price_override_reason, notes, status, version, created_by
		) VALUES (
			$1, $2, $3, $4, $5,
			$6::date, $7::date, $8::date, $9,
			$10, $11, $12, $13,
			$14, $15, $16,
			$17, $18::numeric, $19,
			$20::numeric, $21::numeric, $22::numeric, $23::numeric,
			$24::numeric, $25::numeric, $26::numeric,
			$27, $28, 'draft', 1, $29
		)
	`, id, in.BranchID, in.CustomerID, strPtr(in.SalesOrderID), strPtr(dnID),
		docDate, postingDate, strPtr(in.DueDate), in.UpdateStock,
		strPtr(in.BillingAddressID), strPtr(in.ShippingAddressID), strPtr(in.SalespersonID), strPtr(ownerID),
		strPtr(in.PaymentTermID), strPtr(in.TermsTemplateID), strPtr(termsSnap),
		strPtr(in.WithholdingTypeID), moneyStr(whtAmt), currency,
		moneyStr(subtotal), docDiscPct.StringFixed(4), moneyStr(docDiscAmt), moneyStr(discTotal),
		moneyStr(taxTotal), moneyStr(grandTotal), moneyStr(amountReceivable),
		strPtr(in.PriceOverrideReason), strPtr(in.Notes), actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan faktur penjualan.", err)
	}

	for i, cl := range lines {
		lineID := shared.NewID("sil")
		_, err = tx.Exec(ctx, `
			INSERT INTO sales_invoice_line (
				id, sales_invoice_id, line_no, sales_order_line_id, delivery_note_line_id,
				item_id, warehouse_id, revenue_account_id, uom_id, conversion_factor,
				qty, base_qty, unit_price, discount_percent, discount_amount, line_subtotal,
				tax_code_id, tax_rate_id, tax_rate_percent, tax_dpp_numerator, tax_dpp_denominator,
				tax_price_inclusive, tax_base, tax_amount, line_total,
				service_period_start, service_period_end, notes
			) VALUES (
				$1, $2, $3, $4, $5,
				$6, $7, $8, $9, $10::numeric,
				$11::numeric, $12::numeric, $13::numeric, $14::numeric, $15::numeric, $16::numeric,
				$17, $18, $19::numeric, $20, $21,
				$22, $23::numeric, $24::numeric, $25::numeric,
				$26::date, $27::date, $28
			)
		`, lineID, id, i+1, strPtr(cl.input.SalesOrderLineID), strPtr(cl.input.DeliveryNoteLineID),
			cl.input.ItemID, strPtr(cl.input.WarehouseID), strPtr(cl.revenueAccountID), cl.input.UomID, cl.conversionFactor.StringFixed(9),
			qtyStr(cl.qty), qtyStr(cl.baseQty), cl.unitPrice.StringFixed(6), cl.discountPct.StringFixed(4), moneyStr(cl.discountAmt), moneyStr(cl.lineSubtotal),
			strPtr(cl.tax.TaxCodeID), strPtr(cl.tax.TaxRateID), cl.tax.RatePercent.StringFixed(4), cl.tax.DPPNum, cl.tax.DPPDen,
			cl.tax.PriceInclusive, moneyStr(cl.tax.TaxBase), moneyStr(cl.tax.TaxAmount), moneyStr(cl.tax.LineTotal),
			strPtr(cl.input.ServicePeriodStart), strPtr(cl.input.ServicePeriodEnd), strPtr(cl.input.Notes))
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris faktur penjualan.", err)
		}
	}

	dueDate, err := buildInvoiceScheduleTx(ctx, tx, id, in.PaymentTermID, docDate, in.DueDate, amountReceivable)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice SET due_date = $2::date WHERE id = $1`, id, dueDate); err != nil {
		return nil, shared.Internal("Gagal memperbarui tanggal jatuh tempo faktur.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_invoice_create", "sales_invoice", &id, &in.BranchID, nil, map[string]any{"id": id, "grandTotal": moneyStr(grandTotal)}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit faktur penjualan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesInvoice(ctx, actor, id)
}

// UpdateSalesInvoice updates a draft sales invoice.
func (s *Service) UpdateSalesInvoice(ctx context.Context, actor *auth.Actor, id string, version int, in SalesInvoiceInput, meta system.AuditMeta) (*SalesInvoice, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID, status string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, status, version FROM sales_invoice WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Faktur penjualan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci faktur penjualan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Faktur penjualan telah diubah pengguna lain. Muat ulang halaman.")
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya faktur penjualan berstatus draft yang dapat diubah.")
	}
	if in.CustomerID == "" {
		return nil, shared.BadRequest("Pelanggan wajib diisi.")
	}
	docDate := defaultDate(in.DocDate)
	postingDate := defaultDate(in.PostingDate)
	if !validDate(docDate) || !validDate(postingDate) {
		return nil, shared.BadRequest("Format tanggal tidak valid.")
	}
	lines, subtotal, docDiscPct, docDiscAmt, discTotal, taxTotal, grandTotal, err := prepareSalesInvoiceLinesTx(ctx, tx, in, docDate)
	if err != nil {
		return nil, err
	}
	if err := checkDeliveryInvoiceTx(ctx, tx, branchID, in.CustomerID, invoiceDeliveryRefs(lines)); err != nil {
		return nil, err
	}
	whtAmt, err := parseOptionalMoney(in.WithholdingAmount)
	if err != nil || whtAmt.IsNegative() || whtAmt.GreaterThan(grandTotal) {
		return nil, shared.BadRequest("Nominal potongan PPh tidak valid.")
	}
	amountReceivable := grandTotal.Sub(whtAmt)
	termsSnap, err := loadTermsSnapshotTx(ctx, tx, in.TermsTemplateID)
	if err != nil {
		return nil, err
	}
	dnID := strings.TrimSpace(in.DeliveryNoteID)
	if dnID == "" && len(in.DeliveryNoteIDs) > 0 {
		dnID = strings.TrimSpace(in.DeliveryNoteIDs[0])
	}

	if _, err := tx.Exec(ctx, `
		UPDATE sales_invoice SET
			customer_id=$2, sales_order_id=$3, delivery_note_id=$4,
			doc_date=$5::date, posting_date=$6::date, update_stock=$7,
			billing_address_id=$8, shipping_address_id=$9, salesperson_id=$10,
			payment_term_id=$11, terms_template_id=$12, terms_snapshot=$13,
			withholding_type_id=$14, withholding_amount=$15::numeric,
			subtotal=$16::numeric, doc_discount_percent=$17::numeric, doc_discount_amount=$18::numeric,
			discount_total=$19::numeric, tax_total=$20::numeric, grand_total=$21::numeric, amount_receivable=$22::numeric,
			price_override_reason=$23, notes=$24, version=version+1, updated_at=now()
		WHERE id=$1
	`, id, in.CustomerID, strPtr(in.SalesOrderID), strPtr(dnID),
		docDate, postingDate, in.UpdateStock,
		strPtr(in.BillingAddressID), strPtr(in.ShippingAddressID), strPtr(in.SalespersonID),
		strPtr(in.PaymentTermID), strPtr(in.TermsTemplateID), strPtr(termsSnap),
		strPtr(in.WithholdingTypeID), moneyStr(whtAmt),
		moneyStr(subtotal), docDiscPct.StringFixed(4), moneyStr(docDiscAmt),
		moneyStr(discTotal), moneyStr(taxTotal), moneyStr(grandTotal), moneyStr(amountReceivable),
		strPtr(in.PriceOverrideReason), strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui faktur penjualan.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sales_invoice_line WHERE sales_invoice_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal memperbarui baris faktur penjualan.", err)
	}
	for i, cl := range lines {
		_, err = tx.Exec(ctx, `
			INSERT INTO sales_invoice_line (
				id, sales_invoice_id, line_no, sales_order_line_id, delivery_note_line_id,
				item_id, warehouse_id, revenue_account_id, uom_id, conversion_factor,
				qty, base_qty, unit_price, discount_percent, discount_amount, line_subtotal,
				tax_code_id, tax_rate_id, tax_rate_percent, tax_dpp_numerator, tax_dpp_denominator,
				tax_price_inclusive, tax_base, tax_amount, line_total,
				service_period_start, service_period_end, notes
			) VALUES (
				$1, $2, $3, $4, $5,
				$6, $7, $8, $9, $10::numeric,
				$11::numeric, $12::numeric, $13::numeric, $14::numeric, $15::numeric, $16::numeric,
				$17, $18, $19::numeric, $20, $21,
				$22, $23::numeric, $24::numeric, $25::numeric,
				$26::date, $27::date, $28
			)
		`, shared.NewID("sil"), id, i+1, strPtr(cl.input.SalesOrderLineID), strPtr(cl.input.DeliveryNoteLineID),
			cl.input.ItemID, strPtr(cl.input.WarehouseID), strPtr(cl.revenueAccountID), cl.input.UomID, cl.conversionFactor.StringFixed(9),
			qtyStr(cl.qty), qtyStr(cl.baseQty), cl.unitPrice.StringFixed(6), cl.discountPct.StringFixed(4), moneyStr(cl.discountAmt), moneyStr(cl.lineSubtotal),
			strPtr(cl.tax.TaxCodeID), strPtr(cl.tax.TaxRateID), cl.tax.RatePercent.StringFixed(4), cl.tax.DPPNum, cl.tax.DPPDen,
			cl.tax.PriceInclusive, moneyStr(cl.tax.TaxBase), moneyStr(cl.tax.TaxAmount), moneyStr(cl.tax.LineTotal),
			strPtr(cl.input.ServicePeriodStart), strPtr(cl.input.ServicePeriodEnd), strPtr(cl.input.Notes))
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan ulang baris faktur penjualan.", err)
		}
	}
	dueDate, err := buildInvoiceScheduleTx(ctx, tx, id, in.PaymentTermID, docDate, in.DueDate, amountReceivable)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice SET due_date = $2::date WHERE id = $1`, id, dueDate); err != nil {
		return nil, shared.Internal("Gagal memperbarui jatuh tempo faktur.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_invoice_update", "sales_invoice", &id, &branchID, nil, map[string]any{"grandTotal": moneyStr(grandTotal)}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesInvoice(ctx, actor, id)
}

// SubmitSalesInvoice submits a draft invoice for approval if required, otherwise marks approved.
func (s *Service) SubmitSalesInvoice(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*SalesInvoice, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID, status, grandStr string
	var docNum *string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, status, version, grand_total::text, doc_number FROM sales_invoice WHERE id = $1 FOR UPDATE`, id).
		Scan(&branchID, &status, &curVer, &grandStr, &docNum)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Faktur penjualan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci faktur penjualan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Faktur penjualan telah diubah pengguna lain.")
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya faktur penjualan draft yang dapat diajukan.")
	}
	grand := mustDec(grandStr)
	req, ruleID, roleID, err := checkApprovalRequiredTx(ctx, tx, "sales_invoice", branchID, grand)
	if err != nil {
		return nil, err
	}
	nextStatus := "approved"
	if req {
		nextStatus = "pending_approval"
		if _, err := createApprovalRequestTx(ctx, tx, actor, "sales_invoice", id, ptrStr(docNum), branchID, ruleID, roleID, grand, "", nil); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice SET status = $2, version = version + 1, updated_at = now() WHERE id = $1`, id, nextStatus); err != nil {
		return nil, shared.Internal("Gagal mengajukan faktur penjualan.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_invoice_submit", "sales_invoice", &id, &branchID, nil, map[string]any{"status": nextStatus}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesInvoice(ctx, actor, id)
}

// PostSalesInvoice posts a sales invoice: journal, open items, optional stock out (SAL-07, SAL-24).
func (s *Service) PostSalesInvoice(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*SalesInvoice, error) {
	if err := requirePerm(actor, "invoices_payments", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	if idempotencyKey != "" {
		reqHash := hashRequest("post_sales_invoice", id, fmt.Sprintf("%d", version))
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "sales_invoice_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var inv SalesInvoice
			if err := json.Unmarshal(cached, &inv); err == nil {
				stripInvoiceCosts(&inv, actor)
				return &inv, nil
			}
		}
	}

	var (
		branchID, customerID, postingDate, docDate, status string
		dueDate, whtTypeID                                 *string
		updateStock                                        bool
		curVer                                             int
		docDiscAmtStr, grandStr, whtAmtStr, recvStr        string
	)
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, doc_date::text, posting_date::text, due_date::text,
		       update_stock, status, version, doc_discount_amount::text, grand_total::text,
		       withholding_type_id, withholding_amount::text, amount_receivable::text
		FROM sales_invoice WHERE id = $1 FOR UPDATE
	`, id).Scan(
		&branchID, &customerID, &docDate, &postingDate, &dueDate,
		&updateStock, &status, &curVer, &docDiscAmtStr, &grandStr,
		&whtTypeID, &whtAmtStr, &recvStr,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Faktur penjualan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci faktur penjualan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Faktur penjualan telah diubah pengguna lain.")
	}
	if status != "draft" && status != "approved" {
		return nil, shared.Conflict("Hanya faktur penjualan draft/approved yang dapat diposting.")
	}
	if status == "draft" {
		req, _, _, err := checkApprovalRequiredTx(ctx, tx, "sales_invoice", branchID, mustDec(grandStr))
		if err != nil {
			return nil, err
		}
		if req {
			return nil, shared.Conflict("Faktur penjualan ini memerlukan persetujuan sebelum diposting.")
		}
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	arAccID, err := resolveAccountTx(ctx, tx, "sales", "receivable_account", "receivable")
	if err != nil {
		return nil, err
	}
	docNumber, err := nextDocNumberTx(ctx, tx, "SI", branchID, postingDate, "SI")
	if err != nil {
		return nil, err
	}

	type lineRow struct {
		id, itemID, itemType, warehouseID, revAccID, soLineID, dnLineID, taxCodeID string
		qty, unitPrice, discPct, discAmt                                           decimal.Decimal
		baseQty, lineSubtotal, taxAmt                                              decimal.Decimal
		taxInclusive                                                               bool
	}
	lrows, err := tx.Query(ctx, `
		SELECT l.id, l.item_id, COALESCE(i.item_type,'stock'), COALESCE(l.warehouse_id,''),
		       COALESCE(l.revenue_account_id,''), COALESCE(l.sales_order_line_id,''), COALESCE(l.delivery_note_line_id,''),
		       COALESCE(l.tax_code_id,''), l.qty::text, l.unit_price::text, l.discount_percent::text, l.discount_amount::text,
		       l.base_qty::text, l.line_subtotal::text, l.tax_amount::text, l.tax_price_inclusive
		FROM sales_invoice_line l
		JOIN item i ON i.id = l.item_id
		WHERE l.sales_invoice_id = $1
		ORDER BY l.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris faktur penjualan.", err)
	}
	var litems []lineRow
	for lrows.Next() {
		var r lineRow
		var qStr, upStr, dpStr, daStr, bq, ls, ta string
		if err := lrows.Scan(&r.id, &r.itemID, &r.itemType, &r.warehouseID, &r.revAccID, &r.soLineID, &r.dnLineID, &r.taxCodeID, &qStr, &upStr, &dpStr, &daStr, &bq, &ls, &ta, &r.taxInclusive); err != nil {
			lrows.Close()
			return nil, shared.Internal("Gagal memindai baris faktur.", err)
		}
		r.qty = mustDec(qStr)
		r.unitPrice = mustDec(upStr)
		r.discPct = mustDec(dpStr)
		r.discAmt = mustDec(daStr)
		r.baseQty = mustDec(bq)
		r.lineSubtotal = mustDec(ls)
		r.taxAmt = mustDec(ta)
		litems = append(litems, r)
	}
	lrows.Close()

	var invDocDiscPctStr string
	if err := tx.QueryRow(ctx, `SELECT doc_discount_percent::text FROM sales_invoice WHERE id = $1`, id).Scan(&invDocDiscPctStr); err != nil {
		return nil, shared.Internal("Gagal membaca diskon dokumen faktur penjualan.", err)
	}
	invGrossSum := decimal.Zero
	invLineDiscSum := decimal.Zero
	for i, li := range litems {
		if err := validateSalesLineValues(i+1, li.qty, li.unitPrice, li.discPct, li.discAmt); err != nil {
			return nil, err
		}
		invGrossSum = invGrossSum.Add(shared.RoundMoney(li.qty.Mul(li.unitPrice)))
		invLineDiscSum = invLineDiscSum.Add(li.discAmt)
	}
	if err := validateSalesDocDiscount(mustDec(invDocDiscPctStr), mustDec(docDiscAmtStr), invGrossSum.Sub(invLineDiscSum)); err != nil {
		return nil, err
	}

	var dnRefs []deliveryLineRef
	for _, li := range litems {
		if li.dnLineID != "" {
			dnRefs = append(dnRefs, deliveryLineRef{li.dnLineID, li.itemID, li.baseQty})
		}
	}
	if err := checkDeliveryInvoiceTx(ctx, tx, branchID, customerID, dnRefs); err != nil {
		return nil, err
	}

	var jLines []accounting.JournalLineInput
	docDiscAmt := mustDec(docDiscAmtStr)
	totalLineSub := decimal.Zero
	for _, li := range litems {
		totalLineSub = totalLineSub.Add(li.lineSubtotal)
	}
	postingAt := parsePostingAt(postingDate)
	stockAccID := ""
	if updateStock {
		stockAccID, err = resolveAccountTx(ctx, tx, "inventory", "stock_account", "stock")
		if err != nil {
			return nil, err
		}
	}

	discAllocated := decimal.Zero
	for i, li := range litems {
		// Distribute document discount across lines so revenue credits equal grandTotal - taxTotal.
		lineDiscShare := decimal.Zero
		if docDiscAmt.IsPositive() && totalLineSub.IsPositive() {
			if i == len(litems)-1 {
				lineDiscShare = docDiscAmt.Sub(discAllocated)
			} else {
				lineDiscShare = shared.RoundMoney(docDiscAmt.Mul(li.lineSubtotal).Div(totalLineSub))
			}
			discAllocated = discAllocated.Add(lineDiscShare)
		}
		revCredit := li.lineSubtotal.Sub(lineDiscShare)
		if li.taxInclusive {
			revCredit = revCredit.Sub(li.taxAmt)
		}
		revAcc := li.revAccID
		if revAcc == "" {
			revAcc, err = resolveItemRevenueAccountTx(ctx, tx, li.itemID)
			if err != nil {
				return nil, err
			}
		}
		if revCredit.IsPositive() {
			jLines = append(jLines, accounting.JournalLineInput{
				AccountID: revAcc,
				BranchID:  branchID,
				Credit:    revCredit,
				Memo:      "Penjualan " + docNumber,
			})
		}
		if li.taxAmt.IsPositive() {
			taxAccID := ""
			if li.taxCodeID != "" {
				var acc *string
				_ = tx.QueryRow(ctx, `SELECT account_id FROM tax_code WHERE id = $1`, li.taxCodeID).Scan(&acc)
				if acc != nil {
					taxAccID = *acc
				}
			}
			if taxAccID == "" {
				taxAccID, err = resolveAccountTx(ctx, tx, "sales", "tax_output_account", "tax_output")
				if err != nil {
					return nil, err
				}
			}
			jLines = append(jLines, accounting.JournalLineInput{
				AccountID: taxAccID,
				BranchID:  branchID,
				Credit:    li.taxAmt,
				Memo:      "PPN Keluaran " + docNumber,
			})
		}

		// SAL-24: direct stock issue on invoice
		if updateStock && li.itemType == "stock" {
			mv, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
				ItemID:          li.itemID,
				WarehouseID:     li.warehouseID,
				BranchID:        branchID,
				PostingAt:       postingAt,
				PostingDate:     postingDate,
				SourceType:      "sales_invoice",
				SourceID:        id,
				SourceLineID:    li.id,
				QtyDelta:        li.baseQty.Neg(),
				BlockExpired:    true,
				SerialStatusOut: "terkirim",
				CustomerID:      &customerID,
			})
			if err != nil {
				return nil, err
			}
			costOut := mv.ValueDelta.Abs()
			if _, err := tx.Exec(ctx, `
				UPDATE sales_invoice_line SET unit_cost_out = $2::numeric, total_cost_out = $3::numeric WHERE id = $1
			`, li.id, mv.UnitCost.StringFixed(6), moneyStr(costOut)); err != nil {
				return nil, shared.Internal("Gagal menyimpan HPP baris faktur.", err)
			}
			if costOut.IsPositive() {
				cogsAccID, err := resolveItemCogsAccountTx(ctx, tx, li.itemID)
				if err != nil {
					return nil, err
				}
				jLines = append(jLines, accounting.JournalLineInput{
					AccountID: cogsAccID,
					BranchID:  branchID,
					Debit:     costOut,
					Memo:      "HPP " + docNumber,
				})
				jLines = append(jLines, accounting.JournalLineInput{
					AccountID: stockAccID,
					BranchID:  branchID,
					Credit:    costOut,
					Memo:      "Persediaan keluar " + docNumber,
				})
			}
		}

		if li.soLineID != "" {
			if _, err := tx.Exec(ctx, `UPDATE sales_order_line SET qty_invoiced_base = qty_invoiced_base + $2::numeric WHERE id = $1`, li.soLineID, qtyStr(li.baseQty)); err != nil {
				return nil, shared.Internal("Gagal memperbarui qty tertagih SO.", err)
			}
		}
		if li.dnLineID != "" {
			if _, err := tx.Exec(ctx, `UPDATE delivery_note_line SET qty_invoiced_base = qty_invoiced_base + $2::numeric WHERE id = $1`, li.dnLineID, qtyStr(li.baseQty)); err != nil {
				return nil, shared.Internal("Gagal memperbarui qty tertagih surat jalan.", err)
			}
		}
	}

	amountReceivable := mustDec(recvStr)
	whtAmt := mustDec(whtAmtStr)
	if amountReceivable.IsPositive() {
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: arAccID,
			BranchID:  branchID,
			PartyID:   customerID,
			Debit:     amountReceivable,
			Memo:      "Piutang Usaha " + docNumber,
		})
	}
	if whtAmt.IsPositive() {
		whtAccID := ""
		if whtTypeID != nil && *whtTypeID != "" {
			_ = tx.QueryRow(ctx, `SELECT account_id FROM withholding_tax WHERE id = $1`, *whtTypeID).Scan(&whtAccID)
		}
		if whtAccID == "" {
			whtAccID, err = resolveAccountTx(ctx, tx, "sales", "withholding_account", "tax_prepaid")
			if err != nil {
				return nil, err
			}
		}
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: whtAccID,
			BranchID:  branchID,
			Debit:     whtAmt,
			Memo:      "PPh dibayar dimuka " + docNumber,
		})
	}

	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       "JE",
		DefaultPrefix: "JE",
		BranchID:      branchID,
		PostingDate:   postingDate,
		SourceType:    "sales_invoice",
		SourceID:      id,
		Purpose:       "post",
		Memo:          "Faktur Penjualan " + docNumber,
		Lines:         jLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	if amountReceivable.IsPositive() {
		due := postingDate
		if dueDate != nil && *dueDate != "" {
			due = *dueDate
		}
		if err := accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{{
			Kind:           "receivable",
			PartyID:        customerID,
			AccountID:      arAccID,
			BranchID:       branchID,
			SourceType:     "sales_invoice",
			SourceID:       id,
			TargetType:     "sales_invoice",
			TargetID:       id,
			Currency:       "IDR",
			Amount:         amountReceivable,
			AmountCurrency: amountReceivable,
			PostingDate:    postingDate,
			DueDate:        due,
			JournalEntryID: jeID,
		}}); err != nil {
			return nil, err
		}
	}

	expireApprovalRequestsTx(ctx, tx, "sales_invoice", id)
	if _, err := tx.Exec(ctx, `
		UPDATE sales_invoice
		SET doc_number = $2, journal_entry_id = $3, status = 'posted',
		    posted_by = $4, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docNumber, jeID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status faktur penjualan.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "sales_invoice_post", "sales_invoice", &id, &branchID, nil, map[string]any{"docNumber": docNumber, "journalEntryId": jeID}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit posting faktur.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}

	inv, err := s.GetSalesInvoice(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		if b, err := json.Marshal(inv); err == nil {
			_, _ = s.pool.Exec(ctx, `UPDATE idempotency_key SET status='completed', response_code=200, response_body=$2 WHERE key=$1`, idempotencyKey, b)
		}
	}
	return inv, nil
}

// CancelSalesInvoice reverses a posted sales invoice or cancels a draft.
func (s *Service) CancelSalesInvoice(ctx context.Context, actor *auth.Actor, id string, version int, reason, idempotencyKey string, meta system.AuditMeta) (*SalesInvoice, error) {
	if err := requirePerm(actor, "invoices_payments", "cancel"); err != nil {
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
	defer tx.Rollback(ctx)

	var (
		branchID, customerID, postingDate, status string
		docNum, jeID                              *string
		updateStock                               bool
		curVer                                    int
		recvStr                                   string
	)
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, posting_date::text, status, version, doc_number,
		       journal_entry_id, update_stock, amount_receivable::text
		FROM sales_invoice WHERE id = $1 FOR UPDATE
	`, id).Scan(&branchID, &customerID, &postingDate, &status, &curVer, &docNum, &jeID, &updateStock, &recvStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Faktur penjualan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci faktur penjualan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Faktur penjualan telah diubah pengguna lain.")
	}
	if status == "cancelled" {
		return nil, shared.Conflict("Faktur penjualan sudah dibatalkan.")
	}

	var activeAllocs int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM customer_receipt_allocation WHERE invoice_id = $1 AND status = 'aktif'`, id).Scan(&activeAllocs); err != nil {
		return nil, shared.Internal("Gagal memeriksa alokasi penerimaan faktur.", err)
	}
	if activeAllocs > 0 {
		return nil, shared.Conflict("Faktur penjualan tidak dapat dibatalkan karena masih memiliki alokasi penerimaan aktif.")
	}
	var activeCN int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM credit_note WHERE sales_invoice_id = $1 AND status <> 'cancelled'`, id).Scan(&activeCN); err != nil {
		return nil, shared.Internal("Gagal memeriksa nota kredit/debit terkait faktur.", err)
	}
	if activeCN > 0 {
		return nil, shared.Conflict("Faktur penjualan tidak dapat dibatalkan karena sudah memiliki nota kredit/debit.")
	}
	var activeCNAlloc int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM credit_note_allocation WHERE invoice_id = $1 AND status = 'aktif'`, id).Scan(&activeCNAlloc); err != nil {
		return nil, shared.Internal("Gagal memeriksa alokasi nota kredit pada faktur.", err)
	}
	if activeCNAlloc > 0 {
		return nil, shared.Conflict("Faktur penjualan tidak dapat dibatalkan karena masih memiliki alokasi nota kredit aktif.")
	}
	// B-14: tolak batal faktur bila sudah ada retur penjualan terposting yang merujuknya atau surat jalannya.
	var retNum *string
	errRet := tx.QueryRow(ctx, `
		SELECT sr.doc_number
		FROM sales_return sr
		WHERE sr.status = 'posted'
		  AND (
		    sr.sales_invoice_id = $1
		    OR (sr.delivery_note_id IS NOT NULL AND sr.delivery_note_id IN (
		      SELECT dnl.delivery_note_id
		      FROM sales_invoice_line sil
		      JOIN delivery_note_line dnl ON dnl.id = sil.delivery_note_line_id
		      WHERE sil.sales_invoice_id = $1 AND sil.delivery_note_line_id IS NOT NULL
		    ))
		  )
		LIMIT 1
	`, id).Scan(&retNum)
	if errRet == nil {
		label := ptrStr(retNum)
		if label == "" {
			label = "terposting"
		}
		return nil, shared.Conflict("Faktur penjualan tidak dapat dibatalkan karena sudah memiliki retur penjualan " + label + ". Batalkan retur terlebih dahulu.")
	} else if !errors.Is(errRet, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal memeriksa retur penjualan terkait.", errRet)
	}

	var writtenOff bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bad_debt_writeoff WHERE sales_invoice_id = $1 AND status = 'posted')`, id).Scan(&writtenOff); err != nil {
		return nil, shared.Internal("Gagal memeriksa penghapusan piutang.", err)
	}
	if writtenOff {
		return nil, shared.Conflict("Faktur penjualan tidak dapat dibatalkan karena piutangnya sudah dihapus. Batalkan penghapusan piutangnya dulu.")
	}

	var settledStr string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::text FROM open_item_entry
		WHERE kind = 'receivable' AND target_type = 'sales_invoice' AND target_id = $1
		  AND source_type NOT IN ('sales_invoice', 'sales_invoice_cancel')`, id).Scan(&settledStr); err != nil {
		return nil, shared.Internal("Gagal memeriksa pelunasan faktur.", err)
	}
	if !mustDec(settledStr).IsZero() {
		return nil, shared.Conflict("Faktur penjualan tidak dapat dibatalkan karena piutangnya sudah dikurangi dokumen lain (kompensasi, selisih kecil, atau settlement marketplace).")
	}

	var revJEID *string
	if status == "posted" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
			return nil, err
		}
		if jeID != nil && *jeID != "" {
			rjID, err := reverseJournalByIDTx(ctx, tx, actor, *jeID, "SI", branchID, postingDate, "sales_invoice", id, "Pembatalan faktur "+ptrStr(docNum)+": "+reason, meta)
			if err != nil {
				return nil, err
			}
			revJEID = &rjID

			arAccID, err := resolveAccountTx(ctx, tx, "sales", "receivable_account", "receivable")
			if err != nil {
				return nil, err
			}
			recv := mustDec(recvStr)
			if recv.IsPositive() {
				var origOIID string
				_ = tx.QueryRow(ctx, `SELECT id FROM open_item_entry WHERE source_type='sales_invoice' AND source_id=$1 AND target_id=$1 AND amount > 0 LIMIT 1`, id).Scan(&origOIID)
				if err := accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{{
					Kind:           "receivable",
					PartyID:        customerID,
					AccountID:      arAccID,
					BranchID:       branchID,
					SourceType:     "sales_invoice_cancel",
					SourceID:       id,
					TargetType:     "sales_invoice",
					TargetID:       id,
					Currency:       "IDR",
					Amount:         recv.Neg(),
					AmountCurrency: recv.Neg(),
					PostingDate:    postingDate,
					JournalEntryID: rjID,
					ReversesID:     origOIID,
				}}); err != nil {
					return nil, err
				}
			}
		}

		// Reverse stock & qty_invoiced_base
		lrows, err := tx.Query(ctx, `
			SELECT l.id, l.item_id, COALESCE(i.item_type,'stock'), COALESCE(l.warehouse_id,''),
			       COALESCE(l.sales_order_line_id,''), COALESCE(l.delivery_note_line_id,''),
			       l.base_qty::text, l.unit_cost_out::text, l.total_cost_out::text
			FROM sales_invoice_line l JOIN item i ON i.id = l.item_id
			WHERE l.sales_invoice_id = $1
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca baris faktur untuk pembatalan.", err)
		}
		type revLine struct {
			id, itemID, itemType, whID, soLineID, dnLineID string
			baseQty, unitCost, totalCost                   decimal.Decimal
		}
		var rlines []revLine
		for lrows.Next() {
			var rl revLine
			var bq, uc, tc string
			if err := lrows.Scan(&rl.id, &rl.itemID, &rl.itemType, &rl.whID, &rl.soLineID, &rl.dnLineID, &bq, &uc, &tc); err == nil {
				rl.baseQty = mustDec(bq)
				rl.unitCost = mustDec(uc)
				rl.totalCost = mustDec(tc)
				rlines = append(rlines, rl)
			}
		}
		lrows.Close()

		for _, rl := range rlines {
			if updateStock && rl.itemType == "stock" && rl.whID != "" {
				vd := rl.totalCost
				_, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
					ItemID:         rl.itemID,
					WarehouseID:    rl.whID,
					BranchID:       branchID,
					PostingAt:      parsePostingAt(postingDate),
					PostingDate:    postingDate,
					SourceType:     "sales_invoice_cancel",
					SourceID:       id,
					SourceLineID:   rl.id,
					QtyDelta:       rl.baseQty,
					UnitCost:       rl.unitCost,
					ValueDelta:     &vd,
					IsBonusSample:  rl.unitCost.IsZero(),
					SerialStatusIn: "di_gudang",
					CustomerID:     &customerID,
				})
				if err != nil {
					return nil, err
				}
			}
			if rl.soLineID != "" {
				_, _ = tx.Exec(ctx, `UPDATE sales_order_line SET qty_invoiced_base = GREATEST(0, qty_invoiced_base - $2::numeric) WHERE id = $1`, rl.soLineID, qtyStr(rl.baseQty))
			}
			if rl.dnLineID != "" {
				_, _ = tx.Exec(ctx, `UPDATE delivery_note_line SET qty_invoiced_base = GREATEST(0, qty_invoiced_base - $2::numeric) WHERE id = $1`, rl.dnLineID, qtyStr(rl.baseQty))
			}
		}
	}

	expireApprovalRequestsTx(ctx, tx, "sales_invoice", id)
	if _, err := tx.Exec(ctx, `
		UPDATE sales_invoice
		SET status = 'cancelled', cancel_reason = $2, reversal_journal_entry_id = $3,
		    cancelled_by = $4, cancelled_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, revJEID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan faktur penjualan.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_invoice_cancel", "sales_invoice", &id, &branchID, nil, map[string]any{"reason": reason}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit pembatalan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesInvoice(ctx, actor, id)
}

// HoldSalesInvoice places or releases a payment hold on a posted sales invoice.
func (s *Service) HoldSalesInvoice(ctx context.Context, actor *auth.Actor, id string, version int, hold bool, reason string, meta system.AuditMeta) (*SalesInvoice, error) {
	if err := requirePerm(actor, "invoices_payments", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, version FROM sales_invoice WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Faktur penjualan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci faktur penjualan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Faktur penjualan telah diubah pengguna lain.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_invoice SET payment_hold = $2, payment_hold_reason = $3, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, hold, strPtr(reason)); err != nil {
		return nil, shared.Internal("Gagal memperbarui status tahan faktur.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_invoice_hold", "sales_invoice", &id, &branchID, nil, map[string]any{"hold": hold, "reason": reason}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesInvoice(ctx, actor, id)
}

// reverseJournalByIDTx reads an existing journal_entry's lines and posts a swapped reversal journal.
func reverseJournalByIDTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, origJEID, docType, branchID, postingDate, sourceType, sourceID, memo string, meta system.AuditMeta) (string, error) {
	return reverseJournalPurposeTx(ctx, tx, actor, origJEID, docType, branchID, postingDate, sourceType, sourceID, "reverse", memo, meta)
}

func reverseJournalPurposeTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, origJEID, docType, branchID, postingDate, sourceType, sourceID, purpose, memo string, meta system.AuditMeta) (string, error) {
	rows, err := tx.Query(ctx, `
		SELECT account_id, branch_id, COALESCE(party_id,''), COALESCE(department_id,''), COALESCE(project_id,''),
		       debit::text, credit::text, COALESCE(memo,'')
		FROM journal_line WHERE entry_id = $1 ORDER BY line_no ASC
	`, origJEID)
	if err != nil {
		return "", shared.Internal("Gagal membaca jurnal asal untuk pembalikan.", err)
	}
	defer rows.Close()
	var lines []accounting.JournalLineInput
	for rows.Next() {
		var l accounting.JournalLineInput
		var dStr, cStr string
		if err := rows.Scan(&l.AccountID, &l.BranchID, &l.PartyID, &l.DepartmentID, &l.ProjectID, &dStr, &cStr, &l.Memo); err != nil {
			return "", shared.Internal("Gagal memindai baris jurnal asal.", err)
		}
		l.Debit = mustDec(cStr)
		l.Credit = mustDec(dStr)
		lines = append(lines, l)
	}
	if err := rows.Err(); err != nil {
		return "", shared.Internal("Gagal membaca baris jurnal asal.", err)
	}
	revID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       docType,
		DefaultPrefix: docType,
		BranchID:      branchID,
		PostingDate:   postingDate,
		SourceType:    sourceType,
		SourceID:      sourceID,
		Purpose:       purpose,
		ReversesID:    origJEID,
		Memo:          memo,
		Lines:         lines,
	}, meta)
	return revID, err
}
