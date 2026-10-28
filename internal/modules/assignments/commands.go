package assignments

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

type Input struct {
	Title                 *string         `json:"title"`
	TermID                *uuid.UUID      `json:"termId"`
	Description           *string         `json:"description"`
	Instructions          *string         `json:"instructions"`
	MaxScore              *float64        `json:"maxScore"`
	AvailableFrom         json.RawMessage `json:"availableFrom"`
	DueAt                 json.RawMessage `json:"dueAt"`
	CutoffAt              json.RawMessage `json:"cutoffAt"`
	AllowLateSubmission   *bool           `json:"allowLateSubmission"`
	AllowResubmit         *bool           `json:"allowResubmit"`
	MaxAttempts           json.RawMessage `json:"maxAttempts"`
	SubmissionType        *string         `json:"submissionType"`
	AssessmentPurpose     *string         `json:"assessmentPurpose"`
	RequiredForCompletion *bool           `json:"requiredForCompletion"`
	CompletionRule        *string         `json:"completionRule"`
	PassingScore          json.RawMessage `json:"passingScore"`
	Revision              *int64          `json:"revision"`
	Status                string          `json:"status"`
}

func setDate(raw json.RawMessage, dst **time.Time) error {
	if len(raw) == 0 {
		return nil
	}
	if string(raw) == "null" {
		*dst = nil
		return nil
	}
	var at time.Time
	if json.Unmarshal(raw, &at) != nil {
		return invalid("Thời gian phải có múi giờ hợp lệ")
	}
	at = at.UTC().Truncate(time.Microsecond)
	*dst = &at
	return nil
}
func settings(a *Assignment, in Input) error {
	if in.Title != nil {
		a.Title = strings.TrimSpace(*in.Title)
	}
	if len([]rune(a.Title)) < 2 || len([]rune(a.Title)) > 160 {
		return invalid("Tên bài tập phải có 2–160 ký tự")
	}
	if in.TermID != nil {
		a.TermID = *in.TermID
	}
	if in.Description != nil {
		a.Description = strings.TrimSpace(*in.Description)
	}
	if len([]rune(a.Description)) > 2000 {
		return invalid("Mô tả quá dài")
	}
	if in.Instructions != nil {
		a.Instructions = *in.Instructions
	}
	if len([]rune(a.Instructions)) > 50000 {
		return invalid("Hướng dẫn quá dài")
	}
	if in.MaxScore != nil {
		a.MaxScore = gradebook.Quantize(*in.MaxScore)
	}
	if !gradebook.ValidScore(a.MaxScore, 10000) || a.MaxScore < 0.01 {
		return invalid("Thang điểm không hợp lệ")
	}
	for _, v := range []struct {
		raw json.RawMessage
		dst **time.Time
	}{{in.AvailableFrom, &a.AvailableFrom}, {in.DueAt, &a.DueAt}, {in.CutoffAt, &a.CutoffAt}} {
		if e := setDate(v.raw, v.dst); e != nil {
			return e
		}
	}
	if len(in.MaxAttempts) > 0 {
		if string(in.MaxAttempts) == "null" {
			a.MaxAttempts = nil
		} else {
			var n int
			if json.Unmarshal(in.MaxAttempts, &n) != nil || n < 1 || n > 1000 {
				return invalid("Số lần nộp không hợp lệ")
			}
			a.MaxAttempts = &n
		}
	}
	if in.AllowLateSubmission != nil {
		a.AllowLateSubmission = *in.AllowLateSubmission
	}
	if in.AllowResubmit != nil {
		a.AllowResubmit = *in.AllowResubmit
	}
	if in.SubmissionType != nil {
		a.SubmissionType = *in.SubmissionType
	}
	if a.SubmissionType != "TEXT" && a.SubmissionType != "FILE" && a.SubmissionType != "TEXT_AND_FILE" {
		return invalid("Loại bài nộp không hợp lệ")
	}
	if in.AssessmentPurpose != nil {
		a.AssessmentPurpose = *in.AssessmentPurpose
	}
	if a.AssessmentPurpose != "REGULAR" && a.AssessmentPurpose != "PRACTICE" && a.AssessmentPurpose != "MOCK_MIDTERM" && a.AssessmentPurpose != "MOCK_FINAL" {
		return invalid("Mục đích đánh giá không hợp lệ")
	}
	if in.RequiredForCompletion != nil {
		a.RequiredForCompletion = *in.RequiredForCompletion
	}
	if in.CompletionRule != nil {
		a.CompletionRule = *in.CompletionRule
	}
	if len(in.PassingScore) > 0 {
		if string(in.PassingScore) == "null" {
			a.PassingScore = nil
		} else {
			var n float64
			if json.Unmarshal(in.PassingScore, &n) != nil {
				return invalid("Điểm đạt không hợp lệ")
			}
			a.PassingScore = &n
		}
	}
	if a.CompletionRule != "SUBMITTED" && a.CompletionRule != "GRADED" && a.CompletionRule != "PASSED" {
		return invalid("Điều kiện hoàn thành không hợp lệ")
	}
	if a.PassingScore != nil && !gradebook.ValidScore(*a.PassingScore, a.MaxScore) || a.CompletionRule == "PASSED" && a.PassingScore == nil {
		return invalid("Điểm đạt phải nằm trong thang điểm bài tập")
	}
	return ValidateDeadlines(*a)
}
func (s *Service) Save(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in Input, action string) (Assignment, error) {
	var out Assignment
	if action != "create" && action != "delete" && (in.Revision == nil || *in.Revision < 0) {
		return out, invalid("Cần revision không âm")
	}
	perm := "teaching.update academic.update"
	if action == "create" {
		perm = "teaching.create academic.create"
	}
	if action == "delete" {
		perm = "teaching.delete academic.delete"
	}
	e := s.within(ctx, t, p, true, perm, func(tx *gorm.DB, a identity.Principal) error {
		now := s.now()
		var e error
		if action == "create" {
			one := 1
			out = Assignment{Record: record(now), LessonID: id, Status: "DRAFT", SubmissionType: "TEXT_AND_FILE", MaxScore: 10, MaxAttempts: &one, CreatedBy: a.User.ID, RequiredForCompletion: true, CompletionRule: "SUBMITTED", AssessmentPurpose: "REGULAR"}
		} else {
			out, e = load(tx, id)
			if e != nil {
				return e
			}
			if action != "delete" && (in.Revision == nil || *in.Revision != out.Revision) {
				return conflict("Bài tập đã thay đổi; hãy tải lại")
			}
		}
		before := out
		if action == "update" {
			if _, _, _, e = s.teacher(tx, a, before, false, "PLAN"); e != nil {
				return e
			}
		}
		if action == "create" || action == "update" {
			if e = settings(&out, in); e != nil {
				return e
			}
			if before.PublishedAt != nil && (before.TermID != out.TermID || before.MaxScore != out.MaxScore || before.SubmissionType != out.SubmissionType || before.AllowResubmit != out.AllowResubmit || !sameInt(before.MaxAttempts, out.MaxAttempts) || before.AssessmentPurpose != out.AssessmentPurpose) {
				return conflict("Không đổi học kỳ, thang điểm hoặc chính sách lần nộp sau công bố")
			}
		}
		history, mode := false, "PLAN"
		if action == "lifecycle" && in.Status != "PUBLISHED" {
			history = true
			mode = "GRADE"
		}
		l, top, c, e := s.teacher(tx, a, out, history, mode)
		if e != nil {
			return e
		}
		if action == "create" {
			out.CourseOfferingID, e = academic.BindCourseTx(tx, a, top.ClassID, top.SubjectID, out.TermID, top.CourseOfferingID, "PLAN")
			if e != nil {
				return e
			}
		}
		if action == "create" || action == "lifecycle" && in.Status == "PUBLISHED" {
			if l.Status == "ARCHIVED" || top.Status == "ARCHIVED" {
				return conflict("Khôi phục nội dung cha trước khi công bố")
			}
		}
		if action == "delete" {
			var n int64
			if e = tx.Model(&Submission{}).Where("assignment_id=?", id).Count(&n).Error; e != nil {
				return e
			}
			if out.Status != "DRAFT" || out.PublishedAt != nil || n > 0 {
				return conflict("Bài tập có lịch sử phải được lưu trữ")
			}
			out.DeletedAt = &now
		}
		if action == "lifecycle" {
			if in.Status != "DRAFT" && in.Status != "PUBLISHED" && in.Status != "ARCHIVED" {
				return invalid("Trạng thái không hợp lệ")
			}
			if in.Status == "ARCHIVED" {
				if e = unsettled(tx, []uuid.UUID{out.ID}); e != nil {
					return e
				}
			}
			if in.Status == out.Status {
				return nil
			}
			if in.Status == "PUBLISHED" && out.PublishedAt == nil {
				snap, e := json.Marshal(out)
				if e != nil {
					return e
				}
				out.PublishedSnapshot = snap
				out.PublishedAt = &now
				rows, us, e := academic.AssignmentRosterTx(tx, top.ClassID, now)
				if e != nil {
					return e
				}
				by := map[uuid.UUID]identity.User{}
				for _, u := range us {
					by[u.ID] = u
				}
				for _, en := range rows {
					u, ok := by[en.StudentID]
					if !ok {
						continue
					}
					r := Recipient{ID: uuid.New(), AssignmentID: out.ID, StudentID: u.ID, EnrollmentID: en.ID, StudentName: u.FullName, StudentAccount: u.AccountName, AssignedAt: now}
					if e = tx.Create(&r).Error; e != nil {
						return e
					}
					if e = notifications.AssignmentTx(tx, uuid.NewSHA1(out.ID, []byte("publish:"+u.ID.String())), u.ID, out.ID, "Bài tập mới: "+out.Title, "Giáo viên đã công bố bài tập.", false); e != nil {
						return e
					}
				}
			}
			out.Status = in.Status
		}
		out.Revision++
		out.UpdatedAt = now
		if e = tx.Save(&out).Error; e != nil {
			return e
		}
		if out.PublishedAt != nil {
			if _, e = s.item(tx, a, out, c); e != nil {
				return e
			}
		}
		if e = content.BumpRequirementsTx(tx, out.LessonID); e != nil {
			return e
		}
		if e = s.audit(tx, a, out, nil, nil, "ASSIGNMENT_"+strings.ToUpper(action), "", before, out); e != nil {
			return e
		}
		return s.finish(tx, out, Changed, nil, nil)
	})
	return out, e
}
func sameInt(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
func unsettled(tx *gorm.DB, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	var n int64
	if e := tx.Model(&Submission{}).Where("assignment_id IN ? AND status<>'RETURNED'", ids).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return conflict("Cần chấm và trả bài trước khi lưu trữ")
	}
	return gradebook.RequireSourcesSettledTx(tx, "ASSIGNMENT", ids)
}
func ActivityGuard(tx *gorm.DB, lessons []uuid.UUID, action string) error {
	var ids []uuid.UUID
	q := tx.Model(&Assignment{}).Where("lesson_id IN ?", lessons)
	if action == "SHOW" {
		var n int64
		if e := q.Where("status='PUBLISHED' AND deleted_at IS NULL").Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return conflict("Bài học có bài tập đang công bố; hãy bật bài học riêng")
		}
		return nil
	}
	if action == "DELETE" {
		var n int64
		if e := q.Where("published_at IS NOT NULL OR EXISTS(SELECT 1 FROM assignment_submissions s WHERE s.assignment_id=lms_assignments.id)").Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return conflict("Bài học có bài tập đã sử dụng; hãy lưu trữ")
		}
		return nil
	}
	if e := q.Pluck("id", &ids).Error; e != nil {
		return e
	}
	return unsettled(tx, ids)
}
func ClosureValidator(tx *gorm.DB, term uuid.UUID, target string) error {
	return closureValidator(tx, term, target, nil)
}

// Run under the exclusive academic gate; unrelated courses do not block archive.
func CourseArchiveValidator(tx *gorm.DB, term, course uuid.UUID) error {
	return closureValidator(tx, term, "LOCKED", &course)
}
func closureValidator(tx *gorm.DB, term uuid.UUID, target string, course *uuid.UUID) error {
	var rows []Assignment
	if e := tx.Where("term_id=? AND deleted_at IS NULL", term).Where("(?::uuid IS NULL OR course_offering_id=?)", course, course).Order("id").Find(&rows).Error; e != nil {
		return e
	}
	issues := []academic.ClosureIssue{}
	windows, grading := []any{}, []any{}
	now := time.Now().UTC()
	for _, a := range rows {
		source := map[string]any{"id": a.ID, "title": a.Title, "type": "ASSIGNMENT"}
		var n int64
		if e := tx.Model(&Submission{}).Where("assignment_id=? AND status<>'RETURNED'", a.ID).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			grading = append(grading, source)
		}
		if a.Status != "PUBLISHED" {
			continue
		}
		var recipients []Recipient
		if e := tx.Where("assignment_id=?", a.ID).Find(&recipients).Error; e != nil {
			return e
		}
		for _, r := range recipients {
			if r.ExcusedAt != nil || !a.AllowResubmit && r.LastAttemptNumber > 0 || a.MaxAttempts != nil && r.LastAttemptNumber >= *a.MaxAttempts {
				continue
			}
			var current int64
			if e := tx.Table("class_student_enrollments").Where("id=? AND is_active AND left_at IS NULL", r.EnrollmentID).Count(&current).Error; e != nil {
				return e
			}
			if current == 0 {
				continue
			}
			eff, e := effective(a, r)
			if e != nil {
				return e
			}
			if Window(eff, now) != "CLOSED" {
				windows = append(windows, source)
				break
			}
		}
	}
	academic.AddClosureIssue(&issues, "ASSIGNMENT_WINDOWS", "Bài tập còn nhận bài hoặc còn lịch riêng", windows)
	academic.AddClosureIssue(&issues, "ASSIGNMENT_GRADING", "Bài tập chưa chấm hoặc chưa trả kết quả", grading)
	return academic.ClosureResult(issues)
}
