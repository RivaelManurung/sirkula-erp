package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/riverqueue/river"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
	"sirkula/api/internal/jobs"
	"sirkula/api/internal/system"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}
	if cfg.DatabaseURL == "" {
		log.Fatalf("DATABASE_URL wajib diisi")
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

	workers := river.NewWorkers()
	river.AddWorker(workers, &jobs.InvariantCheckWorker{Pool: pool})
	river.AddWorker(workers, &jobs.BackupWorker{Pool: pool, SystemSvc: sysSvc})

	var periodicJobs []*river.PeriodicJob
	if cfg.BackupAutoEnabled {
		periodicJobs = append(periodicJobs, river.NewPeriodicJob(
			river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) {
				return jobs.BackupArgs{}, &river.InsertOpts{MaxAttempts: 3}
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		))
		log.Printf("auto backup periodic job enabled (interval=24h)")
	}

	jobSvc, err := jobs.NewServiceWithPeriodic(pool, workers, periodicJobs)
	if err != nil {
		log.Fatalf("river worker init error: %v", err)
	}

	runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := jobSvc.Client().Start(runCtx); err != nil {
		log.Fatalf("river worker start error: %v", err)
	}
	log.Printf("sirkula worker started (env=%s)", cfg.Env)

	<-runCtx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = jobSvc.Client().Stop(shutdownCtx)
}
