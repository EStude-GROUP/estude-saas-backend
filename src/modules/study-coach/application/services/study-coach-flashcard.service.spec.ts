import { LearningEventType, Prisma, StudyCoachContentStatus } from '@prisma/client';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { PrismaService } from '../../../../database/prisma.service';
import { StudyCoachFlashcardService } from './study-coach-flashcard.service';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

const student = {
  id: '507f1f77bcf86cd799439011',
  sessionId: 'session',
  accountName: 'student',
  role: UserRole.STUDENT,
  status: UserStatus.ACTIVE,
};
const otherStudent = '507f1f77bcf86cd799439099';
const documentId = '507f1f77bcf86cd799439012';
const conceptId = '507f1f77bcf86cd799439013';
const now = new Date('2026-09-12T12:00:00.000Z');

function card(id: string, createdAt: Date = now) {
  return {
    id,
    documentId,
    conceptId,
    front: `Front ${id}`,
    back: `Back ${id}`,
    difficulty: 'MEDIUM',
    sourceReferences: [
      { documentId, pageNumber: 2, section: 'Section', sourceText: 'Grounded excerpt' },
    ],
    generationVersion: 1,
    status: StudyCoachContentStatus.ACTIVE,
    createdAt,
    updatedAt: createdAt,
    generationJobId: null,
  };
}

function schedule(flashcardId: string, nextReviewAt = new Date('2026-09-13T12:00:00.000Z')) {
  return {
    id: `schedule-${flashcardId}`,
    studentId: student.id,
    flashcardId,
    intervalDays: 1,
    easeFactor: 2.5,
    repetitions: 1,
    lapses: 0,
    lastRating: 3,
    lastReviewedAt: now,
    nextReviewAt,
    createdAt: now,
    updatedAt: now,
  };
}

function setup() {
  const learningMaterialFindMany = jest
    .fn()
    .mockResolvedValue([{ id: documentId, originalName: 'lesson.pdf' }]);
  const flashcardFindMany = jest.fn().mockResolvedValue([]);
  const flashcardFindFirst = jest.fn().mockResolvedValue(card('card-a'));
  const scheduleFindMany = jest.fn().mockResolvedValue([]);
  const conceptFindMany = jest
    .fn()
    .mockResolvedValue([{ id: conceptId, name: 'Định luật Newton' }]);
  const eventFindUnique = jest.fn().mockResolvedValue(null);
  const eventCreate = jest.fn().mockResolvedValue({ id: 'event-1' });
  const eventFindUniqueOrThrow = jest.fn();
  const scheduleFindUnique = jest.fn().mockResolvedValue(null);
  const scheduleFindUniqueOrThrow = jest.fn().mockResolvedValue(schedule('card-a'));
  const scheduleUpsert = jest.fn().mockResolvedValue(schedule('card-a'));
  const transaction = {
    learningEvent: { findUnique: eventFindUnique, create: eventCreate },
    reviewSchedule: {
      findUnique: scheduleFindUnique,
      findUniqueOrThrow: scheduleFindUniqueOrThrow,
      upsert: scheduleUpsert,
    },
  };
  const runTransaction = jest
    .fn()
    .mockImplementation((callback: (tx: typeof transaction) => unknown) =>
      Promise.resolve(callback(transaction)),
    );
  const prisma = {
    learningMaterial: { findMany: learningMaterialFindMany },
    flashcard: { findMany: flashcardFindMany, findFirst: flashcardFindFirst },
    reviewSchedule: {
      findMany: scheduleFindMany,
      findUniqueOrThrow: scheduleFindUniqueOrThrow,
    },
    knowledgeConcept: { findMany: conceptFindMany },
    learningEvent: {
      findUnique: eventFindUnique,
      findUniqueOrThrow: eventFindUniqueOrThrow,
      create: eventCreate,
    },
    $transaction: runTransaction,
  } as unknown as PrismaService;
  return {
    service: new StudyCoachFlashcardService(prisma, new StudyCoachOwnershipService()),
    learningMaterialFindMany,
    flashcardFindMany,
    flashcardFindFirst,
    scheduleFindMany,
    conceptFindMany,
    eventFindUnique,
    eventFindUniqueOrThrow,
    eventCreate,
    scheduleFindUnique,
    scheduleFindUniqueOrThrow,
    scheduleUpsert,
    runTransaction,
    transaction,
  };
}

describe('StudyCoachFlashcardService completed sessions', () => {
  it('records one document-scoped completion and replays the same client event safely', async () => {
    const state = setup();
    const completedAt = new Date('2026-09-12T12:30:00.000Z');
    state.eventCreate.mockResolvedValue({
      id: 'session-event',
      eventType: LearningEventType.FLASHCARD_SESSION_COMPLETED,
      documentId,
      createdAt: completedAt,
    });

    const first = await state.service.completeSession(
      student,
      { documentId, reviewedCardCount: 12, mode: 'DUE', clientEventId: 'session-1' },
      completedAt,
    );

    expect(first).toEqual({
      eventId: 'session-event',
      completedAt,
      idempotentReplay: false,
    });
    expect(state.eventCreate).toHaveBeenCalledWith({
      data: {
        studentId: student.id,
        eventType: LearningEventType.FLASHCARD_SESSION_COMPLETED,
        documentId,
        clientEventId: 'session-1',
        metadata: { reviewedCardCount: 12, mode: 'DUE' },
        createdAt: completedAt,
      },
    });

    state.eventFindUnique.mockResolvedValue({
      id: 'session-event',
      eventType: LearningEventType.FLASHCARD_SESSION_COMPLETED,
      documentId,
      createdAt: completedAt,
    });
    const replay = await state.service.completeSession(
      student,
      { documentId, reviewedCardCount: 12, mode: 'DUE', clientEventId: 'session-1' },
      completedAt,
    );
    expect(replay.idempotentReplay).toBe(true);
    expect(state.eventCreate).toHaveBeenCalledTimes(1);
  });
});

describe('StudyCoachFlashcardService queue and ownership', () => {
  it('selects past and exactly-now due cards before new cards, excluding future cards', async () => {
    const { service, flashcardFindMany, scheduleFindMany } = setup();
    const cards = [
      card('past', new Date('2026-09-01T00:00:00.000Z')),
      card('now', new Date('2026-09-02T00:00:00.000Z')),
      card('future', new Date('2026-09-03T00:00:00.000Z')),
      card('new', new Date('2026-09-04T00:00:00.000Z')),
    ];
    flashcardFindMany.mockResolvedValue(cards);
    scheduleFindMany.mockResolvedValue([
      schedule('past', new Date('2026-09-10T00:00:00.000Z')),
      schedule('now', now),
      schedule('future', new Date('2026-09-13T00:00:00.000Z')),
    ]);

    const result = await service.dueQueue(student, {}, now);

    expect(result.cards.map((item) => [item.id, item.queueKind])).toEqual([
      ['past', 'DUE'],
      ['now', 'DUE'],
      ['new', 'NEW'],
    ]);
    expect(result).toMatchObject({ actualSize: 3, dueCount: 2, newCount: 1 });
  });

  it('caps an automatically sized review queue at 30 cards', async () => {
    const { service, flashcardFindMany, scheduleFindMany } = setup();
    flashcardFindMany.mockResolvedValue(
      Array.from({ length: 35 }, (_, index) => card(`card-${index + 1}`)),
    );
    scheduleFindMany.mockResolvedValue([]);

    const result = await service.dueQueue(student, {}, now);

    expect(result.cards).toHaveLength(30);
    expect(result).toMatchObject({ actualSize: 30, totalAvailable: 35 });
  });

  it('allows an explicit practice session after all cards have future schedules', async () => {
    const { service, flashcardFindMany, scheduleFindMany } = setup();
    flashcardFindMany.mockResolvedValue([card('scheduled-a'), card('scheduled-b')]);
    scheduleFindMany.mockResolvedValue([
      schedule('scheduled-a', new Date('2026-09-13T00:00:00.000Z')),
      schedule('scheduled-b', new Date('2026-09-14T00:00:00.000Z')),
    ]);

    const due = await service.dueQueue(student, {}, now);
    const practice = await service.dueQueue(student, { mode: 'ALL' }, now);

    expect(due).toMatchObject({ actualSize: 0, totalCards: 2, scheduledCount: 2, mode: 'DUE' });
    expect(practice.cards.map((item) => [item.id, item.queueKind])).toEqual([
      ['scheduled-a', 'PRACTICE'],
      ['scheduled-b', 'PRACTICE'],
    ]);
    expect(practice).toMatchObject({ actualSize: 2, totalCards: 2, mode: 'ALL' });
  });

  it('uses owned completed document IDs and batch-loads concepts and schedules', async () => {
    const {
      service,
      learningMaterialFindMany,
      flashcardFindMany,
      scheduleFindMany,
      conceptFindMany,
    } = setup();
    flashcardFindMany.mockResolvedValue([card('card-a'), card('card-b')]);

    const result = await service.list(student, {
      limit: 20,
      status: StudyCoachContentStatus.ACTIVE,
    });

    expect(result.items).toHaveLength(2);
    expect(result.items[0]).toMatchObject({
      concept: { id: conceptId, title: 'Định luật Newton' },
      document: { id: documentId, name: 'lesson.pdf' },
      sourceReferences: [{ pageNumber: 2, section: 'Section', excerpt: 'Grounded excerpt' }],
    });
    const materialCalls = learningMaterialFindMany.mock.calls as unknown as Array<
      [{ where: Record<string, unknown> }]
    >;
    expect(materialCalls[0][0].where).toMatchObject({
      ownerId: student.id,
      processingStatus: 'COMPLETED',
    });
    expect(scheduleFindMany).toHaveBeenCalledTimes(1);
    expect(conceptFindMany).toHaveBeenCalledTimes(1);
  });

  it('returns no other-student cards through a due query', async () => {
    const { service, learningMaterialFindMany, flashcardFindMany } = setup();
    learningMaterialFindMany.mockResolvedValue([]);
    const result = await service.dueQueue(student, {}, now);
    expect(result.cards).toEqual([]);
    expect(flashcardFindMany).not.toHaveBeenCalled();
    const materialCalls = learningMaterialFindMany.mock.calls as unknown as Array<
      [{ where: Record<string, unknown> }]
    >;
    const where = materialCalls[0][0].where;
    expect(where.ownerId).toBe(student.id);
    expect(where.ownerId).not.toBe(otherStudent);
  });

  it('rejects GET and review IDOR with the same not-found response', async () => {
    const first = setup();
    first.learningMaterialFindMany.mockResolvedValue([]);
    await expect(first.service.getOne(student, 'card-a')).rejects.toMatchObject({ status: 404 });

    const second = setup();
    second.learningMaterialFindMany.mockResolvedValue([]);
    await expect(
      second.service.review(student, 'card-a', { rating: 3, clientEventId: 'review-a' }, now),
    ).rejects.toMatchObject({ status: 404 });
    expect(second.runTransaction).not.toHaveBeenCalled();
  });
});

describe('StudyCoachFlashcardService reviews', () => {
  it('atomically creates the first schedule and append-only learning event', async () => {
    const { service, eventCreate, scheduleUpsert, runTransaction, flashcardFindMany } = setup();
    flashcardFindMany.mockResolvedValue([]);
    const result = await service.review(
      student,
      'card-a',
      { rating: 4, clientEventId: 'review-first' },
      now,
    );

    expect(runTransaction).toHaveBeenCalledTimes(1);
    const eventCalls = eventCreate.mock.calls as unknown as Array<
      [{ data: Record<string, unknown> }]
    >;
    expect(eventCalls[0][0].data).toMatchObject({
      studentId: student.id,
      flashcardId: 'card-a',
      conceptId,
      eventType: LearningEventType.FLASHCARD_REVIEWED,
      clientEventId: 'review-first',
      createdAt: now,
    });
    const scheduleCalls = scheduleUpsert.mock.calls as unknown as Array<
      [{ create: Record<string, unknown>; update: Record<string, unknown> }]
    >;
    expect(scheduleCalls[0][0].create).toMatchObject({
      intervalDays: 1,
      repetitions: 1,
      lastRating: 4,
    });
    expect(result).toMatchObject({
      eventId: 'event-1',
      idempotentReplay: false,
      remaining: { total: 0 },
    });
  });

  it('updates an existing schedule with the established deterministic algorithm', async () => {
    const { service, scheduleFindUnique, scheduleUpsert, flashcardFindMany } = setup();
    scheduleFindUnique.mockResolvedValue({
      ...schedule('card-a'),
      intervalDays: 6,
      repetitions: 2,
      easeFactor: 2.5,
    });
    scheduleUpsert.mockResolvedValue({
      ...schedule('card-a', new Date('2026-09-28T12:00:00.000Z')),
      intervalDays: 16,
      repetitions: 3,
      easeFactor: 2.6,
      lastRating: 4,
    });
    flashcardFindMany.mockResolvedValue([]);

    await service.review(student, 'card-a', { rating: 4, clientEventId: 'review-next' }, now);
    const scheduleCalls = scheduleUpsert.mock.calls as unknown as Array<
      [{ update: Record<string, unknown> }]
    >;
    expect(scheduleCalls[0][0].update).toMatchObject({
      intervalDays: 16,
      repetitions: 3,
      easeFactor: 2.6,
    });
  });

  it('replays the same clientEventId without a second event or schedule transition', async () => {
    const { service, eventFindUnique, eventCreate, scheduleUpsert, flashcardFindMany } = setup();
    eventFindUnique.mockResolvedValue({
      id: 'event-existing',
      eventType: LearningEventType.FLASHCARD_REVIEWED,
      flashcardId: 'card-a',
    });
    flashcardFindMany.mockResolvedValue([]);

    const result = await service.review(
      student,
      'card-a',
      { rating: 3, clientEventId: 'same-event' },
      now,
    );
    expect(result.idempotentReplay).toBe(true);
    expect(result.eventId).toBe('event-existing');
    expect(eventCreate).not.toHaveBeenCalled();
    expect(scheduleUpsert).not.toHaveBeenCalled();
  });

  it('does not commit a learning event when the schedule transition fails', async () => {
    const { service, runTransaction, transaction, scheduleUpsert, flashcardFindMany } = setup();
    let transactionCommitted = false;
    scheduleUpsert.mockRejectedValue(new Error('schedule write failed'));
    runTransaction.mockImplementation(async (callback: (tx: typeof transaction) => Promise<unknown>) => {
      const result = await callback(transaction);
      transactionCommitted = true;
      return result;
    });
    flashcardFindMany.mockResolvedValue([]);

    await expect(
      service.review(student, 'card-a', { rating: 3, clientEventId: 'atomic-review' }, now),
    ).rejects.toThrow('schedule write failed');
    expect(transactionCommitted).toBe(false);
  });

  it('handles concurrent identical requests with one schedule transition', async () => {
    const setupResult = setup();
    const {
      service,
      runTransaction,
      transaction,
      eventFindUnique,
      eventCreate,
      scheduleFindUniqueOrThrow,
      scheduleUpsert,
      flashcardFindMany,
    } = setupResult;
    let storedEvent: { id: string; eventType: LearningEventType; flashcardId: string } | null =
      null;
    let storedSchedule = schedule('card-a');
    let lock = Promise.resolve();
    runTransaction.mockImplementation((callback: (tx: typeof transaction) => Promise<unknown>) => {
      const execution = lock.then(() => callback(transaction));
      lock = execution.then(
        () => undefined,
        () => undefined,
      );
      return execution;
    });
    eventFindUnique.mockImplementation(() => Promise.resolve(storedEvent));
    eventCreate.mockImplementation(() => {
      storedEvent = {
        id: 'event-concurrent',
        eventType: LearningEventType.FLASHCARD_REVIEWED,
        flashcardId: 'card-a',
      };
      return Promise.resolve(storedEvent);
    });
    scheduleUpsert.mockImplementation(() => {
      storedSchedule = { ...storedSchedule, repetitions: storedSchedule.repetitions + 1 };
      return Promise.resolve(storedSchedule);
    });
    scheduleFindUniqueOrThrow.mockImplementation(() => Promise.resolve(storedSchedule));
    flashcardFindMany.mockResolvedValue([]);

    const [left, right] = await Promise.all([
      service.review(student, 'card-a', { rating: 3, clientEventId: 'concurrent' }, now),
      service.review(student, 'card-a', { rating: 3, clientEventId: 'concurrent' }, now),
    ]);
    expect([left.idempotentReplay, right.idempotentReplay].sort()).toEqual([false, true]);
    expect(eventCreate).toHaveBeenCalledTimes(1);
    expect(scheduleUpsert).toHaveBeenCalledTimes(1);
  });

  it('recovers a unique-key race as an idempotent replay', async () => {
    const {
      service,
      runTransaction,
      eventFindUnique,
      scheduleFindUniqueOrThrow,
      flashcardFindMany,
    } = setup();
    runTransaction.mockRejectedValue(
      new Prisma.PrismaClientKnownRequestError('duplicate event', {
        code: 'P2002',
        clientVersion: 'test',
      }),
    );
    eventFindUnique.mockResolvedValue({
      id: 'event-race',
      eventType: LearningEventType.FLASHCARD_REVIEWED,
      flashcardId: 'card-a',
    });
    scheduleFindUniqueOrThrow.mockResolvedValue(schedule('card-a'));
    flashcardFindMany.mockResolvedValue([]);

    const result = await service.review(
      student,
      'card-a',
      { rating: 3, clientEventId: 'race' },
      now,
    );
    expect(result).toMatchObject({ eventId: 'event-race', idempotentReplay: true });
  });

});
