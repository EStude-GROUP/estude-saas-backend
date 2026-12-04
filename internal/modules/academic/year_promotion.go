package academic

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// PromotionPlan describes the year to move students into. Empty fields are
// filled from the source year shifted by one year.
type PromotionPlan struct {
	SourceYearID uuid.UUID `json:"sourceYearId"`
	Name         string    `json:"name"`
	StartsAt     string    `json:"startsAt"`
	EndsAt       string    `json:"endsAt"`
	Terms        []Dates   `json:"terms"`
}

const (
	promotionMove     = "PROMOTE"
	promotionGraduate = "GRADUATE"
	promotionSkip     = "SKIP"
)

type PromotionClass struct {
	FromName      string `json:"fromName"`
	ToName        string `json:"toName,omitempty"`
	Action        string `json:"action"`
	Reason        string `json:"reason,omitempty"`
	Students      int    `json:"students"`
	Moved         int    `json:"moved"`
	AlreadyPlaced int    `json:"alreadyPlaced"`
	Inactive      int    `json:"inactive"`
}

type PromotionResult struct {
	Plan              PromotionPlan    `json:"plan"`
	YearExists        bool             `json:"yearExists"`
	CreatedClasses    int              `json:"createdClasses"`
	MovedStudents     int              `json:"movedStudents"`
	GraduatedStudents int              `json:"graduatedStudents"`
	SkippedStudents   int              `json:"skippedStudents"`
	Classes           []PromotionClass `json:"classes"`
}

type YearPromotion struct {
	Record
	SourceYearID uuid.UUID        `json:"sourceYearId"`
	Plan         PromotionPlan    `json:"plan" gorm:"serializer:json"`
	RunAt        time.Time        `json:"runAt"`
	Status       string           `json:"status"`
	TargetYearID *uuid.UUID       `json:"targetYearId"`
	Result       *PromotionResult `json:"result" gorm:"serializer:json"`
	ErrorMessage string           `json:"errorMessage"`
	CreatedByID  uuid.UUID        `json:"createdById"`
	FinishedAt   *time.Time       `json:"finishedAt"`
}

func (YearPromotion) TableName() string { return "year_promotions" }

type SchedulePromotionInput struct {
	PromotionPlan
	RunAt time.Time `json:"runAt"`
}

var (
	errPromotionPreview = errors.New("promotion preview")
	digitRun            = regexp.MustCompile(`\d+`)
	schoolZone          = time.FixedZone("Asia/Ho_Chi_Minh", 7*3600)
)

// replaceNumber swaps the first whole number equal to from: 10A1 -> 11A1.
func replaceNumber(value, from, to string) string {
	if from == "" || to == "" {
		return value
	}
	for _, span := range digitRun.FindAllStringIndex(value, -1) {
		if value[span[0]:span[1]] == from {
			return value[:span[0]] + to + value[span[1]:]
		}
	}
	return value
}

func completePlan(plan PromotionPlan, source Year) PromotionPlan {
	day := func(t time.Time, end bool) string {
		if end {
			t = t.Add(-time.Nanosecond)
		}
		return t.In(schoolZone).AddDate(1, 0, 0).Format("2006-01-02")
	}
	if plan.StartsAt == "" {
		plan.StartsAt = day(source.StartsAt, false)
	}
	if plan.EndsAt == "" {
		plan.EndsAt = day(source.EndsAt, true)
	}
	// Blank term fields from a form mean "use the defaults".
	if len(plan.Terms) == 2 && plan.Terms[0] == (Dates{}) && plan.Terms[1] == (Dates{}) {
		plan.Terms = nil
	}
	plan.Name = strings.TrimSpace(plan.Name)
	if plan.Name == "" {
		plan.Name = digitRun.ReplaceAllStringFunc(source.Name, func(v string) string {
			if year, err := strconv.Atoi(v); err == nil && len(v) == 4 {
				return strconv.Itoa(year + 1)
			}
			return v
		})
		if plan.Name == source.Name {
			plan.Name = "Năm học " + plan.StartsAt[:min(4, len(plan.StartsAt))] + "–" + plan.EndsAt[:min(4, len(plan.EndsAt))]
		}
	}
	return plan
}

// promotionYearTx returns the target year, creating it with its two terms. A
// year the administrator already prepared under the same name is reused.
func promotionYearTx(tx *gorm.DB, actor identity.Principal, source Year, plan *PromotionPlan) (Year, bool, error) {
	var found []Year
	if err := tx.Where("lower(name)=lower(?) AND deleted_at IS NULL", plan.Name).Find(&found).Error; err != nil {
		return Year{}, false, err
	}
	if len(found) > 1 {
		return Year{}, false, conflict("Có nhiều năm học trùng tên " + plan.Name)
	}
	if len(found) == 1 {
		target := found[0]
		if target.ID == source.ID || target.Status == "COMPLETED" || target.StartsAt.Before(source.EndsAt) {
			return target, false, conflict("Năm học " + target.Name + " không thể dùng làm năm học mới")
		}
		var terms []Term
		if err := tx.Where("academic_year_id=? AND deleted_at IS NULL", target.ID).Order("display_order").Find(&terms).Error; err != nil {
			return target, false, err
		}
		plan.Name = target.Name
		plan.StartsAt = target.StartsAt.In(schoolZone).Format("2006-01-02")
		plan.EndsAt = target.EndsAt.Add(-time.Nanosecond).In(schoolZone).Format("2006-01-02")
		plan.Terms = []Dates{}
		for _, term := range terms {
			plan.Terms = append(plan.Terms, Dates{StartsAt: term.StartsAt.In(schoolZone).Format("2006-01-02"), EndsAt: term.EndsAt.Add(-time.Nanosecond).In(schoolZone).Format("2006-01-02")})
		}
		return target, true, nil
	}
	target := Year{Record: nowRecord(), Name: plan.Name, Status: "UPCOMING", DateBoundaryMode: "EXCLUSIVE"}
	if !textOK(target.Name, 4) {
		return target, false, invalid("Tên năm học tối thiểu 4 ký tự")
	}
	if err := setDates(&plan.StartsAt, &plan.EndsAt, &target.StartsAt, &target.EndsAt); err != nil {
		return target, false, err
	}
	if target.StartsAt.Before(source.EndsAt) {
		return target, false, invalid("Năm học mới phải bắt đầu sau khi năm học cũ kết thúc")
	}
	if len(plan.Terms) == 0 {
		var terms []Term
		if err := tx.Where("academic_year_id=? AND deleted_at IS NULL", source.ID).Order("display_order").Find(&terms).Error; err != nil {
			return target, false, err
		}
		for _, term := range terms {
			plan.Terms = append(plan.Terms, Dates{
				StartsAt: term.StartsAt.In(schoolZone).AddDate(1, 0, 0).Format("2006-01-02"),
				EndsAt:   term.EndsAt.Add(-time.Nanosecond).In(schoolZone).AddDate(1, 0, 0).Format("2006-01-02"),
			})
		}
	}
	if len(plan.Terms) != 2 {
		return target, false, invalid("Năm học phải có đúng hai học kỳ")
	}
	if err := tx.Create(&target).Error; err != nil {
		return target, false, err
	}
	if err := createTermsTx(tx, target, plan.Terms); err != nil {
		return target, false, err
	}
	return target, false, audit(tx, actor, target.ID, "year.promotion")
}

// promoteTx moves every active student of the source year one grade level up.
// Old enrolments, courses and marks stay in the source year as they are. Scores
// are not considered: nobody repeats a year.
func promoteTx(tx *gorm.DB, actor identity.Principal, plan PromotionPlan) (PromotionResult, uuid.UUID, error) {
	result := PromotionResult{Classes: []PromotionClass{}}
	source, err := requireYear(tx, plan.SourceYearID)
	if err != nil {
		return result, uuid.Nil, err
	}
	plan = completePlan(plan, source)
	target, exists, err := promotionYearTx(tx, actor, source, &plan)
	if err != nil {
		return result, uuid.Nil, err
	}
	result.Plan, result.YearExists = plan, exists

	var levels []GradeLevel
	if err = tx.Where("deleted_at IS NULL").Order("sort_order,name,id").Find(&levels).Error; err != nil {
		return result, target.ID, err
	}
	levelByID := map[uuid.UUID]GradeLevel{}
	for _, level := range levels {
		levelByID[level.ID] = level
	}
	var classes, existing []Class
	if err = tx.Where("academic_year_id=? AND deleted_at IS NULL", source.ID).Order("code,id").Find(&classes).Error; err != nil {
		return result, target.ID, err
	}
	// Deleted classes still hold their code in the target year.
	if err = tx.Where("academic_year_id=?", target.ID).Find(&existing).Error; err != nil {
		return result, target.ID, err
	}
	targetByCode := map[string]Class{}
	for _, class := range existing {
		targetByCode[strings.ToLower(class.Code)] = class
	}
	claimed := map[string]bool{}

	for _, from := range classes {
		var rows []Enrollment
		if err = tx.Where("class_id=? AND left_at IS NULL", from.ID).Order("student_id").Find(&rows).Error; err != nil {
			return result, target.ID, err
		}
		ids := make([]uuid.UUID, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.StudentID)
		}
		users, err := identity.DirectoryTx(tx, identity.DirectoryQuery{IDs: ids, Role: "STUDENT", Active: true})
		if err != nil {
			return result, target.ID, err
		}
		item := PromotionClass{FromName: from.Name, Action: promotionSkip, Students: len(users), Inactive: len(rows) - len(users)}
		skip := func(reason string) {
			item.Reason = reason
			result.SkippedStudents += item.Students
			result.Classes = append(result.Classes, item)
		}
		if !from.IsActive {
			skip("Lớp không hoạt động")
			continue
		}
		if from.GradeLevelID == nil {
			skip("Lớp chưa được gán khối")
			continue
		}
		current, ok := levelByID[*from.GradeLevelID]
		if !ok {
			skip("Khối của lớp không còn trong danh mục")
			continue
		}
		next := []GradeLevel{}
		for _, level := range levels {
			if level.SortOrder > current.SortOrder && (len(next) == 0 || level.SortOrder == next[0].SortOrder) {
				next = append(next, level)
			}
		}
		if len(next) == 0 {
			item.Action, item.Reason = promotionGraduate, "Khối cuối cấp, học sinh không được xếp lớp mới"
			result.GraduatedStudents += item.Students
			result.Classes = append(result.Classes, item)
			continue
		}
		if len(next) > 1 {
			skip("Có nhiều khối cùng thứ tự ngay sau " + current.Name)
			continue
		}
		oldNumber, newNumber := digitRun.FindString(current.Name), digitRun.FindString(next[0].Name)
		code, name := replaceNumber(from.Code, oldNumber, newNumber), replaceNumber(from.Name, oldNumber, newNumber)
		key := strings.ToLower(code)
		if claimed[key] {
			skip("Trùng mã lớp mới " + code)
			continue
		}
		to, found := targetByCode[key]
		if found && (to.DeletedAt != nil || !to.IsActive || to.GradeLevelID != nil && *to.GradeLevelID != next[0].ID) {
			skip("Mã " + code + " trong năm học mới đã dùng cho lớp không phù hợp")
			continue
		}
		claimed[key] = true
		if !found {
			level := next[0].ID
			to = Class{Record: nowRecord(), Live: Live{IsActive: true}, AcademicYearID: target.ID, Code: code, Name: name, Keyword: keyword(code, name), GradeLevelID: &level}
			if err = tx.Create(&to).Error; err != nil {
				return result, target.ID, err
			}
			if err = audit(tx, actor, to.ID, "class.promotion"); err != nil {
				return result, target.ID, err
			}
			result.CreatedClasses++
		}
		item.Action, item.ToName = promotionMove, to.Name
		var placed []uuid.UUID
		if len(users) > 0 {
			userIDs := make([]uuid.UUID, 0, len(users))
			for _, user := range users {
				userIDs = append(userIDs, user.ID)
			}
			if err = tx.Model(&Enrollment{}).Where("academic_year_id=? AND left_at IS NULL AND student_id IN ?", target.ID, userIDs).Pluck("student_id", &placed).Error; err != nil {
				return result, target.ID, err
			}
		}
		already := map[uuid.UUID]bool{}
		for _, id := range placed {
			already[id] = true
		}
		at := nowUTC()
		for _, user := range users {
			if already[user.ID] {
				item.AlreadyPlaced++
				continue
			}
			row := Enrollment{Record: nowRecord(), ClassID: to.ID, AcademicYearID: target.ID, StudentID: user.ID, JoinedAt: at, IsActive: true}
			if err = tx.Create(&row).Error; err != nil {
				return result, target.ID, err
			}
			// A prepared class may already have open courses.
			if found {
				if err = syncCourseRosterTx(tx, actor, row); err != nil {
					return result, target.ID, err
				}
			}
			if err = auditEvent(tx, actor, row.ID, "class.enrollment.promoted", EnrollmentChanged, EnrollmentChangedPayload{AggregateID: row.ID, ClassID: row.ClassID, AcademicYearID: row.AcademicYearID, StudentID: row.StudentID, Revision: 1, JoinedAt: row.JoinedAt}); err != nil {
				return result, target.ID, err
			}
			item.Moved++
		}
		result.MovedStudents += item.Moved
		result.Classes = append(result.Classes, item)
	}
	return result, target.ID, nil
}

// promotionAdmin requires every right the automatic run exercises.
func promotionAdmin(actor identity.Principal) error {
	if actor.User.Role != "ADMIN" || !actor.Can("academic.create") || !actor.Can("classes.create") || !actor.Can("classes.assign") {
		return identity.ErrForbidden
	}
	return nil
}

func previewPromotionTx(tx *gorm.DB, actor identity.Principal, plan PromotionPlan) (PromotionResult, error) {
	var done int64
	if err := tx.Model(&YearPromotion{}).Where("source_year_id=? AND status='COMPLETED'", plan.SourceYearID).Count(&done).Error; err != nil {
		return PromotionResult{}, err
	}
	if done > 0 {
		return PromotionResult{}, conflict("Năm học này đã được lên lớp")
	}
	var result PromotionResult
	// A savepoint runs the real steps and then discards them.
	err := tx.Transaction(func(inner *gorm.DB) error {
		var err error
		if result, _, err = promoteTx(inner, actor, plan); err != nil {
			return err
		}
		return errPromotionPreview
	})
	if errors.Is(err, errPromotionPreview) {
		err = nil
	}
	return result, err
}

// PreviewPromotion reports what the run would do now, without changing data.
func (s *Service) PreviewPromotion(ctx context.Context, t tenancy.Tenant, p identity.Principal, plan PromotionPlan) (PromotionResult, error) {
	var out PromotionResult
	err := s.within(ctx, t, p, true, []string{"classes.assign"}, func(tx *gorm.DB, actor identity.Principal) error {
		if err := promotionAdmin(actor); err != nil {
			return err
		}
		var err error
		out, err = previewPromotionTx(tx, actor, plan)
		if err != nil {
			return err
		}
		return errPromotionPreview
	})
	if errors.Is(err, errPromotionPreview) {
		err = nil
	}
	return out, err
}

func (s *Service) Promotions(ctx context.Context, t tenancy.Tenant, p identity.Principal) ([]YearPromotion, error) {
	out := []YearPromotion{}
	err := s.within(ctx, t, p, false, []string{"academic.read"}, func(tx *gorm.DB, _ identity.Principal) error {
		return tx.Order("created_at DESC,id").Limit(50).Find(&out).Error
	})
	return out, err
}

// SchedulePromotion sets (or replaces) the time at which a year is promoted.
func (s *Service) SchedulePromotion(ctx context.Context, t tenancy.Tenant, p identity.Principal, in SchedulePromotionInput) (YearPromotion, error) {
	var out YearPromotion
	if in.RunAt.IsZero() || in.RunAt.Before(nowUTC().Add(-5*time.Minute)) {
		return out, invalid("Thời điểm chạy phải từ hiện tại trở đi")
	}
	err := s.within(ctx, t, p, true, []string{"classes.assign"}, func(tx *gorm.DB, actor identity.Principal) error {
		if err := promotionAdmin(actor); err != nil {
			return err
		}
		preview, err := previewPromotionTx(tx, actor, in.PromotionPlan)
		if err != nil {
			return err
		}
		at := nowUTC()
		if err = tx.Model(&YearPromotion{}).Where("source_year_id=? AND status='SCHEDULED'", in.SourceYearID).Updates(map[string]any{"status": "CANCELLED", "updated_at": at, "finished_at": at}).Error; err != nil {
			return err
		}
		out = YearPromotion{Record: nowRecord(), SourceYearID: in.SourceYearID, Plan: preview.Plan, RunAt: in.RunAt.UTC().Truncate(time.Microsecond), Status: "SCHEDULED", CreatedByID: actor.User.ID}
		if err = tx.Create(&out).Error; err != nil {
			return err
		}
		return audit(tx, actor, out.ID, "year.promotion.schedule")
	})
	return out, err
}

func (s *Service) CancelPromotion(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) error {
	return s.within(ctx, t, p, true, []string{"classes.assign"}, func(tx *gorm.DB, actor identity.Principal) error {
		if err := promotionAdmin(actor); err != nil {
			return err
		}
		at := nowUTC()
		changed := tx.Model(&YearPromotion{}).Where("id=? AND status='SCHEDULED'", id).Updates(map[string]any{"status": "CANCELLED", "updated_at": at, "finished_at": at})
		if changed.Error != nil {
			return changed.Error
		}
		if changed.RowsAffected == 0 {
			return conflict("Lịch lên lớp không còn chờ chạy; hãy tải lại")
		}
		return audit(tx, actor, id, "year.promotion.cancel")
	})
}

// RunDuePromotion is the scheduler entry point. It runs at most one due
// schedule in one transaction, so a promotion is applied completely or not at
// all. A broken rule marks the schedule FAILED with the reason; any other error
// leaves it SCHEDULED for the next tick.
func (s *Service) RunDuePromotion(ctx context.Context, t tenancy.Tenant) (*YearPromotion, error) {
	var ran *YearPromotion
	err := s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		const due = "status='SCHEDULED' AND run_at<=now()"
		var count int64
		if err := tx.Model(&YearPromotion{}).Where(due).Count(&count).Error; err != nil || count == 0 {
			return err
		}
		if err := GateTx(tx, true); err != nil {
			return err
		}
		var rows []YearPromotion
		if err := tx.Raw("SELECT * FROM year_promotions WHERE " + due + " ORDER BY run_at,id LIMIT 1 FOR UPDATE SKIP LOCKED").Scan(&rows).Error; err != nil || len(rows) == 0 {
			return err
		}
		row := rows[0]
		err := tx.Transaction(func(inner *gorm.DB) error {
			users, err := identity.DirectoryTx(inner, identity.DirectoryQuery{IDs: []uuid.UUID{row.CreatedByID}, Role: "ADMIN", Active: true})
			if err != nil {
				return err
			}
			if len(users) != 1 {
				return conflict("Tài khoản quản trị đã đặt lịch không còn hoạt động; hãy đặt lịch lại")
			}
			if err = inner.Exec(`SELECT set_config('estude.actor_id',?,true),set_config('estude.actor_role',?,true)`, users[0].ID.String(), users[0].Role).Error; err != nil {
				return err
			}
			result, targetID, err := promoteTx(inner, identity.Principal{User: users[0]}, row.Plan)
			if err != nil {
				return err
			}
			row.Result, row.TargetYearID = &result, &targetID
			return nil
		})
		row.Status = "COMPLETED"
		if err != nil {
			message, ok := businessMessage(err)
			if !ok {
				return err
			}
			row.Status, row.ErrorMessage, row.Result, row.TargetYearID = "FAILED", message, nil, nil
		}
		at := nowUTC()
		row.UpdatedAt, row.FinishedAt = at, &at
		if err = tx.Save(&row).Error; err != nil {
			return err
		}
		ran = &row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ran, nil
}
