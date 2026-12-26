// Package f6platform implements custom fields (ADM-16), API tokens (ADM-17)
// and outgoing webhooks (ADM-18).
package integration

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Service holds the F6 platform domain functions.
type Service struct {
	pool *pgxpool.Pool
	key  []byte // AES key for webhook secrets; nil when the server has no secret configured
}

// NewService builds the service. secrets are server secrets used to derive the
// key that encrypts webhook signing secrets at rest.
func NewService(pool *pgxpool.Pool, secrets ...string) *Service {
	return &Service{pool: pool, key: deriveKey(secrets...)}
}

func (s *Service) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func pgCode(err error) (string, string) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code, pgErr.ConstraintName
	}
	return "", ""
}
