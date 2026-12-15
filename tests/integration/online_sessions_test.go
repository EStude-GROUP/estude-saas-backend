package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/onlinesessions"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestOnlineSessions(t *testing.T) {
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
	tenant := provision(t, owner, "course-"+uuid.NewString()[:8], "Course school")
	other := provision(t, owner, "course-other-"+uuid.NewString()[:8], "Other school")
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
		for name, role := range map[string]string{"teacher1": "TEACHER", "teacher2": "TEACHER", "teacher3": "TEACHER", "student1": "STUDENT", "student2": "STUDENT", "student3": "STUDENT", "parent1": "PARENT"} {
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
	for _, name := range []string{"admin", "teacher1", "teacher2", "teacher3", "student1", "student2", "student3", "parent1"} {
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
	}
	ac := &academic.Service{Store: store}
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := now.AddDate(0, -1, 0)
	mid := now.AddDate(0, 4, 0)
	end := now.AddDate(0, 10, 0)
	date := func(d time.Time) string { return d.Format("2006-01-02") }
	year, e := ac.SaveYear(ctx, tenant, ps["admin"], uuid.Nil, academic.YearInput{Name: ptr("Course year"), StartsAt: ptr(date(start)), EndsAt: ptr(date(end)), Status: ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: date(start), EndsAt: date(mid)}, {StartsAt: date(mid.AddDate(0, 0, 1)), EndsAt: date(end)}}}, false)
	must(t, e)
	terms, e := ac.Terms(ctx, tenant, ps["admin"], &year.ID)
	must(t, e)
	term, e := ac.SaveTerm(ctx, tenant, ps["admin"], terms[0].ID, academic.TermInput{Status: ptr("ACTIVE")}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, tenant, ps["admin"], uuid.Nil, academic.SubjectInput{Code: ptr("MATH"), Name: ptr("Math"), VietnameseName: ptr("Toán")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, tenant, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: ptr("12A1"), Name: ptr("Lớp 12A1")}, false)
	must(t, e)
	for _, name := range []string{"student1", "student2"} {
		_, e = ac.ClassMember(ctx, tenant, ps["admin"], cl.ID, users[name].ID, false, false)
		must(t, e)
	}

	clock := now
	service := &onlinesessions.Service{Store: store, Now: func() time.Time { return clock }}
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: auth, Academic: ac, OnlineSessions: service}).Router()
	request := func(method, path, actor string, body any, want int, out any) {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, bytes.NewReader(data))
		r.Host = strings.ToLower(ps[actor].User.Role) + "-" + tenant.Slug + ".localhost"
		r.RemoteAddr = "192.0.2.20:3000"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+tokens[actor])
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		if out != nil {
			var env struct{ Data json.RawMessage }
			must(t, json.Unmarshal(w.Body.Bytes(), &env))
			must(t, json.Unmarshal(env.Data, out))
		}
	}
	course, e := ac.CreateCourse(ctx, tenant, ps["admin"], academic.CourseInput{TermID: term.ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, SectionKey: "ONLINE", EnrollmentMode: "MANUAL"})
	must(t, e)
	path := "/course-offerings/" + course.ID.String()
	request("POST", path+"/teachers", "admin", map[string]any{"teacherId": users["teacher1"].ID, "role": "PRIMARY_TEACHER"}, 200, nil)
	request("POST", path+"/teachers", "admin", map[string]any{"teacherId": users["teacher2"].ID, "role": "CO_TEACHER"}, 400, nil)
	for _, name := range []string{"student1", "student2"} {
		request("POST", path+"/students", "admin", map[string]any{"studentId": users[name].ID}, 200, nil)
	}
	request("POST", path+"/open", "admin", nil, 200, nil)
	// Legacy memberships remain authorized until an administrator resolves them.
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return tx.Create(&academic.CourseTeacher{Record: academic.Record{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, CourseOfferingID: course.ID, TeacherID: users["teacher2"].ID, Role: "CO_TEACHER", EffectiveFrom: now, AssignedByID: ps["admin"].User.ID}).Error
	}))
	in := onlinesessions.Input{RequestKey: uuid.New(), Title: "Ôn tập bổ trợ", Platform: "MEET", MeetingURL: "https://meet.google.com/abc-defg-hij", StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), Audience: "SELECTED", Status: "SCHEDULED", StudentIDs: []uuid.UUID{users["student1"].ID}}
	var meeting onlinesessions.View
	createPath := "/teacher" + path + "/online-sessions"
	request("POST", createPath, "teacher1", in, 201, &meeting)
	if meeting.ID == uuid.Nil || !meeting.CanEdit {
		t.Fatal(meeting)
	}
	request("POST", createPath, "teacher3", in, 404, nil)
	var again onlinesessions.View
	request("POST", createPath, "teacher1", in, 201, &again)
	if again.ID != meeting.ID {
		t.Fatal("retry duplicated session")
	}
	bad := in
	bad.Title = "Different"
	request("POST", createPath, "teacher1", bad, 409, nil)
	detail := "/online-sessions/" + meeting.ID.String()
	request("GET", "/student"+detail, "student2", nil, 404, nil)
	request("GET", "/student"+detail, "student3", nil, 404, nil)
	request("GET", "/student"+detail, "parent1", nil, 403, nil)
	var student onlinesessions.View
	request("GET", "/student"+detail, "student1", nil, 200, &student)
	if student.MeetingURL != "" || len(student.StudentIDs) > 0 {
		t.Fatal("student leaked meeting URL or roster")
	}
	request("POST", "/student"+detail+"/join", "student1", nil, 409, nil)
	clock = meeting.StartsAt.Add(-15 * time.Minute)
	request("POST", "/student"+detail+"/join", "student1", nil, 200, nil)
	request("POST", "/teacher"+detail+"/join", "teacher1", nil, 200, nil)
	request("POST", "/student"+detail+"/join", "student2", nil, 404, nil)
	// Other assigned teachers can read but only the organizer edits.
	in.Revision = meeting.Revision
	in.Title = "Ôn tập mới"
	request("PATCH", "/teacher"+detail, "teacher2", in, 403, nil)
	request("PATCH", "/teacher"+detail, "teacher1", in, 200, &meeting)
	request("PATCH", "/teacher"+detail, "teacher1", in, 409, nil)
	request("DELETE", "/teacher"+detail, "teacher1", map[string]any{"revision": meeting.Revision}, 409, nil)
	request("GET", detail+"/history", "admin", nil, 200, nil)
	// No raw meeting links are put in notifications/audit/calendar.
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var n int64
		for _, table := range []string{"notifications", "online_session_audits", "outbox_events"} {
			if e := tx.Table(table).Where("to_jsonb("+table+")::text LIKE ?", "%meet.google.com%").Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				return fmt.Errorf("meeting URL leaked into %s", table)
			}
		}
		return nil
	}))
	// Drafts and invalid student/platform inputs stay private.
	draft := in
	draft.RequestKey = uuid.New()
	draft.Status = "DRAFT"
	draft.MeetingURL = ""
	var d onlinesessions.View
	request("POST", createPath, "teacher1", draft, 201, &d)
	request("GET", "/student/online-sessions/"+d.ID.String(), "student1", nil, 404, nil)
	bad = in
	bad.RequestKey = uuid.New()
	bad.MeetingURL = "https://meet.google.com.evil.test/abc"
	request("POST", createPath, "teacher1", bad, 400, nil)
	bad = in
	bad.RequestKey = uuid.New()
	bad.StudentIDs = []uuid.UUID{users["student3"].ID}
	request("POST", createPath, "teacher1", bad, 400, nil)
	// Same-tenant outsider and another tenant never get source data.
	_, err := service.Detail(ctx, other, ps["teacher1"], meeting.ID)
	if err == nil {
		t.Fatal("cross tenant source readable")
	}
	// Calendar inclusion and live recipient checks use the same source scope.
	var calendar struct{ Events []academic.CalendarEvent }
	request("GET", "/student/calendar?from="+now.Format("2006-01-02")+"&to="+now.AddDate(0, 0, 2).Format("2006-01-02"), "student1", nil, 200, &calendar)
	if len(calendar.Events) != 1 || calendar.Events[0].Type != "ONLINE_SESSION" || calendar.Events[0].SchoolClass["code"] != "12A1" {
		t.Fatal("calendar missing meeting", calendar)
	}
	request("GET", "/student/calendar?from="+now.Format("2006-01-02")+"&to="+now.AddDate(0, 0, 2).Format("2006-01-02"), "student2", nil, 200, &calendar)
	if len(calendar.Events) != 0 {
		t.Fatal("private meeting leaked to calendar")
	}
	t.Run("teacher_all_sessions_is_scoped_and_includes_drafts", func(t *testing.T) {
		for _, actor := range []string{"teacher1", "teacher2"} {
			var all []onlinesessions.View
			request("GET", "/teacher/online-sessions", actor, nil, 200, &all)
			if len(all) != 2 {
				t.Fatalf("assigned teacher should see scheduled and draft, got %d", len(all))
			}
			for _, row := range all {
				if row.CourseOfferingID != course.ID {
					t.Fatal("another course leaked")
				}
			}
		}
		var all []onlinesessions.View
		request("GET", "/teacher/online-sessions", "teacher3", nil, 200, &all)
		if len(all) != 0 {
			t.Fatal("unassigned teacher saw sessions")
		}
		request("GET", "/student/online-sessions", "student1", nil, 403, nil)
	})

	t.Run("teacher_calendar_uses_live_course_scope_and_hides_drafts", func(t *testing.T) {
		url := "/teacher/calendar?from=" + now.Format("2006-01-02") + "&to=" + now.AddDate(0, 0, 2).Format("2006-01-02")
		for _, actor := range []string{"teacher1", "teacher2"} {
			request("GET", url, actor, nil, 200, &calendar)
			if len(calendar.Events) != 1 || calendar.Events[0].SourceID != meeting.ID || calendar.Events[0].SourceURL != "/teacher/online-sessions/"+meeting.ID.String() {
				t.Fatal("assigned teacher is missing the published meeting", calendar)
			}
			body, err := json.Marshal(calendar)
			must(t, err)
			if bytes.Contains(body, []byte("meet.google.com")) {
				t.Fatal("calendar disclosed the raw meeting link")
			}
		}
		request("GET", url, "teacher3", nil, 200, &calendar)
		if len(calendar.Events) != 0 {
			t.Fatal("teacher calendar disclosed another teacher's course")
		}
		for _, actor := range []string{"student1", "parent1", "admin"} {
			request("GET", url, actor, nil, 403, nil)
		}
		request("GET", "/teacher/calendar?from=2026-02-30&to=2026-03-01", "teacher1", nil, 400, nil)
	})
	// PostgreSQL policies deny a non-recipient even if a query omits service filtering.
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		if _, e := identity.AuthorizeTx(tx, ps["student2"], "online_sessions.read"); e != nil {
			return e
		}
		var n int64
		if e := tx.Model(&onlinesessions.Session{}).Where("id=?", meeting.ID).Count(&n).Error; e != nil {
			return e
		}
		if n != 0 {
			return fmt.Errorf("RLS leaked selected session")
		}
		return nil
	}))
	_, e = service.Detail(tenancy.WithCourse(ctx, uuid.New()), tenant, ps["student1"], meeting.ID)
	if !errors.Is(e, gorm.ErrRecordNotFound) {
		t.Fatal("workspace selector bypass", e)
	}
	// Withdrawn students lose join permission immediately, then regain it after re-enrollment.
	request("DELETE", path+"/students/"+users["student1"].ID.String(), "admin", nil, 200, nil)
	request("POST", "/student"+detail+"/join", "student1", nil, 404, nil)
	request("POST", path+"/students", "admin", map[string]any{"studentId": users["student1"].ID}, 200, nil)
	var events []jobs.Event
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		return tx.Where("event_type=? AND aggregate_id=?", onlinesessions.Reminder, meeting.ID).Order("occurred_at,id").Find(&events).Error
	}))
	consumer := jobs.Consumer{Store: store, Handlers: map[string]jobs.Handler{onlinesessions.Reminder: service.HandleReminder}}
	for _, event := range events {
		ref, _ := json.Marshal(jobs.Reference{TenantID: tenant.ID, EventID: event.ID, Version: 1, OperationID: event.OperationID})
		for i := 0; i < 2; i++ {
			must(t, consumer.ProcessTask(ctx, asynq.NewTask(jobs.TaskType, ref)))
		}
	}
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var n int64
		if e := tx.Table("notifications").Where("source_id=? AND title='Sắp đến giờ học online'", meeting.ID).Count(&n).Error; e != nil {
			return e
		}
		if n != 1 {
			return fmt.Errorf("stale/repeated reminder sent %d messages", n)
		}
		return nil
	}))
	request("POST", "/teacher"+detail+"/cancel", "teacher1", map[string]any{"revision": meeting.Revision, "reason": "Đổi kế hoạch dạy"}, 200, nil)
	request("POST", "/student"+detail+"/join", "student1", nil, 409, nil)
	request("GET", "/student"+detail, "student1", nil, 200, &student)
	if student.State != "CANCELLED" {
		t.Fatal(student.State)
	}
	request("DELETE", "/teacher/online-sessions/"+d.ID.String(), "teacher1", map[string]any{"revision": d.Revision}, 200, nil)
	request("GET", "/teacher/online-sessions/"+d.ID.String(), "teacher1", nil, 404, nil)
	var list []onlinesessions.View
	request("GET", "/online-sessions", "admin", nil, 200, &list)
	if len(list) != 1 {
		t.Fatal("unexpected management list", len(list))
	}
	// Whole-course invitations include current members; admin can replace the host.
	all := in
	all.RequestKey = uuid.New()
	all.Audience = "ALL"
	all.StudentIDs = nil
	all.StartsAt = clock.Add(time.Hour)
	all.EndsAt = clock.Add(2 * time.Hour)
	var whole onlinesessions.View
	request("POST", createPath, "teacher1", all, 201, &whole)
	request("GET", "/student/online-sessions/"+whole.ID.String(), "student2", nil, 200, nil)
	all.Revision = whole.Revision
	all.OrganizerID = users["teacher2"].ID
	request("PATCH", "/online-sessions/"+whole.ID.String(), "admin", all, 200, &whole)
	if whole.OrganizerID != users["teacher2"].ID {
		t.Fatal("host override failed")
	}
	clock = whole.EndsAt
	request("POST", "/student/online-sessions/"+whole.ID.String()+"/join", "student2", nil, 409, nil)
	request("POST", "/online-sessions/"+whole.ID.String()+"/cancel", "admin", map[string]any{"revision": whole.Revision, "reason": "too late"}, 409, nil)

	clock = now
	// Locked users and teachers whose assignment ended lose permissions live.
	all.RequestKey = uuid.New()
	all.StartsAt = clock.Add(5 * time.Minute)
	all.EndsAt = clock.Add(time.Hour)
	all.OrganizerID = users["teacher2"].ID
	var guarded onlinesessions.View
	request("POST", path+"/online-sessions", "admin", all, 201, &guarded)
	request("POST", "/student/online-sessions/"+guarded.ID.String()+"/join", "student2", nil, 200, nil)
	request("PATCH", "/users/"+users["student2"].ID.String()+"/status", "admin", map[string]any{"status": "LOCKED"}, 200, nil)
	request("POST", "/student/online-sessions/"+guarded.ID.String()+"/join", "student2", nil, 401, nil)
	request("PATCH", "/users/"+users["student2"].ID.String()+"/status", "admin", map[string]any{"status": "ACTIVE"}, 200, nil)
	request("DELETE", path+"/teachers/"+users["teacher2"].ID.String(), "admin", nil, 200, nil)
	request("GET", "/teacher/online-sessions/"+guarded.ID.String(), "teacher2", nil, 404, nil)
	request("POST", "/student/online-sessions/"+guarded.ID.String()+"/join", "student1", nil, 409, nil)
	all.OrganizerID = users["teacher1"].ID
	all.Revision = guarded.Revision
	request("PATCH", "/online-sessions/"+guarded.ID.String(), "admin", all, 200, &guarded)
	request("POST", "/student/online-sessions/"+guarded.ID.String()+"/join", "student1", nil, 200, nil)
	// A scope lock prevents stale edits from adding students outside the course.
	request("POST", "/online-sessions/"+guarded.ID.String()+"/cancel", "admin", map[string]any{"revision": guarded.Revision, "reason": "Kiểm tra hủy trước giờ học"}, 200, nil)
	must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
		var event jobs.Event
		if e := tx.Where("event_type=? AND aggregate_id=?", onlinesessions.Reminder, guarded.ID).Order("occurred_at DESC,id").Take(&event).Error; e != nil {
			return e
		}
		if e := service.HandleReminder(ctx, tx, event); e != nil {
			return e
		}
		var n int64
		if e := tx.Table("notifications").Where("source_id=? AND title='Sắp đến giờ học online'", guarded.ID).Count(&n).Error; e != nil {
			return e
		}
		if n != 0 {
			return fmt.Errorf("cancelled session reminded")
		}
		return nil
	}))
	// Revision checks serialize concurrent edits with no duplicate audit rows.
	concurrent := in
	concurrent.RequestKey = uuid.New()
	concurrent.Status = "DRAFT"
	var draftConcurrent onlinesessions.View
	request("POST", createPath, "teacher1", concurrent, 201, &draftConcurrent)
	concurrent.Revision = draftConcurrent.Revision
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := service.Save(ctx, tenant, ps["teacher1"], uuid.Nil, draftConcurrent.ID, concurrent)
			results <- err
		}()
	}
	success, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			success++
		} else {
			var business *academic.Error
			if errors.As(err, &business) && business.Status == 409 {
				conflicts++
			} else {
				t.Fatal(err)
			}
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatal("concurrent edits did not serialize", success, conflicts)
	}
	// The runtime cannot erase audit or join evidence.
	for _, table := range []string{"online_session_audits", "online_session_join_events"} {
		err := store.Within(ctx, tenant, func(tx *gorm.DB) error { return tx.Exec("DELETE FROM " + table).Error })
		if err == nil {
			t.Fatal("mutable evidence", table)
		}
	}

	t.Run("zoom_passcode_is_saved_but_only_released_to_students_on_authorized_join", func(t *testing.T) {
		initialClock := clock
		defer func() { clock = initialClock }()
		login, e := auth.Login(ctx, tenant, "student", "student2", password, "passcode-test", "127.0.0.1")
		must(t, e)
		tokens["student2"] = login.AccessToken
		secret := "007Class#A"
		zoom := in
		zoom.RequestKey = uuid.New()
		zoom.Revision = 0
		zoom.Title = "Buổi Zoom có mật khẩu"
		zoom.Platform = "ZOOM"
		zoom.MeetingURL = "https://school.zoom.us/j/123456789?pwd=provider-encrypted-token"
		zoom.MeetingPasscode = &secret
		zoom.StartsAt = clock.Add(time.Hour)
		zoom.EndsAt = clock.Add(2 * time.Hour)
		var row onlinesessions.View
		request("POST", createPath, "teacher1", zoom, 201, &row)
		if row.MeetingPasscode != secret {
			t.Fatal("passcode not saved", row.ID)
		}
		var replay onlinesessions.View
		request("POST", createPath, "teacher1", zoom, 201, &replay)
		if replay.ID != row.ID {
			t.Fatal("passcode create retry duplicated meeting")
		}
		invalid := zoom
		invalid.RequestKey = uuid.New()
		invalid.MeetingPasscode = ptr(strings.Repeat("a", 129))
		request("POST", createPath, "teacher1", invalid, 400, nil)
		invalid.MeetingPasscode = ptr("bad\npass")
		request("POST", createPath, "teacher1", invalid, 400, nil)
		detail := "/online-sessions/" + row.ID.String()
		request("GET", "/teacher"+detail, "teacher3", nil, 404, nil)
		request("GET", "/student"+detail, "student2", nil, 404, nil)
		var student onlinesessions.View
		request("GET", "/student"+detail, "student1", nil, 200, &student)
		if student.MeetingPasscode != "" || student.MeetingURL != "" {
			t.Fatal("room access leaked in student detail")
		}
		var rows []onlinesessions.View
		request("GET", "/student/course-offerings/"+course.ID.String()+"/online-sessions", "student1", nil, 200, &rows)
		for _, v := range rows {
			if v.MeetingPasscode != "" || v.MeetingURL != "" {
				t.Fatal("room access leaked in student list")
			}
		}
		request("POST", "/student"+detail+"/join", "student1", nil, 409, nil)
		clock = row.StartsAt.Add(-15 * time.Minute)
		var joined struct {
			URL             string `json:"url"`
			MeetingPasscode string `json:"meetingPasscode"`
		}
		request("POST", "/student"+detail+"/join", "student1", nil, 200, &joined)
		if joined.URL != zoom.MeetingURL || joined.MeetingPasscode != secret {
			t.Fatal("join lost embedded link or passcode")
		}
		request("POST", "/student"+detail+"/join", "student2", nil, 404, nil)
		// Older clients omit the new field on PATCH: preserve the saved code.
		zoom.Revision = row.Revision
		zoom.MeetingPasscode = nil
		request("PATCH", "/teacher"+detail, "teacher1", zoom, 200, &row)
		if row.MeetingPasscode != secret {
			t.Fatal("old client erased passcode")
		}
		zoom.Revision = row.Revision
		zoom.MeetingPasscode = ptr("")
		row = onlinesessions.View{}
		request("PATCH", "/teacher"+detail, "teacher1", zoom, 200, &row)
		if row.MeetingPasscode != "" {
			t.Fatal("explicit clearing did not remove passcode")
		}
		zoom.Revision = row.Revision
		zoom.MeetingPasscode = &secret
		request("PATCH", "/teacher"+detail, "teacher1", zoom, 200, &row)
		zoom.Revision = row.Revision
		zoom.Platform = "MEET"
		zoom.MeetingURL = "https://meet.google.com/abc-defg-hij"
		row = onlinesessions.View{}
		request("PATCH", "/teacher"+detail, "teacher1", zoom, 200, &row)
		if row.MeetingPasscode != "" {
			t.Fatal("Zoom passcode carried into Meet")
		}
		must(t, store.Within(ctx, tenant, func(tx *gorm.DB) error {
			for _, table := range []string{"notifications", "online_session_audits", "outbox_events"} {
				var n int64
				if e := tx.Table(table).Where("to_jsonb("+table+")::text LIKE ?", "%"+secret+"%").Count(&n).Error; e != nil {
					return e
				}
				if n != 0 {
					return fmt.Errorf("passcode leaked into %s", table)
				}
			}
			return nil
		}))
		request("POST", "/teacher"+detail+"/cancel", "teacher1", map[string]any{"revision": row.Revision, "reason": "Kết thúc kiểm tra phòng"}, 200, nil)
		request("POST", "/student"+detail+"/join", "student1", nil, 409, nil)
	})
	if os.Getenv("ESTUDE_ONLINE_BROWSER") == "1" {
		clock = time.Now().UTC()
		server := httptest.NewServer(router)
		defer server.Close()
		command := exec.CommandContext(ctx, "node", "../../scripts/online-sessions/browser.cjs")
		command.Env = append(os.Environ(), "ESTUDE_BROWSER_API="+server.URL, "ESTUDE_BROWSER_SLUG="+tenant.Slug, "ESTUDE_BROWSER_COURSE="+course.ID.String(), "ESTUDE_BROWSER_CLASS="+cl.ID.String())
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("online browser: %v\n%s", err, output)
		}
		t.Log(string(output))
	}

}
