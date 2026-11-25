package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// Attachment is a file sent with a message.
type Attachment struct {
	Filename, ContentType string
	Data                  []byte
}

type Message struct {
	ID, To, Subject, Body string
	Attachments           []Attachment
}
type Sender interface {
	Send(context.Context, Message) error
}
type SendError struct{ Ambiguous, Retryable bool }

func (e *SendError) Error() string {
	if e.Ambiguous {
		return "smtp acceptance unknown"
	}
	return "smtp delivery failed"
}

type SMTP struct {
	Address, Host, Username, Password, From string
	RequireTLS                              bool
}

func (s *SMTP) Send(ctx context.Context, m Message) error {
	from, e := mail.ParseAddress(s.From)
	if e != nil || strings.ContainsAny(s.From, "\r\n") {
		return &SendError{}
	}
	to, e := mail.ParseAddress(m.To)
	if e != nil || strings.ContainsAny(m.To, "\r\n") {
		return &SendError{}
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", s.Address)
	if err != nil {
		return &SendError{Retryable: true}
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline := time.Now().Add(10 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return &SendError{Retryable: true}
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return &SendError{Retryable: true}
		}
	} else if s.RequireTLS {
		return &SendError{}
	}
	if s.Username != "" {
		if !s.RequireTLS {
			return &SendError{}
		}
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return &SendError{}
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return &SendError{Retryable: true}
	}
	if err := c.Rcpt(to.Address); err != nil {
		return &SendError{Retryable: false}
	}
	writer, err := c.Data()
	if err != nil {
		return &SendError{Retryable: true}
	}
	if len(m.Attachments) > 0 {
		payload, err := buildMultipart(from.Address, to.Address, m)
		if err != nil {
			return &SendError{}
		}
		if _, err = writer.Write(payload); err != nil {
			return &SendError{Ambiguous: true}
		}
		if err = writer.Close(); err != nil {
			return &SendError{Ambiguous: true}
		}
		_ = c.Quit()
		return nil
	}
	body := strings.ReplaceAll(strings.ReplaceAll(m.Body, "\r\n", "\n"), "\n", "\r\n")
	payload := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMessage-ID: <%s@estude.invalid>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", from.Address, to.Address, m.Subject, m.ID, body)
	if _, err = writer.Write([]byte(payload)); err != nil {
		return &SendError{Ambiguous: true}
	}
	if err = writer.Close(); err != nil {
		return &SendError{Ambiguous: true}
	}
	// DATA 250 is acceptance. QUIT failure must not trigger a duplicate resend.
	_ = c.Quit()
	return nil
}
func IsAmbiguous(err error) bool { var e *SendError; return errors.As(err, &e) && e.Ambiguous }
