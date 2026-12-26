package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
	"sirkula/api/internal/httpapi"
	"sirkula/api/internal/jobs"
	"sirkula/api/internal/system"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}
	if err := cfg.ValidateForServer(); err != nil {
		log.Fatalf("invalid config: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	pool, err := db.OpenPool(ctx, cfg.DatabaseURL)
	cancel()
	if err != nil {
		log.Fatalf("database connect error: %v", err)
	}
	defer pool.Close()

	authSvc := auth.NewService(pool, cfg.SessionTTL)
	sysSvc := system.NewService(pool, authSvc, cfg.BackupDir, cfg.BackupPassphrase)
	sysSvc.SetBackupOffsiteDir(cfg.BackupOffsiteDir)
	jobSvc, err := jobs.NewService(pool, nil)
	if err != nil {
		log.Fatalf("river client error: %v", err)
	}

	router := httpapi.NewRouter(cfg, pool, authSvc, sysSvc, jobSvc)
	srv := &http.Server{
		Addr:              cfg.APIAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("sirkula api listening on http://%s (env=%s)", cfg.APIAddr, cfg.Env)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
}
