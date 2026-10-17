# Ranh giới module và transaction — G00

Mỗi module có application service, domain rules, repository và transport adapter trong `internal/modules/<name>`. API, scheduler, dispatcher và worker cùng codebase; module khác không được gọi repository hoặc tự update table của owner. [MODEL_MATRIX](MODEL_MATRIX.md) là ownership có thẩm quyền cho từng model. Package Go ở đây là thiết kế, không khẳng định đã triển khai.

| Module đích | Aggregate chính | Giai đoạn đầu | Cung cấp cho module khác |
|---|---|---|---|
| identity | User, session, OTP, dynamic policy | G02 | Principal, require permission, session lifecycle |
| academic | Year/term, subject/class, assignment/enrollment intervals, parent links, paused courses | G03 | ScopeAt, term write gate, roster snapshots |
| content | Topic/ClassTopic, lesson/resource, material metadata | G04 | Visibility, immutable activity context, file authorization |
| assignments | Assignment/recipient/submission/file | G05 | SourceGradeSnapshot, completion evidence |
| questions | Folder tree, question bank, generated draft approval | G06 | Versioned question snapshots |
| exams | Exam/recipient/attempt/grading/recovery | G07 | Finalized source grade, attempt snapshot, result visibility |
| gradebook | GradeItem/StudentGrade, mapping, official/draft/published, audit | G05/G08 | Transactional source upsert, publish/official report |
| progress | Resource progress, lesson completion | G08 | Version-aware completion/evidence |
| engagement | Attendance/calendar, notifications/recipients, class chat | G09 | Notifications and authorized realtime delivery |
| studycoach | AI jobs, material chunks, knowledge graph/flashcards/mastery/review/recommendations, class AI analysis | G10 | Provider output with provenance + evidence candidates |
| learning | Evidence/baseline/practice attempts, insights/reviews, learning plans/tasks/support/reassessment/cache | G11 | Versioned evidence/report/intervention workflow |

Platform packages sở hữu resolver/UoW/jobs/storage/mail/quota/audit transport. Các table platform mới được thiết kế và nghiệm thu ở G01, không đưa secret/platform policy vào tenant schema. Report/dashboard G12 là query/application projection theo scope; không có quyền ghi thẳng source grade.

```mermaid
flowchart LR
  HTTP[HTTP / realtime] --> App[Application command]
  Worker[Worker / scheduler] --> App
  App --> Gate[Identity + tenant + academic gate]
  Gate --> TX[Tenant transaction]
  TX --> Source[Assignment / Exam owner]
  Source --> Grades[Gradebook facade]
  TX --> Audit[Audit + outbox]
  Audit --> Dispatcher[Dispatcher]
  Dispatcher --> Queue[Asynq]
  Queue --> Projection[Notifications / cache / AI / projections]
```

## Interface và quyền điều khiển transaction

UoW tạo tenant transaction sau resolver, đặt role/schema và lifecycle gate. Facade synchronous nhận cùng Tx opaque (không là connection mới), không Commit/Rollback, không gọi provider. Chỉ outer application command quyết định commit. Request context mang tenant, actor, session, request/operation ID; worker phải dựng context từ task đáng tin và kiểm lifecycle lần nữa.

```go
// Contract signatures, not source code compiled by the current foundation.
type Academic interface {
    RequireWritable(ctx Context, tx TenantTx, scope AcademicScope) error
    ScopeAt(ctx Context, tx TenantTx, actor UUID, at time.Time) (ScopeSnapshot, error)
    SnapshotRecipients(ctx Context, tx TenantTx, scope AcademicScope, at time.Time) (RecipientSnapshot, error)
}
type Content interface {
    ActivityContext(ctx Context, tx TenantTx, actor UUID, lesson UUID, at time.Time) (ActivitySnapshot, error)
    RequireFileAccess(ctx Context, tx TenantTx, actor UUID, file UUID, purpose FilePurpose) (PrivateObjectRef, error)
}
type Questions interface {
    Snapshot(ctx Context, tx TenantTx, actor UUID, selected []QuestionVersion) (QuestionSnapshot, error)
}
type Assignments interface {
    GradeSnapshot(ctx Context, tx TenantTx, source SourceRef) (SourceGradeSnapshot, error)
    Completion(ctx Context, tx TenantTx, assignment UUID, student UUID) (CompletionEvidence, error)
}
type Exams interface {
    GradeSnapshot(ctx Context, tx TenantTx, source SourceRef) (SourceGradeSnapshot, error)
    AttemptSnapshot(ctx Context, tx TenantTx, actor UUID, attempt UUID) (AttemptSnapshot, error)
}
type Gradebook interface {
    UpsertSource(ctx Context, tx TenantTx, input SourceGradeSnapshot, expected Revision) (GradeWriteResult, error)
    Publish(ctx Context, tx TenantTx, input PublishCommand) (PublishedGradeSnapshot, error)
}
type Progress interface {
    RecomputeLesson(ctx Context, tx TenantTx, student UUID, lesson UUID, requirementRevision Revision) (CompletionSnapshot, error)
}
```

`SourceGradeSnapshot` gồm source(kind/id/attempt/version/policyVersion), student, class/subject/year/term, rawScore nullable decimal, maxScore snapshot, evaluationStatus, feedback, assessmentPurpose, gradedBy/at và idempotency operation ID. `UpsertSource` validate sourceKey stable, scope/term, revision, rubric và kết quả đã finalized/returned. Chưa cấu hình gradebook thì lưu source item pending hợp lệ; không tự tạo official mapping. Không gọi ngược Assignment/Exam từ Gradebook trong khi chúng đang giữ khóa; input snapshot được owner cấp và scope được gate xác nhận.

Content cấp ActivitySnapshot chứa class/subject/lesson/term, status/windows/revision/requirementRevision và recipient policy. Assignment/Exam không suy scope từ body client hoặc title. Questions snapshot loại bỏ mutable reference trong quá trình làm bài nhưng giữ provenance; câu lỗi được xử lý bằng recovery revision/audit, không sửa snapshot âm thầm.

Progress read quan trọng phải kiểm requirement revision và source state hiện hành; async projection chỉ tăng tốc hiển thị. Event trễ không được biến một bài chưa đạt thành completed hoặc ghi đè revision mới. Người học mở trang không đủ chứng cứ hoàn thành; resource policy, assignment/exam evidence và miễn bài quyết định kết quả.

## Typed source references

| Ref | Discriminator / kiểm chứng |
|---|---|
| GradeItem.sourceId | sourceType ASSIGNMENT/EXAM/MANUAL; MANUAL không giả lập source entity; unique sourceKey bao scope + kind + identity |
| StudentGrade.sourceAttemptId / publishedSourceAttemptId | Theo sourceType của GradeItem: Submission hoặc ExamAttempt; student/source/max-score/version phải khớp; published snapshot không đổi khi draft regrade |
| AssessmentEvidence.sourceAttemptId | `source` + gradingVersion: ExamAttempt hoặc StudyPracticeAttempt; immutable evidence dedupe source/attempt/objective/version |
| TaskProgress.sourceAttemptId | Task kind + practiceSet/exam context; không nhận attempt của học sinh khác |
| Recommendation.targetId | targetType trong enum nguồn: validate bằng owner facade, không lookup tùy ý table từ tên type client |

Source kind không hợp lệ trả 400; source ngoài tenant/scope trả 404. Với tham chiếu đa kiểu, owner thực hiện validation trong cùng transaction; audit ghi discriminator + UUID + revision, không chỉ một chuỗi ID. Không FK đa hình sang table rỗng hoặc bỏ validation vì PostgreSQL không diễn tả trực tiếp.

## Locking và bất biến

Thứ tự khóa thống nhất: tenant lifecycle shared → term/year write gate (row shared, khóa kỳ dùng exclusive) → scope/roster khi cần → source aggregate → gradebook → grade item → student grade theo UUID tăng dần → audit/outbox. Bulk command sort tất cả ID trước lock. Không giữ source lock rồi gọi ngược service có thể lock term; các facade nhận scope gate token đã có trong Tx và không đổi thứ tự. Khi cần nhiều aggregate source, sort `(kind,id)`.

Start/resume/submit và timer cùng vào Exam application service; advisory/row lock + partial unique active attempt chống double-start, source revision chống autosave muộn ghi đè submit. Grade/finalize/return ghi source + Gradebook core + audit + outbox trong một transaction. Inject failure giữa chừng phải rollback toàn bộ. Retry deadlock/serialization bounded chỉ áp command có idempotency, không lặp provider side effect.

Khóa học kỳ phải đợi các command đang giữ shared gate kết thúc, rồi chặn command mới kể cả worker. Job hết hạn khi term khóa không được bí mật publish/chấm điểm; giữ pending/deferred state để operator xử lý qua quy trình reopen hoặc chốt kỳ. Có thể đánh dấu deadline đã hết mà chưa ghi official grade theo policy; không bỏ gate để timer chạy cho xong. Closure checklist G08 cần xử lý active attempts trước khi cho khóa.

Draft/published/official khác nhau. Publish phải dùng version của source đã kiểm, giữ maxScore/policy/source attempt snapshot. Regrade tạo version mới; chỉ publish command hợp lệ mới thay số đã công bố. Makeup liên kết exam family nhưng không tạo hai điểm official cho cùng slot/student. Study Coach practice không đi vào official grade nếu không có assessment purpose/mapping hợp lệ.

## Events, side effects và vòng đời job

Event envelope V1: `{eventId,tenantId,type,payloadVersion,aggregateType,aggregateId,aggregateVersion,occurredAt,operationId,payload}`. Outbox nằm cùng tenant schema và transaction nguồn; queue task giữ tenant/event reference + version, hạn chế copy dữ liệu học sinh/OTP vào Redis. Worker tra outbox/task state với tenant role, verify lifecycle/payloadVersion trước consume. Inbox key `(consumer,eventId)` atomically với DB side effect, không hứa exactly-once email/S3/provider.

| Event / owner | Consumer | Ngữ nghĩa |
|---|---|---|
| identity.user-created.v1 / identity | welcome notification/mail | Dedupe event; email dùng delivery record/provider key |
| academic.enrollment-changed.v1 / academic | engagement/progress/cache | Interval revision; gỡ room, đổi visibility, không xóa history |
| academic.parent-link-changed.v1 / academic | reports/engagement | Invalidate parent scope; read kiểm trực tiếp, không chờ event |
| content.activity-published.v1 / content | engagement/progress | Requirement revision; snapshot recipients theo policy |
| assignments.submission-returned.v1 / assignments | notification/progress | Gradebook đã ghi đồng bộ; không chấm lại từ event |
| exams.attempt-finalized.v1 / exams | evidence/report/cache | Snapshot version; notification tùy result publication policy |
| gradebook.results-published.v1 / gradebook | notification/report/progress | Published revision; invalidate projection |
| engagement.chat-message-created.v1 / engagement | realtime | Authorize recipients lại, REST catch-up khi mất frame |
| studycoach.generation-requested.v1 / studycoach | AI queue | Quota reserve + immutable input fingerprint |
| studycoach.generation-completed.v1 / studycoach | learning/recommendations | Fenced version, provenance; không tự tạo official grade |
| learning.plan-changed.v1 / learning | notification/report/cache | Plan/task revision; không overwrite quyết định của giáo viên |

Consumer bỏ event cũ theo aggregateVersion hoặc rebuild projection; không suy thứ tự toàn hệ thống từ thời gian Redis. Retry exponential bounded, poison payload đưa dead-letter metadata có tenant/operation ID, replay ghi audit. Scheduler unique owner per tenant/task key + catch-up window. AI claim tx ngắn → gọi provider ngoài tx → completion tx kiểm lease token + generation/input version + canceled flag + quota settlement. Nếu worker mất lease thì bỏ result; cancel/retry không capture quota hai lần. Mail/storage side effect có intent/delivery state và reconcile; timeout không đồng nghĩa provider chưa làm.

[NON_HTTP](NON_HTTP.md) chốt toàn bộ timer/cron/gateway nguồn. [ACCEPTANCE](ACCEPTANCE.md) chốt bộ tình huống dùng để nghiệm thu các interface này trong G01–G13.
