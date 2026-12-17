package learning

import (
	"bytes"
	"context"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"golang.org/x/image/draw"
	"gorm.io/gorm"
	"image"
	"image/jpeg"
	_ "image/png"
)

// Only the wrong questions in an authorized, submitted attempt reach this path.
// Bytes are read from immutable storage, never from client URLs or object IDs.
func (s *Service) studyQuestionImages(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission string, qs []Question, answers []exams.Answer) ([]ai.ImageInput, error) {
	images := []ai.ImageInput{}
	for _, q := range wrongQuestions(qs, answers) {
		if !q.ImageEnabled {
			continue
		}
		if q.ImageObjectID == nil {
			return nil, &ai.Error{Code: "AI_IMAGE_UNAVAILABLE"}
		}
		if len(images) == 8 {
			return nil, &ai.Error{Code: "AI_INPUT_TOO_LARGE"}
		}
		if s.Storage == nil || s.Storage.Backend == nil {
			return nil, &ai.Error{Code: "AI_IMAGE_UNAVAILABLE"}
		}
		var loc storage.AISource
		err := s.within(ctx, t, p, permission, func(tx *gorm.DB, _ identity.Principal) error {
			var err error
			loc, err = storage.AIQuestionSourceTx(tx, *q.ImageObjectID)
			return err
		})
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, &ai.Error{Code: "AI_IMAGE_UNAVAILABLE"}
		}
		if err != nil {
			return nil, err
		}
		data, err := s.Storage.ReadAIQuestionSource(ctx, t, loc)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &ai.Error{Code: "AI_IMAGE_UNAVAILABLE"}
		}
		prepared, err := prepareStudyImage(q.QuestionID, data)
		if err != nil {
			return nil, err
		}
		images = append(images, prepared)
	}
	return images, nil
}

func prepareStudyImage(id uuid.UUID, data []byte) (ai.ImageInput, error) {
	if storage.ValidateQuestionImage(data) != nil {
		return ai.ImageInput{}, &ai.Error{Code: "AI_IMAGE_INVALID"}
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ai.ImageInput{}, &ai.Error{Code: "AI_IMAGE_INVALID"}
	}
	for _, maxSide := range []int{1600, 1280, 960} {
		bounds := source.Bounds()
		w, h := bounds.Dx(), bounds.Dy()
		if w > maxSide || h > maxSide {
			if w >= h {
				h, w = max(1, h*maxSide/w), maxSide
			} else {
				w, h = max(1, w*maxSide/h), maxSide
			}
		}
		// Composite on white so transparent question backgrounds stay readable.
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
		draw.CatmullRom.Scale(dst, dst.Bounds(), source, bounds, draw.Over, nil)
		var encoded bytes.Buffer
		if jpeg.Encode(&encoded, dst, &jpeg.Options{Quality: 90}) != nil {
			return ai.ImageInput{}, &ai.Error{Code: "AI_IMAGE_INVALID"}
		}
		if encoded.Len() <= 512<<10 {
			return ai.ImageInput{ID: id.String(), MIMEType: "image/jpeg", Data: encoded.Bytes()}, nil
		}
	}
	return ai.ImageInput{}, &ai.Error{Code: "AI_INPUT_TOO_LARGE"}
}

func imageQuestionIDs(images []ai.ImageInput) map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	for _, image := range images {
		if id, err := uuid.Parse(image.ID); err == nil {
			out[id] = true
		}
	}
	return out
}
