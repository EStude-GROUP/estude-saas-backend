import { createHash } from 'node:crypto';
import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import {
  CourseEnrollmentMode,
  CourseOfferingStatus,
  CourseTeacherRole,
  Prisma,
} from '@prisma/client';
import { PrismaService } from '../../database/prisma.service';
import { AuthenticatedUser } from '../../common/interfaces/authenticated-user.interface';
import { UserRole } from '../../common/enums/user-role.enum';
import { UserStatus } from '../../common/enums/user-status.enum';
import {
  AssignCourseTeacherDto,
  CreateCourseOfferingDto,
  EnrollCourseStudentDto,
  UpdateCourseOfferingDto,
} from './course.dto';

type Db = Prisma.TransactionClient;
const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const activeTeacher = { OR: [{ effectiveTo: null }, { effectiveTo: { isSet: false } }] };
const objectId = /^[a-f\d]{24}$/i;

@Injectable()
export class CourseService {
  constructor(private readonly prisma: PrismaService) {}

  private assertId(id: string) {
    if (!objectId.test(id)) throw new BadRequestException('ID không hợp lệ');
  }

  private assertAdmin(actor: AuthenticatedUser) {
    if (actor.role !== UserRole.ADMIN) throw new ForbiddenException('Chỉ Admin được cấu hình Course');
  }

  private assertPrepared() {
    if (process.env.COURSE_OFFERING_DB_PREPARED !== 'true')
      throw new ConflictException('Course chưa được chuẩn bị trên DB; không cho phép ghi');
  }

  readiness() {
    return { dbPrepared: process.env.COURSE_OFFERING_DB_PREPARED === 'true',
      cutoverReady: process.env.COURSE_OFFERING_CUTOVER_READY === 'true' };
  }

  private async course(id: string, db: Db = this.prisma) {
    this.assertId(id);
    const row = await db.courseOffering.findUnique({ where: { id } });
    if (!row) throw new NotFoundException('Không tìm thấy lớp môn học');
    return row;
  }

  private async context(termId: string, classId: string, subjectId: string, db: Db = this.prisma) {
    const [term, schoolClass, subject] = await Promise.all([
      db.term.findFirst({ where: { id: termId, ...live } }),
      db.schoolClass.findFirst({ where: { id: classId, isActive: true, ...live } }),
      db.subject.findFirst({ where: { id: subjectId, isActive: true, ...live } }),
    ]);
    if (!term || !schoolClass || !subject) throw new BadRequestException('Term, Class hoặc Subject không hợp lệ');
    if (term.academicYearId !== schoolClass.academicYearId)
      throw new BadRequestException('Term và Class phải cùng năm học');
    const year = await db.academicYear.findFirst({ where: { id: term.academicYearId, ...live } });
    if (!year || year.status === 'COMPLETED') throw new BadRequestException('Năm học không hợp lệ');
    return { term, schoolClass, subject, year };
  }

  private async assertViewer(actor: AuthenticatedUser, id: string) {
    if (actor.role === UserRole.ADMIN) return;
    if (actor.role === UserRole.TEACHER) {
      const assigned = await this.prisma.courseTeacherAssignment.findFirst({
        where: { courseOfferingId: id, teacherId: actor.id, ...activeTeacher }, select: { id: true },
      });
      if (assigned) return;
    }
    if (actor.role === UserRole.STUDENT) {
      const [course, enrollment] = await Promise.all([
        this.course(id),
        this.prisma.courseEnrollment.findFirst({
          where: { courseOfferingId: id, studentId: actor.id, status: 'ACTIVE' }, select: { id: true },
        }),
      ]);
      if (course.status === CourseOfferingStatus.OPEN && enrollment) return;
    }
    throw new NotFoundException('Không tìm thấy lớp môn học được truy cập');
  }

  private async project(rows: Awaited<ReturnType<Db['courseOffering']['findMany']>>) {
    if (!rows.length) return [];
    const [classes, subjects, terms, activeTeachers, activeEnrollments] = await Promise.all([
      this.prisma.schoolClass.findMany({ where: { id: { in: [...new Set(rows.map((r) => r.primaryClassId))] } },
        select: { id: true, code: true, name: true } }),
      this.prisma.subject.findMany({ where: { id: { in: [...new Set(rows.map((r) => r.subjectId))] } },
        select: { id: true, code: true, name: true, vietnameseName: true } }),
      this.prisma.term.findMany({ where: { id: { in: [...new Set(rows.map((r) => r.termId))] } },
        select: { id: true, name: true, status: true } }),
      this.prisma.courseTeacherAssignment.findMany({
        where: { courseOfferingId: { in: rows.map((r) => r.id) }, ...activeTeacher },
        select: { courseOfferingId: true, teacherId: true, role: true },
      }),
      this.prisma.courseEnrollment.findMany({
        where: { courseOfferingId: { in: rows.map((r) => r.id) }, status: 'ACTIVE' },
        select: { courseOfferingId: true },
      }),
    ]);
    const byId = <T extends { id: string }>(values: T[]) => new Map(values.map((v) => [v.id, v]));
    const classById = byId(classes);
    const subjectById = byId(subjects);
    const termById = byId(terms);
    const enrollmentCounts = new Map<string, number>();
    for (const enrollment of activeEnrollments)
      enrollmentCounts.set(enrollment.courseOfferingId, (enrollmentCounts.get(enrollment.courseOfferingId) ?? 0) + 1);
    return rows.map((row) => {
      const schoolClass = classById.get(row.primaryClassId);
      const subject = subjectById.get(row.subjectId);
      const term = termById.get(row.termId);
      return { ...row, schoolClass, subject, term,
        displayName: row.displayNameOverride ?? [subject?.vietnameseName || subject?.name, schoolClass?.name, term?.name]
          .filter(Boolean).join(' - '),
        readyForOpen: process.env.COURSE_OFFERING_DB_PREPARED === 'true' &&
          process.env.COURSE_OFFERING_CUTOVER_READY === 'true',
        activeTeachers: activeTeachers.filter((t) => t.courseOfferingId === row.id),
        activeStudentCount: enrollmentCounts.get(row.id) ?? 0 };
    });
  }

  async list(actor: AuthenticatedUser) {
    let ids: string[] | undefined;
    if (actor.role === UserRole.TEACHER) {
      const assignments = await this.prisma.courseTeacherAssignment.findMany({
        where: { teacherId: actor.id, ...activeTeacher }, select: { courseOfferingId: true },
      });
      ids = assignments.map((row) => row.courseOfferingId);
    } else if (actor.role === UserRole.STUDENT) {
      const enrollments = await this.prisma.courseEnrollment.findMany({
        where: { studentId: actor.id, status: 'ACTIVE' }, select: { courseOfferingId: true },
      });
      ids = enrollments.map((row) => row.courseOfferingId);
    } else this.assertAdmin(actor);
    if (ids && !ids.length) return [];
    const rows = await this.prisma.courseOffering.findMany({
      where: { ...(ids ? { id: { in: ids } } : {}),
        ...(actor.role === UserRole.STUDENT ? { status: CourseOfferingStatus.OPEN } : {}),
        ...(actor.role === UserRole.TEACHER ? { status: { not: CourseOfferingStatus.ARCHIVED } } : {}) },
      orderBy: { createdAt: 'desc' }, take: 200,
    });
    return this.project(rows);
  }

  async studentHistory(actor: AuthenticatedUser) {
    if (actor.role !== UserRole.STUDENT) throw new ForbiddenException('Chỉ học sinh xem lịch sử Course của mình');
    const enrollments = await this.prisma.courseEnrollment.findMany({
      where: { studentId: actor.id }, select: { courseOfferingId: true, status: true },
    });
    if (!enrollments.length) return [];
    const activeIds = new Set(enrollments.filter((row) => row.status === 'ACTIVE').map((row) => row.courseOfferingId));
    const rows = await this.prisma.courseOffering.findMany({ where: {
      id: { in: [...new Set(enrollments.map((row) => row.courseOfferingId))] },
      status: { in: [CourseOfferingStatus.OPEN, CourseOfferingStatus.CLOSED, CourseOfferingStatus.ARCHIVED] },
    }, orderBy: { createdAt: 'desc' }, take: 200 });
    return this.project(rows.filter((row) => row.status !== CourseOfferingStatus.OPEN || !activeIds.has(row.id)));
  }

  async get(actor: AuthenticatedUser, id: string) {
    await this.assertViewer(actor, id);
    const row = await this.course(id);
    return (await this.project([row]))[0];
  }

  async members(actor: AuthenticatedUser, id: string) {
    await this.course(id);
    if (actor.role !== UserRole.ADMIN) {
      if (actor.role !== UserRole.TEACHER) throw new ForbiddenException('Không có quyền xem thành viên Course');
      const active = await this.prisma.courseTeacherAssignment.findFirst({ where: {
        courseOfferingId: id, teacherId: actor.id, ...activeTeacher,
      } });
      if (!active) throw new NotFoundException('Không tìm thấy Course được phân công');
    }
    const [teachers, enrollments] = await Promise.all([
      this.prisma.courseTeacherAssignment.findMany({ where: { courseOfferingId: id },
        orderBy: { effectiveFrom: 'desc' } }),
      this.prisma.courseEnrollment.findMany({ where: { courseOfferingId: id },
        orderBy: { enrolledAt: 'desc' } }),
    ]);
    const users = await this.prisma.user.findMany({ where: { id: { in: [...new Set([
      ...teachers.map((row) => row.teacherId), ...enrollments.map((row) => row.studentId),
    ])] } }, select: { id: true, fullName: true, accountName: true, status: true } });
    const userById = new Map(users.map((row) => [row.id, row]));
    return {
      teachers: teachers.map((row) => ({ ...row, user: userById.get(row.teacherId) ?? null })),
      enrollments: enrollments.map((row) => ({ ...row, user: userById.get(row.studentId) ?? null })),
    };
  }

  async create(actor: AuthenticatedUser, dto: CreateCourseOfferingDto) {
    this.assertAdmin(actor);
    this.assertPrepared();
    const sectionKey = dto.sectionKey?.trim().toUpperCase() ?? 'MAIN';
    const displayNameOverride = dto.displayNameOverride?.trim() || null;
    const { term, schoolClass } = await this.context(dto.termId, dto.primaryClassId, dto.subjectId);
    const id = createHash('sha256').update(JSON.stringify([
      dto.termId, dto.primaryClassId, dto.subjectId, sectionKey,
    ])).digest('hex').slice(0, 24);
    try {
      return await this.prisma.$transaction(async (db) => {
        const existing = await db.courseOffering.findUnique({ where: { id } });
        if (existing) throw new ConflictException('Lớp môn học/nhóm này đã tồn tại trong học kỳ');
        const course = await db.courseOffering.create({ data: {
          id, academicYearId: schoolClass.academicYearId, termId: term.id,
          primaryClassId: schoolClass.id, subjectId: dto.subjectId, sectionKey,
          displayNameOverride, enrollmentMode: dto.enrollmentMode,
          status: CourseOfferingStatus.DRAFT, createdById: actor.id,
        } });
        await db.courseOfferingAudit.create({ data: {
          courseOfferingId: id, actorId: actor.id, action: 'CREATED', after: {
            termId: term.id, primaryClassId: schoolClass.id, subjectId: dto.subjectId,
            sectionKey, enrollmentMode: dto.enrollmentMode,
          },
        } });
        return course;
      });
    } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2002')
        throw new ConflictException('Lớp môn học/nhóm này đã tồn tại trong học kỳ');
      throw error;
    }
  }

  async update(actor: AuthenticatedUser, id: string, dto: UpdateCourseOfferingDto) {
    this.assertAdmin(actor);
    this.assertPrepared();
    return this.prisma.$transaction(async (db) => {
      const course = await this.course(id, db);
      if (course.status !== CourseOfferingStatus.DRAFT)
        throw new ConflictException('Chỉ được sửa thông tin Course khi còn DRAFT');
      const title = dto.displayNameOverride?.trim() || null;
      const updated = await db.courseOffering.update({ where: { id },
        data: { displayNameOverride: title, revision: { increment: 1 } } });
      await db.courseOfferingAudit.create({ data: { courseOfferingId: id, actorId: actor.id,
        action: 'UPDATED', before: { displayNameOverride: course.displayNameOverride },
        after: { displayNameOverride: title } } });
      return updated;
    });
  }

  private async assertTeacher(teacherId: string, db: Db) {
    const teacher = await db.user.findFirst({ where: {
      id: teacherId, role: UserRole.TEACHER, status: UserStatus.ACTIVE, ...live,
    }, select: { id: true } });
    if (!teacher) throw new BadRequestException('Giáo viên không tồn tại hoặc không hoạt động');
  }

  private async lockClassRoster(classId: string, db: Db) {
    // Serialize OPEN/explicit enrollment with joins and transfers. A Mongo
    // transaction touching the same Class document will write-conflict.
    await db.schoolClass.update({ where: { id: classId }, data: { courseRosterRevision: { increment: 1 } } });
  }

  async assignTeacher(actor: AuthenticatedUser, id: string, dto: AssignCourseTeacherDto) {
    this.assertAdmin(actor);
    this.assertPrepared();
    return this.prisma.$transaction(async (db) => {
      const course = await this.course(id, db);
      if (course.status === CourseOfferingStatus.ARCHIVED)
        throw new ConflictException('Course đã lưu trữ');
      await db.courseOffering.update({ where: { id }, data: { revision: { increment: 1 } } });
      await this.assertTeacher(dto.teacherId, db);
      const current = await db.courseTeacherAssignment.findMany({
        where: { courseOfferingId: id, ...activeTeacher },
      });
      if (current.some((row) => row.teacherId === dto.teacherId))
        throw new ConflictException('Giáo viên đã được phân công vào Course');
      if (dto.role === CourseTeacherRole.PRIMARY_TEACHER &&
        current.some((row) => row.role === CourseTeacherRole.PRIMARY_TEACHER))
        throw new ConflictException('Course đã có giáo viên chính; dùng thao tác thay thế');
      const row = await db.courseTeacherAssignment.create({ data: {
        courseOfferingId: id, teacherId: dto.teacherId, role: dto.role,
        assignedById: actor.id, effectiveFrom: new Date(), effectiveTo: null,
      } });
      await db.courseOfferingAudit.create({ data: { courseOfferingId: id, actorId: actor.id,
        action: 'TEACHER_ASSIGNED', after: { teacherId: dto.teacherId, role: dto.role } } });
      return row;
    });
  }

  async replacePrimary(actor: AuthenticatedUser, id: string, teacherId: string) {
    this.assertAdmin(actor);
    this.assertPrepared();
    this.assertId(teacherId);
    return this.prisma.$transaction(async (db) => {
      const course = await this.course(id, db);
      if (course.status === CourseOfferingStatus.ARCHIVED)
        throw new ConflictException('Course đã lưu trữ');
      await db.courseOffering.update({ where: { id }, data: { revision: { increment: 1 } } });
      await this.assertTeacher(teacherId, db);
      const current = await db.courseTeacherAssignment.findMany({ where: {
        courseOfferingId: id, ...activeTeacher,
      } });
      const oldPrimary = current.find((row) => row.role === CourseTeacherRole.PRIMARY_TEACHER);
      if (oldPrimary?.teacherId === teacherId) return oldPrimary;
      const sameTeacher = current.find((row) => row.teacherId === teacherId);
      const now = new Date();
      for (const old of [oldPrimary, sameTeacher].filter((value) => value !== undefined))
        await db.courseTeacherAssignment.update({ where: { id: old.id },
          data: { effectiveTo: now, endedById: actor.id } });
      const next = await db.courseTeacherAssignment.create({ data: {
        courseOfferingId: id, teacherId, role: CourseTeacherRole.PRIMARY_TEACHER,
        effectiveFrom: now, effectiveTo: null, assignedById: actor.id,
      } });
      await db.courseOfferingAudit.create({ data: { courseOfferingId: id, actorId: actor.id,
        action: 'PRIMARY_REPLACED', before: { teacherId: oldPrimary?.teacherId ?? null },
        after: { teacherId } } });
      return next;
    });
  }

  async endTeacher(actor: AuthenticatedUser, id: string, teacherId: string) {
    this.assertAdmin(actor);
    this.assertPrepared();
    this.assertId(teacherId);
    return this.prisma.$transaction(async (db) => {
      const course = await this.course(id, db);
      await db.courseOffering.update({ where: { id }, data: { revision: { increment: 1 } } });
      const row = await db.courseTeacherAssignment.findFirst({ where: {
        courseOfferingId: id, teacherId, ...activeTeacher,
      } });
      if (!row) throw new NotFoundException('Không có phân công đang hoạt động');
      if (course.status === CourseOfferingStatus.OPEN && row.role === CourseTeacherRole.PRIMARY_TEACHER)
        throw new ConflictException('Phải thay giáo viên chính trước khi kết thúc phân công');
      const ended = await db.courseTeacherAssignment.update({ where: { id: row.id },
        data: { effectiveTo: new Date(), endedById: actor.id } });
      await db.courseOfferingAudit.create({ data: { courseOfferingId: id, actorId: actor.id,
        action: 'TEACHER_ENDED', before: { teacherId, role: row.role } } });
      return ended;
    });
  }

  async enroll(actor: AuthenticatedUser, id: string, dto: EnrollCourseStudentDto) {
    this.assertAdmin(actor);
    this.assertPrepared();
    return this.prisma.$transaction(async (db) => {
      const course = await this.course(id, db);
      if (course.enrollmentMode !== CourseEnrollmentMode.MANUAL)
        throw new ConflictException('CLASS_ROSTER được đồng bộ từ danh sách lớp');
      if (course.status !== CourseOfferingStatus.DRAFT && course.status !== CourseOfferingStatus.OPEN)
        throw new ConflictException('Course đã đóng hoặc lưu trữ');
      await this.lockClassRoster(course.primaryClassId, db);
      await db.courseOffering.update({ where: { id }, data: { revision: { increment: 1 } } });
      const source = await db.classStudentEnrollment.findFirst({ where: {
        classId: course.primaryClassId, studentId: dto.studentId, isActive: true, ...live,
        student: { role: UserRole.STUDENT, status: UserStatus.ACTIVE },
      } });
      if (!source) throw new BadRequestException('Học sinh phải đang thuộc lớp của Course');
      const existing = await db.courseEnrollment.findFirst({ where: {
        courseOfferingId: id, studentId: dto.studentId, status: 'ACTIVE',
      } });
      if (existing) return existing;
      const row = await db.courseEnrollment.create({ data: {
        courseOfferingId: id, studentId: dto.studentId, status: 'ACTIVE',
        enrollmentSource: CourseEnrollmentMode.MANUAL,
        sourceClassEnrollmentId: source.id, assignedById: actor.id,
      } });
      await db.courseOfferingAudit.create({ data: { courseOfferingId: id, actorId: actor.id,
        action: 'STUDENT_ENROLLED', after: { studentId: dto.studentId, enrollmentId: row.id } } });
      return row;
    });
  }

  async withdraw(actor: AuthenticatedUser, id: string, studentId: string) {
    this.assertAdmin(actor);
    this.assertPrepared();
    this.assertId(studentId);
    return this.prisma.$transaction(async (db) => {
      await this.course(id, db);
      await db.courseOffering.update({ where: { id }, data: { revision: { increment: 1 } } });
      const row = await db.courseEnrollment.findFirst({ where: {
        courseOfferingId: id, studentId, status: 'ACTIVE',
      } });
      if (!row) throw new NotFoundException('Học sinh không có enrollment đang hoạt động');
      const withdrawn = await db.courseEnrollment.update({ where: { id: row.id },
        data: { status: 'WITHDRAWN', withdrawnAt: new Date(), withdrawnById: actor.id } });
      await db.courseOfferingAudit.create({ data: { courseOfferingId: id, actorId: actor.id,
        action: 'STUDENT_WITHDRAWN', before: { studentId, enrollmentId: row.id } } });
      return withdrawn;
    });
  }

  async transition(actor: AuthenticatedUser, id: string, target: CourseOfferingStatus, reason?: string) {
    this.assertAdmin(actor);
    this.assertPrepared();
    return this.prisma.$transaction(async (db) => {
      const course = await this.course(id, db);
      const expected: Record<CourseOfferingStatus, CourseOfferingStatus | null> = {
        DRAFT: null, OPEN: CourseOfferingStatus.DRAFT,
        CLOSED: CourseOfferingStatus.OPEN, ARCHIVED: CourseOfferingStatus.CLOSED,
      };
      if (course.status !== expected[target]) throw new ConflictException('Chuyển trạng thái Course không hợp lệ');
      if (target === CourseOfferingStatus.OPEN) {
        const { term } = await this.context(course.termId, course.primaryClassId, course.subjectId, db);
        if (term.status !== 'ACTIVE') throw new ConflictException('Chỉ mở Course khi Term đang ACTIVE');
        const primary = await db.courseTeacherAssignment.findFirst({ where: {
          courseOfferingId: id, role: CourseTeacherRole.PRIMARY_TEACHER, ...activeTeacher,
        } });
        if (!primary) throw new ConflictException('Course cần một giáo viên chính đang hoạt động');
        await this.assertTeacher(primary.teacherId, db);
        // Existing content, activities, grades and attendance still resolve by Class/Subject.
        // Do not expose a Course to students before those consumers are cut over.
        if (process.env.COURSE_OFFERING_CUTOVER_READY !== 'true')
          throw new ConflictException('Chưa thể mở Course trước khi hoàn tất chuyển Content, Assignment, Exam, Gradebook, Progress và Attendance');
      }
      if (target === CourseOfferingStatus.OPEN) await this.lockClassRoster(course.primaryClassId, db);
      await db.courseOffering.update({ where: { id }, data: { revision: { increment: 1 } } });
      if (target === CourseOfferingStatus.OPEN && course.enrollmentMode === CourseEnrollmentMode.CLASS_ROSTER) {
        const roster = await db.classStudentEnrollment.findMany({ where: {
          classId: course.primaryClassId, isActive: true, ...live,
          student: { role: UserRole.STUDENT, status: UserStatus.ACTIVE },
        }, select: { id: true, studentId: true } });
        const existing = await db.courseEnrollment.findMany({ where: {
          courseOfferingId: id, status: 'ACTIVE',
        }, select: { studentId: true } });
        const activeIds = new Set(existing.map((row) => row.studentId));
        const missing = roster.filter((row) => !activeIds.has(row.studentId));
        if (missing.length) await db.courseEnrollment.createMany({ data: missing.map((row) => ({
          courseOfferingId: id, studentId: row.studentId, status: 'ACTIVE',
          enrollmentSource: CourseEnrollmentMode.CLASS_ROSTER, sourceClassEnrollmentId: row.id,
          assignedById: actor.id,
        })) });
      }
      const now = new Date();
      const updated = await db.courseOffering.update({ where: { id }, data: {
        status: target,
        ...(target === CourseOfferingStatus.OPEN ? { openedAt: now } : {}),
        ...(target === CourseOfferingStatus.CLOSED ? { closedAt: now } : {}),
        ...(target === CourseOfferingStatus.ARCHIVED ? { archivedAt: now } : {}),
      } });
      await db.courseOfferingAudit.create({ data: { courseOfferingId: id, actorId: actor.id,
        action: `STATUS_${target}`, reason: reason?.trim(),
        before: { status: course.status }, after: { status: target } } });
      return updated;
    });
  }
}
