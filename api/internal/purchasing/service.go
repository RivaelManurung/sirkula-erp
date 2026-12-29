package purchasing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/master"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Service implements F2 purchasing and outgoing payments domain logic.
type Service struct {
	pool *pgxpool.Pool
	inv  *inventory.Service
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, inv: inventory.NewService(pool, nil)}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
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
			FROM idempotency_key WHERE key = $1 FOR UPDATE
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
		UPDATE idempotency_key SET status = 'completed', response_code = $2, response_body = $3 WHERE key = $1
	`, key, responseCode, body); err != nil {
		return shared.Internal("Gagal menyimpan hasil idempotency key.", err)
	}
	return nil
}

func normalizePaging(limit, offset int) (int, int) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func defaultDate(d string) string {
	d = strings.TrimSpace(d)
	if d == "" {
		return shared.TodayDate(shared.DefaultTimezone)
	}
	return d
}

func validDate(d string) bool {
	_, err := time.Parse("2006-01-02", d)
	return err == nil
}

func parsePostingAt(postingDate string) time.Time {
	t, err := shared.ResolvePostingAt(postingDate, shared.DefaultTimezone)
	if err != nil {
		return shared.NowFunc().UTC()
	}
	return t
}

func strPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// taxSnapshot is the effective-dated tax configuration captured on a document line (TAX-02).
type taxSnapshot struct {
	TaxCodeID      string
	TaxRateID      string
	Treatment      string
	PriceInclusive bool
	RatePercent    decimal.Decimal
	DPPNum         int
	DPPDen         int
}

func resolveTaxTx(ctx context.Context, tx pgx.Tx, taxCodeID, date string) (*taxSnapshot, error) {
	taxCodeID = strings.TrimSpace(taxCodeID)
	if taxCodeID == "" {
		return &taxSnapshot{Treatment: "non_object", RatePercent: decimal.Zero, DPPNum: 1, DPPDen: 1}, nil
	}
	var snap taxSnapshot
	var rateID *string
	var rate *string
	var num, den *int
	err := tx.QueryRow(ctx, `
		SELECT tc.id, tc.treatment, tc.price_inclusive, tr.id, tr.rate_percent::text, tr.dpp_numerator, tr.dpp_denominator
		FROM tax_code tc
		LEFT JOIN tax_rate tr ON tr.tax_code_id = tc.id
			AND tr.effective_from <= $2::date
			AND (tr.effective_to IS NULL OR tr.effective_to >= $2::date)
		WHERE tc.id = $1 AND tc.active = true
		ORDER BY tr.effective_from DESC
		LIMIT 1
	`, taxCodeID, date).Scan(&snap.TaxCodeID, &snap.Treatment, &snap.PriceInclusive, &rateID, &rate, &num, &den)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.BadRequest("Kode pajak tidak ditemukan atau tidak aktif.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca kode pajak.", err)
	}
	if rateID == nil || rate == nil || num == nil || den == nil {
		return nil, shared.BadRequest("Tarif pajak untuk tanggal transaksi belum dikonfigurasi.")
	}
	snap.TaxRateID = *rateID
	snap.RatePercent, _ = decimal.NewFromString(*rate)
	snap.DPPNum = *num
	snap.DPPDen = *den
	return &snap, nil
}

type lineAmounts struct {
	Subtotal decimal.Decimal
	Discount decimal.Decimal
	Net      decimal.Decimal // excl. tax
	TaxBase  decimal.Decimal
	Tax      decimal.Decimal
	Total    decimal.Decimal // incl. tax
}

func computeLineAmounts(qty, unitPrice, discountPercent decimal.Decimal, snap *taxSnapshot) (lineAmounts, error) {
	if !qty.IsPositive() {
		return lineAmounts{}, shared.BadRequest("Jumlah harus lebih dari 0.")
	}
	if unitPrice.IsNegative() {
		return lineAmounts{}, shared.BadRequest("Harga satuan tidak boleh negatif.")
	}
	if discountPercent.IsNegative() || discountPercent.GreaterThan(decimal.NewFromInt(100)) {
		return lineAmounts{}, shared.BadRequest("Persen diskon harus antara 0 dan 100.")
	}
	subtotal := shared.RoundMoney(qty.Mul(unitPrice))
	discount := shared.RoundMoney(subtotal.Mul(discountPercent).Div(decimal.NewFromInt(100)))
	if discount.GreaterThan(subtotal) {
		return lineAmounts{}, shared.BadRequest("Nominal diskon melebihi nilai baris.")
	}
	netRaw := subtotal.Sub(discount)
	if snap == nil {
		snap = &taxSnapshot{Treatment: "non_object", DPPNum: 1, DPPDen: 1}
	}
	res := master.ComputeTaxAmount(netRaw, snap.RatePercent, snap.DPPNum, snap.DPPDen, snap.Treatment, snap.PriceInclusive)
	baseAmount, _ := decimal.NewFromString(res.BaseAmount)
	dpp, _ := decimal.NewFromString(res.DPPAmount)
	tax, _ := decimal.NewFromString(res.TaxAmount)
	total, _ := decimal.NewFromString(res.TotalAmount)
	return lineAmounts{Subtotal: subtotal, Discount: discount, Net: baseAmount, TaxBase: dpp, Tax: tax, Total: total}, nil
}

func snapshotFromLine(taxCodeID string, rateID, treatment *string, inclusive bool, ratePercent decimal.Decimal, num, den int) *taxSnapshot {
	return &taxSnapshot{
		TaxCodeID: taxCodeID, TaxRateID: deref(rateID), Treatment: deref(treatment), PriceInclusive: inclusive,
		RatePercent: ratePercent, DPPNum: num, DPPDen: den,
	}
}

// --- Account resolution ---

func resolveAccountByTypeTx(ctx context.Context, tx pgx.Tx, accountType string) (string, error) {
	return inventory.ResolveAccountByTypeTx(ctx, tx, accountType)
}

func resolvePayableAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		SELECT account_id FROM account_mapping
		WHERE scope_type = 'transaction' AND scope_key = 'purchasing' AND mapping_key = 'payable_account' LIMIT 1
	`).Scan(&id)
	if err == nil && id != "" {
		return id, nil
	}
	return resolveAccountByTypeTx(ctx, tx, "payable")
}

func resolveGRNIAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	return resolveAccountByTypeTx(ctx, tx, "grni")
}

func resolveTaxInputAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	return resolveAccountByTypeTx(ctx, tx, "tax_input")
}

func resolveAdvanceSupplierAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	return resolveAccountByTypeTx(ctx, tx, "advance_supplier")
}

func resolveVarianceAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		SELECT account_id FROM account_mapping
		WHERE scope_type = 'transaction' AND scope_key = 'purchasing'
		  AND mapping_key IN ('purchase_variance', 'variance_account')
		ORDER BY CASE WHEN mapping_key = 'purchase_variance' THEN 0 ELSE 1 END LIMIT 1
	`).Scan(&id)
	if err == nil && id != "" {
		return id, nil
	}
	return inventory.ResolveVarianceAccountTx(ctx, tx)
}

func resolveStockAccountTx(ctx context.Context, tx pgx.Tx, warehouseID string) (string, error) {
	return inventory.ResolveStockAccountTx(ctx, tx, warehouseID)
}

func validatePostingAccountTx(ctx context.Context, tx pgx.Tx, accountID, label string) error {
	if strings.TrimSpace(accountID) == "" {
		return shared.BadRequest(label + " wajib dipilih.")
	}
	var active, frozen, isGroup bool
	var accType string
	err := tx.QueryRow(ctx, `SELECT account_type, active, frozen, is_group FROM account WHERE id = $1`, accountID).Scan(&accType, &active, &frozen, &isGroup)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.BadRequest(label + " tidak ditemukan.")
	}
	if err != nil {
		return shared.Internal("Gagal membaca akun.", err)
	}
	if !active || frozen {
		return shared.Conflict(label + " tidak aktif atau dibekukan.")
	}
	if isGroup {
		return shared.BadRequest(label + " tidak boleh akun induk.")
	}
	if accounting.IsControlAccountType(accType) {
		return shared.BadRequest(label + " tidak boleh akun kontrol; gunakan dokumen domain.")
	}
	return nil
}

// jLine builds a journal line.
func jLine(accountID, branchID, partyID string, debit, credit decimal.Decimal, memo string) accounting.JournalLineInput {
	return accounting.JournalLineInput{
		AccountID: accountID, BranchID: branchID, PartyID: partyID, Debit: debit, Credit: credit, Memo: memo,
	}
}

// postJournalTx wraps accounting.PostJournalTx with a compact signature.
func postJournalTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, docType, prefix, branchID, postingDate, sourceType, sourceID, purpose, memo string, lines []accounting.JournalLineInput, meta system.AuditMeta) (string, string, error) {
	return accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: docType, DefaultPrefix: prefix, BranchID: branchID, PostingDate: postingDate,
		SourceType: sourceType, SourceID: sourceID, Purpose: purpose, Memo: memo, Lines: lines,
	}, meta)
}

// journalLinesFromEntryTx loads the lines of an existing journal entry for reversal.
func journalLinesFromEntryTx(ctx context.Context, tx pgx.Tx, entryID string) ([]accounting.JournalLineInput, error) {
	rows, err := tx.Query(ctx, `
		SELECT account_id, branch_id, COALESCE(party_id, ''), debit::text, credit::text, COALESCE(memo, '')
		FROM journal_line WHERE entry_id = $1 ORDER BY line_no
	`, entryID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris jurnal.", err)
	}
	defer rows.Close()
	var out []accounting.JournalLineInput
	for rows.Next() {
		var l accounting.JournalLineInput
		var debit, credit string
		if err := rows.Scan(&l.AccountID, &l.BranchID, &l.PartyID, &debit, &credit, &l.Memo); err != nil {
			return nil, shared.Internal("Gagal memindai baris jurnal.", err)
		}
		l.Debit, _ = decimal.NewFromString(debit)
		l.Credit, _ = decimal.NewFromString(credit)
		out = append(out, l)
	}
	return out, rows.Err()
}

func reverseJournalLines(lines []accounting.JournalLineInput) []accounting.JournalLineInput {
	out := make([]accounting.JournalLineInput, 0, len(lines))
	for _, l := range lines {
		out = append(out, accounting.JournalLineInput{
			AccountID: l.AccountID, BranchID: l.BranchID, PartyID: l.PartyID,
			DepartmentID: l.DepartmentID, ProjectID: l.ProjectID, Currency: l.Currency,
			ExchangeRate: l.ExchangeRate, AmountCurrency: l.AmountCurrency,
			Debit: l.Credit, Credit: l.Debit, Memo: l.Memo,
		})
	}
	return out
}

func entryIDBySourceTx(ctx context.Context, tx pgx.Tx, sourceType, sourceID, purpose string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM journal_entry WHERE source_type = $1 AND source_id = $2 AND purpose = $3`, sourceType, sourceID, purpose).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.NotFound("Jurnal sumber tidak ditemukan.")
	}
	return id, err
}

// --- Approval helpers ---

type approvalRule struct {
	ID        string
	DocType   string
	BranchID  *string
	MinAmount decimal.Decimal
	RoleID    string
	Active    bool
	Level     int
}

func findApprovalRuleTx(ctx context.Context, tx pgx.Tx, docType, branchID string, amount decimal.Decimal) (*approvalRule, error) {
	var r approvalRule
	var minAmt string
	err := tx.QueryRow(ctx, `
		SELECT id, doc_type, branch_id, min_amount::text, role_id, active
		FROM approval_rule
		WHERE doc_type = $1 AND active = true
		  AND (branch_id IS NULL OR branch_id = $2)
		  AND min_amount <= $3::numeric
		ORDER BY (branch_id IS NOT NULL) DESC, min_amount DESC, id ASC
		LIMIT 1
	`, docType, branchID, shared.FormatMoney(amount)).Scan(&r.ID, &r.DocType, &r.BranchID, &minAmt, &r.RoleID, &r.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca aturan persetujuan.", err)
	}
	r.MinAmount, _ = decimal.NewFromString(minAmt)
	return &r, nil
}

type approvalInfo struct {
	ID             string  `json:"id"`
	DocType        string  `json:"docType"`
	DocID          string  `json:"docId"`
	DocNumber      *string `json:"docNumber"`
	BranchID       string  `json:"branchId"`
	Amount         string  `json:"amount,omitempty"`
	RequiredRoleID string  `json:"requiredRoleId"`
	RequiredRole   string  `json:"requiredRole,omitempty"`
	OnApprove      string  `json:"onApproveStatus"`
	Status         string  `json:"status"`
	RequestedBy    string  `json:"requestedBy"`
	Reason         *string `json:"reason"`
	DecidedBy      *string `json:"decidedBy"`
	DecidedAt      *string `json:"decidedAt"`
	RequestedAt    string  `json:"requestedAt"`
}

const approvalCols = `r.id, r.doc_type, r.doc_id, r.doc_number, r.branch_id, r.amount::text, r.required_role_id,
	COALESCE(ro.name, r.required_role_id), r.on_approve_status, r.status, r.requested_by, r.reason, r.decided_by,
	r.decided_at::text, r.requested_at::text`

func scanApproval(row pgx.Row) (*approvalInfo, error) {
	var a approvalInfo
	err := row.Scan(&a.ID, &a.DocType, &a.DocID, &a.DocNumber, &a.BranchID, &a.Amount, &a.RequiredRoleID,
		&a.RequiredRole, &a.OnApprove, &a.Status, &a.RequestedBy, &a.Reason, &a.DecidedBy, &a.DecidedAt, &a.RequestedAt)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func findApprovalRulesTx(ctx context.Context, tx pgx.Tx, docType, branchID string, amount decimal.Decimal) ([]approvalRule, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, doc_type, branch_id, COALESCE(threshold_value, min_amount)::text, role_id, active, COALESCE(level, 1)
		FROM approval_rule
		WHERE doc_type = $1 AND active = true
		  AND (branch_id IS NULL OR branch_id = $2)
		  AND (trigger_kind = 'manual' OR COALESCE(threshold_value, min_amount) <= $3::numeric)
		ORDER BY COALESCE(level, 1) ASC, (branch_id IS NOT NULL) DESC, COALESCE(threshold_value, min_amount) DESC, id ASC
	`, docType, branchID, shared.FormatMoney(amount))
	if err != nil {
		return nil, shared.Internal("Gagal membaca aturan persetujuan.", err)
	}
	defer rows.Close()
	seenLevel := map[int]bool{}
	var out []approvalRule
	for rows.Next() {
		var r approvalRule
		var minAmt string
		var level int
		if err := rows.Scan(&r.ID, &r.DocType, &r.BranchID, &minAmt, &r.RoleID, &r.Active, &level); err != nil {
			return nil, shared.Internal("Gagal memindai aturan persetujuan.", err)
		}
		if seenLevel[level] {
			continue
		}
		seenLevel[level] = true
		r.MinAmount, _ = decimal.NewFromString(minAmt)
		r.Level = level
		out = append(out, r)
	}
	return out, rows.Err()
}

func createApprovalRequestTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, docType, docID, docNumber, branchID, onApproveStatus string, amount decimal.Decimal, rule *approvalRule) (*approvalInfo, error) {
	rules, err := findApprovalRulesTx(ctx, tx, docType, branchID, amount)
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 && rule != nil {
		rCopy := *rule
		if rCopy.Level <= 0 {
			rCopy.Level = 1
		}
		rules = []approvalRule{rCopy}
	}
	if len(rules) == 0 {
		return nil, nil
	}
	first := rules[0]
	snap, _ := json.Marshal(map[string]any{
		"ruleId": first.ID, "docType": first.DocType, "branchId": first.BranchID,
		"minAmount": shared.FormatMoney(first.MinAmount), "roleId": first.RoleID,
		"levels": len(rules),
	})
	id := shared.NewID("apr")
	if _, err := tx.Exec(ctx, `
		INSERT INTO approval_request (id, doc_type, doc_id, doc_number, branch_id, amount, rule_id, required_role_id, on_approve_status, status, requested_by, snapshot, current_level)
		VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9, 'menunggu', $10, $11::jsonb, $12)
	`, id, docType, docID, strPtr(docNumber), branchID, shared.FormatMoney(amount), first.ID, first.RoleID, onApproveStatus, actor.ID, string(snap), first.Level); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Dokumen masih memiliki permintaan persetujuan yang menunggu.")
		}
		return nil, shared.Internal("Gagal membuat permintaan persetujuan.", err)
	}
	if len(rules) > 1 {
		for _, r := range rules {
			if _, err := tx.Exec(ctx, `
				INSERT INTO approval_step (id, request_id, level, rule_id, role_id, status)
				VALUES ($1, $2, $3, $4, $5, 'menunggu')
			`, shared.NewID("aps"), id, r.Level, r.ID, r.RoleID); err != nil {
				return nil, shared.Internal("Gagal membuat tahap persetujuan berjenjang.", err)
			}
		}
	}
	return scanApproval(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM approval_request r LEFT JOIN role ro ON ro.id = r.required_role_id WHERE r.id = $1`, id))
}

func expirePendingApprovalsTx(ctx context.Context, tx pgx.Tx, docType, docID string) error {
	_, err := tx.Exec(ctx, `
		UPDATE approval_request SET status = 'kedaluwarsa', decided_at = now(), reason = 'Dokumen berubah', updated_at = now()
		WHERE doc_type = $1 AND doc_id = $2 AND status = 'menunggu'
	`, docType, docID)
	if err != nil {
		return shared.Internal("Gagal mengakhiri persetujuan lama.", err)
	}
	return nil
}

func latestApprovalTx(ctx context.Context, tx pgx.Tx, docType, docID string) (*approvalInfo, error) {
	a, err := scanApproval(tx.QueryRow(ctx, `
		SELECT `+approvalCols+` FROM approval_request r LEFT JOIN role ro ON ro.id = r.required_role_id
		WHERE r.doc_type = $1 AND r.doc_id = $2 ORDER BY r.requested_at DESC, r.id DESC LIMIT 1
	`, docType, docID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca persetujuan dokumen.", err)
	}
	return a, nil
}

func actorHasRole(actor *auth.Actor, roleID string) bool {
	if actor == nil {
		return false
	}
	for _, r := range actor.Roles {
		if r.ID == roleID || r.Code == roleID {
			return true
		}
	}
	return false
}

var docTableByType = map[string]string{
	"purchase_request": "purchase_request",
	"purchase_order":   "purchase_order",
	"goods_receipt":    "goods_receipt",
	"vendor_bill":      "vendor_bill",
	"purchase_return":  "purchase_return",
	"debit_note":       "debit_note",
	"payment":          "payment",
	"cash_transfer":    "cash_transfer",
	"cash_transaction": "cash_transaction",
	"transfer_request": "transfer_request",
	"quotation":        "quotation",
	"sales_order":      "sales_order",
	"sales_invoice":    "sales_invoice",
	"customer_receipt": "customer_receipt",
	"stock_disposal":   "stock_disposal",
}

// Tabel penjualan dan pemusnahan tidak punya kolom approved_by/approved_at; penyetuju tercatat di approval_request.
var docsWithoutApprover = map[string]bool{
	"quotation": true, "sales_order": true, "sales_invoice": true, "customer_receipt": true, "stock_disposal": true,
}

func writeDocAuditTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, action, entity, entityID, branchID string, before, after any, reason string, meta system.AuditMeta) error {
	if err := system.WriteAuditTx(ctx, tx, actor, action, entity, &entityID, &branchID, before, after, reason, meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	return nil
}
