package learning

import (
	"context"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

func (s *Service) ensureAttemptTx(tx *gorm.DB, set *PracticeSet) (PracticeAttempt, error) {
	var a PracticeAttempt
	if set.ActiveAttemptID != nil {
		e := tx.Where("id=? AND practice_set_id=? AND student_id=?", *set.ActiveAttemptID, set.ID, set.StudentID).Take(&a).Error
		return a, e
	}
	if len(set.Questions) == 0 {
		return a, invalid("Bộ câu luyện chưa sẵn sàng")
	}
	qs, e := s.effectivePracticeTx(tx, *set)
	if e != nil {
		return a, e
	}
	a = PracticeAttempt{ID: stable("practice-attempt", set.ID, 1), PracticeSetID: set.ID, StudentID: set.StudentID, AttemptNumber: 1, QuestionSnapshot: qs, SnapshotVersion: digest(qs), GradingVersion: gradingVersion, Answers: []exams.Answer{}, Status: "READY", Assistance: "NO_SYSTEM_HINTS", Mode: "UNSPECIFIED", PracticeType: practiceTypeFor(qs), HintQuestionIDs: []uuid.UUID{}, CreatedAt: s.now()}
	if e = tx.Create(&a).Error; e != nil {
		return a, e
	}
	set.ActiveAttemptID = &a.ID
	e = tx.Model(set).Update("active_attempt_id", a.ID).Error
	return a, e
}

// practiceTypeFor: a set made only of the student's own mistakes is WRONG_QUESTIONS.
func practiceTypeFor(qs []Question) string {
	if len(qs) == 0 {
		return "SOURCE_REGION"
	}
	for _, q := range qs {
		if q.SourceType != sourceExamMistake {
			return "SOURCE_REGION"
		}
	}
	return "WRONG_QUESTIONS"
}
func (s *Service) effectivePracticeTx(tx *gorm.DB, set PracticeSet) ([]Question, error) {
	qs := append([]Question{}, set.Questions...)
	reviews := []Review{}
	if e := tx.Where("analysis_id=? AND target_key LIKE 'QUESTION:%'", set.AnalysisID).Find(&reviews).Error; e != nil {
		return nil, e
	}
	for i, q := range qs {
		for _, r := range reviews {
			if r.TargetKey == "QUESTION:"+q.QuestionID.String() && r.OriginalText == q.Content {
				if r.Decision == "REJECTED" {
					return nil, conflict("Giáo viên đã bác bỏ câu luyện; cần bộ câu mới")
				}
				if r.EffectiveText != nil {
					qs[i].Content = *r.EffectiveText
				}
			}
		}
	}
	return qs, nil
}
func practiceQuestions(qs []Question, answers []exams.Answer, show bool) []map[string]any {
	out := []map[string]any{}
	for _, q := range qs {
		m := map[string]any{"id": q.QuestionID, "questionId": q.QuestionID, "objectiveId": q.ObjectiveID, "topicName": q.TopicName, "sourceType": q.SourceType, "content": q.Content, "options": q.Options, "type": q.Type, "difficulty": q.Difficulty, "order": q.Order, "points": q.Points, "imageEnabled": q.ImageEnabled, "imageUrl": nil}
		if show {
			selected, falseIDs, text := []string{}, []string{}, ""
			for _, a := range answers {
				if a.QuestionID == q.QuestionID {
					selected, falseIDs, text = a.SelectedOptionIDs, a.FalseOptionIDs, a.EssayText
				}
			}
			m["correctOptionIds"] = q.CorrectOptionIDs
			m["explanation"] = q.Explanation
			m["selectedOptionIds"] = selected
			m["falseOptionIds"] = falseIDs
			m["essayText"] = text
			m["correct"] = correct(q, answers)
		}
		out = append(out, m)
	}
	return out
}

// wrongQuestions keeps the auto-graded questions the student really got wrong.
// Questions the teacher excluded or credited in full (FaultPolicy) were not the
// student's mistake, so they are never practised.
func wrongQuestions(qs []Question, answers []exams.Answer) []Question {
	out := []Question{}
	for _, q := range qs {
		if q.Type != "ESSAY" && q.FaultPolicy == "" && !correct(q, answers) {
			out = append(out, q)
		}
	}
	return out
}
func feedbackFor(a PracticeAttempt) []map[string]any {
	out := []map[string]any{}
	if a.SubmittedAt == nil {
		return out
	}
	groups := map[uuid.UUID][]Question{}
	keys := []uuid.UUID{}
	for _, q := range a.QuestionSnapshot {
		if _, ok := groups[q.ObjectiveID]; !ok {
			keys = append(keys, q.ObjectiveID)
		}
		groups[q.ObjectiveID] = append(groups[q.ObjectiveID], q)
	}
	for _, id := range keys {
		qs := groups[id]
		_, correct, acc, _, _ := summarize(qs, a.Answers)
		if acc == nil {
			// Nothing in this group is auto-gradable, so there is no accuracy to report.
			continue
		}
		days := 7
		if *acc < 50 {
			days = 1
		} else if *acc < 80 {
			days = 3
		}
		out = append(out, map[string]any{"objectiveId": id, "topicName": qs[0].TopicName, "accuracy": *acc, "correctCount": correct, "totalQuestions": len(qs), "reviewAfterDays": days, "reviewAt": a.SubmittedAt.AddDate(0, 0, days), "recommendation": "Đối chiếu lỗi sai với tài liệu; thử câu mới để tránh chỉ nhớ đáp án. Điểm có gợi ý không được coi là đánh giá tự làm."})
	}
	return out
}
func (s *Service) practiceViewTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, set PracticeSet, chosen *PracticeAttempt) (map[string]any, error) {
	var a PracticeAttempt
	var e error
	if chosen != nil {
		a = *chosen
	} else {
		a, e = s.ensureAttemptTx(tx, &set)
		if e != nil {
			return nil, e
		}
	}
	out := obj(a)
	out["totalQuestions"] = len(a.QuestionSnapshot)
	out["legacy"] = false
	view, e := s.practiceQuestionsTx(ctx, tx, t, a.QuestionSnapshot, a.Answers, a.Status == "SUBMITTED")
	if e != nil {
		return nil, e
	}
	out["questions"] = view
	out["feedback"] = feedbackFor(a)
	if chosen != nil {
		return out, nil
	}
	out["id"] = set.ID
	out["analysisId"] = set.AnalysisID
	out["attemptId"] = a.ID
	history := []PracticeAttempt{}
	if e = tx.Where("practice_set_id=? AND student_id=?", set.ID, set.StudentID).Order("attempt_number DESC").Find(&history).Error; e != nil {
		return nil, e
	}
	summaries := []any{}
	for _, v := range history {
		m := obj(v)
		m["totalQuestions"] = len(v.QuestionSnapshot)
		m["legacy"] = false
		summaries = append(summaries, m)
	}
	out["attemptHistory"] = summaries
	return out, nil
}
func (s *Service) practiceContextTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, id uuid.UUID, write bool) (PracticeSet, Analysis, exams.Exam, error) {
	var set PracticeSet
	var a Analysis
	e := tx.Where("id=?", id).Take(&set).Error
	if e != nil {
		return set, a, exams.Exam{}, e
	}
	if p.User.Role == "STUDENT" && set.StudentID != p.User.ID {
		return set, a, exams.Exam{}, identity.ErrForbidden
	}
	if e = tx.Where("id=? AND student_id=?", set.AnalysisID, set.StudentID).Take(&a).Error; e != nil {
		return set, a, exams.Exam{}, e
	}
	exam, e := s.Exams.LearningExamTx(tx, p, a.ExamID, set.StudentID, write)
	if e != nil {
		return set, a, exam, e
	}
	if a.AttemptID != nil && p.User.Role == "STUDENT" {
		if _, err := s.Exams.LearningAttemptTx(ctx, tx, t, p, a.ExamID, a.StudentID, *a.AttemptID, false); err != nil {
			return set, a, exam, err
		}
	}
	if write && p.User.Role != "STUDENT" {
		return set, a, exam, identity.ErrForbidden
	}
	if a.ScopeType == "DOCUMENT" {
		if p.User.Role == "STUDENT" {
			if e = s.materialDisclosureTx(ctx, tx, t, p, a); e != nil {
				return set, a, exam, e
			}
		}
		var n int64
		if e = tx.Table("learning_tasks t").Joins("JOIN learning_plans p ON p.id=t.plan_id").Where("t.practice_set_id=? AND t.status='ASSIGNED' AND p.student_id=? AND p.status NOT IN('DRAFT','CANCELLED')", set.ID, set.StudentID).Count(&n).Error; e != nil {
			return set, a, exam, e
		}
		if p.User.Role == "STUDENT" && n == 0 {
			return set, a, exam, gorm.ErrRecordNotFound
		}
	}
	return set, a, exam, nil
}
func (s *Service) readingRequiredTx(tx *gorm.DB, set PracticeSet, a Analysis) error {
	if a.ScopeType != "DOCUMENT" {
		return nil
	}
	var n int64
	e := tx.Table("learning_tasks practice").Joins("JOIN learning_plans p ON p.id=practice.plan_id JOIN learning_tasks reading ON reading.plan_id=p.id AND reading.kind='MATERIAL' AND reading.status='ASSIGNED' JOIN task_progress progress ON progress.task_id=reading.id").Where("practice.practice_set_id=? AND practice.status='ASSIGNED' AND p.student_id=? AND p.status NOT IN('DRAFT','CANCELLED') AND progress.status='COMPLETED'", set.ID, set.StudentID).Count(&n).Error
	if e != nil {
		return e
	}
	if n == 0 {
		return invalid("Cần hoàn tất bước đọc tài liệu trước khi làm bài luyện")
	}
	return nil
}
func (s *Service) Practice(ctx context.Context, t tenancy.Tenant, p identity.Principal, setID, attempt uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		set, _, _, e := s.practiceContextTx(ctx, tx, t, p, setID, false)
		if e != nil {
			return e
		}
		if attempt == uuid.Nil {
			out, e = s.practiceViewTx(ctx, tx, t, set, nil)
			return e
		}
		var a PracticeAttempt
		if e = tx.Where("id=? AND practice_set_id=? AND student_id=?", attempt, set.ID, p.User.ID).Take(&a).Error; e != nil {
			return e
		}
		out, e = s.practiceViewTx(ctx, tx, t, set, &a)
		return e
	})
	return out, e
}
func (s *Service) PracticeByID(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var a PracticeAttempt
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		return tx.Where("id=? AND student_id=?", id, p.User.ID).Take(&a).Error
	})
	if e != nil {
		return nil, e
	}
	return s.Practice(ctx, t, p, a.PracticeSetID, id)
}

type PracticeInput struct {
	AttemptID    uuid.UUID      `json:"attemptId"`
	Mode         string         `json:"mode"`
	PracticeType string         `json:"practiceType"`
	Answers      []exams.Answer `json:"answers"`
}

func (s *Service) MutatePractice(ctx context.Context, t tenancy.Tenant, p identity.Principal, id, question uuid.UUID, action string, in PracticeInput) (map[string]any, error) {
	if in.AttemptID == uuid.Nil {
		return nil, invalid("Thiếu mã lượt luyện")
	}
	var out map[string]any
	e := s.within(ctx, t, p, "study.submit", func(tx *gorm.DB, p identity.Principal) error {
		set, analysis, exam, e := s.practiceContextTx(ctx, tx, t, p, id, true)
		if e != nil {
			return e
		}
		if _, e = s.ensureAttemptTx(tx, &set); e != nil {
			return e
		}
		var a PracticeAttempt
		if e = tx.Where("id=? AND practice_set_id=? AND student_id=?", in.AttemptID, set.ID, p.User.ID).Take(&a).Error; e != nil {
			return e
		}
		if action == "retry" {
			if !one(in.PracticeType, "WRONG_QUESTIONS", "SOURCE_REGION") {
				return invalid("Loại bài luyện không hợp lệ")
			}
			if *set.ActiveAttemptID != a.ID {
				var next PracticeAttempt
				if e = tx.Where("practice_set_id=? AND attempt_number=?", set.ID, a.AttemptNumber+1).Take(&next).Error; e != nil {
					return e
				}
				if *set.ActiveAttemptID != next.ID || next.PracticeType != in.PracticeType {
					return conflict("Lượt ôn tập đã thay đổi")
				}
				out, e = s.practiceViewTx(ctx, tx, t, set, nil)
				return e
			}
			if a.Status != "SUBMITTED" {
				return invalid("Cần nộp lượt hiện tại trước khi làm lại")
			}
			questions, e := s.effectivePracticeTx(tx, set)
			if in.PracticeType == "WRONG_QUESTIONS" {
				if analysis.AttemptID == nil {
					return invalid("Bộ luyện tài liệu không có lượt gốc")
				}
				source, e := s.Exams.LearningAttemptTx(ctx, tx, t, p, exam.ID, p.User.ID, *analysis.AttemptID, true)
				if e != nil {
					return e
				}
				qs, e := questionsTx(tx, source)
				if e != nil {
					return e
				}
				questions = wrongQuestions(qs, source.Attempt.Answers)
				if len(questions) == 0 {
					return invalid("Không có câu sai chấm tự động")
				}
			} else if e != nil {
				return e
			}
			next := PracticeAttempt{ID: stable("practice-attempt", set.ID, a.AttemptNumber+1), PracticeSetID: set.ID, StudentID: p.User.ID, AttemptNumber: a.AttemptNumber + 1, QuestionSnapshot: questions, SnapshotVersion: digest(questions), GradingVersion: gradingVersion, Answers: []exams.Answer{}, Status: "READY", Assistance: "NO_SYSTEM_HINTS", Mode: "UNSPECIFIED", PracticeType: in.PracticeType, HintQuestionIDs: []uuid.UUID{}, CreatedAt: s.now()}
			if e = tx.Create(&next).Error; e != nil {
				return e
			}
			if e = tx.Model(&set).Update("active_attempt_id", next.ID).Error; e != nil {
				return e
			}
			set.ActiveAttemptID = &next.ID
			out, e = s.practiceViewTx(ctx, tx, t, set, nil)
			return e
		}
		if *set.ActiveAttemptID != a.ID {
			return conflict("Lượt luyện đã thay đổi; hãy tải lại")
		}
		if a.PracticeType != "WRONG_QUESTIONS" {
			if _, e = s.effectivePracticeTx(tx, set); e != nil {
				return e
			}
		}
		now := s.now()
		switch action {
		case "start":
			if !one(in.Mode, "EASY", "HARD") {
				return invalid("Chế độ cần EASY hoặc HARD")
			}
			if a.Status == "SUBMITTED" {
				return conflict("Lượt luyện đã nộp")
			}
			if a.StartedAt != nil {
				if a.Mode != in.Mode {
					return conflict("Không thể đổi chế độ lượt đã bắt đầu")
				}
			} else {
				if e = s.readingRequiredTx(tx, set, analysis); e != nil {
					return e
				}
				a.StartedAt = &now
				a.Mode = in.Mode
				if e = tx.Model(&a).Updates(map[string]any{"started_at": now, "mode": in.Mode}).Error; e != nil {
					return e
				}
			}
		case "hint":
			if a.Status != "READY" || a.StartedAt == nil || a.Mode != "EASY" {
				return invalid("Gợi ý chỉ có ở lượt dễ đang thực hiện")
			}
			var q *Question
			for i := range a.QuestionSnapshot {
				if a.QuestionSnapshot[i].QuestionID == question {
					q = &a.QuestionSnapshot[i]
				}
			}
			if q == nil {
				return gorm.ErrRecordNotFound
			}
			found := false
			for _, id := range a.HintQuestionIDs {
				if id == question {
					found = true
				}
			}
			if !found {
				a.HintQuestionIDs = append(a.HintQuestionIDs, question)
			}
			if e = tx.Model(&a).Updates(map[string]any{"hint_question_ids": raw(a.HintQuestionIDs), "assistance": "SYSTEM_HINTS_USED"}).Error; e != nil {
				return e
			}
			out = map[string]any{"questionId": question, "message": fmt.Sprintf("Xác định khái niệm và điều kiện trong chủ đề %s. Tự giải thích trước khi đối chiếu từng lựa chọn, kiểm tra các từ luôn/chỉ/không.", q.TopicName)}
			return nil
		case "submit":
			if a.Status == "SUBMITTED" {
				out, e = s.practiceViewTx(ctx, tx, t, set, nil)
				return e
			}
			if a.StartedAt == nil {
				return invalid("Cần bắt đầu lượt luyện trước khi nộp")
			}
			if e = validateAnswers(a.QuestionSnapshot, in.Answers); e != nil {
				return e
			}
			_, c, score, _, _ := summarize(a.QuestionSnapshot, in.Answers)
			duration := max(0, int(now.Sub(*a.StartedAt).Seconds()))
			a.Status = "SUBMITTED"
			a.Answers = in.Answers
			a.Score = score
			a.CorrectCount = &c
			a.SubmittedAt = &now
			a.DurationSeconds = &duration
			if e = tx.Model(&a).Updates(map[string]any{"status": a.Status, "answers": raw(in.Answers), "score": score, "correct_count": c, "submitted_at": now, "duration_seconds": duration}).Error; e != nil {
				return e
			}
			source := exams.LearningSource{Exam: exam, Attempt: exams.Attempt{StudentID: p.User.ID, SubmittedAt: &now}}
			if e = s.captureTx(tx, source, a.QuestionSnapshot, in.Answers, "STUDY_PRACTICE", a.ID, a.Assistance, a.SnapshotVersion); e != nil {
				return e
			}
			if e = s.recordPracticeCompletionTx(tx, set, a, p); e != nil {
				return e
			}
			if e = s.before(tx, "PRACTICE_SUBMITTED"); e != nil {
				return e
			}
		default:
			return invalid("Thao tác luyện tập không hợp lệ")
		}
		out, e = s.practiceViewTx(ctx, tx, t, set, &a)
		if e != nil {
			return e
		}
		out["id"] = set.ID
		out["analysisId"] = analysis.ID
		out["attemptId"] = a.ID
		current, e := s.practiceViewTx(ctx, tx, t, set, nil)
		if e != nil {
			return e
		}
		out["attemptHistory"] = current["attemptHistory"]
		return nil
	})
	return out, e
}
func validateAnswers(qs []Question, answers []exams.Answer) error {
	if len(answers) > len(qs) {
		return invalid("Quá nhiều đáp án")
	}
	seen := map[uuid.UUID]bool{}
	for _, a := range answers {
		if seen[a.QuestionID] {
			return invalid("Câu trả lời trùng")
		}
		seen[a.QuestionID] = true
		var q *Question
		for i := range qs {
			if qs[i].QuestionID == a.QuestionID {
				q = &qs[i]
			}
		}
		if q == nil {
			return invalid("Câu hỏi không thuộc lượt luyện")
		}
		if q.Type == "SHORT_ANSWER" {
			if len(a.SelectedOptionIDs) > 0 || len(a.FalseOptionIDs) > 0 || len([]rune(strings.TrimSpace(a.EssayText))) > 20 {
				return invalid("Câu trả lời ngắn không hợp lệ")
			}
			continue
		}
		if strings.TrimSpace(a.EssayText) != "" {
			return invalid("Lượt luyện này không nhận tự luận")
		}
		if q.Type == "TRUE_FALSE_SET" {
			valid := map[string]bool{}
			for _, o := range q.Options {
				valid[o.ID] = true
			}
			judged := map[string]bool{}
			for _, id := range append(append([]string{}, a.SelectedOptionIDs...), a.FalseOptionIDs...) {
				if !valid[id] || judged[id] {
					return invalid("Mệnh đề không hợp lệ hoặc được chọn hai lần")
				}
				judged[id] = true
			}
			continue
		}
		if len(a.FalseOptionIDs) > 0 {
			return invalid("Câu này không nhận đáp án Sai theo từng mệnh đề")
		}
		if q.Type != "MULTIPLE_CHOICE" && len(a.SelectedOptionIDs) > 1 {
			return invalid("Chỉ chọn một đáp án")
		}
		opts := map[string]bool{}
		for _, id := range a.SelectedOptionIDs {
			if opts[id] {
				return invalid("Đáp án trùng")
			}
			opts[id] = true
			valid := false
			for _, o := range q.Options {
				if o.ID == id {
					valid = true
				}
			}
			if !valid {
				return invalid("Đáp án không hợp lệ")
			}
		}
	}
	return nil
}

// Only submitted, server-scored practice evidence completes a PRACTICE task.
func (s *Service) recordPracticeCompletionTx(tx *gorm.DB, set PracticeSet, a PracticeAttempt, p identity.Principal) error {
	var rows []struct{ ID, PlanID uuid.UUID }
	if e := tx.Table("learning_tasks t").Select("t.id,t.plan_id").Joins("JOIN learning_plans p ON p.id=t.plan_id").Where("t.practice_set_id=? AND t.status='ASSIGNED' AND p.student_id=? AND p.status IN('ASSIGNED','IN_PROGRESS','WAITING_REASSESSMENT','COMPLETED')", set.ID, a.StudentID).Find(&rows).Error; e != nil {
		return e
	}
	for _, r := range rows {
		var plan Plan
		var objective Objective
		if e := tx.Where("id=?", r.PlanID).Take(&plan).Error; e != nil {
			return e
		}
		if e := tx.Where("id=?", plan.ObjectiveID).Take(&objective).Error; e != nil {
			return e
		}
		passed := objective.Granularity != "MATERIAL" || a.Score != nil && plan.TargetAccuracyPercent != nil && *a.Score >= float64(*plan.TargetAccuracyPercent)
		status := "IN_PROGRESS"
		var completed *time.Time
		if passed {
			status = "COMPLETED"
			completed = a.SubmittedAt
		}
		if e := tx.Table("task_progress").Where("task_id=? AND student_id=? AND status NOT IN('COMPLETED','CANCELLED')", r.ID, a.StudentID).Updates(map[string]any{"status": status, "started_at": gorm.Expr("COALESCE(started_at,?)", a.StartedAt), "completed_at": completed, "source_attempt_id": a.ID}).Error; e != nil {
			return e
		}

		if e := s.refreshPlanTx(tx, r.PlanID, p); e != nil {
			return e
		}
	}
	return nil
}

// Teacher detail remains bound to the exact exam/student/source attempt, including history.
func (s *Service) TeacherPractice(ctx context.Context, t tenancy.Tenant, p identity.Principal, exam, student, sourceAttempt, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		if _, e := s.Exams.LearningExamTx(tx, p, exam, student, false); e != nil {
			return e
		}
		var row Analysis
		if e := tx.Where("attempt_id=? AND exam_id=? AND student_id=?", sourceAttempt, exam, student).Take(&row).Error; e != nil {
			return e
		}
		var set PracticeSet
		if e := tx.Where("analysis_id=?", row.ID).Take(&set).Error; e != nil {
			return e
		}
		var a PracticeAttempt
		if e := tx.Where("id=? AND practice_set_id=? AND student_id=?", id, set.ID, student).Take(&a).Error; e != nil {
			return e
		}
		var e error
		out, e = s.practiceViewTx(ctx, tx, t, set, &a)
		return e
	})
	return out, e
}

func (s *Service) practiceQuestionsTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, qs []Question, answers []exams.Answer, show bool) ([]map[string]any, error) {
	out := practiceQuestions(qs, answers, show)
	for i, q := range qs {
		if q.ImageRef == nil {
			continue
		}
		if s.Storage == nil {
			return nil, identity.ErrStorageUnavailable
		}
		url, e := s.Storage.AccessQuestionTx(ctx, tx, t, *q.ImageRef)
		if e != nil {
			return nil, e
		}
		out[i]["imageUrl"] = url
		if q.ImageEnabled {
			out[i]["content"] = ""
		}
	}
	return out, nil
}
