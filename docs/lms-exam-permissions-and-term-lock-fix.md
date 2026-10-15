# Exam — quyền theo phân công và an toàn khóa học kỳ

Ngày 03/10/2026. Phạm vi: hai vấn đề được duyệt từ audit LMS. Chỉ sửa code, unit test và tài liệu; không sửa `.env`, schema/index, DB/S3, không migration hay bật Course flags. Không tự gán Term cho Exam legacy.

## 1. Quyền Exam

- Người tạo Exam được giữ trong `teacherId` để truy vết, không còn là đường tắt cấp quyền quản lý.
- List chỉ lấy Exam trong lớp–môn có phân công active, Class/Subject active và chưa xóa. Không có phân công thì list rỗng.
- Truy cập ID, xem bài làm/submissions/report/analysis, sửa/xóa/lưu trữ, đăng bài, chấm/chốt/chấm lại và trả kết quả yêu cầu phân công hiện tại. Giáo viên thay thế được tiếp quản, không đổi creator hoặc dữ liệu học sinh.
- Transaction ghi Exam/chấm điểm/đăng bài/trả kết quả cập nhật chính document phân công theo teacher/class/subject active. Phân công vừa mất sau authorize thì từ chối ghi; ghi đồng thời với đổi phân công cạnh tranh cùng document.
- Không thay audience snapshot hoặc chính sách học sinh đọc bài làm của mình sau chuyển lớp. Quyền bắt đầu hoạt động sau rời lớp chưa sửa trong task này.

## 2. Chính sách khóa/kết thúc

Chọn **ngăn đóng phạm vi có hoạt động chưa hoàn tất**, không cho ghi điểm xuyên qua khóa.

| Tình huống | Kết quả |
| --- | --- |
| Exam đã đăng, `endsAt` ở tương lai, kể cả chưa đến giờ mở | Chặn khóa/kết thúc |
| Exam đã đăng nhưng không xác định được giờ kết thúc | Chặn để review, không đoán theo status |
| Attempt còn IN_PROGRESS, kể cả quá hạn | Chặn; xử lý trước |
| Attempt SUBMITTED/PARTIAL hoặc legacy thiếu grading status | Chặn; chấm/chốt hoặc review trước |
| Exam hết thời gian, mọi attempt đã xử lý | Cho phép đóng theo các điều kiện Course hiện hữu |
| Bản nháp/lưu trữ không có attempt chưa xử lý | Không tự chặn chỉ vì còn record |
| Term LOCKED/COMPLETED hoặc Year COMPLETED/deleted | Không mở lượt mới, không đăng/đổi lịch Exam đã đăng |
| Exam thiếu `termId` | Không mở lượt mới; yêu cầu xác nhận context, không backfill |

Gate áp dụng khi cập nhật Term LOCKED/COMPLETED, kết thúc Year trực tiếp và kết thúc ngầm năm cũ khi tạo/kích hoạt năm mới. Xóa Term cũng kiểm tra Exam chưa hoàn tất trước soft-delete; chặn Course/Gradebook cũ vẫn giữ. Exam thiếu Term được kiểm tra đóng phạm vi bảo thủ qua Class/Year, không coi đây là mapping sang một Term. Study Coach không thuộc nguồn Exam chính thức của gate.

## 3. Transaction và thời gian

Start/publish/reschedule kiểm tra Term/Year và ghi cùng document học vụ với closure. Đóng Term ghi revision trước kiểm tra nguồn; đóng Year ghi Year và các Term trước kiểm tra nguồn. Đây là shared-write conflict, không chỉ count ngoài transaction.

Start đọc lại Exam sau boundary, chặn nếu nguồn vừa thay đổi/ẩn/lưu trữ, kiểm tra giờ ngay trước create và tính `expiresAt = min(startedAt + duration, endsAt)` từ thời điểm đó. Deterministic attempt ID vẫn giữ; conflict khi Start hoặc closure trả 409 để tải lại/thử lại. Xóa Exam kiểm tra lại attempt trong transaction và chạm Term nếu có context, tránh hủy nguồn khi học sinh bắt đầu.

## 4. Kiểm thử

Full backend unit **66 suites / 764 tests PASS**; build và scoped ESLint PASS. Regression gồm 12 đường từ chối creator sau gỡ phân công, giáo viên thay thế, revoke sau authorize trước ghi điểm, Term khóa/kết thúc/thiếu, khóa giữa read/create, Exam đổi lịch, hết giờ sau boundary, đóng Year trực tiếp/ngầm, Course OPEN năm cũ và write conflict 409. Test gate xác nhận scheduled/live/invalid-window/pending/legacy và nguồn đã xử lý xong.

Các test dùng mock; **chưa kiểm HTTP/Mongo concurrency hoặc browser**. Không chạy integration, migration hay fixture DB chung.

## 5. Giới hạn và xác minh tiếp

1. Cần test Mongo rollback-only cho start/publish/submit với Term/Year closure và chấm điểm với đổi phân công. Shared boundary có thể tạo contention khi nhiều học sinh start cùng lúc; cần đo/retry UX trước triển khai rộng.
2. Không tự mở khóa hoặc khôi phục attempt đã kẹt từ trước. Legacy quá hạn/thiếu bằng chứng cần review riêng; không tự chấm lịch sử.
3. `canStart`/Calendar vẫn suy từ lịch/số lượt; endpoint Start mới là kiểm tra học vụ bắt buộc. Task không sửa UI hay cutover Course.
4. Gate yêu cầu chấm/chốt xong nhưng không tự trả kết quả. Quản trị cần hoàn tất trả kết quả cần thiết trước khóa; Gradebook giữ chính sách khóa cũ.
