package content

import (
	"sort"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// LearningMaterialsTx only exposes READY course PDFs actually published in this
// class/subject. A private teacher library entry is never student course content.
func LearningMaterialsTx(tx *gorm.DB, p identity.Principal, class, subject, teacher uuid.UUID) ([]Material, error) {
	materials, _, err := LearningMaterialTopicsTx(tx, p, class, subject, teacher)
	return materials, err
}

// LearningMaterialTopicsTx adds the published lesson-topic names for the same
// eligible PDFs. It never includes private, draft or another workspace's files.
func LearningMaterialTopicsTx(tx *gorm.DB, p identity.Principal, class, subject, teacher uuid.UUID) ([]Material, map[uuid.UUID][]string, error) {
	if _, e := academic.ContentContextTx(tx, p, class, subject, p.User.Role == "STUDENT"); e != nil {
		return nil, nil, e
	}
	topics := []Topic{}
	q := tx.Where("class_id=? AND subject_id=? AND teacher_id=? AND deleted_at IS NULL", class, subject, teacher)
	if course := academic.WorkCourseID(tx); course != uuid.Nil {
		q = q.Where("course_offering_id=? OR (course_offering_id IS NULL AND EXISTS(SELECT 1 FROM course_topic_scopes s WHERE s.topic_id=class_topics.id AND s.course_offering_id=?))", course, course)
	} else {
		q = q.Where("course_offering_id IS NULL")
	}
	if e := q.Order("id").Find(&topics).Error; e != nil {
		return nil, nil, e
	}
	ids := map[uuid.UUID]bool{}
	names := map[uuid.UUID]map[string]bool{}
	now := time.Now().UTC()
	for _, top := range topics {
		if !Visible(top.State, now) {
			continue
		}
		lessons := []Lesson{}
		if e := tx.Where("topic_id=? AND deleted_at IS NULL", top.ID).Find(&lessons).Error; e != nil {
			return nil, nil, e
		}
		for _, l := range lessons {
			if !Visible(l.State, now) {
				continue
			}
			rs := []Resource{}
			if e := tx.Where("lesson_id=? AND material_id IS NOT NULL AND deleted_at IS NULL", l.ID).Find(&rs).Error; e != nil {
				return nil, nil, e
			}
			for _, r := range rs {
				if Visible(r.State, now) {
					ids[*r.MaterialID] = true
					if names[*r.MaterialID] == nil {
						names[*r.MaterialID] = map[string]bool{}
					}
					names[*r.MaterialID][top.Name] = true
				}
			}
		}
	}
	keys := []uuid.UUID{}
	for id := range ids {
		keys = append(keys, id)
	}
	out := []Material{}
	topicNames := map[uuid.UUID][]string{}
	if len(keys) == 0 {
		return out, topicNames, nil
	}
	e := tx.Where("id IN ? AND teacher_id=? AND status='READY' AND mime_type='application/pdf' AND size<=? AND deleted_at IS NULL", keys, teacher, 10<<20).Order("id").Find(&out).Error
	for _, m := range out {
		for name := range names[m.ID] {
			topicNames[m.ID] = append(topicNames[m.ID], name)
		}
		sort.Strings(topicNames[m.ID])
	}
	return out, topicNames, e
}
