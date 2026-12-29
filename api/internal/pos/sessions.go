package pos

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

// POSSession represents a cashier session (POS-01, POS-07).
type POSSession struct {
	ID                string            `json:"id"`
	Number            *string           `json:"number"`
	BranchID          string            `json:"branchId"`
	BranchName        string            `json:"branchName,omitempty"`
	WarehouseID       string            `json:"warehouseId"`
	WarehouseName     string            `json:"warehouseName,omitempty"`
	CashAccountID     string            `json:"cashAccountId"`
	CashAccountName   string            `json:"cashAccountName,omitempty"`
	CashierID         string            `json:"cashierId"`
	CashierName       string            `json:"cashierName,omitempty"`
	Status            string            `json:"status"`
	Version           int               `json:"version"`
	OpenedAt          time.Time         `json:"openedAt"`
	OpeningFloat      string            `json:"openingFloat"`
	ClosedAt          *time.Time        `json:"closedAt"`
	ClosedBy          *string           `json:"closedBy"`
	ExpectedCash      string            `json:"expectedCash"`
	CountedCash       *string           `json:"countedCash"`
	VarianceAmount    *string           `json:"varianceAmount"`
	VarianceJournalID *string           `json:"varianceJournalId"`
	Notes             *string           `json:"notes"`
	CashMovements     []POSCashMovement `json:"cashMovements,omitempty"`
	Summary           *SessionSummary   `json:"summary,omitempty"`
}

// POSCashMovement records cash in/out during an open POS session (POS-07).
type POSCashMovement struct {
	ID             string    `json:"id"`
	SessionID      string    `json:"sessionId"`
	BranchID       string    `json:"branchId"`
	Direction      string    `json:"direction"`
	Amount         string    `json:"amount"`
	Reason         string    `json:"reason"`
	JournalEntryID *string   `json:"journalEntryId"`
	CreatedBy      string    `json:"createdBy"`
	CreatedAt      time.Time `json:"createdAt"`
}

// SessionFilter filters POS session listings.
type SessionFilter struct {
	BranchID  string
	Status    string
	CashierID string
	Limit     int
	Offset    int
}

// OpenSessionInput describes a request to open a new POS session (POS-01).
type OpenSessionInput struct {
	BranchID      string `json:"branchId"`
	WarehouseID   string `json:"warehouseId"`
	CashAccountID string `json:"cashAccountId"`
	OpeningFloat  string `json:"openingFloat"`
	Notes         string `json:"notes"`
}

// AddCashMovementInput describes a cash in/out movement in an open session (POS-07).
type AddCashMovementInput struct {
	Direction        string `json:"direction"` // in | out
	Amount           string `json:"amount"`
	Reason           string `json:"reason"`
	CounterAccountID string `json:"counterAccountId,omitempty"`
	PostingDate      string `json:"postingDate,omitempty"`
}

// CloseSessionInput describes closing a POS session (POS-01, POS-07).
type CloseSessionInput struct {
	Version     int    `json:"version"`
	CountedCash string `json:"countedCash"`
	PostingDate string `json:"postingDate,omitempty"`
	Notes       string `json:"notes"`
	// Lembar per pecahan, misalnya {"100000": 5}. Boleh kosong bila hanya total yang diisi.
	Denominations map[string]int `json:"denominations,omitempty"`
}

// ListSessions lists POS sessions accessible to the actor.
func (s *Service) ListSessions(ctx context.Context, actor *auth.Actor, f SessionFilter) ([]POSSession, error) {
	if err := auth.Authorize(actor, "pos:view", f.BranchID); err != nil {
		return nil, err
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	where := `WHERE ps.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if strings.TrimSpace(f.BranchID) != "" {
		where += fmt.Sprintf(" AND ps.branch_id = $%d", idx)
		args = append(args, strings.TrimSpace(f.BranchID))
		idx++
	}
	if strings.TrimSpace(f.Status) != "" {
		where += fmt.Sprintf(" AND ps.status = $%d", idx)
		args = append(args, strings.TrimSpace(f.Status))
		idx++
	}
	if strings.TrimSpace(f.CashierID) != "" {
		where += fmt.Sprintf(" AND ps.cashier_id = $%d", idx)
		args = append(args, strings.TrimSpace(f.CashierID))
		idx++
	}
	args = append(args, f.Limit, f.Offset)
	query := fmt.Sprintf(`
		SELECT ps.id, ps.number, ps.branch_id, b.name, ps.warehouse_id, w.name,
		       ps.cash_account_id, a.name, ps.cashier_id, u.name,
		       ps.status, ps.version, ps.opened_at, ps.opening_float::text,
		       ps.closed_at, ps.closed_by, ps.expected_cash::text,
		       ps.counted_cash::text, ps.variance_amount::text, ps.variance_journal_id, ps.notes
		FROM pos_session ps
		JOIN branch b ON b.id = ps.branch_id
		JOIN warehouse w ON w.id = ps.warehouse_id
		JOIN account a ON a.id = ps.cash_account_id
		JOIN app_user u ON u.id = ps.cashier_id
		%s
		ORDER BY ps.opened_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar sesi kasir.", err)
	}
	defer rows.Close()

	out := []POSSession{}
	for rows.Next() {
		var sess POSSession
		if err := rows.Scan(
			&sess.ID, &sess.Number, &sess.BranchID, &sess.BranchName,
			&sess.WarehouseID, &sess.WarehouseName,
			&sess.CashAccountID, &sess.CashAccountName,
			&sess.CashierID, &sess.CashierName,
			&sess.Status, &sess.Version, &sess.OpenedAt, &sess.OpeningFloat,
			&sess.ClosedAt, &sess.ClosedBy, &sess.ExpectedCash,
			&sess.CountedCash, &sess.VarianceAmount, &sess.VarianceJournalID, &sess.Notes,
		); err != nil {
			return nil, shared.Internal("Gagal membaca baris sesi kasir.", err)
		}
		out = append(out, sess)
	}
	return out, nil
}

// GetSession returns a single POS session along with its cash movements.
func (s *Service) GetSession(ctx context.Context, actor *auth.Actor, id string) (*POSSession, error) {
	if err := auth.Authorize(actor, "pos:view", ""); err != nil {
		return nil, err
	}
	var sess POSSession
	err := s.pool.QueryRow(ctx, `
		SELECT ps.id, ps.number, ps.branch_id, b.name, ps.warehouse_id, w.name,
		       ps.cash_account_id, a.name, ps.cashier_id, u.name,
		       ps.status, ps.version, ps.opened_at, ps.opening_float::text,
		       ps.closed_at, ps.closed_by, ps.expected_cash::text,
		       ps.counted_cash::text, ps.variance_amount::text, ps.variance_journal_id, ps.notes
		FROM pos_session ps
		JOIN branch b ON b.id = ps.branch_id
		JOIN warehouse w ON w.id = ps.warehouse_id
		JOIN account a ON a.id = ps.cash_account_id
		JOIN app_user u ON u.id = ps.cashier_id
		WHERE ps.id = $1
	`, id).Scan(
		&sess.ID, &sess.Number, &sess.BranchID, &sess.BranchName,
		&sess.WarehouseID, &sess.WarehouseName,
		&sess.CashAccountID, &sess.CashAccountName,
		&sess.CashierID, &sess.CashierName,
		&sess.Status, &sess.Version, &sess.OpenedAt, &sess.OpeningFloat,
		&sess.ClosedAt, &sess.ClosedBy, &sess.ExpectedCash,
		&sess.CountedCash, &sess.VarianceAmount, &sess.VarianceJournalID, &sess.Notes,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Sesi kasir tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca sesi kasir.", err)
	}
	if !actor.HasBranch(sess.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}

	mvRows, err := s.pool.Query(ctx, `
		SELECT id, session_id, branch_id, direction, amount::text, reason, journal_entry_id, created_by, created_at
		FROM pos_cash_movement
		WHERE session_id = $1
		ORDER BY created_at ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pergerakan kas sesi.", err)
	}
	defer mvRows.Close()

	sess.CashMovements = []POSCashMovement{}
	for mvRows.Next() {
		var mv POSCashMovement
		if err := mvRows.Scan(&mv.ID, &mv.SessionID, &mv.BranchID, &mv.Direction, &mv.Amount, &mv.Reason, &mv.JournalEntryID, &mv.CreatedBy, &mv.CreatedAt); err != nil {
			return nil, shared.Internal("Gagal membaca baris pergerakan kas.", err)
		}
		sess.CashMovements = append(sess.CashMovements, mv)
	}
	if sess.Summary, err = s.sessionSummary(ctx, id); err != nil {
		return nil, err
	}
	return &sess, nil
}

// OpenSession opens a new POS cashier session with an opening cash float (POS-01).
func (s *Service) OpenSession(ctx context.Context, actor *auth.Actor, in OpenSessionInput, meta system.AuditMeta) (*POSSession, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.WarehouseID = strings.TrimSpace(in.WarehouseID)
	in.CashAccountID = strings.TrimSpace(in.CashAccountID)
	if in.BranchID == "" || in.WarehouseID == "" || in.CashAccountID == "" {
		return nil, shared.BadRequest("Cabang, gudang, dan akun kas wajib diisi.")
	}
	if err := auth.Authorize(actor, "pos:create", in.BranchID); err != nil {
		return nil, err
	}
	if !actor.HasBranch(in.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	floatStr := strings.TrimSpace(in.OpeningFloat)
	if floatStr == "" {
		floatStr = "0.00"
	}
	openingFloat, err := shared.ParseMoney(floatStr)
	if err != nil {
		return nil, err
	}
	if openingFloat.IsNegative() {
		return nil, shared.BadRequest("Modal awal tidak boleh negatif.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Validate warehouse belongs to branch.
	var whBranch string
	var whActive bool
	err = tx.QueryRow(ctx, `SELECT branch_id, active FROM warehouse WHERE id = $1`, in.WarehouseID).Scan(&whBranch, &whActive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Gudang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa gudang.", err)
	}
	if !whActive || whBranch != in.BranchID {
		return nil, shared.BadRequest("Gudang tidak aktif atau bukan milik cabang ini.")
	}

	// Validate cash account.
	var acctActive, acctFrozen, acctIsGroup bool
	err = tx.QueryRow(ctx, `SELECT active, frozen, is_group FROM account WHERE id = $1`, in.CashAccountID).Scan(&acctActive, &acctFrozen, &acctIsGroup)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Akun kas tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa akun kas.", err)
	}
	if !acctActive || acctFrozen || acctIsGroup {
		return nil, shared.BadRequest("Akun kas harus aktif, bukan grup, dan tidak dibekukan.")
	}

	num, err := s.nextDocNumberTx(ctx, tx, "POSS", in.BranchID, todayUTC(), "POS")
	if err != nil {
		return nil, err
	}
	id := shared.NewID("poss")
	floatFmt := shared.FormatMoney(openingFloat)
	_, err = tx.Exec(ctx, `
		INSERT INTO pos_session (
			id, number, branch_id, warehouse_id, cash_account_id, cashier_id,
			status, version, opening_float, expected_cash, notes
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			'open', 1, $7::numeric, $7::numeric, $8
		)
	`, id, num, in.BranchID, in.WarehouseID, in.CashAccountID, actor.ID, floatFmt, nullIfEmpty(in.Notes))
	if err != nil {
		return nil, shared.Internal("Gagal membuka sesi kasir.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "pos_session_open", "pos_session", &id, &in.BranchID, nil, map[string]any{
		"number":       num,
		"warehouseId":  in.WarehouseID,
		"openingFloat": floatFmt,
	}, "Buka sesi kasir", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit sesi kasir.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan sesi kasir.", err)
	}
	return s.GetSession(ctx, actor, id)
}

// AddCashMovement records cash in or out during an open POS session (POS-07).
func (s *Service) AddCashMovement(ctx context.Context, actor *auth.Actor, sessionID string, in AddCashMovementInput, meta system.AuditMeta) (*POSCashMovement, error) {
	in.Direction = strings.ToLower(strings.TrimSpace(in.Direction))
	if in.Direction != "in" && in.Direction != "out" {
		return nil, shared.BadRequest("Arah pergerakan kas harus 'in' atau 'out'.")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		return nil, shared.BadRequest("Alasan pergerakan kas wajib diisi.")
	}
	amount, err := shared.ParseMoney(in.Amount)
	if err != nil {
		return nil, err
	}
	if !amount.IsPositive() {
		return nil, shared.BadRequest("Jumlah pergerakan kas harus lebih dari 0.")
	}
	if err := auth.AuthorizeAny(actor, []string{"pos:create", "pos:post"}, ""); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var branchID, cashAccountID, status, expectedStr string
	err = tx.QueryRow(ctx, `
		SELECT branch_id, cash_account_id, status, expected_cash::text
		FROM pos_session
		WHERE id = $1
		FOR UPDATE
	`, sessionID).Scan(&branchID, &cashAccountID, &status, &expectedStr)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Sesi kasir tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci sesi kasir.", err)
	}
	if !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if status != "open" {
		return nil, shared.Conflict("Sesi kasir sudah ditutup.")
	}
	expectedCash, _ := decimal.NewFromString(expectedStr)
	var newExpected decimal.Decimal
	if in.Direction == "in" {
		newExpected = expectedCash.Add(amount)
	} else {
		newExpected = expectedCash.Sub(amount)
		if newExpected.IsNegative() {
			return nil, shared.Conflict("Kas keluar melebihi saldo kas yang diharapkan di sesi ini.")
		}
	}

	mvID := shared.NewID("pcm")
	var journalIDPtr *string
	counterAcct := strings.TrimSpace(in.CounterAccountID)
	if counterAcct == "" {
		return nil, shared.BadRequest("Akun lawan wajib dipilih untuk setiap pergerakan kas sesi POS.")
	}
	if counterAcct != "" {
		postingDate := strings.TrimSpace(in.PostingDate)
		if postingDate == "" {
			postingDate = todayUTC()
		}
		if _, err := s.requireOpenPeriodTx(ctx, tx, postingDate); err != nil {
			return nil, err
		}
		var lines []accounting.JournalLineInput
		memo := fmt.Sprintf("Kas %s POS: %s", in.Direction, in.Reason)
		if in.Direction == "in" {
			lines = []accounting.JournalLineInput{
				{AccountID: cashAccountID, BranchID: branchID, Debit: amount, Credit: decimal.Zero, Memo: memo},
				{AccountID: counterAcct, BranchID: branchID, Debit: decimal.Zero, Credit: amount, Memo: memo},
			}
		} else {
			lines = []accounting.JournalLineInput{
				{AccountID: counterAcct, BranchID: branchID, Debit: amount, Credit: decimal.Zero, Memo: memo},
				{AccountID: cashAccountID, BranchID: branchID, Debit: decimal.Zero, Credit: amount, Memo: memo},
			}
		}
		jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "JE",
			DefaultPrefix: "JE",
			BranchID:      branchID,
			PostingDate:   postingDate,
			SourceType:    "pos_cash_movement",
			SourceID:      mvID,
			Purpose:       "cash_movement",
			Memo:          memo,
			Lines:         lines,
		}, meta)
		if err != nil {
			return nil, err
		}
		journalIDPtr = &jeID
	}

	amtFmt := shared.FormatMoney(amount)
	var mv POSCashMovement
	err = tx.QueryRow(ctx, `
		INSERT INTO pos_cash_movement (id, session_id, branch_id, direction, amount, reason, journal_entry_id, created_by)
		VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8)
		RETURNING id, session_id, branch_id, direction, amount::text, reason, journal_entry_id, created_by, created_at
	`, mvID, sessionID, branchID, in.Direction, amtFmt, in.Reason, journalIDPtr, actor.ID).Scan(
		&mv.ID, &mv.SessionID, &mv.BranchID, &mv.Direction, &mv.Amount, &mv.Reason, &mv.JournalEntryID, &mv.CreatedBy, &mv.CreatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal mencatat pergerakan kas.", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE pos_session
		SET expected_cash = $2::numeric, version = version + 1
		WHERE id = $1
	`, sessionID, shared.FormatMoney(newExpected)); err != nil {
		return nil, shared.Internal("Gagal memperbarui saldo kas sesi.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "pos_cash_movement", "pos_session", &sessionID, &branchID, nil, mv, in.Reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit pergerakan kas.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan pergerakan kas.", err)
	}
	return &mv, nil
}

// CloseSession closes an open POS session, computes expected cash and variance,
// and posts a balanced variance journal if variance != 0 (POS-01, POS-07).
func (s *Service) CloseSession(ctx context.Context, actor *auth.Actor, sessionID string, in CloseSessionInput, meta system.AuditMeta) (*POSSession, error) {
	if err := auth.AuthorizeAny(actor, []string{"pos:post", "pos:create"}, ""); err != nil {
		return nil, err
	}
	countedCash, err := shared.ParseMoney(in.CountedCash)
	if err != nil {
		return nil, err
	}
	if countedCash.IsNegative() {
		return nil, shared.BadRequest("Kas fisik tidak boleh negatif.")
	}
	postingDate := strings.TrimSpace(in.PostingDate)
	if postingDate == "" {
		postingDate = todayUTC()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var branchID, cashAccountID, status, openingFloatStr string
	var curVersion int
	err = tx.QueryRow(ctx, `
		SELECT branch_id, cash_account_id, status, version, opening_float::text
		FROM pos_session
		WHERE id = $1
		FOR UPDATE
	`, sessionID).Scan(&branchID, &cashAccountID, &status, &curVersion, &openingFloatStr)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Sesi kasir tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci sesi kasir.", err)
	}
	if !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if status != "open" {
		return nil, shared.Conflict("Sesi kasir sudah ditutup.")
	}
	if in.Version > 0 && in.Version != curVersion {
		return nil, shared.Conflict("Versi sesi kasir berubah, silakan muat ulang.")
	}

	// C-26: Tolak penutupan sesi bila masih ada transaksi draft yatim.
	var draftCount int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM pos_sale WHERE session_id = $1 AND status = 'draft'
	`, sessionID).Scan(&draftCount); err != nil {
		return nil, shared.Internal("Gagal memeriksa transaksi draft sesi kasir.", err)
	}
	if draftCount > 0 {
		return nil, shared.Conflict(fmt.Sprintf("Sesi kasir tidak dapat ditutup karena masih ada %d transaksi draft. Selesaikan atau batalkan terlebih dahulu.", draftCount))
	}

	openingFloat, _ := decimal.NewFromString(openingFloatStr)

	// Compute authoritative expected cash:
	// expectedCash = openingFloat + cashSales - cashReturns - cashVoided + cashIn - cashOut
	var cashSalesStr, cashVoidedSalesStr, cashReturnsStr, cashVoidedReturnsStr string
	if err := tx.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN s.kind = 'sale' AND s.status IN ('posted','voided') THEN p.cash_net ELSE 0 END), 0)::text,
			COALESCE(SUM(CASE WHEN s.kind = 'sale' AND s.status = 'voided' THEN p.cash_net ELSE 0 END), 0)::text,
			COALESCE(SUM(CASE WHEN s.kind = 'return' AND s.status IN ('posted','voided') THEN p.cash_amt ELSE 0 END), 0)::text,
			COALESCE(SUM(CASE WHEN s.kind = 'return' AND s.status = 'voided' THEN p.cash_amt ELSE 0 END), 0)::text
		FROM pos_sale s
		JOIN (
			SELECT sale_id,
			       COALESCE(SUM(CASE WHEN method = 'cash' THEN amount ELSE 0 END), 0) AS cash_amt,
			       GREATEST(COALESCE(SUM(CASE WHEN method = 'cash' THEN amount ELSE 0 END), 0) - MAX(ps.change_amount), 0) AS cash_net
			FROM pos_payment pp
			JOIN pos_sale ps ON ps.id = pp.sale_id
			GROUP BY sale_id
		) p ON p.sale_id = s.id
		WHERE s.session_id = $1
	`, sessionID).Scan(&cashSalesStr, &cashVoidedSalesStr, &cashReturnsStr, &cashVoidedReturnsStr); err != nil {
		return nil, shared.Internal("Gagal menghitung total penjualan tunai sesi.", err)
	}
	cashSales, _ := decimal.NewFromString(cashSalesStr)
	cashVoidedSales, _ := decimal.NewFromString(cashVoidedSalesStr)
	cashReturns, _ := decimal.NewFromString(cashReturnsStr)
	cashVoidedReturns, _ := decimal.NewFromString(cashVoidedReturnsStr)

	var cashInStr, cashOutStr string
	if err := tx.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN direction = 'in' THEN amount ELSE 0 END), 0)::text,
			COALESCE(SUM(CASE WHEN direction = 'out' THEN amount ELSE 0 END), 0)::text
		FROM pos_cash_movement
		WHERE session_id = $1
	`, sessionID).Scan(&cashInStr, &cashOutStr); err != nil {
		return nil, shared.Internal("Gagal menghitung pergerakan kas sesi.", err)
	}
	cashIn, _ := decimal.NewFromString(cashInStr)
	cashOut, _ := decimal.NewFromString(cashOutStr)

	netReturns := cashReturns.Sub(cashVoidedReturns)
	expectedCash := shared.RoundMoney(
		openingFloat.Add(cashSales).Sub(netReturns).Sub(cashVoidedSales).Add(cashIn).Sub(cashOut),
	)
	cashCount, err := cashCountJSON(in.Denominations, countedCash)
	if err != nil {
		return nil, err
	}
	variance := shared.RoundMoney(countedCash.Sub(expectedCash))
	if !variance.IsZero() && strings.TrimSpace(in.Notes) == "" {
		return nil, shared.BadRequest("Ada selisih kas. Isi catatan penjelasan sebelum menutup sesi.")
	}

	var varianceJournalIDPtr *string
	if !variance.IsZero() {
		if _, err := s.requireOpenPeriodTx(ctx, tx, postingDate); err != nil {
			return nil, err
		}
		varAcctID, err := resolveCashVarianceAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
		absVar := variance.Abs()
		memo := fmt.Sprintf("Selisih tutup kas sesi %s", sessionID)
		var lines []accounting.JournalLineInput
		if variance.IsPositive() {
			lines = []accounting.JournalLineInput{
				{AccountID: cashAccountID, BranchID: branchID, Debit: absVar, Credit: decimal.Zero, Memo: memo},
				{AccountID: varAcctID, BranchID: branchID, Debit: decimal.Zero, Credit: absVar, Memo: memo},
			}
		} else {
			lines = []accounting.JournalLineInput{
				{AccountID: varAcctID, BranchID: branchID, Debit: absVar, Credit: decimal.Zero, Memo: memo},
				{AccountID: cashAccountID, BranchID: branchID, Debit: decimal.Zero, Credit: absVar, Memo: memo},
			}
		}
		jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "JE",
			DefaultPrefix: "POSV",
			BranchID:      branchID,
			PostingDate:   postingDate,
			SourceType:    "pos_session_variance",
			SourceID:      sessionID,
			Purpose:       "close_variance",
			Memo:          memo,
			Lines:         lines,
		}, meta)
		if err != nil {
			return nil, err
		}
		varianceJournalIDPtr = &jeID
	}

	if _, err := tx.Exec(ctx, `
		UPDATE pos_session
		SET status = 'closed',
		    closed_at = now(),
		    closed_by = $2,
		    expected_cash = $3::numeric,
		    counted_cash = $4::numeric,
		    variance_amount = $5::numeric,
		    variance_journal_id = $6,
		    notes = COALESCE($7, notes),
		    cash_count = $8::jsonb,
		    version = version + 1
		WHERE id = $1
	`, sessionID, actor.ID, shared.FormatMoney(expectedCash), shared.FormatMoney(countedCash), shared.FormatMoney(variance), varianceJournalIDPtr, nullIfEmpty(in.Notes), cashCount); err != nil {
		return nil, shared.Internal("Gagal menutup sesi kasir.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "pos_session_close", "pos_session", &sessionID, &branchID, nil, map[string]any{
		"expectedCash":      shared.FormatMoney(expectedCash),
		"countedCash":       shared.FormatMoney(countedCash),
		"varianceAmount":    shared.FormatMoney(variance),
		"varianceJournalId": varianceJournalIDPtr,
	}, "Tutup sesi kasir", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit penutupan sesi.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan penutupan sesi.", err)
	}
	return s.GetSession(ctx, actor, sessionID)
}
