package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
	"sirkula/api/internal/system"
)

func main() {
	filePath := flag.String("file", "", "Path ke file backup terenkripsi (.enc)")
	passphrase := flag.String("passphrase", "", "Passphrase backup (default env BACKUP_PASSPHRASE)")
	dbURL := flag.String("db", "", "Database URL target kosong (default env DATABASE_URL)")
	expectedSHA := flag.String("sha256", "", "Checksum SHA-256 yang diharapkan (opsional)")
	flag.Parse()

	cfg, _ := config.Load()

	targetFile := strings.TrimSpace(*filePath)
	if targetFile == "" {
		log.Fatalf("flag -file wajib diisi")
	}

	targetPass := *passphrase
	if targetPass == "" && cfg != nil {
		targetPass = cfg.BackupPassphrase
	}
	if strings.TrimSpace(targetPass) == "" {
		log.Fatalf("passphrase wajib diisi via -passphrase atau env BACKUP_PASSPHRASE")
	}

	targetDB := strings.TrimSpace(*dbURL)
	if targetDB == "" && cfg != nil {
		targetDB = cfg.DatabaseURL
	}
	if targetDB == "" {
		log.Fatalf("database URL wajib diisi via -db atau env DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	pool, err := db.OpenPool(ctx, targetDB)
	if err != nil {
		log.Fatalf("gagal membuka database target: %v", err)
	}
	defer pool.Close()

	log.Printf("memulihkan backup %s ke database target...", targetFile)
	if err := system.RestoreEncryptedBackup(ctx, pool, targetFile, targetPass, strings.TrimSpace(*expectedSHA)); err != nil {
		log.Fatalf("restore gagal: %v", err)
	}
	log.Printf("restore selesai, menjalankan pemeriksaan invariant F0...")

	report, err := system.RunCoreInvariants(ctx, pool)
	if err != nil {
		log.Fatalf("gagal menjalankan pemeriksaan invariant: %v", err)
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		fmt.Printf("ok=%v\n", report.OK)
	}

	if !report.OK {
		log.Printf("PERINGATAN: ada invariant yang gagal setelah restore")
		os.Exit(1)
	}
	log.Printf("semua invariant F0 lolos")
}
