package httpapi

import (
	"strconv"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (s *Server) consoleRoutes(g *gin.RouterGroup) {
	g.GET("/admin-accounts", func(c *gin.Context) {
		limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		filter := control.AdminDirectoryFilter{Search: c.Query("q"), Status: c.Query("status"), Limit: limit, Offset: offset}
		if value := c.Query("tenantId"); value != "" {
			id, err := uuid.Parse(value)
			if err != nil || id == uuid.Nil {
				HandleError(c, saas.ErrInvalid)
				return
			}
			filter.TenantID = &id
		}
		v, err := s.Control.AdminDirectory(c.Request.Context(), c.MustGet("operator").(control.Principal), filter)
		replyResult(c, 200, v, err)
	})
	g.POST("/tenants/:tenantId/admin-accounts", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		var in control.CreateTenantAdminInput
		if !Decode(c, &in) {
			return
		}
		v, err := s.Control.CreateTenantAdmin(c.Request.Context(), c.MustGet("operator").(control.Principal), id, in)
		replyResult(c, 201, v, err)
	})
	g.PUT("/tenants/:tenantId/admin-accounts/:userId/status", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		user, err := uuid.Parse(c.Param("userId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		var in control.TenantAdminStatusInput
		if !Decode(c, &in) {
			return
		}
		err = s.Control.SetTenantAdminStatus(c.Request.Context(), c.MustGet("operator").(control.Principal), id, user, in)
		replyResult(c, 200, gin.H{}, err)
	})

	g.POST("/tenants/:tenantId/domains/sync", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		err := s.Control.RetryDomains(c.Request.Context(), c.MustGet("operator").(control.Principal), id)
		replyResult(c, 202, gin.H{}, err)
	})
	g.GET("/tenants/:tenantId/admin-accounts", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		v, err := s.Control.TenantAdminAccounts(c.Request.Context(), c.MustGet("operator").(control.Principal), id)
		replyResult(c, 200, v, err)
	})
	g.POST("/tenants/:tenantId/admin-accounts/:userId/password", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		user, err := uuid.Parse(c.Param("userId"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		var in control.ResetTenantAdminPasswordInput
		if !Decode(c, &in) {
			return
		}
		err = s.Control.ResetTenantAdminPassword(c.Request.Context(), c.MustGet("operator").(control.Principal), id, user, in)
		replyResult(c, 200, gin.H{}, err)
	})
	g.PUT("/tenants/:tenantId", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		var in control.TenantUpdateInput
		if !Decode(c, &in) {
			return
		}
		err := s.Control.UpdateTenant(c.Request.Context(), c.MustGet("operator").(control.Principal), id, in)
		replyResult(c, 200, gin.H{}, err)
	})
	g.GET("/tenants/:tenantId/profile", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		v, err := s.Control.TenantProfile(c.Request.Context(), id)
		replyResult(c, 200, v, err)
	})
	g.PUT("/tenants/:tenantId/profile", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		var in control.TenantProfileInput
		if !Decode(c, &in) {
			return
		}
		err := s.Control.SetTenantProfile(c.Request.Context(), c.MustGet("operator").(control.Principal), id, in)
		replyResult(c, 200, gin.H{}, err)
	})
	g.GET("/domain-settings", func(c *gin.Context) {
		v, err := s.Control.DomainSettings(c.Request.Context())
		replyResult(c, 200, v, err)
	})
	g.PUT("/domain-settings", func(c *gin.Context) {
		var in control.DomainSettingsInput
		if !Decode(c, &in) {
			return
		}
		err := s.Control.SetDomainSettings(c.Request.Context(), c.MustGet("operator").(control.Principal), in)
		replyResult(c, 200, gin.H{}, err)
	})
	g.GET("/overview", func(c *gin.Context) {
		var result struct {
			Total     int64 `json:"total"`
			Active    int64 `json:"active"`
			Suspended int64 `json:"suspended"`
			Pending   int64 `json:"pending"`
			Failed    int64 `json:"failed"`
		}
		db := s.DB.WithContext(c.Request.Context())
		if err := db.Raw(`SELECT count(*) AS total,count(*) FILTER(WHERE status='ACTIVE') AS active,count(*) FILTER(WHERE status='SUSPENDED') AS suspended FROM platform.tenants`).Scan(&result).Error; err != nil {
			HandleError(c, err)
			return
		}
		if err := db.Model(&control.ProvisionRequest{}).Where("status='PENDING'").Count(&result.Pending).Error; err != nil {
			HandleError(c, err)
			return
		}
		if err := db.Model(&control.ProvisionRequest{}).Where("status='FAILED'").Count(&result.Failed).Error; err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, result)
	})
	g.POST("/tenants", func(c *gin.Context) {
		var in control.ProvisionInput
		if !Decode(c, &in) {
			return
		}
		request, err := s.Control.RequestTenant(c.Request.Context(), c.MustGet("operator").(control.Principal), in)
		if err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 202, request)
	})
	g.GET("/provision-requests", func(c *gin.Context) {
		rows, err := s.Control.ProvisionRequests(c.Request.Context())
		if err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, rows)
	})
	g.GET("/tenants/:tenantId", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		var tenant tenancy.Tenant
		db := s.DB.WithContext(c.Request.Context())
		if err := db.Where("id=?", id).Take(&tenant).Error; err != nil {
			HandleError(c, err)
			return
		}
		domains := []struct {
			Hostname  string  `json:"hostname"`
			Portal    string  `json:"portal"`
			Status    string  `json:"status"`
			LastError *string `json:"lastError,omitempty"`
			Attempts  int     `json:"attempts"`
		}{}
		if err := db.Table("platform.tenant_domains d").Select("d.hostname,d.portal,coalesce(j.status,'MANUAL') AS status,j.last_error,coalesce(j.attempts,0) AS attempts").Joins("LEFT JOIN platform.domain_provision_jobs j ON j.hostname=d.hostname AND j.tenant_id=d.tenant_id").Where("d.tenant_id=?", id).Order("d.portal").Find(&domains).Error; err != nil {
			HandleError(c, err)
			return
		}
		cleanup := []struct {
			Hostname  string  `json:"hostname"`
			Status    string  `json:"status"`
			LastError *string `json:"lastError,omitempty"`
		}{}
		if err := db.Table("platform.domain_provision_jobs j").Select("j.hostname,j.status,j.last_error").Where("j.tenant_id=? AND j.status IN ('REMOVED','CLEANING','CLEANUP_ERROR')", id).Where("NOT EXISTS(SELECT 1 FROM platform.tenant_domains d WHERE d.hostname=j.hostname)").Order("j.hostname").Find(&cleanup).Error; err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, gin.H{"tenant": tenant, "domains": domains, "domainCleanup": cleanup})
	})
	g.GET("/tenants/:tenantId/quota", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		quota, err := s.Control.TenantQuota(c.Request.Context(), id)
		if err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, quota)
	})
	g.PUT("/tenants/:tenantId/status", func(c *gin.Context) {
		id, ok := consoleID(c)
		if !ok {
			return
		}
		var in control.StatusInput
		if !Decode(c, &in) {
			return
		}
		if err := s.Control.SetTenantStatus(c.Request.Context(), c.MustGet("operator").(control.Principal), id, in); err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, gin.H{})
	})
	g.GET("/audits", func(c *gin.Context) {
		rows := []struct {
			ID          uuid.UUID  `json:"id"`
			AccountName string     `json:"accountName"`
			Action      string     `json:"action"`
			TenantID    *uuid.UUID `json:"tenantId"`
			OperationID uuid.UUID  `json:"operationId"`
			CreatedAt   time.Time  `json:"createdAt"`
		}{}
		query := s.DB.WithContext(c.Request.Context()).Table("platform.operator_audits a").Select("a.id,o.account_name,a.action,a.tenant_id,a.operation_id,a.created_at").Joins("LEFT JOIN platform.operators o ON o.id=a.operator_id")
		if tid := c.Query("tenantId"); tid != "" {
			id, err := uuid.Parse(tid)
			if err != nil {
				HandleError(c, saas.ErrInvalid)
				return
			}
			query = query.Where("a.tenant_id=?", id)
		}
		if err := query.Order("a.created_at DESC,a.id").Limit(100).Find(&rows).Error; err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, rows)
	})
}
func consoleID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("tenantId"))
	if err != nil || id == uuid.Nil {
		HandleError(c, saas.ErrInvalid)
		return id, false
	}
	return id, true
}

func (s *Server) consoleTenantList(c *gin.Context) {
	limit, offset := 20, 0
	if n := c.Query("limit"); n != "" {
		v, err := strconv.Atoi(n)
		if err != nil || v < 1 || v > 100 {
			HandleError(c, saas.ErrInvalid)
			return
		}
		limit = v
	}
	if n := c.Query("offset"); n != "" {
		v, err := strconv.Atoi(n)
		if err != nil || v < 0 || v > 1000000 {
			HandleError(c, saas.ErrInvalid)
			return
		}
		offset = v
	}
	q := strings.TrimSpace(c.Query("q"))
	if len(q) > 150 {
		HandleError(c, saas.ErrInvalid)
		return
	}
	query := s.DB.WithContext(c.Request.Context()).Model(&tenancy.Tenant{})
	if q != "" {
		pattern := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q) + "%"
		query = query.Where("name ILIKE ? OR slug ILIKE ?", pattern, pattern)
	}
	if status := c.Query("status"); status != "" {
		if status != "ACTIVE" && status != "SUSPENDED" && status != "PROVISIONING" {
			HandleError(c, saas.ErrInvalid)
			return
		}
		query = query.Where("status=?", status)
	}
	var count int64
	if err := query.Session(&gorm.Session{}).Count(&count).Error; err != nil {
		HandleError(c, err)
		return
	}
	rows := []tenancy.Tenant{}
	if err := query.Order("created_at DESC,id").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		HandleError(c, err)
		return
	}
	c.Header("X-Total-Count", strconv.FormatInt(count, 10))
	Reply(c, 200, rows)
}
