package mailer

import (
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
)

func TestBuildMultipartCarriesTextAndAttachment(t *testing.T) {
	pdf := []byte("%PDF-1.7 fake contract bytes \x00\x01\x02")
	raw, err := buildMultipart("EStude <no-reply@example.com>", "khach@example.com", Message{
		ID: "abc123", To: "khach@example.com", Subject: "Hợp đồng HD-2026-000001",
		Body:        "Xin chào,\nHợp đồng đính kèm.",
		Attachments: []Attachment{{Filename: "Hợp đồng HD-2026-000001.pdf", ContentType: "application/pdf", Data: pdf}},
	})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subject != "Hợp đồng HD-2026-000001" {
		t.Fatalf("subject %q %v", subject, err)
	}
	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/mixed" {
		t.Fatalf("content type %q %v", mediaType, err)
	}
	reader := multipart.NewReader(msg.Body, params["boundary"])
	var texts, files int
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(part)
		switch {
		case strings.HasPrefix(part.Header.Get("Content-Type"), "text/plain"):
			texts++
			decoded, _ := decodeBase64(string(data))
			if !strings.Contains(decoded, "Hợp đồng đính kèm") {
				t.Fatalf("body %q", decoded)
			}
		case strings.HasPrefix(part.Header.Get("Content-Type"), "application/pdf"):
			files++
			decoded, _ := decodeBase64(string(data))
			if decoded != string(pdf) {
				t.Fatal("attachment bytes changed in transit")
			}
		}
	}
	if texts != 1 || files != 1 {
		t.Fatalf("parts text=%d file=%d", texts, files)
	}
}

func TestBuildMultipartRejectsHeaderInjection(t *testing.T) {
	if _, err := buildMultipart("a@example.com", "b@example.com\r\nBcc: x@example.com", Message{ID: "1"}); err == nil {
		t.Fatal("expected header injection to be rejected")
	}
}

func decodeBase64(value string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.NewReplacer("\r", "", "\n", "").Replace(value))
	return string(raw), err
}
