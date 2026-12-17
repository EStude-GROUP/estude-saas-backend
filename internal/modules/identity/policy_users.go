package identity

import (
	"context"

	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type PermissionUserFilter struct {
	UserFilter
	Assignment string
	GroupID    string
}

type PermissionUsersPage struct {
	Items []map[string]any `json:"items"`
	Meta  struct {
		Page       int   `json:"page"`
		Limit      int   `json:"limit"`
		Total      int64 `json:"total"`
		TotalPages int64 `json:"totalPages"`
	} `json:"meta"`
}

func (s *Service) ListPermissionUsers(ctx context.Context, t tenancy.Tenant, f PermissionUserFilter) (PermissionUsersPage, error) {
	out := PermissionUsersPage{Items: []map[string]any{}}
	if !f.UserFilter.Valid() || (f.Assignment != "" && f.Assignment != "default" && f.Assignment != "custom") {
		return out, ErrInvalid
	}
	if f.GroupID != "" {
		if _, err := uuid.Parse(f.GroupID); err != nil {
			return out, ErrInvalid
		}
	}
	out.Meta.Page, out.Meta.Limit = f.Page, f.Limit
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := identityReadLock(tx); err != nil {
			return err
		}
		p, err := snapshot(tx)
		if err != nil {
			return err
		}
		query := func() *gorm.DB {
			q := filtered(tx, f.UserFilter)
			const assigned = "EXISTS (SELECT 1 FROM user_permission_assignments a WHERE a.user_id = users.id)"
			if f.Assignment == "custom" {
				q = q.Where(assigned)
			} else if f.Assignment == "default" {
				q = q.Where("NOT " + assigned)
			}
			if f.GroupID != "" {
				q = q.Where("(EXISTS (SELECT 1 FROM user_permission_groups ug WHERE ug.user_id = users.id AND ug.group_id = ?) OR (NOT "+assigned+" AND EXISTS (SELECT 1 FROM permission_groups g WHERE g.id = ? AND g.default_for = users.role)))", f.GroupID, f.GroupID)
			}
			return q
		}
		if err := query().Count(&out.Meta.Total).Error; err != nil {
			return err
		}
		out.Meta.TotalPages = (out.Meta.Total + int64(f.Limit) - 1) / int64(f.Limit)
		var users []User
		if err := query().Order("full_name,id").Offset((f.Page - 1) * f.Limit).Limit(f.Limit).Find(&users).Error; err != nil {
			return err
		}
		for _, u := range users {
			e := resolvePolicy(p.Policy, u)
			_, custom := p.Policy.Assignments[u.ID.String()]
			out.Items = append(out.Items, map[string]any{"id": u.ID, "fullName": u.FullName, "accountName": u.AccountName, "role": u.Role, "status": u.Status, "permissions": e.Permissions, "groupIds": e.GroupIDs, "custom": custom})
		}
		return nil
	})
	return out, err
}
