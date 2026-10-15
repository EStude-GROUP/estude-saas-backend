import { randomUUID } from 'node:crypto';
import { PrismaClient } from '@prisma/client';
import { NotFoundException } from '@nestjs/common';
import { PrismaService } from '../src/database/prisma.service';
import { UserRole } from '../src/common/enums/user-role.enum';
import { UserStatus } from '../src/common/enums/user-status.enum';
import { AuthenticatedUser } from '../src/common/interfaces/authenticated-user.interface';
import { ContentService } from '../src/modules/academic-data/application/services/content.service';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';
import { AssignmentService } from '../src/modules/assignments/application/assignment.service';

const smoke = process.env.RUN_ASSIGNMENT_S3_SMOKE === '1' ? describe : describe.skip;
function validateTestKey(key: string, allowed: string[]) {
  if (!allowed.some((prefix) => key.startsWith(prefix)))
    throw new Error('Refusing to remove an unowned S3 smoke object');
}
smoke('Assignment private storage (real S3, Mongo rollback)', () => {
  const prisma = new PrismaClient();
  const storage = new S3StorageService();
  afterAll(async () => prisma.$disconnect());
  it('seals uploads, denies foreign access, retains files and returned grade after archive', async () => {
    if (process.env.NODE_ENV === 'production')
      throw new Error('Never run assignment smoke fixtures in production');
    const prefix = `asg_s3_${randomUUID().replace(/-/g, '').slice(0, 10)}`;
    const rollback = new Error('ROLLBACK_ASSIGNMENT_S3_FIXTURE');
    const keys: string[] = [];
    const allowed: string[] = [];
    let verified = false;
    try {
      await prisma.$transaction(
        async (tx) => {
          const db = new Proxy(tx, {
            get(target, key) {
              if (key === '$transaction')
                return (work: (client: unknown) => Promise<unknown>) => work(db);
              return Reflect.get(target, key) as unknown;
            },
          }) as unknown as PrismaService;
          const user = (suffix: string, role: 'TEACHER' | 'STUDENT') =>
            tx.user.create({
              data: {
                accountName: `${prefix}_${suffix}`,
                fullName: prefix,
                role,
                status: 'ACTIVE',
                passwordHash: 'smoke-no-login',
              },
            });
          const teacher = await user('teacher', 'TEACHER');
          const student = await user('student', 'STUDENT');
          const stranger = await user('stranger', 'STUDENT');
          const actor = (id: string, role: UserRole): AuthenticatedUser => ({
            id,
            role,
            accountName: prefix,
            status: UserStatus.ACTIVE,
            sessionId: 'smoke',
          });
          const ta = actor(teacher.id, UserRole.TEACHER);
          const sa = actor(student.id, UserRole.STUDENT);
          const sx = actor(stranger.id, UserRole.STUDENT);
          const now = new Date();
          const year = await tx.academicYear.create({
            data: {
              name: prefix,
              startsAt: new Date(now.getTime() - 86400000),
              endsAt: new Date(now.getTime() + 86400000),
              status: 'ACTIVE',
            },
          });
          const term = await tx.term.create({
            data: {
              name: prefix,
              academicYearId: year.id,
              startsAt: year.startsAt,
              endsAt: year.endsAt,
              status: 'ACTIVE',
            },
          });
          const cls = await tx.schoolClass.create({
            data: { name: prefix, code: prefix, academicYearId: year.id },
          });
          const subject = await tx.subject.create({ data: { name: prefix, code: prefix } });
          await tx.subjectTeacherAssignment.create({
            data: { classId: cls.id, subjectId: subject.id, teacherId: teacher.id },
          });
          await tx.classStudentEnrollment.create({
            data: { classId: cls.id, studentId: student.id },
          });
          const topic = await tx.classTopic.create({
            data: {
              classId: cls.id,
              subjectId: subject.id,
              teacherId: teacher.id,
              name: prefix,
              status: 'PUBLISHED',
              publishedAt: now,
            },
          });
          const lesson = await tx.lesson.create({
            data: {
              topicId: topic.id,
              title: prefix,
              createdBy: teacher.id,
              status: 'PUBLISHED',
              publishedAt: now,
            },
          });
          const content = new ContentService(db, storage);
          const service = new AssignmentService(db, content, storage);
          let work = await service.create(ta, lesson.id, {
            title: prefix,
            termId: term.id,
            maxScore: 10,
            submissionType: 'TEXT_AND_FILE',
            allowLateSubmission: true,
            dueAt: new Date(now.getTime() - 1000).toISOString(),
            cutoffAt: new Date(now.getTime() + 3600000).toISOString(),
          });
          work = await service.lifecycle(ta, work.id, {
            status: 'PUBLISHED',
            revision: work.revision,
          });
          const body = Buffer.from('%PDF-1.4\nassignment-s3-fixture\n%%EOF\n');
          const session = await service.upload(sa, work.id, {
            fileName: `${prefix}.pdf`,
            contentType: 'application/pdf',
            fileSize: body.length,
          });
          const staged = await tx.submissionFile.findUniqueOrThrow({
            where: { id: session.file.id },
          });
          allowed.push(
            `assignment-uploads/${work.id}/${student.id}/`,
            `assignment-files/${work.id}/${student.id}/`,
          );
          keys.push(staged.uploadKey);
          expect(
            (
              await fetch(session.uploadUrl, {
                method: 'PUT',
                headers: { 'Content-Type': 'application/pdf' },
                body,
              })
            ).ok,
          ).toBe(true);
          await service.confirmUpload(sa, staged.id);
          const sealed = await tx.submissionFile.findUniqueOrThrow({ where: { id: staged.id } });
          expect(sealed.sealedKey).toBeTruthy();
          keys.push(sealed.sealedKey!);
          expect(sealed.sha256).toMatch(/^[a-f\d]{64}$/);
          await expect(service.fileAccess(sx, staged.id)).rejects.toBeInstanceOf(NotFoundException);
          await expect(service.fileAccess(ta, staged.id)).rejects.toBeInstanceOf(NotFoundException);
          // An outstanding presigned PUT can rewrite staging, never the sealed attempt file.
          const replacement = Buffer.alloc(body.length, 'x');
          expect(
            (
              await fetch(session.uploadUrl, {
                method: 'PUT',
                headers: { 'Content-Type': 'application/pdf' },
                body: replacement,
              })
            ).ok,
          ).toBe(true);
          expect(await storage.getObjectBuffer(sealed.sealedKey!)).toEqual(body);
          const submitted = await service.submit(sa, work.id, {
            textContent: 'Text plus file',
            fileIds: [staged.id],
            idempotencyKey: `s3_attempt_${randomUUID()}`,
          });
          expect(submitted.isLate).toBe(true);
          expect(submitted.files[0].id).toBe(staged.id);
          expect(submitted.files[0]).not.toHaveProperty('sealedKey');
          const access = await service.fileAccess(sa, staged.id);
          expect(access.expiresIn).toBe(900);
          const response = await fetch(access.url);
          expect(response.ok).toBe(true);
          expect(response.headers.get('content-disposition')).toMatch(/^attachment;/);
          expect(Buffer.from(await response.arrayBuffer())).toEqual(body);
          const unsignedUrl = new URL(access.url);
          unsignedUrl.search = '';
          expect([403, 404]).toContain((await fetch(unsignedUrl)).status);
          const teacherAccess = await service.fileAccess(ta, staged.id);
          expect((await fetch(teacherAccess.url)).ok).toBe(true);
          const graded = await service.grade(ta, submitted.id, {
            score: 0,
            feedback: 'Returned zero',
            revision: 0,
          });
          expect((await service.studentDetail(sa, work.id)).attempts[0].score).toBeNull();
          await service.returnGrade(ta, submitted.id, { revision: graded.revision! });
          const latest = await tx.assignment.findUniqueOrThrow({ where: { id: work.id } });
          await service.lifecycle(ta, work.id, { status: 'ARCHIVED', revision: latest.revision });
          await content.setLessonStatus(ta, lesson.id, { status: 'ARCHIVED' });
          await expect(service.studentDetail(sa, work.id)).rejects.toBeInstanceOf(
            NotFoundException,
          );
          const history = await service.studentDetail(sa, work.id, true);
          expect(history.attempts[0].score).toBe(0);
          expect(history.attempts[0].feedback).toBe('Returned zero');
          expect(await storage.getObjectBuffer(sealed.sealedKey!)).toEqual(body);
          expect(await tx.submissionFile.count({ where: { submissionId: submitted.id } })).toBe(1);
          verified = true;
          throw rollback;
        },
        { maxWait: 10000, timeout: 180000 },
      );
    } catch (error) {
      if (error !== rollback) throw error;
    } finally {
      for (const key of keys) {
        validateTestKey(key, allowed);
        await storage.deleteObject(key);
      }
    }
    expect(verified).toBe(true);
    expect(await prisma.user.count({ where: { accountName: { startsWith: `${prefix}_` } } })).toBe(
      0,
    );
  }, 240000);
});
