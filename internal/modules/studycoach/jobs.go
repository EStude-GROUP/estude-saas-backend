package studycoach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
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
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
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
		if material.GenerationID == nil || *material.GenerationID != job.ID || material.Version != job.ContentVersion {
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
		lease := time.Now().UTC().Add(3 * time.Minute)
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
	encoded, _ := json.Marshal(chunks)
	prompt := fmt.Sprintf("Tạo bộ học tập bằng tiếng Việt từ nguồn JSON. Quy mô theo lượng kiến thức: 1-4 chủ đề, 2-10 khái niệm, 4-12 flashcard, 4-12 câu hỏi; tài liệu ngắn có thể ít hơn. Không bịa kiến thức. Mỗi mục phải có trích dẫn nguyên văn và pageNumber/chunkIndex chính xác. stableKey chữ thường a-z, số, dấu gạch nối; quan hệ tham chiếu stableKey. TRUE_FALSE có options [Đúng,Sai]. FILL_BLANK chứa đúng một ___, options là các đáp án văn bản chấp nhận và tất cả được đánh dấu đúng. Nguồn: %s", encoded)
	budget := int64(len(prompt) + ai.MaxOutputTokens)
	e = s.within(ctx, t, job.principal(), "study.create", func(tx *gorm.DB, p identity.Principal) error {
		if e := tx.Where("id=? AND status='PROCESSING' AND lease_token=? AND lease_until>now()", job.ID, token).Take(&Job{}).Error; e != nil {
			return conflict("Tác vụ mất quyền xử lý")
		}
		if e := ailearning.CapacityTx(tx); e != nil {
			return e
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
	raw, usage, e := s.Provider.Generate(ctx, prompt, bundleSchema())
	if e != nil {
		return e
	}
	bundle, e := validateBundle(raw, chunks)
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
		if m.GenerationID == nil || *m.GenerationID != job.ID || m.Version != job.ContentVersion {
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
		if e = tx.Create(&row).Error; e != nil {
			return e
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
		code := "STUDY_PROCESSING_FAILED"
		var ae *ai.Error
		if errors.As(cause, &ae) {
			code = ae.Code
		}
		status := "FAILED"
		if retry {
			status = "PENDING"
		}
		now := time.Now().UTC()
		if e = tx.Model(&current).Updates(map[string]any{"status": status, "lease_token": nil, "lease_until": nil, "reservation_id": nil, "error_code": code, "retryable": retry, "updated_at": now}).Error; e != nil {
			return e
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
			if status == "FAILED" {
				if e := tx.Model(&Material{}).Where("id=? AND generation_id=?", j.MaterialID, j.ID).Updates(map[string]any{"processing_status": "FAILED", "failure_code": "STUDY_LEASE_EXPIRED"}).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
}
