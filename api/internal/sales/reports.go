package sales

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

func customerStatementSourceLabel(st string) string {
	switch st {
	case "sales_invoice":
		return "Faktur penjualan"
	case "sales_invoice_cancel":
		return "Pembatalan faktur penjualan"
	case "customer_receipt":
		return "Penerimaan pelanggan"
	case "customer_receipt_cancel":
		return "Pembatalan penerimaan pelanggan"
	case "customer_receipt_release":
		return "Pelepasan alokasi penerimaan"
	case "credit_note":
		return "Nota kredit"
	case "credit_note_cancel":
		return "Pembatalan nota kredit"
	case "credit_note_alloc":
		return "Alokasi nota kredit"
	case "credit_note_refund":
		return "Pengembalian dana nota kredit"
	case "ar_ap_offset":
		return "Kompensasi AR/AP"
	case "ar_ap_offset_cancel":
		return "Pembatalan kompensasi AR/AP"
	case "marketplace_settlement":
		return "Settlement marketplace"
	case "marketplace_settlement_cancel":
		return "Pembatalan settlement marketplace"
	case "finance_opening":
		return "Saldo awal"
	case "bad_debt_writeoff":
		return "Penghapusan piutang"
	case "bad_debt_writeoff_cancel":
		return "Pembatalan penghapusan piutang"
	case "fx_realized":
		return "Selisih kurs terealisasi"
	case "fx_revaluation":
		return "Revaluasi kurs"
	default:
		return st
	}
}

// ARAgingInvoiceLine represents one outstanding invoice in the AR aging report (FIN-08).
type ARAgingInvoiceLine struct {
	InvoiceID   string `json:"invoiceId"`
	DocNumber   string `json:"docNumber"`
	DueDate     string `json:"dueDate"`
	Outstanding string `json:"outstanding"`
	DaysOverdue int    `json:"daysOverdue"`
	Bucket      string `json:"bucket"`
}

// ARAgingRow is one customer row in the AR aging report (FIN-08).
type ARAgingRow struct {
	CustomerID   string               `json:"customerId"`
	CustomerCode string               `json:"customerCode"`
	CustomerName string               `json:"customerName"`
	Current      string               `json:"current"`
	Days1To30    string               `json:"days1To30"`
	Days31To60   string               `json:"days31To60"`
	Days61To90   string               `json:"days61To90"`
	Over90       string               `json:"over90"`
	Total        string               `json:"total"`
	Invoices     []ARAgingInvoiceLine `json:"invoices,omitempty"`
}

// GetARAging computes AR aging buckets from open_item_entry (kind='receivable') grouped by customer (FIN-08).
func (s *Service) GetARAging(ctx context.Context, actor *auth.Actor, asOf, branchID, customerID string) ([]ARAgingRow, error) {
	if err := requireAnyPerm(actor, [][2]string{{"financial_reports", "view"}, {"invoices_payments", "view"}}); err != nil {
		return nil, err
	}
	asOf = defaultDate(asOf)
	if !validDate(asOf) {
		return nil, shared.BadRequest("Tanggal laporan tidak valid.")
	}
	if branchID != "" {
		if err := requireBranch(actor, branchID); err != nil {
			return nil, err
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT o.target_id,
		       COALESCE(NULLIF(si.doc_number,''), NULLIF(fo.number,''), NULLIF(cn.doc_number,''), NULLIF(cr.doc_number,''), ''),
		       COALESCE(si.due_date::text, MAX(o.due_date)::text, MIN(o.posting_date)::text),
		       o.party_id, COALESCE(p.code,''), COALESCE(p.name,''),
		       sum(o.amount)::text
		FROM open_item_entry o
		LEFT JOIN party p ON p.id = o.party_id
		LEFT JOIN sales_invoice si ON o.target_type = 'sales_invoice' AND si.id = o.target_id
		LEFT JOIN finance_opening fo ON o.target_type = 'finance_opening' AND fo.id = o.target_id
		LEFT JOIN credit_note cn ON o.target_type = 'credit_note' AND cn.id = o.target_id
		LEFT JOIN customer_receipt cr ON o.target_type = 'customer_receipt' AND cr.id = o.target_id
		WHERE o.kind = 'receivable'
		  AND o.branch_id = ANY($1)
		  AND ($2 = '' OR o.branch_id = $2)
		  AND ($3 = '' OR o.party_id = $3)
		  AND o.posting_date <= $4::date
		GROUP BY o.target_type, o.target_id, si.doc_number, fo.number, cn.doc_number, cr.doc_number, si.due_date, o.party_id, p.code, p.name
		HAVING sum(o.amount) > 0
		ORDER BY p.name, 3, 2
	`, actor.BranchIDs, branchID, customerID, asOf)
	if err != nil {
		return nil, shared.Internal("Gagal membaca laporan aging piutang.", err)
	}
	defer rows.Close()

	asOfT, _ := time.Parse("2006-01-02", asOf)
	byCust := map[string]*ARAgingRow{}
	order := []string{}
	for rows.Next() {
		var invID, docNum, dueDate, custID, custCode, custName, outStr string
		if err := rows.Scan(&invID, &docNum, &dueDate, &custID, &custCode, &custName, &outStr); err != nil {
			return nil, shared.Internal("Gagal memindai aging piutang.", err)
		}
		out := mustDec(outStr)
		if !out.IsPositive() {
			continue
		}
		row, ok := byCust[custID]
		if !ok {
			row = &ARAgingRow{
				CustomerID:   custID,
				CustomerCode: custCode,
				CustomerName: custName,
				Current:      "0.00",
				Days1To30:    "0.00",
				Days31To60:   "0.00",
				Days61To90:   "0.00",
				Over90:       "0.00",
				Total:        "0.00",
			}
			byCust[custID] = row
			order = append(order, custID)
		}
		dueT, _ := time.Parse("2006-01-02", dueDate)
		days := int(asOfT.Sub(dueT).Hours() / 24)
		bucket := "current"
		var target *string
		switch {
		case days <= 0:
			bucket = "current"
			target = &row.Current
		case days <= 30:
			bucket = "1-30"
			target = &row.Days1To30
		case days <= 60:
			bucket = "31-60"
			target = &row.Days31To60
		case days <= 90:
			bucket = "61-90"
			target = &row.Days61To90
		default:
			bucket = ">90"
			target = &row.Over90
		}
		*target = moneyStr(mustDec(*target).Add(out))
		row.Total = moneyStr(mustDec(row.Total).Add(out))
		row.Invoices = append(row.Invoices, ARAgingInvoiceLine{
			InvoiceID:   invID,
			DocNumber:   docNum,
			DueDate:     dueDate,
			Outstanding: moneyStr(out),
			DaysOverdue: days,
			Bucket:      bucket,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca aging piutang.", err)
	}
	out := make([]ARAgingRow, 0, len(order))
	for _, id := range order {
		out = append(out, *byCust[id])
	}
	return out, nil
}

// CustomerStatementLine is one movement line on a customer statement (RPT-10).
type CustomerStatementLine struct {
	Date            string `json:"date"`
	SourceType      string `json:"sourceType"`
	SourceTypeLabel string `json:"sourceTypeLabel"`
	SourceID        string `json:"sourceId"`
	DocNumber       string `json:"docNumber"`
	Debit           string `json:"debit"`
	Credit          string `json:"credit"`
	RunningBalance  string `json:"runningBalance"`
}

// CustomerStatement is the full RPT-10 customer statement report.
type CustomerStatement struct {
	CustomerID     string                  `json:"customerId"`
	CustomerCode   string                  `json:"customerCode"`
	CustomerName   string                  `json:"customerName"`
	From           string                  `json:"from"`
	To             string                  `json:"to"`
	BranchID       string                  `json:"branchId,omitempty"`
	OpeningBalance string                  `json:"openingBalance"`
	TotalDebit     string                  `json:"totalDebit"`
	TotalCredit    string                  `json:"totalCredit"`
	ClosingBalance string                  `json:"closingBalance"`
	Lines          []CustomerStatementLine `json:"lines"`
	OpenDocuments  []ARAgingInvoiceLine    `json:"openDocuments"`
}

// GetCustomerStatement builds a customer account statement from open_item_entry (RPT-10).
func (s *Service) GetCustomerStatement(ctx context.Context, actor *auth.Actor, customerID, from, to, branchID string) (*CustomerStatement, error) {
	if err := requireAnyPerm(actor, [][2]string{{"financial_reports", "view"}, {"invoices_payments", "view"}}); err != nil {
		return nil, err
	}
	if customerID == "" {
		return nil, shared.BadRequest("Pelanggan wajib dipilih.")
	}
	if from == "" {
		from = time.Now().UTC().Format("2006-01-01")
	}
	if to == "" {
		to = shared.TodayDate(shared.DefaultTimezone)
	}
	if !validDate(from) || !validDate(to) {
		return nil, shared.BadRequest("Format tanggal laporan tidak valid.")
	}
	if branchID != "" {
		if err := requireBranch(actor, branchID); err != nil {
			return nil, err
		}
	}

	var code, name string
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(code,''), COALESCE(name,'') FROM party WHERE id = $1`, customerID).Scan(&code, &name); err != nil {
		return nil, shared.NotFound("Pelanggan tidak ditemukan.")
	}

	var openingStr string
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(amount), 0)::text
		FROM open_item_entry
		WHERE kind = 'receivable' AND party_id = $1
		  AND branch_id = ANY($2) AND ($3 = '' OR branch_id = $3)
		  AND posting_date < $4::date
	`, customerID, actor.BranchIDs, branchID, from).Scan(&openingStr); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal menghitung saldo awal rekening koran pelanggan.", err)
	}

	opening := mustDec(openingStr)
	running := opening
	totalDebit := decimal.Zero
	totalCredit := decimal.Zero

	rows, err := s.pool.Query(ctx, `
		SELECT o.posting_date::text, o.source_type, o.source_id, o.amount::text,
		       COALESCE(
		           NULLIF(si.doc_number,''),
		           NULLIF(cr.doc_number,''),
		           NULLIF(crr.doc_number,''),
		           NULLIF(cn.doc_number,''),
		           NULLIF(off.doc_number,''),
		           NULLIF(ms.number,''),
		           NULLIF(fo.number,''),
		           NULLIF(bdw.number,''),
		           ''
		       )
		FROM open_item_entry o
		LEFT JOIN sales_invoice si ON o.source_type IN ('sales_invoice','sales_invoice_cancel') AND si.id = o.source_id
		LEFT JOIN customer_receipt cr ON o.source_type IN ('customer_receipt','customer_receipt_cancel') AND cr.id = o.source_id
		LEFT JOIN customer_receipt_allocation cra ON o.source_type = 'customer_receipt_release' AND cra.id = o.source_id
		LEFT JOIN customer_receipt crr ON crr.id = cra.receipt_id
		LEFT JOIN credit_note cn ON o.source_type IN ('credit_note','credit_note_cancel','credit_note_alloc','credit_note_refund') AND cn.id = o.source_id
		LEFT JOIN ar_ap_offset off ON o.source_type IN ('ar_ap_offset','ar_ap_offset_cancel') AND off.id = o.source_id
		LEFT JOIN marketplace_settlement ms ON o.source_type IN ('marketplace_settlement','marketplace_settlement_cancel') AND ms.id = o.source_id
		LEFT JOIN finance_opening fo ON o.source_type = 'finance_opening' AND fo.id = o.source_id
		LEFT JOIN bad_debt_writeoff bdw ON o.source_type IN ('bad_debt_writeoff','bad_debt_writeoff_cancel') AND bdw.id = o.source_id
		WHERE o.kind = 'receivable' AND o.party_id = $1
		  AND o.branch_id = ANY($2) AND ($3 = '' OR o.branch_id = $3)
		  AND o.posting_date BETWEEN $4::date AND $5::date
		ORDER BY o.posting_date ASC, o.created_at ASC, o.id ASC
	`, customerID, actor.BranchIDs, branchID, from, to)
	if err != nil {
		return nil, shared.Internal("Gagal membaca rekening koran pelanggan.", err)
	}
	defer rows.Close()

	lines := []CustomerStatementLine{}
	for rows.Next() {
		var dt, st, si, aStr, docNum string
		if err := rows.Scan(&dt, &st, &si, &aStr, &docNum); err != nil {
			return nil, shared.Internal("Gagal memindai rekening koran pelanggan.", err)
		}
		amt := mustDec(aStr)
		debit := decimal.Zero
		credit := decimal.Zero
		if amt.IsPositive() {
			debit = amt
			totalDebit = totalDebit.Add(amt)
		} else {
			credit = amt.Abs()
			totalCredit = totalCredit.Add(credit)
		}
		running = running.Add(amt)
		lines = append(lines, CustomerStatementLine{
			Date:            dt,
			SourceType:      st,
			SourceTypeLabel: customerStatementSourceLabel(st),
			SourceID:        si,
			DocNumber:       docNum,
			Debit:           moneyStr(debit),
			Credit:          moneyStr(credit),
			RunningBalance:  moneyStr(running),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca rekening koran pelanggan.", err)
	}
	openDocs := []ARAgingInvoiceLine{}
	if aging, err := s.GetARAging(ctx, actor, to, branchID, customerID); err == nil && len(aging) > 0 {
		for _, r := range aging {
			openDocs = append(openDocs, r.Invoices...)
		}
	}
	return &CustomerStatement{
		CustomerID:     customerID,
		CustomerCode:   code,
		CustomerName:   name,
		From:           from,
		To:             to,
		BranchID:       branchID,
		OpeningBalance: moneyStr(opening),
		TotalDebit:     moneyStr(totalDebit),
		TotalCredit:    moneyStr(totalCredit),
		ClosingBalance: moneyStr(running),
		Lines:          lines,
		OpenDocuments:  openDocs,
	}, nil
}

// SalesReportRow is one grouped row in RPT-02 sales report.
type SalesReportRow struct {
	Key           string `json:"key"`
	Label         string `json:"label"`
	GrossSales    string `json:"grossSales"`
	Returns       string `json:"returns"`
	NetSales      string `json:"netSales"`
	COGS          string `json:"cogs,omitempty"`
	GrossMargin   string `json:"grossMargin,omitempty"`
	MarginPercent string `json:"marginPercent,omitempty"`
}

// GetSalesReport aggregates posted sales invoices and credit notes by item|customer|salesperson|branch (RPT-02).
// COGS and margin fields are omitted when actor lacks costing:view (AC-47).
func (s *Service) GetSalesReport(ctx context.Context, actor *auth.Actor, from, to, branchID, groupBy string) ([]SalesReportRow, error) {
	permissions := []string{"financial_reports:view", "sales_orders:view"}
	if err := auth.AuthorizeAny(actor, permissions, branchID); err != nil {
		return nil, err
	}
	if from == "" {
		from = time.Now().UTC().Format("2006-01-01")
	}
	if to == "" {
		to = shared.TodayDate(shared.DefaultTimezone)
	}
	if !validDate(from) || !validDate(to) {
		return nil, shared.BadRequest("Format tanggal laporan tidak valid.")
	}
	branches := actor.AllowedBranchIDsForAny(permissions...)
	otherOwnerBranches := branches
	if actor.RequiresOwnerScope("sales_orders:view") {
		otherOwnerBranches = actor.OtherOwnerBranchIDs("sales_orders:view")
	}
	type salesAgg struct {
		key        string
		label      string
		gross      decimal.Decimal
		returns    decimal.Decimal
		cogs       decimal.Decimal
		cogsReturn decimal.Decimal
	}
	agg := map[string]*salesAgg{}
	getAgg := func(key, label string) *salesAgg {
		if a, ok := agg[key]; ok {
			if a.label == "" && label != "" {
				a.label = label
			}
			return a
		}
		if label == "" {
			label = key
		}
		a := &salesAgg{key: key, label: label}
		agg[key] = a
		return a
	}

	var keyExpr, labelExpr, joinSQL string
	var posKeyExpr, posLabelExpr, posJoinSQL string
	switch groupBy {
	case "", "customer":
		keyExpr = "si.customer_id"
		labelExpr = "COALESCE(p.name, si.customer_id)"
		joinSQL = "LEFT JOIN party p ON p.id = si.customer_id"
		posKeyExpr = "COALESCE(ps.customer_id, 'pos_walkin')"
		posLabelExpr = "COALESCE(p.name, 'Penjualan kasir')"
		posJoinSQL = "LEFT JOIN party p ON p.id = ps.customer_id"
	case "item":
		keyExpr = "l.item_id"
		labelExpr = "COALESCE(i.name, l.item_id)"
		joinSQL = "LEFT JOIN item i ON i.id = l.item_id"
		posKeyExpr = "l.item_id"
		posLabelExpr = "COALESCE(i.name, l.item_id)"
		posJoinSQL = "LEFT JOIN item i ON i.id = l.item_id"
	case "salesperson":
		keyExpr = "COALESCE(si.salesperson_id, 'unassigned')"
		labelExpr = "COALESCE(u.name, 'Tidak ditetapkan')"
		joinSQL = "LEFT JOIN app_user u ON u.id = si.salesperson_id"
		posKeyExpr = "COALESCE(sess.cashier_id, ps.created_by, 'unassigned')"
		posLabelExpr = "COALESCE(u.name, 'Tidak ditetapkan')"
		posJoinSQL = "LEFT JOIN app_user u ON u.id = COALESCE(sess.cashier_id, ps.created_by)"
	case "branch":
		keyExpr = "si.branch_id"
		labelExpr = "COALESCE(b.name, si.branch_id)"
		joinSQL = "LEFT JOIN branch b ON b.id = si.branch_id"
		posKeyExpr = "ps.branch_id"
		posLabelExpr = "COALESCE(b.name, ps.branch_id)"
		posJoinSQL = "LEFT JOIN branch b ON b.id = ps.branch_id"
	default:
		return nil, shared.BadRequest("groupBy harus salah satu dari: item, customer, salesperson, branch.")
	}

	q := fmt.Sprintf(`
		SELECT %s AS grp_key, %s AS grp_label,
		       COALESCE(sum(l.line_subtotal), 0)::text AS gross_sales,
		       COALESCE(sum(l.total_cost_out + COALESCE(dnl.total_cost_out, 0)), 0)::text AS cogs
		FROM sales_invoice_line l
		JOIN sales_invoice si ON si.id = l.sales_invoice_id
		LEFT JOIN delivery_note_line dnl ON dnl.id = l.delivery_note_line_id
		%s
		WHERE si.status = 'posted'
		  AND si.branch_id = ANY($1)
		  AND ($2 = '' OR si.branch_id = $2)
		  AND si.posting_date BETWEEN $3::date AND $4::date
		  AND (si.branch_id = ANY($5::text[]) OR si.owner_id = $6)
		GROUP BY 1, 2
	`, keyExpr, labelExpr, joinSQL)

	rows, err := s.pool.Query(ctx, q, branches, branchID, from, to, otherOwnerBranches, actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca laporan penjualan.", err)
	}
	for rows.Next() {
		var key, label, grossStr, cogsStr string
		if err := rows.Scan(&key, &label, &grossStr, &cogsStr); err != nil {
			rows.Close()
			return nil, shared.Internal("Gagal memindai laporan penjualan.", err)
		}
		a := getAgg(key, label)
		a.gross = a.gross.Add(mustDec(grossStr))
		a.cogs = a.cogs.Add(mustDec(cogsStr))
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, shared.Internal("Gagal membaca laporan penjualan.", err)
	}
	rows.Close()

	// Include posted POS sales and returns (POS does not create sales_invoice, so no double-counting).
	posQ := fmt.Sprintf(`
		SELECT %s AS grp_key, %s AS grp_label,
		       COALESCE(sum(CASE WHEN ps.kind = 'sale' THEN l.line_total - l.tax_amount ELSE 0 END), 0)::text AS gross_sales,
		       COALESCE(sum(CASE WHEN ps.kind = 'return' THEN l.line_total - l.tax_amount ELSE 0 END), 0)::text AS returns_amt,
		       COALESCE(sum(CASE WHEN ps.kind = 'sale' THEN l.cogs_amount ELSE 0 END), 0)::text AS cogs_out,
		       COALESCE(sum(CASE WHEN ps.kind = 'return' THEN l.cogs_amount ELSE 0 END), 0)::text AS cogs_in
		FROM pos_sale_line l
		JOIN pos_sale ps ON ps.id = l.sale_id
		LEFT JOIN pos_session sess ON sess.id = ps.session_id
		%s
		WHERE ps.status = 'posted'
		  AND ps.branch_id = ANY($1)
		  AND ($2 = '' OR ps.branch_id = $2)
		  AND ps.posting_date BETWEEN $3::date AND $4::date
		  AND (ps.branch_id = ANY($5::text[]) OR ps.created_by = $6)
		GROUP BY 1, 2
	`, posKeyExpr, posLabelExpr, posJoinSQL)
	posRows, err := s.pool.Query(ctx, posQ, branches, branchID, from, to, otherOwnerBranches, actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca penjualan POS untuk laporan.", err)
	}
	for posRows.Next() {
		var key, label, grossStr, retStr, cogsOutStr, cogsInStr string
		if err := posRows.Scan(&key, &label, &grossStr, &retStr, &cogsOutStr, &cogsInStr); err != nil {
			posRows.Close()
			return nil, shared.Internal("Gagal memindai penjualan POS.", err)
		}
		a := getAgg(key, label)
		a.gross = a.gross.Add(mustDec(grossStr))
		a.returns = a.returns.Add(mustDec(retStr))
		a.cogs = a.cogs.Add(mustDec(cogsOutStr))
		a.cogsReturn = a.cogsReturn.Add(mustDec(cogsInStr))
	}
	if err := posRows.Err(); err != nil {
		posRows.Close()
		return nil, shared.Internal("Gagal membaca penjualan POS untuk laporan.", err)
	}
	posRows.Close()

	// Aggregate posted credit/debit notes (returns & price adjustments) by the same groupKey.
	var cnKeyExpr, cnLabelExpr, cnJoinSQL string
	switch groupBy {
	case "", "customer":
		cnKeyExpr = "cn.customer_id"
		cnLabelExpr = "COALESCE(p.name, cn.customer_id)"
		cnJoinSQL = "LEFT JOIN party p ON p.id = cn.customer_id"
	case "item":
		cnKeyExpr = "COALESCE(cnl.item_id, '')"
		cnLabelExpr = "COALESCE(i.name, cnl.item_id, 'Tanpa barang')"
		cnJoinSQL = "LEFT JOIN item i ON i.id = cnl.item_id"
	case "salesperson":
		cnKeyExpr = "COALESCE(si.salesperson_id, 'unassigned')"
		cnLabelExpr = "COALESCE(u.name, 'Tidak ditetapkan')"
		cnJoinSQL = "LEFT JOIN app_user u ON u.id = si.salesperson_id"
	case "branch":
		cnKeyExpr = "cn.branch_id"
		cnLabelExpr = "COALESCE(b.name, cn.branch_id)"
		cnJoinSQL = "LEFT JOIN branch b ON b.id = cn.branch_id"
	}
	cnRows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s AS grp_key, %s AS grp_label,
		       COALESCE(sum(CASE WHEN cn.direction = 'credit' THEN cnl.line_subtotal ELSE -cnl.line_subtotal END), 0)::text
		FROM credit_note_line cnl
		JOIN credit_note cn ON cn.id = cnl.credit_note_id
		LEFT JOIN sales_invoice si ON si.id = cn.sales_invoice_id
		%s
		WHERE cn.status = 'posted'
		  AND cn.branch_id = ANY($1)
		  AND ($2 = '' OR cn.branch_id = $2)
		  AND cn.posting_date BETWEEN $3::date AND $4::date
		  AND (cn.branch_id = ANY($5::text[]) OR si.owner_id = $6)
		GROUP BY 1, 2
	`, cnKeyExpr, cnLabelExpr, cnJoinSQL), branches, branchID, from, to, otherOwnerBranches, actor.ID)
	if err == nil {
		for cnRows.Next() {
			var k, lbl, v string
			if err := cnRows.Scan(&k, &lbl, &v); err == nil {
				a := getAgg(k, lbl)
				a.returns = a.returns.Add(mustDec(v))
			}
		}
		cnRows.Close()
	}

	// Aggregate posted sales returns COGS reversal by the same groupKey.
	var srKeyExpr, srLabelExpr, srJoinSQL string
	switch groupBy {
	case "", "customer":
		srKeyExpr = "sr.customer_id"
		srLabelExpr = "COALESCE(p.name, sr.customer_id)"
		srJoinSQL = "LEFT JOIN party p ON p.id = sr.customer_id"
	case "item":
		srKeyExpr = "srl.item_id"
		srLabelExpr = "COALESCE(i.name, srl.item_id)"
		srJoinSQL = "LEFT JOIN item i ON i.id = srl.item_id"
	case "salesperson":
		srKeyExpr = "COALESCE(si.salesperson_id, 'unassigned')"
		srLabelExpr = "COALESCE(u.name, 'Tidak ditetapkan')"
		srJoinSQL = "LEFT JOIN app_user u ON u.id = si.salesperson_id"
	case "branch":
		srKeyExpr = "sr.branch_id"
		srLabelExpr = "COALESCE(b.name, sr.branch_id)"
		srJoinSQL = "LEFT JOIN branch b ON b.id = sr.branch_id"
	}
	srRows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s AS grp_key, %s AS grp_label, COALESCE(sum(srl.total_cost_in), 0)::text
		FROM sales_return_line srl
		JOIN sales_return sr ON sr.id = srl.sales_return_id
		LEFT JOIN sales_invoice si ON si.id = sr.sales_invoice_id
		%s
		WHERE sr.status = 'posted'
		  AND sr.branch_id = ANY($1)
		  AND ($2 = '' OR sr.branch_id = $2)
		  AND sr.posting_date BETWEEN $3::date AND $4::date
		  AND (sr.branch_id = ANY($5::text[]) OR si.owner_id = $6)
		GROUP BY 1, 2
	`, srKeyExpr, srLabelExpr, srJoinSQL), branches, branchID, from, to, otherOwnerBranches, actor.ID)
	if err == nil {
		for srRows.Next() {
			var k, lbl, v string
			if err := srRows.Scan(&k, &lbl, &v); err == nil {
				a := getAgg(k, lbl)
				a.cogsReturn = a.cogsReturn.Add(mustDec(v))
			}
		}
		srRows.Close()
	}

	showCost := canSeeCost(actor)
	out := make([]SalesReportRow, 0, len(agg))
	for _, a := range agg {
		net := a.gross.Sub(a.returns)
		r := SalesReportRow{
			Key:        a.key,
			Label:      a.label,
			GrossSales: moneyStr(a.gross),
			Returns:    moneyStr(a.returns),
			NetSales:   moneyStr(net),
		}
		if showCost {
			cogs := a.cogs.Sub(a.cogsReturn)
			margin := net.Sub(cogs)
			marginPct := decimal.Zero
			if net.IsPositive() {
				marginPct = margin.Mul(decimal.NewFromInt(100)).DivRound(net, 2)
			}
			r.COGS = moneyStr(cogs)
			r.GrossMargin = moneyStr(margin)
			r.MarginPercent = marginPct.StringFixed(2)
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ni := mustDec(out[i].NetSales)
		nj := mustDec(out[j].NetSales)
		if !ni.Equal(nj) {
			return ni.GreaterThan(nj)
		}
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

// DeliveredNotInvoicedRow is one uninvoiced delivery line (RPT-11).
type DeliveredNotInvoicedRow struct {
	DeliveryNoteID   string `json:"deliveryNoteId"`
	DocNumber        string `json:"docNumber"`
	PostingDate      string `json:"postingDate"`
	CustomerID       string `json:"customerId"`
	CustomerName     string `json:"customerName"`
	ItemID           string `json:"itemId"`
	ItemName         string `json:"itemName"`
	UomName          string `json:"uomName"`
	DeliveredBaseQty string `json:"deliveredBaseQty"`
	InvoicedBaseQty  string `json:"invoicedBaseQty"`
	ReturnedBaseQty  string `json:"returnedBaseQty"`
	PendingBaseQty   string `json:"pendingBaseQty"`
}

// GetDeliveredNotInvoiced lists posted delivery note lines not yet fully invoiced or returned (RPT-11).
func (s *Service) GetDeliveredNotInvoiced(ctx context.Context, actor *auth.Actor, branchID, customerID string) ([]DeliveredNotInvoicedRow, error) {
	if err := requireAnyPerm(actor, [][2]string{{"invoices_payments", "view"}, {"sales_orders", "view"}, {"financial_reports", "view"}}); err != nil {
		return nil, err
	}
	if branchID != "" {
		if err := requireBranch(actor, branchID); err != nil {
			return nil, err
		}
	}
	rows, err := s.pool.Query(ctx, `
		SELECT dn.id, COALESCE(dn.doc_number,''), dn.posting_date::text, dn.customer_id, COALESCE(p.name,''),
		       l.item_id, COALESCE(i.name,''), COALESCE(u.name,''),
		       l.base_qty::text, l.qty_invoiced_base::text, l.qty_returned_base::text,
		       (l.base_qty - l.qty_invoiced_base - l.qty_returned_base)::text
		FROM delivery_note_line l
		JOIN delivery_note dn ON dn.id = l.delivery_note_id
		LEFT JOIN party p ON p.id = dn.customer_id
		LEFT JOIN item i ON i.id = l.item_id
		LEFT JOIN uom u ON u.id = l.uom_id
		WHERE dn.status = 'posted'
		  AND dn.branch_id = ANY($1)
		  AND ($2 = '' OR dn.branch_id = $2)
		  AND ($3 = '' OR dn.customer_id = $3)
		  AND (l.base_qty - l.qty_invoiced_base - l.qty_returned_base) > 0
		ORDER BY dn.posting_date ASC, dn.doc_number ASC, l.line_no ASC
	`, actor.BranchIDs, branchID, customerID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca register terkirim belum difakturkan.", err)
	}
	defer rows.Close()
	out := []DeliveredNotInvoicedRow{}
	for rows.Next() {
		var r DeliveredNotInvoicedRow
		if err := rows.Scan(&r.DeliveryNoteID, &r.DocNumber, &r.PostingDate, &r.CustomerID, &r.CustomerName,
			&r.ItemID, &r.ItemName, &r.UomName, &r.DeliveredBaseQty, &r.InvoicedBaseQty, &r.ReturnedBaseQty, &r.PendingBaseQty); err != nil {
			return nil, shared.Internal("Gagal memindai register terkirim belum difakturkan.", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DashboardQueues holds clickable operational queue counts for the dashboard (RPT-01).
type DashboardQueues struct {
	PendingApprovals   int    `json:"pendingApprovals"`
	OpenSalesOrders    int    `json:"openSalesOrders"`
	DeliveriesToday    int    `json:"deliveriesToday"`
	UnpaidInvoices     int    `json:"unpaidInvoices"`
	OverdueInvoices    int    `json:"overdueInvoices"`
	OverdueAmount      string `json:"overdueAmount"`
	HeldBatches        int    `json:"heldBatches"`
	LowStockItems      int    `json:"lowStockItems"`
	PendingSalesReturn int    `json:"pendingSalesReturns"`
}

// GetDashboardQueues returns operational queue counts scoped to actor branches (RPT-01).
func (s *Service) GetDashboardQueues(ctx context.Context, actor *auth.Actor, branchID, from, to string) (*DashboardQueues, error) {
	if actor == nil {
		return nil, shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if branchID != "" {
		if err := requireBranch(actor, branchID); err != nil {
			return nil, err
		}
	}
	today := shared.TodayDate(shared.DefaultTimezone)
	q := &DashboardQueues{OverdueAmount: "0.00"}

	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM approval_request
		WHERE status = 'menunggu' AND branch_id = ANY($1) AND ($2 = '' OR branch_id = $2)
	`, actor.BranchIDs, branchID).Scan(&q.PendingApprovals); err != nil {
		return nil, shared.Internal("Gagal menghitung antrean persetujuan.", err)
	}

	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM sales_order
		WHERE status = 'posted' AND is_short_closed = false
		  AND branch_id = ANY($1) AND ($2 = '' OR branch_id = $2)
	`, actor.BranchIDs, branchID).Scan(&q.OpenSalesOrders); err != nil {
		return nil, shared.Internal("Gagal menghitung pesanan penjualan terbuka.", err)
	}

	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM delivery_note
		WHERE posting_date = $3::date AND status <> 'cancelled'
		  AND branch_id = ANY($1) AND ($2 = '' OR branch_id = $2)
	`, actor.BranchIDs, branchID, today).Scan(&q.DeliveriesToday); err != nil {
		return nil, shared.Internal("Gagal menghitung pengiriman hari ini.", err)
	}

	if err := s.pool.QueryRow(ctx, `
		WITH inv_bal AS (
			SELECT si.id, si.due_date,
			       COALESCE((SELECT sum(o.amount) FROM open_item_entry o WHERE o.kind='receivable' AND o.target_type='sales_invoice' AND o.target_id=si.id), 0) AS bal
			FROM sales_invoice si
			WHERE si.status = 'posted' AND si.branch_id = ANY($1) AND ($2 = '' OR si.branch_id = $2)
		)
		SELECT count(*) FILTER (WHERE bal > 0),
		       count(*) FILTER (WHERE bal > 0 AND due_date < $3::date),
		       COALESCE(sum(bal) FILTER (WHERE bal > 0 AND due_date < $3::date), 0)::text
		FROM inv_bal
	`, actor.BranchIDs, branchID, today).Scan(&q.UnpaidInvoices, &q.OverdueInvoices, &q.OverdueAmount); err != nil {
		return nil, shared.Internal("Gagal menghitung faktur belum lunas.", err)
	}

	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM batch WHERE quality_status = 'ditahan'
	`).Scan(&q.HeldBatches); err != nil {
		return nil, shared.Internal("Gagal menghitung batch tertahan.", err)
	}

	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM sales_return
		WHERE status = 'draft' AND branch_id = ANY($1) AND ($2 = '' OR branch_id = $2)
	`, actor.BranchIDs, branchID).Scan(&q.PendingSalesReturn); err != nil {
		return nil, shared.Internal("Gagal menghitung retur penjualan draf.", err)
	}

	return q, nil
}
