export const STUDY_COACH_INDEX_MIGRATION_VERSION = '20260913-study-coach-worker-indexes-v2';

export type IndexDirection = 1 | -1 | 'text' | 'hashed';
export type IndexKey = Record<string, IndexDirection>;

export interface ExpectedIndex {
  collection: string;
  name: string;
  key: IndexKey;
  unique?: boolean;
  partialFilterExpression?: Record<string, unknown>;
  sparse?: boolean;
  expireAfterSeconds?: number;
  collation?: Record<string, unknown>;
  purpose: string;
  source: 'prisma' | 'manual';
}

export interface ActualIndex {
  name?: string;
  key?: Record<string, unknown>;
  unique?: boolean;
  partialFilterExpression?: Record<string, unknown>;
  sparse?: boolean;
  expireAfterSeconds?: number;
  collation?: Record<string, unknown>;
  hidden?: boolean;
  [key: string]: unknown;
}

export type IndexAuditStatus = 'PASS' | 'FAIL' | 'MISMATCH' | 'MISSING' | 'UNEXPECTED';

export interface IndexAuditCheck {
  collection: string;
  name: string;
  purpose: string;
  source: ExpectedIndex['source'];
  status: Exclude<IndexAuditStatus, 'FAIL' | 'UNEXPECTED'>;
  expected: ReturnType<typeof publicExpectedIndex>;
  actual: ReturnType<typeof publicActualIndex> | null;
  differences: string[];
}

export interface UnexpectedIndexCheck {
  collection: string;
  name: string;
  status: 'UNEXPECTED';
  actual: ReturnType<typeof publicActualIndex>;
}

export interface IndexAuditReport {
  checks: IndexAuditCheck[];
  unexpected: UnexpectedIndexCheck[];
  summary: Record<IndexAuditStatus, number>;
}

export const LEGACY_STUDY_ANALYSIS_INDEX_NAME = 'study_analyses_attempt_id_key';
export const STUDY_ANALYSIS_PARTIAL_INDEX_NAME = 'study_analyses_attempt_id_present_unique';

const index = (
  collection: string,
  name: string,
  key: IndexKey,
  purpose: string,
  options: Partial<
    Pick<
      ExpectedIndex,
      | 'unique'
      | 'partialFilterExpression'
      | 'sparse'
      | 'expireAfterSeconds'
      | 'collation'
      | 'source'
    >
  > = {},
): ExpectedIndex => ({
  collection,
  name,
  key,
  purpose,
  source: options.source ?? 'prisma',
  unique: options.unique,
  partialFilterExpression: options.partialFilterExpression,
  sparse: options.sparse,
  expireAfterSeconds: options.expireAfterSeconds,
  collation: options.collation,
});

// This manifest is intentionally explicit. It is reviewed alongside schema.prisma,
// and is the sole authority used by both the audit and apply commands.
export const STUDY_COACH_EXPECTED_INDEXES: readonly ExpectedIndex[] = [
  index(
    'learning_materials',
    'learning_materials_s3_key_key',
    { s3_key: 1 },
    'object storage identity',
    { unique: true },
  ),
  index(
    'learning_materials',
    'learning_materials_topic_id_status_deleted_at_idx',
    { topic_id: 1, status: 1, deleted_at: 1 },
    'course material lookup',
  ),
  index(
    'learning_materials',
    'learning_materials_teacher_id_deleted_at_idx',
    { teacher_id: 1, deleted_at: 1 },
    'teacher material ownership',
  ),
  index(
    'learning_materials',
    'learning_materials_owner_id_purpose_deleted_at_idx',
    { owner_id: 1, purpose: 1, deleted_at: 1 },
    'student Study Coach material ownership',
  ),
  index(
    'learning_materials',
    'learning_materials_content_hash_idx',
    { content_hash: 1 },
    'content reuse lookup',
  ),
  index('learning_materials', 'learning_materials_keyword_idx', { keyword: 1 }, 'material search'),

  index(
    'knowledge_maps',
    'knowledge_maps_document_id_version_key',
    { document_id: 1, version: 1 },
    'one map per document version',
    { unique: true },
  ),
  index(
    'knowledge_maps',
    'knowledge_maps_document_id_status_idx',
    { document_id: 1, status: 1 },
    'active map retrieval',
  ),
  index(
    'knowledge_maps',
    'knowledge_maps_generation_job_id_idx',
    { generation_job_id: 1 },
    'generation provenance',
  ),

  index(
    'knowledge_topics',
    'knowledge_topics_knowledge_map_id_stable_key_key',
    { knowledge_map_id: 1, stable_key: 1 },
    'stable topic identity within a map',
    { unique: true },
  ),
  index(
    'knowledge_topics',
    'knowledge_topics_knowledge_map_id_order_idx',
    { knowledge_map_id: 1, order: 1 },
    'ordered map topics',
  ),
  index(
    'knowledge_topics',
    'knowledge_topics_document_id_idx',
    { document_id: 1 },
    'document topic lookup',
  ),
  index(
    'knowledge_topics',
    'knowledge_topics_parent_topic_id_idx',
    { parent_topic_id: 1 },
    'topic hierarchy',
  ),

  index(
    'knowledge_concepts',
    'knowledge_concepts_document_id_stable_key_version_key',
    { document_id: 1, stable_key: 1, version: 1 },
    'versioned concept identity',
    { unique: true },
  ),
  index(
    'knowledge_concepts',
    'knowledge_concepts_topic_id_status_idx',
    { topic_id: 1, status: 1 },
    'active concepts by topic',
  ),
  index(
    'knowledge_concepts',
    'knowledge_concepts_document_id_version_idx',
    { document_id: 1, version: 1 },
    'versioned concepts by document',
  ),

  index(
    'knowledge_concept_relations',
    'knowledge_concept_relations_from_concept_id_to_concept_id_type_key',
    { from_concept_id: 1, to_concept_id: 1, type: 1 },
    'relation identity',
    { unique: true },
  ),
  index(
    'knowledge_concept_relations',
    'knowledge_concept_relations_document_id_idx',
    { document_id: 1 },
    'document relation lookup',
  ),
  index(
    'knowledge_concept_relations',
    'knowledge_concept_relations_to_concept_id_type_idx',
    { to_concept_id: 1, type: 1 },
    'incoming relation lookup',
  ),

  index(
    'flashcards',
    'flashcards_document_id_concept_id_idx',
    { document_id: 1, concept_id: 1 },
    'document flashcards by concept',
  ),
  index(
    'flashcards',
    'flashcards_concept_id_status_idx',
    { concept_id: 1, status: 1 },
    'active flashcard lookup',
  ),

  index(
    'learning_events',
    'learning_events_student_id_client_event_id_key',
    { student_id: 1, client_event_id: 1 },
    'event idempotency',
    { unique: true },
  ),
  index(
    'learning_events',
    'learning_events_student_id_created_at_idx',
    { student_id: 1, created_at: 1 },
    'student event timeline',
  ),
  index(
    'learning_events',
    'learning_events_student_id_concept_id_created_at_idx',
    { student_id: 1, concept_id: 1, created_at: 1 },
    'concept evidence timeline',
  ),
  index(
    'learning_events',
    'learning_events_document_id_created_at_idx',
    { document_id: 1, created_at: 1 },
    'document event timeline',
  ),
  index(
    'learning_events',
    'learning_events_event_type_mastery_processed_at_created_at_idx',
    { event_type: 1, mastery_processed_at: 1, created_at: 1 },
    'mastery projection queue',
  ),

  index(
    'concept_masteries',
    'concept_masteries_student_id_concept_id_key',
    { student_id: 1, concept_id: 1 },
    'one mastery state per student and concept',
    { unique: true },
  ),
  index(
    'concept_masteries',
    'concept_masteries_student_id_mastery_score_idx',
    { student_id: 1, mastery_score: 1 },
    'student mastery ranking',
  ),
  index(
    'concept_masteries',
    'concept_masteries_student_id_next_review_at_idx',
    { student_id: 1, next_review_at: 1 },
    'mastery review queue',
  ),

  index(
    'review_schedules',
    'review_schedules_student_id_flashcard_id_key',
    { student_id: 1, flashcard_id: 1 },
    'one schedule per student and flashcard',
    { unique: true },
  ),
  index(
    'review_schedules',
    'review_schedules_student_id_next_review_at_idx',
    { student_id: 1, next_review_at: 1 },
    'due flashcard queue',
  ),

  index(
    'recommendations',
    'recommendations_student_id_status_priority_idx',
    { student_id: 1, status: 1, priority: 1 },
    'next-best-action ranking',
  ),
  index(
    'recommendations',
    'recommendations_student_id_document_id_status_idx',
    { student_id: 1, document_id: 1, status: 1 },
    'document recommendations',
  ),
  index(
    'recommendations',
    'recommendations_source_analysis_id_idx',
    { source_analysis_id: 1 },
    'insight recommendation provenance',
  ),

  index(
    'ai_generation_jobs',
    'ai_generation_jobs_idempotency_key_key',
    { idempotency_key: 1 },
    'AI generation idempotency',
    { unique: true },
  ),
  index(
    'ai_generation_jobs',
    'ai_generation_jobs_document_id_status_idx',
    { document_id: 1, status: 1 },
    'document generation status',
  ),
  index(
    'ai_generation_jobs',
    'ai_generation_jobs_document_id_source_fingerprint_prompt_version_idx',
    { document_id: 1, source_fingerprint: 1, prompt_version: 1 },
    'immutable source generation reuse',
  ),
  index(
    'ai_generation_jobs',
    'ai_generation_jobs_kind_status_next_attempt_at_created_at_idx',
    { kind: 1, status: 1, next_attempt_at: 1, created_at: 1 },
    'durable worker queue polling',
  ),
  index(
    'ai_generation_jobs',
    'ai_generation_jobs_owner_student_id_status_created_at_idx',
    { owner_student_id: 1, status: 1, created_at: 1 },
    'student generation jobs',
  ),
  index(
    'ai_generation_jobs',
    'ai_generation_jobs_status_lease_until_idx',
    { status: 1, lease_until: 1 },
    'generation lease recovery',
  ),

  index(
    'exams',
    'exams_teacher_id_deleted_at_idx',
    { teacher_id: 1, deleted_at: 1 },
    'assigned exam ownership',
  ),
  index(
    'exams',
    'exams_kind_owner_student_id_deleted_at_idx',
    { kind: 1, owner_student_id: 1, deleted_at: 1 },
    'student Study Coach quizzes',
  ),
  index(
    'exams',
    'exams_source_material_id_kind_idx',
    { source_material_id: 1, kind: 1 },
    'material quiz lookup',
  ),
  index('exams', 'exams_class_id_idx', { class_id: 1 }, 'assigned class exams'),
  index('exams', 'exams_lesson_id_published_idx', { lesson_id: 1, published: 1 }, 'lesson completion exam lookup'),
  index(
    'exams',
    'exams_status_published_idx',
    { status: 1, published: 1 },
    'published exam status',
  ),
  index('exams', 'exams_keyword_idx', { keyword: 1 }, 'exam search'),

  index(
    'questions',
    'questions_teacher_id_deleted_at_idx',
    { teacher_id: 1, deleted_at: 1 },
    'teacher question ownership',
  ),
  index(
    'questions',
    'questions_teacher_id_folder_id_deleted_at_idx',
    { teacher_id: 1, folder_id: 1, deleted_at: 1 },
    'teacher question folder lookup',
  ),
  index(
    'questions',
    'questions_owner_student_id_origin_deleted_at_idx',
    { owner_student_id: 1, origin: 1, deleted_at: 1 },
    'student Study Coach questions',
  ),
  index('questions', 'questions_subject_id_idx', { subject_id: 1 }, 'question subject lookup'),
  index('questions', 'questions_topic_id_idx', { topic_id: 1 }, 'question topic lookup'),
  index('questions', 'questions_difficulty_idx', { difficulty: 1 }, 'question difficulty lookup'),
  index('questions', 'questions_type_idx', { type: 1 }, 'question type lookup'),
  index(
    'questions',
    'questions_generated_question_id_idx',
    { generated_question_id: 1 },
    'teacher AI question provenance',
  ),
  index(
    'questions',
    'questions_source_material_id_idx',
    { source_material_id: 1 },
    'material question lookup',
  ),
  index(
    'questions',
    'questions_generation_job_id_idx',
    { generation_job_id: 1 },
    'Study Coach generation provenance',
  ),
  index('questions', 'questions_keyword_idx', { keyword: 1 }, 'question search'),

  index(
    'exam_attempts',
    'exam_attempts_exam_id_student_id_created_at_key',
    { exam_id: 1, student_id: 1, created_at: 1 },
    'attempt identity',
    { unique: true },
  ),
  index('exam_attempts', 'exam_attempts_exam_id_idx', { exam_id: 1 }, 'attempt exam lookup'),
  index(
    'exam_attempts',
    'exam_attempts_expires_at_status_idx',
    { expires_at: 1, status: 1 },
    'expired attempt lookup',
  ),
  index(
    'exam_attempts',
    'exam_attempts_student_id_status_idx',
    { student_id: 1, status: 1 },
    'student active attempts',
  ),

  index(
    'study_analyses',
    'study_analyses_student_id_scope_type_generated_at_idx',
    { student_id: 1, scope_type: 1, generated_at: 1 },
    'insight history',
  ),
  index(
    'study_analyses',
    'study_analyses_student_id_subject_id_generated_at_idx',
    { student_id: 1, subject_id: 1, generated_at: 1 },
    'subject insight history',
  ),
  index('study_analyses', 'study_analyses_exam_id_idx', { exam_id: 1 }, 'exam insight lookup'),
  index(
    'study_analyses',
    'study_analyses_student_id_document_id_generated_at_idx',
    { student_id: 1, document_id: 1, generated_at: 1 },
    'document insight history',
  ),
  index(
    'study_analyses',
    'study_analyses_student_id_input_hash_idx',
    { student_id: 1, input_hash: 1 },
    'insight input reuse',
  ),
  index(
    'study_analyses',
    STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
    { attempt_id: 1 },
    'optional attempt insight identity',
    {
      unique: true,
      partialFilterExpression: { attempt_id: { $type: 'objectId' } },
      source: 'manual',
    },
  ),
];

export const STUDY_COACH_COLLECTIONS = [
  ...new Set(STUDY_COACH_EXPECTED_INDEXES.map(({ collection }) => collection)),
];

function normalize(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(normalize);
  if (value !== null && typeof value === 'object') {
    return Object.fromEntries(
      Object.entries(value as Record<string, unknown>)
        .sort(([left], [right]) => left.localeCompare(right))
        .map(([key, nested]) => [key, normalize(nested)]),
    );
  }
  return value;
}

function equal(left: unknown, right: unknown): boolean {
  return JSON.stringify(normalize(left)) === JSON.stringify(normalize(right));
}

function expectedOption<T>(value: T | undefined, fallback: T): T {
  return value === undefined ? fallback : value;
}

export function indexDifferences(expected: ExpectedIndex, actual: ActualIndex): string[] {
  const differences: string[] = [];
  if (actual.name !== expected.name) differences.push('name');
  if (!equal(actual.key, expected.key)) differences.push('key');
  if ((actual.unique === true) !== expectedOption(expected.unique, false)) {
    differences.push('unique');
  }
  if ((actual.sparse === true) !== expectedOption(expected.sparse, false)) {
    differences.push('sparse');
  }
  if (!equal(actual.partialFilterExpression, expected.partialFilterExpression)) {
    differences.push('partialFilterExpression');
  }
  if (actual.expireAfterSeconds !== expected.expireAfterSeconds) {
    differences.push('expireAfterSeconds');
  }
  if (!equal(actual.collation, expected.collation)) differences.push('collation');
  if (actual.hidden === true) differences.push('hidden');
  return differences;
}

export function publicExpectedIndex(expected: ExpectedIndex) {
  return {
    name: expected.name,
    key: expected.key,
    unique: expected.unique === true,
    partialFilterExpression: expected.partialFilterExpression ?? null,
    sparse: expected.sparse === true,
    expireAfterSeconds: expected.expireAfterSeconds ?? null,
    collation: expected.collation ?? null,
  };
}

export function publicActualIndex(actual: ActualIndex) {
  return {
    name: actual.name ?? null,
    key: actual.key ?? null,
    unique: actual.unique === true,
    partialFilterExpression: actual.partialFilterExpression ?? null,
    sparse: actual.sparse === true,
    expireAfterSeconds: actual.expireAfterSeconds ?? null,
    collation: actual.collation ?? null,
    hidden: actual.hidden === true,
  };
}

export function auditIndexes(
  actualByCollection: Record<string, ActualIndex[]>,
  expectedIndexes: readonly ExpectedIndex[] = STUDY_COACH_EXPECTED_INDEXES,
): IndexAuditReport {
  const consumed = new Map<string, Set<number>>();
  const checks = expectedIndexes.map((expected): IndexAuditCheck => {
    const actualIndexes = actualByCollection[expected.collection] ?? [];
    const exactNameIndex = actualIndexes.findIndex(({ name }) => name === expected.name);
    const sameKeyIndex = actualIndexes.findIndex(
      (actual, candidateIndex) =>
        !consumed.get(expected.collection)?.has(candidateIndex) && equal(actual.key, expected.key),
    );
    const actualIndex = exactNameIndex >= 0 ? exactNameIndex : sameKeyIndex;
    if (actualIndex < 0) {
      return {
        collection: expected.collection,
        name: expected.name,
        purpose: expected.purpose,
        source: expected.source,
        status: 'MISSING',
        expected: publicExpectedIndex(expected),
        actual: null,
        differences: ['index'],
      };
    }

    const collectionConsumed = consumed.get(expected.collection) ?? new Set();
    collectionConsumed.add(actualIndex);
    consumed.set(expected.collection, collectionConsumed);
    const actual = actualIndexes[actualIndex];
    const differences = indexDifferences(expected, actual);
    return {
      collection: expected.collection,
      name: expected.name,
      purpose: expected.purpose,
      source: expected.source,
      status: differences.length === 0 ? 'PASS' : 'MISMATCH',
      expected: publicExpectedIndex(expected),
      actual: publicActualIndex(actual),
      differences,
    };
  });

  const unexpected = Object.entries(actualByCollection).flatMap(([collection, indexes]) =>
    indexes.flatMap((actual, actualIndex): UnexpectedIndexCheck[] => {
      if (actual.name === '_id_' || consumed.get(collection)?.has(actualIndex)) {
        return [];
      }
      return [
        {
          collection,
          name: actual.name ?? '<unnamed>',
          status: 'UNEXPECTED',
          actual: publicActualIndex(actual),
        },
      ];
    }),
  );

  return {
    checks,
    unexpected,
    summary: {
      PASS: checks.filter(({ status }) => status === 'PASS').length,
      FAIL: 0,
      MISMATCH: checks.filter(({ status }) => status === 'MISMATCH').length,
      MISSING: checks.filter(({ status }) => status === 'MISSING').length,
      UNEXPECTED: unexpected.length,
    },
  };
}

export interface IntegrityCheckDefinition {
  id: string;
  collection: string;
  category: 'DUPLICATE' | 'INVALID_REFERENCE' | 'MISSING_REQUIRED' | 'ORPHAN';
  description: string;
  pipeline: Record<string, unknown>[];
}

function duplicateCheck(expected: ExpectedIndex): IntegrityCheckDefinition {
  const groupId = Object.fromEntries(
    Object.keys(expected.key).map((field) => [field, `$${field}`]),
  );
  const pipeline: Record<string, unknown>[] = [];
  if (expected.partialFilterExpression) {
    pipeline.push({ $match: expected.partialFilterExpression });
  }
  pipeline.push(
    { $group: { _id: groupId, count: { $sum: 1 } } },
    { $match: { count: { $gt: 1 } } },
    { $count: 'conflictCount' },
  );
  return {
    id: `duplicate:${expected.collection}:${Object.keys(expected.key).join('+')}`,
    collection: expected.collection,
    category: 'DUPLICATE',
    description: `duplicate groups for ${Object.keys(expected.key).join(', ')}`,
    pipeline,
  };
}

const objectIdCheck = (collection: string, field: string): IntegrityCheckDefinition => ({
  id: `invalid-object-id:${collection}:${field}`,
  collection,
  category: 'INVALID_REFERENCE',
  description: `${field} is present but is not an ObjectId`,
  pipeline: [
    {
      $match: {
        $expr: {
          $and: [
            { $ne: [{ $type: `$${field}` }, 'missing'] },
            { $ne: [{ $type: `$${field}` }, 'null'] },
            { $ne: [{ $type: `$${field}` }, 'objectId'] },
          ],
        },
      },
    },
    { $count: 'conflictCount' },
  ],
});

const requiredCheck = (collection: string, field: string): IntegrityCheckDefinition => ({
  id: `missing-required:${collection}:${field}`,
  collection,
  category: 'MISSING_REQUIRED',
  description: `${field} is absent or null`,
  pipeline: [
    {
      $match: {
        $or: [{ [field]: { $exists: false } }, { [field]: null }],
      },
    },
    { $count: 'conflictCount' },
  ],
});

const orphanCheck = (
  collection: string,
  field: string,
  targetCollection: string,
): IntegrityCheckDefinition => ({
  id: `orphan:${collection}:${field}->${targetCollection}`,
  collection,
  category: 'ORPHAN',
  description: `${field} does not resolve in ${targetCollection}`,
  pipeline: [
    { $match: { [field]: { $type: 'objectId' } } },
    {
      $lookup: {
        from: targetCollection,
        localField: field,
        foreignField: '_id',
        as: '__migration_reference',
      },
    },
    { $match: { __migration_reference: { $size: 0 } } },
    { $count: 'conflictCount' },
  ],
});

const objectIdFields: readonly [string, string][] = [
  ['learning_materials', 'owner_id'],
  ['knowledge_maps', 'document_id'],
  ['knowledge_topics', 'knowledge_map_id'],
  ['knowledge_topics', 'document_id'],
  ['knowledge_concepts', 'topic_id'],
  ['knowledge_concepts', 'document_id'],
  ['knowledge_concept_relations', 'document_id'],
  ['knowledge_concept_relations', 'from_concept_id'],
  ['knowledge_concept_relations', 'to_concept_id'],
  ['flashcards', 'document_id'],
  ['flashcards', 'concept_id'],
  ['learning_events', 'student_id'],
  ['concept_masteries', 'student_id'],
  ['concept_masteries', 'concept_id'],
  ['review_schedules', 'student_id'],
  ['review_schedules', 'flashcard_id'],
  ['ai_generation_jobs', 'document_id'],
  ['exam_attempts', 'exam_id'],
  ['exam_attempts', 'student_id'],
  ['study_analyses', 'student_id'],
];

const requiredObjectIds: readonly [string, string][] = objectIdFields.filter(
  ([collection, field]) => !(collection === 'learning_materials' && field === 'owner_id'),
);

const requiredFields: readonly [string, string][] = [
  ...requiredObjectIds,
  ['learning_materials', 's3_key'],
  ['knowledge_maps', 'version'],
  ['knowledge_topics', 'stable_key'],
  ['knowledge_concepts', 'stable_key'],
  ['knowledge_concepts', 'version'],
  ['knowledge_concept_relations', 'type'],
  ['learning_events', 'client_event_id'],
  ['review_schedules', 'next_review_at'],
  ['ai_generation_jobs', 'idempotency_key'],
  ['ai_generation_jobs', 'content_version'],
  ['ai_generation_jobs', 'generation_version'],
];

export const STUDY_COACH_INTEGRITY_CHECKS: readonly IntegrityCheckDefinition[] = [
  ...STUDY_COACH_EXPECTED_INDEXES.filter(({ unique }) => unique).map(duplicateCheck),
  ...objectIdFields.map(([collection, field]) => objectIdCheck(collection, field)),
  objectIdCheck('study_analyses', 'attempt_id'),
  ...requiredFields.map(([collection, field]) => requiredCheck(collection, field)),
  orphanCheck('knowledge_maps', 'document_id', 'learning_materials'),
  orphanCheck('knowledge_topics', 'knowledge_map_id', 'knowledge_maps'),
  orphanCheck('knowledge_topics', 'document_id', 'learning_materials'),
  orphanCheck('knowledge_concepts', 'topic_id', 'knowledge_topics'),
  orphanCheck('knowledge_concepts', 'document_id', 'learning_materials'),
  orphanCheck('knowledge_concept_relations', 'from_concept_id', 'knowledge_concepts'),
  orphanCheck('knowledge_concept_relations', 'to_concept_id', 'knowledge_concepts'),
  orphanCheck('flashcards', 'document_id', 'learning_materials'),
  orphanCheck('flashcards', 'concept_id', 'knowledge_concepts'),
  orphanCheck('concept_masteries', 'concept_id', 'knowledge_concepts'),
  orphanCheck('review_schedules', 'flashcard_id', 'flashcards'),
  orphanCheck('ai_generation_jobs', 'document_id', 'learning_materials'),
];

export interface MigrationAction {
  type: 'CREATE' | 'CREATE_REPLACEMENT' | 'DROP_REPLACED_LEGACY';
  collection: string;
  indexName: string;
  reason: string;
}

export interface MigrationPlan {
  status: 'READY' | 'BLOCKED';
  actions: MigrationAction[];
  blockers: string[];
  warnings: string[];
}

export function buildMigrationPlan(
  audit: IndexAuditReport,
  conflictCheckIds: readonly string[] = [],
): MigrationPlan {
  const blockers = conflictCheckIds.map((id) => `data conflict: ${id}`);
  const actions: MigrationAction[] = [];
  const legacyExpected = STUDY_COACH_EXPECTED_INDEXES.find(
    ({ name }) => name === STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
  );

  for (const check of audit.checks) {
    if (check.status === 'PASS') continue;
    const isLegacyCorrection =
      check.name === STUDY_ANALYSIS_PARTIAL_INDEX_NAME &&
      check.status === 'MISMATCH' &&
      check.actual?.name === LEGACY_STUDY_ANALYSIS_INDEX_NAME &&
      equal(check.actual.key, legacyExpected?.key) &&
      check.actual.unique === true &&
      check.actual.partialFilterExpression === null;

    if (check.status === 'MISMATCH' && !isLegacyCorrection) {
      blockers.push(
        `index mismatch: ${check.collection}.${check.name} (${check.differences.join(', ')})`,
      );
      continue;
    }
    actions.push({
      type: isLegacyCorrection ? 'CREATE_REPLACEMENT' : 'CREATE',
      collection: check.collection,
      indexName: check.name,
      reason: isLegacyCorrection
        ? 'replace legacy global uniqueness with verified partial uniqueness'
        : 'required index is missing',
    });
  }

  const correctReplacementExists = audit.checks.some(
    ({ name, status }) => name === STUDY_ANALYSIS_PARTIAL_INDEX_NAME && status === 'PASS',
  );
  const legacyIsUnexpected = audit.unexpected.some(
    ({ collection, name }) =>
      collection === 'study_analyses' && name === LEGACY_STUDY_ANALYSIS_INDEX_NAME,
  );
  const replacementWillBeCreated = actions.some(
    ({ indexName }) => indexName === STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
  );
  if (legacyIsUnexpected && (correctReplacementExists || replacementWillBeCreated)) {
    actions.push({
      type: 'DROP_REPLACED_LEGACY',
      collection: 'study_analyses',
      indexName: LEGACY_STUDY_ANALYSIS_INDEX_NAME,
      reason: 'correct replacement must be re-verified before this drop',
    });
  } else if (actions.some(({ type }) => type === 'CREATE_REPLACEMENT')) {
    actions.push({
      type: 'DROP_REPLACED_LEGACY',
      collection: 'study_analyses',
      indexName: LEGACY_STUDY_ANALYSIS_INDEX_NAME,
      reason: 'correct replacement must be re-verified before this drop',
    });
  }

  return {
    status: blockers.length === 0 ? 'READY' : 'BLOCKED',
    actions: blockers.length === 0 ? actions : [],
    blockers,
    warnings: audit.unexpected
      .filter(({ name }) => name !== LEGACY_STUDY_ANALYSIS_INDEX_NAME)
      .map(({ collection, name }) => `unexpected index retained: ${collection}.${name}`),
  };
}

export interface MigrationSafetyInput {
  apply: boolean;
  databaseName: string | null;
  environment: string | undefined;
  declaredEnvironment: string | undefined;
  declaredTarget: string | undefined;
  authorized: string | undefined;
  backupVerified: string | undefined;
  restoreVerified: string | undefined;
  ephemeral: string | undefined;
  productionAuthorized: string | undefined;
  confirmation: string | undefined;
}

export interface MigrationSafetyResult {
  status: 'READ_ONLY' | 'AUTHORIZED' | 'BLOCKED';
  environment: string;
  databaseName: string | null;
  blockers: string[];
}

export function assessMigrationSafety(input: MigrationSafetyInput): MigrationSafetyResult {
  const environment = input.environment ?? 'unknown';
  if (!input.apply) {
    return {
      status: 'READ_ONLY',
      environment,
      databaseName: input.databaseName,
      blockers: [],
    };
  }

  const blockers: string[] = [];
  if (!['development', 'test', 'staging', 'production'].includes(environment)) {
    blockers.push('environment must be explicitly development, test, staging, or production');
  }
  if (!input.databaseName) blockers.push('database name could not be identified');
  if (input.declaredEnvironment !== environment) {
    blockers.push('declared environment does not match --environment');
  }
  if (input.declaredTarget !== input.databaseName) {
    blockers.push('declared target database does not match connection target');
  }
  if (input.authorized !== 'YES') {
    blockers.push('mutation authorization is not confirmed');
  }
  if (environment === 'production' && input.productionAuthorized !== 'YES') {
    blockers.push('production-specific authorization is not confirmed');
  }

  const disposableTest =
    environment === 'test' &&
    input.ephemeral === 'YES' &&
    /(^|[-_])(test|integration|e2e)([-_]|$)/i.test(input.databaseName ?? '');
  if (!disposableTest) {
    if (input.backupVerified !== 'YES') {
      blockers.push('backup/snapshot is not verified');
    }
    if (input.restoreVerified !== 'YES') {
      blockers.push('restore procedure is not verified');
    }
  }

  const expectedConfirmation = `APPLY:${input.databaseName ?? '<unknown>'}:${STUDY_COACH_INDEX_MIGRATION_VERSION}`;
  if (input.confirmation !== expectedConfirmation) {
    blockers.push('exact migration confirmation is missing');
  }

  return {
    status: blockers.length === 0 ? 'AUTHORIZED' : 'BLOCKED',
    environment,
    databaseName: input.databaseName,
    blockers,
  };
}
