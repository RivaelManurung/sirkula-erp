package sales

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

// Service implements F3 sales, deliveries, invoicing, receipts, returns,
// credit/debit notes, AR/AP offsets, reporting, and print rendering.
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
	return nil, false, shared.Conflict("Gagal mengklaim Idempotency-Key karena konflik bersamaan.")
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

func ptrStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func boolVal(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func moneyStr(d decimal.Decimal) string {
	return shared.RoundMoney(d).StringFixed(2)
}

func qtyStr(d decimal.Decimal) string {
	return d.StringFixed(6)
}

func parseStrictQty(s string, field string) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero, shared.BadRequest(field + " wajib diisi.")
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, shared.BadRequest(field + " harus berupa angka desimal valid.")
	}
	return d, nil
}

func parseOptionalMoney(s string) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero, nil
	}
	return shared.ParseMoney(s)
}

func parseOptionalQty(s string) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero, nil
	}
	return decimal.NewFromString(s)
}

func validateSalesLineValues(lineNo int, qty, unitPrice, discPct, discAmt decimal.Decimal) error {
	if !qty.IsPositive() {
		return shared.BadRequest(fmt.Sprintf("Jumlah pada baris %d harus lebih dari 0.", lineNo))
	}
	if unitPrice.IsNegative() {
		return shared.BadRequest(fmt.Sprintf("Harga satuan pada baris %d tidak boleh negatif.", lineNo))
	}
	if discPct.IsNegative() || discPct.GreaterThan(decimal.NewFromInt(100)) {
		return shared.BadRequest(fmt.Sprintf("Persen diskon pada baris %d harus antara 0 dan 100.", lineNo))
	}
	if discAmt.IsNegative() {
		return shared.BadRequest(fmt.Sprintf("Nominal diskon pada baris %d tidak boleh negatif.", lineNo))
	}
	gross := shared.RoundMoney(qty.Mul(unitPrice))
	if discAmt.GreaterThan(gross) {
		return shared.BadRequest(fmt.Sprintf("Diskon baris %d melebihi subtotal baris.", lineNo))
	}
	return nil
}

func validateSalesDocDiscount(docDiscPct, docDiscAmt, netAfterLines decimal.Decimal) error {
	if docDiscPct.IsNegative() || docDiscPct.GreaterThan(decimal.NewFromInt(100)) {
		return shared.BadRequest("Persen diskon dokumen harus antara 0 dan 100.")
	}
	if docDiscAmt.IsNegative() {
		return shared.BadRequest("Nominal diskon dokumen tidak boleh negatif.")
	}
	if docDiscAmt.GreaterThan(netAfterLines) {
		return shared.BadRequest("Diskon dokumen melebihi subtotal setelah diskon baris.")
	}
	return nil
}

func mustDec(s string) decimal.Decimal {
	d, _ := decimal.NewFromString(strings.TrimSpace(s))
	return d
}

// canSeeCost reports whether actor has costing:view permission (ADM-21, AC-47).
func canSeeCost(actor *auth.Actor) bool {
	return auth.Authorize(actor, "costing:view", "") == nil
}

// isOwnerScoped reports whether actor is limited to their own records (e.g. Sales role only).
func isOwnerScoped(actor *auth.Actor) bool {
	if actor == nil {
		return false
	}
	hasSales := false
	for _, r := range actor.Roles {
		switch r.Code {
		case "admin_sistem", "pemilik", "manajer_penjualan", "finance", "akuntan", "auditor":
			return false
		case "sales":
			hasSales = true
		}
	}
	return hasSales
}

func requireBranch(actor *auth.Actor, branchID string) error {
	if actor == nil || !actor.HasBranch(branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	return nil
}

func requireBranchFor(actor *auth.Actor, permission, branchID string) error {
	if actor == nil || !actor.HasBranchFor(permission, branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	return nil
}

// requireOwnerIfScoped menolak akses jika aktor hanya berperan sales dan bukan pemilik dokumen (B-07).
func requireOwnerIfScoped(actor *auth.Actor, ownerID string) error {
	if isOwnerScoped(actor) && strings.TrimSpace(ownerID) != actor.ID {
		return shared.Forbidden("Anda tidak memiliki akses ke dokumen milik pengguna lain.")
	}
	return nil
}

// requireCustomerOwnerIfScopedTx menolak sales membuat/membaca dokumen untuk pelanggan milik orang lain (B-07).
func requireCustomerOwnerIfScopedTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, customerID string) error {
	if !isOwnerScoped(actor) {
		return nil
	}
	var ownerID *string
	if err := tx.QueryRow(ctx, `SELECT owner_id FROM party WHERE id = $1`, customerID).Scan(&ownerID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Pelanggan tidak ditemukan.")
		}
		return shared.Internal("Gagal memeriksa pemilik pelanggan.", err)
	}
	owner := strings.TrimSpace(ptrStr(ownerID))
	if owner != "" && owner != actor.ID {
		return shared.Forbidden("Anda tidak memiliki akses ke pelanggan milik pengguna lain.")
	}
	return nil
}

// requireWarehouseInBranchTx memastikan gudang aktif dan milik cabang dokumen (B-06, E-03).
func requireWarehouseInBranchTx(ctx context.Context, tx pgx.Tx, warehouseID, branchID string) error {
	warehouseID = strings.TrimSpace(warehouseID)
	if warehouseID == "" {
		return nil
	}
	var whBranch string
	var active bool
	if err := tx.QueryRow(ctx, `SELECT branch_id, active FROM warehouse WHERE id = $1`, warehouseID).Scan(&whBranch, &active); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.BadRequest("Gudang tidak ditemukan.")
		}
		return shared.Internal("Gagal memeriksa gudang.", err)
	}
	if !active {
		return shared.BadRequest("Gudang tidak aktif.")
	}
	if whBranch != branchID {
		return shared.BadRequest("Gudang bukan milik cabang dokumen.")
	}
	return nil
}

func requirePerm(actor *auth.Actor, resource, action string) error {
	if actor == nil || !actor.HasPermission(resource+":"+action) {
		return shared.Forbidden(fmt.Sprintf("Tidak memiliki izin %s:%s.", resource, action))
	}
	return nil
}

func requireAnyPerm(actor *auth.Actor, pairs [][2]string) error {
	if actor == nil {
		return shared.Forbidden("Akses ditolak.")
	}
	for _, p := range pairs {
		if actor.HasPermission(p[0] + ":" + p[1]) {
			return nil
		}
	}
	return shared.Forbidden("Anda tidak memiliki izin untuk aksi ini.")
}

// Salesperson adalah pilihan sales pada dokumen: hanya id dan nama.
type Salesperson struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListSalespeople mengembalikan pengguna aktif yang berbagi cabang dengan pemanggil.
func (s *Service) ListSalespeople(ctx context.Context, actor *auth.Actor) ([]Salesperson, error) {
	if err := requirePerm(actor, "sales_orders", "view"); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.name FROM app_user u
		WHERE u.active AND EXISTS (SELECT 1 FROM user_branch ub WHERE ub.user_id = u.id AND ub.branch_id = ANY($1))
		ORDER BY u.name, u.id
	`, actor.BranchIDs)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar sales.", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Salesperson])
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar sales.", err)
	}
	return out, nil
}

func resolveAccountTx(ctx context.Context, tx pgx.Tx, scopeKey, mappingKey, fallbackType string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		SELECT account_id FROM account_mapping
		WHERE scope_type = 'transaction' AND scope_key = $1 AND mapping_key = $2
		LIMIT 1
	`, scopeKey, mappingKey).Scan(&id)
	if err == nil && id != "" {
		return id, nil
	}
	if fallbackType != "" {
		err = tx.QueryRow(ctx, `
			SELECT id FROM account
			WHERE account_type = $1 AND is_group = false AND active = true
			ORDER BY code ASC LIMIT 1
		`, fallbackType).Scan(&id)
		if err == nil && id != "" {
			return id, nil
		}
	}
	return "", shared.Conflict(fmt.Sprintf("Pemetaan akun %s.%s (tipe %s) belum dikonfigurasi.", scopeKey, mappingKey, fallbackType))
}

func resolveItemRevenueAccountTx(ctx context.Context, tx pgx.Tx, itemID string) (string, error) {
	var catID *string
	_ = tx.QueryRow(ctx, `SELECT category_id FROM item WHERE id = $1`, itemID).Scan(&catID)
	if catID != nil && *catID != "" {
		var accID string
		err := tx.QueryRow(ctx, `
			SELECT account_id FROM account_mapping
			WHERE scope_type = 'item_category' AND scope_key = $1 AND mapping_key = 'revenue_account'
			LIMIT 1
		`, *catID).Scan(&accID)
		if err == nil && accID != "" {
			return accID, nil
		}
	}
	return resolveAccountTx(ctx, tx, "sales", "revenue_account", "revenue")
}

func resolveItemCogsAccountTx(ctx context.Context, tx pgx.Tx, itemID string) (string, error) {
	var catID *string
	_ = tx.QueryRow(ctx, `SELECT category_id FROM item WHERE id = $1`, itemID).Scan(&catID)
	if catID != nil && *catID != "" {
		var accID string
		err := tx.QueryRow(ctx, `
			SELECT account_id FROM account_mapping
			WHERE scope_type = 'item_category' AND scope_key = $1 AND mapping_key = 'cogs_account'
			LIMIT 1
		`, *catID).Scan(&accID)
		if err == nil && accID != "" {
			return accID, nil
		}
	}
	return resolveAccountTx(ctx, tx, "sales", "cogs_account", "cogs")
}

func resolveUomFactorTx(ctx context.Context, tx pgx.Tx, itemID, uomID string) (decimal.Decimal, error) {
	var baseUomID string
	err := tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, itemID).Scan(&baseUomID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return decimal.Zero, shared.NotFound("Barang tidak ditemukan.")
		}
		return decimal.Zero, shared.Internal("Gagal membaca satuan barang.", err)
	}
	if uomID == "" || uomID == baseUomID {
		return decimal.NewFromInt(1), nil
	}
	var factorStr string
	err = tx.QueryRow(ctx, `
		SELECT conversion_factor::text FROM item_uom WHERE item_id = $1 AND uom_id = $2
	`, itemID, uomID).Scan(&factorStr)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return decimal.Zero, shared.BadRequest("Konversi satuan belum terdaftar untuk barang ini.")
		}
		return decimal.Zero, shared.Internal("Gagal membaca konversi satuan.", err)
	}
	return mustDec(factorStr), nil
}

func ensureDefaultQuarantineWarehouseTx(ctx context.Context, tx pgx.Tx, branchID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		SELECT id FROM warehouse WHERE branch_id = $1 AND type = 'quarantine' AND active = true ORDER BY code LIMIT 1
	`, branchID).Scan(&id)
	if err == nil && id != "" {
		return id, nil
	}
	return "", shared.Conflict("Gudang karantina aktif belum tersedia untuk cabang ini.")
}

type taxSnapshot struct {
	TaxCodeID      string
	TaxRateID      string
	RatePercent    decimal.Decimal
	DPPNum         int
	DPPDen         int
	PriceInclusive bool
	TaxBase        decimal.Decimal
	TaxAmount      decimal.Decimal
	LineTotal      decimal.Decimal
	AccountID      string
}

func computeLineTaxTx(ctx context.Context, tx pgx.Tx, taxCodeID string, refDate string, netAmount decimal.Decimal) (taxSnapshot, error) {
	snap := taxSnapshot{
		DPPNum:    1,
		DPPDen:    1,
		TaxBase:   shared.RoundMoney(netAmount),
		LineTotal: shared.RoundMoney(netAmount),
	}
	if strings.TrimSpace(taxCodeID) == "" {
		return snap, nil
	}
	var treatment string
	var priceInclusive bool
	var accID *string
	err := tx.QueryRow(ctx, `
		SELECT treatment, price_inclusive, account_id
		FROM tax_code WHERE id = $1 AND active = true
	`, taxCodeID).Scan(&treatment, &priceInclusive, &accID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return snap, shared.BadRequest("Kode pajak tidak ditemukan atau nonaktif.")
		}
		return snap, shared.Internal("Gagal membaca kode pajak.", err)
	}
	snap.TaxCodeID = taxCodeID
	snap.PriceInclusive = priceInclusive
	if accID != nil {
		snap.AccountID = *accID
	}

	var rateID, ratePctStr string
	var dppNum, dppDen int
	err = tx.QueryRow(ctx, `
		SELECT id, rate_percent::text, dpp_numerator, dpp_denominator
		FROM tax_rate
		WHERE tax_code_id = $1
		  AND effective_from <= $2::date
		  AND (effective_to IS NULL OR effective_to >= $2::date)
		ORDER BY effective_from DESC
		LIMIT 1
	`, taxCodeID, refDate).Scan(&rateID, &ratePctStr, &dppNum, &dppDen)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return snap, shared.BadRequest("Tidak ada tarif pajak aktif pada tanggal " + refDate + ".")
		}
		return snap, shared.Internal("Gagal membaca tarif pajak.", err)
	}
	ratePct := mustDec(ratePctStr)
	res := master.ComputeTaxAmount(netAmount, ratePct, dppNum, dppDen, treatment, priceInclusive)
	snap.TaxRateID = rateID
	snap.RatePercent = ratePct
	snap.DPPNum = dppNum
	snap.DPPDen = dppDen
	snap.TaxBase = mustDec(res.DPPAmount)
	snap.TaxAmount = mustDec(res.TaxAmount)
	snap.LineTotal = mustDec(res.TotalAmount)
	return snap, nil
}

func checkApprovalRequiredTx(ctx context.Context, tx pgx.Tx, docType, branchID string, amount decimal.Decimal) (required bool, ruleID, roleID string, err error) {
	err = tx.QueryRow(ctx, `
		SELECT id, role_id FROM approval_rule
		WHERE doc_type = $1 AND active = true
		  AND (branch_id IS NULL OR branch_id = $2)
		  AND $3::numeric >= min_amount
		ORDER BY (branch_id IS NOT NULL) DESC, min_amount DESC
		LIMIT 1
	`, docType, branchID, amount.StringFixed(2)).Scan(&ruleID, &roleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", "", nil
	}
	if err != nil {
		return false, "", "", shared.Internal("Gagal memeriksa aturan persetujuan.", err)
	}
	return true, ruleID, roleID, nil
}

func createApprovalRequestTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, docType, docID, docNumber, branchID, ruleID, roleID string, amount decimal.Decimal, reason string, payload any) (string, error) {
	id := shared.NewID("apr")
	payloadBytes := []byte("{}") // kolom NOT NULL
	if payload != nil {
		payloadBytes, _ = json.Marshal(payload)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO approval_request (
			id, rule_id, doc_type, doc_id, doc_number, branch_id,
			requested_by, required_role_id, amount, reason, payload, status
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'menunggu')
	`, id, ruleID, docType, docID, strPtr(docNumber), branchID, actor.ID, roleID, amount.StringFixed(2), strPtr(reason), payloadBytes)
	if err != nil {
		return "", shared.Internal("Gagal membuat permintaan persetujuan.", err)
	}
	return id, nil
}

func expireApprovalRequestsTx(ctx context.Context, tx pgx.Tx, docType, docID string) {
	_, _ = tx.Exec(ctx, `
		UPDATE approval_request SET status = 'kedaluwarsa', updated_at = now()
		WHERE doc_type = $1 AND doc_id = $2 AND status = 'menunggu'
	`, docType, docID)
}

func postJournalTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, docType, docID, purpose, postingDate, memo string, lines []accounting.JournalLineInput, meta system.AuditMeta) (string, string, error) {
	branchID := ""
	if len(lines) > 0 {
		branchID = lines[0].BranchID
	}
	return accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:     "JV",
		BranchID:    branchID,
		SourceType:  docType,
		SourceID:    docID,
		Purpose:     purpose,
		PostingDate: postingDate,
		Memo:        memo,
		Lines:       lines,
	}, meta)
}

func nextDocNumberTx(ctx context.Context, tx pgx.Tx, docType, branchID, postingDate, defaultPrefix string) (string, error) {
	return accounting.NextDocNumberTx(ctx, tx, docType, branchID, postingDate, defaultPrefix)
}

func loadTermsSnapshotTx(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", nil
	}
	var content string
	err := tx.QueryRow(ctx, `SELECT content FROM terms_template WHERE id = $1 AND active = true`, id).Scan(&content)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.BadRequest("Template syarat dan ketentuan tidak ditemukan.")
	}
	if err != nil {
		return "", shared.Internal("Gagal membaca template syarat.", err)
	}
	return content, nil
}

func marshalJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func getItemAvgCostTx(ctx context.Context, tx pgx.Tx, itemID, warehouseID string) decimal.Decimal {
	var qtyStr, valStr string
	err := tx.QueryRow(ctx, `
		SELECT qty::text, value::text FROM stock_balance WHERE item_id = $1 AND warehouse_id = $2
	`, itemID, warehouseID).Scan(&qtyStr, &valStr)
	if err != nil {
		return decimal.Zero
	}
	qty := mustDec(qtyStr)
	val := mustDec(valStr)
	if !qty.IsPositive() {
		return decimal.Zero
	}
	return val.DivRound(qty, 6)
}

func getFulfillmentStatus(total, done, closed decimal.Decimal) string {
	if total.IsZero() {
		return "belum"
	}
	if closed.GreaterThan(decimal.Zero) && done.Add(closed).GreaterThanOrEqual(total) {
		return "ditutup"
	}
	if done.GreaterThanOrEqual(total) {
		return "penuh"
	}
	if done.IsPositive() {
		return "sebagian"
	}
	return "belum"
}

func getPaymentStatus(payable, paid decimal.Decimal) string {
	if payable.IsZero() || paid.GreaterThanOrEqual(payable) {
		return "lunas"
	}
	if paid.IsPositive() {
		return "sebagian"
	}
	return "belum"
}
