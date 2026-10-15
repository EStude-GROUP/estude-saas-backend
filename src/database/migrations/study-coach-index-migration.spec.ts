import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import {
  ActualIndex,
  assessMigrationSafety,
  auditIndexes,
  buildMigrationPlan,
  ExpectedIndex,
  LEGACY_STUDY_ANALYSIS_INDEX_NAME,
  STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
  STUDY_COACH_EXPECTED_INDEXES,
  STUDY_COACH_INDEX_MIGRATION_VERSION,
  STUDY_COACH_INTEGRITY_CHECKS,
} from './study-coach-index-migration';

const schemaModels = [
  'LearningMaterial',
  'KnowledgeMap',
  'KnowledgeTopic',
  'KnowledgeConcept',
  'KnowledgeConceptRelation',
  'Flashcard',
  'LearningEvent',
  'ConceptMastery',
  'ReviewSchedule',
  'Recommendation',
  'AiGenerationJob',
  'Exam',
  'Question',
  'ExamAttempt',
  'StudyAnalysis',
] as const;

function prismaIndexInventory(): Array<{
  collection: string;
  name: string;
  key: Record<string, 1>;
  unique: boolean;
}> {
  const schema = readFileSync(join(process.cwd(), 'prisma', 'schema.prisma'), 'utf8');
  return schemaModels.flatMap((modelName) => {
    const block = schema.match(new RegExp(`model ${modelName} \\{([\\s\\S]*?)\\n\\}`, 'm'))?.[1];
    if (!block) throw new Error(`Prisma model not found: ${modelName}`);
    const collection = block.match(/@@map\("([^"]+)"\)/)?.[1];
    if (!collection) throw new Error(`Prisma collection map not found: ${modelName}`);

    const fieldMaps = new Map<string, string>();
    for (const line of block.split('\n')) {
      const field = line.match(/^\s+(\w+)\s+/)?.[1];
      if (!field || field.startsWith('@@')) continue;
      fieldMaps.set(field, line.match(/@map\("([^"]+)"\)/)?.[1] ?? field);
    }

    const declarations: Array<{ fields: string[]; unique: boolean }> = [];
    for (const match of block.matchAll(/@@(index|unique)\(\[([^\]]+)\]\)/g)) {
      declarations.push({
        unique: match[1] === 'unique',
        fields: match[2].split(',').map((field) => field.trim()),
      });
    }
    for (const line of block.split('\n')) {
      if (!line.includes('@unique') || line.includes('@@unique')) continue;
      const field = line.match(/^\s+(\w+)\s+/)?.[1];
      if (field) declarations.push({ unique: true, fields: [field] });
    }

    return declarations.map(({ fields, unique }) => {
      const databaseFields = fields.map((field) => fieldMaps.get(field) ?? field);
      return {
        collection,
        name: `${collection}_${databaseFields.join('_')}_${unique ? 'key' : 'idx'}`,
        key: Object.fromEntries(databaseFields.map((field) => [field, 1])),
        unique,
      };
    });
  });
}

function actual(expected: ExpectedIndex): ActualIndex {
  return {
    name: expected.name,
    key: expected.key,
    ...(expected.unique ? { unique: true } : {}),
    ...(expected.partialFilterExpression
      ? { partialFilterExpression: expected.partialFilterExpression }
      : {}),
    ...(expected.sparse ? { sparse: true } : {}),
    ...(expected.expireAfterSeconds !== undefined
      ? { expireAfterSeconds: expected.expireAfterSeconds }
      : {}),
    ...(expected.collation ? { collation: expected.collation } : {}),
  };
}

function fullyMigrated(): Record<string, ActualIndex[]> {
  return STUDY_COACH_EXPECTED_INDEXES.reduce<Record<string, ActualIndex[]>>((result, expected) => {
    (result[expected.collection] ??= [{ name: '_id_', key: { _id: 1 } }]).push(actual(expected));
    return result;
  }, {});
}

describe('Study Coach database index migration', () => {
  it('matches every current Prisma index plus the one manual partial index', () => {
    const byIdentity = (
      left: { collection: string; name: string },
      right: { collection: string; name: string },
    ) => `${left.collection}.${left.name}`.localeCompare(`${right.collection}.${right.name}`);
    const prismaIndexes = prismaIndexInventory().sort(byIdentity);
    const manifestPrismaIndexes = STUDY_COACH_EXPECTED_INDEXES.filter(
      ({ source }) => source === 'prisma',
    )
      .map(({ collection, name, key, unique }) => ({
        collection,
        name,
        key,
        unique: unique === true,
      }))
      .sort(byIdentity);

    expect(manifestPrismaIndexes).toEqual(prismaIndexes);
    expect(STUDY_COACH_EXPECTED_INDEXES.filter(({ source }) => source === 'manual')).toEqual([
      expect.objectContaining({
        name: STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
        unique: true,
        partialFilterExpression: { attempt_id: { $type: 'objectId' } },
      }),
    ]);
  });

  it('plans all current schema indexes for an empty database', () => {
    const audit = auditIndexes({});
    const plan = buildMigrationPlan(audit);

    const expectedCount = prismaIndexInventory().length + 1;
    expect(audit.summary.MISSING).toBe(expectedCount);
    expect(plan.status).toBe('READY');
    expect(plan.actions.filter(({ type }) => type === 'CREATE')).toHaveLength(expectedCount);
  });

  it('is a no-op for an already migrated database and on rerun', () => {
    const firstPlan = buildMigrationPlan(auditIndexes(fullyMigrated()));
    const rerunPlan = buildMigrationPlan(auditIndexes(fullyMigrated()));

    expect(firstPlan).toMatchObject({ status: 'READY', actions: [] });
    expect(rerunPlan).toEqual(firstPlan);
  });

  it('creates only indexes missing from a partial migration', () => {
    const state = fullyMigrated();
    const removed = state.learning_events.pop();
    const plan = buildMigrationPlan(auditIndexes(state));

    expect(removed?.name).toBe('learning_events_event_type_mastery_processed_at_created_at_idx');
    expect(plan.actions).toEqual([
      expect.objectContaining({
        type: 'CREATE',
        indexName: 'learning_events_event_type_mastery_processed_at_created_at_idx',
      }),
    ]);
  });

  it('reports and retains an unexpected index', () => {
    const state = fullyMigrated();
    state.flashcards.push({ name: 'operator_index', key: { created_at: -1 } });
    const audit = auditIndexes(state);
    const plan = buildMigrationPlan(audit);

    expect(audit.unexpected).toEqual([
      expect.objectContaining({ name: 'operator_index', status: 'UNEXPECTED' }),
    ]);
    expect(plan.actions).toEqual([]);
    expect(plan.warnings).toContain('unexpected index retained: flashcards.operator_index');
  });

  it('blocks an existing index with incorrect semantics', () => {
    const state = fullyMigrated();
    const target = state.learning_events.find(
      ({ name }) => name === 'learning_events_student_id_client_event_id_key',
    );
    if (target) delete target.unique;

    const audit = auditIndexes(state);
    const plan = buildMigrationPlan(audit);

    expect(audit.summary.MISMATCH).toBe(1);
    expect(plan.status).toBe('BLOCKED');
    expect(plan.actions).toEqual([]);
    expect(plan.blockers[0]).toContain('unique');
  });

  it('plans create-verify-drop for the legacy StudyAnalysis index', () => {
    const state = fullyMigrated();
    state.study_analyses = state.study_analyses.filter(
      ({ name }) => name !== STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
    );
    state.study_analyses.push({
      name: LEGACY_STUDY_ANALYSIS_INDEX_NAME,
      key: { attempt_id: 1 },
      unique: true,
    });

    const plan = buildMigrationPlan(auditIndexes(state));

    expect(plan.status).toBe('READY');
    expect(plan.actions).toEqual([
      expect.objectContaining({
        type: 'CREATE_REPLACEMENT',
        indexName: STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
      }),
      expect.objectContaining({
        type: 'DROP_REPLACED_LEGACY',
        indexName: LEGACY_STUDY_ANALYSIS_INDEX_NAME,
      }),
    ]);
  });

  it('removes the legacy index only when a correct replacement exists', () => {
    const state = fullyMigrated();
    state.study_analyses.push({
      name: LEGACY_STUDY_ANALYSIS_INDEX_NAME,
      key: { attempt_id: 1 },
      unique: true,
    });

    const plan = buildMigrationPlan(auditIndexes(state));

    expect(plan.actions).toEqual([expect.objectContaining({ type: 'DROP_REPLACED_LEGACY' })]);
  });

  it('blocks every mutation when duplicate conflicts are detected', () => {
    const plan = buildMigrationPlan(auditIndexes({}), [
      'duplicate:learning_events:student_id+client_event_id',
    ]);

    expect(plan.status).toBe('BLOCKED');
    expect(plan.actions).toEqual([]);
    expect(plan.blockers).toContain(
      'data conflict: duplicate:learning_events:student_id+client_event_id',
    );
  });
});

describe('Study Coach data safety checks', () => {
  it.each([
    'duplicate:learning_events:student_id+client_event_id',
    'duplicate:concept_masteries:student_id+concept_id',
    'duplicate:study_analyses:attempt_id',
    'duplicate:ai_generation_jobs:idempotency_key',
  ])('contains the required conflict detector %s', (id) => {
    expect(STUDY_COACH_INTEGRITY_CHECKS).toEqual(
      expect.arrayContaining([expect.objectContaining({ id })]),
    );
  });

  it('uses ObjectId-only semantics for StudyAnalysis attempt conflicts', () => {
    const check = STUDY_COACH_INTEGRITY_CHECKS.find(
      ({ id }) => id === 'duplicate:study_analyses:attempt_id',
    );

    expect(check?.pipeline[0]).toEqual({
      $match: { attempt_id: { $type: 'objectId' } },
    });
  });
});

describe('Study Coach migration safety gate', () => {
  const authorized = {
    apply: true,
    databaseName: 'estude-staging',
    environment: 'staging',
    declaredEnvironment: 'staging',
    declaredTarget: 'estude-staging',
    authorized: 'YES',
    backupVerified: 'YES',
    restoreVerified: 'YES',
    ephemeral: undefined,
    productionAuthorized: undefined,
    confirmation: `APPLY:estude-staging:${STUDY_COACH_INDEX_MIGRATION_VERSION}`,
  } as const;

  it('keeps audit mode read-only without mutation credentials', () => {
    expect(
      assessMigrationSafety({
        ...authorized,
        apply: false,
        environment: undefined,
        declaredEnvironment: undefined,
        declaredTarget: undefined,
        authorized: undefined,
        backupVerified: undefined,
        restoreVerified: undefined,
        productionAuthorized: undefined,
        confirmation: undefined,
      }),
    ).toMatchObject({ status: 'READ_ONLY', environment: 'unknown' });
  });

  it('authorizes an explicitly identified staging target with recovery proof', () => {
    expect(assessMigrationSafety(authorized)).toMatchObject({
      status: 'AUTHORIZED',
      blockers: [],
    });
  });

  it('authorizes an explicitly identified development target with recovery proof', () => {
    expect(
      assessMigrationSafety({
        ...authorized,
        databaseName: 'estude',
        environment: 'development',
        declaredEnvironment: 'development',
        declaredTarget: 'estude',
        confirmation: `APPLY:estude:${STUDY_COACH_INDEX_MIGRATION_VERSION}`,
      }),
    ).toMatchObject({ status: 'AUTHORIZED', blockers: [] });
  });

  it('blocks apply when target, authorization, backup, restore, and confirmation are absent', () => {
    const result = assessMigrationSafety({
      ...authorized,
      declaredTarget: undefined,
      authorized: undefined,
      backupVerified: undefined,
      restoreVerified: undefined,
      confirmation: undefined,
    });

    expect(result.status).toBe('BLOCKED');
    expect(result.blockers).toHaveLength(5);
  });

  it('allows a clearly named disposable integration database without backup', () => {
    expect(
      assessMigrationSafety({
        ...authorized,
        databaseName: 'estude-integration-test',
        environment: 'test',
        declaredEnvironment: 'test',
        declaredTarget: 'estude-integration-test',
        backupVerified: undefined,
        restoreVerified: undefined,
        ephemeral: 'YES',
        confirmation: `APPLY:estude-integration-test:${STUDY_COACH_INDEX_MIGRATION_VERSION}`,
      }),
    ).toMatchObject({ status: 'AUTHORIZED', blockers: [] });
  });

  it('requires a separate production authorization', () => {
    const result = assessMigrationSafety({
      ...authorized,
      environment: 'production',
      declaredEnvironment: 'production',
      productionAuthorized: undefined,
    });

    expect(result.status).toBe('BLOCKED');
    expect(result.blockers).toContain('production-specific authorization is not confirmed');
  });
});
