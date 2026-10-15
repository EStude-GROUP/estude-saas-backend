import { BadRequestException } from '@nestjs/common';

const DAY = 86_400_000;
// Date inputs represent school days in Vietnam, not midnight in the browser's timezone.
export function academicDate(value: string, end = false): Date {
  const dateOnly = /^\d{4}-\d{2}-\d{2}$/.test(value);
  const date = new Date(dateOnly ? `${value}T00:00:00+07:00` : value);
  if (
    dateOnly &&
    Number.isFinite(date.getTime()) &&
    new Date(date.getTime() + 7 * 3_600_000).toISOString().slice(0, 10) !== value
  )
    throw new BadRequestException('Ngày học không tồn tại');
  if (!Number.isFinite(date.getTime())) throw new BadRequestException('Ngày học không hợp lệ');
  return new Date(date.getTime() + (dateOnly && end ? DAY : 0));
}

export function exclusiveEnd(row: { endsAt: Date; dateBoundaryMode?: string | null }): Date {
  return new Date(row.endsAt.getTime() + (row.dateBoundaryMode === 'EXCLUSIVE' ? 0 : 1));
}

export function withinAcademicWindow(
  at: Date,
  row: {
    startsAt: Date;
    endsAt: Date;
    dateBoundaryMode?: string | null;
  },
): boolean {
  return at >= row.startsAt && at < exclusiveEnd(row);
}
