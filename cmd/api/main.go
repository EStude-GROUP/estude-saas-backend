package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/billing"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/adapters"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API stopped", "error", err)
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
	if err := database.CheckRuntimeRole(ctx, db, "estude_api"); err != nil {
		return err
	}
	cache, _, err := jobs.Redis(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer cache.Close()
	if err := cache.Ping(ctx).Err(); err != nil {
		return err
	}
	store := tenancy.NewStore(db)
	store.OutboxCommitted = (&jobs.Signals{Redis: cache}).Notify
	files, mail, err := adapters.Load(store, cfg.Environment == "production")
	if err != nil {
		return err
	}
	billingService, err := billing.NewFromEnv(db, cfg.Environment == "production", false)
	if err != nil {
		return err
	}
	application := &httpapi.Server{Billing: billingService, Storage: files, Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: &identity.Service{Store: store, Tokens: security.Tokens{Config: cfg}, Config: cfg, Mail: mail, Storage: files, OTPSecret: cfg.OTPSecret}}
	server := &http.Server{Addr: cfg.Address, Handler: application.Router(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 135 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	errorsCh := make(chan error, 1)
	go func() { slog.Info("Go API listening", "address", cfg.Address); errorsCh <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	case err := <-errorsCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
