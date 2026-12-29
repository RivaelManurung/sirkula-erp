package sales

import (
	"context"
	"errors"
	"fmt"
	"sort"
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

// BatchSuggestion represents a FEFO/FIFO recommended batch for dispatch (SAL-06, INV-26, AC-44).
type BatchSuggestion struct {
	BatchID       string  `json:"batchId"`
	BatchNo       string  `json:"batchNo"`
	MfgDate       *string `json:"mfgDate,omitempty"`
	ExpiryDate    *string `json:"expiryDate,omitempty"`
	AvailableQty  string  `json:"availableQty"`
	SuggestedQty  string  `json:"suggestedQty"`
	QualityStatus string  `json:"qualityStatus"`
}

// StockReservationItem represents a stock reservation row for listing.
type StockReservationItem struct {
	ID               string    `json:"id"`
	SalesOrderLineID *string   `json:"salesOrderLineId,omitempty"`
	SalesOrderID     *string   `json:"salesOrderId,omitempty"`
	OrderDocNumber   *string   `json:"orderDocNumber,omitempty"`
	ItemID           string    `json:"itemId"`
	ItemSKU          string    `json:"itemSku,omitempty"`
	ItemName         string    `json:"itemName,omitempty"`
	WarehouseID      string    `json:"warehouseId"`
	WarehouseName    string    `json:"warehouseName,omitempty"`
	BatchID          *string   `json:"batchId,omitempty"`
	SerialID         *string   `json:"serialId,omitempty"`
	Qty              string    `json:"qty"`
	QtyDelivered     string    `json:"qtyDelivered"`
	RemainingQty     string    `json:"remainingQty"`
	Status           string    `json:"status"`
	ReleaseReason    *string   `json:"releaseReason,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// StockReservationFilter filters ListStockReservations.
type StockReservationFilter struct {
	SalesOrderID string
	ItemID       string
	WarehouseID  string
	Status       string
	Limit        int
	Offset       int
}

// DeliveryAllocationInput represents a batch/serial slice on a delivery note line.
type DeliveryAllocationInput struct {
	BatchID        string `json:"batchId"`
	BatchNo        string `json:"batchNo"`
	SerialID       string `json:"serialId"`
	SerialNo       string `json:"serialNo"`
	BaseQty        string `json:"baseQty"`
	OverrideReason string `json:"overrideReason"`
}

// DeliveryNoteLineInput creates/updates a delivery note line.
type DeliveryNoteLineInput struct {
	SalesOrderLineID string                    `json:"salesOrderLineId"`
	ItemID           string                    `json:"itemId"`
	WarehouseID      string                    `json:"warehouseId"`
	UomID            string                    `json:"uomId"`
	Qty              string                    `json:"qty"`
	Notes            string                    `json:"notes"`
	Allocations      []DeliveryAllocationInput `json:"allocations"`
}

// DeliveryNoteInput creates/updates a delivery note.
type DeliveryNoteInput struct {
	BranchID          string                  `json:"branchId"`
	CustomerID        string                  `json:"customerId"`
	SalesOrderID      string                  `json:"salesOrderId"`
	DocDate           string                  `json:"docDate"`
	PostingDate       string                  `json:"postingDate"`
	BillingAddressID  string                  `json:"billingAddressId"`
	ShippingAddressID string                  `json:"shippingAddressId"`
	SalespersonID     string                  `json:"salespersonId"`
	TermsTemplateID   string                  `json:"termsTemplateId"`
	Notes             string                  `json:"notes"`
	Version           int                     `json:"version"`
	Lines             []DeliveryNoteLineInput `json:"lines"`
}

// DeliveryNoteLine represents a delivery note line returned by the API.
type DeliveryNoteLine struct {
	ID               string                      `json:"id"`
	DeliveryNoteID   string                      `json:"deliveryNoteId"`
	LineNo           int                         `json:"lineNo"`
	SalesOrderLineID *string                     `json:"salesOrderLineId,omitempty"`
	ItemID           string                      `json:"itemId"`
	ItemSKU          string                      `json:"itemSku,omitempty"`
	ItemName         string                      `json:"itemName,omitempty"`
	WarehouseID      string                      `json:"warehouseId"`
	WarehouseName    string                      `json:"warehouseName,omitempty"`
	UomID            string                      `json:"uomId"`
	UomCode          string                      `json:"uomCode,omitempty"`
	ConversionFactor string                      `json:"conversionFactor"`
	Qty              string                      `json:"qty"`
	BaseQty          string                      `json:"baseQty"`
	QtyReturnedBase  string                      `json:"qtyReturnedBase"`
	QtyInvoicedBase  string                      `json:"qtyInvoicedBase"`
	UnitCost         string                      `json:"unitCost,omitempty"` // hidden when !costing:view
	CogsTotal        string                      `json:"cogsTotal,omitempty"`
	Notes            *string                     `json:"notes,omitempty"`
	Allocations      []inventory.StockAllocation `json:"allocations,omitempty"`
}

// DeliveryNote represents a delivery note header.
type DeliveryNote struct {
	ID                     string             `json:"id"`
	DocNumber              *string            `json:"docNumber,omitempty"`
	BranchID               string             `json:"branchId"`
	BranchName             string             `json:"branchName,omitempty"`
	CustomerID             string             `json:"customerId"`
	CustomerName           string             `json:"customerName,omitempty"`
	SalesOrderID           *string            `json:"salesOrderId,omitempty"`
	OrderDocNumber         *string            `json:"orderDocNumber,omitempty"`
	AmendedFromID          *string            `json:"amendedFromId,omitempty"`
	DocDate                string             `json:"docDate"`
	PostingDate            string             `json:"postingDate"`
	BillingAddressID       *string            `json:"billingAddressId,omitempty"`
	ShippingAddressID      *string            `json:"shippingAddressId,omitempty"`
	SalespersonID          *string            `json:"salespersonId,omitempty"`
	OwnerID                *string            `json:"ownerId,omitempty"`
	TermsTemplateID        *string            `json:"termsTemplateId,omitempty"`
	TermsSnapshot          *string            `json:"termsSnapshot,omitempty"`
	JournalEntryID         *string            `json:"journalEntryId,omitempty"`
	ReversalJournalEntryID *string            `json:"reversalJournalEntryId,omitempty"`
	ReceivedAt             *time.Time         `json:"receivedAt,omitempty"`
	ReceiverName           *string            `json:"receiverName,omitempty"`
	ReceivedNotes          *string            `json:"receivedNotes,omitempty"`
	Status                 string             `json:"status"`
	Version                int                `json:"version"`
	PrintCount             int                `json:"printCount"`
	Notes                  *string            `json:"notes,omitempty"`
	CancelReason           *string            `json:"cancelReason,omitempty"`
	CreatedBy              string             `json:"createdBy"`
	PostedBy               *string            `json:"postedBy,omitempty"`
	PostedAt               *time.Time         `json:"postedAt,omitempty"`
	CancelledBy            *string            `json:"cancelledBy,omitempty"`
	CancelledAt            *time.Time         `json:"cancelledAt,omitempty"`
	CreatedAt              time.Time          `json:"createdAt"`
	UpdatedAt              time.Time          `json:"updatedAt"`
	Lines                  []DeliveryNoteLine `json:"lines,omitempty"`
}

// DeliveryNoteFilter filters ListDeliveryNotes.
type DeliveryNoteFilter struct {
	BranchID     string
	CustomerID   string
	SalesOrderID string
	Status       string
	Search       string
	From         string
	To           string
	Limit        int
	Offset       int
	Filters      []shared.ListFilter
	SortBy       string
	SortDir      string
}

// MarkReceivedInput records customer receipt proof on a posted delivery note.
type MarkReceivedInput struct {
	Version      int    `json:"version"`
	ReceivedAt   string `json:"receivedAt"`
	ReceiverName string `json:"receiverName"`
	Notes        string `json:"notes"`
}

func resolveMinShelfLifeDaysTx(ctx context.Context, tx pgx.Tx, itemID, customerID string) int {
	var itemDays int
	_ = tx.QueryRow(ctx, `SELECT COALESCE(min_shelf_life_days, 0) FROM item WHERE id = $1`, itemID).Scan(&itemDays)
	if strings.TrimSpace(customerID) == "" {
		return itemDays
	}
	var custDays *int
	_ = tx.QueryRow(ctx, `SELECT min_shelf_life_days FROM customer_setting WHERE party_id = $1`, customerID).Scan(&custDays)
	if custDays != nil && *custDays > itemDays {
		return *custDays
	}
	return itemDays
}

// SuggestBatches returns FEFO/FIFO active batches eligible for dispatch (SAL-06, INV-26, AC-44).
func (s *Service) SuggestBatches(ctx context.Context, actor *auth.Actor, itemID, warehouseID, qtyRaw, postingDate, customerID string) ([]BatchSuggestion, error) {
	if err := requireAnyPerm(actor, [][2]string{{"delivery_notes", "view"}, {"sales_orders", "view"}, {"inventory", "view"}}); err != nil {
		return nil, err
	}
	if strings.TrimSpace(itemID) == "" || strings.TrimSpace(warehouseID) == "" {
		return nil, shared.BadRequest("Barang dan gudang wajib diisi.")
	}
	postingDate = defaultDate(postingDate)
	if !validDate(postingDate) {
		return nil, shared.BadRequest("Format tanggal posting harus YYYY-MM-DD.")
	}
	need := decimal.Zero
	if strings.TrimSpace(qtyRaw) != "" {
		var err error
		need, err = parseStrictQty(qtyRaw, "jumlah")
		if err != nil {
			return nil, err
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var whBranch string
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1`, warehouseID).Scan(&whBranch); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Gudang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca gudang.", err)
	}
	if err := requireBranch(actor, whBranch); err != nil {
		return nil, err
	}

	minDays := resolveMinShelfLifeDaysTx(ctx, tx, itemID, customerID)
	rows, err := tx.Query(ctx, `
		SELECT b.id, b.batch_no, b.mfg_date::text, b.expiry_date::text, sbb.qty::text, b.quality_status
		FROM stock_batch_balance sbb
		JOIN batch b ON b.id = sbb.batch_id
		WHERE sbb.item_id = $1
		  AND sbb.warehouse_id = $2
		  AND sbb.qty > 0
		  AND b.active = true
		  AND b.quality_status = 'tersedia'
		  AND (b.expiry_date IS NULL OR b.expiry_date >= ($3::date + $4::integer))
		ORDER BY b.expiry_date ASC NULLS LAST, b.created_at ASC, b.id ASC
	`, itemID, warehouseID, postingDate, minDays)
	if err != nil {
		return nil, shared.Internal("Gagal mengambil rekomendasi batch FEFO.", err)
	}
	defer rows.Close()

	rem := need
	result := []BatchSuggestion{}
	for rows.Next() {
		var bs BatchSuggestion
		var qStr string
		if err := rows.Scan(&bs.BatchID, &bs.BatchNo, &bs.MfgDate, &bs.ExpiryDate, &qStr, &bs.QualityStatus); err != nil {
			return nil, shared.Internal("Gagal memindai rekomendasi batch.", err)
		}
		avail := mustDec(qStr)
		bs.AvailableQty = qtyStr(avail)
		sug := decimal.Zero
		if rem.IsPositive() {
			if avail.GreaterThanOrEqual(rem) {
				sug = rem
				rem = decimal.Zero
			} else {
				sug = avail
				rem = rem.Sub(avail)
			}
		}
		bs.SuggestedQty = qtyStr(sug)
		result = append(result, bs)
	}
	return result, nil
}

// ListStockReservations returns stock reservations matching the filter.
func (s *Service) ListStockReservations(ctx context.Context, actor *auth.Actor, f StockReservationFilter) ([]StockReservationItem, int, error) {
	if err := requireAnyPerm(actor, [][2]string{{"inventory", "view"}, {"sales_orders", "view"}}); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := []string{"1=1"}
	args := []any{}
	add := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if f.SalesOrderID != "" {
		where = append(where, "sol.sales_order_id = "+add(f.SalesOrderID))
	}
	if f.ItemID != "" {
		where = append(where, "sr.item_id = "+add(f.ItemID))
	}
	if f.WarehouseID != "" {
		where = append(where, "sr.warehouse_id = "+add(f.WarehouseID))
	}
	if f.Status != "" {
		where = append(where, "sr.status = "+add(f.Status))
	}
	where = append(where, "sr.warehouse_id IN (SELECT id FROM warehouse WHERE branch_id = ANY("+add(actor.BranchIDs)+"))")
	cond := strings.Join(where, " AND ")

	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM stock_reservation sr
		LEFT JOIN sales_order_line sol ON sol.id = sr.sales_order_line_id
		WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung reservasi stok.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT sr.id, sr.sales_order_line_id, sol.sales_order_id, so.doc_number,
		       sr.item_id, i.sku, i.name, sr.warehouse_id, w.name,
		       sr.batch_id, sr.serial_id, sr.qty::text, sr.qty_delivered::text,
		       GREATEST(sr.qty - sr.qty_delivered, 0)::text,
		       sr.status, sr.release_reason, sr.created_at, sr.updated_at
		FROM stock_reservation sr
		JOIN item i ON i.id = sr.item_id
		JOIN warehouse w ON w.id = sr.warehouse_id
		LEFT JOIN sales_order_line sol ON sol.id = sr.sales_order_line_id
		LEFT JOIN sales_order so ON so.id = sol.sales_order_id
		WHERE `+cond+`
		ORDER BY sr.created_at DESC, sr.id DESC
		LIMIT `+fmt.Sprintf("$%d", len(args)-1)+` OFFSET `+fmt.Sprintf("$%d", len(args)), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca reservasi stok.", err)
	}
	defer rows.Close()

	list := []StockReservationItem{}
	for rows.Next() {
		var r StockReservationItem
		var qStr, dStr, remStr string
		if err := rows.Scan(
			&r.ID, &r.SalesOrderLineID, &r.SalesOrderID, &r.OrderDocNumber,
			&r.ItemID, &r.ItemSKU, &r.ItemName, &r.WarehouseID, &r.WarehouseName,
			&r.BatchID, &r.SerialID, &qStr, &dStr, &remStr,
			&r.Status, &r.ReleaseReason, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai reservasi stok.", err)
		}
		r.Qty = qtyStr(mustDec(qStr))
		r.QtyDelivered = qtyStr(mustDec(dStr))
		r.RemainingQty = qtyStr(mustDec(remStr))
		list = append(list, r)
	}
	return list, total, nil
}

func loadDeliveryNoteTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, id string) (*DeliveryNote, error) {
	var dn DeliveryNote
	err := tx.QueryRow(ctx, `
		SELECT dn.id, dn.doc_number, dn.branch_id, b.name, dn.customer_id, p.name,
		       dn.sales_order_id, so.doc_number, dn.amended_from_id,
		       dn.doc_date::text, dn.posting_date::text,
		       dn.billing_address_id, dn.shipping_address_id,
		       dn.salesperson_id, dn.owner_id, dn.terms_template_id, dn.terms_snapshot,
		       dn.journal_entry_id, dn.reversal_journal_entry_id,
		       dn.received_at, dn.receiver_name, dn.received_notes,
		       dn.status, dn.version, dn.print_count, dn.notes, dn.cancel_reason,
		       dn.created_by, dn.posted_by, dn.posted_at, dn.cancelled_by, dn.cancelled_at,
		       dn.created_at, dn.updated_at
		FROM delivery_note dn
		JOIN branch b ON b.id = dn.branch_id
		JOIN party p ON p.id = dn.customer_id
		LEFT JOIN sales_order so ON so.id = dn.sales_order_id
		WHERE dn.id = $1
	`, id).Scan(
		&dn.ID, &dn.DocNumber, &dn.BranchID, &dn.BranchName, &dn.CustomerID, &dn.CustomerName,
		&dn.SalesOrderID, &dn.OrderDocNumber, &dn.AmendedFromID,
		&dn.DocDate, &dn.PostingDate,
		&dn.BillingAddressID, &dn.ShippingAddressID,
		&dn.SalespersonID, &dn.OwnerID, &dn.TermsTemplateID, &dn.TermsSnapshot,
		&dn.JournalEntryID, &dn.ReversalJournalEntryID,
		&dn.ReceivedAt, &dn.ReceiverName, &dn.ReceivedNotes,
		&dn.Status, &dn.Version, &dn.PrintCount, &dn.Notes, &dn.CancelReason,
		&dn.CreatedBy, &dn.PostedBy, &dn.PostedAt, &dn.CancelledBy, &dn.CancelledAt,
		&dn.CreatedAt, &dn.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Surat jalan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca surat jalan.", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT dnl.id, dnl.delivery_note_id, dnl.line_no, dnl.sales_order_line_id,
		       dnl.item_id, i.sku, i.name, dnl.warehouse_id, w.name,
		       dnl.uom_id, u.code, dnl.conversion_factor::text,
		       dnl.qty::text, dnl.base_qty::text,
		       dnl.qty_returned_base::text, dnl.qty_invoiced_base::text,
		       dnl.unit_cost_out::text, dnl.total_cost_out::text, dnl.notes
		FROM delivery_note_line dnl
		JOIN item i ON i.id = dnl.item_id
		JOIN warehouse w ON w.id = dnl.warehouse_id
		JOIN uom u ON u.id = dnl.uom_id
		WHERE dnl.delivery_note_id = $1
		ORDER BY dnl.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris surat jalan.", err)
	}
	defer rows.Close()

	showCost := canSeeCost(actor)
	dn.Lines = []DeliveryNoteLine{}
	for rows.Next() {
		var ln DeliveryNoteLine
		var cf, qStr, bq, qr, qi, uc, tc string
		if err := rows.Scan(
			&ln.ID, &ln.DeliveryNoteID, &ln.LineNo, &ln.SalesOrderLineID,
			&ln.ItemID, &ln.ItemSKU, &ln.ItemName, &ln.WarehouseID, &ln.WarehouseName,
			&ln.UomID, &ln.UomCode, &cf, &qStr, &bq, &qr, &qi, &uc, &tc, &ln.Notes,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris surat jalan.", err)
		}
		ln.ConversionFactor = cf
		ln.Qty = qtyStr(mustDec(qStr))
		ln.BaseQty = qtyStr(mustDec(bq))
		ln.QtyReturnedBase = qtyStr(mustDec(qr))
		ln.QtyInvoicedBase = qtyStr(mustDec(qi))
		if showCost {
			ln.UnitCost = mustDec(uc).StringFixed(6)
			ln.CogsTotal = moneyStr(mustDec(tc))
		}
		dn.Lines = append(dn.Lines, ln)
	}
	rows.Close()

	for i := range dn.Lines {
		arows, err := tx.Query(ctx, `
			SELECT id, batch_id, serial_id, batch_no, serial_no, mfg_date::text, expiry_date::text, base_qty::text
			FROM doc_line_allocation
			WHERE doc_type = 'delivery_note' AND doc_line_id = $1
			ORDER BY created_at ASC, id ASC
		`, dn.Lines[i].ID)
		if err != nil {
			return nil, shared.Internal("Gagal membaca alokasi batch/serial surat jalan.", err)
		}
		allocs := []inventory.StockAllocation{}
		for arows.Next() {
			var a inventory.StockAllocation
			var bqStr string
			if err := arows.Scan(&a.ID, &a.BatchID, &a.SerialID, &a.BatchNo, &a.SerialNo, &a.MfgDate, &a.ExpiryDate, &bqStr); err != nil {
				arows.Close()
				return nil, shared.Internal("Gagal memindai alokasi batch/serial.", err)
			}
			a.BaseQty = mustDec(bqStr)
			a.QtyStr = qtyStr(a.BaseQty)
			allocs = append(allocs, a)
		}
		arows.Close()
		dn.Lines[i].Allocations = allocs
	}
	return &dn, nil
}

// ListDeliveryNotes returns paginated delivery notes respecting branch and owner scope.
func (s *Service) ListDeliveryNotes(ctx context.Context, actor *auth.Actor, f DeliveryNoteFilter) ([]DeliveryNote, int, error) {
	if err := requirePerm(actor, "delivery_notes", "view"); err != nil {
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
		if err := requireBranch(actor, f.BranchID); err != nil {
			return nil, 0, err
		}
		where = append(where, "dn.branch_id = "+add(f.BranchID))
	} else if len(actor.BranchIDs) > 0 {
		where = append(where, "dn.branch_id = ANY("+add(actor.BranchIDs)+")")
	}
	if isOwnerScoped(actor) {
		where = append(where, "dn.owner_id = "+add(actor.ID))
	}
	if f.CustomerID != "" {
		where = append(where, "dn.customer_id = "+add(f.CustomerID))
	}
	if f.SalesOrderID != "" {
		where = append(where, "dn.sales_order_id = "+add(f.SalesOrderID))
	}
	if f.Status != "" {
		where = append(where, "dn.status = "+add(f.Status))
	}
	if f.From != "" {
		where = append(where, "dn.posting_date >= "+add(f.From)+"::date")
	}
	if f.To != "" {
		where = append(where, "dn.posting_date <= "+add(f.To)+"::date")
	}
	if sr := strings.TrimSpace(f.Search); sr != "" {
		ph := add("%" + sr + "%")
		where = append(where, "(COALESCE(dn.doc_number, '') ILIKE "+ph+" OR p.name ILIKE "+ph+")")
	}
	extraSQL, extraArgs, _, err := shared.BuildFilterSQL(f.Filters, map[string]shared.FilterFieldSpec{
		"docNumber":  {Column: "dn.doc_number", Type: shared.FieldText},
		"status":     {Column: "dn.status", Type: shared.FieldText},
		"branchId":   {Column: "dn.branch_id", Type: shared.FieldText},
		"customerId": {Column: "dn.customer_id", Type: shared.FieldText},
		"docDate":    {Column: "dn.doc_date", Type: shared.FieldDate},
		"createdAt":  {Column: "dn.created_at", Type: shared.FieldTimestamp},
		"updatedAt":  {Column: "dn.updated_at", Type: shared.FieldTimestamp},
	}, len(args)+1)
	if err != nil {
		return nil, 0, err
	}
	if extraSQL != "" {
		where = append(where, strings.TrimPrefix(extraSQL, " AND "))
		args = append(args, extraArgs...)
	}
	orderSQL, err := shared.BuildSortSQL(f.SortBy, f.SortDir, map[string]string{
		"docNumber": "dn.doc_number",
		"docDate":   "dn.doc_date",
		"status":    "dn.status",
		"createdAt": "dn.created_at",
		"updatedAt": "dn.updated_at",
	}, "dn.posting_date DESC, dn.created_at DESC")
	if err != nil {
		return nil, 0, err
	}
	cond := strings.Join(where, " AND ")

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM delivery_note dn JOIN party p ON p.id = dn.customer_id WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung surat jalan.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT dn.id, dn.doc_number, dn.branch_id, b.name, dn.customer_id, p.name,
		       dn.sales_order_id, so.doc_number, dn.doc_date::text, dn.posting_date::text,
		       dn.received_at, dn.receiver_name, dn.status, dn.version,
		       dn.owner_id, dn.created_by, dn.created_at, dn.updated_at
		FROM delivery_note dn
		JOIN branch b ON b.id = dn.branch_id
		JOIN party p ON p.id = dn.customer_id
		LEFT JOIN sales_order so ON so.id = dn.sales_order_id
		WHERE `+cond+`
		ORDER BY `+orderSQL+`
		LIMIT `+fmt.Sprintf("$%d", len(args)-1)+` OFFSET `+fmt.Sprintf("$%d", len(args)), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar surat jalan.", err)
	}
	defer rows.Close()

	list := []DeliveryNote{}
	for rows.Next() {
		var dn DeliveryNote
		if err := rows.Scan(
			&dn.ID, &dn.DocNumber, &dn.BranchID, &dn.BranchName, &dn.CustomerID, &dn.CustomerName,
			&dn.SalesOrderID, &dn.OrderDocNumber, &dn.DocDate, &dn.PostingDate,
			&dn.ReceivedAt, &dn.ReceiverName, &dn.Status, &dn.Version,
			&dn.OwnerID, &dn.CreatedBy, &dn.CreatedAt, &dn.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai surat jalan.", err)
		}
		list = append(list, dn)
	}
	return list, total, nil
}

// GetDeliveryNote returns a single delivery note with lines and allocations.
func (s *Service) GetDeliveryNote(ctx context.Context, actor *auth.Actor, id string) (*DeliveryNote, error) {
	if err := requirePerm(actor, "delivery_notes", "view"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	dn, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranch(actor, dn.BranchID); err != nil {
		return nil, err
	}
	if isOwnerScoped(actor) && ptrStr(dn.OwnerID) != actor.ID {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke surat jalan ini.")
	}
	return dn, nil
}

func insertDeliveryLinesTx(ctx context.Context, tx pgx.Tx, dnID string, lines []DeliveryNoteLineInput) error {
	if len(lines) == 0 {
		return shared.BadRequest("Minimal harus ada satu baris barang.")
	}
	for i, in := range lines {
		itemID := strings.TrimSpace(in.ItemID)
		whID := strings.TrimSpace(in.WarehouseID)
		if itemID == "" || whID == "" {
			return shared.BadRequest(fmt.Sprintf("Barang dan gudang wajib diisi pada baris %d.", i+1))
		}
		var dnBranchID string
		if err := tx.QueryRow(ctx, `SELECT branch_id FROM delivery_note WHERE id = $1`, dnID).Scan(&dnBranchID); err == nil {
			if err := requireWarehouseInBranchTx(ctx, tx, whID, dnBranchID); err != nil {
				return err
			}
		}
		uomID := strings.TrimSpace(in.UomID)
		if uomID == "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, itemID).Scan(&uomID)
		}
		qty, err := parseStrictQty(in.Qty, fmt.Sprintf("Jumlah pada baris %d", i+1))
		if err != nil || !qty.IsPositive() {
			return shared.BadRequest(fmt.Sprintf("Jumlah pada baris %d harus lebih dari 0.", i+1))
		}
		factor, err := resolveUomFactorTx(ctx, tx, itemID, uomID)
		if err != nil {
			return err
		}
		baseQty := qty.Mul(factor).Round(6)
		lineID := shared.NewID("dnl")
		if _, err := tx.Exec(ctx, `
			INSERT INTO delivery_note_line (
				id, delivery_note_id, line_no, sales_order_line_id,
				item_id, warehouse_id, uom_id, conversion_factor,
				qty, base_qty, notes
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9::numeric, $10::numeric, $11)
		`, lineID, dnID, i+1, strPtr(in.SalesOrderLineID),
			itemID, whID, uomID, factor.StringFixed(9),
			qtyStr(qty), qtyStr(baseQty), strPtr(in.Notes)); err != nil {
			if isForeignKeyViolation(err) {
				return shared.BadRequest(fmt.Sprintf("Referensi barang/gudang/SO pada baris %d tidak valid.", i+1))
			}
			return shared.Internal("Gagal menyimpan baris surat jalan.", err)
		}
		for _, a := range in.Allocations {
			aq, err := parseStrictQty(a.BaseQty, "Jumlah alokasi")
			if err != nil || !aq.IsPositive() {
				return shared.BadRequest("Jumlah alokasi harus lebih dari 0.")
			}
			var batchID *string
			var batchNo *string
			var mfgDate, expiryDate *string
			if strings.TrimSpace(a.BatchID) != "" {
				bid := strings.TrimSpace(a.BatchID)
				batchID = &bid
				_ = tx.QueryRow(ctx, `SELECT batch_no, mfg_date::text, expiry_date::text FROM batch WHERE id = $1`, bid).Scan(&batchNo, &mfgDate, &expiryDate)
			} else if strings.TrimSpace(a.BatchNo) != "" {
				bn := strings.TrimSpace(a.BatchNo)
				batchNo = &bn
				_ = tx.QueryRow(ctx, `SELECT id, mfg_date::text, expiry_date::text FROM batch WHERE item_id = $1 AND batch_no = $2`, itemID, bn).Scan(&batchID, &mfgDate, &expiryDate)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO doc_line_allocation (
					id, doc_type, doc_line_id, batch_id, serial_id, batch_no, serial_no, mfg_date, expiry_date, base_qty
				) VALUES ($1, 'delivery_note', $2, $3, $4, $5, $6, $7::date, $8::date, $9::numeric)
			`, shared.NewID("dla"), lineID, batchID, strPtr(a.SerialID), batchNo, strPtr(a.SerialNo), mfgDate, expiryDate, qtyStr(aq)); err != nil {
				return shared.Internal("Gagal menyimpan alokasi batch/serial surat jalan.", err)
			}
		}
	}
	return nil
}

// CreateDeliveryNote creates a new draft delivery note.
func (s *Service) CreateDeliveryNote(ctx context.Context, actor *auth.Actor, in DeliveryNoteInput, meta system.AuditMeta) (*DeliveryNote, error) {
	if err := requirePerm(actor, "delivery_notes", "create"); err != nil {
		return nil, err
	}
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.CustomerID) == "" {
		return nil, shared.BadRequest("Pelanggan wajib dipilih.")
	}
	docDate := defaultDate(in.DocDate)
	postingDate := defaultDate(in.PostingDate)
	if !validDate(docDate) || !validDate(postingDate) {
		return nil, shared.BadRequest("Format tanggal dokumen atau tanggal posting harus YYYY-MM-DD.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	termsSnap, err := loadTermsSnapshotTx(ctx, tx, in.TermsTemplateID)
	if err != nil {
		return nil, err
	}
	salespersonID := strings.TrimSpace(in.SalespersonID)
	if salespersonID == "" {
		salespersonID = actor.ID
	}
	id := shared.NewID("dn")
	if _, err := tx.Exec(ctx, `
		INSERT INTO delivery_note (
			id, branch_id, customer_id, sales_order_id, doc_date, posting_date,
			billing_address_id, shipping_address_id, salesperson_id, owner_id,
			terms_template_id, terms_snapshot, notes, created_by
		) VALUES ($1, $2, $3, $4, $5::date, $6::date, $7, $8, $9, $10, $11, $12, $13, $14)
	`, id, in.BranchID, in.CustomerID, strPtr(in.SalesOrderID), docDate, postingDate,
		strPtr(in.BillingAddressID), strPtr(in.ShippingAddressID), strPtr(salespersonID), actor.ID,
		strPtr(in.TermsTemplateID), strPtr(termsSnap), strPtr(in.Notes), actor.ID); err != nil {
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Data referensi (cabang/pelanggan/SO) tidak valid.")
		}
		return nil, shared.Internal("Gagal membuat surat jalan.", err)
	}
	if err := insertDeliveryLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	res, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "delivery_note.create", "delivery_note", &id, &res.BranchID, nil, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// UpdateDeliveryNote updates a draft delivery note.
func (s *Service) UpdateDeliveryNote(ctx context.Context, actor *auth.Actor, id string, in DeliveryNoteInput, meta system.AuditMeta) (*DeliveryNote, error) {
	if err := requirePerm(actor, "delivery_notes", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranch(actor, before.BranchID); err != nil {
		return nil, err
	}
	if before.Status != "draft" {
		return nil, shared.Conflict("Hanya surat jalan draf yang dapat diubah.")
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
	postingDate := before.PostingDate
	if v := strings.TrimSpace(in.PostingDate); v != "" {
		if !validDate(v) {
			return nil, shared.BadRequest("Format tanggal posting harus YYYY-MM-DD.")
		}
		postingDate = v
	}
	custID := strings.TrimSpace(in.CustomerID)
	if custID == "" {
		custID = before.CustomerID
	}
	termsSnap := ptrStr(before.TermsSnapshot)
	if in.TermsTemplateID != "" {
		termsSnap, err = loadTermsSnapshotTx(ctx, tx, in.TermsTemplateID)
		if err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE delivery_note
		SET customer_id = $2, sales_order_id = $3, doc_date = $4::date, posting_date = $5::date,
		    billing_address_id = $6, shipping_address_id = $7, salesperson_id = $8,
		    terms_template_id = $9, terms_snapshot = $10, notes = $11,
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, custID, strPtr(in.SalesOrderID), docDate, postingDate,
		strPtr(in.BillingAddressID), strPtr(in.ShippingAddressID), strPtr(in.SalespersonID),
		strPtr(in.TermsTemplateID), strPtr(termsSnap), strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui surat jalan.", err)
	}
	// Delete old allocations and lines
	_, _ = tx.Exec(ctx, `
		DELETE FROM doc_line_allocation
		WHERE doc_type = 'delivery_note' AND doc_line_id IN (SELECT id FROM delivery_note_line WHERE delivery_note_id = $1)
	`, id)
	if _, err := tx.Exec(ctx, `DELETE FROM delivery_note_line WHERE delivery_note_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris surat jalan lama.", err)
	}
	if err := insertDeliveryLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	res, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "delivery_note.update", "delivery_note", &id, &res.BranchID, before, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// SubmitDeliveryNote submits a draft delivery note.
func (s *Service) SubmitDeliveryNote(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*DeliveryNote, error) {
	if err := requirePerm(actor, "delivery_notes", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	dn, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranch(actor, dn.BranchID); err != nil {
		return nil, err
	}
	if dn.Status != "draft" {
		return nil, shared.Conflict("Hanya surat jalan draf yang dapat diajukan.")
	}
	if version > 0 && dn.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	if _, err := tx.Exec(ctx, `UPDATE delivery_note SET status = 'approved', version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal mengajukan surat jalan.", err)
	}
	res, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "delivery_note.submit", "delivery_note", &id, &res.BranchID, dn, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// PostDeliveryNote posts a delivery note, consumes reservations, validates FEFO/expiry/shelf-life/quality,
// locks stock rows deterministically (AC-08), records stock ledger OUT, and posts Dr HPP / Cr Persediaan.
func (s *Service) PostDeliveryNote(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*DeliveryNote, error) {
	if err := requirePerm(actor, "delivery_notes", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	if strings.TrimSpace(idempotencyKey) != "" {
		reqHash := hashRequest("delivery_note.post", id, fmt.Sprintf("%d", version))
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "delivery_note.post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed && len(cached) > 0 {
			return loadDeliveryNoteTx(ctx, tx, actor, id)
		}
	}

	dn, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranch(actor, dn.BranchID); err != nil {
		return nil, err
	}
	if dn.Status == "posted" {
		return dn, nil
	}
	if dn.Status != "draft" && dn.Status != "approved" {
		return nil, shared.Conflict("Surat jalan tidak dapat diposting pada status " + dn.Status + ".")
	}
	if version > 0 && dn.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	if len(dn.Lines) == 0 {
		return nil, shared.BadRequest("Surat jalan harus memiliki minimal satu baris barang.")
	}

	// Frozen customer check (SAL-29)
	cs, err := loadCustomerSettingTx(ctx, tx, dn.CustomerID)
	if err != nil {
		return nil, err
	}
	if cs.Frozen {
		msg := "Pelanggan sedang dibekukan; surat jalan tidak dapat diposting."
		if cs.FrozenReason != nil && *cs.FrozenReason != "" {
			msg += " Alasan: " + *cs.FrozenReason
		}
		return nil, shared.Conflict(msg)
	}

	// SO hold check (SAL-29)
	if dn.SalesOrderID != nil && *dn.SalesOrderID != "" {
		var isHeld bool
		var holdReason *string
		var soStatus string
		err := tx.QueryRow(ctx, `SELECT status, is_held, hold_reason FROM sales_order WHERE id = $1`, *dn.SalesOrderID).Scan(&soStatus, &isHeld, &holdReason)
		if err != nil {
			return nil, shared.Internal("Gagal memeriksa status pesanan penjualan.", err)
		}
		if soStatus != "posted" {
			return nil, shared.Conflict("Pesanan penjualan rujukan belum berstatus posted.")
		}
		if isHeld {
			msg := "Pesanan penjualan sedang ditahan; surat jalan tidak dapat diposting."
			if holdReason != nil && *holdReason != "" {
				msg += " Alasan: " + *holdReason
			}
			return nil, shared.Conflict(msg)
		}
	}

	// Verify warehouse types are 'regular' (BR-17) and collect sorted (item_id, warehouse_id) keys for locking (AC-08)
	keySet := map[resKey]bool{}
	for _, ln := range dn.Lines {
		if !mustDec(ln.Qty).IsPositive() || !mustDec(ln.BaseQty).IsPositive() {
			return nil, shared.BadRequest("Jumlah pada setiap baris surat jalan harus lebih dari 0.")
		}
		var whType string
		if err := tx.QueryRow(ctx, `SELECT type FROM warehouse WHERE id = $1`, ln.WarehouseID).Scan(&whType); err != nil {
			return nil, shared.BadRequest("Gudang tidak ditemukan.")
		}
		if whType != "regular" {
			return nil, shared.Conflict("Surat jalan hanya dapat mengeluarkan barang dari gudang biasa (regular).")
		}
		keySet[resKey{ItemID: ln.ItemID, WarehouseID: ln.WarehouseID}] = true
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
	type balState struct {
		Qty      decimal.Decimal
		Reserved decimal.Decimal
	}
	bals := map[resKey]*balState{}
	for _, k := range keys {
		var qStr, rStr string
		err := tx.QueryRow(ctx, `
			SELECT qty::text, reserved_qty::text
			FROM stock_balance
			WHERE item_id = $1 AND warehouse_id = $2
			FOR UPDATE
		`, k.ItemID, k.WarehouseID).Scan(&qStr, &rStr)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Conflict("Stok tidak mencukupi untuk pengeluaran surat jalan.")
		}
		if err != nil {
			return nil, shared.Internal("Gagal mengunci saldo stok.", err)
		}
		bals[k] = &balState{Qty: mustDec(qStr), Reserved: mustDec(rStr)}
	}

	// Process each line: validate BR-06, batch quality/expiry/min-shelf-life, consume reservations, apply stock movement
	postingAt := parsePostingAt(dn.PostingDate)
	postingDateTime, _ := time.Parse("2006-01-02", dn.PostingDate)
	journalLines := []accounting.JournalLineInput{}
	cogsAgg := map[string]decimal.Decimal{}
	invAgg := map[string]decimal.Decimal{}

	for _, ln := range dn.Lines {
		baseQty := mustDec(ln.BaseQty)

		// BR-06 & B-08: cumulative delivered qty <= SO line qty - short closed qty
		if ln.SalesOrderLineID != nil && *ln.SalesOrderLineID != "" {
			var solBaseStr, solDelivStr, solShortStr string
			err := tx.QueryRow(ctx, `
				SELECT base_qty::text, qty_delivered_base::text, qty_short_closed_base::text
				FROM sales_order_line WHERE id = $1 FOR UPDATE
			`, *ln.SalesOrderLineID).Scan(&solBaseStr, &solDelivStr, &solShortStr)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest("Baris pesanan penjualan rujukan tidak ditemukan.")
			}
			if err != nil {
				return nil, shared.Internal("Gagal membaca baris pesanan penjualan.", err)
			}
			solBase := mustDec(solBaseStr)
			solDeliv := mustDec(solDelivStr)
			solShort := mustDec(solShortStr)
			solRemain := solBase.Sub(solDeliv).Sub(solShort)
			if baseQty.GreaterThan(solRemain) {
				return nil, shared.Conflict(fmt.Sprintf("Kuantitas pengiriman (%s) melebihi sisa pesanan (%s).", qtyStr(baseQty), qtyStr(solRemain)))
			}
		}

		// Validate item type, batch quality, expiry, and minimum shelf life (INV-26, AC-44, AC-45)
		var itemType string
		var hasBatch, hasExpiry bool
		if err := tx.QueryRow(ctx, `SELECT item_type, has_batch, has_expiry FROM item WHERE id = $1`, ln.ItemID).Scan(&itemType, &hasBatch, &hasExpiry); err != nil {
			return nil, shared.BadRequest("Barang tidak ditemukan.")
		}
		if itemType != "stock" {
			return nil, shared.BadRequest("Surat jalan hanya untuk barang persediaan: " + ln.ItemSKU)
		}
		if hasBatch || hasExpiry {
			minDays := resolveMinShelfLifeDaysTx(ctx, tx, ln.ItemID, dn.CustomerID)
			minExpiry := postingDateTime.AddDate(0, 0, minDays)
			for _, a := range ln.Allocations {
				var qStatus string
				var expStr *string
				var bErr error
				if a.BatchID != nil && *a.BatchID != "" {
					bErr = tx.QueryRow(ctx, `SELECT quality_status, expiry_date::text FROM batch WHERE id = $1`, *a.BatchID).Scan(&qStatus, &expStr)
				} else if a.BatchNo != nil && *a.BatchNo != "" {
					bErr = tx.QueryRow(ctx, `SELECT quality_status, expiry_date::text FROM batch WHERE item_id = $1 AND batch_no = $2`, ln.ItemID, *a.BatchNo).Scan(&qStatus, &expStr)
				} else {
					continue
				}
				if bErr != nil {
					return nil, shared.NotFound("Batch tidak ditemukan.")
				}
				if qStatus != "tersedia" {
					return nil, shared.Conflict(fmt.Sprintf("Batch berstatus mutu '%s' tidak dapat dikirim.", qStatus))
				}
				if expStr != nil && *expStr != "" {
					expTime, err := time.Parse("2006-01-02", *expStr)
					if err == nil {
						if expTime.Before(postingDateTime) {
							return nil, shared.Conflict(fmt.Sprintf("Batch sudah kedaluwarsa (%s) dan tidak dapat dikirim.", *expStr))
						}
						if minDays > 0 && expTime.Before(minExpiry) {
							return nil, shared.Conflict(fmt.Sprintf("Sisa umur simpan batch (%s) kurang dari minimum %d hari.", *expStr, minDays))
						}
					}
				}
			}
		}

		// Consume active reservations for sales_order_line_id first (AC-07)
		k := resKey{ItemID: ln.ItemID, WarehouseID: ln.WarehouseID}
		st := bals[k]
		consumed := decimal.Zero
		if ln.SalesOrderLineID != nil && *ln.SalesOrderLineID != "" {
			rrows, err := tx.Query(ctx, `
				SELECT id, GREATEST(qty - qty_delivered, 0)::text, qty::text, qty_delivered::text
				FROM stock_reservation
				WHERE sales_order_line_id = $1 AND item_id = $2 AND warehouse_id = $3 AND status = 'aktif'
				ORDER BY created_at ASC, id ASC
				FOR UPDATE
			`, *ln.SalesOrderLineID, ln.ItemID, ln.WarehouseID)
			if err != nil {
				return nil, shared.Internal("Gagal membaca reservasi baris pesanan.", err)
			}
			type resRow struct {
				ID          string
				Rem, Qty, D decimal.Decimal
			}
			var rlist []resRow
			for rrows.Next() {
				var rr resRow
				var remS, qS, dS string
				if err := rrows.Scan(&rr.ID, &remS, &qS, &dS); err != nil {
					rrows.Close()
					return nil, shared.Internal("Gagal memindai reservasi.", err)
				}
				rr.Rem = mustDec(remS)
				rr.Qty = mustDec(qS)
				rr.D = mustDec(dS)
				rlist = append(rlist, rr)
			}
			rrows.Close()

			remNeed := baseQty
			for _, rr := range rlist {
				if !remNeed.IsPositive() || !rr.Rem.IsPositive() {
					continue
				}
				take := rr.Rem
				if take.GreaterThan(remNeed) {
					take = remNeed
				}
				newDel := rr.D.Add(take)
				newStatus := "aktif"
				if newDel.GreaterThanOrEqual(rr.Qty) {
					newStatus = "terpenuhi"
				}
				if _, err := tx.Exec(ctx, `
					UPDATE stock_reservation
					SET qty_delivered = $2::numeric, status = $3, updated_at = now()
					WHERE id = $1
				`, rr.ID, qtyStr(newDel), newStatus); err != nil {
					return nil, shared.Internal("Gagal mengurangi reservasi stok.", err)
				}
				consumed = consumed.Add(take)
				remNeed = remNeed.Sub(take)
			}
			if consumed.IsPositive() {
				if _, err := tx.Exec(ctx, `
					UPDATE stock_balance
					SET reserved_qty = GREATEST(reserved_qty - $3::numeric, 0), updated_at = now()
					WHERE item_id = $1 AND warehouse_id = $2
				`, ln.ItemID, ln.WarehouseID, qtyStr(consumed)); err != nil {
					return nil, shared.Internal("Gagal memperbarui reserved_qty.", err)
				}
				st.Reserved = st.Reserved.Sub(consumed)
				if st.Reserved.IsNegative() {
					st.Reserved = decimal.Zero
				}
			}
		}

		// BR-18: unreserved portion cannot dip into stock reserved for other orders
		unreservedNeed := baseQty.Sub(consumed)
		if unreservedNeed.IsPositive() {
			freeQty := st.Qty.Sub(st.Reserved)
			if freeQty.LessThan(unreservedNeed) {
				return nil, shared.Conflict(fmt.Sprintf("Stok tidak mencukupi (tersedia bebas %s, dibutuhkan %s).", qtyStr(freeQty), qtyStr(unreservedNeed)))
			}
		}

		// Apply stock movement OUT via inventory ledger
		mv, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:          ln.ItemID,
			WarehouseID:     ln.WarehouseID,
			BranchID:        dn.BranchID,
			PostingAt:       postingAt,
			PostingDate:     dn.PostingDate,
			SourceType:      "delivery_note",
			SourceID:        dn.ID,
			SourceLineID:    ln.ID,
			QtyDelta:        baseQty.Neg(),
			BlockExpired:    true,
			SerialStatusOut: "terkirim",
			CustomerID:      &dn.CustomerID,
			Allocations:     ln.Allocations,
		})
		if err != nil {
			return nil, err
		}
		st.Qty = mv.NewQty

		outCostTotal := shared.RoundMoney(mv.ValueDelta.Abs())
		if _, err := tx.Exec(ctx, `
			UPDATE delivery_note_line SET unit_cost_out = $2::numeric, total_cost_out = $3::numeric WHERE id = $1
		`, ln.ID, mv.UnitCost.StringFixed(6), moneyStr(outCostTotal)); err != nil {
			return nil, shared.Internal("Gagal menyimpan biaya keluar surat jalan.", err)
		}

		if ln.SalesOrderLineID != nil && *ln.SalesOrderLineID != "" {
			if _, err := tx.Exec(ctx, `
				UPDATE sales_order_line SET qty_delivered_base = qty_delivered_base + $2::numeric WHERE id = $1
			`, *ln.SalesOrderLineID, qtyStr(baseQty)); err != nil {
				return nil, shared.Internal("Gagal memperbarui qty terkirim pada pesanan penjualan.", err)
			}
		}

		if outCostTotal.IsPositive() {
			cogsAcc, err := resolveItemCogsAccountTx(ctx, tx, ln.ItemID)
			if err != nil {
				return nil, err
			}
			stockAcc, err := inventory.ResolveStockAccountTx(ctx, tx, ln.WarehouseID)
			if err != nil {
				return nil, err
			}
			cogsAgg[cogsAcc] = cogsAgg[cogsAcc].Add(outCostTotal)
			invAgg[stockAcc] = invAgg[stockAcc].Add(outCostTotal)
		}
	}

	docNo := ptrStr(dn.DocNumber)
	if docNo == "" {
		docNo, err = nextDocNumberTx(ctx, tx, "SJ", dn.BranchID, dn.PostingDate, "SJ")
		if err != nil {
			return nil, err
		}
	}

	// Build balanced journal: Dr HPP / Cr Persediaan
	var journalEntryID *string
	for accID, amt := range cogsAgg {
		if amt.IsPositive() {
			journalLines = append(journalLines, accounting.JournalLineInput{
				AccountID: accID, BranchID: dn.BranchID, Debit: shared.RoundMoney(amt), Memo: "HPP " + docNo,
			})
		}
	}
	for accID, amt := range invAgg {
		if amt.IsPositive() {
			journalLines = append(journalLines, accounting.JournalLineInput{
				AccountID: accID, BranchID: dn.BranchID, Credit: shared.RoundMoney(amt), Memo: "Persediaan " + docNo,
			})
		}
	}
	if len(journalLines) > 0 {
		jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "JV",
			DefaultPrefix: "JV",
			BranchID:      dn.BranchID,
			PostingDate:   dn.PostingDate,
			SourceType:    "delivery_note",
			SourceID:      dn.ID,
			Purpose:       "post",
			Memo:          "Surat Jalan " + docNo,
			Lines:         journalLines,
		}, meta)
		if err != nil {
			return nil, err
		}
		journalEntryID = &jeID
	}

	if _, err := tx.Exec(ctx, `
		UPDATE delivery_note
		SET doc_number = $2, status = 'posted', journal_entry_id = $3,
		    posted_by = $4, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docNo, journalEntryID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memposting surat jalan.", err)
	}

	res, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "delivery_note.post", "delivery_note", &id, &res.BranchID, dn, res, "", meta); err != nil {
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

// CancelDeliveryNote cancels a delivery note, reversing stock movements and journal entry if not invoiced or returned.
func (s *Service) CancelDeliveryNote(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*DeliveryNote, error) {
	if err := requirePerm(actor, "delivery_notes", "cancel"); err != nil {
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

	dn, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranch(actor, dn.BranchID); err != nil {
		return nil, err
	}
	if dn.Status == "cancelled" {
		return nil, shared.Conflict("Surat jalan sudah dibatalkan.")
	}
	if version > 0 && dn.Version != version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}

	var revJEID *string
	if dn.Status == "posted" {
		var invCount, retCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM sales_invoice WHERE delivery_note_id = $1 AND status = 'posted'`, id).Scan(&invCount); err != nil {
			return nil, shared.Internal("Gagal memeriksa faktur terkait surat jalan.", err)
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM sales_invoice_line sil
			JOIN sales_invoice si ON si.id = sil.sales_invoice_id
			JOIN delivery_note_line dnl ON dnl.id = sil.delivery_note_line_id
			WHERE dnl.delivery_note_id = $1 AND si.status = 'posted'
		`, id).Scan(&retCount); err != nil {
			return nil, shared.Internal("Gagal memeriksa baris faktur terkait surat jalan.", err)
		}
		if invCount > 0 || retCount > 0 {
			return nil, shared.Conflict("Surat jalan tidak dapat dibatalkan karena sudah dirujuk oleh faktur penjualan terposting.")
		}
		var sretCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM sales_return WHERE delivery_note_id = $1 AND status = 'posted'`, id).Scan(&sretCount); err != nil {
			return nil, shared.Internal("Gagal memeriksa retur terkait surat jalan.", err)
		}
		if sretCount > 0 {
			return nil, shared.Conflict("Surat jalan tidak dapat dibatalkan karena sudah memiliki retur penjualan terposting.")
		}

		// Reverse stock movements using original stock_ledger rows
		postingAt := time.Now().UTC()
		postingDate := postingAt.Format("2006-01-02")
		lrows, err := tx.Query(ctx, `
			SELECT id, item_id, warehouse_id, source_line_id, qty_delta::text, unit_cost::text, value_delta::text, batch_id, serial_id
			FROM stock_ledger
			WHERE source_type = 'delivery_note' AND source_id = $1 AND reverses_id IS NULL
			ORDER BY item_id ASC, warehouse_id ASC, seq ASC
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca mutasi stok surat jalan.", err)
		}
		type ledgerRow struct {
			ID, ItemID, WarehouseID, LineID string
			QtyDelta, UnitCost, ValueDelta  decimal.Decimal
			BatchID, SerialID               *string
		}
		var entries []ledgerRow
		for lrows.Next() {
			var r ledgerRow
			var qS, uS, vS string
			if err := lrows.Scan(&r.ID, &r.ItemID, &r.WarehouseID, &r.LineID, &qS, &uS, &vS, &r.BatchID, &r.SerialID); err != nil {
				lrows.Close()
				return nil, shared.Internal("Gagal memindai mutasi stok surat jalan.", err)
			}
			r.QtyDelta = mustDec(qS)
			r.UnitCost = mustDec(uS)
			r.ValueDelta = mustDec(vS)
			entries = append(entries, r)
		}
		lrows.Close()

		for _, e := range entries {
			revQty := e.QtyDelta.Neg()
			revVal := e.ValueDelta.Neg()
			var allocs []inventory.StockAllocation
			if e.BatchID != nil || e.SerialID != nil {
				allocs = append(allocs, inventory.StockAllocation{
					BatchID:  e.BatchID,
					SerialID: e.SerialID,
					BaseQty:  revQty.Abs(),
				})
			}
			if _, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
				ItemID:           e.ItemID,
				WarehouseID:      e.WarehouseID,
				BranchID:         dn.BranchID,
				PostingAt:        postingAt,
				PostingDate:      postingDate,
				SourceType:       "delivery_note_cancel",
				SourceID:         dn.ID,
				SourceLineID:     e.LineID,
				QtyDelta:         revQty,
				UnitCost:         e.UnitCost,
				ValueDelta:       &revVal,
				SerialStatusIn:   "di_gudang",
				ReversesID:       &e.ID,
				AllowHoldQuality: true,
				Allocations:      allocs,
			}); err != nil {
				return nil, err
			}
		}

		// Decrement sales_order_line.qty_delivered_base
		for _, ln := range dn.Lines {
			if ln.SalesOrderLineID != nil && *ln.SalesOrderLineID != "" {
				if _, err := tx.Exec(ctx, `
					UPDATE sales_order_line
					SET qty_delivered_base = GREATEST(qty_delivered_base - $2::numeric, 0)
					WHERE id = $1
				`, *ln.SalesOrderLineID, ln.BaseQty); err != nil {
					return nil, shared.Internal("Gagal mengembalikan qty terkirim pesanan penjualan.", err)
				}
			}
		}

		// Reverse journal entry if present
		if dn.JournalEntryID != nil && *dn.JournalEntryID != "" {
			jrows, err := tx.Query(ctx, `
				SELECT account_id, branch_id, party_id, debit::text, credit::text, memo
				FROM journal_line WHERE entry_id = $1 ORDER BY line_no ASC
			`, *dn.JournalEntryID)
			if err != nil {
				return nil, shared.Internal("Gagal membaca jurnal surat jalan.", err)
			}
			var revLines []accounting.JournalLineInput
			for jrows.Next() {
				var accID, brID string
				var partyID, memo *string
				var dS, cS string
				if err := jrows.Scan(&accID, &brID, &partyID, &dS, &cS, &memo); err != nil {
					jrows.Close()
					return nil, shared.Internal("Gagal memindai jurnal surat jalan.", err)
				}
				revLines = append(revLines, accounting.JournalLineInput{
					AccountID: accID,
					BranchID:  brID,
					PartyID:   ptrStr(partyID),
					Debit:     mustDec(cS),
					Credit:    mustDec(dS),
					Memo:      "Balik: " + ptrStr(memo),
				})
			}
			jrows.Close()
			if len(revLines) > 0 {
				rID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
					DocType:       "JV",
					DefaultPrefix: "JV",
					BranchID:      dn.BranchID,
					PostingDate:   postingDate,
					SourceType:    "delivery_note",
					SourceID:      dn.ID,
					Purpose:       "reverse",
					ReversesID:    *dn.JournalEntryID,
					Memo:          "Pembatalan Surat Jalan " + ptrStr(dn.DocNumber) + ": " + reason,
					Lines:         revLines,
				}, meta)
				if err != nil {
					return nil, err
				}
				revJEID = &rID
			}
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE delivery_note
		SET status = 'cancelled', reversal_journal_entry_id = $2,
		    cancel_reason = $3, cancelled_by = $4, cancelled_at = now(),
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, revJEID, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan surat jalan.", err)
	}
	res, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "delivery_note.cancel", "delivery_note", &id, &res.BranchID, dn, res, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// MarkDeliveryNoteReceived records receiver proof on a posted delivery note.
func (s *Service) MarkDeliveryNoteReceived(ctx context.Context, actor *auth.Actor, id string, in MarkReceivedInput, meta system.AuditMeta) (*DeliveryNote, error) {
	if err := requirePerm(actor, "delivery_notes", "post"); err != nil {
		return nil, err
	}
	receiverName := strings.TrimSpace(in.ReceiverName)
	if receiverName == "" {
		return nil, shared.BadRequest("Nama penerima wajib diisi.")
	}
	receivedAt := time.Now().UTC()
	if strings.TrimSpace(in.ReceivedAt) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(in.ReceivedAt))
		if err != nil {
			t2, err2 := time.Parse("2006-01-02", strings.TrimSpace(in.ReceivedAt))
			if err2 != nil {
				return nil, shared.BadRequest("Format waktu diterima harus RFC3339 atau YYYY-MM-DD.")
			}
			receivedAt = t2.UTC()
		} else {
			receivedAt = t.UTC()
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	dn, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireBranch(actor, dn.BranchID); err != nil {
		return nil, err
	}
	if dn.Status != "posted" {
		return nil, shared.Conflict("Hanya surat jalan terposting yang dapat ditandai diterima.")
	}
	if in.Version > 0 && dn.Version != in.Version {
		return nil, shared.Conflict("Versi dokumen tidak cocok; silakan muat ulang.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE delivery_note
		SET received_at = $2, receiver_name = $3, received_notes = $4,
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, receivedAt, receiverName, strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal menyimpan bukti penerimaan surat jalan.", err)
	}
	res, err := loadDeliveryNoteTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "delivery_note.mark_received", "delivery_note", &id, &res.BranchID, dn, res, in.Notes, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}
