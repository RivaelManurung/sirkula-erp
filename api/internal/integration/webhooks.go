package integration

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const (
	// SignatureHeader carries "sha256=<hex HMAC of the raw body>".
	SignatureHeader = "X-Sirkula-Signature"
	// MaxAttempts bounds delivery retries.
	MaxAttempts = 5
	testEvent   = "webhook.test"
)

var retryDelays = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

// Event maps a public event name to the audit action that signals it. Domain
// functions already write the audit log in their own transaction, so it serves
// as the outbox.
type Event struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	action string
}

// Events lists everything a webhook may subscribe to.
var Events = []Event{
	{"item.created", "Barang dibuat", "item_create"},
	{"item.updated", "Barang diubah", "item_update"},
	{"contact.created", "Kontak dibuat", "party_create"},
	{"contact.updated", "Kontak diubah", "party_update"},
	{"sales_order.created", "Pesanan penjualan dibuat", "sales_order.create"},
	{"sales_order.posted", "Pesanan penjualan diposting", "sales_order.post"},
	{"sales_order.cancelled", "Pesanan penjualan dibatalkan", "sales_order.cancel"},
	{"delivery_note.posted", "Surat jalan diposting", "delivery_note.post"},
	{"sales_invoice.posted", "Faktur penjualan diposting", "sales_invoice_post"},
	{"customer_receipt.posted", "Penerimaan pelanggan diposting", "customer_receipt_post"},
	{"purchase_order.created", "PO dibuat", "purchase_order_create"},
	{"purchase_order.posted", "PO diposting", "purchase_order_post"},
	{"purchase_order.cancelled", "PO dibatalkan", "purchase_order_cancel"},
	{"goods_receipt.posted", "Penerimaan barang diposting", "goods_receipt_post"},
	{"vendor_bill.posted", "Tagihan pemasok diposting", "vendor_bill_post"},
	{"payment.posted", "Pembayaran diposting", "payment_post"},
}

// Webhook is a subscription; the signing secret is only returned on creation.
type Webhook struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Secret    string    `json:"secret,omitempty"`
}

// WebhookInput creates or updates a subscription.
type WebhookInput struct {
	Name   *string   `json:"name"`
	URL    *string   `json:"url"`
	Secret *string   `json:"secret"`
	Events *[]string `json:"events"`
	Active *bool     `json:"active"`
}

// Delivery is one logged webhook delivery.
type Delivery struct {
	ID          string          `json:"id"`
	EventType   string          `json:"eventType"`
	Payload     json.RawMessage `json:"payload"`
	Status      string          `json:"status"`
	Attempts    int             `json:"attempts"`
	HTTPStatus  *int            `json:"httpStatus"`
	LastError   string          `json:"lastError"`
	NextRetryAt *time.Time      `json:"nextRetryAt"`
	DeliveredAt *time.Time      `json:"deliveredAt"`
	CreatedAt   time.Time       `json:"createdAt"`
}

func deriveKey(secrets ...string) []byte {
	joined := strings.Join(secrets, "")
	if joined == "" {
		return nil
	}
	sum := sha256.Sum256([]byte("sirkula-webhook-secret|" + joined))
	return sum[:]
}

func (s *Service) gcm() (cipher.AEAD, error) {
	if s.key == nil {
		return nil, shared.Internal("Rahasia server belum dikonfigurasi.", errors.New("no webhook key"))
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *Service) seal(plain string) (string, error) {
	g, err := s.gcm()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (s *Service) open(enc string) (string, error) {
	g, err := s.gcm()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(raw) < g.NonceSize() {
		return "", errors.New("rahasia webhook rusak")
	}
	plain, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], nil)
	return string(plain), err
}

// Sign returns the signature header value for a body.
func Sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

const hookCols = `id, name, url, events, active, created_at, updated_at`

func scanHook(row pgx.Row) (Webhook, error) {
	var w Webhook
	err := row.Scan(&w.ID, &w.Name, &w.URL, &w.Events, &w.Active, &w.CreatedAt, &w.UpdatedAt)
	return w, err
}

// ListWebhooks returns all subscriptions without secrets.
func (s *Service) ListWebhooks(ctx context.Context, actor *auth.Actor) ([]Webhook, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+hookCols+` FROM webhook_subscription ORDER BY created_at DESC`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca webhook.", err)
	}
	defer rows.Close()
	out := []Webhook{}
	for rows.Next() {
		w, err := scanHook(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca webhook.", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func checkHook(ctx context.Context, w *Webhook) error {
	w.Name = strings.TrimSpace(w.Name)
	w.URL = strings.TrimSpace(w.URL)
	if w.Name == "" || len(w.Name) > 100 {
		return shared.BadRequest("Nama webhook wajib diisi (maks. 100 karakter).")
	}
	w.Events = uniqueSorted(w.Events)
	if len(w.Events) == 0 {
		return shared.BadRequest("Pilih minimal satu event.")
	}
	for _, name := range w.Events {
		if !slices.ContainsFunc(Events, func(e Event) bool { return e.Name == name }) {
			return shared.BadRequest("Event tidak dikenal: " + name)
		}
	}
	return checkURL(ctx, w.URL)
}

// CreateWebhook registers a subscription and returns its secret once.
func (s *Service) CreateWebhook(ctx context.Context, actor *auth.Actor, in WebhookInput, meta system.AuditMeta) (*Webhook, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	w := Webhook{Name: val(in.Name, ""), URL: val(in.URL, ""), Events: val(in.Events, nil), Active: val(in.Active, true)}
	if err := checkHook(ctx, &w); err != nil {
		return nil, err
	}
	secret := val(in.Secret, "")
	if secret == "" {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return nil, shared.Internal("Gagal membuat rahasia webhook.", err)
		}
		secret = "whsec_" + base64.RawURLEncoding.EncodeToString(buf)
	}
	if len(secret) < 16 || len(secret) > 200 {
		return nil, shared.BadRequest("Rahasia webhook harus 16 sampai 200 karakter.")
	}
	enc, err := s.seal(secret)
	if err != nil {
		return nil, err
	}
	events, _ := json.Marshal(w.Events)
	var out Webhook
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = scanHook(tx.QueryRow(ctx, `
			INSERT INTO webhook_subscription (id, name, url, secret_enc, events, active, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+hookCols,
			shared.NewID("whk"), w.Name, w.URL, enc, events, w.Active, actor.ID))
		if err != nil {
			return err
		}
		return system.WriteAuditTx(ctx, tx, actor, "webhook_create", "webhook_subscription", &out.ID, nil, nil, out, "", meta)
	})
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan webhook.", err)
	}
	out.Secret = secret
	return &out, nil
}

// UpdateWebhook changes a subscription. The secret cannot be read or changed.
func (s *Service) UpdateWebhook(ctx context.Context, actor *auth.Actor, id string, in WebhookInput, meta system.AuditMeta) (*Webhook, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	if in.Secret != nil && *in.Secret != "" {
		return nil, shared.BadRequest("Rahasia tidak dapat diganti; buat webhook baru.")
	}
	before, err := scanHook(s.pool.QueryRow(ctx, `SELECT `+hookCols+` FROM webhook_subscription WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Webhook tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca webhook.", err)
	}
	w := before
	w.Name, w.URL = val(in.Name, w.Name), val(in.URL, w.URL)
	w.Events, w.Active = val(in.Events, w.Events), val(in.Active, w.Active)
	// Deactivating must work even when the target no longer resolves.
	if w.Active || in.URL != nil {
		if err := checkHook(ctx, &w); err != nil {
			return nil, err
		}
	}
	events, _ := json.Marshal(w.Events)
	var out Webhook
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if !before.Active && w.Active {
			// Events that happened while inactive are logged as skipped, not sent late.
			if err := enqueueTx(ctx, tx, id, "skipped"); err != nil {
				return err
			}
		}
		var err error
		out, err = scanHook(tx.QueryRow(ctx, `
			UPDATE webhook_subscription SET name=$2, url=$3, events=$4, active=$5, updated_at=now()
			WHERE id=$1 RETURNING `+hookCols, id, w.Name, w.URL, events, w.Active))
		if err != nil {
			return err
		}
		return system.WriteAuditTx(ctx, tx, actor, "webhook_update", "webhook_subscription", &id, nil, before, out, "", meta)
	})
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui webhook.", err)
	}
	return &out, nil
}

// ListDeliveries returns the delivery log of one subscription.
func (s *Service) ListDeliveries(ctx context.Context, actor *auth.Actor, id string, limit, offset int) ([]Delivery, int, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM webhook_delivery WHERE subscription_id = $1`, id).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal membaca log pengiriman.", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, event_type, payload, status, attempts, http_status, last_error, next_retry_at, delivered_at, created_at
		FROM webhook_delivery WHERE subscription_id = $1 ORDER BY created_at DESC, id LIMIT $2 OFFSET $3`, id, limit, max(offset, 0))
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca log pengiriman.", err)
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.ID, &d.EventType, &d.Payload, &d.Status, &d.Attempts, &d.HTTPStatus, &d.LastError, &d.NextRetryAt, &d.DeliveredAt, &d.CreatedAt); err != nil {
			return nil, 0, shared.Internal("Gagal membaca log pengiriman.", err)
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// enqueueTx turns new audit rows into deliveries of one subscription. Only events
// from branches its creator can currently access are included. The delivery id is
// derived from the audit row, which makes enqueueing idempotent.
func enqueueTx(ctx context.Context, tx pgx.Tx, subscriptionID, status string) error {
	for _, e := range Events {
		if _, err := tx.Exec(ctx, `
			INSERT INTO webhook_delivery (id, subscription_id, event_type, payload, signature, status, attempts)
			SELECT w.id || '-' || a.id, w.id, $2,
			       jsonb_build_object('id', a.id, 'event', $2::text, 'occurredAt', a.at, 'entity', a.entity, 'entityId', a.entity_id, 'branchId', a.branch_id),
			       '', $4, 0
			FROM webhook_subscription w
			JOIN audit_log a ON a.action = $3 AND a.at >= w.created_at
			WHERE w.id = $1 AND w.events ? $2::text
			  AND (a.branch_id IS NULL OR EXISTS (SELECT 1 FROM user_branch ub WHERE ub.user_id = w.created_by AND ub.branch_id = a.branch_id))
			  AND NOT EXISTS (SELECT 1 FROM webhook_delivery d WHERE d.id = w.id || '-' || a.id)
			ON CONFLICT (id) DO NOTHING
		`, subscriptionID, e.Name, e.action, status); err != nil {
			return err
		}
	}
	return nil
}

// Process enqueues new events and sends every delivery that is due.
func (s *Service) Process(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `SELECT id FROM webhook_subscription WHERE active`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.inTx(ctx, func(tx pgx.Tx) error { return enqueueTx(ctx, tx, id, "pending") }); err != nil {
			return err
		}
	}
	client := safeClient()
	for range 100 {
		sent, err := s.sendOne(ctx, client, "")
		if err != nil || !sent {
			return err
		}
	}
	return nil
}

// sendOne claims one due delivery (or the given one) with a lease, sends it and logs the result.
func (s *Service) sendOne(ctx context.Context, client *http.Client, onlyID string) (bool, error) {
	var id, event, url, enc string
	var payload []byte
	var attempts int
	err := s.pool.QueryRow(ctx, `
		UPDATE webhook_delivery d SET next_retry_at = now() + interval '1 minute', attempts = d.attempts + 1
		FROM webhook_subscription w
		WHERE w.id = d.subscription_id AND d.id = (
			SELECT x.id FROM webhook_delivery x JOIN webhook_subscription y ON y.id = x.subscription_id
			WHERE x.status = 'pending' AND y.active AND (x.next_retry_at IS NULL OR x.next_retry_at <= now())
			  AND ($1 = '' OR x.id = $1)
			ORDER BY x.created_at LIMIT 1 FOR UPDATE OF x SKIP LOCKED)
		RETURNING d.id, d.event_type, w.url, w.secret_enc, d.payload, d.attempts
	`, onlyID).Scan(&id, &event, &url, &enc, &payload, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var httpStatus *int
	signature := ""
	sendErr := func() error {
		secret, err := s.open(enc)
		if err != nil {
			return err
		}
		signature = Sign(secret, payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Sirkula-Event", event)
		req.Header.Set("X-Sirkula-Delivery", id)
		req.Header.Set(SignatureHeader, signature)
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		httpStatus = &res.StatusCode
		if res.StatusCode < 200 || res.StatusCode > 299 {
			return fmt.Errorf("penerima membalas HTTP %d", res.StatusCode)
		}
		return nil
	}()

	status, lastError := "delivered", ""
	var next *time.Time
	var delivered *time.Time
	now := time.Now()
	if sendErr == nil {
		delivered = &now
	} else {
		lastError = sendErr.Error()
		if errors.Is(sendErr, errBlockedAddr) {
			lastError = errBlockedAddr.Error()
		}
		if attempts >= MaxAttempts {
			status = "failed"
		} else {
			status = "pending"
			t := now.Add(retryDelays[min(attempts, len(retryDelays))-1])
			next = &t
		}
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE webhook_delivery SET status=$2, http_status=$3, last_error=$4, next_retry_at=$5, delivered_at=$6, signature=$7
		WHERE id=$1`, id, status, httpStatus, lastError, next, delivered, signature)
	return true, err
}

// SendTest queues a "webhook.test" event to one subscription and sends it now.
func (s *Service) SendTest(ctx context.Context, actor *auth.Actor, subscriptionID string) (*Delivery, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	id := shared.NewID("whd")
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO webhook_delivery (id, subscription_id, event_type, payload, signature, status, attempts)
		SELECT $1, id, $3, jsonb_build_object('id', $1::text, 'event', $3::text, 'occurredAt', now()), '', 'pending', 0
		FROM webhook_subscription WHERE id = $2 AND active`, id, subscriptionID, testEvent)
	if err != nil {
		return nil, shared.Internal("Gagal membuat pengiriman uji.", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, shared.NotFound("Webhook aktif tidak ditemukan.")
	}
	if _, err := s.sendOne(ctx, safeClient(), id); err != nil {
		return nil, shared.Internal("Gagal mengirim uji.", err)
	}
	var d Delivery
	err = s.pool.QueryRow(ctx, `
		SELECT id, event_type, payload, status, attempts, http_status, last_error, next_retry_at, delivered_at, created_at
		FROM webhook_delivery WHERE id = $1`, id).Scan(&d.ID, &d.EventType, &d.Payload, &d.Status, &d.Attempts, &d.HTTPStatus, &d.LastError, &d.NextRetryAt, &d.DeliveredAt, &d.CreatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pengiriman uji.", err)
	}
	return &d, nil
}
