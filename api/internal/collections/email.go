package collections

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"mime"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const defaultEmailSettingID = "default"

// EmailSettings represents SMTP configuration returned to API callers (ADM-15).
// The stored password is NEVER returned; HasPassword indicates whether one is set.
type EmailSettings struct {
	ID          string     `json:"id"`
	Enabled     bool       `json:"enabled"`
	Host        string     `json:"host"`
	Port        int        `json:"port"`
	Username    string     `json:"username"`
	HasPassword bool       `json:"hasPassword"`
	FromEmail   string     `json:"fromEmail"`
	FromName    string     `json:"fromName"`
	UseTLS      bool       `json:"useTls"`
	UpdatedBy   *string    `json:"updatedBy"`
	UpdatedAt   *time.Time `json:"updatedAt"`
}

// UpdateEmailSettingsInput is the payload for updating SMTP settings.
// Password is write-only: omitting or sending empty keeps the existing password.
type UpdateEmailSettingsInput struct {
	Enabled   *bool   `json:"enabled"`
	Host      *string `json:"host"`
	Port      *int    `json:"port"`
	Username  *string `json:"username"`
	Password  *string `json:"password"`
	FromEmail *string `json:"fromEmail"`
	FromName  *string `json:"fromName"`
	UseTLS    *bool   `json:"useTls"`
}

// EmailOutbox represents an email delivery log record (ADM-15, DOC-07).
type EmailOutbox struct {
	ID             string     `json:"id"`
	BranchID       *string    `json:"branchId"`
	Entity         *string    `json:"entity"`
	EntityID       *string    `json:"entityId"`
	Recipients     []string   `json:"recipients"`
	Subject        string     `json:"subject"`
	Body           string     `json:"body"`
	AttachmentName *string    `json:"attachmentName"`
	Status         string     `json:"status"`
	ErrorMessage   *string    `json:"errorMessage"`
	CreatedBy      string     `json:"createdBy"`
	SentAt         *time.Time `json:"sentAt"`
	CreatedAt      time.Time  `json:"createdAt"`
}

// SendDocumentEmailInput is the payload for emailing a printable document (DOC-07).
type SendDocumentEmailInput struct {
	Entity   string   `json:"entity"`
	EntityID string   `json:"entityId"`
	BranchID string   `json:"branchId"`
	To       []string `json:"to"`
	Subject  string   `json:"subject"`
	Body     string   `json:"body"`
}

type smtpConfigInternal struct {
	enabled   bool
	host      string
	port      int
	username  string
	password  string
	fromEmail string
	fromName  string
	useTLS    bool
}

type docEmailSummary struct {
	Entity       string
	EntityLabel  string
	ID           string
	DocNumber    string
	BranchID     string
	BranchName   string
	PartnerName  string
	DocDate      string
	DueDate      string
	Status       string
	Currency     string
	GrandTotal   string
	Notes        string
	FileBaseName string
}

// GetEmailSettings returns the SMTP configuration without ever exposing password_encrypted.
func (s *Service) GetEmailSettings(ctx context.Context, actor *auth.Actor) (*EmailSettings, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	var out EmailSettings
	var updatedAt time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id, enabled, host, port, username, (password_encrypted <> ''),
		       from_email, from_name, use_tls, updated_by, updated_at
		FROM email_setting
		WHERE id = $1
	`, defaultEmailSettingID).Scan(
		&out.ID, &out.Enabled, &out.Host, &out.Port, &out.Username, &out.HasPassword,
		&out.FromEmail, &out.FromName, &out.UseTLS, &out.UpdatedBy, &updatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &EmailSettings{
				ID:          defaultEmailSettingID,
				Enabled:     false,
				Host:        "",
				Port:        587,
				Username:    "",
				HasPassword: false,
				FromEmail:   "",
				FromName:    "Sirkula ERP",
				UseTLS:      true,
			}, nil
		}
		return nil, shared.Internal("Gagal membaca pengaturan email.", err)
	}
	out.UpdatedAt = &updatedAt
	return &out, nil
}

// UpdateEmailSettings updates SMTP settings, preserving the existing password
// when input.Password is nil or empty. Password values are never audited or returned.
func (s *Service) UpdateEmailSettings(ctx context.Context, actor *auth.Actor, input UpdateEmailSettingsInput, meta system.AuditMeta) (*EmailSettings, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var before EmailSettings
	var existingPass string
	var beforeUpdatedAt time.Time
	hasExisting := true
	err = tx.QueryRow(ctx, `
		SELECT id, enabled, host, port, username, password_encrypted,
		       from_email, from_name, use_tls, updated_by, updated_at
		FROM email_setting
		WHERE id = $1
		FOR UPDATE
	`, defaultEmailSettingID).Scan(
		&before.ID, &before.Enabled, &before.Host, &before.Port, &before.Username, &existingPass,
		&before.FromEmail, &before.FromName, &before.UseTLS, &before.UpdatedBy, &beforeUpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			hasExisting = false
			before = EmailSettings{
				ID:          defaultEmailSettingID,
				Enabled:     false,
				Host:        "",
				Port:        587,
				Username:    "",
				HasPassword: false,
				FromEmail:   "",
				FromName:    "Sirkula ERP",
				UseTLS:      true,
			}
		} else {
			return nil, shared.Internal("Gagal membaca pengaturan email.", err)
		}
	} else {
		before.HasPassword = existingPass != ""
		before.UpdatedAt = &beforeUpdatedAt
	}

	enabled := before.Enabled
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	host := before.Host
	if input.Host != nil {
		host = strings.TrimSpace(*input.Host)
	}
	port := before.Port
	if input.Port != nil {
		port = *input.Port
	}
	if port < 1 || port > 65535 {
		return nil, shared.BadRequest("port SMTP harus antara 1 dan 65535.")
	}
	username := before.Username
	if input.Username != nil {
		username = strings.TrimSpace(*input.Username)
	}
	passwordToStore := existingPass
	passwordUpdated := false
	if input.Password != nil && *input.Password != "" {
		passwordToStore = *input.Password
		passwordUpdated = true
	}
	fromEmail := before.FromEmail
	if input.FromEmail != nil {
		trimmed := strings.TrimSpace(*input.FromEmail)
		if trimmed != "" {
			if _, perr := mail.ParseAddress(trimmed); perr != nil {
				return nil, shared.BadRequest("Email pengirim tidak valid.")
			}
		}
		fromEmail = trimmed
	}
	fromName := before.FromName
	if input.FromName != nil {
		trimmed := strings.TrimSpace(*input.FromName)
		if trimmed == "" {
			trimmed = "Sirkula ERP"
		}
		fromName = trimmed
	}
	useTLS := before.UseTLS
	if input.UseTLS != nil {
		useTLS = *input.UseTLS
	}

	var out EmailSettings
	var updatedAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO email_setting (
			id, enabled, host, port, username, password_encrypted,
			from_email, from_name, use_tls, updated_by, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now())
		ON CONFLICT (id) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			host = EXCLUDED.host,
			port = EXCLUDED.port,
			username = EXCLUDED.username,
			password_encrypted = EXCLUDED.password_encrypted,
			from_email = EXCLUDED.from_email,
			from_name = EXCLUDED.from_name,
			use_tls = EXCLUDED.use_tls,
			updated_by = EXCLUDED.updated_by,
			updated_at = now()
		RETURNING id, enabled, host, port, username, (password_encrypted <> ''),
		          from_email, from_name, use_tls, updated_by, updated_at
	`, defaultEmailSettingID, enabled, host, port, username, passwordToStore, fromEmail, fromName, useTLS, actor.ID).Scan(
		&out.ID, &out.Enabled, &out.Host, &out.Port, &out.Username, &out.HasPassword,
		&out.FromEmail, &out.FromName, &out.UseTLS, &out.UpdatedBy, &updatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan pengaturan email.", err)
	}
	out.UpdatedAt = &updatedAt

	auditAfter := map[string]any{
		"id":              out.ID,
		"enabled":         out.Enabled,
		"host":            out.Host,
		"port":            out.Port,
		"username":        out.Username,
		"hasPassword":     out.HasPassword,
		"passwordUpdated": passwordUpdated,
		"fromEmail":       out.FromEmail,
		"fromName":        out.FromName,
		"useTls":          out.UseTLS,
	}
	var auditBefore any
	if hasExisting {
		auditBefore = map[string]any{
			"id":          before.ID,
			"enabled":     before.Enabled,
			"host":        before.Host,
			"port":        before.Port,
			"username":    before.Username,
			"hasPassword": before.HasPassword,
			"fromEmail":   before.FromEmail,
			"fromName":    before.FromName,
			"useTls":      before.UseTLS,
		}
	}
	entityID := defaultEmailSettingID
	if err := system.WriteAuditTx(ctx, tx, actor, "update", "email_setting", &entityID, nil, auditBefore, auditAfter, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log pengaturan email.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan pengaturan email.", err)
	}
	return &out, nil
}

// ListOutbox lists email_outbox entries visible to the actor's branches.
func (s *Service) ListOutbox(ctx context.Context, actor *auth.Actor, status, entity, entityID string) ([]EmailOutbox, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" {
		switch status {
		case "queued", "sent", "skipped_smtp_disabled", "failed":
		default:
			return nil, shared.BadRequest("status outbox tidak valid.")
		}
	}
	entity = strings.TrimSpace(entity)
	entityID = strings.TrimSpace(entityID)

	branchIDs := actor.BranchIDs
	if branchIDs == nil {
		branchIDs = []string{}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			id, branch_id, entity, entity_id, recipients, subject, body,
			attachment_name, status, error_message, created_by, sent_at, created_at
		FROM email_outbox
		WHERE (branch_id IS NULL OR branch_id = ANY($1))
		  AND ($2 = '' OR status = $2)
		  AND ($3 = '' OR entity = $3)
		  AND ($4 = '' OR entity_id = $4)
		ORDER BY created_at DESC, id DESC
		LIMIT 200
	`, branchIDs, status, entity, entityID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca riwayat email keluar.", err)
	}
	defer rows.Close()

	items := []EmailOutbox{}
	for rows.Next() {
		var rec EmailOutbox
		var recJSON []byte
		if err := rows.Scan(
			&rec.ID, &rec.BranchID, &rec.Entity, &rec.EntityID, &recJSON,
			&rec.Subject, &rec.Body, &rec.AttachmentName, &rec.Status,
			&rec.ErrorMessage, &rec.CreatedBy, &rec.SentAt, &rec.CreatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai riwayat email keluar.", err)
		}
		if len(recJSON) > 0 {
			_ = json.Unmarshal(recJSON, &rec.Recipients)
		}
		if rec.Recipients == nil {
			rec.Recipients = []string{}
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca riwayat email keluar.", err)
	}
	return items, nil
}

// SendDocumentEmail validates branch access and recipients, generates a clean
// printable HTML attachment for the requested document, records an email_outbox
// row, and sends via net/smtp if SMTP is enabled (otherwise marks
// status = 'skipped_smtp_disabled' without error).
func (s *Service) SendDocumentEmail(ctx context.Context, actor *auth.Actor, input SendDocumentEmailInput, meta system.AuditMeta) (*EmailOutbox, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	entity := strings.ToLower(strings.TrimSpace(input.Entity))
	entityID := strings.TrimSpace(input.EntityID)
	if entity == "" || entityID == "" {
		return nil, shared.BadRequest("Entitas dan dokumen wajib diisi.")
	}

	recipients := make([]string, 0, len(input.To))
	seen := make(map[string]bool)
	for _, raw := range input.To {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		addr, err := mail.ParseAddress(trimmed)
		if err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("alamat email penerima tidak valid: %s", trimmed))
		}
		emailAddr := addr.Address
		lower := strings.ToLower(emailAddr)
		if !seen[lower] {
			seen[lower] = true
			recipients = append(recipients, emailAddr)
		}
	}
	if len(recipients) == 0 {
		return nil, shared.BadRequest("minimal satu alamat email penerima wajib diisi.")
	}

	doc, err := s.loadDocumentSummary(ctx, entity, entityID)
	if err != nil {
		return nil, err
	}
	// Sending a document discloses it: same permission, branch, and owner rules as reading it.
	if _, err := platform.AuthorizeEntity(ctx, s.pool, actor, entity, entityID, false); err != nil {
		return nil, err
	}
	if err := checkBranchAccess(actor, doc.BranchID); err != nil {
		return nil, err
	}
	if reqBranch := strings.TrimSpace(input.BranchID); reqBranch != "" && reqBranch != doc.BranchID {
		return nil, shared.BadRequest("Cabang tidak sesuai dengan cabang dokumen.")
	}

	subject := strings.TrimSpace(input.Subject)
	if subject == "" {
		if doc.DocNumber != "" {
			subject = fmt.Sprintf("%s %s", doc.EntityLabel, doc.DocNumber)
		} else {
			subject = fmt.Sprintf("%s", doc.EntityLabel)
		}
	}
	body := strings.TrimSpace(input.Body)
	if body == "" {
		if doc.DocNumber != "" {
			body = fmt.Sprintf("Terlampir dokumen %s nomor %s.", doc.EntityLabel, doc.DocNumber)
		} else {
			body = fmt.Sprintf("Terlampir dokumen %s.", doc.EntityLabel)
		}
	}

	if entity == "purchase_order" && actor.ShouldHideCostForBranch("purchase_orders:view", doc.BranchID) {
		doc.GrandTotal = ""
	}
	attachmentName := fmt.Sprintf("%s.html", doc.FileBaseName)
	attachmentHTML := buildDocumentHTML(doc, body)

	cfg, err := s.loadSMTPConfig(ctx)
	if err != nil {
		return nil, err
	}

	recipientsJSON, err := json.Marshal(recipients)
	if err != nil {
		return nil, shared.Internal("Gagal memproses daftar penerima.", err)
	}

	outboxID := shared.NewID("eml")
	initialStatus := "queued"
	if !cfg.enabled || strings.TrimSpace(cfg.host) == "" {
		initialStatus = "skipped_smtp_disabled"
	}

	var out EmailOutbox
	err = s.pool.QueryRow(ctx, `
		INSERT INTO email_outbox (
			id, branch_id, entity, entity_id, recipients, subject, body,
			attachment_name, status, created_by
		) VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9, $10)
		RETURNING id, branch_id, entity, entity_id, subject, body, attachment_name, status, error_message, created_by, sent_at, created_at
	`, outboxID, doc.BranchID, doc.Entity, doc.ID, recipientsJSON, subject, body, attachmentName, initialStatus, actor.ID).Scan(
		&out.ID, &out.BranchID, &out.Entity, &out.EntityID,
		&out.Subject, &out.Body, &out.AttachmentName, &out.Status,
		&out.ErrorMessage, &out.CreatedBy, &out.SentAt, &out.CreatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal mencatat email keluar.", err)
	}
	out.Recipients = recipients

	if initialStatus == "skipped_smtp_disabled" {
		_ = system.WriteAuditPool(ctx, s.pool, actor, "email_skipped", "email_outbox", &out.ID, out.BranchID, nil, map[string]any{
			"entity":         out.Entity,
			"entityId":       out.EntityID,
			"recipients":     out.Recipients,
			"subject":        out.Subject,
			"attachmentName": out.AttachmentName,
			"status":         out.Status,
		}, "SMTP tidak aktif", meta)
		return &out, nil
	}

	sendErr := sendSMTPEmail(cfg, recipients, subject, body, attachmentName, attachmentHTML)
	if sendErr != nil {
		errMsg := sendErr.Error()
		out.Status = "failed"
		out.ErrorMessage = &errMsg
		_, _ = s.pool.Exec(ctx, `
			UPDATE email_outbox
			SET status = 'failed', error_message = $2
			WHERE id = $1
		`, out.ID, errMsg)
		_ = system.WriteAuditPool(ctx, s.pool, actor, "email_failed", "email_outbox", &out.ID, out.BranchID, nil, map[string]any{
			"entity":         out.Entity,
			"entityId":       out.EntityID,
			"recipients":     out.Recipients,
			"subject":        out.Subject,
			"attachmentName": out.AttachmentName,
			"status":         out.Status,
			"errorMessage":   errMsg,
		}, errMsg, meta)
		return &out, nil
	}

	var sentAt time.Time
	out.Status = "sent"
	if uerr := s.pool.QueryRow(ctx, `
		UPDATE email_outbox
		SET status = 'sent', sent_at = now(), error_message = NULL
		WHERE id = $1
		RETURNING sent_at
	`, out.ID).Scan(&sentAt); uerr == nil {
		out.SentAt = &sentAt
	}
	_ = system.WriteAuditPool(ctx, s.pool, actor, "email_sent", "email_outbox", &out.ID, out.BranchID, nil, map[string]any{
		"entity":         out.Entity,
		"entityId":       out.EntityID,
		"recipients":     out.Recipients,
		"subject":        out.Subject,
		"attachmentName": out.AttachmentName,
		"status":         out.Status,
	}, "", meta)
	return &out, nil
}

func (s *Service) loadSMTPConfig(ctx context.Context) (smtpConfigInternal, error) {
	cfg := smtpConfigInternal{
		enabled:  false,
		port:     587,
		fromName: "Sirkula ERP",
		useTLS:   true,
	}
	err := s.pool.QueryRow(ctx, `
		SELECT enabled, host, port, username, password_encrypted, from_email, from_name, use_tls
		FROM email_setting
		WHERE id = $1
	`, defaultEmailSettingID).Scan(
		&cfg.enabled, &cfg.host, &cfg.port, &cfg.username,
		&cfg.password, &cfg.fromEmail, &cfg.fromName, &cfg.useTLS,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return cfg, nil
		}
		return cfg, shared.Internal("Gagal membaca konfigurasi SMTP.", err)
	}
	return cfg, nil
}

func (s *Service) loadDocumentSummary(ctx context.Context, entity, id string) (*docEmailSummary, error) {
	var d docEmailSummary
	d.Entity = entity
	d.ID = id
	var grandRaw *string

	var err error
	switch entity {
	case "sales_invoice":
		d.EntityLabel = "Faktur Penjualan"
		err = s.pool.QueryRow(ctx, `
			SELECT COALESCE(si.doc_number, ''), si.branch_id, COALESCE(b.name, ''),
			       COALESCE(p.name, ''), si.doc_date::text, COALESCE(si.due_date::text, ''),
			       si.status, si.currency, si.grand_total::text, COALESCE(si.notes, '')
			FROM sales_invoice si
			LEFT JOIN branch b ON b.id = si.branch_id
			LEFT JOIN party p ON p.id = si.customer_id
			WHERE si.id = $1
		`, id).Scan(&d.DocNumber, &d.BranchID, &d.BranchName, &d.PartnerName, &d.DocDate, &d.DueDate, &d.Status, &d.Currency, &grandRaw, &d.Notes)

	case "sales_order":
		d.EntityLabel = "Pesanan Penjualan"
		err = s.pool.QueryRow(ctx, `
			SELECT COALESCE(so.doc_number, ''), so.branch_id, COALESCE(b.name, ''),
			       COALESCE(p.name, ''), so.doc_date::text, COALESCE(so.delivery_date::text, ''),
			       so.status, so.currency, so.grand_total::text, COALESCE(so.notes, '')
			FROM sales_order so
			LEFT JOIN branch b ON b.id = so.branch_id
			LEFT JOIN party p ON p.id = so.customer_id
			WHERE so.id = $1
		`, id).Scan(&d.DocNumber, &d.BranchID, &d.BranchName, &d.PartnerName, &d.DocDate, &d.DueDate, &d.Status, &d.Currency, &grandRaw, &d.Notes)

	case "quotation":
		d.EntityLabel = "Penawaran Penjualan"
		err = s.pool.QueryRow(ctx, `
			SELECT COALESCE(q.doc_number, ''), q.branch_id, COALESCE(b.name, ''),
			       COALESCE(p.name, ''), q.doc_date::text, COALESCE(q.valid_until::text, ''),
			       q.status, q.currency, q.grand_total::text, COALESCE(q.notes, '')
			FROM quotation q
			LEFT JOIN branch b ON b.id = q.branch_id
			LEFT JOIN party p ON p.id = q.customer_id
			WHERE q.id = $1
		`, id).Scan(&d.DocNumber, &d.BranchID, &d.BranchName, &d.PartnerName, &d.DocDate, &d.DueDate, &d.Status, &d.Currency, &grandRaw, &d.Notes)

	case "delivery_note":
		d.EntityLabel = "Surat Jalan"
		err = s.pool.QueryRow(ctx, `
			SELECT COALESCE(dn.doc_number, ''), dn.branch_id, COALESCE(b.name, ''),
			       COALESCE(p.name, ''), dn.doc_date::text, '',
			       dn.status, 'IDR', NULL::text, COALESCE(dn.notes, '')
			FROM delivery_note dn
			LEFT JOIN branch b ON b.id = dn.branch_id
			LEFT JOIN party p ON p.id = dn.customer_id
			WHERE dn.id = $1
		`, id).Scan(&d.DocNumber, &d.BranchID, &d.BranchName, &d.PartnerName, &d.DocDate, &d.DueDate, &d.Status, &d.Currency, &grandRaw, &d.Notes)

	case "purchase_order":
		d.EntityLabel = "Pesanan Pembelian"
		err = s.pool.QueryRow(ctx, `
			SELECT COALESCE(po.number, ''), po.branch_id, COALESCE(b.name, ''),
			       COALESCE(p.name, ''), po.doc_date::text, '',
			       po.status, po.currency, po.grand_total::text, COALESCE(po.notes, '')
			FROM purchase_order po
			LEFT JOIN branch b ON b.id = po.branch_id
			LEFT JOIN party p ON p.id = po.vendor_id
			WHERE po.id = $1
		`, id).Scan(&d.DocNumber, &d.BranchID, &d.BranchName, &d.PartnerName, &d.DocDate, &d.DueDate, &d.Status, &d.Currency, &grandRaw, &d.Notes)

	case "vendor_bill":
		d.EntityLabel = "Tagihan Pemasok"
		err = s.pool.QueryRow(ctx, `
			SELECT COALESCE(vb.number, ''), vb.branch_id, COALESCE(b.name, ''),
			       COALESCE(p.name, ''), vb.doc_date::text, COALESCE(vb.due_date::text, ''),
			       vb.status, vb.currency, vb.grand_total::text, COALESCE(vb.notes, '')
			FROM vendor_bill vb
			LEFT JOIN branch b ON b.id = vb.branch_id
			LEFT JOIN party p ON p.id = vb.vendor_id
			WHERE vb.id = $1
		`, id).Scan(&d.DocNumber, &d.BranchID, &d.BranchName, &d.PartnerName, &d.DocDate, &d.DueDate, &d.Status, &d.Currency, &grandRaw, &d.Notes)

	default:
		return nil, shared.BadRequest("tipe dokumen tidak didukung untuk pengiriman email.")
	}

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dokumen tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca data dokumen.", err)
	}

	if grandRaw != nil && *grandRaw != "" {
		if dec, perr := decimal.NewFromString(*grandRaw); perr == nil {
			d.GrandTotal = shared.FormatMoney(dec)
		} else {
			d.GrandTotal = *grandRaw
		}
	}

	safeName := d.DocNumber
	if safeName == "" {
		safeName = entity + "-" + "draft"
	}
	safeName = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, safeName)
	d.FileBaseName = safeName
	return &d, nil
}

func buildDocumentHTML(doc *docEmailSummary, message string) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>`)
	b.WriteString(html.EscapeString(doc.EntityLabel))
	if doc.DocNumber != "" {
		b.WriteString(" - ")
		b.WriteString(html.EscapeString(doc.DocNumber))
	}
	b.WriteString(`</title><style>`)
	b.WriteString(`body{font-family:Inter,Arial,sans-serif;color:#111827;margin:24px;line-height:1.5;}`)
	b.WriteString(`.card{max-width:680px;margin:0 auto;border:1px solid #e5e7eb;border-radius:8px;padding:24px;}`)
	b.WriteString(`h1{font-size:20px;margin:0 0 4px 0;} .muted{color:#6b7280;font-size:13px;}`)
	b.WriteString(`table{width:100%;border-collapse:collapse;margin-top:16px;font-size:14px;}`)
	b.WriteString(`th,td{text-align:left;padding:8px 6px;border-bottom:1px solid #e5e7eb;}`)
	b.WriteString(`th{width:38%;color:#4b5563;font-weight:500;}`)
	b.WriteString(`</style></head><body><div class="card">`)
	b.WriteString(`<h1>`)
	b.WriteString(html.EscapeString(doc.EntityLabel))
	b.WriteString(`</h1>`)
	if doc.DocNumber != "" {
		b.WriteString(`<div class="muted">Nomor: `)
		b.WriteString(html.EscapeString(doc.DocNumber))
		b.WriteString(`</div>`)
	}
	if message != "" {
		b.WriteString(`<p>`)
		b.WriteString(html.EscapeString(message))
		b.WriteString(`</p>`)
	}
	b.WriteString(`<table>`)
	writeRow := func(label, val string) {
		if strings.TrimSpace(val) == "" {
			return
		}
		b.WriteString(`<tr><th>`)
		b.WriteString(html.EscapeString(label))
		b.WriteString(`</th><td>`)
		b.WriteString(html.EscapeString(val))
		b.WriteString(`</td></tr>`)
	}
	writeRow("Cabang", doc.BranchName)
	writeRow("Pihak Terkait", doc.PartnerName)
	writeRow("Tanggal Dokumen", doc.DocDate)
	writeRow("Jatuh Tempo / Berlaku", doc.DueDate)
	writeRow("Status", doc.Status)
	if doc.GrandTotal != "" {
		writeRow("Total", fmt.Sprintf("%s %s", doc.Currency, doc.GrandTotal))
	}
	writeRow("Catatan", doc.Notes)
	b.WriteString(`</table>`)
	b.WriteString(`<p class="muted" style="margin-top:20px;">Dikirim melalui Sirkula ERP.</p>`)
	b.WriteString(`</div></body></html>`)
	return b.String()
}

func sendSMTPEmail(cfg smtpConfigInternal, recipients []string, subject, body, attachmentName, attachmentHTML string) error {
	addr := fmt.Sprintf("%s:%d", strings.TrimSpace(cfg.host), cfg.port)
	fromEmail := strings.TrimSpace(cfg.fromEmail)
	if fromEmail == "" {
		fromEmail = strings.TrimSpace(cfg.username)
	}
	if fromEmail == "" {
		return errors.New("alamat pengirim SMTP belum diatur")
	}
	fromHeader := fromEmail
	if strings.TrimSpace(cfg.fromName) != "" {
		fromHeader = (&mail.Address{Name: cfg.fromName, Address: fromEmail}).String()
	}

	boundary := fmt.Sprintf("sirkula-%d", time.Now().UnixNano())
	var msg bytes.Buffer
	msg.WriteString("From: " + fromHeader + "\r\n")
	msg.WriteString("To: " + strings.Join(recipients, ", ") + "\r\n")
	msg.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString("Content-Type: multipart/mixed; boundary=\"" + boundary + "\"\r\n")
	msg.WriteString("\r\n")

	msg.WriteString("--" + boundary + "\r\n")
	msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	msg.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	msg.WriteString(body + "\r\n\r\n")

	msg.WriteString("--" + boundary + "\r\n")
	msg.WriteString("Content-Type: text/html; charset=utf-8; name=\"" + attachmentName + "\"\r\n")
	msg.WriteString("Content-Disposition: attachment; filename=\"" + attachmentName + "\"\r\n")
	msg.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(attachmentHTML))
	for i := 0; i < len(encoded); i += 76 {
		end := i + 76
		if end > len(encoded) {
			end = len(encoded)
		}
		msg.WriteString(encoded[i:end] + "\r\n")
	}
	msg.WriteString("\r\n--" + boundary + "--\r\n")

	client, err := smtp.Dial(addr)
	if err != nil {
		return err
	}
	defer client.Close()

	if cfg.useTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			tlsCfg := &tls.Config{ServerName: strings.TrimSpace(cfg.host)}
			if err := client.StartTLS(tlsCfg); err != nil {
				return err
			}
		}
	}
	if strings.TrimSpace(cfg.username) != "" && cfg.password != "" {
		auth := smtp.PlainAuth("", cfg.username, cfg.password, strings.TrimSpace(cfg.host))
		if err := client.Auth(auth); err != nil {
			return err
		}
	}
	if err := client.Mail(fromEmail); err != nil {
		return err
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return err
		}
	}
	wc, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(msg.Bytes()); err != nil {
		_ = wc.Close()
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return client.Quit()
}
