package imports

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// commitPurchaseOrdersTx imports grouped CSV/XLSX rows as DRAFT purchase orders (PO-29).
// It NEVER posts purchase orders or touches any ledger.
func commitPurchaseOrdersTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, rows []map[string]string) ([]string, error) {
	type poGroupKey struct {
		group      string
		vendorCode string
		branchCode string
		docDate    string
	}
	type groupedPO struct {
		key  poGroupKey
		rows []struct {
			rowNo int
			data  map[string]string
		}
	}

	var order []poGroupKey
	groups := map[poGroupKey]*groupedPO{}
	for idx, r := range rows {
		k := poGroupKey{
			group:      strings.TrimSpace(r["po_group"]),
			vendorCode: strings.TrimSpace(r["vendor_code"]),
			branchCode: strings.TrimSpace(r["branch_code"]),
			docDate:    strings.TrimSpace(r["doc_date"]),
		}
		g, ok := groups[k]
		if !ok {
			g = &groupedPO{key: k}
			groups[k] = g
			order = append(order, k)
		}
		g.rows = append(g.rows, struct {
			rowNo int
			data  map[string]string
		}{rowNo: idx + 2, data: r})
	}

	createdIDs := make([]string, 0, len(order))
	hundred := decimal.NewFromInt(100)

	for _, k := range order {
		g := groups[k]
		first := g.rows[0].data

		// Branch lookup & authorization
		var branchID string
		if err := tx.QueryRow(ctx, `SELECT id FROM branch WHERE upper(code) = upper($1)`, k.branchCode).Scan(&branchID); err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: cabang '%s' tidak ditemukan.", g.rows[0].rowNo, k.branchCode))
		}
		if len(actor.BranchIDs) > 0 && !slices.Contains(actor.BranchIDs, branchID) {
			return nil, shared.Forbidden(fmt.Sprintf("Anda tidak memiliki akses ke cabang '%s'.", k.branchCode))
		}

		// Vendor lookup (must be supplier)
		var vendorID string
		var isSupplier bool
		if err := tx.QueryRow(ctx, `SELECT id, is_supplier FROM party WHERE upper(code) = upper($1)`, k.vendorCode).Scan(&vendorID, &isSupplier); err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: pemasok '%s' tidak ditemukan.", g.rows[0].rowNo, k.vendorCode))
		}
		if !isSupplier {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: kontak '%s' bukan pemasok.", g.rows[0].rowNo, k.vendorCode))
		}

		// Default warehouse lookup
		whCode := strings.TrimSpace(first["warehouse_code"])
		var whID string
		if whCode != "" {
			if err := tx.QueryRow(ctx, `SELECT id FROM warehouse WHERE upper(code) = upper($1) AND branch_id = $2`, whCode, branchID).Scan(&whID); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: gudang '%s' tidak ditemukan di cabang '%s'.", g.rows[0].rowNo, whCode, k.branchCode))
			}
		} else {
			if err := tx.QueryRow(ctx, `SELECT id FROM warehouse WHERE branch_id = $1 AND type = 'regular' AND active = true ORDER BY code ASC LIMIT 1`, branchID).Scan(&whID); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: cabang '%s' belum memiliki gudang reguler aktif.", g.rows[0].rowNo, k.branchCode))
			}
		}

		// Optional payment term
		var paymentTermID *string
		if ptCode := strings.TrimSpace(first["payment_term_code"]); ptCode != "" {
			var ptID string
			if err := tx.QueryRow(ctx, `SELECT id FROM payment_term WHERE upper(code) = upper($1)`, ptCode).Scan(&ptID); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: termin bayar '%s' tidak ditemukan.", g.rows[0].rowNo, ptCode))
			}
			paymentTermID = &ptID
		}

		currency := strings.ToUpper(strings.TrimSpace(first["currency"]))
		if currency == "" {
			currency = "IDR"
		}
		var neededDate *string
		if nd := strings.TrimSpace(first["needed_date"]); nd != "" {
			neededDate = &nd
		}
		notes := nullableStr(strings.TrimSpace(first["notes"]))

		poID := shared.NewID("po")
		if _, err := tx.Exec(ctx, `
			INSERT INTO purchase_order (
				id, branch_id, doc_date, posting_date, needed_date, vendor_id, payment_term_id,
				warehouse_id, status, version, currency, exchange_rate, notes, created_by
			) VALUES ($1,$2,$3::date,$3::date,$4::date,$5,$6,$7,'draft',1,$8,1.00000000,$9,$10)
		`, poID, branchID, k.docDate, neededDate, vendorID, paymentTermID, whID, currency, notes, actor.ID); err != nil {
			return nil, shared.Internal("Gagal membuat draft PO dari impor.", err)
		}

		subtotal := decimal.Zero
		discountTotal := decimal.Zero
		grandTotal := decimal.Zero

		for i, entry := range g.rows {
			r := entry.data
			sku := strings.TrimSpace(r["item_sku"])
			var itemID, baseUomID string
			var itemActive bool
			if err := tx.QueryRow(ctx, `SELECT id, base_uom_id, active FROM item WHERE upper(sku) = upper($1)`, sku).Scan(&itemID, &baseUomID, &itemActive); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: barang SKU '%s' tidak ditemukan.", entry.rowNo, sku))
			}
			if !itemActive {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: barang SKU '%s' tidak aktif.", entry.rowNo, sku))
			}

			uomID := baseUomID
			factor := decimal.NewFromInt(1)
			if uc := strings.TrimSpace(r["uom_code"]); uc != "" {
				if err := tx.QueryRow(ctx, `SELECT id FROM uom WHERE upper(code) = upper($1)`, uc).Scan(&uomID); err != nil {
					return nil, shared.BadRequest(fmt.Sprintf("Baris %d: satuan '%s' tidak ditemukan.", entry.rowNo, uc))
				}
				if uomID != baseUomID {
					var fStr string
					if err := tx.QueryRow(ctx, `SELECT conversion_factor::text FROM item_uom WHERE item_id = $1 AND uom_id = $2`, itemID, uomID).Scan(&fStr); err != nil {
						return nil, shared.BadRequest(fmt.Sprintf("Baris %d: konversi satuan '%s' belum terdaftar untuk '%s'.", entry.rowNo, uc, sku))
					}
					f, _ := decimal.NewFromString(fStr)
					if f.IsPositive() {
						factor = f
					}
				}
			}

			qty, err := decimal.NewFromString(strings.TrimSpace(r["qty"]))
			if err != nil || !qty.IsPositive() {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: jumlah harus lebih dari 0.", entry.rowNo))
			}
			var isIntOnly bool
			if err := tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, uomID).Scan(&isIntOnly); err == nil && isIntOnly && !qty.Equal(qty.Truncate(0)) {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: satuan '%s' hanya menerima bilangan bulat.", entry.rowNo, r["uom_code"]))
			}

			unitPrice := decimal.Zero
			if up := strings.TrimSpace(r["unit_price"]); up != "" {
				unitPrice, err = decimal.NewFromString(up)
				if err != nil || unitPrice.IsNegative() {
					return nil, shared.BadRequest(fmt.Sprintf("Baris %d: harga satuan tidak valid.", entry.rowNo))
				}
			}
			discPct := decimal.Zero
			if dp := strings.TrimSpace(r["discount_percent"]); dp != "" {
				discPct, err = decimal.NewFromString(dp)
				if err != nil || discPct.IsNegative() || discPct.GreaterThan(hundred) {
					return nil, shared.BadRequest(fmt.Sprintf("Baris %d: diskon harus 0..100.", entry.rowNo))
				}
			}

			lineWhID := whID
			if lwc := strings.TrimSpace(r["warehouse_code"]); lwc != "" {
				if err := tx.QueryRow(ctx, `SELECT id FROM warehouse WHERE upper(code) = upper($1) AND branch_id = $2`, lwc, branchID).Scan(&lineWhID); err != nil {
					return nil, shared.BadRequest(fmt.Sprintf("Baris %d: gudang '%s' tidak ditemukan di cabang '%s'.", entry.rowNo, lwc, k.branchCode))
				}
			}

			lineSub := qty.Mul(unitPrice).Round(2)
			lineDisc := lineSub.Mul(discPct).Div(hundred).Round(2)
			lineNet := lineSub.Sub(lineDisc)
			subtotal = subtotal.Add(lineSub)
			discountTotal = discountTotal.Add(lineDisc)
			grandTotal = grandTotal.Add(lineNet)

			if _, err := tx.Exec(ctx, `
				INSERT INTO purchase_order_line (
					id, po_id, line_no, item_id, uom_id, conversion_factor, qty, unit_price,
					discount_percent, line_subtotal, line_discount, line_net, line_total, warehouse_id, notes
				) VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::numeric,$8::numeric,$9::numeric,$10::numeric,$11::numeric,$12::numeric,$12::numeric,$13,$14)
			`, shared.NewID("pol"), poID, i+1, itemID, uomID, factor.StringFixed(9),
				qty.StringFixed(6), unitPrice.StringFixed(6), discPct.StringFixed(4),
				lineSub.StringFixed(2), lineDisc.StringFixed(2), lineNet.StringFixed(2),
				lineWhID, nullableStr(strings.TrimSpace(r["line_notes"]))); err != nil {
				return nil, shared.Internal("Gagal menyimpan baris draft PO hasil impor.", err)
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE purchase_order
			SET subtotal = $2::numeric, discount_total = $3::numeric, grand_total = $4::numeric, updated_at = now()
			WHERE id = $1
		`, poID, subtotal.StringFixed(2), discountTotal.StringFixed(2), grandTotal.StringFixed(2)); err != nil {
			return nil, shared.Internal("Gagal memperbarui total draft PO hasil impor.", err)
		}
		createdIDs = append(createdIDs, poID)
	}
	return createdIDs, nil
}
