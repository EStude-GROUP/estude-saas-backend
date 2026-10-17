package learning

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"sort"
	"strings"
	"time"
)

type Reassessment struct {
	ID                   uuid.UUID       `json:"id"`
	PlanID               uuid.UUID       `json:"planId"`
	Phase                string          `json:"phase"`
	ExamID               uuid.UUID       `json:"examId"`
	TeacherID            uuid.UUID       `json:"teacherId"`
	MinimumQuestions     int             `json:"minimumQuestions"`
	EquivalenceRationale string          `json:"equivalenceRationale"`
	AssignedAt           time.Time       `json:"assignedAt"`
	ScheduledFor         *time.Time      `json:"scheduledFor"`
	DueAt                *time.Time      `json:"dueAt"`
	EvidenceID           *uuid.UUID      `json:"evidenceId"`
	Decision             *string         `json:"decision"`
	DecisionReason       *string         `json:"decisionReason"`
	ComputedStatus       *string         `json:"computedStatus"`
	Comparison           json.RawMessage `json:"-" gorm:"type:jsonb"`
	Commentary           *string         `json:"commentary"`
	CommentarySource     *string         `json:"commentarySource"`
	ReviewedAt           *time.Time      `json:"reviewedAt"`
	Version              int64           `json:"version"`
	EquivalenceConfirmed *bool           `json:"equivalenceConfirmed"`
}

func (Reassessment) TableName() string { return "learning_reassessments" }

type AssignReassessment struct {
	ExamID               uuid.UUID `json:"examId"`
	MinimumQuestions     int       `json:"minimumQuestions"`
	EquivalenceRationale string    `json:"equivalenceRationale"`
	ScheduledFor         *string   `json:"scheduledFor"`
	DueAt                *string   `json:"dueAt"`
	ExpectedPlanVersion  int64     `json:"expectedPlanVersion"`
	ExpectedVersion      int64     `json:"expectedVersion"`
}
type ReviewReassessment struct {
	EvidenceID           uuid.UUID `json:"evidenceId"`
	EquivalenceConfirmed bool      `json:"equivalenceConfirmed"`
	Decision             string    `json:"decision"`
	Reason               string    `json:"reason"`
	ExpectedVersion      int64     `json:"expectedVersion"`
}
type Comparison struct {
	Status                string         `json:"status"`
	Reasons               []string       `json:"reasons"`
	BaselineAccuracy      *float64       `json:"baselineAccuracy"`
	AfterAccuracy         *float64       `json:"afterAccuracy"`
	DeltaPercentagePoints *float64       `json:"deltaPercentagePoints"`
	BaselineQuestions     int            `json:"baselineQuestions"`
	AfterQuestions        int            `json:"afterQuestions"`
	BaselineDifficulty    map[string]int `json:"baselineDifficulty"`
	AfterDifficulty       map[string]int `json:"afterDifficulty"`
	TargetAccuracyPercent *int           `json:"targetAccuracyPercent"`
	BaselineEvidenceID    *uuid.UUID     `json:"baselineEvidenceId"`
	AfterEvidenceID       *uuid.UUID     `json:"afterEvidenceId"`
}

func compareEvidence(b, a *Evidence, minimum int, target *int, assigned time.Time, equivalent bool) Comparison {
	r := Comparison{Status: "INSUFFICIENT_EVIDENCE", Reasons: []string{}, TargetAccuracyPercent: target, BaselineDifficulty: map[string]int{}, AfterDifficulty: map[string]int{}}
	add := func(v string) { r.Reasons = append(r.Reasons, v) }
	if b == nil {
		add("Thiếu bằng chứng ban đầu")
	} else {
		r.BaselineAccuracy = b.Accuracy
		r.BaselineQuestions = b.ScorableCount
		r.BaselineEvidenceID = &b.ID
		for _, q := range b.QuestionSnapshot {
			r.BaselineDifficulty[q.Difficulty]++
		}
		if why := eligible(*b); why != nil {
			add("Mốc ban đầu: " + *why)
		}
		if b.ScorableCount < minimum {
			add("Mốc ban đầu có quá ít câu chấm được")
		}
		if len(b.QuestionSnapshot) == 0 {
			add("Thiếu snapshot ban đầu")
		}
	}
	if a == nil {
		add("Chưa có bài đánh giá lại đã nộp")
	} else {
		r.AfterAccuracy = a.Accuracy
		r.AfterQuestions = a.ScorableCount
		r.AfterEvidenceID = &a.ID
		for _, q := range a.QuestionSnapshot {
			r.AfterDifficulty[q.Difficulty]++
		}
		if why := eligible(*a); why != nil {
			add("Bài sau: " + *why)
		}
		if a.ScorableCount < minimum {
			add("Bài sau có quá ít câu chấm được")
		}
		if a.ObservedAt.Before(assigned) {
			add("Bài nộp trước khi giao đánh giá lại")
		}
		if len(a.QuestionSnapshot) == 0 {
			add("Thiếu snapshot bài sau")
		}
	}
	if target == nil {
		add("Chưa chốt ngưỡng đạt")
	}
	if !equivalent {
		add("Giáo viên chưa xác nhận phạm vi/độ khó tương đương")
	}
	if b != nil && a != nil {
		if b.StudentID != a.StudentID || b.ClassID != a.ClassID || b.SubjectID != a.SubjectID || b.ObjectiveID != a.ObjectiveID {
			add("Hai bài không cùng học sinh, lớp, môn và mục tiêu")
		}
		if b.ExamID == a.ExamID || b.SourceAttemptID == a.SourceAttemptID {
			add("Bài sau phải là đề/lượt mới")
		}
		if b.GradingVersion != a.GradingVersion {
			add("Quy tắc chấm khác nhau")
		}
		if overlaps(b.QuestionSnapshot, a.QuestionSnapshot) {
			add("Bài sau lặp câu hỏi ban đầu")
		}
		if b.Accuracy != nil && a.Accuracy != nil {
			r.DeltaPercentagePoints = ptr(number(*a.Accuracy - *b.Accuracy))
		}
	}
	if len(r.Reasons) == 0 {
		r.Status = "NO_IMPROVEMENT"
		if r.DeltaPercentagePoints != nil && *r.DeltaPercentagePoints > 0 {
			r.Status = "IMPROVED_NOT_MET"
			if r.AfterAccuracy != nil && *r.AfterAccuracy >= float64(*target) {
				r.Status = "ACHIEVED_TARGET"
			}
		}
	}
	return r
}
func overlaps(a, b []Question) bool {
	seen := map[uuid.UUID]bool{}
	for _, q := range a {
		seen[q.QuestionID] = true
	}
	for _, q := range b {
		if seen[q.QuestionID] {
			return true
		}
	}
	return false
}
func baselineTx(tx *gorm.DB, plan Plan) (*Evidence, error) {
	if plan.BaselineEvidenceID == nil {
		return nil, nil
	}
	var v Evidence
	e := tx.Where("id=? AND student_id=? AND objective_id=?", *plan.BaselineEvidenceID, plan.StudentID, plan.ObjectiveID).Take(&v).Error
	return &v, e
}
func (s *Service) candidatesTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, plan Plan, r Reassessment) ([]Evidence, error) {
	// Exams owns source projection; new grading revisions append new evidence.
	attempts, e := s.Exams.LearningAttemptsTx(tx, p, r.ExamID, plan.StudentID)
	if e != nil {
		return nil, e
	}
	for _, a := range attempts {
		if _, e = s.captureExamTx(ctx, tx, t, p, r.ExamID, plan.StudentID, a.ID); e != nil {
			return nil, e
		}
	}
	rows := []Evidence{}
	e = tx.Where("exam_id=? AND student_id=? AND class_id=? AND subject_id=? AND objective_id=? AND source='ASSIGNED_EXAM' AND observed_at>=?", r.ExamID, plan.StudentID, plan.ClassID, plan.SubjectID, plan.ObjectiveID, r.AssignedAt).Order("observed_at DESC,created_at DESC,id").Find(&rows).Error
	return rows, e
}
func (s *Service) reassessmentViewTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, plan Plan, r Reassessment, b *Evidence) (map[string]any, error) {
	rows, e := s.candidatesTx(ctx, tx, t, p, plan, r)
	if e != nil {
		return nil, e
	}
	var chosen *Evidence
	outRows := []any{}
	for i := range rows {
		v := rows[i]
		m, e := s.evidenceView(ctx, tx, t, v, p.User.Role == "TEACHER")
		if e != nil {
			return nil, e
		}
		if p.User.Role == "STUDENT" {
			m["questionSnapshot"], m["answers"] = []any{}, []any{}
		}
		outRows = append(outRows, m)
		if r.EvidenceID != nil && v.ID == *r.EvidenceID {
			chosen = &rows[i]
		}
	}
	comparison := compareEvidence(b, chosen, r.MinimumQuestions, plan.TargetAccuracyPercent, r.AssignedAt, r.EquivalenceConfirmed != nil && *r.EquivalenceConfirmed)
	out := obj(r)
	out["candidates"], out["selectedEvidence"], out["comparison"] = outRows, nil, comparison
	if chosen != nil {
		v, e := s.evidenceView(ctx, tx, t, *chosen, p.User.Role == "TEACHER")
		if e != nil {
			return nil, e
		}
		if p.User.Role == "STUDENT" {
			v["questionSnapshot"], v["answers"] = []any{}, []any{}
		}
		out["selectedEvidence"] = v
	}
	history := []History{}
	if e = tx.Table("learning_reassessment_history").Where("aggregate_id=?", r.ID).Order("version DESC").Find(&history).Error; e != nil {
		return nil, e
	}
	out["history"] = history
	return out, nil
}
func (s *Service) Improvement(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	perm := "study.read"
	if p.User.Role == "TEACHER" {
		perm = "exams.submissions"
	}
	e := s.within(ctx, t, p, perm, func(tx *gorm.DB, p identity.Principal) error {
		plan, _, e := s.planContextTx(ctx, tx, t, p, id, false)
		if e != nil {
			return e
		}
		out, e = s.improvementTx(ctx, tx, t, p, plan)
		return e
	})
	return out, e
}
func (s *Service) improvementTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, plan Plan) (map[string]any, error) {
	view, e := s.planViewTx(tx, plan)
	if e != nil {
		return nil, e
	}
	b, e := baselineTx(tx, plan)
	if e != nil {
		return nil, e
	}
	var bv any
	if b != nil {
		v, e := s.evidenceView(ctx, tx, t, *b, p.User.Role == "TEACHER")
		if e != nil {
			return nil, e
		}
		if p.User.Role == "STUDENT" {
			v["questionSnapshot"], v["answers"] = []any{}, []any{}
		}
		bv = v
	}
	rows := []Reassessment{}
	if e = tx.Where("plan_id=?", plan.ID).Order("assigned_at,id").Find(&rows).Error; e != nil {
		return nil, e
	}
	assessments := []any{}
	timeline := []any{}
	if b != nil {
		timeline = append(timeline, map[string]any{"at": b.ObservedAt, "kind": "BASELINE", "evidenceId": b.ID, "label": "Mốc ban đầu"})
	}
	if plan.ApprovedAt != nil {
		timeline = append(timeline, map[string]any{"at": plan.ApprovedAt, "kind": "PLAN_ASSIGNED", "evidenceId": nil, "label": "Giao lộ trình"})
	}
	for _, task := range view["tasks"].([]any) {
		m := task.(map[string]any)
		if progress, ok := m["progress"].(Progress); ok && progress.CompletedAt != nil {
			timeline = append(timeline, map[string]any{"at": progress.CompletedAt, "kind": "TASK_COMPLETED", "evidenceId": progress.SourceAttemptID, "label": m["title"]})
		}
	}
	for _, r := range rows {
		v, e := s.reassessmentViewTx(ctx, tx, t, p, plan, r, b)
		if e != nil {
			return nil, e
		}
		assessments = append(assessments, v)
		kind := "REASSESSMENT"
		if r.Phase == "RETENTION" {
			kind = "RETENTION"
		}
		timeline = append(timeline, map[string]any{"at": r.AssignedAt, "kind": kind + "_ASSIGNED", "evidenceId": nil, "label": "Giao bài đánh giá"})
		for _, candidate := range v["candidates"].([]any) {
			m := candidate.(map[string]any)
			timeline = append(timeline, map[string]any{"at": m["observedAt"], "kind": kind + "_SUBMITTED", "evidenceId": m["id"], "label": m["sourceTitle"]})
		}
		if r.ReviewedAt != nil {
			timeline = append(timeline, map[string]any{"at": r.ReviewedAt, "kind": "TEACHER_DECISION", "evidenceId": r.EvidenceID, "label": r.DecisionReason})
		}
	}
	sort.SliceStable(timeline, func(i, j int) bool { return timelineTime(timeline[i]).Before(timelineTime(timeline[j])) })
	return map[string]any{"plan": view, "baseline": bv, "reassessments": assessments, "timeline": timeline}, nil
}
func (s *Service) AssignReassessment(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, phase string, in AssignReassessment) (map[string]any, error) {
	if !one(phase, "AFTER", "RETENTION") || in.MinimumQuestions < 2 || in.MinimumQuestions > 50 || !text(in.EquivalenceRationale, 1, 2000) || in.ExpectedPlanVersion < 1 || in.ExpectedVersion < 0 || in.ExamID == uuid.Nil {
		return nil, invalid("Lượt đánh giá lại không hợp lệ")
	}
	scheduled, e := s.future(in.ScheduledFor)
	if e != nil {
		return nil, e
	}
	due, e := s.future(in.DueAt)
	if e != nil {
		return nil, e
	}
	if scheduled != nil && due != nil && !scheduled.Before(*due) {
		return nil, invalid("Lịch đánh giá lại không hợp lệ")
	}
	var out map[string]any
	e = s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		plan, _, e := s.planContextTx(ctx, tx, t, p, id, true)
		if e != nil {
			return e
		}
		if plan.Version != in.ExpectedPlanVersion {
			return conflict("Lộ trình đã thay đổi")
		}
		if phase == "AFTER" && plan.Status != "WAITING_REASSESSMENT" || phase == "RETENTION" && plan.Status != "ACHIEVED" {
			return conflict("Lộ trình chưa đến bước đánh giá này")
		}
		b, e := baselineTx(tx, plan)
		if e != nil {
			return e
		}
		if b == nil || eligible(*b) != nil || b.ScorableCount < in.MinimumQuestions || plan.TargetAccuracyPercent == nil {
			return invalid("Mốc ban đầu hoặc ngưỡng đạt không đủ để so sánh")
		}
		exam, qs, e := s.Exams.LearningQuestionsTx(tx, p, in.ExamID)
		if e != nil {
			return e
		}
		if !exam.Published || exam.ClassID != plan.ClassID || exam.SubjectID != plan.SubjectID || !s.now().Before(exam.Settings.EndsAt) {
			return invalid("Đề đánh giá phải được công bố trong đúng lớp/môn và còn hạn")
		}
		if scheduled != nil && !scheduled.Before(exam.Settings.EndsAt) || due != nil && due.After(exam.Settings.EndsAt) {
			return invalid("Lịch phải nằm trong thời gian mở đề")
		}
		if _, e = s.Exams.LearningExamTx(tx, p, exam.ID, plan.StudentID, true); e != nil {
			return e
		}
		target := []Question{}
		for _, q := range qs {
			if q.Type != "ESSAY" && objectiveFor(exam, q).ID == plan.ObjectiveID {
				target = append(target, Question{Question: q})
			}
		}
		if len(target) < in.MinimumQuestions || overlaps(b.QuestionSnapshot, target) {
			return invalid("Đề mới thiếu câu cùng mục tiêu hoặc lặp câu ban đầu")
		}
		n, e := s.Exams.LearningAttemptCountTx(tx, exam.ID, plan.StudentID)
		if e != nil {
			return e
		}
		if n > 0 {
			return invalid("Học sinh đã bắt đầu đề này trước khi được giao")
		}
		if phase == "RETENTION" {
			var after Reassessment
			if e = tx.Where("plan_id=? AND phase='AFTER'", plan.ID).Take(&after).Error; e != nil {
				return e
			}
			if after.Decision == nil || *after.Decision != "CONFIRMED" || after.ComputedStatus == nil || *after.ComputedStatus != "ACHIEVED_TARGET" || after.ExamID == exam.ID {
				return invalid("Chưa có đánh giá trước được xác nhận đạt hoặc đề không mới")
			}
			if after.EvidenceID != nil {
				var v Evidence
				if e = tx.Where("id=?", *after.EvidenceID).Take(&v).Error; e != nil {
					return e
				}
				if overlaps(v.QuestionSnapshot, target) {
					return invalid("Đề duy trì lặp câu đánh giá trước")
				}
			}
		}
		r := Reassessment{}
		e = tx.Where("plan_id=? AND phase=?", plan.ID, phase).Take(&r).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		if r.ID != uuid.Nil {
			if r.Version != in.ExpectedVersion || r.ReviewedAt != nil && (r.ComputedStatus == nil || *r.ComputedStatus != "INSUFFICIENT_EVIDENCE") {
				return conflict("Lượt đánh giá đã thay đổi hoặc đã được xác nhận")
			}
			candidates, e := s.candidatesTx(ctx, tx, t, p, plan, r)
			if e != nil {
				return e
			}
			if r.ReviewedAt == nil && len(candidates) > 0 {
				return conflict("Đã có bài nộp; cần đánh giá trước khi đổi đề")
			}
		} else if in.ExpectedVersion != 0 {
			return conflict("Lượt đánh giá chưa tồn tại")
		}
		r = Reassessment{ID: stable("reassessment", plan.ID, phase), PlanID: plan.ID, Phase: phase, ExamID: exam.ID, TeacherID: p.User.ID, MinimumQuestions: in.MinimumQuestions, EquivalenceRationale: strings.TrimSpace(in.EquivalenceRationale), AssignedAt: s.now(), ScheduledFor: scheduled, DueAt: due, Version: r.Version + 1}
		if e = tx.Save(&r).Error; e != nil {
			return e
		}
		if e = s.history(tx, "learning_reassessment_history", r.ID, r.Version, p, "Giao đề đánh giá mới", r); e != nil {
			return e
		}
		if e = s.savePlanTx(tx, p, &plan, "Giao đánh giá "+phase); e != nil {
			return e
		}
		if e = notifications.LearningTx(tx, stable("reassessment-notification", r.ID, r.Version), plan.StudentID, r.ID, "Đánh giá lại: "+plan.Title, "Làm bài "+exam.Title+" để đánh giá theo mục tiêu đã giao.", "/student/learning-plans/"+plan.ID.String()); e != nil {
			return e
		}
		if e = s.before(tx, "reassessment.assign"); e != nil {
			return e
		}
		out = obj(r)
		return nil
	})
	return out, e
}
func (s *Service) ReviewReassessment(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, phase string, in ReviewReassessment) (map[string]any, error) {
	if !one(phase, "AFTER", "RETENTION") || !one(in.Decision, "CONFIRMED", "NEEDS_ADJUSTMENT") || !text(in.Reason, 1, 2000) || in.ExpectedVersion < 1 {
		return nil, invalid("Quyết định đánh giá không hợp lệ")
	}
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		plan, _, e := s.planContextTx(ctx, tx, t, p, id, true)
		if e != nil {
			return e
		}
		if phase == "AFTER" && !one(plan.Status, "WAITING_REASSESSMENT", "ACHIEVED", "NEEDS_ADJUSTMENT") || phase == "RETENTION" && !one(plan.Status, "ACHIEVED", "NEEDS_ADJUSTMENT") {
			return conflict("Lộ trình chưa đến bước đánh giá")
		}
		var r Reassessment
		if e = tx.Where("plan_id=? AND phase=?", plan.ID, phase).Take(&r).Error; e != nil {
			return e
		}
		if r.Version != in.ExpectedVersion {
			return conflict("Lượt đánh giá đã thay đổi")
		}
		if phase == "AFTER" {
			var n int64
			if e = tx.Model(&Reassessment{}).Where("plan_id=? AND phase='RETENTION'", plan.ID).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Đã giao kiểm tra duy trì; không được sửa đánh giá trước")
			}
		}
		rows, e := s.candidatesTx(ctx, tx, t, p, plan, r)
		if e != nil {
			return e
		}
		var chosen *Evidence
		for i := range rows {
			if rows[i].ID == in.EvidenceID {
				chosen = &rows[i]
			}
		}
		if chosen == nil {
			return invalid("Bằng chứng không thuộc lượt đánh giá")
		}
		// A review must select the current grading revision of the immutable source.
		src, e := s.Exams.LearningAttemptTx(ctx, tx, t, p, r.ExamID, plan.StudentID, chosen.SourceAttemptID, false)
		if e != nil {
			return e
		}
		qs, e := questionsTx(tx, src)
		if e != nil {
			return e
		}
		groups := []Question{}
		for _, q := range qs {
			if q.ObjectiveID == plan.ObjectiveID {
				groups = append(groups, q)
			}
		}
		as := []exams.Answer{}
		for _, q := range groups {
			for _, answer := range src.Attempt.Answers {
				if answer.QuestionID == q.QuestionID {
					as = append(as, answer)
				}
			}
		}
		v := digest([]any{groups, as, gradingVersion, "NO_SYSTEM_HINTS", sourceVersion(src)})
		if chosen.Version != v {
			return conflict("Bài gốc đã chấm lại; hãy chọn bằng chứng mới")
		}

		b, e := baselineTx(tx, plan)
		if e != nil {
			return e
		}
		result := compareEvidence(b, chosen, r.MinimumQuestions, plan.TargetAccuracyPercent, r.AssignedAt, in.EquivalenceConfirmed)
		if result.Status == "INSUFFICIENT_EVIDENCE" && in.Decision == "CONFIRMED" {
			return invalid("Chưa thể xác nhận: " + strings.Join(result.Reasons, "; "))
		}
		r.EvidenceID = &chosen.ID
		r.EquivalenceConfirmed = &in.EquivalenceConfirmed
		r.Decision = &in.Decision
		r.DecisionReason = ptr(strings.TrimSpace(in.Reason))
		r.ComputedStatus = &result.Status
		r.Comparison = raw(result)
		r.ReviewedAt = ptr(s.now())
		r.Version++
		r.Commentary = nil
		r.CommentarySource = nil
		if result.Status != "INSUFFICIENT_EVIDENCE" {
			r.Commentary = ptr(fmt.Sprintf("Tỷ lệ tự làm theo mục tiêu từ %.2f%% lên %.2f%%, chênh lệch %.2f điểm phần trăm. Đây là thay đổi quan sát được, không chứng minh nguyên nhân là AI hay lộ trình.", *result.BaselineAccuracy, *result.AfterAccuracy, *result.DeltaPercentagePoints))
			r.CommentarySource = ptr("FALLBACK")
			plan.Status = "NEEDS_ADJUSTMENT"
			if in.Decision == "CONFIRMED" && result.Status == "ACHIEVED_TARGET" {
				plan.Status = "ACHIEVED"
			}
		} else if phase == "AFTER" {
			plan.Status = "WAITING_REASSESSMENT"
		}
		if e = tx.Save(&r).Error; e != nil {
			return e
		}
		if e = s.history(tx, "learning_reassessment_history", r.ID, r.Version, p, in.Reason, r); e != nil {
			return e
		}
		if e = s.savePlanTx(tx, p, &plan, "Giáo viên đánh giá: "+in.Reason); e != nil {
			return e
		}
		if e = s.before(tx, "reassessment.review"); e != nil {
			return e
		}
		out, e = s.reassessmentViewTx(ctx, tx, t, p, plan, r, b)
		return e
	})
	return out, e
}

func timelineTime(v any) time.Time {
	m, _ := v.(map[string]any)
	switch at := m["at"].(type) {
	case time.Time:
		return at
	case *time.Time:
		if at != nil {
			return *at
		}
	case string:
		atTime, _ := time.Parse(time.RFC3339Nano, at)
		return atTime
	}
	return time.Time{}
}
