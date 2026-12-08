# Kiến trúc EStude SaaS

Ngày chốt: 15/10/2026. Tenant là trường/trung tâm. Dữ liệu mới hoàn toàn. Next.js giữ vai trò giao diện; toàn bộ quy tắc nghiệp vụ đích đặt trong Go.

## 1. Cấu trúc hệ thống

```mermaid
flowchart LR
    Browser[Next.js portals] --> Edge[Nginx / TLS]
    Edge --> API[Go Gin API]
    CLI[Operator CLI] --> Platform[(platform schema)]
    API --> Resolve[Tenant resolver + authentication]
    Resolve --> Modules[Application modules]
    Modules --> Tx[Tenant transaction / role]
    Tx --> Tenant[(tenant UUID schema)]
    Tx --> Outbox[(Tenant outbox)]
    Outbox --> Dispatcher[Go dispatcher]
    Dispatcher --> Redis[Redis / Asynq]
    Redis --> Worker[Go worker]
    Worker --> Tx
    Modules --> S3[Private S3-compatible storage]
    Worker --> Mail[SMTP delivery adapter]
    Scheduler[Go scheduler] --> Outbox
    Operator[SaaS admin Next.js riêng] --> Control[Control API / separate audience]
    Control --> Platform
    Control --> Requests[(Provision requests)]
    Requests --> Provisioner[Go provisioner / owner]
    Provisioner --> Platform
    Provisioner --> Tenant
    Worker --> AI[Gemini]
    API --> AI
```

Đây là modular monolith: một module Go, cùng mã domain/application và cùng bộ migration. Các process API/control/provisioner/scheduler/dispatcher/worker có vòng đời và mức scale khác nhau. Không tách thành microservices hoặc tạo database riêng cho mỗi module.

## 2. Shared database, separate schema

```text
estude_saas
├── platform
│   ├── tenants
│   ├── tenant_domains
│   ├── tenant_audits
│   ├── operators / operator_sessions / operator_audits
│   ├── plans / tenant_subscriptions / tenant_settings / quota_*
│   └── schema_migrations
├── tenant_<uuid_truong_a>
│   ├── users / refresh_sessions / permission_groups
│   ├── outbox_events / consumed_events / notifications
│   ├── private_objects / mail_deliveries / scheduler_ticks
│   ├── academic_years / terms / subjects / grade_components / school_classes
│   ├── class_teacher_assignments / class_student_enrollments / subject_teacher_assignments
│   ├── parent_student_links / parent_student_link_audits / system_parent_link_settings
│   ├── academic_audits / academic_projection_versions
│   ├── course_offerings / course_teacher_assignments / course_enrollments / course_offering_audits
│   └── các bảng LMS khi port từng module
└── tenant_<uuid_truong_b>
    └── cùng cấu trúc, dữ liệu độc lập
```

`platform` chứa control plane của SaaS. Người dùng nghiệp vụ và phiên nằm trong schema tenant, vì vậy cùng `account_name` có thể tồn tại ở nhiều trường. Một người muốn dùng hai trường sẽ có hai danh tính riêng trong giai đoạn đầu; chưa có SSO liên trường.

Tên schema do backend sinh từ UUID, không dùng trực tiếp slug trường, domain, header hoặc tên người dùng. Mọi foreign key nghiệp vụ sẽ ở trong cùng tenant schema. Không tạo quan hệ học sinh/lớp/điểm xuyên tenant.

Schema tạo namespace; ACL và role mới thực thi quyền truy cập ở DB. Một runtime login vẫn là thành phần tin cậy của ứng dụng và có quyền SET sang các tenant role được cấp. Thiết kế này ngăn truy vấn sai schema khi đã vào role, không hứa bảo vệ các tenant trước một process backend hoặc owner credential đã bị chiếm toàn quyền.

## 3. Request và connection pool

1. Nginx chuyển Host gốc; API không tin `X-Forwarded-Host` hoặc schema do client gửi.
2. Tra domain trong `platform.tenant_domains`, xác nhận tenant ACTIVE.
3. JWT bắt buộc đúng tenant ID, issuer, audience, HS256, expiry và session đang hoạt động.
4. Đọc quyền hiện tại trong tenant; module học vụ kiểm lại session/quyền, phân công/ghi danh/link phụ huynh trong transaction. Module nội dung và điểm dùng current scope + term gate khi được port.
5. Mỗi đơn vị công việc mở transaction, lấy lifecycle advisory lock shared và đọc lại trạng thái tenant.
6. `SET LOCAL ROLE tenant_<uuid>`; `set_config('search_path', 'pg_catalog, tenant_<uuid>, pg_temp', true)`.
7. Repository chỉ nhận transaction này. Commit/rollback trả role/search_path về trạng thái trước khi connection về pool.

API/worker/dispatcher là ba login khác nhau, đều `NOINHERIT`, không superuser/DDL/BYPASSRLS. Tenant role có DML trong schema mình và EXECUTE các hàm platform quota/entitlement/branding hẹp; không có DML platform trực tiếp. Dispatcher được đọc/cập nhật outbox, đọc inbox và migration metadata; không đọc users hoặc điểm. Control role chỉ truy cập platform, không có tenant role membership. Migration/provision dùng owner CLI riêng.

Không dùng `SET search_path` ở mức session trên một connection pool. Không fallback sang `public` khi bảng tenant thiếu. Tắt prepared-statement cache của GORM và chế độ implicit prepared của pgx để tránh phụ thuộc ngữ cảnh schema của truy vấn đã chuẩn bị.

Suspend/resume/upgrade dùng lifecycle lock exclusive, đồng bộ với transaction đang chạy. Các bảng `platform` luôn được gọi bằng tên đầy đủ.

Mô hình này không cần bật RLS trên mọi bảng tenant. Nếu sau này thêm bảng dùng chung có dữ liệu nghiệp vụ nhiều tenant, bảng đó cần thiết kế `tenant_id` và chính sách riêng; không mặc định coi nó đã được cách ly bởi schema.

## 4. Tenant và quản trị SaaS

Tenant admin quản lý trường mình. Quản trị SaaS có CLI và control API với audience/phiên/secret/DB role riêng; UI control plane ở G12. Không dùng JWT admin của trường. Xem [hồ sơ G01](g01/README.md) và [runbook](g01/OPERATIONS.md).

Tenant provisioning transaction:

```text
registry PROVISIONING
→ create tenant role/schema
→ apply versioned migrations
→ seed quyền
→ bootstrap admin + outbox event
→ register domains
→ audit
→ ACTIVE
```

Một bước lỗi sẽ rollback cả registry, schema, role và dữ liệu. Slug trùng bị từ chối, không tự ghi đè hay đổi mật khẩu admin cũ. API tenant-create công khai và self-service signup chưa được thêm.

Control plane G01 đã có plans, subscriptions, entitlements, quota reservations và usage. Quyền người dùng khác entitlement tenant: có quyền tạo AI chưa đồng nghĩa tenant có hạn mức AI. Chưa kết nối nhà cung cấp thanh toán hoặc giả lập đã thanh toán.

## 5. Event-driven background jobs

```text
Business write + outbox insert (một PostgreSQL transaction)
→ dispatcher SELECT ... FOR UPDATE SKIP LOCKED
→ enqueue Asynq, TaskID = tenantId:eventId
→ đánh dấu published sau enqueue
→ worker nhận {tenantId,eventId}
→ resolve lại tenant ACTIVE
→ đọc event gốc trong schema tenant
→ insert consumed_events ON CONFLICT DO NOTHING
→ side effects DB + inbox commit cùng transaction
```

Queue không mang schema, mật khẩu, JWT hay bản sao dữ liệu học sinh. Outbox là nguồn event gốc. Task payload không được quyết định handler tùy ý; worker dispatch theo event type đã đăng ký trong code.

Asynq giao việc theo cơ chế at least once. TaskID/retention hạn chế bản sao trên queue; inbox chịu trách nhiệm tránh lặp tác dụng DB, kể cả khi worker xử lý xong rồi mất kết nối trước ACK. Lỗi handler phải rollback inbox cùng side effect để lần retry có thể thực thi lại.

Dispatcher có backoff khi Redis không nhận được task. Crash sau enqueue nhưng trước commit outbox dẫn tới enqueue lại, được xử lý bằng TaskID/inbox. Khi queue retry hết, task nằm archived và được ghi DLQ; operator dùng job-list/job-replay có audit. Suspend tenant làm worker từ chối xử lý, không chuyển sang schema mặc định.

Dispatcher không quét mọi tenant mỗi giây. Khi transaction `Store.Within` ghi hoặc dời lịch outbox (`EmitFor` và các chỗ ghi trực tiếp gọi `tenancy.MarkOutbox`), API/worker/scheduler thêm tenant vào Redis set `estude:outbox:dirty` sau commit. Mỗi giây dispatcher lấy hết set đó cùng các tenant đến hạn trong sorted set `estude:outbox:due`, score là `available_at` sớm nhất của event đang chờ. Chỉ dispatcher ghi sorted set này, nên event hẹn giờ (hết giờ thi, nhắc buổi học, backoff) vẫn chạy đúng hạn. Redis chỉ giữ gợi ý; mỗi phút và khi khởi động dispatcher vẫn quét toàn bộ tenant, đồng thời cập nhật gauge pending/dead. Nếu mất tín hiệu (Redis restart, SADD lỗi, ghi outbox bằng SQL ở control/console) thì event chỉ trễ tối đa khoảng một phút, không bị mất. Nếu không đọc được Redis, dispatcher tự quay về quét toàn bộ mỗi giây.

Redis AOF không loại bỏ hoàn toàn nguy cơ mất queue sau sự cố lưu trữ. Dispatcher G01 đã reconcile published-but-unconsumed events; CLI job-replay phục hồi sau khi operator kiểm tra. Không purge event trước thời gian retention/reconciliation đã chốt.

Email/provider và gọi AI là tác dụng ngoài DB: inbox đơn thuần không tạo exactly-once cho mạng ngoài. Cần provider idempotency key hoặc state machine/lease cho từng operation. Không giữ transaction DB trong suốt cuộc gọi AI nhiều phút. SMTP G01 đã có delivery state/lease, mã hóa và xử lý ambiguous acceptance; AI provider chưa port. Kiểm email dùng TCP fixture, không dùng provider production.

## 6. Ranh giới module đích

| Module | Sở hữu nghiệp vụ | Trạng thái Go |
|---|---|---|
| Tenancy/platform | Registry, domains, lifecycle, schema migration | G01 đã nghiệm thu; CLI và control API riêng |
| Identity | Account, authentication, session, policy | G02 đã nghiệm thu accounts/OTP/RBAC/phiên; có facade đọc user và reauthorize trong transaction |
| Academic | Năm học, học kỳ, lớp, môn, phân công, ghi danh, liên kết phụ huynh | G03 đã nghiệm thu; CourseOffering pause, closure liên module tiếp tục ở G08/G09 |
| Content | Topic, lesson, resource, storage, progress | Chưa port |
| Assignments | Giao bài, recipient, nộp bài, file, chấm bài | Chưa port |
| Assessment | Question bank, exam, attempt, grading/recovery | Chưa port |
| Gradebook | Điểm nháp/công bố/chính thức, snapshot, audit | Chưa port |
| Engagement | Điểm danh, lịch, thông báo, chat | Consumer thông báo nền; còn lại chưa port |
| Learning support | Evidence, baseline, kế hoạch hỗ trợ, reassessment | Chưa port |
| Study Coach | Material/AI jobs, knowledge map, quiz, flashcard, mastery | Chưa port |
| Reporting/parent | Dashboard, liên kết phụ huynh, báo cáo | Chưa port |
| Subscription/usage | Plan/quota/metering/billing | Chưa port |

Không chia module theo mỗi table. Không cho module khác tự sửa bảng của module chủ. Cross-module use case dùng application interface; transaction chung khi cần invariant đồng bộ, domain events cho công việc chậm hoặc phản ứng sau commit.

## 7. Chuyển MongoDB sang PostgreSQL khi không giữ dữ liệu cũ

Không chạy export/import/backfill MongoDB. Dùng quy tắc nghiệp vụ và test hiện tại làm đặc tả, tạo tenant mới để nghiệm thu. Giữ NestJS và dữ liệu cũ độc lập trong thời gian port.

- ObjectId → UUID; rà soát regex, frontend fixture và API DTO trước khi chuyển màn hình.
- Quan hệ lõi → foreign key/index/unique có phạm vi trong schema tenant.
- Tiền/điểm → `numeric` hoặc số nguyên đơn vị nhỏ; tránh float làm nguồn điểm chính thức.
- Thời điểm → `timestamptz`; ngày học vụ → `date`; giữ timezone Việt Nam và end-exclusive.
- Snapshot đề, cấu hình và bằng chứng AI → JSONB có version; không biến mọi model thành một bảng JSON chung.
- Mongo missing/null → định nghĩa SQL NULL rõ ràng, không mang nguyên các điều kiện `isSet:false` sang Go.
- Vector search Atlas → thiết kế lại bằng pgvector khi port RAG; extension/index và phiên bản embedding cần migration riêng.
- S3 key, cache key, rate limit key, job key → prefix tenant UUID.

Giữ mô hình Lớp + Môn + Học kỳ trong lần port nghiệp vụ. CourseOffering đang được tài liệu cũ đánh dấu tạm dừng; nền SaaS không tự cho phép mở/cutover mô hình đó.

## 8. Deployment và quan sát

Docker Compose local dùng một PostgreSQL và Redis riêng, port không trùng các service sẵn có. API/worker/dispatcher có image chung và entrypoint riêng. Nginx profile là bản local, cần cấu hình TLS/domain thực cho production.

API đã có metrics bounded theo method/route/status, structured request logs và request ID. Cấu hình Prometheus/Grafana và CI có sẵn; chưa có dashboard vận hành queue/SLA đầy đủ hoặc tích hợp Sentry. Không đưa tenant name/user ID vào nhãn metric có cardinality lớn. Không log token/password/PDF/prompt.

Trước production cần backup/restore cả database và một schema tenant, queue archive/replay, alarm outbox lag, connection pool limits, memory/cost quota cho AI, object-storage tenant isolation và acceptance các luồng LMS đã port.

## Tài liệu nền

- PostgreSQL [schemas và privileges](https://www.postgresql.org/docs/current/ddl-schemas.html).
- PostgreSQL [SET LOCAL](https://www.postgresql.org/docs/current/sql-set.html): trạng thái chỉ tồn tại tới cuối transaction.
- GORM [transactions](https://gorm.io/docs/transactions.html).
- Asynq [delivery/retry và task queue](https://github.com/hibiken/asynq).

## G04: content owner

Module `content` sở hữu taxonomy Topic, ClassTopic/Lesson/LessonResource và material metadata/placements. [Contract và vận hành](g04/OPERATIONS.md) chốt current-scope facade của academic và thứ tự tenant → identity → academic → content. API không truy vấn repository module khác. Storage purpose CONTENT chỉ được cấp URL qua content facade, recheck quyền ở claim/settlement và giữ sealed bytes. Outbox/inbox invalidation là bền vững; raw access snapshot có source/requirement revision không đồng nghĩa completion. G05/G07 phải đăng ký đồng bộ ActivityGuards trước source writes; G08/G10 sở hữu completion và pipeline chunks.

## G05: Assignment và grade core

Module assignments gọi gradebook transaction ports cùng transaction nguồn; [ranh giới/vận hành](g05/OPERATIONS.md) mô tả recipient interval, privacy history, deadline server, sealed submission files và lock order. Thiếu cấu hình Gradebook giữ pending, không tạo official mapping. Content ActivityGuard và academic ClosureValidator đăng ký trước source writes. Notification theo frozen recipients trong transaction; outbox/inbox chỉ invalidation, không chấm điểm lại. G08 sở hữu official mapping/completion; G07 bổ sung exam source snapshot.

## G06: Ngân hàng câu hỏi

Module questionbank sở hữu manual Question, QuestionFolder, audit và versioned append-only QuestionSnapshot. [Contract](g06/API.md) và [port G07/vận hành](g06/OPERATIONS.md) quy định scope từng owner, academic/content ports, khóa nguyên khối bulk/tree, private QUESTION storage và snapshot giữ ảnh. G07 lưu snapshot khi công bố đề và whitelist DTO học sinh; G10 thêm AI provenance. Worker maintenance dọn ảnh upload chưa attach quá 24h, giữ ảnh có snapshot. Không có route snapshot public hoặc queue event không có consumer.

## G07: Bài thi và công bố kết quả

Module `exams` sở hữu definition/recipient/attempt, teacher defaults, publication/audit/scoring versions và các ca khôi phục. [Contract](g07/API.md) và [vận hành](g07/OPERATIONS.md) quy định thứ tự tenant → current identity → academic → content exclusive → question bank khi tạo snapshot; gradebook/notification ports ghi cùng transaction. Lượt bắt đầu dùng snapshot đã phát hành, không đọc bank hiện tại. Projection học sinh whitelist, chỉ cấp ảnh sau kiểm quyền exam/attempt; PIN/hash/correct key không đi vào danh sách đề hoặc lượt đang làm.

HTTP submit và worker expiration dùng cùng finalize có row lock; academic/content gate chặn thay đổi scope/đóng nguồn xen giữa. Outbox hết giờ và sweep 30 giây đi queue critical, dispatcher reconcile/DLQ/replay chọn cùng queue. Bằng chứng server-issued attempt cho phép tiếp tục lượt còn hạn sau rời lớp, không cấp lượt mới hoặc bỏ qua học kỳ khóa.

Điểm nháp và điểm công bố tách biệt. Publication append-only có sequence PostgreSQL tăng dần, giữ score/questions/feedback tại thời điểm trả. Chấm lại hoặc xử lý câu lỗi có phiên bản/audit, không ghi đè bản đã trả. Makeup dùng audience riêng, cùng source item gốc và policy HIGHEST_FINALIZED theo tỷ lệ điểm; cấu hình official slot và aggregate completion tiếp tục G08. Thống kê lớp deterministic không gọi AI. Thông báo thay đổi đề dùng frozen audience và active parent link; realtime/delivery UI đầy đủ G09.

## G09 — Engagement

Attendance sở hữu session/recipient/record/audit; calendar gọi các projection port của content, assignments, exams và attendance. Gate học vụ dùng chung tới commit, cộng khóa session để phiên bản, dấu và lịch sử mở lại được đọc đồng nhất. AcademicCalendarState được tăng revision cùng giao dịch học vụ. Notifications giữ notification_id chung và readAt riêng trong hàng recipient để tương thích consumer trước G09.

Class chat dùng JSON WebSocket tại `/api/v1/class-chat/ws`, xác thực frame đầu và kiểm lại phiên/portal/quyền/thành viên khi đọc/gửi/cấp URL. DB là nguồn lịch sử và delivery tăng dần, advisory lock theo room giữ thứ tự commit cho cursor. Client join rồi merge REST history theo UUID; retry có payload digest. Không giữ connection DB trong lúc chờ/ghi socket. Tệp CHAT qua quota, kiểm bytes và seal trước khi bind; generic download không truy cập được. Polling delivery 1 giây/kết nối cần được đo tải ở G13. Chi tiết [G09](g09/README.md#api).

Frontend chỉ có một backend Go với API mặc định `/api/v1`; không dùng `NEXT_PUBLIC_BACKEND` để chọn giao thức hay dữ liệu. Chat dùng WebSocket Go trực tiếp, không phụ thuộc Socket.IO. Cấu hình `estude-frontend/lib/features.ts` phản ánh rollout: AI questions, class analysis và Study Coach ở G10; phân tích bài thi học sinh/hỗ trợ học tập đã mở ở G11, độc lập với quyền truy cập hiện hành của người dùng.


## G10 — AI và học thử

`ailearning` sở hữu câu sinh/draft/settings/AI operation, dùng port Content để lấy PDF riêng và port Question Bank để duyệt atomic. `studycoach` sở hữu bundle bất biến, activity event, review schedule, mastery, quiz attempt và insight. Thành phần map/topic/concept/relation/card/question nằm trong snapshot JSON được validate đầy đủ và định danh UUID ổn định theo generation; FK activity trỏ bundle. `exams.AISnapshotTx` là nguồn thống kê duy nhất cho phân tích lớp/list, loại bỏ student PII trước khi gửi provider.

pgvector extension đặt trong schema `extensions`; vectors nằm riêng trong từng tenant schema. Truy vấn exact cosine bị giới hạn owner/material/source hash/model/dimension/index version và tối đa 128 chunks/document. Không dùng một vector index chia sẻ cross-tenant. `SET LOCAL ROLE`/search_path vẫn là biên DB, không tin schema từ client.

Quota reserve/capture/release qua SECURITY DEFINER theo tenant role; AI settlement trả phần dự phòng. Transactions ngắn bao quanh source snapshot/claim và publication. Provider/PDF/S3 chạy ngoài transaction. Lease/fingerprint/token kiểm lại lúc công bố; heartbeat chỉ gia hạn lease còn sống. Outbox/inbox và exact event hashes chống duplicate bundle/score/mastery. Điểm học thử độc lập gradebook/official marks.

## G11 — Evidence và can thiệp

Module `learning` sở hữu immutable assessment evidence, analysis/review versions, practice snapshots/active pointer, plans/tasks/progress/history, reassessment, support threads và subject-support cache/reminders. Nguồn Exams, Content, Academic, Identity, Gradebook và Storage đi qua transaction ports; không đọc MongoDB hay gọi runtime NestJS. Thứ tự khóa tenant → identity → academic → content → learning; AI giữ content → AI → learning ở guard, không có transaction xuyên IO provider/PDF dài.

Analysis chỉ unique cho attempt khác NULL; evidence/analysis versions/review history/messages/audits append-only. Practice đã nộp được DB trigger bảo vệ. Hints là điều kiện hỗ trợ riêng; không làm tăng bằng chứng tự làm. Plan và review dùng optimistic version, mốc trong plan không đổi theo lựa chọn baseline về sau. Reassessment dùng câu mới, scope/grading version/mẫu tối thiểu và quyết định giáo viên trước khi tính cải thiện.

Cache kiểm current input/permission; refresh và nhắc 18:00 đi qua outbox/Asynq. Reminder claim+notification cùng transaction, unique học sinh/ngày trong schema tenant. Scheduled service actor kiểm tài khoản và quyền hiện tại qua Identity port, không giả web session. Source release và enrollment/assignment được kiểm lại trước hoạt động/push. Xem [contract/vận hành G11](g11/README.md#van-hanh).


## G12 — Báo cáo và quản trị vận hành

Module `reporting` chỉ orchestration qua public transaction ports; Gradebook vẫn sở hữu điểm công bố, Exams sở hữu recipient/window/attempt metadata, Academic sở hữu scope/link, Attendance sở hữu trạng thái chốt, Progress sở hữu quy tắc hoàn thành. Aggregation trong cùng tenant transaction và gate, không có warehouse riêng hoặc SQL quét nhiều schema. Policy theo tenant dùng revision và audit. Giáo viên bị giới hạn current membership/assignment; parent nhận PII tối thiểu và kiểm live link cả khi đọc notification cũ/mark-read.

Control006 cung cấp SECURITY DEFINER metadata/dead-job lock/reset hẹp. `estude_control` không có quyền tenant schema; independent live operator session, registry-derived schema, tenant lifecycle lock, row/CAS/inbox/Redis guards và hai audit bao quanh replay. Worker tiếp tục kiểm source/rights/quota. Tenant015 thêm reporting policy và student-scoped notification metadata. Root frontend TenantProvider lấy host-owned metadata, cung cấp tên/màu an toàn cho mọi route, không giữ browser storage chéo tenant. Xem [G12](g12/README.md#van-hanh).
