package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const maxExport = 50000

type archiveSource struct {
	docType, table, number, party, amount, perm string
	ownerScoped                                 bool
}

var archiveSources = []archiveSource{
	{"purchase_order", "purchase_order", "number", "vendor_id", "d.grand_total", "purchase_orders:view", false},
	{"goods_receipt", "goods_receipt", "number", "vendor_id", "NULL::numeric", "goods_receipts:view", false},
	{"vendor_bill", "vendor_bill", "number", "vendor_id", "d.grand_total", "invoices_payments:view", false},
	{"payment", "payment", "number", "vendor_id", "d.amount", "invoices_payments:view", false},
	{"purchase_return", "purchase_return", "number", "vendor_id", "NULL::numeric", "goods_receipts:view", false},
	{"debit_note", "debit_note", "number", "vendor_id", "d.grand_total", "invoices_payments:view", false},
	{"quotation", "quotation", "doc_number", "customer_id", "d.grand_total", "sales_orders:view", true},
	{"sales_order", "sales_order", "doc_number", "customer_id", "d.grand_total", "sales_orders:view", true},
	{"delivery_note", "delivery_note", "doc_number", "customer_id", "NULL::numeric", "deliveries:view", true},
	{"sales_invoice", "sales_invoice", "doc_number", "customer_id", "d.grand_total", "invoices_payments:view", true},
	{"customer_receipt", "customer_receipt", "doc_number", "customer_id", "d.amount", "invoices_payments:view", false},
	{"sales_return", "sales_return", "doc_number", "customer_id", "NULL::numeric", "deliveries:view", false},
	{"credit_note", "credit_note", "doc_number", "customer_id", "d.grand_total", "invoices_payments:view", false},
}

// ArchiveFilter adalah penyaring pencarian arsip.
type ArchiveFilter struct {
	Q, DocType, BranchID, FromDate, ToDate string
	Limit, Offset                          int
}

// ArchiveRow adalah satu dokumen terposting/dibatalkan.
type ArchiveRow struct {
	DocID      string  `json:"docId"`
	DocType    string  `json:"docType"`
	DocNumber  string  `json:"docNumber"`
	BranchName string  `json:"branchName"`
	DocDate    string  `json:"docDate"`
	Status     string  `json:"status"`
	PartyName  string  `json:"partyName"`
	Amount     *string `json:"amount,omitempty"`
}

func authorizeArchive(actor *auth.Actor) error {
	return auth.AuthorizeAny(actor, []string{"audit_log:view", "audit_log:export", "documents:view"}, "")
}

// SearchArchive hanya memuat jenis dokumen yang boleh dilihat actor, pada cabangnya,
// dan untuk peran Sales hanya dokumen miliknya.
func (s *Service) SearchArchive(ctx context.Context, actor *auth.Actor, f ArchiveFilter) ([]ArchiveRow, int, error) {
	if err := authorizeArchive(actor); err != nil {
		return nil, 0, err
	}
	for _, d := range []string{f.FromDate, f.ToDate} {
		if d != "" && !isDate(d) {
			return nil, 0, shared.BadRequest("Format tanggal harus YYYY-MM-DD.")
		}
	}
	if f.BranchID != "" && !actor.HasBranch(f.BranchID) {
		return nil, 0, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	args := []any{actor.BranchIDs}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where := []string{"x.branch_id = ANY($1)"}
	if f.BranchID != "" {
		where = append(where, "x.branch_id = "+arg(f.BranchID))
	}
	if f.FromDate != "" {
		where = append(where, "x.doc_date >= "+arg(f.FromDate)+"::date")
	}
	if f.ToDate != "" {
		where = append(where, "x.doc_date <= "+arg(f.ToDate)+"::date")
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		p := arg("%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%")
		where = append(where, "(x.doc_number ILIKE "+p+" OR x.party_name ILIKE "+p+")")
	}
	ownerArg := ""
	selects := []string{}
	for _, src := range archiveSources {
		if (f.DocType != "" && f.DocType != src.docType) || !actor.HasPermission(src.perm) {
			continue
		}
		cond := "d.status IN ('posted', 'cancelled')"
		cond += " AND d.branch_id = ANY(" + arg(actor.AllowedBranchIDs(src.perm)) + "::text[])"
		if src.ownerScoped && (platform.IsOwnerScoped(actor) || actor.RequiresOwnerScope(src.perm)) {
			if ownerArg == "" {
				ownerArg = arg(actor.ID)
			}
			cond += " AND d.owner_id = " + ownerArg
		}
		amount := src.amount
		if src.docType == "purchase_order" && actor.ShouldHideCost(src.perm) {
			amount = "NULL::numeric"
		}
		selects = append(selects, fmt.Sprintf(`
			SELECT d.id AS doc_id, '%s' AS doc_type, COALESCE(d.%s, '') AS doc_number, d.branch_id, d.doc_date, d.status,
			       COALESCE(p.name, '') AS party_name, (%s)::text AS amount
			FROM %s d LEFT JOIN party p ON p.id = d.%s WHERE %s`,
			src.docType, src.number, amount, src.table, src.party, cond))
	}
	out := []ArchiveRow{}
	if len(selects) == 0 {
		return out, 0, nil
	}
	from := ` FROM (` + strings.Join(selects, " UNION ALL ") + `) x LEFT JOIN branch b ON b.id = x.branch_id WHERE ` + strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*)`+from, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung arsip.", err)
	}
	limit, offset := arg(f.Limit), arg(f.Offset)
	rows, err := s.pool.Query(ctx, `SELECT x.doc_id, x.doc_type, x.doc_number, COALESCE(b.name, ''), x.doc_date::text, x.status, x.party_name, x.amount`+
		from+` ORDER BY x.doc_date DESC, x.doc_type, x.doc_number, x.doc_id LIMIT `+limit+` OFFSET `+offset, args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal mencari arsip.", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r ArchiveRow
		if err := rows.Scan(&r.DocID, &r.DocType, &r.DocNumber, &r.BranchName, &r.DocDate, &r.Status, &r.PartyName, &r.Amount); err != nil {
			return nil, 0, shared.Internal("Gagal membaca arsip.", err)
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// ExportArchive menghasilkan seluruh hasil pencarian sebagai CSV (aman dari injeksi
// formula) atau JSON, dan mencatatnya di audit log. Tidak pernah memotong diam-diam.
func (s *Service) ExportArchive(ctx context.Context, actor *auth.Actor, f ArchiveFilter, format string, meta system.AuditMeta) ([]byte, error) {
	if err := auth.AuthorizeAny(actor, []string{"audit_log:export", "documents:export"}, ""); err != nil {
		return nil, err
	}
	if format != "csv" && format != "json" {
		return nil, shared.BadRequest("Format ekspor harus csv atau json.")
	}
	f.Limit, f.Offset = maxExport, 0
	rows, total, err := s.SearchArchive(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	if total > maxExport {
		return nil, shared.BadRequest(fmt.Sprintf("Hasil %d dokumen melebihi %d. Persempit rentang tanggal.", total, maxExport))
	}
	var out []byte
	if format == "json" {
		out, err = json.Marshal(map[string]any{"data": rows, "total": total})
	} else {
		cells := make([][]string, 0, len(rows))
		headers := []string{"Jenis", "Nomor", "Cabang", "Tanggal", "Status", "Pihak"}
		hideAmount := f.DocType == "purchase_order" && actor.ShouldHideCost("purchase_orders:view")
		if !hideAmount {
			headers = append(headers, "Nilai")
		}
		for _, r := range rows {
			row := []string{r.DocType, r.DocNumber, r.BranchName, r.DocDate, r.Status, r.PartyName}
			if !hideAmount {
				amount := ""
				if r.Amount != nil {
					amount = *r.Amount
				}
				row = append(row, amount)
			}
			cells = append(cells, row)
		}
		out, err = shared.BuildSafeCSV(headers, cells)
	}
	if err != nil {
		return nil, shared.Internal("Gagal membuat berkas ekspor.", err)
	}
	if err := system.WriteAuditPool(ctx, s.pool, actor, "archive_export", "archive", nil, nil, nil,
		map[string]any{"format": format, "rows": total, "docType": f.DocType, "branchId": f.BranchID, "fromDate": f.FromDate, "toDate": f.ToDate, "q": f.Q}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit ekspor.", err)
	}
	return out, nil
}
