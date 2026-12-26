package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	apidb "sirkula/api/db"
)

func OpenPool(ctx context.Context, connStr string) (*pgxpool.Pool, error) {
	if strings.TrimSpace(connStr) == "" {
		return nil, fmt.Errorf("database connection string kosong")
	}
	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// RunMigrations executes goose SQL migrations and River internal migrations using the migrate (superuser/DDL) URL.
func RunMigrations(ctx context.Context, migrateConnStr string) error {
	sqldb, err := sql.Open("pgx", migrateConnStr)
	if err != nil {
		return fmt.Errorf("buka koneksi migrasi: %w", err)
	}
	defer sqldb.Close()

	goose.SetBaseFS(apidb.MigrationsFS)
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set dialek goose: %w", err)
	}
	if err := goose.UpContext(ctx, sqldb, "migrations"); err != nil {
		return fmt.Errorf("jalankan migrasi goose: %w", err)
	}

	// River job queue tables
	pool, err := OpenPool(ctx, migrateConnStr)
	if err != nil {
		return fmt.Errorf("buka pool untuk river migrate: %w", err)
	}
	defer pool.Close()

	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("inisialisasi river migrator: %w", err)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("jalankan migrasi river: %w", err)
	}

	return nil
}

// EnsureAppRole creates/updates the least-privilege role sirkula_app.
// audit_log and doc_ledger_event only get SELECT, INSERT (INV-T10).
func EnsureAppRole(ctx context.Context, migrateConnStr, appRolePassword string) error {
	if strings.TrimSpace(appRolePassword) == "" {
		return fmt.Errorf("APP_DB_PASSWORD wajib diisi untuk role sirkula_app")
	}
	pool, err := OpenPool(ctx, migrateConnStr)
	if err != nil {
		return err
	}
	defer pool.Close()

	escapedPwd := strings.ReplaceAll(appRolePassword, "'", "''")
	sqlText := fmt.Sprintf(`
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'sirkula_app') THEN
        CREATE ROLE sirkula_app LOGIN PASSWORD '%s';
    ELSE
        ALTER ROLE sirkula_app WITH LOGIN PASSWORD '%s';
    END IF;
END $$;

GRANT USAGE ON SCHEMA public TO sirkula_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO sirkula_app;
GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA public TO sirkula_app;

-- Enforce append-only on audit_log and ledger tables (INV-T10)
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE audit_log FROM sirkula_app;
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE doc_ledger_event FROM sirkula_app;
GRANT SELECT, INSERT ON TABLE audit_log TO sirkula_app;
GRANT SELECT, INSERT ON TABLE doc_ledger_event TO sirkula_app;

DO $$
DECLARE
    tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['journal_entry', 'journal_line', 'stock_ledger', 'open_item_entry'] LOOP
        IF to_regclass('public.' || tbl) IS NOT NULL THEN
            EXECUTE format('REVOKE UPDATE, DELETE, TRUNCATE ON TABLE %%I FROM sirkula_app', tbl);
            EXECUTE format('GRANT SELECT, INSERT ON TABLE %%I TO sirkula_app', tbl);
        END IF;
    END LOOP;
END $$;

ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO sirkula_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO sirkula_app;
`, escapedPwd, escapedPwd)

	_, err = pool.Exec(ctx, sqlText)
	if err != nil {
		return fmt.Errorf("atur hak role sirkula_app: %w", err)
	}
	return nil
}
