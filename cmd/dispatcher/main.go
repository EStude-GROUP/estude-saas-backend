package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"estude.local/backend/internal/platform/config"
	"estude.local/backend/internal/platform/database"
	"estude.local/backend/internal/platform/jobs"
	"estude.local/backend/internal/platform/telemetry"
	"estude.local/backend/internal/platform/tenancy"
	"github.com/hibiken/asynq"
)

func main() {
	if err := run(); err != nil {
		slog.Error("dispatcher stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer database.Close(db)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := database.CheckRuntimeRole(ctx, db, "estude_dispatcher"); err != nil {
		return err
	}
	cache, queue, err := jobs.Redis(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer cache.Close()
	client := asynq.NewClient(queue)
	defer client.Close()
	if err := tenancy.CheckSchema(db, "control", "platform"); err != nil {
		return err
	}
	inspector := asynq.NewInspectorFromRedisClient(cache)
	stopMetrics := telemetry.Serve(ctx, inspector)
	defer stopMetrics()
	dispatcher := &jobs.Dispatcher{DB: db, Client: client, Inspector: inspector}
	lastReconcile := time.Time{}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if _, err := dispatcher.Once(ctx); err != nil && ctx.Err() == nil {
			slog.Error("outbox poll failed")
		}
		if time.Since(lastReconcile) > time.Minute {
			if _, err := dispatcher.Reconcile(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("outbox reconciliation failed")
			}
			lastReconcile = time.Now()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
