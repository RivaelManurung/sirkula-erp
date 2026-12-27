package tax

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/shared"
)

// PPNPeriod represents a row in ppn_tax_period (TAX-13).
type PPNPeriod struct {
	Period       string     `json:"period"`
	Status       string     `json:"status"`
	OutputVAT    string     `json:"outputVat"`
	InputVAT     string     `json:"inputVat"`
	NetVAT       string     `json:"netVat"`
	Notes        string     `json:"notes"`
	LockedBy     string     `json:"lockedBy"`
	LockedAt     *time.Time `json:"lockedAt"`
	ReopenedBy   string     `json:"reopenedBy"`
	ReopenedAt   *time.Time `json:"reopenedAt"`
	ReopenReason string     `json:"reopenReason"`
	UpdatedAt    *time.Time `json:"updatedAt"`
}

// PPNSummary summarizes Output VAT, Input VAT, Net VAT, lock status, e-Faktur counts,
// and input VAT match counts for a YYYY-MM period (TAX-07, TAX-13).
type PPNSummary struct {
	Period             string            `json:"period"`
	BranchID           string            `json:"branchId"`
	OutputVAT          string            `json:"outputVat"`
	InputVAT           string            `json:"inputVat"`
	NetVAT             string            `json:"netVat"`
	Sources            map[string]string `json:"sources,omitempty"`
	LockStatus         string            `json:"lockStatus"`
	LockedBy           string            `json:"lockedBy"`
	LockedAt           *time.Time        `json:"lockedAt"`
	ReopenReason       string            `json:"reopenReason"`
	EFakturCounts      map[string]int    `json:"efakturCounts"`
	InputVATMatchCount map[string]int    `json:"inputVatMatchCounts"`
}

// InputVATMatch represents a row in input_vat_match (TAX-13).
type InputVATMatch struct {
	ID            string    `json:"id"`
	Period        string    `json:"period"`
	VendorBillID  string    `json:"vendorBillId"`
	VendorNPWP    string    `json:"vendorNpwp"`
	InvoiceNumber string    `json:"invoiceNumber"`
	InvoiceDate   string    `json:"invoiceDate"`
	ERPDpp        string    `json:"erpDpp"`
	ERPVat        string    `json:"erpVat"`
	CoretaxDpp    string    `json:"coretaxDpp"`
	CoretaxVat    string    `json:"coretaxVat"`
	MatchStatus   string    `json:"matchStatus"`
	Notes         string    `json:"notes"`
	UpdatedBy     string    `json:"updatedBy"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// InputVATImportRow represents one row imported from Coretax input VAT data.
type InputVATImportRow struct {
	VendorNPWP    string `json:"vendorNpwp"`
	InvoiceNumber string `json:"invoiceNumber"`
	InvoiceDate   string `json:"invoiceDate"`
	DPP           string `json:"dpp"`
	VAT           string `json:"vat"`
	Notes         string `json:"notes"`
}

var validInputVATMatchStatuses = map[string]bool{
	"cocok":         true,
	"beda":          true,
	"hanya_erp":     true,
	"hanya_coretax": true,
}

// computeVATTotals sums posted VAT across all sources (C-10); nil branches means the whole company.
func computeVATTotals(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, start, end time.Time, branches []string) (outputVAT, inputVAT, netVAT decimal.Decimal, err error) {
	out, in, net, _, err := computeVATTotalsDetailed(ctx, q, start, end, branches)
	return out, in, net, err
}

func computeVATTotalsDetailed(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, start, end time.Time, branches []string) (outputVAT, inputVAT, netVAT decimal.Decimal, sources map[string]string, err error) {
	var siStr, posSaleStr, posRetStr, cnStr, vbStr, dnStr string
	err = q.QueryRow(ctx, `
		SELECT COALESCE(SUM(tax_total), 0)::numeric(20,2)::text
		FROM sales_invoice
		WHERE status = 'posted'
		  AND posting_date >= $1 AND posting_date < $2
		  AND ($3::text[] IS NULL OR branch_id = ANY($3))
	`, start, end, branches).Scan(&siStr)
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, err
	}
	err = q.QueryRow(ctx, `
		SELECT COALESCE(SUM(tax_total), 0)::numeric(20,2)::text
		FROM pos_sale
		WHERE status = 'posted' AND kind = 'sale'
		  AND posting_date >= $1 AND posting_date < $2
		  AND ($3::text[] IS NULL OR branch_id = ANY($3))
	`, start, end, branches).Scan(&posSaleStr)
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, err
	}
	err = q.QueryRow(ctx, `
		SELECT COALESCE(SUM(tax_total), 0)::numeric(20,2)::text
		FROM pos_sale
		WHERE status = 'posted' AND kind = 'return'
		  AND posting_date >= $1 AND posting_date < $2
		  AND ($3::text[] IS NULL OR branch_id = ANY($3))
	`, start, end, branches).Scan(&posRetStr)
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, err
	}
	err = q.QueryRow(ctx, `
		SELECT COALESCE(SUM(tax_total), 0)::numeric(20,2)::text
		FROM credit_note
		WHERE status = 'posted'
		  AND posting_date >= $1 AND posting_date < $2
		  AND ($3::text[] IS NULL OR branch_id = ANY($3))
	`, start, end, branches).Scan(&cnStr)
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, err
	}
	err = q.QueryRow(ctx, `
		SELECT COALESCE(SUM(tax_total), 0)::numeric(20,2)::text
		FROM vendor_bill
		WHERE status = 'posted'
		  AND posting_date >= $1 AND posting_date < $2
		  AND ($3::text[] IS NULL OR branch_id = ANY($3))
	`, start, end, branches).Scan(&vbStr)
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, err
	}
	err = q.QueryRow(ctx, `
		SELECT COALESCE(SUM(tax_total), 0)::numeric(20,2)::text
		FROM debit_note
		WHERE status = 'posted'
		  AND posting_date >= $1 AND posting_date < $2
		  AND ($3::text[] IS NULL OR branch_id = ANY($3))
	`, start, end, branches).Scan(&dnStr)
	if err != nil {
		return decimal.Zero, decimal.Zero, decimal.Zero, nil, err
	}

	siVAT, _ := decimal.NewFromString(siStr)
	posSaleVAT, _ := decimal.NewFromString(posSaleStr)
	posRetVAT, _ := decimal.NewFromString(posRetStr)
	cnVAT, _ := decimal.NewFromString(cnStr)
	vbVAT, _ := decimal.NewFromString(vbStr)
	dnVAT, _ := decimal.NewFromString(dnStr)

	outputVAT = siVAT.Add(posSaleVAT).Sub(posRetVAT).Sub(cnVAT)
	inputVAT = vbVAT.Sub(dnVAT)
	sources = map[string]string{
		"salesInvoice": shared.FormatMoney(siVAT),
		"posSale":      shared.FormatMoney(posSaleVAT),
		"posReturn":    shared.FormatMoney(posRetVAT.Neg()),
		"creditNote":   shared.FormatMoney(cnVAT.Neg()),
		"vendorBill":   shared.FormatMoney(vbVAT),
		"debitNote":    shared.FormatMoney(dnVAT.Neg()),
	}
	return outputVAT, inputVAT, outputVAT.Sub(inputVAT), sources, nil
}

// GetPPNSummary returns PPN Keluaran - PPN Masukan, lock status, e-Faktur status
// counts, and input VAT match counts for a period (TAX-07, TAX-13).
func (s *Service) GetPPNSummary(ctx context.Context, period, branchID string, allowedBranchIDs []string) (*PPNSummary, error) {
	start, end, normPeriod, err := parsePeriod(period)
	if err != nil {
		return nil, err
	}
	br := strings.TrimSpace(branchID)
	branches := append([]string{}, allowedBranchIDs...)
	if br != "" {
		branches = []string{br}
	}

	outVAT, inVAT, netVAT, sources, err := computeVATTotalsDetailed(ctx, s.pool, start, end, branches)
	if err != nil {
		return nil, shared.Internal("gagal menghitung ringkasan PPN", err)
	}

	summary := &PPNSummary{
		Period:             normPeriod,
		BranchID:           br,
		OutputVAT:          shared.FormatMoney(outVAT),
		InputVAT:           shared.FormatMoney(inVAT),
		NetVAT:             shared.FormatMoney(netVAT),
		Sources:            sources,
		LockStatus:         "open",
		EFakturCounts:      map[string]int{"belum": 0, "diekspor": 0, "disetujui_djp": 0, "pengganti": 0, "batal": 0},
		InputVATMatchCount: map[string]int{"cocok": 0, "beda": 0, "hanya_erp": 0, "hanya_coretax": 0},
	}

	var lockedBy, reopenReason string
	var lockedAt *time.Time
	err = s.pool.QueryRow(ctx, `
		SELECT status, COALESCE(locked_by, ''), locked_at, COALESCE(reopen_reason, '')
		FROM ppn_tax_period
		WHERE period = $1
	`, normPeriod).Scan(&summary.LockStatus, &lockedBy, &lockedAt, &reopenReason)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("gagal membaca status masa PPN", err)
	}
	summary.LockedBy = lockedBy
	summary.LockedAt = lockedAt
	summary.ReopenReason = reopenReason

	efRows, err := s.pool.Query(ctx, `
		SELECT efaktur_status, COUNT(*)::int
		FROM sales_invoice
		WHERE status = 'posted'
		  AND posting_date >= $1 AND posting_date < $2
		  AND branch_id = ANY($3)
		GROUP BY efaktur_status
	`, start, end, branches)
	if err != nil {
		return nil, shared.Internal("gagal menghitung status e-Faktur", err)
	}
	for efRows.Next() {
		var st string
		var cnt int
		if err := efRows.Scan(&st, &cnt); err != nil {
			efRows.Close()
			return nil, shared.Internal("gagal membaca hitungan status e-Faktur", err)
		}
		summary.EFakturCounts[st] = cnt
	}
	efRows.Close()

	matchRows, err := s.pool.Query(ctx, `
		SELECT match_status, COUNT(*)::int
		FROM input_vat_match
		WHERE period = $1
		GROUP BY match_status
	`, normPeriod)
	if err != nil {
		return nil, shared.Internal("gagal menghitung status pencocokan PPN masukan", err)
	}
	for matchRows.Next() {
		var st string
		var cnt int
		if err := matchRows.Scan(&st, &cnt); err != nil {
			matchRows.Close()
			return nil, shared.Internal("gagal membaca hitungan pencocokan PPN masukan", err)
		}
		summary.InputVATMatchCount[st] = cnt
	}
	matchRows.Close()

	return summary, nil
}

// LockPPNPeriod computes VAT totals and upserts ppn_tax_period with status='locked' (TAX-13).
func (s *Service) LockPPNPeriod(ctx context.Context, actorID, period, reason string) (*PPNPeriod, error) {
	start, end, normPeriod, err := parsePeriod(period)
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("gagal memulai transaksi kunci masa PPN", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	outVAT, inVAT, netVAT, err := computeVATTotals(ctx, tx, start, end, nil)
	if err != nil {
		return nil, shared.Internal("gagal menghitung total PPN untuk kunci masa", err)
	}

	var prevStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM ppn_tax_period WHERE period = $1 FOR UPDATE`, normPeriod).Scan(&prevStatus)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("gagal memeriksa masa PPN", err)
	}

	notes := strings.TrimSpace(reason)
	var out PPNPeriod
	err = tx.QueryRow(ctx, `
		INSERT INTO ppn_tax_period (period, status, output_vat, input_vat, net_vat, notes, locked_by, locked_at, updated_at)
		VALUES ($1, 'locked', $2::numeric(20,2), $3::numeric(20,2), $4::numeric(20,2), NULLIF($5, ''), $6, now(), now())
		ON CONFLICT (period) DO UPDATE SET
			status = 'locked',
			output_vat = EXCLUDED.output_vat,
			input_vat = EXCLUDED.input_vat,
			net_vat = EXCLUDED.net_vat,
			notes = COALESCE(EXCLUDED.notes, ppn_tax_period.notes),
			locked_by = EXCLUDED.locked_by,
			locked_at = now(),
			updated_at = now()
		RETURNING
			period, status, output_vat::text, input_vat::text, net_vat::text,
			COALESCE(notes, ''), COALESCE(locked_by, ''), locked_at,
			COALESCE(reopened_by, ''), reopened_at, COALESCE(reopen_reason, ''), updated_at
	`, normPeriod, shared.FormatMoney(outVAT), shared.FormatMoney(inVAT), shared.FormatMoney(netVAT), notes, strings.TrimSpace(actorID)).Scan(
		&out.Period, &out.Status, &out.OutputVAT, &out.InputVAT, &out.NetVAT,
		&out.Notes, &out.LockedBy, &out.LockedAt,
		&out.ReopenedBy, &out.ReopenedAt, &out.ReopenReason, &out.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("gagal mengunci masa PPN", err)
	}

	if err := writeAuditTx(ctx, tx, actorID, "ppn_period.locked", "ppn_tax_period", normPeriod, nil, map[string]any{
		"status": prevStatus,
	}, map[string]any{
		"status":    out.Status,
		"outputVat": out.OutputVAT,
		"inputVat":  out.InputVAT,
		"netVat":    out.NetVAT,
	}, notes); err != nil {
		return nil, shared.Internal("gagal menulis audit log kunci masa PPN", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("gagal menyimpan kunci masa PPN", err)
	}
	return &out, nil
}

// ReopenPPNPeriod unlocks a locked PPN period. Reason is mandatory (TAX-13).
func (s *Service) ReopenPPNPeriod(ctx context.Context, actorID, period, reason string) (*PPNPeriod, error) {
	_, _, normPeriod, err := parsePeriod(period)
	if err != nil {
		return nil, err
	}
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		return nil, shared.BadRequest("alasan (reason) wajib diisi untuk membuka kembali masa PPN")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("gagal memulai transaksi buka masa PPN", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM ppn_tax_period WHERE period = $1 FOR UPDATE`, normPeriod).Scan(&prevStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound(fmt.Sprintf("masa PPN %s belum pernah dikunci", normPeriod))
	}
	if err != nil {
		return nil, shared.Internal("gagal membaca masa PPN", err)
	}

	var out PPNPeriod
	err = tx.QueryRow(ctx, `
		UPDATE ppn_tax_period
		SET
			status = 'open',
			reopened_by = $1,
			reopened_at = now(),
			reopen_reason = $2,
			updated_at = now()
		WHERE period = $3
		RETURNING
			period, status, output_vat::text, input_vat::text, net_vat::text,
			COALESCE(notes, ''), COALESCE(locked_by, ''), locked_at,
			COALESCE(reopened_by, ''), reopened_at, COALESCE(reopen_reason, ''), updated_at
	`, strings.TrimSpace(actorID), cleanReason, normPeriod).Scan(
		&out.Period, &out.Status, &out.OutputVAT, &out.InputVAT, &out.NetVAT,
		&out.Notes, &out.LockedBy, &out.LockedAt,
		&out.ReopenedBy, &out.ReopenedAt, &out.ReopenReason, &out.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("gagal membuka kembali masa PPN", err)
	}

	if err := writeAuditTx(ctx, tx, actorID, "ppn_period.reopened", "ppn_tax_period", normPeriod, nil, map[string]any{
		"status": prevStatus,
	}, map[string]any{
		"status": out.Status,
	}, cleanReason); err != nil {
		return nil, shared.Internal("gagal menulis audit log buka masa PPN", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("gagal menyimpan pembukaan masa PPN", err)
	}
	return &out, nil
}

// ListInputVATMatches returns input VAT matching records for a period (TAX-13).
func (s *Service) ListInputVATMatches(ctx context.Context, period, status string) ([]InputVATMatch, error) {
	_, _, normPeriod, err := parsePeriod(period)
	if err != nil {
		return nil, err
	}

	where := `WHERE period = $1`
	args := []any{normPeriod}
	if st := strings.TrimSpace(status); st != "" {
		if !validInputVATMatchStatuses[st] {
			return nil, shared.BadRequest(fmt.Sprintf("status pencocokan PPN masukan tidak valid: %s", st))
		}
		where += ` AND match_status = $2`
		args = append(args, st)
	}

	query := fmt.Sprintf(`
		SELECT
			id,
			period,
			COALESCE(vendor_bill_id, ''),
			COALESCE(vendor_npwp, ''),
			invoice_number,
			COALESCE(to_char(invoice_date, 'YYYY-MM-DD'), ''),
			erp_dpp::text,
			erp_vat::text,
			coretax_dpp::text,
			coretax_vat::text,
			match_status,
			COALESCE(notes, ''),
			COALESCE(updated_by, ''),
			updated_at
		FROM input_vat_match
		%s
		ORDER BY match_status ASC, invoice_number ASC, id ASC
	`, where)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, shared.Internal("gagal memuat pencocokan PPN masukan", err)
	}
	defer rows.Close()

	out := make([]InputVATMatch, 0)
	for rows.Next() {
		var m InputVATMatch
		if err := rows.Scan(
			&m.ID, &m.Period, &m.VendorBillID, &m.VendorNPWP, &m.InvoiceNumber, &m.InvoiceDate,
			&m.ERPDpp, &m.ERPVat, &m.CoretaxDpp, &m.CoretaxVat,
			&m.MatchStatus, &m.Notes, &m.UpdatedBy, &m.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("gagal membaca baris pencocokan PPN masukan", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("gagal menyelesaikan query pencocokan PPN masukan", err)
	}
	return out, nil
}

// ImportInputVATMatches replaces a period's matching entries by comparing imported
// Coretax input VAT rows against posted vendor_bill rows by vendor_bill_no / number,
// classifying each as cocok, beda, hanya_coretax, or hanya_erp (TAX-13).
func (s *Service) ImportInputVATMatches(ctx context.Context, actorID, period string, rows []InputVATImportRow) ([]InputVATMatch, error) {
	start, end, normPeriod, err := parsePeriod(period)
	if err != nil {
		return nil, err
	}

	type parsedImport struct {
		vendorNPWP    string
		invoiceNumber string
		invoiceDate   *string
		dpp           decimal.Decimal
		vat           decimal.Decimal
		notes         string
	}
	parsed := make([]parsedImport, 0, len(rows))
	for i, r := range rows {
		invNo := strings.TrimSpace(r.InvoiceNumber)
		if invNo == "" {
			return nil, shared.BadRequest(fmt.Sprintf("baris %d: invoiceNumber wajib diisi", i+1))
		}
		dppDec, err := parseDecimalStrict(r.DPP, fmt.Sprintf("baris %d dpp", i+1))
		if err != nil {
			return nil, err
		}
		vatDec, err := parseDecimalStrict(r.VAT, fmt.Sprintf("baris %d vat", i+1))
		if err != nil {
			return nil, err
		}
		var datePtr *string
		if strings.TrimSpace(r.InvoiceDate) != "" {
			_, normDate, err := parseDate(r.InvoiceDate)
			if err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("baris %d: %s", i+1, err.Error()))
			}
			datePtr = &normDate
		}
		parsed = append(parsed, parsedImport{
			vendorNPWP:    strings.TrimSpace(r.VendorNPWP),
			invoiceNumber: invNo,
			invoiceDate:   datePtr,
			dpp:           shared.RoundMoney(dppDec),
			vat:           shared.RoundMoney(vatDec),
			notes:         strings.TrimSpace(r.Notes),
		})
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("gagal memulai transaksi impor PPN masukan", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	type erpBill struct {
		id           string
		vendorBillNo string
		docNumber    string
		vendorNPWP   string
		postingDate  string
		dpp          decimal.Decimal
		vat          decimal.Decimal
	}
	billRows, err := tx.Query(ctx, `
		SELECT
			vb.id,
			vb.vendor_bill_no,
			COALESCE(vb.number, ''),
			COALESCE(p.npwp, ''),
			to_char(vb.posting_date, 'YYYY-MM-DD'),
			(vb.subtotal - vb.discount_total)::numeric(20,2)::text,
			vb.tax_total::numeric(20,2)::text
		FROM vendor_bill vb
		LEFT JOIN party p ON p.id = vb.vendor_id
		WHERE vb.status = 'posted'
		  AND vb.posting_date >= $1 AND vb.posting_date < $2
		ORDER BY vb.posting_date ASC, vb.vendor_bill_no ASC
	`, start, end)
	if err != nil {
		return nil, shared.Internal("gagal memuat tagihan pemasok untuk pencocokan", err)
	}
	bills := make([]erpBill, 0)
	byVendorBillNo := make(map[string]*erpBill)
	for billRows.Next() {
		var b erpBill
		var dppStr, vatStr string
		if err := billRows.Scan(&b.id, &b.vendorBillNo, &b.docNumber, &b.vendorNPWP, &b.postingDate, &dppStr, &vatStr); err != nil {
			billRows.Close()
			return nil, shared.Internal("gagal membaca tagihan pemasok", err)
		}
		b.dpp, _ = decimal.NewFromString(dppStr)
		b.vat, _ = decimal.NewFromString(vatStr)
		bills = append(bills, b)
	}
	billRows.Close()

	for i := range bills {
		b := &bills[i]
		key1 := strings.ToLower(strings.TrimSpace(b.vendorBillNo))
		if key1 != "" {
			byVendorBillNo[key1] = b
		}
		if key2 := strings.ToLower(strings.TrimSpace(b.docNumber)); key2 != "" {
			byVendorBillNo[key2] = b
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM input_vat_match WHERE period = $1`, normPeriod); err != nil {
		return nil, shared.Internal("gagal membersihkan data pencocokan lama", err)
	}

	matchedBillIDs := make(map[string]bool)
	results := make([]InputVATMatch, 0, len(parsed)+len(bills))
	actor := strings.TrimSpace(actorID)

	for _, imp := range parsed {
		key := strings.ToLower(imp.invoiceNumber)
		bill, found := byVendorBillNo[key]

		var (
			id          = shared.NewID("ivm")
			billID      *string
			npwp        = imp.vendorNPWP
			erpDpp      = decimal.Zero
			erpVat      = decimal.Zero
			matchStatus = "hanya_coretax"
		)
		if found {
			matchedBillIDs[bill.id] = true
			idCopy := bill.id
			billID = &idCopy
			if npwp == "" {
				npwp = bill.vendorNPWP
			}
			erpDpp = bill.dpp
			erpVat = bill.vat
			if erpDpp.Equal(imp.dpp) && erpVat.Equal(imp.vat) {
				matchStatus = "cocok"
			} else {
				matchStatus = "beda"
			}
		}

		var out InputVATMatch
		err = tx.QueryRow(ctx, `
			INSERT INTO input_vat_match (
				id, period, vendor_bill_id, vendor_npwp, invoice_number, invoice_date,
				erp_dpp, erp_vat, coretax_dpp, coretax_vat, match_status, notes, updated_by, updated_at
			) VALUES (
				$1, $2, $3, NULLIF($4, ''), $5, $6::date,
				$7::numeric(20,2), $8::numeric(20,2), $9::numeric(20,2), $10::numeric(20,2),
				$11, NULLIF($12, ''), NULLIF($13, ''), now()
			)
			RETURNING
				id, period, COALESCE(vendor_bill_id, ''), COALESCE(vendor_npwp, ''),
				invoice_number, COALESCE(to_char(invoice_date, 'YYYY-MM-DD'), ''),
				erp_dpp::text, erp_vat::text, coretax_dpp::text, coretax_vat::text,
				match_status, COALESCE(notes, ''), COALESCE(updated_by, ''), updated_at
		`, id, normPeriod, billID, npwp, imp.invoiceNumber, imp.invoiceDate,
			shared.FormatMoney(erpDpp), shared.FormatMoney(erpVat),
			shared.FormatMoney(imp.dpp), shared.FormatMoney(imp.vat),
			matchStatus, imp.notes, actor,
		).Scan(
			&out.ID, &out.Period, &out.VendorBillID, &out.VendorNPWP, &out.InvoiceNumber, &out.InvoiceDate,
			&out.ERPDpp, &out.ERPVat, &out.CoretaxDpp, &out.CoretaxVat,
			&out.MatchStatus, &out.Notes, &out.UpdatedBy, &out.UpdatedAt,
		)
		if err != nil {
			return nil, shared.Internal("gagal menyimpan hasil pencocokan PPN masukan", err)
		}
		results = append(results, out)
	}

	// Create hanya_erp entries for posted vendor bills not matched by any Coretax row.
	for _, b := range bills {
		if matchedBillIDs[b.id] {
			continue
		}
		id := shared.NewID("ivm")
		billID := b.id
		invNo := b.vendorBillNo
		if strings.TrimSpace(invNo) == "" {
			invNo = b.docNumber
		}
		var out InputVATMatch
		err = tx.QueryRow(ctx, `
			INSERT INTO input_vat_match (
				id, period, vendor_bill_id, vendor_npwp, invoice_number, invoice_date,
				erp_dpp, erp_vat, coretax_dpp, coretax_vat, match_status, notes, updated_by, updated_at
			) VALUES (
				$1, $2, $3, NULLIF($4, ''), $5, $6::date,
				$7::numeric(20,2), $8::numeric(20,2), 0.00, 0.00,
				'hanya_erp', NULL, NULLIF($9, ''), now()
			)
			RETURNING
				id, period, COALESCE(vendor_bill_id, ''), COALESCE(vendor_npwp, ''),
				invoice_number, COALESCE(to_char(invoice_date, 'YYYY-MM-DD'), ''),
				erp_dpp::text, erp_vat::text, coretax_dpp::text, coretax_vat::text,
				match_status, COALESCE(notes, ''), COALESCE(updated_by, ''), updated_at
		`, id, normPeriod, &billID, b.vendorNPWP, invNo, b.postingDate,
			shared.FormatMoney(b.dpp), shared.FormatMoney(b.vat), actor,
		).Scan(
			&out.ID, &out.Period, &out.VendorBillID, &out.VendorNPWP, &out.InvoiceNumber, &out.InvoiceDate,
			&out.ERPDpp, &out.ERPVat, &out.CoretaxDpp, &out.CoretaxVat,
			&out.MatchStatus, &out.Notes, &out.UpdatedBy, &out.UpdatedAt,
		)
		if err != nil {
			return nil, shared.Internal("gagal menyimpan entri hanya_erp PPN masukan", err)
		}
		results = append(results, out)
	}

	if err := writeAuditTx(ctx, tx, actorID, "input_vat_match.imported", "input_vat_match", normPeriod, nil, nil, map[string]any{
		"period":       normPeriod,
		"importedRows": len(parsed),
		"totalResults": len(results),
	}, "impor pencocokan PPN masukan Coretax"); err != nil {
		return nil, shared.Internal("gagal menulis audit log impor PPN masukan", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("gagal menyimpan pencocokan PPN masukan", err)
	}
	return results, nil
}
