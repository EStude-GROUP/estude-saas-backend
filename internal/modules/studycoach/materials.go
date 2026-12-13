package studycoach

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

const Processing = "study-coach.material-processing.v1"
const Consumer = "study-coach.v1"

// Backlog bounds only; the AI queue decides who is served next.
const (
	maxPendingPerStudent = 3
	maxPendingPerSchool  = 300
)

type UploadInput struct {
	FileName    string    `json:"fileName"`
	ContentType string    `json:"contentType"`
	FileSize    int64     `json:"fileSize"`
	SubjectID   uuid.UUID `json:"subjectId"`
}

func (s *Service) Capabilities(ctx context.Context, t tenancy.Tenant, p identity.Principal) (map[string]any, error) {
	out := map[string]any{}
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		enabled, e := saas.Entitled(tx, "ai")
		if e != nil {
			return e
		}
		for _, k := range []string{"materials", "knowledgeMap", "flashcards", "quiz", "mastery", "insights", "adaptiveLearning"} {
			out[k] = map[string]bool{"enabled": true}
		}
		out["insights"] = map[string]bool{"enabled": s.InsightsEnabled}
		out["materials"] = map[string]bool{"enabled": s.Storage != nil}
		out["processing"] = map[string]bool{"enabled": enabled && s.Provider != nil && s.Storage != nil}
		return nil
	})
	return out, e
}
func (s *Service) Materials(ctx context.Context, t tenancy.Tenant, p identity.Principal, page, limit int, id uuid.UUID) (any, error) {
	if page < 1 || page > 1000000 || limit < 1 || limit > 100 {
		return nil, invalid("Phân trang không hợp lệ")
	}
	var out any
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		if id != uuid.Nil {
			m, e := materialTx(tx, p.User.ID, id)
			out = m.view()
			return e
		}
		rows := []Material{}
		var total int64
		q := tx.Model(&Material{}).Where("owner_id=? AND deleted_at IS NULL", p.User.ID)
		if e := q.Count(&total).Error; e != nil {
			return e
		}
		if e := q.Order("created_at DESC,id").Limit(limit).Offset((page - 1) * limit).Find(&rows).Error; e != nil {
			return e
		}
		for i := range rows {
			rows[i] = rows[i].view()
		}
		out = map[string]any{"items": rows, "meta": map[string]any{"page": page, "limit": limit, "total": total, "totalPages": (total + int64(limit) - 1) / int64(limit)}}
		return nil
	})
	return out, e
}
func (s *Service) Upload(ctx context.Context, t tenancy.Tenant, p identity.Principal, in UploadInput) (any, error) {
	var out any
	e := s.within(ctx, t, p, "study.create", func(tx *gorm.DB, p identity.Principal) error {
		if s.Storage == nil {
			return identity.ErrStorageUnavailable
		}
		if _, e := academic.ContentSubjectTx(tx, in.SubjectID); e != nil {
			return e
		}
		var n int64
		if e := tx.Model(&Material{}).Where("owner_id=? AND deleted_at IS NULL", p.User.ID).Count(&n).Error; e != nil {
			return e
		}
		if n >= 100 {
			return conflict("Đã đạt giới hạn 100 tài liệu; hãy xóa tài liệu không dùng")
		}
		u, e := s.Storage.BeginStudyTx(ctx, tx, t, p.User.ID, storage.UploadInput{OriginalName: in.FileName, MimeType: in.ContentType, Size: in.FileSize})
		if e != nil {
			return e
		}
		now := time.Now().UTC()
		m := Material{ID: uuid.New(), OwnerID: p.User.ID, SubjectID: in.SubjectID, ObjectID: u.Object.ID, Title: in.FileName, MimeType: in.ContentType, Size: in.FileSize, UploadStatus: "PENDING", ProcessingStatus: "PENDING", Version: 1, CreatedAt: now, UpdatedAt: now}
		if e = tx.Create(&m).Error; e != nil {
			return e
		}
		out = map[string]any{"material": m.view(), "uploadUrl": u.URL, "method": "PUT", "expiresIn": 600}
		return nil
	})
	return out, e
}
func (s *Service) Confirm(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (Material, error) {
	var m Material
	guard := func(tx *gorm.DB) error {
		actor, e := identity.AuthorizeTx(tx, p, "study.create")
		if e != nil {
			return e
		}
		if actor.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = gate(tx); e != nil {
			return e
		}
		m, e = materialTx(tx, actor.User.ID, id)
		return e
	}
	if s.Storage == nil {
		return m, identity.ErrStorageUnavailable
	}
	if e := s.Store.Within(ctx, t, guard); e != nil {
		return m, e
	}
	if _, e := s.Storage.ConfirmStudy(ctx, t, m.ObjectID, guard); e != nil {
		return m, e
	}
	e := s.within(ctx, t, p, "study.create", func(tx *gorm.DB, p identity.Principal) error {
		var e error
		m, e = materialTx(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		if _, e = storage.StudySourceTx(tx, m.ObjectID, p.User.ID); e != nil {
			return e
		}
		m.UploadStatus = "READY"
		m.UpdatedAt = time.Now().UTC()
		return tx.Model(&m).Updates(map[string]any{"upload_status": "READY", "updated_at": m.UpdatedAt}).Error
	})
	return m.view(), e
}
func (s *Service) Process(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (Job, error) {
	var out Job
	e := s.within(ctx, t, p, "study.create", func(tx *gorm.DB, p identity.Principal) error {
		m, e := materialTx(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		if m.UploadStatus != "READY" {
			return conflict("Xác nhận tải tài liệu trước khi xử lý")
		}
		if s.Provider == nil {
			return ai.ErrDisabled
		}
		if m.GenerationID != nil {
			if e = tx.Where("id=?", m.GenerationID).Take(&out).Error; e != nil {
				return e
			}
			if out.Status == "COMPLETED" || out.Status == "PENDING" || out.Status == "PROCESSING" {
				return nil
			}
		}
		if _, e = academic.ContentSubjectTx(tx, m.SubjectID); e != nil {
			return e
		}
		source, e := storage.StudySourceTx(tx, m.ObjectID, p.User.ID)
		if e != nil {
			return e
		}
		entitled, e := saas.Entitled(tx, "ai")
		if e != nil {
			return e
		}
		if !entitled {
			return saas.ErrQuota
		}
		// Materials wait their turn in the AI queue; these limits only stop an unbounded backlog.
		var n, mine int64
		if e = tx.Model(&Job{}).Where("status IN('PENDING','PROCESSING')").Count(&n).Error; e != nil {
			return e
		}
		if e = tx.Model(&Job{}).Where("status IN('PENDING','PROCESSING') AND owner_id=?", p.User.ID).Count(&mine).Error; e != nil {
			return e
		}
		if mine >= maxPendingPerStudent {
			return &academic.Error{Status: 429, Message: "Bạn đang có nhiều tài liệu chờ xử lý; hãy đợi một tài liệu hoàn tất rồi thử lại"}
		}
		if n >= maxPendingPerSchool {
			return &academic.Error{Status: 429, Message: "Hàng đợi xử lý tài liệu của trường đang đầy, vui lòng thử lại sau"}
		}
		version := 1
		if m.GenerationID != nil {
			version = out.GenerationVersion + 1
		}
		now := time.Now().UTC()
		out = Job{ID: uuid.New(), OwnerID: p.User.ID, SessionID: p.Session.ID, MaterialID: m.ID, ContentVersion: m.Version, GenerationVersion: version, SourceHash: source.Hash, Status: "PENDING", Model: s.Provider.Model(), CreatedAt: now, UpdatedAt: now}
		if e = tx.Create(&out).Error; e != nil {
			return e
		}
		if e = tx.Model(&m).Updates(map[string]any{"generation_id": out.ID, "processing_status": "PROCESSING", "failure_code": nil, "updated_at": now}).Error; e != nil {
			return e
		}
		return jobs.EmitFor(tx, Processing, Consumer, out.ID, 1, out.ID, map[string]any{"jobId": out.ID})
	})
	return out, e
}
func (s *Service) Cancel(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, remove bool) (any, error) {
	var out any
	e := s.within(ctx, t, p, "study.create", func(tx *gorm.DB, p identity.Principal) error {
		m, e := materialTx(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		var job Job
		if m.GenerationID != nil {
			if e = tx.Where("id=? AND owner_id=?", m.GenerationID, p.User.ID).Take(&job).Error; e != nil {
				return e
			}
			if job.Status == "PENDING" || job.Status == "PROCESSING" {
				if job.ReservationID != nil {
					if e = saas.Settle(tx, *job.ReservationID, false); e != nil {
						return e
					}
				}
				now := time.Now().UTC()
				job.Status = "CANCELLED"
				job.CompletedAt = &now
				job.UpdatedAt = now
				if e = tx.Model(&job).Updates(map[string]any{"status": "CANCELLED", "lease_token": nil, "lease_until": nil, "completed_at": now, "updated_at": now}).Error; e != nil {
					return e
				}
				if e = tx.Model(&m).Updates(map[string]any{"processing_status": "CANCELLED", "updated_at": now}).Error; e != nil {
					return e
				}
			}
		} else {
			if !remove {
				return conflict("Tài liệu chưa có tác vụ xử lý")
			}
		}
		out = job
		if remove {
			// Stop supplemental work too; its material stays READY while it runs.
			active := []Job{}
			if e = tx.Where("material_id=? AND owner_id=? AND base_bundle_id IS NOT NULL AND status IN('PENDING','PROCESSING')", m.ID, p.User.ID).Find(&active).Error; e != nil {
				return e
			}
			for _, pending := range active {
				if pending.ReservationID != nil {
					if e = saas.Settle(tx, *pending.ReservationID, false); e != nil {
						return e
					}
				}
				if e = tx.Model(&pending).Updates(map[string]any{"status": "CANCELLED", "lease_token": nil, "lease_until": nil, "completed_at": time.Now().UTC(), "updated_at": time.Now().UTC()}).Error; e != nil {
					return e
				}
			}
			if e = storage.RetireStudyTx(tx, m.ObjectID); e != nil {
				return e
			}
			if e = tx.Model(&m).Updates(map[string]any{"deleted_at": time.Now().UTC(), "updated_at": time.Now().UTC()}).Error; e != nil {
				return e
			}
			out = map[string]any{"id": m.ID}
		}
		return nil
	})
	return out, e
}
func (s *Service) Job(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (Job, error) {
	var out Job
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		if e := tx.Where("id=? AND owner_id=?", id, p.User.ID).Take(&out).Error; e != nil {
			return e
		}
		_, e := materialTx(tx, p.User.ID, out.MaterialID)
		return e
	})
	return out, e
}
func (s *Service) KnowledgeMap(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (any, error) {
	var out any
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, p identity.Principal) error {
		m, row, b, e := bundleTx(tx, p.User.ID, id)
		if e != nil {
			return e
		}
		topics := []any{}
		relations := []any{}
		for _, topic := range b.Topics {
			concepts := []any{}
			for _, c := range b.Concepts {
				if c.TopicStableKey == topic.StableKey {
					concepts = append(concepts, map[string]any{"id": stableID(row.ID, "concept", c.StableKey), "stableKey": c.StableKey, "title": c.Title, "definition": c.Explanation, "importance": c.Importance})
				}
			}
			var parent any
			if topic.ParentTopicStableKey != nil {
				parent = stableID(row.ID, "topic", *topic.ParentTopicStableKey)
			}
			topics = append(topics, map[string]any{"id": stableID(row.ID, "topic", topic.StableKey), "stableKey": topic.StableKey, "parentTopicId": parent, "title": topic.Title, "summary": topic.Description, "order": topic.Order, "concepts": concepts})
		}
		for i, r := range b.Relations {
			relations = append(relations, map[string]any{"id": stableID(row.ID, "relation", stringID(i)), "fromConceptId": stableID(row.ID, "concept", r.FromConceptStableKey), "toConceptId": stableID(row.ID, "concept", r.ToConceptStableKey), "type": r.Type})
		}
		out = map[string]any{"materialId": m.ID, "materialTitle": m.Title, "mapId": row.ID, "title": b.KnowledgeMap.Title, "summary": b.KnowledgeMap.Summary, "version": row.GenerationVersion, "status": "COMPLETED", "topics": topics, "relations": relations, "updatedAt": row.CreatedAt}
		return nil
	})
	return out, e
}
