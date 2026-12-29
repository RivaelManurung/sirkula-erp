package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Env                 string
	APIAddr             string
	DatabaseURL         string
	DatabaseMigrateURL  string
	SessionSecret       string
	SessionCookieSecure bool
	SessionTTL          time.Duration
	TrustedOrigins      []string
	TrustedProxies      []string
	GotenbergURL        string
	BackupPassphrase    string
	HRDataKey           string
	// SigningKey (min. 32 karakter) mengaktifkan tanda tangan elektronik.
	SigningKey        string
	PublicBaseURL     string
	BackupDir         string
	BackupOffsiteDir  string
	BackupAutoEnabled bool
	UploadDir         string
	SeedAdminName     string
	SeedAdminEmail    string
	SeedAdminPassword string
	EmbeddedPGPort    uint32
	EmbeddedPGData    string
	AppDBPassword     string
}

var placeholderSecrets = map[string]bool{
	"":                        true,
	"changeme":                true,
	"secret":                  true,
	"dev-secret":              true,
	"replace-me":              true,
	"ganti_password":          true,
	"sirkula-dev-secret-only": true,
}

func Load() (*Config, error) {
	// Load .env from current dir or parent dir if present (never overrides existing env vars).
	_ = godotenv.Load(".env")
	_ = godotenv.Load("../.env")

	env := strings.ToLower(strings.TrimSpace(getEnv("API_ENV", "development")))
	if env == "" {
		env = "development"
	}

	ttlHours := 24
	if raw := strings.TrimSpace(os.Getenv("SESSION_TTL_HOURS")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("SESSION_TTL_HOURS harus bilangan bulat positif")
		}
		ttlHours = v
	}

	cookieSecure := env == "production"
	if raw := strings.TrimSpace(os.Getenv("SESSION_COOKIE_SECURE")); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("SESSION_COOKIE_SECURE tidak valid: %w", err)
		}
		cookieSecure = v
	}

	pgPort := uint32(54329)
	if raw := strings.TrimSpace(os.Getenv("EMBEDDED_PG_PORT")); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || v == 0 {
			return nil, fmt.Errorf("EMBEDDED_PG_PORT tidak valid")
		}
		pgPort = uint32(v)
	}

	originsRaw := getEnv("TRUSTED_ORIGINS", "http://127.0.0.1:4500,http://localhost:4500")
	var origins []string
	for _, o := range strings.Split(originsRaw, ",") {
		if trimmed := strings.TrimSpace(o); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}

	var trustedProxies []string
	for _, p := range strings.Split(os.Getenv("TRUSTED_PROXIES"), ",") {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			trustedProxies = append(trustedProxies, trimmed)
		}
	}

	backupAutoEnabled := false
	if raw := strings.TrimSpace(os.Getenv("BACKUP_AUTO_ENABLED")); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("BACKUP_AUTO_ENABLED tidak valid: %w", err)
		}
		backupAutoEnabled = v
	}

	cfg := &Config{
		Env:                 env,
		APIAddr:             getEnv("API_ADDR", "127.0.0.1:4600"),
		DatabaseURL:         strings.TrimSpace(os.Getenv("DATABASE_URL")),
		DatabaseMigrateURL:  strings.TrimSpace(os.Getenv("DATABASE_MIGRATE_URL")),
		SessionSecret:       strings.TrimSpace(os.Getenv("SESSION_SECRET")),
		SessionCookieSecure: cookieSecure,
		SessionTTL:          time.Duration(ttlHours) * time.Hour,
		TrustedOrigins:      origins,
		TrustedProxies:      trustedProxies,
		GotenbergURL:        strings.TrimSpace(os.Getenv("GOTENBERG_URL")),
		BackupPassphrase:    strings.TrimSpace(os.Getenv("BACKUP_PASSPHRASE")),
		SigningKey:          strings.TrimSpace(os.Getenv("SIGNING_KEY")),
		PublicBaseURL:       strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")),
		HRDataKey:           strings.TrimSpace(os.Getenv("HR_DATA_KEY")),
		BackupDir:           getEnv("BACKUP_DIR", "./backups"),
		BackupOffsiteDir:    strings.TrimSpace(os.Getenv("BACKUP_OFFSITE_DIR")),
		BackupAutoEnabled:   backupAutoEnabled,
		UploadDir:           getEnv("UPLOAD_DIR", "./uploads"),
		SeedAdminName:       getEnv("SEED_ADMIN_NAME", "Admin Sirkula"),
		SeedAdminEmail:      strings.TrimSpace(os.Getenv("SEED_ADMIN_EMAIL")),
		SeedAdminPassword:   os.Getenv("SEED_ADMIN_PASSWORD"),
		EmbeddedPGPort:      pgPort,
		EmbeddedPGData:      getEnv("EMBEDDED_PG_DATA", ".pgdata"),
		AppDBPassword:       os.Getenv("APP_DB_PASSWORD"),
	}

	return cfg, nil
}

func (c *Config) IsProduction() bool {
	return c.Env == "production"
}

func ValidateSecret(name, value string, prod bool) error {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	if prod {
		if placeholderSecrets[lower] || strings.Contains(lower, "ganti") || strings.Contains(lower, "placeholder") {
			return fmt.Errorf("%s wajib diisi di produksi dan tidak boleh placeholder", name)
		}
		if len(trimmed) < 32 {
			return fmt.Errorf("%s minimal 32 karakter di produksi", name)
		}
		return nil
	}
	return nil
}

func (c *Config) ValidateForServer() error {
	if c.DatabaseURL == "" {
		return errors.New("DATABASE_URL wajib diisi")
	}
	if c.IsProduction() {
		if err := ValidateSecret("SESSION_SECRET", c.SessionSecret, true); err != nil {
			return err
		}
		if c.HRDataKey != "" {
			if err := ValidateSecret("HR_DATA_KEY", c.HRDataKey, true); err != nil {
				return err
			}
		}
		if c.BackupPassphrase != "" {
			if err := ValidateSecret("BACKUP_PASSPHRASE", c.BackupPassphrase, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Config) ValidateForSeed() error {
	if strings.TrimSpace(c.SeedAdminEmail) == "" {
		return errors.New("SEED_ADMIN_EMAIL wajib diisi")
	}
	if strings.TrimSpace(c.SeedAdminPassword) == "" {
		return errors.New("SEED_ADMIN_PASSWORD wajib diisi")
	}
	if c.IsProduction() {
		lower := strings.ToLower(strings.TrimSpace(c.SeedAdminPassword))
		if placeholderSecrets[lower] || len(c.SeedAdminPassword) < 12 {
			return errors.New("SEED_ADMIN_PASSWORD minimal 12 karakter dan bukan placeholder di produksi")
		}
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

// HRSecrets adalah rahasia penurun kunci enkripsi data pribadi karyawan. HR_DATA_KEY harus
// diisi sebelum data karyawan pertama; menggantinya membuat data lama tidak terbaca.
func (c *Config) HRSecrets() []string {
	if c.HRDataKey != "" {
		return []string{c.HRDataKey}
	}
	return []string{c.SessionSecret, c.BackupPassphrase}
}
