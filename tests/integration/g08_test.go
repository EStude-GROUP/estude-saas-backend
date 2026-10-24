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
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/progress"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestG08Gradebook(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g08.sh")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated exam test")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g08-a-"+uuid.NewString()[:8], "G08 A")
	b := provision(t, owner, "g08-b-"+uuid.NewString()[:8], "G08 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g08-jwt-", 5), JWTIssuer: "g08", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT", "late": "STUDENT", "parent": "PARENT"} {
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
	for _, name := range []string{"admin", "teacher", "other", "student", "late", "parent"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "g08", "127.0.0.1")
		must(t, e)
		tokens[name] = l.AccessToken
		ps[name], e = auth.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
	}
	ac := &academic.Service{Store: store}
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := now.AddDate(0, 0, -10)
	end := start.AddDate(1, 0, 0)
	mid := start.AddDate(0, 6, 0)
	format := func(v time.Time) string { return v.Format("2006-01-02") }
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G08 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G08-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G08-10A1"), Name: g03ptr("Lớp G08")}, false)
	must(t, e)
	_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
	must(t, e)
	assignment, e := ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)
	_ = assignment
	var term academic.Term
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		return tx.Where("academic_year_id=? AND display_order=1", year.ID).Take(&term).Error
	}))
	term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	qb := &questionbank.Service{Store: store, Storage: files}
	options := []questionbank.Option{{ID: "a", Label: "A", Text: "1"}, {ID: "b", Label: "B", Text: "2"}}
	correct := []string{"a"}
	bank, e := qb.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: g03ptr("Đạo hàm của x?"), Type: g03ptr("SINGLE_CHOICE"), Difficulty: g03ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &correct})
	must(t, e)
	var clock atomic.Int64
	now = time.Now().UTC().Truncate(time.Microsecond)
	clock.Store(now.UnixMicro())
	svc := &exams.Service{Store: store, Storage: files, Now: func() time.Time { return time.UnixMicro(clock.Load()).UTC() }}
	gb := &gradebook.Service{Store: store}
	assignSvc := &assignments.Service{Store: store, Storage: files}
	progressSvc := &progress.Service{Store: store, Now: func() time.Time { return time.UnixMicro(clock.Load()).UTC() }}
	router := (&httpapi.Server{Assignments: assignSvc, Progress: progressSvc, Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Storage: files, Academic: ac, Exams: svc, Gradebook: gb}).Router()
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
		req.Host = role + "-" + tenant.Slug + ".localhost"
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

	// Historical books are fixture data, never created via the retired public
	// configuration contract. Keep regression coverage for existing grade data.
	historicalBook := func(tb *testing.T, in gradebook.ConfigureInput) gradebook.Book {
		tb.Helper()
		book := gradebook.Book{Record: gradebook.Record{ID: uuid.New()}, Scope: in.Scope, Policy: in.Policy, CourseOfferingID: in.CourseOfferingID, PolicyVersion: 1, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
		must(tb, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Create(&book).Error }))
		return book
	}

	_ = b
	_ = bank
	scope := gradebook.Scope{ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID}
	path := "/gradebooks?classId=" + cl.ID.String() + "&subjectId=" + sub.ID.String() + "&termId=" + term.ID.String()
	var book gradebook.Book
	var manual gradebook.Item
	t.Run("configure_scope_pending_and_revision", func(t *testing.T) {
		call(t, "GET", path, "teacher", nil, 200, nil)
		in := gradebook.ConfigureInput{Scope: scope, Policy: gradebook.Policy{ResultMode: "LEGACY", AssessmentMode: "NUMERIC", AnnualPeriods: 35}}
		call(t, "POST", "/gradebooks/configure", "teacher", in, 403, nil)
		bad := in
		bad.ResultMode = "INVALID"
		call(t, "POST", "/gradebooks/configure", "admin", bad, 400, nil)
		book = historicalBook(t, in)
		call(t, "POST", "/gradebooks/configure", "admin", bad, 400, nil)
		call(t, "GET", path, "other", nil, 404, nil)
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/manual", "teacher", gradebook.ManualInput{Title: "Điểm thủ công", MaxScore: 20}, 201, &manual)
		bad.RegularColumns = 21
		call(t, "POST", "/gradebooks/configure", "admin", bad, 400, nil)
	})
	if book.ID == uuid.Nil {
		t.Fatal("configuration fixture failed")
	}
	t.Run("manual_draft_publish_zero_and_regrade_privacy", func(t *testing.T) {
		in := gradebook.ManualGradeInput{StudentID: users["student"].ID, EvaluationStatus: "GRADED", Score: g03ptr(0.0), Reason: "Kiểm tra bài"}
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+manual.ID.String()+"/grades", "teacher", in, 201, nil)
		w := call(t, "GET", "/gradebooks/students/me", "student", nil, 200, nil)
		if bytes.Contains(w.Body.Bytes(), []byte("Điểm thủ công")) {
			t.Fatal("draft leaked")
		}
		in.Publish = true
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+manual.ID.String()+"/grades", "teacher", in, 201, nil)
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+manual.ID.String()+"/slot", "teacher", gradebook.SlotInput{SlotKey: g03ptr("TX1"), Reason: "Chọn nguồn TX1"}, 201, nil)
		in.Publish = false
		in.Score = g03ptr(18.0)
		in.Feedback = "Feedback nháp bí mật"
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+manual.ID.String()+"/grades", "teacher", in, 201, nil)
		w = call(t, "GET", "/gradebooks/students/me", "student", nil, 200, nil)
		if bytes.Contains(w.Body.Bytes(), []byte("Feedback nháp bí mật")) || !bytes.Contains(w.Body.Bytes(), []byte(`"score":0`)) {
			t.Fatal("published zero lost", w.Body)
		}
		call(t, "GET", "/gradebooks/students/me/internal-results", "student", nil, 200, nil)
	})
	t.Run("mapping_conflict_and_source_scale_normalization", func(t *testing.T) {
		var other gradebook.Item
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/manual", "teacher", gradebook.ManualInput{Title: "Nguồn khác", MaxScore: 10}, 201, &other)
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+other.ID.String()+"/slot", "teacher", gradebook.SlotInput{SlotKey: g03ptr("TX1"), Reason: "Không ghi đè"}, 409, nil)
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+manual.ID.String()+"/grades", "teacher", gradebook.ManualGradeInput{StudentID: users["student"].ID, EvaluationStatus: "GRADED", Score: g03ptr(15.0), Reason: "Công bố điểm", Publish: true}, 201, nil)
		w := call(t, "GET", "/gradebooks/students/me", "student", nil, 200, nil)
		if !bytes.Contains(w.Body.Bytes(), []byte(`"regular":[7.5,null]`)) {
			t.Fatal("wrong normalized projection", w.Body)
		}
	})
	t.Run("compatibility_record_and_bulk_cas_atomicity", func(t *testing.T) {
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+manual.ID.String()+"/slot", "teacher", gradebook.SlotInput{Reason: "Dùng nhập điểm cũ"}, 201, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.First(&book, "id=?", book.ID).Error }))
		row := gradebook.RowInput{StudentID: users["student"].ID, Marks: gradebook.Marks{Regular: []any{0.0, 8.0}, Midterm: 7.0, Final: 9.0}, Comment: "Đã đối chiếu"}
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/records", "teacher", gradebook.RecordInput{RowInput: row, Revision: book.Revision}, 201, nil)
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/records", "teacher", gradebook.RecordInput{RowInput: row, Revision: book.Revision}, 409, nil)
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/records/bulk", "teacher", gradebook.RecordsInput{Revision: book.Revision + 1, Records: []gradebook.RowInput{row, row}}, 400, nil)
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/records/bulk", "teacher", gradebook.RecordsInput{Revision: book.Revision + 1, Records: []gradebook.RowInput{row}}, 201, nil)
		w := call(t, "GET", "/gradebooks/students/me", "student", nil, 200, nil)
		if !bytes.Contains(w.Body.Bytes(), []byte(`"average":7`)) {
			t.Fatal("wrong semester result", w.Body)
		}
	})
	t.Run("internal_filters_and_student_parent_teacher_scope", func(t *testing.T) {
		call(t, "GET", "/gradebooks/students/"+users["student"].ID.String(), "late", nil, 403, nil)
		call(t, "GET", "/gradebooks/students/"+users["student"].ID.String()+"/internal-results", "parent", nil, 403, nil)
		call(t, "GET", "/gradebooks/students/"+users["student"].ID.String()+"/internal-results", "other", nil, 403, nil)
		call(t, "GET", "/gradebooks/students/me/internal-results?termId="+uuid.NewString(), "student", nil, 400, nil)
		call(t, "GET", "/gradebooks/students/me/internal-results?pageSize=101", "student", nil, 400, nil)
	})

	reloadBook := func(tb *testing.T) {
		tb.Helper()
		must(tb, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.First(&book, "id=?", book.ID).Error }))
	}
	snapshot := func(tb *testing.T) string {
		tb.Helper()
		var result string
		must(tb, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Raw("SELECT jsonb_build_object('grades',(SELECT jsonb_agg(to_jsonb(g) ORDER BY id) FROM student_grades g),'comments',(SELECT jsonb_agg(to_jsonb(c) ORDER BY id) FROM gradebook_student_comments c),'audits',(SELECT count(*) FROM grade_record_audits),'book',(SELECT revision FROM gradebooks WHERE id=?))::text", book.ID).Scan(&result).Error
		}))
		return result
	}
	t.Run("manual_atomic_failure_and_bulk_invalid_last_row", func(t *testing.T) {
		before := snapshot(t)
		gb.BeforeCommit = func(*gorm.DB, string) error { return errors.New("G08 rollback") }
		_, err := gb.SaveManual(ctx, a, ps["teacher"], book.ID, manual.ID, gradebook.ManualGradeInput{StudentID: users["student"].ID, EvaluationStatus: "GRADED", Score: g03ptr(12.0), Publish: true, Reason: "Failure injection"})
		if err == nil {
			t.Fatal("missing failure")
		}
		gb.BeforeCommit = nil
		if snapshot(t) != before {
			t.Fatal("partial manual commit")
		}
		reloadBook(t)
		row := gradebook.RowInput{StudentID: users["student"].ID, Marks: gradebook.Marks{Regular: []any{5.0, 6.0}, Midterm: 7.0, Final: 8.0}}
		other := row
		other.StudentID = users["late"].ID
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/records/bulk", "teacher", gradebook.RecordsInput{Revision: book.Revision, Records: []gradebook.RowInput{row, other}}, 400, nil)
		if snapshot(t) != before {
			t.Fatal("partial bulk commit")
		}
	})
	preview := func(tb *testing.T, data []byte, status int) map[string]any {
		tb.Helper()
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		file, err := m.CreateFormFile("file", "grades.xlsx")
		must(tb, err)
		_, err = file.Write(data)
		must(tb, err)
		must(tb, m.Close())
		req := httptest.NewRequest("POST", "http://school.localhost/api/v1/gradebooks/"+book.ID.String()+"/import-preview", &body)
		req.Host = "teacher-" + a.Slug + ".localhost"
		req.RemoteAddr = "198.51.100.2:3210"
		req.Header.Set("Authorization", "Bearer "+tokens["teacher"])
		req.Header.Set("Content-Type", m.FormDataContentType())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status {
			tb.Fatalf("preview %d want %d %s", w.Code, status, w.Body)
		}
		var env struct{ Data map[string]any }
		must(tb, json.Unmarshal(w.Body.Bytes(), &env))
		return env.Data
	}
	template := func(tb *testing.T) []byte {
		tb.Helper()
		return call(tb, "GET", "/gradebooks/"+book.ID.String()+"/import-template", "teacher", nil, 200, nil).Body.Bytes()
	}
	editXLSX := func(tb *testing.T, data []byte, fn func(*excelize.File)) []byte {
		tb.Helper()
		f, err := excelize.OpenReader(bytes.NewReader(data))
		must(tb, err)
		defer f.Close()
		fn(f)
		buf, err := f.WriteToBuffer()
		must(tb, err)
		return buf.Bytes()
	}
	t.Run("excel_roundtrip_preview_zero_null_and_no_side_effect", func(t *testing.T) {
		before := snapshot(t)
		data := template(t)
		result := preview(t, data, 201)
		if result["changedRows"] != 0.0 || len(result["errors"].([]any)) != 0 {
			t.Fatal(result)
		}
		data = editXLSX(t, data, func(f *excelize.File) {
			must(t, f.SetCellValue("Bảng điểm", "C2", 0))
			must(t, f.SetCellValue("Bảng điểm", "D2", nil))
			must(t, f.SetCellStr("Bảng điểm", "G2", "=literal comment"))
		})
		result = preview(t, data, 201)
		if result["changedRows"] != 1.0 || len(result["errors"].([]any)) != 0 {
			t.Fatal(result)
		}
		marks := result["rows"].([]any)[0].(map[string]any)["marks"].(map[string]any)["regular"].([]any)
		if marks[0] != 0.0 || marks[1] != nil {
			t.Fatal(marks)
		}
		if snapshot(t) != before {
			t.Fatal("preview wrote data")
		}
	})
	t.Run("excel_formula_duplicate_bounds_and_stale_metadata", func(t *testing.T) {
		data := template(t)
		formula := editXLSX(t, data, func(f *excelize.File) { must(t, f.SetCellFormula("Bảng điểm", "C2", "1+1")) })
		if len(preview(t, formula, 201)["errors"].([]any)) != 1 {
			t.Fatal("formula accepted")
		}
		invalid := editXLSX(t, data, func(f *excelize.File) { must(t, f.SetCellValue("Bảng điểm", "C2", 7.125)) })
		if len(preview(t, invalid, 201)["errors"].([]any)) != 1 {
			t.Fatal("precision")
		}
		duplicate := editXLSX(t, data, func(f *excelize.File) { must(t, f.DuplicateRow("Bảng điểm", 2)) })
		if len(preview(t, duplicate, 201)["errors"].([]any)) != 1 {
			t.Fatal("duplicate")
		}
		tooMany := editXLSX(t, data, func(f *excelize.File) { must(t, f.SetCellStr("Bảng điểm", "A502", "student")) })
		preview(t, tooMany, 400)
		badMeta := editXLSX(t, data, func(f *excelize.File) { must(t, f.SetCellStr("Thông tin sổ điểm", "A3", "-1")) })
		preview(t, badMeta, 409)
	})
	t.Run("upcoming_comment_book_and_annual_policy_consistency", func(t *testing.T) {
		var term2 academic.Term
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("academic_year_id=? AND display_order=2", year.ID).Take(&term2).Error
		}))
		call(t, "POST", "/gradebooks/configure", "admin", gradebook.ConfigureInput{Scope: gradebook.Scope{ClassID: cl.ID, SubjectID: sub.ID, TermID: term2.ID}, Policy: gradebook.Policy{ResultMode: "INVALID", AssessmentMode: "COMMENT", AnnualPeriods: 35}}, 400, nil)
		next := historicalBook(t, gradebook.ConfigureInput{Scope: gradebook.Scope{ClassID: cl.ID, SubjectID: sub.ID, TermID: term2.ID}, Policy: book.Policy})
		call(t, "POST", "/gradebooks/"+next.ID.String()+"/items/manual", "teacher", gradebook.ManualInput{Title: "HK2 kế hoạch", MaxScore: 10}, 201, nil)
		commentSub, err := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G08-COMMENT"), Name: g03ptr("Nhận xét")}, false)
		must(t, err)
		_, err = ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &commentSub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
		must(t, err)
		cb := historicalBook(t, gradebook.ConfigureInput{Scope: gradebook.Scope{ClassID: cl.ID, SubjectID: commentSub.ID, TermID: term.ID}, Policy: gradebook.Policy{ResultMode: "LEGACY", AssessmentMode: "COMMENT", AnnualPeriods: 35}})
		row := gradebook.RowInput{StudentID: users["student"].ID, Marks: gradebook.Marks{Regular: []any{"PASS", "PASS"}, Midterm: "PASS", Final: "FAIL"}}
		call(t, "POST", "/gradebooks/"+cb.ID.String()+"/records", "teacher", gradebook.RecordInput{RowInput: row, Revision: cb.Revision}, 201, nil)
		w := call(t, "GET", "/gradebooks/students/me", "student", nil, 200, nil)
		if !bytes.Contains(w.Body.Bytes(), []byte(`"assessment":"FAIL"`)) {
			t.Fatal(w.Body)
		}
	})
	t.Run("legacy_purpose_review_reason_revision_and_one_time_transition", func(t *testing.T) {
		var item gradebook.Item
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/manual", "teacher", gradebook.ManualInput{Title: "Điểm cần phân loại", MaxScore: 10}, 201, &item)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Model(&item).Update("assessment_purpose", "LEGACY_REVIEW").Error }))
		item.AssessmentPurpose = "LEGACY_REVIEW"
		endpoint := "/gradebooks/" + book.ID.String() + "/items/" + item.ID.String() + "/purpose-review"
		in := gradebook.PurposeInput{AssessmentPurpose: "PRACTICE", Revision: item.Revision, Reason: "Rà soát mục đích gốc"}
		call(t, "POST", endpoint, "teacher", in, 403, nil)
		call(t, "POST", endpoint, "admin", in, 201, nil)
		call(t, "POST", endpoint, "admin", in, 409, nil)
	})
	var topic content.Topic
	var lesson, empty content.Lesson
	var work assignments.Assignment
	var submitted assignments.Attempt
	coursePath := "/student/courses/" + cl.ID.String() + "/" + sub.ID.String() + "/progress"
	t.Run("progress_visible_empty_lesson_requires_explicit_command", func(t *testing.T) {
		call(t, "POST", "/teacher/assigned-classes/"+cl.ID.String()+"/topics", "teacher", map[string]any{"subjectId": sub.ID, "name": "G08 tiến độ"}, 201, &topic)
		call(t, "POST", "/teacher/class-topics/"+topic.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài có bài tập"}, 201, &lesson)
		call(t, "POST", "/teacher/class-topics/"+topic.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài đọc trống"}, 201, &empty)
		var view map[string]any
		call(t, "GET", coursePath, "student", nil, 200, &view)
		if view["requiredLessons"] != 0.0 {
			t.Fatal("draft visible", view)
		}
		for _, p := range []string{"class-topics/" + topic.ID.String(), "lessons/" + lesson.ID.String(), "lessons/" + empty.ID.String()} {
			call(t, "PATCH", "/teacher/"+p+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
		}
		call(t, "GET", coursePath, "student", nil, 200, &view)
		if view["percent"] != 0.0 || view["requiredLessons"] != 2.0 {
			t.Fatal(view)
		}
		call(t, "POST", "/student/lessons/"+empty.ID.String()+"/complete", "student", map[string]any{}, 201, nil)
		call(t, "POST", "/student/lessons/"+empty.ID.String()+"/complete", "student", map[string]any{}, 201, nil)
		call(t, "GET", "/student/lessons/"+empty.ID.String()+"/progress/history", "student", nil, 200, nil)
		call(t, "GET", coursePath, "student", nil, 200, &view)
		if view["percent"] != 50.0 {
			t.Fatal(view)
		}
	})
	t.Run("progress_assignment_evidence_forgery_and_atomic_source_rollback", func(t *testing.T) {
		call(t, "POST", "/teacher/lessons/"+lesson.ID.String()+"/assignments", "teacher", map[string]any{"title": "Minh chứng SUBMITTED", "termId": term.ID, "submissionType": "TEXT", "completionRule": "SUBMITTED"}, 201, &work)
		call(t, "PATCH", "/teacher/assignments/"+work.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED", "revision": work.Revision}, 200, &work)
		call(t, "POST", "/student/lessons/"+lesson.ID.String()+"/complete", "student", map[string]any{"completed": true}, 400, nil)
		call(t, "POST", "/student/lessons/"+lesson.ID.String()+"/complete", "student", map[string]any{}, 409, nil)
		assignSvc.BeforeCommit = func(*gorm.DB, string) error { return errors.New("rollback source and completion") }
		_, err := assignSvc.Submit(ctx, a, ps["student"], work.ID, assignments.SubmitInput{TextContent: "Bài nháp", IdempotencyKey: "g08-rollback-00001"})
		if err == nil {
			t.Fatal("missing injection")
		}
		assignSvc.BeforeCommit = nil
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if err := tx.Table("student_lesson_completions").Where("lesson_id=?", lesson.ID).Count(&n).Error; err != nil {
				return err
			}
			if n != 0 {
				t.Fatal("partial completion")
			}
			return nil
		}))
		call(t, "POST", "/student/assignments/"+work.ID.String()+"/submissions", "student", map[string]any{"textContent": "Minh chứng đã nộp", "idempotencyKey": "g08-submit-0000001"}, 201, &submitted)
		var view map[string]any
		call(t, "GET", coursePath, "student", nil, 200, &view)
		if view["percent"] != 100.0 {
			t.Fatal(view)
		}
		call(t, "GET", "/teacher/assigned-classes/"+cl.ID.String()+"/subjects/"+sub.ID.String()+"/progress", "teacher", nil, 200, nil)
		call(t, "GET", "/teacher/assigned-classes/"+cl.ID.String()+"/subjects/"+sub.ID.String()+"/progress", "other", nil, 404, nil)
	})
	t.Run("source_mapping_blocks_compatibility_and_uses_returned_snapshot", func(t *testing.T) {
		var item gradebook.Item
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("source_id=?", work.ID).Take(&item).Error }))
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("gradebook_id=? AND slot_key='TX1'", book.ID).Delete(&gradebook.Mapping{}).Error
		}))
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+item.ID.String()+"/slot", "teacher", gradebook.SlotInput{SlotKey: g03ptr("TX1"), Reason: "Điểm từ bài tập"}, 201, nil)
		call(t, "PATCH", "/teacher/assignment-submissions/"+submitted.ID.String()+"/grade", "teacher", map[string]any{"score": 6.0, "feedback": "Nhận xét công khai", "reason": "Chấm bài", "revision": submitted.Revision}, 200, &submitted)
		call(t, "POST", "/teacher/assignment-submissions/"+submitted.ID.String()+"/return", "teacher", map[string]any{"revision": submitted.Revision}, 200, &submitted)
		call(t, "PATCH", "/teacher/assignment-submissions/"+submitted.ID.String()+"/grade", "teacher", map[string]any{"score": 7.0, "feedback": "Nháp điểm 7 bí mật", "reason": "Chấm lại", "revision": submitted.Revision}, 200, &submitted)
		w := call(t, "GET", "/gradebooks/students/me/internal-results", "student", nil, 200, nil)
		if bytes.Contains(w.Body.Bytes(), []byte("Nháp điểm 7 bí mật")) || !bytes.Contains(w.Body.Bytes(), []byte(`"score":6`)) {
			t.Fatal(w.Body)
		}
		reloadBook(t)
		before := snapshot(t)
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/records/bulk", "teacher", gradebook.RecordsInput{Revision: book.Revision, Records: []gradebook.RowInput{{StudentID: users["student"].ID, Marks: gradebook.Marks{Regular: []any{5.0, 6.0}, Midterm: 7.0, Final: 8.0}}}}, 409, nil)
		if snapshot(t) != before {
			t.Fatal("overwrote source")
		}
		call(t, "POST", "/teacher/assignment-submissions/"+submitted.ID.String()+"/return", "teacher", map[string]any{"revision": submitted.Revision}, 200, &submitted)
	})
	t.Run("progress_prior_revision_protection_and_exemptions", func(t *testing.T) {
		var extra assignments.Assignment
		call(t, "POST", "/teacher/lessons/"+lesson.ID.String()+"/assignments", "teacher", map[string]any{"title": "Yêu cầu mới", "termId": term.ID, "submissionType": "TEXT", "completionRule": "PASSED", "passingScore": 5}, 201, &extra)
		call(t, "PATCH", "/teacher/assignments/"+extra.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED", "revision": extra.Revision}, 200, &extra)
		w := call(t, "GET", coursePath, "student", nil, 200, nil)
		if !bytes.Contains(w.Body.Bytes(), []byte(`"protectedByPriorRevision":true`)) {
			t.Fatal(w.Body)
		}
		call(t, "PATCH", "/teacher/assignments/"+extra.ID.String()+"/recipients/"+users["student"].ID.String()+"/excuse", "teacher", map[string]any{"revision": 0, "excused": true, "reason": "Đã hoàn thành tương đương"}, 200, nil)
		call(t, "GET", "/student/lessons/"+lesson.ID.String()+"/progress/history", "student", nil, 200, nil)
	})
	t.Run("resource_access_is_evidence_page_open_is_not", func(t *testing.T) {
		var l content.Lesson
		var r content.Resource
		call(t, "POST", "/teacher/class-topics/"+topic.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài tài nguyên"}, 201, &l)
		call(t, "POST", "/teacher/lessons/"+l.ID.String()+"/resources", "teacher", map[string]any{"title": "Link bắt buộc", "type": "LINK", "linkUrl": "https://example.test/g08"}, 201, &r)
		for _, id := range []string{"lessons/" + l.ID.String(), "lesson-resources/" + r.ID.String()} {
			call(t, "PATCH", "/teacher/"+id+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
		}
		call(t, "GET", "/student/lessons/"+l.ID.String(), "student", nil, 200, nil)
		call(t, "GET", "/student/lessons/"+l.ID.String()+"/progress/history", "student", nil, 404, nil)
		call(t, "GET", "/student/lesson-resources/"+r.ID.String()+"/access", "late", nil, 404, nil)
		call(t, "GET", "/student/lesson-resources/"+r.ID.String()+"/access", "student", nil, 200, nil)
		call(t, "GET", "/student/lessons/"+l.ID.String()+"/progress/history", "student", nil, 200, nil)
	})
	t.Run("sc039_exam_makeup_single_official_slot_and_progress_obligation", func(t *testing.T) {
		var l content.Lesson
		call(t, "POST", "/teacher/class-topics/"+topic.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài thi và thi bù"}, 201, &l)
		call(t, "PATCH", "/teacher/lessons/"+l.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
		input := exams.Input{Title: "Đề G08 gốc", SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, LessonID: &l.ID, Questions: []exams.ItemInput{{QuestionID: bank.ID, Points: 10, Order: 0}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Minute), DurationMinutes: 1, AttemptsAllowed: 1, ExamVersionCount: 1, AnswerReleasePolicy: "NEVER"}}
		var original exams.Exam
		call(t, "POST", "/exams", "teacher", input, 201, &original)
		call(t, "POST", "/exams/"+original.ID.String()+"/publish", "teacher", nil, 201, &original)
		var source gradebook.Item
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("source_id=?", original.ID).Take(&source).Error }))
		// Free TX2, keeping source-to-slot uniqueness through the public command.
		var occupied gradebook.Mapping
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("gradebook_id=? AND slot_key='TX2'", book.ID).Take(&occupied).Error
		}))
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+occupied.GradeItemID.String()+"/slot", "teacher", gradebook.SlotInput{Reason: "Chọn nguồn thi"}, 201, nil)
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+source.ID.String()+"/slot", "teacher", gradebook.SlotInput{SlotKey: g03ptr("TX2"), Reason: "Nguồn kiểm tra"}, 201, nil)
		clock.Store(now.Add(2 * time.Minute).UnixMicro())
		childBank, err := qb.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: g03ptr("Câu thi bù độc lập"), Type: g03ptr("SINGLE_CHOICE"), Difficulty: g03ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &correct})
		must(t, err)
		input.Questions[0].QuestionID = childBank.ID
		input.Title = "Thi bù G08"
		input.Settings.StartsAt = now.Add(3 * time.Minute)
		input.Settings.EndsAt = now.Add(30 * time.Minute)
		input.Questions[0].Points = 8
		input.StudentIDs = []uuid.UUID{users["student"].ID}
		input.RequestKey = "g08-makeup-00001"
		input.Reason = "Thi bù được duyệt"
		var child exams.Exam
		call(t, "POST", "/exams/"+original.ID.String()+"/makeup", "teacher", input, 201, &child)
		call(t, "POST", "/exams/"+child.ID.String()+"/publish", "teacher", nil, 201, nil)
		clock.Store(now.Add(4 * time.Minute).UnixMicro())
		var attempt exams.Attempt
		call(t, "POST", "/exams/"+child.ID.String()+"/attempts", "student", map[string]any{}, 201, &attempt)
		call(t, "POST", "/exam-attempts/"+attempt.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: childBank.ID, SelectedOptionIDs: []string{"a"}}}}, 201, nil)
		call(t, "POST", "/exams/"+child.ID.String()+"/results/publish", "teacher", nil, 201, nil)
		w := call(t, "GET", "/gradebooks/students/me", "student", nil, 200, nil)
		if !bytes.Contains(w.Body.Bytes(), []byte(`"regular":[7,10]`)) {
			t.Fatal("family scale/mapping", w.Body)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if err := tx.Table("grade_items").Where("source_id IN ?", []uuid.UUID{original.ID, child.ID}).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				t.Fatal("duplicate family source", n)
			}
			return nil
		}))
		// Source hook must preserve completion even when the makeup starts after the root window.
		call(t, "GET", "/student/lessons/"+l.ID.String()+"/progress/history", "student", nil, 200, nil)
		clock.Store(time.Now().UTC().UnixMicro())
	})
	t.Run("parent_approved_read_then_revocation_takes_effect", func(t *testing.T) {
		_, err := ac.CreateSingleLink(ctx, a, ps["admin"], users["parent"].ID, users["student"].ID)
		must(t, err)
		// Admin-created links are approved by policy.
		call(t, "GET", "/gradebooks/students/"+users["student"].ID.String()+"/internal-results", "parent", nil, 200, nil)
		must(t, ac.ChangeLink(ctx, a, ps["admin"], users["parent"].ID, users["student"].ID, "REVOKED", academic.LinkMetadata{}))
		call(t, "GET", "/gradebooks/students/"+users["student"].ID.String(), "parent", nil, 403, nil)
	})
	t.Run("academic_closure_serializes_with_inflight_grade", func(t *testing.T) {
		// A separate un-mapped internal activity is enough to test grade mutation vs closure.
		entered, release := make(chan struct{}), make(chan struct{})
		gb.BeforeCommit = func(*gorm.DB, string) error { close(entered); <-release; return nil }
		result := make(chan error, 1)
		go func() {
			_, err := gb.SaveManual(ctx, a, ps["teacher"], book.ID, manual.ID, gradebook.ManualGradeInput{StudentID: users["student"].ID, EvaluationStatus: "GRADED", Score: g03ptr(12.0), Reason: "Barrier race"})
			result <- err
		}()
		select {
		case <-entered:
		case err := <-result:
			t.Fatalf("grade failed before barrier: %v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("grade barrier timed out")
		}
		closing := make(chan error, 1)
		go func() {
			_, err := (&academic.Service{Store: store, ClosureValidators: []academic.ClosureValidator{gradebook.ClosureValidator}}).SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("COMPLETED")}, false)
			closing <- err
		}()
		close(release)
		must(t, <-result)
		gb.BeforeCommit = nil
		if err := <-closing; err == nil || !strings.Contains(err.Error(), "Điểm") {
			t.Fatal("closed across unsettled grade", err)
		}
	})
	t.Run("passed_completion_requires_returned_score_and_graded_rule_uses_evidence", func(t *testing.T) {
		for _, rule := range []string{"PASSED", "GRADED"} {
			var l content.Lesson
			var assignment assignments.Assignment
			var at assignments.Attempt
			call(t, "POST", "/teacher/class-topics/"+topic.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài " + rule}, 201, &l)
			call(t, "PATCH", "/teacher/lessons/"+l.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
			call(t, "POST", "/teacher/lessons/"+l.ID.String()+"/assignments", "teacher", map[string]any{"title": "Điều kiện " + rule, "termId": term.ID, "submissionType": "TEXT", "completionRule": rule, "passingScore": 5}, 201, &assignment)
			call(t, "PATCH", "/teacher/assignments/"+assignment.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED", "revision": assignment.Revision}, 200, &assignment)
			call(t, "POST", "/student/assignments/"+assignment.ID.String()+"/submissions", "student", map[string]any{"textContent": "Minh chứng thực", "idempotencyKey": "g08-passing-" + rule + "-01"}, 201, &at)
			call(t, "GET", "/student/lessons/"+l.ID.String()+"/progress/history", "student", nil, 404, nil)
			call(t, "PATCH", "/teacher/assignment-submissions/"+at.ID.String()+"/grade", "teacher", map[string]any{"score": 8, "revision": at.Revision, "reason": "Kiểm tra minh chứng"}, 200, &at)
			expected := 404
			if rule == "GRADED" {
				expected = 200
			}
			call(t, "GET", "/student/lessons/"+l.ID.String()+"/progress/history", "student", nil, expected, nil)
			call(t, "POST", "/teacher/assignment-submissions/"+at.ID.String()+"/return", "teacher", map[string]any{"revision": at.Revision}, 200, &at)
			call(t, "GET", "/student/lessons/"+l.ID.String()+"/progress/history", "student", nil, 200, nil)
		}
	})
	t.Run("current_permission_and_teacher_scope_rechecked", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO user_permission_assignments(user_id) VALUES(?)", users["teacher"].ID).Error
		}))
		call(t, "GET", path, "teacher", nil, 403, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("DELETE FROM user_permission_assignments WHERE user_id=?", users["teacher"].ID).Error
		}))
		assignment, err := ac.SaveAssignment(ctx, a, ps["admin"], assignment.ID, academic.AssignmentInput{TeacherID: g03ptr(users["other"].ID)}, false)
		must(t, err)
		call(t, "GET", path, "teacher", nil, 404, nil)
		call(t, "GET", path, "other", nil, 200, nil)
		_, err = ac.SaveAssignment(ctx, a, ps["admin"], assignment.ID, academic.AssignmentInput{TeacherID: g03ptr(users["teacher"].ID)}, false)
		must(t, err)
	})
	t.Run("concurrent_bulk_cas_and_append_only_completion_audit", func(t *testing.T) {
		var cb gradebook.Book
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("class_id=? AND assessment_mode='COMMENT'", cl.ID).Take(&cb).Error
		}))
		in := gradebook.RecordsInput{Revision: cb.Revision, Records: []gradebook.RowInput{{StudentID: users["student"].ID, Marks: gradebook.Marks{Regular: []any{"PASS", "PASS"}, Midterm: "PASS", Final: "PASS"}}}}
		results := make(chan error, 2)
		start := make(chan struct{})
		for range 2 {
			go func() { <-start; _, err := gb.SaveRecords(ctx, a, ps["teacher"], cb.ID, in, false); results <- err }()
		}
		close(start)
		success, conflict := 0, 0
		for range 2 {
			err := <-results
			var business *academic.Error
			if err == nil {
				success++
			} else if errors.As(err, &business) && business.Status == 409 {
				conflict++
			} else {
				t.Fatal(err)
			}
		}
		if success != 1 || conflict != 1 {
			t.Fatal(success, conflict)
		}
		for _, table := range []string{"student_lesson_completions", "progress_audits"} {
			if err := store.Within(ctx, a, func(tx *gorm.DB) error {
				return tx.Exec("DELETE FROM "+table+" WHERE student_id=?", users["student"].ID).Error
			}); err == nil {
				t.Fatal("mutable history", table)
			}
		}
	})
	t.Run("tenant_boundary_parent_revoke_permission_and_large_page", func(t *testing.T) {
		if w := request("GET", path, "admin", nil, b); w.Code != 401 {
			t.Fatal("tenant", w.Code)
		}
		call(t, "GET", "/gradebooks/students/me/internal-results?page=9223372036854775807", "student", nil, 200, nil)
		call(t, "GET", coursePath, "late", nil, 404, nil)
		call(t, "GET", "/student/lessons/"+empty.ID.String()+"/progress/history", "late", nil, 404, nil)
		call(t, "POST", "/student/lessons/"+empty.ID.String()+"/complete", "teacher", map[string]any{}, 403, nil)
	})
	t.Run("closure_checklist_identifies_pending_grades", func(t *testing.T) {
		call(t, "POST", "/gradebooks/"+book.ID.String()+"/items/"+manual.ID.String()+"/grades", "teacher", gradebook.ManualGradeInput{StudentID: users["student"].ID, EvaluationStatus: "GRADED", Score: g03ptr(14.0), Reason: "Điểm cần duyệt"}, 201, nil)
		w := call(t, "GET", "/terms/"+term.ID.String()+"/closure-checklist?target=LOCKED", "admin", nil, 200, nil)
		if !bytes.Contains(w.Body.Bytes(), []byte("GRADE_DRAFTS")) || !bytes.Contains(w.Body.Bytes(), []byte(manual.ID.String())) {
			t.Fatal(w.Body)
		}
		call(t, "PATCH", "/terms/"+term.ID.String(), "admin", map[string]any{"status": "COMPLETED"}, 409, nil)
	})
	t.Run("withdrawal_retains_completion_history_and_denies_new_course", func(t *testing.T) {
		_, err := ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, true)
		must(t, err)
		call(t, "GET", coursePath, "student", nil, 404, nil)
		call(t, "GET", "/student/lessons/"+lesson.ID.String()+"/progress/history", "student", nil, 200, nil)
		call(t, "GET", "/gradebooks/students/me/internal-results", "student", nil, 200, nil)
		workbook := template(t)
		result := preview(t, workbook, 201)
		if result["totalRows"] != 0.0 || len(result["errors"].([]any)) != 0 {
			t.Fatal("withdrawn student in import template", result)
		}
		_, err = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
		must(t, err)
		w := call(t, "GET", coursePath, "student", nil, 200, nil)
		if bytes.Contains(w.Body.Bytes(), []byte(`"type":"ASSIGNMENT"`)) {
			t.Fatal("old audience assigned after rejoin", w.Body)
		}
	})
	t.Run("locked_term_all_gradebook_writers_and_readonly_progress", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&term).Updates(map[string]any{"status": "LOCKED", "is_active": false}).Error
		}))
		endpoint := "/gradebooks/" + book.ID.String()
		call(t, "PATCH", "/teacher/assignments/"+work.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "ARCHIVED", "revision": work.Revision}, 409, nil)
		preview(t, template(t), 409)
		call(t, "POST", endpoint+"/items/manual", "teacher", gradebook.ManualInput{Title: "Bị khóa", MaxScore: 10}, 409, nil)
		call(t, "POST", endpoint+"/items/"+manual.ID.String()+"/grades", "teacher", gradebook.ManualGradeInput{StudentID: users["student"].ID, EvaluationStatus: "GRADED", Score: g03ptr(1.0), Reason: "Bị khóa"}, 409, nil)
		call(t, "POST", endpoint+"/items/"+manual.ID.String()+"/slot", "teacher", gradebook.SlotInput{Reason: "Bị khóa"}, 409, nil)
		reloadBook(t)
		call(t, "POST", endpoint+"/records", "teacher", gradebook.RecordInput{Revision: book.Revision, RowInput: gradebook.RowInput{StudentID: users["student"].ID, Marks: gradebook.Marks{Regular: []any{nil, nil}}}}, 409, nil)
		call(t, "POST", "/student/lessons/"+empty.ID.String()+"/complete", "student", map[string]any{}, 409, nil)
		call(t, "GET", coursePath, "student", nil, 200, nil)
		call(t, "GET", "/gradebooks/students/me", "student", nil, 200, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			if e := tx.Model(&year).Updates(map[string]any{"status": "COMPLETED", "is_active": false}).Error; e != nil {
				return e
			}
			return tx.Model(&term).Updates(map[string]any{"status": "ACTIVE", "is_active": true}).Error
		}))
		call(t, "POST", endpoint+"/items/"+manual.ID.String()+"/grades", "teacher", gradebook.ManualGradeInput{StudentID: users["student"].ID, EvaluationStatus: "GRADED", Score: g03ptr(1.0), Reason: "Năm học đã chốt"}, 409, nil)
		call(t, "GET", "/student/lessons/"+empty.ID.String()+"/progress/history", "student", nil, 200, nil)
	})
}
