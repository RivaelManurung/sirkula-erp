package treasury

import (
	"context"
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// CashProjectionRow adalah satu arus kas yang diperkirakan.
type CashProjectionRow struct {
	Date           string `json:"date"`
	Type           string `json:"type"` // receivable | payable | cheque_in | cheque_out
	PartyName      string `json:"partyName"`
	DocumentNumber string `json:"documentNumber"`
	DueDate        string `json:"dueDate"`
	Inflow         string `json:"inflow"`
	Outflow        string `json:"outflow"`
	Balance        string `json:"balance"`
}

// CashProjection adalah hasil FIN-21.
type CashProjection struct {
	AsOf         string              `json:"asOf"`
	HorizonDays  int                 `json:"horizonDays"`
	OpeningCash  string              `json:"openingCash"`
	TotalInflow  string              `json:"totalInflow"`
	TotalOutflow string              `json:"totalOutflow"`
	ClosingCash  string              `json:"closingCash"`
	Rows         []CashProjectionRow `json:"rows"`
}

type flow struct {
	date, due, kind, partyID, party, number string
	amount                                  decimal.Decimal
}

// CashProjectionReport: saldo kas/bank saat ini + piutang/utang terbuka menurut jatuh tempo +
// giro menunggu cair. Nilai giro dikurangkan dari tagihan pihak yang sama agar tidak dobel.
// Yang sudah lewat jatuh tempo ditaruh pada tanggal acuan.
func (s *Service) CashProjectionReport(ctx context.Context, actor *auth.Actor, branchID, asOf string, horizon int) (*CashProjection, error) {
	if err := auth.AuthorizeAny(actor, []string{"financial_reports:view", "invoices_payments:view", "accounting:view"}, branchID); err != nil {
		return nil, err
	}
	if asOf == "" {
		asOf = shared.TodayDate(shared.DefaultTimezone)
	}
	start, err := time.Parse("2006-01-02", asOf)
	if err != nil {
		return nil, shared.BadRequest("Tanggal acuan tidak valid.")
	}
	if horizon <= 0 {
		horizon = 90
	}
	if horizon > 730 {
		return nil, shared.BadRequest("Horizon maksimal 730 hari.")
	}
	end := start.AddDate(0, 0, horizon).Format("2006-01-02")
	branches := actor.BranchIDs
	if branchID != "" {
		branches = []string{branchID}
	}

	var opening string
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(jl.debit - jl.credit), 0)::text
		FROM journal_line jl JOIN journal_entry je ON je.id = jl.entry_id JOIN account a ON a.id = jl.account_id
		WHERE a.account_type IN ('cash', 'bank') AND jl.branch_id = ANY($1) AND je.posting_date <= $2::date
	`, branches, asOf).Scan(&opening); err != nil {
		return nil, shared.Internal("Gagal membaca saldo kas.", err)
	}

	read := func(sql string) ([]flow, error) {
		rows, err := s.pool.Query(ctx, sql, branches, asOf)
		if err != nil {
			return nil, shared.Internal("Gagal membaca proyeksi kas.", err)
		}
		defer rows.Close()
		out := []flow{}
		for rows.Next() {
			var f flow
			var amount string
			if err := rows.Scan(&f.kind, &f.partyID, &f.party, &f.number, &f.due, &amount); err != nil {
				return nil, shared.Internal("Gagal membaca proyeksi kas.", err)
			}
			f.amount = dec(amount)
			out = append(out, f)
		}
		if err := rows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca proyeksi kas.", err)
		}
		return out, nil
	}
	items, err := read(`
		SELECT o.kind, o.party_id, p.name, COALESCE(max(si.doc_number), max(vb.number), ''),
		       COALESCE(min(o.due_date), min(o.posting_date))::text, sum(o.amount)::text
		FROM open_item_entry o
		JOIN party p ON p.id = o.party_id
		LEFT JOIN sales_invoice si ON o.target_type = 'sales_invoice' AND si.id = o.target_id
		LEFT JOIN vendor_bill vb ON o.target_type = 'vendor_bill' AND vb.id = o.target_id
		WHERE o.kind IN ('receivable', 'payable') AND o.branch_id = ANY($1) AND o.posting_date <= $2::date
		GROUP BY o.kind, o.party_id, p.name, o.target_type, o.target_id
		HAVING sum(o.amount) > 0
		ORDER BY 5, 4`)
	if err != nil {
		return nil, err
	}
	cheques, err := read(`
		SELECT CASE WHEN c.direction = 'incoming' THEN 'cheque_in' ELSE 'cheque_out' END,
		       c.party_id, p.name, c.number, c.due_date::text, c.amount::text
		FROM post_dated_cheque c JOIN party p ON p.id = c.party_id
		WHERE c.status IN ('received', 'deposited') AND c.branch_id = ANY($1)
		  AND $2::date IS NOT NULL
		ORDER BY c.due_date, c.number`)
	if err != nil {
		return nil, err
	}
	for _, c := range cheques {
		left := c.amount
		against := "receivable"
		if c.kind == "cheque_out" {
			against = "payable"
		}
		for i := range items {
			if items[i].kind == against && items[i].partyID == c.partyID && left.IsPositive() {
				used := decimal.Min(left, items[i].amount)
				items[i].amount = items[i].amount.Sub(used)
				left = left.Sub(used)
			}
		}
	}

	flows := []flow{}
	for _, f := range append(items, cheques...) {
		f.date = f.due
		if f.date < asOf {
			f.date = asOf
		}
		if f.amount.IsPositive() && f.date <= end {
			flows = append(flows, f)
		}
	}
	sort.SliceStable(flows, func(i, j int) bool { return flows[i].date < flows[j].date })

	balance, in, out := dec(opening), decimal.Zero, decimal.Zero
	res := &CashProjection{AsOf: asOf, HorizonDays: horizon, OpeningCash: shared.FormatMoney(balance), Rows: []CashProjectionRow{}}
	for _, f := range flows {
		inflow, outflow := decimal.Zero, decimal.Zero
		if f.kind == "receivable" || f.kind == "cheque_in" {
			inflow = f.amount
		} else {
			outflow = f.amount
		}
		in, out = in.Add(inflow), out.Add(outflow)
		balance = balance.Add(inflow).Sub(outflow)
		res.Rows = append(res.Rows, CashProjectionRow{
			Date: f.date, Type: f.kind, PartyName: f.party, DocumentNumber: f.number, DueDate: f.due,
			Inflow: shared.FormatMoney(inflow), Outflow: shared.FormatMoney(outflow), Balance: shared.FormatMoney(balance),
		})
	}
	res.TotalInflow, res.TotalOutflow, res.ClosingCash = shared.FormatMoney(in), shared.FormatMoney(out), shared.FormatMoney(balance)
	return res, nil
}
