package f8mfg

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

	"sirkula/api/internal/auth"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func normalizePaging(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func defaultDate(d string) string {
	d = strings.TrimSpace(d)
	if d == "" {
		return time.Now().UTC().Format("2006-01-02")
	}
	return d
}

func parsePostingAt(postingDate string) time.Time {
	t, err := time.Parse("2006-01-02", defaultDate(postingDate))
	if err != nil {
		return time.Now().UTC()
	}
	now := time.Now().UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), now.Hour(), now.Minute(), now.Second(), now.Nanosecond(), time.UTC)
}

func parseDec(s, field string) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero, nil
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, shared.BadRequest(fmt.Sprintf("%s bukan angka desimal valid.", field))
	}
	return d, nil
}

func parsePosDec(s, field string) (decimal.Decimal, error) {
	d, err := parseDec(s, field)
	if err != nil {
		return decimal.Zero, err
	}
	if !d.IsPositive() {
		return decimal.Zero, shared.BadRequest(fmt.Sprintf("%s harus lebih besar dari 0.", field))
	}
	return d, nil
}

func parseNonNegDec(s, field string) (decimal.Decimal, error) {
	d, err := parseDec(s, field)
	if err != nil {
		return decimal.Zero, err
	}
	if d.IsNegative() {
		return decimal.Zero, shared.BadRequest(fmt.Sprintf("%s tidak boleh negatif.", field))
	}
	return d, nil
}

func fmtMoney(d decimal.Decimal) string { return d.Round(2).StringFixed(2) }
func fmtQty(d decimal.Decimal) string   { return d.Round(6).StringFixed(6) }
func fmtPct(d decimal.Decimal) string   { return d.Round(4).StringFixed(4) }

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func hashRequest(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])
}

// ClaimIdempotencyTx atomically claims an idempotency key inside tx.
func ClaimIdempotencyTx(ctx context.Context, tx pgx.Tx, key, scope, actorID, reqHash string) (cached []byte, claimed bool, err error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, false, nil
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_key (key, scope, actor_id, request_hash, response_code, response_body)
		VALUES ($1, $2, $3, $4, 0, '{}'::jsonb)
		ON CONFLICT (key) DO NOTHING
	`, key, scope, actorID, reqHash)
	if err != nil {
		return nil, false, err
	}
	if tag.RowsAffected() == 1 {
		return nil, true, nil
	}
	var existingScope, existingActor, existingHash string
	var statusCode int
	var body []byte
	if err := tx.QueryRow(ctx, `
		SELECT scope, actor_id, request_hash, response_code, response_body
		FROM idempotency_key
		WHERE key = $1
		FOR UPDATE
	`, key).Scan(&existingScope, &existingActor, &existingHash, &statusCode, &body); err != nil {
		return nil, false, err
	}
	if existingScope != scope || existingActor != actorID {
		return nil, false, shared.Conflict("Idempotency-Key sudah dipakai untuk operasi atau pengguna lain.")
	}
	if existingHash != reqHash {
		return nil, false, shared.Conflict("Idempotency-Key bentrok dengan isi permintaan berbeda.")
	}
	if statusCode == 0 {
		return nil, false, shared.Conflict("Permintaan dengan Idempotency-Key ini sedang diproses.")
	}
	return body, false, nil
}

// CompleteIdempotencyTx stores the final response body for a claimed key.
func CompleteIdempotencyTx(ctx context.Context, tx pgx.Tx, key string, responseCode int, body any) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE idempotency_key
		SET response_code = $2, response_body = $3
		WHERE key = $1
	`, key, responseCode, b)
	return err
}

func auditTx(ctx context.Context, tx pgx.Tx, actorID, actorEmail, branchID, action, entity, entityID string, before, after any, reason string, meta system.AuditMeta) error {
	var eid, bid *string
	if entityID != "" {
		eid = &entityID
	}
	if branchID != "" {
		bid = &branchID
	}
	var a *auth.Actor
	if actorID != "" || actorEmail != "" {
		a = &auth.Actor{ID: actorID, Email: actorEmail}
	}
	return system.WriteAuditTx(ctx, tx, a, action, entity, eid, bid, before, after, reason, meta)
}

// ResolveProdAccountTx resolves a production mapping account from account_mapping
// (scope_type='transaction', scope_key='production'). No guessing: a wrong account
// would mix WIP with inventory or book variance to an unrelated expense.
func ResolveProdAccountTx(ctx context.Context, tx pgx.Tx, mappingKey string) (string, error) {
	var accID string
	err := tx.QueryRow(ctx, `
		SELECT account_id FROM account_mapping
		WHERE scope_type = 'transaction' AND scope_key = 'production' AND mapping_key = $1
	`, mappingKey).Scan(&accID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.BadRequest(fmt.Sprintf("Akun produksi '%s' belum dipetakan di pemetaan akun.", mappingKey))
	}
	return accID, err
}

// RequireWarehouseTx rejects a warehouse that does not belong to the document branch.
func RequireWarehouseTx(ctx context.Context, tx pgx.Tx, warehouseID, branchID string) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM warehouse WHERE id = $1 AND branch_id = $2 AND active)`, warehouseID, branchID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return shared.BadRequest("Gudang tidak ditemukan, tidak aktif, atau bukan milik cabang dokumen.")
	}
	return nil
}

// lockOpenWorkOrderTx locks the work order row before any reversal, so close and
// cancel cannot interleave, and refuses reversals once the order is final.
func lockOpenWorkOrderTx(ctx context.Context, tx pgx.Tx, woID string) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM mfg_work_order WHERE id = $1 FOR UPDATE`, woID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.NotFound("Work order tidak ditemukan.")
	}
	if err != nil {
		return err
	}
	if status == "closed" || status == "cancelled" {
		return shared.Conflict("Work order sudah ditutup atau dibatalkan.")
	}
	return nil
}

// allocationsFromLedgerTx rebuilds the exact batch/serial split a posting used,
// so a reversal returns every quantity to where it came from.
func allocationsFromLedgerTx(ctx context.Context, tx pgx.Tx, sourceType, sourceID, lineID string) ([]inventory.StockAllocation, error) {
	rows, err := tx.Query(ctx, `
		SELECT l.batch_id, l.serial_id, s.serial_no, abs(l.qty_delta)::text
		FROM stock_ledger l LEFT JOIN serial s ON s.id = l.serial_id
		WHERE l.source_type = $1 AND l.source_id = $2 AND l.source_line_id = $3
		  AND (l.batch_id IS NOT NULL OR l.serial_id IS NOT NULL)
		ORDER BY l.seq
	`, sourceType, sourceID, lineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []inventory.StockAllocation
	for rows.Next() {
		var a inventory.StockAllocation
		var q string
		if err := rows.Scan(&a.BatchID, &a.SerialID, &a.SerialNo, &q); err != nil {
			return nil, err
		}
		if a.BaseQty, err = decimal.NewFromString(q); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
