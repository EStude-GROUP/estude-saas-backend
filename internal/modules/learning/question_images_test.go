package learning

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/google/uuid"
)

func TestStudyImageIsBoundedAndCompositedOnWhite(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 2400, 1200))
	source.Set(1200, 600, color.Black)
	var input bytes.Buffer
	if err := png.Encode(&input, source); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	got, err := prepareStudyImage(id, input.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != id.String() || got.MIMEType != "image/jpeg" || len(got.Data) > 512<<10 {
		t.Fatal("unbounded or unmapped image")
	}
	decoded, err := jpeg.Decode(bytes.NewReader(got.Data))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 1600 || decoded.Bounds().Dy() != 800 {
		t.Fatal("aspect ratio or bounds changed")
	}
	r, g, b, _ := decoded.At(10, 10).RGBA()
	if r < 65000 || g < 65000 || b < 65000 {
		t.Fatal("transparent background became dark")
	}
	if _, err := prepareStudyImage(id, []byte("not a png")); err == nil {
		t.Fatal("invalid bytes accepted")
	}
}

func TestExamAnalysisIncludesOnlyAttachedWrongQuestionImages(t *testing.T) {
	objective := uuid.New()
	photo, missing, right := mcq(objective, "Xem ảnh", ""), mcq(objective, "Thiếu ảnh", ""), mcq(objective, "Đúng", "")
	photo.ImageEnabled, missing.ImageEnabled, right.ImageEnabled = true, true, true
	area := WeakArea{ID: uuid.New(), QuestionIDs: []uuid.UUID{photo.QuestionID, missing.QuestionID, right.QuestionID}}
	answers := []exams.Answer{picked(photo, "b"), picked(missing, "b"), picked(right, "a")}
	images := map[uuid.UUID]bool{photo.QuestionID: true, right.QuestionID: true}
	input, usable := examStudyInputWithImages([]WeakArea{area}, []Question{photo, missing, right}, answers, images)
	if len(usable) != 1 || len(usable[0].QuestionIDs) != 1 || usable[0].QuestionIDs[0] != photo.QuestionID {
		t.Fatalf("wrong image coverage: %+v", usable)
	}
	b := encode(t, input)
	if !strings.Contains(string(b), `"imageAttached":true`) || !strings.Contains(string(b), `"correctAnswer":["một"]`) || strings.Contains(string(b), missing.QuestionID.String()) {
		t.Fatal("prompt missing evidence or includes missing image", string(b))
	}
	grounded := promptQuestionsWithImages([]Question{photo, missing, right}, answers, images)
	if len(grounded) != 1 || grounded[0]["questionId"] != photo.QuestionID {
		t.Fatal("material prompt skipped attached image or included wrong data")
	}
}

func TestAnalysisIssueDoesNotExposeProviderDetails(t *testing.T) {
	for _, code := range []string{"AI_TIMEOUT", "AI_INVALID_OUTPUT", "AI_IMAGE_UNAVAILABLE", "AI_NOT_CONFIGURED", "AI_INPUT_TOO_LARGE"} {
		issue := analysisIssue(&ai.Error{Code: code})
		if issue.Code != code || issue.Message == "" {
			t.Fatal("lost diagnostic", issue)
		}
	}
}
