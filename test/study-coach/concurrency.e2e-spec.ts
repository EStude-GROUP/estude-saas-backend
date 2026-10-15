import request from 'supertest';
import { authorization, createStagingHarness, StagingHarness } from './staging-harness';
import { describeStaging } from './staging-environment';

describeStaging('Study Coach idempotency and concurrency E2E', () => {
  let harness: StagingHarness;

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    await harness?.close();
  });

  it('deduplicates 10 and 20 concurrent flashcard reviews', async () => {
    for (const [iteration, requestCount] of [10, 20].entries()) {
      const clientEventId = `flash-concurrent-${requestCount}-${Date.now()}`;
      const responses = await Promise.all(
        Array.from({ length: requestCount }, () =>
          request(harness.app.getHttpServer())
            .post(`/api/v1/study-coach/flashcards/${harness.fixture.flashcardId}/review`)
            .set('Authorization', authorization.bearer(harness.fixture.studentA))
            .send({ rating: 3, clientEventId }),
        ),
      );
      expect(responses.every(({ status }) => status === 201)).toBe(true);

      const [eventCount, schedule] = await Promise.all([
        harness.prisma.learningEvent.count({
          where: { studentId: harness.fixture.studentA.id, clientEventId },
        }),
        harness.prisma.reviewSchedule.findUniqueOrThrow({
          where: {
            studentId_flashcardId: {
              studentId: harness.fixture.studentA.id,
              flashcardId: harness.fixture.flashcardId,
            },
          },
        }),
      ]);
      expect(eventCount).toBe(1);
      expect(schedule.repetitions).toBe(iteration + 1);
    }
  });

  it('deduplicates 10 and 20 concurrent quiz answers and submissions', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    for (const [iteration, requestCount] of [10, 20].entries()) {
      const start = await request(harness.app.getHttpServer())
        .post(`/api/v1/study-coach/quizzes/${harness.fixture.examId}/start`)
        .set('Authorization', token)
        .send({ clientEventId: `start-${requestCount}-${Date.now()}` })
        .expect(201);
      const attemptId = start.body.data.attemptId as string;
      const answerEventId = `answer-concurrent-${requestCount}-${Date.now()}`;
      const answers = await Promise.all(
        Array.from({ length: requestCount }, () =>
          request(harness.app.getHttpServer())
            .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/answers`)
            .set('Authorization', token)
            .send({
              questionId: harness.fixture.questionId,
              selectedOptionIndexes: [0],
              clientEventId: answerEventId,
            }),
        ),
      );
      expect(answers.every(({ status }) => status === 201)).toBe(true);

      const mastery = await harness.prisma.conceptMastery.findUniqueOrThrow({
        where: {
          studentId_conceptId: {
            studentId: harness.fixture.studentA.id,
            conceptId: harness.fixture.conceptId,
          },
        },
      });
      expect(mastery.attemptCount).toBe(iteration + 1);
      expect(
        await harness.prisma.learningEvent.count({
          where: { studentId: harness.fixture.studentA.id, clientEventId: answerEventId },
        }),
      ).toBe(1);

      const submitEventId = `submit-concurrent-${requestCount}-${Date.now()}`;
      const submissions = await Promise.all(
        Array.from({ length: requestCount }, () =>
          request(harness.app.getHttpServer())
            .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/submit`)
            .set('Authorization', token)
            .send({ clientEventId: submitEventId }),
        ),
      );
      expect(submissions.every(({ status }) => status === 201)).toBe(true);
      expect(
        await harness.prisma.learningEvent.count({
          where: { studentId: harness.fixture.studentA.id, clientEventId: submitEventId },
        }),
      ).toBe(1);
    }
  });
});
