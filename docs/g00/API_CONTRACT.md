# Contract API đích — G00

Chốt ngày 15/10/2026. Đây là đặc tả cho các giai đoạn port Go, chưa chứng minh Go đã phục vụ các nghiệp vụ. [OpenAPI](openapi.target.json) mô tả đủ 339 operation; [matrix JSON](api-contract-matrix.json) liên kết DTO/response/permission/caller/phase đến source; [bảng đọc nhanh](API_MATRIX.md). DTO lấy từ TypeScript checker gồm kế thừa; response lấy từ kiểu của biểu thức `data` thực tế để tránh mất kiểu do controller khai báo `unknown`.

## Quy tắc chung và thứ tự áp dụng

Mỗi request đi qua host registry → trạng thái tenant → token/session → first-login setup → quyền ANY của operation → scope/ownership/academic state → validation nghiệp vụ → transaction. Public auth vẫn thuộc tenant đã resolve. Tenant ID trong body/header do client gửi không thay thế host registry. Platform admin dùng audience/session/credential riêng; không được dùng token platform để tự vào schema trường.

`x-permissions-any` là điều kiện tối thiểu của endpoint, không thay thế ownership hoặc kiểm tra lịch sử ghi danh. Auth self-service không có permission key vẫn yêu cầu session hợp lệ. Frontend chỉ ẩn/hiện và kiểm tra nhập liệu; Go là nơi quyết định mọi điều kiện ghi và tính điểm. Đối tượng ngoài scope trả `RESOURCE_UNAVAILABLE`/404 để không tiết lộ sự tồn tại; thiếu quyền với chức năng đã biết trả 403. Thứ tự lỗi ổn định: không chạy lookup tài nguyên trước kiểm tra tenant/auth.

Giữ `/api/v1` và tên field, cấu trúc data của từng operation. POST mặc định 201, những handler `@HttpCode` giữ mã riêng. Download trả binary với Content-Type thực, Content-Disposition tên file an toàn; không bọc JSON. OpenAPI dùng `application/octet-stream` làm media type chung cho download, implementation phải trả đúng XLSX/PDF/image đã kiểm tra. GET không được gây side effect chấm thi bí mật ngoài application policy đã ghi nhận.

Success JSON: `{success:true,message,data,timestamp}`. Timestamp UTC ISO 8601; message để hiển thị, client không phân nhánh theo tiếng Việt. Error JSON: `{success:false,statusCode,message,errors:[],path,timestamp,requestId,code}`. Giữ field lỗi cũ, thêm requestId và code ổn định. Không xuất stack, SQL, bucket key, OTP/hash/password hoặc provider credentials. Các response lỗi trong OpenAPI là tập lỗi nền có thể áp dụng, không có nghĩa endpoint nào cũng phát đủ mọi mã.

| HTTP | code | Tình huống |
|---|---|---|
| 400 | VALIDATION_FAILED | Body/query/path sai kiểu, điều kiện nghiệp vụ nhập liệu không hợp lệ |
| 401 | AUTH_REQUIRED | Token hết hạn, session thu hồi, sai tenant/portal |
| 403 | FORBIDDEN | Thiếu quyền, chưa setup, học kỳ khóa hoặc feature bị vô hiệu hóa |
| 404 | RESOURCE_UNAVAILABLE | Tenant/tài nguyên không khả dụng trong scope hiện tại |
| 409 | REVISION_CONFLICT | Revision cũ, race hoặc idempotency key dùng lại với payload khác |
| 413 / 429 | PAYLOAD_TOO_LARGE / RATE_LIMITED | File/body quá lớn hoặc vượt rate limit |
| 500 / 503 | INTERNAL_ERROR / DEPENDENCY_UNAVAILABLE | Lỗi hệ thống hoặc dependency chưa sẵn sàng |

Một số service cũ dùng 400/403 cho revision conflict; đích chuẩn hóa 409 và sửa client cùng phase. Không đổi status tự phát ngoài danh sách khác biệt trong [quyết định migration](#migration-decisions).

## ID, null, truy vấn, ngày giờ

Entity ID chuyển từ ObjectId sang UUID dạng canonical lowercase; `portal` là `admin|teacher|student|parent`; `:phase` của reassessment là chuỗi nghiệp vụ được service kiểm tra, không phải UUID. Snapshot question/option ID, slotKey, sourceKey, clientEventId, version/hash và singleton calendar key là chuỗi opaque. Không regex UUID lên mọi field có chữ `id`. ID của task/job là UUID; idempotency key là chuỗi opaque có giới hạn của DTO tương ứng.

Field thiếu và explicit null có nghĩa khác nhau. PATCH: thiếu giữ nguyên; null chỉ xóa nếu contract field cho phép. `IsOptional` của class-validator chấp nhận null; Go phải kiểm tra lại invariant sau merge, không coi nullable trong DTO là quyền làm mất field bắt buộc của aggregate. `ValidateIf`, `Matches`, `Type`, validators tùy chỉnh và các `x-validation-decorators` giữ nguyên trong contract để port semantic validation. Không bỏ qua chỉ vì JSON Schema không diễn tả hết được.

Giữ query phân trang, cấu trúc `{items,total,page,limit,...}` hoặc dạng riêng của từng endpoint đúng schema; không gom tất cả thành một pagination mới. Query number/bool truyền dạng text trên URL và được parse nghiêm ngặt; không hiểu `"false"` thành true. Giữ default/min/max của DTO và source initializer. `keyword/search` chuẩn hóa tiếng Việt theo helper nguồn, sort chỉ từ allowlist; thêm ID làm tie-breaker khi source thiếu để trang ổn định. Không nội suy column/sort từ input vào SQL. Export dùng cùng scope/filter với list; không áp pagination UI lên toàn bộ export.

Thời điểm dùng RFC3339 UTC; lịch nghiệp vụ dùng `Asia/Ho_Chi_Minh`. `birthday`, `issueDate`, `joinDate`, `sessionDate` là ngày địa phương, API giữ dạng string được adapter chuẩn hóa, không lệch ngày khi đổi timezone. Năm/học kỳ mới dùng boundary mode `LOCAL_DATE_EXCLUSIVE`: khoảng `[start,end)`, ngày kết thúc chọn trên UI phải được chuyển thành biên sau ngày đó. Không copy quy tắc inclusive của bản cũ sang timestamp rồi cộng một mili giây. Các fixture thời gian được đóng băng; worker không tin đồng hồ của client.

Điểm API vẫn là JSON number hữu hạn trong miền `numeric(18,6)`, Go đọc/ghi decimal, tối đa 6 chữ số thập phân; làm tròn half-away-from-zero tại biên ghi và khi quy tắc học vụ yêu cầu, không làm tròn từng bước tính trung bình. Điểm 0 là đã có điểm, null là chưa chấm/không áp dụng; không chuyển bằng `value || null`. Công thức và số chữ số hiển thị giữ theo policy/version của học vụ. Chỉ tỷ lệ/thuật toán AI dùng floating point khi phù hợp.

## File, đăng nhập, jobs

Upload phải đúng flow endpoint (multipart hoặc request upload → upload → confirm). Confirm xác minh tenant prefix, owner, MIME từ nội dung, size, checksum và trạng thái trước seal; URL do client gửi không trở thành file đã sở hữu. Download/preview cấp URL ký ngắn hạn sau kiểm tra session + scope ở thời điểm truy cập. URL đã cấp có thể dùng đến khi hết TTL; parent unlink không thể thu hồi byte đã tải, nên dữ liệu nhạy cảm dùng proxy kiểm quyền mỗi request và TTL ngắn. Không trả credential/hash. Avatar URL và linkUrl công khai có policy URL riêng, không được SSRF từ arbitrary URL.

Refresh cookie HttpOnly, Secure trong production, host-only và path đúng portal; SameSite/CORS theo topology đã đăng ký. Access token gồm tenant/session/audience; refresh opaque chỉ lưu SHA-256 hash, xoay nguyên tử và giữ retired hash để phát hiện reuse. G02 phải có single-flight giữa các browser tab (Web Locks + BroadcastChannel hoặc adapter tương đương) và retry bounded; không nới reuse detection bằng cách trả lại refresh token cũ. OTP expiry/attempt/send-limit/consume-once kiểm tra trong Go; self-register học sinh tiếp tục 403. Student chưa setup chỉ truy cập các auth self-service cho phép trong guard nguồn.

Jobs trả trạng thái domain đã có (`PENDING/PROCESSING/COMPLETED/FAILED/CANCELLED` ở AI); không coi HTTP 2xx là provider đã xong. Persist job trước khi enqueue qua outbox. API read/poll có ownership, errorCode/retryable và version; không lộ payload nội bộ. Worker claim/fence theo lease token + input version, không giữ DB transaction khi gọi AI/S3/email. Bị hủy hoặc input cũ không được ghi kết quả. Quota reserve/capture/release có idempotency riêng, provider side effect cần recovery policy riêng.

## Quy tắc ngoài kiểu dữ liệu

[call-graph.json](call-graph.json) ghi transitive calls, semantic checks, database operation và exception xuất phát từ từng controller và lifecycle hook. Đây là bản đồ hỗ trợ port, không chứng minh dynamic dispatch/provider đã được phân tích tự động đầy đủ. Các invariant authoritative được khóa trong [MODULE_BOUNDARIES](MODULE_BOUNDARIES.md) và [ACCEPTANCE](ACCEPTANCE.md); khi gặp helper mới trong phase phải mở rộng đặc tả trước acceptance.

- Quyền hiện hành + scope theo phân công/ghi danh; lịch sử lấy interval/snapshot, không suy từ roster hiện tại.
- Học kỳ khóa chặn mọi đường ghi có tác động học vụ, kể cả import, timer, worker, regrade và publish; read lịch sử vẫn được phép theo scope.
- Snapshot đề/lượt làm/bài giao/kết quả công bố bất biến; thay ngân hàng câu hỏi không đổi bài đang làm.
- Gradebook upsert cùng transaction với source finalize/return và audit; event chỉ thông báo và cập nhật projection sau commit.
- Parent bị unlink mất truy cập read mới, push và realtime; không xóa dữ liệu con hoặc lịch sử link.
- CourseOffering giữ PAUSED với readiness gates, không chuyển context LMS từ class/subject sang course khi chưa có yêu cầu riêng. Study Coach insights flag mặc định tắt.

## Realtime

Nguồn hiện dùng Socket.IO namespace `/class-chat`, không tương thích trực tiếp với WebSocket chuẩn. G09 chốt chuyển Go sang WebSocket JSON và sửa client trong cùng phase, qua endpoint mới `/api/v1/class-chat/ws`; không nối socket.io-client vào WebSocket server. Handshake kiểm Host/Origin, gửi frame `auth` đầu tiên chứa accessToken trong 5 giây, đóng 4401 nếu sai/hết hạn; token không đặt trên URL/log. Recheck tenant/session/permission và participant khi join/send/broadcast; disconnect khi tenant suspend, revoke hoặc token hết hạn.

Frame: `{version:1,id,event,data}`; id là correlation string của command. Client gửi `class:join {classId}`, `class:leave {classId}`, `class:message {classId,content,attachmentIds?,clientMessageId}`. Server ACK `{version:1,id,event:"ack",data:{ok:true,...}}` hoặc `{ok:false,code,message}`; broadcast event `class:message`; lỗi phiên `chat:error`. Lưu message + dedupe `(senderId,clientMessageId)` + outbox trong một transaction; frame trùng trả message cũ. Room logic là `(tenantId,classId)`, không chỉ class ID. Giới hạn nguồn 60 command/phút/socket phải được bổ sung giới hạn tenant/user để reconnect không né được. REST history là đường catch-up sau reconnect; không hứa exactly-once delivery. Client timeout hiện 15 giây, retry phải giữ clientMessageId. Fixture chat được liệt kê ở G09.

Chuẩn tham chiếu: [OpenAPI 3.0.3](https://spec.openapis.org/oas/v3.0.3.html). Dùng `npm ci --prefix scripts/g00/tooling --ignore-scripts` rồi `node scripts/g00/verify.cjs` để kiểm contract.

<a id="migration-decisions"></a>

## Quyết định migration

| ID | Nguồn/hiện trạng | Quyết định đích | Owner |
|---|---|---|---|
| D01 | ObjectId ở entity API và client validators | UUID; giữ snapshot option/question/clientEventId opaque; sửa client cùng phase | Mọi phase |
| D02 | Error envelope Go hiện thiếu statusCode/path/code nhất quán với nguồn | Contract lỗi giữ field cũ + requestId/code; conflict chuẩn hóa 409 | G01/G02 |
| D03 | Session foundation xoay token nhưng chưa có giải pháp nhiều tab đầy đủ | Single-flight refresh giữa tab, giữ reuse detection; không double-send gây revoke giả | G02 |
| D04 | Dynamic permissions có tài liệu cross-role, UI RoleGate và test vẫn ràng portal role | Giữ portal role ở G02; permission ANY + scope không đồng nghĩa quyền vào portal khác | G02/G12 |
| D05 | `/student/calendar` thiếu route permission mapping nên deny-all | Bổ sung mapping đúng permission; test granted/denied | G09 |
| D06 | Socket.IO nguồn | Chuyển WebSocket JSON + sửa client cùng phase; REST catch-up/correlation/dedupe | G09 |
| D07 | Dates/numeric/Mongo nullable unique khác PostgreSQL | Explicit date boundary, fixed decimal, zero/null, NULLS NOT DISTINCT, partial uniqueness | G03/G07/G08/G11 |
| D08 | PermissionConfiguration.policy JSON | Chuẩn hóa policy groups/assignments/revision/audit, giữ explicit-empty | G02 |
| D09 | Notification foundation một người nhận, source fan-out recipients | Notification + recipients, consumer/dedupe migration riêng | G09 |
| D10 | Readiness chưa kiểm schema version, trusted proxy/IP và replay/reconcile chưa đủ | Hoàn thiện gate/allowlist proxy CIDR/queue operations | G01 |
| D11 | CourseOffering tạm dừng, student signup tắt, insights có flag | Giữ ba trạng thái, không tự bật hoặc bỏ endpoint | G02/G03/G10 |
| D12 | Source roster current và soft-delete có thể mất interval rõ ràng | Bổ sung enrollment/teacher assignment intervals, giữ source recipient snapshot/history | G03 |
| D13 | PostgreSQL core chưa có vector extension, source embedding array | G10 chốt provider/dimension/metric và migration pgvector; G00 chỉ bảo toàn data shape | G10 |

D01–D13 là quyết định kỹ thuật và backlog để triển khai, không có mục nào chứng minh đã sửa runtime trong G00. Phát hiện lệch mới trong từng phase phải bổ sung decision và test; không tự coi bug cũ là nghiệp vụ cần tái tạo.
