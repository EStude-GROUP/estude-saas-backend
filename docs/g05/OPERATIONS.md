# Vận hành G05

```bash
cd estude-backend-go
make check
make test-g05
make verify-g05
make build
```

`test-g05` build frontend Go production và chạy PostgreSQL/Redis/private S3/Chrome cô lập, hồi quy G00–G04. Chạy API riêng bằng `ESTUDE_G05_API_ONLY=1 make test-g05`; chọn nhóm chẩn đoán thêm `ESTUDE_TEST_RUN=TestG05Assignments`. `ESTUDE_G05_SKIP_BUILD=1` chỉ dùng khi FE Go đã build thành công, không bỏ build ở nghiệm thu sạch.

Nâng database đang G04 bằng binary mới sau khi export owner `MIGRATION_DATABASE_URL` theo `.env.example`:

```bash
make migrate
make up control-up
```

Tenant migration 006 áp dụng additive, không sửa các migration cũ hoặc import Mongo. Cần nâng đồng bộ API/worker/dispatcher/scheduler/control/provisioner vì schema checksum fail closed khi binary khác phiên bản. Không xóa volume. Frontend vẫn `npm run dev:saas` tại các host tenant cổng 8091; không đổi API_URL, tài khoản hay source SaaS admin.

S3 dùng cấu hình STORAGE_* của G04; bucket private và CORS origin tenant. File được reserve quota cùng transaction record, staging signed PUT 10 phút, confirm tính hash/kiểm bytes/seal vào key server-only. Generic storage chặn purpose ASSIGNMENT; chỉ assignment facade cấp URL attachment 60 giây sau scope checks và private exposure check. Signed URL đã cấp tồn tại tới expiry. Không lưu raw object key trong response. Không cấu hình storage thì upload/access trả 503, bài văn bản vẫn dùng được.

Worker maintenance retire tối đa 25 file chưa gắn submission quá 24 giờ/lượt, đánh dấu metadata retired trước khi storage cleanup reclaim quota/xóa bytes. Submit kiểm sealed object còn READY, do đó không gắn được file đang thu hồi. Pending/lease orphan dùng cleanup G01. File đã gắn submission giữ bytes/history, không reclaim bằng delete bài/miễn bài. Giới hạn upload 4 confirm/process, 10 MiB/file; không tuyên bố có antivirus hay retention production đầy đủ.

## Giao dịch và các module

Thứ tự tenant lifecycle → identity current authorization → academic shared gate → content shared/exclusive gate → assignment/recipient/submission → grade item/student grade → audit/outbox. G05 chủ động dùng content tenant gate để serialize source commands và tránh race với archive/term close/reassign; đây là lựa chọn ban đầu, G13 cần đo tải trước khi giảm mức khóa. External S3 I/O không giữ database transaction; cả claim, storage settlement và metadata promotion đều reauthorize/recheck deadline. GORM Save không nhận DTO trực tiếp; UUID, ownership, revision và clock nằm server.

Academic ports `AssignmentContextTx`, `AssignmentRosterTx`, `AssignmentEnrollmentTx` trả scope/projection; content cung cấp history/current lesson authorization. `ActivityGuard` được đăng ký trước routes với ARCHIVE/DELETE/SHOW; `ClosureValidator` chặn chốt/khóa term khi còn unreturned submission hoặc draft StudentGrade. G07 phải thêm exam validator riêng, G08 hoàn thiện settlement/checklist/official policy. History teacher vẫn cần subject assignment hiện hành dù parent archived/inactive.

Gradebook `EnsureSourceTx` có stable sourceKey `ASSIGNMENT:<uuid>`/`EXAM:<uuid>`, không nhận source từ HTTP; caller owner cung cấp scope/attempt đã xác minh trong cùng transaction. `SetSourceTx` ghi draft hoặc published snapshot/audit đồng bộ. Không tự tạo Gradebook khi thiếu cấu hình. `ReconcileConfiguredBookTx` nối pending items khi owner G08 đã xác thực cấu hình và giữ source gates; không tự tạo official mapping hoặc sửa điểm. G07 phải cấp exam snapshots hợp lệ, không gọi repository assignment từ gradebook. Numeric giữ 6 chữ số thập phân; normalize dùng rational decimal để tránh lỗi làm tròn ở nửa cent.

`CompletionEvidenceTx` bàn giao raw submission/returned/excused/threshold/revision cho G08. Không tự đánh dấu hoàn thành hoặc cập nhật aggregate progress ở G05. G08 phải kiểm current visibility/recipient và requirement revision trước áp chính sách.

Publish ghi notification hướng đích theo recipient snapshot một lần; return ghi thông báo lịch sử cùng transaction điểm/audit. Notification module giữ primitive insert, không resolve roster lại. Event `assignments.changed.v1` và `assignments.submission-returned.v1` → `assignments.projection.v1` chỉ durable invalidation; inbox/effect nguyên tử, không chấm lại từ queue. G09 thêm feed/realtime/mail nghiệp vụ, G08 thêm progress consumer với kiểm source revision. Không gọi provider thật trong test.

`grade_record_audits` append-only theo runtime grants, FK giữ nguồn. Recipient/attempt/file/item/grade không hard-delete bằng tenant runtime. Trigger chặn sửa nội dung/thời gian/maxScore/idempotency của attempt và context đã công bố. Học kỳ LOCKED từ chối command mới, retry trả kết quả của attempt cũ không tạo write.

Hồ sơ G00–G04 giữ nguyên snapshot lịch sử. Verifier cũ có thể báo source drift khi code được nâng phase sau; không ghi lại hồ sơ cũ để làm mất dấu thay đổi.
