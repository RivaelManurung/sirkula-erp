package procurement

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Service implements F5 Procurement & Inventory Operations (INV-09, PUR-09, PUR-10, PUR-12).
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs an f5proc Service backed by the given connection pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23514"
}

func emptyToNil(s string) *string {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return &t
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func hashParts(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])
}

func requireBranchAccess(actor *auth.Actor, branchID string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if strings.TrimSpace(branchID) == "" {
		return nil
	}
	if !actor.HasBranch(branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	return nil
}

func requireOpenPeriodTx(ctx context.Context, tx pgx.Tx, postingDate string) (string, error) {
	return system.RequireOpenPeriodTx(ctx, tx, postingDate)
}

func nextDocNumberTx(ctx context.Context, tx pgx.Tx, docType, branchID, postingDate, defaultPrefix string) (string, error) {
	return accounting.NextDocNumberTx(ctx, tx, docType, branchID, postingDate, defaultPrefix)
}

func parseOptionalMoney(raw string) (decimal.Decimal, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return decimal.Zero, nil
	}
	return shared.ParseMoney(t)
}

func parseOptionalQty(raw string) (decimal.Decimal, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return decimal.Zero, nil
	}
	return shared.ParseQty(t)
}

func parseDateOrToday(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return time.Now().UTC().Format("2006-01-02")
	}
	return t
}

func claimIdempotencyTx(ctx context.Context, tx pgx.Tx, key, scope, actorID, reqHash string) (cached []byte, claimed bool, err error) {
	if strings.TrimSpace(key) == "" {
		return nil, true, nil
	}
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
			FROM idempotency_key
			WHERE key = $1
			FOR UPDATE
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
	if strings.TrimSpace(key) == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE idempotency_key
		SET status = 'completed', response_code = $2, response_body = $3
		WHERE key = $1
	`, key, responseCode, body); err != nil {
		return shared.Internal("Gagal menyimpan hasil idempotency key.", err)
	}
	return nil
}
