// Command server runs the Qilian Hualong patrol collaboration platform.
package main

import (
	"context"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/qilian/patrol/internal/config"
	"github.com/qilian/patrol/internal/httpapi"
	"github.com/qilian/patrol/internal/scheduler"
	"github.com/qilian/patrol/internal/service"
	"github.com/qilian/patrol/internal/store"
)

func main() {
	cfg, err := config.Load("config.json")
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	st := store.New()
	if cfg.SnapshotPath != "" {
		if err := st.LoadFrom(cfg.SnapshotPath); err != nil {
			log.Printf("load snapshot: %v", err)
		}
	}

	svc := service.New(st, nil)
	h := httpapi.New(svc)

	sch := scheduler.New(svc, st, cfg.SweepInterval)
	if cfg.SnapshotPath != "" {
		sch = scheduler.New(svc, st, cfg.SweepInterval,
			scheduler.WithSnapshots(cfg.SnapshotPath, cfg.SnapshotInterval))
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	sch.Start(ctx)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("patrol platform listening on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}
	if err := sch.SnapshotNow(); err != nil {
		log.Printf("shutdown snapshot: %v", err)
	}
	log.Println("bye")
}
