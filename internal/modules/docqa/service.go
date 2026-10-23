package docqa

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/ailearning"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/studycoach"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service struct {
	Store   *tenancy.Store
	Storage *storage.Service
	AI      *ailearning.Service
	// DailyLimit is the questions one student may ask per Window; 0 reads DOCQA_DAILY_LIMIT.
	DailyLimit int
}

func (s *Service) limit() int {
	if s.DailyLimit > 0 {
		return s.DailyLimit
	}
	return DailyLimit(os.Getenv)
}

// Message is one stored question and its answer.
type Message struct {
	ID              uuid.UUID  `json:"id"`
	OwnerID         uuid.UUID  `json:"-"`
	SourceKind      string     `json:"sourceKind"`
	DocumentID      uuid.UUID  `json:"documentId"`
	DocumentName    string     `json:"documentName"`
	ConversationID  uuid.UUID  `json:"conversationId"`
	ClientRequestID string     `json:"-"`
	Question        string     `json:"question"`
	Status          string     `json:"status"`
	Answer          *string    `json:"answer"`
	Citations       []Citation `json:"citations" gorm:"serializer:json;type:jsonb"`
	CreatedAt       time.Time  `json:"createdAt"`
	AnsweredAt      *time.Time `json:"answeredAt"`
}

func (Message) TableName() string { return "document_qa_messages" }

type document struct {
	ID       uuid.UUID
	RAGOwner uuid.UUID
	Name     string
	Source   storage.AISource
}

type AskInput struct {
	Question        string `json:"question"`
	ClientRequestID string `json:"clientRequestId"`
	// NewConversation starts a fresh topic instead of continuing the last one.
	NewConversation bool `json:"newConversation"`
}
type Result struct {
	Message Message `json:"message"`
	Limits  Limits  `json:"limits"`
}
type History struct {
	Document map[string]any `json:"document"`
	Messages []Message      `json:"messages"`
	Limits   Limits         `json:"limits"`
}

func invalid() error          { return identity.ErrInvalid }
func conflict(m string) error { return &academic.Error{Status: 409, Message: m} }

func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, permission string, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		actor, e := identity.AuthorizeTx(tx, p, permission)
		if e != nil {
			return e
		}
		if actor.User.Role != "STUDENT" {
			return identity.ErrForbidden
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		return fn(tx, actor)
	})
}

// resolve proves the student may ask about this document right now and returns
// its sealed source. The same call re-checks access before and after the AI run.
func resolve(tx *gorm.DB, p identity.Principal, kind string, id uuid.UUID) (document, error) {
	switch kind {
	case KindOwn:
		name, source, e := studycoach.OwnDocumentTx(tx, p.User.ID, id)
		return document{ID: id, RAGOwner: p.User.ID, Name: name, Source: source}, e
	case KindCourse:
		m, e := content.CourseDocumentTx(tx, p, id)
		if e != nil {
			return document{}, e
		}
		source, e := storage.AIContentSourceTx(tx, m.ObjectID, m.TeacherID)
		return document{ID: id, RAGOwner: m.TeacherID, Name: m.OriginalName, Source: source}, e
	}
	return document{}, invalid()
}

// usage counts the questions that currently use up the allowance: answered
// ones and ones still being processed (a stuck one stops counting after 3 min).
func usage(tx *gorm.DB, owner uuid.UUID) (int, *time.Time, error) {
	var row struct {
		Used   int
		Oldest *time.Time
	}
	e := tx.Raw(`SELECT count(*) AS used, min(created_at) AS oldest FROM document_qa_messages
WHERE owner_id=? AND created_at>now()-make_interval(secs=>?)
AND (status IN('ANSWERED','NOT_FOUND') OR (status='PENDING' AND created_at>now()-interval '3 minutes'))`, owner, Window.Seconds()).Scan(&row).Error
	return row.Used, row.Oldest, e
}

func (s *Service) limitsTx(tx *gorm.DB, owner uuid.UUID) (Limits, error) {
	used, oldest, e := usage(tx, owner)
	return newLimits(s.limit(), used, oldest), e
}

// Limits reports the student's remaining questions.
func (s *Service) Limits(ctx context.Context, t tenancy.Tenant, p identity.Principal) (Limits, error) {
	var out Limits
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, a identity.Principal) error {
		var e error
		out, e = s.limitsTx(tx, a.User.ID)
		return e
	})
	return out, e
}

// History returns the student's earlier questions about one document.
func (s *Service) History(ctx context.Context, t tenancy.Tenant, p identity.Principal, kind string, id uuid.UUID, limit int) (History, error) {
	out := History{Messages: []Message{}}
	if limit < 1 || limit > 100 {
		return out, invalid()
	}
	e := s.within(ctx, t, p, "study.read", func(tx *gorm.DB, a identity.Principal) error {
		d, e := resolve(tx, a, kind, id)
		if e != nil {
			return e
		}
		out.Document = map[string]any{"id": d.ID, "name": d.Name, "kind": kind}
		var rows []Message
		if e = tx.Where("owner_id=? AND source_kind=? AND document_id=? AND status IN('ANSWERED','NOT_FOUND')", a.User.ID, kind, id).Order("created_at DESC").Limit(limit).Find(&rows).Error; e != nil {
			return e
		}
		for i := len(rows) - 1; i >= 0; i-- { // oldest first, like a conversation
			if rows[i].Citations == nil {
				rows[i].Citations = []Citation{}
			}
			out.Messages = append(out.Messages, rows[i])
		}
		out.Limits, e = s.limitsTx(tx, a.User.ID)
		return e
	})
	return out, e
}

// Ask answers one question about a document. The question uses up one of the
// student's allowance only if an answer (or an honest "not in the document")
// is stored; a failure gives it back.
func (s *Service) Ask(ctx context.Context, t tenancy.Tenant, p identity.Principal, kind string, id uuid.UUID, in AskInput) (result Result, err error) {
	question, ok := Question(in.Question)
	if !ok || !ValidRequestID(in.ClientRequestID) || (kind != KindOwn && kind != KindCourse) {
		return result, invalid()
	}
	if s.AI == nil || s.AI.Provider == nil {
		return result, ai.ErrDisabled
	}
	if s.Storage == nil {
		return result, identity.ErrStorageUnavailable
	}
	var msg Message
	var doc document
	var turns []Turn
	replay := false
	// 1. Reserve one question under a per-student lock, so parallel requests cannot overspend.
	e := s.within(ctx, t, p, "study.create", func(tx *gorm.DB, a identity.Principal) error {
		var e error
		if doc, e = resolve(tx, a, kind, id); e != nil {
			return e
		}
		if e = tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, "docqa:"+a.User.ID.String()).Error; e != nil {
			return e
		}
		var prior Message
		e = tx.Where("owner_id=? AND client_request_id=?", a.User.ID, in.ClientRequestID).Take(&prior).Error
		switch {
		case e == nil:
			if prior.SourceKind != kind || prior.DocumentID != id || prior.Question != question {
				return conflict("Mã yêu cầu đã dùng cho câu hỏi khác")
			}
			if prior.Status != "PENDING" {
				msg, replay = prior, true
				return nil
			}
			if time.Since(prior.CreatedAt) < 3*time.Minute {
				return conflict("Câu hỏi này đang được xử lý")
			}
			if e = tx.Delete(&prior).Error; e != nil { // abandoned by a crashed request
				return e
			}
		case e != gorm.ErrRecordNotFound:
			return e
		}
		used, oldest, e := usage(tx, a.User.ID)
		if e != nil {
			return e
		}
		if limit := s.limit(); used >= limit {
			return &LimitError{Limit: limit, ResetsAt: oldest.Add(Window)}
		}
		conversation, earlier, e := conversationFor(tx, a.User.ID, kind, id, in.NewConversation)
		if e != nil {
			return e
		}
		turns = earlier
		msg = Message{ID: uuid.New(), OwnerID: a.User.ID, SourceKind: kind, DocumentID: id, DocumentName: doc.Name, ConversationID: conversation, ClientRequestID: in.ClientRequestID, Question: question, Status: "PENDING", Citations: []Citation{}, CreatedAt: time.Now().UTC()}
		return tx.Create(&msg).Error
	})
	if e != nil {
		return result, e
	}
	if !replay {
		defer func() {
			if err != nil {
				cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				defer cancel()
				_ = s.Store.Within(cleanup, t, func(tx *gorm.DB) error {
					return tx.Exec(`DELETE FROM document_qa_messages WHERE id=? AND status='PENDING'`, msg.ID).Error
				})
			}
		}()
		if err = s.answer(ctx, t, p, kind, id, doc, question, msg, turns); err != nil {
			return result, err
		}
	}
	// 2. Return the stored message with the student's updated allowance.
	e = s.within(ctx, t, p, "study.read", func(tx *gorm.DB, a identity.Principal) error {
		if e := tx.Where("id=? AND owner_id=?", msg.ID, a.User.ID).Take(&result.Message).Error; e != nil {
			return e
		}
		if result.Message.Citations == nil {
			result.Message.Citations = []Citation{}
		}
		var e error
		result.Limits, e = s.limitsTx(tx, a.User.ID)
		return e
	})
	return result, e
}

// answer retrieves passages, asks the model and stores a validated answer.
func (s *Service) answer(ctx context.Context, t tenancy.Tenant, p identity.Principal, kind string, id uuid.UUID, doc document, question string, msg Message, turns []Turn) error {
	data, e := s.Storage.ReadAISource(ctx, t, doc.Source)
	if e != nil {
		return e
	}
	chunks, e := ai.ExtractPDF(ctx, data)
	if e != nil {
		return e
	}
	guard := func(tx *gorm.DB, a identity.Principal) error {
		current, e := resolve(tx, a, kind, id)
		if e != nil {
			return e
		}
		if current.Source.ObjectID != doc.Source.ObjectID || current.Source.Hash != doc.Source.Hash {
			return conflict("Tài liệu đã thay đổi, hãy hỏi lại")
		}
		if e = tx.Where("id=? AND owner_id=? AND status='PENDING'", msg.ID, a.User.ID).Take(&Message{}).Error; e != nil {
			return conflict("Câu hỏi không còn hiệu lực")
		}
		return nil
	}
	var selected []ailearning.RAGChunk
	var verdict Validated
	base := promptBase(question, turns)
	prepare := s.AI.CourseRAG(t, p, "study.create", "STUDENT", []ailearning.RAGDocument{{ID: doc.ID, OwnerID: doc.RAGOwner, Name: doc.Name, Hash: doc.Source.Hash, Chunks: chunks}}, retrievalQuery(question, turns), guard, func(c []ailearning.RAGChunk) string {
		selected = c
		return base + "\nNguồn:\n" + ailearning.RAGJSON(c)
	})
	_, e = s.AI.JSONPrepared(ctx, t, p, "study.create", "STUDENT", "DOC_QA", "qa:"+msg.ID.String(), base, outputSchema(), guard,
		func(raw json.RawMessage) error {
			var e error
			verdict, e = validateAnswer(raw, selected, doc.ID, doc.Name)
			return e
		},
		func(tx *gorm.DB, _ json.RawMessage) error {
			status := "ANSWERED"
			if !verdict.Answerable {
				status = "NOT_FOUND"
			}
			citations, _ := json.Marshal(verdict.Citations)
			r := tx.Exec(`UPDATE document_qa_messages SET status=?,answer=?,citations=?::jsonb,answered_at=now() WHERE id=? AND owner_id=? AND status='PENDING'`, status, verdict.Answer, string(citations), msg.ID, msg.OwnerID)
			if r.Error != nil {
				return r.Error
			}
			if r.RowsAffected != 1 {
				return conflict("Câu hỏi không còn hiệu lực")
			}
			return nil
		}, prepare)
	return e
}

// conversationFor picks the conversation a new question belongs to and the
// earlier turns the model may use to understand it. It runs under the
// student's lock, so the choice is consistent for parallel requests.
func conversationFor(tx *gorm.DB, owner uuid.UUID, kind string, document uuid.UUID, forceNew bool) (uuid.UUID, []Turn, error) {
	var last Message
	e := tx.Where("owner_id=? AND source_kind=? AND document_id=? AND status IN('ANSWERED','NOT_FOUND')", owner, kind, document).Order("answered_at DESC").Take(&last).Error
	if e == gorm.ErrRecordNotFound {
		return uuid.New(), nil, nil
	}
	if e != nil {
		return uuid.Nil, nil, e
	}
	if !continues(last.AnsweredAt, time.Now().UTC(), forceNew) {
		return uuid.New(), nil, nil
	}
	var rows []Message
	if e = tx.Where("owner_id=? AND conversation_id=? AND status IN('ANSWERED','NOT_FOUND')", owner, last.ConversationID).Order("answered_at DESC").Limit(ContextTurns).Find(&rows).Error; e != nil {
		return uuid.Nil, nil, e
	}
	return last.ConversationID, turnsOf(rows), nil
}

// turnsOf turns newest-first messages into oldest-first context turns.
func turnsOf(newestFirst []Message) []Turn {
	turns := make([]Turn, 0, len(newestFirst))
	for i := len(newestFirst) - 1; i >= 0; i-- {
		m := newestFirst[i]
		answer := ""
		if m.Answer != nil {
			answer = *m.Answer
		}
		turns = append(turns, Turn{Question: m.Question, Answer: answer, NotFound: m.Status == "NOT_FOUND"})
	}
	return turns
}
