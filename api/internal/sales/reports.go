package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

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
		SELECT o.target_id, COALESCE(si.doc_number, o.target_id),
		       COALESCE(si.due_date::text, MAX(o.due_date)::text, MIN(o.posting_date)::text),
		       o.party_id, COALESCE(p.code,''), COALESCE(p.name,''),
		       sum(o.amount)::text
		FROM open_item_entry o
		LEFT JOIN party p ON p.id = o.party_id
		LEFT JOIN sales_invoice si ON o.target_type = 'sales_invoice' AND si.id = o.target_id
		WHERE o.kind = 'receivable'
		  AND o.branch_id = ANY($1)
		  AND ($2 = '' OR o.branch_id = $2)
		  AND ($3 = '' OR o.party_id = $3)
		  AND o.posting_date <= $4::date
		GROUP BY o.target_type, o.target_id, si.doc_number, si.due_date, o.party_id, p.code, p.name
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
	Date           string `json:"date"`
	SourceType     string `json:"sourceType"`
	SourceID       string `json:"sourceId"`
	DocNumber      string `json:"docNumber"`
	Debit          string `json:"debit"`
	Credit         string `json:"credit"`
	RunningBalance string `json:"runningBalance"`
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
	_ = s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(amount), 0)::text
		FROM open_item_entry
		WHERE kind = 'receivable' AND party_id = $1
		  AND branch_id = ANY($2) AND ($3 = '' OR branch_id = $3)
		  AND posting_date < $4::date
	`, customerID, actor.BranchIDs, branchID, from).Scan(&openingStr)

	opening := mustDec(openingStr)
	running := opening
	totalDebit := decimal.Zero
	totalCredit := decimal.Zero

	rows, err := s.pool.Query(ctx, `
		SELECT o.posting_date::text, o.source_type, o.source_id, o.amount::text,
		       COALESCE(si.doc_number, cr.doc_number, cn.doc_number, off.doc_number, o.source_id)
		FROM open_item_entry o
		LEFT JOIN sales_invoice si ON o.source_type IN ('sales_invoice','sales_invoice_cancel') AND si.id = o.source_id
		LEFT JOIN customer_receipt cr ON o.source_type IN ('customer_receipt','customer_receipt_cancel') AND cr.id = o.source_id
		LEFT JOIN credit_note cn ON o.source_type IN ('credit_note','credit_note_cancel','credit_note_refund') AND cn.id = o.source_id
		LEFT JOIN ar_ap_offset off ON o.source_type IN ('ar_ap_offset','ar_ap_offset_cancel') AND off.id = o.source_id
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
			Date:           dt,
			SourceType:     st,
			SourceID:       si,
			DocNumber:      docNum,
			Debit:          moneyStr(debit),
			Credit:         moneyStr(credit),
			RunningBalance: moneyStr(running),
		})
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
	}, rows.Err()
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
	if err := requireAnyPerm(actor, [][2]string{{"financial_reports", "view"}, {"sales_orders", "view"}}); err != nil {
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
	if branchID != "" {
		if err := requireBranch(actor, branchID); err != nil {
			return nil, err
		}
	}
	var keyExpr, labelExpr, joinSQL string
	switch groupBy {
	case "", "customer":
		keyExpr = "si.customer_id"
		labelExpr = "COALESCE(p.name, si.customer_id)"
		joinSQL = "LEFT JOIN party p ON p.id = si.customer_id"
	case "item":
		keyExpr = "l.item_id"
		labelExpr = "COALESCE(i.name, l.item_id)"
		joinSQL = "LEFT JOIN item i ON i.id = l.item_id"
	case "salesperson":
		keyExpr = "COALESCE(si.salesperson_id, 'unassigned')"
		labelExpr = "COALESCE(u.name, 'Tidak ditetapkan')"
		joinSQL = "LEFT JOIN app_user u ON u.id = si.salesperson_id"
	case "branch":
		keyExpr = "si.branch_id"
		labelExpr = "COALESCE(b.name, si.branch_id)"
		joinSQL = "LEFT JOIN branch b ON b.id = si.branch_id"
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
		GROUP BY 1, 2
		ORDER BY 3 DESC
	`, keyExpr, labelExpr, joinSQL)

	rows, err := s.pool.Query(ctx, q, actor.BranchIDs, branchID, from, to)
	if err != nil {
		return nil, shared.Internal("Gagal membaca laporan penjualan.", err)
	}
	defer rows.Close()

	// Aggregate posted credit/debit notes (returns & price adjustments) by the same groupKey.
	var cnKeyExpr string
	switch groupBy {
	case "", "customer":
		cnKeyExpr = "cn.customer_id"
	case "item":
		cnKeyExpr = "COALESCE(cnl.item_id, '')"
	case "salesperson":
		cnKeyExpr = "COALESCE(si.salesperson_id, 'unassigned')"
	case "branch":
		cnKeyExpr = "cn.branch_id"
	}
	returnsByKey := map[string]decimal.Decimal{}
	cnRows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s AS grp_key,
		       COALESCE(sum(CASE WHEN cn.direction = 'credit' THEN cnl.line_subtotal ELSE -cnl.line_subtotal END), 0)::text
		FROM credit_note_line cnl
		JOIN credit_note cn ON cn.id = cnl.credit_note_id
		LEFT JOIN sales_invoice si ON si.id = cn.sales_invoice_id
		WHERE cn.status = 'posted'
		  AND cn.branch_id = ANY($1)
		  AND ($2 = '' OR cn.branch_id = $2)
		  AND cn.posting_date BETWEEN $3::date AND $4::date
		GROUP BY 1
	`, cnKeyExpr), actor.BranchIDs, branchID, from, to)
	if err == nil {
		for cnRows.Next() {
			var k, v string
			if err := cnRows.Scan(&k, &v); err == nil {
				returnsByKey[k] = mustDec(v)
			}
		}
		cnRows.Close()
	}

	// Aggregate posted sales returns COGS reversal by the same groupKey.
	var srKeyExpr string
	switch groupBy {
	case "", "customer":
		srKeyExpr = "sr.customer_id"
	case "item":
		srKeyExpr = "srl.item_id"
	case "salesperson":
		srKeyExpr = "COALESCE(si.salesperson_id, 'unassigned')"
	case "branch":
		srKeyExpr = "sr.branch_id"
	}
	cogsReturnByKey := map[string]decimal.Decimal{}
	srRows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s AS grp_key, COALESCE(sum(srl.total_cost_in), 0)::text
		FROM sales_return_line srl
		JOIN sales_return sr ON sr.id = srl.sales_return_id
		LEFT JOIN sales_invoice si ON si.id = sr.sales_invoice_id
		WHERE sr.status = 'posted'
		  AND sr.branch_id = ANY($1)
		  AND ($2 = '' OR sr.branch_id = $2)
		  AND sr.posting_date BETWEEN $3::date AND $4::date
		GROUP BY 1
	`, srKeyExpr), actor.BranchIDs, branchID, from, to)
	if err == nil {
		for srRows.Next() {
			var k, v string
			if err := srRows.Scan(&k, &v); err == nil {
				cogsReturnByKey[k] = mustDec(v)
			}
		}
		srRows.Close()
	}

	showCost := canSeeCost(actor)
	out := []SalesReportRow{}
	for rows.Next() {
		var key, label, grossStr, cogsStr string
		if err := rows.Scan(&key, &label, &grossStr, &cogsStr); err != nil {
			return nil, shared.Internal("Gagal memindai laporan penjualan.", err)
		}
		gross := mustDec(grossStr)
		returns := returnsByKey[key]
		net := gross.Sub(returns)
		r := SalesReportRow{
			Key:        key,
			Label:      label,
			GrossSales: moneyStr(gross),
			Returns:    moneyStr(returns),
			NetSales:   moneyStr(net),
		}
		if showCost {
			cogs := mustDec(cogsStr).Sub(cogsReturnByKey[key])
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
	return out, rows.Err()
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

	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM approval_request
		WHERE status = 'menunggu' AND branch_id = ANY($1) AND ($2 = '' OR branch_id = $2)
	`, actor.BranchIDs, branchID).Scan(&q.PendingApprovals)

	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM sales_order
		WHERE status = 'posted' AND is_short_closed = false
		  AND branch_id = ANY($1) AND ($2 = '' OR branch_id = $2)
	`, actor.BranchIDs, branchID).Scan(&q.OpenSalesOrders)

	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM delivery_note
		WHERE posting_date = $3::date AND status <> 'cancelled'
		  AND branch_id = ANY($1) AND ($2 = '' OR branch_id = $2)
	`, actor.BranchIDs, branchID, today).Scan(&q.DeliveriesToday)

	_ = s.pool.QueryRow(ctx, `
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
	`, actor.BranchIDs, branchID, today).Scan(&q.UnpaidInvoices, &q.OverdueInvoices, &q.OverdueAmount)

	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM batch WHERE quality_status = 'ditahan'
	`).Scan(&q.HeldBatches)

	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM sales_return
		WHERE status = 'draft' AND branch_id = ANY($1) AND ($2 = '' OR branch_id = $2)
	`, actor.BranchIDs, branchID).Scan(&q.PendingSalesReturn)

	return q, nil
}
