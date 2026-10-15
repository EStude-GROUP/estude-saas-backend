import { ForbiddenException, Injectable } from '@nestjs/common';
import { UserRole } from '../../common/enums/user-role.enum';
import { AuthenticatedUser } from '../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../database/prisma.service';
import { isContentVisible } from '../academic-data/domain/content-visibility';
import { isAssignedExamRecord } from '../assessment/domain/assigned-exam';
import { assignmentCalendarState, examCalendarState } from './calendar-state';
import { CALENDAR_TIME_ZONE, calendarRange } from './calendar-time';
import { effectiveAssignment, effectiveExam } from './learning-exceptions';
import { currentExamLearning, hasExamContinuationProof } from '../assessment/domain/exam-learning-access';
import { recipientCoversMembership } from '../academic-data/domain/learning-membership';

const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };

type CalendarEvent = {
  type: 'ASSIGNMENT_DEADLINE' | 'EXAM';
  sourceId: string;
  title: string;
  startAt: string;
  endAt: string | null;
  dueAt: string | null;
  availableFrom: string | null;
  subject: { id: string; name: string };
  schoolClass: { id: string; name: string; code: string };
  status: string;
  sourceUrl: string;
  hasPersonalSchedule: boolean;
  canStart: boolean;
  canSubmit: boolean;
  canResume: boolean;
  historyOnly?: boolean;
};

@Injectable()
export class CalendarService {
  constructor(private readonly prisma: PrismaService) {}

  async studentCalendar(actor: AuthenticatedUser, from: string, to: string) {
    if (actor.role !== UserRole.STUDENT)
      throw new ForbiddenException('Chỉ học sinh xem Calendar của mình');
    const { fromUtc, toExclusiveUtc } = calendarRange(from, to);
    const now = new Date();
    // Look up this student's overrides before filtering source dates: a personal
    // deadline/window may fall in this range while the class schedule does not.
    const [personalAssignments, personalExams, ownedAttempts] = await Promise.all([
      this.prisma.assignmentRecipient.findMany({ where: { studentId: actor.id },
        select: { assignmentId: true, learningOverride: true } }),
      this.prisma.examRecipient.findMany({ where: { studentId: actor.id },
        select: { examId: true, learningOverride: true } }),
      this.prisma.examAttempt.findMany({ where: { studentId: actor.id } }),
    ]);
    const extraAssignments = personalAssignments.filter((row) => row.learningOverride).map((row) => row.assignmentId);
    const extraExams = personalExams.filter((row) => row.learningOverride).map((row) => row.examId);
    const [assignments, rawExamIds, enrollments] = await Promise.all([
      this.prisma.assignment.findMany({ where: {
        AND: [live, { OR: [{ dueAt: { gte: fromUtc, lt: toExclusiveUtc } }, { id: { in: extraAssignments } }] }],
        status: 'PUBLISHED', publishedAt: { not: null },
        recipients: { some: { studentId: actor.id } },
      }, include: {
        lesson: { include: { topic: true } },
        recipients: { where: { studentId: actor.id }, select: { excusedAt: true, learningOverride: true, lastAttemptNumber: true, enrollmentId: true, assignedAt: true } },
      } }),
      this.prisma.exam.aggregateRaw({ pipeline: [
        { $match: { published: true, archived_at: null, deleted_at: null,
          status: { $nin: ['DRAFT', 'ARCHIVED'] },
          kind: { $ne: 'STUDY_COACH' },
          'settings.startsAt': { $lt: toExclusiveUtc.toISOString() },
          'settings.endsAt': { $gt: fromUtc.toISOString() },
        } },
        { $project: { _id: 1 } },
      ] }),
      this.prisma.classStudentEnrollment.findMany({ where: {
        studentId: actor.id, isActive: true, ...live,
      }, select: { classId: true, id: true, joinedAt: true } }),
    ]);
    const examIds = (rawExamIds as unknown as Array<{ _id?: { $oid?: string } | string }>).map((row) =>
      typeof row._id === 'string' ? row._id : row._id?.$oid).filter((id): id is string =>
      typeof id === 'string' && /^[a-f\d]{24}$/i.test(id));
    const allExamIds = [...new Set([...examIds, ...extraExams, ...ownedAttempts.filter((row) =>
      row.status === 'IN_PROGRESS' && hasExamContinuationProof(row)).map((row) => row.examId)])];
    const exams = allExamIds.length ? await this.prisma.exam.findMany({ where: {
      id: { in: allExamIds },
    } }) : [];
    const assignedExams = exams.filter(isAssignedExamRecord);
    const assignmentPairs = assignments.map((row) => ({
      classId: row.lesson.topic.classId, subjectId: row.lesson.topic.subjectId,
    }));
    const classIds = [...new Set([...assignmentPairs.map((row) => row.classId),
      ...assignedExams.map((row) => row.classId)])];
    const subjectIds = [...new Set([...assignmentPairs.map((row) => row.subjectId),
      ...assignedExams.map((row) => row.subjectId)])];
    const [teaching, classes, subjects, recipients, submissions, attempts, terms] = await Promise.all([
      this.prisma.subjectTeacherAssignment.findMany({ where: {
        classId: { in: classIds }, subjectId: { in: subjectIds }, isActive: true, ...live,
        schoolClass: { isActive: true, ...live }, subject: { isActive: true, ...live },
      }, select: { classId: true, subjectId: true } }),
      this.prisma.schoolClass.findMany({ where: { id: { in: classIds }, ...live },
        select: { id: true, name: true, code: true, academicYearId: true, isActive: true } }),
      this.prisma.subject.findMany({ where: { id: { in: subjectIds }, ...live },
        select: { id: true, name: true, vietnameseName: true, isActive: true } }),
      this.prisma.examRecipient.findMany({ where: { examId: { in: assignedExams.map((row) => row.id) },
        studentId: actor.id }, select: { examId: true, learningOverride: true } }),
      this.prisma.submission.findMany({ where: { assignmentId: { in: assignments.map((row) => row.id) },
        studentId: actor.id }, select: { id: true, assignmentId: true, attemptNumber: true } }),
      this.prisma.examAttempt.findMany({ where: { examId: { in: assignedExams.map((row) => row.id) },
        studentId: actor.id }, select: { id: true, examId: true, status: true, gradingStatus: true,
        startedAt: true, expiresAt: true, autoSubmitEligible: true, questionSnapshot: true } }),
      this.prisma.term.findMany({ where: { id: { in: [...new Set([...assignments.map((row) => row.termId),
        ...assignedExams.flatMap((row) => row.termId ? [row.termId] : [])])] } },
        select: { id: true, academicYearId: true, status: true, deletedAt: true } }),
    ]);
    const years = await this.prisma.academicYear.findMany({ where: { id: { in: [...new Set(classes.map((row) => row.academicYearId))] } },
      select: { id: true, status: true, deletedAt: true } });
    const yearById = new Map(years.map((row) => [row.id, row]));
    const enrolled = new Set(enrollments.map((row) => row.classId));
    const taught = new Set(teaching.map((row) => `${row.classId}:${row.subjectId}`));
    const classById = new Map(classes.map((row) => [row.id, row]));
    const subjectById = new Map(subjects.map((row) => [row.id, row]));
    const termById = new Map(terms.map((row) => [row.id, row]));
    const examRecipients = new Map(recipients.map((row) => [row.examId, row]));
    const latestSubmissions = new Map<string, (typeof submissions)[number]>();
    for (const row of submissions) {
      const previous = latestSubmissions.get(row.assignmentId);
      if (!previous || row.attemptNumber > previous.attemptNumber)
        latestSubmissions.set(row.assignmentId, row);
    }
    const attemptsByExam = new Map<string, typeof attempts>();
    for (const row of attempts) {
      const list = attemptsByExam.get(row.examId) ?? [];
      list.push(row);
      attemptsByExam.set(row.examId, list);
    }
    const events: CalendarEvent[] = [];
    for (const original of assignments) {
      const row = effectiveAssignment(original, original.recipients[0]?.learningOverride);
      const { lesson } = row;
      const { topic } = lesson;
      const cls = classById.get(topic.classId);
      const subject = subjectById.get(topic.subjectId);
      const term = termById.get(row.termId);
      if (!row.dueAt || row.dueAt < fromUtc || row.dueAt >= toExclusiveUtc || !row.recipients[0] || !cls || !subject || !term ||
        term.academicYearId !== cls.academicYearId || !enrolled.has(cls.id) ||
        !taught.has(`${cls.id}:${subject.id}`) ||
        row.courseOfferingId || topic.courseOfferingId ||
        !isContentVisible(topic, now, true) || !isContentVisible(lesson, now)) continue;
      const year = yearById.get(cls.academicYearId);
      const writable = cls.isActive && subject.isActive && !term.deletedAt && term.status === 'ACTIVE' &&
        !!year && !year.deletedAt && year.status === 'ACTIVE';
      const recipient = row.recipients[0];
      if (!recipientCoversMembership(recipient, enrollments.find((entry) => entry.classId === cls.id))) continue;
      const state = assignmentCalendarState(row, recipient, latestSubmissions.get(row.id) ?? null, now);
      const allowed = writable && !recipient.excusedAt && (row.allowResubmit || recipient.lastAttemptNumber === 0) &&
        (row.maxAttempts === null || recipient.lastAttemptNumber < row.maxAttempts) && ['OPEN', 'OVERDUE', 'SUBMITTED'].includes(state) &&
        (!row.availableFrom || now >= row.availableFrom) && (!row.cutoffAt || now < row.cutoffAt) &&
        (!row.dueAt || now <= row.dueAt || row.allowLateSubmission);
      events.push({ type: 'ASSIGNMENT_DEADLINE', sourceId: row.id, title: row.title,
        startAt: row.dueAt.toISOString(), endAt: null, dueAt: row.dueAt.toISOString(),
        availableFrom: row.availableFrom?.toISOString() ?? null,
        subject: { id: subject.id, name: subject.vietnameseName || subject.name },
        schoolClass: { id: cls.id, name: cls.name, code: cls.code },
        status: !writable && !latestSubmissions.has(row.id) && !recipient.excusedAt ? 'CLOSED' : state,
        hasPersonalSchedule: !!recipient.learningOverride, canStart: false, canResume: false, canSubmit: !!allowed,
        sourceUrl: `/student/assignments/${row.id}` });
    }
    for (const original of assignedExams) {
      const row = effectiveExam(original, examRecipients.get(original.id)?.learningOverride);
      const cls = classById.get(row.classId);
      const subject = subjectById.get(row.subjectId);
      const ownAttempts = attemptsByExam.get(row.id) ?? [];
      const running = ownAttempts.find((attempt) => attempt.status === 'IN_PROGRESS' &&
        hasExamContinuationProof(attempt) && !!attempt.expiresAt && now < attempt.expiresAt);
      if (!cls || !subject || row.courseOfferingId || row.archivedAt || row.status === 'ARCHIVED' ||
        row.deletedAt || (!running && (!row.published || row.status === 'DRAFT' || (row.audienceProvenance === 'SNAPSHOT'
        ? !examRecipients.has(row.id) : !enrolled.has(row.classId))))) continue;
      const settings = row.settings && typeof row.settings === 'object' &&
        !Array.isArray(row.settings) ? row.settings as Record<string, unknown> : {};
      const startsAt = running ? running.startedAt : typeof settings.startsAt === 'string' ? new Date(settings.startsAt) : null;
      const endsAt = running ? running.expiresAt : typeof settings.endsAt === 'string' ? new Date(settings.endsAt) : null;
      if (!startsAt || !endsAt || !Number.isFinite(startsAt.getTime()) ||
        !Number.isFinite(endsAt.getTime()) || startsAt >= toExclusiveUtc || endsAt <= fromUtc) continue;
      const duration = typeof settings.durationMinutes === 'number' ? settings.durationMinutes : 0;
      const term = row.termId ? termById.get(row.termId) : null;
      const year = cls && yearById.get(cls.academicYearId);
      const writable = !!term && term.academicYearId === cls.academicYearId && !term.deletedAt &&
        term.status === 'ACTIVE' && !!year && !year.deletedAt && year.status === 'ACTIVE';
      const state = examCalendarState(startsAt, endsAt, duration, ownAttempts, now);
      const current = await currentExamLearning(this.prisma, row, actor.id, now);
      if (!current && !running && !ownAttempts.length) continue;
      const continuation = running ?? (current ? ownAttempts.find((attempt) => attempt.status === 'IN_PROGRESS' &&
        !!attempt.expiresAt && now < attempt.expiresAt) : undefined);
      const canStart = writable && current && now >= startsAt && now < endsAt &&
        !ownAttempts.some((attempt) => attempt.status === 'IN_PROGRESS') && ownAttempts.length < Number(settings.attemptsAllowed);
      const personalRetry = !!examRecipients.get(row.id)?.learningOverride && !continuation &&
        ownAttempts.length < Number(settings.attemptsAllowed) && now < endsAt;
      events.push({ type: 'EXAM', sourceId: row.id, title: row.title,
        startAt: startsAt.toISOString(), endAt: endsAt.toISOString(), dueAt: null,
        availableFrom: null,
        subject: { id: subject.id, name: subject.vietnameseName || subject.name },
        schoolClass: { id: cls.id, name: cls.name, code: cls.code },
        status: !writable && !ownAttempts.length ? 'ENDED' : canStart ? 'OPEN' :
          personalRetry && now < startsAt ? 'UPCOMING' : state,
        hasPersonalSchedule: !!examRecipients.get(row.id)?.learningOverride,
        canStart,
        canResume: !!continuation && writable, canSubmit: false,
        historyOnly: !current,
        sourceUrl: continuation && writable ? `/student/attempts/${continuation.id}` : `/student/exams/${row.id}` });
    }
    events.sort((left, right) => left.startAt.localeCompare(right.startAt) ||
      left.type.localeCompare(right.type) || left.title.localeCompare(right.title) ||
      left.sourceId.localeCompare(right.sourceId));
    return { from, to, timeZone: CALENDAR_TIME_ZONE, serverNow: now.toISOString(), events };
  }
}
