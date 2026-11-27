package questionbank

import (
	"math"
	"strconv"
	"strings"
)

// NormalizeShortAnswer makes "−2,50", " -2.5 " and "-2.5" comparable.
func NormalizeShortAnswer(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("−", "-", "–", "-", ",", ".", " ", "", " ", "").Replace(s)
	return s
}

// ShortAnswerMatches compares numerically when both sides are numbers, else exactly after normalisation.
func ShortAnswerMatches(given, accepted string) bool {
	a, b := NormalizeShortAnswer(given), NormalizeShortAnswer(accepted)
	if a == "" || b == "" {
		return false
	}
	x, errA := strconv.ParseFloat(a, 64)
	y, errB := strconv.ParseFloat(b, 64)
	if errA == nil && errB == nil && !math.IsNaN(x) && !math.IsNaN(y) && !math.IsInf(x, 0) && !math.IsInf(y, 0) {
		return math.Abs(x-y) < 1e-9
	}
	return a == b
}

// TrueFalseSetRatio is the official partial-credit scale of a THPT "Đúng/Sai" question:
// 1, 2, 3 or 4 statements judged correctly earn 10%, 25%, 50% or 100% of its points.
func TrueFalseSetRatio(correct int) float64 {
	switch correct {
	case 1:
		return 0.1
	case 2:
		return 0.25
	case 3:
		return 0.5
	case 4:
		return 1
	}
	return 0
}
