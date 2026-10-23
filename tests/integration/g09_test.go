package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/assignments"
	"github.com/EStude-IUH/estude-backend/internal/modules/attendance"
	"github.com/EStude-IUH/estude-backend/internal/modules/classchat"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/exams"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/EStude-IUH/estude-backend/internal/platform/database"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/EStude-IUH/estude-backend/internal/platform/security"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"golang.org/x/net/websocket"
	"gorm.io/gorm"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestG09Engagement(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g09.sh")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated exam test")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g09-a-"+uuid.NewString()[:8], "G09 A")
	b := provision(t, owner, "g09-b-"+uuid.NewString()[:8], "G09 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g09-jwt-", 5), JWTIssuer: "g09", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT", "late": "STUDENT", "parent": "PARENT"} {
			v, e := identity.CreateUser(tx, name, name, password, role)
			if e != nil {
				return e
			}
			if e = tx.Model(&v).Update("must_change_password", false).Error; e != nil {
				return e
			}
			users[name] = v
		}
		return nil
	}))
	for _, name := range []string{"admin", "teacher", "other", "student", "late", "parent"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "g09", "127.0.0.1")
		must(t, e)
		tokens[name] = l.AccessToken
		ps[name], e = auth.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
	}
	ac := &academic.Service{Store: store}
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := now.AddDate(0, 0, -10)
	end := start.AddDate(1, 0, 0)
	mid := start.AddDate(0, 6, 0)
	format := func(v time.Time) string { return v.Format("2006-01-02") }
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G09 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G09-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G09-10A1"), Name: g03ptr("Lớp G09")}, false)
	must(t, e)
	_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
	must(t, e)
	assignment, e := ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)
	_ = assignment
	var term academic.Term
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		return tx.Where("academic_year_id=? AND display_order=1", year.ID).Take(&term).Error
	}))
	term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	att := &attendance.Service{Store: store}
	chat := &classchat.Service{Store: store, Storage: files}
	svc := &exams.Service{Store: store, Storage: files}
	assignSvc := &assignments.Service{Store: store, Storage: files}
	router := (&httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Storage: files, Academic: ac, Attendance: att, Chat: chat, Assignments: assignSvc, Exams: svc}).Router()
	var seq atomic.Int64
	request := func(method, path, actor string, body any, tenant tenancy.Tenant) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			data, e := json.Marshal(body)
			must(t, e)
			r = bytes.NewReader(data)
		}
		req := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, r)
		role := "admin"
		if actor != "admin" && actor != "" {
			role = strings.ToLower(users[actor].Role)
		}
		req.Host = role + "." + tenant.Slug + ".localhost"
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:3210", seq.Add(1)%250+1)
		req.Header.Set("Content-Type", "application/json")
		if actor != "" {
			req.Header.Set("Authorization", "Bearer "+tokens[actor])
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	call := func(tb *testing.T, method, path, actor string, body any, status int, target any) *httptest.ResponseRecorder {
		tb.Helper()
		w := request(method, path, actor, body, a)
		if w.Code != status {
			tb.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, status, w.Body)
		}
		if target != nil {
			var env struct{ Data json.RawMessage }
			must(tb, json.Unmarshal(w.Body.Bytes(), &env))
			must(tb, json.Unmarshal(env.Data, target))
		}
		return w
	}

	today := time.Now().In(time.FixedZone("VN", 7*3600)).Format("2006-01-02")
	version := func(row attendance.Session) attendance.Version {
		n := row.ReopenedCount
		return attendance.Version{ExpectedUpdatedAt: row.UpdatedAt, ExpectedReopenedCount: &n}
	}
	reopenBody := func(row attendance.Session, reason string) map[string]any {
		v := version(row)
		return map[string]any{"expectedUpdatedAt": v.ExpectedUpdatedAt, "expectedReopenedCount": v.ExpectedReopenedCount, "reason": reason}
	}
	var session attendance.Session
	sessionPath := func(s attendance.Session) string { return "/attendance/sessions/" + s.ID.String() }
	t.Run("attendance_create_date_slot_and_snapshot", func(t *testing.T) {
		path := "/attendance/classes/" + cl.ID.String() + "/sessions"
		in := attendance.Create{SubjectID: sub.ID, Date: today, Status: "DRAFT"}
		call(t, "POST", path, "teacher", in, 201, &session)
		if session.RecipientCount != 1 {
			t.Fatal(session)
		}
		call(t, "POST", path, "teacher", in, 409, nil)
		in.Date = "2026-02-30"
		call(t, "POST", path, "teacher", in, 400, nil)
		in.Date = today
		in.StartTime = g03ptr("10:00")
		in.EndTime = g03ptr("09:00")
		call(t, "POST", path, "teacher", in, 400, nil)
		in.StartTime = nil
		in.EndTime = nil
		call(t, "POST", path, "other", in, 403, nil)
		call(t, "GET", path+"?subjectId="+sub.ID.String()+"&date="+today, "teacher", nil, 200, nil)
		var detail struct{ Students []struct{ ID uuid.UUID } }
		call(t, "GET", sessionPath(session), "teacher", nil, 200, &detail)
		if len(detail.Students) != 1 || detail.Students[0].ID != users["student"].ID {
			t.Fatal(detail)
		}
	})
	t.Run("attendance_open_and_stale_save", func(t *testing.T) {
		old := session
		call(t, "POST", sessionPath(session)+"/open", "teacher", version(session), 201, &session)
		call(t, "PUT", sessionPath(session)+"/records", "teacher", attendance.Change{Version: version(old), Records: []attendance.Mark{}}, 409, nil)
		call(t, "POST", sessionPath(session)+"/finalize", "teacher", version(session), 409, nil)
		call(t, "PUT", sessionPath(session)+"/records", "teacher", attendance.Change{Version: version(session), Records: []attendance.Mark{{StudentID: users["late"].ID, Status: "PRESENT"}}}, 403, nil)
	})
	t.Run("attendance_concurrent_tabs_cas_and_atomic_rollback", func(t *testing.T) {
		in := attendance.Change{Version: version(session), Records: []attendance.Mark{{StudentID: users["student"].ID, Status: "PRESENT"}}}
		codes := make(chan int, 2)
		var wg sync.WaitGroup
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes <- request("PUT", sessionPath(session)+"/records", "teacher", in, a).Code
			}()
		}
		wg.Wait()
		close(codes)
		ok, conflict := 0, 0
		for c := range codes {
			if c == 200 {
				ok++
			} else if c == 409 {
				conflict++
			} else {
				t.Fatal(c)
			}
		}
		if ok != 1 || conflict != 1 {
			t.Fatal(ok, conflict)
		}
		var detail struct{ Session attendance.Session }
		call(t, "GET", sessionPath(session), "teacher", nil, 200, &detail)
		session = detail.Session
		marks := []attendance.Mark{{StudentID: users["student"].ID, Status: "ABSENT"}, {StudentID: users["late"].ID, Status: "PRESENT"}}
		call(t, "PUT", sessionPath(session)+"/records", "teacher", attendance.Change{Version: version(session), Records: marks}, 403, nil)
		call(t, "POST", sessionPath(session)+"/finalize", "teacher", version(session), 201, &session)
	})
	t.Run("attendance_parent_history_and_reopen_hides_unconfirmed_marks", func(t *testing.T) {
		call(t, "GET", "/attendance/children/"+users["student"].ID.String(), "parent", nil, 403, nil)
		_, e := ac.CreateLinks(ctx, a, ps["admin"], academic.LinkInput{ParentID: users["parent"].ID, StudentIDs: []uuid.UUID{users["student"].ID}, RelationshipType: "GUARDIAN"})
		must(t, e)
		var records []map[string]any
		call(t, "GET", "/attendance/me", "student", nil, 200, &records)
		if len(records) != 1 || records[0]["status"] != "PRESENT" {
			t.Fatal(records)
		}
		call(t, "GET", "/attendance/children/"+users["student"].ID.String(), "parent", nil, 200, nil)
		call(t, "POST", sessionPath(session)+"/reopen", "teacher", reopenBody(session, "Sửa thông tin"), 201, &session)
		call(t, "GET", "/attendance/me", "student", nil, 200, &records)
		if records[0]["status"] != "UNDER_REVIEW" || records[0]["note"] != "" || records[0]["markedAt"] != nil {
			t.Fatal(records)
		}
		call(t, "PUT", sessionPath(session)+"/records", "teacher", attendance.Change{Version: version(session), Records: []attendance.Mark{}}, 400, nil)
		var changed struct {
			UpdatedAt     time.Time
			ReopenedCount int
		}
		call(t, "PUT", sessionPath(session)+"/records", "teacher", attendance.Change{Version: version(session), Records: []attendance.Mark{{StudentID: users["student"].ID, Status: "LATE", Note: "Đến muộn"}}, Reason: "Bổ sung minh chứng"}, 200, &changed)
		session.UpdatedAt = changed.UpdatedAt
		session.ReopenedCount = changed.ReopenedCount
		call(t, "POST", sessionPath(session)+"/finalize", "teacher", version(session), 201, &session)
		call(t, "GET", sessionPath(session)+"/audit", "teacher", nil, 200, nil)
	})
	t.Run("notifications_audience_read_owner_and_retry_deduplication", func(t *testing.T) {
		var sent struct {
			ID             uuid.UUID
			RecipientCount int
		}
		in := map[string]any{"classId": cl.ID, "subjectId": sub.ID, "audience": "STUDENTS", "title": "Thông báo lớp", "message": "Nội dung"}
		call(t, "POST", "/notifications/class", "teacher", in, 201, &sent)
		if sent.RecipientCount != 1 {
			t.Fatal(sent)
		}
		call(t, "POST", "/notifications/class", "other", in, 403, nil)
		call(t, "PATCH", "/notifications/"+sent.ID.String()+"/read", "other", nil, 404, nil)
		call(t, "PATCH", "/notifications/"+sent.ID.String()+"/read", "student", nil, 200, nil)
		var mine []notifications.Item
		call(t, "GET", "/notifications/me", "student", nil, 200, &mine)
		if mine[0].ID != sent.ID || mine[0].ReadAt == nil || mine[0].SenderName == "" {
			t.Fatal(mine)
		}
		first := *mine[0].ReadAt
		call(t, "PATCH", "/notifications/"+sent.ID.String()+"/read", "student", nil, 200, nil)
		call(t, "GET", "/notifications/me", "student", nil, 200, &mine)
		if !mine[0].ReadAt.Equal(first) {
			t.Fatal("readAt changed")
		}
		in["audience"] = "PARENTS"
		call(t, "POST", "/notifications/class", "teacher", in, 201, &sent)
		if sent.RecipientCount != 1 {
			t.Fatal(sent)
		}
		call(t, "POST", "/notifications/system", "teacher", map[string]any{"title": "System", "message": "hello"}, 403, nil)
		call(t, "POST", "/notifications/system", "admin", map[string]any{"targetRole": "STUDENT", "title": "System", "message": "hello"}, 201, &sent)
		if sent.RecipientCount != 2 {
			t.Fatal(sent)
		}
		id := uuid.New()
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			for range 2 {
				if e := notifications.AssignmentTx(tx, id, users["student"].ID, uuid.New(), "event", "dedupe", false); e != nil {
					return e
				}
			}
			var n int64
			if e := tx.Table("notifications").Where("id=?", id).Count(&n).Error; e != nil {
				return e
			}
			if n != 1 {
				t.Fatal(n)
			}
			return nil
		}))
	})
	t.Run("tenant_isolation_and_current_permission_checks", func(t *testing.T) {
		for _, path := range []string{sessionPath(session), "/notifications/me", "/student/calendar?from=" + today + "&to=" + today, "/classes/" + cl.ID.String() + "/chat/messages"} {
			if w := request("GET", path, "student", nil, b); w.Code == 200 {
				t.Fatal(path, w.Body)
			}
		}
		call(t, "GET", sessionPath(session), "student", nil, 403, nil)
		call(t, "GET", "/student/calendar?from="+today+"&to="+today, "teacher", nil, 403, nil)
		call(t, "GET", "/student/calendar?from=2026-02-30&to="+today, "student", nil, 400, nil)
		call(t, "GET", "/student/calendar?from=2026-01-01&to=2026-04-01", "student", nil, 400, nil)
		call(t, "GET", "/student/calendar?from="+today+"&to="+today, "student", nil, 200, nil)
	})
	t.Run("chat_http_history_keyset_and_payload_idempotency", func(t *testing.T) {
		call(t, "GET", "/classes/"+cl.ID.String()+"/chat/messages", "student", nil, 200, nil)
		call(t, "GET", "/classes/"+cl.ID.String()+"/chat/messages?beforeId="+uuid.NewString(), "student", nil, 400, nil)
		call(t, "GET", "/classes/"+cl.ID.String()+"/chat/messages", "other", nil, 403, nil)
		call(t, "GET", "/classes/"+cl.ID.String()+"/chat/messages", "admin", nil, 403, nil)
		in := classchat.Send{ClassID: cl.ID, ClientMessageID: uuid.New(), Content: "Chào lớp"}
		one, e := chat.Send(ctx, a, ps["teacher"], in)
		must(t, e)
		two, e := chat.Send(ctx, a, ps["teacher"], in)
		must(t, e)
		if one.ID != two.ID || two.Sender["fullName"] == nil {
			t.Fatal(one, two)
		}
		in.Content = "Khác"
		_, e = chat.Send(ctx, a, ps["teacher"], in)
		if e == nil {
			t.Fatal("payload reused")
		}
		in.ClientMessageID = uuid.New()
		_, e = chat.Send(ctx, a, ps["student"], in)
		must(t, e)
		var rows []classchat.Message
		call(t, "GET", "/classes/"+cl.ID.String()+"/chat/messages?limit=1", "student", nil, 200, &rows)
		if len(rows) != 1 || rows[0].ID == one.ID {
			t.Fatal(rows)
		}
		q := "?before=" + url.QueryEscape(rows[0].CreatedAt.Format(time.RFC3339Nano)) + "&beforeId=" + rows[0].ID.String()
		call(t, "GET", "/classes/"+cl.ID.String()+"/chat/messages"+q, "student", nil, 200, &rows)
		if len(rows) != 1 || rows[0].ID != one.ID {
			t.Fatal(rows)
		}
	})
	t.Run("chat_private_attachment_upload_seal_and_access", func(t *testing.T) {
		var up struct {
			S3Key     string
			UploadURL string
		}
		data := []byte("chat private evidence\n")
		path := "/classes/" + cl.ID.String() + "/chat/attachments/upload-url"
		in := classchat.FileInput{FileName: "evidence.txt", ContentType: "text/plain", Size: int64(len(data))}
		call(t, "POST", path, "teacher", in, 201, &up)
		r, e := http.NewRequest("PUT", up.UploadURL, bytes.NewReader(data))
		must(t, e)
		r.Header.Set("Content-Type", "text/plain")
		res, e := http.DefaultClient.Do(r)
		must(t, e)
		res.Body.Close()
		if res.StatusCode/100 != 2 {
			t.Fatal(res.StatusCode)
		}
		in.S3Key = up.S3Key
		m, e := chat.Send(ctx, a, ps["teacher"], classchat.Send{ClassID: cl.ID, ClientMessageID: uuid.New(), Attachments: []classchat.FileInput{in}})
		must(t, e)
		if len(m.Attachments) != 1 {
			t.Fatal(m)
		}
		var attachmentQueries atomic.Int64
		callback := "g09_chat_batch_attachments"
		must(t, db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
			if tx.Statement.Table == "class_chat_attachments" {
				attachmentQueries.Add(1)
			}
		}))
		var history []classchat.Message
		call(t, "GET", "/classes/"+cl.ID.String()+"/chat/messages?limit=40", "student", nil, 200, &history)
		must(t, db.Callback().Query().Remove(callback))
		if len(history) < 3 || attachmentQueries.Load() != 1 {
			t.Fatalf("history must hydrate attachments in one query, messages=%d queries=%d", len(history), attachmentQueries.Load())
		}
		for _, row := range history {
			if row.Sender["fullName"] == nil || row.Attachments == nil {
				t.Fatal("missing message presentation", row.ID)
			}
			if row.ID == m.ID {
				if len(row.Attachments) != 1 || row.Attachments[0].ID != m.Attachments[0].ID {
					t.Fatal("wrong attachment mapping", row.ID)
				}
			} else if len(row.Attachments) != 0 {
				t.Fatal("attachment leaked to another message", row.ID)
			}
		}
		id := m.Attachments[0].ID.String()
		var access struct {
			URL       string
			IsPreview bool
		}
		call(t, "GET", "/classes/chat/attachments/"+id+"/url?preview=true", "student", nil, 200, &access)
		if access.IsPreview {
			t.Fatal("text preview")
		}
		res, e = http.Get(access.URL)
		must(t, e)
		got, e := io.ReadAll(res.Body)
		res.Body.Close()
		must(t, e)
		if !bytes.Equal(got, data) {
			t.Fatal(string(got))
		}
		call(t, "GET", "/classes/chat/attachments/"+id+"/url", "other", nil, 403, nil)
		call(t, "GET", "/storage/objects/"+up.S3Key+"/url", "teacher", nil, 404, nil)
		_, e = chat.Send(ctx, a, ps["student"], classchat.Send{ClassID: cl.ID, ClientMessageID: uuid.New(), Attachments: []classchat.FileInput{in}})
		if e == nil {
			t.Fatal("foreign attachment")
		}
	})
	t.Run("websocket_join_ack_send_reconnect_and_origin", func(t *testing.T) {
		server := httptest.NewServer(router)
		defer server.Close()
		dial := func(actor string) *websocket.Conn {
			host := actor + "." + a.Slug + ".localhost"
			cfg, e := websocket.NewConfig("ws://"+host+"/api/v1/class-chat/ws", "http://"+host)
			must(t, e)

			cfg.Dialer = &net.Dialer{}
			conn, e := net.Dial("tcp", strings.TrimPrefix(server.URL, "http://"))
			must(t, e)
			ws, e := websocket.NewClient(cfg, conn)
			must(t, e)
			t.Cleanup(func() { ws.Close() })
			must(t, websocket.JSON.Send(ws, map[string]any{"event": "auth", "token": tokens[actor]}))
			var frame map[string]any
			must(t, websocket.JSON.Receive(ws, &frame))
			if frame["event"] != "connect" {
				t.Fatal(frame)
			}
			return ws
		}
		student := dial("student")
		teacher := dial("teacher")
		send := func(ws *websocket.Conn, id, event string, payload any) map[string]any {
			must(t, websocket.JSON.Send(ws, map[string]any{"id": id, "event": event, "payload": payload}))
			_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
			for {
				var v map[string]any
				must(t, websocket.JSON.Receive(ws, &v))
				if v["event"] == "ack" && v["id"] == id {
					return v["payload"].(map[string]any)
				}
			}
		}
		if v := send(student, "join", "class:join", map[string]any{"classId": cl.ID}); v["ok"] != true {
			t.Fatal(v)
		}
		in := classchat.Send{ClassID: cl.ID, ClientMessageID: uuid.New(), Content: "Socket message"}
		if v := send(teacher, "denied", "class:message", in); v["ok"] != false {
			t.Fatal(v)
		}
		send(teacher, "join", "class:join", map[string]any{"classId": cl.ID})
		v := send(teacher, "send", "class:message", in)
		if v["ok"] != true {
			t.Fatal(v)
		}
		_ = student.SetReadDeadline(time.Now().Add(5 * time.Second))
		var frame map[string]any
		must(t, websocket.JSON.Receive(student, &frame))
		if frame["event"] != "class:message" || frame["payload"].(map[string]any)["id"] != in.ClientMessageID.String() {
			t.Fatal(frame)
		}
		again := send(teacher, "retry", "class:message", in)
		if again["message"].(map[string]any)["id"] != in.ClientMessageID.String() {
			t.Fatal(again)
		}
		send(student, "leave", "class:leave", map[string]any{"classId": cl.ID})
		student.Close()
		student = dial("student")
		send(student, "join2", "class:join", map[string]any{"classId": cl.ID})
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, true)
		must(t, e)
		_ = student.SetReadDeadline(time.Now().Add(5 * time.Second))
		must(t, websocket.JSON.Receive(student, &frame))
		if frame["event"] != "chat:error" {
			t.Fatal(frame)
		}
		call(t, "GET", "/classes/"+cl.ID.String()+"/chat/messages", "student", nil, 403, nil)
		_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
		must(t, e)
		send(student, "rejoin-after-enrollment", "class:join", map[string]any{"classId": cl.ID})
		// Recheck permissions of a peer that already joined, before further delivery.
		policy, e := auth.Policy(ctx, a)
		must(t, e)
		empty := []uuid.UUID{}
		changed, e := auth.AssignGroups(ctx, a, ps["admin"], users["student"].ID, policy.Revision, &empty)
		must(t, e)
		_ = student.SetReadDeadline(time.Now().Add(5 * time.Second))
		must(t, websocket.JSON.Receive(student, &frame))
		if frame["event"] != "chat:error" {
			t.Fatal(frame)
		}
		_, e = auth.AssignGroups(ctx, a, ps["admin"], users["student"].ID, changed.Revision, nil)
		must(t, e)
		student.Close()
		student = dial("student")
		send(student, "join3", "class:join", map[string]any{"classId": cl.ID})
		sessionID := ps["student"].Session.ID
		must(t, auth.Revoke(ctx, a, ps["student"], &sessionID))
		_ = student.SetReadDeadline(time.Now().Add(5 * time.Second))
		must(t, websocket.JSON.Receive(student, &frame))
		if frame["event"] != "chat:error" || frame["payload"].(map[string]any)["code"] != "AUTH_REQUIRED" {
			t.Fatal(frame)
		}
		l, e := auth.Login(ctx, a, "student", "student", password, "g09", "127.0.0.1")
		must(t, e)
		tokens["student"] = l.AccessToken
		ps["student"], e = auth.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
		student.Close()
		student = dial("student")
		for i := 0; i < 61; i++ {
			v := send(student, fmt.Sprint(i), "class:leave", map[string]any{"classId": cl.ID})
			if i == 60 && v["code"] != "RATE_LIMITED" {
				t.Fatal(v)
			}
		}
		host := "student-" + a.Slug + ".localhost"
		bad, e := websocket.NewConfig("ws://"+host+"/api/v1/class-chat/ws", "http://student.other.localhost")
		must(t, e)
		conn, e := net.Dial("tcp", strings.TrimPrefix(server.URL, "http://"))
		must(t, e)
		defer conn.Close()
		if ws, e := websocket.NewClient(bad, conn); e == nil {
			ws.Close()
			t.Fatal("foreign origin allowed")
		}

	})
	t.Run("current_permissions_calendar_and_notification_isolation_same_ids", func(t *testing.T) {
		policy, e := auth.Policy(ctx, a)
		must(t, e)
		empty := []uuid.UUID{}
		changed, e := auth.AssignGroups(ctx, a, ps["admin"], users["student"].ID, policy.Revision, &empty)
		must(t, e)
		if changed.AutomaticNotification.RecipientCount != 1 {
			t.Fatal("incorrect affected audience", changed.AutomaticNotification)
		}
		call(t, "GET", "/student/calendar?from="+today+"&to="+today, "student", nil, 403, nil)
		call(t, "GET", "/notifications/me", "student", nil, 403, nil)
		if e = chat.Check(ctx, a, ps["student"], cl.ID); e == nil {
			t.Fatal("stale permission snapshot")
		}
		_, e = auth.AssignGroups(ctx, a, ps["admin"], users["student"].ID, changed.Revision, nil)
		must(t, e)
		id := uuid.New()
		must(t, store.Within(ctx, b, func(tx *gorm.DB) error {
			clone := users["student"]
			if e := tx.Create(&clone).Error; e != nil {
				return e
			}
			return tx.Exec("INSERT INTO notifications(id,notification_id,recipient_id,kind,title,message) VALUES(?,?,?,'SYSTEM','Tenant B','Private B')", id, id, clone.ID).Error
		}))
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO notifications(id,notification_id,recipient_id,kind,title,message) VALUES(?,?,?,'SYSTEM','Tenant A','Private A')", id, id, users["student"].ID).Error
		}))
		login, e := auth.Login(ctx, b, "student", "student", password, "g09", "127.0.0.1")
		must(t, e)
		pb, e := auth.Authenticate(ctx, b, login.AccessToken)
		must(t, e)
		n := &notifications.Service{Store: store}
		_, e = n.Read(ctx, b, pb, id)
		must(t, e)
		items, e := n.Mine(ctx, a, ps["student"], 100)
		must(t, e)
		found := false
		for _, item := range items {
			if item.ID == id {
				found = true
				if item.ReadAt != nil || item.Title != "Tenant A" {
					t.Fatal("tenant leaked", item)
				}
			}
		}
		if !found {
			t.Fatal("missing A notification")
		}
		e = store.Within(ctx, a, func(tx *gorm.DB) error { return tx.Exec("UPDATE attendance_audits SET reason='tamper'").Error })
		if e == nil {
			t.Fatal("audit mutable")
		}
	})

	t.Run("attendance_frozen_roster_and_closure_lock", func(t *testing.T) {
		_, e := ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["late"].ID, false, false)
		must(t, e)
		var detail struct{ Students []any }
		call(t, "GET", sessionPath(session), "teacher", nil, 200, &detail)
		if len(detail.Students) != 1 {
			t.Fatal("roster changed")
		}
		call(t, "POST", sessionPath(session)+"/reopen", "teacher", reopenBody(session, "Kiểm tra khóa"), 201, &session)
		_, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("COMPLETED")}, false)
		if e == nil {
			t.Fatal("closure ignored attendance")
		}
		call(t, "POST", sessionPath(session)+"/finalize", "teacher", version(session), 201, &session)
		term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("COMPLETED")}, false)
		must(t, e)
		term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("LOCKED")}, false)
		must(t, e)
		call(t, "POST", sessionPath(session)+"/reopen", "teacher", reopenBody(session, "Không được sửa"), 409, nil)
		call(t, "GET", "/attendance/me", "student", nil, 200, nil)
	})
}

func TestG09Calendar(t *testing.T) {
	dsn := os.Getenv("ESTUDE_TEST_OWNER_URL")
	if dsn == "" {
		t.Skip("run scripts/test-g09.sh")
	}
	u, e := url.Parse(dsn)
	if e != nil || u.Path != "/estude_saas_test" || os.Getenv("ESTUDE_INTEGRATION_ISOLATED") != "1" {
		t.Fatal("refusing non-isolated exam test")
	}
	ctx := context.Background()
	owner, e := database.Open(dsn)
	must(t, e)
	defer database.Close(owner)
	must(t, tenancy.MigrateControl(ctx, owner))
	a := provision(t, owner, "g09-a-"+uuid.NewString()[:8], "G09 A")
	b := provision(t, owner, "g09-b-"+uuid.NewString()[:8], "G09 B")
	u.User = url.UserPassword("estude_api", "local_api_password")
	db, e := database.Open(u.String())
	must(t, e)
	defer database.Close(db)
	store := tenancy.NewStore(db)
	cache, _, e := jobs.Redis(os.Getenv("ESTUDE_TEST_REDIS_URL"))
	must(t, e)
	defer cache.Close()
	cfg := config.Config{Environment: "development", JWTSecret: strings.Repeat("g09-jwt-", 5), JWTIssuer: "g09", JWTAudience: "school", AccessTTL: time.Hour, SessionTTL: time.Hour}
	auth := &identity.Service{Store: store, Config: cfg, Tokens: security.Tokens{Config: cfg}}
	users := map[string]identity.User{}
	ps := map[string]identity.Principal{}
	tokens := map[string]string{}
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		for name, role := range map[string]string{"teacher": "TEACHER", "other": "TEACHER", "student": "STUDENT", "late": "STUDENT", "parent": "PARENT"} {
			v, e := identity.CreateUser(tx, name, name, password, role)
			if e != nil {
				return e
			}
			if e = tx.Model(&v).Update("must_change_password", false).Error; e != nil {
				return e
			}
			users[name] = v
		}
		return nil
	}))
	for _, name := range []string{"admin", "teacher", "other", "student", "late", "parent"} {
		role := "admin"
		if name != "admin" {
			role = strings.ToLower(users[name].Role)
		}
		l, e := auth.Login(ctx, a, role, name, password, "g09", "127.0.0.1")
		must(t, e)
		tokens[name] = l.AccessToken
		ps[name], e = auth.Authenticate(ctx, a, l.AccessToken)
		must(t, e)
	}
	ac := &academic.Service{Store: store}
	now := time.Now().UTC().Truncate(time.Microsecond)
	start := now.AddDate(0, 0, -10)
	end := start.AddDate(1, 0, 0)
	mid := start.AddDate(0, 6, 0)
	format := func(v time.Time) string { return v.Format("2006-01-02") }
	year, e := ac.SaveYear(ctx, a, ps["admin"], uuid.Nil, academic.YearInput{Name: g03ptr("G09 Year"), StartsAt: g03ptr(format(start)), EndsAt: g03ptr(format(end)), Status: g03ptr("ACTIVE"), Terms: []academic.Dates{{StartsAt: format(start), EndsAt: format(mid)}, {StartsAt: format(mid.AddDate(0, 0, 1)), EndsAt: format(end)}}}, false)
	must(t, e)
	sub, e := ac.SaveSubject(ctx, a, ps["admin"], uuid.Nil, academic.SubjectInput{Code: g03ptr("G09-MATH"), Name: g03ptr("Mathematics"), VietnameseName: g03ptr("Toán học")}, false)
	must(t, e)
	cl, e := ac.SaveClass(ctx, a, ps["admin"], uuid.Nil, academic.ClassInput{AcademicYearID: &year.ID, Code: g03ptr("G09-10A1"), Name: g03ptr("Lớp G09")}, false)
	must(t, e)
	_, e = ac.ClassMember(ctx, a, ps["admin"], cl.ID, users["student"].ID, false, false)
	must(t, e)
	assignment, e := ac.SaveAssignment(ctx, a, ps["admin"], uuid.Nil, academic.AssignmentInput{ClassID: &cl.ID, SubjectID: &sub.ID, TeacherID: g03ptr(users["teacher"].ID)}, false)
	must(t, e)
	_ = assignment
	var term academic.Term
	must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
		return tx.Where("academic_year_id=? AND display_order=1", year.ID).Take(&term).Error
	}))
	term, e = ac.SaveTerm(ctx, a, ps["admin"], term.ID, academic.TermInput{Status: g03ptr("ACTIVE")}, false)
	must(t, e)
	backend, e := storage.NewS3(os.Getenv("ESTUDE_TEST_S3_URL"), os.Getenv("ESTUDE_TEST_S3_URL"), "g01-fixture", "us-east-1", "S3RVER", "S3RVER")
	must(t, e)
	files := &storage.Service{Store: store, Backend: backend}
	att := &attendance.Service{Store: store}
	chat := &classchat.Service{Store: store, Storage: files}
	svc := &exams.Service{Store: store, Storage: files}
	assignSvc := &assignments.Service{Store: store, Storage: files}
	router := (&httpapi.Server{Config: cfg, DB: db, Redis: cache, Tenants: store, Identity: auth, Storage: files, Academic: ac, Attendance: att, Chat: chat, Assignments: assignSvc, Exams: svc}).Router()
	var seq atomic.Int64
	request := func(method, path, actor string, body any, tenant tenancy.Tenant) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			data, e := json.Marshal(body)
			must(t, e)
			r = bytes.NewReader(data)
		}
		req := httptest.NewRequest(method, "http://school.localhost/api/v1"+path, r)
		role := "admin"
		if actor != "admin" && actor != "" {
			role = strings.ToLower(users[actor].Role)
		}
		req.Host = role + "." + tenant.Slug + ".localhost"
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:3210", seq.Add(1)%250+1)
		req.Header.Set("Content-Type", "application/json")
		if actor != "" {
			req.Header.Set("Authorization", "Bearer "+tokens[actor])
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	call := func(tb *testing.T, method, path, actor string, body any, status int, target any) *httptest.ResponseRecorder {
		tb.Helper()
		w := request(method, path, actor, body, a)
		if w.Code != status {
			tb.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, status, w.Body)
		}
		if target != nil {
			var env struct{ Data json.RawMessage }
			must(tb, json.Unmarshal(w.Body.Bytes(), &env))
			must(tb, json.Unmarshal(env.Data, target))
		}
		return w
	}

	_ = b
	today := time.Now().In(time.FixedZone("VN", 7*3600)).Format("2006-01-02")

	t.Run("calendar_effective_deadlines_exams_visibility_and_boundaries", func(t *testing.T) {
		var topic content.Topic
		var lesson content.Lesson
		call(t, "POST", "/teacher/assigned-classes/"+cl.ID.String()+"/topics", "teacher", map[string]any{"subjectId": sub.ID, "name": "Calendar sources"}, 201, &topic)
		call(t, "POST", "/teacher/class-topics/"+topic.ID.String()+"/lessons", "teacher", map[string]any{"title": "Bài học Calendar", "availableFrom": now.Add(-time.Minute)}, 201, &lesson)
		for _, p := range []string{"class-topics/" + topic.ID.String(), "lessons/" + lesson.ID.String()} {
			call(t, "PATCH", "/teacher/"+p+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
		}
		var work assignments.Assignment
		due := now.Add(-time.Hour)
		cutoff := now.Add(4 * time.Hour)
		call(t, "POST", "/teacher/lessons/"+lesson.ID.String()+"/assignments", "teacher", map[string]any{"termId": term.ID, "title": "Hạn Calendar", "submissionType": "TEXT", "dueAt": due, "cutoffAt": cutoff, "allowLateSubmission": true}, 201, &work)
		call(t, "PATCH", "/teacher/assignments/"+work.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED", "revision": work.Revision}, 200, &work)
		day, _ := attendance.Day(today)
		tomorrow := day.AddDate(0, 0, 1)
		call(t, "POST", "/teacher/assignments/"+work.ID.String()+"/recipients/"+users["student"].ID.String()+"/exception", "teacher", map[string]any{"revision": work.Revision, "reason": "Hạn riêng Calendar", "dueAt": tomorrow.Add(12 * time.Hour), "cutoffAt": tomorrow.Add(23 * time.Hour)}, 201, nil)
		var view struct{ Events []academic.CalendarEvent }
		path := "/student/calendar?from=" + today + "&to=" + today
		call(t, "GET", path, "student", nil, 200, &view)
		for _, v := range view.Events {
			if v.SourceID == work.ID {
				t.Fatal("class deadline bypassed personal override", v)
			}
		}
		nextDay := tomorrow.Format("2006-01-02")
		call(t, "GET", "/student/calendar?from="+nextDay+"&to="+nextDay, "student", nil, 200, &view)
		found := false
		for _, v := range view.Events {
			if v.SourceID == work.ID {
				found = true
				if !v.HasPersonalSchedule || !v.StartAt.Equal(tomorrow.Add(12*time.Hour)) || !v.CanSubmit {
					t.Fatal(v)
				}
			}
		}
		if !found {
			t.Fatal("missing personal assignment", view)
		}
		// An instant at the next midnight belongs only to the next local day.
		var edge assignments.Assignment
		call(t, "POST", "/teacher/lessons/"+lesson.ID.String()+"/assignments", "teacher", map[string]any{"termId": term.ID, "title": "Midnight boundary", "submissionType": "TEXT", "dueAt": tomorrow}, 201, &edge)
		call(t, "PATCH", "/teacher/assignments/"+edge.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED", "revision": edge.Revision}, 200, &edge)
		call(t, "GET", path, "student", nil, 200, &view)
		for _, v := range view.Events {
			if v.SourceID == edge.ID {
				t.Fatal("inclusive end leaked", v)
			}
		}
		qb := &questionbank.Service{Store: store, Storage: files}
		options := []questionbank.Option{{ID: "a", Label: "A", Text: "1"}, {ID: "b", Label: "B", Text: "2"}}
		correct := []string{"a"}
		bank, e := qb.Save(ctx, a, ps["teacher"], uuid.Nil, questionbank.Input{SubjectID: &sub.ID, Content: g03ptr("Calendar question"), Type: g03ptr("SINGLE_CHOICE"), Difficulty: g03ptr("MEDIUM"), Options: &options, CorrectOptionIDs: &correct})
		must(t, e)
		saved, e := svc.Save(ctx, a, ps["teacher"], uuid.Nil, exams.Input{Title: "Calendar exam", SubjectID: sub.ID, ClassID: cl.ID, TermID: term.ID, LessonID: &lesson.ID, Questions: []exams.ItemInput{{QuestionID: bank.ID, Points: 10, Order: 0}}, Settings: exams.Settings{StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 20, AttemptsAllowed: 1, ExamVersionCount: 1, AnswerReleasePolicy: "NEVER"}})
		must(t, e)
		examID := uuid.MustParse(saved["id"].(string))
		_, e = svc.Publish(ctx, a, ps["teacher"], examID)
		must(t, e)
		call(t, "GET", path, "student", nil, 200, &view)
		found = false
		lessonFound := false
		for _, v := range view.Events {
			if v.SourceID == examID {
				found = true
				if !v.CanStart || v.Type != "EXAM" {
					t.Fatal(v)
				}
			}
			lessonFound = lessonFound || v.Type == "LESSON_AVAILABLE"

		}
		if !found || !lessonFound {
			t.Fatal("missing calendar source", view)
		}
		var upcoming academic.Term
		must(t, store.Within(ctx, a, func(tx *gorm.DB) error {
			return tx.Where("academic_year_id=? AND display_order=2", year.ID).Take(&upcoming).Error
		}))
		planned, e := svc.Save(ctx, a, ps["teacher"], uuid.Nil, exams.Input{Title: "Upcoming term calendar", SubjectID: sub.ID, ClassID: cl.ID, TermID: upcoming.ID, LessonID: &lesson.ID, Questions: []exams.ItemInput{{QuestionID: bank.ID, Points: 10, Order: 0}}, Settings: exams.Settings{StartsAt: upcoming.StartsAt.Add(time.Hour), EndsAt: upcoming.StartsAt.Add(2 * time.Hour), DurationMinutes: 20, AttemptsAllowed: 1, ExamVersionCount: 1, AnswerReleasePolicy: "NEVER"}})
		must(t, e)
		plannedID := uuid.MustParse(planned["id"].(string))
		_, e = svc.Publish(ctx, a, ps["teacher"], plannedID)
		must(t, e)
		plannedDay := upcoming.StartsAt.In(time.FixedZone("VN", 7*3600)).Format("2006-01-02")
		call(t, "GET", "/student/calendar?from="+plannedDay+"&to="+plannedDay, "student", nil, 200, &view)
		found = false
		for _, v := range view.Events {
			if v.SourceID == plannedID {
				found = true
				if v.CanStart || v.CanResume || v.HistoryOnly || v.Status != "UPCOMING" {
					t.Fatal(v)
				}
			}
		}
		if !found {
			t.Fatal("upcoming term metadata hidden")
		}

		call(t, "PATCH", "/teacher/lessons/"+lesson.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "DRAFT"}, 200, nil)
		call(t, "GET", path, "student", nil, 200, &view)
		for _, v := range view.Events {
			if v.SourceID == examID || v.SourceID == lesson.ID {
				t.Fatal("hidden source leaked", v)
			}
		}
		call(t, "PATCH", "/teacher/lessons/"+lesson.ID.String()+"/lifecycle", "teacher", map[string]any{"status": "PUBLISHED"}, 200, nil)
	})

}
