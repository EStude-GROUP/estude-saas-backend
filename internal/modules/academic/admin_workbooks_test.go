package academic

import (
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/google/uuid"
)

func TestCourseTeacherExportLabel(t *testing.T) {
	primary, other := uuid.New(), uuid.New()
	names := map[uuid.UUID]identity.User{primary: {ID: primary, FullName: "Lý Anh Tuấn", AccountName: "gv013"}}
	for _, tc := range []struct {
		name     string
		teachers []CourseTeacher
		want     string
	}{
		{"unassigned", nil, ""},
		{"one teacher", []CourseTeacher{{TeacherID: primary, Role: "PRIMARY_TEACHER"}}, "Lý Anh Tuấn (gv013)"},
		{"legacy co-teacher only", []CourseTeacher{{TeacherID: primary, Role: "CO_TEACHER"}}, "Cần rà soát phân công"},
		{"legacy multiple teachers", []CourseTeacher{{TeacherID: primary, Role: "PRIMARY_TEACHER"}, {TeacherID: other, Role: "CO_TEACHER"}}, "Cần rà soát phân công"},
		{"missing directory user", []CourseTeacher{{TeacherID: other, Role: "PRIMARY_TEACHER"}}, "Cần rà soát phân công"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := courseTeacherExportLabel(tc.teachers, names); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
