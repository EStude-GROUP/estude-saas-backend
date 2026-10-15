import { PrismaClient } from '@prisma/client';

const prisma = new PrismaClient();

async function main() {
  const [records, classes, subjects, students, terms, enrollments, assignments, links,
    sessionCount, recipientCount, auditCount] = await Promise.all([
    prisma.attendanceRecord.findMany({ select: { id: true, classId: true, subjectId: true,
      studentId: true, teacherId: true, sessionDate: true, status: true } }),
    prisma.schoolClass.findMany({ select: { id: true, academicYearId: true } }),
    prisma.subject.findMany({ select: { id: true } }),
    prisma.user.findMany({ where: { role: 'STUDENT' }, select: { id: true } }),
    prisma.term.findMany({ select: { id: true, academicYearId: true, startsAt: true, endsAt: true, status: true } }),
    prisma.classStudentEnrollment.findMany({ select: { classId: true, studentId: true,
      isActive: true, joinedAt: true, deletedAt: true } }),
    prisma.subjectTeacherAssignment.count(),
    prisma.parentStudentLink.findMany({ select: { status: true } }),
    prisma.attendanceSession.count(),
    prisma.attendanceSessionRecipient.count(),
    prisma.attendanceAudit.count(),
  ]);
  const classById = new Map(classes.map((item) => [item.id, item]));
  const subjectIds = new Set(subjects.map((item) => item.id));
  const studentIds = new Set(students.map((item) => item.id));
  const group = new Map<string, number>();
  const byStatus: Record<string, number> = {};
  let orphanContext = 0;
  let noTerm = 0;
  let manyTerms = 0;
  let noEnrollment = 0;
  let joinedAfterRecord = 0;
  for (const row of records) {
    byStatus[row.status] = (byStatus[row.status] ?? 0) + 1;
    const key = `${row.classId}:${row.subjectId}:${row.sessionDate.toISOString().slice(0, 10)}`;
    group.set(key, (group.get(key) ?? 0) + 1);
    const schoolClass = classById.get(row.classId);
    if (!schoolClass || !subjectIds.has(row.subjectId) || !studentIds.has(row.studentId)) orphanContext++;
    const candidates = schoolClass ? terms.filter((term) => term.academicYearId === schoolClass.academicYearId &&
      term.startsAt <= row.sessionDate && term.endsAt >= row.sessionDate) : [];
    if (!candidates.length) noTerm++;
    if (candidates.length > 1) manyTerms++;
    const enrollment = enrollments.find((item) => item.classId === row.classId && item.studentId === row.studentId);
    if (!enrollment) noEnrollment++;
    else if (enrollment.joinedAt > row.sessionDate) joinedAfterRecord++;
  }
  const linkStatuses: Record<string, number> = {};
  for (const link of links) linkStatuses[link.status ?? 'LEGACY_NULL'] = (linkStatuses[link.status ?? 'LEGACY_NULL'] ?? 0) + 1;
  process.stdout.write(JSON.stringify({ mode: 'READ_ONLY', attendance: {
    records: records.length, byStatus, distinctClassSubjectDateGroups: group.size,
    largestGroup: Math.max(0, ...group.values()), orphanContext, noTerm,
    manyTerms, noEnrollment, joinedAfterRecord,
    sessions: sessionCount, recipients: recipientCount, audits: auditCount,
  }, context: { classes: classes.length, subjects: subjects.length, students: students.length,
    enrollments: enrollments.length, teacherAssignments: assignments,
    terms: terms.length, termStatuses: terms.reduce((result, term) => {
      result[term.status] = (result[term.status] ?? 0) + 1; return result;
    }, {} as Record<string, number>), parentLinkStatuses: linkStatuses } }, null, 2) + '\n');
}

void main().catch((error: unknown) => {
  process.stderr.write(error instanceof Error ? error.message + '\n' : 'Attendance audit failed\n');
  process.exitCode = 1;
}).finally(() => prisma.$disconnect());
