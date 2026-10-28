# Kiểm tra Study Coach production — 28/10/2026

Phạm vi: portal học sinh trường lequydonlequy và bốn tài liệu trong ảnh người dùng. Chỉ đọc registry, metadata tài liệu/storage/quota, log worker/Postgres và HEAD hai staging object; không tải nội dung PDF, không gọi AI, không đổi hạn mức, không retry, không xóa hoặc sửa dữ liệu production.

## Nguyên nhân đã xác nhận

Tài liệu `Giáo Trình Địa Lý Việt Nam Toàn Thư.pdf` (material `5d2b8c41-6584-45b6-9a17-97e206afe90c`, 355339 bytes) đã xác nhận upload và private object READY. Ba generation jobs đều FAILED sau một attempt vì thiếu hạn mức đặt trước, không phải lỗi DNS hoặc không đọc được PDF.

Log PostgreSQL (giờ Việt Nam):
- 13:44:52 — job `d9f11938-0087-474e-90ea-ce3c51e729a8`: `quota exceeded`, reserve 92400 ai_tokens.
- 13:44:58 — job `461eef46-7724-4946-9a09-f4181912b897`: cùng lỗi và lượng reserve.
- 13:48:43 — job `728e197c-1fa6-4c41-aadd-7a6b7ce75201`: cùng lỗi và lượng reserve.

Tại thời điểm kiểm tra: gói Starter/TRIAL, giới hạn cơ bản 100000 AI tokens/kỳ, used 42169, reserved 0, còn 57831. Production chưa có bảng phần hạn mức bổ sung `platform.tenant_quota_additions`. Không có reservation thành công của ba job thất bại. Reserve là ước lượng giữ trước, không phải số tokens provider đã dùng.

`studycoach.jobs.Handle` tính budget bằng len(prompt) + output cap rồi gọi Reserve trước Generate. Lỗi PostgreSQL không được `studyFailureCode` nhận dạng nên rơi vào STUDY_PROCESSING_FAILED; frontend dùng thông báo xử lý thất bại chung và nút thử lại. Đây là lỗi ánh xạ trạng thái/thông báo; retry cùng điều kiện hạn mức tiếp tục thất bại.

## Các bản ghi upload chờ

- Sinh học: `7051cf28-8782-4988-b75d-553d52a2dbf5` READY/COMPLETED, một attempt thành công.
- Bản Sinh học khác `49d6ef7b-a883-493a-95c3-fd7a8129a3bf` PENDING/PENDING, chưa có generation job.
- Bản Địa lý khác `5ce8c6f3-444f-4074-8872-98037f3f2453` PENDING/PENDING, chưa có generation job.

HEAD hai staging object của các bản pending đều trả không tìm thấy. Không có file staging hiện tại để xác nhận; chưa xác định được việc PUT ban đầu thất bại hay file đã được dọn sau khi hết hạn. Không coi đây là lỗi AI.

Frontend submitUpload luôn tạo material/upload session mới trước PUT/confirm; khi một bước lỗi, retry từ đầu tạo thêm bản ghi thay vì giữ ID của lượt đang dở. Cần hoàn thiện phục hồi/cleanup lượt upload và phân biệt upload hết hạn với còn có thể xác nhận.

## Hướng khắc phục

1. Mã lỗi công khai riêng cho AI quota/subscription, không retry tự động và hiển thị thông báo liên hệ nhà trường thay vì lỗi PDF chung.
2. Rà lại ước lượng quota: len(prompt) đang đếm bytes, chưa phải số input tokens thực tế; giữ đúng kiểm soát quota, không bỏ reservation để lách hạn mức.
3. Retry upload dùng lại session còn hợp lệ; trạng thái upload hết hạn có hướng phục hồi rõ ràng, không để các bản chờ vô thời hạn.
4. Nếu cần xử lý ngay tài liệu này, cần quota còn lại ít nhất bằng budget hiện tại hoặc chia nhỏ tài liệu. Không tự tăng quota/plan trong lần kiểm tra.

Image worker đang chạy có revision a91fc8286b3b180fa8cc25c0d8f31a31cf78fb7d. Chưa triển khai bản sửa nào trong lần kiểm tra.
