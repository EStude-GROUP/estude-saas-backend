# EStude Backend

NestJS API sử dụng Prisma ORM 6.19 và MongoDB Atlas.

## Phân quyền động

Xem [thiết kế, rà soát nghiệp vụ và hướng dẫn phân quyền](docs/dynamic-permissions.md).
Nhóm quyền cấu hình trong MongoDB thay thế kiểm tra role tại API; loại tài khoản
vẫn xác định portal đăng nhập và đối tượng nghiệp vụ.

## Cấu hình MongoDB Atlas

1. Sao chép `.env.example` thành `.env`.
2. Đặt `DATABASE_URL` theo connection string Atlas và nhớ thêm tên database `estude` sau hostname.
3. Cho phép IP máy chạy API trong Atlas Network Access.
4. Đồng bộ schema và index bằng `npm run prisma:push`.
5. Tạo quản trị viên bằng `npm run admin:create`, dùng các biến môi trường `ADMIN_ACCOUNT_NAME`, `ADMIN_PASSWORD` và `ADMIN_FULL_NAME`.
6. Chạy API bằng `npm run dev`.

MongoDB không sử dụng Prisma Migrate. Không chạy `prisma db push` trong deployment.
Mỗi thay đổi index production phải dùng audit/migration có kiểm soát; riêng Study Coach xem
`docs/study-coach-database-migration.md`.

## Chạy scripts

npm run users:audit:backfill
npm run study-coach:worker

## Xác thực và phiên đăng nhập

- Access JWT được gửi qua header `Authorization: Bearer ...` và gắn với một session đang hoạt động.
- Refresh JWT chỉ được gửi bằng cookie `HttpOnly`; API không nhận hoặc trả refresh token trong JSON.
- Mỗi portal dùng một cookie host-only riêng trên API: `adminRefreshToken`, `teacherRefreshToken` và `studentRefreshToken`.
- Đăng nhập/làm mới token đi qua `POST /api/v1/auth/:portal/login` và `POST /api/v1/auth/:portal/refresh-token`; backend kiểm tra role khớp với `admin`, `teacher` hoặc `student` trước khi phát session.
- JWT sử dụng cố định `HS256`, đồng thời xác minh `issuer` và `audience`.
- `POST /api/v1/auth/:portal/logout` thu hồi phiên hiện tại.
- `POST /api/v1/auth/:portal/logout-all` thu hồi tất cả thiết bị.
- `GET /api/v1/auth/sessions` liệt kê các phiên đang hoạt động.
- `DELETE /api/v1/auth/:portal/sessions/:sessionId` thu hồi một phiên.
- Session hết hạn được dọn khi API khởi động và theo chu kỳ `SESSION_CLEANUP_INTERVAL_MS`.

Trong production, `REFRESH_COOKIE_SECURE` bắt buộc phải là `true` và frontend/backend phải chạy qua HTTPS.
`CORS_ORIGINS` cần chứa đủ `https://admin.estude.io.vn`, `https://teacher.estude.io.vn` và `https://student.estude.io.vn`.

## Email OTP và thiết lập tài khoản học sinh lần đầu

Web và app dùng Gmail SMTP để khôi phục mật khẩu và xác minh email trong popup đổi mật khẩu mặc định. Xem [cấu hình, API và kiểm tra luồng OTP](docs/account-email-otp.md).

## Tạo câu hỏi tự động từ thư viện giáo viên

Pipeline AI lấy PDF trực tiếp từ S3, kiểm tra tài liệu thuộc giáo viên đang đăng nhập, chia nội dung theo trang, tạo Gemini embedding và truy xuất 8 đoạn phù hợp trước khi sinh câu hỏi. Kết quả được lưu ở trạng thái `PENDING`; giáo viên có thể sửa, tạo lại, từ chối hoặc duyệt vào ngân hàng câu hỏi.

Trang tạo câu hỏi hỗ trợ lưu bản nháp vào tài khoản và cảnh báo khi rời trang còn thay đổi chưa lưu. Xem [bản nháp trang tạo câu hỏi AI](./docs/ai-question-workspace-draft.md) để biết phạm vi lưu, API và cách kiểm tra.

“Duyệt tất cả” gửi một request cho cả danh sách và lưu bằng `createMany`/`updateMany` trong một transaction. Xem [duyệt hàng loạt câu hỏi AI](./docs/ai-question-bulk-approval.md).

Các biến cấu hình cần thiết nằm trong `.env.example`: `GEMINI_API_KEY`, `EMBEDDING_MODEL`, `EMBEDDING_DIMENSIONS`, `EMBEDDING_BATCH_CONCURRENCY`, `LLM_MODEL`, `VECTOR_SEARCH_INDEX` và `VECTOR_SEARCH_FALLBACK`.

Luồng tạo câu hỏi chỉ đọc lớp văn bản của PDF, không chạy OCR. Embedding mặc định chạy tối đa 2 request song song cho mỗi tài liệu, có thể giảm về 1 nếu quota thấp. Upload chưa lập chỉ mục AI; phần này thực hiện ở lần tạo đầu tiên và được dùng lại ở những lần sau. Xem [thời gian xử lý tài liệu AI](./docs/ai-document-processing-performance.md) để phân biệt các bước và đọc log.

Sau khi chạy `npm run prisma:push` và tạo collection `learning_material_chunks`, tạo Atlas Vector Search index từ [docs/atlas-learning-material-vector-index.json](./docs/atlas-learning-material-vector-index.json). Tên index và số chiều phải trùng với `VECTOR_SEARCH_INDEX` và `EMBEDDING_DIMENSIONS`. Nếu index chưa sẵn sàng và `VECTOR_SEARCH_FALLBACK=true`, API tự dùng cosine similarity trên các chunk của đúng tài liệu đã chọn.

API dành cho giáo viên:

- `POST /api/v1/ai-questions/generate`
- `PATCH /api/v1/ai-questions/:id`
- `POST /api/v1/ai-questions/:id/regenerate`
- `POST /api/v1/ai-questions/:id/approve`
- `POST /api/v1/ai-questions/approve-bulk` với `{ "questionIds": ["..."] }`
- `POST /api/v1/ai-questions/:id/reject`
