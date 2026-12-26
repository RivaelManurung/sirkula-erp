package f5catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// Service implements F5 catalog, pricing promo, and repack domain operations
// (MD-12, MD-17, MD-18, MD-19, SAL-13, MFG-07).
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a new f5catalog Service backed by the given pool.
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

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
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

func strPtr(s string) *string {
	return &s
}

func hashParts(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])
}

func requireBranchAccess(actor *auth.Actor, branchID string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if branchID == "" {
		return nil
	}
	for _, b := range actor.BranchIDs {
		if b == branchID {
			return nil
		}
	}
	return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
}

func resolveConversionFactorTx(ctx context.Context, tx pgx.Tx, itemID, uomID string) (decimal.Decimal, error) {
	var baseUOMID string
	if err := tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, itemID).Scan(&baseUOMID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return decimal.Zero, shared.NotFound("Barang tidak ditemukan.")
		}
		return decimal.Zero, shared.Internal("Gagal membaca barang.", err)
	}
	if uomID == "" || uomID == baseUOMID {
		return decimal.NewFromInt(1), nil
	}
	var factorStr string
	err := tx.QueryRow(ctx, `
		SELECT conversion_factor::text FROM item_uom WHERE item_id = $1 AND uom_id = $2
	`, itemID, uomID).Scan(&factorStr)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return decimal.Zero, shared.BadRequest("Satuan tidak terdaftar untuk barang ini.")
		}
		return decimal.Zero, shared.Internal("Gagal membaca konversi satuan.", err)
	}
	f, err := decimal.NewFromString(factorStr)
	if err != nil || !f.IsPositive() {
		return decimal.Zero, shared.BadRequest("Faktor konversi satuan tidak valid.")
	}
	return f, nil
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

var strictPercentRe = regexp.MustCompile(`^\d{1,6}(\.\d{1,4})?$`)

func parsePercent(raw string) (decimal.Decimal, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return decimal.Zero, nil
	}
	if !strictPercentRe.MatchString(t) {
		return decimal.Zero, shared.BadRequest("Format persentase tidak valid: " + raw)
	}
	d, err := decimal.NewFromString(t)
	if err != nil {
		return decimal.Zero, shared.BadRequest("Format persentase tidak valid: " + raw)
	}
	if d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) {
		return decimal.Zero, shared.BadRequest("Persentase diskon harus berada di antara 0 dan 100.")
	}
	return d, nil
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
