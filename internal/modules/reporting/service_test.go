package reporting

import "testing"

func TestPublishedAveragePreservesNullZeroAndPurpose(t *testing.T) {
	rows := []map[string]any{{"assessmentPurpose": "REGULAR", "evaluationStatus": "GRADED", "publicationStatus": "PUBLISHED", "normalizedScore": 0.0}, {"assessmentPurpose": "REGULAR", "evaluationStatus": "GRADED", "publicationStatus": "UNPUBLISHED", "normalizedScore": 10.0}, {"assessmentPurpose": "PRACTICE", "evaluationStatus": "GRADED", "publicationStatus": "PUBLISHED", "normalizedScore": 10.0}, {"assessmentPurpose": "REGULAR", "evaluationStatus": "NOT_GRADED", "publicationStatus": "PUBLISHED", "normalizedScore": nil}}
	v, n := average(rows)
	if v != 0.0 || n != 1 {
		t.Fatal(v, n)
	}
	v, n = average(rows[1:])
	if v != nil || n != 0 {
		t.Fatal(v, n)
	}
	rows = append(rows, map[string]any{"assessmentPurpose": "REGULAR", "evaluationStatus": "GRADED", "publicationStatus": "PUBLISHED", "normalizedScore": 7.53})
	v, n = average(rows)
	if v != 38. || n != 2 {
		t.Fatal(v, n)
	}
}
