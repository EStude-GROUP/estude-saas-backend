package exams

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"sort"
	"strconv"
)

func version(id, student uuid.UUID, count int) int {
	if count <= 1 {
		return 1
	}
	h := sha256.Sum256([]byte(id.String() + ":" + student.String() + ":exam-version"))
	return int(binary.BigEndian.Uint32(h[:4])%uint32(count)) + 1
}
func examCode(id, student uuid.UUID, count int) *string {
	if count <= 1 {
		return nil
	}
	v := fmt.Sprintf("%03d", version(id, student, count))
	return &v
}
func shuffled[T any](rows []T, seed string) []T {
	out := append([]T{}, rows...)
	h := sha256.Sum256([]byte(seed))
	state := binary.BigEndian.Uint32(h[:4])
	for i := len(out) - 1; i > 0; i-- {
		state = state*1664525 + 1013904223
		j := int(state % uint32(i+1))
		out[i], out[j] = out[j], out[i]
	}
	return out
}
func (s *Service) attemptView(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, v Exam, a Attempt, teacher bool) (map[string]any, error) {
	return s.attemptProjection(ctx, tx, t, p, v, a, teacher, true)
}

// Summary readers use the identical score/release policy without signing question images.
func (s *Service) attemptProjection(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, v Exam, a Attempt, teacher, withQuestions bool) (map[string]any, error) {
	m := asMap(a)
	m["officialResultPublished"] = false
	m["questionRecoveryApplied"] = false
	m["passed"] = nil
	canResume := a.Status == "IN_PROGRESS" && s.now().Before(a.ExpiresAt) && s.continuation(tx, v, a) == nil
	m["canResume"] = canResume
	// The client countdown follows the server clock that enforces the deadline.
	m["serverNow"] = s.now()
	if s.LearningReviewProjection != nil {
		review, e := s.LearningReviewProjection(tx, v.ID, a.StudentID, teacher)
		if e != nil {
			return nil, e
		}
		m["teacherReview"] = review
	}

	m["reviewRequired"] = a.Status == "IN_PROGRESS" && !canResume
	_, learnErr := s.learning(tx, p, v)
	current := learnErr == nil
	m["historyOnly"] = !teacher && !current
	r, e := rec(tx, v.ID, a.StudentID)
	if e != nil {
		return nil, e
	}
	effective, e := effective(v, r)
	if e != nil {
		return nil, e
	}
	qs, e := decodeQuestions(a.QuestionSnapshot)
	if e != nil {
		return nil, e
	}
	hasEssay, recovered := false, false
	for _, q := range qs {
		hasEssay = hasEssay || q.Type == "ESSAY"
		recovered = recovered || q.QuestionResolution != ""
	}
	m["questionRecoveryApplied"] = recovered
	var pub *Publication
	pendingPublish := false
	root := v.ID
	if v.MakeupOfExamID != nil {
		root = *v.MakeupOfExamID
	}
	var g gradebook.Grade
	err := tx.Joins("JOIN grade_items i ON i.id=student_grades.grade_item_id").Where("i.source_type='EXAM' AND i.source_id=? AND student_grades.student_id=?", root, a.StudentID).Take(&g).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return nil, err
	}
	if g.PublishedSourceAttemptID != nil && *g.PublishedSourceAttemptID == a.ID {
		var publication Publication
		e := tx.Where("attempt_id=?", a.ID).Order("sequence DESC").Take(&publication).Error
		if e == nil {
			pub = &publication
		} else if e != gorm.ErrRecordNotFound {
			return nil, e
		}
	}
	pendingPublish = g.PublicationStatus == "DRAFT" && g.PublishedAt != nil
	showScore := teacher || a.Status == "SUBMITTED" && (pub != nil || !hasEssay && !recovered && current && v.Settings.ShowScoreImmediately)
	showAnswers := teacher
	answerReleaseMessage := "Giáo viên chưa cho phép phát hành đáp án. Phân tích AI chỉ khả dụng khi đáp án được mở."
	if !teacher && a.Status == "SUBMITTED" && !pendingPublish {
		switch v.Settings.AnswerReleasePolicy {
		case "AFTER_SUBMIT":
			showAnswers = true
		case "AFTER_EXAM_END":
			showAnswers = !s.now().Before(effective.Settings.EndsAt)
			answerReleaseMessage = "Đáp án và phân tích AI được mở sau khi kết thúc thời gian làm bài của bạn. Hiện điểm ngay sau khi nộp không đồng nghĩa với mở đáp án."
		case "AFTER_RESULT_PUBLISHED":
			showAnswers = pub != nil && g.PublicationStatus == "PUBLISHED" && !s.now().Before(effective.Settings.EndsAt)
			answerReleaseMessage = "Đáp án và phân tích AI được mở sau khi giáo viên công bố điểm và kết thúc thời gian làm bài của bạn."
		}
	}
	if !teacher && pendingPublish {
		answerReleaseMessage = "Giáo viên đang điều chỉnh kết quả. Đáp án và phân tích AI sẽ mở lại sau khi kết quả được công bố."
	}
	if !teacher && a.Status != "SUBMITTED" {
		answerReleaseMessage = "Bạn cần nộp bài trước khi xem đáp án và phân tích AI."
	}
	if showAnswers {
		answerReleaseMessage = ""
	}
	m["answersReleased"] = showAnswers
	m["answerReleaseMessage"] = answerReleaseMessage
	visibleScore := a.Score
	if !showScore {
		visibleScore = nil
	}
	if !teacher && pub != nil {
		visibleScore = &pub.Score
		m["gradingStatus"] = "FINALIZED"
		m["officialResultPublished"] = true
	}
	m["score"] = visibleScore
	if !showScore || pendingPublish {
		m["correctCount"] = nil
	}
	if !teacher && pub != nil {
		m["correctCount"] = pub.CorrectCount
	}
	if visibleScore != nil && v.Settings.PassingScore != nil {
		m["passed"] = *visibleScore >= *v.Settings.PassingScore
	}
	if !withQuestions {
		return m, nil
	}
	if teacher {
		m["manualGrades"] = a.ManualGrades
		m["finalizedBy"] = a.FinalizedBy
	} else if pub != nil {
		feedback := []map[string]any{}
		for _, g := range pub.ManualGrades {
			if g.Feedback != "" {
				feedback = append(feedback, map[string]any{"questionId": g.QuestionID, "feedback": g.Feedback})
			}
		}
		m["essayFeedback"] = feedback
	}
	if !teacher && pub != nil {
		qs, e = decodeQuestions(pub.Questions)
		if e != nil {
			return nil, e
		}
	}
	seed := v.ID.String() + ":student:" + a.StudentID.String()
	if v.Settings.ExamVersionCount > 1 {
		seed = v.ID.String() + ":version:" + strconv.Itoa(version(v.ID, a.StudentID, v.Settings.ExamVersionCount))
	}
	if v.Settings.ShuffleQuestions {
		qs = shuffled(qs, seed+":questions")
		qs = keepThptPartOrder(qs)
	}
	presented := []map[string]any{}
	for i, q := range qs {
		options := append([]questionbank.Option{}, q.Options...)
		if v.Settings.ShuffleAnswers && q.Type != "TRUE_FALSE_SET" {
			options = shuffled(options, seed+":question:"+q.QuestionID.String()+":answers")
		}
		for k := range options {
			options[k].Label = strconv.Itoa(k + 1)
			if k < 26 {
				options[k].Label = string(rune('A' + k))
			}
			if q.Type == "TRUE_FALSE_SET" && k < 26 {
				options[k].Label = string(rune('a' + k)) // statements of a THPT Đúng/Sai question are a), b), c), d)
			}
		}
		question := map[string]any{"id": q.QuestionID, "subjectId": q.SubjectID, "subjectName": q.SubjectName, "topicId": q.TopicID, "topicName": q.TopicName, "content": q.Content, "type": q.Type, "options": options, "imageEnabled": q.ImageEnabled, "imageLayout": q.ImageLayout, "imageUrl": nil, "answerMode": answerModeOf(q)}
		if !teacher && q.ImageEnabled && q.ImageLayout != "FIGURE" {
			question["content"] = ""
		}
		if q.ImageObjectID != nil {
			if s.Storage == nil {
				return nil, identity.ErrStorageUnavailable
			}
			u, e := s.Storage.AccessQuestionTx(ctx, tx, t, *q.ImageObjectID)
			if e != nil {
				return nil, e
			}
			question["imageUrl"] = u
		}
		if showAnswers {
			question["correctOptionIds"] = q.CorrectOptionIDs
			question["explanation"] = q.Explanation
		}
		item := map[string]any{"questionId": q.QuestionID, "points": q.Points, "order": i, "question": question}
		if q.FaultPolicy != "" {
			item["faultPolicy"] = q.FaultPolicy
		}
		presented = append(presented, item)
	}
	files, e := answerFilesView(tx, a.ID)
	if e != nil {
		return nil, e
	}
	m["answerFiles"] = files
	exam := asMap(v)
	exam["settings"] = effective.Settings
	exam["questions"] = presented
	exam["totalPoints"] = a.MaxScore
	exam["status"] = status(effective, s.now())
	if !teacher && !current {
		exam["description"] = ""
		exam["topicName"] = ""
	}
	m["exam"] = exam
	m["serverNow"] = s.now()
	return m, nil
}

// thptPartRank orders the parts of a THPT-format paper: I multiple choice, II Đúng/Sai, III short answer.
func thptPartRank(t string) int {
	switch t {
	case "TRUE_FALSE_SET":
		return 2
	case "SHORT_ANSWER":
		return 3
	case "ESSAY":
		return 4
	}
	return 1
}

// keepThptPartOrder keeps shuffled questions inside their official part when the paper
// uses the THPT-only types; papers without them keep the plain shuffle.
func keepThptPartOrder(qs []Question) []Question {
	grouped := false
	for _, q := range qs {
		grouped = grouped || q.Type == "TRUE_FALSE_SET" || q.Type == "SHORT_ANSWER"
	}
	if !grouped {
		return qs
	}
	sort.SliceStable(qs, func(i, j int) bool { return thptPartRank(qs[i].Type) < thptPartRank(qs[j].Type) })
	return qs
}
