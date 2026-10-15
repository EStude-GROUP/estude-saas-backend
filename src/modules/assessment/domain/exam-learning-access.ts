import { ConflictException } from '@nestjs/common';
import { Prisma, QuestionType } from '@prisma/client';
import { isContentVisible } from '../../academic-data/domain/content-visibility';
import { requireWritableExamTerm } from '../../academic-data/domain/exam-academic-boundary';
import { exceptionObject, requiredInstant } from '../../calendar/learning-exceptions';

type ExamScope = { id: string; classId: string; subjectId: string; termId?: string | null;
  lessonId?: string | null; courseOfferingId?: string | null; published: boolean;
  archivedAt?: Date | null; deletedAt?: Date | null; status: string; audienceProvenance?: string | null };
const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };

// Recipient is checked separately: being assigned is not current membership.
// Calendar and source endpoints share this decision; history never calls it.
export async function currentExamLearning(db: Prisma.TransactionClient, exam: ExamScope,
  studentId: string, now = new Date(), touch = false): Promise<boolean> {
  if (!exam.published || exam.archivedAt || exam.deletedAt || exam.status === 'ARCHIVED' ||
    exam.status === 'DRAFT' || exam.courseOfferingId) return false;
  const membership = await db.classStudentEnrollment.findFirst({ where: {
    studentId, classId: exam.classId, isActive: true, ...live,
    student: { role: 'STUDENT', status: 'ACTIVE', ...live },
  }, select: { id: true, joinedAt: true } });
  const teaching = await db.subjectTeacherAssignment.findFirst({ where: {
    classId: exam.classId, subjectId: exam.subjectId, isActive: true, ...live,
    schoolClass: { isActive: true, ...live }, subject: { isActive: true, ...live },
  }, select: { id: true } });
  if (!membership || !teaching) return false;
  const recipient = await db.examRecipient.findUnique({ where: { examId_studentId: { examId: exam.id, studentId } } });
  if (exam.audienceProvenance === 'SNAPSHOT' || recipient?.learningOverride) {
    if (!recipient) return false;
    const grant = exceptionObject(recipient.learningOverride).grantedAt;
    const at = typeof grant === 'string' ? requiredInstant(grant) : recipient.assignedAt;
    if (membership.joinedAt && membership.joinedAt > at) return false;
    if (recipient.enrollmentId && recipient.enrollmentId !== membership.id) return false;
  }
  const lesson = exam.lessonId ? await db.lesson.findUnique({ where: { id: exam.lessonId }, include: { topic: true } }) : null;
  if (exam.lessonId && (!lesson || lesson.topic.classId !== exam.classId || lesson.topic.subjectId !== exam.subjectId ||
    lesson.topic.courseOfferingId || !isContentVisible(lesson, now) || !isContentVisible(lesson.topic, now, true))) return false;
  try { await requireWritableExamTerm(db, exam.termId, touch); }
  catch (error) { if (!touch && error instanceof ConflictException) return false; throw error; }
  if (touch) {
    const member = await db.classStudentEnrollment.updateMany({ where: { id: membership.id, isActive: true, ...live },
      data: { updatedAt: now } });
    const assigned = await db.subjectTeacherAssignment.updateMany({ where: { id: teaching.id, isActive: true, ...live },
      data: { updatedAt: now } });
    if (member.count !== 1 || assigned.count !== 1) throw new ConflictException('Quyền học vừa thay đổi');
    if (lesson) {
      await db.classTopic.update({ where: { id: lesson.topicId }, data: { contentRevision: { increment: 1 } } });
      await db.lesson.update({ where: { id: lesson.id }, data: { revision: { increment: 1 } } });
    }
  }
  return true;
}

export function hasExamContinuationProof(attempt: Pick<Prisma.ExamAttemptGetPayload<object>,
  'autoSubmitEligible' | 'expiresAt' | 'startedAt' | 'questionSnapshot'>): boolean {
  if (attempt.autoSubmitEligible !== true || !attempt.expiresAt || !Number.isFinite(attempt.expiresAt.getTime()) ||
    !Number.isFinite(attempt.startedAt.getTime()) || attempt.expiresAt <= attempt.startedAt ||
    !Array.isArray(attempt.questionSnapshot) || !attempt.questionSnapshot.length) return false;
  return attempt.questionSnapshot.every((value) => {
    const row = exceptionObject(value);
    return typeof row.questionId === 'string' && typeof row.points === 'number' && Number.isFinite(row.points) &&
      typeof row.order === 'number' && Number.isFinite(row.order) &&
      Object.values(QuestionType).includes(row.type as QuestionType) && Array.isArray(row.options) && Array.isArray(row.correctOptionIds);
  });
}
