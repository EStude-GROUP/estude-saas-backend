import type { GradeItem, GradeSlotMapping, StudentGrade } from '@prisma/client';
import { projectOfficialSlots } from './unified-grade-projection';

describe('canonical official-slot projection', () => {
  const policy = { assessmentMode: 'NUMERIC' as const, annualPeriods: 70, specialized: false };
  const item = { id: 'item', gradebookId: 'book', maxScore: 20 } as GradeItem;
  const mapping = { gradebookId: 'book', gradeItemId: 'item', slotKey: 'TX1' } as GradeSlotMapping;
  const grade = (values: Partial<StudentGrade>) => ({
    gradeItemId: 'item', studentId: 'student', publishedAt: new Date(),
    publishedEvaluationStatus: 'GRADED', publishedRawScore: 0, maxScoreSnapshot: 20,
    ...values,
  }) as StudentGrade;

  it('excludes unmapped activity and unpublished draft scores', () => {
    expect(projectOfficialSlots(policy, [], [item], [grade({ publishedRawScore: 16 })], 'student').marks.regular[0]).toBeNull();
    expect(projectOfficialSlots(policy, [mapping], [item], [grade({ publishedAt: null, rawScore: 16 })], 'student').marks.regular[0]).toBeNull();
  });

  it('normalizes published scores and preserves a true zero', () => {
    expect(projectOfficialSlots(policy, [mapping], [item], [grade({ publishedRawScore: 16 })], 'student').marks.regular[0]).toBe(8);
    expect(projectOfficialSlots(policy, [mapping], [item], [grade({ publishedRawScore: 0 })], 'student').marks.regular[0]).toBe(0);
  });

  it('does not convert missing, excused or not graded to zero', () => {
    for (const status of ['MISSING', 'EXCUSED', 'NOT_GRADED'] as const) {
      const projected = projectOfficialSlots(policy, [mapping], [item], [grade({
        publishedEvaluationStatus: status, publishedRawScore: null,
      })], 'student');
      expect(projected.marks.regular[0]).toBeNull();
    }
  });

  it('uses the last published snapshot while a new attempt remains draft', () => {
    const pendingRegrade = grade({ publicationStatus: 'DRAFT', rawScore: 19,
      publishedRawScore: 14, sourceAttemptId: 'new-attempt', publishedSourceAttemptId: 'old-attempt' });
    expect(projectOfficialSlots(policy, [mapping], [item], [pendingRegrade], 'student').marks.regular[0]).toBe(7);
  });
});
