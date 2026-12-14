package studycoach

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/aiqueue"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"strconv"
	"time"
)

var errBusy = errors.New("study coach operation has a live lease")

func stringID(i int) string { return strconv.Itoa(i) }
func (s *Service) Handle(ctx context.Context, t tenancy.Tenant, event jobs.Event) (result error) {
	var ref struct {
		JobID uuid.UUID `json:"jobId"`
	}
	if event.EventType != Processing || json.Unmarshal(event.Payload, &ref) != nil || ref.JobID != event.AggregateID {
		return asynq.SkipRetry
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var job Job
	var material Material
	var source storage.AISource
	claimed := false
	token := uuid.New()
	e := s.Store.Within(ctx, t, func(tx *gorm.DB) error { return tx.Where("id=?", ref.JobID).Take(&job).Error })
	if e != nil {
		return e
	}
	if job.Status == "COMPLETED" || job.Status == "CANCELLED" || job.Status == "FAILED" {
		return nil
	}
	if job.Status == "PROCESSING" && job.LeaseUntil != nil && job.LeaseUntil.After(time.Now()) {
		return errBusy
	}
	if e = s.Recover(ctx, t); e != nil {
		return e
	}
	// Take a turn in the school's AI queue before claiming: when the school is busy the job
	// stays PENDING and is retried later, without spending one of its three attempts.
	if s.AI != nil {
		slot, e := s.AI.Slot(ctx, t, job.OwnerID, "STUDY_MATERIAL", aiqueue.Background, studyLeaseDuration)
		if e != nil {
			return e
		}
		defer slot.Release()
	}
	e = s.within(ctx, t, job.principal(), "study.create", func(tx *gorm.DB, p identity.Principal) error {
		if e := tx.Where("id=?", ref.JobID).Take(&job).Error; e != nil {
			return e
		}
		if job.Status != "PENDING" {
			return errBusy
		}
		var e error
		material, e = materialTx(tx, p.User.ID, job.MaterialID)
		if e != nil {
			return e
		}
		expectedBundle := job.ID
		if job.BaseBundleID != nil {
			expectedBundle = *job.BaseBundleID
		}
		if material.GenerationID == nil || *material.GenerationID != expectedBundle || material.Version != job.ContentVersion {
			return conflict("Tác vụ đã bị thay thế")
		}
		if _, e = academic.ContentSubjectTx(tx, material.SubjectID); e != nil {
			return e
		}
		source, e = storage.StudySourceTx(tx, material.ObjectID, p.User.ID)
		if e != nil {
			return e
		}
		if source.Hash != job.SourceHash {
			return conflict("Tài liệu đã thay đổi")
		}
		lease := time.Now().UTC().Add(studyLeaseDuration)
		job.LeaseToken = &token
		job.LeaseUntil = &lease
		job.Attempts++
		job.Status = "PROCESSING"
		job.ReservationID = nil
		if e = tx.Model(&job).Updates(map[string]any{"status": "PROCESSING", "lease_token": token, "lease_until": lease, "attempts": job.Attempts, "reservation_id": nil, "error_code": nil, "retryable": false, "updated_at": time.Now().UTC()}).Error; e != nil {
			return e
		}
		claimed = true
		return nil
	})
	if e != nil {
		if errors.Is(e, errBusy) {
			return e
		}
		// Rejected owner/session/source is terminal; no provider work has started.
		return s.finishFailure(ctx, t, job, uuid.Nil, e, false)
	}
	if !claimed {
		return nil
	}
	ctx, stopHeartbeat := s.heartbeat(ctx, t, job, token)
	defer stopHeartbeat()
	defer func() {
		if result != nil {
			cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer done()
			retry := ai.Retryable(result) && job.Attempts < 3
			if err := s.finishFailure(cleanup, t, job, token, result, retry); err != nil {
				result = err
			} else if !retry {
				result = nil
			}
		}
	}()
	if s.Provider == nil {
		return ai.ErrDisabled
	}
	if s.Provider.Model() != job.Model {
		return &ai.Error{Code: "AI_MODEL_CHANGED"}
	}
	if s.Storage == nil {
		return identity.ErrStorageUnavailable
	}
	data, e := s.Storage.ReadAISource(ctx, t, source)
	if e != nil {
		return e
	}
	chunks, e := ai.ExtractPDF(ctx, data)
	if e != nil {
		return e
	}
	prompt := generationPrompt(chunks)
	var base Bundle
	schema := bundleSchema()
	if job.BaseBundleID != nil {
		e = s.within(ctx, t, job.principal(), "study.create", func(tx *gorm.DB, p identity.Principal) error {
			_, row, b, err := bundleTx(tx, p.User.ID, job.MaterialID)
			if err != nil {
				return err
			}
			if row.ID != *job.BaseBundleID {
				return conflict("Bộ học đã thay đổi")
			}
			base = b
			return nil
		})
		if e != nil {
			return e
		}
		prompt = practicePrompt(chunks, base, job.PracticeKind)
		schema = practiceSchema(job.PracticeKind, false)
	}
	budget := int64(len(prompt) + studyMaxOutputTokens)
	e = s.within(ctx, t, job.principal(), "study.create", func(tx *gorm.DB, p identity.Principal) error {
		if e := tx.Where("id=? AND status='PROCESSING' AND lease_token=? AND lease_until>now()", job.ID, token).Take(&Job{}).Error; e != nil {
			return conflict("Tác vụ mất quyền xử lý")
		}
		entitled, e := saas.Entitled(tx, "ai")
		if e != nil {
			return e
		}
		if !entitled {
			return saas.ErrQuota
		}
		reservation, e := saas.Reserve(tx, "ai_tokens", budget, "study:"+job.ID.String()+":"+stringID(job.Attempts))
		if e != nil {
			return e
		}
		job.ReservationID = &reservation
		return tx.Model(&Job{}).Where("id=?", job.ID).Update("reservation_id", reservation).Error
	})
	if e != nil {
		return e
	}
	validate := func(raw []byte) (Bundle, error) {
		if job.BaseBundleID == nil {
			return validateBundle(raw, chunks)
		}
		return validatePractice(raw, chunks, base, job.PracticeKind)
	}
	reserveRepair := func(extra int64) error {
		var replacement uuid.UUID
		// Replace the reservation atomically, keeping its full prior budget plus
		// the bounded repair call. Recovery always sees one durable reservation.
		err := s.within(ctx, t, job.principal(), "study.create", func(tx *gorm.DB, p identity.Principal) error {
			var current Job
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND status='PROCESSING' AND lease_token=? AND lease_until>now()", job.ID, token).Take(&current).Error; err != nil {
				return conflict("Tác vụ mất quyền xử lý")
			}
			m, err := materialTx(tx, p.User.ID, job.MaterialID)
			if err != nil {
				return err
			}
			expected := job.ID
			if job.BaseBundleID != nil {
				expected = *job.BaseBundleID
			}
			if m.GenerationID == nil || *m.GenerationID != expected || m.Version != job.ContentVersion || current.ReservationID == nil {
				return conflict("Phiên bản tài liệu đã thay đổi")
			}
			source, err := storage.StudySourceTx(tx, m.ObjectID, p.User.ID)
			if err != nil {
				return err
			}
			if source.Hash != job.SourceHash {
				return conflict("Nguồn không còn khớp")
			}
			if _, err = academic.ContentSubjectTx(tx, m.SubjectID); err != nil {
				return err
			}
			if err = saas.Settle(tx, *current.ReservationID, false); err != nil {
				return err
			}
			replacement, err = saas.Reserve(tx, "ai_tokens", budget+extra, "study:"+job.ID.String()+":"+stringID(job.Attempts)+":source-repair")
			if err != nil {
				return err
			}
			return tx.Model(&current).Update("reservation_id", replacement).Error
		})
		if err == nil {
			budget += extra
			job.ReservationID = &replacement
		}
		return err
	}
	bundle, usage, e := generateStudyContent(ctx, s.Provider, prompt, schema, chunks, validate, reserveRepair)
	if e != nil {
		return e
	}
	canonical, _ := json.Marshal(bundle)
	return s.within(ctx, t, job.principal(), "study.create", func(tx *gorm.DB, p identity.Principal) error {
		var current Job
		if e := tx.Where("id=? AND status='PROCESSING' AND lease_token=? AND lease_until>now()", job.ID, token).Take(&current).Error; e != nil {
			return conflict("Tác vụ mất quyền xử lý")
		}
		m, e := materialTx(tx, p.User.ID, job.MaterialID)
		if e != nil {
			return e
		}
		expectedBundle := job.ID
		if job.BaseBundleID != nil {
			expectedBundle = *job.BaseBundleID
		}
		if m.GenerationID == nil || *m.GenerationID != expectedBundle || m.Version != job.ContentVersion {
			return conflict("Phiên bản tài liệu đã thay đổi")
		}
		currentSource, e := storage.StudySourceTx(tx, m.ObjectID, p.User.ID)
		if e != nil {
			return e
		}
		if currentSource.Hash != job.SourceHash {
			return conflict("Nguồn không còn khớp")
		}
		if _, e = academic.ContentSubjectTx(tx, m.SubjectID); e != nil {
			return e
		}
		row := BundleRow{ID: job.ID, MaterialID: m.ID, OwnerID: p.User.ID, GenerationVersion: job.GenerationVersion, SourceHash: job.SourceHash, Model: job.Model, Payload: canonical, CreatedAt: time.Now().UTC()}
		if job.BaseBundleID == nil {
			if e = tx.Create(&row).Error; e != nil {
				return e
			}
		} else {
			_, original, currentBundle, err := bundleTx(tx, p.User.ID, m.ID)
			if err != nil {
				return err
			}
			merged, err := appendPractice(currentBundle, bundle)
			if err != nil {
				return err
			}
			added := Bundle{Flashcards: merged.Flashcards[len(currentBundle.Flashcards):], Questions: merged.Questions[len(currentBundle.Questions):]}
			payload, err := json.Marshal(added)
			if err != nil {
				return err
			}
			batch := PracticeBatch{ID: job.ID, BundleID: original.ID, OwnerID: p.User.ID, GenerationVersion: job.GenerationVersion, Payload: payload, CreatedAt: time.Now().UTC()}
			if e = tx.Create(&batch).Error; e != nil {
				return e
			}
		}
		if s.BeforePublish != nil {
			if e = s.BeforePublish(tx); e != nil {
				return e
			}
		}
		charge := int64(usage.Input + usage.Output)
		if charge == 0 {
			charge = budget
		}
		if usage.Input < 0 || usage.Output < 0 || charge > budget {
			return ai.ErrOutput
		}
		if e = tx.Exec("SELECT platform.settle_ai_quota(?,?)", *current.ReservationID, charge).Error; e != nil {
			return e
		}
		now := time.Now().UTC()
		pages := 0
		for _, c := range chunks {
			pages = max(pages, c.Page)
		}
		if e = tx.Model(&m).Updates(map[string]any{"processing_status": "COMPLETED", "failure_code": nil, "processed_at": now, "page_count": pages, "updated_at": now}).Error; e != nil {
			return e
		}
		return tx.Model(&current).Updates(map[string]any{"status": "COMPLETED", "lease_token": nil, "lease_until": nil, "completed_at": now, "updated_at": now}).Error
	})
}
func (s *Service) finishFailure(ctx context.Context, t tenancy.Tenant, job Job, token uuid.UUID, cause error, retry bool) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := gate(tx); e != nil {
			return e
		}
		var current Job
		q := tx.Where("id=? AND status IN('PENDING','PROCESSING')", job.ID)
		if token != uuid.Nil {
			q = q.Where("lease_token=?", token)
		}
		e := q.Take(&current).Error
		if e == gorm.ErrRecordNotFound {
			return nil
		}
		if e != nil {
			return e
		}
		if current.ReservationID != nil {
			if e = saas.Settle(tx, *current.ReservationID, false); e != nil {
				return e
			}
		}
		code := studyFailureCode(cause)
		fields := []any{"job_id", current.ID, "material_id", current.MaterialID, "attempt", current.Attempts, "code", code, "retryable", retry}
		var source *sourceReferenceError
		var validation *bundleValidationError
		if errors.As(cause, &source) {
			fields = append(fields, "validation_stage", "source_references", "items", source.Issues)
		} else if errors.As(cause, &validation) {
			fields = append(fields, "validation_stage", validation.Stage)
		}
		slog.Warn("study coach processing failed", fields...)
		status := "FAILED"
		if retry {
			status = "PENDING"
		}
		now := time.Now().UTC()
		if e = tx.Model(&current).Updates(map[string]any{"status": status, "lease_token": nil, "lease_until": nil, "reservation_id": nil, "error_code": code, "retryable": retry, "updated_at": now}).Error; e != nil {
			return e
		}
		if current.BaseBundleID != nil {
			return nil
		}
		mstatus := "FAILED"
		if retry {
			mstatus = "PROCESSING"
		}
		return tx.Model(&Material{}).Where("id=? AND generation_id=? AND deleted_at IS NULL", current.MaterialID, current.ID).Updates(map[string]any{"processing_status": mstatus, "failure_code": code, "updated_at": now}).Error
	})
}
func (s *Service) Recover(ctx context.Context, t tenancy.Tenant) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := gate(tx); e != nil {
			return e
		}
		var rows []Job
		if e := tx.Where("status='PROCESSING' AND lease_until<=now()").Order("lease_until").Limit(50).Find(&rows).Error; e != nil {
			return e
		}
		for _, j := range rows {
			if j.ReservationID != nil {
				if e := saas.Settle(tx, *j.ReservationID, false); e != nil {
					return e
				}
			}
			status := "PENDING"
			if j.Attempts >= 3 {
				status = "FAILED"
			}
			if e := tx.Model(&j).Updates(map[string]any{"status": status, "lease_token": nil, "lease_until": nil, "reservation_id": nil, "error_code": "STUDY_LEASE_EXPIRED", "retryable": j.Attempts < 3, "updated_at": time.Now().UTC()}).Error; e != nil {
				return e
			}
			if status == "FAILED" && j.BaseBundleID == nil {
				if e := tx.Model(&Material{}).Where("id=? AND generation_id=?", j.MaterialID, j.ID).Updates(map[string]any{"processing_status": "FAILED", "failure_code": "STUDY_LEASE_EXPIRED"}).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
}
