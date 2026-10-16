# G04 — Nội dung, tài liệu và không gian học tập

**Trạng thái: ACCEPTED — 15/10/2026.** Phạm vi gồm 38 API legacy, 3 work package và phần nội dung của 4 trang trường học. Xem [bằng chứng](evidence/results.json), [contract](API.md), [vận hành](OPERATIONS.md) và [nghiệm thu](ACCEPTANCE.md).

| Gói | Kết quả |
|---|---|
| G04.1 | Topic ngân hàng theo môn; ClassTopic → Lesson → LessonResource; nháp/công bố/lưu trữ, lịch mở, xem thử, xóa mềm và sắp xếp nguyên tử |
| G04.2 | Thư viện giáo viên; tái sử dụng/gán nhiều đích nguyên tử; upload, xác minh, preview/download riêng tư; quota và bản file cố định |
| G04.3 | Không gian lớp giáo viên, thư viện, danh sách và chi tiết môn học sinh; quan sát truy cập có snapshot revision |

Migration mới `tenant/005_content.sql`; control/tenant 001–004 giữ nguyên. Sáu model nghiệp vụ dùng bảng/read model PostgreSQL; `LearningMaterialChunk` chuẩn bị lưu provenance và embedding, được kiểm ràng buộc tenant/FK. Pipeline trích xuất, embedding và RAG thuộc G10, chưa được bật hoặc tính là nghiệm thu AI. `LearningMaterialAssignment` trở thành read model từ placement, không tạo đường cấp quyền thứ hai.

Quyền hiện hành được kiểm trong transaction, theo thứ tự tenant → identity → academic → content. Giáo viên bộ môn hiện tại quản lý nội dung của lớp/môn kể cả khi người tạo khác; chủ nhiệm không tự có quyền sửa môn. Người tạo được giữ nguyên. Học sinh phải còn trong lớp và có môn/giáo viên hoạt động; cả ba tầng phải được công bố trong `[availableFrom, availableUntil)`. Thay giáo viên/rút học sinh có hiệu lực ngay ở yêu cầu mới.

File tối đa 50 MiB, 16 đuôi PDF/Office/ảnh/video/audio như nguồn. READY khác PUBLISHED. Confirm xác minh kích thước, chữ ký nội dung và SHA-256 nếu client cung cấp; server luôn tính SHA-256 và đóng bản file bằng token riêng. Ghi đè staging không đổi bản đã xác minh. API chung `/storage/objects/...` không cấp quyền cho file CONTENT. URL đọc có hạn 60 giây, không trả raw object key; backend từ chối cấp URL nếu file không còn hoặc endpoint cho đọc ẩn danh. Xóa khỏi thư viện/lưu trữ không xóa bytes có lịch sử.

`content.changed.v1` + outbox/inbox chỉ cập nhật phiên bản invalidation bền vững; không tự gửi thông báo, tính điểm hay đánh dấu học xong. Mỗi lần mở thành công lưu resource revision, lesson requirement revision và snapshot bất biến. G08 sở hữu tiến độ/hoàn thành tổng hợp; G05/G07 phải đăng ký activity guards trước khi mở ghi assignment/exam. Những thao tác đó được ẩn trên trang nội dung dùng Go cho đến phase sở hữu; backend cũ giữ giao diện tương ứng.

Kiểm chứng: 73 integration subtest, trong đó 16 nhóm G04; 13 Go unit test với race detector; 257 frontend test; Next production build; Chrome chạy 4 trang G04 và hồi quy G02/G03; Docker build và smoke process độc lập. Tổng legacy endpoint nghiệm thu: **137/339**. Bước kế tiếp: G05.
