package sales

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// ReceiptDeductionInput represents a deduction line on a customer receipt.
type ReceiptDeductionInput struct {
	Type              string `json:"type"` // pph | bank_fee | rounding | other
	Amount            string `json:"amount"`
	WithholdingTypeID string `json:"withholdingTypeId,omitempty"`
	AccountID         string `json:"accountId,omitempty"`
	SlipNo            string `json:"slipNo,omitempty"`
	SlipDate          string `json:"slipDate,omitempty"`
	Notes             string `json:"notes,omitempty"`
}

// ReceiptAllocationInput represents an invoice allocation request.
type ReceiptAllocationInput struct {
	InvoiceID string `json:"invoiceId"`
	Amount    string `json:"amount"`
}

// CustomerReceiptInput represents a customer receipt create/update payload (SAL-08).
type CustomerReceiptInput struct {
	BranchID      string                   `json:"branchId"`
	CustomerID    string                   `json:"customerId"`
	Kind          string                   `json:"kind,omitempty"` // receipt | advance
	BankAccountID string                   `json:"bankAccountId"`
	DocDate       string                   `json:"docDate,omitempty"`
	PostingDate   string                   `json:"postingDate,omitempty"`
	ReferenceNo   string                   `json:"referenceNo,omitempty"`
	Currency      string                   `json:"currency,omitempty"`
	Amount        string                   `json:"amount"`
	Notes         string                   `json:"notes,omitempty"`
	Deductions    []ReceiptDeductionInput  `json:"deductions,omitempty"`
	Allocations   []ReceiptAllocationInput `json:"allocations,omitempty"`
}

// ReceiptDeduction is a stored deduction row.
type ReceiptDeduction struct {
	ID                string  `json:"id"`
	Type              string  `json:"type"`
	Amount            string  `json:"amount"`
	WithholdingTypeID *string `json:"withholdingTypeId"`
	AccountID         *string `json:"accountId"`
	SlipNo            *string `json:"slipNo"`
	SlipDate          *string `json:"slipDate"`
	Notes             *string `json:"notes"`
}

// ReceiptAllocation is a stored allocation row.
type ReceiptAllocation struct {
	ID                    string     `json:"id"`
	ReceiptID             string     `json:"receiptId"`
	InvoiceID             string     `json:"invoiceId"`
	InvoiceNumber         string     `json:"invoiceNumber,omitempty"`
	Amount                string     `json:"amount"`
	Status                string     `json:"status"`
	JournalEntryID        *string    `json:"journalEntryId"`
	ReleaseJournalEntryID *string    `json:"releaseJournalEntryId"`
	ReleaseReason         *string    `json:"releaseReason"`
	ReleasedBy            *string    `json:"releasedBy"`
	ReleasedAt            *time.Time `json:"releasedAt"`
	CreatedBy             string     `json:"createdBy"`
	CreatedAt             time.Time  `json:"createdAt"`
}

// CustomerReceipt is the full customer receipt DTO (SAL-08, FIN-06).
type CustomerReceipt struct {
	ID                     string              `json:"id"`
	DocNumber              *string             `json:"docNumber"`
	BranchID               string              `json:"branchId"`
	BranchName             string              `json:"branchName,omitempty"`
	CustomerID             string              `json:"customerId"`
	CustomerCode           string              `json:"customerCode,omitempty"`
	CustomerName           string              `json:"customerName,omitempty"`
	Kind                   string              `json:"kind"`
	BankAccountID          string              `json:"bankAccountId"`
	BankAccountName        string              `json:"bankAccountName,omitempty"`
	DocDate                string              `json:"docDate"`
	PostingDate            string              `json:"postingDate"`
	ReferenceNo            *string             `json:"referenceNo"`
	Currency               string              `json:"currency"`
	Amount                 string              `json:"amount"`
	DeductionTotal         string              `json:"deductionTotal"`
	BankAmount             string              `json:"bankAmount"`
	AllocatedAmount        string              `json:"allocatedAmount"`
	UnallocatedAmount      string              `json:"unallocatedAmount"`
	JournalEntryID         *string             `json:"journalEntryId"`
	ReversalJournalEntryID *string             `json:"reversalJournalEntryId"`
	Status                 string              `json:"status"`
	Version                int                 `json:"version"`
	PrintCount             int                 `json:"printCount"`
	Notes                  *string             `json:"notes"`
	CancelReason           *string             `json:"cancelReason"`
	CreatedBy              string              `json:"createdBy"`
	PostedBy               *string             `json:"postedBy"`
	PostedAt               *time.Time          `json:"postedAt"`
	CancelledBy            *string             `json:"cancelledBy"`
	CancelledAt            *time.Time          `json:"cancelledAt"`
	CreatedAt              time.Time           `json:"createdAt"`
	UpdatedAt              time.Time           `json:"updatedAt"`
	Deductions             []ReceiptDeduction  `json:"deductions"`
	Allocations            []ReceiptAllocation `json:"allocations"`
}

// TaxWithholdingSlipInput represents a TAX-04 withholding slip payload.
type TaxWithholdingSlipInput struct {
	BranchID          string `json:"branchId"`
	PartyID           string `json:"partyId"`
	InvoiceID         string `json:"invoiceId,omitempty"`
	ReceiptID         string `json:"receiptId,omitempty"`
	WithholdingTypeID string `json:"withholdingTypeId,omitempty"`
	SlipNumber        string `json:"slipNumber"`
	SlipDate          string `json:"slipDate"`
	BaseAmount        string `json:"baseAmount,omitempty"`
	TaxAmount         string `json:"taxAmount"`
	Notes             string `json:"notes,omitempty"`
}

// TaxWithholdingSlip is a stored customer withholding slip (TAX-04).
type TaxWithholdingSlip struct {
	ID                string    `json:"id"`
	BranchID          string    `json:"branchId"`
	PartyID           string    `json:"partyId"`
	PartyName         string    `json:"partyName,omitempty"`
	InvoiceID         *string   `json:"invoiceId"`
	InvoiceNumber     string    `json:"invoiceNumber,omitempty"`
	ReceiptID         *string   `json:"receiptId"`
	ReceiptNumber     string    `json:"receiptNumber,omitempty"`
	WithholdingTypeID *string   `json:"withholdingTypeId"`
	SlipNumber        string    `json:"slipNumber"`
	SlipDate          string    `json:"slipDate"`
	BaseAmount        string    `json:"baseAmount"`
	TaxAmount         string    `json:"taxAmount"`
	Notes             *string   `json:"notes"`
	CreatedBy         string    `json:"createdBy"`
	CreatedAt         time.Time `json:"createdAt"`
}

func resolveDeductionAccountTx(ctx context.Context, tx pgx.Tx, d ReceiptDeductionInput) (string, error) {
	if strings.TrimSpace(d.AccountID) != "" {
		return strings.TrimSpace(d.AccountID), nil
	}
	if d.Type == "pph" && strings.TrimSpace(d.WithholdingTypeID) != "" {
		var accID string
		if err := tx.QueryRow(ctx, `SELECT account_id FROM withholding_tax WHERE id = $1`, d.WithholdingTypeID).Scan(&accID); err == nil && accID != "" {
			return accID, nil
		}
	}
	switch d.Type {
	case "pph":
		return resolveAccountTx(ctx, tx, "sales", "withholding_account", "tax_prepaid")
	case "bank_fee":
		return resolveAccountTx(ctx, tx, "sales", "bank_fee_account", "expense")
	case "rounding":
		return resolveAccountTx(ctx, tx, "sales", "rounding_account", "expense")
	default:
		return resolveAccountTx(ctx, tx, "sales", "other_deduction_account", "expense")
	}
}

func (s *Service) ListCustomerReceipts(ctx context.Context, actor *auth.Actor, branchID, customerID, status, kind string, limit, offset int) ([]CustomerReceipt, int, error) {
	if err := requirePerm(actor, "invoices_payments", "view"); err != nil {
		return nil, 0, err
	}
	if branchID != "" {
		if err := requireBranch(actor, branchID); err != nil {
			return nil, 0, err
		}
	}
	limit, offset = normalizePaging(limit, offset)
	where := `WHERE cr.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if branchID != "" {
		where += fmt.Sprintf(" AND cr.branch_id = $%d", idx)
		args = append(args, branchID)
		idx++
	}
	if customerID != "" {
		where += fmt.Sprintf(" AND cr.customer_id = $%d", idx)
		args = append(args, customerID)
		idx++
	}
	if status != "" {
		where += fmt.Sprintf(" AND cr.status = $%d", idx)
		args = append(args, status)
		idx++
	}
	if kind != "" {
		where += fmt.Sprintf(" AND cr.kind = $%d", idx)
		args = append(args, kind)
		idx++
	}
	// B-18: peran sales hanya melihat penerimaan milik pelanggan sendiri atau tanpa pemilik.
	if isOwnerScoped(actor) {
		where += fmt.Sprintf(" AND EXISTS (SELECT 1 FROM party po WHERE po.id = cr.customer_id AND (po.owner_id IS NULL OR po.owner_id = $%d))", idx)
		args = append(args, actor.ID)
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM customer_receipt cr `+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung penerimaan pelanggan.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT cr.id, cr.doc_number, cr.branch_id, COALESCE(b.name,''),
		       cr.customer_id, COALESCE(p.code,''), COALESCE(p.name,''),
		       cr.kind, cr.bank_account_id, COALESCE(ba.name,''),
		       cr.doc_date::text, cr.posting_date::text, cr.reference_no, cr.currency,
		       cr.amount::text, cr.deduction_total::text, cr.bank_amount::text,
		       cr.journal_entry_id, cr.reversal_journal_entry_id, cr.status, cr.version, cr.print_count,
		       cr.notes, cr.cancel_reason, cr.created_by, cr.posted_by, cr.posted_at, cr.cancelled_by, cr.cancelled_at,
		       cr.created_at, cr.updated_at,
		       COALESCE((SELECT sum(a.amount) FROM customer_receipt_allocation a WHERE a.receipt_id = cr.id AND a.status = 'aktif'), 0)::text
		FROM customer_receipt cr
		LEFT JOIN branch b ON b.id = cr.branch_id
		LEFT JOIN party p ON p.id = cr.customer_id
		LEFT JOIN bank_account ba ON ba.id = cr.bank_account_id
		%s
		ORDER BY cr.posting_date DESC, cr.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar penerimaan pelanggan.", err)
	}
	defer rows.Close()

	out := []CustomerReceipt{}
	for rows.Next() {
		var r CustomerReceipt
		var allocStr string
		if err := rows.Scan(
			&r.ID, &r.DocNumber, &r.BranchID, &r.BranchName,
			&r.CustomerID, &r.CustomerCode, &r.CustomerName,
			&r.Kind, &r.BankAccountID, &r.BankAccountName,
			&r.DocDate, &r.PostingDate, &r.ReferenceNo, &r.Currency,
			&r.Amount, &r.DeductionTotal, &r.BankAmount,
			&r.JournalEntryID, &r.ReversalJournalEntryID, &r.Status, &r.Version, &r.PrintCount,
			&r.Notes, &r.CancelReason, &r.CreatedBy, &r.PostedBy, &r.PostedAt, &r.CancelledBy, &r.CancelledAt,
			&r.CreatedAt, &r.UpdatedAt, &allocStr,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai penerimaan pelanggan.", err)
		}
		alloc := mustDec(allocStr)
		unalloc := mustDec(r.Amount).Sub(alloc)
		if unalloc.IsNegative() {
			unalloc = decimal.Zero
		}
		r.AllocatedAmount = moneyStr(alloc)
		r.UnallocatedAmount = moneyStr(unalloc)
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *Service) GetCustomerReceipt(ctx context.Context, actor *auth.Actor, id string) (*CustomerReceipt, error) {
	if err := requirePerm(actor, "invoices_payments", "view"); err != nil {
		return nil, err
	}
	var r CustomerReceipt
	err := s.pool.QueryRow(ctx, `
		SELECT cr.id, cr.doc_number, cr.branch_id, COALESCE(b.name,''),
		       cr.customer_id, COALESCE(p.code,''), COALESCE(p.name,''),
		       cr.kind, cr.bank_account_id, COALESCE(ba.name,''),
		       cr.doc_date::text, cr.posting_date::text, cr.reference_no, cr.currency,
		       cr.amount::text, cr.deduction_total::text, cr.bank_amount::text,
		       cr.journal_entry_id, cr.reversal_journal_entry_id, cr.status, cr.version, cr.print_count,
		       cr.notes, cr.cancel_reason, cr.created_by, cr.posted_by, cr.posted_at, cr.cancelled_by, cr.cancelled_at,
		       cr.created_at, cr.updated_at
		FROM customer_receipt cr
		LEFT JOIN branch b ON b.id = cr.branch_id
		LEFT JOIN party p ON p.id = cr.customer_id
		LEFT JOIN bank_account ba ON ba.id = cr.bank_account_id
		WHERE cr.id = $1
	`, id).Scan(
		&r.ID, &r.DocNumber, &r.BranchID, &r.BranchName,
		&r.CustomerID, &r.CustomerCode, &r.CustomerName,
		&r.Kind, &r.BankAccountID, &r.BankAccountName,
		&r.DocDate, &r.PostingDate, &r.ReferenceNo, &r.Currency,
		&r.Amount, &r.DeductionTotal, &r.BankAmount,
		&r.JournalEntryID, &r.ReversalJournalEntryID, &r.Status, &r.Version, &r.PrintCount,
		&r.Notes, &r.CancelReason, &r.CreatedBy, &r.PostedBy, &r.PostedAt, &r.CancelledBy, &r.CancelledAt,
		&r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penerimaan pelanggan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca penerimaan pelanggan.", err)
	}
	if err := requireBranch(actor, r.BranchID); err != nil {
		return nil, err
	}
	if isOwnerScoped(actor) {
		var ownerID *string
		_ = s.pool.QueryRow(ctx, `SELECT owner_id FROM party WHERE id = $1`, r.CustomerID).Scan(&ownerID)
		if ownerID != nil && strings.TrimSpace(*ownerID) != "" && strings.TrimSpace(*ownerID) != actor.ID {
			return nil, shared.Forbidden("Anda tidak memiliki akses ke penerimaan pelanggan milik pengguna lain.")
		}
	}

	drows, err := s.pool.Query(ctx, `
		SELECT id, type, amount::text, withholding_type_id, account_id, slip_no, slip_date::text, notes
		FROM customer_receipt_deduction WHERE receipt_id = $1 ORDER BY id ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca potongan penerimaan.", err)
	}
	defer drows.Close()
	r.Deductions = []ReceiptDeduction{}
	for drows.Next() {
		var d ReceiptDeduction
		if err := drows.Scan(&d.ID, &d.Type, &d.Amount, &d.WithholdingTypeID, &d.AccountID, &d.SlipNo, &d.SlipDate, &d.Notes); err == nil {
			r.Deductions = append(r.Deductions, d)
		}
	}

	arows, err := s.pool.Query(ctx, `
		SELECT a.id, a.receipt_id, a.invoice_id, COALESCE(si.doc_number,''), a.amount::text, a.status,
		       a.journal_entry_id, a.release_journal_entry_id, a.release_reason, a.released_by, a.released_at,
		       a.created_by, a.created_at
		FROM customer_receipt_allocation a
		LEFT JOIN sales_invoice si ON si.id = a.invoice_id
		WHERE a.receipt_id = $1 ORDER BY a.created_at ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alokasi penerimaan.", err)
	}
	defer arows.Close()
	r.Allocations = []ReceiptAllocation{}
	allocSum := decimal.Zero
	for arows.Next() {
		var a ReceiptAllocation
		if err := arows.Scan(&a.ID, &a.ReceiptID, &a.InvoiceID, &a.InvoiceNumber, &a.Amount, &a.Status,
			&a.JournalEntryID, &a.ReleaseJournalEntryID, &a.ReleaseReason, &a.ReleasedBy, &a.ReleasedAt,
			&a.CreatedBy, &a.CreatedAt); err == nil {
			if a.Status == "aktif" {
				allocSum = allocSum.Add(mustDec(a.Amount))
			}
			r.Allocations = append(r.Allocations, a)
		}
	}
	r.AllocatedAmount = moneyStr(allocSum)
	unalloc := mustDec(r.Amount).Sub(allocSum)
	if unalloc.IsNegative() {
		unalloc = decimal.Zero
	}
	r.UnallocatedAmount = moneyStr(unalloc)
	return &r, nil
}

func validateReceiptInput(in CustomerReceiptInput) (kind string, amount, dedTotal, bankAmt decimal.Decimal, err error) {
	kind = strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "receipt"
	}
	if kind != "receipt" && kind != "advance" {
		return "", decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest("Jenis penerimaan harus 'receipt' atau 'advance'.")
	}
	amount, err = shared.ParseMoney(in.Amount)
	if err != nil || !amount.IsPositive() {
		return "", decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest("Jumlah penerimaan harus lebih dari 0.")
	}
	for i, d := range in.Deductions {
		if d.Type != "pph" && d.Type != "bank_fee" && d.Type != "rounding" && d.Type != "other" {
			return "", decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest(fmt.Sprintf("Potongan %d: tipe tidak valid.", i+1))
		}
		da, derr := shared.ParseMoney(d.Amount)
		if derr != nil || !da.IsPositive() {
			return "", decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest(fmt.Sprintf("Potongan %d: jumlah harus lebih dari 0.", i+1))
		}
		dedTotal = dedTotal.Add(da)
	}
	bankAmt = amount.Sub(dedTotal)
	if bankAmt.IsNegative() {
		return "", decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest("Total potongan melebihi jumlah penerimaan.")
	}
	allocTotal := decimal.Zero
	seen := map[string]bool{}
	for i, a := range in.Allocations {
		if seen[strings.TrimSpace(a.InvoiceID)] {
			return "", decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest(fmt.Sprintf("Alokasi %d: faktur yang sama dipilih dua kali.", i+1))
		}
		seen[strings.TrimSpace(a.InvoiceID)] = true
		if strings.TrimSpace(a.InvoiceID) == "" {
			return "", decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest(fmt.Sprintf("Alokasi %d: faktur wajib dipilih.", i+1))
		}
		aa, aerr := shared.ParseMoney(a.Amount)
		if aerr != nil || !aa.IsPositive() {
			return "", decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest(fmt.Sprintf("Alokasi %d: jumlah harus lebih dari 0.", i+1))
		}
		allocTotal = allocTotal.Add(aa)
	}
	if allocTotal.GreaterThan(amount) {
		return "", decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest("Total alokasi melebihi jumlah penerimaan.")
	}
	return kind, amount, dedTotal, bankAmt, nil
}

func (s *Service) CreateCustomerReceipt(ctx context.Context, actor *auth.Actor, in CustomerReceiptInput, meta system.AuditMeta) (*CustomerReceipt, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.CustomerID = strings.TrimSpace(in.CustomerID)
	in.BankAccountID = strings.TrimSpace(in.BankAccountID)
	if in.BranchID == "" || in.CustomerID == "" || in.BankAccountID == "" {
		return nil, shared.BadRequest("Cabang, pelanggan, dan rekening bank wajib diisi.")
	}
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	postingDate := defaultDate(in.PostingDate)
	if !validDate(docDate) || !validDate(postingDate) {
		return nil, shared.BadRequest("Format tanggal tidak valid.")
	}
	kind, amount, dedTotal, bankAmt, err := validateReceiptInput(in)
	if err != nil {
		return nil, err
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "IDR"
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	id := shared.NewID("cr")
	_, err = tx.Exec(ctx, `
		INSERT INTO customer_receipt (
			id, branch_id, customer_id, kind, bank_account_id,
			doc_date, posting_date, reference_no, currency,
			amount, deduction_total, bank_amount, notes, status, version, created_by
		) VALUES (
			$1, $2, $3, $4, $5,
			$6::date, $7::date, $8, $9,
			$10::numeric, $11::numeric, $12::numeric, $13, 'draft', 1, $14
		)
	`, id, in.BranchID, in.CustomerID, kind, in.BankAccountID,
		docDate, postingDate, strPtr(in.ReferenceNo), currency,
		moneyStr(amount), moneyStr(dedTotal), moneyStr(bankAmt), strPtr(in.Notes), actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan penerimaan pelanggan.", err)
	}

	for _, d := range in.Deductions {
		accID, err := resolveDeductionAccountTx(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO customer_receipt_deduction (
				id, receipt_id, type, amount, withholding_type_id, account_id, slip_no, slip_date, notes
			) VALUES ($1, $2, $3, $4::numeric, $5, $6, $7, $8::date, $9)
		`, shared.NewID("crd"), id, d.Type, moneyStr(mustDec(d.Amount)), strPtr(d.WithholdingTypeID), strPtr(accID), strPtr(d.SlipNo), strPtr(d.SlipDate), strPtr(d.Notes))
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan potongan penerimaan.", err)
		}
	}
	for _, a := range in.Allocations {
		_, err = tx.Exec(ctx, `
			INSERT INTO customer_receipt_allocation (id, receipt_id, invoice_id, amount, status, created_by)
			VALUES ($1, $2, $3, $4::numeric, 'aktif', $5)
		`, shared.NewID("cra"), id, strings.TrimSpace(a.InvoiceID), moneyStr(mustDec(a.Amount)), actor.ID)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan alokasi penerimaan.", err)
		}
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "customer_receipt_create", "customer_receipt", &id, &in.BranchID, nil, map[string]any{"amount": moneyStr(amount), "kind": kind}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCustomerReceipt(ctx, actor, id)
}

func (s *Service) UpdateCustomerReceipt(ctx context.Context, actor *auth.Actor, id string, version int, in CustomerReceiptInput, meta system.AuditMeta) (*CustomerReceipt, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	kind, amount, dedTotal, bankAmt, err := validateReceiptInput(in)
	if err != nil {
		return nil, err
	}
	docDate := defaultDate(in.DocDate)
	postingDate := defaultDate(in.PostingDate)
	if !validDate(docDate) || !validDate(postingDate) {
		return nil, shared.BadRequest("Format tanggal tidak valid.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID, status string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, status, version FROM customer_receipt WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &status, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penerimaan pelanggan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan pelanggan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Penerimaan pelanggan telah diubah pengguna lain.")
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya penerimaan draft yang dapat diubah.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE customer_receipt SET
			customer_id=$2, kind=$3, bank_account_id=$4,
			doc_date=$5::date, posting_date=$6::date, reference_no=$7,
			amount=$8::numeric, deduction_total=$9::numeric, bank_amount=$10::numeric,
			notes=$11, version=version+1, updated_at=now()
		WHERE id=$1
	`, id, in.CustomerID, kind, in.BankAccountID, docDate, postingDate, strPtr(in.ReferenceNo),
		moneyStr(amount), moneyStr(dedTotal), moneyStr(bankAmt), strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui penerimaan pelanggan.", err)
	}
	_, _ = tx.Exec(ctx, `DELETE FROM customer_receipt_deduction WHERE receipt_id = $1`, id)
	_, _ = tx.Exec(ctx, `DELETE FROM customer_receipt_allocation WHERE receipt_id = $1`, id)
	for _, d := range in.Deductions {
		accID, err := resolveDeductionAccountTx(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO customer_receipt_deduction (
				id, receipt_id, type, amount, withholding_type_id, account_id, slip_no, slip_date, notes
			) VALUES ($1, $2, $3, $4::numeric, $5, $6, $7, $8::date, $9)
		`, shared.NewID("crd"), id, d.Type, moneyStr(mustDec(d.Amount)), strPtr(d.WithholdingTypeID), strPtr(accID), strPtr(d.SlipNo), strPtr(d.SlipDate), strPtr(d.Notes)); err != nil {
			return nil, shared.Internal("Gagal menyimpan ulang potongan penerimaan.", err)
		}
	}
	for _, a := range in.Allocations {
		if _, err := tx.Exec(ctx, `
			INSERT INTO customer_receipt_allocation (id, receipt_id, invoice_id, amount, status, created_by)
			VALUES ($1, $2, $3, $4::numeric, 'aktif', $5)
		`, shared.NewID("cra"), id, strings.TrimSpace(a.InvoiceID), moneyStr(mustDec(a.Amount)), actor.ID); err != nil {
			return nil, shared.Internal("Gagal menyimpan ulang alokasi penerimaan.", err)
		}
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "customer_receipt_update", "customer_receipt", &id, &branchID, nil, map[string]any{"amount": moneyStr(amount)}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCustomerReceipt(ctx, actor, id)
}

func (s *Service) SubmitCustomerReceipt(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*CustomerReceipt, error) {
	if err := requirePerm(actor, "invoices_payments", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID, status, amtStr string
	var docNum *string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, status, version, amount::text, doc_number FROM customer_receipt WHERE id = $1 FOR UPDATE`, id).
		Scan(&branchID, &status, &curVer, &amtStr, &docNum)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penerimaan pelanggan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan pelanggan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Penerimaan pelanggan telah diubah pengguna lain.")
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya penerimaan draft yang dapat diajukan.")
	}
	amt := mustDec(amtStr)
	req, ruleID, roleID, err := checkApprovalRequiredTx(ctx, tx, "customer_receipt", branchID, amt)
	if err != nil {
		return nil, err
	}
	nextStatus := "approved"
	if req {
		nextStatus = "pending_approval"
		if _, err := createApprovalRequestTx(ctx, tx, actor, "customer_receipt", id, ptrStr(docNum), branchID, ruleID, roleID, amt, "", nil); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE customer_receipt SET status = $2, version = version + 1, updated_at = now() WHERE id = $1`, id, nextStatus); err != nil {
		return nil, shared.Internal("Gagal mengajukan penerimaan.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "customer_receipt_submit", "customer_receipt", &id, &branchID, nil, map[string]any{"status": nextStatus}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCustomerReceipt(ctx, actor, id)
}

func (s *Service) PostCustomerReceipt(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*CustomerReceipt, error) {
	if err := requirePerm(actor, "invoices_payments", "post"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	if idempotencyKey != "" {
		reqHash := hashRequest("post_customer_receipt", id, fmt.Sprintf("%d", version))
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "customer_receipt_post", actor.ID, reqHash)
		if err != nil {
			return nil, err
		}
		if !claimed {
			var r CustomerReceipt
			if err := json.Unmarshal(cached, &r); err == nil {
				return &r, nil
			}
		}
	}

	var (
		branchID, customerID, kind, bankAccountID, postingDate, status string
		curVer                                                         int
		amtStr, bankAmtStr                                             string
	)
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, kind, bank_account_id, posting_date::text, status, version, amount::text, bank_amount::text
		FROM customer_receipt WHERE id = $1 FOR UPDATE
	`, id).Scan(&branchID, &customerID, &kind, &bankAccountID, &postingDate, &status, &curVer, &amtStr, &bankAmtStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penerimaan pelanggan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan pelanggan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Penerimaan pelanggan telah diubah pengguna lain.")
	}
	if status != "draft" && status != "approved" {
		return nil, shared.Conflict("Hanya penerimaan draft/approved yang dapat diposting.")
	}
	if err := requireDraftApprovalFreeTx(ctx, tx, status, "customer_receipt", branchID, mustDec(amtStr)); err != nil {
		return nil, err
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	var bankGLAccID string
	if err := tx.QueryRow(ctx, `SELECT account_id FROM bank_account WHERE id = $1`, bankAccountID).Scan(&bankGLAccID); err != nil {
		return nil, shared.BadRequest("Rekening bank tidak ditemukan.")
	}
	arAccID, err := resolveAccountTx(ctx, tx, "sales", "receivable_account", "receivable")
	if err != nil {
		return nil, err
	}
	advAccID, err := resolveAccountTx(ctx, tx, "sales", "advance_customer_account", "advance_customer")
	if err != nil {
		return nil, err
	}
	docNumber, err := nextDocNumberTx(ctx, tx, "CR", branchID, postingDate, "CR")
	if err != nil {
		return nil, err
	}

	// Load deductions
	drows, err := tx.Query(ctx, `
		SELECT type, amount::text, COALESCE(withholding_type_id,''), COALESCE(account_id,''), COALESCE(slip_no,''), COALESCE(slip_date::text,''), COALESCE(notes,'')
		FROM customer_receipt_deduction WHERE receipt_id = $1
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca potongan penerimaan.", err)
	}
	type dedRow struct {
		typ, whtID, accID, slipNo, slipDate, notes string
		amt                                        decimal.Decimal
	}
	var deds []dedRow
	for drows.Next() {
		var d dedRow
		var aStr string
		if err := drows.Scan(&d.typ, &aStr, &d.whtID, &d.accID, &d.slipNo, &d.slipDate, &d.notes); err == nil {
			d.amt = mustDec(aStr)
			deds = append(deds, d)
		}
	}
	drows.Close()

	// Load & validate allocations (BR-07)
	arows, err := tx.Query(ctx, `
		SELECT id, invoice_id, amount::text FROM customer_receipt_allocation WHERE receipt_id = $1 AND status = 'aktif'
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alokasi penerimaan.", err)
	}
	type allocRow struct {
		id, invID string
		amt       decimal.Decimal
	}
	var allocs []allocRow
	for arows.Next() {
		var a allocRow
		var aStr string
		if err := arows.Scan(&a.id, &a.invID, &aStr); err == nil {
			a.amt = mustDec(aStr)
			allocs = append(allocs, a)
		}
	}
	arows.Close()

	allocTotal := decimal.Zero
	sort.Slice(allocs, func(i, j int) bool { return allocs[i].invID < allocs[j].invID })
	perInvoice := map[string]decimal.Decimal{}
	for _, a := range allocs {
		inv, err := lockInvoiceTx(ctx, tx, a.invID)
		if err != nil {
			return nil, err
		}
		if inv.customerID != customerID {
			return nil, shared.BadRequest("Faktur penjualan milik pelanggan berbeda.")
		}
		if inv.status != "posted" {
			return nil, shared.Conflict("Faktur penjualan belum diposting.")
		}
		if inv.hold {
			return nil, shared.Conflict("Faktur penjualan sedang ditahan pembayaran.")
		}
		perInvoice[a.invID] = perInvoice[a.invID].Add(a.amt)
		if perInvoice[a.invID].GreaterThan(inv.outstanding) {
			return nil, shared.Conflict(fmt.Sprintf("Alokasi (%s) melebihi sisa piutang faktur (%s).", moneyStr(perInvoice[a.invID]), moneyStr(inv.outstanding)))
		}
		allocTotal = allocTotal.Add(a.amt)
	}

	amount := mustDec(amtStr)
	bankAmount := mustDec(bankAmtStr)
	unallocAmount := amount.Sub(allocTotal)
	if unallocAmount.IsNegative() {
		return nil, shared.BadRequest("Total alokasi melebihi jumlah penerimaan.")
	}

	var jLines []accounting.JournalLineInput
	if bankAmount.IsPositive() {
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: bankGLAccID,
			BranchID:  branchID,
			Debit:     bankAmount,
			Memo:      "Penerimaan " + docNumber,
		})
	}
	for _, d := range deds {
		accID := d.accID
		if accID == "" {
			accID, err = resolveDeductionAccountTx(ctx, tx, ReceiptDeductionInput{Type: d.typ, WithholdingTypeID: d.whtID})
			if err != nil {
				return nil, err
			}
		}
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: accID,
			BranchID:  branchID,
			Debit:     d.amt,
			Memo:      "Potongan " + d.typ + " " + docNumber,
		})
	}
	if allocTotal.IsPositive() {
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: arAccID,
			BranchID:  branchID,
			PartyID:   customerID,
			Credit:    allocTotal,
			Memo:      "Pelunasan piutang " + docNumber,
		})
	}
	if unallocAmount.IsPositive() {
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: advAccID,
			BranchID:  branchID,
			PartyID:   customerID,
			Credit:    unallocAmount,
			Memo:      "Uang muka pelanggan " + docNumber,
		})
	}

	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       "CR",
		DefaultPrefix: "CR",
		BranchID:      branchID,
		PostingDate:   postingDate,
		SourceType:    "customer_receipt",
		SourceID:      id,
		Purpose:       "post",
		Memo:          "Penerimaan Pelanggan " + docNumber,
		Lines:         jLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	var oiItems []accounting.OpenItemInput
	for _, a := range allocs {
		oiItems = append(oiItems, accounting.OpenItemInput{
			Kind:           "receivable",
			PartyID:        customerID,
			AccountID:      arAccID,
			BranchID:       branchID,
			SourceType:     "customer_receipt",
			SourceID:       id,
			TargetType:     "sales_invoice",
			TargetID:       a.invID,
			Currency:       "IDR",
			Amount:         a.amt.Neg(),
			AmountCurrency: a.amt.Neg(),
			PostingDate:    postingDate,
			JournalEntryID: jeID,
		})
		_, _ = tx.Exec(ctx, `UPDATE customer_receipt_allocation SET journal_entry_id = $2 WHERE id = $1`, a.id, jeID)
	}
	if unallocAmount.IsPositive() {
		oiItems = append(oiItems, accounting.OpenItemInput{
			Kind:           "advance",
			PartyID:        customerID,
			AccountID:      advAccID,
			BranchID:       branchID,
			SourceType:     "customer_receipt",
			SourceID:       id,
			TargetType:     "customer_receipt",
			TargetID:       id,
			Currency:       "IDR",
			Amount:         unallocAmount,
			AmountCurrency: unallocAmount,
			PostingDate:    postingDate,
			JournalEntryID: jeID,
		})
	}
	if len(oiItems) > 0 {
		if err := accounting.PostOpenItemsTx(ctx, tx, actor, oiItems); err != nil {
			return nil, err
		}
	}

	// TAX-04: auto-create withholding slip for pph deductions with slipNo
	for _, d := range deds {
		if d.typ == "pph" && d.slipNo != "" {
			sDate := d.slipDate
			if sDate == "" {
				sDate = postingDate
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO tax_withholding_slip (
					id, branch_id, party_id, receipt_id, withholding_type_id,
					slip_number, slip_date, base_amount, tax_amount, notes, created_by
				) VALUES ($1, $2, $3, $4, $5, $6, $7::date, 0.00, $8::numeric, $9, $10)
				ON CONFLICT (party_id, slip_number) DO NOTHING
			`, shared.NewID("tws"), branchID, customerID, id, strPtr(d.whtID), d.slipNo, sDate, moneyStr(d.amt), strPtr(d.notes), actor.ID)
			if err != nil {
				return nil, shared.Internal("Gagal membuat bukti potong PPh.", err)
			}
		}
	}

	expireApprovalRequestsTx(ctx, tx, "customer_receipt", id)
	if _, err := tx.Exec(ctx, `
		UPDATE customer_receipt
		SET doc_number = $2, journal_entry_id = $3, status = 'posted',
		    posted_by = $4, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docNumber, jeID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status penerimaan.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "customer_receipt_post", "customer_receipt", &id, &branchID, nil, map[string]any{"docNumber": docNumber, "journalEntryId": jeID}, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}

	res, err := s.GetCustomerReceipt(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		if b, err := json.Marshal(res); err == nil {
			_, _ = s.pool.Exec(ctx, `UPDATE idempotency_key SET status='completed', response_code=200, response_body=$2 WHERE key=$1`, idempotencyKey, b)
		}
	}
	return res, nil
}

func (s *Service) CancelCustomerReceipt(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*CustomerReceipt, error) {
	if err := requirePerm(actor, "invoices_payments", "cancel"); err != nil {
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
	defer tx.Rollback(ctx)

	var branchID, customerID, postingDate, status string
	var docNum, jeID *string
	var curVer int
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, posting_date::text, status, version, doc_number, journal_entry_id
		FROM customer_receipt WHERE id = $1 FOR UPDATE
	`, id).Scan(&branchID, &customerID, &postingDate, &status, &curVer, &docNum, &jeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penerimaan pelanggan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan pelanggan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Penerimaan pelanggan telah diubah pengguna lain.")
	}
	if status == "cancelled" {
		return nil, shared.Conflict("Penerimaan sudah dibatalkan.")
	}

	var revJEID *string
	if status == "posted" {
		if _, err := system.RequireOpenPeriodTx(ctx, tx, postingDate); err != nil {
			return nil, err
		}
		if jeID != nil && *jeID != "" {
			rjID, err := reverseReceiptLedgerTx(ctx, tx, actor, id, branchID, "Pembatalan penerimaan "+ptrStr(docNum)+": "+reason, meta)
			if err != nil {
				return nil, err
			}
			revJEID = &rjID
		}
		_, _ = tx.Exec(ctx, `UPDATE customer_receipt_allocation SET status='dilepas', release_reason=$2, released_by=$3, released_at=now() WHERE receipt_id=$1 AND status='aktif'`, id, reason, actor.ID)
	}

	expireApprovalRequestsTx(ctx, tx, "customer_receipt", id)
	if _, err := tx.Exec(ctx, `
		UPDATE customer_receipt SET status='cancelled', cancel_reason=$2, reversal_journal_entry_id=$3,
		    cancelled_by=$4, cancelled_at=now(), version=version+1, updated_at=now()
		WHERE id=$1
	`, id, reason, revJEID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan penerimaan pelanggan.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "customer_receipt_cancel", "customer_receipt", &id, &branchID, nil, map[string]any{"reason": reason}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCustomerReceipt(ctx, actor, id)
}

// AllocateCustomerReceipt allocates unallocated advance from a posted receipt to posted invoices.
func (s *Service) AllocateCustomerReceipt(ctx context.Context, actor *auth.Actor, id string, version int, allocations []ReceiptAllocationInput, meta system.AuditMeta) (*CustomerReceipt, error) {
	if err := requirePerm(actor, "invoices_payments", "post"); err != nil {
		return nil, err
	}
	if len(allocations) == 0 {
		return nil, shared.BadRequest("Daftar alokasi wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var branchID, customerID, postingDate, status, amtStr string
	var docNum *string
	var curVer int
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, posting_date::text, status, version, amount::text, doc_number
		FROM customer_receipt WHERE id = $1 FOR UPDATE
	`, id).Scan(&branchID, &customerID, &postingDate, &status, &curVer, &amtStr, &docNum)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Penerimaan pelanggan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci penerimaan pelanggan.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if curVer != version {
		return nil, shared.Conflict("Penerimaan pelanggan telah diubah pengguna lain.")
	}
	if status != "posted" {
		return nil, shared.Conflict("Hanya penerimaan yang sudah diposting yang dapat dialokasikan.")
	}

	var usedStr string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount),0)::text FROM customer_receipt_allocation WHERE receipt_id=$1 AND status='aktif'`, id).Scan(&usedStr); err != nil {
		return nil, shared.Internal("Gagal menghitung jumlah alokasi penerimaan yang sudah terpakai.", err)
	}
	available := mustDec(amtStr).Sub(mustDec(usedStr))

	arAccID, err := resolveAccountTx(ctx, tx, "sales", "receivable_account", "receivable")
	if err != nil {
		return nil, err
	}
	advAccID, err := resolveAccountTx(ctx, tx, "sales", "advance_customer_account", "advance_customer")
	if err != nil {
		return nil, err
	}

	totalNew := decimal.Zero
	type validatedAlloc struct {
		invID string
		amt   decimal.Decimal
	}
	var vAllocs []validatedAlloc
	seen := map[string]bool{}
	sort.Slice(allocations, func(i, j int) bool { return allocations[i].InvoiceID < allocations[j].InvoiceID })
	for i, a := range allocations {
		if seen[a.InvoiceID] {
			return nil, shared.BadRequest("Faktur yang sama dipilih dua kali.")
		}
		seen[a.InvoiceID] = true
		amt, err := shared.ParseMoney(a.Amount)
		if err != nil || !amt.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Alokasi %d: jumlah harus lebih dari 0.", i+1))
		}
		inv, err := lockInvoiceTx(ctx, tx, a.InvoiceID)
		if err != nil {
			return nil, err
		}
		if inv.customerID != customerID || inv.status != "posted" || inv.hold {
			return nil, shared.Conflict("Faktur penjualan tidak valid untuk alokasi.")
		}
		if amt.GreaterThan(inv.outstanding) {
			return nil, shared.Conflict("Jumlah alokasi melebihi sisa piutang faktur.")
		}
		totalNew = totalNew.Add(amt)
		vAllocs = append(vAllocs, validatedAlloc{invID: a.InvoiceID, amt: amt})
	}
	if totalNew.GreaterThan(available) {
		return nil, shared.Conflict(fmt.Sprintf("Saldo uang muka tersedia (%s) tidak mencukupi untuk alokasi (%s).", moneyStr(available), moneyStr(totalNew)))
	}

	allocDate := shared.TodayDate(shared.DefaultTimezone)
	if _, err := system.RequireOpenPeriodTx(ctx, tx, allocDate); err != nil {
		allocDate = postingDate
	}

	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       "CR",
		DefaultPrefix: "CR",
		BranchID:      branchID,
		PostingDate:   allocDate,
		SourceType:    "customer_receipt",
		SourceID:      id,
		Purpose:       "allocate:" + shared.NewID("alc"),
		Memo:          "Alokasi uang muka " + ptrStr(docNum),
		Lines: []accounting.JournalLineInput{
			{AccountID: advAccID, BranchID: branchID, PartyID: customerID, Debit: totalNew, Memo: "Penggunaan uang muka " + ptrStr(docNum)},
			{AccountID: arAccID, BranchID: branchID, PartyID: customerID, Credit: totalNew, Memo: "Pelunasan piutang " + ptrStr(docNum)},
		},
	}, meta)
	if err != nil {
		return nil, err
	}

	var oiItems []accounting.OpenItemInput
	oiItems = append(oiItems, accounting.OpenItemInput{
		Kind: "advance", PartyID: customerID, AccountID: advAccID, BranchID: branchID,
		SourceType: "customer_receipt", SourceID: id, TargetType: "customer_receipt", TargetID: id,
		Currency: "IDR", Amount: totalNew.Neg(), AmountCurrency: totalNew.Neg(), PostingDate: allocDate, JournalEntryID: jeID,
	})
	for _, va := range vAllocs {
		_, err = tx.Exec(ctx, `
			INSERT INTO customer_receipt_allocation (id, receipt_id, invoice_id, amount, status, journal_entry_id, created_by)
			VALUES ($1, $2, $3, $4::numeric, 'aktif', $5, $6)
		`, shared.NewID("cra"), id, va.invID, moneyStr(va.amt), jeID, actor.ID)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan alokasi.", err)
		}
		oiItems = append(oiItems, accounting.OpenItemInput{
			Kind: "receivable", PartyID: customerID, AccountID: arAccID, BranchID: branchID,
			SourceType: "customer_receipt", SourceID: id, TargetType: "sales_invoice", TargetID: va.invID,
			Currency: "IDR", Amount: va.amt.Neg(), AmountCurrency: va.amt.Neg(), PostingDate: allocDate, JournalEntryID: jeID,
		})
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, oiItems); err != nil {
		return nil, err
	}
	_, _ = tx.Exec(ctx, `UPDATE customer_receipt SET version=version+1, updated_at=now() WHERE id=$1`, id)
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetCustomerReceipt(ctx, actor, id)
}

// ReleaseCustomerReceiptAllocation releases an active allocation, restoring AR outstanding (AC-40).
func (s *Service) ReleaseCustomerReceiptAllocation(ctx context.Context, actor *auth.Actor, allocID, reason string, meta system.AuditMeta) (*ReceiptAllocation, error) {
	if err := requirePerm(actor, "invoices_payments", "post"); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan pelepasan alokasi wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var receiptID, invID, status, amtStr, branchID, customerID, receiptStatus string
	err = tx.QueryRow(ctx, `
		SELECT a.receipt_id, a.invoice_id, a.status, a.amount::text, cr.branch_id, cr.customer_id, cr.status
		FROM customer_receipt_allocation a
		JOIN customer_receipt cr ON cr.id = a.receipt_id
		WHERE a.id = $1 FOR UPDATE
	`, allocID).Scan(&receiptID, &invID, &status, &amtStr, &branchID, &customerID, &receiptStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Alokasi penerimaan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci alokasi.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if status != "aktif" {
		return nil, shared.Conflict("Alokasi sudah dilepas.")
	}
	if receiptStatus != "posted" {
		return nil, shared.Conflict("Alokasi hanya dapat dilepas dari penerimaan yang sudah diposting.")
	}

	amt := mustDec(amtStr)
	arAccID, err := resolveAccountTx(ctx, tx, "sales", "receivable_account", "receivable")
	if err != nil {
		return nil, err
	}
	advAccID, err := resolveAccountTx(ctx, tx, "sales", "advance_customer_account", "advance_customer")
	if err != nil {
		return nil, err
	}
	relDate := shared.TodayDate(shared.DefaultTimezone)
	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       "CR",
		DefaultPrefix: "CR",
		BranchID:      branchID,
		PostingDate:   relDate,
		SourceType:    "customer_receipt",
		SourceID:      receiptID,
		Purpose:       "release_alloc:" + allocID,
		Memo:          "Pelepasan alokasi penerimaan: " + reason,
		Lines: []accounting.JournalLineInput{
			{AccountID: arAccID, BranchID: branchID, PartyID: customerID, Debit: amt, Memo: "Pemulihan piutang"},
			{AccountID: advAccID, BranchID: branchID, PartyID: customerID, Credit: amt, Memo: "Kembali ke uang muka pelanggan"},
		},
	}, meta)
	if err != nil {
		return nil, err
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{
		{
			Kind: "receivable", PartyID: customerID, AccountID: arAccID, BranchID: branchID,
			SourceType: "customer_receipt_release", SourceID: allocID, TargetType: "sales_invoice", TargetID: invID,
			Currency: "IDR", Amount: amt, AmountCurrency: amt, PostingDate: relDate, JournalEntryID: jeID,
		},
		{
			Kind: "advance", PartyID: customerID, AccountID: advAccID, BranchID: branchID,
			SourceType: "customer_receipt_release", SourceID: allocID, TargetType: "customer_receipt", TargetID: receiptID,
			Currency: "IDR", Amount: amt, AmountCurrency: amt, PostingDate: relDate, JournalEntryID: jeID,
		},
	}); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE customer_receipt_allocation
		SET status='dilepas', release_journal_entry_id=$2, release_reason=$3, released_by=$4, released_at=now()
		WHERE id=$1
	`, allocID, jeID, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status alokasi.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	var out ReceiptAllocation
	_ = s.pool.QueryRow(ctx, `
		SELECT a.id, a.receipt_id, a.invoice_id, COALESCE(si.doc_number,''), a.amount::text, a.status,
		       a.journal_entry_id, a.release_journal_entry_id, a.release_reason, a.released_by, a.released_at,
		       a.created_by, a.created_at
		FROM customer_receipt_allocation a LEFT JOIN sales_invoice si ON si.id = a.invoice_id WHERE a.id = $1
	`, allocID).Scan(&out.ID, &out.ReceiptID, &out.InvoiceID, &out.InvoiceNumber, &out.Amount, &out.Status,
		&out.JournalEntryID, &out.ReleaseJournalEntryID, &out.ReleaseReason, &out.ReleasedBy, &out.ReleasedAt,
		&out.CreatedBy, &out.CreatedAt)
	return &out, nil
}

// ListTaxWithholdingSlips lists TAX-04 withholding slips scoped to actor branches.
func (s *Service) ListTaxWithholdingSlips(ctx context.Context, actor *auth.Actor, branchID, partyID string, limit, offset int) ([]TaxWithholdingSlip, int, error) {
	if err := requireAnyPerm(actor, [][2]string{{"tax", "view"}, {"invoices_payments", "view"}}); err != nil {
		return nil, 0, err
	}
	if branchID != "" {
		if err := requireBranch(actor, branchID); err != nil {
			return nil, 0, err
		}
	}
	limit, offset = normalizePaging(limit, offset)
	where := `WHERE s.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	idx := 2
	if branchID != "" {
		where += fmt.Sprintf(" AND s.branch_id = $%d", idx)
		args = append(args, branchID)
		idx++
	}
	if partyID != "" {
		where += fmt.Sprintf(" AND s.party_id = $%d", idx)
		args = append(args, partyID)
		idx++
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tax_withholding_slip s `+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung bukti potong PPh.", err)
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT s.id, s.branch_id, s.party_id, COALESCE(p.name,''), s.invoice_id, COALESCE(si.doc_number,''),
		       s.receipt_id, COALESCE(cr.doc_number,''), s.withholding_type_id,
		       s.slip_number, s.slip_date::text, s.base_amount::text, s.tax_amount::text, s.notes, s.created_by, s.created_at
		FROM tax_withholding_slip s
		LEFT JOIN party p ON p.id = s.party_id
		LEFT JOIN sales_invoice si ON si.id = s.invoice_id
		LEFT JOIN customer_receipt cr ON cr.id = s.receipt_id
		%s
		ORDER BY s.slip_date DESC, s.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca bukti potong PPh.", err)
	}
	defer rows.Close()
	out := []TaxWithholdingSlip{}
	for rows.Next() {
		var w TaxWithholdingSlip
		if err := rows.Scan(&w.ID, &w.BranchID, &w.PartyID, &w.PartyName, &w.InvoiceID, &w.InvoiceNumber,
			&w.ReceiptID, &w.ReceiptNumber, &w.WithholdingTypeID,
			&w.SlipNumber, &w.SlipDate, &w.BaseAmount, &w.TaxAmount, &w.Notes, &w.CreatedBy, &w.CreatedAt); err != nil {
			return nil, 0, shared.Internal("Gagal memindai bukti potong PPh.", err)
		}
		out = append(out, w)
	}
	return out, total, rows.Err()
}

// CreateTaxWithholdingSlip creates a customer PPh withholding slip (TAX-04).
func (s *Service) CreateTaxWithholdingSlip(ctx context.Context, actor *auth.Actor, in TaxWithholdingSlipInput, meta system.AuditMeta) (*TaxWithholdingSlip, error) {
	if err := requireAnyPerm(actor, [][2]string{{"tax", "create"}, {"invoices_payments", "create"}}); err != nil {
		return nil, err
	}
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.PartyID = strings.TrimSpace(in.PartyID)
	in.SlipNumber = strings.TrimSpace(in.SlipNumber)
	if in.BranchID == "" || in.PartyID == "" || in.SlipNumber == "" {
		return nil, shared.BadRequest("Cabang, pelanggan, dan nomor bukti potong wajib diisi.")
	}
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	slipDate := defaultDate(in.SlipDate)
	if !validDate(slipDate) {
		return nil, shared.BadRequest("Tanggal bukti potong tidak valid.")
	}
	taxAmt, err := shared.ParseMoney(in.TaxAmount)
	if err != nil || !taxAmt.IsPositive() {
		return nil, shared.BadRequest("Nominal PPh harus lebih dari 0.")
	}
	baseAmt, err := parseOptionalMoney(in.BaseAmount)
	if err != nil || baseAmt.IsNegative() {
		return nil, shared.BadRequest("Nominal DPP tidak valid.")
	}
	id := shared.NewID("tws")
	_, err = s.pool.Exec(ctx, `
		INSERT INTO tax_withholding_slip (
			id, branch_id, party_id, invoice_id, receipt_id, withholding_type_id,
			slip_number, slip_date, base_amount, tax_amount, notes, created_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9::numeric, $10::numeric, $11, $12)
	`, id, in.BranchID, in.PartyID, strPtr(in.InvoiceID), strPtr(in.ReceiptID), strPtr(in.WithholdingTypeID),
		in.SlipNumber, slipDate, moneyStr(baseAmt), moneyStr(taxAmt), strPtr(in.Notes), actor.ID)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Nomor bukti potong sudah terdaftar untuk pelanggan ini.")
		}
		return nil, shared.Internal("Gagal menyimpan bukti potong PPh.", err)
	}
	var out TaxWithholdingSlip
	_ = s.pool.QueryRow(ctx, `
		SELECT s.id, s.branch_id, s.party_id, COALESCE(p.name,''), s.invoice_id, COALESCE(si.doc_number,''),
		       s.receipt_id, COALESCE(cr.doc_number,''), s.withholding_type_id,
		       s.slip_number, s.slip_date::text, s.base_amount::text, s.tax_amount::text, s.notes, s.created_by, s.created_at
		FROM tax_withholding_slip s
		LEFT JOIN party p ON p.id = s.party_id
		LEFT JOIN sales_invoice si ON si.id = s.invoice_id
		LEFT JOIN customer_receipt cr ON cr.id = s.receipt_id
		WHERE s.id = $1
	`, id).Scan(&out.ID, &out.BranchID, &out.PartyID, &out.PartyName, &out.InvoiceID, &out.InvoiceNumber,
		&out.ReceiptID, &out.ReceiptNumber, &out.WithholdingTypeID,
		&out.SlipNumber, &out.SlipDate, &out.BaseAmount, &out.TaxAmount, &out.Notes, &out.CreatedBy, &out.CreatedAt)
	return &out, nil
}

// reverseReceiptLedgerTx membalik semua jurnal penerimaan (posting, alokasi, lepas
// alokasi) beserta open item masing-masing. Mengembalikan jurnal pembalik posting.
func reverseReceiptLedgerTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, id, branchID, memo string, meta system.AuditMeta) (string, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, purpose, posting_date::text FROM journal_entry
		WHERE source_type = 'customer_receipt' AND source_id = $1 AND reverses_id IS NULL
		ORDER BY created_at, id
	`, id)
	if err != nil {
		return "", shared.Internal("Gagal membaca jurnal penerimaan.", err)
	}
	type entry struct{ id, purpose, date string }
	entries, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (entry, error) {
		var e entry
		err := r.Scan(&e.id, &e.purpose, &e.date)
		return e, err
	})
	if err != nil {
		return "", shared.Internal("Gagal membaca jurnal penerimaan.", err)
	}

	postReversal := ""
	for _, e := range entries {
		purpose := "reverse:" + e.id
		if e.purpose == "post" {
			purpose = "reverse"
		}
		rjID, err := reverseJournalPurposeTx(ctx, tx, actor, e.id, "CR", branchID, e.date, "customer_receipt", id, purpose, memo, meta)
		if err != nil {
			return "", err
		}
		if e.purpose == "post" {
			postReversal = rjID
		}

		oiRows, err := tx.Query(ctx, `
			SELECT id, kind, party_id, account_id, branch_id, target_type, target_id, amount::text, posting_date::text, source_id
			FROM open_item_entry WHERE journal_entry_id = $1
		`, e.id)
		if err != nil {
			return "", shared.Internal("Gagal membaca open item penerimaan.", err)
		}
		items, err := pgx.CollectRows(oiRows, func(r pgx.CollectableRow) (accounting.OpenItemInput, error) {
			// source_id asal dipertahankan (lepas alokasi memakai id alokasi) agar
			// tiap sumber bernetto nol.
			it := accounting.OpenItemInput{SourceType: "customer_receipt_cancel", Currency: "IDR", JournalEntryID: rjID}
			var amt string
			err := r.Scan(&it.ReversesID, &it.Kind, &it.PartyID, &it.AccountID, &it.BranchID, &it.TargetType, &it.TargetID, &amt, &it.PostingDate, &it.SourceID)
			it.Amount = mustDec(amt).Neg()
			it.AmountCurrency = it.Amount
			return it, err
		})
		if err != nil {
			return "", shared.Internal("Gagal membaca open item penerimaan.", err)
		}
		if err := accounting.PostOpenItemsTx(ctx, tx, actor, items); err != nil {
			return "", err
		}
	}

	// Sisa uang muka yang tidak nol berarti sudah dipakai dokumen lain.
	var advStr string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::text FROM open_item_entry WHERE target_type = 'customer_receipt' AND target_id = $1`, id).Scan(&advStr); err != nil {
		return "", shared.Internal("Gagal memeriksa uang muka.", err)
	}
	if !mustDec(advStr).IsZero() {
		return "", shared.Conflict("Uang muka penerimaan ini sudah dipakai dokumen lain; batalkan dokumen itu dulu.")
	}
	return postReversal, nil
}
