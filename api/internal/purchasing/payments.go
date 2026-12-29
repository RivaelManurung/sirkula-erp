package purchasing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Payment is an outgoing payment or supplier advance (FIN-05, PUR-07, FIN-06, TAX-03).
type Payment struct {
	ID              string              `json:"id"`
	Number          *string             `json:"number"`
	BranchID        string              `json:"branchId"`
	DocDate         string              `json:"docDate"`
	PostingDate     string              `json:"postingDate"`
	VendorID        string              `json:"vendorId"`
	VendorName      string              `json:"vendorName,omitempty"`
	Kind            string              `json:"kind"`
	BankAccountID   string              `json:"bankAccountId"`
	BankAccountName string              `json:"bankAccountName,omitempty"`
	Amount          string              `json:"amount"`
	AllocatedAmount string              `json:"allocatedAmount"`
	PPhAmount       string              `json:"pphAmount"`
	FeeAmount       string              `json:"feeAmount"`
	BankAmount      string              `json:"bankAmount"`
	Unallocated     string              `json:"unallocatedAmount"`
	Reference       *string             `json:"reference"`
	Notes           *string             `json:"notes"`
	Status          string              `json:"status"`
	Version         int                 `json:"version"`
	PeriodID        *string             `json:"periodId"`
	CancelReason    *string             `json:"cancelReason"`
	PrintCount      int                 `json:"printCount"`
	CreatedBy       string              `json:"createdBy"`
	ApprovedBy      *string             `json:"approvedBy"`
	PostedBy        *string             `json:"postedBy"`
	PostedAt        *string             `json:"postedAt"`
	CreatedAt       string              `json:"createdAt"`
	UpdatedAt       string              `json:"updatedAt"`
	Deductions      []PaymentDeduction  `json:"deductions,omitempty"`
	Allocations     []PaymentAllocation `json:"allocations,omitempty"`
	Approval        *approvalInfo       `json:"approval,omitempty"`
}

type PaymentDeduction struct {
	ID                string  `json:"id"`
	LineNo            int     `json:"lineNo"`
	Type              string  `json:"type"`
	AccountID         string  `json:"accountId"`
	Amount            string  `json:"amount"`
	WithholdingTypeID *string `json:"withholdingTypeId"`
	Description       *string `json:"description"`
}

type PaymentAllocation struct {
	ID            string  `json:"id"`
	PaymentID     string  `json:"paymentId"`
	BillID        *string `json:"billId"`
	BillNumber    string  `json:"billNumber,omitempty"`
	TargetType    string  `json:"targetType"`
	TargetID      string  `json:"targetId"`
	Amount        string  `json:"amount"`
	Status        string  `json:"status"`
	PostingDate   string  `json:"postingDate"`
	ReleasedAt    *string `json:"releasedAt"`
	ReleaseReason *string `json:"releaseReason"`
}

type PaymentDeductionInput struct {
	Type              string `json:"type"`
	AccountID         string `json:"accountId"`
	Amount            string `json:"amount"`
	WithholdingTypeID string `json:"withholdingTypeId"`
	Description       string `json:"description"`
}

type PaymentAllocationInput struct {
	BillID string `json:"billId"`
	Amount string `json:"amount"`
}

type PaymentInput struct {
	BranchID      string                   `json:"branchId"`
	DocDate       string                   `json:"docDate"`
	PostingDate   string                   `json:"postingDate"`
	VendorID      string                   `json:"vendorId"`
	Kind          string                   `json:"kind"`
	BankAccountID string                   `json:"bankAccountId"`
	Amount        string                   `json:"amount"`
	Reference     string                   `json:"reference"`
	Notes         string                   `json:"notes"`
	Deductions    []PaymentDeductionInput  `json:"deductions"`
	Allocations   []PaymentAllocationInput `json:"allocations"`
}

const paymentCols = `p.id, p.number, p.branch_id, p.doc_date::text, p.posting_date::text, p.vendor_id, COALESCE(v.name, ''),
	p.kind, p.bank_account_id, COALESCE(ba.name, ''), p.amount::text, p.allocated_amount::text, p.pph_amount::text,
	p.fee_amount::text, p.bank_amount::text, p.reference, p.notes, p.status, p.version, p.period_id, p.cancel_reason,
	p.print_count, p.created_by, p.approved_by, p.posted_by, p.posted_at::text, p.created_at::text, p.updated_at::text`

func paymentSelect() string {
	return `SELECT ` + paymentCols + ` FROM payment p
		LEFT JOIN party v ON v.id = p.vendor_id
		LEFT JOIN bank_account ba ON ba.id = p.bank_account_id`
}

func scanPayment(row pgx.Row) (*Payment, error) {
	var p Payment
	err := row.Scan(&p.ID, &p.Number, &p.BranchID, &p.DocDate, &p.PostingDate, &p.VendorID, &p.VendorName,
		&p.Kind, &p.BankAccountID, &p.BankAccountName, &p.Amount, &p.AllocatedAmount, &p.PPhAmount,
		&p.FeeAmount, &p.BankAmount, &p.Reference, &p.Notes, &p.Status, &p.Version, &p.PeriodID, &p.CancelReason,
		&p.PrintCount, &p.CreatedBy, &p.ApprovedBy, &p.PostedBy, &p.PostedAt, &p.CreatedAt, &p.UpdatedAt)
	return &p, err
}

func (s *Service) loadPaymentTx(ctx context.Context, tx pgx.Tx, id string) (*Payment, error) {
	p, err := scanPayment(tx.QueryRow(ctx, paymentSelect()+` WHERE p.id = $1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id, line_no, deduction_type, account_id, amount::text, withholding_type_id, description
		FROM payment_deduction WHERE payment_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca potongan pembayaran.", err)
	}
	p.Deductions = []PaymentDeduction{}
	for rows.Next() {
		var d PaymentDeduction
		if err := rows.Scan(&d.ID, &d.LineNo, &d.Type, &d.AccountID, &d.Amount, &d.WithholdingTypeID, &d.Description); err != nil {
			rows.Close()
			return nil, shared.Internal("Gagal memindai potongan pembayaran.", err)
		}
		p.Deductions = append(p.Deductions, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca potongan pembayaran.", err)
	}
	rows2, err := tx.Query(ctx, `SELECT a.id, a.payment_id, a.bill_id, COALESCE(b.number, ''), a.target_type, a.target_id,
		a.amount::text, a.status, a.posting_date::text, a.released_at::text, a.release_reason
		FROM payment_allocation a LEFT JOIN vendor_bill b ON b.id = a.bill_id
		WHERE a.payment_id = $1 ORDER BY a.created_at, a.id`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alokasi pembayaran.", err)
	}
	p.Allocations = []PaymentAllocation{}
	allocated := decimal.Zero
	for rows2.Next() {
		var a PaymentAllocation
		if err := rows2.Scan(&a.ID, &a.PaymentID, &a.BillID, &a.BillNumber, &a.TargetType, &a.TargetID,
			&a.Amount, &a.Status, &a.PostingDate, &a.ReleasedAt, &a.ReleaseReason); err != nil {
			rows2.Close()
			return nil, shared.Internal("Gagal memindai alokasi pembayaran.", err)
		}
		if a.Status == "aktif" {
			allocated = allocated.Add(mustDec(a.Amount))
		}
		p.Allocations = append(p.Allocations, a)
	}
	rows2.Close()
	if err := rows2.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca alokasi pembayaran.", err)
	}
	p.AllocatedAmount = shared.FormatMoney(allocated)
	unalloc := mustDec(p.Amount).Sub(allocated)
	if unalloc.IsNegative() {
		unalloc = decimal.Zero
	}
	p.Unallocated = shared.FormatMoney(unalloc)
	return p, nil
}

func (s *Service) ListPayments(ctx context.Context, actor *auth.Actor, branchID, vendorID, status string, limit, offset int) ([]Payment, int, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", ""); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	rows, err := s.pool.Query(ctx, `SELECT `+paymentCols+`, count(*) OVER()
		FROM payment p LEFT JOIN party v ON v.id = p.vendor_id LEFT JOIN bank_account ba ON ba.id = p.bank_account_id
		WHERE ($1 = '' OR p.branch_id = $1) AND ($2 = '' OR p.vendor_id = $2) AND ($3 = '' OR p.status = $3)
		ORDER BY p.created_at DESC, p.id DESC LIMIT $4 OFFSET $5`,
		strings.TrimSpace(branchID), strings.TrimSpace(vendorID), strings.TrimSpace(status), limit, offset)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca pembayaran.", err)
	}
	defer rows.Close()
	out := []Payment{}
	total := 0
	for rows.Next() {
		var p Payment
		var c int
		if err := rows.Scan(&p.ID, &p.Number, &p.BranchID, &p.DocDate, &p.PostingDate, &p.VendorID, &p.VendorName,
			&p.Kind, &p.BankAccountID, &p.BankAccountName, &p.Amount, &p.AllocatedAmount, &p.PPhAmount,
			&p.FeeAmount, &p.BankAmount, &p.Reference, &p.Notes, &p.Status, &p.Version, &p.PeriodID, &p.CancelReason,
			&p.PrintCount, &p.CreatedBy, &p.ApprovedBy, &p.PostedBy, &p.PostedAt, &p.CreatedAt, &p.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai pembayaran.", err)
		}
		total = c
		if actor.HasBranch(p.BranchID) {
			out = append(out, p)
		}
	}
	return out, total, rows.Err()
}

func (s *Service) GetPayment(ctx context.Context, actor *auth.Actor, id string) (*Payment, error) {
	if err := auth.Authorize(actor, "invoices_payments:view", ""); err != nil {
		return nil, err
	}
	p, err := scanPayment(s.pool.QueryRow(ctx, paymentSelect()+` WHERE p.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Pembayaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca pembayaran.", err)
	}
	if err := auth.Authorize(actor, "invoices_payments:view", p.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	out, err := s.loadPaymentTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pembayaran.", err)
	}
	out.Approval, _ = latestApprovalTx(ctx, tx, "payment", id)
	return out, nil
}

type paymentCalc struct {
	kind        string
	amount      decimal.Decimal
	pph         decimal.Decimal
	fee         decimal.Decimal
	creditOther decimal.Decimal
	bankAmount  decimal.Decimal
	deductions  []PaymentDeduction
	billAlloc   decimal.Decimal
	allocations []PaymentAllocation
}

func computePaymentCalcTx(ctx context.Context, tx pgx.Tx, vendorID, kind string, amount decimal.Decimal, dedInputs []PaymentDeductionInput, allocInputs []PaymentAllocationInput) (*paymentCalc, error) {
	calc := &paymentCalc{kind: kind, amount: amount}
	if !amount.IsPositive() {
		return nil, shared.BadRequest("Jumlah pembayaran harus lebih besar dari nol.")
	}
	lineNo := 0
	for _, d := range dedInputs {
		lineNo++
		amt, err := shared.ParseMoney(strings.TrimSpace(d.Amount))
		if err != nil || !amt.IsPositive() {
			return nil, shared.BadRequest("Baris potongan " + itoa(lineNo) + ": jumlah tidak valid.")
		}
		typ := strings.TrimSpace(d.Type)
		acc := strings.TrimSpace(d.AccountID)
		var whType *string
		if typ == "pph" {
			if strings.TrimSpace(d.WithholdingTypeID) == "" {
				return nil, shared.BadRequest("Baris potongan " + itoa(lineNo) + ": jenis PPh wajib dipilih.")
			}
			var whAcc string
			err := tx.QueryRow(ctx, `SELECT account_id FROM withholding_tax WHERE id = $1 AND active = true`, d.WithholdingTypeID).Scan(&whAcc)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest("Baris potongan " + itoa(lineNo) + ": jenis PPh tidak ditemukan.")
			}
			if err != nil {
				return nil, shared.Internal("Gagal membaca jenis PPh.", err)
			}
			acc = whAcc
			id := d.WithholdingTypeID
			whType = &id
			calc.pph = calc.pph.Add(amt)
		} else {
			switch typ {
			case "bank_fee":
				calc.fee = calc.fee.Add(amt)
			case "rounding", "other":
				calc.creditOther = calc.creditOther.Add(amt)
			default:
				return nil, shared.BadRequest("Baris potongan " + itoa(lineNo) + ": jenis potongan tidak valid.")
			}
			if acc == "" {
				return nil, shared.BadRequest("Baris potongan " + itoa(lineNo) + ": akun wajib dipilih.")
			}
			if err := validatePostingAccountTx(ctx, tx, acc, "Akun potongan"); err != nil {
				return nil, err
			}
		}
		calc.deductions = append(calc.deductions, PaymentDeduction{
			ID: shared.NewID("pded"), LineNo: lineNo, Type: typ, AccountID: acc, Amount: shared.FormatMoney(amt),
			WithholdingTypeID: whType, Description: strPtr(d.Description),
		})
	}
	if kind == "advance" && len(allocInputs) > 0 {
		return nil, shared.BadRequest("Uang muka pemasok tidak boleh memiliki alokasi tagihan saat dibuat; alokasikan setelah diposting.")
	}
	for _, a := range allocInputs {
		amt, err := shared.ParseMoney(strings.TrimSpace(a.Amount))
		if err != nil || !amt.IsPositive() {
			return nil, shared.BadRequest("Alokasi tagihan: jumlah tidak valid.")
		}
		if strings.TrimSpace(a.BillID) == "" {
			return nil, shared.BadRequest("Alokasi tagihan: tagihan wajib dipilih.")
		}
		calc.billAlloc = calc.billAlloc.Add(amt)
		calc.allocations = append(calc.allocations, PaymentAllocation{
			ID: shared.NewID("palloc"), TargetType: "vendor_bill", TargetID: a.BillID, BillID: strPtr(a.BillID), Amount: shared.FormatMoney(amt),
		})
	}
	if calc.billAlloc.GreaterThan(amount) {
		return nil, shared.BadRequest("Total alokasi tagihan melebihi jumlah pembayaran.")
	}
	calc.bankAmount = amount.Add(calc.fee).Sub(calc.pph).Sub(calc.creditOther)
	if !calc.bankAmount.IsPositive() {
		return nil, shared.BadRequest("Jumlah yang dibayarkan dari bank/kas harus lebih besar dari nol.")
	}
	if calc.billAlloc.IsPositive() {
		seen := map[string]bool{}
		for _, a := range calc.allocations {
			bid := deref(a.BillID)
			if seen[bid] {
				return nil, shared.BadRequest("Tagihan yang sama dialokasikan lebih dari sekali.")
			}
			seen[bid] = true
			var status, vendor string
			var hold bool
			err := tx.QueryRow(ctx, `SELECT status, vendor_id, payment_hold FROM vendor_bill WHERE id = $1`, bid).Scan(&status, &vendor, &hold)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest("Tagihan yang dialokasikan tidak ditemukan.")
			}
			if err != nil {
				return nil, shared.Internal("Gagal membaca tagihan.", err)
			}
			if vendor != vendorID {
				return nil, shared.BadRequest("Tagihan bukan milik pemasok yang dipilih.")
			}
			if status != "posted" {
				return nil, shared.Conflict("Tagihan belum diposting atau sudah dibatalkan; tidak dapat dialokasikan.")
			}
			if hold {
				return nil, shared.Conflict("Tagihan sedang ditahan pembayarannya; lepas tahan terlebih dahulu.")
			}
			outstanding, err := billOutstandingTx(ctx, tx, bid)
			if err != nil {
				return nil, err
			}
			if mustDec(a.Amount).GreaterThan(outstanding) {
				return nil, shared.Conflict("Alokasi melebihi sisa utang tagihan.")
			}
		}
	}
	return calc, nil
}

// billOutstandingTx returns the remaining payable for a bill, derived from open_item_entry
// (bill posting adds the payable amount; payments, returns and debit notes reduce it).
func billOutstandingTx(ctx context.Context, tx pgx.Tx, billID string) (decimal.Decimal, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendor_bill WHERE id = $1)`, billID).Scan(&exists); err != nil {
		return decimal.Zero, shared.Internal("Gagal membaca tagihan.", err)
	}
	if !exists {
		return decimal.Zero, shared.NotFound("Tagihan tidak ditemukan.")
	}
	var sumStr string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::text FROM open_item_entry
		WHERE kind = 'payable' AND target_type = 'vendor_bill' AND target_id = $1`, billID).Scan(&sumStr); err != nil {
		return decimal.Zero, shared.Internal("Gagal menghitung sisa utang tagihan.", err)
	}
	out := mustDec(sumStr)
	if out.IsNegative() {
		out = decimal.Zero
	}
	return out, nil
}

func savePaymentChildrenTx(ctx context.Context, tx pgx.Tx, paymentID, branchID string, calc *paymentCalc, replace bool) error {
	if replace {
		if _, err := tx.Exec(ctx, `DELETE FROM payment_deduction WHERE payment_id = $1`, paymentID); err != nil {
			return shared.Internal("Gagal mengganti potongan pembayaran.", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM payment_allocation WHERE payment_id = $1`, paymentID); err != nil {
			return shared.Internal("Gagal mengganti alokasi pembayaran.", err)
		}
	}
	for _, d := range calc.deductions {
		if _, err := tx.Exec(ctx, `INSERT INTO payment_deduction (id, payment_id, line_no, deduction_type, account_id, amount, withholding_type_id, description)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,$7,$8)`, d.ID, paymentID, d.LineNo, d.Type, d.AccountID, d.Amount, d.WithholdingTypeID, d.Description); err != nil {
			return shared.Internal("Gagal menyimpan potongan pembayaran.", err)
		}
	}
	for _, a := range calc.allocations {
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocation (id, payment_id, bill_id, target_type, target_id, amount, status, posting_date, created_by)
			VALUES ($1,$2,$3,'vendor_bill',$4,$5::numeric,'aktif',$6,$7)`, a.ID, paymentID, a.BillID, a.TargetID, a.Amount, shared.TodayDate(shared.DefaultTimezone), ""); err != nil {
			return shared.Internal("Gagal menyimpan alokasi pembayaran.", err)
		}
	}
	excess := calc.amount.Sub(calc.billAlloc)
	if excess.IsPositive() {
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocation (id, payment_id, bill_id, target_type, target_id, amount, status, posting_date)
			VALUES ($1,$2,NULL,'advance',$2,$3::numeric,'aktif',$4)`, shared.NewID("palloc"), paymentID, shared.FormatMoney(excess), shared.TodayDate(shared.DefaultTimezone)); err != nil {
			return shared.Internal("Gagal menyimpan alokasi uang muka.", err)
		}
	}
	return nil
}

func (s *Service) CreatePayment(ctx context.Context, actor *auth.Actor, in PaymentInput, meta system.AuditMeta) (*Payment, error) {
	if err := auth.Authorize(actor, "invoices_payments:create", in.BranchID); err != nil {
		return nil, err
	}
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.VendorID = strings.TrimSpace(in.VendorID)
	if in.Kind == "" {
		in.Kind = "payment"
	}
	if in.Kind != "payment" && in.Kind != "advance" {
		return nil, shared.BadRequest("Jenis pembayaran tidak valid.")
	}
	if in.DocDate == "" {
		in.DocDate = shared.TodayDate(shared.DefaultTimezone)
	}
	if in.PostingDate == "" {
		in.PostingDate = in.DocDate
	}
	if !validDate(in.DocDate) || !validDate(in.PostingDate) {
		return nil, shared.BadRequest("Tanggal tidak valid.")
	}
	if in.VendorID == "" || in.BranchID == "" || in.BankAccountID == "" {
		return nil, shared.BadRequest("Cabang, pemasok, dan rekening kas/bank wajib diisi.")
	}
	amount, err := shared.ParseMoney(strings.TrimSpace(in.Amount))
	if err != nil {
		return nil, shared.BadRequest("Jumlah pembayaran tidak valid.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var isSupplier, partyActive bool
	err = tx.QueryRow(ctx, `SELECT is_supplier, active FROM party WHERE id = $1`, in.VendorID).Scan(&isSupplier, &partyActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.BadRequest("Pemasok tidak ditemukan atau tidak aktif.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca pemasok.", err)
	}
	if !partyActive || !isSupplier {
		return nil, shared.BadRequest("Kontak bukan pemasok yang aktif.")
	}
	if _, _, err := bankAccountLegTx(ctx, tx, in.BankAccountID, in.BranchID); err != nil {
		return nil, err
	}
	calc, err := computePaymentCalcTx(ctx, tx, in.VendorID, in.Kind, amount, in.Deductions, in.Allocations)
	if err != nil {
		return nil, err
	}
	id := shared.NewID("pay")
	if _, err := tx.Exec(ctx, `INSERT INTO payment (id, branch_id, doc_date, posting_date, vendor_id, kind, bank_account_id, amount, allocated_amount, pph_amount, fee_amount, bank_amount, reference, notes, status, created_by)
		VALUES ($1,$2,$3::date,$4::date,$5,$6,$7,$8::numeric,0,$9::numeric,$10::numeric,$11::numeric,$12,$13,'draft',$14)`,
		id, in.BranchID, in.DocDate, in.PostingDate, in.VendorID, in.Kind, in.BankAccountID, shared.FormatMoney(amount),
		shared.FormatMoney(calc.pph), shared.FormatMoney(calc.fee), shared.FormatMoney(calc.bankAmount), strPtr(in.Reference), strPtr(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan pembayaran.", err)
	}
	if err := savePaymentChildrenTx(ctx, tx, id, in.BranchID, calc, false); err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "payment_create", "payment", id, in.BranchID, nil, map[string]any{
		"vendorId": in.VendorID,
		"kind":     in.Kind,
		"amount":   shared.FormatMoney(amount),
		"status":   "draft",
		"docDate":  in.DocDate,
	}, "Buat draft pembayaran pemasok", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembayaran.", err)
	}
	return s.GetPayment(ctx, actor, id)
}

func (s *Service) UpdatePayment(ctx context.Context, actor *auth.Actor, id string, version int, in PaymentInput, meta system.AuditMeta) (*Payment, error) {
	prev, err := s.GetPayment(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	in.BranchID = prev.BranchID
	in.VendorID = prev.VendorID
	in.Kind = prev.Kind
	if in.DocDate == "" {
		in.DocDate = prev.DocDate
	}
	if in.PostingDate == "" {
		in.PostingDate = prev.PostingDate
	}
	if in.BankAccountID == "" {
		in.BankAccountID = prev.BankAccountID
	}
	if !validDate(in.DocDate) || !validDate(in.PostingDate) {
		return nil, shared.BadRequest("Tanggal tidak valid.")
	}
	amount, err := shared.ParseMoney(strings.TrimSpace(in.Amount))
	if err != nil {
		return nil, shared.BadRequest("Jumlah pembayaran tidak valid.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	var v int
	if err := tx.QueryRow(ctx, `SELECT status, version FROM payment WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		return nil, shared.Internal("Gagal mengunci pembayaran.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya pembayaran draft yang dapat diubah.")
	}
	if _, _, err := bankAccountLegTx(ctx, tx, in.BankAccountID, in.BranchID); err != nil {
		return nil, err
	}
	calc, err := computePaymentCalcTx(ctx, tx, in.VendorID, in.Kind, amount, in.Deductions, in.Allocations)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE payment SET doc_date = $2::date, posting_date = $3::date, bank_account_id = $4, amount = $5::numeric,
		pph_amount = $6::numeric, fee_amount = $7::numeric, bank_amount = $8::numeric, reference = $9, notes = $10,
		version = version + 1, updated_at = now() WHERE id = $1`,
		id, in.DocDate, in.PostingDate, in.BankAccountID, shared.FormatMoney(amount), shared.FormatMoney(calc.pph),
		shared.FormatMoney(calc.fee), shared.FormatMoney(calc.bankAmount), strPtr(in.Reference), strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui pembayaran.", err)
	}
	if err := savePaymentChildrenTx(ctx, tx, id, in.BranchID, calc, true); err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "payment_update", "payment", id, in.BranchID, map[string]any{
		"amount":        prev.Amount,
		"bankAccountId": prev.BankAccountID,
		"docDate":       prev.DocDate,
		"postingDate":   prev.PostingDate,
		"notes":         prev.Notes,
	}, map[string]any{
		"amount":        shared.FormatMoney(amount),
		"bankAccountId": in.BankAccountID,
		"docDate":       in.DocDate,
		"postingDate":   in.PostingDate,
		"notes":         in.Notes,
	}, "Ubah draft pembayaran pemasok", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembayaran.", err)
	}
	return s.GetPayment(ctx, actor, id)
}

func (s *Service) SubmitPayment(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*Payment, error) {
	prev, err := s.GetPayment(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:create", prev.BranchID); err != nil {
		return nil, err
	}
	if err := submitGeneric(ctx, s, actor, "payment", id, version, prev.BranchID, prev.Amount, meta); err != nil {
		return nil, err
	}
	return s.GetPayment(ctx, actor, id)
}

func (s *Service) PostPayment(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*Payment, error) {
	prev, err := s.GetPayment(ctx, actor, id)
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
		cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "payment_post", actor.ID, hashRequest("payment_post", id, itoa(version)))
		if err != nil {
			return nil, err
		}
		if !claimed {
			var out Payment
			if err := json.Unmarshal(cached, &out); err != nil {
				return nil, shared.Internal("Data respons idempotency rusak.", err)
			}
			return &out, nil
		}
	}
	p, err := s.loadPaymentTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci pembayaran.", err)
	}
	if p.Version != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if p.Status != "draft" && p.Status != "approved" {
		return nil, shared.Conflict("Pembayaran tidak dapat diposting pada status saat ini.")
	}
	if err := requireApprovalTx(ctx, tx, "payment", p.BranchID, p.Status, mustDec(p.Amount)); err != nil {
		return nil, err
	}
	if err := checkSupplierBlockTx(ctx, tx, p.VendorID, "payments", p.PostingDate); err != nil {
		return nil, err
	}
	periodID, err := system.RequireOpenPeriodTx(ctx, tx, p.PostingDate)
	if err != nil {
		return nil, err
	}
	bankAcc, _, err := bankAccountLegTx(ctx, tx, p.BankAccountID, p.BranchID)
	if err != nil {
		return nil, err
	}
	payableAcc, err := resolvePayableAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	advanceAcc, err := resolveAdvanceSupplierAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	amount := mustDec(p.Amount)
	// Re-check bill allocations against current outstanding under lock.
	billAlloc := decimal.Zero
	var allocs []PaymentAllocation
	for _, a := range p.Allocations {
		if a.TargetType == "vendor_bill" && a.BillID != nil {
			var st string
			var hold bool
			var vendor string
			if err := tx.QueryRow(ctx, `SELECT status, payment_hold, vendor_id FROM vendor_bill WHERE id = $1 FOR UPDATE`, *a.BillID).Scan(&st, &hold, &vendor); err != nil {
				return nil, shared.Internal("Gagal mengunci tagihan.", err)
			}
			if st != "posted" || hold || vendor != p.VendorID {
				return nil, shared.Conflict("Tagihan yang dialokasikan tidak dapat dibayar (status/ditahan/pemasok berbeda).")
			}
			outstanding, err := billOutstandingTx(ctx, tx, *a.BillID)
			if err != nil {
				return nil, err
			}
			if mustDec(a.Amount).GreaterThan(outstanding) {
				return nil, shared.Conflict("Alokasi melebihi sisa utang tagihan.")
			}
			billAlloc = billAlloc.Add(mustDec(a.Amount))
			allocs = append(allocs, a)
		}
	}
	if billAlloc.GreaterThan(amount) {
		return nil, shared.BadRequest("Total alokasi melebihi jumlah pembayaran.")
	}
	excess := amount.Sub(billAlloc)
	var jLines []accounting.JournalLineInput
	if billAlloc.IsPositive() {
		jLines = append(jLines, jLine(payableAcc, p.BranchID, p.VendorID, billAlloc, decimal.Zero, "Pelunasan utang usaha"))
	}
	if excess.IsPositive() {
		jLines = append(jLines, jLine(advanceAcc, p.BranchID, p.VendorID, excess, decimal.Zero, "Uang muka/kelebihan bayar pemasok"))
	}
	for _, d := range p.Deductions {
		amt := mustDec(d.Amount)
		switch d.Type {
		case "pph", "rounding", "other":
			jLines = append(jLines, jLine(d.AccountID, p.BranchID, p.VendorID, decimal.Zero, amt, "Potongan "+d.Type))
		case "bank_fee":
			jLines = append(jLines, jLine(d.AccountID, p.BranchID, "", amt, decimal.Zero, "Biaya bank"))
		}
	}
	jLines = append(jLines, jLine(bankAcc, p.BranchID, "", decimal.Zero, mustDec(p.BankAmount), "Kas/bank keluar"))
	if err := accounting.ValidateJournalBalance(jLines); err != nil {
		return nil, shared.Internal("Jurnal pembayaran tidak seimbang: "+err.Error(), err)
	}
	number, err := system.NextDocNumberTx(ctx, tx, "PAYMENT", p.BranchID, p.PostingDate)
	if err != nil {
		return nil, err
	}
	entryID, _, err := postJournalTx(ctx, tx, actor, "PAY", "PAY", p.BranchID, p.PostingDate, "payment", p.ID, "post", "Pembayaran "+number+" ke "+p.VendorName, jLines, meta)
	if err != nil {
		return nil, err
	}
	var oi []accounting.OpenItemInput
	for _, a := range allocs {
		oi = append(oi, accounting.OpenItemInput{
			Kind: "payable", PartyID: p.VendorID, AccountID: payableAcc, BranchID: p.BranchID,
			SourceType: "payment", SourceID: p.ID, TargetType: "vendor_bill", TargetID: *a.BillID,
			Amount: mustDec(a.Amount).Neg(), PostingDate: p.PostingDate, JournalEntryID: entryID,
		})
	}
	if excess.IsPositive() {
		oi = append(oi, accounting.OpenItemInput{
			Kind: "advance", PartyID: p.VendorID, AccountID: advanceAcc, BranchID: p.BranchID,
			SourceType: "payment", SourceID: p.ID, TargetType: "advance", TargetID: p.ID,
			Amount: excess, PostingDate: p.PostingDate, JournalEntryID: entryID,
		})
		// Ensure an advance allocation row exists for the excess.
		hasAdv := false
		for _, a := range p.Allocations {
			if a.TargetType == "advance" && a.Status == "aktif" {
				hasAdv = true
			}
		}
		if !hasAdv {
			if _, err := tx.Exec(ctx, `INSERT INTO payment_allocation (id, payment_id, bill_id, target_type, target_id, amount, status, posting_date)
				VALUES ($1,$2,NULL,'advance',$2,$3::numeric,'aktif',$4)`, shared.NewID("palloc"), p.ID, shared.FormatMoney(excess), p.PostingDate); err != nil {
				return nil, shared.Internal("Gagal menyimpan alokasi uang muka.", err)
			}
		}
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, oi); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE payment SET number = $2, period_id = $3, status = 'posted', posted_by = $4, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, periodID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui pembayaran.", err)
	}
	out, err := s.loadPaymentTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "payment_post", "payment", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if idempotencyKey != "" {
		bb, _ := json.Marshal(out)
		if err := completeIdempotencyTx(ctx, tx, idempotencyKey, 200, bb); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting pembayaran.", err)
	}
	return out, nil
}

// AllocatePayment applies an unallocated/advance balance of a posted payment to vendor bills (PUR-07).
func (s *Service) AllocatePayment(ctx context.Context, actor *auth.Actor, paymentID string, version int, inputs []PaymentAllocationInput, meta system.AuditMeta) (*Payment, error) {
	prev, err := s.GetPayment(ctx, actor, paymentID)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:post", prev.BranchID); err != nil {
		return nil, err
	}
	if prev.Status != "posted" {
		return nil, shared.Conflict("Hanya pembayaran yang sudah diposting yang dapat dialokasikan.")
	}
	if len(inputs) == 0 {
		return nil, shared.BadRequest("Minimal satu tagihan harus dipilih untuk dialokasikan.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id FROM payment WHERE id = $1 FOR UPDATE`, paymentID); err != nil {
		return nil, shared.Internal("Gagal mengunci pembayaran.", err)
	}
	var status string
	var v int
	var postingDate string
	if err := tx.QueryRow(ctx, `SELECT status, version, posting_date::text FROM payment WHERE id = $1`, paymentID).Scan(&status, &v, &postingDate); err != nil {
		return nil, shared.Internal("Gagal membaca pembayaran.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status != "posted" {
		return nil, shared.Conflict("Pembayaran tidak berstatus posted.")
	}
	today := shared.TodayDate(shared.DefaultTimezone)
	if !validDate(prev.PostingDate) || prev.PostingDate == "" {
		return nil, shared.BadRequest("Tanggal posting tidak valid.")
	}
	if _, err := system.RequireOpenPeriodTx(ctx, tx, today); err != nil {
		return nil, err
	}
	// Available credit = unallocated amount currently sitting in advance.
	advanceAcc, err := resolveAdvanceSupplierAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	payableAcc, err := resolvePayableAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	total := decimal.Zero
	seen := map[string]bool{}
	var newAllocs []struct {
		billID string
		amount decimal.Decimal
	}
	for _, in := range inputs {
		bid := strings.TrimSpace(in.BillID)
		amt, err := shared.ParseMoney(strings.TrimSpace(in.Amount))
		if err != nil || !amt.IsPositive() || bid == "" {
			return nil, shared.BadRequest("Alokasi tagihan tidak valid.")
		}
		if seen[bid] {
			return nil, shared.BadRequest("Tagihan yang sama dialokasikan lebih dari sekali.")
		}
		seen[bid] = true
		var st, vendor string
		var hold bool
		if err := tx.QueryRow(ctx, `SELECT status, vendor_id, payment_hold FROM vendor_bill WHERE id = $1 FOR UPDATE`, bid).Scan(&st, &vendor, &hold); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest("Tagihan tidak ditemukan.")
			}
			return nil, shared.Internal("Gagal membaca tagihan.", err)
		}
		if st != "posted" || vendor != prev.VendorID {
			return nil, shared.Conflict("Tagihan tidak dapat dialokasikan (belum diposting/pemasok berbeda).")
		}
		if hold {
			return nil, shared.Conflict("Tagihan sedang ditahan pembayarannya.")
		}
		outstanding, err := billOutstandingTx(ctx, tx, bid)
		if err != nil {
			return nil, err
		}
		if amt.GreaterThan(outstanding) {
			return nil, shared.Conflict("Alokasi melebihi sisa utang tagihan.")
		}
		total = total.Add(amt)
		newAllocs = append(newAllocs, struct {
			billID string
			amount decimal.Decimal
		}{bid, amt})
	}
	// Available advance open item balance for this payment.
	var advBalStr string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount),0)::text FROM open_item_entry WHERE kind = 'advance' AND target_type = 'advance' AND target_id = $1`, paymentID).Scan(&advBalStr); err != nil {
		return nil, shared.Internal("Gagal menghitung saldo uang muka pembayaran.", err)
	}
	if total.GreaterThan(mustDec(advBalStr)) {
		return nil, shared.Conflict("Nilai alokasi melebihi saldo uang muka/kelebihan bayar yang belum dialokasikan.")
	}
	jLines := []accounting.JournalLineInput{
		jLine(payableAcc, prev.BranchID, prev.VendorID, total, decimal.Zero, "Alokasi pembayaran ke tagihan"),
		jLine(advanceAcc, prev.BranchID, prev.VendorID, decimal.Zero, total, "Uang muka pemasok dialokasikan"),
	}
	if err := accounting.ValidateJournalBalance(jLines); err != nil {
		return nil, shared.Internal("Jurnal alokasi tidak seimbang: "+err.Error(), err)
	}
	entryID, _, err := postJournalTx(ctx, tx, actor, "JV", "JV", prev.BranchID, today, "payment", paymentID, "alloc:"+shared.NewID("x"), "Alokasi pembayaran "+deref(prev.Number), jLines, meta)
	if err != nil {
		return nil, err
	}
	var oi []accounting.OpenItemInput
	for _, na := range newAllocs {
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocation (id, payment_id, bill_id, target_type, target_id, amount, status, posting_date, created_by)
			VALUES ($1,$2,$3,'vendor_bill',$3,$4::numeric,'aktif',$5,$6)`, shared.NewID("palloc"), paymentID, na.billID, shared.FormatMoney(na.amount), today, actor.ID); err != nil {
			return nil, shared.Internal("Gagal menyimpan alokasi pembayaran.", err)
		}
		oi = append(oi,
			accounting.OpenItemInput{Kind: "payable", PartyID: prev.VendorID, AccountID: payableAcc, BranchID: prev.BranchID,
				SourceType: "payment", SourceID: paymentID, TargetType: "vendor_bill", TargetID: na.billID,
				Amount: na.amount.Neg(), PostingDate: today, JournalEntryID: entryID},
			accounting.OpenItemInput{Kind: "advance", PartyID: prev.VendorID, AccountID: advanceAcc, BranchID: prev.BranchID,
				SourceType: "payment", SourceID: paymentID, TargetType: "advance", TargetID: paymentID,
				Amount: na.amount.Neg(), PostingDate: today, JournalEntryID: entryID},
		)
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, oi); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE payment SET allocated_amount = allocated_amount + $2::numeric, version = version + 1, updated_at = now() WHERE id = $1`, paymentID, shared.FormatMoney(total)); err != nil {
		return nil, shared.Internal("Gagal memperbarui alokasi pembayaran.", err)
	}
	out, err := s.loadPaymentTx(ctx, tx, paymentID)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "payment_allocate", "payment", out.ID, out.BranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit alokasi pembayaran.", err)
	}
	return out, nil
}

// ReleaseAllocation releases a bill allocation and restores it as supplier advance (AC-40).
func (s *Service) ReleaseAllocation(ctx context.Context, actor *auth.Actor, allocationID, reason string, meta system.AuditMeta) (*Payment, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pelepasan alokasi wajib diisi.")
	}
	var paymentID, billID, amountStr, status, branchID string
	err := s.pool.QueryRow(ctx, `SELECT a.payment_id, COALESCE(a.bill_id, ''), a.amount::text, a.status, p.branch_id
		FROM payment_allocation a JOIN payment p ON p.id = a.payment_id WHERE a.id = $1`, allocationID).Scan(&paymentID, &billID, &amountStr, &status, &branchID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Alokasi pembayaran tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca alokasi pembayaran.", err)
	}
	if err := auth.Authorize(actor, "invoices_payments:post", branchID); err != nil {
		return nil, err
	}
	if status != "aktif" || billID == "" {
		return nil, shared.Conflict("Hanya alokasi tagihan yang masih aktif yang dapat dilepas.")
	}
	prev, err := s.GetPayment(ctx, actor, paymentID)
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id FROM payment WHERE id = $1 FOR UPDATE`, paymentID); err != nil {
		return nil, shared.Internal("Gagal mengunci pembayaran.", err)
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM payment_allocation WHERE id = $1 FOR UPDATE`, allocationID); err != nil {
		return nil, shared.Internal("Gagal mengunci alokasi.", err)
	}
	var curStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM payment_allocation WHERE id = $1`, allocationID).Scan(&curStatus); err != nil {
		return nil, shared.Internal("Gagal membaca alokasi.", err)
	}
	if curStatus != "aktif" {
		return nil, shared.Conflict("Alokasi sudah dilepas.")
	}
	today := shared.TodayDate(shared.DefaultTimezone)
	if _, err := system.RequireOpenPeriodTx(ctx, tx, today); err != nil {
		return nil, err
	}
	amt := mustDec(amountStr)
	payableAcc, err := resolvePayableAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	advanceAcc, err := resolveAdvanceSupplierAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	jLines := []accounting.JournalLineInput{
		jLine(advanceAcc, prev.BranchID, prev.VendorID, amt, decimal.Zero, "Kembali menjadi uang muka pemasok"),
		jLine(payableAcc, prev.BranchID, prev.VendorID, decimal.Zero, amt, "Pelepasan alokasi pembayaran"),
	}
	entryID, _, err := postJournalTx(ctx, tx, actor, "JV", "JV", prev.BranchID, today, "payment_release", allocationID, "post", "Pelepasan alokasi pembayaran "+deref(prev.Number), jLines, meta)
	if err != nil {
		return nil, err
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, []accounting.OpenItemInput{
		{Kind: "payable", PartyID: prev.VendorID, AccountID: payableAcc, BranchID: prev.BranchID,
			SourceType: "payment_release", SourceID: allocationID, TargetType: "vendor_bill", TargetID: billID,
			Amount: amt, PostingDate: today, JournalEntryID: entryID},
		{Kind: "advance", PartyID: prev.VendorID, AccountID: advanceAcc, BranchID: prev.BranchID,
			SourceType: "payment_release", SourceID: allocationID, TargetType: "advance", TargetID: paymentID,
			Amount: amt, PostingDate: today, JournalEntryID: entryID},
	}); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_allocation SET status = 'dilepas', released_at = now(), release_reason = $2, release_posting_date = $3::date WHERE id = $1`, allocationID, reason, today); err != nil {
		return nil, shared.Internal("Gagal memperbarui alokasi pembayaran.", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE payment SET allocated_amount = GREATEST(allocated_amount - $2::numeric, 0), version = version + 1, updated_at = now() WHERE id = $1`, paymentID, shared.FormatMoney(amt)); err != nil {
		return nil, shared.Internal("Gagal memperbarui pembayaran.", err)
	}
	out, err := s.loadPaymentTx(ctx, tx, paymentID)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "payment_release_allocation", "payment", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pelepasan alokasi.", err)
	}
	return out, nil
}

func (s *Service) CancelPayment(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*Payment, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	prev, err := s.GetPayment(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "invoices_payments:cancel", prev.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	var v int
	if err := tx.QueryRow(ctx, `SELECT status, version FROM payment WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		return nil, shared.Internal("Gagal mengunci pembayaran.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status == "cancelled" {
		return nil, shared.Conflict("Pembayaran sudah dibatalkan.")
	}
	today := shared.TodayDate(shared.DefaultTimezone)
	if status == "posted" {
		var active int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM payment_allocation WHERE payment_id = $1 AND status = 'aktif' AND bill_id IS NOT NULL`, id).Scan(&active); err != nil {
			return nil, shared.Internal("Gagal memeriksa alokasi pembayaran.", err)
		}
		if active > 0 {
			return nil, shared.Conflict("Pembayaran masih memiliki alokasi tagihan aktif; lepas alokasi terlebih dahulu.")
		}
		if _, err := system.RequireOpenPeriodTx(ctx, tx, today); err != nil {
			return nil, err
		}
		var consumed bool
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) <> 0 FROM open_item_entry
			WHERE target_type = 'advance' AND target_id = $1 AND source_type NOT IN ('payment', 'payment_release')`, id).Scan(&consumed); err != nil {
			return nil, shared.Internal("Gagal memeriksa pemakaian uang muka.", err)
		}
		if consumed {
			return nil, shared.Conflict("Uang muka pembayaran ini sudah dipakai dokumen lain; batalkan dokumen tersebut terlebih dahulu.")
		}
		// Balik semua jurnal milik pembayaran (posting, alokasi, lepas alokasi), lalu open item-nya.
		const own = `((source_type = 'payment' AND source_id = $1) OR
			(source_type = 'payment_release' AND source_id IN (SELECT id FROM payment_allocation WHERE payment_id = $1)))`
		entries, err := originalEntriesTx(ctx, tx, own, id)
		if err != nil {
			return nil, err
		}
		reversal := map[string]string{}
		for _, j := range entries {
			rid, err := reverseEntryTx(ctx, tx, actor, j.id, j.sourceType, j.sourceID, reversePurpose(j.purpose), today, "Pembatalan pembayaran "+deref(prev.Number), meta)
			if err != nil {
				return nil, err
			}
			reversal[j.id] = rid
		}
		rows, err := tx.Query(ctx, `SELECT id, kind, party_id, account_id, branch_id, target_type, target_id, amount::text, due_date::text, source_id, journal_entry_id
			FROM open_item_entry WHERE `+own+` ORDER BY created_at, id`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca open item pembayaran.", err)
		}
		var oi []accounting.OpenItemInput
		for rows.Next() {
			var oid, kind, party, acc, br, tt, tid, amt, sourceID, entryID string
			var due *string
			if err := rows.Scan(&oid, &kind, &party, &acc, &br, &tt, &tid, &amt, &due, &sourceID, &entryID); err != nil {
				rows.Close()
				return nil, shared.Internal("Gagal memindai open item pembayaran.", err)
			}
			oi = append(oi, accounting.OpenItemInput{Kind: kind, PartyID: party, AccountID: acc, BranchID: br,
				SourceType: "payment_cancel", SourceID: sourceID, TargetType: tt, TargetID: tid, Amount: mustDec(amt).Neg(),
				PostingDate: today, DueDate: deref(due), JournalEntryID: reversal[entryID], ReversesID: oid})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, shared.Internal("Gagal membaca open item pembayaran.", err)
		}
		if len(oi) > 0 {
			if err := accounting.PostOpenItemsTx(ctx, tx, actor, oi); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocation SET status = 'dilepas', released_at = now(), release_reason = $2, release_posting_date = $3::date WHERE payment_id = $1 AND status = 'aktif'`, id, reason, today); err != nil {
			return nil, shared.Internal("Gagal melepas alokasi pembayaran.", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE payment SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan pembayaran.", err)
	}
	out, err := s.loadPaymentTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "payment_cancel", "payment", out.ID, out.BranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan pembayaran.", err)
	}
	return out, nil
}
