import {
  assessStagingEnvironment,
  databaseNameFromUrl,
  stagingEnvironment,
} from './staging-environment';
import { STUDY_COACH_INDEX_MIGRATION_VERSION } from '../../src/database/migrations/study-coach-index-migration';

describe('Study Coach staging environment safety', () => {
  it('derives the database without exposing credentials', () => {
    expect(
      databaseNameFromUrl('mongodb+srv://username:password@example.invalid/estude-e2e?retryWrites=true'),
    ).toBe('estude-e2e');
  });

  it('blocks mutation when explicit isolation evidence is absent', () => {
    const result = assessStagingEnvironment({
      NODE_ENV: 'staging',
      DATABASE_URL: 'mongodb://localhost/estude-e2e',
      STUDY_COACH_ENABLE_MUTATION_TESTS: 'true',
      STUDY_COACH_STAGING_DATABASE: 'estude-e2e',
      STUDY_COACH_STAGING_RUN_ID: 'STUDY_COACH_E2E_LOCAL',
      STUDY_COACH_DB_MIGRATION_VERIFIED_VERSION: STUDY_COACH_INDEX_MIGRATION_VERSION,
    });

    expect(result.enabled).toBe(false);
    expect(result.blockers).toContain('explicit isolation evidence is missing');
  });

  it('opens only when every staging and migration assertion matches', () => {
    const result = assessStagingEnvironment({
      NODE_ENV: 'staging',
      DATABASE_URL: 'mongodb://localhost/estude-e2e',
      STUDY_COACH_ENABLE_MUTATION_TESTS: 'true',
      STUDY_COACH_STAGING_ISOLATION_CONFIRMED: 'true',
      STUDY_COACH_STAGING_ISOLATION_EVIDENCE: 'ticket-STG-1234',
      STUDY_COACH_STAGING_DATABASE: 'estude-e2e',
      STUDY_COACH_STAGING_RUN_ID: 'STUDY_COACH_E2E_LOCAL',
      STUDY_COACH_DB_MIGRATION_VERIFIED_VERSION: STUDY_COACH_INDEX_MIGRATION_VERSION,
    });

    expect(result).toMatchObject({
      enabled: true,
      environment: 'staging',
      databaseName: 'estude-e2e',
      runId: 'STUDY_COACH_E2E_LOCAL',
      blockers: [],
    });
  });

  it('reports whether this process may bootstrap mutation suites', () => {
    if (!stagingEnvironment.enabled) {
      expect(stagingEnvironment.blockers.length).toBeGreaterThan(0);
      return;
    }
    expect(stagingEnvironment).toMatchObject({
      enabled: true,
      environment: 'staging',
      databaseName: process.env.STUDY_COACH_STAGING_DATABASE,
    });
  });
});
