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

// ResolveProdAccountTx resolves a production mapping account from account_mapping (scope_type='transaction', scope_key='production').
func ResolveProdAccountTx(ctx context.Context, tx pgx.Tx, mappingKey string) (string, error) {
	var accID string
	err := tx.QueryRow(ctx, `
		SELECT account_id FROM account_mapping
		WHERE scope_type = 'transaction' AND scope_key = 'production' AND mapping_key = $1
	`, mappingKey).Scan(&accID)
	if err == nil && accID != "" {
		return accID, nil
	}
	// Fallback heuristics based on existing seeded accounts when not explicitly mapped.
	var fallbackSQL string
	switch mappingKey {
	case "wip_account":
		fallbackSQL = `SELECT id FROM account WHERE is_group = false AND active = true AND (account_type = 'wip' OR lower(name) LIKE '%dalam proses%' OR lower(name) LIKE '%wip%') ORDER BY code LIMIT 1`
	case "variance_account":
		fallbackSQL = `SELECT id FROM account WHERE is_group = false AND active = true AND (account_type IN ('inventory_variance','variance') OR lower(name) LIKE '%selisih%') ORDER BY code LIMIT 1`
	case "labor_applied_account", "overhead_applied_account", "subcontract_expense_account":
		fallbackSQL = `SELECT id FROM account WHERE is_group = false AND active = true AND root_type = 'expense' ORDER BY code LIMIT 1`
	}
	if fallbackSQL != "" {
		if err := tx.QueryRow(ctx, fallbackSQL).Scan(&accID); err == nil && accID != "" {
			return accID, nil
		}
	}
	// Final fallback: any non-group active asset/expense account matching expected root type.
	switch mappingKey {
	case "wip_account":
		err = tx.QueryRow(ctx, `SELECT id FROM account WHERE is_group = false AND active = true AND account_type = 'stock' ORDER BY code LIMIT 1`).Scan(&accID)
	default:
		err = tx.QueryRow(ctx, `SELECT id FROM account WHERE is_group = false AND active = true AND root_type = 'expense' ORDER BY code LIMIT 1`).Scan(&accID)
	}
	if err != nil {
		return "", shared.BadRequest(fmt.Sprintf("Akun produksi '%s' belum dipetakan di account_mapping.", mappingKey))
	}
	return accID, nil
}
