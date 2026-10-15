# Duyệt hàng loạt câu hỏi AI

## Hành vi

Nút **Duyệt tất cả (N)** gửi các ID đang `PENDING` trong **một request** tới `POST /api/v1/ai-questions/approve-bulk`. Khi đang chờ, nút hiển thị **Đang duyệt N câu...**. Giao diện cập nhật cả bộ sau khi máy chủ xác nhận thành công.

API yêu cầu quyền `ai_questions.approve`. Body chứa `questionIds`: từ 1 đến 100 ID MongoDB khác nhau.

Máy chủ xử lý cả đợt trong một transaction:

1. Đọc các câu của đúng giáo viên và kiểm tra đầy đủ trạng thái, lựa chọn, đáp án.
2. Đọc các bản ghi ngân hàng đã gắn với những câu này để sử dụng lại.
3. Cập nhật trạng thái bằng một `generatedQuestion.updateMany`.
4. Thêm những câu chưa có trong ngân hàng bằng một `question.createMany`.
5. Trả danh sách `{ generatedQuestion, question }` theo thứ tự ID đầu vào.

Với 20 câu mới hợp lệ, có một lần ghi thêm 20 bản ghi ngân hàng và một lần cập nhật cả nhóm trạng thái. Những truy vấn đọc và commit transaction vẫn là các thao tác riêng; tính năng không biến toàn bộ xử lý thành một lệnh MongoDB duy nhất.

## Lỗi và gửi lại

- Thiếu quyền sở hữu, có câu bị từ chối hoặc có nội dung chưa hợp lệ: không duyệt một phần của bộ.
- Lỗi ghi: transaction hoàn tác cả ngân hàng và trạng thái. Giao diện giữ nguyên danh sách để sửa/thử lại.
- Mất phản hồi sau khi máy chủ đã commit: gửi lại sẽ sử dụng các bản ghi đã có, không thêm bản sao.
- Duyệt riêng từng câu cũng dùng cùng cơ chế transaction. Các request duyệt đồng thời cùng nguồn tranh quyền ghi trên bản ghi nguồn; lỗi tranh chấp `P2034` được thử lại tối đa 4 lần.
- Sửa, tạo lại hoặc từ chối chỉ cập nhật khi trạng thái còn `PENDING` và timestamp vẫn bằng bản đã đọc, tránh ghi đè một câu vừa được duyệt ở phiên khác.

Các bản ghi ngân hàng có từ trước được giữ nguyên. Thay đổi này không dọn các bản sao lịch sử nếu đã tồn tại.

## Triển khai và kiểm tra

Backend và frontend cần được cập nhật cùng phiên bản. Dữ liệu không có thay đổi schema mới cho tính năng duyệt này. MongoDB cần hỗ trợ transaction; các kiểm thử tích hợp sử dụng replica set cục bộ riêng.

```bash
# Backend unit
npm test -- --runTestsByPath src/modules/assessment/application/services/ai-question-approval.spec.ts src/modules/assessment/application/dto/ai-question.dto.spec.ts src/modules/assessment/application/services/ai-question-generation.service.spec.ts src/modules/assessment/application/services/ai-question-draft.spec.ts

# Backend integration — chỉ dùng DB kiểm thử cục bộ riêng trên port 27029.
AI_APPROVAL_TEST_URL='mongodb://127.0.0.1:27029/estude_ai_approval_test_aabbcc?replicaSet=estude-ai-approval' npm run test:ai-approval:integration

# Frontend
npm run test:ai-questions
```

Integration test từ chối URL khác host/port/prefix quy định và xóa database kiểm thử sau khi chạy. Không sử dụng `DATABASE_URL` của ứng dụng.

Các tình huống đã kiểm tra với MongoDB thật: lưu 20 câu, giữ thứ tự/dẫn chứng, gửi lại cả bộ hoặc một câu, duyệt đồng thời, câu thuộc giáo viên khác, câu không hợp lệ/bị từ chối, rollback khi ghi lỗi, sửa/từ chối đồng thời với duyệt. Chưa đo thời gian trên database đang dùng của ứng dụng.
