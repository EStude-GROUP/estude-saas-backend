import { ConfigService } from '@nestjs/config';
import { PrismaService } from '../../../../database/prisma.service';
import { GeminiQuestionService } from './gemini-question.service';
import { MaterialRagService } from './material-rag.service';
import { StudyAnalysisService } from './study-analysis.service';
import { StudyPracticeAttemptService } from './study-practice-attempt.service';
import { StudyEvidenceService } from './study-evidence.service';

type PerformanceAssessment = {
  scorePercentage: number | null;
  level: 'PENDING' | 'BELOW_AVERAGE' | 'AVERAGE_TO_GOOD' | 'STRONG';
  needsWarning: boolean;
};

type LearningPath = {
  totalDurationMinutes: number;
  steps: Array<{
    order: number;
    topicName: string;
    title: string;
    objective: string;
    activities: string[];
    durationMinutes: number;
  }>;
};

interface StudyAnalysisInternals {
  enrichStoredReport(report: Record<string, unknown>): { performance: PerformanceAssessment };
  buildPerformanceAssessment(score: number | null, totalPoints: number): PerformanceAssessment;
  buildLearningPath(
    weakAreas: Array<{
      id: string;
      topicName: string;
      sourceType: 'COURSE_MATERIAL' | 'EXTERNAL_KNOWLEDGE';
      missedCount: number;
      totalQuestions: number;
      accuracy: number;
      diagnosis: string;
      reviewSummary: string;
      keyPoints: string[];
      sourceReferences: Array<{ documentName: string; page: number }>;
    }>,
    topicPerformance: Array<{
      topicName: string;
      totalQuestions: number;
      correctCount: number;
      missedCount: number;
      pointsEarned: number;
      pointsPossible: number;
      accuracy: number;
    }>,
  ): LearningPath;
}

describe('StudyAnalysisService learning guidance', () => {
  it('prepares document sections and individual practice only from source-matched wrong answers', async () => {
    const exam = { id: 'exam', kind: 'ASSIGNED_EXAM', published: true, teacherId: 'teacher', classId: 'class', subjectId: 'subject',
      subjectName: 'Lịch sử', className: 'Class',
      questions: [{ questionId: 'q1', points: 1, order: 1 }] };
    const secondExam = { ...exam, id: 'exam-2', questions: [{ questionId: 'q2', points: 1, order: 1 }] };
    const staleExam = { ...exam, id: 'exam-stale', questions: [{ questionId: 'q3', points: 1, order: 1 }] };
    const bankQuestions = ['q1', 'q2'].map((id) => ({ id, type: 'SINGLE_CHOICE', topicId: null,
      topicName: '', content: `Câu ${id}`, explanation: 'Giải thích',
      options: [{ id: 'a', label: 'A', text: 'A' }, { id: 'b', label: 'B', text: 'B' }], correctOptionIds: ['a'] }));
    const upsert = jest.fn().mockResolvedValue({});
    const rag = { retrieveContextAcrossMaterials: jest.fn().mockImplementation((_: string, __: string[], query: string) =>
      Promise.resolve(query.includes('q1')
        ? [{ materialId: 'material', documentName: 'Lịch sử.pdf', page: 3, chunkIndex: 1,
            score: 0.9, content: 'Cách mạng tháng Tám\nNội dung lý thuyết có căn cứ.' }]
        : [{ materialId: 'material', documentName: 'Lịch sử.pdf', page: 9, chunkIndex: 5,
            score: 0.2, content: 'Nội dung không liên quan' }])), };
    const gemini = { generateStudySupport: jest.fn().mockImplementation((_: string, areas: Array<{ areaId: string }>) =>
      Promise.resolve({ analysisSummary: 'Cần ôn phần cách mạng.', areas: areas.map((area) => ({
        areaId: area.areaId, diagnosis: 'Sai sự kiện', reviewSummary: 'Ôn diễn biến lịch sử',
        keyPoints: ['Mốc thời gian'], practiceQuestions: [1, 2, 3, 4, 5].map((index) => ({
          content: `Câu luyện mới ${index}`, options: ['A', 'B', 'C', 'D'].map((key) => ({ key, text: key })),
          correctAnswer: 'A', explanation: 'Theo tài liệu nguồn',
        })),
      })) })), };
    const prisma = {
      exam: { findMany: jest.fn().mockResolvedValue([exam, secondExam, staleExam]) },
      examAttempt: { findMany: jest.fn().mockResolvedValue([
        { id: 'attempt', examId: 'exam', questionSnapshot: [], answers: [], status: 'SUBMITTED' },
        { id: 'attempt-2', examId: 'exam-2', questionSnapshot: [], answers: [], status: 'SUBMITTED' },
        { id: 'attempt-stale', examId: 'exam-stale', questionSnapshot: [{ questionId: 'q3', points: 1 }], answers: [], status: 'SUBMITTED' },
      ]) },
      classTopic: { findMany: jest.fn().mockResolvedValue([]) },
      learningMaterial: { findMany: jest.fn().mockResolvedValue([{ id: 'material', teacherId: 'teacher',
        subjectId: 'subject', originalName: 'Lịch sử.pdf', mimeType: 'application/pdf',
        purpose: 'COURSE_MATERIAL', status: 'READY', deletedAt: null }]) },
      learningMaterialChunk: { findMany: jest.fn().mockResolvedValue([]) },
      studyAnalysis: { findUnique: jest.fn().mockResolvedValue(null), upsert },
      studyPracticeSet: { upsert: jest.fn().mockResolvedValue({ id: 'practice-set' }) },
      question: { findMany: jest.fn().mockResolvedValue(bankQuestions) },
    };
    const service = new StudyAnalysisService(prisma as unknown as PrismaService,
      rag as unknown as MaterialRagService, gemini as unknown as GeminiQuestionService,
      { get: jest.fn().mockReturnValue('0.66') } as unknown as ConfigService,
      {} as StudyPracticeAttemptService,
      { requireTeacherScope: jest.fn().mockResolvedValue(exam) } as unknown as StudyEvidenceService);
    const result = await service.prepareMaterialPlan('exam', 'student', 'teacher', 'material');
    expect(result).toMatchObject({ matchedCount: 1, missedCount: 2, sourceExamCount: 2,
      practiceSetId: 'practice-set' });
    const sections = (result as { sections: Array<Record<string, unknown>> }).sections;
    expect(sections).toHaveLength(1);
    expect(sections[0]).toMatchObject({ page: 3, title: 'Mục trang 3', questionIds: ['q1'],
      mistakes: [{ questionId: 'q1', content: 'Câu q1', selectedAnswer: 'Bỏ trống', correctAnswer: 'A. A' }],
      citations: [{ documentName: 'Lịch sử.pdf', page: 3,
        excerpt: 'Cách mạng tháng Tám\nNội dung lý thuyết có căn cứ.' }] });
    expect(gemini.generateStudySupport).toHaveBeenCalledTimes(1);
    expect(prisma.studyPracticeSet.upsert).toHaveBeenCalledWith(expect.objectContaining({
      create: expect.objectContaining({ studentId: 'student', questions: expect.arrayContaining([
        expect.objectContaining({ objectiveId: expect.any(String) as unknown }),
      ]) as unknown }) as unknown,
    }));
  });
  it('reads an existing assigned-exam analysis after attemptId becomes nullable', async () => {
    const record = {
      id: 'old-analysis',
      attemptId: 'attempt',
      examId: 'exam',
      studentId: 'student',
      classId: 'class',
      subjectId: 'subject',
      report: { aiStatus: 'FALLBACK' },
      generatedAt: new Date(),
      updatedAt: new Date(),
    };
    const findFirst = jest.fn().mockResolvedValue(record);
    const exam = {
      id: 'exam',
      kind: 'ASSIGNED_EXAM',
      teacherId: 'teacher',
      classId: 'class',
      subjectId: 'subject',
      className: 'Class',
      subjectName: 'Subject',
      published: true,
      deletedAt: null,
      settings: { showScoreImmediately: true },
    };
    const legacy = new StudyAnalysisService(
      {
        examAttempt: {
          findUnique: jest.fn().mockResolvedValue({
            id: 'attempt',
            examId: 'exam',
            studentId: 'student',
            status: 'SUBMITTED',
          }),
        },
        exam: { findUnique: jest.fn().mockResolvedValue(exam) },
        classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
        classTopic: {
          findMany: jest.fn().mockResolvedValue([
            {
              materials: [
                {
                  id: 'material',
                  teacherId: 'teacher',
                  status: 'READY',
                  deletedAt: null,
                  mimeType: 'application/pdf',
                  originalName: 'course.pdf',
                },
              ],
              materialAssignments: [],
            },
          ]),
        },
        learningMaterial: { findMany: jest.fn().mockResolvedValue([]) },
        studyAnalysis: { findFirst },
        studyPracticeSet: { findUnique: jest.fn().mockResolvedValue(null) },
      } as unknown as PrismaService,
      {} as MaterialRagService,
      {} as GeminiQuestionService,
      {} as ConfigService,
      {} as StudyPracticeAttemptService,
      { captureExam: jest.fn() } as unknown as StudyEvidenceService,
    );
    expect(await legacy.getOrCreate('attempt', 'student')).toMatchObject({
      id: 'old-analysis',
      attemptId: 'attempt',
    });
    expect(await legacy.get('attempt', 'student')).toMatchObject({ id: 'old-analysis' });
    expect(findFirst).toHaveBeenCalledWith({ where: { attemptId: 'attempt' } });
    exam.kind = 'STUDY_COACH';
    await expect(legacy.get('attempt', 'student')).rejects.toMatchObject({ status: 404 });
  });

  it('returns the saved analysis without mutating it when course materials later change', async () => {
    const record = {
      id: 'old-analysis',
      attemptId: 'attempt',
      examId: 'exam',
      studentId: 'student',
      classId: 'class',
      subjectId: 'subject',
      report: {
        aiStatus: 'READY',
        summary: 'Old AI guidance',
        weakAreas: [{ id: 'area-1' }],
        learningPath: { totalDurationMinutes: 30, steps: [{ order: 1 }] },
        performance: { score: 4, totalPoints: 10 },
      },
      generatedAt: new Date(),
      updatedAt: new Date(),
    };
    const update = jest.fn().mockImplementation(({ data }: { data: { report: unknown } }) => ({
      ...record,
      report: data.report,
    }));
    const deleteMany = jest.fn().mockResolvedValue({ count: 1 });
    const service = new StudyAnalysisService(
      {
        examAttempt: {
          findUnique: jest.fn().mockResolvedValue({
            id: 'attempt',
            examId: 'exam',
            studentId: 'student',
            status: 'SUBMITTED',
          }),
        },
        exam: {
          findUnique: jest.fn().mockResolvedValue({
            id: 'exam',
            kind: 'ASSIGNED_EXAM',
            teacherId: 'teacher',
            classId: 'class',
            subjectId: 'subject',
            className: 'Class',
            subjectName: 'Subject',
            published: true,
            deletedAt: null,
            settings: {},
          }),
        },
        classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
        classTopic: { findMany: jest.fn().mockResolvedValue([]) },
        learningMaterial: { findMany: jest.fn().mockResolvedValue([]) },
        studyAnalysis: { findFirst: jest.fn().mockResolvedValue(record), update },
        studyPracticeSet: { deleteMany, findUnique: jest.fn().mockResolvedValue(null) },
        studyAiReview: { findMany: jest.fn().mockResolvedValue([]) },
      } as unknown as PrismaService,
      {} as MaterialRagService,
      {} as GeminiQuestionService,
      {} as ConfigService,
      {} as StudyPracticeAttemptService,
      { captureExam: jest.fn() } as unknown as StudyEvidenceService,
    );

    const result = await service.get('attempt', 'student');

    expect(result.report).toMatchObject({
      aiStatus: 'READY',
      summary: 'Old AI guidance',
      weakAreas: [{ id: 'area-1' }],
      learningPath: { totalDurationMinutes: 30, steps: [{ order: 1 }] },
    });
    expect(deleteMany).not.toHaveBeenCalled();
    expect(update).not.toHaveBeenCalled();
  });
  const service = new StudyAnalysisService(
    {} as PrismaService,
    {} as MaterialRagService,
    {} as GeminiQuestionService,
    {} as ConfigService,
    {} as StudyPracticeAttemptService,
    {} as StudyEvidenceService,
  ) as unknown as StudyAnalysisInternals;

  it('does not label partial essay grading as a completed overall score', () => {
    expect(
      service.enrichStoredReport({
        performance: { score: 4, totalPoints: 10, ungradedEssayCount: 1 },
        learningPath: { steps: [] },
      }).performance,
    ).toMatchObject({ level: 'PENDING', scorePercentage: null, needsWarning: false });
  });

  it('only warns when the normalized score is below 5/10', () => {
    expect(service.buildPerformanceAssessment(4.9, 10)).toEqual({
      scorePercentage: 49,
      level: 'BELOW_AVERAGE',
      needsWarning: true,
    });
    expect(service.buildPerformanceAssessment(5, 10)).toEqual({
      scorePercentage: 50,
      level: 'AVERAGE_TO_GOOD',
      needsWarning: false,
    });
    expect(service.buildPerformanceAssessment(8, 10)).toEqual({
      scorePercentage: 80,
      level: 'STRONG',
      needsWarning: false,
    });
  });

  it('orders the learning path by the weakest topic first', () => {
    const path = service.buildLearningPath(
      [
        {
          id: 'area-1',
          topicName: 'Chủ đề khá',
          sourceType: 'EXTERNAL_KNOWLEDGE',
          missedCount: 1,
          totalQuestions: 4,
          accuracy: 75,
          diagnosis: 'Cần củng cố.',
          reviewSummary: 'Ôn lại ý chính.',
          keyPoints: [],
          sourceReferences: [],
        },
        {
          id: 'area-2',
          topicName: 'Chủ đề yếu',
          sourceType: 'COURSE_MATERIAL',
          missedCount: 3,
          totalQuestions: 4,
          accuracy: 25,
          diagnosis: 'Còn nhiều lỗi sai.',
          reviewSummary: 'Đọc và luyện tập lại.',
          keyPoints: ['Ý quan trọng'],
          sourceReferences: [{ documentName: 'Bài giảng.pdf', page: 3 }],
        },
      ],
      [],
    );

    expect(path.steps.map((step) => step.topicName)).toEqual(['Chủ đề yếu', 'Chủ đề khá']);
    expect(path.steps[0].activities[0]).toContain('Bài giảng.pdf, trang 3');
    expect(path.totalDurationMinutes).toBe(80);
  });

  it('combines unclassified questions into one actionable path step without repeated filler', () => {
    const areas = Array.from({ length: 4 }, (_, index) => ({
      id: `area-${index + 1}`,
      objectiveId: `objective-${index + 1}`,
      topicName: 'Kiến thức tổng hợp',
      sourceType: 'COURSE_MATERIAL' as const,
      missedCount: 1,
      totalQuestions: 1,
      accuracy: 0,
      diagnosis: `Chưa đúng câu ${index + 1}`,
      reviewSummary: `Ôn câu ${index + 1}`,
      keyPoints: [`Ý chính ${index + 1}`],
      sourceReferences: [{ documentName: 'Lịch sử 12.pdf', page: index < 2 ? 1 : index + 1 }],
    }));

    const path = service.buildLearningPath(areas, []);

    expect(path.steps).toHaveLength(1);
    expect(path.totalDurationMinutes).toBe(60);
    expect(path.steps[0]).toMatchObject({
      title: 'Củng cố phần kiến thức chưa phân loại',
      durationMinutes: 60,
    });
    expect(path.steps[0].objective).toContain('4 nội dung còn yếu');
    expect(path.steps[0].activities).toHaveLength(4);
    expect(path.steps[0].activities.join(' ')).not.toContain('Dữ liệu còn ít');
    expect(path.steps[0].activities[0].match(/Lịch sử 12\.pdf/g)).toHaveLength(3);
  });

  it('still creates a consolidation path when there is no weak area', () => {
    const path = service.buildLearningPath(
      [],
      [
        {
          topicName: 'Lịch sử Việt Nam',
          totalQuestions: 2,
          correctCount: 2,
          missedCount: 0,
          pointsEarned: 2,
          pointsPossible: 2,
          accuracy: 100,
        },
      ],
    );

    expect(path.steps).toHaveLength(1);
    expect(path.steps[0].topicName).toBe('Lịch sử Việt Nam');
    expect(path.totalDurationMinutes).toBe(30);
  });
});
