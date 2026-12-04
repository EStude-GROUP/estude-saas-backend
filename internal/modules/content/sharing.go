package content

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

type Target struct {
	CourseOfferingID *uuid.UUID `json:"courseOfferingId,omitempty"`
	ClassID          uuid.UUID  `json:"classId"`
	SubjectID        uuid.UUID  `json:"subjectId"`
	TopicID          *uuid.UUID `json:"topicId"`
	LessonID         *uuid.UUID `json:"lessonId"`
	TopicName        string     `json:"topicName"`
}
type AssignInput struct {
	CourseOfferingID *uuid.UUID  `json:"courseOfferingId,omitempty"`
	MaterialIDs      []uuid.UUID `json:"materialIds"`
	Targets          []Target    `json:"targets"`
}
type AssignResult struct {
	AssignedCount int `json:"assignedCount"`
	SkippedCount  int `json:"skippedCount"`
	MaterialCount int `json:"materialCount"`
	TopicCount    int `json:"topicCount"`
}

func (s *Service) Assign(ctx context.Context, t tenancy.Tenant, p identity.Principal, in AssignInput) (AssignResult, error) {
	var out AssignResult
	e := s.within(ctx, t, p, true, "materials.assign", func(tx *gorm.DB, a identity.Principal) error {
		if len(in.MaterialIDs) < 1 || len(in.MaterialIDs) > 100 || len(in.Targets) < 1 || len(in.Targets) > 50 {
			return invalid("Chọn từ 1 đến 100 tài liệu và 1 đến 50 đích")
		}
		materials := []Material{}
		seen := map[uuid.UUID]bool{}
		for _, id := range in.MaterialIDs {
			if seen[id] {
				continue
			}
			m, e := material(tx, a, id, true)
			if e != nil {
				return e
			}
			seen[id] = true
			materials = append(materials, m)
		}
		out.MaterialCount = len(materials)
		topics := map[uuid.UUID]bool{}
		for _, target := range in.Targets {
			courseID := target.CourseOfferingID
			if courseID == nil {
				courseID = in.CourseOfferingID
			} else if in.CourseOfferingID != nil && *courseID != *in.CourseOfferingID {
				return invalid("Môn học theo lớp của đích không khớp yêu cầu")
			}
			if e := tx.Exec("SELECT set_config('estude.work_course','',true)").Error; e != nil {
				return e
			}
			bound, bindErr := academic.BindCourseTx(tx, a, target.ClassID, target.SubjectID, uuid.Nil, courseID, "PLAN")
			if bindErr != nil {
				return bindErr
			}
			if e := teacher(tx, a, target.ClassID, target.SubjectID); e != nil {
				return e
			}
			if target.TopicID != nil && target.TopicName != "" {
				return invalid("Chỉ chọn một chủ đề")
			}
			var top Topic
			var l Lesson
			var e error
			if target.LessonID != nil {
				l, top, e = lesson(tx, a, *target.LessonID, false)
				if e != nil {
					return e
				}
				if target.TopicID != nil && *target.TopicID != top.ID {
					return invalid("Bài học không thuộc chủ đề")
				}
			} else {
				if target.TopicID != nil {
					top, e = topic(tx, a, *target.TopicID, false)
					if e != nil {
						return e
					}
				} else if validText(target.TopicName, 2, 120) {
					e = academic.CourseRows(tx, "course_offering_id").Where("class_id=? AND subject_id=? AND name=?", target.ClassID, target.SubjectID, target.TopicName).Take(&top).Error
					if e == gorm.ErrRecordNotFound {
						top = Topic{CourseOfferingID: bound, Record: record(), State: state(), ClassID: target.ClassID, SubjectID: target.SubjectID, TeacherID: a.User.ID, Name: target.TopicName}
						if e = tx.Create(&top).Error; e != nil {
							return e
						}
						if e = move(tx, "topic", top.ClassID, top.SubjectID, top.ID, nil); e != nil {
							return e
						}
					} else if e != nil {
						return e
					}
					if top.DeletedAt != nil {
						return conflict("Chủ đề đã xóa; dùng tên khác")
					}
				} else {
					return invalid("Chọn chủ đề và bài học")
				}
				if top.ClassID != target.ClassID || top.SubjectID != target.SubjectID {
					return invalid("Chủ đề không thuộc lớp/môn")
				}
				if e = topicMatchesCourseTx(tx, top, bound); e != nil {
					return e
				}
				l, e = defaultLesson(tx, a, top)
				if e != nil {
					return e
				}
			}
			if top.ClassID != target.ClassID || top.SubjectID != target.SubjectID {
				return invalid("Bài học không thuộc lớp/môn")
			}
			if e = topicMatchesCourseTx(tx, top, bound); e != nil {
				return e
			}
			if top.Status == "ARCHIVED" || l.Status == "ARCHIVED" {
				return conflict("Nội dung đã lưu trữ")
			}
			topics[top.ID] = true
			for _, m := range materials {
				var n int64
				if e = tx.Model(&Resource{}).Where("lesson_id=? AND material_id=? AND deleted_at IS NULL", l.ID, m.ID).Count(&n).Error; e != nil {
					return e
				}
				if n > 0 {
					out.SkippedCount++
					continue
				}
				r := Resource{Record: record(), State: state(), LessonID: l.ID, MaterialID: &m.ID, Title: m.OriginalName, Type: fileKind(m.MimeType), CreatedBy: a.User.ID, RequiredForCompletion: true}
				if e = tx.Create(&r).Error; e != nil {
					return e
				}
				if e = move(tx, "resource", l.ID, uuid.Nil, r.ID, nil); e != nil {
					return e
				}
				if e = audit(tx, a, r.ID, "material.assign"); e != nil {
					return e
				}
				out.AssignedCount++
			}
		}
		out.TopicCount = len(topics)
		return nil
	})
	return out, e
}
func (s *Service) Show(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (Resource, error) {
	var out Resource
	e := s.within(ctx, t, p, true, "teaching.update", func(tx *gorm.DB, a identity.Principal) error {
		r, l, top, e := resource(tx, a, id, false)
		if e != nil {
			return e
		}
		if r.Status == "ARCHIVED" || l.Status == "ARCHIVED" || top.Status == "ARCHIVED" {
			return conflict("Khôi phục nội dung đã lưu trữ trước khi chia sẻ")
		}
		if e = readyResource(tx, r); e != nil {
			return e
		}
		if r.MaterialID != nil {
			var m Material
			if e = tx.First(&m, "id=?", *r.MaterialID).Error; e != nil {
				return e
			}
			if s.Storage == nil {
				return &Error{503, "Chưa cấu hình lưu trữ"}
			}
			if _, e = s.Storage.AccessContentTx(ctx, tx, t, m.ObjectID, true); e != nil {
				return e
			}
		}
		if top.Status != "PUBLISHED" {
			var n int64
			if e = tx.Model(&Lesson{}).Where("topic_id=? AND id<>? AND status='PUBLISHED' AND deleted_at IS NULL", top.ID, l.ID).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Chủ đề có bài học khác đã công bố; kiểm tra và bật chủ đề riêng")
			}
		}
		if l.Status != "PUBLISHED" || top.Status != "PUBLISHED" {
			if l.Status != "PUBLISHED" && (l.Content != "" || l.Description != "") {
				return conflict("Bài học có nội dung riêng; kiểm tra và bật bài học trước")
			}
			var n int64
			if e = tx.Model(&Resource{}).Where("lesson_id=? AND id<>? AND status='PUBLISHED' AND deleted_at IS NULL", l.ID, r.ID).Count(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return conflict("Bài học có tài nguyên khác đã công bố; kiểm tra và bật bài học riêng")
			}
			if e = s.guard(tx, []uuid.UUID{l.ID}, "SHOW"); e != nil {
				return e
			}
		}
		for _, v := range []struct {
			model any
			state *State
			rec   *Record
		}{{&top, &top.State, &top.Record}, {&l, &l.State, &l.Record}, {&r, &r.State, &r.Record}} {
			if v.state.Status == "PUBLISHED" {
				continue
			}
			if e = lifecycle(v.state, Input{Status: "PUBLISHED"}); e != nil {
				return e
			}
			v.state.Revision++
			v.rec.UpdatedAt = time.Now().UTC()
			if e = tx.Save(v.model).Error; e != nil {
				return e
			}
		}
		if e = tx.Model(&Lesson{}).Where("id=?", l.ID).Update("requirement_revision", gorm.Expr("requirement_revision+1")).Error; e != nil {
			return e
		}
		out = r
		return audit(tx, a, id, "resource.show")
	})
	return out, e
}
