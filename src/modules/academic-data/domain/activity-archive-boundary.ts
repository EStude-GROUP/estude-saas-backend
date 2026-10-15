import { ConflictException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { ASSIGNED_EXAM_WHERE } from '../../assessment/domain/assigned-exam';

export async function assertLessonActivitiesArchivable(db: Prisma.TransactionClient, lessonIds: string[]) {
  const exams = await db.exam.findMany({ where: { lessonId: { in: lessonIds }, ...ASSIGNED_EXAM_WHERE },
    select: { id: true, resultStatus: true } });
  if (exams.length && await db.examAttempt.count({ where: { examId: { in: exams.map((row) => row.id) }, OR: [
    { status: 'IN_PROGRESS' }, { status: 'SUBMITTED', gradingStatus: { not: 'FINALIZED' } },
    { status: 'SUBMITTED', gradingStatus: null }, { status: 'SUBMITTED', gradingStatus: { isSet: false } },
  ] } })) throw new ConflictException('Cần hoàn tất lượt làm và chấm bài kiểm tra trước khi lưu trữ nội dung');
  const unreturned = exams.filter((row) => row.resultStatus !== 'PUBLISHED').map((row) => row.id);
  if (unreturned.length && await db.examAttempt.count({ where: { examId: { in: unreturned }, status: 'SUBMITTED' } }))
    throw new ConflictException('Cần trả kết quả bài kiểm tra trước khi lưu trữ nội dung');
  if (exams.length && await db.examStudentTeacherReview.count({ where: { examId: { in: exams.map((row) => row.id) }, status: 'DRAFT' } }))
    throw new ConflictException('Cần trả nhận xét bài kiểm tra trước khi lưu trữ nội dung');
  const assignments = await db.assignment.findMany({ where: { lessonId: { in: lessonIds } }, select: { id: true } });
  if (assignments.length && await db.submission.count({ where: { assignmentId: { in: assignments.map((row) => row.id) },
    status: { not: 'RETURNED' } } })) throw new ConflictException('Cần chấm và trả bài tập trước khi lưu trữ nội dung');
  const items = await db.gradeItem.findMany({ where: { OR: [
    { sourceType: 'EXAM', sourceId: { in: exams.map((row) => row.id) } },
    { sourceType: 'ASSIGNMENT', sourceId: { in: assignments.map((row) => row.id) } },
  ] }, select: { id: true } });
  if (items.length && await db.studentGrade.count({ where: { gradeItemId: { in: items.map((row) => row.id) },
    publicationStatus: { not: 'PUBLISHED' } } })) throw new ConflictException('Còn kết quả điều chỉnh chưa trả; chưa thể lưu trữ nội dung');
}
