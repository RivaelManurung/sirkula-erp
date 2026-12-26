package fulfillment

import (
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// Service implements F5 fulfillment features: ATP (SAL-16), Picking/Packing (SAL-17),
// Shipments (SAL-18), Mobile Warehouse Ops (INV-13), and Barcode/Location Labels (INV-14).
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a new f5fulfill Service backed by the given connection pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func requireBranchAccess(actor *auth.Actor, branchID string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if !actor.Active {
		return shared.Forbidden("Akun Anda sedang dinonaktifkan.")
	}
	bid := strings.TrimSpace(branchID)
	if bid == "" {
		return nil
	}
	if !actor.HasBranch(bid) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	return nil
}

func actorBranchIDs(actor *auth.Actor) []string {
	if actor == nil || len(actor.BranchIDs) == 0 {
		return []string{}
	}
	return actor.BranchIDs
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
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

func escHTML(s string) string {
	return html.EscapeString(s)
}

func normalizeLimitOffset(limit, offset int) (int, int) {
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

// renderBarcodeSVG generates a clean deterministic inline SVG barcode from a string code.
// It uses a pseudo-Code128 visual bar pattern with quiet zones and is completely XSS-safe.
func renderBarcodeSVG(code string, width, height int) string {
	if width <= 0 {
		width = 200
	}
	if height <= 0 {
		height = 48
	}
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		trimmed = "0"
	}

	// Build binary module sequence: start guard + encoded bytes + stop guard.
	var bits []bool
	appendPattern := func(pattern ...bool) {
		bits = append(bits, pattern...)
	}
	// Start guard: 101100
	appendPattern(true, false, true, true, false, false)
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		// 8-module deterministic bar representation per character
		for bit := 7; bit >= 0; bit-- {
			bits = append(bits, ((c>>bit)&1) == 1)
		}
		// Inter-character separator
		bits = append(bits, false)
	}
	// Stop guard: 1100101
	appendPattern(true, true, false, false, true, false, true)

	quiet := 8
	totalModules := len(bits) + quiet*2

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-label="%s">`,
		totalModules, height, width, height, escHTML("Barcode "+trimmed))
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%d" height="%d" fill="#ffffff"/>`, totalModules, height)
	for i, on := range bits {
		if on {
			fmt.Fprintf(&b, `<rect x="%d" y="0" width="1" height="%d" fill="#111827"/>`, quiet+i, height)
		}
	}
	b.WriteString(`</svg>`)
	return b.String()
}
