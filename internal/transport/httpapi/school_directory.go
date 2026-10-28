package httpapi

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

const vietnameseAccents = "àáảãạăằắẳẵặâầấẩẫậèéẻẽẹêềếểễệìíỉĩịòóỏõọôồốổỗộơờớởỡợùúủũụưừứửữựỳýỷỹỵđ"

func schoolSearch(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		if r == 'đ' || r == 'Đ' {
			return 'd'
		}
		r = unicode.ToLower(r)
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return ' '
	}, norm.NFD.String(value))
	return strings.Join(strings.Fields(value), " ")
}

// This is a public directory, independent of tenant selection and operator auth.
// Only the registry's public school identity and current student portal are read.
func (s *Server) schoolDirectory(c *gin.Context) {
	base, err := tenancy.BaseDomain(c.DefaultQuery("baseDomain", s.Config.BaseDomain))
	if err != nil {
		Fail(c, 400, "Tên miền trường không hợp lệ")
		return
	}
	query := strings.TrimSpace(c.Query("q"))
	if utf8.RuneCountInString(query) > 100 {
		Fail(c, 400, "Từ khóa tìm trường quá dài")
		return
	}
	limit, offset := 20, 0
	if raw, ok := c.GetQuery("limit"); ok {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 50 {
			Fail(c, 400, "Giới hạn không hợp lệ")
			return
		}
	}
	if raw, ok := c.GetQuery("offset"); ok {
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > 100000 {
			Fail(c, 400, "Vị trí danh sách không hợp lệ")
			return
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	var rows []struct {
		ID                   uuid.UUID
		Slug, Name, Hostname string
	}
	q := s.DB.WithContext(ctx).Table("platform.tenants AS t").
		Select("t.id,t.slug,t.name,d.hostname").
		Joins("JOIN platform.tenant_domains d ON d.tenant_id=t.id AND d.portal='student'").
		Where("t.status='ACTIVE' AND d.hostname = 'student-' || t.slug || '.' || ?", base)
	var plain strings.Builder
	for _, r := range vietnameseAccents {
		plain.WriteString(schoolSearch(string(r)))
	}
	for _, word := range strings.Fields(schoolSearch(query)) {
		// Remove decomposed accents too: registry names may use either NFC or NFD.
		q = q.Where("regexp_replace(regexp_replace(translate(lower(t.name || ' ' || t.slug), ?, ?), '[\u0300-\u036f]', '', 'g'), '[^a-z0-9]+', ' ', 'g') LIKE ?", vietnameseAccents, plain.String(), "%"+word+"%")
	}
	if err = q.Order("lower(t.name),t.id").Limit(limit + 1).Offset(offset).Scan(&rows).Error; err != nil {
		HandleError(c, err)
		return
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		portal := "https://" + row.Hostname
		items = append(items, gin.H{"id": row.ID, "slug": row.Slug, "name": row.Name, "portalUrl": portal, "logoUrl": portal + "/api/v1/tenant/logo"})
	}
	var nextOffset *int
	if hasMore {
		next := offset + len(items)
		nextOffset = &next
	}
	Reply(c, 200, gin.H{"items": items, "hasMore": hasMore, "nextOffset": nextOffset})
}
