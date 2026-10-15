import { Assignment, ExamAttempt, Submission } from '@prisma/client';
import { submissionWindow } from '../assignments/domain/assignment-rules';

export function assignmentCalendarState(
  assignment: Pick<Assignment, 'availableFrom' | 'dueAt' | 'cutoffAt' | 'allowLateSubmission'>,
  recipient: { excusedAt: Date | null },
  latest: Pick<Submission, 'id'> | null,
  now: Date,
) {
  if (recipient.excusedAt) return 'EXCUSED' as const;
  if (latest) return 'SUBMITTED' as const;
  const window = submissionWindow(assignment, now);
  if (window === 'NOT_OPEN') return 'UPCOMING' as const;
  if (window === 'LATE') return 'OVERDUE' as const;
  if (window === 'CLOSED') return 'CLOSED' as const;
  return 'OPEN' as const;
}

export function examCalendarState(
  startsAt: Date, endsAt: Date, durationMinutes: number,
  attempts: Array<Pick<ExamAttempt, 'status' | 'gradingStatus' | 'startedAt' | 'expiresAt'>>,
  now: Date,
) {
  const active = attempts.some((attempt) => attempt.status === 'IN_PROGRESS' &&
    now < new Date(Math.min(
      attempt.expiresAt?.getTime() ?? attempt.startedAt.getTime() + durationMinutes * 60_000,
      endsAt.getTime(),
    )));
  if (active) return 'IN_PROGRESS' as const;
  // Match AssessmentService.getStudentExamState: an expired in-progress attempt
  // is represented as submitted until the source auto-submit reconciliation runs.
  if (attempts.some((attempt) => attempt.gradingStatus === 'FINALIZED')) return 'FINALIZED' as const;
  if (attempts.length) return 'SUBMITTED' as const;
  if (now < startsAt) return 'UPCOMING' as const;
  if (now >= endsAt) return 'ENDED' as const;
  return 'OPEN' as const;
}
