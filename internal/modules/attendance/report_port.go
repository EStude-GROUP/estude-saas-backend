package attendance

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ReportSummaryTx counts finalized marks only, grouped by term and subject.
// Reopened sessions remain UNDER_REVIEW and cannot count as absent or present.
func ReportSummaryTx(tx *gorm.DB, student uuid.UUID, h academic.StudentHistory) ([]map[string]any, error) {
	rows := []struct {
		ClassID, SubjectID, TermID uuid.UUID
		Status                     string
		Count                      int64
	}{}
	e := tx.Table("attendance_records r").Select("s.class_id,s.subject_id,s.term_id,r.status,count(*) AS count").Joins("JOIN attendance_sessions s ON s.id=r.session_id").Where("r.student_id=? AND s.status='FINALIZED'", student).Group("s.class_id,s.subject_id,s.term_id,r.status").Order("s.class_id,s.subject_id,s.term_id,r.status").Scan(&rows).Error
	if e != nil {
		return nil, e
	}
	out := []map[string]any{}
	for _, v := range rows {
		if h.Allows(v.ClassID, v.SubjectID) {
			out = append(out, map[string]any{"classId": v.ClassID, "subjectId": v.SubjectID, "termId": v.TermID, "status": v.Status, "count": v.Count})
		}
	}
	return out, nil
}
