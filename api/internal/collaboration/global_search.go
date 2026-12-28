package collaboration

import (
	"context"
	"strings"
	"time"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
)

// GlobalSearchHit is one matched record from GET /api/search (Cmd+K).
type GlobalSearchHit struct {
	Type      string     `json:"type"`
	Label     string     `json:"label"`
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	Title     string     `json:"title"`
	Subtitle  string     `json:"subtitle,omitempty"`
	Status    string     `json:"status,omitempty"`
	BranchID  *string    `json:"branchId,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// GlobalSearchResult groups counts and hits across entity types.
type GlobalSearchResult struct {
	Query   string            `json:"query"`
	Counts  map[string]int    `json:"counts"`
	Results []GlobalSearchHit `json:"results"`
}

// GlobalSearch searches master data and documents respecting permissions, branch scope, and owner scope.
func (s *Service) GlobalSearch(ctx context.Context, actor *auth.Actor, q string, typesCSV string, limit int) (*GlobalSearchResult, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	q = strings.TrimSpace(q)
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}
	res := &GlobalSearchResult{
		Query:   q,
		Counts:  map[string]int{},
		Results: []GlobalSearchHit{},
	}
	if q == "" {
		return res, nil
	}

	wanted := map[string]bool{}
	if strings.TrimSpace(typesCSV) != "" {
		for _, t := range strings.Split(typesCSV, ",") {
			t = strings.ToLower(strings.TrimSpace(t))
			if t != "" {
				wanted[t] = true
			}
		}
	}
	wantType := func(t string) bool {
		if len(wanted) == 0 {
			return true
		}
		return wanted[t]
	}

	pattern := "%" + q + "%"
	branches := actor.BranchIDs
	isOwnerScoped := platform.IsOwnerScoped(actor)

	type searchSpec struct {
		typ       string
		label     string
		perms     []string
		branchReq bool
		ownerCol  string
		sql       string
		args      []any
	}

	specs := []searchSpec{
		{
			typ:   "item",
			label: "Barang",
			perms: []string{"items:view", "inventory:view", "sales_orders:view", "purchase_orders:view", "pos:view"},
			sql: `SELECT id, sku, name, item_type, CASE WHEN active THEN 'active' ELSE 'inactive' END, NULL::text, updated_at
			      FROM item
			      WHERE (sku ILIKE $1 OR name ILIKE $1 OR COALESCE(brand,'') ILIKE $1
			             OR EXISTS (SELECT 1 FROM item_barcode ib WHERE ib.item_id = item.id AND ib.barcode ILIKE $1))
			      ORDER BY (lower(sku) = lower($2)) DESC, updated_at DESC LIMIT $3`,
			args: []any{pattern, q, limit},
		},
		{
			typ:       "party",
			label:     "Kontak",
			perms:     []string{"contacts:view", "sales_orders:view", "purchase_orders:view", "invoices_payments:view"},
			branchReq: true,
			ownerCol:  "owner_id",
			sql: `SELECT id, code, name,
			             CASE WHEN is_customer AND is_supplier THEN 'Pelanggan & Pemasok' WHEN is_customer THEN 'Pelanggan' WHEN is_supplier THEN 'Pemasok' ELSE 'Kontak' END,
			             CASE WHEN active THEN 'active' ELSE 'inactive' END,
			             branch_id, updated_at
			      FROM party
			      WHERE (branch_id IS NULL OR branch_id = ANY($1::text[]))
			        AND (code ILIKE $2 OR name ILIKE $2)
			      ORDER BY (lower(code) = lower($3)) DESC, updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:   "account",
			label: "Akun",
			perms: []string{"accounting:view", "financial_reports:view", "admin_settings:view"},
			sql: `SELECT id, code, name, root_type, CASE WHEN active THEN 'active' ELSE 'inactive' END, NULL::text, updated_at
			      FROM account WHERE (code ILIKE $1 OR name ILIKE $1)
			      ORDER BY code ASC LIMIT $2`,
			args: []any{pattern, limit},
		},
		{
			typ:       "warehouse",
			label:     "Gudang",
			perms:     []string{"inventory:view", "items:view", "pos:view"},
			branchReq: true,
			sql: `SELECT id, code, name, type, CASE WHEN active THEN 'active' ELSE 'inactive' END, branch_id, updated_at
			      FROM warehouse WHERE branch_id = ANY($1::text[]) AND (code ILIKE $2 OR name ILIKE $2)
			      ORDER BY code ASC LIMIT $3`,
			args: []any{branches, pattern, limit},
		},
		{
			typ:       "fixed_asset",
			label:     "Aset Tetap",
			perms:     []string{"accounting:view"},
			branchReq: true,
			sql: `SELECT id, code, name, location, status, branch_id, updated_at
			      FROM fixed_asset WHERE branch_id = ANY($1::text[]) AND (code ILIKE $2 OR name ILIKE $2)
			      ORDER BY updated_at DESC LIMIT $3`,
			args: []any{branches, pattern, limit},
		},
		{
			typ:       "employee",
			label:     "Karyawan",
			perms:     []string{"hr_payroll:create", "hr_payroll:approve", "hr_payroll:post"},
			branchReq: true,
			sql: `SELECT id, employee_number, full_name, position_name, CASE WHEN active THEN 'active' ELSE 'inactive' END, branch_id, updated_at
			      FROM hr_employee WHERE branch_id = ANY($1::text[]) AND (employee_number ILIKE $2 OR full_name ILIKE $2)
			      ORDER BY full_name ASC LIMIT $3`,
			args: []any{branches, pattern, limit},
		},
		{
			typ:       "quotation",
			label:     "Penawaran",
			perms:     []string{"sales_orders:view"},
			branchReq: true,
			ownerCol:  "owner_id",
			sql: `SELECT id, COALESCE(doc_number, id), COALESCE(doc_number, id), doc_date::text, status, branch_id, updated_at
			      FROM quotation WHERE branch_id = ANY($1::text[]) AND (doc_number ILIKE $2 OR id = $3)
			      ORDER BY updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:       "sales_order",
			label:     "Pesanan Penjualan",
			perms:     []string{"sales_orders:view"},
			branchReq: true,
			ownerCol:  "owner_id",
			sql: `SELECT id, COALESCE(doc_number, id), COALESCE(doc_number, id), doc_date::text, status, branch_id, updated_at
			      FROM sales_order WHERE branch_id = ANY($1::text[]) AND (doc_number ILIKE $2 OR id = $3)
			      ORDER BY updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:       "delivery_note",
			label:     "Surat Jalan",
			perms:     []string{"deliveries:view"},
			branchReq: true,
			ownerCol:  "owner_id",
			sql: `SELECT id, COALESCE(doc_number, id), COALESCE(doc_number, id), doc_date::text, status, branch_id, updated_at
			      FROM delivery_note WHERE branch_id = ANY($1::text[]) AND (doc_number ILIKE $2 OR id = $3)
			      ORDER BY updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:       "sales_invoice",
			label:     "Faktur Penjualan",
			perms:     []string{"invoices_payments:view"},
			branchReq: true,
			ownerCol:  "owner_id",
			sql: `SELECT id, COALESCE(doc_number, id), COALESCE(doc_number, id), doc_date::text, status, branch_id, updated_at
			      FROM sales_invoice WHERE branch_id = ANY($1::text[]) AND (doc_number ILIKE $2 OR id = $3)
			      ORDER BY updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:       "purchase_request",
			label:     "Permintaan Pembelian",
			perms:     []string{"purchase_orders:view"},
			branchReq: true,
			sql: `SELECT id, COALESCE(number, id), COALESCE(number, id), doc_date::text, status, branch_id, updated_at
			      FROM purchase_request WHERE branch_id = ANY($1::text[]) AND (number ILIKE $2 OR id = $3)
			      ORDER BY updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:       "purchase_order",
			label:     "Pesanan Pembelian",
			perms:     []string{"purchase_orders:view"},
			branchReq: true,
			sql: `SELECT id, COALESCE(number, id), COALESCE(number, id), doc_date::text, status, branch_id, updated_at
			      FROM purchase_order WHERE branch_id = ANY($1::text[]) AND (number ILIKE $2 OR id = $3)
			      ORDER BY updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:       "goods_receipt",
			label:     "Penerimaan Barang",
			perms:     []string{"goods_receipts:view"},
			branchReq: true,
			sql: `SELECT id, COALESCE(number, id), COALESCE(number, id), doc_date::text, status, branch_id, updated_at
			      FROM goods_receipt WHERE branch_id = ANY($1::text[]) AND (number ILIKE $2 OR id = $3)
			      ORDER BY updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:       "vendor_bill",
			label:     "Tagihan Pemasok",
			perms:     []string{"invoices_payments:view"},
			branchReq: true,
			sql: `SELECT id, COALESCE(number, vendor_bill_no, id), COALESCE(number, vendor_bill_no, id), doc_date::text, status, branch_id, updated_at
			      FROM vendor_bill WHERE branch_id = ANY($1::text[]) AND (number ILIKE $2 OR vendor_bill_no ILIKE $2 OR id = $3)
			      ORDER BY updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:       "stock_transfer",
			label:     "Transfer Stok",
			perms:     []string{"inventory:view"},
			branchReq: true,
			sql: `SELECT id, COALESCE(number, id), COALESCE(number, id), posting_date::text, status, branch_id, updated_at
			      FROM stock_transfer WHERE (branch_id = ANY($1::text[]) OR to_branch_id = ANY($1::text[])) AND (number ILIKE $2 OR id = $3)
			      ORDER BY updated_at DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
		{
			typ:       "journal_entry",
			label:     "Jurnal",
			perms:     []string{"accounting:view"},
			branchReq: true,
			sql: `SELECT je.id, je.number, je.number, COALESCE(je.memo, je.posting_date::text), 'posted',
			             (SELECT min(l.branch_id) FROM journal_line l WHERE l.entry_id = je.id), je.created_at
			      FROM journal_entry je
			      WHERE EXISTS (SELECT 1 FROM journal_line l WHERE l.entry_id = je.id)
			        AND NOT EXISTS (SELECT 1 FROM journal_line l WHERE l.entry_id = je.id AND NOT (l.branch_id = ANY($1::text[])))
			        AND (je.number ILIKE $2 OR COALESCE(je.memo,'') ILIKE $2 OR je.id = $3)
			      ORDER BY je.posting_date DESC LIMIT $4`,
			args: []any{branches, pattern, q, limit},
		},
	}

	for _, sp := range specs {
		if !wantType(sp.typ) || !actorHasAnyPerm(actor, sp.perms) {
			continue
		}
		query := sp.sql
		args := append([]any{}, sp.args...)
		if sp.branchReq {
			allowed := actor.AllowedBranchIDsForAny(sp.perms...)
			if len(allowed) == 0 {
				continue
			}
			args[0] = allowed
		}
		ownOnly := len(sp.perms) == 1 && actor.RequiresOwnerScope(sp.perms[0])
		if sp.ownerCol != "" && (isOwnerScoped || ownOnly) {
			cond := " AND " + sp.ownerCol + " = $5"
			if !ownOnly {
				cond = " AND (" + sp.ownerCol + " IS NULL OR " + sp.ownerCol + " = $5)"
			}
			query = strings.Replace(query, " ORDER BY ", cond+" ORDER BY ", 1)
			args = append(args, actor.ID)
		}

		rows, err := s.pool.Query(ctx, query, args...)
		if err != nil {
			continue
		}
		count := 0
		for rows.Next() {
			var h GlobalSearchHit
			if err := rows.Scan(&h.ID, &h.Code, &h.Title, &h.Subtitle, &h.Status, &h.BranchID, &h.UpdatedAt); err == nil {
				h.Type = sp.typ
				h.Label = sp.label
				res.Results = append(res.Results, h)
				count++
			}
		}
		rows.Close()
		if count > 0 {
			res.Counts[sp.typ] = count
		}
	}

	return res, nil
}

var _ = shared.BadRequest
