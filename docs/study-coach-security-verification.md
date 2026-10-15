# Study Coach security verification

Updated: 2026-09-13 (Asia/Saigon)

## Status

The real HTTP security suite is implemented but `BLOCKED BY ENVIRONMENT`. Security behavior is not
marked verified until it executes against an isolated, migrated staging target.

## Prepared HTTP matrix

| Scenario | Current contract | Execution |
| --- | --- | --- |
| No JWT | 401 | blocked |
| Malformed JWT | 401 | blocked |
| Expired JWT | 401 | blocked |
| Valid Student JWT | allowed | blocked |
| Valid Teacher JWT | 403 for Study Coach student API | blocked |
| Valid Admin JWT | 403 for Study Coach student API | blocked |
| Student B reads Student A material/flashcard | 404 | blocked |
| Student B reviews Student A flashcard | 404 | blocked |
| Client supplies score/question list/isCorrect | stripped; server computes result | blocked |

The suite uses real login endpoints and JWT verification. Prisma, MongoDB transactions, NestJS
controllers, guards, and Study Coach services are not mocked.

## Leakage assertions

Prepared assertions ensure pre-submit/read quiz responses do not expose correct-option indexes and
foreign-resource errors do not disclose the owner ID. Material DTO checks exclude S3 keys, content
hashes, and provider metadata. Insight references are checked against server-owned concept IDs.

Permanent E2E logs are limited to safe performance/query-plan metadata. They must never contain
raw prompts, full documents, answers, answer keys, JWTs, API keys, S3 credentials, or signed URLs.

## Storage controls

The opt-in S3 smoke test uses a tiny synthetic PDF, service-generated student prefix, presigned PUT,
metadata confirmation, private unsigned-access rejection, presigned download, byte comparison, and
exact object/material cleanup. It cannot run without both the base staging gate and the separate S3
flag.

## Remaining security evidence

- Execute the JWT/RBAC/IDOR suite on isolated staging.
- Extend IDOR execution to quiz attempt, mastery, and insight resources after the base suite passes.
- Capture bucket policy/public-access-block evidence without printing credentials.
- Run provider failure injection and verify fallback/reservation state without logging AI inputs.
- Review fixture cleanup evidence after every failed as well as successful suite.

