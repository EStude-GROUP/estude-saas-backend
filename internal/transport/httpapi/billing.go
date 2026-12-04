package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/billing"
	"github.com/EStude-IUH/estude-backend/internal/modules/contracts"
	"github.com/EStude-IUH/estude-backend/internal/platform/payos"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/gin-gonic/gin"
)

func billingFail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, saas.ErrInvalid):
		Fail(c, 400, "Thông tin không hợp lệ")
	case errors.Is(err, billing.ErrSlugTaken):
		c.Set("error_code", "SLUG_TAKEN")
		Fail(c, 409, "Địa chỉ trường đã được sử dụng hoặc đang được giữ chỗ")
	case errors.Is(err, billing.ErrPendingExists):
		c.Set("error_code", "ORDER_PENDING")
		Fail(c, 409, "Đang có đơn thanh toán chưa hoàn tất, vui lòng thử lại sau ít phút")
	case errors.Is(err, billing.ErrIdempotency):
		c.Set("error_code", "IDEMPOTENCY_CONFLICT")
		Fail(c, 409, "Khoá idempotency đã được dùng cho yêu cầu khác")
	case errors.Is(err, billing.ErrDowngrade):
		c.Set("error_code", "DOWNGRADE_UNAVAILABLE")
		Fail(c, 409, "Không thể hạ gói trực tuyến khi gói hiện tại còn hạn; vui lòng liên hệ hỗ trợ")
	case errors.Is(err, billing.ErrNotFound):
		Fail(c, 404, "Không tìm thấy đơn hàng")
	case errors.Is(err, billing.ErrNotConfigured):
		c.Set("error_code", "PAYMENTS_DISABLED")
		Fail(c, 503, "Thanh toán chưa được cấu hình")
	case errors.Is(err, billing.ErrLookupUnavailable):
		Fail(c, 503, "Tra cứu đơn hàng chưa sẵn sàng, vui lòng thử lại sau")
	case errors.Is(err, billing.ErrPaymentRequired):
		c.Set("error_code", "PAYMENT_NOT_CONFIRMED")
		Fail(c, 409, "Cần xác nhận thanh toán thành công trước khi tạo trường")
	case errors.Is(err, billing.ErrGateway):
		slog.Warn("payment provider error") // details withheld: may echo request data
		c.Set("error_code", "PAYMENT_PROVIDER_ERROR")
		Fail(c, 502, "Cổng thanh toán PayOS đang gặp sự cố, vui lòng thử lại")
	default:
		HandleError(c, err)
	}
}

func (s *Server) publicLimit(limit int, window int, purpose string) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := "estude:billing:" + purpose + ":" + security.TokenHash(clientIP(c))
		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		defer cancel()
		n, err := s.Redis.Eval(ctx, rateScript, []string{key}, window).Int()
		if err != nil {
			Fail(c, 503, "Dịch vụ tạm thời không sẵn sàng")
			return
		}
		if n > limit {
			c.Header("Retry-After", strconv.Itoa(window))
			Fail(c, 429, "Quá nhiều yêu cầu, vui lòng thử lại sau")
			return
		}
		c.Next()
	}
}

func orderCodeParam(c *gin.Context) (int64, bool) {
	code, err := strconv.ParseInt(c.Param("code"), 10, 64)
	if err != nil || code <= 0 || code > 9007199254740991 {
		Fail(c, 404, "Không tìm thấy đơn hàng")
		return 0, false
	}
	return code, true
}

type newSchoolOrderBody struct {
	PlanCode       string `json:"planCode"`
	Cycle          string `json:"cycle"`
	SchoolName     string `json:"schoolName"`
	Slug           string `json:"slug"`
	AdminAccount   string `json:"adminAccount"`
	AdminPassword  string `json:"adminPassword"`
	ContactName    string `json:"contactName"`
	ContactEmail   string `json:"contactEmail"`
	ContactPhone   string `json:"contactPhone"`
	IdempotencyKey string `json:"idempotencyKey"`
	// TermsAccepted and TermsVersion record the buyer's click-wrap acceptance of the
	// legal documents (terms, privacy, payment/refund policy) shown at checkout.
	TermsAccepted bool   `json:"termsAccepted"`
	TermsVersion  string `json:"termsVersion"`
}

// billingPublicRoutes serves the sales site on the platform host. None of these
// routes trusts a client-supplied price, tenant or plan identifier.
func (s *Server) billingPublicRoutes(group *gin.RouterGroup) {
	pub := group.Group("/public/billing")
	pub.POST("/orders/lookup", s.publicLimit(10, 60, "lookup-minute"), s.publicLimit(40, 3600, "lookup-hour"), func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var body struct {
			Contact string `json:"contact"`
			Page    int    `json:"page"`
		}
		if !Decode(c, &body) {
			return
		}
		result, err := s.Billing.LookupOrders(c.Request.Context(), body.Contact, body.Page)
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, result)
	})
	pub.POST("/orders/:code/resume", s.publicLimit(10, 60, "resume-minute"), s.publicLimit(40, 3600, "resume-hour"), func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		code, ok := orderCodeParam(c)
		if !ok {
			return
		}
		var body struct {
			Contact string `json:"contact"`
		}
		if !Decode(c, &body) {
			return
		}
		result, err := s.Billing.ResumeOrder(c.Request.Context(), code, body.Contact)
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, result)
	})
	pub.GET("/plans", s.publicLimit(60, 60, "plans"), func(c *gin.Context) {
		offers, err := s.Billing.Catalog(c.Request.Context())
		replyResult(c, 200, gin.H{"plans": offers, "paymentsEnabled": s.Billing.Gateway != nil}, err)
	})
	pub.GET("/slug-check", s.publicLimit(30, 60, "slug"), func(c *gin.Context) {
		slug := strings.ToLower(strings.TrimSpace(c.Query("slug")))
		if !tenancy.ValidSlug(slug) {
			Reply(c, 200, gin.H{"available": false, "reason": "INVALID"})
			return
		}
		var taken bool
		err := s.DB.WithContext(c.Request.Context()).Raw(`SELECT EXISTS(SELECT 1 FROM platform.tenants WHERE slug=?) OR EXISTS(SELECT 1 FROM platform.provision_requests WHERE slug=? AND status='PENDING') OR EXISTS(SELECT 1 FROM platform.billing_orders WHERE kind='NEW' AND slug=? AND ((status='PENDING' AND expires_at>now()) OR (status='PAID' AND fulfilment_status='PENDING')))`, slug, slug, slug).Scan(&taken).Error
		if err != nil {
			HandleError(c, err)
			return
		}
		reason := ""
		if taken {
			reason = "TAKEN"
		}
		Reply(c, 200, gin.H{"available": !taken, "reason": reason})
	})
	pub.POST("/orders", s.publicLimit(8, 60, "order-minute"), s.publicLimit(30, 3600, "order-hour"), func(c *gin.Context) {
		var body newSchoolOrderBody
		if !Decode(c, &body) {
			return
		}
		if !body.TermsAccepted || body.TermsVersion != contracts.Version {
			c.Set("error_code", "TERMS_NOT_ACCEPTED")
			Fail(c, 400, "Vui lòng đọc và đồng ý với Điều khoản sử dụng, Chính sách bảo mật và Chính sách thanh toán trước khi đặt đơn")
			return
		}
		email := strings.ToLower(strings.TrimSpace(body.ContactEmail))
		var open int64
		if err := s.DB.WithContext(c.Request.Context()).Raw(`SELECT count(*) FROM platform.billing_orders WHERE contact_email=? AND status='PENDING' AND expires_at>now()`, email).Scan(&open).Error; err != nil {
			HandleError(c, err)
			return
		}
		if open >= 3 {
			c.Header("Retry-After", "1800")
			Fail(c, 429, "Email này đang có quá nhiều đơn chưa thanh toán, vui lòng hoàn tất hoặc đợi hết hạn")
			return
		}
		created, err := s.Billing.CreateOrder(c.Request.Context(), billing.CreateInput{
			PlanCode: body.PlanCode, Cycle: body.Cycle, IdempotencyKey: body.IdempotencyKey,
			Contact: billing.Contact{Name: body.ContactName, Email: body.ContactEmail, Phone: body.ContactPhone},
			School:  billing.NewSchool{Name: body.SchoolName, Slug: body.Slug, AdminAccount: body.AdminAccount, AdminPassword: body.AdminPassword},
		})
		if err != nil {
			billingFail(c, err)
			return
		}
		if err := contracts.RecordAcceptance(c.Request.Context(), s.DB, created.Order.ID, body.TermsVersion, clientIP(c), c.Request.UserAgent()); err != nil {
			// The order exists but its acceptance could not be stored; the contract is still issued
			// from the payment time. Surface it for the operator instead of failing the buyer.
			slog.Error("contract acceptance was not recorded", "order_code", created.OrderCode)
		}
		Reply(c, 201, created)
	})
	pub.GET("/orders/:code", s.publicLimit(60, 60, "order-status"), func(c *gin.Context) {
		code, ok := orderCodeParam(c)
		if !ok {
			return
		}
		view, err := s.Billing.PublicStatus(c.Request.Context(), code, c.Query("token"))
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, view)
	})
	pub.POST("/orders/:code/setup", s.publicLimit(6, 60, "order-setup"), func(c *gin.Context) {
		code, ok := orderCodeParam(c)
		if !ok {
			return
		}
		var body struct {
			Token         string `json:"token"`
			SchoolName    string `json:"schoolName"`
			Slug          string `json:"slug"`
			AdminAccount  string `json:"adminAccount"`
			AdminPassword string `json:"adminPassword"`
		}
		if !Decode(c, &body) {
			return
		}
		view, err := s.Billing.CompleteSchool(c.Request.Context(), code, body.Token, billing.NewSchool{Name: body.SchoolName, Slug: body.Slug, AdminAccount: body.AdminAccount, AdminPassword: body.AdminPassword})
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, view)
	})
	pub.POST("/orders/:code/cancel", s.publicLimit(10, 60, "order-cancel"), func(c *gin.Context) {
		code, ok := orderCodeParam(c)
		if !ok {
			return
		}
		var body struct {
			Token string `json:"token"`
		}
		if !Decode(c, &body) {
			return
		}
		view, err := s.Billing.CancelPublic(c.Request.Context(), code, body.Token)
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, view)
	})
	pub.POST("/payos/webhook", s.publicLimit(300, 60, "webhook"), func(c *gin.Context) {
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
		if err != nil {
			Fail(c, 413, "Dữ liệu vượt giới hạn")
			return
		}
		outcome, err := s.Billing.HandleWebhook(c.Request.Context(), body)
		switch {
		case errors.Is(err, payos.ErrBadSignature):
			slog.Warn("payOS webhook rejected: invalid signature")
			Fail(c, 400, "Chữ ký không hợp lệ")
		case err != nil:
			slog.Error("payOS webhook processing failed; payOS will retry")
			Fail(c, 500, "Không thể xử lý webhook")
		default:
			if outcome == "AMOUNT_MISMATCH" || outcome == "LINK_MISMATCH" {
				slog.Error("payOS webhook did not match the order; manual review required", "outcome", outcome)
			}
			// 2xx for everything authenticated, so payOS stops retrying deliveries
			// that can never succeed (unknown order, mismatch, duplicate).
			Reply(c, 200, gin.H{"received": true})
		}
	})
}

// billingOperatorRoutes: read-only order console for SaaS operators.
func (s *Server) billingOperatorRoutes(protected *gin.RouterGroup) {
	protected.GET("/billing/orders", func(c *gin.Context) {
		limit, ok := queryLimit(c, 50)
		if !ok {
			return
		}
		offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
		if err != nil {
			HandleError(c, saas.ErrInvalid)
			return
		}
		orders, total, err := s.Billing.ListOrders(c.Request.Context(), c.Query("status"), limit, offset)
		if err != nil {
			HandleError(c, err)
			return
		}
		c.Header("X-Total-Count", strconv.FormatInt(total, 10))
		Reply(c, 200, orders)
	})
	protected.GET("/billing/orders/:code", func(c *gin.Context) {
		code, ok := orderCodeParam(c)
		if !ok {
			return
		}
		order, err := s.Billing.OperatorOrder(c.Request.Context(), code, false)
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, order)
	})
	protected.POST("/billing/orders/:code/reconcile", func(c *gin.Context) {
		code, ok := orderCodeParam(c)
		if !ok {
			return
		}
		order, err := s.Billing.OperatorOrder(c.Request.Context(), code, true)
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, order)
	})
}

type tenantOrderBody struct {
	PlanCode       string `json:"planCode"`
	Cycle          string `json:"cycle"`
	ContactName    string `json:"contactName"`
	ContactEmail   string `json:"contactEmail"`
	ContactPhone   string `json:"contactPhone"`
	IdempotencyKey string `json:"idempotencyKey"`
}

func requireSchoolAdmin(c *gin.Context) {
	if principal(c).User.Role != "ADMIN" {
		Fail(c, 403, "Chỉ quản trị trường được quản lý gói dịch vụ")
		return
	}
	c.Next()
}

// billingTenantRoutes: a school administrator renews or upgrades their own school.
// The tenant comes from the resolved host and session, never from the request.
func (s *Server) billingTenantRoutes(protected *gin.RouterGroup) {
	group := protected.Group("/billing", requireSchoolAdmin, s.rateLimit(30, "billing"))
	enabled := func(c *gin.Context) bool {
		if s.Billing == nil {
			billingFail(c, billing.ErrNotConfigured)
			return false
		}
		return true
	}
	group.GET("/overview", func(c *gin.Context) {
		if !enabled(c) {
			return
		}
		view, err := s.Billing.Overview(c.Request.Context(), resolved(c).Tenant.ID)
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, view)
	})
	group.POST("/orders", s.rateLimit(6, "billing-order"), func(c *gin.Context) {
		if !enabled(c) {
			return
		}
		var body tenantOrderBody
		if !Decode(c, &body) {
			return
		}
		scheme := "http"
		if s.Config.Environment == "production" || s.Config.CookieSecure {
			scheme = "https"
		}
		created, err := s.Billing.CreateOrder(c.Request.Context(), billing.CreateInput{
			TenantID: resolved(c).Tenant.ID, PlanCode: body.PlanCode, Cycle: body.Cycle, IdempotencyKey: body.IdempotencyKey,
			Contact:    billing.Contact{Name: body.ContactName, Email: body.ContactEmail, Phone: body.ContactPhone},
			ReturnBase: scheme + "://" + c.Request.Host,
		})
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 201, created)
	})
	group.GET("/orders/:code", func(c *gin.Context) {
		if !enabled(c) {
			return
		}
		code, ok := orderCodeParam(c)
		if !ok {
			return
		}
		view, err := s.Billing.TenantOrderStatus(c.Request.Context(), resolved(c).Tenant.ID, code)
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, view)
	})
	group.POST("/orders/:code/cancel", func(c *gin.Context) {
		if !enabled(c) {
			return
		}
		code, ok := orderCodeParam(c)
		if !ok {
			return
		}
		view, err := s.Billing.TenantCancel(c.Request.Context(), resolved(c).Tenant.ID, code)
		if err != nil {
			billingFail(c, err)
			return
		}
		Reply(c, 200, view)
	})
}
