import { ForbiddenException } from '@nestjs/common';
import { PrismaService } from '../../../../database/prisma.service';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { InternalResultsService } from './internal-results.service';

function setup() {
  const cls = { id: 'class', academicYearId: 'year', code: '10A1', name: '10A1' };
  const enrollment = {
    id: 'enrollment',
    classId: 'class',
    schoolClass: cls,
    isActive: true,
    joinedAt: new Date('2026-09-01'),
  };
  const item = {
    id: 'item',
    classId: 'class',
    subjectId: 'subject',
    termId: 'term',
    academicYearId: 'year',
    title: 'Bài kiểm tra',
    sourceType: 'EXAM',
    sourceId: 'exam',
    maxScore: 20,
    assessmentPurpose: 'REGULAR',
    status: 'ACTIVE',
    courseOfferingId: null,
  };
  const grade = {
    gradeItemId: 'item',
    maxScoreSnapshot: 20,
    publishedEvaluationStatus: 'GRADED',
    publishedRawScore: 14,
    publishedAssessmentValue: null,
    publishedAt: new Date('2026-10-01'),
    publishedSourceAttemptId: 'attempt',
    publishedFeedback: 'Nhận xét đã công bố',
    rawScore: 18,
    feedback: 'Nháp riêng tư',
    publicationStatus: 'DRAFT',
  };
  const db = {
    parentStudentLink: { findFirst: jest.fn().mockResolvedValue({ id: 'link', status: 'ACTIVE' }) },
    classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([enrollment]) },
    academicYear: {
      findMany: jest
        .fn()
        .mockResolvedValue([
          { id: 'year', name: '2026-2027', status: 'ACTIVE', startsAt: new Date('2026-09-01') },
        ]),
    },
    term: {
      findMany: jest
        .fn()
        .mockResolvedValue([
          {
            id: 'term',
            academicYearId: 'year',
            name: 'HK1',
            displayOrder: 1,
            status: 'ACTIVE',
            startsAt: new Date('2026-09-01'),
          },
        ]),
    },
    gradebook: { findMany: jest.fn().mockResolvedValue([{ id: 'book', classId: 'class', subjectId: 'subject', termId: 'term', assessmentMode: 'NUMERIC' }]) },
    gradeItem: { findMany: jest.fn().mockResolvedValue([item]) },
    subjectTeacherAssignment: {
      findMany: jest.fn().mockResolvedValue([{ classId: 'class', subjectId: 'subject' }]),
    },
    classTeacherAssignment: { findMany: jest.fn().mockResolvedValue([]) },
    subject: { findMany: jest.fn().mockResolvedValue([{ id: 'subject', name: 'Toán' }]) },
    studentGrade: { findMany: jest.fn().mockResolvedValue([grade]) },
    exam: {
      findMany: jest
        .fn()
        .mockResolvedValue([
          { id: 'exam', completionRule: 'FINALIZED', settings: { endsAt: '2026-10-01' } },
        ]),
    },
    examRecipient: {
      findMany: jest
        .fn()
        .mockResolvedValue([
          {
            examId: 'exam',
            studentId: 'student',
            enrollmentId: 'enrollment',
            assignedAt: new Date('2026-09-10'),
          },
        ]),
    },
    examAttempt: {
      findMany: jest
        .fn()
        .mockResolvedValue([
          {
            id: 'attempt',
            examId: 'exam',
            status: 'SUBMITTED',
            gradingStatus: 'FINALIZED',
            score: 18,
            maxScore: 20,
          },
        ]),
    },
    assignment: { findMany: jest.fn().mockResolvedValue([]) },
    assignmentRecipient: { findMany: jest.fn().mockResolvedValue([]) },
    submission: { findMany: jest.fn().mockResolvedValue([]) },
  };
  const actor = { id: 'parent', role: UserRole.PARENT } as AuthenticatedUser;
  return {
    db,
    item,
    grade,
    enrollment,
    actor,
    service: new InternalResultsService(db as unknown as PrismaService),
  };
}
describe('Published internal result report and parent permissions', () => {
  it('keeps published score and feedback while the teacher edits the draft', async () => {
    const { service, actor, db } = setup();
    const report = await service.report(actor, 'student');
    expect(report.rows[0].groups[0]).toMatchObject({ average: 7, scoredCount: 1 });
    expect(report.items[0]).toMatchObject({
      score: 14,
      maxScore: 20,
      feedback: 'Nhận xét đã công bố',
      completed: true,
    });
    expect(JSON.stringify(report)).not.toContain('Nháp riêng tư');
    expect(JSON.stringify(report)).not.toContain('rawScore');
    expect(db.parentStudentLink.findFirst).toHaveBeenCalledWith(
      expect.objectContaining({
        where: expect.objectContaining({
          parentId: 'parent',
          studentId: 'student',
          status: 'ACTIVE',
        }) as unknown,
      }),
    );
    expect(db.studentGrade.findMany).toHaveBeenCalledWith(
      expect.objectContaining({ select: expect.objectContaining({ publishedRawScore: true }) as unknown }),
    );
  });
  it('does not compute a numeric average for comment-only subjects', async () => {
    const { service, actor, db } = setup();
    db.gradebook.findMany.mockResolvedValue([{ id: 'book', classId: 'class', subjectId: 'subject', termId: 'term', assessmentMode: 'COMMENT' }]);
    const report = await service.report(actor, 'student');
    expect(report.rows[0].groups[0].average).toBeNull();
    expect(report.items[0].normalizedScore).toBeNull();
  });
  it('updates the average only when a new snapshot is published', async () => {
    const { service, actor, db, grade } = setup();
    db.studentGrade.findMany.mockResolvedValue([{ ...grade, publishedRawScore: 16 }]);
    expect((await service.report(actor, 'student')).rows[0].groups[0].average).toBe(8);
  });
  it.each(['PENDING', 'REJECTED', 'REVOKED', null])(
    'denies a non-active parent link (%s) before reading results',
    async () => {
      const { service, actor, db } = setup();
      db.parentStudentLink.findFirst.mockResolvedValue(null);
      await expect(service.report(actor, 'student')).rejects.toBeInstanceOf(ForbiddenException);
      expect(db.gradeItem.findMany).not.toHaveBeenCalled();
    },
  );
  it('does not grant a student access to another student', async () => {
    const { service } = setup();
    await expect(
      service.report({ id: 'other', role: UserRole.STUDENT } as AuthenticatedUser, 'student'),
    ).rejects.toBeInstanceOf(ForbiddenException);
  });
  it('validates year/class/term filters before querying scores', async () => {
    const { service, actor, db } = setup();
    await expect(service.report(actor, 'student', { termId: 'other' })).rejects.toThrow('Học kỳ');
    expect(db.studentGrade.findMany).not.toHaveBeenCalled();
  });
  it('keeps historical published results after withdrawal and source archive', async () => {
    const { service, actor, db, item, enrollment } = setup();
    db.gradeItem.findMany.mockResolvedValue([{ ...item, status: 'ARCHIVED' }]);
    db.classStudentEnrollment.findMany.mockResolvedValue([{ ...enrollment, isActive: false }]);
    const report = await service.report(actor, 'student');
    expect(report.items[0]).toMatchObject({ archived: true, score: 14 });
    expect(report.rows[0].groups[0].average).toBe(7);
  });
  it('does not invent obligations for a re-enrolled student or hide zero grades', async () => {
    const { service, actor, db, grade, enrollment } = setup();
    db.studentGrade.findMany.mockResolvedValue([]);
    db.examAttempt.findMany.mockResolvedValue([]);
    db.classStudentEnrollment.findMany.mockResolvedValue([
      { ...enrollment, joinedAt: new Date('2026-10-01') },
    ]);
    expect((await service.report(actor, 'student')).items).toHaveLength(0);
    db.studentGrade.findMany.mockResolvedValue([{ ...grade, publishedRawScore: 0 }]);
    expect((await service.report(actor, 'student')).rows[0].groups[0].average).toBe(0);
  });
  it('counts completed and published independently and excludes practice/unknown purposes', async () => {
    const { service, actor, db, item } = setup();
    db.gradeItem.findMany.mockResolvedValue([{ ...item, assessmentPurpose: 'PRACTICE' }]);
    const practice = await service.report(actor, 'student');
    expect(practice.rows[0].groups[0].average).toBeNull();
    expect(practice.rows[0].groups[1].average).toBe(7);
    db.studentGrade.findMany.mockResolvedValue([]);
    const waiting = await service.report(actor, 'student');
    expect(waiting.rows[0]).toMatchObject({
      assignedCount: 1,
      completedCount: 1,
      completionPercentage: 100,
    });
    expect(waiting.items[0].score).toBeNull();
  });
  it('limits a subject teacher to assigned class/subject scopes', async () => {
    const { service, db } = setup();
    db.subjectTeacherAssignment.findMany.mockResolvedValue([
      { classId: 'different-class', subjectId: 'subject' },
    ]);
    const report = await service.report(
      { id: 'teacher', role: UserRole.TEACHER } as AuthenticatedUser,
      'student',
    );
    expect(report.classes).toHaveLength(0);
    expect(report.items).toHaveLength(0);
  });
});
