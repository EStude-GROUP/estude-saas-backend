package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/gin-gonic/gin"
)

func TestPublicStorageReturnsConfigurationError(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/teacher/materials/test/confirm", nil)
	HandleError(c, fmt.Errorf("confirm material: %w", storage.ErrPublicAccess))
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusServiceUnavailable || body.Code != "DEPENDENCY_UNAVAILABLE" || body.Message != "Kho lưu trữ tài liệu đang cho phép truy cập công khai. Vui lòng liên hệ quản trị viên để cấu hình riêng tư." {
		t.Fatalf("unexpected storage error: status=%d body=%s", w.Code, w.Body.String())
	}
}
