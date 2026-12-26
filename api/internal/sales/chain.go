package sales

import (
	"context"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// ChainNode represents one related document in the sales document chain (DOC-03).
type ChainNode struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Number   string `json:"number"`
	Status   string `json:"status"`
	Date     string `json:"date"`
	Relation string `json:"relation"`
}

// GetSalesDocumentChain returns related documents across the F3 sales & inventory lifecycle (DOC-03).
func (s *Service) GetSalesDocumentChain(ctx context.Context, actor *auth.Actor, docType, id string) ([]ChainNode, error) {
	if actor == nil {
		return nil, shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	var table, dateCol string
	switch docType {
	case "quotation":
		table, dateCol = "quotation", "doc_date"
	case "sales_order":
		table, dateCol = "sales_order", "doc_date"
	case "delivery_note":
		table, dateCol = "delivery_note", "doc_date"
	case "sales_invoice":
		table, dateCol = "sales_invoice", "doc_date"
	case "customer_receipt":
		table, dateCol = "customer_receipt", "doc_date"
	case "sales_return":
		table, dateCol = "sales_return", "doc_date"
	case "credit_note":
		table, dateCol = "credit_note", "doc_date"
	case "stock_disposal":
		table, dateCol = "stock_disposal", "posting_date"
	default:
		return nil, shared.BadRequest("Jenis dokumen penjualan tidak dikenal.")
	}

	var branchID string
	if err := s.pool.QueryRow(ctx, `SELECT branch_id FROM `+table+` WHERE id = $1`, id).Scan(&branchID); err != nil {
		return nil, shared.NotFound("Dokumen tidak ditemukan.")
	}
	_ = dateCol
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}

	nodes := []ChainNode{}
	seen := map[string]bool{}
	add := func(typ, docID, number, status, date, relation string) {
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
	case "quotation":
		query(`SELECT 'sales_order', id, COALESCE(doc_number,''), status, doc_date::text, 'diturunkan' FROM sales_order WHERE quotation_id = $1`, id)
		query(`SELECT 'sales_order', id, COALESCE(doc_number,''), status, doc_date::text, 'diturunkan' FROM sales_order WHERE id = (SELECT converted_order_id FROM quotation WHERE id = $1)`, id)
	case "sales_order":
		query(`SELECT 'quotation', id, COALESCE(doc_number,''), status, doc_date::text, 'sumber' FROM quotation WHERE id = (SELECT quotation_id FROM sales_order WHERE id = $1)`, id)
		query(`SELECT 'delivery_note', id, COALESCE(doc_number,''), status, doc_date::text, 'pengiriman' FROM delivery_note WHERE sales_order_id = $1`, id)
		query(`SELECT 'sales_invoice', id, COALESCE(doc_number,''), status, doc_date::text, 'faktur' FROM sales_invoice WHERE sales_order_id = $1`, id)
	case "delivery_note":
		query(`SELECT 'sales_order', id, COALESCE(doc_number,''), status, doc_date::text, 'pesanan' FROM sales_order WHERE id = (SELECT sales_order_id FROM delivery_note WHERE id = $1)`, id)
		query(`SELECT 'sales_invoice', si.id, COALESCE(si.doc_number,''), si.status, si.doc_date::text, 'faktur' FROM sales_invoice si WHERE si.delivery_note_id = $1 OR si.id IN (SELECT l.sales_invoice_id FROM sales_invoice_line l JOIN delivery_note_line dnl ON dnl.id = l.delivery_note_line_id WHERE dnl.delivery_note_id = $1)`, id)
		query(`SELECT 'sales_return', id, COALESCE(doc_number,''), status, doc_date::text, 'retur' FROM sales_return WHERE delivery_note_id = $1`, id)
	case "sales_invoice":
		query(`SELECT 'sales_order', id, COALESCE(doc_number,''), status, doc_date::text, 'pesanan' FROM sales_order WHERE id = (SELECT sales_order_id FROM sales_invoice WHERE id = $1)`, id)
		query(`SELECT 'delivery_note', dn.id, COALESCE(dn.doc_number,''), dn.status, dn.doc_date::text, 'pengiriman' FROM delivery_note dn WHERE dn.id = (SELECT delivery_note_id FROM sales_invoice WHERE id = $1) OR dn.id IN (SELECT dnl.delivery_note_id FROM sales_invoice_line l JOIN delivery_note_line dnl ON dnl.id = l.delivery_note_line_id WHERE l.sales_invoice_id = $1)`, id)
		query(`SELECT 'customer_receipt', cr.id, COALESCE(cr.doc_number,''), cr.status, cr.doc_date::text, 'penerimaan' FROM customer_receipt cr WHERE cr.id IN (SELECT receipt_id FROM customer_receipt_allocation WHERE invoice_id = $1)`, id)
		query(`SELECT 'sales_return', id, COALESCE(doc_number,''), status, doc_date::text, 'retur' FROM sales_return WHERE sales_invoice_id = $1`, id)
		query(`SELECT 'credit_note', id, COALESCE(doc_number,''), status, doc_date::text, 'koreksi' FROM credit_note WHERE sales_invoice_id = $1`, id)
	case "customer_receipt":
		query(`SELECT 'sales_invoice', si.id, COALESCE(si.doc_number,''), si.status, si.doc_date::text, 'dibayar' FROM sales_invoice si WHERE si.id IN (SELECT invoice_id FROM customer_receipt_allocation WHERE receipt_id = $1)`, id)
	case "sales_return":
		query(`SELECT 'delivery_note', id, COALESCE(doc_number,''), status, doc_date::text, 'pengiriman' FROM delivery_note WHERE id = (SELECT delivery_note_id FROM sales_return WHERE id = $1)`, id)
		query(`SELECT 'sales_invoice', id, COALESCE(doc_number,''), status, doc_date::text, 'faktur' FROM sales_invoice WHERE id = (SELECT sales_invoice_id FROM sales_return WHERE id = $1)`, id)
		query(`SELECT 'credit_note', id, COALESCE(doc_number,''), status, doc_date::text, 'nota_kredit' FROM credit_note WHERE sales_return_id = $1`, id)
	case "credit_note":
		query(`SELECT 'sales_invoice', id, COALESCE(doc_number,''), status, doc_date::text, 'faktur' FROM sales_invoice WHERE id = (SELECT sales_invoice_id FROM credit_note WHERE id = $1)`, id)
		query(`SELECT 'sales_return', id, COALESCE(doc_number,''), status, doc_date::text, 'retur' FROM sales_return WHERE id = (SELECT sales_return_id FROM credit_note WHERE id = $1)`, id)
	case "stock_disposal":
		// Standalone inventory disposal; no upstream/downstream sales documents.
	}
	return nodes, nil
}
