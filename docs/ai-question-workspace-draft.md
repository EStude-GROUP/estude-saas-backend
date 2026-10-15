# Bản nháp trang tạo câu hỏi AI

## Hành vi sử dụng

- **Lưu bản nháp** giữ cấu hình tạo câu hỏi, thứ tự danh sách câu hỏi và nội dung đang sửa chưa hoàn tất. Mỗi tài khoản giáo viên có một bản nháp gần nhất trên máy chủ.
- Mở lại trang sẽ khôi phục bản nháp đã lưu và mở lại các câu đang sửa. Nháp chưa cần đáp ứng điều kiện của một câu hỏi hoàn chỉnh.
- Trạng thái câu hỏi lấy từ máy chủ khi khôi phục. Câu đã được duyệt hoặc từ chối ở phiên khác không mở lại bản sửa cũ; giao diện thông báo việc này. Câu không còn truy cập được được bỏ khỏi danh sách kèm thông báo.
- Khi có thay đổi chưa lưu và bộ câu chưa được duyệt hết, chuyển trang qua menu, liên kết, đăng xuất hoặc bấm Back sẽ hiển thị popup với **Ở lại**, **Hủy thay đổi**, **Lưu bản nháp**. Khi toàn bộ câu trong bộ đã được duyệt vào ngân hàng, trang không hiện popup này.
- Lưu thất bại giữ nguyên nội dung và popup. Khi thao tác tạo, duyệt hoặc cập nhật đang chạy, các nút rời trang chờ thao tác hoàn tất.
- **Hủy thay đổi** bỏ phần chưa lưu trong giao diện. Bản nháp đã lưu trước đó và câu hỏi đã được ghi vào máy chủ vẫn tồn tại.
- Đóng tab hoặc tải lại trang sử dụng cảnh báo mặc định của trình duyệt. Trình duyệt quyết định nội dung và nút của cảnh báo này; cần bấm **Lưu bản nháp** trên trang trước nếu muốn giữ phần sửa mới.

Cấu hình lưu nháp là các trường của form tạo câu hỏi. Thiết lập mức độ khó riêng của giáo viên vẫn dùng nút lưu thiết lập hiện có.

## API và lưu trữ

| API | Kết quả |
| --- | --- |
| `GET /ai-questions/draft` | Nháp của tài khoản hiện tại hoặc `null`; danh sách câu hỏi có trạng thái mới nhất |
| `POST /ai-questions/draft` | Lưu form, `questionIds`, `edits`; trả `version` và `savedAt` |

Cả hai route yêu cầu quyền `ai_questions.create`. Máy chủ xác nhận các câu hỏi thuộc giáo viên hiện tại và các bản sửa nằm trong danh sách nháp.

`expectedVersion = 0` tạo nháp đầu tiên. Những lần lưu sau gửi version đã đọc. Tạo trùng hoặc lưu một version cũ trả HTTP 409, giữ nguyên dữ liệu của phiên đã lưu trước. Giao diện giữ phần đang sửa và hiển thị lỗi; chưa có chức năng gộp thay đổi giữa các tab.

Collection MongoDB `ai_question_drafts` dùng `teacherId` làm `_id`, có payload JSON, version và thời gian lưu. Việc lưu nháp không gọi API duyệt hay ghi câu hỏi vào ngân hàng.

## Chạy và kiểm tra

- Triển khai backend và frontend cùng phiên bản. Chạy `npm run prisma:generate` khi cài hoặc cập nhật backend; khởi động lại API để dùng Prisma Client mới.
- Collection được tạo khi có lần lưu đầu tiên; `_id` đã có ràng buộc duy nhất mặc định của MongoDB. Tính năng này không cần chạy `prisma db push` trên dữ liệu hiện có.
- Backend: 10 kiểm thử đạt cho lưu nháp, quyền sở hữu câu hỏi, version, khôi phục và DTO/generation.
- Frontend: 17 kiểm thử đạt cho duyệt hàng loạt, lưu/khôi phục, lỗi lưu và điều hướng, gồm trường hợp đã duyệt toàn bộ và React Strict Mode.
- Chrome headless: kiểm tra component điều hướng với lịch sử trình duyệt thật cho chuyển trang sau lưu, Back/Ở lại/Hủy và khởi tạo trong Strict Mode; cả 3 tình huống đạt.

```bash
# estude-backend
npm test -- --runTestsByPath src/modules/assessment/application/services/ai-question-draft.spec.ts src/modules/assessment/application/services/ai-question-generation.service.spec.ts src/modules/assessment/application/dto/ai-question.dto.spec.ts

# estude-frontend
npm run test:ai-questions
```
