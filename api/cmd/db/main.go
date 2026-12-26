package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"

	"sirkula/api/internal/config"
	"sirkula/api/internal/db"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}
	pgPassword := os.Getenv("POSTGRES_PASSWORD")
	if pgPassword == "" {
		pgPassword = "postgres"
	}
	inst, err := db.StartEmbeddedV17(cfg.EmbeddedPGData, cfg.EmbeddedPGPort, "sirkula", "postgres", pgPassword)
	if err != nil {
		log.Fatalf("embedded postgres error: %v", err)
	}
	defer func() {
		if err := inst.Stop(); err != nil {
			log.Printf("stop embedded postgres warning: %v", err)
		}
	}()
	log.Printf("embedded postgres v17 aktif di 127.0.0.1:%d (data=%s)", inst.Port, inst.DataPath)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
}
