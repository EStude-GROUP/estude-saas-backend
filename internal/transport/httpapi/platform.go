package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (s *Server) platformRoutes(r *gin.Engine) {
	group := r.Group("/api/platform/v1", func(c *gin.Context) {
		host, err := tenancy.Hostname(c.Request.Host)
		if err != nil || host != s.Config.PlatformHost {
			Fail(c, 404, "Không tìm thấy API")
			return
		}
		if origin := c.GetHeader("Origin"); origin != "" && origin != "https://"+c.Request.Host && !(s.Config.Environment != "production" && origin == "http://"+c.Request.Host) {
			Fail(c, 403, "Origin không hợp lệ")
			return
		}
		c.Next()
	})
	group.POST("/login", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		defer cancel()
		n, err := s.Redis.Eval(ctx, rateScript, []string{"estude:platform-login:" + c.ClientIP()}, 60).Int()
		if err != nil {
			Fail(c, 503, "Dịch vụ tạm thời không sẵn sàng")
			return
		}
		if n > 5 {
			Fail(c, 429, "Quá nhiều yêu cầu")
			return
		}
		var input struct {
			AccountName string `json:"accountName"`
			Password    string `json:"password"`
		}
		if !Decode(c, &input) {
			return
		}
		token, err := s.Control.Login(c.Request.Context(), input.AccountName, input.Password)
		if err != nil {
			HandleError(c, err)
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{Name: "estude_platform_session", Value: token, Path: "/api/platform/v1", HttpOnly: true, Secure: s.Config.CookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: 900})
		Reply(c, 200, gin.H{"accessToken": token, "expiresIn": 900})
	})
	protected := group.Group("", func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if header == "" {
			cookie, err := c.Cookie("estude_platform_session")
			if err == nil {
				if c.Request.Method != "GET" && c.Request.Method != "HEAD" && c.GetHeader("Origin") == "" {
					Fail(c, 403, "Origin bắt buộc cho phiên trình duyệt")
					return
				}
				header = "Bearer " + cookie
			}
		}
		if !strings.HasPrefix(header, "Bearer ") || len(header) > 4096 {
			Fail(c, 401, "Phiên quản trị không hợp lệ")
			return
		}
		p, err := s.Control.Authenticate(c.Request.Context(), strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			HandleError(c, err)
			return
		}
		c.Set("operator", p)
		c.Next()
	})
	protected.GET("/me", func(c *gin.Context) { Reply(c, 200, c.MustGet("operator").(control.Principal).Operator) })
	protected.POST("/logout", func(c *gin.Context) {
		if err := s.Control.Logout(c.Request.Context(), c.MustGet("operator").(control.Principal)); err != nil {
			HandleError(c, err)
			return
		}
		http.SetCookie(c.Writer, &http.Cookie{Name: "estude_platform_session", Value: "", Path: "/api/platform/v1", HttpOnly: true, Secure: s.Config.CookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: -1})
		Reply(c, 200, gin.H{})
	})

	protected.GET("/tenants/:tenantId/jobs", func(c *gin.Context) {
		id, e := uuid.Parse(c.Param("tenantId"))
		if e != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		limit, ok := queryLimit(c, 20)
		if !ok {
			return
		}
		offset, e := strconv.Atoi(c.DefaultQuery("offset", "0"))
		if e != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		v, e := s.Control.Jobs(c.Request.Context(), c.MustGet("operator").(control.Principal), id, limit, offset)
		replyResult(c, 200, v, e)
	})
	protected.POST("/tenants/:tenantId/jobs/:eventId/replay", func(c *gin.Context) {
		tenant, e := uuid.Parse(c.Param("tenantId"))
		if e != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		id, e := uuid.Parse(c.Param("eventId"))
		if e != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		var in control.ReplayJob
		if !Decode(c, &in) {
			return
		}
		e = s.Control.ReplayJob(c.Request.Context(), c.MustGet("operator").(control.Principal), tenant, id, in)
		replyResult(c, 200, gin.H{}, e)
	})
	s.consoleRoutes(protected)
	protected.GET("/tenants", s.consoleTenantList)
	protected.GET("/plans", func(c *gin.Context) {
		plans, err := s.Control.Plans(c.Request.Context())
		if err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, plans)
	})
	protected.POST("/plans", func(c *gin.Context) {
		var input control.PlanInput
		if !Decode(c, &input) {
			return
		}
		plan, err := s.Control.CreatePlan(c.Request.Context(), c.MustGet("operator").(control.Principal), input)
		if err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 201, plan)
	})
	protected.PUT("/tenants/:tenantId/subscription", func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("tenantId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		var input control.SubscriptionInput
		if !Decode(c, &input) {
			return
		}
		if err := s.Control.SetSubscription(c.Request.Context(), c.MustGet("operator").(control.Principal), id, input); err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, gin.H{})
	})
	protected.PUT("/tenants/:tenantId/settings", func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("tenantId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		var input control.SettingsInput
		if !Decode(c, &input) {
			return
		}
		if err := s.Control.SetSettings(c.Request.Context(), c.MustGet("operator").(control.Principal), id, input); err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, gin.H{})
	})
	protected.GET("/tenants/:tenantId/subscription", func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("tenantId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		var sub control.Subscription
		if err := s.DB.WithContext(c.Request.Context()).Where("tenant_id=?", id).Take(&sub).Error; err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, sub)
	})
	protected.POST("/tenants/:tenantId/subscription/renew", func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("tenantId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		var in control.RenewInput
		if !Decode(c, &in) {
			return
		}
		if err := s.Control.Renew(c.Request.Context(), c.MustGet("operator").(control.Principal), id, in); err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, gin.H{})
	})
	protected.GET("/tenants/:tenantId/settings", func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("tenantId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		var result struct {
			DisplayName  string `json:"displayName"`
			PrimaryColor string `json:"primaryColor"`
			Timezone     string `json:"timezone"`
			Revision     int64  `json:"revision"`
		}
		if err := s.DB.WithContext(c.Request.Context()).Table("platform.tenant_settings").Where("tenant_id=?", id).Take(&result).Error; err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, result)
	})
	protected.GET("/tenants/:tenantId/usage", func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("tenantId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		var result []struct {
			Resource    string    `json:"resource"`
			PeriodStart time.Time `json:"periodStart"`
			Used        int64     `json:"used"`
			Reserved    int64     `json:"reserved"`
		}
		query := s.DB.WithContext(c.Request.Context()).Table("platform.quota_usage").Where("tenant_id=?", id)
		if current := c.Query("current"); current != "" {
			if current != "true" {
				HandleError(c, saas.ErrInvalid)
				return
			}
			query = query.Where("resource='storage_bytes' OR period_start=(SELECT period_start FROM platform.tenant_subscriptions WHERE tenant_id=?)", id)
		}
		if err := query.Order("period_start DESC,resource").Limit(100).Find(&result).Error; err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, result)
	})
}
func (s *Server) storageRoutes(group *gin.RouterGroup) {
	group.POST("/storage/uploads", func(c *gin.Context) {
		if s.Storage == nil {
			Fail(c, 503, "Storage chưa sẵn sàng")
			return
		}
		var in storage.UploadInput
		if !Decode(c, &in) {
			return
		}
		result, err := s.Storage.Begin(c.Request.Context(), resolved(c).Tenant, principal(c).User.ID, in)
		if err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 201, result)
	})
	group.POST("/storage/objects/:objectId/confirm", func(c *gin.Context) {
		if s.Storage == nil {
			Fail(c, 503, "Storage chưa sẵn sàng")
			return
		}
		id, err := uuid.Parse(c.Param("objectId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		obj, err := s.Storage.Confirm(c.Request.Context(), resolved(c).Tenant, principal(c).User.ID, id)
		if err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, obj)
	})
	group.GET("/storage/objects/:objectId/download", func(c *gin.Context) {
		if s.Storage == nil {
			Fail(c, 503, "Storage chưa sẵn sàng")
			return
		}
		id, err := uuid.Parse(c.Param("objectId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		url, err := s.Storage.Download(c.Request.Context(), resolved(c).Tenant, principal(c).User.ID, id)
		if err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, gin.H{"url": url, "expiresIn": 60})
	})
}

// Compile-time reminder: all future adapters receive the same tenant transaction.
var _ func(*gorm.DB, string, int64, string) (uuid.UUID, error) = saas.Reserve
