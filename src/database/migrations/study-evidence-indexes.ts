import { PrismaClient } from '@prisma/client';

export const STUDY_EVIDENCE_INDEXES = [
  {
    collection: 'learning_objectives',
    name: 'learning_objectives_scope_idx',
    key: { class_id: 1, subject_id: 1 },
    unique: false,
  },
  {
    collection: 'study_practice_attempts',
    name: 'study_practice_attempts_set_number_key',
    key: { practice_set_id: 1, attempt_number: 1 },
    unique: true,
  },
  {
    collection: 'study_practice_attempts',
    name: 'study_practice_attempts_student_date_idx',
    key: { student_id: 1, submitted_at: 1 },
    unique: false,
  },
  {
    collection: 'assessment_evidence',
    name: 'assessment_evidence_source_version_key',
    key: { source: 1, source_attempt_id: 1, objective_id: 1, version: 1 },
    unique: true,
  },
  {
    collection: 'assessment_evidence',
    name: 'assessment_evidence_student_scope_date_idx',
    key: { student_id: 1, class_id: 1, subject_id: 1, observed_at: 1 },
    unique: false,
  },
  {
    collection: 'assessment_evidence',
    name: 'assessment_evidence_exam_student_idx',
    key: { exam_id: 1, student_id: 1 },
    unique: false,
  },
  {
    collection: 'baseline_selections',
    name: 'baseline_selections_student_objective_key',
    key: { student_id: 1, objective_id: 1 },
    unique: true,
  },
  {
    collection: 'baseline_selection_history',
    name: 'baseline_selection_history_version_key',
    key: { selection_id: 1, version: 1 },
    unique: true,
  },
];

// Additive feature migration: never db-push, drop indexes or change an existing collection's unrelated policy.
export async function prepareStudyEvidenceIndexes(prisma: PrismaClient, apply = false) {
  const results: Array<{ collection: string; index: string; status: string }> = [];
  for (const expected of STUDY_EVIDENCE_INDEXES) {
    let indexes: Array<{ name: string; key: Record<string, number>; unique?: boolean }> = [];
    try {
      const result = await prisma.$runCommandRaw({ listIndexes: expected.collection });
      const cursor = result.cursor as { firstBatch?: typeof indexes } | undefined;
      indexes = cursor?.firstBatch ?? [];
    } catch (error) {
      // MongoDB surfaces NamespaceNotFound through Prisma's raw-command error wrapper.
      if (
        !String(error).includes('NamespaceNotFound') &&
        !String(error).includes('ns does not exist') &&
        !String(error).includes('code: 26')
      )
        throw error;
    }
    const named = indexes.find((index) => index.name === expected.name);
    const equivalent = indexes.find(
      (index) =>
        JSON.stringify(index.key) === JSON.stringify(expected.key) &&
        Boolean(index.unique) === expected.unique,
    );
    if (
      named &&
      (JSON.stringify(named.key) !== JSON.stringify(expected.key) ||
        Boolean(named.unique) !== expected.unique)
    )
      throw new Error(
        `Index ${expected.collection}/${expected.name} conflicts; inspect it before migration.`,
      );
    if (equivalent) {
      results.push({ collection: expected.collection, index: equivalent.name, status: 'READY' });
    } else if (apply) {
      await prisma.$runCommandRaw({
        createIndexes: expected.collection,
        indexes: [
          { key: expected.key, name: expected.name, ...(expected.unique ? { unique: true } : {}) },
        ],
      });
      results.push({ collection: expected.collection, index: expected.name, status: 'CREATED' });
    } else {
      results.push({ collection: expected.collection, index: expected.name, status: 'MISSING' });
    }
  }
  return results;
}
