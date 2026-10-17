# Thiết kế dữ liệu PostgreSQL — G00

Chốt một database, metadata SaaS ở `platform`, dữ liệu mỗi trường ở `tenant_<UUID bỏ dấu gạch>`. [MODEL_MATRIX](MODEL_MATRIX.md) gán đủ 92 model vào 11 module. [data-model.json](data-model.json) mô tả 1.167 field, kiểu/null/default/enum/ref, unique và index. [schema.target.sql](schema.target.sql) là DDL thiết kế cho tenant mới, **chưa được đăng ký vào runtime migration**. Không chạy file này lên tenant đang hoạt động.

DDL đích có 103 table: 91 table theo model cũ, PermissionConfiguration tách thành 6 bảng và 6 bảng hỗ trợ token history, interval, junction, outbox/inbox. Đây không phải ràng buộc phải giữ số table khi triển khai. Mỗi phase tạo migration additive/checksum riêng dựa trên thiết kế và baseline thực tế; không sửa migration `001_identity_events.sql` đã áp dụng. PostgreSQL test tạm xác minh toàn bộ DDL, không kết nối MongoDB.

## Isolation và quyền sở hữu

Platform sở hữu tenant registry/domains/lifecycle, schema version, plans/subscriptions/entitlements và quota ledger; identity của SaaS operator tách identity trường. API/worker/dispatcher là login NOINHERIT, mỗi tenant có role NOLOGIN. Resolver tra registry; một transaction dùng `SET LOCAL ROLE`, `search_path=pg_catalog,tenant_schema,pg_temp`, kiểm lifecycle/version và giữ shared lifecycle lock. Tất cả repository nhận tenant transaction context; không gọi DB global hoặc GORM AutoMigrate trong request. Tenant role không có quyền sửa platform. Schema không tự bảo vệ nếu runtime có quyền chọn tất cả role: resolver, service boundary và test hai tenant vẫn bắt buộc.

Mọi FK trong DDL trỏ vào cùng schema, không có FK giữa hai trường. UUID giống nhau ở hai schema là hợp lệ; chỉ account_name unique trong schema, email không mặc định unique vì nhiều tài khoản nguồn có thể dùng chung email. Object storage/cache/job keys cần tenant namespace riêng; schema isolation không bảo vệ chúng.

## Ánh xạ quan hệ

Dùng UUID cho entity/ref; calendar singleton giữ text, clientEventId/optionId/slotKey là opaque text. ID sinh bởi Go và bind parameter, không lấy tên schema từ input người dùng. `ExamClassAnalysis.id` cũng là FK `Exam.id`, không tạo identity thứ hai. `AiQuestionDraft` dùng `teacher_id` làm PK/FK. `Lesson.topicId` và material topic liên kết **ClassTopic**, còn `KnowledgeConcept.topicId` liên kết KnowledgeTopic; không suy FK chỉ theo tên field.

Ưu tiên quan hệ khai báo trong Prisma rồi explicit overrides. Ref thiếu quan hệ Prisma được bổ sung theo use case. Default ON DELETE NO ACTION; xóa mềm hoặc archive đối tượng có bài/điểm/attendance/history. Không cascade xóa lịch sử học tập. Những bảng hỗ trợ ephemeral có retention job riêng. FK deferrable phục vụ cập nhật aggregate có vòng tham chiếu (practice set ↔ active attempt); chỉ defer đúng constraint trong transaction cần thiết.

`GradeItem.sourceId`, StudentGrade source attempt, AssessmentEvidence source attempt, TaskProgress source attempt và Recommendation target là ref có discriminator, không gắn một FK sai vào một table. Application facade xác nhận source kind, UUID, student, class/subject/term và version trong transaction; xem typed source contract. JSONB không được thay thế FK của các entity cốt lõi.

Question.conceptIds chuyển sang `question_concepts(question_id,concept_id)` có FK; array cũ trong DDL thể hiện projection tương thích, không làm nguồn ghi thứ hai. Khi tạo migration thật, có thể bỏ cột projection và dựng array trong query. LearningPlan.cohortId là UUID nhóm cùng teacher/exam/scope, không phải model độc lập; kiểm scope đồng nhất và immutable trên application boundary.

## Null, số, enum và JSONB

Enum Prisma được map thành text + CHECK đủ 52 tập giá trị; tránh tạo PostgreSQL enum cho trạng thái thường xuyên thay đổi. String status không có enum nguồn phải qua state machine trong application; không nhận status tùy ý từ payload. Tài liệu JSON dùng `payload_schema_version > 0` ở row cùng version/hash/revision cụ thể của aggregate; tất cả cột JSON vẫn có map tới field nguồn.

Điểm/rawScore/maxScore/defaultPoints/returnedScore/points/weight dùng numeric(18,6), validate hữu hạn và miền hợp lệ trong Go. Ratios, mastery alpha/beta/easeFactor, embeddings dùng floating point theo thuật toán nguồn, không dùng chúng cho official score. PostgreSQL numeric không thay thế validation NaN và giới hạn nghiệp vụ. NULL giữ nghĩa chưa có/không áp dụng; điểm 0 không bị bỏ qua. Published value/sourceAttemptId/comment là snapshot riêng với draft và chỉ đổi qua publish command có audit.

JSONB dành cho snapshots questions/answers/grade policies/requirement/AI output/usage/metadata, không nhét toàn bộ aggregate quan hệ vào JSON. Payload validate bằng schema version trước lưu; snapshot công bố append/version mới, không update-in-place theo nội dung đang sửa. Trong JSONB, JSON null khác SQL NULL; cột optional không có payload dùng SQL NULL, giá trị field nullable trong payload mới dùng JSON null. `Prisma.DbNull/JsonNull` phải được chuyển có chủ đích tại adapter port.

## Ngày, lịch sử và concurrency

Ngày sinh/cấp giấy/tham gia và ngày attendance là date. Các hoạt động xảy ra tại thời điểm cụ thể dùng timestamptz UTC. Academic starts/ends là instant của ngày địa phương với boundary mode rõ; fresh data dùng LOCAL_DATE_EXCLUSIVE. Không tự set endsAt thành cuối ngày bằng timezone máy chủ.

Roster hiện hành vẫn có unique class/student; `class_enrollment_intervals` lưu từng lần vào/rời lớp, `teacher_assignment_intervals` lưu scope phân công theo khoảng thời gian. Mỗi scope chỉ một interval mở; application dùng khóa scope khi ghi để ngăn khoảng lịch sử chồng nhau, cả khi interval đã đóng. Recipient/enrollment snapshot + assignedAt nối interval lịch sử, không đọc `isActive` hiện tại để xóa quyền xem bài đã nộp. Rời lớp chặn nhận nội dung/giao tiếp mới theo policy; lịch sử bài/điểm vẫn giữ.

Lưu revision nguyên tử: `UPDATE ... WHERE revision=expected`, 0 row trả conflict. Các thay đổi multirow dùng transaction + row/advisory lock theo thứ tự trong MODULE_BOUNDARIES. Audit/history append-only, actor + thời điểm + reason + before/after/version. Quyền DB cho runtime và migration triển khai phải chặn sửa/xóa các history table ngoài retention đặc biệt đã phê duyệt. DDL thiết kế chưa phải GRANT policy runtime.

PermissionConfiguration chuẩn hóa policy_state/groups/group_permissions/user_permission_assignments/user_permission_groups/audits. Không có assignment nghĩa default; có assignment nhưng 0 group nghĩa explicitly empty. Revision kiểm ở policy_state; chống mất quyền admin cuối cùng trong cùng transaction. RefreshSession `refreshTokenHash` map vào `token_hash`, thêm portal,last_used_at,retired_refresh_tokens; không lưu hai hash column đồng nghĩa.

## Index và truy vấn

Index gồm @@unique/@unique/@@index nguồn, FK lookup và 99 khai báo index manual của Study Coach/evidence/intervention. `data-model.json.sourceIndexManifests` giữ nguyên key, partial predicate và provenance. MongoDB full unique StudyAnalysis.attemptId được thay bằng unique WHERE attempt_id IS NOT NULL; document/student analysis không có exam attempt vẫn tồn tại được. Root folder unique `(teacher_id,parent_id,name_key)` dùng NULLS NOT DISTINCT. Học vụ chỉ một năm active, một học kỳ active/năm; attempt IN_PROGRESS tối đa một cho exam/student.

Đây là danh mục correctness + truy vấn để từng phase lựa chọn migration; có thể hợp nhất index prefix trùng sau EXPLAIN và benchmark G13, không tạo 500+ index máy móc lên mọi tenant ngay G01. Tránh GIN trên mọi JSONB; chỉ index các path có query thật và có version ổn định. Index TTL Mongo được đổi thành retention job nếu gặp; nguồn manual hiện tại không có TTL cần chuyển trong bản snapshot này. Cache report có expiresAt được sweep theo job owner, không dựa vào DB tự xóa.

Embedding hiện map double precision[] để core DDL chạy PostgreSQL17 thuần. G10 phải tạo migration pgvector với dimension theo provider/model đã chốt (không hardcode 768 khi chưa kiểm model), vector index + distance metric cùng version. Array trong G00 giữ đủ dữ liệu nguồn, chưa chứng minh RAG hiệu năng hoặc tương đương pgvector.

## Khoảng cách với foundation đang chạy

Nền Go mới chỉ có identity tối thiểu, outbox/inbox và notification đơn người nhận. Thiết kế cần bổ sung profile/setup/OTP, permission policy audit/revision, interval, payload/event versions, và tách Notification + NotificationRecipient. G09 phải chuyển consumer sang mô hình recipient mà không gửi trùng; không coi table notification hiện có là đủ nghiệp vụ. G01 hoàn thiện replay/reconcile/retention và platform quota. Việc kiểm DDL không thay thế các migration nâng cấp và test ứng dụng ở phase tương ứng.

Tham chiếu: [PostgreSQL 17 constraints](https://www.postgresql.org/docs/17/ddl-constraints.html), [numeric types](https://www.postgresql.org/docs/17/datatype-numeric.html). Chạy `bash scripts/g00/validate-schema.sh` để kiểm DDL trong Compose project riêng, tmpfs và cleanup trap.
