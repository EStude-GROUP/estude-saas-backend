package content

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// Owning modules supply observations without exporting answers or draft grades.
type ActivityEvidence struct {
	ID          uuid.UUID  `json:"id"`
	Type        string     `json:"type"`
	Title       string     `json:"title"`
	Required    bool       `json:"required"`
	Rule        string     `json:"rule"`
	Status      string     `json:"status"`
	CompletedAt *time.Time `json:"completedAt"`
	Late        bool       `json:"late,omitempty"`
}
type ProgressLesson struct {
	Lesson    Lesson
	Resources []ActivityEvidence
}
type ProgressTopic struct {
	Topic   Topic
	Lessons []ProgressLesson
}

func ProgressContentTx(tx *gorm.DB, class, subject, student uuid.UUID, now time.Time) ([]ProgressTopic, error) {
	topics := []Topic{}
	out := []ProgressTopic{}
	q := tx.Where("class_id=? AND subject_id=? AND deleted_at IS NULL", class, subject)
	q = q.Where("(course_offering_id IS NULL OR EXISTS(SELECT 1 FROM course_enrollments en WHERE en.course_offering_id=class_topics.course_offering_id AND en.student_id=? AND en.status='ACTIVE'))", student)
	if id := academic.WorkCourseID(tx); id != uuid.Nil {
		q = q.Where("(course_offering_id=? OR EXISTS(SELECT 1 FROM course_topic_scopes s WHERE s.topic_id=class_topics.id AND s.course_offering_id=?))", id, id)
	}
	if e := q.Order("sort_order,id").Find(&topics).Error; e != nil {
		return out, e
	}
	for _, t := range topics {
		if !Visible(t.State, now) {
			continue
		}
		pt := ProgressTopic{Topic: t, Lessons: []ProgressLesson{}}
		var lessons []Lesson
		if e := tx.Where("topic_id=? AND deleted_at IS NULL", t.ID).Order("sort_order,id").Find(&lessons).Error; e != nil {
			return out, e
		}
		for _, l := range lessons {
			if !Visible(l.State, now) {
				continue
			}
			pl := ProgressLesson{Lesson: l, Resources: []ActivityEvidence{}}
			var resources []Resource
			if e := tx.Where("lesson_id=? AND deleted_at IS NULL", l.ID).Order("sort_order,id").Find(&resources).Error; e != nil {
				return out, e
			}
			for _, r := range resources {
				if !Visible(r.State, now) {
					continue
				}
				if r.MaterialID != nil {
					var count int64
					if e := tx.Model(&Material{}).Where("id=? AND status='READY' AND deleted_at IS NULL", *r.MaterialID).Count(&count).Error; e != nil {
						return out, e
					}
					if count == 0 {
						continue
					}
				}
				a := ActivityEvidence{ID: r.ID, Type: "RESOURCE", Title: r.Title, Required: r.RequiredForCompletion, Rule: "VIEWED", Status: "NOT_STARTED"}
				var access struct{ FirstAccessAt time.Time }
				e := tx.Table("content_resource_accesses").Where("student_id=? AND resource_id=?", student, r.ID).Take(&access).Error
				if e != nil && e != gorm.ErrRecordNotFound {
					return out, e
				}
				if e == nil {
					a.Status = "COMPLETED"
					a.CompletedAt = &access.FirstAccessAt
				}
				pl.Resources = append(pl.Resources, a)
			}
			pt.Lessons = append(pt.Lessons, pl)
		}
		out = append(out, pt)
	}
	return out, nil
}
func ProgressLessonContextTx(tx *gorm.DB, id uuid.UUID) (Lesson, Topic, error) {
	var l Lesson
	var t Topic
	if e := tx.Where("id=?", id).Take(&l).Error; e != nil {
		return l, t, e
	}
	e := tx.Where("id=?", l.TopicID).Take(&t).Error
	return l, t, e
}
func ProgressStudentContextTx(tx *gorm.DB, p identity.Principal, class, subject uuid.UUID) error {
	_, e := academic.ContentContextTx(tx, p, class, subject, true)
	return e
}
