import { BadRequestException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { DeadlinePolicy, validateDeadlines } from '../assignments/domain/assignment-rules';

export function exceptionObject(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};
}
export function requiredInstant(value: unknown): Date {
  if (typeof value !== 'string' || !/(Z|[+-]\d{2}:\d{2})$/.test(value) || !Number.isFinite(Date.parse(value)))
    throw new BadRequestException('Thời gian ngoại lệ phải có múi giờ rõ ràng');
  return new Date(value);
}
export function effectiveAssignment<T extends DeadlinePolicy>(source: T, override: unknown): T {
  const config = exceptionObject(override);
  if (!Object.keys(config).length) return source;
  const result = { ...source,
    dueAt: requiredInstant(config.dueAt), cutoffAt: requiredInstant(config.cutoffAt),
  };
  validateDeadlines(result);
  return result;
}
export function effectiveExam<T extends { settings: Prisma.JsonValue }>(source: T, override: unknown): T {
  const config = exceptionObject(override);
  if (!Object.keys(config).length) return source;
  const startsAt = requiredInstant(config.startsAt), endsAt = requiredInstant(config.endsAt);
  if (startsAt >= endsAt || !Number.isInteger(config.durationMinutes) || Number(config.durationMinutes) < 1 ||
    !Number.isInteger(config.attemptsAllowed) || Number(config.attemptsAllowed) < 1)
    throw new BadRequestException('Lịch riêng đã lưu không hợp lệ; cần giáo viên rà soát');
  return { ...source, settings: { ...exceptionObject(source.settings),
    startsAt: startsAt.toISOString(), endsAt: endsAt.toISOString(),
    durationMinutes: config.durationMinutes as number, attemptsAllowed: config.attemptsAllowed as number,
  } };
}

// Current exam maxima are immutable after participation. Compare normalized
// scores for historical scales; never interpret null/partial grades as zero.
export function highestFinalized<T extends { id: string; status: string; gradingStatus?: string | null;
  score: number | null; maxScore: number | null; submittedAt: Date | null }>(attempts: T[]): T | undefined {
  return attempts.filter((row) => row.status === 'SUBMITTED' && row.gradingStatus === 'FINALIZED' &&
    row.score !== null && Number.isFinite(row.score) && row.score >= 0 &&
    row.maxScore !== null && Number.isFinite(row.maxScore) && row.maxScore > 0 && row.score <= row.maxScore)
    .sort((a, b) => (b.score! / b.maxScore!) - (a.score! / a.maxScore!) ||
      (b.submittedAt?.getTime() ?? 0) - (a.submittedAt?.getTime() ?? 0) || b.id.localeCompare(a.id))[0];
}

export function selectedGradeScore(attempt: { score: number | null; maxScore: number | null }, itemMaxScore: number): number {
  if (attempt.score === null || attempt.maxScore === null || !Number.isFinite(attempt.score) ||
    !Number.isFinite(attempt.maxScore) || attempt.maxScore <= 0 || attempt.score < 0 || attempt.score > attempt.maxScore ||
    !Number.isFinite(itemMaxScore) || itemMaxScore <= 0)
    throw new BadRequestException('Lượt làm thiếu thang điểm hợp lệ; không tự coi là điểm không');
  return Math.round(attempt.score / attempt.maxScore * itemMaxScore * 100) / 100;
}
