package mailer

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"mime"
	"strings"
)

// buildMultipart renders a UTF-8 text message with file attachments (RFC 2045/2046).
// Header values are validated by the caller; the subject and file names are
// RFC 2047-encoded so Vietnamese text survives intermediaries.
func buildMultipart(from, to string, m Message) ([]byte, error) {
	for _, value := range []string{from, to, m.ID} {
		if strings.ContainsAny(value, "\r\n") {
			return nil, fmt.Errorf("invalid header value")
		}
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	boundary := "estude-" + hex.EncodeToString(nonce)
	var out bytes.Buffer
	subject := mime.QEncoding.Encode("utf-8", strings.NewReplacer("\r", " ", "\n", " ").Replace(m.Subject))
	fmt.Fprintf(&out, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMessage-ID: <%s@estude.invalid>\r\nMIME-Version: 1.0\r\n", from, to, subject, m.ID)
	fmt.Fprintf(&out, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n", boundary)
	body := strings.ReplaceAll(strings.ReplaceAll(m.Body, "\r\n", "\n"), "\n", "\r\n")
	fmt.Fprintf(&out, "--%s\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", boundary)
	writeBase64(&out, []byte(body))
	for _, file := range m.Attachments {
		name := strings.NewReplacer("\r", "", "\n", "", "\"", "").Replace(file.Filename)
		contentType := file.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		fmt.Fprintf(&out, "--%s\r\nContent-Type: %s; name=%q\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: attachment; filename=%q\r\n\r\n", boundary, contentType, mime.QEncoding.Encode("utf-8", name), mime.QEncoding.Encode("utf-8", name))
		writeBase64(&out, file.Data)
	}
	fmt.Fprintf(&out, "--%s--\r\n", boundary)
	return out.Bytes(), nil
}

func writeBase64(out *bytes.Buffer, data []byte) {
	encoded := base64.StdEncoding.EncodeToString(data)
	for len(encoded) > 76 {
		out.WriteString(encoded[:76])
		out.WriteString("\r\n")
		encoded = encoded[76:]
	}
	out.WriteString(encoded)
	out.WriteString("\r\n")
}
