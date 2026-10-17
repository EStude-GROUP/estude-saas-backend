package identity

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// All identity writers take this tenant-local lock before checking the actor.
// It orders policy, credential and account changes, including session rotation.
func identityLock(tx *gorm.DB) error {
	return tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(current_setting('role') || ':identity',0))`).Error
}
func identityReadLock(tx *gorm.DB) error {
	return tx.Exec(`SELECT pg_advisory_xact_lock_shared(hashtextextended(current_setting('role') || ':identity',0))`).Error
}

func liveActor(tx *gorm.DB, p Principal, required string) (Principal, error) {
	return liveActorSetup(tx, p, required, false)
}
func liveActorSetup(tx *gorm.DB, p Principal, required string, allowSetup bool) (Principal, error) {
	var u User
	if err := tx.Where("id=? AND status='ACTIVE' AND deleted_at IS NULL", p.User.ID).Take(&u).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return p, ErrSession
		}
		return p, err
	}
	var n int64
	if err := tx.Model(&Session{}).Where("id=? AND user_id=? AND revoked_at IS NULL AND expires_at>now() AND portal=?", p.Session.ID, u.ID, strings.ToLower(u.Role)).Count(&n).Error; err != nil {
		return p, err
	}
	if n != 1 || u.Role != p.User.Role {
		return p, ErrSession
	}
	keys, err := permissions(tx, u)
	if err != nil {
		return p, err
	}
	p.User, p.Permissions = u, keys
	if u.RequiresFirstLoginSetup && !allowSetup || required != "" && !p.Can(required) {
		return p, ErrForbidden
	}
	return p, nil
}

type Group struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	DefaultFor  *string   `json:"defaultFor,omitempty"`
	Permissions []string  `json:"permissions" gorm:"-"`
}

func (Group) TableName() string { return "permission_groups" }

type History struct {
	At        time.Time `json:"at" gorm:"column:created_at"`
	ActorID   uuid.UUID `json:"actorId"`
	ActorName string    `json:"actorName"`
	Action    string    `json:"action"`
}
type Policy struct {
	Version     int                    `json:"version"`
	Groups      []Group                `json:"groups"`
	Assignments map[string][]uuid.UUID `json:"assignments"`
	History     []History              `json:"history"`
}
type Snapshot struct {
	Revision int64  `json:"revision"`
	Policy   Policy `json:"policy"`
}
type Effective struct {
	Permissions []string    `json:"permissions"`
	GroupIDs    []uuid.UUID `json:"groupIds"`
	Revision    int64       `json:"revision"`
}

func snapshot(tx *gorm.DB) (Snapshot, error) {
	p := Snapshot{Policy: Policy{Version: 1, Groups: []Group{}, Assignments: map[string][]uuid.UUID{}, History: []History{}}}
	if err := tx.Table("permission_policy_state").Select("revision").Where("id='current'").Scan(&p.Revision).Error; err != nil {
		return p, err
	}
	if err := tx.Order("name,id").Find(&p.Policy.Groups).Error; err != nil {
		return p, err
	}
	for i := range p.Policy.Groups {
		g := &p.Policy.Groups[i]
		g.Permissions = []string{}
		if err := tx.Table("group_permissions").Where("group_id=?", g.ID).Order("permission").Pluck("permission", &g.Permissions).Error; err != nil {
			return p, err
		}
	}
	var assigned []uuid.UUID
	if err := tx.Table("user_permission_assignments").Pluck("user_id", &assigned).Error; err != nil {
		return p, err
	}
	for _, id := range assigned {
		ids := []uuid.UUID{}
		if err := tx.Table("user_permission_groups").Where("user_id=?", id).Order("group_id").Pluck("group_id", &ids).Error; err != nil {
			return p, err
		}
		p.Policy.Assignments[id.String()] = ids
	}
	if err := tx.Table("permission_policy_audits").Order("revision DESC").Limit(100).Find(&p.Policy.History).Error; err != nil {
		return p, err
	}
	for i, j := 0, len(p.Policy.History)-1; i < j; i, j = i+1, j-1 {
		p.Policy.History[i], p.Policy.History[j] = p.Policy.History[j], p.Policy.History[i]
	}
	return p, nil
}
func resolvePolicy(p Policy, u User) Effective {
	e := Effective{Permissions: []string{}, GroupIDs: []uuid.UUID{}}
	ids, explicit := p.Assignments[u.ID.String()]
	keys := map[string]bool{}
	for _, g := range p.Groups {
		selected := !explicit && g.DefaultFor != nil && *g.DefaultFor == u.Role
		for _, id := range ids {
			selected = selected || id == g.ID
		}
		if selected {
			e.GroupIDs = append(e.GroupIDs, g.ID)
			for _, k := range g.Permissions {
				keys[k] = true
			}
		}
	}
	for k := range keys {
		e.Permissions = append(e.Permissions, k)
	}
	sort.Strings(e.Permissions)
	return e
}
func (s *Service) Policy(ctx context.Context, t tenancy.Tenant) (Snapshot, error) {
	var p Snapshot
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityReadLock(tx); err != nil {
			return err
		}
		var e error
		p, e = snapshot(tx)
		return e
	})
	return p, err
}
func (s *Service) Effective(ctx context.Context, t tenancy.Tenant, u User) (Effective, error) {
	p, err := s.Policy(ctx, t)
	e := resolvePolicy(p.Policy, u)
	e.Revision = p.Revision
	return e, err
}
func (s *Service) PermissionUsers(ctx context.Context, t tenancy.Tenant, search string) ([]map[string]any, error) {
	result := []map[string]any{}
	if len([]rune(search)) > 100 {
		return result, ErrInvalid
	}
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityReadLock(tx); err != nil {
			return err
		}
		p, err := snapshot(tx)
		if err != nil {
			return err
		}
		var users []User
		q := tx.Where("deleted_at IS NULL")
		if search = strings.TrimSpace(search); search != "" {
			q = q.Where("full_name ILIKE ? OR account_name ILIKE ?", "%"+escapeLike(search)+"%", "%"+escapeLike(search)+"%")
		}
		if err := q.Order("full_name,id").Limit(50).Find(&users).Error; err != nil {
			return err
		}
		for _, u := range users {
			e := resolvePolicy(p.Policy, u)
			_, custom := p.Policy.Assignments[u.ID.String()]
			result = append(result, map[string]any{"id": u.ID, "fullName": u.FullName, "accountName": u.AccountName, "role": u.Role, "status": u.Status, "permissions": e.Permissions, "groupIds": e.GroupIDs, "custom": custom})
		}
		return nil
	})
	return result, err
}

type PolicyChange struct {
	Snapshot
	AutomaticNotification struct {
		RecipientCount int  `json:"recipientCount"`
		Delivered      bool `json:"delivered"`
	} `json:"automaticNotification"`
}

func (s *Service) mutatePolicy(ctx context.Context, t tenancy.Tenant, actor Principal, revision int64, action string, change func(*gorm.DB, *Policy) error) (PolicyChange, error) {
	var result PolicyChange
	if revision < 0 {
		return result, ErrInvalid
	}
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityLock(tx); err != nil {
			return err
		}
		p, err := liveActor(tx, actor, "authorization.manage")
		if err != nil {
			return err
		}
		before, err := snapshot(tx)
		if err != nil {
			return err
		}
		if before.Revision != revision {
			return saas.ErrConflict
		}
		// Resolve the final policy from the database after normalized writes.
		if err := change(tx, &before.Policy); err != nil {
			return err
		}
		after, err := snapshot(tx)
		if err != nil {
			return err
		}
		if !contains(resolvePolicy(after.Policy, p.User).Permissions, "authorization.manage") {
			return ErrForbidden
		}
		if err := tx.Exec("UPDATE permission_policy_state SET revision=revision+1 WHERE id='current'").Error; err != nil {
			return err
		}
		b, _ := json.Marshal(before.Policy)
		a, _ := json.Marshal(after.Policy)
		if err := tx.Exec(`INSERT INTO permission_policy_audits(id,actor_id,actor_name,action,revision,before_state,after_state) VALUES(?,?,?,?,?,?::jsonb,?::jsonb)`, uuid.New(), p.User.ID, p.User.FullName, action, revision+1, string(b), string(a)).Error; err != nil {
			return err
		}
		var users []User
		if err := tx.Where("status='ACTIVE' AND deleted_at IS NULL AND id<>?", p.User.ID).Find(&users).Error; err != nil {
			return err
		}
		for _, u := range users {
			old, _ := json.Marshal(resolvePolicy(before.Policy, u))
			now, _ := json.Marshal(resolvePolicy(after.Policy, u))
			if string(old) != string(now) {
				if err := tx.Exec(`INSERT INTO notifications(id,recipient_id,kind,title,message) VALUES(?,?,'SYSTEM','Quyền truy cập đã thay đổi','Vui lòng tải lại trang để cập nhật quyền truy cập.')`, uuid.New(), u.ID).Error; err != nil {
					return err
				}
				result.AutomaticNotification.RecipientCount++
			}
		}
		result.Snapshot, err = snapshot(tx)
		result.AutomaticNotification.Delivered = true
		return err
	})
	return result, err
}

type SaveGroupInput struct {
	Revision    int64      `json:"revision"`
	ID          *uuid.UUID `json:"id"`
	Name        string     `json:"name"`
	Category    string     `json:"category"`
	Permissions []string   `json:"permissions"`
}

func validKeys() map[string]bool {
	var c struct {
		Features []struct {
			Key     string
			Actions []string
		}
	}
	_ = json.Unmarshal(Catalog, &c)
	m := map[string]bool{}
	for _, f := range c.Features {
		for _, a := range f.Actions {
			m[f.Key+"."+a] = true
		}
	}
	return m
}
func (s *Service) SaveGroup(ctx context.Context, t tenancy.Tenant, p Principal, in SaveGroupInput) (PolicyChange, error) {
	name, category := strings.TrimSpace(in.Name), strings.TrimSpace(in.Category)
	if len([]rune(name)) < 2 || len([]rune(name)) > 100 || len([]rune(category)) < 1 || len([]rune(category)) > 100 || in.Permissions == nil || len(in.Permissions) > 200 {
		return PolicyChange{}, ErrInvalid
	}
	keys, seen := validKeys(), map[string]bool{}
	for _, k := range in.Permissions {
		if !keys[k] || seen[k] {
			return PolicyChange{}, ErrInvalid
		}
		seen[k] = true
	}
	for k := range seen {
		parts := strings.Split(k, ".")
		read := parts[0] + ".read"
		if keys[read] {
			seen[read] = true
		}
	}
	return s.mutatePolicy(ctx, t, p, in.Revision, "Lưu nhóm: "+name, func(tx *gorm.DB, _ *Policy) error {
		id := uuid.New()
		if in.ID != nil {
			id = *in.ID
			var g Group
			if err := tx.Where("id=?", id).Take(&g).Error; err != nil {
				return err
			}
			if err := tx.Model(&g).Updates(map[string]any{"name": name, "category": category}).Error; err != nil {
				return err
			}
		} else {
			var n int64
			if err := tx.Model(&Group{}).Count(&n).Error; err != nil {
				return err
			}
			if n >= 200 {
				return ErrInvalid
			}
			if err := tx.Create(&Group{ID: id, Name: name, Category: category}).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("DELETE FROM group_permissions WHERE group_id=?", id).Error; err != nil {
			return err
		}
		for k := range seen {
			if err := tx.Exec("INSERT INTO group_permissions(group_id,permission) VALUES(?,?)", id, k).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
func (s *Service) RemoveGroup(ctx context.Context, t tenancy.Tenant, p Principal, id uuid.UUID, revision int64) (PolicyChange, error) {
	return s.mutatePolicy(ctx, t, p, revision, "Xóa nhóm: "+id.String(), func(tx *gorm.DB, _ *Policy) error {
		var g Group
		if err := tx.Where("id=?", id).Take(&g).Error; err != nil {
			return err
		}
		if g.DefaultFor != nil {
			return ErrInvalid
		}
		var n int64
		if err := tx.Table("user_permission_groups").Where("group_id=?", id).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return saas.ErrConflict
		}
		return tx.Delete(&g).Error
	})
}
func (s *Service) AssignGroups(ctx context.Context, t tenancy.Tenant, p Principal, id uuid.UUID, revision int64, ids *[]uuid.UUID) (PolicyChange, error) {
	if ids != nil && len(*ids) > 50 {
		return PolicyChange{}, ErrInvalid
	}
	return s.mutatePolicy(ctx, t, p, revision, "Gán nhóm: "+id.String(), func(tx *gorm.DB, _ *Policy) error {
		var u User
		if err := tx.Where("id=? AND deleted_at IS NULL", id).Take(&u).Error; err != nil {
			return err
		}
		if ids != nil {
			seen := map[uuid.UUID]bool{}
			for _, g := range *ids {
				if seen[g] {
					return ErrInvalid
				}
				seen[g] = true
				var n int64
				if err := tx.Model(&Group{}).Where("id=?", g).Count(&n).Error; err != nil {
					return err
				}
				if n != 1 {
					return ErrInvalid
				}
			}
		}
		if err := tx.Exec("DELETE FROM user_permission_assignments WHERE user_id=?", id).Error; err != nil {
			return err
		}
		if ids == nil {
			return nil
		}
		if err := tx.Exec("INSERT INTO user_permission_assignments(user_id,revision) VALUES(?,?)", id, revision+1).Error; err != nil {
			return err
		}
		for _, g := range *ids {
			if err := tx.Exec("INSERT INTO user_permission_groups(user_id,group_id) VALUES(?,?)", id, g).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
func contains(items []string, key string) bool {
	for _, k := range items {
		if k == key {
			return true
		}
	}
	return false
}
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
