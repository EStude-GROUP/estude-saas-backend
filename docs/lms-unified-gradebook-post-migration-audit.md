# Unified Gradebook — post-migration data audit

Run 2026-09-29 on the same development database as the pre-audit. The verifier `prisma/unified-gradebook-post-audit.ts` is read-only and emits aggregates, not student identifiers or scores. The pre-audit `prisma/gradebook-db-readonly-audit.ts` was also rerun; source collection counts were unchanged. Cross-collection queries are not a transactional snapshot.

| Metric | Before | After |
| --- | ---: | ---: |
| Gradebook | 1 | 1 |
| StudentGradeRecord | 0 | 0 |
| Exam | 24 | 24 |
| ExamAttempt | 27 | 27 |
| Assignment | 0 | 0 |
| GradeItem | 0 | 15 |
| StudentGrade | 0 | 6 |
| GradeRecordAudit | 0 | 21 |

All 15 GradeItems are EXAM source: 10 ACTIVE and 5 `PENDING_GRADEBOOK_CONFIGURATION`. All 6 StudentGrades are `GRADED`/`DRAFT`; **0 PUBLISHED**. Numeric score zero and null are both 0 in the migrated subset; this is an observation, not evidence that zero handling is unused. Six attempts were marked FINALIZED. No legacy score rows were removed or rewritten. No official slot mapping or historical ExamRecipient was invented.

Invariant checks: duplicate source keys 0; duplicate item/student grades 0; orphan item/Gradebook/source 0; invalid class/subject/term/year scope 0; invalid scores 0; invalid source attempt 0; Study Coach items 0; duplicate slot/recipient 0; published grade without evidence 0; draft with published snapshot 0. The two dangling-Subject Exams still have two scored attempts, zero GradeItems and unchanged context (`alteredContext=0`).

The 5 other historical scored attempts missing `maxScore` snapshot were excluded from StudentGrade migration. Their raw ExamAttempt scores remain available for a separate business review; current Exam `totalPoints` was not silently treated as a historical snapshot. Legacy Exam audience is marked `LEGACY_UNKNOWN`; no class-size/completion-rate claims should be based on it. Five GradeItems are pending policy configuration because there is no matching admin-configured Gradebook. The existing 5 blank official slots remain definitions only, not fabricated grades.

Migration rerun yielded zero new writes and six existing-grade no-ops. Backup, SHA-256, plan hash and command are recorded in [migration manifest](lms-unified-gradebook-migration-manifest.md).

After the isolated Gradebook MongoDB integration test (which rolls its fixture transaction back), the read-only verifier was rerun on 2026-09-30: the source counts, 15 GradeItems, 6 DRAFT StudentGrades, 21 audit rows, zero orphan/duplicate findings and 2 unchanged quarantined Exams were identical.

After the opt-in Assignment HTTP integration test on 2026-09-30, the same read-only verifier was rerun. The nonce-owned fixture had been removed: Assignment and AssignmentRecipient counts returned to 0, and the migration baseline remained 15 EXAM GradeItems, 6 DRAFT StudentGrades, 21 audit rows, 0 mappings and 2 unchanged quarantined Exams. All reported orphan, duplicate and invalid-scope counters remained 0. This verifies fixture cleanup and invariant preservation, not parity against pre-existing Assignment records (there were none).

The real-S3 Assignment smoke test then passed and rolled back its Mongo fixture. A further read-only verifier run reported the same baseline and zero invariant violations. The smoke test removed only its two fixture-owned S3 keys; the DB verifier does not inspect S3 contents.
