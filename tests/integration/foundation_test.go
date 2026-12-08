package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
)

const password = "IntegrationPass123!"

func TestSaaSFoundation(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-integration.sh for isolated PostgreSQL + Redis acceptance")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing mutation tests outside explicitly isolated estude_saas_test")
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close(owner)
	if err := tenancy.MigrateControl(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := tenancy.MigrateControl(ctx, owner); err != nil {
		t.Fatal("control migrations are not repeatable:", err)
	}
	tenantA := provision(t, owner, "school-a-"+uuid.NewString()[:8], "School A")
	tenantB := provision(t, owner, "school-b-"+uuid.NewString()[:8], "School B")
	if err := tenancy.UpgradeAll(ctx, owner); err != nil {
		t.Fatal(err)
	}
	connect := func(role, pass string) *gorm.DB {
		copy := *u
		copy.User = url.UserPassword(role, pass)
		db, err := database.Open(copy.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { database.Close(db) })
		if err := database.CheckRuntimeRole(ctx, db, role); err != nil {
			t.Fatal(err)
		}
		return db
	}
	api := connect("estude_api", "local_api_password")
	worker := connect("estude_worker", "local_worker_password")
	dispatcherDB := connect("estude_dispatcher", "local_dispatcher_password")
	store := tenancy.NewStore(api)
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("test-secret-", 4), JWTIssuer: "test", JWTAudience: "web", AccessTTL: time.Minute, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	var loginA, loginB identity.LoginResult

	t.Run("database_roles_and_transaction_isolation", func(t *testing.T) {
		var count int64
		if err := api.Table(`"` + tenantA.SchemaName + `".users`).Count(&count).Error; err == nil {
			t.Fatal("unscoped API role read tenant data")
		}
		if err := store.Within(ctx, tenantA, func(tx *gorm.DB) error { return tx.Table(`"` + tenantB.SchemaName + `".users`).Count(&count).Error }); err == nil {
			t.Fatal("tenant A role read tenant B schema")
		}
		if err := store.Within(ctx, tenantA, func(tx *gorm.DB) error { return tx.Exec(`CREATE TABLE forbidden (id integer)`).Error }); err == nil {
			t.Fatal("runtime role has DDL privileges")
		}
		pool, _ := api.DB()
		pool.SetMaxOpenConns(1)
		pool.SetMaxIdleConns(1)
		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				tenant, expected := tenantA, "School A"
				if i%2 == 1 {
					tenant, expected = tenantB, "School B"
				}
				err := store.Within(ctx, tenant, func(tx *gorm.DB) error {
					var user identity.User
					if err := tx.Take(&user).Error; err != nil {
						return err
					}
					if user.FullName != expected {
						return fmt.Errorf("tenant leakage: expected %s, got %s", expected, user.FullName)
					}
					return nil
				})
				if err != nil {
					t.Error(err)
				}
			}(i)
		}
		wg.Wait()
		var state struct{ CurrentUser, Path string }
		if err := api.Raw(`SELECT current_user, current_setting('search_path') AS path`).Scan(&state).Error; err != nil {
			t.Fatal(err)
		}
		if state.CurrentUser != "estude_api" || strings.Contains(state.Path, "tenant_") {
			t.Fatalf("connection retained tenant state: %+v", state)
		}
		if err := database.CheckRuntimeRole(ctx, owner, "estude_api"); err == nil {
			t.Fatal("owner accepted as API login")
		}
	})

	t.Run("single_database_role_local_mode", func(t *testing.T) {
		t.Setenv("APP_ENV", "development")
		t.Setenv("DATABASE_ROLE_MODE", "single")
		t.Setenv("DATABASE_URL", dsn)
		for _, expected := range []string{"estude_api", "estude_worker", "estude_dispatcher"} {
			if err := database.CheckRuntimeRole(ctx, owner, expected); err != nil {
				t.Fatal("local shared owner rejected", err)
			}
		}
		if err := database.CheckRuntimeRole(ctx, api, "estude_worker"); err == nil {
			t.Fatal("single mode accepted a different login from its configured user")
		}
		if err := database.CheckRuntimeRole(ctx, owner, "estude_control"); err == nil {
			t.Fatal("single mode admitted owner credentials into control")
		}
		sharedStore := tenancy.NewStore(owner)
		if err := sharedStore.Within(ctx, tenantA, func(tx *gorm.DB) error {
			var role string
			if err := tx.Raw("SELECT current_user").Scan(&role).Error; err != nil {
				return err
			}
			if role != tenancy.Role(tenantA.ID) {
				return errors.New("shared connection did not switch to the tenant role")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := sharedStore.Within(ctx, tenantA, func(tx *gorm.DB) error {
			var count int64
			return tx.Table(`"` + tenantB.SchemaName + `".users`).Count(&count).Error
		}); err == nil {
			t.Fatal("shared owner transaction crossed tenant schemas")
		}
		if err := sharedStore.Within(ctx, tenantA, func(tx *gorm.DB) error {
			return tx.Exec("CREATE TABLE forbidden_shared_runtime (id integer)").Error
		}); err == nil {
			t.Fatal("shared owner transaction retained DDL privileges inside a tenant")
		}
		t.Setenv("APP_ENV", "production")
		if err := database.CheckRuntimeRole(ctx, owner, "estude_api"); err == nil {
			t.Fatal("production accepted the shared owner mode")
		}
	})

	t.Run("tenant_provisioning_rolls_back_atomically", func(t *testing.T) {
		slug := "fail-" + uuid.NewString()[:8]
		var failed tenancy.Tenant
		_, err := tenancy.Provision(ctx, owner, tenancy.ProvisionInput{Slug: slug, Name: "Rollback", BaseDomain: "localhost", Operator: "integration"}, func(tx *gorm.DB, tenant tenancy.Tenant) error {
			failed = tenant
			return errors.New("injected bootstrap failure")
		})
		if err == nil {
			t.Fatal("expected rollback")
		}
		var count int64
		if err := owner.Model(&tenancy.Tenant{}).Where("slug = ?", slug).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("tenant row escaped rollback", err)
		}
		owner.Raw(`SELECT count(*) FROM pg_roles WHERE rolname = ?`, tenancy.Role(failed.ID)).Scan(&count)
		if count != 0 {
			t.Fatal("tenant role escaped rollback")
		}
		owner.Raw(`SELECT count(*) FROM pg_namespace WHERE nspname = ?`, failed.SchemaName).Scan(&count)
		if count != 0 {
			t.Fatal("schema escaped rollback")
		}
	})

	t.Run("tenant_bound_login_sessions_and_refresh_reuse", func(t *testing.T) {
		loginA, err = auth.Login(ctx, tenantA, "admin", "admin", password, "integration", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		loginB, err = auth.Login(ctx, tenantB, "admin", "admin", password, "integration", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		if loginA.User.ID == loginB.User.ID {
			t.Fatal("users unexpectedly shared across tenants")
		}
		if _, err := auth.Authenticate(ctx, tenantB, loginA.AccessToken); !errors.Is(err, identity.ErrSession) {
			t.Fatal("cross-tenant token accepted", err)
		}
		if _, err := auth.Login(ctx, tenantA, "teacher", "admin", password, "integration", "127.0.0.1"); !errors.Is(err, identity.ErrCredentials) {
			t.Fatal("wrong portal accepted", err)
		}
		rotated, err := auth.Refresh(ctx, tenantA, "admin", loginA.RefreshToken)
		if err != nil {
			t.Fatal(err)
		}
		if rotated.RefreshToken == loginA.RefreshToken {
			t.Fatal("refresh token not rotated")
		}
		if _, err := auth.Refresh(ctx, tenantA, "admin", loginA.RefreshToken); !errors.Is(err, identity.ErrSession) {
			t.Fatal("refresh reuse accepted", err)
		}
		if _, err := auth.Authenticate(ctx, tenantA, rotated.AccessToken); !errors.Is(err, identity.ErrSession) {
			t.Fatal("reuse did not revoke session", err)
		}
		loginA, err = auth.Login(ctx, tenantA, "admin", "admin", password, "integration", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
	})

	cache, redisOptions, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	cfg.CORSOrigins = []string{"http://admin-" + tenantB.Slug + ".localhost"}
	server := (&httpapi.Server{Config: cfg, DB: api, Redis: cache, Tenants: store, Identity: auth}).Router()
	request := func(host, path, token string, extra map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = host
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		return w
	}

	t.Run("http_host_spoofing_cross_tenant_and_permission_revocation", func(t *testing.T) {
		if w := request("admin-"+tenantA.Slug+".localhost", "/api/v1/auth/me", loginA.AccessToken, map[string]string{"Origin": "http://admin-" + tenantB.Slug + ".localhost"}); w.Code != 403 {
			t.Fatal("cross-tenant Origin accepted", w.Code)
		}
		if w := request("admin-"+tenantA.Slug+".localhost", "/api/v1/auth/me", loginA.AccessToken, nil); w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if w := request("admin-"+tenantB.Slug+".localhost", "/api/v1/auth/me", loginA.AccessToken, nil); w.Code != 401 {
			t.Fatal("HTTP cross-tenant access accepted", w.Code)
		}
		if w := request("attacker.localhost", "/api/v1/auth/me", loginA.AccessToken, map[string]string{"X-Forwarded-Host": "admin-" + tenantA.Slug + ".localhost", "X-Tenant-Slug": tenantA.Slug}); w.Code != 404 {
			t.Fatal("untrusted tenant headers accepted", w.Code)
		}
		if w := request("admin-"+tenantA.Slug+".localhost", "/api/v1/permissions/catalog", loginA.AccessToken, nil); w.Code != 200 {
			t.Fatal("default admin missing permissions", w.Code, w.Body.String())
		}
		if err := store.Within(ctx, tenantA, func(tx *gorm.DB) error {
			return tx.Exec(`INSERT INTO user_permission_assignments (user_id) VALUES (?)`, loginA.User.ID).Error
		}); err != nil {
			t.Fatal(err)
		}
		if w := request("admin-"+tenantA.Slug+".localhost", "/api/v1/permissions/catalog", loginA.AccessToken, nil); w.Code != 403 {
			t.Fatal("permission revocation not immediate", w.Code)
		}
		if w := request("admin-"+tenantA.Slug+".localhost", "/api/v1/auth/sessions", loginA.AccessToken, nil); w.Code != 200 {
			t.Fatal("self-service blocked after permissions removed", w.Code)
		}
	})

	t.Run("http_login_cookie_contract_and_strict_json", func(t *testing.T) {
		doLogin := func(body string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/admin/login", strings.NewReader(body))
			req.Host = "admin-" + tenantB.Slug + ".localhost:8091"
			req.Header.Set("Origin", "http://"+req.Host)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			server.ServeHTTP(w, req)
			return w
		}
		w := doLogin(`{"accountName":"admin","password":"` + password + `"}`)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Domain != "" || cookies[0].Path != "/api/v1/auth" || cookies[0].SameSite != http.SameSiteStrictMode {
			t.Fatal("unsafe refresh cookie", cookies)
		}
		if strings.Contains(w.Body.String(), cookies[0].Value) || strings.Contains(w.Body.String(), "passwordHash") || strings.Contains(w.Body.String(), "refreshToken") {
			t.Fatal("credential material leaked into response")
		}
		if w := doLogin(`{"accountName":"admin","password":"` + password + `","schema":"public"}`); w.Code != 400 {
			t.Fatal("unknown JSON field accepted", w.Code)
		}
		if w := doLogin(`{"accountName":"admin","password":"` + password + `"} {}`); w.Code != 400 {
			t.Fatal("trailing JSON accepted", w.Code)
		}
	})

	consumer := &jobs.Consumer{Store: tenancy.NewStore(worker), Name: "notifications.v1", Handlers: map[string]jobs.Handler{identity.UserCreated: notifications.HandleUserCreated}}
	var first jobs.Event
	if err := store.Within(ctx, tenantA, func(tx *gorm.DB) error { return tx.Take(&first).Error }); err != nil {
		t.Fatal(err)
	}
	makeTask := func(tenantID, eventID uuid.UUID) *asynq.Task {
		payload, _ := json.Marshal(jobs.Reference{TenantID: tenantID, EventID: eventID})
		return asynq.NewTask(jobs.TaskType, payload)
	}
	t.Run("idempotent_consumer_and_transactional_rollback", func(t *testing.T) {
		for i := 0; i < 2; i++ {
			if err := consumer.ProcessTask(ctx, makeTask(tenantA.ID, first.ID)); err != nil {
				t.Fatal(err)
			}
		}
		var count int64
		if err := store.Within(ctx, tenantA, func(tx *gorm.DB) error {
			return tx.Table("notifications").Where("id = ?", first.ID).Count(&count).Error
		}); err != nil || count != 1 {
			t.Fatal("duplicate delivery produced duplicate effects", err, count)
		}
		if err := consumer.ProcessTask(ctx, makeTask(tenantB.ID, first.ID)); err == nil {
			t.Fatal("event from another tenant was accepted")
		}
		id := uuid.New()
		err := store.Within(ctx, tenantA, func(tx *gorm.DB) error {
			if err := jobs.Emit(tx, "test.rollback.v1", id, map[string]string{"safe": "test"}); err != nil {
				return err
			}
			return errors.New("force rollback")
		})
		if err == nil {
			t.Fatal("expected transaction failure")
		}
		if err := store.Within(ctx, tenantA, func(tx *gorm.DB) error {
			return tx.Model(&jobs.Event{}).Where("aggregate_id = ?", id).Count(&count).Error
		}); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatal("outbox escaped transaction rollback")
		}
	})

	t.Run("consumer_failure_rolls_back_inbox_and_effect", func(t *testing.T) {
		var eventB jobs.Event
		if err := store.Within(ctx, tenantB, func(tx *gorm.DB) error { return tx.Take(&eventB).Error }); err != nil {
			t.Fatal(err)
		}
		failing := &jobs.Consumer{Store: tenancy.NewStore(worker), Name: "notifications.v1", Handlers: map[string]jobs.Handler{
			identity.UserCreated: func(ctx context.Context, tx *gorm.DB, event jobs.Event) error {
				if err := notifications.HandleUserCreated(ctx, tx, event); err != nil {
					return err
				}
				return errors.New("injected handler failure")
			},
		}}
		if err := failing.ProcessTask(ctx, makeTask(tenantB.ID, eventB.ID)); err == nil {
			t.Fatal("expected consumer failure")
		}
		if err := store.Within(ctx, tenantB, func(tx *gorm.DB) error {
			var count int64
			if err := tx.Table("consumed_events").Where("event_id = ?", eventB.ID).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return errors.New("inbox survived rollback")
			}
			if err := tx.Table("notifications").Where("id = ?", eventB.ID).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return errors.New("notification survived rollback")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("suspension_blocks_requests_and_jobs", func(t *testing.T) {
		if err := tenancy.SetStatus(ctx, owner, tenantA.Slug, "SUSPENDED", "integration"); err != nil {
			t.Fatal(err)
		}
		if w := request("admin-"+tenantA.Slug+".localhost", "/api/v1/auth/me", loginA.AccessToken, nil); w.Code != 404 {
			t.Fatal("suspended tenant accepted HTTP", w.Code)
		}
		if err := consumer.ProcessTask(ctx, makeTask(tenantA.ID, first.ID)); !errors.Is(err, tenancy.ErrUnavailable) {
			t.Fatal("suspended tenant job accepted", err)
		}
		if err := tenancy.SetStatus(ctx, owner, tenantA.Slug, "ACTIVE", "integration"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("real_redis_outbox_worker_end_to_end", func(t *testing.T) {
		failed := jobs.Dispatcher{DB: dispatcherDB, Client: rejectingQueue{}}
		if n, err := failed.Once(ctx); err != nil || n != 0 {
			t.Fatal("failed enqueue should persist backoff without marking published", n, err)
		}
		if err := store.Within(ctx, tenantB, func(tx *gorm.DB) error {
			var count int64
			if err := tx.Table("outbox_events").Where("published_at IS NULL AND attempts = 1 AND available_at > now()").Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return errors.New("enqueue failure did not preserve pending event")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for _, tenant := range []tenancy.Tenant{tenantA, tenantB} {
			if err := owner.Exec(`UPDATE "` + tenant.SchemaName + `".outbox_events SET available_at = now() WHERE published_at IS NULL`).Error; err != nil {
				t.Fatal(err)
			}
		}
		queue := asynq.NewServer(redisOptions, asynq.Config{Concurrency: 2, Queues: map[string]int{"events": 1}, ShutdownTimeout: 5 * time.Second})
		mux := asynq.NewServeMux()
		mux.Handle(jobs.TaskType, consumer)
		if err := queue.Start(mux); err != nil {
			t.Fatal(err)
		}
		defer queue.Shutdown()
		client := asynq.NewClient(redisOptions)
		defer client.Close()
		dispatcher := jobs.Dispatcher{DB: dispatcherDB, Client: client}
		published, err := dispatcher.Once(ctx)
		if err != nil || published < 2 {
			t.Fatal("outbox was not published", published, err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			var count int64
			err := store.Within(ctx, tenantB, func(tx *gorm.DB) error {
				return tx.Table("notifications").Where("recipient_id = ?", loginB.User.ID).Count(&count).Error
			})
			if err != nil {
				t.Fatal(err)
			}
			if count == 1 {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("Asynq did not persist tenant B notification")
	})

	t.Run("redis_signals_wake_only_tenants_with_outbox_work", func(t *testing.T) {
		if err := cache.Del(ctx, "estude:outbox:dirty", "estude:outbox:due").Err(); err != nil {
			t.Fatal(err)
		}
		signals := &jobs.Signals{Redis: cache}
		signalled := tenancy.NewStore(api)
		signalled.OutboxCommitted = signals.Notify
		if err := signalled.Within(ctx, tenantA, func(tx *gorm.DB) error { return tx.Exec("SELECT 1").Error }); err != nil {
			t.Fatal(err)
		}
		if n, err := cache.SCard(ctx, "estude:outbox:dirty").Result(); err != nil || n != 0 {
			t.Fatal("transaction without outbox work signalled the dispatcher", n, err)
		}
		emit := func(tenant tenancy.Tenant, delay time.Duration) uuid.UUID {
			operation := uuid.New()
			if err := signalled.Within(ctx, tenant, func(tx *gorm.DB) error {
				if err := jobs.EmitFor(tx, "integration.signal.v1", "integration.v1", tenant.ID, 1, operation, map[string]string{"kind": "signal"}); err != nil {
					return err
				}
				return tx.Model(&jobs.Event{}).Where("operation_id=?", operation).Update("available_at", time.Now().UTC().Add(delay)).Error
			}); err != nil {
				t.Fatal(err)
			}
			var event jobs.Event
			if err := store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Where("operation_id=?", operation).Take(&event).Error }); err != nil {
				t.Fatal(err)
			}
			return event.ID
		}
		dueNow := emit(tenantA, 0)
		dueLater := emit(tenantB, 2*time.Second)
		if members, err := cache.SMembers(ctx, "estude:outbox:dirty").Result(); err != nil || len(members) != 2 {
			t.Fatal("committed outbox work was not signalled", members, err)
		}
		queue := &recordingQueue{}
		dispatcher := jobs.Dispatcher{DB: dispatcherDB, Client: queue, Signals: signals}
		if _, err := dispatcher.Signaled(ctx); err != nil {
			t.Fatal(err)
		}
		if !queue.has(dueNow) || queue.has(dueLater) {
			t.Fatal("signalled dispatch did not respect available_at", queue.events())
		}
		if n, err := cache.SCard(ctx, "estude:outbox:dirty").Result(); err != nil || n != 0 {
			t.Fatal("dirty set was not drained", n, err)
		}
		if _, err := cache.ZScore(ctx, "estude:outbox:due", tenantB.ID.String()).Result(); err != nil {
			t.Fatal("future event was not scheduled", err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for !queue.has(dueLater) && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
			if _, err := dispatcher.Signaled(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if !queue.has(dueLater) {
			t.Fatal("scheduled event was not dispatched once due", queue.events())
		}
		if n, err := cache.ZCard(ctx, "estude:outbox:due").Result(); err != nil || n != 0 {
			t.Fatal("drained tenants stayed scheduled", n, err)
		}
	})
}

type recordingQueue struct {
	mu   sync.Mutex
	seen []uuid.UUID
}

func (q *recordingQueue) EnqueueContext(_ context.Context, task *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	var ref jobs.Reference
	if err := json.Unmarshal(task.Payload(), &ref); err != nil {
		return nil, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.seen = append(q.seen, ref.EventID)
	return &asynq.TaskInfo{}, nil
}
func (q *recordingQueue) has(id uuid.UUID) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, seen := range q.seen {
		if seen == id {
			return true
		}
	}
	return false
}
func (q *recordingQueue) events() []uuid.UUID {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]uuid.UUID(nil), q.seen...)
}

type rejectingQueue struct{}

func (rejectingQueue) EnqueueContext(context.Context, *asynq.Task, ...asynq.Option) (*asynq.TaskInfo, error) {
	return nil, errors.New("injected enqueue failure")
}

func provision(t *testing.T, db *gorm.DB, slug, name string) tenancy.Tenant {
	t.Helper()
	tenant, err := tenancy.Provision(context.Background(), db, tenancy.ProvisionInput{Slug: slug, Name: name, BaseDomain: "localhost", Operator: "integration"}, func(tx *gorm.DB, tenant tenancy.Tenant) error { return identity.Bootstrap(tx, name, "admin", password) })
	if err != nil {
		t.Fatal(err)
	}
	return tenant
}
