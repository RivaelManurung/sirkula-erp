package fulfillment

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// MobileLookupResult contains item and branch-scoped stock info from a barcode/SKU/batch/serial scan (INV-13).
type MobileLookupResult struct {
	MatchedBy string            `json:"matchedBy"`
	Code      string            `json:"code"`
	ItemID    string            `json:"itemId"`
	SKU       string            `json:"sku"`
	ItemName  string            `json:"itemName"`
	UOMID     string            `json:"uomId"`
	UOMCode   string            `json:"uomCode"`
	HasBatch  bool              `json:"hasBatch"`
	HasSerial bool              `json:"hasSerial"`
	HasExpiry bool              `json:"hasExpiry"`
	TotalQty  string            `json:"totalQty"`
	Batch     *MobileBatchInfo  `json:"batch,omitempty"`
	Serial    *MobileSerialInfo `json:"serial,omitempty"`
	Stocks    []MobileStockRow  `json:"stocks"`
}

// MobileStockRow summarizes stock in one accessible warehouse.
type MobileStockRow struct {
	WarehouseID   string `json:"warehouseId"`
	WarehouseCode string `json:"warehouseCode"`
	WarehouseName string `json:"warehouseName"`
	BranchID      string `json:"branchId"`
	BranchCode    string `json:"branchCode"`
	Qty           string `json:"qty"`
	ReservedQty   string `json:"reservedQty"`
	AvailableQty  string `json:"availableQty"`
}

// MobileBatchInfo describes a matched batch.
type MobileBatchInfo struct {
	ID            string  `json:"id"`
	BatchNo       string  `json:"batchNo"`
	ExpiryDate    *string `json:"expiryDate,omitempty"`
	QualityStatus string  `json:"qualityStatus"`
}

// MobileSerialInfo describes a matched serial.
type MobileSerialInfo struct {
	ID            string  `json:"id"`
	SerialNo      string  `json:"serialNo"`
	WarehouseID   *string `json:"warehouseId,omitempty"`
	Status        string  `json:"status"`
	QualityStatus string  `json:"qualityStatus"`
}

// MobileActionInput describes a quick validated scan action (INV-13).
type MobileActionInput struct {
	Action        string `json:"action"` // receive | pick | transfer | count
	Code          string `json:"code"`
	BranchID      string `json:"branchId"`
	WarehouseID   string `json:"warehouseId"`
	ToWarehouseID string `json:"toWarehouseId"`
	Qty           string `json:"qty"`
	BatchNo       string `json:"batchNo"`
	SerialNo      string `json:"serialNo"`
	Reference     string `json:"reference"`
	Notes         string `json:"notes"`
}

// MobileActionResult returns the validated action outcome and audit reference.
type MobileActionResult struct {
	Action        string    `json:"action"`
	Valid         bool      `json:"valid"`
	Code          string    `json:"code"`
	ItemID        string    `json:"itemId"`
	SKU           string    `json:"sku"`
	ItemName      string    `json:"itemName"`
	BranchID      string    `json:"branchId"`
	WarehouseID   string    `json:"warehouseId"`
	ToWarehouseID *string   `json:"toWarehouseId,omitempty"`
	Qty           string    `json:"qty"`
	CurrentQty    string    `json:"currentQty"`
	Reference     *string   `json:"reference,omitempty"`
	Message       string    `json:"message"`
	RecordedAt    time.Time `json:"recordedAt"`
}

// MobileLookup searches item_barcode, item.sku, batch.batch_no, and serial.serial_no
// and returns item/stock summary scoped to the actor's accessible branches (INV-13).
func (s *Service) MobileLookup(ctx context.Context, actor *auth.Actor, code, branchID string) (*MobileLookupResult, error) {
	code = strings.TrimSpace(code)
	branchID = strings.TrimSpace(branchID)
	if code == "" {
		return nil, shared.BadRequest("Kode scan wajib diisi.")
	}
	if err := auth.Authorize(actor, "inventory:view", branchID); err != nil {
		return nil, err
	}
	allowedBranches := actor.AllowedBranchIDs("inventory:view")
	if branchID != "" {
		allowedBranches = []string{branchID}
	}
	if len(allowedBranches) == 0 {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang mana pun.")
	}

	var matchedBy, itemID string
	var batchInfo *MobileBatchInfo
	var serialInfo *MobileSerialInfo

	// 1. Check item_barcode
	err := s.pool.QueryRow(ctx, `SELECT item_id FROM item_barcode WHERE barcode = $1 LIMIT 1`, code).Scan(&itemID)
	if err == nil {
		matchedBy = "barcode"
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal mencari barcode barang.", err)
	}

	// 2. Check item.sku
	if itemID == "" {
		err = s.pool.QueryRow(ctx, `SELECT id FROM item WHERE sku = $1 LIMIT 1`, code).Scan(&itemID)
		if err == nil {
			matchedBy = "sku"
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Internal("Gagal mencari SKU barang.", err)
		}
	}

	// 3. Check batch.batch_no
	if itemID == "" {
		var b MobileBatchInfo
		err = s.pool.QueryRow(ctx, `
			SELECT id, item_id, batch_no, expiry_date::text, quality_status
			FROM batch
			WHERE batch_no = $1
			  AND EXISTS (SELECT 1 FROM stock_ledger sl WHERE sl.batch_id = batch.id AND sl.branch_id = ANY($2::text[]))
			LIMIT 1
		`, code, allowedBranches).Scan(&b.ID, &itemID, &b.BatchNo, &b.ExpiryDate, &b.QualityStatus)
		if err == nil {
			matchedBy = "batch"
			batchInfo = &b
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Internal("Gagal mencari nomor batch.", err)
		}
	}

	// 4. Check serial.serial_no
	if itemID == "" {
		var ser MobileSerialInfo
		err = s.pool.QueryRow(ctx, `
			SELECT id, item_id, serial_no, warehouse_id, status, quality_status
			FROM serial
			WHERE serial_no = $1
			  AND (EXISTS (
				SELECT 1 FROM warehouse w WHERE w.id = serial.warehouse_id AND w.branch_id = ANY($2::text[])
			  ) OR (serial.warehouse_id IS NULL AND EXISTS (
				SELECT 1 FROM stock_ledger sl WHERE sl.serial_id = serial.id AND sl.branch_id = ANY($2::text[])
			  )))
			LIMIT 1
		`, code, allowedBranches).Scan(&ser.ID, &itemID, &ser.SerialNo, &ser.WarehouseID, &ser.Status, &ser.QualityStatus)
		if err == nil {
			matchedBy = "serial"
			serialInfo = &ser
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Internal("Gagal mencari nomor seri.", err)
		}
	}

	if itemID == "" {
		return nil, shared.NotFound("Kode barcode/SKU/batch/serial tidak ditemukan: " + code)
	}

	res := &MobileLookupResult{
		MatchedBy: matchedBy,
		Code:      code,
		ItemID:    itemID,
		Batch:     batchInfo,
		Serial:    serialInfo,
		Stocks:    make([]MobileStockRow, 0),
	}

	err = s.pool.QueryRow(ctx, `
		SELECT i.sku, i.name, i.base_uom_id, u.code, i.has_batch, i.has_serial, i.has_expiry
		FROM item i
		JOIN uom u ON u.id = i.base_uom_id
		WHERE i.id = $1
	`, itemID).Scan(&res.SKU, &res.ItemName, &res.UOMID, &res.UOMCode, &res.HasBatch, &res.HasSerial, &res.HasExpiry)
	if err != nil {
		return nil, shared.Internal("Gagal membaca detail barang.", err)
	}

	stockQuery := `
		SELECT sb.warehouse_id, w.code, w.name, w.branch_id, b.code,
		       sb.qty::text, sb.reserved_qty::text
		FROM stock_balance sb
		JOIN warehouse w ON w.id = sb.warehouse_id
		JOIN branch b ON b.id = w.branch_id
		WHERE sb.item_id = $1 AND w.branch_id = ANY($2)
	`
	args := []any{itemID, allowedBranches}
	if branchID != "" {
		stockQuery += ` AND w.branch_id = $3`
		args = append(args, branchID)
	}
	stockQuery += ` ORDER BY b.code ASC, w.code ASC`

	rows, err := s.pool.Query(ctx, stockQuery, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca saldo stok gudang.", err)
	}
	defer rows.Close()

	total := decimal.Zero
	for rows.Next() {
		var row MobileStockRow
		var qtyStr, resStr string
		if err := rows.Scan(&row.WarehouseID, &row.WarehouseCode, &row.WarehouseName, &row.BranchID, &row.BranchCode, &qtyStr, &resStr); err != nil {
			return nil, shared.Internal("Gagal memindai saldo stok gudang.", err)
		}
		q, _ := decimal.NewFromString(qtyStr)
		r, _ := decimal.NewFromString(resStr)
		avail := q.Sub(r)
		if avail.IsNegative() {
			avail = decimal.Zero
		}
		row.Qty = shared.FormatQty(q)
		row.ReservedQty = shared.FormatQty(r)
		row.AvailableQty = shared.FormatQty(avail)
		total = total.Add(q)
		res.Stocks = append(res.Stocks, row)
	}
	res.TotalQty = shared.FormatQty(total)

	return res, nil
}

// MobileAction validates and audits a quick warehouse scan action (receive|pick|transfer|count) (INV-13).
func (s *Service) MobileAction(ctx context.Context, actor *auth.Actor, in MobileActionInput, meta system.AuditMeta) (*MobileActionResult, error) {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "receive", "pick", "transfer", "count":
	default:
		return nil, shared.BadRequest("Aksi tidak valid. Gunakan receive, pick, transfer, atau count.")
	}

	in.Code = strings.TrimSpace(in.Code)
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.WarehouseID = strings.TrimSpace(in.WarehouseID)
	in.ToWarehouseID = strings.TrimSpace(in.ToWarehouseID)
	if in.Code == "" || in.WarehouseID == "" {
		return nil, shared.BadRequest("Kode scan dan gudang wajib diisi.")
	}
	qty, err := shared.ParseQty(in.Qty)
	if err != nil {
		return nil, err
	}
	if action == "count" {
		if qty.IsNegative() {
			return nil, shared.BadRequest("Jumlah hitung fisik tidak boleh negatif.")
		}
	} else if !qty.IsPositive() {
		return nil, shared.BadRequest("Jumlah aksi harus lebih dari 0.")
	}

	// Verify warehouse and branch access.
	var whBranchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1`, in.WarehouseID).Scan(&whBranchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Gudang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca data gudang.", err)
	}
	if err := requireBranchAccess(actor, whBranchID); err != nil {
		return nil, err
	}
	if in.BranchID != "" && in.BranchID != whBranchID {
		return nil, shared.BadRequest("Gudang tidak berada pada cabang yang dipilih.")
	}
	in.BranchID = whBranchID

	if action == "transfer" {
		if in.ToWarehouseID == "" {
			return nil, shared.BadRequest("Gudang tujuan wajib diisi untuk aksi transfer.")
		}
		if in.ToWarehouseID == in.WarehouseID {
			return nil, shared.BadRequest("Gudang tujuan harus berbeda dengan gudang asal.")
		}
		var toBranchID string
		if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1`, in.ToWarehouseID).Scan(&toBranchID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.NotFound("Gudang tujuan tidak ditemukan.")
			}
			return nil, shared.Internal("Gagal membaca gudang tujuan.", err)
		}
		if err := requireBranchAccess(actor, toBranchID); err != nil {
			return nil, err
		}
	}

	lookup, err := s.MobileLookup(ctx, actor, in.Code, in.BranchID)
	if err != nil {
		return nil, err
	}

	currentQty := decimal.Zero
	for _, st := range lookup.Stocks {
		if st.WarehouseID == in.WarehouseID {
			currentQty, _ = decimal.NewFromString(st.Qty)
			break
		}
	}

	if (action == "pick" || action == "transfer") && currentQty.LessThan(qty) {
		return nil, shared.Conflict("Stok di gudang tidak mencukupi untuk " + action + ": tersedia " + shared.FormatQty(currentQty) + ", diminta " + shared.FormatQty(qty) + ".")
	}

	var msg string
	switch action {
	case "receive":
		msg = "Validasi penerimaan scan berhasil; siap diposting melalui Penerimaan Barang."
	case "pick":
		msg = "Validasi pengambilan scan berhasil; stok mencukupi."
	case "transfer":
		msg = "Validasi transfer scan berhasil; stok asal mencukupi."
	case "count":
		diff := qty.Sub(currentQty)
		msg = "Validasi hitung fisik tercatat. Selisih terhadap saldo sistem: " + shared.FormatQty(diff) + "."
	}

	now := time.Now().UTC()
	res := &MobileActionResult{
		Action:        action,
		Valid:         true,
		Code:          in.Code,
		ItemID:        lookup.ItemID,
		SKU:           lookup.SKU,
		ItemName:      lookup.ItemName,
		BranchID:      in.BranchID,
		WarehouseID:   in.WarehouseID,
		ToWarehouseID: emptyToNil(in.ToWarehouseID),
		Qty:           shared.FormatQty(qty),
		CurrentQty:    shared.FormatQty(currentQty),
		Reference:     emptyToNil(in.Reference),
		Message:       msg,
		RecordedAt:    now,
	}

	auditID := shared.NewID("mob")
	if err := system.WriteAuditPool(ctx, s.pool, actor, "mobile_"+action, "warehouse_mobile", &auditID, &in.BranchID, nil, res, strings.TrimSpace(in.Notes), meta); err != nil {
		return nil, err
	}

	return res, nil
}
