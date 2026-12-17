package exams

import (
	"github.com/google/uuid"
	"testing"
)

func TestPrintStructureValidation(t *testing.T) {
	base := PrintTemplateConfig{SchoolMode: "CURRENT", DateMode: "HIDDEN", TimeMode: "HIDDEN", FontSize: 13, SubjectName: "Toán học", Sections: []PrintTemplateSection{{Title: "Trắc nghiệm", Type: "SINGLE_CHOICE", Count: 10, Points: 10}}}
	if err := base.validate(); err != nil {
		t.Fatal(err)
	}
	for _, s := range []PrintTemplateSection{{Title: "", Type: "ESSAY", Count: 1, Points: 1}, {Title: "Bad", Type: "UNKNOWN", Count: 1, Points: 1}, {Title: "Bad", Type: "ESSAY", Count: 201, Points: 1}, {Title: "Bad", Type: "ESSAY", Count: 1, Points: 0}} {
		c := base
		c.Sections = []PrintTemplateSection{s}
		if c.validate() == nil {
			t.Fatal("accepted invalid section", s)
		}
	}
	c := base
	c.Sections = []PrintTemplateSection{{Title: "One", Type: "SINGLE_CHOICE", Count: 110, Points: 5}, {Title: "Two", Type: "SINGLE_CHOICE", Count: 100, Points: 5}}
	if c.validate() == nil {
		t.Fatal("accepted more than 200 questions")
	}
}
func TestFrozenQuestionKeepsImageLayoutIndependentOfLaterBankEdits(t *testing.T) {
	id := uuid.New()
	q := Question{QuestionID: id, Content: "Question text", ImageLayout: "FIGURE", ImageEnabled: true, ImageObjectID: &id}
	raw := encodeQuestions([]Question{q})
	q.ImageLayout = "QUESTION"
	decoded, err := decodeQuestions(raw)
	if err != nil || decoded[0].ImageLayout != "FIGURE" || decoded[0].ImageObjectID == nil || *decoded[0].ImageObjectID != id {
		t.Fatalf("lost illustration layout or image reference: %+v %v", decoded, err)
	}
	legacy, err := decodeQuestions([]byte(`[{"content":"Legacy","imageEnabled":true}]`))
	if err != nil || legacy[0].ImageLayout != "" {
		t.Fatal("legacy snapshots must remain supported", err)
	}
}
