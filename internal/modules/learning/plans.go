package learning

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

type Plan struct {
	ID                    uuid.UUID  `json:"id"`
	CohortID              uuid.UUID  `json:"cohortId"`
	ExamID                uuid.UUID  `json:"examId"`
	StudentID             uuid.UUID  `json:"studentId"`
	TeacherID             uuid.UUID  `json:"teacherId"`
	ClassID               uuid.UUID  `json:"classId"`
	SubjectID             uuid.UUID  `json:"subjectId"`
	ObjectiveID           uuid.UUID  `json:"objectiveId"`
	Title                 string     `json:"title"`
	Summary               string     `json:"summary"`
	SuccessCriteria       string     `json:"successCriteria"`
	TargetAccuracyPercent *int       `json:"targetAccuracyPercent"`
	DueAt                 *time.Time `json:"dueAt"`
	Status                string     `json:"status"`
	Version               int64      `json:"version"`
	BaselineEvidenceID    *uuid.UUID `json:"baselineEvidenceId"`
	ApprovedAt            *time.Time `json:"approvedAt"`
	CreatedAt             time.Time  `json:"createdAt"`
	UpdatedAt             time.Time  `json:"updatedAt"`
}

func (Plan) TableName() string { return "learning_plans" }

type Task struct {
	ID            uuid.UUID  `json:"id"`
	PlanID        uuid.UUID  `json:"planId"`
	Order         int        `json:"order" gorm:"column:order"`
	Kind          string     `json:"kind"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	MaterialID    *uuid.UUID `json:"materialId"`
	PracticeSetID *uuid.UUID `json:"practiceSetId"`
	ActionURL     *string    `json:"actionUrl"`
	DueAt         *time.Time `json:"dueAt"`
	Status        string     `json:"status"`
	Version       int64      `json:"version"`
}

func (Task) TableName() string { return "learning_tasks" }

type Progress struct {
	TaskID          uuid.UUID  `json:"taskId" gorm:"primaryKey"`
	PlanID          uuid.UUID  `json:"planId"`
	StudentID       uuid.UUID  `json:"studentId"`
	Status          string     `json:"status"`
	StartedAt       *time.Time `json:"startedAt"`
	CompletedAt     *time.Time `json:"completedAt"`
	DifficultyNote  *string    `json:"difficultyNote"`
	SourceAttemptID *uuid.UUID `json:"sourceAttemptId"`
}

func (Progress) TableName() string { return "task_progress" }

type TaskDraft struct {
	Kind          string     `json:"kind"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	MaterialID    *uuid.UUID `json:"materialId"`
	PracticeSetID *uuid.UUID `json:"practiceSetId"`
	DueAt         *string    `json:"dueAt"`
}
type PlanDraft struct {
	StudentIDs             []uuid.UUID          `json:"studentIds"`
	ObjectiveID            uuid.UUID            `json:"objectiveId"`
	MaterialPreparationIDs map[string]uuid.UUID `json:"materialPreparationIds"`
	Title                  string               `json:"title"`
	Summary                string               `json:"summary"`
	SuccessCriteria        string               `json:"successCriteria"`
	TargetAccuracyPercent  *int                 `json:"targetAccuracyPercent"`
	DueAt                  *string              `json:"dueAt"`
	Tasks                  []TaskDraft          `json:"tasks"`
}
type PlanEdit struct {
	ExpectedVersion       int64   `json:"expectedVersion"`
	Reason                string  `json:"reason"`
	Title                 *string `json:"title"`
	Summary               *string `json:"summary"`
	SuccessCriteria       *string `json:"successCriteria"`
	TargetAccuracyPercent *int    `json:"targetAccuracyPercent"`
	DueAt                 *string `json:"dueAt"`
}
type TaskEdit struct {
	ExpectedVersion int64   `json:"expectedVersion"`
	Reason          string  `json:"reason"`
	Title           *string `json:"title"`
	Description     *string `json:"description"`
	DueAt           *string `json:"dueAt"`
	Status          *string `json:"status"`
}

func (s *Service) future(value *string) (*time.Time, error) {
	at, e := due(value)
	if e != nil {
		return nil, e
	}
	if at != nil && !at.After(s.now()) {
		return nil, invalid("Hạn hoàn thành phải ở tương lai")
	}
	return at, nil
}
func (s *Service) planContextTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, id uuid.UUID, write bool) (Plan, exams.Exam, error) {
	var plan Plan
	if e := tx.Where("id=?", id).Take(&plan).Error; e != nil {
		return plan, exams.Exam{}, e
	}
	if p.User.Role == "STUDENT" && (plan.StudentID != p.User.ID || plan.Status == "DRAFT") || p.User.Role == "TEACHER" && plan.TeacherID != p.User.ID {
		return plan, exams.Exam{}, gorm.ErrRecordNotFound
	}
	if e := academicStudent(tx, plan.StudentID, plan.ClassID); e != nil {
		return plan, exams.Exam{}, e
	}
	exam, e := s.Exams.LearningExamTx(tx, p, plan.ExamID, plan.StudentID, write)
	if e == nil && p.User.Role == "STUDENT" {
		e = s.planDisclosureTx(ctx, tx, t, p, plan)
	}
	return plan, exam, e
}
func (s *Service) planViewTx(tx *gorm.DB, plan Plan) (map[string]any, error) {
	out := obj(plan)
	var source exams.Exam
	if e := tx.Select("id", "course_offering_id").Where("id=?", plan.ExamID).Take(&source).Error; e != nil {
		return nil, e
	}
	out["courseOfferingId"] = source.CourseOfferingID
	var o Objective
	if e := tx.Where("id=?", plan.ObjectiveID).Take(&o).Error; e != nil {
		return nil, e
	}
	out["objective"] = o
	tasks := []Task{}
	if e := tx.Where("plan_id=?", plan.ID).Order("\"order\"").Find(&tasks).Error; e != nil {
		return nil, e
	}
	views := []any{}
	for _, task := range tasks {
		m := obj(task)
		if task.Kind == "MATERIAL" && task.MaterialID != nil && task.ActionURL != nil {
			m["actionUrl"] = materialCourseURL(plan.ClassID, plan.SubjectID, *task.MaterialID, source.CourseOfferingID)
		}
		m["progress"] = nil
		var progress Progress
		e := tx.Where("task_id=? AND student_id=?", task.ID, plan.StudentID).Take(&progress).Error
		if e == nil {
			m["progress"] = progress
		} else if e != gorm.ErrRecordNotFound {
			return nil, e
		}
		m["overdue"] = task.DueAt != nil && s.now().After(*task.DueAt) && task.Status != "CANCELLED" && progress.Status != "COMPLETED"
		views = append(views, m)
	}
	out["tasks"] = views
	history := []History{}
	if e := tx.Table("learning_plan_history").Where("aggregate_id=?", plan.ID).Order("version DESC").Find(&history).Error; e != nil {
		return nil, e
	}
	out["history"] = history
	if o.Granularity == "MATERIAL" {
		study := map[string]any{"materialId": strings.TrimPrefix(o.Key, "material:"), "materialName": o.Title, "sourceAttemptId": nil, "baselineExamAccuracy": nil, "missedCount": 0, "matchedCount": 0, "sections": []any{}, "attempts": []any{}, "latestScore": nil, "bestScore": nil, "practiceScoreChange": nil, "passed": false}
		for _, task := range tasks {
			if task.PracticeSetID == nil {
				continue
			}
			var set PracticeSet
			if e := tx.Where("id=?", *task.PracticeSetID).Take(&set).Error; e != nil {
				return nil, e
			}
			var analysis Analysis
			if e := tx.Where("id=?", set.AnalysisID).Take(&analysis).Error; e != nil {
				return nil, e
			}
			var report AnalysisReport
			_ = json.Unmarshal(analysis.Report, &report)
			for k, v := range report.MaterialStudy {
				study[k] = v
			}
			attempts := []PracticeAttempt{}
			if e := tx.Where("practice_set_id=? AND status='SUBMITTED'", set.ID).Order("attempt_number").Find(&attempts).Error; e != nil {
				return nil, e
			}
			scores := []any{}
			var best *float64
			for _, a := range attempts {
				scores = append(scores, map[string]any{"id": a.ID, "attemptNumber": a.AttemptNumber, "score": a.Score, "submittedAt": a.SubmittedAt})
				if a.Score != nil && (best == nil || *a.Score > *best) {
					best = a.Score
				}
				if plan.TargetAccuracyPercent != nil && a.Score != nil && *a.Score >= float64(*plan.TargetAccuracyPercent) {
					study["passed"] = true
				}
			}
			study["attempts"] = scores
			study["bestScore"] = best
			if len(attempts) > 0 {
				study["latestScore"] = attempts[len(attempts)-1].Score
			}
			if len(attempts) >= 2 && attempts[0].Score != nil && attempts[len(attempts)-1].Score != nil {
				study["practiceScoreChange"] = *attempts[len(attempts)-1].Score - *attempts[0].Score
			}
		}
		out["materialStudy"] = study
	}
	return out, nil
}
func materialCourseURL(class, subject, material uuid.UUID, course *uuid.UUID) string {
	link := "/student/courses/" + class.String() + "/" + subject.String() + "?materialId=" + material.String()
	if course != nil {
		link += "&courseOfferingId=" + course.String()
	}
	return link
}
func (s *Service) savePlanTx(tx *gorm.DB, p identity.Principal, plan *Plan, reason string) error {
	plan.Version++
	plan.UpdatedAt = s.now()
	if e := tx.Save(plan).Error; e != nil {
		return e
	}
	view, e := s.planViewTx(tx, *plan)
	if e != nil {
		return e
	}
	delete(view, "history")
	return s.history(tx, "learning_plan_history", plan.ID, plan.Version, p, reason, view)
}
func (s *Service) courseMaterialsTx(tx *gorm.DB, p identity.Principal, exam exams.Exam) ([]content.Material, error) {
	ms, e := content.LearningMaterialsTx(tx, p, exam.ClassID, exam.SubjectID, exam.TeacherID)
	if e != nil {
		return nil, e
	}
	if len(ms) == 0 {
		return nil, invalid("Môn học chưa có PDF đã công bố sẵn sàng")
	}
	return ms, nil
}
func materialObjective(exam exams.Exam, m content.Material) Objective {
	key := "material:" + m.ID.String()
	return Objective{stable("learning-objective", exam.ClassID, exam.SubjectID, key, 1), exam.ClassID, exam.SubjectID, key, m.OriginalName, nil, "MATERIAL", 1}
}

type ObjectiveView struct {
	Objective
	MaterialID *uuid.UUID `json:"materialId,omitempty"`
	TopicNames []string   `json:"topicNames,omitempty"`
}

func (s *Service) Objectives(ctx context.Context, t tenancy.Tenant, p identity.Principal, examID uuid.UUID) ([]ObjectiveView, error) {
	out := []ObjectiveView{}
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		exam, qs, e := s.Exams.LearningQuestionsTx(tx, p, examID)
		if e != nil {
			return e
		}
		for _, q := range qs {
			if e = objectiveTx(tx, objectiveFor(exam, q)); e != nil {
				return e
			}
		}
		ms, topicNames, e := content.LearningMaterialTopicsTx(tx, p, exam.ClassID, exam.SubjectID, exam.TeacherID)
		if e != nil {
			return e
		}
		materials := map[uuid.UUID]content.Material{}
		for _, m := range ms {
			o := materialObjective(exam, m)
			materials[o.ID] = m
			if e = objectiveTx(tx, o); e != nil {
				return e
			}
		}
		var objectives []Objective
		if e = tx.Where("class_id=? AND subject_id=?", exam.ClassID, exam.SubjectID).Order("granularity,title,id").Find(&objectives).Error; e != nil {
			return e
		}
		for _, o := range objectives {
			view := ObjectiveView{Objective: o}
			if o.Granularity == "MATERIAL" {
				m, ok := materials[o.ID]
				if !ok { // An old objective is not proof the PDF is still published here.
					continue
				}
				view.MaterialID, view.TopicNames = &m.ID, topicNames[m.ID]
				view.Title = m.OriginalName
			}
			out = append(out, view)
		}
		return nil
	})
	return out, e
}
func (s *Service) practiceForTx(tx *gorm.DB, plan Plan, requested *uuid.UUID) (PracticeSet, Analysis, error) {
	var set PracticeSet
	var a Analysis
	query := tx.Table("study_practice_sets p").Select("p.*").Joins("JOIN study_analyses a ON a.id=p.analysis_id").Where("p.student_id=? AND a.student_id=p.student_id AND a.class_id=? AND a.subject_id=? AND a.exam_id=?", plan.StudentID, plan.ClassID, plan.SubjectID, plan.ExamID)
	if requested != nil {
		query = query.Where("p.id=?", *requested)
	}
	sets := []PracticeSet{}
	if e := query.Order("a.generated_at DESC").Limit(100).Find(&sets).Error; e != nil {
		return set, a, e
	}
	var objective Objective
	if e := tx.Where("id=?", plan.ObjectiveID).Take(&objective).Error; e != nil {
		return set, a, e
	}
	for _, v := range sets {
		if e := tx.Where("id=?", v.AnalysisID).Take(&a).Error; e != nil {
			return set, a, e
		}
		if objective.Granularity == "MATERIAL" && (a.ScopeType != "DOCUMENT" || a.DocumentID == nil || "material:"+a.DocumentID.String() != objective.Key || a.ExamID != plan.ExamID) {
			continue
		}
		if objective.Granularity != "MATERIAL" && a.ScopeType != "EXAM_ATTEMPT" {
			continue
		}
		qs, e := s.effectivePracticeTx(tx, v)
		if e != nil {
			continue
		}
		for _, q := range qs {
			if q.ObjectiveID == plan.ObjectiveID {
				return v, a, nil
			}
		}
	}
	return set, a, errPlanPracticeMissing
}
func (s *Service) CreatePlans(ctx context.Context, t tenancy.Tenant, p identity.Principal, examID uuid.UUID, in PlanDraft) (map[string]any, error) {
	if len(in.StudentIDs) < 1 || len(in.StudentIDs) > 100 || in.ObjectiveID == uuid.Nil || !text(in.Title, 1, 200) || !text(in.Summary, 0, 4000) || !text(in.SuccessCriteria, 1, 2000) || len(in.Tasks) < 1 || len(in.Tasks) > 50 || in.TargetAccuracyPercent != nil && (*in.TargetAccuracyPercent < 0 || *in.TargetAccuracyPercent > 100) {
		return nil, invalid("Lộ trình nháp không hợp lệ")
	}
	at, e := s.future(in.DueAt)
	if e != nil {
		return nil, e
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.StudentIDs {
		if id == uuid.Nil || seen[id] {
			return nil, invalid("Học sinh trùng hoặc không hợp lệ")
		}
		seen[id] = true
	}
	for key := range in.MaterialPreparationIDs {
		id, e := uuid.Parse(key)
		if e != nil || !seen[id] {
			return nil, invalid("Bản phân tích không khớp học sinh")
		}
	}
	var out map[string]any
	e = s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		exam, e := s.Exams.LearningExamTx(tx, p, examID, uuid.Nil, true)
		if e != nil {
			return e
		}
		ms, e := s.courseMaterialsTx(tx, p, exam)
		if e != nil {
			return e
		}
		var objective Objective
		if e = tx.Where("id=? AND class_id=? AND subject_id=?", in.ObjectiveID, exam.ClassID, exam.SubjectID).Take(&objective).Error; e != nil {
			return e
		}
		if len(in.StudentIDs) > 1 && objective.Granularity == "QUESTION" {
			return invalid("Nhóm cần mục tiêu chủ đề hoặc tài liệu")
		}
		if objective.Granularity == "MATERIAL" && (len(in.Tasks) != 2 || in.Tasks[0].Kind != "MATERIAL" || in.Tasks[0].MaterialID == nil || "material:"+in.Tasks[0].MaterialID.String() != objective.Key || in.Tasks[1].Kind != "PRACTICE" || in.TargetAccuracyPercent == nil) {
			return invalid("Lộ trình tài liệu cần bước đọc, bài luyện và ngưỡng đạt")
		}
		cohort := uuid.New()
		plans := []any{}
		for _, student := range in.StudentIDs {
			if _, e = s.Exams.LearningExamTx(tx, p, examID, student, true); e != nil {
				return e
			}
			if e = academicStudent(tx, student, exam.ClassID); e != nil {
				return e
			}
			plan := Plan{ID: uuid.New(), CohortID: cohort, ExamID: exam.ID, StudentID: student, TeacherID: p.User.ID, ClassID: exam.ClassID, SubjectID: exam.SubjectID, ObjectiveID: objective.ID, Title: strings.TrimSpace(in.Title), Summary: strings.TrimSpace(in.Summary), SuccessCriteria: strings.TrimSpace(in.SuccessCriteria), TargetAccuracyPercent: in.TargetAccuracyPercent, DueAt: at, Status: "DRAFT", Version: 1, CreatedAt: s.now(), UpdatedAt: s.now()}
			if e = tx.Create(&plan).Error; e != nil {
				return e
			}
			for i, d := range in.Tasks {
				if !one(d.Kind, "MATERIAL", "PRACTICE") || !text(d.Title, 1, 200) || !text(d.Description, 0, 4000) {
					return invalid("Nhiệm vụ không hợp lệ")
				}
				if len(in.StudentIDs) > 1 && d.PracticeSetID != nil {
					return invalid("Không dùng chung bộ câu cá nhân cho nhóm")
				}
				due, e := s.future(d.DueAt)
				if e != nil {
					return e
				}
				task := Task{ID: uuid.New(), PlanID: plan.ID, Order: i + 1, Kind: d.Kind, Title: strings.TrimSpace(d.Title), Description: strings.TrimSpace(d.Description), MaterialID: d.MaterialID, PracticeSetID: d.PracticeSetID, DueAt: due, Status: "DRAFT", Version: 1}
				if d.Kind == "MATERIAL" {
					found := false
					for _, m := range ms {
						if d.MaterialID != nil && m.ID == *d.MaterialID {
							found = true
						}
					}
					if !found || d.PracticeSetID != nil {
						return invalid("Tài liệu không thuộc môn hoặc chưa công bố")
					}
				} else {
					if d.MaterialID != nil {
						return invalid("Nhiệm vụ luyện không nhận materialId")
					}
					if objective.Granularity == "MATERIAL" {
						if len(in.MaterialPreparationIDs) > 0 {
							id, ok := in.MaterialPreparationIDs[student.String()]
							if !ok {
								return invalid("Thiếu phân tích tài liệu của học sinh")
							}
							var a Analysis
							if e = tx.Where("id=? AND student_id=? AND exam_id=? AND scope_type='DOCUMENT'", id, student, exam.ID).Take(&a).Error; e != nil {
								return e
							}
							var set PracticeSet
							if e = tx.Where("analysis_id=?", a.ID).Take(&set).Error; e != nil {
								return e
							}
							task.PracticeSetID = &set.ID
						}
						set, _, e := s.practiceForTx(tx, plan, task.PracticeSetID)
						if e != nil {
							return e
						}
						task.PracticeSetID = &set.ID
					} else if task.PracticeSetID != nil {
						if _, _, e = s.practiceForTx(tx, plan, task.PracticeSetID); e != nil {
							return e
						}
					}
				}
				if e = tx.Create(&task).Error; e != nil {
					return e
				}
				if e = s.history(tx, "learning_task_history", task.ID, 1, p, "Tạo nhiệm vụ", task); e != nil {
					return e
				}
			}
			view, e := s.planViewTx(tx, plan)
			if e != nil {
				return e
			}
			delete(view, "history")
			if e = s.history(tx, "learning_plan_history", plan.ID, 1, p, "Tạo lộ trình nháp", view); e != nil {
				return e
			}
			view, e = s.planViewTx(tx, plan)
			if e != nil {
				return e
			}
			plans = append(plans, view)
		}
		if e = s.before(tx, "PLANS_CREATED"); e != nil {
			return e
		}
		out = map[string]any{"cohortId": cohort, "plans": plans}
		return nil
	})
	return out, e
}
func (s *Service) Plan(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	permission := "study.read"
	if p.User.Role == "TEACHER" {
		permission = "exams.submissions"
	}
	e := s.within(ctx, t, p, permission, func(tx *gorm.DB, p identity.Principal) error {
		plan, _, e := s.planContextTx(ctx, tx, t, p, id, false)
		if e != nil {
			return e
		}
		out, e = s.planViewTx(tx, plan)
		return e
	})
	return out, e
}
func (s *Service) Plans(ctx context.Context, t tenancy.Tenant, p identity.Principal, exam, class, subject uuid.UUID) ([]map[string]any, error) {
	out := []map[string]any{}
	perm := "study.read"
	if p.User.Role == "TEACHER" {
		perm = "exams.submissions"
	}
	e := s.within(ctx, t, p, perm, func(tx *gorm.DB, p identity.Principal) error {
		q := tx.Model(&Plan{})
		if p.User.Role == "TEACHER" {
			q = q.Where("teacher_id=?", p.User.ID)
			if exam != uuid.Nil {
				if _, e := s.Exams.LearningExamTx(tx, p, exam, uuid.Nil, false); e != nil {
					return e
				}
				q = q.Where("exam_id=?", exam)
			}
			if class != uuid.Nil {
				if _, e := academic.ContentContextTx(tx, p, class, subject, false); e != nil {
					return e
				}
				q = q.Where("class_id=? AND subject_id=?", class, subject)
				if course := academic.WorkCourseID(tx); course != uuid.Nil {
					q = q.Where("exam_id IN (SELECT id FROM exams WHERE course_offering_id=?)", course)
				} else {
					q = q.Where("exam_id IN (SELECT id FROM exams WHERE course_offering_id IS NULL)")
				}
			}
		} else {
			q = q.Where("student_id=? AND status<>'DRAFT'", p.User.ID)
		}
		rows := []Plan{}
		if e := q.Order("created_at DESC,id").Limit(1000).Find(&rows).Error; e != nil {
			return e
		}
		for _, plan := range rows {
			if e := academicStudent(tx, plan.StudentID, plan.ClassID); e != nil {
				if e == gorm.ErrRecordNotFound || e == identity.ErrForbidden {
					continue
				}
				return e
			}
			v, e := s.planViewTx(tx, plan)
			if e != nil {
				return e
			}
			out = append(out, v)
		}
		return nil
	})
	return out, e
}
func (s *Service) baselineForTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, plan Plan) (*uuid.UUID, error) {
	attempts, e := s.Exams.LearningAttemptsTx(tx, p, plan.ExamID, plan.StudentID)
	if e != nil {
		return nil, e
	}
	for _, a := range attempts {
		if _, e = s.captureExamTx(ctx, tx, t, p, plan.ExamID, plan.StudentID, a.ID); e != nil {
			return nil, e
		}
	}
	var candidate Evidence
	if e = tx.Where("exam_id=? AND student_id=? AND objective_id=? AND source='ASSIGNED_EXAM' AND grading_status='COMPLETE' AND snapshot_origin='ORIGINAL' AND assistance='NO_SYSTEM_HINTS' AND scorable_count>0", plan.ExamID, plan.StudentID, plan.ObjectiveID).Order("observed_at DESC,created_at DESC").Take(&candidate).Error; e != nil {
		return nil, invalid("Bài nguồn chưa có bằng chứng hợp lệ cho mục tiêu")
	}
	id := stable("baseline", plan.StudentID, plan.ObjectiveID)
	var b Baseline
	e = tx.Where("id=?", id).Take(&b).Error
	if e != nil && e != gorm.ErrRecordNotFound {
		return nil, e
	}
	if b.EvidenceID != candidate.ID {
		b = Baseline{id, plan.StudentID, plan.ObjectiveID, candidate.ID, p.User.ID, "Chọn kết quả bài nguồn khi duyệt lộ trình", b.Version + 1, s.now()}
		if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&b).Error; e != nil {
			return nil, e
		}
		h := BaselineHistory{b, b.ID}
		h.ID = uuid.New()
		if e = tx.Create(&h).Error; e != nil {
			return nil, e
		}
	}
	return &candidate.ID, nil
}
func (s *Service) PublishPlan(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, expected int64) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		plan, exam, e := s.planContextTx(ctx, tx, t, p, id, true)
		if e != nil {
			return e
		}
		if plan.Status != "DRAFT" || plan.Version != expected {
			return conflict("Lộ trình đã thay đổi hoặc đã giao")
		}
		if plan.TargetAccuracyPercent == nil || !exam.Published {
			return invalid("Cần ngưỡng đạt và bài nguồn đã công bố")
		}
		ms, e := s.courseMaterialsTx(tx, p, exam)
		if e != nil {
			return e
		}
		var o Objective
		if e = tx.Where("id=?", plan.ObjectiveID).Take(&o).Error; e != nil {
			return e
		}
		if o.Granularity != "MATERIAL" {
			plan.BaselineEvidenceID, e = s.baselineForTx(ctx, tx, t, p, plan)
			if e != nil {
				return e
			}
		}
		if plan.DueAt != nil && !plan.DueAt.After(s.now()) {
			return invalid("Hạn của lộ trình đã qua")
		}
		tasks := []Task{}
		if e = tx.Where("plan_id=? AND status='DRAFT'", id).Order("\"order\"").Find(&tasks).Error; e != nil {
			return e
		}
		if len(tasks) == 0 {
			return invalid("Lộ trình chưa có nhiệm vụ")
		}
		for _, task := range tasks {
			if task.DueAt != nil && !task.DueAt.After(s.now()) {
				return invalid("Hạn nhiệm vụ đã qua")
			}
			if task.Kind == "MATERIAL" {
				found := false
				for _, m := range ms {
					if task.MaterialID != nil && m.ID == *task.MaterialID {
						found = true
					}
				}
				if !found {
					return invalid("Tài liệu không còn sẵn sàng")
				}
				task.ActionURL = ptr(materialCourseURL(plan.ClassID, plan.SubjectID, *task.MaterialID, exam.CourseOfferingID))
			} else {
				set, a, e := s.planPracticeTx(ctx, tx, t, p, plan, task.PracticeSetID)
				if e != nil {
					return e
				}
				task.PracticeSetID = &set.ID
				if a.AttemptID != nil {
					task.ActionURL = ptr("/student/attempts/" + a.AttemptID.String() + "/study?tab=practice")
				} else {
					task.ActionURL = ptr("/student/learning-plans/" + plan.ID.String() + "/practice")
				}
			}
			task.Status = "ASSIGNED"
			task.Version++
			if e = tx.Save(&task).Error; e != nil {
				return e
			}
			if e = s.history(tx, "learning_task_history", task.ID, task.Version, p, "Giao nhiệm vụ", task); e != nil {
				return e
			}
			progress := Progress{TaskID: task.ID, PlanID: plan.ID, StudentID: plan.StudentID, Status: "NOT_STARTED"}
			if e = tx.Create(&progress).Error; e != nil {
				return e
			}
		}
		now := s.now()
		plan.Status = "ASSIGNED"
		plan.ApprovedAt = &now
		if e = s.savePlanTx(tx, p, &plan, "Giao lộ trình"); e != nil {
			return e
		}
		if e = notifications.LearningTx(tx, stable("plan-assigned-notification", plan.ID), plan.StudentID, plan.ID, "Lộ trình học: "+plan.Title, "Giáo viên đã giao lộ trình ôn tập. Mở lộ trình để xem nhiệm vụ và tiêu chí đạt.", "/student/learning-plans/"+plan.ID.String()); e != nil {
			return e
		}
		if e = s.before(tx, "PLAN_PUBLISHED"); e != nil {
			return e
		}
		out, e = s.planViewTx(tx, plan)
		return e
	})
	return out, e
}
func (s *Service) EditPlan(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in PlanEdit, cancel bool) (map[string]any, error) {
	if in.ExpectedVersion < 1 || !text(in.Reason, 1, 2000) || in.Title != nil && !text(*in.Title, 1, 200) || in.Summary != nil && !text(*in.Summary, 0, 4000) || in.SuccessCriteria != nil && !text(*in.SuccessCriteria, 1, 2000) || in.TargetAccuracyPercent != nil && (*in.TargetAccuracyPercent < 0 || *in.TargetAccuracyPercent > 100) {
		return nil, invalid("Thông tin sửa lộ trình không hợp lệ")
	}
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		plan, _, e := s.planContextTx(ctx, tx, t, p, id, true)
		if e != nil {
			return e
		}
		if plan.Version != in.ExpectedVersion || plan.Status == "CANCELLED" {
			return conflict("Lộ trình đã thay đổi")
		}
		if cancel {
			plan.Status = "CANCELLED"
			tasks := []Task{}
			if e = tx.Where("plan_id=?", plan.ID).Find(&tasks).Error; e != nil {
				return e
			}
			for _, task := range tasks {
				task.Status = "CANCELLED"
				task.Version++
				if e = tx.Save(&task).Error; e != nil {
					return e
				}
				if e = s.history(tx, "learning_task_history", task.ID, task.Version, p, in.Reason, task); e != nil {
					return e
				}
			}
			if e = tx.Model(&Progress{}).Where("plan_id=?", plan.ID).Update("status", "CANCELLED").Error; e != nil {
				return e
			}
		} else {
			if plan.Status != "DRAFT" && (in.TargetAccuracyPercent != nil && (plan.TargetAccuracyPercent == nil || *in.TargetAccuracyPercent != *plan.TargetAccuracyPercent) || in.SuccessCriteria != nil && *in.SuccessCriteria != plan.SuccessCriteria) {
				return invalid("Ngưỡng và tiêu chí đã chốt khi giao")
			}
			if in.Title != nil {
				plan.Title = strings.TrimSpace(*in.Title)
			}
			if in.Summary != nil {
				plan.Summary = strings.TrimSpace(*in.Summary)
			}
			if in.SuccessCriteria != nil {
				plan.SuccessCriteria = strings.TrimSpace(*in.SuccessCriteria)
			}
			if in.TargetAccuracyPercent != nil {
				plan.TargetAccuracyPercent = in.TargetAccuracyPercent
			}
			if in.DueAt != nil {
				plan.DueAt, e = s.future(in.DueAt)
				if e != nil {
					return e
				}
			}
		}
		if e = s.savePlanTx(tx, p, &plan, in.Reason); e != nil {
			return e
		}
		if e = s.before(tx, "PLAN_EDITED"); e != nil {
			return e
		}
		out, e = s.planViewTx(tx, plan)
		return e
	})
	return out, e
}
func (s *Service) EditTask(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in TaskEdit) (map[string]any, error) {
	if in.ExpectedVersion < 1 || !text(in.Reason, 1, 2000) || in.Title != nil && !text(*in.Title, 1, 200) || in.Description != nil && !text(*in.Description, 0, 4000) || in.Status != nil && !one(*in.Status, "ASSIGNED", "CANCELLED") {
		return nil, invalid("Nhiệm vụ không hợp lệ")
	}
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		var task Task
		if e := tx.Where("id=?", id).Take(&task).Error; e != nil {
			return e
		}
		plan, _, e := s.planContextTx(ctx, tx, t, p, task.PlanID, true)
		if e != nil {
			return e
		}
		if task.Version != in.ExpectedVersion || plan.Status == "CANCELLED" || task.Status == "CANCELLED" {
			return conflict("Nhiệm vụ đã thay đổi")
		}
		if in.Status != nil && *in.Status == "ASSIGNED" && plan.Status == "DRAFT" {
			return invalid("Cần giao cả lộ trình trước")
		}
		if in.Title != nil {
			task.Title = strings.TrimSpace(*in.Title)
		}
		if in.Description != nil {
			task.Description = strings.TrimSpace(*in.Description)
		}
		if in.DueAt != nil {
			task.DueAt, e = s.future(in.DueAt)
			if e != nil {
				return e
			}
		}
		if in.Status != nil {
			task.Status = *in.Status
		}
		task.Version++
		if e = tx.Save(&task).Error; e != nil {
			return e
		}
		if task.Status == "CANCELLED" {
			if e = tx.Model(&Progress{}).Where("task_id=?", id).Update("status", "CANCELLED").Error; e != nil {
				return e
			}
		}
		if e = s.history(tx, "learning_task_history", task.ID, task.Version, p, in.Reason, task); e != nil {
			return e
		}
		if e = s.savePlanTx(tx, p, &plan, "Sửa nhiệm vụ: "+in.Reason); e != nil {
			return e
		}
		if e = s.refreshPlanTx(tx, plan.ID, p); e != nil {
			return e
		}
		out = obj(task)
		return s.before(tx, "TASK_EDITED")
	})
	return out, e
}
func (s *Service) refreshPlanTx(tx *gorm.DB, id uuid.UUID, p identity.Principal) error {
	var plan Plan
	if e := tx.Where("id=?", id).Take(&plan).Error; e != nil {
		return e
	}
	if one(plan.Status, "DRAFT", "CANCELLED", "ACHIEVED", "NEEDS_ADJUSTMENT") {
		return nil
	}
	tasks := []Task{}
	if e := tx.Where("plan_id=? AND status<>'CANCELLED'", id).Find(&tasks).Error; e != nil {
		return e
	}
	progress := []Progress{}
	if e := tx.Where("plan_id=?", id).Find(&progress).Error; e != nil {
		return e
	}
	all, started := len(tasks) > 0, false
	for _, task := range tasks {
		done := false
		for _, v := range progress {
			if v.TaskID == task.ID {
				done = v.Status == "COMPLETED"
				started = started || one(v.Status, "IN_PROGRESS", "COMPLETED")
			}
		}
		all = all && done
	}
	next := "ASSIGNED"
	if started {
		next = "IN_PROGRESS"
	}
	if all {
		var o Objective
		if e := tx.Where("id=?", plan.ObjectiveID).Take(&o).Error; e != nil {
			return e
		}
		next = "WAITING_REASSESSMENT"
		if o.Granularity == "MATERIAL" {
			next = "COMPLETED"
		}
	}
	if plan.Status != next {
		plan.Status = next
		return s.savePlanTx(tx, p, &plan, "Đồng bộ tiến độ từ hoạt động đã ghi nhận")
	}
	return nil
}
func (s *Service) TaskAction(ctx context.Context, t tenancy.Tenant, p identity.Principal, id, taskID uuid.UUID, complete bool) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "study.submit", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		plan, exam, e := s.planContextTx(ctx, tx, t, p, id, true)
		if e != nil {
			return e
		}
		if !one(plan.Status, "ASSIGNED", "IN_PROGRESS") {
			return conflict("Lộ trình không còn nhận hoạt động")
		}
		var task Task
		if e = tx.Where("id=? AND plan_id=? AND status='ASSIGNED'", taskID, id).Take(&task).Error; e != nil {
			return e
		}
		var progress Progress
		if e = tx.Where("task_id=? AND student_id=?", taskID, p.User.ID).Take(&progress).Error; e != nil {
			return e
		}
		if task.Kind == "MATERIAL" {
			ms, e := s.courseMaterialsTx(tx, p, exam)
			if e != nil {
				return e
			}
			found := false
			for _, m := range ms {
				if task.MaterialID != nil && m.ID == *task.MaterialID {
					found = true
				}
			}
			if !found {
				return gorm.ErrRecordNotFound
			}
		} else {
			if task.PracticeSetID == nil {
				return invalid("Thiếu bài luyện")
			}
			set, a, _, e := s.practiceContextTx(ctx, tx, t, p, *task.PracticeSetID, true)
			if e != nil {
				return e
			}
			if e = s.readingRequiredTx(tx, set, a); e != nil {
				return e
			}
		}
		now := s.now()
		if complete {
			if task.Kind != "MATERIAL" || progress.Status == "NOT_STARTED" {
				return invalid("Chỉ xác nhận đọc tài liệu sau khi đã mở")
			}
			if progress.Status != "COMPLETED" {
				progress.Status = "COMPLETED"
				progress.CompletedAt = &now
			}
		} else if progress.Status == "NOT_STARTED" {
			progress.Status = "IN_PROGRESS"
			progress.StartedAt = &now
		}
		if e = tx.Save(&progress).Error; e != nil {
			return e
		}
		if e = s.refreshPlanTx(tx, id, p); e != nil {
			return e
		}
		if complete {
			out = obj(progress)
			out["completionBasis"] = "STUDENT_CONFIRMATION"
		} else {
			out = map[string]any{"taskId": taskID, "actionUrl": task.ActionURL}
		}
		return s.before(tx, "TASK_PROGRESS")
	})
	return out, e
}
func (s *Service) PracticePreview(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		plan, _, e := s.planContextTx(ctx, tx, t, p, id, false)
		if e != nil {
			return e
		}
		var task Task
		if e = tx.Where("plan_id=? AND kind='PRACTICE'", id).Order("\"order\"").Take(&task).Error; e != nil {
			return e
		}
		set, _, e := s.practiceForTx(tx, plan, task.PracticeSetID)
		if e != nil {
			return e
		}
		qs, e := s.effectivePracticeTx(tx, set)
		if e != nil {
			return e
		}
		out = map[string]any{"planId": id, "taskId": task.ID, "practiceSetId": set.ID, "totalQuestions": len(qs), "questions": practiceQuestions(qs, nil, true)}
		return nil
	})
	return out, e
}
func (s *Service) SuggestPlan(ctx context.Context, t tenancy.Tenant, p identity.Principal, exam, student, objectiveID uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		v, e := s.Exams.LearningExamTx(tx, p, exam, student, true)
		if e != nil {
			return e
		}
		if e = academicStudent(tx, student, v.ClassID); e != nil {
			return e
		}
		if _, e = s.courseMaterialsTx(tx, p, v); e != nil {
			return e
		}
		var o Objective
		if e = tx.Where("id=? AND class_id=? AND subject_id=?", objectiveID, v.ClassID, v.SubjectID).Take(&o).Error; e != nil {
			return e
		}
		if o.Granularity != "MATERIAL" {
			if _, _, e = s.planPracticeTx(ctx, tx, t, p, Plan{ExamID: v.ID, StudentID: student, TeacherID: p.User.ID, ClassID: v.ClassID, SubjectID: v.SubjectID, ObjectiveID: o.ID}, nil); e != nil {
				return e
			}
		}
		tasks := []TaskDraft{{Kind: "PRACTICE", Title: "Luyện tập " + o.Title, Description: "Làm câu mới đúng mục tiêu, giáo viên sẽ giao đánh giá lại riêng."}}
		if o.Granularity == "MATERIAL" {
			id, e := uuid.Parse(strings.TrimPrefix(o.Key, "material:"))
			if e != nil {
				return e
			}
			tasks = append([]TaskDraft{{Kind: "MATERIAL", Title: "Đọc " + o.Title, Description: "Đọc các mục được chỉ dẫn, đối chiếu ví dụ và tự giải thích.", MaterialID: &id}}, tasks...)
		}
		out = map[string]any{"objectiveId": o.ID, "title": "Ôn tập " + o.Title, "summary": "Củng cố mục tiêu " + o.Title, "successCriteria": "", "tasks": tasks, "source": "TEMPLATE", "evidence": nil}
		if o.Granularity != "MATERIAL" {
			out["source"] = "EXAM_REVIEW"
			out["summary"] = "Ôn lại các câu đã sai thuộc " + o.Title + " theo đáp án của giáo viên; sau đó làm bài đánh giá lại riêng."
			out["evidence"] = "Bộ luyện cá nhân đã được chuẩn bị từ bài đã nộp của học sinh."
			tasks[0].Description = "Ôn lại câu đã sai theo đáp án giáo viên. Bài luyện không thay thế bài đánh giá lại."
		}
		analyses := []Analysis{}
		query := tx.Where("student_id=? AND class_id=? AND subject_id=?", student, v.ClassID, v.SubjectID)
		if o.Granularity == "MATERIAL" {
			query = query.Where("exam_id=? AND scope_type='DOCUMENT' AND document_id=?", exam, strings.TrimPrefix(o.Key, "material:"))
		} else {
			query = query.Where("exam_id=? AND scope_type='EXAM_ATTEMPT'", exam)
		}
		if e = query.Order("generated_at DESC,id").Limit(10).Find(&analyses).Error; e != nil {
			return e
		}
		for _, analysis := range analyses {
			var report AnalysisReport
			if e = json.Unmarshal(analysis.Report, &report); e != nil {
				return e
			}
			if report.AIStatus != "READY" {
				continue
			}
			if o.Granularity == "MATERIAL" {
				out["summary"] = report.Summary
				out["sections"] = report.MaterialStudy["sections"]
				out["baselineExamAccuracy"] = report.MaterialStudy["baselineExamAccuracy"]
				out["matchedCount"] = report.MaterialStudy["matchedCount"]
				out["source"] = "AI_PROPOSAL"
				out["evidence"] = report.Summary
				break
			}
			for _, area := range report.WeakAreas {
				if area.ObjectiveID == o.ID {
					out["summary"] = area.ReviewSummary
					out["evidence"] = area.Diagnosis
					out["source"] = "AI_PROPOSAL"
					tasks[0].Description = area.ReviewSummary
					return nil
				}
			}
		}
		return nil
	})
	return out, e
}
func (s *Service) PublishCohort(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	ids := []uuid.UUID{}
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		return tx.Model(&Plan{}).Where("cohort_id=? AND teacher_id=?", id, p.User.ID).Order("id").Pluck("id", &ids).Error
	})
	if e != nil {
		return nil, e
	}
	if len(ids) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	published := []uuid.UUID{}
	failed := []any{}
	for _, id := range ids {
		view, e := s.Plan(ctx, t, p, id)
		if e != nil {
			failed = append(failed, map[string]any{"planId": id, "reason": e.Error()})
			continue
		}
		if view["status"] != "DRAFT" {
			if one(view["status"].(string), "ASSIGNED", "IN_PROGRESS", "WAITING_REASSESSMENT", "COMPLETED", "ACHIEVED", "NEEDS_ADJUSTMENT") {
				published = append(published, id)
				continue
			}
			failed = append(failed, map[string]any{"planId": id, "studentId": view["studentId"], "reason": "Lộ trình không còn ở dạng nháp"})
			continue
		}
		version := int64(view["version"].(float64))
		if _, e = s.PublishPlan(ctx, t, p, id, version); e != nil {
			failed = append(failed, map[string]any{"planId": id, "studentId": view["studentId"], "reason": e.Error()})
		} else {
			published = append(published, id)
		}
	}
	return map[string]any{"cohortId": id, "published": published, "failed": failed}, nil
}
func personTx(tx *gorm.DB, id uuid.UUID) (identity.User, error) {
	users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: []uuid.UUID{id}})
	if e != nil {
		return identity.User{}, e
	}
	if len(users) != 1 {
		return identity.User{}, gorm.ErrRecordNotFound
	}
	return users[0], nil
}
func (s *Service) Cohort(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		plans := []Plan{}
		if e := tx.Where("cohort_id=? AND teacher_id=?", id, p.User.ID).Order("id").Find(&plans).Error; e != nil {
			return e
		}
		if len(plans) == 0 {
			return gorm.ErrRecordNotFound
		}
		rows := []any{}
		done := 0
		for _, plan := range plans {
			if _, _, e := s.planContextTx(ctx, tx, t, p, plan.ID, false); e != nil {
				return e
			}
			view, e := s.planViewTx(tx, plan)
			if e != nil {
				return e
			}
			user, e := personTx(tx, plan.StudentID)
			if e != nil {
				return e
			}
			var total, completed int64
			if e = tx.Model(&Task{}).Where("plan_id=? AND status<>'CANCELLED'", plan.ID).Count(&total).Error; e != nil {
				return e
			}
			if e = tx.Model(&Progress{}).Where("plan_id=? AND status='COMPLETED'", plan.ID).Count(&completed).Error; e != nil {
				return e
			}
			if one(plan.Status, "COMPLETED", "ACHIEVED") {
				done++
			}
			rows = append(rows, map[string]any{"planId": plan.ID, "studentId": plan.StudentID, "studentName": user.FullName, "studentCode": user.AccountName, "status": plan.Status, "target": plan.TargetAccuracyPercent, "materialStudy": view["materialStudy"], "completedTasks": completed, "totalTasks": total})
		}
		out = map[string]any{"cohortId": id, "title": plans[0].Title, "classId": plans[0].ClassID, "subjectId": plans[0].SubjectID, "createdAt": plans[0].CreatedAt, "completed": done, "total": len(plans), "rows": rows}
		return nil
	})
	return out, e
}
