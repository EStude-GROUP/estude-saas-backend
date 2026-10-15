import { randomUUID } from 'node:crypto';
import { Prisma, PrismaClient } from '@prisma/client';
import { GradebookService } from '../src/modules/academic-data/application/services/gradebook.service';
import { UnifiedGradebookService } from '../src/modules/academic-data/application/services/unified-gradebook.service';
import { PrismaService } from '../src/database/prisma.service';
import { AuthenticatedUser } from '../src/common/interfaces/authenticated-user.interface';
import { UserRole } from '../src/common/enums/user-role.enum';
import { UserStatus } from '../src/common/enums/user-status.enum';

const integration = process.env.RUN_GRADEBOOK_INTEGRATION === '1' ? describe : describe.skip;
integration('Gradebook MongoDB round-trip (all fixture changes rolled back)', () => {
  const prisma = new PrismaClient();
  afterAll(async () => {
    await prisma.$disconnect();
  });

  it('saves, calculates, audits, reads both semesters and rejects a locked term', async () => {
    const rollback = new Error('ROLLBACK_GRADEBOOK_FIXTURES');
    const prefix = `gradebook-test-${randomUUID()}`;
    try {
      await prisma.$transaction(
        async (tx) => {
          const year = await tx.academicYear.create({
            data: {
              name: prefix,
              startsAt: new Date('2025-09-01'),
              endsAt: new Date('2026-06-01'),
              status: 'ACTIVE',
            },
          });
          const schoolClass = await tx.schoolClass.create({
            data: { academicYearId: year.id, code: prefix, name: 'Lớp kiểm thử' },
          });
          const first = await tx.term.create({
            data: {
              academicYearId: year.id,
              name: 'HKI',
              displayOrder: 1,
              startsAt: new Date('2025-09-01'),
              endsAt: new Date('2026-01-01'),
              status: 'ACTIVE',
            },
          });
          const second = await tx.term.create({
            data: {
              academicYearId: year.id,
              name: 'HKII',
              displayOrder: 2,
              startsAt: new Date('2026-01-02'),
              endsAt: new Date('2026-06-01'),
              status: 'UPCOMING',
            },
          });
          const subject = await tx.subject.create({
            data: { code: prefix, name: 'Toán kiểm thử' },
          });
          const student = await tx.user.create({
            data: {
              fullName: 'Học sinh kiểm thử',
              accountName: `${prefix}-student`,
              passwordHash: 'not-a-login-password',
              role: 'STUDENT',
            },
          });
          const teacher = await tx.user.create({
            data: {
              fullName: 'Giáo viên kiểm thử',
              accountName: `${prefix}-teacher`,
              passwordHash: 'not-a-login-password',
              role: 'TEACHER',
            },
          });
          await tx.classStudentEnrollment.create({
            data: { classId: schoolClass.id, studentId: student.id },
          });
          await tx.subjectTeacherAssignment.create({
            data: { classId: schoolClass.id, subjectId: subject.id, teacherId: teacher.id },
          });

          // Run service transactions inside the outer rollback-only transaction.
          const scoped = new Proxy(tx, {
            get(target, property) {
              if (property === '$transaction')
                return <T>(work: (client: Prisma.TransactionClient) => Promise<T>) => work(tx);
              return Reflect.get(target, property) as unknown;
            },
          });
          const unified = new UnifiedGradebookService(scoped as unknown as PrismaService);
          const service = new GradebookService(scoped as unknown as PrismaService, unified);
          const actor: AuthenticatedUser = {
            id: teacher.id,
            role: UserRole.TEACHER,
            accountName: teacher.accountName,
            status: UserStatus.ACTIVE,
            sessionId: 'test',
          };
          const admin = { ...actor, role: UserRole.ADMIN };
          const scope = { classId: schoolClass.id, subjectId: subject.id, termId: first.id };
          const book = await service.configure(admin, {
            ...scope,
            revision: 0,
            assessmentMode: 'NUMERIC',
            annualPeriods: 70,
            specialized: false,
          });
          const marks = { regular: [8, 7, 9], midterm: 6, final: 8 };
          await service.saveRecord(actor, book.id, {
            studentId: student.id,
            revision: book.revision,
            marks,
            comment: 'Tiến bộ',
          });
          const view = await service.getBook(actor, scope);
          expect(view.students[0].outcome?.average).toBe(7.5);
          expect(await tx.studentGradeRecord.count({ where: { gradebookId: book.id } })).toBe(0);
          expect(await tx.studentGrade.count()).toBeGreaterThan(0);
          expect(await tx.gradeRecordAudit.count({ where: { gradebookId: book.id } })).toBeGreaterThan(0);

          const secondBook = await service.configure(admin, {
            ...scope,
            termId: second.id,
            revision: 0,
            assessmentMode: 'NUMERIC',
            annualPeriods: 70,
            specialized: false,
          });
          await service.saveRecord(actor, secondBook.id, {
            studentId: student.id,
            revision: secondBook.revision,
            marks: { regular: [9, 9, 9], midterm: 9, final: 9 },
            comment: '',
          });
          const report = await service.studentReport(
            { ...actor, id: student.id, role: UserRole.STUDENT },
            student.id,
          );
          expect(report.results[0].subjects[0].annual.average).toBe(8.5);

          await tx.term.update({ where: { id: first.id }, data: { status: 'LOCKED' } });
          await expect(
            service.saveRecord(actor, book.id, {
              studentId: student.id,
              revision: 2,
              marks,
              comment: '',
            }),
          ).rejects.toThrow('kết thúc/khóa');
          throw rollback;
        },
        { timeout: 45000 },
      );
    } catch (error) {
      if (error !== rollback) throw error;
    }
    expect(await prisma.academicYear.count({ where: { name: prefix } })).toBe(0);
  }, 60000);
});
