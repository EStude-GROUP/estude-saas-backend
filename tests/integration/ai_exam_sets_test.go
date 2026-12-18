package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestAIExamSets(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run isolated integration fixture")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated database")
	}
	ctx := context.Background()
	owner, err := database.Open(dsn)
	must(t, err)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	school := provision(t, owner, "ai-set-"+uuid.NewString()[:8], "AI exam sets")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, err := database.Open(u.String())
	must(t, err)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("exam-set-", 5), JWTIssuer: "exam-set", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	principals := map[string]identity.Principal{}
	must(t, store.Within(ctx, school, func(tx *gorm.DB) error {
		for _, name := range []string{"teacher", "other"} {
			user, err := identity.CreateUser(tx, name, name, password, "TEACHER")
			if err != nil {
				return err
			}
			if err = tx.Model(&user).Update("must_change_password", false).Error; err != nil {
				return err
			}
			users[name] = user
		}
		return nil
	}))
	for _, name := range []string{"admin", "teacher", "other"} {
		role := "teacher"
		if name == "admin" {
			role = "admin"
		}
		login, err := auth.Login(ctx, school, role, name, password, "exam-set", "127.0.0.1")
		must(t, err)
		principals[name], err = auth.Authenticate(ctx, school, login.AccessToken)
		must(t, err)
	}
	ac := &academic.Service{Store: store}
	now := time.Now().UTC()
	date := func(v time.Time) string { return v.Format("2006-01-02") }
	start := now.AddDate(0, 0, -10)
	end := start.AddDate(1, 0, 0)
	mid := start.AddDate(0, 6, 0)
	year, err := ac.SaveYear(ctx, school, principals["admin"], uuid.Nil, academic.YearInput{Name: ptr("AI Set Year"), StartsAt: ptr(date(start)), EndsAt: ptr(date(end)), Status: ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: date(start), EndsAt: date(mid)}, {StartsAt: date(mid.AddDate(0, 0, 1)), EndsAt: date(end)}}}, false)
	must(t, err)
	sub, err := ac.SaveSubject(ctx, school, principals["admin"], uuid.Nil, academic.SubjectInput{Code: ptr("AI-SET"), Name: ptr("Mathematics"), VietnameseName: ptr("Toán học")}, false)
	must(t, err)
	class, err := ac.SaveClass(ctx, school, principals["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: ptr("AI-12"), Name: ptr("Lớp AI")}, false)
	must(t, err)
	_, err = ac.SaveAssignment(ctx, school, principals["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &class.ID, SubjectID: &sub.ID, TeacherID: ptr(users["teacher"].ID)}, false)
	must(t, err)
	material, object := uuid.New(), uuid.New()
	must(t, store.Within(ctx, school, func(tx *gorm.DB) error {
		if err := tx.Exec("INSERT INTO private_objects(id,owner_id,original_name,mime_type,size,sha256,idempotency_key,reservation_id,status,purpose,sealed_token,expires_at) VALUES(?,?,'fixture.pdf','application/pdf',100,?,'ai-set-fixture',?,'READY','CONTENT',?,now()+interval '1 day')", object, users["teacher"].ID, strings.Repeat("a", 64), uuid.New(), uuid.New()).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO learning_materials(id,teacher_id,object_id,original_name,mime_type,size,status) VALUES(?,?,?,'fixture.pdf','application/pdf',100,'READY')", material, users["teacher"].ID, object).Error
	}))
	bank := &questionbank.Service{Store: store}
	svc := &ailearning.Service{Store: store, Bank: bank, Provider: &ai.Gemini{}}
	in := ailearning.ExamSetInput{Title: "Đề ôn tập", SubjectID: sub.ID, MaterialID: material, BlueprintCode: "MATH", Minutes: 45, Sections: []ailearning.ExamSetSection{{Key: "p1", Title: "Phần I", Type: "SINGLE_CHOICE", Count: 2, PointsEach: 5, Difficulty: "MIXED", Enabled: true}}, Plan: []ailearning.ExamSetUnit{{Key: "p1:easy", SectionKey: "p1", Difficulty: "EASY", Count: 1}, {Key: "p1:hard", SectionKey: "p1", Difficulty: "HARD", Count: 1}}}
	p := principals["teacher"]
	examService := &exams.Service{Store: store}
	template, err := examService.SavePrintTemplate(ctx, school, principals["admin"], uuid.Nil, exams.PrintTemplateInput{Name: "Mẫu 45 phút", Config: exams.PrintTemplateConfig{Title: "KIỂM TRA 45 PHÚT", SchoolMode: "CURRENT", DateMode: "HIDDEN", TimeMode: "HIDDEN", FontSize: 13, DurationMinutes: 45, Sections: []exams.PrintTemplateSection{{Title: "Trắc nghiệm", Type: "SINGLE_CHOICE", Count: 2, Points: 10}}}}, false)
	must(t, err)
	in.Template = &ailearning.ExamSetTemplate{ID: template.ID, Name: template.Name, Revision: template.Revision, Config: template.Config}
	first, err := svc.CreateExamSet(ctx, school, p, in, "first")
	must(t, err)
	if len(first.Units) != 2 || first.Status != "QUEUED" {
		t.Fatalf("bad queued set: %+v", first)
	}
	metadata, err := svc.ExamSets(ctx, school, p)
	must(t, err)
	if len(metadata) != 1 || metadata[0].Status != "QUEUED" || metadata[0].Quantity != 2 || metadata[0].Units[0].Job != nil {
		t.Fatal("history must expose progress without loading result payloads")
	}
	again, err := svc.CreateExamSet(ctx, school, p, in, "first")
	must(t, err)
	if again.ID != first.ID {
		t.Fatal("idempotency created another paper")
	}
	changed := in
	changed.Title = "Changed"
	if _, err = svc.CreateExamSet(ctx, school, p, changed, "first"); err == nil {
		t.Fatal("reused key with changed payload")
	}
	if _, err = svc.GetExamSet(ctx, school, principals["other"], first.ID, false); err == nil {
		t.Fatal("another teacher read private set")
	}
	_, err = svc.CreateExamSet(ctx, school, p, in, "second")
	must(t, err)
	_, err = svc.CreateExamSet(ctx, school, p, in, "third")
	must(t, err)
	if _, err = svc.CreateExamSet(ctx, school, p, in, "fourth"); err == nil {
		t.Fatal("fourth active paper accepted")
	}
	rows, err := svc.QuestionJobs(ctx, school, p)
	must(t, err)
	if len(rows) != 0 {
		t.Fatal("paper units leaked into standalone question jobs")
	}
	// Publish a worker's durable output as a fixture. No Gemini or production data is used.
	must(t, store.Within(ctx, school, func(tx *gorm.DB) error {
		op := uuid.New()
		if err := tx.Exec("INSERT INTO ai_operations(id,owner_id,kind,client_key,input_hash,reservation_id,status,lease_token,lease_until,model,embedding_model) VALUES(?,?,'QUESTIONS','fixture','fixture',?,'COMPLETED',?,now(),'fixture','fixture')", op, p.User.ID, uuid.New(), uuid.New()).Error; err != nil {
			return err
		}
		for i, unit := range first.Units {
			q := ailearning.Question{Question: questionbank.Question{Record: questionbank.Record{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, TeacherID: p.User.ID, SubjectID: sub.ID, Content: "Câu hỏi " + unit.Key, Type: "SINGLE_CHOICE", Difficulty: unit.Difficulty, Options: []questionbank.Option{{ID: "a", Label: "A", Text: "1"}, {ID: "b", Label: "B", Text: "2"}}, CorrectOptionIDs: []string{"a"}, DefaultPoints: 5, Origin: "AI"}, MaterialID: material, Status: "PENDING", Source: ailearning.Source{DocumentName: "fixture.pdf", Page: 1, Excerpt: "Nguồn câu hỏi fixture", Verification: "AI_REVIEWED"}, Revision: 1}
			payload, _ := json.Marshal(q)
			g := ailearning.Generated{ID: q.ID, TeacherID: p.User.ID, MaterialID: material, OperationID: op, SubjectID: sub.ID, Payload: payload, Status: "PENDING", Revision: 1, CreatedAt: now, UpdatedAt: now}
			if err := tx.Create(&g).Error; err != nil {
				return err
			}
			ids, _ := json.Marshal([]uuid.UUID{q.ID})
			status := "READY"
			if i == 1 {
				status = "FAILED"
			}
			if err := tx.Model(&ailearning.QuestionJob{}).Where("id=?", unit.JobID).Updates(map[string]any{"status": status, "completed": 1, "question_ids": json.RawMessage(ids)}).Error; err != nil {
				return err
			}
		}
		return nil
	}))
	partial, err := svc.GetExamSet(ctx, school, p, first.ID, false)
	must(t, err)
	if partial.Status != "FAILED" || partial.Completed != 2 {
		t.Fatal("partial failure lost progress")
	}
	if _, err = svc.ApproveExamSet(ctx, school, p, first.ID); err == nil {
		t.Fatal("failed set approved")
	}
	retried, err := svc.GetExamSet(ctx, school, p, first.ID, true)
	must(t, err)
	if retried.Units[0].Job.Status != "READY" || retried.Units[1].Job.Status != "QUEUED" || retried.Completed != 2 {
		t.Fatal("retry did not preserve completed questions")
	}
	must(t, store.Within(ctx, school, func(tx *gorm.DB) error {
		return tx.Model(&ailearning.QuestionJob{}).Where("exam_set_id=?", first.ID).Update("status", "READY").Error
	}))
	svc.BeforePublish = func(*gorm.DB) error { return errors.New("injected failure") }
	if _, err = svc.ApproveExamSet(ctx, school, p, first.ID); err == nil {
		t.Fatal("publication failure ignored")
	}
	folders, err := bank.Folders(ctx, school, p)
	must(t, err)
	if len(folders) != 0 {
		t.Fatal("failed approval left an empty folder")
	}
	svc.BeforePublish = nil
	approved, err := svc.ApproveExamSet(ctx, school, p, first.ID)
	must(t, err)
	if approved.Set.Status != "APPROVED" || len(approved.Set.Items) != 2 || approved.Set.FolderID == nil {
		t.Fatal("paper not saved completely")
	}
	replayed, err := svc.ApproveExamSet(ctx, school, p, first.ID)
	must(t, err)
	if replayed.Set.FolderID == nil || *replayed.Set.FolderID != *approved.Set.FolderID {
		t.Fatal("approval replay duplicated folder")
	}
	if len(replayed.Questions) != 2 {
		t.Fatal("approval replay lost image attachment inputs")
	}
	folders, err = bank.Folders(ctx, school, p)
	must(t, err)
	if len(folders) != 1 {
		t.Fatal("approval created duplicate folders")
	}
	saved, err := svc.SavedExamSets(ctx, school, p)
	must(t, err)
	if len(saved) != 1 || saved[0].Items[0].QuestionID != approved.Set.Items[0].QuestionID {
		t.Fatal("exam wizard cannot recover ordered saved questions")
	}
	other, err := svc.SavedExamSets(ctx, school, principals["other"])
	must(t, err)
	if len(other) != 0 {
		t.Fatal("saved paper leaked across teachers")
	}
	updatedConfig := template.Config
	updatedConfig.DurationMinutes = 60
	_, err = examService.SavePrintTemplate(ctx, school, principals["admin"], template.ID, exams.PrintTemplateInput{Name: template.Name, Config: updatedConfig, Revision: template.Revision}, false)
	must(t, err)
	snapshot, err := svc.GetExamSet(ctx, school, p, first.ID, false)
	must(t, err)
	if snapshot.Input.Template == nil || snapshot.Input.Template.Config.DurationMinutes != 45 {
		t.Fatal("admin edit changed saved template snapshot")
	}
	if _, err = svc.CreateExamSet(ctx, school, p, in, "stale-template"); err == nil {
		t.Fatal("stale template revision accepted")
	}
}
