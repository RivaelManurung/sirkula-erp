package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
)

// MinStockRow represents an item with min_stock_qty > 0 and its available balance (INV-08).
type MinStockRow struct {
	ItemID       string `json:"itemId"`
	SKU          string `json:"sku"`
	Name         string `json:"name"`
	UOMCode      string `json:"uomCode,omitempty"`
	MinStockQty  string `json:"minStockQty"`
	ReorderQty   string `json:"reorderQty"`
	OnHandQty    string `json:"onHandQty"`
	ReservedQty  string `json:"reservedQty"`
	AvailableQty string `json:"availableQty"`
	ShortageQty  string `json:"shortageQty"`
	BelowMinimum bool   `json:"belowMinimum"`
}

// ListMinStock queries items with min_stock_qty > 0 and aggregates stock_balance using decimal arithmetic.
func (s *Service) ListMinStock(ctx context.Context, branchIDs []string, branchID, warehouseID string, onlyBelow bool) ([]MinStockRow, error) {
	if len(branchIDs) == 0 {
		return []MinStockRow{}, nil
	}
	branchID = strings.TrimSpace(branchID)
	warehouseID = strings.TrimSpace(warehouseID)

	rows, err := s.pool.Query(ctx, `
		SELECT i.id, i.sku, i.name, COALESCE(u.code, ''),
		       i.min_stock_qty::text, i.reorder_qty::text,
		       COALESCE(SUM(sb.qty), 0)::text,
		       COALESCE(SUM(sb.reserved_qty), 0)::text
		FROM item i
		LEFT JOIN uom u ON u.id = i.base_uom_id
		LEFT JOIN (
			SELECT b.item_id, b.qty, b.reserved_qty
			FROM stock_balance b
			JOIN warehouse w ON w.id = b.warehouse_id
			WHERE w.branch_id = ANY($1::text[])
			  AND ($2 = '' OR w.branch_id = $2)
			  AND ($3 = '' OR w.id = $3)
		) sb ON sb.item_id = i.id
		WHERE i.min_stock_qty > 0
		GROUP BY i.id, i.sku, i.name, u.code, i.min_stock_qty, i.reorder_qty
		ORDER BY i.sku ASC
	`, branchIDs, branchID, warehouseID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar stok minimum.", err)
	}
	defer rows.Close()

	out := []MinStockRow{}
	for rows.Next() {
		var r MinStockRow
		var minStr, reorderStr, onHandStr, reservedStr string
		if err := rows.Scan(&r.ItemID, &r.SKU, &r.Name, &r.UOMCode, &minStr, &reorderStr, &onHandStr, &reservedStr); err != nil {
			return nil, shared.Internal("Gagal memindai stok minimum.", err)
		}
		minD, _ := decimal.NewFromString(minStr)
		reorderD, _ := decimal.NewFromString(reorderStr)
		onHandD, _ := decimal.NewFromString(onHandStr)
		reservedD, _ := decimal.NewFromString(reservedStr)
		availD := onHandD.Sub(reservedD)
		shortageD := decimal.Zero
		below := availD.LessThan(minD)
		if below {
			shortageD = minD.Sub(availD)
		}
		if onlyBelow && !below {
			continue
		}
		r.MinStockQty = shared.FormatQty(minD)
		r.ReorderQty = shared.FormatQty(reorderD)
		r.OnHandQty = shared.FormatQty(onHandD)
		r.ReservedQty = shared.FormatQty(reservedD)
		r.AvailableQty = shared.FormatQty(availD)
		r.ShortageQty = shared.FormatQty(shortageD)
		r.BelowMinimum = below
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateItemMinStock updates min_stock_qty and reorder_qty on an item.
func (s *Service) UpdateItemMinStock(ctx context.Context, actorID, itemID, minStockQty, reorderQty string) (*MinStockRow, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return nil, shared.BadRequest("Barang wajib dipilih.")
	}
	minD, err := shared.ParseQty(minStockQty)
	if err != nil || minD.IsNegative() {
		return nil, shared.BadRequest("Stok minimum harus berupa angka >= 0.")
	}
	reorderD, err := shared.ParseQty(reorderQty)
	if err != nil || reorderD.IsNegative() {
		return nil, shared.BadRequest("Jumlah pesan ulang harus berupa angka >= 0.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var oldMin, oldReorder string
	err = tx.QueryRow(ctx, `
		SELECT min_stock_qty::text, reorder_qty::text FROM item WHERE id = $1 FOR UPDATE
	`, itemID).Scan(&oldMin, &oldReorder)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca barang.", err)
	}

	var sku, name, uomCode string
	err = tx.QueryRow(ctx, `
		UPDATE item
		SET min_stock_qty = $2::numeric, reorder_qty = $3::numeric, updated_at = now()
		WHERE id = $1
		RETURNING sku, name, COALESCE((SELECT code FROM uom WHERE id = item.base_uom_id), '')
	`, itemID, shared.FormatQty(minD), shared.FormatQty(reorderD)).Scan(&sku, &name, &uomCode)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui stok minimum barang.", err)
	}

	var onHandStr, reservedStr string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(qty), 0)::text, COALESCE(SUM(reserved_qty), 0)::text
		FROM stock_balance WHERE item_id = $1
	`, itemID).Scan(&onHandStr, &reservedStr); err != nil {
		return nil, shared.Internal("Gagal membaca saldo stok barang.", err)
	}
	onHandD, _ := decimal.NewFromString(onHandStr)
	reservedD, _ := decimal.NewFromString(reservedStr)
	availD := onHandD.Sub(reservedD)
	shortageD := decimal.Zero
	below := availD.LessThan(minD)
	if below {
		shortageD = minD.Sub(availD)
	}

	before := map[string]string{"minStockQty": oldMin, "reorderQty": oldReorder}
	after := map[string]string{"minStockQty": shared.FormatQty(minD), "reorderQty": shared.FormatQty(reorderD)}
	if err := writeAuditTx(ctx, tx, actorID, "update_min_stock", "item", &itemID, nil, before, after, ""); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}

	return &MinStockRow{
		ItemID:       itemID,
		SKU:          sku,
		Name:         name,
		UOMCode:      uomCode,
		MinStockQty:  shared.FormatQty(minD),
		ReorderQty:   shared.FormatQty(reorderD),
		OnHandQty:    shared.FormatQty(onHandD),
		ReservedQty:  shared.FormatQty(reservedD),
		AvailableQty: shared.FormatQty(availD),
		ShortageQty:  shared.FormatQty(shortageD),
		BelowMinimum: below,
	}, nil
}

// RelatedEntry represents a matched document across modules (RPT-05).
type RelatedEntry struct {
	Entity      string `json:"entity"`
	ID          string `json:"id"`
	Number      string `json:"number"`
	BranchID    string `json:"branchId"`
	Date        string `json:"date"`
	Status      string `json:"status"`
	MatchReason string `json:"matchReason"`
}

// RelatedJournal represents a linked journal_entry row.
type RelatedJournal struct {
	ID          string `json:"id"`
	Number      string `json:"number"`
	BranchID    string `json:"branchId"`
	PostingDate string `json:"postingDate"`
	SourceType  string `json:"sourceType"`
	SourceID    string `json:"sourceId"`
	Status      string `json:"status"`
	Memo        string `json:"memo"`
}

// RelatedStockLedger represents a linked stock_ledger row.
type RelatedStockLedger struct {
	ID            string  `json:"id"`
	ItemID        string  `json:"itemId"`
	ItemSKU       string  `json:"itemSku"`
	ItemName      string  `json:"itemName"`
	WarehouseID   string  `json:"warehouseId"`
	WarehouseName string  `json:"warehouseName"`
	BranchID      string  `json:"branchId"`
	PostingDate   string  `json:"postingDate"`
	SourceType    string  `json:"sourceType"`
	SourceID      string  `json:"sourceId"`
	QtyDelta      string  `json:"qtyDelta"`
	BatchNo       *string `json:"batchNo,omitempty"`
	SerialNo      *string `json:"serialNo,omitempty"`
}

// RelatedEntriesResult holds documents, journals, and stock ledger rows matching a search query.
type RelatedEntriesResult struct {
	Query       string               `json:"query"`
	Documents   []RelatedEntry       `json:"documents"`
	Journals    []RelatedJournal     `json:"journals"`
	StockLedger []RelatedStockLedger `json:"stockLedger"`
}

// SearchRelatedEntries searches document numbers, batch numbers, and serial numbers within allowed branches.
func (s *Service) SearchRelatedEntries(ctx context.Context, actor *auth.Actor, q string) (*RelatedEntriesResult, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	branchIDs := actor.BranchIDs
	q = strings.TrimSpace(q)
	res := &RelatedEntriesResult{
		Query:       q,
		Documents:   []RelatedEntry{},
		Journals:    []RelatedJournal{},
		StockLedger: []RelatedStockLedger{},
	}
	if q == "" || len(branchIDs) == 0 {
		return res, nil
	}
	pattern := "%" + q + "%"

	// Search across document tables.
	docQueries := []struct {
		entity string
		perm   string
		owned  bool
		query  string
	}{
		{"purchase_order", "purchase_orders:view", false, `SELECT id, COALESCE(number, id), branch_id, doc_date::text, status FROM purchase_order WHERE branch_id = ANY($1::text[]) AND (number ILIKE $2 OR id = $3) LIMIT 20`},
		{"goods_receipt", "goods_receipts:view", false, `SELECT id, COALESCE(number, id), branch_id, doc_date::text, status FROM goods_receipt WHERE branch_id = ANY($1::text[]) AND (number ILIKE $2 OR id = $3) LIMIT 20`},
		{"vendor_bill", "invoices_payments:view", false, `SELECT id, COALESCE(number, vendor_bill_no), branch_id, doc_date::text, status FROM vendor_bill WHERE branch_id = ANY($1::text[]) AND (number ILIKE $2 OR vendor_bill_no ILIKE $2 OR id = $3) LIMIT 20`},
		{"sales_order", "sales_orders:view", true, `SELECT id, COALESCE(doc_number, id), branch_id, doc_date::text, status FROM sales_order WHERE branch_id = ANY($1::text[]) AND (doc_number ILIKE $2 OR id = $3) LIMIT 20`},
		{"delivery_note", "deliveries:view", true, `SELECT id, COALESCE(doc_number, id), branch_id, doc_date::text, status FROM delivery_note WHERE branch_id = ANY($1::text[]) AND (doc_number ILIKE $2 OR id = $3) LIMIT 20`},
		{"sales_invoice", "invoices_payments:view", true, `SELECT id, COALESCE(doc_number, id), branch_id, doc_date::text, status FROM sales_invoice WHERE branch_id = ANY($1::text[]) AND (doc_number ILIKE $2 OR id = $3) LIMIT 20`},
		{"stock_transfer", "inventory:view", false, `SELECT id, COALESCE(number, id), branch_id, posting_date::text, status FROM stock_transfer WHERE (branch_id = ANY($1::text[]) OR to_branch_id = ANY($1::text[])) AND (number ILIKE $2 OR id = $3) LIMIT 20`},
		{"expense_claim", "invoices_payments:view", false, `SELECT id, COALESCE(number, id), branch_id, doc_date::text, status FROM expense_claim WHERE branch_id = ANY($1::text[]) AND (number ILIKE $2 OR id = $3) LIMIT 20`},
		{"payment_batch", "invoices_payments:view", false, `SELECT id, COALESCE(number, id), branch_id, payment_date::text, status FROM payment_batch WHERE branch_id = ANY($1::text[]) AND (number ILIKE $2 OR id = $3) LIMIT 20`},
	}

	sourceIDs := map[string]bool{}
	for _, dq := range docQueries {
		if !actor.HasPermission(dq.perm) {
			continue
		}
		query, args := dq.query, []any{actor.AllowedBranchIDs(dq.perm), pattern, q}
		if dq.owned && (platform.IsOwnerScoped(actor) || actor.RequiresOwnerScope(dq.perm)) {
			query = strings.Replace(query, " LIMIT 20", " AND owner_id = $4 LIMIT 20", 1)
			args = append(args, actor.ID)
		}
		rows, err := s.pool.Query(ctx, query, args...)
		if err != nil {
			continue
		}
		for rows.Next() {
			var e RelatedEntry
			if err := rows.Scan(&e.ID, &e.Number, &e.BranchID, &e.Date, &e.Status); err == nil {
				e.Entity = dq.entity
				e.MatchReason = "document_number"
				res.Documents = append(res.Documents, e)
				sourceIDs[e.ID] = true
			}
		}
		rows.Close()
	}

	// Search journal_entry directly by number/id or by matched source IDs.
	idSlice := make([]string, 0, len(sourceIDs))
	for id := range sourceIDs {
		idSlice = append(idSlice, id)
	}
	// Journals need accounting:view, payroll journals hr_payroll:view; every line
	// of a shown journal must be in the actor's branches.
	jRows, err := s.pool.Query(ctx, `
		SELECT je.id, je.number, (SELECT min(l.branch_id) FROM journal_line l WHERE l.entry_id = je.id),
		       je.posting_date::text, je.source_type, je.source_id, 'posted', COALESCE(je.memo, '')
		FROM journal_entry je
		WHERE EXISTS (SELECT 1 FROM journal_line l WHERE l.entry_id = je.id)
		  AND NOT EXISTS (SELECT 1 FROM journal_line l WHERE l.entry_id = je.id AND NOT (l.branch_id = ANY($1::text[])))
		  AND CASE WHEN je.source_type LIKE 'payroll%' THEN $5::boolean ELSE $6::boolean END
		  AND (je.number ILIKE $2 OR je.id = $3 OR (cardinality($4::text[]) > 0 AND je.source_id = ANY($4::text[])))
		ORDER BY je.posting_date DESC, je.id DESC
		LIMIT 50
	`, branchIDs, pattern, q, idSlice, actor.HasPermission("hr_payroll:view"), actor.HasPermission("accounting:view"))
	if err == nil {
		for jRows.Next() {
			var j RelatedJournal
			if err := jRows.Scan(&j.ID, &j.Number, &j.BranchID, &j.PostingDate, &j.SourceType, &j.SourceID, &j.Status, &j.Memo); err == nil {
				res.Journals = append(res.Journals, j)
			}
		}
		jRows.Close()
	}

	if !actor.HasPermission("inventory:view") {
		return res, nil
	}

	// Search stock_ledger by source_id, batch_no, or serial_no.
	slRows, err := s.pool.Query(ctx, `
		SELECT sl.id, sl.item_id, i.sku, i.name, sl.warehouse_id, w.name, sl.branch_id,
		       sl.posting_date::text, sl.source_type, sl.source_id, sl.qty_delta::text,
		       b.batch_no, s.serial_no
		FROM stock_ledger sl
		JOIN item i ON i.id = sl.item_id
		JOIN warehouse w ON w.id = sl.warehouse_id
		LEFT JOIN batch b ON b.id = sl.batch_id
		LEFT JOIN serial s ON s.id = sl.serial_id
		WHERE sl.branch_id = ANY($1::text[])
		  AND (
		      (cardinality($4::text[]) > 0 AND sl.source_id = ANY($4::text[]))
		      OR b.batch_no ILIKE $2
		      OR s.serial_no ILIKE $2
		      OR sl.source_id = $3
		  )
		ORDER BY sl.posting_at DESC, sl.seq DESC
		LIMIT 100
	`, actor.AllowedBranchIDs("inventory:view"), pattern, q, idSlice)
	if err == nil {
		for slRows.Next() {
			var sl RelatedStockLedger
			if err := slRows.Scan(
				&sl.ID, &sl.ItemID, &sl.ItemSKU, &sl.ItemName, &sl.WarehouseID, &sl.WarehouseName,
				&sl.BranchID, &sl.PostingDate, &sl.SourceType, &sl.SourceID, &sl.QtyDelta,
				&sl.BatchNo, &sl.SerialNo,
			); err == nil {
				res.StockLedger = append(res.StockLedger, sl)
			}
		}
		slRows.Close()
	}

	return res, nil
}

// SavedView represents a user-saved filter/column preset (RPT-06).
type SavedView struct {
	ID        string          `json:"id"`
	Entity    string          `json:"entity"`
	Name      string          `json:"name"`
	OwnerID   string          `json:"ownerId"`
	Filters   json.RawMessage `json:"filters"`
	Columns   json.RawMessage `json:"columns"`
	SortBy    *string         `json:"sortBy"`
	SortDir   string          `json:"sortDir"`
	IsShared  bool            `json:"isShared"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// CreateSavedViewInput creates a saved view.
type CreateSavedViewInput struct {
	Entity   string          `json:"entity"`
	Name     string          `json:"name"`
	Filters  json.RawMessage `json:"filters"`
	Columns  json.RawMessage `json:"columns"`
	SortBy   string          `json:"sortBy"`
	SortDir  string          `json:"sortDir"`
	IsShared bool            `json:"isShared"`
}

// UpdateSavedViewInput updates a saved view (owner only).
type UpdateSavedViewInput struct {
	Name     *string         `json:"name"`
	Filters  json.RawMessage `json:"filters"`
	Columns  json.RawMessage `json:"columns"`
	SortBy   *string         `json:"sortBy"`
	SortDir  *string         `json:"sortDir"`
	IsShared *bool           `json:"isShared"`
}

// ListSavedViews returns saved views owned by userID or shared with everyone.
func (s *Service) ListSavedViews(ctx context.Context, userID, entity string) ([]SavedView, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, shared.Unauthenticated("Pengguna tidak terautentikasi.")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, entity, name, owner_id, filters, columns, sort_by, sort_dir, is_shared, created_at, updated_at
		FROM saved_view
		WHERE (owner_id = $1 OR is_shared = true)
		  AND ($2 = '' OR entity = $2)
		ORDER BY (owner_id = $1) DESC, name ASC
	`, userID, strings.TrimSpace(entity))
	if err != nil {
		return nil, shared.Internal("Gagal membaca tampilan tersimpan.", err)
	}
	defer rows.Close()

	out := []SavedView{}
	for rows.Next() {
		var v SavedView
		if err := rows.Scan(
			&v.ID, &v.Entity, &v.Name, &v.OwnerID, &v.Filters, &v.Columns,
			&v.SortBy, &v.SortDir, &v.IsShared, &v.CreatedAt, &v.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai tampilan tersimpan.", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CreateSavedView creates a saved view for userID.
func (s *Service) CreateSavedView(ctx context.Context, userID string, input CreateSavedViewInput) (*SavedView, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, shared.Unauthenticated("Pengguna tidak terautentikasi.")
	}
	entity := strings.TrimSpace(input.Entity)
	name := strings.TrimSpace(input.Name)
	if entity == "" || name == "" {
		return nil, shared.BadRequest("entity dan name wajib diisi.")
	}
	sortDir := strings.ToLower(strings.TrimSpace(input.SortDir))
	if sortDir == "" {
		sortDir = "asc"
	}
	if sortDir != "asc" && sortDir != "desc" {
		return nil, shared.BadRequest("sortDir harus asc atau desc.")
	}
	filters := input.Filters
	if len(filters) == 0 {
		filters = json.RawMessage(`{}`)
	}
	columns := input.Columns
	if len(columns) == 0 {
		columns = json.RawMessage(`[]`)
	}

	id := shared.NewID("view")
	var v SavedView
	err := s.pool.QueryRow(ctx, `
		INSERT INTO saved_view (id, entity, name, owner_id, filters, columns, sort_by, sort_dir, is_shared)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, entity, name, owner_id, filters, columns, sort_by, sort_dir, is_shared, created_at, updated_at
	`, id, entity, name, userID, filters, columns, strPtr(input.SortBy), sortDir, input.IsShared).Scan(
		&v.ID, &v.Entity, &v.Name, &v.OwnerID, &v.Filters, &v.Columns,
		&v.SortBy, &v.SortDir, &v.IsShared, &v.CreatedAt, &v.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan tampilan.", err)
	}
	return &v, nil
}

// UpdateSavedView updates a saved view. Only the owner may modify it.
func (s *Service) UpdateSavedView(ctx context.Context, userID, id string, input UpdateSavedViewInput) (*SavedView, error) {
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	if userID == "" {
		return nil, shared.Unauthenticated("Pengguna tidak terautentikasi.")
	}

	var cur SavedView
	err := s.pool.QueryRow(ctx, `
		SELECT id, entity, name, owner_id, filters, columns, sort_by, sort_dir, is_shared, created_at, updated_at
		FROM saved_view WHERE id = $1
	`, id).Scan(
		&cur.ID, &cur.Entity, &cur.Name, &cur.OwnerID, &cur.Filters, &cur.Columns,
		&cur.SortBy, &cur.SortDir, &cur.IsShared, &cur.CreatedAt, &cur.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Tampilan tersimpan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca tampilan tersimpan.", err)
	}
	if cur.OwnerID != userID {
		return nil, shared.Forbidden("Hanya pemilik yang dapat mengubah tampilan tersimpan ini.")
	}

	name := cur.Name
	if input.Name != nil && strings.TrimSpace(*input.Name) != "" {
		name = strings.TrimSpace(*input.Name)
	}
	filters := cur.Filters
	if len(input.Filters) > 0 {
		filters = input.Filters
	}
	columns := cur.Columns
	if len(input.Columns) > 0 {
		columns = input.Columns
	}
	sortBy := cur.SortBy
	if input.SortBy != nil {
		sortBy = strPtr(*input.SortBy)
	}
	sortDir := cur.SortDir
	if input.SortDir != nil {
		d := strings.ToLower(strings.TrimSpace(*input.SortDir))
		if d != "asc" && d != "desc" {
			return nil, shared.BadRequest("sortDir harus asc atau desc.")
		}
		sortDir = d
	}
	isShared := cur.IsShared
	if input.IsShared != nil {
		isShared = *input.IsShared
	}

	var v SavedView
	err = s.pool.QueryRow(ctx, `
		UPDATE saved_view
		SET name = $2, filters = $3, columns = $4, sort_by = $5, sort_dir = $6, is_shared = $7, updated_at = now()
		WHERE id = $1
		RETURNING id, entity, name, owner_id, filters, columns, sort_by, sort_dir, is_shared, created_at, updated_at
	`, id, name, filters, columns, sortBy, sortDir, isShared).Scan(
		&v.ID, &v.Entity, &v.Name, &v.OwnerID, &v.Filters, &v.Columns,
		&v.SortBy, &v.SortDir, &v.IsShared, &v.CreatedAt, &v.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui tampilan tersimpan.", err)
	}
	return &v, nil
}

// DeleteSavedView deletes a saved view. Only the owner may delete it.
func (s *Service) DeleteSavedView(ctx context.Context, userID, id string) error {
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	if userID == "" {
		return shared.Unauthenticated("Pengguna tidak terautentikasi.")
	}
	var ownerID string
	err := s.pool.QueryRow(ctx, `SELECT owner_id FROM saved_view WHERE id = $1`, id).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Tampilan tersimpan tidak ditemukan.")
		}
		return shared.Internal("Gagal membaca tampilan tersimpan.", err)
	}
	if ownerID != userID {
		return shared.Forbidden("Hanya pemilik yang dapat menghapus tampilan tersimpan ini.")
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM saved_view WHERE id = $1`, id); err != nil {
		return shared.Internal("Gagal menghapus tampilan tersimpan.", err)
	}
	return nil
}

// StagingBackupInfo summarizes the latest backup record.
type StagingBackupInfo struct {
	ID            string    `json:"id"`
	FileName      string    `json:"fileName"`
	Status        string    `json:"status"`
	RestoreTestOK *bool     `json:"restoreTestOk"`
	CreatedAt     time.Time `json:"createdAt"`
}

// StagingChecklistItem represents a pre-update test checklist item (ADM-27).
type StagingChecklistItem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Done  bool   `json:"done"`
}

// StagingStatus reports environment info, latest backup, key row counts, and rebuild guidance (ADM-27).
type StagingStatus struct {
	Env             string                 `json:"env"`
	IsStaging       bool                   `json:"isStaging"`
	BackupCount     int                    `json:"backupCount"`
	LatestBackup    *StagingBackupInfo     `json:"latestBackup"`
	RowCounts       map[string]int64       `json:"rowCounts"`
	Checklist       []StagingChecklistItem `json:"checklist"`
	RebuildGuidance []string               `json:"rebuildGuidance"`
	AllowDirectWipe bool                   `json:"allowDirectWipe"`
}

// GetStagingStatus returns staging/environment status and rebuild-DB guidance (no delete button).
func (s *Service) GetStagingStatus(ctx context.Context, env string) (*StagingStatus, error) {
	env = strings.TrimSpace(strings.ToLower(env))
	if env == "" {
		env = "development"
	}
	isStaging := env == "staging" || env == "development" || env == "dev" || env == "test"

	status := &StagingStatus{
		Env:             env,
		IsStaging:       isStaging,
		RowCounts:       map[string]int64{},
		AllowDirectWipe: false,
		Checklist: []StagingChecklistItem{
			{ID: "backup_verified", Label: "Cadangan (backup) terbaru berhasil dan terverifikasi.", Done: false},
			{ID: "invariants_ok", Label: "Seluruh pemeriksaan invariant ledger lolos tanpa selisih.", Done: false},
			{ID: "pending_approvals_reviewed", Label: "Daftar persetujuan menunggu sudah ditinjau.", Done: false},
			{ID: "staging_smoke_test", Label: "Uji alur transaksi utama di lingkungan staging selesai.", Done: false},
		},
		RebuildGuidance: []string{
			"Transaksi yang sudah tercatat di buku besar tidak bisa diubah, dan aplikasi tidak menyediakan hapus massal.",
			"Untuk membersihkan data uji sebelum go-live: buat backup akhir jika diperlukan, lalu bangun ulang database kosong.",
			"Jalankan seluruh migrasi database (goose up) dan muat kembali master data bersih (COA, cabang, gudang, pengguna, barang, kontak).",
			"Masukkan saldo awal stok dan saldo awal keuangan sebagai dokumen draft lalu posting setelah diverifikasi.",
		},
	}

	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM backup_log`).Scan(&status.BackupCount)
	var b StagingBackupInfo
	if err := s.pool.QueryRow(ctx, `
		SELECT id, file_name, status, restore_test_ok, created_at
		FROM backup_log
		ORDER BY created_at DESC
		LIMIT 1
	`).Scan(&b.ID, &b.FileName, &b.Status, &b.RestoreTestOK, &b.CreatedAt); err == nil {
		status.LatestBackup = &b
		if b.Status == "success" {
			status.Checklist[0].Done = true
		}
	}

	tables := []string{
		"item", "party", "journal_entry", "stock_ledger",
		"purchase_order", "vendor_bill", "sales_order", "sales_invoice",
		"approval_request", "app_notification", "doc_assignment", "doc_comment",
	}
	for _, tbl := range tables {
		var count int64
		if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM `+tbl).Scan(&count); err == nil {
			status.RowCounts[tbl] = count
		}
	}

	return status, nil
}
