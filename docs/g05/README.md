# G05 — Nền sổ điểm và bài tập

**Trạng thái: ACCEPTED — 15/10/2026.** Bàn giao 20 API legacy, 8 model, 3 work package và 2 trang bài tập học sinh; nối lại bảng quản lý bài tập trong không gian lớp/bài học giáo viên. [Contract](API.md), [vận hành](OPERATIONS.md), [nghiệm thu](ACCEPTANCE.md), [manifest và log](evidence/results.json).

| Gói | Kết quả |
|---|---|
| G05.1 | Gradebook core PostgreSQL: nguồn điểm ổn định, GradeItem, StudentGrade, maxScore snapshot, điểm nháp/đã trả và audit cùng transaction; chưa cấu hình giữ pending |
| G05.2 | Bài tập DRAFT/PUBLISHED/ARCHIVED; roster chốt lần công bố đầu; lịch mở/hạn nộp/khóa nộp, miễn bài, gia hạn/giao bổ sung, revision và lịch sử |
| G05.3 | Nộp văn bản/file, nộp lại và retry idempotent, file sealed riêng tư, chấm nháp/trả kết quả nguyên tử, chọn kết quả tốt nhất đã trả |

Migration mới `tenant/006_assignments_grade_core.sql`; migration control 001–004 và tenant 001–005 đã phát hành giữ nguyên. Module `assignments` gọi facade academic/content/storage/gradebook/notifications. Không tự tạo Gradebook, official slot hay điểm chính thức khi thiếu cấu hình. `GradeItem.status=PENDING_GRADEBOOK_CONFIGURATION` vẫn nhận source grades hợp lệ; G08 mở rộng cấu hình, official mapping, tính điểm và báo cáo.

Học sinh chỉ nộp mới khi có recipient của đúng interval ghi danh hiện tại, toàn bộ nội dung cha nhìn thấy, học kỳ đang hoạt động và giờ server cho phép. Rời lớp/ghi danh lại không tự khôi phục bài cũ; giáo viên cấp gia hạn/giao bổ sung rõ ràng. Lịch sử bài đã nộp/file kèm và kết quả đã trả được giữ; instruction nháp và điểm nháp không lộ qua history.

Điểm 0 là dữ liệu thật; chưa chấm/miễn không tự thành 0. Sửa điểm đã trả giữ snapshot cũ cho học sinh cho tới lần trả tiếp theo. Kết quả nguồn công bố chọn điểm chuẩn hóa cao nhất trong các lần đã trả, hòa điểm ưu tiên attempt mới hơn. Source submission, grade draft/published, audit, notification và outbox commit cùng nhau.

File tối đa 5 tệp/lần nộp, 10 MiB/tệp, tổng 25 MiB; không tái dùng một file cho hai attempt. Confirm xác minh bytes/hash và sealed immutable, kiểm quyền/hạn nộp lại sau I/O; URL đọc riêng tư 60 giây. Generic storage không mở được file ASSIGNMENT. Worker thu hồi file đã xác minh nhưng chưa nộp quá 24 giờ qua quota reclaim, giữ file đã gắn history.

Đăng ký content activity guard và academic closure validator trước khi router phục vụ ghi. Không lưu trữ nội dung khi còn bài nộp/điểm điều chỉnh chưa trả; không chấm/nộp sau LOCKED. Thông báo hướng đích theo recipient cố định được lưu cùng transaction, không suy roster lại từ worker. Event `assignments.submission-returned.v1` và invalidation có inbox; không chấm điểm lại từ event.

Kiểm chứng: 91 integration subtest (18 G05), 17 Go unit test, 257 frontend test; race/vet/build, Next production build, Chrome G05 cùng hồi quy G02–G04, Docker/process smoke đều pass. Tổng legacy API đạt gate: **157/339**. Bước tiếp theo G06; completion/progress tổng hợp vẫn G08, toàn bộ notification/chat G09 và AI G10 chưa nằm trong gate này.
