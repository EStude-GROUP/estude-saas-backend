package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/docqa"
	"github.com/EStude-IUH/estude-backend/internal/platform/aiqueue"
	"github.com/gin-gonic/gin"
)

func busyResponse(t *testing.T, err error) (*httptest.ResponseRecorder, string) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/exam-attempts/x/study-analysis", nil)
	HandleError(c, err)
	var body struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	}
	if e := json.Unmarshal(w.Body.Bytes(), &body); e != nil {
		t.Fatal(e)
	}
	return w, body.Message
}

func responseCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Code
}

// A full AI line is "come back soon", not an error: 429 with Retry-After, and
// the message says where the user stands so the screen can show it.
func TestBusyAIQueueAsksTheClientToRetry(t *testing.T) {
	w, message := busyResponse(t, fmt.Errorf("analyse: %w", &aiqueue.BusyError{Position: 4, Estimate: 40 * time.Second}))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want 429", w.Code)
	}
	if code := responseCode(t, w); code != "AI_QUEUE_BUSY" {
		t.Fatalf("code %q, want AI_QUEUE_BUSY so clients can tell queueing from throttling", code)
	}
	if got := w.Header().Get("Retry-After"); got != "20" {
		t.Fatalf("Retry-After %q, want 20 (half the estimate)", got)
	}
	for _, want := range []string{"vị trí 4", "40 giây", "được giữ"} {
		if !strings.Contains(message, want) {
			t.Errorf("message %q lacks %q", message, want)
		}
	}
}

func TestBusyAIQueueRetryAfterIsAtLeastFiveSeconds(t *testing.T) {
	w, _ := busyResponse(t, &aiqueue.BusyError{Position: 1, Estimate: time.Second})
	if got := w.Header().Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After %q, want 5", got)
	}
}

func TestOwnerLimitExplainsThereIsAlreadyARequestInLine(t *testing.T) {
	w, message := busyResponse(t, &aiqueue.BusyError{OwnerLimit: true})
	if w.Code != http.StatusTooManyRequests || !strings.Contains(message, "đang có yêu cầu AI chờ xử lý") {
		t.Fatalf("status %d message %q", w.Code, message)
	}
}

func TestQuestionLimitTellsTheStudentWhenTheyCanAskAgain(t *testing.T) {
	reset := time.Now().Add(3 * time.Hour)
	w, message := busyResponse(t, fmt.Errorf("ask: %w", &docqa.LimitError{Limit: 20, ResetsAt: reset}))
	if w.Code != http.StatusTooManyRequests || responseCode(t, w) != "STUDY_QA_LIMIT" {
		t.Fatalf("status %d code %q", w.Code, responseCode(t, w))
	}
	if !strings.Contains(message, "20 lượt") {
		t.Errorf("message %q", message)
	}
	seconds, err := strconv.Atoi(w.Header().Get("Retry-After"))
	if err != nil || seconds < 3*3600-5 || seconds > 3*3600+5 {
		t.Errorf("Retry-After %q should be about 3 hours", w.Header().Get("Retry-After"))
	}
}
