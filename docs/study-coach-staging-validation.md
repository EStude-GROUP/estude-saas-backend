# Study Coach staging validation

Updated: 2026-09-14 (Asia/Saigon)

## Current verdict

`STAGING E2E BLOCKED BY ENVIRONMENT`; the configured development database is migrated.

The configured target is MongoDB Atlas database `estude` with `NODE_ENV=development`. Its
foundation backfill and v2 index migration were completed on 2026-09-14 after a logical backup,
successful local restore, and restored-copy migration rehearsal. It is not an isolated staging
database, so the mutation E2E, S3 mutation, and Gemini smoke flags remain disabled.

A temporary single-node MongoDB replica set was started directly with the installed MongoDB 7.0
server. The backup restored 5,080 documents with zero failures; the foundation backfill and index
migration both converged successfully on that copy before the Atlas development run.

## Read-only pre-flight evidence

| Item | Observed result |
| --- | --- |
| MongoDB | 8.0.32 |
| Replica set | `atlas-12fxkb-shard-0` |
| Writable primary | yes |
| Logical sessions | 30 minutes |
| Transaction prerequisites | available, not behaviorally tested |
| Expected Study Coach collections | 15 |
| Existing collections | 15 |
| Expected index checks | 66 in the current v2 manifest |
| Index state | 66 pass, 0 missing, 0 mismatch, 0 unexpected |
| Legacy StudyAnalysis index | removed only after the ObjectId-only unique partial replacement passed verification |
| Migration version | `20260913-study-coach-worker-indexes-v2`, deployed and verified twice on development |

Final development verification:

```text
npm run study-coach:db:verify -- --environment=development -> PASS (run 1)
npm run study-coach:db:verify -- --environment=development -> PASS (run 2)
```

This development result does not claim staging readiness. A separately isolated staging target and
the E2E gates below are still required before running mutation suites.

## E2E safety contract

Mutation suites can bootstrap only when all of these checks pass simultaneously:

```env
NODE_ENV=staging
STUDY_COACH_ENABLE_MUTATION_TESTS=true
STUDY_COACH_STAGING_ISOLATION_CONFIRMED=true
STUDY_COACH_STAGING_ISOLATION_EVIDENCE=<ticket/snapshot/provisioning evidence reference>
STUDY_COACH_STAGING_DATABASE=<exact DATABASE_URL database name>
STUDY_COACH_STAGING_RUN_ID=STUDY_COACH_E2E_<unique-run>
STUDY_COACH_DB_MIGRATION_VERIFIED_VERSION=20260913-study-coach-worker-indexes-v2
```

S3 and Gemini are independently opt-in:

```env
STUDY_COACH_S3_SMOKE=true
STUDY_COACH_STAGING_S3_ISOLATION_CONFIRMED=true
STUDY_COACH_STAGING_S3_BUCKET=<exact S3_BUCKET_NAME>
STUDY_COACH_AI_SMOKE=true
STUDY_COACH_INSIGHTS_ENABLED=true
```

The harness also verifies a writable replica-set primary and the critical idempotency indexes
before creating data. Full `AppModule`, real Prisma, JWT, guards, controllers, and Study Coach
services are used. The unrelated periodic session-cleanup worker alone is disabled inside the E2E
application so it cannot delete shared staging sessions.

All synthetic IDs/names use the `STUDY_COACH_E2E_` run marker. Teardown uses bounded IDs for the
created students, materials, and dependent resources; it never drops a database/collection/index
or performs an unscoped delete.

## Test inventory and current execution

`npm run test:e2e` loads `.env`, discovers `*.e2e-spec.ts`, and executed:

```text
Test Suites: 8 skipped, 1 passed, 1 of 9 total
Tests:       21 skipped, 4 passed, 25 total
```

The four executed tests validate only environment parsing and fail-closed behavior. The 21 real
integration tests were intentionally skipped because the staging gate was closed. This result is
not a real-transaction or HTTP-E2E pass.

Prepared suites cover:

- real HTTP read, flashcard, quiz, mastery, and disabled-insight contracts;
- JWT/RBAC and cross-student GET/POST ownership checks;
- real MongoDB commit and controlled rollback evidence;
- 10/20-request idempotency and concurrency flows;
- explicitly enabled S3 upload/confirm/private signed download/cleanup;
- explicitly enabled Gemini content-bundle and insight reservation smoke tests;
- p50/p95/p99/error-rate/throughput measurement at concurrency 10/20/50;
- MongoDB `executionStats` capture for critical query shapes.

## Required staging run order

1. Provision or identify a genuinely isolated staging database and bucket/prefix.
2. Record backup snapshot evidence and complete a restore drill into a non-production database.
3. Run the migration process in `docs/study-coach-database-migration.md` with all authorization
   gates; then make `npm run study-coach:db:verify` pass.
4. Set a unique run ID and the staging E2E safety variables for that process only.
5. Run `npm run test:e2e`; archive the Jest output plus safe performance/explain metric lines.
6. Verify exact fixture/object cleanup. Clear all affirmative mutation/smoke variables afterward.

## Backup and restore

No Atlas backup inventory or snapshot timestamp was available, and no staging restore drill was
authorized or executed.

```text
BACKUP UNVERIFIED
RESTORE UNVERIFIED
```
