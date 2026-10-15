/** Ordinary THPT curriculum, Circular 22/2021/TT-BGDDT, articles 5–9. */
export type AssessmentMode = 'NUMERIC' | 'COMMENT';
export type Mark = number | 'PASS' | 'FAIL' | null;
export interface GradeMarks {
  regular: Mark[];
  midterm: Mark;
  final: Mark;
}
export interface GradePolicy {
  assessmentMode: AssessmentMode;
  annualPeriods: number;
  specialized: boolean;
}
export interface SubjectOutcome {
  average: number | null;
  assessment: 'PASS' | 'FAIL' | null;
  complete: boolean;
}

export function regularCount(policy: GradePolicy): number {
  if (policy.assessmentMode === 'COMMENT') return 2;
  return (
    (policy.annualPeriods <= 35 ? 2 : policy.annualPeriods <= 70 ? 3 : 4) +
    (policy.specialized ? 1 : 0)
  );
}

export const roundGrade = (value: number): number => Math.round((value + Number.EPSILON) * 10) / 10;

export function validateMarks(policy: GradePolicy, marks: GradeMarks): void {
  if (!marks || !Array.isArray(marks.regular) || marks.regular.length !== regularCount(policy)) {
    throw new Error('Số cột thường xuyên không đúng kế hoạch đánh giá');
  }
  for (const mark of [...marks.regular, marks.midterm, marks.final]) {
    if (mark === null) continue;
    const valid =
      policy.assessmentMode === 'COMMENT'
        ? mark === 'PASS' || mark === 'FAIL'
        : typeof mark === 'number' &&
          Number.isFinite(mark) &&
          mark >= 0 &&
          mark <= 10 &&
          Math.abs(mark * 10 - Math.round(mark * 10)) < 1e-8;
    if (!valid)
      throw new Error(
        'Điểm phải từ 0 đến 10, tối đa một chữ số thập phân; môn nhận xét chỉ nhận Đạt/Chưa đạt',
      );
  }
}

export function semesterOutcome(policy: GradePolicy, marks: GradeMarks | null): SubjectOutcome {
  const pending: SubjectOutcome = { average: null, assessment: null, complete: false };
  if (!marks) return pending;
  validateMarks(policy, marks);
  const values = [...marks.regular, marks.midterm, marks.final];
  // A missing assessment is pending, never an implicit zero or a final failure.
  if (values.some((value) => value === null)) return pending;
  if (policy.assessmentMode === 'COMMENT') {
    return {
      average: null,
      assessment: values.every((value) => value === 'PASS') ? 'PASS' : 'FAIL',
      complete: true,
    };
  }
  const sum = (marks.regular as number[]).reduce((total, mark) => total + Math.round(mark * 10), 0);
  const average =
    Math.round(
      (sum +
        2 * Math.round((marks.midterm as number) * 10) +
        3 * Math.round((marks.final as number) * 10)) /
        (marks.regular.length + 5),
    ) / 10;
  return { average, assessment: null, complete: true };
}

export function annualOutcome(
  mode: AssessmentMode,
  first: SubjectOutcome,
  second: SubjectOutcome,
): SubjectOutcome {
  if (mode === 'COMMENT')
    return { average: null, assessment: second.assessment, complete: second.complete };
  if (!first.complete || !second.complete || first.average === null || second.average === null) {
    return { average: null, assessment: null, complete: false };
  }
  return {
    average: roundGrade((first.average + 2 * second.average) / 3),
    assessment: null,
    complete: true,
  };
}

export type LearningLevel = 'TOT' | 'KHA' | 'DAT' | 'CHUA_DAT' | 'INCOMPLETE';
export function learningLevel(outcomes: SubjectOutcome[]): {
  level: LearningLevel;
  adjusted: boolean;
} {
  if (!outcomes.length || outcomes.some((item) => !item.complete))
    return { level: 'INCOMPLETE', adjusted: false };
  const numeric = outcomes.flatMap((item) => (item.average === null ? [] : [item.average]));
  const failed = outcomes.filter((item) => item.assessment === 'FAIL').length;
  const count = (threshold: number) => numeric.filter((score) => score >= threshold).length;
  const minimum = Math.min(...numeric);
  const raw =
    failed === 0 && minimum >= 6.5 && count(8) >= 6
      ? 3
      : failed === 0 && minimum >= 5 && count(6.5) >= 6
        ? 2
        : failed <= 1 && minimum >= 3.5 && count(5) >= 6
          ? 1
          : 0;
  // Article 9.3: one subject alone reduces the level by at least two levels.
  // Replace that subject by the target threshold, retaining the six-subject rule.
  const adjusted = [3, 2].some(
    (target) =>
      target - raw >= 2 &&
      outcomes.some((_, index) => {
        const remaining = outcomes.filter((__, i) => i !== index);
        const candidate = outcomes[index];
        const scores = remaining.flatMap((item) => (item.average === null ? [] : [item.average]));
        if (candidate.average !== null) scores.push(target === 3 ? 8 : 6.5);
        return (
          remaining.every((item) => item.assessment !== 'FAIL') &&
          scores.every((value) => value >= (target === 3 ? 6.5 : 5)) &&
          scores.filter((value) => value >= (target === 3 ? 8 : 6.5)).length >= 6
        );
      }),
  );
  return {
    level: (['CHUA_DAT', 'DAT', 'KHA', 'TOT'] as const)[raw + (adjusted ? 1 : 0)],
    adjusted,
  };
}
