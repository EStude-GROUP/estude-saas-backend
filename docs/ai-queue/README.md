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

## Tạo bộ câu hỏi chạy nền (tối đa 200 câu)

Màn hình tạo câu hỏi sử dụng `POST /ai-questions/jobs` với `Idempotency-Key` và nhận HTTP 202 sau khi lưu yêu cầu, không chờ AI. Giáo viên có thể rời trang hoặc đóng trình duyệt. `GET /ai-questions/jobs` trả tối đa 50 bộ gần đây của chính giáo viên; `GET /ai-questions/jobs/:id` trả tiến độ và các câu đã lưu, với trạng thái kiểm duyệt hiện tại. Frontend theo dõi mỗi 3 giây khi còn tác vụ hoạt động.

- PostgreSQL lưu yêu cầu, cấu hình, nguồn, tiến độ và danh sách câu hỏi trong `ai_question_jobs`. Outbox hiện có chuyển việc sang Redis/Asynq và worker.
- Mỗi event chỉ tạo tối đa **5 câu** (200 câu = 40 lô). Worker dùng slot AI ở làn nền; trả slot sau từng lô. Việc công bố câu hỏi, tính quota, cập nhật tiến độ và tạo event lô kế tiếp nằm trong **cùng transaction**.
- Lỗi provider tạm thời, timeout hoặc đầu ra không hợp lệ được thử tối đa **3 lần mỗi lô**, với khoảng chờ tăng dần. Chờ slot không tiêu hao lần thử. Có thêm một lần sửa trích dẫn nguồn trong mỗi lần tạo lô theo cơ chế hiện có.
- Khi hết lượt thử hoặc lỗi không thể tự khắc phục, tác vụ chuyển `FAILED`, giữ các lô thành công. `POST /ai-questions/jobs/:id/retry` tiếp tục phần còn thiếu, không tạo lại những câu đã lưu. Các câu vẫn cần giáo viên duyệt.
- Lease 3 phút cùng mã dispatch ngăn worker cũ công bố kết quả sau khi bị thu hồi quyền. Maintenance khôi phục lô hết lease; tác vụ chờ không có tiến triển sau 10 phút được phát event mới để khắc phục event bị mất hoặc hết lượt retry của transport.
- Mỗi giáo viên tối đa 3 tác vụ đang chờ/chạy, mỗi trường tối đa 200. Giới hạn số câu của trường vẫn được kiểm tra; migration nâng trần/default 100 lên 200 và giữ các giới hạn thấp hơn do trường đặt.
- Quyền giáo viên, phiên đăng nhập, nguồn tài liệu và cấu hình được kiểm tra lại trong quá trình chạy. Nếu phiên bị thu hồi/hết hạn hoặc dữ liệu thay đổi, tác vụ dừng và giữ kết quả đã lưu; giáo viên có thể đăng nhập lại để tiếp tục hoặc tạo bộ mới nếu nguồn/cấu hình đã đổi.

Triển khai theo thứ tự: chạy migration tenant `027_question_generation_jobs.sql`, cập nhật **API + worker + dispatcher/scheduler**, rồi frontend. Cần các tiến trình worker/dispatcher/scheduler và Redis đang hoạt động. Timeout của event tạo câu hỏi là 4 phút, bao gồm thời gian chờ slot và lô AI có giới hạn riêng; không giữ kết nối trình duyệt trong suốt bộ 200 câu. Endpoint đồng bộ `/ai-questions/generate` được giữ cho client cũ và tạo lại một câu; vẫn có giới hạn 100 câu và timeout của request, không nên dùng để tạo bộ lớn.

### Hình minh họa cho bộ đề

`POST /ai-questions/jobs` và `/ai-questions/generate` nhận `preferFigures?: boolean` (mặc định `false`). Khi bật, prompt ưu tiên câu hỏi có đồ thị, hình học hoặc sơ đồ vật lí nếu nguồn phù hợp; đây không phải yêu cầu mọi câu phải có hình. Dữ liệu hình vẫn phải qua bộ kiểm tra hình hiện có. Lựa chọn được giữ trong tác vụ, bản nháp và payload câu hỏi để dùng khi tạo lại. Frontend bộ đề bật sẵn tùy chọn này và dùng chung phần xem trước/gắn ảnh sau duyệt với màn tạo câu hỏi riêng. Các câu đã tạo trước đó không tự có thêm hình.

Không cần migration. Cập nhật API và worker trước frontend để nhận trường yêu cầu mới.

### Ảnh minh họa độc lập và thư viện cấu trúc đề

Sau migration tenant `039_question_image_layout.sql`, upload ảnh câu hỏi hỗ trợ trường multipart tùy chọn `layout=FIGURE`; mặc định `QUESTION` giữ hành vi ảnh chứa toàn bộ câu hỏi. Ảnh AI mới chỉ chứa hình minh họa; nội dung chữ nằm trong trường `content`. Kiểu ảnh được lưu cùng snapshot để việc sửa câu hỏi trong ngân hàng không thay đổi đề đã tạo.

Migration `040_exam_template_structures.sql` bổ sung 16 mẫu tham khảo (15/30/45 phút và THPT theo môn) mà không ghi đè mẫu đã chỉnh sửa hoặc khôi phục mẫu đã xóa. Cấu trúc THPT đối chiếu Quyết định 764/QĐ-BGDĐT ngày 08/03/2024; số câu mẫu kiểm tra ngắn là gợi ý có thể sửa. Bản xem trước dùng dữ liệu minh họa do ứng dụng biên soạn, không phải đề thi chính thức.

Chạy migration, cập nhật API/worker, rồi frontend. Client cũ không gửi `layout` vẫn dùng được; API cũ từ chối trường multipart mới trước khi ghi ảnh.
