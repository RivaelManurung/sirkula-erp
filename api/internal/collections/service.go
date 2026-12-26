package collections

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// Service provides F5 AR collection (SAL-19), SMTP email settings (ADM-15),
// and document email outbox (DOC-07) operations.
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a new f5comm Service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func requireActor(actor *auth.Actor) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if !actor.Active {
		return shared.Forbidden("Akun Anda sedang dinonaktifkan.")
	}
	return nil
}

func checkBranchAccess(actor *auth.Actor, branchID string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	if branchID != "" && !actor.HasBranch(branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	return nil
}

func strPtr(s string) *string {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return &t
}

func parseDate(raw string) (time.Time, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return time.Time{}, shared.BadRequest("tanggal wajib diisi (YYYY-MM-DD)")
	}
	parsed, err := time.Parse("2006-01-02", t)
	if err != nil {
		return time.Time{}, shared.BadRequest("format tanggal harus YYYY-MM-DD")
	}
	return parsed, nil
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

func (s *Service) resolveBranchScope(ctx context.Context, actor *auth.Actor, requested string) ([]string, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	requested = strings.TrimSpace(requested)
	if requested != "" {
		if !actor.HasBranch(requested) {
			return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		return []string{requested}, nil
	}
	if len(actor.BranchIDs) == 0 {
		return []string{}, nil
	}
	return actor.BranchIDs, nil
}
