package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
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
	check(call("POST", resetPath, operatorLogin.AccessToken, "http://admin."+a.Slug+".localhost", "admin."+a.Slug+".localhost", input, platform), 404)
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
	check(call("PATCH", "/api/v1/auth/admin/change-password", adminLogin.AccessToken, "", "admin."+a.Slug+".localhost", map[string]string{"currentPassword": "WrongCurrent123!", "newPassword": input.NewPassword, "confirmNewPassword": input.NewPassword}, school), 400)
	check(call("POST", "/api/v1/auth/admin/password-reset/request", "", "", "admin."+a.Slug+".localhost", map[string]string{"accountName": "admin"}, school), 403)
	check(call("POST", "/api/v1/auth/admin/password-reset/confirm", "", "", "admin."+a.Slug+".localhost", identity.ConfirmOTPInput{ChallengeID: uuid.New(), Code: "123456", NewPassword: input.NewPassword, ConfirmNewPassword: input.NewPassword}, school), 403)
	check(call("POST", resetPath, operatorLogin.AccessToken, origin, "platform.localhost", input, platform), 200)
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
	check(call("PATCH", "/api/v1/auth/admin/change-password", selfLogin.AccessToken, "", "admin."+a.Slug+".localhost", map[string]string{"currentPassword": password, "newPassword": "SelfChanged123!", "confirmNewPassword": "SelfChanged123!"}, school), 200)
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
