import { BadRequestException } from '@nestjs/common';
import type { GradeItem, StudentGrade, Prisma } from '@prisma/client';
import { UnifiedGradebookService } from './unified-gradebook.service';
import { PrismaService } from '../../../../database/prisma.service';

describe('UnifiedGradebookService.setGrade', () => {
  const item = { id: 'item', gradebookId: 'book', sourceType: 'ASSIGNMENT',
    sourceId: 'assignment', maxScore: 10 } as GradeItem;
  const service = new UnifiedGradebookService({} as PrismaService);
  let stored: StudentGrade | null;
  let db: {
    studentGrade: { findUnique: jest.Mock; upsert: jest.Mock };
    gradeRecordAudit: { create: jest.Mock };
  };
  const change = (overrides: Record<string, unknown> = {}) => ({
    item, studentId: 'student', evaluationStatus: 'GRADED' as const,
    rawScore: 0, sourceAttemptId: 'submission-1', actorId: 'teacher',
    publish: false, reason: 'TEST', ...overrides,
  });
  beforeEach(() => {
    stored = null;
    db = {
      studentGrade: {
        findUnique: jest.fn().mockImplementation(() => Promise.resolve(stored)),
        upsert: jest.fn().mockImplementation(({ create, update }) => {
          stored = { id: 'grade', ...(stored ?? {}), ...(stored ? update : create) } as StudentGrade;
          return Promise.resolve(stored);
        }),
      },
      gradeRecordAudit: { create: jest.fn().mockResolvedValue({}) },
    };
  });
  const tx = () => db as unknown as Prisma.TransactionClient;

  it('keeps zero distinct from null and leaves a draft unpublished', async () => {
    const grade = await service.setGrade(tx(), change());
    expect(grade.rawScore).toBe(0);
    expect(grade.publicationStatus).toBe('DRAFT');
    expect(grade.publishedAt).toBeUndefined();
    expect(db.gradeRecordAudit.create).toHaveBeenCalledTimes(1);
  });

  it('preserves the last published snapshot during a resubmission draft, then publishes the new attempt', async () => {
    await service.setGrade(tx(), change({ rawScore: 8, publish: true }));
    const pending = await service.setGrade(tx(), change({ rawScore: 9, sourceAttemptId: 'submission-2' }));
    expect(pending.publicationStatus).toBe('DRAFT');
    expect(pending.publishedRawScore).toBe(8);
    expect(pending.publishedSourceAttemptId).toBe('submission-1');
    const returned = await service.setGrade(tx(), change({ rawScore: 9,
      sourceAttemptId: 'submission-2', publish: true }));
    expect(returned.publishedRawScore).toBe(9);
    expect(returned.publishedSourceAttemptId).toBe('submission-2');
    expect(db.gradeRecordAudit.create).toHaveBeenCalledTimes(3);
  });

  it('does not generate a new audit for a retry with no changes', async () => {
    await service.setGrade(tx(), change({ publish: true }));
    await service.setGrade(tx(), change({ publish: true }));
    expect(db.studentGrade.upsert).toHaveBeenCalledTimes(1);
    expect(db.gradeRecordAudit.create).toHaveBeenCalledTimes(1);
  });

  it('rejects negative, over-max and status/score contradictions', async () => {
    await expect(service.setGrade(tx(), change({ rawScore: -1 }))).rejects.toBeInstanceOf(BadRequestException);
    await expect(service.setGrade(tx(), change({ rawScore: 11 }))).rejects.toBeInstanceOf(BadRequestException);
    await expect(service.setGrade(tx(), change({ evaluationStatus: 'MISSING', rawScore: 0 }))).rejects.toBeInstanceOf(BadRequestException);
    await expect(service.setGrade(tx(), change({ evaluationStatus: 'EXCUSED', rawScore: 0 }))).rejects.toBeInstanceOf(BadRequestException);
  });

  it('creates one source item and makes a publish retry a no-op', async () => {
    let existing: GradeItem | null = null;
    const sourceDb = {
      gradebook: { findUnique: jest.fn().mockResolvedValue({ id: 'book' }) },
      gradeItem: {
        findUnique: jest.fn().mockImplementation(() => Promise.resolve(existing)),
        create: jest.fn().mockImplementation(({ data }) => {
          existing = { id: 'item', ...data } as GradeItem;
          return Promise.resolve(existing);
        }),
        update: jest.fn(),
      },
      gradeRecordAudit: { create: jest.fn().mockResolvedValue({}) },
    };
    const source = { sourceType: 'ASSIGNMENT' as const, sourceId: 'assignment',
      classId: 'class', subjectId: 'subject', academicYearId: 'year', termId: 'term',
      title: 'Homework', maxScore: 10, createdById: 'teacher', publishedAt: new Date() };
    await service.ensureSourceItem(sourceDb as unknown as Prisma.TransactionClient, source);
    await service.ensureSourceItem(sourceDb as unknown as Prisma.TransactionClient, source);
    expect(sourceDb.gradeItem.create).toHaveBeenCalledTimes(1);
    expect(sourceDb.gradeItem.update).not.toHaveBeenCalled();
    expect(sourceDb.gradeRecordAudit.create).toHaveBeenCalledTimes(1);
  });
});
