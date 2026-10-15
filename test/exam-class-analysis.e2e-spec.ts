import { PrismaClient } from '@prisma/client';
import { randomBytes } from 'node:crypto';
import { PrismaService } from '../src/database/prisma.service';
import { AssessmentService } from '../src/modules/assessment/application/services/assessment.service';
import {
  ClassReportAiInput,
  ClassReportAiService,
} from '../src/modules/assessment/application/services/class-report-ai.service';
import { ExamClassAnalysisService } from '../src/modules/assessment/application/services/exam-class-analysis.service';
import { SubjectSupportService } from '../src/modules/assessment/application/services/subject-support.service';
import { EngagementService } from '../src/modules/engagement/application/services/engagement.service';
import { AuthenticatedUser } from '../src/common/interfaces/authenticated-user.interface';

// Real MongoDB atomic operations, in a separate disposable database. No real exams or AI calls.
const databaseName = `estude_analysis_test_${randomBytes(8).toString('hex')}`;
const url = new URL(process.env.DATABASE_URL!);
url.pathname = `/${databaseName}`;
const prisma = new PrismaClient({ datasources: { db: { url: url.toString() } } });
const teacherId = randomBytes(12).toString('hex');
const input: ClassReportAiInput = {
  exam: { title: 'Kiểm tra', className: '12A', subjectName: 'Toán', totalPoints: 10 },
  policy: { supportThresholdPercent: 60 },
  summary: {
    enrolledStudentCount: 8,
    uniqueAttemptedStudentCount: 1,
    totalAttemptCount: 1,
    notStartedCount: 7,
    inProgressStudentCount: 0,
    submittedStudentCount: 1,
    averagePercentage: 20,
    medianPercentage: 20,
    averageDurationSeconds: 90,
  },
  supportStudentCount: 1,
  scoreDistribution: [],
  topics: [],
  questions: [],
};
const result = { generatedAt: new Date(), source: 'AI', model: 'test', headline: 'Báo cáo đã lưu' };
const prepare = jest.fn();
const authorize = jest.fn();
const analyze = jest.fn();
const service = () =>
  new ExamClassAnalysisService(
    prisma as PrismaService,
    {
      prepareClassReportAnalysis: prepare,
      assertTeacherExam: authorize,
    } as unknown as AssessmentService,
    { analyze } as unknown as ClassReportAiService,
  );

describe('Durable exam AI reports (isolated MongoDB)', () => {
  it('delivers a reviewed warning only to linked parents and deduplicates it in the real notification store', async () => {
    const studentId = randomBytes(12).toString('hex');
    const parentId = randomBytes(12).toString('hex');
    const otherParentId = randomBytes(12).toString('hex');
    const classId = randomBytes(12).toString('hex');
    const subjectId = randomBytes(12).toString('hex');
    const examId = randomBytes(12).toString('hex');
    const support = new SubjectSupportService(
      {
        notification: prisma.notification,
        subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ id: 'assignment' }) },
        parentStudentLink: { findMany: jest.fn().mockResolvedValue([{ parentId }]) },
        user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Giáo viên thử nghiệm' }) },
      } as unknown as PrismaService,
      {} as AssessmentService,
    );
    jest.spyOn(support, 'report').mockResolvedValue({
      classId,
      subjectId,
      className: '12A',
      subjectName: 'Lịch sử',
      version: 'snapshot-v1',
      students: [
        {
          id: studentId,
          fullName: 'Học sinh thử nghiệm',
          studentCode: 'TEST',
          needsFollowUp: true,
          reasons: ['Hai bài dưới 50%.'],
          gaps: [],
        },
      ],
    } as unknown as Awaited<ReturnType<SubjectSupportService['report']>>);
    const sender = { id: teacherId, accountName: 'test' } as AuthenticatedUser;
    const request = {
      studentId,
      audience: 'PARENTS' as const,
      version: 'snapshot-v1',
      message: 'Gia đình hỗ trợ ôn lại Hội nghị Ianta.',
    };
    const first = await support.sendAlert(examId, sender, request);
    const retry = await support.sendAlert(examId, sender, request);
    expect(retry.alreadySent).toBe(true);
    expect(first.id).toBe(retry.id);
    expect(await prisma.notificationRecipient.count({ where: { notificationId: first.id } })).toBe(
      1,
    );
    const engagement = new EngagementService(prisma as PrismaService);
    expect(await engagement.listMine(parentId)).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          id: first.id,
          actionUrl: '/parent#learning-alerts',
          message: expect.stringContaining('Hội nghị Ianta'),
        }),
      ]),
    );
    expect(await engagement.listMine(otherParentId)).toEqual([]);
  });
  beforeAll(async () => {
    await prisma.$connect();
  });
  beforeEach(async () => {
    await prisma.examClassAnalysis.deleteMany({});
    prepare.mockReset().mockResolvedValue({ input, version: 'v1', canAnalyze: true });
    authorize.mockReset().mockResolvedValue(undefined);
    analyze.mockReset().mockResolvedValue(result);
  });
  afterAll(async () => {
    if (!databaseName.startsWith('estude_analysis_test_') || url.pathname !== `/${databaseName}`)
      throw new Error('Unsafe test cleanup target');
    await prisma.$runCommandRaw({ dropDatabase: 1 });
    await prisma.$disconnect();
  });

  it('deduplicates simultaneous requests and workers, and reuses the result across service instances', async () => {
    const examId = randomBytes(12).toString('hex');
    const [first, second] = await Promise.all([
      service().request(examId, teacherId),
      service().request(examId, teacherId),
    ]);
    expect(first.status).toBe('QUEUED');
    expect(second.status).toBe('QUEUED');
    expect(await prisma.examClassAnalysis.count()).toBe(1);
    await Promise.all([service().processNext(), service().processNext()]);
    expect(analyze).toHaveBeenCalledTimes(1);
    expect(await service().getStatus(examId, teacherId)).toMatchObject({
      status: 'READY',
      hasNewData: false,
      analysis: { headline: result.headline },
    });
    await service().request(examId, teacherId);
    await service().processNext();
    expect(analyze).toHaveBeenCalledTimes(1);
  });

  it('flags new data and preserves the old report when an update fails', async () => {
    const examId = randomBytes(12).toString('hex');
    await service().request(examId, teacherId);
    await service().processNext();
    prepare.mockResolvedValue({
      input: { ...input, summary: { ...input.summary, submittedStudentCount: 2 } },
      version: 'v2',
      canAnalyze: true,
    });
    expect(await service().getStatus(examId, teacherId, true)).toMatchObject({
      status: 'READY',
      hasNewData: true,
    });
    analyze.mockRejectedValueOnce(new Error('Provider unavailable'));
    await service().request(examId, teacherId, true);
    expect(await service().getStatus(examId, teacherId)).toMatchObject({
      status: 'QUEUED',
      analysis: { headline: result.headline },
    });
    await service().processNext();
    expect(await service().getStatus(examId, teacherId)).toMatchObject({
      status: 'FAILED',
      hasNewData: true,
      analysis: { headline: result.headline },
      snapshot: { submittedStudentCount: 1 },
    });
    await service().request(examId, teacherId, true);
    await service().processNext();
    expect(await service().getStatus(examId, teacherId)).toMatchObject({
      status: 'READY',
      hasNewData: false,
      snapshot: { submittedStudentCount: 2 },
    });
  });

  it('recovers an expired worker lease and fences off its late result', async () => {
    const examId = randomBytes(12).toString('hex');
    await service().request(examId, teacherId);
    let finishOld!: (value: unknown) => void;
    let started!: () => void;
    const oldStarted = new Promise<void>((resolve) => {
      started = resolve;
    });
    analyze.mockImplementationOnce(() => {
      started();
      return new Promise((resolve) => {
        finishOld = resolve;
      });
    });
    const oldRun = service().processNext();
    await oldStarted;
    await prisma.examClassAnalysis.update({
      where: { id: examId },
      data: { leaseExpiresAt: new Date(0) },
    });
    analyze.mockResolvedValueOnce({ ...result, headline: 'Kết quả worker mới' });
    await service().processNext();
    finishOld({ ...result, headline: 'Kết quả cũ đến muộn' });
    await oldRun;
    expect(await service().getStatus(examId, teacherId)).toMatchObject({
      status: 'READY',
      analysis: { headline: 'Kết quả worker mới' },
    });
  });

  it('rejects unauthorized and empty-data requests before enqueueing', async () => {
    const examId = randomBytes(12).toString('hex');
    prepare.mockRejectedValueOnce(new Error('Not found'));
    await expect(service().request(examId, teacherId)).rejects.toThrow('Not found');
    prepare.mockResolvedValueOnce({ input, version: 'v1', canAnalyze: false });
    await expect(service().request(examId, teacherId)).rejects.toThrow('Cần ít nhất một bài');
    expect(await prisma.examClassAnalysis.count()).toBe(0);
  });

  it('stores a deterministic fallback when the provider cannot return an AI report', async () => {
    const examId = randomBytes(12).toString('hex');
    await service().request(examId, teacherId);
    await service().processNext();
    analyze.mockResolvedValueOnce({ ...result, source: 'FALLBACK' });
    await service().request(examId, teacherId, true);
    await service().processNext();
    expect(await service().getStatus(examId, teacherId)).toMatchObject({
      status: 'READY',
      analysis: { source: 'FALLBACK' },
    });
  });
});
