package purchasing

import (
	"context"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// AgingRow is one supplier row in the AP aging report (FIN-07).
type AgingRow struct {
	VendorID   string          `json:"vendorId"`
	VendorName string          `json:"vendorName"`
	Current    string          `json:"current"`
	Days1To30  string          `json:"days1To30"`
	Days31To60 string          `json:"days31To60"`
	Days61To90 string          `json:"days61To90"`
	Over90     string          `json:"over90"`
	Total      string          `json:"total"`
	Bills      []AgingBillLine `json:"bills,omitempty"`
}

type AgingBillLine struct {
	BillID       string `json:"billId"`
	Number       string `json:"number"`
	VendorBillNo string `json:"vendorBillNo"`
	DueDate      string `json:"dueDate"`
	Outstanding  string `json:"outstanding"`
	DaysOverdue  int    `json:"daysOverdue"`
	Bucket       string `json:"bucket"`
}

// APAgingReport lists outstanding payables grouped by supplier and overdue bucket as of a date (FIN-07).
func (s *Service) APAgingReport(ctx context.Context, actor *auth.Actor, asOf, branchID string) ([]AgingRow, error) {
	if err := auth.Authorize(actor, "financial_reports:view", ""); err != nil {
		return nil, err
	}
	if asOf == "" {
		asOf = shared.TodayDate(shared.DefaultTimezone)
	}
	if !validDate(asOf) {
		return nil, shared.BadRequest("Tanggal laporan tidak valid.")
	}
	if branchID != "" && !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT b.id, COALESCE(b.number, ''), b.vendor_bill_no, COALESCE(b.due_date::text, b.posting_date::text), b.vendor_id,
			COALESCE(p.name, ''), b.branch_id,
			COALESCE((SELECT sum(o.amount) FROM open_item_entry o
				WHERE o.kind = 'payable' AND o.target_type = 'vendor_bill' AND o.target_id = b.id
				  AND o.posting_date <= $2::date), 0)::text
		FROM vendor_bill b LEFT JOIN party p ON p.id = b.vendor_id
		WHERE b.status = 'posted' AND b.posting_date <= $2::date AND ($1 = '' OR b.branch_id = $1)
		ORDER BY b.vendor_id, b.due_date, b.id`, branchID, asOf)
	if err != nil {
		return nil, shared.Internal("Gagal membaca laporan aging utang.", err)
	}
	defer rows.Close()
	asOfT, _ := time.Parse("2006-01-02", asOf)
	byVendor := map[string]*AgingRow{}
	order := []string{}
	for rows.Next() {
		var billID, number, vendorNo, dueDate, vendorID, vendorName, billBranch, outStr string
		if err := rows.Scan(&billID, &number, &vendorNo, &dueDate, &vendorID, &vendorName, &billBranch, &outStr); err != nil {
			return nil, shared.Internal("Gagal memindai laporan aging utang.", err)
		}
		if !actor.HasBranch(billBranch) {
			continue
		}
		out := mustDec(outStr)
		if !out.IsPositive() {
			continue
		}
		row, ok := byVendor[vendorID]
		if !ok {
			row = &AgingRow{VendorID: vendorID, VendorName: vendorName, Current: "0.00", Days1To30: "0.00", Days31To60: "0.00", Days61To90: "0.00", Over90: "0.00", Total: "0.00"}
			byVendor[vendorID] = row
			order = append(order, vendorID)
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
		*target = shared.FormatMoney(mustDec(*target).Add(out))
		row.Total = shared.FormatMoney(mustDec(row.Total).Add(out))
		row.Bills = append(row.Bills, AgingBillLine{BillID: billID, Number: number, VendorBillNo: vendorNo, DueDate: dueDate, Outstanding: shared.FormatMoney(out), DaysOverdue: days, Bucket: bucket})
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca laporan aging utang.", err)
	}
	out := make([]AgingRow, 0, len(order))
	for _, id := range order {
		out = append(out, *byVendor[id])
	}
	return out, nil
}

// PurchasingSummary is the purchasing report by supplier (RPT-03).
type PurchasingSummary struct {
	VendorID    string `json:"vendorId"`
	VendorName  string `json:"vendorName"`
	BillCount   int    `json:"billCount"`
	BillTotal   string `json:"billTotal"`
	TaxTotal    string `json:"taxTotal"`
	ReturnTotal string `json:"returnTotal"`
	PaidTotal   string `json:"paidTotal"`
}

func (s *Service) PurchasingReport(ctx context.Context, actor *auth.Actor, from, to, branchID string) ([]PurchasingSummary, error) {
	if err := auth.Authorize(actor, "financial_reports:view", ""); err != nil {
		return nil, err
	}
	if from == "" {
		from = time.Now().UTC().Format("2006-01") + "-01"
	}
	if to == "" {
		to = shared.TodayDate(shared.DefaultTimezone)
	}
	if !validDate(from) || !validDate(to) {
		return nil, shared.BadRequest("Tanggal laporan tidak valid.")
	}
	if branchID != "" && !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	rows, err := s.pool.Query(ctx, `
		WITH bills AS (
			SELECT vendor_id, branch_id, count(*) AS cnt, sum(grand_total) AS grand, sum(tax_total) AS tax, sum(amount_payable) AS payable
			FROM vendor_bill WHERE status = 'posted' AND posting_date BETWEEN $1::date AND $2::date GROUP BY vendor_id, branch_id
		), rets AS (
			SELECT vendor_id, branch_id, sum(net_amount + tax_amount) AS ret
			FROM purchase_return_line l JOIN purchase_return r ON r.id = l.return_id
			WHERE r.status = 'posted' AND r.posting_date BETWEEN $1::date AND $2::date GROUP BY vendor_id, branch_id
		), pays AS (
			SELECT p.vendor_id, p.branch_id, sum(a.amount) AS paid
			FROM payment_allocation a JOIN payment p ON p.id = a.payment_id
			WHERE p.status = 'posted' AND a.status = 'aktif' AND a.bill_id IS NOT NULL AND a.posting_date BETWEEN $1::date AND $2::date
			GROUP BY p.vendor_id, p.branch_id
		)
		SELECT COALESCE(b.vendor_id, r.vendor_id, p.vendor_id, ''), COALESCE(pa.name, ''),
			COALESCE(b.cnt, 0), COALESCE(b.grand, 0)::text, COALESCE(b.tax, 0)::text, COALESCE(r.ret, 0)::text, COALESCE(p.paid, 0)::text,
			COALESCE(b.branch_id, r.branch_id, p.branch_id, '')
		FROM bills b
		FULL OUTER JOIN rets r ON r.vendor_id = b.vendor_id AND r.branch_id = b.branch_id
		FULL OUTER JOIN pays p ON p.vendor_id = COALESCE(b.vendor_id, r.vendor_id) AND p.branch_id = COALESCE(b.branch_id, r.branch_id)
		LEFT JOIN party pa ON pa.id = COALESCE(b.vendor_id, r.vendor_id, p.vendor_id)
		WHERE ($3 = '' OR COALESCE(b.branch_id, r.branch_id, p.branch_id, '') = $3)
		ORDER BY 2`, from, to, branchID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca laporan pembelian.", err)
	}
	defer rows.Close()
	out := []PurchasingSummary{}
	for rows.Next() {
		var r PurchasingSummary
		var br string
		if err := rows.Scan(&r.VendorID, &r.VendorName, &r.BillCount, &r.BillTotal, &r.TaxTotal, &r.ReturnTotal, &r.PaidTotal, &br); err != nil {
			return nil, shared.Internal("Gagal memindai laporan pembelian.", err)
		}
		if !actor.HasBranch(br) {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RegisterRow is a line in the received-not-billed or ordered-not-received register (RPT-11).
type RegisterRow struct {
	DocID      string `json:"docId"`
	DocNumber  string `json:"docNumber"`
	DocDate    string `json:"docDate"`
	VendorID   string `json:"vendorId"`
	VendorName string `json:"vendorName"`
	ItemID     string `json:"itemId"`
	ItemName   string `json:"itemName"`
	UomName    string `json:"uomName"`
	Qty        string `json:"qty"`
	BaseQty    string `json:"baseQty"`
	Value      string `json:"value,omitempty"`
}

func (s *Service) ReceivedNotBilledRegister(ctx context.Context, actor *auth.Actor, branchID, vendorID string) ([]RegisterRow, error) {
	if err := auth.Authorize(actor, "financial_reports:view", ""); err != nil {
		return nil, err
	}
	if branchID != "" && !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT g.id, COALESCE(g.number, ''), g.posting_date::text, g.vendor_id, COALESCE(p.name, ''), l.item_id, COALESCE(i.name, ''),
			COALESCE(u.name, ''), (l.base_qty - l.qty_billed - l.qty_returned)::text, (l.base_qty - l.qty_billed - l.qty_returned)::text,
			round(l.line_value * (l.base_qty - l.qty_billed - l.qty_returned) / NULLIF(l.base_qty, 0), 2)::text, g.branch_id
		FROM goods_receipt_line l JOIN goods_receipt g ON g.id = l.receipt_id
		LEFT JOIN party p ON p.id = g.vendor_id LEFT JOIN item i ON i.id = l.item_id LEFT JOIN uom u ON u.id = l.uom_id
		WHERE g.status = 'posted' AND l.base_qty - l.qty_billed - l.qty_returned > 0
		  AND ($1 = '' OR g.branch_id = $1) AND ($2 = '' OR g.vendor_id = $2)
		ORDER BY g.posting_date, g.number, l.line_no`, branchID, vendorID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca register diterima belum ditagih.", err)
	}
	defer rows.Close()
	out := []RegisterRow{}
	for rows.Next() {
		var r RegisterRow
		var br string
		if err := rows.Scan(&r.DocID, &r.DocNumber, &r.DocDate, &r.VendorID, &r.VendorName, &r.ItemID, &r.ItemName, &r.UomName, &r.Qty, &r.BaseQty, &r.Value, &br); err != nil {
			return nil, shared.Internal("Gagal memindai register.", err)
		}
		if !actor.HasBranch(br) {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) OrderedNotReceivedRegister(ctx context.Context, actor *auth.Actor, branchID, vendorID string) ([]RegisterRow, error) {
	if err := auth.Authorize(actor, "financial_reports:view", ""); err != nil {
		return nil, err
	}
	if branchID != "" && !actor.HasBranchFor("purchase_orders:view", branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT po.id, COALESCE(po.number, ''), po.posting_date::text, po.vendor_id, COALESCE(p.name, ''), l.item_id, COALESCE(i.name, ''),
			COALESCE(u.name, ''), (l.qty - l.qty_received / NULLIF(l.conversion_factor, 0))::text, (l.qty * l.conversion_factor - l.qty_received)::text,
			round(l.line_net * (l.qty * l.conversion_factor - l.qty_received) / NULLIF(l.qty * l.conversion_factor, 0), 2)::text, po.branch_id
		FROM purchase_order_line l JOIN purchase_order po ON po.id = l.po_id
		LEFT JOIN party p ON p.id = po.vendor_id LEFT JOIN item i ON i.id = l.item_id LEFT JOIN uom u ON u.id = l.uom_id
		WHERE po.status = 'posted' AND po.short_closed = false AND l.qty * l.conversion_factor - l.qty_received > 0
		  AND ($1 = '' OR po.branch_id = $1) AND ($2 = '' OR po.vendor_id = $2)
		  AND po.branch_id = ANY($3::text[])
		ORDER BY po.posting_date, po.number, l.line_no`, branchID, vendorID, actor.AllowedBranchIDs("purchase_orders:view"))
	if err != nil {
		return nil, shared.Internal("Gagal membaca register dipesan belum diterima.", err)
	}
	defer rows.Close()
	out := []RegisterRow{}
	for rows.Next() {
		var r RegisterRow
		var br string
		if err := rows.Scan(&r.DocID, &r.DocNumber, &r.DocDate, &r.VendorID, &r.VendorName, &r.ItemID, &r.ItemName, &r.UomName, &r.Qty, &r.BaseQty, &r.Value, &br); err != nil {
			return nil, shared.Internal("Gagal memindai register.", err)
		}
		if actor.ShouldHideCostForBranch("purchase_orders:view", br) {
			r.Value = ""
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// OpenPOs lists posted purchase orders that are not fully received/closed (RPT-03).
func (s *Service) OpenPOs(ctx context.Context, actor *auth.Actor, branchID string) ([]PurchaseOrder, int, error) {
	return s.ListPurchaseOrders(ctx, actor, branchID, "", "posted", "", 200, 0)
}

func parseMoneyOrZero(s string) decimal.Decimal {
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil {
		return decimal.Zero
	}
	return d
}
