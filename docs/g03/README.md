# G03 — Học vụ, phân công, ghi danh và phụ huynh

> Cập nhật 20/10/2026: phần CourseOffering tạm dừng ở mốc G03 đã được hoàn thiện và chuyển nguồn trong [Lớp môn học](../course-workspaces.md). Các số liệu nghiệm thu dưới đây mô tả mốc G03 ban đầu.

**Trạng thái: ACCEPTED — 15/10/2026.** Đã nghiệm thu 4 work package, 63 API legacy, 15 model và 10 trang Next.js với [manifest và log kiểm thử](evidence/results.json). [Contract](API.md), [vận hành và ranh giới module](OPERATIONS.md), [nghiệm thu](ACCEPTANCE.md).

| Work package | Phạm vi |
|---|---|
| G03.1 | Năm học có hai học kỳ, ngày học Việt Nam `[start,end)`, trạng thái và khóa ghi; môn học, TX/GK/CK, XLSX |
| G03.2 | Lớp, giáo viên chủ nhiệm, phân công môn, ghi danh/rút học; mỗi đợt một interval riêng; roster và phạm vi giáo viên/học sinh; class projection trong identity |
| G03.3 | Tạo/yêu cầu, duyệt, từ chối, hủy, tái kích hoạt và chỉnh quan hệ phụ huynh; cấu hình duyệt, audit/revision và kiểm quyền hiện hành |
| G03.4 | Đủ 15 route CourseOffering, đọc theo vai trò và phạm vi; readiness giữ false, mọi thao tác ghi bị chặn trước mutation |

Migration tenant **004_academic.sql** tạo 15 model nguồn và hai bảng hỗ trợ audit/invalidation. Các migration control/tenant 001–003 đã phát hành giữ nguyên. Module khác lấy user qua facade identity; identity nhận class projection được inject từ academic, không import ngược module. API/worker dùng chung codebase và transactional outbox/inbox.

CourseOffering vẫn pause dù đã có table. Không bật DB prepared/cutover qua biến môi trường, không đổi LMS sang Course ID và không tự đồng bộ roster sang Course. Student self-registration và StudyCoach giữ quyết định cũ.

G03 bổ sung phần academic của checklist khóa học kỳ để giao diện dùng được trên dữ liệu khởi tạo mới. Endpoint checklist vẫn thuộc gate G08; settlement Assignment/Exam/Gradebook/Attendance phải được owner bổ sung ở các phase tương ứng. Dashboard, báo cáo học tập, nội dung, sổ điểm, chat/push và hiệu năng production chưa thuộc nghiệm thu G03.

Các thay đổi chủ đích: tách interval mới khi quay lại lớp/đổi giáo viên; cấm sửa/xóa lịch sử đã đóng; mã môn không phân biệt hoa thường, kể cả import; phụ huynh/học sinh không tự thực hiện lệnh quản trị liên kết dù bị gán nhầm permission; mốc thời gian trả về khớp độ chính xác microsecond của PostgreSQL. Frontend gửi đúng trường của DTO tạo môn, giữ giao diện hiện có.

Kiểm chứng cuối: 57 integration subtest trên PostgreSQL/Redis fixture (14 nhóm G03), 9 unit test Go với race detector, 257 frontend tests, Next production build, Docker build và smoke process độc lập đều pass. Chrome kiểm 10 trang G03 và chạy lại 27 route identity G02. Cả 63 API có HTTP evidence; 10 lệnh ghi Course bị chặn 409 theo contract. Gate G00 SC-017–SC-021 có mapping đến test cụ thể trong manifest.

Tái lập bằng `make test-g03`; kiểm tra snapshot source/log và ledger bằng `make verify-g03`. Tổng endpoint legacy đã nghiệm thu sau G03 là **99/339**. Bước tiếp theo là G04 — content, tài liệu và không gian học tập.
