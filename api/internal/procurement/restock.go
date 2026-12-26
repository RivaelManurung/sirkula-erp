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

// GetRestockSuggestions computes restock suggestions for stock items where min_stock_qty > 0 or projectedQty < minStockQty (INV-09).
func (s *Service) GetRestockSuggestions(ctx context.Context, actor *auth.Actor, branchID, warehouseID string) ([]RestockSuggestion, error) {
	if err := auth.AuthorizeAny(actor, []string{"inventory:view", "purchase_orders:view"}, branchID); err != nil {
		return nil, err
	}
	branchID = strings.TrimSpace(branchID)
	warehouseID = strings.TrimSpace(warehouseID)
	if branchID != "" {
		if err := requireBranchAccess(actor, branchID); err != nil {
			return nil, err
		}
	}

	where := `WHERE w.branch_id = ANY($1) AND i.item_type = 'stock' AND i.active = true AND i.is_template = false AND i.is_bundle = false`
	args := []any{actor.BranchIDs}
	idx := 2
	if branchID != "" {
		where += fmt.Sprintf(" AND w.branch_id = $%d", idx)
		args = append(args, branchID)
		idx++
	}
	if warehouseID != "" {
		where += fmt.Sprintf(" AND w.id = $%d", idx)
		args = append(args, warehouseID)
		idx++
	}

	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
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
		       COALESCE(i.min_stock_qty, 0)::text,
		       COALESCE(i.max_stock_qty, 0)::text,
		       COALESCE(i.lead_time_days, 0)
		FROM item i
		JOIN uom u ON u.id = i.base_uom_id
		CROSS JOIN warehouse w
		JOIN branch b ON b.id = w.branch_id
		LEFT JOIN stock_balance sb ON sb.item_id = i.id AND sb.warehouse_id = w.id
		LEFT JOIN incoming inc ON inc.item_id = i.id AND inc.warehouse_id = w.id
		%s
		  AND (COALESCE(i.min_stock_qty, 0) > 0 OR COALESCE(sb.qty, 0) - COALESCE(sb.reserved_qty, 0) + COALESCE(inc.incoming_qty, 0) < COALESCE(i.min_stock_qty, 0))
		ORDER BY b.code ASC, w.name ASC, i.sku ASC
	`, where), args...)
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
			minStr, maxStr                        string
			leadTimeDays                          int
		)
		if err := rows.Scan(
			&itemID, &sku, &itemName, &uomID, &uomCode,
			&bID, &bCode, &wID, &wName,
			&onHandStr, &reservedStr, &incomingStr,
			&minStr, &maxStr, &leadTimeDays,
		); err != nil {
			return nil, shared.Internal("Gagal memindai saran restock.", err)
		}

		onHand, _ := decimal.NewFromString(onHandStr)
		reserved, _ := decimal.NewFromString(reservedStr)
		incoming, _ := decimal.NewFromString(incomingStr)
		minQty, _ := decimal.NewFromString(minStr)
		maxQty, _ := decimal.NewFromString(maxStr)

		projected := onHand.Sub(reserved).Add(incoming)
		if !minQty.IsPositive() && !projected.LessThan(minQty) {
			continue
		}

		suggested := decimal.Zero
		if projected.LessThan(minQty) {
			target := minQty
			if maxQty.GreaterThan(minQty) {
				target = maxQty
			}
			suggested = target.Sub(projected)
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
