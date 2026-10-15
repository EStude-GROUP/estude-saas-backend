import { PrismaClient } from '@prisma/client';

const prisma = new PrismaClient();
async function main() {
  const [assignments, exams, assignmentRecipients, examRecipients] = await Promise.all([
    prisma.assignment.findMany({ select: { status: true, dueAt: true,
      availableFrom: true, cutoffAt: true, deletedAt: true } }),
    prisma.exam.findMany({ select: { kind: true, status: true, published: true,
      archivedAt: true, deletedAt: true, audienceProvenance: true, settings: true } }),
    prisma.assignmentRecipient.count(),
    prisma.examRecipient.count(),
  ]);
  const examTime = { canonical: 0, nonCanonical: 0, invalid: 0 };
  for (const exam of exams.filter((row) => row.kind !== 'STUDY_COACH')) {
    const settings = exam.settings && typeof exam.settings === 'object' &&
      !Array.isArray(exam.settings) ? exam.settings as Record<string, unknown> : {};
    const startsAt = settings.startsAt;
    const endsAt = settings.endsAt;
    if (typeof startsAt !== 'string' || typeof endsAt !== 'string' ||
      !Number.isFinite(Date.parse(startsAt)) || !Number.isFinite(Date.parse(endsAt))) {
      examTime.invalid++;
    } else if (new Date(startsAt).toISOString() === startsAt &&
      new Date(endsAt).toISOString() === endsAt) examTime.canonical++;
    else examTime.nonCanonical++;
  }
  process.stdout.write(JSON.stringify({ mode: 'READ_ONLY',
    assignment: { total: assignments.length, withDueAt: assignments.filter((row) => row.dueAt).length,
      published: assignments.filter((row) => row.status === 'PUBLISHED' && !row.deletedAt).length,
      archived: assignments.filter((row) => row.status === 'ARCHIVED').length,
      withAvailableFrom: assignments.filter((row) => row.availableFrom).length,
      withCutoffAt: assignments.filter((row) => row.cutoffAt).length,
      recipients: assignmentRecipients },
    exam: { total: exams.length,
      assigned: exams.filter((row) => row.kind !== 'STUDY_COACH').length,
      publishedAssigned: exams.filter((row) => row.kind !== 'STUDY_COACH' && row.published &&
        !row.archivedAt && !row.deletedAt && row.status !== 'ARCHIVED').length,
      archived: exams.filter((row) => row.archivedAt || row.status === 'ARCHIVED').length,
      snapshotAudience: exams.filter((row) => row.audienceProvenance === 'SNAPSHOT').length,
      legacyAudience: exams.filter((row) => row.audienceProvenance === 'LEGACY_UNKNOWN').length,
      recipients: examRecipients, assignedTimeFormat: examTime },
  }, null, 2) + '\n');
}
void main().catch((error: unknown) => {
  process.stderr.write(error instanceof Error ? error.message + '\n' : 'Calendar audit failed\n');
  process.exitCode = 1;
}).finally(() => prisma.$disconnect());
