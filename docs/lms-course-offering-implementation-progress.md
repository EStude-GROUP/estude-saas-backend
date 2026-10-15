# CourseOffering — tiến độ triển khai an toàn

## Quyết định hiện hành — tạm ngừng từ 04/10/2026

Theo yêu cầu của người dùng, **tạm ngừng triển khai CourseOffering**, không gỡ bỏ module hoặc dữ liệu. Quyết định này thay thế ưu tiên tiếp tục CourseOffering trong kế hoạch trước đây; các phần bên dưới được giữ làm lịch sử triển khai và kế hoạch bảo lưu.

- LMS tiếp tục hoàn thiện trên mô hình **Lớp + Môn + Học kỳ** hiện hữu. Việc chưa cutover CourseOffering không phải điều kiện bắt buộc để hoàn thiện/nghiệm thu các luồng này; vẫn phải khép quyền truy cập, context học kỳ, deadline, điểm và lịch sử đúng nghiệp vụ.
- Không tiếp tục nối phân hệ sang Course ID, chuẩn bị index, migration/backfill hoặc mở Course mới. Không tự bật `COURSE_OFFERING_DB_PREPARED` hay `COURSE_OFFERING_CUTOVER_READY`; lượt ghi nhận quyết định không thay đổi `.env`, trạng thái cờ runtime hoặc DB/S3.
- Giữ nguyên code/schema, các trường `courseOfferingId` nullable, safety gates và boundary fail-closed cho context Course-owned. Không xóa field/index hoặc bỏ kiểm tra an toàn để làm cho đường legacy hoạt động.
- Các ưu tiên LMS còn lại là báo cáo điểm chính thức/chấm lại/thi bù, roster và ngoại lệ Attendance, Calendar/deadline, cùng nghiệm thu HTTP/Mongo được duyệt riêng. Quyết định tạm ngừng không tự cho phép fixture hay ghi DB.
- Chỉ tiếp tục CourseOffering khi người dùng yêu cầu rõ ràng; khi đó phải đánh giá lại mapping legacy, dữ liệu, migration và các cổng an toàn. Không tự khởi động lại vì các công việc LMS khác đã hoàn tất.

Lượt 04/10 chỉ cập nhật tài liệu quyết định; không sửa code/schema và không chạy lại test chức năng.

**Follow-up Exam 03/10/2026:** Đã triển khai thi bù đề riêng, chấm lại câu hỏi lỗi và nghiệm thu Teacher/Student trên Chrome với API mock; xem [báo cáo](lms-makeup-question-recovery-browser-acceptance.md). Không ghi DB/S3, không đổi Course flags hoặc cutover; kết quả này không thay thế mapping và acceptance CourseOffering.

**Chính sách chung chốt ngày 03/10/2026:** [Rời lớp, ẩn nội dung, lượt đang làm và lịch sử](lms-access-withdrawal-and-history-policy.md). Đây là đặc tả cho triển khai tiếp, chưa thay đổi code hay cho phép cutover; quyền hoàn tất lượt cũ không phải quyền học mới hoặc mở lại toàn bộ Course.

Ngày 02/10/2026. Theo lựa chọn nghiệp vụ, MANUAL ở giai đoạn đầu chỉ nhận học sinh đang thuộc **một `primaryClassId`**. Theo lựa chọn triển khai, **không ghi vào DB phát triển trong lượt này**: không `db push`, không tạo index trên DB, không backfill, không sửa các Subject/Topic/Exam cũ. Đối chiếu nền: [audit CourseOffering](lms-course-offering-audit.md).

## Đã có trong code (chưa kích hoạt dữ liệu)

- Schema cộng thêm `CourseOffering`, `CourseTeacherAssignment`, `CourseEnrollment`, `CourseOfferingAudit`; các context ID trên Topic/Assignment/Exam/Gradebook/GradeItem/AttendanceSession là nullable để preserve dữ liệu cũ. Không xóa unique/index legacy. Một Course có đúng Term/Class/Subject/Year và `sectionKey` để phân biệt nhóm.
- Backend `CourseController/Service`: Admin tạo DRAFT, phân công Primary/Co-teacher, thay Primary bằng transaction giữ interval cũ, kết thúc phân công, ghi danh/rút MANUAL class-bound, snapshot CLASS_ROSTER khi OPEN, các bước OPEN/CLOSED/ARCHIVED có audit. Teacher xem Course theo phân công active, Student chỉ thấy OPEN + enrollment ACTIVE; có danh sách lịch sử course đã rút/đóng. Object-level check áp dụng khi truy cập theo ID.
- Ghi danh CLASS_ROSTER được nối vào nghiệp vụ học sinh vào/rời lớp: tạo interval mới khi vào Course OPEN, kết thúc interval khi rời lớp, không xóa lịch sử. Cập nhật revision trên Class/Course trong transaction để serialize roster/open/enrollment.
- Web Admin `/admin/course-offerings`: tách Subject Catalog khỏi lớp môn học, tạo DRAFT theo Year/Term/Class/Subject, quản lý Primary/Co-teacher và roster MANUAL, hiển thị trạng thái. Quyền `course_offerings.*` có trong catalog và default role groups; Teacher/Student chỉ có quyền đọc cấp role, vẫn cần object-level check.
- **Cổng an toàn khi chưa chuẩn bị DB:** tất cả API ghi Course kiểm tra `COURSE_OFFERING_DB_PREPARED=true`; mặc định từ chối ghi. Luồng ghi ClassEnrollment legacy chỉ đồng bộ sang CourseEnrollment khi cờ này được bật, nên hoạt động lớp hiện tại không phụ thuộc collection Course mới. API `GET /course-offerings/readiness` báo trạng thái hai cổng; Web Admin hiển thị chế độ xem trước và khóa mọi nút ghi khi DB chưa chuẩn bị. Không bật cờ bằng cách chỉ đổi `.env`: cần migration/index và kiểm thử riêng.
- Bảo vệ Subject/Class/Term/Year hiện hữu: không deactivate/delete context đang có Course; không hoàn thành Year hay rời trạng thái Term ACTIVE khi còn Course OPEN.

## Chưa hoàn thành — không được gọi đây là LMS Course đã cutover

1. Mọi ghi Course **bị chặn mặc định** khi `COURSE_OFFERING_DB_PREPARED` chưa được xác nhận. Course OPEN còn có cổng thứ hai `COURSE_OFFERING_CUTOVER_READY`; không bật cờ này trước khi các nguồn dưới đây dùng `courseOfferingId` làm context/permission canonical. UI Admin báo rõ lý do. Việc có cờ không thay thế kiểm thử hay migration.
2. Teacher Web `/teacher/courses`, Student Web/Mobile `/student/courses` và dashboard hiện vẫn dùng Class + Subject legacy. Chưa được đổi sang Course mới, vì database chưa có Offering/enrollment được duyệt; đổi ngay sẽ làm biến mất môn cũ. Admin Course mới chưa là nơi quản lý Topic/Lesson.
3. Content ownership và Copy Content; Assignment, Exam, Gradebook/GradeItem, Progress, Attendance, Calendar/report joins vẫn chưa chuyển quyền và truy vấn sang Course ID. Các nullable field trong schema chỉ là chỗ đích, **không phải migration đã hoàn tất**. Old `(classId,subjectId,name)` Topic unique và Gradebook `(classId,subjectId,termId)` unique còn ngăn nhiều section thực sự; phải xử lý sau khi backfill/parity, không drop sớm.
4. Chưa có kiểm thử Mongo rollback-only cho Course mới, chưa có fixture thật cho hai section cùng cặp Class/Subject/Term hoặc phân quyền content/grade giữa hai Course. Không có kiểm thử thao tác trình duyệt/thiết bị thật.
5. Audit DB có 6 cặp thiếu Subject, 7 Topic không có Term và 3 Assigned Exam thiếu Term. Không được tự map; cần manifest ngoại lệ theo source ID có phê duyệt. Teacher history cũ và audience Exam cũ không tái dựng chắc chắn từ current rows.

## Kế hoạch bảo lưu — các cổng trước ghi DB/cutover khi được yêu cầu tiếp tục

1. Admin xác nhận mapping Subject cho 6 cặp thiếu, Term cho từng Topic/Exam và chính sách historical access; giữ quarantine phần chưa xác định. Rerun audit chỉ đọc sát ngày triển khai, EJSON backup + hash + exception manifest.
2. Chuẩn bị **chỉ các index mới** bằng script migration được duyệt; không chạy `prisma db push` trên DB có index legacy trước khi phân tích diff. Test transaction/idempotency trên fixture rollback-only. Chỉ khi kiểm chứng xong mới bật `COURSE_OFFERING_DB_PREPARED=true` để cho phép thao tác DRAFT/teacher/enrollment; cờ này **không** cho phép OPEN.
3. Backfill Offering/teacher/enrollment từ mốc cutover (không backdate history) và liên kết Topic/Exam/Gradebook có đủ bằng chứng. Kiểm tra orphan/duplicate/Term/source parity, giữ nguồn cũ và quarantine. Không tự tạo Course OPEN.
4. Chuyển lần lượt Content → Assignment/Exam → Gradebook → Progress → Attendance và các read guards/UI Teacher/Student sang Course ID; test hai section cùng lớp–môn–Term, Term lock, copy không mang kết quả học tập. Sau parity mới thay unique/index cũ bằng index theo Course ID.
5. Chỉ sau khi toàn chuỗi đạt kiểm thử và DB migration đã được duyệt mới cho phép `COURSE_OFFERING_CUTOVER_READY=true` và OPEN. Không bật cờ trong trạng thái hiện tại.

## Kiểm tra trong lượt này

`prisma validate`, backend build, ESLint file backend Course liên quan, Web typecheck/ESLint/build và 2 kiểm thử điều hướng role: đạt. Unit suite backend **64 suites, 678 tests pass**; gồm unit test Course boundary, cổng khóa ghi DB và đồng bộ roster. Kiểm thử khóa ghi đã xác nhận cả 8 entry point mutation Course đều từ chối trước khi mở transaction hoặc truy vấn context. Sau khi mở rộng assert trong test, 2 Course suites/8 tests cũng pass. `prisma generate` đã chạy ở lượt triển khai nền tảng trước; không chạy lại trong lượt kiểm thử này. Không chạy DB integration hay schema/data migration theo lựa chọn của người dùng. Các build/cache cục bộ không phải thay đổi DB.
