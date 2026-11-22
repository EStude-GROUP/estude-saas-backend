package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/progress"
	"github.com/EStude-IUH/estude-backend/internal/modules/studycoach"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type g10BrowserProvider struct{ g10Provider }

func (p *g10BrowserProvider) Generate(ctx context.Context, prompt string, schema any) (json.RawMessage, ai.Usage, error) {
	raw, _ := json.Marshal(schema)
	mode := ""
	if bytes.Contains(raw, []byte(`"knowledgeMap"`)) {
		mode = "bundle"
	}
	if bytes.Contains(raw, []byte(`"headline"`)) {
		mode = "class"
	}
	if bytes.Contains(raw, []byte(`"summary"`)) && !bytes.Contains(raw, []byte(`"questions"`)) && mode == "" {
		mode = "insight"
	}
	fixture := &g10Provider{mode: mode}
	return fixture.Generate(ctx, prompt, schema)
}
func g10BrowserStart(t *testing.T, ctx context.Context, tenant tenancy.Tenant, application *httpapi.Server) {
	teacher, e := application.Identity.Login(ctx, tenant, "teacher", "browser.teacher", password, "g10-source-fixture", "127.0.0.1")
	must(t, e)
	actor, e := application.Identity.Authenticate(ctx, tenant, teacher.AccessToken)
	must(t, e)
	pdf := g10PDF()
	upload, e := application.Content.Upload(ctx, tenant, actor, "library", uuid.Nil, content.UploadInput{FileName: "synthetic-g10.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf))})
	must(t, e)
	req, e := http.NewRequest("PUT", upload.UploadURL, bytes.NewReader(pdf))
	must(t, e)
	req.Header.Set("Content-Type", "application/pdf")
	response, e := http.DefaultClient.Do(req)
	must(t, e)
	_ = response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.StatusCode)
	}
	_, e = application.Content.Confirm(ctx, tenant, actor, upload.Material.ID)
	must(t, e)
	file := filepath.Join(t.TempDir(), "synthetic-g10.pdf")
	must(t, os.WriteFile(file, pdf, 0600))
	t.Setenv("ESTUDE_BROWSER_G10_PDF", file)
	dsn, e := url.Parse(os.Getenv("ESTUDE_TEST_OWNER_URL"))
	must(t, e)
	dsn.User = url.UserPassword("estude_worker", "local_worker_password")
	workerDB, e := database.Open(dsn.String())
	must(t, e)
	workerStore := tenancy.NewStore(workerDB)
	cache, options, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	aiService := &ailearning.Service{Store: workerStore, Storage: application.Storage, Provider: application.AILearning.Provider, Exams: &exams.Service{Store: workerStore, Storage: application.Storage, ReconcileProgress: (&progress.Service{Store: workerStore}).ReconcileTx}}
	studyService := &studycoach.Service{Store: workerStore, Storage: application.Storage, Provider: aiService.Provider, AI: aiService, InsightsEnabled: true}
	consumer := &jobs.Consumer{Store: workerStore, ExternalHandlers: map[string]jobs.ExternalHandler{studycoach.Processing: studyService.Handle, ailearning.ClassAnalysis: aiService.HandleClassAnalysis, ailearning.QuestionGeneration: aiService.HandleQuestionGeneration}}
	// A fixture-only queue carries references selected from the same durable
	// outbox; real Asynq/Redis/worker-role execution is used, with no SMTP/legacy jobs.
	server := asynq.NewServer(options, asynq.Config{Concurrency: 2, Queues: map[string]int{"g10-ui": 1}, ShutdownTimeout: 3 * time.Second, RetryDelayFunc: func(int, error, *asynq.Task) time.Duration { return time.Second }})
	mux := asynq.NewServeMux()
	mux.Handle(jobs.TaskType, consumer)
	must(t, server.Start(mux))
	client := asynq.NewClient(options)
	loopCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	failures := make(chan error, 1)
	go func() {
		defer close(done)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				rows := []jobs.Event{}
				e := application.Tenants.Within(loopCtx, tenant, func(tx *gorm.DB) error {
					return tx.Where("available_at<=now() AND event_type IN ? AND NOT EXISTS(SELECT 1 FROM consumed_events c WHERE c.event_id=outbox_events.id AND c.consumer=outbox_events.consumer)", []string{studycoach.Processing, ailearning.ClassAnalysis, ailearning.QuestionGeneration}).Order("occurred_at,id").Limit(10).Find(&rows).Error
				})
				if e != nil {
					if loopCtx.Err() != nil {
						return
					}
					select {
					case failures <- e:
					default:
					}
					return
				}
				for _, event := range rows {
					raw, _ := json.Marshal(jobs.Reference{TenantID: tenant.ID, EventID: event.ID, Version: 1, OperationID: event.OperationID})
					_, e = client.EnqueueContext(loopCtx, asynq.NewTask(jobs.TaskType, raw), asynq.Queue("g10-ui"), asynq.TaskID(jobs.TaskID(tenant.ID, event.ID)), asynq.MaxRetry(3), asynq.Timeout(jobs.TaskTimeout(event)), asynq.Retention(time.Hour))
					if e != nil && !strings.Contains(e.Error(), "task ID conflicts") {
						if e != asynq.ErrTaskIDConflict && loopCtx.Err() == nil {
							select {
							case failures <- fmt.Errorf("fixture queue: %w", e):
							default:
							}
							return
						}
					}
				}
			}
		}
	}()
	t.Cleanup(func() {
		stop()
		<-done
		server.Shutdown()
		_ = client.Close()
		_ = cache.Close()
		database.Close(workerDB)
		select {
		case e := <-failures:
			t.Error(e)
		default:
		}
	})
}
