# Hàng đợi AI theo trường

Thay giới hạn cứng "2 tác vụ AI / trường, vượt thì HTTP 429" bằng hàng đợi công bằng, lưu trong PostgreSQL của từng trường (bảng `ai_queue_tickets`, migration tenant `022_ai_queue.sql`). Mọi replica API và worker dùng chung một hàng, khởi động lại không mất hàng.

## Cách hoạt động
- Mỗi lần gọi AI xin một **slot**. Số slot đồng thời mỗi trường là `AI_TENANT_CONCURRENCY` (mặc định 2, như trước).
- Chưa có slot thì **chờ**, không báo lỗi: tối đa `AI_QUEUE_MAX_WAIT` (mặc định 30s) với yêu cầu của người dùng, `AI_QUEUE_BACKGROUND_WAIT` với job nền.
- **Thứ tự**: ai đến trước được phục vụ trước. Job nền (phân tích lớp, xử lý tài liệu) nhường người đang chờ ở màn hình tối đa 60 giây, nên không bị bỏ đói.
- **Hết thời gian chờ** thì trả HTTP 429, mã `AI_QUEUE_BUSY`, kèm `Retry-After` và vị trí/ước tính trong thông báo. Vị trí được **giữ 3 phút**: thử lại sẽ được xếp theo lần đến đầu tiên. Trang phân tích sau bài thi tự thử lại.
- Job nền khi chưa tới lượt **không bị tính là một lần thử thất bại**: trước đây chúng chuyển `FAILED` vĩnh viễn khi gặp 429.
- Người giữ slot bị sập thì slot tự giải phóng khi hết `lease`; người chờ biến mất bị loại sau 10 giây.
- Mỗi người dùng tối đa `AI_QUEUE_OWNER_LIMIT` (mặc định 3) yêu cầu đang chờ hoặc chạy.
- Hàng nền vẫn có trần tồn đọng để không phình vô hạn: 200 báo cáo lớp / trường, 300 tài liệu / trường, 3 tài liệu / học sinh.

## Giới hạn cần biết
- Hàng đợi **không tăng thông lượng**: nó biến lỗi thành chờ. Thông lượng = số slot / thời gian một lần gọi. Với 2 slot và ~15 giây/lần, khoảng 8 lần/phút; 40 học sinh cần ~5 phút.
- Muốn nhanh hơn phải tăng `AI_TENANT_CONCURRENCY` **và** `AI_PROVIDER_CONCURRENCY` (mặc định 2 mỗi tiến trình), sau khi kiểm tra hạn mức Gemini.
- Yêu cầu của người dùng giữ một kết nối HTTP trong lúc chờ (tối đa `AI_QUEUE_MAX_WAIT`), tổng với thời gian chạy phải nhỏ hơn `WriteTimeout` 135s của API.
- Chờ dùng polling 0,7s/yêu cầu; hàng trăm người chờ cùng lúc là hàng trăm truy vấn nhỏ mỗi giây trên một trường.

## Nâng cấp
Chạy migration tenant `022_ai_queue.sql`, cập nhật backend và worker, rồi frontend. Đặt biến môi trường mới nếu cần; không đặt thì giữ hành vi 2 slot.
