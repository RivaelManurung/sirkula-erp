package treasury

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Cheque adalah giro/cek mundur (FIN-20). Register ini hanya melacak status; uangnya dicatat
// lewat penerimaan/pembayaran biasa saat giro cair.
type Cheque struct {
	ID            string    `json:"id"`
	Number        string    `json:"number"`
	BranchID      string    `json:"branchId"`
	BranchName    string    `json:"branchName"`
	Direction     string    `json:"direction"`
	PartyID       string    `json:"partyId"`
	PartyName     string    `json:"partyName"`
	BankAccountID *string   `json:"bankAccountId"`
	BankAccount   string    `json:"bankAccountName"`
	BankName      string    `json:"bankName"`
	ChequeDate    string    `json:"chequeDate"`
	DueDate       string    `json:"dueDate"`
	Amount        string    `json:"amount"`
	Status        string    `json:"status"`
	DepositedAt   *string   `json:"depositedAt"`
	ClearedAt     *string   `json:"clearedAt"`
	BouncedAt     *string   `json:"bouncedAt"`
	BounceReason  *string   `json:"bounceReason"`
	Notes         string    `json:"notes"`
	Version       int       `json:"version"`
	CreatedAt     time.Time `json:"createdAt"`
}

// ChequeInput mencatat giro diterima (incoming) atau diberikan (outgoing).
type ChequeInput struct {
	Number        string `json:"number"`
	BranchID      string `json:"branchId"`
	Direction     string `json:"direction"`
	PartyID       string `json:"partyId"`
	BankAccountID string `json:"bankAccountId,omitempty"`
	BankName      string `json:"bankName,omitempty"`
	ChequeDate    string `json:"chequeDate"`
	DueDate       string `json:"dueDate"`
	Amount        string `json:"amount"`
	Notes         string `json:"notes,omitempty"`
}

// ChequeAction memindahkan status giro.
type ChequeAction struct {
	Version       int    `json:"version"`
	Date          string `json:"date"`
	BankAccountID string `json:"bankAccountId,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

const chequeSelect = `
	SELECT c.id, c.number, c.branch_id, b.name, c.direction, c.party_id, p.name, c.bank_account_id, COALESCE(ba.name, ''),
	       c.bank_name, c.cheque_date::text, c.due_date::text, c.amount::text, c.status, c.deposited_at::text,
	       c.cleared_at::text, c.bounced_at::text, c.bounce_reason, c.notes, c.version, c.created_at
	FROM post_dated_cheque c
	JOIN branch b ON b.id = c.branch_id
	JOIN party p ON p.id = c.party_id
	LEFT JOIN bank_account ba ON ba.id = c.bank_account_id`

func scanCheque(row pgx.Row) (*Cheque, error) {
	var c Cheque
	err := row.Scan(&c.ID, &c.Number, &c.BranchID, &c.BranchName, &c.Direction, &c.PartyID, &c.PartyName, &c.BankAccountID,
		&c.BankAccount, &c.BankName, &c.ChequeDate, &c.DueDate, &c.Amount, &c.Status, &c.DepositedAt, &c.ClearedAt,
		&c.BouncedAt, &c.BounceReason, &c.Notes, &c.Version, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ListCheques mendaftar giro pada cabang pengguna.
func (s *Service) ListCheques(ctx context.Context, actor *auth.Actor, branchID, status, direction string) ([]Cheque, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", branchID); err != nil {
		return nil, err
	}
	var w where
	w.add("c.branch_id = ANY(?)", actor.BranchIDs)
	w.eq("c.branch_id", branchID)
	w.eq("c.status", status)
	w.eq("c.direction", direction)
	return collect(ctx, s.pool, scanCheque, chequeSelect+w.sql()+" ORDER BY c.due_date, c.number", w.args...)
}

// GetCheque membaca satu giro.
func (s *Service) GetCheque(ctx context.Context, actor *auth.Actor, id string) (*Cheque, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", ""); err != nil {
		return nil, err
	}
	c, err := one(ctx, s.pool, scanCheque, "Giro tidak ditemukan.", chequeSelect+" WHERE c.id = $1", id)
	if err != nil {
		return nil, err
	}
	if !actor.HasBranch(c.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang giro ini.")
	}
	return c, nil
}

func checkBankAccount(ctx context.Context, q querier, id, branchID string) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bank_account WHERE id = $1 AND branch_id = $2 AND active)`, id, branchID).Scan(&ok); err != nil {
		return shared.Internal("Gagal membaca rekening.", err)
	}
	if !ok {
		return shared.BadRequest("Rekening bank tidak ditemukan pada cabang ini.")
	}
	return nil
}

// CreateCheque mencatat giro berstatus received.
func (s *Service) CreateCheque(ctx context.Context, actor *auth.Actor, in ChequeInput, meta system.AuditMeta) (*Cheque, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	in.Number = strings.TrimSpace(in.Number)
	if in.Direction == "" {
		in.Direction = "incoming"
	}
	if in.Number == "" || in.BranchID == "" || in.PartyID == "" || (in.Direction != "incoming" && in.Direction != "outgoing") {
		return nil, shared.BadRequest("Nomor giro, cabang, pihak, dan arah wajib diisi.")
	}
	if !validDate(in.ChequeDate) || !validDate(in.DueDate) || in.DueDate < in.ChequeDate {
		return nil, shared.BadRequest("Tanggal giro atau jatuh tempo tidak valid.")
	}
	amount, err := positiveMoney(in.Amount, "Nilai giro")
	if err != nil {
		return nil, err
	}
	if in.BankAccountID != "" {
		if err := checkBankAccount(ctx, s.pool, in.BankAccountID, in.BranchID); err != nil {
			return nil, err
		}
	}
	id := shared.NewID("pdc")
	var c *Cheque
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		// Kunci per nomor agar giro yang sama tidak tercatat dua kali bersamaan.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "pdc:"+in.Direction+":"+in.PartyID+":"+in.Number); err != nil {
			return shared.Internal("Gagal mengunci nomor giro.", err)
		}
		var dup bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM post_dated_cheque WHERE direction = $1 AND party_id = $2 AND number = $3 AND status <> 'bounced')`,
			in.Direction, in.PartyID, in.Number).Scan(&dup); err != nil {
			return shared.Internal("Gagal memeriksa nomor giro.", err)
		}
		if dup {
			return shared.Conflict("Giro dengan nomor ini sudah tercatat untuk pihak tersebut.")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO post_dated_cheque (id, number, branch_id, direction, party_id, bank_account_id, bank_name, cheque_date, due_date, amount, notes, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9::date, $10::numeric, $11, $12)
		`, id, in.Number, in.BranchID, in.Direction, in.PartyID, emptyToNil(in.BankAccountID), strings.TrimSpace(in.BankName),
			in.ChequeDate, in.DueDate, shared.FormatMoney(amount), strings.TrimSpace(in.Notes), actor.ID); err != nil {
			return writeError(err, "Giro sudah tercatat.", "Gagal mencatat giro.")
		}
		var err error
		if c, err = one(ctx, tx, scanCheque, "Giro tidak ditemukan.", chequeSelect+" WHERE c.id = $1", id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "cheque_create", "post_dated_cheque", id, &c.BranchID, nil, c, "Catat giro mundur", meta)
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// MoveCheque menjalankan received -> deposited -> cleared | bounced. action: deposit|clear|bounce.
func (s *Service) MoveCheque(ctx context.Context, actor *auth.Actor, id, action string, in ChequeAction, meta system.AuditMeta) (*Cheque, error) {
	if err := auth.Authorize(actor, "invoices_payments:post", ""); err != nil {
		return nil, err
	}
	rule, ok := map[string]struct{ from, to, column string }{
		"deposit": {"received", "deposited", "deposited_at"},
		"clear":   {"deposited", "cleared", "cleared_at"},
		"bounce":  {"deposited", "bounced", "bounced_at"},
	}[action]
	if !ok {
		return nil, shared.NotFound("Aksi giro tidak dikenal.")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if action == "bounce" && in.Reason == "" {
		return nil, shared.BadRequest("Alasan penolakan giro wajib diisi.")
	}
	if in.Date == "" {
		in.Date = shared.TodayDate(shared.DefaultTimezone)
	}
	if !validDate(in.Date) {
		return nil, shared.BadRequest("Tanggal tidak valid.")
	}
	var after *Cheque
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		before, err := one(ctx, tx, scanCheque, "Giro tidak ditemukan.", chequeSelect+" WHERE c.id = $1 FOR UPDATE OF c", id)
		if err != nil {
			return err
		}
		if !actor.HasBranch(before.BranchID) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang giro ini.")
		}
		if before.Version != in.Version {
			return shared.Conflict("Giro telah diubah pengguna lain. Muat ulang halaman.")
		}
		if before.Status != rule.from {
			return shared.Conflict("Aksi ini tidak berlaku untuk status giro saat ini.")
		}
		bank := before.BankAccountID
		if action == "deposit" {
			if in.BankAccountID != "" {
				if err := checkBankAccount(ctx, tx, in.BankAccountID, before.BranchID); err != nil {
					return err
				}
				bank = &in.BankAccountID
			}
			if bank == nil && before.Direction == "incoming" {
				return shared.BadRequest("Rekening setor wajib dipilih.")
			}
			if in.Date < before.ChequeDate {
				return shared.BadRequest("Tanggal setor sebelum tanggal giro.")
			}
		} else if before.DepositedAt != nil && in.Date < *before.DepositedAt {
			return shared.BadRequest("Tanggal tidak boleh sebelum tanggal setor.")
		}
		var reason *string
		if action == "bounce" {
			reason = &in.Reason
		}
		if _, err := tx.Exec(ctx, `UPDATE post_dated_cheque SET status = $2, `+rule.column+` = $3::date, bank_account_id = $4,
			bounce_reason = $5, version = version + 1, updated_at = now() WHERE id = $1`, id, rule.to, in.Date, bank, reason); err != nil {
			return shared.Internal("Gagal memperbarui giro.", err)
		}
		if after, err = one(ctx, tx, scanCheque, "Giro tidak ditemukan.", chequeSelect+" WHERE c.id = $1", id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "cheque_"+action, "post_dated_cheque", id, &after.BranchID, before, after, in.Reason, meta)
	})
	if err != nil {
		return nil, err
	}
	return after, nil
}
