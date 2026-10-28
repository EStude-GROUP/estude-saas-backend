package httpapi

import (
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/gin-gonic/gin"
)

// Native clients store rotating refresh credentials in the device keychain.
// Browser endpoints retain their host-only HttpOnly cookie contract.
func (s *Server) mobileStudent(c *gin.Context) bool {
	if !s.validPortal(c) {
		return false
	}
	if c.Param("portal") != "student" {
		HandleError(c, identity.ErrForbidden)
		return false
	}
	return true
}

func mobileReply(c *gin.Context, result identity.LoginResult) {
	c.Header("Cache-Control", "no-store")
	Reply(c, 200, gin.H{"accessToken": result.AccessToken, "refreshToken": result.RefreshToken, "refreshExpiresAt": result.RefreshExpiresAt, "user": result.User})
}

func (s *Server) mobileLogin(c *gin.Context) {
	if !s.mobileStudent(c) {
		return
	}
	var in struct {
		AccountName string `json:"accountName"`
		Password    string `json:"password"`
	}
	if !Decode(c, &in) {
		return
	}
	result, err := s.Identity.Login(c.Request.Context(), resolved(c).Tenant, "student", in.AccountName, in.Password, c.Request.UserAgent(), clientIP(c))
	if err != nil {
		HandleError(c, err)
		return
	}
	mobileReply(c, result)
}

func (s *Server) mobileRefresh(c *gin.Context) {
	if !s.mobileStudent(c) {
		return
	}
	var in struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !Decode(c, &in) {
		return
	}
	result, err := s.Identity.Refresh(c.Request.Context(), resolved(c).Tenant, "student", in.RefreshToken)
	if err != nil {
		HandleError(c, err)
		return
	}
	mobileReply(c, result)
}
