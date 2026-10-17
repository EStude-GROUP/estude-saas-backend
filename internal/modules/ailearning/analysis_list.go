package ailearning

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"sort"
	"time"
)

type AnalysisListInput struct {
	ClassID uuid.UUID   `json:"classId"`
	ExamIDs []uuid.UUID `json:"examIds"`
}
type listAnalysis struct {
	ID        uuid.UUID
	TeacherID uuid.UUID
	ClassID   uuid.UUID
	InputHash string
	Result    json.RawMessage `gorm:"type:jsonb"`
	CreatedAt time.Time
}

func (listAnalysis) TableName() string { return "exam_list_analyses" }
func (s *Service) listSnapshot(tx *gorm.DB, p identity.Principal, in AnalysisListInput) ([]map[string]any, string, error) {
	rows := []map[string]any{}
	submitted := 0
	for _, id := range in.ExamIDs {
		snap, _, e := s.Exams.AISnapshotTx(tx, p, id)
		if e != nil {
			return nil, "", e
		}
		if snap["classId"] != in.ClassID {
			return nil, "", invalid("Bài thi không thuộc lớp đã chọn")
		}
		submitted += snap["submittedStudentCount"].(int)
		rows = append(rows, snap)
	}
	if submitted == 0 {
		return nil, "", invalid("Chưa có bài nộp để phân tích")
	}
	raw, _ := json.Marshal(rows)
	return rows, ai.Digest(raw), nil
}
func (s *Service) AnalysisList(ctx context.Context, t tenancy.Tenant, p identity.Principal, in AnalysisListInput) (json.RawMessage, error) {
	if in.ClassID == uuid.Nil || len(in.ExamIDs) < 1 || len(in.ExamIDs) > 20 {
		return nil, invalid("Chọn từ 1 đến 20 bài thi trong một lớp")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.ExamIDs {
		if id == uuid.Nil || seen[id] {
			return nil, invalid("Danh sách bài thi không hợp lệ hoặc trùng")
		}
		seen[id] = true
	}
	sort.Slice(in.ExamIDs, func(i, j int) bool { return in.ExamIDs[i].String() < in.ExamIDs[j].String() })
	var snapshots []map[string]any
	var hash string
	var out json.RawMessage
	e := s.within(ctx, t, p, "exams.submissions", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		var e error
		snapshots, hash, e = s.listSnapshot(tx, p, in)
		if e != nil {
			return e
		}
		var cached listAnalysis
		e = tx.Where("teacher_id=? AND class_id=? AND input_hash=?", p.User.ID, in.ClassID, hash).Take(&cached).Error
		if e == nil {
			out = cached.Result
			return nil
		}
		if e == gorm.ErrRecordNotFound {
			return nil
		}
		return e
	})
	if e != nil || out != nil {
		return out, e
	}
	encoded, _ := json.Marshal(snapshots)
	prompt := "Tóm tắt kết quả các bài thi trong một lớp bằng tiếng Việt, chỉ dựa trên dữ kiện JSON; thận trọng khi ít bài nộp hoặc bài chưa chấm. Không kết luận xu hướng vì độ khó các đề không đồng nhất, không suy diễn năng lực học sinh, không bịa nguồn tài liệu. Dữ kiện: " + string(encoded)
	var narrative analysisNarrative
	_, e = s.JSON(ctx, t, p, "exams.submissions", "TEACHER", "EXAM_LIST", "list:"+uuid.NewString(), prompt, analysisSchema(), func(tx *gorm.DB, p identity.Principal) error {
		_, current, e := s.listSnapshot(tx, p, in)
		if e != nil {
			return e
		}
		if current != hash {
			return conflict("Kết quả thi đã thay đổi, vui lòng thử lại")
		}
		return nil
	}, func(raw json.RawMessage) error { var e error; narrative, e = validateAnalysis(raw); return e }, func(tx *gorm.DB, raw json.RawMessage) error {
		value := presentAnalysis(narrative, s.Provider.Model())
		value["trend"] = map[string]any{"direction": "INSUFFICIENT_DATA", "evidence": "Các đề có thể khác nội dung và độ khó; chưa đủ cơ sở để kết luận xu hướng."}
		out, _ = json.Marshal(value)
		return tx.Create(&listAnalysis{ID: uuid.New(), TeacherID: p.User.ID, ClassID: in.ClassID, InputHash: hash, Result: out, CreatedAt: time.Now().UTC()}).Error
	})
	return out, e
}
