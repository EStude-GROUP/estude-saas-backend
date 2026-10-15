import { NotFoundException } from '@nestjs/common';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { StudyActivityService } from './study-activity.service';
import { StudyEvidenceService } from './study-evidence.service';
import { GeminiQuestionService } from './gemini-question.service';

const analysis = { id: 'analysis', examId: 'exam', report: { weakAreas: [] } };
const exam = { classId: 'class', subjectId: 'subject', teacherId: 'teacher' };

describe('StudyActivityService', () => {
  afterEach(() => jest.useRealTimers());

  it('never opens a document outside the analysis course materials', async () => {
    const prisma = {
      studyAnalysis: { findFirst: jest.fn().mockResolvedValue(analysis) },
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      classTopic: { findMany: jest.fn().mockResolvedValue([]) },
      learningMaterial: {
        findMany: jest.fn().mockResolvedValue([]),
        findUnique: jest.fn(),
      },
      studyMaterialView: { create: jest.fn() },
    };
    const storage = { createPreviewUrl: jest.fn() };
    const service = new StudyActivityService(
      prisma as unknown as PrismaService,
      storage as unknown as S3StorageService,
      {} as StudyEvidenceService,
      {} as GeminiQuestionService,
    );

    await expect(service.openMaterial('attempt', 'student', 'foreign')).rejects.toBeInstanceOf(NotFoundException);
    expect(prisma.learningMaterial.findUnique).not.toHaveBeenCalled();
    expect(prisma.studyMaterialView.create).not.toHaveBeenCalled();
    expect(storage.createPreviewUrl).not.toHaveBeenCalled();
  });

  it('counts active time but drops long idle gaps', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-09-30T04:00:00.000Z'));
    type UpdateInput = { data: { activeSeconds: { increment: number }; closedAt?: Date; paused: boolean } };
    const updates: UpdateInput[] = [];
    const view = {
      id: 'view',
      lastActiveAt: new Date('2026-09-30T03:59:45.000Z'),
      activeSeconds: 30,
      closedAt: null,
      paused: false,
    };
    const prisma = {
      studyAnalysis: { findFirst: jest.fn().mockResolvedValue(analysis) },
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      studyMaterialView: {
        findFirst: jest.fn().mockResolvedValue(view),
        update: jest.fn().mockImplementation((input: UpdateInput) => {
          updates.push(input);
          return Promise.resolve({
            activeSeconds: view.activeSeconds + input.data.activeSeconds.increment,
            closedAt: input.data.closedAt ?? null,
          });
        }),
      },
    };
    const service = new StudyActivityService(prisma as unknown as PrismaService, {} as S3StorageService, {} as StudyEvidenceService, {} as GeminiQuestionService);

    await service.updateMaterialView('attempt', 'student', 'view', false);
    expect(updates[0].data.activeSeconds.increment).toBe(15);

    view.paused = true;
    await service.updateMaterialView('attempt', 'student', 'view', false, true);
    expect(updates[1].data.activeSeconds.increment).toBe(0);
    expect(updates[1].data.paused).toBe(false);

    view.paused = false;
    view.lastActiveAt = new Date('2026-09-30T03:00:00.000Z');
    await service.updateMaterialView('attempt', 'student', 'view', true);
    expect(updates[2].data.activeSeconds.increment).toBe(0);
    expect(updates[2].data.closedAt).toBeInstanceOf(Date);
  });

  it('combines practice activity and document viewing history for the dashboard', async () => {
    const prisma = {
      studyAnalysis: { findFirst: jest.fn().mockResolvedValue({
        ...analysis,
        report: { weakAreas: [{ sourceReferences: [{ documentName: 'Lịch sử.pdf', page: 3 }] }] },
      }) },
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      studyPracticeSet: { findUnique: jest.fn().mockResolvedValue({ id: 'set' }) },
      studyPracticeAttempt: { findMany: jest.fn().mockResolvedValue([{
        id: 'practice', attemptNumber: 1, status: 'SUBMITTED', startedAt: new Date(), submittedAt: new Date(), correctCount: 2,
        questionSnapshot: [{}, {}, {}], durationSeconds: 120, assistance: 'NO_SYSTEM_HINTS',
      }]) },
      studyMaterialView: { findMany: jest.fn().mockResolvedValue([{
        id: 'view', materialId: 'material', materialName: 'Lịch sử.pdf',
        openedAt: new Date(), closedAt: new Date(), activeSeconds: 90,
      }]) },
      classTopic: { findMany: jest.fn().mockResolvedValue([]) },
      learningMaterial: { findMany: jest.fn().mockResolvedValue([{
        id: 'material', originalName: 'Lịch sử.pdf', mimeType: 'application/pdf',
        teacherId: 'teacher', subjectId: 'subject', status: 'READY',
        purpose: 'COURSE_MATERIAL', deletedAt: null,
      }]) },
    };
    const service = new StudyActivityService(prisma as unknown as PrismaService, {} as S3StorageService, {} as StudyEvidenceService, {} as GeminiQuestionService);

    const dashboard = await service.dashboard('attempt', 'student');
    expect(dashboard.practice).toEqual([expect.objectContaining({ correctCount: 2, totalQuestions: 3 })]);
    expect(dashboard.materialViews).toEqual([expect.objectContaining({ activeSeconds: 90 })]);
    expect(dashboard.materials).toEqual([{ id: 'material', name: 'Lịch sử.pdf', pages: [3] }]);
    expect(prisma.studyPracticeAttempt.findMany).toHaveBeenCalledWith(expect.objectContaining({
      where: { practiceSetId: 'set', studentId: 'student' },
    }));
  });

  it('returns the same AI activity review to the student dashboard', async () => {
    const prisma = {
      studyAnalysis: {
        findFirst: jest.fn().mockResolvedValue({
          id: 'analysis',
          examId: 'exam',
          report: { weakAreas: [] },
          activityReview: null,
        }),
        update: jest.fn().mockResolvedValue({}),
      },
      exam: { findUnique: jest.fn().mockResolvedValue({
        ...exam,
        title: 'Bài Lịch sử',
        subjectName: 'Lịch sử',
        className: '12A',
      }) },
    };
    const gemini = {
      generateStructuredContent: jest.fn().mockResolvedValue({
        data: {
          activity: 'Đã hoàn thành một lượt luyện.',
          trend: 'Chưa đủ dữ liệu xác định xu hướng.',
          nextStep: 'Tiếp tục luyện tập.',
        },
        model: 'gemini-test',
      }),
    };
    const service = new StudyActivityService(
      prisma as unknown as PrismaService,
      {} as S3StorageService,
      {} as StudyEvidenceService,
      gemini as unknown as GeminiQuestionService,
    );
    jest.spyOn(service, 'dashboard').mockResolvedValue({
      practice: [{ id: 'practice', attemptNumber: 1, status: 'SUBMITTED', startedAt: new Date(), submittedAt: new Date(), correctCount: 2, totalQuestions: 3, durationSeconds: 30, assistance: 'NO_SYSTEM_HINTS' }],
      materialViews: [],
      materials: [],
    });

    const result = await service.studentDashboard('attempt', 'student');

    expect(result.activityReview).toMatchObject({
      source: 'AI',
    });
    expect(result.activityReview.comment).toContain('Đề xuất tiếp theo: Tiếp tục luyện tập.');
  });

  it('requires teacher scope and the exact exam, student and attempt before exposing progress', async () => {
    const prisma = {
      studyAnalysis: { findFirst: jest.fn().mockResolvedValue(null) },
    };
    const evidence = { requireTeacherScope: jest.fn().mockResolvedValue(exam) };
    const service = new StudyActivityService(
      prisma as unknown as PrismaService,
      {} as S3StorageService,
      evidence as unknown as StudyEvidenceService,
      {} as GeminiQuestionService,
    );

    await expect(service.teacherDashboard('exam', 'student', 'other-attempt', 'teacher'))
      .rejects.toBeInstanceOf(NotFoundException);
    expect(evidence.requireTeacherScope).toHaveBeenCalledWith('exam', 'student', 'teacher');
    expect(prisma.studyAnalysis.findFirst).toHaveBeenCalledWith({
      where: { attemptId: 'other-attempt', examId: 'exam', studentId: 'student' },
      select: { id: true, report: true, activityReview: true },
    });
  });

  it('shows only analyses from exams owned by the teacher in the same class and subject', async () => {
    const prisma = {
      studyAnalysis: {
        findFirst: jest.fn().mockResolvedValue({ id: 'analysis' }),
        findMany: jest.fn().mockResolvedValue([{
          id: 'analysis', attemptId: 'attempt', examId: 'exam',
          generatedAt: new Date('2026-09-30T04:00:00Z'),
          report: { aiStatus: 'READY', summary: 'Ôn lại mốc thời gian',
            performance: { score: 7, totalPoints: 10, accuracy: 70 }, weakAreas: [{}] },
        }]),
      },
      exam: { findMany: jest.fn().mockResolvedValue([{ id: 'exam', title: 'Bài Lịch sử' }]) },
    };
    const evidence = { requireTeacherScope: jest.fn().mockResolvedValue(exam) };
    const service = new StudyActivityService(
      prisma as unknown as PrismaService,
      {} as S3StorageService,
      evidence as unknown as StudyEvidenceService,
      {} as GeminiQuestionService,
    );
    jest.spyOn(service, 'dashboard').mockResolvedValue({ practice: [], materialViews: [], materials: [] });

    const result = await service.teacherDashboard('exam', 'student', 'attempt', 'teacher');
    expect(result.analysisHistory).toEqual([expect.objectContaining({
      examTitle: 'Bài Lịch sử', score: 7, aiStatus: 'READY', weakAreaCount: 1,
    })]);
    expect(prisma.exam.findMany).toHaveBeenCalledWith({
      where: { teacherId: 'teacher', classId: 'class', subjectId: 'subject' },
      select: { id: true, title: true },
    });
    expect(prisma.studyAnalysis.findMany).toHaveBeenCalledWith({
      where: {
        studentId: 'student', classId: 'class', subjectId: 'subject',
        examId: { in: ['exam'] }, attemptId: { not: null },
      },
      orderBy: { generatedAt: 'desc' },
      take: 50,
    });
  });

  it('stores an AI review when new study activity is available', async () => {
    const update = jest.fn().mockResolvedValue({});
    const prisma = {
      studyAnalysis: {
        findFirst: jest.fn().mockResolvedValue({ id: 'analysis', report: { weakAreas: [] }, activityReview: null }),
        findMany: jest.fn().mockResolvedValue([]),
        update,
      },
      exam: { findMany: jest.fn().mockResolvedValue([{ id: 'exam', title: 'Bài Lịch sử' }]) },
    };
    const evidence = { requireTeacherScope: jest.fn().mockResolvedValue({ ...exam, title: 'Bài Lịch sử', subjectName: 'Lịch sử', className: '12A' }) };
    const gemini = { generateStructuredContent: jest.fn().mockResolvedValue({
      data: {
        activity: 'Học sinh đã bắt đầu ôn tập.',
        trend: 'Chưa đủ dữ liệu xác định xu hướng.',
        nextStep: 'Nên tiếp tục làm bài luyện.',
      },
      model: 'gemini-test',
    }) };
    const service = new StudyActivityService(
      prisma as unknown as PrismaService,
      {} as S3StorageService,
      evidence as unknown as StudyEvidenceService,
      gemini as unknown as GeminiQuestionService,
    );
    jest.spyOn(service, 'dashboard').mockResolvedValue({
      practice: [{ id: 'practice', attemptNumber: 1, status: 'SUBMITTED', startedAt: new Date(), submittedAt: new Date(), correctCount: 2, totalQuestions: 3, durationSeconds: 30, assistance: 'NO_SYSTEM_HINTS' }],
      materialViews: [],
      materials: [],
    });

    const result = await service.teacherDashboard('exam', 'student', 'attempt', 'teacher');
    expect(result.activityReview).toMatchObject({
      source: 'AI',
      comment: 'Hoạt động: Học sinh đã bắt đầu ôn tập.\nXu hướng kết quả: Chưa đủ dữ liệu xác định xu hướng.\nĐề xuất tiếp theo: Nên tiếp tục làm bài luyện.',
    });
    expect(gemini.generateStructuredContent).toHaveBeenCalledTimes(1);
    expect(gemini.generateStructuredContent).toHaveBeenCalledWith(
      expect.objectContaining({ maxOutputTokens: 2_048 }),
    );
    expect(update).toHaveBeenCalledTimes(1);
  });

  it('lets the teacher force a new AI review after a provider failure', async () => {
    const update = jest.fn().mockResolvedValue({});
    const prisma = {
      studyAnalysis: {
        findFirst: jest.fn().mockResolvedValue({
          id: 'analysis',
          report: { weakAreas: [] },
          activityReview: {
            signature: 'cached-error',
            source: 'ERROR',
            comment: null,
            generatedAt: new Date().toISOString(),
            model: null,
          },
        }),
        update,
      },
    };
    const evidence = {
      requireTeacherScope: jest.fn().mockResolvedValue({
        ...exam,
        title: 'Bài Lịch sử',
        subjectName: 'Lịch sử',
        className: '12A',
      }),
    };
    const gemini = {
      generateStructuredContent: jest.fn().mockResolvedValue({
        data: {
          activity: 'Học sinh đã luyện hai lượt.',
          trend: 'Kết quả lượt sau cao hơn lượt trước.',
          nextStep: 'Cần ôn lại mốc thời gian.',
        },
        model: 'gemini-test',
      }),
    };
    const service = new StudyActivityService(
      prisma as unknown as PrismaService,
      {} as S3StorageService,
      evidence as unknown as StudyEvidenceService,
      gemini as unknown as GeminiQuestionService,
    );
    jest.spyOn(service, 'dashboard').mockResolvedValue({
      practice: [{
        id: 'practice',
        attemptNumber: 2,
        status: 'SUBMITTED',
        startedAt: new Date(),
        submittedAt: new Date(),
        correctCount: 2,
        totalQuestions: 3,
        durationSeconds: 30,
        assistance: 'NO_SYSTEM_HINTS',
      }],
      materialViews: [],
      materials: [],
    });

    const result = await service.regenerateTeacherActivityReview(
      'exam',
      'student',
      'attempt',
      'teacher',
    );

    expect(result).toMatchObject({
      source: 'AI',
    });
    expect(result.comment).toContain('Đề xuất tiếp theo: Cần ôn lại mốc thời gian.');
    expect(gemini.generateStructuredContent).toHaveBeenCalledTimes(1);
    expect(update).toHaveBeenCalledTimes(1);
  });

  it('uses spaced verification after the first perfect attempt without hints', async () => {
    const update = jest.fn().mockResolvedValue({});
    const prisma = {
      studyAnalysis: {
        findFirst: jest.fn().mockResolvedValue({
          id: 'analysis',
          report: { weakAreas: [] },
          activityReview: null,
        }),
        findMany: jest.fn().mockResolvedValue([]),
        update,
      },
      exam: { findMany: jest.fn().mockResolvedValue([]) },
    };
    const evidence = {
      requireTeacherScope: jest.fn().mockResolvedValue({
        ...exam,
        title: 'Bài Lịch sử',
        subjectName: 'Lịch sử',
        className: '12A',
      }),
    };
    const gemini = {
      generateStructuredContent: jest.fn().mockResolvedValue({
        data: {
          activity: 'Học sinh đã hoàn thành hai lượt luyện.',
          trend: 'Kết quả tăng từ 1/3 lên 3/3.',
          nextStep: 'Đọc lại toàn bộ tài liệu và làm lại ngay.',
        },
        model: 'gemini-test',
      }),
    };
    const service = new StudyActivityService(
      prisma as unknown as PrismaService,
      {} as S3StorageService,
      evidence as unknown as StudyEvidenceService,
      gemini as unknown as GeminiQuestionService,
    );
    jest.spyOn(service, 'dashboard').mockResolvedValue({
      practice: [
        { id: 'practice-1', attemptNumber: 1, status: 'SUBMITTED', startedAt: new Date(), submittedAt: new Date(), correctCount: 1, totalQuestions: 3, durationSeconds: 30, assistance: 'NO_SYSTEM_HINTS' },
        { id: 'practice-2', attemptNumber: 2, status: 'SUBMITTED', startedAt: new Date(), submittedAt: new Date(), correctCount: 3, totalQuestions: 3, durationSeconds: 30, assistance: 'NO_SYSTEM_HINTS' },
      ],
      materialViews: [],
      materials: [],
    });

    const result = await service.teacherDashboard('exam', 'student', 'attempt', 'teacher');

    expect(result.activityReview.comment).toContain('bài kiểm tra duy trì ngắn sau 1–3 ngày');
    expect(result.activityReview.comment).not.toContain('Đọc lại toàn bộ tài liệu');
  });
});
