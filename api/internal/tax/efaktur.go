package tax

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/shared"
)

const CoretaxUnverifiedComment = " VERIFIED=false (Lampiran A V-07: skema XML Coretax resmi belum diambil/diverifikasi) "

// EFakturFilter narrows ListEFaktur results.
type EFakturFilter struct {
	Period     string
	Status     string
	BranchID   string
	CustomerID string
	// AllowedBranchIDs always limits the rows to the caller's branches.
	AllowedBranchIDs []string
}

// EFakturRow represents a posted sales invoice with its e-Faktur metadata (TAX-06).
type EFakturRow struct {
	InvoiceID            string     `json:"invoiceId"`
	DocNumber            string     `json:"docNumber"`
	BranchID             string     `json:"branchId"`
	CustomerID           string     `json:"customerId"`
	CustomerName         string     `json:"customerName"`
	CustomerNPWP         string     `json:"customerNpwp"`
	DocDate              string     `json:"docDate"`
	PostingDate          string     `json:"postingDate"`
	Period               string     `json:"period"`
	Subtotal             string     `json:"subtotal"`
	DiscountTotal        string     `json:"discountTotal"`
	NetAmount            string     `json:"netAmount"`
	DPP                  string     `json:"dpp"`
	TaxTotal             string     `json:"taxTotal"`
	GrandTotal           string     `json:"grandTotal"`
	EFakturStatus        string     `json:"efakturStatus"`
	EFakturNumber        string     `json:"efakturNumber"`
	TaxTransactionCode   string     `json:"taxTransactionCode"`
	EFakturReplacementOf string     `json:"efakturReplacementOf"`
	EFakturReason        string     `json:"efakturReason"`
	EFakturExportedAt    *time.Time `json:"efakturExportedAt"`
	EFakturApprovedAt    *time.Time `json:"efakturApprovedAt"`
	StampDutyRequired    bool       `json:"stampDutyRequired"`
}

// UpdateEFakturStatusInput defines allowed fields for status transitions (TAX-06).
type UpdateEFakturStatusInput struct {
	Status               string `json:"status"`
	EFakturNumber        string `json:"efakturNumber"`
	TaxTransactionCode   string `json:"taxTransactionCode"`
	EFakturReplacementOf string `json:"efakturReplacementOf"`
	Reason               string `json:"reason"`
}

// CoretaxExportInput selects invoices for Coretax XML export (TAX-05).
type CoretaxExportInput struct {
	Period     string   `json:"period"`
	BranchID   string   `json:"branchId"`
	InvoiceIDs []string `json:"invoiceIds"`
	// AllowedBranchIDs is set by the server, never by the client.
	AllowedBranchIDs []string `json:"-"`
}

// CoretaxExportResult holds the generated XML document and metadata.
type CoretaxExportResult struct {
	XMLBytes   []byte   `json:"-"`
	Count      int      `json:"count"`
	Verified   bool     `json:"verified"`
	Note       string   `json:"note"`
	InvoiceIDs []string `json:"invoiceIds"`
}

var validEFakturStatusFilters = map[string]bool{
	"belum":         true,
	"diekspor":      true,
	"disetujui_djp": true,
	"pengganti":     true,
	"batal":         true,
}

var validEFakturTransitions = map[string]bool{
	"disetujui_djp": true,
	"pengganti":     true,
	"batal":         true,
}

// ListEFaktur lists posted sales invoices with e-Faktur columns (TAX-06).
func (s *Service) ListEFaktur(ctx context.Context, filter EFakturFilter) ([]EFakturRow, error) {
	where := []string{`si.status = 'posted'`, `si.branch_id = ANY($1)`}
	args := []any{filter.AllowedBranchIDs}
	idx := 2

	if strings.TrimSpace(filter.Period) != "" {
		start, end, _, err := parsePeriod(filter.Period)
		if err != nil {
			return nil, err
		}
		where = append(where, fmt.Sprintf("si.posting_date >= $%d AND si.posting_date < $%d", idx, idx+1))
		args = append(args, start, end)
		idx += 2
	}
	if st := strings.TrimSpace(filter.Status); st != "" {
		if !validEFakturStatusFilters[st] {
			return nil, shared.BadRequest(fmt.Sprintf("status e-Faktur tidak valid: %s", st))
		}
		where = append(where, fmt.Sprintf("si.efaktur_status = $%d", idx))
		args = append(args, st)
		idx++
	}
	if br := strings.TrimSpace(filter.BranchID); br != "" {
		where = append(where, fmt.Sprintf("si.branch_id = $%d", idx))
		args = append(args, br)
		idx++
	}
	if cust := strings.TrimSpace(filter.CustomerID); cust != "" {
		where = append(where, fmt.Sprintf("si.customer_id = $%d", idx))
		args = append(args, cust)
		idx++
	}

	query := fmt.Sprintf(`
		SELECT
			si.id,
			COALESCE(si.doc_number, ''),
			si.branch_id,
			si.customer_id,
			COALESCE(p.name, ''),
			COALESCE(p.npwp, ''),
			to_char(si.doc_date, 'YYYY-MM-DD'),
			to_char(si.posting_date, 'YYYY-MM-DD'),
			to_char(si.posting_date, 'YYYY-MM'),
			si.subtotal::text,
			si.discount_total::text,
			(si.subtotal - si.discount_total)::text,
			COALESCE((SELECT sum(l.tax_base) FROM sales_invoice_line l WHERE l.sales_invoice_id = si.id), si.subtotal - si.discount_total)::numeric(20,2)::text,
			si.tax_total::text,
			si.grand_total::text,
			si.efaktur_status,
			COALESCE(si.efaktur_number, ''),
			COALESCE(si.tax_transaction_code, '04'),
			COALESCE(si.efaktur_replacement_of, ''),
			COALESCE(si.efaktur_reason, ''),
			si.efaktur_exported_at,
			si.efaktur_approved_at,
			si.stamp_duty_required
		FROM sales_invoice si
		LEFT JOIN party p ON p.id = si.customer_id
		WHERE %s
		ORDER BY si.posting_date DESC, si.doc_number DESC, si.id DESC
	`, strings.Join(where, " AND "))

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, shared.Internal("gagal memuat daftar e-Faktur", err)
	}
	defer rows.Close()

	result := make([]EFakturRow, 0)
	for rows.Next() {
		var r EFakturRow
		if err := rows.Scan(
			&r.InvoiceID, &r.DocNumber, &r.BranchID, &r.CustomerID, &r.CustomerName, &r.CustomerNPWP,
			&r.DocDate, &r.PostingDate, &r.Period,
			&r.Subtotal, &r.DiscountTotal, &r.NetAmount, &r.DPP, &r.TaxTotal, &r.GrandTotal,
			&r.EFakturStatus, &r.EFakturNumber, &r.TaxTransactionCode,
			&r.EFakturReplacementOf, &r.EFakturReason,
			&r.EFakturExportedAt, &r.EFakturApprovedAt, &r.StampDutyRequired,
		); err != nil {
			return nil, shared.Internal("gagal membaca baris e-Faktur", err)
		}
		result = append(result, r)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("gagal menyelesaikan query e-Faktur", err)
	}
	return result, nil
}

// UpdateEFakturStatus transitions an invoice's e-Faktur status to disetujui_djp,
// pengganti, or batal. Rejects with 422 PERIOD_LOCKED if the invoice's PPN period
// is locked (TAX-13), and writes an append-only audit_log entry.
func (s *Service) UpdateEFakturStatus(ctx context.Context, actorID, invoiceID string, input UpdateEFakturStatusInput, allowedBranchIDs []string) (*EFakturRow, error) {
	invID := strings.TrimSpace(invoiceID)
	if invID == "" {
		return nil, shared.BadRequest("Faktur wajib dipilih")
	}
	targetStatus := strings.TrimSpace(input.Status)
	if !validEFakturTransitions[targetStatus] {
		return nil, shared.BadRequest(fmt.Sprintf("status e-Faktur tidak valid untuk transisi: %s (harus disetujui_djp, pengganti, atau batal)", targetStatus))
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("gagal memulai transaksi", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		status        string
		branchID      string
		postingPeriod string
		prevStatus    string
		prevNumber    string
		prevTxCode    string
		prevRepl      string
		prevReason    string
	)
	err = tx.QueryRow(ctx, `
		SELECT
			status,
			branch_id,
			to_char(posting_date, 'YYYY-MM'),
			efaktur_status,
			COALESCE(efaktur_number, ''),
			COALESCE(tax_transaction_code, '04'),
			COALESCE(efaktur_replacement_of, ''),
			COALESCE(efaktur_reason, '')
		FROM sales_invoice
		WHERE id = $1
		FOR UPDATE
	`, invID).Scan(&status, &branchID, &postingPeriod, &prevStatus, &prevNumber, &prevTxCode, &prevRepl, &prevReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("faktur penjualan tidak ditemukan")
	}
	if err != nil {
		return nil, shared.Internal("gagal membaca faktur penjualan", err)
	}
	if !slices.Contains(allowedBranchIDs, branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang faktur ini.")
	}
	if status != "posted" {
		return nil, shared.Conflict("status e-Faktur hanya dapat diubah untuk faktur penjualan terposting")
	}

	locked, err := isPPNPeriodLockedTx(ctx, tx, postingPeriod)
	if err != nil {
		return nil, shared.Internal("gagal memeriksa status kunci masa PPN", err)
	}
	if locked {
		return nil, shared.PeriodLocked(fmt.Sprintf("masa PPN %s sudah dikunci; status e-Faktur tidak dapat diubah", postingPeriod))
	}

	newNumber := strings.TrimSpace(input.EFakturNumber)
	if newNumber == "" {
		newNumber = prevNumber
	}
	newTxCode := strings.TrimSpace(input.TaxTransactionCode)
	if newTxCode == "" {
		newTxCode = prevTxCode
	}
	newRepl := strings.TrimSpace(input.EFakturReplacementOf)
	if newRepl == "" && targetStatus != "pengganti" {
		newRepl = prevRepl
	}
	newReason := strings.TrimSpace(input.Reason)

	var approvedAtExpr = "efaktur_approved_at"
	if targetStatus == "disetujui_djp" {
		approvedAtExpr = "COALESCE(efaktur_approved_at, now())"
	}

	updateSQL := fmt.Sprintf(`
		UPDATE sales_invoice
		SET
			efaktur_status = $1,
			efaktur_number = NULLIF($2, ''),
			tax_transaction_code = $3,
			efaktur_replacement_of = NULLIF($4, ''),
			efaktur_reason = NULLIF($5, ''),
			efaktur_approved_at = %s,
			updated_at = now()
		WHERE id = $6
	`, approvedAtExpr)

	if _, err := tx.Exec(ctx, updateSQL, targetStatus, newNumber, newTxCode, newRepl, newReason, invID); err != nil {
		return nil, shared.Internal("gagal memperbarui status e-Faktur", err)
	}

	before := map[string]any{
		"efakturStatus":        prevStatus,
		"efakturNumber":        prevNumber,
		"taxTransactionCode":   prevTxCode,
		"efakturReplacementOf": prevRepl,
		"efakturReason":        prevReason,
	}
	after := map[string]any{
		"efakturStatus":        targetStatus,
		"efakturNumber":        newNumber,
		"taxTransactionCode":   newTxCode,
		"efakturReplacementOf": newRepl,
		"efakturReason":        newReason,
	}
	if err := writeAuditTx(ctx, tx, actorID, "efaktur.status_updated", "sales_invoice", invID, &branchID, before, after, newReason); err != nil {
		return nil, shared.Internal("gagal menulis audit log e-Faktur", err)
	}

	var out EFakturRow
	err = tx.QueryRow(ctx, `
		SELECT
			si.id,
			COALESCE(si.doc_number, ''),
			si.branch_id,
			si.customer_id,
			COALESCE(p.name, ''),
			COALESCE(p.npwp, ''),
			to_char(si.doc_date, 'YYYY-MM-DD'),
			to_char(si.posting_date, 'YYYY-MM-DD'),
			to_char(si.posting_date, 'YYYY-MM'),
			si.subtotal::text,
			si.discount_total::text,
			(si.subtotal - si.discount_total)::text,
			COALESCE((SELECT sum(l.tax_base) FROM sales_invoice_line l WHERE l.sales_invoice_id = si.id), si.subtotal - si.discount_total)::numeric(20,2)::text,
			si.tax_total::text,
			si.grand_total::text,
			si.efaktur_status,
			COALESCE(si.efaktur_number, ''),
			COALESCE(si.tax_transaction_code, '04'),
			COALESCE(si.efaktur_replacement_of, ''),
			COALESCE(si.efaktur_reason, ''),
			si.efaktur_exported_at,
			si.efaktur_approved_at,
			si.stamp_duty_required
		FROM sales_invoice si
		LEFT JOIN party p ON p.id = si.customer_id
		WHERE si.id = $1
	`, invID).Scan(
		&out.InvoiceID, &out.DocNumber, &out.BranchID, &out.CustomerID, &out.CustomerName, &out.CustomerNPWP,
		&out.DocDate, &out.PostingDate, &out.Period,
		&out.Subtotal, &out.DiscountTotal, &out.NetAmount, &out.DPP, &out.TaxTotal, &out.GrandTotal,
		&out.EFakturStatus, &out.EFakturNumber, &out.TaxTransactionCode,
		&out.EFakturReplacementOf, &out.EFakturReason,
		&out.EFakturExportedAt, &out.EFakturApprovedAt, &out.StampDutyRequired,
	)
	if err != nil {
		return nil, shared.Internal("gagal membaca ulang status e-Faktur", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("gagal menyimpan perubahan status e-Faktur", err)
	}
	return &out, nil
}

// XML structs for Coretax draft export (Lampiran A V-07, VERIFIED=false).
type coretaxTaxInvoiceBulk struct {
	XMLName      xml.Name            `xml:"TaxInvoiceBulk"`
	ListOfFactor []coretaxTaxInvoice `xml:"ListOfTaxInvoice>TaxInvoice"`
}

type coretaxTaxInvoice struct {
	TaxInvoiceDate  string               `xml:"TaxInvoiceDate"`
	TaxInvoiceOpt   string               `xml:"TaxInvoiceOpt"`
	TrxCode         string               `xml:"TrxCode"`
	AddInfo         string               `xml:"AddInfo,omitempty"`
	RefDesc         string               `xml:"RefDesc"`
	BuyerTIN        string               `xml:"BuyerTin"`
	BuyerName       string               `xml:"BuyerName"`
	BuyerIDOpt      string               `xml:"BuyerIdOpt"`
	BuyerIDNumber   string               `xml:"BuyerDocumentNumber,omitempty"`
	DPP             string               `xml:"DPP"`
	VAT             string               `xml:"VAT"`
	GoodServiceList []coretaxLineItemXML `xml:"ListOfGoodService>GoodService"`
}

type coretaxLineItemXML struct {
	Code      string `xml:"Code"`
	Name      string `xml:"Name"`
	Price     string `xml:"Price"`
	Qty       string `xml:"Qty"`
	TotalDisc string `xml:"TotalDiscount"`
	TaxBase   string `xml:"TaxBase"`
	VATRate   string `xml:"VATRate"`
	VAT       string `xml:"VAT"`
}

// renderCoretaxXML builds a well-formed, escaped XML document using encoding/xml
// with the required unverified Lampiran A V-07 comment.
func renderCoretaxXML(invoices []coretaxTaxInvoice) ([]byte, error) {
	bulk := coretaxTaxInvoiceBulk{
		ListOfFactor: invoices,
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.EncodeToken(xml.Comment(CoretaxUnverifiedComment)); err != nil {
		return nil, err
	}
	if err := enc.EncodeToken(xml.CharData("\n")); err != nil {
		return nil, err
	}
	if err := enc.Encode(bulk); err != nil {
		return nil, err
	}
	if err := enc.Flush(); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// ExportCoretaxXML generates a Coretax-format XML export for selected posted
// sales invoices (TAX-05). Updates exported invoices' efaktur_status to
// 'diekspor' and efaktur_exported_at to now(), rejecting locked PPN periods.
func (s *Service) ExportCoretaxXML(ctx context.Context, actorID string, input CoretaxExportInput) (*CoretaxExportResult, error) {
	if len(input.InvoiceIDs) == 0 && strings.TrimSpace(input.Period) == "" {
		return nil, shared.BadRequest("pilih minimal satu faktur atau isi masa pajak (YYYY-MM) untuk ekspor Coretax")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("gagal memulai transaksi ekspor Coretax", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	where := []string{`si.status = 'posted'`, `si.branch_id = ANY($1)`}
	args := []any{input.AllowedBranchIDs}
	idx := 2

	if len(input.InvoiceIDs) > 0 {
		cleanIDs := make([]string, 0, len(input.InvoiceIDs))
		for _, id := range input.InvoiceIDs {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				cleanIDs = append(cleanIDs, trimmed)
			}
		}
		if len(cleanIDs) == 0 {
			return nil, shared.BadRequest("Daftar faktur tidak valid")
		}
		where = append(where, fmt.Sprintf("si.id = ANY($%d)", idx))
		args = append(args, cleanIDs)
		idx++
	}
	if strings.TrimSpace(input.Period) != "" {
		start, end, _, err := parsePeriod(input.Period)
		if err != nil {
			return nil, err
		}
		where = append(where, fmt.Sprintf("si.posting_date >= $%d AND si.posting_date < $%d", idx, idx+1))
		args = append(args, start, end)
		idx += 2
	}
	if br := strings.TrimSpace(input.BranchID); br != "" {
		where = append(where, fmt.Sprintf("si.branch_id = $%d", idx))
		args = append(args, br)
		idx++
	}

	type invHeader struct {
		ID            string
		DocNumber     string
		BranchID      string
		PostingDate   string
		Period        string
		TrxCode       string
		BuyerNPWP     string
		BuyerNIK      string
		BuyerName     string
		Subtotal      string
		DiscountTotal string
		TaxTotal      string
	}

	query := fmt.Sprintf(`
		SELECT
			si.id,
			COALESCE(si.doc_number, si.id),
			si.branch_id,
			to_char(si.posting_date, 'YYYY-MM-DD'),
			to_char(si.posting_date, 'YYYY-MM'),
			COALESCE(si.tax_transaction_code, '04'),
			COALESCE(p.npwp, ''),
			COALESCE(p.nik, ''),
			COALESCE(p.name, ''),
			si.subtotal::text,
			si.discount_total::text,
			si.tax_total::text
		FROM sales_invoice si
		LEFT JOIN party p ON p.id = si.customer_id
		WHERE %s
		ORDER BY si.posting_date ASC, si.doc_number ASC, si.id ASC
		FOR UPDATE OF si
	`, strings.Join(where, " AND "))

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, shared.Internal("gagal memuat faktur untuk ekspor Coretax", err)
	}
	headers := make([]invHeader, 0)
	periodsSeen := make(map[string]bool)
	for rows.Next() {
		var h invHeader
		if err := rows.Scan(
			&h.ID, &h.DocNumber, &h.BranchID, &h.PostingDate, &h.Period,
			&h.TrxCode, &h.BuyerNPWP, &h.BuyerNIK, &h.BuyerName,
			&h.Subtotal, &h.DiscountTotal, &h.TaxTotal,
		); err != nil {
			rows.Close()
			return nil, shared.Internal("gagal membaca faktur untuk ekspor Coretax", err)
		}
		headers = append(headers, h)
		periodsSeen[h.Period] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("gagal menyelesaikan query ekspor Coretax", err)
	}

	// Reject locked PPN periods because export updates efaktur_status.
	for p := range periodsSeen {
		locked, err := isPPNPeriodLockedTx(ctx, tx, p)
		if err != nil {
			return nil, shared.Internal("gagal memeriksa kunci masa PPN", err)
		}
		if locked {
			return nil, shared.PeriodLocked(fmt.Sprintf("masa PPN %s sudah dikunci; ekspor/ubah status e-Faktur ditolak", p))
		}
	}

	xmlInvoices := make([]coretaxTaxInvoice, 0, len(headers))
	exportedIDs := make([]string, 0, len(headers))

	for _, h := range headers {
		subtotalDec, err := decimal.NewFromString(h.Subtotal)
		if err != nil {
			return nil, shared.Internal("nilai subtotal faktur tidak valid", err)
		}
		discountDec, err := decimal.NewFromString(h.DiscountTotal)
		if err != nil {
			return nil, shared.Internal("nilai diskon faktur tidak valid", err)
		}
		taxDec, err := decimal.NewFromString(h.TaxTotal)
		if err != nil {
			return nil, shared.Internal("nilai PPN faktur tidak valid", err)
		}
		dppDec := subtotalDec.Sub(discountDec)

		lineRows, err := tx.Query(ctx, `
			SELECT
				COALESCE(i.sku, ''),
				COALESCE(i.name, ''),
				l.unit_price::text,
				l.qty::text,
				l.discount_amount::text,
				l.tax_base::text,
				l.tax_rate_percent::text,
				l.tax_amount::text
			FROM sales_invoice_line l
			LEFT JOIN item i ON i.id = l.item_id
			WHERE l.sales_invoice_id = $1
			ORDER BY l.line_no ASC
		`, h.ID)
		if err != nil {
			return nil, shared.Internal("gagal memuat baris faktur untuk XML Coretax", err)
		}
		lines := make([]coretaxLineItemXML, 0)
		for lineRows.Next() {
			var code, name, priceS, qtyS, discS, taxBaseS, vatRateS, vatS string
			if err := lineRows.Scan(&code, &name, &priceS, &qtyS, &discS, &taxBaseS, &vatRateS, &vatS); err != nil {
				lineRows.Close()
				return nil, shared.Internal("gagal membaca baris faktur untuk XML Coretax", err)
			}
			priceDec, _ := decimal.NewFromString(priceS)
			qtyDec, _ := decimal.NewFromString(qtyS)
			discDec, _ := decimal.NewFromString(discS)
			baseDec, _ := decimal.NewFromString(taxBaseS)
			rateDec, _ := decimal.NewFromString(vatRateS)
			lineVatDec, _ := decimal.NewFromString(vatS)

			lines = append(lines, coretaxLineItemXML{
				Code:      code,
				Name:      name,
				Price:     formatDecimalFixed2(priceDec),
				Qty:       formatDecimalFixed2(qtyDec),
				TotalDisc: formatDecimalFixed2(discDec),
				TaxBase:   formatDecimalFixed2(baseDec),
				VATRate:   formatDecimalFixed2(rateDec),
				VAT:       formatDecimalFixed2(lineVatDec),
			})
		}
		lineRows.Close()
		if err := lineRows.Err(); err != nil {
			return nil, shared.Internal("gagal menyelesaikan baris faktur Coretax", err)
		}

		buyerIDOpt := "TIN"
		buyerIDNumber := ""
		if strings.TrimSpace(h.BuyerNPWP) == "" && strings.TrimSpace(h.BuyerNIK) != "" {
			buyerIDOpt = "National ID"
			buyerIDNumber = strings.TrimSpace(h.BuyerNIK)
		}

		xmlInvoices = append(xmlInvoices, coretaxTaxInvoice{
			TaxInvoiceDate:  h.PostingDate,
			TaxInvoiceOpt:   "Normal",
			TrxCode:         h.TrxCode,
			RefDesc:         h.DocNumber,
			BuyerTIN:        strings.TrimSpace(h.BuyerNPWP),
			BuyerName:       h.BuyerName,
			BuyerIDOpt:      buyerIDOpt,
			BuyerIDNumber:   buyerIDNumber,
			DPP:             formatDecimalFixed2(dppDec),
			VAT:             formatDecimalFixed2(taxDec),
			GoodServiceList: lines,
		})
		exportedIDs = append(exportedIDs, h.ID)
	}

	xmlBytes, err := renderCoretaxXML(xmlInvoices)
	if err != nil {
		return nil, shared.Internal("gagal membentuk XML Coretax", err)
	}

	if len(exportedIDs) > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE sales_invoice
			SET
				efaktur_status = 'diekspor',
				efaktur_exported_at = now(),
				updated_at = now()
			WHERE id = ANY($1)
		`, exportedIDs); err != nil {
			return nil, shared.Internal("gagal memperbarui status ekspor e-Faktur", err)
		}
		if err := writeAuditTx(ctx, tx, actorID, "coretax.exported", "sales_invoice", "", nil, nil, map[string]any{
			"count":      len(exportedIDs),
			"invoiceIds": exportedIDs,
			"verified":   false,
		}, "ekspor XML Coretax (draft unverified V-07)"); err != nil {
			return nil, shared.Internal("gagal menulis audit log ekspor Coretax", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("gagal menyimpan status ekspor Coretax", err)
	}

	return &CoretaxExportResult{
		XMLBytes:   xmlBytes,
		Count:      len(exportedIDs),
		Verified:   false,
		Note:       "VERIFIED=false (Lampiran A V-07: skema XML Coretax resmi belum diambil/diverifikasi)",
		InvoiceIDs: exportedIDs,
	}, nil
}
