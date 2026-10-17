package control

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"strings"
	"time"
	"unicode/utf8"
)

func (s *Service) Jobs(ctx context.Context, p Principal, tenant uuid.UUID, limit, offset int) (json.RawMessage, error) {
	var raw []byte
	if tenant == uuid.Nil || limit < 1 || limit > 100 || offset < 0 || offset > 100000 {
		return nil, saas.ErrInvalid
	}
	e := s.DB.WithContext(ctx).Raw("SELECT platform.console_jobs(?,?,?,?)", tenant, p.Session.ID, limit, offset).Row().Scan(&raw)
	return raw, e
}

type ReplayJob struct {
	ExpectedDeadLetterAt time.Time `json:"expectedDeadLetterAt"`
	Reason               string    `json:"reason"`
}

func (s *Service) ReplayJob(ctx context.Context, p Principal, tenant, id uuid.UUID, in ReplayJob) error {
	in.Reason = strings.TrimSpace(in.Reason)
	if tenant == uuid.Nil || id == uuid.Nil || in.ExpectedDeadLetterAt.IsZero() || utf8.RuneCountInString(in.Reason) < 10 || utf8.RuneCountInString(in.Reason) > 500 {
		return saas.ErrInvalid
	}
	if s.Inspector == nil {
		return errors.New("queue inspector unavailable")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT set_config('lock_timeout','2000',true),set_config('statement_timeout','10000',true)").Error; e != nil {
			return e
		}
		var raw []byte
		if e := tx.Raw("SELECT platform.console_lock_dead_job(?,?,?,?)", tenant, id, p.Session.ID, in.ExpectedDeadLetterAt).Row().Scan(&raw); e != nil {
			return e
		}
		var meta struct {
			ID        uuid.UUID
			EventType string
			Consumer  string
		}
		if e := json.Unmarshal(raw, &meta); e != nil {
			return e
		}
		event := jobs.Event{ID: meta.ID, EventType: meta.EventType, Consumer: meta.Consumer}
		info, e := s.Inspector.GetTaskInfo(jobs.Queue(event), jobs.TaskID(tenant, id))
		if e != nil && !errors.Is(e, asynq.ErrTaskNotFound) && !errors.Is(e, asynq.ErrQueueNotFound) {
			return e
		}
		if e == nil {
			if info.State != asynq.TaskStateArchived && info.State != asynq.TaskStateCompleted {
				return saas.ErrConflict
			}
			if e = s.Inspector.DeleteTask(jobs.Queue(event), jobs.TaskID(tenant, id)); e != nil {
				return e
			}
		}
		return tx.Exec("SELECT platform.console_replay_dead_job(?,?,?,?,?)", tenant, id, p.Session.ID, in.ExpectedDeadLetterAt, in.Reason).Error
	})
}
