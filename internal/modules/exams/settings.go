package exams

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

type Defaults struct {
	DurationMinutes      int  `json:"durationMinutes"`
	AttemptsAllowed      int  `json:"attemptsAllowed"`
	AvailabilityDays     int  `json:"availabilityDays"`
	ShuffleQuestions     bool `json:"shuffleQuestions"`
	ShuffleAnswers       bool `json:"shuffleAnswers"`
	ShowScoreImmediately bool `json:"showScoreImmediately"`
	ShowCorrectAnswers   bool `json:"showCorrectAnswers"`
}
type teacherSettings struct {
	TeacherID    uuid.UUID `gorm:"primaryKey"`
	ExamDefaults Defaults  `gorm:"serializer:json;type:jsonb"`
	UpdatedAt    time.Time
}

func (teacherSettings) TableName() string { return "teacher_settings" }
func (s *Service) Defaults(ctx context.Context, t tenancy.Tenant, p identity.Principal, in *Defaults) (map[string]any, error) {
	out := map[string]any{}
	perm := "teacher_settings.read"
	if in != nil {
		perm = "teacher_settings.update"
	}
	e := s.within(ctx, t, p, in != nil, perm, func(tx *gorm.DB, a identity.Principal) error {
		if a.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		v := teacherSettings{TeacherID: a.User.ID, ExamDefaults: Defaults{DurationMinutes: 45, AttemptsAllowed: 1, AvailabilityDays: 7, ShowScoreImmediately: true, ShowCorrectAnswers: true}}
		e := tx.Where("teacher_id=?", a.User.ID).Take(&v).Error
		if e != nil && e != gorm.ErrRecordNotFound {
			return e
		}
		configured := e == nil
		var at *time.Time
		if configured {
			at = &v.UpdatedAt
		}
		if in != nil {
			if in.DurationMinutes < 1 || in.DurationMinutes > 1440 || in.AttemptsAllowed < 1 || in.AttemptsAllowed > 20 || in.AvailabilityDays < 1 || in.AvailabilityDays > 365 {
				return invalid("Cấu hình đề mặc định không hợp lệ")
			}
			v.ExamDefaults = *in
			v.UpdatedAt = s.now()
			if e = tx.Save(&v).Error; e != nil {
				return e
			}
			configured = true
			at = &v.UpdatedAt
		}
		out = map[string]any{"examDefaults": v.ExamDefaults, "configured": configured, "updatedAt": at}
		return nil
	})
	return out, e
}
func validateSettings(v *Settings) error {
	if v.StartsAt.IsZero() || !v.EndsAt.After(v.StartsAt) || v.DurationMinutes < 1 || v.DurationMinutes > 1440 || v.AttemptsAllowed < 1 || v.AttemptsAllowed > 1000 {
		return invalid("Lịch thi, thời lượng hoặc số lượt không hợp lệ")
	}
	if v.ExamVersionCount == 0 {
		v.ExamVersionCount = 1
	}
	if v.ExamVersionCount < 1 || v.ExamVersionCount > 10 {
		return invalid("Số mã đề từ 1 đến 10")
	}
	if v.ExamVersionCount > 1 {
		v.ShuffleQuestions = true
		v.ShuffleAnswers = true
	}
	if v.AnswerReleasePolicy == "" {
		v.AnswerReleasePolicy = "NEVER"
		if v.ShowCorrectAnswers {
			v.AnswerReleasePolicy = "AFTER_EXAM_END"
		}
	}
	if !map[string]bool{"NEVER": true, "AFTER_SUBMIT": true, "AFTER_EXAM_END": true, "AFTER_RESULT_PUBLISHED": true}[v.AnswerReleasePolicy] {
		return invalid("Chính sách mở đáp án không hợp lệ")
	}
	return nil
}
