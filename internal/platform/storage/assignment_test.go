package storage

import (
	"strings"
	"testing"
)

func TestAssignmentFileBoundariesAndSignatures(t *testing.T) {
	for _, tc := range []struct {
		name, mime string
		data       []byte
		valid      bool
	}{{"answer.txt", "text/plain", []byte("Bài nộp hợp lệ"), true}, {"answer.csv", "text/csv", []byte("name,score\nStudent,10"), true}, {"answer.pdf", "application/pdf", []byte("%PDF-1.7\nfixture"), true}, {"spoof.pdf", "application/pdf", []byte("<script>spoof</script>"), false}, {"answer.zip", "application/zip", []byte{'P', 'K', 3, 4, 0, 0, 0}, true}, {"binary.txt", "text/plain", []byte{0, 1, 2}, false}} {
		obj := Object{OriginalName: tc.name, MimeType: tc.mime, Size: int64(len(tc.data))}
		if verifyAssignment(obj, tc.data) != tc.valid {
			t.Fatal("signature", tc.name)
		}
	}
	for _, in := range []UploadInput{{OriginalName: "huge.pdf", MimeType: "application/pdf", Size: 10<<20 + 1}, {OriginalName: "../file.pdf", MimeType: "application/pdf", Size: 1}, {OriginalName: "video.mp4", MimeType: "video/mp4", Size: 1}, {OriginalName: "file.txt", MimeType: "text/plain", Size: 1, Sha256: strings.Repeat("q", 64)}} {
		if ValidateAssignment(in) == nil {
			t.Fatal("invalid intent", in)
		}
	}
}
