# Study Coach staging performance report

Updated: 2026-09-13 (Asia/Saigon)

## Status

`NOT MEASURED — BLOCKED BY ENVIRONMENT`.

No latency or throughput number is reported as zero or inferred from unit tests. The only
configured database is not proven isolated, its Study Coach migration verification fails, and the
mutation gate is closed.

## Prepared measurement

`test/study-coach/performance.e2e-spec.ts` records safe JSON metrics containing only:

```text
endpoint label, concurrency, request count, p50, p95, p99, error rate, throughput
```

It never logs JWTs, URLs with signed query parameters, request/response bodies, student answers,
prompts, answer keys, provider credentials, or document content.

Read endpoints are exercised at concurrency 10, 20, and 50:

- materials list and detail;
- knowledge map;
- flashcards and due queue;
- mastery;
- insights list.

Quiz start, answer, and submit are exercised with idempotent concurrent requests at 10, 20, and
50. The suite requires a zero HTTP error rate, but does not assert an invented production SLA.
Operators must provision a staging throttle limit suitable for the planned load and report any
429 response as an observed constraint rather than hiding it.

## Actual measurements

| Metric | Result |
| --- | --- |
| p50 | not run |
| p95 | not run |
| p99 | not run |
| error rate | not run |
| throughput | not run |

## Explain plans

`test/study-coach/explain.e2e-spec.ts` is prepared to capture `executionStats` for material
ownership/sorting, due reviews, mastery by student/concept, insights by scope, knowledge-map
version lookup, and quiz lookup. It reports stages, index names, `totalDocsExamined`,
`totalKeysExamined`, and `executionTimeMillis` only.

Explain was not run because the expected collections/indexes are absent and creating safe fixture
data is forbidden on the current target. No speculative index was created.

