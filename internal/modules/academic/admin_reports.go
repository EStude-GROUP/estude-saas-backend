package academic

import (
	"context"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ActivityFilter struct {
	Source        string
	Search        string
	From, To      string
	Offset, Limit int
}

type Activity struct {
	ID        uuid.UUID `json:"id"`
	Source    string    `json:"source"`
	Action    string    `json:"action"`
	ActorName string    `json:"actorName"`
	Target    string    `json:"target"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"createdAt"`
}

type ActivityPage struct {
	Items  []Activity `json:"items"`
	Total  int64      `json:"total"`
	Offset int        `json:"offset"`
	Limit  int        `json:"limit"`
}

// Every source selects the same columns. The strings are constants; only the
// outer query takes parameters.
var activitySources = map[string]string{
	"ACADEMIC": `SELECT a.id,'ACADEMIC' AS source,a.action,a.actor_id,'' AS reason,a.created_at,coalesce(
 (SELECT 'Lớp '||name FROM school_classes WHERE id=a.aggregate_id),
 (SELECT 'Năm học '||name FROM academic_years WHERE id=a.aggregate_id),
 (SELECT t.name||' · '||y.name FROM terms t JOIN academic_years y ON y.id=t.academic_year_id WHERE t.id=a.aggregate_id),
 (SELECT 'Môn '||vietnamese_name FROM subjects WHERE id=a.aggregate_id),
 (SELECT name FROM grade_levels WHERE id=a.aggregate_id),
 (SELECT u.full_name||' · lớp '||c.name FROM class_student_enrollments e JOIN users u ON u.id=e.student_id JOIN school_classes c ON c.id=e.class_id WHERE e.id=a.aggregate_id),
 (SELECT full_name FROM users WHERE id=a.aggregate_id),'') AS target FROM (SELECT * FROM activity_log_entries WHERE source='ACADEMIC') a`,
	"ACCOUNT":     `SELECT a.id,'ACCOUNT',a.action,a.actor_id,'',a.created_at,coalesce((SELECT full_name||' ('||account_name||')' FROM users WHERE id=a.target_id),'') FROM (SELECT * FROM activity_log_entries WHERE source='ACCOUNT') a`,
	"COURSE":      `SELECT a.id,'COURSE',a.action,a.actor_id,coalesce(a.reason,''),a.created_at,coalesce((SELECT s.vietnamese_name||' - '||c.name||' - '||t.name FROM course_offerings o JOIN subjects s ON s.id=o.subject_id JOIN school_classes c ON c.id=o.primary_class_id JOIN terms t ON t.id=o.term_id WHERE o.id=a.course_offering_id),'') FROM (SELECT * FROM activity_log_entries WHERE source='COURSE') a`,
	"PERMISSION":  `SELECT a.id,'PERMISSION',a.action,a.actor_id,'',a.created_at,'Chính sách phân quyền' FROM (SELECT * FROM activity_log_entries WHERE source='PERMISSION') a`,
	"GRADE":       `SELECT a.id,'GRADE',a.action,a.actor_id,a.reason,a.created_at,coalesce((SELECT full_name FROM users WHERE id=a.student_id),'') FROM (SELECT * FROM activity_log_entries WHERE source='GRADE') a`,
	"PARENT_LINK": `SELECT a.id,'PARENT_LINK',a.action,a.actor_id,'',a.created_at,coalesce((SELECT p.full_name||' → '||s.full_name FROM users p,users s WHERE p.id=a.parent_id AND s.id=a.student_id),'') FROM (SELECT * FROM activity_log_entries WHERE source='PARENT_LINK') a`,
	"ATTENDANCE":  `SELECT a.id,'ATTENDANCE',a.action,a.actor_id,a.reason,a.created_at,coalesce((SELECT full_name FROM users WHERE id=a.student_id),'') FROM (SELECT * FROM activity_log_entries WHERE source='ATTENDANCE') a`,
}

var activityOrder = []string{"ACADEMIC", "ACCOUNT", "COURSE", "PERMISSION", "GRADE", "PARENT_LINK", "ATTENDANCE"}

// ActivityLog reads the retained administrator journal as one newest-first list.
func (s *Service) ActivityLog(ctx context.Context, t tenancy.Tenant, p identity.Principal, f ActivityFilter) (ActivityPage, error) {
	out := ActivityPage{Items: []Activity{}, Offset: f.Offset, Limit: f.Limit}
	if out.Limit <= 0 {
		out.Limit = 20
	}
	if out.Limit > 200 || out.Offset < 0 || out.Offset > 100000 || len([]rune(f.Search)) > 200 {
		return out, invalid("Phân trang hoặc bộ lọc không hợp lệ")
	}
	parts := []string{}
	if f.Source == "" {
		for _, key := range activityOrder {
			parts = append(parts, activitySources[key])
		}
	} else if query, ok := activitySources[f.Source]; ok {
		// The first branch of the union names the columns.
		parts = append(parts, activitySources["ACADEMIC"]+" WHERE false", query)
		if f.Source == "ACADEMIC" {
			parts = []string{query}
		}
	} else {
		return out, invalid("Nhóm thao tác không hợp lệ")
	}
	where, args := []string{"true"}, []any{}
	if f.From != "" {
		from, err := Date(f.From, false)
		if err != nil {
			return out, err
		}
		where, args = append(where, "l.created_at>=?"), append(args, from)
	}
	if f.To != "" {
		to, err := Date(f.To, true)
		if err != nil {
			return out, err
		}
		where, args = append(where, "l.created_at<?"), append(args, to)
	}
	if search := strings.TrimSpace(f.Search); search != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search) + "%"
		where, args = append(where, "(u.full_name ILIKE ? OR u.account_name ILIKE ? OR l.target ILIKE ?)"), append(args, like, like, like)
	}
	from := " FROM (" + strings.Join(parts, " UNION ALL ") + ") l LEFT JOIN users u ON u.id=l.actor_id WHERE " + strings.Join(where, " AND ")
	err := s.within(ctx, t, p, false, []string{"system_settings.read"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		if err := tx.Raw("SELECT count(*)"+from, args...).Scan(&out.Total).Error; err != nil {
			return err
		}
		return tx.Raw("SELECT l.id,l.source,l.action,l.reason,l.created_at,l.target,coalesce(u.full_name,'') AS actor_name"+from+" ORDER BY l.created_at DESC,l.id LIMIT ? OFFSET ?", append(append([]any{}, args...), out.Limit, out.Offset)...).Scan(&out.Items).Error
	})
	return out, err
}

type TeacherLoad struct {
	TeacherID      uuid.UUID `json:"teacherId"`
	FullName       string    `json:"fullName"`
	AccountName    string    `json:"accountName"`
	PrimaryCourses int       `json:"primaryCourses"`
	CoCourses      int       `json:"coCourses"`
	Classes        int       `json:"classes"`
	Subjects       int       `json:"subjects"`
	Assignments    int       `json:"assignments"`
	ReviewCourses  int       `json:"reviewCourses"`
}

// TeacherLoads reports what every teacher currently teaches in one term.
// Cancelled and archived courses do not count.
func (s *Service) TeacherLoads(ctx context.Context, t tenancy.Tenant, p identity.Principal, termID uuid.UUID) ([]TeacherLoad, error) {
	out := []TeacherLoad{}
	err := s.within(ctx, t, p, false, []string{"course_offerings.read"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		var count int64
		if err := tx.Model(&Term{}).Where("id=? AND deleted_at IS NULL", termID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return invalid("Học kỳ không tồn tại")
		}
		return tx.Raw(`SELECT u.id AS teacher_id,u.full_name,u.account_name,
 count(o.id) FILTER (WHERE ct.role='PRIMARY_TEACHER') AS primary_courses,
 count(o.id) FILTER (WHERE ct.role='CO_TEACHER') AS co_courses,
 count(DISTINCT o.primary_class_id) AS classes,
 count(DISTINCT o.subject_id) AS subjects,
 count(DISTINCT o.id) AS assignments,
 count(DISTINCT o.id) FILTER (WHERE ct.role<>'PRIMARY_TEACHER' OR EXISTS (
 SELECT 1 FROM course_teacher_assignments other WHERE other.course_offering_id=o.id AND other.effective_to IS NULL AND other.teacher_id<>ct.teacher_id
 )) AS review_courses
 FROM users u
 LEFT JOIN (course_teacher_assignments ct JOIN course_offerings o ON o.id=ct.course_offering_id AND o.term_id=? AND o.status<>'ARCHIVED') ON ct.teacher_id=u.id AND ct.effective_to IS NULL
 WHERE u.role='TEACHER' AND u.deleted_at IS NULL AND (u.status='ACTIVE' OR o.id IS NOT NULL)
 GROUP BY u.id,u.full_name,u.account_name
 ORDER BY u.full_name,u.id`, termID).Scan(&out).Error
	})
	return out, err
}

type TrashItem struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Context   string    `json:"context"`
	DeletedAt time.Time `json:"deletedAt"`
}

// AcademicTrash lists soft-deleted years, terms and classes. Terms removed
// together with their year come back with it and are not listed separately.
func (s *Service) AcademicTrash(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]TrashItem, error) {
	out := []TrashItem{}
	err := s.within(ctx, t, p, false, []string{"academic.read"}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		return tx.Raw(`SELECT id,'year' AS kind,name,'' AS context,deleted_at FROM academic_years WHERE deleted_at IS NOT NULL
 UNION ALL SELECT t.id,'term',t.name,y.name,t.deleted_at FROM terms t JOIN academic_years y ON y.id=t.academic_year_id WHERE t.deleted_at IS NOT NULL AND y.deleted_at IS NULL
 UNION ALL SELECT c.id,'class',c.name||' ('||c.code||')',y.name,c.deleted_at FROM school_classes c JOIN academic_years y ON y.id=c.academic_year_id WHERE c.deleted_at IS NOT NULL
 ORDER BY deleted_at DESC LIMIT 200`).Scan(&out).Error
	})
	return out, err
}

// Restore brings back one soft-deleted year, term or class. A restored year or
// term returns as UPCOMING so the administrator activates it deliberately.
func (s *Service) Restore(ctx context.Context, t tenancy.Tenant, p identity.Principal, kind string, id uuid.UUID) error {
	permission := map[string]string{"year": "academic.delete", "term": "academic.delete", "class": "classes.delete"}[kind]
	if permission == "" {
		return identity.ErrInvalid
	}
	return s.within(ctx, t, p, true, []string{permission}, func(tx *gorm.DB, actor identity.Principal) error {
		if actor.User.Role != "ADMIN" {
			return identity.ErrForbidden
		}
		at := nowUTC()
		revive := map[string]any{"deleted_at": nil, "is_active": false, "status": "UPCOMING", "updated_at": at}
		missing := conflict("Mục này không còn ở trạng thái đã xóa; hãy tải lại")
		liveYear := func(yearID uuid.UUID) error {
			year, err := requireYear(tx, yearID)
			if err != nil {
				if _, ok := businessMessage(err); ok {
					return conflict("Hãy khôi phục năm học trước")
				}
				return err
			}
			if year.Status == "COMPLETED" {
				return conflict("Năm học đã hoàn tất chỉ được xem")
			}
			return nil
		}
		switch kind {
		case "year":
			var year Year
			if err := tx.Where("id=? AND deleted_at IS NOT NULL", id).Take(&year).Error; err != nil {
				return missing
			}
			var same int64
			if err := tx.Model(&Year{}).Where("lower(name)=lower(?) AND deleted_at IS NULL", year.Name).Count(&same).Error; err != nil {
				return err
			}
			if same > 0 {
				return conflict("Đã có năm học khác trùng tên " + year.Name)
			}
			if err := tx.Model(&Term{}).Where("academic_year_id=? AND deleted_at=?", id, year.DeletedAt).Updates(revive).Error; err != nil {
				return err
			}
			if err := tx.Model(&Year{}).Where("id=?", id).Updates(revive).Error; err != nil {
				return err
			}
		case "term":
			var term Term
			if err := tx.Where("id=? AND deleted_at IS NOT NULL", id).Take(&term).Error; err != nil {
				return missing
			}
			if err := liveYear(term.AcademicYearID); err != nil {
				return err
			}
			var others []Term
			if err := tx.Where("academic_year_id=? AND deleted_at IS NULL", term.AcademicYearID).Find(&others).Error; err != nil {
				return err
			}
			for _, other := range others {
				if other.DisplayOrder == term.DisplayOrder || term.StartsAt.Before(other.EndsAt) && other.StartsAt.Before(term.EndsAt) {
					return conflict("Học kỳ trùng thứ tự hoặc thời gian với " + other.Name)
				}
			}
			var year Year
			if err := tx.Where("id=?", term.AcademicYearID).Take(&year).Error; err != nil {
				return err
			}
			if term.StartsAt.Before(year.StartsAt) || term.EndsAt.After(year.EndsAt) {
				return conflict("Học kỳ nằm ngoài thời gian của năm học")
			}
			if err := tx.Model(&Term{}).Where("id=?", id).Updates(revive).Error; err != nil {
				return err
			}
		case "class":
			var class Class
			if err := tx.Where("id=? AND deleted_at IS NOT NULL", id).Take(&class).Error; err != nil {
				return missing
			}
			if err := liveYear(class.AcademicYearID); err != nil {
				return err
			}
			if err := tx.Model(&Class{}).Where("id=?", id).Updates(map[string]any{"deleted_at": nil, "is_active": true, "updated_at": at}).Error; err != nil {
				return err
			}
		}
		return audit(tx, actor, id, kind+".restore")
	})
}
