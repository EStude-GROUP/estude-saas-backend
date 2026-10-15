# Thư mục ngân hàng câu hỏi

Ngân hàng câu hỏi của từng giáo viên có cây thư mục tối đa 3 cấp. Thư mục tách biệt với môn học và chủ đề: chuyển câu hỏi vào thư mục không thay đổi phân loại học thuật hoặc các bài kiểm tra đã tạo.

- Câu hỏi cũ không có `folder_id` xuất hiện trong **Chưa xếp thư mục**. Không cần backfill.
- Chọn thư mục cha sẽ thấy câu hỏi trong cả nhánh; chọn **Tất cả câu hỏi** để xem toàn bộ.
- Có thể tạo thư mục gốc hoặc thư mục con, đổi tên, và xóa thư mục trống. Phải chuyển hết câu hỏi và xóa thư mục con trước khi xóa thư mục cha.
- Chọn nhiều câu hỏi rồi dùng **Chuyển vào thư mục** để cập nhật trong một yêu cầu. Có thể chuyển ngược về **Chưa xếp thư mục**.
- Khi tạo hoặc sửa câu hỏi thủ công, có thể chọn thư mục ngay trong biểu mẫu. Tạo mới từ một thư mục sẽ chọn sẵn thư mục đó.

API: `GET/POST /question-bank/folders`, `PATCH/DELETE /question-bank/folders/:id`, `POST /question-bank/move-folder` với `{ "questionIds": [...], "folderId": null | "..." }`. Backend xác thực quyền sở hữu và giới hạn độ sâu. Khi triển khai schema Prisma mới, đồng bộ chỉ mục của `question_folders` và `questions` theo quy trình database hiện hành.
