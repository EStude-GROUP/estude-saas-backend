package identity

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
)

var (
	ErrCredentials        = errors.New("Tên tài khoản hoặc mật khẩu không chính xác")
	ErrSession            = errors.New("Phiên đăng nhập không hợp lệ hoặc đã bị thu hồi")
	ErrForbidden          = errors.New("Bạn chưa được cấp quyền thực hiện thao tác này")
	ErrAdminPasswordReset = errors.New("Để đặt lại mật khẩu quản trị trường, vui lòng liên hệ quản trị viên SaaS")
	ErrInvalid            = errors.New("Dữ liệu không hợp lệ")
	ErrDefaultPassword    = errors.New("Cần cấu hình mật khẩu mặc định cho loại tài khoản này")
	ErrOTP                = errors.New("Mã xác thực không hợp lệ hoặc đã hết hạn")
	ErrOTPThrottled       = errors.New("Vui lòng chờ trước khi yêu cầu mã xác thực mới")
	ErrMailUnavailable    = errors.New("Dịch vụ gửi mã xác thực chưa được cấu hình")
	ErrStorageUnavailable = errors.New("Dịch vụ lưu ảnh chưa được cấu hình")
	accountPattern        = regexp.MustCompile(`^[a-z0-9._-]{3,50}$`)
)

type User struct {
	ID                      uuid.UUID  `json:"id"`
	FullName                string     `json:"fullName"`
	AccountName             string     `json:"accountName"`
	PasswordHash            string     `json:"-"`
	Role                    string     `json:"role"`
	Status                  string     `json:"status"`
	Email                   *string    `json:"email"`
	AvatarURL               *string    `json:"avatarUrl"`
	PhoneNumber             *string    `json:"phoneNumber"`
	Gender                  *string    `json:"gender"`
	Birthday                *time.Time `json:"birthday"`
	ProvinceCity            *string    `json:"provinceCity"`
	WardCommune             *string    `json:"wardCommune"`
	SpecificAddress         *string    `json:"specificAddress"`
	Cccd                    *string    `json:"cccd"`
	Degree                  *string    `json:"degree"`
	IssueDate               *time.Time `json:"issueDate"`
	JoinDate                *time.Time `json:"joinDate"`
	Course                  *string    `json:"course"`
	Grade                   *string    `json:"grade"`
	Keyword                 string     `json:"keyword"`
	AvatarObjectID          *uuid.UUID `json:"-"`
	PasswordResetRequired   bool       `json:"-"`
	MustChangePassword      bool       `json:"-"`
	RequiresFirstLoginSetup bool       `json:"requiresFirstLoginSetup" gorm:"-"`
	EmailVerifiedAt         *time.Time `json:"emailVerifiedAt"`
	FirstLoginCompletedAt   *time.Time `json:"-"`
	UpdatedByID             *uuid.UUID `json:"updatedById"`
	UpdatedByAccountName    *string    `json:"updatedByAccountName"`
	UpdatedByAt             *time.Time `json:"updatedByAt"`
	AssignedClass           any        `json:"assignedClass" gorm:"-"`
	AssignedClasses         []any      `json:"assignedClasses" gorm:"-"`
	UpdatedByFullName       *string    `json:"updatedByFullName" gorm:"-"`
	UpdatedByAvatarURL      *string    `json:"updatedByAvatarUrl" gorm:"-"`
	LastLoginAt             *time.Time `json:"lastLoginAt"`
	DeletedAt               *time.Time `json:"-"`
	CreatedAt               time.Time  `json:"createdAt"`
	UpdatedAt               time.Time  `json:"updatedAt"`
}

func (u *User) AfterFind(*gorm.DB) error {
	u.RequiresFirstLoginSetup = requiresAccountSetup(*u)
	u.AssignedClasses = []any{}
	return nil
}

func requiresAccountSetup(u User) bool {
	return requiresFirstLogin(u.Role, u.MustChangePassword) || createRole(u.Role) && u.PasswordResetRequired
}

func requiresFirstLogin(role string, mustChange bool) bool {
	return (role == "TEACHER" || role == "STUDENT") && mustChange
}
func searchKeyword(values ...string) string {
	value := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		r = unicode.ToLower(r)
		if r == 'đ' {
			return 'd'
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return ' '
	}, norm.NFD.String(strings.Join(values, " ")))
	return strings.Join(strings.Fields(value), " ")
}
func hydrateActors(tx *gorm.DB, users ...*User) error {
	ids := []uuid.UUID{}
	for _, u := range users {
		if u.UpdatedByID != nil {
			ids = append(ids, *u.UpdatedByID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var actors []struct {
		ID        uuid.UUID
		FullName  string
		AvatarURL *string
	}
	if err := tx.Table("users").Select("id,full_name,avatar_url").Where("id IN ?", ids).Find(&actors).Error; err != nil {
		return err
	}
	for _, u := range users {
		for _, actor := range actors {
			if u.UpdatedByID != nil && *u.UpdatedByID == actor.ID {
				name := actor.FullName
				u.UpdatedByFullName = &name
				u.UpdatedByAvatarURL = actor.AvatarURL
				break
			}
		}
	}
	return nil
}
func (User) TableName() string { return "users" }

type Session struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"-"`
	Portal     string     `json:"portal"`
	TokenHash  string     `json:"-"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	RevokedAt  *time.Time `json:"revokedAt"`
	UserAgent  string     `json:"userAgent"`
	IPAddress  string     `json:"ipAddress"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt time.Time  `json:"lastUsedAt"`
}

func (Session) TableName() string { return "refresh_sessions" }

type Principal struct {
	User        User
	Session     Session
	Permissions []string
}
type LoginResult struct {
	AccessToken      string    `json:"accessToken"`
	User             User      `json:"user"`
	RefreshToken     string    `json:"-"`
	RefreshExpiresAt time.Time `json:"-"`
}

func PortalRole(portal string) string {
	switch portal {
	case "admin":
		return "ADMIN"
	case "teacher":
		return "TEACHER"
	case "student":
		return "STUDENT"
	case "parent":
		return "PARENT"
	}
	return ""
}
func (p Principal) Can(permission string) bool {
	for _, key := range p.Permissions {
		if key == permission {
			return true
		}
	}
	return false
}
