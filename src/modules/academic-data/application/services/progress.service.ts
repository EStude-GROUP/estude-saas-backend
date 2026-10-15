import { ConflictException, ForbiddenException, Injectable, NotFoundException } from '@nestjs/common';
import { createHash } from 'node:crypto';
import { Prisma, PrismaClient } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { isContentVisible } from '../../domain/content-visibility';

type Db = Prisma.TransactionClient | PrismaClient;
type ActivityStatus = 'NOT_STARTED' | 'IN_PROGRESS' | 'COMPLETED' | 'EXCUSED';
const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const percentage = (done: number, total: number) => total ? Math.round(done * 10000 / total) / 100 : 0;
const recordId = (...parts: string[]) => createHash('sha256').update(parts.join(':')).digest('hex').slice(0, 24);

@Injectable()
export class ProgressService {
  constructor(private readonly prisma: PrismaService) {}

  private async studentContext(db: Db, studentId: string, classId: string, subjectId: string) {
    const [enrollment, teaching] = await Promise.all([
      db.classStudentEnrollment.findFirst({ where: { studentId, classId, isActive: true, ...live,
        student: { role: 'STUDENT', status: 'ACTIVE' } } }),
      db.subjectTeacherAssignment.findFirst({ where: { classId, subjectId, isActive: true, ...live,
        schoolClass: { isActive: true, ...live }, subject: { isActive: true, ...live } } }),
    ]);
    if (!enrollment || !teaching) throw new NotFoundException('Không có môn học đang truy cập trong lớp này');
  }

  private async teacherContext(actor: AuthenticatedUser, classId: string, subjectId: string) {
    if (actor.role !== UserRole.TEACHER && actor.role !== UserRole.ADMIN) throw new ForbiddenException('Không có quyền xem tiến độ lớp');
    const assignment = await this.prisma.subjectTeacherAssignment.findFirst({ where: {
      classId, subjectId, isActive: true, ...live,
      ...(actor.role === UserRole.ADMIN ? {} : { teacherId: actor.id }),
      schoolClass: { isActive: true, ...live }, subject: { isActive: true, ...live },
    } });
    if (!assignment) throw new NotFoundException('Không có phân công môn học đang hoạt động');
  }

  private async load(db: Db, classId: string, subjectId: string, studentIds: string[], now: Date) {
    const topics = await db.classTopic.findMany({ where: { classId, subjectId, ...live },
      orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }] });
    const visibleTopics = topics.filter((topic) => isContentVisible(topic, now, true));
    const lessons = await db.lesson.findMany({ where: { topicId: { in: visibleTopics.map((topic) => topic.id) }, ...live },
      orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }] });
    const visibleLessons = lessons.filter((lesson) => isContentVisible(lesson, now));
    const lessonIds = visibleLessons.map((lesson) => lesson.id);
    const [resources, assignments, exams, completions] = await Promise.all([
      db.lessonResource.findMany({ where: { lessonId: { in: lessonIds }, ...live }, include: { material: true },
        orderBy: [{ sortOrder: 'asc' }, { id: 'asc' }] }),
      db.assignment.findMany({ where: { lessonId: { in: lessonIds }, ...live } }),
      db.exam.findMany({ where: { lessonId: { in: lessonIds }, kind: 'ASSIGNED_EXAM', ...live } }),
      db.studentLessonCompletion.findMany({ where: { studentId: { in: studentIds }, lessonId: { in: lessonIds } },
        orderBy: { completedAt: 'desc' } }),
    ]);
    const visibleResources = resources.filter((resource) => isContentVisible(resource, now) &&
      (resource.type === 'LINK' || (resource.material && !resource.material.deletedAt && resource.material.status === 'READY')));
    const visibleAssignments = assignments.filter((assignment) => assignment.status === 'PUBLISHED' &&
      (!assignment.availableFrom || assignment.availableFrom <= now));
    const visibleExams = exams.filter((exam) => {
      const start = (exam.settings as Record<string, unknown>)?.startsAt;
      return exam.published && !exam.archivedAt && typeof start === 'string' &&
        Date.parse(start) <= now.getTime();
    });
    const [views, assignmentRecipients, submissions, examRecipients, attempts] = await Promise.all([
      db.studentResourceProgress.findMany({ where: { studentId: { in: studentIds },
        resourceId: { in: visibleResources.map((resource) => resource.id) } } }),
      db.assignmentRecipient.findMany({ where: { studentId: { in: studentIds },
        assignmentId: { in: visibleAssignments.map((assignment) => assignment.id) } } }),
      db.submission.findMany({ where: { studentId: { in: studentIds },
        assignmentId: { in: visibleAssignments.map((assignment) => assignment.id) } } }),
      db.examRecipient.findMany({ where: { studentId: { in: studentIds },
        examId: { in: visibleExams.map((exam) => exam.id) } } }),
      db.examAttempt.findMany({ where: { studentId: { in: studentIds },
        examId: { in: visibleExams.map((exam) => exam.id) } } }),
    ]);
    return { topics: visibleTopics, lessons: visibleLessons, resources: visibleResources,
      assignments: visibleAssignments, exams: visibleExams, completions, views,
      assignmentRecipients, submissions, examRecipients, attempts };
  }

  private evaluate(studentId: string, data: Awaited<ReturnType<ProgressService['load']>>) {
    const pending: Array<{ lessonId: string; revision: number; snapshot: Prisma.InputJsonValue; completedAt: Date }> = [];
    const topics = data.topics.map((topic) => {
      const lessons = data.lessons.filter((lesson) => lesson.topicId === topic.id).map((lesson) => {
        const activities: Array<{ id: string; type: 'RESOURCE' | 'ASSIGNMENT' | 'EXAM'; title: string;
          required: boolean; rule: string; status: ActivityStatus; completedAt: Date | null; late?: boolean }> = [];
        for (const resource of data.resources.filter((row) => row.lessonId === lesson.id)) {
          const view = data.views.find((row) => row.studentId === studentId && row.resourceId === resource.id);
          activities.push({ id: resource.id, type: 'RESOURCE', title: resource.title,
            required: resource.requiredForCompletion !== false, rule: 'VIEWED',
            status: view ? 'COMPLETED' : 'NOT_STARTED', completedAt: view?.completedAt ?? null });
        }
        for (const assignment of data.assignments.filter((row) => row.lessonId === lesson.id)) {
          const recipient = data.assignmentRecipients.find((row) => row.studentId === studentId && row.assignmentId === assignment.id);
          if (!recipient) continue; // Published audience is a snapshot; do not invent an obligation for a late enrollee.
          const attempts = data.submissions.filter((row) => row.studentId === studentId && row.assignmentId === assignment.id);
          const rule = assignment.completionRule ?? 'SUBMITTED';
          const passingScore = assignment.passingScore;
          const matched = attempts.find((row) => rule === 'SUBMITTED' ||
            (rule === 'GRADED' && row.gradedAt !== null) ||
            (rule === 'PASSED' && passingScore !== null && row.returnedScore !== null && row.returnedScore >= passingScore));
          const latest = [...attempts].sort((a, b) => b.submittedAt.getTime() - a.submittedAt.getTime())[0];
          const status: ActivityStatus = recipient.excusedAt ? 'EXCUSED' : matched ? 'COMPLETED' : latest ? 'IN_PROGRESS' : 'NOT_STARTED';
          activities.push({ id: assignment.id, type: 'ASSIGNMENT', title: assignment.title,
            required: assignment.requiredForCompletion !== false, rule, status,
            completedAt: recipient.excusedAt ?? matched?.submittedAt ?? null, late: latest?.isLate ?? false });
        }
        for (const exam of data.exams.filter((row) => row.lessonId === lesson.id)) {
          if (exam.makeupOfExamId) continue; // Makeup satisfies the original obligation, not an extra one.
          const familyIds = [exam.id, ...data.exams.filter((e) => e.makeupOfExamId === exam.id &&
            e.classId === exam.classId && e.subjectId === exam.subjectId && e.termId === exam.termId).map((e) => e.id)];
          if (!data.examRecipients.some((row) => familyIds.includes(row.examId) && row.studentId === studentId)) continue;
          const attempts = data.attempts.filter((row) => familyIds.includes(row.examId) && row.studentId === studentId);
          const rule = exam.completionRule ?? 'FINALIZED';
          const passingScore = (exam.settings as Record<string, unknown>)?.passingScore;
          const matched = attempts.find((row) => row.gradingStatus === 'FINALIZED' &&
            (rule === 'FINALIZED' || (typeof passingScore === 'number' && row.score !== null && row.maxScore !== null &&
              row.maxScore > 0 && row.score / row.maxScore * exam.totalPoints >= passingScore)));
          const status: ActivityStatus = matched ? 'COMPLETED' : attempts.length ? 'IN_PROGRESS' : 'NOT_STARTED';
          activities.push({ id: exam.id, type: 'EXAM', title: exam.title,
            required: exam.requiredForCompletion !== false, rule, status,
            completedAt: matched?.finalizedAt ?? matched?.submittedAt ?? null });
        }
        const required = activities.filter((activity) => activity.required);
        const satisfied = required.filter((activity) => activity.status === 'COMPLETED' || activity.status === 'EXCUSED');
        const revision = lesson.requirementRevision ?? 1;
        const currentCompletion = data.completions.find((row) => row.studentId === studentId &&
          row.lessonId === lesson.id && row.requirementRevision === revision);
        const prior = data.completions.find((row) => row.studentId === studentId && row.lessonId === lesson.id);
        const naturallyComplete = required.length > 0 && required.length === satisfied.length;
        const newlyCompletedAt = naturallyComplete
          ? new Date(Math.max(...satisfied.map((activity) => activity.completedAt?.getTime() ?? 0))) : null;
        const status = prior || naturallyComplete ? 'COMPLETED' :
          required.some((activity) => activity.status !== 'NOT_STARTED') ? 'IN_PROGRESS' : 'NOT_STARTED';
        if (!currentCompletion && naturallyComplete) pending.push({ lessonId: lesson.id, revision,
          snapshot: { required: required.map((activity) => ({ type: activity.type, id: activity.id, rule: activity.rule })) },
          completedAt: newlyCompletedAt! });
        return { id: lesson.id, title: lesson.title, required: lesson.requiredForCompletion !== false,
          status, percent: prior || naturallyComplete ? 100 : percentage(satisfied.length, required.length),
          completedActivities: satisfied.length, requiredActivities: required.length,
          requirementRevision: revision, completedRevision: currentCompletion ? revision : naturallyComplete ? revision : prior?.requirementRevision ?? null,
          completedAt: currentCompletion?.completedAt ?? newlyCompletedAt ?? prior?.completedAt ?? null,
          protectedByPriorRevision: !!prior && !currentCompletion && !naturallyComplete && prior.requirementRevision !== revision, activities };
      });
      const requiredLessons = lessons.filter((lesson) => lesson.required);
      const done = requiredLessons.filter((lesson) => lesson.status === 'COMPLETED').length;
      return { id: topic.id, name: topic.name, status: requiredLessons.length && done === requiredLessons.length
        ? 'COMPLETED' : done || requiredLessons.some((lesson) => lesson.status === 'IN_PROGRESS')
          ? 'IN_PROGRESS' : 'NOT_STARTED', percent: percentage(done, requiredLessons.length),
        completedLessons: done, requiredLessons: requiredLessons.length, lessons };
    });
    const requiredLessons = topics.flatMap((topic) => topic.lessons.filter((lesson) => lesson.required));
    const completedLessons = requiredLessons.filter((lesson) => lesson.status === 'COMPLETED').length;
    return { studentId, percent: percentage(completedLessons, requiredLessons.length),
      completedLessons, requiredLessons: requiredLessons.length,
      inProgressLessons: requiredLessons.filter((lesson) => lesson.status === 'IN_PROGRESS').length,
      notStartedLessons: requiredLessons.filter((lesson) => lesson.status === 'NOT_STARTED').length,
      topics, pending };
  }

  private async persist(db: Db, studentId: string, pending: ReturnType<ProgressService['evaluate']>['pending']) {
    for (const item of pending) {
      const current = await db.lesson.findUnique({ where: { id: item.lessonId }, select: { requirementRevision: true } });
      if ((current?.requirementRevision ?? 1) !== item.revision) continue;
      await db.studentLessonCompletion.upsert({ where: { id: recordId('lesson-completion', studentId, item.lessonId, String(item.revision)) },
        create: { id: recordId('lesson-completion', studentId, item.lessonId, String(item.revision)),
        studentId, lessonId: item.lessonId, requirementRevision: item.revision,
        requirementSnapshot: item.snapshot, completedAt: item.completedAt }, update: {} });
    }
  }

  // Called within the source transaction, so a completed source and its revision snapshot commit together.
  async reconcileLesson(studentId: string, lessonId: string, db: Prisma.TransactionClient) {
    const lesson = await db.lesson.findUnique({ where: { id: lessonId }, include: { topic: true } });
    if (!lesson) return;
    const result = this.evaluate(studentId, await this.load(db, lesson.topic.classId,
      lesson.topic.subjectId, [studentId], new Date()));
    await this.persist(db, studentId, result.pending.filter((row) => row.lessonId === lessonId));
  }

  async studentCourse(studentId: string, classId: string, subjectId: string) {
    return this.prisma.$transaction(async (db) => {
      await this.studentContext(db, studentId, classId, subjectId);
      const result = this.evaluate(studentId, await this.load(db, classId, subjectId, [studentId], new Date()));
      await this.persist(db, studentId, result.pending);
      const { pending: _pending, ...publicResult } = result;
      return { classId, subjectId, ...publicResult };
    });
  }

  async teacherCourse(actor: AuthenticatedUser, classId: string, subjectId: string) {
    await this.teacherContext(actor, classId, subjectId);
    const roster = await this.prisma.classStudentEnrollment.findMany({ where: { classId, isActive: true, ...live,
      student: { role: 'STUDENT', status: 'ACTIVE' } },
      include: { student: { select: { id: true, fullName: true, accountName: true } } },
      orderBy: { student: { fullName: 'asc' } } });
    const ids = roster.map((row) => row.studentId);
    const data = await this.load(this.prisma, classId, subjectId, ids, new Date());
    return { classId, subjectId, students: roster.map((row) => {
      const { pending: _pending, ...progress } = this.evaluate(row.studentId, data);
      return { ...progress, fullName: row.student.fullName, accountName: row.student.accountName };
    }) };
  }

  async recordResourceAccess(studentId: string, resourceId: string) {
    return this.prisma.$transaction(async (db) => {
      const resource = await db.lessonResource.findUnique({ where: { id: resourceId },
        include: { lesson: { include: { topic: true } }, material: true } });
      const now = new Date();
      if (!resource || resource.deletedAt || !isContentVisible(resource, now) ||
        !isContentVisible(resource.lesson, now) || !isContentVisible(resource.lesson.topic, now, true) ||
        (resource.type !== 'LINK' && (!resource.material || resource.material.deletedAt || resource.material.status !== 'READY')))
        throw new NotFoundException('Tài nguyên không còn truy cập được');
      await this.studentContext(db, studentId, resource.lesson.topic.classId, resource.lesson.topic.subjectId);
      await db.studentResourceProgress.upsert({ where: { id: recordId('resource-view', studentId, resourceId) },
        create: { id: recordId('resource-view', studentId, resourceId), studentId, resourceId,
          firstViewedAt: now, lastViewedAt: now, completedAt: now },
        update: { lastViewedAt: now } });
      const result = this.evaluate(studentId, await this.load(db, resource.lesson.topic.classId,
        resource.lesson.topic.subjectId, [studentId], now));
      await this.persist(db, studentId, result.pending);
    });
  }

  async completeEmptyLesson(studentId: string, lessonId: string) {
    return this.prisma.$transaction(async (db) => {
      const lesson = await db.lesson.findUnique({ where: { id: lessonId }, include: { topic: true } });
      if (!lesson || !isContentVisible(lesson, new Date()) || !isContentVisible(lesson.topic, new Date(), true))
        throw new NotFoundException('Bài học chưa khả dụng');
      await this.studentContext(db, studentId, lesson.topic.classId, lesson.topic.subjectId);
      const result = this.evaluate(studentId, await this.load(db, lesson.topic.classId,
        lesson.topic.subjectId, [studentId], new Date()));
      const current = result.topics.flatMap((topic) => topic.lessons).find((row) => row.id === lessonId);
      if (!current || current.requiredActivities !== 0)
        throw new ConflictException('Chỉ có thể đánh dấu thủ công bài học không có hoạt động bắt buộc');
      const now = new Date();
      await db.studentLessonCompletion.upsert({ where: { id: recordId('lesson-completion', studentId, lessonId,
        String(lesson.requirementRevision ?? 1)) }, create: { id: recordId('lesson-completion', studentId, lessonId,
          String(lesson.requirementRevision ?? 1)), studentId, lessonId, requirementRevision: lesson.requirementRevision ?? 1,
        requirementSnapshot: { required: [], rule: 'MANUAL_EMPTY_LESSON' }, completedAt: now }, update: {} });
      return { lessonId, status: 'COMPLETED' };
    });
  }

  async lessonHistory(studentId: string, lessonId: string) {
    const records = await this.prisma.studentLessonCompletion.findMany({ where: { studentId, lessonId },
      select: { requirementRevision: true, completedAt: true }, orderBy: { requirementRevision: 'asc' } });
    if (!records.length) throw new NotFoundException('Chưa có lịch sử hoàn thành bài học');
    return { lessonId, completions: records };
  }
}
