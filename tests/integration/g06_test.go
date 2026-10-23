package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestG06QuestionBank(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g06.sh")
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
	a := provision(t, owner, "g06-a-"+uuid.NewString()[:8], "G06 A")
	b := provision(t, owner, "g06-b-"+uuid.NewString()[:8], "G06 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g06-jwt-", 5), JWTIssuer: "g06", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT"} {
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
	for _, name := range []string{"admin", "teacher", "other", "student"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "g06", "127.0.0.1")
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
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G06 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G06-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	sub2, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G06-BIO"), Name: g03ptr("Biology")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G06-10A1"), Name: g03ptr("Lớp G06")}, false)
	must(t, e)
	assignment, e := ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	svc := &questionbank.Service{Store: store, Storage: files}
	router := (&httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Storage: files, Academic: ac, QuestionBank: svc}).Router()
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
	definition := func() map[string]any {
		return map[string]any{"subjectId": sub.ID, "subjectName": "forged name", "topicId": nil, "content": "Đạo hàm của x là gì?", "type": "SINGLE_CHOICE", "difficulty": "MEDIUM", "options": []map[string]string{{"id": "a", "label": "A", "text": "1"}, {"id": "b", "label": "B", "text": "2"}}, "correctOptionIds": []string{"a"}, "explanation": "Giải thích", "defaultPoints": 1}
	}
	create := func(tb *testing.T) questionbank.Question {
		var q questionbank.Question
		call(tb, "POST", "/question-bank", "teacher", definition(), 201, &q)
		return q
	}
	var q questionbank.Question
	var root, child, leaf questionbank.Folder
	t.Run("manual_crud_all_types_server_classification_and_search", func(t *testing.T) {
		q = create(t)
		if q.SubjectName != "Toán học" || q.Revision != 1 {
			t.Fatal(q)
		}
		call(t, "GET", "/question-bank/"+q.ID.String(), "teacher", nil, 200, nil)
		var rows []questionbank.Question
		call(t, "GET", "/question-bank?search=dao%20ham&subjectId="+sub.ID.String()+"&difficulty=MEDIUM&type=SINGLE_CHOICE&page=1&limit=1", "teacher", nil, 200, &rows)
		if len(rows) != 1 {
			t.Fatal(rows)
		}
		for _, kind := range []string{"MULTIPLE_CHOICE", "TRUE_FALSE", "ESSAY"} {
			d := definition()
			d["type"] = kind
			if kind == "ESSAY" {
				d["correctOptionIds"] = []string{}
			}
			call(t, "POST", "/question-bank", "teacher", d, 201, nil)
		}
		call(t, "PATCH", "/question-bank/"+q.ID.String(), "teacher", map[string]any{"content": "Đạo hàm đã sửa", "explanation": "Mới"}, 200, &q)
	})
	t.Run("definition_validation_unknown_fields_and_nullable_patch", func(t *testing.T) {
		for _, patch := range []map[string]any{{"content": " "}, {"type": "FILL_BLANK"}, {"difficulty": "BAD"}, {"correctOptionIds": []string{"missing"}}, {"correctOptionIds": []string{"a", "a"}}, {"options": []map[string]string{{"id": "a", "text": "A"}, {"id": "a", "text": "B"}}}, {"defaultPoints": -1}, {"folderId": "bad"}, {"imageObjectId": uuid.New()}, {"teacherId": users["other"].ID}} {
			call(t, "PATCH", "/question-bank/"+q.ID.String(), "teacher", patch, 400, nil)
		}
		call(t, "GET", "/question-bank?limit=101", "teacher", nil, 400, nil)
		call(t, "GET", "/question-bank?topicId=bad", "teacher", nil, 400, nil)
		call(t, "PATCH", "/question-bank/"+q.ID.String(), "teacher", map[string]any{"topicId": nil, "folderId": nil}, 200, &q)
	})
	t.Run("ownership_role_permission_and_tenant_isolation", func(t *testing.T) {
		call(t, "GET", "/question-bank", "", nil, 401, nil)
		call(t, "GET", "/question-bank", "student", nil, 403, nil)
		call(t, "GET", "/question-bank/"+q.ID.String(), "other", nil, 404, nil)
		call(t, "PATCH", "/question-bank/"+q.ID.String(), "other", map[string]any{"disabled": true}, 404, nil)
		call(t, "DELETE", "/question-bank/"+q.ID.String(), "other", nil, 404, nil)
		w := request("GET", "/question-bank/"+q.ID.String(), "teacher", nil, b)
		if w.Code != 401 {
			t.Fatalf("cross tenant %d", w.Code)
		}
		d := definition()
		d["subjectId"] = sub2.ID
		call(t, "POST", "/question-bank", "teacher", d, 403, nil)
	})
	t.Run("folder_tree_three_levels_duplicate_names_and_empty_delete", func(t *testing.T) {
		call(t, "POST", "/question-bank/folders", "teacher", map[string]any{"name": "Toán"}, 201, &root)
		call(t, "POST", "/question-bank/folders", "teacher", map[string]any{"name": "Chương 1", "parentId": root.ID}, 201, &child)
		call(t, "POST", "/question-bank/folders", "teacher", map[string]any{"name": "Bài 1", "parentId": child.ID}, 201, &leaf)
		call(t, "POST", "/question-bank/folders", "teacher", map[string]any{"name": "Quá sâu", "parentId": leaf.ID}, 400, nil)
		call(t, "POST", "/question-bank/folders", "teacher", map[string]any{"name": "  TOÁN  "}, 409, nil)
		call(t, "PATCH", "/question-bank/folders/"+leaf.ID.String(), "teacher", map[string]any{"name": "Bài mới"}, 200, &leaf)
		call(t, "PATCH", "/question-bank/folders/"+root.ID.String(), "teacher", map[string]any{"name": "Cycle", "parentId": leaf.ID}, 400, nil)
		call(t, "DELETE", "/question-bank/folders/"+root.ID.String(), "teacher", nil, 400, nil)
		call(t, "POST", "/question-bank/folders", "other", map[string]any{"name": " чужой", "parentId": root.ID}, 404, nil)
		call(t, "GET", "/question-bank/folders", "teacher", nil, 200, nil)
	})
	t.Run("bulk_folder_move_atomic_and_owner_scoped", func(t *testing.T) {
		call(t, "POST", "/question-bank/move-folder", "teacher", map[string]any{"questionIds": []uuid.UUID{q.ID, q.ID}, "folderId": leaf.ID}, 400, nil)
		call(t, "POST", "/question-bank/move-folder", "teacher", map[string]any{"questionIds": []uuid.UUID{q.ID, uuid.New()}, "folderId": leaf.ID}, 404, nil)
		call(t, "POST", "/question-bank/move-folder", "teacher", map[string]any{"questionIds": []uuid.UUID{q.ID}, "folderId": leaf.ID}, 201, nil)
		call(t, "DELETE", "/question-bank/folders/"+leaf.ID.String(), "teacher", nil, 400, nil)
		call(t, "GET", "/question-bank/"+q.ID.String(), "teacher", nil, 200, &q)
		if q.FolderID == nil || *q.FolderID != leaf.ID {
			t.Fatal(q)
		}
	})
	t.Run("concurrent_duplicate_folder_has_one_winner", func(t *testing.T) {
		var wg sync.WaitGroup
		codes := make(chan int, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes <- request("POST", "/question-bank/folders", "teacher", map[string]any{"name": "Concurrent"}, a).Code
			}()
		}
		wg.Wait()
		close(codes)
		counts := map[int]int{}
		for c := range codes {
			counts[c]++
		}
		if counts[201] != 1 || counts[409] != 1 {
			t.Fatal(counts)
		}
	})
	var imageBytes bytes.Buffer
	must(t, png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	upload := func(actor string, data []byte, status int) {
		t.Helper()
		var buf bytes.Buffer
		m := multipart.NewWriter(&buf)
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="question.png"`)
		h.Set("Content-Type", "image/png")
		part, e := m.CreatePart(h)
		must(t, e)
		_, e = part.Write(data)
		must(t, e)
		must(t, m.Close())
		req := httptest.NewRequest("POST", "http://school.localhost/api/v1/question-bank/"+q.ID.String()+"/image", &buf)
		req.Host = "teacher-" + a.Slug + ".localhost"
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:3210", seq.Add(1)%250+1)
		req.Header.Set("Content-Type", m.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+tokens[actor])
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("image status %d want %d: %s", w.Code, status, w.Body)
		}
	}
	var firstObject uuid.UUID
	var snapshots []questionbank.Snapshot
	t.Run("private_png_upload_sealed_scope_generic_bypass_denied", func(t *testing.T) {
		upload("other", imageBytes.Bytes(), 404)
		upload("teacher", []byte("fake PNG"), 400)
		upload("teacher", imageBytes.Bytes(), 201)
		call(t, "GET", "/question-bank/"+q.ID.String(), "teacher", nil, 200, &q)
		if !q.ImageEnabled {
			t.Fatal("missing image")
		}
		var access map[string]string
		call(t, "GET", "/question-bank/"+q.ID.String()+"/image", "teacher", nil, 200, &access)
		r, e := http.Get(access["url"])
		must(t, e)
		data, e := io.ReadAll(r.Body)
		r.Body.Close()
		must(t, e)
		if r.StatusCode != 200 || !bytes.Equal(data, imageBytes.Bytes()) {
			t.Fatal("signed PNG")
		}
		unsigned, e := url.Parse(access["url"])
		must(t, e)
		unsigned.RawQuery = ""
		r, e = http.Get(unsigned.String())
		must(t, e)
		r.Body.Close()
		if r.StatusCode != 403 {
			t.Fatalf("public image %d", r.StatusCode)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var stored questionbank.Question
			if e := tx.First(&stored, "id=?", q.ID).Error; e != nil {
				return e
			}
			firstObject = *stored.ImageObjectID
			return nil
		}))
		if _, e = files.Download(ctx, a, users["teacher"].ID, firstObject); e == nil {
			t.Fatal("generic download bypass")
		}
		if _, e = files.Confirm(ctx, a, users["teacher"].ID, firstObject); e == nil {
			t.Fatal("generic confirm bypass")
		}
		call(t, "GET", "/question-bank/"+q.ID.String()+"/image", "other", nil, 404, nil)
	})
	t.Run("snapshot_copies_definition_and_retains_image_after_replace_remove", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var e error
			snapshots, e = questionbank.FreezeTx(tx, ps["teacher"], sub.ID, []uuid.UUID{q.ID})
			return e
		}))
		if _, e := questionbank.DecodeSnapshot(snapshots[0]); e != nil {
			t.Fatal(e)
		}
		before := string(snapshots[0].Payload)
		upload("teacher", imageBytes.Bytes(), 201)
		call(t, "DELETE", "/question-bank/"+q.ID.String()+"/image", "teacher", nil, 200, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var obj storage.Object
			if e := tx.First(&obj, "id=?", firstObject).Error; e != nil {
				return e
			}
			if obj.Status != "READY" {
				t.Fatal("snapshot image retired")
			}
			var snap questionbank.Snapshot
			if e := tx.First(&snap, "id=?", snapshots[0].ID).Error; e != nil {
				return e
			}
			var expected, actual any
			must(t, json.Unmarshal([]byte(before), &expected))
			must(t, json.Unmarshal(snap.Payload, &actual))
			if fmt.Sprint(expected) != fmt.Sprint(actual) {
				t.Fatal("snapshot changed")
			}
			return nil
		}))
		call(t, "GET", "/question-bank/"+q.ID.String()+"/image", "teacher", nil, 404, nil)
	})
	t.Run("bulk_topic_move_creates_catalog_atomic_and_preserves_snapshot", func(t *testing.T) {
		var out struct {
			Topic     struct{ ID uuid.UUID }
			Questions []questionbank.Question
		}
		call(t, "POST", "/question-bank/move-topic", "teacher", map[string]any{"questionIds": []uuid.UUID{q.ID}, "subjectId": sub2.ID, "newTopicName": "Chương Sinh học"}, 201, &out)
		if out.Topic.ID == uuid.Nil || len(out.Questions) != 1 || out.Questions[0].SubjectID != sub2.ID {
			t.Fatal(out)
		}
		call(t, "POST", "/question-bank/move-topic", "teacher", map[string]any{"questionIds": []uuid.UUID{q.ID}, "subjectId": sub.ID, "topicId": out.Topic.ID}, 404, nil)
		call(t, "POST", "/question-bank/move-topic", "teacher", map[string]any{"questionIds": []uuid.UUID{q.ID}, "subjectId": sub.ID}, 201, nil)
		call(t, "GET", "/question-bank/"+q.ID.String(), "teacher", nil, 200, &q)
	})
	t.Run("snapshot_rejects_disabled_foreign_invalid_deleted_and_is_append_only", func(t *testing.T) {
		call(t, "PATCH", "/question-bank/"+q.ID.String(), "teacher", map[string]any{"disabled": true}, 200, nil)
		e := store.Within(ctx, a, func(tx *gorm.DB) error {
			_, e := questionbank.FreezeTx(tx, ps["teacher"], sub.ID, []uuid.UUID{q.ID})
			return e
		})
		if e == nil {
			t.Fatal("disabled snapshot")
		}
		call(t, "PATCH", "/question-bank/"+q.ID.String(), "teacher", map[string]any{"disabled": false}, 200, nil)
		for _, p := range []identity.Principal{ps["other"], ps["student"]} {
			e = store.Within(ctx, a, func(tx *gorm.DB) error { _, e := questionbank.FreezeTx(tx, p, sub.ID, []uuid.UUID{q.ID}); return e })
			if e == nil {
				t.Fatal("foreign snapshot")
			}
		}
		e = store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&questionbank.Snapshot{}).Where("id=?", snapshots[0].ID).Update("payload", json.RawMessage(`{}`)).Error
		})
		if e == nil {
			t.Fatal("mutable snapshot")
		}
		invalidQuestion := create(t)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&questionbank.Question{}).Where("id=?", invalidQuestion.ID).Update("correct_option_ids", json.RawMessage(`[]`)).Error
		}))
		e = store.Within(ctx, a, func(tx *gorm.DB) error {
			_, e := questionbank.FreezeTx(tx, ps["teacher"], sub.ID, []uuid.UUID{invalidQuestion.ID})
			return e
		})
		if e == nil {
			t.Fatal("invalid source in snapshot")
		}
	})
	t.Run("transaction_failure_rolls_back_question_folder_and_audit", func(t *testing.T) {
		svc.BeforeCommit = func(*gorm.DB, string) error { return errors.New("injected G06 rollback") }
		call(t, "PATCH", "/question-bank/"+q.ID.String(), "teacher", map[string]any{"content": "rollback content"}, 500, nil)
		call(t, "POST", "/question-bank/folders", "teacher", map[string]any{"name": "rollback folder"}, 500, nil)
		svc.BeforeCommit = nil
		call(t, "GET", "/question-bank/"+q.ID.String(), "teacher", nil, 200, &q)
		if q.Content == "rollback content" {
			t.Fatal("question committed")
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var n int64
			if e := tx.Model(&questionbank.Folder{}).Where("name='rollback folder'").Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				t.Fatal("folder committed")
			}
			return nil
		}))
	})
	t.Run("soft_delete_and_folder_release_preserve_snapshot_history", func(t *testing.T) {
		call(t, "DELETE", "/question-bank/"+q.ID.String(), "teacher", nil, 200, nil)
		call(t, "GET", "/question-bank/"+q.ID.String(), "teacher", nil, 404, nil)
		call(t, "DELETE", "/question-bank/folders/"+leaf.ID.String(), "teacher", nil, 200, nil)
		call(t, "DELETE", "/question-bank/folders/"+child.ID.String(), "teacher", nil, 200, nil)
		call(t, "DELETE", "/question-bank/folders/"+root.ID.String(), "teacher", nil, 200, nil)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var snap questionbank.Snapshot
			if e := tx.First(&snap, "id=?", snapshots[0].ID).Error; e != nil {
				return e
			}
			if !bytes.Contains(snap.Payload, []byte("correctOptionIds")) {
				t.Fatal("lost snapshot")
			}
			return nil
		}))
		e = store.Within(ctx, a, func(tx *gorm.DB) error {
			_, e := questionbank.FreezeTx(tx, ps["teacher"], sub.ID, []uuid.UUID{q.ID})
			return e
		})
		if e == nil {
			t.Fatal("deleted source snapshot")
		}
	})

	t.Run("current_permission_is_rechecked_for_stale_principal", func(t *testing.T) {
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO user_permission_assignments(user_id) VALUES(?)", users["teacher"].ID).Error
		}))
		if _, e := svc.List(ctx, a, ps["teacher"], questionbank.Filters{}); !errors.Is(e, identity.ErrForbidden) {
			t.Fatal("stale permission accepted", e)
		}
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("DELETE FROM user_permission_assignments WHERE user_id=?", users["teacher"].ID).Error
		}))
	})
	t.Run("external_io_rechecks_deleted_source_before_image_settlement", func(t *testing.T) {
		target := create(t)
		blocked := &g04BlockedRead{Backend: backend, entered: make(chan struct{}), release: make(chan struct{})}
		fenced := &questionbank.Service{Store: store, Storage: &storage.Service{Store: store, Backend: blocked}}
		done := make(chan error, 1)
		go func() { _, e := fenced.UploadImage(ctx, a, ps["teacher"], target.ID, imageBytes.Bytes()); done <- e }()
		select {
		case <-blocked.entered:
		case <-time.After(3 * time.Second):
			t.Fatal("did not reach external IO")
		}
		err := svc.Delete(ctx, a, ps["teacher"], target.ID)
		close(blocked.release)
		must(t, err)
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("deleted source attached image")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("settlement stuck")
		}
	})
	t.Run("unattached_image_cleanup_reclaims_only_unreferenced_objects", func(t *testing.T) {
		target := create(t)
		svc.BeforeCommit = func(_ *gorm.DB, action string) error {
			if action == "question.image-attached" {
				return errors.New("failed attach")
			}
			return nil
		}
		if _, e := svc.UploadImage(ctx, a, ps["teacher"], target.ID, imageBytes.Bytes()); e == nil {
			t.Fatal("attach should fail")
		}
		svc.BeforeCommit = nil
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&storage.Object{}).Where("purpose='QUESTION' AND status='READY'").Update("confirmed_at", time.Now().Add(-25*time.Hour)).Error
		}))
		n, e := svc.CleanupUnusedImages(ctx, a)
		must(t, e)
		if n != 1 {
			t.Fatalf("retired %d orphans want 1", n)
		}
		_, e = files.Cleanup(ctx, a)
		must(t, e)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			var obj storage.Object
			if e := tx.First(&obj, "id=?", firstObject).Error; e != nil {
				return e
			}
			if obj.Status != "READY" {
				t.Fatal("historical image lost")
			}
			return nil
		}))
	})
	t.Run("current_assignment_revocation_blocks_new_work_but_keeps_own_bank", func(t *testing.T) {
		_, e := ac.SaveAssignment(ctx, a, ps["admin"], assignment.ID, academic.AssignmentInput{}, true)
		must(t, e)
		call(t, "POST", "/question-bank", "teacher", definition(), 403, nil)
		call(t, "GET", "/question-bank", "teacher", nil, 200, nil)
	})
}
