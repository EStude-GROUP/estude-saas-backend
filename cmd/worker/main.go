package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/assignments"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/learning"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/modules/onlinesessions"
	"github.com/EStude-IUH/estude-backend/internal/modules/progress"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/modules/studycoach"
	"github.com/EStude-IUH/estude-backend/internal/platform/adapters"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/mailer"
	"github.com/EStude-IUH/estude-backend/internal/platform/telemetry"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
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
	cfg, err := config.LoadWorker()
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
	store.OutboxCommitted = (&jobs.Signals{Redis: cache}).Notify
	files, mail, err := adapters.Load(store, cfg.Environment == "production")
	if err != nil {
		return err
	}
	consumer := &jobs.Consumer{Store: store, Handlers: map[string]jobs.Handler{identity.UserCreated: notifications.HandleUserCreated, assignments.Changed: assignments.HandleChanged, assignments.Returned: assignments.HandleChanged, content.Changed: content.HandleChanged, academic.Changed: academic.HandleChanged, academic.EnrollmentChanged: academic.HandleChanged, academic.ParentLinkChanged: academic.HandleChanged}, ExternalHandlers: map[string]jobs.ExternalHandler{}}
	consumer.Handlers[onlinesessions.Reminder] = onlinesessions.HandleReminder
	aiService := &ailearning.Service{Store: store, Storage: files, Provider: ai.FromEnv()}
	studyService := &studycoach.Service{Store: store, Storage: files, Provider: aiService.Provider, AI: aiService, InsightsEnabled: os.Getenv("STUDY_COACH_INSIGHTS_ENABLED") == "true"}
	consumer.ExternalHandlers[studycoach.Processing] = studyService.Handle
	progressService := &progress.Service{Store: store}
	examService := &exams.Service{Store: store, Storage: files, ReconcileProgress: progressService.ReconcileTx}
	aiService.Exams = examService
	learningService := &learning.Service{Store: store, Exams: examService, AI: aiService, Storage: files}
	consumer.ExternalHandlers[learning.SupportRefresh] = learningService.HandleScheduled
	consumer.ExternalHandlers[learning.ReviewReminder] = learningService.HandleScheduled
	consumer.ExternalHandlers[ailearning.ClassAnalysis] = aiService.HandleClassAnalysis
	consumer.ExternalHandlers[ailearning.QuestionGeneration] = aiService.HandleQuestionGeneration
	consumer.ExternalHandlers[exams.Expiration] = examService.HandleExpiration
	consumer.ExternalHandlers[exams.ExpirationSweep] = examService.HandleExpiration
	if mail != nil {
		consumer.ExternalHandlers[mailer.Requested] = mail.Handle
	}
	consumer.ExternalHandlers["platform.question-trash.v1"] = func(ctx context.Context, t tenancy.Tenant, e jobs.Event) error {
		var input struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(e.Payload, &input) != nil || input.Kind != "question-trash" {
			return asynq.SkipRetry
		}
		questions, folders, err := (&questionbank.Service{Store: store, Storage: files}).PurgeTrash(ctx, t)
		if err == nil && (questions > 0 || folders > 0) {
			slog.Info("question trash purged", "tenant_id", t.ID, "questions", questions, "folders", folders)
		}
		return err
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
		if deleted, err := (&academic.Service{Store: store}).CleanupActivityLog(ctx, t, time.Now().UTC()); err != nil {
			return err
		} else if deleted > 0 {
			slog.Info("activity journal cleaned", "tenant_id", t.ID, "entries", deleted)
		}
		if err := (&ailearning.Service{Store: store}).Recover(ctx, t); err != nil {
			return err
		}
		if err := aiService.RecoverQuestionJobs(ctx, t); err != nil {
			return err
		}
		if err := aiService.RecoverAnalyses(ctx, t); err != nil {
			return err
		}
		if err := studyService.Recover(ctx, t); err != nil {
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
