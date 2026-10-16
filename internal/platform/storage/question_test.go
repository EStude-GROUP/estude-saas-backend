package storage

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestQuestionPNGValidation(t *testing.T) {
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	if ValidateQuestionImage(b.Bytes()) != nil {
		t.Fatal("valid PNG")
	}
	for _, v := range [][]byte{nil, []byte("not PNG"), b.Bytes()[:24], append([]byte(nil), bytes.Repeat([]byte{0}, (5<<20)+1)...)} {
		if ValidateQuestionImage(v) == nil {
			t.Fatal("invalid image accepted")
		}
	}
	data := append([]byte(nil), b.Bytes()...)
	data[len(data)-1] ^= 1
	if ValidateQuestionImage(data) == nil {
		t.Fatal("invalid CRC accepted")
	}
}
