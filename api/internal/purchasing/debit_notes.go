package purchasing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// DebitNote is a purchase price correction note without stock movement (PUR-19).
type DebitNote struct {
	ID           string          `json:"id"`
	Number       *string         `json:"number"`
	BranchID     string          `json:"branchId"`
	DocDate      string          `json:"docDate"`
	PostingDate  string          `json:"postingDate"`
	VendorID     string          `json:"vendorId"`
	VendorName   string          `json:"vendorName,omitempty"`
	BillID       *string         `json:"billId"`
	BillNumber   string          `json:"billNumber,omitempty"`
	Direction    string          `json:"direction"`
	Reason       string          `json:"reason"`
	Status       string          `json:"status"`
	Version      int             `json:"version"`
	Subtotal     string          `json:"subtotal"`
	TaxTotal     string          `json:"taxTotal"`
	GrandTotal   string          `json:"grandTotal"`
	PeriodID     *string         `json:"periodId"`
	Notes        *string         `json:"notes"`
	CancelReason *string         `json:"cancelReason"`
	PrintCount   int             `json:"printCount"`
	CreatedBy    string          `json:"createdBy"`
	ApprovedBy   *string         `json:"approvedBy"`
	PostedBy     *string         `json:"postedBy"`
	PostedAt     *string         `json:"postedAt"`
	CreatedAt    string          `json:"createdAt"`
	UpdatedAt    string          `json:"updatedAt"`
	Lines        []DebitNoteLine `json:"lines,omitempty"`
	Approval     *approvalInfo   `json:"approval,omitempty"`
}

type DebitNoteLine struct {
	ID          string  `json:"id"`
	LineNo      int     `json:"lineNo"`
	Description string  `json:"description"`
	ItemID      *string `json:"itemId"`
	Qty         string  `json:"qty"`
	UnitPrice   string  `json:"unitPrice"`
	TaxCodeID   *string `json:"taxCodeId"`
	TaxRate     string  `json:"taxRatePercent"`
	TaxBase     string  `json:"taxBase"`
	TaxAmount   string  `json:"taxAmount"`
	LineNet     string  `json:"lineNet"`
	LineTotal   string  `json:"lineTotal"`
}

type DebitNoteLineInput struct {
	Description string `json:"description"`
	ItemID      string `json:"itemId"`
	Qty         string `json:"qty"`
	UnitPrice   string `json:"unitPrice"`
	TaxCodeID   string `json:"taxCodeId"`
}

type DebitNoteInput struct {
	BranchID    string               `json:"branchId"`
	DocDate     string               `json:"docDate"`
	PostingDate string               `json:"postingDate"`
	VendorID    string               `json:"vendorId"`
	BillID      string               `json:"billId"`
	Direction   string               `json:"direction"`
	Reason      string               `json:"reason"`
	Notes       string               `json:"notes"`
	Lines       []DebitNoteLineInput `json:"lines"`
}

const debitNoteCols = `d.id, d.number, d.branch_id, d.doc_date::text, d.posting_date::text, d.vendor_id, COALESCE(v.name, ''),
	d.bill_id, COALESCE(b.number, ''), d.direction, d.reason, d.status, d.version, d.subtotal::text, d.tax_total::text, d.grand_total::text,
	d.period_id, d.notes, d.cancel_reason, d.print_count, d.created_by, d.approved_by, d.posted_by, d.posted_at::text,
	d.created_at::text, d.updated_at::text`

func debitNoteSelect() string {
	return `SELECT ` + debitNoteCols + ` FROM debit_note d
		LEFT JOIN party v ON v.id = d.vendor_id LEFT JOIN vendor_bill b ON b.id = d.bill_id`
}

func scanDebitNote(row pgx.Row) (*DebitNote, error) {
	var d DebitNote
	err := row.Scan(&d.ID, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate, &d.VendorID, &d.VendorName,
		&d.BillID, &d.BillNumber, &d.Direction, &d.Reason, &d.Status, &d.Version, &d.Subtotal, &d.TaxTotal, &d.GrandTotal,
		&d.PeriodID, &d.Notes, &d.CancelReason, &d.PrintCount, &d.CreatedBy, &d.ApprovedBy, &d.PostedBy, &d.PostedAt,
		&d.CreatedAt, &d.UpdatedAt)
	return &d, err
}

func (s *Service) loadDebitNoteTx(ctx context.Context, tx pgx.Tx, id string) (*DebitNote, error) {
	d, err := scanDebitNote(tx.QueryRow(ctx, debitNoteSelect()+` WHERE d.id = $1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id, line_no, description, item_id, qty::text, unit_price::text, tax_code_id, tax_rate_percent::text,
		tax_base::text, tax_amount::text, line_net::text, line_total::text FROM debit_note_line WHERE debit_note_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris nota koreksi.", err)
	}
	defer rows.Close()
	d.Lines = []DebitNoteLine{}
	for rows.Next() {
		var l DebitNoteLine
		if err := rows.Scan(&l.ID, &l.LineNo, &l.Description, &l.ItemID, &l.Qty, &l.UnitPrice, &l.TaxCodeID, &l.TaxRate,
			&l.TaxBase, &l.TaxAmount, &l.LineNet, &l.LineTotal); err != nil {
			return nil, shared.Internal("Gagal memindai baris nota koreksi.", err)
		}
		d.Lines = append(d.Lines, l)
	}
	return d, rows.Err()
}

func (s *Service) ListDebitNotes(ctx context.Context, actor *auth.Actor, branchID, vendorID, status string, limit, offset int) ([]DebitNote, int, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", ""); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	rows, err := s.pool.Query(ctx, `SELECT `+debitNoteCols+`, count(*) OVER()
		FROM debit_note d LEFT JOIN party v ON v.id = d.vendor_id LEFT JOIN vendor_bill b ON b.id = d.bill_id
		WHERE ($1 = '' OR d.branch_id = $1) AND ($2 = '' OR d.vendor_id = $2) AND ($3 = '' OR d.status = $3)
		ORDER BY d.created_at DESC, d.id DESC LIMIT $4 OFFSET $5`,
		strings.TrimSpace(branchID), strings.TrimSpace(vendorID), strings.TrimSpace(status), limit, offset)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca nota koreksi.", err)
	}
	defer rows.Close()
	out := []DebitNote{}
	total := 0
	for rows.Next() {
		var d DebitNote
		var c int
		if err := rows.Scan(&d.ID, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate, &d.VendorID, &d.VendorName,
			&d.BillID, &d.BillNumber, &d.Direction, &d.Reason, &d.Status, &d.Version, &d.Subtotal, &d.TaxTotal, &d.GrandTotal,
			&d.PeriodID, &d.Notes, &d.CancelReason, &d.PrintCount, &d.CreatedBy, &d.ApprovedBy, &d.PostedBy, &d.PostedAt,
			&d.CreatedAt, &d.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai nota koreksi.", err)
		}
		total = c
		if actor.HasBranch(d.BranchID) {
			out = append(out, d)
		}
	}
	return out, total, rows.Err()
}

func (s *Service) GetDebitNote(ctx context.Context, actor *auth.Actor, id string) (*DebitNote, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", ""); err != nil {
		return nil, err
	}
	d, err := scanDebitNote(s.pool.QueryRow(ctx, debitNoteSelect()+` WHERE d.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Nota koreksi tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca nota koreksi.", err)
	}
	if err := auth.Authorize(actor, "invoices_payments:view", d.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	out, err := s.loadDebitNoteTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca nota koreksi.", err)
	}
	out.Approval, _ = latestApprovalTx(ctx, tx, "debit_note", id)
	return out, nil
}

func saveDebitNoteLinesTx(ctx context.Context, tx pgx.Tx, noteID, docDate string, inputs []DebitNoteLineInput) (subtotal, taxTotal, grand decimal.Decimal, err error) {
	if len(inputs) == 0 {
		return subtotal, taxTotal, grand, shared.BadRequest("Minimal satu baris nota koreksi harus diisi.")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM debit_note_line WHERE debit_note_id = $1`, noteID); err != nil {
		return subtotal, taxTotal, grand, shared.Internal("Gagal mengganti baris nota koreksi.", err)
	}
	for i, in := range inputs {
		lineNo := i + 1
		desc := strings.TrimSpace(in.Description)
		if desc == "" {
			return subtotal, taxTotal, grand, shared.BadRequest("Baris " + itoa(lineNo) + ": keterangan wajib diisi.")
		}
		qty, err := shared.ParseQty(strings.TrimSpace(in.Qty))
		if err != nil || !qty.IsPositive() {
			return subtotal, taxTotal, grand, shared.BadRequest("Baris " + itoa(lineNo) + ": jumlah tidak valid.")
		}
		price, err := shared.ParseMoney(strings.TrimSpace(in.UnitPrice))
		if err != nil {
			return subtotal, taxTotal, grand, shared.BadRequest("Baris " + itoa(lineNo) + ": harga satuan tidak valid.")
		}
		snap, err := resolveTaxTx(ctx, tx, strings.TrimSpace(in.TaxCodeID), docDate)
		if err != nil {
			return subtotal, taxTotal, grand, err
		}
		la, err := computeLineAmounts(qty, price, decimal.Zero, snap)
		if err != nil {
			return subtotal, taxTotal, grand, err
		}
		var itemID *string
		if strings.TrimSpace(in.ItemID) != "" {
			v := strings.TrimSpace(in.ItemID)
			itemID = &v
		}
		var rateID, treatment *string
		if snap != nil {
			rateID = strPtr(snap.TaxRateID)
			t := snap.Treatment
			treatment = &t
		}
		if _, err := tx.Exec(ctx, `INSERT INTO debit_note_line (id, debit_note_id, line_no, description, item_id, qty, unit_price,
			tax_code_id, tax_rate_id, tax_treatment, price_inclusive, tax_rate_percent, dpp_numerator, dpp_denominator, tax_base, tax_amount, line_net, line_total)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::numeric,$8,$9,$10,$11,$12::numeric,$13,$14,$15::numeric,$16::numeric,$17::numeric,$18::numeric)`,
			shared.NewID("dnl"), noteID, lineNo, desc, itemID, qty.String(), price.String(), strPtr(snap.TaxCodeID), rateID, treatment,
			snap.PriceInclusive, snap.RatePercent.String(), snap.DPPNum, snap.DPPDen,
			shared.FormatMoney(la.TaxBase), shared.FormatMoney(la.Tax), shared.FormatMoney(la.Net), shared.FormatMoney(la.Total)); err != nil {
			return subtotal, taxTotal, grand, shared.Internal("Gagal menyimpan baris nota koreksi.", err)
		}
		subtotal = subtotal.Add(la.Net)
		taxTotal = taxTotal.Add(la.Tax)
		grand = grand.Add(la.Total)
	}
	return subtotal, taxTotal, grand, nil
}

func (s *Service) CreateDebitNote(ctx context.Context, actor *auth.Actor, in DebitNoteInput, meta system.AuditMeta) (*DebitNote, error) {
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
	if in.Direction == "" {
		in.Direction = "debit"
	}
	if in.Direction != "debit" && in.Direction != "credit" {
		return nil, shared.BadRequest("Arah nota koreksi tidak valid.")
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, shared.BadRequest("Alasan koreksi harga wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var vendorID, branchID, billStatus string
	var hold bool
	if err := tx.QueryRow(ctx, `SELECT vendor_id, branch_id, status, payment_hold FROM vendor_bill WHERE id = $1`, in.BillID).Scan(&vendorID, &branchID, &billStatus, &hold); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.BadRequest("Tagihan yang dikoreksi tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca tagihan.", err)
	}
	if billStatus != "posted" {
		return nil, shared.Conflict("Nota koreksi hanya untuk tagihan yang sudah diposting.")
	}
	if in.BranchID != "" && in.BranchID != branchID {
		return nil, shared.BadRequest("Cabang nota koreksi harus sama dengan cabang tagihan.")
	}
	if in.VendorID != "" && in.VendorID != vendorID {
		return nil, shared.BadRequest("Pemasok nota koreksi harus sama dengan pemasok tagihan.")
	}
	id := shared.NewID("dnote")
	if _, err := tx.Exec(ctx, `INSERT INTO debit_note (id, branch_id, doc_date, posting_date, vendor_id, bill_id, direction, reason, status, notes, created_by)
		VALUES ($1,$2,$3::date,$4::date,$5,$6,$7,$8,'draft',$9,$10)`,
		id, branchID, in.DocDate, in.PostingDate, vendorID, in.BillID, in.Direction, strings.TrimSpace(in.Reason), strPtr(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan nota koreksi.", err)
	}
	sub, tax, grand, err := saveDebitNoteLinesTx(ctx, tx, id, in.DocDate, in.Lines)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE debit_note SET subtotal = $2::numeric, tax_total = $3::numeric, grand_total = $4::numeric WHERE id = $1`,
		id, shared.FormatMoney(sub), shared.FormatMoney(tax), shared.FormatMoney(grand)); err != nil {
		return nil, shared.Internal("Gagal memperbarui total nota koreksi.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit nota koreksi.", err)
	}
	_ = meta
	return s.GetDebitNote(ctx, actor, id)
}

func (s *Service) UpdateDebitNote(ctx context.Context, actor *auth.Actor, id string, version int, in DebitNoteInput, meta system.AuditMeta) (*DebitNote, error) {
	prev, err := s.GetDebitNote(ctx, actor, id)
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
	if err := tx.QueryRow(ctx, `SELECT status, version FROM debit_note WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		return nil, shared.Internal("Gagal mengunci nota koreksi.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya nota koreksi draft yang dapat diubah.")
	}
	sub, tax, grand, err := saveDebitNoteLinesTx(ctx, tx, id, in.DocDate, in.Lines)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE debit_note SET doc_date = $2::date, posting_date = $3::date, reason = $4, notes = $5,
		subtotal = $6::numeric, tax_total = $7::numeric, grand_total = $8::numeric, version = version + 1, updated_at = now() WHERE id = $1`,
		id, in.DocDate, in.PostingDate, strings.TrimSpace(in.Reason), strPtr(in.Notes), shared.FormatMoney(sub), shared.FormatMoney(tax), shared.FormatMoney(grand)); err != nil {
		return nil, shared.Internal("Gagal memperbarui nota koreksi.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit nota koreksi.", err)
	}
	_ = meta
	return s.GetDebitNote(ctx, actor, id)
}

func (s *Service) SubmitDebitNote(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*DebitNote, error) {
	prev, err := s.GetDebitNote(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	if err := submitGeneric(ctx, s, actor, "debit_note", id, version, prev.BranchID, prev.GrandTotal, meta); err != nil {
		return nil, err
	}
	return s.GetDebitNote(ctx, actor, id)
}

func (s *Service) PostDebitNote(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*DebitNote, error) {
	prev, err := s.GetDebitNote(ctx, actor, id)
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
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "debit_note_post", actor.ID, hashRequest("debit_note_post", id, itoa(version)))
		if err != nil {
			return nil, err
		}
		if !claimed {
			var out DebitNote
			if err := json.Unmarshal(cached, &out); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &out, nil
		}
	}
	d, err := s.loadDebitNoteTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci nota koreksi.", err)
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM debit_note WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci nota koreksi.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status != "draft" && d.Status != "approved" {
		return nil, shared.Conflict("Nota koreksi tidak dapat diposting pada status saat ini.")
	}
	for _, ln := range d.Lines {
		if !mustDec(ln.Qty).IsPositive() {
			return nil, shared.BadRequest("Baris " + itoa(ln.LineNo) + ": jumlah harus lebih dari 0.")
		}
		if mustDec(ln.UnitPrice).IsNegative() {
			return nil, shared.BadRequest("Baris " + itoa(ln.LineNo) + ": harga satuan tidak boleh negatif.")
		}
	}
	if err := requireApprovalTx(ctx, tx, "debit_note", d.BranchID, d.Status, mustDec(d.GrandTotal)); err != nil {
		return nil, err
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, d.PostingDate)
	if err != nil {
		return nil, err
	}
	payableAcc, err := resolvePayableAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	varianceAcc, err := resolveVarianceAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	taxInputAcc, err := resolveTaxInputAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	grand := mustDec(d.GrandTotal)
	net := mustDec(d.Subtotal)
	tax := mustDec(d.TaxTotal)
	if d.BillID != nil && d.Direction == "debit" {
		outstanding, err := billOutstandingTx(ctx, tx, *d.BillID)
		if err != nil {
			return nil, err
		}
		if grand.GreaterThan(outstanding) {
			return nil, shared.Conflict("Nilai nota koreksi melebihi sisa utang tagihan.")
		}
	}
	var jLines []accounting.JournalLineInput
	if d.Direction == "debit" {
		// Price decrease: Dr Utang Usaha / Cr Selisih Harga Beli + Cr PPN Masukan.
		jLines = append(jLines, jLine(payableAcc, d.BranchID, d.VendorID, grand, decimal.Zero, "Koreksi harga beli turun"))
		if net.IsPositive() {
			jLines = append(jLines, jLine(varianceAcc, d.BranchID, d.VendorID, decimal.Zero, net, "Selisih harga beli"))
		}
		if tax.IsPositive() {
			jLines = append(jLines, jLine(taxInputAcc, d.BranchID, d.VendorID, decimal.Zero, tax, "Koreksi PPN masukan"))
		}
	} else {
		// Price increase: Dr Selisih Harga Beli + Dr PPN Masukan / Cr Utang Usaha.
		if net.IsPositive() {
			jLines = append(jLines, jLine(varianceAcc, d.BranchID, d.VendorID, net, decimal.Zero, "Selisih harga beli"))
		}
		if tax.IsPositive() {
			jLines = append(jLines, jLine(taxInputAcc, d.BranchID, d.VendorID, tax, decimal.Zero, "Koreksi PPN masukan"))
		}
		jLines = append(jLines, jLine(payableAcc, d.BranchID, d.VendorID, decimal.Zero, grand, "Koreksi harga beli naik"))
	}
	if err := accounting.ValidateJournalBalance(jLines); err != nil {
		return nil, shared.Internal("Jurnal nota koreksi tidak seimbang: "+err.Error(), err)
	}
	number, err := system.NextDocNumberTx(ctx, tx, "DEBIT_NOTE", d.BranchID, d.PostingDate)
	if err != nil {
		return nil, err
	}
	entryID, _, err := postJournalTx(ctx, tx, actor, "DN", "DN", d.BranchID, d.PostingDate, "debit_note", d.ID, "post", "Nota koreksi harga "+number, jLines, meta)
	if err != nil {
		return nil, err
	}
	if d.BillID != nil {
		amt := grand
		if d.Direction == "credit" {
			amt = grand.Neg()
		}
		if err := accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{{
			Kind: "payable", PartyID: d.VendorID, AccountID: payableAcc, BranchID: d.BranchID,
			SourceType: "debit_note", SourceID: d.ID, TargetType: "vendor_bill", TargetID: *d.BillID,
			Amount: amt.Neg(), PostingDate: d.PostingDate, JournalEntryID: entryID,
		}}); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE debit_note SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui nota koreksi.", err)
	}
	out, err := s.loadDebitNoteTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "debit_note_post", "debit_note", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		bb, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, bb); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting nota koreksi.", err)
	}
	return out, nil
}

func (s *Service) CancelDebitNote(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*DebitNote, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	prev, err := s.GetDebitNote(ctx, actor, id)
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
	if err := tx.QueryRow(ctx, `SELECT status, version FROM debit_note WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		return nil, shared.Internal("Gagal mengunci nota koreksi.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status == "cancelled" {
		return nil, shared.Conflict("Nota koreksi sudah dibatalkan.")
	}
	today := shared.TodayDate(shared.DefaultTimezone)
	if status == "posted" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, today); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT id, kind, party_id, account_id, branch_id, target_type, target_id, amount::text, due_date::text FROM open_item_entry WHERE source_type = 'debit_note' AND source_id = $1`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca open item nota koreksi.", err)
		}
		var oi []accounting.OpenItemInput
		for rows.Next() {
			var oid, kind, party, acc, br, tt, tid, amt string
			var due *string
			if err := rows.Scan(&oid, &kind, &party, &acc, &br, &tt, &tid, &amt, &due); err != nil {
				rows.Close()
				return nil, shared.Internal("Gagal memindai open item nota koreksi.", err)
			}
			oi = append(oi, accounting.OpenItemInput{Kind: kind, PartyID: party, AccountID: acc, BranchID: br,
				SourceType: "debit_note_cancel", SourceID: id, TargetType: tt, TargetID: tid, Amount: mustDec(amt).Neg(),
				PostingDate: today, DueDate: deref(due), ReversesID: oid})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca open item nota koreksi.", err)
		}
		if len(oi) > 0 {
			if err := accounting.PostOpenItemsTx(ctx, tx, actor, oi); err != nil {
				return nil, err
			}
		}
		if err := reverseBySourceTx(ctx, tx, actor, "debit_note", id, today, "Pembatalan nota koreksi "+deref(prev.Number), meta); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE debit_note SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan nota koreksi.", err)
	}
	out, err := s.loadDebitNoteTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "debit_note_cancel", "debit_note", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan nota koreksi.", err)
	}
	return out, nil
}
