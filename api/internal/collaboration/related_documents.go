package collaboration

import (
	"context"
	"strings"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
)

// RelatedDocItem is one linked document/record in a grouped related-documents response.
type RelatedDocItem struct {
	ID       string  `json:"id"`
	Number   string  `json:"number"`
	Date     string  `json:"date"`
	Status   string  `json:"status"`
	BranchID *string `json:"branchId,omitempty"`
}

// RelatedDocGroup groups linked documents by entity type with total count.
type RelatedDocGroup struct {
	Entity string           `json:"entity"`
	Label  string           `json:"label"`
	Count  int              `json:"count"`
	Items  []RelatedDocItem `json:"items"`
}

// RelatedDocumentsResponse is returned by GET /api/related-documents.
type RelatedDocumentsResponse struct {
	Entity   string            `json:"entity"`
	EntityID string            `json:"entityId"`
	Groups   []RelatedDocGroup `json:"groups"`
}

type relatedQuerySpec struct {
	entity   string
	label    string
	perms    []string
	ownerCol string // optional column expression for owner scoping (sales role)
	countSQL string
	itemsSQL string
	args     []any
}

func (s *Service) GetRelatedDocuments(ctx context.Context, actor *auth.Actor, entity, entityID string) (*RelatedDocumentsResponse, error) {
	entity = strings.TrimSpace(entity)
	entityID = strings.TrimSpace(entityID)
	if _, err := platform.AuthorizeEntity(ctx, s.pool, actor, entity, entityID, false); err != nil {
		return nil, err
	}

	resp := &RelatedDocumentsResponse{
		Entity:   entity,
		EntityID: entityID,
		Groups:   []RelatedDocGroup{},
	}
	if len(actor.BranchIDs) == 0 {
		return resp, nil
	}
	isOwnerScoped := platform.IsOwnerScoped(actor)
	branches := actor.BranchIDs

	var specs []relatedQuerySpec

	addJournalAndStock := func() {
		specs = append(specs, relatedQuerySpec{
			entity:   "journal_entry",
			label:    "Jurnal",
			perms:    []string{"accounting:view"},
			countSQL: `SELECT count(*) FROM journal_entry je WHERE je.source_id = $1 AND EXISTS (SELECT 1 FROM journal_line l WHERE l.entry_id = je.id) AND NOT EXISTS (SELECT 1 FROM journal_line l WHERE l.entry_id = je.id AND NOT (l.branch_id = ANY($2::text[])))`,
			itemsSQL: `SELECT je.id, je.number, je.posting_date::text, 'posted', (SELECT min(l.branch_id) FROM journal_line l WHERE l.entry_id = je.id) FROM journal_entry je WHERE je.source_id = $1 AND EXISTS (SELECT 1 FROM journal_line l WHERE l.entry_id = je.id) AND NOT EXISTS (SELECT 1 FROM journal_line l WHERE l.entry_id = je.id AND NOT (l.branch_id = ANY($2::text[]))) ORDER BY je.posting_date DESC, je.id DESC LIMIT 10`,
			args:     []any{entityID, branches},
		})
		specs = append(specs, relatedQuerySpec{
			entity:   "stock_ledger",
			label:    "Pergerakan Stok",
			perms:    []string{"inventory:view"},
			countSQL: `SELECT count(*) FROM stock_ledger sl WHERE sl.source_id = $1 AND sl.branch_id = ANY($2::text[])`,
			itemsSQL: `SELECT sl.id, COALESCE(sl.source_type || ' ' || sl.qty_delta::text, sl.id), sl.posting_date::text, 'posted', sl.branch_id FROM stock_ledger sl WHERE sl.source_id = $1 AND sl.branch_id = ANY($2::text[]) ORDER BY sl.posting_at DESC, sl.seq DESC LIMIT 10`,
			args:     []any{entityID, branches},
		})
	}

	switch entity {
	case "sales_order":
		specs = append(specs,
			relatedQuerySpec{
				entity:   "delivery_note",
				label:    "Surat Jalan",
				perms:    []string{"deliveries:view"},
				ownerCol: "t.owner_id",
				countSQL: `SELECT count(*) FROM delivery_note t WHERE t.sales_order_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM delivery_note t WHERE t.sales_order_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC, t.id DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "sales_invoice",
				label:    "Faktur Penjualan",
				perms:    []string{"invoices_payments:view"},
				ownerCol: "t.owner_id",
				countSQL: `SELECT count(*) FROM sales_invoice t WHERE t.sales_order_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM sales_invoice t WHERE t.sales_order_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC, t.id DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "quotation",
				label:    "Penawaran",
				perms:    []string{"sales_orders:view"},
				ownerCol: "t.owner_id",
				countSQL: `SELECT count(*) FROM quotation t JOIN sales_order so ON so.quotation_id = t.id WHERE so.id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM quotation t JOIN sales_order so ON so.quotation_id = t.id WHERE so.id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC, t.id DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
		)
		addJournalAndStock()

	case "delivery_note":
		specs = append(specs,
			relatedQuerySpec{
				entity:   "sales_order",
				label:    "Pesanan Penjualan",
				perms:    []string{"sales_orders:view"},
				ownerCol: "t.owner_id",
				countSQL: `SELECT count(*) FROM sales_order t JOIN delivery_note dn ON dn.sales_order_id = t.id WHERE dn.id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM sales_order t JOIN delivery_note dn ON dn.sales_order_id = t.id WHERE dn.id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "sales_invoice",
				label:    "Faktur Penjualan",
				perms:    []string{"invoices_payments:view"},
				ownerCol: "t.owner_id",
				countSQL: `SELECT count(*) FROM sales_invoice t WHERE t.delivery_note_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM sales_invoice t WHERE t.delivery_note_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "sales_return",
				label:    "Retur Penjualan",
				perms:    []string{"deliveries:view"},
				countSQL: `SELECT count(*) FROM sales_return t WHERE t.delivery_note_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM sales_return t WHERE t.delivery_note_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
		)
		addJournalAndStock()

	case "sales_invoice":
		specs = append(specs,
			relatedQuerySpec{
				entity:   "sales_order",
				label:    "Pesanan Penjualan",
				perms:    []string{"sales_orders:view"},
				ownerCol: "t.owner_id",
				countSQL: `SELECT count(*) FROM sales_order t JOIN sales_invoice si ON si.sales_order_id = t.id WHERE si.id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM sales_order t JOIN sales_invoice si ON si.sales_order_id = t.id WHERE si.id = $1 AND t.branch_id = ANY($2::text[]) LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "delivery_note",
				label:    "Surat Jalan",
				perms:    []string{"deliveries:view"},
				ownerCol: "t.owner_id",
				countSQL: `SELECT count(*) FROM delivery_note t JOIN sales_invoice si ON si.delivery_note_id = t.id WHERE si.id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM delivery_note t JOIN sales_invoice si ON si.delivery_note_id = t.id WHERE si.id = $1 AND t.branch_id = ANY($2::text[]) LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "credit_note",
				label:    "Nota Kredit",
				perms:    []string{"invoices_payments:view"},
				countSQL: `SELECT count(*) FROM credit_note t WHERE t.sales_invoice_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM credit_note t WHERE t.sales_invoice_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "customer_receipt",
				label:    "Penerimaan Pelanggan",
				perms:    []string{"invoices_payments:view"},
				countSQL: `SELECT count(DISTINCT cr.id) FROM customer_receipt cr JOIN customer_receipt_allocation a ON a.receipt_id = cr.id WHERE a.invoice_id = $1 AND cr.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT DISTINCT cr.id, COALESCE(cr.doc_number, cr.id), cr.receipt_date::text, cr.status, cr.branch_id FROM customer_receipt cr JOIN customer_receipt_allocation a ON a.receipt_id = cr.id WHERE a.invoice_id = $1 AND cr.branch_id = ANY($2::text[]) ORDER BY cr.receipt_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
		)
		addJournalAndStock()

	case "purchase_order":
		specs = append(specs,
			relatedQuerySpec{
				entity:   "goods_receipt",
				label:    "Penerimaan Barang",
				perms:    []string{"goods_receipts:view"},
				countSQL: `SELECT count(*) FROM goods_receipt t WHERE t.po_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.id), t.doc_date::text, t.status, t.branch_id FROM goods_receipt t WHERE t.po_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "vendor_bill",
				label:    "Tagihan Pemasok",
				perms:    []string{"invoices_payments:view"},
				countSQL: `SELECT count(*) FROM vendor_bill t WHERE t.po_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.vendor_bill_no, t.id), t.doc_date::text, t.status, t.branch_id FROM vendor_bill t WHERE t.po_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
		)
		addJournalAndStock()

	case "goods_receipt":
		specs = append(specs,
			relatedQuerySpec{
				entity:   "purchase_order",
				label:    "Pesanan Pembelian",
				perms:    []string{"purchase_orders:view"},
				countSQL: `SELECT count(*) FROM purchase_order t JOIN goods_receipt gr ON gr.po_id = t.id WHERE gr.id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.id), t.doc_date::text, t.status, t.branch_id FROM purchase_order t JOIN goods_receipt gr ON gr.po_id = t.id WHERE gr.id = $1 AND t.branch_id = ANY($2::text[]) LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "vendor_bill",
				label:    "Tagihan Pemasok",
				perms:    []string{"invoices_payments:view"},
				countSQL: `SELECT count(*) FROM vendor_bill t WHERE t.gr_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.vendor_bill_no, t.id), t.doc_date::text, t.status, t.branch_id FROM vendor_bill t WHERE t.gr_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "purchase_return",
				label:    "Retur Pembelian",
				perms:    []string{"goods_receipts:view"},
				countSQL: `SELECT count(*) FROM purchase_return t WHERE t.gr_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.id), t.doc_date::text, t.status, t.branch_id FROM purchase_return t WHERE t.gr_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
		)
		addJournalAndStock()

	case "vendor_bill":
		specs = append(specs,
			relatedQuerySpec{
				entity:   "purchase_order",
				label:    "Pesanan Pembelian",
				perms:    []string{"purchase_orders:view"},
				countSQL: `SELECT count(*) FROM purchase_order t JOIN vendor_bill vb ON vb.po_id = t.id WHERE vb.id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.id), t.doc_date::text, t.status, t.branch_id FROM purchase_order t JOIN vendor_bill vb ON vb.po_id = t.id WHERE vb.id = $1 AND t.branch_id = ANY($2::text[]) LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "goods_receipt",
				label:    "Penerimaan Barang",
				perms:    []string{"goods_receipts:view"},
				countSQL: `SELECT count(*) FROM goods_receipt t JOIN vendor_bill vb ON vb.gr_id = t.id WHERE vb.id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.id), t.doc_date::text, t.status, t.branch_id FROM goods_receipt t JOIN vendor_bill vb ON vb.gr_id = t.id WHERE vb.id = $1 AND t.branch_id = ANY($2::text[]) LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "debit_note",
				label:    "Nota Debit",
				perms:    []string{"invoices_payments:view"},
				countSQL: `SELECT count(*) FROM debit_note t WHERE t.bill_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.id), t.doc_date::text, t.status, t.branch_id FROM debit_note t WHERE t.bill_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "payment",
				label:    "Pembayaran Pemasok",
				perms:    []string{"invoices_payments:view"},
				countSQL: `SELECT count(DISTINCT p.id) FROM payment p JOIN payment_allocation a ON a.payment_id = p.id WHERE a.bill_id = $1 AND p.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT DISTINCT p.id, COALESCE(p.number, p.id), p.doc_date::text, p.status, p.branch_id FROM payment p JOIN payment_allocation a ON a.payment_id = p.id WHERE a.bill_id = $1 AND p.branch_id = ANY($2::text[]) ORDER BY p.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
		)
		addJournalAndStock()

	case "item":
		specs = append(specs,
			relatedQuerySpec{
				entity:   "purchase_order",
				label:    "Pesanan Pembelian",
				perms:    []string{"purchase_orders:view"},
				countSQL: `SELECT count(DISTINCT po.id) FROM purchase_order po JOIN purchase_order_line l ON l.po_id = po.id WHERE l.item_id = $1 AND po.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT DISTINCT po.id, COALESCE(po.number, po.id), po.doc_date::text, po.status, po.branch_id FROM purchase_order po JOIN purchase_order_line l ON l.po_id = po.id WHERE l.item_id = $1 AND po.branch_id = ANY($2::text[]) ORDER BY po.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "sales_order",
				label:    "Pesanan Penjualan",
				perms:    []string{"sales_orders:view"},
				ownerCol: "so.owner_id",
				countSQL: `SELECT count(DISTINCT so.id) FROM sales_order so JOIN sales_order_line l ON l.sales_order_id = so.id WHERE l.item_id = $1 AND so.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT DISTINCT so.id, COALESCE(so.doc_number, so.id), so.doc_date::text, so.status, so.branch_id FROM sales_order so JOIN sales_order_line l ON l.sales_order_id = so.id WHERE l.item_id = $1 AND so.branch_id = ANY($2::text[]) ORDER BY so.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "stock_balance",
				label:    "Saldo Stok",
				perms:    []string{"inventory:view"},
				countSQL: `SELECT count(*) FROM stock_balance sb JOIN warehouse w ON w.id = sb.warehouse_id WHERE sb.item_id = $1 AND w.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT sb.warehouse_id, w.code || ' (' || sb.qty::text || ')', now()::date::text, 'active', w.branch_id FROM stock_balance sb JOIN warehouse w ON w.id = sb.warehouse_id WHERE sb.item_id = $1 AND w.branch_id = ANY($2::text[]) ORDER BY w.code ASC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "stock_ledger",
				label:    "Pergerakan Stok",
				perms:    []string{"inventory:view"},
				countSQL: `SELECT count(*) FROM stock_ledger sl WHERE sl.item_id = $1 AND sl.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT sl.id, COALESCE(sl.source_type || ' ' || sl.qty_delta::text, sl.id), sl.posting_date::text, 'posted', sl.branch_id FROM stock_ledger sl WHERE sl.item_id = $1 AND sl.branch_id = ANY($2::text[]) ORDER BY sl.posting_at DESC, sl.seq DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
		)

	case "party":
		specs = append(specs,
			relatedQuerySpec{
				entity:   "sales_order",
				label:    "Pesanan Penjualan",
				perms:    []string{"sales_orders:view"},
				ownerCol: "t.owner_id",
				countSQL: `SELECT count(*) FROM sales_order t WHERE t.customer_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM sales_order t WHERE t.customer_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "sales_invoice",
				label:    "Faktur Penjualan",
				perms:    []string{"invoices_payments:view"},
				ownerCol: "t.owner_id",
				countSQL: `SELECT count(*) FROM sales_invoice t WHERE t.customer_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.doc_number, t.id), t.doc_date::text, t.status, t.branch_id FROM sales_invoice t WHERE t.customer_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "purchase_order",
				label:    "Pesanan Pembelian",
				perms:    []string{"purchase_orders:view"},
				countSQL: `SELECT count(*) FROM purchase_order t WHERE t.vendor_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.id), t.doc_date::text, t.status, t.branch_id FROM purchase_order t WHERE t.vendor_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
			relatedQuerySpec{
				entity:   "vendor_bill",
				label:    "Tagihan Pemasok",
				perms:    []string{"invoices_payments:view"},
				countSQL: `SELECT count(*) FROM vendor_bill t WHERE t.vendor_id = $1 AND t.branch_id = ANY($2::text[])`,
				itemsSQL: `SELECT t.id, COALESCE(t.number, t.vendor_bill_no, t.id), t.doc_date::text, t.status, t.branch_id FROM vendor_bill t WHERE t.vendor_id = $1 AND t.branch_id = ANY($2::text[]) ORDER BY t.doc_date DESC LIMIT 10`,
				args:     []any{entityID, branches},
			},
		)

	default:
		addJournalAndStock()
	}

	for _, sp := range specs {
		if !actorHasAnyPerm(actor, sp.perms) {
			continue
		}
		countSQL := sp.countSQL
		itemsSQL := sp.itemsSQL
		args := append([]any{}, sp.args...)
		args[1] = actor.AllowedBranchIDsForAny(sp.perms...)
		ownOnly := len(sp.perms) == 1 && actor.RequiresOwnerScope(sp.perms[0])
		if sp.ownerCol != "" && (isOwnerScoped || ownOnly) {
			cond := " AND " + sp.ownerCol + " = $3"
			if !ownOnly {
				cond = " AND (" + sp.ownerCol + " IS NULL OR " + sp.ownerCol + " = $3)"
			}
			countSQL += cond
			itemsSQL = strings.Replace(itemsSQL, " ORDER BY ", cond+" ORDER BY ", 1)
			if !strings.Contains(itemsSQL, cond) {
				itemsSQL = strings.Replace(itemsSQL, " LIMIT ", cond+" LIMIT ", 1)
			}
			args = append(args, actor.ID)
		}

		var count int
		if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&count); err != nil {
			continue
		}
		items := []RelatedDocItem{}
		if count > 0 {
			rows, err := s.pool.Query(ctx, itemsSQL, args...)
			if err == nil {
				for rows.Next() {
					var it RelatedDocItem
					if err := rows.Scan(&it.ID, &it.Number, &it.Date, &it.Status, &it.BranchID); err == nil {
						items = append(items, it)
					}
				}
				rows.Close()
			}
		}
		resp.Groups = append(resp.Groups, RelatedDocGroup{
			Entity: sp.entity,
			Label:  sp.label,
			Count:  count,
			Items:  items,
		})
	}
	return resp, nil
}

func actorHasAnyPerm(actor *auth.Actor, perms []string) bool {
	if actor == nil {
		return false
	}
	if len(perms) == 0 {
		return true
	}
	for _, p := range perms {
		if actor.HasPermission(p) {
			return true
		}
	}
	return false
}

// Keep reference to shared package in case we extend error helpers.
var _ = shared.BadRequest
