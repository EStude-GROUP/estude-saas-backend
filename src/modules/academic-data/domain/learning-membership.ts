import { exceptionObject } from '../../calendar/learning-exceptions';

// A reactivated legacy enrollment may reuse the same ID; joinedAt identifies
// its new interval. Only an explicit new grant can restore the old audience.
export function recipientCoversMembership(recipient: { enrollmentId?: string | null; assignedAt?: Date;
  learningOverride?: unknown }, enrollment: { id: string; joinedAt?: Date } | null | undefined) {
  if (!enrollment || !recipient.enrollmentId || recipient.enrollmentId !== enrollment.id) return false;
  const grantedAt = exceptionObject(recipient.learningOverride).grantedAt;
  const at = typeof grantedAt === 'string' ? new Date(grantedAt) : recipient.assignedAt;
  return !!at && Number.isFinite(at.getTime()) && !!enrollment.joinedAt && enrollment.joinedAt <= at;
}
