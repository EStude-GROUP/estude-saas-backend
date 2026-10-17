# Vận hành G07

Migration tenant `008_exams.sql` bổ sung đề, người được giao, lượt làm, công bố kết quả, audit và phiên bản xử lý câu lỗi. Control 001–004 và tenant 001–007 giữ checksum đã phát hành. Chạy migrate-control rồi migrate-tenants bằng binary mới với MIGRATION_DATABASE_URL của owner; không dùng runtime API role để migration. Binary kiểm phiên bản/checksum, nên phải phối hợp cập nhật schema và process; bản G06 cũ từ chối schema G07.

```bash
make build
make migrate
make up
make control-up
make ps
```

Dùng biến môi trường hiện có; không xóa volume hay tạo lại tenant. Có thể chạy API/worker/dispatcher/scheduler bằng các lệnh dev trong README. Frontend giữ `npm run dev:saas`, API same-origin `/api/v1`, portal `teacher.<tenant>.localhost:8091` và `student.<tenant>.localhost:8091`. SaaS admin vẫn là project riêng, control API riêng.

Start ghi outbox `exams.attempt-expiration.v1`, operation key attempt+deadlineVersion, available_at bằng expiresAt. Dispatcher chọn queue `critical` theo consumer `exams.expiration.v1`; worker xử lý critical/events với trọng số 10/1. Consumer xác minh tenant/payload gốc và dùng cùng finalize của request. Lượt đã nộp không tạo điểm/audit lần hai kể cả worker chết trước khi ghi inbox acknowledgement.

Scheduler mỗi 30 giây ghi một sweep/tenant/bucket dưới advisory lock. Sweep lấy tối đa 50 lượt đến hạn mỗi lần, xử lý từng transaction, lần sau tiếp tục phần còn lại. HTTP vẫn kiểm deadline ngay cả khi Redis/worker ngừng; Redis mất task được dispatcher reconcile hoặc sweep khôi phục. DLQ/replay dùng đúng queue critical và luôn cần operator/reason qua công cụ G01. Metrics archived cộng events và critical; không tự replay task archived.

Không archive/đóng học kỳ để bỏ qua lượt chưa xử lý: gate chặn lượt đang làm, tự luận chưa finalize, lịch chưa kết thúc và điểm nháp chưa công bố. Xem outbox/inbox, tình trạng worker và lỗi academic/source trước khi replay. Chính sách archive đề gốc yêu cầu xử lý đề thi bù trước.

Storage private phải cấu hình STORAGE_* hợp lệ để dùng ảnh. Bản local chưa có provider thật sẽ trả 503 cho ảnh thay vì URL giả. Kiểm thử sử dụng S3rver cô lập, không chứng minh provider/TLS/backup/khả năng chịu tải production. Lệnh kiểm tra:

```bash
make test-g07
make verify-g07
```

`ESTUDE_G07_API_ONLY=1 make test-g07` chạy regression API không Chrome. `ESTUDE_G07_SKIP_BUILD=1` chỉ dùng khi production FE đã được build đúng source Go. Các evidence cũ giữ snapshot riêng; verify-g06 có thể báo source đổi sau khi triển khai G07, không ghi đè manifest G06 để che thay đổi.
