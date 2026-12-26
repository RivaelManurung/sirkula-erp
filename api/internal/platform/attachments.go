package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type Attachment struct {
	ID         string    `json:"id"`
	Entity     string    `json:"entity"`
	EntityID   string    `json:"entityId"`
	BranchID   *string   `json:"branchId"`
	FileName   string    `json:"fileName"`
	StoredName string    `json:"-"`
	MimeType   string    `json:"mimeType"`
	SizeBytes  int64     `json:"sizeBytes"`
	SHA256     string    `json:"sha256"`
	CreatedBy  string    `json:"createdBy"`
	CreatedAt  time.Time `json:"createdAt"`
}

func normalizeMimeType(raw string) string {
	base := strings.Split(raw, ";")[0]
	return strings.ToLower(strings.TrimSpace(base))
}

func isAllowedMime(mime string, allowed []string) bool {
	norm := normalizeMimeType(mime)
	for _, a := range allowed {
		if norm == normalizeMimeType(a) {
			return true
		}
	}
	return false
}

func (s *Service) resolveSafePath(storedName string) (string, error) {
	baseName := filepath.Base(storedName)
	if baseName == "" || baseName == "." || baseName == ".." || baseName != storedName {
		return "", shared.BadRequest("Nama berkas penyimpanan tidak valid.")
	}
	absDir, err := filepath.Abs(s.uploadDir)
	if err != nil {
		return "", shared.Internal("Gagal menentukan direktori lampiran.", err)
	}
	target := filepath.Join(absDir, baseName)
	cleanTarget := filepath.Clean(target)
	prefix := filepath.Clean(absDir) + string(os.PathSeparator)
	if !strings.HasPrefix(cleanTarget, prefix) {
		return "", shared.BadRequest("Jalur berkas tidak valid.")
	}
	return cleanTarget, nil
}

// authorizeAttachment applies the parent's rules; a branchless parent keeps the upload branch.
func authorizeAttachment(ctx context.Context, q Querier, actor *auth.Actor, entity, entityID string, branchID *string, write bool) error {
	access, err := AuthorizeEntity(ctx, q, actor, entity, entityID, write)
	if err != nil {
		return err
	}
	if len(access.BranchIDs) == 0 && branchID != nil {
		return auth.Authorize(actor, "", *branchID)
	}
	return nil
}

// ListAttachments returns active attachments for an entity scoped to the actor's branches (DOC-01).
func (s *Service) ListAttachments(ctx context.Context, actor *auth.Actor, entity, entityID string) ([]Attachment, error) {
	entity = strings.TrimSpace(entity)
	entityID = strings.TrimSpace(entityID)
	access, err := AuthorizeEntity(ctx, s.pool, actor, entity, entityID, false)
	if err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, entity, entity_id, branch_id, file_name, stored_name, mime_type, size_bytes, sha256, created_by, created_at
		FROM attachment
		WHERE entity = $1
		  AND entity_id = $2
		  AND deleted_at IS NULL
		  AND ($4 OR branch_id IS NULL OR branch_id = ANY($3))
		ORDER BY created_at DESC
	`, entity, entityID, actor.BranchIDs, len(access.BranchIDs) > 0)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar lampiran.", err)
	}
	defer rows.Close()

	out := []Attachment{}
	for rows.Next() {
		var a Attachment
		if err := rows.Scan(&a.ID, &a.Entity, &a.EntityID, &a.BranchID, &a.FileName, &a.StoredName, &a.MimeType, &a.SizeBytes, &a.SHA256, &a.CreatedBy, &a.CreatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai data lampiran.", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca seluruh lampiran.", err)
	}
	return out, nil
}

// UploadAttachment validates size/MIME against ADM-24 settings, writes file outside public dir with
// UUID name + SHA-256 checksum, persists metadata, and records an audit entry (DOC-01).
func (s *Service) UploadAttachment(ctx context.Context, actor *auth.Actor, entity, entityID, branchID, fileName, mimeType string, content []byte, meta system.AuditMeta) (*Attachment, error) {
	entity = strings.TrimSpace(entity)
	entityID = strings.TrimSpace(entityID)
	branchID = strings.TrimSpace(branchID)
	if err := auth.Authorize(actor, "", branchID); err != nil {
		return nil, err
	}
	access, err := AuthorizeEntity(ctx, s.pool, actor, entity, entityID, true)
	if err != nil {
		return nil, err
	}
	// The attachment inherits its parent's branch; the client cannot choose another.
	if len(access.BranchIDs) > 0 {
		if branchID == "" {
			branchID = access.BranchIDs[0]
		} else if !slices.Contains(access.BranchIDs, branchID) {
			return nil, shared.BadRequest("branchId tidak sesuai dengan cabang data induk.")
		}
	}
	if len(content) == 0 {
		return nil, shared.BadRequest("Isi berkas lampiran tidak boleh kosong.")
	}

	safeName := filepath.Base(strings.TrimSpace(fileName))
	if safeName == "" || safeName == "." || safeName == ".." {
		return nil, shared.BadRequest("Nama berkas tidak valid.")
	}

	settings, err := s.loadSystemSettings(ctx)
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > settings.UploadMaxBytes {
		return nil, shared.BadRequest("Ukuran berkas melebihi batas maksimum sistem.")
	}

	normMime := normalizeMimeType(mimeType)
	if normMime == "" || !isAllowedMime(normMime, settings.UploadAllowedMimeTypes) {
		return nil, shared.BadRequest("Tipe berkas (MIME) tidak diizinkan.")
	}

	ext := strings.ToLower(filepath.Ext(safeName))
	if len(ext) > 16 || strings.ContainsAny(ext, `/\`) {
		ext = ""
	}
	storedName := uuid.NewString() + ext

	absDir, err := filepath.Abs(s.uploadDir)
	if err != nil {
		return nil, shared.Internal("Gagal menentukan direktori lampiran.", err)
	}
	targetPath, err := s.resolveSafePath(storedName)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDir, 0o750); err != nil {
		return nil, shared.Internal("Gagal membuat direktori penyimpanan lampiran.", err)
	}
	if err := os.WriteFile(targetPath, content, 0o600); err != nil {
		return nil, shared.Internal("Gagal menyimpan berkas lampiran.", err)
	}

	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])

	att := &Attachment{
		ID:         shared.NewID("att"),
		Entity:     entity,
		EntityID:   entityID,
		FileName:   safeName,
		StoredName: storedName,
		MimeType:   normMime,
		SizeBytes:  int64(len(content)),
		SHA256:     digest,
		CreatedBy:  actor.ID,
	}
	if branchID != "" {
		att.BranchID = &branchID
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		_ = os.Remove(targetPath)
		return nil, shared.Internal("Gagal memulai transaksi unggah lampiran.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		INSERT INTO attachment (id, entity, entity_id, branch_id, file_name, stored_name, mime_type, size_bytes, sha256, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING created_at
	`, att.ID, att.Entity, att.EntityID, att.BranchID, att.FileName, att.StoredName, att.MimeType, att.SizeBytes, att.SHA256, att.CreatedBy).Scan(&att.CreatedAt)
	if err != nil {
		_ = os.Remove(targetPath)
		return nil, shared.Internal("Gagal menyimpan metadata lampiran.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "attachment.uploaded", "attachment", &att.ID, att.BranchID, nil, map[string]any{
		"entity":    att.Entity,
		"entityId":  att.EntityID,
		"fileName":  att.FileName,
		"mimeType":  att.MimeType,
		"sizeBytes": att.SizeBytes,
		"sha256":    att.SHA256,
	}, "Unggah lampiran", meta); err != nil {
		_ = os.Remove(targetPath)
		return nil, shared.Internal("Gagal mencatat audit unggah lampiran.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		_ = os.Remove(targetPath)
		return nil, shared.Internal("Gagal commit unggah lampiran.", err)
	}
	return att, nil
}

// DownloadAttachment loads attachment metadata and file content after verifying branch access (DOC-01).
func (s *Service) DownloadAttachment(ctx context.Context, actor *auth.Actor, id string) (*Attachment, []byte, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil, shared.BadRequest("ID lampiran wajib diisi.")
	}

	var att Attachment
	err := s.pool.QueryRow(ctx, `
		SELECT id, entity, entity_id, branch_id, file_name, stored_name, mime_type, size_bytes, sha256, created_by, created_at
		FROM attachment
		WHERE id = $1 AND deleted_at IS NULL
	`, id).Scan(&att.ID, &att.Entity, &att.EntityID, &att.BranchID, &att.FileName, &att.StoredName, &att.MimeType, &att.SizeBytes, &att.SHA256, &att.CreatedBy, &att.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, shared.NotFound("Lampiran tidak ditemukan.")
		}
		return nil, nil, shared.Internal("Gagal membaca metadata lampiran.", err)
	}

	if err := authorizeAttachment(ctx, s.pool, actor, att.Entity, att.EntityID, att.BranchID, false); err != nil {
		return nil, nil, err
	}

	targetPath, err := s.resolveSafePath(att.StoredName)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, shared.NotFound("Berkas lampiran tidak ditemukan di penyimpanan.")
		}
		return nil, nil, shared.Internal("Gagal membaca berkas lampiran.", err)
	}
	return &att, data, nil
}

// DeleteAttachment soft-deletes an attachment with a mandatory reason and audit log (DOC-01).
func (s *Service) DeleteAttachment(ctx context.Context, actor *auth.Actor, id, reason string, meta system.AuditMeta) error {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	reason = strings.TrimSpace(reason)
	if id == "" {
		return shared.BadRequest("ID lampiran wajib diisi.")
	}
	if reason == "" {
		return shared.BadRequest("Alasan penghapusan lampiran wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi hapus lampiran.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		branchID *string
		entity   string
		entityID string
		fileName string
	)
	err = tx.QueryRow(ctx, `
		SELECT branch_id, entity, entity_id, file_name
		FROM attachment
		WHERE id = $1 AND deleted_at IS NULL
		FOR UPDATE
	`, id).Scan(&branchID, &entity, &entityID, &fileName)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Lampiran tidak ditemukan.")
		}
		return shared.Internal("Gagal membaca metadata lampiran.", err)
	}

	if err := authorizeAttachment(ctx, tx, actor, entity, entityID, branchID, true); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE attachment
		SET deleted_at = now(), deleted_by = $2
		WHERE id = $1
	`, id, actor.ID); err != nil {
		return shared.Internal("Gagal menghapus lampiran.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "attachment.deleted", "attachment", &id, branchID, map[string]any{
		"entity":   entity,
		"entityId": entityID,
		"fileName": fileName,
	}, map[string]any{"deleted": true}, reason, meta); err != nil {
		return shared.Internal("Gagal mencatat audit hapus lampiran.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal commit hapus lampiran.", err)
	}
	return nil
}
