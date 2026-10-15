import { ConflictException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { ASSIGNED_EXAM_WHERE } from '../../assessment/domain/assigned-exam';

type Db = Prisma.TransactionClient;
const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };

// Publishing, rescheduling and starting an exam write the same Term document
// as closure. Mongo snapshot transactions then cannot commit both operations.
export async function requireWritableExamTerm(db: Db, termId: string | null | undefined, touch = false,
  operation: 'PLAN' | 'LEARN' | 'GRADE' = 'LEARN') {
  if (!termId) throw new ConflictException('Bài kiểm tra chưa xác định học kỳ; cần xác nhận trước khi mở lượt làm');
  const term = await db.term.findUnique({ where: { id: termId } });
  const year = term && await db.academicYear.findUnique({ where: { id: term.academicYearId } });
  const states = operation === 'GRADE' ? ['ACTIVE', 'COMPLETED'] : operation === 'PLAN' ? ['ACTIVE', 'UPCOMING'] : ['ACTIVE'];
  if (!term || term.deletedAt || !states.includes(term.status) ||
    !year || year.deletedAt || year.status === 'COMPLETED' || (operation !== 'PLAN' && year.status !== 'ACTIVE'))
    throw new ConflictException('Học kỳ hoặc năm học đã khóa/kết thúc; không thể mở bài kiểm tra');
  if (touch) {
    const yearChanged = await db.academicYear.updateMany({ where: {
      id: year.id, status: { not: 'COMPLETED' }, ...live,
    }, data: { updatedAt: new Date() } });
    if (yearChanged.count !== 1) throw new ConflictException('Năm học vừa kết thúc');
    const changed = await db.term.updateMany({ where: {
      id: termId, status: { in: states as import('@prisma/client').TermStatus[] }, ...live,
    }, data: { gradeRevision: { increment: 1 } } });
    if (changed.count !== 1) throw new ConflictException('Học kỳ vừa khóa hoặc kết thúc');
  }
}

// Caller must write-lock all affected Terms before inspecting these sources.
// Unknown legacy Term is checked conservatively by class/year, never backfilled.
export async function assertExamsSettled(db: Db, termIds: string[], academicYearIds: string[], wholeYear = false, requireResults = true) {
  const classes = await db.schoolClass.findMany({ where: {
    academicYearId: { in: academicYearIds },
  }, select: { id: true } });
  const classScope = { classId: { in: classes.map((row) => row.id) } };
  const exams = await db.exam.findMany({ where: {
    AND: [ASSIGNED_EXAM_WHERE, { OR: [
      { termId: { in: termIds } },
      wholeYear ? classScope : { AND: [classScope, { OR: [{ termId: null }, { termId: { isSet: false } }] }] },
    ] }],
  }, select: { id: true, published: true, archivedAt: true, status: true, settings: true, resultStatus: true,
    recipients: { select: { learningOverride: true } } } });
  if (!exams.length) return;
  const pending = await db.examAttempt.count({ where: {
    examId: { in: exams.map((row) => row.id) }, OR: [
      { status: 'IN_PROGRESS' }, { status: 'SUBMITTED', OR: [
        { gradingStatus: 'PARTIAL' }, { gradingStatus: null }, { gradingStatus: { isSet: false } },
      ] },
    ] .filter((_, index) => requireResults || index === 0) as Prisma.ExamAttemptWhereInput[],
  } });
  if (pending) throw new ConflictException('Chưa thể khóa/kết thúc học kỳ: còn bài thi chưa nộp hoặc chưa chấm xong');
  const unreturned = exams.filter((exam) => exam.resultStatus !== 'PUBLISHED').map((exam) => exam.id);
  if (requireResults && unreturned.length && await db.examAttempt.count({ where: {
    examId: { in: unreturned }, status: 'SUBMITTED',
  } })) throw new ConflictException('Chưa thể khóa/kết thúc học kỳ: còn kết quả bài kiểm tra chưa trả');
  if (requireResults && await db.examStudentTeacherReview.count({ where: { examId: { in: exams.map((row) => row.id) }, status: 'DRAFT' } }))
    throw new ConflictException('Chưa thể khóa/kết thúc học kỳ: còn nhận xét bài kiểm tra chưa trả');
  const now = Date.now();
  if (exams.some((exam) => {
    if (!exam.published || exam.archivedAt || ['DRAFT', 'ARCHIVED'].includes(exam.status)) return false;
    const settings = exam.settings && typeof exam.settings === 'object' && !Array.isArray(exam.settings)
      ? exam.settings as Record<string, unknown> : {};
    const end = typeof settings.endsAt === 'string' ? Date.parse(settings.endsAt) : NaN;
    return !Number.isFinite(end) || end > now || (exam.recipients ?? []).some((recipient) => {
      if (!recipient.learningOverride) return false;
      const config = recipient.learningOverride as Record<string, unknown>;
      const personalEnd = typeof config.endsAt === 'string' ? Date.parse(config.endsAt) : NaN;
      return !Number.isFinite(personalEnd) || personalEnd > now;
    });
  })) throw new ConflictException('Chưa thể khóa/kết thúc học kỳ: còn lịch kiểm tra chưa kết thúc hoặc chưa xác định thời gian');
}
