# Study Coach database migration

Migration: `20260913-study-coach-worker-indexes-v2`

This runbook is the operational authority for Study Coach index deployment. The
command is read-only by default, never runs at application startup, never changes
documents, and never removes an unexpected index. Do not substitute `prisma db
push` for this process.

## Current state

Migration v2 was applied to the MongoDB Atlas development database `estude` on
2026-09-14. Before mutation, a compressed logical backup was created and all
5,080 documents were restored successfully into a local validation database
with zero restore failures. The foundation backfill and the complete index
migration were exercised on that restored single-node replica set first.

The remote foundation backfill updated 7 learning materials, 10 exams, 7
teacher-AI questions, 7 exam attempts, and 4 study analyses. Its immediate
read-only rerun reported zero remaining records in every category.

Final verification was run twice against MongoDB 8.0.32 on replica set
`atlas-12fxkb-shard-0`:

```text
Expected indexes       66
PASS                    66
MISSING                  0
MISMATCH                 0
UNEXPECTED               0
Integrity checks FAIL    0
Existing target collections (of 15) 15
Verification runs        2 PASS
```

Atlas omits the optional `spec` field from `$indexStats`. The migration verifier
therefore uses the official MongoDB driver as the lossless fallback whenever
Prisma cannot deserialize a `listIndexes` response containing a `$type` partial
filter. The partial replacement was verified as unique and ObjectId-only before
the legacy global index was removed.

The legacy `study_analyses_attempt_id_key` has global uniqueness semantics. The
application model makes `attempt_id` optional, so the manually managed target is:

```javascript
{
  key: { attempt_id: 1 },
  name: "study_analyses_attempt_id_present_unique",
  unique: true,
  partialFilterExpression: { attempt_id: { $type: "objectId" } }
}
```

This preserves uniqueness for real attempt references without applying it to
documents where the optional field is absent or null. It is intentionally not a
Prisma `@unique`, because Prisma's MongoDB schema cannot express this partial
filter.

## Expected index inventory

Every unspecified option means `unique=false`, `sparse=false`, no partial filter,
no TTL, and default/simple collation. Field order is significant. `_id_` is a
MongoDB system index and is not listed. The executable manifest is
`src/database/migrations/study-coach-index-migration.ts`.

```text
learning_materials
  U  learning_materials_s3_key_key {s3_key:1}
  -  learning_materials_topic_id_status_deleted_at_idx {topic_id:1,status:1,deleted_at:1}
  -  learning_materials_teacher_id_deleted_at_idx {teacher_id:1,deleted_at:1}
  -  learning_materials_owner_id_purpose_deleted_at_idx {owner_id:1,purpose:1,deleted_at:1}
  -  learning_materials_content_hash_idx {content_hash:1}
  -  learning_materials_keyword_idx {keyword:1}

knowledge_maps
  U  knowledge_maps_document_id_version_key {document_id:1,version:1}
  -  knowledge_maps_document_id_status_idx {document_id:1,status:1}
  -  knowledge_maps_generation_job_id_idx {generation_job_id:1}

knowledge_topics
  U  knowledge_topics_knowledge_map_id_stable_key_key {knowledge_map_id:1,stable_key:1}
  -  knowledge_topics_knowledge_map_id_order_idx {knowledge_map_id:1,order:1}
  -  knowledge_topics_document_id_idx {document_id:1}
  -  knowledge_topics_parent_topic_id_idx {parent_topic_id:1}

knowledge_concepts
  U  knowledge_concepts_document_id_stable_key_version_key {document_id:1,stable_key:1,version:1}
  -  knowledge_concepts_topic_id_status_idx {topic_id:1,status:1}
  -  knowledge_concepts_document_id_version_idx {document_id:1,version:1}

knowledge_concept_relations
  U  knowledge_concept_relations_from_concept_id_to_concept_id_type_key {from_concept_id:1,to_concept_id:1,type:1}
  -  knowledge_concept_relations_document_id_idx {document_id:1}
  -  knowledge_concept_relations_to_concept_id_type_idx {to_concept_id:1,type:1}

flashcards
  -  flashcards_document_id_concept_id_idx {document_id:1,concept_id:1}
  -  flashcards_concept_id_status_idx {concept_id:1,status:1}

learning_events
  U  learning_events_student_id_client_event_id_key {student_id:1,client_event_id:1}
  -  learning_events_student_id_created_at_idx {student_id:1,created_at:1}
  -  learning_events_student_id_concept_id_created_at_idx {student_id:1,concept_id:1,created_at:1}
  -  learning_events_document_id_created_at_idx {document_id:1,created_at:1}
  -  learning_events_event_type_mastery_processed_at_created_at_idx {event_type:1,mastery_processed_at:1,created_at:1}

concept_masteries
  U  concept_masteries_student_id_concept_id_key {student_id:1,concept_id:1}
  -  concept_masteries_student_id_mastery_score_idx {student_id:1,mastery_score:1}
  -  concept_masteries_student_id_next_review_at_idx {student_id:1,next_review_at:1}

review_schedules
  U  review_schedules_student_id_flashcard_id_key {student_id:1,flashcard_id:1}
  -  review_schedules_student_id_next_review_at_idx {student_id:1,next_review_at:1}

recommendations
  -  recommendations_student_id_status_priority_idx {student_id:1,status:1,priority:1}
  -  recommendations_student_id_document_id_status_idx {student_id:1,document_id:1,status:1}
  -  recommendations_source_analysis_id_idx {source_analysis_id:1}

ai_generation_jobs
  U  ai_generation_jobs_idempotency_key_key {idempotency_key:1}
  -  ai_generation_jobs_document_id_status_idx {document_id:1,status:1}
  -  ai_generation_jobs_document_id_source_fingerprint_prompt_version_idx {document_id:1,source_fingerprint:1,prompt_version:1}
  -  ai_generation_jobs_kind_status_next_attempt_at_created_at_idx {kind:1,status:1,next_attempt_at:1,created_at:1}
  -  ai_generation_jobs_owner_student_id_status_created_at_idx {owner_student_id:1,status:1,created_at:1}
  -  ai_generation_jobs_status_lease_until_idx {status:1,lease_until:1}

exams
  -  exams_teacher_id_deleted_at_idx {teacher_id:1,deleted_at:1}
  -  exams_kind_owner_student_id_deleted_at_idx {kind:1,owner_student_id:1,deleted_at:1}
  -  exams_source_material_id_kind_idx {source_material_id:1,kind:1}
  -  exams_class_id_idx {class_id:1}
  -  exams_status_published_idx {status:1,published:1}
  -  exams_keyword_idx {keyword:1}

questions
  -  questions_teacher_id_deleted_at_idx {teacher_id:1,deleted_at:1}
  -  questions_owner_student_id_origin_deleted_at_idx {owner_student_id:1,origin:1,deleted_at:1}
  -  questions_subject_id_idx {subject_id:1}
  -  questions_topic_id_idx {topic_id:1}
  -  questions_difficulty_idx {difficulty:1}
  -  questions_type_idx {type:1}
  -  questions_generated_question_id_idx {generated_question_id:1}
  -  questions_source_material_id_idx {source_material_id:1}
  -  questions_generation_job_id_idx {generation_job_id:1}
  -  questions_keyword_idx {keyword:1}

exam_attempts
  U  exam_attempts_exam_id_student_id_created_at_key {exam_id:1,student_id:1,created_at:1}
  -  exam_attempts_exam_id_idx {exam_id:1}
  -  exam_attempts_expires_at_status_idx {expires_at:1,status:1}
  -  exam_attempts_student_id_status_idx {student_id:1,status:1}

study_analyses
  -  study_analyses_student_id_scope_type_generated_at_idx {student_id:1,scope_type:1,generated_at:1}
  -  study_analyses_student_id_subject_id_generated_at_idx {student_id:1,subject_id:1,generated_at:1}
  -  study_analyses_exam_id_idx {exam_id:1}
  -  study_analyses_student_id_document_id_generated_at_idx {student_id:1,document_id:1,generated_at:1}
  -  study_analyses_student_id_input_hash_idx {student_id:1,input_hash:1}
  UP study_analyses_attempt_id_present_unique {attempt_id:1}
     partialFilterExpression={attempt_id:{$type:"objectId"}}
```

Legend: `U` unique; `UP` unique partial; `-` non-unique. Total expected:
66 indexes across 15 collections.

## Preconditions

All conditions below are mandatory before `--apply`:

1. The connection target and database name are independently confirmed.
2. `--environment` is explicitly `development`, `test`, `staging`, or
   `production`; it must describe the actual target rather than a less strict
   environment chosen only to bypass a gate.
3. The operator has DDL permission and change authorization. Production also
   requires `STUDY_COACH_DB_MIGRATION_PRODUCTION_AUTHORIZED=YES` from its change
   owner.
4. MongoDB reports a writable primary, replica-set name, and logical sessions.
5. Every conflict check returns zero.
6. For non-ephemeral targets, a snapshot exists and a restore was successfully
   rehearsed. A backup that has never been restore-tested does not satisfy the gate.
7. The application write path is quiesced or the change window owner has accepted
   the race between preflight and index creation.
8. The exact confirmation string is supplied.

Only a clearly named `test`/`integration`/`e2e` database may use the ephemeral
exception, and only when it is explicitly declared disposable.

## Conflict checks

The audit command runs machine-readable aggregate checks without returning record
keys or PII:

- duplicate groups for every expected unique index, including LearningEvent
  `(student_id, client_event_id)`, ConceptMastery `(student_id, concept_id)`,
  ReviewSchedule `(student_id, flashcard_id)`, AI job `idempotency_key`, and
  ObjectId-only StudyAnalysis `attempt_id`;
- missing required identity/version fields;
- present reference fields with non-ObjectId BSON types;
- orphaned document/map/topic/concept/flashcard references used by Study Coach.

Any non-zero result blocks every mutation. Do not repair or delete records from
this command. Export affected identifiers using a separately approved, access-
controlled incident process.

## Migration steps

### 1. Read-only audit

```powershell
npm run study-coach:db:audit -- --environment=staging
```

Review the JSON result: environment, database name, server prerequisites,
collection inventory, `PASS/MISMATCH/MISSING/UNEXPECTED` index states, integrity
checks, and deterministic action plan. `UNEXPECTED` indexes are reported and kept.

### 2. Read-only release verification

```powershell
npm run study-coach:db:verify -- --environment=staging
```

This exits non-zero unless all expected semantics and integrity checks pass and
the obsolete legacy index is absent.

### 3. Establish recovery and change control

Record snapshot identifier, start/end time, retention, restore destination,
successful restore evidence, approver, operator, and maintenance window in the
change ticket. Do not store credentials in the ticket or command output.

### 4. Set one-shot gates and apply

PowerShell example for database `estude-staging`:

```powershell
$env:STUDY_COACH_DB_MIGRATION_ENVIRONMENT='staging'
$env:STUDY_COACH_DB_MIGRATION_TARGET='estude-staging'
$env:STUDY_COACH_DB_MIGRATION_AUTHORIZED='YES'
$env:STUDY_COACH_DB_MIGRATION_BACKUP_VERIFIED='YES'
$env:STUDY_COACH_DB_MIGRATION_RESTORE_VERIFIED='YES'
$env:STUDY_COACH_DB_MIGRATION_CONFIRM='APPLY:estude-staging:20260913-study-coach-worker-indexes-v2'
npm run study-coach:db:migrate -- --environment=staging
```

The command creates only missing indexes with replica-set commit quorum. A
mismatched ordinary index blocks rather than being dropped. For the legacy
StudyAnalysis index, it creates the partial replacement, re-reads and compares
all semantics, and only then drops the specifically named legacy index. The
command performs a complete post-verification and is safe to rerun.

If MongoDB rejects concurrent old/new indexes, abort. Do not drop protection to
force progress. Schedule a separately approved maintenance path after validating
MongoDB version behavior on an exact staging clone.

### 5. Verify and release

Run `study-coach:db:verify` twice. Both runs must pass and make no changes. Record
the JSON artifacts, then set this deployment marker only on that exact target:

```text
STUDY_COACH_DB_MIGRATION_VERIFIED_VERSION=20260913-study-coach-worker-indexes-v2
```

The DEV deployment workflow no longer runs `prisma db push`; it refuses to deploy
without this marker. Clear the one-shot authorization/confirmation variables.

## Verification

Required postconditions:

```text
expected collections/index targets present       PASS
all 64 key patterns and ordering                  PASS
unique/partial/sparse/TTL/collation semantics     PASS
legacy attempt index absent                       PASS
all conflict and integrity checks                 PASS
second migration run                              no actions
```

Then execute application smoke tests with non-production test identities:

1. Existing assigned exam list/start/submit still works.
2. Study Coach material list/detail and map retrieval work.
3. Duplicate LearningEvent client event is rejected/idempotently replayed.
4. Flashcard review writes event and schedule atomically.
5. Quiz submission writes attempt/event/mastery atomically.
6. Existing insight retrieval works; do not enable live AI merely for migration.

Real transaction, rollback, idempotency, and concurrency tests must use a writable
isolated replica-set database. Unit mocks are not proof. If none is available,
record `NOT RUN` and do not claim staging readiness.

## Performance and explain audit

After representative staging data exists, run `explain('executionStats')` for the
actual service queries and retain sanitized plans. Expected candidate indexes are:

| Query                          | Expected supporting index                            |
| ------------------------------ | ---------------------------------------------------- |
| Student materials by ownership | `learning_materials_owner_id_purpose_deleted_at_idx` |
| Map by document/version        | `knowledge_maps_document_id_version_key`             |
| Concepts by document/version   | `knowledge_concepts_document_id_version_idx`         |
| Mastery by student/concept     | `concept_masteries_student_id_concept_id_key`        |
| Due reviews                    | `review_schedules_student_id_next_review_at_idx`     |
| Event idempotency              | `learning_events_student_id_client_event_id_key`     |
| AI generation idempotency      | `ai_generation_jobs_idempotency_key_key`             |

Do not add an index solely because an explain plan on an empty or tiny collection
uses `COLLSCAN`. Treat new candidates as recommendations until production-shaped
evidence exists.

## Rollback

| Step                                        | Classification                | Recovery                                                                                                                                                   |
| ------------------------------------------- | ----------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Create missing non-unique index             | Reversible                    | Drop only the exact newly recorded name after impact review.                                                                                               |
| Create missing unique index                 | Reversible                    | Drop only the exact newly recorded name; data remains unchanged.                                                                                           |
| Create partial attempt replacement          | Reversible before legacy drop | Drop replacement while legacy protection remains.                                                                                                          |
| Drop legacy attempt index after replacement | Conditionally reversible      | First prove all documents satisfy the recorded old semantics, then recreate the exact old definition with commit quorum. Never drop the replacement first. |
| Application rollback                        | Conditionally compatible      | Previous reads remain compatible; block old writes that rely on global/null uniqueness until compatibility is tested.                                      |

Rollback is not automatic. The apply command never changes documents, so document
restore is not normally required; a snapshot remains the safety boundary for an
operator mistake or unexpected platform behavior. Keep the new index in place if
rollback preconditions cannot prove the old index can be recreated.

## Production runbook

1. **Preflight:** identify target; freeze schema changes; run audit; approve all
   expected definitions; ensure zero conflicts; capture baseline latency/errors.
2. **Recovery gate:** create snapshot; restore into a separate database; run the
   same audit and application read smoke tests on the restore.
3. **Staging proof:** apply to an isolated production-shaped replica-set clone;
   run verification twice, real transaction/concurrency tests, and explains.
4. **Change window:** pause or drain writers if required; confirm current primary,
   replication health, disk headroom, and index-build monitoring.
5. **Execute:** provide one-shot variables and run exactly one operator-controlled
   apply command. Preserve secret-safe JSON output.
6. **Verify:** compare all semantics; confirm zero integrity conflicts; check
   replication lag and application smoke tests.
7. **Release gate:** set the verified-version marker on the exact environment,
   deploy, monitor, and then remove one-shot authorization values.
8. **Rollback/abort:** follow the table above; never drop unexpected indexes or
   mutate user documents as an improvised recovery action.

## Abort conditions

Stop before mutation or before the next action when any of these is true:

- target/environment/authorization is unknown or inconsistent;
- backup is missing, restore is unverified, or snapshot freshness is unacceptable;
- target is not a writable replica-set primary with logical sessions;
- any duplicate, invalid reference, missing required field, or orphan check fails;
- an expected index has mismatched key/options/name outside the explicit legacy case;
- replacement index cannot be created or fails semantic re-verification;
- replication lag, disk pressure, index build, application error rate, or latency
  exceeds the change ticket threshold;
- audit output contains secrets or cannot be retained safely;
- real staging transaction/concurrency evidence is unavailable.
