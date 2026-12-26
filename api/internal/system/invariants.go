package system

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type InvariantCheckResult struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type InvariantReport struct {
	OK     bool                   `json:"ok"`
	Checks []InvariantCheckResult `json:"checks"`
}

// RunF0Invariants verifies INV-T08, INV-T09, INV-T10, and INV-T12 on real Postgres.
func RunF0Invariants(ctx context.Context, pool *pgxpool.Pool) (*InvariantReport, error) {
	checks := []InvariantCheckResult{}
	allOK := true

	// INV-T08: draft/pending/approved => 0 ledger rows; posted => 1 post row; cancelled => post + reverse net zero.
	var invT08Bad int
	err := pool.QueryRow(ctx, `
		SELECT count(*) FROM (
			SELECT d.id
			FROM doc_record d
			LEFT JOIN doc_ledger_event e ON e.doc_id = d.id
			GROUP BY d.id, d.status
			HAVING
				(d.status IN ('draft', 'pending_approval', 'approved') AND count(e.id) <> 0)
				OR (d.status = 'posted' AND count(e.id) FILTER (WHERE e.purpose = 'post') <> 1)
				OR (d.status = 'posted' AND count(e.id) FILTER (WHERE e.purpose = 'reverse') <> 0)
				OR (d.status = 'cancelled' AND count(e.id) FILTER (WHERE e.purpose = 'post') <> 1)
				OR (d.status = 'cancelled' AND count(e.id) FILTER (WHERE e.purpose = 'reverse') <> 1)
				OR (d.status = 'cancelled' AND COALESCE(sum(CASE WHEN e.purpose = 'post' THEN e.debit ELSE -e.debit END), 0) <> 0)
		) bad
	`).Scan(&invT08Bad)
	if err != nil {
		return nil, err
	}
	ok08 := invT08Bad == 0
	if !ok08 {
		allOK = false
	}
	checks = append(checks, InvariantCheckResult{
		ID:     "INV-T08",
		OK:     ok08,
		Detail: fmt.Sprintf("Pelanggaran status vs ledger dokumen: %d", invT08Bad),
	})

	// INV-T09: No ledger event created after its accounting period was locked (ignoring reopened periods).
	var invT09Bad int
	err = pool.QueryRow(ctx, `
		SELECT count(*)
		FROM doc_ledger_event e
		JOIN accounting_period p ON p.id = e.period_id
		WHERE p.status = 'locked'
		  AND p.locked_at IS NOT NULL
		  AND e.created_at > p.locked_at
		  AND (p.reopened_at IS NULL OR e.created_at > p.reopened_at)
	`).Scan(&invT09Bad)
	if err != nil {
		return nil, err
	}
	ok09 := invT09Bad == 0
	if !ok09 {
		allOK = false
	}
	checks = append(checks, InvariantCheckResult{
		ID:     "INV-T09",
		OK:     ok09,
		Detail: fmt.Sprintf("Entri dibuat setelah periode dikunci: %d", invT09Bad),
	})

	// INV-T10: Append-only triggers exist on audit_log and doc_ledger_event.
	var trgCount int
	err = pool.QueryRow(ctx, `
		SELECT count(*)
		FROM pg_trigger t
		JOIN pg_class c ON c.oid = t.tgrelid
		WHERE c.relname IN ('audit_log', 'doc_ledger_event')
		  AND t.tgname IN ('trg_audit_log_append_only', 'trg_doc_ledger_event_append_only')
		  AND NOT t.tgisinternal
	`).Scan(&trgCount)
	if err != nil {
		return nil, err
	}
	ok10 := trgCount == 2
	if !ok10 {
		allOK = false
	}
	checks = append(checks, InvariantCheckResult{
		ID:     "INV-T10",
		OK:     ok10,
		Detail: fmt.Sprintf("Trigger append-only aktif: %d/2", trgCount),
	})

	// INV-T12: Every doc_record (all statuses) has at least one audit log entry,
	// and every doc_ledger_event has a matching post/cancel audit log entry.
	var invT12DocBad int
	err = pool.QueryRow(ctx, `
		SELECT count(*)
		FROM doc_record d
		WHERE NOT EXISTS (
			SELECT 1 FROM audit_log a
			WHERE a.entity = 'doc_record' AND a.entity_id = d.id
		)
	`).Scan(&invT12DocBad)
	if err != nil {
		return nil, err
	}
	var invT12LedgerBad int
	err = pool.QueryRow(ctx, `
		SELECT count(*)
		FROM doc_ledger_event e
		WHERE NOT EXISTS (
			SELECT 1 FROM audit_log a
			WHERE a.entity = 'doc_record'
			  AND a.entity_id = e.doc_id
			  AND a.action = CASE WHEN e.purpose = 'post' THEN 'doc_post' ELSE 'doc_cancel' END
		)
	`).Scan(&invT12LedgerBad)
	if err != nil {
		return nil, err
	}
	invT12Bad := invT12DocBad + invT12LedgerBad
	ok12 := invT12Bad == 0
	if !ok12 {
		allOK = false
	}
	checks = append(checks, InvariantCheckResult{
		ID:     "INV-T12",
		OK:     ok12,
		Detail: fmt.Sprintf("Dokumen tanpa jejak audit: %d, ledger event tanpa audit post/cancel: %d", invT12DocBad, invT12LedgerBad),
	})

	return &InvariantReport{OK: allOK, Checks: checks}, nil
}
