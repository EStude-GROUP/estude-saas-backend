package exams

import (
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/notifications"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (s *Service) notifyChangeTx(tx *gorm.DB, v Exam, action string) error {
	var rows []Recipient
	if e := tx.Where("exam_id=?", v.ID).Find(&rows).Error; e != nil {
		return e
	}
	title := map[string]string{"PUBLISHED": "Bài kiểm tra mới: ", "UPDATED": "Bài kiểm tra đã cập nhật: ", "CANCELLED": "Bài kiểm tra đã hủy: "}[action] + v.Title
	message := "Bài kiểm tra môn " + v.SubjectName + "; lịch mở " + v.Settings.StartsAt.Format("2006-01-02T15:04:05Z07:00") + "."
	event := uuid.NewSHA1(v.ID, []byte(fmt.Sprintf("change:%s:%d", action, v.Revision)))
	students := []uuid.UUID{}
	for _, r := range rows {
		students = append(students, r.StudentID)
		if e := notifications.ExamTx(tx, uuid.NewSHA1(event, r.StudentID[:]), r.StudentID, v.ID, title, message); e != nil {
			return e
		}
	}
	// A makeup never broadcasts to the class or other parents.
	if v.MakeupOfExamID != nil {
		return nil
	}
	parents, e := academic.ExamParentRecipientsTx(tx, students)
	if e != nil {
		return e
	}
	for _, parent := range parents {
		if e := notifications.ExamParentTx(tx, uuid.NewSHA1(event, parent[:]), parent, v.ID, title, message); e != nil {
			return e
		}
	}
	return nil
}
