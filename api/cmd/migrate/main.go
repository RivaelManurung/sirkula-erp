package main

import (
	"context"
	"log"
	"time"

	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}
	if cfg.DatabaseMigrateURL == "" {
		log.Fatalf("DATABASE_MIGRATE_URL wajib diisi untuk migrasi")
	}
	if err := cfg.ValidateForSeed(); err != nil {
		log.Fatalf("seed config error: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := db.RunMigrations(ctx, cfg.DatabaseMigrateURL); err != nil {
		log.Fatalf("migrate error: %v", err)
	}
	if cfg.AppDBPassword != "" {
		if err := db.EnsureAppRole(ctx, cfg.DatabaseMigrateURL, cfg.AppDBPassword); err != nil {
			log.Fatalf("ensure app role error: %v", err)
		}
	}
	if err := db.SeedF0(ctx, cfg.DatabaseMigrateURL, db.SeedOptions{
		AdminName:     cfg.SeedAdminName,
		AdminEmail:    cfg.SeedAdminEmail,
		AdminPassword: cfg.SeedAdminPassword,
	}); err != nil {
		log.Fatalf("seed error: %v", err)
	}
	log.Println("migrasi, role sirkula_app, dan seed F0 selesai")
}
