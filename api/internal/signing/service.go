package signing

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const (
	maxFailures = 5
	lockFor     = 15 * time.Minute
)

// docKind menjelaskan tabel dan kolom yang dikunci tanda tangan. Kolom yang
// berubah setelah posting (pengiriman, pelunasan, cetak) sengaja tidak ikut.
type docKind struct {
	Label, ViewPermission, table, number, line, lineKey string
	head, lines                                         []string
}

// Semua isi yang disepakati ikut dikunci, termasuk yang masih bisa direvisi setelah posting.
func with(base []string, extra ...string) []string {
	return append(append([]string{}, base...), extra...)
}

var (
	salesHead = []string{"doc_number", "branch_id", "customer_id", "doc_date", "currency", "subtotal", "discount_total", "tax_total", "grand_total",
		"terms_snapshot", "notes", "payment_term_id", "billing_address_id", "shipping_address_id"}
	salesLines = []string{"line_no", "item_id", "warehouse_id", "uom_id", "conversion_factor", "qty", "unit_price", "discount_percent", "discount_amount",
		"tax_rate_percent", "tax_price_inclusive", "tax_amount", "line_total", "notes"}
)

var kinds = map[string]docKind{
	"quotation": {"Penawaran", "sales_orders:view", "quotation", "doc_number", "quotation_line", "quotation_id",
		with(salesHead, "valid_until"), with(salesLines, "delivery_date")},
	"sales_order": {"Pesanan penjualan", "sales_orders:view", "sales_order", "doc_number", "sales_order_line", "sales_order_id",
		with(salesHead, "delivery_date"), with(salesLines, "delivery_date")},
	"sales_invoice": {"Faktur penjualan", "sales_orders:view", "sales_invoice", "doc_number", "sales_invoice_line", "sales_invoice_id",
		with(salesHead, "due_date", "withholding_amount"), with(salesLines, "service_period_start", "service_period_end")},
	"purchase_order": {"Pesanan pembelian", "purchase_orders:view", "purchase_order", "number", "purchase_order_line", "po_id",
		[]string{"number", "branch_id", "vendor_id", "doc_date", "needed_date", "currency", "exchange_rate", "subtotal", "discount_total", "tax_total",
			"charges_total", "grand_total", "terms_text", "notes", "payment_term_id", "vendor_address_snapshot", "vendor_contact_snapshot",
			"shipping_address_snapshot", "billing_address_snapshot"},
		[]string{"line_no", "item_id", "description", "warehouse_id", "uom_id", "conversion_factor", "qty", "unit_price", "discount_percent",
			"tax_rate_percent", "price_inclusive", "tax_amount", "line_total", "needed_date", "notes"}},
}

// Kind mengembalikan keterangan jenis dokumen yang bisa ditandatangani.
func Kind(docType string) (docKind, bool) { k, ok := kinds[docType]; return k, ok }

type Service struct {
	pool    *pgxpool.Pool
	key     []byte
	baseURL string
	now     func() time.Time
}

var current *Service

// Configure memasang layanan yang dipakai rute dan cetakan. Kunci di bawah 32
// karakter membuat fitur tidak aktif.
func Configure(pool *pgxpool.Pool, key, baseURL string) *Service {
	s := &Service{pool: pool, baseURL: strings.TrimRight(baseURL, "/"), now: time.Now}
	if len(key) >= 32 {
		s.key = []byte(key)
	}
	current = s
	return s
}

// Current mengembalikan layanan terakhir yang dipasang.
func Current() *Service { return current }

func (s *Service) Enabled() bool { return s != nil && s.key != nil }

var errDisabled = shared.BadRequest("Tanda tangan elektronik belum diaktifkan di server (SIGNING_KEY).")

type Status struct {
	Enabled  bool   `json:"enabled"`
	Enrolled bool   `json:"enrolled"`
	ResetAt  string `json:"resetAt,omitempty"`
	ResetBy  string `json:"resetBy,omitempty"`
}

func (s *Service) Status(ctx context.Context, actor *auth.Actor) (Status, error) {
	out := Status{Enabled: s.Enabled()}
	var confirmed, reset *time.Time
	var by string
	err := s.pool.QueryRow(ctx, `SELECT k.confirmed_at, k.reset_at, COALESCE(u.name,'') FROM user_signing_key k LEFT JOIN app_user u ON u.id = k.reset_by WHERE k.user_id = $1`, actor.ID).Scan(&confirmed, &reset, &by)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, shared.Internal("Gagal membaca status tanda tangan.", err)
	}
	out.Enrolled = confirmed != nil
	if !out.Enrolled && reset != nil {
		out.ResetAt, out.ResetBy = shared.FormatWIB(*reset), by
	}
	return out, nil
}

type keyRow struct {
	secret    []byte
	confirmed bool
	lastStep  int64
	failed    int
}

// lockKey mengunci baris penanda agar percobaan bersamaan diperiksa berurutan.
func (s *Service) lockKey(ctx context.Context, tx pgx.Tx, userID string) (keyRow, error) {
	var k keyRow
	if _, err := tx.Exec(ctx, `INSERT INTO user_signing_key (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, userID); err != nil {
		return k, shared.Internal("Gagal menyiapkan tanda tangan.", err)
	}
	var locked *time.Time
	if err := tx.QueryRow(ctx, `SELECT secret_enc, confirmed_at IS NOT NULL, last_step, failed_attempts, locked_until FROM user_signing_key WHERE user_id = $1 FOR UPDATE`, userID).
		Scan(&k.secret, &k.confirmed, &k.lastStep, &k.failed, &locked); err != nil {
		return k, shared.Internal("Gagal membaca tanda tangan.", err)
	}
	if locked != nil && locked.After(s.now()) {
		return k, shared.Forbidden("Terlalu banyak percobaan gagal. Coba lagi setelah " + shared.FormatWIB(*locked) + ".")
	}
	return k, nil
}

// fail mencatat percobaan gagal dan tetap menyimpannya walau permintaan ditolak.
func (s *Service) fail(ctx context.Context, tx pgx.Tx, actor *auth.Actor, k keyRow, meta system.AuditMeta, message string) error {
	failed, locked := k.failed+1, (*time.Time)(nil)
	if failed >= maxFailures {
		until := s.now().Add(lockFor)
		failed, locked = 0, &until
	}
	if _, err := tx.Exec(ctx, `UPDATE user_signing_key SET failed_attempts = $2, locked_until = $3 WHERE user_id = $1`, actor.ID, failed, locked); err != nil {
		return shared.Internal("Gagal mencatat percobaan.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "signing_failed", "user", &actor.ID, nil, nil, nil, "", meta); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal mencatat percobaan.", err)
	}
	return shared.BadRequest(message)
}

func (s *Service) passwordOK(ctx context.Context, tx pgx.Tx, userID, password string) (bool, error) {
	var hash string
	if err := tx.QueryRow(ctx, `SELECT password_hash FROM app_user WHERE id = $1`, userID).Scan(&hash); err != nil {
		return false, shared.Internal("Gagal memeriksa kata sandi.", err)
	}
	return auth.CheckPassword(hash, password), nil
}

type Enrollment struct {
	Secret string `json:"secret"`
	URL    string `json:"otpauthUrl"`
	QR     string `json:"qr"`
}

// Enroll membuat rahasia authenticator baru. Rahasia hanya dikirim sekali, di sini.
func (s *Service) Enroll(ctx context.Context, actor *auth.Actor, password string, meta system.AuditMeta) (*Enrollment, error) {
	if !s.Enabled() {
		return nil, errDisabled
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai aktivasi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	k, err := s.lockKey(ctx, tx, actor.ID)
	if err != nil {
		return nil, err
	}
	ok, err := s.passwordOK(ctx, tx, actor.ID, password)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, s.fail(ctx, tx, actor, k, meta, "Kata sandi salah.")
	}
	if k.confirmed {
		return nil, shared.Conflict("Tanda tangan sudah aktif. Minta admin mereset bila ponsel hilang.")
	}
	secret := make([]byte, 20)
	if _, err := rand.Read(secret); err != nil {
		return nil, shared.Internal("Gagal membuat rahasia.", err)
	}
	sealed, err := seal(s.key, secret, actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal mengenkripsi rahasia.", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE user_signing_key SET secret_enc = $2, last_step = 0 WHERE user_id = $1`, actor.ID, sealed); err != nil {
		return nil, shared.Internal("Gagal menyimpan rahasia.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan rahasia.", err)
	}
	encoded := b32.EncodeToString(secret)
	link := "otpauth://totp/" + url.PathEscape("Sirkula ERP:"+actor.Email) + "?" + url.Values{"secret": {encoded}, "issuer": {"Sirkula ERP"}}.Encode()
	image, err := qrDataURI(link)
	if err != nil {
		return nil, shared.Internal("Gagal membuat kode QR.", err)
	}
	return &Enrollment{Secret: encoded, URL: link, QR: image}, nil
}

// checkCode memeriksa kode authenticator terhadap baris yang sudah dikunci.
func (s *Service) checkCode(userID string, k keyRow, code string) (int64, bool, error) {
	if len(k.secret) == 0 {
		return 0, false, shared.BadRequest("Tanda tangan belum diaktifkan.")
	}
	secret, err := open(s.key, k.secret, userID)
	if err != nil {
		return 0, false, shared.Internal("Rahasia tidak bisa dibuka. Periksa SIGNING_KEY.", err)
	}
	step, ok := matchTOTP(secret, code, s.now(), k.lastStep)
	return step, ok, nil
}

func (s *Service) accept(ctx context.Context, tx pgx.Tx, userID string, step int64, confirm bool) error {
	_, err := tx.Exec(ctx, `UPDATE user_signing_key SET last_step = $2, failed_attempts = 0, locked_until = NULL,
		confirmed_at = CASE WHEN $3 THEN now() ELSE confirmed_at END,
		reset_at = CASE WHEN $3 THEN NULL ELSE reset_at END WHERE user_id = $1`, userID, step, confirm)
	if err != nil {
		return shared.Internal("Gagal menyimpan tanda tangan.", err)
	}
	return nil
}

// Confirm mengaktifkan authenticator setelah kode pertama benar.
func (s *Service) Confirm(ctx context.Context, actor *auth.Actor, code string, meta system.AuditMeta) error {
	if !s.Enabled() {
		return errDisabled
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai aktivasi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	k, err := s.lockKey(ctx, tx, actor.ID)
	if err != nil {
		return err
	}
	step, ok, err := s.checkCode(actor.ID, k, code)
	if err != nil {
		return err
	}
	if !ok {
		return s.fail(ctx, tx, actor, k, meta, "Kode authenticator salah atau sudah dipakai.")
	}
	if err := s.accept(ctx, tx, actor.ID, step, true); err != nil {
		return err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "signing_enroll", "user", &actor.ID, nil, nil, nil, "", meta); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Reset menghapus authenticator seorang pengguna. Tanda tangan lama tetap sah.
func (s *Service) Reset(ctx context.Context, actor *auth.Actor, userID, reason string, meta system.AuditMeta) error {
	if err := auth.AuthorizeAny(actor, []string{"admin_settings:cancel", "admin_settings:create"}, ""); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return shared.BadRequest("Alasan reset wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai reset.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Admin tidak boleh mereset pengguna yang perannya di atas jangkauannya.
	if err := system.CheckAdminOverUser(ctx, tx, actor, userID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE user_signing_key SET secret_enc = NULL, confirmed_at = NULL, last_step = 0, failed_attempts = 0, locked_until = NULL, reset_at = now(), reset_by = $2 WHERE user_id = $1`, userID, actor.ID)
	if err != nil {
		return shared.Internal("Gagal mereset tanda tangan.", err)
	}
	if tag.RowsAffected() == 0 {
		return shared.NotFound("Pengguna ini belum mengaktifkan tanda tangan.")
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "signing_reset", "user", &userID, nil, nil, nil, reason, meta); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type snapshot struct {
	number, branch, status, total, currency, hash string
}

func pick(alias string, cols []string) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		parts[i] = alias + "." + c + "::text"
	}
	return "jsonb_build_array(" + strings.Join(parts, ",") + ")"
}

// read mengambil isi dokumen dan sidik digitalnya. Nama tabel dan kolom berasal
// dari daftar tetap kinds, bukan dari masukan pengguna.
func read(ctx context.Context, q querier, docType, id string) (snapshot, error) {
	var out snapshot
	k, ok := kinds[docType]
	if !ok {
		return out, shared.BadRequest("Jenis dokumen ini tidak bisa ditandatangani.")
	}
	var content string
	err := q.QueryRow(ctx, fmt.Sprintf(`SELECT COALESCE(d.%s,''), d.branch_id, d.status, d.grand_total::text, d.currency,
		jsonb_build_array(%s, (SELECT COALESCE(jsonb_agg(%s ORDER BY l.line_no), '[]') FROM %s l WHERE l.%s = d.id))::text
		FROM %s d WHERE d.id = $1`, k.number, pick("d", k.head), pick("l", k.lines), k.line, k.lineKey, k.table), id).
		Scan(&out.number, &out.branch, &out.status, &out.total, &out.currency, &content)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, shared.NotFound("Dokumen tidak ditemukan.")
	}
	if err != nil {
		return out, shared.Internal("Gagal membaca dokumen.", err)
	}
	sum := sha256.Sum256([]byte(content))
	out.hash = hex.EncodeToString(sum[:])
	return out, nil
}

func signable(status string) bool { return status == "posted" || status == "completed" }

type Signature struct {
	Token   string    `json:"-"`
	Mine    bool      `json:"mine"`
	Name    string    `json:"signerName"`
	Title   string    `json:"signerTitle,omitempty"`
	At      time.Time `json:"signedAt"`
	State   string    `json:"state"` // valid, changed, cancelled, tampered
	URL     string    `json:"verifyUrl"`
	signer  string
	hash    string
	docType string
	entity  string
	number  string
	mac     string
}

const signatureCols = `token, signer_id, signer_name, signer_title, signed_at, content_hash, doc_type, entity_id, doc_number, mac`

func scanSignature(row pgx.Row) (Signature, error) {
	var g Signature
	err := row.Scan(&g.Token, &g.signer, &g.Name, &g.Title, &g.At, &g.hash, &g.docType, &g.entity, &g.number, &g.mac)
	return g, err
}

func (s *Service) sum(g Signature) string {
	return recordMAC(s.key, g.Token, g.docType, g.entity, g.number, g.signer, g.Name, g.Title, strconv.FormatInt(g.At.Unix(), 10), g.hash)
}

func (s *Service) state(g Signature, doc snapshot) string {
	switch {
	case !hmac.Equal([]byte(s.sum(g)), []byte(g.mac)):
		return "tampered"
	case doc.status == "cancelled":
		return "cancelled"
	case doc.hash != g.hash || !signable(doc.status):
		return "changed"
	}
	return "valid"
}

// SignedBy menyatakan apakah tanda tangan ini milik pengguna tersebut.
func (g Signature) SignedBy(userID string) bool { return g.signer == userID }

// Fingerprint adalah sidik isi dokumen saat ini; dikirim balik ketika menandatangani
// agar yang ditandatangani sama dengan yang dilihat.
func (s *Service) Fingerprint(ctx context.Context, q querier, docType, id string) (string, error) {
	doc, err := read(ctx, q, docType, id)
	return doc.hash, err
}

// List mengembalikan tanda tangan sebuah dokumen. Pemanggil wajib sudah
// memeriksa hak lihat dokumennya.
func (s *Service) List(ctx context.Context, q querier, docType, id string) ([]Signature, error) {
	out := []Signature{}
	if !s.Enabled() {
		return out, nil
	}
	if _, ok := kinds[docType]; !ok {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT `+signatureCols+` FROM document_signature WHERE doc_type = $1 AND entity_id = $2 ORDER BY signed_at, id`, docType, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca tanda tangan.", err)
	}
	defer rows.Close()
	for rows.Next() {
		g, err := scanSignature(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca tanda tangan.", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca tanda tangan.", err)
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}
	doc, err := read(ctx, q, docType, id)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].State = s.state(out[i], doc)
		out[i].URL = s.baseURL + "/api/verify/" + out[i].Token
	}
	return out, nil
}

// Sign menandatangani dokumen atas nama actor sendiri. Pemanggil wajib sudah
// memeriksa hak lihat dokumennya.
func (s *Service) Sign(ctx context.Context, actor *auth.Actor, docType, id, password, code, seenHash string, meta system.AuditMeta) error {
	if !s.Enabled() {
		return errDisabled
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai tanda tangan.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	doc, err := read(ctx, tx, docType, id)
	if err != nil {
		return err
	}
	if err := auth.Authorize(actor, "signatures:approve", doc.branch); err != nil {
		return err
	}
	if !signable(doc.status) {
		return shared.Conflict("Hanya dokumen yang sudah diposting yang bisa ditandatangani.")
	}
	if seenHash != doc.hash {
		return shared.Conflict("Dokumen berubah sejak Anda membukanya. Muat ulang, periksa lagi, lalu tanda tangani.")
	}
	k, err := s.lockKey(ctx, tx, actor.ID)
	if err != nil {
		return err
	}
	if !k.confirmed {
		return shared.BadRequest("Aktifkan tanda tangan Anda lebih dulu.")
	}
	passwordOK, err := s.passwordOK(ctx, tx, actor.ID, password)
	if err != nil {
		return err
	}
	step, codeOK, err := s.checkCode(actor.ID, k, code)
	if err != nil {
		return err
	}
	if !passwordOK || !codeOK {
		return s.fail(ctx, tx, actor, k, meta, "Kata sandi atau kode salah. Kode yang sudah dipakai tidak bisa dipakai lagi.")
	}
	title := ""
	if len(actor.Roles) > 0 {
		title = actor.Roles[0].Name
	}
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return shared.Internal("Gagal membuat tanda tangan.", err)
	}
	g := Signature{
		Token: hex.EncodeToString(token), signer: actor.ID, Name: actor.Name, Title: title, At: s.now().UTC().Truncate(time.Second),
		hash: doc.hash, docType: docType, entity: id, number: doc.number,
	}
	tag, err := tx.Exec(ctx, `INSERT INTO document_signature (id, branch_id, `+signatureCols+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT (doc_type, entity_id, signer_id, content_hash) DO NOTHING`,
		shared.NewID("sig"), doc.branch, g.Token, g.signer, g.Name, g.Title, g.At, g.hash, g.docType, g.entity, g.number, s.sum(g))
	if err != nil {
		return shared.Internal("Gagal menyimpan tanda tangan.", err)
	}
	if tag.RowsAffected() == 0 {
		return shared.Conflict("Anda sudah menandatangani dokumen ini.")
	}
	if err := s.accept(ctx, tx, actor.ID, step, false); err != nil {
		return err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "doc_sign", docType, &id, &doc.branch, nil, nil, "", meta); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
