package calendar

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/attendance"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"gorm.io/gorm"
	"sort"
	"time"
)

type Source func(*gorm.DB, identity.Principal, time.Time, time.Time) ([]academic.CalendarEvent, error)
type Service struct {
	Store   *tenancy.Store
	Sources []Source
}

func Range(from, to string) (time.Time, time.Time, error) {
	a, e := attendance.Day(from)
	if e != nil {
		return a, a, e
	}
	b, e := attendance.Day(to)
	if e != nil {
		return a, b, e
	}
	days := int(b.Sub(a).Hours()/24) + 1
	if days < 1 || days > 62 {
		return a, b, &academic.Error{Status: 400, Message: "Khoảng lịch phải từ 1 đến 62 ngày"}
	}
	return a.UTC(), b.AddDate(0, 0, 1).UTC(), nil
}
func (s *Service) Student(ctx context.Context, t tenancy.Tenant, p identity.Principal, from, to string) (map[string]any, error) {
	a, b, e := Range(from, to)
	if e != nil {
		return nil, e
	}
	events := []academic.CalendarEvent{}
	var revision int64
	e = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		p, e := identity.AuthorizeTx(tx, p, "learning.read")
		if e != nil {
			return e
		}
		if p.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = content.GateTx(tx, false); e != nil {
			return e
		}
		revision, e = academic.CalendarRevisionTx(tx)
		if e != nil {
			return e
		}
		for _, src := range s.Sources {
			if e := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; e != nil {
				return e
			}
			v, e := src(tx, p, a, b)
			if e != nil {
				return e
			}
			events = append(events, v...)
		}
		return nil
	})
	sort.Slice(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if !a.StartAt.Equal(b.StartAt) {
			return a.StartAt.Before(b.StartAt)
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.SourceID.String() < b.SourceID.String()
	})
	return map[string]any{"academicRevision": revision, "from": from, "to": to, "timeZone": "Asia/Ho_Chi_Minh", "serverNow": time.Now().UTC(), "events": events}, e
}
