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
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/assignments"
	"github.com/EStude-IUH/estude-backend/internal/modules/attendance"
	"github.com/EStude-IUH/estude-backend/internal/modules/billing"
	"github.com/EStude-IUH/estude-backend/internal/modules/calendar"
	"github.com/EStude-IUH/estude-backend/internal/modules/classchat"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/control"
	"github.com/EStude-IUH/estude-backend/internal/modules/docqa"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/gradebook"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/learning"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/modules/onlinesessions"
	"github.com/EStude-IUH/estude-backend/internal/modules/progress"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/modules/reporting"
	"github.com/EStude-IUH/estude-backend/internal/modules/studycoach"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/aiqueue"
	"github.com/EStude-IUH/estude-backend/internal/platform/backup"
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
	OnlineSessions *onlinesessions.Service
	Config         config.Config
	DB             *gorm.DB
	Redis          *redis.Client
	Tenants        *tenancy.Store
	Identity       *identity.Service
	Control        *control.Service
	Billing        *billing.Service
	Backups        *backup.Inventory
	Storage        *storage.Service
	Academic       *academic.Service
	Content        *content.Service
	Assignments    *assignments.Service
	QuestionBank   *questionbank.Service
	Exams          *exams.Service
	Gradebook      *gradebook.Service
	Progress       *progress.Service
	Chat           *classchat.Service
	Calendar       *calendar.Service
	Attendance     *attendance.Service
	Notifications  *notifications.Service
	AILearning     *ailearning.Service
	StudyCoach     *studycoach.Service
	DocQA          *docqa.Service
	Learning       *learning.Service
	Reporting      *reporting.Service
}

func Reply(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"success": true, "message": "Thành công", "data": data, "timestamp": time.Now().UTC().Format(time.RFC3339Nano)})
}

func Fail(c *gin.Context, status int, message string) {
	codes := map[int]string{400: "VALIDATION_FAILED", 401: "AUTH_REQUIRED", 403: "FORBIDDEN", 404: "RESOURCE_UNAVAILABLE", 409: "REVISION_CONFLICT", 413: "PAYLOAD_TOO_LARGE", 422: "BUSINESS_RULE_FAILED", 429: "RATE_LIMITED", 500: "INTERNAL_ERROR", 503: "DEPENDENCY_UNAVAILABLE"}
	code := codes[status]
	if code == "" {
		code = "INTERNAL_ERROR"
	}
	if override := c.GetString("error_code"); override != "" {
		code = override
	}
	body := gin.H{"success": false, "statusCode": status, "message": message, "errors": []string{}, "path": c.Request.URL.Path, "requestId": c.GetString("request_id"), "code": code, "timestamp": time.Now().UTC().Format(time.RFC3339Nano)}
	if issues, ok := c.Get("closure_issues"); ok {
		body["issues"] = issues
		body["errors"] = c.GetStringSlice("closure_details")
	}
	c.AbortWithStatusJSON(status, body)
}

// busyMessage tells the user where they are in the AI line and that the place is kept.
func busyMessage(b *aiqueue.BusyError) string {
	if b.OwnerLimit {
		return "Bạn đang có yêu cầu AI chờ xử lý. Vui lòng đợi yêu cầu đó hoàn tất rồi thử lại."
	}
	return fmt.Sprintf("Hệ thống AI đang xử lý các yêu cầu khác. Bạn đang ở vị trí %d trong hàng đợi (ước tính khoảng %d giây). Vui lòng thử lại, vị trí của bạn được giữ trong vài phút.", b.Position, int(b.Estimate.Round(time.Second).Seconds()))
}

func HandleError(c *gin.Context, err error) {
	var pg *pgconn.PgError
	var academicError *academic.Error
	var closureError *academic.ClosureBlockers
	var contentError *content.Error
	var aiError *ai.Error
	var busy *aiqueue.BusyError
	var limited *docqa.LimitError
	switch {
	case errors.As(err, &limited):
		c.Set("error_code", "STUDY_QA_LIMIT")
		c.Header("Retry-After", fmt.Sprintf("%d", (limited.RetryAfter(time.Now())+time.Second-1)/time.Second))
		Fail(c, 429, limited.Message())
	case errors.As(err, &busy):
		c.Set("error_code", "AI_QUEUE_BUSY")
		c.Header("Retry-After", fmt.Sprintf("%d", (busy.RetryAfter()+time.Second-1)/time.Second))
		Fail(c, 429, busyMessage(busy))
	case errors.As(err, &aiError):
		c.Set("error_code", aiError.Code)
		status := 503
		message := "Dịch vụ AI chưa sẵn sàng, vui lòng thử lại"
		if aiError.Code == "AI_TIMEOUT" {
			message = "AI xử lý quá thời gian cho phép; vui lòng thử lại hoặc giảm số câu mỗi lần tạo"
		}
		if aiError.Code == "AI_NOT_CONFIGURED" {
			message = "Chưa cấu hình Gemini cho hệ thống"
		}
		if strings.HasPrefix(aiError.Code, "PDF_") {
			status = 400
			message = "PDF không hợp lệ, quá giới hạn hoặc không có lớp văn bản"
		}
		if aiError.Code == "AI_INVALID_OUTPUT" {
			message = "Kết quả AI không đạt kiểm tra; chưa lưu câu hỏi nào"
		}
		Fail(c, status, message)
	case errors.As(err, &contentError):
		Fail(c, contentError.Status, contentError.Message)
	case errors.As(err, &closureError):
		c.Set("closure_issues", closureError.Issues)
		details := []string{}
		for _, issue := range closureError.Issues {
			for index, source := range issue.Sources {
				if index >= 10 {
					details = append(details, fmt.Sprintf("%s: còn %d mục khác", issue.Message, len(issue.Sources)-10))
					break
				}
				if row, ok := source.(map[string]any); ok {
					details = append(details, fmt.Sprintf("%s: %v", issue.Message, row["title"]))
				}
			}
		}
		c.Set("closure_details", details)
		c.Set("error_code", "ACADEMIC_CLOSURE_BLOCKED")
		Fail(c, 409, closureError.Error())
	case errors.As(err, &academicError):
		Fail(c, academicError.Status, academicError.Message)
	case errors.Is(err, control.ErrManualPlanChange):
		Fail(c, 403, control.ErrManualPlanChange.Error())
	case errors.Is(err, control.ErrAuth):
		Fail(c, 401, "Phiên quản trị không hợp lệ")
	case errors.Is(err, storage.ErrPublicAccess):
		Fail(c, 503, "Kho lưu trữ tài liệu đang cho phép truy cập công khai. Vui lòng liên hệ quản trị viên để cấu hình riêng tư.")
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
		case "P0103":
			Fail(c, 409, "Mỗi trường chỉ được cấp tối đa 3 tài khoản quản trị, bao gồm tài khoản đang khóa")
		case "P0101":
			Fail(c, 422, "Hạn mức sau lưu không đủ cho lượng đã dùng hoặc đang giữ. Khi đổi gói, cần chờ tác vụ đang giữ hoàn tất.")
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
	case errors.Is(err, identity.ErrForbidden), errors.Is(err, identity.ErrAdminPasswordReset):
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

// brandingBodyLimit fits a logo and a cover data URL in one settings save.
const brandingBodyLimit = 3 << 20

func Decode(c *gin.Context, output any) bool {
	return DecodeLimit(c, output, 1<<20)
}

// DecodeLimit is Decode with a route-specific request body cap.
func DecodeLimit(c *gin.Context, output any, limit int64) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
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
	r.Use(s.portalProxy())
	r.Use(s.cors())
	r.GET("/healthz", func(c *gin.Context) { Reply(c, 200, gin.H{"status": "ok"}) })
	r.GET("/readyz", s.ready)
	r.GET("/metrics", gin.WrapH(telemetry.Protect(os.Getenv("METRICS_TOKEN"), promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))))
	if s.Control != nil {
		s.platformRoutes(r)
		r.NoRoute(func(c *gin.Context) { Fail(c, 404, "Không tìm thấy API") })
		return r
	}
	r.GET("/api/v1/public/schools", s.publicLimit(60, 60, "school-directory"), s.schoolDirectory)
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

	api.GET("/tenant/logo", func(c *gin.Context) {
		var data []byte
		if err := s.Tenants.Within(c.Request.Context(), resolved(c).Tenant, func(tx *gorm.DB) error { return tx.Raw(`SELECT platform.tenant_logo()`).Row().Scan(&data) }); err != nil {
			HandleError(c, err)
			return
		}
		if len(data) == 0 {
			c.Status(404)
			return
		}
		c.Header("Cache-Control", "public, max-age=300, must-revalidate")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(200, "image/png", data)
	})
	api.GET("/tenant/cover", func(c *gin.Context) {
		var data []byte
		if err := s.Tenants.Within(c.Request.Context(), resolved(c).Tenant, func(tx *gorm.DB) error { return tx.Raw(`SELECT platform.tenant_cover()`).Row().Scan(&data) }); err != nil {
			HandleError(c, err)
			return
		}
		if len(data) == 0 {
			c.Status(404)
			return
		}
		c.Header("Cache-Control", "public, max-age=300, must-revalidate")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(200, "image/jpeg", data)
	})
	api.POST("/auth/:portal/login", s.rateLimit(5, "login"), s.login)
	api.POST("/auth/:portal/refresh-token", s.refresh)
	api.POST("/auth/:portal/mobile/login", s.rateLimit(5, "login"), s.mobileLogin)
	api.POST("/auth/:portal/mobile/refresh-token", s.mobileRefresh)
	protected := api.Group("", s.authenticate())
	protected.Use(func(c *gin.Context) {
		raw := c.GetHeader("X-Course-Offering-ID")
		if raw == "" {
			raw = c.Query("courseOfferingId")
		}
		if raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil || id == uuid.Nil {
				HandleError(c, identity.ErrInvalid)
				return
			}
			c.Request = c.Request.WithContext(tenancy.WithCourse(c.Request.Context(), id))
		}
		c.Next()
	})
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

	s.storageRoutes(protected)
	s.identityRoutes(api, protected)
	if s.Academic == nil {
		s.Academic = &academic.Service{Store: s.Tenants}
	}
	if s.Identity.ClassProjection == nil {
		s.Identity.ClassProjection = academic.ClassProjection
	}
	s.billingTenantRoutes(protected)
	s.academicRoutes(protected)
	s.adminToolRoutes(protected)
	if s.Content == nil {
		s.Content = &content.Service{Store: s.Tenants, Storage: s.Storage}
	}
	s.contentRoutes(protected)
	if s.Assignments == nil {
		s.Assignments = &assignments.Service{Store: s.Tenants, Storage: s.Storage}
	}
	s.Content.ActivityGuards = append(s.Content.ActivityGuards, assignments.ActivityGuard)
	s.Academic.ClosureValidators = append(s.Academic.ClosureValidators, assignments.ClosureValidator)
	s.Academic.CourseArchiveValidators = append(s.Academic.CourseArchiveValidators, assignments.CourseArchiveValidator)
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
	s.Academic.CourseArchiveValidators = append(s.Academic.CourseArchiveValidators, exams.CourseArchiveValidator)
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
	s.Academic.CourseArchiveValidators = append(s.Academic.CourseArchiveValidators, gradebook.CourseArchiveValidator)
	if s.Progress == nil {
		s.Progress = &progress.Service{Store: s.Tenants}
	}
	s.Content.ReconcileProgress = s.Progress.ReconcileTx
	s.Assignments.ReconcileProgress = s.Progress.ReconcileTx
	s.Exams.ReconcileProgress = s.Progress.ReconcileTx
	if s.Attendance == nil {
		s.Attendance = &attendance.Service{Store: s.Tenants}
	}
	if s.Notifications == nil {
		s.Notifications = &notifications.Service{Store: s.Tenants}
	}
	s.Academic.ClosureValidators = append(s.Academic.ClosureValidators, attendance.ClosureValidator)
	s.Academic.CourseArchiveValidators = append(s.Academic.CourseArchiveValidators, attendance.CourseArchiveValidator)
	if s.OnlineSessions == nil {
		s.OnlineSessions = &onlinesessions.Service{Store: s.Tenants}
	}
	s.onlineSessionRoutes(protected)
	s.Calendar = &calendar.Service{
		Store:          s.Tenants,
		Sources:        []calendar.Source{s.Content.CalendarTx, s.Assignments.CalendarTx, s.Exams.CalendarTx, s.Attendance.CalendarTx, s.OnlineSessions.CalendarTx},
		TeacherSources: []calendar.Source{s.Exams.TeacherCalendarTx, s.OnlineSessions.CalendarTx},
	}
	if s.Chat == nil {
		s.Chat = &classchat.Service{Store: s.Tenants, Storage: s.Storage}
	}
	s.chatRoutes(api, protected)
	s.Notifications.ParentExamVisible = exams.ParentNotificationTx
	s.engagementRoutes(protected)
	s.progressRoutes(protected)
	s.gradebookRoutes(protected)
	s.examRoutes(protected)
	if s.AILearning == nil {
		s.AILearning = &ailearning.Service{Store: s.Tenants, Storage: s.Storage, Bank: s.QuestionBank, Exams: s.Exams, Provider: ai.FromEnv()}
	}
	if s.AILearning.Bank == nil {
		s.AILearning.Bank = s.QuestionBank
	}
	if s.AILearning.Storage == nil {
		s.AILearning.Storage = s.Storage
	}
	if s.AILearning.Exams == nil {
		s.AILearning.Exams = s.Exams
	}
	s.aiLearningRoutes(protected)
	if s.StudyCoach == nil {
		s.StudyCoach = &studycoach.Service{Store: s.Tenants, Storage: s.Storage, Provider: s.AILearning.Provider, AI: s.AILearning, InsightsEnabled: os.Getenv("STUDY_COACH_INSIGHTS_ENABLED") == "true"}
	}
	s.studyCoachRoutes(protected)
	if s.DocQA == nil {
		s.DocQA = &docqa.Service{Store: s.Tenants, Storage: s.Storage, AI: s.AILearning}
	}
	s.docQARoutes(protected)
	if s.Learning == nil {
		s.Learning = &learning.Service{Store: s.Tenants, Exams: s.Exams, AI: s.AILearning, Storage: s.Storage}
	}
	s.Exams.LearningReviewProjection = learning.ReviewProjectionTx
	s.learningRoutes(protected)
	s.Reporting = &reporting.Service{Store: s.Tenants, Grades: s.Gradebook, Exams: s.Exams, Attendance: s.Attendance, Notifications: s.Notifications, Progress: s.Progress}
	s.reportingRoutes(protected)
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
			allowed := map[string]bool{"/api/v1/auth/me": true, "/api/v1/auth/sessions": true, "/api/v1/auth/:portal/logout": true, "/api/v1/auth/:portal/logout-all": true, "/api/v1/auth/:portal/sessions/:sessionId": true, "/api/v1/auth/:portal/first-login/request-otp": true, "/api/v1/auth/:portal/first-login/complete": true}
			if !allowed[c.FullPath()] {
				Fail(c, 403, "Cần đổi mật khẩu để tiếp tục sử dụng tài khoản")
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
		key := "estude:rate:" + resolved(c).Tenant.ID.String() + ":" + purpose + ":" + security.TokenHash(clientIP(c))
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
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Tenant-Slug, Idempotency-Key, X-Course-Offering-ID")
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
	result, err := s.Identity.Login(c.Request.Context(), resolved(c).Tenant, c.Param("portal"), input.AccountName, input.Password, c.Request.UserAgent(), clientIP(c))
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
