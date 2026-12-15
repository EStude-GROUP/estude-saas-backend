package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgconn"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestSaaSTenantAdminPasswords(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g01.sh")
	}
	u, err := url.Parse(dsn)
	must(t, err)
	if u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated database")
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	must(t, err)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "reset-a-"+uuid.NewString()[:8], "Reset A")
	b := provision(t, owner, "reset-b-"+uuid.NewString()[:8], "Reset B")
	connect := func(role, pass string) *gorm.DB {
		copy := *u
		copy.User = url.UserPassword(role, pass)
		db, err := database.Open(copy.String())
		must(t, err)
		t.Cleanup(func() { database.Close(db) })
		return db
	}
	ctl := connect("estude_control", "local_control_password")
	runtime := connect("estude_api", "local_api_password")
	account := "reset." + uuid.NewString()[:8]
	must(t, control.CreateOperator(owner, account, password))
	svc := &control.Service{DB: ctl, Secret: strings.Repeat("reset-console-", 3), Issuer: "reset-test"}
	operatorLogin, err := svc.Login(ctx, account, password)
	must(t, err)
	operator, err := svc.Authenticate(ctx, operatorLogin.AccessToken)
	must(t, err)
	cache, _, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	cfg := config.Config{Environment: "development", PlatformHost: "platform.localhost", JWTSecret: strings.Repeat("reset-school-", 3), JWTIssuer: "reset-school", JWTAudience: "school", AccessTTL: time.Minute, SessionTTL: time.Hour}
	store := tenancy.NewStore(runtime)
	ids := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	platform := (&httpapi.Server{Config: cfg, DB: ctl, Redis: cache, Control: svc}).Router()
	school := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: ids}).Router()
	call := func(method, path, token, origin, host string, body any, router http.Handler) *httptest.ResponseRecorder {
		var content bytes.Buffer
		if body != nil {
			must(t, json.NewEncoder(&content).Encode(body))
		}
		req := httptest.NewRequest(method, "http://"+host+path, &content)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "estude_platform_session", Value: token})
			if router == school {
				req.Header.Set("Authorization", "Bearer "+token)
			}
		}
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	check := func(rec *httptest.ResponseRecorder, want int) {
		t.Helper()
		if rec.Code != want {
			t.Fatalf("got %d want %d: %s", rec.Code, want, rec.Body.String())
		}
	}
	origin := "http://platform.localhost"
	path := "/api/platform/v1/tenants/" + a.ID.String() + "/admin-accounts"
	adminLogin, err := ids.Login(ctx, a, "admin", "admin", password, "reset-test", "127.0.0.1")
	must(t, err)
	secondLogin, err := ids.Login(ctx, a, "admin", "admin", password, "second-device", "127.0.0.1")
	must(t, err)
	otherLogin, err := ids.Login(ctx, b, "admin", "admin", password, "other-school", "127.0.0.1")
	must(t, err)
	var teacher, extra, deleted identity.User
	must(t, tenancy.NewStore(owner).Within(ctx, a, func(tx *gorm.DB) error {
		var err error
		teacher, err = identity.CreateUser(tx, "Teacher", "teacher", password, "TEACHER")
		if err != nil {
			return err
		}
		extra, err = identity.CreateUser(tx, "Extra admin", "extra.admin", password, "ADMIN")
		if err != nil {
			return err
		}
		deleted, err = identity.CreateUser(tx, "Deleted admin", "deleted.admin", password, "ADMIN")
		if err != nil {
			return err
		}
		return tx.Model(&deleted).Update("deleted_at", time.Now().UTC()).Error
	}))
	rec := call("GET", path, operatorLogin.AccessToken, "", "platform.localhost", nil, platform)
	check(rec, 200)
	var envelope struct{ Data []control.TenantAdminAccount }
	must(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
	if len(envelope.Data) != 2 || strings.Contains(rec.Body.String(), "password") || strings.Contains(rec.Body.String(), "$argon2") || strings.Contains(rec.Body.String(), teacher.AccountName) || strings.Contains(rec.Body.String(), deleted.AccountName) {
		t.Fatal("account projection leaked credentials or included a non-admin/deleted account", rec.Body.String())
	}
	resetPath := path + "/" + adminLogin.User.ID.String() + "/password"
	input := control.ResetTenantAdminPasswordInput{NewPassword: "SchoolReset123!", ConfirmNewPassword: "SchoolReset123!"}
	check(call("GET", path, "", "", "platform.localhost", nil, platform), 401)
	check(call("POST", resetPath, adminLogin.AccessToken, origin, "platform.localhost", input, platform), 401)
	check(call("POST", resetPath, operatorLogin.AccessToken, "", "platform.localhost", input, platform), 403)
	check(call("POST", resetPath, operatorLogin.AccessToken, "http://evil.test", "platform.localhost", input, platform), 403)
	check(call("POST", resetPath, operatorLogin.AccessToken, "http://admin-"+a.Slug+".localhost", "admin-"+a.Slug+".localhost", input, platform), 404)
	for _, bad := range []control.ResetTenantAdminPasswordInput{
		{NewPassword: "weak", ConfirmNewPassword: "weak"},
		{NewPassword: input.NewPassword, ConfirmNewPassword: "mismatch"},
		{NewPassword: "Contains space123!", ConfirmNewPassword: "Contains space123!"},
		{NewPassword: strings.Repeat("A", 129) + "a1!", ConfirmNewPassword: strings.Repeat("A", 129) + "a1!"},
	} {
		check(call("POST", resetPath, operatorLogin.AccessToken, origin, "platform.localhost", bad, platform), 400)
	}
	for _, id := range []uuid.UUID{teacher.ID, deleted.ID, otherLogin.User.ID, uuid.New()} {
		check(call("POST", path+"/"+id.String()+"/password", operatorLogin.AccessToken, origin, "platform.localhost", input, platform), 404)
	}
	// Even calling the narrow database function cannot bypass a live operator.
	hash, err := security.HashPassword(input.NewPassword)
	must(t, err)
	if err := ctl.Exec(`SELECT platform.console_reset_tenant_admin_password(?,?,?,?)`, a.ID, adminLogin.User.ID, hash, uuid.New()).Error; err == nil {
		t.Fatal("fabricated operator session accepted")
	}
	if err := ctl.Table(`"`+a.SchemaName+`".users`).Where("id=?", adminLogin.User.ID).Update("password_hash", hash).Error; err == nil {
		t.Fatal("control has direct credential write access")
	}
	if err := store.Within(ctx, a, func(tx *gorm.DB) error {
		return tx.Exec(`SELECT platform.console_reset_tenant_admin_password(?,?,?,?)`, a.ID, adminLogin.User.ID, hash, operator.Session.ID).Error
	}); err == nil {
		t.Fatal("tenant runtime can execute SaaS password reset")
	}
	check(call("PATCH", "/api/v1/auth/admin/change-password", adminLogin.AccessToken, "", "admin-"+a.Slug+".localhost", map[string]string{"currentPassword": "WrongCurrent123!", "newPassword": input.NewPassword, "confirmNewPassword": input.NewPassword}, school), 400)
	check(call("POST", "/api/v1/auth/admin/password-reset/request", "", "", "admin-"+a.Slug+".localhost", map[string]string{"accountName": "admin"}, school), 403)
	check(call("POST", "/api/v1/auth/admin/password-reset/confirm", "", "", "admin-"+a.Slug+".localhost", identity.ConfirmOTPInput{ChallengeID: uuid.New(), Code: "123456", NewPassword: input.NewPassword, ConfirmNewPassword: input.NewPassword}, school), 403)
	check(call("POST", resetPath, operatorLogin.AccessToken, origin, "platform.localhost", input, platform), 200)
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Table("activity_log_entries").Where("source='ACCOUNT' AND action='PASSWORD_RESET_BY_SAAS' AND target_id=? AND actor_id IS NULL", adminLogin.User.ID).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			t.Fatalf("platform password reset must retain its journal entry without a tenant actor, got %d", count)
		}
		return nil
	}))
	for _, session := range []identity.LoginResult{adminLogin, secondLogin} {
		if _, err := ids.Authenticate(ctx, a, session.AccessToken); !errors.Is(err, identity.ErrSession) {
			t.Fatal("old access session survived reset", err)
		}
		if _, err := ids.Refresh(ctx, a, "admin", session.RefreshToken); !errors.Is(err, identity.ErrSession) {
			t.Fatal("old refresh session survived reset", err)
		}
	}
	if _, err := ids.Login(ctx, a, "admin", "admin", password, "", ""); !errors.Is(err, identity.ErrCredentials) {
		t.Fatal("old password accepted", err)
	}
	_, err = ids.Login(ctx, a, "admin", "admin", input.NewPassword, "", "")
	must(t, err)
	// Knowing the current password still allows the school admin to self-change.
	selfLogin, err := ids.Login(ctx, a, "admin", extra.AccountName, password, "", "")
	must(t, err)
	check(call("PATCH", "/api/v1/auth/admin/change-password", selfLogin.AccessToken, "", "admin-"+a.Slug+".localhost", map[string]string{"currentPassword": password, "newPassword": "SelfChanged123!", "confirmNewPassword": "SelfChanged123!"}, school), 200)
	if _, err := ids.Authenticate(ctx, a, selfLogin.AccessToken); !errors.Is(err, identity.ErrSession) {
		t.Fatal("self-change did not revoke the old access session", err)
	}
	if _, err := ids.Refresh(ctx, a, "admin", selfLogin.RefreshToken); !errors.Is(err, identity.ErrSession) {
		t.Fatal("self-change did not revoke the old refresh session", err)
	}
	_, err = ids.Authenticate(ctx, b, otherLogin.AccessToken)
	must(t, err)
	_, err = ids.Login(ctx, a, "admin", extra.AccountName, "SelfChanged123!", "", "")
	must(t, err)
	var n int64
	must(t, owner.Table("platform.tenant_admin_password_resets r").Joins("JOIN platform.operator_audits a ON a.operation_id=r.id").Where("r.tenant_id=? AND r.user_id=? AND r.operator_id=? AND a.action='TENANT_ADMIN_PASSWORD_RESET'", a.ID, adminLogin.User.ID, operator.Operator.ID).Count(&n).Error)
	if n != 1 {
		t.Fatal("reset audit missing or failed resets left an audit", n)
	}

	t.Run("directory_creation_status_and_three_admin_limit", func(t *testing.T) {
		directoryPath := "/api/platform/v1/admin-accounts?limit=20&tenantId=" + a.ID.String()
		check(call("GET", directoryPath, "", "", "platform.localhost", nil, platform), 401)
		check(call("GET", directoryPath+"&status=BOGUS", operatorLogin.AccessToken, "", "platform.localhost", nil, platform), 400)
		check(call("GET", directoryPath+"&offset=bad", operatorLogin.AccessToken, "", "platform.localhost", nil, platform), 400)
		decodePage := func(rec *httptest.ResponseRecorder) control.AdminDirectoryPage {
			t.Helper()
			check(rec, 200)
			var payload struct{ Data control.AdminDirectoryPage }
			must(t, json.Unmarshal(rec.Body.Bytes(), &payload))
			return payload.Data
		}
		page := decodePage(call("GET", directoryPath, operatorLogin.AccessToken, "", "platform.localhost", nil, platform))
		if page.Total != 2 || len(page.Items) != 2 {
			t.Fatal("directory did not isolate school", page)
		}
		for _, row := range page.Items {
			if row.TenantID != a.ID || row.SchoolName != a.Name {
				t.Fatal("incorrect school projection", row)
			}
		}
		if strings.Contains(rec.Body.String(), "passwordHash") {
			t.Fatal("credential leak")
		}
		empty := decodePage(call("GET", directoryPath+"&q="+url.QueryEscape("' UNION SELECT"), operatorLogin.AccessToken, "", "platform.localhost", nil, platform))
		if empty.Total != 0 {
			t.Fatal("literal search matched unrelated accounts")
		}
		matches := decodePage(call("GET", directoryPath+"&q=extra.admin", operatorLogin.AccessToken, "", "platform.localhost", nil, platform))
		if matches.Total != 1 || matches.Items[0].ID != extra.ID {
			t.Fatal("directory search failed")
		}
		createInput := control.CreateTenantAdminInput{FullName: "Third Admin", AccountName: "third.admin", NewPassword: password, ConfirmNewPassword: password}
		check(call("POST", path, "", origin, "platform.localhost", createInput, platform), 401)
		check(call("POST", path, operatorLogin.AccessToken, "http://evil.test", "platform.localhost", createInput, platform), 403)
		var wg sync.WaitGroup
		results := make(chan error, 4)
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				in := createInput
				in.AccountName = fmt.Sprintf("third.admin.%d", i)
				_, err := svc.CreateTenantAdmin(ctx, operator, a.ID, in)
				results <- err
			}(i)
		}
		wg.Wait()
		close(results)
		accepted := 0
		for err := range results {
			if err == nil {
				accepted++
			} else {
				var pg *pgconn.PgError
				if !errors.As(err, &pg) || pg.Code != "P0103" {
					t.Fatal("unexpected create error", err)
				}
			}
		}
		if accepted != 1 {
			t.Fatal("concurrent creates exceeded limit", accepted)
		}
		check(call("POST", path, operatorLogin.AccessToken, origin, "platform.localhost", createInput, platform), 409)
		page = decodePage(call("GET", directoryPath, operatorLogin.AccessToken, "", "platform.localhost", nil, platform))
		if page.Total != 3 {
			t.Fatal("expected exactly three admins", page.Total)
		}
		// Promotions bypass the SaaS create endpoint but still obey the database cap.
		err := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&identity.User{}).Where("id=?", teacher.ID).Update("role", "ADMIN").Error
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "P0103" {
			t.Fatal("promotion bypassed limit", err)
		}
		// The narrow functions are unavailable to tenant runtime and need live SaaS sessions.
		if err := ctl.Exec(`SELECT platform.console_set_admin_status(?,?,'ACTIVE','LOCKED',?)`, a.ID, extra.ID, uuid.New()).Error; err == nil {
			t.Fatal("fabricated operator locked admin")
		}
		if err := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec(`SELECT platform.console_set_admin_status(?,?,'ACTIVE','LOCKED',?)`, a.ID, extra.ID, operator.Session.ID).Error
		}); err == nil {
			t.Fatal("school runtime has SaaS status privileges")
		}
		statusPath := path + "/" + extra.ID.String() + "/status"
		login, err := ids.Login(ctx, a, "admin", extra.AccountName, "SelfChanged123!", "lock-device", "")
		must(t, err)
		change := control.TenantAdminStatusInput{Status: "LOCKED", ExpectedStatus: "ACTIVE"}
		check(call("PUT", statusPath, operatorLogin.AccessToken, "", "platform.localhost", change, platform), 403)
		check(call("PUT", statusPath, operatorLogin.AccessToken, origin, "platform.localhost", change, platform), 200)
		check(call("PUT", statusPath, operatorLogin.AccessToken, origin, "platform.localhost", change, platform), 409)
		if _, err := ids.Authenticate(ctx, a, login.AccessToken); !errors.Is(err, identity.ErrSession) {
			t.Fatal("locked session survived", err)
		}
		if _, err := ids.Refresh(ctx, a, "admin", login.RefreshToken); !errors.Is(err, identity.ErrSession) {
			t.Fatal("locked refresh survived", err)
		}
		if _, err := ids.Login(ctx, a, "admin", extra.AccountName, "SelfChanged123!", "", ""); err == nil {
			t.Fatal("locked account logged in")
		}
		check(call("POST", path, operatorLogin.AccessToken, origin, "platform.localhost", createInput, platform), 409)
		check(call("PUT", path+"/"+otherLogin.User.ID.String()+"/status", operatorLogin.AccessToken, origin, "platform.localhost", change, platform), 404)
		check(call("PUT", path+"/"+teacher.ID.String()+"/status", operatorLogin.AccessToken, origin, "platform.localhost", change, platform), 404)
		locked := decodePage(call("GET", directoryPath+"&status=LOCKED", operatorLogin.AccessToken, "", "platform.localhost", nil, platform))
		if locked.Total != 1 || locked.Items[0].ID != extra.ID {
			t.Fatal("status filter wrong", locked)
		}
		change = control.TenantAdminStatusInput{Status: "ACTIVE", ExpectedStatus: "LOCKED"}
		check(call("PUT", statusPath, operatorLogin.AccessToken, origin, "platform.localhost", change, platform), 200)
		_, err = ids.Login(ctx, a, "admin", extra.AccountName, "SelfChanged123!", "", "")
		must(t, err)
		// Unlock never restores revoked refresh sessions.
		if _, err := ids.Refresh(ctx, a, "admin", login.RefreshToken); !errors.Is(err, identity.ErrSession) {
			t.Fatal("old refresh restored on unlock", err)
		}
		var auditCount int64
		must(t, owner.Table("platform.operator_audits").Where("tenant_id=? AND action IN ('TENANT_ADMIN_CREATED','TENANT_ADMIN_STATUS:ACTIVE','TENANT_ADMIN_STATUS:LOCKED')", a.ID).Count(&auditCount).Error)
		if auditCount != 3 {
			t.Fatal("missing audits or failed writes audited", auditCount)
		}
	})
	// Recovery remains possible for a suspended school and does not unlock it.
	must(t, svc.SetTenantStatus(ctx, operator, a.ID, control.StatusInput{Status: "SUSPENDED", ExpectedStatus: "ACTIVE"}))
	check(call("POST", path+"/"+extra.ID.String()+"/password", operatorLogin.AccessToken, origin, "platform.localhost", input, platform), 200)
	var current tenancy.Tenant
	must(t, owner.Where("id=?", a.ID).Take(&current).Error)
	if current.Status != "SUSPENDED" {
		t.Fatal("password reset unlocked school")
	}
	must(t, svc.Logout(ctx, operator))
	check(call("POST", resetPath, operatorLogin.AccessToken, origin, "platform.localhost", input, platform), 401)
	if _, err := svc.TenantAdminAccounts(ctx, operator, a.ID); err == nil {
		t.Fatal("revoked operator read admin accounts")
	}
	if err := svc.ResetTenantAdminPassword(ctx, operator, a.ID, extra.ID, input); err == nil {
		t.Fatal("revoked operator reset password")
	}
}
