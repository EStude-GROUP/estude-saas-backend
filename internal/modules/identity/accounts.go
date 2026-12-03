package identity

import (
	"context"
	"encoding/json"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func audit(tx *gorm.DB, actor, target uuid.UUID, action string) error {
	return tx.Exec(`INSERT INTO identity_audits(id,actor_id,target_id,action) VALUES(?,?,?,?)`, uuid.New(), actor, target, action).Error
}
func stamp(p Principal) map[string]any {
	return map[string]any{"updated_by_id": p.User.ID, "updated_by_account_name": p.User.AccountName, "updated_by_at": time.Now().UTC(), "updated_at": time.Now().UTC()}
}
func revokeAll(tx *gorm.DB, id uuid.UUID) error {
	return tx.Model(&Session{}).Where("user_id=? AND revoked_at IS NULL", id).Update("revoked_at", time.Now().UTC()).Error
}
func validStatus(v string) bool {
	return contains([]string{"ACTIVE", "PENDING", "INACTIVE", "LOCKED"}, v)
}
func createRole(v string) bool { return contains([]string{"TEACHER", "STUDENT", "PARENT"}, v) }
func protectTarget(tx *gorm.DB, p Principal, u User) error {
	if p.Can("authorization.manage") {
		return nil
	}
	keys, err := permissions(tx, u)
	if err != nil {
		return err
	}
	if contains(keys, "authorization.manage") {
		return ErrForbidden
	}
	return nil
}
func protectRole(tx *gorm.DB, p Principal, role string) error {
	return protectTarget(tx, p, User{Role: role})
}

type DefaultSettings struct {
	ID                           string     `json:"-"`
	TeacherDefaultPasswordHash   *string    `json:"-"`
	StudentDefaultPasswordHash   *string    `json:"-"`
	ParentDefaultPasswordHash    *string    `json:"-"`
	TeacherConfigured            bool       `json:"teacherConfigured" gorm:"-"`
	StudentConfigured            bool       `json:"studentConfigured" gorm:"-"`
	ParentConfigured             bool       `json:"parentConfigured" gorm:"-"`
	TeacherRequirePasswordChange bool       `json:"teacherRequirePasswordChange"`
	StudentRequirePasswordChange bool       `json:"studentRequirePasswordChange"`
	UpdatedAt                    *time.Time `json:"updatedAt"`
}

func (DefaultSettings) TableName() string { return "system_account_settings" }
func settings(tx *gorm.DB) (DefaultSettings, error) {
	var x DefaultSettings
	err := tx.Where("id='default'").Take(&x).Error
	x.TeacherConfigured = x.TeacherDefaultPasswordHash != nil
	x.StudentConfigured = x.StudentDefaultPasswordHash != nil
	x.ParentConfigured = x.ParentDefaultPasswordHash != nil
	return x, err
}
func (s *Service) DefaultSettings(ctx context.Context, t tenancy.Tenant, p Principal, patch map[string]string) (DefaultSettings, error) {
	var out DefaultSettings
	changes := map[string]any{}
	for k, v := range patch {
		if column, ok := map[string]string{"teacherRequirePasswordChange": "teacher_require_password_change", "studentRequirePasswordChange": "student_require_password_change"}[k]; ok {
			if v != "true" && v != "false" {
				return out, ErrInvalid
			}
			changes[column], _ = strconv.ParseBool(v)
			continue
		}
		column, ok := map[string]string{"teacherDefaultPassword": "teacher_default_password_hash", "studentDefaultPassword": "student_default_password_hash", "parentDefaultPassword": "parent_default_password_hash"}[k]
		if !ok || !security.ValidDefaultPassword(v) {
			return out, ErrInvalid
		}
		hash, err := security.HashDefaultPassword(v)
		if err != nil {
			return out, err
		}
		changes[column] = hash
	}
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		required := "password_settings.read"
		if patch != nil {
			required = "password_settings.update"
			if err := identityLock(tx); err != nil {
				return err
			}
		}
		actor, err := liveActor(tx, p, required)
		if err != nil {
			return err
		}
		if patch != nil {
			if len(changes) == 0 {
				return ErrInvalid
			}
			changes["updated_by_id"] = actor.User.ID
			changes["updated_at"] = time.Now().UTC()
			if err := tx.Model(&DefaultSettings{}).Where("id='default'").Updates(changes).Error; err != nil {
				return err
			}
			// Apply the policy to accounts that have not completed their initial
			// password change. Completed accounts keep their chosen credentials.
			for column, role := range map[string]string{"teacher_require_password_change": "TEACHER", "student_require_password_change": "STUDENT"} {
				if required, ok := changes[column]; ok {
					if err := tx.Model(&User{}).Where("role=? AND first_login_completed_at IS NULL AND deleted_at IS NULL", role).Update("must_change_password", required).Error; err != nil {
						return err
					}
				}
			}
			if err := audit(tx, actor.User.ID, actor.User.ID, "DEFAULT_PASSWORD_SETTINGS_UPDATED"); err != nil {
				return err
			}
		}
		out, err = settings(tx)
		return err
	})
	return out, err
}

type CreateInput struct {
	FullName    string `json:"fullName"`
	AccountName string `json:"accountName"`
	Role        string `json:"role"`
	Status      string `json:"status"`
}

func preparedUser(in CreateInput, hash string) (User, error) {
	in.FullName = strings.TrimSpace(in.FullName)
	in.AccountName = strings.ToLower(strings.TrimSpace(in.AccountName))
	if in.Status == "" {
		in.Status = "ACTIVE"
	}
	if len([]rune(in.FullName)) < 2 || len([]rune(in.FullName)) > 150 || !accountPattern.MatchString(in.AccountName) || !createRole(in.Role) || !validStatus(in.Status) {
		return User{}, ErrInvalid
	}
	return User{ID: uuid.New(), FullName: in.FullName, AccountName: in.AccountName, Role: in.Role, Status: in.Status, PasswordHash: hash, AssignedClasses: []any{}, Keyword: searchKeyword(in.FullName, in.AccountName)}, nil
}

func (x DefaultSettings) requiresPasswordChange(role string) bool {
	return role == "TEACHER" && x.TeacherRequirePasswordChange || role == "STUDENT" && x.StudentRequirePasswordChange
}

func initialPasswordPolicy(tx *gorm.DB, u *User) error {
	x, err := settings(tx)
	if err != nil {
		return err
	}
	u.MustChangePassword = x.requiresPasswordChange(u.Role)
	u.RequiresFirstLoginSetup = u.MustChangePassword
	return nil
}
func defaultHash(tx *gorm.DB, role string) (string, error) {
	x, err := settings(tx)
	if err != nil {
		return "", err
	}
	var hash *string
	switch role {
	case "TEACHER":
		hash = x.TeacherDefaultPasswordHash
	case "STUDENT":
		hash = x.StudentDefaultPasswordHash
	case "PARENT":
		hash = x.ParentDefaultPasswordHash
	}
	if hash == nil {
		return "", ErrDefaultPassword
	}
	return *hash, nil
}
func insertAccount(tx *gorm.DB, p Principal, u *User) error {
	if err := initialPasswordPolicy(tx, u); err != nil {
		return err
	}
	u.UpdatedByID = &p.User.ID
	u.UpdatedByAccountName = &p.User.AccountName
	u.UpdatedByFullName = &p.User.FullName
	u.UpdatedByAvatarURL = p.User.AvatarURL
	now := time.Now().UTC()
	u.UpdatedByAt = &now
	if err := tx.Create(u).Error; err != nil {
		return err
	}
	if err := audit(tx, p.User.ID, u.ID, "ACCOUNT_CREATED"); err != nil {
		return err
	}
	return jobs.Emit(tx, UserCreated, u.ID, UserCreatedPayload{UserID: u.ID})
}
func (s *Service) CreateAccount(ctx context.Context, t tenancy.Tenant, p Principal, in CreateInput) (User, error) {
	u, err := preparedUser(in, "")
	if err != nil {
		return u, err
	}
	err = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		actor, err := liveActor(tx, p, "accounts.create")
		if err != nil {
			return err
		}
		if err := protectRole(tx, actor, in.Role); err != nil {
			return err
		}
		u.PasswordHash, err = defaultHash(tx, in.Role)
		if err != nil {
			return err
		}
		return insertAccount(tx, actor, &u)
	})
	return u, err
}

type UserFilter struct {
	Page, Limit                       int
	Search, Role, ExcludeRole, Status string
	CreatedFrom, CreatedTo            *time.Time
}
type UsersPage struct {
	Items []User `json:"items"`
	Meta  struct {
		Page       int   `json:"page"`
		Limit      int   `json:"limit"`
		Total      int64 `json:"total"`
		TotalPages int64 `json:"totalPages"`
	} `json:"meta"`
}

func (f UserFilter) Valid() bool {
	return f.Page >= 1 && f.Page <= 1000000 && f.Limit >= 1 && f.Limit <= 100 && len([]rune(f.Search)) <= 100 && (f.Role == "" || PortalRole(strings.ToLower(f.Role)) == f.Role) && (f.ExcludeRole == "" || PortalRole(strings.ToLower(f.ExcludeRole)) == f.ExcludeRole) && (f.Status == "" || validStatus(f.Status)) && (f.CreatedFrom == nil || f.CreatedTo == nil || !f.CreatedFrom.After(*f.CreatedTo))
}
func filtered(tx *gorm.DB, f UserFilter) *gorm.DB {
	q := tx.Model(&User{}).Where("deleted_at IS NULL")
	if search := strings.TrimSpace(f.Search); search != "" {
		v := "%" + escapeLike(search) + "%"
		if keyword := searchKeyword(search); keyword != "" {
			q = q.Where("keyword LIKE ? OR full_name ILIKE ? OR account_name ILIKE ? OR email ILIKE ? OR phone_number ILIKE ?", "%"+escapeLike(keyword)+"%", v, v, v, v)
		} else {
			q = q.Where("full_name ILIKE ? OR account_name ILIKE ? OR email ILIKE ? OR phone_number ILIKE ?", v, v, v, v)
		}
	}
	if f.Role != "" {
		q = q.Where("role=?", f.Role)
	}
	if f.ExcludeRole != "" {
		q = q.Where("role<>?", f.ExcludeRole)
	}
	if f.Status != "" {
		q = q.Where("status=?", f.Status)
	}
	if f.CreatedFrom != nil {
		q = q.Where("created_at>=?", *f.CreatedFrom)
	}
	if f.CreatedTo != nil {
		q = q.Where("created_at<=?", *f.CreatedTo)
	}
	return q
}
func (s *Service) ListUsers(ctx context.Context, t tenancy.Tenant, f UserFilter) (UsersPage, error) {
	out := UsersPage{Items: []User{}}
	if !f.Valid() {
		return out, ErrInvalid
	}
	out.Meta.Page = f.Page
	out.Meta.Limit = f.Limit
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := filtered(tx, f).Count(&out.Meta.Total).Error; err != nil {
			return err
		}
		out.Meta.TotalPages = (out.Meta.Total + int64(f.Limit) - 1) / int64(f.Limit)
		if err := filtered(tx, f).Order("created_at DESC,id").Offset((f.Page - 1) * f.Limit).Limit(f.Limit).Find(&out.Items).Error; err != nil {
			return err
		}
		users := make([]*User, 0, len(out.Items))
		for i := range out.Items {
			users = append(users, &out.Items[i])
		}
		return s.hydrate(tx, users...)
	})
	return out, err
}
func (s *Service) GetUser(ctx context.Context, t tenancy.Tenant, id uuid.UUID) (User, error) {
	var u User
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := tx.Where("id=? AND deleted_at IS NULL", id).Take(&u).Error; err != nil {
			return err
		}
		return s.hydrate(tx, &u)
	})
	return u, err
}

var phonePattern = regexp.MustCompile(`^\+?[0-9 .()-]{8,20}$`)

func normalizedEmail(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	a, err := mail.ParseAddress(v)
	return v, err == nil && a.Address == v && len(v) <= 254 && !strings.ContainsAny(v, "\r\n")
}
func profileChanges(patch map[string]json.RawMessage, self bool) (map[string]any, error) {
	columns := map[string]string{"fullName": "full_name", "accountName": "account_name", "avatarUrl": "avatar_url", "phoneNumber": "phone_number", "email": "email", "gender": "gender", "birthday": "birthday", "provinceCity": "province_city", "wardCommune": "ward_commune", "specificAddress": "specific_address"}
	changes := map[string]any{}
	for key, raw := range patch {
		column, ok := columns[key]
		if !ok || self && key != "email" && key != "phoneNumber" {
			return nil, ErrInvalid
		}
		if string(raw) == "null" {
			if key == "fullName" || key == "accountName" {
				return nil, ErrInvalid
			}
			changes[column] = nil
			continue
		}
		var v string
		if json.Unmarshal(raw, &v) != nil {
			return nil, ErrInvalid
		}
		v = strings.TrimSpace(v)
		if v == "" && key != "fullName" && key != "accountName" {
			changes[column] = nil
			continue
		}
		switch key {
		case "fullName":
			if len([]rune(v)) < 2 || len([]rune(v)) > 150 {
				return nil, ErrInvalid
			}
		case "accountName":
			v = strings.ToLower(v)
			if !accountPattern.MatchString(v) {
				return nil, ErrInvalid
			}
		case "provinceCity", "wardCommune", "specificAddress":
			if len([]rune(v)) > 500 {
				return nil, ErrInvalid
			}
		case "email":
			var valid bool
			v, valid = normalizedEmail(v)
			if !valid {
				return nil, ErrInvalid
			}
		case "phoneNumber":
			if !phonePattern.MatchString(v) {
				return nil, ErrInvalid
			}
		case "gender":
			if v != "M" && v != "F" {
				return nil, ErrInvalid
			}
		case "birthday":
			d, err := parseDate(v)
			if err != nil {
				return nil, ErrInvalid
			}
			changes[column] = d
			continue
		case "avatarUrl":
			u, err := url.Parse(v)
			if err != nil || len(v) > 2048 || u.User != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
				return nil, ErrInvalid
			}
		}
		changes[column] = v
	}
	return changes, nil
}
func parseDate(v string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02", time.RFC3339, "02/01/2006", "2/1/2006"} {
		if d, err := time.Parse(layout, v); err == nil {
			return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), nil
		}
	}
	return time.Time{}, ErrInvalid
}
func (s *Service) UpdateAccount(ctx context.Context, t tenancy.Tenant, p Principal, id uuid.UUID, kind string, patch map[string]json.RawMessage) (User, error) {
	var out User
	self := kind == "profile"
	changes := map[string]any{}
	required := "accounts.update"
	if self {
		if id != p.User.ID {
			return out, ErrForbidden
		}
		required = ""
	}
	if kind == "profile" || kind == "profile_admin" {
		var err error
		changes, err = profileChanges(patch, self)
		if err != nil {
			return out, err
		}
	} else {
		if len(patch) != 1 {
			return out, ErrInvalid
		}
		raw, ok := patch[kind]
		var v string
		if !ok || json.Unmarshal(raw, &v) != nil {
			return out, ErrInvalid
		}
		if kind == "status" {
			required = "accounts.status"
			if !validStatus(v) {
				return out, ErrInvalid
			}
		} else if kind == "role" {
			required = "authorization.manage"
			if PortalRole(strings.ToLower(v)) != v {
				return out, ErrInvalid
			}
		} else {
			return out, ErrInvalid
		}
		changes[kind] = v
	}
	if len(changes) == 0 {
		return out, ErrInvalid
	}
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		actor, err := liveActor(tx, p, required)
		if err != nil {
			return err
		}
		if err := tx.Where("id=? AND deleted_at IS NULL", id).Take(&out).Error; err != nil {
			return err
		}
		if !self {
			if err := protectTarget(tx, actor, out); err != nil {
				return err
			}
		}
		if id == actor.User.ID {
			if v, ok := changes["status"]; ok && v != "ACTIVE" {
				return ErrForbidden
			}
			if v, ok := changes["role"]; ok && actor.User.Role == "ADMIN" && v != "ADMIN" {
				return ErrForbidden
			}
		}
		if v, ok := changes["role"]; ok {
			if err := protectRole(tx, actor, v.(string)); err != nil {
				return err
			}
			if v != out.Role {
				cfg, err := settings(tx)
				if err != nil {
					return err
				}
				changes["must_change_password"] = cfg.requiresPasswordChange(v.(string))
				changes["first_login_completed_at"] = nil
			}
		}
		if v, ok := changes["email"]; ok {
			previous := ""
			if out.Email != nil {
				previous = *out.Email
			}
			if v != previous {
				changes["email_verified_at"] = nil
			}
		}
		oldAvatar := out.AvatarObjectID
		if _, ok := changes["avatar_url"]; ok {
			changes["avatar_object_id"] = nil
		}
		for k, v := range stamp(actor) {
			changes[k] = v
		}
		name, account := out.FullName, out.AccountName
		if v, ok := changes["full_name"]; ok {
			name = v.(string)
		}
		if v, ok := changes["account_name"]; ok {
			account = v.(string)
		}
		changes["keyword"] = searchKeyword(name, account)
		if err := tx.Model(&out).Updates(changes).Error; err != nil {
			return err
		}
		if _, ok := changes["avatar_url"]; ok && oldAvatar != nil {
			if err := storage.RetireAvatar(tx, *oldAvatar); err != nil {
				return err
			}
		}
		if kind == "status" || kind == "role" {
			if id == actor.User.ID && actor.Can("authorization.manage") {
				keys, err := permissions(tx, out)
				if err != nil {
					return err
				}
				if !contains(keys, "authorization.manage") {
					return ErrForbidden
				}
			}
			if err := revokeAll(tx, id); err != nil {
				return err
			}
		}
		if err := audit(tx, actor.User.ID, id, "ACCOUNT_"+strings.ToUpper(kind)+"_UPDATED"); err != nil {
			return err
		}
		if err := tx.Where("id=?", id).Take(&out).Error; err != nil {
			return err
		}
		return s.hydrate(tx, &out)
	})
	return out, err
}

func (s *Service) ChangePassword(ctx context.Context, t tenancy.Tenant, p Principal, current, newPassword, confirm string) error {
	if newPassword != confirm || !security.ValidPassword(newPassword) || len(current) > 128 {
		return ErrInvalid
	}
	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return err
	}
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		actor, err := liveActor(tx, p, "")
		if err != nil {
			return err
		}
		if !security.VerifyPassword(actor.User.PasswordHash, current) || security.VerifyPassword(actor.User.PasswordHash, newPassword) {
			return ErrInvalid
		}
		now := time.Now().UTC()
		if err := tx.Model(&User{}).Where("id=?", actor.User.ID).Updates(map[string]any{"password_hash": hash, "must_change_password": false, "password_reset_required": false, "first_login_completed_at": now, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := revokeAll(tx, actor.User.ID); err != nil {
			return err
		}
		return audit(tx, actor.User.ID, actor.User.ID, "PASSWORD_CHANGED")
	})
}
