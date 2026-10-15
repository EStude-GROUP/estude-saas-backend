import {
  Difficulty,
  LearningEventType,
  Prisma,
  StudyCoachContentStatus,
  StudyCoachProcessingStatus,
} from '@prisma/client';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { PrismaService } from '../../../../database/prisma.service';
import { ConceptMasteryService } from './concept-mastery.service';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

const studentId = '507f1f77bcf86cd799439001';
const otherStudentId = '507f1f77bcf86cd799439002';
const documentId = '507f1f77bcf86cd799439003';
const topicId = '507f1f77bcf86cd799439004';
const mapId = '507f1f77bcf86cd799439005';
const conceptA = '507f1f77bcf86cd799439011';
const conceptB = '507f1f77bcf86cd799439012';
const student: AuthenticatedUser = {
  id: studentId,
  sessionId: 'session',
  accountName: 'student',
  role: UserRole.STUDENT,
  status: UserStatus.ACTIVE,
  permissions: ['study.read', 'study.submit'],
};

function setup() {
  const activeConceptStatus: StudyCoachContentStatus = StudyCoachContentStatus.ACTIVE;
  const concepts = [conceptA, conceptB].map((id, index) => ({
    id,
    topicId,
    documentId,
    name: `Concept ${index + 1}`,
    definition: 'Definition',
    stableKey: `concept-${index + 1}`,
    generationJobId: null,
    importance: 'CORE',
    sourceReferences: [],
    version: 1,
    status: activeConceptStatus,
    createdAt: new Date('2026-01-01'),
    updatedAt: new Date('2026-01-01'),
  }));
  const records = new Map<string, Record<string, unknown>>();
  let sequence = 0;
  const client = {
    learningMaterial: {
      findMany: jest.fn(({ where }: { where: { ownerId: string } }) =>
        Promise.resolve(where.ownerId === studentId ? [{ id: documentId }] : []),
      ),
      findFirst: jest.fn(({ where }: { where: { id: string; ownerId: string } }) =>
        Promise.resolve(where.id === documentId && where.ownerId === studentId ? { id: documentId } : null),
      ),
    },
    knowledgeConcept: {
      findMany: jest.fn(({ where }: { where: { id?: string | { in: string[] }; documentId?: string | { in: string[] }; status?: StudyCoachContentStatus; topicId?: string } }) =>
        Promise.resolve(concepts.filter((concept) => {
          const ids = typeof where.id === 'object' ? where.id.in : where.id ? [where.id] : null;
          const documents = typeof where.documentId === 'object' ? where.documentId.in : where.documentId ? [where.documentId] : null;
          return (!ids || ids.includes(concept.id)) &&
            (!documents || documents.includes(concept.documentId)) &&
            (!where.topicId || where.topicId === concept.topicId) &&
            (!where.status || where.status === concept.status);
        })),
      ),
    },
    knowledgeTopic: {
      findMany: jest.fn().mockResolvedValue([{ id: topicId, documentId, knowledgeMapId: mapId }]),
    },
    knowledgeMap: {
      findMany: jest.fn().mockResolvedValue([
        { id: mapId, documentId, status: StudyCoachProcessingStatus.COMPLETED },
      ]),
    },
    conceptMastery: {
      findUnique: jest.fn(({ where }: { where: { studentId_conceptId: { studentId: string; conceptId: string } } }) =>
        Promise.resolve(records.get(`${where.studentId_conceptId.studentId}:${where.studentId_conceptId.conceptId}`) ?? null),
      ),
      findMany: jest.fn(({ where }: { where: { studentId: string; conceptId: { in: string[] } } }) =>
        Promise.resolve([...records.values()].filter((record) =>
          record.studentId === where.studentId && where.conceptId.in.includes(String(record.conceptId))),
        ),
      ),
      create: jest.fn(({ data }: { data: Record<string, unknown> }) => {
        const key = `${String(data.studentId)}:${String(data.conceptId)}`;
        if (records.has(key)) {
          throw new Prisma.PrismaClientKnownRequestError('duplicate', {
            code: 'P2002',
            clientVersion: 'test',
          });
        }
        const record = {
          id: `mastery-${++sequence}`,
          createdAt: new Date(),
          updatedAt: new Date(),
          ...data,
        };
        records.set(key, record);
        return Promise.resolve(record);
      }),
      update: jest.fn(({ where, data }: { where: { id: string }; data: Record<string, unknown> }) => {
        const entry = [...records.entries()].find(([, record]) => record.id === where.id);
        if (!entry) throw new Error('missing mastery');
        const updated = { ...entry[1], ...data, updatedAt: new Date() };
        records.set(entry[0], updated);
        return Promise.resolve(updated);
      }),
    },
    learningEvent: {
      count: jest.fn().mockResolvedValue(0),
      update: jest.fn(({ where, data }: { where: { id: string }; data: Record<string, unknown> }) => {
        const event = events.find((item) => item.id === where.id);
        if (!event) throw new Error('missing event');
        Object.assign(event, data);
        return Promise.resolve(event);
      }),
    },
  };
  const events: Array<Record<string, unknown>> = [];
  const service = new ConceptMasteryService(
    client as unknown as PrismaService,
    new StudyCoachOwnershipService(),
  );
  const snapshot = (questionId: string, conceptIds: string[]) => [
    { questionId, conceptIds, difficulty: Difficulty.MEDIUM },
  ] as unknown as Prisma.JsonValue;
  const event = (id: string, questionId: string, isCorrect: boolean) => {
    const value = {
      id,
      studentId,
      eventType: LearningEventType.QUESTION_ANSWERED,
      conceptId: conceptA,
      documentId,
      flashcardId: null,
      examId: '507f1f77bcf86cd799439021',
      attemptId: '507f1f77bcf86cd799439022',
      recommendationId: null,
      clientEventId: id,
      metadata: { questionId, isCorrect },
      masteryProcessedAt: null,
      masteryAlgorithmVersion: null,
      masteryPolicyVersion: null,
      createdAt: new Date('2026-09-12T00:00:00.000Z'),
    };
    events.push(value);
    return value;
  };
  return { client, concepts, event, events, records, service, snapshot };
}

describe('ConceptMasteryService evidence processing', () => {
  it('applies correct then incorrect evidence from immutable question snapshots', async () => {
    const state = setup();
    await state.service.applyQuestionAnswered(
      state.client as never,
      state.event('event-1', 'question-1', true),
      state.snapshot('question-1', [conceptA]),
    );
    await state.service.applyQuestionAnswered(
      state.client as never,
      state.event('event-2', 'question-2', false),
      state.snapshot('question-2', [conceptA]),
    );
    expect(state.records.get(`${studentId}:${conceptA}`)).toMatchObject({
      alpha: 2,
      beta: 2,
      masteryScore: 0.5,
      evidenceCount: 2,
      correctCount: 1,
      incorrectCount: 1,
      calculationVersion: 1,
      policyVersion: 1,
    });
  });

  it('splits one question into fractional evidence without multiplying total mass', async () => {
    const state = setup();
    await state.service.applyQuestionAnswered(
      state.client as never,
      state.event('event-multi', 'question-multi', true),
      state.snapshot('question-multi', [conceptA, conceptB]),
    );
    const first = state.records.get(`${studentId}:${conceptA}`)!;
    const second = state.records.get(`${studentId}:${conceptB}`)!;
    expect(first).toMatchObject({ alpha: 1.5, beta: 1, evidenceCount: 0.5 });
    expect(second).toMatchObject({ alpha: 1.5, beta: 1, evidenceCount: 0.5 });
    expect(Number(first.evidenceCount) + Number(second.evidenceCount)).toBe(1);
  });

  it('uses the processed marker to make a duplicate event a no-op', async () => {
    const state = setup();
    const event = state.event('event-replay', 'question-replay', true);
    const first = await state.service.applyQuestionAnswered(
      state.client as never,
      event,
      state.snapshot('question-replay', [conceptA]),
    );
    const replay = await state.service.applyQuestionAnswered(
      state.client as never,
      event,
      state.snapshot('question-replay', [conceptA]),
    );
    expect(first.applied).toBe(true);
    expect(replay.applied).toBe(false);
    expect(state.records.get(`${studentId}:${conceptA}`)).toMatchObject({ evidenceCount: 1 });
  });

  it('applies two valid concurrent signals exactly once under transaction serialization', async () => {
    const state = setup();
    let lock = Promise.resolve();
    const run = (id: string, questionId: string, correct: boolean) => {
      const execution = lock.then(() =>
        state.service.applyQuestionAnswered(
          state.client as never,
          state.event(id, questionId, correct),
          state.snapshot(questionId, [conceptA]),
        ),
      );
      lock = execution.then(() => undefined, () => undefined);
      return execution;
    };
    await Promise.all([
      run('event-concurrent-a', 'question-concurrent-a', true),
      run('event-concurrent-b', 'question-concurrent-b', false),
    ]);
    expect(state.records.get(`${studentId}:${conceptA}`)).toMatchObject({
      alpha: 2,
      beta: 2,
      evidenceCount: 2,
      attemptCount: 2,
    });
  });

  it('skips an inactive canonical concept without failing the learning event', async () => {
    const state = setup();
    Object.assign(state.concepts[0], { status: StudyCoachContentStatus.ARCHIVED });
    const result = await state.service.applyQuestionAnswered(
      state.client as never,
      state.event('event-inactive', 'question-inactive', false),
      state.snapshot('question-inactive', [conceptA]),
    );
    expect(result).toMatchObject({ applied: true, invalidConceptIds: [conceptA], updatedConceptIds: [] });
    expect(state.records.size).toBe(0);
  });
});

describe('ConceptMasteryService read ownership', () => {
  it('serializes weighted evidence and policy-derived state without alpha/beta', async () => {
    const state = setup();
    await state.service.applyQuestionAnswered(
      state.client as never,
      state.event('event-read', 'question-read', true),
      state.snapshot('question-read', [conceptA]),
    );
    const result = await state.service.list(student, {});
    expect(result.items[0]).toMatchObject({
      conceptId: conceptA,
      correctEvidence: 1,
      incorrectEvidence: 0,
      state: 'NEW',
      targetDifficulty: Difficulty.EASY,
      masteryAlgorithmVersion: 'BETA_MASTERY_V1',
    });
    expect(result.items[0]).not.toHaveProperty('alpha');
    expect(result.items[0]).not.toHaveProperty('beta');
  });

  it('returns new concepts and current flashcard and quiz activity before mastery evidence exists', async () => {
    const state = setup();
    const count = state.client.learningEvent.count;
    count
      .mockResolvedValueOnce(4)
      .mockResolvedValueOnce(3)
      .mockResolvedValueOnce(2)
      .mockResolvedValueOnce(1);

    const result = await state.service.list(student, {});

    expect(result.items).toHaveLength(2);
    expect(result.items[0]).toMatchObject({ state: 'NEW', masteryScore: 0.5, evidenceCount: 0 });
    expect(result.activity).toEqual({
      flashcardReviewCount: 4,
      quizAnswerCount: 3,
      flashcardSessionCount: 2,
      quizCompletionCount: 1,
      totalCompletedSessions: 3,
      totalActivityCount: 3,
    });
    expect(result.policy).toEqual({ minimumEvidenceRequired: 3 });
  });

  it('returns 404 for another student instead of disclosing whether mastery exists', async () => {
    const state = setup();
    await expect(
      state.service.getOne({ ...student, id: otherStudentId }, conceptA),
    ).rejects.toMatchObject({ status: 404 });
  });
});

describe('ConceptMasteryService backfill safety', () => {
  it('is read-only by default and reports eligible historical events', async () => {
    const historicalEvent = {
      id: '507f1f77bcf86cd799439031',
      studentId,
      eventType: LearningEventType.QUESTION_ANSWERED,
      conceptId: conceptA,
      documentId,
      flashcardId: null,
      examId: '507f1f77bcf86cd799439032',
      attemptId: '507f1f77bcf86cd799439033',
      recommendationId: null,
      clientEventId: 'historical-answer',
      metadata: { questionId: '507f1f77bcf86cd799439034', isCorrect: true },
      masteryProcessedAt: null,
      masteryAlgorithmVersion: null,
      masteryPolicyVersion: null,
      createdAt: new Date('2026-09-01T00:00:00.000Z'),
    };
    const runTransaction = jest.fn();
    const eventUpdate = jest.fn();
    const prisma = {
      learningEvent: {
        findMany: jest.fn().mockResolvedValue([historicalEvent]),
        update: eventUpdate,
      },
      examAttempt: {
        findFirst: jest.fn().mockResolvedValue({
          questionSnapshot: [{ questionId: historicalEvent.metadata.questionId, conceptIds: [conceptA] }],
        }),
      },
      learningMaterial: { findFirst: jest.fn().mockResolvedValue({ id: documentId }) },
      knowledgeConcept: {
        findMany: jest.fn().mockResolvedValue([{ id: conceptA, topicId, documentId }]),
      },
      knowledgeTopic: {
        findMany: jest.fn().mockResolvedValue([{ id: topicId, documentId, knowledgeMapId: mapId }]),
      },
      knowledgeMap: {
        findMany: jest.fn().mockResolvedValue([{ id: mapId, documentId }]),
      },
      $transaction: runTransaction,
    };
    const service = new ConceptMasteryService(
      prisma as unknown as PrismaService,
      new StudyCoachOwnershipService(),
    );
    await expect(service.backfill(false)).resolves.toEqual({
      mode: 'DRY_RUN',
      eventsScanned: 1,
      eventsApplied: 0,
      eventsSkipped: 0,
      invalidEvents: 0,
      conceptsUpdated: 0,
    });
    expect(runTransaction).not.toHaveBeenCalled();
    expect(eventUpdate).not.toHaveBeenCalled();
  });
});
