package classchat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type Service struct {
	Store   *tenancy.Store
	Storage *storage.Service
}
type Message struct {
	ID          uuid.UUID      `json:"id"`
	ClassID     uuid.UUID      `json:"classId"`
	SenderID    uuid.UUID      `json:"senderId"`
	Content     string         `json:"content"`
	PayloadHash string         `json:"-"`
	CreatedAt   time.Time      `json:"createdAt"`
	DeletedAt   *time.Time     `json:"-"`
	Sender      map[string]any `json:"sender" gorm:"-"`
	Attachments []Attachment   `json:"attachments" gorm:"-"`
}

func (Message) TableName() string { return "class_chat_messages" }

type Attachment struct {
	ID           uuid.UUID  `json:"id"`
	ClassID      uuid.UUID  `json:"-"`
	OwnerID      uuid.UUID  `json:"-"`
	ObjectID     uuid.UUID  `json:"-"`
	MessageID    *uuid.UUID `json:"-"`
	OriginalName string     `json:"originalName"`
	MimeType     string     `json:"mimeType"`
	Size         int64      `json:"size"`
	CreatedAt    time.Time  `json:"createdAt"`
}

func (Attachment) TableName() string { return "class_chat_attachments" }

type FileInput struct {
	FileName    string `json:"fileName"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	S3Key       string `json:"s3Key"`
}
type Send struct {
	ClassID         uuid.UUID   `json:"classId"`
	ClientMessageID uuid.UUID   `json:"clientMessageId"`
	Content         string      `json:"content"`
	Attachments     []FileInput `json:"attachments"`
}
type Query struct {
	Before, After     *time.Time
	BeforeID, AfterID uuid.UUID
	Limit             int
}

func (s *Service) within(ctx context.Context, t tenancy.Tenant, p identity.Principal, class uuid.UUID, send bool, fn func(*gorm.DB, identity.Principal) error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		p, e := identity.AuthorizeTx(tx, p, "class_chat.read")
		if e != nil {
			return e
		}
		if send && !p.Can("class_chat.send") {
			return identity.ErrForbidden
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		if e = academic.ChatParticipantTx(tx, p, class); e != nil {
			return e
		}
		return fn(tx, p)
	})
}
func hydrate(tx *gorm.DB, rows []Message) error {
	if len(rows) == 0 {
		return nil
	}
	ids := []uuid.UUID{}
	messageIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.SenderID)
		messageIDs = append(messageIDs, r.ID)
	}
	users, e := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids})
	if e != nil {
		return e
	}
	senders := make(map[uuid.UUID]map[string]any, len(users))
	for _, u := range users {
		senders[u.ID] = map[string]any{"id": u.ID, "fullName": u.FullName, "accountName": u.AccountName, "avatarUrl": u.AvatarURL, "role": u.Role}
	}
	attachments := []Attachment{}
	if e = tx.Where("message_id IN ?", messageIDs).Order("message_id,id").Find(&attachments).Error; e != nil {
		return e
	}
	byMessage := make(map[uuid.UUID][]Attachment, len(rows))
	for _, a := range attachments {
		if a.MessageID != nil {
			byMessage[*a.MessageID] = append(byMessage[*a.MessageID], a)
		}
	}
	for i := range rows {
		r := &rows[i]
		r.Attachments = []Attachment{}
		r.Sender = map[string]any{"id": r.SenderID, "fullName": "Tài khoản đã đóng", "accountName": "", "avatarUrl": nil, "role": ""}
		if sender, ok := senders[r.SenderID]; ok {
			r.Sender = sender
		}
		if files := byMessage[r.ID]; len(files) > 0 {
			r.Attachments = files
		}
	}
	return nil
}
func (s *Service) Check(ctx context.Context, t tenancy.Tenant, p identity.Principal, class uuid.UUID) error {
	return s.within(ctx, t, p, class, false, func(*gorm.DB, identity.Principal) error { return nil })
}
func (s *Service) List(ctx context.Context, t tenancy.Tenant, p identity.Principal, class uuid.UUID, in Query) ([]Message, error) {
	out := []Message{}
	if in.Limit < 1 || in.Limit > 100 || in.Before != nil && in.After != nil || in.BeforeID != uuid.Nil && in.Before == nil || in.AfterID != uuid.Nil && in.After == nil {
		return out, identity.ErrInvalid
	}
	e := s.within(ctx, t, p, class, false, func(tx *gorm.DB, p identity.Principal) error {
		q := tx.Where("class_id=? AND deleted_at IS NULL", class)
		direction := "DESC"
		at, id, op := in.Before, in.BeforeID, "<"
		if in.After != nil {
			at, id, op = in.After, in.AfterID, ">"
			direction = "ASC"
		}
		if at != nil {
			if id == uuid.Nil {
				q = q.Where("created_at "+op+" ?", *at)
			} else {
				q = q.Where("(created_at,id) "+op+" (?,?)", *at, id)
			}
		}
		if e := q.Order("created_at " + direction + ",id " + direction).Limit(in.Limit).Find(&out).Error; e != nil {
			return e
		}
		if direction == "DESC" {
			for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
				out[i], out[j] = out[j], out[i]
			}
		}
		return hydrate(tx, out)
	})
	return out, e
}
func (s *Service) Upload(ctx context.Context, t tenancy.Tenant, p identity.Principal, class uuid.UUID, in FileInput) (map[string]any, error) {
	if s.Storage == nil {
		return nil, identity.ErrStorageUnavailable
	}
	var out map[string]any
	e := s.within(ctx, t, p, class, true, func(tx *gorm.DB, p identity.Principal) error {
		v, e := s.Storage.BeginChatTx(ctx, tx, t, p.User.ID, storage.UploadInput{OriginalName: strings.TrimSpace(in.FileName), MimeType: chatContentType(in.ContentType), Size: in.Size})
		if e != nil {
			return e
		}
		a := Attachment{ID: uuid.New(), ClassID: class, OwnerID: p.User.ID, ObjectID: v.Object.ID, OriginalName: v.Object.OriginalName, MimeType: v.Object.MimeType, Size: v.Object.Size, CreatedAt: time.Now().UTC()}
		if e = tx.Create(&a).Error; e != nil {
			return e
		}
		out = map[string]any{"s3Key": a.ID, "uploadUrl": v.URL, "method": "PUT", "expiresIn": 600}
		return nil
	})
	return out, e
}
func (s *Service) Send(ctx context.Context, t tenancy.Tenant, p identity.Principal, in Send) (Message, error) {
	var out Message
	in.Content = strings.TrimSpace(in.Content)
	if in.ClientMessageID == uuid.Nil || utf8.RuneCountInString(in.Content) > 2000 || len(in.Attachments) > 5 || in.Content == "" && len(in.Attachments) == 0 {
		return out, identity.ErrInvalid
	}
	seen := map[string]bool{}
	for i := range in.Attachments {
		in.Attachments[i].FileName = strings.TrimSpace(in.Attachments[i].FileName)
		in.Attachments[i].ContentType = chatContentType(in.Attachments[i].ContentType)
		a := in.Attachments[i]
		if _, e := uuid.Parse(a.S3Key); e != nil || seen[a.S3Key] {
			return out, identity.ErrInvalid
		}
		seen[a.S3Key] = true
	}
	// Hash exact intended payload; client retains the UUID across lost acknowledgements.
	sorted := append([]FileInput{}, in.Attachments...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].S3Key < sorted[j].S3Key })
	raw, _ := json.Marshal(struct {
		Content string
		Files   []FileInput
	}{in.Content, sorted})
	h := sha256.Sum256(raw)
	digest := hex.EncodeToString(h[:])
	existing := false
	e := s.within(ctx, t, p, in.ClassID, true, func(tx *gorm.DB, p identity.Principal) error {
		e := tx.Take(&out, "id=?", in.ClientMessageID).Error
		if e == gorm.ErrRecordNotFound {
			return nil
		}
		if e != nil {
			return e
		}
		if out.ClassID != in.ClassID || out.SenderID != p.User.ID || out.PayloadHash != digest || out.DeletedAt != nil {
			return saas.ErrConflict
		}
		existing = true
		rows := []Message{out}
		if e = hydrate(tx, rows); e != nil {
			return e
		}
		out = rows[0]
		return nil
	})
	if e != nil || existing {
		return out, e
	}
	for _, a := range in.Attachments {
		if s.Storage == nil {
			return out, identity.ErrStorageUnavailable
		}
		id, _ := uuid.Parse(a.S3Key)
		var bound Attachment
		guard := func(tx *gorm.DB) error {
			p, e := identity.AuthorizeTx(tx, p, "class_chat.read")
			if e != nil {
				return e
			}
			if !p.Can("class_chat.send") {
				return identity.ErrForbidden
			}
			if e = academic.GateTx(tx, false); e != nil {
				return e
			}
			if e = academic.ChatParticipantTx(tx, p, in.ClassID); e != nil {
				return e
			}
			if e = tx.Take(&bound, "id=? AND class_id=? AND owner_id=?", id, in.ClassID, p.User.ID).Error; e != nil {
				return e
			}
			if bound.OriginalName != a.FileName || bound.MimeType != a.ContentType || bound.Size != a.Size {
				return identity.ErrInvalid
			}
			if bound.MessageID != nil && *bound.MessageID != in.ClientMessageID {
				return saas.ErrConflict
			}
			return nil
		}
		if e = s.Store.Within(ctx, t, guard); e != nil {
			return out, e
		}
		if _, e = s.Storage.ConfirmChat(ctx, t, bound.ObjectID, guard); e != nil {
			return out, e
		}
	}
	e = s.within(ctx, t, p, in.ClassID, true, func(tx *gorm.DB, p identity.Principal) error {
		// Serialize commits per room, giving reconnect cursors a monotonic order across API replicas.
		if e := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "chat:"+in.ClassID.String()).Error; e != nil {
			return e
		}
		var old Message
		e := tx.Take(&old, "id=?", in.ClientMessageID).Error
		if e == nil {
			if old.ClassID != in.ClassID || old.SenderID != p.User.ID || old.PayloadHash != digest || old.DeletedAt != nil {
				return saas.ErrConflict
			}
			rows := []Message{old}
			if e = hydrate(tx, rows); e != nil {
				return e
			}
			out = rows[0]
			return nil
		}
		if e != gorm.ErrRecordNotFound {
			return e
		}
		var now time.Time
		if e = tx.Raw("SELECT greatest(clock_timestamp(),coalesce(max(created_at)+interval '1 microsecond',clock_timestamp())) FROM class_chat_messages WHERE class_id=?", in.ClassID).Scan(&now).Error; e != nil {
			return e
		}
		out = Message{ID: in.ClientMessageID, ClassID: in.ClassID, SenderID: p.User.ID, Content: in.Content, PayloadHash: digest, CreatedAt: now}
		if e = tx.Create(&out).Error; e != nil {
			return e
		}
		for _, a := range in.Attachments {
			id, _ := uuid.Parse(a.S3Key)
			r := tx.Exec("UPDATE class_chat_attachments SET message_id=? WHERE id=? AND class_id=? AND owner_id=? AND message_id IS NULL AND original_name=? AND mime_type=? AND size=? AND object_id IN(SELECT id FROM private_objects WHERE status='READY' AND purpose='CHAT')", out.ID, id, in.ClassID, p.User.ID, a.FileName, a.ContentType, a.Size)
			if r.Error != nil {
				return r.Error
			}
			if r.RowsAffected != 1 {
				return saas.ErrConflict
			}
		}
		rows := []Message{out}
		if e = hydrate(tx, rows); e != nil {
			return e
		}
		out = rows[0]
		return nil
	})
	return out, e
}
func (s *Service) AttachmentURL(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID, preview bool) (map[string]any, error) {
	if s.Storage == nil {
		return nil, identity.ErrStorageUnavailable
	}
	var out map[string]any
	e := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		p, e := identity.AuthorizeTx(tx, p, "class_chat.read")
		if e != nil {
			return e
		}
		if e = academic.GateTx(tx, false); e != nil {
			return e
		}
		var a Attachment
		if e = tx.Take(&a, "id=? AND message_id IN(SELECT id FROM class_chat_messages WHERE deleted_at IS NULL)", id).Error; e != nil {
			return e
		}
		if e = academic.ChatParticipantTx(tx, p, a.ClassID); e != nil {
			return e
		}
		safe := a.MimeType == "image/png" || a.MimeType == "image/jpeg" || a.MimeType == "image/webp" || a.MimeType == "image/gif"
		url, e := s.Storage.AccessChatTx(ctx, tx, t, a.ObjectID, preview && safe)
		out = map[string]any{"url": url, "isPreview": preview && safe}
		return e
	})
	return out, e
}

func chatContentType(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "application/octet-stream"
	}
	return v
}
