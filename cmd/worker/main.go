package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"

	"estude.local/backend/internal/modules/academic"
	"estude.local/backend/internal/modules/assignments"
	"estude.local/backend/internal/modules/content"
	"estude.local/backend/internal/modules/exams"
	"estude.local/backend/internal/modules/identity"
	"estude.local/backend/internal/modules/notifications"
	"estude.local/backend/internal/modules/progress"
	"estude.local/backend/internal/modules/questionbank"
	"estude.local/backend/internal/platform/adapters"
	"estude.local/backend/internal/platform/config"
	"estude.local/backend/internal/platform/database"
	"estude.local/backend/internal/platform/jobs"
	"estude.local/backend/internal/platform/mailer"
	"estude.local/backend/internal/platform/telemetry"
	"estude.local/backend/internal/platform/tenancy"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker stopped")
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
	ctx := context.Background()
	if err := database.CheckRuntimeRole(ctx, db, "estude_worker"); err != nil {
		return err
	}
	if err := tenancy.CheckSchema(db, "control", "platform"); err != nil {
		return err
	}
	cache, queue, err := jobs.Redis(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer cache.Close()
	stopMetrics := telemetry.Serve(ctx, asynq.NewInspectorFromRedisClient(cache))
	defer stopMetrics()
	store := tenancy.NewStore(db)
	files, mail, err := adapters.Load(store, cfg.Environment == "production")
	if err != nil {
		return err
	}
	consumer := &jobs.Consumer{Store: store, Handlers: map[string]jobs.Handler{identity.UserCreated: notifications.HandleUserCreated, assignments.Changed: assignments.HandleChanged, assignments.Returned: assignments.HandleChanged, content.Changed: content.HandleChanged, academic.Changed: academic.HandleChanged, academic.EnrollmentChanged: academic.HandleChanged, academic.ParentLinkChanged: academic.HandleChanged}, ExternalHandlers: map[string]jobs.ExternalHandler{}}
	progressService := &progress.Service{Store: store}
	examService := &exams.Service{Store: store, Storage: files, ReconcileProgress: progressService.ReconcileTx}
	consumer.ExternalHandlers[exams.Expiration] = examService.HandleExpiration
	consumer.ExternalHandlers[exams.ExpirationSweep] = examService.HandleExpiration
	if mail != nil {
		consumer.ExternalHandlers[mailer.Requested] = mail.Handle
	}
	consumer.ExternalHandlers["platform.maintenance.v1"] = func(ctx context.Context, t tenancy.Tenant, e jobs.Event) error {
		var input struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(e.Payload, &input) != nil || input.Kind != "maintenance" {
			return asynq.SkipRetry
		}
		if err := store.Within(ctx, t, func(tx *gorm.DB) error { return jobs.Retain(tx) }); err != nil {
			return err
		}
		if err := store.Within(ctx, t, identity.Cleanup); err != nil {
			return err
		}
		if files != nil {
			assignmentService := &assignments.Service{Store: store, Storage: files}
			if _, err := assignmentService.CleanupUnusedFiles(ctx, t); err != nil {
				return err
			}
			if _, err := (&questionbank.Service{Store: store, Storage: files}).CleanupUnusedImages(ctx, t); err != nil {
				return err
			}
			if _, err := files.Cleanup(ctx, t); err != nil {
				return err
			}
		}
		if mail != nil {
			if err := mail.Recover(ctx, t); err != nil {
				return err
			}
			return mail.Expire(ctx, t)
		}
		return nil
	}
	server := asynq.NewServer(queue, asynq.Config{Concurrency: 8, Queues: map[string]int{"critical": 10, "events": 1}, ShutdownTimeout: 20 * time.Second, RetryDelayFunc: func(n int, e error, task *asynq.Task) time.Duration {
		return time.Duration(1<<min(n+1, 8)) * time.Second
	}, ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, t *asynq.Task, err error) {
		if !errors.Is(err, context.Canceled) {
			slog.Warn("task execution failed", "task_type", t.Type())
		}
	})})
	mux := asynq.NewServeMux()
	mux.Handle(jobs.TaskType, consumer)
	return server.Run(mux)
}
