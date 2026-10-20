package content

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

func project(tx *gorm.DB, v Topic, student bool) (TopicView, error) {
	out := TopicView{Topic: v, CreatedBy: v.TeacherID, Lessons: []LessonView{}, Materials: []Material{}}
	var e error
	out.Subject, e = academic.ContentSubjectTx(tx, v.SubjectID)
	if e != nil {
		return out, e
	}
	rows := []Lesson{}
	if e = tx.Where("topic_id=? AND deleted_at IS NULL", v.ID).Order("sort_order,id").Find(&rows).Error; e != nil {
		return out, e
	}
	seen := map[uuid.UUID]bool{}
	now := time.Now()
	for _, l := range rows {
		if student && !Visible(l.State, now) {
			continue
		}
		lv := LessonView{Lesson: l, Resources: []ResourceView{}}
		rs := []Resource{}
		if e = tx.Where("lesson_id=? AND deleted_at IS NULL", l.ID).Order("sort_order,id").Find(&rs).Error; e != nil {
			return out, e
		}
		for _, r := range rs {
			if student && !Visible(r.State, now) {
				continue
			}
			rv := ResourceView{Resource: r}
			if r.MaterialID != nil {
				var m Material
				if e = tx.Where("id=? AND deleted_at IS NULL", *r.MaterialID).Take(&m).Error; e != nil {
					if e == gorm.ErrRecordNotFound {
						continue
					}
					return out, e
				}
				if student && m.Status != "READY" {
					continue
				}
				rv.Material = &m
				if !seen[m.ID] {
					seen[m.ID] = true
					out.Materials = append(out.Materials, m)
				}
			}
			lv.Resources = append(lv.Resources, rv)
		}
		out.Lessons = append(out.Lessons, lv)
	}
	return out, nil
}
func (s *Service) Topics(ctx context.Context, t tenancy.Tenant, p identity.Principal, classID, subjectID uuid.UUID, student bool) ([]TopicView, error) {
	out := []TopicView{}
	perm := "teaching.read"
	if student {
		perm = "learning.read"
	}
	e := s.within(ctx, t, p, false, perm, func(tx *gorm.DB, a identity.Principal) error {
		if subjectID != uuid.Nil {
			if _, e := academic.ContentContextTx(tx, a, classID, subjectID, student); e != nil {
				return e
			}
		} else if a.User.Role != "ADMIN" {
			if e := academic.RequireCurrentTeacherTx(tx, a.User.ID, classID, uuid.Nil); e != nil {
				return e
			}
		}
		rows := []Topic{}
		q := tx.Where("class_id=? AND deleted_at IS NULL", classID)
		if id := academic.WorkCourseID(tx); id != uuid.Nil {
			q = q.Where("(course_offering_id=? OR EXISTS(SELECT 1 FROM course_topic_scopes s WHERE s.topic_id=class_topics.id AND s.course_offering_id=?))", id, id)
		}
		if subjectID != uuid.Nil {
			q = q.Where("subject_id=?", subjectID)
		}
		if e := q.Order("sort_order,id").Find(&rows).Error; e != nil {
			return e
		}
		for _, r := range rows {
			if e := academic.CourseSourceTx(tx, a, r.CourseOfferingID, "READ"); e == gorm.ErrRecordNotFound {
				continue
			} else if e != nil {
				return e
			}
			_, e := academic.ContentContextTx(tx, a, r.ClassID, r.SubjectID, student)
			if e == gorm.ErrRecordNotFound {
				continue
			}
			if e != nil {
				return e
			}
			if student && !Visible(r.State, time.Now()) {
				continue
			}
			v, e := project(tx, r, student)
			if e != nil {
				return e
			}
			out = append(out, v)
		}
		return nil
	})
	return out, e
}
func (s *Service) View(ctx context.Context, t tenancy.Tenant, p identity.Principal, kind string, id uuid.UUID, student bool) (any, error) {
	var out any
	perm := "teaching.read"
	if student {
		perm = "learning.read"
	}
	e := s.within(ctx, t, p, false, perm, func(tx *gorm.DB, a identity.Principal) error {
		var top Topic
		var l Lesson
		var e error
		if kind == "topic" {
			top, e = topic(tx, a, id, student)
		} else {
			l, top, e = lesson(tx, a, id, student)
		}
		if e != nil {
			return e
		}
		v, e := project(tx, top, student)
		if e != nil {
			return e
		}
		if kind == "topic" {
			out = v
		} else {
			for _, lv := range v.Lessons {
				if lv.ID == l.ID {
					out = lv
				}
			}
		}
		return nil
	})
	return out, e
}
func (s *Service) Courses(ctx context.Context, t tenancy.Tenant, p identity.Principal, class, subject uuid.UUID) (any, error) {
	var out any
	e := s.within(ctx, t, p, false, "learning.read", func(tx *gorm.DB, a identity.Principal) error {
		if class == uuid.Nil {
			v, e := academic.ContentCoursesTx(tx, a, true)
			out = v
			return e
		}
		v, e := academic.ContentContextTx(tx, a, class, subject, true)
		if e != nil {
			return e
		}
		y, terms, n, e := academic.ContentCalendarTx(tx, class)
		if e != nil {
			return e
		}
		topics := []TopicView{}
		rows := []Topic{}
		q := tx.Where("class_id=? AND subject_id=? AND deleted_at IS NULL", class, subject)
		if id := academic.WorkCourseID(tx); id != uuid.Nil {
			q = q.Where("(course_offering_id=? OR EXISTS(SELECT 1 FROM course_topic_scopes s WHERE s.topic_id=class_topics.id AND s.course_offering_id=?))", id, id)
		}
		if e = q.Order("sort_order,id").Find(&rows).Error; e != nil {
			return e
		}
		for _, r := range rows {
			if !Visible(r.State, time.Now()) {
				continue
			}
			pv, e := project(tx, r, true)
			if e != nil {
				return e
			}
			topics = append(topics, pv)
		}
		enrollment, e := academic.ContentEnrollmentTx(tx, a.User.ID, class)
		if e != nil {
			return e
		}
		out = struct {
			academic.AssignmentView
			Enrollment   academic.Enrollment `json:"enrollment"`
			AcademicYear academic.Year       `json:"academicYear"`
			Terms        []academic.Term     `json:"terms"`
			StudentCount int64               `json:"studentCount"`
			Topics       []TopicView         `json:"topics"`
		}{v, enrollment, y, terms, n, topics}
		return nil
	})
	return out, e
}
func (s *Service) Catalog(ctx context.Context, t tenancy.Tenant, p identity.Principal, subject uuid.UUID, in *Input) ([]CatalogTopic, error) {
	out := []CatalogTopic{}
	perm := "subjects.read reference.read"
	if in != nil {
		perm = "subjects.create"
	}
	e := s.within(ctx, t, p, in != nil, perm, func(tx *gorm.DB, a identity.Principal) error {
		if in != nil {
			if _, e := academic.ContentSubjectTx(tx, in.SubjectID); e != nil {
				return e
			}
			if in.Name == nil || !validText(*in.Name, 2, 120) {
				return invalid("Tên chủ đề không hợp lệ")
			}
			v := CatalogTopic{Record: record(), SubjectID: in.SubjectID, Name: *in.Name, IsActive: true}
			if in.Description != nil {
				if len([]rune(*in.Description)) > 1000 {
					return invalid("Mô tả quá dài")
				}
				v.Description = *in.Description
			}
			if e := tx.Create(&v).Error; e != nil {
				return e
			}
			if e := audit(tx, a, v.ID, "catalog.create"); e != nil {
				return e
			}
			out = append(out, v)
			return nil
		}
		q := tx.Where("is_active=true")
		if subject != uuid.Nil {
			q = q.Where("subject_id=?", subject)
		}
		return q.Order("name,id").Find(&out).Error
	})
	return out, e
}
