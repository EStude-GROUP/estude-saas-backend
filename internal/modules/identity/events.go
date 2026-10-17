package identity

import "github.com/google/uuid"

const UserCreated = "identity.user-created.v1"

type UserCreatedPayload struct {
	UserID uuid.UUID `json:"userId"`
}
