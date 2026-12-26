package f4ops

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// FinancialLine represents one account row in a financial statement.
type FinancialLine struct {
	AccountID   string `json:"accountId"`
	AccountCode string `json:"accountCode"`
	AccountName string `json:"accountName"`
	RootType    string `json:"rootType"`
	AccountType string `json:"accountType"`
	Amount      string `json:"amount"`
	CompareAmt  string `json:"compareAmount,omitempty"`
}

// BalanceSheetReport represents the Balance Sheet (Neraca) (FIN-11).
type BalanceSheetReport struct {
	Title                string          `json:"title"`
	AsOf                 string          `json:"asOf"`
	CompareAsOf          string          `json:"compareAsOf,omitempty"`
	BranchID             string          `json:"branchId,omitempty"`
	Assets               []FinancialLine `json:"assets"`
	Liabilities          []FinancialLine `json:"liabilities"`
	Equity               []FinancialLine `json:"equity"`
	TotalAssets          string          `json:"totalAssets"`
	TotalLiabilities     string          `json:"totalLiabilities"`
	TotalEquity          string          `json:"totalEquity"`
	CurrentYearNetIncome string          `json:"currentYearNetIncome"`
	TotalLiabAndEquity   string          `json:"totalLiabilitiesAndEquity"`
	Balanced             bool            `json:"balanced"`
	CompareTotalAssets   string          `json:"compareTotalAssets,omitempty"`
	CompareTotalLiab     string          `json:"compareTotalLiabilities,omitempty"`
	CompareTotalEquity   string          `json:"compareTotalEquity,omitempty"`
	GeneratedAt          time.Time       `json:"generatedAt"`
}

// IncomeStatementReport represents the Profit & Loss report (Laba Rugi) (FIN-11).
type IncomeStatementReport struct {
	Title              string          `json:"title"`
	From               string          `json:"from"`
	To                 string          `json:"to"`
	CompareFrom        string          `json:"compareFrom,omitempty"`
	CompareTo          string          `json:"compareTo,omitempty"`
	BranchID           string          `json:"branchId,omitempty"`
	Revenue            []FinancialLine `json:"revenue"`
	Expense            []FinancialLine `json:"expense"`
	TotalRevenue       string          `json:"totalRevenue"`
	TotalExpense       string          `json:"totalExpense"`
	NetIncome          string          `json:"netIncome"`
	CompareRevenue     string          `json:"compareTotalRevenue,omitempty"`
	CompareExpense     string          `json:"compareTotalExpense,omitempty"`
	CompareNetIncome   string          `json:"compareNetIncome,omitempty"`
	GeneratedAt        time.Time       `json:"generatedAt"`
}

// CashFlowLine represents one line in the Cash Flow statement (FIN-12).
type CashFlowLine struct {
	AccountID   string `json:"accountId"`
	AccountCode string `json:"accountCode"`
	AccountName string `json:"accountName"`
	Category    string `json:"category"`
	Amount      string `json:"amount"`
}

// CashFlowReport represents the Cash Flow Statement (Arus Kas) (FIN-12).
type CashFlowReport struct {
	Title            string         `json:"title"`
	From             string         `json:"from"`
	To               string         `json:"to"`
	BranchID         string         `json:"branchId,omitempty"`
	Operating        []CashFlowLine `json:"operating"`
	Investing        []CashFlowLine `json:"investing"`
	Financing        []CashFlowLine `json:"financing"`
	Unclassified     []CashFlowLine `json:"unclassified,omitempty"`
	TotalOperating   string         `json:"totalOperating"`
	TotalInvesting   string         `json:"totalInvesting"`
	TotalFinancing   string         `json:"totalFinancing"`
	OpeningCash      string         `json:"openingCash"`
	NetCashChange    string         `json:"netCashChange"`
	ClosingCash      string         `json:"closingCash"`
	LedgerCashChange string         `json:"ledgerCashChange"`
	Reconciled       bool           `json:"reconciled"`
	Verified         bool           `json:"verified"`
	Note             string         `json:"note"`
	GeneratedAt      time.Time      `json:"generatedAt"`
}

type accountAgg struct {
	id, code, name, rootType, accountType string
	balance                               decimal.Decimal // sum(debit - credit)
}

func (s *Service) fetchBalancesAsOf(ctx context.Context, actor *auth.Actor, asOf, branchID string) (map[string]accountAgg, error) {
	where := `WHERE je.posting_date <= $1::date AND jl.branch_id = ANY($2)`
	args := []any{asOf, actor.BranchIDs}
	if strings.TrimSpace(branchID) != "" {
		where += ` AND jl.branch_id = $3`
		args = append(args, branchID)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.code, a.name, a.root_type, a.account_type,
		       COALESCE(sum(jl.debit - jl.credit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		`+where+`
		GROUP BY a.id, a.code, a.name, a.root_type, a.account_type
		ORDER BY a.code ASC
	`, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca saldo neraca.", err)
	}
	defer rows.Close()

	out := make(map[string]accountAgg)
	for rows.Next() {
		var a accountAgg
		var raw string
		if err := rows.Scan(&a.id, &a.code, &a.name, &a.rootType, &a.accountType, &raw); err != nil {
			return nil, shared.Internal("Gagal memindai saldo neraca.", err)
		}
		a.balance, _ = decimal.NewFromString(raw)
		out[a.id] = a
	}
	return out, rows.Err()
}

func (s *Service) fetchBalancesPeriod(ctx context.Context, actor *auth.Actor, from, to, branchID string) ([]accountAgg, error) {
	where := `WHERE je.posting_date >= $1::date AND je.posting_date <= $2::date AND je.is_closing = false AND jl.branch_id = ANY($3)`
	args := []any{from, to, actor.BranchIDs}
	if strings.TrimSpace(branchID) != "" {
		where += ` AND jl.branch_id = $4`
		args = append(args, branchID)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.code, a.name, a.root_type, a.account_type,
		       COALESCE(sum(jl.debit - jl.credit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		`+where+` AND a.root_type IN ('income', 'expense')
		GROUP BY a.id, a.code, a.name, a.root_type, a.account_type
		ORDER BY a.code ASC
	`, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca saldo laba rugi.", err)
	}
	defer rows.Close()

	var out []accountAgg
	for rows.Next() {
		var a accountAgg
		var raw string
		if err := rows.Scan(&a.id, &a.code, &a.name, &a.rootType, &a.accountType, &raw); err != nil {
			return nil, shared.Internal("Gagal memindai saldo laba rugi.", err)
		}
		a.balance, _ = decimal.NewFromString(raw)
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetBalanceSheet returns the Balance Sheet (Neraca) as of a date with optional comparison date (FIN-11).
func (s *Service) GetBalanceSheet(ctx context.Context, actor *auth.Actor, asOf, compareAsOf, branchID string) (*BalanceSheetReport, error) {
	if err := auth.AuthorizeAny(actor, []string{"financial_reports:view", "accounting:view"}, branchID); err != nil {
		return nil, err
	}
	asOf = strings.TrimSpace(asOf)
	if asOf == "" {
		asOf = time.Now().UTC().Format("2006-01-02")
	}
	compareAsOf = strings.TrimSpace(compareAsOf)

	cur, err := s.fetchBalancesAsOf(ctx, actor, asOf, branchID)
	if err != nil {
		return nil, err
	}
	var cmp map[string]accountAgg
	if compareAsOf != "" {
		cmp, err = s.fetchBalancesAsOf(ctx, actor, compareAsOf, branchID)
		if err != nil {
			return nil, err
		}
	}

	// Deterministic ordering by querying account codes from cur map
	rows, err := s.pool.Query(ctx, `SELECT id, code, name, root_type, account_type FROM account WHERE is_group = false ORDER BY code ASC`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar akun.", err)
	}
	defer rows.Close()

	assets := []FinancialLine{}
	liabilities := []FinancialLine{}
	equity := []FinancialLine{}
	totalAsset := decimal.Zero
	totalLiab := decimal.Zero
	totalEq := decimal.Zero
	netIncome := decimal.Zero

	cmpAsset := decimal.Zero
	cmpLiab := decimal.Zero
	cmpEq := decimal.Zero
	cmpNet := decimal.Zero

	for rows.Next() {
		var id, code, name, rootType, accountType string
		if err := rows.Scan(&id, &code, &name, &rootType, &accountType); err != nil {
			return nil, shared.Internal("Gagal memindai akun.", err)
		}
		a, hasCur := cur[id]
		c, hasCmp := cmp[id]
		if !hasCur && !hasCmp {
			continue
		}
		bal := decimal.Zero
		if hasCur {
			bal = a.balance
		}
		cBal := decimal.Zero
		if hasCmp {
			cBal = c.balance
		}
		switch rootType {
		case "asset":
			totalAsset = totalAsset.Add(bal)
			cmpAsset = cmpAsset.Add(cBal)
			if !bal.IsZero() || !cBal.IsZero() {
				fl := FinancialLine{AccountID: id, AccountCode: code, AccountName: name, RootType: rootType, AccountType: accountType, Amount: shared.FormatMoney(bal)}
				if compareAsOf != "" {
					fl.CompareAmt = shared.FormatMoney(cBal)
				}
				assets = append(assets, fl)
			}
		case "liability":
			// Liabilities have credit normal balance
			val := bal.Neg()
			cVal := cBal.Neg()
			totalLiab = totalLiab.Add(val)
			cmpLiab = cmpLiab.Add(cVal)
			if !val.IsZero() || !cVal.IsZero() {
				fl := FinancialLine{AccountID: id, AccountCode: code, AccountName: name, RootType: rootType, AccountType: accountType, Amount: shared.FormatMoney(val)}
				if compareAsOf != "" {
					fl.CompareAmt = shared.FormatMoney(cVal)
				}
				liabilities = append(liabilities, fl)
			}
		case "equity":
			val := bal.Neg()
			cVal := cBal.Neg()
			totalEq = totalEq.Add(val)
			cmpEq = cmpEq.Add(cVal)
			if !val.IsZero() || !cVal.IsZero() {
				fl := FinancialLine{AccountID: id, AccountCode: code, AccountName: name, RootType: rootType, AccountType: accountType, Amount: shared.FormatMoney(val)}
				if compareAsOf != "" {
					fl.CompareAmt = shared.FormatMoney(cVal)
				}
				equity = append(equity, fl)
			}
		case "income":
			netIncome = netIncome.Add(bal.Neg())
			cmpNet = cmpNet.Add(cBal.Neg())
		case "expense":
			netIncome = netIncome.Sub(bal)
			cmpNet = cmpNet.Sub(cBal)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca daftar akun.", err)
	}

	totalEqWithNI := totalEq.Add(netIncome)
	totalLiabEq := totalLiab.Add(totalEqWithNI)
	rep := &BalanceSheetReport{
		Title:                "Neraca",
		AsOf:                 asOf,
		CompareAsOf:          compareAsOf,
		BranchID:             branchID,
		Assets:               assets,
		Liabilities:          liabilities,
		Equity:               equity,
		TotalAssets:          shared.FormatMoney(totalAsset),
		TotalLiabilities:     shared.FormatMoney(totalLiab),
		TotalEquity:          shared.FormatMoney(totalEqWithNI),
		CurrentYearNetIncome: shared.FormatMoney(netIncome),
		TotalLiabAndEquity:   shared.FormatMoney(totalLiabEq),
		Balanced:             totalAsset.Equal(totalLiabEq),
		GeneratedAt:          time.Now().UTC(),
	}
	if compareAsOf != "" {
		rep.CompareTotalAssets = shared.FormatMoney(cmpAsset)
		rep.CompareTotalLiab = shared.FormatMoney(cmpLiab)
		rep.CompareTotalEquity = shared.FormatMoney(cmpEq.Add(cmpNet))
	}
	return rep, nil
}

// GetIncomeStatement returns the Income Statement (Laba Rugi) for a date range (FIN-11).
func (s *Service) GetIncomeStatement(ctx context.Context, actor *auth.Actor, from, to, compareFrom, compareTo, branchID string) (*IncomeStatementReport, error) {
	if err := auth.AuthorizeAny(actor, []string{"financial_reports:view", "accounting:view"}, branchID); err != nil {
		return nil, err
	}
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == "" || to == "" {
		return nil, shared.BadRequest("Periode awal dan akhir wajib diisi.")
	}
	curList, err := s.fetchBalancesPeriod(ctx, actor, from, to, branchID)
	if err != nil {
		return nil, err
	}
	cmpMap := make(map[string]decimal.Decimal)
	hasCompare := strings.TrimSpace(compareFrom) != "" && strings.TrimSpace(compareTo) != ""
	if hasCompare {
		cmpList, err := s.fetchBalancesPeriod(ctx, actor, strings.TrimSpace(compareFrom), strings.TrimSpace(compareTo), branchID)
		if err != nil {
			return nil, err
		}
		for _, a := range cmpList {
			cmpMap[a.id] = a.balance
		}
	}

	rev := []FinancialLine{}
	exp := []FinancialLine{}
	totalRev := decimal.Zero
	totalExp := decimal.Zero
	cmpRev := decimal.Zero
	cmpExp := decimal.Zero

	for _, a := range curList {
		if a.rootType == "income" {
			val := a.balance.Neg()
			totalRev = totalRev.Add(val)
			fl := FinancialLine{AccountID: a.id, AccountCode: a.code, AccountName: a.name, RootType: a.rootType, AccountType: a.accountType, Amount: shared.FormatMoney(val)}
			if hasCompare {
				cv := cmpMap[a.id].Neg()
				cmpRev = cmpRev.Add(cv)
				fl.CompareAmt = shared.FormatMoney(cv)
			}
			rev = append(rev, fl)
		} else if a.rootType == "expense" {
			val := a.balance
			totalExp = totalExp.Add(val)
			fl := FinancialLine{AccountID: a.id, AccountCode: a.code, AccountName: a.name, RootType: a.rootType, AccountType: a.accountType, Amount: shared.FormatMoney(val)}
			if hasCompare {
				cv := cmpMap[a.id]
				cmpExp = cmpExp.Add(cv)
				fl.CompareAmt = shared.FormatMoney(cv)
			}
			exp = append(exp, fl)
		}
	}

	rep := &IncomeStatementReport{
		Title:        "Laba Rugi",
		From:         from,
		To:           to,
		CompareFrom:  strings.TrimSpace(compareFrom),
		CompareTo:    strings.TrimSpace(compareTo),
		BranchID:     branchID,
		Revenue:      rev,
		Expense:      exp,
		TotalRevenue: shared.FormatMoney(totalRev),
		TotalExpense: shared.FormatMoney(totalExp),
		NetIncome:    shared.FormatMoney(totalRev.Sub(totalExp)),
		GeneratedAt:  time.Now().UTC(),
	}
	if hasCompare {
		rep.CompareRevenue = shared.FormatMoney(cmpRev)
		rep.CompareExpense = shared.FormatMoney(cmpExp)
		rep.CompareNetIncome = shared.FormatMoney(cmpRev.Sub(cmpExp))
	}
	return rep, nil
}

// GetCashFlow returns the Cash Flow Statement grouped by account.cash_flow_category (FIN-12).
func (s *Service) GetCashFlow(ctx context.Context, actor *auth.Actor, from, to, branchID string) (*CashFlowReport, error) {
	if err := auth.AuthorizeAny(actor, []string{"financial_reports:view", "accounting:view"}, branchID); err != nil {
		return nil, err
	}
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == "" || to == "" {
		return nil, shared.BadRequest("Periode awal dan akhir wajib diisi.")
	}

	branchClause := `AND jl.branch_id = ANY($2)`
	argsOpen := []any{from, actor.BranchIDs}
	argsClose := []any{to, actor.BranchIDs}
	if strings.TrimSpace(branchID) != "" {
		branchClause = `AND jl.branch_id = $3`
		argsOpen = append(argsOpen, branchID)
		argsClose = append(argsClose, branchID)
	}
	if strings.TrimSpace(branchID) != "" {
		// Ensure ANY($2) stays valid
		branchClause = `AND jl.branch_id = ANY($2) AND jl.branch_id = $3`
	}

	var openStr, closeStr string
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(jl.debit - jl.credit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		WHERE je.posting_date < $1::date AND a.account_type IN ('cash', 'bank') `+branchClause, argsOpen...).Scan(&openStr); err != nil {
		return nil, shared.Internal("Gagal menghitung kas awal.", err)
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(jl.debit - jl.credit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		WHERE je.posting_date <= $1::date AND a.account_type IN ('cash', 'bank') `+branchClause, argsClose...).Scan(&closeStr); err != nil {
		return nil, shared.Internal("Gagal menghitung kas akhir.", err)
	}
	openingCash, _ := decimal.NewFromString(openStr)
	closingCash, _ := decimal.NewFromString(closeStr)
	ledgerCashChange := closingCash.Sub(openingCash)

	// Movements of non-cash accounts inside journal entries that touch cash/bank accounts.
	movArgs := []any{from, to, actor.BranchIDs}
	movBranch := `AND jl.branch_id = ANY($3)`
	if strings.TrimSpace(branchID) != "" {
		movBranch = `AND jl.branch_id = ANY($3) AND jl.branch_id = $4`
		movArgs = append(movArgs, branchID)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.code, a.name, COALESCE(a.cash_flow_category, 'operating'),
		       COALESCE(sum(jl.credit - jl.debit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		WHERE je.posting_date >= $1::date AND je.posting_date <= $2::date
		  AND a.account_type NOT IN ('cash', 'bank')
		  AND EXISTS (
		      SELECT 1 FROM journal_line jl2
		      JOIN account a2 ON a2.id = jl2.account_id
		      WHERE jl2.entry_id = je.id AND a2.account_type IN ('cash', 'bank')
		  )
		  `+movBranch+`
		GROUP BY a.id, a.code, a.name, a.cash_flow_category
		HAVING sum(jl.credit - jl.debit) <> 0
		ORDER BY a.code ASC
	`, movArgs...)
	if err != nil {
		return nil, shared.Internal("Gagal menghitung arus kas.", err)
	}
	defer rows.Close()

	operating := []CashFlowLine{}
	investing := []CashFlowLine{}
	financing := []CashFlowLine{}
	totOp := decimal.Zero
	totInv := decimal.Zero
	totFin := decimal.Zero

	for rows.Next() {
		var l CashFlowLine
		var raw string
		if err := rows.Scan(&l.AccountID, &l.AccountCode, &l.AccountName, &l.Category, &raw); err != nil {
			return nil, shared.Internal("Gagal memindai arus kas.", err)
		}
		amt, _ := decimal.NewFromString(raw)
		l.Amount = shared.FormatMoney(amt)
		switch l.Category {
		case "investing":
			totInv = totInv.Add(amt)
			investing = append(investing, l)
		case "financing":
			totFin = totFin.Add(amt)
			financing = append(financing, l)
		default:
			l.Category = "operating"
			totOp = totOp.Add(amt)
			operating = append(operating, l)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca arus kas.", err)
	}

	netChange := totOp.Add(totInv).Add(totFin)
	return &CashFlowReport{
		Title:            "Laporan Arus Kas",
		From:             from,
		To:               to,
		BranchID:         branchID,
		Operating:        operating,
		Investing:        investing,
		Financing:        financing,
		TotalOperating:   shared.FormatMoney(totOp),
		TotalInvesting:   shared.FormatMoney(totInv),
		TotalFinancing:   shared.FormatMoney(totFin),
		OpeningCash:      shared.FormatMoney(openingCash),
		NetCashChange:    shared.FormatMoney(netChange),
		ClosingCash:      shared.FormatMoney(closingCash),
		LedgerCashChange: shared.FormatMoney(ledgerCashChange),
		Reconciled:       netChange.Equal(ledgerCashChange),
		Verified:         false,
		Note:             "Metode penyusunan arus kas belum diverifikasi akuntan (Lampiran A V-02).",
		GeneratedAt:      time.Now().UTC(),
	}, nil
}

// BalanceSheetToCSV exports a Balance Sheet safely against formula injection.
func BalanceSheetToCSV(rep *BalanceSheetReport) ([]byte, error) {
	headers := []string{"Bagian", "Kode Akun", "Nama Akun", "Saldo"}
	if rep.CompareAsOf != "" {
		headers = append(headers, "Pembanding")
	}
	var rows [][]string
	addLines := func(section string, lines []FinancialLine) {
		for _, l := range lines {
			r := []string{section, l.AccountCode, l.AccountName, l.Amount}
			if rep.CompareAsOf != "" {
				r = append(r, l.CompareAmt)
			}
			rows = append(rows, r)
		}
	}
	addLines("Aset", rep.Assets)
	addLines("Liabilitas", rep.Liabilities)
	addLines("Ekuitas", rep.Equity)
	rows = append(rows, []string{"Ekuitas", "", "Laba Tahun Berjalan", rep.CurrentYearNetIncome})
	rows = append(rows, []string{"Total", "", "Total Aset", rep.TotalAssets})
	rows = append(rows, []string{"Total", "", "Total Liabilitas & Ekuitas", rep.TotalLiabAndEquity})
	return shared.BuildSafeCSV(headers, rows)
}

// IncomeStatementToCSV exports an Income Statement safely against formula injection.
func IncomeStatementToCSV(rep *IncomeStatementReport) ([]byte, error) {
	headers := []string{"Bagian", "Kode Akun", "Nama Akun", "Nominal"}
	if rep.CompareFrom != "" && rep.CompareTo != "" {
		headers = append(headers, "Pembanding")
	}
	var rows [][]string
	addLines := func(section string, lines []FinancialLine) {
		for _, l := range lines {
			r := []string{section, l.AccountCode, l.AccountName, l.Amount}
			if rep.CompareFrom != "" && rep.CompareTo != "" {
				r = append(r, l.CompareAmt)
			}
			rows = append(rows, r)
		}
	}
	addLines("Pendapatan", rep.Revenue)
	addLines("Beban", rep.Expense)
	rows = append(rows, []string{"Total", "", "Total Pendapatan", rep.TotalRevenue})
	rows = append(rows, []string{"Total", "", "Total Beban", rep.TotalExpense})
	rows = append(rows, []string{"Total", "", "Laba Bersih", rep.NetIncome})
	return shared.BuildSafeCSV(headers, rows)
}

// CashFlowToCSV exports a Cash Flow Statement safely against formula injection.
func CashFlowToCSV(rep *CashFlowReport) ([]byte, error) {
	headers := []string{"Kategori", "Kode Akun", "Nama Akun", "Nominal"}
	var rows [][]string
	for _, l := range rep.Operating {
		rows = append(rows, []string{"Operasi", l.AccountCode, l.AccountName, l.Amount})
	}
	for _, l := range rep.Investing {
		rows = append(rows, []string{"Investasi", l.AccountCode, l.AccountName, l.Amount})
	}
	for _, l := range rep.Financing {
		rows = append(rows, []string{"Pendanaan", l.AccountCode, l.AccountName, l.Amount})
	}
	rows = append(rows, []string{"Ringkasan", "", "Kas Awal", rep.OpeningCash})
	rows = append(rows, []string{"Ringkasan", "", "Perubahan Kas Bersih", rep.NetCashChange})
	rows = append(rows, []string{"Ringkasan", "", "Kas Akhir", rep.ClosingCash})
	return shared.BuildSafeCSV(headers, rows)
}

// BalanceSheetToHTML renders an escaped printable HTML Balance Sheet.
func BalanceSheetToHTML(rep *BalanceSheetReport, companyName string) []byte {
	headers := []string{"Bagian", "Kode", "Akun", "Saldo"}
	var rows [][]string
	for _, l := range rep.Assets {
		rows = append(rows, []string{"Aset", l.AccountCode, l.AccountName, l.Amount})
	}
	for _, l := range rep.Liabilities {
		rows = append(rows, []string{"Liabilitas", l.AccountCode, l.AccountName, l.Amount})
	}
	for _, l := range rep.Equity {
		rows = append(rows, []string{"Ekuitas", l.AccountCode, l.AccountName, l.Amount})
	}
	rows = append(rows, []string{"Ekuitas", "", "Laba Tahun Berjalan", rep.CurrentYearNetIncome})
	notes := []string{
		fmt.Sprintf("Total Aset: %s | Total Liabilitas & Ekuitas: %s | Seimbang: %v", rep.TotalAssets, rep.TotalLiabAndEquity, rep.Balanced),
	}
	return buildReportHTML("Neraca", companyName, "Per tanggal "+rep.AsOf, headers, rows, notes)
}

// IncomeStatementToHTML renders an escaped printable HTML Income Statement.
func IncomeStatementToHTML(rep *IncomeStatementReport, companyName string) []byte {
	headers := []string{"Bagian", "Kode", "Akun", "Nominal"}
	var rows [][]string
	for _, l := range rep.Revenue {
		rows = append(rows, []string{"Pendapatan", l.AccountCode, l.AccountName, l.Amount})
	}
	for _, l := range rep.Expense {
		rows = append(rows, []string{"Beban", l.AccountCode, l.AccountName, l.Amount})
	}
	notes := []string{
		fmt.Sprintf("Total Pendapatan: %s | Total Beban: %s | Laba Bersih: %s", rep.TotalRevenue, rep.TotalExpense, rep.NetIncome),
	}
	return buildReportHTML("Laba Rugi", companyName, rep.From+" s/d "+rep.To, headers, rows, notes)
}

// CashFlowToHTML renders an escaped printable HTML Cash Flow Statement.
func CashFlowToHTML(rep *CashFlowReport, companyName string) []byte {
	headers := []string{"Kategori", "Kode", "Akun", "Nominal"}
	var rows [][]string
	for _, l := range rep.Operating {
		rows = append(rows, []string{"Operasi", l.AccountCode, l.AccountName, l.Amount})
	}
	for _, l := range rep.Investing {
		rows = append(rows, []string{"Investasi", l.AccountCode, l.AccountName, l.Amount})
	}
	for _, l := range rep.Financing {
		rows = append(rows, []string{"Pendanaan", l.AccountCode, l.AccountName, l.Amount})
	}
	notes := []string{
		fmt.Sprintf("Kas Awal: %s | Perubahan Bersih: %s | Kas Akhir: %s | Rekonsiliasi: %v", rep.OpeningCash, rep.NetCashChange, rep.ClosingCash, rep.Reconciled),
		rep.Note,
	}
	return buildReportHTML("Laporan Arus Kas", companyName, rep.From+" s/d "+rep.To, headers, rows, notes)
}
