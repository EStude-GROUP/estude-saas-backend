package storage

import (
	"bytes"
	"context"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	_ "golang.org/x/image/webp"
	"gorm.io/gorm"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var chatMime = regexp.MustCompile(`^[\w.+-]+/[\w.+-]+$`)

func ValidateChat(in UploadInput) error {
	if in.Size < 1 || in.Size > 10<<20 || strings.TrimSpace(in.OriginalName) == "" || utf8.RuneCountInString(in.OriginalName) > 180 || filepath.Base(in.OriginalName) != in.OriginalName || strings.ContainsAny(in.OriginalName, "/\\") || strings.IndexFunc(in.OriginalName, unicode.IsControl) >= 0 || len(in.MimeType) > 120 || !chatMime.MatchString(in.MimeType) || in.MimeType == "application/x-msdownload" || in.MimeType == "application/x-sh" {
		return saas.ErrInvalid
	}
	return nil
}
func (s *Service) BeginChatTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, user uuid.UUID, in UploadInput) (Upload, error) {
	return s.beginPrivateTx(ctx, tx, t, user, in, "CHAT")
}
func (s *Service) ConfirmChat(ctx context.Context, t tenancy.Tenant, id uuid.UUID, guard func(*gorm.DB) error) (Object, error) {
	return s.confirm(ctx, t, uuid.Nil, id, "CHAT", guard)
}
func (s *Service) AccessChatTx(ctx context.Context, tx *gorm.DB, t tenancy.Tenant, id uuid.UUID, preview bool) (string, error) {
	return s.accessPrivateTx(ctx, tx, t, id, "CHAT", preview)
}

func verifyChat(obj Object, data []byte) bool {
	if ValidateChat(UploadInput{OriginalName: obj.OriginalName, MimeType: obj.MimeType, Size: int64(len(data))}) != nil {
		return false
	}
	switch obj.MimeType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		c, format, e := image.DecodeConfig(bytes.NewReader(data))
		if e != nil || "image/"+format != obj.MimeType || c.Width < 1 || c.Height < 1 || int64(c.Width)*int64(c.Height) > 16000000 {
			return false
		}
		_, _, e = image.Decode(bytes.NewReader(data))
		return e == nil
	}
	return true
}
