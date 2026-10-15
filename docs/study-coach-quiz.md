# AI Study Coach Quiz

## Architecture

The quiz module extends the existing Study Coach boundary and reuses `Exam`, `Question`,
`ExamAttempt`, and `LearningEvent`. It does not introduce Quiz-specific persistence models.
`Exam.kind = STUDY_COACH` gates every operation, so assigned exam behavior remains in the
assessment module.

The request path is controller → `StudyCoachQuizService` → pure objective scoring functions →
Prisma transaction. No controller or client performs grading.

## API

- `GET /study-coach/quizzes`: list the authenticated student's generated quiz banks.
- `POST /study-coach/quizzes/:examId/start`: start/resume using only `clientEventId`. The backend
  automatically uses all eligible questions up to the hard ceiling of 30.
- `GET /study-coach/quizzes/attempts/:attemptId`: restore server-authoritative attempt state.
- `POST /study-coach/quizzes/attempts/:attemptId/answers`: lock one objective answer using
  `questionId`, `selectedOptionIndexes`, and `clientEventId`.
- `POST /study-coach/quizzes/attempts/:attemptId/submit`: atomically grade and submit.
- `GET /study-coach/quizzes/attempts/:attemptId/result`: return a submitted result.

Read endpoints require `study.read`, start requires `study.create`, and answer/submit require
`study.submit`. All endpoints require an authenticated student and enforce ownership.

## Lifecycle

`IN_PROGRESS → SUBMITTED` is the only persisted transition. Starting while an attempt is active
returns that attempt. Starting after submission creates a new immutable attempt. A submitted
attempt cannot accept another answer or transition back to in-progress.

## Question selection and snapshot

Only active generated questions with origin `STUDY_COACH_AI`, an objective type, completed
generation job, completed owned source material, valid options/correct answers, active concepts,
and valid source provenance are eligible. Selection is backend-only and deterministically ordered
from the attempt ID. The actual count is `min(30, eligibleCount)`; an empty bank is rejected.
Clients cannot request a 10/20/30 question count.

The attempt snapshots question ID/order/type/text/options/correct indexes/score/max score,
concept IDs, source references, and difficulty. Active responses remove correct indexes. Answering
and final grading read only the snapshot, so later edits/deletion of the live question do not alter
the attempt.

## Scoring

`OBJECTIVE_SCORING_V1` uses binary scoring. Single Choice and True/False require one exact option.
Multiple Choice uses exact-set matching, independent of selection order, with no partial credit.
Final percentage is rounded to two decimal places. Unanswered questions are counted separately
and contribute zero points.

## Idempotency and transactions

Start, answer, and submit transitions use MongoDB transactions. `LearningEvent(studentId,
clientEventId)` protects network retry. Deterministic event object IDs additionally enforce one
answer event per attempt/question and one submission event per attempt. Retryable write conflicts
are retried with a fresh transaction snapshot. An event and its attempt mutation either commit
together or roll back together.

## Learning events

- `QUIZ_STARTED`: requested/actual count and algorithm versions.
- `QUESTION_ANSWERED`: attempt/question/concept, correctness, server-derived response time,
  difficulty, and versions. It does not store the correct answer.
- `QUIZ_SUBMITTED`: aggregate counts, percentage, and versions.

The raw signals required by later mastery work remain queryable: student, attempt, question in
metadata, concept, correctness, timestamp, response time, and difficulty.

## Security and retry behavior

Foreign exam/attempt/result access is hidden behind not-found responses. The API never accepts a
student ID and never exposes provider payloads, prompt data, secrets, or a correct answer in an
active attempt. Answer feedback returns only `isCorrect`. Clients keep the same `clientEventId`
when retrying an uncertain answer or submit request and prevent double taps locally.

## AI call policy

Quiz list/start/read/answer/submit/retry make zero AI calls. AI is used only by the Prompt 03
content-generation phase.

## Database safety and known limitations

Prompt 05 adds only the compatible `QUIZ_STARTED` member to `LearningEventType`; it adds no model,
collection, destructive migration, or production push. Deploy the enum through the normal
add/validate/test/dry-run/backup/apply process. MongoDB must run as a replica set for transactions.
Response time is derived server-side from attempt start or the previous committed answer; it is a
sequential-study signal, not a time-pressure or proctoring metric.
