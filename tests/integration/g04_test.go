package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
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

type g04BlockedRead struct {
	storage.Backend
	entered chan struct{}
	release chan struct{}
}

func (b *g04BlockedRead) Read(ctx context.Context, key string) (io.ReadCloser, error) {
	close(b.entered)
	select {
	case <-b.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return b.Backend.Read(ctx, key)
}
func TestG04Content(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g04.sh")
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
	a := provision(t, owner, "g04-a-"+uuid.NewString()[:8], "G04 A")
	b := provision(t, owner, "g04-b-"+uuid.NewString()[:8], "G04 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g04-jwt-", 5), JWTIssuer: "g04", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT", "outsider": "STUDENT", "parent": "PARENT"} {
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
	for _, name := range []string{"admin", "teacher", "other", "student", "outsider", "parent"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "g04", "127.0.0.1")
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
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G04 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G04-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G04-10A1"), Name: g03ptr("Lớp G04")}, false)
	must(t, e)
	_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
	must(t, e)
	assignment, e := ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	svc := &content.Service{Store: store, Storage: files}
	router := (&httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Academic: ac, Storage: files, Content: svc}).Router()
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
	cp := "/teacher/assigned-classes/" + cl.ID.String()
	var top content.Topic
	var l content.Lesson
	var r content.Resource
	var upload content.Upload
	t.Run("draft_tree_scope_and_strict_contract", func(t *testing.T) {
		call(t, "POST", cp+"/topics", "teacher", map[string]any{"subjectId": sub.ID, "name": "Chương G04"}, 201, &top)
		if top.Status != "DRAFT" || top.TeacherID != users["teacher"].ID {
			t.Fatal("wrong initial draft")
		}
		call(t, "POST", "/teacher/class-topics/"+top.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài đầu"}, 201, &l)
		call(t, "POST", "/teacher/lessons/"+l.ID.String()+"/resources", "teacher", map[string]any{"title": "Liên kết học tập", "type": "LINK", "linkUrl": "https://example.test/lesson"}, 201, &r)
		call(t, "GET", cp+"/topics", "other", nil, 404, nil)
		call(t, "GET", "/teacher/class-topics/"+top.ID.String()+"/preview", "parent", nil, 403, nil)
		call(t, "GET", "/student/lessons/"+l.ID.String(), "student", nil, 404, nil)
		call(t, "PATCH", "/teacher/class-topics/"+top.ID.String(), "teacher", map[string]any{"teacherId": users["other"].ID}, 400, nil)
		call(t, "PATCH", "/teacher/lessons/"+l.ID.String(), "teacher", map[string]any{"title": "Bài cập nhật", "content": "Nội dung bài học"}, 200, nil)
		call(t, "PATCH", "/teacher/lesson-resources/"+r.ID.String(), "teacher", map[string]any{"title": "Nguồn tham khảo", "requiredForCompletion": false}, 200, nil)
		call(t, "GET", "/student/courses", "student", nil, 200, nil)
		call(t, "GET", "/student/courses/"+cl.ID.String()+"/"+sub.ID.String(), "outsider", nil, 404, nil)
		if w := request("GET", "/teacher/class-topics/"+top.ID.String()+"/preview", "teacher", nil, b); w.Code != 401 {
			t.Fatalf("cross tenant token: %d", w.Code)
		}
	})
	t.Run("publication_chain_windows_and_retained_history", func(t *testing.T) {
		for _, path := range []string{"class-topics/" + top.ID.String(), "lessons/" + l.ID.String(), "lesson-resources/" + r.ID.String()} {
			call(t, "PATCH", "/teacher/"+path+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
		}
		call(t, "GET", "/student/lessons/"+l.ID.String(), "student", nil, 200, nil)
		call(t, "GET", "/student/lesson-resources/"+r.ID.String()+"/access", "student", nil, 200, nil)
		call(t, "GET", "/teacher/lesson-resources/"+r.ID.String()+"/access", "teacher", nil, 200, nil)
		for _, path := range []string{"class-topics/" + top.ID.String(), "lessons/" + l.ID.String(), "lesson-resources/" + r.ID.String()} {
			call(t, "PATCH", "/teacher/"+path+"/lifecycle", "teacher", map[string]any{"status": "DRAFT"}, 200, nil)
			call(t, "DELETE", "/teacher/"+path, "teacher", nil, 409, nil)
			call(t, "PATCH", "/teacher/"+path+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
		}
		future := time.Now().Add(time.Hour).Format(time.RFC3339)
		call(t, "PATCH", "/teacher/class-topics/"+top.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED", "availableFrom": future}, 200, nil)
		call(t, "GET", "/student/lessons/"+l.ID.String(), "student", nil, 404, nil)
		call(t, "PATCH", "/teacher/class-topics/"+top.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED", "availableFrom": nil}, 200, nil)
		call(t, "PATCH", "/teacher/lessons/"+l.ID.String(), "teacher", map[string]any{"availableFrom": future, "availableUntil": time.Now().Format(time.RFC3339)}, 400, nil)
		var course map[string]any
		call(t, "GET", "/student/courses/"+cl.ID.String()+"/"+sub.ID.String(), "student", nil, 200, &course)
		if course["enrollment"] == nil {
			t.Fatal("missing enrollment contract")
		}
	})
	t.Run("exact_sibling_order_and_concurrent_writers", func(t *testing.T) {
		var second content.Lesson
		call(t, "POST", "/teacher/class-topics/"+top.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài thứ hai", "sortOrder": 0}, 201, &second)
		path := "/teacher/class-topics/" + top.ID.String() + "/lessons/reorder"
		call(t, "POST", path, "teacher", map[string]any{"ids": []uuid.UUID{l.ID, l.ID}}, 409, nil)
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for _, ids := range [][]uuid.UUID{{l.ID, second.ID}, {second.ID, l.ID}} {
			wg.Add(1)
			go func(ids []uuid.UUID) {
				defer wg.Done()
				_, e := svc.Reorder(ctx, a, ps["teacher"], "lesson", top.ID, uuid.Nil, ids)
				errs <- e
			}(ids)
		}
		wg.Wait()
		close(errs)
		for e := range errs {
			must(t, e)
		}
		call(t, "POST", path, "teacher", map[string]any{"ids": []uuid.UUID{second.ID, l.ID}}, 201, nil)
		call(t, "POST", cp+"/subjects/"+sub.ID.String()+"/topics/reorder", "teacher", map[string]any{"ids": []uuid.UUID{top.ID}}, 201, nil)
		call(t, "POST", "/teacher/lessons/"+l.ID.String()+"/resources/reorder", "teacher", map[string]any{"ids": []uuid.UUID{r.ID}}, 201, nil)
		call(t, "GET", "/teacher/class-topics/"+top.ID.String()+"/lessons", "teacher", nil, 200, nil)
		call(t, "DELETE", "/teacher/lessons/"+second.ID.String(), "teacher", nil, 200, nil)
	})
	put := func(t *testing.T, u string, data []byte) {
		t.Helper()
		req, e := http.NewRequest("PUT", u, bytes.NewReader(data))
		must(t, e)
		req.Header.Set("Content-Type", "application/pdf")
		res, e := http.DefaultClient.Do(req)
		must(t, e)
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("signed PUT: %d", res.StatusCode)
		}
	}
	pdf := []byte("%PDF-1.7\nG04 isolated private fixture\n%%EOF")
	t.Run("signed_upload_verification_immutable_seal_and_no_generic_bypass", func(t *testing.T) {
		call(t, "POST", "/teacher/lessons/"+l.ID.String()+"/materials/upload-url", "teacher", map[string]any{"fileName": "g04.pdf", "contentType": "application/pdf", "fileSize": len(pdf)}, 201, &upload)
		put(t, upload.UploadURL, pdf)
		call(t, "POST", "/teacher/materials/"+upload.Material.ID.String()+"/confirm", "teacher", nil, 201, &upload.Material)
		call(t, "POST", "/teacher/materials/"+upload.Material.ID.String()+"/confirm", "teacher", nil, 201, nil)
		var ac content.Access
		call(t, "GET", "/teacher/materials/"+upload.Material.ID.String()+"/download-url", "teacher", nil, 200, &ac)
		res, e := http.Get(ac.URL)
		must(t, e)
		data, e := io.ReadAll(res.Body)
		res.Body.Close()
		must(t, e)
		if !bytes.Equal(data, pdf) {
			t.Fatal("sealed bytes differ")
		}
		put(t, upload.UploadURL, bytes.Repeat([]byte("x"), len(pdf)))
		res, e = http.Get(ac.URL)
		must(t, e)
		data, e = io.ReadAll(res.Body)
		res.Body.Close()
		must(t, e)
		if !bytes.Equal(data, pdf) {
			t.Fatal("staging overwrite changed sealed object")
		}
		var obj storage.Object
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("original_name='g04.pdf' AND purpose='CONTENT'").Take(&obj).Error
		}))
		if _, e = files.Download(ctx, a, users["teacher"].ID, obj.ID); e == nil {
			t.Fatal("generic download bypass")
		}
		if _, e = files.Confirm(ctx, a, users["teacher"].ID, obj.ID); e == nil {
			t.Fatal("generic confirm bypass")
		}
		call(t, "GET", "/student/materials/"+upload.Material.ID.String()+"/preview-url", "student", nil, 404, nil)
		call(t, "PATCH", "/teacher/lesson-resources/"+upload.Resource.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
		for _, path := range []string{"preview-url", "download-url"} {
			call(t, "GET", "/student/materials/"+upload.Material.ID.String()+"/"+path, "student", nil, 200, nil)
			call(t, "GET", "/teacher/materials/"+upload.Material.ID.String()+"/"+path, "teacher", nil, 200, nil)
		}
		call(t, "GET", "/student/lesson-resources/"+upload.Resource.ID.String()+"/access", "outsider", nil, 404, nil)
	})
	t.Run("invalid_bytes_pending_visibility_and_upload_limits", func(t *testing.T) {
		for _, in := range []map[string]any{{"fileName": "../../bad.pdf", "contentType": "application/pdf", "fileSize": 10}, {"fileName": "bad.pdf", "contentType": "image/png", "fileSize": 10}, {"fileName": "big.pdf", "contentType": "application/pdf", "fileSize": 50<<20 + 1}} {
			call(t, "POST", "/teacher/material-library/upload-url", "teacher", in, 400, nil)
		}
		var bad content.Upload
		call(t, "POST", "/teacher/class-topics/"+top.ID.String()+"/materials/upload-url", "teacher", map[string]any{"fileName": "bad.pdf", "contentType": "application/pdf", "fileSize": 10}, 201, &bad)
		put(t, bad.UploadURL, []byte("not a pdf!"))
		call(t, "POST", "/teacher/materials/"+bad.Material.ID.String()+"/confirm", "teacher", nil, 400, nil)
		call(t, "PATCH", "/teacher/lesson-resources/"+bad.Resource.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 409, nil)
		call(t, "DELETE", "/teacher/lesson-resources/"+bad.Resource.ID.String(), "teacher", nil, 200, nil)
	})
	t.Run("reusable_library_atomic_assign_dedupe_and_archive", func(t *testing.T) {
		var library []content.LibraryMaterial
		call(t, "GET", "/teacher/material-library", "teacher", nil, 200, &library)
		if len(library) != 1 {
			t.Fatalf("library %d", len(library))
		}
		in := content.AssignInput{MaterialIDs: []uuid.UUID{upload.Material.ID}, Targets: []content.Target{{ClassID: cl.ID, SubjectID: sub.ID, TopicName: "Tài liệu tái sử dụng"}}}
		var assigned content.AssignResult
		call(t, "POST", "/teacher/material-library/assign", "teacher", in, 201, &assigned)
		if assigned.AssignedCount != 1 {
			t.Fatal(assigned)
		}
		call(t, "POST", "/teacher/material-library/assign", "teacher", in, 201, &assigned)
		if assigned.AssignedCount != 0 || assigned.SkippedCount != 1 {
			t.Fatal(assigned)
		}
		in.Targets = append(in.Targets, content.Target{ClassID: uuid.New(), SubjectID: sub.ID, TopicName: "rollback"})
		call(t, "POST", "/teacher/material-library/assign", "teacher", in, 404, nil)
		call(t, "DELETE", "/teacher/materials/"+upload.Material.ID.String(), "teacher", nil, 409, nil)
		call(t, "DELETE", "/teacher/class-topics/"+top.ID.String()+"/materials/"+upload.Material.ID.String(), "teacher", nil, 200, nil)
		call(t, "GET", "/student/materials/"+upload.Material.ID.String()+"/preview-url", "student", nil, 404, nil)
	})
	t.Run("show_selected_resource_never_publishes_unrelated_content", func(t *testing.T) {
		call(t, "POST", "/teacher/lesson-resources/"+upload.Resource.ID.String()+"/show-to-students", "teacher", nil, 409, nil)
		var top2 content.Topic
		call(t, "POST", cp+"/topics", "teacher", map[string]any{"name": "Chia sẻ riêng", "subjectId": sub.ID}, 201, &top2)
		var up content.Upload
		call(t, "POST", "/teacher/class-topics/"+top2.ID.String()+"/materials/upload-url", "teacher", map[string]any{"fileName": "share.pdf", "contentType": "application/pdf", "fileSize": len(pdf)}, 201, &up)
		put(t, up.UploadURL, pdf)
		call(t, "POST", "/teacher/materials/"+up.Material.ID.String()+"/confirm", "teacher", nil, 201, nil)
		call(t, "POST", "/teacher/lesson-resources/"+up.Resource.ID.String()+"/show-to-students", "teacher", nil, 201, nil)
		call(t, "GET", "/student/lesson-resources/"+up.Resource.ID.String()+"/access", "student", nil, 200, nil)
		call(t, "PATCH", "/teacher/class-topics/"+top2.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "ARCHIVED"}, 200, nil)
		call(t, "GET", "/student/lesson-resources/"+up.Resource.ID.String()+"/access", "student", nil, 404, nil)
		call(t, "POST", "/teacher/lesson-resources/"+up.Resource.ID.String()+"/show-to-students", "teacher", nil, 409, nil)
	})
	t.Run("catalog_topics_and_never_published_soft_delete", func(t *testing.T) {
		call(t, "POST", "/topics", "teacher", map[string]any{"name": "Ngân hàng", "subjectId": sub.ID}, 403, nil)
		call(t, "POST", "/topics", "admin", map[string]any{"name": "Ngân hàng", "subjectId": sub.ID}, 201, nil)
		call(t, "GET", "/topics?subjectId="+sub.ID.String(), "student", nil, 200, nil)
		var draft content.Topic
		call(t, "POST", cp+"/topics", "teacher", map[string]any{"name": "Chủ đề xóa", "subjectId": sub.ID}, 201, &draft)
		call(t, "PATCH", "/teacher/class-topics/"+draft.ID.String(), "teacher", map[string]any{"description": "Bản nháp"}, 200, nil)
		call(t, "DELETE", "/teacher/class-topics/"+draft.ID.String(), "teacher", nil, 200, nil)
		call(t, "POST", cp+"/topics", "teacher", map[string]any{"name": "Chủ đề xóa", "subjectId": sub.ID}, 409, nil)
		var up content.Upload
		call(t, "POST", "/teacher/material-library/upload-url", "teacher", map[string]any{"fileName": "unused.pdf", "contentType": "application/pdf", "fileSize": len(pdf)}, 201, &up)
		put(t, up.UploadURL, pdf)
		call(t, "POST", "/teacher/materials/"+up.Material.ID.String()+"/confirm", "teacher", nil, 201, nil)
		call(t, "DELETE", "/teacher/materials/"+up.Material.ID.String(), "teacher", nil, 200, nil)
	})
	t.Run("activity_guards_and_transactional_outbox_inbox", func(t *testing.T) {
		guard := &content.Service{Store: store, Storage: files, ActivityGuards: []content.ActivityGuard{func(*gorm.DB, []uuid.UUID, string) error {
			return &content.Error{Status: 409, Message: "activity open"}
		}}}
		if _, e := guard.Mutate(ctx, a, ps["teacher"], "topic", "lifecycle", top.ID, content.Input{Status: "ARCHIVED"}); e == nil {
			t.Fatal("activity guard skipped")
		}
		var ev jobs.Event
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("event_type=?", content.Changed).First(&ev).Error }))
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return content.HandleChanged(ctx, tx, ev) }))
		var n int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("content_resource_accesses").Where("student_id=?", users["student"].ID).Count(&n).Error
		}))
		if n < 2 {
			t.Fatal("successful access not observed")
		}
	})

	t.Run("checksum_mismatch_and_expired_orphan_cleanup", func(t *testing.T) {
		var bad content.Upload
		call(t, "POST", "/teacher/material-library/upload-url", "teacher", map[string]any{"fileName": "checksum.pdf", "contentType": "application/pdf", "fileSize": len(pdf), "sha256": strings.Repeat("1", 64)}, 201, &bad)
		put(t, bad.UploadURL, pdf)
		call(t, "POST", "/teacher/materials/"+bad.Material.ID.String()+"/confirm", "teacher", nil, 400, nil)
		var object storage.Object
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("original_name='checksum.pdf'").Take(&object).Error }))
		must(t, owner.Exec(`UPDATE "`+a.SchemaName+`".private_objects SET expires_at=now()-interval '1 minute' WHERE id=?`, object.ID).Error)
		_, e := files.Cleanup(ctx, a)
		must(t, e)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.First(&object, "id=?", object.ID).Error }))
		if object.Status != "EXPIRED" {
			t.Fatal("orphan not cleaned", object.Status)
		}
		call(t, "POST", "/teacher/materials/"+bad.Material.ID.String()+"/confirm", "teacher", nil, 409, nil)
	})
	t.Run("access_revision_snapshots_remain_immutable", func(t *testing.T) {
		call(t, "GET", "/student/lesson-resources/"+r.ID.String()+"/access", "student", nil, 200, nil)
		var before struct {
			Revision int64
			Snapshot string
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Raw("SELECT resource_revision AS revision,snapshot::text FROM content_resource_access_history WHERE student_id=? AND resource_id=? ORDER BY accessed_at DESC LIMIT 1", users["student"].ID, r.ID).Scan(&before).Error
		}))
		if before.Revision < 1 || before.Snapshot == "" {
			t.Fatal("missing versioned observation")
		}
		var parentBefore content.Lesson
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.First(&parentBefore, "id=?", l.ID).Error }))
		call(t, "PATCH", "/teacher/lesson-resources/"+r.ID.String(), "teacher", map[string]any{"requiredForCompletion": true, "title": "Yêu cầu phiên bản mới"}, 200, nil)
		call(t, "GET", "/student/lesson-resources/"+r.ID.String()+"/access", "student", nil, 200, nil)
		var after struct {
			Revision int64
			Snapshot string
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Raw("SELECT resource_revision AS revision,snapshot::text FROM content_resource_access_history WHERE student_id=? AND resource_id=? ORDER BY accessed_at DESC LIMIT 1", users["student"].ID, r.ID).Scan(&after).Error
		}))
		if after.Revision <= before.Revision || after.Snapshot == before.Snapshot {
			t.Fatal("requirement snapshot reused")
		}
		var parentAfter content.Lesson
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.First(&parentAfter, "id=?", l.ID).Error }))
		if parentAfter.RequirementRevision <= parentBefore.RequirementRevision {
			t.Fatal("lesson requirement revision not advanced")
		}
		if e := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE content_resource_access_history SET snapshot='{}'").Error
		}); e == nil {
			t.Fatal("runtime rewrote observations")
		}
		if e := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec("DELETE FROM content_audits").Error }); e == nil {
			t.Fatal("runtime deleted audit")
		}
	})
	t.Run("outbox_consumer_rollback_dedupe_and_foreign_tenant_ids", func(t *testing.T) {
		id, operation := uuid.New(), uuid.New()
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return jobs.EmitFor(tx, content.Changed, "content.projection.v1", id, 1, operation, map[string]any{"aggregateId": id})
		}))
		var ev jobs.Event
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Where("aggregate_id=?", id).Take(&ev).Error }))
		raw, _ := json.Marshal(jobs.Reference{TenantID: a.ID, EventID: ev.ID, OperationID: operation, Version: 1})
		task := asynq.NewTask(jobs.TaskType, raw)
		consumer := &jobs.Consumer{Store: store, Handlers: map[string]jobs.Handler{content.Changed: func(ctx context.Context, tx *gorm.DB, ev jobs.Event) error {
			if e := content.HandleChanged(ctx, tx, ev); e != nil {
				return e
			}
			return errors.New("injected downstream failure")
		}}}
		if consumer.ProcessTask(ctx, task) == nil {
			t.Fatal("failure swallowed")
		}
		var n int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Table("consumed_events").Where("event_id=?", ev.ID).Count(&n).Error }))
		if n != 0 {
			t.Fatal("failed transaction consumed event")
		}
		consumer.Handlers[content.Changed] = content.HandleChanged
		must(t, consumer.ProcessTask(ctx, task))
		must(t, consumer.ProcessTask(ctx, task))
		var revision int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("content_projection_versions").Where("aggregate_id=?", id).Pluck("revision", &revision).Error
		}))
		if revision != 1 {
			t.Fatal("duplicate event side effect", revision)
		}
		must(t, store.Within(ctx, b, func(tx *gorm.DB) error {
			u, e := identity.CreateUser(tx, "B Teacher", "b.teacher", password, "TEACHER")
			if e != nil {
				return e
			}
			return tx.Model(&u).Update("must_change_password", false).Error
		}))
		bLogin, e := auth.Login(ctx, b, "teacher", "b.teacher", password, "g04", "127.0.0.1")
		must(t, e)
		req := httptest.NewRequest("GET", "http://school.localhost/api/v1/teacher/class-topics/"+top.ID.String()+"/preview", nil)
		req.Host = "teacher." + b.Slug + ".localhost"
		req.RemoteAddr = "192.0.2.200:4321"
		req.Header.Set("Authorization", "Bearer "+bLogin.AccessToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 404 {
			t.Fatal("foreign ID read", w.Code)
		}
	})

	t.Run("chunk_provenance_model_and_database_history_boundaries", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec(`INSERT INTO learning_material_chunks(id,material_id,teacher_id,document_name,chunk_index,page,content,source_sha256,embedding) SELECT ?,m.id,m.teacher_id,m.original_name,0,1,'Isolated content',o.sha256,ARRAY[0.1,0.2]::double precision[] FROM learning_materials m JOIN private_objects o ON o.id=m.object_id WHERE m.id=? AND m.status='READY'`, uuid.New(), upload.Material.ID).Error
		}))
		var n int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Table("learning_material_chunks").Where("material_id=?", upload.Material.ID).Count(&n).Error
		}))
		if n != 1 {
			t.Fatal("missing chunk provenance")
		}
		if e := store.Within(ctx, b, func(tx *gorm.DB) error {
			return tx.Table(`"` + a.SchemaName + `".learning_material_chunks`).Count(&n).Error
		}); e == nil {
			t.Fatal("tenant role read foreign chunks")
		}
		if e := store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec("DELETE FROM class_topics WHERE id=?", top.ID).Error }); e == nil {
			t.Fatal("runtime hard-deleted history")
		}
		if e := store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE class_topics SET teacher_id=? WHERE id=?", users["other"].ID, top.ID).Error
		}); e == nil {
			t.Fatal("runtime rewrote creator")
		}
	})

	t.Run("confirm_fence_rechecks_scope_after_external_io", func(t *testing.T) {
		var up content.Upload
		call(t, "POST", "/teacher/lessons/"+l.ID.String()+"/materials/upload-url", "teacher", map[string]any{"fileName": "fenced.pdf", "contentType": "application/pdf", "fileSize": len(pdf)}, 201, &up)
		put(t, up.UploadURL, pdf)
		blocked := &g04BlockedRead{Backend: backend, entered: make(chan struct{}), release: make(chan struct{})}
		fenced := &content.Service{Store: store, Storage: &storage.Service{Store: store, Backend: blocked}}
		done := make(chan error, 1)
		go func() { _, e := fenced.Confirm(ctx, a, ps["teacher"], up.Material.ID); done <- e }()
		select {
		case <-blocked.entered:
		case <-time.After(3 * time.Second):
			t.Fatal("confirmation did not reach external I/O")
		}
		newAssignment, e := ac.SaveAssignment(ctx, a, ps["admin"], assignment.ID, academic.AssignmentInput{TeacherID: g03ptr(users["other"].ID)}, false)
		if e != nil {
			close(blocked.release)
			must(t, e)
		}
		close(blocked.release)
		select {
		case e := <-done:
			if e == nil {
				t.Fatal("revoked teacher finalized upload")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("confirmation did not settle")
		}
		var m content.Material
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error { return tx.First(&m, "id=?", up.Material.ID).Error }))
		if m.Status != "PENDING" {
			t.Fatal("revoked actor promoted material", m.Status)
		}
		assignment, e = ac.SaveAssignment(ctx, a, ps["admin"], newAssignment.ID, academic.AssignmentInput{TeacherID: g03ptr(users["teacher"].ID)}, false)
		must(t, e)
	})

	t.Run("permissions_rechecked_inside_domain_transaction", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("DELETE FROM group_permissions WHERE permission='materials.read' AND group_id IN (SELECT id FROM permission_groups WHERE default_for='TEACHER')").Error
		}))
		if _, e := svc.Library(ctx, a, ps["teacher"]); !errors.Is(e, identity.ErrForbidden) {
			t.Fatal("stale principal retained grant", e)
		}
		call(t, "GET", "/teacher/material-library", "teacher", nil, 403, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO group_permissions(group_id,permission) SELECT id,'materials.read' FROM permission_groups WHERE default_for='TEACHER'").Error
		}))
	})

	t.Run("reassignment_and_withdrawal_revoke_current_access", func(t *testing.T) {
		_, e := ac.SaveAssignment(ctx, a, ps["admin"], assignment.ID, academic.AssignmentInput{TeacherID: g03ptr(users["other"].ID)}, false)
		must(t, e)
		call(t, "GET", "/teacher/class-topics/"+top.ID.String()+"/preview", "teacher", nil, 404, nil)
		call(t, "GET", "/teacher/class-topics/"+top.ID.String()+"/preview", "other", nil, 200, nil)
		call(t, "GET", "/teacher/materials/"+upload.Material.ID.String()+"/preview-url", "teacher", nil, 404, nil)
		call(t, "GET", "/teacher/materials/"+upload.Material.ID.String()+"/preview-url", "other", nil, 200, nil)
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, true)
		must(t, e)
		call(t, "GET", "/student/lessons/"+l.ID.String(), "student", nil, 404, nil)
	})
}
