package db

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
)

type EmbeddedInstance struct {
	pg       *embeddedpostgres.EmbeddedPostgres
	Port     uint32
	Database string
	Username string
	Password string
	DataPath string
}

// StartEmbeddedV17 launches an isolated embedded PostgreSQL 17 instance inside the project directory.
func StartEmbeddedV17(dataDir string, port uint32, database, username, password string) (*EmbeddedInstance, error) {
	absDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return nil, err
	}
	runtimeDir := filepath.Join(absDir, "runtime")
	pgDataDir := filepath.Join(absDir, "data")
	cacheDir := filepath.Join(filepath.Dir(absDir), ".pgcache")
	_ = os.MkdirAll(cacheDir, 0o700)

	cfg := embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V17).
		Port(port).
		Database(database).
		Username(username).
		Password(password).
		DataPath(pgDataDir).
		RuntimePath(runtimeDir).
		CachePath(cacheDir).
		StartTimeout(30 * time.Second).
		Logger(nil)

	pg := embeddedpostgres.NewDatabase(cfg)
	if err := pg.Start(); err != nil {
		return nil, fmt.Errorf("gagal menjalankan embedded postgres v17 di port %d: %w", port, err)
	}

	return &EmbeddedInstance{
		pg:       pg,
		Port:     port,
		Database: database,
		Username: username,
		Password: password,
		DataPath: absDir,
	}, nil
}

func (e *EmbeddedInstance) ConnString() string {
	return fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/%s?sslmode=disable", e.Username, e.Password, e.Port, e.Database)
}

func (e *EmbeddedInstance) AppConnString(appRole, appPassword string) string {
	return fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/%s?sslmode=disable", appRole, appPassword, e.Port, e.Database)
}

func (e *EmbeddedInstance) Stop() error {
	if e == nil || e.pg == nil {
		return nil
	}
	return e.pg.Stop()
}
