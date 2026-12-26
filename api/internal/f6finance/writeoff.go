package f6finance

import (
	"context"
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

// Writeoff adalah dokumen penghapusan piutang (FIN-19).
type Writeoff struct {
	ID               string     `json:"id"`
	Number           string     `json:"number"`
	BranchID         string     `json:"branchId"`
	BranchName       string     `json:"branchName"`
	CustomerID       string     `json:"customerId"`
	CustomerName     string     `json:"customerName"`
	SalesInvoiceID   string     `json:"salesInvoiceId"`
	InvoiceNumber    string     `json:"invoiceNumber"`
	PostingDate      string     `json:"postingDate"`
	Amount           string     `json:"amount"`
	ExpenseAccountID string     `json:"expenseAccountId"`
	Reason           string     `json:"reason"`
	Status           string     `json:"status"`
	ApprovedBy       *string    `json:"approvedBy"`
	ApprovedAt       *time.Time `json:"approvedAt"`
	JournalID        *string    `json:"journalId"`
	CancelReason     *string    `json:"cancelReason"`
	Version          int        `json:"version"`
	CreatedBy        string     `json:"createdBy"`
	CreatedAt        time.Time  `json:"createdAt"`
}

// WriteoffInput mengajukan penghapusan piutang. Amount kosong berarti seluruh sisa faktur.
type WriteoffInput struct {
	SalesInvoiceID   string `json:"salesInvoiceId"`
	PostingDate      string `json:"postingDate"`
	Amount           string `json:"amount,omitempty"`
	ExpenseAccountID string `json:"expenseAccountId,omitempty"`
	Reason           string `json:"reason"`
}

const writeoffSelect = `
	SELECT w.id, COALESCE(w.number, ''), w.branch_id, b.name, w.customer_id, p.name, w.sales_invoice_id,
	       COALESCE(si.doc_number, ''), w.posting_date::text, w.amount::text, w.expense_account_id, w.reason, w.status,
	       w.approved_by, w.approved_at, w.journal_id, w.cancel_reason, w.version, w.created_by, w.created_at
	FROM bad_debt_writeoff w
	JOIN branch b ON b.id = w.branch_id
	JOIN party p ON p.id = w.customer_id
	LEFT JOIN sales_invoice si ON si.id = w.sales_invoice_id`

func scanWriteoff(row pgx.Row) (*Writeoff, error) {
	var w Writeoff
	err := row.Scan(&w.ID, &w.Number, &w.BranchID, &w.BranchName, &w.CustomerID, &w.CustomerName, &w.SalesInvoiceID,
		&w.InvoiceNumber, &w.PostingDate, &w.Amount, &w.ExpenseAccountID, &w.Reason, &w.Status,
		&w.ApprovedBy, &w.ApprovedAt, &w.JournalID, &w.CancelReason, &w.Version, &w.CreatedBy, &w.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &w, nil
}

var writeoffView = []string{"invoices_payments:view", "accounting:view"}

// ListWriteoffs mendaftar penghapusan piutang pada cabang pengguna.
func (s *Service) ListWriteoffs(ctx context.Context, actor *auth.Actor, branchID, status string) ([]Writeoff, error) {
	if err := auth.AuthorizeAny(actor, writeoffView, branchID); err != nil {
		return nil, err
	}
	var w where
	w.add("w.branch_id = ANY(?)", actor.BranchIDs)
	w.eq("w.branch_id", branchID)
	w.eq("w.status", status)
	return collect(ctx, s.pool, scanWriteoff, writeoffSelect+w.sql()+" ORDER BY w.created_at DESC", w.args...)
}

// GetWriteoff membaca satu dokumen.
func (s *Service) GetWriteoff(ctx context.Context, actor *auth.Actor, id string) (*Writeoff, error) {
	if err := auth.AuthorizeAny(actor, writeoffView, ""); err != nil {
		return nil, err
	}
	w, err := one(ctx, s.pool, scanWriteoff, "Penghapusan piutang tidak ditemukan.", writeoffSelect+" WHERE w.id = $1", id)
	if err != nil {
		return nil, err
	}
	if !actor.HasBranch(w.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang dokumen ini.")
	}
	return w, nil
}

type receivable struct {
	branchID, customerID, accountID string
	outstanding                     decimal.Decimal
}

// lockReceivableTx mengunci faktur terposting lalu menghitung sisa piutangnya.
func lockReceivableTx(ctx context.Context, tx pgx.Tx, invoiceID string) (receivable, error) {
	var r receivable
	var status, outstanding string
	err := tx.QueryRow(ctx, `SELECT branch_id, customer_id, status FROM sales_invoice WHERE id = $1 FOR UPDATE`, invoiceID).
		Scan(&r.branchID, &r.customerID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, shared.NotFound("Faktur penjualan tidak ditemukan.")
	}
	if err != nil {
		return r, shared.Internal("Gagal mengunci faktur.", err)
	}
	if status != "posted" {
		return r, shared.Conflict("Hanya faktur terposting yang piutangnya dapat dihapus.")
	}
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(sum(amount), 0)::text, COALESCE(min(account_id), '')
		FROM open_item_entry WHERE kind = 'receivable' AND target_type = 'sales_invoice' AND target_id = $1
	`, invoiceID).Scan(&outstanding, &r.accountID); err != nil {
		return r, shared.Internal("Gagal menghitung sisa piutang.", err)
	}
	r.outstanding = dec(outstanding)
	if !r.outstanding.IsPositive() {
		return r, shared.Conflict("Faktur ini tidak memiliki sisa piutang.")
	}
	return r, nil
}

// CreateWriteoff membuat draft penghapusan piutang.
func (s *Service) CreateWriteoff(ctx context.Context, actor *auth.Actor, in WriteoffInput, meta system.AuditMeta) (*Writeoff, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:create", "accounting:create"}, ""); err != nil {
		return nil, err
	}
	in.Reason = strings.TrimSpace(in.Reason)
	in.PostingDate = strings.TrimSpace(in.PostingDate)
	in.SalesInvoiceID = strings.TrimSpace(in.SalesInvoiceID)
	if in.SalesInvoiceID == "" || in.Reason == "" || !validDate(in.PostingDate) {
		return nil, shared.BadRequest("Faktur, tanggal, dan alasan wajib diisi.")
	}
	expense := strings.TrimSpace(in.ExpenseAccountID)
	if expense == "" {
		expense = mappedAccount(ctx, s.pool, "bad_debt", "expense")
	}
	acc, err := postableAccount(ctx, s.pool, expense, "Akun beban penghapusan")
	if err != nil {
		return nil, err
	}
	if acc.RootType != "expense" {
		return nil, shared.BadRequest("Akun penghapusan harus akun beban.")
	}

	id := shared.NewID("bdw")
	var doc *Writeoff
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		r, err := lockReceivableTx(ctx, tx, in.SalesInvoiceID)
		if err != nil {
			return err
		}
		if !actor.HasBranch(r.branchID) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang faktur ini.")
		}
		amount := r.outstanding
		if strings.TrimSpace(in.Amount) != "" {
			if amount, err = positiveMoney(in.Amount, "Nilai dihapus"); err != nil {
				return err
			}
		}
		if amount.GreaterThan(r.outstanding) {
			return shared.BadRequest("Nilai dihapus melebihi sisa piutang " + shared.FormatMoney(r.outstanding) + ".")
		}
		number, err := accounting.NextDocNumberTx(ctx, tx, "BDW", r.branchID, in.PostingDate, "BDW")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO bad_debt_writeoff (id, number, branch_id, customer_id, sales_invoice_id, posting_date, amount, expense_account_id, reason, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::date, $7::numeric, $8, $9, $10)
		`, id, number, r.branchID, r.customerID, in.SalesInvoiceID, in.PostingDate, shared.FormatMoney(amount), expense, in.Reason, actor.ID); err != nil {
			return writeError(err, "Nomor penghapusan sudah ada.", "Gagal membuat penghapusan piutang.")
		}
		if doc, err = one(ctx, tx, scanWriteoff, "Dokumen tidak ditemukan.", writeoffSelect+" WHERE w.id = $1", id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "bad_debt_create", "bad_debt_writeoff", id, &doc.BranchID, nil, doc, in.Reason, meta)
	})
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// transition mengunci dokumen, memeriksa cabang dan versi, lalu menjalankan fn.
// done = status yang membuat permintaan ulang dianggap sudah berhasil (idempoten).
func (s *Service) transition(ctx context.Context, actor *auth.Actor, id string, version int, done, action, reason string,
	meta system.AuditMeta, fn func(pgx.Tx, *Writeoff) error) (*Writeoff, error) {
	var after *Writeoff
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		before, err := one(ctx, tx, scanWriteoff, "Penghapusan piutang tidak ditemukan.", writeoffSelect+" WHERE w.id = $1 FOR UPDATE OF w", id)
		if err != nil {
			return err
		}
		if !actor.HasBranch(before.BranchID) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang dokumen ini.")
		}
		if before.Status == done {
			after = before
			return nil
		}
		if before.Version != version {
			return shared.Conflict("Dokumen telah diubah pengguna lain. Muat ulang halaman.")
		}
		if err := fn(tx, before); err != nil {
			return err
		}
		if after, err = one(ctx, tx, scanWriteoff, "Dokumen tidak ditemukan.", writeoffSelect+" WHERE w.id = $1", id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, action, "bad_debt_writeoff", id, &after.BranchID, before, after, reason, meta)
	})
	if err != nil {
		return nil, err
	}
	return after, nil
}

// ApproveWriteoff menyetujui draft; penyetuju harus berbeda dari pengaju (AC-10).
func (s *Service) ApproveWriteoff(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*Writeoff, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:approve", "accounting:approve"}, ""); err != nil {
		return nil, err
	}
	return s.transition(ctx, actor, id, version, "approved", "bad_debt_approve", "Setujui penghapusan piutang", meta, func(tx pgx.Tx, w *Writeoff) error {
		if w.Status != "draft" {
			return shared.Conflict("Hanya draft yang dapat disetujui.")
		}
		if w.CreatedBy == actor.ID {
			return shared.Forbidden("Pengaju tidak boleh menyetujui penghapusannya sendiri.")
		}
		_, err := tx.Exec(ctx, `UPDATE bad_debt_writeoff SET status = 'approved', approved_by = $2, approved_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, w.ID, actor.ID)
		if err != nil {
			return shared.Internal("Gagal menyetujui.", err)
		}
		return nil
	})
}

func openItemTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, w *Writeoff, accountID, sourceType, journalID string, amount decimal.Decimal) error {
	return accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{{
		Kind: "receivable", PartyID: w.CustomerID, AccountID: accountID, BranchID: w.BranchID,
		SourceType: sourceType, SourceID: w.ID, TargetType: "sales_invoice", TargetID: w.SalesInvoiceID,
		Amount: amount, PostingDate: w.PostingDate, JournalEntryID: journalID,
	}})
}

// PostWriteoff memposting Dr Beban / Cr Piutang dan mengurangi open item.
func (s *Service) PostWriteoff(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*Writeoff, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:post", "accounting:post"}, ""); err != nil {
		return nil, err
	}
	return s.transition(ctx, actor, id, version, "posted", "bad_debt_post", "Posting penghapusan piutang", meta, func(tx pgx.Tx, w *Writeoff) error {
		if w.Status != "approved" {
			return shared.Conflict("Penghapusan piutang harus disetujui sebelum diposting.")
		}
		r, err := lockReceivableTx(ctx, tx, w.SalesInvoiceID)
		if err != nil {
			return err
		}
		amount := dec(w.Amount)
		if amount.GreaterThan(r.outstanding) {
			return shared.Conflict("Sisa piutang faktur sudah berkurang menjadi " + shared.FormatMoney(r.outstanding) + ".")
		}
		memo := "Penghapusan piutang " + w.Number
		jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType: "JE", DefaultPrefix: "JE", BranchID: w.BranchID, PostingDate: w.PostingDate,
			SourceType: "bad_debt_writeoff", SourceID: w.ID, Purpose: "post", Memo: memo,
			Lines: []accounting.JournalLineInput{
				{AccountID: w.ExpenseAccountID, BranchID: w.BranchID, Debit: amount, Memo: memo},
				{AccountID: r.accountID, BranchID: w.BranchID, PartyID: w.CustomerID, Credit: amount, Memo: memo},
			},
		}, meta)
		if err != nil {
			return err
		}
		if err := openItemTx(ctx, tx, actor, w, r.accountID, "bad_debt_writeoff", jeID, amount.Neg()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE bad_debt_writeoff SET status = 'posted', journal_id = $2, version = version + 1, updated_at = now() WHERE id = $1`, w.ID, jeID); err != nil {
			return shared.Internal("Gagal memperbarui status.", err)
		}
		return nil
	})
}

// CancelWriteoff membatalkan; dokumen terposting dibalik dengan jurnal dan open item lawan.
func (s *Service) CancelWriteoff(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*Writeoff, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:cancel", "accounting:cancel"}, ""); err != nil {
		return nil, err
	}
	if reason = strings.TrimSpace(reason); reason == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	return s.transition(ctx, actor, id, version, "cancelled", "bad_debt_cancel", reason, meta, func(tx pgx.Tx, w *Writeoff) error {
		if w.Status == "posted" {
			amount := dec(w.Amount)
			var accountID string
			if err := tx.QueryRow(ctx, `SELECT account_id FROM open_item_entry WHERE source_type = 'bad_debt_writeoff' AND source_id = $1`, w.ID).Scan(&accountID); err != nil {
				return shared.Internal("Gagal membaca open item asal.", err)
			}
			memo := "Pembatalan penghapusan piutang " + w.Number
			jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
				DocType: "JE", DefaultPrefix: "JE", BranchID: w.BranchID, PostingDate: w.PostingDate,
				SourceType: "bad_debt_writeoff", SourceID: w.ID, Purpose: "reverse", ReversesID: *w.JournalID, Memo: memo,
				Lines: []accounting.JournalLineInput{
					{AccountID: accountID, BranchID: w.BranchID, PartyID: w.CustomerID, Debit: amount, Memo: memo},
					{AccountID: w.ExpenseAccountID, BranchID: w.BranchID, Credit: amount, Memo: memo},
				},
			}, meta)
			if err != nil {
				return err
			}
			if err := openItemTx(ctx, tx, actor, w, accountID, "bad_debt_writeoff_cancel", jeID, amount); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE bad_debt_writeoff SET status = 'cancelled', cancel_reason = $2, version = version + 1, updated_at = now() WHERE id = $1`, w.ID, reason); err != nil {
			return shared.Internal("Gagal membatalkan.", err)
		}
		return nil
	})
}
