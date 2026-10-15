# Attendance — mốc ngày và chốt buổi khi thao tác đồng thời

Ngày 03/10/2026. Phạm vi: sửa code Attendance, unit test và tài liệu. Không sửa schema/index, `.env`, Course flags; không migration, DB/S3 write hoặc fixture trên DB chung. Báo cáo nền: [Attendance implementation](lms-attendance-implementation-report.md).

## 1. Mốc ngày

Trước sửa, roster dùng cuối ngày tính từ khóa ngày UTC: `sessionDate + 24h - 1ms`. Với giờ Việt Nam, mốc này là gần **07:00 ngày kế tiếp**, có thể đưa học sinh vào buổi trước dù em mới vào lớp sau nửa đêm.

Sau sửa:

- API vẫn nhận `YYYY-MM-DD`; `sessionDate` vẫn lưu UTC-midnight như **khóa ngày**, không phải thời điểm bắt đầu buổi. Giữ tương thích unique, dữ liệu và client hiện hữu.
- Điều kiện roster dùng `joinedAt < 00:00 ngày kế tiếp theo ATTENDANCE_TIME_ZONE`, mặc định `Asia/Ho_Chi_Minh`. Với ngày `2026-10-03`, cutoff là `2026-10-03T17:00:00Z`; học sinh vào đúng cutoff không thuộc ngày này.
- Helper xác định biên ngày theo múi giờ, không giả định mỗi ngày địa phương luôn dài 24 giờ. Kiểm tra ngày hợp lệ, chuyển tháng/năm, năm nhuận, DST và ngày bị bỏ qua.
- Đối chiếu ngày với Term vẫn theo múi giờ trường; không đổi mốc Term/Year đã lưu.

Không sửa roster của buổi cũ. Snapshot vẫn tạo khi tạo buổi, kể cả DRAFT; dùng enrollment đang active ở thời điểm tạo. Đây **không** phải tái dựng roster lịch sử hoặc làm mới roster cho buổi tạo trước ngày học. Client Web/Mobile hiện mặc định giờ Việt Nam; nếu cấu hình múi giờ trường khác phải đồng bộ client trong task riêng.

## 2. Lưu/chốt dùng cùng khóa giao dịch

Trước sửa, lưu chỉ ghi AttendanceRecord/Audit, còn chốt đọc marks rồi ghi AttendanceSession. Hai transaction có thể ghi các document khác nhau: chốt dựa trên snapshot đã đủ, trong khi lưu đồng thời đổi một em thành NOT_MARKED. Transaction riêng lẻ chưa loại được kiểu xung đột này.

Sau sửa, **lưu, mở, chốt, mở lại** đều:

1. Trong transaction, kiểm quyền theo phân công hiện tại và Term; đọc trạng thái buổi.
2. Compare-and-set chính AttendanceSession theo ID, trạng thái, `updatedAt`, `reopenedCount`; tăng `updatedAt` tối thiểu 1 ms, kể cả đồng hồ đứng yên/lùi.
3. Sau khi ghi document chung mới đọc/ghi marks hoặc chuyển trạng thái, cùng transaction với audit. Các cập nhật trạng thái giữ timestamp đã tăng, không để cơ chế timestamp tự động làm mất phiên bản khóa.
4. CAS không khớp hoặc Prisma `P2034` trả **409**, yêu cầu tải lại trước khi lưu/chốt. Không tự retry payload cũ. Transaction thất bại không được giữ phần marks/status/audit đã ghi.

Vì mọi mutation buổi cùng ghi một document, lưu/chốt và các thay đổi trạng thái cạnh tranh trên cùng khóa. Nếu lưu đổi một em về NOT_MARKED thắng trước, lần chốt tiếp theo phải đọc marks mới và từ chối; nếu chốt thắng, lần lưu tiếp theo thấy FINALIZED và bị từ chối. Mở lại vẫn cần lý do; chỉnh sau mở lại vẫn cần lý do và giữ audit.

Không thêm trường phiên bản hoặc migration. API hiện **chưa nhận phiên bản từ client**: bản nháp của một tab cũ gửi tuần tự sau lần lưu khác vẫn có thể ghi đè khi buổi OPEN. Khóa này xử lý các transaction đồng thời, không tuyên bố chống mọi stale-tab edit. Term/phân công vẫn được kiểm tra trong transaction, nhưng task này không thêm khóa document Term/phân công cho Attendance để phối hợp với đóng học kỳ/đổi giáo viên đồng thời.

## 3. Điều kiện chốt

- Buổi phải OPEN và có recipient snapshot không rỗng.
- Mỗi **studentId trong snapshot** phải có trạng thái được nhận diện: PRESENT, ABSENT, LATE, EXCUSED hoặc LEAVE.
- Thiếu record, NOT_MARKED hoặc trạng thái không hợp lệ đều chặn chốt. Không tự chuyển thành ABSENT/PRESENT.
- Bản ghi ngoài roster hoặc record trùng học sinh không bù được em còn thiếu; không chỉ so tổng số bản ghi với sĩ số.
- FINALIZED và SESSION_FINALIZED audit chỉ ghi sau các kiểm tra trên trong cùng transaction.

## 4. Bằng chứng kiểm thử

- Hai suite mới: **41/41 tests pass** — 13 mốc ngày và 28 service tests.
- Service tests kiểm thứ tự khóa trước đọc/ghi marks, CAS mất phiên bản ở cả bốn entry point, timestamp tăng, đối chiếu từng recipient, lý do chỉnh sửa, quyền/Term, P2034 → 409 và hai thứ tự thắng của lưu/chốt.
- Toàn bộ backend: **68 suites / 805 tests pass**; bao gồm các regression Exam/Term của lượt trước.
- `npm run build` và scoped ESLint cho bốn file Attendance sửa/thêm: PASS.

Các cuộc đua trong unit test là **mock interleaving có kiểm soát**, không phải bằng chứng chạy đồng thời trên Mongo thật. Không chạy HTTP, Mongo integration hoặc browser/device; không ghi DB. Bộ fixture rollback-only Attendance hiện có là test tuần tự, không thay thế kiểm thử hai transaction độc lập. Cần test trên Mongo replica set dùng DB test riêng trước khi xác nhận acceptance đồng thời thực tế; không dùng fixture nằm trong một transaction chung để tuyên bố đã kiểm chứng cuộc đua giữa hai transaction.
