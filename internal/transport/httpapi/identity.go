package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *Server) identityRoutes(api, protected *gin.RouterGroup) {
	api.POST("/auth/student/register", func(c *gin.Context) {
		Fail(c, 403, "Đăng ký học sinh đã được vô hiệu hóa; nhà trường cấp tài khoản")
	})
	api.POST("/auth/:portal/password-reset/request", s.rateLimit(10, "otp-request"), s.requestOTP)
	api.POST("/auth/:portal/password-reset/confirm", s.rateLimit(10, "otp-confirm"), s.confirmOTP)
	api.GET("/auth/avatars/:userId", s.avatar)
	protected.POST("/auth/:portal/first-login/request-otp", s.rateLimit(5, "first-login-otp"), s.firstLoginRequest)
	protected.POST("/auth/:portal/first-login/complete", s.rateLimit(10, "first-login-confirm"), s.firstLoginComplete)
	protected.PATCH("/auth/:portal/change-password", s.changePassword)
	protected.PATCH("/auth/profile", s.updateProfile)
	protected.POST("/auth/profile/avatar", s.updateAvatar)
	protected.DELETE("/auth/profile/avatar", s.removeAvatar)
	protected.GET("/permissions/policy", Require("authorization.read"), s.policy)
	protected.GET("/permissions/users", Require("authorization.manage"), s.permissionUsers)
	protected.POST("/permissions/groups", Require("authorization.manage"), s.saveGroup)
	protected.DELETE("/permissions/groups/:id", Require("authorization.manage"), s.removeGroup)
	protected.PATCH("/permissions/users/:id", Require("authorization.manage"), s.assignGroups)
	protected.GET("/users/default-password-settings", Require("password_settings.read"), s.defaultSettings)
	protected.PATCH("/users/default-password-settings", Require("password_settings.update"), s.updateDefaultSettings)
	protected.GET("/users/import-template", Require("accounts.import"), s.importTemplate)
	protected.POST("/users/import", Require("accounts.import"), s.importUsers)
	protected.GET("/users/export", Require("accounts.export"), s.exportUsers)
	protected.POST("/users", Require("accounts.create"), s.createUser)
	protected.POST("/users/bulk", RequireAny("accounts.status", "accounts.reset_password"), func(c *gin.Context) {
		var in identity.BulkAccountInput
		if !Decode(c, &in) {
			return
		}
		out, err := s.Identity.BulkAccounts(c.Request.Context(), resolved(c).Tenant, principal(c), in)
		replyResult(c, 200, out, err)
	})
	protected.GET("/users", Require("accounts.read"), s.listUsers)
	protected.GET("/users/:id", Require("accounts.read"), s.getUser)
	protected.POST("/users/:id/password", Require("accounts.reset_password"), func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in identity.ResetAccountPasswordInput
		if !Decode(c, &in) {
			return
		}
		replyResult(c, 200, gin.H{}, s.Identity.ResetAccountPassword(c.Request.Context(), resolved(c).Tenant, principal(c), id, in))
	})
	protected.PATCH("/users/:id", Require("accounts.update"), s.updateUser)
	protected.PATCH("/users/:id/status", Require("accounts.status"), s.updateUser)
	protected.PATCH("/users/:id/role", Require("authorization.manage"), s.updateUser)
}
func replyResult(c *gin.Context, status int, data any, err error) {
	if err != nil {
		HandleError(c, err)
		return
	}
	Reply(c, status, data)
}
func parseID(c *gin.Context, param string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(param))
	if err != nil || id == uuid.Nil {
		HandleError(c, identity.ErrInvalid)
		return id, false
	}
	return id, true
}
func (s *Server) requestOTP(c *gin.Context) {
	if !s.validPortal(c) {
		return
	}
	var in struct {
		AccountName string `json:"accountName"`
	}
	if !Decode(c, &in) || strings.TrimSpace(in.AccountName) == "" {
		if !c.IsAborted() {
			HandleError(c, identity.ErrInvalid)
		}
		return
	}
	out, err := s.Identity.RequestOTP(c.Request.Context(), resolved(c).Tenant, c.Param("portal"), in.AccountName, "", nil)
	replyResult(c, 200, out, err)
}
func (s *Server) confirmOTP(c *gin.Context) {
	if !s.validPortal(c) {
		return
	}
	var in identity.ConfirmOTPInput
	if !Decode(c, &in) {
		return
	}
	if in.Email != "" {
		HandleError(c, identity.ErrInvalid)
		return
	}
	err := s.Identity.ConfirmOTP(c.Request.Context(), resolved(c).Tenant, c.Param("portal"), in, nil)
	if err == nil {
		s.clearCookie(c)
	}
	replyResult(c, 200, gin.H{}, err)
}
func (s *Server) firstLoginRequest(c *gin.Context) {
	if !s.validPortal(c) {
		return
	}
	var in struct {
		Email string `json:"email"`
	}
	if !Decode(c, &in) {
		return
	}
	p := principal(c)
	out, err := s.Identity.RequestOTP(c.Request.Context(), resolved(c).Tenant, c.Param("portal"), "", in.Email, &p)
	replyResult(c, 200, out, err)
}
func (s *Server) firstLoginComplete(c *gin.Context) {
	if !s.validPortal(c) {
		return
	}
	var in identity.ConfirmOTPInput
	if !Decode(c, &in) {
		return
	}
	p := principal(c)
	var err error
	if in.ChallengeID == uuid.Nil && in.Code == "" && in.Email == "" {
		err = s.Identity.CompleteFirstLogin(c.Request.Context(), resolved(c).Tenant, c.Param("portal"), p, in.NewPassword, in.ConfirmNewPassword)
	} else {
		// Keep outstanding OTP-based setups usable during frontend rollout.
		err = s.Identity.ConfirmOTP(c.Request.Context(), resolved(c).Tenant, c.Param("portal"), in, &p)
	}
	if err == nil {
		s.clearCookie(c)
	}
	replyResult(c, 200, gin.H{}, err)
}
func (s *Server) changePassword(c *gin.Context) {
	if !s.validPortal(c) || identity.PortalRole(c.Param("portal")) != principal(c).User.Role {
		if !c.IsAborted() {
			HandleError(c, identity.ErrForbidden)
		}
		return
	}
	var in struct {
		CurrentPassword    string `json:"currentPassword"`
		NewPassword        string `json:"newPassword"`
		ConfirmNewPassword string `json:"confirmNewPassword"`
	}
	if !Decode(c, &in) {
		return
	}
	err := s.Identity.ChangePassword(c.Request.Context(), resolved(c).Tenant, principal(c), in.CurrentPassword, in.NewPassword, in.ConfirmNewPassword)
	if err == nil {
		s.clearCookie(c)
	}
	replyResult(c, 200, gin.H{}, err)
}
func (s *Server) updateProfile(c *gin.Context) {
	var patch map[string]json.RawMessage
	if !Decode(c, &patch) {
		return
	}
	p := principal(c)
	out, err := s.Identity.UpdateAccount(c.Request.Context(), resolved(c).Tenant, p, p.User.ID, "profile", patch)
	replyResult(c, 200, out, err)
}
func uploadFile(c *gin.Context, limit int64) ([]byte, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit+(64<<10))
	if err := c.Request.ParseMultipartForm(limit); err != nil {
		Fail(c, 400, "Tệp tải lên không hợp lệ hoặc vượt giới hạn")
		return nil, false
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		HandleError(c, identity.ErrInvalid)
		return nil, false
	}
	defer file.Close()
	if header.Size < 1 || header.Size > limit {
		Fail(c, 413, "Tệp vượt giới hạn")
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		HandleError(c, identity.ErrInvalid)
		return nil, false
	}
	return data, true
}
func (s *Server) updateAvatar(c *gin.Context) {
	data, ok := uploadFile(c, 2<<20)
	if !ok {
		return
	}
	out, err := s.Identity.SetAvatar(c.Request.Context(), resolved(c).Tenant, principal(c), data, false)
	replyResult(c, 201, out, err)
}
func (s *Server) removeAvatar(c *gin.Context) {
	out, err := s.Identity.SetAvatar(c.Request.Context(), resolved(c).Tenant, principal(c), nil, true)
	replyResult(c, 200, out, err)
}
func (s *Server) avatar(c *gin.Context) {
	id, ok := parseID(c, "userId")
	if !ok {
		return
	}
	data, mime, err := s.Identity.Avatar(c.Request.Context(), resolved(c).Tenant, id)
	if err != nil {
		HandleError(c, err)
		return
	}
	c.Header("Cross-Origin-Resource-Policy", "cross-origin")
	c.Data(200, mime, data)
}
func (s *Server) permissionsMe(c *gin.Context) {
	out, err := s.Identity.Effective(c.Request.Context(), resolved(c).Tenant, principal(c).User)
	replyResult(c, 200, out, err)
}
func (s *Server) policy(c *gin.Context) {
	out, err := s.Identity.Policy(c.Request.Context(), resolved(c).Tenant)
	replyResult(c, 200, out, err)
}
func (s *Server) permissionUsers(c *gin.Context) {
	// Keep the original array response for clients that do not request pagination.
	if _, paginated := c.GetQuery("page"); paginated {
		f, ok := parseFilter(c)
		if !ok {
			return
		}
		out, err := s.Identity.ListPermissionUsers(c.Request.Context(), resolved(c).Tenant, identity.PermissionUserFilter{UserFilter: f, Assignment: c.Query("assignment"), GroupID: c.Query("groupId")})
		replyResult(c, 200, out, err)
		return
	}
	out, err := s.Identity.PermissionUsers(c.Request.Context(), resolved(c).Tenant, c.Query("search"))
	replyResult(c, 200, out, err)
}
func (s *Server) saveGroup(c *gin.Context) {
	var in struct {
		Revision    *int64     `json:"revision"`
		ID          *uuid.UUID `json:"id"`
		Name        string     `json:"name"`
		Category    string     `json:"category"`
		Permissions []string   `json:"permissions"`
	}
	if !Decode(c, &in) {
		return
	}
	if in.Revision == nil {
		HandleError(c, identity.ErrInvalid)
		return
	}
	out, err := s.Identity.SaveGroup(c.Request.Context(), resolved(c).Tenant, principal(c), identity.SaveGroupInput{Revision: *in.Revision, ID: in.ID, Name: in.Name, Category: in.Category, Permissions: in.Permissions})
	replyResult(c, 201, out, err)
}

type revisionInput struct {
	Revision *int64 `json:"revision"`
}

func (s *Server) removeGroup(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var in revisionInput
	if !Decode(c, &in) {
		return
	}
	if in.Revision == nil {
		HandleError(c, identity.ErrInvalid)
		return
	}
	out, err := s.Identity.RemoveGroup(c.Request.Context(), resolved(c).Tenant, principal(c), id, *in.Revision)
	replyResult(c, 200, out, err)
}
func (s *Server) assignGroups(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var in struct {
		Revision *int64       `json:"revision"`
		GroupIDs *[]uuid.UUID `json:"groupIds"`
	}
	if !Decode(c, &in) {
		return
	}
	if in.Revision == nil {
		HandleError(c, identity.ErrInvalid)
		return
	}
	out, err := s.Identity.AssignGroups(c.Request.Context(), resolved(c).Tenant, principal(c), id, *in.Revision, in.GroupIDs)
	replyResult(c, 200, out, err)
}
func (s *Server) defaultSettings(c *gin.Context) {
	out, err := s.Identity.DefaultSettings(c.Request.Context(), resolved(c).Tenant, principal(c), nil)
	replyResult(c, 200, out, err)
}
func (s *Server) updateDefaultSettings(c *gin.Context) {
	var input map[string]json.RawMessage
	if !Decode(c, &input) {
		return
	}
	if input == nil {
		HandleError(c, identity.ErrInvalid)
		return
	}
	patch := map[string]string{}
	for key, raw := range input {
		if string(raw) == "null" {
			HandleError(c, identity.ErrInvalid)
			return
		}
		if key == "teacherRequirePasswordChange" || key == "studentRequirePasswordChange" {
			var value bool
			if json.Unmarshal(raw, &value) != nil {
				HandleError(c, identity.ErrInvalid)
				return
			}
			patch[key] = strconv.FormatBool(value)
		} else {
			var value string
			if json.Unmarshal(raw, &value) != nil {
				HandleError(c, identity.ErrInvalid)
				return
			}
			patch[key] = value
		}
	}
	out, err := s.Identity.DefaultSettings(c.Request.Context(), resolved(c).Tenant, principal(c), patch)
	replyResult(c, 200, out, err)
}
func (s *Server) createUser(c *gin.Context) {
	var in identity.CreateInput
	if !Decode(c, &in) {
		return
	}
	out, err := s.Identity.CreateAccount(c.Request.Context(), resolved(c).Tenant, principal(c), in)
	replyResult(c, 201, out, err)
}
func parseFilter(c *gin.Context) (identity.UserFilter, bool) {
	f := identity.UserFilter{Page: 1, Limit: 20, Search: c.Query("search"), Role: c.Query("role"), ExcludeRole: c.Query("excludeRole"), Status: c.Query("status")}
	for name, target := range map[string]*int{"page": &f.Page, "limit": &f.Limit} {
		if raw, ok := c.GetQuery(name); ok {
			n, err := strconv.Atoi(raw)
			if err != nil {
				HandleError(c, identity.ErrInvalid)
				return f, false
			}
			*target = n
		}
	}
	for name, target := range map[string]**time.Time{"createdFrom": &f.CreatedFrom, "createdTo": &f.CreatedTo} {
		if raw, ok := c.GetQuery(name); ok {
			d, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				d, err = time.Parse("2006-01-02", raw)
				if err == nil && name == "createdTo" {
					d = d.Add(24*time.Hour - time.Nanosecond)
				}
			}
			if err != nil {
				HandleError(c, identity.ErrInvalid)
				return f, false
			}
			*target = &d
		}
	}
	if !f.Valid() {
		HandleError(c, identity.ErrInvalid)
		return f, false
	}
	return f, true
}
func (s *Server) listUsers(c *gin.Context) {
	f, ok := parseFilter(c)
	if !ok {
		return
	}
	out, err := s.Identity.ListUsers(c.Request.Context(), resolved(c).Tenant, f)
	replyResult(c, 200, out, err)
}
func (s *Server) getUser(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	out, err := s.Identity.GetUser(c.Request.Context(), resolved(c).Tenant, id)
	replyResult(c, 200, out, err)
}
func (s *Server) updateUser(c *gin.Context) {
	id, ok := parseID(c, "id")
	if !ok {
		return
	}
	var patch map[string]json.RawMessage
	if !Decode(c, &patch) {
		return
	}
	kind := "profile_admin"
	if strings.HasSuffix(c.FullPath(), "/status") {
		kind = "status"
	}
	if strings.HasSuffix(c.FullPath(), "/role") {
		kind = "role"
	}
	out, err := s.Identity.UpdateAccount(c.Request.Context(), resolved(c).Tenant, principal(c), id, kind, patch)
	replyResult(c, 200, out, err)
}
func replyWorkbook(c *gin.Context, data []byte, err error, name string) {
	if err != nil {
		HandleError(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Data(200, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}
func (s *Server) importTemplate(c *gin.Context) {
	data, err := identity.ImportTemplate(c.Query("role"))
	replyWorkbook(c, data, err, "mau-"+strings.ToLower(c.Query("role"))+".xlsx")
}
func (s *Server) exportUsers(c *gin.Context) {
	f, ok := parseFilter(c)
	if !ok {
		return
	}
	data, err := s.Identity.ExportUsers(c.Request.Context(), resolved(c).Tenant, f)
	replyWorkbook(c, data, err, "danh-sach-tai-khoan.xlsx")
}
func (s *Server) importUsers(c *gin.Context) {
	data, ok := uploadFile(c, 10<<20)
	if !ok {
		return
	}
	out, err := s.Identity.ImportUsers(c.Request.Context(), resolved(c).Tenant, principal(c), c.PostForm("role"), data)
	replyResult(c, 201, out, err)
}
