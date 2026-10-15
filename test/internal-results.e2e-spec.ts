import { randomUUID } from 'node:crypto';
import { PrismaClient, Prisma } from '@prisma/client';
import { Test } from '@nestjs/testing';
import { ValidationPipe, INestApplication } from '@nestjs/common';
import request from 'supertest';
import { InternalResultsService } from '../src/modules/academic-data/application/services/internal-results.service';
import { UnifiedGradebookService } from '../src/modules/academic-data/application/services/unified-gradebook.service';
import { GradebookService } from '../src/modules/academic-data/application/services/gradebook.service';
import { GradebookController } from '../src/modules/academic-data/presentation/gradebook.controller';
import { PrismaService } from '../src/database/prisma.service';
import { UserRole } from '../src/common/enums/user-role.enum';
import { UserStatus } from '../src/common/enums/user-status.enum';
import { AuthenticatedUser } from '../src/common/interfaces/authenticated-user.interface';

const integration = process.env.RUN_INTERNAL_RESULTS_INTEGRATION === '1' ? describe : describe.skip;
integration(
  'Internal results HTTP + MongoDB (isolated fixtures, transaction always rolled back)',
  () => {
    const prisma = new PrismaClient();
    afterAll(async () => prisma.$disconnect());
    it('isolates siblings, preserves publications through drafts and withdrawal, and rejects revoked links', async () => {
      const rollback = new Error('ROLLBACK_INTERNAL_RESULTS_FIXTURE');
      const nonce = `internal-${randomUUID()}`;
      let app: INestApplication | undefined;
      try {
        await prisma.$transaction(
          async (tx) => {
            const makeUser = (role: 'PARENT' | 'STUDENT', suffix: string) =>
              tx.user.create({
                data: {
                  fullName: `Test ${suffix}`,
                  accountName: `${nonce}-${suffix}`,
                  passwordHash: 'fixture-not-a-login-secret',
                  role,
                },
              });
            const [parent, first, second, unrelated] = await Promise.all([
              makeUser('PARENT', 'parent'),
              makeUser('STUDENT', 'first'),
              makeUser('STUDENT', 'second'),
              makeUser('PARENT', 'unrelated'),
            ]);
            // Fixture calendar is UPCOMING to coexist with the school's single ACTIVE year.
            const year = await tx.academicYear.create({
              data: {
                name: nonce,
                startsAt: new Date('2026-09-01'),
                endsAt: new Date('2027-07-01'),
              },
            });
            const term = await tx.term.create({
              data: {
                academicYearId: year.id,
                name: 'HK1',
                displayOrder: 1,
                startsAt: year.startsAt,
                endsAt: new Date('2027-01-01'),
              },
            });
            const schoolClass = await tx.schoolClass.create({
              data: { academicYearId: year.id, code: nonce, name: nonce },
            });
            const subject = await tx.subject.create({
              data: { code: nonce, name: 'Môn kiểm thử' },
            });
            for (const child of [first, second]) {
              await tx.classStudentEnrollment.create({
                data: { classId: schoolClass.id, studentId: child.id },
              });
              await tx.parentStudentLink.create({
                data: { parentId: parent.id, studentId: child.id, status: 'ACTIVE' },
              });
            }
            const book = await tx.gradebook.create({
              data: {
                classId: schoolClass.id,
                subjectId: subject.id,
                termId: term.id,
                assessmentMode: 'NUMERIC',
                annualPeriods: 35,
                specialized: false,
                resultMode: 'INTERNAL',
                policyVersion: 1,
                updatedById: parent.id,
              },
            });
            const item = await tx.gradeItem.create({
              data: {
                gradebookId: book.id,
                classId: schoolClass.id,
                subjectId: subject.id,
                academicYearId: year.id,
                termId: term.id,
                title: 'Bài đánh giá kiểm thử',
                maxScore: 10,
                assessmentPurpose: 'REGULAR',
                sourceType: 'MANUAL',
                sourceKey: nonce,
                createdById: parent.id,
              },
            });
            const scoped = new Proxy(tx, {
              get(target, property) {
                if (property === '$transaction')
                  return <T>(work: (client: Prisma.TransactionClient) => Promise<T>) => work(tx);
                return Reflect.get(target, property) as unknown;
              },
            }) as unknown as PrismaService;
            const unified = new UnifiedGradebookService(scoped);
            const internal = new InternalResultsService(scoped);
            const actor = (id: string, role: UserRole): AuthenticatedUser => ({
              id,
              role,
              accountName: 'fixture',
              status: UserStatus.ACTIVE,
              sessionId: 'fixture',
            });
            const actors: Record<string, AuthenticatedUser> = {
              parent: actor(parent.id, UserRole.PARENT),
              unrelated: actor(unrelated.id, UserRole.PARENT),
              first: actor(first.id, UserRole.STUDENT),
            };
            const module = await Test.createTestingModule({
              controllers: [GradebookController],
              providers: [
                { provide: GradebookService, useValue: {} },
                { provide: InternalResultsService, useValue: internal },
              ],
            }).compile();
            app = module.createNestApplication();
            // Test-only identity injection; service authorization is real. This does not test JWT login.
            app.use(
              (
                req: { headers: Record<string, string>; user?: AuthenticatedUser },
                _res: unknown,
                next: () => void,
              ) => {
                req.user = actors[req.headers['x-fixture-account']];
                next();
              },
            );
            app.useGlobalPipes(
              new ValidationPipe({ transform: true, whitelist: true, forbidNonWhitelisted: true }),
            );
            await app.init();
            const url = (id: string) => `/gradebooks/students/${id}/internal-results`;
            for (const [child, score] of [
              [first, 7],
              [second, 2],
            ] as const)
              await unified.setGrade(tx, {
                item,
                studentId: child.id,
                evaluationStatus: 'GRADED',
                rawScore: score,
                actorId: parent.id,
                publish: true,
                feedback: `Published ${score}`,
                reason: 'FIXTURE',
              });
            let response = await request(app.getHttpServer())
              .get(url(first.id))
              .set('x-fixture-account', 'parent')
              .expect(200);
            expect(response.body.data.rows[0].groups[0].average).toBe(7);
            expect(response.body.data.items[0].feedback).toBe('Published 7');
            expect(JSON.stringify(response.body)).not.toContain('Published 2');
            await unified.setGrade(tx, {
              item,
              studentId: first.id,
              evaluationStatus: 'GRADED',
              rawScore: 8,
              actorId: parent.id,
              publish: false,
              feedback: 'PRIVATE_DRAFT',
              reason: 'FIXTURE',
            });
            response = await request(app.getHttpServer())
              .get(url(first.id))
              .set('x-fixture-account', 'parent')
              .expect(200);
            expect(response.body.data.items[0].score).toBe(7);
            expect(JSON.stringify(response.body)).not.toContain('PRIVATE_DRAFT');
            await unified.setGrade(tx, {
              item,
              studentId: first.id,
              evaluationStatus: 'GRADED',
              rawScore: 8,
              actorId: parent.id,
              publish: true,
              feedback: 'Published 8',
              reason: 'FIXTURE',
            });
            response = await request(app.getHttpServer())
              .get(url(first.id))
              .set('x-fixture-account', 'parent')
              .expect(200);
            expect(response.body.data.rows[0].groups[0].average).toBe(8);
            await tx.classStudentEnrollment.updateMany({
              where: { studentId: first.id, classId: schoolClass.id },
              data: { isActive: false },
            });
            await tx.gradeItem.update({ where: { id: item.id }, data: { status: 'ARCHIVED' } });
            response = await request(app.getHttpServer())
              .get(url(first.id))
              .set('x-fixture-account', 'parent')
              .expect(200);
            expect(response.body.data.items[0]).toMatchObject({ score: 8, archived: true });
            await request(app.getHttpServer())
              .get(url(second.id))
              .set('x-fixture-account', 'first')
              .expect(403);
            await request(app.getHttpServer())
              .get(url(first.id))
              .set('x-fixture-account', 'unrelated')
              .expect(403);
            await request(app.getHttpServer())
              .get(`${url(first.id)}?termId=${subject.id}`)
              .set('x-fixture-account', 'parent')
              .expect(400);
            await request(app.getHttpServer())
              .get(`${url(first.id)}?pageSize=999`)
              .set('x-fixture-account', 'parent')
              .expect(400);
            await tx.parentStudentLink.update({
              where: { parentId_studentId: { parentId: parent.id, studentId: first.id } },
              data: { status: 'REVOKED' },
            });
            await request(app.getHttpServer())
              .get(url(first.id))
              .set('x-fixture-account', 'parent')
              .expect(403);
            await request(app.getHttpServer())
              .get(url(second.id))
              .set('x-fixture-account', 'parent')
              .expect(200);
            await app.close();
            app = undefined;
            throw rollback;
          },
          { timeout: 60000, maxWait: 10000 },
        );
      } catch (error) {
        if (error !== rollback) throw error;
      } finally {
        if (app) await app.close();
      }
      expect(await prisma.user.count({ where: { accountName: { startsWith: nonce } } })).toBe(0);
      expect(await prisma.gradeItem.count({ where: { sourceKey: nonce } })).toBe(0);
    });
  },
);
