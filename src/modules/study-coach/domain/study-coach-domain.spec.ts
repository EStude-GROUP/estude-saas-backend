import { BadRequestException, ForbiddenException } from '@nestjs/common';
import { ExamKind } from '@prisma/client';
import { UserRole } from '../../../common/enums/user-role.enum';
import { UserStatus } from '../../../common/enums/user-status.enum';
import {
  applyMasteryEvidence,
  assertFlashcardContext,
  assertKnowledgeHierarchy,
  assertResourceOwner,
  assertValidExamContext,
  calculateNextReview,
} from './study-coach-domain';

const student = {
  id: '507f1f77bcf86cd799439011',
  sessionId: 'session',
  accountName: 'student',
  role: UserRole.STUDENT,
  status: UserStatus.ACTIVE,
};

describe('Study Coach domain invariants', () => {
  it('preserves the legacy default as ASSIGNED_EXAM and requires its context', () => {
    expect(() =>
      assertValidExamContext({
        teacherId: 'teacher',
        classId: 'class',
        subjectId: 'subject',
      }),
    ).not.toThrow();
    expect(() => assertValidExamContext({ kind: ExamKind.ASSIGNED_EXAM })).toThrow(
      BadRequestException,
    );
  });

  it('requires owner and source material only for a Study Coach exam', () => {
    expect(() =>
      assertValidExamContext({
        kind: ExamKind.STUDY_COACH,
        ownerStudentId: student.id,
        sourceMaterialId: '507f1f77bcf86cd799439012',
      }),
    ).not.toThrow();
    expect(() =>
      assertValidExamContext({ kind: ExamKind.STUDY_COACH, ownerStudentId: student.id }),
    ).toThrow(BadRequestException);
  });

  it('rejects cross-document knowledge hierarchy references', () => {
    expect(() =>
      assertKnowledgeHierarchy({
        mapDocumentId: 'document-a',
        topicDocumentId: 'document-b',
        topicKnowledgeMapId: 'map-a',
        knowledgeMapId: 'map-a',
      }),
    ).toThrow(BadRequestException);

    expect(() =>
      assertFlashcardContext({
        flashcardDocumentId: 'document-a',
        conceptDocumentId: 'document-b',
      }),
    ).toThrow(BadRequestException);
  });

  it('enforces authenticated student ownership and prevents IDOR', () => {
    expect(() => assertResourceOwner(student, student.id)).not.toThrow();
    expect(() => assertResourceOwner(student, '507f1f77bcf86cd799439099')).toThrow(
      ForbiddenException,
    );
    expect(() => assertResourceOwner({ ...student, role: UserRole.TEACHER }, student.id)).toThrow(
      ForbiddenException,
    );
  });
});

describe('Concept mastery foundation', () => {
  const initial = {
    alpha: 1,
    beta: 1,
    attemptCount: 0,
    correctCount: 0,
    incorrectCount: 0,
  };

  it('starts from a neutral prior and applies correct evidence', () => {
    const result = applyMasteryEvidence(initial, { outcome: 1, weight: 1 });
    expect(result).toMatchObject({
      alpha: 2,
      beta: 1,
      masteryScore: 2 / 3,
      evidenceCount: 1,
      attemptCount: 1,
      correctCount: 1,
      incorrectCount: 0,
      calculationVersion: 1,
    });
  });

  it('supports lower-confidence fractional evidence without counting it as quiz correctness', () => {
    const result = applyMasteryEvidence(initial, { outcome: 0.5, weight: 0.4 });
    expect(result.masteryScore).toBeCloseTo(0.5);
    expect(result.evidenceCount).toBeCloseTo(0.4);
    expect(result.correctCount).toBe(0);
    expect(result.incorrectCount).toBe(0);
  });

  it('applies incorrect and repeated evidence deterministically', () => {
    const incorrect = applyMasteryEvidence(initial, { outcome: 0, weight: 1 });
    expect(incorrect).toMatchObject({
      alpha: 1,
      beta: 2,
      masteryScore: 1 / 3,
      attemptCount: 1,
      correctCount: 0,
      incorrectCount: 1,
      calculationVersion: 1,
    });

    const repeated = applyMasteryEvidence(incorrect, { outcome: 1, weight: 1 });
    expect(repeated).toMatchObject({
      alpha: 2,
      beta: 2,
      masteryScore: 0.5,
      attemptCount: 2,
      correctCount: 1,
      incorrectCount: 1,
      calculationVersion: 1,
    });
  });

  it('rejects invalid probability and weight boundaries', () => {
    expect(() => applyMasteryEvidence(initial, { outcome: 1.1, weight: 1 })).toThrow(
      BadRequestException,
    );
    expect(() => applyMasteryEvidence(initial, { outcome: 1, weight: 0 })).toThrow(
      BadRequestException,
    );
  });
});

describe('Review schedule foundation', () => {
  const initial = { intervalDays: 0, easeFactor: 2.5, repetitions: 0, lapses: 0 };
  const reviewedAt = new Date('2026-09-10T00:00:00.000Z');

  it('schedules a successful first review deterministically', () => {
    expect(calculateNextReview(initial, 3, reviewedAt)).toMatchObject({
      intervalDays: 1,
      repetitions: 1,
      lapses: 0,
      nextReviewAt: new Date('2026-09-11T00:00:00.000Z'),
    });
  });

  it.each([
    [1, { intervalDays: 1, repetitions: 0, lapses: 1, easeFactor: 2.3 }],
    [2, { intervalDays: 1, repetitions: 0, lapses: 1, easeFactor: 2.35 }],
    [3, { intervalDays: 1, repetitions: 1, lapses: 0, easeFactor: 2.5 }],
    [4, { intervalDays: 1, repetitions: 1, lapses: 0, easeFactor: 2.6 }],
  ])('handles first review rating %s', (rating, expected) => {
    expect(calculateNextReview(initial, rating, reviewedAt)).toMatchObject(expected);
  });

  it('resets repetitions and records a lapse for a failed review', () => {
    expect(
      calculateNextReview(
        { intervalDays: 12, easeFactor: 2.5, repetitions: 4, lapses: 1 },
        1,
        reviewedAt,
      ),
    ).toMatchObject({ intervalDays: 1, repetitions: 0, lapses: 2, easeFactor: 2.3 });
  });

  it('handles repeated Again, Good, and Easy reviews deterministically', () => {
    expect(
      calculateNextReview(
        { intervalDays: 1, easeFactor: 1.3, repetitions: 0, lapses: 2 },
        1,
        reviewedAt,
      ),
    ).toMatchObject({ intervalDays: 1, repetitions: 0, lapses: 3, easeFactor: 1.3 });
    expect(
      calculateNextReview(
        { intervalDays: 1, easeFactor: 2.5, repetitions: 1, lapses: 0 },
        3,
        reviewedAt,
      ),
    ).toMatchObject({ intervalDays: 6, repetitions: 2, easeFactor: 2.5 });
    expect(
      calculateNextReview(
        { intervalDays: 6, easeFactor: 2.5, repetitions: 2, lapses: 0 },
        4,
        reviewedAt,
      ),
    ).toMatchObject({ intervalDays: 16, repetitions: 3, easeFactor: 2.6 });
  });

  it('keeps minimum boundaries and calculates UTC date rollover', () => {
    const result = calculateNextReview(
      { intervalDays: 0, easeFactor: 1.3, repetitions: 0, lapses: 0 },
      1,
      new Date('2026-12-31T23:30:00-05:00'),
    );
    expect(result.intervalDays).toBe(1);
    expect(result.easeFactor).toBe(1.3);
    expect(result.nextReviewAt.toISOString()).toBe('2027-01-02T04:30:00.000Z');
  });

  it('rejects ratings outside 1 through 4', () => {
    expect(() => calculateNextReview(initial, 0, reviewedAt)).toThrow(BadRequestException);
    expect(() => calculateNextReview(initial, 5, reviewedAt)).toThrow(BadRequestException);
  });
});
