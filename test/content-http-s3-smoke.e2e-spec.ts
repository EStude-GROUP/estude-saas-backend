import { randomUUID } from 'node:crypto';
import { hash } from 'argon2';
import { PrismaClient } from '@prisma/client';
import { INestApplication, ValidationPipe } from '@nestjs/common';
import { ConfigModule } from '@nestjs/config';
import { APP_GUARD } from '@nestjs/core';
import { Test } from '@nestjs/testing';
import request from 'supertest';
import appConfig from '../src/config/app.config';
import databaseConfig from '../src/config/database.config';
import jwtConfig from '../src/config/jwt.config';
import { PrismaService } from '../src/database/prisma.service';
import { JwtAuthGuard } from '../src/common/guards/jwt-auth.guard';
import { PermissionsGuard } from '../src/common/guards/permissions.guard';
import { AuthModule } from '../src/modules/auth/auth.module';
import { SessionCleanupService } from '../src/modules/auth/application/services/session-cleanup.service';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';
import { PermissionsModule } from '../src/modules/permissions/permissions.module';
import { PermissionsService } from '../src/modules/permissions/permissions.service';
import { defaultPolicy } from '../src/modules/permissions/permission-catalog';
import { docx, pptx, xlsx, png, mp4, mp3 } from '../prisma/resource-s3-real-file-smoke';

const smoke = process.env.RUN_CONTENT_HTTP_S3_SMOKE === '1' ? describe : describe.skip;

function validPdfFixture(): Buffer {
  const contents = 'BT /F1 12 Tf 20 100 Td (Estude Resource smoke) Tj ET\n';
  const objects = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [3 0 R] /Count 1 >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>',
    `<< /Length ${Buffer.byteLength(contents)} >>\nstream\n${contents}endstream`,
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',
  ];
  let document = '%PDF-1.4\n';
  const offsets = [0];
  for (const [index, body] of objects.entries()) {
    offsets.push(Buffer.byteLength(document));
    document += `${index + 1} 0 obj\n${body}\nendobj\n`;
  }
  const xrefOffset = Buffer.byteLength(document);
  document += `xref\n0 ${offsets.length}\n0000000000 65535 f \n`;
  for (const offset of offsets.slice(1)) document += `${String(offset).padStart(10, '0')} 00000 n \n`;
  document += `trailer\n<< /Size ${offsets.length} /Root 1 0 R >>\nstartxref\n${xrefOffset}\n%%EOF\n`;
  return Buffer.from(document);
}

interface ResponseData {
  id: string;
  status: string;
  accessToken: string;
  uploadUrl: string;
  url: string;
  material: ResponseData;
  resource: ResponseData & { lessonId: string };
}

smoke('Resource HTTP + real S3 with rollback-only Mongo fixture', () => {
  const prisma = new PrismaClient();
  const storage = new S3StorageService();
  afterAll(async () => prisma.$disconnect());

  it('uploads PDF, Office, image and media files from Topic, authorizes Student, and leaves no fixture', async () => {
    if (process.env.NODE_ENV === 'production') throw new Error('Development/test database only');
    const rollback = new Error('ROLLBACK_RESOURCE_HTTP_SMOKE');
    const nonce = `resource-http-${randomUUID().replace(/-/g, '').slice(0, 16)}`;
    const bytes = validPdfFixture();
    const additionalFiles = [
      { extension: 'docx', mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', bytes: await docx() },
      { extension: 'pptx', mime: 'application/vnd.openxmlformats-officedocument.presentationml.presentation', bytes: await pptx() },
      { extension: 'xlsx', mime: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', bytes: await xlsx() },
      { extension: 'png', mime: 'image/png', bytes: await png() },
      { extension: 'mp4', mime: 'video/mp4', bytes: await mp4() },
      { extension: 'mp3', mime: 'audio/mpeg', bytes: await mp3() },
    ];
    const password = `Resource-test-${randomUUID()}`;
    const passwordHash = await hash(password);
    let app: INestApplication | undefined;
    const objectKeys: string[] = [];
    let teacherId: string | undefined;
    const materialIds: string[] = [];
    const resourceIds: string[] = [];
    const fixtureUserIds: string[] = [];
    let testError: Error | undefined;
    let cleanupError: Error | undefined;
    try {
      await prisma.$transaction(async (tx) => {
        const db = new Proxy(tx, {
          get(target, key) {
            if (key === '$transaction')
              return (work: (client: unknown) => Promise<unknown>) => work(db);
            return Reflect.get(target, key) as unknown;
          },
        }) as unknown as PrismaService;
        const mod = await Test.createTestingModule({
          imports: [
            ConfigModule.forRoot({ isGlobal: true, load: [appConfig, databaseConfig, jwtConfig] }),
            AuthModule,
            PermissionsModule,
          ],
          providers: [
            { provide: APP_GUARD, useClass: JwtAuthGuard },
            { provide: APP_GUARD, useClass: PermissionsGuard },
          ],
        })
          .overrideProvider(PrismaService).useValue(db)
          .overrideProvider(SessionCleanupService).useValue({})
          .compile();
        jest.spyOn(mod.get(PermissionsService), 'snapshot')
          .mockResolvedValue({ revision: 0, policy: defaultPolicy() });
        app = mod.createNestApplication();
        app.useGlobalPipes(new ValidationPipe({ transform: true, whitelist: true, forbidNonWhitelisted: true }));
        await app.init();

        const teacher = await tx.user.create({ data: {
          accountName: `${nonce}-teacher`, fullName: nonce, role: 'TEACHER',
          status: 'ACTIVE', passwordHash,
        } });
        teacherId = teacher.id;
        fixtureUserIds.push(teacher.id);
        const student = await tx.user.create({ data: {
          accountName: `${nonce}-student`, fullName: nonce, role: 'STUDENT',
          status: 'ACTIVE', passwordHash,
        } });
        const outsider = await tx.user.create({ data: {
          accountName: `${nonce}-outsider`, fullName: nonce, role: 'STUDENT',
          status: 'ACTIVE', passwordHash,
        } });
        fixtureUserIds.push(student.id, outsider.id);
        const year = await tx.academicYear.create({ data: {
          name: nonce, startsAt: new Date('2026-09-01'), endsAt: new Date('2027-06-01'),
        } });
        const schoolClass = await tx.schoolClass.create({ data: {
          academicYearId: year.id, code: nonce, name: nonce,
        } });
        const subject = await tx.subject.create({ data: { name: nonce, code: nonce } });
        await tx.subjectTeacherAssignment.create({ data: {
          classId: schoolClass.id, subjectId: subject.id, teacherId: teacher.id,
        } });
        await tx.classStudentEnrollment.create({ data: {
          classId: schoolClass.id, studentId: student.id,
        } });

        const token = async (accountName: string, role: 'teacher' | 'student') => {
          const response = await request(app!.getHttpServer())
            .post(`/auth/${role}/login`).send({ accountName, password }).expect(200);
          return (response.body as { data: ResponseData }).data.accessToken;
        };
        const teacherToken = await token(teacher.accountName, 'teacher');
        const studentToken = await token(student.accountName, 'student');
        const outsiderToken = await token(outsider.accountName, 'student');
        const post = async (path: string, body: object, bearer = teacherToken, status = 201) => {
          const response = await request(app!.getHttpServer()).post(path)
            .set('Authorization', `Bearer ${bearer}`).send(body).expect(status);
          return (response.body as { data: ResponseData }).data;
        };
        const patch = async (path: string, body: object) => {
          const response = await request(app!.getHttpServer()).patch(path)
            .set('Authorization', `Bearer ${teacherToken}`).send(body).expect(200);
          return (response.body as { data: ResponseData }).data;
        };
        const topic = await post(`/teacher/assigned-classes/${schoolClass.id}/topics`, {
          subjectId: subject.id, name: 'Tài nguyên kiểm thử',
        });
        await post(`/teacher/class-topics/${topic.id}/materials/upload-url`, {
          fileName: `${nonce}.exe`, contentType: 'application/pdf', fileSize: bytes.length,
        }, teacherToken, 400);
        expect(await tx.lesson.count({ where: { topicId: topic.id } })).toBe(0);

        const session = await post(`/teacher/class-topics/${topic.id}/materials/upload-url`, {
          fileName: `${nonce}.pdf`, contentType: 'application/pdf', fileSize: bytes.length,
        });
        const materialId = session.material.id;
        materialIds.push(materialId);
        resourceIds.push(session.resource.id);
        const objectKey = (await tx.learningMaterial.findUniqueOrThrow({ where: { id: materialId } })).s3Key;
        objectKeys.push(objectKey);
        expect(objectKey.startsWith(`teacher-materials/${teacherId}/`)).toBe(true);
        expect(objectKey.includes(nonce)).toBe(true);
        expect(session.material.status).toBe('PENDING');
        expect(session.resource.status).toBe('DRAFT');
        expect((await tx.lesson.findUniqueOrThrow({ where: { id: session.resource.lessonId } })).status).toBe('DRAFT');

        const put = await fetch(session.uploadUrl, {
          method: 'PUT', headers: { 'Content-Type': 'application/pdf' }, body: Uint8Array.from(bytes).buffer,
          signal: AbortSignal.timeout(15000),
        });
        expect(put.ok).toBe(true);
        await put.body?.cancel();
        const confirmed = await post(`/teacher/materials/${materialId}/confirm`, {});
        expect(confirmed.status).toBe('READY');
        await request(app.getHttpServer())
          .get(`/student/lesson-resources/${session.resource.id}/access`)
          .set('Authorization', `Bearer ${studentToken}`).expect(404);

        await patch(`/teacher/lesson-resources/${session.resource.id}`, { description: 'Tài liệu PDF cho học sinh' });
        expect((await tx.lessonResource.findUniqueOrThrow({ where: { id: session.resource.id } })).description)
          .toBe('Tài liệu PDF cho học sinh');
        await patch(`/teacher/class-topics/${topic.id}/lifecycle`, { status: 'PUBLISHED' });
        await patch(`/teacher/lessons/${session.resource.lessonId}/lifecycle`, { status: 'PUBLISHED' });
        await patch(`/teacher/lesson-resources/${session.resource.id}/lifecycle`, { status: 'PUBLISHED' });
        const accessResponse = await request(app.getHttpServer())
          .get(`/student/lesson-resources/${session.resource.id}/access`)
          .set('Authorization', `Bearer ${studentToken}`).expect(200);
        const access = (accessResponse.body as { data: ResponseData }).data;
        const downloaded = await fetch(access.url, { signal: AbortSignal.timeout(15000) });
        expect(downloaded.status).toBe(200);
        expect(Buffer.from(await downloaded.arrayBuffer()).equals(bytes)).toBe(true);
        expect(await tx.studentResourceProgress.count({ where: {
          studentId: student.id, resourceId: session.resource.id,
        } })).toBe(1);
        await request(app.getHttpServer())
          .get(`/student/lesson-resources/${session.resource.id}/access`)
          .set('Authorization', `Bearer ${outsiderToken}`).expect(404);

        for (const file of additionalFiles) {
          const uploaded = await post(`/teacher/class-topics/${topic.id}/materials/upload-url`, {
            fileName: `${nonce}.${file.extension}`, contentType: file.mime, fileSize: file.bytes.length,
          });
          materialIds.push(uploaded.material.id);
          resourceIds.push(uploaded.resource.id);
          const objectKey = (await tx.learningMaterial.findUniqueOrThrow({ where: { id: uploaded.material.id } })).s3Key;
          objectKeys.push(objectKey);
          expect(objectKey.startsWith(`teacher-materials/${teacherId}/`)).toBe(true);
          expect(uploaded.resource.lessonId).toBe(session.resource.lessonId);
          const upload = await fetch(uploaded.uploadUrl, {
            method: 'PUT', headers: { 'Content-Type': file.mime },
            body: Uint8Array.from(file.bytes).buffer, signal: AbortSignal.timeout(15000),
          });
          expect(upload.ok).toBe(true);
          await upload.body?.cancel();
          expect((await post(`/teacher/materials/${uploaded.material.id}/confirm`, {})).status).toBe('READY');
          await patch(`/teacher/lesson-resources/${uploaded.resource.id}/lifecycle`, { status: 'PUBLISHED' });
          const accessResponse = await request(app.getHttpServer())
            .get(`/student/lesson-resources/${uploaded.resource.id}/access`)
            .set('Authorization', `Bearer ${studentToken}`).expect(200);
          const access = (accessResponse.body as { data: ResponseData }).data;
          const downloaded = await fetch(access.url, { signal: AbortSignal.timeout(15000) });
          expect(downloaded.status).toBe(200);
          expect(Buffer.from(await downloaded.arrayBuffer()).equals(file.bytes)).toBe(true);
          expect(await tx.studentResourceProgress.count({ where: {
            studentId: student.id, resourceId: uploaded.resource.id,
          } })).toBe(1);
          await request(app.getHttpServer())
            .get(`/student/lesson-resources/${uploaded.resource.id}/access`)
            .set('Authorization', `Bearer ${outsiderToken}`).expect(404);
        }
        throw rollback;
      }, { timeout: 180000, maxWait: 10000 });
    } catch (error) {
      if (error !== rollback)
        testError = error instanceof Error ? error : new Error('Resource HTTP smoke failed');
    } finally {
      try { await app?.close(); }
      catch (error) { cleanupError = error instanceof Error ? error : new Error('Cannot close HTTP app'); }
      for (const objectKey of objectKeys) {
        if (!teacherId || !objectKey.startsWith(`teacher-materials/${teacherId}/`) || !objectKey.includes(nonce)) {
          cleanupError = new Error('Unexpected S3 key; manual cleanup required');
          continue;
        }
        try { await storage.deleteObject(objectKey); }
        catch (error) { cleanupError = error instanceof Error ? error : new Error('Cannot delete smoke object'); }
      }
    }
    expect(await prisma.user.count({ where: { accountName: { startsWith: nonce } } })).toBe(0);
    expect(await prisma.refreshSession.count({ where: { userId: { in: fixtureUserIds } } })).toBe(0);
    for (const materialId of materialIds)
      expect(await prisma.learningMaterial.count({ where: { id: materialId } })).toBe(0);
    for (const resourceId of resourceIds) {
      expect(await prisma.lessonResource.count({ where: { id: resourceId } })).toBe(0);
      expect(await prisma.studentResourceProgress.count({ where: { resourceId } })).toBe(0);
    }
    for (const objectKey of objectKeys)
      await expect(storage.getObjectMetadata(objectKey)).rejects.toThrow();
    if (cleanupError) throw cleanupError;
    if (testError) throw testError;
  }, 210000);
});
