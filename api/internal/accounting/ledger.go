package accounting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// ControlAccountTypes lists account types managed by sub-ledgers and blocked from manual journals (AC-38, FIN-01).
var ControlAccountTypes = map[string]bool{
	"receivable":       true,
	"payable":          true,
	"advance_customer": true,
	"advance_supplier": true,
	"stock":            true,
	"stock_transit":    true,
	"grni":             true,
}

// partyRequiredAccountTypes lists account types that require party_id on every journal line.
var partyRequiredAccountTypes = map[string]bool{
	"receivable":       true,
	"payable":          true,
	"advance_customer": true,
	"advance_supplier": true,
}

// Service implements accounting domain logic (FIN-01..04, FIN-14, FIN-22, FIN-23, RPT-09, RPT-12).
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs an accounting Service backed by the given connection pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// JournalLineInput describes a single line to post into journal_line.
type JournalLineInput struct {
	AccountID      string          `json:"accountId"`
	BranchID       string          `json:"branchId"`
	PartyID        string          `json:"partyId,omitempty"`
	DepartmentID   string          `json:"departmentId,omitempty"`
	ProjectID      string          `json:"projectId,omitempty"`
	Currency       string          `json:"currency,omitempty"`
	ExchangeRate   string          `json:"exchangeRate,omitempty"`
	AmountCurrency string          `json:"amountCurrency,omitempty"`
	Debit          decimal.Decimal `json:"debit"`
	Credit         decimal.Decimal `json:"credit"`
	Memo           string          `json:"memo,omitempty"`
}

// PostJournalInput describes a balanced journal posting request (INV-T01, INV-T13).
type PostJournalInput struct {
	DocType       string             `json:"docType"`
	DefaultPrefix string             `json:"defaultPrefix,omitempty"`
	BranchID      string             `json:"branchId"`
	PostingDate   string             `json:"postingDate"`
	SourceType    string             `json:"sourceType"`
	SourceID      string             `json:"sourceId"`
	Purpose       string             `json:"purpose"` // e.g. 'post', 'reverse'
	IsOpening     bool               `json:"isOpening"`
	IsClosing     bool               `json:"isClosing"`
	IsManual      bool               `json:"isManual"`
	ReversesID    string             `json:"reversesId,omitempty"`
	Memo          string             `json:"memo,omitempty"`
	Lines         []JournalLineInput `json:"lines"`
}

// OpenItemInput describes a single append-only open_item_entry row (FIN-22).
type OpenItemInput struct {
	Kind           string
	PartyID        string
	AccountID      string
	BranchID       string
	SourceType     string
	SourceID       string
	TargetType     string
	TargetID       string
	ScheduleID     string
	Currency       string
	ExchangeRate   string
	AmountCurrency decimal.Decimal
	Amount         decimal.Decimal
	PostingDate    string
	DueDate        string
	JournalEntryID string
	ReversesID     string
}

// OpenItemEntry represents a stored row in open_item_entry.
type OpenItemEntry struct {
	ID              string    `json:"id"`
	Kind            string    `json:"kind"`
	PartyID         string    `json:"partyId"`
	PartyCode       string    `json:"partyCode,omitempty"`
	PartyName       string    `json:"partyName,omitempty"`
	AccountID       string    `json:"accountId"`
	AccountCode     string    `json:"accountCode,omitempty"`
	AccountName     string    `json:"accountName,omitempty"`
	BranchID        string    `json:"branchId"`
	BranchCode      string    `json:"branchCode,omitempty"`
	SourceType      string    `json:"sourceType"`
	SourceID        string    `json:"sourceId"`
	SourceDocNumber string    `json:"sourceDocNumber"`
	TargetType      string    `json:"targetType"`
	TargetID        string    `json:"targetId"`
	TargetDocNumber string    `json:"targetDocNumber"`
	ScheduleID      *string   `json:"scheduleId"`
	Currency        string    `json:"currency"`
	ExchangeRate    string    `json:"exchangeRate"`
	AmountCurrency  string    `json:"amountCurrency"`
	Amount          string    `json:"amount"`
	PostingDate     string    `json:"postingDate"`
	DueDate         *string   `json:"dueDate"`
	JournalEntryID  string    `json:"journalEntryId"`
	ReversesID      *string   `json:"reversesId"`
	CreatedBy       string    `json:"createdBy"`
	CreatedAt       time.Time `json:"createdAt"`
}

// OpenItemFilter filters open_item_entry queries.
type OpenItemFilter struct {
	Kind       string
	PartyID    string
	AccountID  string
	BranchID   string
	TargetType string
	TargetID   string
	FromDate   string
	ToDate     string
	Limit      int
	Offset     int
}

type accountMeta struct {
	ID          string
	Code        string
	Name        string
	RootType    string
	AccountType string
	IsGroup     bool
	Active      bool
	Frozen      bool
}

// IsControlAccountType returns true if the account type is restricted from manual journals.
func IsControlAccountType(accountType string) bool {
	return ControlAccountTypes[strings.TrimSpace(accountType)]
}

// IsPartyRequiredAccountType returns true if the account type requires a party_id on journal lines.
func IsPartyRequiredAccountType(accountType string) bool {
	return partyRequiredAccountTypes[strings.TrimSpace(accountType)]
}

// ValidateJournalBalance validates per-line D/C rules, total balance (INV-T01), and per-branch balance (INV-T13).
func ValidateJournalBalance(lines []JournalLineInput) error {
	if len(lines) < 2 {
		return shared.BadRequest("Jurnal harus memiliki minimal 2 baris.")
	}

	totalDebit := decimal.Zero
	totalCredit := decimal.Zero
	branchDebit := make(map[string]decimal.Decimal)
	branchCredit := make(map[string]decimal.Decimal)

	for i, line := range lines {
		lineNo := i + 1
		if strings.TrimSpace(line.AccountID) == "" {
			return shared.BadRequest(fmt.Sprintf("Baris %d: akun wajib dipilih.", lineNo))
		}
		if strings.TrimSpace(line.BranchID) == "" {
			return shared.BadRequest(fmt.Sprintf("Baris %d: cabang wajib dipilih.", lineNo))
		}
		if line.Debit.IsNegative() || line.Credit.IsNegative() {
			return shared.BadRequest(fmt.Sprintf("Baris %d: debit dan kredit tidak boleh negatif.", lineNo))
		}
		hasDebit := line.Debit.IsPositive()
		hasCredit := line.Credit.IsPositive()
		if hasDebit == hasCredit {
			return shared.BadRequest(fmt.Sprintf("Baris %d: isi salah satu debit atau kredit lebih dari 0.", lineNo))
		}
		totalDebit = totalDebit.Add(line.Debit)
		totalCredit = totalCredit.Add(line.Credit)
		bID := strings.TrimSpace(line.BranchID)
		branchDebit[bID] = branchDebit[bID].Add(line.Debit)
		branchCredit[bID] = branchCredit[bID].Add(line.Credit)
	}

	if !totalDebit.Equal(totalCredit) {
		return shared.BadRequest(fmt.Sprintf(
			"Jurnal tidak seimbang: total debit %s <> total kredit %s (INV-T01).",
			shared.FormatMoney(totalDebit), shared.FormatMoney(totalCredit),
		))
	}

	branchIDs := make([]string, 0, len(branchDebit))
	for bID := range branchDebit {
		branchIDs = append(branchIDs, bID)
	}
	sort.Strings(branchIDs)
	for _, bID := range branchIDs {
		if !branchDebit[bID].Equal(branchCredit[bID]) {
			return shared.BadRequest(fmt.Sprintf(
				"Jurnal tidak seimbang pada cabang %s: debit %s <> kredit %s (INV-T13).",
				bID, shared.FormatMoney(branchDebit[bID]), shared.FormatMoney(branchCredit[bID]),
			))
		}
	}
	return nil
}

// NextDocNumberTx atomically increments doc_counter inside tx, inheriting prefix/padding/format
// or falling back to defaultPrefix when no counter exists yet for docType.
func NextDocNumberTx(ctx context.Context, tx pgx.Tx, docType, branchID, postingDate, defaultPrefix string) (string, error) {
	docType = strings.ToUpper(strings.TrimSpace(docType))
	if docType == "" {
		return "", shared.BadRequest("Tipe dokumen penomoran wajib diisi.")
	}
	periodKey := "0000"
	if len(postingDate) >= 7 {
		periodKey = postingDate[2:4] + postingDate[5:7]
	}

	var series string
	if err := tx.QueryRow(ctx, `SELECT doc_series FROM branch WHERE id = $1`, branchID).Scan(&series); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", shared.NotFound("Cabang tidak ditemukan untuk penomoran.")
		}
		return "", shared.Internal("Gagal membaca seri cabang.", err)
	}

	var (
		tmplPrefix  string
		tmplPadding int
		tmplFormat  string
	)
	err := tx.QueryRow(ctx, `
		SELECT prefix, padding, format
		FROM doc_counter
		WHERE doc_type = $1
		ORDER BY (branch_id = $2) DESC, period DESC, updated_at DESC
		LIMIT 1
	`, docType, branchID).Scan(&tmplPrefix, &tmplPadding, &tmplFormat)
	if errors.Is(err, pgx.ErrNoRows) {
		tmplPrefix = strings.ToUpper(strings.TrimSpace(defaultPrefix))
		if tmplPrefix == "" {
			tmplPrefix = docType
		}
		tmplPadding = 4
		tmplFormat = "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}"
	} else if err != nil {
		return "", shared.Internal("Gagal membaca template penomoran.", err)
	}

	counterID := shared.NewID("ctr")
	_, err = tx.Exec(ctx, `
		INSERT INTO doc_counter (id, doc_type, branch_id, period, prefix, next_seq, padding, format)
		VALUES ($1, $2, $3, $4, $5, 1, $6, $7)
		ON CONFLICT (doc_type, branch_id, period) DO NOTHING
	`, counterID, docType, branchID, periodKey, tmplPrefix, tmplPadding, tmplFormat)
	if err != nil {
		return "", shared.Internal("Gagal menyiapkan counter penomoran.", err)
	}

	var (
		cID     string
		cPrefix string
		nextSeq int
		padding int
		format  string
	)
	err = tx.QueryRow(ctx, `
		SELECT id, prefix, next_seq, padding, format
		FROM doc_counter
		WHERE doc_type = $1 AND branch_id = $2 AND period = $3
		FOR UPDATE
	`, docType, branchID, periodKey).Scan(&cID, &cPrefix, &nextSeq, &padding, &format)
	if err != nil {
		return "", shared.Internal("Gagal mengunci counter penomoran.", err)
	}

	seqStr := fmt.Sprintf("%0*d", padding, nextSeq)
	num := strings.NewReplacer(
		"{PREFIX}", cPrefix,
		"{SERIES}", series,
		"{PERIOD}", periodKey,
		"{SEQ}", seqStr,
	).Replace(format)

	if _, err := tx.Exec(ctx, `UPDATE doc_counter SET next_seq = next_seq + 1, updated_at = now() WHERE id = $1`, cID); err != nil {
		return "", shared.Internal("Gagal menaikkan counter penomoran.", err)
	}
	return num, nil
}

// PostJournalTx validates and posts an append-only balanced journal inside the caller's transaction.
func PostJournalTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, in PostJournalInput, meta system.AuditMeta) (string, string, error) {
	if actor == nil {
		return "", "", shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	in.PostingDate = strings.TrimSpace(in.PostingDate)
	if in.PostingDate == "" {
		return "", "", shared.BadRequest("Tanggal posting wajib diisi.")
	}
	in.DocType = strings.ToUpper(strings.TrimSpace(in.DocType))
	if in.DocType == "" {
		in.DocType = "JE"
	}
	in.Purpose = strings.TrimSpace(in.Purpose)
	if in.Purpose == "" {
		in.Purpose = "post"
	}
	in.SourceType = strings.TrimSpace(in.SourceType)
	in.SourceID = strings.TrimSpace(in.SourceID)
	if in.SourceType == "" || in.SourceID == "" {
		return "", "", shared.BadRequest("Sumber jurnal wajib diisi.")
	}
	in.BranchID = strings.TrimSpace(in.BranchID)
	if in.BranchID == "" {
		return "", "", shared.BadRequest("Cabang utama jurnal wajib diisi.")
	}

	// 1. Validate posting period is open (BR-09, INV-T09).
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, in.PostingDate)
	if err != nil {
		return "", "", err
	}

	// 2. Validate line D/C, total balance (INV-T01), and per-branch balance (INV-T13).
	if err := ValidateJournalBalance(in.Lines); err != nil {
		return "", "", err
	}

	// 3. Load and validate all referenced accounts.
	accIDSet := make(map[string]struct{}, len(in.Lines))
	accIDs := make([]string, 0, len(in.Lines))
	for _, line := range in.Lines {
		id := strings.TrimSpace(line.AccountID)
		if _, ok := accIDSet[id]; !ok {
			accIDSet[id] = struct{}{}
			accIDs = append(accIDs, id)
		}
	}
	sort.Strings(accIDs)

	accRows, err := tx.Query(ctx, `
		SELECT id, code, name, root_type, account_type, is_group, active, frozen
		FROM account
		WHERE id = ANY($1)
	`, accIDs)
	if err != nil {
		return "", "", shared.Internal("Gagal membaca daftar akun.", err)
	}
	accounts := make(map[string]accountMeta, len(accIDs))
	for accRows.Next() {
		var a accountMeta
		if err := accRows.Scan(&a.ID, &a.Code, &a.Name, &a.RootType, &a.AccountType, &a.IsGroup, &a.Active, &a.Frozen); err != nil {
			accRows.Close()
			return "", "", shared.Internal("Gagal memindai akun.", err)
		}
		accounts[a.ID] = a
	}
	accRows.Close()
	if err := accRows.Err(); err != nil {
		return "", "", shared.Internal("Gagal membaca akun.", err)
	}

	for i, line := range in.Lines {
		lineNo := i + 1
		a, ok := accounts[strings.TrimSpace(line.AccountID)]
		if !ok {
			return "", "", shared.BadRequest(fmt.Sprintf("Baris %d: akun tidak ditemukan.", lineNo))
		}
		if !a.Active {
			return "", "", shared.Conflict(fmt.Sprintf("Baris %d: akun %s - %s tidak aktif.", lineNo, a.Code, a.Name))
		}
		if a.Frozen {
			return "", "", shared.Conflict(fmt.Sprintf("Baris %d: akun %s - %s sedang dibekukan.", lineNo, a.Code, a.Name))
		}
		if a.IsGroup {
			return "", "", shared.BadRequest(fmt.Sprintf("Baris %d: akun induk %s - %s tidak boleh diposting langsung.", lineNo, a.Code, a.Name))
		}
		if in.IsManual && IsControlAccountType(a.AccountType) {
			return "", "", shared.BadRequest(fmt.Sprintf("Baris %d: akun kontrol %s (%s) tidak boleh diposting melalui jurnal manual (AC-38).", lineNo, a.Code, a.AccountType))
		}
		if IsPartyRequiredAccountType(a.AccountType) && strings.TrimSpace(line.PartyID) == "" {
			return "", "", shared.BadRequest(fmt.Sprintf("Baris %d: akun %s (%s) wajib memiliki pihak (pelanggan/pemasok).", lineNo, a.Code, a.AccountType))
		}
	}

	if err := enforceBudgetsTx(ctx, tx, in); err != nil {
		return "", "", err
	}

	// 4. Allocate sequential document number inside tx.
	defaultPrefix := strings.TrimSpace(in.DefaultPrefix)
	if defaultPrefix == "" {
		defaultPrefix = in.DocType
	}
	number, err := NextDocNumberTx(ctx, tx, in.DocType, in.BranchID, in.PostingDate, defaultPrefix)
	if err != nil {
		return "", "", err
	}

	// 5. Insert journal_entry.
	entryID := shared.NewID("je")
	_, err = tx.Exec(ctx, `
		INSERT INTO journal_entry (
			id, number, posting_date, period_id, source_type, source_id, purpose,
			is_opening, is_closing, reverses_id, memo, created_by
		) VALUES ($1, $2, $3::date, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, entryID, number, in.PostingDate, periodID, in.SourceType, in.SourceID, in.Purpose,
		in.IsOpening, in.IsClosing, emptyToNil(in.ReversesID), emptyToNil(in.Memo), actor.ID)
	if err != nil {
		return "", "", shared.Internal("Gagal menyimpan header jurnal.", err)
	}

	// 6. Insert journal_line rows.
	totalAmount := decimal.Zero
	for i, line := range in.Lines {
		lineID := shared.NewID("jl")
		currency := strings.ToUpper(strings.TrimSpace(line.Currency))
		if currency == "" {
			currency = "IDR"
		}
		exRate := strings.TrimSpace(line.ExchangeRate)
		if exRate == "" {
			exRate = "1.00000000"
		}
		amtCurr := strings.TrimSpace(line.AmountCurrency)
		if amtCurr == "" {
			if line.Debit.IsPositive() {
				amtCurr = shared.FormatMoney(line.Debit)
			} else {
				amtCurr = shared.FormatMoney(line.Credit)
			}
		}
		if line.Debit.IsPositive() {
			totalAmount = totalAmount.Add(line.Debit)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO journal_line (
				id, entry_id, line_no, account_id, branch_id, party_id, department_id, project_id,
				currency, exchange_rate, amount_currency, debit, credit, memo
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric, $11::numeric, $12::numeric, $13::numeric, $14)
		`, lineID, entryID, i+1, strings.TrimSpace(line.AccountID), strings.TrimSpace(line.BranchID),
			emptyToNil(line.PartyID), emptyToNil(line.DepartmentID), emptyToNil(line.ProjectID),
			currency, exRate, amtCurr, shared.FormatMoney(line.Debit), shared.FormatMoney(line.Credit), emptyToNil(line.Memo))
		if err != nil {
			return "", "", shared.Internal("Gagal menyimpan baris jurnal.", err)
		}
	}

	// 7. Write audit log inside the same transaction.
	auditAfter := map[string]any{
		"id":          entryID,
		"number":      number,
		"postingDate": in.PostingDate,
		"periodId":    periodID,
		"sourceType":  in.SourceType,
		"sourceId":    in.SourceID,
		"purpose":     in.Purpose,
		"isOpening":   in.IsOpening,
		"isManual":    in.IsManual,
		"totalAmount": shared.FormatMoney(totalAmount),
		"lineCount":   len(in.Lines),
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "journal_entry_post", "journal_entry", &entryID, &in.BranchID, nil, auditAfter, in.Memo, meta); err != nil {
		return "", "", shared.Internal("Gagal mencatat audit posting jurnal.", err)
	}

	return entryID, number, nil
}

// PostOpenItemsTx inserts append-only open_item_entry rows inside the caller's transaction (FIN-22).
func PostOpenItemsTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, items []OpenItemInput) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	for i, it := range items {
		rowNo := i + 1
		kind := strings.TrimSpace(it.Kind)
		if kind != "receivable" && kind != "payable" && kind != "advance" {
			return shared.BadRequest(fmt.Sprintf("Baris open item %d: jenis tidak valid (%s).", rowNo, kind))
		}
		if strings.TrimSpace(it.PartyID) == "" || strings.TrimSpace(it.AccountID) == "" || strings.TrimSpace(it.BranchID) == "" {
			return shared.BadRequest(fmt.Sprintf("Baris open item %d: party, akun, dan cabang wajib diisi.", rowNo))
		}
		if strings.TrimSpace(it.SourceType) == "" || strings.TrimSpace(it.SourceID) == "" ||
			strings.TrimSpace(it.TargetType) == "" || strings.TrimSpace(it.TargetID) == "" ||
			strings.TrimSpace(it.JournalEntryID) == "" || strings.TrimSpace(it.PostingDate) == "" {
			return shared.BadRequest(fmt.Sprintf("Baris open item %d: referensi sumber, target, jurnal, dan tanggal posting wajib diisi.", rowNo))
		}
		currency := strings.ToUpper(strings.TrimSpace(it.Currency))
		if currency == "" {
			currency = "IDR"
		}
		exRate := strings.TrimSpace(it.ExchangeRate)
		if exRate == "" {
			exRate = "1.00000000"
		}
		amtCurr := it.AmountCurrency
		if amtCurr.IsZero() {
			amtCurr = it.Amount
		}
		id := shared.NewID("oi")
		_, err := tx.Exec(ctx, `
			INSERT INTO open_item_entry (
				id, kind, party_id, account_id, branch_id,
				source_type, source_id, target_type, target_id, schedule_id,
				currency, exchange_rate, amount_currency, amount,
				posting_date, due_date, journal_entry_id, reverses_id, created_by
			) VALUES (
				$1, $2, $3, $4, $5,
				$6, $7, $8, $9, $10,
				$11, $12::numeric, $13::numeric, $14::numeric,
				$15::date, $16::date, $17, $18, $19
			)
		`, id, kind, strings.TrimSpace(it.PartyID), strings.TrimSpace(it.AccountID), strings.TrimSpace(it.BranchID),
			strings.TrimSpace(it.SourceType), strings.TrimSpace(it.SourceID), strings.TrimSpace(it.TargetType), strings.TrimSpace(it.TargetID), emptyToNil(it.ScheduleID),
			currency, exRate, shared.FormatMoney(amtCurr), shared.FormatMoney(it.Amount),
			strings.TrimSpace(it.PostingDate), emptyToNil(it.DueDate), strings.TrimSpace(it.JournalEntryID), emptyToNil(it.ReversesID), actor.ID)
		if err != nil {
			return shared.Internal("Gagal menyimpan open item entry.", err)
		}
	}
	return nil
}

// ListOpenItems queries append-only open_item_entry rows scoped to actor branches (FIN-22).
func (s *Service) ListOpenItems(ctx context.Context, actor *auth.Actor, filter OpenItemFilter) ([]OpenItemEntry, int, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view", "invoices_payments:view"}, filter.BranchID); err != nil {
		return nil, 0, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	where := `WHERE oi.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2

	if filter.BranchID != "" {
		where += fmt.Sprintf(" AND oi.branch_id = $%d", idx)
		args = append(args, filter.BranchID)
		idx++
	}
	if filter.Kind != "" {
		where += fmt.Sprintf(" AND oi.kind = $%d", idx)
		args = append(args, filter.Kind)
		idx++
	}
	if filter.PartyID != "" {
		where += fmt.Sprintf(" AND oi.party_id = $%d", idx)
		args = append(args, filter.PartyID)
		idx++
	}
	if filter.AccountID != "" {
		where += fmt.Sprintf(" AND oi.account_id = $%d", idx)
		args = append(args, filter.AccountID)
		idx++
	}
	if filter.TargetType != "" {
		where += fmt.Sprintf(" AND oi.target_type = $%d", idx)
		args = append(args, filter.TargetType)
		idx++
	}
	if filter.TargetID != "" {
		where += fmt.Sprintf(" AND oi.target_id = $%d", idx)
		args = append(args, filter.TargetID)
		idx++
	}
	if filter.FromDate != "" {
		where += fmt.Sprintf(" AND oi.posting_date >= $%d::date", idx)
		args = append(args, filter.FromDate)
		idx++
	}
	if filter.ToDate != "" {
		where += fmt.Sprintf(" AND oi.posting_date <= $%d::date", idx)
		args = append(args, filter.ToDate)
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM open_item_entry oi "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung open item.", err)
	}

	args = append(args, limit, offset)
	query := fmt.Sprintf(`
		SELECT oi.id, oi.kind, oi.party_id, p.code, p.name, oi.account_id, a.code, a.name,
		       oi.branch_id, b.code, oi.source_type, oi.source_id,
		       COALESCE(ssi.doc_number, svb.number, scr.doc_number, scrr.doc_number, spay.number, scn.doc_number, sdn.number, soff.doc_number, sfo.number, sms.number, sbdw.number, ''),
		       oi.target_type, oi.target_id,
		       COALESCE(tsi.doc_number, tvb.number, tcr.doc_number, tpay.number, tcn.doc_number, tdn.number, tfo.number, tms.number, tbdw.number, ''),
		       oi.schedule_id, oi.currency, oi.exchange_rate::text, oi.amount_currency::text, oi.amount::text,
		       oi.posting_date::text, oi.due_date::text, oi.journal_entry_id, oi.reverses_id,
		       oi.created_by, oi.created_at
		FROM open_item_entry oi
		JOIN party p ON p.id = oi.party_id
		JOIN account a ON a.id = oi.account_id
		JOIN branch b ON b.id = oi.branch_id
		LEFT JOIN sales_invoice ssi ON oi.source_type IN ('sales_invoice','sales_invoice_cancel') AND ssi.id = oi.source_id
		LEFT JOIN vendor_bill svb ON oi.source_type IN ('vendor_bill','vendor_bill_cancel') AND svb.id = oi.source_id
		LEFT JOIN customer_receipt scr ON oi.source_type IN ('customer_receipt','customer_receipt_cancel') AND scr.id = oi.source_id
		LEFT JOIN customer_receipt_allocation scra ON oi.source_type = 'customer_receipt_release' AND scra.id = oi.source_id
		LEFT JOIN customer_receipt scrr ON scrr.id = scra.receipt_id
		LEFT JOIN payment spay ON oi.source_type IN ('payment','payment_cancel') AND spay.id = oi.source_id
		LEFT JOIN credit_note scn ON oi.source_type IN ('credit_note','credit_note_cancel','credit_note_alloc','credit_note_refund') AND scn.id = oi.source_id
		LEFT JOIN debit_note sdn ON oi.source_type IN ('debit_note','debit_note_cancel','debit_note_alloc','debit_note_refund') AND sdn.id = oi.source_id
		LEFT JOIN ar_ap_offset soff ON oi.source_type IN ('ar_ap_offset','ar_ap_offset_cancel') AND soff.id = oi.source_id
		LEFT JOIN finance_opening sfo ON oi.source_type = 'finance_opening' AND sfo.id = oi.source_id
		LEFT JOIN marketplace_settlement sms ON oi.source_type IN ('marketplace_settlement','marketplace_settlement_cancel') AND sms.id = oi.source_id
		LEFT JOIN bad_debt_writeoff sbdw ON oi.source_type IN ('bad_debt_writeoff','bad_debt_writeoff_cancel') AND sbdw.id = oi.source_id
		LEFT JOIN sales_invoice tsi ON oi.target_type = 'sales_invoice' AND tsi.id = oi.target_id
		LEFT JOIN vendor_bill tvb ON oi.target_type = 'vendor_bill' AND tvb.id = oi.target_id
		LEFT JOIN customer_receipt tcr ON oi.target_type = 'customer_receipt' AND tcr.id = oi.target_id
		LEFT JOIN payment tpay ON oi.target_type = 'payment' AND tpay.id = oi.target_id
		LEFT JOIN credit_note tcn ON oi.target_type = 'credit_note' AND tcn.id = oi.target_id
		LEFT JOIN debit_note tdn ON oi.target_type = 'debit_note' AND tdn.id = oi.target_id
		LEFT JOIN finance_opening tfo ON oi.target_type = 'finance_opening' AND tfo.id = oi.target_id
		LEFT JOIN marketplace_settlement tms ON oi.target_type = 'marketplace_settlement' AND tms.id = oi.target_id
		LEFT JOIN bad_debt_writeoff tbdw ON oi.target_type = 'bad_debt_writeoff' AND tbdw.id = oi.target_id
		%s
		ORDER BY oi.posting_date DESC, oi.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca open item.", err)
	}
	defer rows.Close()

	out := []OpenItemEntry{}
	for rows.Next() {
		var e OpenItemEntry
		if err := rows.Scan(
			&e.ID, &e.Kind, &e.PartyID, &e.PartyCode, &e.PartyName, &e.AccountID, &e.AccountCode, &e.AccountName,
			&e.BranchID, &e.BranchCode, &e.SourceType, &e.SourceID, &e.SourceDocNumber, &e.TargetType, &e.TargetID, &e.TargetDocNumber,
			&e.ScheduleID, &e.Currency, &e.ExchangeRate, &e.AmountCurrency, &e.Amount,
			&e.PostingDate, &e.DueDate, &e.JournalEntryID, &e.ReversesID,
			&e.CreatedBy, &e.CreatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai open item.", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, shared.Internal("Gagal membaca hasil open item.", err)
	}
	return out, total, nil
}

// --- Internal helpers ---

func emptyToNil(s string) *string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func strPtrOrNil(s string) *string {
	return emptyToNil(s)
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func hashRequest(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])
}

func claimIdempotencyTx(ctx context.Context, tx pgx.Tx, key, scope, actorID, reqHash string) (cached []byte, claimed bool, err error) {
	for attempt := 0; attempt < 2; attempt++ {
		tag, err := tx.Exec(ctx, `
			INSERT INTO idempotency_key (key, scope, actor_id, request_hash, status, expires_at)
			VALUES ($1, $2, $3, $4, 'processing', now() + interval '24 hours')
			ON CONFLICT (key) DO NOTHING
		`, key, scope, actorID, reqHash)
		if err != nil {
			return nil, false, shared.Internal("Gagal mengklaim idempotency key.", err)
		}
		if tag.RowsAffected() == 1 {
			return nil, true, nil
		}

		var existingScope, existingActorID, existingHash, existingStatus string
		var existingBody []byte
		err = tx.QueryRow(ctx, `
			SELECT scope, COALESCE(actor_id, ''), request_hash, status, response_body
			FROM idempotency_key
			WHERE key = $1
			FOR UPDATE
		`, key).Scan(&existingScope, &existingActorID, &existingHash, &existingStatus, &existingBody)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, false, shared.Internal("Gagal memeriksa idempotency key.", err)
		}
		if existingScope != scope || existingActorID != actorID || existingHash != reqHash {
			return nil, false, shared.Conflict("Idempotency-Key sudah digunakan untuk permintaan atau pengguna berbeda.")
		}
		if existingStatus == "completed" {
			return existingBody, false, nil
		}
		return nil, false, shared.Conflict("Permintaan dengan Idempotency-Key ini sedang diproses.")
	}
	return nil, false, shared.Conflict("Gagal mengklaim Idempotency-Key karena konflik bersamaan. Silakan coba lagi.")
}

func completeIdempotencyTx(ctx context.Context, tx pgx.Tx, key string, responseCode int, body []byte) error {
	if _, err := tx.Exec(ctx, `
		UPDATE idempotency_key
		SET status = 'completed', response_code = $2, response_body = $3
		WHERE key = $1
	`, key, responseCode, body); err != nil {
		return shared.Internal("Gagal menyimpan hasil idempotency key.", err)
	}
	return nil
}
