import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Inject,
  Injectable,
  NotFoundException,
  Optional,
} from '@nestjs/common';
import { Assignment, GradeEvaluationStatus, Prisma } from '@prisma/client';
import { UserRole } from '../../../common/enums/user-role.enum';
import { createHash, randomUUID } from 'node:crypto';
import { PrismaService } from '../../../database/prisma.service';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { ContentService } from '../../academic-data/application/services/content.service';
import { ProgressService } from '../../academic-data/application/services/progress.service';
import { S3StorageService } from '../../academic-data/infrastructure/s3-storage.service';
import { UnifiedGradebookService } from '../../academic-data/application/services/unified-gradebook.service';
import { isContentVisible } from '../../academic-data/domain/content-visibility';
import { recipientCoversMembership } from '../../academic-data/domain/learning-membership';
import { selectedGradeScore, effectiveAssignment, requiredInstant } from '../../calendar/learning-exceptions';
import { AssignmentExceptionDto } from '../../calendar/learning-exception.dto';
import { calendarDay } from '../../calendar/calendar-time';
import {
  assertAttempts,
  assertSubmissionWindow,
  recipientState,
  missingBeforeWithdrawal,
  submissionWindow,
  validateDeadlines,
  validateScore,
} from '../domain/assignment-rules';
import {
  AssignmentLifecycleDto,
  CreateAssignmentDto,
  ExcuseRecipientDto,
  GradeSubmissionDto,
  ReturnSubmissionDto,
  SubmissionUploadDto,
  SubmitAssignmentDto,
  UpdateAssignmentDto,
} from './assignment.dto';

export const ASSIGNMENT_CLOCK = 'ASSIGNMENT_CLOCK';
export interface AssignmentClock {
  now(): Date;
}
type Db = Prisma.TransactionClient;
const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const fileSelect = {
  id: true,
  originalName: true,
  mimeType: true,
  size: true,
  status: true,
  sha256: true,
  createdAt: true,
} satisfies Prisma.SubmissionFileSelect;
const attemptInclude = { files: { select: fileSelect } } satisfies Prisma.SubmissionInclude;
type Attempt = Prisma.SubmissionGetPayload<{ include: typeof attemptInclude }>;
const MAX_FILE = 10 * 1024 * 1024;
const MAX_TOTAL = 25 * 1024 * 1024;
const MAX_FILES = 5;

function cleanTitle(value: string) {
  if (typeof value !== 'string' || value.trim().length < 2 || value.trim().length > 160)
    throw new BadRequestException('Tên bài tập phải có 2–160 ký tự');
  return value.trim();
}
function settings(dto: CreateAssignmentDto | UpdateAssignmentDto, row?: Assignment) {
  const date = (key: 'availableFrom' | 'dueAt' | 'cutoffAt') =>
    dto[key] === undefined ? (row?.[key] ?? null) : dto[key] === null ? null : new Date(dto[key]);
  const data = {
    availableFrom: date('availableFrom'),
    dueAt: date('dueAt'),
    cutoffAt: date('cutoffAt'),
    allowLateSubmission:
      dto.allowLateSubmission === undefined
        ? (row?.allowLateSubmission ?? false)
        : dto.allowLateSubmission,
    allowResubmit:
      dto.allowResubmit === undefined ? (row?.allowResubmit ?? false) : dto.allowResubmit,
    maxAttempts: dto.maxAttempts === undefined ? (row ? row.maxAttempts : 1) : dto.maxAttempts,
    submissionType:
      dto.submissionType === undefined
        ? (row?.submissionType ?? ('TEXT_AND_FILE' as const))
        : dto.submissionType,
    maxScore: dto.maxScore === undefined ? (row?.maxScore ?? 10) : dto.maxScore,
  };
  validateDeadlines(data);
  if (
    typeof data.allowLateSubmission !== 'boolean' ||
    typeof data.allowResubmit !== 'boolean' ||
    !['TEXT', 'FILE', 'TEXT_AND_FILE'].includes(data.submissionType) ||
    !Number.isFinite(data.maxScore) ||
    data.maxScore < 0.01 ||
    data.maxScore > 10000 ||
    (data.maxAttempts !== null &&
      (!Number.isInteger(data.maxAttempts) || data.maxAttempts < 1 || data.maxAttempts > 1000))
  )
    throw new BadRequestException('Cấu hình bài tập không hợp lệ');
  return data;
}
function snapshot(row: Assignment): Prisma.InputJsonObject {
  return {
    title: row.title,
    description: row.description,
    instructions: row.instructions,
    maxScore: row.maxScore,
    termId: row.termId,
    submissionType: row.submissionType,
    availableFrom: row.availableFrom?.toISOString() ?? null,
    dueAt: row.dueAt?.toISOString() ?? null,
    cutoffAt: row.cutoffAt?.toISOString() ?? null,
    allowLateSubmission: row.allowLateSubmission,
    allowResubmit: row.allowResubmit,
    maxAttempts: row.maxAttempts,
  };
}
function publicAttempt(row: Attempt, student = false) {
  return {
    id: row.id,
    assignmentId: row.assignmentId,
    studentId: row.studentId,
    attemptNumber: row.attemptNumber,
    submittedAt: row.submittedAt,
    isLate: row.isLate,
    submissionState: row.isLate ? 'SUBMITTED_LATE' : 'SUBMITTED',
    status: student ? (row.returnedAt ? 'RETURNED' : 'WAITING_FOR_GRADING') : row.status,
    textContent: row.textContent,
    files: row.files,
    maxScore: row.maxScore,
    assignmentSnapshot: row.assignmentSnapshot,
    score: student ? (row.returnedAt ? row.returnedScore : null) : row.score,
    feedback: student ? (row.returnedAt ? (row.returnedFeedback ?? '') : '') : row.feedback,
    returnedAt: row.returnedAt,
    returnedScore: row.returnedAt ? row.returnedScore : null,
    returnedFeedback: row.returnedAt ? row.returnedFeedback : null,
    ...(!student ? { gradedBy: row.gradedBy, gradedAt: row.gradedAt, revision: row.revision } : {}),
  };
}

@Injectable()
export class AssignmentService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly content: ContentService,
    private readonly storage: S3StorageService,
    @Optional()
    @Inject(ASSIGNMENT_CLOCK)
    private readonly clock: AssignmentClock = { now: () => new Date() },
    @Optional()
    private readonly grades?: UnifiedGradebookService,
    @Optional()
    private readonly progress?: ProgressService,
  ) {}

  private async gradeItem(db: Db, row: Assignment, lesson: { topic: { classId: string; subjectId: string } }) {
    if (!this.grades) return null;
    const cls = await db.schoolClass.findUniqueOrThrow({ where: { id: lesson.topic.classId } });
    return this.grades.ensureSourceItem(db, {
      sourceType: 'ASSIGNMENT', sourceId: row.id, classId: lesson.topic.classId,
      subjectId: lesson.topic.subjectId, academicYearId: cls.academicYearId,
      assessmentPurpose: row.assessmentPurpose, termId: row.termId, title: row.title, maxScore: row.maxScore,
      createdById: row.createdBy, publishedAt: row.publishedAt ?? this.clock.now(),
      archived: row.status === 'ARCHIVED',
    });
  }

  private student(actor: AuthenticatedUser) {
    if (actor.role !== UserRole.STUDENT)
      throw new ForbiddenException('Chức năng dành cho học sinh');
  }
  private async atomic<T>(work: (db: Db) => Promise<T>, retry = false): Promise<T> {
    for (let attempt = 0; ; attempt++) {
      try {
        return await this.prisma.$transaction(work, { maxWait: 10000, timeout: 30000 });
      } catch (error) {
        if (
          error instanceof Prisma.PrismaClientKnownRequestError &&
          ['P2002', 'P2034'].includes(error.code)
        ) {
          if (retry && attempt < 3) continue;
          throw new ConflictException(
            'Dữ liệu vừa thay đổi. Hãy tải lại hoặc gửi lại với cùng khóa nộp bài',
          );
        }
        throw error;
      }
    }
  }
  private async assignment(id: string, db: Db = this.prisma) {
    const row = await db.assignment.findFirst({ where: { id, ...live } });
    if (!row) throw new NotFoundException('Không tìm thấy bài tập');
    return row;
  }
  private async teacher(
    actor: AuthenticatedUser,
    row: Assignment,
    db: Db = this.prisma,
    history = true,
  ) {
    return this.content.authorizeTeacherLesson(actor, row.lessonId, db, history);
  }
  private async academic(
    lesson: { topic: { classId: string } },
    termId: string,
    db: Db = this.prisma,
    write = false,
    operation: 'PLAN' | 'LEARN' | 'GRADE' = 'PLAN',
  ) {
    const [cls, term] = await Promise.all([
      db.schoolClass.findUnique({ where: { id: lesson.topic.classId } }),
      db.term.findFirst({ where: { id: termId, ...(write ? live : {}) } }),
    ]);
    const year =
      cls &&
      (await db.academicYear.findFirst({
        where: { id: cls.academicYearId, ...(write ? live : {}) },
      }));
    if (!cls || !term || !year)
      throw new NotFoundException('Không tìm thấy lớp, năm học hoặc học kỳ');
    if (term.academicYearId !== cls.academicYearId)
      throw new BadRequestException('Học kỳ không thuộc năm học của lớp');
    if (
      write &&
      (!cls.isActive ||
        cls.deletedAt ||
        year.status === 'COMPLETED' || (operation !== 'PLAN' && year.status !== 'ACTIVE') ||
        !(operation === 'GRADE' ? ['ACTIVE', 'COMPLETED'] : operation === 'LEARN' ? ['ACTIVE'] : ['ACTIVE', 'UPCOMING']).includes(term.status))
    )
      throw new ConflictException('Lớp, năm học hoặc học kỳ đã kết thúc/khóa');
    return { cls, term, year, operation };
  }
  private async touchAcademic(context: Awaited<ReturnType<AssignmentService['academic']>>, db: Db) {
    const term = await db.term.updateMany({
      where: { id: context.term.id, status: { in: context.operation === 'GRADE' ? ['ACTIVE', 'COMPLETED'] : context.operation === 'LEARN' ? ['ACTIVE'] : ['ACTIVE', 'UPCOMING'] }, ...live },
      data: { gradeRevision: { increment: 1 } },
    });
    const year = await db.academicYear.updateMany({
      where: { id: context.year.id, status: { not: 'COMPLETED' }, ...live },
      data: { updatedAt: this.clock.now() },
    });
    const cls = await db.schoolClass.updateMany({
      where: { id: context.cls.id, isActive: true, ...live },
      data: { updatedAt: this.clock.now() },
    });
    if (term.count !== 1 || year.count !== 1 || cls.count !== 1)
      throw new ConflictException('Phạm vi học vụ vừa khóa');
  }
  private async touchTeacher(
    actor: AuthenticatedUser,
    lesson: { topic: { classId: string; subjectId: string } },
    db: Db,
  ) {
    if (actor.role === UserRole.ADMIN) return;
    const result = await db.subjectTeacherAssignment.updateMany({
      where: {
        classId: lesson.topic.classId,
        subjectId: lesson.topic.subjectId,
        teacherId: actor.id,
        isActive: true,
        ...live,
      },
      data: { updatedAt: this.clock.now() },
    });
    if (result.count !== 1) throw new ConflictException('Phân công giảng dạy vừa thay đổi');
  }
  private async touchParents(
    lesson: { id: string; topicId: string; topic: { contentRevision?: number | null } },
    db: Db,
    published = false,
  ) {
    const result = await db.lesson.updateMany({
      where: { id: lesson.id, ...live, ...(published ? { status: 'PUBLISHED' } : {}) },
      data: { revision: { increment: 1 } },
    });
    const topic = await db.classTopic.updateMany({
      where: { id: lesson.topicId, ...live },
      data: { contentRevision: (lesson.topic.contentRevision ?? 0) + 1 },
    });
    if (result.count !== 1 || topic.count !== 1)
      throw new ConflictException('Nội dung cha vừa thay đổi');
  }
  private async writeTeacher(actor: AuthenticatedUser, row: Assignment, db: Db, parent = true) {
    const lesson = await this.teacher(actor, row, db, false);
    const context = await this.academic(lesson, row.termId, db, true);
    await this.touchAcademic(context, db);
    await this.touchTeacher(actor, lesson, db);
    if (parent) await this.touchParents(lesson, db);
    return lesson;
  }
  private async activeStudent(actor: AuthenticatedUser, row: Assignment, db: Db = this.prisma, preview = false) {
    this.student(actor);
    const now = this.clock.now();
    if (
      row.status !== 'PUBLISHED' ||
      row.deletedAt
    )
      throw new NotFoundException('Không tìm thấy bài tập được công bố');
    const recipient = await db.assignmentRecipient.findUnique({
      where: { assignmentId_studentId: { assignmentId: row.id, studentId: actor.id } },
    });
    if (!recipient) throw new NotFoundException('Bài tập không được giao cho học sinh');
    const policy = effectiveAssignment(row, recipient.learningOverride);
    if (!preview && policy.availableFrom && now < policy.availableFrom) throw new NotFoundException('Bài tập chưa mở');
    const lesson = await this.content.authorizeStudentLesson(actor.id, row.lessonId, db, now);
    const grant = recipient.learningOverride && typeof recipient.learningOverride === 'object' && !Array.isArray(recipient.learningOverride)
      ? recipient.learningOverride as Record<string, unknown> : {};
    const enrollment = await db.classStudentEnrollment.findFirst({ where: {
      id: recipient.enrollmentId, studentId: actor.id, classId: lesson.topic.classId, isActive: true, ...live,
      joinedAt: { lte: typeof grant.grantedAt === 'string' ? requiredInstant(grant.grantedAt) : recipient.assignedAt },
    } });
    if (!enrollment) throw new NotFoundException('Không còn quyền làm bài mới; cần được giao bổ sung sau khi ghi danh lại');
    return { recipient, lesson, policy };
  }
  private async audit(
    db: Db,
    actor: AuthenticatedUser,
    assignmentId: string,
    studentId: string | undefined,
    action: string,
    before: Prisma.InputJsonObject,
    after: Prisma.InputJsonObject,
    submissionId?: string,
    reason = '',
  ) {
    await db.gradeRecordAudit.create({
      data: {
        assignmentId,
        studentId,
        submissionId,
        actorId: actor.id,
        sourceType: 'ASSIGNMENT',
        action,
        before,
        after,
        reason: reason.trim(),
        createdAt: this.clock.now(),
      },
    });
  }
  private async notify(
    db: Db,
    actor: AuthenticatedUser,
    row: Assignment,
    classId: string,
    subjectId: string,
    studentIds: string[],
    returned = false,
  ) {
    if (!studentIds.length) return;
    const sender = await db.user.findUnique({
      where: { id: actor.id },
      select: { fullName: true },
    });
    await db.notification.create({
      data: {
        senderId: actor.id,
        senderName: sender?.fullName ?? actor.accountName,
        kind: 'CLASS_STUDENTS',
        classId,
        subjectId,
        targetRole: 'STUDENT',
        title: returned ? `Đã trả kết quả: ${row.title}` : `Bài tập mới: ${row.title}`,
        message: returned
          ? 'Kết quả và phản hồi đã sẵn sàng trong lịch sử bài tập.'
          : 'Giáo viên đã công bố bài tập. Mở bài để xem yêu cầu và hạn nộp.',
        actionUrl: `/student/assignments/${row.id}`,
        recipients: { create: studentIds.map((userId) => ({ userId })) },
      },
    });
  }

  async listTeacher(actor: AuthenticatedUser, lessonId: string) {
    const lesson = await this.content.authorizeTeacherLesson(actor, lessonId, this.prisma, true);
    const cls = await this.prisma.schoolClass.findUnique({ where: { id: lesson.topic.classId } });
    const [assignments, terms] = await Promise.all([
      this.prisma.assignment.findMany({
        where: { lessonId, ...live },
        orderBy: [{ createdAt: 'asc' }, { id: 'asc' }],
        include: {
          _count: { select: { recipients: true, submissions: true } },
          submissions: { select: { studentId: true, status: true, attemptNumber: true } },
        },
      }),
      this.prisma.term.findMany({
        where: { academicYearId: cls?.academicYearId, ...live },
        orderBy: { displayOrder: 'asc' },
      }),
    ]);
    return {
      serverNow: this.clock.now(),
      terms,
      assignments: assignments.map(({ submissions, ...row }) => {
        const latest = new Map<string, (typeof submissions)[number]>();
        for (const sub of submissions)
          if ((latest.get(sub.studentId)?.attemptNumber ?? 0) < sub.attemptNumber)
            latest.set(sub.studentId, sub);
        return {
          ...row,
          audienceCount: row._count.recipients,
          submissionCount: latest.size,
          gradedCount: [...latest.values()].filter((s) => s.status !== 'WAITING_FOR_GRADING')
            .length,
        };
      }),
    };
  }
  async create(actor: AuthenticatedUser, lessonId: string, dto: CreateAssignmentDto) {
    const data = settings(dto);
    if (dto.completionRule === 'PASSED' && (dto.passingScore === undefined ||
      dto.passingScore > (dto.maxScore ?? 10)))
      throw new BadRequestException('Điểm đạt yêu cầu phải nằm trong thang điểm bài tập');
    return this.atomic(async (db) => {
      const lesson = await this.content.authorizeTeacherLesson(actor, lessonId, db);
      if (lesson.status === 'ARCHIVED' || lesson.topic.status === 'ARCHIVED')
        throw new ConflictException('Khôi phục bài học trước khi tạo bài tập');
      const context = await this.academic(lesson, dto.termId, db, true);
      await this.touchAcademic(context, db);
      await this.touchTeacher(actor, lesson, db);
      await this.touchParents(lesson, db);
      return db.assignment.create({
        data: {
          lessonId,
          termId: dto.termId,
          assessmentPurpose: dto.assessmentPurpose ?? 'REGULAR',
          title: cleanTitle(dto.title),
          description: dto.description?.trim() ?? '',
          instructions: dto.instructions ?? '',
          createdBy: actor.id,
          status: 'DRAFT',
          requiredForCompletion: dto.requiredForCompletion ?? true,
          completionRule: dto.completionRule ?? 'SUBMITTED',
          passingScore: dto.passingScore ?? null,
          ...data,
        },
      });
    });
  }
  async update(actor: AuthenticatedUser, id: string, dto: UpdateAssignmentDto) {
    return this.atomic(async (db) => {
      const row = await this.assignment(id, db);
      const lesson = await this.writeTeacher(actor, row, db);
      if (row.revision !== dto.revision)
        throw new ConflictException('Bài tập đã thay đổi. Hãy tải lại');
      const data = settings(dto, row);
      const nextRule = dto.completionRule ?? row.completionRule;
      const nextPassingScore = dto.passingScore ?? row.passingScore;
      if (nextRule === 'PASSED' && (nextPassingScore === null ||
        nextPassingScore > (dto.maxScore ?? row.maxScore)))
        throw new BadRequestException('Điểm đạt yêu cầu phải nằm trong thang điểm bài tập');
      if (
        row.publishedAt &&
        ((dto.assessmentPurpose !== undefined && dto.assessmentPurpose !== row.assessmentPurpose) || (dto.termId !== undefined && dto.termId !== row.termId) ||
          ['maxScore', 'submissionType', 'allowResubmit', 'maxAttempts'].some(
            (key) => data[key as keyof typeof data] !== row[key as keyof Assignment],
          ))
      )
        throw new ConflictException(
          'Không đổi học kỳ, thang điểm hoặc chính sách lần nộp sau khi đã công bố',
        );
      if (dto.termId !== undefined) {
        const lesson = await this.teacher(actor, row, db, false);
        const context = await this.academic(lesson, dto.termId, db, true);
        await this.touchAcademic(context, db);
      }
      const updated = await db.assignment.update({
        where: { id },
        data: {
          ...data,
          ...(dto.assessmentPurpose === undefined ? {} : { assessmentPurpose: dto.assessmentPurpose }),
          ...(dto.requiredForCompletion === undefined ? {} : { requiredForCompletion: dto.requiredForCompletion }),
          ...(dto.completionRule === undefined ? {} : { completionRule: dto.completionRule }),
          ...(dto.passingScore === undefined ? {} : { passingScore: dto.passingScore }),
          ...(dto.termId === undefined ? {} : { termId: dto.termId }),
          ...(dto.title === undefined ? {} : { title: cleanTitle(dto.title) }),
          ...(dto.description === undefined ? {} : { description: dto.description?.trim() ?? '' }),
          ...(dto.instructions === undefined ? {} : { instructions: dto.instructions ?? '' }),
          revision: { increment: 1 },
        },
      });
      if (row.status === 'PUBLISHED' && (updated.requiredForCompletion !== row.requiredForCompletion ||
        updated.completionRule !== row.completionRule || updated.passingScore !== row.passingScore ||
        updated.availableFrom?.getTime() !== row.availableFrom?.getTime()))
        await db.lesson.update({ where: { id: row.lessonId }, data: { requirementRevision: { increment: 1 } } });
      if (row.publishedAt && updated.title !== row.title && this.grades) {
        await this.grades.touchOpenTerm(db, row.termId);
        await this.gradeItem(db, updated, lesson);
      }
      await this.audit(
        db,
        actor,
        id,
        undefined,
        'ASSIGNMENT_UPDATED',
        snapshot(row),
        snapshot(updated),
      );
      return updated;
    });
  }
  async lifecycle(actor: AuthenticatedUser, id: string, dto: AssignmentLifecycleDto) {
    return this.atomic(async (db) => {
      const row = await this.assignment(id, db);
      const lesson =
        dto.status === 'PUBLISHED'
          ? await this.writeTeacher(actor, row, db)
          : await this.teacher(actor, row, db);
      if (dto.status !== 'PUBLISHED') await this.touchTeacher(actor, lesson, db);
      if (row.revision !== dto.revision)
        throw new ConflictException('Bài tập đã thay đổi. Hãy tải lại');
      if (dto.status === 'ARCHIVED' && await db.submission.count({ where: { assignmentId: id, status: { not: 'RETURNED' } } }))
        throw new ConflictException('Cần chấm và trả bài trước khi lưu trữ bài tập');
      if (row.status === dto.status) {
        if (dto.status === 'PUBLISHED') await this.gradeItem(db, row, lesson);
        return row;
      }
      if (dto.status === 'PUBLISHED') {
        if (
          lesson.deletedAt ||
          lesson.topic.deletedAt ||
          lesson.status === 'ARCHIVED' ||
          lesson.topic.status === 'ARCHIVED'
        )
          throw new ConflictException('Khôi phục nội dung cha trước khi công bố');
        validateDeadlines(row);
        if (!row.publishedAt) {
          const enrollments = await db.classStudentEnrollment.findMany({
            where: {
              classId: lesson.topic.classId,
              isActive: true,
              ...live,
              student: { role: 'STUDENT', status: 'ACTIVE' },
            },
            include: { student: { select: { fullName: true, accountName: true } } },
          });
          for (const enrollment of enrollments) {
            // Serialize against removal; assignments never expand their historical roster silently.
            await db.classStudentEnrollment.update({
              where: { id: enrollment.id },
              data: { updatedAt: this.clock.now() },
            });
            await db.assignmentRecipient.create({
              data: {
                assignmentId: id,
                studentId: enrollment.studentId,
                enrollmentId: enrollment.id,
                studentName: enrollment.student.fullName,
                studentAccount: enrollment.student.accountName,
                assignedAt: this.clock.now(),
              },
            });
          }
          await this.notify(
            db,
            actor,
            row,
            lesson.topic.classId,
            lesson.topic.subjectId,
            enrollments.map((e) => e.studentId),
          );
        }
      }
      const updated = await db.assignment.update({
        where: { id },
        data: {
          status: dto.status,
          revision: { increment: 1 },
          ...(dto.status === 'PUBLISHED' && !row.publishedAt
            ? { publishedAt: this.clock.now(), publishedSnapshot: snapshot(row) }
            : {}),
        },
      });
      if (row.requiredForCompletion !== false)
        await db.lesson.update({ where: { id: row.lessonId }, data: { requirementRevision: { increment: 1 } } });
      if (dto.status === 'PUBLISHED') await this.gradeItem(db, updated, lesson);
      if (dto.status === 'ARCHIVED' && this.grades)
        await this.grades.archiveSourceItem(db, 'ASSIGNMENT', id);
      await this.audit(
        db,
        actor,
        id,
        undefined,
        'ASSIGNMENT_LIFECYCLE',
        { status: row.status, publishedAt: row.publishedAt?.toISOString() ?? null },
        { status: updated.status, publishedAt: updated.publishedAt?.toISOString() ?? null },
      );
      return updated;
    });
  }
  async remove(actor: AuthenticatedUser, id: string) {
    return this.atomic(async (db) => {
      const row = await this.assignment(id, db);
      await this.writeTeacher(actor, row, db);
      if (
        row.status !== 'DRAFT' ||
        row.publishedAt ||
        (await db.submission.count({ where: { assignmentId: id } }))
      )
        throw new ConflictException('Bài tập đã công bố hoặc có bài nộp phải được lưu trữ');
      return db.assignment.update({
        where: { id },
        data: { deletedAt: this.clock.now(), revision: { increment: 1 } },
      });
    });
  }

  async teacherDetail(actor: AuthenticatedUser, id: string, filter = 'ALL') {
    const row = await this.assignment(id);
    const lesson = await this.teacher(actor, row);
    const [recipients, attempts, context] = await Promise.all([
      this.prisma.assignmentRecipient.findMany({
        where: { assignmentId: id },
        orderBy: [{ studentName: 'asc' }, { id: 'asc' }],
      }),
      this.prisma.submission.findMany({
        where: { assignmentId: id },
        include: attemptInclude,
        orderBy: { attemptNumber: 'desc' },
      }),
      this.academic(lesson, row.termId),
    ]);
    const memberships = await this.prisma.classStudentEnrollment.findMany({ where: {
      classId: lesson.topic.classId, id: { in: recipients.map((recipient) => recipient.enrollmentId) },
    }, select: { id: true, studentId: true, joinedAt: true, isActive: true, deletedAt: true } });
    const now = this.clock.now();
    const rows = recipients.map((recipient) => {
      const history = attempts.filter((s) => s.studentId === recipient.studentId);
      const latest = history[0] ?? null;
      const membership = memberships.find((member) => member.studentId === recipient.studentId);
      const current = membership?.isActive && !membership.deletedAt && recipientCoversMembership(recipient, membership);
      const missingPreviously = missingBeforeWithdrawal(effectiveAssignment(row, recipient.learningOverride), recipient, membership);
      return {
        ...recipient,
        state: !latest && !recipient.excusedAt && !current ? missingPreviously ? 'MISSING' : 'NO_CURRENT_ACCESS' :
          recipientState(effectiveAssignment(row, recipient.learningOverride), recipient, latest, now),
        effectiveDueAt: effectiveAssignment(row, recipient.learningOverride).dueAt,
        latest: latest ? publicAttempt(latest) : null,
        attempts: history.map((attempt) => publicAttempt(attempt)),
      };
    });
    const expected = rows.filter((r) => !r.excusedAt && r.state !== 'NO_CURRENT_ACCESS');
    const summary = {
      assigned: rows.length,
      excused: rows.filter((r) => r.excusedAt).length,
      noCurrentAccess: rows.filter((r) => r.state === 'NO_CURRENT_ACCESS').length,
      expected: expected.length,
      expectedSubmitted: expected.filter((r) => r.latest).length,
      submitted: rows.filter((r) => r.latest).length,
      onTime: rows.filter((r) => r.latest && !r.latest.isLate).length,
      late: rows.filter((r) => r.latest?.isLate).length,
      notSubmitted: expected.filter((r) => !r.latest).length,
      missing: expected.filter((r) => r.state === 'MISSING').length,
      ungraded: expected.filter((r) => r.latest?.status === 'WAITING_FOR_GRADING').length,
      graded: rows.filter((r) => r.latest && r.latest.status !== 'WAITING_FOR_GRADING').length,
      returned: rows.filter((r) => r.latest?.returnedAt).length,
      attemptCount: attempts.length,
    };
    const matches = (r: (typeof rows)[number]) => {
      if (filter === 'ALL') return true;
      if (filter === 'SUBMITTED') return !!r.latest;
      if (filter === 'LATE') return !!r.latest?.isLate && !r.excusedAt;
      if (filter === 'NOT_SUBMITTED') return !r.latest && !r.excusedAt && r.state !== 'NO_CURRENT_ACCESS';
      if (filter === 'UNGRADED') return r.latest?.status === 'WAITING_FOR_GRADING' && !r.excusedAt;
      if (filter === 'GRADED') return !!r.latest && r.latest.status !== 'WAITING_FOR_GRADING';
      if (filter === 'EXCUSED') return !!r.excusedAt;
      throw new BadRequestException('Bộ lọc bài nộp không hợp lệ');
    };
    // Validate even an empty audience.
    if (
      !['ALL', 'SUBMITTED', 'LATE', 'NOT_SUBMITTED', 'UNGRADED', 'GRADED', 'EXCUSED'].includes(
        filter,
      )
    )
      throw new BadRequestException('Bộ lọc bài nộp không hợp lệ');
    return {
      assignment: row,
      lesson,
      term: context.term,
      classId: lesson.topic.classId,
      summary,
      recipients: rows.filter(matches),
      serverNow: now,
    };
  }
  async teacherAttempt(actor: AuthenticatedUser, id: string) {
    const attempt = await this.prisma.submission.findUnique({
      where: { id },
      include: attemptInclude,
    });
    if (!attempt) throw new NotFoundException('Không tìm thấy bài nộp');
    const row = await this.assignment(attempt.assignmentId);
    await this.teacher(actor, row);
    const audit = await this.prisma.gradeRecordAudit.findMany({
      // Canonical GradeItem/StudentGrade changes have their own ledger audit rows.
      // This endpoint shows the submission grading history, so do not duplicate
      // those events alongside the original submission-level audit entries.
      where: {
        submissionId: id,
        sourceType: 'ASSIGNMENT',
        action: { in: ['GRADE_SAVED', 'GRADE_RETURNED'] },
      },
      orderBy: { createdAt: 'asc' },
    });
    return { assignment: row, attempt: publicAttempt(attempt), audit };
  }

  async studentList(actor: AuthenticatedUser, lessonId?: string, history = false) {
    this.student(actor);
    const rows = await this.prisma.assignment.findMany({
      where: {
        ...live,
        ...(lessonId ? { lessonId } : {}),
        recipients: { some: { studentId: actor.id } },
      },
      orderBy: [{ createdAt: 'desc' }, { id: 'asc' }],
    });
    const result: Awaited<ReturnType<AssignmentService['studentDetail']>>[] = [];
    for (const row of rows) {
      try {
        result.push(await this.studentDetail(actor, row.id, history));
      } catch (error) {
        if (!(error instanceof NotFoundException)) throw error;
      }
    }
    return { assignments: result, serverNow: this.clock.now() };
  }
  async studentDetail(actor: AuthenticatedUser, id: string, history = false) {
    this.student(actor);
    let row = await this.assignment(id);
    const recipient = await this.prisma.assignmentRecipient.findUnique({
      where: { assignmentId_studentId: { assignmentId: id, studentId: actor.id } },
    });
    if (!recipient || !row.publishedAt)
      throw new NotFoundException('Không tìm thấy bài tập được giao');
    row = effectiveAssignment(row, recipient.learningOverride);
    let eligible = false;
    let unlocked = false;
    let upcomingPreview = false;
    try {
      // A published assignment may advertise its opening time before submissions
      // are enabled. Keep the normal source authorization, but mask its content.
      upcomingPreview = !history && row.status === 'PUBLISHED' && !row.deletedAt &&
        Boolean(row.availableFrom && this.clock.now() < row.availableFrom);
      const { lesson } = await this.activeStudent(actor, row, this.prisma, upcomingPreview);
      const context = await this.academic(lesson, row.termId);
      eligible = true;
      unlocked =
        !upcomingPreview &&
        context.cls.isActive &&
        !context.term.deletedAt &&
        !context.year.deletedAt &&
        context.year.status !== 'COMPLETED' &&
        context.term.status === 'ACTIVE';
    } catch (error) {
      if (!(error instanceof NotFoundException)) throw error;
    }
    if (!history && !eligible) throw new NotFoundException('Không tìm thấy bài tập đang hoạt động');
    const attempts = await this.prisma.submission.findMany({
      where: { assignmentId: id, studentId: actor.id },
      include: attemptInclude,
      orderBy: { attemptNumber: 'desc' },
    });
    const now = this.clock.now();
    const latest = attempts[0] ?? null;
    const oldMembership = history && !eligible && !attempts.length ? await this.prisma.classStudentEnrollment.findFirst({
      where: { id: recipient.enrollmentId }, select: { id: true, joinedAt: true, deletedAt: true },
    }) : null;
    // A history route must not expose a newly published assignment hidden behind
    // draft parents/future availability. An inactive recipient needs actual own work.
    const atLimit =
      (!row.allowResubmit && recipient.lastAttemptNumber > 0) ||
      (row.maxAttempts !== null && recipient.lastAttemptNumber >= row.maxAttempts);
    const window = submissionWindow(row, now);
    const published = row.publishedSnapshot as Prisma.JsonObject | null;
    // History never reveals current unpublished instructions or draft grade values.
    const assignment =
      upcomingPreview && eligible
        ? { ...row, description: '', instructions: '', publishedSnapshot: null }
        : history && !eligible
        ? {
            id: row.id,
            lessonId: row.lessonId,
            termId: row.termId,
            title: typeof published?.title === 'string' ? published.title : 'Bài tập',
            publishedAt: row.publishedAt,
            maxScore: typeof published?.maxScore === 'number' ? published.maxScore : row.maxScore,
            dueAt: published?.dueAt ?? null,
            availableFrom: published?.availableFrom ?? null,
            cutoffAt: published?.cutoffAt ?? null,
            description: attempts.length ? (attempts[0].assignmentSnapshot as Prisma.JsonObject)?.description ?? '' : '',
            instructions: attempts.length ? (attempts[0].assignmentSnapshot as Prisma.JsonObject)?.instructions ?? '' : '',
            status: 'HISTORY',
            submissionType: published?.submissionType ?? 'TEXT_AND_FILE',
            allowResubmit: false,
            maxAttempts: row.maxAttempts,
            allowLateSubmission: false,
          }
        : row;
    return {
      assignment,
      recipient: {
        assignedAt: recipient.assignedAt,
        excusedAt: recipient.excusedAt,
        excuseReason: recipient.excuseReason,
      },
      state: history && !eligible && !attempts.length && !recipient.excusedAt
        ? missingBeforeWithdrawal(row, recipient, oldMembership) ? 'MISSING' : 'NO_CURRENT_ACCESS'
        : recipientState(row, recipient, latest, now, true),
      attempts: attempts.map((s) => publicAttempt(s, true)),
      canSubmit:
        !history &&
        eligible &&
        unlocked &&
        !recipient.excusedAt &&
        !atLimit &&
        ['ON_TIME', 'LATE'].includes(window),
      window,
      historyOnly: history,
      participationStatus: history && !eligible && !attempts.length ? 'NO_CURRENT_ACCESS' : 'ASSIGNED',
      serverNow: now,
    };
  }

  async submit(actor: AuthenticatedUser, id: string, dto: SubmitAssignmentDto) {
    this.student(actor);
    const textContent = dto.textContent?.trim() ?? '';
    const fileIds = [...(dto.fileIds ?? [])].sort();
    if (
      !/^[a-zA-Z0-9_-]{16,100}$/.test(dto.idempotencyKey) ||
      textContent.length > 50000 ||
      fileIds.length > MAX_FILES ||
      new Set(fileIds).size !== fileIds.length
    )
      throw new BadRequestException('Dữ liệu nộp bài không hợp lệ');
    const payloadHash = createHash('sha256')
      .update(JSON.stringify({ textContent, fileIds }))
      .digest('hex');
    return this.atomic(async (db) => {
      const row = await this.assignment(id, db);
      const recipient = await db.assignmentRecipient.findUnique({
        where: { assignmentId_studentId: { assignmentId: id, studentId: actor.id } },
      });
      if (!recipient) throw new NotFoundException('Bài tập không được giao cho học sinh');
      const existing = await db.submission.findUnique({
        where: {
          assignmentId_studentId_idempotencyKey: {
            assignmentId: id,
            studentId: actor.id,
            idempotencyKey: dto.idempotencyKey,
          },
        },
        include: attemptInclude,
      });
      if (existing) {
        if (existing.payloadHash !== payloadHash)
          throw new ConflictException('Khóa nộp bài đã dùng cho nội dung khác');
        return publicAttempt(existing, true);
      }
      const { lesson, policy } = await this.activeStudent(actor, row, db);
      const context = await this.academic(lesson, row.termId, db, true, 'LEARN');
      if (recipient.excusedAt) throw new ConflictException('Học sinh được miễn bài tập này');
      assertAttempts(row, recipient.lastAttemptNumber);
      if (
        (!textContent && !fileIds.length) ||
        (row.submissionType === 'TEXT' && (!textContent || fileIds.length)) ||
        (row.submissionType === 'FILE' && (!fileIds.length || textContent))
      )
        throw new BadRequestException('Nội dung không phù hợp loại bài nộp');
      const files = await db.submissionFile.findMany({
        where: {
          id: { in: fileIds },
          assignmentId: id,
          studentId: actor.id,
          status: 'READY',
          OR: [{ submissionId: null }, { submissionId: { isSet: false } }],
        },
      });
      if (
        files.length !== fileIds.length ||
        files.some((f) => !f.sealedKey) ||
        files.reduce((sum, f) => sum + f.size, 0) > MAX_TOTAL
      )
        throw new BadRequestException('File chưa sẵn sàng, đã dùng hoặc vượt tổng 25 MB');
      await this.touchAcademic(context, db);
      await this.touchParents(lesson, db, true);
      const membership = await db.classStudentEnrollment.updateMany({
        where: { studentId: actor.id, classId: lesson.topic.classId, isActive: true, ...live },
        data: { updatedAt: this.clock.now() },
      });
      const teaching = await db.subjectTeacherAssignment.updateMany({
        where: {
          classId: lesson.topic.classId,
          subjectId: lesson.topic.subjectId,
          isActive: true,
          ...live,
        },
        data: { updatedAt: this.clock.now() },
      });
      const assignment = await db.assignment.updateMany({
        where: { id, status: 'PUBLISHED', revision: row.revision, ...live },
        data: { revision: { increment: 1 } },
      });
      const recipientLock = await db.assignmentRecipient.updateMany({
        where: { id: recipient.id, revision: recipient.revision },
        data: { revision: { increment: 1 }, lastAttemptNumber: { increment: 1 } },
      });
      if ([membership, teaching, assignment, recipientLock].some((result) => result.count !== 1))
        throw new ConflictException('Quyền hoặc bài tập vừa thay đổi');
      // Final server validation happens after upload confirmation and write locks.
      const submittedAt = this.clock.now();
      if (
        !isContentVisible(lesson, submittedAt) ||
        !isContentVisible(lesson.topic, submittedAt, true)
      )
        throw new ConflictException('Bài học đã hết thời gian truy cập');
      const isLate = assertSubmissionWindow(policy, submittedAt);
      const attempt = await db.submission.create({
        data: {
          assignmentId: id,
          studentId: actor.id,
          attemptNumber: recipient.lastAttemptNumber + 1,
          idempotencyKey: dto.idempotencyKey,
          payloadHash,
          textContent,
          submittedAt,
          isLate,
          maxScore: row.maxScore,
          assignmentSnapshot: snapshot(policy),
          status: 'WAITING_FOR_GRADING',
        },
      });
      for (const file of files) {
        const attached = await db.submissionFile.updateMany({
          where: {
            id: file.id,
            revision: file.revision,
            OR: [{ submissionId: null }, { submissionId: { isSet: false } }],
          },
          data: { submissionId: attempt.id, revision: { increment: 1 } },
        });
        if (attached.count !== 1)
          throw new ConflictException('File vừa được dùng trong lần nộp khác');
      }
      await this.progress?.reconcileLesson(actor.id, row.lessonId, db);
      return publicAttempt(
        await db.submission.findUniqueOrThrow({
          where: { id: attempt.id },
          include: attemptInclude,
        }),
        true,
      );
    }, true);
  }

  async upload(actor: AuthenticatedUser, id: string, dto: SubmissionUploadDto) {
    this.student(actor);
    const row = await this.assignment(id);
    const { recipient, lesson, policy } = await this.activeStudent(actor, row);
    await this.academic(lesson, row.termId, this.prisma, true, 'LEARN');
    if (recipient.excusedAt) throw new ConflictException('Học sinh được miễn bài tập');
    assertAttempts(row, recipient.lastAttemptNumber);
    assertSubmissionWindow(policy, this.clock.now());
    if (row.submissionType === 'TEXT')
      throw new BadRequestException('Bài tập chỉ nhận nội dung văn bản');
    const allowed =
      /^(application\/(pdf|msword|vnd\.openxmlformats-officedocument\.(wordprocessingml\.document|spreadsheetml\.sheet|presentationml\.presentation)|vnd\.ms-(excel|powerpoint)|zip|x-zip-compressed)|text\/(plain|csv)|image\/(jpeg|png|webp))$/;
    if (
      !allowed.test(dto.contentType) ||
      !Number.isInteger(dto.fileSize) ||
      dto.fileSize <= 0 ||
      dto.fileSize > MAX_FILE
    )
      throw new BadRequestException('Loại file không được hỗ trợ hoặc vượt 10 MB');
    const safeName =
      dto.fileName
        .replace(/\\/g, '/')
        .split('/')
        .pop()!
        .replace(/[^a-zA-Z0-9._-]/g, '_')
        .slice(-180) || 'file';
    const uploadKey = `assignment-uploads/${id}/${actor.id}/${randomUUID()}-${safeName}`;
    await this.storage.assertPrivateSubmissionStorage(id, actor.id);
    const uploadUrl = await this.storage.createUploadUrl(uploadKey, dto.contentType);
    const file = await this.prisma.submissionFile.create({
      data: {
        assignmentId: id,
        studentId: actor.id,
        originalName: dto.fileName,
        mimeType: dto.contentType,
        size: dto.fileSize,
        uploadKey,
        status: 'PENDING',
      },
      select: fileSelect,
    });
    return { file, uploadUrl, method: 'PUT', expiresIn: 600 };
  }
  async confirmUpload(actor: AuthenticatedUser, id: string) {
    this.student(actor);
    const file = await this.prisma.submissionFile.findFirst({ where: { id, studentId: actor.id } });
    if (!file) throw new NotFoundException('Không tìm thấy file của học sinh');
    if (file.status === 'READY')
      return this.prisma.submissionFile.findUniqueOrThrow({ where: { id }, select: fileSelect });
    const row = await this.assignment(file.assignmentId);
    const { recipient, lesson, policy } = await this.activeStudent(actor, row);
    await this.academic(lesson, row.termId, this.prisma, true, 'LEARN');
    if (recipient.excusedAt) throw new ConflictException('Học sinh được miễn bài tập');
    assertSubmissionWindow(policy, this.clock.now());
    await this.storage.assertPrivateSubmissionStorage(row.id, actor.id);
    const metadata = await this.storage.getObjectMetadata(file.uploadKey);
    if (metadata.size !== file.size || metadata.contentType !== file.mimeType)
      throw new BadRequestException('File upload không khớp dung lượng/loại đã khai báo');
    const body = await this.storage.getObjectBuffer(file.uploadKey);
    if (body.length !== file.size || body.length > MAX_FILE)
      throw new BadRequestException('File upload không khớp dung lượng');
    const sealedKey = `assignment-files/${file.assignmentId}/${actor.id}/${file.id}/${randomUUID()}`;
    await this.storage.putObject(sealedKey, body, file.mimeType);
    const sha256 = createHash('sha256').update(body).digest('hex');
    return this.atomic(async (db) => {
      const current = await db.submissionFile.findUniqueOrThrow({ where: { id } });
      if (current.status === 'READY')
        return db.submissionFile.findUniqueOrThrow({ where: { id }, select: fileSelect });
      return db.submissionFile.update({
        where: { id },
        data: {
          sealedKey,
          sha256,
          status: 'READY',
          confirmedAt: this.clock.now(),
          revision: { increment: 1 },
        },
        select: fileSelect,
      });
    }, true);
  }
  async fileAccess(actor: AuthenticatedUser, id: string) {
    const file = await this.prisma.submissionFile.findUnique({ where: { id } });
    if (!file || file.status !== 'READY' || !file.sealedKey)
      throw new NotFoundException('Không tìm thấy file sẵn sàng');
    if (actor.role === UserRole.STUDENT) {
      if (file.studentId !== actor.id)
        throw new NotFoundException('Không tìm thấy file của học sinh');
      const recipient = await this.prisma.assignmentRecipient.findUnique({
        where: { assignmentId_studentId: { assignmentId: file.assignmentId, studentId: actor.id } },
      });
      if (!recipient) throw new NotFoundException('Không tìm thấy bài tập được giao');
    } else {
      const row = await this.assignment(file.assignmentId);
      await this.teacher(actor, row);
      if (!file.submissionId) throw new NotFoundException('File chưa được nộp');
    }
    await this.storage.assertObjectPrivate(file.sealedKey);
    return {
      url: await this.storage.createDownloadUrl(file.sealedKey, file.originalName, 900),
      expiresIn: 900,
    };
  }

  async grade(actor: AuthenticatedUser, id: string, dto: GradeSubmissionDto) {
    return this.atomic(async (db) => {
      const attempt = await db.submission.findUnique({ where: { id }, include: attemptInclude });
      if (!attempt) throw new NotFoundException('Không tìm thấy bài nộp');
      const row = await this.assignment(attempt.assignmentId, db);
      // Archived lesson/assignment still permits grading historical work in an open term.
      const lesson = await this.teacher(actor, row, db);
      const context = await this.academic(lesson, row.termId, db, true, 'GRADE');
      await this.touchAcademic(context, db);
      await this.touchTeacher(actor, lesson, db);
      if (attempt.revision !== dto.revision)
        throw new ConflictException('Điểm vừa thay đổi. Hãy tải lại');
      validateScore(dto.score, attempt.maxScore);
      const recipient = await db.assignmentRecipient.findUnique({
        where: { assignmentId_studentId: { assignmentId: row.id, studentId: attempt.studentId } },
      });
      if (recipient?.excusedAt)
        throw new ConflictException('Học sinh được miễn; bỏ miễn trước khi chấm');
      if (recipient)
        await db.assignmentRecipient.update({
          where: { id: recipient.id },
          data: { revision: { increment: 1 } },
        });
      const feedback = dto.feedback ?? '';
      const updated = await db.submission.update({
        where: { id },
        data: {
          score: dto.score,
          feedback,
          gradedAt: this.clock.now(),
          gradedBy: actor.id,
          status: 'GRADED_DRAFT',
          revision: { increment: 1 },
        },
        include: attemptInclude,
      });
      await this.audit(
        db,
        actor,
        row.id,
        attempt.studentId,
        'GRADE_SAVED',
        { score: attempt.score, feedback: attempt.feedback, status: attempt.status },
        { score: updated.score, feedback: updated.feedback, status: updated.status },
        id,
        dto.reason,
      );
      const item = await this.gradeItem(db, row, lesson);
      if (item && this.grades) await this.grades.setGrade(db, {
        item, studentId: attempt.studentId, evaluationStatus: GradeEvaluationStatus.GRADED,
        rawScore: updated.score, sourceAttemptId: id, actorId: actor.id,
        gradedAt: updated.gradedAt, feedback: updated.feedback, publish: false, reason: dto.reason ?? 'ASSIGNMENT_GRADE_DRAFT',
      });
      await this.progress?.reconcileLesson(attempt.studentId, row.lessonId, db);
      return publicAttempt(updated);
    });
  }
  async returnGrade(actor: AuthenticatedUser, id: string, dto: ReturnSubmissionDto) {
    return this.atomic(async (db) => {
      const attempt = await db.submission.findUnique({ where: { id }, include: attemptInclude });
      if (!attempt) throw new NotFoundException('Không tìm thấy bài nộp');
      const row = await this.assignment(attempt.assignmentId, db);
      const lesson = await this.teacher(actor, row, db);
      const context = await this.academic(lesson, row.termId, db, true, 'GRADE');
      await this.touchAcademic(context, db);
      await this.touchTeacher(actor, lesson, db);
      if (attempt.revision !== dto.revision)
        throw new ConflictException('Điểm vừa thay đổi. Hãy tải lại');
      if (attempt.status !== 'GRADED_DRAFT' || attempt.score === null)
        throw new ConflictException('Lưu điểm nháp trước khi trả kết quả');
      const recipient = await db.assignmentRecipient.findUnique({
        where: { assignmentId_studentId: { assignmentId: row.id, studentId: attempt.studentId } },
      });
      if (recipient?.excusedAt) throw new ConflictException('Học sinh được miễn bài tập');
      if (recipient)
        await db.assignmentRecipient.update({
          where: { id: recipient.id },
          data: { revision: { increment: 1 } },
        });
      const updated = await db.submission.update({
        where: { id },
        data: {
          returnedScore: attempt.score,
          returnedFeedback: attempt.feedback,
          returnedAt: this.clock.now(),
          returnedBy: actor.id,
          status: 'RETURNED',
          revision: { increment: 1 },
        },
        include: attemptInclude,
      });
      await this.audit(
        db,
        actor,
        row.id,
        attempt.studentId,
        'GRADE_RETURNED',
        { score: attempt.returnedScore, feedback: attempt.returnedFeedback },
        { score: updated.returnedScore, feedback: updated.returnedFeedback },
        id,
        dto.reason,
      );
      const returned = await db.submission.findMany({ where: { assignmentId: row.id, studentId: attempt.studentId, returnedAt: { not: null } } });
      const selected = returned.filter((r) => r.returnedScore !== null && r.maxScore > 0)
        .sort((a, b) => b.returnedScore! / b.maxScore - a.returnedScore! / a.maxScore || b.attemptNumber - a.attemptNumber)[0] ?? updated;
      const item = await this.gradeItem(db, row, lesson);
      if (item && this.grades) await this.grades.setGrade(db, {
        item, studentId: attempt.studentId, evaluationStatus: GradeEvaluationStatus.GRADED,
        rawScore: selectedGradeScore({ score: selected.returnedScore, maxScore: selected.maxScore }, item.maxScore), sourceAttemptId: selected.id, actorId: actor.id,
        gradedAt: selected.gradedAt, feedback: selected.returnedFeedback ?? '', publish: true,
        publishedAt: updated.returnedAt ?? undefined, reason: dto.reason ?? 'ASSIGNMENT_RETURN',
      });
      await this.progress?.reconcileLesson(attempt.studentId, row.lessonId, db);
      await this.notify(
        db,
        actor,
        row,
        lesson.topic.classId,
        lesson.topic.subjectId,
        [attempt.studentId],
        true,
      );
      return publicAttempt(updated);
    });
  }
  async grantException(actor: AuthenticatedUser, id: string, studentId: string, dto: AssignmentExceptionDto) {
    return this.atomic(async (db) => {
      const row = await this.assignment(id, db);
      const lesson = await this.writeTeacher(actor, row, db);
      if (row.status !== 'PUBLISHED' || row.revision !== dto.revision)
        throw new ConflictException('Bài tập chưa cho làm hoặc vừa thay đổi; tải lại trước khi gia hạn');
      const dueAt = requiredInstant(dto.dueAt), cutoffAt = requiredInstant(dto.cutoffAt);
      validateDeadlines({ ...row, dueAt, cutoffAt });
      if (dto.reason.trim().length < 3 || cutoffAt <= this.clock.now() ||
        (row.dueAt && dueAt < row.dueAt) || (row.cutoffAt && cutoffAt < row.cutoffAt))
        throw new BadRequestException('Gia hạn cần lý do và không được rút ngắn thời hạn chung');
      const term = await db.term.findFirst({ where: { id: row.termId, ...live } });
      if (!term?.endsAt || !term.startsAt || calendarDay(dueAt) < calendarDay(term.startsAt) ||
        calendarDay(cutoffAt) > calendarDay(term.endsAt) ||
        [lesson.availableUntil, lesson.topic.availableUntil].some((end) => end && cutoffAt > end))
        throw new ConflictException('Gia hạn phải nằm trong học kỳ và lịch mở nội dung cha');
      const enrollment = await db.classStudentEnrollment.findFirst({ where: {
        classId: lesson.topic.classId, studentId, isActive: true, ...live,
        student: { role: 'STUDENT', status: 'ACTIVE', ...live },
      }, include: { student: { select: { fullName: true, accountName: true } } } });
      if (!enrollment) throw new NotFoundException('Học sinh không còn thuộc lớp đang học');
      const membership = await db.classStudentEnrollment.updateMany({ where: { id: enrollment.id, isActive: true, ...live },
        data: { updatedAt: this.clock.now() } });
      const locked = await db.assignment.updateMany({ where: { id, revision: dto.revision, status: 'PUBLISHED', ...live },
        data: { revision: { increment: 1 } } });
      if (membership.count !== 1 || locked.count !== 1) throw new ConflictException('Quyền hoặc bài tập vừa thay đổi');
      const previous = await db.assignmentRecipient.findUnique({ where: { assignmentId_studentId: { assignmentId: id, studentId } } });
      if (previous?.excusedAt) throw new ConflictException('Học sinh đang được miễn bài; cần xử lý miễn trước');
      if (previous?.learningOverride) {
        const old = effectiveAssignment(row, previous.learningOverride);
        if ((old.dueAt && dueAt < old.dueAt) || (old.cutoffAt && cutoffAt < old.cutoffAt))
          throw new ConflictException('Không rút ngắn gia hạn cá nhân đã cấp');
      }
      const learningOverride = { dueAt: dueAt.toISOString(), cutoffAt: cutoffAt.toISOString(),
        reason: dto.reason.trim(), grantedBy: actor.id, grantedAt: this.clock.now().toISOString() };
      const recipient = previous ? await db.assignmentRecipient.update({ where: { id: previous.id },
        data: { learningOverride, enrollmentId: enrollment.id, revision: { increment: 1 } } }) : await db.assignmentRecipient.create({ data: {
        assignmentId: id, studentId, enrollmentId: enrollment.id,
        studentName: enrollment.student.fullName, studentAccount: enrollment.student.accountName, learningOverride,
      } });
      await this.audit(db, actor, id, studentId, previous ? 'INDIVIDUAL_EXTENSION' : 'LATE_ENROLLMENT_ASSIGNED',
        { learningOverride: previous?.learningOverride ?? null }, { learningOverride }, undefined, dto.reason.trim());
      return { recipient, assignmentRevision: dto.revision + 1 };
    });
  }

  async excuse(actor: AuthenticatedUser, id: string, studentId: string, dto: ExcuseRecipientDto) {
    return this.atomic(async (db) => {
      const row = await this.assignment(id, db);
      const lesson = await this.teacher(actor, row, db);
      const context = await this.academic(lesson, row.termId, db, true);
      await this.touchAcademic(context, db);
      await this.touchTeacher(actor, lesson, db);
      const recipient = await db.assignmentRecipient.findUnique({
        where: { assignmentId_studentId: { assignmentId: id, studentId } },
      });
      if (!recipient) throw new NotFoundException('Học sinh không thuộc đối tượng được giao');
      if (recipient.revision !== dto.revision)
        throw new ConflictException('Trạng thái học sinh vừa thay đổi');
      if (!dto.reason.trim()) throw new BadRequestException('Cần lý do miễn/bỏ miễn');
      const updated = await db.assignmentRecipient.update({
        where: { id: recipient.id },
        data: {
          excusedAt: dto.excused ? this.clock.now() : null,
          excusedBy: dto.excused ? actor.id : null,
          excuseReason: dto.reason.trim(),
          revision: { increment: 1 },
        },
      });
      await this.audit(
        db,
        actor,
        id,
        studentId,
        dto.excused ? 'EXCUSED' : 'EXCUSE_REMOVED',
        { excused: !!recipient.excusedAt, reason: recipient.excuseReason },
        { excused: dto.excused, reason: dto.reason.trim() },
        undefined,
        dto.reason,
      );
      const item = await this.gradeItem(db, row, lesson);
      if (item && this.grades) {
        const latestReturned = dto.excused ? null : await db.submission.findFirst({
          where: { assignmentId: id, studentId, status: 'RETURNED', returnedScore: { not: null } },
          orderBy: { returnedAt: 'desc' },
        });
        await this.grades.setGrade(db, {
          item, studentId,
          evaluationStatus: dto.excused ? GradeEvaluationStatus.EXCUSED :
            latestReturned ? GradeEvaluationStatus.GRADED : GradeEvaluationStatus.NOT_GRADED,
          rawScore: dto.excused ? null : latestReturned?.returnedScore ?? null,
          sourceAttemptId: latestReturned?.id ?? null, actorId: actor.id,
          publish: true, reason: dto.reason,
        });
      }
      await this.progress?.reconcileLesson(studentId, row.lessonId, db);
      return updated;
    });
  }
}
