# Attendance — audit trước triển khai

Ngày 01/10/2026. Audit mã nguồn và script chỉ đọc `prisma/attendance-readonly-audit.ts`; chưa sửa dữ liệu Attendance. Database phát triển cấu hình tại thời điểm audit có **0 AttendanceRecord**, 9 lớp, 11 môn, 75 enrollment, 10 phân công giáo viên, 2 Term đều UPCOMING. Không có bản ghi legacy để migrate ở snapshot này. Không xuất ID hoặc thông tin cá nhân.

1. **Cấu trúc hiện tại:** `AttendanceRecord` có `classId, subjectId, teacherId, studentId, sessionDate, status, markedAt`. Unique `(class, subject, student, date)`. Không có AttendanceSession, Term hay recipient snapshot.
2. **Số bản ghi/môn/ngày:** tối đa **một** cho một học sinh do unique index cũ; không thể điểm danh hai lần trong cùng ngày/môn. Database hiện có 0 bản ghi, nên không có duplicate thực tế cần xử lý.
3. **Buổi/ca/tiết:** chưa có. `sessionDate` chỉ là ngày chuẩn hóa UTC; không lưu giờ, period, label hay timezone nghiệp vụ.
4. **Teacher:** `GET /attendance/classes/:classId` lấy roster **current enrollment**, `POST` upsert hàng loạt từng record theo ngày sau kiểm tra current teaching assignment/enrollment. Web/Mobile tự gán học sinh chưa có record là PRESENT và gửi cả roster khi Save; đây là default sai nghiệp vụ. Không có DRAFT/OPEN/FINALIZED, lock Term hay correction workflow.
5. **Student/Parent:** Student Web Activity và Mobile Activity đọc `/attendance/me`; Parent đọc `/attendance/children/:studentId` hoặc Parent Overview. Chỉ hiện Present/Absent. Student/Parent có thể thấy record chưa được chốt vì không có finalize concept.
6. **Audit:** không có audit old/new; `teacherId` bị overwrite khi sửa, nên mất actor đầu tiên. `markedAt` thay mỗi lần Save. Notification cũ được gửi cho Present/Absent thay đổi; không phải audit đáng tin cậy.
7. **Legacy data:** script chỉ đọc thấy 0 record, 0 orphan/term ambiguity/khác enrollment. Không tạo migration giả. Ở môi trường khác nếu có record, phải chạy lại audit trước write; không được đoán giờ/period.
8. **Teacher replacement:** current assignment cho phép Teacher B sửa record của Teacher A, nhưng overwrite `teacherId` và không có audit; creator không được giữ chính xác.
9. **Student transfer:** bản ghi cũ vẫn ở collection và student history lấy theo `studentId`, nhưng teacher roster cũ chỉ lấy current enrollment nên mất khả năng xem/sửa học sinh đã chuyển trong lớp cũ. Student mới vào lớp sau ngày cũ có thể bị đưa vào roster ngày đó nếu Teacher mở lại; không có audience snapshot.
10. **Phụ thuộc enrollment/current link:** teacher GET/POST dựa current enrollment, nên sai lịch sử. `/attendance/children/:studentId` chỉ kiểm tra link tồn tại, **không kiểm tra ACTIVE**; Parent Overview cho cả link `status=null` cũ. Database có 3 ACTIVE và 1 LEGACY_NULL, không có PENDING/REVOKED trong snapshot nhưng lỗ hổng logic vẫn có. Student Report không có calculation Attendance riêng; Parent Overview đọc AttendanceRecord trực tiếp. Permission catalog dùng `attendance.read/update`; role guard đã tồn tại nhưng không thay thế object-level checks.

## Quyết định sau audit

- Tạo AttendanceSession độc lập Calendar/Lesson và snapshot audience cố định khi tạo/mở; record canonical theo session+student, thiếu record = NOT_MARKED, không tự PRESENT/ABSENT.
- Session OPEN rồi FINALIZED; finalize từ chối NOT_MARKED; sửa sau finalize phải reopen explicit có reason/audit. Term LOCKED/COMPLETED chặn mọi write; quyền Teacher theo current assignment, Parent chỉ ACTIVE link.
- Hỗ trợ nhiều session/ngày bằng slot key từ startTime/period/label; mặc định một session `DEFAULT`/ngày cho simple mode. Ngày là `YYYY-MM-DD` theo timezone server cấu hình, không phải client timezone.
- 0 legacy record ở database này: không migration dữ liệu. Script index/schema chuẩn bị phải kiểm tra lại count và dừng nếu môi trường khác có dữ liệu legacy chưa được xử lý.
