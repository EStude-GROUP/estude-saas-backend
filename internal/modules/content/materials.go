package content

import (
	"context"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func fileKind(mime string) string {
	if mime == "application/pdf" {
		return "PDF"
	}
	for p, k := range map[string]string{"image/": "IMAGE", "video/": "VIDEO", "audio/": "AUDIO"} {
		if strings.HasPrefix(mime, p) {
			return k
		}
	}
	return "DOCUMENT"
}
func material(tx *gorm.DB, p identity.Principal, id uuid.UUID, ready bool) (Material, error) {
	var m Material
	q := tx.Where("id=? AND deleted_at IS NULL", id)
	if ready {
		q = q.Where("status='READY'")
	}
	if e := q.Take(&m).Error; e != nil {
		return m, e
	}
	if p.User.Role == "ADMIN" {
		return m, nil
	}
	if p.User.Role != "TEACHER" {
		return m, identity.ErrForbidden
	}
	var topics []Topic
	if e := tx.Raw("SELECT DISTINCT t.* FROM class_topics t JOIN lessons l ON l.topic_id=t.id JOIN lesson_resources r ON r.lesson_id=l.id WHERE r.material_id=? AND t.deleted_at IS NULL", id).Scan(&topics).Error; e != nil {
		return m, e
	}
	if len(topics) == 0 && m.TeacherID == p.User.ID {
		return m, nil
	}
	for _, top := range topics {
		contexts, e := topicContextsTx(tx, p, top, false)
		if e != nil {
			return m, e
		}
		if len(contexts) > 0 {
			return m, nil
		}
	}
	return m, gorm.ErrRecordNotFound
}

type UploadInput struct {
	FileName    string `json:"fileName"`
	ContentType string `json:"contentType"`
	FileSize    int64  `json:"fileSize"`
	Sha256      string `json:"sha256"`
}
type Upload struct {
	Material  Material  `json:"material"`
	Resource  *Resource `json:"resource,omitempty"`
	UploadURL string    `json:"uploadUrl"`
	Method    string    `json:"method"`
	ExpiresIn int       `json:"expiresIn"`
}

func defaultLesson(tx *gorm.DB, p identity.Principal, top Topic) (Lesson, error) {
	id := uuid.NewSHA1(top.ID, []byte("estude:default-lesson:v1"))
	var l Lesson
	e := tx.Where("id=?", id).Take(&l).Error
	if e == nil {
		if l.DeletedAt != nil || l.Status == "ARCHIVED" {
			return l, conflict("Bài mặc định đã lưu trữ; chọn bài học khác")
		}
		return l, nil
	}
	if e != gorm.ErrRecordNotFound {
		return l, e
	}
	l = Lesson{Record: record(), State: state(), TopicID: top.ID, Title: "Nội dung", CreatedBy: p.User.ID, RequiredForCompletion: true, RequirementRevision: 1}
	l.ID = id
	e = tx.Create(&l).Error
	if e == nil {
		e = move(tx, "lesson", top.ID, uuid.Nil, l.ID, nil)
	}
	return l, e
}
func (s *Service) Upload(ctx context.Context, t tenancy.Tenant, p identity.Principal, kind string, id uuid.UUID, in UploadInput) (Upload, error) {
	var out Upload
	if s.Storage == nil {
		return out, &Error{503, "Chưa cấu hình lưu trữ tài liệu"}
	}
	si := storage.UploadInput{OriginalName: in.FileName, MimeType: in.ContentType, Size: in.FileSize, Sha256: in.Sha256}
	if e := storage.ValidateContent(si); e != nil {
		return out, e
	}
	e := s.within(ctx, t, p, true, "materials.create", func(tx *gorm.DB, a identity.Principal) error {
		if a.User.Role != "ADMIN" && a.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		var l Lesson
		var top Topic
		var e error
		if kind == "topic" {
			top, e = topic(tx, a, id, false)
			if e != nil {
				return e
			}
			if top.Status == "ARCHIVED" {
				return conflict("Khôi phục chủ đề trước khi tải file")
			}
			l, e = defaultLesson(tx, a, top)
		} else if kind == "lesson" {
			l, top, e = lesson(tx, a, id, false)
		}
		if e != nil {
			return e
		}
		if kind != "library" && (top.Status == "ARCHIVED" || l.Status == "ARCHIVED") {
			return conflict("Khôi phục nội dung trước khi tải file")
		}
		u, e := s.Storage.BeginContentTx(ctx, tx, t, a.User.ID, si)
		if e != nil {
			return e
		}
		m := Material{Record: record(), TeacherID: a.User.ID, ObjectID: u.Object.ID, OriginalName: in.FileName, MimeType: in.ContentType, Size: in.FileSize, Status: "PENDING"}
		if e = tx.Create(&m).Error; e != nil {
			return e
		}
		out = Upload{Material: m, UploadURL: u.URL, Method: "PUT", ExpiresIn: 600}
		if kind != "library" {
			r := Resource{Record: record(), State: state(), LessonID: l.ID, MaterialID: &m.ID, Title: m.OriginalName, Type: fileKind(m.MimeType), CreatedBy: a.User.ID, RequiredForCompletion: true}
			if e = tx.Create(&r).Error; e != nil {
				return e
			}
			if e = move(tx, "resource", l.ID, uuid.Nil, r.ID, nil); e != nil {
				return e
			}
			out.Resource = &r
		}
		return audit(tx, a, m.ID, "material.upload")
	})
	return out, e
}
func (s *Service) Confirm(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (Material, error) {
	var m Material
	if s.Storage == nil {
		return m, &Error{503, "Chưa cấu hình lưu trữ tài liệu"}
	}
	guard := func(tx *gorm.DB) error {
		a, e := identity.AuthorizeTx(tx, p, "materials.create")
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = GateTx(tx, false); e != nil {
			return e
		}
		m, e = material(tx, a, id, false)
		return e
	}
	if e := s.Store.Within(ctx, t, guard); e != nil {
		return m, e
	}
	_, e := s.Storage.ConfirmContent(ctx, t, m.ObjectID, guard)
	if e != nil {
		return m, e
	}
	e = s.within(ctx, t, p, true, "materials.create", func(tx *gorm.DB, a identity.Principal) error {
		var e error
		m, e = material(tx, a, id, false)
		if e != nil {
			return e
		}
		if m.Status == "READY" {
			return nil
		}
		m.Status = "READY"
		m.UpdatedAt = time.Now().UTC()
		if e = tx.Save(&m).Error; e != nil {
			return e
		}
		return audit(tx, a, id, "material.confirm")
	})
	return m, e
}

type Access struct {
	URL       string `json:"url"`
	Kind      string `json:"kind"`
	ExpiresIn int    `json:"expiresIn"`
}

func (s *Service) Access(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, placement, student, preview bool) (Access, error) {
	var out Access
	perm := "materials.download"
	if preview {
		perm = "materials.read"
	}
	if student {
		perm = "learning.download"
		if preview {
			perm = "learning.read"
		}
	}
	e := s.within(ctx, t, p, student, perm, func(tx *gorm.DB, a identity.Principal) error {
		var m Material
		var rid uuid.UUID
		var e error
		if placement {
			r, _, _, e := resource(tx, a, id, student)
			if e != nil {
				return e
			}
			rid = r.ID
			if r.Type == "LINK" {
				out = Access{*r.LinkURL, "LINK", 0}
			} else {
				if e = readyResource(tx, r); e != nil {
					return e
				}
				if e = tx.Where("id=? AND deleted_at IS NULL AND status='READY'", *r.MaterialID).Take(&m).Error; e != nil {
					return e
				}
			}
		} else if student {
			var rs []Resource
			if e = tx.Where("material_id=? AND deleted_at IS NULL", id).Find(&rs).Error; e != nil {
				return e
			}
			allowed := false
			for _, r := range rs {
				if _, _, _, e = resource(tx, a, r.ID, true); e == nil {
					allowed = true
					rid = r.ID
					break
				}
				if e != gorm.ErrRecordNotFound {
					return e
				}
			}
			if !allowed {
				return gorm.ErrRecordNotFound
			}
			if e = tx.Where("id=? AND deleted_at IS NULL AND status='READY'", id).Take(&m).Error; e != nil {
				return e
			}
		} else {
			m, e = material(tx, a, id, true)
			if e != nil {
				return e
			}
		}
		if out.Kind == "" {
			if s.Storage == nil {
				return &Error{503, "Chưa cấu hình lưu trữ tài liệu"}
			}
			u, e := s.Storage.AccessContentTx(ctx, tx, t, m.ObjectID, preview)
			if e != nil {
				return e
			}
			out = Access{u, "FILE", 60}
		}
		if student && rid != uuid.Nil {
			if e := tx.Exec(`INSERT INTO content_resource_access_history(id,student_id,resource_id,resource_revision,lesson_requirement_revision,snapshot) SELECT ?,?,r.id,r.revision,l.requirement_revision,jsonb_build_object('resource',to_jsonb(r),'lessonId',l.id,'lessonRequirementRevision',l.requirement_revision) FROM lesson_resources r JOIN lessons l ON l.id=r.lesson_id WHERE r.id=?`, uuid.New(), a.User.ID, rid).Error; e != nil {
				return e
			}
			if e = tx.Exec("INSERT INTO content_resource_accesses(student_id,resource_id) VALUES(?,?) ON CONFLICT(student_id,resource_id) DO UPDATE SET last_access_at=now(),access_count=content_resource_accesses.access_count+1", a.User.ID, rid).Error; e != nil {
				return e
			}
			if s.ReconcileProgress != nil {
				var l Resource
				if e = tx.Where("id=?", rid).Take(&l).Error; e != nil {
					return e
				}
				return s.ReconcileProgress(tx, a.User.ID, l.LessonID)
			}
			return nil
		}
		return nil
	})
	return out, e
}

type LibraryMaterial struct {
	Material
	Keyword     string              `json:"keyword"`
	Assignments []LibraryAssignment `json:"assignments"`
}
type LibraryAssignment struct {
	CourseOfferingID *uuid.UUID       `json:"courseOfferingId,omitempty"`
	Term             *academic.Term   `json:"term,omitempty"`
	ID               uuid.UUID        `json:"id"`
	ClassID          uuid.UUID        `json:"classId"`
	SubjectID        uuid.UUID        `json:"subjectId"`
	Name             string           `json:"name"`
	Description      string           `json:"description"`
	SchoolClass      academic.Class   `json:"schoolClass"`
	Subject          academic.Subject `json:"subject"`
}

func (s *Service) Library(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]LibraryMaterial, error) {
	out := []LibraryMaterial{}
	e := s.within(ctx, t, p, false, "materials.read", func(tx *gorm.DB, a identity.Principal) error {
		if a.User.Role != "ADMIN" && a.User.Role != "TEACHER" {
			return identity.ErrForbidden
		}
		rows := []Material{}
		if e := tx.Where("status='READY' AND deleted_at IS NULL").Order("created_at DESC,id").Find(&rows).Error; e != nil {
			return e
		}
		for _, m := range rows {
			v := LibraryMaterial{Material: m, Keyword: m.OriginalName + " " + m.MimeType, Assignments: []LibraryAssignment{}}
			var ts []Topic
			if e := tx.Raw("SELECT DISTINCT t.* FROM class_topics t JOIN lessons l ON l.topic_id=t.id JOIN lesson_resources r ON r.lesson_id=l.id WHERE r.material_id=? AND r.deleted_at IS NULL AND l.deleted_at IS NULL AND t.deleted_at IS NULL", m.ID).Scan(&ts).Error; e != nil {
				return e
			}
			for _, top := range ts {
				contexts, e := topicContextsTx(tx, a, top, false)
				if e != nil {
					return e
				}
				for _, c := range contexts {
					v.Assignments = append(v.Assignments, LibraryAssignment{CourseOfferingID: c.CourseOfferingID, Term: c.Term, ID: top.ID, ClassID: top.ClassID, SubjectID: top.SubjectID, Name: top.Name, Description: top.Description, SchoolClass: c.SchoolClass, Subject: c.Subject})
					v.Keyword += " " + top.Name + " " + top.Description + " " + c.Subject.Name + " " + c.Subject.VietnameseName + " " + c.SchoolClass.Name
				}
			}
			if m.TeacherID == a.User.ID || len(v.Assignments) > 0 {
				out = append(out, v)
			}
		}
		return nil
	})
	return out, e
}
func (s *Service) DeleteMaterial(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (Material, error) {
	var m Material
	e := s.within(ctx, t, p, true, "materials.delete", func(tx *gorm.DB, a identity.Principal) error {
		var e error
		m, e = material(tx, a, id, false)
		if e != nil {
			return e
		}
		if m.TeacherID != a.User.ID && a.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		var n int64
		if e = tx.Model(&Resource{}).Where("material_id=?", id).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return conflict("File có lịch sử sử dụng; hãy lưu trữ tài nguyên trong từng bài học")
		}
		now := time.Now().UTC()
		m.DeletedAt = &now
		if e = tx.Save(&m).Error; e != nil {
			return e
		}
		return audit(tx, a, id, "material.delete")
	})
	return m, e
}
func (s *Service) Remove(ctx context.Context, t tenancy.Tenant, p identity.Principal, topicID, materialID uuid.UUID) (any, error) {
	e := s.within(ctx, t, p, true, "materials.assign", func(tx *gorm.DB, a identity.Principal) error {
		if _, e := topic(tx, a, topicID, false); e != nil {
			return e
		}
		if e := tx.Model(&Lesson{}).Where("topic_id=? AND id IN (SELECT lesson_id FROM lesson_resources WHERE material_id=?)", topicID, materialID).Updates(map[string]any{"requirement_revision": gorm.Expr("requirement_revision+1"), "revision": gorm.Expr("revision+1")}).Error; e != nil {
			return e
		}
		q := tx.Model(&Resource{}).Where("material_id=? AND lesson_id IN (SELECT id FROM lessons WHERE topic_id=?)", materialID, topicID)
		if e := q.Updates(map[string]any{"status": "ARCHIVED", "updated_at": time.Now(), "revision": gorm.Expr("revision+1")}).Error; e != nil {
			return e
		}
		return audit(tx, a, topicID, "material.detach")
	})
	return map[string]any{"topicId": topicID, "materialId": materialID}, e
}
