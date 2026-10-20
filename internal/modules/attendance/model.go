package attendance

import (
	"time"

	"github.com/google/uuid"
)

type Session struct {
	CourseOfferingID *uuid.UUID       `json:"courseOfferingId,omitempty"`
	ID               uuid.UUID        `json:"id"`
	ClassID          uuid.UUID        `json:"classId"`
	SubjectID        uuid.UUID        `json:"subjectId"`
	TermID           uuid.UUID        `json:"termId"`
	SessionDate      time.Time        `json:"sessionDate"`
	SlotKey          string           `json:"slotKey"`
	StartTime        *string          `json:"startTime"`
	EndTime          *string          `json:"endTime"`
	Period           *string          `json:"period"`
	Label            *string          `json:"label"`
	Status           string           `json:"status"`
	CreatedBy        uuid.UUID        `json:"createdBy"`
	FinalizedBy      *uuid.UUID       `json:"finalizedBy"`
	FinalizedAt      *time.Time       `json:"finalizedAt"`
	ReopenedCount    int              `json:"reopenedCount"`
	CreatedAt        time.Time        `json:"createdAt"`
	UpdatedAt        time.Time        `json:"updatedAt" gorm:"autoUpdateTime:false"`
	Count            map[string]int64 `json:"_count,omitempty" gorm:"-"`
	RecipientCount   int              `json:"recipientCount,omitempty" gorm:"-"`
}

func (Session) TableName() string { return "attendance_sessions" }

type Recipient struct {
	ID             uuid.UUID `json:"id"`
	SessionID      uuid.UUID `json:"sessionId"`
	StudentID      uuid.UUID `json:"studentId"`
	EnrollmentID   uuid.UUID `json:"enrollmentId"`
	StudentName    string    `json:"studentName"`
	StudentAccount string    `json:"studentAccount"`
	AssignedAt     time.Time `json:"assignedAt"`
}

func (Recipient) TableName() string { return "attendance_session_recipients" }

type Record struct {
	ID          uuid.UUID `json:"id"`
	SessionID   uuid.UUID `json:"sessionId"`
	StudentID   uuid.UUID `json:"studentId"`
	ClassID     uuid.UUID `json:"classId"`
	SubjectID   uuid.UUID `json:"subjectId"`
	SessionDate time.Time `json:"sessionDate"`
	TeacherID   uuid.UUID `json:"teacherId"`
	Status      string    `json:"status"`
	Note        string    `json:"note"`
	MarkedBy    uuid.UUID `json:"markedBy"`
	MarkedAt    time.Time `json:"markedAt"`
	UpdatedBy   uuid.UUID `json:"updatedBy"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (Record) TableName() string { return "attendance_records" }

type Audit struct {
	ID        uuid.UUID  `json:"id"`
	SessionID uuid.UUID  `json:"sessionId"`
	StudentID *uuid.UUID `json:"studentId"`
	Action    string     `json:"action"`
	OldStatus *string    `json:"oldStatus"`
	NewStatus *string    `json:"newStatus"`
	OldNote   *string    `json:"oldNote"`
	NewNote   *string    `json:"newNote"`
	ActorID   uuid.UUID  `json:"actorId"`
	Reason    string     `json:"reason"`
	CreatedAt time.Time  `json:"createdAt"`
}

func (Audit) TableName() string { return "attendance_audits" }

type Create struct {
	CourseOfferingID *uuid.UUID `json:"courseOfferingId,omitempty"`
	SubjectID        uuid.UUID  `json:"subjectId"`
	TermID           uuid.UUID  `json:"termId"`
	Date             string     `json:"date"`
	StartTime        *string    `json:"startTime"`
	EndTime          *string    `json:"endTime"`
	Period           *string    `json:"period"`
	Label            *string    `json:"label"`
	Status           string     `json:"status"`
}
type Version struct {
	ExpectedUpdatedAt     time.Time `json:"expectedUpdatedAt"`
	ExpectedReopenedCount *int      `json:"expectedReopenedCount"`
}
type Mark struct {
	StudentID uuid.UUID `json:"studentId"`
	Status    string    `json:"status"`
	Note      string    `json:"note"`
}
type Change struct {
	Version
	Records []Mark `json:"records"`
	Reason  string `json:"reason"`
}

var statuses = []string{"NOT_MARKED", "PRESENT", "ABSENT", "LATE", "EXCUSED", "LEAVE"}
