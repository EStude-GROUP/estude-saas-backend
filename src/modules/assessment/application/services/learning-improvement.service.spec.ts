import { PrismaService } from '../../../../database/prisma.service';
import { GeminiQuestionService } from './gemini-question.service';
import { LearningImprovementService } from './learning-improvement.service';
import { LearningPlanService } from './learning-plan.service';

describe('student improvement profile', () => {
  it('never returns answer keys or answer snapshots to a student', async () => {
    const plan = { id: 'plan', studentId: 'student', classId: 'class', subjectId: 'subject', objectiveId: 'objective',
      baselineEvidenceId: 'before', targetAccuracyPercent: 80, tasks: [], approvedAt: new Date('2026-09-01T00:00:00Z') };
    const base = { studentId: 'student', classId: 'class', subjectId: 'subject', objectiveId: 'objective',
      source: 'ASSIGNED_EXAM', snapshotOrigin: 'ORIGINAL', assistance: 'NO_SYSTEM_HINTS', gradingVersion: 'v1',
      gradingStatus: 'COMPLETE', scorableCount: 2, correctCount: 1, accuracy: 50,
      questionSnapshot: [{ questionId: 'q', correctOptionIds: ['secret-answer'], difficulty: 'EASY' }],
      answers: [{ questionId: 'q', selectedOptionIds: ['secret-answer'] }], sourceTitle: 'Exam' };
    const before = { ...base, id: 'before', examId: 'before-exam', sourceAttemptId: 'before-attempt', observedAt: new Date('2026-08-01T00:00:00Z') };
    const after = { ...base, id: 'after', examId: 'after-exam', sourceAttemptId: 'after-attempt', observedAt: new Date('2026-09-02T00:00:00Z') };
    const assignment = { id: 'reassessment', planId: 'plan', phase: 'AFTER', examId: 'after-exam', minimumQuestions: 2,
      assignedAt: new Date('2026-09-01T00:00:00Z'), evidenceId: 'after', equivalenceConfirmed: true, reviewedAt: new Date('2026-09-03T00:00:00Z') };
    const prisma = {
      assessmentEvidence: { findUnique: jest.fn().mockResolvedValue(before), findMany: jest.fn().mockResolvedValue([after]) },
      learningReassessment: { findMany: jest.fn().mockResolvedValue([assignment]) },
      learningReassessmentHistory: { findMany: jest.fn().mockResolvedValue([]) },
    };
    const plans = { getForStudent: jest.fn().mockResolvedValue(plan) };
    const service = new LearningImprovementService(prisma as unknown as PrismaService,
      plans as unknown as LearningPlanService, {} as GeminiQuestionService);
    const profile = await service.studentProfile('plan', 'student');
    expect(profile.baseline).toMatchObject({ id: 'before', questionSnapshot: [], answers: [] });
    expect(profile.reassessments[0].candidates[0]).toMatchObject({ id: 'after', questionSnapshot: [], answers: [] });
    expect(profile.reassessments[0].selectedEvidence).toMatchObject({ id: 'after', questionSnapshot: [], answers: [] });
    expect(JSON.stringify(profile)).not.toContain('secret-answer');
  });
});
