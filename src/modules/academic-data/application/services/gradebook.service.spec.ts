import { UserRole } from '../../../../common/enums/user-role.enum';
import { BadRequestException, ConflictException, ForbiddenException } from '@nestjs/common';
import { GradebookService } from './gradebook.service';
import { PrismaService } from '../../../../database/prisma.service';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { Workbook } from 'exceljs';
import { UnifiedGradebookService } from './unified-gradebook.service';

describe('GradebookService boundaries', () => {
  const actor = { id: 'teacher', role: 'TEACHER' } as AuthenticatedUser;
  const book = {
    id: 'book',
    classId: 'class',
    termId: 'term',
    subjectId: 'subject',
    assessmentMode: 'NUMERIC',
    annualPeriods: 70,
    specialized: false,
    revision: 1,
  };
  const dto = {
    studentId: 'student',
    revision: 1,
    marks: { regular: [8, 9, 7], midterm: 6, final: 8 },
    comment: 'Tiến bộ',
  };
  const scope = { classId: 'class', termId: 'term', subjectId: 'subject' };
  let db: ReturnType<typeof createDatabase> & { $transaction: jest.Mock };
  let service: GradebookService;
  let unified: { setGrade: jest.Mock; reconcileConfiguredBook: jest.Mock };
  function createDatabase() {
    return {
      schoolClass: {
        findFirst: jest
          .fn()
          .mockResolvedValue({ id: 'class', academicYearId: 'year', isActive: true }),
        findUniqueOrThrow: jest.fn().mockResolvedValue({ id: 'class', academicYearId: 'year' }),
      },
      term: {
        findFirst: jest
          .fn()
          .mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'ACTIVE' }),
        findMany: jest.fn().mockResolvedValue([]),
        updateMany: jest.fn().mockResolvedValue({ count: 1 }),
      },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: 'subject' }), findMany: jest.fn().mockResolvedValue([]) },
      academicYear: { findFirst: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }), findMany: jest.fn().mockResolvedValue([]) },
      subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ id: 'assignment' }), findMany: jest.fn().mockResolvedValue([]) },
      classTeacherAssignment: { findFirst: jest.fn().mockResolvedValue(null) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }), findMany: jest.fn().mockResolvedValue([]), count: jest.fn().mockResolvedValue(1) },
      gradebook: {
        findUnique: jest.fn().mockResolvedValue(book),
        updateMany: jest.fn().mockResolvedValue({ count: 1 }),
        update: jest.fn().mockResolvedValue({ ...book, revision: 2 }),
        findMany: jest.fn().mockResolvedValue([]),
      },
      studentGradeRecord: {
        findUnique: jest.fn().mockResolvedValue(null),
        upsert: jest.fn().mockResolvedValue({ id: 'record' }),
        count: jest.fn().mockResolvedValue(0),
        findMany: jest.fn().mockResolvedValue([]),
      },
      gradeItem: {
        findMany: jest.fn().mockResolvedValue([]),
        findUnique: jest.fn().mockResolvedValue(null),
        count: jest.fn().mockResolvedValue(0),
        create: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) =>
          Promise.resolve({ id: `item-${typeof data.title === 'string' ? data.title : ''}`, ...data })),
      },
      gradeSlotMapping: {
        findMany: jest.fn().mockResolvedValue([]),
        count: jest.fn().mockResolvedValue(0),
        create: jest.fn().mockResolvedValue({}),
      },
      gradebookStudentComment: {
        findMany: jest.fn().mockResolvedValue([]),
        findUnique: jest.fn().mockResolvedValue(null),
        upsert: jest.fn().mockResolvedValue({}),
      },
      studentGrade: { findMany: jest.fn().mockResolvedValue([]) },
      assignment: { findMany: jest.fn().mockResolvedValue([]) },
      assignmentRecipient: { findMany: jest.fn().mockResolvedValue([]) },
      submission: { findMany: jest.fn().mockResolvedValue([]) },
      gradeRecordAudit: { create: jest.fn<Promise<unknown>, [unknown]>().mockResolvedValue({}) },
      parentStudentLink: { findFirst: jest.fn().mockResolvedValue(null) },
    };
  }
  beforeEach(() => {
    db = { ...createDatabase(), $transaction: jest.fn() };
    db.$transaction.mockImplementation((work: (tx: typeof db) => Promise<unknown>) => work(db));
    unified = { setGrade: jest.fn().mockResolvedValue({ id: 'grade' }), reconcileConfiguredBook: jest.fn() };
    service = new GradebookService(db as unknown as PrismaService, unified as unknown as UnifiedGradebookService);
  });
  it('rejects terms from another school year', async () => {
    db.term.findFirst.mockResolvedValue({ academicYearId: 'other', status: 'ACTIVE' });
    await expect(service.getBook(actor, scope)).rejects.toBeInstanceOf(BadRequestException);
  });
  it('includes the academic year status when loading a gradebook', async () => {
    db.classStudentEnrollment.findMany.mockResolvedValue([]);
    await expect(service.getBook(actor, scope)).resolves.toMatchObject({
      year: { status: 'ACTIVE' },
      schoolClass: { isActive: true },
    });
  });
  it('derives missing/null from the frozen Assignment audience after cutoff without fabricating a score row', async () => {
    db.classStudentEnrollment.findMany.mockResolvedValue([{
      student: { id: 'student', fullName: 'Student', accountName: 'S1' }, isActive: true,
    }]);
    db.gradeItem.findMany.mockImplementation(({ where }: { where: { gradebookId?: string } }) => Promise.resolve(where.gradebookId ? [{
      id: 'item', gradebookId: 'book', sourceType: 'ASSIGNMENT', sourceId: 'assignment',
      maxScore: 10, classId: 'class', subjectId: 'subject', termId: 'term',
    }] : []));
    db.assignment.findMany.mockResolvedValue([{
      id: 'assignment', availableFrom: null, dueAt: new Date('2020-01-01'),
      cutoffAt: new Date('2020-01-02'), allowLateSubmission: false,
    }]);
    db.assignmentRecipient.findMany.mockResolvedValue([{
      assignmentId: 'assignment', studentId: 'student', excusedAt: null,
    }]);
    const view = await service.getBook(actor, scope);
    expect(view.students[0].itemGrades).toMatchObject([{
      evaluationStatus: 'MISSING', rawScore: null, publicationStatus: 'DRAFT', derived: true,
    }]);
    expect(db.studentGrade.findMany).toHaveBeenCalled();
    expect(db.studentGradeRecord.upsert).not.toHaveBeenCalled();
  });
  it('saves a Manual zero as draft then publishes it through the canonical service', async () => {
    db.gradeItem.findUnique.mockResolvedValue({
      id: 'manual', gradebookId: 'book', sourceType: 'MANUAL', maxScore: 10,
    });
    const input = { studentId: 'student', evaluationStatus: 'GRADED' as const,
      score: 0, publish: false, reason: 'Teacher review' };
    await service.saveManualGrade(actor, 'book', 'manual', input);
    await service.saveManualGrade(actor, 'book', 'manual', { ...input, publish: true });
    expect(unified.setGrade).toHaveBeenNthCalledWith(1, db, expect.objectContaining({
      rawScore: 0, publish: false, reason: 'Teacher review',
    }));
    expect(unified.setGrade).toHaveBeenNthCalledWith(2, db, expect.objectContaining({
      rawScore: 0, publish: true,
    }));
    expect(db.studentGradeRecord.upsert).not.toHaveBeenCalled();
  });
  it('rejects a Manual grade without a reason or with a numeric/comment mismatch', async () => {
    db.gradeItem.findUnique.mockResolvedValue({
      id: 'manual', gradebookId: 'book', sourceType: 'MANUAL', maxScore: 10,
    });
    await expect(service.saveManualGrade(actor, 'book', 'manual', {
      studentId: 'student', evaluationStatus: 'GRADED', score: 8, publish: true, reason: ' ',
    })).rejects.toBeInstanceOf(BadRequestException);
    await expect(service.saveManualGrade(actor, 'book', 'manual', {
      studentId: 'student', evaluationStatus: 'GRADED', assessment: 'PASS', publish: true, reason: 'Review',
    })).rejects.toBeInstanceOf(BadRequestException);
  });
  it('exports a class template and previews valid and invalid Excel rows', async () => {
    db.classStudentEnrollment.findMany.mockResolvedValue([
      { student: { id: 'student', fullName: 'Nguyễn An', accountName: 'HS001' } },
    ]);
    const buffer = await service.exportImportTemplate(actor, 'book');
    const workbook = new Workbook();
    await workbook.xlsx.load(buffer as unknown as ArrayBuffer);
    const sheet = workbook.getWorksheet('Bảng điểm')!;
    expect(sheet.getRow(1).getCell(3).value).toBe('TX 1');
    expect(sheet.getRow(2).getCell(1).value).toBe('HS001');
    sheet.getRow(2).getCell(3).value = 0;
    const file = {
      originalname: 'bang-diem.xlsx',
      buffer: Buffer.from(await workbook.xlsx.writeBuffer()),
    } as Express.Multer.File;
    const preview = await service.previewImport(actor, 'book', file);
    expect(preview.errors).toEqual([]);
    expect(preview.rows).toMatchObject([{ studentId: 'student', marks: { regular: [0, null, null] } }]);

    sheet.getRow(2).getCell(3).value = 11;
    file.buffer = Buffer.from(await workbook.xlsx.writeBuffer());
    const invalid = await service.previewImport(actor, 'book', file);
    expect(invalid.rows).toEqual([]);
    expect(invalid.errors).toMatchObject([{ row: 2 }]);
  });
  it('saves multiple students in one gradebook revision with an audit for each', async () => {
    db.classStudentEnrollment.count.mockResolvedValue(2);
    const result = await service.saveBulkRecords(actor, 'book', {
      revision: 1,
      records: [
        { studentId: 'student', marks: { regular: [0, null, null], midterm: null, final: null }, comment: '' },
        { studentId: 'student-2', marks: { regular: [8, null, null], midterm: null, final: null }, comment: 'Tiến bộ' },
      ],
    });
    expect(result).toEqual({ count: 2, revision: 2 });
    expect(db.gradebook.updateMany).toHaveBeenCalledWith(expect.objectContaining({ where: { id: 'book', revision: 1 } }));
    expect(db.gradebook.updateMany).toHaveBeenCalledTimes(1);
    expect(db.studentGradeRecord.upsert).not.toHaveBeenCalled();
    expect(unified.setGrade).toHaveBeenCalledWith(db, expect.objectContaining({
      studentId: 'student', rawScore: 0, publish: true,
    }));
    expect(db.gradeItem.create).toHaveBeenCalled();
    expect(db.gradeRecordAudit.create).toHaveBeenCalled();
  });
  it('rejects duplicate students before changing the gradebook revision', async () => {
    const record = { studentId: 'student', marks: { regular: [8, null, null], midterm: null, final: null }, comment: '' };
    await expect(service.saveBulkRecords(actor, 'book', { revision: 1, records: [record, record] }))
      .rejects.toBeInstanceOf(BadRequestException);
    expect(db.gradebook.updateMany).not.toHaveBeenCalled();
  });
  it('rejects unassigned teachers and student writes', async () => {
    db.subjectTeacherAssignment.findFirst.mockResolvedValue(null);
    await expect(service.saveRecord(actor, 'book', dto)).rejects.toBeInstanceOf(ForbiddenException);
    await expect(
      service.saveRecord({ ...actor, role: 'STUDENT' } as AuthenticatedUser, 'book', dto),
    ).rejects.toBeInstanceOf(ForbiddenException);
  });
  it.each(['LOCKED'])('does not edit a %s term', async (status) => {
    db.term.findFirst.mockResolvedValue({ academicYearId: 'year', status });
    await expect(service.saveRecord(actor, 'book', dto)).rejects.toBeInstanceOf(
      BadRequestException,
    );
    expect(db.$transaction).not.toHaveBeenCalled();
  });
  it('requires the target student to be enrolled in the class', async () => {
    db.classStudentEnrollment.findFirst.mockResolvedValue(null);
    await expect(service.saveRecord(actor, 'book', dto)).rejects.toBeInstanceOf(
      BadRequestException,
    );
  });
  it('rejects a stale revision without overwriting scores', async () => {
    await expect(service.saveRecord(actor, 'book', { ...dto, revision: 0 })).rejects.toBeInstanceOf(
      ConflictException,
    );
    expect(db.studentGradeRecord.upsert).not.toHaveBeenCalled();
  });
  it('detects a term closed after the initial read', async () => {
    db.term.updateMany.mockResolvedValue({ count: 0 });
    await expect(service.saveRecord(actor, 'book', dto)).rejects.toBeInstanceOf(ConflictException);
    expect(db.studentGradeRecord.upsert).not.toHaveBeenCalled();
  });
  it('persists the record and audit together', async () => {
    const result = await service.saveRecord(actor, 'book', dto);
    expect(result.outcome.average).toBe(7.5);
    expect(result.revision).toBe(2);
    expect(db.studentGradeRecord.upsert).not.toHaveBeenCalled();
    expect(unified.setGrade).toHaveBeenCalledWith(db, expect.objectContaining({
      studentId: 'student', rawScore: 8, evaluationStatus: 'GRADED', publish: true,
    }));
    expect(db.gradebookStudentComment.upsert).toHaveBeenCalled();
  });
  it('rejects unlinked parents and another student report', async () => {
    await expect(
      service.studentReport({ ...actor, role: 'PARENT' } as AuthenticatedUser, 'student'),
    ).rejects.toBeInstanceOf(ForbiddenException);
    await expect(
      service.studentReport({ ...actor, role: 'STUDENT' } as AuthenticatedUser, 'student'),
    ).rejects.toBeInstanceOf(ForbiddenException);
  });
  it('allows a homeroom teacher to read a student report without granting grade writes', async () => {
    db.subjectTeacherAssignment.findFirst.mockResolvedValue(null);
    db.classTeacherAssignment.findFirst.mockResolvedValue({ id: 'homeroom' });

    await expect(service.studentReport(actor, 'student')).resolves.toMatchObject({ results: [] });
    await expect(service.saveRecord(actor, 'book', dto)).rejects.toBeInstanceOf(ForbiddenException);
    expect(db.classTeacherAssignment.findFirst).toHaveBeenCalledTimes(1);
  });
  it('rejects changing assessment policy after marks exist', async () => {
    db.studentGradeRecord.count.mockResolvedValue(1);
    await expect(
      service.configure({ ...actor, role: 'ADMIN' } as AuthenticatedUser, {
        ...scope,
        revision: 1,
        assessmentMode: 'NUMERIC',
        annualPeriods: 71,
        specialized: false,
      }),
    ).rejects.toBeInstanceOf(ConflictException);
  });
  it('never exposes a draft activity grade to the student report', async () => {
    db.classStudentEnrollment.findMany.mockResolvedValue([{
      classId: 'class', schoolClass: { id: 'class', academicYearId: 'year', name: 'Class', code: 'C1' },
    }]);
    db.gradebook.findMany.mockResolvedValue([book]);
    db.term.findMany.mockResolvedValue([{ id: 'term', academicYearId: 'year', displayOrder: 1 }]);
    db.academicYear.findMany.mockResolvedValue([{ id: 'year', startsAt: new Date() }]);
    db.gradeItem.findMany.mockResolvedValue([{
      id: 'item', gradebookId: 'book', classId: 'class', subjectId: 'subject',
      termId: 'term', title: 'Exam', sourceType: 'EXAM', maxScore: 10,
    }]);
    db.studentGrade.findMany.mockResolvedValue([{
      id: 'grade', gradeItemId: 'item', studentId: 'student',
      evaluationStatus: 'GRADED', publicationStatus: 'DRAFT', rawScore: 9,
      publishedAt: null, publishedEvaluationStatus: null,
    }]);
    db.subject.findMany.mockResolvedValue([{ id: 'subject', name: 'Math', code: 'MATH' }]);
    const result = await service.studentReport({ ...actor, role: 'STUDENT', id: 'student' } as AuthenticatedUser, 'student');
    expect(result.results[0].subjects[0].semesters[0].items).toEqual([]);
    expect(JSON.stringify(result)).not.toContain('"rawScore":9');
  });
  it('treats retrying an unchanged configured policy as a no-op', async () => {
    db.gradeItem.count.mockResolvedValue(1);
    await expect(service.configure({ ...actor, role: 'ADMIN' } as AuthenticatedUser, {
      ...scope, revision: 1, assessmentMode: 'NUMERIC', annualPeriods: 70, specialized: false,
    })).resolves.toMatchObject({ id: 'book', revision: 1 });
    expect(db.term.updateMany).not.toHaveBeenCalled();
    expect(db.gradebook.updateMany).not.toHaveBeenCalled();
  });
  it('does not change configured policy after a canonical activity is attached', async () => {
    db.gradeItem.count.mockResolvedValue(1);
    await expect(service.configure({ ...actor, role: 'ADMIN' } as AuthenticatedUser, {
      ...scope, revision: 1, assessmentMode: 'COMMENT', annualPeriods: 70, specialized: false,
    })).rejects.toBeInstanceOf(ConflictException);
  });
  it('allows only an admin to configure a gradebook', async () => {
    const input = { ...scope, revision: 1, assessmentMode: 'NUMERIC' as const, annualPeriods: 70, specialized: false };
    await expect(service.configure(actor, input)).rejects.toBeInstanceOf(ForbiddenException);
    expect(db.$transaction).not.toHaveBeenCalled();
  });
});

describe('Explicit review of historical assessment purposes', () => {
  function setup() {
    const book = { id: 'book', classId: 'class', subjectId: 'subject', termId: 'term' };
    const item = { id: 'item', gradebookId: 'book', classId: 'class', subjectId: 'subject', termId: 'term', revision: 0, sourceType: 'EXAM', sourceId: 'exam', assessmentPurpose: 'LEGACY_REVIEW' };
    const db = {
      gradebook: { findUnique: jest.fn().mockResolvedValue(book) },
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: 'class', academicYearId: 'year', isActive: true }) },
      term: { findFirst: jest.fn().mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'ACTIVE' }), updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
      academicYear: { findFirst: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }) },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: 'subject' }) },
      gradeItem: { findUnique: jest.fn().mockResolvedValue(item), update: jest.fn().mockResolvedValue({ ...item, assessmentPurpose: 'REGULAR' }) },
      exam: { findUnique: jest.fn().mockResolvedValue({ id: 'exam', classId: 'class', subjectId: 'subject', termId: 'term' }), update: jest.fn().mockResolvedValue({}) },
      gradeRecordAudit: { create: jest.fn().mockResolvedValue({}) }, $transaction: jest.fn(),
    };
    db.$transaction.mockImplementation((work: (tx: typeof db) => Promise<unknown>) => work(db));
    return { db, item, service: new GradebookService(db as unknown as PrismaService),
      admin: { id: 'admin', role: UserRole.ADMIN } as AuthenticatedUser,
      dto: { assessmentPurpose: 'REGULAR' as const, revision: 0, reason: 'Đã kiểm tra bài kiểm tra gốc' } };
  }
  it('requires admin authority and a reason', async () => {
    const { service, admin, dto, db } = setup();
    await expect(service.reviewLegacyPurpose({ ...admin, role: UserRole.TEACHER }, 'book', 'item', dto)).rejects.toBeInstanceOf(ForbiddenException);
    await expect(service.reviewLegacyPurpose(admin, 'book', 'item', { ...dto, reason: ' ' })).rejects.toBeInstanceOf(BadRequestException);
    expect(db.$transaction).not.toHaveBeenCalled();
  });
  it('updates the source and grade item together, recording the review without changing scores', async () => {
    const { service, admin, dto, db } = setup();
    await service.reviewLegacyPurpose(admin, 'book', 'item', dto);
    expect(db.exam.update).toHaveBeenCalledWith({ where: { id: 'exam' }, data: { assessmentPurpose: 'REGULAR' } });
    const change = (db.gradeItem.update.mock.calls as unknown[][])[0][0] as { data: Record<string, unknown> };
    expect(change.data).toMatchObject({ assessmentPurpose: 'REGULAR', revision: { increment: 1 } });
    const audit = (db.gradeRecordAudit.create.mock.calls as unknown[][])[0][0] as { data: Record<string, unknown> };
    expect(audit.data).toMatchObject({ action: 'LEGACY_PURPOSE_REVIEWED', before: { assessmentPurpose: 'LEGACY_REVIEW' }, after: { assessmentPurpose: 'REGULAR' } });
  });
  it('rejects stale revisions, mismatched sources and already-classified activities', async () => {
    const { service, admin, dto, db, item } = setup();
    await expect(service.reviewLegacyPurpose(admin, 'book', 'item', { ...dto, revision: 1 })).rejects.toBeInstanceOf(ConflictException);
    db.exam.findUnique.mockResolvedValue({ id: 'exam', classId: 'other', subjectId: 'subject', termId: 'term' });
    await expect(service.reviewLegacyPurpose(admin, 'book', 'item', dto)).rejects.toThrow('không khớp');
    db.gradeItem.findUnique.mockResolvedValue({ ...item, assessmentPurpose: 'REGULAR' });
    await expect(service.reviewLegacyPurpose(admin, 'book', 'item', dto)).rejects.toThrow('đã được xác định');
    expect(db.exam.update).not.toHaveBeenCalled();
  });
});
