package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/EStude-IUH/estude-backend/migrations"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"io/fs"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDualGradebooks(t *testing.T) {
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

	gb := &gradebook.Service{Store: store}
	router := (&httpapi.Server{Config: cfg, DB: runtime, Redis: cache, Tenants: store, Identity: auth, Academic: ac, Gradebook: gb}).Router()
	request := func(method, path, actor string, body any, want int, out any) {
		t.Helper()
		data, err := json.Marshal(body)
		must(t, err)
		r := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, bytes.NewReader(data))
		r.Host = strings.ToLower(ps[actor].User.Role) + "." + tenant.Slug + ".localhost"
		r.RemoteAddr = "192.0.2.25:3000"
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
	course, e := ac.CreateCourse(ctx, tenant, ps["admin"], academic.CourseInput{TermID: term.ID, PrimaryClassID: cl.ID, SubjectID: sub.ID, SectionKey: "DUAL", EnrollmentMode: "CLASS_ROSTER"})
	must(t, e)
	base := "/course-offerings/" + course.ID.String()
	request("POST", base+"/teachers", "admin", map[string]any{"teacherId": users["teacher1"].ID, "role": "PRIMARY_TEACHER"}, 200, nil)
	request("POST", base+"/open", "admin", nil, 200, nil)
	scope := gradebook.Scope{ClassID: cl.ID, SubjectID: sub.ID, TermID: term.ID}
	policy := gradebook.Policy{ResultMode: "DUAL", AssessmentMode: "NUMERIC", RegularColumns: 3, RegularWeight: 2, MidtermWeight: 3, FinalWeight: 4, AnnualPeriods: 35}
	var book gradebook.Book
	configure := gradebook.ConfigureInput{CourseOfferingID: &course.ID, Scope: scope, Policy: policy}
	request("POST", "/gradebooks/configure", "admin", configure, 201, &book)
	bookPath := "/gradebooks/" + book.ID.String()
	var item gradebook.Item
	request("POST", bookPath+"/items/manual", "teacher1", gradebook.ManualInput{Title: "Ôn luyện độc lập", MaxScore: 20, AssessmentPurpose: "REGULAR"}, 201, &item)
	score := gradebook.ManualGradeInput{StudentID: users["student1"].ID, EvaluationStatus: "GRADED", Score: g03ptr(16.0), Publish: true, Reason: "Chấm ôn luyện"}
	request("POST", bookPath+"/items/"+item.ID.String()+"/grades", "teacher1", score, 201, nil)
	viewPath := "/gradebooks?classId=" + cl.ID.String() + "&subjectId=" + sub.ID.String() + "&termId=" + term.ID.String() + "&courseOfferingId=" + course.ID.String()
	var view struct {
		Book     gradebook.Book
		Students []struct {
			ID     uuid.UUID
			Record struct {
				Marks   gradebook.Marks
				Comment string
			}
			HasDraft, HasPublished bool
			InternalGroups         []struct {
				Average     *float64
				ScoredCount int
			}
		}
	}
	refresh := func() { t.Helper(); request("GET", viewPath, "teacher1", nil, 200, &view); book = view.Book }
	refresh()
	// Activities must not lock the separate academic plan.
	configure.Revision = book.Revision
	configure.RegularWeight = 2.5
	request("POST", "/gradebooks/configure", "admin", configure, 201, &book)
	configure.Revision = book.Revision
	configure.RegularWeight = 2
	request("POST", "/gradebooks/configure", "admin", configure, 201, &book)
	row := gradebook.RowInput{StudentID: users["student1"].ID, Marks: gradebook.Marks{Regular: []any{8.0, 0.0, 10.0}, Midterm: 6.0, Final: 9.0}, Comment: "Nhận xét bí mật nháp"}
	save := func() {
		t.Helper()
		request("POST", bookPath+"/records", "teacher1", gradebook.RecordInput{RowInput: row, Revision: book.Revision, Publish: g03ptr(false)}, 201, nil)
		refresh()
	}
	save()
	if !view.Students[0].HasDraft && !view.Students[1].HasDraft {
		t.Fatal("no publication draft flag")
	}
	type semester struct {
		Marks   gradebook.Marks
		Comment string
		Outcome gradebook.Outcome
	}
	report := func(actor string) semester {
		t.Helper()
		path := "/gradebooks/students/me"
		if actor == "parent1" {
			path = "/gradebooks/students/" + users["student1"].ID.String()
		}
		var out struct {
			Results []struct {
				Subjects []struct{ Semesters []semester }
			}
		}
		request("GET", path, actor, nil, 200, &out)
		for _, r := range out.Results {
			for _, s := range r.Subjects {
				for _, p := range s.Semesters {
					return p
				}
			}
		}
		t.Fatal("no academic report")
		return semester{}
	}
	r := report("student1")
	if r.Marks.Regular[0] != nil || r.Outcome.Complete || r.Comment != "" {
		t.Fatalf("draft leaked: %+v", r)
	}
	assertInternal := func(want float64) {
		t.Helper()
		var out struct {
			Items []struct{ NormalizedScore *float64 }
			Rows  []struct {
				Groups []struct {
					Average     *float64
					ScoredCount int
				}
			}
		}
		request("GET", "/gradebooks/students/me/internal-results", "student1", nil, 200, &out)
		if len(out.Items) != 1 || out.Items[0].NormalizedScore == nil || *out.Items[0].NormalizedScore != want {
			t.Fatalf("academic marks contaminated self-study: %+v", out)
		}
	}
	assertInternal(8)
	publish := func() {
		t.Helper()
		request("POST", bookPath+"/records/publish", "teacher1", gradebook.PublishRecordsInput{Revision: book.Revision, StudentIDs: []uuid.UUID{users["student1"].ID}}, 200, nil)
		refresh()
	}
	publish()
	r = report("student1")
	if r.Outcome.Average == nil || *r.Outcome.Average != 6.9 || r.Marks.Regular[1] != 0.0 || r.Comment != row.Comment {
		t.Fatalf("wrong weights/zero/publication: %+v", r)
	}
	_, e = ac.CreateSingleLink(ctx, tenant, ps["admin"], users["parent1"].ID, users["student1"].ID)
	must(t, e)
	if r := report("parent1"); r.Outcome.Average == nil || *r.Outcome.Average != 6.9 {
		t.Fatal(r)
	}
	row.Marks.Regular[0] = 9.0
	row.Comment = "Nhận xét sửa chưa công bố"
	save()
	r = report("student1")
	if r.Marks.Regular[0] != 8.0 || r.Comment == row.Comment {
		t.Fatal("draft correction leaked", r)
	}
	adopt := gradebook.AdoptInput{Revision: book.Revision, GradeItemID: item.ID, SlotKey: "TX2", Reason: "Dùng kết quả ôn luyện cho thường kỳ"}
	for _, actor := range []string{"student1", "parent1"} {
		request("POST", bookPath+"/adopt-self-study", actor, adopt, 403, nil)
	}
	request("POST", bookPath+"/adopt-self-study", "teacher3", adopt, 404, nil)
	invalid := adopt
	invalid.SlotKey = "GK"
	request("POST", bookPath+"/adopt-self-study", "teacher1", invalid, 400, nil)
	request("POST", bookPath+"/adopt-self-study", "teacher1", adopt, 200, nil)
	request("POST", bookPath+"/adopt-self-study", "teacher1", adopt, 409, nil)
	refresh()
	for _, s := range view.Students {
		if s.ID == row.StudentID && s.Record.Marks.Regular[1] != 8.0 {
			t.Fatal("source not normalized to10", s)
		}
	}
	score.Score = g03ptr(14.0)
	request("POST", bookPath+"/items/"+item.ID.String()+"/grades", "teacher1", score, 201, nil)
	refresh()
	assertInternal(7)
	for _, s := range view.Students {
		if s.ID == row.StudentID && s.Record.Marks.Regular[1] != 8.0 {
			t.Fatal("academic snapshot changed with source", s)
		}
	}
	publish()
	r = report("student1")
	if r.Marks.Regular[0] != 9.0 || r.Marks.Regular[1] != 8.0 || r.Outcome.Average == nil || *r.Outcome.Average != 8.3 {
		t.Fatalf("bad adopted publication %+v", r)
	}
	configure.Revision = book.Revision
	configure.RegularColumns = 2
	request("POST", "/gradebooks/configure", "admin", configure, 409, nil)
	configure.RegularColumns = 3
	configure.RegularWeight = -1
	request("POST", "/gradebooks/configure", "admin", configure, 400, nil)
	// Neither another tenant nor a revoked parent may read/change this book.
	_, e = gb.PublishRecords(ctx, other, ps["teacher1"], book.ID, gradebook.PublishRecordsInput{Revision: book.Revision, StudentIDs: []uuid.UUID{row.StudentID}})
	if e == nil {
		t.Fatal("cross-tenant publication succeeded")
	}
	must(t, ac.ChangeLink(ctx, tenant, ps["admin"], users["parent1"].ID, row.StudentID, "REVOKED", academic.LinkMetadata{}))
	request("GET", "/gradebooks/students/"+row.StudentID.String(), "parent1", nil, 403, nil)
	t.Run("upgrade_preserves_published_sources_as_independent_academic_marks", func(t *testing.T) {
		schema := "dual_upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		must(t, owner.Transaction(func(tx *gorm.DB) error {
			if e := tx.Exec(`CREATE SCHEMA "` + schema + `"`).Error; e != nil {
				return e
			}
			if e := tx.Exec(`SELECT set_config('search_path',?,true)`, `"`+schema+`",pg_catalog,pg_temp`).Error; e != nil {
				return e
			}
			paths, e := fs.Glob(migrations.Files, "tenant/*.sql")
			if e != nil {
				return e
			}
			for _, path := range paths {
				if path >= "tenant/020_" {
					continue
				}
				body, e := migrations.Files.ReadFile(path)
				if e != nil {
					return e
				}
				if e = tx.Exec(string(body)).Error; e != nil {
					return fmt.Errorf("%s: %w", path, e)
				}
			}
			for _, table := range []string{"users", "academic_years", "terms", "subjects", "school_classes", "course_offerings", "gradebooks", "grade_items", "student_grades", "grade_slot_mappings", "gradebook_student_comments"} {
				var columns []string
				if e = tx.Raw(`SELECT column_name FROM information_schema.columns WHERE table_schema=? AND table_name=? ORDER BY ordinal_position`, schema, table).Scan(&columns).Error; e != nil {
					return e
				}
				names := strings.Join(columns, ",")
				selected := names
				if table == "gradebooks" {
					selected = strings.ReplaceAll(selected, "result_mode", "'LEGACY'")
				}
				if e = tx.Exec(`INSERT INTO "` + schema + `".` + table + ` (` + names + `) SELECT ` + selected + ` FROM "` + tenant.SchemaName + `".` + table).Error; e != nil {
					return fmt.Errorf("copy %s: %w", table, e)
				}
			}
			// A source has published 14/20 and a later 18/20 draft. Only the
			// published 7/10 may be copied into the independent academic slot.
			sourceID := uuid.New()
			if e = tx.Exec(`UPDATE grade_items SET source_type='EXAM',source_id=?,source_key='EXAM:'||?::text WHERE id=?`, sourceID, sourceID, item.ID).Error; e != nil {
				return e
			}
			if e = tx.Exec(`UPDATE student_grades SET raw_score=18,publication_status='DRAFT' WHERE grade_item_id=?`, item.ID).Error; e != nil {
				return e
			}
			if e = tx.Exec(`UPDATE grade_slot_mappings SET grade_item_id=? WHERE gradebook_id=? AND slot_key='TX1'`, item.ID, book.ID).Error; e != nil {
				return e
			}
			body, e := migrations.Files.ReadFile("tenant/020_dual_gradebooks.sql")
			if e != nil {
				return e
			}
			if e = tx.Exec(string(body)).Error; e != nil {
				return e
			}
			var copied struct {
				RawScore, PublishedRawScore, MaxScoreSnapshot float64
				SourceType, ResultChannel                     string
			}
			if e = tx.Table("grade_slot_mappings m").Select("g.raw_score,g.published_raw_score,g.max_score_snapshot,i.source_type,i.result_channel").Joins("JOIN grade_items i ON i.id=m.grade_item_id").Joins("JOIN student_grades g ON g.grade_item_id=i.id").Where("m.gradebook_id=? AND m.slot_key='TX1' AND g.student_id=?", book.ID, row.StudentID).Take(&copied).Error; e != nil {
				return e
			}
			if copied.RawScore != 7 || copied.PublishedRawScore != 7 || copied.MaxScoreSnapshot != 10 || copied.SourceType != "MANUAL" || copied.ResultChannel != "OFFICIAL" {
				return fmt.Errorf("bad academic migration copy: %+v", copied)
			}
			var original gradebook.Item
			if e = tx.Where("id=?", item.ID).Take(&original).Error; e != nil {
				return e
			}
			if original.ResultChannel != "INTERNAL" {
				return fmt.Errorf("source lost independence: %+v", original)
			}
			return tx.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error
		}))
	})

}
