# AI Study Coach flashcard learning

## API

- `GET /study-coach/flashcards` lists flashcards from completed documents owned by the authenticated
  Student. Filters: `documentId`, `conceptId`, `status`, `due`, and `limit`.
- `GET /study-coach/flashcards/due` builds a deterministic queue of due cards followed by new cards.
  The backend returns all available cards up to the hard ceiling of 30; clients do not choose a
  session size.
- `GET /study-coach/flashcards/:id` reads one owned active flashcard.
- `POST /study-coach/flashcards/:id/review` accepts only `rating` (integer 1 through 4) and
  `clientEventId`.

All endpoints use the authenticated Student identity. The client cannot set an owner, interval,
ease factor, review timestamp, or next-review timestamp.

## Scheduling

The deterministic SM-2 variant established in the Study Coach foundation is unchanged:

- Ratings 1 and 2 reset repetitions, add a lapse, schedule one day later, and reduce ease by 0.20
  or 0.15 respectively.
- Ratings 3 and 4 advance repetitions. The first two successful intervals are one and six days;
  later intervals are the rounded previous interval multiplied by ease.
- Rating 4 increases ease by 0.10. Ease never drops below 1.30.
- Dates are calculated from the server review time and persisted as UTC `DateTime` values.

There is no AI call in the read, reveal, rating, queue, or scheduling flow.

## Idempotency and atomicity

`LearningEvent` keeps the unique `(studentId, clientEventId)` constraint and remains append-only.
The event insert and `ReviewSchedule` upsert execute in one MongoDB transaction. Replaying the same
event returns the existing result without another schedule transition. The unique
`(studentId, flashcardId)` constraint prevents duplicate schedules.

MongoDB must run as a transaction-capable replica set (including Atlas). No database schema push is
performed by this implementation.
