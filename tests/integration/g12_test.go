package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/attendance"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/modules/reporting"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestG12Portals(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g12.sh")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated question test")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g12-a-"+uuid.NewString()[:8], "G12 A")
	b := provision(t, owner, "g12-b-"+uuid.NewString()[:8], "G12 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g12-jwt-", 5), JWTIssuer: "g12", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT", "student2": "STUDENT", "parent": "PARENT", "outsider": "STUDENT"} {
			v, e := identity.CreateUser(tx, name, name, password, role)
			if e != nil {
				return e
			}
			if e = tx.Model(&v).Update("must_change_password", false).Error; e != nil {
				return e
			}
			users[name] = v
		}
		return nil
	}))
	for _, name := range []string{"admin", "teacher", "other", "student", "student2", "parent", "outsider"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "g12", "127.0.0.1")
		must(t, e)
		tokens[name] = l.AccessToken
		ps[name], e = auth.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
	}
	ac := &academic.Service{Store: store}
	start := time.Now().UTC().AddDate(0, 0, -10)
	end := start.AddDate(1, 0, 0)
	mid := start.AddDate(0, 6, 0)
	format := func(v time.Time) string { return v.Format("2006-01-02") }
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G12 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G12-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G12-10A1"), Name: g03ptr("Lớp G12")}, false)
	must(t, e)
	_, e = ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)

	application := &httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Academic: ac}
	router := application.Router()
	var seq atomic.Int64
	request := func(method, path, actor string, body any, tenant tenancy.Tenant) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			data, e := json.Marshal(body)
			must(t, e)
			r = bytes.NewReader(data)
		}
		req := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, r)
		role := "admin"
		if actor != "admin" && actor != "" {
			role = strings.ToLower(users[actor].Role)
		}
		req.Host = role + "." + tenant.Slug + ".localhost"
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:3210", seq.Add(1)%250+1)
		req.Header.Set("Content-Type", "application/json")

		if actor != "" {
			req.Header.Set("Authorization", "Bearer "+tokens[actor])
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	call := func(tb *testing.T, method, path, actor string, body any, status int, target any) *httptest.ResponseRecorder {
		tb.Helper()
		w := request(method, path, actor, body, a)
		if w.Code != status {
			tb.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, status, w.Body)
		}
		if target != nil {
			var env struct{ Data json.RawMessage }
			must(tb, json.Unmarshal(w.Body.Bytes(), &env))
			must(tb, json.Unmarshal(env.Data, target))
		}
		return w
	}

	for _, name := range []string{"student", "student2"} {
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users[name].ID, false, false)
		must(t, e)
	}
	var term academic.Term
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		return tx.Take(&term, "academic_year_id=? AND display_order=1", year.ID).Error
	}))
	term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
	must(t, e)
	_, e = ac.LinkSettings(ctx, a, ps["admin"], g03ptr(true))
	must(t, e)
	_, e = ac.CreateLinks(ctx, a, ps["admin"], academic.LinkInput{ParentID: users["parent"].ID, StudentIDs: []uuid.UUID{users["student"].ID, users["student2"].ID}, RelationshipType: "GUARDIAN"})
	must(t, e)
	must(t, ac.ChangeLink(ctx, a, ps["admin"], users["parent"].ID, users["student"].ID, "APPROVED", academic.LinkMetadata{}))
	studentPath := "/users/" + users["student"].ID.String() + "/student-overview"
	childPath := "/parent/children/" + users["student"].ID.String() + "/overview"
	get := func(tb *testing.T, path, actor string) map[string]any {
		tb.Helper()
		var v map[string]any
		call(tb, "GET", path, actor, nil, 200, &v)
		return v
	}
	seedScore := func(student uuid.UUID, title string, score float64, publish bool, purpose string) gradebook.Item {
		var item gradebook.Item
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := content.GateTx(tx, true); e != nil {
				return e
			}
			item = gradebook.Item{Record: gradebook.Record{ID: uuid.New()}, ClassID: cl.ID, SubjectID: sub.ID, AcademicYearID: year.ID, TermID: term.ID, SourceType: "MANUAL", SourceKey: "MANUAL:" + uuid.NewString(), Title: title, MaxScore: 10, AssessmentPurpose: purpose, Status: "PENDING_GRADEBOOK_CONFIGURATION", AttemptPolicy: "HIGHEST_FINALIZED", PolicyVersion: 1, CreatedByID: ps["admin"].User.ID, PublishedAt: time.Now(), CreatedAt: time.Now()}
			if e := tx.Create(&item).Error; e != nil {
				return e
			}
			_, e := gradebook.SetSourceTx(tx, gradebook.Change{Item: item, StudentID: student, Evaluation: "GRADED", Score: &score, ActorID: ps["admin"].User.ID, Publish: publish, At: time.Now(), GradedAt: g03ptr(time.Now()), Reason: "G12 fixture publication"})
			return e
		}))
		return item
	}
	t.Run("SC065_empty_is_null_not_zero", func(t *testing.T) {
		v := get(t, "/users/me/student-overview", "student")
		s := v["summary"].(map[string]any)
		if s["averagePercentage"] != nil || s["completedExamCount"] != float64(0) {
			t.Fatal(s)
		}
		if len(v["warnings"].([]any)) != 0 {
			t.Fatal(v)
		}
	})
	published := seedScore(users["student"].ID, "G12 regular", 4, true, "REGULAR")
	_ = seedScore(users["student"].ID, "G12 hidden draft", 10, false, "REGULAR")
	_ = seedScore(users["student"].ID, "G12 practice excluded", 10, true, "PRACTICE")
	t.Run("SC065_four_portals_published_regular_reconcile", func(t *testing.T) {
		for _, actor := range []string{"admin", "teacher", "student"} {
			path := studentPath
			if actor == "student" {
				path = "/users/me/student-overview"
			}
			v := get(t, path, actor)
			s := v["summary"].(map[string]any)
			if s["averagePercentage"] != float64(40) {
				t.Fatal(actor, s)
			}
		}
		v := get(t, childPath, "parent")
		report := v["studentReports"].([]any)[0].(map[string]any)
		if report["summary"].(map[string]any)["averagePercentage"] != float64(40) {
			t.Fatal(report)
		}
	})
	t.Run("SC065_draft_regrade_keeps_publication", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			_, e := gradebook.SetSourceTx(tx, gradebook.Change{Item: published, StudentID: users["student"].ID, Evaluation: "GRADED", Score: g03ptr(9.), ActorID: ps["admin"].User.ID, Publish: false, At: time.Now(), GradedAt: g03ptr(time.Now()), Reason: "G12 draft regrade"})
			return e
		}))
		v := get(t, "/users/me/student-overview", "student")
		if v["summary"].(map[string]any)["averagePercentage"] != float64(40) {
			t.Fatal(v)
		}
	})
	t.Run("SC065_teacher_and_parent_PII_minimal", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&identity.User{}).Where("id=?", users["student"].ID).Updates(map[string]any{"cccd": "private-identity", "email": "private@example.test", "specific_address": "private-address"}).Error
		}))
		for _, actor := range []string{"teacher", "parent"} {
			path := studentPath
			if actor == "parent" {
				path = childPath
			}
			v := get(t, path, actor)
			raw, _ := json.Marshal(v)
			for _, secret := range []string{"private-identity", "private@example.test", "private-address", "passwordHash"} {
				if strings.Contains(string(raw), secret) {
					t.Fatal(actor, secret)
				}
			}
		}
	})
	t.Run("SC065_pending_link_and_outsider_denied", func(t *testing.T) {
		call(t, "GET", "/parent/children/"+users["student2"].ID.String()+"/overview", "parent", nil, 403, nil)
		call(t, "GET", "/parent/children/"+users["outsider"].ID.String()+"/overview", "parent", nil, 403, nil)
		v := get(t, "/parent/overview", "parent")
		if len(v["children"].([]any)) != 1 {
			t.Fatal(v)
		}
	})
	t.Run("SC067_roles_UUID_and_tenant_boundaries", func(t *testing.T) {
		for _, actor := range []string{"parent", "student"} {
			call(t, "GET", "/dashboard/overview", actor, nil, 403, nil)
		}
		call(t, "GET", studentPath, "other", nil, 403, nil)
		call(t, "GET", studentPath, "student2", nil, 403, nil)
		call(t, "GET", studentPath, "parent", nil, 403, nil)
		call(t, "GET", "/users/me/student-overview", "teacher", nil, 403, nil)
		call(t, "GET", "/parent/children/not-a-uuid/overview", "parent", nil, 400, nil)
		call(t, "GET", studentPath, "", nil, 401, nil)
		if v := request("GET", studentPath, "admin", nil, b); v.Code != 401 {
			t.Fatal(v.Code, v.Body)
		}
	})
	t.Run("SC065_staff_dashboard_authoritative_scope", func(t *testing.T) {
		for _, actor := range []string{"admin", "teacher", "other"} {
			v := get(t, "/dashboard/overview", actor)
			metrics := v["metrics"].([]any)
			values := map[string]float64{}
			for _, m := range metrics {
				x := m.(map[string]any)
				values[x["key"].(string)] = x["value"].(float64)
			}
			if actor == "admin" && values["students"] != 3 {
				t.Fatal(values)
			}
			if actor == "teacher" && (values["classes"] != 1 || values["students"] != 2) {
				t.Fatal(values)
			}
			if actor == "other" && (values["classes"] != 0 || values["students"] != 0) {
				t.Fatal(values)
			}
		}
	})

	t.Run("SC065_parent_upcoming_frozen_recipient_personal_window_no_draft", func(t *testing.T) {
		var q struct{ ID uuid.UUID }
		call(t, "POST", "/question-bank", "teacher", map[string]any{"subjectId": sub.ID, "content": "G12 upcoming question", "type": "SINGLE_CHOICE", "difficulty": "EASY", "options": []map[string]any{{"id": "a", "label": "A", "text": "one"}, {"id": "b", "label": "B", "text": "two"}}, "correctOptionIds": []string{"a"}, "defaultPoints": 10}, 201, &q)
		exam, e := application.Exams.Save(ctx, a, ps["teacher"], uuid.Nil, exams.Input{Title: "G12 parent exam", SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, Questions: []exams.ItemInput{{QuestionID: q.ID, Points: 10}}, Settings: exams.Settings{StartsAt: time.Now().Add(time.Hour), EndsAt: time.Now().Add(2 * time.Hour), DurationMinutes: 30, AttemptsAllowed: 1, ExamVersionCount: 1, AnswerReleasePolicy: "AFTER_SUBMIT"}})
		must(t, e)
		id := uuid.MustParse(fmt.Sprint(exam["id"]))
		v := get(t, childPath, "parent")
		if len(v["upcomingExams"].([]any)) != 0 {
			t.Fatal("draft leaked", v)
		}
		_, e = application.Exams.Publish(ctx, a, ps["teacher"], id)
		must(t, e)
		v = get(t, childPath, "parent")
		if len(v["upcomingExams"].([]any)) != 1 {
			t.Fatal(v)
		}
		deadline := time.Now().Add(-time.Minute).UTC()
		start := deadline.Add(-time.Hour)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE exam_recipients SET learning_override=? WHERE exam_id=? AND student_id=?", fmt.Sprintf(`{"startsAt":%q,"endsAt":%q}`, start.Format(time.RFC3339Nano), deadline.Format(time.RFC3339Nano)), id, users["student"].ID).Error
		}))
		v = get(t, childPath, "parent")
		if len(v["upcomingExams"].([]any)) != 0 {
			t.Fatal("personal ended window leaked", v)
		}
	})
	t.Run("SC065_totals_not_limited_to_100_rows", func(t *testing.T) {
		for i := 0; i < 103; i++ {
			seedScore(users["student2"].ID, fmt.Sprintf("G12 large %d", i), 8, true, "REGULAR")
		}
		v := get(t, "/users/me/student-overview", "student2")
		sr := v["subjectResults"].([]any)[0].(map[string]any)
		if sr["examCount"] != float64(103) || sr["averagePercentage"] != float64(80) {
			t.Fatal(sr)
		}
	})
	t.Run("SC067_policy_validation_CAS_audit_and_effect", func(t *testing.T) {
		var policy reporting.Policy
		call(t, "GET", "/reporting/policy", "admin", nil, 200, &policy)
		for _, actor := range []string{"parent", "teacher", "student"} {
			call(t, "GET", "/reporting/policy", actor, nil, 403, nil)
			call(t, "PUT", "/reporting/policy", actor, policy, 403, nil)
		}
		bad := policy
		bad.LowScore = 9
		bad.AtRiskScore = 8
		call(t, "PUT", "/reporting/policy", "admin", bad, 400, nil)
		next := policy
		next.AtRiskScore = 3
		next.LowScore = 2
		next.AbsenceLimit = 1
		call(t, "PUT", "/reporting/policy", "admin", next, 200, nil)
		call(t, "PUT", "/reporting/policy", "admin", next, 409, nil)
		v := get(t, "/users/me/student-overview", "student")
		for _, row := range v["warnings"].([]any) {
			if row.(map[string]any)["type"] == "LOW_SCORE" {
				t.Fatal(v)
			}
		}
		var n int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&gradebook.Audit{}).Where("action='REPORT_POLICY_UPDATED'").Count(&n).Error
		}))
		if n != 1 {
			t.Fatal(n)
		}
	})
	att := application.Attendance
	var session attendance.Session
	t.Run("SC065_finalized_attendance_and_reopen_under_review", func(t *testing.T) {
		var e error
		session, e = att.Create(ctx, a, ps["teacher"], cl.ID, attendance.Create{SubjectID: sub.ID, TermID: term.ID, Date: time.Now().In(time.FixedZone("ICT", 7*3600)).Format("2006-01-02"), Status: "OPEN"})
		must(t, e)
		version := func() attendance.Version {
			return attendance.Version{ExpectedUpdatedAt: session.UpdatedAt, ExpectedReopenedCount: &session.ReopenedCount}
		}
		_, e = att.Change(ctx, a, ps["teacher"], session.ID, "records", attendance.Change{Version: version(), Records: []attendance.Mark{{StudentID: users["student"].ID, Status: "ABSENT", Note: "G12 finalized only"}, {StudentID: users["student2"].ID, Status: "PRESENT"}}})
		must(t, e)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Take(&session, "id=?", session.ID).Error }))
		v := get(t, childPath, "parent")
		if len(v["attendance"].([]any)) != 0 {
			t.Fatal(v)
		}
		_, e = att.Change(ctx, a, ps["teacher"], session.ID, "finalize", attendance.Change{Version: version()})
		must(t, e)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Take(&session, "id=?", session.ID).Error }))
		v = get(t, childPath, "parent")
		if len(v["attendance"].([]any)) != 1 {
			t.Fatal(v)
		}
		report := v["studentReports"].([]any)[0].(map[string]any)
		absence := 0
		for _, row := range report["warnings"].([]any) {
			if row.(map[string]any)["type"] == "ABSENCE" {
				absence++
			}
		}
		if absence != 1 {
			t.Fatal(report)
		}
		_, e = att.Change(ctx, a, ps["teacher"], session.ID, "reopen", attendance.Change{Version: version(), Reason: "G12 recheck roster"})
		must(t, e)
		v = get(t, childPath, "parent")
		if v["attendance"].([]any)[0].(map[string]any)["status"] != "UNDER_REVIEW" {
			t.Fatal(v)
		}
		report = v["studentReports"].([]any)[0].(map[string]any)
		for _, row := range report["warnings"].([]any) {
			if row.(map[string]any)["type"] == "ABSENCE" {
				t.Fatal(report)
			}
		}
	})
	note1, note2 := uuid.New(), uuid.New()
	t.Run("SC065_sibling_alerts_and_revocation_inbox_fencing", func(t *testing.T) {
		must(t, ac.ChangeLink(ctx, a, ps["admin"], users["parent"].ID, users["student2"].ID, "APPROVED", academic.LinkMetadata{}))
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			for i, id := range []uuid.UUID{note1, note2} {
				child := users["student"].ID
				if i == 1 {
					child = users["student2"].ID
				}
				if e := notifications.LearningTx(tx, id, users["parent"].ID, id, "G12 private child", fmt.Sprint(child), "/parent/dashboard/"+child.String()+"#learning-alerts"); e != nil {
					return e
				}
			}
			return nil
		}))
		v := get(t, childPath, "parent")
		if len(v["learningAlerts"].([]any)) != 1 {
			t.Fatal(v)
		}
		must(t, ac.ChangeLink(ctx, a, ps["admin"], users["parent"].ID, users["student"].ID, "REVOKED", academic.LinkMetadata{}))
		call(t, "GET", childPath, "parent", nil, 403, nil)
		call(t, "GET", "/attendance/children/"+users["student"].ID.String(), "parent", nil, 403, nil)
		var notes []notifications.Item
		call(t, "GET", "/notifications/me", "parent", nil, 200, &notes)
		for _, v := range notes {
			if v.ID == note1 {
				t.Fatal("revoked alert leaked")
			}
		}
		call(t, "PATCH", "/notifications/"+note1.String()+"/read", "parent", nil, 404, nil)
		call(t, "PATCH", "/notifications/"+note2.String()+"/read", "parent", nil, 200, nil)
	})
	t.Run("SC065_reactivate_and_reject_links", func(t *testing.T) {
		_, e := ac.CreateLinks(ctx, a, ps["admin"], academic.LinkInput{ParentID: users["parent"].ID, StudentIDs: []uuid.UUID{users["student"].ID}, RelationshipType: "MOTHER"})
		must(t, e)
		call(t, "GET", childPath, "parent", nil, 403, nil)
		must(t, ac.ChangeLink(ctx, a, ps["admin"], users["parent"].ID, users["student"].ID, "REJECTED", academic.LinkMetadata{}))
		call(t, "GET", childPath, "parent", nil, 403, nil)
		_, e = ac.CreateLinks(ctx, a, ps["admin"], academic.LinkInput{ParentID: users["parent"].ID, StudentIDs: []uuid.UUID{users["student"].ID}, RelationshipType: "MOTHER"})
		must(t, e)
		must(t, ac.ChangeLink(ctx, a, ps["admin"], users["parent"].ID, users["student"].ID, "APPROVED", academic.LinkMetadata{}))
		get(t, childPath, "parent")
	})

	t.Run("SC065_same_class_teacher_subject_boundary", func(t *testing.T) {
		otherSub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G12-OTHER"), Name: g03ptr("Other subject")}, false)
		must(t, e)
		_, e = ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &otherSub.ID, TeacherID: g03ptr(users["other"].ID)}, false)
		must(t, e)
		old := sub
		sub = otherSub
		seedScore(users["student"].ID, "Other teacher private subject", 9, true, "REGULAR")
		sub = old
		first := get(t, studentPath, "teacher")
		second := get(t, studentPath, "other")
		if len(first["subjectResults"].([]any)) != 1 || first["summary"].(map[string]any)["averagePercentage"] != float64(40) {
			t.Fatal(first)
		}
		if len(second["subjectResults"].([]any)) != 1 || second["summary"].(map[string]any)["averagePercentage"] != float64(90) {
			t.Fatal(second)
		}
	})

	t.Run("SC065_fractional_rounding_matches_gradebook_and_keeps_zero", func(t *testing.T) {
		_, e := ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["outsider"].ID, false, false)
		must(t, e)
		seedScore(users["outsider"].ID, "G12 zero is a score", 0, true, "REGULAR")
		seedScore(users["outsider"].ID, "G12 fractional score", 7.53, true, "REGULAR")
		v := get(t, "/users/me/student-overview", "outsider")
		if v["summary"].(map[string]any)["averagePercentage"] != float64(38) {
			t.Fatal(v)
		}
		report := get(t, "/gradebooks/students/"+users["outsider"].ID.String()+"/internal-results", "admin")
		matched := false
		for _, row := range report["rows"].([]any) {
			r := row.(map[string]any)
			if r["termId"] != term.ID.String() || r["subjectId"] != sub.ID.String() {
				continue
			}
			for _, group := range r["groups"].([]any) {
				g := group.(map[string]any)
				if g["purpose"] == "REGULAR" {
					matched = true
					if g["average"] != float64(3.8) || g["scoredCount"] != float64(2) {
						t.Fatal(g)
					}
				}
			}
		}
		if !matched {
			t.Fatal("missing gradebook source group")
		}
	})
	t.Run("SC065_current_assignment_removal_revokes_teacher_report", func(t *testing.T) {
		var arow academic.Assignment
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Take(&arow, "teacher_id=?", users["teacher"].ID).Error }))
		_, e := ac.SaveAssignment(ctx, a, ps["admin"], arow.ID, academic.AssignmentInput{IsActive: g03ptr(false)}, false)
		must(t, e)
		call(t, "GET", studentPath, "teacher", nil, 403, nil)
	})
	t.Run("SC065_tenant_suspend_blocks_aggregates", func(t *testing.T) {
		must(t, owner.Exec("UPDATE platform.tenants SET status='SUSPENDED' WHERE id=?", a.ID).Error)
		defer owner.Exec("UPDATE platform.tenants SET status='ACTIVE' WHERE id=?", a.ID)
		call(t, "GET", childPath, "parent", nil, 404, nil)
		call(t, "GET", "/dashboard/overview", "admin", nil, 404, nil)
	})
}

func TestG12ControlJobs(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g12.sh")
	}
	u, e := url.Parse(dsn)
	must(t, e)
	if u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("isolated fixtures only")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g12-jobs-"+uuid.NewString()[:8], "G12 Jobs")
	b := provision(t, owner, "g12-jobs-b-"+uuid.NewString()[:8], "G12 B")
	apiURL := *u
	apiURL.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(apiURL.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	ctlURL := *u
	ctlURL.User = url.UserPassword("estude_control", "local_control_password")
	ctl, e := database.Open(ctlURL.String())
	must(t, e)
	defer database.Close(ctl)
	cache, opt, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	inspector := asynq.NewInspector(opt)
	defer inspector.Close()
	client := asynq.NewClient(opt)
	defer client.Close()
	account := "g12." + uuid.NewString()[:8]
	must(t, owner.Transaction(func(tx *gorm.DB) error { return control.CreateOperator(tx, account, password) }))
	svc := &control.Service{DB: ctl, Secret: strings.Repeat("g12-control-secret-", 3), Issuer: "g12", Inspector: inspector}
	operatorLogin, e := svc.Login(ctx, account, password)
	must(t, e)
	token := operatorLogin.AccessToken
	op, e := svc.Authenticate(ctx, token)
	must(t, e)
	router := (&httpapi.Server{DB: ctl, Redis: cache, Config: config.Config{Environment: "development", PlatformHost: "platform.localhost"}, Control: svc}).Router()
	call := func(method, path, auth string, body any, host string) *httptest.ResponseRecorder {
		var raw bytes.Buffer
		if body != nil {
			must(t, json.NewEncoder(&raw).Encode(body))
		}
		req := httptest.NewRequest(method, "http://"+host+"/api/platform/v1"+path, &raw)
		req.Host = host
		req.Header.Set("Authorization", "Bearer "+auth)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	check := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("%d want %d %s", w.Code, status, w.Body)
		}
	}
	seed := func(tenant tenancy.Tenant) (uuid.UUID, time.Time) {
		id := uuid.New()
		dead := time.Now().UTC().Truncate(time.Microsecond)
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			if e := tx.Create(&jobs.Event{ID: id, EventType: "learning.review-reminder.v1", AggregateID: uuid.New(), Payload: json.RawMessage(`{"secret":"DO_NOT_EXPOSE_CHILD_OR_MAIL_PAYLOAD"}`), OccurredAt: dead, Consumer: "learning.v1", PayloadVersion: 1}).Error; e != nil {
				return e
			}
			return tx.Exec("UPDATE outbox_events SET dead_letter_at=?,last_error_code='DEAD_LETTER' WHERE id=?", dead, id).Error
		}))
		return id, dead
	}
	event, dead := seed(a)
	foreign, foreignDead := seed(b)
	path := "/tenants/" + a.ID.String() + "/jobs"
	input := control.ReplayJob{ExpectedDeadLetterAt: dead, Reason: "Đã kiểm tra nguyên nhân và nguồn dữ liệu"}
	t.Run("SC066_job_metadata_redaction_tenant_and_no_DDL", func(t *testing.T) {
		w := call("GET", path, token, nil, "platform.localhost")
		check(w, 200)
		if strings.Contains(w.Body.String(), "DO_NOT_EXPOSE") || strings.Contains(w.Body.String(), foreign.String()) {
			t.Fatal(w.Body)
		}
		check(call("GET", path+"?offset=-1", token, nil, "platform.localhost"), 400)
		check(call("GET", path+"?limit=101", token, nil, "platform.localhost"), 400)
		if e := ctl.Exec(`SELECT 1 FROM "` + a.SchemaName + `".users`).Error; e == nil {
			t.Fatal("control gained tenant schema read")
		}
		if e := ctl.Exec("CREATE SCHEMA forbidden_g12").Error; e == nil {
			t.Fatal("control gained DDL")
		}
	})
	t.Run("SC066_audience_origin_and_live_session", func(t *testing.T) {
		cfg := config.Config{JWTSecret: strings.Repeat("g12-school-", 4), JWTIssuer: "g12", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
		auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
		l, e := auth.Login(ctx, a, "admin", "admin", password, "g12", "127.0.0.1")
		must(t, e)
		check(call("GET", path, l.AccessToken, nil, "platform.localhost"), 401)
		check(call("GET", path, token, nil, "admin-"+a.Slug+".localhost"), 404)
		check(call("POST", path+"/"+event.String()+"/replay", token, control.ReplayJob{ExpectedDeadLetterAt: dead, Reason: "short"}, "platform.localhost"), 400)
	})
	t.Run("SC066_cross_tenant_job_and_CAS_denied", func(t *testing.T) {
		check(call("POST", path+"/"+foreign.String()+"/replay", token, control.ReplayJob{ExpectedDeadLetterAt: foreignDead, Reason: input.Reason}, "platform.localhost"), 409)
		bad := input
		bad.ExpectedDeadLetterAt = dead.Add(time.Second)
		check(call("POST", path+"/"+event.String()+"/replay", token, bad, "platform.localhost"), 409)
	})
	t.Run("SC066_suspend_blocks_replay_but_metadata_readable", func(t *testing.T) {
		must(t, owner.Exec("UPDATE platform.tenants SET status='SUSPENDED' WHERE id=?", a.ID).Error)
		defer owner.Exec("UPDATE platform.tenants SET status='ACTIVE' WHERE id=?", a.ID)
		check(call("GET", path, token, nil, "platform.localhost"), 200)
		check(call("POST", path+"/"+event.String()+"/replay", token, input, "platform.localhost"), 403)
	})
	t.Run("SC066_redis_failure_preserves_outbox_and_audit", func(t *testing.T) {
		svc.Inspector = g12FaultInspector{}
		e := svc.ReplayJob(ctx, op, a.ID, event, input)
		svc.Inspector = inspector
		if e == nil {
			t.Fatal("lost Redis error")
		}
		var n int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("job_operation_audits").Where("event_id=?", event).Count(&n).Error
		}))
		if n != 0 {
			t.Fatal(n)
		}
	})
	t.Run("SC066_pending_task_cannot_replay", func(t *testing.T) {
		_, e := client.EnqueueContext(ctx, asynq.NewTask(jobs.TaskType, []byte(`{}`)), asynq.TaskID(jobs.TaskID(a.ID, event)), asynq.Queue("events"))
		must(t, e)
		check(call("POST", path+"/"+event.String()+"/replay", token, input, "platform.localhost"), 409)
		must(t, inspector.DeleteTask("events", jobs.TaskID(a.ID, event)))
	})
	t.Run("SC066_parallel_replay_once_and_both_audits", func(t *testing.T) {
		var wg sync.WaitGroup
		results := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); results <- svc.ReplayJob(ctx, op, a.ID, event, input) }()
		}
		wg.Wait()
		close(results)
		success, failed := 0, 0
		for e := range results {
			if e == nil {
				success++
			} else {
				failed++
			}
		}
		if success != 1 || failed != 1 {
			t.Fatal(success, failed)
		}
		var n int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("job_operation_audits").Where("event_id=? AND action='REPLAY' AND operator=?", event, op.Operator.ID.String()).Count(&n).Error
		}))
		if n != 1 {
			t.Fatal("tenant audit", n)
		}
		must(t, ctl.Table("platform.operator_audits").Where("tenant_id=? AND action=?", a.ID, "JOB_REPLAY:"+event.String()).Count(&n).Error)
		if n != 1 {
			t.Fatal("operator audit", n)
		}
		check(call("POST", path+"/"+event.String()+"/replay", token, input, "platform.localhost"), 409)
	})
	t.Run("SC066_acknowledged_job_never_repeats_effects", func(t *testing.T) {
		id, when := seed(a)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO consumed_events(consumer,event_id) VALUES('learning.v1',?)", id).Error
		}))
		check(call("POST", path+"/"+id.String()+"/replay", token, control.ReplayJob{ExpectedDeadLetterAt: when, Reason: input.Reason}, "platform.localhost"), 409)
	})
	t.Run("SC066_logout_invalidates_job_operations", func(t *testing.T) {
		must(t, svc.Logout(ctx, op))
		check(call("GET", path, token, nil, "platform.localhost"), 401)
		if e := svc.ReplayJob(ctx, op, b.ID, foreign, control.ReplayJob{ExpectedDeadLetterAt: foreignDead, Reason: input.Reason}); e == nil {
			t.Fatal("revoked operator session accepted")
		}
	})
}

type g12FaultInspector struct{}

func (g12FaultInspector) GetTaskInfo(string, string) (*asynq.TaskInfo, error) {
	return nil, errors.New("synthetic Redis unavailable")
}
func (g12FaultInspector) DeleteTask(string, string) error {
	return errors.New("synthetic Redis unavailable")
}
func (g12FaultInspector) RunTask(string, string) error {
	return errors.New("synthetic Redis unavailable")
}
