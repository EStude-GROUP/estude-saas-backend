import { randomUUID } from 'node:crypto';
import { hash } from 'argon2';
import { Assignment, PrismaClient, User } from '@prisma/client';
import { Test } from '@nestjs/testing';
import { ConfigModule } from '@nestjs/config';
import { APP_GUARD } from '@nestjs/core';
import { INestApplication, ValidationPipe } from '@nestjs/common';
import request from 'supertest';
import appConfig from '../src/config/app.config';
import databaseConfig from '../src/config/database.config';
import jwtConfig from '../src/config/jwt.config';
import { AuthModule } from '../src/modules/auth/auth.module';
import { SessionCleanupService } from '../src/modules/auth/application/services/session-cleanup.service';
import { PermissionsModule } from '../src/modules/permissions/permissions.module';
import { PermissionsService } from '../src/modules/permissions/permissions.service';
import { defaultPolicy } from '../src/modules/permissions/permission-catalog';
import { PrismaService } from '../src/database/prisma.service';
import { JwtAuthGuard } from '../src/common/guards/jwt-auth.guard';
import { PermissionsGuard } from '../src/common/guards/permissions.guard';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';
import { AssignmentsModule } from '../src/modules/assignments/assignments.module';
import {
  ASSIGNMENT_CLOCK,
  AssignmentService,
} from '../src/modules/assignments/application/assignment.service';

const integration = process.env.RUN_ASSIGNMENT_INTEGRATION === '1' ? describe : describe.skip;
type TeacherDetail = Awaited<ReturnType<AssignmentService['teacherDetail']>>;
type StudentDetail = Awaited<ReturnType<AssignmentService['studentDetail']>>;
type PublicAttempt = Awaited<ReturnType<AssignmentService['submit']>>;
type TeacherAttempt = Awaited<ReturnType<AssignmentService['teacherAttempt']>>;
function assertOwned(condition: boolean, message: string) {
  if (!condition) throw new Error(message);
}

integration('Assignment HTTP flow (real auth and independent Mongo transactions)', () => {
  const prisma = new PrismaClient();
  afterAll(async () => prisma.$disconnect());
  it('distinguishes on-time, late, missing, zero and excused; preserves attempts and history across transfer/replacement/archive', async () => {
    if (process.env.NODE_ENV === 'production')
      throw new Error('Never run assignment fixtures in production');
    const prefix = `asg_${randomUUID().replace(/-/g, '').slice(0, 12)}`;
    const password = `Assignment-${randomUUID()}`;
    const passwordHash = await hash(password);
    const users: Array<Pick<User, 'id' | 'accountName' | 'role'>> = [];
    let yearId: string | undefined;
    let classId: string | undefined;
    let termId: string | undefined;
    let subjectId: string | undefined;
    let topicId: string | undefined;
    let lessonId: string | undefined;
    let app: INestApplication | undefined;
    let checks = 0;
    let serverTime = new Date('2026-10-01T07:50:00Z');
    const body = Buffer.from('%PDF-test\n');
    const storage = {
      assertPrivateSubmissionStorage: jest.fn(),
      assertObjectPrivate: jest.fn(),
      createUploadUrl: jest.fn().mockResolvedValue('https://storage.invalid/put'),
      getObjectMetadata: jest
        .fn()
        .mockResolvedValue({ size: body.length, contentType: 'application/pdf' }),
      getObjectBuffer: jest.fn().mockResolvedValue(body),
      putObject: jest.fn(),
      createDownloadUrl: jest.fn().mockResolvedValue('https://storage.invalid/private-download'),
      deleteObject: jest.fn(),
    };
    try {
      const user = async (suffix: string, role: 'TEACHER' | 'STUDENT' | 'ADMIN') => {
        const created = await prisma.user.create({
          data: {
            accountName: `${prefix}_${suffix}`.toLowerCase(),
            fullName: `${prefix} ${suffix}`,
            role,
            status: 'ACTIVE',
            passwordHash,
          },
        });
        users.push(created);
        return created;
      };
      const a = await user('teacher_a', 'TEACHER');
      const b = await user('teacher_b', 'TEACHER');
      const other = await user('other_teacher', 'TEACHER');
      const students: User[] = [];
      for (const suffix of ['A', 'B', 'C', 'D', 'E', 'stranger'])
        students.push(await user(`student_${suffix}`, 'STUDENT'));
      const admin = await user('admin', 'ADMIN');
      const year = await prisma.academicYear.create({
        data: {
          name: prefix,
          startsAt: new Date('2026-09-01'),
          endsAt: new Date('2027-06-01'),
          status: 'ACTIVE',
        },
      });
      yearId = year.id;
      const term = await prisma.term.create({
        data: {
          academicYearId: year.id,
          name: prefix,
          startsAt: year.startsAt,
          endsAt: year.endsAt,
          status: 'ACTIVE',
        },
      });
      termId = term.id;
      const cls = await prisma.schoolClass.create({
        data: { academicYearId: year.id, name: prefix, code: prefix },
      });
      classId = cls.id;
      const subject = await prisma.subject.create({ data: { code: prefix, name: prefix } });
      subjectId = subject.id;
      const teaching = await prisma.subjectTeacherAssignment.create({
        data: { classId: cls.id, subjectId: subject.id, teacherId: a.id },
      });
      for (const student of students.slice(0, 5))
        await prisma.classStudentEnrollment.create({
          data: { classId: cls.id, studentId: student.id },
        });
      const topic = await prisma.classTopic.create({
        data: {
          classId: cls.id,
          subjectId: subject.id,
          teacherId: a.id,
          name: prefix,
          status: 'PUBLISHED',
          publishedAt: serverTime,
        },
      });
      topicId = topic.id;
      const lesson = await prisma.lesson.create({
        data: {
          topicId: topic.id,
          title: prefix,
          createdBy: a.id,
          status: 'PUBLISHED',
          publishedAt: serverTime,
        },
      });
      lessonId = lesson.id;
      const mod = await Test.createTestingModule({
        imports: [
          ConfigModule.forRoot({ isGlobal: true, load: [appConfig, databaseConfig, jwtConfig] }),
          AuthModule,
          PermissionsModule,
          AssignmentsModule,
        ],
        providers: [
          { provide: APP_GUARD, useClass: JwtAuthGuard },
          { provide: APP_GUARD, useClass: PermissionsGuard },
        ],
      })
        .overrideProvider(PrismaService)
        .useValue(prisma)
        .overrideProvider(S3StorageService)
        .useValue(storage)
        .overrideProvider(SessionCleanupService)
        .useValue({})
        .overrideProvider(ASSIGNMENT_CLOCK)
        .useValue({ now: () => serverTime })
        .compile();
      jest
        .spyOn(mod.get(PermissionsService), 'snapshot')
        .mockResolvedValue({ revision: 0, policy: defaultPolicy() });
      app = mod.createNestApplication();
      app.useGlobalPipes(
        new ValidationPipe({ transform: true, whitelist: true, forbidNonWhitelisted: true }),
      );
      await app.init();
      const login = async (u: (typeof users)[number]) => {
        const response = await request(app!.getHttpServer())
          .post(`/auth/${u.role.toLowerCase()}/login`)
          .send({ accountName: u.accountName, password })
          .expect(200);
        return (response.body as { data: { accessToken: string } }).data.accessToken;
      };
      const ta = await login(a);
      const tb = await login(b);
      const to = await login(other);
      const tad = await login(admin);
      const ts = [];
      for (const student of students) ts.push(await login(student));
      const call = async <T = Assignment>(
        method: 'get' | 'post' | 'patch' | 'delete',
        path: string,
        token: string,
        payload?: object,
        expected = 200,
      ) => {
        const pending = request(app!.getHttpServer())
          [method](path)
          .set('Authorization', `Bearer ${token}`);
        const response = await (payload === undefined ? pending : pending.send(payload)).expect(
          expected,
        );
        checks++;
        return (response.body as { data: T }).data;
      };
      const createPath = `/teacher/lessons/${lesson.id}/assignments`;
      let work = await call(
        'post',
        createPath,
        ta,
        {
          title: 'Geography homework',
          termId: term.id,
          maxScore: 10,
          instructions: 'Explain your answer',
          submissionType: 'TEXT_AND_FILE',
          availableFrom: '2026-10-01T08:00:00Z',
          dueAt: '2026-10-01T09:00:00Z',
          cutoffAt: '2026-10-01T10:00:00Z',
          allowLateSubmission: true,
          allowResubmit: true,
          maxAttempts: 2,
        },
        201,
      );
      expect(work.status).toBe('DRAFT');
      expect(work.createdBy).toBe(a.id);
      const teacherPath = `/teacher/assignments/${work.id}`;
      const studentPath = `/student/assignments/${work.id}`;
      await call('get', studentPath, ts[0], undefined, 404);
      expect(
        (await call<{ assignments: StudentDetail[] }>('get', '/student/assignments', ts[0]))
          .assignments,
      ).toHaveLength(0);
      await call('patch', teacherPath, to, { revision: work.revision, title: 'Unauthorized' }, 404);
      await call(
        'patch',
        teacherPath,
        ta,
        { revision: work.revision, dueAt: '2026-10-01T07:00:00Z' },
        400,
      );
      await call(
        'patch',
        teacherPath,
        ta,
        { revision: work.revision, cutoffAt: '2026-10-01T08:30:00Z' },
        400,
      );
      const preview = await call<TeacherDetail>('get', `${teacherPath}/preview`, ta);
      expect(preview.assignment.status).toBe('DRAFT');
      work = await call('patch', `${teacherPath}/lifecycle`, ta, {
        revision: work.revision,
        status: 'PUBLISHED',
      });
      const canonicalItem = await prisma.gradeItem.findUnique({ where: { sourceKey: `ASSIGNMENT:${work.id}` } });
      expect(canonicalItem).toMatchObject({ sourceType: 'ASSIGNMENT', sourceId: work.id,
        status: 'PENDING_GRADEBOOK_CONFIGURATION' });
      expect(await prisma.assignmentRecipient.count({ where: { assignmentId: work.id } })).toBe(5);
      expect(
        await prisma.notification.count({
          where: { actionUrl: `/student/assignments/${work.id}` },
        }),
      ).toBe(1);
      expect(
        await prisma.notificationRecipient.count({
          where: { notification: { actionUrl: `/student/assignments/${work.id}` } },
        }),
      ).toBe(5);
      serverTime = new Date('2026-10-01T07:59:59Z');
      await call(
        'post',
        `${studentPath}/submissions`,
        ts[0],
        { textContent: 'Answer', idempotencyKey: 'before_open_key_01' },
        404,
      );
      serverTime = new Date('2026-10-01T08:00:00Z');
      const visible = await call<StudentDetail>('get', studentPath, ts[0]);
      expect(visible.canSubmit).toBe(true);
      await call('get', studentPath, ts[5], undefined, 404);
      await call(
        'post',
        `${studentPath}/submissions`,
        ts[0],
        {
          textContent: 'Answer',
          idempotencyKey: 'client_time_key_01',
          submittedAt: '2026-10-01T07:00:00Z',
        },
        400,
      );
      const payload = {
        textContent: 'Student A answer',
        idempotencyKey: 'same_double_click_key_A',
      };
      // These are genuinely separate DB transactions, not nested calls in a fixture transaction.
      const duplicate = await Promise.all([
        call<PublicAttempt>('post', `${studentPath}/submissions`, ts[0], payload, 201),
        call<PublicAttempt>('post', `${studentPath}/submissions`, ts[0], payload, 201),
      ]);
      expect(duplicate[0].id).toBe(duplicate[1].id);
      expect(duplicate[0].isLate).toBe(false);
      expect(
        await prisma.submission.count({
          where: { assignmentId: work.id, studentId: students[0].id },
        }),
      ).toBe(1);
      const retried = await call<PublicAttempt>(
        'post',
        `${studentPath}/submissions`,
        ts[0],
        payload,
        201,
      );
      expect(retried.id).toBe(duplicate[0].id);
      await call(
        'post',
        `${studentPath}/submissions`,
        ts[0],
        { ...payload, textContent: 'Changed under same key' },
        409,
      );
      serverTime = new Date('2026-10-01T08:30:00Z');
      const latestA = await call<PublicAttempt>(
        'post',
        `${studentPath}/submissions`,
        ts[0],
        { textContent: 'Student A revision', idempotencyKey: 'deliberate_attempt_two_A' },
        201,
      );
      expect(latestA.attemptNumber).toBe(2);
      await call(
        'post',
        `${studentPath}/submissions`,
        ts[0],
        { textContent: 'Third attempt', idempotencyKey: 'deliberate_attempt_three_A' },
        409,
      );
      expect((await call<StudentDetail>('get', studentPath, ts[0])).attempts).toHaveLength(2);
      serverTime = new Date('2026-10-01T08:45:00Z');
      const d = await call<PublicAttempt>(
        'post',
        `${studentPath}/submissions`,
        ts[3],
        { textContent: 'Student D work', idempotencyKey: 'zero_grade_student_D_key' },
        201,
      );
      const gradePath = `/teacher/assignment-submissions/${d.id}`;
      await call('patch', `${gradePath}/grade`, ta, { score: -1, revision: 0 }, 400);
      await call('patch', `${gradePath}/grade`, ta, { score: 11, revision: 0 }, 400);
      const gradedD = await call<PublicAttempt>('patch', `${gradePath}/grade`, ta, {
        score: 0,
        feedback: 'Zero earned, not missing',
        revision: 0,
      });
      const draftD = await prisma.studentGrade.findUniqueOrThrow({ where: {
        gradeItemId_studentId: { gradeItemId: canonicalItem!.id, studentId: students[3].id },
      } });
      expect(draftD).toMatchObject({ rawScore: 0, publicationStatus: 'DRAFT', publishedAt: null });
      expect((await call<StudentDetail>('get', studentPath, ts[3])).attempts[0].score).toBeNull();
      await call('post', `${gradePath}/return`, ta, { revision: gradedD.revision });
      expect(await prisma.studentGrade.findUniqueOrThrow({ where: {
        gradeItemId_studentId: { gradeItemId: canonicalItem!.id, studentId: students[3].id },
      } })).toMatchObject({ publishedRawScore: 0, publicationStatus: 'PUBLISHED' });
      expect((await call<StudentDetail>('get', studentPath, ts[3])).attempts[0].score).toBe(0);
      serverTime = new Date('2026-10-01T08:59:59Z');
      const upload = await call<{ file: { id: string } }>(
        'post',
        `${studentPath}/files/upload-url`,
        ts[1],
        { fileName: 'work.pdf', contentType: 'application/pdf', fileSize: body.length },
        201,
      );
      await call(
        'post',
        `/student/assignment-files/${upload.file.id}/confirm`,
        ts[0],
        undefined,
        404,
      );
      serverTime = new Date('2026-10-01T09:00:01Z');
      await call(
        'post',
        `/student/assignment-files/${upload.file.id}/confirm`,
        ts[1],
        undefined,
        201,
      );
      const lateB = await call<PublicAttempt>(
        'post',
        `${studentPath}/submissions`,
        ts[1],
        {
          textContent: 'Upload began before due',
          fileIds: [upload.file.id],
          idempotencyKey: 'late_file_student_B_key',
        },
        201,
      );
      expect(lateB.isLate).toBe(true);
      expect(lateB.submittedAt).toBe('2026-10-01T09:00:01.000Z');
      expect(lateB.files[0]).not.toHaveProperty('sealedKey');
      await call('get', `/assignment-files/${upload.file.id}/access`, ts[0], undefined, 404);
      await call('get', `/assignment-files/${upload.file.id}/access`, to, undefined, 404);
      expect(
        (await call<{ url: string }>('get', `/assignment-files/${upload.file.id}/access`, ta)).url,
      ).toContain('private-download');
      await call('get', `/assignment-files/${upload.file.id}/access`, tad);
      let overview = await call<TeacherDetail>('get', teacherPath, ta);
      const e = overview.recipients.find((r) => r.studentId === students[4].id)!;
      await call('patch', `${teacherPath}/recipients/${students[4].id}/excuse`, ta, {
        excused: true,
        reason: 'Illness',
        revision: e.revision,
      });
      expect((await call<StudentDetail>('get', studentPath, ts[4])).state).toBe('EXCUSED');
      await call(
        'post',
        `${studentPath}/submissions`,
        ts[4],
        { textContent: 'Excused work', idempotencyKey: 'excused_student_E_key' },
        409,
      );
      // A newly enrolled student is not retroactively added to the frozen audience.
      await prisma.classStudentEnrollment.create({
        data: { classId: cls.id, studentId: students[5].id },
      });
      await call('get', studentPath, ts[5], undefined, 404);
      await prisma.subjectTeacherAssignment.update({
        where: { id: teaching.id },
        data: { teacherId: b.id },
      });
      await call('get', teacherPath, ta, undefined, 404);
      await call('get', teacherPath, tb);
      await call('get', `/assignment-files/${upload.file.id}/access`, ta, undefined, 404);
      const aGradePath = `/teacher/assignment-submissions/${latestA.id}`;
      const gradedA = await call<PublicAttempt>('patch', `${aGradePath}/grade`, tb, {
        score: 6.5,
        feedback: 'First return',
        revision: 0,
      });
      expect((await call<StudentDetail>('get', studentPath, ts[0])).attempts[0].score).toBeNull();
      const returnedA = await call<PublicAttempt>('post', `${aGradePath}/return`, tb, {
        revision: gradedA.revision,
      });
      const correction = await call<PublicAttempt>('patch', `${aGradePath}/grade`, tb, {
        score: 8,
        feedback: 'Corrected',
        reason: 'Rechecked answer',
        revision: returnedA.revision,
      });
      expect((await call<StudentDetail>('get', studentPath, ts[0])).attempts[0].score).toBe(6.5);
      await call(
        'patch',
        `${aGradePath}/grade`,
        tb,
        { score: 7, revision: returnedA.revision },
        409,
      );
      await call('post', `${aGradePath}/return`, tb, { revision: correction.revision });
      const gradeAudit = await call<TeacherAttempt>('get', aGradePath, tb);
      expect(gradeAudit.audit).toHaveLength(4);
      expect(gradeAudit.audit[2]).toMatchObject({
        actorId: b.id,
        reason: 'Rechecked answer',
        before: { score: 6.5 },
        after: { score: 8 },
      });
      expect((await call<TeacherDetail>('get', teacherPath, tb)).assignment.createdBy).toBe(a.id);
      serverTime = new Date('2026-10-01T10:00:00Z');
      await call(
        'post',
        `${studentPath}/submissions`,
        ts[2],
        { textContent: 'After cutoff', idempotencyKey: 'at_cutoff_student_C_key' },
        409,
      );
      const missing = await call<StudentDetail>('get', studentPath, ts[2]);
      expect(missing.state).toBe('MISSING');
      expect(missing.attempts).toEqual([]);
      overview = await call<TeacherDetail>('get', teacherPath, tb);
      expect(overview.summary).toMatchObject({
        assigned: 5,
        submitted: 3,
        onTime: 2,
        late: 1,
        notSubmitted: 1,
        missing: 1,
        excused: 1,
        graded: 2,
        ungraded: 1,
        attemptCount: 4,
      });
      expect(
        (await call<TeacherDetail>('get', `${teacherPath}?filter=LATE`, tb)).recipients,
      ).toHaveLength(1);
      expect(
        (await call<TeacherDetail>('get', `${teacherPath}?filter=NOT_SUBMITTED`, tb)).recipients[0]
          .studentId,
      ).toBe(students[2].id);
      await prisma.classStudentEnrollment.update({
        where: { classId_studentId: { classId: cls.id, studentId: students[0].id } },
        data: { isActive: false, deletedAt: new Date() },
      });
      await call('get', studentPath, ts[0], undefined, 404);
      const historyA = await call<StudentDetail>('get', `${studentPath}/history`, ts[0]);
      expect(historyA.attempts).toHaveLength(2);
      expect(historyA.attempts[0].score).toBe(8);
      expect(historyA.canSubmit).toBe(false);
      await call('get', `${studentPath}/history`, ts[5], undefined, 404);
      overview = await call<TeacherDetail>('get', teacherPath, tb);
      await call(
        'patch',
        teacherPath,
        tb,
        { revision: overview.assignment.revision, maxScore: 20 },
        409,
      );
      await call('patch', `${teacherPath}/lifecycle`, tb, {
        revision: overview.assignment.revision,
        status: 'DRAFT',
      });
      await call('get', studentPath, ts[1], undefined, 404);
      overview = await call<TeacherDetail>('get', teacherPath, tb);
      await call('patch', `${teacherPath}/lifecycle`, tb, {
        revision: overview.assignment.revision,
        status: 'PUBLISHED',
      });
      expect(await prisma.assignmentRecipient.count({ where: { assignmentId: work.id } })).toBe(5);
      await call('patch', `/teacher/lessons/${lesson.id}/lifecycle`, tb, { status: 'ARCHIVED' });
      await call('get', studentPath, ts[1], undefined, 404);
      expect(
        (await call<StudentDetail>('get', `${studentPath}/history`, ts[1])).attempts[0].id,
      ).toBe(lateB.id);
      await call('get', `/assignment-files/${upload.file.id}/access`, tb);
      await call('patch', `/teacher/class-topics/${topic.id}/lifecycle`, tb, {
        status: 'ARCHIVED',
      });
      overview = await call<TeacherDetail>('get', teacherPath, tb);
      await call('patch', `${teacherPath}/lifecycle`, tb, {
        revision: overview.assignment.revision,
        status: 'ARCHIVED',
      });
      expect(await prisma.submission.count({ where: { assignmentId: work.id } })).toBe(4);
      expect(await prisma.submissionFile.count({ where: { assignmentId: work.id } })).toBe(1);
      expect((await call<TeacherDetail>('get', teacherPath, tb)).summary.assigned).toBe(5);
      await call('delete', teacherPath, tb, undefined, 409);
      await prisma.term.update({ where: { id: term.id }, data: { status: 'LOCKED' } });
      const latestVersion = await prisma.submission.findUniqueOrThrow({
        where: { id: latestA.id },
      });
      await call(
        'patch',
        `${aGradePath}/grade`,
        tb,
        { score: 9, revision: latestVersion.revision },
        409,
      );
      await call('get', teacherPath, tb);
      expect(storage.deleteObject).not.toHaveBeenCalled();
      expect(checks).toBeGreaterThan(60);
      console.log(
        JSON.stringify({
          fixture: prefix,
          httpChecks: checks,
          students: {
            A: 'ON_TIME, returned 8',
            B: 'LATE',
            C: 'MISSING, no score',
            D: 'RETURNED 0',
            E: 'EXCUSED',
          },
        }),
      );
    } finally {
      if (app) await app.close();
      // Only this nonce-tagged fixture is committed so requests can use real, independent
      // transactions. Validate its owning year before any scoped fixture cleanup.
      if (yearId) {
        const owner = await prisma.academicYear.findUnique({ where: { id: yearId } });
        assertOwned(owner?.name === prefix, 'Refusing to clean an unowned assignment fixture');
        const assignments = lessonId
          ? await prisma.assignment.findMany({ where: { lessonId }, select: { id: true } })
          : [];
        const ids = assignments.map((row) => row.id);
        const notifications = await prisma.notification.findMany({
          where: { actionUrl: { in: ids.map((id) => `/student/assignments/${id}`) } },
          select: { id: true },
        });
        await prisma.notificationRecipient.deleteMany({
          where: { notificationId: { in: notifications.map((row) => row.id) } },
        });
        await prisma.notification.deleteMany({
          where: { id: { in: notifications.map((row) => row.id) } },
        });
        const canonicalItems = await prisma.gradeItem.findMany({ where: {
          sourceKey: { in: ids.map((id) => `ASSIGNMENT:${id}`) },
        }, select: { id: true, classId: true, academicYearId: true } });
        assertOwned(canonicalItems.every((item) => item.classId === classId && item.academicYearId === yearId),
          'Refusing to clean an unowned canonical grade item');
        const itemIds = canonicalItems.map((item) => item.id);
        await prisma.gradeSlotMapping.deleteMany({ where: { gradeItemId: { in: itemIds } } });
        await prisma.studentGrade.deleteMany({ where: { gradeItemId: { in: itemIds } } });
        await prisma.gradeRecordAudit.deleteMany({ where: { OR: [
          { assignmentId: { in: ids } }, { gradeItemId: { in: itemIds } },
        ] } });
        await prisma.gradeItem.deleteMany({ where: { id: { in: itemIds } } });
        await prisma.submissionFile.deleteMany({ where: { assignmentId: { in: ids } } });
        await prisma.submission.deleteMany({ where: { assignmentId: { in: ids } } });
        await prisma.assignmentRecipient.deleteMany({ where: { assignmentId: { in: ids } } });
        await prisma.assignment.deleteMany({ where: { id: { in: ids } } });
        if (lessonId) await prisma.studentLessonCompletion.deleteMany({ where: { lessonId } });
        if (lessonId) await prisma.lesson.delete({ where: { id: lessonId } });
        if (topicId) await prisma.classTopic.delete({ where: { id: topicId } });
        if (classId) {
          await prisma.subjectTeacherAssignment.deleteMany({ where: { classId } });
          await prisma.classStudentEnrollment.deleteMany({ where: { classId } });
          await prisma.schoolClass.delete({ where: { id: classId } });
        }
        if (subjectId) await prisma.subject.delete({ where: { id: subjectId } });
        if (termId) await prisma.term.delete({ where: { id: termId } });
        await prisma.academicYear.delete({ where: { id: yearId } });
      }
      if (users.length) {
        const owned = users.filter((user) => user.accountName.startsWith(`${prefix}_`));
        assertOwned(owned.length === users.length, 'Refusing to clean unowned fixture accounts');
        const ids = owned.map((u) => u.id);
        await prisma.refreshSession.deleteMany({ where: { userId: { in: ids } } });
        await prisma.user.deleteMany({ where: { id: { in: ids } } });
      }
    }
    expect(await prisma.user.count({ where: { accountName: { startsWith: `${prefix}_` } } })).toBe(
      0,
    );
  }, 300000);
});
