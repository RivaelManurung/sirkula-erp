package platform

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const defaultNumberingFormat = "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}"

var placeholderRe = regexp.MustCompile(`\{([^{}]*)\}`)

// ValidateNumberingFormat ensures only supported placeholders are used and {SEQ} is present (ADM-25).
func ValidateNumberingFormat(format string) error {
	format = strings.TrimSpace(format)
	if format == "" {
		return shared.BadRequest("Format penomoran tidak boleh kosong.")
	}
	hasSeq := false
	matches := placeholderRe.FindAllStringSubmatch(format, -1)
	for _, m := range matches {
		token := m[0]
		switch token {
		case "{PREFIX}", "{SERIES}", "{PERIOD}":
		case "{SEQ}":
			hasSeq = true
		default:
			return shared.BadRequest(fmt.Sprintf("Placeholder format penomoran tidak dikenal: %s", token))
		}
	}
	if !hasSeq {
		return shared.BadRequest("Format penomoran wajib memuat placeholder {SEQ}.")
	}
	return nil
}

// FormatNumberingTemplate renders a document number preview from template components (ADM-25).
func FormatNumberingTemplate(format, prefix, series, period string, seq, padding int) string {
	if strings.TrimSpace(format) == "" {
		format = defaultNumberingFormat
	}
	if padding <= 0 {
		padding = 4
	}
	seqStr := fmt.Sprintf("%0*d", padding, seq)
	r := strings.NewReplacer(
		"{PREFIX}", prefix,
		"{SERIES}", series,
		"{PERIOD}", period,
		"{SEQ}", seqStr,
	)
	return r.Replace(format)
}

type NumberingPreview struct {
	DocType      string `json:"docType"`
	BranchID     string `json:"branchId"`
	Series       string `json:"series"`
	Period       string `json:"period"`
	Prefix       string `json:"prefix"`
	Format       string `json:"format"`
	Padding      int    `json:"padding"`
	LastNumber   int    `json:"lastNumber"`
	NextSeq      int    `json:"nextSeq"`
	SampleNumber string `json:"sampleNumber"`
}

type MigrateNumberingInput struct {
	DocType  string `json:"docType"`
	BranchID string `json:"branchId"`
	Period   string `json:"period"`
	Prefix   string `json:"prefix"`
	Format   string `json:"format"`
	Padding  int    `json:"padding"`
	LastSeq  int    `json:"lastSeq"`
	Reason   string `json:"reason"`
}

// PreviewNumbering computes the next document number given a last sequence number (ADM-25).
func (s *Service) PreviewNumbering(ctx context.Context, actor *auth.Actor, docType, branchID, period string, lastNumber int) (*NumberingPreview, error) {
	docType = strings.TrimSpace(docType)
	branchID = strings.TrimSpace(branchID)
	period = strings.TrimSpace(period)
	if err := auth.Authorize(actor, "admin_settings:view", branchID); err != nil {
		return nil, err
	}
	if docType == "" || branchID == "" || period == "" {
		return nil, shared.BadRequest("Jenis dokumen, cabang, dan periode wajib diisi.")
	}
	if lastNumber < 0 {
		return nil, shared.BadRequest("Nomor terakhir tidak boleh negatif.")
	}

	var series string
	err := s.pool.QueryRow(ctx, `SELECT doc_series FROM branch WHERE id = $1`, branchID).Scan(&series)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Cabang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca seri dokumen cabang.", err)
	}

	prefix := strings.ToUpper(docType)
	format := defaultNumberingFormat
	padding := 4

	var dbPrefix, dbFormat string
	var dbPadding int
	err = s.pool.QueryRow(ctx, `
		SELECT prefix, format, padding
		FROM doc_counter
		WHERE doc_type = $1 AND branch_id = $2 AND period = $3
	`, docType, branchID, period).Scan(&dbPrefix, &dbFormat, &dbPadding)
	if err == nil {
		prefix = dbPrefix
		format = dbFormat
		padding = dbPadding
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal membaca konfigurasi penomoran.", err)
	}

	nextSeq := lastNumber + 1
	return &NumberingPreview{
		DocType:      docType,
		BranchID:     branchID,
		Series:       series,
		Period:       period,
		Prefix:       prefix,
		Format:       format,
		Padding:      padding,
		LastNumber:   lastNumber,
		NextSeq:      nextSeq,
		SampleNumber: FormatNumberingTemplate(format, prefix, series, period, nextSeq, padding),
	}, nil
}

// MigrateNumbering upserts doc_counter with next_seq = lastSeq + 1 and writes audit before/after (ADM-25).
func (s *Service) MigrateNumbering(ctx context.Context, actor *auth.Actor, in MigrateNumberingInput, meta system.AuditMeta) (*NumberingPreview, error) {
	in.DocType = strings.TrimSpace(in.DocType)
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.Period = strings.TrimSpace(in.Period)
	in.Prefix = strings.TrimSpace(in.Prefix)
	in.Format = strings.TrimSpace(in.Format)
	in.Reason = strings.TrimSpace(in.Reason)

	if err := auth.Authorize(actor, "admin_settings:create", in.BranchID); err != nil {
		return nil, err
	}
	if in.Reason == "" {
		return nil, shared.BadRequest("Alasan migrasi penomoran wajib diisi.")
	}
	if in.DocType == "" || in.BranchID == "" || in.Period == "" {
		return nil, shared.BadRequest("Jenis dokumen, cabang, dan periode wajib diisi.")
	}
	if in.LastSeq < 0 {
		return nil, shared.BadRequest("Urutan terakhir tidak boleh negatif.")
	}
	if in.Prefix == "" {
		in.Prefix = strings.ToUpper(in.DocType)
	}
	if in.Format == "" {
		in.Format = defaultNumberingFormat
	}
	if err := ValidateNumberingFormat(in.Format); err != nil {
		return nil, err
	}
	if in.Padding == 0 {
		in.Padding = 4
	}
	if in.Padding < 1 || in.Padding > 12 {
		return nil, shared.BadRequest("Padding penomoran harus antara 1 hingga 12.")
	}

	nextSeq := in.LastSeq + 1

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi migrasi penomoran.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var series string
	err = tx.QueryRow(ctx, `SELECT doc_series FROM branch WHERE id = $1`, in.BranchID).Scan(&series)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Cabang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca seri dokumen cabang.", err)
	}

	var (
		counterID  string
		beforeData any
		prevPrefix string
		prevFormat string
		prevPad    int
		prevNext   int
	)
	err = tx.QueryRow(ctx, `
		SELECT id, prefix, format, padding, next_seq
		FROM doc_counter
		WHERE doc_type = $1 AND branch_id = $2 AND period = $3
		FOR UPDATE
	`, in.DocType, in.BranchID, in.Period).Scan(&counterID, &prevPrefix, &prevFormat, &prevPad, &prevNext)
	if err == nil {
		beforeData = map[string]any{
			"docType":  in.DocType,
			"branchId": in.BranchID,
			"period":   in.Period,
			"prefix":   prevPrefix,
			"format":   prevFormat,
			"padding":  prevPad,
			"nextSeq":  prevNext,
		}
	} else if errors.Is(err, pgx.ErrNoRows) {
		counterID = shared.NewID("cnt")
	} else {
		return nil, shared.Internal("Gagal membaca counter dokumen.", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO doc_counter (id, doc_type, branch_id, period, prefix, next_seq, padding, format, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
		ON CONFLICT (doc_type, branch_id, period) DO UPDATE SET
			prefix = EXCLUDED.prefix,
			next_seq = EXCLUDED.next_seq,
			padding = EXCLUDED.padding,
			format = EXCLUDED.format,
			updated_at = now()
	`, counterID, in.DocType, in.BranchID, in.Period, in.Prefix, nextSeq, in.Padding, in.Format); err != nil {
		return nil, shared.Internal("Gagal menyimpan migrasi penomoran.", err)
	}

	sample := FormatNumberingTemplate(in.Format, in.Prefix, series, in.Period, nextSeq, in.Padding)
	afterData := map[string]any{
		"docType":      in.DocType,
		"branchId":     in.BranchID,
		"period":       in.Period,
		"prefix":       in.Prefix,
		"format":       in.Format,
		"padding":      in.Padding,
		"lastSeq":      in.LastSeq,
		"nextSeq":      nextSeq,
		"sampleNumber": sample,
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "doc_counter.migrated", "doc_counter", &counterID, &in.BranchID, beforeData, afterData, in.Reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit migrasi penomoran.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit migrasi penomoran.", err)
	}

	return &NumberingPreview{
		DocType:      in.DocType,
		BranchID:     in.BranchID,
		Series:       series,
		Period:       in.Period,
		Prefix:       in.Prefix,
		Format:       in.Format,
		Padding:      in.Padding,
		LastNumber:   in.LastSeq,
		NextSeq:      nextSeq,
		SampleNumber: sample,
	}, nil
}

// GetEntityHistory returns audit log history for a specific entity record (DOC-08).
func (s *Service) GetEntityHistory(ctx context.Context, actor *auth.Actor, entity, entityID string, limitOpt ...int) ([]system.AuditEntry, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	entity = strings.TrimSpace(entity)
	entityID = strings.TrimSpace(entityID)
	if entity == "" || entityID == "" {
		return nil, shared.BadRequest("Entitas dan dokumen wajib diisi.")
	}
	limit := 50
	if len(limitOpt) > 0 && limitOpt[0] > 0 {
		limit = limitOpt[0]
		if limit > 200 {
			limit = 200
		}
	}
	// Without audit_log:view this is only the document timeline (DOC-08): the
	// record must be readable, and stored values and IP stay with the audit log.
	full := actor.HasPermission("audit_log:view")
	if !full {
		if _, err := AuthorizeEntity(ctx, s.pool, actor, entity, entityID, false); err != nil {
			return nil, err
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.at, a.actor_id, a.actor_email, COALESCE(u.name, a.actor_email, a.actor_id, ''),
		       a.action, a.entity, a.entity_id, a.branch_id, a.before, a.after, a.reason, a.request_id, a.ip
		FROM audit_log a
		LEFT JOIN app_user u ON u.id = a.actor_id
		WHERE a.entity = $1
		  AND a.entity_id = $2
		  AND (a.branch_id IS NULL OR a.branch_id = ANY($3))
		ORDER BY a.at DESC
		LIMIT $4
	`, entity, entityID, actor.BranchIDs, limit)
	if err != nil {
		return nil, shared.Internal("Gagal membaca riwayat entitas.", err)
	}
	defer rows.Close()

	out := []system.AuditEntry{}
	for rows.Next() {
		var e system.AuditEntry
		var actorName string
		if err := rows.Scan(&e.ID, &e.At, &e.ActorID, &e.ActorEmail, &actorName, &e.Action, &e.Entity, &e.EntityID, &e.BranchID, &e.Before, &e.After, &e.Reason, &e.RequestID, &e.IP); err != nil {
			return nil, shared.Internal("Gagal memindai riwayat entitas.", err)
		}
		if actorName != "" {
			e.ActorName = &actorName
		}
		if !full {
			e.Before, e.After, e.Changes, e.IP = nil, nil, nil, nil
		} else {
			e.Before = shared.RedactJSON(e.Before)
			e.After = shared.RedactJSON(e.After)
			e.Changes = shared.ComputeAuditChanges(e.Before, e.After)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca seluruh riwayat entitas.", err)
	}
	return out, nil
}
