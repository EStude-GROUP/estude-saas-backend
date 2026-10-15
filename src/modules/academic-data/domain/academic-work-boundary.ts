import { ConflictException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { effectiveAssignment } from '../../calendar/learning-exceptions';
import { assertExamsSettled } from './exam-academic-boundary';
import { recipientCoversMembership } from './learning-membership';

// All callers write the affected Year/Term documents before checking work.
// Include archived/deleted sources: hiding a source cannot cancel grading work.
export async function assertAcademicWorkSettled(db: Prisma.TransactionClient, termIds: string[],
  academicYearIds: string[], wholeYear = false, requireResults = true) {
  await assertExamsSettled(db, termIds, academicYearIds, wholeYear, requireResults);
  const scope = { OR: [
    { termId: { in: termIds } },
    ...(wholeYear ? [{ lesson: { topic: { schoolClass: { academicYearId: { in: academicYearIds } } } } }] : []),
  ] };
  const assignments = await db.assignment.findMany({ where: scope,
    include: { recipients: true, lesson: { select: { topic: { select: { classId: true } } } } } });
  const ids = assignments.map((row) => row.id);
  if (requireResults && ids.length && await db.submission.count({ where: { assignmentId: { in: ids },
    status: { not: 'RETURNED' } } }))
    throw new ConflictException('Chưa thể khóa/kết thúc học kỳ: còn bài tập chưa chấm hoặc chưa trả kết quả');
  const enrolled = await db.classStudentEnrollment.findMany({ where: {
    classId: { in: [...new Set(assignments.map((row) => row.lesson.topic.classId))] }, isActive: true,
    OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
  }, select: { id: true, joinedAt: true, classId: true, studentId: true } });
  const now = new Date();
  for (const row of assignments) {
    if (row.status !== 'PUBLISHED' || row.deletedAt) continue;
    for (const recipient of row.recipients) {
      if (recipient.excusedAt || !recipientCoversMembership(recipient, enrolled.find((member) =>
        member.classId === row.lesson.topic.classId && member.studentId === recipient.studentId)) ||
        (!row.allowResubmit && recipient.lastAttemptNumber > 0) ||
        (row.maxAttempts !== null && recipient.lastAttemptNumber >= row.maxAttempts)) continue;
      const effective = effectiveAssignment(row, recipient.learningOverride);
      // A future opening also represents unfinished work. No finite cutoff for
      // late submission means an explicit close is required, not an inferred end.
      const closing = effective.allowLateSubmission ? effective.cutoffAt :
        [effective.dueAt, effective.cutoffAt].filter((at): at is Date => !!at)
          .sort((a, b) => a.getTime() - b.getTime())[0];
      if (!closing || !Number.isFinite(closing.getTime()) || closing > now)
        throw new ConflictException('Chưa thể khóa/kết thúc học kỳ: còn bài tập hoặc lịch riêng đang/sắp nhận bài');
    }
  }
  const classIds = wholeYear ? (await db.schoolClass.findMany({ where: {
    academicYearId: { in: academicYearIds } }, select: { id: true } })).map((row) => row.id) : [];
  if (requireResults && await db.attendanceSession.count({ where: { OR: [
    { termId: { in: termIds } }, ...(wholeYear ? [{ classId: { in: classIds } }] : []),
  ], status: { not: 'FINALIZED' } } }))
    throw new ConflictException('Chưa thể khóa/kết thúc học kỳ: còn buổi điểm danh chưa chốt');
  const items = await db.gradeItem.findMany({ where: { OR: [
    { termId: { in: termIds } }, ...(wholeYear ? [{ academicYearId: { in: academicYearIds } }] : []),
  ] }, select: { id: true } });
  if (requireResults && items.length && await db.studentGrade.count({ where: {
    gradeItemId: { in: items.map((row) => row.id) }, OR: [
      { publicationStatus: { not: 'PUBLISHED' } }, { publishedAt: null }, { publishedAt: { isSet: false } },
    ],
  } })) throw new ConflictException('Chưa thể khóa/kết thúc học kỳ: còn điểm hoặc kết quả điều chỉnh chưa trả cho học sinh');
}
