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

// RestockSuggestion represents a reorder suggestion per item and warehouse (INV-09).
type RestockSuggestion struct {
	ItemID        string `json:"itemId"`
	SKU           string `json:"sku"`
	ItemName      string `json:"itemName"`
	UOMID         string `json:"uomId"`
	UOMCode       string `json:"uomCode"`
	BranchID      string `json:"branchId"`
	BranchCode    string `json:"branchCode"`
	WarehouseID   string `json:"warehouseId"`
	WarehouseName string `json:"warehouseName"`
	OnHandQty     string `json:"onHandQty"`
	ReservedQty   string `json:"reservedQty"`
	IncomingQty   string `json:"incomingQty"`
	MinStockQty   string `json:"minStockQty"`
	MaxStockQty   string `json:"maxStockQty"`
	ReorderQty    string `json:"reorderQty"`
	Scope         string `json:"scope"`
	LeadTimeDays  int    `json:"leadTimeDays"`
	ProjectedQty  string `json:"projectedQty"`
	SuggestedQty  string `json:"suggestedQty"`
}

// GeneratePRLineInput is a single requested line for generating a draft PR from restock suggestions.
type GeneratePRLineInput struct {
	ItemID      string `json:"itemId"`
	WarehouseID string `json:"warehouseId"`
	UOMID       string `json:"uomId"`
	Qty         string `json:"qty"`
	Notes       string `json:"notes"`
}

// GeneratePRInput is the payload for POST /api/inventory/restock-suggestions/generate-pr (INV-09).
type GeneratePRInput struct {
	BranchID   string                `json:"branchId"`
	DocDate    string                `json:"docDate"`
	NeededDate string                `json:"neededDate"`
	Notes      string                `json:"notes"`
	Lines      []GeneratePRLineInput `json:"lines"`
}

// GetRestockSuggestions computes restock suggestions for stock items where min_stock_qty > 0 (INV-09).
// Only active regular warehouses are included (transit and quarantine are excluded).
// When warehouseID is empty, balances are aggregated globally per item across accessible regular warehouses.
func (s *Service) GetRestockSuggestions(ctx context.Context, actor *auth.Actor, branchID, warehouseID string) ([]RestockSuggestion, error) {
	branchID = strings.TrimSpace(branchID)
	permissions := []string{"inventory:view", "purchase_orders:view"}
	if err := auth.AuthorizeAny(actor, permissions, branchID); err != nil {
		return nil, err
	}
	warehouseID = strings.TrimSpace(warehouseID)
	scope := "global"
	if warehouseID != "" {
		scope = "warehouse"
	}

	whWhere := `w.branch_id = ANY($1) AND w.active = true AND w.type = 'regular'`
	args := []any{actor.AllowedBranchIDsForAny(permissions...)}
	idx := 2
	if branchID != "" {
		whWhere += fmt.Sprintf(" AND w.branch_id = $%d", idx)
		args = append(args, branchID)
		idx++
	}
	if warehouseID != "" {
		whWhere += fmt.Sprintf(" AND w.id = $%d", idx)
		args = append(args, warehouseID)
		idx++
	}

	var query string
	if warehouseID != "" {
		// A-04: item.min_stock_qty is a global threshold across all regular warehouses.
		// Do not apply the global minimum to a single warehouse; when filtered by warehouse,
		// only surface items with a negative projected balance in that warehouse.
		query = fmt.Sprintf(`
			WITH incoming AS (
				SELECT pol.item_id,
				       COALESCE(pol.warehouse_id, po.warehouse_id) AS warehouse_id,
				       SUM(GREATEST(pol.qty - pol.qty_received, 0) * pol.conversion_factor) AS incoming_qty
				FROM purchase_order_line pol
				JOIN purchase_order po ON po.id = pol.po_id
				WHERE po.status IN ('approved', 'posted')
				  AND po.short_closed = false
				  AND pol.qty > pol.qty_received
				GROUP BY pol.item_id, COALESCE(pol.warehouse_id, po.warehouse_id)
			)
			SELECT i.id, i.sku, i.name, i.base_uom_id, u.code,
			       w.branch_id, b.code, w.id, w.name,
			       COALESCE(sb.qty, 0)::text,
			       COALESCE(sb.reserved_qty, 0)::text,
			       COALESCE(inc.incoming_qty, 0)::text,
			       '0'::text,
			       '0'::text,
			       COALESCE(i.reorder_qty, 0)::text,
			       COALESCE(i.lead_time_days, 0)
			FROM item i
			JOIN uom u ON u.id = i.base_uom_id
			CROSS JOIN warehouse w
			JOIN branch b ON b.id = w.branch_id
			LEFT JOIN stock_balance sb ON sb.item_id = i.id AND sb.warehouse_id = w.id
			LEFT JOIN incoming inc ON inc.item_id = i.id AND inc.warehouse_id = w.id
			WHERE %s
			  AND i.item_type = 'stock' AND i.active = true AND i.is_template = false AND i.is_bundle = false
			  AND (COALESCE(sb.qty, 0) - COALESCE(sb.reserved_qty, 0) + COALESCE(inc.incoming_qty, 0)) < 0
			ORDER BY b.code ASC, w.name ASC, i.sku ASC
		`, whWhere)
	} else {
		query = fmt.Sprintf(`
			WITH reg_wh AS (
				SELECT w.id, w.branch_id, b.code AS branch_code, w.name AS warehouse_name
				FROM warehouse w
				JOIN branch b ON b.id = w.branch_id
				WHERE %s
			),
			primary_wh AS (
				SELECT id, branch_id, branch_code, warehouse_name
				FROM reg_wh
				ORDER BY branch_code ASC, warehouse_name ASC, id ASC
				LIMIT 1
			),
			bal AS (
				SELECT sb.item_id,
				       COALESCE(SUM(sb.qty), 0) AS on_hand_qty,
				       COALESCE(SUM(sb.reserved_qty), 0) AS reserved_qty
				FROM stock_balance sb
				JOIN reg_wh w ON w.id = sb.warehouse_id
				GROUP BY sb.item_id
			),
			incoming AS (
				SELECT pol.item_id,
				       SUM(GREATEST(pol.qty - pol.qty_received, 0) * pol.conversion_factor) AS incoming_qty
				FROM purchase_order_line pol
				JOIN purchase_order po ON po.id = pol.po_id
				JOIN reg_wh w ON w.id = COALESCE(pol.warehouse_id, po.warehouse_id)
				WHERE po.status IN ('approved', 'posted')
				  AND po.short_closed = false
				  AND pol.qty > pol.qty_received
				GROUP BY pol.item_id
			)
			SELECT i.id, i.sku, i.name, i.base_uom_id, u.code,
			       pw.branch_id, pw.branch_code, pw.id, pw.warehouse_name,
			       COALESCE(bal.on_hand_qty, 0)::text,
			       COALESCE(bal.reserved_qty, 0)::text,
			       COALESCE(inc.incoming_qty, 0)::text,
			       COALESCE(i.min_stock_qty, 0)::text,
			       COALESCE(i.max_stock_qty, 0)::text,
			       COALESCE(i.reorder_qty, 0)::text,
			       COALESCE(i.lead_time_days, 0)
			FROM item i
			JOIN uom u ON u.id = i.base_uom_id
			JOIN primary_wh pw ON true
			LEFT JOIN bal ON bal.item_id = i.id
			LEFT JOIN incoming inc ON inc.item_id = i.id
			WHERE i.item_type = 'stock' AND i.active = true AND i.is_template = false AND i.is_bundle = false
			  AND (COALESCE(i.min_stock_qty, 0) > 0 OR COALESCE(bal.on_hand_qty, 0) - COALESCE(bal.reserved_qty, 0) + COALESCE(inc.incoming_qty, 0) < COALESCE(i.min_stock_qty, 0))
			ORDER BY i.sku ASC
		`, whWhere)
	}

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, shared.Internal("Gagal menghitung saran restock.", err)
	}
	defer rows.Close()

	out := []RestockSuggestion{}
	for rows.Next() {
		var (
			itemID, sku, itemName, uomID, uomCode string
			bID, bCode, wID, wName                string
			onHandStr, reservedStr, incomingStr   string
			minStr, maxStr, reorderStr            string
			leadTimeDays                          int
		)
		if err := rows.Scan(
			&itemID, &sku, &itemName, &uomID, &uomCode,
			&bID, &bCode, &wID, &wName,
			&onHandStr, &reservedStr, &incomingStr,
			&minStr, &maxStr, &reorderStr, &leadTimeDays,
		); err != nil {
			return nil, shared.Internal("Gagal memindai saran restock.", err)
		}

		onHand, _ := decimal.NewFromString(onHandStr)
		reserved, _ := decimal.NewFromString(reservedStr)
		incoming, _ := decimal.NewFromString(incomingStr)
		minQty, _ := decimal.NewFromString(minStr)
		maxQty, _ := decimal.NewFromString(maxStr)
		reorderQty, _ := decimal.NewFromString(reorderStr)

		projected := onHand.Sub(reserved).Add(incoming)
		if !minQty.IsPositive() && !projected.LessThan(minQty) {
			continue
		}

		suggested := decimal.Zero
		if projected.LessThan(minQty) {
			shortage := minQty.Sub(projected)
			if maxQty.GreaterThan(minQty) {
				suggested = maxQty.Sub(projected)
			} else if reorderQty.IsPositive() {
				// Use configured reorder_qty as minimum order quantity / batch when max is unset.
				suggested = shortage
				if suggested.LessThan(reorderQty) {
					suggested = reorderQty
				}
			} else {
				suggested = shortage
			}
		}

		out = append(out, RestockSuggestion{
			ItemID:        itemID,
			SKU:           sku,
			ItemName:      itemName,
			UOMID:         uomID,
			UOMCode:       uomCode,
			BranchID:      bID,
			BranchCode:    bCode,
			WarehouseID:   wID,
			WarehouseName: wName,
			OnHandQty:     shared.FormatQty(onHand),
			ReservedQty:   shared.FormatQty(reserved),
			IncomingQty:   shared.FormatQty(incoming),
			MinStockQty:   shared.FormatQty(minQty),
			MaxStockQty:   shared.FormatQty(maxQty),
			ReorderQty:    shared.FormatQty(reorderQty),
			Scope:         scope,
			LeadTimeDays:  leadTimeDays,
			ProjectedQty:  shared.FormatQty(projected),
			SuggestedQty:  shared.FormatQty(suggested),
		})
	}
	return out, rows.Err()
}

// GeneratePRFromSuggestions creates a draft purchase_request with lines from restock suggestions (INV-09).
func (s *Service) GeneratePRFromSuggestions(ctx context.Context, actor *auth.Actor, in GeneratePRInput, meta system.AuditMeta) (map[string]any, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "purchase_orders:create", in.BranchID); err != nil {
		return nil, err
	}
	if in.BranchID == "" {
		return nil, shared.BadRequest("Cabang wajib dipilih.")
	}
	if err := requireBranchAccess(actor, in.BranchID); err != nil {
		return nil, err
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Minimal 1 baris barang wajib diisi untuk membuat permintaan pembelian.")
	}

	docDate := parseDateOrToday(in.DocDate)
	var neededDate *string
	if strings.TrimSpace(in.NeededDate) != "" {
		d := strings.TrimSpace(in.NeededDate)
		neededDate = &d
	}

	type parsedLine struct {
		itemID      string
		description string
		uomID       string
		qty         decimal.Decimal
		notes       *string
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	parsed := make([]parsedLine, 0, len(in.Lines))
	for i, l := range in.Lines {
		itemID := strings.TrimSpace(l.ItemID)
		if itemID == "" {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: barang wajib dipilih.", i+1))
		}
		qty, err := shared.ParseQty(l.Qty)
		if err != nil {
			return nil, err
		}
		if !qty.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: kuantitas harus lebih dari 0.", i+1))
		}

		var itemName, baseUOMID string
		err = tx.QueryRow(ctx, `SELECT name, base_uom_id FROM item WHERE id = $1`, itemID).Scan(&itemName, &baseUOMID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound(fmt.Sprintf("Baris %d: barang tidak ditemukan.", i+1))
		}
		if err != nil {
			return nil, shared.Internal("Gagal membaca data barang.", err)
		}

		uomID := strings.TrimSpace(l.UOMID)
		if uomID == "" {
			uomID = baseUOMID
		}

		parsed = append(parsed, parsedLine{
			itemID:      itemID,
			description: itemName,
			uomID:       uomID,
			qty:         qty,
			notes:       emptyToNil(l.Notes),
		})
	}

	prID := shared.NewID("prq")
	_, err = tx.Exec(ctx, `
		INSERT INTO purchase_request (
			id, branch_id, doc_date, needed_date, requester_id,
			status, version, notes, created_by
		) VALUES ($1, $2, $3::date, $4::date, $5, 'draft', 1, $6, $5)
	`, prID, in.BranchID, docDate, neededDate, actor.ID, emptyToNil(in.Notes))
	if err != nil {
		return nil, shared.Internal("Gagal membuat permintaan pembelian.", err)
	}

	respLines := make([]map[string]any, 0, len(parsed))
	for i, l := range parsed {
		lineID := shared.NewID("prl")
		_, err = tx.Exec(ctx, `
			INSERT INTO purchase_request_line (id, request_id, line_no, item_id, description, uom_id, qty, notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8)
		`, lineID, prID, i+1, l.itemID, l.description, l.uomID, shared.FormatQty(l.qty), l.notes)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris permintaan pembelian.", err)
		}
		respLines = append(respLines, map[string]any{
			"id":          lineID,
			"lineNo":      i + 1,
			"itemId":      l.itemID,
			"description": l.description,
			"uomId":       l.uomID,
			"qty":         shared.FormatQty(l.qty),
			"notes":       l.notes,
		})
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "restock_generate_pr", "purchase_request", &prID, &in.BranchID, nil, map[string]any{
		"lineCount": len(parsed),
		"docDate":   docDate,
	}, "Buat permintaan pembelian draft dari saran restock", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan permintaan pembelian.", err)
	}

	return map[string]any{
		"id":          prID,
		"branchId":    in.BranchID,
		"docDate":     docDate,
		"neededDate":  neededDate,
		"requesterId": actor.ID,
		"status":      "draft",
		"version":     1,
		"notes":       emptyToNil(in.Notes),
		"createdAt":   time.Now().UTC(),
		"lines":       respLines,
	}, nil
}
