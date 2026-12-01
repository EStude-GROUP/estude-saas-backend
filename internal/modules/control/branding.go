package control

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// NormalizeLogo decodes and re-encodes a bounded raster image. Uploads never
// become arbitrary URLs, SVG documents or executable browser content.
func NormalizeLogo(raw string) ([]byte, error) {
	src, ok, err := decodeBrandingImage(raw, 720000, 512<<10)
	if !ok || err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if e := png.Encode(&out, scaleWithin(src, 512)); e != nil || out.Len() > 512<<10 {
		return nil, saas.ErrInvalid
	}
	return out.Bytes(), nil
}

// NormalizeCover re-encodes a school cover photo as an opaque JPEG at most
// 1600px on its longest side. Transparent areas are flattened onto white.
func NormalizeCover(raw string) ([]byte, error) {
	src, ok, err := decodeBrandingImage(raw, 1440000, 1<<20)
	if !ok || err != nil {
		return nil, err
	}
	scaled := scaleWithin(src, 1600)
	flat := image.NewRGBA(scaled.Bounds())
	draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), scaled, image.Point{}, draw.Over)
	var out bytes.Buffer
	if e := jpeg.Encode(&out, flat, &jpeg.Options{Quality: 82}); e != nil || out.Len() > 1<<20 {
		return nil, saas.ErrInvalid
	}
	return out.Bytes(), nil
}

// decodeBrandingImage accepts only PNG, JPEG or WebP data URLs whose declared
// type matches the decoded format. An empty string means "remove" (ok=false).
func decodeBrandingImage(raw string, maxURL, maxBytes int) (image.Image, bool, error) {
	if raw == "" {
		return nil, false, nil
	}
	if len(raw) > maxURL {
		return nil, false, saas.ErrInvalid
	}
	prefix, encoded, ok := strings.Cut(raw, ",")
	if !ok || prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64" && prefix != "data:image/webp;base64" {
		return nil, false, saas.ErrInvalid
	}
	data, e := base64.StdEncoding.DecodeString(encoded)
	if e != nil || len(data) == 0 || len(data) > maxBytes {
		return nil, false, saas.ErrInvalid
	}
	config, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 || int64(config.Width)*int64(config.Height) > 16000000 || prefix != "data:image/"+format+";base64" {
		return nil, false, saas.ErrInvalid
	}
	src, _, e := image.Decode(bytes.NewReader(data))
	if e != nil {
		return nil, false, saas.ErrInvalid
	}
	return src, true, nil
}

// scaleWithin keeps the aspect ratio and never upscales.
func scaleWithin(src image.Image, limit int) *image.NRGBA {
	width, height := src.Bounds().Dx(), src.Bounds().Dy()
	if width > limit || height > limit {
		if width >= height {
			height = max(1, height*limit/width)
			width = limit
		} else {
			width = max(1, width*limit/height)
			height = limit
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst
}
