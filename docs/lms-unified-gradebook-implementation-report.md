# Unified Gradebook — implementation report

Date: 2026-09-29. Scope: backend, Web, migration of the configured development MongoDB; Mobile Gradebook UI deferred. Evidence: [source audit](lms-unified-gradebook-audit.md), [pre-migration data audit](lms-unified-gradebook-data-audit.md), [migration manifest](lms-unified-gradebook-migration-manifest.md), [post-migration audit](lms-unified-gradebook-post-migration-audit.md). This is not a claim that the historical Exam subject/audience ambiguities have been repaired.

## 1. Pre-implementation State

One configured Gradebook with five empty slots; no StudentGradeRecord, Assignment or Submission. Seventeen Assigned Exams, seven Study Coach Exams and 27 attempts. Two Assigned Exams refer to non-existent Subjects and have two scored attempts. Exam had no persisted Term, audience snapshot or separate result-publication state.

## 2. Architecture Implemented

Canonical activity → GradeItem → StudentGrade. Source services synchronize inside their Mongo transaction; Teacher Gradebook reads canonical items and grades. A separate explicit GradeSlotMapping projects published grades into the existing TX/GK/CK outcome formula. Legacy StudentGradeRecord remains readable for compatibility but no new score is written to its JSON by the Web/Excel paths. Source identifiers and old attempts remain intact.

## 3. GradeItem Model

GradeItem stores class, subject, academic year, term, optional configured Gradebook, source type/id/key, title, maxScore, lifecycle state and creator. `sourceKey` is uniquely indexed. Missing Gradebook yields `PENDING_GRADEBOOK_CONFIGURATION`, never an invented policy; configuration reconciles pending items. Archive preserves the item and grades. Ten migrated Exam items are ACTIVE and five pending configuration.

## 4. StudentGrade Model

Unique `(gradeItemId, studentId)` with evaluation (`NOT_GRADED`, `GRADED`, `MISSING`, `EXCUSED`), draft publication state, raw score, max-score snapshot and source attempt. Separate published snapshot fields preserve the previously visible result while a regrade or resubmission is draft. Score 0 is numeric, null is absence. Automatic scoring audit uses actor kind `SYSTEM`, not the Exam teacher identity.

## 5. Assignment Integration

Publishing/re-publishing ensures one GradeItem in the source transaction. Teacher draft grading writes a DRAFT StudentGrade; Return publishes `returnedScore` atomically. Excuse writes EXCUSED/null; archive retains history. On a resubmission, the previously published snapshot survives until the new Return. The teacher Gradebook derives an unsubmitted recipient's MISSING/null after the source submission window closes from the recipient snapshot and deadlines; this is currently a read projection, **not a persisted StudentGrade row**. No real Assignment existed in the audited DB; an opt-in HTTP integration fixture exercised this flow through real auth and independent MongoDB transactions, then was removed. The source submission-history endpoint filters canonical ledger audit rows to avoid showing each grading event twice; those canonical rows remain in the audit collection.

## 6. Exam Integration

Only Assigned Exams produce official GradeItems. New Exam publish resolves Term from its explicit value or a unique schedule interval, persists `termId`, snapshots recipients and ensures the item in one transaction. Objective submitted attempts become FINALIZED and a canonical DRAFT grade. Essay/partial attempts remain NOT_GRADED/DRAFT and cannot be published as final by this path. A teacher explicitly publishes finalized results; Study Coach is excluded. Published source context/maxScore is immutable. Archived Exam keeps its grades.

## 7. Exam Audience Snapshot

New ExamRecipient is unique per Exam/student and captured on Publish. Class report for a SNAPSHOT audience reads those student IDs directly, so a later transfer does not remove an assigned learner. Old Exams are `LEGACY_UNKNOWN`; no recipient rows were fabricated. Legacy report may still use current enrollment and must display its lower-confidence audience warning.

## 8. Exam Result Publication

`SUBMITTED`, calculated score, FINALIZED attempt and PUBLISHED StudentGrade are separate. Historical scores migrated only to DRAFT. The old Exam attempt-view rule `showScoreImmediately` is retained, which can expose an attempt score but **does not** make it an official Gradebook score. The new teacher action publishes only finalized attempts after Exam end and under an open Term. Repeated publication without changed selected attempts is a no-op.

## 9. Multiple Attempt Policy

Canonical grade selects `LATEST_FINALIZED_ATTEMPT`, ordered by submittedAt then ID, and records sourceAttemptId. It never chooses the highest score or averages attempts. New finalized attempts update the draft while retaining the old published snapshot until explicit re-publication. Three historical Exam/student pairs had multiple attempts; the safe migration selected only attempts with valid maxScore snapshots.

## 10. Manual Grade

Teacher/Admin may create a Manual GradeItem, enter DRAFT or PUBLISHED StudentGrade, add a reason and optionally map to an official slot. The old row/Excel input now creates a deterministic Manual GradeItem for a nonempty slot and writes canonical grades; it no longer upserts StudentGradeRecord. A source-backed slot cannot be edited through the manual row editor. Empty configured slots are not created as scores.

## 11. Official Slot Mapping

An explicit GradeSlotMapping is required. Unique indexes enforce one item per slot and one slot per item. Mapping/unmapping requires a reason and an open Term; assigning a second item to an occupied slot is rejected. No migrated Exam item was automatically mapped. Numeric activity scores are normalized from their max-score snapshot to the existing 0–10 slot scale; COMMENT policy rejects automatic numeric source mapping.

## 12. Gradebook Projection

Mapped, published snapshots alone feed TX/GK/CK and the existing semester/year formulas. Unmapped items are visible as activities but excluded from official outcomes. Draft, MISSING, EXCUSED and NOT_GRADED do not turn into zero. Teacher view includes item states, source and draft/published snapshots; Student/Parent report includes only activities with a published snapshot. Legacy JSON is a read fallback only while no canonical mappings exist.

## 13. Historical Data

Student report includes former class enrollments. Archived sources and transferred students keep canonical grades; audits retain the original actor/source. Old Exam audience remains unknown rather than reconstructed. No StudentGradeRecord was deleted, and no existing attempt score was overwritten or removed.

## 14. Quarantined Exams

Exactly **2** Assigned Exams have a Subject ID absent from current Subjects; they contain **2** submitted scored attempts. They received no term backfill, GradeItem, StudentGrade or audience/status change; their context remains untouched. Internal repair IDs (not student identifiers): `6a8aaf80cd1bf33e306850f8`, `6a968cbf22289e451c28a199`. A human must confirm the correct Subject or choose permanent quarantine before an explicit repair workflow. Neither title, score, class nor question data was used to guess a Subject.

## 15. Migration

Full `mongodump` archive was verified by SHA-256 and restore dry-run before DB mutation. The script requires the exact archive/hash/plan hash and baseline counts. It created unique indexes and migrated 15 valid Exam contexts/items and 6 DRAFT grades; 6 attempts were marked FINALIZED. Five additional scored attempts on otherwise valid Exams lacked a positive historical maxScore snapshot and were left only in ExamAttempt, not silently normalized with current Exam totalPoints. Rerun produced zero writes and six grade no-ops. See manifest for archive location, hash, command and recovery caution.

## 16. Test Results

Backend unit: **61/61 suites, 666/666 tests** (rerun after the submission-history fix). Focused Assignment, Exam, projection and canonical-service tests are included. The MongoDB Gradebook round-trip integration suite passed **1/1**, including canonical writes, read/report calculation, Term lock and transactional fixture rollback. The opt-in Assignment HTTP integration suite passed **1/1 with 76 HTTP checks** against a nonce-owned fixture using real auth and independent MongoDB transactions; it verified Assignment GradeItem creation and DRAFT/PUBLISHED StudentGrade behavior, including score zero. The real-S3 Assignment smoke suite also passed **1/1**, covering sealed uploads, authorization, returned score and archive; it rolled back its Mongo fixture and removed its S3 objects. Follow-up read-only DB audits reconfirmed 15 items, 6 draft grades, 21 audit rows and unchanged source counts. Backend build, TypeScript and lint passed. Web build/typecheck passed; Web Gradebook 10/10, Assignment 13/13, Assessment report 20/20 passed. Web lint exited 0 with two pre-existing test-file warnings. Mobile typecheck passed. The unrestricted e2e command in the sandbox reached a separate Exam AI Mongo integration suite and failed on DNS timeout; 17 suites were skipped and the run was stopped. This is **not** a full e2e pass. A live DB migration plus read-only verification and NOOP rerun were executed.

## 17. Post-migration Audit

Source counts stayed 1 Gradebook, 0 legacy records, 24 Exams, 27 attempts and 0 Assignments. Canonical counts: 15 GradeItems (all EXAM), 6 StudentGrades (all GRADED/DRAFT), 0 mappings, 21 grade audit rows, 0 historical recipients. No orphan, duplicate, invalid scope, invalid score, Study Coach item, unpublished-to-published promotion or quarantined item was detected. See detailed audit for each invariant.

## 18. Remaining Issues

- Five historical scored attempts lack maxScore snapshots; their denominator needs business evidence before canonical migration.
- Five Exam items await Admin Gradebook configuration. No source item is mapped to TX/GK/CK yet; report outcome parity cannot be proven from the empty legacy data.
- Two dangling-Subject Exams require an explicit human Subject decision; legacy Exam audience remains unknown.
- Essay manual grading is not implemented. Partial Essay scores are blocked from canonical publication.
- Assignment MISSING after cutoff is derived on teacher reads; an automatic durable StudentGrade reconciliation job is not implemented.
- No pre-existing Assignment/Manual rows exist in the audited database. The Assignment lifecycle passed a live-DB HTTP fixture test with cleanup, but parity against historical Assignment data remains untested. The broad e2e suite was blocked by sandbox DNS for an unrelated isolated Mongo integration.
- Mobile now has typed student/parent Gradebook report API calls; the native Gradebook screen remains deferred. Mobile typecheck is green.

## 19. Report Readiness

The Student/Parent official report now has a canonical published-only path, preserving the existing output shape and formulas. It cannot yet show a meaningful TX/GK/CK result for migrated Exams because no one has explicitly mapped an item. Legacy Exam class reports must carry the audience-confidence warning; no reliable historical participation denominator exists for them. Gradebook is a usable foundation, not evidence of full report parity.

## 20. Final Conclusion

1. Multiple independent score sources? **Runtime canonical writes are unified**; legacy JSON remains a read fallback, with zero legacy rows in the audited DB.
2. Assignment canonical grade? **Yes in implementation and tests**; no real Assignment in this DB to backfill.
3. Exam canonical grade? **Yes**; 15 valid items, six unpublished historical grades; unsafe cases excluded.
4. Manual canonical grade? **Yes in implementation**; no real manual grade created in this DB.
5. Trace grade → source → attempt/submission? **Yes** through sourceKey/sourceAttemptId and audit for created grades; excluded historical attempts remain at source only.
6. DRAFT/PUBLISHED? **Separated**; six migrated grades all DRAFT, explicit teacher action required to publish.
7. Zero/Missing/NotGraded/Excused? **Separated** in model/projection; Assignment Missing is currently derived rather than persisted.
8. TX/GK/CK still depend on old JSON? **Canonical mapped projection is the new path**; JSON read fallback remains while no mapping exists.
9. Transfer loses grade? **No for preserved enrollments and canonical grades**; new Exam snapshot report uses recipient IDs.
10. Two broken Exams? **Quarantined unchanged**, with two scored attempts retained.
11. Report data foundation ready? **Partially**: published-only projection works, but mappings, legacy audience evidence and live Assignment parity remain outstanding.
12. Next step? **Admin configures pending Gradebooks and maps only approved items**; separately review the two Subjects and five missing maxScore snapshots, then run isolated end-to-end tests and add a durable Missing reconciliation policy. Do not auto-publish historical scores or auto-map slots.
