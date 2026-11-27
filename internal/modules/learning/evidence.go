package learning

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"sort"
	"strings"
)

func objectiveFor(exam exams.Exam, q exams.Question) Objective {
	key := "question:" + q.QuestionID.String()
	kind := "QUESTION"
	if q.TopicID != nil {
		key = "topic:" + q.TopicID.String()
		kind = "TOPIC"
	}
	title := strings.TrimSpace(q.TopicName)
	if title == "" {
		title = "Câu hỏi chưa gắn chủ đề"
	}
	return Objective{stable("learning-objective", exam.ClassID, exam.SubjectID, key, 1), exam.ClassID, exam.SubjectID, key, title, q.TopicID, kind, 1}
}
func objectiveTx(tx *gorm.DB, o Objective) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&o).Error
}
func questionsTx(tx *gorm.DB, source exams.LearningSource) ([]Question, error) {
	if len(source.Questions) == 0 || len(source.Questions) > 200 {
		return nil, invalid("Snapshot không đầy đủ")
	}
	qs := []Question{}
	ids := map[uuid.UUID]bool{}
	for i, q := range source.Questions {
		if q.QuestionID == uuid.Nil || ids[q.QuestionID] || !text(q.Content, 1, 20000) || q.Points <= 0 || !one(q.Type, "SINGLE_CHOICE", "MULTIPLE_CHOICE", "TRUE_FALSE", "TRUE_FALSE_SET", "SHORT_ANSWER", "ESSAY") {
			return nil, invalid("Snapshot câu hỏi không hợp lệ")
		}
		ids[q.QuestionID] = true
		o := objectiveFor(source.Exam, q)
		if e := objectiveTx(tx, o); e != nil {
			return nil, e
		}
		if strings.TrimSpace(q.TopicName) == "" {
			q.TopicName = "Kiến thức tổng hợp"
		}
		q.Order = i + 1
		qs = append(qs, Question{q, o.ID, "SOURCE_UNAVAILABLE", q.ImageObjectID})
	}
	return qs, nil
}
func correct(q Question, answers []exams.Answer) bool {
	if q.Type == "ESSAY" || len(q.CorrectOptionIDs) == 0 {
		return false
	}
	if q.Type == "TRUE_FALSE_SET" || q.Type == "SHORT_ANSWER" {
		for _, a := range answers {
			if a.QuestionID == q.QuestionID {
				return q.Points > 0 && exams.QuestionScore(q.Question, a) >= q.Points
			}
		}
		return false
	}
	selected := []string{}
	for _, a := range answers {
		if a.QuestionID == q.QuestionID {
			selected = append(selected, a.SelectedOptionIDs...)
			break
		}
	}
	expected := append([]string{}, q.CorrectOptionIDs...)
	sort.Strings(expected)
	sort.Strings(selected)
	return len(expected) == len(selected) && strings.Join(expected, "\x00") == strings.Join(selected, "\x00")
}
func summarize(qs []Question, answers []exams.Answer) (int, int, *float64, float64, float64) {
	n, c := 0, 0
	earned, total := 0., 0.
	for _, q := range qs {
		total += q.Points
		if q.Type == "ESSAY" || q.FaultPolicy != "" {
			continue
		}
		n++
		if correct(q, answers) {
			c++
			earned += q.Points
		}
	}
	var acc *float64
	if n > 0 {
		acc = ptr(number(float64(c) * 100 / float64(n)))
	}
	return n, c, acc, number(earned), number(total)
}
func eligible(v Evidence) *string {
	reason := ""
	if v.GradingStatus != "COMPLETE" || v.ScorableCount == 0 {
		reason = "Bằng chứng chưa được chấm đầy đủ"
	} else if v.SnapshotOrigin != "ORIGINAL" {
		reason = "Thiếu snapshot gốc"
	} else if v.Source != "ASSIGNED_EXAM" {
		reason = "Tự luyện không phải đánh giá ban đầu được giao"
	} else if v.Assistance != "NO_SYSTEM_HINTS" {
		reason = "Có gợi ý hoặc chưa rõ điều kiện hỗ trợ"
	}
	for _, q := range v.QuestionSnapshot {
		if q.FaultPolicy != "" || q.QuestionResolution != "" {
			reason = "Bài đã điều chỉnh câu lỗi; không dùng làm bằng chứng so sánh tự làm"
		}
	}
	if reason == "" {
		return nil
	}
	return &reason
}
func (s *Service) captureTx(tx *gorm.DB, source exams.LearningSource, qs []Question, answers []exams.Answer, kind string, attempt uuid.UUID, assistance, version string) error {
	groups := map[uuid.UUID][]Question{}
	for _, q := range qs {
		groups[q.ObjectiveID] = append(groups[q.ObjectiveID], q)
	}
	allScorable, _, _, _, _ := summarize(qs, answers)
	for objective, questions := range groups {
		as := []exams.Answer{}
		for _, q := range questions {
			for _, a := range answers {
				if a.QuestionID == q.QuestionID {
					as = append(as, a)
				}
			}
		}
		n, c, acc, earned, total := summarize(questions, as)
		v := digest([]any{questions, as, gradingVersion, assistance, version})
		status := "COMPLETE"
		if allScorable != len(qs) {
			status = "PARTIAL"
		}
		at := s.now()
		if source.Attempt.SubmittedAt != nil {
			at = *source.Attempt.SubmittedAt
		}
		row := Evidence{ID: stable("evidence", kind, attempt, objective, v), StudentID: source.Attempt.StudentID, ClassID: source.Exam.ClassID, SubjectID: source.Exam.SubjectID, ObjectiveID: objective, ExamID: source.Exam.ID, SourceAttemptID: attempt, Source: kind, SourceTitle: source.Exam.Title, Version: v, GradingVersion: gradingVersion, GradingStatus: status, SnapshotOrigin: "ORIGINAL", Assistance: assistance, TotalQuestions: len(questions), ScorableCount: n, CorrectCount: c, Accuracy: acc, PointsEarned: earned, PointsPossible: total, QuestionSnapshot: questions, Answers: as, ObservedAt: at, CreatedAt: s.now()}
		if e := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; e != nil {
			return e
		}
	}
	return nil
}
func (s *Service) captureExamTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, exam, student, attempt uuid.UUID) (exams.LearningSource, error) {
	source, e := s.Exams.LearningAttemptTx(ctx, tx, t, p, exam, student, attempt, false)
	if e != nil {
		return source, e
	}
	qs, e := questionsTx(tx, source)
	if e != nil {
		return source, e
	}
	e = s.captureTx(tx, source, qs, source.Attempt.Answers, "ASSIGNED_EXAM", attempt, "NO_SYSTEM_HINTS", sourceVersion(source))
	return source, e
}
func (s *Service) evidenceView(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, v Evidence, images bool) (map[string]any, error) {
	out := obj(v)
	var o Objective
	if e := tx.Where("id=?", v.ObjectiveID).Take(&o).Error; e != nil {
		return nil, e
	}
	out["objective"] = o
	why := eligible(v)
	out["baselineEligible"] = why == nil
	out["ineligibleReason"] = why
	qs := []any{}
	for _, q := range v.QuestionSnapshot {
		m := obj(q)
		delete(m, "imageRef")
		m["imageUrl"] = nil
		if images && q.ImageRef != nil {
			if s.Storage == nil {
				return nil, identity.ErrStorageUnavailable
			}
			url, e := s.Storage.AccessQuestionTx(ctx, tx, t, *q.ImageRef)
			if e != nil {
				return nil, e
			}
			m["imageUrl"] = url
		}
		qs = append(qs, m)
	}
	out["questionSnapshot"] = qs
	return out, nil
}
func (s *Service) Evidence(ctx context.Context, t tenancy.Tenant, p identity.Principal, exam, student uuid.UUID) (map[string]any, error) {
	out := map[string]any{}
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		source, e := s.Exams.LearningExamTx(tx, p, exam, student, false)
		if e != nil {
			return e
		}
		attempts, e := s.Exams.LearningAttemptsTx(tx, p, exam, student)
		if e != nil {
			return e
		}
		for _, a := range attempts {
			if _, e = s.captureExamTx(ctx, tx, t, p, exam, student, a.ID); e != nil {
				return e
			}
		}
		rows := []Evidence{}
		if e = tx.Where("student_id=? AND class_id=? AND subject_id=?", student, source.ClassID, source.SubjectID).Order("observed_at DESC,id").Limit(2000).Find(&rows).Error; e != nil {
			return e
		}
		items := []any{}
		for _, r := range rows {
			view, e := s.evidenceView(ctx, tx, t, r, true)
			if e != nil {
				return e
			}
			items = append(items, view)
		}
		baselines := []Baseline{}
		if e = tx.Where("student_id=? AND objective_id IN(SELECT id FROM learning_objectives WHERE class_id=? AND subject_id=?)", student, source.ClassID, source.SubjectID).Find(&baselines).Error; e != nil {
			return e
		}
		history := []BaselineHistory{}
		if e = tx.Where("student_id=? AND objective_id IN(SELECT id FROM learning_objectives WHERE class_id=? AND subject_id=?)", student, source.ClassID, source.SubjectID).Order("selected_at DESC").Find(&history).Error; e != nil {
			return e
		}
		out = map[string]any{"items": items, "baselines": baselines, "baselineHistory": history, "missingSnapshotAttemptIds": []uuid.UUID{}}
		return nil
	})
	return out, e
}

type BaselineInput struct {
	EvidenceID      uuid.UUID `json:"evidenceId"`
	Reason          string    `json:"reason"`
	ExpectedVersion int64     `json:"expectedVersion"`
}

func (s *Service) SelectBaseline(ctx context.Context, t tenancy.Tenant, p identity.Principal, exam, student uuid.UUID, in BaselineInput) (Baseline, error) {
	var out Baseline
	if in.EvidenceID == uuid.Nil || !text(in.Reason, 1, 2000) || in.ExpectedVersion < 0 {
		return out, invalid("Mốc ban đầu không hợp lệ")
	}
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		source, e := s.Exams.LearningExamTx(tx, p, exam, student, true)
		if e != nil {
			return e
		}
		if e = academicStudent(tx, student, source.ClassID); e != nil {
			return e
		}
		var evidence Evidence
		if e = tx.Where("id=? AND student_id=? AND class_id=? AND subject_id=?", in.EvidenceID, student, source.ClassID, source.SubjectID).Take(&evidence).Error; e != nil {
			return e
		}
		if why := eligible(evidence); why != nil {
			return invalid(*why)
		}
		id := stable("baseline", student, evidence.ObjectiveID)
		e = tx.Where("id=?", id).Take(&out).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if out.Version != in.ExpectedVersion {
			return conflict("Mốc ban đầu đã thay đổi; hãy tải lại")
		}
		out = Baseline{id, student, evidence.ObjectiveID, evidence.ID, p.User.ID, strings.TrimSpace(in.Reason), out.Version + 1, s.now()}
		if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&out).Error; e != nil {
			return e
		}
		h := BaselineHistory{out, out.ID}
		h.ID = uuid.New()
		if e = tx.Create(&h).Error; e != nil {
			return e
		}
		return s.before(tx, "BASELINE_SELECTED")
	})
	return out, e
}

func academicStudent(tx *gorm.DB, student, class uuid.UUID) error {
	return academic.RequireCurrentStudentTx(tx, student, class)
}
