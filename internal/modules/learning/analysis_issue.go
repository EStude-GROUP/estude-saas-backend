package learning

import (
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
)

type AnalysisIssue struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

func analysisIssue(err error) *AnalysisIssue {
	issue := &AnalysisIssue{Code: "AI_UNAVAILABLE", Message: "AI chưa tạo được phần tổng hợp. Thống kê bài làm vẫn được giữ nguyên.", Retryable: true}
	var failure *ai.Error
	if errors.As(err, &failure) {
		issue.Code = failure.Code
	}
	switch issue.Code {
	case "AI_NOT_CONFIGURED":
		issue.Message, issue.Retryable = "Dịch vụ AI chưa được cấu hình. Cần quản trị viên kiểm tra trước khi phân tích lại.", false
	case "AI_NO_READABLE_QUESTIONS", "AI_IMAGE_UNSUPPORTED":
		issue.Message, issue.Retryable = "Chưa đọc được nội dung các câu hỏi dạng ảnh để phân tích. Cần kiểm tra hỗ trợ ảnh của dịch vụ AI.", false
	case "AI_IMAGE_UNAVAILABLE", "AI_IMAGE_INVALID":
		issue.Message = "Chưa tải được ảnh câu hỏi để phân tích. Bạn có thể thử lại khi kết nối ổn định."
	case "AI_INPUT_TOO_LARGE":
		issue.Message, issue.Retryable = "Nội dung hoặc số ảnh câu hỏi vượt giới hạn phân tích. Cần giáo viên chia nhỏ bài trước khi thử lại.", false
	case "AI_TIMEOUT":
		issue.Message = "AI chưa trả kết quả trong thời gian cho phép. Bạn có thể thử phân tích lại."
	case "AI_INVALID_OUTPUT":
		issue.Message = "Nội dung AI trả về chưa đạt kiểm tra chất lượng, nên chưa được sử dụng. Bạn có thể thử phân tích lại."
	}
	return issue
}
