package content

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Listings resolve the topic's actual sources, including migrated topics shared
// across terms. Never infer a workspace from class/subject or the previous row.
func topicContextsTx(tx *gorm.DB, p identity.Principal, top Topic, student bool) ([]academic.AssignmentView, error) {
	out := []academic.AssignmentView{}
	if err := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; err != nil {
		return out, err
	}
	ids := []uuid.UUID{}
	if top.CourseOfferingID != nil {
		ids = append(ids, *top.CourseOfferingID)
	} else if err := tx.Table("course_topic_scopes").Where("topic_id=?", top.ID).Order("course_offering_id").Pluck("course_offering_id", &ids).Error; err != nil {
		return out, err
	}
	if len(ids) == 0 {
		v, err := academic.ContentContextTx(tx, p, top.ClassID, top.SubjectID, student)
		if err == gorm.ErrRecordNotFound {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		return append(out, v), nil
	}
	requested := tenancy.CourseID(tx.Statement.Context)
	for _, id := range ids {
		if requested != uuid.Nil && requested != id {
			continue
		}
		if err := academic.CourseSourceTx(tx, p, &id, "READ"); err == gorm.ErrRecordNotFound {
			continue
		} else if err != nil {
			return out, err
		}
		v, err := academic.ContentContextTx(tx, p, top.ClassID, top.SubjectID, student)
		if err == gorm.ErrRecordNotFound {
			continue
		}
		if err != nil {
			return out, err
		}
		out = append(out, v)
	}
	return out, nil
}

func topicMatchesCourseTx(tx *gorm.DB, top Topic, course *uuid.UUID) error {
	if top.CourseOfferingID != nil {
		if course == nil || *course != *top.CourseOfferingID {
			return invalid("Chủ đề không thuộc môn học theo lớp đã chọn")
		}
		return nil
	}
	if course == nil {
		return nil
	}
	var n int64
	if err := tx.Table("course_topic_scopes").Where("topic_id=? AND course_offering_id=?", top.ID, *course).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return invalid("Chủ đề không thuộc môn học theo lớp đã chọn")
	}
	return nil
}
