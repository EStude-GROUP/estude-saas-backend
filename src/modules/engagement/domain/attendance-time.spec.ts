import { BadRequestException } from '@nestjs/common';
import { attendanceDateOnly, attendanceDayRange, attendanceLocalDay } from './attendance-time';

describe('Attendance local-day boundaries', () => {
  it('keeps the date-only key but uses the next midnight in Vietnam as an exclusive cutoff', () => {
    expect(attendanceDateOnly('2026-10-03')).toEqual(new Date('2026-10-03T00:00:00Z'));
    expect(attendanceDayRange('2026-10-03', 'Asia/Ho_Chi_Minh')).toEqual({
      fromUtc: new Date('2026-10-02T17:00:00Z'), toExclusiveUtc: new Date('2026-10-03T17:00:00Z'),
    });
    expect(attendanceLocalDay(new Date('2026-10-03T16:59:59.999Z'), 'Asia/Ho_Chi_Minh')).toBe('2026-10-03');
    expect(attendanceLocalDay(new Date('2026-10-03T17:00:00Z'), 'Asia/Ho_Chi_Minh')).toBe('2026-10-04');
  });
  it.each([
    ['2026-12-31', '2026-12-31T17:00:00Z'],
    ['2024-02-29', '2024-02-29T17:00:00Z'],
    ['2026-02-28', '2026-02-28T17:00:00Z'],
  ])('handles calendar rollover for %s', (day, end) => {
    expect(attendanceDayRange(day, 'Asia/Ho_Chi_Minh').toExclusiveUtc).toEqual(new Date(end));
  });
  it.each(['2026-02-29', '2026-02-30', '2026-13-01', '2026-10-3', 'not-a-date'])('rejects invalid date %s', (day) => {
    expect(() => attendanceDayRange(day)).toThrow(BadRequestException);
  });
  it.each([
    ['2026-03-08', '2026-03-08T05:00:00Z', '2026-03-09T04:00:00Z', 23],
    ['2026-11-01', '2026-11-01T04:00:00Z', '2026-11-02T05:00:00Z', 25],
  ])('does not assume a 24h local day on %s', (day, start, end, hours) => {
    const range = attendanceDayRange(day, 'America/New_York');
    expect(range).toEqual({ fromUtc: new Date(start), toExclusiveUtc: new Date(end) });
    expect(range.toExclusiveUtc.getTime() - range.fromUtc.getTime()).toBe(Number(hours) * 3_600_000);
  });
  it('handles a skipped midnight without shifting the attendance date', () => {
    expect(attendanceDayRange('2018-11-04', 'America/Sao_Paulo')).toEqual({
      fromUtc: new Date('2018-11-04T03:00:00Z'), toExclusiveUtc: new Date('2018-11-05T02:00:00Z'),
    });
  });
  it('rejects a skipped date but accepts the day preceding it', () => {
    expect(() => attendanceDayRange('2011-12-30', 'Pacific/Apia')).toThrow(BadRequestException);
    expect(attendanceDayRange('2011-12-29', 'Pacific/Apia')).toEqual({
      fromUtc: new Date('2011-12-29T10:00:00Z'), toExclusiveUtc: new Date('2011-12-30T10:00:00Z'),
    });
  });
});
