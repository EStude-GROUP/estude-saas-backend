import { BadRequestException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { ConfigService } from '@nestjs/config';
import { PrismaService } from '../../../../database/prisma.service';
import { GeminiQuestionService } from './gemini-question.service';
import { MaterialRagService } from './material-rag.service';
import { StudyAnalysisService } from './study-analysis.service';
import { StudyPracticeAttemptService } from './study-practice-attempt.service';
import { StudyEvidenceService } from './study-evidence.service';
import { StudyAiReviewService } from './study-ai-review.service';
import { objectiveIdentity } from '../../domain/learning-evidence';
import { AssignedExamRecord } from '../../domain/assigned-exam';
import { StudyTopicSuggestion } from '../../domain/study-topic-mapping';

const exam = {
  id: 'exam',
  teacherId: 'teacher',
  classId: 'class',
  subjectId: 'subject',
  className: '12A',
  subjectName: 'Lịch sử',
  published: true,
  settings: {},
  deletedAt: null,
};
const topicId = '507f1f77bcf86cd799439011';
const questionIds = ['507f1f77bcf86cd799439012', '507f1f77bcf86cd799439013'];
const excerpt = 'Hội nghị Ianta được tổ chức vào tháng 2 năm 1945.';
const material = {
  id: 'material',
  teacherId: 'teacher',
  subjectId: 'subject',
  purpose: 'COURSE_MATERIAL',
  originalName: 'Lịch sử.pdf',
  mimeType: 'application/pdf',
  status: 'READY',
};
const snapshot = questionIds.map((questionId, order) => ({
  questionId,
  objectiveId: objectiveIdentity(exam, { questionId }).id,
  topicId: '',
  topicName: '',
  content: `Câu hỏi ${order}`,
  order,
  points: 2,
  difficulty: 'EASY',
  type: 'SINGLE_CHOICE',
  options: [{ id: 'a', label: 'A', text: 'Đúng' }],
  correctOptionIds: ['a'],
  snapshotVersion: 1,
}));
const attempt = {
  id: 'attempt',
  examId: exam.id,
  studentId: 'student',
  status: 'SUBMITTED',
  questionSnapshot: snapshot,
  answers: [{ questionId: questionIds[0], selectedOptionIds: ['a'] }],
  correctCount: 1,
  score: 2,
};

function setup() {
  const record = {
    ...exam,
    id: 'analysis',
    examId: exam.id,
    attemptId: 'attempt',
    studentId: 'student',
    report: { aiStatus: 'READY', topicSuggestions: [] },
  };
  const prisma = {
    examAttempt: { findUnique: jest.fn().mockResolvedValue(attempt) },
    exam: { findUnique: jest.fn().mockResolvedValue(exam) },
    classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
    classTopic: { findMany: jest.fn().mockResolvedValue([]) },
    learningMaterial: { findMany: jest.fn().mockResolvedValue([material]) },
    topic: {
      findMany: jest.fn().mockResolvedValue([{ name: 'Trật tự thế giới' }]),
      upsert: jest
        .fn()
        .mockResolvedValue({ id: topicId, name: 'Trật tự thế giới', isActive: true }),
    },
    studyAnalysis: {
      findFirst: jest.fn().mockResolvedValue(record),
      findFirstOrThrow: jest.fn().mockResolvedValue(record),
      update: jest.fn<unknown, [{
        data: { report: { topicSuggestions: StudyTopicSuggestion[] } };
      }]>().mockImplementation(({ data }) => ({ ...record, ...data })),
    },
    studyAiReview: {
      findMany: jest.fn().mockResolvedValue([]),
      findUnique: jest.fn().mockResolvedValue(null),
      upsert: jest.fn().mockImplementation(({ create }: { create: unknown }) => create),
    },
    studyAiReviewHistory: { create: jest.fn().mockResolvedValue({}) },
    studyPracticeSet: { findUnique: jest.fn().mockResolvedValue(null) },
    $transaction: async <T>(fn: (db: unknown) => Promise<T>) => fn(prisma),
  };
  const rag = {
    retrieveContextAcrossMaterials: jest.fn().mockResolvedValue([
      {
        materialId: 'material',
        documentName: 'Lịch sử.pdf',
        page: 12,
        chunkIndex: 0,
        score: 0.9,
        content: excerpt,
      },
    ]),
  };
  const gemini = {
    generateStructuredContent: jest.fn().mockResolvedValue({
      data: {
        suggestions: questionIds.map((questionId) => ({
          questionId,
          topicName: 'Trật tự thế giới',
          sourceIndex: 0,
          excerpt,
        })),
      },
    }),
  };
  const evidence = {
    captureExam: jest.fn(),
    requireTeacherScope: jest.fn().mockResolvedValue(exam),
  };
  const service = new StudyAnalysisService(
    prisma as unknown as PrismaService,
    rag as unknown as MaterialRagService,
    gemini as unknown as GeminiQuestionService,
    { get: (_key: string, fallback: string) => fallback } as ConfigService,
    {} as StudyPracticeAttemptService,
    evidence as unknown as StudyEvidenceService,
  );
  const generate = jest
    .spyOn(service, 'getOrCreate')
    .mockResolvedValue({} as Awaited<ReturnType<StudyAnalysisService['getOrCreate']>>);
  const reviews = new StudyAiReviewService(
    prisma as unknown as PrismaService,
    evidence as unknown as StudyEvidenceService,
    { get: jest.fn().mockResolvedValue({}) } as unknown as StudyAnalysisService,
  );
  return { service, prisma, record, rag, gemini, evidence, reviews, generate };
}

describe('source-backed topic suggestions', () => {
  it('retrieves both correct and incorrect untagged questions from the subject library', async () => {
    const { service, rag, gemini, prisma } = setup();
    await service.suggestTopics('attempt', 'student');
    expect(rag.retrieveContextAcrossMaterials).toHaveBeenCalledTimes(2);
    expect(rag.retrieveContextAcrossMaterials).toHaveBeenCalledWith(
      'teacher',
      ['material'],
      'Câu hỏi 0',
      4,
    );
    expect(gemini.generateStructuredContent).toHaveBeenCalledTimes(1);
    const report = prisma.studyAnalysis.update.mock.calls[0][0].data.report;
    expect(report.topicSuggestions).toHaveLength(2);
    expect(report.topicSuggestions[0].sourceReferences[0]).toMatchObject({
      materialId: 'material',
      page: 12,
      excerpt,
    });
    expect(prisma.topic.upsert).not.toHaveBeenCalled();
  });
  it('discards unsupported citations, fabricated question ids and weak retrievals', async () => {
    const { service, gemini, rag, prisma } = setup();
    rag.retrieveContextAcrossMaterials.mockResolvedValueOnce([
      {
        materialId: 'material',
        documentName: 'Lịch sử.pdf',
        page: 12,
        chunkIndex: 0,
        score: 0.2,
        content: excerpt,
      },
    ]);
    gemini.generateStructuredContent.mockResolvedValueOnce({
      data: {
        suggestions: [
          {
            questionId: questionIds[1],
            topicName: 'Sai',
            sourceIndex: 0,
            excerpt: 'Đoạn văn không có trong tài liệu nguồn',
          },
          { questionId: 'foreign-question', topicName: 'Sai', sourceIndex: 0, excerpt },
        ],
      },
    });
    await service.suggestTopics('attempt', 'student');
    const suggestions = prisma.studyAnalysis.update.mock.calls[0][0].data.report.topicSuggestions;
    expect(suggestions).toHaveLength(1);
    expect(suggestions[0]).toMatchObject({
      questionId: questionIds[1],
      topicName: material.originalName.replace(/\.pdf$/i, ''),
      sourceReferences: [expect.objectContaining({ materialId: 'material', page: 12, excerpt })],
    });
  });
  it('returns grounded fallback suggestions when Gemini reaches its deadline', async () => {
    const { service, gemini, prisma } = setup();
    gemini.generateStructuredContent.mockRejectedValueOnce(
      new Error('504 Deadline expired before operation could complete.'),
    );

    await expect(service.suggestTopics('attempt', 'student')).resolves.toBeUndefined();

    const suggestions = prisma.studyAnalysis.update.mock.calls[0][0].data.report.topicSuggestions;
    expect(suggestions).toHaveLength(2);
    expect(suggestions).toEqual(
      expect.arrayContaining(
        questionIds.map((questionId) =>
          expect.objectContaining({
            questionId,
            topicName: material.originalName.replace(/\.pdf$/i, ''),
            sourceReferences: [
              expect.objectContaining({ materialId: 'material', page: 12, excerpt }),
            ],
          }) as unknown,
        ),
      ),
    );
  });
  it('uses a single attached class topic directly without waiting for Gemini', async () => {
    const { service, gemini, prisma } = setup();
    prisma.classTopic.findMany.mockResolvedValueOnce([
      { name: 'Chủ đề chương I', materials: [material], materialAssignments: [] },
    ]);

    await service.suggestTopics('attempt', 'student');

    expect(gemini.generateStructuredContent).not.toHaveBeenCalled();
    const suggestions = prisma.studyAnalysis.update.mock.calls[0][0].data.report.topicSuggestions;
    expect(suggestions).toHaveLength(2);
    expect(
      suggestions.every((item: { topicName: string }) => item.topicName === 'Chủ đề chương I'),
    ).toBe(true);
  });
  it('repairs legacy Vietnamese PDF glyphs in previously saved excerpts', async () => {
    const { service, record } = setup();
    Object.assign(record.report, {
      topicSuggestions: [
        {
          questionId: questionIds[0],
          topicName: 'Quan hệ quốc tế',
          sourceReferences: [
            {
              materialId: material.id,
              documentName: material.originalName,
              page: 1,
              excerpt: 'Vùng ảnh hƣởng của Mỹ và phương Tây.',
            },
          ],
        },
      ],
    });

    const result = await service.get('attempt', 'student');
    const suggestions = result.report.topicSuggestions as Array<{
      sourceReferences: Array<{ excerpt: string }>;
    }>;

    expect(suggestions[0].sourceReferences[0].excerpt).toBe('Vùng ảnh hưởng của Mỹ và phương Tây.');
  });
  it('rebuilds a previously saved repetitive path from source-backed topic suggestions', async () => {
    const { service, record } = setup();
    Object.assign(record.report, {
      topicSuggestions: questionIds.map((questionId, order) => ({
        questionId,
        order,
        topicName: 'Hội nghị Ianta',
        sourceReferences: [],
      })),
      weakAreas: questionIds.map((questionId, index) => ({
        id: `area-${index + 1}`,
        objectiveId: objectiveIdentity(exam, { questionId }).id,
        topicName: 'Kiến thức tổng hợp',
        sourceType: 'COURSE_MATERIAL',
        missedCount: 1,
        totalQuestions: 1,
        accuracy: 0,
        diagnosis: `Nhận định ${index + 1}`,
        reviewSummary: `Mục tiêu ${index + 1}`,
        keyPoints: [`Ý chính ${index + 1}`],
        sourceReferences: [{ documentName: material.originalName, page: index + 1 }],
      })),
      topicPerformance: questionIds.map((questionId) => ({
        objectiveId: objectiveIdentity(exam, { questionId }).id,
        topicName: 'Kiến thức tổng hợp',
        totalQuestions: 1,
        correctCount: 0,
        missedCount: 1,
        pointsEarned: 0,
        pointsPossible: 2,
        accuracy: 0,
      })),
      learningProfile: [],
      learningPath: {
        totalDurationMinutes: 60,
        steps: questionIds.map((_, index) => ({
          order: index + 1,
          topicName: 'Kiến thức tổng hợp',
          title: 'Củng cố Kiến thức tổng hợp',
          objective: `Mục tiêu ${index + 1}`,
          activities: ['Hoạt động lặp lại'],
          durationMinutes: 30,
        })),
      },
    });

    const result = await service.get('attempt', 'student');
    const path = result.report.learningPath as {
      totalDurationMinutes: number;
      steps: Array<{ title: string; activities: string[] }>;
    };

    expect(path.steps).toHaveLength(1);
    expect(path.steps[0].title).toBe('Củng cố Hội nghị Ianta');
    expect(path.steps[0].activities.join(' ')).not.toContain('Kiến thức tổng hợp');
    expect(path.steps[0].activities.join(' ')).not.toContain('Hoạt động lặp lại');
  });
  it('keeps a reviewed proposal stable when suggestions are generated again', async () => {
    const { service, record, prisma } = setup();
    Object.assign(record.report, {
      topicSuggestions: [{ questionId: questionIds[0], topicName: 'Đã duyệt' }],
    });
    prisma.studyAiReview.findMany.mockResolvedValue([{ targetKey: `TOPIC:${questionIds[0]}` }]);
    await service.suggestTopics('attempt', 'student');
    expect(
      prisma.studyAnalysis.update.mock.calls[0][0].data.report.topicSuggestions[0].topicName,
    ).toBe('Đã duyệt');
  });
  it('creates the shared topic only on teacher confirmation and records the review version', async () => {
    const { reviews, record, prisma } = setup();
    Object.assign(record.report, {
      topicSuggestions: [
        {
          questionId: questionIds[0],
          topicName: 'Trật tự thế giới',
          sourceReferences: [{ materialId: 'material' }],
        },
      ],
    });
    const result = await reviews.review(
      'exam',
      'attempt',
      'student',
      'teacher',
      `TOPIC:${questionIds[0]}`,
      { decision: 'CONFIRMED', reason: 'Đã đối chiếu', expectedVersion: 0 },
    );
    expect(JSON.parse(result.effectiveText!)).toEqual({ topicId, topicName: 'Trật tự thế giới' });
    expect(prisma.topic.upsert).toHaveBeenCalledWith(
      expect.objectContaining({
        where: { subjectId_name: { subjectId: 'subject', name: 'Trật tự thế giới' } },
      }),
    );
    expect(prisma.studyAiReviewHistory.create).toHaveBeenCalledWith(
      expect.objectContaining({
        data: expect.objectContaining({ originalText: 'Trật tự thế giới', version: 1 }) as unknown,
      }),
    );
  });
  it('rejects stale material references and disallows students outside the attempt', async () => {
    const { reviews, record, prisma, service, gemini } = setup();
    Object.assign(record.report, {
      topicSuggestions: [
        {
          questionId: questionIds[0],
          topicName: 'Trật tự thế giới',
          sourceReferences: [{ materialId: 'removed' }],
        },
      ],
    });
    await expect(
      reviews.review('exam', 'attempt', 'student', 'teacher', `TOPIC:${questionIds[0]}`, {
        decision: 'CONFIRMED',
        reason: 'Đã đối chiếu',
        expectedVersion: 0,
      }),
    ).rejects.toBeInstanceOf(BadRequestException);
    expect(prisma.topic.upsert).not.toHaveBeenCalled();
    await expect(service.suggestTopics('attempt', 'other-student')).rejects.toMatchObject({
      status: 403,
    });
    expect(gemini.generateStructuredContent).not.toHaveBeenCalled();
  });
  it('keeps an assessment-only report on read and retries only after an explicit request', async () => {
    const { service, record, generate } = setup();
    record.report.aiStatus = 'SKIPPED_NO_MATERIAL';
    await service.get('attempt', 'student');
    expect(generate).not.toHaveBeenCalled();
    await service.retry('attempt', 'student');
    expect(generate).toHaveBeenCalledWith('attempt', 'student', true);
  });
  it('captures newly grouped evidence while preserving the submitted exam and previous evidence', async () => {
    const { prisma, record } = setup();
    Object.assign(record.report, {
      topicSuggestions: questionIds.map((questionId) => ({
        questionId,
        topicName: 'Trật tự thế giới',
      })),
    });
    prisma.studyAiReview.findMany.mockResolvedValue(
      questionIds.map((questionId) => ({
        targetKey: `TOPIC:${questionId}`,
        decision: 'CONFIRMED',
        originalText: 'Trật tự thế giới',
        effectiveText: JSON.stringify({ topicId, topicName: 'Trật tự thế giới' }),
      })),
    );
    const saveEvidence = jest.fn<Promise<unknown>, [{
      create: { questionSnapshot: Array<{ topicId: string }> };
    }]>().mockResolvedValue({});
    const db = {
      ...prisma,
      learningObjective: { upsert: jest.fn().mockResolvedValue({}) },
      assessmentEvidence: { upsert: saveEvidence },
    };
    const evidence = new StudyEvidenceService(db as unknown as PrismaService);
    const original = JSON.stringify(snapshot);
    const submitted = {
      ...attempt,
      submittedAt: new Date('2026-09-27T09:00:21Z'),
    } as unknown as Prisma.ExamAttemptGetPayload<object>;
    await evidence.captureExam(submitted, exam as AssignedExamRecord);
    expect(saveEvidence).toHaveBeenCalledTimes(1);
    expect(saveEvidence.mock.calls[0][0]).toMatchObject({
      update: {},
      create: {
        totalQuestions: 2,
        correctCount: 1,
        accuracy: 50,
        pointsEarned: 2,
        snapshotOrigin: 'ORIGINAL',
      },
    });
    expect(JSON.stringify(snapshot)).toBe(original);
    expect(
      saveEvidence.mock.calls[0][0].create.questionSnapshot.every(
        (question: { topicId: string }) => question.topicId === topicId,
      ),
    ).toBe(true);
  });
});
