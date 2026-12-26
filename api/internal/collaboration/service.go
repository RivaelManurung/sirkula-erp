package collaboration

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/shared"
)

// Service provides F4 collaboration, multi-level approval, notification,
// assignment, min-stock, timeline, related-entry search, saved-view,
// and staging-status operations.
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a new f4collab Service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func strPtr(s string) *string {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return &t
}

func containsStr(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func parseOptionalDate(raw string) (*time.Time, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", t)
	if err != nil {
		return nil, shared.BadRequest("format tanggal harus YYYY-MM-DD")
	}
	return &parsed, nil
}

func formatDatePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

func writeAuditTx(ctx context.Context, tx pgx.Tx, actorID, action, entity string, entityID, branchID *string, before, after any, reason string) error {
	var beforeJSON, afterJSON []byte
	var err error
	if before != nil {
		beforeJSON, err = json.Marshal(before)
		if err != nil {
			return err
		}
	}
	if after != nil {
		afterJSON, err = json.Marshal(after)
		if err != nil {
			return err
		}
	}
	var actorEmail *string
	if actorID != "" {
		var em string
		if qErr := tx.QueryRow(ctx, `SELECT email FROM app_user WHERE id = $1`, actorID).Scan(&em); qErr == nil {
			actorEmail = &em
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, actor_email, action, entity, entity_id, branch_id, before, after, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, shared.NewID("aud"), strPtr(actorID), actorEmail, action, entity, entityID, branchID, beforeJSON, afterJSON, strPtr(reason))
	return err
}

func writeAuditPool(ctx context.Context, pool *pgxpool.Pool, actorID, action, entity string, entityID, branchID *string, before, after any, reason string) error {
	var beforeJSON, afterJSON []byte
	var err error
	if before != nil {
		beforeJSON, err = json.Marshal(before)
		if err != nil {
			return err
		}
	}
	if after != nil {
		afterJSON, err = json.Marshal(after)
		if err != nil {
			return err
		}
	}
	var actorEmail *string
	if actorID != "" {
		var em string
		if qErr := pool.QueryRow(ctx, `SELECT email FROM app_user WHERE id = $1`, actorID).Scan(&em); qErr == nil {
			actorEmail = &em
		}
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, actor_email, action, entity, entity_id, branch_id, before, after, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, shared.NewID("aud"), strPtr(actorID), actorEmail, action, entity, entityID, branchID, beforeJSON, afterJSON, strPtr(reason))
	return err
}
