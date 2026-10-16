package assignments

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
)

func attempt(tx *gorm.DB, v Submission, student bool) (Attempt, error) {
	out := Attempt{Submission: v, Files: []File{}, SubmissionState: "SUBMITTED"}
	if v.IsLate {
		out.SubmissionState = "SUBMITTED_LATE"
	}
	if student {
		out.Score = nil
		out.Feedback = ""
		out.GradedAt = nil
		out.GradedBy = nil
		out.Revision = 0
		out.Status = "WAITING_FOR_GRADING"
		if v.ReturnedAt != nil {
			out.Status = "RETURNED"
			out.Score = v.ReturnedScore
			if v.ReturnedFeedback != nil {
				out.Feedback = *v.ReturnedFeedback
			}
		}
	}
	e := tx.Where("submission_id=?", v.ID).Order("id").Find(&out.Files).Error
	return out, e
}
func attempts(tx *gorm.DB, a, student uuid.UUID, asStudent bool) ([]Attempt, error) {
	rows := []Submission{}
	q := tx.Where("assignment_id=?", a)
	if student != uuid.Nil {
		q = q.Where("student_id=?", student)
	}
	if e := q.Order("attempt_number DESC,id").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := []Attempt{}
	for _, r := range rows {
		v, e := attempt(tx, r, asStudent)
		if e != nil {
			return out, e
		}
		out = append(out, v)
	}
	return out, nil
}
func state(a Assignment, r Recipient, latest *Attempt, nowState string, student bool) string {
	if r.ExcusedAt != nil {
		return "EXCUSED"
	}
	if latest == nil {
		if nowState == "CLOSED" {
			return "MISSING"
		}
		return "NOT_SUBMITTED"
	}
	if student {
		if latest.ReturnedAt != nil {
			return "RETURNED"
		}
		return "WAITING_FOR_GRADING"
	}
	return latest.Status
}
func (s *Service) TeacherList(ctx context.Context, t tenancy.Tenant, p identity.Principal, lesson uuid.UUID) (any, error) {
	var out any
	e := s.within(ctx, t, p, false, "teaching.read academic.read", func(tx *gorm.DB, a identity.Principal) error {
		_, top, e := content.AuthorizeTeacherLessonHistoryTx(tx, a, lesson)
		if e != nil {
			return e
		}
		_, terms, _, e := academic.ContentCalendarTx(tx, top.ClassID)
		if e != nil {
			return e
		}
		rows := []Assignment{}
		if e = tx.Where("lesson_id=? AND deleted_at IS NULL", lesson).Order("created_at,id").Find(&rows).Error; e != nil {
			return e
		}
		vs := []map[string]any{}
		for _, r := range rows {
			b, _ := json.Marshal(r)
			v := map[string]any{}
			_ = json.Unmarshal(b, &v)
			var n int64
			if e = tx.Model(&Recipient{}).Where("assignment_id=?", r.ID).Count(&n).Error; e != nil {
				return e
			}
			v["audienceCount"] = n
			ats, e := attempts(tx, r.ID, uuid.Nil, false)
			if e != nil {
				return e
			}
			seen := map[uuid.UUID]bool{}
			submitted, graded := 0, 0
			for _, at := range ats {
				if seen[at.StudentID] {
					continue
				}
				seen[at.StudentID] = true
				submitted++
				if at.Status != "WAITING_FOR_GRADING" {
					graded++
				}
			}
			v["submissionCount"] = submitted
			v["gradedCount"] = graded
			vs = append(vs, v)
		}
		out = map[string]any{"assignments": vs, "terms": terms, "serverNow": s.now()}
		return nil
	})
	return out, e
}

type RecipientView struct {
	Recipient
	State    string    `json:"state"`
	Latest   *Attempt  `json:"latest"`
	Attempts []Attempt `json:"attempts"`
}
type TeacherDetail struct {
	Assignment Assignment      `json:"assignment"`
	Term       academic.Term   `json:"term"`
	ClassID    uuid.UUID       `json:"classId"`
	Recipients []RecipientView `json:"recipients"`
	Summary    map[string]int  `json:"summary"`
	ServerNow  any             `json:"serverNow"`
}

func (s *Service) TeacherDetail(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, filter string) (TeacherDetail, error) {
	out := TeacherDetail{Recipients: []RecipientView{}, Summary: map[string]int{}}
	if !strings.Contains("|ALL|SUBMITTED|LATE|NOT_SUBMITTED|UNGRADED|GRADED|EXCUSED|", "|"+filter+"|") {
		return out, invalid("Bộ lọc bài nộp không hợp lệ")
	}
	e := s.within(ctx, t, p, false, "teaching.read academic.read", func(tx *gorm.DB, a identity.Principal) error {
		row, e := load(tx, id)
		if e != nil {
			return e
		}
		_, _, c, e := s.teacher(tx, a, row, true, "READ")
		if e != nil {
			return e
		}
		out.Assignment = row
		out.Term = c.Term
		out.ClassID = c.Class.ID
		out.ServerNow = s.now()
		rs := []Recipient{}
		if e = tx.Where("assignment_id=?", id).Order("student_name,id").Find(&rs).Error; e != nil {
			return e
		}
		all, e := attempts(tx, id, uuid.Nil, false)
		if e != nil {
			return e
		}
		for _, r := range rs {
			policy, e := effective(row, r)
			if e != nil {
				return e
			}
			v := RecipientView{Recipient: r, Attempts: []Attempt{}}
			for _, at := range all {
				if at.StudentID == r.StudentID {
					v.Attempts = append(v.Attempts, at)
				}
			}
			if len(v.Attempts) > 0 {
				v.Latest = &v.Attempts[0]
			}
			v.State = state(policy, r, v.Latest, Window(policy, s.now()), false)
			if v.Latest == nil && r.ExcusedAt == nil {
				en, e := academic.AssignmentEnrollmentTx(tx, r.EnrollmentID)
				if e != nil {
					return e
				}
				if en.LeftAt != nil {
					if Window(policy, *en.LeftAt) == "CLOSED" {
						v.State = "MISSING"
					} else {
						v.State = "NO_CURRENT_ACCESS"
					}
				}
			}
			m := out.Summary
			m["assigned"]++
			if r.ExcusedAt != nil {
				m["excused"]++
			}
			if v.State == "NO_CURRENT_ACCESS" {
				m["noCurrentAccess"]++
			}
			if r.ExcusedAt == nil && v.State != "NO_CURRENT_ACCESS" {
				m["expected"]++
				if v.Latest != nil {
					m["expectedSubmitted"]++
				} else {
					m["notSubmitted"]++
				}
				if v.State == "MISSING" {
					m["missing"]++
				}
				if v.Latest != nil && v.Latest.Status == "WAITING_FOR_GRADING" {
					m["ungraded"]++
				}
			}
			if v.Latest != nil {
				m["submitted"]++
				if v.Latest.IsLate {
					m["late"]++
				} else {
					m["onTime"]++
				}
				if v.Latest.Status != "WAITING_FOR_GRADING" {
					m["graded"]++
				}
				if v.Latest.ReturnedAt != nil {
					m["returned"]++
				}
			}
			m["attemptCount"] += len(v.Attempts)
			match := filter == "ALL" || filter == "SUBMITTED" && v.Latest != nil || filter == "LATE" && v.Latest != nil && v.Latest.IsLate && r.ExcusedAt == nil || filter == "NOT_SUBMITTED" && v.Latest == nil && r.ExcusedAt == nil && v.State != "NO_CURRENT_ACCESS" || filter == "UNGRADED" && v.Latest != nil && v.Latest.Status == "WAITING_FOR_GRADING" && r.ExcusedAt == nil || filter == "GRADED" && v.Latest != nil && v.Latest.Status != "WAITING_FOR_GRADING" || filter == "EXCUSED" && r.ExcusedAt != nil
			if match {
				out.Recipients = append(out.Recipients, v)
			}
		}
		for _, k := range []string{"assigned", "expected", "expectedSubmitted", "submitted", "onTime", "late", "notSubmitted", "missing", "excused", "ungraded", "graded", "returned", "attemptCount", "noCurrentAccess"} {
			if _, ok := out.Summary[k]; !ok {
				out.Summary[k] = 0
			}
		}
		return nil
	})
	return out, e
}
func (s *Service) TeacherAttempt(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (any, error) {
	var out any
	e := s.within(ctx, t, p, false, "teaching.read academic.read", func(tx *gorm.DB, a identity.Principal) error {
		var v Submission
		if e := tx.First(&v, "id=?", id).Error; e != nil {
			return e
		}
		row, e := load(tx, v.AssignmentID)
		if e != nil {
			return e
		}
		if _, _, _, e = s.teacher(tx, a, row, true, "READ"); e != nil {
			return e
		}
		at, e := attempt(tx, v, false)
		if e != nil {
			return e
		}
		audits := []gradebook.Audit{}
		if e = tx.Where("submission_id=? AND source_type='ASSIGNMENT' AND action IN ('GRADE_SAVED','GRADE_RETURNED')", id).Order("created_at,id").Find(&audits).Error; e != nil {
			return e
		}
		out = map[string]any{"assignment": row, "attempt": at, "audit": audits}
		return nil
	})
	return out, e
}

type StudentDetail struct {
	Assignment          any       `json:"assignment"`
	Recipient           any       `json:"recipient"`
	State               string    `json:"state"`
	Attempts            []Attempt `json:"attempts"`
	CanSubmit           bool      `json:"canSubmit"`
	Window              string    `json:"window"`
	HistoryOnly         bool      `json:"historyOnly"`
	ParticipationStatus string    `json:"participationStatus"`
	ServerNow           any       `json:"serverNow"`
}

func (s *Service) studentDetailTx(tx *gorm.DB, p identity.Principal, row Assignment, history bool) (StudentDetail, error) {
	out := StudentDetail{Attempts: []Attempt{}, HistoryOnly: history, ParticipationStatus: "ASSIGNED", ServerNow: s.now()}
	if p.User.Role != "STUDENT" {
		return out, identity.ErrForbidden
	}
	r, e := recipient(tx, row.ID, p.User.ID)
	if e != nil || row.PublishedAt == nil {
		if e == nil {
			e = gorm.ErrRecordNotFound
		}
		return out, e
	}
	policy, e := effective(row, r)
	if e != nil {
		return out, e
	}
	_, _, top, _, access := s.active(tx, p, row, true)
	eligible := access == nil
	if access != nil && !errors.Is(access, gorm.ErrRecordNotFound) {
		return out, access
	}
	if !history && !eligible {
		return out, gorm.ErrRecordNotFound
	}
	out.Attempts, e = attempts(tx, row.ID, p.User.ID, true)
	if e != nil {
		return out, e
	}
	var latest *Attempt
	if len(out.Attempts) > 0 {
		latest = &out.Attempts[0]
	}
	out.Assignment = policy
	out.Recipient = map[string]any{"assignedAt": r.AssignedAt, "excusedAt": r.ExcusedAt, "excuseReason": r.ExcuseReason}
	out.Window = Window(policy, s.now())
	out.State = state(policy, r, latest, out.Window, true)
	if eligible && out.Window == "NOT_OPEN" {
		policy.Description = ""
		policy.Instructions = ""
		policy.PublishedSnapshot = nil
		out.Assignment = policy
	}
	if history && !eligible {
		var snap Assignment
		_ = json.Unmarshal(row.PublishedSnapshot, &snap)
		projection := map[string]any{"id": row.ID, "lessonId": row.LessonID, "termId": row.TermID, "title": snap.Title, "publishedAt": row.PublishedAt, "maxScore": snap.MaxScore, "dueAt": snap.DueAt, "availableFrom": snap.AvailableFrom, "cutoffAt": snap.CutoffAt, "description": "", "instructions": "", "status": "HISTORY", "submissionType": snap.SubmissionType, "allowResubmit": false, "maxAttempts": row.MaxAttempts, "allowLateSubmission": false}
		if latest != nil {
			var own Assignment
			_ = json.Unmarshal(latest.AssignmentSnapshot, &own)
			projection["description"] = own.Description
			projection["instructions"] = own.Instructions
		} else {
			out.ParticipationStatus = "NO_CURRENT_ACCESS"
			if r.ExcusedAt == nil {
				out.State = "NO_CURRENT_ACCESS"
				en, e := academic.AssignmentEnrollmentTx(tx, r.EnrollmentID)
				if e != nil {
					return out, e
				}
				if en.LeftAt != nil && Window(policy, *en.LeftAt) == "CLOSED" {
					out.State = "MISSING"
				}
			}
		}
		out.Assignment = projection
	}
	if eligible && !history && r.ExcusedAt == nil && attemptsAllowed(row, r) && (out.Window == "ON_TIME" || out.Window == "LATE") {
		_, e := academic.AssignmentContextTx(tx, top.ClassID, top.SubjectID, row.TermID, "LEARN", s.now())
		out.CanSubmit = e == nil
	}
	return out, nil
}
func (s *Service) StudentDetail(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, history bool) (StudentDetail, error) {
	var out StudentDetail
	e := s.within(ctx, t, p, false, "learning.read", func(tx *gorm.DB, a identity.Principal) error {
		r, e := load(tx, id)
		if e != nil {
			return e
		}
		out, e = s.studentDetailTx(tx, a, r, history)
		return e
	})
	return out, e
}
func (s *Service) StudentList(ctx context.Context, t tenancy.Tenant, p identity.Principal, lesson uuid.UUID, history bool) (any, error) {
	var out any
	e := s.within(ctx, t, p, false, "learning.read", func(tx *gorm.DB, a identity.Principal) error {
		if a.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		rows := []Assignment{}
		q := tx.Where("deleted_at IS NULL AND EXISTS(SELECT 1 FROM assignment_recipients r WHERE r.assignment_id=lms_assignments.id AND r.student_id=?)", a.User.ID)
		if lesson != uuid.Nil {
			q = q.Where("lesson_id=?", lesson)
		}
		if e := q.Order("created_at DESC,id").Find(&rows).Error; e != nil {
			return e
		}
		vs := []StudentDetail{}
		for _, r := range rows {
			v, e := s.studentDetailTx(tx, a, r, history)
			if errors.Is(e, gorm.ErrRecordNotFound) {
				continue
			}
			if e != nil {
				return e
			}
			vs = append(vs, v)
		}
		out = map[string]any{"assignments": vs, "serverNow": s.now()}
		return nil
	})
	return out, e
}
