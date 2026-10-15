# Study Coach Prompt 14 Report

## 1. Executive Summary

The synchronous document-generation request has been replaced with a durable MongoDB-backed queue
using the existing `AiGenerationJob`. The HTTP request performs authorization, S3 HEAD validation,
and idempotent enqueue only. A standalone worker now owns S3 download, PDF processing, one Gemini
structured-output call per attempt, validation, and atomically fenced bundle persistence.

Offline/unit regression is green. Real isolated Mongo, S3, Gemini, and production-like E2E were
NOT RUN because the active environment is `development` and contains none of the mandatory
isolation/opt-in flags. No Atlas schema/index/data mutation and no external S3/Gemini call occurred.

## 2. Existing Code Reused

- `AiGenerationJob`, `LearningMaterial`, Knowledge Map, Flashcard, shared Question/Exam models.
- Existing signed S3 PUT/private GET service and server-generated Study Coach prefix.
- Existing PDF text extraction, normalization, SHA-256, deterministic chunking.
- Existing Gemini client, prompt/schema, Zod and semantic/provenance validator.
- Existing Mongo bundle transaction, JWT, Student ownership, permissions and read APIs.
- Existing frontend Material Library polling and lifecycle contract.

## 3. Files Changed

Core changes are in `prisma/schema.prisma`, Study Coach generation/job/worker/persistence/material/read
services, Gemini content generator, S3 metadata response, module/controller/bootstrap, config,
worker package scripts, index migration manifest/tests, isolated integration/smoke tests, frontend
Material Library messaging/failure allow-list, and the two Prompt 14 documents.

## 4. Async Architecture

`POST /materials/:id/process` no longer downloads or parses PDF and cannot call Gemini or the bundle
transaction. It validates the owned READY material and S3 metadata, derives a source fingerprint,
upserts/reuses a job, marks processing, and returns. Its existing route and job response shape are
preserved; HTTP remains the existing POST success code for frontend compatibility.

## 5. Worker Architecture

`src/study-coach-worker.ts` creates a Nest application context and runs
`StudyCoachWorkerService`; it does not listen on HTTP. `npm run study-coach:worker` starts source mode
and `npm run study-coach:worker:prod` starts the compiled entrypoint. SIGTERM/SIGINT stop new claims,
and bounded operations finish or later recover through lease expiry.

## 6. S3 Integration

The existing S3 client is reused. Enqueue and worker both HEAD and enforce the stored size,
`application/pdf`, 1-byte minimum and 50-MB maximum. The worker reads the exact backend-stored key
after owner-prefix validation. No key is returned by Study Coach read/upload material DTOs and no
public ACL or public object URL is created.

Real S3 result: **NOT RUN / BLOCKED** because isolated staging/bucket opt-in is absent.

## 7. Gemini Integration

The existing Gemini structured generation path is reused with prompt/schema versions and injection
defense. Study Coach sets provider attempts to one, so invalid output is terminal and never triggers
a repair call. 429, 5xx and timeout mapping is retryable at the job-attempt level only; invalid JSON,
empty response, schema, semantics and provenance are permanent.

Real Gemini result: **NOT RUN / BLOCKED** because explicit isolated AI smoke opt-in is absent.

## 8. PDF Processing

The worker keeps PDF-only text-layer extraction (no OCR), normalization, the 250,000-character cap,
SHA-256 from normalized content, and deterministic page/chunk provenance. Invalid/empty/unsupported
documents fail before Gemini and cannot create bundle artifacts.

## 9. Transaction & Idempotency

The existing transaction now begins and ends with a lease-token fence. It writes map, topics,
concepts, relations, flashcards, shared questions, shared exam, job completion and material
completion as one unit. Deterministic artifact IDs and unique indexes remain intact. Source
fingerprint plus content/generation/profile metadata reuses concurrent and completed work; three
concurrent process requests are asserted to return one job in the gated production-like smoke.

No database migration was applied. The guarded manifest was advanced to
`20260913-study-coach-worker-indexes-v2` with two additive queue/source lookup indexes.

## 10. Retry & Lease

Atomic conditional `updateMany` performs the state transition; A/B/C contenders can produce only
one successful claim. Lease owner/token/expiry and heartbeat protect long work. Reclaim replaces the
token, and stale heartbeat, failure, content binding and transaction completion then fail closed.
Transient retry uses bounded exponential delay; configuration and runtime both cap attempts at 3.

## 11. Security

JWT, Student role and 404-style ownership behavior are unchanged. Worker lookup rechecks owner,
role, purpose, upload status, deletion status and S3 prefix. No raw PDF, prompt/output, JWT,
credential, database URL or API key is logged or sent to Gemini. Frontend displays only allow-listed
safe failure text.

## 12. Tests

| Area | Result | Evidence |
| --- | --- | --- |
| Unit | PASS | Backend 47 suites, 421 tests; worker enqueue/claim/fence/retry/429/no-partial cases included |
| Mongo integration | BLOCKED | `test:study-coach:integration`: 2 suites/8 tests skipped by missing staging isolation gates |
| S3 real smoke | NOT RUN | Active env has no `STUDY_COACH_S3_SMOKE` or isolated bucket confirmation |
| Gemini real smoke | NOT RUN | Active env has no `STUDY_COACH_AI_SMOKE`; no external call made |
| Worker E2E | BLOCKED | Gated synthetic upload→worker→Gemini test updated, but isolated Mongo+S3+Gemini unavailable |
| HTTP | PASS | Async enqueue service/controller contracts compile; existing backend regression and web contract tests pass |
| Security | PASS | Ownership/RBAC regression passes offline; real isolated security E2E remains gated |
| Regression | PASS | Backend test/lint/build/tsc/schema checks; web 30 tests/lint/build/tsc; mobile tsc |

The gated Mongo suite includes real A/B/C claim contention, expired-lease reclaim/stale persistence
fence, and controlled map/topic/concept rollback. These are test implementations, not claimed real
passes, because the suite correctly skipped.

## 13. Performance

Environment: local Windows development. Concurrency: 3 only in deterministic unit tests; no real
HTTP/S3/Gemini workload ran. p50: **NOT RUN**; p95: **NOT RUN**; p99: **NOT RUN**.

The implementation records enqueue latency in safe logs and stores/logs worker total, S3, PDF,
Gemini, validation and transaction durations. The gated real smoke measures triple-process HTTP
wall time and verifies the job is still pending before manually running the worker. No local number
is represented as production performance.

## 14. Environment Blockers

- **ENVIRONMENT ISSUE:** `NODE_ENV=development`, not isolated staging.
- **ENVIRONMENT ISSUE:** mutation-test, database-isolation/evidence/run-ID and v2 migration-verified
  gates are absent.
- **ENVIRONMENT ISSUE:** isolated S3 bucket confirmation and S3 smoke opt-in are absent.
- **ENVIRONMENT ISSUE:** Gemini smoke opt-in is absent.
- **NOT RUN:** no real external services and no production-like E2E.
- **CODE ISSUE:** none found by completed offline checks.

## 15. Remaining Risks

- The v2 indexes require reviewed deployment through the guarded migration workflow before workers
  are scaled; no index was applied here.
- Real Mongo transaction conflict behavior, S3 bucket privacy/IAM/CORS, Gemini quota/model contract,
  worker orchestration and process latency remain unverified in Prompt 14's active environment.
- Promise timeouts prevent stale completion through fencing, but underlying non-cancellable S3/PDF
  work may finish in memory after timeout; production resource limits and process supervision remain
  important.
- Queue polling is appropriate for the existing architecture and current scale; throughput and
  retention policy should be measured before increasing concurrency materially.

## 16. Final Verdict

**PASS WITH CONDITIONS**

The required async, durable, leased, fenced, bounded-retry and transaction-safe code path is present
and offline regression passes. Per the Prompt 14 verdict rules, PASS is prohibited until the v2
indexes are deployed to an explicitly isolated replica set and real S3, Gemini, transaction,
security and production-like worker E2E all pass under their explicit gates.
