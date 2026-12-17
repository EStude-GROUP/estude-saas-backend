package academic

import "math"

// SubjectGradebookPolicy is a template for new course gradebooks. Updating it
// never rewrites an existing book or its marks.
type SubjectGradebookPolicy struct {
	AssessmentMode string  `json:"assessmentMode" gorm:"default:NUMERIC"`
	RegularColumns int     `json:"regularColumns" gorm:"default:2"`
	RegularWeight  float64 `json:"regularWeight" gorm:"default:1"`
	MidtermWeight  float64 `json:"midtermWeight" gorm:"default:2"`
	FinalWeight    float64 `json:"finalWeight" gorm:"default:3"`
	Specialized    bool    `json:"specialized"`
}

func DefaultSubjectGradebookPolicy() SubjectGradebookPolicy {
	return SubjectGradebookPolicy{AssessmentMode: "NUMERIC", RegularColumns: 2, RegularWeight: 1, MidtermWeight: 2, FinalWeight: 3}
}

func (p SubjectGradebookPolicy) validate() error {
	if p.AssessmentMode != "NUMERIC" && p.AssessmentMode != "COMMENT" || p.Specialized && p.AssessmentMode == "COMMENT" {
		return invalid("Hình thức đánh giá không hợp lệ")
	}
	if p.RegularColumns < 1 || p.RegularColumns > 20 {
		return invalid("Cần 1–20 cột thường kỳ")
	}
	for _, weight := range []float64{p.RegularWeight, p.MidtermWeight, p.FinalWeight} {
		if math.IsNaN(weight) || math.IsInf(weight, 0) || weight <= 0 || weight > 100 {
			return invalid("Hệ số điểm phải lớn hơn 0, tối đa 100")
		}
	}
	return nil
}
