import { effectiveAssignment, effectiveExam, highestFinalized, requiredInstant, selectedGradeScore } from './learning-exceptions';

describe('Personal learning schedules and highest finalized score', () => {
  const source = { availableFrom: new Date('2026-10-01T01:00:00Z'), dueAt: new Date('2026-10-02T01:00:00Z'),
    cutoffAt: new Date('2026-10-02T02:00:00Z'), allowLateSubmission: true };
  it('uses only the personal deadlines and never mutates the class schedule', () => {
    const personal = effectiveAssignment(source, { dueAt: '2026-10-04T01:00:00Z', cutoffAt: '2026-10-04T02:00:00Z' });
    expect(personal.dueAt?.toISOString()).toBe('2026-10-04T01:00:00.000Z');
    expect(source.dueAt.toISOString()).toBe('2026-10-02T01:00:00.000Z');
    expect(effectiveAssignment(source, null)).toBe(source);
  });
  it.each(['2026-10-03T10:00:00', 'invalid', '', null])('rejects ambiguous time %s', (value) => {
    expect(() => requiredInstant(value)).toThrow();
  });
  it('rejects an inconsistent personal window', () => {
    expect(() => effectiveAssignment(source, { dueAt: '2026-10-04T01:00:00Z', cutoffAt: '2026-10-03T02:00:00Z' })).toThrow();
    expect(() => effectiveExam({ settings: {} }, { startsAt: '2026-10-04T01:00:00Z', endsAt: '2026-10-03T02:00:00Z',
      durationMinutes: 30, attemptsAllowed: 2 })).toThrow();
  });
  it('keeps other exam settings and grants total attempts, not extra attempts', () => {
    const result = effectiveExam({ settings: { accessCode: 'secret', attemptsAllowed: 1 } }, {
      startsAt: '2026-10-04T01:00:00Z', endsAt: '2026-10-04T02:00:00Z', durationMinutes: 30, attemptsAllowed: 2 });
    expect(result.settings).toMatchObject({ accessCode: 'secret', attemptsAllowed: 2, durationMinutes: 30 });
  });
  const attempt = { id: 'a', status: 'SUBMITTED', gradingStatus: 'FINALIZED', score: 8, maxScore: 10,
    submittedAt: new Date('2026-10-01T01:00:00Z') };
  it('keeps an earlier higher finalized score, ignores partial and missing scores', () => {
    expect(highestFinalized([attempt, { ...attempt, id: 'b', score: 4, submittedAt: new Date('2026-10-02') },
      { ...attempt, id: 'c', score: 10, gradingStatus: 'PARTIAL' }, { ...attempt, id: 'd', score: null }])?.id).toBe('a');
  });
  it('accepts finalized zero and compares historical scales, breaking ties deterministically', () => {
    expect(highestFinalized([{ ...attempt, score: 0 }])?.score).toBe(0);
    expect(highestFinalized([attempt, { ...attempt, id: 'z', score: 4, maxScore: 5 }])?.id).toBe('z');
    expect(highestFinalized([{ ...attempt, score: NaN }, { ...attempt, maxScore: 0 }, { ...attempt, score: 11 }])).toBeUndefined();
  });
  it('converts a selected historical scale to the grade item scale without modifying its attempt', () => {
    const selected = { score: 16, maxScore: 20 };
    expect(selectedGradeScore(selected, 10)).toBe(8);
    expect(selected).toEqual({ score: 16, maxScore: 20 });
    expect(() => selectedGradeScore({ score: null, maxScore: 10 }, 10)).toThrow();
  });
});
