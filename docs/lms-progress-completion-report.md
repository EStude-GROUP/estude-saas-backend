# LMS Estude — Progress / Completion implementation report

Ngày 01/10/2026. Phạm vi: Class + Subject → Topic → Lesson → Resource / Assignment / Exam. Không triển khai Attendance, Calendar, Analytics, AI, Report tổng thể hay thay đổi công thức Unified Gradebook. [Audit nguồn trước khi triển khai](lms-progress-completion-audit.md).

## 1. Existing State

Trước task, hệ thống không có bằng chứng học sinh mở Resource hay hoàn thành Lesson; `Lesson.revision` chỉ là revision nội dung. Submission và ExamAttempt đã có lifecycle đáng tin cậy. Exam không có khóa Lesson, chỉ có `topicName` dạng chữ. Web từng đếm Exam `SUBMITTED` là đã hoàn thành, sai với Essay `PARTIAL`; Mobile chưa hiển thị progress. Không tái sử dụng GradeRecordAudit làm event tiến độ.

## 2. Architecture Decision

Giữ Class + Subject làm course context, không tạo Course entity. `ProgressService` đọc đồng loạt cây nội dung và evidence, tính trạng thái tại thời điểm truy vấn. Chỉ lưu `StudentResourceProgress` (bằng chứng access) và `StudentLessonCompletion` (snapshot completion theo revision); Submission, AssignmentRecipient, ExamAttempt, ExamRecipient vẫn là nguồn thật cho activity. Hook trong transaction nguồn ghi snapshot sớm; read-time reconciliation có thể tái tạo snapshot nếu hook trước đó bỏ lỡ. Không tạo Grade hay điểm mới từ Progress.

## 3. Completion Rule Model

Resource: `VIEWED` khi access endpoint hợp lệ cấp URL. Assignment: `SUBMITTED` mặc định, `GRADED` khi Submission có `gradedAt`, `PASSED` khi có `returnedScore` đạt `passingScore` cấu hình. Exam: `FINALIZED` mặc định, `PASSED` khi attempt FINALIZED có điểm đạt `settings.passingScore` cấu hình. `PASSED` không chọn highest score ngầm; chỉ cần **một** attempt thỏa rule. UI hiện ưu tiên rule mặc định; rule nâng cao đã có ở DTO/service nhưng chưa có trình cấu hình đầy đủ trên Web.

## 4. Resource Completion

Sau khi kiểm tra active enrollment, topic/lesson/resource published và cửa sổ truy cập, endpoint student access ghi `studentId + resourceId`, `firstViewedAt`, `lastViewedAt`, `completedAt` theo giờ server. Upsert theo ID xác định và unique compound index: mở lại không tạo bản ghi khác. Teacher preview không đi qua bước ghi này. Đây là bằng chứng **được cấp quyền mở URL**, không chứng minh PDF/video đã đọc hết hay hiểu bài. Legacy material preview ngoài Lesson không được ngụy tạo thành Resource completion.

## 5. Assignment Completion

Chỉ Assignment PUBLISHED có recipient snapshot mới tạo nghĩa vụ cho student. `SUBMITTED` dùng Submission hợp lệ, bao gồm nộp muộn và điểm 0/chưa chấm; MISSING không hoàn thành và không biến thành score 0. `EXCUSED` được tính là satisfied cho requirement, không sinh Grade. Nộp/chấm/trả/miễn gọi reconcile trong transaction Assignment. Student vào lớp sau thời điểm publish không bị tự thêm vào recipient lịch sử.

## 6. Exam Completion

Chỉ Exam `ASSIGNED_EXAM` published, đã đến `startsAt`, gắn `lessonId` rõ ràng và có ExamRecipient snapshot mới vào Lesson. `IN_PROGRESS`, `SUBMITTED`/Essay `PARTIAL` không đủ; một attempt `FINALIZED` là đủ dù Grade DRAFT/chưa publish hoặc điểm 0. Attempt mới đang làm không xóa completion cũ. Study Coach và Exam lịch sử không có `lessonId` không tự vào denominator; không suy liên kết từ `topicName`. Hoàn tất objective/manual gọi reconcile trong transaction Exam.

## 7. Lesson Progress

Không có interaction hợp lệ với required activity: `NOT_STARTED`; có một phần: `IN_PROGRESS`; đủ tất cả: `COMPLETED`. Công thức activity = số required activity satisfied / tổng required activity. Optional vẫn hiển thị nhưng không làm giảm %. Lesson không có required activity không tự hoàn thành: học sinh phải bấm Mark Complete, server kiểm tra lại điều kiện và lưu snapshot. `completedAt` lấy từ evidence/server, không tin thời gian client. Nếu chưa có required activity và chưa bấm, phần trăm là 0.

## 8. Topic Progress

Topic chỉ đếm Lesson published, đang visible, `requiredForCompletion=true`. Topic % = required Lesson completed / required Lesson. Kiểm thử 3/5 = 60%; optional/draft không vào mẫu số. Không có required Lesson thì 0%/NOT_STARTED, không tự 100%.

## 9. Course/Class-Subject Progress

Course % = tổng required Lesson completed / tổng required Lesson published, visible và thuộc Class+Subject đang có enrollment/teacher assignment. Topic/Contents archived hoặc ngoài cửa sổ hiện tại không ở current denominator. 0 required Lesson → 0% để tránh “hoàn thành” khóa rỗng. Không tính số click, Grade hay điểm trung bình. Ví dụ kiểm thử 4/6 = 66,67%.

## 10. Required vs Optional

Lesson, LessonResource, Assignment, Exam đều có `requiredForCompletion` (mặc định true). Web giáo viên chỉnh được Lesson, Resource, Assignment và Exam gắn Lesson; Exam không gắn Lesson nằm ngoài progress. Một học sinh không trong recipient snapshot không bị tạo nghĩa vụ giả. Optional activity vẫn có trạng thái riêng nhưng không giảm tỷ lệ hoàn thành Lesson; optional Lesson không giảm Topic/Course.

## 11. Requirement Revision Strategy

`Lesson.requirementRevision` tăng khi rule/required membership của Resource, Assignment, Exam đã publish thay đổi hoặc activity required được publish/archive. Snapshot `StudentLessonCompletion` ghi revision, danh sách activity/rule bắt buộc và completedAt. Student đã hoàn thành revision cũ vẫn `COMPLETED`, response báo `protectedByPriorRevision`; nếu sau đó đáp ứng đủ requirement mới, revision mới được ghi nhận và không còn cờ bảo vệ. Người chưa hoàn thành theo requirement hiện tại. Không âm thầm reopen. Hành động quản trị “Apply Requirement to Existing Students”/reopen có audit và xác nhận nghiệp vụ riêng được **deferred**; hiện không có API xóa/ghi đè completion cũ.

## 12. Historical Data

Archive/unpublish loại khỏi current denominator nhưng không xóa Resource evidence hoặc Lesson completion snapshot. Transfer chấm dứt active course access; `lessonHistory` chỉ trả completion của chính student, kể cả sau transfer. Teacher mới theo current assignment xem được current class progress; creator không quyết định quyền. Historical Exam không có lessonId/audience được giữ nguyên, không backfill suy đoán. Lịch sử completion trước ngày triển khai không thể tái tạo từ lượt mở tài nguyên vì trước đó không có event. Màn hình duyệt toàn bộ lịch sử qua các lớp cũ chưa có; endpoint hiện tra cứu theo lessonId.

## 13. Permissions

Student progress/Mark Complete yêu cầu `learning.read`, enrollment còn active, tài khoản STUDENT ACTIVE, subject assignment còn active, content published/visible. Teacher view yêu cầu current teaching assignment (`teaching.read`) hoặc admin `academic.read`; batch roster chỉ lấy student active. Student không nhận studentId tùy ý qua URL và không xem progress người khác. Parent progress chưa được cấp endpoint; không dựa vào quan hệ parent-child để vượt quyền. Teacher preview không tạo Student Progress. Direct resource/empty-Lesson API kiểm tra lại trên server.

## 14. Web/Mobile Changes

Web Student hiển thị % course, Topic/Lesson/Activity status, optional marker, ghi chú revision cũ, Mark Complete cho Lesson không có required activity; refresh progress sau access Resource. Web overview sửa Exam completed count sang `hasFinalizedAttempt`. Web Teacher có bảng học sinh, %, số bài completed/in-progress/not-started, mở chi tiết Topic/Lesson/Activity và làm mới. Exam wizard cho chọn Lesson đã publish cùng lớp/môn; Assignment/Content editors có required toggle. Mobile **IMPLEMENTED ở mức cơ bản**: API/types, % môn, trạng thái Topic/Lesson/Resource/Assignment/Exam và nút hoàn thành Lesson rỗng; refresh sau access. Mobile không tái hiện đầy đủ thao tác Assignment/Exam trong màn hình nội dung này; các flow chuyên biệt vẫn riêng.

## 15. Performance / Reconciliation

Teacher roster được tải một lần; curriculum và evidence lấy theo các batch query cố định, không truy vấn DB theo từng student × lesson × activity. Tính toán in-memory theo roster và nội dung; cần đo tải lớn thực tế thêm. Năm index mới trên Resource Progress, Lesson Completion và Exam.lessonId đã được tạo trên database phát triển `estude`, rồi read-only verify `EXISTS` đúng định nghĩa; script `prisma/prepare-progress-completion.ts` mặc định chỉ lập kế hoạch, `--apply` cần xác nhận tên DB và cờ riêng. Reconcile đọc lại nguồn chuẩn; ID xác định + unique index chống duplicate khi retry/concurrent. Truy vấn nhiều collection không là snapshot xuyên request; source hook và read-time repair giới hạn thời gian lệch, nhưng có thể có một request đọc đúng lúc transaction khác đang commit cần refresh.

## 16. Test Results

- Backend build, TypeScript seed compile, lint, full unit suite: đạt (61 suite, 667 test) sau cập nhật fixture và manifest index.
- Web production build và 32 test Content/Assignment/Gradebook: đạt. Mobile `tsc --noEmit`: đạt.
- `test:progress:integration`: đạt với fixture MongoDB rollback-only; kiểm tra access/permission, draft, idempotency, late/excused, Essay PARTIAL/FINALIZED, optional, bảo vệ revision cũ rồi ghi revision mới khi đủ requirement, 3/5=60%, 4/6=66,67%, manual retry, teacher replacement, archive, transfer. Sau rollback không còn Resource/Lesson Progress fixture.
- `test:assignments:integration`: 76 HTTP checks đạt; fixture Assignment và completion snapshot đã dọn. `test:exams:completion`: đạt rollback-only; kiểm tra Essay PARTIAL không hoàn thành Lesson, FINALIZED hoàn thành khi Grade còn DRAFT.
- Hậu kiểm Gradebook chỉ đọc sau HTTP fixture: 15 GradeItem EXAM, 6 StudentGrade DRAFT, 21 audit, 0 Assignment/recipient, 0 bất biến orphan/duplicate sai và 2 Exam quarantine không đổi. Database hiện có 25 Exam/29 Attempt, khác snapshot báo cáo 29/09 (24/27); không quy sự tăng đó cho task này, và fixture của task đã rollback/dọn.

## 17. Remaining Issues

1. Explicit reopen/recalculate khi giáo viên muốn áp revision mới cho học sinh đã hoàn thành: deferred theo chính sách bảo toàn lịch sử, cần yêu cầu và audit riêng.
2. Historical activity detail khi đã archive hiện chỉ có snapshot required IDs/rules và event nguồn; chưa có UI duyệt lịch sử đa lớp. Không backfill viewed cũ hoặc gắn Exam legacy bằng suy đoán.
3. Parent progress, UI cấu hình rule GRADED/PASSED đầy đủ và benchmark tải lớn chưa triển khai. Không cản các rule mặc định của Progress cơ bản.
4. Chưa chạy end-to-end trên thiết bị Mobile thật; typecheck và API/UI integration ở mức code đã đạt.

## 18. Final Conclusion

1. Resource completion: từ `StudentResourceProgress` do student access endpoint ghi sau kiểm tra quyền.
2. Assignment completion: từ Submission canonical + AssignmentRecipient/EXCUSED và rule cấu hình.
3. Exam completion: từ ExamAttempt `FINALIZED` + ExamRecipient, chỉ khi gắn Lesson rõ ràng.
4. Progress có duplicate Grade không? **Không**; không tạo/sao chép StudentGrade hoặc dùng điểm làm tỷ lệ mặc định.
5. Required/Optional đã phân biệt chưa? **Có** ở Lesson và ba loại activity.
6. Lesson completion đáng tin cậy chưa? **Có cho nội dung mới có evidence**, revision snapshot và server validation; lịch sử trước task không thể đoán lại.
7. Topic progress đúng không? **Có** theo required published Lesson; ca 3/5 = 60% đã kiểm thử.
8. Overall Class+Subject progress đúng không? **Có** theo cùng denominator; ca 4/6 = 66,67% đã kiểm thử.
9. Teacher thay requirement có phá lịch sử không? **Không**; completion revision cũ được bảo vệ, explicit reopen deferred.
10. Student transfer có mất progress không? **Không**; mất active access lớp cũ, snapshot vẫn còn.
11. Progress cơ bản còn thiếu gì? **Không ở rule mặc định/Web và Mobile cơ bản**; các mục ở §17 là mở rộng/historical UI.
12. Có thể chuyển sang Attendance chưa? **Có ở mức hoàn tất Progress cơ bản**, nhưng chỉ khi có task/ủy quyền riêng; task này dừng tại đây.
