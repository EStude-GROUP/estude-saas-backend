package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/classchat"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/net/websocket"
	"net/http"
	"net/url"
	"time"
)

func (s *Server) chatRoutes(api, protected *gin.RouterGroup) {
	protected.GET("/classes/:id/chat/messages", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		n, ok := queryLimit(c, 40)
		if !ok {
			return
		}
		in := classchat.Query{Limit: n}
		for _, q := range []struct {
			key string
			at  **time.Time
			id  *uuid.UUID
		}{{"before", &in.Before, &in.BeforeID}, {"after", &in.After, &in.AfterID}} {
			if raw := c.Query(q.key); raw != "" {
				at, e := time.Parse(time.RFC3339Nano, raw)
				if e != nil {
					Fail(c, 400, "Mốc thời gian không hợp lệ")
					return
				}
				*q.at = &at
			}
			var ok bool
			*q.id, ok = queryUUID(c, q.key+"Id", false)
			if !ok {
				return
			}
		}
		v, e := s.Chat.List(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 200, v, e)
	})
	protected.POST("/classes/:id/chat/attachments/upload-url", func(c *gin.Context) {
		id, ok := parseID(c, "id")
		if !ok {
			return
		}
		var in classchat.FileInput
		if !Decode(c, &in) {
			return
		}
		v, e := s.Chat.Upload(c.Request.Context(), resolved(c).Tenant, principal(c), id, in)
		replyResult(c, 201, v, e)
	})
	protected.GET("/classes/chat/attachments/:attachmentId/url", func(c *gin.Context) {
		id, ok := parseID(c, "attachmentId")
		if !ok {
			return
		}
		v, e := s.Chat.AttachmentURL(c.Request.Context(), resolved(c).Tenant, principal(c), id, c.Query("preview") == "true")
		replyResult(c, 200, v, e)
	})
	api.GET("/class-chat/ws", s.chatSocket)
}

type chatFrame struct {
	ID      string          `json:"id"`
	Event   string          `json:"event"`
	Payload json.RawMessage `json:"payload"`
}

func chatFailure(err error) map[string]any {
	code, message := "INTERNAL_ERROR", "Không thể xử lý trò chuyện"
	switch {
	case errors.Is(err, identity.ErrSession), errors.Is(err, identity.ErrCredentials):
		code, message = "AUTH_REQUIRED", "Phiên chat cần được làm mới"
	case errors.Is(err, identity.ErrForbidden):
		code, message = "FORBIDDEN", "Không có quyền truy cập trò chuyện lớp"
	case errors.Is(err, identity.ErrInvalid):
		code, message = "INVALID_REQUEST", "Dữ liệu trò chuyện không hợp lệ"
	case errors.Is(err, saas.ErrConflict):
		code, message = "REVISION_CONFLICT", "Mã tin nhắn hoặc tệp đã được sử dụng"
	}
	return map[string]any{"ok": false, "code": code, "message": message}
}
func (s *Server) chatSocket(c *gin.Context) {
	t := resolved(c).Tenant
	portal := resolved(c).Portal
	// Token is sent in the first TLS-protected frame, never in a URL or access log.
	server := websocket.Server{Handshake: func(_ *websocket.Config, r *http.Request) error {
		u, e := url.Parse(r.Header.Get("Origin"))
		if e != nil || u.Host != r.Host || (u.Scheme != "http" && u.Scheme != "https") {
			return identity.ErrForbidden
		}
		return nil
	}, Handler: func(ws *websocket.Conn) {
		defer ws.Close()
		ws.MaxPayloadBytes = 64 << 10
		send := func(event, id string, payload any) error {
			_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			return websocket.JSON.Send(ws, map[string]any{"event": event, "id": id, "payload": payload})
		}
		_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		var auth struct {
			Event string `json:"event"`
			Token string `json:"token"`
		}
		if websocket.JSON.Receive(ws, &auth) != nil || auth.Event != "auth" || len(auth.Token) > 4096 {
			return
		}
		ctx, cancel := context.WithCancel(c.Request.Context())
		defer cancel()
		authenticate := func() (identity.Principal, error) {
			p, e := s.Identity.Authenticate(ctx, t, auth.Token)
			if e == nil && (p.User.RequiresFirstLoginSetup || portal != "" && identity.PortalRole(portal) != p.User.Role) {
				e = identity.ErrForbidden
			}
			return p, e
		}
		if _, e := authenticate(); e != nil {
			_ = send("connect_error", "", chatFailure(e))
			return
		}
		if send("connect", "", map[string]any{"ok": true}) != nil {
			return
		}
		frames := make(chan chatFrame, 1)
		readErr := make(chan error, 1)
		go func() {
			for {
				_ = ws.SetReadDeadline(time.Now().Add(90 * time.Second))
				var f chatFrame
				if e := websocket.JSON.Receive(ws, &f); e != nil {
					readErr <- e
					return
				}
				select {
				case frames <- f:
				case <-ctx.Done():
					return
				}
			}
		}()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		rooms := map[uuid.UUID]classchat.Query{}
		window := time.Now()
		count := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-readErr:
				return
			case <-ticker.C:
				p, e := authenticate()
				if e != nil {
					_ = send("chat:error", "", chatFailure(e))
					return
				}
				for class, q := range rooms {
					rows, e := s.Chat.List(ctx, t, p, class, q)
					if e != nil {
						delete(rooms, class)
						v := chatFailure(e)
						v["classId"] = class
						if send("chat:error", "", v) != nil {
							return
						}
						continue
					}
					for _, row := range rows {
						if send("class:message", "", row) != nil {
							return
						}
						at := row.CreatedAt
						q.After = &at
						q.AfterID = row.ID
					}
					rooms[class] = q
				}
			case f := <-frames:
				if time.Since(window) >= time.Minute {
					count = 0
					window = time.Now()
				}
				count++
				if count > 60 {
					if send("ack", f.ID, map[string]any{"ok": false, "code": "RATE_LIMITED", "message": "Bạn gửi quá nhanh; vui lòng thử lại sau"}) != nil {
						return
					}
					continue
				}
				p, e := authenticate()
				if e != nil {
					_ = send("chat:error", "", chatFailure(e))
					return
				}
				var in classchat.Send
				if json.Unmarshal(f.Payload, &in) != nil || in.ClassID == uuid.Nil {
					if f.Event == "ping" {
						if send("ack", f.ID, map[string]any{"ok": true}) != nil {
							return
						}
						continue
					}
					_ = send("ack", f.ID, chatFailure(identity.ErrInvalid))
					continue
				}
				result := map[string]any{"ok": true}
				switch f.Event {
				case "class:join":
					if len(rooms) >= 8 {
						e = identity.ErrInvalid
						break
					}
					e = s.Chat.Check(ctx, t, p, in.ClassID)
					if e == nil {
						rows, err := s.Chat.List(ctx, t, p, in.ClassID, classchat.Query{Limit: 1})
						e = err
						if e == nil {
							at := time.Time{}
							q := classchat.Query{After: &at, Limit: 100}
							if len(rows) > 0 {
								at = rows[0].CreatedAt
								q.After = &at
								q.AfterID = rows[0].ID
							}
							rooms[in.ClassID] = q
							result["classId"] = in.ClassID
						}
					}
				case "class:leave":
					delete(rooms, in.ClassID)
				case "class:message":
					if _, joined := rooms[in.ClassID]; !joined {
						e = identity.ErrForbidden
						break
					}
					var v classchat.Message
					v, e = s.Chat.Send(ctx, t, p, in)
					if e == nil {
						result["message"] = v
					}
				default:
					e = identity.ErrInvalid
				}
				if e != nil {
					result = chatFailure(e)
				}
				if send("ack", f.ID, result) != nil {
					return
				}
			}
		}
	}}
	server.ServeHTTP(c.Writer, c.Request)
}
