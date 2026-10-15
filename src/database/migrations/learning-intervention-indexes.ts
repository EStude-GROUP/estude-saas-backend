import { PrismaClient } from '@prisma/client';

interface ExpectedIndex {
  collection: string;
  name: string;
  key: Record<string, number>;
  unique: boolean;
}

export const LEARNING_SUPPORT_INDEXES: ExpectedIndex[] = [
  { collection: 'learning_support_requests', name: 'learning_support_requests_task_key', key: { task_id: 1 }, unique: true },
  { collection: 'learning_support_requests', name: 'learning_support_requests_teacher_status_date_idx', key: { teacher_id: 1, status: 1, updated_at: 1 }, unique: false },
  { collection: 'learning_support_requests', name: 'learning_support_requests_teacher_read_date_idx', key: { teacher_id: 1, teacher_read_at: 1, updated_at: 1 }, unique: false },
  { collection: 'learning_support_requests', name: 'learning_support_requests_student_date_idx', key: { student_id: 1, updated_at: 1 }, unique: false },
  { collection: 'learning_support_requests', name: 'learning_support_requests_plan_date_idx', key: { plan_id: 1, updated_at: 1 }, unique: false },
  { collection: 'learning_support_messages', name: 'learning_support_messages_request_date_idx', key: { request_id: 1, created_at: 1 }, unique: false },
];

export const LEARNING_INTERVENTION_INDEXES: ExpectedIndex[] = [
  { collection: 'study_ai_feedback', name: 'study_ai_feedback_target_date_idx', key: { analysis_id: 1, target_key: 1, created_at: 1 }, unique: false },
  { collection: 'study_ai_reviews', name: 'study_ai_reviews_analysis_target_key', key: { analysis_id: 1, target_key: 1 }, unique: true },
  { collection: 'study_ai_review_history', name: 'study_ai_review_history_version_key', key: { review_id: 1, version: 1 }, unique: true },
  { collection: 'learning_plans', name: 'learning_plans_teacher_exam_date_idx', key: { teacher_id: 1, exam_id: 1, created_at: 1 }, unique: false },
  { collection: 'learning_plans', name: 'learning_plans_student_status_date_idx', key: { student_id: 1, status: 1, created_at: 1 }, unique: false },
  { collection: 'learning_plans', name: 'learning_plans_cohort_idx', key: { cohort_id: 1 }, unique: false },
  { collection: 'learning_plan_history', name: 'learning_plan_history_version_key', key: { plan_id: 1, version: 1 }, unique: true },
  { collection: 'learning_tasks', name: 'learning_tasks_plan_order_key', key: { plan_id: 1, order: 1 }, unique: true },
  { collection: 'learning_tasks', name: 'learning_tasks_plan_status_idx', key: { plan_id: 1, status: 1 }, unique: false },
  { collection: 'learning_task_history', name: 'learning_task_history_version_key', key: { task_id: 1, version: 1 }, unique: true },
  { collection: 'task_progress', name: 'task_progress_task_key', key: { task_id: 1 }, unique: true },
  { collection: 'task_progress', name: 'task_progress_student_status_idx', key: { student_id: 1, status: 1 }, unique: false },
  { collection: 'task_progress', name: 'task_progress_plan_status_idx', key: { plan_id: 1, status: 1 }, unique: false },
  { collection: 'task_progress', name: 'task_progress_practice_student_idx', key: { practice_set_id: 1, student_id: 1 }, unique: false },
  { collection: 'learning_reassessments', name: 'learning_reassessments_plan_id_phase_key', key: { plan_id: 1, phase: 1 }, unique: true },
  { collection: 'learning_reassessments', name: 'learning_reassessments_exam_id_phase_idx', key: { exam_id: 1, phase: 1 }, unique: false },
  { collection: 'learning_reassessment_history', name: 'learning_reassessment_history_reassessment_id_version_key', key: { reassessment_id: 1, version: 1 }, unique: true },
  ...LEARNING_SUPPORT_INDEXES,
];

async function prepareIndexes(
  prisma: PrismaClient,
  expectedIndexes: ReadonlyArray<ExpectedIndex>,
  apply = false,
) {
  const results: Array<{ collection: string; index: string; status: string }> = [];
  for (const expected of expectedIndexes) {
    let indexes: Array<{ name: string; key: Record<string, number>; unique?: boolean }> = [];
    try {
      const result = await prisma.$runCommandRaw({ listIndexes: expected.collection });
      indexes = (result.cursor as { firstBatch?: typeof indexes } | undefined)?.firstBatch ?? [];
    } catch (error) {
      if (!String(error).includes('NamespaceNotFound') && !String(error).includes('ns does not exist') && !String(error).includes('code: 26')) throw error;
    }
    const named = indexes.find((index) => index.name === expected.name);
    const equivalent = indexes.find((index) => JSON.stringify(index.key) === JSON.stringify(expected.key) && Boolean(index.unique) === expected.unique);
    if (named && (JSON.stringify(named.key) !== JSON.stringify(expected.key) || Boolean(named.unique) !== expected.unique))
      throw new Error(`Index ${expected.collection}/${expected.name} conflicts; inspect it before migration.`);
    if (equivalent) results.push({ collection: expected.collection, index: equivalent.name, status: 'READY' });
    else if (apply) {
      await prisma.$runCommandRaw({ createIndexes: expected.collection, indexes: [{ key: expected.key, name: expected.name, ...(expected.unique ? { unique: true } : {}) }] });
      results.push({ collection: expected.collection, index: expected.name, status: 'CREATED' });
    } else results.push({ collection: expected.collection, index: expected.name, status: 'MISSING' });
  }
  return results;
}

export async function prepareLearningInterventionIndexes(prisma: PrismaClient, apply = false) {
  return prepareIndexes(prisma, LEARNING_INTERVENTION_INDEXES, apply);
}

export async function prepareLearningSupportIndexes(prisma: PrismaClient, apply = false) {
  return prepareIndexes(prisma, LEARNING_SUPPORT_INDEXES, apply);
}
