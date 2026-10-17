package gradebook

import (
	"encoding/json"
	"math"
	"strconv"
)

type Policy struct {
	ResultMode     string `json:"resultMode"`
	AssessmentMode string `json:"assessmentMode"`
	AnnualPeriods  int    `json:"annualPeriods"`
	Specialized    bool   `json:"specialized"`
}
type Marks struct {
	Regular []any `json:"regular"`
	Midterm any   `json:"midterm"`
	Final   any   `json:"final"`
}
type Outcome struct {
	Average    *float64 `json:"average"`
	Assessment *string  `json:"assessment"`
	Complete   bool     `json:"complete"`
}
type Level struct {
	Level    string `json:"level"`
	Adjusted bool   `json:"adjusted"`
}

func RegularCount(p Policy) int {
	if p.AssessmentMode == "COMMENT" {
		return 2
	}
	n := 4
	if p.AnnualPeriods <= 35 {
		n = 2
	} else if p.AnnualPeriods <= 70 {
		n = 3
	}
	if p.Specialized {
		n++
	}
	return n
}
func Slots(p Policy) []string {
	a := []string{}
	for i := 1; i <= RegularCount(p); i++ {
		a = append(a, "TX"+strconv.Itoa(i))
	}
	return append(a, "GK", "CK")
}
func EmptyMarks(p Policy) Marks { return Marks{Regular: make([]any, RegularCount(p))} }
func values(m Marks) []any      { return append(append([]any{}, m.Regular...), m.Midterm, m.Final) }
func ValidateMarks(p Policy, m Marks) error {
	if len(m.Regular) != RegularCount(p) {
		return invalid("Số cột điểm không đúng kế hoạch")
	}
	for _, v := range values(m) {
		if v == nil {
			continue
		}
		if p.AssessmentMode == "COMMENT" {
			text, ok := v.(string)
			if !ok || text != "PASS" && text != "FAIL" {
				return invalid("Môn nhận xét chỉ nhận PASS/FAIL")
			}
		} else {
			n, ok := v.(float64)
			if !ok || !ValidScore(n, 10) || math.Abs(n*10-math.Round(n*10)) > 1e-8 {
				return invalid("Điểm từ 0 đến 10, tối đa một chữ số thập phân")
			}
		}
	}
	return nil
}
func Semester(p Policy, m *Marks) Outcome {
	out := Outcome{}
	if m == nil || ValidateMarks(p, *m) != nil {
		return out
	}
	for _, v := range values(*m) {
		if v == nil {
			return out
		}
	}
	out.Complete = true
	if p.AssessmentMode == "COMMENT" {
		v := "PASS"
		for _, x := range values(*m) {
			if x == "FAIL" {
				v = "FAIL"
			}
		}
		out.Assessment = &v
		return out
	}
	sum := 0.0
	for _, v := range m.Regular {
		sum += math.Round(v.(float64) * 10)
	}
	v := math.Round((sum+2*math.Round(m.Midterm.(float64)*10)+3*math.Round(m.Final.(float64)*10))/float64(len(m.Regular)+5)) / 10
	out.Average = &v
	return out
}
func Annual(mode string, a, b Outcome) Outcome {
	if mode == "COMMENT" {
		return Outcome{Assessment: b.Assessment, Complete: b.Complete}
	}
	if !a.Complete || !b.Complete || a.Average == nil || b.Average == nil {
		return Outcome{}
	}
	v := math.Round((*a.Average+2**b.Average)/3*10) / 10
	return Outcome{Average: &v, Complete: true}
}
func LearningLevel(rows []Outcome) Level {
	out := Level{Level: "INCOMPLETE"}
	if len(rows) == 0 {
		return out
	}
	for _, v := range rows {
		if !v.Complete {
			return out
		}
	}
	rank := func(a []Outcome) int {
		failed, over8, over65, over5 := 0, 0, 0, 0
		minimum := math.Inf(1)
		for _, r := range a {
			if r.Assessment != nil && *r.Assessment == "FAIL" {
				failed++
			}
			if r.Average != nil {
				v := *r.Average
				minimum = math.Min(v, minimum)
				if v >= 8 {
					over8++
				}
				if v >= 6.5 {
					over65++
				}
				if v >= 5 {
					over5++
				}
			}
		}
		if failed == 0 && minimum >= 6.5 && over8 >= 6 {
			return 3
		}
		if failed == 0 && minimum >= 5 && over65 >= 6 {
			return 2
		}
		if failed <= 1 && minimum >= 3.5 && over5 >= 6 {
			return 1
		}
		return 0
	}
	raw := rank(rows)
	for _, target := range []int{3, 2} {
		if target-raw < 2 {
			continue
		}
		for i := range rows {
			candidate := append([]Outcome{}, rows...)
			if candidate[i].Average != nil {
				n := 6.5
				if target == 3 {
					n = 8
				}
				candidate[i].Average = &n
			} else {
				v := "PASS"
				candidate[i].Assessment = &v
			}
			if rank(candidate) >= target {
				out.Adjusted = true
			}
		}
	}
	if out.Adjusted {
		raw++
	}
	out.Level = []string{"CHUA_DAT", "DAT", "KHA", "TOT"}[raw]
	return out
}
func jsonMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}
