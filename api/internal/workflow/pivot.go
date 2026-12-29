package workflow

import (
	"context"
	"fmt"
	"sort"
	"time"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
)

type pivotDim struct{ key, label string }

type pivotSource struct {
	perms   []string
	from    string
	where   string
	date    string
	branch  string
	rows    map[string]pivotDim
	cols    map[string]pivotDim
	metrics map[string]string
}

func monthDim(column string) pivotDim {
	expr := "to_char(" + column + ", 'YYYY-MM')"
	return pivotDim{expr, expr}
}

var branchDim = pivotDim{"b.id", "b.name"}

// Seluruh potongan SQL di bawah ini konstanta; masukan pengguna hanya memilih kunci.
func pivotSources() map[string]pivotSource {
	party := pivotDim{"p.id", "COALESCE(p.name, 'Tanpa kontak')"}
	category := pivotDim{"COALESCE(c.id, '')", "COALESCE(c.name, 'Tanpa kategori')"}
	trade := func(header, line, fk, partyColumn, qty string, perms []string) pivotSource {
		return pivotSource{
			perms: perms,
			from: header + " d JOIN " + line + " l ON l." + fk + " = d.id JOIN branch b ON b.id = d.branch_id" +
				" LEFT JOIN party p ON p.id = d." + partyColumn +
				" LEFT JOIN item i ON i.id = l.item_id LEFT JOIN item_category c ON c.id = i.category_id",
			where: "d.status = 'posted'", date: "d.posting_date", branch: "d.branch_id",
			rows:    map[string]pivotDim{"branch": branchDim, "month": monthDim("d.posting_date"), "category": category, "party": party},
			cols:    map[string]pivotDim{"branch": branchDim, "month": monthDim("d.posting_date")},
			metrics: map[string]string{"amount": "SUM(l.line_total)", "qty": "SUM(" + qty + ")", "count": "COUNT(DISTINCT d.id)"},
		}
	}
	return map[string]pivotSource{
		"sales": trade("sales_invoice", "sales_invoice_line", "sales_invoice_id", "customer_id", "l.base_qty",
			[]string{"sales_orders:view", "financial_reports:view"}),
		"purchases": trade("vendor_bill", "vendor_bill_line", "bill_id", "vendor_id", "l.qty * l.conversion_factor",
			[]string{"purchase_orders:view", "financial_reports:view"}),
		"stock": {
			perms: []string{"inventory:view"},
			from: "stock_ledger d JOIN branch b ON b.id = d.branch_id JOIN item i ON i.id = d.item_id" +
				" LEFT JOIN item_category c ON c.id = i.category_id",
			where: "TRUE", date: "d.posting_date", branch: "d.branch_id",
			rows:    map[string]pivotDim{"branch": branchDim, "month": monthDim("d.posting_date"), "category": category},
			cols:    map[string]pivotDim{"branch": branchDim, "month": monthDim("d.posting_date")},
			metrics: map[string]string{"amount": "SUM(d.value_delta)", "qty": "SUM(d.qty_delta)", "count": "COUNT(DISTINCT d.source_id)"},
		},
		"gl": {
			perms: []string{"accounting:view", "financial_reports:view"},
			from: "journal_line l JOIN journal_entry d ON d.id = l.entry_id JOIN account a ON a.id = l.account_id" +
				" JOIN branch b ON b.id = l.branch_id",
			where: "NOT d.is_closing", date: "d.posting_date", branch: "l.branch_id",
			rows: map[string]pivotDim{"branch": branchDim, "month": monthDim("d.posting_date"), "account": {"a.id", "a.code || ' ' || a.name"}},
			cols: map[string]pivotDim{"branch": branchDim, "month": monthDim("d.posting_date"), "rootType": {"a.root_type", "a.root_type"}},
			// Debit dikurangi kredit.
			metrics: map[string]string{"amount": "SUM(l.debit - l.credit)", "count": "COUNT(DISTINCT d.id)"},
		},
	}
}

type PivotQuery struct {
	Source, RowDim, ColDim, Metric, From, To, BranchID string
}

type PivotColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type PivotRow struct {
	Key    string            `json:"key"`
	Label  string            `json:"label"`
	Values map[string]string `json:"values"`
	Total  string            `json:"total"`
}

type PivotResult struct {
	Source       string            `json:"source"`
	RowDim       string            `json:"rowDim"`
	ColDim       string            `json:"colDim"`
	Metric       string            `json:"metric"`
	MetricLabel  string            `json:"metricLabel,omitempty"`
	BasisNote    string            `json:"basisNote,omitempty"`
	From         string            `json:"from"`
	To           string            `json:"to"`
	Columns      []PivotColumn     `json:"columns"`
	Rows         []PivotRow        `json:"rows"`
	ColumnTotals map[string]string `json:"columnTotals"`
	GrandTotal   string            `json:"grandTotal"`
}

func pivotBasis(source, metric string) (string, string) {
	switch source {
	case "sales":
		switch metric {
		case "amount":
			return "Penjualan termasuk PPN", "Berdasarkan faktur penjualan terposting (termasuk PPN, tidak termasuk transaksi POS maupun retur)."
		case "qty":
			return "Jumlah terjual (satuan dasar)", "Berdasarkan faktur penjualan terposting (tidak termasuk transaksi POS maupun retur)."
		case "count":
			return "Jumlah faktur penjualan", "Faktur penjualan terposting (tidak termasuk transaksi POS)."
		}
	case "purchases":
		switch metric {
		case "amount":
			return "Pembelian termasuk PPN", "Berdasarkan tagihan pemasok terposting (termasuk PPN, tidak termasuk retur)."
		case "qty":
			return "Jumlah dibeli (satuan dasar)", "Berdasarkan tagihan pemasok terposting (tidak termasuk retur)."
		case "count":
			return "Jumlah tagihan pemasok", "Tagihan pemasok terposting."
		}
	case "stock":
		switch metric {
		case "amount":
			return "Nilai mutasi stok", "Berdasarkan buku besar stok (masuk positif, keluar negatif)."
		case "qty":
			return "Kuantitas mutasi stok", "Berdasarkan buku besar stok (satuan dasar)."
		case "count":
			return "Jumlah dokumen mutasi", "Dokumen unik pada buku besar stok."
		}
	case "gl":
		switch metric {
		case "amount":
			return "Neto debit dikurangi kredit", "Berdasarkan jurnal terposting (tidak termasuk jurnal penutup)."
		case "count":
			return "Jumlah entri jurnal", "Jurnal terposting (tidak termasuk jurnal penutup)."
		}
	}
	return "", ""
}

// Pivot menghitung silang dua dimensi; total dihitung database (GROUPING SETS)
// sehingga jumlah dokumen tidak terhitung ganda.
func (s *Service) Pivot(ctx context.Context, actor *auth.Actor, q PivotQuery) (*PivotResult, error) {
	src, ok := pivotSources()[q.Source]
	if !ok {
		return nil, shared.BadRequest("Sumber pivot tidak dikenal.")
	}
	if err := auth.AuthorizeAny(actor, src.perms, ""); err != nil {
		return nil, err
	}
	row, rowOK := src.rows[q.RowDim]
	col, colOK := src.cols[q.ColDim]
	metric, metricOK := src.metrics[q.Metric]
	if !rowOK || !colOK || !metricOK || q.RowDim == q.ColDim {
		return nil, shared.BadRequest("Kombinasi dimensi atau ukuran tidak tersedia untuk sumber ini.")
	}
	if q.Metric == "amount" && ((q.Source == "stock" && (auth.Authorize(actor, "costing:view", "") != nil || actor.ShouldHideCost("inventory:view"))) ||
		(q.Source == "purchases" && actor.ShouldHideCost("purchase_orders:view"))) {
		return nil, shared.Forbidden("Nilai persediaan memerlukan izin harga pokok.")
	}
	now := time.Now()
	if q.From == "" {
		q.From = fmt.Sprintf("%d-01-01", now.Year())
	}
	if q.To == "" {
		q.To = now.Format("2006-01-02")
	}
	if !isDate(q.From) || !isDate(q.To) || q.To < q.From {
		return nil, shared.BadRequest("Rentang tanggal tidak valid.")
	}
	if err := auth.AuthorizeAny(actor, src.perms, q.BranchID); err != nil {
		return nil, err
	}
	args := []any{actor.AllowedBranchIDsForAny(src.perms...), q.From, q.To}
	where := src.where + " AND " + src.branch + " = ANY($1) AND " + src.date + " BETWEEN $2::date AND $3::date"
	if q.BranchID != "" {
		args = append(args, q.BranchID)
		where += fmt.Sprintf(" AND %s = $%d", src.branch, len(args))
	}
	if q.Source == "sales" && (platform.IsOwnerScoped(actor) || actor.RequiresOwnerScope("sales_orders:view")) {
		args = append(args, actor.ID)
		where += fmt.Sprintf(" AND d.owner_id = $%d", len(args))
	}
	sql := fmt.Sprintf(`
		SELECT GROUPING(%[1]s)::int, GROUPING(%[2]s)::int, COALESCE(%[1]s, ''), COALESCE(%[2]s, ''),
		       COALESCE(max(%[3]s), ''), COALESCE(max(%[4]s), ''), COALESCE(%[5]s, 0)::text
		FROM %[6]s WHERE %[7]s
		GROUP BY GROUPING SETS ((%[1]s, %[2]s), (%[1]s), (%[2]s), ())`,
		row.key, col.key, row.label, col.label, metric, src.from, where)
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, shared.Internal("Gagal menghitung pivot.", err)
	}
	defer rows.Close()
	metricLabel, basisNote := pivotBasis(q.Source, q.Metric)
	out := &PivotResult{Source: q.Source, RowDim: q.RowDim, ColDim: q.ColDim, Metric: q.Metric,
		MetricLabel: metricLabel, BasisNote: basisNote, From: q.From, To: q.To,
		Columns: []PivotColumn{}, Rows: []PivotRow{}, ColumnTotals: map[string]string{}, GrandTotal: "0"}
	byRow := map[string]*PivotRow{}
	get := func(key string) *PivotRow {
		if byRow[key] == nil {
			byRow[key] = &PivotRow{Key: key, Values: map[string]string{}}
		}
		return byRow[key]
	}
	for rows.Next() {
		var rowTotal, colTotal int
		var rk, ck, rl, cl, value string
		if err := rows.Scan(&rowTotal, &colTotal, &rk, &ck, &rl, &cl, &value); err != nil {
			return nil, shared.Internal("Gagal membaca pivot.", err)
		}
		// GROUPING = 1 berarti dimensi itu sudah dijumlahkan.
		switch {
		case rowTotal == 1 && colTotal == 1:
			out.GrandTotal = value
		case rowTotal == 1:
			out.Columns = append(out.Columns, PivotColumn{Key: ck, Label: cl})
			out.ColumnTotals[ck] = value
		case colTotal == 1:
			r := get(rk)
			r.Label, r.Total = rl, value
		default:
			get(rk).Values[ck] = value
		}
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca pivot.", err)
	}
	for _, r := range byRow {
		out.Rows = append(out.Rows, *r)
	}
	sort.Slice(out.Columns, func(i, j int) bool { return out.Columns[i].Label < out.Columns[j].Label })
	sort.Slice(out.Rows, func(i, j int) bool {
		if out.Rows[i].Label != out.Rows[j].Label {
			return out.Rows[i].Label < out.Rows[j].Label
		}
		return out.Rows[i].Key < out.Rows[j].Key
	})
	return out, nil
}
