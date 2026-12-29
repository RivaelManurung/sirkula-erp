package accounting

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// ReportColumn defines a single column in the shared report engine contract (RPT-12).
type ReportColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Align string `json:"align,omitempty"` // left, right, center
	Type  string `json:"type,omitempty"`  // text, money, date, number
}

// ReportMeta holds metadata about a generated report (RPT-12).
type ReportMeta struct {
	Title       string            `json:"title"`
	Subtitle    string            `json:"subtitle,omitempty"`
	CompanyName string            `json:"companyName"`
	GeneratedAt string            `json:"generatedAt"`
	Filters     map[string]string `json:"filters,omitempty"`
	Balanced    *bool             `json:"balanced,omitempty"`
	TotalDebit  string            `json:"totalDebit,omitempty"`
	TotalCredit string            `json:"totalCredit,omitempty"`
}

// ReportResponse is the canonical structured report response (RPT-12).
type ReportResponse struct {
	Meta    ReportMeta       `json:"meta"`
	Columns []ReportColumn   `json:"columns"`
	Rows    []map[string]any `json:"rows"`
	Totals  map[string]any   `json:"totals,omitempty"`
}

// GeneralLedgerFilter filters General Ledger queries (RPT-09).
type GeneralLedgerFilter struct {
	AccountID string
	PartyID   string
	BranchID  string
	FromDate  string
	ToDate    string
	PeriodID  string
}

// TrialBalanceFilter filters Trial Balance queries (FIN-03).
type TrialBalanceFilter struct {
	AsOfDate string
	BranchID string
}

func (s *Service) getCompanyName(ctx context.Context) string {
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(legal_name,''), name) FROM company LIMIT 1`).Scan(&name); err == nil && strings.TrimSpace(name) != "" {
		return name
	}
	return "Sirkula ERP"
}

func (s *Service) allowedBranchesForFilter(actor *auth.Actor, branchID string) ([]string, error) {
	branchID = strings.TrimSpace(branchID)
	if branchID != "" {
		if !actor.HasBranch(branchID) {
			return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		return []string{branchID}, nil
	}
	return actor.BranchIDs, nil
}

// GetGeneralLedger builds the Buku Besar report with opening balance and running balance (RPT-09).
func (s *Service) GetGeneralLedger(ctx context.Context, actor *auth.Actor, f GeneralLedgerFilter) (*ReportResponse, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view"}, f.BranchID); err != nil {
		return nil, err
	}
	branches, err := s.allowedBranchesForFilter(actor, f.BranchID)
	if err != nil {
		return nil, err
	}

	fromDate := strings.TrimSpace(f.FromDate)
	toDate := strings.TrimSpace(f.ToDate)
	if f.PeriodID != "" && (fromDate == "" || toDate == "") {
		var pStart, pEnd string
		if err := s.pool.QueryRow(ctx, `SELECT start_date::text, end_date::text FROM accounting_period WHERE id = $1`, f.PeriodID).Scan(&pStart, &pEnd); err == nil {
			if fromDate == "" {
				fromDate = pStart
			}
			if toDate == "" {
				toDate = pEnd
			}
		}
	}

	// Calculate opening balance per (account_id) before fromDate.
	openingByAcc := make(map[string]decimal.Decimal)
	if fromDate != "" {
		obWhere := `WHERE jl.branch_id = ANY($1) AND je.posting_date < $2::date`
		obArgs := []any{branches, fromDate}
		obIdx := 3
		if f.AccountID != "" {
			obWhere += fmt.Sprintf(" AND jl.account_id = $%d", obIdx)
			obArgs = append(obArgs, f.AccountID)
			obIdx++
		}
		if f.PartyID != "" {
			obWhere += fmt.Sprintf(" AND jl.party_id = $%d", obIdx)
			obArgs = append(obArgs, f.PartyID)
			obIdx++
		}
		obRows, err := s.pool.Query(ctx, fmt.Sprintf(`
			SELECT jl.account_id, COALESCE(sum(jl.debit - jl.credit), 0)::text
			FROM journal_line jl
			JOIN journal_entry je ON je.id = jl.entry_id
			%s
			GROUP BY jl.account_id
		`, obWhere), obArgs...)
		if err != nil {
			return nil, shared.Internal("Gagal menghitung saldo awal buku besar.", err)
		}
		for obRows.Next() {
			var accID, balStr string
			if err := obRows.Scan(&accID, &balStr); err != nil {
				obRows.Close()
				return nil, shared.Internal("Gagal memindai saldo awal buku besar.", err)
			}
			bal, err := shared.ParseMoney(balStr)
			if err != nil {
				obRows.Close()
				return nil, err
			}
			openingByAcc[accID] = bal
		}
		obRows.Close()
		if err := obRows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca saldo awal buku besar.", err)
		}
	}

	where := `WHERE jl.branch_id = ANY($1)`
	args := []any{branches}
	idx := 2
	if f.AccountID != "" {
		where += fmt.Sprintf(" AND jl.account_id = $%d", idx)
		args = append(args, f.AccountID)
		idx++
	}
	if f.PartyID != "" {
		where += fmt.Sprintf(" AND jl.party_id = $%d", idx)
		args = append(args, f.PartyID)
		idx++
	}
	if fromDate != "" {
		where += fmt.Sprintf(" AND je.posting_date >= $%d::date", idx)
		args = append(args, fromDate)
		idx++
	}
	if toDate != "" {
		where += fmt.Sprintf(" AND je.posting_date <= $%d::date", idx)
		args = append(args, toDate)
		idx++
	}

	rowsDB, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT je.posting_date::text, je.number, je.source_type,
		       jl.account_id, a.code, a.name,
		       b.code, COALESCE(p.name, ''), COALESCE(jl.memo, je.memo, ''),
		       jl.debit::text, jl.credit::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		JOIN branch b ON b.id = jl.branch_id
		LEFT JOIN party p ON p.id = jl.party_id
		%s
		ORDER BY a.code ASC, je.posting_date ASC, je.created_at ASC, jl.line_no ASC
	`, where), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca mutasi buku besar.", err)
	}
	defer rowsDB.Close()

	reportRows := []map[string]any{}
	runningByAcc := make(map[string]decimal.Decimal)
	seenAcc := make(map[string]bool)
	totalDebit := decimal.Zero
	totalCredit := decimal.Zero

	for rowsDB.Next() {
		var postDate, jeNumber, sourceType, accID, accCode, accName, branchCode, partyName, memo, debitStr, creditStr string
		if err := rowsDB.Scan(&postDate, &jeNumber, &sourceType, &accID, &accCode, &accName, &branchCode, &partyName, &memo, &debitStr, &creditStr); err != nil {
			return nil, shared.Internal("Gagal memindai mutasi buku besar.", err)
		}
		if !seenAcc[accID] {
			seenAcc[accID] = true
			ob := openingByAcc[accID]
			runningByAcc[accID] = ob
			if fromDate != "" {
				reportRows = append(reportRows, map[string]any{
					"postingDate": fromDate,
					"number":      "",
					"sourceType":  "opening",
					"accountCode": accCode,
					"accountName": accName,
					"branchCode":  "",
					"partyName":   "",
					"memo":        "Saldo awal periode",
					"debit":       "0.00",
					"credit":      "0.00",
					"balance":     shared.FormatMoney(ob),
				})
			}
		}
		debit, err := shared.ParseMoney(debitStr)
		if err != nil {
			return nil, err
		}
		credit, err := shared.ParseMoney(creditStr)
		if err != nil {
			return nil, err
		}
		totalDebit = totalDebit.Add(debit)
		totalCredit = totalCredit.Add(credit)
		running := runningByAcc[accID].Add(debit).Sub(credit)
		runningByAcc[accID] = running

		reportRows = append(reportRows, map[string]any{
			"postingDate": postDate,
			"number":      jeNumber,
			"sourceType":  sourceType,
			"accountCode": accCode,
			"accountName": accName,
			"branchCode":  branchCode,
			"partyName":   partyName,
			"memo":        memo,
			"debit":       shared.FormatMoney(debit),
			"credit":      shared.FormatMoney(credit),
			"balance":     shared.FormatMoney(running),
		})
	}
	if err := rowsDB.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca hasil buku besar.", err)
	}

	// If an account was requested and had opening balance but no mutations in range, include the opening row.
	if f.AccountID != "" && !seenAcc[f.AccountID] && fromDate != "" {
		if ob, ok := openingByAcc[f.AccountID]; ok && !ob.IsZero() {
			var accCode, accName string
			if err := s.pool.QueryRow(ctx, `SELECT code, name FROM account WHERE id = $1`, f.AccountID).Scan(&accCode, &accName); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.Internal("Gagal membaca informasi akun.", err)
			}
			reportRows = append(reportRows, map[string]any{
				"postingDate": fromDate,
				"number":      "",
				"sourceType":  "opening",
				"accountCode": accCode,
				"accountName": accName,
				"branchCode":  "",
				"partyName":   "",
				"memo":        "Saldo awal periode",
				"debit":       "0.00",
				"credit":      "0.00",
				"balance":     shared.FormatMoney(ob),
			})
		}
	}

	subtitle := "Semua periode"
	if fromDate != "" && toDate != "" {
		subtitle = fmt.Sprintf("Periode %s s.d. %s", fromDate, toDate)
	} else if fromDate != "" {
		subtitle = fmt.Sprintf("Sejak %s", fromDate)
	} else if toDate != "" {
		subtitle = fmt.Sprintf("Sampai %s", toDate)
	}

	return &ReportResponse{
		Meta: ReportMeta{
			Title:       "Buku Besar (General Ledger)",
			Subtitle:    subtitle,
			CompanyName: s.getCompanyName(ctx),
			GeneratedAt: time.Now().UTC().Format(time.RFC3339),
			Filters: map[string]string{
				"accountId": f.AccountID,
				"partyId":   f.PartyID,
				"branchId":  f.BranchID,
				"fromDate":  fromDate,
				"toDate":    toDate,
			},
			TotalDebit:  shared.FormatMoney(totalDebit),
			TotalCredit: shared.FormatMoney(totalCredit),
		},
		Columns: []ReportColumn{
			{Key: "postingDate", Label: "Tanggal", Type: "date"},
			{Key: "number", Label: "No. Jurnal", Type: "text"},
			{Key: "accountCode", Label: "Kode Akun", Type: "text"},
			{Key: "accountName", Label: "Nama Akun", Type: "text"},
			{Key: "branchCode", Label: "Cabang", Type: "text"},
			{Key: "partyName", Label: "Pihak", Type: "text"},
			{Key: "memo", Label: "Keterangan", Type: "text"},
			{Key: "debit", Label: "Debit", Align: "right", Type: "money"},
			{Key: "credit", Label: "Kredit", Align: "right", Type: "money"},
			{Key: "balance", Label: "Saldo", Align: "right", Type: "money"},
		},
		Rows: reportRows,
		Totals: map[string]any{
			"debit":  shared.FormatMoney(totalDebit),
			"credit": shared.FormatMoney(totalCredit),
		},
	}, nil
}

// ExportGeneralLedgerCSV exports the General Ledger report as formula-safe CSV.
func (s *Service) ExportGeneralLedgerCSV(ctx context.Context, actor *auth.Actor, f GeneralLedgerFilter) ([]byte, error) {
	rep, err := s.GetGeneralLedger(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	return reportToCSV(rep)
}

// PrintGeneralLedgerHTML renders an HTML-escaped A4 print view of the General Ledger report.
func (s *Service) PrintGeneralLedgerHTML(ctx context.Context, actor *auth.Actor, f GeneralLedgerFilter) ([]byte, error) {
	rep, err := s.GetGeneralLedger(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	return reportToPrintHTML(rep), nil
}

// GetTrialBalance builds the Neraca Saldo report as of a given date (FIN-03).
func (s *Service) GetTrialBalance(ctx context.Context, actor *auth.Actor, f TrialBalanceFilter) (*ReportResponse, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view"}, f.BranchID); err != nil {
		return nil, err
	}
	branches, err := s.allowedBranchesForFilter(actor, f.BranchID)
	if err != nil {
		return nil, err
	}
	asOfDate := strings.TrimSpace(f.AsOfDate)
	if asOfDate == "" {
		asOfDate = shared.TodayDate(shared.DefaultTimezone)
	}

	rowsDB, err := s.pool.Query(ctx, `
		SELECT a.id, a.code, a.name, a.root_type, a.account_type,
		       COALESCE(sum(jl.debit), 0)::text,
		       COALESCE(sum(jl.credit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		WHERE jl.branch_id = ANY($1)
		  AND je.posting_date <= $2::date
		GROUP BY a.id, a.code, a.name, a.root_type, a.account_type
		ORDER BY a.code ASC
	`, branches, asOfDate)
	if err != nil {
		return nil, shared.Internal("Gagal membaca neraca saldo.", err)
	}
	defer rowsDB.Close()

	reportRows := []map[string]any{}
	totalDebit := decimal.Zero
	totalCredit := decimal.Zero

	for rowsDB.Next() {
		var accID, accCode, accName, rootType, accType, debitStr, creditStr string
		if err := rowsDB.Scan(&accID, &accCode, &accName, &rootType, &accType, &debitStr, &creditStr); err != nil {
			return nil, shared.Internal("Gagal memindai neraca saldo.", err)
		}
		d, err := shared.ParseMoney(debitStr)
		if err != nil {
			return nil, err
		}
		c, err := shared.ParseMoney(creditStr)
		if err != nil {
			return nil, err
		}
		net := d.Sub(c)
		balDebit := decimal.Zero
		balCredit := decimal.Zero
		if net.IsPositive() {
			balDebit = net
		} else if net.IsNegative() {
			balCredit = net.Abs()
		}
		totalDebit = totalDebit.Add(balDebit)
		totalCredit = totalCredit.Add(balCredit)

		reportRows = append(reportRows, map[string]any{
			"accountId":   accID,
			"accountCode": accCode,
			"accountName": accName,
			"rootType":    rootType,
			"accountType": accType,
			"debit":       shared.FormatMoney(balDebit),
			"credit":      shared.FormatMoney(balCredit),
		})
	}
	if err := rowsDB.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca hasil neraca saldo.", err)
	}

	balanced := totalDebit.Equal(totalCredit)
	return &ReportResponse{
		Meta: ReportMeta{
			Title:       "Neraca Saldo (Trial Balance)",
			Subtitle:    fmt.Sprintf("Per tanggal %s", asOfDate),
			CompanyName: s.getCompanyName(ctx),
			GeneratedAt: time.Now().UTC().Format(time.RFC3339),
			Filters: map[string]string{
				"asOfDate": asOfDate,
				"branchId": f.BranchID,
			},
			Balanced:    &balanced,
			TotalDebit:  shared.FormatMoney(totalDebit),
			TotalCredit: shared.FormatMoney(totalCredit),
		},
		Columns: []ReportColumn{
			{Key: "accountCode", Label: "Kode Akun", Type: "text"},
			{Key: "accountName", Label: "Nama Akun", Type: "text"},
			{Key: "rootType", Label: "Kelompok", Type: "text"},
			{Key: "debit", Label: "Debit", Align: "right", Type: "money"},
			{Key: "credit", Label: "Kredit", Align: "right", Type: "money"},
		},
		Rows: reportRows,
		Totals: map[string]any{
			"debit":    shared.FormatMoney(totalDebit),
			"credit":   shared.FormatMoney(totalCredit),
			"balanced": balanced,
		},
	}, nil
}

// ExportTrialBalanceCSV exports the Trial Balance report as formula-safe CSV.
func (s *Service) ExportTrialBalanceCSV(ctx context.Context, actor *auth.Actor, f TrialBalanceFilter) ([]byte, error) {
	rep, err := s.GetTrialBalance(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	return reportToCSV(rep)
}

// PrintTrialBalanceHTML renders an HTML-escaped A4 print view of the Trial Balance report.
func (s *Service) PrintTrialBalanceHTML(ctx context.Context, actor *auth.Actor, f TrialBalanceFilter) ([]byte, error) {
	rep, err := s.GetTrialBalance(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	return reportToPrintHTML(rep), nil
}

func reportToCSV(rep *ReportResponse) ([]byte, error) {
	headers := make([]string, len(rep.Columns))
	for i, col := range rep.Columns {
		headers[i] = col.Label
	}
	rows := make([][]string, 0, len(rep.Rows))
	for _, r := range rep.Rows {
		row := make([]string, len(rep.Columns))
		for i, col := range rep.Columns {
			if v, ok := r[col.Key]; ok && v != nil {
				row[i] = fmt.Sprintf("%v", v)
			}
		}
		rows = append(rows, row)
	}
	return shared.BuildSafeCSV(headers, rows)
}

func reportToPrintHTML(rep *ReportResponse) []byte {
	var buf bytes.Buffer
	buf.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>`)
	buf.WriteString(html.EscapeString(rep.Meta.Title))
	buf.WriteString(`</title><style>
@page { size: A4; margin: 16mm; }
body { font-family: Inter, -apple-system, BlinkMacSystemFont, sans-serif; color: #111827; font-size: 11px; margin: 0; }
.header { border-bottom: 1.5px solid #111827; padding-bottom: 8px; margin-bottom: 12px; }
.company { font-size: 14px; font-weight: 700; }
.title { font-size: 16px; font-weight: 600; margin-top: 2px; }
.subtitle { font-size: 11px; color: #4b5563; margin-top: 2px; }
table { width: 100%; border-collapse: collapse; margin-top: 8px; }
th, td { border-bottom: 1px solid #e5e7eb; padding: 5px 6px; vertical-align: top; }
th { background: #f9fafb; font-weight: 600; text-align: left; }
.right { text-align: right; font-variant-numeric: tabular-nums; }
.totals td { border-top: 1.5px solid #111827; font-weight: 700; }
</style></head><body><div class="header">`)
	buf.WriteString(`<div class="company">` + html.EscapeString(rep.Meta.CompanyName) + `</div>`)
	buf.WriteString(`<div class="title">` + html.EscapeString(rep.Meta.Title) + `</div>`)
	if rep.Meta.Subtitle != "" {
		buf.WriteString(`<div class="subtitle">` + html.EscapeString(rep.Meta.Subtitle) + `</div>`)
	}
	buf.WriteString(`</div><table><thead><tr>`)
	for _, col := range rep.Columns {
		cls := ""
		if col.Align == "right" {
			cls = ` class="right"`
		}
		buf.WriteString(`<th` + cls + `>` + html.EscapeString(col.Label) + `</th>`)
	}
	buf.WriteString(`</tr></thead><tbody>`)
	for _, r := range rep.Rows {
		buf.WriteString(`<tr>`)
		for _, col := range rep.Columns {
			cls := ""
			if col.Align == "right" {
				cls = ` class="right"`
			}
			val := ""
			if v, ok := r[col.Key]; ok && v != nil {
				val = fmt.Sprintf("%v", v)
			}
			buf.WriteString(`<td` + cls + `>` + html.EscapeString(val) + `</td>`)
		}
		buf.WriteString(`</tr>`)
	}
	if len(rep.Totals) > 0 {
		buf.WriteString(`<tr class="totals">`)
		for i, col := range rep.Columns {
			cls := ""
			if col.Align == "right" {
				cls = ` class="right"`
			}
			val := ""
			if i == 0 {
				val = "Total"
			}
			if tv, ok := rep.Totals[col.Key]; ok && tv != nil {
				val = fmt.Sprintf("%v", tv)
			}
			buf.WriteString(`<td` + cls + `>` + html.EscapeString(val) + `</td>`)
		}
		buf.WriteString(`</tr>`)
	}
	buf.WriteString(`</tbody></table></body></html>`)
	return buf.Bytes()
}
