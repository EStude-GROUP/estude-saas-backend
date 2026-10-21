package learning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"time"
)

const SupportRefresh = "learning.subject-support-cache.v1"
const ReviewReminder = "learning.review-reminder.v1"

var vietnam = time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)

type scheduledInput struct {
	Kind   string    `json:"kind"`
	Bucket time.Time `json:"bucket"`
}

func ScheduleTx(tx *gorm.DB, t tenancy.Tenant, now time.Time) error {
	bucket := now.UTC().Truncate(5 * time.Minute)
	local := now.In(vietnam)
	kinds := []string{SupportRefresh}
	if local.Hour() >= 18 {
		kinds = append(kinds, ReviewReminder)
	}
	for _, kind := range kinds {
		key := bucket
		if kind == ReviewReminder {
			key = time.Date(local.Year(), local.Month(), local.Day(), 18, 0, 0, 0, vietnam).UTC()
		}
		if e := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_user||?,0))", kind+key.Format(time.RFC3339)).Error; e != nil {
			return e
		}
		var n int64
		if e := tx.Table("scheduler_ticks").Where("name=? AND bucket=?", kind, key).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			continue
		}
		id := stable("learning-schedule", t.ID, kind, key)
		event := jobs.Event{ID: id, EventType: kind, Consumer: "learning.v1", AggregateID: t.ID, PayloadVersion: 1, OperationID: id, Payload: raw(scheduledInput{kind, key}), OccurredAt: now.UTC()}
		if e := tx.Create(&event).Error; e != nil {
			return e
		}
		if e := tx.Exec("INSERT INTO scheduler_ticks(name,bucket,event_id) VALUES(?,?,?)", kind, key, id).Error; e != nil {
			return e
		}
	}

	return nil
}
func (s *Service) HandleScheduled(ctx context.Context, t tenancy.Tenant, event jobs.Event) error {
	var in scheduledInput
	if event.AggregateID != t.ID || event.PayloadVersion != 1 || json.Unmarshal(event.Payload, &in) != nil || in.Kind != event.EventType || !one(in.Kind, SupportRefresh, ReviewReminder) || in.Bucket.IsZero() {
		return asynq.SkipRetry
	}
	// Tenant lifecycle and schema fencing remain owned by Store.Within.
	if in.Kind == ReviewReminder {
		local := in.Bucket.In(vietnam)
		if local.Hour() != 18 || s.now().In(vietnam).Format("2006-01-02") != local.Format("2006-01-02") || s.now().Before(in.Bucket) {
			return nil
		}
		_, e := s.Remind(ctx, t, in.Bucket)
		return e
	}
	return s.RefreshReports(ctx, t)
}
func backgroundGates(tx *gorm.DB) error {
	if e := academic.GateTx(tx, false); e != nil {
		return e
	}
	if e := content.GateTx(tx, true); e != nil {
		return e
	}
	return GateTx(tx)
}
func (s *Service) RefreshReports(ctx context.Context, t tenancy.Tenant) error {
	rows := []SupportCache{}
	if e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Where("expires_at IS NULL OR expires_at<=?", s.now().Add(time.Minute)).Order("updated_at,id").Limit(10).Find(&rows).Error
	}); e != nil {
		return e
	}
	for _, row := range rows {
		e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
			p, e := identity.ServiceActorTx(tx, row.TeacherID, "TEACHER", "exams.submissions")
			if e == identity.ErrForbidden || e == gorm.ErrRecordNotFound {
				return nil
			}
			if e != nil {
				return e
			}
			if e = backgroundGates(tx); e != nil {
				return e
			}
			if e = academic.RequireCurrentTeacherTx(tx, p.User.ID, row.ClassID, row.SubjectID); e == identity.ErrForbidden || e == gorm.ErrRecordNotFound {
				return nil
			} else if e != nil {
				return e
			}
			var scope struct {
				CourseOfferingID *uuid.UUID `json:"courseOfferingId"`
			}
			if e = json.Unmarshal(row.Result, &scope); e != nil {
				return e
			}
			if scope.CourseOfferingID == nil {
				// Old unscoped caches must be rebuilt by a scoped request rather
				// than choosing a term/group in a background job.
				var native int64
				if e = tx.Model(&academic.Course{}).Where("primary_class_id=? AND subject_id=?", row.ClassID, row.SubjectID).Count(&native).Error; e != nil {
					return e
				}
				if native > 0 {
					return tx.Where("id=? AND input_hash=?", row.ID, row.InputHash).Delete(&SupportCache{}).Error
				}
			}
			if e = academic.CourseSourceTx(tx, p, scope.CourseOfferingID, "READ"); errors.Is(e, gorm.ErrRecordNotFound) || errors.Is(e, identity.ErrForbidden) {
				return nil
			} else if e != nil {
				return e
			}
			lease := uuid.New()
			result := tx.Model(&SupportCache{}).Where("id=? AND input_hash=? AND (lease_until IS NULL OR lease_until<?)", row.ID, row.InputHash, s.now()).Updates(map[string]any{"lease_token": lease, "lease_until": s.now().Add(time.Minute), "status": "RUNNING"})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return nil
			}
			exs, e := s.Exams.LearningExamsTx(tx, p, row.ClassID, row.SubjectID)
			if e != nil {
				return e
			}
			if len(exs) == 0 {
				return nil
			}
			report, e := s.subjectReportTx(tx, p, exs[len(exs)-1], DateRange{})
			if e != nil {
				return e
			}
			result = tx.Model(&SupportCache{}).Where("id=? AND lease_token=? AND lease_until>?", row.ID, lease, s.now()).Updates(map[string]any{"input_hash": report["version"], "result": raw(report), "status": "READY", "lease_token": nil, "lease_until": nil, "expires_at": s.now().Add(5 * time.Minute), "updated_at": s.now()})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return conflict("Cache lease đã hết hạn")
			}
			return s.before(tx, "support.refresh")
		})
		if e != nil {
			return e
		}
	}
	return nil
}
func (s *Service) Remind(ctx context.Context, t tenancy.Tenant, at time.Time) (map[string]int, error) {
	result := map[string]int{"sent": 0, "skipped": 0}
	rows := []Analysis{}
	e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Where("scope_type='EXAM_ATTEMPT'").Order("generated_at DESC,id").Limit(1000).Find(&rows).Error
	})
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	for _, candidate := range rows {
		key := fmt.Sprint(candidate.StudentID, candidate.ClassID, candidate.SubjectID)
		if seen[key] {
			continue
		}
		seen[key] = true
		sent := false
		e = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
			student, e := identity.ServiceActorTx(tx, candidate.StudentID, "STUDENT", "study.read")
			if e == identity.ErrForbidden || e == gorm.ErrRecordNotFound {
				return nil
			}
			if e != nil {
				return e
			}
			if e = backgroundGates(tx); e != nil {
				return e
			}
			var a Analysis
			if e = tx.Where("id=?", candidate.ID).Take(&a).Error; e != nil {
				return e
			}
			if e = academicStudent(tx, a.StudentID, a.ClassID); e != nil {
				if scopeUnavailable(e) {
					return nil
				}
				return e
			}
			exam, e := s.Exams.LearningExamTx(tx, student, a.ExamID, a.StudentID, true)
			if e == identity.ErrForbidden || e == gorm.ErrRecordNotFound {
				return nil
			}
			if e != nil {
				if scopeUnavailable(e) {
					return nil
				}
				return e
			}
			if _, e = identity.ServiceActorTx(tx, exam.TeacherID, "TEACHER", "exams.submissions"); e != nil {
				if scopeUnavailable(e) {
					return nil
				}
				return e
			}
			if e = academic.RequireCurrentTeacherTx(tx, exam.TeacherID, a.ClassID, a.SubjectID); e != nil {
				if scopeUnavailable(e) {
					return nil
				}
				return e
			}
			// A result that is no longer released is never disclosed in a reminder.
			if a.AttemptID == nil {
				return nil
			}
			source, e := s.Exams.LearningAttemptTx(ctx, tx, t, student, exam.ID, a.StudentID, *a.AttemptID, false)
			if e != nil {
				if scopeUnavailable(e) {
					return nil
				}
				return e
			}
			if sourceVersion(source) != a.InputHash {
				return nil
			}
			var r AnalysisReport
			if e = json.Unmarshal(a.Report, &r); e != nil {
				return e
			}
			accuracy, ok := r.Performance["accuracy"].(float64)
			if !ok || r.Performance["gradingStatus"] != "COMPLETE" {
				return nil
			}
			days := 7
			if accuracy < 50 {
				days = 1
			} else if accuracy < 80 {
				days = 3
			}
			last := a.GeneratedAt
			views := []MaterialView{}
			if e = tx.Where("analysis_id=?", a.ID).Find(&views).Error; e != nil {
				return e
			}
			for _, v := range views {
				if v.LastActiveAt.After(last) {
					last = v.LastActiveAt
				}
			}
			var set PracticeSet
			e = tx.Where("analysis_id=?", a.ID).Take(&set).Error
			if e != nil && e != gorm.ErrRecordNotFound {
				return e
			}
			if set.ID != uuid.Nil {
				attempts := []PracticeAttempt{}
				if e = tx.Where("practice_set_id=?", set.ID).Find(&attempts).Error; e != nil {
					return e
				}
				for _, v := range attempts {
					if v.CreatedAt.After(last) {
						last = v.CreatedAt
					}
					if v.SubmittedAt != nil && v.SubmittedAt.After(last) {
						last = *v.SubmittedAt
					}
				}
			}
			if at.Sub(last) < time.Duration(days)*24*time.Hour {
				return nil
			}
			date := at.In(vietnam).Format("2006-01-02")
			var prior struct{ CreatedAt time.Time }
			e = tx.Table("learning_reminder_deliveries").Where("student_id=?", a.StudentID).Order("created_at DESC").Take(&prior).Error
			if e != nil && e != gorm.ErrRecordNotFound {
				return e
			}
			if !prior.CreatedAt.IsZero() && at.Sub(prior.CreatedAt) < time.Duration(days)*24*time.Hour {
				return nil
			}
			claim := tx.Exec("INSERT INTO learning_reminder_deliveries(student_id,local_date,created_at) VALUES(?,?,?) ON CONFLICT DO NOTHING", a.StudentID, date, s.now())
			if claim.Error != nil {
				return claim.Error
			}
			if claim.RowsAffected == 0 {
				return nil
			}
			id := stable("review-reminder", t.ID, a.StudentID, date)
			if e = notifications.LearningTx(tx, id, a.StudentID, a.ID, "Nhắc ôn tập: "+exam.SubjectName, fmt.Sprintf("Bạn chưa có hoạt động ôn tập được ghi nhận trong %d ngày. Hãy xem lại tài liệu hoặc làm một lượt luyện; dữ liệu này chưa chứng minh mức độ thành thạo.", days), "/student/attempts/"+a.AttemptID.String()+"/study"); e != nil {
				return e
			}
			if e = s.before(tx, "reminder.send"); e != nil {
				return e
			}
			sent = true
			return nil
		})
		if e != nil {
			return nil, e
		}
		if sent {
			result["sent"]++
		} else {
			result["skipped"]++
		}
	}
	return result, nil
}

func scopeUnavailable(e error) bool {
	if errors.Is(e, gorm.ErrRecordNotFound) || errors.Is(e, identity.ErrForbidden) || errors.Is(e, identity.ErrSession) {
		return true
	}
	var policy *academic.Error
	return errors.As(e, &policy) && (policy.Status == 400 || policy.Status == 409)
}
