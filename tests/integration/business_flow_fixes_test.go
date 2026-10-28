package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/attendance"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBusinessFlowFixes(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run ESTUDE_TEST_RUN=TestCourseWorkspace bash scripts/test-g01.sh")
	}
	parsed, e := url.Parse(dsn)
	if e != nil || parsed.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("requires isolated fixture")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	tenant := provision(t, owner, "audit-"+uuid.NewString()[:8], "Course school")
	runtimeURL := *parsed
	runtimeURL.User = url.UserPassword("estude_api", "local_api_password")
	runtime, e := database.Open(runtimeURL.String())
	must(t, e)
	defer database.Close(runtime)
	store := tenancy.NewStore(runtime)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("course-jwt-", 5), JWTIssuer: "course", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}, ClassProjection: academic.ClassProjection}
	users := map[string]identity.User{}
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher1": "TEACHER", "teacher2": "TEACHER", "teacher3": "TEACHER", "student1": "STUDENT", "student2": "STUDENT", "student3": "STUDENT", "parent1": "PARENT", "restricted": "ADMIN"} {
			u, err := identity.CreateUser(tx, name, name, password, role)
			if err != nil {
				return err
			}
			if err = tx.Model(&u).Update("must_change_password", false).Error; err != nil {
				return err
			}
			users[name] = u
		}
		return nil
	}))
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	refreshes := map[string]string{}
	for _, name := range []string{"admin", "teacher1", "teacher2", "teacher3", "student1", "student2", "student3", "parent1", "restricted"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, err := auth.Login(ctx, tenant, role, name, password, "course-test", "127.0.0.1")
		must(t, err)
		p, err := auth.Authenticate(ctx, tenant, l.AccessToken)
		must(t, err)
		ps[name] = p
		tokens[name] = l.AccessToken
		refreshes[name] = l.RefreshToken
	}
	ac := &academic.Service{Store: store}
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := now.AddDate(0, -1, 0)
	mid := now.AddDate(0, 4, 0)
	end := now.AddDate(0, 10, 0)
	date := func(d time.Time) string { return d.Format("2006-01-02") }
	year, e := ac.SaveYear(ctx, tenant, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("Course year"), StartsAt: g03ptr(date(start)), EndsAt: g03ptr(date(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: date(start), EndsAt: date(mid)}, {StartsAt: date(mid.AddDate(0, 0, 1)), EndsAt: date(end)}}}, false)
	must(t, e)
	terms, e := ac.Terms(ctx, tenant, ps["admin"], &year.ID)
	must(t, e)
	term, e := ac.SaveTerm(ctx, tenant, ps["admin"], terms[0].ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, tenant, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("MATH"), Name: g03ptr("Math"), VietnameseName: g03ptr("Toán")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, tenant, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("12A1"), Name: g03ptr("Lớp 12A1")}, false)
	must(t, e)
	for _, name := range []string{"student1", "student2"} {
		_, e = ac.ClassMember(ctx, tenant, ps["admin"], cl.ID, users[name].ID, false, false)
		must(t, e)
	}

	ats := &attendance.Service{Store: store}
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: auth, Academic: ac, Attendance: ats}).Router()
	call := func(path string, actor string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "http://admin-"+tenant.Slug+".localhost/api/v1"+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if actor != "" {
			req.Header.Set("Authorization", "Bearer "+tokens[actor])
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s got %d want %d: %s", path, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	t.Run("archive_requires_settled_sources_in_both_paths", func(t *testing.T) {
		course, err := ac.CreateCourse(ctx, tenant, ps["admin"], academic.CourseInput{TermID: term.ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, SectionKey: "FIX", EnrollmentMode: "CLASS_ROSTER", Teachers: []academic.CourseTeacherInput{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}}})
		must(t, err)
		_, err = ac.ChangeCourse(ctx, tenant, ps["admin"], course.ID, uuid.Nil, "open", academic.CourseChange{})
		must(t, err)
		session, err := ats.Create(ctx, tenant, ps["teacher1"], cl.ID, attendance.Create{CourseOfferingID: &course.ID, SubjectID: sub.ID, TermID: term.ID, Date: time.Now().In(time.FixedZone("ICT", 7*3600)).Format("2006-01-02")})
		must(t, err)
		_, err = ats.Change(ctx, tenant, ps["teacher1"], session.ID, "records", attendance.Change{Version: attendance.Version{ExpectedUpdatedAt: session.UpdatedAt, ExpectedReopenedCount: g03ptr(0)}, Records: []attendance.Mark{{StudentID: users["student1"].ID, Status: "PRESENT"}, {StudentID: users["student2"].ID, Status: "PRESENT"}}})
		must(t, err)
		detail, err := ats.Detail(ctx, tenant, ps["teacher1"], session.ID)
		must(t, err)
		session = detail["session"].(attendance.Session)
		_, err = ac.ChangeCourse(ctx, tenant, ps["admin"], course.ID, uuid.Nil, "close", academic.CourseChange{})
		must(t, err)
		rec := call("/course-offerings/"+course.ID.String()+"/archive", "admin", map[string]any{}, 409)
		if !strings.Contains(rec.Body.String(), "ATTENDANCE_UNFINALIZED") || !strings.Contains(rec.Body.String(), session.ID.String()) {
			t.Fatal("missing actionable archive blockers", rec.Body.String())
		}
		v, err := ac.Courses(ctx, tenant, ps["admin"], "get", course.ID)
		must(t, err)
		_ = v
		var row academic.Course
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Take(&row, "id=?", course.ID).Error }))
		if row.Status != "CLOSED" {
			t.Fatal("failed archive mutated course")
		}
		archived := "ARCHIVED"
		_, err = ac.ConfigureCourse(ctx, tenant, ps["admin"], course.ID, academic.CourseConfiguration{Revision: row.Revision, Status: &archived}, nil)
		var blockers *academic.ClosureBlockers
		if !errors.As(err, &blockers) {
			t.Fatalf("configuration bypassed archive checks: %v", err)
		}
		_, err = ats.Change(ctx, tenant, ps["teacher1"], session.ID, "finalize", attendance.Change{Version: attendance.Version{ExpectedUpdatedAt: session.UpdatedAt, ExpectedReopenedCount: g03ptr(0)}})
		must(t, err)
		call("/course-offerings/"+course.ID.String()+"/archive", "admin", map[string]any{}, 200)
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return attendance.ClosureValidator(tx, term.ID, "COMPLETED") }))
	})
	t.Run("unrelated_course_does_not_block_archive", func(t *testing.T) {
		for _, section := range []string{"OTHER_PENDING", "OTHER_EMPTY"} {
			c, err := ac.CreateCourse(ctx, tenant, ps["admin"], academic.CourseInput{TermID: term.ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, SectionKey: section, EnrollmentMode: "CLASS_ROSTER", Teachers: []academic.CourseTeacherInput{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}}})
			must(t, err)
			_, err = ac.ChangeCourse(ctx, tenant, ps["admin"], c.ID, uuid.Nil, "open", academic.CourseChange{})
			must(t, err)
			if section == "OTHER_PENDING" {
				_, err = ats.Create(ctx, tenant, ps["teacher1"], cl.ID, attendance.Create{CourseOfferingID: &c.ID, SubjectID: sub.ID, TermID: term.ID, Date: time.Now().In(time.FixedZone("ICT", 7*3600)).Format("2006-01-02")})
				must(t, err)
			} else {
				_, err = ac.ChangeCourse(ctx, tenant, ps["admin"], c.ID, uuid.Nil, "close", academic.CourseChange{})
				must(t, err)
				var row academic.Course
				must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Take(&row, "id=?", c.ID).Error }))
				status := "ARCHIVED"
				_, err = ac.ConfigureCourse(ctx, tenant, ps["admin"], c.ID, academic.CourseConfiguration{Revision: row.Revision, Status: &status}, nil)
				must(t, err)
			}
		}
	})
	t.Run("draft_grade_blocks_archive_and_closed_course_allows_publication", func(t *testing.T) {
		c, err := ac.CreateCourse(ctx, tenant, ps["admin"], academic.CourseInput{TermID: term.ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, SectionKey: "GRADE_DRAFT", EnrollmentMode: "CLASS_ROSTER", Teachers: []academic.CourseTeacherInput{{TeacherID: users["teacher1"].ID, Role: "PRIMARY_TEACHER"}}})
		must(t, err)
		_, err = ac.ChangeCourse(ctx, tenant, ps["admin"], c.ID, uuid.Nil, "open", academic.CourseChange{})
		must(t, err)
		gb := &gradebook.Service{Store: store}
		book, err := gb.Configure(ctx, tenant, ps["admin"], gradebook.ConfigureInput{CourseOfferingID: &c.ID, Scope: gradebook.Scope{ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID}, Policy: gradebook.Policy{ResultMode: "DUAL", AssessmentMode: "NUMERIC", AnnualPeriods: 35}})
		must(t, err)
		item, err := gb.CreateManual(ctx, tenant, ps["teacher1"], book.ID, gradebook.ManualInput{Title: "Draft activity grade", MaxScore: 10, AssessmentPurpose: "REGULAR"})
		must(t, err)
		grade := gradebook.ManualGradeInput{StudentID: users["student1"].ID, EvaluationStatus: "GRADED", Score: g03ptr(8.0), Publish: false, Reason: "Draft grading"}
		_, err = gb.SaveManual(ctx, tenant, ps["teacher1"], book.ID, item.ID, grade)
		must(t, err)
		_, err = ac.ChangeCourse(ctx, tenant, ps["admin"], c.ID, uuid.Nil, "close", academic.CourseChange{})
		must(t, err)
		rec := call("/course-offerings/"+c.ID.String()+"/archive", "admin", map[string]any{}, 409)
		if !strings.Contains(rec.Body.String(), "GRADE_DRAFTS") || !strings.Contains(rec.Body.String(), item.ID.String()) {
			t.Fatal("draft grade not identified", rec.Body.String())
		}
		grade.Publish = true
		_, err = gb.SaveManual(ctx, tenant, ps["teacher1"], book.ID, item.ID, grade)
		must(t, err)
		call("/course-offerings/"+c.ID.String()+"/archive", "admin", map[string]any{}, 200)
	})
	t.Run("school_recovery_without_email_for_all_three_roles", func(t *testing.T) {
		for _, name := range []string{"student1", "teacher2", "parent1"} {
			id := users[name].ID
			role := strings.ToLower(users[name].Role)
			in := identity.ResetAccountPasswordInput{NewPassword: "Temporary-Password-123!", ConfirmNewPassword: "Temporary-Password-123!"}
			if !ps["admin"].Can("accounts.reset_password") {
				t.Fatal("missing default admin recovery permission")
			}
			call("/users/"+id.String()+"/password", "", in, 401)
			challenge := identity.Challenge{ID: uuid.New(), UserID: &id, Portal: role, Purpose: "RESET_PASSWORD", ScopeHash: uuid.NewString(), CodeHash: g03ptr("old-code"), PasswordHashSnapshot: g03ptr(users[name].PasswordHash), SendCount: 1, WindowStartedAt: time.Now(), SentAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Create(&challenge).Error }))
			call("/users/"+id.String()+"/password", "admin", in, 200)
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Take(&challenge, "id=?", challenge.ID).Error }))
			if challenge.ConsumedAt == nil || challenge.CodeHash != nil || challenge.PasswordHashSnapshot != nil {
				t.Fatal("old OTP survived recovery")
			}
			if _, err := auth.Refresh(ctx, tenant, role, refreshes[name]); err == nil {
				t.Fatal("old refresh session survived recovery")
			}
			_, err := auth.DefaultSettings(ctx, tenant, ps["admin"], map[string]string{"studentRequirePasswordChange": "false", "teacherRequirePasswordChange": "false"})
			must(t, err)

			if _, err := auth.Authenticate(ctx, tenant, tokens[name]); err == nil {
				t.Fatal("old session survived reset")
			}
			if _, err := auth.Login(ctx, tenant, role, name, password, "test", "127.0.0.1"); err == nil {
				t.Fatal("old password still valid")
			}
			login, err := auth.Login(ctx, tenant, role, name, in.NewPassword, "test", "127.0.0.1")
			must(t, err)
			if !login.User.RequiresFirstLoginSetup {
				t.Fatal("temporary password did not require change", role)
			}
			p, err := auth.Authenticate(ctx, tenant, login.AccessToken)
			must(t, err)
			err = store.Within(ctx, tenant, func(tx *gorm.DB) error { _, e := identity.AuthorizeTx(tx, p); return e })
			if !errors.Is(err, identity.ErrForbidden) {
				t.Fatal("temporary credential can use normal business", err)
			}
			must(t, auth.CompleteFirstLogin(ctx, tenant, role, p, "Chosen-Password-456!", "Chosen-Password-456!"))
			if _, err := auth.Authenticate(ctx, tenant, login.AccessToken); err == nil {
				t.Fatal("temporary session survived completion")
			}
			completed, err := auth.Login(ctx, tenant, role, name, "Chosen-Password-456!", "test", "127.0.0.1")
			must(t, err)
			if completed.User.RequiresFirstLoginSetup {
				t.Fatal("setup flag was not cleared", role)
			}
			var count int64
			must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
				return tx.Table("identity_audits").Where("target_id=? AND action='ACCOUNT_PASSWORD_RESET'", id).Count(&count).Error
			}))
			if count != 1 {
				t.Fatal("reset audit missing", count)
			}
		}
	})
	t.Run("recovery_requires_role_permission_tenant_and_keeps_locked_state", func(t *testing.T) {
		in := identity.ResetAccountPasswordInput{NewPassword: "Recovery-Password-789!", ConfirmNewPassword: "Recovery-Password-789!"}
		if err := auth.ResetAccountPassword(ctx, tenant, ps["teacher3"], users["student2"].ID, in); !errors.Is(err, identity.ErrForbidden) {
			t.Fatal("teacher can reset another user", err)
		}
		call("/users/"+ps["admin"].User.ID.String()+"/password", "admin", in, 403)
		call("/users/"+uuid.NewString()+"/password", "admin", in, 404)
		bad := in
		bad.ConfirmNewPassword = "mismatch"
		call("/users/"+users["student2"].ID.String()+"/password", "admin", bad, 400)
		_, err := auth.UpdateAccount(ctx, tenant, ps["admin"], users["student2"].ID, "status", map[string]json.RawMessage{"status": json.RawMessage(`"LOCKED"`)})
		must(t, err)
		call("/users/"+users["student2"].ID.String()+"/password", "admin", in, 200)
		u, err := auth.GetUser(ctx, tenant, users["student2"].ID)
		must(t, err)
		if u.Status != "LOCKED" {
			t.Fatal("recovery unlocked account")
		}
		if _, err = auth.Login(ctx, tenant, "student", "student2", in.NewPassword, "test", "127.0.0.1"); err == nil {
			t.Fatal("locked user logged in")
		}
		// Even a teacher explicitly granted the permission cannot operate school recovery.
		policy, err := auth.Policy(ctx, tenant)
		must(t, err)
		changed, err := auth.SaveGroup(ctx, tenant, ps["admin"], identity.SaveGroupInput{Revision: policy.Revision, Name: "Recovery-only teacher", Category: "Test", Permissions: []string{"accounts.reset_password"}})
		must(t, err)
		ids := []uuid.UUID{}
		for _, g := range changed.Snapshot.Policy.Groups {
			if g.Name == "Recovery-only teacher" {
				ids = append(ids, g.ID)
			}
		}
		if len(ids) != 1 {
			t.Fatal("fixture recovery group missing")
		}
		_, err = auth.AssignGroups(ctx, tenant, ps["admin"], users["teacher3"].ID, changed.Snapshot.Revision, &ids)
		must(t, err)
		if err := auth.ResetAccountPassword(ctx, tenant, ps["teacher3"], users["student3"].ID, in); !errors.Is(err, identity.ErrForbidden) {
			t.Fatal("teacher with permission could reset another user", err)
		}
		// A real ADMIN with explicit empty groups cannot inherit default reset permission.
		snapshot, err := auth.Policy(ctx, tenant)
		must(t, err)
		empty := []uuid.UUID{}
		_, err = auth.AssignGroups(ctx, tenant, ps["admin"], ps["restricted"].User.ID, snapshot.Revision, &empty)
		must(t, err)
		call("/users/"+users["student3"].ID.String()+"/password", "restricted", in, 403)
		other := provision(t, owner, "recovery-other-"+uuid.NewString()[:8], "Other recovery school")
		var otherStudent identity.User
		must(t, store.Within(ctx, other, func(tx *gorm.DB) error {
			var e error
			otherStudent, e = identity.CreateUser(tx, "Other student", "student", password, "STUDENT")
			return e
		}))
		call("/users/"+otherStudent.ID.String()+"/password", "admin", in, 404)

	})
}
