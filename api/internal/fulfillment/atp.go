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
)

// ATPResult describes the Available-To-Promise computation for an item (SAL-16).
type ATPResult struct {
	ItemID           string  `json:"itemId"`
	SKU              string  `json:"sku"`
	ItemName         string  `json:"itemName"`
	UOMCode          string  `json:"uomCode"`
	WarehouseID      *string `json:"warehouseId,omitempty"`
	BranchID         *string `json:"branchId,omitempty"`
	OnHandQty        string  `json:"onHandQty"`
	ReservedQty      string  `json:"reservedQty"`
	AvailableQty     string  `json:"availableQty"`
	IncomingQty      string  `json:"incomingQty"`
	RequiredQty      string  `json:"requiredQty"`
	LeadTimeDays     int     `json:"leadTimeDays"`
	CanFulfillNow    bool    `json:"canFulfillNow"`
	PromisedShipDate string  `json:"promisedShipDate"`
	EarliestPOETA    *string `json:"earliestPoEta,omitempty"`
}

// GetATP computes Available-To-Promise stock, reservations, incoming open PO qty,
// lead time, and promised ship date (SAL-16).
func (s *Service) GetATP(
	ctx context.Context,
	actor *auth.Actor,
	itemID, warehouseID, branchID, requiredQtyRaw string,
) (*ATPResult, error) {
	itemID = strings.TrimSpace(itemID)
	warehouseID = strings.TrimSpace(warehouseID)
	branchID = strings.TrimSpace(branchID)

	if itemID == "" {
		return nil, shared.BadRequest("Barang wajib dipilih.")
	}
	permissions := []string{"inventory:view", "sales_orders:view"}
	if err := auth.AuthorizeAny(actor, permissions, branchID); err != nil {
		return nil, err
	}

	requiredQty := decimal.NewFromInt(1)
	if strings.TrimSpace(requiredQtyRaw) != "" {
		parsed, err := shared.ParseQty(requiredQtyRaw)
		if err != nil {
			return nil, err
		}
		if parsed.IsNegative() {
			return nil, shared.BadRequest("Jumlah kebutuhan tidak boleh negatif.")
		}
		requiredQty = parsed
	}

	// If warehouseID is provided, enforce branch access on that warehouse.
	if warehouseID != "" {
		var whBranchID string
		err := s.pool.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1`, warehouseID).Scan(&whBranchID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.NotFound("Gudang tidak ditemukan.")
			}
			return nil, shared.Internal("Gagal membaca data gudang.", err)
		}
		if err := auth.AuthorizeAny(actor, permissions, whBranchID); err != nil {
			return nil, err
		}
		if branchID == "" {
			branchID = whBranchID
		}
	}

	var sku, itemName, uomCode string
	var leadTimeDays *int
	err := s.pool.QueryRow(ctx, `
		SELECT i.sku, i.name, u.code, i.lead_time_days
		FROM item i
		JOIN uom u ON u.id = i.base_uom_id
		WHERE i.id = $1
	`, itemID).Scan(&sku, &itemName, &uomCode, &leadTimeDays)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca data barang.", err)
	}

	ltDays := 0
	if leadTimeDays != nil && *leadTimeDays > 0 {
		ltDays = *leadTimeDays
	}

	allowedBranches := actor.AllowedBranchIDsForAny(permissions...)
	if len(allowedBranches) == 0 {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang mana pun.")
	}

	// Compute on-hand and reserved quantities scoped to actor branches (and optional warehouse/branch).
	balQuery := `
		SELECT COALESCE(SUM(sb.qty), 0)::text, COALESCE(SUM(sb.reserved_qty), 0)::text
		FROM stock_balance sb
		JOIN warehouse w ON w.id = sb.warehouse_id
		WHERE sb.item_id = $1
		  AND w.branch_id = ANY($2)
	`
	balArgs := []any{itemID, allowedBranches}
	idx := 3
	if branchID != "" {
		balQuery += ` AND w.branch_id = $` + itoa(idx)
		balArgs = append(balArgs, branchID)
		idx++
	}
	if warehouseID != "" {
		balQuery += ` AND sb.warehouse_id = $` + itoa(idx)
		balArgs = append(balArgs, warehouseID)
	}

	var onHandStr, reservedStr string
	if err := s.pool.QueryRow(ctx, balQuery, balArgs...).Scan(&onHandStr, &reservedStr); err != nil {
		return nil, shared.Internal("Gagal membaca saldo stok untuk ATP.", err)
	}
	onHandQty, err := decimal.NewFromString(onHandStr)
	if err != nil {
		return nil, shared.Internal("Format saldo stok tidak valid.", err)
	}
	reservedQty, err := decimal.NewFromString(reservedStr)
	if err != nil {
		return nil, shared.Internal("Format reservasi stok tidak valid.", err)
	}
	availableQty := onHandQty.Sub(reservedQty)
	if availableQty.IsNegative() {
		availableQty = decimal.Zero
	}

	// Compute incoming quantity from open posted/approved purchase orders.
	poQuery := `
		SELECT
			COALESCE(SUM(GREATEST((pol.qty - pol.qty_received) * pol.conversion_factor, 0)), 0)::text,
			MIN(po.posting_date)::text
		FROM purchase_order_line pol
		JOIN purchase_order po ON po.id = pol.po_id
		WHERE pol.item_id = $1
		  AND po.status IN ('approved', 'posted')
		  AND po.short_closed = false
		  AND (pol.qty - pol.qty_received) > 0
		  AND po.branch_id = ANY($2)
	`
	poArgs := []any{itemID, allowedBranches}
	pIdx := 3
	if branchID != "" {
		poQuery += ` AND po.branch_id = $` + itoa(pIdx)
		poArgs = append(poArgs, branchID)
		pIdx++
	}
	if warehouseID != "" {
		poQuery += ` AND COALESCE(pol.warehouse_id, po.warehouse_id) = $` + itoa(pIdx)
		poArgs = append(poArgs, warehouseID)
	}

	var incomingStr string
	var minPODate *string
	if err := s.pool.QueryRow(ctx, poQuery, poArgs...).Scan(&incomingStr, &minPODate); err != nil {
		return nil, shared.Internal("Gagal membaca pesanan pembelian terbuka.", err)
	}
	incomingQty, err := decimal.NewFromString(incomingStr)
	if err != nil {
		return nil, shared.Internal("Format jumlah masuk tidak valid.", err)
	}

	today := time.Now().UTC().Truncate(24 * time.Hour)
	canFulfillNow := availableQty.GreaterThanOrEqual(requiredQty)
	promisedDate := today

	var earliestPOETA *string
	if minPODate != nil && strings.TrimSpace(*minPODate) != "" {
		if parsedDate, err := time.Parse("2006-01-02", strings.TrimSpace(*minPODate)); err == nil {
			eta := parsedDate
			if ltDays > 0 {
				eta = eta.AddDate(0, 0, ltDays)
			}
			etaStr := eta.Format("2006-01-02")
			earliestPOETA = &etaStr
		}
	}

	if !canFulfillNow {
		shortage := requiredQty.Sub(availableQty)
		if incomingQty.GreaterThanOrEqual(shortage) && earliestPOETA != nil {
			if etaDate, err := time.Parse("2006-01-02", *earliestPOETA); err == nil && etaDate.After(today) {
				promisedDate = etaDate
			} else if ltDays > 0 {
				promisedDate = today.AddDate(0, 0, ltDays)
			}
		} else if ltDays > 0 {
			promisedDate = today.AddDate(0, 0, ltDays)
		}
	}

	return &ATPResult{
		ItemID:           itemID,
		SKU:              sku,
		ItemName:         itemName,
		UOMCode:          uomCode,
		WarehouseID:      emptyToNil(warehouseID),
		BranchID:         emptyToNil(branchID),
		OnHandQty:        shared.FormatQty(onHandQty),
		ReservedQty:      shared.FormatQty(reservedQty),
		AvailableQty:     shared.FormatQty(availableQty),
		IncomingQty:      shared.FormatQty(incomingQty),
		RequiredQty:      shared.FormatQty(requiredQty),
		LeadTimeDays:     ltDays,
		CanFulfillNow:    canFulfillNow,
		PromisedShipDate: promisedDate.Format("2006-01-02"),
		EarliestPOETA:    earliestPOETA,
	}, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
