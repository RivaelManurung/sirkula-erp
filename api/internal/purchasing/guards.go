package purchasing

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/f6workflow/delegation"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// requireApprovalTx menolak posting draft yang menurut approval_rule wajib disetujui (APR-01).
// Dokumen "approved" sudah lewat pengajuan (aturan di-snapshot saat diajukan, BR-13).
func requireApprovalTx(ctx context.Context, tx pgx.Tx, docType, branchID, status string, amount decimal.Decimal) error {
	if status != "draft" {
		return nil
	}
	rule, err := findApprovalRuleTx(ctx, tx, docType, branchID, amount)
	if err != nil || rule == nil {
		return err
	}
	return shared.Conflict("Dokumen wajib disetujui sebelum diposting; ajukan persetujuan terlebih dahulu.")
}

// isDocCreator melaporkan apakah userID pembuat (atau pemohon) dokumen yang diajukan.
func isDocCreator(ctx context.Context, q delegation.Querier, docType, docID, userID string) (bool, error) {
	table, ok := docTableByType[docType]
	if !ok {
		return false, nil
	}
	cond := `created_by = $2`
	if docType == "purchase_request" || docType == "transfer_request" {
		cond = `(created_by = $2 OR requester_id = $2)`
	}
	var found bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id = $1 AND `+cond+`)`, docID, userID).Scan(&found); err != nil {
		return false, shared.Internal("Gagal memeriksa pembuat dokumen.", err)
	}
	return found, nil
}

// reverseEntryTx membalik satu jurnal dan mengembalikan ID jurnal pembaliknya.
func reverseEntryTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, entryID, sourceType, sourceID, purpose, postingDate, memo string, meta system.AuditMeta) (string, error) {
	lines, err := journalLinesFromEntryTx(ctx, tx, entryID)
	if err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return "", shared.Internal("Jurnal sumber tidak memiliki baris.", nil)
	}
	id, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "JV", DefaultPrefix: "JV", BranchID: lines[0].BranchID, PostingDate: postingDate,
		SourceType: sourceType, SourceID: sourceID, Purpose: purpose, ReversesID: entryID,
		Memo: memo, Lines: reverseJournalLines(lines),
	}, meta)
	return id, err
}

type journalRef struct{ id, sourceType, sourceID, purpose string }

// originalEntriesTx mengambil jurnal asli (bukan pembalik) sesuai kondisi WHERE.
func originalEntriesTx(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]journalRef, error) {
	rows, err := tx.Query(ctx, `SELECT id, source_type, source_id, purpose FROM journal_entry WHERE reverses_id IS NULL AND (`+where+`) ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca jurnal dokumen.", err)
	}
	defer rows.Close()
	var out []journalRef
	for rows.Next() {
		var j journalRef
		if err := rows.Scan(&j.id, &j.sourceType, &j.sourceID, &j.purpose); err != nil {
			return nil, shared.Internal("Gagal memindai jurnal dokumen.", err)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// reversePurpose menjaga purpose unik per (source_type, source_id).
func reversePurpose(purpose string) string {
	if purpose == "post" {
		return "reverse"
	}
	return "reverse:" + purpose
}

// capitalisedChargeLeftTx menghitung biaya PO yang sudah menambah nilai barang saat diterima
// (masuk GRNI) dan belum diserap tagihan lain. Bagian itu tidak boleh menambah stok lagi.
func capitalisedChargeLeftTx(ctx context.Context, tx pgx.Tx, billID string) (decimal.Decimal, error) {
	var left string
	err := tx.QueryRow(ctx, `
		WITH pos AS (
			SELECT DISTINCT pl.po_id
			FROM vendor_bill_line bl
			JOIN goods_receipt_line gl ON gl.id = bl.receipt_line_id
			JOIN purchase_order_line pl ON pl.id = gl.po_line_id
			WHERE bl.bill_id = $1
		), chg AS (
			SELECT po_id, sum(amount) AS total FROM purchase_order_charge
			WHERE adds_to_stock AND po_id IN (SELECT po_id FROM pos) GROUP BY po_id
		), net AS (
			SELECT po_id, sum(line_net) AS total FROM purchase_order_line WHERE po_id IN (SELECT po_id FROM pos) GROUP BY po_id
		), capitalised AS (
			SELECT COALESCE(sum(round(chg.total * pl.line_net * gl.base_qty / NULLIF(pl.qty * pl.conversion_factor, 0) / NULLIF(net.total, 0), 2)), 0) AS v
			FROM goods_receipt_line gl
			JOIN goods_receipt g ON g.id = gl.receipt_id AND g.status = 'posted'
			JOIN purchase_order_line pl ON pl.id = gl.po_line_id
			JOIN chg ON chg.po_id = pl.po_id
			JOIN net ON net.po_id = pl.po_id
		), others AS (
			SELECT b.id FROM vendor_bill b
			WHERE b.status = 'posted' AND b.id <> $1 AND EXISTS (
				SELECT 1 FROM vendor_bill_line bl
				JOIN goods_receipt_line gl ON gl.id = bl.receipt_line_id
				JOIN purchase_order_line pl ON pl.id = gl.po_line_id
				WHERE bl.bill_id = b.id AND pl.po_id IN (SELECT po_id FROM pos))
		), absorbed AS (
			SELECT COALESCE((SELECT sum(c.amount) FROM vendor_bill_charge c WHERE c.adds_to_stock AND c.bill_id IN (SELECT id FROM others)), 0)
			     - COALESCE((SELECT sum(s.value_delta) FROM stock_ledger s WHERE s.source_type = 'VENDOR_BILL' AND s.source_id IN (SELECT id FROM others)), 0) AS v
		)
		SELECT GREATEST(capitalised.v - absorbed.v, 0)::text FROM capitalised, absorbed
	`, billID).Scan(&left)
	if err != nil {
		return decimal.Zero, shared.Internal("Gagal menghitung biaya yang sudah masuk nilai barang.", err)
	}
	return mustDec(left), nil
}
