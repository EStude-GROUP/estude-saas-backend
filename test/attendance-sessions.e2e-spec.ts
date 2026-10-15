import { randomUUID } from 'node:crypto';
import { Prisma, PrismaClient } from '@prisma/client';
import { PrismaService } from '../src/database/prisma.service';
import { AttendanceService } from '../src/modules/engagement/application/services/attendance.service';
import { AuthenticatedUser } from '../src/common/interfaces/authenticated-user.interface';
import { UserRole } from '../src/common/enums/user-role.enum';
import { UserStatus } from '../src/common/enums/user-status.enum';

const integration = process.env.RUN_ATTENDANCE_INTEGRATION === '1' ? describe : describe.skip;
integration('AttendanceSession with rollback-only MongoDB fixture', () => {
  const prisma = new PrismaClient();
  afterAll(async () => prisma.$disconnect());

  it('snapshots recipients, preserves transfer history, enforces finalize/correction/term/parent rules', async () => {
    if (process.env.NODE_ENV === 'production') throw new Error('Never run Attendance fixtures in production');
    const rollback = new Error('ROLLBACK_ATTENDANCE_FIXTURE');
    const prefix = `attendance_${randomUUID().replace(/-/g, '').slice(0, 12)}`;
    let fixtureSessionId = '';
    let fixtureStudentId = '';
    const beforeGrades = await prisma.studentGrade.count();
    try {
      await prisma.$transaction(async (tx) => {
        const now = new Date();
        const parts = Object.fromEntries(new Intl.DateTimeFormat('en-US', {
          timeZone: process.env.ATTENDANCE_TIME_ZONE || 'Asia/Ho_Chi_Minh',
          year: 'numeric', month: '2-digit', day: '2-digit',
        }).formatToParts(now).map((part) => [part.type, part.value]));
        const date = `${parts.year}-${parts.month}-${parts.day}`;
        const year = await tx.academicYear.create({ data: { name: prefix,
          startsAt: new Date(now.getTime() - 7 * 86_400_000),
          endsAt: new Date(now.getTime() + 7 * 86_400_000), status: 'ACTIVE' } });
        const term = await tx.term.create({ data: { academicYearId: year.id, name: prefix,
          startsAt: year.startsAt, endsAt: year.endsAt, status: 'ACTIVE' } });
        const schoolClass = await tx.schoolClass.create({ data: { academicYearId: year.id,
          code: prefix, name: prefix } });
        const subject = await tx.subject.create({ data: { code: prefix, name: prefix } });
        const teacherA = await tx.user.create({ data: { accountName: `${prefix}_ta`,
          fullName: 'Teacher A', passwordHash: 'no-login', role: 'TEACHER' } });
        const teacherB = await tx.user.create({ data: { accountName: `${prefix}_tb`,
          fullName: 'Teacher B', passwordHash: 'no-login', role: 'TEACHER' } });
        const outsider = await tx.user.create({ data: { accountName: `${prefix}_other`,
          fullName: 'Other Teacher', passwordHash: 'no-login', role: 'TEACHER' } });
        const studentA = await tx.user.create({ data: { accountName: `${prefix}_sa`,
          fullName: 'Student A', passwordHash: 'no-login', role: 'STUDENT' } });
        fixtureStudentId = studentA.id;
        const studentB = await tx.user.create({ data: { accountName: `${prefix}_sb`,
          fullName: 'Student B', passwordHash: 'no-login', role: 'STUDENT' } });
        const studentLate = await tx.user.create({ data: { accountName: `${prefix}_sl`,
          fullName: 'Later Student', passwordHash: 'no-login', role: 'STUDENT' } });
        const parent = await tx.user.create({ data: { accountName: `${prefix}_parent`,
          fullName: 'Parent', passwordHash: 'no-login', role: 'PARENT' } });
        const enrollmentA = await tx.classStudentEnrollment.create({ data: {
          classId: schoolClass.id, studentId: studentA.id,
          joinedAt: new Date(now.getTime() - 86_400_000) } });
        await tx.classStudentEnrollment.create({ data: { classId: schoolClass.id,
          studentId: studentB.id, joinedAt: new Date(now.getTime() - 86_400_000) } });
        await tx.subjectTeacherAssignment.create({ data: { classId: schoolClass.id,
          subjectId: subject.id, teacherId: teacherA.id } });
        await tx.parentStudentLink.create({ data: { parentId: parent.id,
          studentId: studentA.id, status: 'ACTIVE' } });
        const scoped = new Proxy(tx, { get(target, property) {
          if (property === '$transaction') return <T>(work: (db: Prisma.TransactionClient) => Promise<T>) => work(tx);
          return Reflect.get(target, property) as unknown;
        } }) as unknown as PrismaService;
        const service = new AttendanceService(scoped);
        const version = async (id: string) => {
          const row = await tx.attendanceSession.findUniqueOrThrow({ where: { id } });
          return { expectedUpdatedAt: row.updatedAt.toISOString(), expectedReopenedCount: row.reopenedCount };
        };
        const save = async (id: string, dto: { records: Array<{ studentId: string; status: Prisma.AttendanceRecordCreateInput['status']; note?: string }>; reason?: string }, user: AuthenticatedUser) =>
          service.save(id, { ...dto, ...await version(id) }, user);
        const finalize = async (id: string, user: AuthenticatedUser) => service.finalize(id, user, await version(id));
        const reopen = async (id: string, dto: { reason: string }, user: AuthenticatedUser) =>
          service.reopen(id, { ...dto, ...await version(id) }, user);
        const actor = (id: string, role: UserRole): AuthenticatedUser => ({ id, role,
          permissions: ['attendance.read', 'attendance.update'], accountName: prefix,
          status: UserStatus.ACTIVE, sessionId: 'fixture' });
        const a = actor(teacherA.id, UserRole.TEACHER);
        const b = actor(teacherB.id, UserRole.TEACHER);
        const p = actor(parent.id, UserRole.PARENT);
        const create = { subjectId: subject.id, date };
        await expect(service.create(schoolClass.id, create, actor(outsider.id, UserRole.TEACHER))).rejects.toThrow();
        const first = await service.create(schoolClass.id, create, a);
        fixtureSessionId = first.id;
        expect(first).toMatchObject({ status: 'OPEN', recipientCount: 2, slotKey: 'DEFAULT' });
        await expect(service.create(schoolClass.id, create, a)).rejects.toThrow();
        const second = await service.create(schoolClass.id, { ...create, startTime: '18:00',
          endTime: '20:00', label: 'Center class' }, a);
        expect(second.id).not.toBe(first.id);
        await tx.classStudentEnrollment.create({ data: { classId: schoolClass.id,
          studentId: studentLate.id } });
        expect((await service.detail(first.id, a)).students).toHaveLength(2);
        await expect(service.detail(first.id, actor(outsider.id, UserRole.TEACHER))).rejects.toThrow();
        expect((await service.detail(first.id, a)).summary).toMatchObject({ NOT_MARKED: 2, ABSENT: 0 });
        expect(await tx.attendanceRecord.count({ where: { sessionId: first.id } })).toBe(0);
        await expect(save(first.id, { records: [{ studentId: studentLate.id,
          status: 'ABSENT' }] }, a)).rejects.toThrow();
        await save(first.id, { records: [{ studentId: studentA.id, status: 'PRESENT' }] }, a);
        await expect(finalize(first.id, a)).rejects.toThrow(/1/);
        expect(await service.mine(actor(studentA.id, UserRole.STUDENT), {})).toHaveLength(0);
        await save(first.id, { records: [{ studentId: studentB.id,
          status: 'LATE', note: '18:10' }] }, a);
        await save(first.id, { records: [{ studentId: studentA.id, status: 'PRESENT' }] }, a);
        expect(await tx.attendanceRecord.count({ where: { sessionId: first.id } })).toBe(2);
        await finalize(first.id, a);
        expect((await service.mine(actor(studentA.id, UserRole.STUDENT), {}))[0]).toMatchObject({ status: 'PRESENT' });
        await expect(save(first.id, { records: [{ studentId: studentA.id,
          status: 'ABSENT' }] }, a)).rejects.toThrow();
        await expect(service.mine(actor(studentLate.id, UserRole.STUDENT), {})).resolves.toHaveLength(0);
        expect(await service.child(p, studentA.id, {})).toHaveLength(1);
        await expect(service.child(p, studentB.id, {})).rejects.toThrow();
        await tx.parentStudentLink.update({ where: { parentId_studentId: { parentId: parent.id,
          studentId: studentA.id } }, data: { status: 'PENDING' } });
        await expect(service.child(p, studentA.id, {})).rejects.toThrow();
        await tx.parentStudentLink.update({ where: { parentId_studentId: { parentId: parent.id,
          studentId: studentA.id } }, data: { status: 'REVOKED' } });
        await expect(service.child(p, studentA.id, {})).rejects.toThrow();
        await tx.subjectTeacherAssignment.update({ where: { classId_subjectId: {
          classId: schoolClass.id, subjectId: subject.id } }, data: { teacherId: teacherB.id } });
        await expect(service.detail(first.id, a)).rejects.toThrow();
        expect((await service.detail(first.id, b)).students).toHaveLength(2);
        await expect(reopen(first.id, { reason: ' ' }, b)).rejects.toThrow();
        await reopen(first.id, { reason: 'Correction approved' }, b);
        await save(first.id, { reason: 'Confirmed absence', records: [{
          studentId: studentB.id, status: 'ABSENT' }] }, b);
        expect((await service.detail(first.id, b)).summary.ABSENT).toBe(1);
        await expect(save(first.id, { records: [{ studentId: studentA.id,
          status: 'EXCUSED', note: 'Medical' }] }, b)).rejects.toThrow();
        await save(first.id, { reason: 'Medical note verified', records: [{
          studentId: studentA.id, status: 'EXCUSED', note: 'Medical' }] }, b);
        await save(first.id, { reason: 'Approved leave', records: [{
          studentId: studentB.id, status: 'LEAVE', note: 'Family leave' }] }, b);
        await finalize(first.id, b);
        const audit = await service.audit(first.id, b);
        expect(audit).toEqual(expect.arrayContaining([expect.objectContaining({ action: 'MARK_UPDATED',
          oldStatus: 'PRESENT', newStatus: 'EXCUSED', oldNote: '', newNote: 'Medical',
          actorId: teacherB.id, reason: 'Medical note verified' })]));
        expect((await service.mine(actor(studentA.id, UserRole.STUDENT), {}))[0]).toMatchObject({
          status: 'EXCUSED', note: 'Medical' });
        await tx.classStudentEnrollment.update({ where: { id: enrollmentA.id }, data: { isActive: false } });
        expect((await service.mine(actor(studentA.id, UserRole.STUDENT), {}))).toHaveLength(1);
        expect((await service.detail(first.id, b)).students).toHaveLength(2);
        await tx.term.update({ where: { id: term.id }, data: { status: 'LOCKED' } });
        await expect(service.create(schoolClass.id, { ...create, label: 'Locked session' }, b)).rejects.toThrow();
        await expect(reopen(first.id, { reason: 'Term locked' }, b)).rejects.toThrow();
        await tx.term.update({ where: { id: term.id }, data: { status: 'COMPLETED' } });
        await expect(reopen(first.id, { reason: 'Term completed' }, b)).rejects.toThrow();
        expect(await tx.studentGrade.count()).toBe(beforeGrades);
        throw rollback;
      }, { timeout: 180000, maxWait: 10000 });
    } catch (error) { if (error !== rollback) throw error; }
    expect(await prisma.attendanceSession.count({ where: { id: fixtureSessionId } })).toBe(0);
    expect(await prisma.attendanceSessionRecipient.count({ where: { sessionId: fixtureSessionId } })).toBe(0);
    expect(await prisma.attendanceRecord.count({ where: { sessionId: fixtureSessionId } })).toBe(0);
    expect(await prisma.attendanceAudit.count({ where: { sessionId: fixtureSessionId } })).toBe(0);
    expect(await prisma.user.count({ where: { id: fixtureStudentId } })).toBe(0);
  }, 180000);
});
