package progress

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ReportTx evaluates the same current published requirements without writing a
// completion and strips activities, resource IDs and assessment content.
func (s *Service) ReportTx(tx *gorm.DB, p identity.Principal, student uuid.UUID) ([]map[string]any, error) {
	h, e := academic.StudentGradeHistoryTx(tx, p, student)
	if e != nil {
		return nil, e
	}
	out := []map[string]any{}
	seen := map[string]bool{}
	for _, en := range h.Enrollments {
		if !en.IsActive || en.LeftAt != nil {
			continue
		}
		for _, a := range h.Assignments {
			if a.ClassID != en.ClassID || !a.IsActive || a.EffectiveTo != nil || !h.Allows(a.ClassID, a.SubjectID) {
				continue
			}
			k := a.ClassID.String() + a.SubjectID.String()
			if seen[k] {
				continue
			}
			seen[k] = true
			v, e := s.evaluate(tx, student, a.ClassID, a.SubjectID, false)
			if e != nil {
				return nil, e
			}
			delete(v, "topics")
			out = append(out, v)
		}
	}
	return out, nil
}
