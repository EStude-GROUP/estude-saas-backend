import { BadRequestException } from '@nestjs/common';

export const CALENDAR_TIME_ZONE = process.env.CALENDAR_TIME_ZONE || 'Asia/Ho_Chi_Minh';
const DAY_MS = 86_400_000;
const formatter = new Intl.DateTimeFormat('en-US', {
  timeZone: CALENDAR_TIME_ZONE, year: 'numeric', month: '2-digit', day: '2-digit',
  hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23',
});

export function calendarDay(value: Date): string {
  const parts = Object.fromEntries(formatter.formatToParts(value).map((part) => [part.type, part.value]));
  return `${parts.year}-${parts.month}-${parts.day}`;
}

function wallClockAsUtc(value: Date): number {
  const parts = Object.fromEntries(formatter.formatToParts(value).map((part) => [part.type, part.value]));
  return Date.UTC(Number(parts.year), Number(parts.month) - 1, Number(parts.day),
    Number(parts.hour), Number(parts.minute), Number(parts.second));
}

export function localMidnightUtc(day: string): Date {
  const wanted = Date.parse(`${day}T00:00:00.000Z`);
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day) || !Number.isFinite(wanted) ||
    new Date(wanted).toISOString().slice(0, 10) !== day)
    throw new BadRequestException('Ngày Calendar phải là YYYY-MM-DD hợp lệ');
  let instant = wanted;
  for (let attempt = 0; attempt < 3; attempt++)
    instant += wanted - wallClockAsUtc(new Date(instant));
  if (calendarDay(new Date(instant)) !== day)
    throw new BadRequestException('Không xác định được ngày theo timezone Calendar');
  return new Date(instant);
}

export function calendarRange(from: string, to: string) {
  const first = Date.parse(`${from}T00:00:00.000Z`);
  const last = Date.parse(`${to}T00:00:00.000Z`);
  localMidnightUtc(from);
  localMidnightUtc(to);
  const days = Math.round((last - first) / DAY_MS) + 1;
  if (days < 1 || days > 62)
    throw new BadRequestException('Khoảng Calendar phải từ 1 đến 62 ngày');
  const nextDay = new Date(last + DAY_MS).toISOString().slice(0, 10);
  return { fromUtc: localMidnightUtc(from), toExclusiveUtc: localMidnightUtc(nextDay), days };
}
