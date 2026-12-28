package fulfillment

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// PrintItemLabelsHTML renders a printable HTML grid of item barcode labels with inline SVG bars (INV-14).
func (s *Service) PrintItemLabelsHTML(ctx context.Context, actor *auth.Actor, ids []string, copies int) ([]byte, error) {
	if actor == nil || !actor.Active {
		return nil, shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if copies <= 0 {
		copies = 1
	}
	if copies > 50 {
		copies = 50
	}

	cleanIDs := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id != "" && !seen[id] {
			seen[id] = true
			cleanIDs = append(cleanIDs, id)
		}
	}
	if len(cleanIDs) == 0 {
		return nil, shared.BadRequest("Minimal satu ID barang wajib dipilih.")
	}

	rows, err := s.pool.Query(ctx, `
		SELECT i.id, i.sku, i.name, u.code,
		       COALESCE((SELECT ib.barcode FROM item_barcode ib WHERE ib.item_id = i.id ORDER BY ib.created_at ASC LIMIT 1), i.sku) AS barcode
		FROM item i
		JOIN uom u ON u.id = i.base_uom_id
		WHERE i.id = ANY($1)
		ORDER BY i.sku ASC
	`, cleanIDs)
	if err != nil {
		return nil, shared.Internal("Gagal membaca data barang untuk label.", err)
	}
	defer rows.Close()

	type labelItem struct {
		ID      string
		SKU     string
		Name    string
		UOMCode string
		Barcode string
	}
	items := make([]labelItem, 0, len(cleanIDs))
	for rows.Next() {
		var it labelItem
		if err := rows.Scan(&it.ID, &it.SKU, &it.Name, &it.UOMCode, &it.Barcode); err != nil {
			return nil, shared.Internal("Gagal memindai data label barang.", err)
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return nil, shared.NotFound("Barang tidak ditemukan.")
	}

	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>Label Barcode Barang</title><style>
body{font-family:Inter,system-ui,-apple-system,sans-serif;color:#111827;margin:12px;font-size:11px;}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:10px;}
.label{border:1px solid #111827;border-radius:4px;padding:10px;text-align:center;page-break-inside:avoid;}
.name{font-weight:700;font-size:12px;margin-bottom:2px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;}
.sku{color:#4b5563;font-size:10px;margin-bottom:6px;}
.barcode{margin:4px 0;}
.code{font-family:ui-monospace,monospace;font-size:11px;font-weight:600;letter-spacing:1px;}
@media print{body{margin:6mm;}}
</style></head><body><div class="grid">`)

	for _, it := range items {
		svg := renderBarcodeSVG(it.Barcode, 190, 44)
		for c := 0; c < copies; c++ {
			b.WriteString(`<div class="label">`)
			fmt.Fprintf(&b, `<div class="name">%s</div>`, escHTML(it.Name))
			fmt.Fprintf(&b, `<div class="sku">SKU: %s &middot; %s</div>`, escHTML(it.SKU), escHTML(it.UOMCode))
			b.WriteString(`<div class="barcode">` + svg + `</div>`)
			fmt.Fprintf(&b, `<div class="code">%s</div>`, escHTML(it.Barcode))
			b.WriteString(`</div>`)
		}
	}

	b.WriteString(`</div></body></html>`)
	return []byte(b.String()), nil
}

// PrintLocationLabelsHTML renders a printable HTML grid of warehouse rack/location labels (INV-14).
func (s *Service) PrintLocationLabelsHTML(ctx context.Context, actor *auth.Actor, warehouseID, rack string) ([]byte, error) {
	warehouseID = strings.TrimSpace(warehouseID)
	rack = strings.TrimSpace(rack)
	if warehouseID == "" {
		return nil, shared.BadRequest("warehouseId wajib diisi.")
	}

	var whCode, whName, branchID, branchCode string
	err := s.pool.QueryRow(ctx, `
		SELECT w.code, w.name, w.branch_id, b.code
		FROM warehouse w
		JOIN branch b ON b.id = w.branch_id
		WHERE w.id = $1
	`, warehouseID).Scan(&whCode, &whName, &branchID, &branchCode)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Gudang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca data gudang.", err)
	}
	if err := auth.Authorize(actor, "inventory:view", branchID); err != nil {
		return nil, err
	}

	var locations []string
	if rack != "" {
		for _, part := range strings.Split(rack, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				locations = append(locations, p)
			}
		}
	}
	if len(locations) == 0 {
		// Default rack labels when none specified.
		locations = []string{"A-01", "A-02", "A-03", "B-01", "B-02", "B-03"}
	}

	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>Label Lokasi Rak - `)
	b.WriteString(escHTML(whCode))
	b.WriteString(`</title><style>
body{font-family:Inter,system-ui,-apple-system,sans-serif;color:#111827;margin:12px;font-size:12px;}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(240px,1fr));gap:12px;}
.label{border:2px solid #111827;border-radius:6px;padding:14px;text-align:center;page-break-inside:avoid;}
.wh{font-size:11px;color:#4b5563;text-transform:uppercase;letter-spacing:0.5px;margin-bottom:4px;}
.rack{font-size:28px;font-weight:800;letter-spacing:2px;margin:4px 0 8px 0;}
.barcode{margin:4px 0;}
.code{font-family:ui-monospace,monospace;font-size:11px;font-weight:600;letter-spacing:1px;}
@media print{body{margin:6mm;}}
</style></head><body><div class="grid">`)

	for _, loc := range locations {
		fullCode := whCode + "-" + loc
		b.WriteString(`<div class="label">`)
		fmt.Fprintf(&b, `<div class="wh">%s &middot; %s (%s)</div>`, escHTML(branchCode), escHTML(whName), escHTML(whCode))
		fmt.Fprintf(&b, `<div class="rack">%s</div>`, escHTML(loc))
		b.WriteString(`<div class="barcode">` + renderBarcodeSVG(fullCode, 200, 44) + `</div>`)
		fmt.Fprintf(&b, `<div class="code">%s</div>`, escHTML(fullCode))
		b.WriteString(`</div>`)
	}

	b.WriteString(`</div></body></html>`)
	return []byte(b.String()), nil
}
