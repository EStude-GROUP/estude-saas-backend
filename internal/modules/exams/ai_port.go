package exams

import (
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AISnapshotTx exposes only aggregate evidence (no learner identifiers/names or
// private answer keys) through the same report selection and authorization rules.
// Caller holds identity, academic and content gates in that order.
func (s *Service) AISnapshotTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (map[string]any, string, error) {
	if !p.Can("exams.submissions") {
		return nil, "", identity.ErrForbidden
	}
	report, e := s.reportTx(tx, p, id)
	if e != nil {
		return nil, "", e
	}
	exam, e := load(tx, id)
	if e != nil {
		return nil, "", e
	}
	summary := report["summary"].(map[string]any)
	out := map[string]any{"examId": exam.ID, "classId": exam.ClassID, "title": exam.Title, "className": exam.ClassName, "subjectName": exam.SubjectName, "totalPoints": exam.TotalPoints, "analysisScope": "ASSESSMENT_ONLY", "policy": report["policy"]}
	for _, k := range []string{"enrolledStudentCount", "submittedStudentCount", "finalizedStudentCount", "averagePercentage", "averageDurationSeconds", "ungradedSubmittedAttemptCount", "totalAttemptCount"} {
		out[k] = summary[k]
	}
	questions := []any{}
	for _, q := range report["questionPerformance"].([]map[string]any) {
		row := map[string]any{}
		for _, k := range []string{"order", "content", "topicName", "opportunityCount", "answeredCount", "correctCount", "incorrectCount", "unansweredCount", "accuracy", "itemAnalysis"} {
			row[k] = q[k]
		}
		questions = append(questions, row)
	}
	out["questions"] = questions
	encoded, _ := json.Marshal(out)
	return out, ai.Digest(encoded), nil
}
