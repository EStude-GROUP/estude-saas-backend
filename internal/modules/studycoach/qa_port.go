package studycoach

import (
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// OwnDocumentTx hands the document Q&A module a student's own ready PDF. Only
// the owner's id grants access, and only to the sealed object they uploaded.
func OwnDocumentTx(tx *gorm.DB, owner, id uuid.UUID) (string, storage.AISource, error) {
	m, e := materialTx(tx, owner, id)
	if e != nil {
		return "", storage.AISource{}, e
	}
	if m.UploadStatus != "READY" || m.MimeType != "application/pdf" {
		return "", storage.AISource{}, conflict("Tài liệu chưa sẵn sàng để hỏi đáp")
	}
	source, e := storage.StudySourceTx(tx, m.ObjectID, owner)
	return m.Title, source, e
}
