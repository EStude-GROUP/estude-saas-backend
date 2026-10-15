import { exclusiveEnd } from '../../../academic-data/domain/academic-dates';
import { BadRequestException, ConflictException, ForbiddenException, Injectable, NotFoundException } from '@nestjs/common';
import { AttendanceSessionStatus, AttendanceStatus, Prisma, PrismaClient } from '@prisma/client';
import { createHash } from 'node:crypto';
import { PrismaService } from '../../../../database/prisma.service';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { AttendanceHistoryQueryDto, AttendanceSessionsQueryDto, AttendanceVersionDto, CreateAttendanceSessionDto,
  ReopenAttendanceDto, SaveAttendanceMarksDto } from '../dto/attendance.dto';
import { attendanceDateOnly as dateOnly, attendanceLocalDay as localDay,
  attendanceDayRange } from '../../domain/attendance-time';
import { requireWritableExamTerm } from '../../../academic-data/domain/exam-academic-boundary';

type Db = Prisma.TransactionClient | PrismaClient;
const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const recordId = (sessionId: string, studentId: string) => createHash('sha256')
  .update(`attendance:${sessionId}:${studentId}`).digest('hex').slice(0, 24);
function slot(dto: CreateAttendanceSessionDto) {
  if (dto.endTime && !dto.startTime) throw new BadRequestException('Cần giờ bắt đầu khi có giờ kết thúc');
  if (dto.startTime && dto.endTime && dto.endTime <= dto.startTime)
    throw new BadRequestException('Giờ kết thúc phải sau giờ bắt đầu');
  const period = dto.period?.trim() || null;
  const label = dto.label?.trim() || null;
  return { period, label, key: dto.startTime ? `TIME:${dto.startTime}` : period
    ? `PERIOD:${period.toUpperCase()}` : label ? `LABEL:${label.toUpperCase()}` : 'DEFAULT' };
}

@Injectable()
export class AttendanceService {
  constructor(private readonly prisma: PrismaService) {}

  private async scope(db: Db, actor: AuthenticatedUser, classId: string, subjectId: string) {
    if (actor.role !== UserRole.TEACHER && actor.role !== UserRole.ADMIN)
      throw new ForbiddenException('Không có quyền quản lý điểm danh lớp');
    const assignment = await db.subjectTeacherAssignment.findFirst({ where: {
      classId, subjectId, isActive: true, ...live,
      ...(actor.role === UserRole.ADMIN ? {} : { teacherId: actor.id }),
      schoolClass: { isActive: true, ...live }, subject: { isActive: true, ...live },
    } });
    if (!assignment) throw new ForbiddenException('Không được phân công môn học này trong lớp');
    return assignment;
  }

  private async writableTerm(db: Db, termId: string, classId: string, sessionDate: Date, existing = false) {
    const [term, schoolClass] = await Promise.all([
      db.term.findUnique({ where: { id: termId } }),
      db.schoolClass.findUnique({ where: { id: classId } }),
    ]);
    if (!term || term.deletedAt || !schoolClass || term.academicYearId !== schoolClass.academicYearId)
      throw new BadRequestException('Học kỳ không thuộc năm học của lớp');
    const day = sessionDate.toISOString().slice(0, 10);
    if (day < localDay(term.startsAt) || day > localDay(new Date(exclusiveEnd(term).getTime() - 1)))
      throw new BadRequestException('Ngày điểm danh nằm ngoài học kỳ');
    if (!(existing ? ['ACTIVE', 'COMPLETED'] : ['ACTIVE', 'UPCOMING']).includes(term.status))
      throw new ForbiddenException('Học kỳ đã khóa hoặc hoàn thành');
    return term;
  }

  private async touchScope(db: Prisma.TransactionClient, actor: AuthenticatedUser, classId: string, subjectId: string) {
    const assignment = await this.scope(db, actor, classId, subjectId);
    const changed = await db.subjectTeacherAssignment.updateMany({ where: {
      id: assignment.id, classId, subjectId, isActive: true, ...live,
      ...(actor.role === UserRole.ADMIN ? {} : { teacherId: actor.id }),
    }, data: { updatedAt: new Date() } });
    if (changed.count !== 1) throw new ConflictException('Phân công điểm danh vừa thay đổi');
  }

  private async sessionForActor(db: Db, id: string, actor: AuthenticatedUser) {
    const session = await db.attendanceSession.findUnique({ where: { id } });
    if (!session) throw new NotFoundException('Không tìm thấy lần điểm danh');
    if (session.courseOfferingId) throw new NotFoundException('Điểm danh Course chưa được chuyển đổi');
    await this.scope(db, actor, session.classId, session.subjectId);
    return session;
  }

  private async atomic<T>(work: (db: Prisma.TransactionClient) => Promise<T>): Promise<T> {
    try {
      return await this.prisma.$transaction(work);
    } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2034')
        throw new ConflictException('Buổi điểm danh vừa được cập nhật; vui lòng tải lại trước khi lưu hoặc chốt');
      throw error;
    }
  }

  private async lockSession(db: Prisma.TransactionClient, id: string, actor: AuthenticatedUser,
    status: AttendanceSessionStatus, version: AttendanceVersionDto) {
    const session = await this.sessionForActor(db, id, actor);
    if (!version || Date.parse(version.expectedUpdatedAt) !== session.updatedAt.getTime() ||
      version.expectedReopenedCount !== session.reopenedCount)
      throw new ConflictException('Buổi điểm danh đã thay đổi ở tab khác; tải lại và kiểm tra trước khi lưu hoặc chốt');
    await this.writableTerm(db, session.termId, session.classId, session.sessionDate, true);
    await requireWritableExamTerm(db, session.termId, true, 'GRADE');
    await this.touchScope(db, actor, session.classId, session.subjectId);
    if (session.status !== status) throw new ConflictException('Trạng thái buổi điểm danh đã thay đổi; vui lòng tải lại');
    // Every save/lifecycle transaction must write this shared document before
    // reading marks; otherwise save and finalize can commit disjoint writes.
    // Reuse the timestamp as a strictly increasing version, even within 1 ms.
    const updatedAt = new Date(Math.max(Date.now(), session.updatedAt.getTime() + 1));
    const changed = await db.attendanceSession.updateMany({ where: {
      id, status, updatedAt: session.updatedAt, reopenedCount: session.reopenedCount,
    }, data: { updatedAt } });
    if (changed.count !== 1)
      throw new ConflictException('Buổi điểm danh vừa được cập nhật; vui lòng tải lại trước khi lưu hoặc chốt');
    return { ...session, updatedAt };
  }

  async list(classId: string, query: AttendanceSessionsQueryDto, actor: AuthenticatedUser) {
    await this.scope(this.prisma, actor, classId, query.subjectId);
    return this.prisma.attendanceSession.findMany({ where: { classId, subjectId: query.subjectId,
      ...(query.date ? { sessionDate: dateOnly(query.date) } : {}) },
      include: { _count: { select: { recipients: true, records: true } } },
      orderBy: [{ sessionDate: 'desc' }, { startTime: 'asc' }, { createdAt: 'asc' }], take: 100 });
  }

  async create(classId: string, dto: CreateAttendanceSessionDto, actor: AuthenticatedUser) {
    const day = dateOnly(dto.date);
    const selectedSlot = slot(dto);
    if (dto.status && dto.status !== 'DRAFT' && dto.status !== 'OPEN')
      throw new BadRequestException('Trạng thái tạo lần điểm danh không hợp lệ');
    try {
      return await this.atomic(async (db) => {
        const assignment = await this.scope(db, actor, classId, dto.subjectId);
        const schoolClass = await db.schoolClass.findUniqueOrThrow({ where: { id: classId } });
        const candidateTerms = await db.term.findMany({ where: { academicYearId: schoolClass.academicYearId, ...live } });
        const candidates = candidateTerms.filter((term) => dto.date >= localDay(term.startsAt) &&
          dto.date <= localDay(term.endsAt));
        if (!candidates.length) throw new BadRequestException('Không tìm thấy học kỳ cho ngày điểm danh');
        const term = dto.termId ? candidates.find((item) => item.id === dto.termId) :
          candidates.length === 1 ? candidates[0] : undefined;
        if (!term) throw new BadRequestException('Nhiều học kỳ trùng ngày; cần chọn đúng học kỳ');
        await this.writableTerm(db, term.id, classId, day);
        await requireWritableExamTerm(db, term.id, true, 'PLAN');
        await this.touchScope(db, actor, classId, dto.subjectId);
        const duplicate = await db.attendanceSession.findFirst({ where: { classId,
          subjectId: dto.subjectId, sessionDate: day, slotKey: selectedSlot.key }, select: { id: true } });
        if (duplicate) throw new ConflictException('Lần điểm danh cùng lớp, môn, ngày và ca đã tồn tại');
        const { toExclusiveUtc } = attendanceDayRange(dto.date);
        const enrollments = await db.classStudentEnrollment.findMany({ where: {
          classId, isActive: true, joinedAt: { lt: toExclusiveUtc }, ...live,
          student: { role: 'STUDENT', status: 'ACTIVE' },
        }, include: { student: { select: { id: true, fullName: true, accountName: true } } } });
        if (!enrollments.length) throw new BadRequestException('Không có học sinh hợp lệ để điểm danh');
        const session = await db.attendanceSession.create({ data: {
          classId, subjectId: dto.subjectId, termId: term.id, sessionDate: day,
          slotKey: selectedSlot.key, startTime: dto.startTime ?? null, endTime: dto.endTime ?? null,
          period: selectedSlot.period, label: selectedSlot.label,
          status: dto.status ?? 'OPEN', createdBy: actor.id,
        } });
        await db.attendanceSessionRecipient.createMany({ data: enrollments.map((row) => ({
          sessionId: session.id, studentId: row.studentId, enrollmentId: row.id,
          studentName: row.student.fullName, studentAccount: row.student.accountName,
        })) });
        if (session.status === 'OPEN') await db.attendanceAudit.create({ data: {
          sessionId: session.id, action: 'SESSION_OPENED', actorId: actor.id,
        } });
        return { ...session, recipientCount: enrollments.length, teacherId: assignment.teacherId };
      });
    } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2002')
        throw new ConflictException('Lần điểm danh cùng lớp, môn, ngày và ca đã tồn tại');
      throw error;
    }
  }

  async open(id: string, actor: AuthenticatedUser, version: AttendanceVersionDto) {
    return this.atomic(async (db) => {
      const session = await this.lockSession(db, id, actor, 'DRAFT', version);
      const changed = await db.attendanceSession.update({ where: { id }, data: { status: 'OPEN',
        updatedAt: session.updatedAt } });
      await db.attendanceAudit.create({ data: { sessionId: id, action: 'SESSION_OPENED', actorId: actor.id } });
      return changed;
    });
  }

  async detail(id: string, actor: AuthenticatedUser) {
    // Version and marks must come from one snapshot, not two different saves.
    return this.atomic(async (db) => {
      const session = await this.sessionForActor(db, id, actor);
      const [recipients, records] = await Promise.all([
        db.attendanceSessionRecipient.findMany({ where: { sessionId: id },
          orderBy: { studentName: 'asc' } }),
        db.attendanceRecord.findMany({ where: { sessionId: id } }),
      ]);
      const byStudent = new Map(records.map((row) => [row.studentId, row]));
      const students = recipients.map((recipient) => ({ id: recipient.studentId,
        fullName: recipient.studentName, accountName: recipient.studentAccount,
        assignedAt: recipient.assignedAt, attendance: byStudent.get(recipient.studentId) ?? null,
        status: byStudent.get(recipient.studentId)?.status ?? AttendanceStatus.NOT_MARKED }));
      const summary = Object.fromEntries(Object.values(AttendanceStatus).map((status) => [status,
        students.filter((student) => student.status === status).length]));
      return { session, students, summary };
    });
  }

  async save(id: string, dto: SaveAttendanceMarksDto, actor: AuthenticatedUser) {
    if (new Set(dto.records.map((row) => row.studentId)).size !== dto.records.length)
      throw new BadRequestException('Danh sách điểm danh có học sinh bị trùng');
    return this.atomic(async (db) => {
      const session = await this.lockSession(db, id, actor, 'OPEN', dto);
      const reason = dto.reason?.trim() ?? '';
      if (session.reopenedCount > 0 && reason.length < 3)
        throw new BadRequestException('Sửa sau khi mở lại cần lý do ít nhất 3 ký tự');
      const studentIds = dto.records.map((row) => row.studentId);
      const [recipients, existing] = await Promise.all([
        db.attendanceSessionRecipient.findMany({ where: { sessionId: id, studentId: { in: studentIds } },
          select: { studentId: true } }),
        db.attendanceRecord.findMany({ where: { sessionId: id, studentId: { in: studentIds } } }),
      ]);
      if (recipients.length !== studentIds.length)
        throw new ForbiddenException('Chỉ điểm danh học sinh trong audience đã chốt của buổi này');
      const byStudent = new Map(existing.map((row) => [row.studentId, row]));
      let changed = 0;
      for (const entry of dto.records) {
        const previous = byStudent.get(entry.studentId);
        const note = entry.note?.trim() ?? '';
        if (!previous && entry.status === 'NOT_MARKED' && !note) continue;
        if (previous && previous.status === entry.status && previous.note === note) continue;
        const now = new Date();
        if (previous) await db.attendanceRecord.update({ where: { id: previous.id }, data: {
          status: entry.status, note, updatedBy: actor.id,
        } });
        else await db.attendanceRecord.create({ data: {
          id: recordId(id, entry.studentId), sessionId: id, classId: session.classId,
          subjectId: session.subjectId, sessionDate: session.sessionDate, teacherId: actor.id,
          studentId: entry.studentId, status: entry.status, note, markedBy: actor.id,
          markedAt: now, updatedBy: actor.id,
        } });
        await db.attendanceAudit.create({ data: {
          sessionId: id, studentId: entry.studentId,
          action: previous ? 'MARK_UPDATED' : 'MARK_CREATED',
          oldStatus: previous?.status ?? AttendanceStatus.NOT_MARKED, newStatus: entry.status,
          oldNote: previous?.note ?? '', newNote: note, actorId: actor.id, reason,
        } });
        changed++;
      }
      return { sessionId: id, changed, unchanged: dto.records.length - changed,
        updatedAt: session.updatedAt, reopenedCount: session.reopenedCount };
    });
  }

  async finalize(id: string, actor: AuthenticatedUser, version: AttendanceVersionDto) {
    return this.atomic(async (db) => {
      const session = await this.lockSession(db, id, actor, 'OPEN', version);
      const recipients = await db.attendanceSessionRecipient.findMany({ where: { sessionId: id }, select: { studentId: true } });
      if (!recipients.length) throw new ConflictException('Buổi điểm danh chưa có danh sách học sinh');
      const records = await db.attendanceRecord.findMany({ where: { sessionId: id,
        studentId: { in: recipients.map((row) => row.studentId) } }, select: { studentId: true, status: true } });
      const valid = new Set<AttendanceStatus>(Object.values(AttendanceStatus).filter((status) => status !== 'NOT_MARKED'));
      // Count evidence per recipient, not total rows: orphan/duplicate marks
      // must never compensate for a student who has not been marked.
      const marked = new Set(records.filter((row) => valid.has(row.status)).map((row) => row.studentId));
      const missing = recipients.filter((row) => !marked.has(row.studentId)).length;
      if (missing) throw new ConflictException(`Còn ${missing} học sinh chưa được điểm danh`);
      const now = new Date();
      const changed = await db.attendanceSession.update({ where: { id }, data: {
        status: 'FINALIZED', finalizedAt: now, finalizedBy: actor.id, updatedAt: session.updatedAt,
      } });
      await db.attendanceAudit.create({ data: { sessionId: id, action: 'SESSION_FINALIZED', actorId: actor.id } });
      return changed;
    });
  }

  async reopen(id: string, dto: ReopenAttendanceDto, actor: AuthenticatedUser) {
    return this.atomic(async (db) => {
      const session = await this.lockSession(db, id, actor, 'FINALIZED', dto);
      const reason = dto.reason.trim();
      if (reason.length < 3) throw new BadRequestException('Cần lý do mở lại');
      const changed = await db.attendanceSession.update({ where: { id }, data: {
        status: 'OPEN', reopenedCount: { increment: 1 }, updatedAt: session.updatedAt,
      } });
      await db.attendanceAudit.create({ data: { sessionId: id, action: 'SESSION_REOPENED',
        actorId: actor.id, reason } });
      return changed;
    });
  }

  async audit(id: string, actor: AuthenticatedUser) {
    await this.sessionForActor(this.prisma, id, actor);
    return this.prisma.attendanceAudit.findMany({ where: { sessionId: id }, orderBy: { createdAt: 'asc' } });
  }

  async mine(actor: AuthenticatedUser, query: AttendanceHistoryQueryDto) {
    if (actor.role !== UserRole.STUDENT) throw new ForbiddenException('Chỉ học sinh xem lịch sử của mình');
    return this.history(actor.id, query);
  }

  async child(parent: AuthenticatedUser, studentId: string, query: AttendanceHistoryQueryDto) {
    if (parent.role !== UserRole.PARENT) throw new ForbiddenException('Chỉ phụ huynh xem điểm danh con');
    const link = await this.prisma.parentStudentLink.findFirst({ where: { parentId: parent.id,
      studentId, status: 'ACTIVE', student: { role: 'STUDENT', ...live } } });
    if (!link) throw new ForbiddenException('Không có liên kết ACTIVE với học sinh này');
    return this.history(studentId, query);
  }

  private async history(studentId: string, query: AttendanceHistoryQueryDto) {
    const recipients = await this.prisma.attendanceSessionRecipient.findMany({ where: { studentId },
      select: { sessionId: true } });
    const sessions = await this.prisma.attendanceSession.findMany({ where: {
      id: { in: recipients.map((row) => row.sessionId) }, OR: [
        { status: 'FINALIZED' }, { status: 'OPEN', reopenedCount: { gt: 0 } },
      ],
      ...(query.termId ? { termId: query.termId } : {}),
      ...(query.subjectId ? { subjectId: query.subjectId } : {}),
    }, orderBy: [{ sessionDate: 'desc' }, { startTime: 'desc' }], take: Math.min(query.limit ?? 50, 100) });
    const legacyWhere: Prisma.AttendanceRecordWhereInput = { studentId,
      OR: [{ sessionId: null }, { sessionId: { isSet: false } }],
      ...(query.subjectId ? { subjectId: query.subjectId } : {}),
    };
    const [marks, legacy] = await Promise.all([
      this.prisma.attendanceRecord.findMany({ where: { sessionId: { in: sessions.filter((row) => row.status === 'FINALIZED').map((row) => row.id) }, studentId } }),
      query.termId ? Promise.resolve([]) : this.prisma.attendanceRecord.findMany({ where: legacyWhere,
        orderBy: { sessionDate: 'desc' }, take: Math.min(query.limit ?? 50, 100) }),
    ]);
    const [classes, subjects, terms] = await Promise.all([
      this.prisma.schoolClass.findMany({ where: { id: { in: [...new Set([
        ...sessions.map((row) => row.classId), ...legacy.map((row) => row.classId),
      ])] } },
        select: { id: true, code: true, name: true } }),
      this.prisma.subject.findMany({ where: { id: { in: [...new Set([
        ...sessions.map((row) => row.subjectId), ...legacy.map((row) => row.subjectId),
      ])] } },
        select: { id: true, name: true, vietnameseName: true } }),
      this.prisma.term.findMany({ where: { id: { in: [...new Set(sessions.map((row) => row.termId))] } },
        select: { id: true, name: true } }),
    ]);
    const classById = new Map(classes.map((row) => [row.id, row]));
    const subjectById = new Map(subjects.map((row) => [row.id, row]));
    const termById = new Map(terms.map((row) => [row.id, row]));
    const markBySession = new Map(marks.map((row) => [row.sessionId, row]));
    const current = sessions.map((session) => ({
      id: markBySession.get(session.id)?.id ?? session.id, sessionId: session.id,
      classId: session.classId, subjectId: session.subjectId, termId: session.termId,
      sessionDate: session.sessionDate, startTime: session.startTime, endTime: session.endTime,
      period: session.period, label: session.label, status: session.status === 'OPEN' ? 'UNDER_REVIEW' : markBySession.get(session.id)?.status ?? 'NOT_MARKED',
      note: markBySession.get(session.id)?.note ?? '', markedAt: markBySession.get(session.id)?.markedAt ?? null,
      legacy: false, class: classById.get(session.classId) ?? null,
      subject: subjectById.get(session.subjectId) ?? null,
      term: termById.get(session.termId) ?? null,
    }));
    const old = legacy.map((row) => ({ id: row.id, sessionId: null, classId: row.classId,
      subjectId: row.subjectId, termId: null, sessionDate: row.sessionDate,
      startTime: null, endTime: null, period: null, label: null, status: row.status,
      note: row.note ?? '', markedAt: row.markedAt, legacy: true,
      class: classById.get(row.classId) ?? null, subject: subjectById.get(row.subjectId) ?? null,
      term: null }));
    return [...current, ...old].sort((a, b) => b.sessionDate.getTime() - a.sessionDate.getTime())
      .slice(0, Math.min(query.limit ?? 50, 100));
  }
}
