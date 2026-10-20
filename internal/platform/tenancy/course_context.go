package tenancy

import (
	"context"
	"github.com/google/uuid"
)

type courseContextKey struct{}

func WithCourse(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, courseContextKey{}, id)
}

func CourseID(ctx context.Context) uuid.UUID {
	id, _ := ctx.Value(courseContextKey{}).(uuid.UUID)
	return id
}
