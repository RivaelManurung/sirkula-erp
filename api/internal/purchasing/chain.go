package purchasing

import (
	"context"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// ChainNode is one related document in the purchasing document chain (DOC-03).
type ChainNode struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Number   string `json:"number"`
	Status   string `json:"status"`
	Date     string `json:"date"`
	Relation string `json:"relation"`
}

// DocumentChain returns documents linked to a purchasing document (DOC-03).
func (s *Service) DocumentChain(ctx context.Context, actor *auth.Actor, docType, id string) ([]ChainNode, error) {
	var allowedPerms []string
	var table string
	switch docType {
	case "purchase_request":
		table = "purchase_request"
		allowedPerms = []string{"invoices_payments:view", "purchase_orders:view", "inventory:view"}
	case "purchase_order":
		table = "purchase_order"
		allowedPerms = []string{"invoices_payments:view", "purchase_orders:view", "inventory:view"}
	case "goods_receipt":
		table = "goods_receipt"
		allowedPerms = []string{"invoices_payments:view", "inventory:view", "purchase_orders:view"}
	case "vendor_bill":
		table = "vendor_bill"
		allowedPerms = []string{"invoices_payments:view"}
	case "payment":
		table = "payment"
		allowedPerms = []string{"invoices_payments:view"}
	case "purchase_return":
		table = "purchase_return"
		allowedPerms = []string{"invoices_payments:view", "inventory:view", "purchase_orders:view"}
	default:
		return nil, shared.BadRequest("Jenis dokumen tidak dikenal.")
	}
	if err := auth.AuthorizeAny(actor, allowedPerms, ""); err != nil {
		return nil, err
	}
	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM `+table+` WHERE id = $1`, id).Scan(&branchID); err != nil {
		return nil, shared.NotFound("Dokumen tidak ditemukan.")
	}
	if err := auth.AuthorizeAny(actor, allowedPerms, branchID); err != nil {
		return nil, err
	}
	canFinance := actor.HasBranchFor("invoices_payments:view", branchID)
	nodes := []ChainNode{}
	seen := map[string]bool{}
	add := func(typ, docID, number, status, date, relation string) {
		if !canFinance && (typ == "vendor_bill" || typ == "payment" || typ == "debit_note") {
			return
		}
		key := typ + ":" + docID
		if docID == "" || seen[key] || (typ == docType && docID == id) {
			return
		}
		seen[key] = true
		nodes = append(nodes, ChainNode{Type: typ, ID: docID, Number: number, Status: status, Date: date, Relation: relation})
	}
	query := func(sql string, args ...any) {
		rows, err := s.pool.Query(ctx, sql, args...)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var typ, docID, number, status, date, relation string
			if err := rows.Scan(&typ, &docID, &number, &status, &date, &relation); err == nil {
				add(typ, docID, number, status, date, relation)
			}
		}
	}
	switch docType {
	case "purchase_request":
		query(`SELECT 'purchase_order', id, COALESCE(number,''), status, doc_date::text, 'diturunkan' FROM purchase_order WHERE purchase_request_id = $1`, id)
	case "purchase_order":
		query(`SELECT 'purchase_request', id, COALESCE(number,''), status, doc_date::text, 'sumber' FROM purchase_request WHERE id = (SELECT purchase_request_id FROM purchase_order WHERE id = $1)`, id)
		query(`SELECT 'goods_receipt', id, COALESCE(number,''), status, doc_date::text, 'penerimaan' FROM goods_receipt WHERE po_id = $1`, id)
		query(`SELECT 'vendor_bill', id, COALESCE(number,''), status, doc_date::text, 'tagihan' FROM vendor_bill WHERE po_id = $1`, id)
	case "goods_receipt":
		query(`SELECT 'purchase_order', id, COALESCE(number,''), status, doc_date::text, 'pesanan' FROM purchase_order WHERE id = (SELECT po_id FROM goods_receipt WHERE id = $1)`, id)
		query(`SELECT 'vendor_bill', b.id, COALESCE(b.number,''), b.status, b.doc_date::text, 'tagihan' FROM vendor_bill b WHERE b.id IN (SELECT bill_id FROM vendor_bill_line WHERE receipt_line_id IN (SELECT id FROM goods_receipt_line WHERE receipt_id = $1))`, id)
		query(`SELECT 'purchase_return', id, COALESCE(number,''), status, doc_date::text, 'retur' FROM purchase_return WHERE receipt_id = $1`, id)
	case "vendor_bill":
		query(`SELECT 'purchase_order', id, COALESCE(number,''), status, doc_date::text, 'pesanan' FROM purchase_order WHERE id = (SELECT po_id FROM vendor_bill WHERE id = $1)`, id)
		query(`SELECT 'goods_receipt', g.id, COALESCE(g.number,''), g.status, g.doc_date::text, 'penerimaan' FROM goods_receipt g WHERE g.id IN (SELECT l.receipt_id FROM vendor_bill_line b JOIN goods_receipt_line l ON l.id = b.receipt_line_id WHERE b.bill_id = $1)`, id)
		query(`SELECT 'payment', p.id, COALESCE(p.number,''), p.status, p.doc_date::text, 'pembayaran' FROM payment p WHERE p.id IN (SELECT payment_id FROM payment_allocation WHERE bill_id = $1)`, id)
		query(`SELECT 'debit_note', id, COALESCE(number,''), status, doc_date::text, 'koreksi' FROM debit_note WHERE bill_id = $1`, id)
	case "payment":
		query(`SELECT 'vendor_bill', b.id, COALESCE(b.number,''), b.status, b.doc_date::text, 'dibayar' FROM vendor_bill b WHERE b.id IN (SELECT bill_id FROM payment_allocation WHERE payment_id = $1 AND bill_id IS NOT NULL)`, id)
	case "purchase_return":
		query(`SELECT 'goods_receipt', id, COALESCE(number,''), status, doc_date::text, 'penerimaan' FROM goods_receipt WHERE id = (SELECT receipt_id FROM purchase_return WHERE id = $1)`, id)
	}
	return nodes, nil
}
