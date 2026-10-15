import { ForbiddenException } from '@nestjs/common';
import { PrismaService } from '../../../../database/prisma.service';
import { InternalResultsService } from '../../../academic-data/application/services/internal-results.service';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { StudentOverviewService } from './student-overview.service';

describe('StudentOverviewService', () => {
  it('allows only the active homeroom teacher of the student class to open the student overview', async () => {
    const findClassTeacherAssignment = jest.fn().mockResolvedValue({ id: 'homeroom-1' });
    const prisma = {
      classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([{ classId: 'class-1' }]) },
      subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue(null) },
      classTeacherAssignment: { findFirst: findClassTeacherAssignment },
    } as unknown as PrismaService;
    const service = new StudentOverviewService(prisma);

    await expect(
      service.assertTeacherCanViewStudent('teacher-1', 'student-1'),
    ).resolves.toBeUndefined();
    expect(findClassTeacherAssignment).toHaveBeenCalledWith({
      where: {
        teacherId: 'teacher-1',
        classId: { in: ['class-1'] },
        isActive: true,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
      select: { id: true },
    });

    findClassTeacherAssignment.mockResolvedValue(null);
    await expect(
      service.assertTeacherCanViewStudent('teacher-1', 'student-1'),
    ).rejects.toBeInstanceOf(ForbiddenException);
  });

  it('ignores orphan subject assignments instead of failing the overview', async () => {
    const schoolClass = {
      id: 'class-1',
      code: '10A1',
      name: 'Lớp 10A1',
      academicYearId: 'year-1',
    };
    const assignmentBase = {
      classId: schoolClass.id,
      teacherId: 'teacher-1',
      isActive: true,
      keyword: '',
      createdAt: new Date(),
      updatedAt: new Date(),
      deletedAt: null,
    };
    const prisma = {
      classStudentEnrollment: {
        findMany: jest.fn().mockResolvedValue([
          {
            id: 'enrollment-1',
            classId: schoolClass.id,
            studentId: 'student-1',
            joinedAt: new Date(),
            updatedAt: new Date(),
            isActive: true,
            deletedAt: null,
            schoolClass,
          },
        ]),
      },
      examAttempt: { findMany: jest.fn().mockResolvedValue([]) },
      academicYear: { findMany: jest.fn().mockResolvedValue([]) },
      term: { findMany: jest.fn().mockResolvedValue([]) },
      exam: { findMany: jest.fn().mockResolvedValue([]) },
      subjectTeacherAssignment: {
        findMany: jest.fn().mockResolvedValue([
          { id: 'assignment-valid', subjectId: 'subject-1', ...assignmentBase },
          { id: 'assignment-orphan', subjectId: 'subject-missing', ...assignmentBase },
        ]),
      },
      subject: {
        findMany: jest.fn().mockResolvedValue([
          {
            id: 'subject-1',
            code: 'TOAN',
            name: 'Mathematics',
            vietnameseName: 'Toán học',
            description: '',
            keyword: '',
            isActive: true,
            createdById: null,
            createdAt: new Date(),
            updatedAt: new Date(),
            deletedAt: null,
          },
        ]),
      },
      user: {
        findMany: jest
          .fn()
          .mockResolvedValue([
            { id: 'teacher-1', fullName: 'Giáo viên A', accountName: 'teacher-a' },
          ]),
      },
    } as unknown as PrismaService;

    const internal = { report: jest.fn().mockResolvedValue({ classes: [schoolClass], years: [], terms: [],
      subjects: [{ id: 'subject-1', name: 'Toán học' }], rows: [], items: [] }) };
    const service = new StudentOverviewService(prisma, internal as unknown as InternalResultsService);
    const overview = await service.getOverview('student-1', true, { id: 'student-1', role: UserRole.STUDENT } as never);

    expect(overview.summary.subjectCount).toBe(1);
    expect(overview.enrollments[0].subjects).toEqual([
      expect.objectContaining({ id: 'subject-1', name: 'Toán học' }),
    ]);
  });
});
