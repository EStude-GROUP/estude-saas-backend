import { AcademicDataService } from '../academic-data/application/services/academic-data.service';
import { S3StorageService } from '../academic-data/infrastructure/s3-storage.service';
import { PrismaService } from '../../database/prisma.service';

describe('CLASS_ROSTER CourseEnrollment synchronization', () => {
  const previousPrepared = process.env.COURSE_OFFERING_DB_PREPARED;
  beforeAll(() => { process.env.COURSE_OFFERING_DB_PREPARED = 'true'; });
  afterAll(() => {
    if (previousPrepared === undefined) delete process.env.COURSE_OFFERING_DB_PREPARED;
    else process.env.COURSE_OFFERING_DB_PREPARED = previousPrepared;
  });
  function setup() {
    const db = {
      $transaction: jest.fn(),
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: 'class', academicYearId: 'year' }),
        update: jest.fn().mockResolvedValue({ id: 'class' }) },
      user: { findFirst: jest.fn().mockResolvedValue({ id: 'student' }) },
      classStudentEnrollment: {
        findFirst: jest.fn().mockResolvedValue(null),
        findUnique: jest.fn().mockResolvedValue(null),
        create: jest.fn().mockResolvedValue({ id: 'class-enrollment', classId: 'class', studentId: 'student' }),
        update: jest.fn().mockResolvedValue({ id: 'class-enrollment', classId: 'class', studentId: 'student' }),
      },
      courseOffering: {
        findMany: jest.fn().mockResolvedValue([{ id: 'course', enrollmentMode: 'CLASS_ROSTER', status: 'OPEN' }]),
        update: jest.fn().mockResolvedValue({ id: 'course' }),
      },
      courseEnrollment: {
        findFirst: jest.fn().mockResolvedValue(null),
        create: jest.fn().mockResolvedValue({ id: 'course-enrollment' }),
        update: jest.fn().mockResolvedValue({ id: 'course-enrollment', status: 'WITHDRAWN' }),
      },
      courseOfferingAudit: { create: jest.fn().mockResolvedValue({ id: 'audit' }) },
    };
    db.$transaction.mockImplementation(async (work: (client: unknown) => Promise<unknown>) => work(db));
    return { db, service: new AcademicDataService(db as unknown as PrismaService, {} as S3StorageService) };
  }

  it('enrolls a newly joined class student from the join time into each OPEN CLASS_ROSTER course', async () => {
    const { db, service } = setup();
    await service.assignStudent('class', { userId: 'student' }, 'admin');
    expect(db.courseOffering.findMany).toHaveBeenCalledWith({ where: {
      primaryClassId: 'class', status: 'OPEN', enrollmentMode: 'CLASS_ROSTER',
    } });
    const enrollCall = db.courseEnrollment.create.mock.calls[0] as unknown as [{ data: Record<string, unknown> }];
    expect(enrollCall[0].data).toMatchObject({
      courseOfferingId: 'course', studentId: 'student', status: 'ACTIVE',
      sourceClassEnrollmentId: 'class-enrollment', enrollmentSource: 'CLASS_ROSTER',
    });
  });

  it('withdraws active Course enrollment when the student leaves the class, preserving the row', async () => {
    const { db, service } = setup();
    db.classStudentEnrollment.findUnique.mockResolvedValue({ id: 'class-enrollment' });
    db.courseEnrollment.findFirst.mockResolvedValue({ id: 'course-enrollment' });
    await service.removeStudent('class', 'student', 'admin');
    const withdrawCall = db.courseEnrollment.update.mock.calls[0] as unknown as [{
      where: { id: string }; data: Record<string, unknown>;
    }];
    expect(withdrawCall[0].where.id).toBe('course-enrollment');
    expect(withdrawCall[0].data).toMatchObject({ status: 'WITHDRAWN', withdrawnById: 'admin' });
    const auditCall = db.courseOfferingAudit.create.mock.calls[0] as unknown as [{
      data: Record<string, unknown>;
    }];
    expect(auditCall[0].data.action).toBe('STUDENT_WITHDRAWN_FROM_CLASS');
  });
});
