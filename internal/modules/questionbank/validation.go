package questionbank

import (
	"encoding/json"
	"github.com/google/uuid"
	"math"
	"strings"
)

func nullableID(raw json.RawMessage, current *uuid.UUID) (*uuid.UUID, error) {
	if len(raw) == 0 {
		return current, nil
	}
	if string(raw) == "null" || string(raw) == `""` {
		return nil, nil
	}
	var id uuid.UUID
	if json.Unmarshal(raw, &id) != nil || id == uuid.Nil {
		return nil, invalid("Mã phân loại không hợp lệ")
	}
	return &id, nil
}
func apply(q *Question, in Input) error {
	var e error
	if q.FolderID, e = nullableID(in.FolderID, q.FolderID); e != nil {
		return e
	}
	if q.TopicID, e = nullableID(in.TopicID, q.TopicID); e != nil {
		return e
	}
	if in.SubjectID != nil {
		q.SubjectID = *in.SubjectID
	}
	if in.Content != nil {
		q.Content = strings.TrimSpace(*in.Content)
	}
	if in.Type != nil {
		q.Type = *in.Type
	}
	if in.Difficulty != nil {
		q.Difficulty = *in.Difficulty
	}
	if in.Options != nil {
		q.Options = *in.Options
	}
	if in.CorrectOptionIDs != nil {
		q.CorrectOptionIDs = *in.CorrectOptionIDs
	}
	if in.DefaultPoints != nil {
		q.DefaultPoints = *in.DefaultPoints
	}
	if in.Explanation != nil {
		q.Explanation = *in.Explanation
	}
	if in.Disabled != nil {
		q.Disabled = *in.Disabled
	}
	// Essay answer keys are manual and never retain a previous objective answer.
	if q.Type == "ESSAY" {
		q.Options = []Option{}
		q.CorrectOptionIDs = []string{}
	}
	return Validate(*q)
}
func Validate(q Question) error {
	if q.SubjectID == uuid.Nil || strings.TrimSpace(q.Content) == "" || len([]rune(q.Content)) > 50000 || len([]rune(q.Explanation)) > 50000 || math.IsNaN(q.DefaultPoints) || math.IsInf(q.DefaultPoints, 0) || q.DefaultPoints < 0 || q.DefaultPoints > 1000000 {
		return invalid("Nội dung hoặc điểm câu hỏi không hợp lệ")
	}
	if !map[string]bool{"EASY": true, "MEDIUM": true, "HARD": true, "VERY_HARD": true}[q.Difficulty] {
		return invalid("Độ khó không hợp lệ")
	}
	if q.Type == "ESSAY" {
		if len(q.CorrectOptionIDs) != 0 {
			return invalid("Tự luận không có đáp án trắc nghiệm")
		}
		return nil
	}
	if q.Type == "SHORT_ANSWER" {
		// Options stay empty; CorrectOptionIDs lists the accepted answers.
		if len(q.Options) != 0 || len(q.CorrectOptionIDs) < 1 || len(q.CorrectOptionIDs) > 5 {
			return invalid("Câu trả lời ngắn cần 1–5 đáp án chấp nhận và không có lựa chọn")
		}
		seen := map[string]bool{}
		for _, v := range q.CorrectOptionIDs {
			n := NormalizeShortAnswer(v)
			if n == "" || len([]rune(n)) > 12 || seen[n] {
				return invalid("Đáp án câu trả lời ngắn không hợp lệ hoặc bị trùng")
			}
			seen[n] = true
		}
		return nil
	}
	if q.Type == "TRUE_FALSE_SET" {
		if len(q.Options) != 4 {
			return invalid("Câu Đúng/Sai cần đúng 4 mệnh đề")
		}
		ids := map[string]bool{}
		for _, o := range q.Options {
			if strings.TrimSpace(o.ID) == "" || len(o.ID) > 100 || ids[o.ID] || strings.TrimSpace(o.Text) == "" || len([]rune(o.Text)) > 10000 {
				return invalid("Mệnh đề trống hoặc bị trùng")
			}
			ids[o.ID] = true
		}
		seen := map[string]bool{}
		for _, id := range q.CorrectOptionIDs {
			if !ids[id] || seen[id] {
				return invalid("Mệnh đề đúng không hợp lệ hoặc bị trùng")
			}
			seen[id] = true
		}
		return nil
	}
	if !map[string]bool{"SINGLE_CHOICE": true, "MULTIPLE_CHOICE": true, "TRUE_FALSE": true}[q.Type] {
		return invalid("Loại câu hỏi không được hỗ trợ")
	}
	if len(q.Options) < 2 || len(q.Options) > 100 || q.Type == "TRUE_FALSE" && len(q.Options) != 2 {
		return invalid("Danh sách lựa chọn không hợp lệ")
	}
	ids := map[string]bool{}
	for _, o := range q.Options {
		if strings.TrimSpace(o.ID) == "" || len(o.ID) > 100 || ids[o.ID] || strings.TrimSpace(o.Text) == "" || len([]rune(o.Text)) > 10000 || len([]rune(o.Label)) > 100 {
			return invalid("Lựa chọn trống hoặc bị trùng")
		}
		ids[o.ID] = true
	}
	if len(q.CorrectOptionIDs) == 0 || q.Type != "MULTIPLE_CHOICE" && len(q.CorrectOptionIDs) != 1 {
		return invalid("Số đáp án đúng không hợp lệ")
	}
	correct := map[string]bool{}
	for _, id := range q.CorrectOptionIDs {
		if !ids[id] || correct[id] {
			return invalid("Đáp án đúng không hợp lệ hoặc bị trùng")
		}
		correct[id] = true
	}
	return nil
}
