import { ForbiddenException, NotFoundException } from '@nestjs/common';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { AcademicDataController } from '../../presentation/academic-data.controller';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../infrastructure/s3-storage.service';
import { AcademicDataService } from './academic-data.service';

describe('Homeroom teacher class access', () => {
  it('lists a homeroom class even without a subject assignment', async () => {
    const prisma = {
      subjectTeacherAssignment: { findMany: jest.fn().mockResolvedValue([]) },
      classTeacherAssignment: {
        findMany: jest.fn().mockResolvedValue([{ classId: 'class-1', schoolClass: { id: 'class-1', code: '10A1', name: 'Lớp 10A1', academicYearId: 'year-1' } }]),
      },
      classStudentEnrollment: { count: jest.fn().mockResolvedValue(25) },
    } as unknown as PrismaService;
    const service = new AcademicDataService(prisma, {} as S3StorageService);

    await expect(service.listTeacherAssignedClasses('teacher-1')).resolves.toEqual([
      expect.objectContaining({ id: 'class-1', isHomeroomTeacher: true, subjects: [], studentCount: 25 }),
    ]);
  });

  it('allows the assigned homeroom teacher to read the roster and rejects an unrelated teacher', async () => {
    const homeroomFindFirst = jest.fn().mockResolvedValue({ id: 'assignment-1' });
    const prisma = {
      subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue(null) },
      classTeacherAssignment: { findFirst: homeroomFindFirst },
    } as unknown as PrismaService;
    const service = new AcademicDataService(prisma, {} as S3StorageService);
    jest.spyOn(service, 'getClassRoster').mockResolvedValue({ classId: 'class-1', teachers: [], students: [] });

    await expect(service.getTeacherClassRoster('teacher-1', 'class-1')).resolves.toEqual({ classId: 'class-1', teachers: [], students: [] });
    homeroomFindFirst.mockResolvedValue(null);
    await expect(service.getTeacherClassRoster('teacher-2', 'class-1')).rejects.toBeInstanceOf(NotFoundException);
  });

  it('reserves teacher assignment and student enrollment changes for admins', async () => {
    const assignTeacher = jest.fn().mockResolvedValue({ id: 'assignment-1' });
    const assignStudent = jest.fn().mockResolvedValue({ id: 'enrollment-1' });
    const removeStudent = jest.fn().mockResolvedValue({ id: 'enrollment-1' });
    const controller = new AcademicDataController({ assignTeacher, assignStudent, removeStudent } as unknown as AcademicDataService);

    await expect(controller.assignTeacher('class-1', { userId: 'teacher-1' }, UserRole.TEACHER)).rejects.toBeInstanceOf(ForbiddenException);
    await expect(controller.assignStudent('class-1', { userId: 'student-1' }, UserRole.TEACHER, 'teacher-1')).rejects.toBeInstanceOf(ForbiddenException);
    await expect(controller.removeStudent('class-1', 'student-1', UserRole.TEACHER, 'teacher-1')).rejects.toBeInstanceOf(ForbiddenException);
    expect(assignTeacher).not.toHaveBeenCalled();
    expect(assignStudent).not.toHaveBeenCalled();
    expect(removeStudent).not.toHaveBeenCalled();

    await expect(controller.assignTeacher('class-1', { userId: 'teacher-1' }, UserRole.ADMIN)).resolves.toMatchObject({ data: { id: 'assignment-1' } });
    await expect(controller.assignStudent('class-1', { userId: 'student-1' }, UserRole.ADMIN, 'admin-1')).resolves.toMatchObject({ data: { id: 'enrollment-1' } });
  });
});
