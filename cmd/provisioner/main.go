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

	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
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
	for {
		jobCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		worked, err := control.ProcessProvision(jobCtx, db, host)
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
