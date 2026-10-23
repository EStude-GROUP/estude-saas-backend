package exams

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"time"
)

func (s *Service) continuation(tx *gorm.DB, v Exam, a Attempt) error {
	if v.ArchivedAt != nil || v.DeletedAt != nil || !v.Published || a.ExpiresAt.IsZero() || !a.ExpiresAt.After(a.StartedAt) {
		return conflict("Nguồn bài thi đã đóng hoặc thiếu bằng chứng lượt làm")
	}
	_, e := academic.ExamContinuationTx(tx, v.TermID, "LEARN")
	return e
}

// expiredContinuation lets an attempt whose deadline has passed be closed even
// after the exam was archived or the term completed: the student's work was
// already issued by the server and must be scored, not left IN_PROGRESS forever.
func (s *Service) expiredContinuation(tx *gorm.DB, v Exam, a Attempt) error {
	if a.ExpiresAt.IsZero() || !a.ExpiresAt.After(a.StartedAt) {
		return conflict("Nguồn bài thi đã đóng hoặc thiếu bằng chứng lượt làm")
	}
	_, e := academic.ExamContinuationTx(tx, v.TermID, "GRADE")
	return e
}

// closable picks the gate for acting on an attempt: past its deadline only the
// relaxed check applies, before it the exam must still be open.
func (s *Service) closable(tx *gorm.DB, v Exam, a Attempt) error {
	if !s.now().Before(a.ExpiresAt) {
		return s.expiredContinuation(tx, v, a)
	}
	return s.continuation(tx, v, a)
}

func (s *Service) Start(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, code string) (map[string]any, error) {
	var out map[string]any
	var refusal error
	e := s.within(ctx, t, p, true, "learning.submit", func(tx *gorm.DB, p identity.Principal) error {
		if p.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		r, e := s.learning(tx, p, v)
		if e != nil {
			return e
		}
		effective, e := effective(v, r)
		if e != nil {
			return e
		}
		if status(effective, s.now()) != "ONGOING" {
			return invalid("Bài thi chưa mở hoặc đã hết lịch")
		}
		if v.RequiresAccessCode && (v.AccessCodeHash == nil || bcrypt.CompareHashAndPassword([]byte(*v.AccessCodeHash), []byte(code)) != nil) {
			return identity.ErrForbidden
		}
		var rows []Attempt
		if e = tx.Where("exam_id=? AND student_id=?", v.ID, p.User.ID).Order("attempt_number DESC").Find(&rows).Error; e != nil {
			return e
		}
		for _, a := range rows {
			if a.Status == "IN_PROGRESS" {
				if s.now().Before(a.ExpiresAt) {
					out, e = s.attemptView(ctx, tx, t, p, v, a, false)
					return e
				}
				if e = s.finalizeTx(tx, v, &a, nil, uuid.Nil); e != nil {
					return e
				}
			}
		}
		if len(rows) >= effective.Settings.AttemptsAllowed {
			refusal = invalid("Đã hết số lượt làm bài")
			return nil
		}
		qs, e := decodeQuestions(v.Questions)
		if e != nil || len(qs) == 0 {
			return conflict("Thiếu snapshot đề đã công bố")
		}
		now := s.now()
		expires := now.Add(time.Duration(effective.Settings.DurationMinutes) * time.Minute)
		if effective.Settings.EndsAt.Before(expires) {
			expires = effective.Settings.EndsAt
		}
		a := Attempt{Record: record(now), ExamID: v.ID, StudentID: p.User.ID, StudentName: p.User.FullName, StudentCode: p.User.AccountName, AttemptNumber: len(rows) + 1, Status: "IN_PROGRESS", StartedAt: now, ExpiresAt: expires, AutoSubmitEligible: true, QuestionSnapshot: append(json.RawMessage(nil), v.Questions...), Answers: []Answer{}, ManualGrades: []ManualGrade{}, MaxScore: v.TotalPoints, GradingStatus: "PARTIAL", ScoringVersion: 1}
		a.ExamCode = examCode(v.ID, p.User.ID, v.Settings.ExamVersionCount)
		if e = tx.Create(&a).Error; e != nil {
			return e
		}
		if e = ScheduleExpirationTx(tx, a); e != nil {
			return e
		}
		if e = s.audit(tx, v, &a, p.User.ID, "ATTEMPT_STARTED", "", nil, map[string]any{"attemptNumber": a.AttemptNumber, "expiresAt": a.ExpiresAt}); e != nil {
			return e
		}
		out, e = s.attemptView(ctx, tx, t, p, v, a, false)
		return e
	})
	if e == nil && refusal != nil {
		e = refusal
	}
	return out, e
}
func (s *Service) GetAttempt(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, true, "learning.read exams.submissions", func(tx *gorm.DB, p identity.Principal) error {
		a, e := attempt(tx, id)
		if e != nil {
			return e
		}
		v, e := load(tx, a.ExamID)
		if e != nil {
			return e
		}
		teacher := p.User.Role == "TEACHER" && p.Can("exams.submissions")
		if teacher {
			if _, e = s.teacher(tx, p, v, "READ"); e != nil {
				return e
			}
		} else if p.User.Role != "STUDENT" || a.StudentID != p.User.ID || !p.Can("learning.read") {
			return gorm.ErrRecordNotFound
		}
		if a.Status == "IN_PROGRESS" && !s.now().Before(a.ExpiresAt) && s.expiredContinuation(tx, v, a) == nil {
			if e = s.finalizeTx(tx, v, &a, nil, uuid.Nil); e != nil {
				return e
			}
		}
		out, e = s.attemptView(ctx, tx, t, p, v, a, teacher)
		return e
	})
	return out, e
}
func (s *Service) SaveAnswer(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in Answer) (map[string]any, error) {
	var out map[string]any
	expired := false
	e := s.within(ctx, t, p, true, "learning.submit", func(tx *gorm.DB, p identity.Principal) error {
		a, e := attempt(tx, id)
		if e != nil {
			return e
		}
		if p.User.Role != "STUDENT" || a.StudentID != p.User.ID {
			return gorm.ErrRecordNotFound
		}
		v, e := load(tx, a.ExamID)
		if e != nil {
			return e
		}
		if a.Status != "IN_PROGRESS" {
			return conflict("Bài đã nộp")
		}
		if e = s.closable(tx, v, a); e != nil {
			return e
		}
		if !s.now().Before(a.ExpiresAt) {
			if e = s.finalizeTx(tx, v, &a, nil, uuid.Nil); e != nil {
				return e
			}
			expired = true
			return nil
		}
		qs, e := decodeQuestions(a.QuestionSnapshot)
		if e != nil {
			return e
		}
		found := false
		for _, q := range qs {
			if q.QuestionID == in.QuestionID {
				found = true
				if e = validateAnswer(&in, q); e != nil {
					return e
				}
				break
			}
		}
		if !found {
			return invalid("Câu hỏi không thuộc snapshot lượt làm")
		}
		answers := []Answer{}
		for _, old := range a.Answers {
			if old.QuestionID != in.QuestionID {
				answers = append(answers, old)
				continue
			}
			if in.ClientSequence != nil && old.ClientSequence != nil && *old.ClientSequence >= *in.ClientSequence {
				out, e = s.attemptView(ctx, tx, t, p, v, a, false)
				return e
			}
		}
		answers = append(answers, in)
		a.Answers = answers
		a.Revision++
		a.UpdatedAt = s.now()
		if e = tx.Save(&a).Error; e != nil {
			return e
		}
		out, e = s.attemptView(ctx, tx, t, p, v, a, false)
		return e
	})
	if e == nil && expired {
		e = invalid("Đã hết thời gian làm bài; bài đã tự nộp")
	}
	return out, e
}
func (s *Service) Submit(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, in []Answer) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, t, p, true, "learning.submit", func(tx *gorm.DB, p identity.Principal) error {
		a, e := attempt(tx, id)
		if e != nil {
			return e
		}
		if p.User.Role != "STUDENT" || a.StudentID != p.User.ID {
			return gorm.ErrRecordNotFound
		}
		v, e := load(tx, a.ExamID)
		if e != nil {
			return e
		}
		if a.Status == "SUBMITTED" {
			out, e = s.attemptView(ctx, tx, t, p, v, a, false)
			return e
		}
		if e = s.closable(tx, v, a); e != nil {
			return e
		}
		if s.now().Before(a.ExpiresAt) {
			if in == nil {
				return invalid("Thiếu danh sách câu trả lời")
			}
			qs, e := decodeQuestions(a.QuestionSnapshot)
			if e != nil {
				return e
			}
			seen := map[uuid.UUID]bool{}
			for i := range in {
				if seen[in[i].QuestionID] {
					return invalid("Câu trả lời trùng")
				}
				seen[in[i].QuestionID] = true
				found := false
				for _, q := range qs {
					if q.QuestionID == in[i].QuestionID {
						found = true
						if e = validateAnswer(&in[i], q); e != nil {
							return e
						}
						break
					}
				}
				if !found {
					return invalid("Câu hỏi không thuộc lượt làm")
				}
			}
		}
		// The deadline is checked again after locks by finalizeTx; late payload never replaces persisted autosaves.
		if e = s.finalizeTx(tx, v, &a, in, p.User.ID); e != nil {
			return e
		}
		out, e = s.attemptView(ctx, tx, t, p, v, a, false)
		return e
	})
	return out, e
}
func (s *Service) finalizeTx(tx *gorm.DB, v Exam, a *Attempt, submitted []Answer, actor uuid.UUID) error {
	if a.Status == "SUBMITTED" {
		return nil
	}
	if e := s.closable(tx, v, *a); e != nil {
		return e
	}
	if !a.AutoSubmitEligible {
		return conflict("Lượt làm thiếu bằng chứng tự nộp")
	}
	before := *a
	now := s.now()
	timedOut := !now.Before(a.ExpiresAt)
	if !timedOut && submitted != nil {
		a.Answers = submitted
	}
	qs, e := decodeQuestions(a.QuestionSnapshot)
	if e != nil {
		return e
	}
	score, correct, pending, e := scoreQuestions(qs, a.Answers, a.ManualGrades)
	if e != nil {
		return e
	}
	at := now
	if timedOut {
		at = a.ExpiresAt
		actor = uuid.Nil
	}
	seconds := max(0, int(at.Sub(a.StartedAt).Seconds()))
	a.Status = "SUBMITTED"
	a.SubmittedAt = &at
	a.DurationSeconds = &seconds
	a.AutoSubmitEligible = false
	a.Score = &score
	a.CorrectCount = &correct
	a.GradingStatus = "FINALIZED"
	if pending {
		a.GradingStatus = "PARTIAL"
	} else {
		a.FinalizedAt = &at
	}
	a.Revision++
	a.UpdatedAt = now
	if e = tx.Save(a).Error; e != nil {
		return e
	}
	if e = s.syncDraft(tx, v, a.StudentID, actor, "ATTEMPT_SUBMITTED"); e != nil {
		return e
	}
	return s.audit(tx, v, a, actor, "ATTEMPT_SUBMITTED", "", map[string]any{"status": before.Status, "revision": before.Revision}, map[string]any{"status": a.Status, "score": a.Score, "gradingStatus": a.GradingStatus, "timedOut": timedOut})
}
func (s *Service) family(tx *gorm.DB, v Exam) ([]uuid.UUID, error) {
	root := v.ID
	if v.MakeupOfExamID != nil {
		root = *v.MakeupOfExamID
	}
	ids := []uuid.UUID{root}
	var children []uuid.UUID
	e := tx.Model(&Exam{}).Where("makeup_of_exam_id=? AND published", root).Pluck("id", &children).Error
	return append(ids, children...), e
}
func (s *Service) syncDraft(tx *gorm.DB, v Exam, student, actor uuid.UUID, reason string) error {
	item, e := s.ensureItem(tx, actor, v)
	if e != nil {
		return e
	}
	ids, e := s.family(tx, v)
	if e != nil {
		return e
	}
	var rows []Attempt
	if e = tx.Where("exam_id IN ? AND student_id=? AND status='SUBMITTED'", ids, student).Find(&rows).Error; e != nil {
		return e
	}
	best := bestAttempt(rows)
	c := gradebook.Change{Item: item, StudentID: student, ActorID: actor, Evaluation: "NOT_GRADED", At: s.now(), Reason: reason}
	if best != nil {
		score, e := gradebook.Normalize(*best.Score, best.MaxScore, item.MaxScore)
		if e != nil {
			return e
		}
		c.Evaluation = "GRADED"
		c.Score = &score
		c.AttemptID = &best.ID
		c.GradedAt = best.FinalizedAt
	}
	_, e = gradebook.SetSourceTx(tx, c)
	return e
}
