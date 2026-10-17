package mailer

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const Requested = "platform.mail-requested.v1"

var ErrBusy = errors.New("delivery currently leased")

type Delivery struct {
	ID                          uuid.UUID
	Recipient, Template         string
	TemplateVersion             int
	EncryptedVariables          []byte
	IdempotencyKey, PayloadHash string
	ReservationID               uuid.UUID
	Status                      string
	Attempts                    int
	NextAttemptAt               time.Time
	LeaseToken                  *uuid.UUID
	LeaseUntil                  *time.Time
	ExpiresAt, CreatedAt        time.Time
	SentAt                      *time.Time
	LastErrorCode               *string
}

func (Delivery) TableName() string { return "mail_deliveries" }

type Service struct {
	Store  *tenancy.Store
	Sender Sender
	Cipher cipher.AEAD
}

func New(store *tenancy.Store, sender Sender, key string) (*Service, error) {
	bytes, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(bytes) != 32 {
		return nil, errors.New("MAIL_ENCRYPTION_KEY requires base64 of 32 random bytes")
	}
	block, err := aes.NewCipher(bytes)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	return &Service{Store: store, Sender: sender, Cipher: gcm}, err
}

type Input struct {
	Recipient, Template, IdempotencyKey string
	Variables                           map[string]string
	ExpiresAt                           time.Time
}

func render(template string, vars map[string]string) (string, string, error) {
	switch template {
	case "otp":
		if !regexp.MustCompile(`^[0-9]{6}$`).MatchString(vars["code"]) || len(vars) != 1 {
			return "", "", saas.ErrInvalid
		}
		return "EStude verification code", "Your verification code: " + vars["code"], nil
	case "welcome":
		if len(vars["school"]) < 2 || len(vars["school"]) > 150 || len(vars) != 1 || strings.ContainsAny(vars["school"], "\r\n") {
			return "", "", saas.ErrInvalid
		}
		return "Welcome to EStude", "Welcome to " + vars["school"] + ".", nil
	default:
		return "", "", saas.ErrInvalid
	}
}
func aad(t, id uuid.UUID, template string) []byte {
	return []byte(t.String() + ":" + id.String() + ":" + template + ":v1")
}
func (s *Service) Enqueue(ctx context.Context, t tenancy.Tenant, in Input) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error { var e error; id, e = s.EnqueueTx(tx, t, in); return e })
	return id, err
}
func (s *Service) EnqueueTx(tx *gorm.DB, t tenancy.Tenant, in Input) (uuid.UUID, error) {
	var id uuid.UUID
	address, err := mail.ParseAddress(in.Recipient)
	if err != nil || address.Address != in.Recipient || strings.ContainsAny(in.Recipient, "\r\n") || len(in.IdempotencyKey) < 1 || len(in.IdempotencyKey) > 100 || !in.ExpiresAt.After(time.Now()) || in.ExpiresAt.After(time.Now().Add(24*time.Hour)) {
		return id, saas.ErrInvalid
	}
	if _, _, err := render(in.Template, in.Variables); err != nil {
		return id, err
	}
	data, err := json.Marshal(in.Variables)
	if err != nil {
		return id, err
	}
	sum := sha256.Sum256(append(append([]byte(in.Recipient+":"+in.Template+":"+in.ExpiresAt.UTC().Format(time.RFC3339Nano)+":"), data...), 0))
	digest := hex.EncodeToString(sum[:])
	err = func() error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "mail:"+in.IdempotencyKey).Error; err != nil {
			return err
		}
		var previous Delivery
		err := tx.Where("idempotency_key=?", in.IdempotencyKey).Take(&previous).Error
		if err == nil {
			if previous.PayloadHash != digest {
				return saas.ErrConflict
			}
			id = previous.ID
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		reservation, err := saas.Reserve(tx, "email_messages", 1, "mail:"+in.IdempotencyKey)
		if err != nil {
			return err
		}
		id = uuid.New()
		nonce := make([]byte, s.Cipher.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return err
		}
		encrypted := s.Cipher.Seal(nonce, nonce, data, aad(t.ID, id, in.Template))
		d := Delivery{ID: id, Recipient: in.Recipient, Template: in.Template, TemplateVersion: 1, EncryptedVariables: encrypted, IdempotencyKey: in.IdempotencyKey, PayloadHash: digest, ReservationID: reservation, Status: "PENDING", ExpiresAt: in.ExpiresAt}
		if err := tx.Create(&d).Error; err != nil {
			return err
		}
		return jobs.EmitFor(tx, Requested, "mail.v1", id, 1, uuid.New(), map[string]uuid.UUID{"deliveryId": id})
	}()
	return id, err
}
func (s *Service) Deliver(ctx context.Context, t tenancy.Tenant, id uuid.UUID) error {
	var d Delivery
	token := uuid.New()
	claimed := false
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&d).Error; err != nil {
			return err
		}
		if d.Status == "SENT" || d.Status == "CANCELLED" {
			return nil
		}
		if d.Status == "AMBIGUOUS" || d.Status == "FAILED" {
			return fmt.Errorf("delivery needs operator resolution: %w", asynq.SkipRetry)
		}
		if d.Status == "SENDING" {
			return ErrBusy
		}
		if d.NextAttemptAt.After(time.Now()) {
			return ErrBusy
		}
		if d.ExpiresAt.Before(time.Now()) {
			if err := saas.Settle(tx, d.ReservationID, false); err != nil {
				return err
			}
			return tx.Model(&d).Updates(map[string]any{"status": "CANCELLED", "encrypted_variables": []byte{}}).Error
		}
		claimed = true
		return tx.Model(&d).Updates(map[string]any{"status": "SENDING", "lease_token": token, "lease_until": time.Now().Add(time.Minute), "attempts": d.Attempts + 1}).Error
	})
	if err != nil || !claimed {
		return err
	}
	encrypted := d.EncryptedVariables
	var vars map[string]string
	if len(encrypted) < s.Cipher.NonceSize() {
		err = saas.ErrInvalid
	} else {
		var plain []byte
		plain, err = s.Cipher.Open(nil, encrypted[:s.Cipher.NonceSize()], encrypted[s.Cipher.NonceSize():], aad(t.ID, id, d.Template))
		if err == nil {
			err = json.Unmarshal(plain, &vars)
		}
	}
	var subject, body string
	if err == nil {
		subject, body, err = render(d.Template, vars)
	}
	if err == nil {
		err = s.Sender.Send(ctx, Message{ID: id.String(), To: d.Recipient, Subject: subject, Body: body})
	}
	outcome := err
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	finish := s.Store.Within(finishCtx, t, func(tx *gorm.DB) error {
		var current Delivery
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND lease_token=? AND status='SENDING'", id, token).Take(&current).Error; err != nil {
			return err
		}
		status, code := "SENT", ""
		if outcome != nil {
			var send *SendError
			switch {
			case IsAmbiguous(outcome):
				status, code = "AMBIGUOUS", "SMTP_ACCEPTANCE_UNKNOWN"
			case errors.As(outcome, &send) && send.Retryable && current.Attempts < 5 && current.ExpiresAt.After(time.Now()):
				status, code = "PENDING", "SMTP_RETRYABLE"
			default:
				status, code = "FAILED", "SMTP_FAILED"
			}
		}
		if status == "SENT" {
			if err := saas.Settle(tx, current.ReservationID, true); err != nil {
				return err
			}
		}
		if status == "FAILED" {
			if err := saas.Settle(tx, current.ReservationID, false); err != nil {
				return err
			}
		}
		updates := map[string]any{"status": status, "last_error_code": code, "lease_token": nil, "lease_until": nil, "next_attempt_at": time.Now().Add(time.Duration(1<<min(current.Attempts, 8)) * time.Second)}
		if status == "FAILED" {
			updates["encrypted_variables"] = []byte{}
		}
		if status == "SENT" {
			updates["sent_at"] = time.Now()
			updates["encrypted_variables"] = []byte{}
		}
		if err := tx.Model(&current).Updates(updates).Error; err != nil {
			return err
		}
		d.Status = status
		return nil
	})
	if finish != nil {
		return finish
	}
	if d.Status == "AMBIGUOUS" || d.Status == "FAILED" {
		return fmt.Errorf("delivery needs operator resolution: %w", asynq.SkipRetry)
	}
	return outcome
}
func (s *Service) Handle(ctx context.Context, t tenancy.Tenant, event jobs.Event) error {
	var p struct {
		DeliveryID uuid.UUID `json:"deliveryId"`
	}
	if json.Unmarshal(event.Payload, &p) != nil || p.DeliveryID != event.AggregateID {
		return asynq.SkipRetry
	}
	return s.Deliver(ctx, t, p.DeliveryID)
}

// Recover a crashed SENDING operation conservatively. It may already be accepted.
func (s *Service) Recover(ctx context.Context, t tenancy.Tenant) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Model(&Delivery{}).Where("status='SENDING' AND lease_until<now()").Updates(map[string]any{"status": "AMBIGUOUS", "last_error_code": "WORKER_LOST_AFTER_CLAIM", "lease_token": nil, "lease_until": nil}).Error
	})
}
func (s *Service) Resolve(ctx context.Context, t tenancy.Tenant, id uuid.UUID, delivered bool, operator, reason string) error {
	if operator == "" || len(reason) < 10 {
		return saas.ErrInvalid
	}
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		var d Delivery
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND status='AMBIGUOUS'", id).Take(&d).Error; err != nil {
			return err
		}
		if delivered {
			if err := saas.Settle(tx, d.ReservationID, true); err != nil {
				return err
			}
		}
		updates := map[string]any{"status": "PENDING", "next_attempt_at": time.Now()}
		if delivered {
			updates["status"] = "SENT"
			updates["sent_at"] = time.Now()
			updates["encrypted_variables"] = []byte{}
		}
		if err := tx.Model(&d).Updates(updates).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO job_operation_audits(id,event_id,action,operator,reason) VALUES(?,NULL,?,?,?)`, uuid.New(), "MAIL_RESOLVE:"+id.String(), operator, reason).Error
	})
}

// Expire pending secrets in bounded batches. Ambiguous deliveries keep their
// reservation for operator reconciliation, but never keep an expired OTP cipher.
func (s *Service) Expire(ctx context.Context, t tenancy.Tenant) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		var expired []Delivery
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("status='PENDING' AND expires_at<now()").Order("id").Limit(50).Find(&expired).Error; err != nil {
			return err
		}
		for _, d := range expired {
			if err := saas.Settle(tx, d.ReservationID, false); err != nil {
				return err
			}
			if err := tx.Model(&d).Updates(map[string]any{"status": "CANCELLED", "encrypted_variables": []byte{}}).Error; err != nil {
				return err
			}
		}
		return tx.Exec(`UPDATE mail_deliveries SET encrypted_variables=decode('','hex') WHERE id IN(SELECT id FROM mail_deliveries WHERE expires_at<now() AND octet_length(encrypted_variables)>0 LIMIT 100)`).Error
	})
}
