import { aggregateImprovementRows, evaluateImprovement, ImprovementEvidence } from './learning-improvement';

const assignedAt = new Date('2026-09-01T00:00:00.000Z');

function evidence(kind: 'before' | 'after', accuracy: number): ImprovementEvidence {
  const prefix = kind === 'before' ? 'before' : 'after';
  return {
    id: `${prefix}-evidence`, studentId: 'student', classId: 'class', subjectId: 'subject', objectiveId: 'objective',
    examId: `${prefix}-exam`, sourceAttemptId: `${prefix}-attempt`, source: 'ASSIGNED_EXAM',
    snapshotOrigin: 'ORIGINAL', assistance: 'NO_SYSTEM_HINTS', gradingVersion: 'exact-options-v1',
    gradingStatus: 'COMPLETE', scorableCount: 5, correctCount: accuracy / 20, accuracy,
    observedAt: new Date(kind === 'before' ? '2026-08-01T00:00:00.000Z' : '2026-09-02T00:00:00.000Z'),
    questionSnapshot: Array.from({ length: 5 }, (_, index) => ({ questionId: `${prefix}-${index}`, difficulty: index < 3 ? 'EASY' : 'MEDIUM' })),
  };
}

function compare(before: ImprovementEvidence | null, after: ImprovementEvidence | null, overrides: Partial<Parameters<typeof evaluateImprovement>[0]> = {}) {
  return evaluateImprovement({ baseline: before, after, minimumQuestions: 5, targetAccuracyPercent: 80,
    assignedAt, equivalenceConfirmed: true, ...overrides });
}

describe('learning improvement comparison', () => {
  it('shows a forty percentage-point gain with the source and both denominators', () => {
    expect(compare(evidence('before', 40), evidence('after', 80))).toMatchObject({
      status: 'ACHIEVED_TARGET', baselineAccuracy: 40, afterAccuracy: 80, deltaPercentagePoints: 40,
      baselineQuestions: 5, afterQuestions: 5, baselineEvidenceId: 'before-evidence', afterEvidenceId: 'after-evidence',
      baselineDifficulty: { EASY: 3, MEDIUM: 2 }, afterDifficulty: { EASY: 3, MEDIUM: 2 },
    });
  });

  it('distinguishes partial improvement and no improvement from reaching the target', () => {
    expect(compare(evidence('before', 20), evidence('after', 60)).status).toBe('IMPROVED_NOT_MET');
    expect(compare(evidence('before', 60), evidence('after', 40)).status).toBe('NO_IMPROVEMENT');
    expect(compare(evidence('before', 80), evidence('after', 80)).status).toBe('NO_IMPROVEMENT');
    expect(compare(evidence('before', 100), evidence('after', 80)).status).toBe('NO_IMPROVEMENT');
  });

  it('never counts missing, ungraded, assisted, stale, or too-small evidence', () => {
    const before = evidence('before', 40);
    const after = evidence('after', 80);
    expect(compare(before, null).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, { ...after, gradingStatus: 'PARTIAL' }).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, { ...after, assistance: 'AI_HINTS' }).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, { ...after, observedAt: before.observedAt }).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, { ...after, scorableCount: 2 }).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, after, { minimumQuestions: 6 }).status).toBe('INSUFFICIENT_EVIDENCE');
  });

  it('requires the same scope, grading rule, new questions, and teacher equivalence', () => {
    const before = evidence('before', 40);
    const after = evidence('after', 80);
    expect(compare(before, { ...after, objectiveId: 'another' }).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, { ...after, gradingVersion: 'another-v2' }).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, { ...after, examId: before.examId }).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, { ...after, questionSnapshot: before.questionSnapshot }).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, after, { equivalenceConfirmed: false }).status).toBe('INSUFFICIENT_EVIDENCE');
    expect(compare(before, after, { targetAccuracyPercent: null }).status).toBe('INSUFFICIENT_EVIDENCE');
  });
});

describe('class improvement denominator', () => {
  it('reports six achieved and three improving among nine valid pairs, excluding three unsubmitted students', () => {
    const rows = [
      ...Array.from({ length: 6 }, () => ({ status: 'ACHIEVED', paired: true, deltaPercentagePoints: 40, overdue: false, hasSubmittedReassessment: true, awaitingTeacher: false })),
      ...Array.from({ length: 3 }, () => ({ status: 'NEEDS_ADJUSTMENT', paired: true, deltaPercentagePoints: 20, overdue: false, hasSubmittedReassessment: true, awaitingTeacher: false })),
      ...Array.from({ length: 3 }, () => ({ status: 'WAITING_REASSESSMENT', paired: false, deltaPercentagePoints: null, overdue: false, hasSubmittedReassessment: false, awaitingTeacher: false })),
    ];
    expect(aggregateImprovementRows(rows)).toMatchObject({
      denominator: { assignedPlans: 12, pairedStudents: 9 },
      counts: { achieved: 6, needsAdjustment: 3, insufficientEvidence: 3, awaitingTeacher: 0 },
      achievedRateAmongPaired: 66.7, reassessmentCoverage: 75, averagePairedChange: 33.33,
    });
  });

  it('returns unknown rates rather than zero when nobody has a valid pair', () => {
    expect(aggregateImprovementRows([{ status: 'WAITING_REASSESSMENT', paired: false, deltaPercentagePoints: null,
      overdue: true, hasSubmittedReassessment: true, awaitingTeacher: true }])).toMatchObject({
      denominator: { assignedPlans: 1, pairedStudents: 0 },
      counts: { overdue: 1, insufficientEvidence: 1, awaitingTeacher: 1 },
      achievedRateAmongPaired: null, averagePairedChange: null,
    });
  });
});
