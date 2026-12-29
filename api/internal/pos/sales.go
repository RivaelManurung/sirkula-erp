package pos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
	"sirkula/api/internal/workflow/printtpl"
)

// CatalogItem represents a fast-lookup POS catalog row (POS-02).
type CatalogItem struct {
	ItemID            string  `json:"itemId"`
	SKU               string  `json:"sku"`
	Name              string  `json:"name"`
	Barcode           *string `json:"barcode"`
	UOMID             string  `json:"uomId"`
	UOMCode           string  `json:"uomCode"`
	ItemType          string  `json:"itemType"`
	DefaultSalesPrice string  `json:"defaultSalesPrice"`
	AvailableQty      string  `json:"availableQty"`
	HasBatch          bool    `json:"hasBatch"`
	HasSerial         bool    `json:"hasSerial"`
}

// POSSale represents a POS sale or return document (POS-02..POS-06).
type POSSale struct {
	ID                string        `json:"id"`
	Number            *string       `json:"number"`
	SessionID         string        `json:"sessionId"`
	BranchID          string        `json:"branchId"`
	BranchName        string        `json:"branchName,omitempty"`
	WarehouseID       string        `json:"warehouseId"`
	CustomerID        *string       `json:"customerId"`
	CustomerName      *string       `json:"customerName,omitempty"`
	Kind              string        `json:"kind"`
	IsReturn          bool          `json:"isReturn"`
	OriginalSaleID    *string       `json:"originalSaleId"`
	DocDate           string        `json:"docDate"`
	PostingDate       string        `json:"postingDate"`
	Subtotal          string        `json:"subtotal"`
	DiscountTotal     string        `json:"discountTotal"`
	TaxTotal          string        `json:"taxTotal"`
	GrandTotal        string        `json:"grandTotal"`
	MDRTotal          string        `json:"mdrTotal"`
	ChangeAmount      string        `json:"changeAmount"`
	COGSTotal         string        `json:"cogsTotal"`
	JournalEntryID    *string       `json:"journalEntryId"`
	ReversalJournalID *string       `json:"reversalJournalId"`
	Status            string        `json:"status"`
	Version           int           `json:"version"`
	VoidReason        *string       `json:"voidReason"`
	VoidedBy          *string       `json:"voidedBy"`
	VoidedAt          *time.Time    `json:"voidedAt"`
	Notes             *string       `json:"notes"`
	CreatedBy         string        `json:"createdBy"`
	PostedBy          *string       `json:"postedBy"`
	PostedAt          *time.Time    `json:"postedAt"`
	CreatedAt         time.Time     `json:"createdAt"`
	UpdatedAt         time.Time     `json:"updatedAt"`
	Lines             []POSSaleLine `json:"lines,omitempty"`
	Payments          []POSPayment  `json:"payments,omitempty"`
}

// POSSaleLine represents a line item in a POS sale or return.
type POSSaleLine struct {
	ID              string  `json:"id"`
	SaleID          string  `json:"saleId"`
	LineNo          int     `json:"lineNo"`
	ItemID          string  `json:"itemId"`
	SKU             string  `json:"sku,omitempty"`
	ItemName        string  `json:"itemName,omitempty"`
	UOMID           string  `json:"uomId"`
	UOMCode         string  `json:"uomCode,omitempty"`
	Qty             string  `json:"qty"`
	BaseQty         string  `json:"baseQty"`
	UnitPrice       string  `json:"unitPrice"`
	DiscountPercent string  `json:"discountPercent"`
	DiscountAmount  string  `json:"discountAmount"`
	TaxCodeID       *string `json:"taxCodeId"`
	TaxAmount       string  `json:"taxAmount"`
	LineTotal       string  `json:"lineTotal"`
	UnitCost        string  `json:"unitCost"`
	COGSAmount      string  `json:"cogsAmount"`
	BatchNo         *string `json:"batchNo"`
	SerialNo        *string `json:"serialNo"`
}

// POSPayment represents a payment tender on a POS sale or return (POS-03).
type POSPayment struct {
	ID            string  `json:"id"`
	SaleID        string  `json:"saleId"`
	Method        string  `json:"method"`
	BankAccountID *string `json:"bankAccountId"`
	Amount        string  `json:"amount"`
	MDRPercent    string  `json:"mdrPercent"`
	MDRAmount     string  `json:"mdrAmount"`
	Reference     *string `json:"reference"`
}

// SaleFilter filters POS sale queries.
type SaleFilter struct {
	SessionID string
	BranchID  string
	Status    string
	Kind      string
	FromDate  string
	ToDate    string
	Limit     int
	Offset    int
}

// SaleLineInput describes a line when creating a POS sale.
type SaleLineInput struct {
	ItemID          string `json:"itemId"`
	UOMID           string `json:"uomId"`
	Qty             string `json:"qty"`
	UnitPrice       string `json:"unitPrice"`
	DiscountPercent string `json:"discountPercent"`
	DiscountAmount  string `json:"discountAmount"`
	TaxCodeID       string `json:"taxCodeId"`
	BatchNo         string `json:"batchNo"`
	SerialNo        string `json:"serialNo"`
}

// PaymentInput describes a payment tender on a POS sale/return.
type PaymentInput struct {
	Method        string `json:"method"` // cash | transfer | qris | edc
	BankAccountID string `json:"bankAccountId"`
	Amount        string `json:"amount"`
	MDRPercent    string `json:"mdrPercent"`
	MDRAmount     string `json:"mdrAmount"`
	Reference     string `json:"reference"`
}

// CreateSaleInput describes creating a draft POS sale (POS-02, POS-03).
type CreateSaleInput struct {
	SessionID      string          `json:"sessionId"`
	BranchID       string          `json:"branchId"`
	WarehouseID    string          `json:"warehouseId"`
	CustomerID     string          `json:"customerId"`
	DocDate        string          `json:"docDate"`
	PostingDate    string          `json:"postingDate"`
	Notes          string          `json:"notes"`
	IdempotencyKey string          `json:"idempotencyKey"`
	Lines          []SaleLineInput `json:"lines"`
	Payments       []PaymentInput  `json:"payments"`
	dryRun         bool
}

// generalPriceSQL memilih harga dari daftar harga umum (tanpa pelanggan/grup) yang berlaku.
// Argumennya ekspresi SQL dari kode ini, bukan masukan pengguna.
func generalPriceSQL(item, uom, qty, date string) string {
	return fmt.Sprintf(`SELECT pli.unit_price FROM price_list pl JOIN price_list_item pli ON pli.price_list_id = pl.id
		WHERE pl.active AND pl.party_id IS NULL AND pl.party_group_id IS NULL AND pl.currency = 'IDR'
		  AND pl.effective_from <= %[4]s AND (pl.effective_to IS NULL OR pl.effective_to >= %[4]s)
		  AND pli.item_id = %[1]s AND pli.uom_id = %[2]s AND pli.min_qty <= %[3]s
		ORDER BY pl.priority, pli.min_qty DESC, pl.effective_from DESC LIMIT 1`, item, uom, qty, date)
}

// SearchCatalog provides fast barcode/keyword item lookup with price and available stock (POS-02).
func (s *Service) SearchCatalog(ctx context.Context, actor *auth.Actor, q, barcode, branchID, warehouseID string) ([]CatalogItem, error) {
	if actor == nil {
		return nil, shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	branchID = strings.TrimSpace(branchID)
	if branchID != "" && !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	warehouseID = strings.TrimSpace(warehouseID)
	if warehouseID != "" && branchID != "" {
		var whBranch string
		var whActive bool
		if err := s.pool.QueryRow(ctx, `SELECT branch_id, active FROM warehouse WHERE id = $1`, warehouseID).Scan(&whBranch, &whActive); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.NotFound("Gudang tidak ditemukan.")
			}
			return nil, shared.Internal("Gagal memeriksa gudang.", err)
		}
		if !whActive || whBranch != branchID {
			return nil, shared.BadRequest("Gudang bukan milik cabang ini atau tidak aktif.")
		}
	}
	q = strings.TrimSpace(q)
	barcode = strings.TrimSpace(barcode)

	args := []any{}
	idx := 1
	whJoin := "AND false"
	if warehouseID != "" {
		whJoin = fmt.Sprintf("AND sb.warehouse_id = $%d", idx)
		args = append(args, warehouseID)
		idx++
	}
	where := "WHERE i.active = true AND i.is_template = false"
	if barcode != "" {
		where += fmt.Sprintf(" AND ib.barcode = $%d", idx)
		args = append(args, barcode)
		idx++
	} else if q != "" {
		where += fmt.Sprintf(" AND (i.sku ILIKE $%d OR i.name ILIKE $%d OR ib.barcode = $%d)", idx, idx, idx+1)
		args = append(args, "%"+q+"%", q)
		idx += 2
	}

	query := fmt.Sprintf(`
		SELECT i.id, i.sku, i.name, ib.barcode,
		       COALESCE(i.sales_uom_id, i.base_uom_id) AS uom_id, u.code,
		       i.item_type, COALESCE(pp.unit_price, i.default_sales_price)::text,
		       COALESCE(sb.qty - sb.reserved_qty, 0)::text AS available_qty,
		       i.has_batch, i.has_serial
		FROM item i
		JOIN uom u ON u.id = COALESCE(i.sales_uom_id, i.base_uom_id)
		LEFT JOIN item_barcode ib ON ib.item_id = i.id
		LEFT JOIN stock_balance sb ON sb.item_id = i.id %s
		LEFT JOIN LATERAL (`+generalPriceSQL("i.id", "COALESCE(i.sales_uom_id, i.base_uom_id)", "1", "current_date")+`) pp ON true
		%s
		ORDER BY i.name ASC
		LIMIT 50
	`, whJoin, where)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, shared.Internal("Gagal mencari katalog barang POS.", err)
	}
	defer rows.Close()

	out := []CatalogItem{}
	for rows.Next() {
		var c CatalogItem
		if err := rows.Scan(
			&c.ItemID, &c.SKU, &c.Name, &c.Barcode,
			&c.UOMID, &c.UOMCode, &c.ItemType, &c.DefaultSalesPrice,
			&c.AvailableQty, &c.HasBatch, &c.HasSerial,
		); err != nil {
			return nil, shared.Internal("Gagal membaca baris katalog POS.", err)
		}
		out = append(out, c)
	}
	return out, nil
}

// ListSales lists POS sales and returns accessible to the actor.
func (s *Service) ListSales(ctx context.Context, actor *auth.Actor, f SaleFilter) ([]POSSale, error) {
	if err := auth.Authorize(actor, "pos:view", f.BranchID); err != nil {
		return nil, err
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	where := "WHERE ps.branch_id = ANY($1)"
	args := []any{actor.BranchIDs}
	idx := 2
	if strings.TrimSpace(f.SessionID) != "" {
		where += fmt.Sprintf(" AND ps.session_id = $%d", idx)
		args = append(args, strings.TrimSpace(f.SessionID))
		idx++
	}
	if strings.TrimSpace(f.BranchID) != "" {
		where += fmt.Sprintf(" AND ps.branch_id = $%d", idx)
		args = append(args, strings.TrimSpace(f.BranchID))
		idx++
	}
	if strings.TrimSpace(f.Status) != "" {
		where += fmt.Sprintf(" AND ps.status = $%d", idx)
		args = append(args, strings.TrimSpace(f.Status))
		idx++
	}
	if strings.TrimSpace(f.Kind) != "" {
		where += fmt.Sprintf(" AND ps.kind = $%d", idx)
		args = append(args, strings.TrimSpace(f.Kind))
		idx++
	}
	if strings.TrimSpace(f.FromDate) != "" {
		where += fmt.Sprintf(" AND ps.doc_date >= $%d::date", idx)
		args = append(args, strings.TrimSpace(f.FromDate))
		idx++
	}
	if strings.TrimSpace(f.ToDate) != "" {
		where += fmt.Sprintf(" AND ps.doc_date <= $%d::date", idx)
		args = append(args, strings.TrimSpace(f.ToDate))
		idx++
	}
	args = append(args, f.Limit, f.Offset)

	query := fmt.Sprintf(`
		SELECT ps.id, ps.number, ps.session_id, ps.branch_id, b.name, ps.warehouse_id,
		       ps.customer_id, p.name, ps.kind, ps.original_sale_id,
		       ps.doc_date::text, ps.posting_date::text,
		       ps.subtotal::text, ps.discount_total::text, ps.tax_total::text,
		       ps.grand_total::text, ps.mdr_total::text, ps.change_amount::text, ps.cogs_total::text,
		       ps.journal_entry_id, ps.reversal_journal_id, ps.status, ps.version,
		       ps.void_reason, ps.voided_by, ps.voided_at, ps.notes,
		       ps.created_by, ps.posted_by, ps.posted_at, ps.created_at, ps.updated_at
		FROM pos_sale ps
		JOIN branch b ON b.id = ps.branch_id
		LEFT JOIN party p ON p.id = ps.customer_id
		%s
		ORDER BY ps.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar penjualan POS.", err)
	}
	defer rows.Close()

	out := []POSSale{}
	for rows.Next() {
		var sale POSSale
		if err := rows.Scan(
			&sale.ID, &sale.Number, &sale.SessionID, &sale.BranchID, &sale.BranchName, &sale.WarehouseID,
			&sale.CustomerID, &sale.CustomerName, &sale.Kind, &sale.OriginalSaleID,
			&sale.DocDate, &sale.PostingDate,
			&sale.Subtotal, &sale.DiscountTotal, &sale.TaxTotal,
			&sale.GrandTotal, &sale.MDRTotal, &sale.ChangeAmount, &sale.COGSTotal,
			&sale.JournalEntryID, &sale.ReversalJournalID, &sale.Status, &sale.Version,
			&sale.VoidReason, &sale.VoidedBy, &sale.VoidedAt, &sale.Notes,
			&sale.CreatedBy, &sale.PostedBy, &sale.PostedAt, &sale.CreatedAt, &sale.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal membaca baris penjualan POS.", err)
		}
		sale.IsReturn = sale.Kind == "return"
		out = append(out, sale)
	}
	return out, nil
}

// GetSale loads a single POS sale or return with its lines and payments.
func (s *Service) GetSale(ctx context.Context, actor *auth.Actor, id string) (*POSSale, error) {
	if err := auth.Authorize(actor, "pos:view", ""); err != nil {
		return nil, err
	}
	var sale POSSale
	err := s.pool.QueryRow(ctx, `
		SELECT ps.id, ps.number, ps.session_id, ps.branch_id, b.name, ps.warehouse_id,
		       ps.customer_id, p.name, ps.kind, ps.original_sale_id,
		       ps.doc_date::text, ps.posting_date::text,
		       ps.subtotal::text, ps.discount_total::text, ps.tax_total::text,
		       ps.grand_total::text, ps.mdr_total::text, ps.change_amount::text, ps.cogs_total::text,
		       ps.journal_entry_id, ps.reversal_journal_id, ps.status, ps.version,
		       ps.void_reason, ps.voided_by, ps.voided_at, ps.notes,
		       ps.created_by, ps.posted_by, ps.posted_at, ps.created_at, ps.updated_at
		FROM pos_sale ps
		JOIN branch b ON b.id = ps.branch_id
		LEFT JOIN party p ON p.id = ps.customer_id
		WHERE ps.id = $1
	`, id).Scan(
		&sale.ID, &sale.Number, &sale.SessionID, &sale.BranchID, &sale.BranchName, &sale.WarehouseID,
		&sale.CustomerID, &sale.CustomerName, &sale.Kind, &sale.OriginalSaleID,
		&sale.DocDate, &sale.PostingDate,
		&sale.Subtotal, &sale.DiscountTotal, &sale.TaxTotal,
		&sale.GrandTotal, &sale.MDRTotal, &sale.ChangeAmount, &sale.COGSTotal,
		&sale.JournalEntryID, &sale.ReversalJournalID, &sale.Status, &sale.Version,
		&sale.VoidReason, &sale.VoidedBy, &sale.VoidedAt, &sale.Notes,
		&sale.CreatedBy, &sale.PostedBy, &sale.PostedAt, &sale.CreatedAt, &sale.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Transaksi POS tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca transaksi POS.", err)
	}
	sale.IsReturn = sale.Kind == "return"
	if !actor.HasBranch(sale.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}

	lineRows, err := s.pool.Query(ctx, `
		SELECT l.id, l.sale_id, l.line_no, l.item_id, i.sku, i.name,
		       l.uom_id, u.code, l.qty::text, l.base_qty::text, l.unit_price::text,
		       l.discount_percent::text, l.discount_amount::text,
		       l.tax_code_id, l.tax_amount::text, l.line_total::text,
		       l.unit_cost::text, l.cogs_amount::text, l.batch_no, l.serial_no
		FROM pos_sale_line l
		JOIN item i ON i.id = l.item_id
		JOIN uom u ON u.id = l.uom_id
		WHERE l.sale_id = $1
		ORDER BY l.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris transaksi POS.", err)
	}
	defer lineRows.Close()
	sale.Lines = []POSSaleLine{}
	for lineRows.Next() {
		var l POSSaleLine
		if err := lineRows.Scan(
			&l.ID, &l.SaleID, &l.LineNo, &l.ItemID, &l.SKU, &l.ItemName,
			&l.UOMID, &l.UOMCode, &l.Qty, &l.BaseQty, &l.UnitPrice,
			&l.DiscountPercent, &l.DiscountAmount,
			&l.TaxCodeID, &l.TaxAmount, &l.LineTotal,
			&l.UnitCost, &l.COGSAmount, &l.BatchNo, &l.SerialNo,
		); err != nil {
			return nil, shared.Internal("Gagal membaca detail baris POS.", err)
		}
		sale.Lines = append(sale.Lines, l)
	}

	payRows, err := s.pool.Query(ctx, `
		SELECT id, sale_id, method, bank_account_id, amount::text, mdr_percent::text, mdr_amount::text, reference
		FROM pos_payment
		WHERE sale_id = $1
		ORDER BY id ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pembayaran POS.", err)
	}
	defer payRows.Close()
	sale.Payments = []POSPayment{}
	for payRows.Next() {
		var p POSPayment
		if err := payRows.Scan(&p.ID, &p.SaleID, &p.Method, &p.BankAccountID, &p.Amount, &p.MDRPercent, &p.MDRAmount, &p.Reference); err != nil {
			return nil, shared.Internal("Gagal membaca baris pembayaran POS.", err)
		}
		sale.Payments = append(sale.Payments, p)
	}
	return &sale, nil
}

// CreateSale creates a draft POS sale after validating session and discount caps (POS-02, POS-03).
func (s *Service) CreateSale(ctx context.Context, actor *auth.Actor, in CreateSaleInput, meta system.AuditMeta) (*POSSale, error) {
	return s.createSale(ctx, s.pool, actor, in, meta)
}

// beginner adalah pool atau transaksi luar (lihat Checkout).
type beginner interface {
	Begin(context.Context) (pgx.Tx, error)
}

func (s *Service) createSale(ctx context.Context, db beginner, actor *auth.Actor, in CreateSaleInput, meta system.AuditMeta) (*POSSale, error) {
	load := func(id string) (*POSSale, error) {
		if outer, ok := db.(pgx.Tx); ok {
			return s.getSaleTx(ctx, outer, id)
		}
		return s.GetSale(ctx, actor, id)
	}
	in.SessionID = strings.TrimSpace(in.SessionID)
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.WarehouseID = strings.TrimSpace(in.WarehouseID)
	if in.SessionID == "" || in.BranchID == "" || in.WarehouseID == "" {
		return nil, shared.BadRequest("Sesi kasir, cabang, dan gudang wajib diisi.")
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Minimal harus ada satu baris barang.")
	}
	if err := auth.Authorize(actor, "pos:create", in.BranchID); err != nil {
		return nil, err
	}
	if !actor.HasBranch(in.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	docDate := strings.TrimSpace(in.DocDate)
	if docDate == "" {
		docDate = todayUTC()
	}
	postingDate := strings.TrimSpace(in.PostingDate)
	if postingDate == "" {
		postingDate = docDate
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)
	if idemKey != "" {
		var existingID string
		if err := s.pool.QueryRow(ctx, `
			SELECT id FROM pos_sale WHERE session_id = $1 AND idempotency_key = $2 LIMIT 1
		`, in.SessionID, idemKey).Scan(&existingID); err == nil {
			return load(existingID)
		}
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Validate open session belonging to branch and warehouse (C-06).
	var sessBranch, sessWarehouse, sessStatus string
	err = tx.QueryRow(ctx, `
		SELECT branch_id, warehouse_id, status FROM pos_session WHERE id = $1 FOR SHARE
	`, in.SessionID).Scan(&sessBranch, &sessWarehouse, &sessStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Sesi kasir tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa sesi kasir.", err)
	}
	if sessBranch != in.BranchID {
		return nil, shared.BadRequest("Sesi kasir bukan milik cabang ini.")
	}
	if sessWarehouse != in.WarehouseID {
		return nil, shared.BadRequest("Gudang penjualan harus sama dengan gudang sesi kasir.")
	}
	var whBranch string
	var whActive bool
	if err := tx.QueryRow(ctx, `SELECT branch_id, active FROM warehouse WHERE id = $1`, in.WarehouseID).Scan(&whBranch, &whActive); err != nil {
		return nil, shared.BadRequest("Gudang tidak ditemukan.")
	}
	if !whActive || whBranch != sessBranch {
		return nil, shared.BadRequest("Gudang bukan milik cabang sesi atau tidak aktif.")
	}
	if sessStatus != "open" {
		return nil, shared.Conflict("Sesi kasir sudah ditutup.")
	}

	maxDisc, err := maxPOSDiscountPercentTx(ctx, tx, docDate)
	if err != nil {
		return nil, err
	}

	// Bila perusahaan menetapkan kode pajak kasir, itu yang berlaku untuk semua baris.
	var posTaxCode string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(pos_tax_code_id, '') FROM company WHERE id = 'default' AND is_pkp`).Scan(&posTaxCode); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal membaca pengaturan pajak kasir.", err)
	}

	subtotal := decimal.Zero
	discountTotal := decimal.Zero
	taxTotal := decimal.Zero
	grandTotal := decimal.Zero

	type prepLine struct {
		lineNo    int
		itemID    string
		uomID     string
		qty       decimal.Decimal
		baseQty   decimal.Decimal
		unitPrice decimal.Decimal
		discPct   decimal.Decimal
		discAmt   decimal.Decimal
		taxCodeID *string
		taxAmt    decimal.Decimal
		lineTotal decimal.Decimal
		batchNo   *string
		serialNo  *string
	}
	prepLines := make([]prepLine, 0, len(in.Lines))
	for i, l := range in.Lines {
		itemID := strings.TrimSpace(l.ItemID)
		uomID := strings.TrimSpace(l.UOMID)
		if itemID == "" {
			return nil, shared.BadRequest(fmt.Sprintf("Barang pada baris %d wajib diisi.", i+1))
		}
		qty, err := shared.ParseQty(l.Qty)
		if err != nil {
			return nil, err
		}
		if !qty.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Kuantitas pada baris %d harus lebih dari 0.", i+1))
		}
		if uomID == "" {
			if err := tx.QueryRow(ctx, `SELECT COALESCE(sales_uom_id, base_uom_id) FROM item WHERE id = $1`, itemID).Scan(&uomID); err != nil {
				return nil, shared.NotFound(fmt.Sprintf("Barang baris %d tidak ditemukan.", i+1))
			}
		}
		var isIntOnly bool
		if err := tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, uomID).Scan(&isIntOnly); err == nil {
			if isIntOnly && !qty.Equal(qty.Truncate(0)) {
				return nil, shared.BadRequest(fmt.Sprintf("Kuantitas baris %d harus bilangan bulat untuk satuan ini.", i+1))
			}
		}
		var defPriceStr string
		if err := tx.QueryRow(ctx, `SELECT COALESCE((`+generalPriceSQL("i.id", "$2", "$3::numeric", "$4::date")+`), i.default_sales_price)::text FROM item i WHERE i.id = $1`,
			itemID, uomID, qty.StringFixed(6), docDate).Scan(&defPriceStr); err != nil {
			return nil, shared.NotFound(fmt.Sprintf("Barang baris %d tidak ditemukan.", i+1))
		}
		listPrice, _ := decimal.NewFromString(defPriceStr)
		var price decimal.Decimal
		if strings.TrimSpace(l.UnitPrice) == "" {
			price = listPrice
		} else {
			price, err = shared.ParseQty(l.UnitPrice)
			if err != nil {
				return nil, err
			}
			// C-09: tolak perubahan harga dari daftar harga bila aktor tidak memiliki izin override harga.
			if listPrice.IsPositive() && !price.Equal(listPrice) {
				canOverride := actor.HasAnyPermission("pos:override_price", "sales:override_price", "admin_settings:create")
				if !canOverride {
					return nil, shared.Forbidden(fmt.Sprintf("Harga satuan baris %d berbeda dari harga daftar (%s) dan Anda tidak memiliki izin override harga.", i+1, shared.FormatMoney(listPrice)))
				}
			}
		}
		if price.IsNegative() {
			return nil, shared.BadRequest(fmt.Sprintf("Harga satuan baris %d tidak boleh negatif.", i+1))
		}
		factor, err := resolveUOMFactorTx(ctx, tx, itemID, uomID)
		if err != nil {
			return nil, err
		}
		baseQty := qty.Mul(factor).Round(6)
		gross := shared.RoundMoney(qty.Mul(price))

		discPct := decimal.Zero
		if strings.TrimSpace(l.DiscountPercent) != "" {
			discPct, err = decimal.NewFromString(strings.TrimSpace(l.DiscountPercent))
			if err != nil || discPct.IsNegative() || discPct.GreaterThan(decimal.NewFromInt(100)) {
				return nil, shared.BadRequest(fmt.Sprintf("Diskon persen baris %d tidak valid.", i+1))
			}
		}
		discAmt := decimal.Zero
		if strings.TrimSpace(l.DiscountAmount) != "" {
			discAmt, err = shared.ParseMoney(l.DiscountAmount)
			if err != nil {
				return nil, err
			}
			if discAmt.IsNegative() {
				return nil, shared.BadRequest(fmt.Sprintf("Diskon nominal baris %d tidak boleh negatif.", i+1))
			}
		} else if discPct.IsPositive() {
			discAmt = shared.RoundMoney(gross.Mul(discPct).DivRound(decimal.NewFromInt(100), 6))
		}
		if discAmt.GreaterThan(gross) {
			return nil, shared.BadRequest(fmt.Sprintf("Diskon baris %d melebihi nilai bruto.", i+1))
		}
		if maxDisc != nil && gross.IsPositive() {
			effPct := discAmt.Mul(decimal.NewFromInt(100)).DivRound(gross, 4)
			if effPct.GreaterThan(*maxDisc) {
				return nil, shared.Forbidden(fmt.Sprintf("Diskon baris %d (%s%%) melebihi batas maksimum (%s%%).", i+1, effPct.StringFixed(2), maxDisc.StringFixed(2)))
			}
		}

		net := gross.Sub(discAmt)
		var taxInfo *taxRateInfo
		taxCodePtr := nullIfEmpty(l.TaxCodeID)
		if posTaxCode != "" {
			taxCodePtr = &posTaxCode
		}
		if taxCodePtr != nil {
			taxInfo, err = resolveTaxRateTx(ctx, tx, *taxCodePtr, docDate)
			if err != nil {
				return nil, err
			}
		}
		taxAmt, lineTotal := computeLineTax(net, taxInfo)

		subtotal = subtotal.Add(gross)
		discountTotal = discountTotal.Add(discAmt)
		taxTotal = taxTotal.Add(taxAmt)
		grandTotal = grandTotal.Add(lineTotal)

		prepLines = append(prepLines, prepLine{
			lineNo:    i + 1,
			itemID:    itemID,
			uomID:     uomID,
			qty:       qty,
			baseQty:   baseQty,
			unitPrice: price,
			discPct:   discPct,
			discAmt:   discAmt,
			taxCodeID: taxCodePtr,
			taxAmt:    taxAmt,
			lineTotal: lineTotal,
			batchNo:   nullIfEmpty(l.BatchNo),
			serialNo:  nullIfEmpty(l.SerialNo),
		})
	}

	// Validate optional payments.
	mdrTotal := decimal.Zero
	type prepPay struct {
		method        string
		bankAccountID *string
		amount        decimal.Decimal
		mdrPercent    decimal.Decimal
		mdrAmount     decimal.Decimal
		reference     *string
	}
	prepPays := make([]prepPay, 0, len(in.Payments))
	for i, p := range in.Payments {
		method := strings.ToLower(strings.TrimSpace(p.Method))
		if method != "cash" && method != "transfer" && method != "qris" && method != "edc" {
			return nil, shared.BadRequest(fmt.Sprintf("Metode pembayaran #%d tidak valid: %s.", i+1, p.Method))
		}
		amt, err := shared.ParseMoney(p.Amount)
		if err != nil {
			return nil, err
		}
		if !amt.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Nominal pembayaran #%d harus lebih dari 0.", i+1))
		}
		mdrPct := decimal.Zero
		if strings.TrimSpace(p.MDRPercent) != "" {
			mdrPct, err = decimal.NewFromString(strings.TrimSpace(p.MDRPercent))
			if err != nil || mdrPct.IsNegative() {
				return nil, shared.BadRequest(fmt.Sprintf("MDR persen pembayaran #%d tidak valid.", i+1))
			}
		}
		mdrAmt := decimal.Zero
		if strings.TrimSpace(p.MDRAmount) != "" {
			mdrAmt, err = shared.ParseMoney(p.MDRAmount)
			if err != nil {
				return nil, err
			}
		} else if mdrPct.IsPositive() {
			mdrAmt = shared.RoundMoney(amt.Mul(mdrPct).DivRound(decimal.NewFromInt(100), 6))
		}
		if mdrAmt.IsNegative() || mdrAmt.GreaterThanOrEqual(amt) {
			return nil, shared.BadRequest(fmt.Sprintf("Biaya MDR pembayaran #%d tidak valid.", i+1))
		}
		mdrTotal = mdrTotal.Add(mdrAmt)
		prepPays = append(prepPays, prepPay{
			method:        method,
			bankAccountID: nullIfEmpty(p.BankAccountID),
			amount:        amt,
			mdrPercent:    mdrPct,
			mdrAmount:     mdrAmt,
			reference:     nullIfEmpty(p.Reference),
		})
	}

	if in.dryRun {
		return &POSSale{
			Subtotal: shared.FormatMoney(subtotal), DiscountTotal: shared.FormatMoney(discountTotal),
			TaxTotal: shared.FormatMoney(taxTotal), GrandTotal: shared.FormatMoney(grandTotal),
		}, nil
	}

	saleID := shared.NewID("pos")
	_, err = tx.Exec(ctx, `
		INSERT INTO pos_sale (
			id, session_id, branch_id, warehouse_id, customer_id, kind,
			doc_date, posting_date,
			subtotal, discount_total, tax_total, grand_total, mdr_total,
			status, version, notes, idempotency_key, created_by
		) VALUES (
			$1, $2, $3, $4, $5, 'sale',
			$6::date, $7::date,
			$8::numeric, $9::numeric, $10::numeric, $11::numeric, $12::numeric,
			'draft', 1, $13, $14, $15
		)
	`, saleID, in.SessionID, in.BranchID, in.WarehouseID, nullIfEmpty(in.CustomerID),
		docDate, postingDate,
		shared.FormatMoney(subtotal), shared.FormatMoney(discountTotal), shared.FormatMoney(taxTotal),
		shared.FormatMoney(grandTotal), shared.FormatMoney(mdrTotal),
		nullIfEmpty(in.Notes), nullIfEmpty(idemKey), actor.ID,
	)
	if err != nil {
		if idemKey != "" {
			var pgErr interface{ SQLState() string }
			if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
				_ = tx.Rollback(ctx)
				var existingID string
				if qerr := s.pool.QueryRow(ctx, `SELECT id FROM pos_sale WHERE session_id = $1 AND idempotency_key = $2 LIMIT 1`, in.SessionID, idemKey).Scan(&existingID); qerr == nil {
					return load(existingID)
				}
			}
		}
		return nil, shared.Internal("Gagal membuat transaksi POS.", err)
	}

	for _, l := range prepLines {
		lid := shared.NewID("posl")
		_, err = tx.Exec(ctx, `
			INSERT INTO pos_sale_line (
				id, sale_id, line_no, item_id, uom_id, qty, base_qty, unit_price,
				discount_percent, discount_amount, tax_code_id, tax_amount, line_total,
				batch_no, serial_no
			) VALUES (
				$1, $2, $3, $4, $5, $6::numeric, $7::numeric, $8::numeric,
				$9::numeric, $10::numeric, $11, $12::numeric, $13::numeric,
				$14, $15
			)
		`, lid, saleID, l.lineNo, l.itemID, l.uomID, shared.FormatQty(l.qty), shared.FormatQty(l.baseQty), l.unitPrice.StringFixed(6),
			l.discPct.StringFixed(4), shared.FormatMoney(l.discAmt), l.taxCodeID, shared.FormatMoney(l.taxAmt), shared.FormatMoney(l.lineTotal),
			l.batchNo, l.serialNo,
		)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris transaksi POS.", err)
		}
	}

	for _, p := range prepPays {
		pid := shared.NewID("posp")
		_, err = tx.Exec(ctx, `
			INSERT INTO pos_payment (id, sale_id, method, bank_account_id, amount, mdr_percent, mdr_amount, reference)
			VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7::numeric, $8)
		`, pid, saleID, p.method, p.bankAccountID, shared.FormatMoney(p.amount), p.mdrPercent.StringFixed(4), shared.FormatMoney(p.mdrAmount), p.reference)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan pembayaran POS.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "pos_sale_create", "pos_sale", &saleID, &in.BranchID, nil, map[string]any{
		"sessionId":  in.SessionID,
		"grandTotal": shared.FormatMoney(grandTotal),
		"lineCount":  len(prepLines),
	}, "Buat transaksi POS (draft)", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit transaksi POS.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi POS.", err)
	}
	return load(saleID)
}

// PostSale atomically and idempotently posts a draft POS sale:
// - deducts stock via inventory.ApplyStockMovementTx (capturing COGS)
// - posts balanced journal entry (Cash/Bank + MDR + COGS / Revenue + Tax + Inventory)
// - updates session expected_cash for net cash payments (POS-04).
func (s *Service) PostSale(ctx context.Context, actor *auth.Actor, saleID string, version int, idempotencyKey string, meta system.AuditMeta) (*POSSale, error) {
	return s.postSale(ctx, s.pool, actor, saleID, version, idempotencyKey, meta)
}

func (s *Service) postSale(ctx context.Context, db beginner, actor *auth.Actor, saleID string, version int, idempotencyKey string, meta system.AuditMeta) (*POSSale, error) {
	if err := auth.Authorize(actor, "pos:post", ""); err != nil {
		return nil, err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	reqHash := hashRequest("pos_sale_post", saleID, fmt.Sprintf("%d", version))
	if rec, err := s.checkIdempotencyTx(ctx, tx, idempotencyKey, "pos_sale_post", reqHash); err != nil {
		return nil, err
	} else if rec != nil && len(rec.ResponseBody) > 0 {
		var cached POSSale
		if err := json.Unmarshal(rec.ResponseBody, &cached); err == nil {
			return &cached, nil
		}
	}

	var sessionID, branchID, warehouseID, kind, docDate, postingDate, status string
	var customerID *string
	var curVersion int
	err = tx.QueryRow(ctx, `
		SELECT session_id, branch_id, warehouse_id, customer_id, kind,
		       doc_date::text, posting_date::text, status, version
		FROM pos_sale
		WHERE id = $1
		FOR UPDATE
	`, saleID).Scan(&sessionID, &branchID, &warehouseID, &customerID, &kind, &docDate, &postingDate, &status, &curVersion)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Transaksi POS tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci transaksi POS.", err)
	}
	if !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if kind != "sale" {
		return nil, shared.BadRequest("Hanya transaksi penjualan yang dapat diposting lewat endpoint ini.")
	}
	if status != "draft" {
		return nil, shared.Conflict("Transaksi POS sudah berstatus " + status + ".")
	}
	if version > 0 && version != curVersion {
		return nil, shared.Conflict("Versi transaksi POS berubah, silakan muat ulang.")
	}

	// Lock session and ensure open.
	var cashAccountID, sessStatus, expectedCashStr string
	err = tx.QueryRow(ctx, `
		SELECT cash_account_id, status, expected_cash::text
		FROM pos_session
		WHERE id = $1
		FOR UPDATE
	`, sessionID).Scan(&cashAccountID, &sessStatus, &expectedCashStr)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci sesi kasir.", err)
	}
	if sessStatus != "open" {
		return nil, shared.Conflict("Sesi kasir sudah ditutup.")
	}

	if _, err := s.requireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	// Load lines.
	type saleLine struct {
		id        string
		itemID    string
		itemType  string
		baseQty   decimal.Decimal
		qty       decimal.Decimal
		unitPrice decimal.Decimal
		discPct   decimal.Decimal
		discAmt   decimal.Decimal
		taxCodeID *string
		batchNo   *string
		serialNo  *string
		taxAmt    decimal.Decimal
		lineTotal decimal.Decimal
		netRev    decimal.Decimal
		unitCost  decimal.Decimal
		cogsAmt   decimal.Decimal
	}
	lineRows, err := tx.Query(ctx, `
		SELECT l.id, l.item_id, i.item_type, l.qty::text, l.base_qty::text,
		       l.unit_price::text, l.discount_percent::text, l.discount_amount::text, l.tax_code_id, l.batch_no, l.serial_no
		FROM pos_sale_line l
		JOIN item i ON i.id = l.item_id
		WHERE l.sale_id = $1
		ORDER BY l.line_no ASC
	`, saleID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris transaksi POS.", err)
	}
	var lines []saleLine
	for lineRows.Next() {
		var l saleLine
		var qtyStr, bqStr, upStr, dpStr, daStr string
		if err := lineRows.Scan(&l.id, &l.itemID, &l.itemType, &qtyStr, &bqStr, &upStr, &dpStr, &daStr, &l.taxCodeID, &l.batchNo, &l.serialNo); err != nil {
			lineRows.Close()
			return nil, shared.Internal("Gagal membaca baris POS.", err)
		}
		l.qty, _ = decimal.NewFromString(qtyStr)
		l.baseQty, _ = decimal.NewFromString(bqStr)
		l.unitPrice, _ = decimal.NewFromString(upStr)
		l.discPct, _ = decimal.NewFromString(dpStr)
		l.discAmt, _ = decimal.NewFromString(daStr)
		lines = append(lines, l)
	}
	lineRows.Close()
	if len(lines) == 0 {
		return nil, shared.BadRequest("Transaksi POS tidak memiliki baris barang.")
	}

	// Recompute totals authoritatively.
	subtotal := decimal.Zero
	discountTotal := decimal.Zero
	taxTotal := decimal.Zero
	grandTotal := decimal.Zero
	taxByAccount := map[string]decimal.Decimal{}

	for i := range lines {
		l := &lines[i]
		if !l.qty.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Kuantitas pada baris %d harus lebih dari 0.", i+1))
		}
		if l.unitPrice.IsNegative() {
			return nil, shared.BadRequest(fmt.Sprintf("Harga satuan baris %d tidak boleh negatif.", i+1))
		}
		if l.discPct.IsNegative() || l.discPct.GreaterThan(decimal.NewFromInt(100)) {
			return nil, shared.BadRequest(fmt.Sprintf("Diskon persen baris %d harus antara 0 dan 100.", i+1))
		}
		if l.discAmt.IsNegative() {
			return nil, shared.BadRequest(fmt.Sprintf("Diskon nominal baris %d tidak boleh negatif.", i+1))
		}
		gross := shared.RoundMoney(l.qty.Mul(l.unitPrice))
		if l.discAmt.GreaterThan(gross) {
			return nil, shared.BadRequest(fmt.Sprintf("Diskon baris %d melebihi nilai bruto.", i+1))
		}
		net := gross.Sub(l.discAmt)
		var taxInfo *taxRateInfo
		if l.taxCodeID != nil && *l.taxCodeID != "" {
			taxInfo, err = resolveTaxRateTx(ctx, tx, *l.taxCodeID, docDate)
			if err != nil {
				return nil, err
			}
		}
		taxAmt, lineTotal := computeLineTax(net, taxInfo)
		l.taxAmt = taxAmt
		l.lineTotal = lineTotal
		l.netRev = lineTotal.Sub(taxAmt)

		subtotal = subtotal.Add(gross)
		discountTotal = discountTotal.Add(l.discAmt)
		taxTotal = taxTotal.Add(taxAmt)
		grandTotal = grandTotal.Add(lineTotal)

		if taxAmt.IsPositive() && l.taxCodeID != nil {
			tAcct, err := resolveTaxAccountTx(ctx, tx, *l.taxCodeID)
			if err != nil {
				return nil, err
			}
			taxByAccount[tAcct] = taxByAccount[tAcct].Add(taxAmt)
		}
	}

	// Load payments.
	type payRow struct {
		id            string
		method        string
		bankAccountID *string
		amount        decimal.Decimal
		mdrPercent    decimal.Decimal
		mdrAmount     decimal.Decimal
	}
	payRows, err := tx.Query(ctx, `
		SELECT id, method, bank_account_id, amount::text, mdr_percent::text, mdr_amount::text
		FROM pos_payment
		WHERE sale_id = $1
		ORDER BY id ASC
	`, saleID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pembayaran POS.", err)
	}
	var pays []payRow
	for payRows.Next() {
		var p payRow
		var amtStr, mpStr, maStr string
		if err := payRows.Scan(&p.id, &p.method, &p.bankAccountID, &amtStr, &mpStr, &maStr); err != nil {
			payRows.Close()
			return nil, shared.Internal("Gagal membaca baris pembayaran POS.", err)
		}
		p.amount, _ = decimal.NewFromString(amtStr)
		p.mdrPercent, _ = decimal.NewFromString(mpStr)
		p.mdrAmount, _ = decimal.NewFromString(maStr)
		pays = append(pays, p)
	}
	payRows.Close()
	if len(pays) == 0 {
		return nil, shared.BadRequest("Pembayaran wajib diisi sebelum posting.")
	}

	totalPaid := decimal.Zero
	cashPaid := decimal.Zero
	nonCashPaid := decimal.Zero
	mdrTotal := decimal.Zero
	for i := range pays {
		p := &pays[i]
		totalPaid = totalPaid.Add(p.amount)
		if p.method == "cash" {
			cashPaid = cashPaid.Add(p.amount)
		} else {
			nonCashPaid = nonCashPaid.Add(p.amount)
		}
		if p.mdrAmount.IsZero() && p.mdrPercent.IsPositive() {
			p.mdrAmount = shared.RoundMoney(p.amount.Mul(p.mdrPercent).DivRound(decimal.NewFromInt(100), 6))
		}
		mdrTotal = mdrTotal.Add(p.mdrAmount)
	}
	if totalPaid.LessThan(grandTotal) {
		return nil, shared.BadRequest(fmt.Sprintf("Pembayaran kurang: total tagihan %s, dibayar %s.", shared.FormatMoney(grandTotal), shared.FormatMoney(totalPaid)))
	}
	if nonCashPaid.GreaterThan(grandTotal) {
		return nil, shared.BadRequest("Pembayaran non-tunai tidak boleh melebihi total tagihan.")
	}
	changeAmount := shared.RoundMoney(totalPaid.Sub(grandTotal))
	netCashAdded := shared.RoundMoney(cashPaid.Sub(changeAmount))

	// Post stock movements & collect COGS.
	postingAt, err := shared.ResolvePostingAt(postingDate, shared.LookupTimezoneTx(ctx, tx))
	if err != nil {
		return nil, err
	}
	cogsTotal := decimal.Zero
	stockByAccount := map[string]decimal.Decimal{}
	stockAcctID, _ := inventory.ResolveStockAccountTx(ctx, tx, warehouseID)

	for i := range lines {
		l := &lines[i]
		if l.itemType != "stock" {
			continue
		}
		if stockAcctID == "" {
			var resolveErr error
			stockAcctID, resolveErr = inventory.ResolveStockAccountTx(ctx, tx, warehouseID)
			if resolveErr != nil {
				return nil, resolveErr
			}
		}
		var allocs []inventory.StockAllocation
		if l.batchNo != nil || l.serialNo != nil {
			allocs = append(allocs, inventory.StockAllocation{
				BatchNo:  l.batchNo,
				SerialNo: l.serialNo,
				BaseQty:  l.baseQty,
			})
		} else {
			// C-03: auto-alokasi FEFO untuk barang ber-batch bila kasir tidak memilih batch.
			var hasBatch, hasSerial bool
			if err := tx.QueryRow(ctx, `SELECT has_batch, has_serial FROM item WHERE id = $1`, l.itemID).Scan(&hasBatch, &hasSerial); err != nil {
				return nil, shared.Internal("Gagal membaca pengaturan pelacakan barang.", err)
			}
			if hasBatch && !hasSerial {
				rem := l.baseQty
				bRows, err := tx.Query(ctx, `
					SELECT b.batch_no, sbb.qty::text
					FROM stock_batch_balance sbb
					JOIN batch b ON b.id = sbb.batch_id
					WHERE sbb.item_id = $1 AND sbb.warehouse_id = $2
					  AND sbb.qty > 0
					  AND (b.expiry_date IS NULL OR b.expiry_date >= $3::date)
					  AND b.quality_status = 'tersedia' AND b.active = true
					ORDER BY b.expiry_date ASC NULLS LAST, b.created_at ASC, b.id ASC
					FOR UPDATE OF sbb
				`, l.itemID, warehouseID, postingDate)
				if err != nil {
					return nil, shared.Internal("Gagal memilih batch FEFO untuk penjualan POS.", err)
				}
				for bRows.Next() && rem.IsPositive() {
					var bn, qStr string
					if err := bRows.Scan(&bn, &qStr); err != nil {
						bRows.Close()
						return nil, shared.Internal("Gagal membaca saldo batch.", err)
					}
					avail, _ := decimal.NewFromString(qStr)
					if !avail.IsPositive() {
						continue
					}
					take := rem
					if avail.LessThan(take) {
						take = avail
					}
					bnCopy := bn
					allocs = append(allocs, inventory.StockAllocation{
						BatchNo: &bnCopy,
						BaseQty: take,
					})
					rem = rem.Sub(take)
				}
				bRows.Close()
				if rem.IsPositive() {
					return nil, shared.Conflict("Stok batch layak jual tidak mencukupi untuk transaksi POS.")
				}
				if len(allocs) == 1 && allocs[0].BatchNo != nil {
					l.batchNo = allocs[0].BatchNo
					_, _ = tx.Exec(ctx, `UPDATE pos_sale_line SET batch_no = $2 WHERE id = $1`, l.id, *allocs[0].BatchNo)
				}
			}
		}
		res, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:       l.itemID,
			WarehouseID:  warehouseID,
			BranchID:     branchID,
			PostingAt:    postingAt,
			PostingDate:  postingDate,
			SourceType:   "pos_sale",
			SourceID:     saleID,
			SourceLineID: l.id,
			QtyDelta:     l.baseQty.Neg(),
			BlockExpired: true,
			CustomerID:   customerID,
			Allocations:  allocs,
		})
		if err != nil {
			return nil, err
		}
		cogsAmt := res.ValueDelta.Abs()
		l.unitCost = res.UnitCost
		l.cogsAmt = cogsAmt
		cogsTotal = cogsTotal.Add(cogsAmt)
		if cogsAmt.IsPositive() {
			stockByAccount[stockAcctID] = stockByAccount[stockAcctID].Add(cogsAmt)
		}
	}

	// Build balanced journal entry.
	revAcctID, err := resolveSalesRevenueAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	var jLines []accounting.JournalLineInput

	if netCashAdded.IsPositive() {
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: cashAccountID,
			BranchID:  branchID,
			Debit:     netCashAdded,
			Credit:    decimal.Zero,
			Memo:      "Penerimaan tunai POS",
		})
	}
	var mdrAcctID string
	for _, p := range pays {
		if p.method == "cash" {
			continue
		}
		bankGL, err := resolveBankGLAccountTx(ctx, tx, p.bankAccountID, branchID)
		if err != nil {
			return nil, err
		}
		netBank := shared.RoundMoney(p.amount.Sub(p.mdrAmount))
		if netBank.IsPositive() {
			jLines = append(jLines, accounting.JournalLineInput{
				AccountID: bankGL,
				BranchID:  branchID,
				Debit:     netBank,
				Credit:    decimal.Zero,
				Memo:      "Penerimaan POS " + strings.ToUpper(p.method),
			})
		}
		if p.mdrAmount.IsPositive() {
			if mdrAcctID == "" {
				mdrAcctID, err = resolveMDRExpenseAccountTx(ctx, tx)
				if err != nil {
					return nil, err
				}
			}
			jLines = append(jLines, accounting.JournalLineInput{
				AccountID: mdrAcctID,
				BranchID:  branchID,
				Debit:     p.mdrAmount,
				Credit:    decimal.Zero,
				Memo:      "Biaya MDR POS " + strings.ToUpper(p.method),
			})
		}
	}

	netRevenue := shared.RoundMoney(grandTotal.Sub(taxTotal))
	if netRevenue.IsPositive() {
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: revAcctID,
			BranchID:  branchID,
			Debit:     decimal.Zero,
			Credit:    netRevenue,
			Memo:      "Pendapatan penjualan POS",
		})
	}
	for tAcct, tAmt := range taxByAccount {
		if tAmt.IsPositive() {
			jLines = append(jLines, accounting.JournalLineInput{
				AccountID: tAcct,
				BranchID:  branchID,
				Debit:     decimal.Zero,
				Credit:    shared.RoundMoney(tAmt),
				Memo:      "Pajak keluaran POS",
			})
		}
	}

	if cogsTotal.IsPositive() {
		cogsAcctID, err := resolveCOGSAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: cogsAcctID,
			BranchID:  branchID,
			Debit:     shared.RoundMoney(cogsTotal),
			Credit:    decimal.Zero,
			Memo:      "HPP penjualan POS",
		})
		for sAcct, sAmt := range stockByAccount {
			if sAmt.IsPositive() {
				jLines = append(jLines, accounting.JournalLineInput{
					AccountID: sAcct,
					BranchID:  branchID,
					Debit:     decimal.Zero,
					Credit:    shared.RoundMoney(sAmt),
					Memo:      "Persediaan keluar POS",
				})
			}
		}
	}

	num, err := s.nextDocNumberTx(ctx, tx, "POS", branchID, postingDate, "STR")
	if err != nil {
		return nil, err
	}
	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       "JE",
		DefaultPrefix: "JE",
		BranchID:      branchID,
		PostingDate:   postingDate,
		SourceType:    "pos_sale",
		SourceID:      saleID,
		Purpose:       "post",
		Memo:          "Penjualan POS " + num,
		Lines:         jLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	// Update lines & payments with computed amounts.
	for _, l := range lines {
		if _, err := tx.Exec(ctx, `
			UPDATE pos_sale_line
			SET tax_amount = $2::numeric, line_total = $3::numeric, unit_cost = $4::numeric, cogs_amount = $5::numeric
			WHERE id = $1
		`, l.id, shared.FormatMoney(l.taxAmt), shared.FormatMoney(l.lineTotal), l.unitCost.StringFixed(6), shared.FormatMoney(l.cogsAmt)); err != nil {
			return nil, shared.Internal("Gagal memperbarui baris penjualan POS.", err)
		}
	}
	for _, p := range pays {
		if _, err := tx.Exec(ctx, `
			UPDATE pos_payment SET mdr_amount = $2::numeric WHERE id = $1
		`, p.id, shared.FormatMoney(p.mdrAmount)); err != nil {
			return nil, shared.Internal("Gagal memperbarui biaya MDR pembayaran POS.", err)
		}
	}

	// Update pos_sale header.
	if _, err := tx.Exec(ctx, `
		UPDATE pos_sale
		SET number = $2,
		    subtotal = $3::numeric,
		    discount_total = $4::numeric,
		    tax_total = $5::numeric,
		    grand_total = $6::numeric,
		    mdr_total = $7::numeric,
		    change_amount = $8::numeric,
		    cogs_total = $9::numeric,
		    journal_entry_id = $10,
		    status = 'posted',
		    posted_by = $11,
		    posted_at = now(),
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, saleID, num, shared.FormatMoney(subtotal), shared.FormatMoney(discountTotal), shared.FormatMoney(taxTotal),
		shared.FormatMoney(grandTotal), shared.FormatMoney(mdrTotal), shared.FormatMoney(changeAmount), shared.FormatMoney(cogsTotal),
		jeID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memposting transaksi POS.", err)
	}

	// Update session expected_cash.
	if netCashAdded.IsPositive() {
		expectedCash, _ := decimal.NewFromString(expectedCashStr)
		if _, err := tx.Exec(ctx, `
			UPDATE pos_session SET expected_cash = $2::numeric, version = version + 1 WHERE id = $1
		`, sessionID, shared.FormatMoney(expectedCash.Add(netCashAdded))); err != nil {
			return nil, shared.Internal("Gagal memperbarui saldo kas sesi.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "pos_sale_post", "pos_sale", &saleID, &branchID, nil, map[string]any{
		"number":         num,
		"grandTotal":     shared.FormatMoney(grandTotal),
		"cogsTotal":      shared.FormatMoney(cogsTotal),
		"mdrTotal":       shared.FormatMoney(mdrTotal),
		"journalEntryId": jeID,
	}, "Posting penjualan POS", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit posting POS.", err)
	}

	// Commit transaction first, then read full sale? Save idempotency inside tx using a quick snapshot first.
	result, err := s.getSaleTx(ctx, tx, saleID)
	if err != nil {
		return nil, err
	}
	if err := s.saveIdempotencyTx(ctx, tx, idempotencyKey, "pos_sale_post", actor.ID, reqHash, 200, result); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan posting transaksi POS.", err)
	}
	return result, nil
}

func (s *Service) getSaleTx(ctx context.Context, tx pgx.Tx, id string) (*POSSale, error) {
	var sale POSSale
	err := tx.QueryRow(ctx, `
		SELECT ps.id, ps.number, ps.session_id, ps.branch_id, b.name, ps.warehouse_id,
		       ps.customer_id, p.name, ps.kind, ps.original_sale_id,
		       ps.doc_date::text, ps.posting_date::text,
		       ps.subtotal::text, ps.discount_total::text, ps.tax_total::text,
		       ps.grand_total::text, ps.mdr_total::text, ps.change_amount::text, ps.cogs_total::text,
		       ps.journal_entry_id, ps.reversal_journal_id, ps.status, ps.version,
		       ps.void_reason, ps.voided_by, ps.voided_at, ps.notes,
		       ps.created_by, ps.posted_by, ps.posted_at, ps.created_at, ps.updated_at
		FROM pos_sale ps
		JOIN branch b ON b.id = ps.branch_id
		LEFT JOIN party p ON p.id = ps.customer_id
		WHERE ps.id = $1
	`, id).Scan(
		&sale.ID, &sale.Number, &sale.SessionID, &sale.BranchID, &sale.BranchName, &sale.WarehouseID,
		&sale.CustomerID, &sale.CustomerName, &sale.Kind, &sale.OriginalSaleID,
		&sale.DocDate, &sale.PostingDate,
		&sale.Subtotal, &sale.DiscountTotal, &sale.TaxTotal,
		&sale.GrandTotal, &sale.MDRTotal, &sale.ChangeAmount, &sale.COGSTotal,
		&sale.JournalEntryID, &sale.ReversalJournalID, &sale.Status, &sale.Version,
		&sale.VoidReason, &sale.VoidedBy, &sale.VoidedAt, &sale.Notes,
		&sale.CreatedBy, &sale.PostedBy, &sale.PostedAt, &sale.CreatedAt, &sale.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal membaca hasil transaksi POS.", err)
	}
	sale.IsReturn = sale.Kind == "return"
	lineRows, err := tx.Query(ctx, `
		SELECT l.id, l.sale_id, l.line_no, l.item_id, i.sku, i.name,
		       l.uom_id, u.code, l.qty::text, l.base_qty::text, l.unit_price::text,
		       l.discount_percent::text, l.discount_amount::text,
		       l.tax_code_id, l.tax_amount::text, l.line_total::text,
		       l.unit_cost::text, l.cogs_amount::text, l.batch_no, l.serial_no
		FROM pos_sale_line l
		JOIN item i ON i.id = l.item_id
		JOIN uom u ON u.id = l.uom_id
		WHERE l.sale_id = $1
		ORDER BY l.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris transaksi POS.", err)
	}
	defer lineRows.Close()
	sale.Lines = []POSSaleLine{}
	for lineRows.Next() {
		var l POSSaleLine
		if err := lineRows.Scan(
			&l.ID, &l.SaleID, &l.LineNo, &l.ItemID, &l.SKU, &l.ItemName,
			&l.UOMID, &l.UOMCode, &l.Qty, &l.BaseQty, &l.UnitPrice,
			&l.DiscountPercent, &l.DiscountAmount,
			&l.TaxCodeID, &l.TaxAmount, &l.LineTotal,
			&l.UnitCost, &l.COGSAmount, &l.BatchNo, &l.SerialNo,
		); err != nil {
			return nil, shared.Internal("Gagal membaca baris transaksi POS.", err)
		}
		sale.Lines = append(sale.Lines, l)
	}
	payRows, err := tx.Query(ctx, `
		SELECT id, sale_id, method, bank_account_id, amount::text, mdr_percent::text, mdr_amount::text, reference
		FROM pos_payment
		WHERE sale_id = $1
		ORDER BY id ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pembayaran POS.", err)
	}
	defer payRows.Close()
	sale.Payments = []POSPayment{}
	for payRows.Next() {
		var p POSPayment
		if err := payRows.Scan(&p.ID, &p.SaleID, &p.Method, &p.BankAccountID, &p.Amount, &p.MDRPercent, &p.MDRAmount, &p.Reference); err != nil {
			return nil, shared.Internal("Gagal membaca pembayaran POS.", err)
		}
		sale.Payments = append(sale.Payments, p)
	}
	return &sale, nil
}

var (
	receiptKindLabels   = map[string]string{"sale": "Penjualan", "return": "Retur"}
	receiptStatusLabels = map[string]string{"draft": "Draft", "posted": "Selesai", "voided": "Dibatalkan", "cancelled": "Dibatalkan"}
	receiptMethodLabels = map[string]string{"cash": "Tunai", "transfer": "Transfer", "qris": "QRIS", "edc": "EDC / Kartu"}
)

func label(labels map[string]string, key string) string {
	if v, ok := labels[key]; ok {
		return v
	}
	return key
}

// formatReceiptNumber mengubah angka desimal dari database ke gaya Indonesia (12.000 atau 12.000,50)
// tanpa konversi float.
func formatReceiptNumber(value string, minDecimals int) string {
	units, frac, _ := strings.Cut(value, ".")
	sign := ""
	if rest, neg := strings.CutPrefix(units, "-"); neg {
		sign, units = "-", rest
	}
	for i := len(units) - 3; i > 0; i -= 3 {
		units = units[:i] + "." + units[i:]
	}
	frac = strings.TrimRight(frac, "0")
	for frac != "" && len(frac) < minDecimals {
		frac += "0"
	}
	if frac != "" {
		units += "," + frac
	}
	return sign + units
}

// PrintReceiptHTML generates an XSS-safe thermal receipt HTML (58mm or 80mm) (POS-05).
func (s *Service) PrintReceiptHTML(ctx context.Context, actor *auth.Actor, saleID string, width string) (string, error) {
	sale, err := s.GetSale(ctx, actor, saleID)
	if err != nil {
		return "", err
	}
	w := "80mm"
	if strings.TrimSpace(width) == "58mm" || strings.TrimSpace(width) == "58" {
		w = "58mm"
	}
	var branchAddr, branchPhone *string
	if err := s.pool.QueryRow(ctx, `SELECT address, phone FROM branch WHERE id = $1`, sale.BranchID).Scan(&branchAddr, &branchPhone); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", shared.Internal("Gagal membaca informasi cabang untuk struk.", err)
	}

	esc := html.EscapeString
	num := "-"
	if sale.Number != nil && *sale.Number != "" {
		num = *sale.Number
	}
	cust := "Walk-in"
	if sale.CustomerName != nil && *sale.CustomerName != "" {
		cust = *sale.CustomerName
	}

	var buf bytes.Buffer
	buf.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>Struk ` + esc(num) + `</title>`)
	buf.WriteString(`<style>body{font-family:monospace;font-size:11px;width:` + w + `;margin:0 auto;padding:6px;color:#111}`)
	buf.WriteString(`.c{text-align:center}.r{text-align:right}.hr{border-top:1px dashed #333;margin:6px 0}table{width:100%;border-collapse:collapse}td{padding:1px 0;vertical-align:top}</style></head><body>`)
	buf.WriteString(`<div class="c"><strong>` + esc(sale.BranchName) + `</strong><br>`)
	if branchAddr != nil && *branchAddr != "" {
		buf.WriteString(esc(*branchAddr) + `<br>`)
	}
	if branchPhone != nil && *branchPhone != "" {
		buf.WriteString(`Telp: ` + esc(*branchPhone) + `<br>`)
	}
	buf.WriteString(`</div><div class="hr"></div>`)
	buf.WriteString(`No: ` + esc(num) + `<br>`)
	buf.WriteString(`Tgl: ` + esc(printtpl.Date(sale.DocDate)) + `<br>`)
	buf.WriteString(`Jenis: ` + esc(label(receiptKindLabels, sale.Kind)) + ` (` + esc(label(receiptStatusLabels, sale.Status)) + `)<br>`)
	buf.WriteString(`Pelanggan: ` + esc(cust) + `<br>`)
	buf.WriteString(`<div class="hr"></div><table>`)
	for _, l := range sale.Lines {
		buf.WriteString(`<tr><td colspan="2">` + esc(l.ItemName) + `</td></tr>`)
		buf.WriteString(`<tr><td>` + esc(formatReceiptNumber(l.Qty, 0)) + ` ` + esc(l.UOMCode) + ` x ` + esc(formatReceiptNumber(l.UnitPrice, 2)) + `</td><td class="r">` + esc(formatReceiptNumber(l.LineTotal, 2)) + `</td></tr>`)
		if l.DiscountAmount != "0.00" {
			buf.WriteString(`<tr><td>&nbsp;Diskon</td><td class="r">-` + esc(formatReceiptNumber(l.DiscountAmount, 2)) + `</td></tr>`)
		}
	}
	buf.WriteString(`</table><div class="hr"></div><table>`)
	buf.WriteString(`<tr><td>Subtotal</td><td class="r">` + esc(formatReceiptNumber(sale.Subtotal, 2)) + `</td></tr>`)
	if sale.DiscountTotal != "0.00" {
		buf.WriteString(`<tr><td>Diskon</td><td class="r">-` + esc(formatReceiptNumber(sale.DiscountTotal, 2)) + `</td></tr>`)
	}
	if sale.TaxTotal != "0.00" {
		buf.WriteString(`<tr><td>Pajak</td><td class="r">` + esc(formatReceiptNumber(sale.TaxTotal, 2)) + `</td></tr>`)
	}
	buf.WriteString(`<tr><td><strong>Total</strong></td><td class="r"><strong>` + esc(formatReceiptNumber(sale.GrandTotal, 2)) + `</strong></td></tr>`)
	buf.WriteString(`</table><div class="hr"></div><table>`)
	for _, p := range sale.Payments {
		buf.WriteString(`<tr><td>Bayar (` + esc(label(receiptMethodLabels, p.Method)) + `)</td><td class="r">` + esc(formatReceiptNumber(p.Amount, 2)) + `</td></tr>`)
	}
	if sale.ChangeAmount != "0.00" {
		buf.WriteString(`<tr><td>Kembali</td><td class="r">` + esc(formatReceiptNumber(sale.ChangeAmount, 2)) + `</td></tr>`)
	}
	buf.WriteString(`</table><div class="hr"></div><div class="c">Terima kasih</div></body></html>`)
	return buf.String(), nil
}
