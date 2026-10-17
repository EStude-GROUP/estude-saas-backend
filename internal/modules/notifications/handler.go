package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/jobs"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// The inbox record and notification are committed together by the consumer.
// This deduplicates database effects, including delivery after a worker crash.
func HandleUserCreated(ctx context.Context, tx *gorm.DB, event jobs.Event) error {
	var payload identity.UserCreatedPayload
	if json.Unmarshal(event.Payload, &payload) != nil || payload.UserID == uuid.Nil || payload.UserID != event.AggregateID {
		return errors.New("invalid user-created event")
	}
	return tx.WithContext(ctx).Exec(`INSERT INTO notifications (id, recipient_id, kind, title, message)
		VALUES (?, ?, 'SYSTEM', 'Chào mừng đến EStude', 'Tài khoản của bạn đã được khởi tạo.')`, event.ID, payload.UserID).Error
}

type Item struct {
	StudentID   *uuid.UUID `json:"studentId"`
	RecipientID uuid.UUID  `json:"recipientId"`
	SenderID    *uuid.UUID `json:"senderId"`
	SenderName  string     `json:"senderName"`
	ClassID     *uuid.UUID `json:"classId"`
	SubjectID   *uuid.UUID `json:"subjectId"`
	ExamID      *uuid.UUID `json:"examId"`
	TargetRole  *string    `json:"targetRole"`
	ID          uuid.UUID  `json:"id"`
	Kind        string     `json:"kind"`
	Title       string     `json:"title"`
	Message     string     `json:"message"`
	ActionURL   *string    `json:"actionUrl"`
	ReadAt      *time.Time `json:"readAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}

func List(tx *gorm.DB, recipientID uuid.UUID) ([]Item, error) {
	items := []Item{}
	err := tx.Table("notifications").Where("recipient_id = ?", recipientID).Order("created_at DESC").Limit(100).Find(&items).Error
	return items, err
}

// AssignmentTx persists a targeted notification in the source transaction.
// Audience is already frozen/authorized by the assignment owner; no roster fan-out.
func AssignmentTx(tx *gorm.DB, id, student, assignment uuid.UUID, title, message string, history bool) error {
	url := "/student/assignments/" + assignment.String()
	if history {
		url += "?history=1"
	}
	return tx.Exec("INSERT INTO notifications(id,recipient_id,kind,title,message,action_url,source_id) VALUES(?,?,'CLASS_STUDENTS',?,?,?,?) ON CONFLICT(id) DO NOTHING", id, student, title, message, url, assignment).Error
}

// Exam audience was frozen by its owner; never re-resolve the class here.
func ExamTx(tx *gorm.DB, id, student, exam uuid.UUID, title, message string) error {
	return tx.Exec("INSERT INTO notifications(id,recipient_id,kind,title,message,action_url,source_id,exam_id) VALUES(?,?,'CLASS_STUDENTS',?,?,?,?,?) ON CONFLICT(id) DO NOTHING", id, student, title, message, "/student/exams/"+exam.String(), exam, exam).Error
}

func ExamParentTx(tx *gorm.DB, id, parent, exam uuid.UUID, title, message string) error {
	return tx.Exec("INSERT INTO notifications(id,recipient_id,kind,title,message,source_id,exam_id) VALUES(?,?,'CLASS_PARENTS',?,?,?,?) ON CONFLICT(id) DO NOTHING", id, parent, title, message, exam, exam).Error
}

// LearningTx publishes a single recipient already authorized by the learning
// owner in this transaction. Stable IDs deduplicate delivery and source retries.
func LearningTx(tx *gorm.DB, id, recipient, source uuid.UUID, title, message, url string) error {
	var student *uuid.UUID
	if strings.HasPrefix(url, "/parent/dashboard/") {
		part := strings.TrimSuffix(strings.TrimPrefix(url, "/parent/dashboard/"), "#learning-alerts")
		if v, e := uuid.Parse(part); e == nil {
			student = &v
		}
	}
	return tx.Exec("INSERT INTO notifications(id,recipient_id,kind,title,message,action_url,source_id,student_id) VALUES(?,?,'SYSTEM',?,?,?,?,?) ON CONFLICT(id) DO NOTHING", id, recipient, title, message, url, source, student).Error
}
