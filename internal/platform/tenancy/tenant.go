package tenancy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrUnavailable = errors.New("tenant is not available")
var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,48}[a-z0-9]$`)
var reservedSlugs = map[string]bool{"admin": true, "api": true, "app": true, "www": true, "platform": true, "teacher": true, "student": true, "parent": true, "localhost": true, "public": true, "pg-catalog": true}

type Tenant struct {
	ID         uuid.UUID `json:"id"`
	Slug       string    `json:"slug"`
	Name       string    `json:"name"`
	SchemaName string    `json:"-"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func (Tenant) TableName() string { return "platform.tenants" }

type Resolved struct {
	Tenant Tenant
	Portal string
}
type Store struct {
	db *gorm.DB
	// OutboxCommitted, when set, runs after a Within transaction that wrote or
	// rescheduled an outbox event has committed. It is only a wake-up hint for
	// the dispatcher: it must be fast and must not fail the caller.
	OutboxCommitted func(context.Context, uuid.UUID)
}

type outboxWrites struct{ written atomic.Bool }
type outboxWritesKey struct{}

// MarkOutbox records that tx, a transaction opened by Within, wrote or
// rescheduled an outbox event. Outside Within it does nothing.
func MarkOutbox(tx *gorm.DB) {
	if tx == nil || tx.Statement == nil || tx.Statement.Context == nil {
		return
	}
	if writes, ok := tx.Statement.Context.Value(outboxWritesKey{}).(*outboxWrites); ok {
		writes.written.Store(true)
	}
}

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

func ValidSlug(slug string) bool { return slugPattern.MatchString(slug) && !reservedSlugs[slug] }
func Schema(id uuid.UUID) string { return "tenant_" + strings.ReplaceAll(id.String(), "-", "") }
func Role(id uuid.UUID) string   { return Schema(id) }

func Hostname(host string) (string, error) {
	if value, _, err := net.SplitHostPort(host); err == nil {
		host = value
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || len(host) > 253 || strings.ContainsAny(host, "/\\,@ \t\n\r:[]") {
		return "", ErrUnavailable
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || !regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$`).MatchString(label) {
			return "", ErrUnavailable
		}
	}
	return host, nil
}

func (s *Store) Resolve(ctx context.Context, host, developmentSlug string) (Resolved, error) {
	var result Resolved
	query := s.db.WithContext(ctx).Model(&Tenant{})
	if developmentSlug != "" {
		if !ValidSlug(developmentSlug) {
			return result, ErrUnavailable
		}
		if err := query.Where("slug = ? AND status = 'ACTIVE'", developmentSlug).Take(&result.Tenant).Error; err != nil {
			return result, unavailable(err)
		}
		return result, nil
	}
	host, err := Hostname(host)
	if err != nil {
		return result, err
	}
	var domain struct {
		TenantID uuid.UUID
		Portal   string
	}
	if err := s.db.WithContext(ctx).Table("platform.tenant_domains").Where("hostname = ?", host).Take(&domain).Error; err != nil {
		return result, unavailable(err)
	}
	t, err := s.ByID(ctx, domain.TenantID)
	return Resolved{Tenant: t, Portal: domain.Portal}, err
}

func (s *Store) ByID(ctx context.Context, id uuid.UUID) (Tenant, error) {
	var t Tenant
	if id == uuid.Nil {
		return t, ErrUnavailable
	}
	err := s.db.WithContext(ctx).Where("id = ? AND status = 'ACTIVE'", id).Take(&t).Error
	return t, unavailable(err)
}

// All tenant work uses a pinned transaction and a NOLOGIN tenant role. SET LOCAL
// is undone on commit/rollback, including when database/sql reuses a connection.
// Callers receive only this transaction, never a root/owner connection.
func (s *Store) Within(ctx context.Context, tenant Tenant, fn func(*gorm.DB) error) error {
	if tenant.ID == uuid.Nil || tenant.SchemaName != Schema(tenant.ID) {
		return ErrUnavailable
	}
	writes := &outboxWrites{}
	err := s.db.WithContext(context.WithValue(ctx, outboxWritesKey{}, writes)).Transaction(func(tx *gorm.DB) error {
		if err := CheckSchema(tx, "control", "platform"); err != nil {
			return err
		}
		if err := tx.Exec(`SELECT set_config('lock_timeout','2000',true),set_config('idle_in_transaction_session_timeout','15000',true)`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`SELECT pg_advisory_xact_lock_shared(hashtextextended(?, 0))`, "estude:tenant-id:"+tenant.ID.String()).Error; err != nil {
			return err
		}
		var current Tenant
		// Suspension waits for active transactions; a queued job cannot bypass it.
		if err := tx.Where("id = ? AND status = 'ACTIVE'", tenant.ID).Take(&current).Error; err != nil {
			return unavailable(err)
		}
		if current.SchemaName != Schema(current.ID) {
			return ErrUnavailable
		}
		if err := tx.Exec(`SET LOCAL ROLE "` + Role(current.ID) + `"`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`SELECT set_config('search_path', ?, true)`, `pg_catalog, "`+current.SchemaName+`", pg_temp`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`SELECT set_config('statement_timeout', '10000', true)`).Error; err != nil {
			return err
		}
		if err := CheckSchema(tx, "tenant", current.SchemaName); err != nil {
			return err
		}
		course := ""
		if id := CourseID(ctx); id != uuid.Nil {
			course = id.String()
		}
		if err := tx.Exec(`SELECT set_config('estude.request_course', ?, true), set_config('estude.work_course', ?, true), set_config('estude.actor_id','',true), set_config('estude.actor_role','',true)`, course, course).Error; err != nil {
			return err
		}
		return fn(tx)
	})
	if err == nil && writes.written.Load() && s.OutboxCommitted != nil {
		s.OutboxCommitted(ctx, tenant.ID)
	}
	return err
}

func unavailable(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrUnavailable
	}
	if err != nil {
		return fmt.Errorf("tenant lookup: %w", err)
	}
	return nil
}
