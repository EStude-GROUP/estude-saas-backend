import { PrismaService } from '../../../../database/prisma.service';
import { StudyEvidenceService } from './study-evidence.service';
import { StudyPracticeAttemptService } from './study-practice-attempt.service';
import { objectiveIdentity } from '../../domain/learning-evidence';

describe('material plan practice prerequisite', () => {
  it('does not expose a prepared quiz until a plan is assigned', async () => {
    const assigned = { value: false };
    const prisma = {
      studyAnalysis: { findUnique: jest.fn().mockResolvedValue({
        id: 'analysis', examId: 'exam', studentId: 'student', scopeType: 'DOCUMENT',
        report: { kind: 'MATERIAL_PLAN' },
      }) },
      exam: { findUnique: jest.fn().mockResolvedValue({ id: 'exam', kind: 'ASSIGNED_EXAM',
        teacherId: 'teacher', classId: 'class', subjectId: 'subject',
        className: 'Class', subjectName: 'Subject', published: true, deletedAt: null }) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      learningTask: { findMany: jest.fn().mockImplementation(() => Promise.resolve(
        assigned.value ? [{ id: 'task', planId: 'plan' }] : [],
      )) },
      learningPlan: { findUnique: jest.fn().mockResolvedValue({ id: 'plan', studentId: 'student', status: 'ASSIGNED' }) },
    };
    const service = new StudyPracticeAttemptService(
      prisma as unknown as PrismaService, {} as StudyEvidenceService,
    );
    const set = { id: 'practice', analysisId: 'analysis', studentId: 'student' };
    await expect(service['context'](set as never, 'student'))
      .rejects.toThrow('Bài luyện chưa được giao');
    assigned.value = true;
    await expect(service['context'](set as never, 'student'))
      .resolves.toMatchObject({ id: 'exam' });
  });

  it('requires the assigned student to complete reading before starting practice', async () => {
    const progress = { value: 'IN_PROGRESS' };
    const prisma = {
      studyAnalysis: { findUnique: jest.fn().mockResolvedValue({
        id: 'analysis', scopeType: 'DOCUMENT', report: { kind: 'MATERIAL_PLAN' },
      }) },
      learningTask: {
        findMany: jest.fn().mockResolvedValue([{ id: 'practice-task', planId: 'plan' }]),
        findFirst: jest.fn().mockResolvedValue({ id: 'reading-task', planId: 'plan' }),
      },
      learningPlan: { findUnique: jest.fn().mockResolvedValue({
        id: 'plan', studentId: 'student', status: 'IN_PROGRESS',
      }) },
      taskProgress: { findUnique: jest.fn().mockImplementation(() => Promise.resolve({
        studentId: 'student', status: progress.value,
      })) },
    };
    const service = new StudyPracticeAttemptService(
      prisma as unknown as PrismaService, {} as StudyEvidenceService,
    );
    const set = { id: 'practice', analysisId: 'analysis', studentId: 'student' };
    await expect(service['requireMaterialReading'](set as never, 'student'))
      .rejects.toThrow('Cần hoàn thành bước đọc tài liệu');
    progress.value = 'COMPLETED';
    await expect(service['requireMaterialReading'](set as never, 'student'))
      .resolves.toBeUndefined();
  });
});

describe('practice content type', () => {
  const exam = {
    id: 'exam', kind: 'ASSIGNED_EXAM', teacherId: 'teacher', classId: 'class',
    subjectId: 'subject', className: 'Class', subjectName: 'Subject', published: true,
    deletedAt: null,
  };
  const question = (
    id: string,
    content: string,
    type: 'SINGLE_CHOICE' | 'MULTIPLE_CHOICE' = 'SINGLE_CHOICE',
  ) => ({
    questionId: id,
    objectiveId: objectiveIdentity(exam, { questionId: id, topicName: 'Chủ đề I' }).id,
    topicName: 'Chủ đề I',
    content,
    explanation: `Giải thích ${content}`,
    type,
    difficulty: 'EASY',
    points: 1,
    order: 1,
    options: [
      { id: 'a', label: 'A', text: 'Đáp án A' },
      { id: 'b', label: 'B', text: 'Đáp án B' },
    ],
    correctOptionIds: type === 'MULTIPLE_CHOICE' ? ['a', 'b'] : ['a'],
    snapshotVersion: 1,
  });

  it('uses the exact incorrectly answered questions from the original exam', async () => {
    const sourceQuestions = [
      question('wrong-question', 'Câu hỏi gốc đã làm sai'),
      question('wrong-multiple-question', 'Câu nhiều đáp án đã làm sai', 'MULTIPLE_CHOICE'),
      question('correct-question', 'Câu hỏi gốc đã làm đúng'),
    ];
    const prisma = {
      studyAnalysis: { findUnique: jest.fn().mockResolvedValue({ attemptId: 'exam-attempt' }) },
      examAttempt: { findUnique: jest.fn().mockResolvedValue({
        questionSnapshot: sourceQuestions,
        answers: [
          { questionId: 'wrong-question', selectedOptionIds: ['b'] },
          { questionId: 'wrong-multiple-question', selectedOptionIds: ['a'] },
          { questionId: 'correct-question', selectedOptionIds: ['a'] },
        ],
      }) },
    };
    const service = new StudyPracticeAttemptService(
      prisma as unknown as PrismaService, {} as StudyEvidenceService,
    );

    await expect(service['wrongQuestionSnapshot'](
      { id: 'practice', analysisId: 'analysis', studentId: 'student' } as never,
      exam as never,
    )).resolves.toEqual([
      expect.objectContaining({
        questionId: 'wrong-question',
        content: 'Câu hỏi gốc đã làm sai',
        correctOptionIds: ['a'],
      }),
      expect.objectContaining({
        questionId: 'wrong-multiple-question',
        content: 'Câu nhiều đáp án đã làm sai',
        correctOptionIds: ['a', 'b'],
      }),
    ]);
  });

  it('keeps AI-generated questions for source-region practice', () => {
    const service = new StudyPracticeAttemptService(
      {} as PrismaService, {} as StudyEvidenceService,
    );
    const questions = service['snapshot']({
      questions: [{
        id: 'generated-question',
        objectiveId: objectiveIdentity(exam, {
          questionId: 'generated-question', topicName: 'Chủ đề I',
        }).id,
        topicName: 'Chủ đề I',
        content: 'Câu mới bám theo vùng tài liệu',
        options: [
          { id: 'a', label: 'A', text: 'Đáp án A' },
          { id: 'b', label: 'B', text: 'Đáp án B' },
        ],
        correctOptionIds: ['a'],
        explanation: 'Giải thích từ tài liệu',
        sourceType: 'COURSE_MATERIAL',
      }],
    } as never, exam as never);

    expect(questions).toEqual([
      expect.objectContaining({
        questionId: 'generated-question',
        content: 'Câu mới bám theo vùng tài liệu',
        sourceType: 'COURSE_MATERIAL',
      }),
    ]);
  });
});
