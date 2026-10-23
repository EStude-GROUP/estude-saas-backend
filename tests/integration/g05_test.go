package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/assignments"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestG05Assignments(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g05.sh")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated content test")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g05-a-"+uuid.NewString()[:8], "G05 A")
	b := provision(t, owner, "g05-b-"+uuid.NewString()[:8], "G05 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g05-jwt-", 5), JWTIssuer: "g05", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT", "outsider": "STUDENT", "late": "STUDENT", "missing": "STUDENT", "excused": "STUDENT", "parent": "PARENT"} {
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
	for _, name := range []string{"admin", "teacher", "other", "student", "outsider", "late", "missing", "excused", "parent"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "g05", "127.0.0.1")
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
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G05 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G05-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G05-10A1"), Name: g03ptr("Lớp G05")}, false)
	must(t, e)
	_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
	must(t, e)
	assignment, e := ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	contentSvc := &content.Service{Store: store, Storage: files}
	var clock atomic.Int64
	clock.Store(time.Now().UTC().UnixMicro())
	svc := &assignments.Service{Store: store, Storage: files, Now: func() time.Time { return time.UnixMicro(clock.Load()).UTC() }}
	router := (&httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Academic: ac, Storage: files, Content: contentSvc, Assignments: svc}).Router()
	var seq atomic.Int64
	request := func(method, path, actor string, body any, tenant tenancy.Tenant) *httptest.ResponseRecorder {
		var reader io.Reader
		if body != nil {
			data, e := json.Marshal(body)
			must(t, e)
			reader = bytes.NewReader(data)
		}
		r := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, reader)
		role := "admin"
		if actor != "admin" && actor != "" {
			role = strings.ToLower(users[actor].Role)
		}
		r.Host = role + "." + tenant.Slug + ".localhost"
		r.RemoteAddr = fmt.Sprintf("192.0.2.%d:3210", seq.Add(1)%250+1)
		r.Header.Set("Content-Type", "application/json")
		if actor != "" {
			r.Header.Set("Authorization", "Bearer "+tokens[actor])
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	call := func(tb *testing.T, method, path, actor string, body any, status int, target any) *httptest.ResponseRecorder {
		tb.Helper()
		w := request(method, path, actor, body, a)
		if w.Code != status {
			tb.Fatalf("%s %s: status %d want %d: %s", method, path, w.Code, status, w.Body)
		}
		if target != nil {
			var env struct{ Data json.RawMessage }
			must(tb, json.Unmarshal(w.Body.Bytes(), &env))
			must(tb, json.Unmarshal(env.Data, target))
		}
		return w
	}
	var term academic.Term
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		return tx.Where("academic_year_id=? AND display_order=1", year.ID).Take(&term).Error
	}))
	term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
	must(t, e)
	for _, name := range []string{"late", "missing", "excused"} {
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users[name].ID, false, false)
		must(t, e)
	}
	clock.Store(time.Now().UTC().UnixMicro())
	var top content.Topic
	var lesson content.Lesson
	call(t, "POST", "/teacher/assigned-classes/"+cl.ID.String()+"/topics", "teacher", map[string]any{"subjectId": sub.ID, "name": "Bài tập G05"}, 201, &top)
	call(t, "POST", "/teacher/class-topics/"+top.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài học G05"}, 201, &lesson)
	for _, path := range []string{"class-topics/" + top.ID.String(), "lessons/" + lesson.ID.String()} {
		call(t, "PATCH", "/teacher/"+path+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
	}
	root := "/teacher/assignments/"
	studentRoot := "/student/assignments/"
	var work assignments.Assignment
	var attempt assignments.Attempt
	var file assignments.File
	create := func(tb *testing.T, title, typ string, resubmit bool, max int) assignments.Assignment {
		tb.Helper()
		var v assignments.Assignment
		call(tb, "POST", "/teacher/lessons/"+lesson.ID.String()+"/assignments", "teacher", map[string]any{"title": title, "termId": term.ID, "submissionType": typ, "allowResubmit": resubmit, "maxAttempts": max, "instructions": "Yêu cầu ban đầu"}, 201, &v)
		return v
	}
	publish := func(tb *testing.T, v assignments.Assignment) assignments.Assignment {
		tb.Helper()
		call(tb, "PATCH", root+v.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED", "revision": v.Revision}, 200, &v)
		return v
	}
	grade := func(tb *testing.T, at assignments.Attempt, score float64, feedback string, pub bool) assignments.Attempt {
		tb.Helper()
		call(tb, "PATCH", "/teacher/assignment-submissions/"+at.ID.String()+"/grade", "teacher", map[string]any{"score": score, "feedback": feedback, "revision": at.Revision, "reason": "Đối chiếu bài làm"}, 200, &at)
		if pub {
			call(tb, "POST", "/teacher/assignment-submissions/"+at.ID.String()+"/return", "teacher", map[string]any{"revision": at.Revision}, 200, &at)
		}
		return at
	}
	t.Run("draft_crud_permissions_frozen_audience_and_pending_grade_core", func(t *testing.T) {
		work = create(t, "Bài tập chính", "TEXT_AND_FILE", true, 5)
		call(t, "GET", "/teacher/lessons/"+lesson.ID.String()+"/assignments", "teacher", nil, 200, nil)
		call(t, "GET", root+work.ID.String(), "other", nil, 404, nil)
		call(t, "GET", root+work.ID.String(), "parent", nil, 403, nil)
		call(t, "GET", studentRoot+work.ID.String(), "student", nil, 404, nil)
		call(t, "PATCH", root+work.ID.String(), "teacher", map[string]any{"revision": work.Revision, "description": "Mô tả G05"}, 200, &work)
		work = publish(t, work)
		var detail assignments.TeacherDetail
		call(t, "GET", root+work.ID.String(), "teacher", nil, 200, &detail)
		if len(detail.Recipients) != 4 {
			t.Fatal("audience not frozen", len(detail.Recipients))
		}
		call(t, "GET", root+work.ID.String()+"/preview", "teacher", nil, 200, nil)
		call(t, "GET", root+work.ID.String()+"?filter=invalid", "teacher", nil, 400, nil)
		call(t, "PATCH", root+work.ID.String(), "teacher", map[string]any{"revision": work.Revision, "maxScore": 20}, 409, nil)
		call(t, "PATCH", root+work.ID.String(), "teacher", map[string]any{"revision": work.Revision, "createdBy": users["other"].ID}, 400, nil)
		var item gradebook.Item
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("source_id=?", work.ID).Take(&item).Error }))
		if item.GradebookID != nil || item.Status != "PENDING_GRADEBOOK_CONFIGURATION" {
			t.Fatal("invented gradebook mapping", item)
		}
		var n int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Table("gradebooks").Count(&n).Error }))
		if n != 0 {
			t.Fatal("auto created gradebook")
		}
		call(t, "DELETE", root+work.ID.String(), "teacher", nil, 409, nil)
	})
	t.Run("upcoming_preview_and_parent_visibility_no_history_content_bypass", func(t *testing.T) {
		future := create(t, "Bài tương lai", "TEXT", false, 1)
		at := time.UnixMicro(clock.Load()).Add(time.Hour)
		call(t, "PATCH", root+future.ID.String(), "teacher", map[string]any{"revision": future.Revision, "availableFrom": at}, 200, &future)
		future = publish(t, future)
		var view map[string]any
		call(t, "GET", studentRoot+future.ID.String(), "student", nil, 200, &view)
		assignment := view["assignment"].(map[string]any)
		if assignment["instructions"] != "" || view["canSubmit"] != false {
			t.Fatal("future contents leaked", view)
		}
		call(t, "PATCH", "/teacher/lessons/"+lesson.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "DRAFT"}, 200, nil)
		call(t, "GET", studentRoot+work.ID.String(), "student", nil, 404, nil)
		call(t, "GET", studentRoot+work.ID.String()+"/history", "student", nil, 200, &view)
		if view["assignment"].(map[string]any)["instructions"] != "" {
			t.Fatal("history exposed unseen text")
		}
		call(t, "PATCH", "/teacher/lessons/"+lesson.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
	})
	t.Run("concurrent_idempotent_submit_hash_conflict_and_attempt_limit", func(t *testing.T) {
		in := assignments.SubmitInput{IdempotencyKey: "same_submission_0001", TextContent: "Bài làm số một"}
		var wg sync.WaitGroup
		results := make(chan assignments.Attempt, 2)
		errs := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				at, e := svc.Submit(ctx, a, ps["student"], work.ID, in)
				results <- at
				errs <- e
			}()
		}
		wg.Wait()
		close(results)
		close(errs)
		for e := range errs {
			must(t, e)
		}
		for at := range results {
			if attempt.ID != uuid.Nil && at.ID != attempt.ID {
				t.Fatal("duplicate attempt")
			}
			attempt = at
		}
		if attempt.AttemptNumber != 1 {
			t.Fatal(attempt)
		}
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "student", in, 201, nil)
		in.TextContent = "Nội dung khác"
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "student", in, 409, nil)
		single := publish(t, create(t, "Chỉ nộp một lần", "TEXT", false, 1))
		in.IdempotencyKey = "different_submission_1"
		call(t, "POST", studentRoot+single.ID.String()+"/submissions", "student", in, 201, nil)
		in.IdempotencyKey = "different_submission_2"
		call(t, "POST", studentRoot+single.ID.String()+"/submissions", "student", in, 409, nil)
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "student", map[string]any{"idempotencyKey": "new_submission_0002", "textContent": "x", "submittedAt": time.Now()}, 400, nil)
	})
	t.Run("draft_grade_zero_return_regrade_privacy_and_highest_returned", func(t *testing.T) {
		call(t, "GET", "/teacher/assignment-submissions/"+attempt.ID.String(), "teacher", nil, 200, nil)
		call(t, "POST", "/teacher/assignment-submissions/"+attempt.ID.String()+"/return", "teacher", map[string]any{"revision": attempt.Revision}, 409, nil)
		attempt = grade(t, attempt, 0, "Điểm không hợp lệ vẫn là điểm thật", false)
		var detail struct {
			Attempts []assignments.Attempt `json:"attempts"`
		}
		call(t, "GET", studentRoot+work.ID.String(), "student", nil, 200, &detail)
		if detail.Attempts[0].Score != nil || detail.Attempts[0].Feedback != "" {
			t.Fatal("draft grade leak")
		}
		call(t, "POST", "/teacher/assignment-submissions/"+attempt.ID.String()+"/return", "teacher", map[string]any{"revision": attempt.Revision}, 200, &attempt)
		if attempt.ReturnedScore == nil || *attempt.ReturnedScore != 0 {
			t.Fatal("zero lost")
		}
		attempt = grade(t, attempt, 8.375, "Điểm sửa chưa trả", false)
		call(t, "GET", studentRoot+work.ID.String(), "student", nil, 200, &detail)
		if detail.Attempts[0].Score == nil || *detail.Attempts[0].Score != 0 || detail.Attempts[0].Feedback == "Điểm sửa chưa trả" {
			t.Fatal("published snapshot overwritten")
		}
		call(t, "POST", "/teacher/assignment-submissions/"+attempt.ID.String()+"/return", "teacher", map[string]any{"revision": attempt.Revision}, 200, &attempt)
		var next assignments.Attempt
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "student", assignments.SubmitInput{IdempotencyKey: "resubmit_assignment_2", TextContent: "Bài làm lại"}, 201, &next)
		next = grade(t, next, 2, "Lần sau điểm thấp", true)
		var g gradebook.Grade
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("student_grades").Where("student_id=?", users["student"].ID).Take(&g).Error
		}))
		if g.PublishedRawScore == nil || *g.PublishedRawScore != 8.38 || g.PublishedSourceAttemptID == nil || *g.PublishedSourceAttemptID != attempt.ID {
			t.Fatal("highest returned not selected", g)
		}
		call(t, "PATCH", "/teacher/assignment-submissions/"+next.ID.String()+"/grade", "teacher", map[string]any{"score": 11, "revision": next.Revision}, 400, nil)
	})
	t.Run("submission_deadline_due_inclusive_cutoff_exclusive_and_retry_after_close", func(t *testing.T) {
		timed := create(t, "Mốc thời gian", "TEXT", true, 10)
		now := time.UnixMicro(clock.Load())
		due := now.Add(time.Minute)
		cutoff := due.Add(time.Minute)
		call(t, "PATCH", root+timed.ID.String(), "teacher", map[string]any{"revision": timed.Revision, "dueAt": due, "cutoffAt": cutoff, "allowLateSubmission": true}, 200, &timed)
		timed = publish(t, timed)
		clock.Store(due.UnixMicro())
		var ontime assignments.Attempt
		in := assignments.SubmitInput{IdempotencyKey: "deadline_ontime_0001", TextContent: "Bài đúng hạn"}
		call(t, "POST", studentRoot+timed.ID.String()+"/submissions", "student", in, 201, &ontime)
		if ontime.IsLate {
			t.Fatal("due instant must be on time")
		}
		clock.Store(due.Add(time.Microsecond).UnixMicro())
		in.IdempotencyKey = "deadline_late_00002"
		var late assignments.Attempt
		call(t, "POST", studentRoot+timed.ID.String()+"/submissions", "student", in, 201, &late)
		if !late.IsLate {
			t.Fatal("late instant not marked")
		}
		clock.Store(cutoff.UnixMicro())
		in.IdempotencyKey = "deadline_closed_0003"
		call(t, "POST", studentRoot+timed.ID.String()+"/submissions", "student", in, 409, nil)
		in.IdempotencyKey = "deadline_ontime_0001"
		in.TextContent = "Bài đúng hạn"
		call(t, "POST", studentRoot+timed.ID.String()+"/submissions", "student", in, 201, nil)
		clock.Store(now.UnixMicro())
	})
	put := func(tb *testing.T, u string, data []byte) {
		tb.Helper()
		req, e := http.NewRequest("PUT", u, bytes.NewReader(data))
		must(tb, e)
		req.Header.Set("Content-Type", "application/pdf")
		res, e := http.DefaultClient.Do(req)
		must(tb, e)
		defer res.Body.Close()
		if res.StatusCode != 200 {
			tb.Fatal("signed PUT", res.StatusCode)
		}
	}
	pdf := []byte("%PDF-1.7\nG05 submission fixture\n%%EOF")
	t.Run("private_submission_files_sealed_owner_scope_and_one_attempt_only", func(t *testing.T) {
		var upload struct {
			File assignments.File `json:"file"`
			URL  string           `json:"uploadUrl"`
		}
		call(t, "POST", studentRoot+work.ID.String()+"/files/upload-url", "student", assignments.UploadInput{FileName: "answer.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf))}, 201, &upload)
		put(t, upload.URL, pdf)
		file = upload.File
		call(t, "POST", "/student/assignment-files/"+file.ID.String()+"/confirm", "outsider", nil, 404, nil)
		call(t, "POST", "/student/assignment-files/"+file.ID.String()+"/confirm", "student", nil, 201, &file)
		call(t, "POST", "/student/assignment-files/"+file.ID.String()+"/confirm", "student", nil, 201, nil)
		call(t, "GET", "/assignment-files/"+file.ID.String()+"/access", "teacher", nil, 404, nil)
		var fs assignments.Attempt
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "student", assignments.SubmitInput{IdempotencyKey: "files_submission_0001", TextContent: "Có file", FileIDs: []uuid.UUID{file.ID}}, 201, &fs)
		var access struct {
			URL string `json:"url"`
		}
		call(t, "GET", "/assignment-files/"+file.ID.String()+"/access", "teacher", nil, 200, &access)
		res, e := http.Get(access.URL)
		must(t, e)
		data, e := io.ReadAll(res.Body)
		res.Body.Close()
		must(t, e)
		if !bytes.Equal(data, pdf) {
			t.Fatal("wrong sealed file")
		}
		bare, e := url.Parse(access.URL)
		must(t, e)
		bare.RawQuery = ""
		res, e = http.Get(bare.String())
		must(t, e)
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Fatal("anonymous exposure")
		}
		put(t, upload.URL, bytes.Repeat([]byte("x"), len(pdf)))
		res, e = http.Get(access.URL)
		must(t, e)
		data, e = io.ReadAll(res.Body)
		res.Body.Close()
		must(t, e)
		if !bytes.Equal(data, pdf) {
			t.Fatal("PUT overwrite changed sealed submission")
		}
		call(t, "GET", "/assignment-files/"+file.ID.String()+"/access", "outsider", nil, 404, nil)
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "student", assignments.SubmitInput{IdempotencyKey: "reuse_file_submit_01", FileIDs: []uuid.UUID{file.ID}}, 400, nil)
		fs = grade(t, fs, 7, "File đã kiểm tra", true)
		var obj storage.Object
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("original_name='answer.pdf' AND purpose='ASSIGNMENT'").Take(&obj).Error
		}))
		if _, e = files.Download(ctx, a, users["student"].ID, obj.ID); e == nil {
			t.Fatal("generic file bypass")
		}
		if _, e = files.Confirm(ctx, a, users["student"].ID, obj.ID); e == nil {
			t.Fatal("generic confirm bypass")
		}
	})
	t.Run("late_enrollment_explicit_extension_and_excuse_preserve_history", func(t *testing.T) {
		_, e := ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["outsider"].ID, false, false)
		must(t, e)
		call(t, "GET", studentRoot+work.ID.String(), "outsider", nil, 404, nil)
		call(t, "GET", root+work.ID.String(), "teacher", nil, 200, &struct {
			Assignment *assignments.Assignment `json:"assignment"`
		}{&work})
		var ext map[string]any
		due := time.UnixMicro(clock.Load()).Add(time.Hour)
		cutoff := due.Add(time.Hour)
		call(t, "POST", root+work.ID.String()+"/recipients/"+users["outsider"].ID.String()+"/exception", "teacher", map[string]any{"revision": work.Revision, "reason": "Giao bổ sung cho học sinh mới", "dueAt": due, "cutoffAt": cutoff}, 201, &ext)
		work.Revision++
		call(t, "GET", studentRoot+work.ID.String(), "outsider", nil, 200, nil)
		var td assignments.TeacherDetail
		call(t, "GET", root+work.ID.String(), "teacher", nil, 200, &td)
		var r assignments.Recipient
		for _, v := range td.Recipients {
			if v.StudentID == users["excused"].ID {
				r = v.Recipient
			}
		}
		call(t, "PATCH", root+work.ID.String()+"/recipients/"+r.StudentID.String()+"/excuse", "teacher", map[string]any{"revision": r.Revision, "excused": true, "reason": "Có lý do hợp lệ"}, 200, &r)
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "excused", assignments.SubmitInput{IdempotencyKey: "excused_submit_0001", TextContent: "Không được nộp"}, 409, nil)
		call(t, "PATCH", root+work.ID.String()+"/recipients/"+r.StudentID.String()+"/excuse", "teacher", map[string]any{"revision": r.Revision, "excused": false, "reason": "Đã quay lại học"}, 200, &r)
	})
	t.Run("source_grade_failure_rolls_back_return_audit_notification_and_outbox", func(t *testing.T) {
		var at assignments.Attempt
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "late", assignments.SubmitInput{IdempotencyKey: "rollback_submit_0001", TextContent: "Bài chờ kiểm tra"}, 201, &at)
		at = grade(t, at, 6, "Điểm nháp", false)
		failing := &assignments.Service{Store: store, Storage: files, Now: svc.Now, BeforeCommit: func(*gorm.DB, string) error { return errors.New("injected commit failure") }}
		if _, e = failing.Grade(ctx, a, ps["teacher"], at.ID, assignments.GradeInput{Revision: &at.Revision}, true); e == nil {
			t.Fatal("failure swallowed")
		}
		var stored assignments.Submission
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.First(&stored, "id=?", at.ID).Error }))
		if stored.ReturnedAt != nil || stored.Status != "GRADED_DRAFT" {
			t.Fatal("half returned submission")
		}
		var g gradebook.Grade
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("student_id=?", users["late"].ID).Take(&g).Error }))
		if g.PublishedAt != nil {
			t.Fatal("half published grade")
		}
		var n int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("notifications").Where("recipient_id=? AND title LIKE 'Đã trả%'", users["late"].ID).Count(&n).Error
		}))
		if n != 0 {
			t.Fatal("notification survived rollback")
		}
		call(t, "POST", "/teacher/assignment-submissions/"+at.ID.String()+"/return", "teacher", map[string]any{"revision": at.Revision}, 200, nil)
	})
	t.Run("content_guards_reject_unsettled_archive_and_show", func(t *testing.T) {
		call(t, "PATCH", "/teacher/class-topics/"+top.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "ARCHIVED"}, 409, nil)
		var blank content.Topic
		call(t, "POST", "/teacher/assigned-classes/"+cl.ID.String()+"/topics", "teacher", map[string]any{"subjectId": sub.ID, "name": "Nháp xóa"}, 201, &blank)
		var bl content.Lesson
		call(t, "POST", "/teacher/class-topics/"+blank.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài có bài tập"}, 201, &bl)
		var as assignments.Assignment
		call(t, "POST", "/teacher/lessons/"+bl.ID.String()+"/assignments", "teacher", map[string]any{"title": "Bài công bố", "termId": term.ID}, 201, &as)
		as = publish(t, as)
		call(t, "DELETE", "/teacher/lessons/"+bl.ID.String(), "teacher", nil, 409, nil)
		var r content.Resource
		call(t, "POST", "/teacher/lessons/"+bl.ID.String()+"/resources", "teacher", map[string]any{"type": "LINK", "title": "Liên kết riêng", "linkUrl": "https://example.test/ref"}, 201, &r)
		call(t, "POST", "/teacher/lesson-resources/"+r.ID.String()+"/show-to-students", "teacher", nil, 409, nil)
	})
	t.Run("never_published_delete_and_foreign_tenant_permission_boundary", func(t *testing.T) {
		draft := create(t, "Bản nháp được xóa", "TEXT", false, 1)
		call(t, "DELETE", root+draft.ID.String(), "teacher", nil, 200, nil)
		if w := request("GET", root+work.ID.String(), "teacher", nil, b); w.Code != 401 {
			t.Fatal("foreign tenant token", w.Code)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO user_permission_assignments(user_id) VALUES(?)", users["other"].ID).Error
		}))
		if _, e := svc.TeacherDetail(ctx, a, ps["other"], work.ID, "ALL"); !errors.Is(e, identity.ErrForbidden) {
			t.Fatal("stale principal permission retained", e)
		}
	})

	t.Run("republish_retains_audience_notifications_and_extension_is_monotonic", func(t *testing.T) {
		var before, after int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("notifications").Where("source_id=? AND title LIKE 'Bài tập mới%'", work.ID).Count(&before).Error
		}))
		var td assignments.TeacherDetail
		call(t, "GET", root+work.ID.String(), "teacher", nil, 200, &td)
		w := td.Assignment
		call(t, "PATCH", root+w.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "DRAFT", "revision": w.Revision}, 200, &w)
		call(t, "PATCH", root+w.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED", "revision": w.Revision}, 200, &w)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("notifications").Where("source_id=? AND title LIKE 'Bài tập mới%'", work.ID).Count(&after).Error
		}))
		if before != 4 || after != before {
			t.Fatal("republish resent frozen notifications", before, after)
		}
		call(t, "POST", root+w.ID.String()+"/recipients/"+users["outsider"].ID.String()+"/exception", "teacher", map[string]any{"revision": w.Revision, "reason": "Không rút ngắn gia hạn", "dueAt": time.UnixMicro(clock.Load()).Add(30 * time.Minute), "cutoffAt": time.UnixMicro(clock.Load()).Add(45 * time.Minute)}, 409, nil)
		call(t, "PATCH", root+w.ID.String(), "teacher", map[string]any{"revision": -1, "title": "invalid revision"}, 400, nil)
	})
	t.Run("file_validation_total_size_and_unused_quota_cleanup", func(t *testing.T) {
		for _, in := range []assignments.UploadInput{{FileName: "x.pdf", ContentType: "application/pdf", FileSize: 10<<20 + 1}, {FileName: "../x.pdf", ContentType: "application/pdf", FileSize: 10}, {FileName: "x.mp4", ContentType: "video/mp4", FileSize: 10}} {
			call(t, "POST", studentRoot+work.ID.String()+"/files/upload-url", "missing", in, 400, nil)
		}
		var up struct {
			File assignments.File `json:"file"`
			URL  string           `json:"uploadUrl"`
		}
		call(t, "POST", studentRoot+work.ID.String()+"/files/upload-url", "missing", assignments.UploadInput{FileName: "unused.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf))}, 201, &up)
		put(t, up.URL, bytes.Repeat([]byte("x"), len(pdf)))
		call(t, "POST", "/student/assignment-files/"+up.File.ID.String()+"/confirm", "missing", nil, 400, nil)
		put(t, up.URL, pdf)
		call(t, "POST", "/student/assignment-files/"+up.File.ID.String()+"/confirm", "missing", nil, 201, &up.File)
		must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".submission_files SET created_at=now()-interval '25 hours' WHERE id=?`, up.File.ID).Error)
		n, e := svc.CleanupUnusedFiles(ctx, a)
		must(t, e)
		if n != 1 {
			t.Fatal("unused file not retired", n)
		}
		_, e = files.Cleanup(ctx, a)
		must(t, e)
		n, e = svc.CleanupUnusedFiles(ctx, a)
		must(t, e)
		if n != 0 {
			t.Fatal("retired file starved cleanup")
		}
		call(t, "GET", "/assignment-files/"+up.File.ID.String()+"/access", "missing", nil, 404, nil)
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "missing", assignments.SubmitInput{IdempotencyKey: "retired_file_submit_1", FileIDs: []uuid.UUID{up.File.ID}}, 400, nil)
		// Owned sealed test metadata exercises the 25 MiB aggregate guard independently
		// of per-upload validation; no network body is expanded for this boundary.
		var ids []uuid.UUID
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var obj storage.Object
			if e := tx.Where("purpose='ASSIGNMENT' AND status='READY'").Take(&obj).Error; e != nil {
				return e
			}
			for i := 0; i < 3; i++ {
				copy := obj
				copy.ID = uuid.New()
				copy.IdempotencyKey = uuid.NewString()
				if e := tx.Create(&copy).Error; e != nil {
					return e
				}
				f := assignments.File{ID: uuid.New(), AssignmentID: work.ID, StudentID: users["missing"].ID, ObjectID: copy.ID, OriginalName: "limit.pdf", MimeType: "application/pdf", Size: 9 << 20, Status: "READY", CreatedAt: svc.Now()}
				if e := tx.Create(&f).Error; e != nil {
					return e
				}
				ids = append(ids, f.ID)
			}
			return nil
		}))
		call(t, "POST", studentRoot+work.ID.String()+"/submissions", "missing", assignments.SubmitInput{IdempotencyKey: "total_size_submit_01", FileIDs: ids}, 400, nil)
	})
	t.Run("source_configuration_reconcile_keeps_draft_and_published_snapshots", func(t *testing.T) {
		var item gradebook.Item
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("source_id=?", work.ID).Take(&item).Error }))
		before := item
		book := uuid.New()
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO gradebooks(id,class_id,subject_id,term_id,result_mode) VALUES(?,?,?,?,'INTERNAL')", book, cl.ID, sub.ID, term.ID).Error
		}))
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			n, e := gradebook.ReconcileConfiguredBookTx(tx, book, ps["admin"].User.ID)
			if e == nil && n < 1 {
				return errors.New("no pending source item reconciled")
			}
			return e
		}))
		var td assignments.TeacherDetail
		call(t, "GET", root+work.ID.String(), "teacher", nil, 200, &td)
		call(t, "PATCH", root+work.ID.String(), "teacher", map[string]any{"revision": td.Assignment.Revision, "title": "Bài tập đã có cấu hình"}, 200, nil)
		item = gradebook.Item{}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("source_id=?", work.ID).Take(&item).Error }))
		if item.GradebookID == nil || *item.GradebookID != book || item.ID != before.ID || item.MaxScore != before.MaxScore {
			t.Fatal("source mapping changed identity/scale", item)
		}
		var ev assignments.CompletionEvidence
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var e error
			ev, e = assignments.CompletionEvidenceTx(tx, work.ID, users["student"].ID)
			return e
		}))
		if !ev.Submitted || !ev.Returned || ev.PublishedScore == nil {
			t.Fatal("missing completion source evidence")
		}
	})

	t.Run("withdraw_rejoin_requires_new_grant_but_own_history_and_files_survive", func(t *testing.T) {
		_, e := ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, true)
		must(t, e)
		call(t, "GET", studentRoot+work.ID.String(), "student", nil, 404, nil)
		var history map[string]any
		call(t, "GET", studentRoot+work.ID.String()+"/history", "student", nil, 200, &history)
		if history["assignment"].(map[string]any)["instructions"] != "Yêu cầu ban đầu" {
			t.Fatal("own attempt snapshot missing")
		}
		call(t, "GET", "/student/assignments/history", "student", nil, 200, nil)
		call(t, "GET", "/assignment-files/"+file.ID.String()+"/access", "student", nil, 200, nil)
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
		must(t, e)
		call(t, "GET", studentRoot+work.ID.String(), "student", nil, 404, nil)
		call(t, "GET", "/student/assignments", "student", nil, 200, nil)
	})

	t.Run("regrant_and_teacher_replacement_apply_to_current_commands", func(t *testing.T) {
		var td assignments.TeacherDetail
		call(t, "GET", root+work.ID.String(), "teacher", nil, 200, &td)
		due := time.UnixMicro(clock.Load()).Add(3 * time.Hour)
		cutoff := due.Add(time.Hour)
		call(t, "POST", root+work.ID.String()+"/recipients/"+users["student"].ID.String()+"/exception", "teacher", map[string]any{"revision": td.Assignment.Revision, "reason": "Giao lại sau khi ghi danh mới", "dueAt": due, "cutoffAt": cutoff}, 201, nil)
		call(t, "GET", studentRoot+work.ID.String(), "student", nil, 200, nil)
		// Restore the second teacher's default grants before changing the assignment.
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("DELETE FROM user_permission_assignments WHERE user_id=?", users["other"].ID).Error
		}))
		next, e := ac.SaveAssignment(ctx, a, ps["admin"], assignment.ID, academic.AssignmentInput{TeacherID: g03ptr(users["other"].ID)}, false)
		must(t, e)
		call(t, "GET", root+work.ID.String(), "teacher", nil, 404, nil)
		call(t, "GET", root+work.ID.String(), "other", nil, 200, nil)
		assignment, e = ac.SaveAssignment(ctx, a, ps["admin"], next.ID, academic.AssignmentInput{TeacherID: g03ptr(users["teacher"].ID)}, false)
		must(t, e)
	})
	t.Run("upload_confirm_rechecks_deadline_after_external_io", func(t *testing.T) {
		timed := create(t, "File hết hạn khi xác minh", "FILE", false, 1)
		now := time.UnixMicro(clock.Load())
		cutoff := now.Add(time.Minute)
		call(t, "PATCH", root+timed.ID.String(), "teacher", map[string]any{"revision": timed.Revision, "cutoffAt": cutoff}, 200, &timed)
		timed = publish(t, timed)
		var up struct {
			File assignments.File `json:"file"`
			URL  string           `json:"uploadUrl"`
		}
		call(t, "POST", studentRoot+timed.ID.String()+"/files/upload-url", "missing", assignments.UploadInput{FileName: "fenced.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf))}, 201, &up)
		put(t, up.URL, pdf)
		blocked := &g04BlockedRead{Backend: backend, entered: make(chan struct{}), release: make(chan struct{})}
		fenced := &assignments.Service{Store: store, Storage: &storage.Service{Store: store, Backend: blocked}, Now: svc.Now}
		done := make(chan error, 1)
		go func() { _, e := fenced.Confirm(ctx, a, ps["missing"], up.File.ID); done <- e }()
		select {
		case <-blocked.entered:
		case <-time.After(3 * time.Second):
			t.Fatal("confirm did not reach external I/O")
		}
		clock.Store(cutoff.UnixMicro())
		close(blocked.release)
		select {
		case e := <-done:
			if e == nil {
				t.Fatal("confirmed after deadline")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("confirm failed to settle")
		}
		var f assignments.File
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.First(&f, "id=?", up.File.ID).Error }))
		if f.Status != "PENDING" {
			t.Fatal("late confirmation promoted file")
		}
		clock.Store(now.UnixMicro())
	})

	t.Run("registered_closure_validator_blocks_pending_submissions", func(t *testing.T) {
		if _, e := ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("COMPLETED")}, false); e == nil {
			t.Fatal("term closed with pending submission")
		}

		var pending []assignments.Submission
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("status<>'RETURNED'").Find(&pending).Error }))
		for _, v := range pending {
			grade(t, assignments.Attempt{Submission: v}, 0, "Đã chốt kết quả", true)
		}

		// G08 also requires published submission windows to settle. Returning
		// grades alone no longer closes assignments which still accept work.
		if _, err := ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("COMPLETED")}, false); err == nil {
			t.Fatal("closed while assignments still accept work")
		}
		var published []assignments.Assignment
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("status='PUBLISHED' AND deleted_at IS NULL").Find(&published).Error
		}))
		for _, v := range published {
			call(t, "PATCH", root+v.ID.String()+"/lifecycle", "admin", map[string]any{"status": "ARCHIVED", "revision": v.Revision}, 200, nil)
		}

		var completed academic.Term
		completed, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("COMPLETED")}, false)
		must(t, e)
		_, e = ac.SaveTerm(ctx, a, ps["admin"], completed.ID, academic.TermInput{Status: g03ptr("LOCKED")}, false)
		must(t, e)
		call(t, "PATCH", "/teacher/assignment-submissions/"+attempt.ID.String()+"/grade", "teacher", map[string]any{"revision": attempt.Revision, "score": 4}, 409, nil)
		call(t, "GET", root+work.ID.String(), "teacher", nil, 200, nil)
	})
	t.Run("outbox_inbox_idempotence_and_database_history_protection", func(t *testing.T) {
		var ev jobs.Event
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("event_type=?", assignments.Returned).First(&ev).Error }))
		raw, _ := json.Marshal(jobs.Reference{TenantID: a.ID, EventID: ev.ID, Version: 1, OperationID: ev.OperationID})
		consumer := &jobs.Consumer{Store: store, Handlers: map[string]jobs.Handler{assignments.Returned: assignments.HandleChanged}}
		must(t, consumer.ProcessTask(ctx, asynq.NewTask(jobs.TaskType, raw)))
		must(t, consumer.ProcessTask(ctx, asynq.NewTask(jobs.TaskType, raw)))
		if e := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec("DELETE FROM grade_record_audits").Error }); e == nil {
			t.Fatal("audit deletion allowed")
		}
		if e := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE assignment_submissions SET text_content='rewritten' WHERE id=?", attempt.ID).Error
		}); e == nil {
			t.Fatal("attempt content mutable")
		}
		if e := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec("DELETE FROM assignment_recipients").Error }); e == nil {
			t.Fatal("recipient history deletable")
		}
		must(t, store.Within(ctx, b, func(tx *gorm.DB) error {
			u, e := identity.CreateUser(tx, "Foreign teacher", "foreign.teacher", password, "TEACHER")
			if e != nil {
				return e
			}
			return tx.Model(&u).Update("must_change_password", false).Error
		}))
		login, e := auth.Login(ctx, b, "teacher", "foreign.teacher", password, "g05", "127.0.0.1")
		must(t, e)
		req := httptest.NewRequest("GET", "http://school.localhost/api/v1/teacher/assignments/"+work.ID.String(), nil)
		req.Host = "teacher-" + b.Slug + ".localhost"
		req.RemoteAddr = "192.0.2.241:4321"
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 404 {
			t.Fatal("valid foreign tenant token accessed source", w.Code)
		}
		_ = assignment
	})
}
