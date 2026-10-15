import { BadRequestException, ConflictException } from '@nestjs/common';
import { Assignment, AssignmentRecipient, Submission } from '@prisma/client';
import { recipientCoversMembership } from '../../academic-data/domain/learning-membership';

export type DeadlinePolicy = Pick<
  Assignment,
  'availableFrom' | 'dueAt' | 'cutoffAt' | 'allowLateSubmission'
>;

export function validateDeadlines(policy: DeadlinePolicy) {
  const { availableFrom: from, dueAt: due, cutoffAt: cutoff } = policy;
  if (
    [from, due, cutoff].some((date) => date && !Number.isFinite(date.getTime())) ||
    (from && due && from > due) ||
    (due && cutoff && due > cutoff) ||
    (from && cutoff && from > cutoff)
  )
    throw new BadRequestException('Thời gian phải thỏa mãn: mở bài ≤ hạn nộp ≤ khóa nộp');
}

export function submissionWindow(policy: DeadlinePolicy, now: Date) {
  if (policy.availableFrom && now < policy.availableFrom) return 'NOT_OPEN' as const;
  if (policy.cutoffAt && now >= policy.cutoffAt) return 'CLOSED' as const;
  if (policy.dueAt && now > policy.dueAt)
    return policy.allowLateSubmission ? ('LATE' as const) : ('CLOSED' as const);
  return 'ON_TIME' as const;
}

export function assertSubmissionWindow(policy: DeadlinePolicy, now: Date) {
  const window = submissionWindow(policy, now);
  if (window === 'NOT_OPEN') throw new ConflictException('Bài tập chưa mở nhận bài');
  if (window === 'CLOSED') throw new ConflictException('Đã hết thời gian nhận bài');
  return window === 'LATE';
}

export function recipientState(
  policy: DeadlinePolicy,
  recipient: Pick<AssignmentRecipient, 'excusedAt'>,
  latest: Pick<Submission, 'status' | 'returnedAt'> | null,
  now: Date,
  student = false,
) {
  if (recipient.excusedAt) return 'EXCUSED';
  if (!latest) return submissionWindow(policy, now) === 'CLOSED' ? 'MISSING' : 'NOT_SUBMITTED';
  if (student) return latest.returnedAt ? 'RETURNED' : 'WAITING_FOR_GRADING';
  return latest.status;
}

export function missingBeforeWithdrawal(policy: DeadlinePolicy,
  recipient: { enrollmentId?: string | null; assignedAt?: Date; learningOverride?: unknown },
  membership: { id: string; joinedAt?: Date; deletedAt?: Date | null } | undefined | null) {
  // deletedAt is the proven legacy withdrawal instant, not updatedAt. Rejoining
  // clears it: that missing history cannot be reconstructed from today's rows.
  return !!membership?.deletedAt && recipientCoversMembership(recipient, membership) &&
    submissionWindow(policy, membership.deletedAt) === 'CLOSED';
}

export function assertAttempts(
  policy: Pick<Assignment, 'allowResubmit' | 'maxAttempts'>,
  count: number,
) {
  if (
    (!policy.allowResubmit && count > 0) ||
    (policy.maxAttempts !== null && count >= policy.maxAttempts)
  )
    throw new ConflictException('Đã đạt số lần nộp bài được phép');
}

export function validateScore(score: number, maxScore: number) {
  if (!Number.isFinite(score) || score < 0 || score > maxScore)
    throw new BadRequestException(`Điểm phải từ 0 đến ${maxScore}`);
}
