# G10 — AI, RAG và Study Coach

**ACCEPTED 16/10/2026.** Phạm vi G10 gồm 43 API, 15 model nghiệp vụ, 15 trang Next.js, hai luồng nền và sáu work package. Xem [API](#api), [vận hành](#van-hanh).

Giáo viên tạo câu hỏi từ PDF riêng trong thư viện. Go đọc bản file đã niêm phong, chuẩn hóa NFC, chia đoạn có overlap, tạo embedding và truy vấn cosine bằng pgvector trong schema tenant. Chỉ công bố bản nháp khi toàn bộ câu hỏi đạt kiểm tra JSON, đáp án và trích dẫn. Duyệt một hay nhiều câu qua port của Question Bank; giao dịch bao gồm cả bản ngân hàng và trạng thái duyệt để chống tạo trùng.

Học sinh tải PDF riêng lên Study Coach. Outbox/Redis/Asynq xử lý tài liệu thành một bundle bất biến gồm bản đồ kiến thức, chủ đề, khái niệm, quan hệ, flashcard và quiz. Các ID thành phần sinh ổn định theo bundle; chúng không mở quyền truy cập. Mọi lần đọc đều kiểm tra chủ sở hữu, tenant và phiên hiện tại.

Flashcard dùng lịch SM2 rating 1–4. Mastery dùng Beta(1,1), mỗi đáp án quiz đã nộp đóng góp tổng trọng số 1 chia đều cho khái niệm liên quan; tự đánh giá flashcard không tăng mastery. Đáp án quiz chỉ công bố khi nộp bài, điền khuyết che toàn bộ các đáp án chấp nhận trước khi nộp. Lượt học thử độc lập với điểm chính thức.

Insight học sinh có cờ bật riêng, mặc định tắt. Bằng chứng dưới ba đơn vị chưa đủ để phân loại mastery. Khi bật, cùng input trả cache; dữ liệu thay đổi đánh dấu kết quả cũ. AI chỉ viết phần giải thích từ số liệu đã tính ở Go; đề xuất hành động dựa trên policy. Phân tích lớp chạy background job, nguồn là thống kê của Exams, không gửi danh tính học sinh cho provider và luôn ghi rõ phạm vi ASSESSMENT_ONLY.

<a id="api"></a>

## Hợp đồng API G10

Mọi endpoint yêu cầu Host tenant, bearer token/phiên còn hiệu lực và portal đúng vai trò. Go kiểm quyền lại trong transaction; ID không mở quyền truy cập. Envelope chuẩn `success/message/data/timestamp`. UUID thay Mongo ObjectId theo G00.

| API | Quyền | Thành công |
|---|---|---:|
| `POST /api/v1/exams/list/ai-analysis` | `exams.submissions` | 201 |
| `GET /api/v1/exams/:id/class-report/ai-analysis` | `exams.submissions` | 200 |
| `POST /api/v1/exams/:id/class-report/ai-analysis` | `exams.submissions` | 201 |
| `GET /api/v1/ai-questions/draft` | `ai_questions.create` | 200 |
| `POST /api/v1/ai-questions/draft` | `ai_questions.create` | 201 |
| `POST /api/v1/ai-questions/generate` | `ai_questions.create` | 201 |
| `POST /api/v1/ai-questions/approve-bulk` | `ai_questions.approve` | 201 |
| `PATCH /api/v1/ai-questions/:id` | `ai_questions.update` | 200 |
| `POST /api/v1/ai-questions/:id/regenerate` | `ai_questions.create` | 201 |
| `POST /api/v1/ai-questions/:id/approve` | `ai_questions.approve` | 201 |
| `POST /api/v1/ai-questions/:id/reject` | `ai_questions.approve` | 201 |
| `GET /api/v1/ai-question-settings/system` | `ai_settings.read` | 200 |
| `PUT /api/v1/ai-question-settings/system` | `ai_settings.update` | 200 |
| `GET /api/v1/ai-question-settings/me` | `teacher_settings.read` | 200 |
| `PUT /api/v1/ai-question-settings/me` | `teacher_settings.update` | 200 |
| `GET /api/v1/study-coach/capabilities` | `study.read` | 200 |
| `GET /api/v1/study-coach/materials` | `study.read` | 200 |
| `GET /api/v1/study-coach/materials/:id/knowledge-map` | `study.read` | 200 |
| `GET /api/v1/study-coach/materials/:id` | `study.read` | 200 |
| `DELETE /api/v1/study-coach/materials/:id` | `study.create` | 200 |
| `GET /api/v1/study-coach/insights` | `study.read` | 200 |
| `POST /api/v1/study-coach/insights/generate` | `study.create` | 201 |
| `GET /api/v1/study-coach/insights/:id` | `study.read` | 200 |
| `POST /api/v1/study-coach/materials/upload-url` | `study.create` | 201 |
| `POST /api/v1/study-coach/materials/:id/confirm` | `study.create` | 201 |
| `POST /api/v1/study-coach/materials/:id/process` | `study.create` | 201 |
| `POST /api/v1/study-coach/materials/:id/cancel` | `study.create` | 201 |
| `GET /api/v1/study-coach/jobs/:id` | `study.read` | 200 |
| `GET /api/v1/study-coach/flashcards` | `study.read` | 200 |
| `GET /api/v1/study-coach/flashcards/due` | `study.read` | 200 |
| `GET /api/v1/study-coach/flashcards/:id` | `study.read` | 200 |
| `POST /api/v1/study-coach/flashcards/:id/review` | `study.submit` | 201 |
| `POST /api/v1/study-coach/flashcards/sessions/complete` | `study.submit` | 201 |
| `GET /api/v1/study-coach/quizzes` | `study.read` | 200 |
| `GET /api/v1/study-coach/quizzes/history` | `study.read` | 200 |
| `GET /api/v1/study-coach/quizzes/:examId/export` | `study.read` | 200 |
| `GET /api/v1/study-coach/mastery` | `study.read` | 200 |
| `GET /api/v1/study-coach/mastery/concepts/:conceptId` | `study.read` | 200 |
| `POST /api/v1/study-coach/quizzes/:examId/start` | `study.create` | 201 |
| `GET /api/v1/study-coach/quizzes/attempts/:attemptId` | `study.read` | 200 |
| `POST /api/v1/study-coach/quizzes/attempts/:attemptId/answers` | `study.submit` | 201 |
| `POST /api/v1/study-coach/quizzes/attempts/:attemptId/submit` | `study.submit` | 201 |
| `GET /api/v1/study-coach/quizzes/attempts/:attemptId/result` | `study.read` | 200 |

Teacher AI/settings chỉ TEACHER, system settings chỉ ADMIN, Study Coach chỉ STUDENT. System ở đây là cấu hình của trường, không phải cấu hình toàn bộ SaaS.

Generate/regenerate hỗ trợ `Idempotency-Key` (1–120 ASCII hiển thị); key được scope theo owner trong tenant. Request trùng exact fingerprint đã hoàn tất trả kết quả cũ; đang chạy/khác nội dung trả 409. Ở regenerate, fingerprint còn gắn revision hiện tại: gửi lại key sau khi revision đã tăng trả 409; tải lại draft để lấy bản mới trước khi tạo yêu cầu khác. Tất cả câu được kiểm rồi commit cùng lần. PATCH hỗ trợ `expectedRevision` để phát hiện tab cũ. Draft dùng `expectedVersion`; chấp nhận form chưa chọn tài liệu/môn và bản sửa chưa hoàn tất nhưng không duyệt nội dung chưa hợp lệ.

Approve lặp trả bank row đã duyệt; thư mục khác trả 409. Bulk 1–100 UUID duy nhất, atomic. Generated payload giữ source PDF hash/page/chunk/excerpt và verification; ngân hàng sở hữu câu sau duyệt.

Study Coach process trả job reference, không chờ provider trong HTTP; GET material/job trả trạng thái durable. Knowledge map/flashcards/quiz yêu cầu bundle COMPLETED/current. Hủy một generation không xóa generation đã hoàn tất; DELETE soft-delete và retire S3 theo quota lifecycle.

Event mutation dùng `clientEventId` 1–128 ký tự, exact payload hash. Dùng lại key cho dữ liệu khác trả 409. Quiz start một active attempt/bundle; đáp án không trả đúng/sai/key; submit một lần tính score/mastery rồi giữ snapshot. Điền khuyết so sánh NFKC/lowercase/whitespace, bỏ dấu câu cuối và dấu tiếng Việt theo source cũ.

Class GET luôn lấy input version hiện tại. POST enqueue job; refresh chỉ tạo request mới khi input thay đổi hoặc lần trước lỗi, cache cùng input không charge lặp. Phân tích list tối đa 20 đề duy nhất trong cùng lớp, cache theo teacher/class/source fingerprint.

Insight DOCUMENT phải có documentId; STUDENT không nhận documentId. Ngôn ngữ vi/en. Thiếu bằng chứng tạo INSUFFICIENT_DATA từ Go; provider thất bại giữ FALLBACK với errorCode/retryability và release quota. `isFresh` so input hash hiện tại. Cờ insight tắt trả 503; capability tương ứng false.

<a id="van-hanh"></a>

## Bộ đề AI có hàng đợi và lịch sử

`POST /api/v1/ai-exam-sets` nhận cấu hình bộ đề, các phần và kế hoạch chia mức độ
khó, kèm `Idempotency-Key`. Server kiểm tra môn/tài liệu/quyền của giáo viên rồi
lưu bộ đề và toàn bộ question jobs/outbox trong cùng giao dịch. Worker hiện có
tiếp tục xử lý khi đóng tab; client chỉ đọc tiến độ, không điều phối đợt tiếp theo.
Mỗi giáo viên tối đa 3 bộ đề đang xử lý, mỗi bộ tối đa 200 câu; vẫn áp dụng quota,
lịch hàng đợi và giới hạn 200 question jobs đang hoạt động của trường.

- `GET /api/v1/ai-exam-sets`: 50 bộ gần nhất của chính giáo viên, chỉ metadata.
- `GET /api/v1/ai-exam-sets/:id`: tiến độ từng đợt và câu hỏi đã tạo, đúng thứ tự.
- `POST /api/v1/ai-exam-sets/:id/retry`: chỉ thử lại đợt thất bại, giữ kết quả đã có.
- `POST /api/v1/ai-exam-sets/:id/approve`: quyền `ai_questions.approve` và
  `questions.create` để tự tạo thư mục; bỏ câu đã từ chối, duyệt toàn bộ câu còn lại
  và lưu danh sách câu/điểm theo cấu trúc. Tạo thư mục và duyệt là atomic, gọi lại
  không tạo thư mục hay câu hỏi trùng. Tên trùng thêm hậu tố `(2)`, `(3)`.
- `GET /api/v1/question-bank/exam-sets`: bộ đã duyệt có thư mục còn hoạt động,
  với quyền `questions.read`, để chọn ở bước Câu hỏi của bài kiểm tra.

Các job con không xuất hiện trong lịch sử tạo câu hỏi riêng. Bộ đã lưu vẫn có thể
mở từ Tiến trình bộ đề để xem câu hỏi, in hoặc tạo bài kiểm tra. Khi chọn bộ đề,
frontend giữ thứ tự/điểm và từ chối dùng bộ thiếu câu hỏi, có câu bị tắt/xóa hoặc
khác môn. Việc dùng bộ đề thay danh sách câu hỏi hiện tại được ghi rõ trên form.

Nút **Chọn mẫu bộ đề** đọc `GET /api/v1/exam-print-templates`, cùng danh sách do
quản trị viên quản lý trong Mẫu đề kiểm tra. Cấu trúc chuyển tổng điểm từng phần
thành điểm/câu, giữ thời lượng; giá trị 0 kế thừa thời lượng hiện tại. Request có
thể kèm `template` (id, revision, name, config). Backend kiểm tra phiên bản và lấy
bản cấu hình từ DB để lưu snapshot vào input, không tin cấu hình in do client gửi.
Mẫu chỉnh sửa/xóa sau đó không thay bộ đề đã tạo; revision cũ khi tạo bộ mới trả
409 và yêu cầu chọn lại. Mẫu chỉ có bố cục in, chưa có phần/câu hỏi, không được
dùng sinh đề. Bản in từ bộ đề đã duyệt kế thừa snapshot cấu hình trình bày.

Triển khai backend và chạy migration tenant `041_ai_exam_sets.sql` trước khi triển
khai frontend mới. Migration chỉ thêm bảng/cột/index, không thay dữ liệu câu hỏi
và bài kiểm tra cũ. Worker cần cùng phiên bản backend. Không có thay đổi mobile.

## Vận hành G10

### Cấu hình

Trong `.env` backend, cấu hình riêng trên máy; không commit khóa:

```dotenv
GEMINI_API_KEY=
GEMINI_MODEL=gemini-3.8-flash
GEMINI_EMBEDDING_MODEL=gemini-embedding-001
STUDY_COACH_INSIGHTS_ENABLED=false
```

Model mặc định là `gemini-3.8-flash`: theo [lịch Google](https://ai.google.dev/gemini-api/docs/deprecations) kiểm ngày 16/10/2026, dòng 2.5 chỉ còn cấp cho người đã dùng trước; 3.8 Flash phù hợp dự án mới. Có thể override bằng `GEMINI_MODEL` theo quyền truy cập project. Adapter embedding dùng contract `gemini-embedding-001` với taskType và vector 768 chiều. `gemini-embedding-2` có contract khác, cần bổ sung adapter và re-embed, không chỉ đổi biến môi trường. API và worker phải dùng cùng model. Thiếu khóa Gemini: sinh câu hỏi/process tài liệu/phân tích mới trả 503; dữ liệu đã tạo vẫn đọc được theo quyền. Bật insight bằng `STUDY_COACH_INSIGHTS_ENABLED=true` cho cả API/worker. Khóa chỉ đặt trong header `x-goog-api-key`, không đưa vào URL, log hoặc trình duyệt. Các test sử dụng provider synthetic, không tiêu quota Gemini thật.

Go host cần `pdfinfo`, `pdftotext` (`sudo apt-get install poppler-utils util-linux`). Runtime Docker đã cài Poppler. PostgreSQL dùng image build từ `deploy/postgres/Dockerfile`: PostgreSQL 17 Alpine + pgvector 0.8.2, giữ tương thích volume Alpine cũ; không đổi sang image Debian trên volume hiện hữu. Build bằng `docker compose build postgres`. Lệnh test build image này khi chưa có.

PDF dùng `pdftotext -bbox-layout`, đọc theo khối để giữ các dòng trong cùng ô bảng liền nhau. XML bị giới hạn 32 MiB; văn bản vẫn tối đa 384 KiB, 100 trang, 128 đoạn và 10 giây xử lý. Chuẩn hóa loại bỏ ký tự gợi ý ngắt từ vô hình U+200B, U+FEFF, U+00AD. Chỉ mục `nfc-blocks-1200-150-v2` tách biệt với bản cũ: lần sinh câu hỏi/truy vấn RAG tiếp theo tự trích xuất và lập lại chỉ mục tài liệu đã tải, không cần tải lại hay xóa dữ liệu nguồn.

Sinh câu hỏi theo lô tối đa 5 câu. Khi kiểm tra nguồn thất bại, hệ thống được thử lại riêng lô đó tối đa **một lần cho toàn lượt sinh**, nếu còn ít nhất 15 giây. Các lô đã đạt kiểm tra được giữ trong bộ nhớ; toàn bộ câu hỏi vẫn được kiểm và commit cùng giao dịch. Quota dự phòng gồm lần thử thêm và tính cả usage của đầu ra bị loại khi lượt sinh thành công. Log `source_excerpt` ghi thêm `cause` (`chunk_missing`, `excerpt_length`, `excerpt_mismatch`), số câu trong lô và chỉ số đoạn; không ghi nội dung tài liệu hay đầu ra AI.

### Nâng cấp

Migration control 001–004 và tenant 001–010 giữ nguyên checksum. G10 thêm control 005 (extension schema + settlement AI) và tenant 011–013. Chỉ owner/provisioner được chạy migration. PostgreSQL dùng schema `extensions` cho type/operator pgvector, runtime được USAGE, không CREATE.

```bash
make build
docker compose --profile app --profile control build api control worker dispatcher scheduler provisioner
# Dừng runtime cũ trước khi đổi image DB/schema; giữ Postgres/Redis và volume.
docker compose --profile app --profile control stop api control worker dispatcher scheduler provisioner
docker compose build postgres
docker compose up -d --wait postgres redis
make migrate-control
make migrate-tenants
docker compose --profile app --profile control up -d --no-build api control worker dispatcher scheduler provisioner
```

Các target migrate sử dụng DSN owner theo Makefile. Khi chạy owner CLI trong container, dùng DSN `postgres:5432`, không dùng `localhost`. Xem cấu hình thực tế trong [Makefile](../../Makefile); không chạy `down --volumes`. Backend kiểm schema/checksum chính xác, binary cũ không phục vụ tenant đã nâng cấp.

### Giới hạn và quota

PDF tối đa 10 MiB, 100 trang, text 384 KiB, 128 chunks, mỗi chunk 1.200 rune, overlap 150. PDF scan không có lớp chữ trả lỗi rõ ràng; chưa có OCR. Mỗi process chỉ chạy một lượt extraction PDF đồng thời, kể cả khi worker nhận job từ nhiều tenant; chờ slot cũng chịu timeout/context. Poppler chạy không qua shell, file tạm mode 0600, timeout 10 giây, số byte kết quả bị giới hạn. `prlimit` giới hạn mỗi subprocess 256 MiB address space, CPU 8 giây, 32 file descriptors. API/worker Docker giới hạn bộ nhớ 512 MiB. Generation model output tối đa 16.384 token; adapter tối đa hai call đồng thời/process và tenant tối đa hai operation có reservation đang chạy, kể cả worker Study Coach. Teacher request tối đa 100 câu, chia batch 20.

Reserve `ai_tokens` trước provider, capture trong transaction công bố, trả phần dự phòng chưa dùng. Token generation lấy từ usageMetadata (gồm thought tokens); embedding hạch toán bảo thủ theo UTF-8 byte để có giới hạn khi provider không trả usage. Nếu thiếu usage, capture budget đã reserve. Đây là đơn vị hạn mức nội bộ, **không phải hóa đơn tiền Gemini**. Tác vụ lỗi/hủy/mất lease không capture; provider bên ngoài vẫn có thể tính phí cho call đã nhận, nên theo dõi usage/cost ở Google song song.

S3, PDF extraction, embedding và provider không giữ transaction dài. API question generation timeout 120 giây; adapter từng call 25 giây, Study Coach operation 90 giây. API write timeout 135 giây, Nginx/dev proxy 150 giây. Cần đồng bộ timeout ở load balancer ngoài nếu có.

Dispatcher gửi hai consumer AI vào queue `events` của worker chung; queue `critical` giữ ưu tiên cho hết hạn bài thi. Tách worker/queue AI và đo độ trễ dưới tải tiếp tục ở G13. Job lưu owner session, source hash, content/generation version, model, lease token, attempt. Worker kiểm lại phiên/quyền/nguồn khi claim và commit. Study heartbeat 15 giây, lease ba phút, tuyệt đối không gia hạn lease đã hết. Cancel fencing lập tức tại DB; kết quả trả muộn không được công bố. Lỗi 429/5xx/network thử tối đa ba lần, mỗi lần có reservation riêng. Lỗi output invalid terminal. Maintenance thu hồi lease/reservation bỏ dở; Redis/Asynq retry durable outbox reference. Nút xử lý lại tạo generation mới khi generation trước FAILED/CANCELLED.

Study Coach yêu cầu excerpt liền mạch nguyên văn từ một chunk, không ghép đoạn
hoặc diễn đạt lại. Khi JSON hợp lệ nhưng một số mục không có trích dẫn khớp
nguồn, worker giữ các mục đã đạt và cho AI tạo lại riêng các mục lỗi tối đa
**một lần** trong cùng job, cả luồng tạo bộ học ban đầu và bổ sung luyện tập.
Không cho patch đổi stableKey/liên kết, sửa mục không được yêu cầu, thêm/bớt
mục hoặc bỏ qua validation. Sau khi ghép, toàn bộ kết quả được kiểm tra lại
trước transaction công bố; sửa vẫn lỗi thì không lưu bộ học/batch một phần.

Lần sửa chỉ chạy khi còn ít nhất 20 giây; provider được tối đa một phút và chừa
10 giây cho kiểm tra/công bố, trong deadline job ba phút hiện có. Trước call,
worker kiểm lại phiên/quyền, lease, phiên bản tài liệu, hash nguồn và môn học;
thay reservation bằng tổng budget cũ cộng prompt/output dự phòng của call sửa
trong cùng transaction. Không đủ quota thì không gọi thêm. Khi thành công,
capture tổng usage của hai call (call thiếu usage tính budget của chính call
đó); lỗi/hủy release reservation đang lưu trên job như trước. Đây là quota nội
bộ; nhà cung cấp vẫn có thể tính phí cho call lỗi/hủy đã nhận.

Lỗi trích dẫn còn lại trả `failureCode/errorCode=SOURCE_REFERENCE_INVALID`;
cấu trúc hoặc quy tắc khác vẫn trả `INVALID_AI_OUTPUT`. Hai trường này giữ kiểu
string nullable hiện có, không đổi request/response/schema dữ liệu. Log chỉ ghi
`validation_stage` và field/index mục lỗi, không ghi nội dung nguồn, excerpt,
prompt, đáp án hay đầu ra AI. Không tự sửa trạng thái các job production đã lỗi;
sau triển khai, người dùng có thể chọn xử lý lại để tạo generation mới.

Theo dõi metrics `estude_ai_requests_total`, `estude_ai_tokens_total`, `estude_ai_request_duration_seconds` và outbox/dead-letter; không gắn tenant/student ID vào nhãn. Ledger quota và `ai_operations` giữ số liệu nội bộ. Không log prompt, PDF, đáp án hoặc response lỗi provider.

### Kiểm chứng

```bash
make check
make test-g10          # API hồi quy + production build + Chrome
```

Log test ở `/tmp/estude-g10-evidence`, không đưa vào Git. Chrome dùng tenant, PostgreSQL/Redis/S3 riêng; không sửa dữ liệu trường đang chạy. Live Gemini, production load, TLS và backup/restore cutover tiếp tục ở G13.

Tham chiếu adapter: [Gemini structured outputs](https://ai.google.dev/gemini-api/docs/structured-output), [Gemini embeddings](https://ai.google.dev/gemini-api/docs/embeddings), [pgvector](https://github.com/pgvector/pgvector). Dù provider bật JSON Schema, backend vẫn kiểm required fields, semantic answer và trích dẫn trước publication. Exact cosine được chọn do giới hạn nhỏ mỗi tài liệu; không cần HNSW toàn tenant ở quy mô G10.

## Study Coach: tương thích luồng tạo nội dung cũ

Schema gửi Gemini không áp giới hạn đếm phần tử lên các mảng. Backend vẫn kiểm schema, tối đa 12 chủ đề, 40 khái niệm, 40 quan hệ, 30 flashcard, 30 câu hỏi và 2 trích dẫn/mục trước khi lưu nguyên tử. Số lượng gợi ý theo số trang giống luồng cũ, tránh tạo nội dung dài hoặc lặp từ tài liệu ngắn. Các trích dẫn được neo lại vào đoạn văn thực tế khi model ghi sai trang/chunk; không chấp nhận trích dẫn không có trong nguồn.

Study Coach dùng ngân sách riêng 32.768 output tokens và 120 giây cho Gemini; các chức năng AI khác tiếp tục dùng giới hạn hiện tại. Worker có deadline tổng 3 phút, lease 5 phút và heartbeat theo dõi hủy tác vụ/thu hồi phiên. Quota reservation dùng cùng ngân sách mới và được giải phóng khi thất bại; retry tối đa ba lần cho lỗi tạm thời.

Tài liệu `UPLOAD_PENDING` có thể xác nhận lại nếu byte đã tải xong nhưng bước xác nhận bị gián đoạn. Nếu byte chưa tải lên, người dùng có thể xóa mục đang chờ và tải lại; không gọi AI trước khi xác nhận thành công. Lỗi thao tác không làm ẩn danh sách tài liệu. Mã lỗi cũ `AI_HTTP_400`, PDF và network được hiển thị bằng thông báo sản phẩm; lỗi mới lưu mã công khai phù hợp. Không ghi prompt, nội dung PDF hoặc API key vào log.

Kiểm chứng: unit/race của `internal/platform/ai` và `internal/modules/studycoach`, bộ `TestG10Learning` (upload → confirm → process → worker → knowledge map → flashcards/quiz/mastery, retry/cancel/quota/ownership), cùng các bài kiểm tra giao diện Study Coach. Một phép thử live bằng đoạn ADN tổng hợp đã trả HTTP 200/STOP và vượt qua chính validator backend; không dùng PDF hoặc dữ liệu học sinh. Phép thử này không thay thế kiểm chứng trên tài liệu thực tế sau triển khai.
