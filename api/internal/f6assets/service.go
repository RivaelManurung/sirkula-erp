// Package f6assets implements fixed assets (AST-01..AST-06) and invariant INV-T11.
package f6assets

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

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

const (
	permView   = "accounting:view"
	permCreate = "accounting:create"
	permPost   = "accounting:post"
)

// Service implements the fixed asset domain.
type Service struct{ pool *pgxpool.Pool }

// NewService builds the fixed asset service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *Service) begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	return tx, nil
}

func commit(ctx context.Context, tx pgx.Tx) error {
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func nilIfEmpty(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

func parseDate(raw, label string) (time.Time, error) {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, shared.BadRequest(label + " wajib diisi dengan format YYYY-MM-DD.")
	}
	return d, nil
}

// claimIdempotency returns the cached response when the key was already completed
// by the same actor for the same request. The claim lives in the caller's tx.
func claimIdempotency(ctx context.Context, tx pgx.Tx, actor *auth.Actor, key, scope string, request any) ([]byte, error) {
	if key == "" {
		return nil, nil
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, shared.Internal("Gagal membaca permintaan.", err)
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_key (key, scope, actor_id, request_hash, status, expires_at)
		VALUES ($1, $2, $3, $4, 'processing', now() + interval '24 hours')
		ON CONFLICT (key) DO NOTHING`, key, scope, actor.ID, hash)
	if err != nil {
		return nil, shared.Internal("Gagal mengklaim idempotency key.", err)
	}
	if tag.RowsAffected() == 1 {
		return nil, nil
	}
	var gotScope, gotActor, gotHash, status string
	var body []byte
	if err := tx.QueryRow(ctx, `
		SELECT scope, COALESCE(actor_id, ''), request_hash, status, response_body
		FROM idempotency_key WHERE key = $1`, key).Scan(&gotScope, &gotActor, &gotHash, &status, &body); err != nil {
		return nil, shared.Internal("Gagal memeriksa idempotency key.", err)
	}
	if gotScope != scope || gotActor != actor.ID || gotHash != hash {
		return nil, shared.Conflict("Idempotency-Key sudah digunakan untuk permintaan atau pengguna berbeda.")
	}
	if status != "completed" {
		return nil, shared.Conflict("Permintaan dengan Idempotency-Key ini sedang diproses.")
	}
	return body, nil
}

func completeIdempotency(ctx context.Context, tx pgx.Tx, key string, response any) error {
	if key == "" {
		return nil
	}
	body, err := json.Marshal(response)
	if err != nil {
		return shared.Internal("Gagal menyimpan hasil permintaan.", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE idempotency_key SET status = 'completed', response_code = 200, response_body = $2
		WHERE key = $1`, key, body); err != nil {
		return shared.Internal("Gagal menyimpan hasil idempotency key.", err)
	}
	return nil
}

type account struct {
	id, rootType, accountType string
}

// leafAccount loads an account that may receive postings.
func leafAccount(ctx context.Context, q querier, id, label string) (account, error) {
	a := account{id: strings.TrimSpace(id)}
	if a.id == "" {
		return a, shared.BadRequest(label + " wajib dipilih.")
	}
	var isGroup, active, frozen bool
	err := q.QueryRow(ctx, `SELECT root_type, account_type, is_group, active, frozen FROM account WHERE id = $1`, a.id).
		Scan(&a.rootType, &a.accountType, &isGroup, &active, &frozen)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, shared.BadRequest(label + " tidak ditemukan.")
	}
	if err != nil {
		return a, shared.Internal("Gagal membaca akun.", err)
	}
	if isGroup || !active || frozen {
		return a, shared.BadRequest(label + " harus akun rinci yang aktif dan tidak dibekukan.")
	}
	return a, nil
}
