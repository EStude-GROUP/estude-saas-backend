import {
  annualOutcome,
  GradeMarks,
  GradePolicy,
  learningLevel,
  regularCount,
  semesterOutcome,
} from './grade-calculation';

const numeric: GradePolicy = { assessmentMode: 'NUMERIC', annualPeriods: 70, specialized: false };
const complete = (average: number) => ({ average, assessment: null, complete: true });
const comment = (assessment: 'PASS' | 'FAIL') => ({ average: null, assessment, complete: true });
const pending = { average: null, assessment: null, complete: false } as const;

describe('THPT Circular 22 grade rules', () => {
  it.each([
    [35, 2],
    [36, 3],
    [70, 3],
    [71, 4],
    [105, 4],
  ])('requires the correct regular columns for %i annual periods', (annualPeriods, expected) => {
    expect(regularCount({ ...numeric, annualPeriods })).toBe(expected);
  });
  it('adds a specialized assessment only in its configured semester', () => {
    expect(regularCount({ ...numeric, specialized: true })).toBe(4);
  });
  it('weights each regular assessment separately, midterm twice and final three times', () => {
    expect(semesterOutcome(numeric, { regular: [8, 7, 9], midterm: 6, final: 8 })).toEqual(
      complete(7.5),
    );
    expect(semesterOutcome(numeric, { regular: [0, 0, 0], midterm: 0, final: 0 })).toEqual(
      complete(0),
    );
  });
  it('does not replace missing data with zero or average only available marks', () => {
    expect(semesterOutcome(numeric, { regular: [8, null, 9], midterm: 6, final: 8 })).toEqual(
      pending,
    );
    expect(semesterOutcome(numeric, null)).toEqual(pending);
  });
  it('rounds a midpoint once to one decimal', () => {
    expect(
      semesterOutcome(numeric, { regular: [7.2, 7.2, 7.2], midterm: 7.1, final: 7.4 }),
    ).toEqual(complete(7.3));
    expect(annualOutcome('NUMERIC', complete(7.1), complete(8))).toEqual(complete(7.7));
    expect(annualOutcome('NUMERIC', pending, complete(8))).toEqual(pending);
  });
  it.each([-1, 10.1, 8.25, Number.NaN, Infinity, '8', 'PASS', undefined])(
    'rejects invalid numeric mark %s',
    (mark) => {
      expect(() =>
        semesterOutcome(numeric, { regular: [mark, 8, 8], midterm: 8, final: 8 } as GradeMarks),
      ).toThrow();
    },
  );
  it('rejects an extra or missing column', () => {
    expect(() => semesterOutcome(numeric, { regular: [8, 8], midterm: 8, final: 8 })).toThrow();
  });
  it('requires all four comment assessments to pass and uses HKII for the year', () => {
    const policy: GradePolicy = { ...numeric, assessmentMode: 'COMMENT' };
    expect(
      semesterOutcome(policy, { regular: ['PASS', 'PASS'], midterm: 'PASS', final: 'PASS' }),
    ).toEqual(comment('PASS'));
    expect(
      semesterOutcome(policy, { regular: ['FAIL', 'PASS'], midterm: 'PASS', final: 'PASS' }),
    ).toEqual(comment('FAIL'));
    expect(
      semesterOutcome(policy, { regular: [null, 'PASS'], midterm: 'PASS', final: 'PASS' }),
    ).toEqual(pending);
    expect(annualOutcome('COMMENT', comment('FAIL'), comment('PASS'))).toEqual(comment('PASS'));
  });
  it('classifies all subjects, never an overall average', () => {
    expect(
      learningLevel([
        ...Array.from({ length: 6 }, () => complete(8)),
        complete(6.5),
        comment('PASS'),
      ]),
    ).toEqual({ level: 'TOT', adjusted: false });
    expect(
      learningLevel([
        ...Array.from({ length: 6 }, () => complete(6.5)),
        complete(5),
        comment('PASS'),
      ]).level,
    ).toBe('KHA');
    expect(
      learningLevel([
        ...Array.from({ length: 6 }, () => complete(5)),
        complete(3.5),
        comment('FAIL'),
      ]).level,
    ).toBe('DAT');
    expect(learningLevel(Array.from({ length: 5 }, () => complete(9))).level).toBe('CHUA_DAT');
    expect(learningLevel([complete(9), pending]).level).toBe('INCOMPLETE');
    expect(learningLevel([]).level).toBe('INCOMPLETE');
  });
  it('adjusts only one adjacent level when exactly one subject causes a two-level fall', () => {
    const good = Array.from({ length: 6 }, () => complete(8));
    expect(learningLevel([...good, complete(4)])).toEqual({ level: 'KHA', adjusted: true });
    expect(learningLevel([...good, complete(2)])).toEqual({ level: 'DAT', adjusted: true });
    expect(learningLevel([...good, complete(2), comment('FAIL')])).toEqual({
      level: 'CHUA_DAT',
      adjusted: false,
    });
  });
});
