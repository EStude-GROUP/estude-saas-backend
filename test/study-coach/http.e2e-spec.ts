import request from 'supertest';
import { authorization, createStagingHarness, StagingHarness } from './staging-harness';
import { describeStaging } from './staging-environment';

describeStaging('Study Coach HTTP E2E', () => {
  let harness: StagingHarness;

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    await harness?.close();
  });

  it('serves all Study Coach read endpoints through the real Nest application', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    const paths = [
      '/api/v1/study-coach/capabilities',
      '/api/v1/study-coach/materials?page=1&limit=10',
      `/api/v1/study-coach/materials/${harness.fixture.materialId}`,
      `/api/v1/study-coach/materials/${harness.fixture.materialId}/knowledge-map`,
      '/api/v1/study-coach/flashcards',
      '/api/v1/study-coach/flashcards/due?size=10',
      '/api/v1/study-coach/quizzes',
      '/api/v1/study-coach/mastery',
      '/api/v1/study-coach/insights?scope=STUDENT',
    ];

    for (const path of paths) {
      const response = await request(harness.app.getHttpServer())
        .get(path)
        .set('Authorization', token)
        .expect(200);
      expect(response.body.success).toBe(true);
    }
  });

  it('enforces pagination and returns only allow-listed material fields', async () => {
    const response = await request(harness.app.getHttpServer())
      .get('/api/v1/study-coach/materials?page=1&limit=2')
      .set('Authorization', authorization.bearer(harness.fixture.studentA))
      .expect(200);

    expect(response.body.data.meta).toMatchObject({ page: 1, limit: 2, total: 3 });
    expect(response.body.data.items).toHaveLength(2);
    const serialized = JSON.stringify(response.body.data);
    expect(serialized).not.toContain('s3Key');
    expect(serialized).not.toContain('contentHash');
    expect(serialized).not.toContain('provider');
  });

  it('returns 409 for processing state and 503 for inconsistent artifacts', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/materials/${harness.fixture.pendingMaterialId}/knowledge-map`)
      .set('Authorization', token)
      .expect(409);
    await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/materials/${harness.fixture.incoherentMaterialId}/knowledge-map`)
      .set('Authorization', token)
      .expect(503);
  });

  it('completes the flashcard due/read/review/due flow', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    const before = await request(harness.app.getHttpServer())
      .get('/api/v1/study-coach/flashcards/due?size=10')
      .set('Authorization', token)
      .expect(200);
    expect(before.body.data.cards).toEqual(
      expect.arrayContaining([expect.objectContaining({ id: harness.fixture.flashcardId })]),
    );

    await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/flashcards/${harness.fixture.flashcardId}`)
      .set('Authorization', token)
      .expect(200);
    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/flashcards/${harness.fixture.flashcardId}/review`)
      .set('Authorization', token)
      .send({ rating: 3, clientEventId: `http-review-${Date.now()}` })
      .expect(201);

    const after = await request(harness.app.getHttpServer())
      .get('/api/v1/study-coach/flashcards/due?size=10')
      .set('Authorization', token)
      .expect(200);
    expect(after.body.data.cards).not.toEqual(
      expect.arrayContaining([expect.objectContaining({ id: harness.fixture.flashcardId })]),
    );
  });

  it('accepts every supported flashcard self-rating and persists one event per review', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    const clientEventIds = [1, 2, 3, 4].map(
      (rating) => `http-review-rating-${rating}-${Date.now()}`,
    );

    for (const [index, clientEventId] of clientEventIds.entries()) {
      await request(harness.app.getHttpServer())
        .post(`/api/v1/study-coach/flashcards/${harness.fixture.flashcardId}/review`)
        .set('Authorization', token)
        .send({ rating: index + 1, clientEventId })
        .expect(201);
    }

    const [eventCount, schedule] = await Promise.all([
      harness.prisma.learningEvent.count({
        where: {
          studentId: harness.fixture.studentA.id,
          clientEventId: { in: clientEventIds },
        },
      }),
      harness.prisma.reviewSchedule.findUnique({
        where: {
          studentId_flashcardId: {
            studentId: harness.fixture.studentA.id,
            flashcardId: harness.fixture.flashcardId,
          },
        },
      }),
    ]);
    expect(eventCount).toBe(4);
    expect(schedule).not.toBeNull();
  });

  it('completes quiz and mastery flows without accepting client-owned scoring fields', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/${harness.fixture.examId}/start`)
      .set('Authorization', token)
      .send({
        questionCount: 10,
        clientEventId: `http-quiz-start-${Date.now()}`,
        score: 999,
        questions: [{ questionId: 'client-controlled' }],
      })
      .expect(400);

    const started = await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/${harness.fixture.examId}/start`)
      .set('Authorization', token)
      .send({
        clientEventId: `http-quiz-start-valid-${Date.now()}`,
      })
      .expect(201);
    const attemptId = started.body.data.attemptId as string;
    expect(started.body.data).toMatchObject({
      attemptId,
      totalQuestions: 1,
      answeredCount: 0,
      unansweredCount: 1,
    });
    expect(JSON.stringify(started.body.data)).not.toContain('correctOptionIndexes');

    const attempt = await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/quizzes/attempts/${attemptId}`)
      .set('Authorization', token)
      .expect(200);
    expect(JSON.stringify(attempt.body.data)).not.toContain('correctOptionIndexes');

    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/answers`)
      .set('Authorization', token)
      .send({
        questionId: harness.fixture.questionId,
        selectedOptionIndexes: [0],
        clientEventId: `http-quiz-answer-${Date.now()}`,
        score: 999,
        isCorrect: false,
      })
      .expect(400);

    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/answers`)
      .set('Authorization', token)
      .send({
        questionId: harness.fixture.questionId,
        selectedOptionIndexes: [0],
        clientEventId: `http-quiz-answer-valid-${Date.now()}`,
      })
      .expect(201)
      .expect(({ body }) => {
        expect(body.data).toMatchObject({ isCorrect: true, score: 1 });
      });

    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/submit`)
      .set('Authorization', token)
      .send({ clientEventId: `http-quiz-submit-${Date.now()}`, score: 999 })
      .expect(400);

    const submitted = await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/submit`)
      .set('Authorization', token)
      .send({ clientEventId: `http-quiz-submit-valid-${Date.now()}` })
      .expect(201);
    expect(submitted.body.data).toMatchObject({
      status: 'SUBMITTED',
      score: 1,
      correctCount: 1,
      incorrectCount: 0,
      unansweredCount: 0,
    });

    const result = await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/quizzes/attempts/${attemptId}/result`)
      .set('Authorization', token)
      .expect(200);
    expect(result.body.data).toMatchObject({ score: 1, correctCount: 1 });

    const masteryList = await request(harness.app.getHttpServer())
      .get('/api/v1/study-coach/mastery')
      .set('Authorization', token)
      .expect(200);
    expect(masteryList.body.data.items).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          conceptId: harness.fixture.conceptId,
          evidenceCount: 1,
          correctEvidence: 1,
        }),
      ]),
    );
    await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/mastery/concepts/${harness.fixture.conceptId}`)
      .set('Authorization', token)
      .expect(200)
      .expect(({ body }) => {
        expect(body.data).toMatchObject({
          conceptId: harness.fixture.conceptId,
          evidenceCount: 1,
          correctEvidence: 1,
        });
      });
  });
});
