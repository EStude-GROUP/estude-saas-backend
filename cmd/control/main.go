package main

import (
	"context"
	"errors"
	"github.com/hibiken/asynq"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/billing"
	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/platform/backup"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
)

func main() {
	if err := run(); err != nil {
		slog.Error("control API stopped")
		os.Exit(1)
	}
}
func run() error {
	cfg, err := config.LoadControl()
	if err != nil {
		return err
	}
	if len(cfg.PlatformJWTSecret) < 32 || strings.HasPrefix(cfg.PlatformJWTSecret, "replace-with") || cfg.PlatformJWTSecret == cfg.JWTSecret {
		return errors.New("PLATFORM_JWT_SECRET must be independent and at least 32 bytes")
	}
	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer database.Close(db)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := database.CheckRuntimeRole(ctx, db, "estude_control"); err != nil {
		return err
	}
	cache, queueOpt, err := jobs.Redis(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer cache.Close()
	inspector := asynq.NewInspector(queueOpt)
	defer inspector.Close()
	billingService, err := billing.NewFromEnv(db, cfg.Environment == "production", true)
	if err != nil {
		return err
	}
	billingService.LookupSecret = cfg.PlatformJWTSecret
	backups, err := backup.NewInventoryFromEnv()
	if err != nil {
		return err
	}
	app := &httpapi.Server{Billing: billingService, Backups: backups, Config: cfg, DB: db, Redis: cache, Control: &control.Service{DB: db, Inspector: inspector, Secret: cfg.PlatformJWTSecret, Issuer: cfg.JWTIssuer, DefaultBaseDomain: cfg.BaseDomain}}
	address := os.Getenv("CONTROL_HTTP_ADDR")
	if address == "" {
		address = ":8092"
	}
	server := &http.Server{Addr: address, Handler: app.Router(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	errs := make(chan error, 1)
	go func() { errs <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	case err := <-errs:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
