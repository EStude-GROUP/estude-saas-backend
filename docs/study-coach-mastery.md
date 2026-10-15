# AI Study Coach — Concept Mastery V1

## Scope

Prompt 06 adds deterministic concept-level mastery and adaptive selection to the existing Study Coach quiz flow. It does not call Gemini/LLM, grade free text, change flashcard scheduling, or create an overall student ability score.

## Evidence transaction

`POST /study-coach/quizzes/attempts/:attemptId/answers` performs the following work in one MongoDB transaction:

1. Validate and score the answer from `ExamAttempt.questionSnapshot`.
2. Persist the immutable `QUESTION_ANSWERED` event.
3. Resolve canonical concept IDs from the same attempt snapshot.
4. Update each valid `(studentId, conceptId)` `ConceptMastery`.
5. Mark the event with `masteryProcessedAt` and algorithm/policy versions.
6. Persist the answer in the attempt snapshot state.

The existing transaction retry handles MongoDB write conflicts and unique-key races. A committed processed marker makes replay a no-op; a rollback commits none of the event, mastery, or answer changes.

## Beta mastery algorithm

- Algorithm: `BETA_MASTERY_V1` (`calculationVersion = 1`)
- Prior: `alpha = 1`, `beta = 1`, `evidenceCount = 0`
- Question evidence mass: `1`
- Per-concept weight: `1 / snapshotConceptCount`
- Correct: `alpha += weight`
- Incorrect: `beta += weight`
- Score: `alpha / (alpha + beta)`
- Correct evidence exposed by API: `alpha - 1`
- Incorrect evidence exposed by API: `beta - 1`

Unanswered questions have no `QUESTION_ANSWERED` event and therefore add no mastery evidence. Flashcard ratings do not affect quiz mastery in V1. Response time is retained for analytics but has no mastery weight.

## Mastery policy

Policy `MASTERY_POLICY_V1` uses these states:

| Condition | State | Target difficulty |
| --- | --- | --- |
| `evidenceCount < 3` | `NEW` | `EASY` |
| score `< 0.60` | `NEEDS_SUPPORT` | `EASY` |
| score `0.60–<0.75` | `DEVELOPING` | `MEDIUM` |
| score `0.75–<0.90` | `PROFICIENT` | `MEDIUM` |
| score `>= 0.90` | `STRONG` | `HARD` |

The evidence gate prevents one answer from moving a learner directly to `HARD`.

## Adaptive selection

`ADAPTIVE_SELECTION_V1` starts from the existing deterministic selection. With no mastery records, output is unchanged. With mastery records, the baseline question types become blueprint slots, and only eligible existing questions of the same type are ranked. Ranking prioritizes:

1. `NEEDS_SUPPORT`, `DEVELOPING`, `NEW`, `PROFICIENT`, `STRONG`.
2. Lower mastery score.
3. Older mastery update.
4. Match with the policy target difficulty.
5. Stable SHA-256 and ID tie-breakers.

Selection never generates or mutates questions, never uses randomness, and never repeats a question within an attempt.

## Read APIs

- `GET /study-coach/mastery?documentId=&topicId=&conceptId=&state=`
- `GET /study-coach/mastery/concepts/:conceptId`

Both routes derive `studentId` from authentication, require `study.read`, include only active concepts from owned completed Study Coach documents, and return 404 for inaccessible detail resources. Public responses omit `alpha`, `beta`, answer keys, prompts, provider data, and transaction internals.

## Historical events

Historical mastery is never replayed automatically. The explicit command is dry-run by default:

```bash
npm run study-coach:backfill-mastery
```

Mutation requires an explicit flag and a MongoDB replica set:

```bash
npm run study-coach:backfill-mastery -- --apply
```

The command processes only unmarked `QUESTION_ANSWERED` events, reads concepts from the historical attempt snapshot, and uses the same transactional service as the live answer flow.

## Deployment

Do not run `prisma db push` against production. Apply additive schema changes through the project's controlled MongoDB deployment process, validate in staging, back up production, and run the backfill dry-run before any `--apply` execution.
