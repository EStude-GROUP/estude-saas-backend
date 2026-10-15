import { Prisma } from '@prisma/client';
import { authorization, createStagingHarness, StagingHarness } from './staging-harness';
import { describeStaging } from './staging-environment';

interface ExplainCase {
  name: string;
  collection: string;
  filter: Prisma.InputJsonObject;
  sort?: Prisma.InputJsonObject;
}

function objectId(value: string): Prisma.InputJsonObject {
  return { $oid: value };
}

function metric(value: unknown, key: string): number | null {
  if (!value || typeof value !== 'object') return null;
  const record = value as Record<string, unknown>;
  if (typeof record[key] === 'number') return record[key];
  for (const nested of Object.values(record)) {
    const found = metric(nested, key);
    if (found !== null) return found;
  }
  return null;
}

describeStaging('Study Coach MongoDB execution plans', () => {
  let harness: StagingHarness;

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    await harness?.close();
  });

  it('records executionStats for the critical query shapes without changing indexes', async () => {
    // Keep the token referenced so auth remains part of the real harness pre-flight.
    expect(authorization.bearer(harness.fixture.studentA)).toMatch(/^Bearer /);
    const studentId = objectId(harness.fixture.studentA.id);
    const documentId = objectId(harness.fixture.materialId);
    const conceptId = objectId(harness.fixture.conceptId);
    const cases: ExplainCase[] = [
      {
        name: 'materials_ownership_sort',
        collection: 'learning_materials',
        filter: { owner_id: studentId, purpose: 'STUDY_COACH', deleted_at: null },
        sort: { created_at: -1, _id: -1 },
      },
      {
        name: 'flashcard_due_queue',
        collection: 'review_schedules',
        filter: { student_id: studentId, next_review_at: { $lte: { $date: new Date().toISOString() } } },
        sort: { next_review_at: 1, _id: 1 },
      },
      {
        name: 'mastery_by_student',
        collection: 'concept_masteries',
        filter: { student_id: studentId },
        sort: { mastery_score: 1, _id: 1 },
      },
      {
        name: 'mastery_by_concept',
        collection: 'concept_masteries',
        filter: { student_id: studentId, concept_id: conceptId },
      },
      {
        name: 'insights_by_scope',
        collection: 'study_analyses',
        filter: { student_id: studentId, scope_type: 'DOCUMENT', document_id: documentId },
        sort: { generated_at: -1, _id: -1 },
      },
      {
        name: 'knowledge_map_document_version',
        collection: 'knowledge_maps',
        filter: { document_id: documentId },
        sort: { version: -1 },
      },
      {
        name: 'quiz_lookup',
        collection: 'exams',
        filter: { kind: 'STUDY_COACH', owner_student_id: studentId, deleted_at: null },
        sort: { created_at: -1, _id: -1 },
      },
    ];

    for (const query of cases) {
      const explain = await harness.prisma.$runCommandRaw({
        explain: {
          find: query.collection,
          filter: query.filter,
          ...(query.sort ? { sort: query.sort } : {}),
          limit: 20,
        },
        verbosity: 'executionStats',
      });
      const serialized = JSON.stringify(explain);
      const stages = [...new Set(serialized.match(/COLLSCAN|IXSCAN|FETCH|SORT|EOF/g) ?? [])];
      const indexes = [
        ...new Set(
          [...serialized.matchAll(/"indexName":"([^"]+)"/g)].map((match) => match[1]),
        ),
      ];
      const evidence = {
        event: 'study_coach_staging_explain',
        query: query.name,
        stages,
        indexes,
        docsExamined: metric(explain, 'totalDocsExamined'),
        keysExamined: metric(explain, 'totalKeysExamined'),
        executionTimeMillis: metric(explain, 'executionTimeMillis'),
      };
      console.info(JSON.stringify(evidence));
      expect(metric(explain, 'executionTimeMillis')).not.toBeNull();
    }
  }, 120_000);
});
