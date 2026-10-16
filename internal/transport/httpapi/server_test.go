package httpapi

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOversizedRequestErrorContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("request_id", "00000000-0000-4000-8000-000000000001") })
	r.POST("/input", func(c *gin.Context) {
		var input struct {
			Text string `json:"text"`
		}
		if Decode(c, &input) {
			Reply(c, 200, input)
		}
	})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("POST", "/input", strings.NewReader(`{"text":"`+strings.Repeat("a", 2<<20)+`"}`)))
	if rec.Code != 413 {
		t.Fatal("expected 413", rec.Code)
	}
	var result struct {
		StatusCode            int
		Code, Path, RequestID string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Code != "PAYLOAD_TOO_LARGE" || result.Path != "/input" || result.StatusCode != 413 || result.RequestID == "" {
		t.Fatalf("invalid contract %+v", result)
	}
}
