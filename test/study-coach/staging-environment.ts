import { STUDY_COACH_INDEX_MIGRATION_VERSION } from '../../src/database/migrations/study-coach-index-migration';

export interface StagingEnvironmentGate {
  enabled: boolean;
  environment: string;
  databaseName: string | null;
  runId: string | null;
  blockers: string[];
}

export function databaseNameFromUrl(value: string | undefined): string | null {
  if (!value) return null;
  try {
    const name = new URL(value).pathname.replace(/^\//, '');
    return name ? decodeURIComponent(name) : null;
  } catch {
    return null;
  }
}

export function assessStagingEnvironment(
  environment: NodeJS.ProcessEnv = process.env,
): StagingEnvironmentGate {
  const nodeEnvironment = environment.NODE_ENV ?? 'unknown';
  const databaseName = databaseNameFromUrl(environment.DATABASE_URL);
  const runId = environment.STUDY_COACH_STAGING_RUN_ID ?? null;
  const blockers: string[] = [];

  if (nodeEnvironment !== 'staging') blockers.push('NODE_ENV must equal staging');
  if (environment.STUDY_COACH_ENABLE_MUTATION_TESTS !== 'true') {
    blockers.push('STUDY_COACH_ENABLE_MUTATION_TESTS must equal true');
  }
  if (environment.STUDY_COACH_STAGING_ISOLATION_CONFIRMED !== 'true') {
    blockers.push('explicit isolation evidence is missing');
  }
  if ((environment.STUDY_COACH_STAGING_ISOLATION_EVIDENCE?.trim().length ?? 0) < 8) {
    blockers.push('staging isolation evidence reference is missing');
  }
  if (!databaseName) blockers.push('database name cannot be derived');
  if (environment.STUDY_COACH_STAGING_DATABASE !== databaseName) {
    blockers.push('declared staging database does not match DATABASE_URL');
  }
  if (!runId || !/^STUDY_COACH_E2E_[A-Za-z0-9_-]+$/.test(runId)) {
    blockers.push('a valid synthetic fixture run ID is required');
  }
  if (
    environment.STUDY_COACH_DB_MIGRATION_VERIFIED_VERSION !==
    STUDY_COACH_INDEX_MIGRATION_VERSION
  ) {
    blockers.push('Study Coach database migration is not verified');
  }

  return {
    enabled: blockers.length === 0,
    environment: nodeEnvironment,
    databaseName,
    runId,
    blockers,
  };
}

export const stagingEnvironment = assessStagingEnvironment();
export const describeStaging = stagingEnvironment.enabled ? describe : describe.skip;
