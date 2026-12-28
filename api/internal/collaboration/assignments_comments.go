package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

var validAssignmentStatuses = map[string]bool{
	"open":        true,
	"in_progress": true,
	"done":        true,
	"cancelled":   true,
}

// Assignment represents a document assignment / task (ADM-28).
type Assignment struct {
	ID           string    `json:"id"`
	Entity       string    `json:"entity"`
	EntityID     string    `json:"entityId"`
	BranchID     string    `json:"branchId"`
	AssigneeID   string    `json:"assigneeId"`
	AssigneeName string    `json:"assigneeName,omitempty"`
	AssignedBy   string    `json:"assignedBy"`
	AssignerName string    `json:"assignedByName,omitempty"`
	DueDate      *string   `json:"dueDate"`
	Status       string    `json:"status"`
	Notes        *string   `json:"notes"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// AssignmentFilter filters document assignments.
type AssignmentFilter struct {
	UserID    string
	Scope     string // "mine" or "all"
	Entity    string
	EntityID  string
	Status    string
	BranchIDs []string
}

// CreateAssignmentInput creates a new document assignment.
type CreateAssignmentInput struct {
	Entity     string `json:"entity"`
	EntityID   string `json:"entityId"`
	BranchID   string `json:"branchId"`
	AssigneeID string `json:"assigneeId"`
	DueDate    string `json:"dueDate"`
	Notes      string `json:"notes"`
}

// UpdateAssignmentInput updates an existing document assignment.
type UpdateAssignmentInput struct {
	Status  string  `json:"status"`
	DueDate *string `json:"dueDate"`
	Notes   *string `json:"notes"`
}

// TimelineEntry merges a doc_comment or audit_log row (DOC-04).
type TimelineEntry struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"` // "comment" | "activity"
	Entity    string          `json:"entity"`
	EntityID  string          `json:"entityId"`
	BranchID  *string         `json:"branchId,omitempty"`
	ActorID   *string         `json:"actorId,omitempty"`
	ActorName string          `json:"actorName,omitempty"`
	Action    string          `json:"action,omitempty"`
	Body      string          `json:"body,omitempty"`
	Before    json.RawMessage `json:"before,omitempty"`
	After     json.RawMessage `json:"after,omitempty"`
	Reason    *string         `json:"reason,omitempty"`
	At        time.Time       `json:"at"`
}

// CreateCommentInput creates a comment on a document.
type CreateCommentInput struct {
	Entity   string `json:"entity"`
	EntityID string `json:"entityId"`
	BranchID string `json:"branchId"`
	Body     string `json:"body"`
}

// ListAssignments returns document assignments matching filter.
func (s *Service) ListAssignments(ctx context.Context, filter AssignmentFilter) ([]Assignment, error) {
	scope := strings.ToLower(strings.TrimSpace(filter.Scope))
	if scope == "" {
		scope = "mine"
	}
	if scope == "mine" && strings.TrimSpace(filter.UserID) == "" {
		return nil, shared.Unauthenticated("Pengguna tidak terautentikasi.")
	}
	if len(filter.BranchIDs) == 0 {
		return []Assignment{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.entity, a.entity_id, a.branch_id,
		       a.assignee_id, COALESCE(u1.name, a.assignee_id),
		       a.assigned_by, COALESCE(u2.name, a.assigned_by),
		       a.due_date, a.status, a.notes, a.created_at, a.updated_at
		FROM doc_assignment a
		LEFT JOIN app_user u1 ON u1.id = a.assignee_id
		LEFT JOIN app_user u2 ON u2.id = a.assigned_by
		WHERE a.branch_id = ANY($1::text[])
		  AND ($2 <> 'mine' OR a.assignee_id = $3)
		  AND ($4 = '' OR a.entity = $4)
		  AND ($5 = '' OR a.entity_id = $5)
		  AND ($6 = '' OR a.status = $6)
		ORDER BY (a.due_date IS NULL) ASC, a.due_date ASC, a.created_at DESC
	`, filter.BranchIDs, scope, strings.TrimSpace(filter.UserID),
		strings.TrimSpace(filter.Entity), strings.TrimSpace(filter.EntityID), strings.TrimSpace(filter.Status))
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar penugasan.", err)
	}
	defer rows.Close()

	out := []Assignment{}
	for rows.Next() {
		var a Assignment
		var due *time.Time
		if err := rows.Scan(
			&a.ID, &a.Entity, &a.EntityID, &a.BranchID,
			&a.AssigneeID, &a.AssigneeName,
			&a.AssignedBy, &a.AssignerName,
			&due, &a.Status, &a.Notes, &a.CreatedAt, &a.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai penugasan.", err)
		}
		a.DueDate = formatDatePtr(due)
		out = append(out, a)
	}
	return out, rows.Err()
}

// CreateAssignment creates a new document assignment and records audit log.
func (s *Service) CreateAssignment(ctx context.Context, actorID string, input CreateAssignmentInput) (*Assignment, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return nil, shared.Unauthenticated("Pengguna tidak terautentikasi.")
	}
	entity := strings.TrimSpace(input.Entity)
	entityID := strings.TrimSpace(input.EntityID)
	branchID := strings.TrimSpace(input.BranchID)
	assigneeID := strings.TrimSpace(input.AssigneeID)
	if entity == "" || entityID == "" || branchID == "" || assigneeID == "" {
		return nil, shared.BadRequest("Entitas, dokumen, cabang, dan penanggung jawab wajib diisi.")
	}
	dueDate, err := parseOptionalDate(input.DueDate)
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM app_user WHERE id = $1 AND active = true)`, assigneeID).Scan(&exists); err != nil {
		return nil, shared.Internal("Gagal memeriksa penerima tugas.", err)
	}
	if !exists {
		return nil, shared.BadRequest("Pengguna penerima tugas tidak ditemukan atau tidak aktif.")
	}

	id := shared.NewID("asgn")
	if _, err := tx.Exec(ctx, `
		INSERT INTO doc_assignment (id, entity, entity_id, branch_id, assignee_id, assigned_by, due_date, status, notes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'open', $8)
	`, id, entity, entityID, branchID, assigneeID, actorID, dueDate, strPtr(input.Notes)); err != nil {
		return nil, shared.Internal("Gagal membuat penugasan.", err)
	}

	out, err := scanAssignmentTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca penugasan.", err)
	}
	if err := writeAuditTx(ctx, tx, actorID, "create", "doc_assignment", &id, &branchID, nil, out, ""); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return out, nil
}

// UpdateAssignment updates status, dueDate, or notes of a document assignment.
func (s *Service) UpdateAssignment(ctx context.Context, actor *auth.Actor, id string, input UpdateAssignmentInput) (*Assignment, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	actorID := actor.ID
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID penugasan wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := scanAssignmentTx(ctx, tx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Penugasan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca penugasan.", err)
	}
	if err := auth.Authorize(actor, "", before.BranchID); err != nil {
		return nil, err
	}
	if actorID != before.AssigneeID && actorID != before.AssignedBy && !actor.HasPermission("admin_settings:create") {
		return nil, shared.Forbidden("Hanya penerima atau pemberi tugas yang dapat mengubah penugasan ini.")
	}

	newStatus := before.Status
	if strings.TrimSpace(input.Status) != "" {
		sVal := strings.ToLower(strings.TrimSpace(input.Status))
		if !validAssignmentStatuses[sVal] {
			return nil, shared.BadRequest("Status penugasan tidak valid.")
		}
		newStatus = sVal
	}

	var newDue *time.Time
	if before.DueDate != nil {
		parsed, pErr := parseOptionalDate(*before.DueDate)
		if pErr == nil {
			newDue = parsed
		}
	}
	if input.DueDate != nil {
		parsed, pErr := parseOptionalDate(*input.DueDate)
		if pErr != nil {
			return nil, pErr
		}
		newDue = parsed
	}

	newNotes := before.Notes
	if input.Notes != nil {
		newNotes = strPtr(*input.Notes)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE doc_assignment
		SET status = $2, due_date = $3, notes = $4, updated_at = now()
		WHERE id = $1
	`, id, newStatus, newDue, newNotes); err != nil {
		return nil, shared.Internal("Gagal memperbarui penugasan.", err)
	}

	out, err := scanAssignmentTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca penugasan.", err)
	}
	if err := writeAuditTx(ctx, tx, actorID, "update", "doc_assignment", &id, &out.BranchID, before, out, ""); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return out, nil
}

func scanAssignmentTx(ctx context.Context, tx pgx.Tx, id string) (*Assignment, error) {
	var a Assignment
	var due *time.Time
	err := tx.QueryRow(ctx, `
		SELECT a.id, a.entity, a.entity_id, a.branch_id,
		       a.assignee_id, COALESCE(u1.name, a.assignee_id),
		       a.assigned_by, COALESCE(u2.name, a.assigned_by),
		       a.due_date, a.status, a.notes, a.created_at, a.updated_at
		FROM doc_assignment a
		LEFT JOIN app_user u1 ON u1.id = a.assignee_id
		LEFT JOIN app_user u2 ON u2.id = a.assigned_by
		WHERE a.id = $1
	`, id).Scan(
		&a.ID, &a.Entity, &a.EntityID, &a.BranchID,
		&a.AssigneeID, &a.AssigneeName,
		&a.AssignedBy, &a.AssignerName,
		&due, &a.Status, &a.Notes, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	a.DueDate = formatDatePtr(due)
	return &a, nil
}

// ListTimeline merges doc_comment and audit_log rows for a document, ordered by timestamp ascending.
func (s *Service) ListTimeline(ctx context.Context, entity, entityID string) ([]TimelineEntry, error) {
	entity = strings.TrimSpace(entity)
	entityID = strings.TrimSpace(entityID)
	if entity == "" || entityID == "" {
		return nil, shared.BadRequest("Entitas dan dokumen wajib diisi.")
	}

	out := []TimelineEntry{}

	cRows, err := s.pool.Query(ctx, `
		SELECT c.id, c.entity, c.entity_id, c.branch_id, c.author_id,
		       COALESCE(u.name, c.author_id), c.body, c.created_at
		FROM doc_comment c
		LEFT JOIN app_user u ON u.id = c.author_id
		WHERE c.entity = $1 AND c.entity_id = $2
		ORDER BY c.created_at ASC
	`, entity, entityID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca komentar dokumen.", err)
	}
	for cRows.Next() {
		var e TimelineEntry
		var authorID string
		if err := cRows.Scan(&e.ID, &e.Entity, &e.EntityID, &e.BranchID, &authorID, &e.ActorName, &e.Body, &e.At); err != nil {
			cRows.Close()
			return nil, shared.Internal("Gagal memindai komentar dokumen.", err)
		}
		e.Kind = "comment"
		e.ActorID = &authorID
		out = append(out, e)
	}
	cRows.Close()
	if err := cRows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca komentar dokumen.", err)
	}

	aRows, err := s.pool.Query(ctx, `
		SELECT a.id, a.entity, COALESCE(a.entity_id, ''), a.branch_id, a.actor_id,
		       COALESCE(u.name, a.actor_email, a.actor_id, ''), a.action,
		       a.before, a.after, a.reason, a.at
		FROM audit_log a
		LEFT JOIN app_user u ON u.id = a.actor_id
		WHERE a.entity = $1 AND a.entity_id = $2
		ORDER BY a.at ASC
	`, entity, entityID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca riwayat aktivitas.", err)
	}
	for aRows.Next() {
		var e TimelineEntry
		if err := aRows.Scan(
			&e.ID, &e.Entity, &e.EntityID, &e.BranchID, &e.ActorID,
			&e.ActorName, &e.Action, &e.Before, &e.After, &e.Reason, &e.At,
		); err != nil {
			aRows.Close()
			return nil, shared.Internal("Gagal memindai riwayat aktivitas.", err)
		}
		e.Kind = "activity"
		e.Before = shared.RedactJSON(e.Before)
		e.After = shared.RedactJSON(e.After)
		out = append(out, e)
	}
	aRows.Close()
	if err := aRows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca riwayat aktivitas.", err)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At.Equal(out[j].At) {
			return out[i].ID < out[j].ID
		}
		return out[i].At.Before(out[j].At)
	})
	return out, nil
}

// CreateComment adds a comment to a document timeline.
func (s *Service) CreateComment(ctx context.Context, actorID string, input CreateCommentInput) (*TimelineEntry, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return nil, shared.Unauthenticated("Pengguna tidak terautentikasi.")
	}
	entity := strings.TrimSpace(input.Entity)
	entityID := strings.TrimSpace(input.EntityID)
	body := strings.TrimSpace(input.Body)
	if entity == "" || entityID == "" || body == "" {
		return nil, shared.BadRequest("Entitas, dokumen, dan isi komentar wajib diisi.")
	}
	branchID := strPtr(input.BranchID)

	id := shared.NewID("cmt")
	var createdAt time.Time
	if err := s.pool.QueryRow(ctx, `
		INSERT INTO doc_comment (id, entity, entity_id, branch_id, author_id, body)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at
	`, id, entity, entityID, branchID, actorID, body).Scan(&createdAt); err != nil {
		return nil, shared.Internal("Gagal menyimpan komentar.", err)
	}

	var authorName string
	_ = s.pool.QueryRow(ctx, `SELECT name FROM app_user WHERE id = $1`, actorID).Scan(&authorName)
	if authorName == "" {
		authorName = actorID
	}

	return &TimelineEntry{
		ID:        id,
		Kind:      "comment",
		Entity:    entity,
		EntityID:  entityID,
		BranchID:  branchID,
		ActorID:   &actorID,
		ActorName: authorName,
		Body:      body,
		At:        createdAt,
	}, nil
}
