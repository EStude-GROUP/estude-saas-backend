package ailearning

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// JSON runs a small, structured generation for an owning module. Guard rechecks
// its input version before claim AND commit. Publish and quota capture share the
// final transaction; callers must acquire module locks in their guard.
func (s *Service) JSON(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission, role, kind, key, prompt string, schema any, guard func(*gorm.DB, identity.Principal) error, validate func(json.RawMessage) error, publish func(*gorm.DB, json.RawMessage) error) (out json.RawMessage, result error) {
	return s.JSONPrepared(ctx, t, p, permission, role, kind, key, prompt, schema, guard, validate, publish, nil)
}

// Preparation runs external embedding work after quota reservation and outside any transaction.
type Preparation struct {
	Budget int64
	Run    func(context.Context) (string, int64, error)
}

func (s *Service) JSONPrepared(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission, role, kind, key, prompt string, schema any, guard func(*gorm.DB, identity.Principal) error, validate func(json.RawMessage) error, publish func(*gorm.DB, json.RawMessage) error, prepare *Preparation) (out json.RawMessage, result error) {
	if s.Provider == nil {
		return nil, ai.ErrDisabled
	}
	if len(key) < 1 || len(key) > 120 || len(prompt) > 256<<10 {
		return nil, invalid("Yêu cầu phân tích vượt giới hạn")
	}
	release, e := s.acquire(ctx)
	if e != nil {
		return nil, e
	}
	defer release()
	timeout, lease := 40*time.Second, time.Minute
	if prepare != nil {
		timeout, lease = 90*time.Second, 2*time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	hash := ai.Digest([]byte(kind + "\n" + s.Provider.Model() + "\n" + prompt))
	budget := int64(len(prompt) + ai.MaxOutputTokens)
	if prepare != nil {
		if prepare.Budget < 0 || prepare.Budget > 512<<10 || prepare.Run == nil {
			return nil, invalid("Ngân sách embedding không hợp lệ")
		}
		budget += 2 * prepare.Budget
	}
	op := Operation{ID: uuid.New(), OwnerID: p.User.ID, Kind: kind, ClientKey: key, InputHash: hash, Status: "RUNNING", LeaseToken: uuid.New(), LeaseUntil: time.Now().UTC().Add(lease), Model: s.Provider.Model(), EmbeddingModel: s.Provider.EmbeddingModel(), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	replay := false
	e = s.within(ctx, t, p, permission, role, func(tx *gorm.DB, p identity.Principal) error {
		if e := guard(tx, p); e != nil {
			return e
		}
		var prior Operation
		e := tx.Where("owner_id=? AND client_key=?", p.User.ID, key).Take(&prior).Error
		if e == nil {
			if prior.InputHash != hash || prior.Status != "COMPLETED" {
				return conflict("Yêu cầu phân tích đang chạy hoặc đã kết thúc")
			}
			out = prior.Result
			replay = true
			return nil
		}
		if e != gorm.ErrRecordNotFound {
			return e
		}
		if e = capacityTx(tx); e != nil {
			return e
		}
		ok, e := saas.Entitled(tx, "ai")
		if e != nil {
			return e
		}
		if !ok {
			return saas.ErrQuota
		}
		op.ReservationID, e = saas.Reserve(tx, "ai_tokens", budget, "ai:"+op.ID.String())
		if e != nil {
			return e
		}
		return tx.Create(&op).Error
	})
	if e != nil || replay {
		return out, e
	}
	defer func() {
		if result != nil {
			cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer done()
			_ = s.failOperation(cleanup, t, op, result)
		}
	}()
	embeddingCharge := int64(0)
	if prepare != nil {
		prompt, embeddingCharge, e = prepare.Run(ctx)
		if e != nil {
			return nil, e
		}
		if embeddingCharge < 0 || embeddingCharge > prepare.Budget || len(prompt) > 256<<10 {
			return nil, ai.ErrOutput
		}
	}
	out, usage, e := s.Provider.Generate(ctx, prompt, schema)
	if e != nil {
		return nil, e
	}
	if len(out) > 256<<10 || !json.Valid(out) {
		return nil, ai.ErrOutput
	}
	if e = validate(out); e != nil {
		return nil, e
	}
	e = s.within(ctx, t, p, permission, role, func(tx *gorm.DB, p identity.Principal) error {
		if e := guard(tx, p); e != nil {
			return e
		}
		var current Operation
		if e := tx.Where("id=? AND status='RUNNING' AND lease_token=? AND lease_until>now()", op.ID, op.LeaseToken).Take(&current).Error; e != nil {
			return conflict("Phân tích đã hết quyền xử lý")
		}
		if e := publish(tx, out); e != nil {
			return e
		}
		charge := int64(usage.Input + usage.Output)
		if charge > 0 {
			charge += embeddingCharge
		}
		if usage.Input < 0 || usage.Output < 0 || charge > budget {
			return ai.ErrOutput
		}
		if charge == 0 {
			charge = budget
		}
		if e := tx.Exec("SELECT platform.settle_ai_quota(?,?)", op.ReservationID, charge).Error; e != nil {
			return e
		}
		return tx.Model(&current).Updates(map[string]any{"status": "COMPLETED", "result": out, "input_tokens": usage.Input, "output_tokens": usage.Output, "updated_at": time.Now().UTC()}).Error
	})
	return out, e
}
func capacityTx(tx *gorm.DB) error {
	if e := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_setting('role')||':ai-capacity',0))").Error; e != nil {
		return e
	}
	var n int64
	if e := tx.Raw("SELECT (SELECT count(*) FROM ai_operations WHERE status='RUNNING' AND lease_until>now())+(SELECT count(*) FROM study_generation_jobs WHERE status='PROCESSING' AND reservation_id IS NOT NULL AND lease_until>now())").Scan(&n).Error; e != nil {
		return e
	}
	if n >= 2 {
		return &academic.Error{Status: 429, Message: "Trường đang có hai tác vụ AI, vui lòng thử lại"}
	}
	return nil
}

// CapacityTx is shared with the material worker; caller holds its domain gate.
func CapacityTx(tx *gorm.DB) error { return capacityTx(tx) }
