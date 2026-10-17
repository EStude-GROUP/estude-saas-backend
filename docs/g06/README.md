# G06 — Ngân hàng câu hỏi thủ công

G06 chuyển 14 API, Question/QuestionFolder, 3 trang giáo viên và 3 work package sang Go/PostgreSQL. [Contract](API.md), [vận hành và port G07](OPERATIONS.md), [nghiệm thu](ACCEPTANCE.md), [manifest bằng chứng](evidence/results.json).

Mỗi giáo viên có ngân hàng riêng trong schema của trường. CRUD, tìm kiếm tiếng Việt, phân loại môn/chủ đề, đáp án theo loại, cây thư mục ba cấp, bulk move và xóa mềm giữ luồng giao diện cũ. Ảnh PNG đi qua quota/sealing private storage, không dùng public object URL. Snapshot version 1 lưu độc lập và giữ ảnh lịch sử qua sửa/xóa nguồn.

G07 sẽ gắn snapshot vào đề/lượt thi và tạo projection học sinh không có đáp án. G06 chỉ nghiệm thu port snapshot; không khai báo đã có bài thi hoặc attempt. AI generation/approval, Study Coach thuộc G10; nút tạo bằng AI ẩn khi chạy backend Go. Dữ liệu Mongo không được nhập.
