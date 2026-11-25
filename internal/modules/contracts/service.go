package contracts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/mailer"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxEmailAttempts = 5

var ErrNotFound = errors.New("contract not found")

// RecordAcceptance stores the buyer's click-wrap acceptance for an order. It is
// idempotent per order so a retried request cannot rewrite the first acceptance.
func RecordAcceptance(ctx context.Context, db *gorm.DB, orderID uuid.UUID, version, ip, userAgent string) error {
	if version != Version {
		return saas.ErrInvalid
	}
	return db.WithContext(ctx).Exec(`INSERT INTO platform.billing_order_terms(order_id,terms_version,accepted_ip,user_agent) VALUES(?,?,?,?) ON CONFLICT (order_id) DO NOTHING`,
		orderID, version, truncate(ip, 64), truncate(userAgent, 300)).Error
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}

var limitLabels = map[string]string{
	"ai_tokens":      "Lượt dùng AI (tokens) mỗi tháng",
	"email_messages": "Email mỗi tháng",
	"storage_bytes":  "Dung lượng lưu trữ",
}

func groupInt(value int64) string {
	text := fmt.Sprintf("%d", value)
	var out []byte
	for i, digit := range []byte(text) {
		if i > 0 && (len(text)-i)%3 == 0 {
			out = append(out, '.')
		}
		out = append(out, digit)
	}
	return string(out)
}

func formatLimit(resource string, value int64) Limit {
	label := limitLabels[resource]
	if label == "" {
		label = resource
	}
	if resource == "storage_bytes" {
		gib := float64(value) / (1 << 30)
		return Limit{Label: label, Value: strings.Replace(fmt.Sprintf("%.1f GiB", gib), ".0 GiB", " GiB", 1)}
	}
	return Limit{Label: label, Value: groupInt(value)}
}

type orderRow struct {
	ID                                             uuid.UUID
	OrderCode                                      int64
	Kind                                           string
	TenantID                                       *uuid.UUID
	SchoolName                                     *string
	ContactName, ContactEmail, ContactPhone, Cycle string
	ListAmount, CreditAmount, Amount               int64
	PaidAt                                         *time.Time
	PeriodStart, PeriodEnd                         *time.Time
	PlanID                                         uuid.UUID
	PlanCode, PlanName                             string
	AcceptedAt                                     *time.Time
	AcceptedIP                                     *string
}

// IssuePending creates the contract of one paid order that has none yet. It runs with
// the owner credentials in the provisioner loop and reports whether it did any work.
func IssuePending(ctx context.Context, db *gorm.DB, provider Party) (bool, error) {
	processed := false
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row orderRow
		result := tx.Raw(`SELECT o.id,o.order_code,o.kind,o.tenant_id,
 COALESCE((SELECT name FROM platform.tenants WHERE id=o.tenant_id),o.school_name) AS school_name,
 o.contact_name,o.contact_email,o.contact_phone,o.cycle,o.list_amount,o.credit_amount,o.amount,o.paid_at,o.period_start,o.period_end,
 o.plan_id,p.code AS plan_code,p.name AS plan_name,t.accepted_at,t.accepted_ip
FROM platform.billing_orders o JOIN platform.plans p ON p.id=o.plan_id
LEFT JOIN platform.billing_order_terms t ON t.order_id=o.id
WHERE o.status='PAID' AND EXISTS(SELECT 1 FROM platform.billing_payments bp WHERE bp.order_id=o.id AND bp.outcome='APPLIED' AND bp.created_at>=(SELECT issue_from FROM platform.contract_settings WHERE id='current'))
 AND NOT EXISTS(SELECT 1 FROM platform.contracts c WHERE c.order_id=o.id)
ORDER BY o.paid_at,o.id FOR UPDATE OF o SKIP LOCKED LIMIT 1`).Scan(&row)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		processed = true
		var limits []struct {
			Resource  string
			MaxAmount int64
		}
		if err := tx.Raw(`SELECT resource,max_amount FROM platform.plan_limits WHERE plan_id=? ORDER BY resource`, row.PlanID).Scan(&limits).Error; err != nil {
			return err
		}
		var seq int64
		if err := tx.Raw(`SELECT nextval('platform.contract_number_seq')`).Scan(&seq).Error; err != nil {
			return err
		}
		signedAt := time.Now().UTC()
		if row.PaidAt != nil {
			signedAt = *row.PaidAt
		}
		if row.AcceptedAt != nil {
			signedAt = *row.AcceptedAt
		}
		content := Content{
			Number:   fmt.Sprintf("HD-%d-%06d", signedAt.In(vietnamZone).Year(), seq),
			SignedAt: signedAt, Provider: provider,
			Customer: Party{Name: row.ContactName, Email: row.ContactEmail, Phone: row.ContactPhone},
			Kind:     row.Kind, PlanName: row.PlanName, Cycle: row.Cycle, OrderCode: row.OrderCode,
			ListAmount: row.ListAmount, Credit: row.CreditAmount, Amount: row.Amount,
			PeriodFrom: row.PeriodStart, PeriodTo: row.PeriodEnd,
		}
		if row.SchoolName != nil {
			content.SchoolName = *row.SchoolName
		}
		if row.AcceptedIP != nil {
			content.AcceptedIP = *row.AcceptedIP
		}
		for _, limit := range limits {
			content.Limits = append(content.Limits, formatLimit(limit.Resource, limit.MaxAmount))
		}
		content = Build(content)
		blob, err := json.Marshal(content)
		if err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO platform.contracts(number,order_id,tenant_id,kind,terms_version,customer_name,customer_email,customer_phone,school_name,plan_code,plan_name,cycle,list_amount,credit_amount,amount,period_start,period_end,signed_at,accepted_ip,content)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?::jsonb)`,
			content.Number, row.ID, row.TenantID, row.Kind, Version, row.ContactName, row.ContactEmail, row.ContactPhone, row.SchoolName, row.PlanCode, row.PlanName, row.Cycle,
			row.ListAmount, row.CreditAmount, row.Amount, row.PeriodStart, row.PeriodEnd, signedAt, content.AcceptedIP, string(blob)).Error
	})
	return processed, err
}

// LinkTenants attaches the school to contracts issued before it was created. The
// new-school purchase creates the school after payment, so the contract is first
// issued without a tenant.
func LinkTenants(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Exec(`UPDATE platform.contracts c SET tenant_id=o.tenant_id,school_name=COALESCE(t.name,c.school_name),updated_at=now()
FROM platform.billing_orders o LEFT JOIN platform.tenants t ON t.id=o.tenant_id
WHERE o.id=c.order_id AND c.tenant_id IS NULL AND o.tenant_id IS NOT NULL`).Error
}

type contractRow struct {
	ID            uuid.UUID
	Number        string
	CustomerEmail string
	Content       []byte
	EmailAttempts int
}

// SendPending e-mails one issued contract (PDF attached). With no sender configured
// the contract simply stays pending, so enabling SMTP later delivers the backlog.
func SendPending(ctx context.Context, db *gorm.DB, sender mailer.Sender, publicURL string) (bool, error) {
	if sender == nil {
		return false, nil
	}
	processed := false
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row contractRow
		result := tx.Raw(`SELECT id,number,customer_email,content,email_attempts FROM platform.contracts
WHERE email_status='PENDING' AND email_next_attempt_at<=now() ORDER BY email_next_attempt_at,id FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&row)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		processed = true
		var content Content
		if err := json.Unmarshal(row.Content, &content); err != nil {
			return tx.Exec(`UPDATE platform.contracts SET email_status='FAILED',email_error='BAD_CONTENT',updated_at=now() WHERE id=?`, row.ID).Error
		}
		pdf, err := RenderPDF(content)
		if err != nil {
			return tx.Exec(`UPDATE platform.contracts SET email_status='FAILED',email_error='RENDER_FAILED',updated_at=now() WHERE id=?`, row.ID).Error
		}
		sendErr := sender.Send(ctx, mailer.Message{
			ID: uuid.NewString(), To: row.CustomerEmail,
			Subject:     "Hợp đồng dịch vụ EStude số " + row.Number,
			Body:        EmailBody(content, publicURL),
			Attachments: []mailer.Attachment{{Filename: FileName(row.Number), ContentType: "application/pdf", Data: pdf}},
		})
		if sendErr == nil {
			return tx.Exec(`UPDATE platform.contracts SET email_status='SENT',email_sent_at=now(),email_attempts=email_attempts+1,email_error=NULL,updated_at=now() WHERE id=?`, row.ID).Error
		}
		var smtpErr *mailer.SendError
		retryable := !errors.As(sendErr, &smtpErr) || smtpErr.Retryable || smtpErr.Ambiguous
		attempts := row.EmailAttempts + 1
		if !retryable || attempts >= maxEmailAttempts {
			return tx.Exec(`UPDATE platform.contracts SET email_status='FAILED',email_attempts=?,email_error='SEND_FAILED',updated_at=now() WHERE id=?`, attempts, row.ID).Error
		}
		backoff := time.Duration(attempts*attempts) * 2 * time.Minute
		return tx.Exec(`UPDATE platform.contracts SET email_attempts=?,email_next_attempt_at=?,email_error='RETRYING',updated_at=now() WHERE id=?`, attempts, time.Now().Add(backoff), row.ID).Error
	})
	return processed, err
}

// FileName is the attachment name for a contract number.
func FileName(number string) string { return "Hop-dong-" + number + ".pdf" }

// EmailBody is the plain-text message that accompanies the PDF.
func EmailBody(c Content, publicURL string) string {
	base := strings.TrimRight(publicURL, "/")
	var b strings.Builder
	fmt.Fprintf(&b, "Kính gửi %s,\n\n", c.Customer.Name)
	fmt.Fprintf(&b, "Cảm ơn bạn đã %s dịch vụ EStude. Đơn hàng %d đã được thanh toán thành công.\n\n", kindName(c.Kind), c.OrderCode)
	fmt.Fprintf(&b, "Hợp đồng điện tử số %s (gói %s, %s) được đính kèm email này dưới dạng tệp PDF. Vui lòng lưu giữ để đối chiếu khi cần.\n\n", c.Number, c.PlanName, cycleName(c.Cycle))
	fmt.Fprintf(&b, "Số tiền đã thanh toán: %s.\n", Money(c.Amount))
	if base != "" {
		b.WriteString("\nCác tài liệu pháp lý đã áp dụng cho hợp đồng này (phiên bản " + c.Version + "):\n")
		fmt.Fprintf(&b, "- Điều khoản sử dụng dịch vụ: %s/legal/terms\n", base)
		fmt.Fprintf(&b, "- Chính sách bảo mật và xử lý dữ liệu cá nhân: %s/legal/privacy\n", base)
		fmt.Fprintf(&b, "- Chính sách thanh toán và hoàn tiền: %s/legal/payment-refund\n", base)
	}
	fmt.Fprintf(&b, "\nCần hỗ trợ hoặc xuất hóa đơn, vui lòng trả lời email này hoặc liên hệ %s", c.Provider.Email)
	if c.Provider.Phone != "" {
		fmt.Fprintf(&b, " / %s", c.Provider.Phone)
	}
	fmt.Fprintf(&b, ".\n\nTrân trọng,\n%s\n", c.Provider.Name)
	return b.String()
}

// SenderFromEnv builds the SMTP sender from the same variables as the API and worker.
// It returns nil when SMTP is not configured.
func SenderFromEnv() mailer.Sender {
	address := strings.TrimSpace(os.Getenv("SMTP_ADDRESS"))
	if address == "" {
		return nil
	}
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	from := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if host == "" || from == "" {
		slog.Warn("SMTP_HOST and SMTP_FROM are required; contract e-mail is disabled")
		return nil
	}
	requireTLS := os.Getenv("APP_ENV") == "production" || os.Getenv("SMTP_REQUIRE_TLS") == "true"
	return &mailer.SMTP{Address: address, Host: host, Username: os.Getenv("SMTP_USERNAME"), Password: os.Getenv("SMTP_PASSWORD"), From: from, RequireTLS: requireTLS}
}
