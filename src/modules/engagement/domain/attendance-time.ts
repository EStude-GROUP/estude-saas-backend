import { BadRequestException } from '@nestjs/common';

export const ATTENDANCE_TIME_ZONE = process.env.ATTENDANCE_TIME_ZONE || 'Asia/Ho_Chi_Minh';
const formatters = new Map<string, Intl.DateTimeFormat>();

export function attendanceDateOnly(value: string): Date {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) throw new BadRequestException('Ngày điểm danh phải là YYYY-MM-DD');
  const date = new Date(`${value}T00:00:00.000Z`);
  if (!Number.isFinite(date.getTime()) || date.toISOString().slice(0, 10) !== value)
    throw new BadRequestException('Ngày điểm danh không hợp lệ');
  return date;
}

export function attendanceLocalDay(value: Date, timeZone = ATTENDANCE_TIME_ZONE): string {
  let formatter = formatters.get(timeZone);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat('en-US', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' });
    formatters.set(timeZone, formatter);
  }
  const parts = Object.fromEntries(formatter.formatToParts(value).map((part) => [part.type, part.value]));
  return `${parts.year.padStart(4, '0')}-${parts.month}-${parts.day}`;
}

// Find the first instant of a local date instead of adding 24h to a UTC key.
// This also handles 23/25-hour DST days and dates whose midnight is skipped.
function localDayStart(day: string, timeZone: string, exact = true): Date {
  const key = attendanceDateOnly(day).getTime();
  let first = key - 36 * 3_600_000;
  let last = key + 36 * 3_600_000;
  while (first < last) {
    const middle = Math.floor((first + last) / 2);
    if (attendanceLocalDay(new Date(middle), timeZone) < day) first = middle + 1;
    else last = middle;
  }
  if (exact && attendanceLocalDay(new Date(first), timeZone) !== day)
    throw new BadRequestException('Ngày điểm danh không tồn tại trong múi giờ của trường');
  return new Date(first);
}

export function attendanceDayRange(day: string, timeZone = ATTENDANCE_TIME_ZONE) {
  const key = attendanceDateOnly(day);
  const next = new Date(key.getTime() + 86_400_000).toISOString().slice(0, 10);
  return { fromUtc: localDayStart(day, timeZone), toExclusiveUtc: localDayStart(next, timeZone, false) };
}
