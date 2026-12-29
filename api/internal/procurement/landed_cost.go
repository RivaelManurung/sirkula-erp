package procurement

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
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// LandedCostCharge represents one additional freight/duty/handling charge line (PUR-12).
type LandedCostCharge struct {
	ID                 string `json:"id"`
	LandedCostID       string `json:"landedCostId"`
	LineNo             int    `json:"lineNo"`
	Description        string `json:"description"`
	ExpenseAccountID   string `json:"expenseAccountId"`
	ExpenseAccountCode string `json:"expenseAccountCode,omitempty"`
	ExpenseAccountName string `json:"expenseAccountName,omitempty"`
	Amount             string `json:"amount"`
}

// LandedCostAllocation represents the allocated landed cost for one goods receipt line (PUR-12).
type LandedCostAllocation struct {
	ID              string `json:"id"`
	LandedCostID    string `json:"landedCostId"`
	ReceiptID       string `json:"receiptId"`
	ReceiptNumber   string `json:"receiptNumber,omitempty"`
	ReceiptLineID   string `json:"receiptLineId"`
	ItemID          string `json:"itemId"`
	SKU             string `json:"sku,omitempty"`
	ItemName        string `json:"itemName,omitempty"`
	WarehouseID     string `json:"warehouseId"`
	WarehouseName   string `json:"warehouseName,omitempty"`
	BasisValue      string `json:"basisValue"`
	AllocatedAmount string `json:"allocatedAmount"`
}

// LandedCost represents a landed cost document with receipts, charges, and allocations (PUR-12).
type LandedCost struct {
	ID                string                 `json:"id"`
	Number            *string                `json:"number"`
	BranchID          string                 `json:"branchId"`
	BranchCode        string                 `json:"branchCode,omitempty"`
	DocDate           string                 `json:"docDate"`
	PostingDate       string                 `json:"postingDate"`
	AllocationMethod  string                 `json:"allocationMethod"`
	TotalCharges      string                 `json:"totalCharges,omitempty"`
	JournalEntryID    *string                `json:"journalEntryId"`
	ReversalJournalID *string                `json:"reversalJournalId"`
	Status            string                 `json:"status"`
	Version           int                    `json:"version"`
	Notes             *string                `json:"notes"`
	CancelReason      *string                `json:"cancelReason"`
	CreatedBy         string                 `json:"createdBy"`
	PostedBy          *string                `json:"postedBy"`
	PostedAt          *time.Time             `json:"postedAt"`
	CancelledBy       *string                `json:"cancelledBy"`
	CancelledAt       *time.Time             `json:"cancelledAt"`
	CreatedAt         time.Time              `json:"createdAt"`
	UpdatedAt         time.Time              `json:"updatedAt"`
	ReceiptIDs        []string               `json:"receiptIds"`
	Charges           []LandedCostCharge     `json:"charges"`
	Allocations       []LandedCostAllocation `json:"allocations"`
}

// LandedCostChargeInput is the input for one landed cost charge line.
type LandedCostChargeInput struct {
	Description      string `json:"description"`
	ExpenseAccountID string `json:"expenseAccountId"`
	Amount           string `json:"amount"`
}

// LandedCostInput is the payload for creating or updating a landed cost document.
type LandedCostInput struct {
	Version          int                     `json:"version"`
	BranchID         string                  `json:"branchId"`
	DocDate          string                  `json:"docDate"`
	PostingDate      string                  `json:"postingDate"`
	AllocationMethod string                  `json:"allocationMethod"`
	Notes            string                  `json:"notes"`
	ReceiptIDs       []string                `json:"receiptIds"`
	Charges          []LandedCostChargeInput `json:"charges"`
}

// LandedCostFilter filters landed cost list queries.
type LandedCostFilter struct {
	BranchID string
	Status   string
	Limit    int
	Offset   int
}

func validAllocationMethod(m string) bool {
	switch m {
	case "value", "qty", "weight", "volume":
		return true
	}
	return false
}

// ListLandedCosts lists landed cost documents within actor's accessible branches (PUR-12).
func (s *Service) ListLandedCosts(ctx context.Context, actor *auth.Actor, f LandedCostFilter) ([]LandedCost, int, error) {
	if err := auth.AuthorizeAny(actor, []string{"inventory:view", "invoices_payments:view"}, f.BranchID); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	where := `WHERE lc.branch_id = ANY($1)`
	args := []any{actor.AllowedBranchIDsForAny("inventory:view", "invoices_payments:view")}
	idx := 2
	if strings.TrimSpace(f.BranchID) != "" {
		where += fmt.Sprintf(" AND lc.branch_id = $%d", idx)
		args = append(args, strings.TrimSpace(f.BranchID))
		idx++
	}
	if strings.TrimSpace(f.Status) != "" {
		where += fmt.Sprintf(" AND lc.status = $%d", idx)
		args = append(args, strings.TrimSpace(f.Status))
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM landed_cost lc "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung daftar landed cost.", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT lc.id, lc.number, lc.branch_id, b.code, lc.doc_date::text, lc.posting_date::text,
		       lc.allocation_method, lc.total_charges::text, lc.journal_entry_id, lc.reversal_journal_id,
		       lc.status, lc.version, lc.notes, lc.cancel_reason,
		       lc.created_by, lc.posted_by, lc.posted_at, lc.cancelled_by, lc.cancelled_at,
		       lc.created_at, lc.updated_at
		FROM landed_cost lc
		JOIN branch b ON b.id = lc.branch_id
		%s
		ORDER BY lc.posting_date DESC, lc.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar landed cost.", err)
	}
	defer rows.Close()

	out := []LandedCost{}
	for rows.Next() {
		var lc LandedCost
		if err := rows.Scan(
			&lc.ID, &lc.Number, &lc.BranchID, &lc.BranchCode, &lc.DocDate, &lc.PostingDate,
			&lc.AllocationMethod, &lc.TotalCharges, &lc.JournalEntryID, &lc.ReversalJournalID,
			&lc.Status, &lc.Version, &lc.Notes, &lc.CancelReason,
			&lc.CreatedBy, &lc.PostedBy, &lc.PostedAt, &lc.CancelledBy, &lc.CancelledAt,
			&lc.CreatedAt, &lc.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai landed cost.", err)
		}
		lc.ReceiptIDs = []string{}
		lc.Charges = []LandedCostCharge{}
		lc.Allocations = []LandedCostAllocation{}
		if actor.ShouldHideCost("inventory:view") {
			lc.TotalCharges = ""
		}
		out = append(out, lc)
	}
	return out, total, rows.Err()
}

// GetLandedCost fetches a single landed cost document with receiptIds, charges, and allocations (PUR-12).
func (s *Service) GetLandedCost(ctx context.Context, actor *auth.Actor, id string) (*LandedCost, error) {
	if err := auth.AuthorizeAny(actor, []string{"inventory:view", "invoices_payments:view"}, ""); err != nil {
		return nil, err
	}
	var lc LandedCost
	err := s.pool.QueryRow(ctx, `
		SELECT lc.id, lc.number, lc.branch_id, b.code, lc.doc_date::text, lc.posting_date::text,
		       lc.allocation_method, lc.total_charges::text, lc.journal_entry_id, lc.reversal_journal_id,
		       lc.status, lc.version, lc.notes, lc.cancel_reason,
		       lc.created_by, lc.posted_by, lc.posted_at, lc.cancelled_by, lc.cancelled_at,
		       lc.created_at, lc.updated_at
		FROM landed_cost lc
		JOIN branch b ON b.id = lc.branch_id
		WHERE lc.id = $1
	`, id).Scan(
		&lc.ID, &lc.Number, &lc.BranchID, &lc.BranchCode, &lc.DocDate, &lc.PostingDate,
		&lc.AllocationMethod, &lc.TotalCharges, &lc.JournalEntryID, &lc.ReversalJournalID,
		&lc.Status, &lc.Version, &lc.Notes, &lc.CancelReason,
		&lc.CreatedBy, &lc.PostedBy, &lc.PostedAt, &lc.CancelledBy, &lc.CancelledAt,
		&lc.CreatedAt, &lc.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Landed cost tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca landed cost.", err)
	}
	if err := auth.AuthorizeAny(actor, []string{"inventory:view", "invoices_payments:view"}, lc.BranchID); err != nil {
		return nil, err
	}

	if actor.ShouldHideCost("inventory:view") {
		lc.TotalCharges = ""
		return &lc, nil
	}

	// Receipt IDs
	rRows, err := s.pool.Query(ctx, `SELECT receipt_id FROM landed_cost_receipt WHERE landed_cost_id = $1 ORDER BY receipt_id ASC`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca penerimaan landed cost.", err)
	}
	defer rRows.Close()
	lc.ReceiptIDs = []string{}
	for rRows.Next() {
		var rid string
		if err := rRows.Scan(&rid); err != nil {
			return nil, shared.Internal("Gagal memindai penerimaan landed cost.", err)
		}
		lc.ReceiptIDs = append(lc.ReceiptIDs, rid)
	}
	if err := rRows.Err(); err != nil {
		return nil, err
	}

	// Charges
	cRows, err := s.pool.Query(ctx, `
		SELECT c.id, c.landed_cost_id, c.line_no, c.description, c.expense_account_id,
		       a.code, a.name, c.amount::text
		FROM landed_cost_charge c
		JOIN account a ON a.id = c.expense_account_id
		WHERE c.landed_cost_id = $1
		ORDER BY c.line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca biaya landed cost.", err)
	}
	defer cRows.Close()
	lc.Charges = []LandedCostCharge{}
	for cRows.Next() {
		var c LandedCostCharge
		if err := cRows.Scan(&c.ID, &c.LandedCostID, &c.LineNo, &c.Description,
			&c.ExpenseAccountID, &c.ExpenseAccountCode, &c.ExpenseAccountName, &c.Amount); err != nil {
			return nil, shared.Internal("Gagal memindai biaya landed cost.", err)
		}
		lc.Charges = append(lc.Charges, c)
	}
	if err := cRows.Err(); err != nil {
		return nil, err
	}

	// Allocations
	aRows, err := s.pool.Query(ctx, `
		SELECT a.id, a.landed_cost_id, a.receipt_id, COALESCE(gr.number, ''), a.receipt_line_id,
		       a.item_id, i.sku, i.name, a.warehouse_id, w.name,
		       a.basis_value::text, a.allocated_amount::text
		FROM landed_cost_allocation a
		JOIN goods_receipt gr ON gr.id = a.receipt_id
		JOIN item i ON i.id = a.item_id
		JOIN warehouse w ON w.id = a.warehouse_id
		WHERE a.landed_cost_id = $1
		ORDER BY a.id ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alokasi landed cost.", err)
	}
	defer aRows.Close()
	lc.Allocations = []LandedCostAllocation{}
	for aRows.Next() {
		var a LandedCostAllocation
		if err := aRows.Scan(&a.ID, &a.LandedCostID, &a.ReceiptID, &a.ReceiptNumber, &a.ReceiptLineID,
			&a.ItemID, &a.SKU, &a.ItemName, &a.WarehouseID, &a.WarehouseName,
			&a.BasisValue, &a.AllocatedAmount); err != nil {
			return nil, shared.Internal("Gagal memindai alokasi landed cost.", err)
		}
		lc.Allocations = append(lc.Allocations, a)
	}
	return &lc, aRows.Err()
}

type parsedLCCharge struct {
	description      string
	expenseAccountID string
	amount           decimal.Decimal
}

func validateLandedCostInput(in LandedCostInput) ([]string, []parsedLCCharge, decimal.Decimal, error) {
	if strings.TrimSpace(in.BranchID) == "" {
		return nil, nil, decimal.Zero, shared.BadRequest("Cabang wajib dipilih.")
	}
	method := strings.TrimSpace(in.AllocationMethod)
	if method == "" {
		method = "value"
	}
	if !validAllocationMethod(method) {
		return nil, nil, decimal.Zero, shared.BadRequest("Metode alokasi tidak valid (gunakan value, qty, weight, atau volume).")
	}

	seen := map[string]bool{}
	receiptIDs := make([]string, 0, len(in.ReceiptIDs))
	for _, rid := range in.ReceiptIDs {
		t := strings.TrimSpace(rid)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		receiptIDs = append(receiptIDs, t)
	}
	if len(receiptIDs) == 0 {
		return nil, nil, decimal.Zero, shared.BadRequest("Minimal 1 penerimaan barang wajib dipilih.")
	}
	if len(in.Charges) == 0 {
		return nil, nil, decimal.Zero, shared.BadRequest("Minimal 1 komponen biaya tambahan wajib diisi.")
	}

	total := decimal.Zero
	charges := make([]parsedLCCharge, 0, len(in.Charges))
	for i, c := range in.Charges {
		desc := strings.TrimSpace(c.Description)
		acct := strings.TrimSpace(c.ExpenseAccountID)
		if desc == "" || acct == "" {
			return nil, nil, decimal.Zero, shared.BadRequest(fmt.Sprintf("Biaya %d: deskripsi dan akun biaya wajib diisi.", i+1))
		}
		amt, err := shared.ParseMoney(c.Amount)
		if err != nil {
			return nil, nil, decimal.Zero, err
		}
		if !amt.IsPositive() {
			return nil, nil, decimal.Zero, shared.BadRequest(fmt.Sprintf("Biaya %d: nominal harus lebih dari 0.", i+1))
		}
		total = total.Add(amt)
		charges = append(charges, parsedLCCharge{
			description:      desc,
			expenseAccountID: acct,
			amount:           amt,
		})
	}
	return receiptIDs, charges, total, nil
}

// CreateLandedCost creates a draft landed cost document (PUR-12).
func (s *Service) CreateLandedCost(ctx context.Context, actor *auth.Actor, in LandedCostInput, meta system.AuditMeta) (*LandedCost, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.AuthorizeAny(actor, []string{"inventory:create", "invoices_payments:create"}, in.BranchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.AllocationMethod) == "" {
		in.AllocationMethod = "value"
	}
	receiptIDs, charges, total, err := validateLandedCostInput(in)
	if err != nil {
		return nil, err
	}
	postingDate := parseDateOrToday(in.PostingDate)
	docDate := strings.TrimSpace(in.DocDate)
	if docDate == "" {
		docDate = postingDate
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("lct")
	if _, err := tx.Exec(ctx, `
		INSERT INTO landed_cost (
			id, branch_id, doc_date, posting_date, allocation_method,
			total_charges, status, version, notes, created_by
		) VALUES ($1, $2, $3::date, $4::date, $5, $6::numeric, 'draft', 1, $7, $8)
	`, id, in.BranchID, docDate, postingDate, strings.TrimSpace(in.AllocationMethod),
		shared.FormatMoney(total), emptyToNil(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal membuat landed cost.", err)
	}

	for _, rid := range receiptIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO landed_cost_receipt (id, landed_cost_id, receipt_id)
			VALUES ($1, $2, $3)
		`, shared.NewID("lcr"), id, rid); err != nil {
			return nil, shared.Internal("Gagal menyimpan penerimaan landed cost.", err)
		}
	}
	for i, c := range charges {
		if _, err := tx.Exec(ctx, `
			INSERT INTO landed_cost_charge (id, landed_cost_id, line_no, description, expense_account_id, amount)
			VALUES ($1, $2, $3, $4, $5, $6::numeric)
		`, shared.NewID("lcc"), id, i+1, c.description, c.expenseAccountID, shared.FormatMoney(c.amount)); err != nil {
			return nil, shared.Internal("Gagal menyimpan komponen biaya landed cost.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "landed_cost_create", "landed_cost", &id, &in.BranchID, nil, in, "Buat landed cost", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan landed cost.", err)
	}
	return s.GetLandedCost(ctx, actor, id)
}

// UpdateLandedCost updates a draft landed cost document with optimistic locking (PUR-12).
func (s *Service) UpdateLandedCost(ctx context.Context, actor *auth.Actor, id string, in LandedCostInput, meta system.AuditMeta) (*LandedCost, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.AuthorizeAny(actor, []string{"inventory:create", "invoices_payments:create"}, in.BranchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.AllocationMethod) == "" {
		in.AllocationMethod = "value"
	}
	receiptIDs, charges, total, err := validateLandedCostInput(in)
	if err != nil {
		return nil, err
	}
	postingDate := parseDateOrToday(in.PostingDate)
	docDate := strings.TrimSpace(in.DocDate)
	if docDate == "" {
		docDate = postingDate
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, branchID string
	var curVer int
	err = tx.QueryRow(ctx, `SELECT status, branch_id, version FROM landed_cost WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branchID, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Landed cost tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci landed cost.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya landed cost berstatus draft yang dapat diubah.")
	}
	if in.Version > 0 && in.Version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah. Muat ulang dan coba lagi.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE landed_cost
		SET doc_date = $2::date, posting_date = $3::date, allocation_method = $4,
		    total_charges = $5::numeric, notes = $6, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, docDate, postingDate, strings.TrimSpace(in.AllocationMethod),
		shared.FormatMoney(total), emptyToNil(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui landed cost.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM landed_cost_receipt WHERE landed_cost_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus penerimaan lama.", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM landed_cost_charge WHERE landed_cost_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus komponen biaya lama.", err)
	}
	for _, rid := range receiptIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO landed_cost_receipt (id, landed_cost_id, receipt_id)
			VALUES ($1, $2, $3)
		`, shared.NewID("lcr"), id, rid); err != nil {
			return nil, shared.Internal("Gagal menyimpan penerimaan landed cost.", err)
		}
	}
	for i, c := range charges {
		if _, err := tx.Exec(ctx, `
			INSERT INTO landed_cost_charge (id, landed_cost_id, line_no, description, expense_account_id, amount)
			VALUES ($1, $2, $3, $4, $5, $6::numeric)
		`, shared.NewID("lcc"), id, i+1, c.description, c.expenseAccountID, shared.FormatMoney(c.amount)); err != nil {
			return nil, shared.Internal("Gagal menyimpan komponen biaya landed cost.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "landed_cost_update", "landed_cost", &id, &branchID, nil, in, "Perbarui landed cost", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan landed cost.", err)
	}
	return s.GetLandedCost(ctx, actor, id)
}

// PostLandedCost distributes total_charges across goods_receipt_line rows of selected posted receipts,
// updates stock_balance.value (+ stock_ledger with qty_delta=0), and posts a balanced journal entry (PUR-12).
func (s *Service) PostLandedCost(ctx context.Context, actor *auth.Actor, id string, version int, idempotencyKey string, meta system.AuditMeta) (*LandedCost, error) {
	if err := auth.AuthorizeAny(actor, []string{"inventory:post", "invoices_payments:post"}, ""); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	reqHash := hashParts("landed_cost_post", id, fmt.Sprintf("%d", version))
	cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "landed_cost_post", actor.ID, reqHash)
	if err != nil {
		return nil, err
	}
	if !claimed && len(cached) > 0 {
		var out LandedCost
		if err := json.Unmarshal(cached, &out); err == nil {
			return &out, nil
		}
	}

	var (
		branchID, postingDate, method, totalStr, status string
		curVer                                          int
		curNum                                          *string
	)
	err = tx.QueryRow(ctx, `
		SELECT branch_id, posting_date::text, allocation_method, total_charges::text, status, version, number
		FROM landed_cost
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&branchID, &postingDate, &method, &totalStr, &status, &curVer, &curNum)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Landed cost tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci landed cost.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya landed cost berstatus draft yang dapat diposting.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	if _, err := requireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	totalCharges, _ := decimal.NewFromString(totalStr)
	if !totalCharges.IsPositive() {
		return nil, shared.BadRequest("Total biaya landed cost harus lebih dari 0.")
	}

	// Load charges
	cRows, err := tx.Query(ctx, `
		SELECT expense_account_id, amount::text, description
		FROM landed_cost_charge
		WHERE landed_cost_id = $1
		ORDER BY line_no ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca komponen biaya landed cost.", err)
	}
	type chargeRow struct {
		accountID string
		amount    decimal.Decimal
		desc      string
	}
	charges := []chargeRow{}
	for cRows.Next() {
		var acct, amtStr, desc string
		if err := cRows.Scan(&acct, &amtStr, &desc); err != nil {
			cRows.Close()
			return nil, shared.Internal("Gagal memindai komponen biaya.", err)
		}
		amt, _ := decimal.NewFromString(amtStr)
		charges = append(charges, chargeRow{accountID: acct, amount: amt, desc: desc})
	}
	cRows.Close()
	if err := cRows.Err(); err != nil {
		return nil, err
	}
	if len(charges) == 0 {
		return nil, shared.BadRequest("Tidak ada komponen biaya untuk dialokasikan.")
	}

	// Verify all linked receipts are posted and in the same branch
	rRows, err := tx.Query(ctx, `
		SELECT gr.id, gr.status, gr.branch_id
		FROM landed_cost_receipt lcr
		JOIN goods_receipt gr ON gr.id = lcr.receipt_id
		WHERE lcr.landed_cost_id = $1
		ORDER BY gr.id ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal memeriksa penerimaan barang.", err)
	}
	receiptIDs := []string{}
	for rRows.Next() {
		var rid, rStatus, rBranch string
		if err := rRows.Scan(&rid, &rStatus, &rBranch); err != nil {
			rRows.Close()
			return nil, shared.Internal("Gagal memindai penerimaan barang.", err)
		}
		if rStatus != "posted" {
			rRows.Close()
			return nil, shared.Conflict("Semua penerimaan barang harus berstatus posted sebelum landed cost diposting.")
		}
		if rBranch != branchID {
			rRows.Close()
			return nil, shared.BadRequest("Semua penerimaan barang harus berada pada cabang yang sama dengan landed cost.")
		}
		receiptIDs = append(receiptIDs, rid)
	}
	rRows.Close()
	if err := rRows.Err(); err != nil {
		return nil, err
	}
	if len(receiptIDs) == 0 {
		return nil, shared.BadRequest("Minimal 1 penerimaan barang wajib dipilih.")
	}

	// Fetch receipt lines with basis data
	glRows, err := tx.Query(ctx, `
		SELECT grl.id, grl.receipt_id, grl.item_id,
		       COALESCE(grl.stock_warehouse_id, gr.warehouse_id) AS warehouse_id,
		       grl.base_qty::text, grl.line_value::text,
		       COALESCE(i.weight, 0)::text, COALESCE(i.volume, 0)::text
		FROM goods_receipt_line grl
		JOIN goods_receipt gr ON gr.id = grl.receipt_id
		JOIN item i ON i.id = grl.item_id
		WHERE grl.receipt_id = ANY($1)
		  AND i.item_type = 'stock'
		ORDER BY grl.receipt_id ASC, grl.line_no ASC
	`, receiptIDs)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris penerimaan barang.", err)
	}
	type allocTarget struct {
		receiptLineID string
		receiptID     string
		itemID        string
		warehouseID   string
		basis         decimal.Decimal
		allocated     decimal.Decimal
	}
	targets := []allocTarget{}
	totalBasis := decimal.Zero
	for glRows.Next() {
		var (
			rlID, rID, itemID, whID              string
			qtyStr, valStr, weightStr, volumeStr string
		)
		if err := glRows.Scan(&rlID, &rID, &itemID, &whID, &qtyStr, &valStr, &weightStr, &volumeStr); err != nil {
			glRows.Close()
			return nil, shared.Internal("Gagal memindai baris penerimaan barang.", err)
		}
		qty, _ := decimal.NewFromString(qtyStr)
		val, _ := decimal.NewFromString(valStr)
		weight, _ := decimal.NewFromString(weightStr)
		volume, _ := decimal.NewFromString(volumeStr)

		var basis decimal.Decimal
		switch method {
		case "qty":
			basis = qty
		case "weight":
			basis = qty.Mul(weight)
		case "volume":
			basis = qty.Mul(volume)
		default: // "value"
			basis = val
		}
		totalBasis = totalBasis.Add(basis)
		targets = append(targets, allocTarget{
			receiptLineID: rlID,
			receiptID:     rID,
			itemID:        itemID,
			warehouseID:   whID,
			basis:         basis,
		})
	}
	glRows.Close()
	if err := glRows.Err(); err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, shared.BadRequest("Tidak ada baris barang stok pada penerimaan yang dipilih.")
	}
	if !totalBasis.IsPositive() {
		return nil, shared.BadRequest(fmt.Sprintf("Total basis alokasi (%s) bernilai nol. Periksa data barang atau ganti metode alokasi.", method))
	}

	// Distribute totalCharges across targets; put rounding remainder on the last line
	runningAllocated := decimal.Zero
	for i := range targets {
		if i == len(targets)-1 {
			targets[i].allocated = shared.RoundMoney(totalCharges.Sub(runningAllocated))
		} else {
			share := shared.RoundMoney(totalCharges.Mul(targets[i].basis).DivRound(totalBasis, 12))
			targets[i].allocated = share
			runningAllocated = runningAllocated.Add(share)
		}
	}

	// Assign document number
	num := derefStr(curNum)
	if num == "" {
		num, err = nextDocNumberTx(ctx, tx, "LC", branchID, postingDate, "LC")
		if err != nil {
			return nil, err
		}
	}

	// Lock & update stock_balance.value in deterministic order, insert allocation + stock_ledger
	orderIdx := make([]int, len(targets))
	for i := range targets {
		orderIdx[i] = i
	}
	sort.Slice(orderIdx, func(a, b int) bool {
		ta, tb := targets[orderIdx[a]], targets[orderIdx[b]]
		if ta.itemID != tb.itemID {
			return ta.itemID < tb.itemID
		}
		return ta.warehouseID < tb.warehouseID
	})

	postingAt := time.Now().UTC()
	debitByStockAccount := map[string]decimal.Decimal{}

	for _, i := range orderIdx {
		t := &targets[i]
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_balance (item_id, warehouse_id, qty, value, reserved_qty)
			VALUES ($1, $2, 0.000000, 0.00, 0.000000)
			ON CONFLICT (item_id, warehouse_id) DO NOTHING
		`, t.itemID, t.warehouseID); err != nil {
			return nil, shared.Internal("Gagal menyiapkan saldo stok.", err)
		}

		var balQtyStr string
		if err := tx.QueryRow(ctx, `
			SELECT qty::text FROM stock_balance
			WHERE item_id = $1 AND warehouse_id = $2
			FOR UPDATE
		`, t.itemID, t.warehouseID).Scan(&balQtyStr); err != nil {
			return nil, shared.Internal("Gagal mengunci saldo stok.", err)
		}
		balQty, _ := decimal.NewFromString(balQtyStr)
		if !balQty.IsPositive() && !t.allocated.IsZero() {
			return nil, shared.Conflict("Stok barang di gudang sudah habis (jumlah = 0), tidak dapat menambahkan nilai landed cost.")
		}

		allocID := shared.NewID("lca")
		if _, err := tx.Exec(ctx, `
			INSERT INTO landed_cost_allocation (
				id, landed_cost_id, receipt_id, receipt_line_id, item_id,
				warehouse_id, basis_value, allocated_amount
			) VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric)
		`, allocID, id, t.receiptID, t.receiptLineID, t.itemID,
			t.warehouseID, t.basis.StringFixed(6), shared.FormatMoney(t.allocated)); err != nil {
			return nil, shared.Internal("Gagal menyimpan alokasi landed cost.", err)
		}

		if !t.allocated.IsZero() {
			if _, err := tx.Exec(ctx, `
				UPDATE stock_balance
				SET value = value + $3::numeric, updated_at = now()
				WHERE item_id = $1 AND warehouse_id = $2
			`, t.itemID, t.warehouseID, shared.FormatMoney(t.allocated)); err != nil {
				return nil, shared.Internal("Gagal memperbarui nilai saldo stok.", err)
			}

			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_ledger (
					id, item_id, warehouse_id, branch_id, posting_at, posting_date,
					source_type, source_id, source_line_id,
					qty_delta, unit_cost, value_delta, created_by
				) VALUES (
					$1, $2, $3, $4, $5, $6::date,
					'landed_cost', $7, $8,
					0.000000, 0.000000, $9::numeric, $10
				)
			`, shared.NewID("sl"), t.itemID, t.warehouseID, branchID, postingAt, postingDate,
				id, allocID, shared.FormatMoney(t.allocated), actor.ID); err != nil {
				return nil, shared.Internal("Gagal mencatat stock ledger landed cost.", err)
			}

			stockAcctID, err := inventory.ResolveStockAccountTx(ctx, tx, t.warehouseID)
			if err != nil {
				return nil, err
			}
			debitByStockAccount[stockAcctID] = debitByStockAccount[stockAcctID].Add(t.allocated)
		}
	}

	// Build balanced journal: Dr Persediaan / Cr Akun Biaya Landed
	jeLines := make([]accounting.JournalLineInput, 0, len(debitByStockAccount)+len(charges))
	stockAcctKeys := make([]string, 0, len(debitByStockAccount))
	for k := range debitByStockAccount {
		stockAcctKeys = append(stockAcctKeys, k)
	}
	sort.Strings(stockAcctKeys)
	for _, acctID := range stockAcctKeys {
		amt := debitByStockAccount[acctID]
		if amt.IsPositive() {
			jeLines = append(jeLines, accounting.JournalLineInput{
				AccountID: acctID,
				BranchID:  branchID,
				Debit:     amt,
				Credit:    decimal.Zero,
				Memo:      "Landed Cost " + num,
			})
		} else if amt.IsNegative() {
			jeLines = append(jeLines, accounting.JournalLineInput{
				AccountID: acctID,
				BranchID:  branchID,
				Debit:     decimal.Zero,
				Credit:    amt.Abs(),
				Memo:      "Landed Cost " + num,
			})
		}
	}
	for _, c := range charges {
		jeLines = append(jeLines, accounting.JournalLineInput{
			AccountID: c.accountID,
			BranchID:  branchID,
			Debit:     decimal.Zero,
			Credit:    c.amount,
			Memo:      c.desc,
		})
	}

	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       "JE",
		DefaultPrefix: "JE",
		BranchID:      branchID,
		PostingDate:   postingDate,
		SourceType:    "landed_cost",
		SourceID:      id,
		Purpose:       "post",
		Memo:          "Posting Landed Cost " + num,
		Lines:         jeLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE landed_cost
		SET number = $2, journal_entry_id = $3, status = 'posted',
		    posted_by = $4, posted_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, num, jeID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status landed cost.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "landed_cost_post", "landed_cost", &id, &branchID,
		map[string]any{"status": "draft"},
		map[string]any{"status": "posted", "number": num, "journalEntryId": jeID, "totalCharges": shared.FormatMoney(totalCharges)},
		"Posting landed cost", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit posting landed cost.", err)
	}

	out, err := s.GetLandedCost(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(idempotencyKey) != "" {
		if b, mErr := json.Marshal(out); mErr == nil {
			tx2, bErr := s.pool.Begin(ctx)
			if bErr == nil {
				_ = completeIdempotencyTx(ctx, tx2, idempotencyKey, 200, b)
				_ = tx2.Commit(ctx)
			}
		}
	}
	return out, nil
}

// CancelLandedCost cancels a draft or posted landed cost document (PUR-12).
// For posted documents, it reverses both stock_ledger/stock_balance value deltas and the journal entry.
func (s *Service) CancelLandedCost(ctx context.Context, actor *auth.Actor, id string, version int, reason string, idempotencyKey string, meta system.AuditMeta) (*LandedCost, error) {
	if err := auth.AuthorizeAny(actor, []string{"inventory:cancel", "invoices_payments:cancel"}, ""); err != nil {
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

	reqHash := hashParts("landed_cost_cancel", id, fmt.Sprintf("%d", version), reason)
	cached, claimed, err := claimIdempotencyTx(ctx, tx, idempotencyKey, "landed_cost_cancel", actor.ID, reqHash)
	if err != nil {
		return nil, err
	}
	if !claimed && len(cached) > 0 {
		var out LandedCost
		if err := json.Unmarshal(cached, &out); err == nil {
			return &out, nil
		}
	}

	var (
		branchID, postingDate, status string
		curVer                        int
		jeID, num                     *string
	)
	err = tx.QueryRow(ctx, `
		SELECT branch_id, posting_date::text, status, version, journal_entry_id, number
		FROM landed_cost
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&branchID, &postingDate, &status, &curVer, &jeID, &num)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Landed cost tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci landed cost.", err)
	}
	if err := requireBranchAccess(actor, branchID); err != nil {
		return nil, err
	}
	if status == "cancelled" {
		return nil, shared.Conflict("Landed cost sudah dibatalkan.")
	}
	if version > 0 && version != curVer {
		return nil, shared.Conflict("Versi dokumen sudah berubah.")
	}

	var reversalJEID *string
	if status == "posted" {
		if _, err := requireOpenPeriodTx(ctx, tx, postingDate); err != nil {
			return nil, err
		}

		// Reverse stock ledger value adjustments
		slRows, err := tx.Query(ctx, `
			SELECT id, item_id, warehouse_id, source_line_id, value_delta::text
			FROM stock_ledger
			WHERE source_type = 'landed_cost' AND source_id = $1 AND reverses_id IS NULL
			ORDER BY item_id ASC, warehouse_id ASC, seq ASC
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca stock ledger landed cost.", err)
		}
		type slOrig struct {
			id           string
			itemID       string
			warehouseID  string
			sourceLineID string
			valueDelta   decimal.Decimal
		}
		origs := []slOrig{}
		for slRows.Next() {
			var o slOrig
			var vdStr string
			if err := slRows.Scan(&o.id, &o.itemID, &o.warehouseID, &o.sourceLineID, &vdStr); err != nil {
				slRows.Close()
				return nil, shared.Internal("Gagal memindai stock ledger landed cost.", err)
			}
			o.valueDelta, _ = decimal.NewFromString(vdStr)
			origs = append(origs, o)
		}
		slRows.Close()
		if err := slRows.Err(); err != nil {
			return nil, err
		}

		nowUTC := time.Now().UTC()
		for _, o := range origs {
			revVal := o.valueDelta.Neg()
			if _, err := tx.Exec(ctx, `
				SELECT qty FROM stock_balance WHERE item_id = $1 AND warehouse_id = $2 FOR UPDATE
			`, o.itemID, o.warehouseID); err != nil {
				return nil, shared.Internal("Gagal mengunci saldo stok untuk pembalikan.", err)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE stock_balance
				SET value = value + $3::numeric, updated_at = now()
				WHERE item_id = $1 AND warehouse_id = $2
			`, o.itemID, o.warehouseID, shared.FormatMoney(revVal)); err != nil {
				return nil, shared.Internal("Gagal membalik nilai saldo stok.", err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_ledger (
					id, item_id, warehouse_id, branch_id, posting_at, posting_date,
					source_type, source_id, source_line_id,
					qty_delta, unit_cost, value_delta, reverses_id, created_by
				) VALUES (
					$1, $2, $3, $4, $5, $6::date,
					'landed_cost', $7, $8,
					0.000000, 0.000000, $9::numeric, $10, $11
				)
			`, shared.NewID("sl"), o.itemID, o.warehouseID, branchID, nowUTC, postingDate,
				id, o.sourceLineID, shared.FormatMoney(revVal), o.id, actor.ID); err != nil {
				return nil, shared.Internal("Gagal mencatat pembalikan stock ledger.", err)
			}
		}

		// BR-16: pembalikan ditolak bila nilai stok jadi negatif atau tersisa tanpa qty (barang sudah keluar).
		for _, o := range origs {
			var bad bool
			if err := tx.QueryRow(ctx, `SELECT value < 0 OR (qty = 0 AND value <> 0) FROM stock_balance WHERE item_id = $1 AND warehouse_id = $2`,
				o.itemID, o.warehouseID).Scan(&bad); err != nil {
				return nil, shared.Internal("Gagal memeriksa nilai stok setelah pembalikan.", err)
			}
			if bad {
				return nil, shared.Conflict("Landed cost tidak dapat dibatalkan: barangnya sudah keluar sehingga nilai stok akan negatif. Koreksi dengan penyesuaian nilai.")
			}
		}

		// Reverse journal entry
		if jeID != nil && *jeID != "" {
			jlRows, err := tx.Query(ctx, `
				SELECT account_id, branch_id, debit::text, credit::text, COALESCE(memo, '')
				FROM journal_line
				WHERE entry_id = $1
				ORDER BY line_no ASC
			`, *jeID)
			if err != nil {
				return nil, shared.Internal("Gagal membaca baris jurnal landed cost.", err)
			}
			revLines := []accounting.JournalLineInput{}
			for jlRows.Next() {
				var acctID, bID, dStr, cStr, memo string
				if err := jlRows.Scan(&acctID, &bID, &dStr, &cStr, &memo); err != nil {
					jlRows.Close()
					return nil, shared.Internal("Gagal memindai baris jurnal landed cost.", err)
				}
				d, _ := decimal.NewFromString(dStr)
				c, _ := decimal.NewFromString(cStr)
				revLines = append(revLines, accounting.JournalLineInput{
					AccountID: acctID,
					BranchID:  bID,
					Debit:     c,
					Credit:    d,
					Memo:      "Pembalikan: " + memo,
				})
			}
			jlRows.Close()
			if err := jlRows.Err(); err != nil {
				return nil, err
			}

			rID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
				DocType:       "JE",
				DefaultPrefix: "JE",
				BranchID:      branchID,
				PostingDate:   postingDate,
				SourceType:    "landed_cost",
				SourceID:      id,
				Purpose:       "reverse",
				ReversesID:    *jeID,
				Memo:          "Pembalikan Landed Cost " + derefStr(num) + ": " + reason,
				Lines:         revLines,
			}, meta)
			if err != nil {
				return nil, err
			}
			reversalJEID = &rID
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE landed_cost
		SET status = 'cancelled', cancel_reason = $2, reversal_journal_id = $3,
		    cancelled_by = $4, cancelled_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, reason, reversalJEID, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan landed cost.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "landed_cost_cancel", "landed_cost", &id, &branchID,
		map[string]any{"status": status},
		map[string]any{"status": "cancelled", "reason": reason, "reversalJournalId": reversalJEID},
		"Batalkan landed cost", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan landed cost.", err)
	}

	out, err := s.GetLandedCost(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(idempotencyKey) != "" {
		if b, mErr := json.Marshal(out); mErr == nil {
			tx2, bErr := s.pool.Begin(ctx)
			if bErr == nil {
				_ = completeIdempotencyTx(ctx, tx2, idempotencyKey, 200, b)
				_ = tx2.Commit(ctx)
			}
		}
	}
	return out, nil
}
