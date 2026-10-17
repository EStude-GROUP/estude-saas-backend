package storage

import (
	"strings"
	"testing"
)

func TestCourseResourceFilePolicy(t *testing.T) {
	samples := map[string][]byte{"pdf": []byte("%PDF-1.7"), "doc": {0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}, "ppt": {0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}, "xls": {0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}, "docx": []byte("PK\x03\x04[Content_Types].xml word/"), "pptx": []byte("PK\x03\x04[Content_Types].xml ppt/"), "xlsx": []byte("PK\x03\x04[Content_Types].xml xl/"), "jpg": {255, 216, 255}, "jpeg": {255, 216, 255}, "png": {137, 80, 78, 71, 13, 10, 26, 10}, "webp": []byte("RIFF1234WEBP"), "mp4": []byte("0000ftyp"), "m4a": []byte("0000ftyp"), "mp3": []byte("ID3"), "wav": []byte("RIFF1234WAVE"), "webm": {0x1a, 0x45, 0xdf, 0xa3}}
	for ext, mime := range contentMimes {
		t.Run(ext, func(t *testing.T) {
			in := UploadInput{OriginalName: "lesson." + ext, MimeType: mime, Size: int64(len(samples[ext]))}
			if e := ValidateContent(in); e != nil {
				t.Fatal(e)
			}
			if !verifyContent(Object{OriginalName: in.OriginalName}, samples[ext]) {
				t.Fatal("valid signature rejected")
			}
			if verifyContent(Object{OriginalName: in.OriginalName}, []byte("<html>untrusted</html>")) {
				t.Fatal("spoofed content accepted")
			}
			in.Size = 50 << 20
			if e := ValidateContent(in); e != nil {
				t.Fatal("50 MiB rejected")
			}
			in.Size++
			if e := ValidateContent(in); e == nil {
				t.Fatal("over limit accepted")
			}
		})
	}
	for _, name := range []string{"../../file.pdf", "test\n.pdf", "script.html", "missing", "dir\\file.pdf"} {
		if ValidateContent(UploadInput{OriginalName: name, MimeType: "application/pdf", Size: 10}) == nil {
			t.Fatal("invalid name accepted", name)
		}
	}
	if ValidateContent(UploadInput{OriginalName: "lesson.pdf", MimeType: "application/pdf", Size: 10, Sha256: strings.Repeat("x", 64)}) == nil {
		t.Fatal("invalid hash accepted")
	}
}
