# Study Coach local full-stack integration validation

Updated: 2026-09-13 (Asia/Saigon)

## 1. Executive Summary

The local Study Coach critical path is **PASS WITH CONDITIONS**. A dedicated MongoDB 7.0.4
single-node replica set was created at `127.0.0.1:27018` with database
`estude_study_coach_test`. Real NestJS, HTTP, JWT, guards, Prisma, MongoDB transactions, ownership,
idempotency, concurrency, reads, flashcards, quizzes, mastery, and controlled insight-failure paths
were executed. The final full core run passed 7 enabled suites and 23 tests; the subsequently
extended HTTP, security, and controlled-AI suites also passed independently.

No operation mutated the configured Atlas host. S3 and real Gemini remain **BLOCKED** because no
isolated bucket was proven and no AI smoke opt-in was supplied. Browser automation was unavailable,
so authenticated visual workflows are **NOT RUN**, while all four HTTP services/routes were started
and reached. This is local integration evidence, not production-release approval.

| Area | Local Ready | Executed | Result |
| --- | ---: | ---: | --- |
| Backend startup | Yes | Yes | PASS (`/health` 200 on isolated backend) |
| Student frontend | Yes | Yes | PASS startup/route; browser workflow NOT RUN |
| Teacher frontend | Yes | Yes | PASS startup/login route; browser login NOT RUN |
| Admin frontend | Yes | Yes | PASS startup/login route; browser login NOT RUN |
| JWT | Yes | Yes | PASS |
| RBAC | Yes | Yes | PASS |
| IDOR | Yes | Yes | PASS |
| Material API | Yes | Yes | PASS |
| Knowledge Map | Yes | Yes | PASS |
| Flashcard | Yes | Yes | PASS |
| Quiz | Yes | Yes | PASS |
| Mastery | Yes | Yes | PASS |
| Insights | Partial | Yes | PASS disabled/failure/dedup; real Gemini BLOCKED |
| Mongo transaction | Yes | Yes | PASS core writes; insight rollback NOT RUN |
| Idempotency | Yes | Yes | PASS |
| Concurrency | Yes | Yes | PASS |
| S3 | No isolated bucket | No | BLOCKED |
| Gemini | Configured, not opted in | No real call | BLOCKED |
| Performance | Yes | Yes | PASS local smoke |
| Explain | Yes | Yes | PASS; no COLLSCAN |
| Backup | Not applicable to new ephemeral DB | No | NOT RUN |

## 2. Environment

Safe preflight summary (secrets and connection strings omitted):

| Item | Observed value |
| --- | --- |
| Original `NODE_ENV` | `development` |
| Original database | `estude` |
| Original host classification | Atlas / unknown isolation |
| Local test database | `estude_study_coach_test` |
| Local host | loopback, port 27018 |
| Local replica set | `studyCoachLocalRs`, writable primary |
| MongoDB | 7.0.4; logical sessions 30 minutes |
| Node / npm | 23.6.0 / 10.9.2 |
| S3 | `estude-resource-final`, `ap-southeast-1`; isolation unverified |
| Gemini | Configuration present; smoke opt-in false/absent |
| Mutation flag | absent in `.env`; enabled process-only for isolated local E2E |
| Insights | false by default; enabled process-only for controlled provider test |

The E2E process used `NODE_ENV=staging` only to satisfy the existing fail-closed mutation harness.
The actual target remained a local, dedicated test database.

## 3. Local Services

- Backend: a dedicated `npm run start` instance used the local database on port 5001. Health returned
  200; protected capability returned 401 without/malformed JWT. A pre-existing process occupied port
  5000 and was treated as unknown/read-only.
- Student: `npm run serve:student` reached `/student/study-coach` with HTTP 200 on port 3002.
- Teacher: `npm run serve:teacher` started on port 3001; `/teacher/login` resolved to the login page
  with HTTP 200.
- Admin: port 3000 was already occupied. A separate validation instance used port 3003 and an
  isolated `.next-admin-validation` directory; `/admin/login` resolved to `/login` with HTTP 200.
- Starting Student and Teacher simultaneously initially exceeded local memory. Running them one at a
  time succeeded, so simultaneous four-service capacity is a local resource condition, not an
  observed route defect.
- Validation-owned web/backend processes were stopped. The generated admin validation cache was
  removed; it is fully regenerable. Pre-existing processes on ports 3000/5000 were not touched.

## 4. Database Safety

The configured Atlas database was classified unknown and received no migration, fixture, cleanup,
backfill, index, or write command. The test replica set used a isolated storage under
`.local/study-coach-mongo-rs`.

The approved migration was applied only to the new local database. Final read-only audit reported:

- 15/15 expected collections present;
- 64/64 expected v1 index checks passing at the time of that run;
- zero missing, mismatched, or unexpected managed indexes;
- zero integrity conflicts;
- transaction prerequisites PASS;
- migration plan `READY`, zero actions, zero mutations.

This historical result predates the two additive asynchronous-worker indexes in
`20260913-study-coach-worker-indexes-v2`; it is not v2 deployment verification.

The test database was new and ephemeral, so backup/restore was **NOT RUN**. This does not satisfy any
future Atlas staging backup or restore-drill requirement.

## 5. HTTP E2E

**PASS.** Tests used Supertest against the real Nest application with real JWT, controller, guards,
services, Prisma, and MongoDB. No critical service or persistence mock was used.

Evidence:

- final full gated run: 7 enabled suites, 23 passed, 0 failed; 3 suites/4 tests skipped by external
  integration flags;
- extended HTTP run: 1 suite, 6 passed, including ratings 1-4 and client-owned score rejection;
- extended security run: 1 suite, 4 passed;
- controlled AI-failure run: 1 suite, 1 passed with 10 concurrent HTTP requests.

Materials list/detail, knowledge map, capability, flashcards, due queue, quizzes, attempts, answers,
submit/result, mastery, and insight read/disabled behavior all traversed HTTP.

## 6. Authentication / Authorization / IDOR

**PASS.** Missing, malformed, and expired JWTs returned 401. A Student JWT reached the capability
endpoint; Teacher and Admin JWTs returned 403 under the current RBAC contract.

Student B received 404, without owner/existence leakage, for Student A's material, knowledge map,
flashcard, flashcard review, quiz bank start, attempt detail, answer, submit, result, and concept
mastery. Responses were checked not to expose Student A's ID, answer keys, `alpha`, or `beta`.

## 7. Student UI

**PASS for startup/route; NOT RUN for browser workflow.** The real Next.js student server returned
200 for `/student/study-coach`. The production build contains Study Coach home, mastery, and insights
routes. Thirteen Study Coach component/state tests passed, including real-client contract handling,
flashcard retry/resume, quiz lifecycle, mastery rendering, and insight disabled/fallback states.

No browser automation tool or interactive authenticated browser session was available. Visual
rendering, click-through, and browser-to-live-API mutation are therefore not claimed as PASS.

## 8. Teacher UI

**PASS for startup/login route; NOT RUN for login workflow.** The Teacher portal returned 200 after
its login redirect. Real HTTP RBAC independently proved a Teacher token cannot acquire Student Study
Coach capability (403). No authenticated browser session or credential-driven login was run.

## 9. Admin UI

**PASS for startup/login route; NOT RUN for login workflow.** A dedicated Admin validation server
returned 200 at the login destination. Real HTTP RBAC independently proved an Admin token cannot
acquire Student Study Coach capability (403). No Student-owned Study Coach UI was added.

## 10. Flashcard

**PASS.** Real HTTP covered list, due, detail, review, and post-review due state. Ratings 1, 2, 3,
and 4 each returned 201 and persisted exactly one LearningEvent; ReviewSchedule existed after the
sequence. Real transaction tests proved atomic event/schedule commit and controlled rollback.

Concurrent duplicate review batches of 10 and 20 returned no 5xx, persisted one logical event, and
advanced the schedule once per unique logical review.

## 11. Quiz

**PASS.** Real HTTP covered bank list, start, attempt, answer, submit, result, and mastery update.
Question snapshots did not expose `correctOptionIndexes`. Payloads attempting to control `score`,
`isCorrect`, or question selection returned 400; clean requests were server-graded correctly.

Concurrent duplicate answer and submit batches at 10 and 20 requests persisted one logical event.
The observed MongoDB write conflicts led to bounded transaction retry (8 attempts with capped
backoff) in flashcard and quiz services; the repeated real concurrency runs then passed without 5xx.

## 12. Mastery

**PASS.** List and concept-detail endpoints returned server-calculated `masteryScore`,
`evidenceCount`, state, and target difficulty. They did not expose Bayesian `alpha`/`beta` or another
student's records. A correct quiz answer produced one evidence item and one correct evidence item.
Database-level transaction assertions also verified attempt/evidence counts and rollback invariants.

## 13. Insights

**PARTIAL PASS.** With the default feature flag false, reads/capabilities represented the disabled
state and generation returned the expected 503. With insights enabled only for a controlled local
test, 10 concurrent requests created one deterministic reservation/StudyAnalysis, invoked the sole
mocked provider boundary once, persisted one safe FAILED fallback, deduplicated replay, returned 404
cross-student, and did not persist the raw provider error.

Real Gemini success generation is **BLOCKED**, so AI-quality and real token-usage behavior remain
unverified.

## 14. Mongo Transactions

**PASS for core learning writes.** On the real replica set:

- flashcard review committed LearningEvent + ReviewSchedule atomically;
- injected failure rolled both flashcard writes back to the exact before state;
- quiz answer committed snapshot answer + LearningEvent + ConceptMastery;
- injected quiz failure restored attempt and mastery and left no event;
- quiz submit committed its final status/event.

Insight failure reservation consistency was exercised, but a separate injected in-transaction
insight rollback was **NOT RUN**.

## 15. Idempotency

**PASS.** Duplicate `clientEventId` tests on the real database proved one logical flashcard event,
one schedule transition, one quiz answer event, and one submit event. Ten simultaneous insight
generation requests shared one persisted reservation and one provider invocation. Real Gemini
content-generation idempotency remains **BLOCKED** with the external smoke.

## 16. Concurrency

**PASS for local core flows.** Flashcard review, quiz answer, and quiz submit passed batches of 10 and
20 concurrent duplicate HTTP requests without 5xx after bounded transient-transaction retries were
added. Performance smoke also exercised quiz mutations at 10/20/50 with zero HTTP error rate.
Controlled insight reservation passed 10 concurrent requests. Gemini itself was not load-tested.

## 17. S3

**BLOCKED.** S3 configuration exists, but the configured bucket was not proven isolated. No object,
presigned URL, upload, download, or delete request was issued. The synthetic-PDF S3 suite remains
gated by explicit bucket-name and isolation confirmation.

## 18. Gemini

**BLOCKED for real provider calls; PASS for controlled failure handling.** Gemini configuration is
present, but `STUDY_COACH_AI_SMOKE=true` was not authorized and no real document/student data was
sent. The controlled provider-failure path used synthetic data and mocked only the external provider
boundary; the complete HTTP/JWT/Prisma/Mongo path remained real and passed without partial records or
secret/error leakage.

## 19. Performance

**PASS as LOCAL DEVELOPMENT PERFORMANCE only.** All measurements had error rate 0. Values are
`p50/p95/p99 milliseconds; throughput requests/second`.

| Operation | C10 | C20 | C50 |
| --- | --- | --- | --- |
| materials | 322.49/338.53/338.53; 29.36 | 621.13/649.45/653.52; 30.49 | 1132.97/1198.13/1200.64; 41.56 |
| material detail | 219.41/234.15/234.15; 42.34 | 533.71/566.34/567.95; 35.11 | 1013.86/1072.59/1079.31; 46.24 |
| knowledge map | 267.83/279.96/279.96; 35.52 | 486.61/507.66/511.24; 38.95 | 1511.82/1569.90/1572.10; 31.74 |
| flashcards | 216.36/222.28/222.28; 44.64 | 405.73/424.62/425.68; 46.78 | 1078.52/1175.53/1177.94; 42.29 |
| due queue | 222.40/229.58/229.58; 42.62 | 409.90/433.46/434.65; 45.45 | 1334.87/1391.40/1393.60; 35.69 |
| mastery | 206.10/210.79/210.79; 46.87 | 382.97/403.51/404.72; 49.08 | 1041.91/1111.67/1117.14; 44.54 |
| insights read | 560.01/576.64/576.64; 17.21 | 733.14/749.88/754.45; 26.46 | 1871.96/1935.38/1938.73; 25.76 |
| quiz start | 619.71/642.94/642.94; 15.43 | 929.35/955.00/956.65; 20.79 | 2391.75/2460.56/2463.08; 20.28 |
| quiz answer | 528.57/544.64/544.64; 18.30 | 973.18/998.99/1002.21; 19.91 | 2494.16/2572.42/2573.87; 19.41 |
| quiz submit | 480.93/488.40/488.40; 20.39 | 715.87/740.30/741.87; 26.89 | 1731.13/1807.45/1812.89; 27.55 |

No production SLA conclusion should be drawn from these single-machine development results.

## 20. Explain Plans

**PASS with follow-up observation.** All tested shapes used IXSCAN; no COLLSCAN occurred.

| Query | Main stages | Docs / keys | Time |
| --- | --- | ---: | ---: |
| materials ownership/sort | SORT, FETCH, IXSCAN | 3 / 3 | 1 ms |
| flashcard due queue | SORT, FETCH, IXSCAN | 0 / 0 | 1 ms |
| mastery by student | SORT, FETCH, IXSCAN | 0 / 0 | 1 ms |
| mastery by concept | FETCH, IXSCAN | 0 / 0 | 1 ms |
| insights by scope | SORT, FETCH, IXSCAN | 0 / 0 | 2 ms |
| knowledge map version | FETCH, IXSCAN, SORT | 1 / 1 | 1 ms |
| quiz lookup | SORT, FETCH, IXSCAN | 1 / 1 | 1 ms |

Several plans retain an in-memory SORT for the deterministic secondary ordering. Per prompt, no new
index was added; this is a report-only production-volume follow-up.

## 21. Regression

- Backend unit: 46 suites, 411 tests PASS.
- Backend Study Coach full E2E: 7 enabled suites, 23 tests PASS; external gated tests skipped.
- Targeted HTTP: 6/6 PASS; security: 4/4 PASS; controlled AI failure: 1/1 PASS.
- Backend lint, build, and `tsc --noEmit`: PASS.
- Prisma schema validate: PASS.
- Frontend Study Coach tests: 13/13 PASS.
- Frontend lint, build (69 routes), and final `tsc --noEmit`: PASS.

One frontend `tsc` invocation ran concurrently with `next build` and temporarily observed files being
replaced under `.next/types`; the same command passed after build completed. This was a command
coordination artifact, not a source failure.

## 22. Prisma Generate

**PASS after lock owner isolation.** The initial standalone generate hit Windows EPERM. Module-handle
inspection identified PID 3852, created by this validation run, as the exact process loading
`query_engine-windows.dll.node`. Only that PID was stopped; `npx.cmd prisma generate` then generated
Prisma Client 6.19.3 successfully.

A separate pre-existing Nest watcher later loaded the DLL again, causing `npm run dev`'s `predev`
generate to fail even though its existing backend child was reachable. The safe operational sequence
is to stop backend/test watchers, run generate once, then restart. No engine file was force-deleted.

## 23. Remaining Blockers

1. **BLOCKED:** no confirmed isolated S3 bucket/prefix; S3 smoke not executed.
2. **BLOCKED:** no explicit Gemini smoke opt-in; real content and insight generation not executed.
3. **NOT RUN:** authenticated browser interactions for Student, Teacher, and Admin; no browser tooling
   or safe UI credentials were available.
4. **NOT RUN:** Atlas staging backup/restore drill and migration; the configured Atlas target remains
   unclassified and untouched.
5. **CONDITION:** simultaneous Next dev portals exceeded available local memory; sequential startup
   works. Capacity should be rechecked on the intended developer/staging host.
6. **FOLLOW-UP:** in-memory SORT stages should be measured with production-like data before changing
   indexes.

## 24. Files Changed

Changes made during this local validation phase:

- `prisma/migrate-study-coach-indexes.ts`: safe `$indexStats` fallback for Prisma's MongoDB 7 partial
  index deserialization failure.
- `src/modules/study-coach/application/services/study-coach-flashcard.service.ts`: bounded transient
  transaction retry/backoff.
- `src/modules/study-coach/application/services/study-coach-quiz.service.ts`: increased bounded retry
  attempts and backoff.
- `test/study-coach/staging-harness.ts`: sequential pristine-database identity bootstrap.
- `test/study-coach/http.e2e-spec.ts`: correct forbidden-field expectations, public mastery contract,
  and ratings 1-4 persistence coverage.
- `test/study-coach/security.e2e-spec.ts`: expanded Knowledge Map and quiz-result IDOR coverage.
- `test/study-coach/ai-failure.e2e-spec.ts`: controlled provider failure plus 10-request reservation
  concurrency/deduplication.
- `docs/study-coach-local-integration-validation.md`: this evidence report.

The repository already contained a large uncommitted Study Coach implementation from earlier phases;
those unrelated/pre-existing changes were preserved. Next's temporary edit to `tsconfig.json` was
reverted exactly. The generated `.next-admin-validation` cache was deleted and can be regenerated.

## 25. Commands Executed

Representative commands (secrets and full database URLs omitted):

```text
environment/config inspection via rg/Get-Content
local port/service/process inspection via Get-NetTCPConnection/netstat/Get-Process
mongod --dbpath <workspace-local> --port 27018 --replSet studyCoachLocalRs
npm run study-coach:db:audit
npm run study-coach:db:migrate       # local ephemeral database only, gated confirmation
npm run study-coach:db:verify        # repeated local verification
node ... jest --config test/jest-e2e.json --runInBand test/study-coach
node ... jest ... http.e2e-spec.ts
node ... jest ... security.e2e-spec.ts
node ... jest ... ai-failure.e2e-spec.ts
npm test -- --runInBand
npm run lint
npm run build
npx tsc --noEmit
npx prisma validate
npx prisma generate
npm run test:study-coach
npm run serve:student
npm run serve:teacher
npm run start                     # isolated backend on port 5001
npx cross-env ... next dev -p 3003 # isolated Admin validation dist/port
Invoke-WebRequest health/login/route and protected 401 probes
```

S3/Gemini commands were intentionally not executed. No Atlas mutation command was executed.

## 26. Final Verdict

**PASS WITH CONDITIONS** for local Study Coach backend/HTTP/database integration.

There is no remaining observed critical application defect in the executed scope: transaction
conflicts were fixed and rerun successfully; auth/RBAC/IDOR, grading, mastery, persistence,
idempotency, cleanup, and core regression passed. Production/staging release is **not yet fully
verified** until isolated S3 and real Gemini smoke tests, authenticated browser workflows, and the
staging backup/migration runbook are executed in their approved environments.
