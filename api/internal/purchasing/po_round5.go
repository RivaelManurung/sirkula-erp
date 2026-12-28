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

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// --- PO-31: Ambil baris dari penawaran pemasok (RFQ Quote) ---

// QuoteLinePreview mengembalikan baris penawaran pemasok untuk mengisi form PO (PO-31).
type QuoteLinePreview struct {
	SourceQuoteLineID string  `json:"sourceQuoteLineId"`
	RFQLineID         string  `json:"rfqLineId"`
	ItemID            string  `json:"itemId"`
	ItemSku           string  `json:"itemSku"`
	ItemName          string  `json:"itemName"`
	UOMID             string  `json:"uomId"`
	UOMName           string  `json:"uomName"`
	ConversionFactor  string  `json:"conversionFactor"`
	Qty               string  `json:"qty"`
	UnitPrice         string  `json:"unitPrice,omitempty"`
	LineTotal         string  `json:"lineTotal,omitempty"`
	WarehouseID       *string `json:"warehouseId"`
	Notes             *string `json:"notes"`
}

// QuotePreview mengembalikan ringkasan penawaran pemasok beserta barisnya (PO-31).
type QuotePreview struct {
	QuoteID      string             `json:"quoteId"`
	RFQID        string             `json:"rfqId"`
	BranchID     string             `json:"branchId"`
	VendorID     string             `json:"vendorId"`
	VendorName   string             `json:"vendorName"`
	QuoteDate    string             `json:"quoteDate"`
	PaymentTerms *string            `json:"paymentTerms"`
	TotalAmount  string             `json:"totalAmount,omitempty"`
	Notes        *string            `json:"notes"`
	Lines        []QuoteLinePreview `json:"lines"`
}

// GetQuoteLinesForPO membaca penawaran pemasok beserta baris, harga, dan satuan (PO-31).
func (s *Service) GetQuoteLinesForPO(ctx context.Context, actor *auth.Actor, quoteID string) (*QuotePreview, error) {
	var q QuotePreview
	err := s.pool.QueryRow(ctx, `
		SELECT rq.id, rq.rfq_id, r.branch_id, rq.vendor_id, COALESCE(p.name, ''),
		       rq.quote_date::text, rq.payment_terms, rq.total_amount::text, rq.notes
		FROM rfq_quote rq
		JOIN rfq r ON r.id = rq.rfq_id
		LEFT JOIN party p ON p.id = rq.vendor_id
		WHERE rq.id = $1
	`, strings.TrimSpace(quoteID)).Scan(
		&q.QuoteID, &q.RFQID, &q.BranchID, &q.VendorID, &q.VendorName,
		&q.QuoteDate, &q.PaymentTerms, &q.TotalAmount, &q.Notes,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penawaran pemasok tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca penawaran pemasok.", err)
	}
	if err := auth.Authorize(actor, "purchase_orders:view", q.BranchID); err != nil {
		return nil, err
	}
	hideCost := actor.ShouldHideCostForBranch("purchase_orders:view", q.BranchID)
	if hideCost {
		q.TotalAmount = ""
	}
	rows, err := s.pool.Query(ctx, `
		SELECT rql.id, rl.id, rl.item_id, COALESCE(i.sku, ''), COALESCE(i.name, ''),
		       rl.uom_id, COALESCE(u.name, ''), rl.qty::text, rql.unit_price::text,
		       rql.line_total::text, rl.warehouse_id, COALESCE(rql.notes, rl.notes)
		FROM rfq_quote_line rql
		JOIN rfq_line rl ON rl.id = rql.rfq_line_id
		LEFT JOIN item i ON i.id = rl.item_id
		LEFT JOIN uom u ON u.id = rl.uom_id
		WHERE rql.quote_id = $1
		ORDER BY rl.line_no
	`, q.QuoteID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris penawaran pemasok.", err)
	}
	defer rows.Close()
	q.Lines = []QuoteLinePreview{}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai pembacaan satuan.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for rows.Next() {
		var l QuoteLinePreview
		if err := rows.Scan(
			&l.SourceQuoteLineID, &l.RFQLineID, &l.ItemID, &l.ItemSku, &l.ItemName,
			&l.UOMID, &l.UOMName, &l.Qty, &l.UnitPrice, &l.LineTotal, &l.WarehouseID, &l.Notes,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris penawaran pemasok.", err)
		}
		factor, ferr := conversionFactorTx(ctx, tx, l.ItemID, l.UOMID)
		if ferr != nil {
			l.ConversionFactor = "1.000000000"
		} else {
			l.ConversionFactor = shared.FormatFactor(factor)
		}
		if hideCost {
			l.UnitPrice = ""
			l.LineTotal = ""
		}
		q.Lines = append(q.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris penawaran pemasok.", err)
	}
	return &q, nil
}

// validateSourceQuoteTx memastikan penawaran pemasok cocok dengan cabang dan pemasok PO (PO-31).
func validateSourceQuoteTx(ctx context.Context, tx pgx.Tx, branchID, vendorID, quoteID string) error {
	quoteID = strings.TrimSpace(quoteID)
	if quoteID == "" {
		return nil
	}
	var qBranch, qVendor string
	err := tx.QueryRow(ctx, `
		SELECT r.branch_id, rq.vendor_id
		FROM rfq_quote rq
		JOIN rfq r ON r.id = rq.rfq_id
		WHERE rq.id = $1
	`, quoteID).Scan(&qBranch, &qVendor)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.BadRequest("Penawaran pemasok tidak ditemukan.")
	}
	if err != nil {
		return shared.Internal("Gagal membaca penawaran pemasok.", err)
	}
	if qBranch != branchID {
		return shared.BadRequest("Penawaran pemasok berasal dari cabang lain.")
	}
	if qVendor != vendorID {
		return shared.BadRequest("Penawaran pemasok bukan milik pemasok yang dipilih.")
	}
	return nil
}

// --- PO-34: Snapshot alamat & kontak pemasok, alamat kirim & tagih ---

type poAddressSnapshots struct {
	VendorAddressID         *string
	VendorAddressSnapshot   *string
	VendorContactID         *string
	VendorContactSnapshot   *string
	ShippingAddressID       *string
	ShippingAddressSnapshot *string
	BillingAddressID        *string
	BillingAddressSnapshot  *string
}

func formatPartyAddress(addr, city, postal string) string {
	parts := []string{}
	if s := strings.TrimSpace(addr); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(city); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(postal); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

func formatPartyContact(name, roleTitle, phone, email string) string {
	parts := []string{}
	if s := strings.TrimSpace(name); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(roleTitle); s != "" {
		parts = append(parts, "("+s+")")
	}
	meta := []string{}
	if s := strings.TrimSpace(phone); s != "" {
		meta = append(meta, s)
	}
	if s := strings.TrimSpace(email); s != "" {
		meta = append(meta, s)
	}
	res := strings.Join(parts, " ")
	if len(meta) > 0 {
		if res != "" {
			res += " — "
		}
		res += strings.Join(meta, " / ")
	}
	return res
}

func resolvePOAddressesTx(ctx context.Context, tx pgx.Tx, branchID, vendorID string, in POInput, prev *PurchaseOrder) (poAddressSnapshots, error) {
	var out poAddressSnapshots
	if prev != nil {
		out.VendorAddressID = prev.VendorAddressID
		out.VendorAddressSnapshot = prev.VendorAddressSnapshot
		out.VendorContactID = prev.VendorContactID
		out.VendorContactSnapshot = prev.VendorContactSnapshot
		out.ShippingAddressID = prev.ShippingAddressID
		out.ShippingAddressSnapshot = prev.ShippingAddressSnapshot
		out.BillingAddressID = prev.BillingAddressID
		out.BillingAddressSnapshot = prev.BillingAddressSnapshot
	}

	// Vendor address
	if vID := strings.TrimSpace(in.VendorAddressID); vID != "" {
		var addr, city, postal string
		err := tx.QueryRow(ctx, `
			SELECT COALESCE(address, ''), COALESCE(city, ''), COALESCE(postal_code, '')
			FROM party_address WHERE id = $1 AND party_id = $2
		`, vID, vendorID).Scan(&addr, &city, &postal)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, shared.BadRequest("Alamat pemasok tidak ditemukan.")
		}
		if err != nil {
			return out, shared.Internal("Gagal membaca alamat pemasok.", err)
		}
		out.VendorAddressID = &vID
		snap := formatPartyAddress(addr, city, postal)
		out.VendorAddressSnapshot = strPtr(snap)
	} else if strings.TrimSpace(in.VendorAddressSnapshot) != "" {
		out.VendorAddressSnapshot = strPtr(in.VendorAddressSnapshot)
	} else if prev == nil || (vendorID != prev.VendorID) {
		var vID, addr, city, postal string
		err := tx.QueryRow(ctx, `
			SELECT id, COALESCE(address, ''), COALESCE(city, ''), COALESCE(postal_code, '')
			FROM party_address WHERE party_id = $1
			ORDER BY is_default DESC, (address_type = 'billing') DESC, created_at ASC LIMIT 1
		`, vendorID).Scan(&vID, &addr, &city, &postal)
		if err == nil {
			out.VendorAddressID = &vID
			out.VendorAddressSnapshot = strPtr(formatPartyAddress(addr, city, postal))
		}
	}

	// Vendor contact
	if cID := strings.TrimSpace(in.VendorContactID); cID != "" {
		var name, roleTitle, phone, email string
		err := tx.QueryRow(ctx, `
			SELECT COALESCE(name, ''), COALESCE(role_title, ''), COALESCE(phone, ''), COALESCE(email, '')
			FROM party_contact WHERE id = $1 AND party_id = $2
		`, cID, vendorID).Scan(&name, &roleTitle, &phone, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, shared.BadRequest("Kontak pemasok tidak ditemukan.")
		}
		if err != nil {
			return out, shared.Internal("Gagal membaca kontak pemasok.", err)
		}
		out.VendorContactID = &cID
		out.VendorContactSnapshot = strPtr(formatPartyContact(name, roleTitle, phone, email))
	} else if strings.TrimSpace(in.VendorContactSnapshot) != "" {
		out.VendorContactSnapshot = strPtr(in.VendorContactSnapshot)
	} else if prev == nil || (vendorID != prev.VendorID) {
		var cID, name, roleTitle, phone, email string
		err := tx.QueryRow(ctx, `
			SELECT id, COALESCE(name, ''), COALESCE(role_title, ''), COALESCE(phone, ''), COALESCE(email, '')
			FROM party_contact WHERE party_id = $1
			ORDER BY is_primary DESC, created_at ASC LIMIT 1
		`, vendorID).Scan(&cID, &name, &roleTitle, &phone, &email)
		if err == nil {
			out.VendorContactID = &cID
			out.VendorContactSnapshot = strPtr(formatPartyContact(name, roleTitle, phone, email))
		}
	}

	// Shipping address (from branch or explicit snapshot)
	if sID := strings.TrimSpace(in.ShippingAddressID); sID != "" {
		var addr string
		err := tx.QueryRow(ctx, `SELECT COALESCE(address, '') FROM branch WHERE id = $1`, sID).Scan(&addr)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT COALESCE(address, '') FROM party_address WHERE id = $1`, sID).Scan(&addr)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return out, shared.BadRequest("Alamat kirim tidak ditemukan.")
		}
		if err != nil {
			return out, shared.Internal("Gagal membaca alamat kirim.", err)
		}
		out.ShippingAddressID = &sID
		out.ShippingAddressSnapshot = strPtr(addr)
	} else if strings.TrimSpace(in.ShippingAddressSnapshot) != "" {
		out.ShippingAddressSnapshot = strPtr(in.ShippingAddressSnapshot)
	} else if prev == nil {
		var addr string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(address, '') FROM branch WHERE id = $1`, branchID).Scan(&addr); err == nil && strings.TrimSpace(addr) != "" {
			out.ShippingAddressID = &branchID
			out.ShippingAddressSnapshot = strPtr(addr)
		}
	}

	// Billing address (from company or explicit snapshot)
	if bID := strings.TrimSpace(in.BillingAddressID); bID != "" {
		var addr string
		err := tx.QueryRow(ctx, `SELECT COALESCE(address, '') FROM company WHERE id = $1`, bID).Scan(&addr)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT COALESCE(address, '') FROM branch WHERE id = $1`, bID).Scan(&addr)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT COALESCE(address, '') FROM party_address WHERE id = $1`, bID).Scan(&addr)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return out, shared.BadRequest("Alamat tagih tidak ditemukan.")
		}
		if err != nil {
			return out, shared.Internal("Gagal membaca alamat tagih.", err)
		}
		out.BillingAddressID = &bID
		out.BillingAddressSnapshot = strPtr(addr)
	} else if strings.TrimSpace(in.BillingAddressSnapshot) != "" {
		out.BillingAddressSnapshot = strPtr(in.BillingAddressSnapshot)
	} else if prev == nil {
		var cID, addr string
		if err := tx.QueryRow(ctx, `SELECT id, COALESCE(address, '') FROM company LIMIT 1`).Scan(&cID, &addr); err == nil && strings.TrimSpace(addr) != "" {
			out.BillingAddressID = &cID
			out.BillingAddressSnapshot = strPtr(addr)
		}
	}

	return out, nil
}

// --- PO-35: Jadwal bayar dari termin ---

// POPaymentScheduleLine adalah baris jadwal bayar PO (PO-35).
type POPaymentScheduleLine struct {
	ID             string  `json:"id"`
	LineNo         int     `json:"lineNo"`
	DueDate        string  `json:"dueDate"`
	PortionPercent string  `json:"portionPercent"`
	Amount         string  `json:"amount"`
	Description    *string `json:"description"`
}

// POPaymentScheduleInput adalah input jadwal bayar PO (PO-35).
type POPaymentScheduleInput struct {
	DueDate        string `json:"dueDate"`
	PortionPercent string `json:"portionPercent"`
	Description    string `json:"description"`
}

func savePOPaymentScheduleTx(ctx context.Context, tx pgx.Tx, poID, docDate, paymentTermID string, grandTotal decimal.Decimal, inputs []POPaymentScheduleInput) error {
	if _, err := tx.Exec(ctx, `DELETE FROM purchase_order_payment_schedule WHERE po_id = $1`, poID); err != nil {
		return shared.Internal("Gagal memperbarui jadwal bayar PO.", err)
	}
	schedule := inputs
	if len(schedule) == 0 && strings.TrimSpace(paymentTermID) != "" {
		rows, err := tx.Query(ctx, `
			SELECT portion_percent::text, days, base
			FROM payment_term_line
			WHERE payment_term_id = $1
			ORDER BY line_no
		`, paymentTermID)
		if err != nil {
			return shared.Internal("Gagal membaca termin pembayaran.", err)
		}
		defer rows.Close()
		baseDate, _ := time.Parse("2006-01-02", docDate)
		for rows.Next() {
			var pctStr, base string
			var days int
			if err := rows.Scan(&pctStr, &days, &base); err != nil {
				return shared.Internal("Gagal memindai termin pembayaran.", err)
			}
			due := baseDate
			if base == "end_of_month" {
				due = time.Date(baseDate.Year(), baseDate.Month()+1, 0, 0, 0, 0, 0, time.UTC)
			}
			due = due.AddDate(0, 0, days)
			schedule = append(schedule, POPaymentScheduleInput{
				DueDate:        due.Format("2006-01-02"),
				PortionPercent: pctStr,
				Description:    fmt.Sprintf("Termin %d hari (%s%%)", days, pctStr),
			})
		}
		if err := rows.Err(); err != nil {
			return shared.Internal("Gagal membaca termin pembayaran.", err)
		}
	}
	if len(schedule) == 0 {
		return nil
	}

	hundred := decimal.NewFromInt(100)
	sumPct := decimal.Zero
	pcts := make([]decimal.Decimal, len(schedule))
	for i, s := range schedule {
		if !validDate(strings.TrimSpace(s.DueDate)) {
			return shared.BadRequest("Jadwal bayar baris " + itoa(i+1) + ": tanggal jatuh tempo tidak valid.")
		}
		pct, err := shared.ParseRate(s.PortionPercent)
		if err != nil || !pct.IsPositive() || pct.GreaterThan(hundred) {
			return shared.BadRequest("Jadwal bayar baris " + itoa(i+1) + ": porsi persen harus di antara 0 dan 100.")
		}
		pcts[i] = pct
		sumPct = sumPct.Add(pct)
	}
	if !sumPct.Equal(hundred) {
		return shared.BadRequest("Jumlah porsi jadwal bayar harus tepat 100% (saat ini " + sumPct.StringFixed(4) + "%).")
	}

	allocated := decimal.Zero
	for i, s := range schedule {
		var amt decimal.Decimal
		if i == len(schedule)-1 {
			amt = grandTotal.Sub(allocated)
			if amt.IsNegative() {
				amt = decimal.Zero
			}
		} else {
			amt = grandTotal.Mul(pcts[i]).DivRound(hundred, 2)
			allocated = allocated.Add(amt)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO purchase_order_payment_schedule (id, po_id, line_no, due_date, portion_percent, amount, description)
			VALUES ($1, $2, $3, $4::date, $5::numeric, $6::numeric, $7)
		`, shared.NewID("pops"), poID, i+1, strings.TrimSpace(s.DueDate), pcts[i].StringFixed(4), shared.FormatMoney(amt), strPtr(s.Description)); err != nil {
			return shared.Internal("Gagal menyimpan jadwal bayar PO.", err)
		}
	}
	return nil
}

func loadPOPaymentScheduleTx(ctx context.Context, tx pgx.Tx, poID string) ([]POPaymentScheduleLine, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, line_no, due_date::text, portion_percent::text, amount::text, description
		FROM purchase_order_payment_schedule
		WHERE po_id = $1
		ORDER BY line_no
	`, poID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca jadwal bayar PO.", err)
	}
	defer rows.Close()
	out := []POPaymentScheduleLine{}
	for rows.Next() {
		var l POPaymentScheduleLine
		if err := rows.Scan(&l.ID, &l.LineNo, &l.DueDate, &l.PortionPercent, &l.Amount, &l.Description); err != nil {
			return nil, shared.Internal("Gagal memindai jadwal bayar PO.", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// --- PO-36: Tahan dan lepas PO dengan alasan ---

func (s *Service) HoldPurchaseOrder(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*PurchaseOrder, error) {
	return s.setPOHold(ctx, actor, id, version, true, reason, meta)
}

func (s *Service) ReleasePurchaseOrder(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*PurchaseOrder, error) {
	return s.setPOHold(ctx, actor, id, version, false, reason, meta)
}

func (s *Service) setPOHold(ctx context.Context, actor *auth.Actor, id string, version int, hold bool, reason string, meta system.AuditMeta) (*PurchaseOrder, error) {
	prev, err := s.getPurchaseOrder(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:post", prev.BranchID); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id FROM purchase_order WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci PO.", err)
	}
	d, err := s.loadPOTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Purchase order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status != "posted" && d.Status != "approved" {
		return nil, shared.Conflict("Hanya PO yang sudah disetujui atau terkonfirmasi yang dapat ditahan atau dilepas.")
	}
	if d.OnHold == hold {
		if hold {
			return nil, shared.Conflict("PO sudah dalam status ditahan.")
		}
		return nil, shared.Conflict("PO tidak sedang ditahan.")
	}
	if hold {
		if _, err := tx.Exec(ctx, `
			UPDATE purchase_order SET on_hold = true, hold_reason = $2, held_by = $3, held_at = now(),
				version = version + 1, updated_at = now()
			WHERE id = $1
		`, id, reason, actor.ID); err != nil {
			return nil, shared.Internal("Gagal menahan PO.", err)
		}
	} else {
		if _, err := tx.Exec(ctx, `
			UPDATE purchase_order SET on_hold = false, released_by = $2, released_at = now(), release_reason = $3,
				version = version + 1, updated_at = now()
			WHERE id = $1
		`, id, actor.ID, reason); err != nil {
			return nil, shared.Internal("Gagal melepas tahanan PO.", err)
		}
	}
	out, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	action := "purchase_order_hold"
	if !hold {
		action = "purchase_order_release"
	}
	if err := writeDocAuditTx(ctx, tx, actor, action, "purchase_order", out.ID, out.BranchID, d, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan status tahan PO.", err)
	}
	scrubPOCost(actor, out)
	return out, nil
}

// ensurePONotOnHoldTx menolak penerimaan atau tagihan bila PO sedang ditahan (PO-36).
func ensurePONotOnHoldTx(ctx context.Context, tx pgx.Tx, poID, action string) error {
	if strings.TrimSpace(poID) == "" {
		return nil
	}
	var onHold bool
	var holdReason *string
	err := tx.QueryRow(ctx, `SELECT on_hold, hold_reason FROM purchase_order WHERE id = $1`, poID).Scan(&onHold, &holdReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return shared.Internal("Gagal memeriksa status tahan PO.", err)
	}
	if onHold {
		msg := "Purchase order sedang ditahan dan tidak dapat " + action + "."
		if holdReason != nil && strings.TrimSpace(*holdReason) != "" {
			msg += " Alasan: " + strings.TrimSpace(*holdReason)
		}
		return shared.Conflict(msg)
	}
	return nil
}

// --- PO-37: Diskon total (header) dan pembulatan ---

type poHeaderDiscountResult struct {
	HeaderDiscountPercent decimal.Decimal
	HeaderDiscountAmount  decimal.Decimal
	RoundingAdjustment    decimal.Decimal
	DiscountTotal         decimal.Decimal
	TaxTotal              decimal.Decimal
	GrandTotal            decimal.Decimal
}

func applyPOHeaderDiscountTx(
	ctx context.Context,
	tx pgx.Tx,
	poID string,
	hdrDiscPctRaw, hdrDiscAmtRaw, roundingRaw string,
	lineDiscTotal, chargesTotal decimal.Decimal,
) (poHeaderDiscountResult, error) {
	var res poHeaderDiscountResult
	var err error
	if strings.TrimSpace(hdrDiscPctRaw) != "" {
		res.HeaderDiscountPercent, err = shared.ParseRate(hdrDiscPctRaw)
		if err != nil || res.HeaderDiscountPercent.IsNegative() || res.HeaderDiscountPercent.GreaterThan(decimal.NewFromInt(100)) {
			return res, shared.BadRequest("Persen diskon total harus di antara 0 dan 100.")
		}
	}
	if strings.TrimSpace(hdrDiscAmtRaw) != "" {
		res.HeaderDiscountAmount, err = shared.ParseMoney(hdrDiscAmtRaw)
		if err != nil || res.HeaderDiscountAmount.IsNegative() {
			return res, shared.BadRequest("Nominal diskon total tidak valid.")
		}
	}
	if res.HeaderDiscountPercent.IsPositive() && res.HeaderDiscountAmount.IsPositive() {
		return res, shared.BadRequest("Pilih salah satu: persen diskon total atau nominal diskon total.")
	}
	if strings.TrimSpace(roundingRaw) != "" {
		res.RoundingAdjustment, err = shared.ParseMoney(roundingRaw)
		if err != nil {
			return res, shared.BadRequest("Penyesuaian pembulatan tidak valid.")
		}
	}

	type lineCalc struct {
		id             string
		lineNet        decimal.Decimal
		priceInclusive bool
		taxRatePct     decimal.Decimal
		dppNum         int
		dppDen         int
		taxTreatment   string
		origTaxBase    decimal.Decimal
		origTax        decimal.Decimal
		origTotal      decimal.Decimal
	}
	rows, err := tx.Query(ctx, `
		SELECT id, line_net::text, price_inclusive, tax_rate_percent::text, dpp_numerator, dpp_denominator,
		       COALESCE(tax_treatment, ''), tax_base::text, tax_amount::text, line_total::text
		FROM purchase_order_line
		WHERE po_id = $1
		ORDER BY line_no
	`, poID)
	if err != nil {
		return res, shared.Internal("Gagal membaca baris PO untuk alokasi diskon.", err)
	}
	lines := []lineCalc{}
	netSum := decimal.Zero
	for rows.Next() {
		var l lineCalc
		var netStr, rateStr, tbStr, taStr, totStr string
		if err := rows.Scan(&l.id, &netStr, &l.priceInclusive, &rateStr, &l.dppNum, &l.dppDen,
			&l.taxTreatment, &tbStr, &taStr, &totStr); err != nil {
			rows.Close()
			return res, shared.Internal("Gagal memindai baris PO.", err)
		}
		l.lineNet, _ = decimal.NewFromString(netStr)
		l.taxRatePct, _ = decimal.NewFromString(rateStr)
		l.origTaxBase, _ = decimal.NewFromString(tbStr)
		l.origTax, _ = decimal.NewFromString(taStr)
		l.origTotal, _ = decimal.NewFromString(totStr)
		netSum = netSum.Add(l.lineNet)
		lines = append(lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, shared.Internal("Gagal membaca baris PO.", err)
	}

	targetDisc := decimal.Zero
	if res.HeaderDiscountPercent.IsPositive() {
		targetDisc = netSum.Mul(res.HeaderDiscountPercent).DivRound(decimal.NewFromInt(100), 2)
	} else if res.HeaderDiscountAmount.IsPositive() {
		targetDisc = res.HeaderDiscountAmount.Round(2)
	}
	if targetDisc.GreaterThan(netSum) {
		return res, shared.BadRequest("Diskon total melebihi jumlah neto baris PO.")
	}
	res.HeaderDiscountAmount = targetDisc

	// Cari indeks baris terakhir dengan lineNet > 0 untuk menerima sisa pembulatan.
	lastPosIdx := -1
	for i := range lines {
		if lines[i].lineNet.IsPositive() {
			lastPosIdx = i
		}
	}

	allocatedSum := decimal.Zero
	taxTotal := decimal.Zero
	linesTotal := decimal.Zero
	hundred := decimal.NewFromInt(100)

	for i, l := range lines {
		alloc := decimal.Zero
		if targetDisc.IsPositive() && netSum.IsPositive() && l.lineNet.IsPositive() {
			if i == lastPosIdx {
				alloc = targetDisc.Sub(allocatedSum)
			} else {
				alloc = targetDisc.Mul(l.lineNet).DivRound(netSum, 2)
				allocatedSum = allocatedSum.Add(alloc)
			}
			if alloc.GreaterThan(l.lineNet) {
				alloc = l.lineNet
			}
		}
		effNet := l.lineNet.Sub(alloc)
		taxBase := effNet
		taxAmt := decimal.Zero
		lineTot := effNet
		if targetDisc.IsZero() {
			// Tidak ada diskon header: pertahankan hasil computeLineAmounts asli.
			taxBase = l.origTaxBase
			taxAmt = l.origTax
			lineTot = l.origTotal
		} else {
			if l.taxTreatment == "kena" || l.taxRatePct.IsPositive() {
				dppNum := l.dppNum
				dppDen := l.dppDen
				if dppDen <= 0 {
					dppNum, dppDen = 1, 1
				}
				taxBase = effNet.Mul(decimal.NewFromInt(int64(dppNum))).DivRound(decimal.NewFromInt(int64(dppDen)), 2)
				taxAmt = taxBase.Mul(l.taxRatePct).DivRound(hundred, 2)
			}
			lineTot = effNet.Add(taxAmt)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE purchase_order_line
			SET allocated_header_discount = $2::numeric,
			    tax_base = $3::numeric,
			    tax_amount = $4::numeric,
			    line_total = $5::numeric
			WHERE id = $1
		`, l.id, shared.FormatMoney(alloc), shared.FormatMoney(taxBase), shared.FormatMoney(taxAmt), shared.FormatMoney(lineTot)); err != nil {
			return res, shared.Internal("Gagal menyimpan alokasi diskon total baris PO.", err)
		}
		taxTotal = taxTotal.Add(taxAmt)
		linesTotal = linesTotal.Add(lineTot)
	}

	res.DiscountTotal = lineDiscTotal.Add(targetDisc)
	res.TaxTotal = taxTotal
	res.GrandTotal = linesTotal.Add(chargesTotal).Add(res.RoundingAdjustment)
	return res, nil
}

// --- PO-38: Mata uang asing & konfigurasi kurs PPN valas (PRD V-33) ---

// FXVATRateConfig adalah konfigurasi perlakuan kurs PPN valas (V-33).
type FXVATRateConfig struct {
	Mode     string `json:"mode"`
	Verified bool   `json:"verified"`
	Note     string `json:"note"`
}

func loadFXVATRateConfigTx(ctx context.Context, tx pgx.Tx) FXVATRateConfig {
	cfg := FXVATRateConfig{
		Mode:     "transaction_rate",
		Verified: false,
		Note:     "Perlakuan kurs untuk PPN valas belum diverifikasi akuntan (PRD V-33).",
	}
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT value FROM system_setting WHERE key = 'fx_vat_rate_basis'`).Scan(&raw); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	return cfg
}

// resolvePOCurrencyAndRateTx memvalidasi mata uang & kurs PO (tanpa mengarang kurs).
func resolvePOCurrencyAndRateTx(ctx context.Context, tx pgx.Tx, currencyRaw, rateRaw, docDate string) (string, decimal.Decimal, *string, error) {
	curr := strings.ToUpper(strings.TrimSpace(currencyRaw))
	if curr == "" {
		curr = "IDR"
	}
	if curr == "IDR" {
		return "IDR", decimal.NewFromInt(1), nil, nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM currency WHERE code = $1 AND active = true)`, curr).Scan(&exists); err != nil || !exists {
		return "", decimal.Zero, nil, shared.BadRequest("Mata uang " + curr + " tidak ditemukan atau tidak aktif.")
	}
	rate := decimal.Zero
	if strings.TrimSpace(rateRaw) != "" {
		var err error
		rate, err = shared.ParseRate(rateRaw)
		if err != nil || !rate.IsPositive() {
			// Coba ParseQty / decimal langsung untuk mendukung kurs besar > 10000 dengan desimal.
			d, derr := decimal.NewFromString(strings.TrimSpace(rateRaw))
			if derr != nil || !d.IsPositive() {
				return "", decimal.Zero, nil, shared.BadRequest("Kurs mata uang harus angka lebih dari 0.")
			}
			rate = d
		}
	} else {
		var rStr string
		err := tx.QueryRow(ctx, `
			SELECT rate::text FROM exchange_rate
			WHERE currency_code = $1 AND rate_date <= $2::date
			ORDER BY rate_date DESC, created_at DESC LIMIT 1
		`, curr, docDate).Scan(&rStr)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", decimal.Zero, nil, shared.BadRequest("Kurs " + curr + " pada atau sebelum " + docDate + " belum tersedia. Isi kurs secara manual atau tambahkan kurs bertanggal.")
		}
		if err != nil {
			return "", decimal.Zero, nil, shared.Internal("Gagal membaca kurs mata uang.", err)
		}
		rate, _ = decimal.NewFromString(rStr)
	}
	cfg := loadFXVATRateConfigTx(ctx, tx)
	var warn *string
	if !cfg.Verified {
		msg := "Peringatan: perlakuan kurs PPN valas (" + cfg.Mode + ") belum diverifikasi akuntan (PRD V-33)."
		if strings.TrimSpace(cfg.Note) != "" {
			msg = cfg.Note
		}
		warn = &msg
	}
	return curr, rate, warn, nil
}
