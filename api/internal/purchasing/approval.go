package purchasing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
	"sirkula/api/internal/workflow/delegation"
)

var validApprovalDocTypes = map[string]bool{
	"purchase_request": true, "purchase_order": true, "goods_receipt": true, "vendor_bill": true,
	"vendor_bill_match": true, "purchase_return": true, "debit_note": true, "payment": true,
	"cash_transfer": true, "cash_transaction": true, "transfer_request": true, "party_bank_account": true,
	"quotation": true, "sales_order": true, "sales_invoice": true, "customer_receipt": true, "stock_disposal": true,
}

type ApprovalRule struct {
	ID        string  `json:"id"`
	DocType   string  `json:"docType"`
	BranchID  *string `json:"branchId"`
	MinAmount string  `json:"minAmount"`
	RoleID    string  `json:"roleId"`
	RoleName  string  `json:"roleName,omitempty"`
	Active    bool    `json:"active"`
}

type ApprovalRuleInput struct {
	DocType   string `json:"docType"`
	BranchID  string `json:"branchId"`
	MinAmount string `json:"minAmount"`
	RoleID    string `json:"roleId"`
	Active    *bool  `json:"active"`
}

func (s *Service) ListApprovalRules(ctx context.Context, actor *auth.Actor, docType string) ([]ApprovalRule, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.doc_type, r.branch_id, r.min_amount::text, r.role_id, COALESCE(ro.name, r.role_id), r.active
		FROM approval_rule r LEFT JOIN role ro ON ro.id = r.role_id
		WHERE ($1 = '' OR r.doc_type = $1)
		ORDER BY r.doc_type, r.min_amount, r.id
	`, strings.TrimSpace(docType))
	if err != nil {
		return nil, shared.Internal("Gagal membaca aturan persetujuan.", err)
	}
	defer rows.Close()
	out := []ApprovalRule{}
	for rows.Next() {
		var r ApprovalRule
		if err := rows.Scan(&r.ID, &r.DocType, &r.BranchID, &r.MinAmount, &r.RoleID, &r.RoleName, &r.Active); err != nil {
			return nil, shared.Internal("Gagal memindai aturan persetujuan.", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) CreateApprovalRule(ctx context.Context, actor *auth.Actor, in ApprovalRuleInput, meta system.AuditMeta) (*ApprovalRule, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	docType := strings.TrimSpace(in.DocType)
	if !validApprovalDocTypes[docType] {
		return nil, shared.BadRequest("Jenis dokumen persetujuan tidak dikenal.")
	}
	amt, err := shared.ParseMoney(defaultMoney(in.MinAmount))
	if err != nil || amt.IsNegative() {
		return nil, shared.BadRequest("Nilai ambang persetujuan tidak valid.")
	}
	roleID := strings.TrimSpace(in.RoleID)
	if roleID == "" {
		return nil, shared.BadRequest("Peran penyetuju wajib dipilih.")
	}
	branchID := strings.TrimSpace(in.BranchID)
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM role WHERE id = $1)`, roleID).Scan(&exists); err != nil {
		return nil, shared.Internal("Gagal memeriksa peran.", err)
	}
	if !exists {
		return nil, shared.BadRequest("Peran penyetuju tidak ditemukan.")
	}
	if branchID != "" {
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM branch WHERE id = $1)`, branchID).Scan(&exists); err != nil {
			return nil, shared.Internal("Gagal memeriksa cabang.", err)
		}
		if !exists {
			return nil, shared.BadRequest("Cabang tidak ditemukan.")
		}
	}
	id := shared.NewID("arule")
	if _, err := tx.Exec(ctx, `
		INSERT INTO approval_rule (id, doc_type, branch_id, min_amount, role_id, active, created_by)
		VALUES ($1, $2, $3, $4::numeric, $5, $6, $7)
	`, id, docType, strPtr(branchID), shared.FormatMoney(amt), roleID, active, actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan aturan persetujuan.", err)
	}
	out, err := scanApprovalRule(tx.QueryRow(ctx, `
		SELECT r.id, r.doc_type, r.branch_id, r.min_amount::text, r.role_id, COALESCE(ro.name, r.role_id), r.active
		FROM approval_rule r LEFT JOIN role ro ON ro.id = r.role_id WHERE r.id = $1
	`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca aturan persetujuan.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "approval_rule_create", "approval_rule", out.ID, branchID, nil, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit aturan persetujuan.", err)
	}
	return out, nil
}

func (s *Service) UpdateApprovalRule(ctx context.Context, actor *auth.Actor, id string, in ApprovalRuleInput, meta system.AuditMeta) (*ApprovalRule, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	before, err := scanApprovalRule(tx.QueryRow(ctx, `
		SELECT r.id, r.doc_type, r.branch_id, r.min_amount::text, r.role_id, COALESCE(ro.name, r.role_id), r.active
		FROM approval_rule r LEFT JOIN role ro ON ro.id = r.role_id WHERE r.id = $1 FOR UPDATE OF r
	`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Aturan persetujuan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci aturan persetujuan.", err)
	}
	docType := strings.TrimSpace(in.DocType)
	if docType == "" {
		docType = before.DocType
	}
	if !validApprovalDocTypes[docType] {
		return nil, shared.BadRequest("Jenis dokumen persetujuan tidak dikenal.")
	}
	amt, _ := decimal.NewFromString(before.MinAmount)
	if strings.TrimSpace(in.MinAmount) != "" {
		amt, err = shared.ParseMoney(in.MinAmount)
		if err != nil || amt.IsNegative() {
			return nil, shared.BadRequest("Nilai ambang persetujuan tidak valid.")
		}
	}
	roleID := strings.TrimSpace(in.RoleID)
	if roleID == "" {
		roleID = before.RoleID
	}
	branchID := deref(before.BranchID)
	if in.BranchID != "" {
		branchID = strings.TrimSpace(in.BranchID)
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM role WHERE id = $1)`, roleID).Scan(&exists); err != nil || !exists {
		return nil, shared.BadRequest("Peran penyetuju tidak ditemukan.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE approval_rule SET doc_type = $2, branch_id = $3, min_amount = $4::numeric, role_id = $5, active = $6, updated_at = now() WHERE id = $1
	`, id, docType, strPtr(branchID), shared.FormatMoney(amt), roleID, active); err != nil {
		return nil, shared.Internal("Gagal memperbarui aturan persetujuan.", err)
	}
	after, err := scanApprovalRule(tx.QueryRow(ctx, `
		SELECT r.id, r.doc_type, r.branch_id, r.min_amount::text, r.role_id, COALESCE(ro.name, r.role_id), r.active
		FROM approval_rule r LEFT JOIN role ro ON ro.id = r.role_id WHERE r.id = $1
	`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca aturan persetujuan.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "approval_rule_update", "approval_rule", after.ID, branchID, before, after, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit aturan persetujuan.", err)
	}
	return after, nil
}

func scanApprovalRule(row pgx.Row) (*ApprovalRule, error) {
	var r ApprovalRule
	err := row.Scan(&r.ID, &r.DocType, &r.BranchID, &r.MinAmount, &r.RoleID, &r.RoleName, &r.Active)
	return &r, err
}

func defaultMoney(s string) string {
	if strings.TrimSpace(s) == "" {
		return "0.00"
	}
	return s
}

type ApprovalFilter struct {
	Status   string
	DocType  string
	BranchID string
	Limit    int
	Offset   int
}

type ApprovalView struct {
	approvalInfo
	CanDecide     bool   `json:"canDecide"`
	RequesterName string `json:"requesterName,omitempty"`
	BranchCode    string `json:"branchCode,omitempty"`
	PartyName     string `json:"partyName,omitempty"`
	DocDate       string `json:"docDate,omitempty"`
	DocStatus     string `json:"docStatus,omitempty"`
	Notes         string `json:"notes,omitempty"`
}

func isPurchaseApproval(docType string) bool {
	return docType == "purchase_order" || docType == "purchase_request"
}

func (a *approvalInfo) redactPurchaseAmount(actor *auth.Actor) {
	if isPurchaseApproval(a.DocType) && actor.ShouldHideCost("purchase_orders:view") {
		a.Amount = ""
	}
}

func (s *Service) ListApprovals(ctx context.Context, actor *auth.Actor, f ApprovalFilter) ([]ApprovalView, int, error) {
	if err := auth.AuthorizeAny(actor, []string{
		"purchase_orders:view", "invoices_payments:view", "contacts:view", "admin_settings:view",
		"inventory:view", "accounting:view", "documents:view", "financial_reports:view",
	}, ""); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	status := strings.TrimSpace(f.Status)
	if status == "" {
		status = "menunggu"
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+approvalCols+`, COALESCE(u.name, ''), COALESCE(b.code, ''), count(*) OVER()
		FROM approval_request r
		LEFT JOIN role ro ON ro.id = r.required_role_id
		LEFT JOIN app_user u ON u.id = r.requested_by
		LEFT JOIN branch b ON b.id = r.branch_id
		WHERE ($1 = 'semua' OR r.status = $1)
		  AND ($2 = '' OR r.doc_type = $2)
		  AND ($3 = '' OR r.branch_id = $3)
		  AND r.branch_id = ANY($6::text[])
		  AND (r.doc_type NOT IN ('purchase_order', 'purchase_request') OR r.branch_id = ANY($7::text[]))
		ORDER BY r.requested_at DESC, r.id DESC
		LIMIT $4 OFFSET $5
	`, status, strings.TrimSpace(f.DocType), strings.TrimSpace(f.BranchID), limit, offset, actor.BranchIDs, actor.AllowedBranchIDs("purchase_orders:view"))
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca antrean persetujuan.", err)
	}
	defer rows.Close()
	out := []ApprovalView{}
	total := 0
	for rows.Next() {
		var a approvalInfo
		var reqName, brCode string
		var c int
		if err := rows.Scan(&a.ID, &a.DocType, &a.DocID, &a.DocNumber, &a.BranchID, &a.Amount, &a.RequiredRoleID,
			&a.RequiredRole, &a.OnApprove, &a.Status, &a.RequestedBy, &a.Reason, &a.DecidedBy, &a.DecidedAt, &a.RequestedAt,
			&reqName, &brCode, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai antrean persetujuan.", err)
		}
		total = c
		out = append(out, ApprovalView{
			approvalInfo:  a,
			CanDecide:     a.Status == "menunggu" && actorHasRole(actor, a.RequiredRoleID) && a.RequestedBy != actor.ID,
			RequesterName: reqName,
			BranchCode:    brCode,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, 0, shared.Internal("Gagal membaca antrean persetujuan.", err)
	}
	rows.Close()
	for i := range out {
		s.markDecidable(ctx, actor, &out[i])
		if err := s.enrichApprovalDocInfo(ctx, &out[i]); err != nil {
			return nil, 0, err
		}
		out[i].redactPurchaseAmount(actor)
	}
	return out, total, nil
}

func (s *Service) GetApproval(ctx context.Context, actor *auth.Actor, id string) (*ApprovalView, error) {
	if err := auth.AuthorizeAny(actor, []string{
		"purchase_orders:view", "invoices_payments:view", "contacts:view", "admin_settings:view",
		"inventory:view", "accounting:view", "documents:view", "financial_reports:view",
	}, ""); err != nil {
		return nil, err
	}
	a, err := scanApproval(s.pool.QueryRow(ctx, `SELECT `+approvalCols+` FROM approval_request r LEFT JOIN role ro ON ro.id = r.required_role_id WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Permintaan persetujuan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca permintaan persetujuan.", err)
	}
	if !actor.HasBranch(a.BranchID) || (isPurchaseApproval(a.DocType) && !actor.HasBranchFor("purchase_orders:view", a.BranchID)) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	view := &ApprovalView{approvalInfo: *a, CanDecide: a.Status == "menunggu" && actorHasRole(actor, a.RequiredRoleID) && a.RequestedBy != actor.ID}
	s.markDecidable(ctx, actor, view)
	if err := s.enrichApprovalDocInfo(ctx, view); err != nil {
		return nil, err
	}
	view.redactPurchaseAmount(actor)
	return view, nil
}

// enrichApprovalDocInfo attaches partyName, docDate, docStatus, and short notes from the source document (B-02/A-18).
// Query errors (other than ErrNoRows) are returned instead of swallowed.
func (s *Service) enrichApprovalDocInfo(ctx context.Context, v *ApprovalView) error {
	var q string
	switch v.DocType {
	case "purchase_order":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM purchase_order d LEFT JOIN party p ON p.id = d.vendor_id WHERE d.id = $1`
	case "purchase_request":
		q = `SELECT '', COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM purchase_request d WHERE d.id = $1`
	case "goods_receipt":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM goods_receipt d LEFT JOIN party p ON p.id = d.vendor_id WHERE d.id = $1`
	case "vendor_bill":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM vendor_bill d LEFT JOIN party p ON p.id = d.vendor_id WHERE d.id = $1`
	case "purchase_return":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(NULLIF(d.reason,''), d.notes, '') FROM purchase_return d LEFT JOIN party p ON p.id = d.vendor_id WHERE d.id = $1`
	case "debit_note":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(NULLIF(d.reason,''), d.notes, '') FROM debit_note d LEFT JOIN party p ON p.id = d.vendor_id WHERE d.id = $1`
	case "payment":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM payment d LEFT JOIN party p ON p.id = d.vendor_id WHERE d.id = $1`
	case "cash_transfer":
		q = `SELECT '', COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.description,'') FROM cash_transfer d WHERE d.id = $1`
	case "cash_transaction":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.description,'') FROM cash_transaction d LEFT JOIN party p ON p.id = d.party_id WHERE d.id = $1`
	case "transfer_request":
		q = `SELECT '', COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM transfer_request d WHERE d.id = $1`
	case "quotation":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM quotation d LEFT JOIN party p ON p.id = d.customer_id WHERE d.id = $1`
	case "sales_order":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM sales_order d LEFT JOIN party p ON p.id = d.customer_id WHERE d.id = $1`
	case "sales_invoice":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM sales_invoice d LEFT JOIN party p ON p.id = d.customer_id WHERE d.id = $1`
	case "customer_receipt":
		q = `SELECT COALESCE(p.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM customer_receipt d LEFT JOIN party p ON p.id = d.customer_id WHERE d.id = $1`
	case "stock_disposal":
		q = `SELECT '', COALESCE(d.posting_date::text,''), COALESCE(d.status,''), COALESCE(NULLIF(d.reason,''), d.notes, '') FROM stock_disposal d WHERE d.id = $1`
	case "stock_adjustment":
		q = `SELECT '', COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(NULLIF(d.reason,''), d.notes, '') FROM stock_adjustment d WHERE d.id = $1`
	case "stock_transfer":
		q = `SELECT '', COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM stock_transfer d WHERE d.id = $1`
	case "expense_claim":
		q = `SELECT COALESCE(u.name,''), COALESCE(d.doc_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM expense_claim d LEFT JOIN app_user u ON u.id = d.claimant_id WHERE d.id = $1`
	case "payment_batch":
		q = `SELECT '', COALESCE(d.payment_date::text,''), COALESCE(d.status,''), COALESCE(d.notes,'') FROM payment_batch d WHERE d.id = $1`
	default:
		return nil
	}
	var partyName, docDate, docStatus, notes string
	err := s.pool.QueryRow(ctx, q, v.DocID).Scan(&partyName, &docDate, &docStatus, &notes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return shared.Internal("Gagal membaca informasi dokumen persetujuan ("+v.DocType+").", err)
	}
	v.PartyName = partyName
	v.DocDate = docDate
	v.DocStatus = docStatus
	v.Notes = notes
	return nil
}

// markDecidable melengkapi CanDecide: delegasi (APR-05) menambah, pembuat dokumen selalu dikecualikan.
func (s *Service) markDecidable(ctx context.Context, actor *auth.Actor, v *ApprovalView) {
	if v.Status != "menunggu" || v.RequestedBy == actor.ID {
		return
	}
	approver := actor
	if !v.CanDecide {
		grant, err := delegation.Find(ctx, s.pool, actor.ID, v.RequiredRoleID, v.BranchID, v.RequestedBy)
		if err != nil || grant == nil {
			return
		}
		own, err := isDocCreator(ctx, s.pool, v.DocType, v.DocID, grant.DelegatorID)
		if err != nil || own {
			return
		}
		if isPurchaseApproval(v.DocType) {
			approver, err = auth.NewService(s.pool, 0).LoadActorByID(ctx, grant.DelegatorID)
			if err != nil {
				return
			}
		}
	}
	own, err := isDocCreator(ctx, s.pool, v.DocType, v.DocID, actor.ID)
	v.CanDecide = err == nil && !own
	if v.CanDecide && isPurchaseApproval(v.DocType) {
		v.CanDecide = authorizePurchaseApproval(ctx, s.pool, &v.approvalInfo, actor, approver, true) == nil
	}
}

func purchaseOrderApprovalAmount(ctx context.Context, q delegation.Querier, id, branch string) (decimal.Decimal, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT round(grand_total * exchange_rate, 2)::text FROM purchase_order WHERE id = $1 AND branch_id = $2`, id, branch).Scan(&raw)
	if err == nil {
		var amount decimal.Decimal
		amount, err = decimal.NewFromString(raw)
		if err == nil {
			return amount, nil
		}
	}
	return decimal.Zero, shared.Internal("Gagal membaca nominal pesanan pembelian.", err)
}

func authorizePurchaseApproval(ctx context.Context, q delegation.Querier, a *approvalInfo, actor, approver *auth.Actor, approve bool) error {
	const perm = "purchase_orders:approve"
	// The caller has checked the configured approval role. Some existing rules
	// assign a role without a separate approve grant, including finance stages.
	if err := auth.Authorize(approver, "", a.BranchID); err != nil {
		return err
	}
	if approver.HasPermission(perm) {
		if err := auth.Authorize(approver, perm, a.BranchID); err != nil {
			return err
		}
	}
	if approver != actor && actor.HasPermission(perm) {
		if err := auth.Authorize(actor, perm, a.BranchID); err != nil {
			return err
		}
	}

	if !approve || (!approver.HasAmountLimit(perm) && !actor.HasAmountLimit(perm)) {
		return nil
	}
	amount := a.Amount
	if a.DocType == "purchase_order" {
		base, err := purchaseOrderApprovalAmount(ctx, q, a.DocID, a.BranchID)
		if err != nil {
			return err
		}
		amount = base.String()
	}

	ac := auth.AuthContext{BranchID: a.BranchID, Amount: amount}
	if approver.HasPermission(perm) {
		if err := auth.AuthorizeWithContext(approver, perm, ac); err != nil {
			return err
		}
	}
	if approver != actor && actor.HasPermission(perm) {
		return auth.AuthorizeWithContext(actor, perm, ac)
	}
	return nil
}

func (s *Service) DecideApproval(ctx context.Context, actor *auth.Actor, id, decision, reason string, meta system.AuditMeta) (*ApprovalView, error) {
	if err := auth.AuthorizeAny(actor, []string{
		"purchase_orders:view", "invoices_payments:view", "contacts:view", "admin_settings:view",
		"inventory:view", "accounting:view", "documents:view", "sales_orders:view", "delivery_notes:view",
	}, ""); err != nil {
		return nil, err
	}
	decision = strings.TrimSpace(decision)
	if decision != "setujui" && decision != "tolak" && decision != "kembalikan" {
		return nil, shared.BadRequest("Keputusan persetujuan tidak dikenal.")
	}
	reason = strings.TrimSpace(reason)
	if (decision == "tolak" || decision == "kembalikan") && reason == "" {
		return nil, shared.BadRequest("Alasan wajib diisi untuk menolak atau mengembalikan dokumen.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Submission, revision, and cancellation lock the document before its approval.
	var docType, docID string
	err = tx.QueryRow(ctx, `SELECT doc_type, doc_id FROM approval_request WHERE id = $1`, id).Scan(&docType, &docID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Permintaan persetujuan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca dokumen persetujuan.", err)
	}
	if isPurchaseApproval(docType) {
		table := docTableByType[docType]
		if _, err = tx.Exec(ctx, `SELECT id FROM `+table+` WHERE id = $1 FOR UPDATE`, docID); err != nil {
			return nil, shared.Internal("Gagal mengunci dokumen persetujuan.", err)
		}
	}

	a, err := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM approval_request r LEFT JOIN role ro ON ro.id = r.required_role_id WHERE r.id = $1 FOR UPDATE OF r`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Permintaan persetujuan tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci permintaan persetujuan.", err)
	}
	if !actor.HasBranch(a.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if a.Status != "menunggu" {
		return nil, shared.Conflict("Permintaan persetujuan sudah diputuskan.")
	}
	if a.RequestedBy == actor.ID {
		return nil, shared.Forbidden("Pembuat dokumen tidak boleh menyetujui atau memutuskan dokumennya sendiri.")
	}
	if own, err := isDocCreator(ctx, tx, a.DocType, a.DocID, actor.ID); err != nil {
		return nil, err
	} else if own {
		return nil, shared.Forbidden("Pembuat dokumen tidak boleh menyetujui atau memutuskan dokumennya sendiri.")
	}
	// APR-05: tanpa peran sendiri, boleh memakai delegasi aktif (bukan dari pembuat).
	var grant *delegation.Grant
	if !actorHasRole(actor, a.RequiredRoleID) {
		if grant, err = delegation.Find(ctx, tx, actor.ID, a.RequiredRoleID, a.BranchID, a.RequestedBy); err != nil {
			return nil, shared.Internal("Gagal memeriksa delegasi persetujuan.", err)
		}
		if grant == nil {
			return nil, shared.Forbidden("Hanya peran " + a.RequiredRole + " yang dapat memutuskan permintaan ini.")
		}
		// Wewenang pinjaman dari pembuat dokumen sama saja dengan menyetujui sendiri.
		if own, err := isDocCreator(ctx, tx, a.DocType, a.DocID, grant.DelegatorID); err != nil {
			return nil, err
		} else if own {
			return nil, shared.Forbidden("Delegasi dari pembuat dokumen tidak dapat dipakai.")
		}
	}

	if isPurchaseApproval(a.DocType) {
		approver := actor
		if grant != nil {
			approver, err = auth.LoadActorByIDTx(ctx, tx, grant.DelegatorID)
			if err != nil {
				return nil, err
			}
		}
		if err := authorizePurchaseApproval(ctx, tx, a, actor, approver, decision == "setujui"); err != nil {
			return nil, err
		}
	}

	newStatus := map[string]string{"setujui": "disetujui", "tolak": "ditolak", "kembalikan": "dikembalikan"}[decision]
	// Persetujuan bertingkat: tiap keputusan hanya menyelesaikan tahap yang sedang aktif.
	var level int
	var hasSteps bool
	if err := tx.QueryRow(ctx, `SELECT r.current_level, EXISTS (SELECT 1 FROM approval_step s WHERE s.request_id = r.id) FROM approval_request r WHERE r.id = $1`, id).Scan(&level, &hasSteps); err != nil {
		return nil, shared.Internal("Gagal membaca tahap persetujuan.", err)
	}
	if hasSteps {
		if grant != nil {
			// APR-05: penerima delegasi tidak boleh memutuskan dua tahap pada permintaan yang sama.
			var decided bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM approval_step WHERE request_id = $1 AND decided_by = $2)`, id, actor.ID).Scan(&decided); err != nil {
				return nil, shared.Internal("Gagal memeriksa tahap persetujuan.", err)
			}
			if decided {
				return nil, shared.Forbidden("Anda sudah memutuskan tahap sebelumnya pada permintaan ini.")
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE approval_step SET status = $3, decided_by = $4, decided_at = now(), reason = $5 WHERE request_id = $1 AND level = $2 AND status = 'menunggu'`, id, level, newStatus, actor.ID, strPtr(reason))
		if err != nil {
			return nil, shared.Internal("Gagal memperbarui tahap persetujuan.", err)
		}
		if tag.RowsAffected() == 0 {
			return nil, shared.Conflict("Tahap persetujuan ini sudah diputuskan.")
		}
		if decision == "setujui" {
			var nextLevel int
			var nextRole string
			var nextRule *string
			err := tx.QueryRow(ctx, `SELECT level, role_id, rule_id FROM approval_step WHERE request_id = $1 AND level > $2 AND status = 'menunggu' ORDER BY level LIMIT 1`, id, level).Scan(&nextLevel, &nextRole, &nextRule)
			if err == nil {
				if _, err := tx.Exec(ctx, `UPDATE approval_request SET current_level = $2, required_role_id = $3, rule_id = $4, version = version + 1, updated_at = now() WHERE id = $1`, id, nextLevel, nextRole, nextRule); err != nil {
					return nil, shared.Internal("Gagal memajukan level persetujuan.", err)
				}
				after, err := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM approval_request r LEFT JOIN role ro ON ro.id = r.required_role_id WHERE r.id = $1`, id))
				if err != nil {
					return nil, shared.Internal("Gagal membaca permintaan persetujuan.", err)
				}
				if err := writeDocAuditTx(ctx, tx, actor, "approval_request_setujui_tahap", "approval_request", id, a.BranchID, a, after, reason, meta); err != nil {
					return nil, err
				}
				if grant != nil {
					if err := writeDocAuditTx(ctx, tx, actor, "approval_delegated", "approval_request", id, a.BranchID, nil, map[string]any{"delegationId": grant.DelegationID, "delegatorId": grant.DelegatorID, "level": level}, reason, meta); err != nil {
						return nil, err
					}
				}
				if err := tx.Commit(ctx); err != nil {
					return nil, shared.Internal("Gagal commit keputusan persetujuan.", err)
				}
				after.redactPurchaseAmount(actor)
				return &ApprovalView{approvalInfo: *after}, nil
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.Internal("Gagal mencari tahap berikutnya.", err)
			}
		}
	}
	var payload []byte
	if err := tx.QueryRow(ctx, `SELECT payload FROM approval_request WHERE id = $1`, id).Scan(&payload); err != nil {
		return nil, shared.Internal("Gagal membaca payload persetujuan.", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE approval_request SET status = $2, decided_by = $3, decided_at = now(), reason = $4, updated_at = now(), version = version + 1
		WHERE id = $1
	`, id, newStatus, actor.ID, strPtr(reason)); err != nil {
		return nil, shared.Internal("Gagal memperbarui permintaan persetujuan.", err)
	}

	docStatus := "draft"
	if decision == "setujui" {
		docStatus = a.OnApprove
	} else if a.DocType == "purchase_order" && a.OnApprove == "posted" {
		// PO-10: rejecting/returning a revision of a posted PO restores pre-revision lines/totals and keeps it posted.
		docStatus = "posted"
		if err := restorePORevisionSnapshotTx(ctx, tx, a.DocID, payload); err != nil {
			return nil, err
		}
	}
	if a.DocType == "party_bank_account" {
		if decision == "setujui" {
			if err := applyBankAccountPayloadTx(ctx, tx, actor, a.DocID, payload); err != nil {
				return nil, err
			}
		}
	} else {
		table, ok := docTableByType[a.DocType]
		if !ok {
			return nil, shared.Internal("Jenis dokumen persetujuan tidak didukung.", nil)
		}
		q := `UPDATE ` + table + ` SET status = $2, version = version + 1, updated_at = now()`
		args := []any{a.DocID, docStatus}
		if decision == "setujui" && !docsWithoutApprover[a.DocType] {
			q += `, approved_by = $3, approved_at = now()`
			args = append(args, actor.ID)
		}
		q += ` WHERE id = $1 AND status = 'pending_approval'`
		tag, err := tx.Exec(ctx, q, args...)
		if err != nil {
			return nil, shared.Internal("Gagal memperbarui status dokumen.", err)
		}
		if tag.RowsAffected() != 1 {
			return nil, shared.Conflict("Dokumen tidak sedang menunggu persetujuan.")
		}
		if err := writeDocAuditTx(ctx, tx, actor, "approval_"+decision, a.DocType, a.DocID, a.BranchID, map[string]any{"status": "pending_approval"}, map[string]any{"status": docStatus}, reason, meta); err != nil {
			return nil, err
		}
	}
	after, _ := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM approval_request r LEFT JOIN role ro ON ro.id = r.required_role_id WHERE r.id = $1`, id))
	if err := writeDocAuditTx(ctx, tx, actor, "approval_request_"+decision, "approval_request", id, a.BranchID, a, after, reason, meta); err != nil {
		return nil, err
	}
	if grant != nil {
		if err := writeDocAuditTx(ctx, tx, actor, "approval_delegated", "approval_request", id, a.BranchID, nil, map[string]any{"delegationId": grant.DelegationID, "delegatorId": grant.DelegatorID, "decision": decision}, reason, meta); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit keputusan persetujuan.", err)
	}
	after.redactPurchaseAmount(actor)
	return &ApprovalView{approvalInfo: *after}, nil
}

// --- Sensitive master: party bank accounts (MD-16, APR-08) ---

type PartyBankAccount struct {
	ID            string    `json:"id"`
	PartyID       string    `json:"partyId"`
	BankName      string    `json:"bankName"`
	BankCode      *string   `json:"bankCode"`
	AccountNumber string    `json:"accountNumber"`
	AccountHolder string    `json:"accountHolder"`
	BranchName    *string   `json:"branchName"`
	IsDefault     bool      `json:"isDefault"`
	Active        bool      `json:"active"`
	Version       int       `json:"version"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type PartyBankAccountInput struct {
	BankName      string `json:"bankName"`
	BankCode      string `json:"bankCode"`
	AccountNumber string `json:"accountNumber"`
	AccountHolder string `json:"accountHolder"`
	BranchName    string `json:"branchName"`
	IsDefault     bool   `json:"isDefault"`
	Version       int    `json:"version"`
}

const bankAccountCols = `id, party_id, bank_name, bank_code, account_number, account_holder, branch_name, is_default, active, version, created_at, updated_at`

func scanBankAccount(row pgx.Row) (*PartyBankAccount, error) {
	var b PartyBankAccount
	err := row.Scan(&b.ID, &b.PartyID, &b.BankName, &b.BankCode, &b.AccountNumber, &b.AccountHolder, &b.BranchName, &b.IsDefault, &b.Active, &b.Version, &b.CreatedAt, &b.UpdatedAt)
	return &b, err
}

func (s *Service) ListPartyBankAccounts(ctx context.Context, actor *auth.Actor, partyID string) ([]PartyBankAccount, error) {
	if err := s.authorizeParty(ctx, actor, partyID); err != nil {
		return nil, err
	}
	// Nomor rekening penuh hanya untuk yang mengurus pembayaran.
	fullNumber := actor.HasAnyPermission("invoices_payments:create", "invoices_payments:post", "invoices_payments:approve")
	rows, err := s.pool.Query(ctx, `SELECT `+bankAccountCols+` FROM party_bank_account WHERE party_id = $1 AND active = true ORDER BY is_default DESC, bank_name, id`, partyID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca rekening bank kontak.", err)
	}
	defer rows.Close()
	out := []PartyBankAccount{}
	for rows.Next() {
		b, err := scanBankAccount(rows)
		if err != nil {
			return nil, shared.Internal("Gagal memindai rekening bank.", err)
		}
		if !fullNumber {
			b.AccountNumber = maskAccountNumber(b.AccountNumber)
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

func (s *Service) RequestPartyBankAccountChange(ctx context.Context, actor *auth.Actor, partyID, bankAccountID string, in PartyBankAccountInput, meta system.AuditMeta) (*approvalInfo, error) {
	if err := auth.Authorize(actor, "contacts:create", ""); err != nil {
		return nil, err
	}
	in.BankName = strings.TrimSpace(in.BankName)
	in.AccountNumber = strings.TrimSpace(in.AccountNumber)
	in.AccountHolder = strings.TrimSpace(in.AccountHolder)
	if in.BankName == "" || in.AccountNumber == "" || in.AccountHolder == "" {
		return nil, shared.BadRequest("Nama bank, nomor rekening, dan pemilik rekening wajib diisi.")
	}
	if strings.ContainsAny(in.AccountNumber, "•*") {
		return nil, shared.BadRequest("Nomor rekening masih tersamar; isi nomor lengkap.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var partyBranch *string
	err = tx.QueryRow(ctx, `SELECT branch_id FROM party WHERE id = $1`, partyID).Scan(&partyBranch)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Kontak tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca kontak.", err)
	}
	branchID := deref(partyBranch)
	if branchID == "" {
		if len(actor.BranchIDs) > 0 {
			branchID = actor.BranchIDs[0]
		}
	}
	if branchID == "" {
		return nil, shared.BadRequest("Cabang kontak belum diatur.")
	}
	if !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang kontak ini.")
	}
	payload := map[string]any{
		"action": "create", "partyId": partyID, "bankName": in.BankName, "bankCode": strings.TrimSpace(in.BankCode),
		"accountNumber": in.AccountNumber, "accountHolder": in.AccountHolder, "branchName": strings.TrimSpace(in.BranchName),
		"isDefault": in.IsDefault,
	}
	if bankAccountID != "" {
		var prevVersion int
		err := tx.QueryRow(ctx, `SELECT version FROM party_bank_account WHERE id = $1 AND party_id = $2 AND active = true`, bankAccountID, partyID).Scan(&prevVersion)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Rekening bank kontak tidak ditemukan.")
		}
		if err != nil {
			return nil, shared.Internal("Gagal membaca rekening bank.", err)
		}
		if in.Version != prevVersion {
			return nil, shared.Conflict("Konflik versi rekening bank. Muat ulang halaman.")
		}
		payload["action"] = "update"
		payload["bankAccountId"] = bankAccountID
	}
	payloadBytes, _ := json.Marshal(payload)
	rule, err := findApprovalRuleTx(ctx, tx, "party_bank_account", branchID, decimal.Zero)
	if err != nil {
		return nil, err
	}
	if rule == nil {
		return nil, shared.Conflict("Belum ada aturan persetujuan untuk perubahan rekening bank.")
	}
	aprID := shared.NewID("apr")
	docLabel := "Rekening bank " + in.BankName + " " + in.AccountNumber
	if bankAccountID != "" {
		docLabel = bankAccountID
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO approval_request (id, doc_type, doc_id, doc_number, branch_id, amount, rule_id, required_role_id, on_approve_status, status, requested_by, snapshot, payload)
		VALUES ($1, 'party_bank_account', $2, $3, $4, 0, $5, $6, 'approved', 'menunggu', $7, $8::jsonb, $9::jsonb)
	`, aprID, partyID, docLabel, branchID, rule.ID, rule.RoleID, actor.ID,
		mustJSON(map[string]any{"ruleId": rule.ID, "roleId": rule.RoleID}), string(payloadBytes)); err != nil {
		return nil, shared.Internal("Gagal membuat permintaan persetujuan rekening bank.", err)
	}
	out, err := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM approval_request r LEFT JOIN role ro ON ro.id = r.required_role_id WHERE r.id = $1`, aprID))
	if err != nil {
		return nil, shared.Internal("Gagal membaca permintaan persetujuan.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "party_bank_account_request", "party", partyID, branchID, nil, payload, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit permintaan rekening bank.", err)
	}
	return out, nil
}

func applyBankAccountPayloadTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, partyID string, payload []byte) error {
	var p struct {
		Action        string `json:"action"`
		PartyID       string `json:"partyId"`
		BankAccountID string `json:"bankAccountId"`
		BankName      string `json:"bankName"`
		BankCode      string `json:"bankCode"`
		AccountNumber string `json:"accountNumber"`
		AccountHolder string `json:"accountHolder"`
		BranchName    string `json:"branchName"`
		IsDefault     bool   `json:"isDefault"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return shared.Internal("Payload persetujuan rekening bank rusak.", err)
	}
	if p.PartyID != partyID {
		return shared.Internal("Payload persetujuan tidak cocok dengan kontak.", nil)
	}
	if p.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE party_bank_account SET is_default = false, updated_at = now() WHERE party_id = $1 AND is_default = true`, partyID); err != nil {
			return shared.Internal("Gagal memperbarui rekening default.", err)
		}
	}
	switch p.Action {
	case "create":
		id := shared.NewID("pba")
		if _, err := tx.Exec(ctx, `
			INSERT INTO party_bank_account (id, party_id, bank_name, bank_code, account_number, account_holder, branch_name, is_default, active, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, true, $9, $9)
		`, id, partyID, p.BankName, strPtr(p.BankCode), p.AccountNumber, p.AccountHolder, strPtr(p.BranchName), p.IsDefault, actor.ID); err != nil {
			return shared.Internal("Gagal menyimpan rekening bank.", err)
		}
	case "update":
		tag, err := tx.Exec(ctx, `
			UPDATE party_bank_account SET bank_name = $3, bank_code = $4, account_number = $5, account_holder = $6,
				branch_name = $7, is_default = $8, updated_by = $9, updated_at = now(), version = version + 1
			WHERE id = $1 AND party_id = $2 AND active = true
		`, p.BankAccountID, partyID, p.BankName, strPtr(p.BankCode), p.AccountNumber, p.AccountHolder, strPtr(p.BranchName), p.IsDefault, actor.ID)
		if err != nil {
			return shared.Internal("Gagal memperbarui rekening bank.", err)
		}
		if tag.RowsAffected() != 1 {
			return shared.Conflict("Rekening bank sudah berubah atau tidak aktif.")
		}
	case "deactivate":
		if _, err := tx.Exec(ctx, `UPDATE party_bank_account SET active = false, updated_by = $3, updated_at = now(), version = version + 1 WHERE id = $1 AND party_id = $2`, p.BankAccountID, partyID, actor.ID); err != nil {
			return shared.Internal("Gagal menonaktifkan rekening bank.", err)
		}
	default:
		return shared.BadRequest("Aksi persetujuan rekening bank tidak dikenal.")
	}
	return nil
}

func (s *Service) RequestDeactivatePartyBankAccount(ctx context.Context, actor *auth.Actor, partyID, bankAccountID string, meta system.AuditMeta) (*approvalInfo, error) {
	if err := auth.Authorize(actor, "contacts:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var branchID *string
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM party WHERE id = $1`, partyID).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Kontak tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca kontak.", err)
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM party_bank_account WHERE id = $1 AND party_id = $2 AND active = true)`, bankAccountID, partyID).Scan(&exists); err != nil {
		return nil, shared.Internal("Gagal memeriksa rekening bank.", err)
	}
	if !exists {
		return nil, shared.NotFound("Rekening bank kontak tidak ditemukan.")
	}
	br := deref(branchID)
	if br == "" && len(actor.BranchIDs) > 0 {
		br = actor.BranchIDs[0]
	}
	if br == "" || !actor.HasBranch(br) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang kontak ini.")
	}
	rule, err := findApprovalRuleTx(ctx, tx, "party_bank_account", br, decimal.Zero)
	if err != nil {
		return nil, err
	}
	if rule == nil {
		return nil, shared.Conflict("Belum ada aturan persetujuan untuk perubahan rekening bank.")
	}
	payloadBytes, _ := json.Marshal(map[string]any{"action": "deactivate", "partyId": partyID, "bankAccountId": bankAccountID})
	aprID := shared.NewID("apr")
	if _, err := tx.Exec(ctx, `
		INSERT INTO approval_request (id, doc_type, doc_id, doc_number, branch_id, amount, rule_id, required_role_id, on_approve_status, status, requested_by, snapshot, payload)
		VALUES ($1, 'party_bank_account', $2, $3, $4, 0, $5, $6, 'approved', 'menunggu', $7, '{}'::jsonb, $8::jsonb)
	`, aprID, partyID, "Nonaktifkan "+bankAccountID, br, rule.ID, rule.RoleID, actor.ID, string(payloadBytes)); err != nil {
		return nil, shared.Internal("Gagal membuat permintaan penonaktifan rekening.", err)
	}
	out, err := scanApproval(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM approval_request r LEFT JOIN role ro ON ro.id = r.required_role_id WHERE r.id = $1`, aprID))
	if err != nil {
		return nil, shared.Internal("Gagal membaca permintaan persetujuan.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "party_bank_account_deactivate_request", "party", partyID, br, nil, map[string]any{"bankAccountId": bankAccountID}, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit permintaan penonaktifan rekening.", err)
	}
	return out, nil
}

// --- Supplier settings (PUR-16, PUR-18) ---

type SupplierSetting struct {
	PartyID        string  `json:"partyId"`
	RequirePo      bool    `json:"requirePo"`
	RequireReceipt bool    `json:"requireReceipt"`
	MatchTolerance string  `json:"matchTolerance"`
	BlockType      string  `json:"blockType"`
	BlockReason    *string `json:"blockReason"`
	BlockUntil     *string `json:"blockUntil"`
}

type SupplierSettingInput struct {
	RequirePo      *bool  `json:"requirePo"`
	RequireReceipt *bool  `json:"requireReceipt"`
	MatchTolerance string `json:"matchTolerance"`
	BlockType      string `json:"blockType"`
	BlockReason    string `json:"blockReason"`
	BlockUntil     string `json:"blockUntil"`
}

func loadSupplierSettingTx(ctx context.Context, tx pgx.Tx, partyID string) (*SupplierSetting, error) {
	var st SupplierSetting
	var tol string
	err := tx.QueryRow(ctx, `
		SELECT party_id, require_po, require_receipt, match_tolerance::text, block_type, block_reason, block_until::text
		FROM supplier_setting WHERE party_id = $1
	`, partyID).Scan(&st.PartyID, &st.RequirePo, &st.RequireReceipt, &tol, &st.BlockType, &st.BlockReason, &st.BlockUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return &SupplierSetting{PartyID: partyID, RequirePo: true, RequireReceipt: true, MatchTolerance: "0.00", BlockType: "none"}, nil
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca pengaturan pemasok.", err)
	}
	st.MatchTolerance = tol
	return &st, nil
}

// authorizeParty menerapkan izin, cabang, dan batasan milik sendiri (ADM-21) pada data turunan kontak.
func (s *Service) authorizeParty(ctx context.Context, actor *auth.Actor, partyID string) error {
	if err := auth.Authorize(actor, "contacts:view", ""); err != nil {
		return err
	}
	var branchID, ownerID string
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(branch_id, ''), COALESCE(owner_id, '') FROM party WHERE id = $1`, partyID).Scan(&branchID, &ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.NotFound("Kontak tidak ditemukan.")
	}
	if err != nil {
		return shared.Internal("Gagal membaca kontak.", err)
	}
	if platform.IsOwnerScoped(actor) && ownerID != actor.ID {
		return shared.Forbidden("Anda tidak memiliki akses ke kontak ini.")
	}
	return auth.Authorize(actor, "contacts:view", branchID)
}

func maskAccountNumber(n string) string {
	r := []rune(n)
	if len(r) > 4 {
		r = r[len(r)-4:]
	} else {
		r = nil
	}
	return "••••" + string(r)
}

func (s *Service) GetSupplierSetting(ctx context.Context, actor *auth.Actor, partyID string) (*SupplierSetting, error) {
	if err := s.authorizeParty(ctx, actor, partyID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return loadSupplierSettingTx(ctx, tx, partyID)
}

func (s *Service) UpdateSupplierSetting(ctx context.Context, actor *auth.Actor, partyID string, in SupplierSettingInput, meta system.AuditMeta) (*SupplierSetting, error) {
	if err := auth.Authorize(actor, "contacts:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var isSupplier bool
	var partyBranch *string
	err = tx.QueryRow(ctx, `SELECT is_supplier, branch_id FROM party WHERE id = $1 FOR UPDATE`, partyID).Scan(&isSupplier, &partyBranch)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Pemasok tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca pemasok.", err)
	}
	if !isSupplier {
		return nil, shared.BadRequest("Kontak bukan pemasok.")
	}
	if partyBranch != nil && *partyBranch != "" && !actor.HasBranch(*partyBranch) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang pemasok ini.")
	}
	before, err := loadSupplierSettingTx(ctx, tx, partyID)
	if err != nil {
		return nil, err
	}
	next := *before
	if in.RequirePo != nil {
		next.RequirePo = *in.RequirePo
	}
	if in.RequireReceipt != nil {
		next.RequireReceipt = *in.RequireReceipt
	}
	if strings.TrimSpace(in.MatchTolerance) != "" {
		tol, err := shared.ParseMoney(in.MatchTolerance)
		if err != nil || tol.IsNegative() {
			return nil, shared.BadRequest("Toleransi selisih tidak valid.")
		}
		next.MatchTolerance = shared.FormatMoney(tol)
	}
	blockType := strings.TrimSpace(in.BlockType)
	if blockType == "" {
		blockType = before.BlockType
	}
	if blockType != "none" && blockType != "bills" && blockType != "payments" && blockType != "all" {
		return nil, shared.BadRequest("Jenis blokir pemasok tidak dikenal.")
	}
	blockReason := strings.TrimSpace(in.BlockReason)
	blockUntil := strings.TrimSpace(in.BlockUntil)
	if blockType != "none" {
		if blockReason == "" {
			return nil, shared.BadRequest("Alasan blokir pemasok wajib diisi.")
		}
		if blockUntil != "" && !validDate(blockUntil) {
			return nil, shared.BadRequest("Tanggal lepas blokir tidak valid.")
		}
	} else {
		blockReason = ""
		blockUntil = ""
	}
	next.BlockType = blockType
	next.BlockReason = strPtr(blockReason)
	next.BlockUntil = strPtr(blockUntil)
	if _, err := tx.Exec(ctx, `
		INSERT INTO supplier_setting (party_id, require_po, require_receipt, match_tolerance, block_type, block_reason, block_until, updated_by, updated_at)
		VALUES ($1, $2, $3, $4::numeric, $5, $6, $7::date, $8, now())
		ON CONFLICT (party_id) DO UPDATE SET require_po = EXCLUDED.require_po, require_receipt = EXCLUDED.require_receipt,
			match_tolerance = EXCLUDED.match_tolerance, block_type = EXCLUDED.block_type, block_reason = EXCLUDED.block_reason,
			block_until = EXCLUDED.block_until, updated_by = EXCLUDED.updated_by, updated_at = now()
	`, partyID, next.RequirePo, next.RequireReceipt, next.MatchTolerance, next.BlockType, next.BlockReason, next.BlockUntil, actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan pengaturan pemasok.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "supplier_setting_update", "party", partyID, deref(partyBranch), before, next, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pengaturan pemasok.", err)
	}
	return &next, nil
}

func checkSupplierBlockTx(ctx context.Context, tx pgx.Tx, vendorID, blockKind, docDate string) error {
	st, err := loadSupplierSettingTx(ctx, tx, vendorID)
	if err != nil {
		return err
	}
	if st.BlockType == "none" {
		return nil
	}
	if st.BlockType != "all" && st.BlockType != blockKind {
		return nil
	}
	if st.BlockUntil != nil && *st.BlockUntil != "" && *st.BlockUntil < docDate {
		return nil
	}
	return shared.Conflict("Pemasok diblokir (" + st.BlockType + "): " + deref(st.BlockReason))
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
