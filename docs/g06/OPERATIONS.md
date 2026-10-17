# Vận hành và tích hợp G06

```bash
cd estude-backend-go
make check
make test-g06
make verify-g06
make migrate
make up control-up
```

`test-g06` build FE Go production rồi chạy PostgreSQL/Redis/SMTP/private S3/Chrome disposable, hồi quy G00–G05. API riêng: `ESTUDE_G06_API_ONLY=1 make test-g06`; chẩn đoán G06: thêm `ESTUDE_TEST_RUN=TestG06QuestionBank`. `ESTUDE_G06_SKIP_BUILD=1` chỉ khi đã build FE Go thành công. Evidence mới ở docs/g06, không ghi đè kết quả các phase trước. Verifier phase cũ có thể báo source drift sau nâng phase.

Migration tenant 007 additive, giữ nguyên control 001–004 và tenant 001–006 đã xuất bản. Export MIGRATION_DATABASE_URL owner theo `.env.example` trước `make migrate`. Nâng đồng bộ toàn bộ binaries vì exact schema checksum; không xóa volume hoặc nhập Mongo. FE trường giữ `npm run dev:saas` / same-origin `/api/v1`, SaaS admin source độc lập. Không sửa `.env` người dùng. Storage cần private S3/MinIO và STORAGE_* như G04; local không cấu hình sẽ trả 503 cho ảnh, CRUD văn bản vẫn chạy.

Thứ tự khóa: tenant lifecycle → current identity/session → academic shared → content shared khi đọc/exclusive khi ghi → question bank shared/exclusive → private objects/quota. Lock G06 serialize bank writes trong tenant để folder delete/create/move/snapshot không vượt qua nhau. G13 cần đo tải trước khi giảm granularity. Content port sở hữu taxonomy; academic port sở hữu môn và phân công. Audit câu hỏi/thư mục cùng transaction với domain write, failure rollback cả hai. Không phát queue event giả khi không có projection bất đồng bộ cần xử lý.

Ảnh upload multipart được kiểm quyền trước parse, giới hạn byte rồi reserve quota/PENDING object purpose QUESTION; ghi staging, confirm reauthorize trước/sau I/O, kiểm bytes/hash, seal key immutable và kiểm public exposure S3. Generic storage không confirm/download được QUESTION. Metadata attach reauthorize một lần nữa. Không giữ transaction DB khi gọi object storage. Gỡ/thay/xóa chỉ retire object không còn câu hỏi sống và snapshot tham chiếu; snapshot không mất bytes theo nguồn. Worker maintenance retire tối đa 25 READY image chưa attach, quá 24h; storage cleanup thu quota/xóa byte. Pending/expired lease/orphan sealed dùng G01. Ảnh gắn snapshot giữ lâu dài, retention/GC exam sau này cần chính sách riêng.

## Port G07

`questionbank.FreezeTx(tx, principal, subjectID, questionIDs)` chỉ gọi từ application service tạo/công bố đề, trong cùng transaction sau khi đã kiểm exam/lesson/term/current-teacher scope. Port tự reauthorize questions.read/current teacher, giữ academic/content exclusive/question locks, kiểm mọi ID cùng owner/môn, không disabled/deleted, definition hợp lệ và ảnh READY/sealed. Caller đã lấy content lock phải lấy exclusive ngay từ đầu; không nâng shared thành exclusive sau khi có source locks. Mọi lỗi phải rollback transaction cả đề và snapshot.

Mỗi Snapshot có ID, schemaVersion=1, questionId/revision, teacherId, JSON payload definition và imageObjectId nội bộ riêng. G07 lưu snapshot ID cùng exam item và points/order đã validate; khi bắt đầu attempt lấy snapshot đã công bố, không Freeze lại từ bank đang thay đổi. Snapshot/audit append-only bằng runtime grants và trigger bảo vệ snapshot, bank không hard-delete. `DecodeSnapshot` kiểm schemaVersion/provenance và definition trước dùng. Payload chứa đáp án/explanation: chỉ projection nội bộ giáo viên/chấm thi. G07 phải dựng student DTO whitelist, enforce recipient/deadline và cấp URL ảnh theo quyền exam/attempt; không trả trực tiếp Snapshot/Question hoặc dùng quyền question-bank để mở ảnh lịch sử cho học sinh.

Thay/gỡ ảnh không xóa object có snapshot. G06 không tạo endpoint lấy ảnh theo snapshot; G07 phải resolve exam-owned snapshot rồi gọi storage AccessQuestionTx sau kiểm quyền trong transaction, không nhận arbitrary imageObjectId từ client. Kịch bản exam/attempt thực của SC-033 phải kiểm lại G07; G10 thêm origin/AI provenance qua migration mới thay vì sửa 007.
