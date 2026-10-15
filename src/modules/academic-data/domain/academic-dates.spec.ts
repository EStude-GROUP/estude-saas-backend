import { academicDate, exclusiveEnd, withinAcademicWindow } from './academic-dates';
describe('Vietnam school calendar days', () => {
  it('includes the whole last school day and excludes the following day', () => {
    const row = {
      startsAt: academicDate('2026-09-01'),
      endsAt: academicDate('2027-01-15', true),
      dateBoundaryMode: 'EXCLUSIVE',
    };
    expect(row.startsAt.toISOString()).toBe('2026-08-31T17:00:00.000Z');
    expect(withinAcademicWindow(new Date('2027-01-15T23:59:59+07:00'), row)).toBe(true);
    expect(withinAcademicWindow(new Date('2027-01-16T00:00:00+07:00'), row)).toBe(false);
  });
  it('preserves inclusive legacy timestamps and rejects impossible dates', () => {
    const end = new Date('2026-01-01T00:00:00Z');
    expect(exclusiveEnd({ endsAt: end }).getTime()).toBe(end.getTime() + 1);
    expect(() => academicDate('2026-02-31')).toThrow('không tồn tại');
  });
});
