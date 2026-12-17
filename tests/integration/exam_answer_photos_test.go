package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/learning"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/modules/reporting"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TestExamAnswerPhotos covers photographed handwritten answers for essay questions:
// per-question answer mode, who may upload/see/delete a photo, limits, the deadline,
// reports and the retention purge.
func TestExamAnswerPhotos(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g01.sh")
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
	a := provision(t, owner, "photo-a-"+uuid.NewString()[:8], "Photo A")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("photo-jwt-", 4), JWTIssuer: "photo", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT", "classmate": "STUDENT"} {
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
	for _, name := range []string{"admin", "teacher", "other", "student", "classmate"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "photo", "127.0.0.1")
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
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: ptr("Photo Year"), StartsAt: ptr(format(start)), EndsAt: ptr(format(end)), Status: ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: ptr("PH-MATH"), Name: ptr("Mathematics"), VietnameseName: ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: ptr("PH-10A1"), Name: ptr("Lớp ảnh")}, false)
	must(t, e)
	for _, name := range []string{"student", "classmate"} {
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users[name].ID, false, false)
		must(t, e)
	}
	_, e = ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: ptr(users["teacher"].ID)}, false)
	must(t, e)
	var term academic.Term
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		return tx.Where("academic_year_id=? AND display_order=1", year.ID).Take(&term).Error
	}))
	term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: ptr("ACTIVE")}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	qb := &questionbank.Service{Store: store, Storage: files}
	options := []questionbank.Option{{ID: "a", Label: "A", Text: "1"}, {ID: "b", Label: "B", Text: "2"}}
	choiceKey, noKey := []string{"a"}, []string{}
	newQuestion := func(kind, text string) questionbank.Question {
		keys := choiceKey
		if kind == "ESSAY" {
			keys = noKey
		}
		q, e := qb.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: ptr(text), Type: &kind, Difficulty: ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &keys})
		must(t, e)
		return q
	}
	photoEssay, typedEssay, bothEssay, choice := newQuestion("ESSAY", "Giải phương trình bậc hai và vẽ đồ thị"), newQuestion("ESSAY", "Nêu ý nghĩa lịch sử"), newQuestion("ESSAY", "Chứng minh định lý"), newQuestion("SINGLE_CHOICE", "Đạo hàm của x?")
	// Illustration uploads keep the text separate, while old full-question images
	// retain their existing behavior. Both layouts are frozen into the exam.
	var figurePNG bytes.Buffer
	must(t, png.Encode(&figurePNG, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	choice, e = qb.UploadImage(ctx, a, ps["teacher"], choice.ID, figurePNG.Bytes(), "FIGURE")
	must(t, e)
	typedEssay, e = qb.UploadImage(ctx, a, ps["teacher"], typedEssay.ID, figurePNG.Bytes(), "")
	must(t, e)
	if choice.ImageLayout != "FIGURE" || typedEssay.ImageLayout != "QUESTION" {
		t.Fatal("upload lost image layout")
	}
	if _, err := qb.UploadImage(ctx, a, ps["teacher"], choice.ID, figurePNG.Bytes(), "INVALID"); err == nil {
		t.Fatal("invalid layout accepted")
	}
	var clock atomic.Int64
	clock.Store(time.Now().UTC().Truncate(time.Microsecond).UnixMicro())
	svc := &exams.Service{Store: store, Storage: files, Now: func() time.Time { return time.UnixMicro(clock.Load()).UTC() }}
	router := (&httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Storage: files, Academic: ac, Exams: svc, QuestionBank: qb}).Router()
	var multipartBody bytes.Buffer
	writer := multipart.NewWriter(&multipartBody)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="figure.png"`)
	header.Set("Content-Type", "image/png")
	file, err := writer.CreatePart(header)
	must(t, err)
	_, err = file.Write(figurePNG.Bytes())
	must(t, err)
	must(t, writer.WriteField("layout", "FIGURE"))
	must(t, writer.Close())
	uploadRequest := httptest.NewRequest("POST", "http://teacher-"+a.Slug+".localhost/api/v1/question-bank/"+choice.ID.String()+"/image", &multipartBody)
	uploadRequest.Header.Set("Content-Type", writer.FormDataContentType())
	uploadRequest.Header.Set("Authorization", "Bearer "+tokens["teacher"])
	uploadResponse := httptest.NewRecorder()
	router.ServeHTTP(uploadResponse, uploadRequest)
	if uploadResponse.Code != 201 || !bytes.Contains(uploadResponse.Body.Bytes(), []byte(`"imageLayout":"FIGURE"`)) {
		t.Fatalf("figure upload API failed: %d %s", uploadResponse.Code, uploadResponse.Body)
	}
	var seq atomic.Int64
	request := func(method, path, actor string, body any) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			data, e := json.Marshal(body)
			must(t, e)
			r = bytes.NewReader(data)
		}
		req := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, r)
		role := "admin"
		if actor != "admin" && actor != "" && users[actor].Role != "" {
			role = strings.ToLower(users[actor].Role)
		}
		req.Host = role + "-" + a.Slug + ".localhost"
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
		w := request(method, path, actor, body)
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
	items := func(mode string) []exams.ItemInput {
		return []exams.ItemInput{
			{QuestionID: photoEssay.ID, Points: 4, Order: 0, AnswerMode: "PHOTO"},
			{QuestionID: typedEssay.ID, Points: 2, Order: 1},
			{QuestionID: bothEssay.ID, Points: 2, Order: 2, AnswerMode: "BOTH"},
			{QuestionID: choice.ID, Points: 2, Order: 3, AnswerMode: mode},
		}
	}
	at := func() time.Time { return time.UnixMicro(clock.Load()).UTC() }
	input := func(title, mode string) exams.Input {
		return exams.Input{Title: title, SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, Questions: items(mode), Settings: exams.Settings{StartsAt: at().Add(-time.Minute), EndsAt: at().Add(2 * time.Hour), DurationMinutes: 30, AttemptsAllowed: 2, ShowScoreImmediately: true, AnswerReleasePolicy: "NEVER"}}
	}

	t.Run("answer_mode_is_per_essay_question_and_validated", func(t *testing.T) {
		call(t, "POST", "/exams", "teacher", input("Mode sai", "PHOTOZ"), 201, nil) // ignored: it is a multiple-choice question
		bad := input("Mode sai", "")
		bad.Questions[0].AnswerMode = "CAMERA"
		call(t, "POST", "/exams", "teacher", bad, 400, nil)
	})
	var exam exams.Exam
	call(t, "POST", "/exams", "teacher", input("Đề tự luận có ảnh", ""), 201, &exam)
	call(t, "POST", "/exams/"+exam.ID.String()+"/publish", "teacher", nil, 201, nil)
	var attempt exams.Attempt
	w := call(t, "POST", "/exams/"+exam.ID.String()+"/attempts", "student", map[string]any{}, 201, &attempt)
	assertSubmissionCounts := func(tb *testing.T, submitted int) {
		tb.Helper()
		var detail struct{ SubmittedStudentCount, EnrolledStudentCount int }
		call(tb, "GET", "/exams/"+exam.ID.String(), "teacher", nil, 200, &detail)
		if detail.SubmittedStudentCount != submitted || detail.EnrolledStudentCount != 2 {
			tb.Fatalf("submission counts: %+v", detail)
		}
		var listed []struct {
			ID                                          uuid.UUID
			SubmittedStudentCount, EnrolledStudentCount int
		}
		call(tb, "GET", "/exams", "teacher", nil, 200, &listed)
		for _, row := range listed {
			if row.ID == exam.ID {
				if row.SubmittedStudentCount != submitted || row.EnrolledStudentCount != 2 {
					tb.Fatalf("list counts: %+v", row)
				}
				return
			}
		}
		tb.Fatal("exam missing from teacher list")
	}
	assertSubmissionCounts(t, 0) // A running attempt is not a submission.
	var shown struct {
		Data struct {
			Exam struct {
				Questions []struct {
					QuestionID uuid.UUID
					Question   struct{ Type, AnswerMode, Content, ImageLayout string }
				}
			}
		}
	}
	must(t, json.Unmarshal(w.Body.Bytes(), &shown))
	modes := map[uuid.UUID]string{}
	for _, q := range shown.Data.Exam.Questions {
		modes[q.QuestionID] = q.Question.AnswerMode
		if q.QuestionID == choice.ID && (q.Question.Content == "" || q.Question.ImageLayout != "FIGURE") {
			t.Fatal("student lost text next to illustration", q)
		}
		if q.QuestionID == typedEssay.ID && q.Question.Content != "" {
			t.Fatal("legacy full-question image now duplicates text", q)
		}
	}
	t.Run("students_see_the_mode_of_each_question", func(t *testing.T) {
		if modes[photoEssay.ID] != "PHOTO" || modes[typedEssay.ID] != "TYPED" || modes[bothEssay.ID] != "BOTH" || modes[choice.ID] != "TYPED" {
			t.Fatalf("modes %v", modes)
		}
	})

	pngBytes := func(size int) []byte {
		img := image.NewRGBA(image.Rect(0, 0, size, size))
		for x := 0; x < size; x++ {
			img.Set(x, x, color.RGBA{R: 20, G: 20, B: 200, A: 255})
		}
		var buf bytes.Buffer
		must(t, png.Encode(&buf, img))
		return buf.Bytes()
	}
	type uploaded struct {
		File struct {
			ID     uuid.UUID
			Status string
		}
		UploadURL string
	}
	base := "/exam-attempts/" + attempt.ID.String() + "/questions/"
	declare := func(name, mime string, data []byte) map[string]any {
		sum := sha256.Sum256(data)
		return map[string]any{"fileName": name, "contentType": mime, "fileSize": len(data), "sha256": hex.EncodeToString(sum[:])}
	}
	put := func(urlText string, data []byte, mime string) int {
		req, e := http.NewRequest(http.MethodPut, urlText, bytes.NewReader(data))
		must(t, e)
		req.Header.Set("Content-Type", mime)
		res, e := http.DefaultClient.Do(req)
		must(t, e)
		defer res.Body.Close()
		return res.StatusCode
	}
	upload := func(tb *testing.T, question uuid.UUID, name string, data []byte) uuid.UUID {
		tb.Helper()
		var up uploaded
		call(tb, "POST", base+question.String()+"/files/upload-url", "student", declare(name, "image/png", data), 201, &up)
		if up.File.Status != "PENDING" || put(up.UploadURL, data, "image/png") >= 300 {
			tb.Fatalf("upload %+v", up)
		}
		var ok struct{ Status string }
		call(tb, "POST", "/student/exam-answer-files/"+up.File.ID.String()+"/confirm", "student", nil, 201, &ok)
		if ok.Status != "READY" {
			tb.Fatal("not ready", ok)
		}
		return up.File.ID
	}
	page := pngBytes(64)
	var firstPhoto uuid.UUID

	t.Run("photo_flow_upload_confirm_list_and_open", func(t *testing.T) {
		firstPhoto = upload(t, photoEssay.ID, "bai-lam-trang-1.png", page)
		w := call(t, "GET", "/exam-attempts/"+attempt.ID.String(), "student", nil, 200, nil)
		var view struct {
			Data struct {
				AnswerFiles map[string][]struct {
					ID           uuid.UUID
					OriginalName string
					Size         int64
				}
			}
		}
		must(t, json.Unmarshal(w.Body.Bytes(), &view))
		list := view.Data.AnswerFiles[photoEssay.ID.String()]
		if len(list) != 1 || list[0].ID != firstPhoto || list[0].OriginalName != "bai-lam-trang-1.png" || list[0].Size != int64(len(page)) {
			t.Fatalf("answer files %+v", view.Data.AnswerFiles)
		}
		// Signed question image URLs intentionally address sealed objects. Check
		// the DTO fields for leaks without treating an authorized asset URL as metadata.
		var publicView map[string]any
		must(t, json.Unmarshal(w.Body.Bytes(), &publicView))
		examView := publicView["data"].(map[string]any)["exam"].(map[string]any)
		for _, row := range examView["questions"].([]any) {
			delete(row.(map[string]any)["question"].(map[string]any), "imageUrl")
		}
		publicJSON, err := json.Marshal(publicView)
		must(t, err)
		for _, secret := range []string{"objectId", "sealed", "private_objects", "sha256"} {
			if bytes.Contains(publicJSON, []byte(secret)) {
				t.Fatal("storage detail leaked:", secret)
			}
		}
		var access struct{ URL string }
		call(t, "GET", "/exam-answer-files/"+firstPhoto.String()+"/access", "student", nil, 200, &access)
		res, e := http.Get(access.URL)
		must(t, e)
		defer res.Body.Close()
		got, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 || !bytes.Equal(got, page) {
			t.Fatalf("stored photo differs: %d", res.StatusCode)
		}
	})
	t.Run("both_mode_also_accepts_photos_but_typed_and_choice_questions_do_not", func(t *testing.T) {
		upload(t, bothEssay.ID, "cm.png", page)
		for _, question := range []uuid.UUID{typedEssay.ID, choice.ID, uuid.New()} {
			call(t, "POST", base+question.String()+"/files/upload-url", "student", declare("x.png", "image/png", page), 400, nil)
		}
	})
	t.Run("only_images_within_limits_and_real_bytes", func(t *testing.T) {
		upl := base + photoEssay.ID.String() + "/files/upload-url"
		call(t, "POST", upl, "student", declare("note.txt", "text/plain", []byte("hello")), 400, nil)
		call(t, "POST", upl, "student", declare("scan.pdf", "application/pdf", []byte("%PDF-1")), 400, nil)
		call(t, "POST", upl, "student", declare("bad.png", "image/jpeg", page), 400, nil) // name and type disagree
		huge := declare("big.png", "image/png", page)
		huge["fileSize"] = 11 << 20
		call(t, "POST", upl, "student", huge, 400, nil)
		// Bytes that are not the declared image are rejected when the upload is confirmed.
		fake := []byte(strings.Repeat("not an image ", 20))
		var up uploaded
		call(t, "POST", upl, "student", declare("fake.png", "image/png", fake), 201, &up)
		put(up.UploadURL, fake, "image/png")
		call(t, "POST", "/student/exam-answer-files/"+up.File.ID.String()+"/confirm", "student", nil, 400, nil)
		var list struct {
			Data struct {
				AnswerFiles map[string][]struct{ ID uuid.UUID }
			}
		}
		must(t, json.Unmarshal(call(t, "GET", "/exam-attempts/"+attempt.ID.String(), "student", nil, 200, nil).Body.Bytes(), &list))
		for _, f := range list.Data.AnswerFiles[photoEssay.ID.String()] {
			if f.ID == up.File.ID {
				t.Fatal("a rejected upload became visible")
			}
		}
	})
	t.Run("at_most_five_photos_per_question", func(t *testing.T) {
		for i := 2; i <= 5; i++ {
			upload(t, photoEssay.ID, fmt.Sprintf("trang-%d.png", i), pngBytes(8+i))
		}
		call(t, "POST", base+photoEssay.ID.String()+"/files/upload-url", "student", declare("trang-6.png", "image/png", page), 409, nil)
	})
	t.Run("who_may_open_a_photo", func(t *testing.T) {
		path := "/exam-answer-files/" + firstPhoto.String() + "/access"
		call(t, "GET", path, "student", nil, 200, nil)
		call(t, "GET", path, "teacher", nil, 200, nil)
		call(t, "GET", path, "classmate", nil, 404, nil)
		call(t, "GET", path, "other", nil, 404, nil)
		if w := request("GET", path, "", nil); w.Code != 401 {
			t.Fatal("anonymous access:", w.Code)
		}
		// A classmate cannot touch someone else's attempt or file either.
		call(t, "POST", base+photoEssay.ID.String()+"/files/upload-url", "classmate", declare("x.png", "image/png", page), 404, nil)
		call(t, "POST", "/student/exam-answer-files/"+firstPhoto.String()+"/confirm", "classmate", nil, 404, nil)
		call(t, "DELETE", "/student/exam-answer-files/"+firstPhoto.String(), "classmate", nil, 404, nil)
		call(t, "POST", base+photoEssay.ID.String()+"/files/upload-url", "teacher", declare("x.png", "image/png", page), 403, nil)
	})
	var removed uuid.UUID
	schema := `"` + a.SchemaName + `"`
	t.Run("a_student_can_remove_a_photo_before_submitting", func(t *testing.T) {
		removed = upload(t, bothEssay.ID, "xoa.png", pngBytes(12))
		call(t, "DELETE", "/student/exam-answer-files/"+removed.String(), "student", nil, 200, nil)
		call(t, "GET", "/exam-answer-files/"+removed.String()+"/access", "student", nil, 404, nil)
		call(t, "GET", "/exam-answer-files/"+removed.String()+"/access", "teacher", nil, 404, nil)
		call(t, "DELETE", "/student/exam-answer-files/"+removed.String(), "student", nil, 404, nil)
		var status string
		var objectID uuid.UUID
		must(t, owner.Raw(`SELECT o.status,o.id FROM `+schema+`.exam_answer_files f JOIN `+schema+`.private_objects o ON o.id=f.object_id WHERE f.id=?`, removed).Row().Scan(&status, &objectID))
		if status != "CLEANING" {
			t.Fatalf("removed photo object is %s, want it released for cleanup", status)
		}
	})
	t.Run("submission_freezes_photos_and_counts_photo_only_essays_as_answered", func(t *testing.T) {
		call(t, "POST", "/exam-attempts/"+attempt.ID.String()+"/submit", "student", map[string]any{"answers": []map[string]any{{"questionId": typedEssay.ID, "selectedOptionIds": []string{}, "essayText": "Câu trả lời gõ trên máy"}}}, 201, nil)
		call(t, "POST", base+photoEssay.ID.String()+"/files/upload-url", "student", declare("muon.png", "image/png", page), 409, nil)
		call(t, "DELETE", "/student/exam-answer-files/"+firstPhoto.String(), "student", nil, 409, nil)
		call(t, "GET", "/exam-answer-files/"+firstPhoto.String()+"/access", "student", nil, 200, nil)
		call(t, "GET", "/exam-answer-files/"+firstPhoto.String()+"/access", "teacher", nil, 200, nil)
		assertSubmissionCounts(t, 1) // Pending grading already counts as submitted.
		// The class report only covers finalized attempts, so the teacher grades the essays first.
		for _, question := range []uuid.UUID{photoEssay.ID, typedEssay.ID, bothEssay.ID} {
			call(t, "PATCH", "/exam-attempts/"+attempt.ID.String()+"/essay-grades/"+question.String(), "teacher", map[string]any{"score": 1, "feedback": "Đã xem bài làm", "reason": "Chấm theo ảnh bài làm"}, 200, nil)
		}
		call(t, "POST", "/exam-attempts/"+attempt.ID.String()+"/finalize", "teacher", map[string]any{"reason": "Hoàn tất chấm"}, 201, nil)
		w := call(t, "GET", "/exams/"+exam.ID.String()+"/class-report", "teacher", nil, 200, nil)
		var report struct {
			Data struct {
				QuestionPerformance []struct {
					Content       string
					AnsweredCount int
				}
			}
		}
		must(t, json.Unmarshal(w.Body.Bytes(), &report))
		answered := map[string]int{}
		for _, q := range report.Data.QuestionPerformance {
			answered[q.Content] = q.AnsweredCount
		}
		if answered["Giải phương trình bậc hai và vẽ đồ thị"] != 1 || answered["Nêu ý nghĩa lịch sử"] != 1 || answered["Chứng minh định lý"] != 1 {
			t.Fatalf("answered counts %v", answered)
		}
	})
	t.Run("study_analysis_reads_question_images_and_reports_retry_failures", func(t *testing.T) {
		provider := &studyImageProvider{t: t, questionID: choice.ID}
		learningAI := &ailearning.Service{Store: store, Storage: files, Exams: svc, Provider: provider}
		coach := &learning.Service{Store: store, Exams: svc, Storage: files, AI: learningAI}
		analyze := func() map[string]any {
			view, err := coach.Analyze(ctx, a, ps["teacher"], exam.ID, users["student"].ID, attempt.ID, true, true)
			must(t, err)
			return view
		}
		reportOf := func(view map[string]any) learning.AnalysisReport {
			encoded, err := json.Marshal(view["report"])
			must(t, err)
			var report learning.AnalysisReport
			must(t, json.Unmarshal(encoded, &report))
			return report
		}
		report := reportOf(analyze())
		if report.AIStatus != "READY" || report.AIIssue != nil || provider.calls != 1 || len(report.WeakAreas) == 0 {
			t.Fatalf("image analysis did not reach provider: %+v, calls=%d", report, provider.calls)
		}
		provider.fail = true
		report = reportOf(analyze())
		if report.AIStatus != "FALLBACK" || report.AIIssue == nil || report.AIIssue.Code != "AI_TIMEOUT" || len(report.WeakAreas) == 0 {
			t.Fatalf("failed retry lost stats or reason: %+v", report)
		}
		provider.fail = false
		report = reportOf(analyze())
		if report.AIStatus != "READY" || report.AIIssue != nil || provider.calls != 3 {
			t.Fatal("retry did not recover", report.AIStatus, provider.calls)
		}
		if _, err := coach.Analyze(ctx, a, ps["other"], exam.ID, users["student"].ID, attempt.ID, true, true); err == nil {
			t.Fatal("unassigned teacher could send question images")
		}
		// The exam never releases answers. The AI route must not bypass that policy.
		if _, err := coach.Analyze(ctx, a, ps["student"], exam.ID, users["student"].ID, attempt.ID, true, true); err == nil {
			t.Fatal("student bypassed answer release")
		}
		if provider.calls != 3 {
			t.Fatal("unauthorized request reached AI")
		}
		var source storage.AISource
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			snapshot, err := svc.LearningAttemptTx(ctx, tx, a, ps["teacher"], exam.ID, users["student"].ID, attempt.ID, false)
			if err != nil {
				return err
			}
			for _, q := range snapshot.Questions {
				if q.QuestionID == choice.ID {
					source, err = storage.AIQuestionSourceTx(tx, *q.ImageObjectID)
					return err
				}
			}
			return fmt.Errorf("missing frozen image")
		}))
		if _, err := files.ReadAISource(ctx, a, source); err == nil {
			t.Fatal("generic document reader accepted QUESTION image")
		}
	})
	t.Run("uploads_stop_at_the_deadline", func(t *testing.T) {
		clock.Store(time.Now().UTC().Truncate(time.Microsecond).UnixMicro())
		var second exams.Attempt
		call(t, "POST", "/exams/"+exam.ID.String()+"/attempts", "student", map[string]any{}, 201, &second)
		assertSubmissionCounts(t, 1)
		secondBase := "/exam-attempts/" + second.ID.String() + "/questions/"
		call(t, "POST", secondBase+photoEssay.ID.String()+"/files/upload-url", "student", declare("a.png", "image/png", page), 201, nil)
		clock.Store(at().Add(45 * time.Minute).UnixMicro())
		call(t, "POST", secondBase+photoEssay.ID.String()+"/files/upload-url", "student", declare("b.png", "image/png", page), 409, nil)
		// A second submitted attempt still counts as the same submitted student.
		call(t, "POST", "/exam-attempts/"+second.ID.String()+"/submit", "student", map[string]any{"answers": []map[string]any{}}, 201, nil)
		assertSubmissionCounts(t, 1)
		for _, question := range []uuid.UUID{photoEssay.ID, typedEssay.ID, bothEssay.ID} {
			call(t, "PATCH", "/exam-attempts/"+second.ID.String()+"/essay-grades/"+question.String(), "teacher", map[string]any{"score": 0, "feedback": "Chưa có nội dung trả lời", "reason": "Chấm lượt làm thứ hai"}, 200, nil)
		}
		call(t, "POST", "/exam-attempts/"+second.ID.String()+"/finalize", "teacher", map[string]any{"reason": "Hoàn tất chấm lượt hai"}, 201, nil)

	})
	t.Run("retention_purge_releases_old_photos", func(t *testing.T) {
		must(t, owner.Exec(`UPDATE `+schema+`.exam_answer_files SET created_at=now()-interval '400 days' WHERE id=?`, firstPhoto).Error)
		if _, err := files.Cleanup(ctx, a); err != nil {
			t.Fatal(err)
		}
		call(t, "GET", "/exam-answer-files/"+firstPhoto.String()+"/access", "teacher", nil, 404, nil)
		call(t, "GET", "/exam-answer-files/"+firstPhoto.String()+"/access", "student", nil, 404, nil)
		var retained int
		must(t, owner.Raw(`SELECT count(*) FROM `+schema+`.exam_answer_files WHERE retired_at IS NULL AND created_at<now()-interval '365 days'`).Scan(&retained).Error)
		if retained != 0 {
			t.Fatalf("%d photos outlived the retention window", retained)
		}
	})
	t.Run("thpt_format_questions_are_stored_presented_and_scored", func(t *testing.T) {
		statements := []questionbank.Option{{ID: "a", Label: "a", Text: "Mệnh đề a"}, {ID: "b", Label: "b", Text: "Mệnh đề b"}, {ID: "c", Label: "c", Text: "Mệnh đề c"}, {ID: "d", Label: "d", Text: "Mệnh đề d"}}
		trueOnes, accepted, none := []string{"a", "c"}, []string{"-2,5", "5"}, []questionbank.Option{}
		setKind, shortKind := "TRUE_FALSE_SET", "SHORT_ANSWER"
		set, e := qb.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: ptr("Cho hàm số. Xét tính đúng sai của các mệnh đề sau:"), Type: &setKind, Difficulty: ptr("MEDIUM"), Options: &statements, CorrectOptionIDs: &trueOnes})
		must(t, e)
		short, e := qb.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: ptr("Tính giá trị biểu thức"), Type: &shortKind, Difficulty: ptr("MEDIUM"), Options: &none, CorrectOptionIDs: &accepted})
		must(t, e)
		// A four-statement set needs exactly four statements and a short answer takes no options.
		badStatements := statements[:3]
		_, e = qb.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: ptr("Thiếu mệnh đề"), Type: &setKind, Difficulty: ptr("EASY"), Options: &badStatements, CorrectOptionIDs: &trueOnes})
		if e == nil {
			t.Fatal("a set with three statements was accepted")
		}
		var thpt exams.Exam
		in := input("Đề THPT", "")
		in.Questions = []exams.ItemInput{{QuestionID: choice.ID, Points: 0.25, Order: 0}, {QuestionID: set.ID, Points: 1, Order: 1}, {QuestionID: short.ID, Points: 0.5, Order: 2}}
		call(t, "POST", "/exams", "teacher", in, 201, &thpt)
		call(t, "POST", "/exams/"+thpt.ID.String()+"/publish", "teacher", nil, 201, nil)
		var at2 exams.Attempt
		w := call(t, "POST", "/exams/"+thpt.ID.String()+"/attempts", "classmate", map[string]any{}, 201, &at2)
		if strings.Contains(w.Body.String(), "correctOptionIds") {
			t.Fatal("answer key leaked to the student while taking the exam")
		}
		// Statement a, c are true: judging a,c true and b false (d unanswered) earns 3 of 4 = 50 %.
		answers := []map[string]any{
			{"questionId": choice.ID, "selectedOptionIds": []string{"a"}},
			{"questionId": set.ID, "selectedOptionIds": []string{"a", "c"}, "falseOptionIds": []string{"b"}},
			{"questionId": short.ID, "selectedOptionIds": []string{}, "essayText": " −2,50 "},
		}
		call(t, "POST", "/exam-attempts/"+at2.ID.String()+"/submit", "classmate", map[string]any{"answers": answers}, 201, &at2)
		if at2.Score == nil || at2.MaxScore <= 0 {
			t.Fatalf("attempt not scored: %+v", at2)
		}
		if ratio := *at2.Score / at2.MaxScore; ratio < 1.25/1.75-1e-6 || ratio > 1.25/1.75+1e-6 {
			t.Fatalf("score ratio %v, want %v (0.25 + 0.5 + 0.5 of 1.75)", ratio, 1.25/1.75)
		}
	})
	t.Run("question_bank_trash_restores_whole_folders_and_purges_after_fifteen_days", func(t *testing.T) {
		teacher := ps["teacher"]
		root, e := qb.SaveFolder(ctx, a, teacher, uuid.Nil, questionbank.FolderInput{Name: "Thùng rác gốc"})
		must(t, e)
		child, e := qb.SaveFolder(ctx, a, teacher, uuid.Nil, questionbank.FolderInput{Name: "Thùng rác con", ParentID: &root.ID})
		must(t, e)
		inFolder := func(f uuid.UUID, text string) questionbank.Question {
			kind, keys := "SINGLE_CHOICE", []string{"a"}
			q, e := qb.Save(ctx, a, teacher, uuid.Nil, questionbank.Input{FolderID: json.RawMessage(`"` + f.String() + `"`), SubjectID: &sub.ID, Content: ptr(text), Type: &kind, Difficulty: ptr("EASY"), Options: &options, CorrectOptionIDs: &keys})
			must(t, e)
			return q
		}
		q1, q2 := inFolder(root.ID, "Câu trong thư mục gốc"), inFolder(child.ID, "Câu trong thư mục con")
		alone := inFolder(root.ID, "Câu xóa riêng")
		live := func() int {
			list, e := qb.List(ctx, a, teacher, questionbank.Filters{})
			must(t, e)
			return len(list)
		}
		before := live()

		must(t, qb.Delete(ctx, a, teacher, alone.ID))
		got, e := qb.DeleteFolder(ctx, a, teacher, root.ID)
		must(t, e)
		if got.Folders != 2 || got.Questions != 2 {
			t.Fatalf("deleted %+v, want 2 folders and 2 questions (the single question was already in the trash)", got)
		}
		if live() != before-3 {
			t.Fatal("trashed questions must disappear from the bank")
		}
		folders, e := qb.Folders(ctx, a, teacher)
		must(t, e)
		for _, f := range folders {
			if f.ID == root.ID || f.ID == child.ID {
				t.Fatal("trashed folders must not be listed")
			}
		}
		trash, e := qb.Trash(ctx, a, teacher)
		must(t, e)
		if trash.RetentionDays != 15 || len(trash.Folders) != 1 || trash.Folders[0].Subfolders != 1 || trash.Folders[0].Questions != 2 || len(trash.Questions) != 1 || trash.Questions[0].ID != alone.ID {
			t.Fatalf("trash = %+v", trash)
		}
		// The name is free again while the folder is in the trash.
		again, e := qb.SaveFolder(ctx, a, teacher, uuid.Nil, questionbank.FolderInput{Name: "Thùng rác gốc"})
		must(t, e)

		restored, e := qb.RestoreFolder(ctx, a, teacher, root.ID)
		must(t, e)
		if restored.Name == "Thùng rác gốc" || !strings.Contains(restored.Name, "khôi phục") {
			t.Fatalf("name clash must be resolved, got %q", restored.Name)
		}
		if live() != before-1 {
			t.Fatal("restoring the folder brings back its two questions, not the one deleted on its own")
		}
		back, e := qb.Get(ctx, a, teacher, q2.ID)
		must(t, e)
		if back.FolderID == nil || *back.FolderID != child.ID {
			t.Fatal("question must return to its subfolder")
		}
		must(t, qb.Delete(ctx, a, teacher, q1.ID))
		_, e = qb.RestoreFolder(ctx, a, teacher, again.ID)
		if e == nil {
			t.Fatal("a live folder is not in the trash")
		}
		rq, e := qb.RestoreQuestion(ctx, a, teacher, alone.ID)
		must(t, e)
		if rq.FolderID == nil || *rq.FolderID != root.ID {
			t.Fatal("a question deleted alone returns to its folder when the folder still exists")
		}

		// Purge: nothing is removed early, everything past 15 days is.
		_, _, e = qb.PurgeTrash(ctx, a)
		must(t, e)
		trash, e = qb.Trash(ctx, a, teacher)
		must(t, e)
		if len(trash.Questions) != 1 {
			t.Fatalf("a fresh deletion must survive the purge: %+v", trash)
		}
		_, e = qb.DeleteFolder(ctx, a, teacher, root.ID)
		must(t, e)
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE questions SET deleted_at=now()-interval '16 days' WHERE teacher_id=? AND deleted_at IS NOT NULL", teacher.User.ID).Error
		}))
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("UPDATE question_folders SET deleted_at=now()-interval '16 days' WHERE teacher_id=? AND deleted_at IS NOT NULL", teacher.User.ID).Error
		}))
		nq, nf, e := qb.PurgeTrash(ctx, a)
		must(t, e)
		if nq < 3 || nf < 2 {
			t.Fatalf("purged %d questions and %d folders", nq, nf)
		}
		trash, e = qb.Trash(ctx, a, teacher)
		must(t, e)
		if len(trash.Folders) != 0 || len(trash.Questions) != 0 {
			t.Fatalf("trash must be empty after the purge: %+v", trash)
		}
		if _, e = qb.RestoreFolder(ctx, a, teacher, root.ID); e == nil {
			t.Fatal("a purged folder cannot be restored")
		}
		var wiped int64
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Model(&questionbank.Question{}).Where("id IN ? AND purged_at IS NOT NULL AND content='[đã xóa]' AND folder_id IS NULL", []uuid.UUID{q1.ID, q2.ID, alone.ID}).Count(&wiped).Error
		}))
		if wiped != 3 {
			t.Fatalf("%d of 3 purged questions were wiped", wiped)
		}
		if _, e = qb.RestoreQuestion(ctx, a, teacher, q1.ID); e == nil {
			t.Fatal("a purged question cannot be restored")
		}
	})
	t.Run("teacher_overview_lists_work_waiting_and_results_per_class", func(t *testing.T) {
		report := &reporting.Service{Store: store}
		got, e := report.TeacherOverview(ctx, a, ps["teacher"])
		must(t, e)
		// Every essay in this fixture was already graded, so nothing is waiting.
		if got.ToGradeTotal != 0 {
			t.Fatalf("nothing should be waiting for a grade, got %d", got.ToGradeTotal)
		}
		// Both exams end within three days and one of the two students has not handed in.
		if len(got.ClosingSoon) != 2 {
			t.Fatalf("closing soon = %+v, want the two exams ending soon", got.ClosingSoon)
		}
		for _, item := range got.ClosingSoon {
			if item.Recipients != 2 || item.Submitted != 1 || item.NotDone != 1 {
				t.Fatalf("closing item %+v, want 1 of 2 handed in", item)
			}
		}
		if len(got.Groups) == 0 || got.Groups[0].ClassName != "Lớp ảnh" || got.Groups[0].Exams != 2 || got.Groups[0].Students != 2 || got.Groups[0].Graded != 2 {
			t.Fatalf("groups = %+v, want the photo class with its exams and students", got.Groups)
		}
		if got.Attention == nil || got.HardQuestions == nil || got.EasyQuestions == nil {
			t.Fatalf("empty lists must be arrays, not null: %+v", got)
		}
		book, e := report.ExportTeacherReport(ctx, a, ps["teacher"])
		must(t, e)
		if len(book) < 1000 || string(book[:2]) != "PK" {
			t.Fatalf("export is not an xlsx file (%d bytes)", len(book))
		}
		if _, e := report.TeacherOverview(ctx, a, ps["student"]); e == nil {
			t.Fatal("students must not read the teacher overview")
		}
		if _, e := report.ExportTeacherReport(ctx, a, ps["student"]); e == nil {
			t.Fatal("students must not export the teacher report")
		}
	})

	t.Run("review_list_uses_visible_attempts_and_practice_keeps_images", func(t *testing.T) {
		plain := newQuestion("SINGLE_CHOICE", "Câu tự ôn không có hình")
		full := newQuestion("SINGLE_CHOICE", "Cho hàm số f(x)=x². Tìm đạo hàm.")
		full, e = qb.UploadImage(ctx, a, ps["teacher"], full.ID, figurePNG.Bytes(), "QUESTION")
		must(t, e)
		in := input("Bài 4/10 để tự ôn", "")
		in.Questions = []exams.ItemInput{{QuestionID: plain.ID, Points: 4, Order: 0}, {QuestionID: choice.ID, Points: 3, Order: 1}, {QuestionID: full.ID, Points: 3, Order: 2}}
		in.Settings.AnswerReleasePolicy = "AFTER_SUBMIT"
		var reviewExam exams.Exam
		call(t, "POST", "/exams", "teacher", in, 201, &reviewExam)
		call(t, "POST", "/exams/"+reviewExam.ID.String()+"/publish", "teacher", nil, 201, nil)
		var reviewAttempt exams.Attempt
		call(t, "POST", "/exams/"+reviewExam.ID.String()+"/attempts", "student", map[string]any{}, 201, &reviewAttempt)
		call(t, "POST", "/exam-attempts/"+reviewAttempt.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: plain.ID, SelectedOptionIDs: []string{"a"}}, {QuestionID: choice.ID, SelectedOptionIDs: []string{"b"}}, {QuestionID: full.ID, SelectedOptionIDs: []string{"b"}}}}, 201, nil)
		var reviews []struct {
			ID         uuid.UUID
			Percentage float64
			CanReview  bool
		}
		response := call(t, "GET", "/student/exam-reviews", "student", nil, 200, &reviews)
		found := false
		for _, item := range reviews {
			if item.ID == reviewAttempt.ID {
				found = true
				if item.Percentage != 40 || !item.CanReview {
					t.Fatalf("visible 4/10 attempt missing from review: %+v", item)
				}
			}
		}
		if !found {
			t.Fatal("immediate score was omitted until official grade publication")
		}
		if bytes.Contains(response.Body.Bytes(), []byte("correctOptionIds")) || bytes.Contains(response.Body.Bytes(), []byte("imageRef")) {
			t.Fatal("review list exposed question answers or storage IDs")
		}
		call(t, "GET", "/student/exam-reviews", "teacher", nil, 403, nil)
		call(t, "GET", "/student/exam-reviews", "classmate", nil, 200, &reviews)
		for _, item := range reviews {
			if item.ID == reviewAttempt.ID {
				t.Fatal("review list leaked another student's attempt")
			}
		}
		lockedIn := in
		lockedIn.Title = "Bài có điểm nhưng chưa mở đáp án"
		lockedIn.Settings.AnswerReleasePolicy = "NEVER"
		var lockedExam exams.Exam
		call(t, "POST", "/exams", "teacher", lockedIn, 201, &lockedExam)
		call(t, "POST", "/exams/"+lockedExam.ID.String()+"/publish", "teacher", nil, 201, nil)
		var lockedAttempt exams.Attempt
		call(t, "POST", "/exams/"+lockedExam.ID.String()+"/attempts", "student", map[string]any{}, 201, &lockedAttempt)
		call(t, "POST", "/exam-attempts/"+lockedAttempt.ID.String()+"/submit", "student", map[string]any{"answers": []exams.Answer{{QuestionID: plain.ID, SelectedOptionIDs: []string{"a"}}}}, 201, nil)
		call(t, "GET", "/student/exam-reviews", "student", nil, 200, &reviews)
		lockedFound := false
		for _, row := range reviews {
			if row.ID == lockedAttempt.ID {
				lockedFound = true
				if row.Percentage != 40 || row.CanReview {
					t.Fatal("review route bypassed answer release", row)
				}
			}
		}
		if !lockedFound {
			t.Fatal("visible score should remain listed while awaiting answer release")
		}
		coach := &learning.Service{Store: store, Exams: svc, Storage: files}
		view, err := coach.Analyze(ctx, a, ps["student"], reviewExam.ID, users["student"].ID, reviewAttempt.ID, true, false)
		must(t, err)
		encoded, err := json.Marshal(view["practiceSet"])
		must(t, err)
		var practice struct {
			ID, AttemptID uuid.UUID
			Questions     []struct {
				ID                             uuid.UUID
				Content, ImageURL, ImageLayout string
			}
		}
		must(t, json.Unmarshal(encoded, &practice))
		if len(practice.Questions) != 2 {
			t.Fatal("image mistakes were excluded from practice")
		}
		for _, q := range practice.Questions {
			if q.ImageURL == "" {
				t.Fatal("practice image URL missing")
			}
			if q.ID == choice.ID && (q.Content == "" || q.ImageLayout != "FIGURE") {
				t.Fatal("illustration lost its text")
			}
			if q.ID == full.ID && (q.Content != "" || q.ImageLayout != "QUESTION") {
				t.Fatal("full-question image layout lost")
			}
		}
		_, err = coach.MutatePractice(ctx, a, ps["student"], practice.ID, uuid.Nil, "start", learning.PracticeInput{AttemptID: practice.AttemptID, Mode: "EASY"})
		must(t, err)
		hint, err := coach.MutatePractice(ctx, a, ps["student"], practice.ID, choice.ID, "hint", learning.PracticeInput{AttemptID: practice.AttemptID})
		must(t, err)
		if !strings.Contains(fmt.Sprint(hint["message"]), "đạo hàm") {
			t.Fatal("hint ignored the question")
		}
	})
	_ = academic.Term{}
}
