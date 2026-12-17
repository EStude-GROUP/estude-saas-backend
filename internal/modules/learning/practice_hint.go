package learning

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The easy-mode assistance flag is recorded before returning this guidance.
// Match the requested operation, rather than the often generic topic label.
func practiceHint(q Question) string {
	s := strings.ToLower(q.Content)
	var steps []string
	switch {
	case strings.Contains(s, "tiệm cận đứng") && strings.Contains(s, "tiệm cận ngang"):
		steps = []string{
			"Với hàm phân thức P(x)/Q(x), giải Q(x)=0 rồi kiểm tra giới hạn tại nghiệm đó để xác định tiệm cận đứng x=x₀. Nếu tử và mẫu cùng bằng 0, cần rút gọn trước khi kết luận.",
			"Tìm giới hạn của hàm số khi x tiến ra vô cực để xác định tiệm cận ngang y=y₀. Với (ax+b)/(cx+d), c≠0, giới hạn này bằng a/c.",
			"Nếu đề hỏi giao điểm hai tiệm cận, ghép hoành độ x₀ và tung độ y₀ thành I(x₀; y₀), rồi đối chiếu lựa chọn. Đừng đổi chỗ hai tọa độ.",
		}
		if fraction := linearFractionHint(q.Content); fraction != nil {
			steps[0] = fraction[0]
			steps[1] = fraction[1]
		}
	case strings.Contains(s, "trên đoạn") && (strings.Contains(s, "lớn nhất") || strings.Contains(s, "nhỏ nhất")):
		steps = []string{"Kiểm tra hàm số xác định và liên tục trên đoạn [a; b]. Tính đạo hàm f′(x).", "Giải f′(x)=0 trong (a; b), đồng thời tìm các điểm trong đoạn mà đạo hàm không xác định nhưng hàm số vẫn xác định.", "Tính f(a), f(b) và giá trị hàm số tại các điểm vừa tìm. So sánh: số lớn nhất là M, số nhỏ nhất là m; lấy giá trị hàm số, không lấy hoành độ."}
	case strings.Contains(s, "cực trị") || strings.Contains(s, "cực tiểu") || strings.Contains(s, "cực đại"):
		steps = []string{"Tính đạo hàm f′(x), tìm các điểm tới hạn trong tập xác định.", "Xét dấu f′(x) ở hai phía mỗi điểm: đổi từ + sang − là cực đại; từ − sang + là cực tiểu. Nghiệm f′(x)=0 chưa đủ để kết luận có cực trị.", "Nếu đề hỏi giá trị cực trị, thay hoành độ vừa tìm vào f(x). Nếu hỏi tọa độ điểm cực trị, ghi cả (x₀; f(x₀))."}
	case strings.Contains(s, "tích phân"):
		steps = []string{"Xác định hàm dưới dấu tích phân và hai cận a, b. Chia thành từng hạng tử nếu cần.", "Tìm một nguyên hàm F(x); có thể dùng quy tắc ∫xⁿ dx = xⁿ⁺¹/(n+1) với n≠−1, hoặc đổi biến khi phù hợp.", "Với tích phân xác định, tính F(b)−F(a); chú ý dấu âm và thứ tự cận. Đối chiếu kết quả với lựa chọn."}
	case strings.Contains(s, "đạo hàm"):
		steps = []string{"Nhận dạng hàm số là tổng, tích, thương hay hàm hợp để chọn quy tắc đạo hàm.", "Dùng (xⁿ)′=nxⁿ⁻¹, (uv)′=u′v+uv′, (u/v)′=(u′v−uv′)/v²; với hàm hợp phải nhân đạo hàm của hàm bên trong.", "Rút gọn biểu thức, giữ điều kiện xác định; nếu đề yêu cầu tại một điểm, thay giá trị đó sau khi đã lấy đạo hàm."}
	default:
		// Existing practice questions already retain a teacher/AI explanation.
		// In guided mode, use that actual solution rather than unrelated advice.
		if strings.TrimSpace(q.Explanation) != "" {
			return "Hướng dẫn giải:\n" + q.Explanation
		}
		return "Câu này chưa có hướng dẫn giải cụ thể. Bạn có thể xem lại phần lý thuyết của chủ đề hoặc hỏi giáo viên về bước đang vướng."
	}
	for i, step := range steps {
		steps[i] = fmt.Sprintf("%d. %s", i+1, step)
	}
	return strings.Join(steps, "\n\n")
}

var hintFraction = regexp.MustCompile(`(?:[fgh]\s*\(\s*x\s*\)|\by)\s*=\s*\(([^()]+)\)\s*/\s*\(([^()]+)\)`)
var hintLinear = regexp.MustCompile(`^([+-]?(?:[0-9]+(?:[.,][0-9]+)?)?)x(?:[+-][0-9]+(?:[.,][0-9]+)?)?$`)

func linearFractionHint(content string) []string {
	matches := hintFraction.FindAllStringSubmatch(strings.ReplaceAll(content, "−", "-"), -1)
	if len(matches) != 1 {
		return nil
	}
	coeff := func(expression string) (string, bool) {
		expression = strings.Join(strings.Fields(expression), "")
		parts := hintLinear.FindStringSubmatch(expression)
		if parts == nil {
			return "", false
		}
		a := parts[1]
		if a == "" || a == "+" {
			a = "1"
		} else if a == "-" {
			a = "-1"
		}
		number, err := strconv.ParseFloat(strings.ReplaceAll(a, ",", "."), 64)
		return a, err == nil && number != 0
	}
	a, okA := coeff(matches[0][1])
	c, okC := coeff(matches[0][2])
	if !okA || !okC {
		return nil
	}
	denominator := strings.TrimSpace(matches[0][2])
	return []string{
		fmt.Sprintf("Mẫu số là %s. Giải %s = 0 để tìm vị trí cần xét tiệm cận đứng. Kiểm tra tử tại nghiệm vừa tìm: nếu cả tử và mẫu cùng bằng 0 thì cần rút gọn và tính giới hạn trước khi kết luận.", denominator, denominator),
		fmt.Sprintf("Tử và mẫu đều bậc nhất; hệ số của x lần lượt là %s và %s. Tiệm cận ngang có tung độ y₀ = a/c; thay hệ số vào tỉ số %s/%s rồi tính.", a, c, a, c),
	}
}
