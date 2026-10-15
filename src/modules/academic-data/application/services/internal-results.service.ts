import { recipientCoversMembership } from '../../domain/learning-membership';
import { BadRequestException, ForbiddenException, Injectable } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { effectiveAssignment, effectiveExam } from '../../../calendar/learning-exceptions';
import {
  normalizedPublishedScore,
  purposeOf,
  summarizePublishedResults,
} from '../../domain/internal-results';
import { InternalResultsQueryDto } from '../dto/gradebook.dto';

const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
type Db = Prisma.TransactionClient;

// Caller must authorize the student first. This function exposes only published snapshots.
export async function readInternalResults(
  db: Db,
  studentId: string,
  query: InternalResultsQueryDto = {},
  permitted?: Array<{ classId: string; subjectId?: string }>,
) {
  const enrollments = await db.classStudentEnrollment.findMany({
    where: { studentId },
    include: { schoolClass: true },
    orderBy: { joinedAt: 'desc' },
  });
  const classIds = [
    ...new Set(
      enrollments
        .map((e) => e.classId)
        .filter((id) => !permitted || permitted.some((s) => s.classId === id)),
    ),
  ];
  const classes = [
    ...new Map(
      enrollments
        .filter((e) => classIds.includes(e.classId))
        .map((e) => [e.classId, e.schoolClass]),
    ).values(),
  ];
  const yearIds = [...new Set(classes.map((c) => c.academicYearId))];
  const [years, terms, allItems, teaching] = await Promise.all([
    db.academicYear.findMany({ where: { id: { in: yearIds } }, orderBy: { startsAt: 'desc' } }),
    db.term.findMany({
      where: { academicYearId: { in: yearIds } },
      orderBy: [{ displayOrder: 'asc' }, { startsAt: 'desc' }],
    }),
    db.gradeItem.findMany({ where: { classId: { in: classIds } }, orderBy: { createdAt: 'desc' } }),
    db.subjectTeacherAssignment.findMany({ where: { classId: { in: classIds }, ...live } }),
  ]);
  const books = await db.gradebook.findMany({ where: { classId: { in: classIds } }, select: { id: true, classId: true, subjectId: true, termId: true, assessmentMode: true } });
  const allowed = (c: string, s: string) =>
    !permitted || permitted.some((p) => p.classId === c && (!p.subjectId || p.subjectId === s));
  const validItems = allItems.filter(
    (item) =>
      allowed(item.classId, item.subjectId) &&
      classes.some((c) => c.id === item.classId && c.academicYearId === item.academicYearId) &&
      terms.some((t) => t.id === item.termId && t.academicYearId === item.academicYearId) &&
      !item.courseOfferingId,
  );
  const subjectIds = [
    ...new Set(
      [...validItems, ...teaching.filter((a) => allowed(a.classId, a.subjectId))].map(
        (r) => r.subjectId,
      ),
    ),
  ];
  const subjects = await db.subject.findMany({ where: { id: { in: subjectIds } } });
  if (query.academicYearId && !years.some((r) => r.id === query.academicYearId))
    throw new BadRequestException('Năm học không thuộc lịch sử của học sinh');
  if (
    query.classId &&
    !classes.some(
      (c) =>
        c.id === query.classId &&
        (!query.academicYearId || c.academicYearId === query.academicYearId),
    )
  )
    throw new BadRequestException('Lớp không thuộc năm học đã chọn');
  if (
    query.termId &&
    !terms.some(
      (t) =>
        t.id === query.termId &&
        (!query.academicYearId || t.academicYearId === query.academicYearId) &&
        (!query.classId ||
          classes.find((c) => c.id === query.classId)?.academicYearId === t.academicYearId),
    )
  )
    throw new BadRequestException('Học kỳ không thuộc năm học/lớp đã chọn');
  if (query.subjectId && !subjectIds.includes(query.subjectId))
    throw new BadRequestException('Môn học không thuộc phạm vi được xem');
  const items = validItems.filter(
    (i) =>
      (!query.academicYearId || i.academicYearId === query.academicYearId) &&
      (!query.termId || i.termId === query.termId) &&
      (!query.classId || i.classId === query.classId) &&
      (!query.subjectId || i.subjectId === query.subjectId),
  );
  const examIds = items
    .filter((i) => i.sourceType === 'EXAM' && i.sourceId)
    .map((i) => i.sourceId!);
  const assignmentIds = items
    .filter((i) => i.sourceType === 'ASSIGNMENT' && i.sourceId)
    .map((i) => i.sourceId!);
  const [
    grades,
    exams,
    examRecipients,
    examAttempts,
    assignments,
    assignmentRecipients,
    submissions,
  ] = await Promise.all([
    db.studentGrade.findMany({
      where: { studentId, gradeItemId: { in: items.map((i) => i.id) }, publishedAt: { not: null } },
      select: {
        gradeItemId: true,
        maxScoreSnapshot: true,
        publishedEvaluationStatus: true,
        publishedRawScore: true,
        publishedAssessmentValue: true,
        publishedSourceAttemptId: true,
        publishedFeedback: true,
        publishedAt: true,
      },
    }),
    db.exam.findMany({
      where: { OR: [{ id: { in: examIds } }, { makeupOfExamId: { in: examIds } }] },
      select: {
        id: true,
        makeupOfExamId: true,
        completionRule: true,
        settings: true,
        audienceProvenance: true,
      },
    }),
    db.examRecipient.findMany({ where: { examId: { in: examIds }, studentId } }),
    db.examAttempt.findMany({
      where: { studentId, examId: { in: examIds } },
      select: {
        id: true,
        examId: true,
        status: true,
        gradingStatus: true,
        score: true,
        maxScore: true,
      },
    }),
    db.assignment.findMany({
      where: { id: { in: assignmentIds } },
      select: {
        id: true,
        completionRule: true,
        passingScore: true,
        availableFrom: true,
        dueAt: true,
        cutoffAt: true,
        allowLateSubmission: true,
      },
    }),
    db.assignmentRecipient.findMany({ where: { assignmentId: { in: assignmentIds }, studentId } }),
    db.submission.findMany({
      where: { assignmentId: { in: assignmentIds }, studentId },
      select: {
        id: true,
        assignmentId: true,
        status: true,
        score: true,
        returnedScore: true,
        maxScore: true,
      },
    }),
  ]);
  const makeupIds = exams.filter((e) => e.makeupOfExamId).map((e) => e.id);
  if (makeupIds.length)
    examAttempts.push(
      ...(await db.examAttempt.findMany({
        where: { studentId, examId: { in: makeupIds } },
        select: {
          id: true,
          examId: true,
          status: true,
          gradingStatus: true,
          score: true,
          maxScore: true,
        },
      })),
    );
  const now = new Date();
  const activities = items.flatMap((item) => {
    const grade = grades.find((g) => g.gradeItemId === item.id);
    const mode = books.find((b) => b.classId === item.classId && b.subjectId === item.subjectId && b.termId === item.termId)?.assessmentMode ?? 'NUMERIC';
    const er = examRecipients.find((r) => r.examId === item.sourceId);
    const ar = assignmentRecipients.find((r) => r.assignmentId === item.sourceId);
    const ex = exams.find((e) => e.id === item.sourceId);
    const assignment = assignments.find((a) => a.id === item.sourceId);
    const ownExamAttempts = examAttempts.filter(
      (a) =>
        a.examId === item.sourceId ||
        exams.some((e) => e.id === a.examId && e.makeupOfExamId === item.sourceId),
    );
    const ownSubmissions = submissions.filter((a) => a.assignmentId === item.sourceId);
    const membership = enrollments.find(
      (e) => e.classId === item.classId && e.isActive && !e.deletedAt,
    );
    const assignedNow =
      (!!er && recipientCoversMembership(er, membership)) ||
      (!!ar && recipientCoversMembership(ar, membership));
    const applied =
      !!grade || ownExamAttempts.length > 0 || ownSubmissions.length > 0 || assignedNow;
    if (!applied) return [];
    const excused = !!ar?.excusedAt || grade?.publishedEvaluationStatus === 'EXCUSED';
    const finalized = ownExamAttempts.filter(
      (a) => a.status === 'SUBMITTED' && a.gradingStatus === 'FINALIZED',
    );
    const config = ex
      ? (effectiveExam(ex, er?.learningOverride).settings as Record<string, unknown>)
      : {};
    const completeExam =
      ex?.completionRule === 'PASSED'
        ? finalized.some(
            (a) =>
              a.score !== null &&
              typeof config.passingScore === 'number' &&
              a.score >= config.passingScore,
          )
        : finalized.length > 0;
    const completeAssignment =
      assignment?.completionRule === 'PASSED'
        ? ownSubmissions.some(
            (a) =>
              a.score !== null &&
              a.status !== 'WAITING_FOR_GRADING' &&
              assignment.passingScore !== null &&
              a.score >= assignment.passingScore,
          )
        : assignment?.completionRule === 'GRADED'
          ? ownSubmissions.some((a) => a.status !== 'WAITING_FOR_GRADING')
          : ownSubmissions.length > 0;
    const completed =
      !excused &&
      (item.sourceType === 'EXAM'
        ? completeExam
        : item.sourceType === 'ASSIGNMENT'
          ? completeAssignment
          : grade?.publishedEvaluationStatus === 'GRADED');
    const end = typeof config.endsAt === 'string' ? new Date(config.endsAt) : null;
    const effective = assignment ? effectiveAssignment(assignment, ar?.learningOverride) : null;
    const due = effective
      ? effective.allowLateSubmission
        ? effective.cutoffAt
        : (effective.dueAt ?? effective.cutoffAt)
      : end;
    const evaluationStatus =
      grade?.publishedEvaluationStatus ??
      (excused ? 'EXCUSED' : !completed && due && due < now ? 'MISSING' : 'NOT_GRADED');
    const result = {
      id: item.id,
      assessmentPurpose: purposeOf(item.assessmentPurpose),
      evaluationStatus,
      score: grade?.publishedRawScore ?? null,
      maxScore: grade?.maxScoreSnapshot ?? item.maxScore,
      assessment: grade?.publishedAssessmentValue ?? null,
      publishedAt: grade?.publishedAt ?? null,
    };
    return [
      {
        ...result,
        classId: item.classId,
        subjectId: item.subjectId,
        termId: item.termId,
        academicYearId: item.academicYearId,
        title: item.title,
        sourceType: item.sourceType,
        sourceId: item.sourceId,
        archived: item.status === 'ARCHIVED',
        completed,
        excused,
        feedback: grade?.publishedFeedback ?? '',
        sourceAttemptId: grade?.publishedSourceAttemptId ?? null,
        assessmentMode: mode, normalizedScore: mode === 'COMMENT' ? null : normalizedPublishedScore(result),
        publicationStatus: grade?.publishedAt ? 'PUBLISHED' : 'UNPUBLISHED',
      },
    ];
  });
  const rows = classes
    .filter(
      (c) =>
        (!query.classId || c.id === query.classId) &&
        (!query.academicYearId || c.academicYearId === query.academicYearId),
    )
    .flatMap((c) =>
      terms
        .filter(
          (t) => t.academicYearId === c.academicYearId && (!query.termId || t.id === query.termId),
        )
        .flatMap((t) =>
          subjects
            .filter(
              (sub) =>
                (!query.subjectId || sub.id === query.subjectId) &&
                allowed(c.id, sub.id) &&
                (validItems.some(
                  (i) => i.classId === c.id && i.termId === t.id && i.subjectId === sub.id,
                ) ||
                  teaching.some((a) => a.classId === c.id && a.subjectId === sub.id)),
            )
            .map((sub) => {
              const scoped = activities.filter(
                (a) => a.classId === c.id && a.subjectId === sub.id && a.termId === t.id,
              );
              const required = scoped.filter((a) => !a.excused);
              const completed = required.filter((a) => a.completed).length;
              return {
                classId: c.id,
                academicYearId: c.academicYearId,
                termId: t.id,
                subjectId: sub.id,
                subjectName: sub.vietnameseName || sub.name,
                assignedCount: required.length,
                completedCount: completed,
                completionPercentage: required.length
                  ? Math.round((completed / required.length) * 100)
                  : null,
                excusedCount: scoped.filter((a) => a.excused).length,
                groups: summarizePublishedResults(scoped.map((a) => a.assessmentMode === 'COMMENT' ? { ...a, score: null } : a)),
              };
            }),
        ),
    );
  const page = query.page ?? 1,
    pageSize = query.pageSize ?? 20;
  return {
    years: years.map((y) => ({
      id: y.id,
      name: y.name,
      status: y.status,
      startsAt: y.startsAt,
      endsAt: y.endsAt,
    })),
    terms: terms.map((t) => ({
      id: t.id,
      academicYearId: t.academicYearId,
      name: t.name,
      status: t.status,
      displayOrder: t.displayOrder,
      startsAt: t.startsAt,
      endsAt: t.endsAt,
    })),
    classes: classes.map((c) => ({
      id: c.id,
      academicYearId: c.academicYearId,
      name: c.name,
      code: c.code,
    })),
    subjects: subjects.map((s) => ({ id: s.id, name: s.vietnameseName || s.name })),
    rows,
    items: activities.slice((page - 1) * pageSize, page * pageSize),
    pagination: { page, pageSize, total: activities.length },
    unclassifiedCount: activities.filter((a) => a.assessmentPurpose === 'LEGACY_REVIEW').length,
  };
}

@Injectable()
export class InternalResultsService {
  constructor(private readonly prisma: PrismaService) {}

  async report(actor: AuthenticatedUser, studentId: string, query: InternalResultsQueryDto = {}) {
    if (actor.role === UserRole.PARENT) {
      const link = await this.prisma.parentStudentLink.findFirst({
        where: {
          parentId: actor.id,
          studentId,
          status: 'ACTIVE',
          student: { role: 'STUDENT', ...live },
        },
        select: { id: true },
      });
      if (!link)
        throw new ForbiddenException('Bạn không có liên kết đang hoạt động với học sinh này');
    } else if (actor.role === UserRole.STUDENT && actor.id !== studentId)
      throw new ForbiddenException('Bạn chỉ được xem kết quả của mình');
    else if (![UserRole.ADMIN, UserRole.STUDENT, UserRole.TEACHER].includes(actor.role))
      throw new ForbiddenException('Không có quyền xem kết quả');
    let permitted: Array<{ classId: string; subjectId?: string }> | undefined;
    if (actor.role === UserRole.TEACHER) {
      const [subject, homeroom] = await Promise.all([
        this.prisma.subjectTeacherAssignment.findMany({
          where: { teacherId: actor.id, isActive: true, ...live },
          select: { classId: true, subjectId: true },
        }),
        this.prisma.classTeacherAssignment.findMany({
          where: { teacherId: actor.id, isActive: true, ...live },
          select: { classId: true },
        }),
      ]);
      permitted = [...subject, ...homeroom];
      if (!permitted.length)
        throw new ForbiddenException('Bạn không được phân công phụ trách học sinh này');
    }
    return readInternalResults(this.prisma, studentId, query, permitted);
  }
}
