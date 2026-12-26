package sales

import (
	"context"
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

// =========================================================================
// 1. Sales Returns (SAL-09)
// =========================================================================

type SalesReturnLineInput struct {
	DeliveryNoteLineID string                      `json:"deliveryNoteLineId"`
	SalesInvoiceLineID string                      `json:"salesInvoiceLineId,omitempty"`
	ItemID             string                      `json:"itemId"`
	UomID              string                      `json:"uomId"`
	Qty                string                      `json:"qty"`
	Allocations        []inventory.StockAllocation `json:"allocations,omitempty"`
	Notes              string                      `json:"notes,omitempty"`
}

type SalesReturnInput struct {
	BranchID       string                 `json:"branchId"`
	CustomerID     string                 `json:"customerId"`
	DeliveryNoteID string                 `json:"deliveryNoteId"`
	SalesInvoiceID string                 `json:"salesInvoiceId,omitempty"`
	WarehouseID    string                 `json:"warehouseId,omitempty"`
	DocDate        string                 `json:"docDate,omitempty"`
	PostingDate    string                 `json:"postingDate,omitempty"`
	ReopenOrder    bool                   `json:"reopenOrder,omitempty"`
	Reason         string                 `json:"reason"`
	Notes          string                 `json:"notes,omitempty"`
	Lines          []SalesReturnLineInput `json:"lines"`
}

type SalesReturnLine struct {
	ID                 string  `json:"id"`
	LineNo             int     `json:"lineNo"`
	DeliveryNoteLineID string  `json:"deliveryNoteLineId"`
	SalesInvoiceLineID *string `json:"salesInvoiceLineId"`
	ItemID             string  `json:"itemId"`
	ItemSKU            string  `json:"itemSku,omitempty"`
	ItemName           string  `json:"itemName,omitempty"`
	UomID              string  `json:"uomId"`
	UomName            string  `json:"uomName,omitempty"`
	ConversionFactor   string  `json:"conversionFactor"`
	Qty                string  `json:"qty"`
	BaseQty            string  `json:"baseQty"`
	UnitCostIn         string  `json:"unitCostIn,omitempty"`
	TotalCostIn        string  `json:"totalCostIn,omitempty"`
	Notes              *string `json:"notes"`
}

type SalesReturn struct {
	ID                     string            `json:"id"`
	DocNumber              *string           `json:"docNumber"`
	BranchID               string            `json:"branchId"`
	BranchName             string            `json:"branchName,omitempty"`
	CustomerID             string            `json:"customerId"`
	CustomerName           string            `json:"customerName,omitempty"`
	DeliveryNoteID         string            `json:"deliveryNoteId"`
	DeliveryNoteNumber     string            `json:"deliveryNoteNumber,omitempty"`
	SalesInvoiceID         *string           `json:"salesInvoiceId"`
	WarehouseID            string            `json:"warehouseId"`
	WarehouseName          string            `json:"warehouseName,omitempty"`
	DocDate                string            `json:"docDate"`
	PostingDate            string            `json:"postingDate"`
	ReopenOrder            bool              `json:"reopenOrder"`
	Reason                 string            `json:"reason"`
	TotalCostIn            string            `json:"totalCostIn,omitempty"`
	JournalEntryID         *string           `json:"journalEntryId"`
	ReversalJournalEntryID *string           `json:"reversalJournalEntryId"`
	Status                 string            `json:"status"`
	Version                int               `json:"version"`
	PrintCount             int               `json:"printCount"`
	Notes                  *string           `json:"notes"`
	CancelReason           *string           `json:"cancelReason"`
	CreatedBy              string            `json:"createdBy"`
	PostedBy               *string           `json:"postedBy"`
	PostedAt               *time.Time        `json:"postedAt"`
	CancelledBy            *string           `json:"cancelledBy"`
	CancelledAt            *time.Time        `json:"cancelledAt"`
	CreatedAt              time.Time         `json:"createdAt"`
	UpdatedAt              time.Time         `json:"updatedAt"`
	Lines                  []SalesReturnLine `json:"lines"`
}

func (s *Service) ListSalesReturns(ctx context.Context, actor *auth.Actor, branchID, customerID, status string, limit, offset int) ([]SalesReturn, int, error) {
	if err := requirePerm(actor, "delivery_notes", "view"); err != nil {
		return nil, 0, err
	}
	if branchID != "" {
		if err := requireBranch(actor, branchID); err != nil {
			return nil, 0, err
		}
	}
	limit, offset = normalizePaging(limit, offset)
	where := `WHERE sr.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if branchID != "" {
		where += fmt.Sprintf(" AND sr.branch_id = $%d", idx)
		args = append(args, branchID)
		idx++
	}
	if customerID != "" {
		where += fmt.Sprintf(" AND sr.customer_id = $%d", idx)
		args = append(args, customerID)
		idx++
	}
	if status != "" {
		where += fmt.Sprintf(" AND sr.status = $%d", idx)
		args = append(args, status)
		idx++
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM sales_return sr `+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung retur penjualan.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT sr.id, sr.doc_number, sr.branch_id, COALESCE(b.name,''), sr.customer_id, COALESCE(p.name,''),
		       sr.delivery_note_id, COALESCE(dn.doc_number,''), sr.sales_invoice_id,
		       sr.warehouse_id, COALESCE(w.name,''), sr.doc_date::text, sr.posting_date::text,
		       sr.reopen_order, sr.reason, sr.total_cost_in::text, sr.journal_entry_id, sr.reversal_journal_entry_id,
		       sr.status, sr.version, sr.print_count, sr.notes, sr.cancel_reason,
		       sr.created_by, sr.posted_by, sr.posted_at, sr.cancelled_by, sr.cancelled_at, sr.created_at, sr.updated_at
		FROM sales_return sr
		LEFT JOIN branch b ON b.id = sr.branch_id
		LEFT JOIN party p ON p.id = sr.customer_id
		LEFT JOIN delivery_note dn ON dn.id = sr.delivery_note_id
		LEFT JOIN warehouse w ON w.id = sr.warehouse_id
		%s ORDER BY sr.posting_date DESC, sr.created_at DESC LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar retur penjualan.", err)
	}
	defer rows.Close()
	out := []SalesReturn{}
	showCost := canSeeCost(actor)
	for rows.Next() {
		var r SalesReturn
		if err := rows.Scan(&r.ID, &r.DocNumber, &r.BranchID, &r.BranchName, &r.CustomerID, &r.CustomerName,
			&r.DeliveryNoteID, &r.DeliveryNoteNumber, &r.SalesInvoiceID,
			&r.WarehouseID, &r.WarehouseName, &r.DocDate, &r.PostingDate,
			&r.ReopenOrder, &r.Reason, &r.TotalCostIn, &r.JournalEntryID, &r.ReversalJournalEntryID,
			&r.Status, &r.Version, &r.PrintCount, &r.Notes, &r.CancelReason,
			&r.CreatedBy, &r.PostedBy, &r.PostedAt, &r.CancelledBy, &r.CancelledAt, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, 0, shared.Internal("Gagal memindai retur penjualan.", err)
		}
		if !showCost {
			r.TotalCostIn = ""
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *Service) GetSalesReturn(ctx context.Context, actor *auth.Actor, id string) (*SalesReturn, error) {
	if err := requirePerm(actor, "delivery_notes", "view"); err != nil {
		return nil, err
	}
	var r SalesReturn
	err := s.pool.QueryRow(ctx, `
		SELECT sr.id, sr.doc_number, sr.branch_id, COALESCE(b.name,''), sr.customer_id, COALESCE(p.name,''),
		       sr.delivery_note_id, COALESCE(dn.doc_number,''), sr.sales_invoice_id,
		       sr.warehouse_id, COALESCE(w.name,''), sr.doc_date::text, sr.posting_date::text,
		       sr.reopen_order, sr.reason, sr.total_cost_in::text, sr.journal_entry_id, sr.reversal_journal_entry_id,
		       sr.status, sr.version, sr.print_count, sr.notes, sr.cancel_reason,
		       sr.created_by, sr.posted_by, sr.posted_at, sr.cancelled_by, sr.cancelled_at, sr.created_at, sr.updated_at
		FROM sales_return sr
		LEFT JOIN branch b ON b.id = sr.branch_id
		LEFT JOIN party p ON p.id = sr.customer_id
		LEFT JOIN delivery_note dn ON dn.id = sr.delivery_note_id
		LEFT JOIN warehouse w ON w.id = sr.warehouse_id
		WHERE sr.id = $1
	`, id).Scan(&r.ID, &r.DocNumber, &r.BranchID, &r.BranchName, &r.CustomerID, &r.CustomerName,
		&r.DeliveryNoteID, &r.DeliveryNoteNumber, &r.SalesInvoiceID,
		&r.WarehouseID, &r.WarehouseName, &r.DocDate, &r.PostingDate,
		&r.ReopenOrder, &r.Reason, &r.TotalCostIn, &r.JournalEntryID, &r.ReversalJournalEntryID,
		&r.Status, &r.Version, &r.PrintCount, &r.Notes, &r.CancelReason,
		&r.CreatedBy, &r.PostedBy, &r.PostedAt, &r.CancelledBy, &r.CancelledAt, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Retur penjualan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca retur penjualan.", err)
	}
	if err := requireBranch(actor, r.BranchID); err != nil {
		return nil, err
	}
	showCost := canSeeCost(actor)
	if !showCost {
		r.TotalCostIn = ""
	}
	lrows, err := s.pool.Query(ctx, `
		SELECT l.id, l.line_no, l.delivery_note_line_id, l.sales_invoice_line_id,
		       l.item_id, COALESCE(i.sku,''), COALESCE(i.name,''), l.uom_id, COALESCE(u.name,''),
		       l.conversion_factor::text, l.qty::text, l.base_qty::text,
		       l.unit_cost_in::text, l.total_cost_in::text, l.notes
		FROM sales_return_line l
		LEFT JOIN item i ON i.id = l.item_id
		LEFT JOIN uom u ON u.id = l.uom_id
		WHERE l.sales_return_id = $1 ORDER BY l.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris retur penjualan.", err)
	}
	defer lrows.Close()
	r.Lines = []SalesReturnLine{}
	for lrows.Next() {
		var l SalesReturnLine
		if err := lrows.Scan(&l.ID, &l.LineNo, &l.DeliveryNoteLineID, &l.SalesInvoiceLineID,
			&l.ItemID, &l.ItemSKU, &l.ItemName, &l.UomID, &l.UomName,
			&l.ConversionFactor, &l.Qty, &l.BaseQty, &l.UnitCostIn, &l.TotalCostIn, &l.Notes); err == nil {
			if !showCost {
				l.UnitCostIn = ""
				l.TotalCostIn = ""
			}
			r.Lines = append(r.Lines, l)
		}
	}
	return &r, nil
}

func (s *Service) CreateSalesReturn(ctx context.Context, actor *auth.Actor, in SalesReturnInput, meta system.AuditMeta) (*SalesReturn, error) {
	if err := requirePerm(actor, "delivery_notes", "create"); err != nil {
		return nil, err
	}
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.DeliveryNoteID = strings.TrimSpace(in.DeliveryNoteID)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.BranchID == "" || in.DeliveryNoteID == "" || in.Reason == "" || len(in.Lines) == 0 {
		return nil, shared.BadRequest("Cabang, surat jalan, alasan, dan baris retur wajib diisi.")
	}
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	postingDate := defaultDate(in.PostingDate)
	if !validDate(docDate) || !validDate(postingDate) {
		return nil, shared.BadRequest("Format tanggal tidak valid.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var dnCustID, dnStatus string
	err = tx.QueryRow(ctx, `SELECT customer_id, status FROM delivery_note WHERE id = $1`, in.DeliveryNoteID).Scan(&dnCustID, &dnStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.BadRequest("Surat jalan tidak ditemukan.")
	}
	if dnStatus != "posted" {
		return nil, shared.Conflict("Retur hanya dapat dibuat dari surat jalan yang sudah diposting.")
	}
	custID := strings.TrimSpace(in.CustomerID)
	if custID == "" {
		custID = dnCustID
	}
	whID := strings.TrimSpace(in.WarehouseID)
	if whID == "" {
		whID, err = ensureDefaultQuarantineWarehouseTx(ctx, tx, in.BranchID)
		if err != nil {
			return nil, err
		}
	}

	id := shared.NewID("sr")
	if _, err := tx.Exec(ctx, `
		INSERT INTO sales_return (
			id, branch_id, customer_id, delivery_note_id, sales_invoice_id, warehouse_id,
			doc_date, posting_date, reopen_order, reason, notes, status, version, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7::date,$8::date,$9,$10,$11,'draft',1,$12)
	`, id, in.BranchID, custID, in.DeliveryNoteID, strPtr(in.SalesInvoiceID), whID,
		docDate, postingDate, in.ReopenOrder, in.Reason, strPtr(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan retur penjualan.", err)
	}

	for i, l := range in.Lines {
		qty, err := parseStrictQty(l.Qty, fmt.Sprintf("Baris %d qty", i+1))
		if err != nil || !qty.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: qty harus lebih dari 0.", i+1))
		}
		var dnBaseStr, dnRetStr, dnCostStr, dnItemID string
		err = tx.QueryRow(ctx, `
			SELECT item_id, base_qty::text, qty_returned_base::text, unit_cost_out::text
			FROM delivery_note_line WHERE id = $1 AND delivery_note_id = $2
		`, l.DeliveryNoteLineID, in.DeliveryNoteID).Scan(&dnItemID, &dnBaseStr, &dnRetStr, &dnCostStr)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: baris surat jalan tidak ditemukan.", i+1))
		}
		itemID := strings.TrimSpace(l.ItemID)
		if itemID == "" {
			itemID = dnItemID
		}
		factor, err := resolveUomFactorTx(ctx, tx, itemID, l.UomID)
		if err != nil {
			return nil, err
		}
		baseQty := qty.Mul(factor).Round(6)
		rem := mustDec(dnBaseStr).Sub(mustDec(dnRetStr))
		if baseQty.GreaterThan(rem) {
			return nil, shared.Conflict(fmt.Sprintf("Baris %d: qty retur (%s) melebihi sisa yang dapat diretur (%s) (BR-06).", i+1, qtyStr(baseQty), qtyStr(rem)))
		}
		unitCost := mustDec(dnCostStr)
		totalCost := shared.RoundMoney(baseQty.Mul(unitCost))
		if _, err := tx.Exec(ctx, `
			INSERT INTO sales_return_line (
				id, sales_return_id, line_no, delivery_note_line_id, sales_invoice_line_id,
				item_id, uom_id, conversion_factor, qty, base_qty, unit_cost_in, total_cost_in, notes
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::numeric,$9::numeric,$10::numeric,$11::numeric,$12::numeric,$13)
		`, shared.NewID("srl"), id, i+1, l.DeliveryNoteLineID, strPtr(l.SalesInvoiceLineID),
			itemID, l.UomID, factor.StringFixed(9), qtyStr(qty), qtyStr(baseQty), unitCost.StringFixed(6), moneyStr(totalCost), strPtr(l.Notes)); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris retur penjualan.", err)
		}
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_return_create", "sales_return", &id, &in.BranchID, nil, map[string]any{"deliveryNoteId": in.DeliveryNoteID}, in.Reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesReturn(ctx, actor, id)
}

func (s *Service) UpdateSalesReturn(ctx context.Context, actor *auth.Actor, id string, version int, in SalesReturnInput, meta system.AuditMeta) (*SalesReturn, error) {
	if err := requirePerm(actor, "delivery_notes", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID, dnID, status string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, delivery_note_id, status, version FROM sales_return WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &dnID, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Retur penjualan tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status != "draft" {
		return nil, shared.Conflict("Retur tidak dapat diubah (versi berubah atau bukan draft).")
	}
	whID := strings.TrimSpace(in.WarehouseID)
	if whID == "" {
		whID, err = ensureDefaultQuarantineWarehouseTx(ctx, tx, branchID)
		if err != nil {
			return nil, err
		}
	}
	docDate := defaultDate(in.DocDate)
	postingDate := defaultDate(in.PostingDate)
	if _, err := tx.Exec(ctx, `
		UPDATE sales_return SET warehouse_id=$2, sales_invoice_id=$3, doc_date=$4::date, posting_date=$5::date,
		    reopen_order=$6, reason=$7, notes=$8, version=version+1, updated_at=now()
		WHERE id=$1
	`, id, whID, strPtr(in.SalesInvoiceID), docDate, postingDate, in.ReopenOrder, strings.TrimSpace(in.Reason), strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui retur penjualan.", err)
	}
	_, _ = tx.Exec(ctx, `DELETE FROM sales_return_line WHERE sales_return_id = $1`, id)
	for i, l := range in.Lines {
		qty, err := parseStrictQty(l.Qty, fmt.Sprintf("Baris %d qty", i+1))
		if err != nil || !qty.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: qty harus lebih dari 0.", i+1))
		}
		var dnBaseStr, dnRetStr, dnCostStr, dnItemID string
		err = tx.QueryRow(ctx, `SELECT item_id, base_qty::text, qty_returned_base::text, unit_cost_out::text FROM delivery_note_line WHERE id = $1 AND delivery_note_id = $2`,
			l.DeliveryNoteLineID, dnID).Scan(&dnItemID, &dnBaseStr, &dnRetStr, &dnCostStr)
		if err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: baris surat jalan tidak valid.", i+1))
		}
		itemID := strings.TrimSpace(l.ItemID)
		if itemID == "" {
			itemID = dnItemID
		}
		factor, err := resolveUomFactorTx(ctx, tx, itemID, l.UomID)
		if err != nil {
			return nil, err
		}
		baseQty := qty.Mul(factor).Round(6)
		rem := mustDec(dnBaseStr).Sub(mustDec(dnRetStr))
		if baseQty.GreaterThan(rem) {
			return nil, shared.Conflict(fmt.Sprintf("Baris %d: qty retur melebihi sisa (BR-06).", i+1))
		}
		unitCost := mustDec(dnCostStr)
		totalCost := shared.RoundMoney(baseQty.Mul(unitCost))
		_, err = tx.Exec(ctx, `
			INSERT INTO sales_return_line (
				id, sales_return_id, line_no, delivery_note_line_id, sales_invoice_line_id,
				item_id, uom_id, conversion_factor, qty, base_qty, unit_cost_in, total_cost_in, notes
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::numeric,$9::numeric,$10::numeric,$11::numeric,$12::numeric,$13)
		`, shared.NewID("srl"), id, i+1, l.DeliveryNoteLineID, strPtr(l.SalesInvoiceLineID),
			itemID, l.UomID, factor.StringFixed(9), qtyStr(qty), qtyStr(baseQty), unitCost.StringFixed(6), moneyStr(totalCost), strPtr(l.Notes))
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan ulang baris retur.", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesReturn(ctx, actor, id)
}

func (s *Service) SubmitSalesReturn(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*SalesReturn, error) {
	if err := requirePerm(actor, "delivery_notes", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)
	var branchID, status string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, status, version FROM sales_return WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Retur penjualan tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status != "draft" {
		return nil, shared.Conflict("Hanya retur draft yang dapat diajukan.")
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_return SET status='approved', version=version+1, updated_at=now() WHERE id=$1`, id); err != nil {
		return nil, shared.Internal("Gagal mengajukan retur.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesReturn(ctx, actor, id)
}

func (s *Service) PostSalesReturn(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*SalesReturn, error) {
	if err := requirePerm(actor, "delivery_notes", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID, customerID, whID, postingDate, status string
	var reopenOrder bool
	var curVer int
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, warehouse_id, posting_date::text, reopen_order, status, version
		FROM sales_return WHERE id = $1 FOR UPDATE
	`, id).Scan(&branchID, &customerID, &whID, &postingDate, &reopenOrder, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Retur penjualan tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || (status != "draft" && status != "approved") {
		return nil, shared.Conflict("Retur penjualan tidak dapat diposting.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	stockAccID, err := resolveAccountTx(ctx, tx, "inventory", "stock_account", "stock")
	if err != nil {
		return nil, err
	}
	docNumber, err := nextDocNumberTx(ctx, tx, "SR", branchID, postingDate, "SR")
	if err != nil {
		return nil, err
	}

	lrows, err := tx.Query(ctx, `
		SELECT l.id, l.delivery_note_line_id, l.item_id, COALESCE(i.item_type,'stock'),
		       l.base_qty::text, dnl.base_qty::text, dnl.qty_returned_base::text,
		       dnl.unit_cost_out::text, COALESCE(dnl.sales_order_line_id,'')
		FROM sales_return_line l
		JOIN delivery_note_line dnl ON dnl.id = l.delivery_note_line_id
		JOIN item i ON i.id = l.item_id
		WHERE l.sales_return_id = $1 ORDER BY l.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris retur penjualan.", err)
	}
	type retLine struct {
		id, dnLineID, itemID, itemType, soLineID string
		baseQty, dnBase, dnRet, unitCost         decimal.Decimal
	}
	var lines []retLine
	for lrows.Next() {
		var rl retLine
		var bq, db, dr, uc string
		if err := lrows.Scan(&rl.id, &rl.dnLineID, &rl.itemID, &rl.itemType, &bq, &db, &dr, &uc, &rl.soLineID); err == nil {
			rl.baseQty = mustDec(bq)
			rl.dnBase = mustDec(db)
			rl.dnRet = mustDec(dr)
			rl.unitCost = mustDec(uc)
			lines = append(lines, rl)
		}
	}
	lrows.Close()

	var jLines []accounting.JournalLineInput
	totalCostIn := decimal.Zero
	postingAt := parsePostingAt(postingDate)
	for _, rl := range lines {
		if rl.baseQty.GreaterThan(rl.dnBase.Sub(rl.dnRet)) {
			return nil, shared.Conflict("Jumlah retur melebihi sisa qty surat jalan (BR-06).")
		}
		lineCost := shared.RoundMoney(rl.baseQty.Mul(rl.unitCost))
		if rl.itemType == "stock" {
			vd := lineCost
			_, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
				ItemID:         rl.itemID,
				WarehouseID:    whID,
				BranchID:       branchID,
				PostingAt:      postingAt,
				PostingDate:    postingDate,
				SourceType:     "sales_return",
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
			if lineCost.IsPositive() {
				cogsAccID, err := resolveItemCogsAccountTx(ctx, tx, rl.itemID)
				if err != nil {
					return nil, err
				}
				jLines = append(jLines,
					accounting.JournalLineInput{AccountID: stockAccID, BranchID: branchID, Debit: lineCost, Memo: "Retur persediaan " + docNumber},
					accounting.JournalLineInput{AccountID: cogsAccID, BranchID: branchID, Credit: lineCost, Memo: "Pembalikan HPP " + docNumber},
				)
			}
		}
		totalCostIn = totalCostIn.Add(lineCost)
		_, _ = tx.Exec(ctx, `UPDATE sales_return_line SET unit_cost_in=$2::numeric, total_cost_in=$3::numeric WHERE id=$1`, rl.id, rl.unitCost.StringFixed(6), moneyStr(lineCost))
		_, _ = tx.Exec(ctx, `UPDATE delivery_note_line SET qty_returned_base = qty_returned_base + $2::numeric WHERE id=$1`, rl.dnLineID, qtyStr(rl.baseQty))
		if reopenOrder && rl.soLineID != "" {
			_, _ = tx.Exec(ctx, `UPDATE sales_order_line SET qty_delivered_base = GREATEST(0, qty_delivered_base - $2::numeric) WHERE id=$1`, rl.soLineID, qtyStr(rl.baseQty))
		}
	}

	var jeID *string
	if len(jLines) >= 2 {
		j, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType: "SR", DefaultPrefix: "SR", BranchID: branchID, PostingDate: postingDate,
			SourceType: "sales_return", SourceID: id, Purpose: "post",
			Memo: "Retur Penjualan " + docNumber, Lines: jLines,
		}, meta)
		if err != nil {
			return nil, err
		}
		jeID = &j
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_return SET doc_number=$2, total_cost_in=$3::numeric, journal_entry_id=$4,
		    status='posted', posted_by=$5, posted_at=now(), version=version+1, updated_at=now()
		WHERE id=$1
	`, id, docNumber, moneyStr(totalCostIn), jeID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status retur penjualan.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_return_post", "sales_return", &id, &branchID, nil, map[string]any{"docNumber": docNumber}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesReturn(ctx, actor, id)
}

func (s *Service) CancelSalesReturn(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*SalesReturn, error) {
	if err := requirePerm(actor, "delivery_notes", "cancel"); err != nil {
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

	var branchID, customerID, whID, postingDate, status string
	var reopenOrder bool
	var docNum, jeID *string
	var curVer int
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, warehouse_id, posting_date::text, reopen_order, status, version, doc_number, journal_entry_id
		FROM sales_return WHERE id = $1 FOR UPDATE
	`, id).Scan(&branchID, &customerID, &whID, &postingDate, &reopenOrder, &status, &curVer, &docNum, &jeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Retur penjualan tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status == "cancelled" {
		return nil, shared.Conflict("Retur penjualan tidak dapat dibatalkan.")
	}
	var revJEID *string
	if status == "posted" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
			return nil, err
		}
		if jeID != nil && *jeID != "" {
			rj, err := reverseJournalByIDTx(ctx, tx, actor, *jeID, "SR", branchID, postingDate, "sales_return", id, "Pembatalan retur "+ptrStr(docNum)+": "+reason, meta)
			if err != nil {
				return nil, err
			}
			revJEID = &rj
		}
		lrows, err := tx.Query(ctx, `
			SELECT l.id, l.delivery_note_line_id, l.item_id, COALESCE(i.item_type,'stock'), l.base_qty::text, COALESCE(dnl.sales_order_line_id,'')
			FROM sales_return_line l JOIN delivery_note_line dnl ON dnl.id = l.delivery_note_line_id JOIN item i ON i.id = l.item_id
			WHERE l.sales_return_id = $1
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca baris retur.", err)
		}
		type rLine struct {
			id, dnLineID, itemID, itemType, soLineID string
			baseQty                                    decimal.Decimal
		}
		var rlines []rLine
		for lrows.Next() {
			var rl rLine
			var bq string
			if err := lrows.Scan(&rl.id, &rl.dnLineID, &rl.itemID, &rl.itemType, &bq, &rl.soLineID); err == nil {
				rl.baseQty = mustDec(bq)
				rlines = append(rlines, rl)
			}
		}
		lrows.Close()
		for _, rl := range rlines {
			if rl.itemType == "stock" {
				_, err := inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
					ItemID: rl.itemID, WarehouseID: whID, BranchID: branchID,
					PostingAt: parsePostingAt(postingDate), PostingDate: postingDate,
					SourceType: "sales_return_cancel", SourceID: id, SourceLineID: rl.id,
					QtyDelta: rl.baseQty.Neg(), CustomerID: &customerID,
				})
				if err != nil {
					return nil, err
				}
			}
			_, _ = tx.Exec(ctx, `UPDATE delivery_note_line SET qty_returned_base = GREATEST(0, qty_returned_base - $2::numeric) WHERE id=$1`, rl.dnLineID, qtyStr(rl.baseQty))
			if reopenOrder && rl.soLineID != "" {
				_, _ = tx.Exec(ctx, `UPDATE sales_order_line SET qty_delivered_base = qty_delivered_base + $2::numeric WHERE id=$1`, rl.soLineID, qtyStr(rl.baseQty))
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_return SET status='cancelled', cancel_reason=$2, reversal_journal_entry_id=$3,
		    cancelled_by=$4, cancelled_at=now(), version=version+1, updated_at=now() WHERE id=$1
	`, id, reason, revJEID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan retur.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSalesReturn(ctx, actor, id)
}

// =========================================================================
// 2. Credit / Debit Notes (SAL-09, SAL-25)
// =========================================================================

type CreditNoteLineInput struct {
	ItemID      string `json:"itemId,omitempty"`
	Description string `json:"description"`
	Qty         string `json:"qty"`
	UnitPrice   string `json:"unitPrice"`
	TaxCodeID   string `json:"taxCodeId,omitempty"`
}

type CreditNoteInput struct {
	BranchID       string                `json:"branchId"`
	CustomerID     string                `json:"customerId"`
	Direction      string                `json:"direction,omitempty"` // credit | debit
	Kind           string                `json:"kind,omitempty"`      // return | price_adjustment
	SalesInvoiceID string                `json:"salesInvoiceId,omitempty"`
	SalesReturnID  string                `json:"salesReturnId,omitempty"`
	DocDate        string                `json:"docDate,omitempty"`
	PostingDate    string                `json:"postingDate,omitempty"`
	Reason         string                `json:"reason"`
	Notes          string                `json:"notes,omitempty"`
	Lines          []CreditNoteLineInput `json:"lines"`
}

type CreditNoteLine struct {
	ID                string  `json:"id"`
	LineNo            int     `json:"lineNo"`
	ItemID            *string `json:"itemId"`
	Description       string  `json:"description"`
	Qty               string  `json:"qty"`
	UnitPrice         string  `json:"unitPrice"`
	LineSubtotal      string  `json:"lineSubtotal"`
	TaxCodeID         *string `json:"taxCodeId"`
	TaxRateID         *string `json:"taxRateId"`
	TaxRatePercent    string  `json:"taxRatePercent"`
	TaxDPPNum         int     `json:"taxDppNumerator"`
	TaxDPPDen         int     `json:"taxDppDenominator"`
	TaxPriceInclusive bool    `json:"taxPriceInclusive"`
	TaxBase           string  `json:"taxBase"`
	TaxAmount         string  `json:"taxAmount"`
	LineTotal         string  `json:"lineTotal"`
}

type CreditNote struct {
	ID                     string           `json:"id"`
	DocNumber              *string          `json:"docNumber"`
	BranchID               string           `json:"branchId"`
	BranchName             string           `json:"branchName,omitempty"`
	CustomerID             string           `json:"customerId"`
	CustomerName           string           `json:"customerName,omitempty"`
	Direction              string           `json:"direction"`
	Kind                   string           `json:"kind"`
	SalesInvoiceID         *string          `json:"salesInvoiceId"`
	SalesReturnID          *string          `json:"salesReturnId"`
	DocDate                string           `json:"docDate"`
	PostingDate            string           `json:"postingDate"`
	Reason                 string           `json:"reason"`
	Subtotal               string           `json:"subtotal"`
	TaxTotal               string           `json:"taxTotal"`
	GrandTotal             string           `json:"grandTotal"`
	RefundedAmount         string           `json:"refundedAmount"`
	JournalEntryID         *string          `json:"journalEntryId"`
	ReversalJournalEntryID *string          `json:"reversalJournalEntryId"`
	Status                 string           `json:"status"`
	Version                int              `json:"version"`
	PrintCount             int              `json:"printCount"`
	Notes                  *string          `json:"notes"`
	CancelReason           *string          `json:"cancelReason"`
	CreatedBy              string           `json:"createdBy"`
	PostedBy               *string          `json:"postedBy"`
	PostedAt               *time.Time       `json:"postedAt"`
	CancelledBy            *string          `json:"cancelledBy"`
	CancelledAt            *time.Time       `json:"cancelledAt"`
	CreatedAt              time.Time        `json:"createdAt"`
	UpdatedAt              time.Time        `json:"updatedAt"`
	Lines                  []CreditNoteLine `json:"lines"`
}

func (s *Service) ListCreditNotes(ctx context.Context, actor *auth.Actor, branchID, customerID, direction, status string, limit, offset int) ([]CreditNote, int, error) {
	if err := requirePerm(actor, "invoices_payments", "view"); err != nil {
		return nil, 0, err
	}
	if branchID != "" {
		if err := requireBranch(actor, branchID); err != nil {
			return nil, 0, err
		}
	}
	limit, offset = normalizePaging(limit, offset)
	where := `WHERE cn.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if branchID != "" {
		where += fmt.Sprintf(" AND cn.branch_id = $%d", idx)
		args = append(args, branchID)
		idx++
	}
	if customerID != "" {
		where += fmt.Sprintf(" AND cn.customer_id = $%d", idx)
		args = append(args, customerID)
		idx++
	}
	if direction != "" {
		where += fmt.Sprintf(" AND cn.direction = $%d", idx)
		args = append(args, direction)
		idx++
	}
	if status != "" {
		where += fmt.Sprintf(" AND cn.status = $%d", idx)
		args = append(args, status)
		idx++
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM credit_note cn `+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung nota kredit/debit.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT cn.id, cn.doc_number, cn.branch_id, COALESCE(b.name,''), cn.customer_id, COALESCE(p.name,''),
		       cn.direction, cn.kind, cn.sales_invoice_id, cn.sales_return_id,
		       cn.doc_date::text, cn.posting_date::text, cn.reason,
		       cn.subtotal::text, cn.tax_total::text, cn.grand_total::text, cn.refunded_amount::text,
		       cn.journal_entry_id, cn.reversal_journal_entry_id, cn.status, cn.version, cn.print_count,
		       cn.notes, cn.cancel_reason, cn.created_by, cn.posted_by, cn.posted_at, cn.cancelled_by, cn.cancelled_at,
		       cn.created_at, cn.updated_at
		FROM credit_note cn
		LEFT JOIN branch b ON b.id = cn.branch_id
		LEFT JOIN party p ON p.id = cn.customer_id
		%s ORDER BY cn.posting_date DESC, cn.created_at DESC LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar nota kredit/debit.", err)
	}
	defer rows.Close()
	out := []CreditNote{}
	for rows.Next() {
		var c CreditNote
		if err := rows.Scan(&c.ID, &c.DocNumber, &c.BranchID, &c.BranchName, &c.CustomerID, &c.CustomerName,
			&c.Direction, &c.Kind, &c.SalesInvoiceID, &c.SalesReturnID,
			&c.DocDate, &c.PostingDate, &c.Reason,
			&c.Subtotal, &c.TaxTotal, &c.GrandTotal, &c.RefundedAmount,
			&c.JournalEntryID, &c.ReversalJournalEntryID, &c.Status, &c.Version, &c.PrintCount,
			&c.Notes, &c.CancelReason, &c.CreatedBy, &c.PostedBy, &c.PostedAt, &c.CancelledBy, &c.CancelledAt,
			&c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, 0, shared.Internal("Gagal memindai nota kredit/debit.", err)
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

func (s *Service) GetCreditNote(ctx context.Context, actor *auth.Actor, id string) (*CreditNote, error) {
	if err := requirePerm(actor, "invoices_payments", "view"); err != nil {
		return nil, err
	}
	var c CreditNote
	err := s.pool.QueryRow(ctx, `
		SELECT cn.id, cn.doc_number, cn.branch_id, COALESCE(b.name,''), cn.customer_id, COALESCE(p.name,''),
		       cn.direction, cn.kind, cn.sales_invoice_id, cn.sales_return_id,
		       cn.doc_date::text, cn.posting_date::text, cn.reason,
		       cn.subtotal::text, cn.tax_total::text, cn.grand_total::text, cn.refunded_amount::text,
		       cn.journal_entry_id, cn.reversal_journal_entry_id, cn.status, cn.version, cn.print_count,
		       cn.notes, cn.cancel_reason, cn.created_by, cn.posted_by, cn.posted_at, cn.cancelled_by, cn.cancelled_at,
		       cn.created_at, cn.updated_at
		FROM credit_note cn
		LEFT JOIN branch b ON b.id = cn.branch_id
		LEFT JOIN party p ON p.id = cn.customer_id
		WHERE cn.id = $1
	`, id).Scan(&c.ID, &c.DocNumber, &c.BranchID, &c.BranchName, &c.CustomerID, &c.CustomerName,
		&c.Direction, &c.Kind, &c.SalesInvoiceID, &c.SalesReturnID,
		&c.DocDate, &c.PostingDate, &c.Reason,
		&c.Subtotal, &c.TaxTotal, &c.GrandTotal, &c.RefundedAmount,
		&c.JournalEntryID, &c.ReversalJournalEntryID, &c.Status, &c.Version, &c.PrintCount,
		&c.Notes, &c.CancelReason, &c.CreatedBy, &c.PostedBy, &c.PostedAt, &c.CancelledBy, &c.CancelledAt,
		&c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Nota kredit/debit tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca nota kredit/debit.", err)
	}
	if err := requireBranch(actor, c.BranchID); err != nil {
		return nil, err
	}
	lrows, err := s.pool.Query(ctx, `
		SELECT id, line_no, item_id, description, qty::text, unit_price::text, line_subtotal::text,
		       tax_code_id, tax_rate_id, tax_rate_percent::text, tax_dpp_numerator, tax_dpp_denominator,
		       tax_price_inclusive, tax_base::text, tax_amount::text, line_total::text
		FROM credit_note_line WHERE credit_note_id = $1 ORDER BY line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris nota kredit/debit.", err)
	}
	defer lrows.Close()
	c.Lines = []CreditNoteLine{}
	for lrows.Next() {
		var l CreditNoteLine
		if err := lrows.Scan(&l.ID, &l.LineNo, &l.ItemID, &l.Description, &l.Qty, &l.UnitPrice, &l.LineSubtotal,
			&l.TaxCodeID, &l.TaxRateID, &l.TaxRatePercent, &l.TaxDPPNum, &l.TaxDPPDen,
			&l.TaxPriceInclusive, &l.TaxBase, &l.TaxAmount, &l.LineTotal); err == nil {
			c.Lines = append(c.Lines, l)
		}
	}
	return &c, nil
}

func (s *Service) CreateCreditNote(ctx context.Context, actor *auth.Actor, in CreditNoteInput, meta system.AuditMeta) (*CreditNote, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.CustomerID = strings.TrimSpace(in.CustomerID)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.BranchID == "" || in.CustomerID == "" || in.Reason == "" || len(in.Lines) == 0 {
		return nil, shared.BadRequest("Cabang, pelanggan, alasan, dan baris wajib diisi.")
	}
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	dir := strings.TrimSpace(in.Direction)
	if dir == "" {
		dir = "credit"
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "return"
	}
	if (dir != "credit" && dir != "debit") || (kind != "return" && kind != "price_adjustment") {
		return nil, shared.BadRequest("Arah/jenis nota tidak valid.")
	}
	docDate := defaultDate(in.DocDate)
	postingDate := defaultDate(in.PostingDate)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	subtotal := decimal.Zero
	taxTotal := decimal.Zero
	type compLine struct {
		in  CreditNoteLineInput
		qty decimal.Decimal
		up  decimal.Decimal
		sub decimal.Decimal
		tax taxSnapshot
	}
	var clines []compLine
	for i, l := range in.Lines {
		qty, err := parseStrictQty(l.Qty, fmt.Sprintf("Baris %d qty", i+1))
		if err != nil || !qty.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: qty harus lebih dari 0.", i+1))
		}
		up, err := shared.ParseMoney(l.UnitPrice)
		if err != nil || up.IsNegative() {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: harga satuan tidak valid.", i+1))
		}
		sub := shared.RoundMoney(qty.Mul(up))
		ts, err := computeLineTaxTx(ctx, tx, l.TaxCodeID, docDate, sub)
		if err != nil {
			return nil, err
		}
		subtotal = subtotal.Add(sub)
		taxTotal = taxTotal.Add(ts.TaxAmount)
		clines = append(clines, compLine{in: l, qty: qty, up: up, sub: sub, tax: ts})
	}
	grandTotal := subtotal.Add(taxTotal)
	id := shared.NewID("cn")
	if _, err := tx.Exec(ctx, `
		INSERT INTO credit_note (
			id, branch_id, customer_id, direction, kind, sales_invoice_id, sales_return_id,
			doc_date, posting_date, reason, subtotal, tax_total, grand_total, notes, status, version, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::date,$9::date,$10,$11::numeric,$12::numeric,$13::numeric,$14,'draft',1,$15)
	`, id, in.BranchID, in.CustomerID, dir, kind, strPtr(in.SalesInvoiceID), strPtr(in.SalesReturnID),
		docDate, postingDate, in.Reason, moneyStr(subtotal), moneyStr(taxTotal), moneyStr(grandTotal), strPtr(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan nota kredit/debit.", err)
	}
	for i, cl := range clines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO credit_note_line (
				id, credit_note_id, line_no, item_id, description, qty, unit_price, line_subtotal,
				tax_code_id, tax_rate_id, tax_rate_percent, tax_dpp_numerator, tax_dpp_denominator,
				tax_price_inclusive, tax_base, tax_amount, line_total
			) VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::numeric,$8::numeric,$9,$10,$11::numeric,$12,$13,$14,$15::numeric,$16::numeric,$17::numeric)
		`, shared.NewID("cnl"), id, i+1, strPtr(cl.in.ItemID), cl.in.Description, qtyStr(cl.qty), cl.up.StringFixed(6), moneyStr(cl.sub),
			strPtr(cl.tax.TaxCodeID), strPtr(cl.tax.TaxRateID), cl.tax.RatePercent.StringFixed(4), cl.tax.DPPNum, cl.tax.DPPDen,
			cl.tax.PriceInclusive, moneyStr(cl.tax.TaxBase), moneyStr(cl.tax.TaxAmount), moneyStr(cl.tax.LineTotal)); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris nota kredit/debit.", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCreditNote(ctx, actor, id)
}

func (s *Service) UpdateCreditNote(ctx context.Context, actor *auth.Actor, id string, version int, in CreditNoteInput, meta system.AuditMeta) (*CreditNote, error) {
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
	err = tx.QueryRow(ctx, `SELECT branch_id, status, version FROM credit_note WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Nota kredit/debit tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status != "draft" {
		return nil, shared.Conflict("Hanya nota draft yang dapat diubah.")
	}
	docDate := defaultDate(in.DocDate)
	postingDate := defaultDate(in.PostingDate)
	subtotal := decimal.Zero
	taxTotal := decimal.Zero
	type compLine struct {
		in  CreditNoteLineInput
		qty decimal.Decimal
		up  decimal.Decimal
		sub decimal.Decimal
		tax taxSnapshot
	}
	var clines []compLine
	for i, l := range in.Lines {
		qty, err := parseStrictQty(l.Qty, fmt.Sprintf("Baris %d qty", i+1))
		if err != nil || !qty.IsPositive() {
			return nil, shared.BadRequest("Qty harus lebih dari 0.")
		}
		up, err := shared.ParseMoney(l.UnitPrice)
		if err != nil || up.IsNegative() {
			return nil, shared.BadRequest("Harga satuan tidak valid.")
		}
		sub := shared.RoundMoney(qty.Mul(up))
		ts, err := computeLineTaxTx(ctx, tx, l.TaxCodeID, docDate, sub)
		if err != nil {
			return nil, err
		}
		subtotal = subtotal.Add(sub)
		taxTotal = taxTotal.Add(ts.TaxAmount)
		clines = append(clines, compLine{in: l, qty: qty, up: up, sub: sub, tax: ts})
	}
	grandTotal := subtotal.Add(taxTotal)
	_, _ = tx.Exec(ctx, `
		UPDATE credit_note SET reason=$2, notes=$3, doc_date=$4::date, posting_date=$5::date,
		    subtotal=$6::numeric, tax_total=$7::numeric, grand_total=$8::numeric, version=version+1, updated_at=now()
		WHERE id=$1
	`, id, strings.TrimSpace(in.Reason), strPtr(in.Notes), docDate, postingDate, moneyStr(subtotal), moneyStr(taxTotal), moneyStr(grandTotal))
	_, _ = tx.Exec(ctx, `DELETE FROM credit_note_line WHERE credit_note_id = $1`, id)
	for i, cl := range clines {
		_, _ = tx.Exec(ctx, `
			INSERT INTO credit_note_line (
				id, credit_note_id, line_no, item_id, description, qty, unit_price, line_subtotal,
				tax_code_id, tax_rate_id, tax_rate_percent, tax_dpp_numerator, tax_dpp_denominator,
				tax_price_inclusive, tax_base, tax_amount, line_total
			) VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::numeric,$8::numeric,$9,$10,$11::numeric,$12,$13,$14,$15::numeric,$16::numeric,$17::numeric)
		`, shared.NewID("cnl"), id, i+1, strPtr(cl.in.ItemID), cl.in.Description, qtyStr(cl.qty), cl.up.StringFixed(6), moneyStr(cl.sub),
			strPtr(cl.tax.TaxCodeID), strPtr(cl.tax.TaxRateID), cl.tax.RatePercent.StringFixed(4), cl.tax.DPPNum, cl.tax.DPPDen,
			cl.tax.PriceInclusive, moneyStr(cl.tax.TaxBase), moneyStr(cl.tax.TaxAmount), moneyStr(cl.tax.LineTotal))
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCreditNote(ctx, actor, id)
}

func (s *Service) SubmitCreditNote(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*CreditNote, error) {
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
	err = tx.QueryRow(ctx, `SELECT branch_id, status, version FROM credit_note WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Nota tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status != "draft" {
		return nil, shared.Conflict("Hanya nota draft yang dapat diajukan.")
	}
	_, _ = tx.Exec(ctx, `UPDATE credit_note SET status='approved', version=version+1, updated_at=now() WHERE id=$1`, id)
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCreditNote(ctx, actor, id)
}

func (s *Service) PostCreditNote(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*CreditNote, error) {
	if err := requirePerm(actor, "invoices_payments", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID, customerID, direction, postingDate, status, subStr, taxStr, grandStr string
	var invID *string
	var curVer int
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, direction, sales_invoice_id, posting_date::text, status, version,
		       subtotal::text, tax_total::text, grand_total::text
		FROM credit_note WHERE id = $1 FOR UPDATE
	`, id).Scan(&branchID, &customerID, &direction, &invID, &postingDate, &status, &curVer, &subStr, &taxStr, &grandStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Nota kredit/debit tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || (status != "draft" && status != "approved") {
		return nil, shared.Conflict("Nota kredit/debit tidak dapat diposting.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	arAccID, err := resolveAccountTx(ctx, tx, "sales", "receivable_account", "receivable")
	if err != nil {
		return nil, err
	}
	revAccID, err := resolveAccountTx(ctx, tx, "sales", "revenue_account", "revenue")
	if err != nil {
		return nil, err
	}
	sub := mustDec(subStr)
	tax := mustDec(taxStr)
	grand := mustDec(grandStr)
	prefix := "CN"
	if direction == "debit" {
		prefix = "DN"
	}
	docNumber, err := nextDocNumberTx(ctx, tx, prefix, branchID, postingDate, prefix)
	if err != nil {
		return nil, err
	}

	var jLines []accounting.JournalLineInput
	if direction == "credit" {
		if sub.IsPositive() {
			jLines = append(jLines, accounting.JournalLineInput{AccountID: revAccID, BranchID: branchID, Debit: sub, Memo: "Retur/koreksi penjualan " + docNumber})
		}
		if tax.IsPositive() {
			taxAccID, err := resolveAccountTx(ctx, tx, "sales", "tax_output_account", "tax_output")
			if err != nil {
				return nil, err
			}
			jLines = append(jLines, accounting.JournalLineInput{AccountID: taxAccID, BranchID: branchID, Debit: tax, Memo: "Koreksi PPN Keluaran " + docNumber})
		}
		jLines = append(jLines, accounting.JournalLineInput{AccountID: arAccID, BranchID: branchID, PartyID: customerID, Credit: grand, Memo: "Nota kredit " + docNumber})
	} else {
		jLines = append(jLines, accounting.JournalLineInput{AccountID: arAccID, BranchID: branchID, PartyID: customerID, Debit: grand, Memo: "Nota debit " + docNumber})
		if sub.IsPositive() {
			jLines = append(jLines, accounting.JournalLineInput{AccountID: revAccID, BranchID: branchID, Credit: sub, Memo: "Penyesuaian penjualan " + docNumber})
		}
		if tax.IsPositive() {
			taxAccID, err := resolveAccountTx(ctx, tx, "sales", "tax_output_account", "tax_output")
			if err != nil {
				return nil, err
			}
			jLines = append(jLines, accounting.JournalLineInput{AccountID: taxAccID, BranchID: branchID, Credit: tax, Memo: "PPN Keluaran " + docNumber})
		}
	}

	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: prefix, DefaultPrefix: prefix, BranchID: branchID, PostingDate: postingDate,
		SourceType: "credit_note", SourceID: id, Purpose: "post", Memo: "Nota " + docNumber, Lines: jLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	oiAmt := grand
	if direction == "credit" {
		oiAmt = grand.Neg()
	}
	targetType := "credit_note"
	targetID := id
	if invID != nil && *invID != "" {
		targetType = "sales_invoice"
		targetID = *invID
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{{
		Kind: "receivable", PartyID: customerID, AccountID: arAccID, BranchID: branchID,
		SourceType: "credit_note", SourceID: id, TargetType: targetType, TargetID: targetID,
		Currency: "IDR", Amount: oiAmt, AmountCurrency: oiAmt, PostingDate: postingDate, JournalEntryID: jeID,
	}}); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE credit_note SET doc_number=$2, journal_entry_id=$3, status='posted',
		    posted_by=$4, posted_at=now(), version=version+1, updated_at=now() WHERE id=$1
	`, id, docNumber, jeID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status nota.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCreditNote(ctx, actor, id)
}

func (s *Service) CancelCreditNote(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*CreditNote, error) {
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
	var branchID, direction, postingDate, status string
	var docNum, jeID *string
	var curVer int
	err = tx.QueryRow(ctx, `
		SELECT branch_id, direction, posting_date::text, status, version, doc_number, journal_entry_id
		FROM credit_note WHERE id = $1 FOR UPDATE
	`, id).Scan(&branchID, &direction, &postingDate, &status, &curVer, &docNum, &jeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Nota tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status == "cancelled" {
		return nil, shared.Conflict("Nota tidak dapat dibatalkan.")
	}
	var revJEID *string
	if status == "posted" && jeID != nil && *jeID != "" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
			return nil, err
		}
		prefix := "CN"
		if direction == "debit" {
			prefix = "DN"
		}
		rj, err := reverseJournalByIDTx(ctx, tx, actor, *jeID, prefix, branchID, postingDate, "credit_note", id, "Pembatalan "+ptrStr(docNum)+": "+reason, meta)
		if err != nil {
			return nil, err
		}
		revJEID = &rj
		oiRows, _ := tx.Query(ctx, `SELECT id, kind, party_id, account_id, target_type, target_id, amount::text FROM open_item_entry WHERE source_type='credit_note' AND source_id=$1`, id)
		var revItems []accounting.OpenItemInput
		for oiRows.Next() {
			var oiID, k, p, a, tt, ti, as string
			if err := oiRows.Scan(&oiID, &k, &p, &a, &tt, &ti, &as); err == nil {
				amt := mustDec(as).Neg()
				revItems = append(revItems, accounting.OpenItemInput{
					Kind: k, PartyID: p, AccountID: a, BranchID: branchID,
					SourceType: "credit_note_cancel", SourceID: id, TargetType: tt, TargetID: ti,
					Currency: "IDR", Amount: amt, AmountCurrency: amt, PostingDate: postingDate, JournalEntryID: rj, ReversesID: oiID,
				})
			}
		}
		oiRows.Close()
		if len(revItems) > 0 {
			if err := accounting.PostOpenItemsTx(ctx, tx, actor, revItems); err != nil {
				return nil, err
			}
		}
	}
	_, _ = tx.Exec(ctx, `UPDATE credit_note SET status='cancelled', cancel_reason=$2, reversal_journal_entry_id=$3, cancelled_by=$4, cancelled_at=now(), version=version+1, updated_at=now() WHERE id=$1`,
		id, reason, revJEID, actor.ID)
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCreditNote(ctx, actor, id)
}

func (s *Service) AllocateCreditNote(ctx context.Context, actor *auth.Actor, id string, version int, allocations []ReceiptAllocationInput, meta system.AuditMeta) (*CreditNote, error) {
	if err := requirePerm(actor, "invoices_payments", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)
	var branchID, customerID, status, direction, grandStr, refStr string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, customer_id, status, direction, version, grand_total::text, refunded_amount::text FROM credit_note WHERE id=$1 FOR UPDATE`, id).
		Scan(&branchID, &customerID, &status, &direction, &curVer, &grandStr, &refStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Nota kredit tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status != "posted" || direction != "credit" {
		return nil, shared.Conflict("Hanya nota kredit yang sudah diposting yang dapat dialokasikan.")
	}
	var usedStr string
	_ = tx.QueryRow(ctx, `SELECT COALESCE(sum(amount),0)::text FROM credit_note_allocation WHERE credit_note_id=$1 AND status='aktif'`, id).Scan(&usedStr)
	avail := mustDec(grandStr).Sub(mustDec(refStr)).Sub(mustDec(usedStr))
	arAccID, err := resolveAccountTx(ctx, tx, "sales", "receivable_account", "receivable")
	if err != nil {
		return nil, err
	}
	allocDate := time.Now().UTC().Format("2006-01-02")
	var jeID string
	_ = tx.QueryRow(ctx, `SELECT COALESCE(journal_entry_id,'') FROM credit_note WHERE id=$1`, id).Scan(&jeID)
	for _, a := range allocations {
		amt, err := shared.ParseMoney(a.Amount)
		if err != nil || !amt.IsPositive() {
			return nil, shared.BadRequest("Jumlah alokasi tidak valid.")
		}
		if amt.GreaterThan(avail) {
			return nil, shared.Conflict("Jumlah alokasi melebihi sisa nota kredit.")
		}
		avail = avail.Sub(amt)
		_, _ = tx.Exec(ctx, `INSERT INTO credit_note_allocation (id, credit_note_id, invoice_id, amount, status, created_by) VALUES ($1,$2,$3,$4::numeric,'aktif',$5)`,
			shared.NewID("cna"), id, a.InvoiceID, moneyStr(amt), actor.ID)
		_ = accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{
			{Kind: "receivable", PartyID: customerID, AccountID: arAccID, BranchID: branchID, SourceType: "credit_note_alloc", SourceID: id, TargetType: "credit_note", TargetID: id, Currency: "IDR", Amount: amt, AmountCurrency: amt, PostingDate: allocDate, JournalEntryID: jeID},
			{Kind: "receivable", PartyID: customerID, AccountID: arAccID, BranchID: branchID, SourceType: "credit_note_alloc", SourceID: id, TargetType: "sales_invoice", TargetID: a.InvoiceID, Currency: "IDR", Amount: amt.Neg(), AmountCurrency: amt.Neg(), PostingDate: allocDate, JournalEntryID: jeID},
		})
	}
	_, _ = tx.Exec(ctx, `UPDATE credit_note SET version=version+1, updated_at=now() WHERE id=$1`, id)
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCreditNote(ctx, actor, id)
}

func (s *Service) RefundCreditNote(ctx context.Context, actor *auth.Actor, id string, version int, bankAccountID, postingDate, amountStr, reason string, meta system.AuditMeta) (*CreditNote, error) {
	if err := requirePerm(actor, "invoices_payments", "post"); err != nil {
		return nil, err
	}
	amt, err := shared.ParseMoney(amountStr)
	if err != nil || !amt.IsPositive() {
		return nil, shared.BadRequest("Jumlah refund harus lebih dari 0.")
	}
	postingDate = defaultDate(postingDate)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)
	var branchID, customerID, status, direction, grandStr, refStr string
	var docNum *string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, customer_id, status, direction, version, grand_total::text, refunded_amount::text, doc_number FROM credit_note WHERE id=$1 FOR UPDATE`, id).
		Scan(&branchID, &customerID, &status, &direction, &curVer, &grandStr, &refStr, &docNum)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Nota kredit tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status != "posted" || direction != "credit" {
		return nil, shared.Conflict("Hanya nota kredit terposting yang dapat direfund.")
	}
	rem := mustDec(grandStr).Sub(mustDec(refStr))
	if amt.GreaterThan(rem) {
		return nil, shared.Conflict("Jumlah refund melebihi sisa nota kredit.")
	}
	var bankGLAccID string
	if err := tx.QueryRow(ctx, `SELECT account_id FROM bank_account WHERE id=$1`, bankAccountID).Scan(&bankGLAccID); err != nil {
		return nil, shared.BadRequest("Rekening bank tidak ditemukan.")
	}
	arAccID, err := resolveAccountTx(ctx, tx, "sales", "receivable_account", "receivable")
	if err != nil {
		return nil, err
	}
	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "CN", DefaultPrefix: "CN", BranchID: branchID, PostingDate: postingDate,
		SourceType: "credit_note_refund", SourceID: id, Purpose: "refund",
		Memo: "Refund nota kredit " + ptrStr(docNum) + ": " + reason,
		Lines: []accounting.JournalLineInput{
			{AccountID: arAccID, BranchID: branchID, PartyID: customerID, Debit: amt, Memo: "Refund pelanggan"},
			{AccountID: bankGLAccID, BranchID: branchID, Credit: amt, Memo: "Keluar kas/bank refund"},
		},
	}, meta)
	if err != nil {
		return nil, err
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{{
		Kind: "receivable", PartyID: customerID, AccountID: arAccID, BranchID: branchID,
		SourceType: "credit_note_refund", SourceID: id, TargetType: "credit_note", TargetID: id,
		Currency: "IDR", Amount: amt, AmountCurrency: amt, PostingDate: postingDate, JournalEntryID: jeID,
	}}); err != nil {
		return nil, err
	}
	_, _ = tx.Exec(ctx, `UPDATE credit_note SET refunded_amount = refunded_amount + $2::numeric, version=version+1, updated_at=now() WHERE id=$1`, id, moneyStr(amt))
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCreditNote(ctx, actor, id)
}

// =========================================================================
// 3. AR/AP Offsets & Small Difference Write-offs (FIN-24)
// =========================================================================

type ArApOffsetInput struct {
	BranchID         string `json:"branchId"`
	PartyID          string `json:"partyId"`
	Kind             string `json:"kind"` // offset | small_diff
	PostingDate      string `json:"postingDate,omitempty"`
	ArDocType        string `json:"arDocType,omitempty"`
	ArDocID          string `json:"arDocId,omitempty"`
	ApDocType        string `json:"apDocType,omitempty"`
	ApDocID          string `json:"apDocId,omitempty"`
	Amount           string `json:"amount"`
	WriteOffAccountID string `json:"writeOffAccountId,omitempty"`
	Reason           string `json:"reason"`
}

type ArApOffset struct {
	ID                     string     `json:"id"`
	DocNumber              *string    `json:"docNumber"`
	BranchID               string     `json:"branchId"`
	BranchName             string     `json:"branchName,omitempty"`
	PartyID                string     `json:"partyId"`
	PartyName              string     `json:"partyName,omitempty"`
	Kind                   string     `json:"kind"`
	PostingDate            string     `json:"postingDate"`
	ArDocType              *string    `json:"arDocType"`
	ArDocID                *string    `json:"arDocId"`
	ApDocType              *string    `json:"apDocType"`
	ApDocID                *string    `json:"apDocId"`
	Amount                 string     `json:"amount"`
	WriteOffAccountID      *string    `json:"writeOffAccountId"`
	Reason                 string     `json:"reason"`
	JournalEntryID         *string    `json:"journalEntryId"`
	ReversalJournalEntryID *string    `json:"reversalJournalEntryId"`
	Status                 string     `json:"status"`
	Version                int        `json:"version"`
	CancelReason           *string    `json:"cancelReason"`
	CreatedBy              string     `json:"createdBy"`
	PostedBy               *string    `json:"postedBy"`
	PostedAt               *time.Time `json:"postedAt"`
	CancelledBy            *string    `json:"cancelledBy"`
	CancelledAt            *time.Time `json:"cancelledAt"`
	CreatedAt              time.Time  `json:"createdAt"`
	UpdatedAt              time.Time  `json:"updatedAt"`
}

func (s *Service) ListArApOffsets(ctx context.Context, actor *auth.Actor, branchID, partyID, kind, status string, limit, offset int) ([]ArApOffset, int, error) {
	if err := requirePerm(actor, "invoices_payments", "view"); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := `WHERE o.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if branchID != "" {
		where += fmt.Sprintf(" AND o.branch_id = $%d", idx)
		args = append(args, branchID)
		idx++
	}
	if partyID != "" {
		where += fmt.Sprintf(" AND o.party_id = $%d", idx)
		args = append(args, partyID)
		idx++
	}
	if kind != "" {
		where += fmt.Sprintf(" AND o.kind = $%d", idx)
		args = append(args, kind)
		idx++
	}
	if status != "" {
		where += fmt.Sprintf(" AND o.status = $%d", idx)
		args = append(args, status)
		idx++
	}
	var total int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM ar_ap_offset o `+where, args...).Scan(&total)
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT o.id, o.doc_number, o.branch_id, COALESCE(b.name,''), o.party_id, COALESCE(p.name,''),
		       o.kind, o.posting_date::text, o.ar_doc_type, o.ar_doc_id, o.ap_doc_type, o.ap_doc_id,
		       o.amount::text, o.write_off_account_id, o.reason, o.journal_entry_id, o.reversal_journal_entry_id,
		       o.status, o.version, o.cancel_reason, o.created_by, o.posted_by, o.posted_at,
		       o.cancelled_by, o.cancelled_at, o.created_at, o.updated_at
		FROM ar_ap_offset o
		LEFT JOIN branch b ON b.id = o.branch_id
		LEFT JOIN party p ON p.id = o.party_id
		%s ORDER BY o.posting_date DESC, o.created_at DESC LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar kompensasi AR/AP.", err)
	}
	defer rows.Close()
	out := []ArApOffset{}
	for rows.Next() {
		var r ArApOffset
		if err := rows.Scan(&r.ID, &r.DocNumber, &r.BranchID, &r.BranchName, &r.PartyID, &r.PartyName,
			&r.Kind, &r.PostingDate, &r.ArDocType, &r.ArDocID, &r.ApDocType, &r.ApDocID,
			&r.Amount, &r.WriteOffAccountID, &r.Reason, &r.JournalEntryID, &r.ReversalJournalEntryID,
			&r.Status, &r.Version, &r.CancelReason, &r.CreatedBy, &r.PostedBy, &r.PostedAt,
			&r.CancelledBy, &r.CancelledAt, &r.CreatedAt, &r.UpdatedAt); err == nil {
			out = append(out, r)
		}
	}
	return out, total, nil
}

func (s *Service) GetArApOffset(ctx context.Context, actor *auth.Actor, id string) (*ArApOffset, error) {
	if err := requirePerm(actor, "invoices_payments", "view"); err != nil {
		return nil, err
	}
	var r ArApOffset
	err := s.pool.QueryRow(ctx, `
		SELECT o.id, o.doc_number, o.branch_id, COALESCE(b.name,''), o.party_id, COALESCE(p.name,''),
		       o.kind, o.posting_date::text, o.ar_doc_type, o.ar_doc_id, o.ap_doc_type, o.ap_doc_id,
		       o.amount::text, o.write_off_account_id, o.reason, o.journal_entry_id, o.reversal_journal_entry_id,
		       o.status, o.version, o.cancel_reason, o.created_by, o.posted_by, o.posted_at,
		       o.cancelled_by, o.cancelled_at, o.created_at, o.updated_at
		FROM ar_ap_offset o
		LEFT JOIN branch b ON b.id = o.branch_id
		LEFT JOIN party p ON p.id = o.party_id
		WHERE o.id = $1
	`, id).Scan(&r.ID, &r.DocNumber, &r.BranchID, &r.BranchName, &r.PartyID, &r.PartyName,
		&r.Kind, &r.PostingDate, &r.ArDocType, &r.ArDocID, &r.ApDocType, &r.ApDocID,
		&r.Amount, &r.WriteOffAccountID, &r.Reason, &r.JournalEntryID, &r.ReversalJournalEntryID,
		&r.Status, &r.Version, &r.CancelReason, &r.CreatedBy, &r.PostedBy, &r.PostedAt,
		&r.CancelledBy, &r.CancelledAt, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Kompensasi AR/AP tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca kompensasi AR/AP.", err)
	}
	if err := requireBranch(actor, r.BranchID); err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Service) CreateArApOffset(ctx context.Context, actor *auth.Actor, in ArApOffsetInput, meta system.AuditMeta) (*ArApOffset, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.PartyID = strings.TrimSpace(in.PartyID)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.BranchID == "" || in.PartyID == "" || in.Reason == "" || (in.Kind != "offset" && in.Kind != "small_diff") {
		return nil, shared.BadRequest("Cabang, pihak, jenis (offset/small_diff), dan alasan wajib diisi.")
	}
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	amt, err := shared.ParseMoney(in.Amount)
	if err != nil || !amt.IsPositive() {
		return nil, shared.BadRequest("Jumlah kompensasi harus lebih dari 0.")
	}
	postingDate := defaultDate(in.PostingDate)
	id := shared.NewID("aao")
	arType := strings.TrimSpace(in.ArDocType)
	if arType == "" && in.ArDocID != "" {
		arType = "sales_invoice"
	}
	apType := strings.TrimSpace(in.ApDocType)
	if apType == "" && in.ApDocID != "" {
		apType = "vendor_bill"
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO ar_ap_offset (
			id, branch_id, party_id, kind, posting_date,
			ar_doc_type, ar_doc_id, ap_doc_type, ap_doc_id,
			amount, write_off_account_id, reason, status, version, created_by
		) VALUES ($1,$2,$3,$4,$5::date,$6,$7,$8,$9,$10::numeric,$11,$12,'draft',1,$13)
	`, id, in.BranchID, in.PartyID, in.Kind, postingDate,
		strPtr(arType), strPtr(in.ArDocID), strPtr(apType), strPtr(in.ApDocID),
		moneyStr(amt), strPtr(in.WriteOffAccountID), in.Reason, actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan kompensasi AR/AP.", err)
	}
	return s.GetArApOffset(ctx, actor, id)
}

func (s *Service) UpdateArApOffset(ctx context.Context, actor *auth.Actor, id string, version int, in ArApOffsetInput, meta system.AuditMeta) (*ArApOffset, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	amt, err := shared.ParseMoney(in.Amount)
	if err != nil || !amt.IsPositive() {
		return nil, shared.BadRequest("Jumlah harus lebih dari 0.")
	}
	var branchID, status string
	var curVer int
	err = s.pool.QueryRow(ctx, `SELECT branch_id, status, version FROM ar_ap_offset WHERE id=$1`, id).Scan(&branchID, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Kompensasi AR/AP tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status != "draft" {
		return nil, shared.Conflict("Hanya draft yang dapat diubah.")
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE ar_ap_offset SET posting_date=$2::date, ar_doc_id=$3, ap_doc_id=$4,
		    amount=$5::numeric, write_off_account_id=$6, reason=$7, version=version+1, updated_at=now() WHERE id=$1
	`, id, defaultDate(in.PostingDate), strPtr(in.ArDocID), strPtr(in.ApDocID), moneyStr(amt), strPtr(in.WriteOffAccountID), strings.TrimSpace(in.Reason))
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui kompensasi AR/AP.", err)
	}
	return s.GetArApOffset(ctx, actor, id)
}

func (s *Service) SubmitArApOffset(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*ArApOffset, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	var branchID, status string
	var curVer int
	err := s.pool.QueryRow(ctx, `SELECT branch_id, status, version FROM ar_ap_offset WHERE id=$1`, id).Scan(&branchID, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Kompensasi AR/AP tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status != "draft" {
		return nil, shared.Conflict("Hanya draft yang dapat diajukan.")
	}
	_, _ = s.pool.Exec(ctx, `UPDATE ar_ap_offset SET status='approved', version=version+1, updated_at=now() WHERE id=$1`, id)
	return s.GetArApOffset(ctx, actor, id)
}

func (s *Service) PostArApOffset(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*ArApOffset, error) {
	if err := requirePerm(actor, "invoices_payments", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID, partyID, kind, postingDate, status, amtStr string
	var arDocType, arDocID, apDocType, apDocID, woAccID *string
	var curVer int
	err = tx.QueryRow(ctx, `
		SELECT branch_id, party_id, kind, posting_date::text, status, version, amount::text,
		       ar_doc_type, ar_doc_id, ap_doc_type, ap_doc_id, write_off_account_id
		FROM ar_ap_offset WHERE id=$1 FOR UPDATE
	`, id).Scan(&branchID, &partyID, &kind, &postingDate, &status, &curVer, &amtStr, &arDocType, &arDocID, &apDocType, &apDocID, &woAccID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Kompensasi AR/AP tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || (status != "draft" && status != "approved") {
		return nil, shared.Conflict("Kompensasi AR/AP tidak dapat diposting.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}
	amt := mustDec(amtStr)
	arAccID, err := resolveAccountTx(ctx, tx, "sales", "receivable_account", "receivable")
	if err != nil {
		return nil, err
	}
	docNumber, err := nextDocNumberTx(ctx, tx, "OFF", branchID, postingDate, "OFF")
	if err != nil {
		return nil, err
	}

	var jLines []accounting.JournalLineInput
	var oiItems []accounting.OpenItemInput
	var apAccID string
	if kind == "offset" {
		apAccID, err = resolveAccountTx(ctx, tx, "purchasing", "payable_account", "payable")
		if err != nil {
			return nil, err
		}
		jLines = []accounting.JournalLineInput{
			{AccountID: apAccID, BranchID: branchID, PartyID: partyID, Debit: amt, Memo: "Kompensasi utang " + docNumber},
			{AccountID: arAccID, BranchID: branchID, PartyID: partyID, Credit: amt, Memo: "Kompensasi piutang " + docNumber},
		}
	} else {
		expAcc := ptrStr(woAccID)
		if expAcc == "" {
			expAcc, err = resolveAccountTx(ctx, tx, "sales", "write_off_account", "expense")
			if err != nil {
				return nil, err
			}
		}
		jLines = []accounting.JournalLineInput{
			{AccountID: expAcc, BranchID: branchID, Debit: amt, Memo: "Penghapusan selisih kecil " + docNumber},
			{AccountID: arAccID, BranchID: branchID, PartyID: partyID, Credit: amt, Memo: "Pengurangan piutang " + docNumber},
		}
	}
	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "OFF", DefaultPrefix: "OFF", BranchID: branchID, PostingDate: postingDate,
		SourceType: "ar_ap_offset", SourceID: id, Purpose: "post", Memo: "Kompensasi AR/AP " + docNumber, Lines: jLines,
	}, meta)
	if err != nil {
		return nil, err
	}
	arTT := ptrStr(arDocType)
	if arTT == "" {
		arTT = "sales_invoice"
	}
	arTI := ptrStr(arDocID)
	if arTI == "" {
		arTI = id
	}
	oiItems = append(oiItems, accounting.OpenItemInput{
		Kind: "receivable", PartyID: partyID, AccountID: arAccID, BranchID: branchID,
		SourceType: "ar_ap_offset", SourceID: id, TargetType: arTT, TargetID: arTI,
		Currency: "IDR", Amount: amt.Neg(), AmountCurrency: amt.Neg(), PostingDate: postingDate, JournalEntryID: jeID,
	})
	if kind == "offset" {
		apTT := ptrStr(apDocType)
		if apTT == "" {
			apTT = "vendor_bill"
		}
		apTI := ptrStr(apDocID)
		if apTI == "" {
			apTI = id
		}
		oiItems = append(oiItems, accounting.OpenItemInput{
			Kind: "payable", PartyID: partyID, AccountID: apAccID, BranchID: branchID,
			SourceType: "ar_ap_offset", SourceID: id, TargetType: apTT, TargetID: apTI,
			Currency: "IDR", Amount: amt.Neg(), AmountCurrency: amt.Neg(), PostingDate: postingDate, JournalEntryID: jeID,
		})
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, oiItems); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE ar_ap_offset SET doc_number=$2, journal_entry_id=$3, status='posted',
		    posted_by=$4, posted_at=now(), version=version+1, updated_at=now() WHERE id=$1
	`, id, docNumber, jeID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status kompensasi AR/AP.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetArApOffset(ctx, actor, id)
}

func (s *Service) CancelArApOffset(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*ArApOffset, error) {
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
	var branchID, postingDate, status string
	var docNum, jeID *string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, posting_date::text, status, version, doc_number, journal_entry_id FROM ar_ap_offset WHERE id=$1 FOR UPDATE`, id).
		Scan(&branchID, &postingDate, &status, &curVer, &docNum, &jeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Kompensasi AR/AP tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version || status == "cancelled" {
		return nil, shared.Conflict("Kompensasi AR/AP tidak dapat dibatalkan.")
	}
	var revJEID *string
	if status == "posted" && jeID != nil && *jeID != "" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
			return nil, err
		}
		rj, err := reverseJournalByIDTx(ctx, tx, actor, *jeID, "OFF", branchID, postingDate, "ar_ap_offset", id, "Pembatalan "+ptrStr(docNum)+": "+reason, meta)
		if err != nil {
			return nil, err
		}
		revJEID = &rj
		oiRows, _ := tx.Query(ctx, `SELECT id, kind, party_id, account_id, target_type, target_id, amount::text FROM open_item_entry WHERE source_type='ar_ap_offset' AND source_id=$1`, id)
		var revItems []accounting.OpenItemInput
		for oiRows.Next() {
			var oiID, k, p, a, tt, ti, as string
			if err := oiRows.Scan(&oiID, &k, &p, &a, &tt, &ti, &as); err == nil {
				amt := mustDec(as).Neg()
				revItems = append(revItems, accounting.OpenItemInput{
					Kind: k, PartyID: p, AccountID: a, BranchID: branchID,
					SourceType: "ar_ap_offset_cancel", SourceID: id, TargetType: tt, TargetID: ti,
					Currency: "IDR", Amount: amt, AmountCurrency: amt, PostingDate: postingDate, JournalEntryID: rj, ReversesID: oiID,
				})
			}
		}
		oiRows.Close()
		if len(revItems) > 0 {
			if err := accounting.PostOpenItemsTx(ctx, tx, actor, revItems); err != nil {
				return nil, err
			}
		}
	}
	_, _ = tx.Exec(ctx, `UPDATE ar_ap_offset SET status='cancelled', cancel_reason=$2, reversal_journal_entry_id=$3, cancelled_by=$4, cancelled_at=now(), version=version+1, updated_at=now() WHERE id=$1`,
		id, reason, revJEID, actor.ID)
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetArApOffset(ctx, actor, id)
}
