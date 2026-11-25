package httpapi

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"github.com/EStude-IUH/estude-backend/internal/modules/contracts"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func contractFail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, contracts.ErrNotFound):
		Fail(c, 404, "Không tìm thấy hợp đồng")
	case errors.Is(err, contracts.ErrAlreadyTerminated):
		c.Set("error_code", "CONTRACT_TERMINATED")
		Fail(c, 409, "Hợp đồng đã được chấm dứt")
	case errors.Is(err, saas.ErrInvalid):
		Fail(c, 400, "Thông tin không hợp lệ")
	default:
		HandleError(c, err)
	}
}

func contractIDParam(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		Fail(c, 404, "Không tìm thấy hợp đồng")
		return uuid.Nil, false
	}
	return id, true
}

func sendPDF(c *gin.Context, data []byte, name string) {
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, "application/pdf", data)
}

// legalRoutes serves the public legal texts. They never depend on billing being
// configured, so the sales site can always link to them.
func (s *Server) legalRoutes(group *gin.RouterGroup) {
	provider := contracts.ProviderFromEnv()
	group.GET("/public/legal", s.publicLimit(60, 60, "legal"), func(c *gin.Context) {
		docs := contracts.Documents(provider)
		list := make([]gin.H, 0, len(docs))
		for _, doc := range docs {
			list = append(list, gin.H{"slug": doc.Slug, "title": doc.Title, "version": doc.Version, "updatedAt": doc.UpdatedAt, "summary": doc.Summary})
		}
		c.Header("Cache-Control", "public, max-age=300")
		Reply(c, 200, gin.H{"version": contracts.Version, "documents": list})
	})
	group.GET("/public/legal/:slug", s.publicLimit(60, 60, "legal"), func(c *gin.Context) {
		doc, ok := contracts.DocumentBySlug(provider, c.Param("slug"))
		if !ok {
			Fail(c, 404, "Không tìm thấy tài liệu")
			return
		}
		c.Header("Cache-Control", "public, max-age=300")
		Reply(c, 200, doc)
	})
}

// contractPublicRoutes lets the buyer re-download the contract of their own order with
// the same access token the payment status page already uses.
func (s *Server) contractPublicRoutes(group *gin.RouterGroup) {
	group.GET("/public/billing/orders/:code/contract", s.publicLimit(20, 60, "order-contract"), func(c *gin.Context) {
		code, ok := orderCodeParam(c)
		if !ok {
			return
		}
		if _, err := s.Billing.PublicStatus(c.Request.Context(), code, c.Query("token")); err != nil {
			billingFail(c, err)
			return
		}
		var id uuid.UUID
		err := s.DB.WithContext(c.Request.Context()).Raw(`SELECT c.id FROM platform.contracts c JOIN platform.billing_orders o ON o.id=c.order_id WHERE o.order_code=?`, code).Row().Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			c.Set("error_code", "CONTRACT_PENDING")
			Fail(c, 409, "Hợp đồng đang được lập, vui lòng thử lại sau ít phút")
			return
		}
		if err != nil {
			HandleError(c, err)
			return
		}
		data, name, err := contracts.PDF(c.Request.Context(), s.DB, id)
		if err != nil {
			contractFail(c, err)
			return
		}
		sendPDF(c, data, name)
	})
}

// contractOperatorRoutes is the SaaS console's online contract management.
func (s *Server) contractOperatorRoutes(protected *gin.RouterGroup) {
	protected.GET("/billing/contracts", func(c *gin.Context) {
		limit, ok := queryLimit(c, 20)
		if !ok {
			return
		}
		offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
		if err != nil || offset < 0 || offset > 1000000 {
			HandleError(c, saas.ErrInvalid)
			return
		}
		rows, total, err := contracts.List(c.Request.Context(), s.DB, contracts.Filter{
			Q: c.Query("q"), Status: c.Query("status"), Email: c.Query("email"), Limit: limit, Offset: offset,
		})
		if err != nil {
			contractFail(c, err)
			return
		}
		c.Header("X-Total-Count", strconv.FormatInt(total, 10))
		Reply(c, 200, rows)
	})
	protected.GET("/billing/contracts/summary", func(c *gin.Context) {
		stats, err := contracts.Stats(c.Request.Context(), s.DB)
		replyResult(c, 200, stats, err)
	})
	protected.GET("/billing/contracts/:id", func(c *gin.Context) {
		id, ok := contractIDParam(c)
		if !ok {
			return
		}
		detail, err := contracts.Get(c.Request.Context(), s.DB, id)
		if err != nil {
			contractFail(c, err)
			return
		}
		Reply(c, 200, detail)
	})
	protected.GET("/billing/contracts/:id/pdf", func(c *gin.Context) {
		id, ok := contractIDParam(c)
		if !ok {
			return
		}
		data, name, err := contracts.PDF(c.Request.Context(), s.DB, id)
		if err != nil {
			contractFail(c, err)
			return
		}
		sendPDF(c, data, name)
	})
	protected.POST("/billing/contracts/:id/resend", func(c *gin.Context) {
		id, ok := contractIDParam(c)
		if !ok {
			return
		}
		if err := contracts.Resend(c.Request.Context(), s.DB, id); err != nil {
			contractFail(c, err)
			return
		}
		Reply(c, 200, gin.H{"queued": true})
	})
	protected.POST("/billing/contracts/:id/terminate", func(c *gin.Context) {
		id, ok := contractIDParam(c)
		if !ok {
			return
		}
		var body struct {
			Reason string `json:"reason"`
		}
		if !Decode(c, &body) {
			return
		}
		if err := contracts.Terminate(c.Request.Context(), s.DB, id, strings.TrimSpace(body.Reason)); err != nil {
			contractFail(c, err)
			return
		}
		Reply(c, 200, gin.H{"terminated": true})
	})
}
