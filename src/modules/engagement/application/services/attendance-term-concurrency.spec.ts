import { ConflictException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { AttendanceService } from './attendance.service';
import { AcademicDataService } from '../../../academic-data/application/services/academic-data.service';
import { TermStatusDto } from '../../../academic-data/application/dto/academic-data.dto';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';

// Deterministic model of shared write-lock + rollback. This exercises the two
// actual services, but is NOT a claim about Mongo isolation or HTTP acceptance.
describe('Attendance versus Term closure interleavings (simulated transactions)', () => {
  function setup(initialStatus: 'OPEN' | 'FINALIZED' = 'FINALIZED') {
    const actor = { id: 'teacher', role: UserRole.TEACHER, accountName: 'teacher',
      sessionId: 'auth', status: UserStatus.ACTIVE };
    const year = { id: 'year', status: 'ACTIVE', startsAt: new Date('2026-09-01'), endsAt: new Date('2027-06-01') };
    let committed = {
      term: { id: 'term', academicYearId: 'year', status: 'COMPLETED', displayOrder: 1,
        startsAt: year.startsAt, endsAt: new Date('2027-01-01'), gradeRevision: 0 },
      session: { id: 'session', classId: 'class', subjectId: 'subject', termId: 'term',
        sessionDate: new Date('2026-10-03'), status: initialStatus,
        updatedAt: new Date('2026-10-03T09:00:00Z'), reopenedCount: 0 },
      audits: [] as Array<{ action: string }>,
    };
    const version = { expectedUpdatedAt: committed.session.updatedAt.toISOString(), expectedReopenedCount: 0 };
    let owner: object | null = null;
    let entered!: () => void; let release!: () => void;
    const acquired = new Promise<void>((resolve) => { entered = resolve; });
    const proceed = new Promise<void>((resolve) => { release = resolve; });
    let first = true;
    function database(state: typeof committed, token?: object) {
      return {
        academicCalendarState: { upsert: jest.fn().mockResolvedValue({ revision: 1 }) },
        academicYear: { findFirst: jest.fn().mockResolvedValue(year), findUnique: jest.fn().mockResolvedValue(year),
          updateMany: jest.fn().mockResolvedValue({ count: 1 }), update: jest.fn().mockResolvedValue(year) },
        term: { findFirst: jest.fn().mockImplementation(() => Promise.resolve({ ...state.term })),
          findUnique: jest.fn().mockImplementation(() => Promise.resolve({ ...state.term })),
          findMany: jest.fn().mockResolvedValue([]),
          updateMany: jest.fn().mockImplementation(async () => {
            if (owner && owner !== token) throw new Prisma.PrismaClientKnownRequestError('simulated write conflict', { code: 'P2034', clientVersion: 'test' });
            owner = token!;
            if (first) { first = false; entered(); await proceed; }
            state.term.gradeRevision++; return { count: 1 };
          }),
          update: jest.fn().mockImplementation(async ({ data }: { data: Record<string, unknown> }) => {
            if (data.gradeRevision) {
              if (owner && owner !== token) throw new Prisma.PrismaClientKnownRequestError('simulated conflict', { code: 'P2034', clientVersion: 'test' });
              owner = token!;
              if (first) { first = false; entered(); await proceed; }
              state.term.gradeRevision++;
            }
            const { gradeRevision: _revision, ...rest } = data;
            state.term = { ...state.term, ...rest }; return state.term;
          }),
        },
        schoolClass: { findMany: jest.fn().mockResolvedValue([{ id: 'class' }]),
          findUnique: jest.fn().mockResolvedValue({ academicYearId: 'year' }) },
        subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ id: 'assignment', teacherId: actor.id }),
          updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
        attendanceSession: {
          findUnique: jest.fn().mockImplementation(() => Promise.resolve({ ...state.session })),
          count: jest.fn().mockImplementation(() => Promise.resolve(state.session.status === 'FINALIZED' ? 0 : 1)),
          updateMany: jest.fn().mockImplementation(({ where, data }: { where: { updatedAt: Date }; data: { updatedAt: Date } }) => {
            if (where.updatedAt.getTime() !== state.session.updatedAt.getTime()) return Promise.resolve({ count: 0 });
            state.session.updatedAt = data.updatedAt; return Promise.resolve({ count: 1 });
          }),
          update: jest.fn().mockImplementation(({ data }: { data: { status: 'OPEN' | 'FINALIZED'; reopenedCount?: unknown } }) => {
            state.session.status = data.status;
            if (data.reopenedCount) state.session.reopenedCount++;
            return Promise.resolve({ ...state.session });
          }),
        },
        attendanceSessionRecipient: { findMany: jest.fn().mockResolvedValue([{ studentId: 'student' }]) },
        attendanceRecord: { findMany: jest.fn().mockResolvedValue([{ studentId: 'student', status: 'PRESENT' }]) },
        attendanceAudit: { create: jest.fn().mockImplementation(({ data }: { data: { action: string } }) => {
          state.audits.push(data); return Promise.resolve(data);
        }) },
        courseOffering: { count: jest.fn().mockResolvedValue(0) },
        exam: { findMany: jest.fn().mockResolvedValue([]) },
        assignment: { findMany: jest.fn().mockResolvedValue([]) },
        classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([]) },
        gradeItem: { findMany: jest.fn().mockResolvedValue([]) },
      };
    }
    const db = new Proxy({}, { get(_target, property) {
      if (property === '$transaction') return async (work: (tx: ReturnType<typeof database>) => Promise<unknown>) => {
        const token = {}; const snapshot = structuredClone(committed);
        try { const result = await work(database(snapshot, token)); committed = snapshot; return result; }
        finally { if (owner === token) owner = null; }
      };
      return Reflect.get(database(committed), property) as unknown;
    } }) as PrismaService;
    return { attendance: new AttendanceService(db),
      academic: new AcademicDataService(db, {} as S3StorageService), actor, version,
      acquired, release, read: () => committed };
  }
  it.each(['reopen', 'close'] as const)('when %s acquires the shared Term lock first, the other operation cannot commit', async (winner) => {
    const test = setup();
    const close = () => test.academic.updateTerm('term', { status: TermStatusDto.LOCKED });
    const reopen = () => test.attendance.reopen('session', { ...test.version, reason: 'Approved correction' }, test.actor);
    const first = winner === 'reopen' ? reopen() : close();
    await test.acquired;
    const second = winner === 'reopen' ? close() : reopen();
    await expect(second).rejects.toBeInstanceOf(ConflictException);
    test.release(); await first;
    expect(test.read().term.status).toBe(winner === 'close' ? 'LOCKED' : 'COMPLETED');
    expect(test.read().session.status).toBe(winner === 'close' ? 'FINALIZED' : 'OPEN');
    expect(test.read().audits).toHaveLength(winner === 'close' ? 0 : 1);
    if (winner === 'reopen') await expect(close()).rejects.toThrow('điểm danh chưa chốt');
    else await expect(reopen()).rejects.toThrow('đã khóa');
  });
  it('closure that finds OPEN Attendance rolls back; finalize then a fresh closure can succeed', async () => {
    const test = setup('OPEN');
    const failedClosure = test.academic.updateTerm('term', { status: TermStatusDto.LOCKED });
    const rejected = expect(failedClosure).rejects.toThrow('điểm danh chưa chốt');
    await test.acquired; test.release(); await rejected;
    expect(test.read().term.gradeRevision).toBe(0);
    await test.attendance.finalize('session', test.actor, test.version);
    await test.academic.updateTerm('term', { status: TermStatusDto.LOCKED });
    expect(test.read().term.status).toBe('LOCKED'); expect(test.read().session.status).toBe('FINALIZED');
    expect(test.read().audits).toEqual([expect.objectContaining({ action: 'SESSION_FINALIZED' })]);
  });
});
