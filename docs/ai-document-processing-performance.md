# Thời gian xử lý tài liệu AI

## Vì sao đã upload nhưng lần tạo đầu vẫn lâu?

`confirmMaterialUpload` xác nhận file tồn tại trên S3, kiểm tra kích thước và chuyển trạng thái sang `READY`. Hàm này chưa trích xuất văn bản hoặc tạo embedding cho luồng tạo câu hỏi.

Lần tạo đầu chạy:

1. Tải PDF từ S3, đọc lớp văn bản và chia đoạn theo trang.
2. Tạo embedding các đoạn, lưu vào `learning_material_chunks`.
3. Tạo embedding cho truy vấn và tìm các đoạn liên quan.
4. Gọi AI sinh câu hỏi, kiểm tra cấu trúc/trích dẫn/trùng lặp, rồi gọi AI kiểm tra đáp án độc lập.
5. Nếu kiểm tra thất bại, thử lại cả bộ một lần; chỉ lưu câu hỏi sau khi bộ đạt kiểm tra.

Những lần sau bỏ bước 1–2 nếu đã có chunks. Số trang không đủ để suy ra thời gian: còn phụ thuộc lượng chữ, số câu cần tạo, độ khó, thời gian API, quota và lần thử lại. Chưa có đo thời gian thực tế cho file Sinh học 17 trang được nhắc đến trong yêu cầu.

Nếu lần trước đã báo “AI chưa tạo được bộ câu hỏi đáp ứng kiểm tra chất lượng sau 2 lần thử”, request đã đi đến bước 4; chỉ mục có thể đã được lưu từ trước đó. Với cùng tài liệu, lần kế tiếp có thể chỉ chờ sinh/kiểm tra câu hỏi. Cần nhìn log `cache=hit` để xác nhận; thông báo OCR cố định trên giao diện cũ không cho biết request thực sự đang chạy OCR.

## OCR và phạm vi PDF được hỗ trợ

- Đã gỡ service OCR, Tesseract, bộ dữ liệu ngôn ngữ và công cụ render ảnh phục vụ OCR khỏi Docker.
- Luồng mới chỉ trích xuất lớp chữ. PDF chỉ chứa ảnh scan hoặc không có đủ chữ để tạo đoạn tham chiếu sẽ báo lỗi trước bước embedding.
- Trang trống hoặc có quá ít chữ để lập đoạn được bỏ qua; số trang gốc vẫn giữ nguyên. Nội dung trong ảnh của PDF hỗn hợp không được nhận dạng.
- Các chunks đã lưu trước đây vẫn được sử dụng. Gỡ OCR không xóa hoặc lập lại chỉ mục tài liệu cũ.
- Thông báo “PDF scan cần OCR” đã được thay bằng mô tả đúng các bước tạo và kiểm tra câu hỏi.

## Tối ưu đã thực hiện

- Tạo embedding theo nhóm 20 đoạn, mặc định 2 request song song mỗi tài liệu thay vì tuần tự. Kết quả giữ đúng thứ tự đoạn ngay cả khi request hoàn thành khác thứ tự.
- `EMBEDDING_BATCH_CONCURRENCY` nhận giá trị 1–4, mặc định 2. Dùng 1 khi quota nhà cung cấp thấp. Giới hạn này áp dụng mỗi lần `embedDocuments`, không phải quota chung giữa các tài liệu hoặc các instance API.
- Đọc danh sách câu hỏi cần tránh trùng đồng thời với truy xuất tài liệu.
- Giữ cache chunks và chia sẻ tác vụ lập chỉ mục đang chạy cho các request cùng tài liệu trong một instance API.
- Thêm log thời gian từng bước; không ghi nội dung PDF, prompt, đáp án hay khóa API.

Đây là thay đổi giảm phần công việc chờ tuần tự. Chưa có benchmark với S3/Gemini thật để cam kết thời gian hoặc tỷ lệ tăng tốc tổng thể.

## Đọc log

Ví dụ định dạng (các số thời gian chỉ minh họa):

```text
material=<id> cache=hit chunks=<count>
material=<id> stage=download status=ok durationMs=<ms>
material=<id> stage=extract_text status=ok durationMs=<ms>
material=<id> pages=<count> textPages=<count> chunks=<count>
material=<id> stage=embed_documents status=ok durationMs=<ms>
material=<id> stage=persist_chunks status=ok durationMs=<ms>
material=<id> stage=embed_query status=ok durationMs=<ms>
material=<id> stage=search_chunks status=ok durationMs=<ms>
stage=generate_questions attempt=1 quantity=20 durationMs=<ms>
stage=review_answers attempt=1 quantity=20 durationMs=<ms>
stage=validate_questions attempt=1 quantity=20 status=failed durationMs=<ms>
```

`attempt=2` cho biết bộ đã phải thử lại. Lỗi ở `validate_questions` là kiểm tra cấu trúc/dẫn chứng/trùng lặp; lỗi ở `review_answers` là bước kiểm tra đáp án hoặc request phục vụ bước đó. Log thời gian không kết luận được chi tiết lỗi của nhà cung cấp.

## Hướng tối ưu tiếp theo

Đưa việc lập chỉ mục sang job nền sau upload để giảm thời gian chờ ở lần bấm tạo đầu tiên. Job cần trạng thái riêng như đang xử lý/sẵn sàng/lỗi, retry và chống chạy trùng giữa các instance. Trạng thái `READY` của file hiện tại chưa thể hiện sự sẵn sàng của chỉ mục AI.

Việc này chưa được triển khai trong thay đổi hiện tại. Nó chuyển thời điểm xử lý, không làm các request tạo/kiểm tra câu hỏi của Gemini nhanh hơn. Nếu log cho thấy chậm ở `generate_questions` hoặc `review_answers`, cần tối ưu các bước đó dựa trên số liệu thực tế.

## Kiểm tra

```bash
npm test -- --runTestsByPath src/modules/assessment/application/services/material-rag.service.spec.ts src/modules/assessment/application/services/gemini-question.service.spec.ts src/modules/assessment/application/services/ai-question-generation.service.spec.ts src/modules/study-coach/application/services/document-extraction.service.spec.ts
```

Kiểm thử dùng provider giả lập để xác nhận cache, quyền sở hữu, giữ số trang, bỏ qua trang trống, từ chối scan, chống lập chỉ mục trùng và thứ tự embedding khi chạy song song. Không gọi S3/Gemini thật trong quá trình kiểm tra.

Kết quả: 28 kiểm thử backend và 14 kiểm thử frontend đạt; build backend, ESLint các file thay đổi và typecheck frontend đạt. Chưa chạy build Docker hoặc benchmark provider thật.
