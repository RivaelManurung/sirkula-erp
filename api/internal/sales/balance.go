package sales

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/shared"
)

type lockedInvoice struct {
	status, customerID, branchID string
	hold                         bool
	grandTotal, outstanding      decimal.Decimal
}

// lockInvoiceTx mengunci faktur lalu membaca sisa piutangnya. Penjumlahan sengaja
// pernyataan terpisah: subquery di dalam SELECT ... FOR UPDATE masih memakai
// snapshot sebelum menunggu kunci.
func lockInvoiceTx(ctx context.Context, tx pgx.Tx, id string) (lockedInvoice, error) {
	var inv lockedInvoice
	var grand, bal string
	err := tx.QueryRow(ctx, `SELECT status, customer_id, branch_id, payment_hold, grand_total::text FROM sales_invoice WHERE id = $1 FOR UPDATE`, id).
		Scan(&inv.status, &inv.customerID, &inv.branchID, &inv.hold, &grand)
	if errors.Is(err, pgx.ErrNoRows) {
		return inv, shared.BadRequest("Faktur penjualan tidak ditemukan.")
	}
	if err != nil {
		return inv, shared.Internal("Gagal mengunci faktur penjualan.", err)
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::text FROM open_item_entry
		WHERE kind = 'receivable' AND target_type = 'sales_invoice' AND target_id = $1`, id).Scan(&bal); err != nil {
		return inv, shared.Internal("Gagal menghitung sisa piutang.", err)
	}
	inv.grandTotal = mustDec(grand)
	inv.outstanding = mustDec(bal)
	return inv, nil
}

// requireDraftApprovalFreeTx menolak posting langsung draft yang terkena aturan persetujuan.
func requireDraftApprovalFreeTx(ctx context.Context, tx pgx.Tx, status, docType, branchID string, amount decimal.Decimal) error {
	if status != "draft" {
		return nil
	}
	req, _, _, err := checkApprovalRequiredTx(ctx, tx, docType, branchID, amount)
	if err != nil {
		return err
	}
	if req {
		return shared.Conflict("Dokumen ini memerlukan persetujuan sebelum diposting.")
	}
	return nil
}

type deliveryLineRef struct {
	dnLineID, itemID string
	baseQty          decimal.Decimal
}

// checkDeliveryInvoiceTx mengunci baris surat jalan dan memastikan qty yang ditagih
// (dijumlah per baris) tidak melebihi qty terkirim yang belum difaktur.
func checkDeliveryInvoiceTx(ctx context.Context, tx pgx.Tx, branchID, customerID string, refs []deliveryLineRef) error {
	// Urutan kunci tetap agar dua faktur tidak saling mengunci.
	sort.Slice(refs, func(i, j int) bool { return refs[i].dnLineID < refs[j].dnLineID })
	asked := map[string]decimal.Decimal{}
	for _, r := range refs {
		var itemID, status, dnCustomer, dnBranch, base, invoiced string
		err := tx.QueryRow(ctx, `
			SELECT dnl.item_id, dn.status, dn.customer_id, dn.branch_id, dnl.base_qty::text, dnl.qty_invoiced_base::text
			FROM delivery_note_line dnl JOIN delivery_note dn ON dn.id = dnl.delivery_note_id
			WHERE dnl.id = $1 FOR UPDATE OF dnl, dn
		`, r.dnLineID).Scan(&itemID, &status, &dnCustomer, &dnBranch, &base, &invoiced)
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.BadRequest("Baris surat jalan tidak ditemukan.")
		}
		if err != nil {
			return shared.Internal("Gagal mengunci baris surat jalan.", err)
		}
		if status != "posted" || dnCustomer != customerID || dnBranch != branchID || itemID != r.itemID {
			return shared.Conflict("Baris surat jalan tidak cocok dengan faktur (status, pelanggan, cabang, atau barang).")
		}
		asked[r.dnLineID] = asked[r.dnLineID].Add(r.baseQty)
		rem := mustDec(base).Sub(mustDec(invoiced))
		if asked[r.dnLineID].GreaterThan(rem) {
			return shared.Conflict(fmt.Sprintf("Jumlah ditagih (%s) melebihi jumlah terkirim yang belum difaktur (%s).", qtyStr(asked[r.dnLineID]), qtyStr(rem)))
		}
	}
	return nil
}

// smallDiffLimitTx membaca batas selisih kecil dari konfigurasi bertanggal efektif
// (app_config sales/small_diff_max_amount). Tanpa konfigurasi batasnya nol.
func smallDiffLimitTx(ctx context.Context, tx pgx.Tx, date string) (decimal.Decimal, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `
		SELECT value FROM app_config
		WHERE category = 'sales' AND key = 'small_diff_max_amount'
		  AND effective_from <= $1::date AND (effective_to IS NULL OR effective_to >= $1::date)
		ORDER BY effective_from DESC LIMIT 1
	`, date).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return decimal.Zero, nil
	}
	if err != nil {
		return decimal.Zero, shared.Internal("Gagal membaca batas selisih kecil.", err)
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return decimal.Zero, shared.Conflict("Konfigurasi batas selisih kecil harus berupa teks angka.")
	}
	d, err := decimal.NewFromString(v)
	if err != nil {
		return decimal.Zero, shared.Conflict("Konfigurasi batas selisih kecil tidak valid.")
	}
	return d, nil
}

// lockOffsetTargetTx mengunci dokumen sasaran kompensasi dan mengembalikan sisanya.
func lockOffsetTargetTx(ctx context.Context, tx pgx.Tx, kind, targetType, targetID, partyID, branchID string) (decimal.Decimal, error) {
	mismatch := shared.Conflict("Dokumen kompensasi tidak cocok (status, pihak, atau cabang).")
	switch targetType {
	case "sales_invoice":
		inv, err := lockInvoiceTx(ctx, tx, targetID)
		if err != nil {
			return decimal.Zero, err
		}
		if inv.status != "posted" || inv.customerID != partyID || inv.branchID != branchID {
			return decimal.Zero, mismatch
		}
	case "vendor_bill":
		var status, vendor, branch string
		err := tx.QueryRow(ctx, `SELECT status, vendor_id, branch_id FROM vendor_bill WHERE id = $1 FOR UPDATE`, targetID).Scan(&status, &vendor, &branch)
		if errors.Is(err, pgx.ErrNoRows) {
			return decimal.Zero, shared.BadRequest("Tagihan pemasok tidak ditemukan.")
		}
		if err != nil {
			return decimal.Zero, shared.Internal("Gagal mengunci tagihan pemasok.", err)
		}
		if status != "posted" || vendor != partyID || branch != branchID {
			return decimal.Zero, mismatch
		}
	default:
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, targetType+":"+targetID); err != nil {
			return decimal.Zero, shared.Internal("Gagal mengunci dokumen kompensasi.", err)
		}
	}
	var bal string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::text FROM open_item_entry
		WHERE kind = $1 AND target_type = $2 AND target_id = $3 AND party_id = $4 AND branch_id = $5`,
		kind, targetType, targetID, partyID, branchID).Scan(&bal); err != nil {
		return decimal.Zero, shared.Internal("Gagal menghitung sisa dokumen.", err)
	}
	return mustDec(bal), nil
}

// creditNoteOpenTx adalah saldo kredit nota yang belum dipakai (positif).
func creditNoteOpenTx(ctx context.Context, tx pgx.Tx, id string) (decimal.Decimal, error) {
	var bal string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::text FROM open_item_entry
		WHERE kind = 'receivable' AND target_type = 'credit_note' AND target_id = $1`, id).Scan(&bal); err != nil {
		return decimal.Zero, shared.Internal("Gagal menghitung saldo nota kredit.", err)
	}
	return mustDec(bal).Neg(), nil
}
