import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Injectable,
  Logger,
  NotFoundException,
  OnModuleDestroy,
  OnModuleInit,
} from '@nestjs/common';
import { NotificationKind, Prisma, UserRole } from '@prisma/client';
import { createHash, randomUUID } from 'node:crypto';
import { PrismaService } from '../../../../database/prisma.service';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { AssessmentService } from './assessment.service';
import {
  ASSIGNED_EXAM_WHERE,
  AssignedExamRecord,
  isAssignedExamRecord,
} from '../../domain/assigned-exam';
import { buildSubjectSupport, SupportExamEvidence } from '../../domain/subject-support';
import { SendSupportAlertDto } from '../dto/exam-report.dto';
import { listStudyCourseMaterials } from './study-course-materials';

const ACTIVE_PARENT_LINK: Prisma.ParentStudentLinkWhereInput = {
  status: 'ACTIVE',
  parent: {
    role: 'PARENT',
    status: 'ACTIVE',
    OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
  },
};

const CACHE_TTL_MS = 5 * 60_000;
const CACHE_REFRESH_AHEAD_MS = 60_000;
const CACHE_WORKER_INTERVAL_MS = 60_000;
const CACHE_LEASE_MS = 2 * 60_000;
const CACHE_BATCH_SIZE = 10;
const SUBJECT_SUPPORT_POLICY_VERSION = 2;

type SubjectSupportReportResult = {
  classId: string;
  className: string;
  subjectId: string;
  subjectName: string;
  version: string;
  generatedAt: Date | string;
  examCount: number;
  students: ReturnType<typeof buildSubjectSupport>;
  riskSummary: {
    basis: 'EXAM_RESULTS_ONLY';
    atRiskStudentCount: number;
    evaluatedStudentCount: number;
    atRiskPercentage: number | null;
  };
  materialContext: {
    available: boolean;
    readyMaterialCount: number;
  };
  policy: string;
  cache?: {
    source: 'CACHE' | 'COMPUTED';
    stale: boolean;
    expiresAt: Date | string;
  };
};

type LearningSupportOverviewItem = {
  classId: string;
  classCode: string;
  className: string;
  subjectId: string;
  subjectCode: string;
  subjectName: string;
  studentCount: number;
  anchorExamId: string | null;
  error: string | null;
  examCount: number;
  generatedAt: Date | string | null;
  riskSummary: SubjectSupportReportResult['riskSummary'] | null;
  materialContext: SubjectSupportReportResult['materialContext'] | null;
  levelCounts: Record<'HIGH' | 'WATCH' | 'STABLE' | 'INSUFFICIENT', number>;
};

type SupportDateRange = {
  from: Date;
  to: Date;
};

@Injectable()
export class SubjectSupportService implements OnModuleInit, OnModuleDestroy {
  private readonly logger = new Logger(SubjectSupportService.name);
  private refreshTimer?: ReturnType<typeof setInterval>;
  private refreshing = false;

  constructor(
    private readonly prisma: PrismaService,
    private readonly assessment: AssessmentService,
  ) {}

  onModuleInit(): void {
    if (!this.prisma.subjectSupportReportCache) return;
    this.refreshTimer = setInterval(() => {
      void this.refreshDueReports();
    }, CACHE_WORKER_INTERVAL_MS);
    this.refreshTimer.unref();
    void this.refreshDueReports();
  }

  onModuleDestroy(): void {
    if (this.refreshTimer) clearInterval(this.refreshTimer);
  }

  async overview(teacherId: string, fresh = false, from?: string, to?: string) {
    const dateRange = this.parseDateRange(from, to);
    const active = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const assignments = await this.prisma.subjectTeacherAssignment.findMany({
      where: {
        teacherId,
        isActive: true,
        ...active,
        schoolClass: { isActive: true, ...active },
        subject: { isActive: true },
      },
      include: {
        schoolClass: { select: { id: true, code: true, name: true } },
        subject: { select: { id: true, code: true, name: true, vietnameseName: true } },
      },
    });
    if (!assignments.length) {
      return {
        generatedAt: new Date(),
        scopes: [] as LearningSupportOverviewItem[],
        totals: {
          scopeCount: 0,
          classCount: 0,
          studentCount: 0,
          evaluatedStudentCount: 0,
          atRiskStudentCount: 0,
          missingMaterialScopeCount: 0,
        },
      };
    }

    const classIds = [...new Set(assignments.map((assignment) => assignment.classId))];
    const [exams, enrollments] = await Promise.all([
      this.prisma.exam.findMany({
        where: {
          teacherId,
          classId: { in: classIds },
          published: true,
          ...ASSIGNED_EXAM_WHERE,
          ...active,
        },
        orderBy: { updatedAt: 'desc' },
      }),
      this.prisma.classStudentEnrollment.findMany({
        where: { classId: { in: classIds }, isActive: true, ...active },
        select: { classId: true },
      }),
    ]);
    const openedExams = exams.filter((exam) => this.isOpenedInRange(exam, dateRange));
    const studentsByClass = new Map<string, number>();
    for (const enrollment of enrollments) {
      studentsByClass.set(enrollment.classId, (studentsByClass.get(enrollment.classId) ?? 0) + 1);
    }
    const uniqueScopes = [
      ...new Map(
        assignments.map((assignment) => [
          `${assignment.classId}:${assignment.subjectId}`,
          assignment,
        ]),
      ).values(),
    ].sort(
      (left, right) =>
        left.schoolClass.name.localeCompare(right.schoolClass.name, 'vi') ||
        (left.subject.vietnameseName ?? left.subject.name).localeCompare(
          right.subject.vietnameseName ?? right.subject.name,
          'vi',
        ),
    );
    const scopes: LearningSupportOverviewItem[] = [];
    for (let offset = 0; offset < uniqueScopes.length; offset += 4) {
      const batch = await Promise.all(
        uniqueScopes.slice(offset, offset + 4).map(async (assignment) => {
          const anchor = openedExams.find(
            (exam) =>
              exam.classId === assignment.classId && exam.subjectId === assignment.subjectId,
          );
          const base = {
            classId: assignment.classId,
            classCode: assignment.schoolClass.code,
            className: assignment.schoolClass.name,
            subjectId: assignment.subjectId,
            subjectCode: assignment.subject.code,
            subjectName: assignment.subject.vietnameseName ?? assignment.subject.name,
            studentCount: studentsByClass.get(assignment.classId) ?? 0,
            anchorExamId: anchor?.id ?? null,
            error: null,
          };
          if (!anchor) {
            return {
              ...base,
              examCount: 0,
              generatedAt: null,
              riskSummary: null,
              materialContext: null,
              levelCounts: { HIGH: 0, WATCH: 0, STABLE: 0, INSUFFICIENT: base.studentCount },
            } satisfies LearningSupportOverviewItem;
          }
          let report: SubjectSupportReportResult;
          try {
            report = await this.report(anchor.id, teacherId, fresh, dateRange);
          } catch (cause) {
            this.logger.warn(
              `Không thể tổng hợp lớp/môn ${assignment.classId}/${assignment.subjectId}: ${cause instanceof Error ? cause.message : String(cause)}`,
            );
            return {
              ...base,
              error: 'Chưa thể đánh giá; hãy mở môn học để thử lại',
              examCount: 0,
              generatedAt: null,
              riskSummary: null,
              materialContext: null,
              levelCounts: { HIGH: 0, WATCH: 0, STABLE: 0, INSUFFICIENT: base.studentCount },
            } satisfies LearningSupportOverviewItem;
          }
          return {
            ...base,
            examCount: report.examCount,
            generatedAt: report.generatedAt,
            riskSummary: report.riskSummary,
            materialContext: report.materialContext,
            levelCounts: {
              HIGH: report.students.filter((student) => student.level === 'HIGH').length,
              WATCH: report.students.filter((student) => student.level === 'WATCH').length,
              STABLE: report.students.filter((student) => student.level === 'STABLE').length,
              INSUFFICIENT: report.students.filter((student) => student.level === 'INSUFFICIENT')
                .length,
            },
          } satisfies LearningSupportOverviewItem;
        }),
      );
      scopes.push(...batch);
    }
    const visibleScopes = dateRange ? scopes.filter((scope) => scope.anchorExamId) : scopes;
    const visibleClassIds = new Set(visibleScopes.map((scope) => scope.classId));
    return {
      generatedAt: new Date(),
      scopes: visibleScopes,
      totals: {
        scopeCount: visibleScopes.length,
        classCount: visibleClassIds.size,
        studentCount: [...visibleClassIds].reduce(
          (sum, classId) => sum + (studentsByClass.get(classId) ?? 0),
          0,
        ),
        evaluatedStudentCount: visibleScopes.reduce(
          (sum, scope) => sum + (scope.riskSummary?.evaluatedStudentCount ?? 0),
          0,
        ),
        atRiskStudentCount: visibleScopes.reduce(
          (sum, scope) => sum + (scope.riskSummary?.atRiskStudentCount ?? 0),
          0,
        ),
        missingMaterialScopeCount: visibleScopes.filter(
          (scope) => scope.materialContext?.available === false,
        ).length,
      },
    };
  }

  async report(
    examId: string,
    teacherId: string,
    fresh = false,
    dateRange?: SupportDateRange,
  ): Promise<SubjectSupportReportResult> {
    const anchor = await this.loadAnchor(examId, teacherId);
    if (dateRange) return this.computeReport(anchor, teacherId, dateRange);
    const cacheId = this.cacheId(anchor);
    const now = new Date();
    const cached = this.prisma.subjectSupportReportCache
      ? await this.prisma.subjectSupportReportCache.findUnique({ where: { id: cacheId } })
      : null;
    const cachedReport = cached?.report as unknown as SubjectSupportReportResult | undefined;
    const cacheHasCurrentContract = Boolean(
      cachedReport?.riskSummary && cachedReport?.materialContext,
    );
    if (!fresh && cached && cacheHasCurrentContract && cached.expiresAt.getTime() > now.getTime()) {
      const report = cachedReport!;
      return {
        ...report,
        cache: { source: 'CACHE', stale: false, expiresAt: cached.expiresAt },
      };
    }
    let computed: SubjectSupportReportResult;
    try {
      computed = await this.computeReport(anchor, teacherId);
    } catch (error) {
      if (!cached || fresh) throw error;
      this.logger.warn(
        `Dùng cache báo cáo môn đã hết hạn do tổng hợp lại thất bại: ${error instanceof Error ? error.message : String(error)}`,
      );
      const report = cached.report as unknown as SubjectSupportReportResult;
      return {
        ...report,
        cache: { source: 'CACHE', stale: true, expiresAt: cached.expiresAt },
      };
    }
    const expiresAt = new Date(now.getTime() + CACHE_TTL_MS);
    if (this.prisma.subjectSupportReportCache) {
      await this.prisma.subjectSupportReportCache.upsert({
        where: { id: cacheId },
        create: {
          id: cacheId,
          anchorExamId: anchor.id,
          teacherId,
          classId: anchor.classId,
          subjectId: anchor.subjectId,
          version: computed.version,
          report: this.toJson(computed),
          generatedAt: new Date(computed.generatedAt),
          refreshAfter: new Date(expiresAt.getTime() - CACHE_REFRESH_AHEAD_MS),
          expiresAt,
        },
        update: {
          anchorExamId: anchor.id,
          version: computed.version,
          report: this.toJson(computed),
          generatedAt: new Date(computed.generatedAt),
          refreshAfter: new Date(expiresAt.getTime() - CACHE_REFRESH_AHEAD_MS),
          expiresAt,
          leaseToken: null,
          leaseExpiresAt: null,
          lastError: null,
        },
      });
    }
    return {
      ...computed,
      cache: { source: 'COMPUTED', stale: false, expiresAt },
    };
  }

  private async loadAnchor(examId: string, teacherId: string): Promise<AssignedExamRecord> {
    await this.assessment.assertTeacherExam(examId, teacherId);
    const anchor = await this.prisma.exam.findUniqueOrThrow({ where: { id: examId } });
    if (!isAssignedExamRecord(anchor)) throw new NotFoundException('Không tìm thấy bài kiểm tra');
    return anchor;
  }

  private async computeReport(
    anchor: AssignedExamRecord,
    teacherId: string,
    dateRange?: SupportDateRange,
  ): Promise<SubjectSupportReportResult> {
    const active = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const [exams, enrollments, readyMaterials] = await Promise.all([
      this.prisma.exam.findMany({
        where: {
          teacherId,
          subjectId: anchor.subjectId,
          classId: anchor.classId,
          published: true,
          ...ASSIGNED_EXAM_WHERE,
          ...active,
        },
        orderBy: { createdAt: 'asc' },
      }),
      this.prisma.classStudentEnrollment.findMany({
        where: { classId: anchor.classId, isActive: true, ...active },
        include: {
          student: { select: { id: true, fullName: true, accountName: true, deletedAt: true } },
        },
      }),
      listStudyCourseMaterials(this.prisma, {
        teacherId,
        classId: anchor.classId,
        subjectId: anchor.subjectId,
      }),
    ]);
    const now = new Date();
    const opened = exams.filter((exam) => this.isOpenedInRange(exam, dateRange, now));
    const evidence: SupportExamEvidence[] = [];
    // Bounded concurrency avoids launching all report queries at once for a full school year.
    for (let offset = 0; offset < opened.length; offset += 4) {
      const batch = await Promise.all(
        opened.slice(offset, offset + 4).map(async (exam) => {
          const report = await this.assessment.getClassReport(exam.id, teacherId);
          const settings = exam.settings as { startsAt: string; endsAt: string };
          return {
            id: exam.id,
            title: exam.title,
            ...settings,
            students: report.students,
            questions: report.questionPerformance,
            hasUnscoredQuestions: report.questionPerformance.some(
              (question) => question.type === 'ESSAY' || question.type === null,
            ),
          };
        }),
      );
      evidence.push(...batch);
    }
    const roster = enrollments.filter((entry) => !entry.student.deletedAt);
    const links = await this.prisma.parentStudentLink.findMany({
      where: { ...ACTIVE_PARENT_LINK, studentId: { in: roster.map((entry) => entry.studentId) } },
      select: { studentId: true, parentId: true },
    });
    const students = buildSubjectSupport(
      roster.map((entry) => ({
        id: entry.studentId,
        fullName: entry.student.fullName,
        studentCode: entry.student.accountName,
        joinedAt: entry.joinedAt,
        parentCount: new Set(
          links.filter((link) => link.studentId === entry.studentId).map((link) => link.parentId),
        ).size,
      })),
      evidence,
      now,
    );
    const evaluatedStudents = students.filter((student) => student.level !== 'INSUFFICIENT');
    const atRiskStudentCount = evaluatedStudents.filter((student) =>
      ['HIGH', 'WATCH'].includes(student.level),
    ).length;
    const riskSummary = {
      basis: 'EXAM_RESULTS_ONLY' as const,
      atRiskStudentCount,
      evaluatedStudentCount: evaluatedStudents.length,
      atRiskPercentage: evaluatedStudents.length
        ? Math.round((atRiskStudentCount / evaluatedStudents.length) * 1_000) / 10
        : null,
    };
    const scope = {
      classId: anchor.classId,
      className: anchor.className,
      subjectId: anchor.subjectId,
      subjectName: anchor.subjectName,
    };
    const version = createHash('sha256')
      .update(JSON.stringify({ scope, students, policy: SUBJECT_SUPPORT_POLICY_VERSION }))
      .digest('hex');
    return {
      ...scope,
      version,
      generatedAt: now,
      examCount: evidence.length,
      students,
      riskSummary,
      materialContext: {
        available: readyMaterials.length > 0,
        readyMaterialCount: readyMaterials.length,
      },
      policy:
        'Các bài đã công bố, đã mở, cùng môn/lớp do giáo viên phụ trách. Mỗi bài lấy lượt nộp gần nhất; các bài có trọng số bằng nhau trên thang %. Chỉ cần một bài có điểm đầy đủ dưới 50% đã được xếp mức ưu tiên do có nguy cơ hiện tại. Cần ít nhất 2 bài có điểm đầy đủ để kết luận xu hướng: trung bình tối đa 3 bài gần nhất dưới 60% hoặc giảm từ 15 điểm phần trăm cần theo dõi. Chưa nộp chỉ tính khi hết hạn, không tính điểm 0. Không tính bài hết hạn trước ngày vào lớp nếu chưa làm; bài có tự luận chưa có điểm đầy đủ không dùng xếp mức hỗ trợ. Đây là chỉ báo hỗ trợ, không phải xếp loại học lực chính thức.',
    };
  }

  private parseDateRange(from?: string, to?: string): SupportDateRange | undefined {
    if (!from && !to) return undefined;
    if (!from || !to) {
      throw new BadRequestException('Vui lòng chọn đầy đủ ngày bắt đầu và ngày kết thúc');
    }
    const datePattern = /^\d{4}-\d{2}-\d{2}$/;
    if (!datePattern.test(from) || !datePattern.test(to)) {
      throw new BadRequestException('Khoảng thời gian không hợp lệ');
    }
    const range = {
      from: new Date(`${from}T00:00:00.000+07:00`),
      to: new Date(`${to}T23:59:59.999+07:00`),
    };
    if (
      !Number.isFinite(range.from.getTime()) ||
      !Number.isFinite(range.to.getTime()) ||
      range.from > range.to
    ) {
      throw new BadRequestException('Khoảng thời gian không hợp lệ');
    }
    return range;
  }

  private isOpenedInRange(
    exam: { settings?: Prisma.JsonValue },
    dateRange?: SupportDateRange,
    now = new Date(),
  ): boolean {
    const settings = (exam.settings ?? {}) as { startsAt?: string; endsAt?: string };
    if (!settings.startsAt || !settings.endsAt) return !dateRange;
    const startsAt = Date.parse(settings.startsAt ?? '');
    const endsAt = Date.parse(settings.endsAt ?? '');
    if (!Number.isFinite(startsAt) || !Number.isFinite(endsAt) || startsAt > now.getTime()) {
      return false;
    }
    return !dateRange || (startsAt <= dateRange.to.getTime() && endsAt >= dateRange.from.getTime());
  }

  private cacheId(anchor: AssignedExamRecord): string {
    return createHash('sha256')
      .update(`subject-support:v${SUBJECT_SUPPORT_POLICY_VERSION}:${anchor.teacherId}:${anchor.classId}:${anchor.subjectId}`)
      .digest('hex')
      .slice(0, 24);
  }

  private toJson(value: unknown): Prisma.InputJsonValue {
    return JSON.parse(JSON.stringify(value)) as Prisma.InputJsonValue;
  }

  private async refreshDueReports(): Promise<void> {
    if (this.refreshing || !this.prisma.subjectSupportReportCache) return;
    this.refreshing = true;
    try {
      const now = new Date();
      const candidates = await this.prisma.subjectSupportReportCache.findMany({
        where: {
          refreshAfter: { lte: now },
          OR: [
            { leaseExpiresAt: null },
            { leaseExpiresAt: { isSet: false } },
            { leaseExpiresAt: { lt: now } },
          ],
        },
        orderBy: { refreshAfter: 'asc' },
        take: CACHE_BATCH_SIZE,
      });
      for (const candidate of candidates) {
        const token = randomUUID();
        const claimed = await this.prisma.subjectSupportReportCache.updateMany({
          where: {
            id: candidate.id,
            updatedAt: candidate.updatedAt,
            OR: [
              { leaseExpiresAt: null },
              { leaseExpiresAt: { isSet: false } },
              { leaseExpiresAt: { lt: now } },
            ],
          },
          data: {
            leaseToken: token,
            leaseExpiresAt: new Date(now.getTime() + CACHE_LEASE_MS),
          },
        });
        if (!claimed.count) continue;
        try {
          const anchor = await this.loadAnchor(candidate.anchorExamId, candidate.teacherId);
          const report = await this.computeReport(anchor, candidate.teacherId);
          const completedAt = new Date();
          const expiresAt = new Date(completedAt.getTime() + CACHE_TTL_MS);
          await this.prisma.subjectSupportReportCache.updateMany({
            where: { id: candidate.id, leaseToken: token },
            data: {
              anchorExamId: anchor.id,
              version: report.version,
              report: this.toJson(report),
              generatedAt: new Date(report.generatedAt),
              refreshAfter: new Date(expiresAt.getTime() - CACHE_REFRESH_AHEAD_MS),
              expiresAt,
              leaseToken: null,
              leaseExpiresAt: null,
              lastError: null,
            },
          });
        } catch (error) {
          if (error instanceof ForbiddenException || error instanceof NotFoundException) {
            await this.prisma.subjectSupportReportCache.deleteMany({
              where: { id: candidate.id, leaseToken: token },
            });
            continue;
          }
          const message = error instanceof Error ? error.message : String(error);
          this.logger.warn(`Không thể làm mới cache báo cáo môn ${candidate.id}: ${message}`);
          await this.prisma.subjectSupportReportCache.updateMany({
            where: { id: candidate.id, leaseToken: token },
            data: {
              refreshAfter: new Date(Date.now() + CACHE_WORKER_INTERVAL_MS),
              leaseToken: null,
              leaseExpiresAt: null,
              lastError: message.slice(0, 500),
            },
          });
        }
      }
    } catch (error) {
      this.logger.error(
        `Không thể quét cache báo cáo môn: ${error instanceof Error ? error.message : String(error)}`,
      );
    } finally {
      this.refreshing = false;
    }
  }

  async sendAlert(examId: string, sender: AuthenticatedUser, dto: SendSupportAlertDto) {
    // External notifications always revalidate current evidence instead of relying on bounded cache age.
    const report = await this.report(examId, sender.id, true);
    const assignment = await this.prisma.subjectTeacherAssignment.findFirst({
      where: {
        teacherId: sender.id,
        classId: report.classId,
        subjectId: report.subjectId,
        isActive: true,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
      select: { id: true },
    });
    if (!assignment)
      throw new ForbiddenException('Bạn không còn được phân công môn học này trong lớp');
    if (report.version !== dto.version)
      throw new ConflictException(
        'Dữ liệu đã thay đổi. Vui lòng tải lại đánh giá và kiểm tra nội dung trước khi gửi.',
      );
    const student = report.students.find((entry) => entry.id === dto.studentId);
    if (!student) throw new NotFoundException('Học sinh không còn trong lớp');
    if (!student.needsFollowUp)
      throw new BadRequestException('Hiện chưa có chỉ báo cần đôn đốc cho học sinh này');
    if (!dto.message.trim()) throw new BadRequestException('Vui lòng nhập nội dung nhắc nhở');
    const recipientIds =
      dto.audience === 'PARENTS'
        ? [
            ...new Set(
              (
                await this.prisma.parentStudentLink.findMany({
                  where: { ...ACTIVE_PARENT_LINK, studentId: student.id },
                  select: { parentId: true },
                })
              ).map((link) => link.parentId),
            ),
          ]
        : [student.id];
    if (!recipientIds.length) throw new BadRequestException('Học sinh chưa liên kết với phụ huynh');
    // A retry of the same reviewed message creates no duplicate notification.
    const id = createHash('sha256')
      .update(
        JSON.stringify([
          sender.id,
          report.classId,
          report.subjectId,
          student.id,
          dto.audience,
          report.version,
          dto.message.trim(),
        ]),
      )
      .digest('hex')
      .slice(0, 24);
    const title = `Cần phối hợp học tập: ${student.fullName} · ${report.subjectName}`;
    const evidence = `Môn ${report.subjectName} · Lớp ${report.className}\nHọc sinh: ${student.fullName} (${student.studentCode})\n${student.reasons.join('\n')}\n${student.gaps
      .slice(0, 5)
      .map((gap) => `${gap.examTitle} — Câu ${gap.questionNumber}: ${gap.content.slice(0, 240)}`)
      .join('\n')}\n\nGiáo viên đề nghị:\n${dto.message.trim()}`;
    const teacher = await this.prisma.user.findUnique({
      where: { id: sender.id },
      select: { fullName: true },
    });
    try {
      await this.prisma.notification.create({
        data: {
          id,
          senderId: sender.id,
          senderName: teacher?.fullName ?? sender.accountName,
          kind:
            dto.audience === 'PARENTS'
              ? NotificationKind.CLASS_PARENTS
              : NotificationKind.CLASS_STUDENTS,
          classId: report.classId,
          subjectId: report.subjectId,
          examId,
          targetRole: dto.audience === 'PARENTS' ? UserRole.PARENT : UserRole.STUDENT,
          studentId: student.id,
          actionUrl:
            dto.audience === 'PARENTS'
              ? `/parent/dashboard/${student.id}#learning-alerts`
              : '/student/exams',
          title,
          message: evidence,
          recipients: { create: recipientIds.map((userId) => ({ userId })) },
        },
      });
    } catch (error) {
      if (!(error instanceof Prisma.PrismaClientKnownRequestError) || error.code !== 'P2002')
        throw error;
      return { id, recipientCount: recipientIds.length, alreadySent: true };
    }
    return { id, recipientCount: recipientIds.length, alreadySent: false };
  }
}
