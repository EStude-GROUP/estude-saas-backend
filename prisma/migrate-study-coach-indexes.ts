import { Prisma, PrismaClient } from '@prisma/client';
import { MongoClient } from 'mongodb';
import {
  ActualIndex,
  assessMigrationSafety,
  auditIndexes,
  buildMigrationPlan,
  ExpectedIndex,
  indexDifferences,
  LEGACY_STUDY_ANALYSIS_INDEX_NAME,
  STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
  STUDY_COACH_COLLECTIONS,
  STUDY_COACH_EXPECTED_INDEXES,
  STUDY_COACH_INDEX_MIGRATION_VERSION,
  STUDY_COACH_INTEGRITY_CHECKS,
} from '../src/database/migrations/study-coach-index-migration';

type RawDocument = Record<string, unknown>;

interface IntegrityResult {
  id: string;
  collection: string;
  category: string;
  description: string;
  status: 'PASS' | 'FAIL';
  conflictCount: number;
}

interface AppliedAction {
  type: string;
  collection: string;
  indexName: string;
  status: 'APPLIED' | 'SKIPPED';
}

let operationStage = 'initialization';

function logAppliedAction(action: AppliedAction): void {
  console.log(
    JSON.stringify({
      migration: STUDY_COACH_INDEX_MIGRATION_VERSION,
      event: 'MIGRATION_ACTION',
      timestamp: new Date().toISOString(),
      ...action,
    }),
  );
}

function asInput(value: RawDocument): Prisma.InputJsonObject {
  return value as Prisma.InputJsonObject;
}

function databaseNameFromConnection(connection: string | undefined): string | null {
  if (!connection) return null;
  try {
    const pathname = new URL(connection).pathname.replace(/^\//, '');
    return pathname ? decodeURIComponent(pathname) : null;
  } catch {
    return null;
  }
}

function cursorBatch(response: unknown): RawDocument[] {
  const record = response as RawDocument;
  const cursor = record.cursor as RawDocument | undefined;
  return Array.isArray(cursor?.firstBatch) ? (cursor.firstBatch as RawDocument[]) : [];
}

function publicServerInfo(buildInfo: unknown, hello: unknown) {
  const build = buildInfo as RawDocument;
  const state = hello as RawDocument;
  const replicaSetName = typeof state.setName === 'string' ? state.setName : null;
  const logicalSessionTimeoutMinutes =
    typeof state.logicalSessionTimeoutMinutes === 'number'
      ? state.logicalSessionTimeoutMinutes
      : null;
  const isWritablePrimary = state.isWritablePrimary === true || state.ismaster === true;
  return {
    version: typeof build.version === 'string' ? build.version : null,
    replicaSetName,
    logicalSessionTimeoutMinutes,
    isWritablePrimary,
    transactionPreconditions:
      replicaSetName && logicalSessionTimeoutMinutes !== null ? 'PASS' : 'FAIL',
  };
}

async function listCollectionNames(prisma: PrismaClient): Promise<Set<string>> {
  const response = await prisma.$runCommandRaw(
    asInput({ listCollections: 1, nameOnly: true, cursor: { batchSize: 200 } }),
  );
  return new Set(
    cursorBatch(response)
      .map(({ name }) => name)
      .filter((name): name is string => typeof name === 'string'),
  );
}

async function listIndexes(
  prisma: PrismaClient,
  collectionNames: ReadonlySet<string>,
): Promise<Record<string, ActualIndex[]>> {
  const indexes: Record<string, ActualIndex[]> = {};
  for (const collection of STUDY_COACH_COLLECTIONS) {
    if (!collectionNames.has(collection)) {
      indexes[collection] = [];
      continue;
    }
    try {
      const response = await prisma.$runCommandRaw(
        asInput({ listIndexes: collection, cursor: { batchSize: 200 } }),
      );
      indexes[collection] = cursorBatch(response);
    } catch {
      // Prisma 6 cannot deserialize MongoDB 7 listIndexes output when a partial
      // filter contains a field named "$type" ("Unknown tagged value"). Use the
      // official driver for lossless metadata instead of $indexStats: Atlas may
      // omit its optional `spec`, which would turn unique/partial options into
      // false negatives and could make a safe replacement impossible to verify.
      indexes[collection] = await listIndexesThroughDriver(collection);
    }
  }
  return indexes;
}

async function listIndexesThroughDriver(collection: string): Promise<ActualIndex[]> {
  const connection = process.env.DATABASE_URL;
  const databaseName = databaseNameFromConnection(connection);
  if (!connection || !databaseName) {
    throw new Error('DATABASE_URL must identify a database for native index inspection');
  }

  const client = new MongoClient(connection, { serverSelectionTimeoutMS: 10_000 });
  try {
    const rows = await client.db(databaseName).collection(collection).listIndexes().toArray();
    return rows.map((row) => {
      const raw = row as unknown as RawDocument;
      return {
        name: typeof raw.name === 'string' ? raw.name : undefined,
        key:
          raw.key && typeof raw.key === 'object'
            ? (raw.key as Record<string, unknown>)
            : undefined,
        unique: raw.unique === true,
        sparse: raw.sparse === true,
        hidden: raw.hidden === true,
        expireAfterSeconds:
          typeof raw.expireAfterSeconds === 'number' ? raw.expireAfterSeconds : undefined,
        collation:
          raw.collation && typeof raw.collation === 'object'
            ? (raw.collation as Record<string, unknown>)
            : undefined,
        partialFilterExpression:
          raw.partialFilterExpression && typeof raw.partialFilterExpression === 'object'
            ? (raw.partialFilterExpression as Record<string, unknown>)
            : undefined,
      };
    });
  } finally {
    await client.close();
  }
}

async function runIntegrityAudit(
  prisma: PrismaClient,
  collectionNames: ReadonlySet<string>,
): Promise<IntegrityResult[]> {
  const results: IntegrityResult[] = [];
  for (const check of STUDY_COACH_INTEGRITY_CHECKS) {
    operationStage = `integrity:${check.id}`;
    if (!collectionNames.has(check.collection)) {
      results.push({
        ...check,
        status: 'PASS',
        conflictCount: 0,
      });
      continue;
    }
    const response = await prisma.$runCommandRaw(
      asInput({
        aggregate: check.collection,
        pipeline: check.pipeline,
        cursor: { batchSize: 1 },
        comment: STUDY_COACH_INDEX_MIGRATION_VERSION,
      }),
    );
    const first = cursorBatch(response)[0];
    const conflictCount = typeof first?.conflictCount === 'number' ? first.conflictCount : 0;
    results.push({
      ...check,
      status: conflictCount === 0 ? 'PASS' : 'FAIL',
      conflictCount,
    });
  }
  return results;
}

function mongoIndexDefinition(expected: ExpectedIndex): RawDocument {
  return {
    key: expected.key,
    name: expected.name,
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

async function createExpectedIndex(prisma: PrismaClient, expected: ExpectedIndex): Promise<void> {
  operationStage = `create-index:${expected.collection}.${expected.name}`;
  await prisma.$runCommandRaw(
    asInput({
      createIndexes: expected.collection,
      indexes: [mongoIndexDefinition(expected)],
      commitQuorum: 'votingMembers',
      comment: STUDY_COACH_INDEX_MIGRATION_VERSION,
    }),
  );
}

async function replacementIsVerified(prisma: PrismaClient): Promise<boolean> {
  const names = await listCollectionNames(prisma);
  const actual = await listIndexes(prisma, names);
  const expected = STUDY_COACH_EXPECTED_INDEXES.find(
    ({ name }) => name === STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
  );
  if (!expected) return false;
  const replacement = actual.study_analyses?.find(
    ({ name }) => name === STUDY_ANALYSIS_PARTIAL_INDEX_NAME,
  );
  return replacement ? indexDifferences(expected, replacement).length === 0 : false;
}

async function executePlan(
  prisma: PrismaClient,
  actions: ReturnType<typeof buildMigrationPlan>['actions'],
): Promise<AppliedAction[]> {
  const applied: AppliedAction[] = [];
  for (const action of actions) {
    if (action.type === 'DROP_REPLACED_LEGACY') {
      operationStage = 'verify-study-analysis-replacement';
      if (!(await replacementIsVerified(prisma))) {
        throw new Error('replacement index did not pass semantic verification');
      }
      const names = await listCollectionNames(prisma);
      const actual = await listIndexes(prisma, names);
      const legacyExists = actual.study_analyses?.some(
        ({ name }) => name === LEGACY_STUDY_ANALYSIS_INDEX_NAME,
      );
      if (!legacyExists) {
        const result = { ...action, status: 'SKIPPED' as const };
        applied.push(result);
        logAppliedAction(result);
        continue;
      }
      await prisma.$runCommandRaw(
        asInput({
          dropIndexes: 'study_analyses',
          index: LEGACY_STUDY_ANALYSIS_INDEX_NAME,
          comment: STUDY_COACH_INDEX_MIGRATION_VERSION,
        }),
      );
      const result = { ...action, status: 'APPLIED' as const };
      applied.push(result);
      logAppliedAction(result);
      continue;
    }

    const expected = STUDY_COACH_EXPECTED_INDEXES.find(({ name }) => name === action.indexName);
    if (!expected) throw new Error('migration plan references an unknown index');
    await createExpectedIndex(prisma, expected);
    const result = { ...action, status: 'APPLIED' as const };
    applied.push(result);
    logAppliedAction(result);
  }
  return applied;
}

async function main(): Promise<void> {
  const startedAt = new Date();
  const apply = process.argv.includes('--apply');
  const verifyOnly = process.argv.includes('--verify');
  if (apply && verifyOnly) {
    throw new Error('--apply and --verify are mutually exclusive');
  }
  const environmentArgument = process.argv.find((argument) =>
    argument.startsWith('--environment='),
  );
  const environment = environmentArgument?.split('=', 2)[1];
  const databaseName = databaseNameFromConnection(process.env.DATABASE_URL);
  const safety = assessMigrationSafety({
    apply,
    databaseName,
    environment,
    declaredEnvironment: process.env.STUDY_COACH_DB_MIGRATION_ENVIRONMENT,
    declaredTarget: process.env.STUDY_COACH_DB_MIGRATION_TARGET,
    authorized: process.env.STUDY_COACH_DB_MIGRATION_AUTHORIZED,
    backupVerified: process.env.STUDY_COACH_DB_MIGRATION_BACKUP_VERIFIED,
    restoreVerified: process.env.STUDY_COACH_DB_MIGRATION_RESTORE_VERIFIED,
    ephemeral: process.env.STUDY_COACH_DB_MIGRATION_EPHEMERAL,
    productionAuthorized: process.env.STUDY_COACH_DB_MIGRATION_PRODUCTION_AUTHORIZED,
    confirmation: process.env.STUDY_COACH_DB_MIGRATION_CONFIRM,
  });

  const prisma = new PrismaClient();
  try {
    operationStage = 'server-and-collection-inventory';
    const [buildInfo, hello, collectionNames] = await Promise.all([
      prisma.$runCommandRaw(asInput({ buildInfo: 1 })),
      prisma.$runCommandRaw(asInput({ hello: 1 })),
      listCollectionNames(prisma),
    ]);
    const server = publicServerInfo(buildInfo, hello);
    operationStage = 'index-inventory';
    const actualIndexes = await listIndexes(prisma, collectionNames);
    const indexAudit = auditIndexes(actualIndexes);
    operationStage = 'data-integrity-audit';
    const integrity = await runIntegrityAudit(prisma, collectionNames);
    const failedIntegrityChecks = integrity
      .filter(({ status }) => status === 'FAIL')
      .map(({ id }) => id);
    const plan = buildMigrationPlan(indexAudit, failedIntegrityChecks);
    const runtimeBlockers = [
      ...safety.blockers,
      ...(apply && server.transactionPreconditions !== 'PASS'
        ? ['MongoDB replica-set/session prerequisites are not satisfied']
        : []),
      ...(apply && !server.isWritablePrimary ? ['target is not a writable primary'] : []),
      ...(apply && plan.status === 'BLOCKED' ? plan.blockers : []),
    ];

    if (!apply || runtimeBlockers.length > 0) {
      const verificationPassed =
        indexAudit.checks.every(({ status }) => status === 'PASS') &&
        integrity.every(({ status }) => status === 'PASS') &&
        !actualIndexes.study_analyses?.some(
          ({ name }) => name === LEGACY_STUDY_ANALYSIS_INDEX_NAME,
        );
      console.log(
        JSON.stringify(
          {
            migration: STUDY_COACH_INDEX_MIGRATION_VERSION,
            mode: apply ? 'APPLY_BLOCKED' : verifyOnly ? 'READ_ONLY_VERIFY' : 'READ_ONLY_AUDIT',
            result: apply
              ? 'BLOCKED'
              : verifyOnly
                ? verificationPassed
                  ? 'PASS'
                  : 'FAIL'
                : 'AUDITED',
            startedAt: startedAt.toISOString(),
            endedAt: new Date().toISOString(),
            environmentSafety: {
              ...safety,
              blockers: runtimeBlockers,
            },
            database: {
              name: databaseName,
              server,
              expectedCollections: STUDY_COACH_COLLECTIONS,
              existingCollections: STUDY_COACH_COLLECTIONS.filter((name) =>
                collectionNames.has(name),
              ),
            },
            indexAudit,
            dataIntegrity: {
              summary: {
                pass: integrity.filter(({ status }) => status === 'PASS').length,
                fail: failedIntegrityChecks.length,
              },
              checks: integrity,
            },
            plan,
            mutations: [],
          },
          null,
          2,
        ),
      );
      if (apply) process.exitCode = 2;
      if (verifyOnly && !verificationPassed) process.exitCode = 3;
      return;
    }

    const mutations = await executePlan(prisma, plan.actions);
    const postCollections = await listCollectionNames(prisma);
    const postActualIndexes = await listIndexes(prisma, postCollections);
    const postIndexAudit = auditIndexes(postActualIndexes);
    const postIntegrity = await runIntegrityAudit(prisma, postCollections);
    const legacyStillExists = postActualIndexes.study_analyses?.some(
      ({ name }) => name === LEGACY_STUDY_ANALYSIS_INDEX_NAME,
    );
    const verificationPassed =
      postIndexAudit.checks.every(({ status }) => status === 'PASS') &&
      postIntegrity.every(({ status }) => status === 'PASS') &&
      !legacyStillExists;

    console.log(
      JSON.stringify(
        {
          migration: STUDY_COACH_INDEX_MIGRATION_VERSION,
          mode: 'APPLY',
          result: verificationPassed ? 'PASS' : 'FAIL',
          startedAt: startedAt.toISOString(),
          endedAt: new Date().toISOString(),
          environmentSafety: safety,
          database: {
            name: databaseName,
            server,
            expectedCollections: STUDY_COACH_COLLECTIONS,
            existingCollections: STUDY_COACH_COLLECTIONS.filter((name) =>
              postCollections.has(name),
            ),
          },
          preflight: { indexAudit, integrity },
          mutations,
          verification: {
            indexAudit: postIndexAudit,
            dataIntegrity: postIntegrity,
            legacyIndexRemoved: !legacyStillExists,
          },
        },
        null,
        2,
      ),
    );
    if (!verificationPassed) process.exitCode = 1;
  } finally {
    await prisma.$disconnect();
  }
}

main().catch((error: unknown) => {
  // Driver errors can contain a connection string. Keep operational output secret-safe.
  const errorRecord =
    error !== null && typeof error === 'object' ? (error as Record<string, unknown>) : {};
  console.error(
    JSON.stringify({
      migration: STUDY_COACH_INDEX_MIGRATION_VERSION,
      result: 'FAIL',
      stage: operationStage,
      errorType: typeof errorRecord.name === 'string' ? errorRecord.name : 'UnknownError',
      databaseCode:
        typeof errorRecord.code === 'string' || typeof errorRecord.code === 'number'
          ? errorRecord.code
          : null,
      databaseCodeName: typeof errorRecord.codeName === 'string' ? errorRecord.codeName : null,
      error: 'Migration command failed; inspect secret-safe database logs.',
    }),
  );
  process.exitCode = 1;
});
