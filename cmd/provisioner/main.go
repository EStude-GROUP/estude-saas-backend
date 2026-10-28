// Provisioner is an explicit privileged deployment, never part of api/worker.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/billing"
	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/domainprovision"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
)

func main() {
	if err := run(); err != nil {
		slog.Error("provisioner stopped; verify migrations and owner credentials")
		os.Exit(1)
	}
}
func run() error {
	dsn, err := config.DatabaseDSN("MIGRATION_")
	if err != nil {
		return err
	}
	base := os.Getenv("BASE_DOMAIN")
	if base == "" {
		base = "localhost"
	}
	host, err := tenancy.Hostname(base)
	if err != nil || strings.Contains(base, ":") {
		return errors.New("invalid base domain")
	}
	db, err := database.Open(dsn)
	if err != nil {
		return err
	}
	defer database.Close(db)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := tenancy.CheckSchema(db.WithContext(ctx), "control", "platform"); err != nil {
		return err
	}
	domainConfig, err := domainprovision.FromEnv()
	if err != nil {
		return err
	}
	domains := domainprovision.New(domainConfig)
	var lastSweep time.Time
	for {
		jobCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		worked, err := control.ProcessProvision(jobCtx, db, host)
		if !worked && err == nil {
			// Paid purchases next; then the periodic billing sweep.
			worked, err = billing.ProcessPaidOrders(jobCtx, db, host)
			if err != nil && ctx.Err() == nil {
				slog.Error("paid-order fulfilment failed; order remains pending")
			}
		}
		if _, domainErr := domainprovision.Process(jobCtx, db, domains); domainErr != nil && ctx.Err() == nil {
			slog.Error("domain provisioning database operation failed")
		}
		if _, cleanupErr := domainprovision.ProcessCleanup(jobCtx, db, domains); cleanupErr != nil && ctx.Err() == nil {
			slog.Error("domain cleanup database operation failed")
		}
		if time.Since(lastSweep) > time.Minute {
			lastSweep = time.Now()
			if orders, subs, sweepErr := billing.Sweep(jobCtx, db); sweepErr != nil {
				slog.Error("billing sweep failed")
			} else if orders+subs > 0 {
				slog.Info("billing sweep", "expired_orders", orders, "expired_subscriptions", subs)
			}
		}
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Error("provisioning transaction failed; request remains pending")
		}
		if ctx.Err() != nil {
			return nil
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
	}
}
