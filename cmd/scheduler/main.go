package main

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/learning"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"gorm.io/gorm"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if err := run(); err != nil {
		slog.Error("scheduler stopped")
		os.Exit(1)
	}
}
func run() error {
	cfg, err := config.LoadWorker()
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
	if err := database.CheckRuntimeRole(ctx, db, "estude_worker"); err != nil {
		return err
	}
	cache, _, err := jobs.Redis(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer cache.Close()
	store := tenancy.NewStore(db)
	store.OutboxCommitted = (&jobs.Signals{Redis: cache}).Notify
	years := &academic.Service{Store: store}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		var tenants []tenancy.Tenant
		if err := db.WithContext(ctx).Where("status='ACTIVE'").Find(&tenants).Error; err != nil {
			return err
		}
		bucket := time.Now().UTC().Truncate(5 * time.Minute)
		for _, t := range tenants {
			if err := store.Within(ctx, t, func(tx *gorm.DB) error {
				if e := jobs.Tick(tx, "maintenance", bucket); e != nil {
					return e
				}
				// Once a day: purge question-bank trash older than the retention window.
				if e := jobs.Tick(tx, "question-trash", time.Now().UTC().Truncate(24*time.Hour)); e != nil {
					return e
				}
				if e := exams.ScheduleSweepTx(tx, t, time.Now().UTC()); e != nil {
					return e
				}
				return learning.ScheduleTx(tx, t, time.Now().UTC())
			}); err != nil && ctx.Err() == nil {
				slog.Warn("scheduler tenant tick failed", "tenant_id", t.ID)
			}
			// Separate transaction: a slow or failing promotion must not undo the ticks above.
			if ran, err := years.RunDuePromotion(ctx, t); err != nil {
				if ctx.Err() == nil {
					slog.Warn("year promotion will be retried", "tenant_id", t.ID)
				}
			} else if ran != nil {
				slog.Info("year promotion finished", "tenant_id", t.ID, "promotion_id", ran.ID, "status", ran.Status)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
