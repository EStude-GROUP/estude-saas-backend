package onlinesessions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service struct {
	Store *tenancy.Store
	Now   func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
func invalid(message string) error  { return &academic.Error{Status: 400, Message: message} }
func conflict(message string) error { return &academic.Error{Status: 409, Message: message} }

type Session struct {
	ID               uuid.UUID  `json:"id"`
	CourseOfferingID uuid.UUID  `json:"courseOfferingId"`
	OrganizerID      uuid.UUID  `json:"organizerId"`
	CreatedBy        uuid.UUID  `json:"createdBy"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	Platform         string     `json:"platform"`
	MeetingURL       string     `json:"meetingUrl,omitempty"`
	MeetingPasscode  string     `json:"meetingPasscode,omitempty"`
	StartsAt         time.Time  `json:"startsAt"`
	EndsAt           time.Time  `json:"endsAt"`
	Audience         string     `json:"audience"`
	Status           string     `json:"status"`
	Revision         int64      `json:"revision"`
	CancelReason     string     `json:"cancelReason"`
	CancelledBy      *uuid.UUID `json:"cancelledBy"`
	CancelledAt      *time.Time `json:"cancelledAt"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt" gorm:"autoUpdateTime:false"`
	DeletedAt        *time.Time `json:"-"`
	RequestKey       uuid.UUID  `json:"-"`
	RequestHash      string     `json:"-"`
}

func (Session) TableName() string { return "online_sessions" }

type Input struct {
	RequestKey      uuid.UUID   `json:"requestKey"`
	Revision        int64       `json:"revision"`
	OrganizerID     uuid.UUID   `json:"organizerId"`
	Title           string      `json:"title"`
	Description     string      `json:"description"`
	Platform        string      `json:"platform"`
	MeetingURL      string      `json:"meetingUrl"`
	StartsAt        time.Time   `json:"startsAt"`
	EndsAt          time.Time   `json:"endsAt"`
	Audience        string      `json:"audience"`
	Status          string      `json:"status"`
	StudentIDs      []uuid.UUID `json:"studentIds"`
	MeetingPasscode *string     `json:"meetingPasscode,omitempty"`
}
type Person struct {
	ID          uuid.UUID `json:"id"`
	FullName    string    `json:"fullName"`
	AccountName string    `json:"accountName"`
}
type View struct {
	ClassCode string `json:"classCode" gorm:"-"`
	Session
	CourseName    string      `json:"courseName" gorm:"-"`
	ClassID       uuid.UUID   `json:"classId" gorm:"-"`
	ClassName     string      `json:"className" gorm:"-"`
	SubjectName   string      `json:"subjectName" gorm:"-"`
	TermID        uuid.UUID   `json:"termId" gorm:"-"`
	OrganizerName string      `json:"organizerName" gorm:"-"`
	StudentIDs    []uuid.UUID `json:"studentIds" gorm:"-"`
	State         string      `json:"state" gorm:"-"`
	CanEdit       bool        `json:"canEdit" gorm:"-"`
	CanCancel     bool        `json:"canCancel" gorm:"-"`
	CanJoin       bool        `json:"canJoin" gorm:"-"`
	JoinOpensAt   time.Time   `json:"joinOpensAt" gorm:"-"`
	ServerNow     time.Time   `json:"serverNow" gorm:"-"`
}
type Audit struct {
	ID        uuid.UUID       `json:"id"`
	SessionID uuid.UUID       `json:"sessionId"`
	ActorID   uuid.UUID       `json:"actorId"`
	Revision  int64           `json:"revision"`
	Action    string          `json:"action"`
	Details   json.RawMessage `json:"details" gorm:"type:jsonb"`
	CreatedAt time.Time       `json:"createdAt"`
}

func (Audit) TableName() string { return "online_session_audits" }
func State(row Session, now time.Time) string {
	if row.Status != "SCHEDULED" {
		return row.Status
	}
	if !now.Before(row.EndsAt) {
		return "ENDED"
	}
	if !now.Before(row.StartsAt) {
		return "LIVE"
	}
	return "UPCOMING"
}
func Joinable(row Session, now time.Time) bool {
	return row.Status == "SCHEDULED" && row.DeletedAt == nil && !now.Before(row.StartsAt.Add(-15*time.Minute)) && now.Before(row.EndsAt)
}
func ValidateURL(platform, raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") || len(raw) > 2048 {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if platform == "MEET" {
		return host == "meet.google.com" && len(strings.Trim(u.Path, "/")) > 0
	}
	if platform == "ZOOM" {
		return (host == "zoom.us" || strings.HasSuffix(host, ".zoom.us") || host == "zoom.com" || strings.HasSuffix(host, ".zoom.com")) && strings.HasPrefix(u.Path, "/j/") && len(strings.TrimPrefix(u.Path, "/j/")) > 0
	}
	return false
}

func validPasscode(value string) bool {
	return len([]rune(value)) <= 128 && strings.IndexFunc(value, unicode.IsControl) < 0
}
func hash(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, write bool, permission string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		a, e := identity.AuthorizeTx(tx, p, permission)
		if e != nil {
			return e
		}
		if a.User.Role != "TEACHER" && a.User.Role != "ADMIN" && a.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		if e = academic.GateTx(tx, write); e != nil {
			return e
		}
		return fn(tx, a)
	})
}
