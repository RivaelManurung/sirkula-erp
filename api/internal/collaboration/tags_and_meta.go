package collaboration

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
)

// DocTag represents a reusable tag label.
type DocTag struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Color      *string   `json:"color,omitempty"`
	UsageCount int       `json:"usageCount,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// DocTagLink represents a tag assigned to one record.
type DocTagLink struct {
	ID        string    `json:"id"`
	LinkID    string    `json:"linkId"`
	Name      string    `json:"name"`
	Color     *string   `json:"color,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// CreateTagInput creates or fetches a tag by case-insensitive name.
type CreateTagInput struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// AssignTagInput assigns a tag to one or more documents.
type AssignTagInput struct {
	Entity    string   `json:"entity"`
	EntityID  string   `json:"entityId"`
	EntityIDs []string `json:"entityIds"`
	TagID     string   `json:"tagId"`
	TagName   string   `json:"tagName"`
	Color     string   `json:"color"`
}

// AssignTagResult is returned by POST /api/tags/assign.
type AssignTagResult struct {
	Tag      DocTag `json:"tag"`
	Assigned int    `json:"assigned"`
}

// DocMetaTag is a compact tag reference inside DocMeta.
type DocMetaTag struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Color *string `json:"color,omitempty"`
}

// DocMeta summarizes list-row badges for one document.
type DocMeta struct {
	CommentCount    int          `json:"commentCount"`
	AttachmentCount int          `json:"attachmentCount"`
	AssignmentCount int          `json:"assignmentCount"`
	Tags            []DocMetaTag `json:"tags"`
	UpdatedAt       *time.Time   `json:"updatedAt,omitempty"`
}

func (s *Service) ListTags(ctx context.Context, actor *auth.Actor, q, entity string) ([]DocTag, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	q = strings.TrimSpace(q)
	entity = strings.TrimSpace(entity)
	pattern := "%" + q + "%"

	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.name, t.color, t.created_at,
		       COUNT(l.id) FILTER (WHERE $2 = '' OR l.entity = $2)::int AS usage_count
		FROM doc_tag t
		LEFT JOIN doc_tag_link l ON l.tag_id = t.id
		WHERE ($1 = '' OR t.name ILIKE $3)
		GROUP BY t.id, t.name, t.color, t.created_at
		ORDER BY usage_count DESC, lower(t.name) ASC
		LIMIT 200
	`, q, entity, pattern)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar tag.", err)
	}
	defer rows.Close()

	out := []DocTag{}
	for rows.Next() {
		var t DocTag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt, &t.UsageCount); err != nil {
			return nil, shared.Internal("Gagal memindai tag.", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Service) CreateOrGetTag(ctx context.Context, actor *auth.Actor, in CreateTagInput) (*DocTag, bool, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, false, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 40 {
		return nil, false, shared.BadRequest("Nama tag wajib diisi (maksimal 40 karakter).")
	}
	color := strPtr(in.Color)

	var existing DocTag
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, color, created_at FROM doc_tag WHERE lower(name) = lower($1)
	`, name).Scan(&existing.ID, &existing.Name, &existing.Color, &existing.CreatedAt)
	if err == nil {
		return &existing, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, shared.Internal("Gagal memeriksa tag.", err)
	}

	id := shared.NewID("tag")
	var created DocTag
	err = s.pool.QueryRow(ctx, `
		INSERT INTO doc_tag (id, name, color, created_by)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, color, created_at
	`, id, name, color, actor.ID).Scan(&created.ID, &created.Name, &created.Color, &created.CreatedAt)
	if err != nil {
		// Handle concurrent create gracefully
		if qErr := s.pool.QueryRow(ctx, `SELECT id, name, color, created_at FROM doc_tag WHERE lower(name) = lower($1)`, name).
			Scan(&existing.ID, &existing.Name, &existing.Color, &existing.CreatedAt); qErr == nil {
			return &existing, false, nil
		}
		return nil, false, shared.Internal("Gagal membuat tag.", err)
	}
	return &created, true, nil
}

func (s *Service) ListTagAssignments(ctx context.Context, actor *auth.Actor, entity, entityID string) ([]DocTagLink, error) {
	if _, err := platform.AuthorizeEntity(ctx, s.pool, actor, entity, entityID, false); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, l.id, t.name, t.color, l.created_at
		FROM doc_tag_link l
		JOIN doc_tag t ON t.id = l.tag_id
		WHERE l.entity = $1 AND l.entity_id = $2
		ORDER BY lower(t.name) ASC
	`, strings.TrimSpace(entity), strings.TrimSpace(entityID))
	if err != nil {
		return nil, shared.Internal("Gagal membaca tag dokumen.", err)
	}
	defer rows.Close()

	out := []DocTagLink{}
	for rows.Next() {
		var item DocTagLink
		if err := rows.Scan(&item.ID, &item.LinkID, &item.Name, &item.Color, &item.CreatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai tag dokumen.", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) AssignTag(ctx context.Context, actor *auth.Actor, in AssignTagInput) (*AssignTagResult, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	entity := strings.TrimSpace(in.Entity)
	ids := make([]string, 0, len(in.EntityIDs)+1)
	seen := map[string]bool{}
	for _, raw := range append(append([]string{}, in.EntityIDs...), in.EntityID) {
		id := strings.TrimSpace(raw)
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if entity == "" || len(ids) == 0 {
		return nil, shared.BadRequest("entity dan entityId/entityIds wajib diisi.")
	}
	if len(ids) > 100 {
		return nil, shared.BadRequest("Maksimal 100 dokumen per permintaan penandaan.")
	}

	// Verify access for every target record before modifying anything.
	branchByID := make(map[string]*string, len(ids))
	for _, id := range ids {
		acc, err := platform.AuthorizeEntity(ctx, s.pool, actor, entity, id, false)
		if err != nil {
			return nil, err
		}
		if len(acc.BranchIDs) > 0 {
			b := acc.BranchIDs[0]
			branchByID[id] = &b
		}
	}

	var tag *DocTag
	if strings.TrimSpace(in.TagID) != "" {
		var t DocTag
		err := s.pool.QueryRow(ctx, `SELECT id, name, color, created_at FROM doc_tag WHERE id = $1`, strings.TrimSpace(in.TagID)).
			Scan(&t.ID, &t.Name, &t.Color, &t.CreatedAt)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.NotFound("Tag tidak ditemukan.")
			}
			return nil, shared.Internal("Gagal membaca tag.", err)
		}
		tag = &t
	} else {
		var err error
		tag, _, err = s.CreateOrGetTag(ctx, actor, CreateTagInput{Name: in.TagName, Color: in.Color})
		if err != nil {
			return nil, err
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi tag.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	assigned := 0
	for _, id := range ids {
		cmd, err := tx.Exec(ctx, `
			INSERT INTO doc_tag_link (id, tag_id, entity, entity_id, branch_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (tag_id, entity, entity_id) DO NOTHING
		`, shared.NewID("tgl"), tag.ID, entity, id, branchByID[id], actor.ID)
		if err != nil {
			return nil, shared.Internal("Gagal memasang tag.", err)
		}
		if cmd.RowsAffected() > 0 {
			assigned++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi tag.", err)
	}
	return &AssignTagResult{Tag: *tag, Assigned: assigned}, nil
}

func (s *Service) UnassignTag(ctx context.Context, actor *auth.Actor, entity, entityID, tagID string) error {
	if _, err := platform.AuthorizeEntity(ctx, s.pool, actor, entity, entityID, false); err != nil {
		return err
	}
	tagID = strings.TrimSpace(tagID)
	if tagID == "" {
		return shared.BadRequest("tagId wajib diisi.")
	}
	_, err := s.pool.Exec(ctx, `
		DELETE FROM doc_tag_link WHERE entity = $1 AND entity_id = $2 AND tag_id = $3
	`, strings.TrimSpace(entity), strings.TrimSpace(entityID), tagID)
	if err != nil {
		return shared.Internal("Gagal melepas tag.", err)
	}
	return nil
}

// GetDocMeta returns comment/attachment/assignment counts and tags for a batch of accessible records.
// IDs that do not exist or fail authorization are silently omitted.
func (s *Service) GetDocMeta(ctx context.Context, actor *auth.Actor, entity string, ids []string) (map[string]DocMeta, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	entity = strings.TrimSpace(entity)
	if entity == "" {
		return nil, shared.BadRequest("entity wajib diisi.")
	}
	cleanIDs := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id != "" && !seen[id] {
			seen[id] = true
			cleanIDs = append(cleanIDs, id)
		}
	}
	if len(cleanIDs) > 200 {
		return nil, shared.BadRequest("Maksimal 200 ID per permintaan.")
	}

	out := make(map[string]DocMeta, len(cleanIDs))
	allowed := make([]string, 0, len(cleanIDs))
	for _, id := range cleanIDs {
		if _, err := platform.AuthorizeEntity(ctx, s.pool, actor, entity, id, false); err == nil {
			allowed = append(allowed, id)
			out[id] = DocMeta{Tags: []DocMetaTag{}}
		}
	}
	if len(allowed) == 0 {
		return out, nil
	}

	// Comments count + latest activity timestamp
	cRows, err := s.pool.Query(ctx, `
		SELECT entity_id, COUNT(*)::int, MAX(created_at)
		FROM doc_comment
		WHERE entity = $1 AND entity_id = ANY($2::text[])
		GROUP BY entity_id
	`, entity, allowed)
	if err == nil {
		for cRows.Next() {
			var id string
			var cnt int
			var maxAt time.Time
			if err := cRows.Scan(&id, &cnt, &maxAt); err == nil {
				m := out[id]
				m.CommentCount = cnt
				if m.UpdatedAt == nil || maxAt.After(*m.UpdatedAt) {
					t := maxAt
					m.UpdatedAt = &t
				}
				out[id] = m
			}
		}
		cRows.Close()
	}

	// Attachments count
	aRows, err := s.pool.Query(ctx, `
		SELECT entity_id, COUNT(*)::int
		FROM attachment
		WHERE entity = $1 AND entity_id = ANY($2::text[])
		GROUP BY entity_id
	`, entity, allowed)
	if err == nil {
		for aRows.Next() {
			var id string
			var cnt int
			if err := aRows.Scan(&id, &cnt); err == nil {
				m := out[id]
				m.AttachmentCount = cnt
				out[id] = m
			}
		}
		aRows.Close()
	}

	// Open assignments count
	asRows, err := s.pool.Query(ctx, `
		SELECT entity_id, COUNT(*)::int
		FROM doc_assignment
		WHERE entity = $1 AND entity_id = ANY($2::text[]) AND status IN ('open', 'in_progress')
		GROUP BY entity_id
	`, entity, allowed)
	if err == nil {
		for asRows.Next() {
			var id string
			var cnt int
			if err := asRows.Scan(&id, &cnt); err == nil {
				m := out[id]
				m.AssignmentCount = cnt
				out[id] = m
			}
		}
		asRows.Close()
	}

	// Tags
	tRows, err := s.pool.Query(ctx, `
		SELECT l.entity_id, t.id, t.name, t.color
		FROM doc_tag_link l
		JOIN doc_tag t ON t.id = l.tag_id
		WHERE l.entity = $1 AND l.entity_id = ANY($2::text[])
		ORDER BY lower(t.name) ASC
	`, entity, allowed)
	if err == nil {
		for tRows.Next() {
			var eid string
			var tg DocMetaTag
			if err := tRows.Scan(&eid, &tg.ID, &tg.Name, &tg.Color); err == nil {
				m := out[eid]
				m.Tags = append(m.Tags, tg)
				out[eid] = m
			}
		}
		tRows.Close()
	}

	return out, nil
}
