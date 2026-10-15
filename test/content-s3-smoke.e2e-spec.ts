import { randomUUID } from 'node:crypto';
import { PrismaClient } from '@prisma/client';
import { ContentService } from '../src/modules/academic-data/application/services/content.service';
import { PrismaService } from '../src/database/prisma.service';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';

const smoke = process.env.RUN_CONTENT_S3_SMOKE === '1' ? describe : describe.skip;
smoke('LMS lesson resource with real S3 (rollback database fixtures)', () => {
  const prisma = new PrismaClient();
  const storage = new S3StorageService();
  afterAll(async () => prisma.$disconnect());
  it('uploads a file, hides draft, permits published access and archives without deleting the file', async () => {
    if (process.env.NODE_ENV === 'production') throw new Error('Run only on development/test');
    const rollback = new Error('ROLLBACK_S3_CONTENT_FIXTURES');
    const prefix = `content-s3-${randomUUID()}`;
    const bytes = Buffer.from('%PDF-1.4\nEstude content smoke test\n%%EOF\n');
    let key: string | undefined;
    let teacherId: string | undefined;
    let uploaded = false;
    async function cleanup() {
      if (key && uploaded) {
        if (
          !teacherId ||
          !key.startsWith(`teacher-materials/${teacherId}/`) ||
          !key.includes(prefix)
        )
          throw new Error('Unexpected smoke-test storage key; manual cleanup required');
        await storage.deleteObject(key);
      }
    }
    try {
      await prisma.$transaction(
        async (tx) => {
          const teacher = await tx.user.create({
            data: {
              accountName: `${prefix}-teacher`,
              fullName: prefix,
              role: 'TEACHER',
              passwordHash: 'not-a-password',
              status: 'ACTIVE',
            },
          });
          teacherId = teacher.id;
          const student = await tx.user.create({
            data: {
              accountName: `${prefix}-student`,
              fullName: prefix,
              role: 'STUDENT',
              passwordHash: 'not-a-password',
              status: 'ACTIVE',
            },
          });
          const year = await tx.academicYear.create({
            data: {
              name: prefix,
              startsAt: new Date('2026-09-01'),
              endsAt: new Date('2027-06-01'),
            },
          });
          const cls = await tx.schoolClass.create({
            data: { academicYearId: year.id, code: prefix, name: prefix },
          });
          const subject = await tx.subject.create({ data: { name: prefix, code: prefix } });
          await tx.subjectTeacherAssignment.create({
            data: { classId: cls.id, subjectId: subject.id, teacherId: teacher.id },
          });
          await tx.classStudentEnrollment.create({
            data: { classId: cls.id, studentId: student.id },
          });
          const content = new ContentService(tx as unknown as PrismaService, storage);
          const topic = await content.createTopic(teacher.id, cls.id, {
            subjectId: subject.id,
            name: prefix,
          });
          const lesson = await content.createLesson(teacher.id, topic.id, { title: 'S3 lesson' });
          const session = await content.uploadLesson(teacher.id, lesson.id, {
            fileName: `${prefix}.pdf`,
            fileSize: bytes.length,
            contentType: 'application/pdf',
          });
          key = session.material.s3Key;
          const put = await fetch(session.uploadUrl, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/pdf' },
            body: bytes,
          });
          expect(put.ok).toBe(true);
          uploaded = true;
          await content.confirmUpload(teacher.id, session.material.id);
          await expect(
            content.studentResourceAccess(student.id, session.resource.id),
          ).rejects.toMatchObject({ status: 404 });
          await content.setTopicStatus(teacher.id, topic.id, { status: 'PUBLISHED' });
          await content.setLessonStatus(teacher.id, lesson.id, { status: 'PUBLISHED' });
          await content.setResourceStatus(teacher.id, session.resource.id, { status: 'PUBLISHED' });
          const access = await content.studentResourceAccess(student.id, session.resource.id);
          const get = await fetch(access.url);
          expect(get.ok).toBe(true);
          expect(Buffer.from(await get.arrayBuffer()).equals(bytes)).toBe(true);
          await content.setLessonStatus(teacher.id, lesson.id, { status: 'ARCHIVED' });
          await expect(
            content.studentResourceAccess(student.id, session.resource.id),
          ).rejects.toMatchObject({ status: 404 });
          expect((await storage.getObjectBuffer(key)).equals(bytes)).toBe(true);
          expect(await tx.lessonResource.count({ where: { lessonId: lesson.id } })).toBe(1);
          throw rollback;
        },
        { timeout: 60000, maxWait: 10000 },
      );
    } catch (error) {
      if (error !== rollback) throw error;
    } finally {
      // Delete only the exact temporary object created by this test, after verifying archive retention.
      await cleanup();
    }
    expect(await prisma.user.count({ where: { accountName: { startsWith: prefix } } })).toBe(0);
  }, 90000);
});
