import { LearningEventType } from '@prisma/client';
import request from 'supertest';
import { authorization, createStagingHarness, StagingHarness } from './staging-harness';
import { describeStaging } from './staging-environment';

describeStaging('Study Coach real MongoDB transactions', () => {
  let harness: StagingHarness;

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    await harness?.close();
  });

  it('commits Flashcard LearningEvent and ReviewSchedule atomically through HTTP', async () => {
    const clientEventId = `flash-commit-${Date.now()}`;
    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/flashcards/${harness.fixture.flashcardId}/review`)
      .set('Authorization', authorization.bearer(harness.fixture.studentA))
      .send({ rating: 4, clientEventId })
      .expect(201);

    const [events, schedules] = await Promise.all([
      harness.prisma.learningEvent.count({
        where: { studentId: harness.fixture.studentA.id, clientEventId },
      }),
      harness.prisma.reviewSchedule.count({
        where: {
          studentId: harness.fixture.studentA.id,
          flashcardId: harness.fixture.flashcardId,
        },
      }),
    ]);
    expect({ events, schedules }).toEqual({ events: 1, schedules: 1 });
  });

  it('rolls back both flashcard writes after a controlled in-transaction failure', async () => {
    const clientEventId = `flash-rollback-${Date.now()}`;
    const before = await harness.prisma.reviewSchedule.findUniqueOrThrow({
      where: {
        studentId_flashcardId: {
          studentId: harness.fixture.studentA.id,
          flashcardId: harness.fixture.flashcardId,
        },
      },
    });

    await expect(
      harness.prisma.$transaction(async (transaction) => {
        await transaction.learningEvent.create({
          data: {
            studentId: harness.fixture.studentA.id,
            eventType: LearningEventType.FLASHCARD_REVIEWED,
            documentId: harness.fixture.materialId,
            conceptId: harness.fixture.conceptId,
            flashcardId: harness.fixture.flashcardId,
            clientEventId,
            metadata: { controlledFailure: true },
          },
        });
        await transaction.reviewSchedule.update({
          where: { id: before.id },
          data: { repetitions: 999 },
        });
        throw new Error('STUDY_COACH_E2E_CONTROLLED_ROLLBACK');
      }),
    ).rejects.toThrow('STUDY_COACH_E2E_CONTROLLED_ROLLBACK');

    const [event, schedule] = await Promise.all([
      harness.prisma.learningEvent.findFirst({
        where: { studentId: harness.fixture.studentA.id, clientEventId },
      }),
      harness.prisma.reviewSchedule.findUniqueOrThrow({ where: { id: before.id } }),
    ]);
    expect(event).toBeNull();
    expect(schedule.repetitions).toBe(before.repetitions);
  });

  it('commits quiz answer, LearningEvent, and ConceptMastery through HTTP', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    const start = await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/${harness.fixture.examId}/start`)
      .set('Authorization', token)
      .send({ clientEventId: `quiz-start-${Date.now()}` })
      .expect(201);
    const attemptId = start.body.data.attemptId as string;
    const clientEventId = `quiz-answer-${Date.now()}`;

    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/answers`)
      .set('Authorization', token)
      .send({
        questionId: harness.fixture.questionId,
        selectedOptionIndexes: [0],
        clientEventId,
      })
      .expect(201);

    const [attempt, event, mastery] = await Promise.all([
      harness.prisma.examAttempt.findUniqueOrThrow({ where: { id: attemptId } }),
      harness.prisma.learningEvent.findUnique({
        where: {
          studentId_clientEventId: {
            studentId: harness.fixture.studentA.id,
            clientEventId,
          },
        },
      }),
      harness.prisma.conceptMastery.findUnique({
        where: {
          studentId_conceptId: {
            studentId: harness.fixture.studentA.id,
            conceptId: harness.fixture.conceptId,
          },
        },
      }),
    ]);
    expect(attempt.answers).toHaveLength(1);
    expect(event?.eventType).toBe(LearningEventType.QUESTION_ANSWERED);
    expect(mastery?.attemptCount).toBe(1);

    const submitEventId = `quiz-submit-${Date.now()}`;
    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/submit`)
      .set('Authorization', token)
      .send({ clientEventId: submitEventId })
      .expect(201);
    const submitted = await harness.prisma.examAttempt.findUniqueOrThrow({
      where: { id: attemptId },
    });
    expect(submitted.status).toBe('SUBMITTED');
    expect(
      await harness.prisma.learningEvent.count({
        where: { studentId: harness.fixture.studentA.id, clientEventId: submitEventId },
      }),
    ).toBe(1);
  });

  it('rolls back ExamAttempt, LearningEvent, and ConceptMastery after a controlled failure', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    const start = await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/quizzes/${harness.fixture.examId}/start`)
      .set('Authorization', token)
      .send({ clientEventId: `quiz-rollback-start-${Date.now()}` })
      .expect(201);
    const attemptId = start.body.data.attemptId as string;
    const clientEventId = `quiz-rollback-${Date.now()}`;
    const [attemptBefore, masteryBefore] = await Promise.all([
      harness.prisma.examAttempt.findUniqueOrThrow({ where: { id: attemptId } }),
      harness.prisma.conceptMastery.findUniqueOrThrow({
        where: {
          studentId_conceptId: {
            studentId: harness.fixture.studentA.id,
            conceptId: harness.fixture.conceptId,
          },
        },
      }),
    ]);

    await expect(
      harness.prisma.$transaction(async (transaction) => {
        await transaction.learningEvent.create({
          data: {
            studentId: harness.fixture.studentA.id,
            eventType: LearningEventType.QUESTION_ANSWERED,
            documentId: harness.fixture.materialId,
            conceptId: harness.fixture.conceptId,
            examId: harness.fixture.examId,
            attemptId,
            clientEventId,
            metadata: { controlledFailure: true },
          },
        });
        await transaction.conceptMastery.update({
          where: { id: masteryBefore.id },
          data: { attemptCount: { increment: 100 } },
        });
        await transaction.examAttempt.update({
          where: { id: attemptId },
          data: { score: 999 },
        });
        throw new Error('STUDY_COACH_E2E_CONTROLLED_QUIZ_ROLLBACK');
      }),
    ).rejects.toThrow('STUDY_COACH_E2E_CONTROLLED_QUIZ_ROLLBACK');

    const [eventAfter, attemptAfter, masteryAfter] = await Promise.all([
      harness.prisma.learningEvent.findFirst({
        where: { studentId: harness.fixture.studentA.id, clientEventId },
      }),
      harness.prisma.examAttempt.findUniqueOrThrow({ where: { id: attemptId } }),
      harness.prisma.conceptMastery.findUniqueOrThrow({ where: { id: masteryBefore.id } }),
    ]);
    expect(eventAfter).toBeNull();
    expect(attemptAfter.score).toBe(attemptBefore.score);
    expect(masteryAfter.attemptCount).toBe(masteryBefore.attemptCount);
  });

  it('follows the disabled insight generation contract without an AI call', async () => {
    if (process.env.STUDY_COACH_INSIGHTS_ENABLED === 'true') return;
    await request(harness.app.getHttpServer())
      .post('/api/v1/study-coach/insights/generate')
      .set('Authorization', authorization.bearer(harness.fixture.studentA))
      .send({ scope: 'STUDENT', language: 'vi' })
      .expect(503);
  });
});
