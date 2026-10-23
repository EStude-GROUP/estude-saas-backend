package httpapi

import (
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/gin-gonic/gin"
)

func (s *Server) portalProxy() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Plain forwarded/tenant headers are never authoritative. Only a valid
		// short-lived signature from our server-side proxy may restore Host.
		host := c.GetHeader("X-Estude-Portal-Host")
		if host != "" || c.GetHeader("X-Estude-Proxy-Signature") != "" || c.GetHeader("X-Estude-Proxy-Time") != "" {
			if _, err := tenancy.Hostname(host); err != nil || !security.VerifyPortalProxy(c.Request, s.Config.PortalProxySecret, time.Now()) {
				Fail(c, 403, "Chữ ký proxy không hợp lệ")
				return
			}
			c.Request.Host = host
			if ip := c.GetHeader("X-Estude-Client-IP"); ip != "" {
				c.Set("portal_client_ip", ip)
			}
		}
		c.Next()
	}
}

func clientIP(c *gin.Context) string {
	if ip := c.GetString("portal_client_ip"); ip != "" {
		return ip
	}
	return c.ClientIP()
}
