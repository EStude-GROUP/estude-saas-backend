package identity

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Catalog is copied from the existing permission vocabulary; defaults are
// initial data, never an implicit role bypass in authorization middleware.
//
//go:embed catalog.json
var Catalog []byte

func Bootstrap(tx *gorm.DB, name, accountName, password string) error {
	hash, err := security.HashPassword(password)
	if err != nil {
		return err
	}
	return BootstrapHashed(tx, name, accountName, hash)
}

// BootstrapHashed is a module port for the privileged provisioning worker. The
// hash is produced server-side; HTTP never accepts a pre-hashed credential.
func BootstrapHashed(tx *gorm.DB, name, accountName, hash string) error {
	if !regexp.MustCompile(`^\$argon2id\$v=19\$m=65536,t=3,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$`).MatchString(hash) {
		return ErrInvalid
	}
	var catalog struct {
		DefaultGroups []struct {
			Name, DefaultFor string
			Permissions      []string
		}
	}
	if err := json.Unmarshal(Catalog, &catalog); err != nil {
		return err
	}
	for _, group := range catalog.DefaultGroups {
		id := uuid.New()
		if err := tx.Exec(`INSERT INTO permission_groups (id, name, default_for) VALUES (?, ?, ?)`, id, group.Name, group.DefaultFor).Error; err != nil {
			return err
		}
		for _, permission := range group.Permissions {
			if err := tx.Exec(`INSERT INTO group_permissions (group_id, permission) VALUES (?, ?)`, id, permission).Error; err != nil {
				return err
			}
		}
	}
	_, err := createUserHashed(tx, name, accountName, hash, "ADMIN")
	return err
}

// CreateUser is a provisioning/CLI application operation. HTTP account management
// will be ported with its default-password, OTP and audit rules as one module.
func CreateUser(tx *gorm.DB, name, accountName, password, role string) (User, error) {
	hash, err := security.HashPassword(password)
	if err != nil {
		return User{}, err
	}
	return createUserHashed(tx, name, accountName, hash, role)
}

func createUserHashed(tx *gorm.DB, name, accountName, hash, role string) (User, error) {
	var user User
	name, accountName = strings.TrimSpace(name), strings.ToLower(strings.TrimSpace(accountName))
	if len([]rune(name)) < 2 || len([]rune(name)) > 150 || !accountPattern.MatchString(accountName) || PortalRole(strings.ToLower(role)) != role {
		return user, ErrInvalid
	}
	user = User{ID: uuid.New(), FullName: name, AccountName: accountName, PasswordHash: hash, Role: role, Status: "ACTIVE", AssignedClasses: []any{}}
	if createRole(role) {
		if err := initialPasswordPolicy(tx, &user); err != nil {
			return user, err
		}
	}
	user.Keyword = searchKeyword(name, accountName)
	if err := tx.Create(&user).Error; err != nil {
		return user, err
	}
	return user, jobs.Emit(tx, UserCreated, user.ID, UserCreatedPayload{UserID: user.ID})
}

func permissions(tx *gorm.DB, user User) ([]string, error) {
	keys := []string{}
	err := tx.Raw(`SELECT DISTINCT gp.permission FROM group_permissions gp JOIN permission_groups pg ON pg.id = gp.group_id
		WHERE (EXISTS (SELECT 1 FROM user_permission_assignments a WHERE a.user_id = ?)
		 AND EXISTS (SELECT 1 FROM user_permission_groups ug WHERE ug.user_id = ? AND ug.group_id = pg.id))
		 OR (NOT EXISTS (SELECT 1 FROM user_permission_assignments a WHERE a.user_id = ?) AND pg.default_for = ?)
		ORDER BY gp.permission`, user.ID, user.ID, user.ID, user.Role).Scan(&keys).Error
	return keys, err
}
