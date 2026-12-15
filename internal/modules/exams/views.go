package exams

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func asMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}
func effective(v Exam, r Recipient) (Exam, error) {
	if len(r.LearningOverride) > 0 && string(r.LearningOverride) != "null" {
		var o Exception
		if e := json.Unmarshal(r.LearningOverride, &o); e != nil {
			return v, e
		}
		v.Settings.StartsAt = o.StartsAt
		v.Settings.EndsAt = o.EndsAt
		v.Settings.DurationMinutes = o.DurationMinutes
		v.Settings.AttemptsAllowed = o.AttemptsAllowed
	}
	return v, nil
}
func (s *Service) learning(tx *gorm.DB, p identity.Principal, v Exam) (Recipient, error) {
	var r Recipient
	if p.User.Role != "STUDENT" {
		return r, identity.ErrForbidden
	}
	if !v.Published || v.ArchivedAt != nil || v.DeletedAt != nil {
		return r, gorm.ErrRecordNotFound
	}
	if e := academic.CourseSourceTx(tx, p, v.CourseOfferingID, "LEARN"); e != nil {
		return r, e
	}
	var e error
	r, e = rec(tx, v.ID, p.User.ID)
	if e != nil {
		return r, e
	}
	en, e := academic.ContentEnrollmentTx(tx, p.User.ID, v.ClassID)
	if e != nil || en.ID != r.EnrollmentID {
		return r, gorm.ErrRecordNotFound
	}
	if _, e = academic.ContentContextTx(tx, p, v.ClassID, v.SubjectID, true); e != nil {
		return r, e
	}
	if _, e = academic.AssignmentContextTx(tx, v.ClassID, v.SubjectID, v.TermID, "LEARN", s.now()); e != nil {
		return r, e
	}
	if v.LessonID != nil {
		if _, _, e = content.AuthorizeStudentLessonTx(tx, p, *v.LessonID); e != nil {
			return r, e
		}
	}
	return r, nil
}
func (s *Service) examView(tx *gorm.DB, p identity.Principal, v Exam, student bool) (map[string]any, error) {
	m := asMap(v)
	m["status"] = status(v, s.now())
	qs, e := decodeQuestions(v.Questions)
	if e != nil {
		return nil, e
	}
	questions := []any{}
	if !student {
		for _, q := range qs {
			questions = append(questions, q)
		}
		var counts struct{ AttemptedCount, EnrolledStudentCount, SubmittedStudentCount int64 }
		if e = tx.Raw(`SELECT
		 (SELECT count(DISTINCT student_id) FROM exam_attempts WHERE exam_id=?) AS attempted_count,
		 (SELECT count(*) FROM exam_recipients WHERE exam_id=?) AS enrolled_student_count,
		 (SELECT count(*) FROM exam_recipients r WHERE r.exam_id=? AND EXISTS
		   (SELECT 1 FROM exam_attempts a WHERE a.exam_id=r.exam_id AND a.student_id=r.student_id AND a.status='SUBMITTED')) AS submitted_student_count`, v.ID, v.ID, v.ID).Scan(&counts).Error; e != nil {
			return nil, e
		}
		m["attemptedCount"] = counts.AttemptedCount
		m["enrolledStudentCount"] = counts.EnrolledStudentCount
		m["submittedStudentCount"] = counts.SubmittedStudentCount
		if len(v.MakeupContext) > 0 {
			var mc makeupContext
			_ = json.Unmarshal(v.MakeupContext, &mc)
			m["makeupContext"] = map[string]any{"studentIds": mc.StudentIDs, "reason": mc.Reason}
		}
	} else {
		r, e := rec(tx, v.ID, p.User.ID)
		if e != nil && e != gorm.ErrRecordNotFound {
			return nil, e
		}
		var own []Attempt
		if e = tx.Where("exam_id=? AND student_id=?", v.ID, p.User.ID).Order("started_at DESC,id DESC").Find(&own).Error; e != nil {
			return nil, e
		}
		if r.ID == uuid.Nil && len(own) == 0 {
			return nil, gorm.ErrRecordNotFound
		}
		_, accessErr := s.learning(tx, p, v)
		current := accessErr == nil
		if accessErr != nil && accessErr != gorm.ErrRecordNotFound {
			if _, ok := accessErr.(*academic.Error); !ok && accessErr != identity.ErrForbidden {
				return nil, accessErr
			}
		}
		effective, e := effective(v, r)
		if e != nil {
			return nil, e
		}
		m["settings"] = effective.Settings
		m["status"] = status(effective, s.now())
		m["historyOnly"] = !current
		if current {
			for _, q := range qs {
				questions = append(questions, map[string]any{"questionId": q.QuestionID, "points": q.Points, "order": q.Order, "subjectId": q.SubjectID, "subjectName": q.SubjectName, "topicId": q.TopicID, "topicName": q.TopicName})
			}
		} else {
			m["description"] = ""
			m["topicName"] = ""
		}
		active := -1
		finalized := false
		for i, a := range own {
			if a.Status == "IN_PROGRESS" && s.now().Before(a.ExpiresAt) {
				active = i
			}
			if a.GradingStatus == "FINALIZED" {
				finalized = true
			}
		}
		var latest *Attempt
		if len(own) > 0 {
			latest = &own[0]
		}
		if active >= 0 {
			latest = &own[active]
		}
		m["currentAttempt"] = nil
		if latest != nil {
			m["currentAttempt"] = map[string]any{"id": latest.ID, "status": latest.Status, "startedAt": latest.StartedAt, "expiresAt": latest.ExpiresAt, "submittedAt": latest.SubmittedAt}
		}
		remaining := max(0, effective.Settings.AttemptsAllowed-len(own))
		state := "AVAILABLE"
		if s.now().Before(effective.Settings.StartsAt) {
			state = "UPCOMING"
		} else if !s.now().Before(effective.Settings.EndsAt) {
			state = "ENDED"
		}
		if latest != nil {
			state = "SUBMITTED"
		}
		if active >= 0 {
			state = "IN_PROGRESS"
		}
		m["studentStatus"] = state
		m["attemptsUsed"] = len(own)
		m["attemptsRemaining"] = remaining
		m["hasFinalizedAttempt"] = finalized
		m["canStart"] = current && status(effective, s.now()) == "ONGOING" && active < 0 && remaining > 0
		m["canResume"] = false
		if active >= 0 {
			m["canResume"] = s.continuation(tx, v, own[active]) == nil
		}
	}
	m["questions"] = questions
	return m, nil
}
func (s *Service) Get(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, false, "exams.read learning.read", func(tx *gorm.DB, p identity.Principal) error {
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		student := p.User.Role == "STUDENT"
		if !student {
			if !p.Can("exams.read") {
				return identity.ErrForbidden
			}
			if _, e = s.teacher(tx, p, v, "READ"); e != nil {
				return e
			}
		}
		out, e = s.examView(tx, p, v, student)
		if e != nil || student {
			return e
		}
		// Teacher previews and printing use the frozen snapshot image, including
		// when the original bank question has changed or been removed.
		questions := out["questions"].([]any)
		for i, item := range questions {
			q := item.(Question)
			projected := asMap(q)
			if q.ImageEnabled && q.ImageObjectID != nil {
				if s.Storage == nil {
					return identity.ErrStorageUnavailable
				}
				image, err := s.Storage.AccessQuestionTx(ctx, tx, t, *q.ImageObjectID)
				if err != nil {
					return err
				}
				projected["imageUrl"] = image
			}
			questions[i] = projected
		}
		return nil
	})
	return out, e
}
func (s *Service) List(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]map[string]any, error) {
	out := []map[string]any{}
	e := s.within(ctx, t, p, false, "exams.read learning.read", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "STUDENT" && p.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		var rows []Exam
		q := tx.Order("updated_at DESC,id")
		if p.User.Role == "STUDENT" {
			q = q.Where("id IN (SELECT exam_id FROM exam_recipients WHERE student_id=?) OR id IN (SELECT exam_id FROM exam_attempts WHERE student_id=?)", p.User.ID, p.User.ID)
		} else {
			if !p.Can("exams.read") {
				return identity.ErrForbidden
			}
			q = q.Where("deleted_at IS NULL")
		}
		if e := q.Find(&rows).Error; e != nil {
			return e
		}
		for _, v := range rows {
			if p.User.Role == "TEACHER" {
				if _, e := s.teacher(tx, p, v, "READ"); e != nil {
					if e == gorm.ErrRecordNotFound || e == identity.ErrForbidden {
						continue
					}
					return e
				}
			}
			m, e := s.examView(tx, p, v, p.User.Role == "STUDENT")
			if e != nil {
				return e
			}
			out = append(out, m)
		}
		return nil
	})
	return out, e
}
