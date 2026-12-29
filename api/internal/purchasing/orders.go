package purchasing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// --- Purchase Request (PUR-01) ---

type PRLine struct {
	ID          string  `json:"id"`
	LineNo      int     `json:"lineNo"`
	ItemID      *string `json:"itemId"`
	ItemSku     string  `json:"itemSku,omitempty"`
	ItemName    string  `json:"itemName,omitempty"`
	Description string  `json:"description"`
	UOMID       *string `json:"uomId"`
	UOMName     string  `json:"uomName,omitempty"`
	Qty         string  `json:"qty"`
	QtyOrdered  string  `json:"qtyOrdered"`
	OrderStatus string  `json:"orderStatus"`
	Notes       *string `json:"notes"`
}

type PurchaseRequest struct {
	ID              string        `json:"id"`
	Number          *string       `json:"number"`
	BranchID        string        `json:"branchId"`
	DocDate         string        `json:"docDate"`
	NeededDate      *string       `json:"neededDate"`
	RequesterID     string        `json:"requesterId"`
	RequesterName   string        `json:"requesterName,omitempty"`
	Status          string        `json:"status"`
	Version         int           `json:"version"`
	Notes           *string       `json:"notes"`
	TermsTemplateID *string       `json:"termsTemplateId"`
	TermsText       *string       `json:"termsText"`
	CancelReason    *string       `json:"cancelReason"`
	CreatedBy       string        `json:"createdBy"`
	ApprovedBy      *string       `json:"approvedBy"`
	PostedBy        *string       `json:"postedBy"`
	PostedAt        *string       `json:"postedAt"`
	CreatedAt       string        `json:"createdAt"`
	UpdatedAt       string        `json:"updatedAt"`
	OrderStatus     string        `json:"orderStatus"`
	Lines           []PRLine      `json:"lines,omitempty"`
	Approval        *approvalInfo `json:"approval,omitempty"`
}

type PRLineInput struct {
	ItemID      string `json:"itemId"`
	Description string `json:"description"`
	UOMID       string `json:"uomId"`
	Qty         string `json:"qty"`
	Notes       string `json:"notes"`
}

type PRInput struct {
	Version         int           `json:"version"`
	BranchID        string        `json:"branchId"`
	DocDate         string        `json:"docDate"`
	NeededDate      string        `json:"neededDate"`
	RequesterID     string        `json:"requesterId"`
	Notes           string        `json:"notes"`
	TermsTemplateID string        `json:"termsTemplateId"`
	Lines           []PRLineInput `json:"lines"`
}

const prCols = `r.id, r.number, r.branch_id, r.doc_date::text, r.needed_date::text, r.requester_id, COALESCE(u.name, r.requester_id),
	r.status, r.version, r.notes, r.terms_template_id, r.terms_text, r.cancel_reason, r.created_by, r.approved_by, r.posted_by,
	r.posted_at::text, r.created_at::text, r.updated_at::text`

func scanPR(row pgx.Row) (*PurchaseRequest, error) {
	var p PurchaseRequest
	err := row.Scan(&p.ID, &p.Number, &p.BranchID, &p.DocDate, &p.NeededDate, &p.RequesterID, &p.RequesterName,
		&p.Status, &p.Version, &p.Notes, &p.TermsTemplateID, &p.TermsText, &p.CancelReason, &p.CreatedBy, &p.ApprovedBy, &p.PostedBy,
		&p.PostedAt, &p.CreatedAt, &p.UpdatedAt)
	return &p, err
}

func (s *Service) loadPRTx(ctx context.Context, tx pgx.Tx, id string) (*PurchaseRequest, error) {
	p, err := scanPR(tx.QueryRow(ctx, `SELECT `+prCols+` FROM purchase_request r LEFT JOIN app_user u ON u.id = r.requester_id WHERE r.id = $1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT l.id, l.line_no, l.item_id, COALESCE(i.sku, ''), COALESCE(i.name, ''), l.description, l.uom_id, COALESCE(um.name, ''),
			l.qty::text, l.notes,
			COALESCE((SELECT sum(po_l.qty) FROM purchase_order_line po_l JOIN purchase_order po ON po.id = po_l.po_id
				WHERE po_l.source_line_id = l.id AND po.status NOT IN ('cancelled')), 0)::text
		FROM purchase_request_line l
		LEFT JOIN item i ON i.id = l.item_id
		LEFT JOIN uom um ON um.id = l.uom_id
		WHERE l.request_id = $1 ORDER BY l.line_no
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris permintaan pembelian.", err)
	}
	defer rows.Close()
	p.Lines = []PRLine{}
	allOrdered, anyOrdered := true, false
	for rows.Next() {
		var l PRLine
		if err := rows.Scan(&l.ID, &l.LineNo, &l.ItemID, &l.ItemSku, &l.ItemName, &l.Description, &l.UOMID, &l.UOMName, &l.Qty, &l.Notes, &l.QtyOrdered); err != nil {
			return nil, shared.Internal("Gagal memindai baris permintaan pembelian.", err)
		}
		q, _ := decimal.NewFromString(l.Qty)
		o, _ := decimal.NewFromString(l.QtyOrdered)
		switch {
		case o.IsZero():
			l.OrderStatus = "belum"
			allOrdered = false
		case o.LessThan(q):
			l.OrderStatus = "sebagian"
			anyOrdered = true
			allOrdered = false
		default:
			l.OrderStatus = "penuh"
			anyOrdered = true
		}
		p.Lines = append(p.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris permintaan pembelian.", err)
	}
	switch {
	case !anyOrdered:
		p.OrderStatus = "belum"
	case allOrdered:
		p.OrderStatus = "penuh"
	default:
		p.OrderStatus = "sebagian"
	}
	return p, nil
}

func (s *Service) ListPurchaseRequests(ctx context.Context, actor *auth.Actor, branchID, status, q string, limit, offset int) ([]PurchaseRequest, int, error) {
	if err := auth.Authorize(actor, "purchase_orders:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	q = "%" + strings.ToLower(strings.TrimSpace(q)) + "%"
	branches := actor.AllowedBranchIDs("purchase_orders:view")
	if branches == nil {
		branches = []string{}
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+prCols+`, count(*) OVER()
		FROM purchase_request r LEFT JOIN app_user u ON u.id = r.requester_id
		WHERE ($1 = '' OR r.branch_id = $1) AND ($2 = '' OR r.status = $2)
		  AND ($3 = '%%' OR lower(COALESCE(r.number, '')) LIKE $3 OR lower(COALESCE(r.notes, '')) LIKE $3)
		  AND r.branch_id = ANY($6::text[])
		ORDER BY r.created_at DESC, r.id DESC LIMIT $4 OFFSET $5
	`, strings.TrimSpace(branchID), strings.TrimSpace(status), q, limit, offset, branches)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca permintaan pembelian.", err)
	}
	defer rows.Close()
	out := []PurchaseRequest{}
	total := 0
	for rows.Next() {
		var p PurchaseRequest
		var c int
		if err := rows.Scan(&p.ID, &p.Number, &p.BranchID, &p.DocDate, &p.NeededDate, &p.RequesterID, &p.RequesterName,
			&p.Status, &p.Version, &p.Notes, &p.TermsTemplateID, &p.TermsText, &p.CancelReason, &p.CreatedBy, &p.ApprovedBy, &p.PostedBy,
			&p.PostedAt, &p.CreatedAt, &p.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai permintaan pembelian.", err)
		}
		total = c
		if actor.HasBranchFor("purchase_orders:view", p.BranchID) {
			out = append(out, p)
		}
	}
	return out, total, rows.Err()
}

func (s *Service) GetPurchaseRequest(ctx context.Context, actor *auth.Actor, id string) (*PurchaseRequest, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	p, err := s.loadPRTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Permintaan pembelian tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:view", p.BranchID); err != nil {
		return nil, err
	}
	p.Approval, _ = latestApprovalTx(ctx, tx, "purchase_request", id)
	if p.Approval != nil {
		p.Approval.redactPurchaseAmount(actor)
	}
	return p, nil
}

func insertPRLinesTx(ctx context.Context, tx pgx.Tx, requestID string, inputs []PRLineInput) error {
	if len(inputs) == 0 {
		return shared.BadRequest("Permintaan pembelian harus memiliki minimal satu baris.")
	}
	for i, in := range inputs {
		lineNo := i + 1
		qty, err := shared.ParseQty(in.Qty)
		if err != nil || !qty.IsPositive() {
			return shared.BadRequest("Jumlah pada baris " + itoa(lineNo) + " harus lebih dari 0.")
		}
		desc := strings.TrimSpace(in.Description)
		if strings.TrimSpace(in.ItemID) == "" && desc == "" {
			return shared.BadRequest("Baris " + itoa(lineNo) + ": barang atau deskripsi wajib diisi.")
		}
		if desc == "" {
			if err := tx.QueryRow(ctx, `SELECT name FROM item WHERE id = $1`, in.ItemID).Scan(&desc); err != nil {
				return shared.BadRequest("Baris " + itoa(lineNo) + ": barang tidak ditemukan.")
			}
		}
		uomID := strings.TrimSpace(in.UOMID)
		if uomID == "" && strings.TrimSpace(in.ItemID) != "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&uomID)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO purchase_request_line (id, request_id, line_no, item_id, description, uom_id, qty, notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8)
		`, shared.NewID("prl"), requestID, lineNo, strPtr(in.ItemID), desc, strPtr(uomID), shared.FormatQty(qty), strPtr(in.Notes)); err != nil {
			return shared.Internal("Gagal menyimpan baris permintaan pembelian.", err)
		}
	}
	return nil
}

func (s *Service) CreatePurchaseRequest(ctx context.Context, actor *auth.Actor, in PRInput, meta system.AuditMeta) (*PurchaseRequest, error) {
	if err := auth.Authorize(actor, "purchase_orders:create", in.BranchID); err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	if !validDate(docDate) {
		return nil, shared.BadRequest("Tanggal dokumen tidak valid.")
	}
	if strings.TrimSpace(in.NeededDate) != "" && !validDate(in.NeededDate) {
		return nil, shared.BadRequest("Tanggal butuh tidak valid.")
	}
	requester := strings.TrimSpace(in.RequesterID)
	if requester == "" {
		requester = actor.ID
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM branch WHERE id = $1)`, in.BranchID).Scan(&exists); err != nil || !exists {
		return nil, shared.BadRequest("Cabang tidak ditemukan.")
	}
	ttID, termsText, err := resolveTermsTx(ctx, tx, in.TermsTemplateID)
	if err != nil {
		return nil, err
	}
	id := shared.NewID("pr")
	if _, err := tx.Exec(ctx, `
		INSERT INTO purchase_request (id, branch_id, doc_date, needed_date, requester_id, status, version, notes, terms_template_id, terms_text, created_by)
		VALUES ($1, $2, $3::date, $4::date, $5, 'draft', 1, $6, $7, $8, $9)
	`, id, in.BranchID, docDate, strPtr(in.NeededDate), requester, strPtr(in.Notes), strPtr(ttID), strPtr(termsText), actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat permintaan pembelian.", err)
	}
	if err := insertPRLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	out, err := s.loadPRTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_request_create", "purchase_request", out.ID, out.BranchID, nil, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit permintaan pembelian.", err)
	}
	return out, nil
}

func (s *Service) UpdatePurchaseRequest(ctx context.Context, actor *auth.Actor, id string, in PRInput, meta system.AuditMeta) (*PurchaseRequest, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	prev, err := s.loadPRTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Permintaan pembelian tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:create", prev.BranchID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM purchase_request WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci permintaan pembelian.", err)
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
	needed := deref(prev.NeededDate)
	if strings.TrimSpace(in.NeededDate) != "" {
		if !validDate(in.NeededDate) {
			return nil, shared.BadRequest("Tanggal butuh tidak valid.")
		}
		needed = strings.TrimSpace(in.NeededDate)
	}
	notes := in.Notes
	ttID := deref(prev.TermsTemplateID)
	termsText := deref(prev.TermsText)
	if strings.TrimSpace(in.TermsTemplateID) != "" && in.TermsTemplateID != ttID {
		ttID, termsText, err = resolveTermsTx(ctx, tx, in.TermsTemplateID)
		if err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE purchase_request SET doc_date = $2::date, needed_date = $3::date, notes = $4, terms_template_id = $5, terms_text = $6, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, strPtr(needed), strPtr(notes), strPtr(ttID), strPtr(termsText)); err != nil {
		return nil, shared.Internal("Gagal memperbarui permintaan pembelian.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM purchase_request_line WHERE request_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal mengganti baris permintaan pembelian.", err)
	}
	if err := insertPRLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	out, err := s.loadPRTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_request_update", "purchase_request", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit permintaan pembelian.", err)
	}
	return out, nil
}

func (s *Service) SubmitPurchaseRequest(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*PurchaseRequest, error) {
	prev, err := s.GetPurchaseRequest(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:create", prev.BranchID); err != nil {
		return nil, err
	}
	if err := submitGeneric(ctx, s, actor, "purchase_request", id, version, prev.BranchID, "0.00", meta); err != nil {
		return nil, err
	}
	return s.GetPurchaseRequest(ctx, actor, id)
}

func (s *Service) PostPurchaseRequest(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*PurchaseRequest, error) {
	prev, err := s.GetPurchaseRequest(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:post", prev.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := scanPR(tx.QueryRow(ctx, `SELECT `+prCols+` FROM purchase_request r LEFT JOIN app_user u ON u.id = r.requester_id WHERE r.id = $1 FOR UPDATE OF r`, id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci permintaan pembelian.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status != "draft" && d.Status != "approved" {
		return nil, shared.Conflict("Dokumen tidak dapat diposting pada status saat ini.")
	}
	if err := requireApprovalTx(ctx, tx, "purchase_request", d.BranchID, d.Status, decimal.Zero); err != nil {
		return nil, err
	}
	number, err := system.NextDocNumberTx(ctx, tx, "PURCHASE_REQUEST", d.BranchID, d.DocDate)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_request SET number = $2, status = 'posted', posted_by = $3, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memposting permintaan pembelian.", err)
	}
	out, err := s.loadPRTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_request_post", "purchase_request", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting permintaan pembelian.", err)
	}
	return out, nil
}

func (s *Service) CancelPurchaseRequest(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*PurchaseRequest, error) {
	prev, err := s.GetPurchaseRequest(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:cancel", prev.BranchID); err != nil {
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
	d, err := scanPR(tx.QueryRow(ctx, `SELECT `+prCols+` FROM purchase_request r LEFT JOIN app_user u ON u.id = r.requester_id WHERE r.id = $1 FOR UPDATE OF r`, id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci permintaan pembelian.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status == "cancelled" {
		return nil, shared.Conflict("Dokumen sudah dibatalkan.")
	}
	var poCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM purchase_order WHERE purchase_request_id = $1 AND status <> 'cancelled'`, id).Scan(&poCount); err != nil {
		return nil, shared.Internal("Gagal memeriksa PO terkait.", err)
	}
	if poCount > 0 {
		return nil, shared.Conflict("Permintaan pembelian sudah dipesan pada PO; batalkan PO terlebih dahulu.")
	}
	if err := expirePendingApprovalsTx(ctx, tx, "purchase_request", id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_request SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan permintaan pembelian.", err)
	}
	out, err := s.loadPRTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_request_cancel", "purchase_request", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan permintaan pembelian.", err)
	}
	return out, nil
}

// --- Purchase Order (PUR-02, PUR-14, PUR-17, ADM-26, TAX-02) ---

type POLine struct {
	ID                      string  `json:"id"`
	POID                    string  `json:"-"`
	LineNo                  int     `json:"lineNo"`
	ItemID                  string  `json:"itemId"`
	ItemSku                 string  `json:"itemSku,omitempty"`
	ItemName                string  `json:"itemName,omitempty"`
	ItemType                string  `json:"itemType,omitempty"`
	Description             *string `json:"description"`
	UOMID                   string  `json:"uomId"`
	UOMName                 string  `json:"uomName,omitempty"`
	ConversionFactor        string  `json:"conversionFactor"`
	Qty                     string  `json:"qty"`
	QtyReceived             string  `json:"qtyReceived"`
	QtyBilled               string  `json:"qtyBilled"`
	QtyReturned             string  `json:"qtyReturned"`
	UnitPrice               string  `json:"unitPrice,omitempty"`
	DiscountPercent         string  `json:"discountPercent"`
	TaxCodeID               *string `json:"taxCodeId"`
	TaxRateID               *string `json:"taxRateId"`
	TaxTreatment            *string `json:"taxTreatment"`
	PriceInclusive          bool    `json:"priceInclusive"`
	TaxRatePercent          string  `json:"taxRatePercent"`
	DPPNumerator            int     `json:"dppNumerator"`
	DPPDenominator          int     `json:"dppDenominator"`
	TaxBase                 string  `json:"taxBase,omitempty"`
	TaxAmount               string  `json:"taxAmount,omitempty"`
	LineSubtotal            string  `json:"lineSubtotal,omitempty"`
	LineDiscount            string  `json:"lineDiscount,omitempty"`
	AllocatedHeaderDiscount string  `json:"allocatedHeaderDiscount,omitempty"`
	LineNet                 string  `json:"lineNet,omitempty"`
	LineTotal               string  `json:"lineTotal,omitempty"`
	SourceLineID            *string `json:"sourceLineId"`
	SourceQuoteLineID       *string `json:"sourceQuoteLineId"`
	WarehouseID             *string `json:"warehouseId"`
	NeededDate              *string `json:"neededDate"`
	Notes                   *string `json:"notes"`
}

type POCharge struct {
	ID            string  `json:"id"`
	LineNo        int     `json:"lineNo"`
	Description   string  `json:"description"`
	Amount        string  `json:"amount,omitempty"`
	AddsToStock   bool    `json:"addsToStock"`
	AddsToPayable bool    `json:"addsToPayable"`
	AccountID     *string `json:"accountId"`
}

type PurchaseOrder struct {
	ID                      string                  `json:"id"`
	Number                  *string                 `json:"number"`
	BranchID                string                  `json:"branchId"`
	DocDate                 string                  `json:"docDate"`
	PostingDate             string                  `json:"postingDate"`
	NeededDate              *string                 `json:"neededDate"`
	VendorConfirmationNo    *string                 `json:"vendorConfirmationNo"`
	VendorConfirmationDate  *string                 `json:"vendorConfirmationDate"`
	VendorID                string                  `json:"vendorId"`
	VendorName              string                  `json:"vendorName,omitempty"`
	PaymentTermID           *string                 `json:"paymentTermId"`
	WarehouseID             string                  `json:"warehouseId"`
	WarehouseName           string                  `json:"warehouseName,omitempty"`
	PurchaseRequestID       *string                 `json:"purchaseRequestId"`
	SourceRFQQuoteID        *string                 `json:"sourceRfqQuoteId"`
	Status                  string                  `json:"status"`
	Version                 int                     `json:"version"`
	Currency                string                  `json:"currency"`
	ExchangeRate            string                  `json:"exchangeRate"`
	FXVATWarning            *string                 `json:"fxVatWarning,omitempty"`
	Subtotal                string                  `json:"subtotal,omitempty"`
	DiscountTotal           string                  `json:"discountTotal,omitempty"`
	HeaderDiscountPercent   string                  `json:"headerDiscountPercent"`
	HeaderDiscountAmount    string                  `json:"headerDiscountAmount,omitempty"`
	RoundingAdjustment      string                  `json:"roundingAdjustment,omitempty"`
	TaxTotal                string                  `json:"taxTotal,omitempty"`
	ChargesTotal            string                  `json:"chargesTotal,omitempty"`
	GrandTotal              string                  `json:"grandTotal,omitempty"`
	ShortClosed             bool                    `json:"shortClosed"`
	ShortCloseReason        *string                 `json:"shortCloseReason"`
	OnHold                  bool                    `json:"onHold"`
	HoldReason              *string                 `json:"holdReason"`
	HeldBy                  *string                 `json:"heldBy"`
	HeldAt                  *string                 `json:"heldAt"`
	ReleasedBy              *string                 `json:"releasedBy"`
	ReleasedAt              *string                 `json:"releasedAt"`
	ReleaseReason           *string                 `json:"releaseReason"`
	VendorAddressID         *string                 `json:"vendorAddressId"`
	VendorAddressSnapshot   *string                 `json:"vendorAddressSnapshot"`
	VendorContactID         *string                 `json:"vendorContactId"`
	VendorContactSnapshot   *string                 `json:"vendorContactSnapshot"`
	ShippingAddressID       *string                 `json:"shippingAddressId"`
	ShippingAddressSnapshot *string                 `json:"shippingAddressSnapshot"`
	BillingAddressID        *string                 `json:"billingAddressId"`
	BillingAddressSnapshot  *string                 `json:"billingAddressSnapshot"`
	TermsTemplateID         *string                 `json:"termsTemplateId"`
	TermsText               *string                 `json:"termsText"`
	Notes                   *string                 `json:"notes"`
	CancelReason            *string                 `json:"cancelReason"`
	PeriodID                *string                 `json:"periodId"`
	AmendedFromID           *string                 `json:"amendedFromId"`
	PrintCount              int                     `json:"printCount"`
	CreatedBy               string                  `json:"createdBy"`
	ApprovedBy              *string                 `json:"approvedBy"`
	ApprovedAt              *string                 `json:"approvedAt"`
	PostedBy                *string                 `json:"postedBy"`
	PostedAt                *string                 `json:"postedAt"`
	CancelledBy             *string                 `json:"cancelledBy"`
	CancelledAt             *string                 `json:"cancelledAt"`
	CreatedAt               string                  `json:"createdAt"`
	UpdatedAt               string                  `json:"updatedAt"`
	ReceiveStatus           string                  `json:"receiveStatus,omitempty"`
	BillStatus              string                  `json:"billStatus,omitempty"`
	Lines                   []POLine                `json:"lines,omitempty"`
	Charges                 []POCharge              `json:"charges,omitempty"`
	PaymentSchedule         []POPaymentScheduleLine `json:"paymentSchedule,omitempty"`
	Approval                *approvalInfo           `json:"approval,omitempty"`
}

type POLineInput struct {
	ID                string `json:"id"`
	ItemID            string `json:"itemId"`
	Description       string `json:"description"`
	UOMID             string `json:"uomId"`
	Qty               string `json:"qty"`
	UnitPrice         string `json:"unitPrice"`
	DiscountPercent   string `json:"discountPercent"`
	TaxCodeID         string `json:"taxCodeId"`
	WarehouseID       string `json:"warehouseId"`
	SourceLineID      string `json:"sourceLineId"`
	SourceQuoteLineID string `json:"sourceQuoteLineId"`
	NeededDate        string `json:"neededDate"`
	Notes             string `json:"notes"`
}

type POChargeInput struct {
	Description   string `json:"description"`
	Amount        string `json:"amount"`
	AddsToStock   *bool  `json:"addsToStock"`
	AddsToPayable *bool  `json:"addsToPayable"`
	AccountID     string `json:"accountId"`
}

type POInput struct {
	Version                 int                      `json:"version"`
	BranchID                string                   `json:"branchId"`
	DocDate                 string                   `json:"docDate"`
	PostingDate             string                   `json:"postingDate"`
	NeededDate              string                   `json:"neededDate"`
	VendorConfirmationNo    string                   `json:"vendorConfirmationNo"`
	VendorConfirmationDate  string                   `json:"vendorConfirmationDate"`
	VendorID                string                   `json:"vendorId"`
	PaymentTermID           string                   `json:"paymentTermId"`
	WarehouseID             string                   `json:"warehouseId"`
	PurchaseRequestID       string                   `json:"purchaseRequestId"`
	SourceRFQQuoteID        string                   `json:"sourceRfqQuoteId"`
	Currency                string                   `json:"currency"`
	ExchangeRate            string                   `json:"exchangeRate"`
	HeaderDiscountPercent   string                   `json:"headerDiscountPercent"`
	HeaderDiscountAmount    string                   `json:"headerDiscountAmount"`
	RoundingAdjustment      string                   `json:"roundingAdjustment"`
	VendorAddressID         string                   `json:"vendorAddressId"`
	VendorAddressSnapshot   string                   `json:"vendorAddressSnapshot"`
	VendorContactID         string                   `json:"vendorContactId"`
	VendorContactSnapshot   string                   `json:"vendorContactSnapshot"`
	ShippingAddressID       string                   `json:"shippingAddressId"`
	ShippingAddressSnapshot string                   `json:"shippingAddressSnapshot"`
	BillingAddressID        string                   `json:"billingAddressId"`
	BillingAddressSnapshot  string                   `json:"billingAddressSnapshot"`
	TermsTemplateID         string                   `json:"termsTemplateId"`
	Notes                   string                   `json:"notes"`
	Lines                   []POLineInput            `json:"lines"`
	Charges                 []POChargeInput          `json:"charges"`
	PaymentSchedule         []POPaymentScheduleInput `json:"paymentSchedule"`
}

const poCols = `p.id, p.number, p.branch_id, p.doc_date::text, p.posting_date::text, p.needed_date::text,
	p.vendor_confirmation_no, p.vendor_confirmation_date::text, p.vendor_id, COALESCE(v.name, ''),
	p.payment_term_id, p.warehouse_id, COALESCE(w.name, ''), p.purchase_request_id, p.source_rfq_quote_id, p.status, p.version, p.currency,
	p.exchange_rate::text, p.subtotal::text, p.discount_total::text, p.header_discount_percent::text, p.header_discount_amount::text,
	p.rounding_adjustment::text, p.tax_total::text, p.charges_total::text, p.grand_total::text,
	p.short_closed, p.short_close_reason, p.on_hold, p.hold_reason, p.held_by, p.held_at::text, p.released_by, p.released_at::text, p.release_reason,
	p.vendor_address_id, p.vendor_address_snapshot, p.vendor_contact_id, p.vendor_contact_snapshot,
	p.shipping_address_id, p.shipping_address_snapshot, p.billing_address_id, p.billing_address_snapshot,
	p.terms_template_id, p.terms_text, p.notes, p.cancel_reason, p.period_id, p.amended_from_id,
	p.print_count, p.created_by, p.approved_by, p.approved_at::text, p.posted_by, p.posted_at::text, p.cancelled_by, p.cancelled_at::text,
	p.created_at::text, p.updated_at::text`

func scanPO(row pgx.Row) (*PurchaseOrder, error) {
	var p PurchaseOrder
	err := row.Scan(&p.ID, &p.Number, &p.BranchID, &p.DocDate, &p.PostingDate, &p.NeededDate,
		&p.VendorConfirmationNo, &p.VendorConfirmationDate, &p.VendorID, &p.VendorName,
		&p.PaymentTermID, &p.WarehouseID, &p.WarehouseName, &p.PurchaseRequestID, &p.SourceRFQQuoteID, &p.Status, &p.Version, &p.Currency,
		&p.ExchangeRate, &p.Subtotal, &p.DiscountTotal, &p.HeaderDiscountPercent, &p.HeaderDiscountAmount,
		&p.RoundingAdjustment, &p.TaxTotal, &p.ChargesTotal, &p.GrandTotal,
		&p.ShortClosed, &p.ShortCloseReason, &p.OnHold, &p.HoldReason, &p.HeldBy, &p.HeldAt, &p.ReleasedBy, &p.ReleasedAt, &p.ReleaseReason,
		&p.VendorAddressID, &p.VendorAddressSnapshot, &p.VendorContactID, &p.VendorContactSnapshot,
		&p.ShippingAddressID, &p.ShippingAddressSnapshot, &p.BillingAddressID, &p.BillingAddressSnapshot,
		&p.TermsTemplateID, &p.TermsText, &p.Notes, &p.CancelReason, &p.PeriodID, &p.AmendedFromID,
		&p.PrintCount, &p.CreatedBy, &p.ApprovedBy, &p.ApprovedAt, &p.PostedBy, &p.PostedAt, &p.CancelledBy, &p.CancelledAt,
		&p.CreatedAt, &p.UpdatedAt)
	return &p, err
}

func poSelect() string {
	return `SELECT ` + poCols + ` FROM purchase_order p
		LEFT JOIN party v ON v.id = p.vendor_id
		LEFT JOIN warehouse w ON w.id = p.warehouse_id`
}

func (s *Service) loadPOTx(ctx context.Context, tx pgx.Tx, id string) (*PurchaseOrder, error) {
	p, err := scanPO(tx.QueryRow(ctx, poSelect()+` WHERE p.id = $1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT l.id, l.line_no, l.item_id, COALESCE(i.sku, ''), COALESCE(i.name, ''), COALESCE(i.item_type, ''), l.description,
			l.uom_id, COALESCE(u.name, ''), l.conversion_factor::text, l.qty::text, l.qty_received::text, l.qty_billed::text, l.qty_returned::text,
			l.unit_price::text, l.discount_percent::text, l.tax_code_id, l.tax_rate_id, l.tax_treatment, l.price_inclusive,
			l.tax_rate_percent::text, l.dpp_numerator, l.dpp_denominator, l.tax_base::text, l.tax_amount::text,
			l.line_subtotal::text, l.line_discount::text, l.allocated_header_discount::text, l.line_net::text, l.line_total::text,
			l.source_line_id, l.source_quote_line_id, l.warehouse_id, l.needed_date::text, l.notes
		FROM purchase_order_line l
		LEFT JOIN item i ON i.id = l.item_id
		LEFT JOIN uom u ON u.id = l.uom_id
		WHERE l.po_id = $1 ORDER BY l.line_no
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris PO.", err)
	}
	defer rows.Close()
	p.Lines = []POLine{}
	for rows.Next() {
		var l POLine
		if err := rows.Scan(&l.ID, &l.LineNo, &l.ItemID, &l.ItemSku, &l.ItemName, &l.ItemType, &l.Description,
			&l.UOMID, &l.UOMName, &l.ConversionFactor, &l.Qty, &l.QtyReceived, &l.QtyBilled, &l.QtyReturned,
			&l.UnitPrice, &l.DiscountPercent, &l.TaxCodeID, &l.TaxRateID, &l.TaxTreatment, &l.PriceInclusive,
			&l.TaxRatePercent, &l.DPPNumerator, &l.DPPDenominator, &l.TaxBase, &l.TaxAmount,
			&l.LineSubtotal, &l.LineDiscount, &l.AllocatedHeaderDiscount, &l.LineNet, &l.LineTotal,
			&l.SourceLineID, &l.SourceQuoteLineID, &l.WarehouseID, &l.NeededDate, &l.Notes); err != nil {
			return nil, shared.Internal("Gagal memindai baris PO.", err)
		}
		p.Lines = append(p.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris PO.", err)
	}
	rows2, err := tx.Query(ctx, `SELECT id, line_no, description, amount::text, adds_to_stock, adds_to_payable, account_id FROM purchase_order_charge WHERE po_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca biaya PO.", err)
	}
	defer rows2.Close()
	p.Charges = []POCharge{}
	for rows2.Next() {
		var c POCharge
		if err := rows2.Scan(&c.ID, &c.LineNo, &c.Description, &c.Amount, &c.AddsToStock, &c.AddsToPayable, &c.AccountID); err != nil {
			return nil, shared.Internal("Gagal memindai biaya PO.", err)
		}
		p.Charges = append(p.Charges, c)
	}
	if err := rows2.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca biaya PO.", err)
	}
	sched, err := loadPOPaymentScheduleTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	p.PaymentSchedule = sched
	if p.Currency != "" && p.Currency != "IDR" {
		cfg := loadFXVATRateConfigTx(ctx, tx)
		if !cfg.Verified {
			msg := cfg.Note
			if strings.TrimSpace(msg) == "" {
				msg = "Perlakuan kurs untuk PPN valas belum diverifikasi akuntan (PRD V-33)."
			}
			p.FXVATWarning = &msg
		}
	}
	computePODerived(p)
	return p, nil
}

func computePODerived(p *PurchaseOrder) {
	if len(p.Lines) == 0 {
		p.ReceiveStatus, p.BillStatus = "belum", "belum"
		return
	}
	recvAll, recvAny, billAll, billAny := true, false, true, false
	for _, l := range p.Lines {
		qty, _ := decimal.NewFromString(l.Qty)
		factor, _ := decimal.NewFromString(l.ConversionFactor)
		if factor.IsZero() {
			factor = decimal.NewFromInt(1)
		}
		ordered := qty.Mul(factor)
		recv, _ := decimal.NewFromString(l.QtyReceived)
		billed, _ := decimal.NewFromString(l.QtyBilled)
		if recv.IsPositive() {
			recvAny = true
		}
		if recv.LessThan(ordered) {
			recvAll = false
		}
		if billed.IsPositive() {
			billAny = true
		}
		if billed.LessThan(ordered) {
			billAll = false
		}
	}
	status := func(any, all bool) string {
		if !any {
			return "belum"
		}
		if all {
			return "penuh"
		}
		return "sebagian"
	}
	p.ReceiveStatus = status(recvAny, recvAll)
	p.BillStatus = status(billAny, billAll)
	if p.ShortClosed {
		p.ReceiveStatus = "ditutup"
	}
}

// fillPOStatuses mengisi status terima dan tagih untuk daftar, dengan rumus yang sama dengan halaman rincian.
func (s *Service) fillPOStatuses(ctx context.Context, orders []PurchaseOrder) error {
	ids := make([]string, len(orders))
	for i := range orders {
		ids[i] = orders[i].ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT po_id, qty::text, conversion_factor::text, qty_received::text, qty_billed::text
		FROM purchase_order_line WHERE po_id = ANY($1)
	`, ids)
	if err != nil {
		return shared.Internal("Gagal membaca baris PO.", err)
	}
	defer rows.Close()
	lines := map[string][]POLine{}
	for rows.Next() {
		var id string
		var l POLine
		if err := rows.Scan(&id, &l.Qty, &l.ConversionFactor, &l.QtyReceived, &l.QtyBilled); err != nil {
			return shared.Internal("Gagal memindai baris PO.", err)
		}
		lines[id] = append(lines[id], l)
	}
	if err := rows.Err(); err != nil {
		return shared.Internal("Gagal membaca baris PO.", err)
	}
	for i := range orders {
		p := &orders[i]
		p.Lines = lines[p.ID]
		computePODerived(p)
		p.Lines = nil // daftar tidak mengirim baris
	}
	return nil
}

func scrubPOCost(actor *auth.Actor, p *PurchaseOrder) {
	if p == nil || !actor.ShouldHideCostForBranch("purchase_orders:view", p.BranchID) {
		return
	}
	p.Subtotal = ""
	p.DiscountTotal = ""
	p.HeaderDiscountAmount = ""
	p.RoundingAdjustment = ""
	p.TaxTotal = ""
	p.ChargesTotal = ""
	p.GrandTotal = ""
	for i := range p.Lines {
		p.Lines[i].UnitPrice = ""
		p.Lines[i].TaxBase = ""
		p.Lines[i].TaxAmount = ""
		p.Lines[i].LineSubtotal = ""
		p.Lines[i].LineDiscount = ""
		p.Lines[i].AllocatedHeaderDiscount = ""
		p.Lines[i].LineNet = ""
		p.Lines[i].LineTotal = ""
	}
	for i := range p.Charges {
		p.Charges[i].Amount = ""
	}
	p.PaymentSchedule = nil
	if p.Approval != nil {
		p.Approval.redactPurchaseAmount(actor)
	}
}

func (s *Service) ListPurchaseOrders(ctx context.Context, actor *auth.Actor, branchID, vendorID, status, q string, limit, offset int, qparams ...shared.ListQueryParams) ([]PurchaseOrder, int, error) {
	if err := auth.Authorize(actor, "purchase_orders:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	like := "%" + strings.ToLower(strings.TrimSpace(q)) + "%"
	allowedBranches := actor.AllowedBranchIDs("purchase_orders:view")
	where := `WHERE ($1 = '' OR p.branch_id = $1) AND ($2 = '' OR p.vendor_id = $2) AND ($3 = '' OR p.status = $3)
		  AND ($4 = '%%' OR lower(COALESCE(p.number, '')) LIKE $4 OR lower(COALESCE(v.name, '')) LIKE $4 OR lower(COALESCE(p.notes, '')) LIKE $4)
		  AND p.branch_id = ANY($5::text[])`
	args := []any{strings.TrimSpace(branchID), strings.TrimSpace(vendorID), strings.TrimSpace(status), like, allowedBranches}
	idx := 6
	orderSQL := "p.created_at DESC, p.id DESC"
	if len(qparams) > 0 {
		qp := qparams[0]
		filterFields := map[string]shared.FilterFieldSpec{
			"number":     {Column: "p.number", Type: shared.FieldText},
			"status":     {Column: "p.status", Type: shared.FieldText},
			"branchId":   {Column: "p.branch_id", Type: shared.FieldText},
			"supplierId": {Column: "p.vendor_id", Type: shared.FieldText},
			"docDate":    {Column: "p.doc_date", Type: shared.FieldDate},
			"neededDate": {Column: "p.needed_date", Type: shared.FieldDate},
			"grandTotal": {Column: "p.grand_total", Type: shared.FieldNumeric},
			"createdAt":  {Column: "p.created_at", Type: shared.FieldTimestamp},
			"updatedAt":  {Column: "p.updated_at", Type: shared.FieldTimestamp},
		}
		if actor.ShouldHideCost("purchase_orders:view") {
			delete(filterFields, "grandTotal")
		}
		extraSQL, extraArgs, nextIdx, err := shared.BuildFilterSQL(qp.Filters, filterFields, idx)
		if err != nil {
			return nil, 0, err
		}
		where += extraSQL
		args = append(args, extraArgs...)
		idx = nextIdx
		sortFields := map[string]string{
			"number":     "p.number",
			"docDate":    "p.doc_date",
			"neededDate": "p.needed_date",
			"status":     "p.status",
			"grandTotal": "p.grand_total",
			"createdAt":  "p.created_at",
			"updatedAt":  "p.updated_at",
		}
		if actor.ShouldHideCost("purchase_orders:view") {
			delete(sortFields, "grandTotal")
		}
		orderSQL, err = shared.BuildSortSQL(qp.SortBy, qp.SortDir, sortFields, orderSQL)
		if err != nil {
			return nil, 0, err
		}
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s, count(*) OVER()
		FROM purchase_order p
		LEFT JOIN party v ON v.id = p.vendor_id
		LEFT JOIN warehouse w ON w.id = p.warehouse_id
		%s
		ORDER BY %s LIMIT $%d OFFSET $%d
	`, poCols, where, orderSQL, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca PO.", err)
	}
	defer rows.Close()
	out := []PurchaseOrder{}
	total := 0
	for rows.Next() {
		var p PurchaseOrder
		var c int
		if err := rows.Scan(&p.ID, &p.Number, &p.BranchID, &p.DocDate, &p.PostingDate, &p.NeededDate,
			&p.VendorConfirmationNo, &p.VendorConfirmationDate, &p.VendorID, &p.VendorName,
			&p.PaymentTermID, &p.WarehouseID, &p.WarehouseName, &p.PurchaseRequestID, &p.SourceRFQQuoteID, &p.Status, &p.Version, &p.Currency,
			&p.ExchangeRate, &p.Subtotal, &p.DiscountTotal, &p.HeaderDiscountPercent, &p.HeaderDiscountAmount,
			&p.RoundingAdjustment, &p.TaxTotal, &p.ChargesTotal, &p.GrandTotal,
			&p.ShortClosed, &p.ShortCloseReason, &p.OnHold, &p.HoldReason, &p.HeldBy, &p.HeldAt, &p.ReleasedBy, &p.ReleasedAt, &p.ReleaseReason,
			&p.VendorAddressID, &p.VendorAddressSnapshot, &p.VendorContactID, &p.VendorContactSnapshot,
			&p.ShippingAddressID, &p.ShippingAddressSnapshot, &p.BillingAddressID, &p.BillingAddressSnapshot,
			&p.TermsTemplateID, &p.TermsText, &p.Notes, &p.CancelReason, &p.PeriodID, &p.AmendedFromID,
			&p.PrintCount, &p.CreatedBy, &p.ApprovedBy, &p.ApprovedAt, &p.PostedBy, &p.PostedAt, &p.CancelledBy, &p.CancelledAt,
			&p.CreatedAt, &p.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai PO.", err)
		}
		total = c
		if actor.HasBranchFor("purchase_orders:view", p.BranchID) {
			scrubPOCost(actor, &p)
			out = append(out, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, shared.Internal("Gagal membaca PO.", err)
	}
	if err := s.fillPOStatuses(ctx, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (s *Service) GetPurchaseOrder(ctx context.Context, actor *auth.Actor, id string) (*PurchaseOrder, error) {
	p, err := s.getPurchaseOrder(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	scrubPOCost(actor, p)
	return p, nil
}

func (s *Service) getPurchaseOrder(ctx context.Context, actor *auth.Actor, id string) (*PurchaseOrder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	p, err := s.loadPOTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Purchase order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:view", p.BranchID); err != nil {
		return nil, err
	}
	p.Approval, _ = latestApprovalTx(ctx, tx, "purchase_order", id)
	return p, nil
}

func vendorPriceListPriceTx(ctx context.Context, tx pgx.Tx, vendorID, itemID, uomID, docDate string, qty decimal.Decimal) (decimal.Decimal, string, string, bool) {
	if strings.TrimSpace(vendorID) == "" || strings.TrimSpace(itemID) == "" {
		return decimal.Zero, "", "", false
	}
	if strings.TrimSpace(docDate) == "" {
		docDate = shared.TodayDate(shared.DefaultTimezone)
	}
	if !qty.IsPositive() {
		qty = decimal.NewFromInt(1)
	}
	var priceStr, lineUOM, effFrom string
	err := tx.QueryRow(ctx, `
		SELECT l.unit_price::text, l.uom_id, pl.effective_from::text
		FROM vendor_price_list_line l
		JOIN vendor_price_list pl ON pl.id = l.price_list_id
		WHERE pl.vendor_id = $1 AND l.item_id = $2 AND pl.active = true
		  AND pl.effective_from <= $3::date
		  AND (pl.effective_to IS NULL OR pl.effective_to >= $3::date)
		  AND l.min_qty <= $4::numeric
		ORDER BY (l.uom_id = $5) DESC, l.min_qty DESC, pl.effective_from DESC, pl.created_at DESC
		LIMIT 1
	`, vendorID, itemID, docDate, shared.FormatQty(qty), strings.TrimSpace(uomID)).Scan(&priceStr, &lineUOM, &effFrom)
	if err != nil {
		return decimal.Zero, "", "", false
	}
	d, _ := decimal.NewFromString(priceStr)
	return d, lineUOM, effFrom, true
}

func lastPurchasePriceTx(ctx context.Context, tx pgx.Tx, vendorID, itemID string, branchIDs []string) (decimal.Decimal, string, string, bool) {
	var price, uomID, docDate string
	err := tx.QueryRow(ctx, `
		SELECT l.unit_price::text, l.uom_id, p.posting_date::text
		FROM purchase_order_line l JOIN purchase_order p ON p.id = l.po_id
		WHERE p.vendor_id = $1 AND l.item_id = $2 AND p.status = 'posted'
		  AND ($3::text[] IS NULL OR p.branch_id = ANY($3))
		ORDER BY p.posting_date DESC, p.created_at DESC LIMIT 1
	`, vendorID, itemID, branchIDs).Scan(&price, &uomID, &docDate)
	if err != nil {
		return decimal.Zero, "", "", false
	}
	d, _ := decimal.NewFromString(price)
	return d, uomID, docDate, true
}

// LastPurchasePrice exposes the last posted purchase price (or active vendor price list) for vendor+item (PUR-02, PO-38).
// If uomID is provided and differs from the source UoM, converts the price using item_uom factors.
func (s *Service) LastPurchasePrice(ctx context.Context, actor *auth.Actor, vendorID, itemID, uomID string) (map[string]any, error) {
	if err := auth.Authorize(actor, "purchase_orders:view", ""); err != nil {
		return nil, err
	}
	if actor.ShouldHideCost("purchase_orders:view") {
		return nil, shared.Forbidden("Anda tidak memiliki izin untuk melihat harga beli.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	source := "last_po"
	price, srcUOM, docDate, ok := lastPurchasePriceTx(ctx, tx, vendorID, itemID, actor.AllowedBranchIDs("purchase_orders:view"))
	if vPrice, vUOM, vDate, vOK := vendorPriceListPriceTx(ctx, tx, vendorID, itemID, uomID, shared.TodayDate(shared.DefaultTimezone), decimal.NewFromInt(1)); vOK {
		price, srcUOM, docDate, ok = vPrice, vUOM, vDate, true
		source = "vendor_price_list"
	}
	if !ok {
		return map[string]any{"found": false}, nil
	}
	targetUOM := strings.TrimSpace(uomID)
	outUOM := srcUOM
	converted := false
	if targetUOM != "" && targetUOM != srcUOM {
		srcFactor, err := conversionFactorTx(ctx, tx, itemID, srcUOM)
		if err == nil && srcFactor.IsPositive() {
			targetFactor, err2 := conversionFactorTx(ctx, tx, itemID, targetUOM)
			if err2 != nil {
				return nil, err2
			}
			price = price.Mul(targetFactor).DivRound(srcFactor, 6)
			outUOM = targetUOM
			converted = true
		}
	}
	return map[string]any{
		"found":        true,
		"source":       source,
		"unitPrice":    shared.FormatMoney(price),
		"unitPriceRaw": price.StringFixed(6),
		"uomId":        outUOM,
		"sourceUomId":  srcUOM,
		"converted":    converted,
		"docDate":      docDate,
	}, nil
}

func conversionFactorTx(ctx context.Context, tx pgx.Tx, itemID, uomID string) (decimal.Decimal, error) {
	var baseUOM string
	var itemType string
	err := tx.QueryRow(ctx, `SELECT base_uom_id, item_type FROM item WHERE id = $1 AND active = true`, itemID).Scan(&baseUOM, &itemType)
	if errors.Is(err, pgx.ErrNoRows) {
		return decimal.Zero, shared.BadRequest("Barang tidak ditemukan atau tidak aktif.")
	}
	if err != nil {
		return decimal.Zero, shared.Internal("Gagal membaca barang.", err)
	}
	if strings.TrimSpace(uomID) == "" {
		uomID = baseUOM
	}
	if uomID == baseUOM {
		return decimal.NewFromInt(1), nil
	}
	var factor string
	err = tx.QueryRow(ctx, `SELECT conversion_factor::text FROM item_uom WHERE item_id = $1 AND uom_id = $2`, itemID, uomID).Scan(&factor)
	if errors.Is(err, pgx.ErrNoRows) {
		return decimal.Zero, shared.BadRequest("Satuan tidak terdaftar untuk barang ini.")
	}
	if err != nil {
		return decimal.Zero, shared.Internal("Gagal membaca konversi satuan.", err)
	}
	f, _ := decimal.NewFromString(factor)
	return f, nil
}

// savePOLinesTx validates and replaces all lines/charges for a draft PO and returns totals.
func savePOLinesTx(ctx context.Context, tx pgx.Tx, poID, vendorID, branchID, warehouseID, docDate string, inputs []POLineInput, charges []POChargeInput, replace bool) (subtotal, discountTotal, taxTotal, chargesTotal, grandTotal decimal.Decimal, err error) {
	if len(inputs) == 0 {
		return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("PO harus memiliki minimal satu baris.")
	}
	if replace {
		if _, err := tx.Exec(ctx, `DELETE FROM purchase_order_line WHERE po_id = $1`, poID); err != nil {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.Internal("Gagal mengganti baris PO.", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM purchase_order_charge WHERE po_id = $1`, poID); err != nil {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.Internal("Gagal mengganti biaya PO.", err)
		}
	}
	for i, in := range inputs {
		lineNo := i + 1
		if strings.TrimSpace(in.ItemID) == "" {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Baris " + itoa(lineNo) + ": barang wajib dipilih.")
		}
		qty, err := shared.ParseQty(in.Qty)
		if err != nil || !qty.IsPositive() {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Jumlah pada baris " + itoa(lineNo) + " harus lebih dari 0.")
		}
		factor, err := conversionFactorTx(ctx, tx, in.ItemID, in.UOMID)
		if err != nil {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, err
		}
		uomID := strings.TrimSpace(in.UOMID)
		if uomID == "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&uomID)
		}
		// A-10: reject fractional quantity for integer-only UOMs.
		var isIntOnly bool
		if err := tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, uomID).Scan(&isIntOnly); err == nil && isIntOnly && !qty.Equal(qty.Truncate(0)) {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Baris " + itoa(lineNo) + ": satuan ini hanya menerima jumlah bilangan bulat.")
		}
		unitPrice := decimal.Zero
		if strings.TrimSpace(in.UnitPrice) != "" {
			unitPrice, err = shared.ParseQty(in.UnitPrice)
			if err != nil || unitPrice.IsNegative() {
				return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Baris " + itoa(lineNo) + ": harga satuan tidak valid.")
			}
		} else {
			last, srcUOM, _, ok := vendorPriceListPriceTx(ctx, tx, vendorID, in.ItemID, uomID, docDate, qty)
			if !ok {
				last, srcUOM, _, ok = lastPurchasePriceTx(ctx, tx, vendorID, in.ItemID, nil)
			}
			if !ok {
				return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Baris " + itoa(lineNo) + ": harga satuan wajib diisi.")
			}
			if srcUOM != "" && srcUOM != uomID {
				srcFactor, ferr := conversionFactorTx(ctx, tx, in.ItemID, srcUOM)
				if ferr == nil && srcFactor.IsPositive() {
					last = last.Mul(factor).DivRound(srcFactor, 6)
				}
			}
			unitPrice = last
		}
		discPct := decimal.Zero
		if strings.TrimSpace(in.DiscountPercent) != "" {
			discPct, err = shared.ParseRate(in.DiscountPercent)
			if err != nil || discPct.IsNegative() || discPct.GreaterThan(decimal.NewFromInt(100)) {
				return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Baris " + itoa(lineNo) + ": diskon tidak valid.")
			}
		}
		snap, err := resolveTaxTx(ctx, tx, in.TaxCodeID, docDate)
		if err != nil {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, err
		}
		amt, err := computeLineAmounts(qty, unitPrice, discPct, snap)
		if err != nil {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, err
		}
		whID := strings.TrimSpace(in.WarehouseID)
		if whID == "" {
			whID = warehouseID
		}
		var lineNeeded *string
		if nd := strings.TrimSpace(in.NeededDate); nd != "" {
			if !validDate(nd) {
				return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Baris " + itoa(lineNo) + ": tanggal dibutuhkan tidak valid.")
			}
			lineNeeded = &nd
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO purchase_order_line (
				id, po_id, line_no, item_id, description, uom_id, conversion_factor, qty, unit_price, discount_percent,
				tax_code_id, tax_rate_id, tax_treatment, price_inclusive, tax_rate_percent, dpp_numerator, dpp_denominator,
				tax_base, tax_amount, line_subtotal, line_discount, line_net, line_total, source_line_id, source_quote_line_id, warehouse_id, needed_date, notes
			) VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8::numeric,$9::numeric,$10::numeric,$11,$12,$13,$14,$15::numeric,$16,$17,
				$18::numeric,$19::numeric,$20::numeric,$21::numeric,$22::numeric,$23::numeric,$24,$25,$26,$27::date,$28)
		`, shared.NewID("pol"), poID, lineNo, in.ItemID, strPtr(in.Description), uomID, shared.FormatFactor(factor), shared.FormatQty(qty),
			unitPrice.StringFixed(6), discPct.StringFixed(4), strPtr(snap.TaxCodeID), strPtr(snap.TaxRateID), strPtr(snap.Treatment), snap.PriceInclusive,
			snap.RatePercent.StringFixed(4), snap.DPPNum, snap.DPPDen, shared.FormatMoney(amt.TaxBase), shared.FormatMoney(amt.Tax),
			shared.FormatMoney(amt.Subtotal), shared.FormatMoney(amt.Discount), shared.FormatMoney(amt.Net), shared.FormatMoney(amt.Total),
			strPtr(in.SourceLineID), strPtr(in.SourceQuoteLineID), strPtr(whID), lineNeeded, strPtr(in.Notes)); err != nil {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.Internal("Gagal menyimpan baris PO.", err)
		}
		subtotal = subtotal.Add(amt.Subtotal)
		discountTotal = discountTotal.Add(amt.Discount)
		taxTotal = taxTotal.Add(amt.Tax)
		grandTotal = grandTotal.Add(amt.Total)
	}
	for i, c := range charges {
		lineNo := i + 1
		desc := strings.TrimSpace(c.Description)
		if desc == "" {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Biaya " + itoa(lineNo) + ": keterangan wajib diisi.")
		}
		amt, err := shared.ParseMoney(c.Amount)
		if err != nil || !amt.IsPositive() {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Biaya " + itoa(lineNo) + ": nominal harus lebih dari 0.")
		}
		addsStock := true
		if c.AddsToStock != nil {
			addsStock = *c.AddsToStock
		}
		addsPayable := true
		if c.AddsToPayable != nil {
			addsPayable = *c.AddsToPayable
		}
		if !addsStock && !addsPayable {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Biaya " + itoa(lineNo) + ": pilih tambah nilai barang dan/atau tambah utang.")
		}
		if !addsStock && strings.TrimSpace(c.AccountID) == "" {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.BadRequest("Biaya " + itoa(lineNo) + ": akun beban wajib dipilih bila tidak menambah nilai barang.")
		}
		if strings.TrimSpace(c.AccountID) != "" {
			if err := validatePostingAccountTx(ctx, tx, c.AccountID, "Akun biaya"); err != nil {
				return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO purchase_order_charge (id, po_id, line_no, description, amount, adds_to_stock, adds_to_payable, account_id)
			VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8)
		`, shared.NewID("poc"), poID, lineNo, desc, shared.FormatMoney(amt), addsStock, addsPayable, strPtr(c.AccountID)); err != nil {
			return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, shared.Internal("Gagal menyimpan biaya PO.", err)
		}
		chargesTotal = chargesTotal.Add(amt)
		grandTotal = grandTotal.Add(amt)
	}
	return subtotal, discountTotal, taxTotal, chargesTotal, grandTotal, nil
}

func validatePOVendorWarehouseTx(ctx context.Context, tx pgx.Tx, branchID, vendorID, warehouseID, paymentTermID string) error {
	var isSupplier, active bool
	err := tx.QueryRow(ctx, `SELECT is_supplier, active FROM party WHERE id = $1`, vendorID).Scan(&isSupplier, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.BadRequest("Pemasok tidak ditemukan.")
	}
	if err != nil {
		return shared.Internal("Gagal membaca pemasok.", err)
	}
	if !isSupplier || !active {
		return shared.BadRequest("Pemasok tidak aktif atau bukan pemasok.")
	}
	var whBranch string
	err = tx.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1 AND active = true`, warehouseID).Scan(&whBranch)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.BadRequest("Gudang tujuan tidak ditemukan atau tidak aktif.")
	}
	if err != nil {
		return shared.Internal("Gagal membaca gudang.", err)
	}
	if whBranch != branchID {
		return shared.BadRequest("Gudang tujuan bukan milik cabang PO.")
	}
	if strings.TrimSpace(paymentTermID) != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM payment_term WHERE id = $1 AND active = true)`, paymentTermID).Scan(&exists); err != nil || !exists {
			return shared.BadRequest("Termin pembayaran tidak ditemukan atau tidak aktif.")
		}
	}
	return nil
}

// validatePRLineQuantitiesTx ensures PO lines referencing a PR do not exceed remaining PR qty (PO-16 / B19).
func validatePRLineQuantitiesTx(ctx context.Context, tx pgx.Tx, prID, excludePOID string, inputs []POLineInput) error {
	if strings.TrimSpace(prID) == "" {
		return nil
	}
	pendingBySource := map[string]decimal.Decimal{}
	for i, in := range inputs {
		srcID := strings.TrimSpace(in.SourceLineID)
		if srcID == "" {
			continue
		}
		var prLinePRID string
		var prItemID, prUOMID *string
		var reqQtyStr string
		err := tx.QueryRow(ctx, `
			SELECT request_id, item_id, uom_id, qty::text
			FROM purchase_request_line WHERE id = $1
		`, srcID).Scan(&prLinePRID, &prItemID, &prUOMID, &reqQtyStr)
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.BadRequest("Baris " + itoa(i+1) + ": baris permintaan pembelian tidak ditemukan.")
		}
		if err != nil {
			return shared.Internal("Gagal membaca baris permintaan pembelian.", err)
		}
		if prLinePRID != prID {
			return shared.BadRequest("Baris " + itoa(i+1) + ": baris permintaan bukan milik permintaan pembelian yang dipilih.")
		}
		qty, err := shared.ParseQty(in.Qty)
		if err != nil || !qty.IsPositive() {
			continue
		}
		factor, err := conversionFactorTx(ctx, tx, in.ItemID, in.UOMID)
		if err != nil {
			return err
		}
		reqQty, _ := decimal.NewFromString(reqQtyStr)
		reqFactor := decimal.NewFromInt(1)
		if prItemID != nil && *prItemID != "" && prUOMID != nil && *prUOMID != "" {
			if rf, rerr := conversionFactorTx(ctx, tx, *prItemID, *prUOMID); rerr == nil && rf.IsPositive() {
				reqFactor = rf
			}
		}
		reqBase := reqQty.Mul(reqFactor)
		var orderedStr string
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(l.qty * l.conversion_factor), 0)::text
			FROM purchase_order_line l JOIN purchase_order p ON p.id = l.po_id
			WHERE l.source_line_id = $1 AND p.status <> 'cancelled' AND ($2 = '' OR p.id <> $2)
		`, srcID, excludePOID).Scan(&orderedStr); err != nil {
			return shared.Internal("Gagal menghitung sisa permintaan pembelian.", err)
		}
		alreadyOrdered, _ := decimal.NewFromString(orderedStr)
		newBase := pendingBySource[srcID].Add(qty.Mul(factor))
		pendingBySource[srcID] = newBase
		if alreadyOrdered.Add(newBase).GreaterThan(reqBase) {
			rem := reqBase.Sub(alreadyOrdered)
			if rem.IsNegative() {
				rem = decimal.Zero
			}
			return shared.Conflict("Baris " + itoa(i+1) + ": jumlah dipesan melebihi sisa permintaan pembelian (" + shared.FormatQty(rem) + ").")
		}
	}
	return nil
}

func (s *Service) CreatePurchaseOrder(ctx context.Context, actor *auth.Actor, in POInput, meta system.AuditMeta) (*PurchaseOrder, error) {
	if err := auth.Authorize(actor, "purchase_orders:create", in.BranchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.VendorID) == "" || strings.TrimSpace(in.WarehouseID) == "" || strings.TrimSpace(in.BranchID) == "" {
		return nil, shared.BadRequest("Cabang, pemasok, dan gudang tujuan wajib diisi.")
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
	if err := validatePOVendorWarehouseTx(ctx, tx, in.BranchID, in.VendorID, in.WarehouseID, in.PaymentTermID); err != nil {
		return nil, err
	}
	ttID, termsText, err := resolveTermsTx(ctx, tx, in.TermsTemplateID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.PurchaseRequestID) != "" {
		var prBranch, prStatus string
		err := tx.QueryRow(ctx, `SELECT branch_id, status FROM purchase_request WHERE id = $1`, in.PurchaseRequestID).Scan(&prBranch, &prStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.BadRequest("Permintaan pembelian tidak ditemukan.")
		}
		if err != nil {
			return nil, shared.Internal("Gagal membaca permintaan pembelian.", err)
		}
		if prBranch != in.BranchID {
			return nil, shared.BadRequest("Permintaan pembelian berasal dari cabang lain.")
		}
		if prStatus != "posted" {
			return nil, shared.BadRequest("Permintaan pembelian belum diposting.")
		}
		if err := validatePRLineQuantitiesTx(ctx, tx, in.PurchaseRequestID, "", in.Lines); err != nil {
			return nil, err
		}
	}
	if err := validateSourceQuoteTx(ctx, tx, in.BranchID, in.VendorID, in.SourceRFQQuoteID); err != nil {
		return nil, err
	}
	currency, exRate, _, err := resolvePOCurrencyAndRateTx(ctx, tx, in.Currency, in.ExchangeRate, docDate)
	if err != nil {
		return nil, err
	}
	addrs, err := resolvePOAddressesTx(ctx, tx, in.BranchID, in.VendorID, in, nil)
	if err != nil {
		return nil, err
	}
	var neededDatePtr, confDatePtr *string
	if nd := strings.TrimSpace(in.NeededDate); nd != "" {
		if !validDate(nd) {
			return nil, shared.BadRequest("Tanggal dibutuhkan tidak valid.")
		}
		neededDatePtr = &nd
	}
	if cd := strings.TrimSpace(in.VendorConfirmationDate); cd != "" {
		if !validDate(cd) {
			return nil, shared.BadRequest("Tanggal konfirmasi pemasok tidak valid.")
		}
		confDatePtr = &cd
	}
	id := shared.NewID("po")
	if _, err := tx.Exec(ctx, `
		INSERT INTO purchase_order (id, branch_id, doc_date, posting_date, needed_date, vendor_confirmation_no, vendor_confirmation_date,
			vendor_id, payment_term_id, warehouse_id, purchase_request_id, source_rfq_quote_id, currency, exchange_rate,
			vendor_address_id, vendor_address_snapshot, vendor_contact_id, vendor_contact_snapshot,
			shipping_address_id, shipping_address_snapshot, billing_address_id, billing_address_snapshot,
			status, version, terms_template_id, terms_text, notes, created_by)
		VALUES ($1, $2, $3::date, $4::date, $5::date, $6, $7::date, $8, $9, $10, $11, $12, $13, $14::numeric,
			$15, $16, $17, $18, $19, $20, $21, $22, 'draft', 1, $23, $24, $25, $26)
	`, id, in.BranchID, docDate, postingDate, neededDatePtr, strPtr(in.VendorConfirmationNo), confDatePtr,
		in.VendorID, strPtr(in.PaymentTermID), in.WarehouseID,
		strPtr(in.PurchaseRequestID), strPtr(in.SourceRFQQuoteID), currency, exRate.StringFixed(8),
		addrs.VendorAddressID, addrs.VendorAddressSnapshot, addrs.VendorContactID, addrs.VendorContactSnapshot,
		addrs.ShippingAddressID, addrs.ShippingAddressSnapshot, addrs.BillingAddressID, addrs.BillingAddressSnapshot,
		strPtr(ttID), strPtr(termsText), strPtr(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat PO.", err)
	}
	sub, disc, _, chg, _, err := savePOLinesTx(ctx, tx, id, in.VendorID, in.BranchID, in.WarehouseID, docDate, in.Lines, in.Charges, false)
	if err != nil {
		return nil, err
	}
	hd, err := applyPOHeaderDiscountTx(ctx, tx, id, in.HeaderDiscountPercent, in.HeaderDiscountAmount, in.RoundingAdjustment, disc, chg)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE purchase_order SET subtotal = $2::numeric, discount_total = $3::numeric,
			header_discount_percent = $4::numeric, header_discount_amount = $5::numeric, rounding_adjustment = $6::numeric,
			tax_total = $7::numeric, charges_total = $8::numeric, grand_total = $9::numeric WHERE id = $1
	`, id, shared.FormatMoney(sub), shared.FormatMoney(hd.DiscountTotal),
		hd.HeaderDiscountPercent.StringFixed(4), shared.FormatMoney(hd.HeaderDiscountAmount), shared.FormatMoney(hd.RoundingAdjustment),
		shared.FormatMoney(hd.TaxTotal), shared.FormatMoney(chg), shared.FormatMoney(hd.GrandTotal)); err != nil {
		return nil, shared.Internal("Gagal menghitung total PO.", err)
	}
	if err := savePOPaymentScheduleTx(ctx, tx, id, docDate, in.PaymentTermID, hd.GrandTotal, in.PaymentSchedule); err != nil {
		return nil, err
	}
	out, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_order_create", "purchase_order", out.ID, out.BranchID, nil, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit PO.", err)
	}
	scrubPOCost(actor, out)
	return out, nil
}

func (s *Service) UpdatePurchaseOrder(ctx context.Context, actor *auth.Actor, id string, in POInput, meta system.AuditMeta) (*PurchaseOrder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id FROM purchase_order WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci PO.", err)
	}
	prev, err := s.loadPOTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Purchase order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diubah. Gunakan ubah baris untuk PO terkonfirmasi.")
	}
	if strings.TrimSpace(in.BranchID) != "" && strings.TrimSpace(in.BranchID) != prev.BranchID {
		return nil, shared.BadRequest("Cabang PO tidak dapat diubah setelah dibuat.")
	}
	vendorID := prev.VendorID
	if strings.TrimSpace(in.VendorID) != "" {
		vendorID = strings.TrimSpace(in.VendorID)
	}
	warehouseID := prev.WarehouseID
	if strings.TrimSpace(in.WarehouseID) != "" {
		warehouseID = strings.TrimSpace(in.WarehouseID)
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
	paymentTerm := strings.TrimSpace(in.PaymentTermID)
	if vendorID != prev.VendorID || warehouseID != prev.WarehouseID || paymentTerm != deref(prev.PaymentTermID) {
		if err := validatePOVendorWarehouseTx(ctx, tx, prev.BranchID, vendorID, warehouseID, paymentTerm); err != nil {
			return nil, err
		}
	}
	prID := strings.TrimSpace(in.PurchaseRequestID)
	if prID != "" {
		if prID != deref(prev.PurchaseRequestID) {
			var prBranch, prStatus string
			err := tx.QueryRow(ctx, `SELECT branch_id, status FROM purchase_request WHERE id = $1`, prID).Scan(&prBranch, &prStatus)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest("Permintaan pembelian tidak ditemukan.")
			}
			if err != nil {
				return nil, shared.Internal("Gagal membaca permintaan pembelian.", err)
			}
			if prBranch != prev.BranchID {
				return nil, shared.BadRequest("Permintaan pembelian berasal dari cabang lain.")
			}
			if prStatus != "posted" {
				return nil, shared.BadRequest("Permintaan pembelian belum diposting.")
			}
		}
		if err := validatePRLineQuantitiesTx(ctx, tx, prID, id, in.Lines); err != nil {
			return nil, err
		}
	}
	ttID, termsText := deref(prev.TermsTemplateID), deref(prev.TermsText)
	if strings.TrimSpace(in.TermsTemplateID) == "" {
		ttID, termsText = "", ""
	} else if strings.TrimSpace(in.TermsTemplateID) != ttID {
		ttID, termsText, err = resolveTermsTx(ctx, tx, in.TermsTemplateID)
		if err != nil {
			return nil, err
		}
	}
	notes := in.Notes
	var neededDatePtr *string
	if nd := strings.TrimSpace(in.NeededDate); nd != "" {
		if !validDate(nd) {
			return nil, shared.BadRequest("Tanggal dibutuhkan tidak valid.")
		}
		neededDatePtr = &nd
	}
	confNo := prev.VendorConfirmationNo
	if strings.TrimSpace(in.VendorConfirmationNo) != "" {
		v := strings.TrimSpace(in.VendorConfirmationNo)
		confNo = &v
	}
	confDate := prev.VendorConfirmationDate
	if cd := strings.TrimSpace(in.VendorConfirmationDate); cd != "" {
		if !validDate(cd) {
			return nil, shared.BadRequest("Tanggal konfirmasi pemasok tidak valid.")
		}
		confDate = &cd
	}
	quoteID := deref(prev.SourceRFQQuoteID)
	if strings.TrimSpace(in.SourceRFQQuoteID) != "" {
		quoteID = strings.TrimSpace(in.SourceRFQQuoteID)
	}
	if err := validateSourceQuoteTx(ctx, tx, prev.BranchID, vendorID, quoteID); err != nil {
		return nil, err
	}
	currRaw := prev.Currency
	rateRaw := prev.ExchangeRate
	if strings.TrimSpace(in.Currency) != "" {
		currRaw = strings.TrimSpace(in.Currency)
		rateRaw = strings.TrimSpace(in.ExchangeRate)
	} else if strings.TrimSpace(in.ExchangeRate) != "" {
		rateRaw = strings.TrimSpace(in.ExchangeRate)
	}
	currency, exRate, _, err := resolvePOCurrencyAndRateTx(ctx, tx, currRaw, rateRaw, docDate)
	if err != nil {
		return nil, err
	}
	addrs, err := resolvePOAddressesTx(ctx, tx, prev.BranchID, vendorID, in, prev)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE purchase_order SET doc_date = $2::date, posting_date = $3::date, needed_date = $4::date,
			vendor_confirmation_no = $5, vendor_confirmation_date = $6::date,
			vendor_id = $7, warehouse_id = $8, purchase_request_id = $9, source_rfq_quote_id = $10, payment_term_id = $11,
			currency = $12, exchange_rate = $13::numeric,
			vendor_address_id = $14, vendor_address_snapshot = $15, vendor_contact_id = $16, vendor_contact_snapshot = $17,
			shipping_address_id = $18, shipping_address_snapshot = $19, billing_address_id = $20, billing_address_snapshot = $21,
			terms_template_id = $22, terms_text = $23, notes = $24,
			version = version + 1, updated_at = now() WHERE id = $1
	`, id, docDate, postingDate, neededDatePtr, confNo, confDate, vendorID, warehouseID, strPtr(prID), strPtr(quoteID), strPtr(paymentTerm),
		currency, exRate.StringFixed(8),
		addrs.VendorAddressID, addrs.VendorAddressSnapshot, addrs.VendorContactID, addrs.VendorContactSnapshot,
		addrs.ShippingAddressID, addrs.ShippingAddressSnapshot, addrs.BillingAddressID, addrs.BillingAddressSnapshot,
		strPtr(ttID), strPtr(termsText), strPtr(notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui PO.", err)
	}
	sub, disc, _, chg, _, err := savePOLinesTx(ctx, tx, id, vendorID, prev.BranchID, warehouseID, docDate, in.Lines, in.Charges, true)
	if err != nil {
		return nil, err
	}
	hd, err := applyPOHeaderDiscountTx(ctx, tx, id, in.HeaderDiscountPercent, in.HeaderDiscountAmount, in.RoundingAdjustment, disc, chg)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE purchase_order SET subtotal = $2::numeric, discount_total = $3::numeric,
			header_discount_percent = $4::numeric, header_discount_amount = $5::numeric, rounding_adjustment = $6::numeric,
			tax_total = $7::numeric, charges_total = $8::numeric, grand_total = $9::numeric WHERE id = $1
	`, id, shared.FormatMoney(sub), shared.FormatMoney(hd.DiscountTotal),
		hd.HeaderDiscountPercent.StringFixed(4), shared.FormatMoney(hd.HeaderDiscountAmount), shared.FormatMoney(hd.RoundingAdjustment),
		shared.FormatMoney(hd.TaxTotal), shared.FormatMoney(chg), shared.FormatMoney(hd.GrandTotal)); err != nil {
		return nil, shared.Internal("Gagal menghitung total PO.", err)
	}
	if err := savePOPaymentScheduleTx(ctx, tx, id, docDate, paymentTerm, hd.GrandTotal, in.PaymentSchedule); err != nil {
		return nil, err
	}
	out, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_order_update", "purchase_order", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan PO.", err)
	}
	scrubPOCost(actor, out)
	return out, nil
}

func (s *Service) SubmitPurchaseOrder(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*PurchaseOrder, error) {
	prev, err := s.getPurchaseOrder(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:create", prev.BranchID); err != nil {
		return nil, err
	}
	if err := submitGeneric(ctx, s, actor, "purchase_order", id, version, prev.BranchID, "", meta); err != nil {
		return nil, err
	}
	return s.GetPurchaseOrder(ctx, actor, id)
}

func (s *Service) PostPurchaseOrder(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*PurchaseOrder, error) {
	prev, err := s.getPurchaseOrder(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:post", prev.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if idempotencyKey = strings.TrimSpace(idempotencyKey); idempotencyKey != "" {
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "purchase_order_post", actor.ID, hashRequest("purchase_order_post", id, itoa(version)))
		if err != nil {
			return nil, err
		}
		if !claimed {
			var out PurchaseOrder
			if err := json.Unmarshal(cached, &out); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			scrubPOCost(actor, &out)
			return &out, nil
		}
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM purchase_order WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci PO.", err)
	}
	d, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca PO.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status == "pending_approval" {
		return nil, shared.Conflict("PO masih menunggu persetujuan.")
	}
	if d.Status != "draft" && d.Status != "approved" {
		return nil, shared.Conflict("PO tidak dapat diposting pada status saat ini.")
	}
	var poNetSum decimal.Decimal
	for _, ln := range d.Lines {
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
		poNetSum = poNetSum.Add(mustDec(ln.LineNet))
	}
	hdrPct := mustDec(d.HeaderDiscountPercent)
	hdrAmt := mustDec(d.HeaderDiscountAmount)
	if hdrPct.IsNegative() || hdrPct.GreaterThan(decimal.NewFromInt(100)) {
		return nil, shared.BadRequest("Persen diskon total harus di antara 0 dan 100.")
	}
	if hdrAmt.IsNegative() || hdrAmt.GreaterThan(poNetSum) {
		return nil, shared.BadRequest("Diskon total melebihi jumlah neto baris PO.")
	}
	amount, err := purchaseOrderApprovalAmount(ctx, tx, id, d.BranchID)
	if err != nil {
		return nil, err
	}
	if err := requireApprovalTx(ctx, tx, "purchase_order", d.BranchID, d.Status, amount); err != nil {
		return nil, err
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, d.PostingDate)
	if err != nil {
		return nil, err
	}
	number := deref(d.Number)
	if strings.TrimSpace(number) == "" {
		var err error
		number, err = system.NextDocNumberTx(ctx, tx, "PURCHASE_ORDER", d.BranchID, d.PostingDate)
		if err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_order SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memposting PO.", err)
	}
	out, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_order_post", "purchase_order", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting PO.", err)
	}
	scrubPOCost(actor, out)
	return out, nil
}

func (s *Service) CancelPurchaseOrder(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*PurchaseOrder, error) {
	prev, err := s.getPurchaseOrder(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:cancel", prev.BranchID); err != nil {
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
	if _, err := tx.Exec(ctx, `SELECT id FROM purchase_order WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci PO.", err)
	}
	d, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca PO.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status == "cancelled" {
		return nil, shared.Conflict("PO sudah dibatalkan.")
	}
	var childCount int
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM goods_receipt WHERE po_id = $1 AND status <> 'cancelled')
		     + (SELECT count(*) FROM vendor_bill WHERE po_id = $1 AND status <> 'cancelled')
	`, id).Scan(&childCount); err != nil {
		return nil, shared.Internal("Gagal memeriksa dokumen turunan PO.", err)
	}
	if childCount > 0 {
		return nil, shared.Conflict("PO memiliki penerimaan atau tagihan aktif; batalkan dokumen turunan terlebih dahulu.")
	}
	if err := expirePendingApprovalsTx(ctx, tx, "purchase_order", id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_order SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan PO.", err)
	}
	out, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_order_cancel", "purchase_order", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan PO.", err)
	}
	scrubPOCost(actor, out)
	return out, nil
}

func (s *Service) ShortClosePurchaseOrder(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*PurchaseOrder, error) {
	return s.setPOShortClose(ctx, actor, id, version, true, reason, meta)
}

func (s *Service) ReopenPurchaseOrder(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*PurchaseOrder, error) {
	return s.setPOShortClose(ctx, actor, id, version, false, reason, meta)
}

func (s *Service) setPOShortClose(ctx context.Context, actor *auth.Actor, id string, version int, close bool, reason string, meta system.AuditMeta) (*PurchaseOrder, error) {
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
	if err != nil {
		return nil, shared.Internal("Gagal membaca PO.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status != "posted" {
		return nil, shared.Conflict("Hanya PO terkonfirmasi yang dapat ditutup atau dibuka kembali.")
	}
	if d.ShortClosed == close {
		return nil, shared.Conflict("Status tutup PO tidak berubah.")
	}
	if close {
		if _, err := tx.Exec(ctx, `UPDATE purchase_order SET short_closed = true, short_close_reason = $2, short_closed_by = $3, short_closed_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
			return nil, shared.Internal("Gagal menutup PO.", err)
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE purchase_order SET short_closed = false, short_close_reason = NULL, short_closed_by = NULL, short_closed_at = NULL, version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
			return nil, shared.Internal("Gagal membuka kembali PO.", err)
		}
	}
	out, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	action := "purchase_order_short_close"
	if !close {
		action = "purchase_order_reopen"
	}
	if err := writeDocAuditTx(ctx, tx, actor, action, "purchase_order", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit tutup/buka PO.", err)
	}
	scrubPOCost(actor, out)
	return out, nil
}

// RevisePurchaseOrderLines implements PUR-14 / AC-41: change lines of a confirmed PO,
// never below received/billed qty, and re-run approval.
func (s *Service) RevisePurchaseOrderLines(ctx context.Context, actor *auth.Actor, id string, version int, lines []POLineInput, reason string, meta system.AuditMeta) (*PurchaseOrder, error) {
	prev, err := s.getPurchaseOrder(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:create", prev.BranchID); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan perubahan baris PO wajib diisi.")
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
	if err != nil {
		return nil, shared.Internal("Gagal mengunci PO.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status != "posted" {
		return nil, shared.Conflict("Hanya PO terkonfirmasi yang dapat diubah barisnya.")
	}
	if len(lines) == 0 {
		return nil, shared.BadRequest("PO harus memiliki minimal satu baris.")
	}
	oldByID := map[string]POLine{}
	for _, l := range d.Lines {
		oldByID[l.ID] = l
	}
	seen := map[string]bool{}
	subtotal, discountTotal, taxTotal, chargesTotal, grandTotal := decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
	// Charges are carried over unchanged.
	rows, err := tx.Query(ctx, `SELECT id, line_no, description, amount::text, adds_to_stock, adds_to_payable, account_id FROM purchase_order_charge WHERE po_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca biaya PO.", err)
	}
	var charges []POCharge
	for rows.Next() {
		var c POCharge
		if err := rows.Scan(&c.ID, &c.LineNo, &c.Description, &c.Amount, &c.AddsToStock, &c.AddsToPayable, &c.AccountID); err != nil {
			rows.Close()
			return nil, shared.Internal("Gagal memindai biaya PO.", err)
		}
		charges = append(charges, c)
	}
	rows.Close()
	for _, c := range charges {
		amt, _ := decimal.NewFromString(c.Amount)
		chargesTotal = chargesTotal.Add(amt)
	}
	for i, in := range lines {
		lineNo := i + 1
		if strings.TrimSpace(in.ItemID) == "" {
			return nil, shared.BadRequest("Baris " + itoa(lineNo) + ": barang wajib dipilih.")
		}
		qty, err := shared.ParseQty(in.Qty)
		if err != nil || !qty.IsPositive() {
			return nil, shared.BadRequest("Jumlah pada baris " + itoa(lineNo) + " harus lebih dari 0.")
		}
		factor, err := conversionFactorTx(ctx, tx, in.ItemID, in.UOMID)
		if err != nil {
			return nil, err
		}
		uomID := strings.TrimSpace(in.UOMID)
		if uomID == "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&uomID)
		}
		// A-10: reject fractional quantity for integer-only UOMs.
		var isIntOnly bool
		if err := tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, uomID).Scan(&isIntOnly); err == nil && isIntOnly && !qty.Equal(qty.Truncate(0)) {
			return nil, shared.BadRequest("Baris " + itoa(lineNo) + ": satuan ini hanya menerima jumlah bilangan bulat.")
		}
		newBase := qty.Mul(factor)
		var old *POLine
		if strings.TrimSpace(in.ID) != "" {
			l, ok := oldByID[in.ID]
			if !ok {
				return nil, shared.BadRequest("Baris PO tidak ditemukan: " + in.ID)
			}
			old = &l
			seen[in.ID] = true
		}
		if old != nil {
			recv, _ := decimal.NewFromString(old.QtyReceived)
			billed, _ := decimal.NewFromString(old.QtyBilled)
			floor := recv
			if billed.GreaterThan(floor) {
				floor = billed
			}
			if newBase.LessThan(floor) {
				return nil, shared.Conflict("Jumlah baris " + itoa(old.LineNo) + " tidak boleh di bawah jumlah diterima/ditagih (" + floor.StringFixed(6) + ").")
			}
			if recv.IsPositive() || billed.IsPositive() {
				if in.ItemID != old.ItemID {
					return nil, shared.Conflict("Barang pada baris " + itoa(old.LineNo) + " tidak dapat diubah karena sudah diterima/ditagih.")
				}
				if uomID != old.UOMID {
					return nil, shared.Conflict("Satuan pada baris " + itoa(old.LineNo) + " tidak dapat diubah karena sudah diterima/ditagih.")
				}
			}
		}
		unitPrice, err := shared.ParseQty(in.UnitPrice)
		if err != nil || unitPrice.IsNegative() {
			return nil, shared.BadRequest("Baris " + itoa(lineNo) + ": harga satuan tidak valid.")
		}
		if old != nil {
			recv, _ := decimal.NewFromString(old.QtyReceived)
			billed, _ := decimal.NewFromString(old.QtyBilled)
			if recv.IsPositive() || billed.IsPositive() {
				oldPrice, _ := decimal.NewFromString(old.UnitPrice)
				if !unitPrice.Equal(oldPrice) {
					return nil, shared.Conflict("Harga pada baris " + itoa(old.LineNo) + " tidak dapat diubah karena sudah diterima/ditagih.")
				}
			}
		}
		discPct := decimal.Zero
		if strings.TrimSpace(in.DiscountPercent) != "" {
			discPct, err = shared.ParseRate(in.DiscountPercent)
			if err != nil || discPct.IsNegative() || discPct.GreaterThan(decimal.NewFromInt(100)) {
				return nil, shared.BadRequest("Baris " + itoa(lineNo) + ": diskon tidak valid.")
			}
		}
		taxCodeID := strings.TrimSpace(in.TaxCodeID)
		if taxCodeID == "" && old != nil {
			taxCodeID = deref(old.TaxCodeID)
		}
		snap, err := resolveTaxTx(ctx, tx, taxCodeID, d.DocDate)
		if err != nil {
			return nil, err
		}
		amt, err := computeLineAmounts(qty, unitPrice, discPct, snap)
		if err != nil {
			return nil, err
		}
		desc := strings.TrimSpace(in.Description)
		notes := strings.TrimSpace(in.Notes)
		whID := strings.TrimSpace(in.WarehouseID)
		if old != nil {
			if desc == "" {
				desc = deref(old.Description)
			}
			if notes == "" {
				notes = deref(old.Notes)
			}
			if whID == "" {
				whID = deref(old.WarehouseID)
			}
		}
		if whID == "" {
			whID = d.WarehouseID
		}
		if old != nil {
			if _, err := tx.Exec(ctx, `
				UPDATE purchase_order_line SET line_no = $2, item_id = $3, description = $4, uom_id = $5, conversion_factor = $6::numeric,
					qty = $7::numeric, unit_price = $8::numeric, discount_percent = $9::numeric, tax_code_id = $10, tax_rate_id = $11,
					tax_treatment = $12, price_inclusive = $13, tax_rate_percent = $14::numeric, dpp_numerator = $15, dpp_denominator = $16,
					tax_base = $17::numeric, tax_amount = $18::numeric, line_subtotal = $19::numeric, line_discount = $20::numeric,
					line_net = $21::numeric, line_total = $22::numeric, warehouse_id = $23, notes = $24
				WHERE id = $1
			`, old.ID, lineNo, in.ItemID, strPtr(desc), uomID, shared.FormatFactor(factor), shared.FormatQty(qty),
				unitPrice.StringFixed(6), discPct.StringFixed(4), strPtr(snap.TaxCodeID), strPtr(snap.TaxRateID), strPtr(snap.Treatment), snap.PriceInclusive,
				snap.RatePercent.StringFixed(4), snap.DPPNum, snap.DPPDen, shared.FormatMoney(amt.TaxBase), shared.FormatMoney(amt.Tax),
				shared.FormatMoney(amt.Subtotal), shared.FormatMoney(amt.Discount), shared.FormatMoney(amt.Net), shared.FormatMoney(amt.Total),
				strPtr(whID), strPtr(notes)); err != nil {
				return nil, shared.Internal("Gagal memperbarui baris PO.", err)
			}
		} else {
			if _, err := tx.Exec(ctx, `
				INSERT INTO purchase_order_line (
					id, po_id, line_no, item_id, description, uom_id, conversion_factor, qty, unit_price, discount_percent,
					tax_code_id, tax_rate_id, tax_treatment, price_inclusive, tax_rate_percent, dpp_numerator, dpp_denominator,
					tax_base, tax_amount, line_subtotal, line_discount, line_net, line_total, source_line_id, warehouse_id, notes
				) VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8::numeric,$9::numeric,$10::numeric,$11,$12,$13,$14,$15::numeric,$16,$17,
					$18::numeric,$19::numeric,$20::numeric,$21::numeric,$22::numeric,$23::numeric,$24,$25,$26)
			`, shared.NewID("pol"), id, lineNo, in.ItemID, strPtr(in.Description), uomID, shared.FormatFactor(factor), shared.FormatQty(qty),
				unitPrice.StringFixed(6), discPct.StringFixed(4), strPtr(snap.TaxCodeID), strPtr(snap.TaxRateID), strPtr(snap.Treatment), snap.PriceInclusive,
				snap.RatePercent.StringFixed(4), snap.DPPNum, snap.DPPDen, shared.FormatMoney(amt.TaxBase), shared.FormatMoney(amt.Tax),
				shared.FormatMoney(amt.Subtotal), shared.FormatMoney(amt.Discount), shared.FormatMoney(amt.Net), shared.FormatMoney(amt.Total),
				strPtr(in.SourceLineID), strPtr(whID), strPtr(in.Notes)); err != nil {
				return nil, shared.Internal("Gagal menambah baris PO.", err)
			}
		}
		subtotal = subtotal.Add(amt.Subtotal)
		discountTotal = discountTotal.Add(amt.Discount)
		taxTotal = taxTotal.Add(amt.Tax)
		grandTotal = grandTotal.Add(amt.Total)
	}
	grandTotal = grandTotal.Add(chargesTotal)
	for _, old := range d.Lines {
		if seen[old.ID] {
			continue
		}
		recv, _ := decimal.NewFromString(old.QtyReceived)
		billed, _ := decimal.NewFromString(old.QtyBilled)
		if recv.IsPositive() || billed.IsPositive() {
			return nil, shared.Conflict("Baris " + itoa(old.LineNo) + " tidak dapat dihapus karena sudah diterima/ditagih.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM purchase_order_line WHERE id = $1`, old.ID); err != nil {
			return nil, shared.Internal("Gagal menghapus baris PO.", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE purchase_order SET subtotal = $2::numeric, discount_total = $3::numeric, tax_total = $4::numeric, charges_total = $5::numeric,
			grand_total = $6::numeric, version = version + 1, updated_at = now() WHERE id = $1
	`, id, shared.FormatMoney(subtotal), shared.FormatMoney(discountTotal), shared.FormatMoney(taxTotal), shared.FormatMoney(chargesTotal), shared.FormatMoney(grandTotal)); err != nil {
		return nil, shared.Internal("Gagal menghitung ulang total PO.", err)
	}
	// Re-run approval (BR-24, PUR-14): expire previous pending, create new request if a rule matches.
	if err := expirePendingApprovalsTx(ctx, tx, "purchase_order", id); err != nil {
		return nil, err
	}
	amount, err := purchaseOrderApprovalAmount(ctx, tx, id, d.BranchID)
	if err != nil {
		return nil, err
	}
	rule, err := findApprovalRuleTx(ctx, tx, "purchase_order", d.BranchID, amount)
	if err != nil {
		return nil, err
	}
	newStatus := "posted"
	if rule != nil {
		newStatus = "pending_approval"
		apr, err := createApprovalRequestTx(ctx, tx, actor, "purchase_order", id, deref(d.Number), d.BranchID, "posted", amount, rule)
		if err != nil {
			return nil, err
		}
		if apr != nil {
			revPayload, _ := json.Marshal(map[string]any{
				"kind":          "po_revision",
				"subtotal":      d.Subtotal,
				"discountTotal": d.DiscountTotal,
				"taxTotal":      d.TaxTotal,
				"chargesTotal":  d.ChargesTotal,
				"grandTotal":    d.GrandTotal,
				"lines":         d.Lines,
			})
			if _, err := tx.Exec(ctx, `UPDATE approval_request SET payload = $2::jsonb WHERE id = $1`, apr.ID, string(revPayload)); err != nil {
				return nil, shared.Internal("Gagal menyimpan snapshot revisi PO.", err)
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE purchase_order SET status = $2, updated_at = now() WHERE id = $1`, id, newStatus); err != nil {
		return nil, shared.Internal("Gagal memperbarui status PO.", err)
	}
	out, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	out.Approval, _ = latestApprovalTx(ctx, tx, "purchase_order", id)
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_order_revise_lines", "purchase_order", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan baris PO.", err)
	}
	scrubPOCost(actor, out)
	return out, nil
}

// restorePORevisionSnapshotTx restores pre-revision PO lines and totals from approval_request.payload (PO-10).
func restorePORevisionSnapshotTx(ctx context.Context, tx pgx.Tx, poID string, payload []byte) error {
	if len(payload) == 0 {
		return nil
	}
	var snap struct {
		Kind          string   `json:"kind"`
		Subtotal      string   `json:"subtotal"`
		DiscountTotal string   `json:"discountTotal"`
		TaxTotal      string   `json:"taxTotal"`
		ChargesTotal  string   `json:"chargesTotal"`
		GrandTotal    string   `json:"grandTotal"`
		Lines         []POLine `json:"lines"`
	}
	if err := json.Unmarshal(payload, &snap); err != nil || snap.Kind != "po_revision" || len(snap.Lines) == 0 {
		return nil
	}
	keepIDs := make([]string, 0, len(snap.Lines))
	for _, l := range snap.Lines {
		keepIDs = append(keepIDs, l.ID)
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM purchase_order_line WHERE id = $1 AND po_id = $2)`, l.ID, poID).Scan(&exists); err != nil {
			return shared.Internal("Gagal memeriksa baris PO saat memulihkan revisi.", err)
		}
		if exists {
			if _, err := tx.Exec(ctx, `
				UPDATE purchase_order_line SET line_no = $2, item_id = $3, description = $4, uom_id = $5,
					conversion_factor = $6::numeric, qty = $7::numeric, unit_price = $8::numeric, discount_percent = $9::numeric,
					tax_code_id = $10, tax_rate_id = $11, tax_treatment = $12, price_inclusive = $13,
					tax_rate_percent = $14::numeric, dpp_numerator = $15, dpp_denominator = $16,
					tax_base = $17::numeric, tax_amount = $18::numeric, line_subtotal = $19::numeric,
					line_discount = $20::numeric, line_net = $21::numeric, line_total = $22::numeric,
					warehouse_id = $23, notes = $24
				WHERE id = $1
			`, l.ID, l.LineNo, l.ItemID, l.Description, l.UOMID, l.ConversionFactor, l.Qty, l.UnitPrice, l.DiscountPercent,
				l.TaxCodeID, l.TaxRateID, l.TaxTreatment, l.PriceInclusive, l.TaxRatePercent, l.DPPNumerator, l.DPPDenominator,
				l.TaxBase, l.TaxAmount, l.LineSubtotal, l.LineDiscount, l.LineNet, l.LineTotal, l.WarehouseID, l.Notes); err != nil {
				return shared.Internal("Gagal memulihkan baris PO.", err)
			}
		} else {
			if _, err := tx.Exec(ctx, `
				INSERT INTO purchase_order_line (
					id, po_id, line_no, item_id, description, uom_id, conversion_factor, qty, qty_received, qty_billed,
					unit_price, discount_percent, tax_code_id, tax_rate_id, tax_treatment, price_inclusive,
					tax_rate_percent, dpp_numerator, dpp_denominator, tax_base, tax_amount,
					line_subtotal, line_discount, line_net, line_total, source_line_id, warehouse_id, notes
				) VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8::numeric,$9::numeric,$10::numeric,$11::numeric,$12::numeric,
					$13,$14,$15,$16,$17::numeric,$18,$19,$20::numeric,$21::numeric,$22::numeric,$23::numeric,$24::numeric,$25::numeric,$26,$27,$28)
			`, l.ID, poID, l.LineNo, l.ItemID, l.Description, l.UOMID, l.ConversionFactor, l.Qty, l.QtyReceived, l.QtyBilled,
				l.UnitPrice, l.DiscountPercent, l.TaxCodeID, l.TaxRateID, l.TaxTreatment, l.PriceInclusive,
				l.TaxRatePercent, l.DPPNumerator, l.DPPDenominator, l.TaxBase, l.TaxAmount,
				l.LineSubtotal, l.LineDiscount, l.LineNet, l.LineTotal, l.SourceLineID, l.WarehouseID, l.Notes); err != nil {
				return shared.Internal("Gagal menyisipkan ulang baris PO.", err)
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM purchase_order_line WHERE po_id = $1 AND NOT (id = ANY($2::text[])) AND qty_received = 0 AND qty_billed = 0
	`, poID, keepIDs); err != nil {
		return shared.Internal("Gagal menghapus baris tambahan revisi PO.", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE purchase_order SET subtotal = $2::numeric, discount_total = $3::numeric, tax_total = $4::numeric,
			charges_total = $5::numeric, grand_total = $6::numeric, updated_at = now()
		WHERE id = $1
	`, poID, snap.Subtotal, snap.DiscountTotal, snap.TaxTotal, snap.ChargesTotal, snap.GrandTotal); err != nil {
		return shared.Internal("Gagal memulihkan total PO.", err)
	}
	return nil
}

// CopyPurchaseOrder implements ADM-26: new draft from an existing PO with recomputed prices/taxes.
func (s *Service) CopyPurchaseOrder(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) (*PurchaseOrder, error) {
	src, err := s.getPurchaseOrder(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:create", src.BranchID); err != nil {
		return nil, err
	}
	in := POInput{
		BranchID:      src.BranchID,
		VendorID:      src.VendorID,
		PaymentTermID: deref(src.PaymentTermID),
		WarehouseID:   src.WarehouseID,
		Notes:         "Salinan dari " + deref(src.Number),
	}
	for _, l := range src.Lines {
		in.Lines = append(in.Lines, POLineInput{
			ItemID: l.ItemID, Description: deref(l.Description), UOMID: l.UOMID, Qty: l.Qty, UnitPrice: l.UnitPrice,
			DiscountPercent: l.DiscountPercent, TaxCodeID: deref(l.TaxCodeID), WarehouseID: deref(l.WarehouseID), Notes: deref(l.Notes),
		})
	}
	for _, c := range src.Charges {
		addsStock, addsPayable := c.AddsToStock, c.AddsToPayable
		in.Charges = append(in.Charges, POChargeInput{Description: c.Description, Amount: c.Amount, AddsToStock: &addsStock, AddsToPayable: &addsPayable, AccountID: deref(c.AccountID)})
	}
	out, err := s.CreatePurchaseOrder(ctx, actor, in, meta)
	if err != nil {
		return nil, err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE purchase_order SET amended_from_id = $2 WHERE id = $1`, out.ID, src.ID); err != nil {
		return nil, shared.Internal("Gagal menandai salinan PO.", err)
	}
	out.AmendedFromID = &src.ID
	scrubPOCost(actor, out)
	return out, nil
}

// POVendorConfirmationInput holds vendor confirmation metadata recorded on a PO (PO-32).
type POVendorConfirmationInput struct {
	Version                int    `json:"version"`
	VendorConfirmationNo   string `json:"vendorConfirmationNo"`
	VendorConfirmationDate string `json:"vendorConfirmationDate"`
}

// SetPurchaseOrderVendorConfirmation records vendor confirmation number and date on a non-cancelled PO (PO-32).
func (s *Service) SetPurchaseOrderVendorConfirmation(ctx context.Context, actor *auth.Actor, id string, in POVendorConfirmationInput, meta system.AuditMeta) (*PurchaseOrder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id FROM purchase_order WHERE id = $1 FOR UPDATE`, id); err != nil {
		return nil, shared.Internal("Gagal mengunci PO.", err)
	}
	prev, err := s.loadPOTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Purchase order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "purchase_orders:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status == "cancelled" {
		return nil, shared.Conflict("PO yang dibatalkan tidak dapat diisi konfirmasi pemasok.")
	}
	confNo := strings.TrimSpace(in.VendorConfirmationNo)
	confDate := strings.TrimSpace(in.VendorConfirmationDate)
	if confDate != "" && !validDate(confDate) {
		return nil, shared.BadRequest("Tanggal konfirmasi pemasok tidak valid.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE purchase_order SET vendor_confirmation_no = $2, vendor_confirmation_date = $3::date,
			version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, strPtr(confNo), strPtr(confDate)); err != nil {
		return nil, shared.Internal("Gagal menyimpan konfirmasi pemasok.", err)
	}
	out, err := s.loadPOTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "purchase_order_vendor_confirmation", "purchase_order", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit konfirmasi pemasok.", err)
	}
	scrubPOCost(actor, out)
	return out, nil
}
