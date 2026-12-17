package learning

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/google/uuid"
)

func mcq(objective uuid.UUID, content, explanation string) Question {
	return Question{
		Question: exams.Question{
			QuestionID: uuid.New(), Type: "SINGLE_CHOICE", Content: content, Explanation: explanation, Points: 1, TopicName: "Đạo hàm",
			Options:          []questionbank.Option{{ID: "a", Label: "A", Text: "một"}, {ID: "b", Label: "B", Text: "không"}},
			CorrectOptionIDs: []string{"a"},
		},
		ObjectiveID: objective,
	}
}

func picked(q Question, option string) exams.Answer {
	return exams.Answer{QuestionID: q.QuestionID, SelectedOptionIDs: []string{option}}
}

func TestWrongByObjectiveGroupsOnlyRealMistakes(t *testing.T) {
	derivative, limit := uuid.New(), uuid.New()
	right, wrong1, wrong2 := mcq(derivative, "Đúng", ""), mcq(derivative, "Sai 1", ""), mcq(limit, "Sai 2", "")
	excluded := mcq(limit, "Bị loại", "")
	excluded.FaultPolicy = "EXCLUDE"
	groups := wrongByObjective([]Question{right, wrong1, wrong2, excluded}, []exams.Answer{picked(right, "a"), picked(wrong1, "b"), picked(wrong2, "b"), picked(excluded, "b")})
	if len(groups[derivative]) != 1 || groups[derivative][0].QuestionID != wrong1.QuestionID || len(groups[limit]) != 1 || groups[limit][0].QuestionID != wrong2.QuestionID {
		t.Fatalf("unexpected grouping: %+v", groups)
	}
}

func TestExamReviewAreaIsUsableWithoutAnyAI(t *testing.T) {
	objective := uuid.New()
	q1, q2 := mcq(objective, "Câu 1", "Đạo hàm của x là 1."), mcq(objective, "Câu 2", "")
	attempt := uuid.New()
	area := examReviewArea(attempt, objective, "Đạo hàm", []Question{q1, q2}, 4, 50)
	if area.SourceType != "EXAM_REVIEW" || area.MissedCount != 2 || area.TotalQuestions != 4 || len(area.QuestionIDs) != 2 {
		t.Fatalf("unexpected area: %+v", area)
	}
	if !strings.Contains(area.Diagnosis, "2/4") || area.ReviewSummary == "" {
		t.Fatalf("diagnosis and review must be filled: %+v", area)
	}
	if len(area.KeyPoints) != 1 || area.KeyPoints[0] != "Đạo hàm của x là 1." {
		t.Fatalf("teacher explanations become the key points: %v", area.KeyPoints)
	}
	if area.SourceReferences == nil || len(area.SourceReferences) != 0 {
		t.Fatal("an exam-only area must never claim a document source")
	}
	if again := examReviewArea(attempt, objective, "Đạo hàm", []Question{q1}, 4, 50); area.ID == uuid.Nil || again.ID != area.ID {
		t.Fatal("the area id must be stable for the same attempt and objective")
	}
}

func TestMistakePracticeKeepsOwnQuestionsAndFrozenImages(t *testing.T) {
	objective := uuid.New()
	wrong, withImage, right := mcq(objective, "Sai", "x"), mcq(objective, "Có ảnh", ""), mcq(objective, "Đúng", "")
	withImage.ImageEnabled = true
	imageID := uuid.New()
	withImage.ImageObjectID = &imageID
	withImage.ImageLayout = "FIGURE"
	got := mistakePractice([]Question{wrong, withImage, right}, []exams.Answer{picked(wrong, "b"), picked(withImage, "b"), picked(right, "a")})
	if len(got) != 2 || got[0].QuestionID != wrong.QuestionID || got[1].QuestionID != withImage.QuestionID {
		t.Fatalf("want both wrong questions, including the image, got %+v", got)
	}
	if got[1].ImageRef == nil || *got[1].ImageRef != imageID || got[1].ImageLayout != "FIGURE" || !got[1].ImageEnabled {
		t.Fatal("practice lost the frozen question image")
	}
	if got[0].SourceType != "EXAM_MISTAKE" || got[0].Order != 1 {
		t.Fatalf("practice question must be tagged and ordered: %+v", got[0])
	}
	if practiceTypeFor(got) != "WRONG_QUESTIONS" {
		t.Fatal("a set made of the student's own mistakes is a WRONG_QUESTIONS set")
	}
}

func TestPracticeTypeFor(t *testing.T) {
	if practiceTypeFor(nil) != "SOURCE_REGION" {
		t.Error("empty set defaults to SOURCE_REGION")
	}
	ai := Question{SourceType: "EXAM_REVIEW"}
	own := Question{SourceType: "EXAM_MISTAKE"}
	if practiceTypeFor([]Question{ai}) != "SOURCE_REGION" || practiceTypeFor([]Question{own, ai}) != "SOURCE_REGION" {
		t.Error("any generated question makes it a SOURCE_REGION set")
	}
	if practiceTypeFor([]Question{own, own}) != "WRONG_QUESTIONS" {
		t.Error("only own mistakes makes it WRONG_QUESTIONS")
	}
}

func TestExamStudyInputSendsOnlyWhatTheStudentMaySee(t *testing.T) {
	objective, imageOnly := uuid.New(), uuid.New()
	wrong := mcq(objective, strings.Repeat("dài ", 400), strings.Repeat("giải thích ", 200))
	photo := mcq(imageOnly, "Xem hình", "")
	photo.ImageEnabled = true
	areas := []WeakArea{
		{ID: uuid.New(), TopicName: "Đạo hàm", QuestionIDs: []uuid.UUID{wrong.QuestionID}},
		{ID: uuid.New(), TopicName: "Hình", QuestionIDs: []uuid.UUID{photo.QuestionID}},
	}
	input, usable := examStudyInput(areas, []Question{wrong, photo}, []exams.Answer{picked(wrong, "b"), picked(photo, "b")})
	if len(usable) != 1 || usable[0].ID != areas[0].ID {
		t.Fatalf("image-only areas cannot be sent to AI: %+v", usable)
	}
	encoded, _ := json.Marshal(input)
	text := string(encoded)
	for _, want := range []string{`"correctAnswer":["một"]`, `"studentAnswer":["không"]`, "teacherExplanation"} {
		if !strings.Contains(text, want) {
			t.Errorf("input lacks %s: %s", want, text)
		}
	}
	if len([]rune(text)) > 4000 {
		t.Errorf("long fields must be clipped, input is %d runes", len([]rune(text)))
	}
}

func TestExamStudyInputHonoursTheQuestionBudget(t *testing.T) {
	objective := uuid.New()
	qs, ids := []Question{}, []uuid.UUID{}
	for i := 0; i < maxExamPromptQuestions+8; i++ {
		q := mcq(objective, "Câu", "")
		qs, ids = append(qs, q), append(ids, q.QuestionID)
	}
	_, usable := examStudyInput([]WeakArea{{ID: uuid.New(), QuestionIDs: ids}}, qs, nil)
	if len(usable) != 1 || len(usable[0].QuestionIDs) != maxExamPromptQuestions {
		t.Fatalf("prompt must be capped at %d questions, got %d", maxExamPromptQuestions, len(usable[0].QuestionIDs))
	}
}

func TestExamStudyGenerationSchemaAvoidsBoundsButValidationSchemaKeepsThem(t *testing.T) {
	generation, _ := json.Marshal(examStudySchema(false))
	if strings.Contains(string(generation), `"maxItems"`) || strings.Contains(string(generation), `"minItems"`) {
		t.Fatal("Gemini rejects deeply bounded schemas; bounds belong to validation")
	}
	validation, _ := json.Marshal(examStudySchema(true))
	if !strings.Contains(string(validation), `"maxItems"`) {
		t.Fatal("the validation schema must enforce bounds")
	}
	if strings.Contains(string(generation), "sourceReferences") {
		t.Fatal("an exam-only schema must not ask for document citations")
	}
}

type fixtureArea struct {
	area WeakArea
	wrng Question
}

func fixture() (fixtureArea, []Question) {
	objective := uuid.New()
	wrong := mcq(objective, "Đạo hàm của x là gì?", "Bằng 1")
	area := examReviewArea(uuid.New(), objective, "Đạo hàm", []Question{wrong}, 2, 50)
	return fixtureArea{area, wrong}, []Question{wrong, mcq(objective, "Giới hạn của 1/x?", "")}
}

func goodOutput(f fixtureArea) map[string]any {
	return map[string]any{
		"summary": "Cần ôn lại quy tắc đạo hàm cơ bản.",
		"areas": []any{map[string]any{
			"id": f.area.ID, "diagnosis": "Có thể đã nhầm đạo hàm với nguyên hàm.", "reviewSummary": "Đạo hàm của x theo x bằng 1.",
			"keyPoints": []string{"Quy tắc lũy thừa"}, "questionIds": []uuid.UUID{f.wrng.QuestionID},
			"questions": []any{map[string]any{
				"content": "Đạo hàm của 3x là gì?", "explanation": "Hệ số nhân ra ngoài nên bằng 3.",
				"options":          []map[string]string{{"id": "a", "label": "A", "text": "3"}, {"id": "b", "label": "B", "text": "0"}, {"id": "c", "label": "C", "text": "x"}, {"id": "d", "label": "D", "text": "1"}},
				"correctOptionIds": []string{"a"},
			}},
		}},
	}
}

func encode(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestValidateExamStudyOutputAcceptsGoodOutput(t *testing.T) {
	f, exam := fixture()
	g, err := validateExamStudyOutput(encode(t, goodOutput(f)), []WeakArea{f.area}, exam, uuid.New())
	if err != nil || len(g.Areas) != 1 || g.Areas[0].Questions[0].Content != "Đạo hàm của 3x là gì?" {
		t.Fatalf("good output rejected: %v", err)
	}
}

func TestValidateExamStudyOutputRejectsUnsafeOutput(t *testing.T) {
	f, exam := fixture()
	area := func(out map[string]any) map[string]any { return out["areas"].([]any)[0].(map[string]any) }
	question := func(out map[string]any) map[string]any { return area(out)["questions"].([]any)[0].(map[string]any) }
	for name, mutate := range map[string]func(map[string]any){
		"unknown area":                 func(o map[string]any) { area(o)["id"] = uuid.New() },
		"question from another area":   func(o map[string]any) { area(o)["questionIds"] = []uuid.UUID{uuid.New()} },
		"no question referenced":       func(o map[string]any) { area(o)["questionIds"] = []uuid.UUID{} },
		"duplicate question reference": func(o map[string]any) { id := f.wrng.QuestionID; area(o)["questionIds"] = []uuid.UUID{id, id} },
		"too short summary":            func(o map[string]any) { o["summary"] = "ngắn" },
		"empty diagnosis":              func(o map[string]any) { area(o)["diagnosis"] = "" },
		"no practice question":         func(o map[string]any) { area(o)["questions"] = []any{} },
		"three practice questions": func(o map[string]any) {
			q := question(o)
			area(o)["questions"] = []any{q, q, q}
		},
		"copies an exam question":    func(o map[string]any) { question(o)["content"] = "Đạo hàm của x là gì?" },
		"missing explanation":        func(o map[string]any) { question(o)["explanation"] = "" },
		"no correct answer":          func(o map[string]any) { question(o)["correctOptionIds"] = []string{"z"} },
		"three options":              func(o map[string]any) { question(o)["options"] = question(o)["options"].([]map[string]string)[:3] },
		"unexpected field":           func(o map[string]any) { o["sourceReferences"] = []any{} },
		"fewer areas than requested": func(o map[string]any) { o["areas"] = []any{} },
	} {
		out := goodOutput(f)
		mutate(out)
		if _, err := validateExamStudyOutput(encode(t, out), []WeakArea{f.area}, exam, uuid.New()); err == nil {
			t.Errorf("%s: output must be rejected", name)
		}
	}
}

func TestValidateExamStudyOutputRejectsRepeatedPracticeQuestions(t *testing.T) {
	f, exam := fixture()
	out := goodOutput(f)
	a := out["areas"].([]any)[0].(map[string]any)
	q := a["questions"].([]any)[0]
	a["questions"] = []any{q, q}
	if _, err := validateExamStudyOutput(encode(t, out), []WeakArea{f.area}, exam, uuid.New()); err == nil {
		t.Fatal("the same practice question twice must be rejected")
	}
}

func TestPathForExamReviewDoesNotSendTheStudentToNonexistentMaterial(t *testing.T) {
	f, _ := fixture()
	path := pathFor([]WeakArea{f.area})
	if len(path.Steps) != 1 || path.TotalDurationMinutes != 15 {
		t.Fatalf("unexpected path: %+v", path)
	}
	for _, step := range path.Steps[0].Activities {
		if strings.Contains(strings.ToLower(step), "tài liệu") {
			t.Fatalf("exam-only step mentions course material: %q", step)
		}
	}
}

func TestExamStudyPromptForbidsInventedSources(t *testing.T) {
	prompt := examStudyPrompt(map[string]any{"areas": []any{}})
	for _, want := range []string{"không bịa tên tài liệu", "hỏi giáo viên", "chỉ từ chính bài thi"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
}
