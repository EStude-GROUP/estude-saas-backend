package integration

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/mailer"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/EStude-IUH/estude-backend/migrations"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

func TestG02Identity(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g01.sh: includes G02")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated identity tests")
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	must(t, err)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g02-a-"+uuid.NewString()[:8], "G02 A")
	b := provision(t, owner, "g02-b-"+uuid.NewString()[:8], "G02 B")
	runtimeURL := *u
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, err := database.Open(runtimeURL.String())
	must(t, err)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cache, _, err := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, err)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g02-jwt-", 5), JWTIssuer: "g02", JWTAudience: "school", AccessTTL: time.Minute, SessionTTL: time.Hour}
	var mailMu sync.Mutex
	messages := map[string]string{}
	mails, err := mailer.New(store, senderFunc(func(_ context.Context, m mailer.Message) error {
		mailMu.Lock()
		defer mailMu.Unlock()
		messages[m.To] = m.Body
		return nil
	}), base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	must(t, err)
	service := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}, Mail: mails, OTPSecret: strings.Repeat("g02-otp-", 5)}
	if endpoint := os.Getenv("ESTUDE_TEST_S3_URL"); endpoint != "" {
		backend, e := storage.NewS3(endpoint, endpoint, "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
		must(t, e)
		service.Storage = &storage.Service{Store: store, Backend: backend}
	}
	server := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: service, Storage: service.Storage}).Router()
	login, err := service.Login(ctx, a, "admin", "admin", password, "g02", "127.0.0.1")
	must(t, err)
	admin, err := service.Authenticate(ctx, a, login.AccessToken)
	must(t, err)
	request := func(method, path, token string, body any, tenant tenancy.Tenant) *httptest.ResponseRecorder {
		var reader io.Reader
		if body != nil {
			data, e := json.Marshal(body)
			must(t, e)
			reader = bytes.NewReader(data)
		}
		req := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, reader)
		req.Host = "admin-" + tenant.Slug + ".localhost"
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		portal := "admin"
		if token != "" {
			if claims, e := service.Tokens.Parse(token, tenant.ID); e == nil {
				portal = strings.ToLower(claims.Role)
			}
		} else {
			parts := strings.Split(path, "/")
			if len(parts) > 2 && identity.PortalRole(parts[2]) != "" {
				portal = parts[2]
			}
		}
		req.Host = portal + "-" + tenant.Slug + ".localhost"
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		return w
	}
	check := func(t *testing.T, w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("HTTP %d, expected %d: %s", w.Code, status, w.Body.String())
		}
	}
	decode := func(w *httptest.ResponseRecorder, out any) {
		t.Helper()
		var envelope struct{ Data json.RawMessage }
		must(t, json.Unmarshal(w.Body.Bytes(), &envelope))
		must(t, json.Unmarshal(envelope.Data, out))
	}
	patch := func(v any) map[string]json.RawMessage {
		data, e := json.Marshal(v)
		must(t, e)
		var out map[string]json.RawMessage
		must(t, json.Unmarshal(data, &out))
		return out
	}
	account := func(role, name string) identity.User {
		u, e := service.CreateAccount(ctx, a, admin, identity.CreateInput{FullName: "Test " + name, AccountName: name, Role: role})
		must(t, e)
		// These fixtures exercise post-setup account operations.
		if role != "STUDENT" {
			must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".users SET must_change_password=false WHERE id=?`, u.ID).Error)
		}
		return u
	}
	setEmail := func(user identity.User, email string) {
		_, e := service.UpdateAccount(ctx, a, admin, user.ID, "profile_admin", patch(map[string]any{"email": email}))
		must(t, e)
	}
	latestCode := func(email string) string {
		var deliveries []mailer.Delivery
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("recipient=? AND status='PENDING'", email).Order("created_at").Find(&deliveries).Error
		}))
		if len(deliveries) == 0 {
			t.Fatal("missing durable OTP intent")
		}
		for _, d := range deliveries {
			must(t, mails.Deliver(ctx, a, d.ID))
		}
		mailMu.Lock()
		defer mailMu.Unlock()
		body := messages[email]
		parts := strings.Split(body, ": ")
		if len(parts) != 2 || len(parts[1]) != 6 {
			t.Fatal("invalid OTP template")
		}
		return parts[1]
	}
	resetCooldown := func(id uuid.UUID) {
		must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".auth_otp_challenges SET sent_at=now()-interval '61 seconds' WHERE id=?`, id).Error)
	}
	var teacher, student, parent identity.User
	t.Run("default_password_settings_create_three_roles_no_secret_response", func(t *testing.T) {
		w := request("GET", "/users/default-password-settings", login.AccessToken, nil, a)
		check(t, w, 200)
		w = request("POST", "/users", login.AccessToken, map[string]any{"fullName": "Missing Default", "accountName": "missing.default", "role": "TEACHER"}, a)
		check(t, w, 400)
		w = request("PATCH", "/users/default-password-settings", login.AccessToken, map[string]string{"teacherDefaultPassword": password, "studentDefaultPassword": password, "parentDefaultPassword": password}, a)
		check(t, w, 200)
		if strings.Contains(w.Body.String(), password) || strings.Contains(w.Body.String(), "argon2") {
			t.Fatal("settings leaked credentials")
		}
		w = request("PATCH", "/users/default-password-settings", login.AccessToken, map[string]string{"teacherDefaultPassword": ""}, a)
		check(t, w, 400)
		for _, role := range []string{"TEACHER", "STUDENT", "PARENT"} {
			w = request("POST", "/users", login.AccessToken, map[string]any{"fullName": "Test " + role, "accountName": strings.ToLower(role) + ".main", "role": role}, a)
			check(t, w, 201)
			var u identity.User
			decode(w, &u)
			switch role {
			case "TEACHER":
				teacher = u
				must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".users SET must_change_password=false WHERE id=?`, u.ID).Error)
			case "STUDENT":
				student = u
			case "PARENT":
				parent = u
				must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".users SET must_change_password=false WHERE id=?`, u.ID).Error)
			}
		}
		w = request("POST", "/auth/student/register", "", map[string]string{}, a)
		check(t, w, 403)
	})
	t.Run("account_filters_profile_null_dates_validation_and_tenant_scope", func(t *testing.T) {
		w := request("GET", "/users?page=1&limit=2&role=TEACHER&search=teacher", login.AccessToken, nil, a)
		check(t, w, 200)
		var page identity.UsersPage
		decode(w, &page)
		if len(page.Items) != 1 || page.Meta.Total != 1 || page.Meta.TotalPages != 1 {
			t.Fatalf("bad filter %+v", page.Meta)
		}
		check(t, request("GET", "/users?limit=101", login.AccessToken, nil, a), 400)
		check(t, request("GET", "/users?createdFrom=2027-01-01&createdTo=2026-01-01", login.AccessToken, nil, a), 400)
		id := teacher.ID.String()
		w = request("PATCH", "/users/"+id, login.AccessToken, map[string]any{"email": " Teacher@Example.test ", "birthday": "2001-01-02", "phoneNumber": "0912345678", "gender": "F"}, a)
		check(t, w, 200)
		decode(w, &teacher)
		if teacher.Email == nil || *teacher.Email != "teacher@example.test" || teacher.Gender == nil {
			t.Fatal("profile normalization")
		}
		w = request("PATCH", "/users/"+id, login.AccessToken, map[string]any{"phoneNumber": nil}, a)
		check(t, w, 200)
		decode(w, &teacher)
		if teacher.Email == nil || teacher.PhoneNumber != nil {
			t.Fatal("null versus omitted")
		}
		check(t, request("PATCH", "/users/"+id, login.AccessToken, map[string]any{"passwordHash": "takeover"}, a), 400)
		lb, e := service.Login(ctx, b, "admin", "admin", password, "g02", "127.0.0.1")
		must(t, e)
		check(t, request("GET", "/users/"+id, lb.AccessToken, nil, b), 404)
		check(t, request("PATCH", "/users/"+admin.User.ID.String()+"/status", login.AccessToken, map[string]string{"status": "LOCKED"}, a), 403)
		check(t, request("PATCH", "/users/"+admin.User.ID.String()+"/role", login.AccessToken, map[string]string{"role": "TEACHER"}, a), 403)
		accent, e := service.CreateAccount(ctx, a, admin, identity.CreateInput{FullName: "Hoàng Đặng", AccountName: "accent.user", Role: "TEACHER"})
		must(t, e)
		page, e = service.ListUsers(ctx, a, identity.UserFilter{Page: 1, Limit: 20, Search: "hoang dang"})
		must(t, e)
		if page.Meta.Total != 1 || page.Items[0].ID != accent.ID || page.Items[0].UpdatedByFullName == nil || *page.Items[0].UpdatedByFullName != admin.User.FullName {
			t.Fatal("accent search or actor hydration failed")
		}
		_, e = service.UpdateAccount(ctx, a, admin, accent.ID, "profile_admin", patch(map[string]string{"fullName": "Nguyễn Ánh"}))
		must(t, e)
		page, e = service.ListUsers(ctx, a, identity.UserFilter{Page: 1, Limit: 20, Search: "nguyen anh"})
		must(t, e)
		if page.Meta.Total != 1 || page.Items[0].ID != accent.ID {
			t.Fatal("rename did not refresh keyword")
		}
	})
	t.Run("first_login_gate_otp_encrypted_outbox_wrong_attempts_and_atomic_completion", func(t *testing.T) {
		_, e := service.DefaultSettings(ctx, a, admin, map[string]string{"studentRequirePasswordChange": "true"})
		must(t, e)
		ls, e := service.Login(ctx, a, "student", student.AccountName, password, "g02", "127.0.0.1")
		must(t, e)
		if !ls.User.RequiresFirstLoginSetup {
			t.Fatal("student bypassed setup")
		}
		check(t, request("GET", "/auth/me", ls.AccessToken, nil, a), 200)
		check(t, request("GET", "/permissions/me", ls.AccessToken, nil, a), 403)
		check(t, request("PATCH", "/auth/profile", ls.AccessToken, map[string]string{"email": "x@example.test"}, a), 403)
		w := request("POST", "/auth/student/first-login/request-otp", ls.AccessToken, map[string]string{"email": "student@example.test"}, a)
		check(t, w, 200)
		var challenge identity.OTPRequested
		decode(w, &challenge)
		code := latestCode("student@example.test")
		var count int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("outbox_events").Where("payload::text LIKE ?", "%"+code+"%").Count(&count).Error
		}))
		if count != 0 {
			t.Fatal("plaintext OTP in outbox")
		}
		wrong := "000000"
		if wrong == code {
			wrong = "999999"
		}
		input := identity.ConfirmOTPInput{ChallengeID: challenge.ChallengeID, Code: wrong, NewPassword: "NewStudent123!", ConfirmNewPassword: "NewStudent123!", Email: "student@example.test"}
		for i := 0; i < 5; i++ {
			check(t, request("POST", "/auth/student/first-login/complete", ls.AccessToken, input, a), 400)
		}
		input.Code = code
		check(t, request("POST", "/auth/student/first-login/complete", ls.AccessToken, input, a), 400)
		var c identity.Challenge
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("id=?", challenge.ChallengeID).Take(&c).Error }))
		if c.Attempts != 5 {
			t.Fatalf("wrong attempts rolled back: %d", c.Attempts)
		}
		check(t, request("POST", "/auth/student/first-login/request-otp", ls.AccessToken, map[string]string{"email": "student@example.test"}, a), 429)
		resetCooldown(challenge.ChallengeID)
		w = request("POST", "/auth/student/first-login/request-otp", ls.AccessToken, map[string]string{"email": "student@example.test"}, a)
		check(t, w, 200)
		decode(w, &challenge)
		input.ChallengeID = challenge.ChallengeID
		input.Code = latestCode("student@example.test")
		check(t, request("POST", "/auth/student/first-login/complete", ls.AccessToken, input, a), 200)
		check(t, request("GET", "/auth/me", ls.AccessToken, nil, a), 401)
		ls, e = service.Login(ctx, a, "student", student.AccountName, input.NewPassword, "g02", "127.0.0.1")
		must(t, e)
		if ls.User.RequiresFirstLoginSetup || ls.User.EmailVerifiedAt == nil {
			t.Fatal("setup not completed")
		}
		check(t, request("GET", "/permissions/me", ls.AccessToken, nil, a), 200)
	})
	t.Run("reset_password_no_enumeration_portal_scope_one_use_and_session_revocation", func(t *testing.T) {
		old, e := service.Login(ctx, a, "teacher", teacher.AccountName, password, "g02", "127.0.0.1")
		must(t, e)
		var known, unknown identity.OTPRequested
		w := request("POST", "/auth/teacher/password-reset/request", "", map[string]string{"accountName": teacher.AccountName}, a)
		check(t, w, 200)
		decode(w, &known)
		w = request("POST", "/auth/teacher/password-reset/request", "", map[string]string{"accountName": "unknown.account"}, a)
		check(t, w, 200)
		decode(w, &unknown)
		if known.ExpiresIn != unknown.ExpiresIn || known.RetryAfter != unknown.RetryAfter || known.ChallengeID == unknown.ChallengeID {
			t.Fatal("enumeration or shared challenge")
		}
		input := identity.ConfirmOTPInput{ChallengeID: known.ChallengeID, Code: latestCode("teacher@example.test"), NewPassword: "ResetTeacher123!", ConfirmNewPassword: "ResetTeacher123!"}
		check(t, request("POST", "/auth/parent/password-reset/confirm", "", input, a), 400)
		check(t, request("POST", "/auth/teacher/password-reset/confirm", "", input, b), 400)
		check(t, request("POST", "/auth/teacher/password-reset/confirm", "", input, a), 200)
		check(t, request("POST", "/auth/teacher/password-reset/confirm", "", input, a), 400)
		check(t, request("GET", "/auth/me", old.AccessToken, nil, a), 401)
		if _, e := service.Login(ctx, a, "teacher", teacher.AccountName, password, "g02", "127.0.0.1"); !errors.Is(e, identity.ErrCredentials) {
			t.Fatal("old password remains usable", e)
		}
		fresh, e := service.Login(ctx, a, "teacher", teacher.AccountName, input.NewPassword, "g02", "127.0.0.1")
		must(t, e)
		check(t, request("PATCH", "/auth/profile", fresh.AccessToken, map[string]any{"phoneNumber": "0912345678"}, a), 200)
		w = request("PATCH", "/auth/teacher/change-password", fresh.AccessToken, map[string]string{"currentPassword": input.NewPassword, "newPassword": "ChangedTeacher123!", "confirmNewPassword": "ChangedTeacher123!"}, a)
		check(t, w, 200)
		check(t, request("GET", "/auth/me", fresh.AccessToken, nil, a), 401)
	})
	t.Run("otp_password_snapshot_pending_state_expiry_and_new_password_validation", func(t *testing.T) {
		u := account("PARENT", "otp.snapshot")
		setEmail(u, "snapshot@example.test")
		c, e := service.RequestOTP(ctx, a, "parent", u.AccountName, "", nil)
		must(t, e)
		code := latestCode("snapshot@example.test")
		in := identity.ConfirmOTPInput{ChallengeID: c.ChallengeID, Code: code, NewPassword: "SnapshotNew123!", ConfirmNewPassword: "mismatch"}
		if e := service.ConfirmOTP(ctx, a, "parent", in, nil); !errors.Is(e, identity.ErrInvalid) {
			t.Fatal("accepted mismatched password", e)
		}
		var row identity.Challenge
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("id=?", c.ChallengeID).Take(&row).Error }))
		if row.Attempts != 0 || row.ConsumedAt != nil {
			t.Fatal("bad password consumed challenge")
		}
		l, e := service.Login(ctx, a, "parent", u.AccountName, password, "g02", "127.0.0.1")
		must(t, e)
		p, e := service.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
		must(t, service.ChangePassword(ctx, a, p, password, "SnapshotOther123!", "SnapshotOther123!"))
		in.ConfirmNewPassword = in.NewPassword
		if e := service.ConfirmOTP(ctx, a, "parent", in, nil); !errors.Is(e, identity.ErrOTP) {
			t.Fatal("challenge survived password change", e)
		}
		pending, e := service.CreateAccount(ctx, a, admin, identity.CreateInput{FullName: "Pending Parent", AccountName: "pending.parent", Role: "PARENT", Status: "PENDING"})
		must(t, e)
		setEmail(pending, "pending@example.test")
		c, e = service.RequestOTP(ctx, a, "parent", pending.AccountName, "", nil)
		must(t, e)
		in = identity.ConfirmOTPInput{ChallengeID: c.ChallengeID, Code: latestCode("pending@example.test"), NewPassword: "PendingNew123!", ConfirmNewPassword: "PendingNew123!"}
		must(t, service.ConfirmOTP(ctx, a, "parent", in, nil))
		pending, e = service.GetUser(ctx, a, pending.ID)
		must(t, e)
		if pending.Status != "PENDING" {
			t.Fatal("reset activated pending account")
		}
		resetCooldown(c.ChallengeID)
		c, e = service.RequestOTP(ctx, a, "parent", pending.AccountName, "", nil)
		must(t, e)
		in.ChallengeID = c.ChallengeID
		in.Code = latestCode("pending@example.test")
		must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".auth_otp_challenges SET expires_at=now()-interval '1 second' WHERE id=?`, c.ChallengeID).Error)
		if e := service.ConfirmOTP(ctx, a, "parent", in, nil); !errors.Is(e, identity.ErrOTP) {
			t.Fatal("accepted expired OTP", e)
		}
	})
	t.Run("policy_revision_empty_default_union_protected_manager_and_group_rules", func(t *testing.T) {
		w := request("GET", "/permissions/catalog", login.AccessToken, nil, a)
		check(t, w, 200)
		if strings.Contains(w.Body.String(), "defaultGroups") {
			t.Fatal("catalog leaked implementation defaults")
		}
		w = request("GET", "/permissions/policy", login.AccessToken, nil, a)
		check(t, w, 200)
		var policy identity.Snapshot
		decode(w, &policy)
		w = request("POST", "/permissions/groups", login.AccessToken, map[string]any{"revision": policy.Revision, "name": "Editors", "category": "Testing", "permissions": []string{"accounts.update"}}, a)
		check(t, w, 201)
		decode(w, &policy)
		var group uuid.UUID
		for _, g := range policy.Policy.Groups {
			if g.Name == "Editors" {
				group = g.ID
				if !containsString(g.Permissions, "accounts.read") {
					t.Fatal("missing implied read")
				}
			}
		}
		if group == uuid.Nil {
			t.Fatal("group not created")
		}
		check(t, request("POST", "/permissions/groups", login.AccessToken, map[string]any{"revision": 0, "name": "Stale", "category": "Testing", "permissions": []string{}}, a), 409)
		w = request("PATCH", "/permissions/users/"+parent.ID.String(), login.AccessToken, map[string]any{"revision": policy.Revision, "groupIds": []uuid.UUID{}}, a)
		check(t, w, 200)
		decode(w, &policy)
		e, err := service.Effective(ctx, a, parent)
		must(t, err)
		if len(e.Permissions) != 0 {
			t.Fatal("explicit empty restored defaults")
		}
		w = request("PATCH", "/permissions/users/"+parent.ID.String(), login.AccessToken, map[string]any{"revision": policy.Revision, "groupIds": nil}, a)
		check(t, w, 200)
		decode(w, &policy)
		e, err = service.Effective(ctx, a, parent)
		must(t, err)
		if len(e.Permissions) == 0 {
			t.Fatal("null did not restore defaults")
		}
		w = request("PATCH", "/permissions/users/"+parent.ID.String(), login.AccessToken, map[string]any{"revision": policy.Revision, "groupIds": []uuid.UUID{group}}, a)
		check(t, w, 200)
		decode(w, &policy)
		check(t, request("DELETE", "/permissions/groups/"+group.String(), login.AccessToken, map[string]any{"revision": policy.Revision}, a), 409)
		pl, e2 := service.Login(ctx, a, "parent", parent.AccountName, password, "g02", "127.0.0.1")
		must(t, e2)
		check(t, request("PATCH", "/users/"+admin.User.ID.String(), pl.AccessToken, map[string]string{"email": "takeover@example.test"}, a), 403)
		check(t, request("PATCH", "/permissions/users/"+admin.User.ID.String(), login.AccessToken, map[string]any{"revision": policy.Revision, "groupIds": []uuid.UUID{}}, a), 403)
		w = request("PATCH", "/permissions/users/"+parent.ID.String(), login.AccessToken, map[string]any{"revision": policy.Revision, "groupIds": []uuid.UUID{}}, a)
		check(t, w, 200)
		decode(w, &policy)
		check(t, request("PATCH", "/users/"+teacher.ID.String(), pl.AccessToken, map[string]string{"fullName": "Unauthorized"}, a), 403)
		w = request("DELETE", "/permissions/groups/"+group.String(), login.AccessToken, map[string]any{"revision": policy.Revision}, a)
		check(t, w, 200)
		decode(w, &policy)
		check(t, request("GET", "/permissions/users?search=parent", login.AccessToken, nil, a), 200)
		for _, g := range policy.Policy.Groups {
			if g.DefaultFor != nil {
				check(t, request("DELETE", "/permissions/groups/"+g.ID.String(), login.AccessToken, map[string]any{"revision": policy.Revision}, a), 400)
				break
			}
		}
	})
	t.Run("otp_concurrent_consume_and_per_scope_send_limit", func(t *testing.T) {
		u := account("PARENT", "otp.race")
		setEmail(u, "race@example.test")
		c, e := service.RequestOTP(ctx, a, "parent", u.AccountName, "", nil)
		must(t, e)
		in := identity.ConfirmOTPInput{ChallengeID: c.ChallengeID, Code: latestCode("race@example.test"), NewPassword: "RaceNew123!", ConfirmNewPassword: "RaceNew123!"}
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); errs <- service.ConfirmOTP(ctx, a, "parent", in, nil) }()
		}
		wg.Wait()
		close(errs)
		success, denied := 0, 0
		for e := range errs {
			if e == nil {
				success++
			} else if errors.Is(e, identity.ErrOTP) {
				denied++
			} else {
				t.Fatal(e)
			}
		}
		if success != 1 || denied != 1 {
			t.Fatal("OTP consumed twice")
		}
		for i := 0; i < 4; i++ {
			resetCooldown(c.ChallengeID)
			_, e = service.RequestOTP(ctx, a, "parent", u.AccountName, "", nil)
			must(t, e)
		}
		resetCooldown(c.ChallengeID)
		if _, e := service.RequestOTP(ctx, a, "parent", u.AccountName, "", nil); !errors.Is(e, identity.ErrOTPThrottled) {
			t.Fatal("per-account send cap bypassed", e)
		}
	})
	t.Run("default_group_self_lockout_union_and_creation_escalation_guards", func(t *testing.T) {
		p, e := service.Policy(ctx, a)
		must(t, e)
		var adminGroup identity.Group
		for _, g := range p.Policy.Groups {
			if g.DefaultFor != nil && *g.DefaultFor == "ADMIN" {
				adminGroup = g
			}
		}
		_, e = service.SaveGroup(ctx, a, admin, identity.SaveGroupInput{Revision: p.Revision, ID: &adminGroup.ID, Name: adminGroup.Name, Category: adminGroup.Category, Permissions: []string{}})
		if !errors.Is(e, identity.ErrForbidden) {
			t.Fatal("manager removed own final group grant", e)
		}
		p, e = service.Policy(ctx, a)
		must(t, e)
		change, e := service.SaveGroup(ctx, a, admin, identity.SaveGroupInput{Revision: p.Revision, Name: "Account Creators", Category: "Testing", Permissions: []string{"accounts.create", "accounts.update"}})
		must(t, e)
		var creatorGroup uuid.UUID
		for _, g := range change.Policy.Groups {
			if g.Name == "Account Creators" {
				creatorGroup = g.ID
			}
		}
		change, e = service.SaveGroup(ctx, a, admin, identity.SaveGroupInput{Revision: change.Revision, Name: "Account Status", Category: "Testing", Permissions: []string{"accounts.status"}})
		must(t, e)
		var statusGroup uuid.UUID
		var parentGroup identity.Group
		for _, g := range change.Policy.Groups {
			if g.Name == "Account Status" {
				statusGroup = g.ID
			}
			if g.DefaultFor != nil && *g.DefaultFor == "PARENT" {
				parentGroup = g
			}
		}
		editor := account("TEACHER", "limited.editor")
		ids := []uuid.UUID{creatorGroup, statusGroup}
		change, e = service.AssignGroups(ctx, a, admin, editor.ID, change.Revision, &ids)
		must(t, e)
		l, e := service.Login(ctx, a, "teacher", editor.AccountName, password, "g02", "127.0.0.1")
		must(t, e)
		actor, e := service.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
		if !actor.Can("accounts.create") || !actor.Can("accounts.status") || actor.Can("authorization.manage") {
			t.Fatal("incorrect union")
		}
		_, e = service.UpdateAccount(ctx, a, actor, admin.User.ID, "status", patch(map[string]string{"status": "LOCKED"}))
		if !errors.Is(e, identity.ErrForbidden) {
			t.Fatal("editor locked manager", e)
		}
		oldPermissions := append([]string{}, parentGroup.Permissions...)
		change, e = service.SaveGroup(ctx, a, admin, identity.SaveGroupInput{Revision: change.Revision, ID: &parentGroup.ID, Name: parentGroup.Name, Category: parentGroup.Category, Permissions: append(parentGroup.Permissions, "authorization.manage")})
		must(t, e)
		_, e = service.CreateAccount(ctx, a, actor, identity.CreateInput{FullName: "Escalation Parent", AccountName: "escalation.parent", Role: "PARENT"})
		if !errors.Is(e, identity.ErrForbidden) {
			t.Fatal("editor created manager", e)
		}
		change, e = service.SaveGroup(ctx, a, admin, identity.SaveGroupInput{Revision: change.Revision, ID: &parentGroup.ID, Name: parentGroup.Name, Category: parentGroup.Category, Permissions: oldPermissions})
		must(t, e)
		empty := []uuid.UUID{}
		_, e = service.AssignGroups(ctx, a, admin, editor.ID, change.Revision, &empty)
		must(t, e)
		_, e = service.CreateAccount(ctx, a, actor, identity.CreateInput{FullName: "Stale Permission", AccountName: "stale.permission", Role: "TEACHER"})
		if !errors.Is(e, identity.ErrForbidden) {
			t.Fatal("mutation trusted stale grants", e)
		}
	})
	t.Run("concurrent_policy_writers_compare_revision_and_stale_actor_fails", func(t *testing.T) {
		p, e := service.Policy(ctx, a)
		must(t, e)
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for _, name := range []string{"Concurrent A", "Concurrent B"} {
			wg.Add(1)
			go func(name string) {
				defer wg.Done()
				_, e := service.SaveGroup(ctx, a, admin, identity.SaveGroupInput{Revision: p.Revision, Name: name, Category: "Testing", Permissions: []string{"accounts.read"}})
				errs <- e
			}(name)
		}
		wg.Wait()
		close(errs)
		success, conflict := 0, 0
		for e := range errs {
			if e == nil {
				success++
			} else if errors.Is(e, saas.ErrConflict) {
				conflict++
			} else {
				t.Fatal(e)
			}
		}
		if success != 1 || conflict != 1 {
			t.Fatalf("CAS failed %d/%d", success, conflict)
		}
		fresh, e := service.Login(ctx, a, "admin", "admin", password, "g02", "127.0.0.1")
		must(t, e)
		stale, e := service.Authenticate(ctx, a, fresh.AccessToken)
		must(t, e)
		must(t, service.Revoke(ctx, a, stale, &stale.Session.ID))
		_, e = service.CreateAccount(ctx, a, stale, identity.CreateInput{FullName: "Stale Actor", AccountName: "stale.actor", Role: "TEACHER"})
		if !errors.Is(e, identity.ErrSession) {
			t.Fatal("revoked actor mutated accounts", e)
		}
	})
	t.Run("status_and_role_changes_revoke_access_and_refresh", func(t *testing.T) {
		u := account("TEACHER", "status.user")
		l, e := service.Login(ctx, a, "teacher", u.AccountName, password, "g02", "127.0.0.1")
		must(t, e)
		check(t, request("PATCH", "/users/"+u.ID.String()+"/status", login.AccessToken, map[string]string{"status": "LOCKED"}, a), 200)
		check(t, request("GET", "/auth/me", l.AccessToken, nil, a), 401)
		if _, e = service.Refresh(ctx, a, "teacher", l.RefreshToken); !errors.Is(e, identity.ErrSession) {
			t.Fatal("locked account refreshed", e)
		}
		check(t, request("PATCH", "/users/"+u.ID.String()+"/status", login.AccessToken, map[string]string{"status": "ACTIVE"}, a), 200)
		l, e = service.Login(ctx, a, "teacher", u.AccountName, password, "g02", "127.0.0.1")
		must(t, e)
		check(t, request("PATCH", "/users/"+u.ID.String()+"/role", login.AccessToken, map[string]string{"role": "PARENT"}, a), 200)
		check(t, request("GET", "/auth/me", l.AccessToken, nil, a), 401)
		if _, e = service.Refresh(ctx, a, "teacher", l.RefreshToken); !errors.Is(e, identity.ErrSession) {
			t.Fatal("old role refreshed", e)
		}
	})
	t.Run("excel_all_templates_atomic_import_formulas_and_filtered_export", func(t *testing.T) {
		for _, role := range []string{"TEACHER", "STUDENT", "PARENT"} {
			w := request("GET", "/users/import-template?role="+role, login.AccessToken, nil, a)
			check(t, w, 200)
			book, e := excelize.OpenReader(bytes.NewReader(w.Body.Bytes()))
			must(t, e)
			sheet := book.GetSheetName(0)
			head, e := book.GetCellValue(sheet, "A1")
			must(t, e)
			if head != role+"_CODE" {
				t.Fatal("wrong template", head)
			}
			book.Close()
		}
		makeFile := func(accounts []string, formula bool) []byte {
			data, e := identity.ImportTemplate("TEACHER")
			must(t, e)
			book, e := excelize.OpenReader(bytes.NewReader(data))
			must(t, e)
			defer book.Close()
			sheet := book.GetSheetName(0)
			for i, name := range accounts {
				row := i + 2
				cell, _ := excelize.CoordinatesToCellName(1, row)
				must(t, book.SetCellStr(sheet, cell, name))
				cell, _ = excelize.CoordinatesToCellName(2, row)
				must(t, book.SetCellStr(sheet, cell, "Imported "+name))
				if formula {
					must(t, book.SetCellFormula(sheet, cell, "1+1"))
				}
			}
			buf, e := book.WriteToBuffer()
			must(t, e)
			return buf.Bytes()
		}
		out, e := service.ImportUsers(ctx, a, admin, "TEACHER", makeFile([]string{"atomic.good", "teacher.main"}, false))
		must(t, e)
		if out.CreatedCount != 0 || out.FailedCount != 2 {
			t.Fatalf("partial import %+v", out)
		}
		page, e := service.ListUsers(ctx, a, identity.UserFilter{Page: 1, Limit: 20, Search: "atomic.good"})
		must(t, e)
		if page.Meta.Total != 0 {
			t.Fatal("half imported file")
		}
		out, e = service.ImportUsers(ctx, a, admin, "TEACHER", makeFile([]string{"formula.user"}, true))
		must(t, e)
		if out.CreatedCount != 0 || len(out.Errors) == 0 {
			t.Fatal("formula imported")
		}
		data := makeFile([]string{"atomic.good", "atomic.second"}, false)
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		must(t, form.WriteField("role", "TEACHER"))
		part, e := form.CreateFormFile("file", "users.xlsx")
		must(t, e)
		_, e = part.Write(data)
		must(t, e)
		must(t, form.Close())
		req := httptest.NewRequest("POST", "http://admin-"+a.Slug+".localhost/api/v1/users/import", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		check(t, w, 201)
		decode(w, &out)
		if out.CreatedCount != 2 {
			t.Fatalf("HTTP import %+v", out)
		}
		w = request("GET", "/users/export?search=atomic.&limit=1", login.AccessToken, nil, a)
		check(t, w, 200)
		book, e := excelize.OpenReader(bytes.NewReader(w.Body.Bytes()))
		must(t, e)
		defer book.Close()
		rows, e := book.GetRows(book.GetSheetName(0))
		must(t, e)
		if len(rows) != 3 || len(rows[0]) != 20 {
			t.Fatal("export used pagination or wrong columns")
		}
		for _, r := range rows {
			for _, v := range r {
				if strings.Contains(v, "argon2") || v == password {
					t.Fatal("export exposed credential")
				}
			}
		}
	})
	t.Run("avatar_storage_public_facade_tenant_boundary_and_quota_reclaim", func(t *testing.T) {
		if service.Storage == nil {
			t.Skip("S3 fixture required")
		}
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		img.Set(0, 0, color.RGBA{R: 255, A: 255})
		var bytesPNG bytes.Buffer
		must(t, png.Encode(&bytesPNG, img))
		var upload bytes.Buffer
		form := multipart.NewWriter(&upload)
		part, e := form.CreateFormFile("file", "avatar.png")
		must(t, e)
		_, e = part.Write(bytesPNG.Bytes())
		must(t, e)
		must(t, form.Close())
		req := httptest.NewRequest("POST", "http://admin-"+a.Slug+".localhost/api/v1/auth/profile/avatar", &upload)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		uploaded := httptest.NewRecorder()
		server.ServeHTTP(uploaded, req)
		check(t, uploaded, 201)
		out, e := service.GetUser(ctx, a, admin.User.ID)
		must(t, e)
		if out.AvatarURL == nil || out.AvatarObjectID == nil {
			t.Fatal("avatar not attached")
		}
		w := request("GET", "/auth/avatars/"+admin.User.ID.String(), "", nil, a)
		check(t, w, 200)
		if !bytes.Equal(w.Body.Bytes(), bytesPNG.Bytes()) {
			t.Fatal("wrong avatar bytes")
		}
		check(t, request("GET", "/auth/avatars/"+admin.User.ID.String(), "", nil, b), 404)
		if _, e := service.SetAvatar(ctx, a, admin, []byte("<svg onload=alert(1)>"), false); !errors.Is(e, identity.ErrInvalid) {
			t.Fatal("accepted unsafe avatar", e)
		}
		check(t, request("DELETE", "/auth/profile/avatar", login.AccessToken, nil, a), 200)
		check(t, request("GET", "/auth/avatars/"+admin.User.ID.String(), "", nil, a), 404)
		_, e = service.Storage.Cleanup(ctx, a)
		must(t, e)
		var obj storage.Object
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("id=?", *out.AvatarObjectID).Take(&obj).Error }))
		if obj.Status != "EXPIRED" {
			t.Fatal("retired avatar not reclaimed", obj.Status)
		}
		_, e = service.Storage.Cleanup(ctx, a)
		must(t, e)
		var usage struct{ Used, Reserved int64 }
		must(t, owner.Table("platform.quota_usage").Where("tenant_id=? AND resource='storage_bytes'", a.ID).Take(&usage).Error)
		if usage.Used != 0 || usage.Reserved != 0 {
			t.Fatal("avatar quota not reclaimed exactly once", usage)
		}
	})
	t.Run("refresh_rotation_concurrent_reuse_logout_devices_and_cleanup", func(t *testing.T) {
		u := account("PARENT", "session.user")
		l, e := service.Login(ctx, a, "parent", u.AccountName, password, "g02", "127.0.0.1")
		must(t, e)
		var wg sync.WaitGroup
		results := make(chan identity.LoginResult, 2)
		errs := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r, e := service.Refresh(ctx, a, "parent", l.RefreshToken)
				if e == nil {
					results <- r
				} else {
					errs <- e
				}
			}()
		}
		wg.Wait()
		close(results)
		close(errs)
		if len(results) != 1 || len(errs) != 1 {
			t.Fatal("concurrent reuse not serialized")
		}
		for r := range results {
			if _, e := service.Authenticate(ctx, a, r.AccessToken); !errors.Is(e, identity.ErrSession) {
				t.Fatal("reused token failed to revoke winning rotation", e)
			}
		}
		l, e = service.Login(ctx, a, "parent", u.AccountName, password, "device A", "127.0.0.1")
		must(t, e)
		second, e := service.Login(ctx, a, "parent", u.AccountName, password, "device B", "127.0.0.1")
		must(t, e)
		w := request("GET", "/auth/sessions", l.AccessToken, nil, a)
		check(t, w, 200)
		var sessions []struct {
			ID      uuid.UUID
			Current bool
		}
		decode(w, &sessions)
		if len(sessions) != 2 {
			t.Fatal("wrong device sessions")
		}
		var secondID uuid.UUID
		for _, v := range sessions {
			if !v.Current {
				secondID = v.ID
			}
		}
		check(t, request("DELETE", "/auth/parent/sessions/"+secondID.String(), l.AccessToken, nil, a), 200)
		check(t, request("GET", "/auth/me", second.AccessToken, nil, a), 401)
		check(t, request("POST", "/auth/parent/logout-all", l.AccessToken, map[string]any{}, a), 200)
		check(t, request("GET", "/auth/me", l.AccessToken, nil, a), 401)
		l, e = service.Login(ctx, a, "parent", u.AccountName, password, "device C", "127.0.0.1")
		must(t, e)
		check(t, request("POST", "/auth/parent/logout", l.AccessToken, map[string]any{}, a), 200)
		check(t, request("GET", "/auth/me", l.AccessToken, nil, a), 401)
		must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".refresh_sessions SET expires_at=now()-interval '1 day' WHERE user_id=?`, u.ID).Error)
		must(t, store.Within(ctx, a, identity.Cleanup))
		must(t, store.Within(ctx, a, identity.Cleanup))
	})
	t.Run("append_only_audit_and_registered_portal_isolation", func(t *testing.T) {
		if err := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec("DELETE FROM identity_audits").Error }); err == nil {
			t.Fatal("runtime erased account audit")
		}
		if err := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec("DELETE FROM permission_policy_audits").Error }); err == nil {
			t.Fatal("runtime erased policy audit")
		}
		req := httptest.NewRequest("GET", "http://teacher-"+a.Slug+".localhost/api/v1/users", nil)
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		check(t, w, 403)
	})
	t.Run("excel_10000_row_limit_batch_outbox_audit_and_formula_safe_export", func(t *testing.T) {
		data, e := identity.ImportTemplate("TEACHER")
		must(t, e)
		book, e := excelize.OpenReader(bytes.NewReader(data))
		must(t, e)
		sheet := book.GetSheetName(0)
		for i := 0; i < 10001; i++ {
			a, _ := excelize.CoordinatesToCellName(1, i+2)
			b, _ := excelize.CoordinatesToCellName(2, i+2)
			must(t, book.SetCellStr(sheet, a, fmt.Sprintf("bulk.%05d", i)))
			must(t, book.SetCellStr(sheet, b, "Bulk Teacher"))
		}
		buf, e := book.WriteToBuffer()
		must(t, e)
		if _, e := service.ImportUsers(ctx, a, admin, "TEACHER", buf.Bytes()); !errors.Is(e, identity.ErrInvalid) {
			t.Fatal("accepted more than 10000 rows", e)
		}
		must(t, book.RemoveRow(sheet, 10002))
		buf, e = book.WriteToBuffer()
		must(t, e)
		must(t, book.Close())
		start := time.Now()
		out, e := service.ImportUsers(ctx, a, admin, "TEACHER", buf.Bytes())
		must(t, e)
		if out.CreatedCount != 10000 {
			t.Fatal("bulk import incomplete", out.CreatedCount)
		}
		t.Logf("Imported 10000 accounts with audit/outbox in %s", time.Since(start))
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			// A freshly imported fixture may not have planner statistics yet. Read
			// the three bounded sets separately, then verify every imported ID;
			// this avoids a large join depending on autovacuum timing on CI.
			var users []struct{ ID uuid.UUID }
			if err := tx.Raw(`SELECT id FROM users WHERE account_name LIKE 'bulk.%'`).Scan(&users).Error; err != nil {
				return err
			}
			if len(users) != 10000 {
				return fmt.Errorf("incomplete atomic batch: %d accounts", len(users))
			}
			for _, query := range []string{`SELECT target_id AS id FROM identity_audits WHERE action='ACCOUNT_CREATED'`, `SELECT aggregate_id AS id FROM outbox_events WHERE event_type='identity.user-created.v1'`} {
				var refs []struct{ ID uuid.UUID }
				if err := tx.Raw(query).Scan(&refs).Error; err != nil {
					return err
				}
				counts := make(map[uuid.UUID]int, len(refs))
				for _, ref := range refs {
					counts[ref.ID]++
				}
				for _, user := range users {
					if counts[user.ID] != 1 {
						return fmt.Errorf("atomic batch account %s has %d references: %s", user.ID, counts[user.ID], query)
					}
				}
			}
			return nil
		}))
		formula, e := service.CreateAccount(ctx, a, admin, identity.CreateInput{FullName: "=1+1", AccountName: "export.formula", Role: "TEACHER"})
		must(t, e)
		export, e := service.ExportUsers(ctx, a, identity.UserFilter{Page: 1, Limit: 20, Search: formula.AccountName})
		must(t, e)
		exportBook, e := excelize.OpenReader(bytes.NewReader(export))
		must(t, e)
		defer exportBook.Close()
		v, e := exportBook.GetCellValue(exportBook.GetSheetName(0), "B2")
		must(t, e)
		f, e := exportBook.GetCellFormula(exportBook.GetSheetName(0), "B2")
		must(t, e)
		if v != "=1+1" || f != "" {
			t.Fatal("export interpreted user text as formula", v, f)
		}
	})
	t.Run("optional_first_login_policy_and_parent_direct_access", func(t *testing.T) {
		tenant := provision(t, owner, "g02-setup-"+uuid.NewString()[:8], "First login")
		adminLogin, e := service.Login(ctx, tenant, "admin", "admin", password, "setup", "127.0.0.1")
		must(t, e)
		w := request("PATCH", "/users/default-password-settings", adminLogin.AccessToken, map[string]string{
			"teacherDefaultPassword": "111111", "studentDefaultPassword": "111111", "parentDefaultPassword": "111111",
		}, tenant)
		check(t, w, 200)
		if strings.Contains(w.Body.String(), "111111") || strings.Contains(w.Body.String(), "argon2") {
			t.Fatal("settings leaked credentials")
		}
		for _, role := range []string{"teacher", "student", "parent"} {
			w = request("POST", "/users", adminLogin.AccessToken, map[string]string{
				"fullName": "Setup " + role, "accountName": "setup." + role, "role": strings.ToUpper(role),
			}, tenant)
			check(t, w, 201)
			initial, err := service.Login(ctx, tenant, role, "setup."+role, "111111", "setup", "127.0.0.1")
			must(t, err)
			if initial.User.RequiresFirstLoginSetup {
				t.Fatal("default policy must not require setup", role)
			}
			check(t, request("GET", "/permissions/me", initial.AccessToken, nil, tenant), 200)
		}
		for _, payload := range []map[string]any{
			{"studentRequirePasswordChange": nil}, {"studentRequirePasswordChange": "true"}, {"parentRequirePasswordChange": true},
		} {
			check(t, request("PATCH", "/users/default-password-settings", adminLogin.AccessToken, payload, tenant), 400)
		}
		check(t, request("PATCH", "/users/default-password-settings", adminLogin.AccessToken, map[string]bool{
			"teacherRequirePasswordChange": true, "studentRequirePasswordChange": true,
		}, tenant), 200)
		for _, role := range []string{"teacher", "student"} {
			t.Run(role+"_password_only_without_mail", func(t *testing.T) {
				initial, err := service.Login(ctx, tenant, role, "setup."+role, "111111", "setup", "127.0.0.1")
				must(t, err)
				rotated, err := service.Refresh(ctx, tenant, role, initial.RefreshToken)
				must(t, err)
				if !initial.User.RequiresFirstLoginSetup || !rotated.User.RequiresFirstLoginSetup {
					t.Fatal("opt-in policy not enforced")
				}
				check(t, request("GET", "/permissions/me", rotated.AccessToken, nil, tenant), 403)
				check(t, request("POST", "/auth/parent/first-login/complete", rotated.AccessToken, map[string]string{
					"newPassword": "ChosenPassword123!", "confirmNewPassword": "ChosenPassword123!",
				}, tenant), 403)
				check(t, request("POST", "/auth/"+role+"/first-login/complete", rotated.AccessToken, map[string]string{
					"newPassword": "111111", "confirmNewPassword": "111111",
				}, tenant), 400)
				originalMail := service.Mail
				service.Mail = nil
				w = request("POST", "/auth/"+role+"/first-login/complete", rotated.AccessToken, map[string]string{
					"newPassword": "ChosenPassword123!", "confirmNewPassword": "ChosenPassword123!",
				}, tenant)
				service.Mail = originalMail
				check(t, w, 200)
				if !strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age=0") {
					t.Fatal("setup did not clear cookie")
				}
				check(t, request("GET", "/auth/me", initial.AccessToken, nil, tenant), 401)
				check(t, request("GET", "/auth/me", rotated.AccessToken, nil, tenant), 401)
				fresh, err := service.Login(ctx, tenant, role, "setup."+role, "ChosenPassword123!", "setup", "127.0.0.1")
				must(t, err)
				if fresh.User.RequiresFirstLoginSetup || fresh.User.Email != nil || fresh.User.EmailVerifiedAt != nil {
					t.Fatal("password-only setup must not require or verify email")
				}
				check(t, request("GET", "/permissions/me", fresh.AccessToken, nil, tenant), 200)
			})
		}
		t.Run("parent_ignores_old_setup_flag_and_keeps_issued_password", func(t *testing.T) {
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				return tx.Model(&identity.User{}).Where("account_name='setup.parent'").Update("must_change_password", true).Error
			}))
			initial, err := service.Login(ctx, tenant, "parent", "setup.parent", "111111", "setup", "127.0.0.1")
			must(t, err)
			rotated, err := service.Refresh(ctx, tenant, "parent", initial.RefreshToken)
			must(t, err)
			if initial.User.RequiresFirstLoginSetup || rotated.User.RequiresFirstLoginSetup {
				t.Fatal("parent blocked by legacy flag")
			}
			check(t, request("GET", "/users/me/children", rotated.AccessToken, nil, tenant), 200)
			check(t, request("POST", "/auth/parent/first-login/complete", rotated.AccessToken, map[string]string{
				"newPassword": "ChosenPassword123!", "confirmNewPassword": "ChosenPassword123!",
			}, tenant), 403)
		})
		t.Run("policy_applies_to_new_imported_and_existing_uncompleted_accounts", func(t *testing.T) {
			w = request("POST", "/users", adminLogin.AccessToken, map[string]string{
				"fullName": "Waiting teacher", "accountName": "waiting.teacher", "role": "TEACHER",
			}, tenant)
			check(t, w, 201)
			var waiting identity.User
			decode(w, &waiting)
			if !waiting.RequiresFirstLoginSetup {
				t.Fatal("new account ignored configured policy")
			}
			book := excelize.NewFile()
			defer book.Close()
			must(t, book.SetSheetRow("Sheet1", "A1", &[]string{"TEACHER_CODE", "TEACHER_NAME"}))
			must(t, book.SetSheetRow("Sheet1", "A2", &[]string{"import.setup", "Imported teacher"}))
			data, err := book.WriteToBuffer()
			must(t, err)
			actor, err := service.Authenticate(ctx, tenant, adminLogin.AccessToken)
			must(t, err)
			out, err := service.ImportUsers(ctx, tenant, actor, "TEACHER", data.Bytes())
			must(t, err)
			if out.CreatedCount != 1 {
				t.Fatal(out)
			}
			imported, err := service.Login(ctx, tenant, "teacher", "import.setup", "111111", "setup", "127.0.0.1")
			must(t, err)
			if !imported.User.RequiresFirstLoginSetup {
				t.Fatal("import ignored configured policy")
			}
			check(t, request("GET", "/permissions/me", imported.AccessToken, nil, tenant), 403)
			check(t, request("PATCH", "/users/default-password-settings", adminLogin.AccessToken, map[string]bool{
				"teacherRequirePasswordChange": false, "studentRequirePasswordChange": false,
			}, tenant), 200)
			check(t, request("GET", "/permissions/me", imported.AccessToken, nil, tenant), 200)
			fresh, err := service.Login(ctx, tenant, "teacher", "setup.teacher", "ChosenPassword123!", "setup", "127.0.0.1")
			must(t, err)
			if fresh.User.RequiresFirstLoginSetup {
				t.Fatal("policy changed completed account")
			}
		})
		t.Run("migration_releases_old_setup_without_changing_credentials", func(t *testing.T) {
			script, err := migrations.Files.ReadFile("tenant/018_optional_first_login.sql")
			must(t, err)
			// The tenant already has the columns from initial provisioning. Run
			// the data migration against existing accounts with legacy flags.
			dataMigration := string(script)[strings.Index(string(script), "UPDATE users"):]
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				var before []identity.User
				if err := tx.Where("role IN ('TEACHER','STUDENT','PARENT')").Find(&before).Error; err != nil {
					return err
				}
				if err := tx.Model(&identity.User{}).Where("role IN ('TEACHER','STUDENT','PARENT')").Update("must_change_password", true).Error; err != nil {
					return err
				}
				if err := tx.Exec(dataMigration).Error; err != nil {
					return err
				}
				for _, original := range before {
					var after identity.User
					if err := tx.Where("id=?", original.ID).Take(&after).Error; err != nil {
						return err
					}
					if after.MustChangePassword || after.RequiresFirstLoginSetup || after.PasswordHash != original.PasswordHash || after.Status != original.Status {
						return fmt.Errorf("migration changed credentials or retained gate for %s", original.AccountName)
					}
				}
				return nil
			}))
		})
		t.Run("migration_preserves_changed_passwords", func(t *testing.T) {
			script, err := migrations.Files.ReadFile("tenant/016_first_login_all_roles.sql")
			must(t, err)
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				var defaults identity.DefaultSettings
				if err := tx.Take(&defaults).Error; err != nil {
					return err
				}
				now := time.Now().UTC()
				for _, role := range []string{"TEACHER", "PARENT"} {
					for _, scenario := range []string{"never", "default", "changed", "completed"} {
						u, err := identity.CreateUser(tx, "Legacy "+scenario, strings.ToLower(role)+".legacy."+scenario, password, role)
						if err != nil {
							return err
						}
						changes := map[string]any{"must_change_password": false}
						if scenario != "never" {
							changes["last_login_at"] = now
						}
						if scenario == "default" || scenario == "completed" {
							hash := defaults.TeacherDefaultPasswordHash
							if role == "PARENT" {
								hash = defaults.ParentDefaultPasswordHash
							}
							changes["password_hash"] = *hash
						}
						if scenario == "completed" {
							changes["first_login_completed_at"] = now
						}
						if err := tx.Model(&u).Updates(changes).Error; err != nil {
							return err
						}
					}
				}
				return tx.Exec(string(script)).Error
			}))
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				var users []identity.User
				if err := tx.Where("account_name LIKE '%legacy%' OR role='ADMIN'").Find(&users).Error; err != nil {
					return err
				}
				for _, u := range users {
					expected := u.Role == "TEACHER" && (strings.HasSuffix(u.AccountName, ".never") || strings.HasSuffix(u.AccountName, ".default"))
					if u.RequiresFirstLoginSetup != expected {
						t.Errorf("unexpected migrated setup state for %s", u.AccountName)
					}
				}
				return nil
			}))
		})
	})
	if os.Getenv("ESTUDE_G02_BROWSER") == "1" {
		t.Run("chrome_four_portals_and_cross_tab_ui", func(t *testing.T) {
			uiTenant := provision(t, owner, "g02-ui-"+uuid.NewString()[:8], "G02 Browser")
			uiLogin, e := service.Login(ctx, uiTenant, "admin", "admin", password, "fixture", "127.0.0.1")
			must(t, e)
			uiAdmin, e := service.Authenticate(ctx, uiTenant, uiLogin.AccessToken)
			must(t, e)
			_, e = service.DefaultSettings(ctx, uiTenant, uiAdmin, map[string]string{"teacherDefaultPassword": "111111", "studentDefaultPassword": "111111", "parentDefaultPassword": "111111"})
			must(t, e)
			for _, role := range []string{"TEACHER", "PARENT", "STUDENT"} {
				u, err := service.CreateAccount(ctx, uiTenant, uiAdmin, identity.CreateInput{FullName: "Browser " + role, AccountName: "browser." + strings.ToLower(role), Role: role})
				must(t, err)
				if role == "PARENT" {
					_, err = service.UpdateAccount(ctx, uiTenant, uiAdmin, u.ID, "profile_admin", patch(map[string]string{"email": "browser.parent@example.test"}))
					must(t, err)
				}
				must(t, e)
			}
			if os.Getenv("ESTUDE_G04_BROWSER") == "1" {
				backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
				must(t, e)
				service.Storage = &storage.Service{Store: store, Backend: backend}
			}
			uiConfig := cfg
			if os.Getenv("ESTUDE_G03_BROWSER") == "1" {
				g03BrowserSeed(t, ctx, store, uiTenant, uiAdmin)
			}
			if os.Getenv("ESTUDE_G05_BROWSER") == "1" {
				var term academic.Term
				must(t, store.Within(ctx, uiTenant, func(tx *gorm.DB) error { return tx.Where("display_order=1").Take(&term).Error }))
				_, e = (&academic.Service{Store: store}).SaveTerm(ctx, uiTenant, uiAdmin, term.ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
				must(t, e)
			}
			uiConfig.TrustedProxies = []string{"127.0.0.1/32"}
			uiApplication := &httpapi.Server{Config: uiConfig, DB: runtime, Redis: cache, Tenants: store, Identity: service, Storage: service.Storage}
			if os.Getenv("ESTUDE_G10_BROWSER") == "1" {
				uiApplication.AILearning = &ailearning.Service{Store: store, Storage: service.Storage, Provider: &g10BrowserProvider{}}
			}
			if os.Getenv("ESTUDE_G11_BROWSER") == "1" {
				uiApplication.AILearning = &ailearning.Service{Store: store, Storage: service.Storage, Provider: &g11BrowserProvider{}}
			}
			uiRouter := uiApplication.Router()
			if os.Getenv("ESTUDE_G10_BROWSER") == "1" {
				uiApplication.StudyCoach.InsightsEnabled = true
				g10BrowserStart(t, ctx, uiTenant, uiApplication)
			}
			if os.Getenv("ESTUDE_G11_BROWSER") == "1" {
				g11BrowserSource(t, ctx, uiTenant, uiApplication)
			}
			if os.Getenv("ESTUDE_G12_BROWSER") == "1" {
				must(t, owner.Exec("UPDATE platform.tenant_settings SET display_name='Trường Chrome G12',primary_color='#167d55' WHERE tenant_id=?", uiTenant.ID).Error)
				second := provision(t, owner, "g02-b-"+uuid.NewString()[:8], "Trường Chrome B")
				must(t, owner.Exec("UPDATE platform.tenant_settings SET display_name='Trường Chrome B',primary_color='#a12662' WHERE tenant_id=?", second.ID).Error)
				t.Setenv("ESTUDE_BROWSER_SECOND_SLUG", second.Slug)
			}
			apiServer := httptest.NewServer(uiRouter)
			defer apiServer.Close()
			mailServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				recipient := r.URL.Query().Get("recipient")
				if recipient == "" {
					recipient = "browser.student@example.test"
				}
				if !containsString([]string{"browser.student@example.test", "browser.teacher@example.test", "browser.parent@example.test"}, recipient) {
					w.WriteHeader(400)
					return
				}
				var pending []mailer.Delivery
				err := store.Within(ctx, uiTenant, func(tx *gorm.DB) error {
					return tx.Where("recipient=? AND status='PENDING'", recipient).Find(&pending).Error
				})
				if err == nil {
					for _, d := range pending {
						if err = mails.Deliver(ctx, uiTenant, d.ID); err != nil {
							break
						}
					}
				}
				if err != nil {
					w.WriteHeader(500)
					return
				}
				mailMu.Lock()
				defer mailMu.Unlock()
				parts := strings.Split(messages[recipient], ": ")
				if len(parts) != 2 {
					w.WriteHeader(404)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"code": parts[1]})
			}))
			defer mailServer.Close()
			cmd := exec.Command("node", "../../scripts/g02/browser.cjs")
			cmd.Env = append(os.Environ(), "ESTUDE_BROWSER_API="+apiServer.URL, "ESTUDE_BROWSER_MAIL="+mailServer.URL, "ESTUDE_BROWSER_SLUG="+uiTenant.Slug)
			data, err := cmd.CombinedOutput()
			t.Log(string(data))
			must(t, err)
		})
	}
}
func containsString(values []string, key string) bool {
	for _, v := range values {
		if v == key {
			return true
		}
	}
	return false
}
