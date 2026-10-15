# Study Coach read contract

All routes are authenticated, require the existing `study.read` permission, and are restricted to
the current `STUDENT`. Client-supplied ownership identifiers are not accepted.

## Materials

- `GET /api/v1/study-coach/materials?page=1&limit=20`
- `GET /api/v1/study-coach/materials/:materialId`

Optional list filters are `uploadStatus` (`PENDING` or `READY`) and `processingStatus` (`PENDING`,
`PROCESSING`, `COMPLETED`, or `FAILED`). Results contain explicit pagination metadata.

The public lifecycle is derived at read time and is never stored as a second state machine:

- `UPLOAD_PENDING`: the persisted material upload status is `PENDING`.
- `READY_TO_PROCESS`: upload is `READY` and processing is `PENDING` without an active generation.
- `PROCESSING`: material processing or its current content-bundle job is pending/processing.
- `FAILED`: material processing or its current content-bundle job failed.
- `READY`: `readyForStudy` is true.
- `UNAVAILABLE`: persisted state claims completion but coherent required artifacts cannot be found.

`readyForStudy` is true only when the owned Study Coach material is uploaded, its processing and
current content-bundle job are complete, a completed Knowledge Map matches the material content
hash and current generation, and the matching Study Coach exam has a non-empty question bank.
Bundle persistence creates flashcards/questions/map/exam in the same transaction and marks the
map/job/material complete only after those writes, so the completed coherent map is also the
transactional artifact boundary.

The response deliberately excludes S3 keys/URLs, content hashes, extracted text, provider/model,
usage, job leases, retry internals, prompts, raw AI output, question snapshots, and answer keys.

## Knowledge Map

- `GET /api/v1/study-coach/materials/:materialId/knowledge-map`

The endpoint returns the completed map for the highest current content-bundle generation matching
the material's `contentVersion`. Topics, concepts, and relations are constrained by the same
document, generation job, and generation version. Dangling parents, concepts, or relation endpoints
cause `503 KNOWLEDGE_MAP_INCOHERENT`; data is never silently mixed or partially returned.

- Material still pending/processing/failed: `409 KNOWLEDGE_MAP_NOT_READY` with public persisted
  upload, processing, and generation statuses.
- Completed state without a coherent current map: `503 KNOWLEDGE_MAP_INCOHERENT`.
- A coherent completed map with no topics/concepts: `200` with empty arrays.
- Unknown, deleted, or foreign material: `404` with the same response convention.

Source excerpts and AI/storage/job internals are not part of this public read model.

## Capabilities

- `GET /api/v1/study-coach/capabilities`

This endpoint is configuration-only and performs no database or AI work. It reports material,
Knowledge Map, flashcard, quiz, mastery, and adaptive-learning support as enabled.
`processing.enabled` requires a non-empty Gemini key, model, and S3 bucket configuration;
`insights.enabled` reflects `STUDY_COACH_INSIGHTS_ENABLED`. Capability describes product
availability; JWT/RBAC and resource ownership remain independently authoritative.
