# LMS Estude — Attendance implementation report

**Follow-up 03/10/2026:** Đã sửa cutoff roster sang nửa đêm kế tiếp theo múi giờ trường, thêm khóa giao dịch chung cho lưu/mở/chốt/mở lại và kiểm đủ từng học sinh trước khi chốt. Backend **68 suites / 805 tests**, build và scoped lint PASS; chỉ kiểm thử unit/mock, không chạy Mongo/HTTP/browser hay ghi DB. Chi tiết và giới hạn tại [mốc ngày và concurrency Attendance](lms-attendance-date-and-concurrency-fix.md). Số liệu bên dưới là baseline lịch sử, không phải kết quả chạy lại trong follow-up.

Ngày 01/10/2026. Phạm vi chỉ là Attendance; không tạo Calendar event, timetable, Report tổng thể, Analytics, AI, Gradebook item hay Lesson Progress. Audit trước triển khai: [lms-attendance-audit.md](lms-attendance-audit.md).

## 1. Existing Attendance State

Trước thay đổi, `AttendanceRecord` lưu trực tiếp lớp/môn/học sinh/ngày, unique theo bốn trường đó; chỉ có PRESENT/ABSENT. Teacher Web/Mobile lấy current roster và mặc định các em chưa ghi nhận là PRESENT. Student đọc `/attendance/me`; Parent đọc child endpoint hoặc overview. Không có session, Term, snapshot audience, finalize hay audit. Audit DB phát triển chỉ đọc thấy **0 AttendanceRecord**; 9 lớp, 11 môn, 75 enrollment, 10 phân công giáo viên, 2 Term UPCOMING; parent link gồm 3 ACTIVE và 1 trạng thái null legacy.

## 2. Problems Found

Không thể có hai lần điểm danh cùng môn/ngày. Default PRESENT làm sai ý nghĩa chưa điểm danh; record cũ hiển thị ngay dù chưa chốt. Roster dựa current enrollment có thể đưa học sinh mới vào buổi cũ và bỏ học sinh chuyển đi. Lần sửa trước không lưu old/new/actor/reason. Child endpoint cũ chỉ xét tồn tại link, Parent Overview nhận cả link null, chưa đủ kiểm tra ACTIVE.

## 3. Architecture Decision

Attendance độc lập Lesson/Calendar/Progress/Gradebook. Luồng canonical: `AttendanceSession` → `AttendanceSessionRecipient` snapshot → tối đa một `AttendanceRecord` mỗi học sinh/buổi → `AttendanceAudit`. Backend kiểm tra quyền object-level ngoài permission catalog `attendance.read/update`. Không tự gửi notification mới hoặc tính attendance rate.

## 4. AttendanceSession

Session có class, subject, term, ngày, tùy chọn start/end time, period/label; `slotKey` duy nhất trong `(class, subject, date, slotKey)`. `DEFAULT` cho một buổi đơn giản/ngày; `TIME:`, `PERIOD:` hoặc `LABEL:` cho nhiều buổi. `endTime` phải sau `startTime`. `DRAFT → OPEN → FINALIZED`; một session tạo OPEN theo mặc định. Ngày API là `YYYY-MM-DD` được kiểm tra hợp lệ; ngày lưu dạng UTC-midnight date-only, đối chiếu biên Term theo timezone server `ATTENDANCE_TIME_ZONE` (mặc định `Asia/Ho_Chi_Minh`). UI Web/Mobile mặc định ngày theo giờ Việt Nam; nếu đổi timezone server, cần đồng bộ timezone mặc định ở client.

## 5. Session Audience

Tạo session trong transaction cùng snapshot enrollment đang active, `joinedAt` không sau cuối ngày buổi học và student account ACTIVE. Recipient lưu studentId, enrollmentId, tên/tài khoản snapshot, thời điểm gán. Detail và save chỉ dùng recipient snapshot, không dựng lại từ current enrollment. Học sinh vào sau không xuất hiện; học sinh chuyển đi vẫn còn trong session và lịch sử. Snapshot được tạo lúc tạo session (kể cả DRAFT), không làm mới khi mở/chốt.

## 6. Attendance Status

`NOT_MARKED`, `PRESENT`, `ABSENT`, `LATE`, `EXCUSED`, `LEAVE` được phân biệt. Tạo session chỉ tạo recipient, **không tạo record PRESENT/ABSENT**; detail hiển thị thiếu record là NOT_MARKED. Web có action “Tất cả có mặt” chỉ khi bấm rõ ràng. Save kiểm tra từng student thuộc recipient, chỉ cập nhật thay đổi, retry giữ một record; partial unique Mongo index `(session_id, student_id)` cho record session và ID xác định tăng bảo vệ idempotency. Ghi chú tối đa 500 ký tự.

## 7. Finalize / Correction

Finalize từ chối nếu còn bất cứ recipient NOT_MARKED; không tự đổi sang ABSENT. Session FINALIZED không thể sửa trực tiếp. Teacher/Admin có quyền phải gọi reopen với lý do ít nhất ba ký tự; sửa sau reopen cũng bắt buộc lý do. Audit ghi action, old/new status và note, actor, reason, timestamp; audit session open/finalize/reopen cũng được giữ. Khi reopen, lịch sử Student/Parent tạm ẩn buổi đó cho đến khi finalize lại, tránh hiển thị trạng thái đang chỉnh như kết quả cuối.

## 8. Historical Data

Lịch sử Student/Parent lấy các session FINALIZED theo recipient snapshot, có metadata lớp/môn/Term và filter Term/Subject; record cũ không có session vẫn được đọc dưới nhãn `legacy` khi không lọc Term. Không suy diễn giờ/tiết/Term cho legacy. Parent Overview chỉ lấy record thuộc FINALIZED hoặc session-less legacy. Chưa có dữ liệu cũ trong DB được audit, nên không có session legacy cần tạo hoặc record cần chuyển.

## 9. Teacher Permission

Teacher phải có **current active teaching assignment** cho class+subject để tạo/xem/sửa/reopen session, kể cả truy cập bằng session ID. `createdBy` giữ provenance chứ không giữ độc quyền; Teacher B được phân công thay A quản lý session cũ, A mất quyền sau thay thế. Admin dùng cùng class/subject scope và permission guard, không có override Term lock. Mô hình hiện chưa có tenant/school boundary riêng; cần bổ sung nếu chuyển sang multi-school.

## 10. Student / Parent Access

Student endpoint không nhận studentId; server lấy identity từ auth, chỉ trả chính mình và buổi FINALIZED. Parent child endpoint buộc `ParentStudentLink.status = ACTIVE` và đúng child role STUDENT; PENDING/REVOKED/không có link bị từ chối. Parent Overview cũng chỉ lấy ACTIVE links. Student/Parent không được gọi session detail/edit. Role permissions và object-level checks cùng áp dụng.

## 11. Migration

`prisma/attendance-readonly-audit.ts` chỉ đọc: trước và sau đều **0 legacy AttendanceRecord**. Do đó không chạy backfill, không xóa/chuyển record hay tạo fixture production. `prisma/prepare-attendance.ts` lập kế hoạch read-only mặc định; đã apply tám index Attendance trên DB phát triển `estude` sau kiểm tra 0 legacy và xác nhận tên DB. Rerun plan: tám index EXISTS, index unique theo ngày cũ ABSENT; test Mongo transaction rollback hết fixture. Script **từ chối apply** nếu môi trường khác có legacy records: phải backup, audit ambiguity và thiết kế migration riêng trước khi bỏ unique index cũ. Không khẳng định migration legacy ở môi trường khác đã hoàn thành.

## 12. Web / Mobile

Web Teacher `/teacher/attendance`: chọn lớp/môn/ngày, tạo/chọn session mặc định hoặc ca có time/period/label, roster sáu trạng thái, note, explicit bulk Present, Save, Finalize, Reopen với reason và xem audit/summary. Web Student Activity có lịch sử và filter Term/Subject; Parent Overview hiện đầy đủ nhãn status. Mobile Student/Parent Activity hiển thị status/note mới; Mobile Teacher dùng API session để tạo/chọn buổi mặc định của ngày hiện tại, đánh dấu, lưu, chốt và mở lại có reason. Mobile chưa có chọn ngày, form tạo buổi nhiều ca hoặc nút bulk Present; Web hỗ trợ các thao tác này. Không thêm session lên Calendar Student. Component Web notifications cũ còn nhánh Attendance không được route gọi; route Attendance thực tế dùng panel mới, nên nhánh cũ không được coi là UI hỗ trợ.

## 13. Performance

Detail đọc recipients và records theo hai batch rồi map trong bộ nhớ; history batch session/marks/class/subject/Term, không query theo từng student. Có index session scope/date, recipient session/student, record session/student unique và audit session/date. Dữ liệu danh sách giới hạn 100 session/history rows/request; chưa có cursor pagination cho lịch sử rất dài. Quy mô roster 40–60 nằm trong batch và giới hạn Save 200 records.

## 14. Test Results

- Backend `npm run build`: pass. Toàn bộ unit suite: **61 suites, 666 tests pass**.
- Mongo integration rollback-only: pass, gồm đúng/sai teacher assignment, duplicate và hai session cùng ngày, audience snapshot, học sinh vào sau/chuyển lớp, NOT_MARKED/PRESENT/ABSENT/LATE/EXCUSED/LEAVE, retry, finalize, reopen/audit/reason, Parent ACTIVE/PENDING/REVOKED/sai child, teacher replacement, Term LOCKED/COMPLETED. Không có fixture tồn dư.
- Web `npm run build`, ESLint các file Attendance liên quan và `npm run test:parent` (5 ca): pass. Mobile `npx tsc --noEmit`: pass. Ngày điểm danh được render theo UTC date-only để không lệch ngày theo timezone thiết bị. Đây là build/typecheck/unit test, chưa phải kiểm thử thao tác bằng trình duyệt/thiết bị thật.
- Audit Attendance chỉ đọc sau test: **0 Session, 0 Recipient, 0 Record, 0 Audit**, xác nhận fixture đã rollback; index plan xác nhận tám index EXISTS. Gradebook verifier chỉ đọc: 15 GradeItem EXAM, 6 StudentGrade DRAFT, 21 audit rows; không có item/grade do Attendance tạo. Exam totals hiện có biến động so với báo cáo Gradebook cũ do công việc khác, không quy cho Attendance.

## 15. Remaining Issues

1. Chưa xác minh thao tác UI trên thiết bị thật/trình duyệt với tài khoản Teacher/Student/Parent; mới xác minh build/typecheck và service integration.
2. Mobile Teacher chỉ tạo session mặc định cho ngày hiện tại; chọn ngày khác, tạo ca bổ sung và Mark all Present hiện dùng Web. Web component notifications cũ còn mã attendance chết và API cũ không được route sử dụng; nên dọn riêng khi refactor Notifications.
3. Lịch sử giới hạn 100 và chưa có phân trang; cần cursor nếu triển khai quy mô nhiều năm. Timezone mặc định client cần cấu hình theo server nếu trường đổi `ATTENDANCE_TIME_ZONE`.
4. DB khác có legacy attendance chưa được migrate tự động; script sẽ dừng để bảo vệ dữ liệu, cần audit/backup/quarantine và phê duyệt riêng. Chưa có tenancy boundary cho mô hình nhiều trường.

## 16. Final Conclusion

| Câu hỏi | Kết luận |
| --- | --- |
| 1. Attendance dựa vào Session? | Có, cho mọi ghi mới; session-less legacy chỉ đọc. |
| 2. Nhiều lần cùng ngày/môn? | Có, slot khác time/period/label; trùng slot bị chặn. |
| 3. NOT_MARKED khác ABSENT? | Có, thiếu record = NOT_MARKED; finalize chặn. |
| 4. Audience snapshot? | Có, tạo cùng session, không tính lại từ enrollment hiện tại. |
| 5. Chuyển lớp mất history? | Không, recipient và lịch sử theo studentId/session được giữ. |
| 6. Teacher replacement quản lý được? | Có, theo current teaching assignment, đã test. |
| 7. Correction có audit? | Có, reopen + reason, old/new/actor/timestamp. |
| 8. Parent permission an toàn? | Child API và Overview chỉ ACTIVE; PENDING/REVOKED/sai child đã test. |
| 9. Term lock áp dụng? | Có, LOCKED/COMPLETED chặn create/edit/reopen; không có override ngầm. |
| 10. Legacy mất dữ liệu? | Không; DB này có 0 record cũ. DB khác bị chặn apply khi còn legacy. |
| 11. Nghiệp vụ cơ bản còn thiếu? | Core backend/Web hoàn thành; Mobile nhiều ca/bulk và UI E2E còn giới hạn nêu trên. |
| 12. Có thể chuyển sang Calendar deadline/Exam? | Core Attendance đã đủ điều kiện về nghiệp vụ để xem xét task kế tiếp; **không triển khai Calendar trong task này**. |

Đã dừng ở Attendance theo yêu cầu.
