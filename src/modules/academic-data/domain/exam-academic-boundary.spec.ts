import { ConflictException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { assertExamsSettled, requireWritableExamTerm } from './exam-academic-boundary';

describe('Exam academic closure boundary', () => {
  function setup() {
    const db = {
      term: { findUnique: jest.fn().mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'ACTIVE' }),
        updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
      academicYear: { findUnique: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }),
        updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
      schoolClass: { findMany: jest.fn().mockResolvedValue([{ id: 'class' }]) },
      exam: { findMany: jest.fn().mockResolvedValue([]) },
      examAttempt: { count: jest.fn().mockResolvedValue(0) },
      examStudentTeacherReview: { count: jest.fn().mockResolvedValue(0) },
    };
    return { db, tx: db as unknown as Prisma.TransactionClient };
  }
  const exam = { id: 'exam', published: true, archivedAt: null, status: 'ONGOING',
    settings: { endsAt: '2026-10-03T10:00:00Z' } };
  beforeEach(() => { jest.useFakeTimers().setSystemTime(new Date('2026-10-03T09:00:00Z')); });
  afterEach(() => { jest.useRealTimers(); });

  it.each(['LOCKED', 'COMPLETED', 'UPCOMING'])('denies a new attempt in a %s Term', async (status) => {
    const { db, tx } = setup();
    db.term.findUnique.mockResolvedValue({ id: 'term', academicYearId: 'year', status });
    await expect(requireWritableExamTerm(tx, 'term', true)).rejects.toBeInstanceOf(ConflictException);
    expect(db.term.updateMany).not.toHaveBeenCalled();
  });
  it('denies a completed/deleted year or missing Term without inferring legacy context', async () => {
    const { db, tx } = setup();
    await expect(requireWritableExamTerm(tx, null)).rejects.toBeInstanceOf(ConflictException);
    expect(db.term.findUnique).not.toHaveBeenCalled();
    db.academicYear.findUnique.mockResolvedValue({ id: 'year', status: 'COMPLETED' });
    await expect(requireWritableExamTerm(tx, 'term', true)).rejects.toBeInstanceOf(ConflictException);
    db.academicYear.findUnique.mockResolvedValue({ id: 'year', status: 'ACTIVE', deletedAt: new Date() });
    await expect(requireWritableExamTerm(tx, 'term')).rejects.toBeInstanceOf(ConflictException);
  });
  it('touches both academic documents and rejects a conditional write lost to closure', async () => {
    const { db, tx } = setup();
    await requireWritableExamTerm(tx, 'term', true);
    expect(db.term.updateMany).toHaveBeenCalledWith(expect.objectContaining({
      where: expect.objectContaining({ id: 'term', status: { in: ['ACTIVE'] } }) as unknown,
      data: { gradeRevision: { increment: 1 } },
    }));
    expect(db.academicYear.updateMany).toHaveBeenCalledTimes(1);
    db.term.updateMany.mockResolvedValue({ count: 0 });
    await expect(requireWritableExamTerm(tx, 'term', true)).rejects.toBeInstanceOf(ConflictException);
  });
  it.each(['SCHEDULED', 'ONGOING'])('blocks closure for a published %s exam whose window has not ended', async (status) => {
    const { db, tx } = setup();
    db.exam.findMany.mockResolvedValue([{ ...exam, status }] as never);
    await expect(assertExamsSettled(tx, ['term'], ['year'])).rejects.toBeInstanceOf(ConflictException);
  });
  it('blocks invalid end time instead of trusting a stale ENDED status', async () => {
    const { db, tx } = setup();
    db.exam.findMany.mockResolvedValue([{ ...exam, status: 'ENDED', settings: {} }] as never);
    await expect(assertExamsSettled(tx, ['term'], ['year'])).rejects.toBeInstanceOf(ConflictException);
  });
  it('blocks closure until individual makeup windows have ended', async () => {
    const { db, tx } = setup();
    db.exam.findMany.mockResolvedValue([{ ...exam, status: 'ENDED', settings: { endsAt: '2026-10-01T09:00:00Z' },
      recipients: [{ learningOverride: { endsAt: '2026-10-05T09:00:00Z' } }] }] as never);
    await expect(assertExamsSettled(tx, ['term'], ['year'])).rejects.toBeInstanceOf(ConflictException);
  });
  it('blocks unsettled attempts even when the exam is archived or already ended', async () => {
    const { db, tx } = setup();
    db.exam.findMany.mockResolvedValue([{ ...exam, status: 'ARCHIVED', archivedAt: new Date() }] as never);
    db.examAttempt.count.mockResolvedValue(1);
    await expect(assertExamsSettled(tx, ['term'], ['year'])).rejects.toBeInstanceOf(ConflictException);
    expect(db.examAttempt.count).toHaveBeenCalledWith({ where: { examId: { in: ['exam'] }, OR: [
      { status: 'IN_PROGRESS' }, { status: 'SUBMITTED', OR: [
        { gradingStatus: 'PARTIAL' }, { gradingStatus: null }, { gradingStatus: { isSet: false } },
      ] },
    ] } });
  });
  it('allows ended and settled exams, cancellation or drafts', async () => {
    const { db, tx } = setup();
    db.exam.findMany.mockResolvedValue([
      { ...exam, settings: { endsAt: '2026-10-03T09:00:00Z' } },
      { ...exam, published: false, status: 'DRAFT' },
      { ...exam, status: 'ARCHIVED', archivedAt: new Date() },
    ] as never);
    await expect(assertExamsSettled(tx, ['term'], ['year'])).resolves.toBeUndefined();
  });
  it('includes missing-Term legacy exams from affected classes and excludes Study Coach', async () => {
    const { db, tx } = setup();
    await assertExamsSettled(tx, ['term'], ['year']);
    expect(db.exam.findMany).toHaveBeenCalledWith(expect.objectContaining({ where: { AND: [
      { NOT: { kind: 'STUDY_COACH' } }, { OR: [
        { termId: { in: ['term'] } }, { AND: [
          { classId: { in: ['class'] } }, { OR: [{ termId: null }, { termId: { isSet: false } }] },
        ] },
      ] },
    ] } }));
    expect(db.examAttempt.count).not.toHaveBeenCalled();
  });
});

describe('Grading-only semester phase', () => {
  it('permits grading in a completed term and denies new learning', async () => {
    const db = { term: { findUnique: jest.fn().mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'COMPLETED' }) }, academicYear: { findUnique: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }) } };
    await expect(requireWritableExamTerm(db as never, 'term', false, 'GRADE')).resolves.toBeUndefined();
    await expect(requireWritableExamTerm(db as never, 'term')).rejects.toThrow();
  });
});
