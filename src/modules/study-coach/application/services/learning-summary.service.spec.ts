import { PrismaService } from '../../../../database/prisma.service';
import {
  insightConceptId,
  insightDocumentId,
  insightStudent,
  insightTopicId,
} from '../../learning-insight-test.fixture';
import { LearningInsightQueryDto } from '../dto/learning-insight.dto';
import { ConceptMasteryService } from './concept-mastery.service';
import { ContentHashService } from './content-hash.service';
import { correctnessTrend, LearningSummaryService } from './learning-summary.service';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';
import { UserRole } from '../../../../common/enums/user-role.enum';

type Row = Record<string, unknown>;
function setup() {
  const date = new Date('2026-09-12T00:00:00.000Z');
  const docB = '507f1f77bcf86cd799439099';
  const seeds: Record<string, Row[]> = {
    learningMaterial: [insightDocumentId, docB].map((id) => ({
      id,
      ownerId: insightStudent.id,
      ownerRole: 'STUDENT',
      purpose: 'STUDY_COACH',
      processingStatus: 'COMPLETED',
      originalName: id === docB ? 'Other document' : 'Biology',
      deletedAt: null,
    })),
    knowledgeMap: [{ id: 'map', documentId: insightDocumentId, status: 'COMPLETED' }],
    knowledgeTopic: [
      { id: insightTopicId, knowledgeMapId: 'map', documentId: insightDocumentId, name: 'Cells' },
    ],
    knowledgeConcept: [
      {
        id: insightConceptId,
        topicId: insightTopicId,
        documentId: insightDocumentId,
        status: 'ACTIVE',
        name: 'Cell',
        updatedAt: date,
      },
    ],
    conceptMastery: [
      {
        id: 'mastery',
        studentId: insightStudent.id,
        conceptId: insightConceptId,
        masteryScore: 0.4,
        evidenceCount: 3,
        alpha: 2,
        beta: 3,
        calculationVersion: 1,
        policyVersion: 1,
        updatedAt: date,
      },
    ],
    exam: [
      {
        id: 'exam',
        ownerStudentId: insightStudent.id,
        sourceMaterialId: insightDocumentId,
        kind: 'STUDY_COACH',
        deletedAt: null,
      },
      {
        id: 'assigned',
        ownerStudentId: insightStudent.id,
        sourceMaterialId: insightDocumentId,
        kind: 'ASSIGNED_EXAM',
        deletedAt: null,
      },
    ],
    examAttempt: [
      {
        id: 'attempt',
        examId: 'exam',
        studentId: insightStudent.id,
        status: 'SUBMITTED',
        score: 9,
        startedAt: date,
        updatedAt: date,
        questionSnapshot: Array.from({ length: 10 }, (_, i) => ({
          questionId: 'q' + i,
          conceptIds: [insightConceptId],
          correctOptionIndexes: ['SECRET_KEY'],
        })),
        answers: Array.from({ length: 10 }, (_, i) => ({
          questionId: 'q' + i,
          isCorrect: i !== 0,
        })),
      },
    ],
    learningEvent: [
      ...Array.from({ length: 10 }, (_, i) => ({
        id: 'event' + i,
        studentId: insightStudent.id,
        eventType: 'QUESTION_ANSWERED',
        examId: 'exam',
        attemptId: 'attempt',
        documentId: insightDocumentId,
        createdAt: date,
        metadata: {
          questionId: 'q' + i,
          isCorrect: i !== 0,
          responseTimeMs: 1000,
          conceptIds: ['WRONG_LIVE_ID'],
          clientEventId: 'SECRET',
        },
      })),
      ...[1, 2, 3, 4].map((rating) => ({
        id: 'review' + rating,
        studentId: insightStudent.id,
        eventType: 'FLASHCARD_REVIEWED',
        documentId: insightDocumentId,
        conceptId: insightConceptId,
        flashcardId: 'card',
        createdAt: date,
        metadata: { rating },
      })),
      {
        id: 'foreign',
        studentId: 'other-student',
        eventType: 'QUESTION_ANSWERED',
        documentId: insightDocumentId,
        createdAt: date,
      },
      {
        id: 'other-document',
        studentId: insightStudent.id,
        eventType: 'QUESTION_ANSWERED',
        documentId: docB,
        createdAt: date,
      },
      {
        id: 'assigned-event',
        studentId: insightStudent.id,
        eventType: 'QUESTION_ANSWERED',
        documentId: insightDocumentId,
        createdAt: date,
        examId: 'assigned',
        attemptId: 'assigned-attempt',
      },
    ],
    flashcard: [{ id: 'card', documentId: insightDocumentId, conceptId: insightConceptId }],
    knowledgeConceptRelation: [],
  };
  const match = (row: Row, where: Row): boolean =>
    Object.entries(where).every(([key, value]) => {
      if (key === 'OR') return (value as Row[]).some((w) => match(row, w));
      if (value && typeof value === 'object' && !(value instanceof Date)) {
        const filter = value as Row;
        if (Array.isArray(filter.in)) return filter.in.includes(row[key]);
        if ('isSet' in filter) return (row[key] !== undefined) === filter.isSet;
      }
      return row[key] === value;
    });
  const db = Object.fromEntries(
    Object.keys(seeds).map((name) => [
      name,
      {
        findMany: jest.fn(({ where = {}, take }: { where?: Row; take?: number }) =>
          Promise.resolve(seeds[name].filter((r) => match(r, where)).slice(0, take)),
        ),
      },
    ]),
  );
  const prisma = {
    ...db,
    $transaction: jest.fn((callback: (client: typeof db) => Promise<unknown>) => callback(db)),
  };
  const ownership = new StudyCoachOwnershipService();
  const service = new LearningSummaryService(
    prisma as unknown as PrismaService,
    ownership,
    new ConceptMasteryService(prisma as unknown as PrismaService, ownership),
    new ContentHashService(),
  );
  const query = Object.assign(new LearningInsightQueryDto(), {
    scope: 'DOCUMENT',
    documentId: insightDocumentId,
  });
  return { service, seeds, db, query };
}

describe('LearningSummaryService factual aggregation', () => {
  it('computes metrics, uses mastery source and excludes other students, documents and assigned exams', async () => {
    const s = setup();
    const summary = await s.service.build(insightStudent, s.query);
    expect(summary.input.quiz).toMatchObject({
      attemptCount: 1,
      completedAttempts: 1,
      questionCount: 10,
      score: 9,
      answeredCount: 10,
      correctCount: 9,
      incorrectCount: 1,
      accuracy: 0.9,
      meanResponseTimeMs: 1000,
    });
    expect(summary.input.flashcards).toEqual({
      reviewCount: 4,
      againCount: 1,
      hardCount: 1,
      goodCount: 1,
      easyCount: 1,
    });
    expect(summary.input.concepts[0]).toMatchObject({
      masteryScore: 0.4,
      evidenceCount: 3,
      correctEvidence: 1,
      incorrectEvidence: 2,
      state: 'NEEDS_SUPPORT',
      targetDifficulty: 'EASY',
    });
    expect(summary.input.candidates.strengths).toEqual([]);
    expect(summary.input.candidates.weakAreas).toEqual(['c1']);
    expect(summary.evidence.quizEventIds).toHaveLength(10);
    for (const secret of [
      'SECRET_KEY',
      'WRONG_LIVE_ID',
      'other-document',
      'Other document',
      'studentId',
      'clientEventId',
    ]) {
      expect(JSON.stringify(summary.input)).not.toContain(secret);
    }
    expect(s.db.learningEvent.findMany).toHaveBeenCalledWith(
      expect.objectContaining({
        where: {
          studentId: insightStudent.id,
          documentId: { in: [insightDocumentId] },
          eventType: 'QUESTION_ANSWERED',
        },
        take: 100,
      }),
    );
    expect(s.db.exam.findMany).toHaveBeenCalledWith(
      expect.objectContaining({
        where: expect.objectContaining({
          kind: 'STUDY_COACH',
          ownerStudentId: insightStudent.id,
        }) as unknown,
      }),
    );
  });
  it('keeps STUDENT scope exclusively within owned Study Coach documents', async () => {
    const s = setup();
    const result = await s.service.build(insightStudent, new LearningInsightQueryDto());
    expect(result.documentIds).toHaveLength(2);
    expect(result.evidence.quizEventIds).not.toContain('foreign');
    expect(result.evidence.quizEventIds).not.toContain('assigned-event');
  });
  it('returns 404 for document IDOR and rejects non-student roles', async () => {
    const s = setup();
    await expect(
      s.service.build({ ...insightStudent, id: 'other' }, s.query),
    ).rejects.toMatchObject({ status: 404 });
    await expect(
      s.service.build({ ...insightStudent, role: UserRole.TEACHER }, s.query),
    ).rejects.toMatchObject({ status: 403 });
  });
  it('rejects ambiguous scope and excludes inactive concepts or invalid maps', async () => {
    const s = setup();
    await expect(
      s.service.build(insightStudent, { ...s.query, scope: 'STUDENT' }),
    ).rejects.toMatchObject({ status: 400 });
    s.seeds.knowledgeMap[0].status = 'FAILED';
    expect((await s.service.build(insightStudent, s.query)).input.concepts).toEqual([]);
  });
  it('uses NEW prior when no mastery exists without treating flashcard rating as correctness', async () => {
    const s = setup();
    s.seeds.conceptMastery = [];
    s.seeds.learningEvent = s.seeds.learningEvent.filter(
      (e) => e.eventType === 'FLASHCARD_REVIEWED',
    );
    const summary = await s.service.build(insightStudent, s.query);
    expect(summary.input.quiz.accuracy).toBeNull();
    expect(summary.input.concepts[0]).toMatchObject({
      state: 'NEW',
      evidenceCount: 0,
      masteryScore: 0.5,
    });
    expect(summary.input.candidates.weakAreas).toEqual([]);
    expect(summary.input.candidates.nextActions[0].actionType).toBe('LEARN');
  });
  it('produces a stable summary and changes fingerprint for new events with identical timestamps', async () => {
    const s = setup();
    const a = await s.service.build(insightStudent, s.query);
    const b = await s.service.build(insightStudent, s.query);
    expect(a).toEqual(b);
    s.seeds.learningEvent.unshift({ ...s.seeds.learningEvent[0], id: 'new-id' });
    const c = await s.service.build(insightStudent, s.query);
    expect(c.stateFingerprint).not.toBe(a.stateFingerprint);
    expect(c.input.quiz.answeredCount).toBe(10); // duplicate attempt/question is excluded
  });
});

describe('Backend correctness trend', () => {
  it.each([
    [[true], 'INSUFFICIENT_DATA'],
    [[true, true, true, true, true, false, false, false, false, false], 'IMPROVING'],
    [[false, false, false, false, false, true, true, true, true, true], 'DECLINING'],
    [[true, true, true, false, false, true, true, true, false, false], 'STABLE'],
  ])('derives %s as %s', (answers, expected) => {
    expect(correctnessTrend(answers).trend).toBe(expected);
  });
});
