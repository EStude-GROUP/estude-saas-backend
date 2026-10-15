import { BadRequestException } from '@nestjs/common';
import { assignmentCalendarState, examCalendarState } from './calendar-state';
import { calendarDay, calendarRange } from './calendar-time';

const date = (value: string) => new Date(value);
const assignment = {
  availableFrom: date('2026-10-01T01:00:00.000Z'),
  dueAt: date('2026-10-02T16:59:00.000Z'),
  cutoffAt: date('2026-10-03T16:59:00.000Z'),
  allowLateSubmission: true,
};

describe('Calendar timezone and source state', () => {
  it('uses inclusive local dates and exclusive next midnight at Vietnam UTC boundary', () => {
    const range = calendarRange('2026-10-01', '2026-10-31');
    expect(range.fromUtc.toISOString()).toBe('2026-09-30T17:00:00.000Z');
    expect(range.toExclusiveUtc.toISOString()).toBe('2026-10-31T17:00:00.000Z');
    expect(calendarDay(date('2026-09-30T17:00:00.000Z'))).toBe('2026-10-01');
    expect(calendarDay(date('2026-09-30T16:59:59.999Z'))).toBe('2026-09-30');
    expect(() => calendarRange('2026-02-30', '2026-03-01')).toThrow(BadRequestException);
    expect(() => calendarRange('2026-10-01', '2027-01-01')).toThrow(BadRequestException);
  });

  it('derives assignment opening, late, closed and submitted from source policy', () => {
    const recipient = { excusedAt: null };
    expect(assignmentCalendarState(assignment, recipient, null, date('2026-10-01T00:00:00Z'))).toBe('UPCOMING');
    expect(assignmentCalendarState(assignment, recipient, null, date('2026-10-01T01:00:00Z'))).toBe('OPEN');
    expect(assignmentCalendarState(assignment, recipient, null, date('2026-10-02T17:00:00Z'))).toBe('OVERDUE');
    expect(assignmentCalendarState(assignment, recipient, null, date('2026-10-03T16:59:00Z'))).toBe('CLOSED');
    expect(assignmentCalendarState(assignment, recipient, { id: 'submitted' }, date('2026-10-04T00:00:00Z'))).toBe('SUBMITTED');
  });

  it('uses the exam window, not duration, and recognizes own attempt/finalization', () => {
    const start = date('2026-10-01T16:30:00Z');
    const end = date('2026-10-02T18:00:00Z');
    expect(examCalendarState(start, end, 30, [], date('2026-10-01T16:00:00Z'))).toBe('UPCOMING');
    expect(examCalendarState(start, end, 30, [], date('2026-10-02T17:00:00Z'))).toBe('OPEN');
    expect(examCalendarState(start, end, 30, [], date('2026-10-02T18:00:00Z'))).toBe('ENDED');
    const progress = { status: 'IN_PROGRESS' as const, gradingStatus: null,
      startedAt: date('2026-10-02T17:00:00Z'), expiresAt: date('2026-10-02T17:30:00Z') };
    expect(examCalendarState(start, end, 30, [progress], date('2026-10-02T17:10:00Z'))).toBe('IN_PROGRESS');
    expect(examCalendarState(start, end, 30, [progress], date('2026-10-02T17:40:00Z'))).toBe('SUBMITTED');
    expect(examCalendarState(start, end, 30, [progress], date('2026-10-02T18:00:00Z'))).toBe('SUBMITTED');
    expect(examCalendarState(start, end, 30, [{ ...progress, status: 'SUBMITTED' }], date('2026-10-02T17:10:00Z'))).toBe('SUBMITTED');
    expect(examCalendarState(start, end, 30, [{ ...progress, status: 'SUBMITTED',
      gradingStatus: 'FINALIZED' }], date('2026-10-02T17:10:00Z'))).toBe('FINALIZED');
  });
});
