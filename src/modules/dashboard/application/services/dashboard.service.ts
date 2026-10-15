import { Injectable } from '@nestjs/common';
import {
  AttemptStatus,
  Prisma,
  UserRole as PrismaUserRole,
  UserStatus,
} from '@prisma/client';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../../database/prisma.service';
import { ASSIGNED_EXAM_WHERE, isAssignedExamRecord } from '../../../assessment/domain/assigned-exam';

type DashboardTone = 'brand' | 'cyan' | 'emerald' | 'amber' | 'rose' | 'violet';
type AttentionSeverity = 'info' | 'warning' | 'critical';

export interface DashboardOverview {
  role: UserRole.ADMIN | UserRole.TEACHER;
  generatedAt: string;
  academicContext: {
    academicYear: string | null;
    term: string | null;
  };
  metrics: Array<{
    key: string;
    label: string;
    value: number;
    helper: string;
    tone: DashboardTone;
  }>;
  growth: Array<{
    label: string;
    students: number;
    teachers: number;
  }>;
  attention: Array<{
    key: string;
    title: string;
    description: string;
    count: number;
    href: string;
    severity: AttentionSeverity;
  }>;
  coverage: Array<{
    id: string;
    code: string;
    name: string;
    students: number;
    assignments: number;
  }>;
  recentActivity: Array<{
    id: string;
    title: string;
    description: string;
    occurredAt: string;
    href: string;
    category: 'user' | 'exam';
  }>;
  upcomingExams: Array<{
    id: string;
    title: string;
    subjectName: string;
    className: string;
    startsAt: string;
    endsAt: string;
  }>;
}

@Injectable()
export class DashboardService {
  constructor(private readonly prisma: PrismaService) {}

  async getOverview(user: AuthenticatedUser): Promise<DashboardOverview> {
    const academicYear = await this.prisma.academicYear.findFirst({
      where: { status: 'ACTIVE', deletedAt: null }, select: { id: true, name: true },
    });
    const term = academicYear ? await this.prisma.term.findFirst({
      where: { academicYearId: academicYear.id, status: 'ACTIVE', deletedAt: null }, select: { name: true },
    }) : null;
    const academicContext = {
      academicYear: academicYear?.name ?? null,
      term: term?.name ?? null,
    };

    return user.permissions?.includes('dashboard.view_all')
      ? this.getAdminOverview(academicContext)
      : this.getTeacherOverview(user.id, academicContext);
  }

  private async getAdminOverview(
    academicContext: DashboardOverview['academicContext'],
  ): Promise<DashboardOverview> {
    const growthStart = startOfMonth(new Date());
    growthStart.setMonth(growthStart.getMonth() - 5);

    const [
      students,
      activeStudents,
      teachers,
      activeTeachers,
      activeClasses,
      activeSubjects,
      pendingAccounts,
      lockedAccounts,
      classesWithoutAssignment,
      classes,
      subjects,
      configuredGradeSubjects,
      recentUsers,
      usersForGrowth,
    ] = await Promise.all([
      this.prisma.user.count({
        where: { role: PrismaUserRole.STUDENT, deletedAt: null },
      }),
      this.prisma.user.count({
        where: {
          role: PrismaUserRole.STUDENT,
          status: UserStatus.ACTIVE,
          deletedAt: null,
        },
      }),
      this.prisma.user.count({
        where: { role: PrismaUserRole.TEACHER, deletedAt: null },
      }),
      this.prisma.user.count({
        where: {
          role: PrismaUserRole.TEACHER,
          status: UserStatus.ACTIVE,
          deletedAt: null,
        },
      }),
      this.prisma.schoolClass.count({
        where: { isActive: true, deletedAt: null },
      }),
      this.prisma.subject.count({
        where: { isActive: true, deletedAt: null },
      }),
      this.prisma.user.count({
        where: { status: UserStatus.PENDING, deletedAt: null },
      }),
      this.prisma.user.count({
        where: { status: UserStatus.LOCKED, deletedAt: null },
      }),
      this.prisma.schoolClass.count({
        where: {
          isActive: true,
          deletedAt: null,
          subjectTeacherAssignments: {
            none: { isActive: true, deletedAt: null },
          },
        },
      }),
      this.prisma.schoolClass.findMany({
        where: { isActive: true, deletedAt: null },
        orderBy: { updatedAt: 'desc' },
        take: 6,
        select: {
          id: true,
          code: true,
          name: true,
          _count: {
            select: {
              studentEnrollments: {
                where: { isActive: true, deletedAt: null },
              },
              subjectTeacherAssignments: {
                where: { isActive: true, deletedAt: null },
              },
            },
          },
        },
      }),
      this.prisma.subject.findMany({
        where: { isActive: true, deletedAt: null },
        select: { id: true },
      }),
      this.prisma.gradeComponent.findMany({
        where: { isActive: true, deletedAt: null },
        distinct: ['subjectId'],
        select: { subjectId: true },
      }),
      this.prisma.user.findMany({
        where: {
          role: { in: [PrismaUserRole.TEACHER, PrismaUserRole.STUDENT] },
          deletedAt: null,
        },
        orderBy: { createdAt: 'desc' },
        take: 5,
        select: {
          id: true,
          fullName: true,
          accountName: true,
          role: true,
          createdAt: true,
        },
      }),
      this.prisma.user.findMany({
        where: {
          role: { in: [PrismaUserRole.TEACHER, PrismaUserRole.STUDENT] },
          deletedAt: null,
          createdAt: { gte: growthStart },
        },
        select: { role: true, createdAt: true },
      }),
    ]);

    const configuredSubjectIds = new Set(
      configuredGradeSubjects.map((item) => item.subjectId),
    );
    const subjectsWithoutGrades = subjects.filter(
      (subject) => !configuredSubjectIds.has(subject.id),
    ).length;

    return {
      role: UserRole.ADMIN,
      generatedAt: new Date().toISOString(),
      academicContext,
      metrics: [
        {
          key: 'students',
          label: 'Học viên',
          value: students,
          helper: `${activeStudents} tài khoản đang hoạt động`,
          tone: 'brand',
        },
        {
          key: 'teachers',
          label: 'Giảng viên',
          value: teachers,
          helper: `${activeTeachers} tài khoản đang hoạt động`,
          tone: 'cyan',
        },
        {
          key: 'classes',
          label: 'Lớp đang mở',
          value: activeClasses,
          helper: `${classesWithoutAssignment} lớp chưa phân công bộ môn`,
          tone: 'violet',
        },
        {
          key: 'subjects',
          label: 'Môn học',
          value: activeSubjects,
          helper: `${subjectsWithoutGrades} môn chưa cấu hình thành phần điểm`,
          tone: 'emerald',
        },
      ],
      growth: buildGrowth(usersForGrowth),
      attention: [
        {
          key: 'pending-accounts',
          title: 'Tài khoản chờ kích hoạt',
          description: 'Kiểm tra các tài khoản mới trước khi cấp quyền truy cập.',
          count: pendingAccounts,
          href: '/admin/accounts',
          severity: pendingAccounts > 0 ? 'warning' : 'info',
        },
        {
          key: 'locked-accounts',
          title: 'Tài khoản đang bị khóa',
          description: 'Rà soát các trường hợp cần mở lại quyền truy cập.',
          count: lockedAccounts,
          href: '/admin/accounts',
          severity: lockedAccounts > 0 ? 'critical' : 'info',
        },
        {
          key: 'unassigned-classes',
          title: 'Lớp chưa phân công bộ môn',
          description: 'Bổ sung môn học và giảng viên phụ trách cho lớp.',
          count: classesWithoutAssignment,
          href: '/admin/subject-assignments',
          severity: classesWithoutAssignment > 0 ? 'warning' : 'info',
        },
        {
          key: 'missing-grade-config',
          title: 'Môn học thiếu cấu hình điểm',
          description: 'Hoàn thiện thành phần điểm trước khi nhập kết quả.',
          count: subjectsWithoutGrades,
          href: '/admin/academic-data',
          severity: subjectsWithoutGrades > 0 ? 'warning' : 'info',
        },
      ],
      coverage: classes.map((item) => ({
        id: item.id,
        code: item.code,
        name: item.name,
        students: item._count.studentEnrollments,
        assignments: item._count.subjectTeacherAssignments,
      })),
      recentActivity: recentUsers.map((item) => ({
        id: item.id,
        title: item.fullName,
        description: `${item.role === PrismaUserRole.TEACHER ? 'Giảng viên' : 'Học viên'} · ${item.accountName}`,
        occurredAt: item.createdAt.toISOString(),
        href: `/admin/users`,
        category: 'user' as const,
      })),
      upcomingExams: [],
    };
  }

  private async getTeacherOverview(
    teacherId: string,
    academicContext: DashboardOverview['academicContext'],
  ): Promise<DashboardOverview> {
    const [assignments, questionCount, examRows] = await Promise.all([
      this.prisma.subjectTeacherAssignment.findMany({
        where: { teacherId, isActive: true, deletedAt: null },
        orderBy: { updatedAt: 'desc' },
        select: {
          id: true,
          subject: { select: { code: true, name: true, vietnameseName: true } },
          schoolClass: {
            select: {
              id: true,
              code: true,
              name: true,
              studentEnrollments: {
                where: { isActive: true, deletedAt: null },
                select: { studentId: true },
              },
            },
          },
        },
      }),
      this.prisma.question.count({ where: { teacherId, deletedAt: null } }),
      this.prisma.exam.findMany({
        where: { teacherId, deletedAt: null, ...ASSIGNED_EXAM_WHERE },
        orderBy: { updatedAt: 'desc' },
      }),
    ]);
    const exams = examRows.filter(isAssignedExamRecord);

    const classIds = new Set(assignments.map((item) => item.schoolClass.id));
    const studentIds = new Set(
      assignments.flatMap((item) =>
        item.schoolClass.studentEnrollments.map((enrollment) => enrollment.studentId),
      ),
    );
    const publishedExams = exams.filter((exam) => exam.published);
    const draftExams = exams.filter((exam) => !exam.published).length;
    const examIds = exams.map((exam) => exam.id);
    const submittedAttempts = examIds.length
      ? await this.prisma.examAttempt.count({
          where: { examId: { in: examIds }, status: AttemptStatus.SUBMITTED },
        })
      : 0;
    const now = Date.now();
    const upcomingExams = publishedExams
      .map((exam) => ({ exam, settings: jsonObject(exam.settings) }))
      .filter(({ settings }) => dateValue(settings.endsAt) >= now)
      .sort(
        (left, right) =>
          dateValue(left.settings.startsAt) - dateValue(right.settings.startsAt),
      )
      .slice(0, 5)
      .map(({ exam, settings }) => ({
        id: exam.id,
        title: exam.title,
        subjectName: exam.subjectName,
        className: exam.className,
        startsAt: stringValue(settings.startsAt),
        endsAt: stringValue(settings.endsAt),
      }));

    return {
      role: UserRole.TEACHER,
      generatedAt: new Date().toISOString(),
      academicContext,
      metrics: [
        {
          key: 'classes',
          label: 'Lớp phụ trách',
          value: classIds.size,
          helper: `${assignments.length} phân công bộ môn`,
          tone: 'brand',
        },
        {
          key: 'students',
          label: 'Học viên',
          value: studentIds.size,
          helper: 'Tính theo các lớp được phân công',
          tone: 'cyan',
        },
        {
          key: 'questions',
          label: 'Câu hỏi',
          value: questionCount,
          helper: 'Trong ngân hàng câu hỏi của bạn',
          tone: 'violet',
        },
        {
          key: 'exams',
          label: 'Bài kiểm tra',
          value: publishedExams.length,
          helper: `${submittedAttempts} lượt bài đã nộp`,
          tone: 'emerald',
        },
      ],
      growth: [],
      attention: [
        {
          key: 'draft-exams',
          title: 'Bài kiểm tra chưa công bố',
          description: 'Hoàn thiện nội dung và lịch mở trước khi gửi cho học viên.',
          count: draftExams,
          href: '/teacher/exams',
          severity: draftExams > 0 ? 'warning' : 'info',
        },
        {
          key: 'upcoming-exams',
          title: 'Bài kiểm tra sắp diễn ra',
          description: 'Theo dõi lịch mở và tình trạng bài nộp.',
          count: upcomingExams.length,
          href: '/teacher/exams',
          severity: 'info',
        },
      ],
      coverage: assignments.slice(0, 6).map((item) => ({
        id: item.id,
        code: `${item.schoolClass.code} · ${item.subject.code}`,
        name: `${item.subject.vietnameseName || item.subject.name} — ${item.schoolClass.name}`,
        students: item.schoolClass.studentEnrollments.length,
        assignments: 1,
      })),
      recentActivity: exams.slice(0, 5).map((exam) => ({
        id: exam.id,
        title: exam.title,
        description: `${exam.subjectName} · ${exam.className}`,
        occurredAt: exam.updatedAt.toISOString(),
        href: `/teacher/exams/${exam.id}`,
        category: 'exam' as const,
      })),
      upcomingExams,
    };
  }
}

function startOfMonth(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), 1);
}

function buildGrowth(
  users: Array<{ role: PrismaUserRole; createdAt: Date }>,
): DashboardOverview['growth'] {
  const formatter = new Intl.DateTimeFormat('vi-VN', { month: 'short' });
  return Array.from({ length: 6 }, (_, index) => {
    const date = startOfMonth(new Date());
    date.setMonth(date.getMonth() - (5 - index));
    const month = date.getMonth();
    const year = date.getFullYear();
    const inMonth = users.filter(
      (user) =>
        user.createdAt.getMonth() === month && user.createdAt.getFullYear() === year,
    );
    return {
      label: formatter.format(date),
      students: inMonth.filter((user) => user.role === PrismaUserRole.STUDENT).length,
      teachers: inMonth.filter((user) => user.role === PrismaUserRole.TEACHER).length,
    };
  });
}

function jsonObject(value: Prisma.JsonValue): Prisma.JsonObject {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? value
    : {};
}

function dateValue(value: Prisma.JsonValue | undefined): number {
  const parsed = Date.parse(stringValue(value));
  return Number.isFinite(parsed) ? parsed : Number.POSITIVE_INFINITY;
}

function stringValue(value: Prisma.JsonValue | undefined): string {
  return typeof value === 'string' ? value : '';
}
