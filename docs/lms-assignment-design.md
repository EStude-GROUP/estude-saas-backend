# Assignment / Submission / Grading — analysis and design

Date: 2026-09-29. Existing content changes are preserved; this task does not replace the content hierarchy.

Verification finding and resolution: the shared S3 bucket originally permitted anonymous GetObject on every prefix and all four public-access-block flags were disabled. Anonymous GET of a sealed submission returned 200. Signed URL generation and API ownership checks did not solve that exposure. Added fail-closed checks for both submission namespaces before upload/confirm and for stored objects before file access. With the user's explicit approval, backed up the original bucket policy and appended one Deny rule scoped only to `assignment-uploads/*` and `assignment-files/*` for principals outside the backend's AWS account. The original public Allow statement and other prefixes were preserved. Real probe and end-to-end S3 smoke then passed, including unsigned GET denied and signed PUT/GET functioning. No bucket-wide public-access-block or ACL change was made.

## Existing-system audit (before implementation)

1. GradebookService configures one book per class/subject/term. It validates the year, current subject assignment, active class and unlocked term; uses Mongo transactions plus revision checks and touches Term.gradeRevision to serialize term locking. Student reports include former enrollment rows.
2. StudentGradeRecord stores marks JSON (`regular[]`, `midterm`, `final`), comment and last actor. Null marks are incomplete, not zero. NUMERIC grades use a 0–10 scale; COMMENT uses PASS/FAIL. There is no assessment source or GradeItem.
3. GradeRecordAudit already stores student, actor, before/after and server timestamp. Extend this same ledger with optional assignment/submission/source/action/reason, making gradebookId and studentId optional for assignment-wide configuration/lifecycle entries; legacy rows and gradebook writes remain unchanged. Configuration snapshots retain deadline changes so future as-of reports can reconstruct policy rather than applying a new deadline to old attempts.
4. S3StorageService provides private signed PUT/GET, HEAD metadata, server-side get/put. Reuse it with separate submission file records and namespaces, not teacher LearningMaterial ownership. Confirm uploads into a new immutable server-only key so an outstanding PUT URL cannot rewrite an attached attempt file.
5. ContentService authorizes current SubjectTeacherAssignment, not creator; student access uses active enrollment/class/subject/assignment plus full Topic/Lesson lifecycle and windows. Reuse these checks with an optional transaction client. Admin still requires endpoint permissions.
6. Lesson -> ClassTopic -> classId/subjectId. These parent IDs cannot be reassigned by content edit. Assignment needs lessonId and termId, not redundant class/subject IDs. Term must match the class academic year.
7. Notification/NotificationRecipient and the existing notification feed can be reused. The automatic class notifier resolves the *current* roster and is not transaction-bound, so assignment publication must write the same notification models against its frozen recipients in its publication transaction.
8. No homework Assignment/Submission model exists. SubjectTeacherAssignment and LearningMaterialAssignment have different meanings. ExamAttempt is for timed exams and cannot represent homework retries, file submission and explicit return of teacher grades.
9. Exam uses server time with start/end/expiration and auto-finalization. Reuse the server-clock principle, not its single expiration semantics; homework due and cutoff are distinct.
10. Enrollment rows are soft-deactivated and uniquely identified by class/student; reactivation does not preserve multiple enrollment periods. Frozen recipient records (enrollment ID, identity at assignment time, assignedAt) protect assignment history without claiming a complete school enrollment event log.

Reviewed: Prisma models; ContentService/controller/DTO and visibility helpers; AcademicDataService calendar/class/assignment/enrollment mutations; GradebookService/DTO/calculation and tests; AssessmentService exam timing/submission; EngagementService notification/feed; S3StorageService; permission catalog/guard/inventory tests; Web content, student courses, gradebook and API patterns; Mobile course screens/API/types and repository AGENTS.md. Read versioned Expo v57 documentation before Mobile changes.

## Architecture

Class + Subject -> Topic -> Lesson -> (LessonResource, Assignment).

Assignment -> frozen AssignmentRecipient -> append-only Submission attempts -> SubmissionFile.

Assignment stores an immutable term reference, first-publication snapshot and lifecycle. Each attempt has an immutable maxScore, server submittedAt/isLate, text/file content and separate draft/returned grade snapshots. Returned results remain visible until a deliberate replacement result is returned. The shared GradeRecordAudit ledger captures grade saves/returns and recipient exemption changes.

No Activity superclass. No Course rewrite. No automatic Gradebook synchronization: **DEFERRED TO NEXT TASK** until GradeItem/source mapping, score normalization, term locks and atomic synchronization are designed. Assignment grading is the only source of its scores; nothing is copied into StudentGradeRecord.

## Business decisions

- New assignments DRAFT; first Publish freezes the active, non-deleted student roster and sends one notification to that audience. Republish never silently expands it. Students joining later require explicit assignment of work in a future audience-management task.
- availableFrom is inclusive and controls opening and submission; no value means immediately open. dueAt is inclusive for ON_TIME; one millisecond after is LATE. Null dueAt means no late classification. cutoffAt is exclusive: at/after cutoff, no new attempt. Null cutoff means no hard cutoff; allowLateSubmission=false closes after dueAt. Validate each populated time pair, including availableFrom/cutoff when due is null.
- Visibility requires current enrollment and all parent statuses/windows; history endpoints separately authorize the frozen recipient and expose only the published snapshot and that student's attempts/returned results. An inactive recipient must have an actual own attempt: history is not a bypass for draft parents or future assignments. Transfer/removal closes new submissions but not own submission history. Teacher history uses current subject assignment even if parents are archived/inactive; Admin is permission-gated.
- Historical report counts retain every submitted/graded latest attempt, including a student later excused. `expected`/`expectedSubmitted` separately exclude exemptions for future completion denominators; Missing excludes excused recipients. Never erase an actual submission/zero by applying an exemption.
- submittedAt is sampled on the server during final submission validation after confirmed uploads. Upload initiation/confirmation is not submission and cannot backdate the attempt. Client timestamps are not accepted.
- Reuse of a key with identical content returns the same attempt, even after closure; changing payload under that key is 409. Unique key and attempt indexes plus recipient revision/transaction retries serialize concurrent requests. Distinct keys represent deliberate attempts and follow allowResubmit/maxAttempts (null = unlimited).
- State distinguishes receipt (SUBMITTED/SUBMITTED_LATE), WAITING_FOR_GRADING, GRADED_DRAFT and RETURNED. NOT_SUBMITTED/MISSING/EXCUSED are derived per frozen recipient. Missing and ungraded scores stay null; a returned zero is a real grade. Excused recipients are excluded from missing and submission expectations; attempts remain stored.
- Score range is [0,maxScore], finite. Saving does not return. Editing a returned grade retains the old published snapshot until Return. Audit records actor/before/after/reason/timestamp; revision checks prevent silent overwrite.
- Published configuration affecting assessment meaning (term, maxScore, submission type, resubmit limits) is immutable; deadline edits are explicit and existing attempts retain their original isLate. Description/instructions edits are allowed but submission/first-publication snapshots preserve relevant history.
- Archive/unpublish retain submissions, grades, files and recipients. Delete only soft-deletes never-published, never-submitted drafts. Parent deletion checks assignment history; no new cascade deletion.
- File submissions are private, max 5 files, 10 MB/file and 25 MB total. HEAD/body validation and sealed immutable storage are required before final Submit. Signed GET uses attachment disposition and short expiry; previously issued URLs are not instantly revoked. Antivirus/quota/abandoned-upload GC are not implemented here.
- Assignment create/edit/publish, new submission and grading honor term/year closure; history remains readable. Transactions touch parent, assignment, recipient and relevant membership/term documents to detect races with archive, replacement, transfer and term locking.

## Migration / verification plan

Additive Prisma schema and bounded index preparation only; do not run broad `prisma db push`. Default migration is read-only, apply requires a confirmed development database and index backup. No rewrite of existing content/grade records.

Unit tests cover deadline boundaries, state/score privacy, attempts/idempotency and permissions/history. Real-auth HTTP/Mongo integration uses isolated, uniquely named committed fixtures and narrowly scoped cleanup: Teacher A/B, on-time/late/missing/zero/excused students, replacement, transfer and parent archive. Independent transactions are essential to test actual concurrent submissions; a single outer rollback transaction would hide this race. Separate real S3 smoke uses a database rollback fixture and deletes only its own generated object keys after checking upload/confirm/file privacy and immutable attempt references. Web tests exercise actual component interactions; build/typecheck/lint and Mobile typecheck. Browser/device acceptance is reported separately, never inferred from compilation.

Out of scope: full Progress/Completion, new analytics/report UI, AI, rubric, peer review, plagiarism, full calendar, gamification and deadline reminder scheduler.
