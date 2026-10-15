import { ForbiddenException, ConflictException, BadRequestException } from '@nestjs/common';
import { CourseEnrollmentMode, CourseOfferingStatus, CourseTeacherRole } from '@prisma/client';
import { UserRole } from '../../common/enums/user-role.enum';
import { UserStatus } from '../../common/enums/user-status.enum';
import { AuthenticatedUser } from '../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../database/prisma.service';
import { CourseService } from './course.service';

const id = (digit: string) => digit.repeat(24);
const admin = { id: id('a'), role: UserRole.ADMIN, status: UserStatus.ACTIVE } as AuthenticatedUser;
const teacher = { id: id('b'), role: UserRole.TEACHER, status: UserStatus.ACTIVE } as AuthenticatedUser;

function database() {
  const db = {
    $transaction: jest.fn(),
    academicYear: { findFirst: jest.fn() },
    term: { findFirst: jest.fn() },
    schoolClass: { findFirst: jest.fn(), update: jest.fn() },
    subject: { findFirst: jest.fn() },
    user: { findFirst: jest.fn() },
    courseOffering: { findUnique: jest.fn(), findMany: jest.fn(), create: jest.fn(), update: jest.fn() },
    courseOfferingAudit: { create: jest.fn() },
    courseTeacherAssignment: { findFirst: jest.fn(), findMany: jest.fn(), create: jest.fn(), update: jest.fn() },
    courseEnrollment: { findFirst: jest.fn(), findMany: jest.fn(), create: jest.fn(), createMany: jest.fn(), update: jest.fn() },
    classStudentEnrollment: { findFirst: jest.fn(), findMany: jest.fn() },
  };
  db.$transaction.mockImplementation(async (run: (client: unknown) => Promise<unknown>) => run(db));
  return db;
}

describe('CourseService business boundaries', () => {
  const previousPrepared = process.env.COURSE_OFFERING_DB_PREPARED;
  beforeAll(() => { process.env.COURSE_OFFERING_DB_PREPARED = 'true'; });
  afterAll(() => {
    if (previousPrepared === undefined) delete process.env.COURSE_OFFERING_DB_PREPARED;
    else process.env.COURSE_OFFERING_DB_PREPARED = previousPrepared;
  });

  it('defaults to refusing writes before the database is prepared', async () => {
    process.env.COURSE_OFFERING_DB_PREPARED = 'false';
    try {
      const db = database();
      const service = new CourseService(db as unknown as PrismaService);
      const operations = [
        () => service.create(admin, { termId: id('1'), primaryClassId: id('2'),
          subjectId: id('3'), enrollmentMode: CourseEnrollmentMode.MANUAL }),
        () => service.update(admin, id('4'), { displayNameOverride: 'Course' }),
        () => service.assignTeacher(admin, id('4'), { teacherId: id('5'), role: CourseTeacherRole.PRIMARY_TEACHER }),
        () => service.replacePrimary(admin, id('4'), id('5')),
        () => service.endTeacher(admin, id('4'), id('5')),
        () => service.enroll(admin, id('4'), { studentId: id('6') }),
        () => service.withdraw(admin, id('4'), id('6')),
        () => service.transition(admin, id('4'), CourseOfferingStatus.OPEN),
      ];
      for (const operation of operations) await expect(operation()).rejects.toBeInstanceOf(ConflictException);
      expect(db.$transaction).not.toHaveBeenCalled();
      expect(db.term.findFirst).not.toHaveBeenCalled();
    } finally {
      process.env.COURSE_OFFERING_DB_PREPARED = 'true';
    }
  });
  it('only Admin may create a CourseOffering', async () => {
    const db = database();
    const service = new CourseService(db as unknown as PrismaService);
    await expect(service.create(teacher, { termId: id('1'), primaryClassId: id('2'),
      subjectId: id('3'), enrollmentMode: CourseEnrollmentMode.MANUAL }))
      .rejects.toBeInstanceOf(ForbiddenException);
    expect(db.courseOffering.create).not.toHaveBeenCalled();
  });

  it('creates only DRAFT with year derived from the matching Class and Term', async () => {
    const db = database();
    db.term.findFirst.mockResolvedValue({ id: id('1'), academicYearId: id('4'), status: 'UPCOMING' });
    db.schoolClass.findFirst.mockResolvedValue({ id: id('2'), academicYearId: id('4') });
    db.subject.findFirst.mockResolvedValue({ id: id('3') });
    db.academicYear.findFirst.mockResolvedValue({ id: id('4'), status: 'UPCOMING' });
    db.courseOffering.findUnique.mockResolvedValue(null);
    db.courseOffering.create.mockImplementation(({ data }: { data: unknown }) => Promise.resolve(data));
    const service = new CourseService(db as unknown as PrismaService);
    const result = await service.create(admin, { termId: id('1'), primaryClassId: id('2'),
      subjectId: id('3'), enrollmentMode: CourseEnrollmentMode.CLASS_ROSTER });
    expect(result).toMatchObject({ academicYearId: id('4'), status: CourseOfferingStatus.DRAFT,
      sectionKey: 'MAIN', createdById: admin.id });
    expect(db.courseOfferingAudit.create).toHaveBeenCalledTimes(1);
  });

  it('does not OPEN during an UPCOMING Term', async () => {
    const db = database();
    db.courseOffering.findUnique.mockResolvedValue({ id: id('5'), status: 'DRAFT',
      termId: id('1'), primaryClassId: id('2'), subjectId: id('3') });
    db.term.findFirst.mockResolvedValue({ id: id('1'), academicYearId: id('4'), status: 'UPCOMING' });
    db.schoolClass.findFirst.mockResolvedValue({ id: id('2'), academicYearId: id('4') });
    db.subject.findFirst.mockResolvedValue({ id: id('3') });
    db.academicYear.findFirst.mockResolvedValue({ id: id('4'), status: 'ACTIVE' });
    const service = new CourseService(db as unknown as PrismaService);
    await expect(service.transition(admin, id('5'), CourseOfferingStatus.OPEN))
      .rejects.toBeInstanceOf(ConflictException);
    expect(db.courseEnrollment.createMany).not.toHaveBeenCalled();
  });

  it('MANUAL enrollment rejects a student outside its primary Class', async () => {
    const db = database();
    db.courseOffering.findUnique.mockResolvedValue({ id: id('5'), status: 'DRAFT',
      primaryClassId: id('2'), enrollmentMode: CourseEnrollmentMode.MANUAL });
    db.classStudentEnrollment.findFirst.mockResolvedValue(null);
    const service = new CourseService(db as unknown as PrismaService);
    await expect(service.enroll(admin, id('5'), { studentId: id('6') }))
      .rejects.toBeInstanceOf(BadRequestException);
    expect(db.courseEnrollment.create).not.toHaveBeenCalled();
  });

  it('cannot assign a second active primary teacher through ordinary assignment', async () => {
    const db = database();
    db.courseOffering.findUnique.mockResolvedValue({ id: id('5'), status: 'OPEN' });
    db.user.findFirst.mockResolvedValue({ id: id('7') });
    db.courseTeacherAssignment.findMany.mockResolvedValue([{ teacherId: id('8'), role: CourseTeacherRole.PRIMARY_TEACHER }]);
    const service = new CourseService(db as unknown as PrismaService);
    await expect(service.assignTeacher(admin, id('5'), { teacherId: id('7'),
      role: CourseTeacherRole.PRIMARY_TEACHER })).rejects.toBeInstanceOf(ConflictException);
    expect(db.courseTeacherAssignment.create).not.toHaveBeenCalled();
  });
});
