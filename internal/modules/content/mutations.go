package content

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net/url"
	"strings"
	"time"
)

type Input struct {
	CourseOfferingID      *uuid.UUID      `json:"courseOfferingId,omitempty"`
	SubjectID             uuid.UUID       `json:"subjectId"`
	Name                  *string         `json:"name"`
	Title                 *string         `json:"title"`
	Description           *string         `json:"description"`
	Content               *string         `json:"content"`
	SortOrder             *int            `json:"sortOrder"`
	RequiredForCompletion *bool           `json:"requiredForCompletion"`
	AvailableFrom         json.RawMessage `json:"availableFrom"`
	AvailableUntil        json.RawMessage `json:"availableUntil"`
	Status                string          `json:"status"`
	Type                  string          `json:"type"`
	MaterialID            *uuid.UUID      `json:"materialId"`
	LinkURL               *string         `json:"linkUrl"`
	IDs                   []uuid.UUID     `json:"ids"`
}

func window(s *State, in Input) error {
	for _, v := range []struct {
		raw json.RawMessage
		dst **time.Time
	}{{in.AvailableFrom, &s.AvailableFrom}, {in.AvailableUntil, &s.AvailableUntil}} {
		if len(v.raw) == 0 {
			continue
		}
		if string(v.raw) == "null" {
			*v.dst = nil
			continue
		}
		var n time.Time
		if json.Unmarshal(v.raw, &n) != nil {
			return invalid("Thời gian nội dung không hợp lệ")
		}
		n = n.UTC().Truncate(time.Microsecond)
		*v.dst = &n
	}
	if s.AvailableFrom != nil && s.AvailableUntil != nil && !s.AvailableFrom.Before(*s.AvailableUntil) {
		return invalid("Thời gian mở phải trước thời gian đóng")
	}
	return nil
}
func lifecycle(s *State, in Input) error {
	if in.Status != "DRAFT" && in.Status != "PUBLISHED" && in.Status != "ARCHIVED" {
		return invalid("Trạng thái nội dung không hợp lệ")
	}
	if e := window(s, in); e != nil {
		return e
	}
	s.Status = in.Status
	if s.Status == "PUBLISHED" && s.PublishedAt == nil {
		n := time.Now().UTC().Truncate(time.Microsecond)
		s.PublishedAt = &n
	}
	return nil
}
func deletable(s State) error {
	if s.Status != "DRAFT" || s.PublishedAt != nil {
		return conflict("Nội dung đã công bố phải được lưu trữ")
	}
	return nil
}
func table(kind string) string {
	switch kind {
	case "topic":
		return "class_topics"
	case "lesson":
		return "lessons"
	default:
		return "lesson_resources"
	}
}
func siblings(tx *gorm.DB, kind string, parent, subject uuid.UUID) *gorm.DB {
	q := tx.Table(table(kind)).Where("deleted_at IS NULL")
	switch kind {
	case "topic":
		if id := academic.WorkCourseID(tx); id != uuid.Nil {
			return q.Where("class_id=? AND subject_id=? AND (course_offering_id=? OR EXISTS(SELECT 1 FROM course_topic_scopes s WHERE s.topic_id=class_topics.id AND s.course_offering_id=?))", parent, subject, id, id)
		}
		return q.Where("class_id=? AND subject_id=?", parent, subject)
	case "lesson":
		return q.Where("topic_id=?", parent)
	default:
		return q.Where("lesson_id=?", parent)
	}
}
func arrange(tx *gorm.DB, kind string, parent, subject uuid.UUID, ids []uuid.UUID) error {
	var rows []uuid.UUID
	if e := siblings(tx, kind, parent, subject).Order("sort_order,id").Pluck("id", &rows).Error; e != nil {
		return e
	}
	if len(ids) > 1000 || len(ids) != len(rows) {
		return conflict("Danh sách đã thay đổi; hãy tải lại")
	}
	set := map[uuid.UUID]bool{}
	for _, id := range rows {
		set[id] = true
	}
	for i, id := range ids {
		if !set[id] {
			return conflict("Danh sách sắp xếp không hợp lệ")
		}
		delete(set, id)
		if e := tx.Table(table(kind)).Where("id=?", id).Updates(map[string]any{"sort_order": i, "updated_at": time.Now(), "revision": gorm.Expr("revision+1")}).Error; e != nil {
			return e
		}
	}
	return nil
}
func move(tx *gorm.DB, kind string, parent, subject, id uuid.UUID, position *int) error {
	var ids []uuid.UUID
	if e := siblings(tx, kind, parent, subject).Where("id<>?", id).Order("sort_order,id").Pluck("id", &ids).Error; e != nil {
		return e
	}
	n := len(ids)
	if position != nil {
		if *position < 0 {
			return invalid("Thứ tự phải không âm")
		}
		if *position < n {
			n = *position
		}
	}
	ids = append(ids, uuid.Nil)
	copy(ids[n+1:], ids[n:])
	ids[n] = id
	return arrange(tx, kind, parent, subject, ids)
}
func (s *Service) guard(tx *gorm.DB, ids []uuid.UUID, action string) error {
	for _, g := range s.ActivityGuards {
		if e := g(tx, ids, action); e != nil {
			return e
		}
	}
	return nil
}
func (s *Service) Mutate(ctx context.Context, t tenancy.Tenant, p identity.Principal, kind, action string, id uuid.UUID, in Input) (any, error) {
	var out any
	permission := "teaching.update"
	if action == "create" {
		permission = "teaching.create"
	}
	if action == "delete" {
		permission = "teaching.delete"
	}
	if kind == "resource" && action == "create" {
		permission = "materials.create"
	}
	if kind == "resource" && action == "delete" {
		permission = "materials.delete"
	}
	e := s.within(ctx, t, p, true, permission, func(tx *gorm.DB, actor identity.Principal) error {
		var st *State
		var rec *Record
		var model any
		var parent, subject uuid.UUID
		var top Topic
		var l Lesson
		var r Resource
		var e error
		if action == "create" {
			switch kind {
			case "topic":
				if e = teacher(tx, actor, id, in.SubjectID); e != nil {
					return e
				}
				bound, bindErr := academic.BindCourseTx(tx, actor, id, in.SubjectID, uuid.Nil, in.CourseOfferingID, "PLAN")
				if bindErr != nil {
					return bindErr
				}
				top = Topic{Record: record(), State: state(), ClassID: id, SubjectID: in.SubjectID, TeacherID: actor.User.ID, CourseOfferingID: bound}
			case "lesson":
				top, e = topic(tx, actor, id, false)
				if e != nil {
					return e
				}
				if top.Status == "ARCHIVED" {
					return conflict("Khôi phục chủ đề trước khi thêm bài học")
				}
				l = Lesson{Record: record(), State: state(), TopicID: id, CreatedBy: actor.User.ID, RequiredForCompletion: true, RequirementRevision: 1}
			case "resource":
				l, top, e = lesson(tx, actor, id, false)
				if e != nil {
					return e
				}
				if l.Status == "ARCHIVED" || top.Status == "ARCHIVED" {
					return conflict("Khôi phục nội dung trước khi thêm tài nguyên")
				}
				r = Resource{Record: record(), State: state(), LessonID: id, CreatedBy: actor.User.ID, RequiredForCompletion: true, Type: in.Type, MaterialID: in.MaterialID, LinkURL: in.LinkURL}
				if e = validateResource(tx, actor, r); e != nil {
					return e
				}
			}
		} else {
			switch kind {
			case "topic":
				top, e = topic(tx, actor, id, false)
			case "lesson":
				l, top, e = lesson(tx, actor, id, false)
			case "resource":
				r, l, top, e = resource(tx, actor, id, false)
			}
			if e != nil {
				return e
			}
		}
		if e = academic.CourseSourceTx(tx, actor, top.CourseOfferingID, "PLAN"); e != nil {
			return e
		}
		switch kind {
		case "topic":
			st = &top.State
			rec = &top.Record
			model = &top
			parent = top.ClassID
			subject = top.SubjectID
		case "lesson":
			st = &l.State
			rec = &l.Record
			model = &l
			parent = l.TopicID
		case "resource":
			st = &r.State
			rec = &r.Record
			model = &r
			parent = r.LessonID
		default:
			return invalid("Loại nội dung không hợp lệ")
		}
		if action == "delete" {
			if e = deletable(*st); e != nil {
				return e
			}
			ids := []uuid.UUID{}
			if kind == "topic" {
				if e = tx.Model(&Lesson{}).Where("topic_id=?", id).Pluck("id", &ids).Error; e != nil {
					return e
				}
			} else if kind == "lesson" {
				ids = []uuid.UUID{id}
			}
			if len(ids) > 0 {
				var n int64
				if kind == "topic" {
					if e = tx.Model(&Lesson{}).Where("id IN ? AND (published_at IS NOT NULL OR status<>'DRAFT')", ids).Count(&n).Error; e != nil {
						return e
					}
					if n > 0 {
						return conflict("Có bài học đã sử dụng; hãy lưu trữ")
					}
				}
				if e = tx.Model(&Resource{}).Where("lesson_id IN ? AND (published_at IS NOT NULL OR status<>'DRAFT')", ids).Count(&n).Error; e != nil {
					return e
				}
				if n > 0 {
					return conflict("Có tài nguyên đã sử dụng; hãy lưu trữ")
				}
				if e = s.guard(tx, ids, "DELETE"); e != nil {
					return e
				}
			}
			n := time.Now().UTC()
			st.DeletedAt = &n
		} else if action == "lifecycle" {
			if in.Status == "ARCHIVED" {
				ids := []uuid.UUID{l.ID}
				if kind == "topic" {
					ids = nil
					if e = tx.Model(&Lesson{}).Where("topic_id=?", top.ID).Pluck("id", &ids).Error; e != nil {
						return e
					}
				}
				if kind != "resource" {
					if e = s.guard(tx, ids, "ARCHIVE"); e != nil {
						return e
					}
				}
			}
			if kind == "resource" && in.Status == "PUBLISHED" {
				if e = readyResource(tx, r); e != nil {
					return e
				}
			}
			if e = lifecycle(st, in); e != nil {
				return e
			}
		} else {
			if e = window(st, in); e != nil {
				return e
			}
			if in.Description != nil {
				if len([]rune(*in.Description)) > 1000 {
					return invalid("Mô tả quá dài")
				}
				switch kind {
				case "topic":
					top.Description = strings.TrimSpace(*in.Description)
				case "lesson":
					l.Description = strings.TrimSpace(*in.Description)
				case "resource":
					r.Description = strings.TrimSpace(*in.Description)
				}
			}
			if kind == "topic" {
				if in.Name != nil {
					top.Name = strings.TrimSpace(*in.Name)
				}
				if !validText(top.Name, 2, 120) {
					return invalid("Tên chủ đề phải từ 2 đến 120 ký tự")
				}
			} else {
				title := &l.Title
				min, max := 2, 120
				if kind == "resource" {
					title = &r.Title
					min, max = 1, 255
				}
				if in.Title != nil {
					*title = strings.TrimSpace(*in.Title)
				}
				if !validText(*title, min, max) {
					return invalid("Tên nội dung không hợp lệ")
				}
			}
			if kind == "lesson" && in.Content != nil {
				if len([]rune(*in.Content)) > 100000 {
					return invalid("Nội dung bài học quá dài")
				}
				l.Content = *in.Content
			}
			if in.RequiredForCompletion != nil {
				if kind == "lesson" {
					l.RequiredForCompletion = *in.RequiredForCompletion
				} else {
					r.RequiredForCompletion = *in.RequiredForCompletion
				}
			}
			if kind == "resource" && action != "create" && in.SortOrder != nil {
				return invalid("Sử dụng chức năng sắp xếp tài nguyên")
			}
		}
		rec.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
		st.Revision++
		if kind == "lesson" {
			l.RequirementRevision++
		}
		if e = tx.Save(model).Error; e != nil {
			return e
		}
		if action == "create" || in.SortOrder != nil {
			if e = move(tx, kind, parent, subject, rec.ID, in.SortOrder); e != nil {
				return e
			}
			if e = tx.First(model, "id=?", rec.ID).Error; e != nil {
				return e
			}
		}
		if kind == "resource" {
			if e = tx.Model(&Lesson{}).Where("id=?", r.LessonID).Updates(map[string]any{"revision": gorm.Expr("revision+1"), "requirement_revision": gorm.Expr("requirement_revision+1")}).Error; e != nil {
				return e
			}
		}
		if e = audit(tx, actor, rec.ID, kind+"."+action); e != nil {
			return e
		}
		out = model
		return nil
	})
	return out, e
}
func validateResource(tx *gorm.DB, p identity.Principal, r Resource) error {
	if r.Type == "LINK" {
		if r.LinkURL == nil || r.MaterialID != nil || len(*r.LinkURL) > 2048 {
			return invalid("Liên kết cần URL HTTPS và không được gắn file")
		}
		u, e := url.Parse(*r.LinkURL)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return invalid("URL không hợp lệ")
		}
		return nil
	}
	if r.MaterialID == nil || r.LinkURL != nil {
		return invalid("Tài nguyên file cần materialId")
	}
	m, e := material(tx, p, *r.MaterialID, true)
	if e != nil {
		return e
	}
	typ := fileKind(m.MimeType)
	if r.Type != "FILE" && r.Type != typ {
		return invalid("Loại tài nguyên không phù hợp với file")
	}
	return nil
}
func readyResource(tx *gorm.DB, r Resource) error {
	if r.Type == "LINK" {
		return nil
	}
	if r.MaterialID == nil {
		return conflict("Tài liệu chưa sẵn sàng")
	}
	var n int64
	if e := tx.Model(&Material{}).Where("id=? AND status='READY' AND deleted_at IS NULL", *r.MaterialID).Count(&n).Error; e != nil {
		return e
	}
	if n != 1 {
		return conflict("Tài liệu chưa tải lên hoàn tất")
	}
	return nil
}
func (s *Service) Reorder(ctx context.Context, t tenancy.Tenant, p identity.Principal, kind string, parent, subject uuid.UUID, ids []uuid.UUID) (any, error) {
	e := s.within(ctx, t, p, true, "teaching.update", func(tx *gorm.DB, a identity.Principal) error {
		var e error
		switch kind {
		case "topic":
			e = teacher(tx, a, parent, subject)
		case "lesson":
			_, e = topic(tx, a, parent, false)
		case "resource":
			_, _, e = lesson(tx, a, parent, false)
		}
		if e != nil {
			return e
		}
		if len(ids) == 0 {
			return invalid("Danh sách không được rỗng")
		}
		if e = arrange(tx, kind, parent, subject, ids); e != nil {
			return e
		}
		return audit(tx, a, parent, kind+".reorder")
	})
	return map[string]any{"ids": ids}, e
}
