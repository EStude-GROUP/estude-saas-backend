package integration

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/mailer"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
)

func TestG01Platform(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g01.sh")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated mutation tests")
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	must(t, err)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g01-a-"+uuid.NewString()[:8], "G01 A")
	b := provision(t, owner, "g01-b-"+uuid.NewString()[:8], "G01 B")
	connect := func(role, pass string) *gorm.DB {
		copy := *u
		copy.User = url.UserPassword(role, pass)
		db, e := database.Open(copy.String())
		must(t, e)
		t.Cleanup(func() { database.Close(db) })
		must(t, database.CheckRuntimeRole(ctx, db, role))
		return db
	}
	api := connect("estude_api", "local_api_password")
	worker := connect("estude_worker", "local_worker_password")
	dispatcher := connect("estude_dispatcher", "local_dispatcher_password")
	ctl := connect("estude_control", "local_control_password")
	store := tenancy.NewStore(api)
	workers := tenancy.NewStore(worker)
	cache, opt, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	inspector := asynq.NewInspectorFromRedisClient(cache)
	queue := asynq.NewClient(opt)
	defer queue.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("school-secret-", 3), JWTIssuer: "g01", JWTAudience: "school", AccessTTL: time.Minute, SessionTTL: time.Hour, PlatformHost: "platform.localhost"}
	identityService := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	login, err := identityService.Login(ctx, a, "admin", "admin", password, "g01", "127.0.0.1")
	must(t, err)
	loginB, err := identityService.Login(ctx, b, "admin", "admin", password, "g01", "127.0.0.1")
	must(t, err)
	must(t, owner.Transaction(func(tx *gorm.DB) error { return control.CreateOperator(tx, "operator.demo", password) }))
	controlService := &control.Service{DB: ctl, Secret: strings.Repeat("platform-secret-", 3), Issuer: "g01"}
	operatorLogin, err := controlService.Login(ctx, "operator.demo", password)
	must(t, err)
	operatorToken := operatorLogin.AccessToken
	operator, err := controlService.Authenticate(ctx, operatorToken)
	must(t, err)
	app := &httpapi.Server{Config: cfg, DB: api, Redis: cache, Tenants: store, Identity: identityService}
	router := app.Router()
	var plan control.Plan
	t.Run("operator_credentials_audience_database_roles_and_revision", func(t *testing.T) {
		if _, err := controlService.Authenticate(ctx, login.AccessToken); !errors.Is(err, control.ErrAuth) {
			t.Fatal("school token entered control", err)
		}
		if _, err := identityService.Authenticate(ctx, a, operatorToken); !errors.Is(err, identity.ErrSession) {
			t.Fatal("platform token entered tenant", err)
		}
		var n int64
		if err := ctl.Table(`"` + a.SchemaName + `".users`).Count(&n).Error; err == nil {
			t.Fatal("control role read school data")
		}
		if err := api.Exec(`INSERT INTO platform.plans(id,code,name) VALUES(gen_random_uuid(),'illegal','Illegal')`).Error; err == nil {
			t.Fatal("API role modified platform plans")
		}
		if err := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec(`UPDATE platform.tenant_subscriptions SET status='ACTIVE'`).Error
		}); err == nil {
			t.Fatal("tenant changed platform subscription")
		}

	})
	// A rejected SQL statement aborts its transaction; assert the error outside it.
	t.Run("plan_assignment_and_entitlement", func(t *testing.T) {
		var e error
		plan, e = controlService.CreatePlan(ctx, operator, control.PlanInput{Code: "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8], Name: "G01 Test", Limits: map[string]int64{"ai_tokens": 3, "storage_bytes": 1048576, "email_messages": 100}, Features: map[string]bool{"ai": true}})
		must(t, e)
		if err := controlService.SetSubscription(ctx, operator, a.ID, control.SubscriptionInput{PlanID: plan.ID, Status: "ACTIVE", ExpectedRevision: 0}); !errors.Is(err, control.ErrManualPlanChange) {
			t.Fatal("manual plan change accepted", err)
		}
		// Owner fixture assigns a plan; console may only change its status.
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET plan_id=? WHERE tenant_id=?`, plan.ID, a.ID).Error)
		must(t, controlService.SetSubscription(ctx, operator, a.ID, control.SubscriptionInput{PlanID: plan.ID, Status: "ACTIVE", ExpectedRevision: 0}))
		if err := controlService.SetSubscription(ctx, operator, a.ID, control.SubscriptionInput{PlanID: plan.ID, Status: "SUSPENDED", ExpectedRevision: 0}); !errors.Is(err, saas.ErrConflict) {
			t.Fatal("stale subscription accepted", err)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			ok, e := saas.Entitled(tx, "ai")
			if e != nil {
				return e
			}
			if !ok {
				return errors.New("missing entitlement")
			}
			return nil
		}))
	})
	t.Run("quota_concurrency_idempotency_capture_release", func(t *testing.T) {
		var wg sync.WaitGroup
		ids := make(chan uuid.UUID, 24)
		for i := 0; i < 24; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				var id uuid.UUID
				err := store.Within(ctx, a, func(tx *gorm.DB) error {
					var e error
					id, e = saas.Reserve(tx, "ai_tokens", 1, fmt.Sprintf("race-%d", i))
					return e
				})
				if err == nil {
					ids <- id
				}
			}(i)
		}
		wg.Wait()
		close(ids)
		var accepted []uuid.UUID
		for id := range ids {
			accepted = append(accepted, id)
		}
		if len(accepted) != 3 {
			t.Fatalf("accepted %d reservations, expected 3", len(accepted))
		}
		for i, id := range accepted {
			capture := i == 0
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return saas.Settle(tx, id, capture) }))
			must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return saas.Settle(tx, id, capture) }))
		}
		var usage struct{ Used, Reserved int64 }
		must(t, owner.Table("platform.quota_usage").Where("tenant_id=? AND resource='ai_tokens'", a.ID).Take(&usage).Error)
		if usage.Used != 1 || usage.Reserved != 0 {
			t.Fatalf("invalid settlement: %+v", usage)
		}
		if err := store.Within(ctx, b, func(tx *gorm.DB) error { return saas.Settle(tx, accepted[0], true) }); err == nil {
			t.Fatal("B settled A reservation")
		}
	})
	t.Run("subscription_renewal_revision_and_storage_lifetime_bucket", func(t *testing.T) {
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET period_start=current_date-32,period_end=now()-interval '2 days' WHERE tenant_id=?`, b.ID).Error)
		in := control.RenewInput{PeriodStart: time.Now().UTC().Format("2006-01-02"), PeriodEnd: time.Now().Add(30 * 24 * time.Hour), ExpectedRevision: 0}
		must(t, controlService.Renew(ctx, operator, b.ID, in))
		if err := controlService.Renew(ctx, operator, b.ID, in); !errors.Is(err, saas.ErrConflict) {
			t.Fatal("renewal reset active period", err)
		}
		var id uuid.UUID
		must(t, store.Within(ctx, b, func(tx *gorm.DB) error {
			var e error
			id, e = saas.Reserve(tx, "storage_bytes", 10, "persistent-storage")
			return e
		}))
		must(t, store.Within(ctx, b, func(tx *gorm.DB) error { return saas.Settle(tx, id, true) }))
		var row struct{ PeriodStart time.Time }
		must(t, owner.Table("platform.quota_usage").Where("tenant_id=? AND resource='storage_bytes'", b.ID).Take(&row).Error)
		if row.PeriodStart.Year() != 1970 {
			t.Fatal("storage capacity resets with subscription period")
		}
	})
	t.Run("quota_idempotency_expired_subscription_and_rollback", func(t *testing.T) {
		var one, two uuid.UUID
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var e error
			one, e = saas.Reserve(tx, "ai_tokens", 1, "repeat-key")
			return e
		}))
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var e error
			two, e = saas.Reserve(tx, "ai_tokens", 1, "repeat-key")
			return e
		}))
		if one != two {
			t.Fatal("duplicate quota reservation")
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return saas.Settle(tx, one, false) }))
		if e := store.Within(ctx, a, func(tx *gorm.DB) error { _, e := saas.Reserve(tx, "ai_tokens", 1, "repeat-key"); return e }); e == nil {
			t.Fatal("released key was re-used")
		}
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET status='EXPIRED' WHERE tenant_id=?`, a.ID).Error)
		if e := store.Within(ctx, a, func(tx *gorm.DB) error { _, e := saas.Reserve(tx, "ai_tokens", 1, "expired-subscription"); return e }); e == nil {
			t.Fatal("expired subscription reserved quota")
		}
		must(t, owner.Exec(`UPDATE platform.tenant_subscriptions SET status='ACTIVE' WHERE tenant_id=?`, a.ID).Error)
		func() {
			defer func() {
				if recover() == nil {
					t.Error("expected injected panic")
				}
			}()
			_ = store.Within(ctx, a, func(tx *gorm.DB) error {
				if _, e := saas.Reserve(tx, "ai_tokens", 1, "rolled-back-panic"); e != nil {
					t.Fatal(e)
				}
				panic("injected rollback")
			})
		}()
		var n int64
		must(t, owner.Table("platform.quota_reservations").Where("tenant_id=? AND idempotency_key='rolled-back-panic'", a.ID).Count(&n).Error)
		if n != 0 {
			t.Fatal("quota escaped rollback")
		}
		must(t, store.Within(ctx, b, func(*gorm.DB) error { return nil }))
	})
	t.Run("schema_version_missing_future_checksum_and_upgrade", func(t *testing.T) {
		table := `"` + b.SchemaName + `".schema_migrations`
		must(t, owner.Exec(`UPDATE `+table+` SET checksum='wrong' WHERE version='tenant/002_platform_adapters.sql'`).Error)
		if err := store.Within(ctx, b, func(*gorm.DB) error { return nil }); !errors.Is(err, tenancy.ErrSchema) {
			t.Fatal("bad schema accepted", err)
		}
		var checksum string
		must(t, owner.Raw(`SELECT checksum FROM "`+a.SchemaName+`".schema_migrations WHERE version='tenant/002_platform_adapters.sql'`).Scan(&checksum).Error)
		must(t, owner.Exec(`UPDATE `+table+` SET checksum=? WHERE version='tenant/002_platform_adapters.sql'`, checksum).Error)
		must(t, owner.Exec(`INSERT INTO `+table+` VALUES('tenant/999_future.sql','future',now())`).Error)
		if err := store.Within(ctx, b, func(*gorm.DB) error { return nil }); !errors.Is(err, tenancy.ErrSchema) {
			t.Fatal("future schema accepted")
		}
		must(t, owner.Exec(`DELETE FROM `+table+` WHERE version='tenant/999_future.sql'`).Error)
		var before, after int64
		must(t, owner.Table("platform.tenant_audits").Where("tenant_id=? AND action='SCHEMA_UPGRADE'", b.ID).Count(&before).Error)
		must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".schema_migrations SET checksum='injected-failure' WHERE version='tenant/002_platform_adapters.sql'`).Error)
		if e := tenancy.UpgradeAll(ctx, owner); e == nil {
			t.Fatal("failed rollout returned success")
		}
		must(t, owner.Table("platform.tenant_audits").Where("tenant_id=? AND action='SCHEMA_UPGRADE'", b.ID).Count(&after).Error)
		if after <= before {
			t.Fatal("failed tenant prevented healthy tenant rollout")
		}
		must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".schema_migrations SET checksum=? WHERE version='tenant/002_platform_adapters.sql'`, checksum).Error)
		must(t, tenancy.UpgradeAll(ctx, owner))
	})
	t.Run("http_error_envelope_readiness_and_trusted_proxy", func(t *testing.T) {
		health := httptest.NewRecorder()
		router.ServeHTTP(health, httptest.NewRequest("GET", "/api/v1/health", nil))
		if health.Code != 200 || !strings.Contains(health.Body.String(), `"database":"up"`) {
			t.Fatal("legacy health contract", health.Code, health.Body.String())
		}
		closed, e := database.Open(dsn)
		must(t, e)
		database.Close(closed)
		closedRouter := (&httpapi.Server{Config: cfg, DB: closed, Redis: cache, Tenants: store, Identity: identityService}).Router()
		health = httptest.NewRecorder()
		closedRouter.ServeHTTP(health, httptest.NewRequest("GET", "/api/v1/health", nil))
		if health.Code != 503 {
			t.Fatal("health ignored failed database")
		}

		metadata := httptest.NewRecorder()
		router.ServeHTTP(metadata, httptest.NewRequest("GET", "http://admin-"+a.Slug+".localhost/api/v1/tenant", nil))
		if metadata.Code != 200 || !strings.Contains(metadata.Body.String(), "primaryColor") {
			t.Fatal("tenant branding unavailable", metadata.Code, metadata.Body.String())
		}
		req := httptest.NewRequest("GET", "http://admin-"+a.Slug+".localhost/api/v1/notifications/me", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatal(rec.Code)
		}
		var out map[string]any
		must(t, json.Unmarshal(rec.Body.Bytes(), &out))
		for _, key := range []string{"statusCode", "path", "requestId", "code", "timestamp", "errors"} {
			if _, ok := out[key]; !ok {
				t.Fatal("missing error field", key)
			}
		}
		if out["code"] != "AUTH_REQUIRED" {
			t.Fatal(out)
		}
		cfg.TrustedProxies = []string{"10.0.0.0/8"}
		proxyRouter := (&httpapi.Server{Config: cfg, DB: api, Redis: cache, Tenants: store, Identity: identityService}).Router()
		for _, tc := range []struct{ remote, forward, want string }{{"203.0.113.9:555", "1.2.3.4", "203.0.113.9"}, {"10.1.1.1:555", "1.2.3.4, 8.8.8.8", "8.8.8.8"}} {
			req := httptest.NewRequest("POST", "http://admin-"+a.Slug+".localhost/api/v1/auth/admin/login", strings.NewReader(`{"accountName":"admin","password":"`+password+`"}`))
			req.RemoteAddr = tc.remote
			req.Header.Set("X-Forwarded-For", tc.forward)
			rec := httptest.NewRecorder()
			proxyRouter.ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatal(rec.Code, rec.Body.String())
			}
			var response struct{ Data struct{ AccessToken string } }
			must(t, json.Unmarshal(rec.Body.Bytes(), &response))
			p, e := identityService.Authenticate(ctx, a, response.Data.AccessToken)
			must(t, e)
			if p.Session.IPAddress != tc.want {
				t.Fatalf("forward spoof: got %s want %s", p.Session.IPAddress, tc.want)
			}
		}
		must(t, owner.Exec(`UPDATE platform.schema_migrations SET checksum='wrong' WHERE version='control/002_saas_core.sql'`).Error)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
		if rec.Code != 503 {
			t.Fatal("readiness ignored schema mismatch")
		}
		var sha string // restore from the embedded migration through the other schema-independent recorded source.
		sha = controlChecksum(t)
		must(t, owner.Exec(`UPDATE platform.schema_migrations SET checksum=? WHERE version='control/002_saas_core.sql'`, sha).Error)
	})
	t.Run("control_http_host_portal_separation_and_logout", func(t *testing.T) {
		ctlRouter := (&httpapi.Server{Config: cfg, DB: ctl, Redis: cache, Control: controlService}).Router()
		for _, tc := range []struct {
			host, token string
			want        int
		}{{"platform.localhost", operatorToken, 200}, {"admin-" + a.Slug + ".localhost", operatorToken, 404}, {"platform.localhost", login.AccessToken, 401}} {
			req := httptest.NewRequest("GET", "http://"+tc.host+"/api/platform/v1/me", nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			rec := httptest.NewRecorder()
			ctlRouter.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("control host/token got %d want %d", rec.Code, tc.want)
			}
		}
		must(t, controlService.Logout(ctx, operator))
		if _, err := controlService.Authenticate(ctx, operatorToken); !errors.Is(err, control.ErrAuth) {
			t.Fatal("revoked operator session accepted")
		}
	})
	t.Run("s3_signed_upload_seal_download_tenant_and_orphan_isolation", func(t *testing.T) {
		endpoint := os.Getenv("ESTUDE_TEST_S3_URL")
		if endpoint == "" {
			t.Skip("run scripts/test-g01.sh for S3 protocol fixture")
		}
		if !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
			t.Fatal("S3 fixture must use loopback")
		}
		backend, e := storage.NewS3(endpoint, endpoint, "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
		must(t, e)
		must(t, backend.Ready(ctx))
		files := &storage.Service{Store: store, Backend: backend}
		data := []byte("synthetic learning material\n")
		digest := sha256.Sum256(data)
		in := storage.UploadInput{OriginalName: "lesson.txt", MimeType: "text/plain", Size: int64(len(data)), Sha256: hex.EncodeToString(digest[:]), IdempotencyKey: "storage-positive"}
		upload, e := files.Begin(ctx, a, login.User.ID, in)
		must(t, e)
		same, e := files.Begin(ctx, a, login.User.ID, in)
		must(t, e)
		if same.Object.ID != upload.Object.ID {
			t.Fatal("duplicate pending upload")
		}
		putFixture(t, upload.URL, data)
		obj, e := files.Confirm(ctx, a, login.User.ID, upload.Object.ID)
		must(t, e)
		if obj.Status != "READY" {
			t.Fatal(obj.Status)
		}
		_, e = files.Confirm(ctx, a, login.User.ID, obj.ID)
		must(t, e)
		if _, err := files.Download(ctx, b, loginB.User.ID, obj.ID); !errors.Is(err, storage.ErrAccess) {
			t.Fatal("foreign download accepted", err)
		}
		if _, err := files.Confirm(ctx, b, loginB.User.ID, obj.ID); !errors.Is(err, storage.ErrAccess) {
			t.Fatal("foreign confirmation accepted", err)
		}
		// A still-valid staging URL must never mutate the sealed, confirmed bytes.
		putFixture(t, upload.URL, []byte("changed after confirm"))
		signed, e := files.Download(ctx, a, login.User.ID, obj.ID)
		must(t, e)
		response, e := http.Get(signed)
		must(t, e)
		body, e := io.ReadAll(response.Body)
		response.Body.Close()
		must(t, e)
		if response.StatusCode != 200 || !bytes.Equal(body, data) {
			t.Fatalf("sealed bytes changed: %d %q", response.StatusCode, body)
		}
		in.IdempotencyKey = "storage-mismatch"
		bad, e := files.Begin(ctx, a, login.User.ID, in)
		must(t, e)
		putFixture(t, bad.URL, []byte("wrong checksum and length"))
		if _, e := files.Confirm(ctx, a, login.User.ID, bad.Object.ID); !errors.Is(e, saas.ErrInvalid) {
			t.Fatal("corrupt file confirmed", e)
		}
		must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".private_objects SET expires_at=now()-interval '20 minutes' WHERE id IN (?,?)`, obj.ID, bad.Object.ID).Error)
		_, e = files.Cleanup(ctx, a)
		must(t, e)
		var expired storage.Object
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("id=?", bad.Object.ID).Take(&expired).Error }))
		if expired.Status != "EXPIRED" {
			t.Fatal("orphan not expired", expired.Status)
		}
		signed, e = files.Download(ctx, a, login.User.ID, obj.ID)
		must(t, e)
		response, e = http.Get(signed)
		must(t, e)
		body, e = io.ReadAll(response.Body)
		response.Body.Close()
		must(t, e)
		if !bytes.Equal(body, data) {
			t.Fatal("cleanup removed ready object")
		}
	})
	t.Run("smtp_data_acceptance_encryption_dedupe_and_ambiguous_recovery", func(t *testing.T) {
		address, counts, ambiguous := smtpFixture(t)
		host, _, _ := net.SplitHostPort(address)
		send := &mailer.SMTP{Address: address, Host: host, From: "noreply@example.test"}
		mail, e := mailer.New(workers, send, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
		must(t, e)
		expires := time.Now().Add(10 * time.Minute).UTC()
		in := mailer.Input{Recipient: "student@example.test", Template: "otp", IdempotencyKey: "otp-success", Variables: map[string]string{"code": "123456"}, ExpiresAt: expires}
		id, e := mail.Enqueue(ctx, a, in)
		must(t, e)
		same, e := mail.Enqueue(ctx, a, in)
		must(t, e)
		if same != id {
			t.Fatal("mail idempotency mismatch")
		}
		var d mailer.Delivery
		must(t, workers.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("id=?", id).Take(&d).Error }))
		if bytes.Contains(d.EncryptedVariables, []byte("123456")) {
			t.Fatal("OTP stored plaintext")
		}
		var event jobs.Event
		must(t, workers.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("aggregate_id=? AND event_type=?", id, mailer.Requested).Take(&event).Error
		}))
		if bytes.Contains(event.Payload, []byte("123456")) {
			t.Fatal("OTP copied to outbox")
		}
		consumer := &jobs.Consumer{Store: workers, ExternalHandlers: map[string]jobs.ExternalHandler{mailer.Requested: mail.Handle}}
		task := eventTask(a.ID, event)
		must(t, consumer.ProcessTask(ctx, task))
		must(t, consumer.ProcessTask(ctx, task))
		if counts.Load() != 1 {
			t.Fatal("duplicate SMTP accepted send", counts.Load())
		}
		must(t, workers.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("id=?", id).Take(&d).Error }))
		if d.Status != "SENT" || len(d.EncryptedVariables) != 0 {
			t.Fatal("mail not settled or secret not cleared", d.Status)
		}
		ambiguous.Store(true)
		in.IdempotencyKey = "otp-ambiguous"
		id, e = mail.Enqueue(ctx, a, in)
		must(t, e)
		if e = mail.Deliver(ctx, a, id); !errors.Is(e, asynq.SkipRetry) {
			t.Fatal("ambiguous send should require resolution", e)
		}
		if e = mail.Deliver(ctx, a, id); !errors.Is(e, asynq.SkipRetry) {
			t.Fatal(e)
		}
		if counts.Load() != 2 {
			t.Fatal("ambiguous delivery blindly resent", counts.Load())
		}
		must(t, mail.Resolve(ctx, a, id, true, "fixture-operator", "Provider confirms DATA accepted"))
		must(t, mail.Deliver(ctx, a, id))
		if counts.Load() != 2 {
			t.Fatal("resolved accepted message resent")
		}
		ambiguous.Store(false)
		in.IdempotencyKey = "otp-retry"
		retryID, e := mail.Enqueue(ctx, a, in)
		must(t, e)
		mail.Sender = senderFunc(func(context.Context, mailer.Message) error { return &mailer.SendError{Retryable: true} })
		if e := mail.Deliver(ctx, a, retryID); e == nil || errors.Is(e, asynq.SkipRetry) {
			t.Fatal("transient mail failure not retryable", e)
		}
		must(t, workers.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&mailer.Delivery{}).Where("id=?", retryID).Update("next_attempt_at", time.Now().Add(-time.Minute)).Error
		}))
		mail.Sender = send
		must(t, mail.Deliver(ctx, a, retryID))
		if counts.Load() != 3 {
			t.Fatal("safe retry did not deliver once")
		}
		in.IdempotencyKey = "otp-lost-lease"
		lostID, e := mail.Enqueue(ctx, a, in)
		must(t, e)
		must(t, workers.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&mailer.Delivery{}).Where("id=?", lostID).Updates(map[string]any{"status": "SENDING", "lease_token": uuid.New(), "lease_until": time.Now().Add(-time.Minute), "expires_at": time.Now().Add(-time.Second)}).Error
		}))
		must(t, mail.Recover(ctx, a))
		must(t, mail.Expire(ctx, a))
		var recovered mailer.Delivery
		must(t, workers.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("id=?", lostID).Take(&recovered).Error }))
		if recovered.Status != "AMBIGUOUS" || len(recovered.EncryptedVariables) != 0 {
			t.Fatal("lost lease or expired OTP not recovered", recovered.Status)
		}
		must(t, mail.Resolve(ctx, a, lostID, false, "fixture-operator", "Provider confirmed never accepted"))
		must(t, mail.Deliver(ctx, a, lostID))
		if counts.Load() != 3 {
			t.Fatal("expired delivery was sent")
		}
		tlsRequired := &mailer.SMTP{Address: address, Host: host, From: "noreply@example.test", RequireTLS: true}
		if e := tlsRequired.Send(ctx, mailer.Message{ID: uuid.NewString(), To: "student@example.test", Subject: "Test", Body: "test"}); e == nil {
			t.Fatal("SMTP accepted without mandatory TLS")
		}
	})
	t.Run("queue_loss_reconcile_dlq_audited_replay_and_ack_guard", func(t *testing.T) {
		var event jobs.Event
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if err := jobs.Emit(tx, identity.UserCreated, login.User.ID, identity.UserCreatedPayload{UserID: login.User.ID}); err != nil {
				return err
			}
			return tx.Where("aggregate_id=?", login.User.ID).Order("occurred_at DESC").Take(&event).Error
		}))
		d := &jobs.Dispatcher{DB: dispatcher, Client: queue, Inspector: inspector}
		_, e := d.Once(ctx)
		must(t, e)
		must(t, inspector.DeleteTask("events", jobs.TaskID(a.ID, event.ID)))
		must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".outbox_events SET published_at=now()-interval '2 minutes' WHERE id=?`, event.ID).Error)
		_, e = d.Reconcile(ctx)
		must(t, e)
		var state struct{ PublishedAt *time.Time }
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Table("outbox_events").Where("id=?", event.ID).Take(&state).Error }))
		if state.PublishedAt != nil {
			t.Fatal("lost queue task not reconciled")
		}
		_, e = d.Once(ctx)
		must(t, e)
		_, e = inspector.GetTaskInfo("events", jobs.TaskID(a.ID, event.ID))
		must(t, e)
		consumer := &jobs.Consumer{Store: workers, Name: "notifications.v1", Handlers: map[string]jobs.Handler{identity.UserCreated: notifications.HandleUserCreated}}
		must(t, consumer.ProcessTask(ctx, eventTask(a.ID, event)))
		if e := jobs.Replay(ctx, workers, a, inspector, event.ID, "fixture-operator", "Replay acknowledged event test"); e == nil {
			t.Fatal("replayed acknowledged event")
		}
		var poison jobs.Event
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if err := jobs.Emit(tx, "unsupported.v1", uuid.New(), map[string]string{"safe": "metadata"}); err != nil {
				return err
			}
			return tx.Where("event_type='unsupported.v1'").Take(&poison).Error
		}))
		if e := consumer.ProcessTask(ctx, eventTask(a.ID, poison)); !errors.Is(e, asynq.SkipRetry) {
			t.Fatal("poison event retried", e)
		}
		var dead struct{ DeadLetterAt *time.Time }
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Table("outbox_events").Where("id=?", poison.ID).Take(&dead).Error }))
		if dead.DeadLetterAt == nil {
			t.Fatal("DLQ metadata missing")
		}
		must(t, jobs.Replay(ctx, workers, a, inspector, poison.ID, "fixture-operator", "Handler deployed and reviewed"))
		var n int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("job_operation_audits").Where("event_id=? AND action='REPLAY'", poison.ID).Count(&n).Error
		}))
		if n != 1 {
			t.Fatal("replay audit missing")
		}
	})
	t.Run("scheduler_concurrency_retention_preserves_unacknowledged_work", func(t *testing.T) {
		bucket := time.Now().UTC().Truncate(5 * time.Minute)
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- workers.Within(ctx, a, func(tx *gorm.DB) error { return jobs.Tick(tx, "maintenance", bucket) })
			}()
		}
		wg.Wait()
		close(errs)
		for e := range errs {
			must(t, e)
		}
		must(t, workers.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if err := tx.Table("scheduler_ticks").Where("name='maintenance' AND bucket=?", bucket).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return errors.New("scheduler emitted duplicate ticks")
			}
			var lost jobs.Event
			if err := jobs.Emit(tx, "old.unacknowledged.v1", uuid.New(), map[string]bool{"safe": true}); err != nil {
				return err
			}
			if err := tx.Where("event_type='old.unacknowledged.v1'").Take(&lost).Error; err != nil {
				return err
			}
			if err := tx.Exec(`UPDATE outbox_events SET occurred_at=now()-interval '60 days',published_at=now()-interval '60 days' WHERE id=?`, lost.ID).Error; err != nil {
				return err
			}
			if err := jobs.Retain(tx); err != nil {
				return err
			}
			if err := tx.Model(&jobs.Event{}).Where("id=?", lost.ID).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return errors.New("retention deleted unacknowledged work")
			}
			return nil
		}))
	})
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func controlChecksum(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../migrations/control/002_saas_core.sql")
	must(t, err)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func putFixture(t *testing.T, url string, data []byte) {
	t.Helper()
	req, err := http.NewRequest("PUT", url, bytes.NewReader(data))
	must(t, err)
	req.Header.Set("Content-Type", "text/plain")
	response, err := http.DefaultClient.Do(req)
	must(t, err)
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("fixture upload %d: %s", response.StatusCode, body)
	}
}
func eventTask(tenant uuid.UUID, event jobs.Event) *asynq.Task {
	data, _ := json.Marshal(jobs.Reference{TenantID: tenant, EventID: event.ID, Version: 1, OperationID: event.OperationID})
	return asynq.NewTask(jobs.TaskType, data)
}
func smtpFixture(t *testing.T) (string, *atomic.Int64, *atomic.Bool) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { listener.Close() })
	counts := &atomic.Int64{}
	ambiguous := &atomic.Bool{}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
				reader := bufio.NewReader(conn)
				fmt.Fprint(conn, "220 fixture ESMTP\r\n")
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					command := strings.ToUpper(strings.TrimSpace(line))
					switch {
					case strings.HasPrefix(command, "EHLO"):
						fmt.Fprint(conn, "250-fixture\r\n250 8BITMIME\r\n")
					case strings.HasPrefix(command, "HELO"), strings.HasPrefix(command, "MAIL"), strings.HasPrefix(command, "RCPT"):
						fmt.Fprint(conn, "250 OK\r\n")
					case command == "DATA":
						fmt.Fprint(conn, "354 End with dot\r\n")
						for {
							data, err := reader.ReadString('\n')
							if err != nil {
								return
							}
							if data == ".\r\n" {
								break
							}
						}
						counts.Add(1)
						if ambiguous.Load() {
							return
						}
						fmt.Fprint(conn, "250 Accepted\r\n")
					case command == "QUIT":
						return
					default:
						fmt.Fprint(conn, "500 Unsupported\r\n")
					}
				}
			}()
		}
	}()
	return listener.Addr().String(), counts, ambiguous
}

type senderFunc func(context.Context, mailer.Message) error

func (f senderFunc) Send(ctx context.Context, m mailer.Message) error { return f(ctx, m) }
