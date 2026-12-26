package f4tax

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/shared"
)

// Service provides F4 tax domain operations (TAX-05–TAX-10, TAX-13).
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a new f4tax Service backed by the given Postgres pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

var periodRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// parsePeriod validates a YYYY-MM period string and returns its inclusive start
// and exclusive end dates.
func parsePeriod(period string) (start, end time.Time, normalized string, err error) {
	p := strings.TrimSpace(period)
	if !periodRe.MatchString(p) {
		return time.Time{}, time.Time{}, "", shared.BadRequest(fmt.Sprintf("format masa pajak harus YYYY-MM: %s", period))
	}
	t, err := time.Parse("2006-01", p)
	if err != nil {
		return time.Time{}, time.Time{}, "", shared.BadRequest(fmt.Sprintf("masa pajak tidak valid: %s", period))
	}
	return t, t.AddDate(0, 1, 0), p, nil
}

// parseDate parses a strict YYYY-MM-DD date string.
func parseDate(raw string) (time.Time, string, error) {
	d := strings.TrimSpace(raw)
	if d == "" {
		return time.Time{}, "", shared.BadRequest("tanggal wajib diisi (YYYY-MM-DD)")
	}
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return time.Time{}, "", shared.BadRequest(fmt.Sprintf("format tanggal harus YYYY-MM-DD: %s", raw))
	}
	return t, t.Format("2006-01-02"), nil
}

func isPPNPeriodLockedTx(ctx context.Context, tx pgx.Tx, period string) (bool, error) {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM ppn_tax_period WHERE period = $1`, period).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return status == "locked", nil
}

func writeAuditTx(ctx context.Context, tx pgx.Tx, actorID, action, entity, entityID string, branchID *string, before, after any, reason string) error {
	var actorPtr *string
	if strings.TrimSpace(actorID) != "" {
		a := strings.TrimSpace(actorID)
		actorPtr = &a
	}
	var entityIDPtr *string
	if strings.TrimSpace(entityID) != "" {
		e := strings.TrimSpace(entityID)
		entityIDPtr = &e
	}
	var reasonPtr *string
	if strings.TrimSpace(reason) != "" {
		r := strings.TrimSpace(reason)
		reasonPtr = &r
	}
	beforeBytes := marshalAuditPayload(before)
	afterBytes := marshalAuditPayload(after)
	_, err := tx.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, action, entity, entity_id, branch_id, before, after, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, shared.NewID("aud"), actorPtr, action, entity, entityIDPtr, branchID, beforeBytes, afterBytes, reasonPtr)
	return err
}

func marshalAuditPayload(v any) []byte {
	if v == nil {
		return nil
	}
	redacted := shared.RedactValue(v)
	b, err := json.Marshal(redacted)
	if err != nil {
		return nil
	}
	return b
}

// formatDecimalFixed2 formats any decimal string or numeric value to 2 decimal places
// with "." separator without ever using float64.
func formatDecimalFixed2(d decimal.Decimal) string {
	return shared.FormatMoney(shared.RoundMoney(d))
}

func parseDecimalStrict(raw, fieldName string) (decimal.Decimal, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return decimal.Zero, nil
	}
	d, err := shared.ParseMoney(s)
	if err != nil {
		return decimal.Zero, shared.BadRequest(fmt.Sprintf("%s tidak valid: %s", fieldName, raw))
	}
	return d, nil
}
