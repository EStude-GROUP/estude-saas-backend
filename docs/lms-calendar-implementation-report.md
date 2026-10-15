# LMS Estude — Calendar học tập implementation report

**Follow-up 03/10/2026:** Code bổ sung lịch cá nhân, giao bổ sung cho học sinh vào muộn, thi bù có điều kiện và điểm Exam cao nhất đã chấm xong. Xem [bàn giao ngoại lệ học tập](lms-calendar-learning-exceptions-implementation.md). Chưa có HTTP/browser acceptance cho tính năng mới; không ghi DB/S3 hoặc cutover Course.

Ngày 01/10/2026. Phạm vi: Calendar chỉ đọc cho Student, tổng hợp Assignment deadline và Exam/Quiz window. Audit trước triển khai: [lms-calendar-audit.md](lms-calendar-audit.md). Không làm Attendance, thời khóa biểu, Notification, Report, Analytics hoặc AI.

## 1. Existing Calendar State

Trước triển khai, Web Student Dashboard có lưới tuần chỉ đọc `/exams`, tự tạo marker START/END ở client; Mobile Home có dải ngày nhưng mục “lịch học” là placeholder thời khóa biểu. Không có Calendar API theo khoảng ngày, không có Assignment deadline trong lịch và không có `CalendarEvent` model. Audit DB phát triển chỉ đọc thấy 0 Assignment/Recipient; 25 Exam gồm 18 Assigned published và 7 Study Coach. Trong 18 Assigned, 15 có audience `LEGACY_UNKNOWN`, 3 chưa ghi provenance, 0 ExamRecipient; tất cả 18 có mốc ISO UTC hợp lệ. Dữ liệu thật vì vậy chưa kiểm chứng được nhánh Assignment và Exam snapshot.

## 2. Architecture Decision

Nguồn duy nhất vẫn là `Assignment` và `Exam`. `CalendarService` đọc hai nguồn theo khoảng ngày, tổng hợp response tại request time; không tạo bảng, bản sao deadline, job đồng bộ, migration Calendar, quyền sửa hoặc event chung. Đổi deadline/schedule ở source phản ánh ngay ở lần refresh kế tiếp. Calendar không tạo Progress, Gradebook hay Lesson completion.

## 3. Assignment Calendar Source

Một Assignment tạo tối đa một `ASSIGNMENT_DEADLINE` tại `dueAt`; `availableFrom` là thông tin phụ và giúp hiển thị `UPCOMING`. Query server giới hạn `dueAt` trong range, PUBLISHED, đã có `publishedAt`, chưa deleted và có AssignmentRecipient của Student. Sau batch lookup, Calendar còn kiểm tra Lesson/Topic visible, lớp/môn/Term hợp lệ, current enrollment và active teaching assignment như đường source hiện tại. Archived không hiện. `cutoffAt` và `allowLateSubmission` chỉ dùng để suy trạng thái, không tạo event thứ hai.

Để item sắp mở click đúng nguồn, `AssignmentService.studentDetail` nay trả safe preview cho Assignment PUBLISHED nhưng trước `availableFrom`, sau khi qua recipient/content authorization. Preview không trả instructions/description/published snapshot, `canSubmit=false`; API nộp bài vẫn khóa trước giờ mở. Đây không phải nới quyền cho Draft, Archived hoặc Student ngoài audience.

## 4. Exam Calendar Source

Một Assigned Exam tạo một `EXAM` với `startsAt`/`endsAt` đọc trực tiếp từ `Exam.settings`. Query Mongo dùng overlap `startsAt < toExclusive` và `endsAt > from`, nên bài dài nhiều ngày hiện ở từng ngày phù hợp trên UI nhưng response không duplicate event. `durationMinutes` chỉ để nhận diện thời hạn attempt; không thay thế cửa sổ Exam. Study Coach, Draft, unpublished, archived, deleted hoặc Exam có context class/subject không tồn tại đều không hiện. Calendar không chép Exam schedule sang collection khác.

## 5. Calendar DTO/API

`GET /student/calendar?from=YYYY-MM-DD&to=YYYY-MM-DD` nhận hai ngày inclusive theo timezone Calendar, tối đa 62 ngày. Response gồm `from`, `to`, `timeZone`, `serverNow`, `events` với `type`, `sourceId`, `title`, `startAt`, `endAt`, `dueAt`, `availableFrom`, môn, lớp, `status`, `sourceUrl`. Không trả entity đầy đủ, điểm, câu hỏi, submission hay thông tin học sinh khác. Sort theo thời điểm tăng dần, rồi type/title/id để ổn định; nhiều item cùng ngày không ghi đè nhau. Không có endpoint Calendar write hoặc tham số `studentId`.

## 6. Visibility / Audience

Assignment chỉ hiện cho recipient snapshot và còn qua content/current-context rule của source; khi chuyển lớp, current Calendar ẩn bài không còn quyền, còn history/submission vẫn ở source. Exam mới có `audienceProvenance=SNAPSHOT` phải có ExamRecipient; Exam legacy/UNSET dùng current active enrollment như `AssessmentService.listExams/getExam` vì dữ liệu cũ chưa có snapshot. Student chuyển lớp vẫn giữ attempt/history tại source; snapshot Exam đã giao vẫn có thể hiện theo source. Calendar không tự tạo recipient từ dữ liệu cũ. Click item vẫn đi qua kiểm tra quyền ở source endpoint.

## 7. Calendar States

Assignment derive `UPCOMING`, `OPEN`, `OVERDUE`, `CLOSED`, `SUBMITTED`, `EXCUSED` từ cửa sổ `submissionWindow`, latest own Submission và recipient. `SUBMITTED` không phụ thuộc công bố điểm. Exam derive `UPCOMING`, `OPEN`, `IN_PROGRESS`, `SUBMITTED`, `FINALIZED`, `ENDED` từ cửa sổ Exam và own ExamAttempt; attempt hết thời gian được hiển thị `SUBMITTED` giống logic Student Exam hiện hành trước khi auto-submit reconciliation cập nhật DB. `FINALIZED` không đòi Grade Published. Không persist state Calendar, không thêm `DUE_SOON` hay notification rule.

## 8. Timezone

Backend dùng `CALENDAR_TIME_ZONE`, mặc định `Asia/Ho_Chi_Minh`. `from/to` được xác thực ngày thật, đổi thành `[00:00 ngày đầu, 00:00 ngày sau ngày cuối)` theo zone rồi so sánh UTC. API trả ISO UTC và zone; Web/Mobile dùng zone trả về để gắn item vào ngày và format giờ, kể cả Exam xuyên nhiều ngày; end time là exclusive. Unit và Mongo integration đã kiểm tra mốc 23:59/00:00 Việt Nam. Ngày/tháng khởi tạo ở client dùng `NEXT_PUBLIC_CALENDAR_TIME_ZONE` / `EXPO_PUBLIC_CALENDAR_TIME_ZONE` với cùng default; nếu server đổi zone, cấu hình client cần đổi cùng lúc. Chưa có UI E2E trên thiết bị đặt timezone khác.

## 9. Web

Student có route `/student/calendar`, menu Calendar, month grid đánh dấu số item/ngày và agenda ngày chọn; item hiển thị môn/lớp/thời gian/trạng thái và click đến `/student/assignments/{id}` hoặc `/student/exams/{id}`. Student Dashboard trước đây dùng lịch Exam tự tổng hợp nay dùng cùng Calendar API cho bảy ngày tới, gồm cả Assignment deadline và Exam. Assignment detail có banner safe preview trước giờ mở. Teacher/Parent Calendar không được xây.

## 10. Mobile

Student có Calendar tab/agenda tháng với chọn ngày, cùng API và timezone. Click Exam mở đúng Exam theo ID trong màn Exam hiện hữu; click Assignment mở detail trực tiếp, dạng read-only. Mobile chưa có flow nộp bài Assignment; khi bài đang nhận nộp, màn detail hướng dẫn dùng Web. Home placeholder thời khóa biểu cũ đã thay bằng lối vào Calendar, không biến thành timetable.

## 11. Performance

Assignment lọc theo `dueAt` tại DB; Exam lọc overlap trên hai field `settings` tại DB rồi lấy ID. Metadata, enrollment, teaching assignment, recipients, submissions và attempts được batch query, không N+1 theo Lesson/Subject. Đã audit trước rồi tạo đúng ba index trên DB phát triển `estude`: `lms_assignments(due_at,status)`, `exams(published,settings.startsAt)`, `exams(published,settings.endsAt)`; plan chỉ đọc sau apply đều `EXISTS`. Schema Prisma khai báo index Assignment. Max range 62 ngày; chưa benchmark tải lớn hoặc phân trang trong một range dày đặc.

## 12. Security

Route dùng auth/permission `learning.read` và service kiểm tra role STUDENT; identity lấy từ token, không nhận ID người khác. Backend lọc Draft/Archived/deleted, audience và source context, không giao frontend tự lọc bảo mật. Safe preview trước `availableFrom` chỉ cung cấp metadata sau authorization và không cho submit. Mongo integration đã thử outsider, role khác, Assignment không recipient, Exam không recipient, Draft/Archived và chuyển lớp. Không có Calendar write API.

## 13. Test Results

- Backend `npm run build`: pass. Unit suite: **62 suites, 670 tests pass**; Calendar unit kiểm tra state/range/timezone. Mongo integration opt-in `npm run test:calendar:integration`: pass với fixture trong transaction rollback, gồm hai deadline cùng ngày, biên 00:00, Exam nhiều ngày, audience/lifecycle, update deadline/schedule, submit/finalize, archive, chuyển lớp và role.
- Web `npm run build`: pass (72 pages); ESLint các file Calendar/Dashboard/Assignment liên quan: pass. Mobile `npx tsc --noEmit`: pass.
- Audit DB chỉ đọc sau test: vẫn 0 Assignment/Recipient, 25 Exam (18 Assigned, 7 Study Coach), 0 ExamRecipient; fixture không tồn dư. Ba index Calendar ở trạng thái `EXISTS`. Không có document source nào bị Calendar migration/backfill.
- Chưa chạy browser/device E2E hoặc kiểm thử giao diện Web/Mobile đặt cạnh nhau; kết luận UI hiện dựa vào build/typecheck và kiểm tra logic timezone/API, không phải xác nhận thao tác trên thiết bị thật.

## 14. Remaining Issues

1. Cần smoke test thủ công Web/Mobile bằng tài khoản Student thực và thiết bị ở timezone khác; hiện DB phát triển không có Assignment thật nên nhánh đó mới được xác minh bằng fixture rollback.
2. Mobile Assignment detail mới chỉ đọc, chưa nộp bài native; thao tác nộp dùng Web. Parent/Teacher Calendar ngoài phạm vi.
3. Nếu trường đổi `CALENDAR_TIME_ZONE`, đồng bộ hai public client env; nếu không, ngày mặc định lúc mở màn có thể khác zone server dù event đã tải được format theo response.
4. Exam legacy chưa có recipient snapshot; fallback current enrollment giữ đúng hành vi source nhưng không tái tạo chắc chắn audience lịch sử. Cần xử lý ở nghiệp vụ Exam nếu muốn đổi rule, không vá riêng Calendar.
5. Chưa benchmark range nhiều item hoặc kiểm chứng HTTP E2E toàn stack; 62 ngày là giới hạn request, chưa có pagination cho tháng cực dày đặc.

## 15. Final Conclusion

| Câu hỏi | Kết luận |
| --- | --- |
| 1. Calendar có tạo nguồn dữ liệu riêng không? | Không; chỉ tổng hợp source, không có `CalendarEvent`. |
| 2. Assignment deadline lấy trực tiếp từ đâu? | `Assignment.dueAt`; `availableFrom/cutoffAt` phục vụ trạng thái và UX. |
| 3. Exam schedule lấy trực tiếp từ đâu? | `Exam.settings.startsAt/endsAt`, không suy từ `durationMinutes`. |
| 4. Student chỉ thấy đúng audience chưa? | Có theo AssignmentRecipient và ExamRecipient snapshot; Exam legacy theo current enrollment đúng source. Đã test fixture. |
| 5. Draft/Archived có bị leak không? | Không trong Calendar API; backend lọc và integration test xác nhận. |
| 6. Update source có tự phản ánh Calendar không? | Có ở lần query/refresh kế tiếp, không cần sync; đã test đổi dueAt và Exam schedule. |
| 7. Timezone Web/Mobile có nhất quán không? | Cùng API zone/ISO và thuật toán gắn ngày; boundary test pass. Chưa xác nhận bằng device/browser E2E. |
| 8. Assignment đã Submit hiển thị đúng trạng thái không? | Có, `SUBMITTED` từ own Submission; đã test. |
| 9. Exam Finalized hiển thị đúng trạng thái không? | Có, `FINALIZED` từ own ExamAttempt; đã test. |
| 10. Có tạo Attendance/Timetable event không? | Không. |
| 11. Có phần Calendar cơ bản nào còn thiếu không? | Core Student read-only Web/Mobile hoàn thành; còn Mobile nộp bài native và UI E2E như giới hạn nêu trên. |
| 12. Phạm vi công việc hiện tại có thể kết thúc chưa? | Có, đối với Calendar học tập đã yêu cầu; dừng tại đây, không triển khai Notification/Report/Analytics/AI. |
