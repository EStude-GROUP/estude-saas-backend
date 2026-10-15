import request from 'supertest';
import {
  authorization,
  createStagingHarness,
  expiredAccessToken,
  StagingHarness,
} from './staging-harness';
import { describeStaging } from './staging-environment';

describeStaging('Study Coach authentication, authorization, and IDOR E2E', () => {
  let harness: StagingHarness;

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    await harness?.close();
  });

  it('rejects missing, malformed, and expired JWTs', async () => {
    const path = '/api/v1/study-coach/capabilities';
    await request(harness.app.getHttpServer()).get(path).expect(401);
    await request(harness.app.getHttpServer())
      .get(path)
      .set('Authorization', 'Bearer invalid.jwt.value')
      .expect(401);
    await request(harness.app.getHttpServer())
      .get(path)
      .set('Authorization', `Bearer ${await expiredAccessToken(harness, harness.fixture.studentA)}`)
      .expect(401);
  });

  it('accepts a Student and applies current RBAC to Teacher and Admin', async () => {
    const path = '/api/v1/study-coach/capabilities';
    await request(harness.app.getHttpServer())
      .get(path)
      .set('Authorization', authorization.bearer(harness.fixture.studentA))
      .expect(200);
    await request(harness.app.getHttpServer())
      .get(path)
      .set('Authorization', authorization.bearer(harness.fixture.teacher))
      .expect(403);
    await request(harness.app.getHttpServer())
      .get(path)
      .set('Authorization', authorization.bearer(harness.fixture.admin))
      .expect(403);
  });

  it('hides Student A resources from Student B for GET and POST', async () => {
    const token = authorization.bearer(harness.fixture.studentB);
    await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/materials/${harness.fixture.materialId}`)
      .set('Authorization', token)
      .expect(404);
    await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/materials/${harness.fixture.materialId}/knowledge-map`)
      .set('Authorization', token)
      .expect(404);
    await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/flashcards/${harness.fixture.flashcardId}`)
      .set('Authorization', token)
      .expect(404);
    const response = await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/flashcards/${harness.fixture.flashcardId}/review`)
      .set('Authorization', token)
      .send({ rating: 4, clientEventId: `idor-${Date.now()}` })
      .expect(404);
    expect(JSON.stringify(response.body)).not.toContain(harness.fixture.studentA.id);
  });

  it('hides Student A quiz attempts and mastery from Student B', async () => {
    const studentAToken = authorization.bearer(harness.fixture.studentA);
    const studentBToken = authorization.bearer(harness.fixture.studentB);
    const start = await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/${harness.fixture.examId}/start`)
      .set('Authorization', studentAToken)
      .send({ clientEventId: `idor-start-${Date.now()}` })
      .expect(201);
    const attemptId = start.body.data.attemptId as string;
    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/answers`)
      .set('Authorization', studentAToken)
      .send({
        questionId: harness.fixture.questionId,
        selectedOptionIndexes: [0],
        clientEventId: `idor-answer-${Date.now()}`,
      })
      .expect(201);

    const responses = await Promise.all([
      request(harness.app.getHttpServer())
        .post(`/api/v1/study-coach/quizzes/${harness.fixture.examId}/start`)
        .set('Authorization', studentBToken)
        .send({ clientEventId: `idor-b-start-${Date.now()}` }),
      request(harness.app.getHttpServer())
        .get(`/api/v1/study-coach/quizzes/attempts/${attemptId}`)
        .set('Authorization', studentBToken),
      request(harness.app.getHttpServer())
        .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/answers`)
        .set('Authorization', studentBToken)
        .send({
          questionId: harness.fixture.questionId,
          selectedOptionIndexes: [0],
          clientEventId: `idor-b-answer-${Date.now()}`,
        }),
      request(harness.app.getHttpServer())
        .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/submit`)
        .set('Authorization', studentBToken)
        .send({ clientEventId: `idor-b-submit-${Date.now()}` }),
      request(harness.app.getHttpServer())
        .get(`/api/v1/study-coach/quizzes/attempts/${attemptId}/result`)
        .set('Authorization', studentBToken),
      request(harness.app.getHttpServer())
        .get(`/api/v1/study-coach/mastery/concepts/${harness.fixture.conceptId}`)
        .set('Authorization', studentBToken),
    ]);
    expect(responses.map(({ status }) => status)).toEqual([404, 404, 404, 404, 404, 404]);
    const serialized = responses.map((response) => JSON.stringify(response.body)).join('');
    expect(serialized).not.toContain(harness.fixture.studentA.id);
    expect(serialized).not.toContain('correctOptionIndexes');
    expect(serialized).not.toContain('alpha');
    expect(serialized).not.toContain('beta');
  });
});
