# AI Study Coach content generation

The MVP pipeline reuses private S3 `LearningMaterial` records, the existing Gemini client, Prisma,
and the shared `Exam`/`Question` models. Only text-layer PDFs are supported; DOCX, scanned-PDF OCR,
and image OCR fail with an explicit processing error.

## API

- `POST /study-coach/materials/upload-url` creates a student-owned Study Coach material and returns
  a private S3 PUT URL. The request requires a valid `subjectId`.
- `POST /study-coach/materials/:id/confirm` verifies the owned S3 object and exact size/type.
- `POST /study-coach/materials/:id/process` executes or reuses the persisted content-generation job.
- `DELETE /study-coach/materials/:id` lets the owning student remove only a failed or cancelled material and its processing records.
- `GET /study-coach/jobs/:id` returns a sanitized status for an owned job.

The dynamic permission catalog maps mutation endpoints to `study.create` and status reads to
`study.read`. Student identity always comes from the authenticated request.

## Pipeline and cost boundary

`S3 → PDF extract → normalize → SHA-256 → deterministic chunks → one structured Gemini call →
Zod and semantic validation → one MongoDB transaction`

The idempotency key includes document/content versions and hash, prompt/schema versions,
provider/model, and the generation profile. A completed identical job is reused. A current lease
prevents a second request from calling Gemini. Retryable failures may be reclaimed up to three job
attempts; validation and unsupported-document failures are permanent.

Generation uses page-aware limits and always enforces hard ceilings: 12 topics, 40 concepts,
40 relations, 30 flashcards, and 30 theoretical questions. Short documents receive smaller limits
so the Knowledge Map stays concise instead of filling every ceiling. Topic, concept, flashcard, and
question objects require one grounded citation and allow at most two only when a second source is
essential. Relations allow zero or one citation because many relations are structural inferences.
Top-level array limits are stated in the prompt and revalidated by Zod after generation instead of
being encoded as nested provider `maxItems`, which Gemini rejects when the combined schema exceeds
its structured-output complexity limit.

The transaction persists Knowledge Map, topics, concepts, relations, flashcards, Study Coach
questions, and the Study Coach Exam, then marks the map/job/material completed. Transaction failure
does not expose a completed partial bundle.

## Provider configuration

The pipeline uses the existing `GEMINI_API_KEY` and `LLM_MODEL` settings. It does not log document
text, prompts, provider responses, credentials, or correct answers. Prompt and schema versions are
code constants and are persisted on the generation job.
