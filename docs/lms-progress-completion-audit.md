# Progress/Completion — source audit before implementation

Ngày 01/10/2026. Audit mã nguồn chỉ đọc; chưa sửa dữ liệu MongoDB. Phạm vi: schema Prisma, ContentService/ContentController, AssignmentService, AssessmentService, Unified Gradebook, Student Web và Mobile content.

1. **Resource/Lesson open event:** chưa lưu. `studentResourceAccess` chỉ kiểm quyền rồi cấp URL file/link; `studentLesson` chỉ đọc. Teacher preview đi route riêng. Legacy material preview có route riêng.
2. **Progress/completed field:** chưa có model Student Resource/Lesson/Topic Progress. `ClassTopic.contentRevision` và `Lesson.revision` là revision nội dung, không là completion. `ExamClassAnalysis.completedAt` là thời gian hoàn thành job phân tích, không là tiến độ học sinh. Web hiện tự đếm Exam `SUBMITTED` là “đã hoàn thành”; với Essay PARTIAL đây là sai.
3. **Activity trong Lesson:** Lesson có `LessonResource[]` và `Assignment[]`. Exam/Quiz có class/subject, nhưng **chưa có `lessonId`**; `topicName` là text, không đủ làm khóa liên kết. Study Coach là luồng riêng. Course tree trả resources, Assignment/Exam được tải bằng API riêng.
4. **Assignment completion evidence:** `Submission` là bản nộp hợp lệ sau validation, có `submittedAt`, `isLate`, status WAITING_FOR_GRADING/GRADED_DRAFT/RETURNED; `AssignmentRecipient.excusedAt` phân biệt EXCUSED. MISSING là projection không có Submission, không phải điểm 0. `returnedScore`/StudentGrade thuộc performance, không cần cho completion mặc định SUBMITTED.
5. **Exam completion evidence:** `ExamAttempt.status=SUBMITTED` chưa đủ với Essay; phải kiểm `gradingStatus=FINALIZED`. Multiple attempts có thể đồng thời có lượt mới IN_PROGRESS và lượt cũ FINALIZED. Grade DRAFT/PUBLISHED độc lập với completion. Legacy attempt có thể thiếu gradingStatus/snapshot, không tự diễn giải.
6. **Resource viewed:** hiện không có cách tin cậy xác định. Browser/Mobile gọi access endpoint để mở URL, nhưng server không ghi event. Mở URL chỉ chứng minh access được cấp, không chứng minh đọc/hiểu nội dung.
7. **Reuse event/audit:** Submission và ExamAttempt là nguồn chuẩn; GradeRecordAudit là audit điểm, không là progress. Content access không có audit phù hợp. Cần record xem Resource riêng, không copy grade/submission state.
8. **Transfer:** content thường yêu cầu active ClassStudentEnrollment + active SubjectTeacherAssignment, nên chuyển lớp mất quyền truy cập nội dung hiện tại; Assignment/Exam đã có recipient/history access riêng. Không xóa dữ liệu nguồn khi chuyển lớp.
9. **Archive/unpublish:** published Topic/Lesson/Resource được archive thay vì hard delete và Student API lọc khỏi active tree; hiện chưa có completion history để giữ. Resource/Assignment/Exam lịch sử cần evidence bền vững, current denominator chỉ dùng nội dung active/visible.
10. **UI tự suy luận:** Web course overview đếm `currentAttempt.status === SUBMITTED` như completed Exam. Mobile chỉ mở resource, chưa hiển thị progress. Study Coach có completion/analytics riêng, không liên quan official Lesson Progress.

## Design direction after audit

- Reuse Class+Subject course context; no Course entity, no duplicate Gradebook.
- Completion rules by activity type: Resource VIEWED; Assignment SUBMITTED by default with EXCUSED satisfied; Exam FINALIZED by default. Optional/PASSED policies may be represented but cannot be inferred from raw score without explicit config.
- Persist only resource access evidence and per-revision Lesson completion snapshot. Derive Assignment/Exam state from canonical collections; read-time reconciliation repairs missed projection writes.
- Add explicit `Exam.lessonId` for new exams attached to Lesson. Historical Exam without `lessonId` stays outside Lesson denominator; do not guess from `topicName`.
- Required/optional flags on Lesson and activities. Empty required-activity Lesson is NOT_STARTED until explicit future policy; never automatically complete by vacuous truth.
- On requirement edits to a published Lesson, increment requirement revision. Completed snapshot from an older revision stays completed until an explicit reopen workflow (deferred); new/incomplete students use current revision.
- Teacher class read must batch curriculum/evidence, not run one query per student × lesson. Student view must use current enrollment; historical completion survives transfer/archive but does not grant active content access.
