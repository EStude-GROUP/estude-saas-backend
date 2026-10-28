package exams

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

func unsettled(tx *gorm.DB, ids []uuid.UUID, at time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	var n int64
	if e := tx.Model(&Attempt{}).Where("exam_id IN ? AND (status='IN_PROGRESS' OR grading_status<>'FINALIZED')", ids).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return conflict("Còn lượt thi đang làm hoặc chưa chấm xong")
	}
	if e := tx.Table("exams e").Joins("JOIN exam_attempts a ON a.exam_id=e.id").Where("e.id IN ? AND a.status='SUBMITTED' AND e.result_status<>'PUBLISHED'", ids).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return conflict("Còn kết quả chưa công bố")
	}
	if e := gradebook.RequireSourcesSettledTx(tx, "EXAM", ids); e != nil {
		return e
	}
	var rows []Exam
	if e := tx.Where("id IN ? AND published AND archived_at IS NULL AND deleted_at IS NULL", ids).Find(&rows).Error; e != nil {
		return e
	}
	for _, v := range rows {
		if v.Settings.EndsAt.After(at) {
			return conflict("Còn lịch thi chưa kết thúc")
		}
		var recipients []Recipient
		if e := tx.Where("exam_id=?", v.ID).Find(&recipients).Error; e != nil {
			return e
		}
		for _, r := range recipients {
			eff, e := effective(v, r)
			if e != nil {
				return e
			}
			if eff.Settings.EndsAt.After(at) {
				return conflict("Còn lịch riêng chưa kết thúc")
			}
		}
	}
	return nil
}
func ClosureValidator(tx *gorm.DB, term uuid.UUID, target string) error {
	return closureValidator(tx, term, target, nil)
}

// Run under the exclusive academic gate; unrelated courses do not block archive.
func CourseArchiveValidator(tx *gorm.DB, term, course uuid.UUID) error {
	return closureValidator(tx, term, "LOCKED", &course)
}
func closureValidator(tx *gorm.DB, term uuid.UUID, target string, course *uuid.UUID) error {
	var rows []Exam
	if e := tx.Where("term_id=? AND deleted_at IS NULL", term).Where("(?::uuid IS NULL OR course_offering_id=?)", course, course).Order("id").Find(&rows).Error; e != nil {
		return e
	}
	issues := []academic.ClosureIssue{}
	running, windows, grading := []any{}, []any{}, []any{}
	now := time.Now().UTC()
	for _, v := range rows {
		source := map[string]any{"id": v.ID, "title": v.Title, "type": "EXAM"}
		var n int64
		if e := tx.Model(&Attempt{}).Where("exam_id=? AND status='IN_PROGRESS'", v.ID).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			running = append(running, source)
		}
		if e := tx.Model(&Attempt{}).Where("exam_id=? AND status='SUBMITTED' AND (grading_status<>'FINALIZED' OR ?<>'PUBLISHED')", v.ID, v.ResultStatus).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			grading = append(grading, source)
		}
		if !v.Published || v.ArchivedAt != nil {
			continue
		}
		open := v.Settings.EndsAt.After(now)
		var rs []Recipient
		if e := tx.Where("exam_id=?", v.ID).Find(&rs).Error; e != nil {
			return e
		}
		for _, r := range rs {
			eff, e := effective(v, r)
			if e != nil {
				return e
			}
			open = open || eff.Settings.EndsAt.After(now)
		}
		if open {
			windows = append(windows, source)
		}
	}
	academic.AddClosureIssue(&issues, "RUNNING_EXAMS", "Bài kiểm tra còn lượt đang làm", running)
	academic.AddClosureIssue(&issues, "EXAM_WINDOWS", "Lịch kiểm tra hoặc lịch riêng chưa kết thúc", windows)
	academic.AddClosureIssue(&issues, "EXAM_GRADING", "Bài kiểm tra chưa chấm xong hoặc chưa công bố", grading)
	return academic.ClosureResult(issues)
}
func ActivityGuard(tx *gorm.DB, lessons []uuid.UUID, action string) error {
	var rows []Exam
	if e := tx.Where("lesson_id IN ? AND deleted_at IS NULL", lessons).Find(&rows).Error; e != nil {
		return e
	}
	ids := []uuid.UUID{}
	for _, v := range rows {
		ids = append(ids, v.ID)
		if action == "DELETE" && (v.PublishedAt != nil) {
			return conflict("Bài học có đề đã công bố; hãy lưu trữ")
		}
		if action == "SHOW" && v.Published {
			return conflict("Bài học chứa đề đã công bố; không mở qua thao tác nhanh")
		}
	}
	if action == "ARCHIVE" {
		return unsettled(tx, ids, time.Now().UTC())
	}
	return nil
}
func (s *Service) Lifecycle(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, archive bool) (map[string]any, error) {
	out := map[string]any{}
	permission := "exams.delete"
	if archive {
		permission = "exams.update"
	}
	e := s.within(ctx, t, p, true, permission, func(tx *gorm.DB, p identity.Principal) error {
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		mode := "GRADE"
		if !archive && !v.Published {
			mode = "PLAN"
		}
		if _, e = s.teacher(tx, p, v, mode); e != nil {
			return e
		}
		if archive && v.ArchivedAt != nil {
			out, e = s.examView(tx, p, v, false)
			return e
		}
		var n int64
		if v.MakeupOfExamID == nil {
			q := tx.Model(&Exam{}).Where("makeup_of_exam_id=? AND deleted_at IS NULL", v.ID)
			if archive {
				q = q.Where("archived_at IS NULL")
			}
			if e = q.Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Cần xử lý đề thi bù trước bài gốc")
			}
		}
		action := "EXAM_DELETED"
		now := s.now()
		if archive {
			if status(v, now) != "ENDED" {
				return invalid("Chỉ lưu trữ đề đã kết thúc")
			}
			if e = unsettled(tx, []uuid.UUID{v.ID}, now); e != nil {
				return e
			}
			if v.MakeupOfExamID != nil {
				if e = gradebook.RequireSourcesSettledTx(tx, "EXAM", []uuid.UUID{*v.MakeupOfExamID}); e != nil {
					return e
				}
			}
			v.ArchivedAt = &now
			action = "EXAM_ARCHIVED"
		} else {
			if e = tx.Model(&Attempt{}).Where("exam_id=?", id).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Đề đã có lượt làm, không thể xóa")
			}
			v.DeletedAt = &now
		}
		v.Revision++
		v.UpdatedAt = now
		if e = tx.Save(&v).Error; e != nil {
			return e
		}
		if v.Published && !archive {
			if e = s.notifyChangeTx(tx, v, "CANCELLED"); e != nil {
				return e
			}
		}
		if v.Published && v.MakeupOfExamID == nil {
			if _, e = s.ensureItem(tx, p.User.ID, v); e != nil {
				return e
			}
		}
		if v.LessonID != nil && v.Published {
			if e = content.BumpRequirementsTx(tx, *v.LessonID); e != nil {
				return e
			}
		}
		if e = s.audit(tx, v, nil, p.User.ID, action, "", nil, map[string]any{"archivedAt": v.ArchivedAt, "deletedAt": v.DeletedAt}); e != nil {
			return e
		}
		if archive {
			out, e = s.examView(tx, p, v, false)
		}
		return e
	})
	return out, e
}

// Completion is an observation port for G08, never an eager completion decision.
type CompletionEvidence struct {
	ExamID, StudentID              uuid.UUID
	Revision                       int64
	Required, Finalized, Published bool
	Rule                           string
	PassingScore, PublishedScore   *float64
	MaxScore                       float64
}

func CompletionEvidenceTx(tx *gorm.DB, id, student uuid.UUID) (CompletionEvidence, error) {
	v, e := load(tx, id)
	if e != nil {
		return CompletionEvidence{}, e
	}
	out := CompletionEvidence{ExamID: id, StudentID: student, Revision: v.Revision, Required: v.RequiredForCompletion, Rule: v.CompletionRule, PassingScore: v.Settings.PassingScore, MaxScore: v.TotalPoints}
	var rows []Attempt
	if e = tx.Where("exam_id=? AND student_id=?", id, student).Find(&rows).Error; e != nil {
		return out, e
	}
	out.Finalized = bestAttempt(rows) != nil
	var pub Publication
	e = tx.Where("exam_id=? AND student_id=?", id, student).Order("sequence DESC").Take(&pub).Error
	if e == nil {
		out.Published = true
		out.PublishedScore = &pub.Score
		out.Revision += pub.AttemptRevision
	} else if e != gorm.ErrRecordNotFound {
		return out, e
	}
	return out, nil
}
