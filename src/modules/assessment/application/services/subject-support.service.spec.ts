/* eslint-disable @typescript-eslint/no-unsafe-assignment -- Jest asymmetric matchers intentionally use any. */
import { BadRequestException, ConflictException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { SubjectSupportService } from './subject-support.service';
import { PrismaService } from '../../../../database/prisma.service';
import { AssessmentService } from './assessment.service';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';

const report = {
  classId: 'class',
  className: '12A',
  subjectId: 'history',
  subjectName: 'Lịch sử',
  version: 'v1',
  riskSummary: {
    basis: 'EXAM_RESULTS_ONLY',
    atRiskStudentCount: 1,
    evaluatedStudentCount: 1,
    atRiskPercentage: 100,
  },
  materialContext: { available: false, readyMaterialCount: 0 },
  students: [
    {
      id: 'student',
      fullName: 'An',
      studentCode: 'HS01',
      needsFollowUp: true,
      reasons: ['Hai bài gần nhất dưới 50%.'],
      gaps: [{ examTitle: 'Bài 1', questionNumber: 1, content: 'Hội nghị Ianta' }],
    },
  ],
};
const sender = { id: 'teacher', accountName: 'gv' } as AuthenticatedUser;
const dto = {
  studentId: 'student',
  audience: 'PARENTS' as const,
  version: 'v1',
  message: 'Ôn lại hội nghị Ianta.',
};
function setup() {
  const create = jest.fn().mockResolvedValue({ id: 'notification' });
  const parents = jest
    .fn()
    .mockResolvedValue([
      { parentId: 'parent-a' },
      { parentId: 'parent-a' },
      { parentId: 'parent-b' },
    ]);
  const assignment = jest.fn().mockResolvedValue({ id: 'assignment' });
  const service = new SubjectSupportService(
    {
      subjectTeacherAssignment: { findFirst: assignment },
      parentStudentLink: { findMany: parents },
      notification: { create },
      user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Giáo viên' }) },
    } as unknown as PrismaService,
    {} as AssessmentService,
  );
  jest
    .spyOn(service, 'report')
    .mockResolvedValue(report as unknown as Awaited<ReturnType<SubjectSupportService['report']>>);
  return { service, create, parents, assignment };
}
describe('Subject support notifications', () => {
  it('summarizes only the teacher’s assigned class and subject scopes', async () => {
    const assignments = [
      {
        classId: 'class-a',
        subjectId: 'history',
        schoolClass: { id: 'class-a', code: 'A', name: 'Lớp A' },
        subject: { id: 'history', code: 'HIS', name: 'History', vietnameseName: 'Lịch sử' },
      },
      {
        classId: 'class-b',
        subjectId: 'history',
        schoolClass: { id: 'class-b', code: 'B', name: 'Lớp B' },
        subject: { id: 'history', code: 'HIS', name: 'History', vietnameseName: 'Lịch sử' },
      },
    ];
    const service = new SubjectSupportService(
      {
        subjectTeacherAssignment: { findMany: jest.fn().mockResolvedValue(assignments) },
        exam: {
          findMany: jest
            .fn()
            .mockResolvedValue([{ id: 'exam-a', classId: 'class-a', subjectId: 'history' }]),
        },
        classStudentEnrollment: {
          findMany: jest
            .fn()
            .mockResolvedValue([
              { classId: 'class-a' },
              { classId: 'class-a' },
              { classId: 'class-b' },
            ]),
        },
      } as unknown as PrismaService,
      {} as AssessmentService,
    );
    const reportSpy = jest.spyOn(service, 'report').mockResolvedValue({
      ...report,
      generatedAt: new Date(),
      examCount: 2,
      students: [
        { ...report.students[0], level: 'HIGH' },
        { ...report.students[0], id: 'second', level: 'STABLE' },
      ],
      riskSummary: {
        basis: 'EXAM_RESULTS_ONLY',
        atRiskStudentCount: 1,
        evaluatedStudentCount: 2,
        atRiskPercentage: 50,
      },
      materialContext: { available: true, readyMaterialCount: 1 },
      policy: '',
    } as unknown as Awaited<ReturnType<SubjectSupportService['report']>>);

    const result = await service.overview('teacher');

    expect(result.scopes).toHaveLength(2);
    expect(result.scopes[0]).toMatchObject({
      classId: 'class-a',
      anchorExamId: 'exam-a',
      levelCounts: { HIGH: 1, WATCH: 0, STABLE: 1, INSUFFICIENT: 0 },
    });
    expect(result.scopes[1]).toMatchObject({
      classId: 'class-b',
      anchorExamId: null,
      riskSummary: null,
    });
    expect(result.totals).toMatchObject({
      classCount: 2,
      studentCount: 3,
      atRiskStudentCount: 1,
      evaluatedStudentCount: 2,
    });
    expect(reportSpy).toHaveBeenCalledTimes(1);
  });

  it('limits overview reports to exams overlapping the selected date range', async () => {
    const assignments = ['class-a', 'class-b'].map((classId) => ({
      classId,
      subjectId: 'history',
      schoolClass: { id: classId, code: classId, name: classId },
      subject: { id: 'history', code: 'HIS', name: 'History', vietnameseName: 'Lịch sử' },
    }));
    const service = new SubjectSupportService(
      {
        subjectTeacherAssignment: { findMany: jest.fn().mockResolvedValue(assignments) },
        exam: {
          findMany: jest.fn().mockResolvedValue([
            {
              id: 'september-exam',
              classId: 'class-a',
              subjectId: 'history',
              settings: { startsAt: '2026-09-10T01:00:00.000Z', endsAt: '2026-09-10T02:00:00.000Z' },
            },
            {
              id: 'august-exam',
              classId: 'class-b',
              subjectId: 'history',
              settings: { startsAt: '2026-08-10T01:00:00.000Z', endsAt: '2026-08-10T02:00:00.000Z' },
            },
          ]),
        },
        classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([]) },
      } as unknown as PrismaService,
      {} as AssessmentService,
    );
    const reportSpy = jest.spyOn(service, 'report').mockResolvedValue({
      ...report,
      generatedAt: new Date(),
      examCount: 1,
      students: [],
      policy: '',
    } as unknown as Awaited<ReturnType<SubjectSupportService['report']>>);

    const result = await service.overview('teacher', false, '2026-09-01', '2026-09-30');

    expect(result.scopes).toHaveLength(1);
    expect(result.scopes[0].classId).toBe('class-a');
    expect(reportSpy).toHaveBeenCalledWith(
      'september-exam',
      'teacher',
      false,
      expect.objectContaining({ from: expect.any(Date), to: expect.any(Date) }),
    );
  });

  it('rejects an inverted overview date range before querying data', async () => {
    const service = new SubjectSupportService({} as PrismaService, {} as AssessmentService);
    await expect(
      service.overview('teacher', false, '2026-09-30', '2026-09-01'),
    ).rejects.toBeInstanceOf(BadRequestException);
  });

  it('keeps the other classes visible when one subject report fails', async () => {
    const assignments = ['class-a', 'class-b'].map((classId) => ({
      classId,
      subjectId: 'history',
      schoolClass: { id: classId, code: classId, name: classId },
      subject: { id: 'history', code: 'HIS', name: 'History', vietnameseName: 'Lịch sử' },
    }));
    const service = new SubjectSupportService(
      {
        subjectTeacherAssignment: { findMany: jest.fn().mockResolvedValue(assignments) },
        exam: {
          findMany: jest
            .fn()
            .mockResolvedValue(
              assignments.map((item) => ({
                id: `exam-${item.classId}`,
                classId: item.classId,
                subjectId: item.subjectId,
              })),
            ),
        },
        classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([]) },
      } as unknown as PrismaService,
      {} as AssessmentService,
    );
    jest
      .spyOn(service, 'report')
      .mockRejectedValueOnce(new Error('Report unavailable'))
      .mockResolvedValueOnce({
        ...report,
        generatedAt: new Date(),
        examCount: 1,
        students: [],
        policy: '',
      } as unknown as Awaited<ReturnType<SubjectSupportService['report']>>);

    const result = await service.overview('teacher');

    expect(result.scopes).toHaveLength(2);
    expect(result.scopes[0].error).toContain('Chưa thể đánh giá');
    expect(result.scopes[1].riskSummary?.atRiskStudentCount).toBe(1);
  });

  it('serves a valid durable cache without rebuilding every exam report', async () => {
    const assertTeacherExam = jest.fn().mockResolvedValue(undefined);
    const getClassReport = jest.fn();
    const expiresAt = new Date(Date.now() + 60_000);
    const service = new SubjectSupportService(
      {
        exam: {
          findUniqueOrThrow: jest.fn().mockResolvedValue({
            id: 'anchor',
            teacherId: 'teacher',
            classId: 'class',
            className: '12A',
            subjectId: 'history',
            subjectName: 'Lịch sử',
            kind: 'ASSIGNED',
          }),
        },
        subjectSupportReportCache: {
          findUnique: jest.fn().mockResolvedValue({
            report: {
              ...report,
              generatedAt: '2026-09-23T08:00:00.000Z',
              examCount: 3,
              policy: 'policy',
            },
            expiresAt,
          }),
        },
      } as unknown as PrismaService,
      { assertTeacherExam, getClassReport } as unknown as AssessmentService,
    );

    const result = await service.report('anchor', 'teacher');

    expect(result.cache).toEqual({ source: 'CACHE', stale: false, expiresAt });
    expect(result.examCount).toBe(3);
    expect(getClassReport).not.toHaveBeenCalled();
  });

  it('periodically scans due cache scopes and stops its timer on shutdown', async () => {
    jest.useFakeTimers();
    const findMany = jest.fn().mockResolvedValue([]);
    const service = new SubjectSupportService(
      {
        subjectSupportReportCache: { findMany },
      } as unknown as PrismaService,
      {} as AssessmentService,
    );
    try {
      service.onModuleInit();
      await Promise.resolve();
      await Promise.resolve();
      expect(findMany).toHaveBeenCalledTimes(1);

      jest.advanceTimersByTime(60_000);
      await Promise.resolve();
      await Promise.resolve();
      expect(findMany).toHaveBeenCalledTimes(2);

      service.onModuleDestroy();
      jest.advanceTimersByTime(60_000);
      expect(findMany).toHaveBeenCalledTimes(2);
    } finally {
      service.onModuleDestroy();
      jest.useRealTimers();
    }
  });

  it('scopes longitudinal evidence to owned exams of the same class and subject and ignores future exams', async () => {
    const assertTeacherExam = jest.fn().mockResolvedValue(undefined);
    const findMany = jest.fn().mockResolvedValue([
      {
        id: 'opened',
        title: 'Bài đã mở',
        settings: { startsAt: '2020-01-01', endsAt: '2020-02-01' },
      },
      {
        id: 'future',
        title: 'Bài tương lai',
        settings: { startsAt: '2999-01-01', endsAt: '2999-02-01' },
      },
    ]);
    const getClassReport = jest.fn().mockResolvedValue({ students: [], questionPerformance: [] });
    const cacheUpsert = jest.fn().mockResolvedValue({ id: 'cache' });
    const service = new SubjectSupportService(
      {
        exam: {
          findUniqueOrThrow: jest.fn().mockResolvedValue({
            id: 'anchor',
            teacherId: 'teacher',
            classId: 'class',
            className: '12A',
            subjectId: 'history',
            subjectName: 'Lịch sử',
            kind: 'ASSIGNED',
          }),
          findMany,
        },
        classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([]) },
        classTopic: { findMany: jest.fn().mockResolvedValue([]) },
        learningMaterial: { findMany: jest.fn().mockResolvedValue([{
          id: 'subject-document', teacherId: 'teacher', subjectId: 'history',
          originalName: 'Lịch sử.pdf', mimeType: 'application/pdf',
          purpose: 'COURSE_MATERIAL', status: 'READY', deletedAt: null,
        }]) },
        parentStudentLink: { findMany: jest.fn().mockResolvedValue([]) },
        subjectSupportReportCache: {
          findUnique: jest.fn().mockResolvedValue(null),
          upsert: cacheUpsert,
        },
      } as unknown as PrismaService,
      { assertTeacherExam, getClassReport } as unknown as AssessmentService,
    );
    const result = await service.report('anchor', 'teacher');
    expect(assertTeacherExam).toHaveBeenCalledWith('anchor', 'teacher');
    expect(findMany).toHaveBeenCalledWith(
      expect.objectContaining({
        where: expect.objectContaining({
          teacherId: 'teacher',
          subjectId: 'history',
          classId: 'class',
          published: true,
        }),
      }),
    );
    expect(getClassReport).toHaveBeenCalledTimes(1);
    expect(getClassReport).toHaveBeenCalledWith('opened', 'teacher');
    expect(result.examCount).toBe(1);
    expect(result.materialContext).toEqual({ available: true, readyMaterialCount: 1 });
    expect(result.cache?.source).toBe('COMPUTED');
    expect(cacheUpsert).toHaveBeenCalledTimes(1);
  });
  it('sends only to linked parents, with atomic recipients and source evidence', async () => {
    const { service, create, parents } = setup();
    const result = await service.sendAlert('exam', sender, dto);
    expect(parents).toHaveBeenCalledWith(
      expect.objectContaining({
        where: expect.objectContaining({
          studentId: 'student',
          status: 'ACTIVE',
          parent: expect.objectContaining({ role: 'PARENT', status: 'ACTIVE' }),
        }),
      }),
    );
    expect(create).toHaveBeenCalledWith({
      data: expect.objectContaining({
        kind: 'CLASS_PARENTS',
        targetRole: 'PARENT',
        studentId: 'student',
        actionUrl: '/parent/dashboard/student#learning-alerts',
        recipients: { create: [{ userId: 'parent-a' }, { userId: 'parent-b' }] },
        message: expect.stringContaining('Bài 1 — Câu 1: Hội nghị Ianta'),
      }),
    });
    expect(result.recipientCount).toBe(2);
  });
  it('refuses stale evidence, unknown students, and unlinked parents', async () => {
    const { service, create, parents } = setup();
    await expect(
      service.sendAlert('exam', sender, { ...dto, version: 'old' }),
    ).rejects.toBeInstanceOf(ConflictException);
    await expect(service.sendAlert('exam', sender, { ...dto, studentId: 'other' })).rejects.toThrow(
      'không còn trong lớp',
    );
    parents.mockResolvedValue([]);
    await expect(service.sendAlert('exam', sender, dto)).rejects.toBeInstanceOf(
      BadRequestException,
    );
    expect(create).not.toHaveBeenCalled();
  });
  it('does not duplicate the same reviewed alert on retry', async () => {
    const { service, create } = setup();
    await service.sendAlert('exam', sender, dto);
    create.mockRejectedValueOnce(
      new Prisma.PrismaClientKnownRequestError('duplicate', {
        code: 'P2002',
        clientVersion: 'test',
      }),
    );
    const second = await service.sendAlert('exam', sender, dto);
    expect(second.alreadySent).toBe(true);
    const calls = create.mock.calls as unknown as Array<[{ data: { id: string } }]>;
    expect(calls[0][0].data.id).toBe(calls[1][0].data.id);
  });
  it('sends student reminders only to that student', async () => {
    const { service, create, parents } = setup();
    await service.sendAlert('exam', sender, { ...dto, audience: 'STUDENT' });
    expect(parents).not.toHaveBeenCalled();
    expect(create).toHaveBeenCalledWith({
      data: expect.objectContaining({
        recipients: { create: [{ userId: 'student' }] },
        kind: 'CLASS_STUDENTS',
      }),
    });
  });
  it('does not send when ownership validation fails', async () => {
    const { service, create } = setup();
    jest.spyOn(service, 'report').mockRejectedValueOnce(new Error('Không có quyền'));
    await expect(service.sendAlert('exam', sender, dto)).rejects.toThrow('Không có quyền');
    expect(create).not.toHaveBeenCalled();
  });
  it('requires the current teaching assignment before contacting families', async () => {
    const { service, create, assignment } = setup();
    assignment.mockResolvedValue(null);
    await expect(service.sendAlert('exam', sender, dto)).rejects.toThrow(
      'không còn được phân công',
    );
    expect(create).not.toHaveBeenCalled();
  });
});
