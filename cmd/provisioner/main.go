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
	"github.com/EStude-IUH/estude-backend/internal/modules/contracts"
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
	provider := contracts.ProviderFromEnv()
	if !provider.Configured() {
		slog.Warn("CONTRACT_PROVIDER_* is not configured; issued contracts will carry placeholder company details")
	}
	contractMail := contracts.SenderFromEnv()
	if contractMail == nil {
		slog.Warn("SMTP is not configured; contracts are issued but e-mail stays pending")
	}
	publicURL := os.Getenv("BILLING_PUBLIC_URL")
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
		// Contracts follow payment: issue, attach the school once it exists, then e-mail.
		if _, contractErr := contracts.IssuePending(jobCtx, db, provider); contractErr != nil && ctx.Err() == nil {
			slog.Error("contract issuing failed; it will be retried")
		}
		if linkErr := contracts.LinkTenants(jobCtx, db); linkErr != nil && ctx.Err() == nil {
			slog.Error("linking contracts to schools failed")
		}
		if _, mailErr := contracts.SendPending(jobCtx, db, contractMail, publicURL); mailErr != nil && ctx.Err() == nil {
			slog.Error("contract e-mail failed; it will be retried")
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
