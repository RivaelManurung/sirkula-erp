package main

import (
	"context"
	"flag"
	"log"
	"time"

	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
)

func main() {
	noSeed := flag.Bool("no-seed", false, "jalankan migrasi tanpa seed F0 (untuk pemulihan/restore)")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}
	if cfg.DatabaseMigrateURL == "" {
		log.Fatalf("DATABASE_MIGRATE_URL wajib diisi untuk migrasi")
	}
	if !*noSeed {
		if err := cfg.ValidateForSeed(); err != nil {
			log.Fatalf("seed config error: %v", err)
		}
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
	if *noSeed {
		log.Println("migrasi dan role sirkula_app selesai tanpa seed (-no-seed); siap untuk restore")
		return
	}
	if err := db.SeedCore(ctx, cfg.DatabaseMigrateURL, db.SeedOptions{
		AdminName:     cfg.SeedAdminName,
		AdminEmail:    cfg.SeedAdminEmail,
		AdminPassword: cfg.SeedAdminPassword,
	}); err != nil {
		log.Fatalf("seed error: %v", err)
	}
	if err := db.SeedMaster(ctx, cfg.DatabaseMigrateURL); err != nil {
		log.Fatalf("seed f1 error: %v", err)
	}
	if err := db.SeedPurchasing(ctx, cfg.DatabaseMigrateURL); err != nil {
		log.Fatalf("seed f2 error: %v", err)
	}
	if err := db.SeedSales(ctx, cfg.DatabaseMigrateURL); err != nil {
		log.Fatalf("seed f3 error: %v", err)
	}
	if err := db.SeedFinance(ctx, cfg.DatabaseMigrateURL); err != nil {
		log.Fatalf("seed f4 error: %v", err)
	}
	if err := db.SeedCommerce(ctx, cfg.DatabaseMigrateURL); err != nil {
		log.Fatalf("seed f5 error: %v", err)
	}
	if err := db.SeedEnterprise(ctx, cfg.DatabaseMigrateURL); err != nil {
		log.Fatalf("seed f6 error: %v", err)
	}
	log.Println("migrasi, role sirkula_app, seed F0, F1, F2, F3, F4, F5, dan F6 selesai")
}
