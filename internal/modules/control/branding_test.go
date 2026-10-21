package control

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestLogoNormalization(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 1024, 512))
	img.Set(500, 100, color.NRGBA{B: 255, A: 255})
	var buf bytes.Buffer
	if e := png.Encode(&buf, img); e != nil {
		t.Fatal(e)
	}
	raw := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	data, e := NormalizeLogo(raw)
	if e != nil {
		t.Fatal(e)
	}
	config, e := png.DecodeConfig(bytes.NewReader(data))
	if e != nil || config.Width != 512 || config.Height != 256 {
		t.Fatal(config, e)
	}
	if data, e = NormalizeLogo(""); e != nil || data != nil {
		t.Fatal("removal rejected")
	}
	for _, invalid := range []string{"https://example.com/logo.png", "data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=", "data:image/png;base64,bm90LWEtcG5n", "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())} {
		if _, e := NormalizeLogo(invalid); e == nil {
			t.Fatal("invalid logo accepted")
		}
	}
}
