import { randomUUID } from 'node:crypto';
import { hash } from 'argon2';
import { PrismaClient } from '@prisma/client';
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
import { ContentService } from '../src/modules/academic-data/application/services/content.service';

const integration = process.env.RUN_CONTENT_INTEGRATION === '1' ? describe : describe.skip;
interface HttpData {
  id: string;
  status: string;
  title: string;
  createdBy: string;
  accessToken: string;
  topics: HttpData[];
  lessons: HttpData[];
  resources: HttpData[];
  material: HttpData;
  resource: HttpData;
}
integration('LMS content HTTP flow (real auth, MongoDB rollback, storage double)', () => {
  const prisma = new PrismaClient();
  afterAll(async () => prisma.$disconnect());
  it('creates drafts, previews, publishes, orders, enforces access, replaces teacher and archives without data loss', async () => {
    const rollback = new Error('ROLLBACK_CONTENT_FIXTURES');
    const prefix = `content_${randomUUID().replace(/-/g, '').slice(0, 8)}`;
    const password = `Content-test-${randomUUID()}`;
    const passwordHash = await hash(password);
    let app: INestApplication | undefined;
    let checks = 0;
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
          const storage = {
            buildLibraryMaterialKey: () => `test/${prefix}/file.pdf`,
            createUploadUrl: jest.fn().mockResolvedValue('https://storage.invalid/upload'),
            getObjectSize: jest.fn().mockResolvedValue(10),
            createPreviewUrl: jest.fn().mockResolvedValue('https://storage.invalid/preview'),
            createDownloadUrl: jest.fn().mockResolvedValue('https://storage.invalid/download'),
            deleteObject: jest.fn(),
          };
          const mod = await Test.createTestingModule({
            imports: [
              ConfigModule.forRoot({
                isGlobal: true,
                load: [appConfig, databaseConfig, jwtConfig],
              }),
              AuthModule,
              PermissionsModule,
            ],
            providers: [
              { provide: APP_GUARD, useClass: JwtAuthGuard },
              { provide: APP_GUARD, useClass: PermissionsGuard },
            ],
          })
            .overrideProvider(PrismaService)
            .useValue(db)
            .overrideProvider(S3StorageService)
            .useValue(storage)
            .overrideProvider(SessionCleanupService)
            .useValue({})
            .compile();
          jest
            .spyOn(mod.get(PermissionsService), 'snapshot')
            .mockResolvedValue({ revision: 0, policy: defaultPolicy() });
          app = mod.createNestApplication();
          app.useGlobalPipes(
            new ValidationPipe({ transform: true, whitelist: true, forbidNonWhitelisted: true }),
          );
          await app.init();
          const user = async (suffix: string, role: 'TEACHER' | 'STUDENT') =>
            tx.user.create({
              data: {
                accountName: `${prefix}_${suffix.replace(/-/g, '_')}`,
                fullName: suffix,
                role,
                status: 'ACTIVE',
                passwordHash,
              },
            });
          const [a, b, other, student, stranger] = await Promise.all([
            user('teacher-a', 'TEACHER'),
            user('teacher-b', 'TEACHER'),
            user('other-teacher', 'TEACHER'),
            user('student', 'STUDENT'),
            user('stranger', 'STUDENT'),
          ]);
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
          const assignment = await tx.subjectTeacherAssignment.create({
            data: { classId: cls.id, subjectId: subject.id, teacherId: a.id },
          });
          const enrollment = await tx.classStudentEnrollment.create({
            data: { classId: cls.id, studentId: student.id },
          });
          const login = async (u: typeof a) => {
            const response = await request(app!.getHttpServer())
              .post(`/auth/${u.role.toLowerCase()}/login`)
              .send({ accountName: u.accountName, password })
              .expect(200);
            const body = response.body as { data: HttpData };
            expect(body.data.accessToken).toBeTruthy();
            checks++;
            return body.data.accessToken;
          };
          const [ta, tb, to, ts, txs] = await Promise.all([
            login(a),
            login(b),
            login(other),
            login(student),
            login(stranger),
          ]);
          const call = async (
            method: 'get' | 'post' | 'patch' | 'delete',
            path: string,
            token: string,
            body?: object,
            status = 200,
          ) => {
            const req = request(app!.getHttpServer())
              [method](path)
              .set('Authorization', `Bearer ${token}`);
            const response = await (body === undefined ? req : req.send(body)).expect(status);
            checks++;
            return (response.body as { data: HttpData }).data;
          };
          const coursePath = `/student/courses/${cls.id}/${subject.id}`;
          const topic = await call(
            'post',
            `/teacher/assigned-classes/${cls.id}/topics`,
            ta,
            { subjectId: subject.id, name: 'Topic one' },
            201,
          );
          expect(topic.status).toBe('DRAFT');
          const lesson = await call(
            'post',
            `/teacher/class-topics/${topic.id}/lessons`,
            ta,
            { title: 'Lesson one', content: 'Learn here' },
            201,
          );
          expect(lesson.status).toBe('DRAFT');
          const link = await call(
            'post',
            `/teacher/lessons/${lesson.id}/resources`,
            ta,
            { title: 'Reference', type: 'LINK', linkUrl: 'https://example.org/lesson' },
            201,
          );
          expect(link.status).toBe('DRAFT');
          const upload = await call(
            'post',
            `/teacher/lessons/${lesson.id}/materials/upload-url`,
            ta,
            { fileName: 'file.pdf', contentType: 'application/pdf', fileSize: 10 },
            201,
          );
          await call(
            'post',
            `/teacher/materials/${upload.material.id}/confirm`,
            ta,
            undefined,
            201,
          );
          expect((await call('get', coursePath, ts)).topics).toEqual([]);
          await call('get', `/student/lessons/${lesson.id}`, ts, undefined, 404);
          await call('get', `/student/lesson-resources/${link.id}/access`, ts, undefined, 404);
          await call(
            'get',
            `/student/materials/${upload.material.id}/preview-url`,
            ts,
            undefined,
            404,
          );
          const preview = await call('get', `/teacher/class-topics/${topic.id}/preview`, ta);
          expect(preview.lessons[0].resources).toHaveLength(2);
          expect(preview.status).toBe('DRAFT');
          await call('patch', `/teacher/class-topics/${topic.id}/lifecycle`, ta, {
            status: 'PUBLISHED',
          });
          expect((await call('get', coursePath, ts)).topics[0].lessons).toEqual([]);
          await call('patch', `/teacher/lessons/${lesson.id}/lifecycle`, ta, {
            status: 'PUBLISHED',
          });
          expect((await call('get', coursePath, ts)).topics[0].lessons[0].resources).toEqual([]);
          await call('patch', `/teacher/lesson-resources/${link.id}/lifecycle`, ta, {
            status: 'PUBLISHED',
          });
          await call('patch', `/teacher/lesson-resources/${upload.resource.id}/lifecycle`, ta, {
            status: 'PUBLISHED',
          });
          const course = await call('get', coursePath, ts);
          expect(course.topics[0].lessons[0].resources).toHaveLength(2);
          expect(JSON.stringify(course)).not.toContain(storage.buildLibraryMaterialKey());
          expect(
            await call('get', `/student/lesson-resources/${link.id}/access`, ts),
          ).toMatchObject({ url: 'https://example.org/lesson', kind: 'LINK' });
          expect(
            await call('get', `/student/materials/${upload.material.id}/preview-url`, ts),
          ).toMatchObject({ url: 'https://storage.invalid/preview' });
          await call('get', `/student/lesson-resources/${link.id}/access`, txs, undefined, 404);
          await call('patch', `/teacher/lessons/${lesson.id}`, to, { title: 'Wrong class' }, 404);
          await call(
            'patch',
            `/teacher/class-topics/${topic.id}`,
            to,
            { name: 'Wrong class' },
            404,
          );
          await call(
            'post',
            `/teacher/lessons/${lesson.id}/resources`,
            ts,
            { title: 'Wrong role', type: 'LINK', linkUrl: 'https://example.org' },
            403,
          );
          await call(
            'post',
            `/teacher/lessons/${lesson.id}/resources`,
            ta,
            { title: 'Bad URL', type: 'LINK', linkUrl: 'javascript:alert(1)' },
            400,
          );
          await call('patch', `/teacher/lessons/${lesson.id}/lifecycle`, ta, {
            status: 'PUBLISHED',
            availableFrom: '2999-01-01T00:00:00Z',
          });
          await call('get', `/student/lessons/${lesson.id}`, ts, undefined, 404);
          await call('patch', `/teacher/lessons/${lesson.id}/lifecycle`, ta, {
            status: 'PUBLISHED',
            availableFrom: null,
          });
          const l2 = await call(
            'post',
            `/teacher/class-topics/${topic.id}/lessons`,
            ta,
            { title: 'Lesson two' },
            201,
          );
          await call(
            'post',
            `/teacher/class-topics/${topic.id}/lessons/reorder`,
            ta,
            { ids: [l2.id, lesson.id] },
            201,
          );
          const ordered = await call('get', `/teacher/class-topics/${topic.id}/preview`, ta);
          expect(ordered.lessons.map((l: { id: string }) => l.id)).toEqual([l2.id, lesson.id]);
          await call(
            'post',
            `/teacher/class-topics/${topic.id}/lessons/reorder`,
            ta,
            { ids: [l2.id, l2.id] },
            400,
          );
          await call(
            'post',
            `/teacher/class-topics/${topic.id}/lessons/reorder`,
            ta,
            { ids: [l2.id] },
            409,
          );
          await tx.subjectTeacherAssignment.update({
            where: { id: assignment.id },
            data: { teacherId: b.id },
          });
          await call(
            'patch',
            `/teacher/class-topics/${topic.id}`,
            ta,
            { name: 'Former teacher' },
            404,
          );
          await call('patch', `/teacher/class-topics/${topic.id}`, tb, {
            name: 'Replacement topic',
          });
          await call('patch', `/teacher/lessons/${lesson.id}`, tb, { title: 'Replacement lesson' });
          const takeover = await call('get', `/teacher/class-topics/${topic.id}/preview`, tb);
          expect(takeover.createdBy).toBe(a.id);
          expect(takeover.lessons.find((l: { id: string }) => l.id === lesson.id)?.createdBy).toBe(
            a.id,
          );
          await call('patch', `/teacher/lesson-resources/${link.id}/lifecycle`, tb, {
            status: 'ARCHIVED',
          });
          await call('get', `/student/lesson-resources/${link.id}/access`, ts, undefined, 404);
          await call('patch', `/teacher/lessons/${lesson.id}/lifecycle`, tb, {
            status: 'ARCHIVED',
          });
          await call(
            'get',
            `/student/materials/${upload.material.id}/preview-url`,
            ts,
            undefined,
            404,
          );
          expect(
            await tx.learningMaterial.findUnique({ where: { id: upload.material.id } }),
          ).not.toBeNull();
          await call('patch', `/teacher/class-topics/${topic.id}/lifecycle`, tb, {
            status: 'ARCHIVED',
          });
          expect((await call('get', coursePath, ts)).topics).toEqual([]);
          await call('delete', `/teacher/class-topics/${topic.id}`, tb, undefined, 409);
          expect(await tx.lessonResource.count({ where: { lessonId: lesson.id } })).toBe(2);
          expect(storage.deleteObject).not.toHaveBeenCalled();
          await tx.classStudentEnrollment.update({
            where: { id: enrollment.id },
            data: { isActive: false },
          });
          await call('get', coursePath, ts, undefined, 404);
          // Legacy projection and repeated materialization do not alter source file.
          const legacy = await tx.classTopic.create({
            data: { classId: cls.id, subjectId: subject.id, teacherId: a.id, name: 'Legacy topic' },
          });
          const legacyFile = await tx.learningMaterial.create({
            data: {
              topicId: legacy.id,
              teacherId: a.id,
              originalName: 'legacy.pdf',
              s3Key: `test/${prefix}/legacy.pdf`,
              mimeType: 'application/pdf',
              size: 10,
              status: 'READY',
            },
          });
          const content = mod.get(ContentService);
          const before = await content.previewTopic(b.id, legacy.id);
          expect(before.lessons[0].title).toBe('Nội dung');
          await content.removeFromTopic(b.id, legacy.id, legacyFile.id);
          await content.removeFromTopic(b.id, legacy.id, legacyFile.id);
          expect(await tx.lesson.count({ where: { topicId: legacy.id } })).toBe(1);
          expect(await tx.lessonResource.count({ where: { materialId: legacyFile.id } })).toBe(1);
          expect(
            (await tx.learningMaterial.findUniqueOrThrow({ where: { id: legacyFile.id } })).s3Key,
          ).toBe(`test/${prefix}/legacy.pdf`);
          await app.close();
          app = undefined;
          throw rollback;
        },
        { timeout: 120000, maxWait: 10000 },
      );
    } catch (error) {
      if (error !== rollback) throw error;
    } finally {
      if (app) await app.close();
    }
    expect(checks).toBeGreaterThan(45);
    expect(await prisma.user.count({ where: { accountName: { startsWith: prefix } } })).toBe(0);
  }, 150000);
});
