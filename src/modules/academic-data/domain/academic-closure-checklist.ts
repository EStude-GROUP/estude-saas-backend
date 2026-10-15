import { Prisma } from '@prisma/client';
import { ASSIGNED_EXAM_WHERE } from '../../assessment/domain/assigned-exam';
import { effectiveAssignment, exceptionObject } from '../../calendar/learning-exceptions';
import { recipientCoversMembership } from './learning-membership';

export async function academicClosureChecklist(
  db: Prisma.TransactionClient,
  termId: string,
  yearId: string,
  lock: boolean,
) {
  const classes = await db.schoolClass.findMany({
    where: { academicYearId: yearId },
    select: { id: true },
  });
  const exams = await db.exam.findMany({
    where: {
      AND: [
        ASSIGNED_EXAM_WHERE,
        {
          OR: [
            { termId },
            {
              classId: { in: classes.map((c) => c.id) },
              OR: [{ termId: null }, { termId: { isSet: false } }],
            },
          ],
        },
      ],
    },
    select: {
      id: true,
      title: true,
      status: true,
      published: true,
      archivedAt: true,
      resultStatus: true,
      settings: true,
      recipients: true,
    },
  });
  const assignments = await db.assignment.findMany({
    where: { termId },
    include: { recipients: true, lesson: { select: { topic: { select: { classId: true } } } } },
  });
  const members = await db.classStudentEnrollment.findMany({
    where: { classId: { in: classes.map((c) => c.id) }, isActive: true },
    select: { id: true, joinedAt: true, classId: true, studentId: true },
  });
  const examIds = exams.map((e) => e.id),
    assignmentIds = assignments.map((a) => a.id);
  const [attempts, submissions, sessions, items, openCourses, reviews] = await Promise.all([
    db.examAttempt.findMany({
      where: { examId: { in: examIds } },
      select: { examId: true, status: true, gradingStatus: true },
    }),
    db.submission.findMany({
      where: { assignmentId: { in: assignmentIds }, status: { not: 'RETURNED' } },
      select: { assignmentId: true },
    }),
    db.attendanceSession.findMany({
      where: { termId, status: { not: 'FINALIZED' } },
      select: { id: true },
    }),
    db.gradeItem.findMany({
      where: { termId },
      select: { id: true, title: true, sourceType: true, sourceId: true },
    }),
    db.courseOffering.count({ where: { termId, status: 'OPEN' } }),
    db.examStudentTeacherReview.findMany({
      where: { examId: { in: examIds }, status: 'DRAFT' },
      select: { examId: true },
    }),
  ]);
  const grades = lock
    ? await db.studentGrade.findMany({
        where: {
          gradeItemId: { in: items.map((i) => i.id) },
          OR: [
            { publicationStatus: { not: 'PUBLISHED' } },
            { publishedAt: null },
            { publishedAt: { isSet: false } },
          ],
        },
        select: { gradeItemId: true },
      })
    : [];
  const issues: Array<{
    code: string;
    message: string;
    count: number;
    sources: Array<{ id: string; title: string; type: string }>;
  }> = [];
  const add = (
    code: string,
    message: string,
    sources: Array<{ id: string; title: string; type: string }>,
    count = sources.length,
  ) => {
    if (count) issues.push({ code, message, count, sources });
  };
  const examSource = (e: (typeof exams)[number]) => ({ id: e.id, title: e.title, type: 'EXAM' });
  const assignmentSource = (a: (typeof assignments)[number]) => ({
    id: a.id,
    title: a.title,
    type: 'ASSIGNMENT',
  });
  add(
    'RUNNING_EXAMS',
    'Bài kiểm tra còn lượt đang làm',
    exams
      .filter((e) => attempts.some((a) => a.examId === e.id && a.status === 'IN_PROGRESS'))
      .map(examSource),
  );
  const now = new Date();
  add(
    'EXAM_WINDOWS',
    'Lịch kiểm tra hoặc lịch riêng chưa kết thúc',
    exams
      .filter((e) => {
        if (!e.published || e.archivedAt || ['DRAFT', 'ARCHIVED'].includes(e.status)) return false;
        const end = exceptionObject(e.settings).endsAt;
        return (
          typeof end !== 'string' ||
          !Number.isFinite(Date.parse(end)) ||
          new Date(end) > now ||
          e.recipients.some((r) => {
            if (!r.learningOverride) return false;
            const personalEnd = exceptionObject(r.learningOverride).endsAt;
            return (
              typeof personalEnd !== 'string' ||
              !Number.isFinite(Date.parse(personalEnd)) ||
              new Date(personalEnd) > now
            );
          })
        );
      })
      .map(examSource),
  );
  add(
    'ASSIGNMENT_WINDOWS',
    'Bài tập còn nhận bài hoặc còn lịch riêng',
    assignments
      .filter(
        (a) =>
          a.status === 'PUBLISHED' &&
          !a.deletedAt &&
          a.recipients.some((r) => {
            if (
              r.excusedAt ||
              !recipientCoversMembership(
                r,
                members.find(
                  (m) => m.classId === a.lesson.topic.classId && m.studentId === r.studentId,
                ),
              ) ||
              (!a.allowResubmit && r.lastAttemptNumber > 0) ||
              (a.maxAttempts !== null && r.lastAttemptNumber >= a.maxAttempts)
            )
              return false;
            const effective = effectiveAssignment(a, r.learningOverride);
            const close = effective.allowLateSubmission
              ? effective.cutoffAt
              : [effective.dueAt, effective.cutoffAt]
                  .filter((d): d is Date => !!d)
                  .sort((x, y) => x.getTime() - y.getTime())[0];
            return !close || close > now;
          }),
      )
      .map(assignmentSource),
  );
  add('OPEN_COURSES', 'Lớp môn học đang mở cần được đóng', [], openCourses);
  if (lock) {
    add(
      'EXAM_GRADING',
      'Bài kiểm tra chưa chấm xong hoặc chưa công bố',
      exams
        .filter((e) =>
          attempts.some(
            (a) =>
              a.examId === e.id &&
              a.status === 'SUBMITTED' &&
              (a.gradingStatus !== 'FINALIZED' || e.resultStatus !== 'PUBLISHED'),
          ),
        )
        .map(examSource),
    );
    add(
      'EXAM_REVIEWS',
      'Nhận xét bài kiểm tra chưa công bố',
      exams.filter((e) => reviews.some((r) => r.examId === e.id)).map(examSource),
    );
    add(
      'ASSIGNMENT_GRADING',
      'Bài tập chưa chấm hoặc chưa trả kết quả',
      assignments
        .filter((a) => submissions.some((s) => s.assignmentId === a.id))
        .map(assignmentSource),
    );
    add(
      'GRADE_DRAFTS',
      'Điểm hoặc điều chỉnh điểm chưa công bố',
      items
        .filter((i) => grades.some((g) => g.gradeItemId === i.id))
        .map((i) => ({ id: i.id, title: i.title, type: 'GRADE' })),
    );
    add(
      'ATTENDANCE',
      'Buổi điểm danh chưa chốt',
      sessions.map((s) => ({ id: s.id, title: 'Buổi điểm danh', type: 'ATTENDANCE' })),
    );
  }
  return {
    termId,
    targetStatus: lock ? 'LOCKED' : 'COMPLETED',
    canProceed: !issues.length,
    issues,
  };
}
