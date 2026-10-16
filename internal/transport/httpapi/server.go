package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/platform/telemetry"
	"github.com/hibiken/asynq"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/assignments"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/modules/progress"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type Server struct {
	Config       config.Config
	DB           *gorm.DB
	Redis        *redis.Client
	Tenants      *tenancy.Store
	Identity     *identity.Service
	Control      *control.Service
	Storage      *storage.Service
	Academic     *academic.Service
	Content      *content.Service
	Assignments  *assignments.Service
	QuestionBank *questionbank.Service
	Exams        *exams.Service
	Gradebook    *gradebook.Service
	Progress     *progress.Service
}

func Reply(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"success": true, "message": "Thành công", "data": data, "timestamp": time.Now().UTC().Format(time.RFC3339Nano)})
}

func Fail(c *gin.Context, status int, message string) {
	codes := map[int]string{400: "VALIDATION_FAILED", 401: "AUTH_REQUIRED", 403: "FORBIDDEN", 404: "RESOURCE_UNAVAILABLE", 409: "REVISION_CONFLICT", 413: "PAYLOAD_TOO_LARGE", 429: "RATE_LIMITED", 500: "INTERNAL_ERROR", 503: "DEPENDENCY_UNAVAILABLE"}
	code := codes[status]
	if code == "" {
		code = "INTERNAL_ERROR"
	}
	c.AbortWithStatusJSON(status, gin.H{"success": false, "statusCode": status, "message": message, "errors": []string{}, "path": c.Request.URL.Path, "requestId": c.GetString("request_id"), "code": code, "timestamp": time.Now().UTC().Format(time.RFC3339Nano)})
}

func HandleError(c *gin.Context, err error) {
	var pg *pgconn.PgError
	var academicError *academic.Error
	var contentError *content.Error
	switch {
	case errors.As(err, &contentError):
		Fail(c, contentError.Status, contentError.Message)
	case errors.As(err, &academicError):
		Fail(c, academicError.Status, academicError.Message)
	case errors.Is(err, control.ErrAuth):
		Fail(c, 401, "Phiên quản trị không hợp lệ")
	case errors.Is(err, storage.ErrAccess), errors.Is(err, gorm.ErrRecordNotFound):
		Fail(c, 404, "Tài nguyên không khả dụng")
	case errors.Is(err, tenancy.ErrSchema):
		Fail(c, 503, "Phiên bản dữ liệu chưa sẵn sàng")
	case errors.Is(err, saas.ErrConflict):
		Fail(c, 409, "Dữ liệu đã thay đổi")
	case errors.Is(err, saas.ErrInvalid):
		Fail(c, 400, "Dữ liệu không hợp lệ")
	case errors.As(err, &pg):
		switch pg.Code {
		case "23505":
			Fail(c, 409, "Thao tác trùng hoặc dữ liệu đã thay đổi")
		case "40001":
			Fail(c, 409, "Dữ liệu đã thay đổi; hãy tải lại")
		case "P0002":
			Fail(c, 404, "Tài nguyên không khả dụng")
		case "23503":
			Fail(c, 409, "Dữ liệu tham chiếu không khả dụng hoặc vẫn đang được sử dụng")
		case "23514":
			Fail(c, 400, "Dữ liệu không thỏa điều kiện nghiệp vụ")
		case "P0001", "42501":
			Fail(c, 403, "Gói dịch vụ hoặc quota không cho phép")
		case "22023":
			Fail(c, 400, "Dữ liệu không hợp lệ")
		case "55P03", "57014":
			Fail(c, 503, "Hệ thống đang bận")
		default:
			slog.Error("database request failed", "request_id", c.GetString("request_id"), "sqlstate", pg.Code, "table", pg.TableName, "column", pg.ColumnName, "constraint", pg.ConstraintName)
			Fail(c, 500, "Không thể xử lý yêu cầu")
		}
	case errors.Is(err, identity.ErrSession), errors.Is(err, identity.ErrCredentials):
		Fail(c, 401, err.Error())
	case errors.Is(err, identity.ErrForbidden):
		Fail(c, 403, err.Error())
	case errors.Is(err, identity.ErrMailUnavailable), errors.Is(err, identity.ErrStorageUnavailable):
		Fail(c, 503, err.Error())
	case errors.Is(err, identity.ErrOTPThrottled):
		c.Header("Retry-After", "60")
		Fail(c, 429, err.Error())
	case errors.Is(err, identity.ErrInvalid), errors.Is(err, identity.ErrOTP), errors.Is(err, identity.ErrDefaultPassword):
		Fail(c, 400, err.Error())
	case errors.Is(err, tenancy.ErrUnavailable):
		Fail(c, 404, "Không tìm thấy đơn vị đang hoạt động")
	default:
		slog.Error("request failed", "request_id", c.GetString("request_id"), "route", c.FullPath())
		Fail(c, 500, "Không thể xử lý yêu cầu")
	}
}

func Decode(c *gin.Context, output any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			Fail(c, 413, "Dữ liệu vượt giới hạn")
			return false
		}
		Fail(c, 400, "JSON không hợp lệ hoặc có trường không được hỗ trợ")
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		Fail(c, 400, "Chỉ chấp nhận một JSON object")
		return false
	}
	return true
}

func (s *Server) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	if err := r.SetTrustedProxies(s.Config.TrustedProxies); err != nil {
		panic("invalid trusted proxy configuration")
	}
	r.RemoteIPHeaders = []string{"X-Forwarded-For"}
	registry := prometheus.NewRegistry()
	registry.MustRegister(prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "estude_http_requests_total", Help: "HTTP requests by bounded route and status."}, []string{"method", "route", "status"})
	registry.MustRegister(requests)
	telemetry.Register(registry, asynq.NewInspectorFromRedisClient(s.Redis))
	httpErrors := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "estude_http_errors_total", Help: "HTTP errors by bounded module and status."}, []string{"module", "status"})
	registry.MustRegister(httpErrors)
	r.Use(func(c *gin.Context) {
		id := uuid.NewString()
		c.Set("request_id", id)
		c.Header("X-Request-ID", id)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Cache-Control", "no-store")
		start := time.Now()
		defer func() {
			if recover() != nil {
				slog.Error("HTTP handler panic", "request_id", id)
				Fail(c, 500, "Không thể xử lý yêu cầu")
			}
			route := c.FullPath()
			if route == "" {
				route = "unmatched"
			}
			method := c.Request.Method
			if !map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HEAD": true, "OPTIONS": true}[method] {
				method = "OTHER"
			}
			if c.Writer.Status() >= 400 {
				module := "platform"
				if strings.HasPrefix(route, "/api/v1/auth") {
					module = "identity"
				} else if strings.HasPrefix(route, "/api/v1/storage") {
					module = "storage"
				}
				httpErrors.WithLabelValues(module, fmt.Sprint(c.Writer.Status())).Inc()
			}
			requests.WithLabelValues(method, route, fmt.Sprint(c.Writer.Status())).Inc()
			slog.Info("http request", "request_id", id, "method", c.Request.Method, "route", route, "status", c.Writer.Status(), "duration_ms", time.Since(start).Milliseconds())
		}()
		c.Next()
	})
	r.Use(s.cors())
	r.GET("/healthz", func(c *gin.Context) { Reply(c, 200, gin.H{"status": "ok"}) })
	r.GET("/readyz", s.ready)
	r.GET("/metrics", gin.WrapH(telemetry.Protect(os.Getenv("METRICS_TOKEN"), promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))))
	if s.Control != nil {
		s.platformRoutes(r)
		r.NoRoute(func(c *gin.Context) { Fail(c, 404, "Không tìm thấy API") })
		return r
	}
	r.GET("/api/v1/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		pool, err := s.DB.DB()
		if err != nil || pool.PingContext(ctx) != nil || tenancy.CheckSchema(s.DB.WithContext(ctx), "control", "platform") != nil {
			Fail(c, 503, "Cơ sở dữ liệu không sẵn sàng")
			return
		}
		Reply(c, 200, gin.H{"status": "ok", "database": "up"})
	})
	api := r.Group("/api/v1", s.resolve(), s.rateLimit(120, "api"))
	api.GET("/tenant", func(c *gin.Context) {
		t := resolved(c).Tenant
		var branding []byte
		if err := s.Tenants.Within(c.Request.Context(), t, func(tx *gorm.DB) error { return tx.Raw(`SELECT platform.tenant_branding()`).Row().Scan(&branding) }); err != nil {
			HandleError(c, err)
			return
		}
		Reply(c, 200, gin.H{"id": t.ID, "slug": t.Slug, "name": t.Name, "portal": resolved(c).Portal, "branding": json.RawMessage(branding)})
	})
	api.POST("/auth/:portal/login", s.rateLimit(5, "login"), s.login)
	api.POST("/auth/:portal/refresh-token", s.refresh)
	protected := api.Group("", s.authenticate())
	protected.GET("/auth/me", func(c *gin.Context) { Reply(c, 200, principal(c).User) })
	protected.GET("/auth/sessions", s.sessions)
	protected.POST("/auth/:portal/logout", s.logout)
	protected.POST("/auth/:portal/logout-all", s.logout)
	protected.DELETE("/auth/:portal/sessions/:sessionId", s.revoke)
	protected.GET("/permissions/me", s.permissionsMe)
	protected.GET("/permissions/catalog", Require("authorization.read"), func(c *gin.Context) {
		var data map[string]any
		_ = json.Unmarshal(identity.Catalog, &data)
		delete(data, "defaultGroups")
		Reply(c, 200, data)
	})
	protected.GET("/notifications/me", s.notifications)
	s.storageRoutes(protected)
	s.identityRoutes(api, protected)
	if s.Academic == nil {
		s.Academic = &academic.Service{Store: s.Tenants}
	}
	if s.Identity.ClassProjection == nil {
		s.Identity.ClassProjection = academic.ClassProjection
	}
	s.academicRoutes(protected)
	if s.Content == nil {
		s.Content = &content.Service{Store: s.Tenants, Storage: s.Storage}
	}
	s.contentRoutes(protected)
	if s.Assignments == nil {
		s.Assignments = &assignments.Service{Store: s.Tenants, Storage: s.Storage}
	}
	s.Content.ActivityGuards = append(s.Content.ActivityGuards, assignments.ActivityGuard)
	s.Academic.ClosureValidators = append(s.Academic.ClosureValidators, assignments.ClosureValidator)
	s.assignmentRoutes(protected)
	if s.QuestionBank == nil {
		s.QuestionBank = &questionbank.Service{Store: s.Tenants, Storage: s.Storage}
	}
	s.questionBankRoutes(protected)
	if s.Exams == nil {
		s.Exams = &exams.Service{Store: s.Tenants, Storage: s.Storage}
	}
	s.Content.ActivityGuards = append(s.Content.ActivityGuards, exams.ActivityGuard)
	s.Academic.ClosureValidators = append(s.Academic.ClosureValidators, exams.ClosureValidator)
	if s.Gradebook == nil {
		s.Gradebook = &gradebook.Service{Store: s.Tenants}
	}
	s.Gradebook.Observe = func(tx *gorm.DB, i gradebook.Item, student uuid.UUID, at time.Time) (gradebook.Observation, error) {
		if i.SourceType == "ASSIGNMENT" {
			return assignments.GradeObservationTx(tx, i, student, at)
		}
		if i.SourceType == "EXAM" {
			return exams.GradeObservationTx(tx, i, student, at)
		}
		return gradebook.Observation{}, nil
	}
	s.Gradebook.ReviewSource = func(tx *gorm.DB, i gradebook.Item, purpose string) error {
		if i.SourceType == "ASSIGNMENT" {
			return assignments.ReviewPurposeTx(tx, i, purpose)
		}
		if i.SourceType == "EXAM" {
			return exams.ReviewPurposeTx(tx, i, purpose)
		}
		return identity.ErrInvalid
	}
	s.Academic.ClosureValidators = append(s.Academic.ClosureValidators, gradebook.ClosureValidator)
	if s.Progress == nil {
		s.Progress = &progress.Service{Store: s.Tenants}
	}
	s.Content.ReconcileProgress = s.Progress.ReconcileTx
	s.Assignments.ReconcileProgress = s.Progress.ReconcileTx
	s.Exams.ReconcileProgress = s.Progress.ReconcileTx
	s.progressRoutes(protected)
	s.gradebookRoutes(protected)
	s.examRoutes(protected)
	r.NoRoute(func(c *gin.Context) { Fail(c, 404, "API chưa được triển khai trong backend Go") })
	return r
}

func (s *Server) resolve() gin.HandlerFunc {
	return func(c *gin.Context) {
		var developmentSlug string
		if s.Config.AllowTenantHeader {
			developmentSlug = c.GetHeader("X-Tenant-Slug")
		}
		// Forwarded host is deliberately ignored. Nginx preserves the validated
		// original Host; client-controlled schema names and IDs are never accepted.
		tenant, err := s.Tenants.Resolve(c.Request.Context(), c.Request.Host, developmentSlug)
		if err != nil {
			HandleError(c, err)
			return
		}
		if err := s.Tenants.Within(c.Request.Context(), tenant.Tenant, func(*gorm.DB) error { return nil }); err != nil {
			HandleError(c, err)
			return
		}
		c.Set("tenant", tenant)
		if origin := c.GetHeader("Origin"); origin != "" && !s.Config.AllowTenantHeader {
			u, err := url.Parse(origin)
			if err != nil {
				Fail(c, 403, "Origin không hợp lệ")
				return
			}
			originTenant, err := s.Tenants.Resolve(c.Request.Context(), u.Host, "")
			if err != nil || originTenant.Tenant.ID != tenant.Tenant.ID || originTenant.Portal != tenant.Portal {
				Fail(c, 403, "Origin không thuộc portal của đơn vị này")
				return
			}
		}
		c.Next()
	}
}

func (s *Server) authenticate() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if !strings.HasPrefix(header, "Bearer ") || len(header) > 4096 {
			HandleError(c, identity.ErrSession)
			return
		}
		p, err := s.Identity.Authenticate(c.Request.Context(), resolved(c).Tenant, strings.TrimPrefix(header, "Bearer "))
		if err != nil {
			HandleError(c, err)
			return
		}
		if portal := resolved(c).Portal; portal != "" && identity.PortalRole(portal) != p.User.Role {
			HandleError(c, identity.ErrForbidden)
			return
		}
		c.Set("principal", p)
		if p.User.RequiresFirstLoginSetup {
			allowed := map[string]bool{"/api/v1/auth/me": true, "/api/v1/auth/sessions": true, "/api/v1/auth/:portal/logout": true, "/api/v1/auth/:portal/logout-all": true, "/api/v1/auth/:portal/sessions/:sessionId": true, "/api/v1/auth/student/first-login/request-otp": true, "/api/v1/auth/student/first-login/complete": true}
			if !allowed[c.FullPath()] {
				Fail(c, 403, "Cần hoàn tất xác thực email và đổi mật khẩu lần đầu")
				return
			}
		}
		c.Next()
	}
}

func Require(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !principal(c).Can(permission) {
			HandleError(c, identity.ErrForbidden)
			return
		}
		c.Next()
	}
}
func resolved(c *gin.Context) tenancy.Resolved    { return c.MustGet("tenant").(tenancy.Resolved) }
func principal(c *gin.Context) identity.Principal { return c.MustGet("principal").(identity.Principal) }

const rateScript = `local n = redis.call('INCR', KEYS[1]); if n == 1 then redis.call('EXPIRE', KEYS[1], ARGV[1]) end; return n`

func (s *Server) rateLimit(limit int, purpose string) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := "estude:rate:" + resolved(c).Tenant.ID.String() + ":" + purpose + ":" + security.TokenHash(c.ClientIP())
		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		defer cancel()
		n, err := s.Redis.Eval(ctx, rateScript, []string{key}, 60).Int()
		if err != nil {
			Fail(c, 503, "Dịch vụ tạm thời không sẵn sàng")
			return
		}
		if n > limit {
			c.Header("Retry-After", "60")
			Fail(c, 429, "Quá nhiều yêu cầu, vui lòng thử lại sau")
			return
		}
		c.Next()
	}
}

func (s *Server) cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			allowed := false
			// Same-origin deployments call /api/v1 through the tenant portal.
			schemes := []string{"https"}
			if s.Config.Environment != "production" {
				schemes = append(schemes, "http")
			}
			for _, scheme := range schemes {
				if origin == scheme+"://"+c.Request.Host {
					allowed = true
				}
			}
			for _, value := range s.Config.CORSOrigins {
				allowed = allowed || value == origin
			}
			if !allowed {
				Fail(c, 403, "Origin không được phép")
				return
			}
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Tenant-Slug, Idempotency-Key")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}
}

func (s *Server) ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	pool, err := s.DB.DB()
	if err != nil || pool.PingContext(ctx) != nil || s.Redis.Ping(ctx).Err() != nil || tenancy.CheckSchema(s.DB.WithContext(ctx), "control", "platform") != nil {
		Fail(c, 503, "Hệ thống chưa sẵn sàng")
		return
	}
	if s.Storage != nil {
		if ready, ok := s.Storage.Backend.(interface{ Ready(context.Context) error }); ok {
			if err := ready.Ready(ctx); err != nil {
				Fail(c, 503, "Storage chưa sẵn sàng")
				return
			}
		}
	}
	Reply(c, 200, gin.H{"status": "ready", "database": "up", "redis": "up"})
}

func (s *Server) validPortal(c *gin.Context) bool {
	portal := c.Param("portal")
	if identity.PortalRole(portal) == "" || (resolved(c).Portal != "" && resolved(c).Portal != portal) {
		HandleError(c, identity.ErrForbidden)
		return false
	}
	return true
}

func (s *Server) login(c *gin.Context) {
	if !s.validPortal(c) {
		return
	}
	var input struct {
		AccountName string `json:"accountName"`
		Password    string `json:"password"`
	}
	if !Decode(c, &input) {
		return
	}
	result, err := s.Identity.Login(c.Request.Context(), resolved(c).Tenant, c.Param("portal"), input.AccountName, input.Password, c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		HandleError(c, err)
		return
	}
	s.setCookie(c, result.RefreshToken, result.RefreshExpiresAt)
	Reply(c, 200, result)
}

func (s *Server) refresh(c *gin.Context) {
	if !s.validPortal(c) {
		return
	}
	value, _ := c.Cookie(cookieName(c))
	result, err := s.Identity.Refresh(c.Request.Context(), resolved(c).Tenant, c.Param("portal"), value)
	if err != nil {
		if errors.Is(err, identity.ErrSession) {
			s.clearCookie(c)
		}
		HandleError(c, err)
		return
	}
	s.setCookie(c, result.RefreshToken, result.RefreshExpiresAt)
	Reply(c, 200, gin.H{"accessToken": result.AccessToken})
}

// Include tenant identity even for development on a shared API origin. Production
// cookies are additionally host-only on each tenant portal's same-origin API.
func cookieName(c *gin.Context) string {
	return c.Param("portal") + "RefreshToken_" + strings.ReplaceAll(resolved(c).Tenant.ID.String(), "-", "")
}
func (s *Server) setCookie(c *gin.Context, value string, expires time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{Name: cookieName(c), Value: value, Path: "/api/v1/auth", HttpOnly: true, Secure: s.Config.CookieSecure, SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: int(time.Until(expires).Seconds())})
}
func (s *Server) clearCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{Name: cookieName(c), Path: "/api/v1/auth", HttpOnly: true, Secure: s.Config.CookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0)})
}

func (s *Server) sessions(c *gin.Context) {
	items, err := s.Identity.Sessions(c.Request.Context(), resolved(c).Tenant, principal(c))
	if err != nil {
		HandleError(c, err)
		return
	}
	result := make([]gin.H, 0, len(items))
	for _, item := range items {
		result = append(result, gin.H{"id": item.ID, "userAgent": item.UserAgent, "ipAddress": item.IPAddress, "createdAt": item.CreatedAt, "lastUsedAt": item.LastUsedAt, "expiresAt": item.ExpiresAt, "current": item.ID == principal(c).Session.ID})
	}
	Reply(c, 200, result)
}

func (s *Server) logout(c *gin.Context) {
	if !s.validPortal(c) || identity.PortalRole(c.Param("portal")) != principal(c).User.Role {
		if !c.IsAborted() {
			HandleError(c, identity.ErrForbidden)
		}
		return
	}
	id := principal(c).Session.ID
	var target *uuid.UUID
	if strings.HasSuffix(c.FullPath(), "/logout") {
		target = &id
	}
	if err := s.Identity.Revoke(c.Request.Context(), resolved(c).Tenant, principal(c), target); err != nil {
		HandleError(c, err)
		return
	}
	s.clearCookie(c)
	Reply(c, 200, gin.H{})
}

func (s *Server) revoke(c *gin.Context) {
	if !s.validPortal(c) || identity.PortalRole(c.Param("portal")) != principal(c).User.Role {
		if !c.IsAborted() {
			HandleError(c, identity.ErrForbidden)
		}
		return
	}
	id, err := uuid.Parse(c.Param("sessionId"))
	if err != nil {
		HandleError(c, identity.ErrInvalid)
		return
	}
	if err := s.Identity.Revoke(c.Request.Context(), resolved(c).Tenant, principal(c), &id); err != nil {
		HandleError(c, err)
		return
	}
	if id == principal(c).Session.ID {
		s.clearCookie(c)
	}
	Reply(c, 200, gin.H{})
}

func (s *Server) notifications(c *gin.Context) {
	if !principal(c).Can("notifications.read") {
		HandleError(c, identity.ErrForbidden)
		return
	}
	var items []notifications.Item
	err := s.Tenants.Within(c.Request.Context(), resolved(c).Tenant, func(tx *gorm.DB) error {
		var err error
		items, err = notifications.List(tx, principal(c).User.ID)
		return err
	})
	if err != nil {
		HandleError(c, err)
		return
	}
	Reply(c, 200, items)
}
