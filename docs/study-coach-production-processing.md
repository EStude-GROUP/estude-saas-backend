# Study Coach Production Processing

## 1. Architecture

Study Coach remains part of the NestJS modular monolith. The HTTP application and the standalone
worker share `StudyCoachModule`, Prisma models, S3 storage, PDF extraction, Gemini generation,
validation, and bundle persistence. They run as separate processes:

```text
Browser -> Nest HTTP -> AiGenerationJob (MongoDB)
                              |
                              v
                    standalone worker
                 S3 -> PDF -> Gemini -> Mongo transaction
                              |
                              v
                  existing Study Coach read APIs
```

No Redis, BullMQ, second job model, second S3 client, or second Gemini client was introduced.

## 2. HTTP process flow

`POST /api/v1/study-coach/materials/:id/process` authenticates the student, verifies ownership and
upload `READY`, verifies the active subject, performs S3 `HEAD`, validates the private object's
size/type, derives an immutable source fingerprint, then atomically creates or reuses an
`AiGenerationJob`. It marks the material `PROCESSING` and returns the existing job response shape.
It does not download PDF bytes, extract text, call Gemini, validate output, or persist a bundle.

Repeated requests for the same material, S3 object identity, content version, prompt, schema,
provider, model, and generation profile reuse one logical job. Existing pre-worker completed jobs
without `sourceFingerprint` are reused only when S3 `LastModified` predates the completed material.

## 3. Worker flow

Run one or more standalone processes with:

```bash
npm run study-coach:worker
# compiled deployment
npm run study-coach:worker:prod
```

Each process polls MongoDB, conditionally claims one eligible content-bundle job, validates the
material and S3 object again, downloads the private PDF once, extracts its text layer, normalizes
at most 250,000 characters, computes SHA-256, chunks deterministically, calls Gemini once, runs Zod
and semantic/provenance validation, and commits the complete bundle in one transaction. The HTTP
server never starts an embedded worker.

SIGTERM/SIGINT stops new claims. The current bounded operation is allowed to finish; if the process
dies or loses its lease, another worker can reclaim it after expiry.

## 4. AiGenerationJob lifecycle

```text
PENDING --atomic conditional claim--> PROCESSING --transaction--> COMPLETED
                                      |
                                      +-- transient --> FAILED(retryable,nextAttemptAt)
                                      |                   |
                                      |                   +--> PROCESSING (max 3 attempts)
                                      +-- permanent/exhausted --> FAILED

PROCESSING + expired lease --> PROCESSING with a new leaseToken/leaseOwner
```

`attempts`, `leaseUntil`, `leaseOwner`, `leaseToken`, `heartbeatAt`, and `nextAttemptAt` support the
durable queue. A cryptographically random lease token is the fencing token. Heartbeat, content
binding, failure transition, and transaction completion require that token.

## 5. S3 security model

- The browser receives only a short-lived signed PUT URL; public ACLs and public object URLs are
  not used.
- AWS credentials and the raw S3 key remain backend-only. Read API DTOs omit `s3Key`.
- Keys are generated server-side under `study-coach/{studentId}/...`; both HTTP and worker validate
  the owner prefix and use the exact key stored on the owned `LearningMaterial`.
- Confirm, enqueue, and worker processing validate object size and `application/pdf`; processing
  enforces 1 byte through 50 MB.
- Production IAM should grant the HTTP/worker role only the required bucket/prefix operations.
  Bucket Public Access Block, default encryption, versioning, lifecycle, CORS for signed PUT, and
  access logging are deployment controls and must be verified outside this repository.

## 6. Gemini integration

The worker reuses `GeminiQuestionService` through `GeminiStudyCoachContentGenerator`. It requests
structured JSON with the existing versioned prompt/schema and explicitly sets provider attempts to
one, preventing an SDK retry or repair call from turning one job attempt into multiple AI calls.
The system instruction treats metadata and PDF chunks as untrusted data and forbids following
embedded instructions, accessing secrets, using URLs, or revealing prompts.

Only document metadata and deterministic chunks are sent. JWTs, passwords, AWS credentials,
database records, and unrelated learning history are excluded. Logs never include the raw PDF,
prompt, or model output.

## 7. Retry, lease, and idempotency

The runtime maximum is clamped to three and configuration validation rejects values above three.
Transient S3/network errors, Gemini 429/5xx/timeouts, and persistence errors receive exponential
bounded retry scheduling. Invalid/empty/unsupported PDF, missing subject/object, invalid AI output,
semantic/provenance failure, and stale lease do not retry.

Lease heartbeat runs below half the configured lease. The transaction first renews/fences the job
and its final job update also matches the same token. A reclaimed stale worker therefore cannot
create or finalize a bundle. Deterministic artifact ObjectIds plus unique map/version and job
idempotency constraints add a second protection against duplicates.

## 8. Transaction model

One MongoDB interactive transaction writes KnowledgeMap, KnowledgeTopic, KnowledgeConcept,
KnowledgeConceptRelation, Flashcard, shared Question, shared Exam, and the final job/material state.
It starts with a lease fence and commits only after every artifact write succeeds. A middle failure
aborts all writes. MongoDB must be a transaction-capable replica set.

`AiGenerationJob.processingMetrics` stores S3, PDF, Gemini, validation, transaction, and total
durations where available. Provider token usage remains in `usage`; only safe IDs, versions,
duration, attempt, status, provider/model, hash prefix, and failure code are logged.

## 9. Environment variables

Required existing service configuration: `DATABASE_URL`, AWS credential chain variables,
`AWS_REGION`, `S3_BUCKET_NAME`, `GEMINI_API_KEY`, and `LLM_MODEL`.

Worker controls:

| Variable | Default | Constraint |
| --- | ---: | --- |
| `STUDY_COACH_JOB_MAX_ATTEMPTS` | 3 | 1..3; runtime also clamps to 3 |
| `STUDY_COACH_JOB_LEASE_MS` | 300000 | >= 5000 |
| `STUDY_COACH_JOB_HEARTBEAT_MS` | 30000 | >= 1000 and capped below half lease |
| `STUDY_COACH_JOB_POLL_MS` | 1000 | >= 100 |
| `STUDY_COACH_JOB_RETRY_BASE_MS` | 15000 | >= 1000; exponential backoff with jitter |
| `STUDY_COACH_S3_TIMEOUT_MS` | 30000 | >= 1000 |
| `STUDY_COACH_PDF_TIMEOUT_MS` | 60000 | >= 1000 |
| `STUDY_COACH_GEMINI_TIMEOUT_MS` | 120000 | >= 1000 |
| `STUDY_COACH_TRANSACTION_TIMEOUT_MS` | 30000 | >= 1000 |

## 10. Local development

Use a dedicated replica set and test database, such as `studyCoachLocalRs` and
`estude_study_coach_test`. Never point mutation tests at an unclassified Atlas URL. Generate the
Prisma client, start HTTP and worker in separate terminals, and verify the v2 indexes through the
read-only audit before any authorized migration:

```bash
npm run prisma:generate
npm run study-coach:db:audit
npm run start:dev
npm run study-coach:worker
```

Schema/index changes are deployment work. Do not run `prisma db push` against Atlas or an unknown
environment.

## 11. Staging smoke test

Commands are explicit and fail closed through the existing staging gates:

```bash
npm run test:study-coach:integration
npm run test:study-coach:s3-smoke
npm run test:study-coach:gemini-smoke
```

Mongo mutation requires `NODE_ENV=staging`, mutation opt-in, a declared matching isolated database,
isolation evidence, unique run ID, and verified index migration. S3 additionally requires the
isolated bucket flags. Gemini requires explicit AI opt-in and uses only a small synthetic PDF.
Absence of any gate means NOT RUN/BLOCKED, never a mock-based real-service pass.

## 12. Failure recovery

- A retryable failed job is shown as processing while it waits for `nextAttemptAt`.
- A terminal failure sets the material to `FAILED` with a safe allow-listed error code.
- Operators can inspect IDs, attempts, lease timestamps, safe failure code, and timings without
  reading source content.
- A crashed worker needs no manual unlock; lease expiry permits reclaim.
- An exhausted or deterministic failure is not silently regenerated by repeated HTTP requests.
  Reprocessing requires a new source identity/content version or an explicit future operator flow.

## 13. Rollback considerations

Deploy the Prisma client/schema-compatible application and the two additive indexes before scaling
workers. The v2 migration manifest is `20260913-study-coach-worker-indexes-v2`; it adds the worker queue polling
and source-fingerprint indexes and must be applied only through the guarded migration command after
backup/restore and isolation checks. Existing documents tolerate absent new nullable lease fields.

To roll back worker deployment, stop worker processes first and keep the HTTP enqueue endpoint from
accepting new work (deployment/config routing). In-flight jobs safely become reclaimable when a
compatible worker returns. Do not drop new fields/indexes during an application rollback; they are
additive and older code ignores them. Never delete generated artifacts to repair state because
historical attempts and learning events may reference them.
