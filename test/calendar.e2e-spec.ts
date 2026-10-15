import { randomUUID } from 'node:crypto';
import { PrismaClient } from '@prisma/client';
import { PrismaService } from '../src/database/prisma.service';
import { CalendarService } from '../src/modules/calendar/calendar.service';
import { AuthenticatedUser } from '../src/common/interfaces/authenticated-user.interface';
import { UserRole } from '../src/common/enums/user-role.enum';
import { UserStatus } from '../src/common/enums/user-status.enum';

const integration = process.env.RUN_CALENDAR_INTEGRATION === '1' ? describe : describe.skip;
integration('Calendar reads source collections with a rollback-only fixture', () => {
  const prisma = new PrismaClient();
  afterAll(async () => prisma.$disconnect());

  it('enforces range, audience, lifecycle, source changes and attempt states', async () => {
    if (process.env.NODE_ENV === 'production') throw new Error('Never run Calendar fixtures in production');
    const rollback = new Error('ROLLBACK_CALENDAR_FIXTURE');
    const prefix = `cal_${randomUUID().replace(/-/g, '').slice(0, 12)}`;
    let assignmentId = '';
    let examId = '';
    try {
      await prisma.$transaction(async (tx) => {
        const year = await tx.academicYear.create({ data: { name: prefix,
          startsAt: new Date('2026-09-01T00:00:00Z'), endsAt: new Date('2027-06-01T00:00:00Z'),
          status: 'ACTIVE' } });
        const term = await tx.term.create({ data: { academicYearId: year.id, name: prefix,
          startsAt: year.startsAt, endsAt: year.endsAt, status: 'ACTIVE' } });
        const cls = await tx.schoolClass.create({ data: { academicYearId: year.id,
          code: prefix, name: prefix } });
        const subject = await tx.subject.create({ data: { code: prefix, name: prefix } });
        const teacher = await tx.user.create({ data: { accountName: `${prefix}_t`,
          fullName: 'Calendar Teacher', passwordHash: 'no-login', role: 'TEACHER' } });
        const student = await tx.user.create({ data: { accountName: `${prefix}_s`,
          fullName: 'Calendar Student', passwordHash: 'no-login', role: 'STUDENT' } });
        const outsider = await tx.user.create({ data: { accountName: `${prefix}_o`,
          fullName: 'Other Student', passwordHash: 'no-login', role: 'STUDENT' } });
        const enrollment = await tx.classStudentEnrollment.create({ data: {
          classId: cls.id, studentId: student.id } });
        await tx.subjectTeacherAssignment.create({ data: { classId: cls.id,
          subjectId: subject.id, teacherId: teacher.id } });
        const topic = await tx.classTopic.create({ data: { classId: cls.id,
          subjectId: subject.id, teacherId: teacher.id, name: prefix, status: 'PUBLISHED' } });
        const lesson = await tx.lesson.create({ data: { topicId: topic.id,
          title: prefix, createdBy: teacher.id, status: 'PUBLISHED' } });
        const dueAt = new Date('2026-10-04T16:59:00.000Z'); // 23:59 on 04/10 in Vietnam
        const assignment = await tx.assignment.create({ data: { lessonId: lesson.id,
          termId: term.id, title: 'Due at 23:59', createdBy: teacher.id,
          status: 'PUBLISHED', publishedAt: new Date('2026-09-30T00:00:00Z'), dueAt } });
        assignmentId = assignment.id;
        await tx.assignmentRecipient.create({ data: { assignmentId: assignment.id,
          studentId: student.id, enrollmentId: enrollment.id,
          studentName: student.fullName, studentAccount: student.accountName } });
        const sameDay = await tx.assignment.create({ data: { lessonId: lesson.id,
          termId: term.id, title: 'Second deadline', createdBy: teacher.id,
          status: 'PUBLISHED', publishedAt: new Date('2026-09-30T00:00:00Z'), dueAt } });
        await tx.assignmentRecipient.create({ data: { assignmentId: sameDay.id,
          studentId: student.id, enrollmentId: enrollment.id,
          studentName: student.fullName, studentAccount: student.accountName } });
        const midnight = await tx.assignment.create({ data: { lessonId: lesson.id,
          termId: term.id, title: 'Exactly midnight', createdBy: teacher.id,
          status: 'PUBLISHED', publishedAt: new Date('2026-09-30T00:00:00Z'),
          dueAt: new Date('2026-10-04T17:00:00.000Z') } });
        await tx.assignmentRecipient.create({ data: { assignmentId: midnight.id,
          studentId: student.id, enrollmentId: enrollment.id,
          studentName: student.fullName, studentAccount: student.accountName } });
        const draft = await tx.assignment.create({ data: { lessonId: lesson.id,
          termId: term.id, title: 'Draft', createdBy: teacher.id, dueAt } });
        await tx.assignmentRecipient.create({ data: { assignmentId: draft.id,
          studentId: student.id, enrollmentId: enrollment.id,
          studentName: student.fullName, studentAccount: student.accountName } });
        const archived = await tx.assignment.create({ data: { lessonId: lesson.id,
          termId: term.id, title: 'Archived', createdBy: teacher.id, dueAt,
          status: 'ARCHIVED', publishedAt: new Date('2026-09-30T00:00:00Z') } });
        await tx.assignmentRecipient.create({ data: { assignmentId: archived.id,
          studentId: student.id, enrollmentId: enrollment.id,
          studentName: student.fullName, studentAccount: student.accountName } });
        const exam = await tx.exam.create({ data: { title: 'Multi-day exam',
          kind: 'ASSIGNED_EXAM', teacherId: teacher.id, classId: cls.id,
          className: cls.name, subjectId: subject.id, subjectName: subject.name,
          questions: [], settings: { startsAt: '2026-09-30T16:30:00.000Z',
            endsAt: '2026-10-02T02:00:00.000Z', durationMinutes: 30,
            attemptsAllowed: 1 }, published: true, status: 'ENDED',
          audienceProvenance: 'SNAPSHOT' } });
        examId = exam.id;
        await tx.examRecipient.create({ data: { examId: exam.id, studentId: student.id,
          enrollmentId: enrollment.id } });
        const draftExam = await tx.exam.create({ data: { title: 'Draft exam',
          kind: 'ASSIGNED_EXAM', teacherId: teacher.id, classId: cls.id,
          className: cls.name, subjectId: subject.id, subjectName: subject.name,
          questions: [], settings: { startsAt: '2026-10-01T01:00:00.000Z',
            endsAt: '2026-10-01T02:00:00.000Z', durationMinutes: 30 },
          published: false, status: 'DRAFT', audienceProvenance: 'SNAPSHOT' } });
        await tx.examRecipient.create({ data: { examId: draftExam.id, studentId: student.id } });
        const archivedExam = await tx.exam.create({ data: { title: 'Archived exam',
          kind: 'ASSIGNED_EXAM', teacherId: teacher.id, classId: cls.id,
          className: cls.name, subjectId: subject.id, subjectName: subject.name,
          questions: [], settings: { startsAt: '2026-10-01T01:00:00.000Z',
            endsAt: '2026-10-01T02:00:00.000Z', durationMinutes: 30 },
          published: true, status: 'ARCHIVED', archivedAt: new Date(),
          audienceProvenance: 'SNAPSHOT' } });
        await tx.examRecipient.create({ data: { examId: archivedExam.id, studentId: student.id } });
        await tx.exam.create({ data: { title: 'Other audience exam',
          kind: 'ASSIGNED_EXAM', teacherId: teacher.id, classId: cls.id,
          className: cls.name, subjectId: subject.id, subjectName: subject.name,
          questions: [], settings: { startsAt: '2026-10-01T01:00:00.000Z',
            endsAt: '2026-10-01T02:00:00.000Z', durationMinutes: 30 },
          published: true, status: 'SCHEDULED', audienceProvenance: 'SNAPSHOT' } });
        const service = new CalendarService(tx as unknown as PrismaService);
        const actor = (id: string): AuthenticatedUser => ({ id, role: UserRole.STUDENT,
          accountName: prefix, status: UserStatus.ACTIVE, sessionId: 'fixture',
          permissions: ['learning.read'] });
        const first = await service.studentCalendar(actor(student.id), '2026-10-01', '2026-10-04');
        expect(first.events.map((event) => event.title)).toEqual([
          'Multi-day exam', 'Due at 23:59', 'Second deadline',
        ]);
        expect(first.events.find((event) => event.sourceId === exam.id)).toMatchObject({
          type: 'EXAM', endAt: '2026-10-02T02:00:00.000Z', sourceUrl: `/student/exams/${exam.id}` });
        expect((await service.studentCalendar(actor(outsider.id), '2026-10-01', '2026-10-04')).events).toEqual([]);
        await expect(service.studentCalendar({ ...actor(student.id), role: UserRole.TEACHER },
          '2026-10-01', '2026-10-04')).rejects.toThrow();
        expect((await service.studentCalendar(actor(student.id), '2026-10-04', '2026-10-04'))
          .events.some((event) => event.sourceId === midnight.id)).toBe(false);
        expect((await service.studentCalendar(actor(student.id), '2026-10-05', '2026-10-05'))
          .events.map((event) => event.sourceId)).toEqual([midnight.id]);
        await tx.assignment.update({ where: { id: assignment.id }, data: {
          dueAt: new Date('2026-10-05T16:59:00.000Z') } });
        expect((await service.studentCalendar(actor(student.id), '2026-10-04', '2026-10-04'))
          .events.some((event) => event.sourceId === assignment.id)).toBe(false);
        expect((await service.studentCalendar(actor(student.id), '2026-10-05', '2026-10-05'))
          .events.find((event) => event.sourceId === assignment.id)?.dueAt).toBe('2026-10-05T16:59:00.000Z');
        await tx.submission.create({ data: { assignmentId: assignment.id,
          studentId: student.id, attemptNumber: 1, idempotencyKey: prefix,
          payloadHash: prefix, submittedAt: new Date(), isLate: false,
          assignmentSnapshot: {}, maxScore: 10 } });
        expect((await service.studentCalendar(actor(student.id), '2026-10-05', '2026-10-05'))
          .events.find((event) => event.sourceId === assignment.id)?.status).toBe('SUBMITTED');
        await tx.examAttempt.create({ data: { examId: exam.id, studentId: student.id,
          studentName: student.fullName, answers: [], status: 'SUBMITTED',
          gradingStatus: 'FINALIZED' } });
        expect((await service.studentCalendar(actor(student.id), '2026-10-01', '2026-10-01'))
          .events.find((event) => event.sourceId === exam.id)?.status).toBe('FINALIZED');
        await tx.exam.update({ where: { id: exam.id }, data: { settings: {
          startsAt: '2026-10-06T01:00:00.000Z', endsAt: '2026-10-06T02:00:00.000Z',
          durationMinutes: 30, attemptsAllowed: 1 } } });
        expect((await service.studentCalendar(actor(student.id), '2026-10-01', '2026-10-01'))
          .events.some((event) => event.sourceId === exam.id)).toBe(false);
        expect((await service.studentCalendar(actor(student.id), '2026-10-06', '2026-10-06'))
          .events.some((event) => event.sourceId === exam.id)).toBe(true);
        await tx.exam.update({ where: { id: exam.id }, data: { archivedAt: new Date(), status: 'ARCHIVED' } });
        expect((await service.studentCalendar(actor(student.id), '2026-10-06', '2026-10-06'))
          .events.some((event) => event.sourceId === exam.id)).toBe(false);
        await tx.classStudentEnrollment.update({ where: { id: enrollment.id },
          data: { isActive: false } });
        expect((await service.studentCalendar(actor(student.id), '2026-10-05', '2026-10-05'))
          .events.some((event) => event.sourceId === assignment.id)).toBe(false);
        await tx.exam.update({ where: { id: exam.id }, data: { archivedAt: null,
          status: 'SCHEDULED' } });
        expect((await service.studentCalendar(actor(student.id), '2026-10-06', '2026-10-06'))
          .events.some((event) => event.sourceId === exam.id)).toBe(true);
        throw rollback;
      }, { timeout: 180000, maxWait: 10000 });
    } catch (error) { if (error !== rollback) throw error; }
    expect(await prisma.assignment.count({ where: { id: assignmentId } })).toBe(0);
    expect(await prisma.exam.count({ where: { id: examId } })).toBe(0);
  }, 180000);
});
