package cashbank

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// PendingDocSummary identifies an unposted/pending document blocking period close (C-11).
type PendingDocSummary struct {
	DocType   string `json:"docType"`
	DocNumber string `json:"docNumber"`
	DocDate   string `json:"docDate"`
	Status    string `json:"status"`
}

// ChecklistItem represents a single pre-close validation check (FIN-13).
type ChecklistItem struct {
	Code         string              `json:"code"`
	Label        string              `json:"label"`
	Passed       bool                `json:"passed"`
	Details      string              `json:"details"`
	PendingCount int                 `json:"pendingCount,omitempty"`
	PendingDocs  []PendingDocSummary `json:"pendingDocs,omitempty"`
}

// PeriodChecklist holds all readiness checks before closing an accounting period.
type PeriodChecklist struct {
	PeriodID   string          `json:"periodId"`
	PeriodCode string          `json:"periodCode"`
	StartDate  string          `json:"startDate"`
	EndDate    string          `json:"endDate"`
	Status     string          `json:"status"`
	AllPassed  bool            `json:"allPassed"`
	Items      []ChecklistItem `json:"items"`
}

// YearChecklist holds all readiness checks before closing a fiscal year.
type YearChecklist struct {
	FiscalYearID   string          `json:"fiscalYearId"`
	FiscalYearCode string          `json:"fiscalYearCode"`
	StartDate      string          `json:"startDate"`
	EndDate        string          `json:"endDate"`
	Status         string          `json:"status"`
	AllPassed      bool            `json:"allPassed"`
	Items          []ChecklistItem `json:"items"`
}

// FiscalYearClosing represents a closing journal record for a fiscal year and branch.
type FiscalYearClosing struct {
	ID                     string     `json:"id"`
	FiscalYearID           string     `json:"fiscalYearId"`
	BranchID               string     `json:"branchId"`
	ClosingDate            string     `json:"closingDate"`
	NetIncome              string     `json:"netIncome"`
	JournalEntryID         *string    `json:"journalEntryId"`
	ReversalJournalEntryID *string    `json:"reversalJournalEntryId"`
	Status                 string     `json:"status"`
	ClosedBy               string     `json:"closedBy"`
	ClosedAt               time.Time  `json:"closedAt"`
	ReopenedBy             *string    `json:"reopenedBy"`
	ReopenedAt             *time.Time `json:"reopenedAt"`
	ReopenReason           *string    `json:"reopenReason"`
}

// GetPeriodChecklist checks draft/pending docs, unfinalized bank statements, stock=GL, and opening_clearing=0 (FIN-13).
func (s *Service) GetPeriodChecklist(ctx context.Context, actor *auth.Actor, periodID, branchID string) (*PeriodChecklist, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "accounting:post"}, branchID); err != nil {
		return nil, err
	}
	var code, startDate, endDate, status string
	err := s.pool.QueryRow(ctx, `
		SELECT code, start_date::text, end_date::text, status
		FROM accounting_period
		WHERE id = $1
	`, periodID).Scan(&code, &startDate, &endDate, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Periode akuntansi tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca periode akuntansi.", err)
	}

	items := []ChecklistItem{}

	// 1. Draft/pending documents in period (C-11: sertakan hingga 20 dokumen tertunda)
	var pendingDocs int
	if err := s.pool.QueryRow(ctx, `
		SELECT (
			SELECT count(*) FROM expense_claim WHERE posting_date BETWEEN $1::date AND $2::date AND status IN ('draft', 'pending_approval')
		) + (
			SELECT count(*) FROM vendor_bill WHERE posting_date BETWEEN $1::date AND $2::date AND status IN ('draft', 'pending_approval')
		) + (
			SELECT count(*) FROM sales_invoice WHERE posting_date BETWEEN $1::date AND $2::date AND status IN ('draft', 'pending_approval')
		) + (
			SELECT count(*) FROM payment WHERE posting_date BETWEEN $1::date AND $2::date AND status IN ('draft', 'pending_approval')
		) + (
			SELECT count(*) FROM pos_sale WHERE posting_date BETWEEN $1::date AND $2::date AND status = 'draft'
		)
	`, startDate, endDate).Scan(&pendingDocs); err != nil {
		return nil, shared.Internal("Gagal menghitung dokumen yang belum diposting.", err)
	}
	var pendingList []PendingDocSummary
	if pendingDocs > 0 {
		pdRows, qerr := s.pool.Query(ctx, `
			SELECT doc_type, doc_number, doc_date, status FROM (
				SELECT 'expense_claim' AS doc_type, COALESCE(number, id) AS doc_number, posting_date::text AS doc_date, status FROM expense_claim WHERE posting_date BETWEEN $1::date AND $2::date AND status IN ('draft', 'pending_approval')
				UNION ALL
				SELECT 'vendor_bill', COALESCE(number, id), posting_date::text, status FROM vendor_bill WHERE posting_date BETWEEN $1::date AND $2::date AND status IN ('draft', 'pending_approval')
				UNION ALL
				SELECT 'sales_invoice', COALESCE(doc_number, id), posting_date::text, status FROM sales_invoice WHERE posting_date BETWEEN $1::date AND $2::date AND status IN ('draft', 'pending_approval')
				UNION ALL
				SELECT 'payment', COALESCE(number, id), posting_date::text, status FROM payment WHERE posting_date BETWEEN $1::date AND $2::date AND status IN ('draft', 'pending_approval')
				UNION ALL
				SELECT 'pos_sale', COALESCE(number, id), posting_date::text, status FROM pos_sale WHERE posting_date BETWEEN $1::date AND $2::date AND status = 'draft'
			) t
			ORDER BY doc_date, doc_type, doc_number
			LIMIT 20
		`, startDate, endDate)
		if qerr != nil {
			return nil, shared.Internal("Gagal membaca daftar dokumen yang belum diposting.", qerr)
		}
		defer pdRows.Close()
		for pdRows.Next() {
			var pd PendingDocSummary
			if err := pdRows.Scan(&pd.DocType, &pd.DocNumber, &pd.DocDate, &pd.Status); err != nil {
				return nil, shared.Internal("Gagal memindai dokumen yang belum diposting.", err)
			}
			pendingList = append(pendingList, pd)
		}
		if err := pdRows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca daftar dokumen yang belum diposting.", err)
		}
	}
	items = append(items, ChecklistItem{
		Code:         "NO_PENDING_DOCS",
		Label:        "Tidak ada dokumen draf/menunggu di periode",
		Passed:       pendingDocs == 0,
		Details:      fmt.Sprintf("%d dokumen belum diposting atau dibatalkan", pendingDocs),
		PendingCount: pendingDocs,
		PendingDocs:  pendingList,
	})

	// 2. Bank statements finalized
	var openStatements int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM bank_statement
		WHERE period_end BETWEEN $1::date AND $2::date AND status <> 'finalized'
	`, startDate, endDate).Scan(&openStatements); err != nil {
		return nil, shared.Internal("Gagal memeriksa status rekening koran.", err)
	}
	items = append(items, ChecklistItem{
		Code:    "BANK_RECONCILED",
		Label:   "Semua rekening koran periode telah difinalisasi",
		Passed:  openStatements == 0,
		Details: fmt.Sprintf("%d rekening koran belum final", openStatements),
	})

	// 3. Stock ledger value as of endDate = GL stock + stock_transit accounts
	var stockValStr, glStockStr string
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(value_delta), 0)::text
		FROM stock_ledger
		WHERE posting_date <= $1::date
	`, endDate).Scan(&stockValStr); err != nil {
		return nil, shared.Internal("Gagal menghitung nilai buku stok.", err)
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(jl.debit - jl.credit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		WHERE a.account_type IN ('stock', 'stock_transit') AND je.posting_date <= $1::date
	`, endDate).Scan(&glStockStr); err != nil {
		return nil, shared.Internal("Gagal menghitung saldo persediaan di buku besar.", err)
	}
	stockVal, _ := decimal.NewFromString(stockValStr)
	glStock, _ := decimal.NewFromString(glStockStr)
	stockDiff := stockVal.Sub(glStock)
	items = append(items, ChecklistItem{
		Code:    "STOCK_EQ_GL",
		Label:   "Saldo persediaan = Buku Besar",
		Passed:  stockDiff.IsZero(),
		Details: fmt.Sprintf("Stok: %s, GL: %s, Selisih: %s", shared.FormatMoney(stockVal), shared.FormatMoney(glStock), shared.FormatMoney(stockDiff)),
	})

	// 4. Opening clearing balance = 0
	var clearingStr string
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(jl.debit - jl.credit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		WHERE a.account_type = 'opening_clearing' AND je.posting_date <= $1::date
	`, endDate).Scan(&clearingStr); err != nil {
		return nil, shared.Internal("Gagal menghitung saldo akun penampung saldo awal.", err)
	}
	clearingBal, _ := decimal.NewFromString(clearingStr)
	items = append(items, ChecklistItem{
		Code:    "OPENING_CLEARING_ZERO",
		Label:   "Saldo akun penampung saldo awal nol",
		Passed:  clearingBal.IsZero(),
		Details: fmt.Sprintf("Saldo akun penampung saldo awal: %s", shared.FormatMoney(clearingBal)),
	})

	allPassed := true
	for _, it := range items {
		if !it.Passed {
			allPassed = false
			break
		}
	}
	return &PeriodChecklist{
		PeriodID:   periodID,
		PeriodCode: code,
		StartDate:  startDate,
		EndDate:    endDate,
		Status:     status,
		AllPassed:  allPassed,
		Items:      items,
	}, nil
}

// ClosePeriod validates the checklist (unless force=true) and locks the accounting period (FIN-13).
func (s *Service) ClosePeriod(ctx context.Context, actor *auth.Actor, periodID string, force bool, reason string, meta system.AuditMeta) (*PeriodChecklist, error) {
	if err := auth.Authorize(actor, "accounting:post", ""); err != nil {
		return nil, err
	}
	cl, err := s.GetPeriodChecklist(ctx, actor, periodID, "")
	if err != nil {
		return nil, err
	}
	if cl.Status == "locked" {
		return nil, shared.Conflict("Periode akuntansi sudah terkunci.")
	}
	if !cl.AllPassed && !force {
		return cl, shared.Conflict("Checklist tutup periode belum seluruhnya lolos. Selesaikan terlebih dahulu atau gunakan force dengan alasan.")
	}
	if force && strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan wajib diisi saat memaksa tutup periode.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE accounting_period
		SET status = 'locked', locked_at = now(), locked_by = $2, updated_at = now()
		WHERE id = $1
	`, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal mengunci periode akuntansi.", err)
	}
	if reason == "" {
		reason = "Tutup periode akuntansi"
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "period_close", "accounting_period", &periodID, nil, map[string]any{"status": cl.Status}, map[string]any{"status": "locked", "force": force}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit tutup periode.", err)
	}
	cl.Status = "locked"
	return cl, nil
}

// GetYearChecklist checks that all periods in the fiscal year are locked and previous FY is closed.
func (s *Service) GetYearChecklist(ctx context.Context, actor *auth.Actor, fiscalYearID, branchID string) (*YearChecklist, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "accounting:post"}, branchID); err != nil {
		return nil, err
	}
	var code, startDate, endDate, status string
	err := s.pool.QueryRow(ctx, `
		SELECT code, start_date::text, end_date::text, status
		FROM fiscal_year
		WHERE id = $1
	`, fiscalYearID).Scan(&code, &startDate, &endDate, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Tahun buku tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca tahun buku.", err)
	}

	items := []ChecklistItem{}

	var unlockedPeriods int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM accounting_period
		WHERE (fiscal_year_id = $1 OR (start_date >= $2::date AND end_date <= $3::date))
		  AND status <> 'locked'
	`, fiscalYearID, startDate, endDate).Scan(&unlockedPeriods); err != nil {
		return nil, shared.Internal("Gagal memeriksa status periode tahun buku.", err)
	}
	items = append(items, ChecklistItem{
		Code:    "ALL_PERIODS_LOCKED",
		Label:   "Seluruh periode dalam tahun buku sudah terkunci",
		Passed:  unlockedPeriods == 0,
		Details: fmt.Sprintf("%d periode masih terbuka", unlockedPeriods),
	})

	var prevOpen int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM fiscal_year
		WHERE end_date < $1::date AND status <> 'closed'
	`, startDate).Scan(&prevOpen); err != nil {
		return nil, shared.Internal("Gagal memeriksa status tahun buku sebelumnya.", err)
	}
	items = append(items, ChecklistItem{
		Code:    "PREVIOUS_YEAR_CLOSED",
		Label:   "Tahun buku sebelumnya sudah ditutup",
		Passed:  prevOpen == 0,
		Details: fmt.Sprintf("%d tahun buku sebelumnya masih terbuka", prevOpen),
	})

	allPassed := true
	for _, it := range items {
		if !it.Passed {
			allPassed = false
			break
		}
	}
	return &YearChecklist{
		FiscalYearID:   fiscalYearID,
		FiscalYearCode: code,
		StartDate:      startDate,
		EndDate:        endDate,
		Status:         status,
		AllPassed:      allPassed,
		Items:          items,
	}, nil
}

// CloseFiscalYear closes a fiscal year sequentially per branch, zeroing income & expense into retained earnings (FIN-13, AC-12, AC-46).
func (s *Service) CloseFiscalYear(ctx context.Context, actor *auth.Actor, fiscalYearID, branchID, reason string, meta system.AuditMeta) ([]FiscalYearClosing, error) {
	if err := auth.Authorize(actor, "accounting:post", branchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var fyCode, startDate, endDate, fyStatus string
	err = tx.QueryRow(ctx, `
		SELECT code, start_date::text, end_date::text, status
		FROM fiscal_year
		WHERE id = $1
		FOR UPDATE
	`, fiscalYearID).Scan(&fyCode, &startDate, &endDate, &fyStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Tahun buku tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci tahun buku.", err)
	}
	if fyStatus == "closed" {
		return nil, shared.Conflict("Tahun buku sudah ditutup.")
	}

	// Sequential year check
	var prevOpenCode string
	err = tx.QueryRow(ctx, `
		SELECT code FROM fiscal_year
		WHERE end_date < $1::date AND status <> 'closed'
		ORDER BY end_date ASC
		LIMIT 1
	`, startDate).Scan(&prevOpenCode)
	if err == nil {
		return nil, shared.Conflict(fmt.Sprintf("Tahun buku sebelumnya (%s) belum ditutup. Tutup tahun buku secara berurutan.", prevOpenCode))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal memeriksa tahun buku sebelumnya.", err)
	}

	// Resolve retained earnings account
	reAccID, err := resolveMappingAccountTx(ctx, tx, "closing", "retained_earnings")
	if err != nil {
		return nil, err
	}
	if reAccID == "" {
		reAccID, err = lookupAccountByTypeTx(ctx, tx, "retained_earnings")
		if err != nil {
			return nil, err
		}
	}
	if reAccID == "" {
		reAccID, err = lookupAccountByTypeTx(ctx, tx, "equity")
		if err != nil {
			return nil, err
		}
	}
	if reAccID == "" {
		return nil, shared.BadRequest("Akun Laba Ditahan (closing.retained_earnings) belum dikonfigurasi.")
	}

	// Determine target branches
	branchIDs := []string{}
	if strings.TrimSpace(branchID) != "" {
		branchIDs = append(branchIDs, strings.TrimSpace(branchID))
	} else {
		bRows, err := tx.Query(ctx, `SELECT id FROM branch ORDER BY code ASC`)
		if err != nil {
			return nil, shared.Internal("Gagal membaca daftar cabang.", err)
		}
		for bRows.Next() {
			var bid string
			if err := bRows.Scan(&bid); err != nil {
				bRows.Close()
				return nil, shared.Internal("Gagal memindai cabang.", err)
			}
			branchIDs = append(branchIDs, bid)
		}
		bRows.Close()
	}

	// C-13: Verify period checklist passes for all unlocked periods in this fiscal year before closing.
	pRows, err := tx.Query(ctx, `
		SELECT id, name FROM accounting_period
		WHERE start_date >= $1::date AND end_date <= $2::date AND status <> 'locked'
		ORDER BY start_date ASC
	`, startDate, endDate)
	if err != nil {
		return nil, shared.Internal("Gagal memeriksa periode tahun buku.", err)
	}
	type fyPeriod struct{ id, name string }
	var fyPeriods []fyPeriod
	for pRows.Next() {
		var p fyPeriod
		if err := pRows.Scan(&p.id, &p.name); err == nil {
			fyPeriods = append(fyPeriods, p)
		}
	}
	pRows.Close()
	for _, p := range fyPeriods {
		for _, bID := range branchIDs {
			cl, err := s.GetPeriodChecklist(ctx, actor, p.id, bID)
			if err != nil {
				return nil, err
			}
			if !cl.AllPassed {
				return nil, shared.Conflict(fmt.Sprintf("Tahun buku tidak dapat ditutup karena daftar periksa periode %s belum lolos.", p.name))
			}
		}
	}

	// Note: closing journal posts on endDate; ensure there is an accounting_period covering endDate.
	var closingPeriodID, closingPeriodStatus string
	err = tx.QueryRow(ctx, `
		SELECT id, status FROM accounting_period
		WHERE start_date <= $1::date AND end_date >= $1::date
		LIMIT 1
		FOR UPDATE
	`, endDate).Scan(&closingPeriodID, &closingPeriodStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.PeriodLocked("Tidak ada periode akuntansi untuk tanggal tutup tahun " + endDate + ".")
	}
	if err != nil {
		return nil, shared.Internal("Gagal memeriksa periode tutup tahun.", err)
	}
	// Temporarily allow posting closing journal if the last period is already locked
	reLockPeriod := false
	if closingPeriodStatus == "locked" {
		if _, err := tx.Exec(ctx, `UPDATE accounting_period SET status = 'open' WHERE id = $1`, closingPeriodID); err != nil {
			return nil, shared.Internal("Gagal menyiapkan periode untuk jurnal penutup.", err)
		}
		reLockPeriod = true
	}

	results := []FiscalYearClosing{}
	for _, bID := range branchIDs {
		rows, err := tx.Query(ctx, `
			SELECT jl.account_id, a.root_type, COALESCE(sum(jl.debit - jl.credit), 0)::text
			FROM journal_line jl
			JOIN journal_entry je ON je.id = jl.entry_id
			JOIN account a ON a.id = jl.account_id
			WHERE je.posting_date >= $1::date AND je.posting_date <= $2::date
			  AND jl.branch_id = $3
			  AND a.root_type IN ('income', 'expense')
			GROUP BY jl.account_id, a.root_type
			HAVING sum(jl.debit - jl.credit) <> 0
			ORDER BY jl.account_id ASC
		`, startDate, endDate, bID)
		if err != nil {
			return nil, shared.Internal("Gagal membaca saldo pendapatan/beban.", err)
		}
		var jeLines []accounting.JournalLineInput
		netIncome := decimal.Zero
		for rows.Next() {
			var accID, rootType, balStr string
			if err := rows.Scan(&accID, &rootType, &balStr); err != nil {
				rows.Close()
				return nil, shared.Internal("Gagal memindai saldo tutup buku.", err)
			}
			bal, _ := decimal.NewFromString(balStr) // debit - credit
			if bal.IsPositive() {
				// Debit balance (typically expense): credit to zero it out
				jeLines = append(jeLines, accounting.JournalLineInput{
					AccountID: accID,
					BranchID:  bID,
					Debit:     decimal.Zero,
					Credit:    bal,
					Memo:      "Tutup buku " + fyCode,
				})
				netIncome = netIncome.Sub(bal)
			} else if bal.IsNegative() {
				// Credit balance (typically income): debit to zero it out
				abs := bal.Abs()
				jeLines = append(jeLines, accounting.JournalLineInput{
					AccountID: accID,
					BranchID:  bID,
					Debit:     abs,
					Credit:    decimal.Zero,
					Memo:      "Tutup buku " + fyCode,
				})
				netIncome = netIncome.Add(abs)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca saldo tutup buku.", err)
		}

		var jeIDPtr *string
		if !netIncome.IsZero() {
			if netIncome.IsPositive() {
				// Profit: Credit retained earnings
				jeLines = append(jeLines, accounting.JournalLineInput{
					AccountID: reAccID,
					BranchID:  bID,
					Debit:     decimal.Zero,
					Credit:    netIncome,
					Memo:      "Laba bersih tutup buku " + fyCode,
				})
			} else {
				// Loss (AC-46): Debit retained earnings
				jeLines = append(jeLines, accounting.JournalLineInput{
					AccountID: reAccID,
					BranchID:  bID,
					Debit:     netIncome.Abs(),
					Credit:    decimal.Zero,
					Memo:      "Rugi bersih tutup buku " + fyCode,
				})
			}
		}
		if len(jeLines) >= 2 {
			closingID := shared.NewID("fyc")
			jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
				DocType:       "JE",
				DefaultPrefix: "JE",
				BranchID:      bID,
				PostingDate:   endDate,
				SourceType:    "fiscal_year_closing",
				SourceID:      closingID,
				Purpose:       "post",
				IsClosing:     true,
				Memo:          "Jurnal penutup tahun buku " + fyCode,
				Lines:         jeLines,
			}, meta)
			if err != nil {
				return nil, err
			}
			jeIDPtr = &jeID

			_, err = tx.Exec(ctx, `
				INSERT INTO fiscal_year_closing (
					id, fiscal_year_id, branch_id, closing_date, net_income,
					journal_entry_id, status, closed_by
				) VALUES ($1, $2, $3, $4::date, $5::numeric, $6, 'closed', $7)
			`, closingID, fiscalYearID, bID, endDate, shared.FormatMoney(netIncome), jeIDPtr, actor.ID)
			if err != nil {
				return nil, shared.Internal("Gagal menyimpan catatan tutup tahun buku.", err)
			}
			results = append(results, FiscalYearClosing{
				ID:             closingID,
				FiscalYearID:   fiscalYearID,
				BranchID:       bID,
				ClosingDate:    endDate,
				NetIncome:      shared.FormatMoney(netIncome),
				JournalEntryID: jeIDPtr,
				Status:         "closed",
				ClosedBy:       actor.ID,
			})
		} else {
			closingID := shared.NewID("fyc")
			_, err = tx.Exec(ctx, `
				INSERT INTO fiscal_year_closing (
					id, fiscal_year_id, branch_id, closing_date, net_income,
					status, closed_by
				) VALUES ($1, $2, $3, $4::date, 0.00, 'closed', $5)
			`, closingID, fiscalYearID, bID, endDate, actor.ID)
			if err != nil {
				return nil, shared.Internal("Gagal menyimpan catatan tutup tahun buku.", err)
			}
			results = append(results, FiscalYearClosing{
				ID:           closingID,
				FiscalYearID: fiscalYearID,
				BranchID:     bID,
				ClosingDate:  endDate,
				NetIncome:    "0.00",
				Status:       "closed",
				ClosedBy:     actor.ID,
			})
		}
	}

	if reLockPeriod {
		if _, err := tx.Exec(ctx, `UPDATE accounting_period SET status = 'locked' WHERE id = $1`, closingPeriodID); err != nil {
			return nil, shared.Internal("Gagal mengunci kembali periode tutup tahun.", err)
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE fiscal_year SET status = 'closed', updated_at = now() WHERE id = $1`, fiscalYearID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status tahun buku.", err)
	}
	if reason == "" {
		reason = "Tutup tahun buku " + fyCode
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "fiscal_year_close", "fiscal_year", &fiscalYearID, nil, map[string]any{"status": fyStatus}, map[string]any{"status": "closed", "closings": len(results)}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit tutup tahun buku.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit tutup tahun buku.", err)
	}
	return results, nil
}

// ReopenFiscalYear requires a reason, reverses all active closing journals, and marks the fiscal year open (FIN-13).
func (s *Service) ReopenFiscalYear(ctx context.Context, actor *auth.Actor, fiscalYearID, reason string, meta system.AuditMeta) error {
	if err := auth.Authorize(actor, "accounting:cancel", ""); err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return shared.BadRequest("Alasan wajib diisi untuk membuka kembali tahun buku.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var fyCode, endDate, fyStatus string
	err = tx.QueryRow(ctx, `
		SELECT code, end_date::text, status
		FROM fiscal_year
		WHERE id = $1
		FOR UPDATE
	`, fiscalYearID).Scan(&fyCode, &endDate, &fyStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.NotFound("Tahun buku tidak ditemukan.")
	}
	if err != nil {
		return shared.Internal("Gagal mengunci tahun buku.", err)
	}
	if fyStatus != "closed" {
		return shared.Conflict("Tahun buku tidak dalam status tertutup.")
	}

	// Ensure period covering endDate can receive reversal journal
	var closingPeriodID, closingPeriodStatus string
	err = tx.QueryRow(ctx, `
		SELECT id, status FROM accounting_period
		WHERE start_date <= $1::date AND end_date >= $1::date
		LIMIT 1
		FOR UPDATE
	`, endDate).Scan(&closingPeriodID, &closingPeriodStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.PeriodLocked("Tidak ada periode akuntansi untuk tanggal pembalikan " + endDate + ".")
	}
	if err != nil {
		return shared.Internal("Gagal memeriksa periode pembalikan.", err)
	}
	reLockPeriod := false
	if closingPeriodStatus == "locked" {
		if _, err := tx.Exec(ctx, `UPDATE accounting_period SET status = 'open' WHERE id = $1`, closingPeriodID); err != nil {
			return shared.Internal("Gagal membuka sementara periode untuk jurnal balik.", err)
		}
		reLockPeriod = true
	}

	rows, err := tx.Query(ctx, `
		SELECT id, branch_id, closing_date::text, journal_entry_id
		FROM fiscal_year_closing
		WHERE fiscal_year_id = $1 AND status = 'closed'
		FOR UPDATE
	`, fiscalYearID)
	if err != nil {
		return shared.Internal("Gagal membaca catatan tutup tahun.", err)
	}
	type cRow struct {
		id, branchID, closingDate string
		jeID                      *string
	}
	var closings []cRow
	for rows.Next() {
		var r cRow
		if err := rows.Scan(&r.id, &r.branchID, &r.closingDate, &r.jeID); err != nil {
			rows.Close()
			return shared.Internal("Gagal memindai catatan tutup tahun.", err)
		}
		closings = append(closings, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return shared.Internal("Gagal membaca catatan tutup tahun.", err)
	}

	for _, c := range closings {
		var revIDPtr *string
		if c.jeID != nil && *c.jeID != "" {
			if err := reverseJournalEntryTx(ctx, tx, actor, *c.jeID, "fiscal_year_closing", c.id, c.branchID, c.closingDate, "Buka kembali tahun buku "+fyCode+": "+reason, meta); err != nil {
				return err
			}
			var revID string
			if err := tx.QueryRow(ctx, `
				SELECT id FROM journal_entry
				WHERE source_type = 'fiscal_year_closing' AND source_id = $1 AND purpose = 'reverse'
				LIMIT 1
			`, c.id).Scan(&revID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return shared.Internal("Gagal membaca jurnal pembalik tutup tahun.", err)
			}
			if revID != "" {
				revIDPtr = &revID
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE fiscal_year_closing
			SET status = 'reopened', reversal_journal_entry_id = $2,
			    reopened_by = $3, reopened_at = now(), reopen_reason = $4
			WHERE id = $1
		`, c.id, revIDPtr, actor.ID, reason); err != nil {
			return shared.Internal("Gagal memperbarui catatan tutup tahun.", err)
		}
	}

	if reLockPeriod {
		if _, err := tx.Exec(ctx, `UPDATE accounting_period SET status = 'locked' WHERE id = $1`, closingPeriodID); err != nil {
			return shared.Internal("Gagal mengunci kembali periode.", err)
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE fiscal_year SET status = 'open', updated_at = now() WHERE id = $1`, fiscalYearID); err != nil {
		return shared.Internal("Gagal membuka kembali tahun buku.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "fiscal_year_reopen", "fiscal_year", &fiscalYearID, nil, map[string]any{"status": "closed"}, map[string]any{"status": "open"}, reason, meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	return tx.Commit(ctx)
}
