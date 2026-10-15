import { randomUUID } from 'node:crypto';
import { Prisma, PrismaClient } from '@prisma/client';
import { PrismaService } from '../src/database/prisma.service';
import { ProgressService } from '../src/modules/academic-data/application/services/progress.service';
import { AuthenticatedUser } from '../src/common/interfaces/authenticated-user.interface';
import { UserRole } from '../src/common/enums/user-role.enum';
import { UserStatus } from '../src/common/enums/user-status.enum';

const integration = process.env.RUN_PROGRESS_COMPLETION_INTEGRATION === '1' ? describe : describe.skip;
integration('Progress/Completion with rollback-only MongoDB fixture', () => {
  const prisma = new PrismaClient();
  afterAll(async () => prisma.$disconnect());

  it('derives activity completion, snapshots revision and retains history across archive/transfer', async () => {
    if (process.env.NODE_ENV === 'production') throw new Error('Never run Progress fixtures in production');
    const rollback = new Error('ROLLBACK_PROGRESS_FIXTURE');
    const prefix = `progress_${randomUUID().replace(/-/g, '').slice(0, 12)}`;
    let fixtureLessonId = '';
    let fixtureResourceId = '';
    try {
      await prisma.$transaction(async (tx) => {
        const now = new Date();
        const year = await tx.academicYear.create({ data: { name: prefix,
          startsAt: new Date(now.getTime() - 86_400_000), endsAt: new Date(now.getTime() + 86_400_000),
          status: 'ACTIVE' } });
        const term = await tx.term.create({ data: { academicYearId: year.id, name: prefix,
          startsAt: year.startsAt, endsAt: year.endsAt, status: 'ACTIVE' } });
        const schoolClass = await tx.schoolClass.create({ data: { academicYearId: year.id,
          code: prefix, name: prefix } });
        const subject = await tx.subject.create({ data: { code: prefix, name: prefix } });
        const teacher = await tx.user.create({ data: { accountName: `${prefix}_teacher`,
          fullName: 'Original Teacher', passwordHash: 'no-login', role: 'TEACHER' } });
        const replacement = await tx.user.create({ data: { accountName: `${prefix}_replacement`,
          fullName: 'Replacement Teacher', passwordHash: 'no-login', role: 'TEACHER' } });
        const student = await tx.user.create({ data: { accountName: `${prefix}_student`,
          fullName: 'Student One', passwordHash: 'no-login', role: 'STUDENT' } });
        const excused = await tx.user.create({ data: { accountName: `${prefix}_excused`,
          fullName: 'Excused Student', passwordHash: 'no-login', role: 'STUDENT' } });
        const joinedLater = await tx.user.create({ data: { accountName: `${prefix}_late`,
          fullName: 'Late Student', passwordHash: 'no-login', role: 'STUDENT' } });
        const enrollment = await tx.classStudentEnrollment.create({ data: {
          classId: schoolClass.id, studentId: student.id,
        } });
        const excusedEnrollment = await tx.classStudentEnrollment.create({ data: {
          classId: schoolClass.id, studentId: excused.id,
        } });
        await tx.subjectTeacherAssignment.create({ data: { classId: schoolClass.id,
          subjectId: subject.id, teacherId: teacher.id } });
        const topic = await tx.classTopic.create({ data: { classId: schoolClass.id,
          subjectId: subject.id, teacherId: teacher.id, name: prefix, status: 'PUBLISHED',
          publishedAt: now } });
        const lesson = await tx.lesson.create({ data: { topicId: topic.id,
          title: prefix, createdBy: teacher.id, status: 'PUBLISHED', publishedAt: now } });
        fixtureLessonId = lesson.id;
        const resource = await tx.lessonResource.create({ data: { lessonId: lesson.id,
          title: 'Required link', type: 'LINK', linkUrl: 'https://example.org/lesson',
          createdBy: teacher.id, status: 'PUBLISHED', publishedAt: now } });
        fixtureResourceId = resource.id;
        const draftResource = await tx.lessonResource.create({ data: { lessonId: lesson.id,
          title: 'Draft link', type: 'LINK', linkUrl: 'https://example.org/draft',
          createdBy: teacher.id, status: 'DRAFT' } });
        await tx.lessonResource.create({ data: { lessonId: lesson.id, title: 'Optional link',
          type: 'LINK', linkUrl: 'https://example.org/extra', createdBy: teacher.id,
          requiredForCompletion: false, status: 'PUBLISHED', publishedAt: now } });
        const assignment = await tx.assignment.create({ data: { lessonId: lesson.id, termId: term.id,
          title: prefix, createdBy: teacher.id, status: 'PUBLISHED', publishedAt: now } });
        await tx.assignmentRecipient.create({ data: { assignmentId: assignment.id, studentId: student.id,
          enrollmentId: enrollment.id, studentName: student.fullName,
          studentAccount: student.accountName } });
        await tx.assignmentRecipient.create({ data: { assignmentId: assignment.id, studentId: excused.id,
          enrollmentId: excusedEnrollment.id, studentName: excused.fullName,
          studentAccount: excused.accountName, excusedAt: now, excusedBy: teacher.id,
          excuseReason: 'Approved exception' } });
        const exam = await tx.exam.create({ data: { kind: 'ASSIGNED_EXAM', teacherId: teacher.id,
          classId: schoolClass.id, subjectId: subject.id, lessonId: lesson.id,
          title: prefix, questions: [], totalPoints: 10, settings: {
            startsAt: new Date(now.getTime() - 60_000).toISOString(),
            endsAt: new Date(now.getTime() + 60_000).toISOString(),
            durationMinutes: 30, attemptsAllowed: 2,
          }, status: 'ONGOING', published: true, audienceProvenance: 'SNAPSHOT' } });
        await tx.examRecipient.create({ data: { examId: exam.id, studentId: student.id,
          enrollmentId: enrollment.id } });
        const scoped = new Proxy(tx, { get(target, property) {
          if (property === '$transaction')
            return <T>(work: (client: Prisma.TransactionClient) => Promise<T>) => work(tx);
          return Reflect.get(target, property) as unknown;
        } }) as unknown as PrismaService;
        const progress = new ProgressService(scoped);
        const actor = (id: string): AuthenticatedUser => ({ id, role: UserRole.TEACHER,
          permissions: ['teaching.read'], accountName: prefix, status: UserStatus.ACTIVE,
          sessionId: 'fixture' });
        const initial = await progress.studentCourse(student.id, schoolClass.id, subject.id);
        expect(initial).toMatchObject({ percent: 0, requiredLessons: 1, completedLessons: 0 });
        expect(initial.topics[0].lessons[0]).toMatchObject({ status: 'NOT_STARTED',
          requiredActivities: 3, completedActivities: 0 });
        await expect(progress.recordResourceAccess(replacement.id, resource.id)).rejects.toThrow();
        await expect(progress.recordResourceAccess(student.id, draftResource.id)).rejects.toThrow();
        expect(await tx.studentResourceProgress.count({ where: { resourceId: resource.id } })).toBe(0);
        await progress.recordResourceAccess(student.id, resource.id);
        await progress.recordResourceAccess(student.id, resource.id);
        expect(await tx.studentResourceProgress.count({ where: { studentId: student.id,
          resourceId: resource.id } })).toBe(1);
        expect((await progress.studentCourse(student.id, schoolClass.id, subject.id)).topics[0].lessons[0])
          .toMatchObject({ status: 'IN_PROGRESS', completedActivities: 1, requiredActivities: 3 });
        await tx.submission.create({ data: { assignmentId: assignment.id, studentId: student.id,
          attemptNumber: 1, idempotencyKey: `${prefix}_submit`, payloadHash: 'fixture',
          status: 'WAITING_FOR_GRADING', submittedAt: now, isLate: true,
          textContent: 'Late but valid', maxScore: 10, assignmentSnapshot: {} } });
        const partial = await tx.examAttempt.create({ data: { examId: exam.id, studentId: student.id,
          studentName: student.fullName, status: 'SUBMITTED', gradingStatus: 'PARTIAL',
          submittedAt: now, answers: [], score: 0 } });
        const afterSubmit = await progress.studentCourse(student.id, schoolClass.id, subject.id);
        expect(afterSubmit.topics[0].lessons[0]).toMatchObject({ status: 'IN_PROGRESS',
          completedActivities: 2, requiredActivities: 3 });
        expect(afterSubmit.topics[0].lessons[0].activities.find((item) => item.type === 'ASSIGNMENT'))
          .toMatchObject({ status: 'COMPLETED', late: true });
        await tx.examAttempt.update({ where: { id: partial.id }, data: {
          gradingStatus: 'FINALIZED', finalizedAt: now,
        } });
        const complete = await progress.studentCourse(student.id, schoolClass.id, subject.id);
        expect(complete).toMatchObject({ percent: 100, completedLessons: 1 });
        expect(complete.topics[0]).toMatchObject({ percent: 100, completedLessons: 1 });
        expect(complete.topics[0].lessons[0]).toMatchObject({ status: 'COMPLETED',
          requiredActivities: 3, completedActivities: 3, completedRevision: 1 });
        expect(await tx.studentLessonCompletion.count({ where: { studentId: student.id,
          lessonId: lesson.id } })).toBe(1);
        await progress.recordResourceAccess(excused.id, resource.id);
        const excusedResult = await progress.studentCourse(excused.id, schoolClass.id, subject.id);
        expect(excusedResult.topics[0].lessons[0]).toMatchObject({ status: 'COMPLETED',
          requiredActivities: 2, completedActivities: 2 });
        expect(excusedResult.topics[0].lessons[0].activities.find((item) => item.type === 'ASSIGNMENT'))
          .toMatchObject({ status: 'EXCUSED' });
        await tx.lesson.update({ where: { id: lesson.id }, data: { requirementRevision: { increment: 1 } } });
        const revisionTwoResource = await tx.lessonResource.create({ data: { lessonId: lesson.id, title: 'New required link',
          type: 'LINK', linkUrl: 'https://example.org/new', createdBy: replacement.id,
          status: 'PUBLISHED', publishedAt: now } });
        const protectedResult = await progress.studentCourse(student.id, schoolClass.id, subject.id);
        expect(protectedResult.topics[0].lessons[0]).toMatchObject({ status: 'COMPLETED',
          completedRevision: 1, requirementRevision: 2, protectedByPriorRevision: true });
        await progress.recordResourceAccess(student.id, revisionTwoResource.id);
        expect((await progress.studentCourse(student.id, schoolClass.id, subject.id)).topics[0].lessons[0])
          .toMatchObject({ status: 'COMPLETED', completedRevision: 2,
            requirementRevision: 2, protectedByPriorRevision: false });
        expect(await tx.studentLessonCompletion.count({ where: { studentId: student.id,
          lessonId: lesson.id } })).toBe(2);
        await tx.classStudentEnrollment.create({ data: { classId: schoolClass.id,
          studentId: joinedLater.id } });
        const newStudent = await progress.studentCourse(joinedLater.id, schoolClass.id, subject.id);
        expect(newStudent.topics[0].lessons[0]).toMatchObject({ status: 'NOT_STARTED',
          requiredActivities: 2, completedActivities: 0 });
        const teacherView = await progress.teacherCourse(actor(teacher.id), schoolClass.id, subject.id);
        expect(teacherView.students).toHaveLength(3);
        await tx.subjectTeacherAssignment.update({ where: { classId_subjectId: {
          classId: schoolClass.id, subjectId: subject.id,
        } }, data: { teacherId: replacement.id } });
        await expect(progress.teacherCourse(actor(teacher.id), schoolClass.id, subject.id)).rejects.toThrow();
        expect((await progress.teacherCourse(actor(replacement.id), schoolClass.id, subject.id)).students)
          .toHaveLength(3);
        const secondTopic = await tx.classTopic.create({ data: { classId: schoolClass.id,
          subjectId: subject.id, name: `${prefix}_second`, teacherId: replacement.id,
          status: 'PUBLISHED', publishedAt: now } });
        const otherLessons = [];
        for (let index = 0; index < 5; index++) {
          otherLessons.push(await tx.lesson.create({ data: { topicId: secondTopic.id,
            title: `Lesson ${index}`, createdBy: replacement.id, status: 'PUBLISHED', publishedAt: now } }));
        }
        await tx.lesson.create({ data: { topicId: secondTopic.id, title: 'Optional lesson',
          createdBy: replacement.id, requiredForCompletion: false,
          status: 'PUBLISHED', publishedAt: now } });
        await tx.lesson.create({ data: { topicId: secondTopic.id, title: 'Draft lesson',
          createdBy: replacement.id, status: 'DRAFT' } });
        for (const extra of otherLessons.slice(0, 3)) {
          await progress.completeEmptyLesson(student.id, extra.id);
          await progress.completeEmptyLesson(student.id, extra.id);
          expect(await tx.studentLessonCompletion.count({ where: { studentId: student.id,
            lessonId: extra.id } })).toBe(1);
        }
        const sixLessons = await progress.studentCourse(student.id, schoolClass.id, subject.id);
        expect(sixLessons).toMatchObject({ requiredLessons: 6, completedLessons: 4, percent: 66.67 });
        expect(sixLessons.topics.find((item) => item.id === secondTopic.id))
          .toMatchObject({ requiredLessons: 5, completedLessons: 3, percent: 60 });
        await tx.lesson.update({ where: { id: lesson.id }, data: { status: 'ARCHIVED' } });
        await tx.classTopic.update({ where: { id: secondTopic.id }, data: { status: 'ARCHIVED' } });
        expect((await progress.studentCourse(student.id, schoolClass.id, subject.id)).requiredLessons).toBe(0);
        await tx.classStudentEnrollment.update({ where: { id: enrollment.id }, data: { isActive: false } });
        await expect(progress.studentCourse(student.id, schoolClass.id, subject.id)).rejects.toThrow();
        expect((await progress.lessonHistory(student.id, lesson.id)).completions)
          .toEqual(expect.arrayContaining([expect.objectContaining({ requirementRevision: 1 })]));
        throw rollback;
      }, { timeout: 180000, maxWait: 10000 });
    } catch (error) {
      if (error !== rollback) throw error;
    }
    expect(await prisma.academicYear.count({ where: { name: prefix } })).toBe(0);
    expect(await prisma.studentLessonCompletion.count({ where: { lessonId: fixtureLessonId } })).toBe(0);
    expect(await prisma.studentResourceProgress.count({ where: { resourceId: fixtureResourceId } })).toBe(0);
  }, 180000);
});
