import { Prisma, StudyCoachProcessingStatus } from '@prisma/client';
import request from 'supertest';
import { GeminiLearningInsightService } from '../../src/modules/study-coach/infrastructure/gemini-learning-insight.service';
import { authorization, createStagingHarness, StagingHarness } from './staging-harness';
import { stagingEnvironment } from './staging-environment';

const describeAiFailure =
  stagingEnvironment.enabled && process.env.STUDY_COACH_INSIGHTS_ENABLED === 'true'
    ? describe
    : describe.skip;

describeAiFailure('Study Coach controlled AI provider failure E2E', () => {
  let harness: StagingHarness;
  const generate = jest.fn(
    (input: Parameters<GeminiLearningInsightService['generate']>[0]) => {
      void input;
      return Promise.reject(new Error('STUDY_COACH_E2E_CONTROLLED_PROVIDER_ERROR'));
    },
  );

  beforeAll(async () => {
    // The provider boundary is the sole mock. Nest, HTTP, JWT, Prisma, MongoDB, analytics,
    // reservation, validation, fallback, and persistence remain real.
    harness = await createStagingHarness({
      insightGeneratorOverride: {
        getProfile: () => ({ provider: 'gemini', model: 'controlled-failure' }),
        generate,
      },
    });
  });

  afterAll(async () => {
    await harness?.close();
  });

  it('keeps one consistent failed reservation and never retries the same deterministic input', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/flashcards/${harness.fixture.flashcardId}/review`)
      .set('Authorization', token)
      .send({ rating: 2, clientEventId: `ai-failure-evidence-${Date.now()}` })
      .expect(201);

    const payload = {
      scope: 'DOCUMENT',
      documentId: harness.fixture.materialId,
      language: 'vi',
    };
    const concurrent = await Promise.all(
      Array.from({ length: 10 }, () =>
        request(harness.app.getHttpServer())
          .post('/api/v1/study-coach/insights/generate')
          .set('Authorization', token)
          .send(payload),
      ),
    );
    expect(concurrent.every(({ status }) => status === 201)).toBe(true);
    const reservationIds = new Set(concurrent.map(({ body }) => body.data.id as string));
    expect(reservationIds.size).toBe(1);

    const replay = await request(harness.app.getHttpServer())
      .post('/api/v1/study-coach/insights/generate')
      .set('Authorization', token)
      .send(payload)
      .expect(201);
    expect(replay.body.data).toEqual(
      expect.objectContaining({
        status: StudyCoachProcessingStatus.FAILED,
        source: 'FALLBACK',
        errorCode: 'TEMPORARY_PROVIDER_ERROR',
        providerFailureRetryable: true,
        canRegenerateSameInput: false,
        summary: expect.any(String),
        strengths: expect.any(Array),
        weakAreas: expect.any(Array),
        progress: expect.any(Array),
        nextActions: expect.any(Array),
      }),
    );
    expect(replay.body.data).toMatchObject({
      id: [...reservationIds][0],
      status: StudyCoachProcessingStatus.FAILED,
      errorCode: 'TEMPORARY_PROVIDER_ERROR',
      canRegenerateSameInput: false,
    });
    expect(generate).toHaveBeenCalledTimes(1);

    const records = await harness.prisma.studyAnalysis.findMany({
      where: {
        studentId: harness.fixture.studentA.id,
        documentId: harness.fixture.materialId,
        scopeType: 'DOCUMENT',
      },
    });
    expect(records).toHaveLength(1);
    expect(records[0]).toMatchObject({
      insightStatus: StudyCoachProcessingStatus.FAILED,
      errorCode: 'TEMPORARY_PROVIDER_ERROR',
      retryable: true,
    });
    const report = records[0].report as Prisma.JsonObject;
    expect(report.source).toBe('FALLBACK');
    expect(report.insight).toEqual(expect.any(Object));
    expect(JSON.stringify(records[0])).not.toContain('STUDY_COACH_E2E_CONTROLLED_PROVIDER_ERROR');

    const foreign = await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/insights/${records[0].id}`)
      .set('Authorization', authorization.bearer(harness.fixture.studentB))
      .expect(404);
    expect(JSON.stringify(foreign.body)).not.toContain(harness.fixture.studentA.id);
    expect(JSON.stringify(foreign.body)).not.toContain('controlled-failure');
  });
});
