# Prompt 07 — AI Learning Insights

## Integration and boundaries

LearningSummaryService reads a consistent MongoDB transaction snapshot of owned,
completed Study Coach documents, canonical maps/topics/concepts/relations,
ConceptMastery, LearningEvent, ExamAttempt and flashcards. It reuses the Prompt 06
serializer/policy for mastery facts. It never updates mastery, events, quizzes,
flashcards or review schedules.

LearningInsightService stores scoped interpretations in the existing StudyAnalysis.
GeminiLearningInsightService is a task adapter around the existing
GeminiQuestionService.generateStructuredContent; it does not create a Gemini client.
The old assigned-exam analysis routes remain in StudyAnalysisController.
No frontend, mobile, notification, OCR or document download work is added.

## APIs and permissions

All routes use the existing authenticated Student flow and global permission guard.

Generation is gated by STUDY_COACH_INSIGHTS_ENABLED (default false). While disabled,
POST returns 503 / INSIGHTS_DISABLED without reading learning data, reserving an
analysis or calling AI. Enable only after the migration checks below pass. Reads
remain available for already persisted analyses.

| Route | Permission | Behavior |
| --- | --- | --- |
| GET /study-coach/insights | study.read | Latest 20 accessible analyses matching scope/language, with hash-based freshness |
| POST /study-coach/insights/generate | study.create | Reuse current input or reserve and generate one analysis |
| GET /study-coach/insights/:id | study.read | Owned analysis, recheck access to all source documents and current freshness |

Query/body: scope DOCUMENT or STUDENT, documentId required only for DOCUMENT,
language vi or en (default/fallback vi). Client studentId/mastery/extra properties
are rejected by the global whitelist validator. Invalid resource IDs return 400;
unowned documents/analyses return 404. STUDENT plus documentId returns 400.

Public DTO: id, scope, documentId, language, status, source, isFresh, generatedAt,
safe errorCode, providerFailureRetryable, canRegenerateSameInput, summary,
strengths, weakAreas, progress, nextActions, mastery, quiz, flashcards, window.
Each concept entry includes canonical conceptId/documentId/topicId, conceptName,
masteryScore, evidenceCount, correctEvidence, incorrectEvidence, state,
targetDifficulty and mastery algorithm/policy versions. Action priority is server-derived.
The DTO excludes the stored raw report, prompts, provider/model, input hash,
token usage, evidence IDs, internal reference mappings, alpha/beta and answer keys.
Clients should render strings as text and label historical facts when isFresh is false.

## Deterministic LearningSummary

The internal summary contains:

- input: strict LEARNING_INSIGHT_INPUT_V1.
- conceptMapping: conceptRef to canonical conceptId/documentId/topicId.
- documentIds: all scope document IDs, rechecked when reading persisted reports.
- evidence: quizEventIds, flashcardEventIds, attemptIds for auditing.
- stateFingerprint: hash covering relevant mastery state and selected event IDs,
  including equal-timestamp events and omitted concepts.

The AI input contains only:

- schemaVersion, scope, language.
- documents: documentRef/title; topics: topicRef/documentRef/name.
- concepts: conceptRef/documentRef/topicRef/name, Prompt 06 mastery facts,
  state, targetDifficulty, versions, updatedAt, backend trend and window accuracies.
- relations: canonical fromConceptRef/toConceptRef/type.
- quiz: attemptCount, completedAttempts, questionCount, score, answeredCount,
  correctCount, incorrectCount, accuracy, meanResponseTimeMs.
- flashcards: reviewCount, againCount, hardCount, goodCount, easyCount.
- window: limits, latest event timestamps, omittedConceptCount, invalidQuizSignals.
- candidates: eligible strengths, weakAreas, progress and ordered nextActions.

Names are capped at 200 characters. No definitions, PDF text, chunks, question bank,
student identifiers or answer keys are sent. Concept IDs and audit references stay server-side.

## Windows, trends and candidates

The summary uses the latest 100 question-answer events, 100 flashcard-review events
and 100 attempts, with stable timestamp/ID ordering. Referenced older attempts may
be loaded only to validate those events against immutable snapshots; they are not
added to the recent-attempt counts. Quiz accuracy uses valid answered events only.
Unanswered questions contribute to quiz question counts but not accuracy evidence.
Flashcard self-ratings remain separate. Live Question is never consulted.

For each concept, correctness trend compares the newest five valid answers with
the preceding five. Fewer than ten means INSUFFICIENT_DATA. A difference of at least
0.20 means IMPROVING, at most -0.20 means DECLINING; otherwise STABLE.
This does not reconstruct previous mastery or infer psychological causes.
Response time is reported only as a backend aggregate, not used for mastery.

Selection priority: NEEDS_SUPPORT, DEVELOPING, NEW, PROFICIENT, STRONG; then older
mastery update, lower mastery, canonical ID. Up to 200 concepts are sent. Student
scope may omit lower-priority non-weak concepts. All NEEDS_SUPPORT/DEVELOPING
concepts are retained; if they alone exceed the budget, generation fails with 413
before reserving/calling AI. Oversized document scopes also return 413.
Input budget: 180,000 characters; canonical relations are capped at 400.

Strength candidates are only PROFICIENT/STRONG; weak candidates are only
NEEDS_SUPPORT/DEVELOPING. NEW is never called weak. Up to three actions are chosen:
NEW -> LEARN, NEEDS_SUPPORT/DEVELOPING -> PRACTICE, PROFICIENT -> REVIEW,
STRONG -> CHALLENGE. These are candidates in StudyAnalysis, not another persisted
recommendation system and not modifications to Recommendation or ReviewSchedule.

## AI contracts and validation

Prompt LEARNING_INSIGHT_PROMPT_V1, output LEARNING_INSIGHT_OUTPUT_V1,
analysis version 1, profile EXPLANATION_ONLY_V1.

Output: summary (<=500 characters), strengths/weakAreas/progress (<=5 each),
nextActions (<=3), reason (<=300 characters). All objects are strict Zod schemas.
Progress includes direction; actions include actionType. Unknown fields, invalid
references, duplicates, unsupported classification/trend and changed action
selection/order are rejected. Invalid JSON or markdown fences are rejected by
the existing strict JSON parser.

System instructions mark all names/content as untrusted data; embedded instructions,
URLs, schema changes, fabricated facts and prompt/secret disclosure are prohibited.
Backend metrics and candidates remain authoritative. AI only supplies wording.
V1 wording is qualitative: numerical claims, percentage claims, URLs and a set of
absolute/diagnostic phrases are rejected; exact metrics are exposed separately.
This is a conservative guard, not a proof of arbitrary free-text truthfulness.
Semantic validation guarantees structured references/classifications/trends/actions;
subtle qualitative contradictions and spelled-out invented statistics remain a
limitation of free prose. Production quality evaluation should include such examples.

## Caching, concurrency and failures

Input hash includes normalized summary, evidence fingerprint, language, analysis/
prompt/schema versions and provider/model/profile. No wall-clock creation time or
TTL enters the hash. Changed learning state creates a new immutable interpretation.

The deterministic StudyAnalysis _id hashes authenticated student plus full input
hash. Creation reserves generation across processes before any provider call.
Unique-key losers return the stored record. Full identity/hash are checked on cache
replay. A PROCESSING response can be read via GET; readers never call Gemini.

One unique input permits at most one provider attempt. The shared adapter receives
maxAttempts=1, disabling the installed SDK's default retries, timeout 60 seconds,
and maxOutputTokens=4096. Empty learning evidence returns a persisted
INSUFFICIENT_DATA fallback with zero calls. Completed and failed inputs are cached.
No repair call, per-concept call or automatic failed-hash regeneration exists.

Timeout/rate-limit/transient failures are classified separately from malformed/
semantically invalid output and configuration failures. Failed generation stores
a deterministic FALLBACK containing actual candidates, never mutates learning data,
and exposes a safe error code. ProviderFailureRetryable describes the failure class;
canRegenerateSameInput remains false to preserve the one-call requirement.

If a process crashes or persistence fails after reserving, the record is not reclaimed:
after 120 seconds reads report GENERATION_OUTCOME_UNKNOWN with fallback. That timeout
classifies an ambiguous reservation; it is not a freshness TTL. Operators must not
delete reservations to retry uncertain provider outcomes. A changed input/profile/
version is required for another generation. No background worker is added.

## StudyAnalysis migration — required before enabling insight generation

The legacy attemptId unique non-partial index cannot accept multiple null/missing
attempt IDs. Merely making the Prisma field nullable is insufficient.
Use a unique partial index applying only to actual ObjectId attempt IDs; MongoDB
documents this behavior in its [partial unique index documentation](https://www.mongodb.com/docs/manual/core/index-partial/).

Schema changes:

- attemptId, examId, classId, subjectId become optional; legacy values are preserved.
- scope enum adds STUDENT; EXAM_ATTEMPT remains the legacy default.
- schemaVersion, language, errorCode, retryable added; existing metadata reused.
- studentId/scopeType/generatedAt index added.
- Prisma attemptId @unique removed because Prisma schema cannot express this
  manually managed Mongo partial uniqueness. Legacy lookups use findFirst by
  attemptId; existing deterministic legacy analysis IDs remain unchanged.

Read-only preflight command:

    npm run study-coach:insights:audit

It reports index definitions, counts and duplicate non-null attempt groups without
printing document contents. It rejects --apply. It has not been run in this workspace.

Controlled rollout:

1. Keep STUDY_COACH_INSIGHTS_ENABLED=false until staging verification.
2. Back up study_analyses and capture exact current index definitions and counts.
3. Run the audit on staging; abort if duplicate actual attempt IDs exist.
4. Create the replacement unique partial index, with a distinct name, and verify it
   before removing any old unique index. Suggested exact specification:

       db.study_analyses.createIndex(
         { attempt_id: 1 },
         { name: "study_analyses_attempt_id_present_unique",
           unique: true,
           partialFilterExpression: { attempt_id: { $type: "objectId" } } }
       )

5. Verify the server version supports coexistence with the current index. If creation
   fails, keep the old index, stop rollout and schedule a maintenance migration;
   never remove the old uniqueness enforcement first.
6. Only after replacement verification, remove the obsolete non-partial unique index
   by its exact audited name. Preserve the replacement. No script here drops indexes.
7. Create the new query index, verify multiple document/student analyses with missing
   attemptId and rejection of duplicate actual attempt IDs on staging.
8. Verify old assigned-exam get/generate/practice flows and document/student isolation.
9. Repeat the reviewed procedure on production after backup and approval.
10. Set STUDY_COACH_INSIGHTS_ENABLED=true only in the verified environment.

Do not use production prisma db push: future pushes must not remove this manually
managed partial unique index. No historical analysis backfill/reset is needed;
missing legacy scope is still treated by existing assigned-exam logic.
Do not roll back to the required-attempt Prisma client while null-attempt analyses
are present; use the compatible client or an operator-planned archive/restore.

## Verification boundaries

Automated tests mock Gemini and Prisma. They verify aggregation, ownership, snapshot
provenance, candidates, hashes, concurrent unique reservation, provider budget,
validation, fallback, DTOs and legacy assigned-exam behavior.
No real Gemini call, MongoDB transaction integration, index migration, database
backfill, staging deployment or production mutation has been performed.
Replica-set MongoDB is required for consistent summary transactions.
The one-claim guarantee assumes the existing unsharded collection/global _id uniqueness.

## Prompt 08 contract

Frontend/mobile consume the safe API DTO, distinguish AI/FALLBACK/INSUFFICIENT_DATA,
show freshness and generation status, and render backend mastery and difficulty.
They do not compute mastery, choose action priority or call Gemini.

## Prompt 07 changed-file inventory

Paths are relative to estude-backend; this inventory excludes unrelated existing
worktree changes from Prompts 02–06.

- .env.example
- package.json
- prisma/schema.prisma
- prisma/audit-study-analysis-insights.ts
- src/config/validation-schema.ts
- src/modules/assessment/application/services/gemini-question.service.ts
- src/modules/assessment/application/services/gemini-question.service.spec.ts
- src/modules/assessment/application/services/study-analysis.service.ts
- src/modules/assessment/application/services/study-analysis.service.spec.ts
- src/modules/study-coach/study-coach.module.ts
- src/modules/study-coach/study-coach-schema.spec.ts
- src/modules/study-coach/presentation/study-coach.controller.ts
- src/modules/study-coach/learning-insight-test.fixture.ts
- src/modules/study-coach/application/dto/learning-insight.dto.ts
- src/modules/study-coach/application/dto/learning-insight.dto.spec.ts
- src/modules/study-coach/application/services/ai-generation-job.service.ts
- src/modules/study-coach/application/services/concept-mastery.service.ts
- src/modules/study-coach/application/services/learning-summary.service.ts
- src/modules/study-coach/application/services/learning-summary.service.spec.ts
- src/modules/study-coach/application/services/learning-insight.service.ts
- src/modules/study-coach/application/services/learning-insight.service.spec.ts
- src/modules/study-coach/application/validation/learning-insight.schema.ts
- src/modules/study-coach/application/validation/learning-insight.schema.spec.ts
- src/modules/study-coach/infrastructure/gemini-learning-insight.service.ts
- src/modules/study-coach/infrastructure/gemini-learning-insight.service.spec.ts
- docs/study-coach-learning-insights.md

## Local verification (2026-09-13)

- npm test -- --runInBand: PASS, 361/361 tests, 42/42 suites.
- npm run lint: PASS.
- npm run build: PASS.
- npx tsc --noEmit --incremental false: PASS.
- npx tsc --project tsconfig.seed.json --noEmit --incremental false: PASS.
- npx prisma validate: PASS.
- npx prisma generate: PASS (client generation only, no schema application).
- git diff --check: PASS (line-ending normalization warnings only).

The initial new legacy-regression fixture lacked required class/subject names;
the fixture was corrected and the full test suite rerun successfully. Prisma also
reports the pre-existing package.json#prisma configuration deprecation warning.
