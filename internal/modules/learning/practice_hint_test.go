package learning

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"strings"
	"testing"
)

func TestPracticeHintUsesTheActualTaskInsteadOfTheGenericTopic(t *testing.T) {
	for _, tc := range []struct {
		content string
		want    []string
	}{
		{"Cho f(x)=(3x-2)/(x+1). Tìm giao điểm tiệm cận đứng và tiệm cận ngang.", []string{"x+1 = 0", "3/1", "a/c", "I(x₀; y₀)", "2. ", "3. "}},
		{"Tìm giá trị lớn nhất và nhỏ nhất của f(x) trên đoạn [-2;3].", []string{"f′(x)=0", "f(a), f(b)", "hoành độ"}},
		{"Tìm giá trị cực tiểu.", []string{"đổi từ", "f(x₀)"}},
		{"Tính tích phân xác định.", []string{"F(b)−F(a)"}},
	} {
		q := Question{Question: exams.Question{Content: tc.content, TopicName: "Kiến thức tổng hợp", CorrectOptionIDs: []string{"secret-key"}}}
		hint := practiceHint(q)
		for _, want := range tc.want {
			if !strings.Contains(hint, want) {
				t.Errorf("%q missing %q", tc.content, want)
			}
		}
		if strings.Contains(hint, "secret-key") || strings.Contains(hint, "luôn/chỉ/không") {
			t.Fatal("hint still generic or exposes option key")
		}
	}
}

func TestPracticeHintUsesSavedExplanationOrAdmitsItIsMissing(t *testing.T) {
	q := Question{Question: exams.Question{Content: "Sự kiện diễn ra trong hoàn cảnh nào?", Explanation: "Xem các mốc thời gian và quan hệ nguyên nhân trong bài học."}}
	if !strings.Contains(practiceHint(q), q.Explanation) {
		t.Fatal("saved explanation ignored")
	}
	q.Explanation = ""
	if !strings.Contains(practiceHint(q), "chưa có hướng dẫn giải cụ thể") {
		t.Fatal("missing guidance disguised as a hint")
	}
}
