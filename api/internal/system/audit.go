package system

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

type AuditMeta struct {
	RequestID string
	IP        string
}

type AuditEntry struct {
	ID         string               `json:"id"`
	At         time.Time            `json:"at"`
	ActorID    *string              `json:"actorId"`
	ActorEmail *string              `json:"actorEmail"`
	ActorName  *string              `json:"actorName,omitempty"`
	Action     string               `json:"action"`
	Entity     string               `json:"entity"`
	EntityID   *string              `json:"entityId"`
	BranchID   *string              `json:"branchId"`
	Before     json.RawMessage      `json:"before"`
	After      json.RawMessage      `json:"after"`
	Changes    []shared.AuditChange `json:"changes,omitempty"`
	Reason     *string              `json:"reason"`
	RequestID  *string              `json:"requestId"`
	IP         *string              `json:"ip"`
}

func marshalRedacted(v any) []byte {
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

func WriteAuditTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, action, entity string, entityID, branchID *string, before, after any, reason string, meta AuditMeta) error {
	var actorID, actorEmail *string
	if actor != nil {
		id := actor.ID
		em := actor.Email
		actorID = &id
		actorEmail = &em
	}
	var reasonPtr *string
	if reason != "" {
		reasonPtr = &reason
	}
	var reqPtr, ipPtr *string
	if meta.RequestID != "" {
		reqPtr = &meta.RequestID
	}
	if meta.IP != "" {
		ipPtr = &meta.IP
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, actor_email, action, entity, entity_id, branch_id, before, after, reason, request_id, ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, shared.NewID("aud"), actorID, actorEmail, action, entity, entityID, branchID, marshalRedacted(before), marshalRedacted(after), reasonPtr, reqPtr, ipPtr)
	return err
}

func WriteAuditPool(ctx context.Context, pool *pgxpool.Pool, actor *auth.Actor, action, entity string, entityID, branchID *string, before, after any, reason string, meta AuditMeta) error {
	var actorID, actorEmail *string
	if actor != nil {
		id := actor.ID
		em := actor.Email
		actorID = &id
		actorEmail = &em
	}
	var reasonPtr *string
	if reason != "" {
		reasonPtr = &reason
	}
	var reqPtr, ipPtr *string
	if meta.RequestID != "" {
		reqPtr = &meta.RequestID
	}
	if meta.IP != "" {
		ipPtr = &meta.IP
	}
	_, err := pool.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, actor_email, action, entity, entity_id, branch_id, before, after, reason, request_id, ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, shared.NewID("aud"), actorID, actorEmail, action, entity, entityID, branchID, marshalRedacted(before), marshalRedacted(after), reasonPtr, reqPtr, ipPtr)
	return err
}

type AuditFilter struct {
	Entity   string
	EntityID string
	Action   string
	BranchID string
	ActorID  string
	Limit    int
	Offset   int
}

func buildAuditWhere(actor *auth.Actor, f AuditFilter) (string, []any, int) {
	where := `WHERE (branch_id IS NULL OR branch_id = ANY($1))`
	args := []any{actor.BranchIDs}
	idx := 2

	if f.Entity != "" {
		where += fmt.Sprintf(" AND entity = $%d", idx)
		args = append(args, f.Entity)
		idx++
	}
	if f.EntityID != "" {
		where += fmt.Sprintf(" AND entity_id = $%d", idx)
		args = append(args, f.EntityID)
		idx++
	}
	if f.Action != "" {
		where += fmt.Sprintf(" AND action = $%d", idx)
		args = append(args, f.Action)
		idx++
	}
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.ActorID != "" {
		where += fmt.Sprintf(" AND actor_id = $%d", idx)
		args = append(args, f.ActorID)
		idx++
	}
	return where, args, idx
}

func (s *Service) ListAuditLogs(ctx context.Context, actor *auth.Actor, f AuditFilter) ([]AuditEntry, int, error) {
	if err := auth.Authorize(actor, "audit_log:view", f.BranchID); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	where, args, idx := buildAuditWhere(actor, f)

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM audit_log "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung audit log.", err)
	}

	args = append(args, limit, offset)
	query := fmt.Sprintf(`
		SELECT id, at, actor_id, actor_email, action, entity, entity_id, branch_id, before, after, reason, request_id, ip
		FROM audit_log
		%s
		ORDER BY at DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca audit log.", err)
	}
	defer rows.Close()

	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.ActorID, &e.ActorEmail, &e.Action, &e.Entity, &e.EntityID, &e.BranchID, &e.Before, &e.After, &e.Reason, &e.RequestID, &e.IP); err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, nil
}

func (s *Service) StreamAuditCSV(ctx context.Context, actor *auth.Actor, f AuditFilter, meta AuditMeta, w io.Writer, beforeWrite func(total int)) (int, error) {
	if err := auth.Authorize(actor, "audit_log:export", f.BranchID); err != nil {
		return 0, err
	}

	where, args, _ := buildAuditWhere(actor, f)

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return 0, shared.Internal("Gagal memulai transaksi ekspor audit log.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var total int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM audit_log "+where, args...).Scan(&total); err != nil {
		return 0, shared.Internal("Gagal menghitung audit log untuk ekspor.", err)
	}

	query := fmt.Sprintf(`
		SELECT id, at, actor_id, actor_email, action, entity, entity_id, branch_id, before, after, reason, request_id, ip
		FROM audit_log
		%s
		ORDER BY at DESC
	`, where)

	rowsDB, err := tx.Query(ctx, query, args...)
	if err != nil {
		return 0, shared.Internal("Gagal membaca audit log untuk ekspor.", err)
	}
	defer rowsDB.Close()

	if beforeWrite != nil {
		beforeWrite(total)
	}

	cw := csv.NewWriter(w)
	headers := []string{"Waktu", "Aktor", "Aksi", "Entitas", "ID Entitas", "Cabang", "Alasan", "IP"}
	safeHeaders := make([]string, len(headers))
	for i, h := range headers {
		safeHeaders[i] = shared.NeutralizeCSVCell(h)
	}
	if err := cw.Write(safeHeaders); err != nil {
		return 0, shared.Internal("Gagal menulis header CSV audit log.", err)
	}

	written := 0
	for rowsDB.Next() {
		var e AuditEntry
		if err := rowsDB.Scan(&e.ID, &e.At, &e.ActorID, &e.ActorEmail, &e.Action, &e.Entity, &e.EntityID, &e.BranchID, &e.Before, &e.After, &e.Reason, &e.RequestID, &e.IP); err != nil {
			return written, shared.Internal("Gagal memindai baris audit log.", err)
		}
		record := []string{
			shared.NeutralizeCSVCell(e.At.UTC().Format(time.RFC3339)),
			shared.NeutralizeCSVCell(derefStr(e.ActorEmail)),
			shared.NeutralizeCSVCell(e.Action),
			shared.NeutralizeCSVCell(e.Entity),
			shared.NeutralizeCSVCell(derefStr(e.EntityID)),
			shared.NeutralizeCSVCell(derefStr(e.BranchID)),
			shared.NeutralizeCSVCell(derefStr(e.Reason)),
			shared.NeutralizeCSVCell(derefStr(e.IP)),
		}
		if err := cw.Write(record); err != nil {
			return written, shared.Internal("Gagal menulis baris CSV audit log.", err)
		}
		written++
		if written%1000 == 0 {
			cw.Flush()
			if err := cw.Error(); err != nil {
				return written, shared.Internal("Gagal melakukan flush CSV audit log.", err)
			}
		}
	}
	if err := rowsDB.Err(); err != nil {
		return written, shared.Internal("Gagal membaca baris audit log.", err)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return written, shared.Internal("Gagal menyelesaikan penulisan CSV audit log.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return written, shared.Internal("Gagal menyelesaikan transaksi baca ekspor audit log.", err)
	}

	if err := WriteAuditPool(ctx, s.pool, actor, "audit_export", "audit_log", nil, strPtrOrNil(f.BranchID), nil, map[string]any{"count": written}, "Ekspor CSV audit log", meta); err != nil {
		return written, shared.Internal("Gagal mencatat audit ekspor.", err)
	}
	return written, nil
}

func (s *Service) ExportAuditCSV(ctx context.Context, actor *auth.Actor, f AuditFilter, meta AuditMeta) ([]byte, int, error) {
	var buf bytes.Buffer
	count, err := s.StreamAuditCSV(ctx, actor, f, meta, &buf, nil)
	if err != nil {
		return nil, count, err
	}
	return buf.Bytes(), count, nil
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
