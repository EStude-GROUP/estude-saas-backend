package learning

import (
	"context"
	"errors"

	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var errPlanPracticeMissing = invalid("Chưa có bộ câu cá nhân đúng mục tiêu")

// Prepare a topic's practice before suggesting or publishing it. The fallback
// uses this student's submitted mistakes and the teacher's frozen answer key;
// it neither invents AI questions nor changes an existing practice attempt.
func (s *Service) planPracticeTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, p identity.Principal, plan Plan, requested *uuid.UUID) (PracticeSet, Analysis, error) {
	set, analysis, err := s.practiceForTx(tx, plan, requested)
	if err == nil || requested != nil || !errors.Is(err, errPlanPracticeMissing) {
		return set, analysis, err
	}
	var objective Objective
	if err = tx.Where("id=?", plan.ObjectiveID).Take(&objective).Error; err != nil {
		return set, analysis, err
	}
	if objective.Granularity == "MATERIAL" {
		return set, analysis, errPlanPracticeMissing
	}
	attempts, err := s.Exams.LearningAttemptsTx(tx, p, plan.ExamID, plan.StudentID)
	if err != nil {
		return set, analysis, err
	}
	for i := len(attempts) - 1; i >= 0; i-- {
		source, e := s.captureExamTx(ctx, tx, t, p, plan.ExamID, plan.StudentID, attempts[i].ID)
		if e != nil {
			return set, analysis, e
		}
		var eligible int64
		if e = tx.Model(&Evidence{}).Where("source_attempt_id=? AND student_id=? AND objective_id=? AND source='ASSIGNED_EXAM' AND grading_status='COMPLETE' AND scorable_count>0", source.Attempt.ID, plan.StudentID, plan.ObjectiveID).Count(&eligible).Error; e != nil {
			return set, analysis, e
		}
		if eligible == 0 {
			continue
		}
		questions, e := questionsTx(tx, source)
		if e != nil {
			return set, analysis, e
		}
		// Put the chosen objective first so the bounded practice always contains
		// its mistakes even in a long exam with several other topics.
		ordered := make([]Question, 0, len(questions))
		for _, q := range questions {
			if q.ObjectiveID == plan.ObjectiveID {
				ordered = append(ordered, q)
			}
		}
		for _, q := range questions {
			if q.ObjectiveID != plan.ObjectiveID {
				ordered = append(ordered, q)
			}
		}
		practice := mistakePractice(ordered, source.Attempt.Answers)
		matches := false
		for _, q := range practice {
			matches = matches || q.ObjectiveID == plan.ObjectiveID
		}
		if !matches {
			continue
		}
		var a Analysis
		e = tx.Where("attempt_id=?", source.Attempt.ID).Take(&a).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return set, analysis, e
		}
		if a.ID != uuid.Nil {
			var existing int64
			if e = tx.Model(&PracticeSet{}).Where("analysis_id=?", a.ID).Count(&existing).Error; e != nil {
				return set, analysis, e
			}
			if existing > 0 {
				// In particular, never bypass rejected questions or replace a set
				// already being used by this student.
				continue
			}
			if a.InputHash != sourceVersion(source) {
				return set, analysis, conflict("Bài nguồn đã thay đổi; cần tải lại phân tích trước khi giao")
			}
		} else {
			report, e := s.reportTx(tx, source, questions, nil)
			if e != nil {
				return set, analysis, e
			}
			materials, e := content.LearningMaterialsTx(tx, p, source.Exam.ClassID, source.Exam.SubjectID, source.Exam.TeacherID)
			if e != nil {
				return set, analysis, e
			}
			report.AIStatus = "FALLBACK"
			report.Summary = "Ôn lại các câu đã sai trong bài đã nộp, theo đáp án của giáo viên. Bộ luyện này không phải câu hỏi mới do AI tạo và không thay thế bài đánh giá lại."
			report.MaterialContext = map[string]any{"available": len(materials) > 0, "readyMaterialCount": len(materials), "reason": "EXAM_REVIEW"}
			a = Analysis{ID: stable("analysis", source.Attempt.ID), ScopeType: "EXAM_ATTEMPT", AttemptID: ptr(source.Attempt.ID), ExamID: source.Exam.ID, StudentID: plan.StudentID, ClassID: plan.ClassID, SubjectID: plan.SubjectID, InputHash: sourceVersion(source), Report: raw(report), Version: 1, GeneratedAt: s.now(), UpdatedAt: s.now()}
			if e = tx.Create(&a).Error; e != nil {
				return set, analysis, e
			}
			if e = tx.Exec("INSERT INTO study_analysis_versions(analysis_id,version,input_hash,report,generated_at) VALUES(?,?,?,?,?)", a.ID, a.Version, a.InputHash, a.Report, s.now()).Error; e != nil {
				return set, analysis, e
			}
		}
		set = PracticeSet{ID: stable("practice-set", a.ID), AnalysisID: a.ID, StudentID: plan.StudentID, Questions: practice, SourceHash: digest(practice), CreatedAt: s.now()}
		if e = tx.Create(&set).Error; e != nil {
			return set, analysis, e
		}
		if _, e = s.ensureAttemptTx(tx, &set); e != nil {
			return set, analysis, e
		}
		return set, a, nil
	}
	return set, analysis, invalid("Chưa có câu sai chấm tự động phù hợp để tạo bài luyện. Hãy kiểm tra bài đã nộp và chủ đề đã chọn.")
}
