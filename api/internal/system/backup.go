package system

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// Ordered so foreign keys are satisfied on restore.
var BackupTablesCore = []string{
	"company",
	"branch",
	"role",
	"role_permission",
	"app_user",
	"user_role",
	"user_branch",
	"accounting_period",
	"doc_counter",
	"doc_record",
	"doc_ledger_event",
	"idempotency_key",
	"audit_log",
	"backup_log",
	"job_record",
	"app_config",
}

type BackupPayload struct {
	Version   string                       `json:"version"`
	CreatedAt time.Time                    `json:"createdAt"`
	Tables    map[string][]json.RawMessage `json:"tables"`
}

type BackupLog struct {
	ID            string     `json:"id"`
	FileName      string     `json:"fileName"`
	SizeBytes     string     `json:"sizeBytes"`
	SHA256        *string    `json:"sha256"`
	Encrypted     bool       `json:"encrypted"`
	OffsiteStatus string     `json:"offsiteStatus"`
	RestoreTested *time.Time `json:"restoreTestedAt"`
	RestoreTestOK *bool      `json:"restoreTestOk"`
	Status        string     `json:"status"`
	Error         *string    `json:"error"`
	CreatedBy     *string    `json:"createdBy"`
	CreatedAt     time.Time  `json:"createdAt"`
}

func deriveAESKey(passphrase string) []byte {
	sum := sha256.Sum256([]byte(passphrase))
	return sum[:]
}

func encryptAESGCM(plaintext []byte, passphrase string) ([]byte, error) {
	block, err := aes.NewCipher(deriveAESKey(passphrase))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

func decryptAESGCM(ciphertext []byte, passphrase string) ([]byte, error) {
	block, err := aes.NewCipher(deriveAESKey(passphrase))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return nil, fmt.Errorf("file backup terlalu pendek atau rusak")
	}
	nonce := ciphertext[:gcm.NonceSize()]
	data := ciphertext[gcm.NonceSize():]
	return gcm.Open(nil, nonce, data, nil)
}

func (s *Service) ListBackups(ctx context.Context, actor *auth.Actor) ([]BackupLog, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, file_name, size_bytes::text, sha256, encrypted, offsite_status, restore_tested_at, restore_test_ok, status, error, created_by, created_at
		FROM backup_log
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca riwayat backup.", err)
	}
	defer rows.Close()
	out := []BackupLog{}
	for rows.Next() {
		var b BackupLog
		if err := rows.Scan(&b.ID, &b.FileName, &b.SizeBytes, &b.SHA256, &b.Encrypted, &b.OffsiteStatus, &b.RestoreTested, &b.RestoreTestOK, &b.Status, &b.Error, &b.CreatedBy, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// backupOffsiteDirs stores optional offsite directories keyed by *Service so
// NewService's signature and Service struct in admin.go remain unchanged.
var backupOffsiteDirs sync.Map

func (s *Service) SetBackupOffsiteDir(dir string) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		backupOffsiteDirs.Delete(s)
		return
	}
	backupOffsiteDirs.Store(s, trimmed)
}

func (s *Service) getBackupOffsiteDir() string {
	if v, ok := backupOffsiteDirs.Load(s); ok {
		if dir, ok := v.(string); ok {
			return dir
		}
	}
	return ""
}

func copyFileSecure(srcPath, dstDir, dstPath string) error {
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return fmt.Errorf("buat folder offsite: %w", err)
	}
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return fmt.Errorf("baca file backup lokal: %w", err)
	}
	if err := os.WriteFile(dstPath, data, 0o600); err != nil {
		return fmt.Errorf("tulis file offsite: %w", err)
	}
	return nil
}

// CreateEncryptedBackup builds a logical AES-256-GCM encrypted snapshot using only read-only SELECT access (DATABASE_URL).
func (s *Service) CreateEncryptedBackup(ctx context.Context, actor *auth.Actor, meta AuditMeta) (*BackupLog, string, error) {
	if err := auth.AuthorizeAny(actor, []string{"admin_settings:post", "admin_settings:create"}, ""); err != nil {
		return nil, "", err
	}
	return s.createEncryptedBackup(ctx, actor, meta)
}

// CreateScheduledBackup runs an automated encrypted backup from the River worker without a user session.
func (s *Service) CreateScheduledBackup(ctx context.Context) (*BackupLog, string, error) {
	sysActor := &auth.Actor{
		ID:    "system:backup_worker",
		Email: "system@sirkula.local",
		Name:  "Backup Otomatis",
	}
	return s.createEncryptedBackup(ctx, sysActor, AuditMeta{RequestID: "scheduled-backup"})
}

func (s *Service) createEncryptedBackup(ctx context.Context, actor *auth.Actor, meta AuditMeta) (*BackupLog, string, error) {
	if strings.TrimSpace(s.backupPassphrase) == "" {
		return nil, "", shared.BadRequest("BACKUP_PASSPHRASE belum dikonfigurasi.")
	}
	if err := os.MkdirAll(s.backupDir, 0o700); err != nil {
		return nil, "", shared.Internal("Gagal membuat folder backup.", err)
	}

	// Read all tables from a single REPEATABLE READ read-only snapshot so foreign keys stay consistent on restore (REV-A14).
	snapTx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return nil, "", shared.Internal("Gagal memulai snapshot transaksi backup.", err)
	}
	defer func() { _ = snapTx.Rollback(ctx) }()

	now := time.Now().UTC()
	payload := BackupPayload{
		Version:   "f0-v1",
		CreatedAt: now,
		Tables:    make(map[string][]json.RawMessage, len(BackupTablesCore)),
	}
	for _, tbl := range BackupTablesCore {
		rows, err := snapTx.Query(ctx, fmt.Sprintf(`SELECT row_to_json(t)::text FROM %s t`, tbl))
		if err != nil {
			return nil, "", shared.Internal("Gagal membaca tabel "+tbl+" untuk backup.", err)
		}
		var list []json.RawMessage
		for rows.Next() {
			var raw string
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return nil, "", shared.Internal("Gagal scan baris backup.", err)
			}
			list = append(list, json.RawMessage(raw))
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, "", shared.Internal("Gagal iterasi tabel "+tbl+" untuk backup.", err)
		}
		rows.Close()
		payload.Tables[tbl] = list
	}
	if err := snapTx.Commit(ctx); err != nil {
		return nil, "", shared.Internal("Gagal menyelesaikan snapshot backup.", err)
	}

	plainBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, "", shared.Internal("Gagal serialisasi backup.", err)
	}
	cipherBytes, err := encryptAESGCM(plainBytes, s.backupPassphrase)
	if err != nil {
		return nil, "", shared.Internal("Gagal mengenkripsi backup.", err)
	}
	hashBytes := sha256.Sum256(cipherBytes)
	hashHex := hex.EncodeToString(hashBytes[:])

	randBuf := make([]byte, 2)
	if _, err := io.ReadFull(rand.Reader, randBuf); err != nil {
		return nil, "", shared.Internal("Gagal membuat nama file backup unik.", err)
	}
	fileName := fmt.Sprintf("sirkula-f0-%s-%09d-%s.enc", now.Format("20060102-150405"), now.Nanosecond(), hex.EncodeToString(randBuf))
	fullPath := filepath.Join(s.backupDir, fileName)
	if err := os.WriteFile(fullPath, cipherBytes, 0o600); err != nil {
		return nil, "", shared.Internal("Gagal menulis file backup.", err)
	}

	offsiteStatus := "belum_dikonfigurasi"
	var offsiteErr *string
	if offsiteDir := s.getBackupOffsiteDir(); offsiteDir != "" {
		dstPath := filepath.Join(offsiteDir, fileName)
		if err := copyFileSecure(fullPath, offsiteDir, dstPath); err != nil {
			offsiteStatus = "failed"
			msg := err.Error()
			offsiteErr = &msg
		} else {
			offsiteStatus = "synced"
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, "", shared.Internal("Gagal memulai transaksi log backup.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var createdBy *string
	if actor != nil && actor.ID != "" {
		id := actor.ID
		createdBy = &id
	}
	var b BackupLog
	err = tx.QueryRow(ctx, `
		INSERT INTO backup_log (id, file_name, size_bytes, sha256, encrypted, offsite_status, status, error, created_by)
		VALUES ($1, $2, $3::numeric, $4, true, $5, 'success', $6, $7)
		RETURNING id, file_name, size_bytes::text, sha256, encrypted, offsite_status, restore_tested_at, restore_test_ok, status, error, created_by, created_at
	`, shared.NewID("bkp"), fileName, len(cipherBytes), hashHex, offsiteStatus, offsiteErr, createdBy).Scan(
		&b.ID, &b.FileName, &b.SizeBytes, &b.SHA256, &b.Encrypted, &b.OffsiteStatus, &b.RestoreTested, &b.RestoreTestOK, &b.Status, &b.Error, &b.CreatedBy, &b.CreatedAt,
	)
	if err != nil {
		return nil, "", shared.Internal("Gagal mencatat log backup.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "backup_create", "backup_log", &b.ID, nil, nil, map[string]any{
		"fileName":      b.FileName,
		"sha256":        hashHex,
		"sizeBytes":     len(cipherBytes),
		"offsiteStatus": offsiteStatus,
	}, "Membuat backup terenkripsi", meta); err != nil {
		return nil, "", shared.Internal("Gagal mencatat audit backup.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, "", shared.Internal("Gagal commit log backup.", err)
	}
	return &b, fullPath, nil
}

// RestoreEncryptedBackup decrypts, verifies SHA-256, and restores into an empty target database (AC-19).
func RestoreEncryptedBackup(ctx context.Context, targetPool *pgxpool.Pool, filePath, passphrase, expectedSHA256 string) error {
	cipherBytes, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("baca file backup: %w", err)
	}
	if expectedSHA256 != "" {
		sum := sha256.Sum256(cipherBytes)
		actual := hex.EncodeToString(sum[:])
		if actual != expectedSHA256 {
			return fmt.Errorf("checksum SHA-256 tidak cocok (diharapkan %s, didapat %s)", expectedSHA256, actual)
		}
	}
	plainBytes, err := decryptAESGCM(cipherBytes, passphrase)
	if err != nil {
		return fmt.Errorf("dekripsi backup gagal: %w", err)
	}
	var payload BackupPayload
	if err := json.Unmarshal(plainBytes, &payload); err != nil {
		return fmt.Errorf("parse JSON backup gagal: %w", err)
	}

	tx, err := targetPool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("mulai transaksi restore: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, tbl := range BackupTablesCore {
		rows := payload.Tables[tbl]
		if len(rows) == 0 {
			continue
		}
		for _, r := range rows {
			// json_populate_record inserts typed columns including numeric, date, timestamptz, jsonb accurately.
			query := fmt.Sprintf(`INSERT INTO %s SELECT * FROM json_populate_record(NULL::%s, $1::json)`, tbl, tbl)
			if _, err := tx.Exec(ctx, query, string(r)); err != nil {
				return fmt.Errorf("restore tabel %s: %w", tbl, err)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit restore: %w", err)
	}
	return nil
}
