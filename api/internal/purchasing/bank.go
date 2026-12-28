package purchasing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// --- Bank accounts (FIN-05) ---

type BankAccount struct {
	ID            string    `json:"id"`
	BranchID      string    `json:"branchId"`
	BranchName    string    `json:"branchName,omitempty"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	AccountID     string    `json:"accountId"`
	AccountCode   string    `json:"accountCode,omitempty"`
	AccountName   string    `json:"accountName,omitempty"`
	BankName      *string   `json:"bankName"`
	AccountNumber *string   `json:"accountNumber"`
	Active        bool      `json:"active"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type BankAccountInput struct {
	BranchID      string `json:"branchId"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	AccountID     string `json:"accountId"`
	BankName      string `json:"bankName"`
	AccountNumber string `json:"accountNumber"`
	Active        *bool  `json:"active"`
}

func (s *Service) ListBankAccounts(ctx context.Context, actor *auth.Actor, branchID string) ([]BankAccount, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:view", "accounting:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT b.id, b.branch_id, COALESCE(br.name, ''), b.code, b.name, b.account_id, COALESCE(a.code, ''), COALESCE(a.name, ''),
			b.bank_name, b.account_number, b.active, b.created_at, b.updated_at
		FROM bank_account b
		LEFT JOIN branch br ON br.id = b.branch_id
		LEFT JOIN account a ON a.id = b.account_id
		WHERE ($1 = '' OR b.branch_id = $1)
		ORDER BY b.code
	`, strings.TrimSpace(branchID))
	if err != nil {
		return nil, shared.Internal("Gagal membaca rekening kas/bank.", err)
	}
	defer rows.Close()
	out := []BankAccount{}
	for rows.Next() {
		var b BankAccount
		if err := rows.Scan(&b.ID, &b.BranchID, &b.BranchName, &b.Code, &b.Name, &b.AccountID, &b.AccountCode, &b.AccountName,
			&b.BankName, &b.AccountNumber, &b.Active, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai rekening kas/bank.", err)
		}
		if !actor.HasBranch(b.BranchID) {
			continue
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func validateCashBankAccountTx(ctx context.Context, tx pgx.Tx, accountID string) error {
	if strings.TrimSpace(accountID) == "" {
		return shared.BadRequest("Akun kas/bank wajib dipilih.")
	}
	var accType string
	var active, frozen, isGroup bool
	err := tx.QueryRow(ctx, `SELECT account_type, active, frozen, is_group FROM account WHERE id = $1`, accountID).Scan(&accType, &active, &frozen, &isGroup)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.BadRequest("Akun kas/bank tidak ditemukan.")
	}
	if err != nil {
		return shared.Internal("Gagal membaca akun kas/bank.", err)
	}
	if accType != "cash" && accType != "bank" {
		return shared.BadRequest("Akun rekening harus bertipe kas atau bank.")
	}
	if !active || frozen || isGroup {
		return shared.Conflict("Akun kas/bank tidak aktif, dibekukan, atau akun induk.")
	}
	return nil
}

func (s *Service) CreateBankAccount(ctx context.Context, actor *auth.Actor, in BankAccountInput, meta system.AuditMeta) (*BankAccount, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	code, name := strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	if code == "" || name == "" || strings.TrimSpace(in.BranchID) == "" {
		return nil, shared.BadRequest("Kode, nama, dan cabang rekening wajib diisi.")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := validateCashBankAccountTx(ctx, tx, in.AccountID); err != nil {
		return nil, err
	}
	id := shared.NewID("bank")
	if _, err := tx.Exec(ctx, `
		INSERT INTO bank_account (id, branch_id, code, name, account_id, bank_name, account_number, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, id, in.BranchID, code, name, in.AccountID, strPtr(in.BankName), strPtr(in.AccountNumber), active); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode rekening sudah digunakan.")
		}
		return nil, shared.Internal("Gagal menyimpan rekening kas/bank.", err)
	}
	out, err := s.loadBankAccountTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "bank_account_create", "bank_account", out.ID, out.BranchID, nil, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit rekening kas/bank.", err)
	}
	return out, nil
}

func (s *Service) UpdateBankAccount(ctx context.Context, actor *auth.Actor, id string, in BankAccountInput, meta system.AuditMeta) (*BankAccount, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	before, err := s.loadBankAccountTx(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Rekening kas/bank tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", before.BranchID); err != nil {
		return nil, err
	}
	name := before.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	accountID := before.AccountID
	if strings.TrimSpace(in.AccountID) != "" && in.AccountID != before.AccountID {
		if err := validateCashBankAccountTx(ctx, tx, in.AccountID); err != nil {
			return nil, err
		}
		accountID = in.AccountID
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}
	bankName := before.BankName
	if in.BankName != "" {
		bankName = strPtr(in.BankName)
	}
	accNo := before.AccountNumber
	if in.AccountNumber != "" {
		accNo = strPtr(in.AccountNumber)
	}
	if _, err := tx.Exec(ctx, `UPDATE bank_account SET name = $2, account_id = $3, bank_name = $4, account_number = $5, active = $6, updated_at = now() WHERE id = $1`,
		id, name, accountID, bankName, accNo, active); err != nil {
		return nil, shared.Internal("Gagal memperbarui rekening kas/bank.", err)
	}
	after, err := s.loadBankAccountTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "bank_account_update", "bank_account", after.ID, after.BranchID, before, after, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit rekening kas/bank.", err)
	}
	return after, nil
}

func (s *Service) loadBankAccountTx(ctx context.Context, tx pgx.Tx, id string) (*BankAccount, error) {
	var b BankAccount
	err := tx.QueryRow(ctx, `
		SELECT b.id, b.branch_id, COALESCE(br.name, ''), b.code, b.name, b.account_id, COALESCE(a.code, ''), COALESCE(a.name, ''),
			b.bank_name, b.account_number, b.active, b.created_at, b.updated_at
		FROM bank_account b
		LEFT JOIN branch br ON br.id = b.branch_id
		LEFT JOIN account a ON a.id = b.account_id
		WHERE b.id = $1
	`, id).Scan(&b.ID, &b.BranchID, &b.BranchName, &b.Code, &b.Name, &b.AccountID, &b.AccountCode, &b.AccountName,
		&b.BankName, &b.AccountNumber, &b.Active, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func bankAccountLegTx(ctx context.Context, tx pgx.Tx, bankAccountID, branchID string) (accountID, branch string, err error) {
	var accID, br string
	err = tx.QueryRow(ctx, `SELECT account_id, branch_id FROM bank_account WHERE id = $1 AND active = true`, bankAccountID).Scan(&accID, &br)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", shared.BadRequest("Rekening kas/bank tidak ditemukan atau tidak aktif.")
	}
	if err != nil {
		return "", "", shared.Internal("Gagal membaca rekening kas/bank.", err)
	}
	if branchID != "" && br != branchID {
		return "", "", shared.BadRequest("Rekening kas/bank bukan milik cabang dokumen.")
	}
	return accID, br, nil
}

// --- Cash transfer (FIN-05) ---

type CashTransfer struct {
	ID                  string  `json:"id"`
	Number              *string `json:"number"`
	BranchID            string  `json:"branchId"`
	DocDate             string  `json:"docDate"`
	PostingDate         string  `json:"postingDate"`
	FromBankAccountID   string  `json:"fromBankAccountId"`
	FromBankAccountName string  `json:"fromBankAccountName,omitempty"`
	ToBankAccountID     string  `json:"toBankAccountId"`
	ToBankAccountName   string  `json:"toBankAccountName,omitempty"`
	Amount              string  `json:"amount"`
	Fee                 string  `json:"fee"`
	FeeAccountID        *string `json:"feeAccountId"`
	FeeAccountName      string  `json:"feeAccountName,omitempty"`
	Description         *string `json:"description"`
	Status              string  `json:"status"`
	Version             int     `json:"version"`
	PeriodID            *string `json:"periodId"`
	CancelReason        *string `json:"cancelReason"`
	CreatedBy           string  `json:"createdBy"`
	CreatedAt           string  `json:"createdAt"`
	UpdatedAt           string  `json:"updatedAt"`
}

type CashTransferInput struct {
	Version           int    `json:"version"`
	BranchID          string `json:"branchId"`
	DocDate           string `json:"docDate"`
	PostingDate       string `json:"postingDate"`
	FromBankAccountID string `json:"fromBankAccountId"`
	ToBankAccountID   string `json:"toBankAccountId"`
	Amount            string `json:"amount"`
	Fee               string `json:"fee"`
	FeeAccountID      string `json:"feeAccountId"`
	Description       string `json:"description"`
}

const cashTransferCols = `ct.id, ct.number, ct.branch_id, ct.doc_date::text, ct.posting_date::text,
	ct.from_bank_account_id, COALESCE(fba.name, ''), ct.to_bank_account_id, COALESCE(tba.name, ''),
	ct.amount::text, ct.fee::text, ct.fee_account_id, COALESCE(fa.name, ''), ct.description,
	ct.status, ct.version, ct.period_id, ct.cancel_reason, ct.created_by, ct.created_at::text, ct.updated_at::text`

const cashTransferFrom = `FROM cash_transfer ct
	LEFT JOIN bank_account fba ON fba.id = ct.from_bank_account_id
	LEFT JOIN bank_account tba ON tba.id = ct.to_bank_account_id
	LEFT JOIN account fa ON fa.id = ct.fee_account_id`

func scanCashTransfer(row pgx.Row) (*CashTransfer, error) {
	var d CashTransfer
	err := row.Scan(&d.ID, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate,
		&d.FromBankAccountID, &d.FromBankAccountName, &d.ToBankAccountID, &d.ToBankAccountName,
		&d.Amount, &d.Fee, &d.FeeAccountID, &d.FeeAccountName, &d.Description,
		&d.Status, &d.Version, &d.PeriodID, &d.CancelReason, &d.CreatedBy, &d.CreatedAt, &d.UpdatedAt)
	return &d, err
}

func (s *Service) ListCashTransfers(ctx context.Context, actor *auth.Actor, branchID string, limit, offset int) ([]CashTransfer, int, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	rows, err := s.pool.Query(ctx, `SELECT `+cashTransferCols+`, count(*) OVER() `+cashTransferFrom+` WHERE ($1 = '' OR ct.branch_id = $1) ORDER BY ct.created_at DESC, ct.id DESC LIMIT $2 OFFSET $3`, strings.TrimSpace(branchID), limit, offset)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca transfer kas/bank.", err)
	}
	defer rows.Close()
	out := []CashTransfer{}
	total := 0
	for rows.Next() {
		var d CashTransfer
		var c int
		if err := rows.Scan(&d.ID, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate,
			&d.FromBankAccountID, &d.FromBankAccountName, &d.ToBankAccountID, &d.ToBankAccountName,
			&d.Amount, &d.Fee, &d.FeeAccountID, &d.FeeAccountName, &d.Description,
			&d.Status, &d.Version, &d.PeriodID, &d.CancelReason, &d.CreatedBy, &d.CreatedAt, &d.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai transfer kas/bank.", err)
		}
		total = c
		if actor.HasBranch(d.BranchID) {
			out = append(out, d)
		}
	}
	return out, total, rows.Err()
}

func (s *Service) GetCashTransfer(ctx context.Context, actor *auth.Actor, id string) (*CashTransfer, error) {
	d, err := scanCashTransfer(s.pool.QueryRow(ctx, `SELECT `+cashTransferCols+` `+cashTransferFrom+` WHERE ct.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Transfer kas/bank tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca transfer kas/bank.", err)
	}
	if err := auth.Authorize(actor, "invoices_payments:view", d.BranchID); err != nil {
		return nil, err
	}
	return d, nil
}

func validateCashTransferInput(in *CashTransferInput) error {
	if strings.TrimSpace(in.BranchID) == "" {
		return shared.BadRequest("Cabang wajib diisi.")
	}
	if strings.TrimSpace(in.FromBankAccountID) == "" || strings.TrimSpace(in.ToBankAccountID) == "" {
		return shared.BadRequest("Rekening asal dan tujuan wajib diisi.")
	}
	if in.FromBankAccountID == in.ToBankAccountID {
		return shared.BadRequest("Rekening asal dan tujuan tidak boleh sama.")
	}
	amt, err := shared.ParseMoney(in.Amount)
	if err != nil || !amt.IsPositive() {
		return shared.BadRequest("Nominal transfer harus lebih dari 0.")
	}
	if strings.TrimSpace(in.Fee) != "" {
		fee, err := shared.ParseMoney(in.Fee)
		if err != nil || fee.IsNegative() {
			return shared.BadRequest("Biaya transfer tidak valid.")
		}
	}
	return nil
}

func (s *Service) CreateCashTransfer(ctx context.Context, actor *auth.Actor, in CashTransferInput, meta system.AuditMeta) (*CashTransfer, error) {
	if err := validateCashTransferInput(&in); err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	postingDate := in.PostingDate
	if strings.TrimSpace(postingDate) == "" {
		postingDate = docDate
	}
	amt, _ := shared.ParseMoney(in.Amount)
	fee := decimal.Zero
	if strings.TrimSpace(in.Fee) != "" {
		fee, _ = shared.ParseMoney(in.Fee)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, _, err := bankAccountLegTx(ctx, tx, in.FromBankAccountID, in.BranchID); err != nil {
		return nil, err
	}
	if _, _, err := bankAccountLegTx(ctx, tx, in.ToBankAccountID, in.BranchID); err != nil {
		return nil, err
	}
	if fee.IsPositive() && strings.TrimSpace(in.FeeAccountID) == "" {
		return nil, shared.BadRequest("Akun beban biaya transfer wajib diisi bila ada biaya.")
	}
	id := shared.NewID("ctr")
	if _, err := tx.Exec(ctx, `
		INSERT INTO cash_transfer (id, branch_id, doc_date, posting_date, from_bank_account_id, to_bank_account_id, amount, fee, fee_account_id, description, status, version, created_by)
		VALUES ($1, $2, $3::date, $4::date, $5, $6, $7::numeric, $8::numeric, $9, $10, 'draft', 1, $11)
	`, id, in.BranchID, docDate, postingDate, in.FromBankAccountID, in.ToBankAccountID, shared.FormatMoney(amt), shared.FormatMoney(fee), strPtr(in.FeeAccountID), strPtr(in.Description), actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat transfer kas/bank.", err)
	}
	out, err := scanCashTransfer(tx.QueryRow(ctx, `SELECT `+cashTransferCols+` `+cashTransferFrom+` WHERE ct.id = $1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca transfer kas/bank.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "cash_transfer_create", "cash_transfer", out.ID, out.BranchID, nil, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit transfer kas/bank.", err)
	}
	return out, nil
}

func (s *Service) UpdateCashTransfer(ctx context.Context, actor *auth.Actor, id string, in CashTransferInput, meta system.AuditMeta) (*CashTransfer, error) {
	in.BranchID = ""
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	prev, err := scanCashTransfer(tx.QueryRow(ctx, `SELECT `+cashTransferCols+` `+cashTransferFrom+` WHERE ct.id = $1 FOR UPDATE OF ct`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Transfer kas/bank tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci transfer kas/bank.", err)
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diubah.")
	}
	in.BranchID = prev.BranchID
	if strings.TrimSpace(in.FromBankAccountID) == "" {
		in.FromBankAccountID = prev.FromBankAccountID
	}
	if strings.TrimSpace(in.ToBankAccountID) == "" {
		in.ToBankAccountID = prev.ToBankAccountID
	}
	if strings.TrimSpace(in.Amount) == "" {
		in.Amount = prev.Amount
	}
	if strings.TrimSpace(in.Fee) == "" {
		in.Fee = prev.Fee
	}
	if err := validateCashTransferInput(&in); err != nil {
		return nil, err
	}
	docDate := prev.DocDate
	if strings.TrimSpace(in.DocDate) != "" {
		docDate = strings.TrimSpace(in.DocDate)
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	if _, _, err := bankAccountLegTx(ctx, tx, in.FromBankAccountID, prev.BranchID); err != nil {
		return nil, err
	}
	if _, _, err := bankAccountLegTx(ctx, tx, in.ToBankAccountID, prev.BranchID); err != nil {
		return nil, err
	}
	amt, _ := shared.ParseMoney(in.Amount)
	fee, _ := shared.ParseMoney(defaultMoney(in.Fee))
	feeAcc := in.FeeAccountID
	if feeAcc == "" {
		feeAcc = deref(prev.FeeAccountID)
	}
	if fee.IsPositive() && strings.TrimSpace(feeAcc) == "" {
		return nil, shared.BadRequest("Akun beban biaya transfer wajib diisi bila ada biaya.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE cash_transfer SET doc_date = $2::date, posting_date = $3::date, from_bank_account_id = $4, to_bank_account_id = $5,
			amount = $6::numeric, fee = $7::numeric, fee_account_id = $8, description = $9, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, postingDate, in.FromBankAccountID, in.ToBankAccountID, shared.FormatMoney(amt), shared.FormatMoney(fee), strPtr(feeAcc), strPtr(in.Description)); err != nil {
		return nil, shared.Internal("Gagal memperbarui transfer kas/bank.", err)
	}
	out, err := scanCashTransfer(tx.QueryRow(ctx, `SELECT `+cashTransferCols+` `+cashTransferFrom+` WHERE ct.id = $1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca transfer kas/bank.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "cash_transfer_update", "cash_transfer", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit transfer kas/bank.", err)
	}
	return out, nil
}

func (s *Service) SubmitCashTransfer(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*CashTransfer, error) {
	prev, err := s.GetCashTransfer(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	if err := submitGeneric(ctx, s, actor, "cash_transfer", id, version, prev.BranchID, prev.Amount, meta); err != nil {
		return nil, err
	}
	return s.GetCashTransfer(ctx, actor, id)
}

func (s *Service) PostCashTransfer(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*CashTransfer, error) {
	prev, err := s.GetCashTransfer(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:post", prev.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if idempotencyKey = strings.TrimSpace(idempotencyKey); idempotencyKey != "" {
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "cash_transfer_post", actor.ID, hashRequest("cash_transfer_post", id, itoa(version)))
		if err != nil {
			return nil, err
		}
		if !claimed {
			var out CashTransfer
			if err := json.Unmarshal(cached, &out); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &out, nil
		}
	}
	d, err := scanCashTransfer(tx.QueryRow(ctx, `SELECT `+cashTransferCols+` `+cashTransferFrom+` WHERE ct.id = $1 FOR UPDATE OF ct`, id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci transfer kas/bank.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status != "draft" && d.Status != "approved" {
		return nil, shared.Conflict("Dokumen tidak dapat diposting pada status saat ini.")
	}
	if err := requireApprovalTx(ctx, tx, "cash_transfer", d.BranchID, d.Status, mustDec(d.Amount)); err != nil {
		return nil, err
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, d.PostingDate)
	if err != nil {
		return nil, err
	}
	fromAcc, _, err := bankAccountLegTx(ctx, tx, d.FromBankAccountID, d.BranchID)
	if err != nil {
		return nil, err
	}
	toAcc, _, err := bankAccountLegTx(ctx, tx, d.ToBankAccountID, d.BranchID)
	if err != nil {
		return nil, err
	}
	amt, _ := decimal.NewFromString(d.Amount)
	fee, _ := decimal.NewFromString(d.Fee)
	lines := []accounting.JournalLineInput{
		jLine(toAcc, d.BranchID, "", amt, decimal.Zero, "Transfer masuk"),
		jLine(fromAcc, d.BranchID, "", decimal.Zero, amt, "Transfer keluar"),
	}
	if fee.IsPositive() {
		if err := validatePostingAccountTx(ctx, tx, deref(d.FeeAccountID), "Akun biaya transfer"); err != nil {
			return nil, err
		}
		lines = append(lines,
			jLine(deref(d.FeeAccountID), d.BranchID, "", fee, decimal.Zero, "Biaya transfer"),
			jLine(fromAcc, d.BranchID, "", decimal.Zero, fee, "Biaya transfer"),
		)
	}
	number, err := system.NextDocNumberTx(ctx, tx, "CASH_TRANSFER", d.BranchID, d.PostingDate)
	if err != nil {
		return nil, err
	}
	if _, _, err := postJournalTx(ctx, tx, actor, "CT", "CT", d.BranchID, d.PostingDate, "cash_transfer", d.ID, "post", "Transfer kas/bank "+number, lines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE cash_transfer SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui transfer kas/bank.", err)
	}
	out, err := scanCashTransfer(tx.QueryRow(ctx, `SELECT `+cashTransferCols+` `+cashTransferFrom+` WHERE ct.id = $1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca transfer kas/bank.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "cash_transfer_post", "cash_transfer", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit transfer kas/bank.", err)
	}
	return out, nil
}

func (s *Service) CancelCashTransfer(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*CashTransfer, error) {
	prev, err := s.GetCashTransfer(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := scanCashTransfer(tx.QueryRow(ctx, `SELECT `+cashTransferCols+` `+cashTransferFrom+` WHERE ct.id = $1 FOR UPDATE OF ct`, id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci transfer kas/bank.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status == "posted" {
		if err := reverseBySourceTx(ctx, tx, actor, "cash_transfer", d.ID, d.PostingDate, "Pembatalan transfer kas/bank", meta); err != nil {
			return nil, err
		}
	} else if d.Status != "draft" && d.Status != "pending_approval" && d.Status != "approved" {
		return nil, shared.Conflict("Dokumen tidak dapat dibatalkan pada status saat ini.")
	}
	if err := expirePendingApprovalsTx(ctx, tx, "cash_transfer", d.ID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE cash_transfer SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan transfer kas/bank.", err)
	}
	out, err := scanCashTransfer(tx.QueryRow(ctx, `SELECT `+cashTransferCols+` `+cashTransferFrom+` WHERE ct.id = $1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca transfer kas/bank.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "cash_transfer_cancel", "cash_transfer", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan transfer kas/bank.", err)
	}
	return out, nil
}

// --- Cash transaction (FIN-05: terima / bayar) ---

type CashTransaction struct {
	ID                string  `json:"id"`
	Number            *string `json:"number"`
	BranchID          string  `json:"branchId"`
	DocDate           string  `json:"docDate"`
	PostingDate       string  `json:"postingDate"`
	BankAccountID     string  `json:"bankAccountId"`
	BankAccountName   string  `json:"bankAccountName,omitempty"`
	Direction         string  `json:"direction"`
	Amount            string  `json:"amount"`
	OffsetAccountID   string  `json:"offsetAccountId"`
	OffsetAccountName string  `json:"offsetAccountName,omitempty"`
	PartyID           *string `json:"partyId"`
	PartyName         string  `json:"partyName,omitempty"`
	Description       string  `json:"description"`
	Reference         *string `json:"reference"`
	Status            string  `json:"status"`
	Version           int     `json:"version"`
	PeriodID          *string `json:"periodId"`
	CancelReason      *string `json:"cancelReason"`
	CreatedBy         string  `json:"createdBy"`
	CreatedAt         string  `json:"createdAt"`
	UpdatedAt         string  `json:"updatedAt"`
}

type CashTransactionInput struct {
	Version         int    `json:"version"`
	BranchID        string `json:"branchId"`
	DocDate         string `json:"docDate"`
	PostingDate     string `json:"postingDate"`
	BankAccountID   string `json:"bankAccountId"`
	Direction       string `json:"direction"`
	Amount          string `json:"amount"`
	OffsetAccountID string `json:"offsetAccountId"`
	PartyID         string `json:"partyId"`
	Description     string `json:"description"`
	Reference       string `json:"reference"`
}

const cashTxCols = `cx.id, cx.number, cx.branch_id, cx.doc_date::text, cx.posting_date::text,
	cx.bank_account_id, COALESCE(ba.name, ''), cx.direction, cx.amount::text,
	cx.offset_account_id, COALESCE(oa.name, ''), cx.party_id, COALESCE(p.name, ''),
	cx.description, cx.reference, cx.status, cx.version, cx.period_id, cx.cancel_reason,
	cx.created_by, cx.created_at::text, cx.updated_at::text`

const cashTxFrom = `FROM cash_transaction cx
	LEFT JOIN bank_account ba ON ba.id = cx.bank_account_id
	LEFT JOIN account oa ON oa.id = cx.offset_account_id
	LEFT JOIN party p ON p.id = cx.party_id`

func scanCashTx(row pgx.Row) (*CashTransaction, error) {
	var d CashTransaction
	err := row.Scan(&d.ID, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate,
		&d.BankAccountID, &d.BankAccountName, &d.Direction, &d.Amount,
		&d.OffsetAccountID, &d.OffsetAccountName, &d.PartyID, &d.PartyName,
		&d.Description, &d.Reference, &d.Status, &d.Version, &d.PeriodID, &d.CancelReason,
		&d.CreatedBy, &d.CreatedAt, &d.UpdatedAt)
	return &d, err
}

func (s *Service) ListCashTransactions(ctx context.Context, actor *auth.Actor, branchID string, limit, offset int) ([]CashTransaction, int, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	rows, err := s.pool.Query(ctx, `SELECT `+cashTxCols+`, count(*) OVER() `+cashTxFrom+` WHERE ($1 = '' OR cx.branch_id = $1) ORDER BY cx.created_at DESC, cx.id DESC LIMIT $2 OFFSET $3`, strings.TrimSpace(branchID), limit, offset)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca transaksi kas/bank.", err)
	}
	defer rows.Close()
	out := []CashTransaction{}
	total := 0
	for rows.Next() {
		var d CashTransaction
		var c int
		if err := rows.Scan(&d.ID, &d.Number, &d.BranchID, &d.DocDate, &d.PostingDate,
			&d.BankAccountID, &d.BankAccountName, &d.Direction, &d.Amount,
			&d.OffsetAccountID, &d.OffsetAccountName, &d.PartyID, &d.PartyName,
			&d.Description, &d.Reference, &d.Status, &d.Version, &d.PeriodID, &d.CancelReason,
			&d.CreatedBy, &d.CreatedAt, &d.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai transaksi kas/bank.", err)
		}
		total = c
		if actor.HasBranch(d.BranchID) {
			out = append(out, d)
		}
	}
	return out, total, rows.Err()
}

func (s *Service) GetCashTransaction(ctx context.Context, actor *auth.Actor, id string) (*CashTransaction, error) {
	d, err := scanCashTx(s.pool.QueryRow(ctx, `SELECT `+cashTxCols+` `+cashTxFrom+` WHERE cx.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Transaksi kas/bank tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca transaksi kas/bank.", err)
	}
	if err := auth.Authorize(actor, "invoices_payments:view", d.BranchID); err != nil {
		return nil, err
	}
	return d, nil
}

func validateCashTxInput(in *CashTransactionInput) error {
	if strings.TrimSpace(in.BranchID) == "" {
		return shared.BadRequest("Cabang wajib diisi.")
	}
	if in.Direction != "masuk" && in.Direction != "keluar" {
		return shared.BadRequest("Arah transaksi harus masuk atau keluar.")
	}
	if strings.TrimSpace(in.BankAccountID) == "" || strings.TrimSpace(in.OffsetAccountID) == "" {
		return shared.BadRequest("Rekening kas/bank dan akun lawan wajib diisi.")
	}
	if strings.TrimSpace(in.Description) == "" {
		return shared.BadRequest("Keterangan transaksi wajib diisi.")
	}
	amt, err := shared.ParseMoney(in.Amount)
	if err != nil || !amt.IsPositive() {
		return shared.BadRequest("Nominal transaksi harus lebih dari 0.")
	}
	return nil
}

func (s *Service) CreateCashTransaction(ctx context.Context, actor *auth.Actor, in CashTransactionInput, meta system.AuditMeta) (*CashTransaction, error) {
	if err := validateCashTxInput(&in); err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	postingDate := in.PostingDate
	if strings.TrimSpace(postingDate) == "" {
		postingDate = docDate
	}
	amt, _ := shared.ParseMoney(in.Amount)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, _, err := bankAccountLegTx(ctx, tx, in.BankAccountID, in.BranchID); err != nil {
		return nil, err
	}
	if err := validatePostingAccountTx(ctx, tx, in.OffsetAccountID, "Akun lawan"); err != nil {
		return nil, err
	}
	id := shared.NewID("ctx")
	if _, err := tx.Exec(ctx, `
		INSERT INTO cash_transaction (id, branch_id, doc_date, posting_date, bank_account_id, direction, amount, offset_account_id, party_id, description, reference, status, version, created_by)
		VALUES ($1, $2, $3::date, $4::date, $5, $6, $7::numeric, $8, $9, $10, $11, 'draft', 1, $12)
	`, id, in.BranchID, docDate, postingDate, in.BankAccountID, in.Direction, shared.FormatMoney(amt), in.OffsetAccountID, strPtr(in.PartyID), in.Description, strPtr(in.Reference), actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat transaksi kas/bank.", err)
	}
	out, err := scanCashTx(tx.QueryRow(ctx, `SELECT `+cashTxCols+` `+cashTxFrom+` WHERE cx.id = $1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca transaksi kas/bank.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "cash_transaction_create", "cash_transaction", out.ID, out.BranchID, nil, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit transaksi kas/bank.", err)
	}
	return out, nil
}

func (s *Service) UpdateCashTransaction(ctx context.Context, actor *auth.Actor, id string, in CashTransactionInput, meta system.AuditMeta) (*CashTransaction, error) {
	in.BranchID = ""
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	prev, err := scanCashTx(tx.QueryRow(ctx, `SELECT `+cashTxCols+` `+cashTxFrom+` WHERE cx.id = $1 FOR UPDATE OF cx`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Transaksi kas/bank tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci transaksi kas/bank.", err)
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Version != in.Version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if prev.Status != "draft" {
		return nil, shared.Conflict("Hanya dokumen draft yang dapat diubah.")
	}
	in.BranchID = prev.BranchID
	if strings.TrimSpace(in.BankAccountID) == "" {
		in.BankAccountID = prev.BankAccountID
	}
	if strings.TrimSpace(in.OffsetAccountID) == "" {
		in.OffsetAccountID = prev.OffsetAccountID
	}
	if strings.TrimSpace(in.Direction) == "" {
		in.Direction = prev.Direction
	}
	if strings.TrimSpace(in.Amount) == "" {
		in.Amount = prev.Amount
	}
	if strings.TrimSpace(in.Description) == "" {
		in.Description = prev.Description
	}
	if err := validateCashTxInput(&in); err != nil {
		return nil, err
	}
	docDate := prev.DocDate
	if strings.TrimSpace(in.DocDate) != "" {
		docDate = strings.TrimSpace(in.DocDate)
	}
	postingDate := prev.PostingDate
	if strings.TrimSpace(in.PostingDate) != "" {
		postingDate = strings.TrimSpace(in.PostingDate)
	}
	if _, _, err := bankAccountLegTx(ctx, tx, in.BankAccountID, prev.BranchID); err != nil {
		return nil, err
	}
	if err := validatePostingAccountTx(ctx, tx, in.OffsetAccountID, "Akun lawan"); err != nil {
		return nil, err
	}
	amt, _ := shared.ParseMoney(in.Amount)
	if _, err := tx.Exec(ctx, `
		UPDATE cash_transaction SET doc_date = $2::date, posting_date = $3::date, bank_account_id = $4, direction = $5,
			amount = $6::numeric, offset_account_id = $7, party_id = $8, description = $9, reference = $10, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, postingDate, in.BankAccountID, in.Direction, shared.FormatMoney(amt), in.OffsetAccountID, strPtr(in.PartyID), in.Description, strPtr(in.Reference)); err != nil {
		return nil, shared.Internal("Gagal memperbarui transaksi kas/bank.", err)
	}
	out, err := scanCashTx(tx.QueryRow(ctx, `SELECT `+cashTxCols+` `+cashTxFrom+` WHERE cx.id = $1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca transaksi kas/bank.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "cash_transaction_update", "cash_transaction", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit transaksi kas/bank.", err)
	}
	return out, nil
}

func (s *Service) SubmitCashTransaction(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*CashTransaction, error) {
	prev, err := s.GetCashTransaction(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	if err := submitGeneric(ctx, s, actor, "cash_transaction", id, version, prev.BranchID, prev.Amount, meta); err != nil {
		return nil, err
	}
	return s.GetCashTransaction(ctx, actor, id)
}

func (s *Service) PostCashTransaction(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*CashTransaction, error) {
	prev, err := s.GetCashTransaction(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:post", prev.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if idempotencyKey = strings.TrimSpace(idempotencyKey); idempotencyKey != "" {
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "cash_transaction_post", actor.ID, hashRequest("cash_transaction_post", id, itoa(version)))
		if err != nil {
			return nil, err
		}
		if !claimed {
			var out CashTransaction
			if err := json.Unmarshal(cached, &out); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &out, nil
		}
	}
	d, err := scanCashTx(tx.QueryRow(ctx, `SELECT `+cashTxCols+` `+cashTxFrom+` WHERE cx.id = $1 FOR UPDATE OF cx`, id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci transaksi kas/bank.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status != "draft" && d.Status != "approved" {
		return nil, shared.Conflict("Dokumen tidak dapat diposting pada status saat ini.")
	}
	if err := requireApprovalTx(ctx, tx, "cash_transaction", d.BranchID, d.Status, mustDec(d.Amount)); err != nil {
		return nil, err
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, d.PostingDate)
	if err != nil {
		return nil, err
	}
	bankAcc, _, err := bankAccountLegTx(ctx, tx, d.BankAccountID, d.BranchID)
	if err != nil {
		return nil, err
	}
	if err := validatePostingAccountTx(ctx, tx, d.OffsetAccountID, "Akun lawan"); err != nil {
		return nil, err
	}
	// C-28: akun lawan tidak boleh sama dengan akun kas/bank sumber.
	if d.OffsetAccountID == bankAcc {
		return nil, shared.BadRequest("Akun lawan tidak boleh sama dengan akun kas/bank sumber.")
	}
	amt, _ := decimal.NewFromString(d.Amount)
	// C-14: cegah saldo kas menjadi negatif pada transaksi keluar akun kas.
	if d.Direction == "keluar" && amt.IsPositive() {
		var accType string
		_ = tx.QueryRow(ctx, `SELECT account_type FROM account WHERE id = $1`, bankAcc).Scan(&accType)
		if accType == "cash" {
			var balStr string
			if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(debit - credit), 0)::text FROM journal_line WHERE account_id = $1 AND branch_id = $2`, bankAcc, d.BranchID).Scan(&balStr); err != nil {
				return nil, shared.Internal("Gagal memeriksa saldo kas.", err)
			}
			bal, _ := decimal.NewFromString(balStr)
			if amt.GreaterThan(bal) {
				return nil, shared.Conflict("Saldo kas tidak mencukupi untuk transaksi keluar ini.")
			}
		}
	}
	var lines []accounting.JournalLineInput
	if d.Direction == "masuk" {
		lines = []accounting.JournalLineInput{
			jLine(bankAcc, d.BranchID, "", amt, decimal.Zero, d.Description),
			jLine(d.OffsetAccountID, d.BranchID, deref(d.PartyID), decimal.Zero, amt, d.Description),
		}
	} else {
		lines = []accounting.JournalLineInput{
			jLine(d.OffsetAccountID, d.BranchID, deref(d.PartyID), amt, decimal.Zero, d.Description),
			jLine(bankAcc, d.BranchID, "", decimal.Zero, amt, d.Description),
		}
	}
	number, err := system.NextDocNumberTx(ctx, tx, "CASH_TRANSACTION", d.BranchID, d.PostingDate)
	if err != nil {
		return nil, err
	}
	if _, _, err := postJournalTx(ctx, tx, actor, "CB", "CB", d.BranchID, d.PostingDate, "cash_transaction", d.ID, "post", "Transaksi kas/bank "+number, lines, meta); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE cash_transaction SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui transaksi kas/bank.", err)
	}
	out, err := scanCashTx(tx.QueryRow(ctx, `SELECT `+cashTxCols+` `+cashTxFrom+` WHERE cx.id = $1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca transaksi kas/bank.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "cash_transaction_post", "cash_transaction", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		b, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, b); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit transaksi kas/bank.", err)
	}
	return out, nil
}

func (s *Service) CancelCashTransaction(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*CashTransaction, error) {
	prev, err := s.GetCashTransaction(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d, err := scanCashTx(tx.QueryRow(ctx, `SELECT `+cashTxCols+` `+cashTxFrom+` WHERE cx.id = $1 FOR UPDATE OF cx`, id))
	if err != nil {
		return nil, shared.Internal("Gagal mengunci transaksi kas/bank.", err)
	}
	if d.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if d.Status == "posted" {
		// Kunci yang sama dengan posting payroll agar potongan kasbon tidak masuk di tengah pembatalan.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('f7payroll:ledger', 0))`); err != nil {
			return nil, shared.Internal("Gagal mengunci buku payroll.", err)
		}
		var deducted bool
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(r.amount), 0) <> 0 FROM payroll_loan_repayment r
			JOIN payroll_loan l ON l.id = r.loan_id WHERE l.cash_transaction_id = $1`, id).Scan(&deducted); err != nil {
			return nil, shared.Internal("Gagal memeriksa potongan kasbon.", err)
		}
		if deducted {
			return nil, shared.Conflict("Pencairan kasbon ini sudah dipotong payroll; balikkan payroll terkait terlebih dahulu.")
		}
		if err := reverseBySourceTx(ctx, tx, actor, "cash_transaction", d.ID, d.PostingDate, "Pembatalan transaksi kas/bank", meta); err != nil {
			return nil, err
		}
	} else if d.Status != "draft" && d.Status != "pending_approval" && d.Status != "approved" {
		return nil, shared.Conflict("Dokumen tidak dapat dibatalkan pada status saat ini.")
	}
	if err := expirePendingApprovalsTx(ctx, tx, "cash_transaction", d.ID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE cash_transaction SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan transaksi kas/bank.", err)
	}
	out, err := scanCashTx(tx.QueryRow(ctx, `SELECT `+cashTxCols+` `+cashTxFrom+` WHERE cx.id = $1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca transaksi kas/bank.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "cash_transaction_cancel", "cash_transaction", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan transaksi kas/bank.", err)
	}
	return out, nil
}

// --- Withholding tax config (TAX-03) ---

type WithholdingType struct {
	ID            string  `json:"id"`
	Code          string  `json:"code"`
	Name          string  `json:"name"`
	RatePercent   string  `json:"ratePercent"`
	AccountID     string  `json:"accountId"`
	EffectiveFrom string  `json:"effectiveFrom"`
	EffectiveTo   *string `json:"effectiveTo"`
	Verified      bool    `json:"verified"`
	Active        bool    `json:"active"`
}

type WithholdingTypeInput struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	RatePercent   string `json:"ratePercent"`
	AccountID     string `json:"accountId"`
	EffectiveFrom string `json:"effectiveFrom"`
	EffectiveTo   string `json:"effectiveTo"`
	Verified      bool   `json:"verified"`
	Active        *bool  `json:"active"`
}

func (s *Service) ListWithholdingTypes(ctx context.Context, actor *auth.Actor) ([]WithholdingType, error) {
	if err := auth.AuthorizeAny(actor, []string{"tax:view", "accounting:view", "invoices_payments:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, code, name, rate_percent::text, account_id, effective_from::text, effective_to::text, verified, active FROM withholding_tax ORDER BY code, effective_from DESC`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca jenis potongan pajak.", err)
	}
	defer rows.Close()
	out := []WithholdingType{}
	for rows.Next() {
		var w WithholdingType
		if err := rows.Scan(&w.ID, &w.Code, &w.Name, &w.RatePercent, &w.AccountID, &w.EffectiveFrom, &w.EffectiveTo, &w.Verified, &w.Active); err != nil {
			return nil, shared.Internal("Gagal memindai jenis potongan pajak.", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Service) CreateWithholdingType(ctx context.Context, actor *auth.Actor, in WithholdingTypeInput, meta system.AuditMeta) (*WithholdingType, error) {
	if err := auth.AuthorizeAny(actor, []string{"tax:create", "accounting:create"}, ""); err != nil {
		return nil, err
	}
	code, name := strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama jenis potongan pajak wajib diisi.")
	}
	rate, err := shared.ParseRate(in.RatePercent)
	if err != nil || rate.IsNegative() {
		return nil, shared.BadRequest("Tarif potongan pajak tidak valid.")
	}
	if !validDate(in.EffectiveFrom) {
		return nil, shared.BadRequest("Tanggal berlaku potongan pajak tidak valid.")
	}
	if strings.TrimSpace(in.EffectiveTo) != "" && !validDate(in.EffectiveTo) {
		return nil, shared.BadRequest("Tanggal akhir berlaku potongan pajak tidak valid.")
	}
	if strings.TrimSpace(in.EffectiveTo) != "" && in.EffectiveTo < in.EffectiveFrom {
		return nil, shared.BadRequest("Tanggal akhir tidak boleh sebelum tanggal mulai.")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := validatePostingAccountTx(ctx, tx, in.AccountID, "Akun utang pajak"); err != nil {
		return nil, err
	}
	id := shared.NewID("wh")
	if _, err := tx.Exec(ctx, `
		INSERT INTO withholding_tax (id, code, name, rate_percent, account_id, effective_from, effective_to, verified, active)
		VALUES ($1, $2, $3, $4::numeric, $5, $6::date, $7::date, $8, $9)
	`, id, code, name, rate.StringFixed(4), in.AccountID, in.EffectiveFrom, strPtr(in.EffectiveTo), in.Verified, active); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode jenis potongan pajak sudah digunakan.")
		}
		return nil, shared.Internal("Gagal menyimpan jenis potongan pajak.", err)
	}
	var w WithholdingType
	if err := tx.QueryRow(ctx, `SELECT id, code, name, rate_percent::text, account_id, effective_from::text, effective_to::text, verified, active FROM withholding_tax WHERE id = $1`, id).
		Scan(&w.ID, &w.Code, &w.Name, &w.RatePercent, &w.AccountID, &w.EffectiveFrom, &w.EffectiveTo, &w.Verified, &w.Active); err != nil {
		return nil, shared.Internal("Gagal membaca jenis potongan pajak.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "withholding_type_create", "withholding_tax", w.ID, "", nil, w, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit jenis potongan pajak.", err)
	}
	return &w, nil
}

// submitGeneric creates an approval request if a rule matches; otherwise marks the doc approved.
func submitGeneric(ctx context.Context, s *Service, actor *auth.Actor, docType, id string, version int, branchID, amountStr string, meta system.AuditMeta) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	table, ok := docTableByType[docType]
	if !ok {
		return shared.BadRequest("Jenis dokumen tidak mendukung pengajuan.")
	}
	var status string
	var v int
	if err := tx.QueryRow(ctx, `SELECT status, version FROM `+table+` WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Dokumen tidak ditemukan.")
		}
		return shared.Internal("Gagal mengunci dokumen.", err)
	}
	if v != version {
		return shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status != "draft" {
		return shared.Conflict("Hanya dokumen draft yang dapat diajukan.")
	}
	amount, _ := decimal.NewFromString(defaultMoney(amountStr))
	if docType == "purchase_order" {
		amount, err = purchaseOrderApprovalAmount(ctx, tx, id, branchID)
		if err != nil {
			return err
		}
	}

	rule, err := findApprovalRuleTx(ctx, tx, docType, branchID, amount)
	if err != nil {
		return err
	}
	newStatus := "approved"
	if rule == nil {
		if _, err := tx.Exec(ctx, `UPDATE `+table+` SET status = 'approved', approved_by = $2, approved_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, actor.ID); err != nil {
			return shared.Internal("Gagal menyetujui dokumen.", err)
		}
	} else {
		newStatus = "pending_approval"
		if _, err := tx.Exec(ctx, `UPDATE `+table+` SET status = 'pending_approval', version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
			return shared.Internal("Gagal mengajukan dokumen.", err)
		}
		if _, err := createApprovalRequestTx(ctx, tx, actor, docType, id, "", branchID, "approved", amount, rule); err != nil {
			return err
		}
	}
	if err := writeDocAuditTx(ctx, tx, actor, docType+"_submit", docType, id, branchID, map[string]any{"status": "draft"}, map[string]any{"status": newStatus}, "", meta); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal commit pengajuan dokumen.", err)
	}
	return nil
}

func reverseBySourceTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, sourceType, sourceID, postingDate, memo string, meta system.AuditMeta) error {
	entryID, err := entryIDBySourceTx(ctx, tx, sourceType, sourceID, "post")
	if err != nil {
		return err
	}
	lines, err := journalLinesFromEntryTx(ctx, tx, entryID)
	if err != nil {
		return err
	}
	var branchID string
	if len(lines) > 0 {
		branchID = lines[0].BranchID
	}
	_, _, err = accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "JV", DefaultPrefix: "JV", BranchID: branchID, PostingDate: postingDate,
		SourceType: sourceType, SourceID: sourceID, Purpose: "reverse", ReversesID: entryID,
		Memo: memo, Lines: reverseJournalLines(lines),
	}, meta)
	return err
}

func itoa(n int) string {
	return decimal.NewFromInt(int64(n)).String()
}
