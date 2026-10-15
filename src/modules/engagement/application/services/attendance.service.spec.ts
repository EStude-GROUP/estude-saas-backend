/* eslint-disable @typescript-eslint/no-unsafe-assignment -- Jest asymmetric matchers are typed as any. */
import { BadRequestException, ConflictException, ForbiddenException } from '@nestjs/common';
import { AttendanceSessionStatus, AttendanceStatus, Prisma } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { AttendanceService } from './attendance.service';
import { attendanceDayRange } from '../../domain/attendance-time';

const actor = { id: 'teacher', sessionId: 'auth', accountName: 'teacher',
  role: UserRole.TEACHER, status: UserStatus.ACTIVE };
const version = { expectedUpdatedAt: '2026-10-03T09:00:00.000Z', expectedReopenedCount: 0 };
const marks = { ...version, records: [{ studentId: 'student-a', status: AttendanceStatus.ABSENT }] };

function setup(status: AttendanceSessionStatus = 'OPEN') {
  const session = { id: 'session', classId: 'class', subjectId: 'subject', termId: 'term',
    sessionDate: new Date('2026-10-03T00:00:00.000Z'), status,
    updatedAt: new Date('2026-10-03T09:00:00.000Z'), reopenedCount: 0 };
  const term = { id: 'term', academicYearId: 'year', status: 'ACTIVE', deletedAt: null,
    startsAt: new Date('2026-09-01T00:00:00.000Z'), endsAt: new Date('2026-12-31T00:00:00.000Z') };
  const recipients = [{ studentId: 'student-a' }, { studentId: 'student-b' }];
  const records = recipients.map((row, i) => ({ id: `record-${i}`, ...row, status: AttendanceStatus.PRESENT, note: '' }));
  const db = {
    subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ teacherId: actor.id }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    term: { findUnique: jest.fn().mockResolvedValue(term), findMany: jest.fn().mockResolvedValue([term]),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    academicYear: { findUnique: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    schoolClass: { findUnique: jest.fn().mockResolvedValue({ academicYearId: 'year' }),
      findUniqueOrThrow: jest.fn().mockResolvedValue({ academicYearId: 'year' }) },
    attendanceSession: {
      findUnique: jest.fn().mockImplementation(() => Promise.resolve({ ...session })),
      findFirst: jest.fn().mockResolvedValue(null),
      create: jest.fn().mockResolvedValue(session),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }),
      update: jest.fn().mockResolvedValue(session),
    },
    attendanceSessionRecipient: {
      findMany: jest.fn().mockImplementation((args: { where: { studentId?: { in: string[] } } }) =>
        Promise.resolve(recipients.filter((row) => !args.where.studentId || args.where.studentId.in.includes(row.studentId)))),
      createMany: jest.fn().mockResolvedValue({ count: 2 }),
    },
    attendanceRecord: { findMany: jest.fn().mockResolvedValue(records),
      create: jest.fn().mockResolvedValue({}), update: jest.fn().mockResolvedValue({}) },
    attendanceAudit: { create: jest.fn().mockResolvedValue({}) },
    classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([{ id: 'enrollment', studentId: 'student-a',
      student: { id: 'student-a', fullName: 'Student A', accountName: 'a' } }]) },
  };
  const transaction = jest.fn().mockImplementation((work: (tx: typeof db) => Promise<unknown>) => work(db));
  const service = new AttendanceService({ ...db, $transaction: transaction } as unknown as PrismaService);
  return { service, db, session, term, recipients, records, transaction };
}

describe('Attendance date and session concurrency boundary (unit)', () => {
  afterEach(() => jest.restoreAllMocks());

  it.each(['save', 'finalize', 'open', 'reopen'] as const)('rejects %s from an old tab before acquiring write locks', async (operation) => {
    const { service, db, session } = setup(operation === 'open' ? 'DRAFT' : operation === 'reopen' ? 'FINALIZED' : 'OPEN');
    session.updatedAt = new Date(session.updatedAt.getTime() + 1);
    const result = operation === 'save' ? service.save('session', marks, actor)
      : operation === 'reopen' ? service.reopen('session', { ...version, reason: 'Correction' }, actor)
        : service[operation]('session', actor, version);
    await expect(result).rejects.toThrow('tab khác');
    expect(db.term.updateMany).not.toHaveBeenCalled();
    expect(db.attendanceSession.updateMany).not.toHaveBeenCalled();
    expect(db.attendanceRecord.findMany).not.toHaveBeenCalled();
    expect(db.attendanceAudit.create).not.toHaveBeenCalled();
  });
  it('rejects a pre-reopen tab even if its timestamp matches and refuses missing versions', async () => {
    const { service, db, session } = setup(); session.reopenedCount = 1;
    await expect(service.save('session', marks, actor)).rejects.toBeInstanceOf(ConflictException);
    await expect(service.finalize('session', actor, undefined as never)).rejects.toBeInstanceOf(ConflictException);
    expect(db.attendanceRecord.update).not.toHaveBeenCalled();
  });
  it('returns the advanced version after save for the next finalize request', async () => {
    const { service, session } = setup();
    jest.spyOn(Date, 'now').mockReturnValue(session.updatedAt.getTime());
    await expect(service.save('session', marks, actor)).resolves.toMatchObject({
      updatedAt: new Date(session.updatedAt.getTime() + 1), reopenedCount: 0,
    });
  });

  it.each(['create', 'open', 'save', 'finalize', 'reopen'] as const)('%s cannot write after Year completion', async (operation) => {
    const { db, service } = setup(operation === 'open' ? 'DRAFT' : operation === 'reopen' ? 'FINALIZED' : 'OPEN');
    db.academicYear.findUnique.mockResolvedValue({ id: 'year', status: 'COMPLETED' });
    const result = operation === 'create' ? service.create('class', { subjectId: 'subject', date: '2026-10-03' }, actor)
      : operation === 'save' ? service.save('session', marks, actor)
        : operation === 'reopen' ? service.reopen('session', { ...version, reason: 'Correction' }, actor) : service[operation]('session', actor, version);
    await expect(result).rejects.toBeInstanceOf(ConflictException);
    expect(db.attendanceSession.create).not.toHaveBeenCalled();
    expect(db.attendanceSession.updateMany).not.toHaveBeenCalled();
    expect(db.attendanceRecord.update).not.toHaveBeenCalled();
    expect(db.attendanceAudit.create).not.toHaveBeenCalled();
  });
  it.each(['term', 'teacher'] as const)('a lost %s shared lock prevents Attendance marks/status writes', async (lost) => {
    const { db, service } = setup();
    (lost === 'term' ? db.term : db.subjectTeacherAssignment).updateMany.mockResolvedValue({ count: 0 });
    await expect(service.finalize('session', actor, version)).rejects.toBeInstanceOf(ConflictException);
    expect(db.attendanceSession.updateMany).not.toHaveBeenCalled();
    expect(db.attendanceRecord.findMany).not.toHaveBeenCalled();
    expect(db.attendanceAudit.create).not.toHaveBeenCalled();
  });
  it('reopened Attendance remains personal history but hides unfinalized marks and notes', async () => {
    const opened = { id: 'session', classId: 'class', subjectId: 'subject', termId: 'term', status: 'OPEN',
      reopenedCount: 1, sessionDate: new Date('2026-10-03') };
    const db = {
      attendanceSessionRecipient: { findMany: jest.fn().mockResolvedValue([{ sessionId: 'session' }]) },
      attendanceSession: { findMany: jest.fn().mockResolvedValue([opened]) },
      attendanceRecord: { findMany: jest.fn().mockResolvedValue([]) },
      schoolClass: { findMany: jest.fn().mockResolvedValue([]) },
      subject: { findMany: jest.fn().mockResolvedValue([]) },
      term: { findMany: jest.fn().mockResolvedValue([]) },
    };
    const service = new AttendanceService(db as unknown as PrismaService);
    await expect(service.mine({ ...actor, id: 'student-a', role: UserRole.STUDENT }, { termId: 'term' })).resolves.toEqual([
      expect.objectContaining({ sessionId: 'session', status: 'UNDER_REVIEW', note: '', markedAt: null }),
    ]);
    expect(db.attendanceRecord.findMany).toHaveBeenCalledWith({ where: { sessionId: { in: [] }, studentId: 'student-a' } });
    expect(db.attendanceSession.findMany).toHaveBeenCalledWith(expect.objectContaining({ where: expect.objectContaining({ OR: [
      { status: 'FINALIZED' }, { status: 'OPEN', reopenedCount: { gt: 0 } },
    ] }) }));
  });

  it('uses an exclusive school-local midnight cutoff without changing the stored date key', async () => {
    const { service, db } = setup();
    const cutoff = attendanceDayRange('2026-10-03').toExclusiveUtc;
    const enrollments = [-1, 0, 1].map((offset, i) => ({ id: `enrollment-${i}`, studentId: `student-${i}`,
      joinedAt: new Date(cutoff.getTime() + offset), student: { fullName: `Student ${i}`, accountName: `${i}` } }));
    db.classStudentEnrollment.findMany.mockImplementation((args: { where: { joinedAt: { lt: Date } } }) =>
      Promise.resolve(enrollments.filter((row) => row.joinedAt < args.where.joinedAt.lt)));

    await service.create('class', { subjectId: 'subject', date: '2026-10-03' }, actor);

    expect(db.classStudentEnrollment.findMany).toHaveBeenCalledWith(expect.objectContaining({ where:
      expect.objectContaining({ joinedAt: { lt: cutoff } }) }));
    expect(db.attendanceSession.create).toHaveBeenCalledWith(expect.objectContaining({ data:
      expect.objectContaining({ sessionDate: new Date('2026-10-03T00:00:00.000Z') }) }));
    expect(db.attendanceSessionRecipient.createMany).toHaveBeenCalledWith({ data: [expect.objectContaining({ studentId: 'student-0' })] });
  });

  it('locks the session before reading or changing marks on save', async () => {
    const { service, db, session } = setup();
    await service.save('session', marks, actor);
    expect(db.attendanceSession.updateMany).toHaveBeenCalledWith({ where: {
      id: 'session', status: 'OPEN', updatedAt: session.updatedAt, reopenedCount: 0,
    }, data: { updatedAt: expect.any(Date) } });
    expect(db.attendanceSession.updateMany.mock.invocationCallOrder[0]).toBeLessThan(db.attendanceRecord.findMany.mock.invocationCallOrder[0]);
    expect(db.attendanceSession.updateMany.mock.invocationCallOrder[0]).toBeLessThan(db.attendanceRecord.update.mock.invocationCallOrder[0]);
    expect(db.attendanceAudit.create).toHaveBeenCalledWith(expect.objectContaining({ data:
      expect.objectContaining({ action: 'MARK_UPDATED', oldStatus: 'PRESENT', newStatus: 'ABSENT' }) }));
  });

  it('locks the session before reading the roster and marks on finalize', async () => {
    const { service, db } = setup();
    await service.finalize('session', actor, version);
    expect(db.attendanceSession.updateMany.mock.invocationCallOrder[0]).toBeLessThan(db.attendanceSessionRecipient.findMany.mock.invocationCallOrder[0]);
    expect(db.attendanceRecord.findMany).toHaveBeenCalledWith({ where: { sessionId: 'session',
      studentId: { in: ['student-a', 'student-b'] } }, select: { studentId: true, status: true } });
    expect(db.attendanceAudit.create).toHaveBeenCalledWith({ data: { sessionId: 'session', action: 'SESSION_FINALIZED', actorId: actor.id } });
  });

  it.each(['save', 'finalize', 'open', 'reopen'] as const)('%s aborts before changing marks/status/audit if the session version has changed', async (operation) => {
    const { service, db } = setup(operation === 'open' ? 'DRAFT' : operation === 'reopen' ? 'FINALIZED' : 'OPEN');
    db.attendanceSession.updateMany.mockResolvedValue({ count: 0 });
    const result = operation === 'save' ? service.save('session', marks, actor)
      : operation === 'reopen' ? service.reopen('session', { ...version, reason: 'Correction' }, actor)
        : service[operation]('session', actor, version);
    await expect(result).rejects.toBeInstanceOf(ConflictException);
    expect(db.attendanceRecord.findMany).not.toHaveBeenCalled();
    expect(db.attendanceRecord.update).not.toHaveBeenCalled();
    expect(db.attendanceSession.update).not.toHaveBeenCalled();
    expect(db.attendanceAudit.create).not.toHaveBeenCalled();
  });

  it.each([0, -1000])('advances the version even when the clock delta is %i ms and preserves it on finalize', async (delta) => {
    const { service, db, session } = setup();
    jest.spyOn(Date, 'now').mockReturnValue(session.updatedAt.getTime() + delta);
    await service.finalize('session', actor, version);
    const next = new Date(session.updatedAt.getTime() + 1);
    expect(db.attendanceSession.updateMany).toHaveBeenCalledWith(expect.objectContaining({ data: { updatedAt: next } }));
    expect(db.attendanceSession.update).toHaveBeenCalledWith(expect.objectContaining({ data:
      expect.objectContaining({ status: 'FINALIZED', updatedAt: next }) }));
  });

  it.each(['open', 'reopen'] as const)('%s preserves the advanced timestamp on its status update', async (operation) => {
    const { service, db, session } = setup(operation === 'open' ? 'DRAFT' : 'FINALIZED');
    jest.spyOn(Date, 'now').mockReturnValue(session.updatedAt.getTime());
    if (operation === 'open') await service.open('session', actor, version);
    else await service.reopen('session', { ...version, reason: 'Correction' }, actor);
    expect(db.attendanceSession.update).toHaveBeenCalledWith(expect.objectContaining({ data:
      expect.objectContaining({ status: 'OPEN', updatedAt: new Date(session.updatedAt.getTime() + 1) }) }));
    if (operation === 'reopen') expect(db.attendanceSession.update).toHaveBeenCalledWith(expect.objectContaining({ data:
      expect.objectContaining({ reopenedCount: { increment: 1 } }) }));
  });

  it.each(['missing', 'NOT_MARKED', 'orphan', 'duplicate', 'invalid'] as const)('does not finalize an incomplete roster (%s)', async (kind) => {
    const { service, db, records } = setup();
    const second = kind === 'missing' ? [] : [{ ...records[1], studentId:
      kind === 'orphan' ? 'outside-roster' : kind === 'duplicate' ? 'student-a' : 'student-b',
    status: kind === 'NOT_MARKED' ? AttendanceStatus.NOT_MARKED : kind === 'invalid' ? 'UNKNOWN' : AttendanceStatus.PRESENT }];
    db.attendanceRecord.findMany.mockResolvedValue([records[0], ...second]);
    await expect(service.finalize('session', actor, version)).rejects.toThrow('Còn 1 học sinh');
    expect(db.attendanceSession.update).not.toHaveBeenCalled();
    expect(db.attendanceAudit.create).not.toHaveBeenCalled();
    expect(db.attendanceRecord.create).not.toHaveBeenCalled();
  });

  it('does not finalize an empty roster', async () => {
    const { service, db } = setup();
    db.attendanceSessionRecipient.findMany.mockResolvedValue([]);
    await expect(service.finalize('session', actor, version)).rejects.toBeInstanceOf(ConflictException);
    expect(db.attendanceSession.update).not.toHaveBeenCalled();
  });

  it.each(Object.values(AttendanceStatus).filter((value) => value !== 'NOT_MARKED'))('accepts explicitly marked %s without auto-marking others', async (status) => {
    const { service, db, records } = setup();
    db.attendanceRecord.findMany.mockResolvedValue(records.map((row) => ({ ...row, status })));
    await service.finalize('session', actor, version);
    expect(db.attendanceSession.update).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({ status: 'FINALIZED' }) }));
    expect(db.attendanceRecord.create).not.toHaveBeenCalled();
    expect(db.attendanceRecord.update).not.toHaveBeenCalled();
  });

  it('cannot save a finalized session or bypass the correction reason after reopening', async () => {
    const { service, db, session } = setup('FINALIZED');
    await expect(service.save('session', marks, actor)).rejects.toBeInstanceOf(ConflictException);
    expect(db.attendanceSession.updateMany).not.toHaveBeenCalled();
    session.status = 'OPEN';
    session.reopenedCount = 1;
    await expect(service.save('session', { ...marks, expectedReopenedCount: 1 }, actor)).rejects.toBeInstanceOf(BadRequestException);
    expect(db.attendanceRecord.update).not.toHaveBeenCalled();
    await service.save('session', { ...marks, expectedReopenedCount: 1, reason: 'Correction' }, actor);
    expect(db.attendanceAudit.create).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({ reason: 'Correction' }) }));
  });

  it('still rejects a revoked teacher assignment and a locked term before locking the session', async () => {
    const { service, db, term } = setup();
    db.subjectTeacherAssignment.findFirst.mockResolvedValueOnce(null);
    await expect(service.finalize('session', actor, version)).rejects.toBeInstanceOf(ForbiddenException);
    term.status = 'LOCKED';
    await expect(service.finalize('session', actor, version)).rejects.toBeInstanceOf(ForbiddenException);
    expect(db.attendanceSession.updateMany).not.toHaveBeenCalled();
  });

  it('maps a Mongo transaction write conflict to 409 without automatically retrying stale marks', async () => {
    const { service, db, transaction } = setup();
    db.attendanceSession.updateMany.mockRejectedValue(new Prisma.PrismaClientKnownRequestError('Write conflict', { code: 'P2034', clientVersion: 'test' }));
    await expect(service.save('session', marks, actor)).rejects.toBeInstanceOf(ConflictException);
    expect(transaction).toHaveBeenCalledTimes(1);
    expect(db.attendanceRecord.update).not.toHaveBeenCalled();
  });

  it('preserves unrelated errors and the existing unique-slot conflict response', async () => {
    const { service, db } = setup();
    const failure = new Error('Unexpected');
    db.attendanceSession.updateMany.mockRejectedValue(failure);
    await expect(service.finalize('session', actor, version)).rejects.toBe(failure);
    db.attendanceSession.create.mockRejectedValue(new Prisma.PrismaClientKnownRequestError('Duplicate', { code: 'P2002', clientVersion: 'test' }));
    await expect(service.create('class', { subjectId: 'subject', date: '2026-10-03' }, actor)).rejects.toBeInstanceOf(ConflictException);
  });

  // Deterministic interleaving of two stale snapshots. This models CAS, not
  // Mongo transaction isolation/rollback; real DB concurrency is not run here.
  it.each(['save', 'finalize'] as const)('only %s wins when save/finalize read the same session version', async (winner) => {
    const { service, db, session } = setup();
    let release!: () => void;
    const bothRead = new Promise<void>((resolve) => { release = resolve; });
    let readers = 0;
    db.attendanceSession.findUnique.mockImplementation(async () => {
      const snapshot = { ...session };
      if (++readers === 2) release();
      await bothRead;
      return snapshot;
    });
    db.attendanceSession.updateMany.mockImplementation((args: { where: { updatedAt: Date }; data: { updatedAt: Date } }) => {
      if (args.where.updatedAt.getTime() !== session.updatedAt.getTime()) return Promise.resolve({ count: 0 });
      session.updatedAt = args.data.updatedAt;
      return Promise.resolve({ count: 1 });
    });
    const save = () => service.save('session', marks, actor);
    const finalize = () => service.finalize('session', actor, version);
    const results = await Promise.allSettled(winner === 'save' ? [save(), finalize()] : [finalize(), save()]);
    expect(results[0].status).toBe('fulfilled');
    expect(results[1]).toEqual({ status: 'rejected', reason: expect.any(ConflictException) });
    if (winner === 'save') {
      expect(db.attendanceRecord.update).toHaveBeenCalledTimes(1);
      expect(db.attendanceSession.update).not.toHaveBeenCalled();
      expect(db.attendanceAudit.create).not.toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({ action: 'SESSION_FINALIZED' }) }));
    } else {
      expect(db.attendanceRecord.update).not.toHaveBeenCalled();
      expect(db.attendanceAudit.create).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({ action: 'SESSION_FINALIZED' }) }));
    }
  });
});
