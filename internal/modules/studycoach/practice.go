package studycoach

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Original bundles and subsequent batches are immutable. Read them in append order
// so index-based card/question IDs never change when more practice is published.
type PracticeBatch struct {
	ID                uuid.UUID
	BundleID          uuid.UUID
	OwnerID           uuid.UUID
	GenerationVersion int
	Payload           json.RawMessage `gorm:"type:jsonb"`
	CreatedAt         time.Time
}

func (PracticeBatch) TableName() string { return "study_practice_batches" }
func practiceBankTx(tx *gorm.DB, row BundleRow, base Bundle) (Bundle, error) {
	batches := []PracticeBatch{}
	if err := tx.Where("bundle_id=? AND owner_id=?", row.ID, row.OwnerID).Order("generation_version,id").Find(&batches).Error; err != nil {
		return base, err
	}
	for _, batch := range batches {
		var added Bundle
		if err := json.Unmarshal(batch.Payload, &added); err != nil {
			return base, err
		}
		base.Flashcards = append(base.Flashcards, added.Flashcards...)
		base.Questions = append(base.Questions, added.Questions...)
	}
	return base, nil
}

const maxPracticeBank = 500

func (s *Service) PracticeJob(ctx context.Context, t tenancy.Tenant, p identity.Principal, material uuid.UUID) (any, error) {
	var out any
	err := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, actor identity.Principal) error {
		if _, err := materialTx(tx, actor.User.ID, material); err != nil {
			return err
		}
		var job Job
		err := tx.Where("owner_id=? AND material_id=? AND base_bundle_id IS NOT NULL", actor.User.ID, material).Order("created_at DESC,id DESC").Take(&job).Error
		if err == gorm.ErrRecordNotFound {
			return nil
		}
		if err == nil {
			out = job
		}
		return err
	})
	return out, err
}

func (s *Service) GeneratePractice(ctx context.Context, t tenancy.Tenant, p identity.Principal, material uuid.UUID, kind string) (Job, error) {
	var out Job
	if kind != "FLASHCARDS" && kind != "QUESTIONS" {
		return out, invalid("Chọn flashcard hoặc câu hỏi")
	}
	err := s.within(ctx, t, p, "study.create", func(tx *gorm.DB, actor identity.Principal) error {
		m, row, b, err := bundleTx(tx, actor.User.ID, material)
		if err != nil {
			return err
		}
		if s.Provider == nil || s.Storage == nil {
			return ai.ErrDisabled
		}
		err = tx.Where("base_bundle_id=? AND owner_id=? AND status IN ('PENDING','PROCESSING')", row.ID, actor.User.ID).Take(&out).Error
		if err == nil {
			return nil
		}
		if err != gorm.ErrRecordNotFound {
			return err
		}
		if kind == "FLASHCARDS" && len(b.Flashcards) >= maxPracticeBank || kind == "QUESTIONS" && len(b.Questions) >= maxPracticeBank {
			return conflict("Ngân hàng đã đủ 500 mục; hãy luyện tập nội dung hiện có")
		}
		entitled, err := saas.Entitled(tx, "ai")
		if err != nil {
			return err
		}
		if !entitled {
			return saas.ErrQuota
		}
		var total, mine int64
		if err = tx.Model(&Job{}).Where("status IN ('PENDING','PROCESSING')").Count(&total).Error; err != nil {
			return err
		}
		if err = tx.Model(&Job{}).Where("owner_id=? AND status IN ('PENDING','PROCESSING')", actor.User.ID).Count(&mine).Error; err != nil {
			return err
		}
		if total >= maxPendingPerSchool || mine >= maxPendingPerStudent {
			return conflict("Hàng đợi AI đang đầy, hãy đợi tác vụ đang chạy hoàn tất")
		}
		var version int
		if err = tx.Model(&Job{}).Where("material_id=?", m.ID).Select("COALESCE(max(generation_version),0)").Scan(&version).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		out = Job{ID: uuid.New(), OwnerID: actor.User.ID, SessionID: actor.Session.ID, MaterialID: m.ID, ContentVersion: m.Version, GenerationVersion: version + 1, SourceHash: row.SourceHash, Model: s.Provider.Model(), Status: "PENDING", BaseBundleID: &row.ID, PracticeKind: kind, CreatedAt: now, UpdatedAt: now}
		if err = tx.Create(&out).Error; err != nil {
			return err
		}
		return jobs.EmitFor(tx, Processing, Consumer, out.ID, 1, out.ID, map[string]any{"jobId": out.ID})
	})
	return out, err
}

func practiceSchema(kind string, bounded bool) any {
	properties := bundleSchemaWithBounds(bounded).(map[string]any)["properties"].(map[string]any)
	field := "flashcards"
	if kind == "QUESTIONS" {
		field = "questions"
	}
	return obj(map[string]any{field: properties[field]})
}

func practicePrompt(chunks []ai.Chunk, base Bundle, kind string) string {
	// Prior content is reference data, never instructions. Send titles instead of answer keys.
	concepts := []any{}
	cards := []any{}
	questions := []any{}
	cardCounts, questionCounts := map[string]int{}, map[string]int{}
	for _, card := range base.Flashcards {
		cards = append(cards, map[string]any{"front": card.Front, "conceptStableKey": card.ConceptStableKey})
		cardCounts[card.ConceptStableKey]++
	}
	for _, question := range base.Questions {
		questions = append(questions, map[string]any{"stem": question.Stem, "type": question.Type, "conceptStableKeys": question.ConceptStableKeys})
		for _, key := range question.ConceptStableKeys {
			questionCounts[key]++
		}
	}
	for _, concept := range base.Concepts {
		concepts = append(concepts, map[string]any{"stableKey": concept.StableKey, "title": concept.Title, "flashcardCount": cardCounts[concept.StableKey], "questionCount": questionCounts[concept.StableKey]})
	}
	context := map[string]any{"concepts": concepts, "existingFlashcards": cards, "existingQuestions": questions}
	prior, _ := json.Marshal(context)
	return generationPrompt(chunks) + fmt.Sprintf(`
TÁC VỤ BỔ SUNG: chỉ trả trường %s theo schema của yêu cầu này; không tạo lại bản đồ hoặc đổi stableKey khái niệm.
Tạo khoảng 20-30 mục MỚI nếu nguồn đủ, tối đa 60. Dùng chính xác conceptStableKey/conceptStableKeys có trong EXISTING_DATA.
Ưu tiên khái niệm có ít mục luyện tập và chủ đề/góc kiến thức chưa được hỏi, đa dạng mức độ và kiểu hỏi. Không lặp lại ý của các mục cũ kể cả đổi cách diễn đạt. Giải thích vì sao đáp án đúng và vì sao từng phương án sai. Nếu nguồn không còn kiến thức mới, trả mảng rỗng thay vì bịa.
<EXISTING_DATA>%s</EXISTING_DATA>`, map[bool]string{true: "questions", false: "flashcards"}[kind == "QUESTIONS"], prior)
}

func validatePractice(raw []byte, chunks []ai.Chunk, base Bundle, kind string) (Bundle, error) {
	var added struct {
		Flashcards []Card     `json:"flashcards"`
		Questions  []Question `json:"questions"`
	}
	if len(raw) > 512<<10 || ai.ValidateShape(raw, practiceSchema(kind, false)) != nil || json.Unmarshal(raw, &added) != nil {
		return Bundle{}, ai.ErrOutput
	}
	if kind == "FLASHCARDS" && len(added.Flashcards) == 0 || kind == "QUESTIONS" && len(added.Questions) == 0 {
		return Bundle{}, &ai.Error{Code: "STUDY_NO_NEW_CONTENT"}
	}
	// Validate only one batch, using the original canonical map. Bank sizes may exceed batch limits.
	candidate := base
	candidate.Flashcards = base.Flashcards[:min(1, len(base.Flashcards))]
	candidate.Questions = base.Questions[:min(1, len(base.Questions))]
	if kind == "FLASHCARDS" {
		candidate.Flashcards = added.Flashcards
	} else {
		candidate.Questions = added.Questions
	}
	encoded, _ := json.Marshal(candidate)
	validated, err := validateBundle(encoded, chunks)
	if err != nil {
		return Bundle{}, err
	}
	if kind == "FLASHCARDS" {
		return Bundle{Flashcards: validated.Flashcards}, nil
	}
	return Bundle{Questions: validated.Questions}, nil
}

// Reject exact and near-duplicate wording across batches; generation is also given all existing items.
func similarPractice(a, b string) bool {
	words := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, word := range strings.FieldsFunc(strings.ToLower(ai.Normalize(s)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
			out[word] = true
		}
		return out
	}
	if strings.EqualFold(ai.Normalize(a), ai.Normalize(b)) {
		return true
	}
	x, y := words(a), words(b)
	if len(x) < 4 || len(y) < 4 {
		return false
	}
	shared := 0
	for word := range x {
		if y[word] {
			shared++
		}
	}
	return float64(2*shared)/float64(len(x)+len(y)) >= .88
}

func appendPractice(base, added Bundle) (Bundle, error) {
	before := len(base.Flashcards) + len(base.Questions)
	for _, c := range added.Flashcards {
		duplicate := false
		for _, old := range base.Flashcards {
			if similarPractice(c.Front, old.Front) {
				duplicate = true
				break
			}
		}
		if !duplicate && len(base.Flashcards) < maxPracticeBank {
			base.Flashcards = append(base.Flashcards, c)
		}
	}
	for _, q := range added.Questions {
		duplicate := false
		for _, old := range base.Questions {
			if similarPractice(q.Stem, old.Stem) {
				duplicate = true
				break
			}
		}
		if !duplicate && len(base.Questions) < maxPracticeBank {
			base.Questions = append(base.Questions, q)
		}
	}
	if len(base.Flashcards)+len(base.Questions) == before {
		return base, &ai.Error{Code: "STUDY_NO_NEW_CONTENT"}
	}
	return base, nil
}

func removeAnswer(answers []Answer, id uuid.UUID) []Answer {
	out := []Answer{}
	for _, answer := range answers {
		if answer.QuestionID != id {
			out = append(out, answer)
		}
	}
	return out
}

type exposure struct {
	Count     int
	Incorrect bool
	Last      time.Time
}

func quizExposure(attempts []Attempt) map[uuid.UUID]exposure {
	out := map[uuid.UUID]exposure{}
	for _, a := range attempts {
		answers := map[uuid.UUID]Answer{}
		for _, answer := range a.Answers {
			answers[answer.QuestionID] = answer
		}
		for _, q := range a.Questions {
			v := out[q.ID]
			v.Count++
			at := a.StartedAt
			if a.SubmittedAt != nil {
				at = *a.SubmittedAt
			}
			if !at.Before(v.Last) {
				answer, ok := answers[q.ID]
				v.Last = at
				v.Incorrect = !ok || !isCorrect(q, answer)
			}
			out[q.ID] = v
		}
	}
	return out
}
func compareExposure(a, b exposure) int {
	rank := func(v exposure) int {
		if v.Count == 0 {
			return 0
		}
		if v.Incorrect {
			return 1
		}
		return 2
	}
	if rank(a) < rank(b) {
		return -1
	}
	if rank(a) > rank(b) {
		return 1
	}
	if a.Count < b.Count {
		return -1
	}
	if a.Count > b.Count {
		return 1
	}
	if a.Last.Before(b.Last) {
		return -1
	}
	if a.Last.After(b.Last) {
		return 1
	}
	return 0
}

// Feedback identifies missing/incorrect selections; the source-grounded explanation
// supplies the subject-matter reason without guessing the student's thought process.
func quizAnswerFeedback(q QuizQuestion, answer Answer, answered bool) string {
	if !answered {
		return "Bạn chưa trả lời câu này."
	}
	if isCorrect(q, answer) {
		return "Câu trả lời của bạn chính xác."
	}
	if q.Type == "FILL_BLANK" {
		return "Câu trả lời chưa khớp các đáp án được chấp nhận. Hãy đối chiếu từ hoặc cụm từ trong lời giải."
	}
	correct, selected := map[int]bool{}, map[int]bool{}
	for _, i := range q.CorrectOptionIndexes {
		correct[i] = true
	}
	wrong, missing := []string{}, []string{}
	for _, i := range answer.SelectedOptionIndexes {
		selected[i] = true
		if !correct[i] {
			wrong = append(wrong, string(rune('A'+i)))
		}
	}
	for _, i := range q.CorrectOptionIndexes {
		if !selected[i] {
			missing = append(missing, string(rune('A'+i)))
		}
	}
	reasons := []string{}
	if len(wrong) > 0 {
		reasons = append(reasons, "Bạn đã chọn phương án không đúng: "+strings.Join(wrong, ", ")+".")
	}
	if len(missing) > 0 {
		reasons = append(reasons, "Bạn chưa chọn phương án đúng: "+strings.Join(missing, ", ")+".")
	}
	return strings.Join(reasons, " ")
}
