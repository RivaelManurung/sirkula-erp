package procurement

import (
	"context"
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

// RFQLine represents a requested item line in an RFQ (PUR-09).
type RFQLine struct {
	ID            string  `json:"id"`
	RFQID         string  `json:"rfqId"`
	LineNo        int     `json:"lineNo"`
	ItemID        string  `json:"itemId"`
	SKU           string  `json:"sku,omitempty"`
	ItemName      string  `json:"itemName,omitempty"`
	WarehouseID   *string `json:"warehouseId"`
	WarehouseName *string `json:"warehouseName,omitempty"`
	UOMID         string  `json:"uomId"`
	UOMCode       string  `json:"uomCode,omitempty"`
	Qty           string  `json:"qty"`
	Notes         *string `json:"notes"`
}

// RFQVendor represents an invited vendor on an RFQ.
type RFQVendor struct {
	ID         string     `json:"id"`
	RFQID      string     `json:"rfqId"`
	VendorID   string     `json:"vendorId"`
	VendorCode string     `json:"vendorCode,omitempty"`
	VendorName string     `json:"vendorName,omitempty"`
	SentAt     *time.Time `json:"sentAt"`
}

// RFQQuoteLine represents a vendor's unit price quote for one RFQ line.
type RFQQuoteLine struct {
	ID           string  `json:"id"`
	QuoteID      string  `json:"quoteId"`
	RFQLineID    string  `json:"rfqLineId"`
	UnitPrice    string  `json:"unitPrice"`
	LineTotal    string  `json:"lineTotal"`
	LeadTimeDays int     `json:"leadTimeDays"`
	Notes        *string `json:"notes"`
}

// RFQQuote represents a vendor quote response to an RFQ.
type RFQQuote struct {
	ID           string         `json:"id"`
	RFQID        string         `json:"rfqId"`
	VendorID     string         `json:"vendorId"`
	VendorCode   string         `json:"vendorCode,omitempty"`
	VendorName   string         `json:"vendorName,omitempty"`
	QuoteDate    string         `json:"quoteDate"`
	LeadTimeDays int            `json:"leadTimeDays"`
	PaymentTerms *string        `json:"paymentTerms"`
	TotalAmount  string         `json:"totalAmount"`
	Notes        *string        `json:"notes"`
	CreatedBy    string         `json:"createdBy"`
	CreatedAt    time.Time      `json:"createdAt"`
	Lines        []RFQQuoteLine `json:"lines"`
}

// RFQ represents a Request for Quotation header and children (PUR-09).
type RFQ struct {
	ID              string      `json:"id"`
	Number          *string     `json:"number"`
	BranchID        string      `json:"branchId"`
	BranchCode      string      `json:"branchCode,omitempty"`
	DocDate         string      `json:"docDate"`
	DueDate         *string     `json:"dueDate"`
	Status          string      `json:"status"`
	Version         int         `json:"version"`
	Notes           *string     `json:"notes"`
	AwardedVendorID *string     `json:"awardedVendorId"`
	AwardedPOID     *string     `json:"awardedPoId"`
	CancelReason    *string     `json:"cancelReason"`
	CreatedBy       string      `json:"createdBy"`
	CreatedAt       time.Time   `json:"createdAt"`
	UpdatedAt       time.Time   `json:"updatedAt"`
	Lines           []RFQLine   `json:"lines"`
	Vendors         []RFQVendor `json:"vendors"`
	Quotes          []RFQQuote  `json:"quotes"`
}

// RFQLineInput is the input for creating/updating an RFQ line.
type RFQLineInput struct {
	ItemID      string `json:"itemId"`
	WarehouseID string `json:"warehouseId"`
	UOMID       string `json:"uomId"`
	Qty         string `json:"qty"`
	Notes       string `json:"notes"`
}

// RFQInput is the payload for creating or updating an RFQ.
type RFQInput struct {
	Version   int            `json:"version"`
	BranchID  string         `json:"branchId"`
	DocDate   string         `json:"docDate"`
	DueDate   string         `json:"dueDate"`
	Notes     string         `json:"notes"`
	VendorIDs []string       `json:"vendorIds"`
	Lines     []RFQLineInput `json:"lines"`
}

// RFQQuoteLineInput is the input for one line of a vendor quote.
type RFQQuoteLineInput struct {
	RFQLineID    string `json:"rfqLineId"`
	UnitPrice    string `json:"unitPrice"`
	LeadTimeDays int    `json:"leadTimeDays"`
	Notes        string `json:"notes"`
}

// RFQQuoteInput is the payload for recording a vendor quote.
type RFQQuoteInput struct {
	VendorID     string              `json:"vendorId"`
	QuoteDate    string              `json:"quoteDate"`
	LeadTimeDays int                 `json:"leadTimeDays"`
	PaymentTerms string              `json:"paymentTerms"`
	Notes        string              `json:"notes"`
	Lines        []RFQQuoteLineInput `json:"lines"`
}

// RFQAwardInput is the payload for awarding an RFQ to a vendor and generating a draft PO.
type RFQAwardInput struct {
	Version     int    `json:"version"`
	VendorID    string `json:"vendorId"`
	WarehouseID string `json:"warehouseId"`
	PostingDate string `json:"postingDate"`
	Notes       string `json:"notes"`
}

// RFQFilter filters RFQ list queries.
type RFQFilter struct {
	BranchID string
	Status   string
	Limit    int
	Offset   int
}

// RFQComparisonVendorPrice holds one vendor's price for a specific RFQ line.
type RFQComparisonVendorPrice struct {
	VendorID     string  `json:"vendorId"`
	VendorName   string  `json:"vendorName"`
	UnitPrice    string  `json:"unitPrice"`
	LineTotal    string  `json:"lineTotal"`
	LeadTimeDays int     `json:"leadTimeDays"`
	PaymentTerms *string `json:"paymentTerms"`
	IsLowest     bool    `json:"isLowest"`
}

// RFQComparisonLine holds side-by-side vendor quotes for one RFQ line.
type RFQComparisonLine struct {
	RFQLineID    string                     `json:"rfqLineId"`
	LineNo       int                        `json:"lineNo"`
	ItemID       string                     `json:"itemId"`
	SKU          string                     `json:"sku"`
	ItemName     string                     `json:"itemName"`
	Qty          string                     `json:"qty"`
	UOMCode      string                     `json:"uomCode"`
	LowestPrice  *string                    `json:"lowestPrice"`
	VendorPrices []RFQComparisonVendorPrice `json:"vendorPrices"`
}

// RFQComparisonVendorTotal summarizes each vendor's total quote.
type RFQComparisonVendorTotal struct {
	VendorID     string  `json:"vendorId"`
	VendorName   string  `json:"vendorName"`
	TotalAmount  string  `json:"totalAmount"`
	LeadTimeDays int     `json:"leadTimeDays"`
	PaymentTerms *string `json:"paymentTerms"`
	IsLowest     bool    `json:"isLowest"`
}

// RFQComparison is the side-by-side vendor quote comparison payload.
type RFQComparison struct {
	RFQID        string                     `json:"rfqId"`
	Number       *string                    `json:"number"`
	Status       string                     `json:"status"`
	Lines        []RFQComparisonLine        `json:"lines"`
	VendorTotals []RFQComparisonVendorTotal `json:"vendorTotals"`
}

// ListRFQs lists RFQs within actor's accessible branches.
func (s *Service) ListRFQs(ctx context.Context, actor *auth.Actor, f RFQFilter) ([]RFQ, int, error) {
	if err := auth.Authorize(actor, "purchase_orders:view", f.BranchID); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	where := `WHERE r.branch_id = ANY($1)`
	args := []any{actor.AllowedBranchIDs("purchase_orders:view")}
	idx := 2
	if strings.TrimSpace(f.BranchID) != "" {
		where += fmt.Sprintf(" AND r.branch_id = $%d", idx)
		args = append(args, strings.TrimSpace(f.BranchID))
		idx++
	}
	if strings.TrimSpace(f.Status) != "" {
		where += fmt.Sprintf(" AND r.status = $%d", idx)
		args = append(args, strings.TrimSpace(f.Status))
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM rfq r "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung daftar RFQ.", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT r.id, r.number, r.branch_id, b.code, r.doc_date::text, r.due_date::text,
		       r.status, r.version, r.notes, r.awarded_vendor_id, r.awarded_po_id,
		       r.cancel_reason, r.created_by, r.created_at, r.updated_at
		FROM rfq r
		JOIN branch b ON b.id = r.branch_id
		%s
		ORDER BY r.doc_date DESC, r.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar RFQ.", err)
	}
	defer rows.Close()

	out := []RFQ{}
	for rows.Next() {
		var r RFQ
		if err := rows.Scan(
			&r.ID, &r.Number, &r.BranchID, &r.BranchCode, &r.DocDate, &r.DueDate,
			&r.Status, &r.Version, &r.Notes, &r.AwardedVendorID, &r.AwardedPOID,
			&r.CancelReason, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai RFQ.", err)
		}
		r.Lines = []RFQLine{}
		r.Vendors = []RFQVendor{}
		r.Quotes = []RFQQuote{}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// GetRFQ fetches a single RFQ with lines, vendors, and quotes.
func (s *Service) GetRFQ(ctx context.Context, actor *auth.Actor, id string) (*RFQ, error) {
	if err := auth.Authorize(actor, "purchase_orders:view", ""); err != nil {
		return nil, err
	}
	var r RFQ
	err := s.pool.QueryRow(ctx, `
		SELECT r.id, r.number, r.branch_id, b.code, r.doc_date::text, r.due_date::text,
		       r.status, r.version, r.notes, r.awarded_vendor_id, r.awarded_po_id,
		       r.cancel_reason, r.created_by, r.created_at, r.updated_at
		FROM rfq r
		JOIN branch b ON b.id = r.branch_id
		WHERE r.id = $1
	`, id).Scan(
		&r.ID, &r.Number, &r.BranchID, &r.BranchCode, &r.DocDate, &r.DueDate,
		&r.Status, &r.Version, &r.Notes, &r.AwardedVendorID, &r.AwardedPOID,
		&r.CancelReason, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("RFQ tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca RFQ.", err)
	}
	if err := auth.Authorize(actor, "purchase_orders:view", r.BranchID); err != nil {
		return nil, err
	}

	// Lines
	lRows, err := s.pool.Query(ctx, `
		SELECT l.id, l.rfq_id, l.line_no, l.item_id, i.sku, i.name,
		       l.warehouse_id, w.name, l.uom_id, u.code, l.qty::text, l.notes
		FROM rfq_line l
		JOIN item i ON i.id = l.item_id
		JOIN uom u ON u.id = l.uom_id
		LEFT JOIN warehouse w ON w.id = l.warehouse_id
		WHERE l.rfq_id = $1
		ORDER BY l.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris RFQ.", err)
	}
	defer lRows.Close()
	r.Lines = []RFQLine{}
	for lRows.Next() {
		var l RFQLine
		if err := lRows.Scan(&l.ID, &l.RFQID, &l.LineNo, &l.ItemID, &l.SKU, &l.ItemName,
			&l.WarehouseID, &l.WarehouseName, &l.UOMID, &l.UOMCode, &l.Qty, &l.Notes); err != nil {
			return nil, shared.Internal("Gagal memindai baris RFQ.", err)
		}
		r.Lines = append(r.Lines, l)
	}
	if err := lRows.Err(); err != nil {
		return nil, err
	}

	// Vendors
	vRows, err := s.pool.Query(ctx, `
		SELECT v.id, v.rfq_id, v.vendor_id, p.code, p.name, v.sent_at
		FROM rfq_vendor v
		JOIN party p ON p.id = v.vendor_id
		WHERE v.rfq_id = $1
		ORDER BY p.name ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pemasok RFQ.", err)
	}
	defer vRows.Close()
	r.Vendors = []RFQVendor{}
	for vRows.Next() {
		var v RFQVendor
		if err := vRows.Scan(&v.ID, &v.RFQID, &v.VendorID, &v.VendorCode, &v.VendorName, &v.SentAt); err != nil {
			return nil, shared.Internal("Gagal memindai pemasok RFQ.", err)
		}
		r.Vendors = append(r.Vendors, v)
	}
	if err := vRows.Err(); err != nil {
		return nil, err
	}

	if actor.ShouldHideCost("purchase_orders:view") {
		r.Quotes = []RFQQuote{}
		return &r, nil
	}

	// Quotes
	qRows, err := s.pool.Query(ctx, `
		SELECT q.id, q.rfq_id, q.vendor_id, p.code, p.name, q.quote_date::text,
		       q.lead_time_days, q.payment_terms, q.total_amount::text, q.notes,
		       q.created_by, q.created_at
		FROM rfq_quote q
		JOIN party p ON p.id = q.vendor_id
		WHERE q.rfq_id = $1
		ORDER BY q.total_amount ASC, q.quote_date ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca penawaran RFQ.", err)
	}
	defer qRows.Close()
	r.Quotes = []RFQQuote{}
	quoteIdx := map[string]int{}
	for qRows.Next() {
		var q RFQQuote
		if err := qRows.Scan(&q.ID, &q.RFQID, &q.VendorID, &q.VendorCode, &q.VendorName,
			&q.QuoteDate, &q.LeadTimeDays, &q.PaymentTerms, &q.TotalAmount, &q.Notes,
			&q.CreatedBy, &q.CreatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai penawaran RFQ.", err)
		}
		q.Lines = []RFQQuoteLine{}
		quoteIdx[q.ID] = len(r.Quotes)
		r.Quotes = append(r.Quotes, q)
	}
	if err := qRows.Err(); err != nil {
		return nil, err
	}

	if len(r.Quotes) > 0 {
		qlRows, err := s.pool.Query(ctx, `
			SELECT ql.id, ql.quote_id, ql.rfq_line_id, ql.unit_price::text, ql.line_total::text,
			       ql.lead_time_days, ql.notes
			FROM rfq_quote_line ql
			JOIN rfq_quote q ON q.id = ql.quote_id
			WHERE q.rfq_id = $1
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca baris penawaran RFQ.", err)
		}
		defer qlRows.Close()
		for qlRows.Next() {
			var ql RFQQuoteLine
			if err := qlRows.Scan(&ql.ID, &ql.QuoteID, &ql.RFQLineID, &ql.UnitPrice, &ql.LineTotal,
				&ql.LeadTimeDays, &ql.Notes); err != nil {
				return nil, shared.Internal("Gagal memindai baris penawaran RFQ.", err)
			}
			if idx, ok := quoteIdx[ql.QuoteID]; ok {
				r.Quotes[idx].Lines = append(r.Quotes[idx].Lines, ql)
			}
		}
		if err := qlRows.Err(); err != nil {
			return nil, err
		}
	}

	return &r, nil
}

type parsedRFQLine struct {
	itemID      string
	warehouseID *string
	uomID       string
	qty         decimal.Decimal
	notes       *string
}

func validateRFQInput(in RFQInput) ([]parsedRFQLine, []string, error) {
	if strings.TrimSpace(in.BranchID) == "" {
		return nil, nil, shared.BadRequest("Cabang wajib dipilih.")
	}
	if len(in.Lines) == 0 {
		return nil, nil, shared.BadRequest("Minimal 1 baris barang wajib diisi.")
	}
	lines := make([]parsedRFQLine, 0, len(in.Lines))
	for i, l := range in.Lines {
		itemID := strings.TrimSpace(l.ItemID)
		uomID := strings.TrimSpace(l.UOMID)
		if itemID == "" || uomID == "" {
			return nil, nil, shared.BadRequest(fmt.Sprintf("Baris %d: barang dan satuan wajib diisi.", i+1))
		}
		qty, err := shared.ParseQty(l.Qty)
		if err != nil {
			return nil, nil, err
		}
		if !qty.IsPositive() {
			return nil, nil, shared.BadRequest(fmt.Sprintf("Baris %d: kuantitas harus lebih dari 0.", i+1))
		}
		lines = append(lines, parsedRFQLine{
			itemID:      itemID,
			warehouseID: emptyToNil(l.WarehouseID),
			uomID:       uomID,
			qty:         qty,
			notes:       emptyToNil(l.Notes),
		})
	}

	seen := map[string]bool{}
	vendors := make([]string, 0, len(in.VendorIDs))
	for _, vid := range in.VendorIDs {
		t := strings.TrimSpace(vid)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		vendors = append(vendors, t)
	}
	return lines, vendors, nil
}

// CreateRFQ creates a new draft RFQ (PUR-09).
func (s *Service) CreateRFQ(ctx context.Context, actor *auth.Actor, in RFQInput, meta system.AuditMeta) (*RFQ, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "purchase_orders:create", in.BranchID); err != nil {
		return nil, err
	}
	lines, vendors, err := validateRFQInput(in)
	if err != nil {
		return nil, err
	}
	docDate := parseDateOrToday(in.DocDate)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("rfq")
	_, err = tx.Exec(ctx, `
		INSERT INTO rfq (id, branch_id, doc_date, due_date, status, version, notes, created_by)
		VALUES ($1, $2, $3::date, $4::date, 'draft', 1, $5, $6)
	`, id, in.BranchID, docDate, emptyToNil(in.DueDate), emptyToNil(in.Notes), actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membuat RFQ.", err)
	}

	for i, l := range lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO rfq_line (id, rfq_id, line_no, item_id, warehouse_id, uom_id, qty, notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8)
		`, shared.NewID("rfql"), id, i+1, l.itemID, l.warehouseID, l.uomID, shared.FormatQty(l.qty), l.notes); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris RFQ.", err)
		}
	}
	for _, vid := range vendors {
		if _, err := tx.Exec(ctx, `
			INSERT INTO rfq_vendor (id, rfq_id, vendor_id)
			VALUES ($1, $2, $3)
		`, shared.NewID("rfqv"), id, vid); err != nil {
			return nil, shared.Internal("Gagal menyimpan pemasok RFQ.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "rfq_create", "rfq", &id, &in.BranchID, nil, in, "Buat RFQ", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan RFQ.", err)
	}
	return s.GetRFQ(ctx, actor, id)
}

// UpdateRFQ updates a draft RFQ with optimistic locking (PUR-09).
func (s *Service) UpdateRFQ(ctx context.Context, actor *auth.Actor, id string, in RFQInput, meta system.AuditMeta) (*RFQ, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "purchase_orders:create", in.BranchID); err != nil {
		return nil, err
	}
	lines, vendors, err := validateRFQInput(in)
	if err != nil {
		return nil, err
	}
	docDate := parseDateOrToday(in.DocDate)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM rfq WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("RFQ tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci RFQ.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya RFQ berstatus draft yang dapat diubah.")
	}
	if in.Version > 0 && in.Version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah. Muat ulang dan coba lagi.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE rfq
		SET doc_date = $2::date, due_date = $3::date, notes = $4, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, emptyToNil(in.DueDate), emptyToNil(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui RFQ.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM rfq_line WHERE rfq_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris RFQ lama.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM rfq_vendor WHERE rfq_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus pemasok RFQ lama.", err)
	}
	for i, l := range lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO rfq_line (id, rfq_id, line_no, item_id, warehouse_id, uom_id, qty, notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8)
		`, shared.NewID("rfql"), id, i+1, l.itemID, l.warehouseID, l.uomID, shared.FormatQty(l.qty), l.notes); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris RFQ.", err)
		}
	}
	for _, vid := range vendors {
		if _, err := tx.Exec(ctx, `
			INSERT INTO rfq_vendor (id, rfq_id, vendor_id)
			VALUES ($1, $2, $3)
		`, shared.NewID("rfqv"), id, vid); err != nil {
			return nil, shared.Internal("Gagal menyimpan pemasok RFQ.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "rfq_update", "rfq", &id, &branchID, nil, in, "Perbarui RFQ", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan RFQ.", err)
	}
	return s.GetRFQ(ctx, actor, id)
}

// SendRFQ transitions a draft RFQ to sent, assigns a doc number, and stamps sent_at on invited vendors (PUR-09).
func (s *Service) SendRFQ(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*RFQ, error) {
	if err := auth.AuthorizeAny(actor, []string{"purchase_orders:create", "purchase_orders:post"}, ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID, docDate string
	var curVer int
	var curNum *string
	err = tx.QueryRow(ctx, `SELECT status, branch_id, doc_date::text, version, number FROM rfq WHERE id = $1 FOR UPDATE`, id).
		Scan(&status, &branchID, &docDate, &curVer, &curNum)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("RFQ tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci RFQ.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya RFQ berstatus draft yang dapat dikirim.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	var vendorCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM rfq_vendor WHERE rfq_id = $1`, id).Scan(&vendorCount); err != nil {
		return nil, shared.Internal("Gagal memeriksa pemasok RFQ.", err)
	}
	if vendorCount == 0 {
		return nil, shared.BadRequest("Minimal 1 pemasok harus diundang sebelum mengirim RFQ.")
	}

	num := derefStr(curNum)
	if num == "" {
		num, err = nextDocNumberTx(ctx, tx, "RFQ", branchID, docDate, "RFQ")
		if err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE rfq SET number = $2, status = 'sent', version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, num); err != nil {
		return nil, shared.Internal("Gagal mengirim RFQ.", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE rfq_vendor SET sent_at = now() WHERE rfq_id = $1 AND sent_at IS NULL`, id); err != nil {
		return nil, shared.Internal("Gagal memperbarui waktu kirim pemasok.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "rfq_send", "rfq", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "sent", "number": num}, "Kirim RFQ ke pemasok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pengiriman RFQ.", err)
	}
	return s.GetRFQ(ctx, actor, id)
}

// RecordQuote records or replaces a vendor quote for a sent RFQ (PUR-09).
func (s *Service) RecordQuote(ctx context.Context, actor *auth.Actor, rfqID string, in RFQQuoteInput, meta system.AuditMeta) (*RFQ, error) {
	if err := auth.Authorize(actor, "purchase_orders:create", ""); err != nil {
		return nil, err
	}
	in.VendorID = strings.TrimSpace(in.VendorID)
	if in.VendorID == "" {
		return nil, shared.BadRequest("Pemasok wajib dipilih.")
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Minimal 1 baris penawaran wajib diisi.")
	}
	quoteDate := parseDateOrToday(in.QuoteDate)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	err = tx.QueryRow(ctx, `SELECT status, branch_id FROM rfq WHERE id = $1 FOR UPDATE`, rfqID).Scan(&status, &branchID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("RFQ tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci RFQ.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "sent" && status != "draft" {
		return nil, shared.Conflict("Penawaran hanya dapat dicatat untuk RFQ berstatus draft atau sent.")
	}

	// Ensure vendor is linked to RFQ (auto-add if missing so workflow stays smooth)
	if _, err := tx.Exec(ctx, `
		INSERT INTO rfq_vendor (id, rfq_id, vendor_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (rfq_id, vendor_id) DO NOTHING
	`, shared.NewID("rfqv"), rfqID, in.VendorID); err != nil {
		return nil, shared.Internal("Gagal memastikan pemasok pada RFQ.", err)
	}

	// Load RFQ line quantities
	lineRows, err := tx.Query(ctx, `SELECT id, qty::text FROM rfq_line WHERE rfq_id = $1`, rfqID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris RFQ.", err)
	}
	lineQty := map[string]decimal.Decimal{}
	for lineRows.Next() {
		var lid, qstr string
		if err := lineRows.Scan(&lid, &qstr); err != nil {
			lineRows.Close()
			return nil, shared.Internal("Gagal memindai baris RFQ.", err)
		}
		q, _ := decimal.NewFromString(qstr)
		lineQty[lid] = q
	}
	lineRows.Close()
	if err := lineRows.Err(); err != nil {
		return nil, err
	}

	type parsedQL struct {
		rfqLineID    string
		unitPrice    decimal.Decimal
		lineTotal    decimal.Decimal
		leadTimeDays int
		notes        *string
	}
	total := decimal.Zero
	parsed := make([]parsedQL, 0, len(in.Lines))
	for i, ql := range in.Lines {
		lid := strings.TrimSpace(ql.RFQLineID)
		qty, ok := lineQty[lid]
		if !ok {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: rfqLineId tidak ditemukan pada RFQ ini.", i+1))
		}
		price, err := decimal.NewFromString(strings.TrimSpace(ql.UnitPrice))
		if err != nil || price.IsNegative() {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: harga satuan tidak valid.", i+1))
		}
		lt := shared.RoundMoney(qty.Mul(price))
		total = total.Add(lt)
		ltDays := ql.LeadTimeDays
		if ltDays <= 0 {
			ltDays = in.LeadTimeDays
		}
		parsed = append(parsed, parsedQL{
			rfqLineID:    lid,
			unitPrice:    price.Round(6),
			lineTotal:    lt,
			leadTimeDays: ltDays,
			notes:        emptyToNil(ql.Notes),
		})
	}

	var quoteID string
	err = tx.QueryRow(ctx, `SELECT id FROM rfq_quote WHERE rfq_id = $1 AND vendor_id = $2`, rfqID, in.VendorID).Scan(&quoteID)
	if errors.Is(err, pgx.ErrNoRows) {
		quoteID = shared.NewID("rfqq")
		if _, err := tx.Exec(ctx, `
			INSERT INTO rfq_quote (
				id, rfq_id, vendor_id, quote_date, lead_time_days,
				payment_terms, total_amount, notes, created_by
			) VALUES ($1, $2, $3, $4::date, $5, $6, $7::numeric, $8, $9)
		`, quoteID, rfqID, in.VendorID, quoteDate, in.LeadTimeDays,
			emptyToNil(in.PaymentTerms), shared.FormatMoney(total), emptyToNil(in.Notes), actor.ID); err != nil {
			return nil, shared.Internal("Gagal menyimpan penawaran RFQ.", err)
		}
	} else if err != nil {
		return nil, shared.Internal("Gagal memeriksa penawaran RFQ.", err)
	} else {
		if _, err := tx.Exec(ctx, `
			UPDATE rfq_quote
			SET quote_date = $2::date, lead_time_days = $3, payment_terms = $4,
			    total_amount = $5::numeric, notes = $6
			WHERE id = $1
		`, quoteID, quoteDate, in.LeadTimeDays, emptyToNil(in.PaymentTerms), shared.FormatMoney(total), emptyToNil(in.Notes)); err != nil {
			return nil, shared.Internal("Gagal memperbarui penawaran RFQ.", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM rfq_quote_line WHERE quote_id = $1`, quoteID); err != nil {
			return nil, shared.Internal("Gagal menghapus baris penawaran lama.", err)
		}
	}

	for _, ql := range parsed {
		if _, err := tx.Exec(ctx, `
			INSERT INTO rfq_quote_line (
				id, quote_id, rfq_line_id, unit_price, line_total, lead_time_days, notes
			) VALUES ($1, $2, $3, $4::numeric, $5::numeric, $6, $7)
		`, shared.NewID("rfqlq"), quoteID, ql.rfqLineID, ql.unitPrice.StringFixed(6),
			shared.FormatMoney(ql.lineTotal), ql.leadTimeDays, ql.notes); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris penawaran RFQ.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "rfq_record_quote", "rfq", &rfqID, &branchID, nil, map[string]any{
		"vendorId":    in.VendorID,
		"totalAmount": shared.FormatMoney(total),
	}, "Catat penawaran pemasok RFQ", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit penawaran RFQ.", err)
	}
	return s.GetRFQ(ctx, actor, rfqID)
}

// CompareRFQ builds a side-by-side vendor comparison matrix for an RFQ (PUR-09).
func (s *Service) CompareRFQ(ctx context.Context, actor *auth.Actor, rfqID string) (*RFQComparison, error) {
	if actor != nil && actor.ShouldHideCost("purchase_orders:view") {
		return nil, shared.Forbidden("Anda tidak memiliki izin untuk melihat harga beli.")
	}
	rfq, err := s.GetRFQ(ctx, actor, rfqID)
	if err != nil {
		return nil, err
	}

	cmp := &RFQComparison{
		RFQID:        rfq.ID,
		Number:       rfq.Number,
		Status:       rfq.Status,
		Lines:        make([]RFQComparisonLine, 0, len(rfq.Lines)),
		VendorTotals: make([]RFQComparisonVendorTotal, 0, len(rfq.Quotes)),
	}

	// Map quote lines by rfq_line_id
	byLine := map[string][]RFQComparisonVendorPrice{}
	lowestByLine := map[string]decimal.Decimal{}
	hasLowestByLine := map[string]bool{}

	var minTotal decimal.Decimal
	hasMinTotal := false
	for _, q := range rfq.Quotes {
		tot, _ := decimal.NewFromString(q.TotalAmount)
		if !hasMinTotal || tot.LessThan(minTotal) {
			minTotal = tot
			hasMinTotal = true
		}
		for _, ql := range q.Lines {
			up, _ := decimal.NewFromString(ql.UnitPrice)
			if !hasLowestByLine[ql.RFQLineID] || up.LessThan(lowestByLine[ql.RFQLineID]) {
				lowestByLine[ql.RFQLineID] = up
				hasLowestByLine[ql.RFQLineID] = true
			}
			byLine[ql.RFQLineID] = append(byLine[ql.RFQLineID], RFQComparisonVendorPrice{
				VendorID:     q.VendorID,
				VendorName:   q.VendorName,
				UnitPrice:    ql.UnitPrice,
				LineTotal:    ql.LineTotal,
				LeadTimeDays: ql.LeadTimeDays,
				PaymentTerms: q.PaymentTerms,
			})
		}
	}

	for _, q := range rfq.Quotes {
		tot, _ := decimal.NewFromString(q.TotalAmount)
		cmp.VendorTotals = append(cmp.VendorTotals, RFQComparisonVendorTotal{
			VendorID:     q.VendorID,
			VendorName:   q.VendorName,
			TotalAmount:  q.TotalAmount,
			LeadTimeDays: q.LeadTimeDays,
			PaymentTerms: q.PaymentTerms,
			IsLowest:     hasMinTotal && tot.Equal(minTotal),
		})
	}

	for _, l := range rfq.Lines {
		prices := byLine[l.ID]
		if prices == nil {
			prices = []RFQComparisonVendorPrice{}
		}
		var lowestPtr *string
		if hasLowestByLine[l.ID] {
			lv := lowestByLine[l.ID].StringFixed(6)
			lowestPtr = &lv
			for i := range prices {
				up, _ := decimal.NewFromString(prices[i].UnitPrice)
				prices[i].IsLowest = up.Equal(lowestByLine[l.ID])
			}
		}
		cmp.Lines = append(cmp.Lines, RFQComparisonLine{
			RFQLineID:    l.ID,
			LineNo:       l.LineNo,
			ItemID:       l.ItemID,
			SKU:          l.SKU,
			ItemName:     l.ItemName,
			Qty:          l.Qty,
			UOMCode:      l.UOMCode,
			LowestPrice:  lowestPtr,
			VendorPrices: prices,
		})
	}

	return cmp, nil
}

// AwardRFQ awards an RFQ to a vendor quote and creates a draft purchase_order (PUR-09).
func (s *Service) AwardRFQ(ctx context.Context, actor *auth.Actor, rfqID string, in RFQAwardInput, meta system.AuditMeta) (map[string]any, error) {
	if err := auth.Authorize(actor, "purchase_orders:create", ""); err != nil {
		return nil, err
	}
	in.VendorID = strings.TrimSpace(in.VendorID)
	if in.VendorID == "" {
		return nil, shared.BadRequest("Pemasok pemenang wajib dipilih.")
	}
	postingDate := parseDateOrToday(in.PostingDate)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM rfq WHERE id = $1 FOR UPDATE`, rfqID).Scan(&status, &branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("RFQ tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci RFQ.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "sent" {
		return nil, shared.Conflict("Hanya RFQ berstatus sent yang dapat dimenangkan.")
	}
	if in.Version > 0 && in.Version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	var quoteID string
	err = tx.QueryRow(ctx, `SELECT id FROM rfq_quote WHERE rfq_id = $1 AND vendor_id = $2`, rfqID, in.VendorID).Scan(&quoteID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.BadRequest("Belum ada penawaran tercatat dari pemasok yang dipilih.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca penawaran pemenang.", err)
	}

	// Determine warehouse for PO header
	warehouseID := strings.TrimSpace(in.WarehouseID)
	if warehouseID == "" {
		_ = tx.QueryRow(ctx, `SELECT warehouse_id FROM rfq_line WHERE rfq_id = $1 AND warehouse_id IS NOT NULL ORDER BY line_no ASC LIMIT 1`, rfqID).Scan(&warehouseID)
	}
	if warehouseID == "" {
		err = tx.QueryRow(ctx, `SELECT id FROM warehouse WHERE branch_id = $1 AND active = true ORDER BY code ASC LIMIT 1`, branchID).Scan(&warehouseID)
		if err != nil {
			return nil, shared.BadRequest("Gudang tujuan wajib dipilih untuk membuat PO draft.")
		}
	}

	// Load RFQ lines joined with quote lines
	rows, err := tx.Query(ctx, `
		SELECT l.id, l.line_no, l.item_id, i.name, i.base_uom_id, l.warehouse_id, l.uom_id, l.qty::text,
		       COALESCE(ql.unit_price, 0)::text, l.notes,
		       CASE WHEN l.uom_id = i.base_uom_id THEN 1.000000000
		            ELSE COALESCE(iu.conversion_factor, 0) END::text
		FROM rfq_line l
		JOIN item i ON i.id = l.item_id
		LEFT JOIN item_uom iu ON iu.item_id = l.item_id AND iu.uom_id = l.uom_id
		LEFT JOIN rfq_quote_line ql ON ql.rfq_line_id = l.id AND ql.quote_id = $2
		WHERE l.rfq_id = $1
		ORDER BY l.line_no ASC
	`, rfqID, quoteID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris RFQ untuk PO.", err)
	}
	type poLineData struct {
		lineNo           int
		itemID           string
		description      string
		warehouseID      *string
		uomID            string
		conversionFactor decimal.Decimal
		qty              decimal.Decimal
		unitPrice        decimal.Decimal
		lineTotal        decimal.Decimal
		notes            *string
	}
	poLines := []poLineData{}
	subtotal := decimal.Zero
	for rows.Next() {
		var (
			lid, itemID, itemName, baseUOMID, uomID, qtyStr, priceStr, factorStr string
			lineNo                                                               int
			whID, notes                                                          *string
		)
		if err := rows.Scan(&lid, &lineNo, &itemID, &itemName, &baseUOMID, &whID, &uomID, &qtyStr, &priceStr, &notes, &factorStr); err != nil {
			rows.Close()
			return nil, shared.Internal("Gagal memindai baris RFQ.", err)
		}
		if uomID == "" {
			uomID = baseUOMID
		}
		factor, _ := decimal.NewFromString(factorStr)
		if uomID == baseUOMID {
			factor = decimal.NewFromInt(1)
		} else if !factor.IsPositive() {
			rows.Close()
			return nil, shared.BadRequest("Satuan pada baris RFQ tidak terdaftar untuk barang ini.")
		}
		qty, _ := decimal.NewFromString(qtyStr)
		price, _ := decimal.NewFromString(priceStr)
		lt := shared.RoundMoney(qty.Mul(price))
		subtotal = subtotal.Add(lt)
		poLines = append(poLines, poLineData{
			lineNo:           lineNo,
			itemID:           itemID,
			description:      itemName,
			warehouseID:      whID,
			uomID:            uomID,
			conversionFactor: factor,
			qty:              qty,
			unitPrice:        price,
			lineTotal:        lt,
			notes:            notes,
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	poID := shared.NewID("po")
	_, err = tx.Exec(ctx, `
		INSERT INTO purchase_order (
			id, branch_id, doc_date, posting_date, vendor_id, warehouse_id,
			status, version, currency, exchange_rate,
			subtotal, discount_total, tax_total, charges_total, grand_total,
			notes, created_by
		) VALUES (
			$1, $2, $3::date, $3::date, $4, $5,
			'draft', 1, 'IDR', 1.00000000,
			$6::numeric, 0.00, 0.00, 0.00, $6::numeric,
			$7, $8
		)
	`, poID, branchID, postingDate, in.VendorID, warehouseID,
		shared.FormatMoney(subtotal), emptyToNil(in.Notes), actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membuat PO draft dari RFQ.", err)
	}

	for _, l := range poLines {
		lwh := warehouseID
		if l.warehouseID != nil && *l.warehouseID != "" {
			lwh = *l.warehouseID
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO purchase_order_line (
				id, po_id, line_no, item_id, description, uom_id, conversion_factor,
				qty, unit_price, discount_percent, line_subtotal, line_discount,
				line_net, line_total, warehouse_id, notes
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7::numeric,
				$8::numeric, $9::numeric, 0.0000, $10::numeric, 0.00,
				$10::numeric, $10::numeric, $11, $12
			)
		`, shared.NewID("pol"), poID, l.lineNo, l.itemID, l.description, l.uomID, shared.FormatFactor(l.conversionFactor),
			shared.FormatQty(l.qty), l.unitPrice.StringFixed(6), shared.FormatMoney(l.lineTotal),
			lwh, l.notes)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris PO draft.", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE rfq
		SET status = 'awarded', awarded_vendor_id = $2, awarded_po_id = $3,
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, rfqID, in.VendorID, poID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status RFQ.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "rfq_award", "rfq", &rfqID, &branchID, map[string]any{"status": status}, map[string]any{
		"status":          "awarded",
		"awardedVendorId": in.VendorID,
		"awardedPoId":     poID,
	}, "Menangkan RFQ dan buat PO draft", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pemenang RFQ.", err)
	}

	return map[string]any{
		"rfqId":           rfqID,
		"status":          "awarded",
		"awardedVendorId": in.VendorID,
		"poId":            poID,
		"poStatus":        "draft",
		"grandTotal":      shared.FormatMoney(subtotal),
	}, nil
}

// CancelRFQ cancels a draft or sent RFQ with a mandatory reason (PUR-09).
func (s *Service) CancelRFQ(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*RFQ, error) {
	if err := auth.AuthorizeAny(actor, []string{"purchase_orders:cancel", "purchase_orders:create"}, ""); err != nil {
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

	var status, branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM rfq WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("RFQ tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci RFQ.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status == "awarded" {
		return nil, shared.Conflict("RFQ yang sudah dimenangkan tidak dapat dibatalkan.")
	}
	if status == "cancelled" {
		return nil, shared.Conflict("RFQ sudah dibatalkan.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE rfq SET status = 'cancelled', cancel_reason = $2, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason); err != nil {
		return nil, shared.Internal("Gagal membatalkan RFQ.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "rfq_cancel", "rfq", &id, &branchID, map[string]any{"status": status}, map[string]any{"status": "cancelled", "reason": reason}, "Batalkan RFQ", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan RFQ.", err)
	}
	return s.GetRFQ(ctx, actor, id)
}
