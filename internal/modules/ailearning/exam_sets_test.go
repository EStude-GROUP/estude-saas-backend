package ailearning

import (
	"github.com/google/uuid"
	"testing"
)

func TestExamSetPlanValidation(t *testing.T) {
	valid := func() ExamSetInput {
		return ExamSetInput{Title: "Đề ôn tập", SubjectID: uuid.New(), MaterialID: uuid.New(), Minutes: 45, Sections: []ExamSetSection{{Key: "p1", Title: "Trắc nghiệm", Type: "SINGLE_CHOICE", Count: 3, PointsEach: 1, Difficulty: "MIXED", Enabled: true}}, Plan: []ExamSetUnit{{Key: "easy", SectionKey: "p1", Difficulty: "EASY", Count: 2}, {Key: "hard", SectionKey: "p1", Difficulty: "HARD", Count: 1}}}
	}
	if err := validateExamSet(valid()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*ExamSetInput){
		"missing_title":                     func(in *ExamSetInput) { in.Title = " " },
		"duplicate_unit":                    func(in *ExamSetInput) { in.Plan[1].Key = in.Plan[0].Key },
		"unknown_section":                   func(in *ExamSetInput) { in.Plan[1].SectionKey = "other" },
		"disabled_section":                  func(in *ExamSetInput) { in.Sections[0].Enabled = false },
		"wrong_total":                       func(in *ExamSetInput) { in.Plan[0].Count = 1 },
		"negative_points":                   func(in *ExamSetInput) { in.Sections[0].PointsEach = -1 },
		"wrong_type":                        func(in *ExamSetInput) { in.Sections[0].Type = "MULTIPLE_CHOICE" },
		"mixed_difficulty_in_fixed_section": func(in *ExamSetInput) { in.Sections[0].Difficulty = "EASY" },
		"too_many_questions":                func(in *ExamSetInput) { in.Sections[0].Count = 201 },
	} {
		t.Run(name, func(t *testing.T) {
			in := valid()
			change(&in)
			if validateExamSet(in) == nil {
				t.Fatal("invalid plan accepted")
			}
		})
	}
}
