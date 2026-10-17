package storage

import "testing"

func TestChatUploadValidation(t *testing.T) {
	good := UploadInput{OriginalName: "bài tập.txt", MimeType: "text/plain", Size: 10}
	if e := ValidateChat(good); e != nil {
		t.Fatal(e)
	}
	for _, in := range []UploadInput{{OriginalName: "../file.txt", MimeType: "text/plain", Size: 1}, {OriginalName: "file.txt", MimeType: "text/plain", Size: 0}, {OriginalName: "file.exe", MimeType: "application/x-msdownload", Size: 1}, {OriginalName: "file.sh", MimeType: "application/x-sh", Size: 1}, {OriginalName: "file.txt", MimeType: "text/plain\r\nx:evil", Size: 1}, {OriginalName: "file.txt", MimeType: "text/plain", Size: 10<<20 + 1}} {
		if ValidateChat(in) == nil {
			t.Fatal(in)
		}
	}
}
