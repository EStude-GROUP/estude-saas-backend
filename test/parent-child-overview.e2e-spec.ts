import { randomUUID } from 'node:crypto';
import { PrismaClient } from '@prisma/client';
import { EngagementService } from '../src/modules/engagement/application/services/engagement.service';
import { PrismaService } from '../src/database/prisma.service';

const integration = process.env.RUN_PARENT_CHILD_INTEGRATION === '1' ? describe : describe.skip;
integration('Parent child pages (rollback-only MongoDB fixtures)', () => {
  const prisma = new PrismaClient();
  afterAll(async () => {
    await prisma.$disconnect();
  });
  it('isolates siblings in the same class and denies revoked/unlinked children', async () => {
    const rollback = new Error('ROLLBACK_PARENT_CHILD_FIXTURES');
    const prefix = `parent-child-${randomUUID()}`;
    try {
      await prisma.$transaction(
        async (tx) => {
          const parent = await tx.user.create({
            data: {
              fullName: 'Parent test',
              accountName: `${prefix}-parent`,
              role: 'PARENT',
              passwordHash: 'not-a-password',
            },
          });
          const first = await tx.user.create({
            data: {
              fullName: 'First test',
              accountName: `${prefix}-first`,
              role: 'STUDENT',
              passwordHash: 'not-a-password',
            },
          });
          const second = await tx.user.create({
            data: {
              fullName: 'Second test',
              accountName: `${prefix}-second`,
              role: 'STUDENT',
              passwordHash: 'not-a-password',
            },
          });
          const year = await tx.academicYear.create({
            data: {
              name: prefix,
              startsAt: new Date('2026-09-01'),
              endsAt: new Date('2027-06-01'),
            },
          });
          const schoolClass = await tx.schoolClass.create({
            data: { academicYearId: year.id, code: prefix, name: prefix },
          });
          const subject = await tx.subject.create({ data: { code: prefix, name: prefix } });
          for (const student of [first, second]) {
            await tx.parentStudentLink.create({
              data: { parentId: parent.id, studentId: student.id, status: 'ACTIVE' },
            });
            await tx.classStudentEnrollment.create({
              data: { classId: schoolClass.id, studentId: student.id },
            });
            await tx.attendanceRecord.create({
              data: {
                classId: schoolClass.id,
                subjectId: subject.id,
                teacherId: parent.id,
                studentId: student.id,
                sessionDate: new Date('2026-09-22'),
                status: 'PRESENT',
              },
            });
          }
          for (const student of [first, second]) {
            await tx.notification.create({
              data: {
                senderId: parent.id,
                senderName: 'Teacher test',
                kind: 'CLASS_PARENTS',
                classId: schoolClass.id,
                studentId: student.id,
                actionUrl: `/parent/dashboard/${student.id}#learning-alerts`,
                title: student.accountName,
                message: 'Private',
                recipients: { create: [{ userId: parent.id }] },
              },
            });
          }
          await tx.notification.create({
            data: {
              senderId: parent.id,
              senderName: 'Teacher test',
              kind: 'CLASS_PARENTS',
              classId: schoolClass.id,
              title: 'Class notice',
              message: 'Shared class',
              recipients: { create: [{ userId: parent.id }] },
            },
          });
          await tx.notification.create({
            data: {
              senderId: parent.id,
              senderName: 'Teacher test',
              kind: 'CLASS_PARENTS',
              classId: schoolClass.id,
              actionUrl: '/parent#learning-alerts',
              title: 'Unattributed legacy private alert',
              message: 'Legacy',
              recipients: { create: [{ userId: parent.id }] },
            },
          });
          const service = new EngagementService(tx as unknown as PrismaService);
          for (const [title, classId, kind] of [
            ['Selected class exam', schoolClass.id, 'ASSIGNED_EXAM'],
            ['Other class exam', parent.id, 'ASSIGNED_EXAM'],
            ['Study coach practice', schoolClass.id, 'STUDY_COACH'],
          ] as const)
            await tx.exam.create({
              data: {
                title,
                classId,
                kind,
                published: true,
                questions: [],
                settings: { startsAt: '2999-01-01', endsAt: '2999-02-01' },
              },
            });
          const result = await service.getParentOverview(parent.id, first.id);
          expect(result.children.map((item) => item.id)).toEqual([first.id]);
          expect(result.attendance.map((item) => item.studentId)).toEqual([first.id]);
          expect(result.notifications.map((item) => item.title).sort()).toEqual(
            ['Class notice', first.accountName].sort(),
          );
          expect(result.learningAlerts.map((item) => item.studentId)).toEqual([first.id]);
          expect(result.upcomingExams.map((item) => item.title)).toEqual(['Selected class exam']);
          await tx.parentStudentLink.update({
            where: { parentId_studentId: { parentId: parent.id, studentId: first.id } },
            data: { status: 'REVOKED' },
          });
          await expect(service.getParentOverview(parent.id, first.id)).rejects.toThrow(
            'liên kết đang hoạt động',
          );
          await expect(service.getParentOverview(second.id, first.id)).rejects.toThrow(
            'liên kết đang hoạt động',
          );
          throw rollback;
        },
        { timeout: 45000 },
      );
    } catch (error) {
      if (error !== rollback) throw error;
    }
    expect(await prisma.user.count({ where: { accountName: `${prefix}-parent` } })).toBe(0);
  }, 60000);
});
