import {
  assertAttempts,
  assertSubmissionWindow,
  recipientState,
  submissionWindow,
  validateDeadlines,
  validateScore,
} from './assignment-rules';

const date = (value: string) => new Date(`2026-10-01T${value}Z`);
const policy = {
  availableFrom: date('08:00:00'),
  dueAt: date('09:00:00'),
  cutoffAt: date('10:00:00'),
  allowLateSubmission: true,
};

describe('Assignment server deadline rules', () => {
  it.each([
    ['07:59:59', 'NOT_OPEN'],
    ['08:00:00', 'ON_TIME'],
    ['08:59:59', 'ON_TIME'],
    ['09:00:00', 'ON_TIME'],
    ['09:00:01', 'LATE'],
    ['09:59:59', 'LATE'],
    ['10:00:00', 'CLOSED'],
    ['10:00:01', 'CLOSED'],
  ])('at server time %s the state is %s', (time, expected) => {
    expect(submissionWindow(policy, date(time))).toBe(expected);
  });
  it('due is inclusive down to a millisecond', () => {
    expect(submissionWindow(policy, date('09:00:00.001'))).toBe('LATE');
  });
  it('does not accept late work when allowLateSubmission is false', () => {
    expect(submissionWindow({ ...policy, allowLateSubmission: false }, date('09:00:01'))).toBe(
      'CLOSED',
    );
  });
  it('null times mean immediately open, no late classification, no cutoff', () => {
    expect(
      submissionWindow(
        { availableFrom: null, dueAt: null, cutoffAt: null, allowLateSubmission: false },
        date('23:59:59'),
      ),
    ).toBe('ON_TIME');
  });
  it('a cutoff without due still closes work', () => {
    expect(submissionWindow({ ...policy, dueAt: null }, date('10:00:00'))).toBe('CLOSED');
  });
  it('a due without cutoff permits late work indefinitely if allowed', () => {
    expect(submissionWindow({ ...policy, cutoffAt: null }, date('23:59:59'))).toBe('LATE');
  });
  it.each([
    { ...policy, dueAt: date('07:59:59') },
    { ...policy, cutoffAt: date('08:59:59') },
    { ...policy, dueAt: null, cutoffAt: date('07:59:59') },
    { ...policy, availableFrom: new Date('invalid') },
  ])('rejects invalid time ordering or dates', (input) => {
    expect(() => validateDeadlines(input)).toThrow();
  });
  it('permits equal boundaries', () => {
    expect(() =>
      validateDeadlines({ ...policy, cutoffAt: policy.dueAt, availableFrom: policy.dueAt }),
    ).not.toThrow();
  });
  it('assertion rejects unopened and closed work', () => {
    expect(() => assertSubmissionWindow(policy, date('07:59:59'))).toThrow();
    expect(() => assertSubmissionWindow(policy, date('10:00:00'))).toThrow();
  });
  it('missing and unsubmitted are distinct states, never scores', () => {
    expect(recipientState(policy, { excusedAt: null }, null, date('09:59:59'))).toBe(
      'NOT_SUBMITTED',
    );
    expect(recipientState(policy, { excusedAt: null }, null, date('10:00:00'))).toBe('MISSING');
  });
  it('excused is never missing even after cutoff', () => {
    expect(recipientState(policy, { excusedAt: date('08:00:00') }, null, date('10:00:01'))).toBe(
      'EXCUSED',
    );
  });
  it('student cannot infer a draft grade from state', () => {
    expect(
      recipientState(
        policy,
        { excusedAt: null },
        { status: 'GRADED_DRAFT', returnedAt: null },
        date('09:00:00'),
        true,
      ),
    ).toBe('WAITING_FOR_GRADING');
  });
  it('previously returned result remains visible during a correction draft', () => {
    expect(
      recipientState(
        policy,
        { excusedAt: null },
        { status: 'GRADED_DRAFT', returnedAt: date('09:00:00') },
        date('10:00:00'),
        true,
      ),
    ).toBe('RETURNED');
  });
  it.each([-1, 10.01, Number.NaN, Number.POSITIVE_INFINITY])(
    'rejects invalid score %s',
    (score) => {
      expect(() => validateScore(score, 10)).toThrow();
    },
  );
  it.each([0, 5.25, 10])('accepts actual grade %s', (score) => {
    expect(() => validateScore(score, 10)).not.toThrow();
  });
  it('no resubmit means only one attempt', () => {
    expect(() => assertAttempts({ allowResubmit: false, maxAttempts: null }, 1)).toThrow();
  });
  it('maxAttempts is inclusive of existing attempts', () => {
    expect(() => assertAttempts({ allowResubmit: true, maxAttempts: 3 }, 2)).not.toThrow();
    expect(() => assertAttempts({ allowResubmit: true, maxAttempts: 3 }, 3)).toThrow();
  });
  it('null maxAttempts permits unlimited deliberate attempts', () => {
    expect(() => assertAttempts({ allowResubmit: true, maxAttempts: null }, 1000)).not.toThrow();
  });
});
