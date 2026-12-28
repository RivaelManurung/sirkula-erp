package inventory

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

// =========================================================================
// INV-24: Batch & Serial Traceability, Recall Hold (AC-18, AC-45)
// =========================================================================

// TraceSupplierInfo holds summary supplier details for traceability.
type TraceSupplierInfo struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// TraceGoodsReceiptInfo holds origin goods receipt details for a batch.
type TraceGoodsReceiptInfo struct {
	ID          string  `json:"id"`
	Number      *string `json:"number"`
	BranchID    string  `json:"branchId"`
	DocDate     string  `json:"docDate"`
	PostingDate string  `json:"postingDate"`
	VendorID    string  `json:"vendorId"`
	VendorName  string  `json:"vendorName"`
	Status      string  `json:"status"`
}

// TraceMovementRow represents a single stock_ledger entry in a trace timeline.
type TraceMovementRow struct {
	ID            string    `json:"id"`
	ItemID        string    `json:"itemId"`
	WarehouseID   string    `json:"warehouseId"`
	WarehouseCode string    `json:"warehouseCode"`
	WarehouseName string    `json:"warehouseName"`
	BranchID      string    `json:"branchId"`
	PostingAt     time.Time `json:"postingAt"`
	PostingDate   string    `json:"postingDate"`
	Seq           int64     `json:"seq"`
	SourceType    string    `json:"sourceType"`
	SourceID      string    `json:"sourceId"`
	SourceLineID  string    `json:"sourceLineId"`
	QtyDelta      string    `json:"qtyDelta"`
	UnitCost      string    `json:"unitCost,omitempty"`
	ValueDelta    string    `json:"valueDelta,omitempty"`
	BatchID       *string   `json:"batchId,omitempty"`
	SerialID      *string   `json:"serialId,omitempty"`
	SerialNo      *string   `json:"serialNo,omitempty"`
	ReversesID    *string   `json:"reversesId,omitempty"`
	CreatedBy     string    `json:"createdBy"`
}

// TraceTransferRow represents a stock transfer involving a batch.
type TraceTransferRow struct {
	ID                string  `json:"id"`
	Number            *string `json:"number"`
	BranchID          string  `json:"branchId"`
	ToBranchID        string  `json:"toBranchId"`
	SourceWarehouseID string  `json:"sourceWarehouseId"`
	DestWarehouseID   string  `json:"destWarehouseId"`
	DocDate           string  `json:"docDate"`
	PostingDate       string  `json:"postingDate"`
	Status            string  `json:"status"`
	Qty               string  `json:"qty"`
}

// TraceDeliveryRow represents a delivery note involving a batch.
type TraceDeliveryRow struct {
	ID           string  `json:"id"`
	DocNumber    *string `json:"docNumber"`
	BranchID     string  `json:"branchId"`
	CustomerID   string  `json:"customerId"`
	CustomerName string  `json:"customerName"`
	DocDate      string  `json:"docDate"`
	PostingDate  string  `json:"postingDate"`
	Qty          string  `json:"qty"`
	Status       string  `json:"status"`
}

// TraceSalesReturnRow represents a sales return involving a batch.
type TraceSalesReturnRow struct {
	ID           string  `json:"id"`
	DocNumber    *string `json:"docNumber"`
	BranchID     string  `json:"branchId"`
	CustomerID   string  `json:"customerId"`
	CustomerName string  `json:"customerName"`
	DocDate      string  `json:"docDate"`
	PostingDate  string  `json:"postingDate"`
	Qty          string  `json:"qty"`
	Status       string  `json:"status"`
}

// TraceWarehouseBalance represents current batch balance in a warehouse.
type TraceWarehouseBalance struct {
	WarehouseID   string `json:"warehouseId"`
	WarehouseCode string `json:"warehouseCode"`
	WarehouseName string `json:"warehouseName"`
	BranchID      string `json:"branchId"`
	Qty           string `json:"qty"`
}

// AffectedCustomer summarizes a customer impacted by a batch recall (AC-45).
type AffectedCustomer struct {
	CustomerID   string  `json:"customerId"`
	CustomerName string  `json:"customerName"`
	DocID        string  `json:"docId"`
	DocNumber    *string `json:"docNumber"`
	DocDate      string  `json:"docDate"`
	Qty          string  `json:"qty"`
}

// BatchTraceResult is the full traceability response for INV-24.
type BatchTraceResult struct {
	Batch             BatchRow                `json:"batch"`
	Supplier          *TraceSupplierInfo      `json:"supplier,omitempty"`
	OriginReceipt     *TraceGoodsReceiptInfo  `json:"originReceipt,omitempty"`
	Movements         []TraceMovementRow      `json:"movements"`
	Transfers         []TraceTransferRow      `json:"transfers"`
	DeliveryNotes     []TraceDeliveryRow      `json:"deliveryNotes"`
	SalesReturns      []TraceSalesReturnRow   `json:"salesReturns"`
	Balances          []TraceWarehouseBalance `json:"balances"`
	AffectedCustomers []AffectedCustomer      `json:"affectedCustomers"`
}

// SerialTraceResult is the full serial traceability response for INV-24.
type SerialTraceResult struct {
	Serial    SerialRow          `json:"serial"`
	Batch     *BatchRow          `json:"batch,omitempty"`
	Warehouse *TraceWarehouseRef `json:"warehouse,omitempty"`
	Movements []TraceMovementRow `json:"movements"`
}

// TraceWarehouseRef identifies a warehouse in a trace response.
type TraceWarehouseRef struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	BranchID string `json:"branchId"`
}

// RecallHoldResult returns the updated batch and affected customers after a recall hold (AC-45).
type RecallHoldResult struct {
	Batch             BatchRow           `json:"batch"`
	Reason            string             `json:"reason"`
	AffectedCustomers []AffectedCustomer `json:"affectedCustomers"`
}

func queryAffectedCustomersByBatch(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, batchID string, branchIDs []string) ([]AffectedCustomer, error) {
	rows, err := q.Query(ctx, `
		SELECT
			dn.customer_id,
			p.name,
			dn.id,
			dn.doc_number,
			dn.doc_date::text,
			ABS(sl.qty_delta)::text AS qty
		FROM (
			SELECT sl.source_id, SUM(sl.qty_delta) AS qty_delta
			FROM stock_ledger sl
			WHERE sl.batch_id = $1
			  AND LOWER(sl.source_type) = 'delivery_note'
			  AND sl.qty_delta < 0
			  AND sl.branch_id = ANY($2)
			GROUP BY sl.source_id
		) sl
		JOIN delivery_note dn ON dn.id = sl.source_id AND dn.status = 'posted'
		JOIN party p ON p.id = dn.customer_id
		ORDER BY dn.doc_date DESC, dn.id DESC
	`, batchID, branchIDs)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pelanggan terdampak batch.", err)
	}
	defer rows.Close()

	out := []AffectedCustomer{}
	seen := map[string]bool{}
	for rows.Next() {
		var c AffectedCustomer
		if err := rows.Scan(&c.CustomerID, &c.CustomerName, &c.DocID, &c.DocNumber, &c.DocDate, &c.Qty); err != nil {
			return nil, shared.Internal("Gagal memindai pelanggan terdampak.", err)
		}
		key := c.CustomerID + "|" + c.DocID
		seen[key] = true
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca hasil pelanggan terdampak.", err)
	}

	// Fallback: also include posted delivery_note rows linked via doc_line_allocation if ledger didn't record batch_id.
	allocRows, err := q.Query(ctx, `
		SELECT
			dn.customer_id,
			p.name,
			dn.id,
			dn.doc_number,
			dn.doc_date::text,
			SUM(dla.base_qty)::text AS qty
		FROM doc_line_allocation dla
		JOIN delivery_note_line dnl ON dnl.id = dla.doc_line_id
		JOIN delivery_note dn ON dn.id = dnl.delivery_note_id
		JOIN party p ON p.id = dn.customer_id
		WHERE dla.doc_type = 'DELIVERY_NOTE'
		  AND dla.batch_id = $1
		  AND dn.status = 'posted'
		  AND dn.branch_id = ANY($2)
		GROUP BY dn.customer_id, p.name, dn.id, dn.doc_number, dn.doc_date
		ORDER BY dn.doc_date DESC, dn.id DESC
	`, batchID, branchIDs)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alokasi pengiriman batch.", err)
	}
	defer allocRows.Close()
	for allocRows.Next() {
		var c AffectedCustomer
		if err := allocRows.Scan(&c.CustomerID, &c.CustomerName, &c.DocID, &c.DocNumber, &c.DocDate, &c.Qty); err != nil {
			return nil, shared.Internal("Gagal memindai alokasi pengiriman batch.", err)
		}
		key := c.CustomerID + "|" + c.DocID
		if !seen[key] {
			out = append(out, c)
		}
	}
	return out, nil
}

// TraceBatch returns full forward and backward traceability for a batch (INV-24, AC-18, AC-45).
func (s *Service) TraceBatch(ctx context.Context, actor *auth.Actor, batchID string) (*BatchTraceResult, error) {
	if err := auth.Authorize(actor, "inventory:view", ""); err != nil {
		return nil, err
	}

	var (
		res           BatchTraceResult
		supplierID    *string
		sourceReceipt *string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT
			b.id, b.item_id, i.sku, i.name, b.batch_no,
			b.mfg_date::text, b.expiry_date::text, b.quality_status,
			b.supplier_id, b.source_receipt_id
		FROM batch b
		JOIN item i ON i.id = b.item_id
		WHERE b.id = $1 AND (
			EXISTS (SELECT 1 FROM stock_ledger sl WHERE sl.batch_id = b.id AND sl.branch_id = ANY($2::text[]))
			OR EXISTS (SELECT 1 FROM stock_batch_balance sb JOIN warehouse w ON w.id = sb.warehouse_id
				WHERE sb.batch_id = b.id AND w.branch_id = ANY($2::text[]))
		)
	`, batchID, actor.AllowedBranchIDs("inventory:view")).Scan(
		&res.Batch.ID, &res.Batch.ItemID, &res.Batch.SKU, &res.Batch.ItemName, &res.Batch.BatchNo,
		&res.Batch.MfgDate, &res.Batch.ExpiryDate, &res.Batch.QualityStatus,
		&supplierID, &sourceReceipt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Batch tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca data batch.", err)
	}
	res.Batch.Qty = "0.000000"

	if sourceReceipt != nil && *sourceReceipt != "" {
		var gr TraceGoodsReceiptInfo
		if err := s.pool.QueryRow(ctx, `
			SELECT gr.id, gr.number, gr.branch_id, gr.doc_date::text, gr.posting_date::text, gr.vendor_id, p.name, gr.status
			FROM goods_receipt gr
			JOIN party p ON p.id = gr.vendor_id
			WHERE gr.id = $1 AND gr.branch_id = ANY($2)
		`, *sourceReceipt, actor.AllowedBranchIDs("inventory:view")).Scan(
			&gr.ID, &gr.Number, &gr.BranchID, &gr.DocDate, &gr.PostingDate, &gr.VendorID, &gr.VendorName, &gr.Status,
		); err == nil {
			res.OriginReceipt = &gr
		}
	}

	if supplierID != nil && *supplierID != "" && (sourceReceipt == nil || res.OriginReceipt != nil) {
		var sup TraceSupplierInfo
		if err := s.pool.QueryRow(ctx, `SELECT id, code, name FROM party WHERE id = $1`, *supplierID).Scan(&sup.ID, &sup.Code, &sup.Name); err == nil {
			res.Supplier = &sup
		}
	}

	// Balances per warehouse (branch-filtered).
	balRows, err := s.pool.Query(ctx, `
		SELECT sbb.warehouse_id, w.code, w.name, w.branch_id, sbb.qty::text
		FROM stock_batch_balance sbb
		JOIN warehouse w ON w.id = sbb.warehouse_id
		WHERE sbb.batch_id = $1 AND w.branch_id = ANY($2)
		ORDER BY w.code ASC
	`, batchID, actor.AllowedBranchIDs("inventory:view"))
	if err != nil {
		return nil, shared.Internal("Gagal membaca saldo batch per gudang.", err)
	}
	defer balRows.Close()
	totalQty := decimal.Zero
	res.Balances = []TraceWarehouseBalance{}
	for balRows.Next() {
		var b TraceWarehouseBalance
		if err := balRows.Scan(&b.WarehouseID, &b.WarehouseCode, &b.WarehouseName, &b.BranchID, &b.Qty); err != nil {
			return nil, shared.Internal("Gagal memindai saldo batch.", err)
		}
		if q, err := decimal.NewFromString(b.Qty); err == nil {
			totalQty = totalQty.Add(q)
		}
		res.Balances = append(res.Balances, b)
	}
	res.Batch.Qty = shared.FormatQty(totalQty)

	// Movements from stock_ledger (branch-filtered).
	mvRows, err := s.pool.Query(ctx, `
		SELECT
			sl.id, sl.item_id, sl.warehouse_id, w.code, w.name, sl.branch_id,
			sl.posting_at, sl.posting_date::text, sl.seq,
			sl.source_type, sl.source_id, sl.source_line_id,
			sl.qty_delta::text, sl.unit_cost::text, sl.value_delta::text,
			sl.batch_id, sl.serial_id, sr.serial_no, sl.reverses_id, sl.created_by
		FROM stock_ledger sl
		JOIN warehouse w ON w.id = sl.warehouse_id
		LEFT JOIN serial sr ON sr.id = sl.serial_id
		WHERE sl.batch_id = $1 AND sl.branch_id = ANY($2)
		ORDER BY sl.posting_at ASC, sl.seq ASC
	`, batchID, actor.AllowedBranchIDs("inventory:view"))
	if err != nil {
		return nil, shared.Internal("Gagal membaca histori pergerakan batch.", err)
	}
	defer mvRows.Close()
	res.Movements = []TraceMovementRow{}
	for mvRows.Next() {
		var m TraceMovementRow
		if err := mvRows.Scan(
			&m.ID, &m.ItemID, &m.WarehouseID, &m.WarehouseCode, &m.WarehouseName, &m.BranchID,
			&m.PostingAt, &m.PostingDate, &m.Seq,
			&m.SourceType, &m.SourceID, &m.SourceLineID,
			&m.QtyDelta, &m.UnitCost, &m.ValueDelta,
			&m.BatchID, &m.SerialID, &m.SerialNo, &m.ReversesID, &m.CreatedBy,
		); err != nil {
			return nil, shared.Internal("Gagal memindai pergerakan batch.", err)
		}
		if actor.ShouldHideCost("inventory:view") {
			m.UnitCost, m.ValueDelta = "", ""
		}
		res.Movements = append(res.Movements, m)
	}

	// Transfers involving this batch.
	trRows, err := s.pool.Query(ctx, `
		SELECT
			st.id, st.number, st.branch_id, st.to_branch_id,
			st.source_warehouse_id, st.dest_warehouse_id,
			st.doc_date::text, st.posting_date::text, st.status,
			SUM(ABS(sl.qty_delta))::text AS qty
		FROM stock_ledger sl
		JOIN stock_transfer st ON st.id = sl.source_id
		WHERE sl.batch_id = $1
		  AND sl.source_type IN ('STOCK_TRANSFER', 'STOCK_TRANSFER_DISPATCH')
		  AND sl.qty_delta < 0
		  AND (st.branch_id = ANY($2) OR st.to_branch_id = ANY($2))
		GROUP BY st.id, st.number, st.branch_id, st.to_branch_id, st.source_warehouse_id, st.dest_warehouse_id, st.doc_date, st.posting_date, st.status
		ORDER BY st.posting_date DESC, st.id DESC
	`, batchID, actor.AllowedBranchIDs("inventory:view"))
	if err != nil {
		return nil, shared.Internal("Gagal membaca transfer batch.", err)
	}
	defer trRows.Close()
	res.Transfers = []TraceTransferRow{}
	for trRows.Next() {
		var t TraceTransferRow
		if err := trRows.Scan(
			&t.ID, &t.Number, &t.BranchID, &t.ToBranchID,
			&t.SourceWarehouseID, &t.DestWarehouseID,
			&t.DocDate, &t.PostingDate, &t.Status, &t.Qty,
		); err != nil {
			return nil, shared.Internal("Gagal memindai transfer batch.", err)
		}
		res.Transfers = append(res.Transfers, t)
	}

	// Delivery notes involving this batch.
	dnRows, err := s.pool.Query(ctx, `
		SELECT
			dn.id, dn.doc_number, dn.branch_id, dn.customer_id, p.name,
			dn.doc_date::text, dn.posting_date::text,
			SUM(ABS(sl.qty_delta))::text AS qty, dn.status
		FROM stock_ledger sl
		JOIN delivery_note dn ON dn.id = sl.source_id
		JOIN party p ON p.id = dn.customer_id
		WHERE sl.batch_id = $1
		  AND LOWER(sl.source_type) = 'delivery_note'
		  AND sl.qty_delta < 0
		  AND dn.branch_id = ANY($2)
		GROUP BY dn.id, dn.doc_number, dn.branch_id, dn.customer_id, p.name, dn.doc_date, dn.posting_date, dn.status
		ORDER BY dn.posting_date DESC, dn.id DESC
	`, batchID, actor.AllowedBranchIDs("inventory:view"))
	if err != nil {
		return nil, shared.Internal("Gagal membaca surat jalan batch.", err)
	}
	defer dnRows.Close()
	res.DeliveryNotes = []TraceDeliveryRow{}
	for dnRows.Next() {
		var d TraceDeliveryRow
		if err := dnRows.Scan(
			&d.ID, &d.DocNumber, &d.BranchID, &d.CustomerID, &d.CustomerName,
			&d.DocDate, &d.PostingDate, &d.Qty, &d.Status,
		); err != nil {
			return nil, shared.Internal("Gagal memindai surat jalan batch.", err)
		}
		res.DeliveryNotes = append(res.DeliveryNotes, d)
	}

	// Sales returns involving this batch.
	srRows, err := s.pool.Query(ctx, `
		SELECT
			sr.id, sr.doc_number, sr.branch_id, sr.customer_id, p.name,
			sr.doc_date::text, sr.posting_date::text,
			SUM(ABS(sl.qty_delta))::text AS qty, sr.status
		FROM stock_ledger sl
		JOIN sales_return sr ON sr.id = sl.source_id
		JOIN party p ON p.id = sr.customer_id
		WHERE sl.batch_id = $1
		  AND LOWER(sl.source_type) = 'sales_return'
		  AND sl.qty_delta > 0
		  AND sr.branch_id = ANY($2)
		GROUP BY sr.id, sr.doc_number, sr.branch_id, sr.customer_id, p.name, sr.doc_date, sr.posting_date, sr.status
		ORDER BY sr.posting_date DESC, sr.id DESC
	`, batchID, actor.AllowedBranchIDs("inventory:view"))
	if err != nil {
		return nil, shared.Internal("Gagal membaca retur penjualan batch.", err)
	}
	defer srRows.Close()
	res.SalesReturns = []TraceSalesReturnRow{}
	for srRows.Next() {
		var r TraceSalesReturnRow
		if err := srRows.Scan(
			&r.ID, &r.DocNumber, &r.BranchID, &r.CustomerID, &r.CustomerName,
			&r.DocDate, &r.PostingDate, &r.Qty, &r.Status,
		); err != nil {
			return nil, shared.Internal("Gagal memindai retur penjualan batch.", err)
		}
		res.SalesReturns = append(res.SalesReturns, r)
	}

	affected, err := queryAffectedCustomersByBatch(ctx, s.pool, batchID, actor.AllowedBranchIDs("inventory:view"))
	if err != nil {
		return nil, err
	}
	res.AffectedCustomers = affected

	return &res, nil
}

// TraceSerial returns full lifecycle traceability for a serial number (INV-24).
func (s *Service) TraceSerial(ctx context.Context, actor *auth.Actor, serialID string) (*SerialTraceResult, error) {
	if err := auth.Authorize(actor, "inventory:view", ""); err != nil {
		return nil, err
	}

	var res SerialTraceResult
	err := s.pool.QueryRow(ctx, `
		SELECT sr.id, sr.item_id, i.sku, i.name, sr.serial_no, sr.batch_id, sr.warehouse_id, sr.status, sr.quality_status, sr.warranty_until::text
		FROM serial sr
		JOIN item i ON i.id = sr.item_id
		LEFT JOIN warehouse w ON w.id = sr.warehouse_id
		WHERE sr.id = $1 AND (w.branch_id = ANY($2::text[]) OR (
			sr.warehouse_id IS NULL AND EXISTS (
				SELECT 1 FROM stock_ledger sl WHERE sl.serial_id = sr.id AND sl.branch_id = ANY($2::text[])
			)
		))
	`, serialID, actor.AllowedBranchIDs("inventory:view")).Scan(
		&res.Serial.ID, &res.Serial.ItemID, &res.Serial.SKU, &res.Serial.ItemName,
		&res.Serial.SerialNo, &res.Serial.BatchID, &res.Serial.WarehouseID,
		&res.Serial.Status, &res.Serial.QualityStatus, &res.Serial.WarrantyUntil,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Nomor seri tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca data nomor seri.", err)
	}

	if res.Serial.WarehouseID != nil && *res.Serial.WarehouseID != "" {
		var w TraceWarehouseRef
		if err := s.pool.QueryRow(ctx, `SELECT id, code, name, branch_id FROM warehouse WHERE id = $1`, *res.Serial.WarehouseID).Scan(&w.ID, &w.Code, &w.Name, &w.BranchID); err == nil {
			res.Warehouse = &w
		}
	}

	if res.Serial.BatchID != nil && *res.Serial.BatchID != "" {
		var b BatchRow
		if err := s.pool.QueryRow(ctx, `
			SELECT b.id, b.item_id, i.sku, i.name, b.batch_no, b.mfg_date::text, b.expiry_date::text, b.quality_status, '0.000000'
			FROM batch b
			JOIN item i ON i.id = b.item_id
			WHERE b.id = $1
		`, *res.Serial.BatchID).Scan(&b.ID, &b.ItemID, &b.SKU, &b.ItemName, &b.BatchNo, &b.MfgDate, &b.ExpiryDate, &b.QualityStatus, &b.Qty); err == nil {
			res.Batch = &b
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			sl.id, sl.item_id, sl.warehouse_id, w.code, w.name, sl.branch_id,
			sl.posting_at, sl.posting_date::text, sl.seq,
			sl.source_type, sl.source_id, sl.source_line_id,
			sl.qty_delta::text, sl.unit_cost::text, sl.value_delta::text,
			sl.batch_id, sl.serial_id, sr.serial_no, sl.reverses_id, sl.created_by
		FROM stock_ledger sl
		JOIN warehouse w ON w.id = sl.warehouse_id
		LEFT JOIN serial sr ON sr.id = sl.serial_id
		WHERE sl.serial_id = $1 AND sl.branch_id = ANY($2)
		ORDER BY sl.posting_at ASC, sl.seq ASC
	`, serialID, actor.AllowedBranchIDs("inventory:view"))
	if err != nil {
		return nil, shared.Internal("Gagal membaca histori pergerakan serial.", err)
	}
	defer rows.Close()
	res.Movements = []TraceMovementRow{}
	for rows.Next() {
		var m TraceMovementRow
		if err := rows.Scan(
			&m.ID, &m.ItemID, &m.WarehouseID, &m.WarehouseCode, &m.WarehouseName, &m.BranchID,
			&m.PostingAt, &m.PostingDate, &m.Seq,
			&m.SourceType, &m.SourceID, &m.SourceLineID,
			&m.QtyDelta, &m.UnitCost, &m.ValueDelta,
			&m.BatchID, &m.SerialID, &m.SerialNo, &m.ReversesID, &m.CreatedBy,
		); err != nil {
			return nil, shared.Internal("Gagal memindai pergerakan serial.", err)
		}
		if actor.ShouldHideCost("inventory:view") {
			m.UnitCost, m.ValueDelta = "", ""
		}
		res.Movements = append(res.Movements, m)
	}

	return &res, nil
}

// RecallHoldBatch places a batch on hold ('ditahan'), writes an audit record,
// and returns all affected customers from posted delivery notes (INV-24, AC-45).
func (s *Service) RecallHoldBatch(ctx context.Context, actor *auth.Actor, batchID, reason string, meta system.AuditMeta) (*RecallHoldResult, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan penahanan (recall hold) batch wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevQuality, batchNo string
	if err := tx.QueryRow(ctx, `SELECT batch_no, quality_status FROM batch WHERE id = $1 FOR UPDATE`, batchID).Scan(&batchNo, &prevQuality); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Batch tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci batch.", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE batch SET quality_status = 'ditahan', updated_at = now() WHERE id = $1`, batchID); err != nil {
		return nil, shared.Internal("Gagal menahan batch.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "batch_recall_hold", "batch", &batchID, nil,
		map[string]any{"qualityStatus": prevQuality, "batchNo": batchNo},
		map[string]any{"qualityStatus": "ditahan", "batchNo": batchNo},
		reason, meta,
	); err != nil {
		return nil, shared.Internal("Gagal mencatat audit recall hold batch.", err)
	}

	var batch BatchRow
	if err := tx.QueryRow(ctx, `
		SELECT b.id, b.item_id, i.sku, i.name, b.batch_no, b.mfg_date::text, b.expiry_date::text, b.quality_status,
		       COALESCE((SELECT SUM(sbb.qty) FROM stock_batch_balance sbb WHERE sbb.batch_id = b.id), 0)::text
		FROM batch b
		JOIN item i ON i.id = b.item_id
		WHERE b.id = $1
	`, batchID).Scan(&batch.ID, &batch.ItemID, &batch.SKU, &batch.ItemName, &batch.BatchNo, &batch.MfgDate, &batch.ExpiryDate, &batch.QualityStatus, &batch.Qty); err != nil {
		return nil, shared.Internal("Gagal membaca data batch.", err)
	}

	affected, err := queryAffectedCustomersByBatch(ctx, tx, batchID, actor.AllowedBranchIDs("inventory:view"))
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit recall hold batch.", err)
	}

	return &RecallHoldResult{
		Batch:             batch,
		Reason:            reason,
		AffectedCustomers: affected,
	}, nil
}

// =========================================================================
// AC-39: Release Reservations On Stock Shortage (D-09: newest first)
// =========================================================================

// ShortageImpact records a reservation reduced or released due to a stock shortage.
type ShortageImpact struct {
	ReservationID    string          `json:"reservationId"`
	SalesOrderLineID *string         `json:"salesOrderLineId,omitempty"`
	ReleasedQty      decimal.Decimal `json:"releasedQty"`
}

// ReleaseReservationsOnShortageTx locks stock_balance for (itemID, warehouseID) and if
// reserved_qty > newQty, releases the excess from active stock_reservation rows ordered
// newest first (created_at DESC, id DESC, D-09). It updates sales_order_line.shortage_base_qty
// when the sales_order_line table exists, decrements stock_balance.reserved_qty, and returns
// the list of impacted reservations.
func ReleaseReservationsOnShortageTx(
	ctx context.Context,
	tx pgx.Tx,
	actor *auth.Actor,
	itemID string,
	warehouseID string,
	newQty decimal.Decimal,
	meta system.AuditMeta,
) ([]ShortageImpact, error) {
	var balQtyStr, reservedStr string
	err := tx.QueryRow(ctx, `
		SELECT qty::text, reserved_qty::text
		FROM stock_balance
		WHERE item_id = $1 AND warehouse_id = $2
		FOR UPDATE
	`, itemID, warehouseID).Scan(&balQtyStr, &reservedStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci saldo stok untuk pengecekan reservasi.", err)
	}
	reservedQty, _ := decimal.NewFromString(reservedStr)
	if !reservedQty.GreaterThan(newQty) {
		return nil, nil
	}

	excess := reservedQty.Sub(newQty)
	rows, err := tx.Query(ctx, `
		SELECT id, sales_order_line_id, qty::text, qty_delivered::text
		FROM stock_reservation
		WHERE item_id = $1 AND warehouse_id = $2 AND status = 'aktif'
		ORDER BY created_at DESC, id DESC
		FOR UPDATE
	`, itemID, warehouseID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca reservasi aktif.", err)
	}
	type resRow struct {
		id           string
		soLineID     *string
		qty          decimal.Decimal
		qtyDelivered decimal.Decimal
	}
	var candidates []resRow
	for rows.Next() {
		var r resRow
		var qStr, dStr string
		if err := rows.Scan(&r.id, &r.soLineID, &qStr, &dStr); err != nil {
			rows.Close()
			return nil, shared.Internal("Gagal memindai reservasi aktif.", err)
		}
		r.qty, _ = decimal.NewFromString(qStr)
		r.qtyDelivered, _ = decimal.NewFromString(dStr)
		candidates = append(candidates, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca daftar reservasi aktif.", err)
	}

	var hasSOLineTable bool
	_ = tx.QueryRow(ctx, `SELECT to_regclass('public.sales_order_line') IS NOT NULL`).Scan(&hasSOLineTable)

	impacts := []ShortageImpact{}
	totalReleased := decimal.Zero
	remaining := excess
	reason := "Dilepas otomatis akibat kekurangan stok (AC-39)"

	for _, c := range candidates {
		if !remaining.IsPositive() {
			break
		}
		// How much of this reservation can be released (prefer full qty up to remaining).
		releasable := c.qty
		if !releasable.IsPositive() {
			continue
		}
		take := releasable
		if take.GreaterThan(remaining) {
			take = remaining
		}

		newResQty := c.qty.Sub(take)
		if newResQty.IsZero() || !newResQty.IsPositive() {
			if _, err := tx.Exec(ctx, `
				UPDATE stock_reservation
				SET status = 'dilepas', release_reason = $2, updated_at = now()
				WHERE id = $1
			`, c.id, reason); err != nil {
				return nil, shared.Internal("Gagal melepas reservasi stok.", err)
			}
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE stock_reservation
				SET qty = $2::numeric, release_reason = $3, updated_at = now()
				WHERE id = $1
			`, c.id, shared.FormatQty(newResQty), reason); err != nil {
				return nil, shared.Internal("Gagal mengurangi reservasi stok.", err)
			}
		}

		if hasSOLineTable && c.soLineID != nil && *c.soLineID != "" {
			if _, err := tx.Exec(ctx, `
				UPDATE sales_order_line
				SET shortage_base_qty = shortage_base_qty + $2::numeric
				WHERE id = $1
			`, *c.soLineID, shared.FormatQty(take)); err != nil {
				return nil, shared.Internal("Gagal memperbarui shortage pada baris pesanan penjualan.", err)
			}
		}

		totalReleased = totalReleased.Add(take)
		remaining = remaining.Sub(take)
		impacts = append(impacts, ShortageImpact{
			ReservationID:    c.id,
			SalesOrderLineID: c.soLineID,
			ReleasedQty:      take,
		})
	}

	// Decrement reserved_qty so stock_balance.reserved_qty <= newQty CHECK constraint is preserved.
	nextReserved := reservedQty.Sub(totalReleased)
	if nextReserved.IsNegative() {
		nextReserved = decimal.Zero
	}
	if totalReleased.IsPositive() {
		if _, err := tx.Exec(ctx, `
			UPDATE stock_balance
			SET reserved_qty = $3::numeric, updated_at = now()
			WHERE item_id = $1 AND warehouse_id = $2
		`, itemID, warehouseID, shared.FormatQty(nextReserved)); err != nil {
			return nil, shared.Internal("Gagal memperbarui reserved_qty pada saldo stok.", err)
		}
		if actor != nil {
			_ = system.WriteAuditTx(ctx, tx, actor, "stock_reservation_shortage_release", "stock_balance", &itemID, nil,
				map[string]any{"itemId": itemID, "warehouseId": warehouseID, "reservedQty": shared.FormatQty(reservedQty)},
				map[string]any{"itemId": itemID, "warehouseId": warehouseID, "reservedQty": shared.FormatQty(nextReserved), "releasedQty": shared.FormatQty(totalReleased), "impacts": len(impacts)},
				reason, meta,
			)
		}
	}

	return impacts, nil
}

// =========================================================================
// INV-25: Stock Disposal (Pemusnahan Stok)
// =========================================================================

// StockDisposalLine represents a line item in a stock disposal document.
type StockDisposalLine struct {
	ID               string            `json:"id"`
	StockDisposalID  string            `json:"stockDisposalId"`
	LineNo           int               `json:"lineNo"`
	ItemID           string            `json:"itemId"`
	WarehouseID      string            `json:"warehouseId"`
	UOMID            string            `json:"uomId"`
	ConversionFactor string            `json:"conversionFactor"`
	Qty              string            `json:"qty"`
	BaseQty          string            `json:"baseQty"`
	UnitCostOut      string            `json:"unitCostOut,omitempty"`
	TotalCostOut     string            `json:"totalCostOut,omitempty"`
	Reason           *string           `json:"reason"`
	Allocations      []StockAllocation `json:"allocations,omitempty"`
}

// StockDisposal represents a stock disposal header document (INV-25).
type StockDisposal struct {
	ID                     string              `json:"id"`
	DocNumber              *string             `json:"docNumber"`
	BranchID               string              `json:"branchId"`
	PostingDate            string              `json:"postingDate"`
	ExpenseAccountID       *string             `json:"expenseAccountId"`
	Reason                 string              `json:"reason"`
	TotalValue             string              `json:"totalValue,omitempty"`
	JournalEntryID         *string             `json:"journalEntryId"`
	ReversalJournalEntryID *string             `json:"reversalJournalEntryId"`
	Status                 string              `json:"status"`
	Version                int                 `json:"version"`
	Notes                  *string             `json:"notes"`
	CancelReason           *string             `json:"cancelReason"`
	CreatedBy              string              `json:"createdBy"`
	PostedBy               *string             `json:"postedBy"`
	PostedAt               *time.Time          `json:"postedAt"`
	CancelledBy            *string             `json:"cancelledBy"`
	CancelledAt            *time.Time          `json:"cancelledAt"`
	CreatedAt              time.Time           `json:"createdAt"`
	UpdatedAt              time.Time           `json:"updatedAt"`
	Lines                  []StockDisposalLine `json:"lines,omitempty"`
}

// StockDisposalLineInput is the payload for creating/updating a disposal line.
type StockDisposalLineInput struct {
	ItemID      string            `json:"itemId"`
	WarehouseID string            `json:"warehouseId"`
	UOMID       string            `json:"uomId"`
	Qty         string            `json:"qty"`
	Reason      *string           `json:"reason"`
	Allocations []StockAllocation `json:"allocations,omitempty"`
}

// StockDisposalInput is the payload for creating/updating a stock disposal document.
type StockDisposalInput struct {
	Version          int                      `json:"version,omitempty"`
	BranchID         string                   `json:"branchId"`
	PostingDate      string                   `json:"postingDate"`
	ExpenseAccountID *string                  `json:"expenseAccountId"`
	Reason           string                   `json:"reason"`
	Notes            *string                  `json:"notes"`
	Lines            []StockDisposalLineInput `json:"lines"`
}

const disposalCols = `
	id, doc_number, branch_id, posting_date::text, expense_account_id, reason,
	total_value::text, journal_entry_id, reversal_journal_entry_id, status, version,
	notes, cancel_reason, created_by, posted_by, posted_at,
	cancelled_by, cancelled_at, created_at, updated_at
`

func scanDisposal(row pgx.Row) (StockDisposal, error) {
	var d StockDisposal
	err := row.Scan(
		&d.ID, &d.DocNumber, &d.BranchID, &d.PostingDate, &d.ExpenseAccountID, &d.Reason,
		&d.TotalValue, &d.JournalEntryID, &d.ReversalJournalEntryID, &d.Status, &d.Version,
		&d.Notes, &d.CancelReason, &d.CreatedBy, &d.PostedBy, &d.PostedAt,
		&d.CancelledBy, &d.CancelledAt, &d.CreatedAt, &d.UpdatedAt,
	)
	return d, err
}

func loadDisposalTx(ctx context.Context, tx pgx.Tx, id string) (*StockDisposal, error) {
	d, err := scanDisposal(tx.QueryRow(ctx, "SELECT "+disposalCols+" FROM stock_disposal WHERE id = $1", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen pemusnahan stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca pemusnahan stok.", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, stock_disposal_id, line_no, item_id, warehouse_id, uom_id,
		       conversion_factor::text, qty::text, base_qty::text,
		       unit_cost_out::text, total_cost_out::text, reason
		FROM stock_disposal_line
		WHERE stock_disposal_id = $1
		ORDER BY line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris pemusnahan stok.", err)
	}
	defer rows.Close()
	lines := []StockDisposalLine{}
	for rows.Next() {
		var l StockDisposalLine
		if err := rows.Scan(
			&l.ID, &l.StockDisposalID, &l.LineNo, &l.ItemID, &l.WarehouseID, &l.UOMID,
			&l.ConversionFactor, &l.Qty, &l.BaseQty, &l.UnitCostOut, &l.TotalCostOut, &l.Reason,
		); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	for i := range lines {
		allocs, err := loadDocAllocationsTx(ctx, tx, "STOCK_DISPOSAL", lines[i].ID)
		if err != nil {
			return nil, err
		}
		lines[i].Allocations = allocs
	}
	d.Lines = lines
	return &d, nil
}

func insertDisposalLinesTx(ctx context.Context, tx pgx.Tx, disposalID, branchID string, inputs []StockDisposalLineInput) error {
	if len(inputs) == 0 {
		return shared.BadRequest("Minimal 1 baris barang wajib diisi.")
	}
	for i, in := range inputs {
		qty, err := shared.ParseQty(in.Qty)
		if err != nil || !qty.IsPositive() {
			return shared.BadRequest(fmt.Sprintf("Qty baris %d harus lebih dari 0.", i+1))
		}
		whBranch, _, err := resolveWarehouseBranchTx(ctx, tx, in.WarehouseID)
		if err != nil {
			return err
		}
		if whBranch != branchID {
			return shared.BadRequest(fmt.Sprintf("Gudang baris %d tidak berada di cabang dokumen.", i+1))
		}
		factor, err := resolveConversionFactorTx(ctx, tx, in.ItemID, in.UOMID)
		if err != nil {
			return err
		}
		baseQty := qty.Mul(factor).Round(6)
		uomID := in.UOMID
		if uomID == "" {
			_ = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&uomID)
		}
		lineID := shared.NewID("sdl")
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_disposal_line (
				id, stock_disposal_id, line_no, item_id, warehouse_id, uom_id,
				conversion_factor, qty, base_qty, reason
			) VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, $10)
		`, lineID, disposalID, i+1, in.ItemID, in.WarehouseID, uomID, shared.FormatFactor(factor), shared.FormatQty(qty), shared.FormatQty(baseQty), in.Reason); err != nil {
			return shared.Internal("Gagal menyimpan baris pemusnahan stok.", err)
		}
		if len(in.Allocations) > 0 {
			allocs, err := parseAllocations(in.Allocations)
			if err != nil {
				return err
			}
			if err := saveDocAllocationsTx(ctx, tx, "STOCK_DISPOSAL", lineID, allocs); err != nil {
				return err
			}
		}
	}
	return nil
}

func estimateDisposalValueTx(ctx context.Context, tx pgx.Tx, doc *StockDisposal) (decimal.Decimal, error) {
	total := decimal.Zero
	for _, l := range doc.Lines {
		baseQty, _ := decimal.NewFromString(l.BaseQty)
		var qtyStr, valStr string
		err := tx.QueryRow(ctx, `
			SELECT qty::text, value::text FROM stock_balance
			WHERE item_id = $1 AND warehouse_id = $2
		`, l.ItemID, l.WarehouseID).Scan(&qtyStr, &valStr)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return decimal.Zero, shared.Internal("Gagal memperkirakan nilai pemusnahan.", err)
		}
		bq, _ := decimal.NewFromString(qtyStr)
		bv, _ := decimal.NewFromString(valStr)
		if bq.IsPositive() {
			est := shared.RoundMoney(baseQty.Mul(bv).DivRound(bq, 12))
			total = total.Add(est)
		}
	}
	return total, nil
}

func findDisposalApprovalRuleTx(ctx context.Context, tx pgx.Tx, branchID string, amount decimal.Decimal) (ruleID, roleID string, minAmt string, found bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT id, role_id, min_amount::text
		FROM approval_rule
		WHERE doc_type = 'stock_disposal' AND active = true
		  AND (branch_id IS NULL OR branch_id = $1)
		  AND min_amount <= $2::numeric
		ORDER BY (branch_id IS NOT NULL) DESC, min_amount DESC, id ASC
		LIMIT 1
	`, branchID, shared.FormatMoney(amount)).Scan(&ruleID, &roleID, &minAmt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", false, shared.Internal("Gagal memeriksa aturan persetujuan pemusnahan stok.", err)
	}
	return ruleID, roleID, minAmt, true, nil
}

func aggregateDisposalJournalLines(lines []LedgerJournalLine, memo string) []LedgerJournalLine {
	type key struct{ acct, branch string }
	agg := map[key]decimal.Decimal{}
	order := []key{}
	for _, l := range lines {
		net := l.Debit.Sub(l.Credit)
		if net.IsZero() {
			continue
		}
		k := key{acct: l.AccountID, branch: l.BranchID}
		if _, exists := agg[k]; !exists {
			order = append(order, k)
		}
		agg[k] = agg[k].Add(net)
	}
	out := make([]LedgerJournalLine, 0, len(order))
	for _, k := range order {
		net := shared.RoundMoney(agg[k])
		if net.IsZero() {
			continue
		}
		if net.IsPositive() {
			out = append(out, LedgerJournalLine{AccountID: k.acct, BranchID: k.branch, Debit: net, Credit: decimal.Zero, Memo: memo})
		} else {
			out = append(out, LedgerJournalLine{AccountID: k.acct, BranchID: k.branch, Debit: decimal.Zero, Credit: net.Abs(), Memo: memo})
		}
	}
	return out
}

// ListStockDisposals lists stock disposal documents filtered by branch/status.
func (s *Service) ListStockDisposals(ctx context.Context, actor *auth.Actor, f DocFilter) ([]StockDisposal, int, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := `WHERE branch_id = ANY($1)`
	args := []any{actor.AllowedBranchIDs("inventory:view")}
	idx := 2
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.Status != "" {
		where += fmt.Sprintf(" AND status = $%d", idx)
		args = append(args, f.Status)
		idx++
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM stock_disposal "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung dokumen pemusnahan stok.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM stock_disposal %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d", disposalCols, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar pemusnahan stok.", err)
	}
	defer rows.Close()
	out := []StockDisposal{}
	for rows.Next() {
		d, err := scanDisposal(rows)
		if err != nil {
			return nil, 0, err
		}
		if actor.ShouldHideCost("inventory:view") {
			d.TotalValue = ""
		}
		out = append(out, d)
	}
	return out, total, nil
}

// GetStockDisposal fetches a single stock disposal document with its lines and allocations.
func (s *Service) GetStockDisposal(ctx context.Context, actor *auth.Actor, id string) (*StockDisposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := loadDisposalTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:view", d.BranchID); err != nil {
		return nil, err
	}
	if actor.ShouldHideCost("inventory:view") {
		d.TotalValue = ""
		for i := range d.Lines {
			d.Lines[i].UnitCostOut, d.Lines[i].TotalCostOut = "", ""
		}
	}
	return d, nil
}

// CreateStockDisposal creates a new draft stock disposal document (INV-25).
func (s *Service) CreateStockDisposal(ctx context.Context, actor *auth.Actor, in StockDisposalInput, meta system.AuditMeta) (*StockDisposal, error) {
	if err := auth.Authorize(actor, "inventory:create", in.BranchID); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pemusnahan stok wajib diisi (INV-25).")
	}
	postingDate := defaultDate(in.PostingDate)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("sds")
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_disposal (id, branch_id, posting_date, expense_account_id, reason, status, version, notes, created_by)
		VALUES ($1, $2, $3::date, $4, $5, 'draft', 1, $6, $7)
	`, id, in.BranchID, postingDate, nullIfEmptyPtr(in.ExpenseAccountID), reason, in.Notes, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat dokumen pemusnahan stok.", err)
	}
	if err := insertDisposalLinesTx(ctx, tx, id, in.BranchID, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadDisposalTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_disposal_create", "stock_disposal", &out.ID, &out.BranchID, nil, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pemusnahan stok.", err)
	}
	return out, nil
}

// UpdateStockDisposal updates a draft stock disposal document (optimistic lock via Version).
func (s *Service) UpdateStockDisposal(ctx context.Context, actor *auth.Actor, id string, in StockDisposalInput, meta system.AuditMeta) (*StockDisposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanDisposal(tx.QueryRow(ctx, "SELECT "+disposalCols+" FROM stock_disposal WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen pemusnahan stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diubah.")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = prev.Reason
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_disposal
		SET posting_date = $2::date, expense_account_id = $3, reason = $4, notes = $5, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, postingDate, nullIfEmptyPtr(in.ExpenseAccountID), reason, in.Notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui pemusnahan stok.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stock_disposal_line WHERE stock_disposal_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama.", err)
	}
	if err := insertDisposalLinesTx(ctx, tx, id, prev.BranchID, in.Lines); err != nil {
		return nil, err
	}
	out, err := loadDisposalTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_disposal_update", "stock_disposal", &out.ID, &out.BranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan pemusnahan stok.", err)
	}
	return out, nil
}

// SubmitStockDisposal submits a draft stock disposal for approval if an approval rule matches,
// otherwise marks it approved.
func (s *Service) SubmitStockDisposal(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*StockDisposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanDisposal(tx.QueryRow(ctx, "SELECT "+disposalCols+" FROM stock_disposal WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen pemusnahan stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diajukan.")
	}
	if strings.TrimSpace(prev.Reason) == "" {
		return nil, shared.BadRequest("Alasan pemusnahan stok wajib diisi.")
	}

	doc, err := loadDisposalTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	estVal, err := estimateDisposalValueTx(ctx, tx, doc)
	if err != nil {
		return nil, err
	}

	ruleID, roleID, minAmt, hasRule, err := findDisposalApprovalRuleTx(ctx, tx, prev.BranchID, estVal)
	if err != nil {
		return nil, err
	}

	nextStatus := "approved"
	if hasRule {
		nextStatus = "pending_approval"
		snap, _ := json.Marshal(map[string]any{
			"ruleId": ruleID, "docType": "stock_disposal", "branchId": prev.BranchID,
			"minAmount": minAmt, "roleId": roleID,
		})
		aprID := shared.NewID("apr")
		if _, err := tx.Exec(ctx, `
			INSERT INTO approval_request (id, doc_type, doc_id, doc_number, branch_id, amount, rule_id, required_role_id, on_approve_status, status, requested_by, snapshot)
			VALUES ($1, 'stock_disposal', $2, $3, $4, $5::numeric, $6, $7, 'approved', 'menunggu', $8, $9::jsonb)
		`, aprID, prev.ID, prev.DocNumber, prev.BranchID, shared.FormatMoney(estVal), ruleID, roleID, actor.ID, string(snap)); err != nil {
			if isUniqueViolation(err) {
				return nil, shared.Conflict("Dokumen masih memiliki permintaan persetujuan yang menunggu.")
			}
			return nil, shared.Internal("Gagal membuat permintaan persetujuan pemusnahan stok.", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE stock_disposal SET status = $2, total_value = $3::numeric, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, nextStatus, shared.FormatMoney(estVal)); err != nil {
		return nil, shared.Internal("Gagal memperbarui status pemusnahan stok.", err)
	}
	out, err := loadDisposalTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_disposal_submit", "stock_disposal", &out.ID, &out.BranchID, prev, out, prev.Reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pengajuan pemusnahan stok.", err)
	}
	return out, nil
}

// PostStockDisposal posts a stock disposal document (INV-25, BR-19).
// Disposal of expired batches is explicitly allowed (BlockExpired: false).
func (s *Service) PostStockDisposal(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*StockDisposal, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM stock_disposal WHERE id = $1`, id).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen pemusnahan stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:post", branchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey != "" {
		reqHash := hashRequest("stock_disposal_post", id, fmt.Sprintf("%d", version))
		cachedBytes, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "stock_disposal_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var cached StockDisposal
			if err := json.Unmarshal(cachedBytes, &cached); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &cached, nil
		}
	}

	prev, err := scanDisposal(tx.QueryRow(ctx, "SELECT "+disposalCols+" FROM stock_disposal WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if strings.TrimSpace(prev.Reason) == "" {
		return nil, shared.BadRequest("Alasan pemusnahan stok wajib diisi (INV-25).")
	}
	if prev.Status != "draft" && prev.Status != "approved" {
		if prev.Status == "pending_approval" {
			return nil, shared.Conflict("Dokumen pemusnahan stok masih menunggu persetujuan.")
		}
		return nil, shared.Conflict("Dokumen tidak dapat diposting dari status " + prev.Status + ".")
	}

	periodID, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate)
	if err != nil {
		return nil, err
	}
	_ = periodID

	doc, err := loadDisposalTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}

	if prev.Status == "draft" {
		estVal, err := estimateDisposalValueTx(ctx, tx, doc)
		if err != nil {
			return nil, err
		}
		_, _, _, hasRule, err := findDisposalApprovalRuleTx(ctx, tx, prev.BranchID, estVal)
		if err != nil {
			return nil, err
		}
		if hasRule {
			return nil, shared.Conflict("Dokumen pemusnahan stok memerlukan persetujuan sebelum diposting.")
		}
	}

	var expenseAcct string
	if s.journal != nil {
		if prev.ExpenseAccountID != nil && *prev.ExpenseAccountID != "" {
			expenseAcct = *prev.ExpenseAccountID
		} else {
			expenseAcct, err = ResolveAccountByTypeTx(ctx, tx, "expense")
			if err != nil {
				return nil, err
			}
		}
	}

	postingAt := parsePostingAt(prev.PostingDate)
	totalValue := decimal.Zero
	var journalLines []LedgerJournalLine

	for _, l := range doc.Lines {
		baseQty, _ := decimal.NewFromString(l.BaseQty)

		// AC-39: release reservations if outgoing disposal causes shortage below reserved_qty.
		var curQtyStr string
		if err := tx.QueryRow(ctx, `SELECT qty::text FROM stock_balance WHERE item_id = $1 AND warehouse_id = $2 FOR UPDATE`, l.ItemID, l.WarehouseID).Scan(&curQtyStr); err == nil {
			curQty, _ := decimal.NewFromString(curQtyStr)
			newQty := curQty.Sub(baseQty)
			if !newQty.IsNegative() {
				if _, err := ReleaseReservationsOnShortageTx(ctx, tx, actor, l.ItemID, l.WarehouseID, newQty, meta); err != nil {
					return nil, err
				}
			}
		}

		res, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:           l.ItemID,
			WarehouseID:      l.WarehouseID,
			BranchID:         prev.BranchID,
			PostingAt:        postingAt,
			PostingDate:      prev.PostingDate,
			SourceType:       "STOCK_DISPOSAL",
			SourceID:         prev.ID,
			SourceLineID:     l.ID,
			QtyDelta:         baseQty.Neg(),
			BlockExpired:     false, // BR-19: disposal of expired batch is allowed.
			AllowHoldQuality: true,
			SerialStatusOut:  "dimusnahkan",
			Allocations:      l.Allocations,
		})
		if err != nil {
			return nil, err
		}

		lineCost := res.ValueDelta.Abs()
		totalValue = totalValue.Add(lineCost)
		if _, err := tx.Exec(ctx, `
			UPDATE stock_disposal_line
			SET unit_cost_out = $2::numeric, total_cost_out = $3::numeric
			WHERE id = $1
		`, l.ID, res.UnitCost.StringFixed(6), shared.FormatMoney(lineCost)); err != nil {
			return nil, shared.Internal("Gagal memperbarui nilai baris pemusnahan stok.", err)
		}

		if s.journal != nil && lineCost.IsPositive() {
			stockAcct, err := ResolveStockAccountTx(ctx, tx, l.WarehouseID)
			if err != nil {
				return nil, err
			}
			journalLines = append(journalLines,
				LedgerJournalLine{AccountID: expenseAcct, BranchID: prev.BranchID, Debit: lineCost, Credit: decimal.Zero},
				LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: lineCost},
			)
		}
	}

	docNumber, err := system.NextDocNumberTx(ctx, tx, "STOCK_DISPOSAL", prev.BranchID, prev.PostingDate)
	if err != nil {
		return nil, err
	}

	var journalEntryID *string
	if s.journal != nil {
		finalLines := aggregateDisposalJournalLines(journalLines, "Pemusnahan stok "+docNumber+": "+prev.Reason)
		if len(finalLines) >= 2 {
			eid, err := s.journal.PostJournalTx(ctx, tx, actor, "STOCK_DISPOSAL", prev.ID, "post", prev.PostingDate, "Pemusnahan stok "+docNumber+": "+prev.Reason, false, finalLines, meta)
			if err != nil {
				return nil, err
			}
			if eid != "" {
				journalEntryID = &eid
			}
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE stock_disposal
		SET doc_number = $2, total_value = $3::numeric, journal_entry_id = $4,
		    status = 'posted', posted_by = $5, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docNumber, shared.FormatMoney(totalValue), journalEntryID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status pemusnahan stok.", err)
	}
	out, err := loadDisposalTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_disposal_post", "stock_disposal", &out.ID, &out.BranchID, prev, out, prev.Reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting pemusnahan stok.", err)
	}
	return out, nil
}

// CancelStockDisposal reverses a posted stock disposal (restoring stock and reversing journal).
func (s *Service) CancelStockDisposal(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*StockDisposal, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	prev, err := scanDisposal(tx.QueryRow(ctx, "SELECT "+disposalCols+" FROM stock_disposal WHERE id = $1 FOR UPDATE", id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen pemusnahan stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci dokumen.", err)
	}
	if err := auth.Authorize(actor, "inventory:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "posted" {
		return nil, shared.Conflict("Hanya dokumen posted yang dapat dibatalkan.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, prev.PostingDate); err != nil {
		return nil, err
	}

	doc, err := loadDisposalTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}

	var expenseAcct string
	if s.journal != nil {
		if prev.ExpenseAccountID != nil && *prev.ExpenseAccountID != "" {
			expenseAcct = *prev.ExpenseAccountID
		} else {
			expenseAcct, err = ResolveAccountByTypeTx(ctx, tx, "expense")
			if err != nil {
				return nil, err
			}
		}
	}

	postingAt := time.Now().UTC()
	var journalLines []LedgerJournalLine

	for _, l := range doc.Lines {
		baseQty, _ := decimal.NewFromString(l.BaseQty)
		unitCost, _ := decimal.NewFromString(l.UnitCostOut)
		totalCost, _ := decimal.NewFromString(l.TotalCostOut)
		var valOverride *decimal.Decimal
		if totalCost.IsPositive() {
			valOverride = &totalCost
		}
		res, err := ApplyStockMovementTx(ctx, tx, actor, StockMovementInput{
			ItemID:           l.ItemID,
			WarehouseID:      l.WarehouseID,
			BranchID:         prev.BranchID,
			PostingAt:        postingAt,
			PostingDate:      prev.PostingDate,
			SourceType:       "STOCK_DISPOSAL",
			SourceID:         prev.ID,
			SourceLineID:     l.ID,
			QtyDelta:         baseQty,
			UnitCost:         unitCost,
			ValueDelta:       valOverride,
			IsBonusSample:    totalCost.IsZero(),
			AllowHoldQuality: true,
			SerialStatusIn:   "di_gudang",
			Allocations:      l.Allocations,
		})
		if err != nil {
			return nil, err
		}
		if s.journal != nil && res.ValueDelta.IsPositive() {
			stockAcct, err := ResolveStockAccountTx(ctx, tx, l.WarehouseID)
			if err != nil {
				return nil, err
			}
			journalLines = append(journalLines,
				LedgerJournalLine{AccountID: stockAcct, BranchID: prev.BranchID, Debit: res.ValueDelta, Credit: decimal.Zero},
				LedgerJournalLine{AccountID: expenseAcct, BranchID: prev.BranchID, Debit: decimal.Zero, Credit: res.ValueDelta},
			)
		}
	}

	var reversalJournalID *string
	if s.journal != nil {
		finalLines := aggregateDisposalJournalLines(journalLines, "Batal pemusnahan stok: "+reason)
		if len(finalLines) >= 2 {
			eid, err := s.journal.PostJournalTx(ctx, tx, actor, "STOCK_DISPOSAL", prev.ID, "reverse", prev.PostingDate, "Batal pemusnahan stok: "+reason, false, finalLines, meta)
			if err != nil {
				return nil, err
			}
			if eid != "" {
				reversalJournalID = &eid
			}
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE stock_disposal
		SET status = 'cancelled', cancel_reason = $2, reversal_journal_entry_id = $3,
		    cancelled_by = $4, cancelled_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, reversalJournalID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan pemusnahan stok.", err)
	}
	out, err := loadDisposalTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "stock_disposal_cancel", "stock_disposal", &out.ID, &out.BranchID, prev, out, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan pemusnahan stok.", err)
	}
	return out, nil
}
