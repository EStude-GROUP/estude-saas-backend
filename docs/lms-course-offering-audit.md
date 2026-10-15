# LMS Estude — CourseOffering audit và thiết kế trước triển khai

Ngày 01/10/2026. Phạm vi: **chỉ audit + design** theo yêu cầu; chưa tạo CourseOffering, chưa sửa schema/app/API/UI, chưa migration hay ghi database. Kiểm kê DB phát triển cấu hình trong `estude-backend/.env` bằng [`prisma/course-offering-readonly-audit.ts`](../prisma/course-offering-readonly-audit.ts). Script chỉ gọi `findMany`, join trong bộ nhớ và xuất số liệu tổng hợp; không in connection string, ID/tên cá nhân hoặc điểm học sinh. Đã typecheck và quét lời gọi mutation trước khi chạy. Truy vấn liên collection không phải transactional snapshot; số liệu có thể đổi nếu ứng dụng ghi đồng thời. **Không dùng báo cáo này làm lệnh phê duyệt migration.**

## 1. Current Model

`Subject` là danh mục. Course đang là **identity ngầm** `(SchoolClass, Subject)` được biểu diễn qua `SubjectTeacherAssignment`, unique `(classId, subjectId)`; mỗi lớp thuộc một AcademicYear. Student thuộc `ClassStudentEnrollment`, không có enrollment theo môn. `ClassTopic` chứa `classId/subjectId` nhưng không có `termId`; `Lesson → LessonResource`. Assignment lấy lớp/môn qua Lesson/Topic và lưu `termId`; Assigned Exam có lớp/môn và `termId?`; Gradebook/GradeItem và AttendanceSession lưu lớp/môn/Term; Progress suy lớp/môn từ nội dung. Chưa có CourseOffering, CourseTeacherAssignment hay CourseEnrollment.

Admin tạo AcademicYear/Term, Class, Subject và phân công bộ môn; Teacher quản lý nội dung trong lớp được phân công. Teacher mới đang được phép tiếp quản content theo phân công hiện tại, không theo creator. Teacher Web `/teacher/courses` vừa là danh sách phẳng các cặp lớp–môn có phân công, còn thao tác authoring thực chất ở `/teacher/classes/{classId}`. Student `/student/courses` lấy các SubjectTeacherAssignment của lớp đang theo học, không kiểm tra Course Open hay enrollment môn riêng. Quyết định cũ “không tạo Course entity” ghi trong [lms-content-structure.md](lms-content-structure.md) dựa trên giả định chưa cần enrollment độc lập/co-teaching; yêu cầu mới đã thay đổi giả định đó.

## 2. Current Problems

1. Subject Catalog, môn dạy tại lớp và Course bị gọi gần như một đối tượng dù ý nghĩa khác nhau; không có lifecycle riêng của lần tổ chức dạy học.
2. Current class roster quyết định Student course list, Progress và nhiều access check; học sinh cùng lớp không thể chỉ học một subset môn hoặc vào nhóm bổ trợ độc lập.
3. Unique `(classId,subjectId)` giới hạn một teacher row; thay giáo viên ghi đè `teacherId` trên row cũ, không giữ assignment interval/role để chứng minh ai phụ trách ở thời điểm nào. Không có co-teaching.
4. Topic không có Term. Cùng lớp–môn có thể trải HK1/HK2; gán Topic bằng Term đang active hoặc ngày tạo sẽ là suy đoán, không phải provenance.
5. Content/Gradebook/Attendance và các activity vẫn neo vào lớp–môn/Term; hai section cùng cặp lớp–môn–Term không thể phân biệt an toàn bằng khóa cũ.
6. Cấu trúc Topic/Lesson mỗi lớp riêng; file LearningMaterial tái sử dụng được nhưng chưa có copy cấu trúc khóa học. Menu Teacher đã dễ tìm hơn, song chỉ là thay UX, không giải quyết mô hình.

## 3. Existing Data

Kết quả DB phát triển tại thời điểm chạy script:

| Nhóm | Kết quả |
| --- | --- |
| AcademicYear / Term / Class / Subject | 1 / 2 / 9 / 11; cả 2 Term đang `UPCOMING`, 9 Class và 11 Subject active |
| Cặp Class–Subject từng được tham chiếu | **10** distinct; **4** có cả Class và Subject hiện hữu, **6** thiếu Subject |
| Bằng chứng Term trực tiếp trên các cặp | 3 cặp có đúng một Term hợp lệ, 7 cặp không có Term trực tiếp, 0 cặp nhiều Term; **3 pair–Term scope ứng viên**, chưa phải 3 Course đã duyệt |
| SubjectTeacherAssignment | 10 active; **4** có Class, Subject, Teacher role hợp lệ; **6** trỏ Subject không còn hiện hữu; 0 active multi-teacher pair được ghi nhận |
| ClassStudentEnrollment | 75 row, 73 active; không có active enrollment thiếu Class hoặc Student role |
| ClassTopic / Lesson / LessonResource | 7 / 2 / 3; 5 Topic chưa deleted; **cả 7 Topic không có Term**, 3 Topic thiếu Subject; 4 Topic thuộc cặp không có bằng chứng Term, 3 thuộc cặp có một Term ứng viên nhưng vẫn chưa được xác nhận |
| Assignment / Recipient / Submission | 0 / 0 / 0; không có dữ liệu thực để chứng minh backfill Assignment |
| Exam / Attempt | 25 Exam (18 Assigned, 7 Study Coach), 29 attempt; 15 Assigned Exam có `termId`, 3 thiếu; **2 Assigned Exam thiếu Subject** và nằm trong nhóm thiếu Term; cả 3 thiếu Term có một Term ứng viên theo lịch, **chỉ 1** thuộc cặp Class–Subject hợp lệ |
| Gradebook / GradeItem / StudentGrade | 1 / 15 / 6; scope và source mismatch được kiểm tra đều 0; 0 legacy StudentGradeRecord |
| Progress / Attendance | 0 StudentResourceProgress, 0 StudentLessonCompletion; 0 AttendanceSession/Recipient/Record |

Số 6 phân công và 3 Topic thiếu Subject là **dangling references**, không được tự đổi sang Subject cùng tên. Ba cặp có bằng chứng Term trực tiếp có thể làm đầu vào review, không đủ để khẳng định toàn bộ Topic/teacher/enrollment của cặp thuộc Term đó. Hai Term đang UPCOMING, nên không thể tạo Course OPEN từ trạng thái DB hiện tại theo policy OPEN chỉ khi Term ACTIVE. Audit không xuất ID hồ sơ hoặc dữ liệu từng học sinh; người vận hành cần danh sách ngoại lệ có kiểm soát trước khi sửa dữ liệu.

## 4. CourseOffering Proposed Model

Đề xuất `CourseOffering`: `id`, `code`/`sectionKey`, `subjectId`, `academicYearId`, `termId`, `primaryClassId`, `enrollmentMode`, `status`, `displayNameOverride?`, `createdBy`, `createdAt/updatedAt`, `openedAt/closedAt/archivedAt`, revision/audit. `Subject` vẫn là Catalog; CourseOffering là lần dạy Subject ở một Term và nhóm cụ thể. Nhãn UI: Admin **“Môn học (danh mục)”** cho Subject, **“Lớp môn học”** hoặc **“Môn học tại lớp”** cho CourseOffering; Teacher/Student **“Môn học của tôi”**. Tên mặc định derive từ Subject + Class + Term; override tùy chọn, không bắt Admin nhập lại tên Subject.

`courseOfferingId` là identity chính; `classId/subjectId/termId` có thể giữ làm immutable snapshot/report/compatibility trong transition nhưng phải khớp Course. `sectionKey='MAIN'` cho lần tổ chức mặc định; unique đề xuất `(termId, primaryClassId, subjectId, sectionKey)` để cho phép nhiều section cùng lớp–môn–Term khi key khác. Không tạo Offering từ mọi Subject trong Catalog. Một Course có đúng một Term, Term thuộc AcademicYear và Class cùng năm. Không suy Term theo activeTerm lúc đọc.

Admin/Academic Admin có quyền mới được tạo CourseOffering theo luồng Year → Term → Class → Subject → Course → phân công Teacher → lập roster → OPEN. Teacher không tự tạo Course hoặc đổi Year/Term/Subject/Class/roster chỉ nhờ quyền soạn nội dung. UI Admin cần tách danh mục Subject khỏi quản lý CourseOffering; Teacher/My Courses và Student/My Courses đều hiển thị Offering, không hiển thị Subject Catalog như Course. Mọi API theo `courseOfferingId` cần kiểm tra quyền trên chính Course, không chỉ dựa vào role hoặc `classId`.

**Quyết định cần duyệt:** phase đầu nên yêu cầu `primaryClassId` kể cả MANUAL (manual roster là subset của một lớp), vì Gradebook/Attendance hiện neo vào Class. Nếu MANUAL phải gồm học sinh nhiều Class hoặc không có Class, đó là thay đổi lớn hơn đối với Gradebook, Attendance và quyền xem; phải thiết kế và test riêng trước khi cho Course OPEN.

## 5. Teacher Assignment Model

`CourseTeacherAssignment` gắn Course–Teacher với `role=PRIMARY_TEACHER|CO_TEACHER`, `assignedAt/effectiveFrom`, `endedAt/effectiveTo`, `assignedBy`, trạng thái và audit actor. Không update đè người cũ; kết thúc interval A rồi tạo interval B. Unique active teacher/course; partial unique active PRIMARY/course và transaction bảo vệ hai Primary. Course OPEN cần một PRIMARY active, có thể có nhiều CO_TEACHER. Object-level permission: Teacher hiện được gán active + permission thao tác; creator fields của Topic/Lesson/Assignment/Exam bất biến. Giáo viên cũ hết quyền sửa sau effectiveEnd; quyền đọc lịch sử của former teacher cần policy riêng, không tự mặc định.

DB hiện có 10 SubjectTeacherAssignment active, **chỉ 4** có đủ đối tượng liên kết. Không có nhiều active teacher trên cùng cặp trong bảng hiện tại do unique schema, **không phải bằng chứng không từng có co-teaching/thay giáo viên**; việc ghi đè trước đây không thể phục hồi history từ chính row này. Sáu row thiếu Subject phải quarantine.

## 6. Enrollment Model

`CourseEnrollment` là bằng chứng tham gia: `courseOfferingId`, `studentId`, `status=ACTIVE|WITHDRAWN`, `enrolledAt`, `withdrawnAt`, `enrollmentSource=CLASS_ROSTER|MANUAL`, `sourceClassEnrollmentId?`, `assignedBy?`. Thiết kế nhiều interval nếu withdraw rồi re-enroll; unique **active** Course–Student, không unique vĩnh viễn làm mất lịch sử. Recipient snapshot của Assignment/Exam/Attendance tiếp tục giữ nguyên ID nguồn để chứng minh audience tại thời điểm giao.

CLASS_ROSTER: khi OPEN, snapshot roster hợp lệ vào CourseEnrollment trong transaction/idempotent batch. Sau đó Class enrollment mới vào một Course OPEN chỉ được thêm từ thời điểm tham gia, qua sự kiện nghiệp vụ/transaction có đối soát; không suy roster tại mỗi lần đọc. Chuyển lớp: end active enrollment, không xóa attempt/grade/progress/attendance, current access dừng; own history đọc theo policy. MANUAL: Admin chọn người học; trong phase class-bound phải kiểm tra người học thuộc primaryClassId, nếu không cần duyệt mở rộng multi-class. 73 active ClassEnrollment **không đồng nghĩa** 73 CourseEnrollment, và không thể suy `enrolledAt` lịch sử chính xác từ trạng thái hiện tại.

## 7. Lifecycle

`DRAFT → OPEN → CLOSED → ARCHIVED`; nếu reopen CLOSED được phép thì phải là transition có audit và guard Term, không mặc định. DRAFT chỉ Admin/Teacher assigned chuẩn bị, Student không thấy. OPEN: cần Class/Subject/Year/Term hợp lệ, Term ACTIVE theo khuyến nghị, một PRIMARY active, roster theo mode đã xác nhận; không bắt có Topic. Student thấy khi OPEN + CourseEnrollment ACTIVE. CLOSED: không tạo activity/submission/attempt/attendance mới; historical read và grading công việc cũ chỉ khi Term chưa LOCKED/COMPLETED và chính sách grading cho phép. ARCHIVED: ẩn khỏi active list, lịch sử còn nguyên. Không hard delete Course đã OPEN hoặc có bất kỳ content/activity/grade/progress/attendance; mọi transition ghi actor/time/reason theo policy. Term LOCKED/COMPLETED luôn ưu tiên chặn thao tác có liên quan, không có Course override ngầm.

## 8. Content Impact

`ClassTopic.courseOfferingId` là owner mới; `Lesson` và `LessonResource` đi qua Topic, có thể giữ `classId/subjectId` snapshot trong thời gian chuyển tiếp nhưng không làm nguồn quyền chính. Topic mới chỉ thuộc một Course, Course B không thấy Topic A dù cùng Subject/Class. Teacher A/B đồng giảng cùng sửa một cây nội dung theo role/permission, audit actor riêng. Copy Content A→B tạo Topic/Lesson/Resource-placement ID mới, mặc định DRAFT, giữ sort order và có thể tham chiếu LearningMaterial chung; không copy Assignment, Exam, recipient, Submission, Attempt, Grade, Progress, Attendance. Nguồn/đích và file phải qua access check, thao tác copy atomic/idempotent hoặc có rollback.

**Tất cả 7 Topic cũ đều không có Term gốc.** Ba Topic có một Term ứng viên từ source khác vẫn không được auto-map; bốn Topic không có bằng chứng Term trực tiếp; ba Topic thiếu Subject. Archived/deleted Topic cũng phải được xét preserve history. Không được gán tất cả cho active Term hay nhân đôi live Topic sang hai Course rồi làm thay đổi semantics lịch sử.

## 9. Assignment Impact

Assignment hiện có `lessonId` và `termId`; source context qua Topic. Sau chuyển đổi, Course của Lesson/Topic là canonical; optional `Assignment.courseOfferingId` để index/query, phải validate cùng Course Term, Class, Subject. Tạo/publish/submission/grade/return/history và AssignmentRecipient snapshot phải kiểm tra Course lifecycle + TeacherAssignment/CourseEnrollment và Term lock; withdrawn Student còn own history. Nếu Course CLOSED, cấm tạo và nộp mới theo policy; grading bài đã nộp vẫn chịu Term lock. DB hiện có **0 Assignment/Recipient/Submission**, nên không có row thực để backfill hoặc chứng minh parity nhánh này; test fixture sau phê duyệt là bắt buộc.

## 10. Exam Impact

Assigned Exam cần `courseOfferingId` canonical, Study Coach nằm ngoài. `Exam.classId/subjectId/termId/lessonId` được kiểm tra khớp Course; schedule không phải căn cứ duy nhất để gán Term. Publish, start, submit, finalize và ExamRecipient/ExamAttempt dùng Course lifecycle, role, enrollment và giữ recipient/attempt lịch sử. DB có 18 Assigned Exam: 15 explicit Term, 3 thiếu Term; 2 trong ba thiếu Term còn thiếu Subject. Cả ba có một lịch Term ứng viên theo `settings.startsAt` nhưng chỉ là **suy luận lịch**. Hai Exam dangling Subject phải quarantine; không đổi Subject theo tên/schedule. Có 29 attempt tổng trên 25 Exam; không sửa hoặc mất attempt khi migrate. Exam có `lessonId` hiện không có mismatch lớp/môn được phát hiện; nguồn legacy không có ExamRecipient snapshot (0 trong DB), nên historical audience chưa chắc tái tạo được.

## 11. Gradebook Impact

Gradebook nên thuộc đúng một CourseOffering/Term; unique theo `courseOfferingId` cho sổ chính thức, không còn unique `(classId,subjectId,termId)` làm khóa nghiệp vụ sau khi cho nhiều section. GradeItem, GradeSlotMapping, StudentGrade, audit và report/projection phải đi theo Course, validate source Assignment/Exam cùng Course trước khi ghép item; không cộng điểm Course A vào B dù cùng lớp–môn. Giữ các trường cũ như snapshot để so sánh/parity trong transition. DB có 1 Gradebook, 15 GradeItem EXAM và 6 StudentGrade; các phép kiểm tra scope hiện có bằng 0 lỗi. Phép kiểm source hiện tại chỉ phát hiện sai khác khi Exam đã có `termId`, nên **0 mismatch không chứng minh** source Exam thiếu Term đã đúng học kỳ hoặc thuộc Offering nào. Cần chốt Offering, kiểm tra source/recipient rồi mới chuyển. 0 StudentGradeRecord legacy.

## 12. Progress Impact

Progress service hiện xác thực `ClassStudentEnrollment` + `SubjectTeacherAssignment`, load required Topic bằng `(classId,subjectId)` và lấy roster cả lớp. Chuyển sang CourseEnrollment + CourseTeacherAssignment và `ClassTopic.courseOfferingId`; overall progress chỉ tính required content/activity của Offering đó. StudentResourceProgress và StudentLessonCompletion giữ nguyên ID resource/lesson và completion history; không reset điểm hoàn thành khi map Topic. Trước cutover, chạy projected parity theo từng Course, bao gồm withdrawn history và nhiều section. DB này có **0** progress row nên không chứng minh được historical parity bằng dữ liệu thật.

## 13. Attendance Impact

AttendanceSession mới phải có `courseOfferingId`, giữ class/subject/term/date snapshot và recipient snapshot để history/report. Unique mới theo `(courseOfferingId,sessionDate,slotKey)`; quyền current Teacher, Course OPEN, Term writable, CourseEnrollment snapshot; close/withdraw không xóa buổi cũ. AttendanceRecord legacy session-less cần quarantine riêng nếu môi trường khác có. DB phát triển đang có **0 Session/Recipient/Record**, nên không có data backfill để xác minh; core Attendance trước đó đã có audit/reopen/Term lock và không được phá. Không đưa Attendance vào Calendar.

## 14. Migration Classification

Các nhóm dưới đây **chồng lấn, không cộng dồn**. “Có context hợp lệ” chỉ là ứng viên, không phải cho phép ghi:

| Nhóm | Kiểm kê | Xử lý đề xuất |
| --- | ---: | --- |
| A — pair–Term có bằng chứng trực tiếp và context hợp lệ | 3 scope trên 3 cặp | Ứng viên Offering; vẫn cần quyết định section, teacher/enrollment, lifecycle và gắn Topic |
| B — cặp chưa có Term trực tiếp | 7/10 cặp (gồm 6 cặp thiếu Subject) | Không dùng activeTerm; review từng nguồn, quyết định tạo DRAFT hay quarantine |
| B — Topic không có Term chính danh | 7/7 (4 không có Term evidence tại cặp, 3 có một Term candidate) | Xác nhận thủ công từng Topic; không auto-map candidate |
| B — Assigned Exam thiếu Term | 3/18; 1 có context hợp lệ, 2 đồng thời thiếu Subject | Schedule cho một Term candidate nhưng không được tự ghi |
| C — dangling Subject | 6 TeacherAssignment, 3 Topic, 2 Assigned Exam; có thể cùng cặp | Quarantine; truy tìm Subject gốc bằng nguồn có thẩm quyền, không đoán theo tên |
| D — audience/teacher history không tái tạo chắc chắn | 73 active ClassEnrollment, 10 TeacherAssignment hiện tại, 0 ExamRecipient | Admin quyết định enrollment mode/cutover time; không backdate enrollment/teacher history |

Từ DB này không có context bị nhiều Teacher active hoặc nhiều Term trực tiếp, nhưng unique cũ ngăn biểu diễn multi-teacher và dữ liệu lịch sử từng bị ghi đè không thể suy lại. Không tạo “một Course mỗi Subject”. Không chạy migration khi 6 cặp dangling và Topic/Exam thiếu Term chưa có quyết định xử lý. **Zero-loss ở mức giữ nguyên source IDs/records là khả thi về thiết kế nếu dùng additive migration + backup + quarantine; zero-loss ngữ nghĩa/đúng Term và audience chưa thể cam kết ở snapshot này.**

## 15. Compatibility Strategy

Triển khai theo mô hình expand–verify–cutover–contract sau phê duyệt: thêm CourseOffering/assignment/enrollment và `courseOfferingId` nullable, giữ `classId/subjectId/termId` trên DTO và records cũ. Đọc legacy chỉ với context resolve duy nhất và được duyệt; khi hai Offering cùng pair/Term, endpoint/link cũ không được chọn tùy tiện — trả lỗi ambiguity hoặc yêu cầu Course ID. New writes bắt buộc Course ID và server validate snapshot fields; không duy trì hai course source-of-truth song song dài hạn. Phải cập nhật Web Admin Course Management, Teacher My Courses/Content/Assignment/Exam/Gradebook/Progress/Attendance, Student Course List/Detail, Mobile learning/course navigation, permission catalog, Calendar source joins và các report/projection phụ thuộc scope. Không đổi Study Coach thành official Course.

Trước bất kỳ migration: EJSON backup có hash, dry-run plan theo ID, review manifest ngoại lệ, transaction/batches idempotent, kiểm tra orphan/duplicate/source counts và report parity, rollback thử nghiệm; tuyệt đối không `db push`/drop index cũ trước khi dependency đã chuyển. DB khác cần audit độc lập, không dùng số liệu dev làm cam kết production.

## 16. Risks

- 6 dangling Subject pairs đang được tham chiếu bởi phân công/content/exam; gán sai Subject sẽ làm sai quyền và lịch sử. Đây là blocker số một.
- 7 Topic và 3 Exam thiếu Term chính danh; candidate từ lịch/đồng scope không phải provenance. Sai Term sẽ trộn nội dung và điểm HK1/HK2.
- Mô hình cũ chỉ lưu current teacher row; không thể dựng lại teacher replacement history cũ từ row bị ghi đè. CourseEnrollment quá khứ cũng không thể backdate chắc chắn từ current ClassEnrollment.
- MANUAL multi-class xung đột giả định một Class của Gradebook/Attendance; cần chốt phạm vi phase đầu trước schema.
- Cutover từng module không đồng thời dễ tạo leak quyền hoặc double counting; cần freeze/coordinated deploy và invariant test toàn chuỗi, đặc biệt multi-section cùng pair/Term.
- Không có Assignment/Attendance/Progress thật trong DB này, nên integration chỉ kiểm thử fixture; số liệu đọc không phải một snapshot giao dịch.

## 17. Implementation Plan

**Dừng tại audit.** Chỉ khi người dùng duyệt thiết kế và manifest ngoại lệ mới triển khai theo các gate:

1. Duyệt ranh giới MANUAL (subset một Class hay multi-class), policy OPEN/Term, Student history sau withdrawal, former-teacher history, số section và cách đặt code. Xác minh 6 Subject dangling và duyệt Term từng Topic/Exam; không sửa DB trong gate này.
2. Backup + read-only audit lại sát cutover; lập migration manifest per source ID và regression baseline. Quarantine mọi record chưa xác nhận.
3. Expand schema/index/API skeleton: CourseOffering + CourseTeacherAssignment history + CourseEnrollment history; object-level guards và lifecycle. Chưa switch client hay xóa khóa cũ.
4. Migrate Offering đã duyệt → teacher intervals → enrollment từ cutover (không backdate) → Topic/Assignment/Exam → Gradebook/GradeItem/StudentGrade → Progress mapping → AttendanceSession, kiểm tra scope và parity sau từng bước. Những nguồn rỗng vẫn test fixture rollback.
5. Chuyển new writes sang Course ID và Web/Mobile Teacher/Student/Admin; compatibility read được kiểm soát; test co-teaching, late enroll/withdraw, Term lock, multi-section isolation, copy content không mang kết quả học tập.
6. Sau một giai đoạn đo parity và không còn ambiguity, mới contract API/index/field cũ theo task riêng. Rollback chỉ theo backup/manifest, không xóa source history.

### Trả lời 10 câu hỏi bắt buộc

1. **Bao nhiêu Class + Subject context?** 10 cặp từng được tham chiếu; chỉ 4 cặp có cả Class và Subject hiện hữu, 6 cặp thiếu Subject.
2. **Bao nhiêu context xác định Term?** 3 cặp có đúng một Term **bằng chứng trực tiếp hợp lệ**; 7 cặp không có Term trực tiếp. Đây chưa phải Term được xác nhận cho mọi Topic/Teacher row cùng cặp.
3. **Bao nhiêu TeacherAssignment sẽ chuyển?** 10 row active hiện tại; 4 row có context/Teacher hợp lệ làm ứng viên, 6 row thiếu Subject phải quarantine. Không row nào được chuyển tự động trong audit.
4. **Có conflict nhiều Teacher?** 0 active pair có hơn một row trong snapshot; unique `(classId,subjectId)` của schema cũ không cho biểu diễn co-teaching và không chứng minh history không conflict.
5. **Topic nào không xác định Term?** **Cả 7 Topic** vì model không có `termId`; 4 ở cặp không có bằng chứng Term, 3 có một Term candidate vẫn phải xác nhận; 3 trong 7 còn thiếu Subject.
6. **Assignment/Exam/Gradebook nào khác context?** Assignment 0. Exam: 2 Assigned thiếu Subject, 3 thiếu Term (2 chồng với nhóm thiếu Subject), 0 lesson-context mismatch; 1 Gradebook và 15 GradeItem có 0 scope mismatch, 0 source mismatch trên các field nguồn đã lưu. Vì Exam thiếu Term không thể so sánh Term nguồn, đây không phải bằng chứng GradeItem đã đúng Course. Không in ID nguồn hoặc điểm cá nhân vào báo cáo; cần exception manifest có kiểm soát.
7. **Có CourseOffering cần manual review?** Chưa tồn tại CourseOffering. Ít nhất 7 cặp không có Term trực tiếp, toàn bộ 7 Topic và 3 Exam thiếu Term cần review; ngay cả 3 scope ứng viên còn cần quyết định teacher/enrollment/lifecycle. Sáu cặp dangling bắt buộc quarantine.
8. **Migration có thể zero-loss?** Chưa thể bảo đảm zero-loss ngữ nghĩa; source data có thể preserve bằng additive migration/backup, nhưng historical Term, audience và teacher intervals thiếu bằng chứng.
9. **API/UI nào bị ảnh hưởng?** Admin Academic/Subject/Class/Assignment management; Teacher My Courses/Content/Assignment/Exam/Gradebook/Progress/Attendance; Student Course List/Detail, Calendar source access; Mobile Course; permissions, reports/projections và legacy links. Chi tiết tại mục 8–15.
10. **Có cần CourseOffering ngay hay ít thay đổi hơn?** Với yêu cầu co-teaching, enrollment riêng, lifecycle, Term và nhiều section, **cần CourseOffering thực sự**; đổi tên UI hoặc thêm cờ vào SubjectTeacherAssignment không đáp ứng. Giải pháp ít thay đổi chỉ hợp lý nếu bỏ các yêu cầu mới, điều này trái brief hiện tại.
