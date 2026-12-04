package identity

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxBulkAccounts = 100

type BulkAccountInput struct {
	IDs []uuid.UUID `json:"ids"`
	// Action is "status" or "password".
	Action             string `json:"action"`
	Status             string `json:"status"`
	NewPassword        string `json:"newPassword"`
	ConfirmNewPassword string `json:"confirmNewPassword"`
}

type BulkAccountIssue struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Message string    `json:"message"`
}

type BulkAccountResult struct {
	ChangedCount int                `json:"changedCount"`
	Errors       []BulkAccountIssue `json:"errors"`
}

// BulkAccounts applies the single-account operation to each selected account,
// so every permission and protection rule is the same. Each account commits on
// its own; the ones that are refused are reported.
func (s *Service) BulkAccounts(ctx context.Context, t tenancy.Tenant, p Principal, in BulkAccountInput) (BulkAccountResult, error) {
	out := BulkAccountResult{Errors: []BulkAccountIssue{}}
	ids, seen := []uuid.UUID{}, map[uuid.UUID]bool{}
	for _, id := range in.IDs {
		if id != uuid.Nil && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > maxBulkAccounts {
		return out, ErrInvalid
	}
	switch in.Action {
	case "status":
		if !p.Can("accounts.status") {
			return out, ErrForbidden
		}
		if !validStatus(in.Status) {
			return out, ErrInvalid
		}
	case "password":
		if !p.Can("accounts.reset_password") || p.User.Role != "ADMIN" {
			return out, ErrForbidden
		}
		if in.NewPassword != in.ConfirmNewPassword || !security.ValidPassword(in.NewPassword) {
			return out, ErrInvalid
		}
	default:
		return out, ErrInvalid
	}
	for _, id := range ids {
		var err error
		if in.Action == "status" {
			raw, _ := json.Marshal(in.Status)
			_, err = s.UpdateAccount(ctx, t, p, id, "status", map[string]json.RawMessage{"status": raw})
		} else {
			err = s.ResetAccountPassword(ctx, t, p, id, ResetAccountPasswordInput{NewPassword: in.NewPassword, ConfirmNewPassword: in.ConfirmNewPassword})
		}
		if err == nil {
			out.ChangedCount++
			continue
		}
		message := ""
		switch {
		case errors.Is(err, ErrForbidden):
			message = "Không được phép thao tác trên tài khoản này"
		case errors.Is(err, ErrInvalid) && in.Action == "password":
			message = "Mật khẩu mới trùng mật khẩu hiện tại"
		case errors.Is(err, gorm.ErrRecordNotFound):
			message = "Tài khoản không còn tồn tại"
		default:
			// An infrastructure failure would repeat for the rest; stop and say how far it got.
			if out.ChangedCount == 0 {
				return out, err
			}
			out.Errors = append(out.Errors, BulkAccountIssue{ID: id, Message: "Dừng giữa chừng sau " + strconv.Itoa(out.ChangedCount) + " tài khoản; hãy tải lại và thử phần còn lại"})
			return out, nil
		}
		name := id.String()
		if user, e := s.GetUser(ctx, t, id); e == nil {
			name = user.FullName + " (" + user.AccountName + ")"
		}
		out.Errors = append(out.Errors, BulkAccountIssue{ID: id, Name: name, Message: message})
	}
	return out, nil
}
