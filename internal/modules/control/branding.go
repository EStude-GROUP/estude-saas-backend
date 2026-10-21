package control

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	"image/png"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// NormalizeLogo decodes and re-encodes a bounded raster image. Uploads never
// become arbitrary URLs, SVG documents or executable browser content.
func NormalizeLogo(raw string) ([]byte, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 720000 {
		return nil, saas.ErrInvalid
	}
	prefix, encoded, ok := strings.Cut(raw, ",")
	if !ok || prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64" && prefix != "data:image/webp;base64" {
		return nil, saas.ErrInvalid
	}
	data, e := base64.StdEncoding.DecodeString(encoded)
	if e != nil || len(data) == 0 || len(data) > 512<<10 {
		return nil, saas.ErrInvalid
	}
	config, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 || int64(config.Width)*int64(config.Height) > 16000000 || prefix != "data:image/"+format+";base64" {
		return nil, saas.ErrInvalid
	}
	src, _, e := image.Decode(bytes.NewReader(data))
	if e != nil {
		return nil, saas.ErrInvalid
	}
	width, height := config.Width, config.Height
	if width > 512 || height > 512 {
		if width >= height {
			height = max(1, height*512/width)
			width = 512
		} else {
			width = max(1, width*512/height)
			height = 512
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var out bytes.Buffer
	if e = png.Encode(&out, dst); e != nil || out.Len() > 512<<10 {
		return nil, saas.ErrInvalid
	}
	return out.Bytes(), nil
}
