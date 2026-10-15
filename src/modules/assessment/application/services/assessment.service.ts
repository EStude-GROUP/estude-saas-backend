import { withinAcademicWindow, exclusiveEnd } from '../../../academic-data/domain/academic-dates';
import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Injectable,
  Logger,
  NotFoundException,
  Optional,
  ServiceUnavailableException,
} from '@nestjs/common';
import { createHash } from 'node:crypto';
import { OnModuleDestroy, OnModuleInit } from '@nestjs/common';
import {
  AttemptStatus,
  ExamAttemptGradingStatus,
  ExamResultStatus,
  GradeEvaluationStatus,
  ExamKind,
  ExamStatus,
  LearningMaterialStatus,
  NotificationKind,
  Prisma,
  QuestionOrigin,
  QuestionType,
  TeacherReviewStatus,
  UserRole,
} from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { effectiveExam, exceptionObject, highestFinalized, requiredInstant, selectedGradeScore } from '../../../calendar/learning-exceptions';
import { ExamExceptionDto } from '../../../calendar/learning-exception.dto';
import { calendarDay } from '../../../calendar/calendar-time';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { normalizeSearchKeyword } from '../../../../common/utils/search-keyword.util';
import { CreateExamDto, CreateMakeupExamDto, RegradeExamQuestionDto, ResolveExamQuestionDto, UpdateExamDto } from '../dto/exam.dto';
import { FinalizeManualAttemptDto, GradeEssayDto, SaveAnswerDto, SubmitAttemptDto } from '../dto/attempt.dto';
import { AnalyzeExamListDto, CreateExamInsightActionDto, UpdateExamStudentReviewDto } from '../dto/exam-report.dto';
import { PasswordHasher } from '../../../auth/domain/services/password-hasher';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { UnifiedGradebookService, sourceKey } from '../../../academic-data/application/services/unified-gradebook.service';
import { ProgressService } from '../../../academic-data/application/services/progress.service';
import { requireWritableExamTerm } from '../../../academic-data/domain/exam-academic-boundary';
import { EngagementService } from '../../../engagement/application/services/engagement.service';
import { ClassReportAiInput, ClassReportAiService } from './class-report-ai.service';
import {
  BulkMoveQuestionsDto,
  BulkMoveQuestionsToFolderDto,
  CreateQuestionFolderDto,
  CreateQuestionDto,
  ListQuestionsQueryDto,
  QuestionOptionDto,
  RenameQuestionFolderDto,
  UpdateQuestionDto,
} from '../dto/question.dto';
import { ASSIGNED_EXAM_WHERE, AssignedExamRecord, isAssignedExamRecord } from '../../domain/assigned-exam';
import { currentExamLearning, hasExamContinuationProof } from '../../domain/exam-learning-access';
import { objectiveIdentity } from '../../domain/learning-evidence';
import { StudyEvidenceService } from './study-evidence.service';

type JsonObject = Record<string, unknown>;
type ExamAttemptRecord = Prisma.ExamAttemptGetPayload<object> & {
  expiresAt?: Date | null;
};
type AttemptQuestionSnapshot = {
  questionId: string;
  points: number;
  order: number;
  type: QuestionType;
  options: QuestionOptionDto[];
  correctOptionIds: string[];
  content?: string;
  explanation?: string;
  topicName?: string;
  topicId?: string;
  difficulty?: string;
  objectiveId?: string;
  snapshotVersion?: number;
  imageKey?: string | null;
  imageMimeType?: string | null;
  imageEnabled?: boolean;
  faultPolicy?: 'FULL_CREDIT' | 'EXCLUDE';
};
type ManualEssayGrade = { questionId: string; score: number; feedback: string; gradedBy: string; gradedAt: string };
type StudentExamStatus = 'UPCOMING' | 'AVAILABLE' | 'IN_PROGRESS' | 'SUBMITTED' | 'ENDED';
type StudentExamAttempt = Pick<
  ExamAttemptRecord,
  'id' | 'status' | 'startedAt' | 'expiresAt' | 'submittedAt' | 'gradingStatus'
>;
type ExamResponseExtra = {
  attemptedCount?: number;
  teacherName?: string;
  studentStatus?: StudentExamStatus;
  currentAttempt?: {
    id: string;
    status: AttemptStatus;
    startedAt: Date;
    expiresAt: Date;
    submittedAt: Date | null;
  } | null;
  attemptsUsed?: number;
  hasFinalizedAttempt?: boolean;
  attemptsRemaining?: number;
  canStart?: boolean;
  canResume?: boolean;
  historyOnly?: boolean;
};

const QUESTION_NOT_DELETED: Prisma.QuestionWhereInput = {
  OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
};

const EXAM_NOT_DELETED: Prisma.ExamWhereInput = {
  OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
};

const ASSIGNED_EXAM_NOT_DELETED: Prisma.ExamWhereInput = {
  ...EXAM_NOT_DELETED,
  ...ASSIGNED_EXAM_WHERE,
};

const ENROLLMENT_NOT_DELETED: Prisma.ClassStudentEnrollmentWhereInput = {
  OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
};

const MAX_EXAM_VERSIONS = 10;
const MIN_ITEM_ANALYSIS_SAMPLE = 10;
const ESTABLISHED_ITEM_ANALYSIS_SAMPLE = 20;
const MIN_DISTRACTOR_SELECTION_RATE = 0.05;

function asObject(value: Prisma.JsonValue): JsonObject {
  return value && typeof value === 'object' && !Array.isArray(value) ? value : {};
}

function asArray<T>(value: Prisma.JsonValue): T[] {
  return Array.isArray(value) ? (value as T[]) : [];
}

function asStringArray(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((item): item is string => typeof item === 'string')
    : [];
}

function asAttemptQuestionSnapshots(value: Prisma.JsonValue | null): AttemptQuestionSnapshot[] {
  const snapshots: AttemptQuestionSnapshot[] = [];
  for (const item of asArray<JsonObject>(value)) {
    if (
      typeof item.questionId !== 'string' ||
      typeof item.points !== 'number' ||
      typeof item.order !== 'number' ||
      !Object.values(QuestionType).includes(item.type as QuestionType) ||
      !Array.isArray(item.options) ||
      !Array.isArray(item.correctOptionIds)
    ) {
      return [];
    }
    snapshots.push({
      questionId: item.questionId,
      points: item.points,
      order: item.order,
      type: item.type as QuestionType,
      options: item.options as QuestionOptionDto[],
      correctOptionIds: asStringArray(item.correctOptionIds),
      ...(item.faultPolicy === 'FULL_CREDIT' || item.faultPolicy === 'EXCLUDE' ? { faultPolicy: item.faultPolicy } : {}),
      ...(typeof item.content === 'string' ? { content: item.content } : {}),
      ...(typeof item.explanation === 'string' ? { explanation: item.explanation } : {}),
      ...(typeof item.topicName === 'string' ? { topicName: item.topicName } : {}),
      ...(typeof item.topicId === 'string' ? { topicId: item.topicId } : {}),
      ...(typeof item.difficulty === 'string' ? { difficulty: item.difficulty } : {}),
      ...(typeof item.objectiveId === 'string' ? { objectiveId: item.objectiveId } : {}),
      ...(typeof item.snapshotVersion === 'number' ? { snapshotVersion: item.snapshotVersion } : {}),
      ...(typeof item.imageKey === 'string' ? { imageKey: item.imageKey } : {}),
      ...(typeof item.imageMimeType === 'string' ? { imageMimeType: item.imageMimeType } : {}),
      ...(typeof item.imageEnabled === 'boolean' ? { imageEnabled: item.imageEnabled } : {}),
    });
  }
  return snapshots;
}

function deterministicShuffle<T>(items: T[], seed: string): T[] {
  const shuffled = [...items];
  let state = createHash('sha256').update(seed).digest().readUInt32BE(0);
  for (let index = shuffled.length - 1; index > 0; index -= 1) {
    state = (Math.imul(state, 1_664_525) + 1_013_904_223) >>> 0;
    const targetIndex = state % (index + 1);
    [shuffled[index], shuffled[targetIndex]] = [shuffled[targetIndex], shuffled[index]];
  }
  return shuffled;
}

function optionLabel(index: number): string {
  return index < 26 ? String.fromCharCode(65 + index) : String(index + 1);
}

function roundScore(value: number): number {
  return Math.round((value + Number.EPSILON) * 100) / 100;
}

function objectiveSubtotal(questions: AttemptQuestionSnapshot[], answers: JsonObject[]) {
  let score = 0;
  let correctCount = 0;
  for (const question of questions) {
    if (question.faultPolicy === 'EXCLUDE') continue;
    if (question.faultPolicy === 'FULL_CREDIT') { score += question.points; continue; }
    if (question.type === QuestionType.ESSAY) continue;
    const answer = answers.find((item) => item.questionId === question.questionId);
    const expected = [...question.correctOptionIds].sort();
    const actual = asStringArray(answer?.selectedOptionIds).sort();
    if (expected.length > 0 && expected.length === actual.length &&
      expected.every((value, index) => value === actual[index])) {
      score += question.points;
      correctCount++;
    }
  }
  return { score: roundScore(score), correctCount };
}

function recoveredScore(questions: AttemptQuestionSnapshot[], answers: JsonObject[], manual: ManualEssayGrade[] = []) {
  const objective = objectiveSubtotal(questions, answers);
  const total = questions.reduce((sum, q) => sum + q.points, 0);
  const included = questions.filter((q) => q.faultPolicy !== 'EXCLUDE').reduce((sum, q) => sum + q.points, 0);
  if (!questions.length) return objective; // Quarantined legacy attempt stays PARTIAL.
  if (included <= 0) throw new BadRequestException('Không thể loại toàn bộ điểm của đề');
  const essay = questions.filter((q) => q.type === QuestionType.ESSAY && !q.faultPolicy)
    .reduce((sum, q) => sum + (manual.find((g) => g.questionId === q.questionId)?.score ?? 0), 0);
  return { score: roundScore((objective.score + essay) * total / included), correctCount: objective.correctCount };
}

function gradeExamId(exam: { id: string; makeupOfExamId?: string | null }) { return exam.makeupOfExamId ?? exam.id; }

function average(values: number[]): number | null {
  return values.length
    ? roundScore(values.reduce((sum, value) => sum + value, 0) / values.length)
    : null;
}

function median(values: number[]): number | null {
  if (!values.length) return null;
  const sorted = [...values].sort((left, right) => left - right);
  const middle = Math.floor(sorted.length / 2);
  return sorted.length % 2
    ? roundScore(sorted[middle])
    : roundScore((sorted[middle - 1] + sorted[middle]) / 2);
}

function pearsonCorrelation(pairs: Array<{ itemScore: number; restScore: number }>): number | null {
  if (pairs.length < MIN_ITEM_ANALYSIS_SAMPLE) return null;
  const itemMean = pairs.reduce((sum, pair) => sum + pair.itemScore, 0) / pairs.length;
  const restMean = pairs.reduce((sum, pair) => sum + pair.restScore, 0) / pairs.length;
  let covariance = 0;
  let itemVariance = 0;
  let restVariance = 0;
  for (const pair of pairs) {
    const itemDelta = pair.itemScore - itemMean;
    const restDelta = pair.restScore - restMean;
    covariance += itemDelta * restDelta;
    itemVariance += itemDelta ** 2;
    restVariance += restDelta ** 2;
  }
  const denominator = Math.sqrt(itemVariance * restVariance);
  return denominator > 0 ? roundScore(covariance / denominator) : null;
}

@Injectable()
export class AssessmentService implements OnModuleInit, OnModuleDestroy {
  private readonly logger = new Logger(AssessmentService.name);
  private expirationTimer?: ReturnType<typeof setInterval>;

  private async gradeFamily(db: Prisma.TransactionClient, exam: Prisma.ExamGetPayload<object>): Promise<Prisma.ExamAttemptWhereInput> {
    const root = gradeExamId(exam);
    const children = await db.exam.findMany({ where: { makeupOfExamId: root, teacherId: exam.teacherId,
      classId: exam.classId, subjectId: exam.subjectId, termId: exam.termId, published: true }, select: { id: true } });
    return children.length ? { examId: { in: [root, ...children.map((e) => e.id)] } } : { examId: root };
  }

  onModuleInit() {
    this.expirationTimer = setInterval(() => {
      void this.sweepExpiredAttempts().catch((error: unknown) =>
        this.logger.error('Exam auto-submit sweep failed', error));
    }, 30_000);
    this.expirationTimer.unref();
  }

  onModuleDestroy() {
    if (this.expirationTimer) clearInterval(this.expirationTimer);
  }

  async sweepExpiredAttempts() {
    const due = await this.prisma.examAttempt.findMany({ where: {
      autoSubmitEligible: true, status: AttemptStatus.IN_PROGRESS,
      expiresAt: { lte: new Date() },
    }, orderBy: { expiresAt: 'asc' }, take: 50 });
    let finalized = 0;
    for (const attempt of due) {
      try {
        const exam = await this.requireExamRecord(attempt.examId);
        await this.finalizeAttempt(attempt, exam);
        finalized++;
      } catch (error) {
        this.logger.warn(`Exam auto-submit failed for attempt ${attempt.id}: ${String(error)}`);
      }
    }
    return finalized;
  }

  constructor(
    private readonly prisma: PrismaService,
    private readonly passwordHasher?: PasswordHasher,
    private readonly storage?: S3StorageService,
    private readonly engagementService?: EngagementService,
    private readonly classReportAi?: ClassReportAiService,
    private readonly grades?: UnifiedGradebookService,
    @Optional() private readonly progress?: ProgressService,
    @Optional() private readonly studyEvidence?: StudyEvidenceService,
  ) {}

  private async resolveExamTerm(classId: string, startsAt: unknown, requestedTermId?: string) {
    const cls = await this.prisma.schoolClass.findUnique({ where: { id: classId } });
    if (!cls) throw new BadRequestException('Lớp của bài kiểm tra không tồn tại');
    const start = typeof startsAt === 'string' ? new Date(startsAt) : null;
    if (!start || !Number.isFinite(start.getTime())) throw new BadRequestException('Ngày bắt đầu bài kiểm tra không hợp lệ');
    const terms = await this.prisma.term.findMany({ where: {
      academicYearId: cls.academicYearId,
      deletedAt: null,
    } });
    if (requestedTermId) {
      const selected = terms.find((term) => term.id === requestedTermId && withinAcademicWindow(start, term));
      if (!selected) throw new BadRequestException('Học kỳ được chọn không khớp lớp và lịch bài kiểm tra');
      return { term: selected, academicYearId: cls.academicYearId };
    }
    throw new BadRequestException('Hãy chọn học kỳ cụ thể; hệ thống không tự suy học kỳ từ ngày kiểm tra');
  }

  async listQuestions(teacherId: string, filters: ListQuestionsQueryDto) {
    if (filters.subjectId) {
      await this.requireTeacherSubjectAccess(teacherId, filters.subjectId);
    }
    const page = filters.page ?? 1;
    const questions = await this.prisma.question.findMany({
      where: {
        teacherId,
        ...QUESTION_NOT_DELETED,
        subjectId: filters.subjectId,
        topicId: filters.topicId,
        difficulty: filters.difficulty,
        type: filters.type,
        ...(filters.search
          ? { keyword: { contains: normalizeSearchKeyword(filters.search) } }
          : {}),
      },
      orderBy: { updatedAt: 'desc' },
      ...(filters.limit ? { skip: (page - 1) * filters.limit, take: filters.limit } : {}),
    });
    return questions.map((question) => this.serializeQuestion(question));
  }

  async getQuestion(id: string, teacherId: string) {
    const question = await this.prisma.question.findFirst({
      where: { id, teacherId, ...QUESTION_NOT_DELETED },
    });
    if (!question) throw new NotFoundException('Không tìm thấy câu hỏi');
    return this.serializeQuestion(question);
  }

  async listQuestionFolders(teacherId: string) {
    return this.prisma.questionFolder.findMany({
      where: { teacherId },
      orderBy: [{ depth: 'asc' }, { name: 'asc' }],
    });
  }

  async createQuestionFolder(dto: CreateQuestionFolderDto, teacherId: string) {
    const name = dto.name.trim();
    if (!name) throw new BadRequestException('Tên thư mục không được để trống');
    const parent = dto.parentId ? await this.requireQuestionFolder(dto.parentId, teacherId) : null;
    const depth = (parent?.depth ?? 0) + 1;
    if (depth > 3) throw new BadRequestException('Thư mục chỉ được tạo tối đa 3 cấp');
    const nameKey = name.toLocaleLowerCase('vi');
    const duplicate = await this.prisma.questionFolder.findFirst({
      where: { teacherId, parentId: parent?.id ?? null, nameKey },
      select: { id: true },
    });
    if (duplicate) throw new ConflictException('Đã có thư mục cùng tên ở cấp này');
    try {
      return await this.prisma.questionFolder.create({
        data: {
          teacherId,
          parentId: parent?.id ?? null,
          name,
          nameKey,
          depth,
        },
      });
    } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2002') {
        throw new ConflictException('Đã có thư mục cùng tên ở cấp này');
      }
      throw error;
    }
  }

  async renameQuestionFolder(id: string, dto: RenameQuestionFolderDto, teacherId: string) {
    const folder = await this.requireQuestionFolder(id, teacherId);
    const name = dto.name.trim();
    if (!name) throw new BadRequestException('Tên thư mục không được để trống');
    const nameKey = name.toLocaleLowerCase('vi');
    const duplicate = await this.prisma.questionFolder.findFirst({
      where: { teacherId, parentId: folder.parentId, nameKey, id: { not: id } },
      select: { id: true },
    });
    if (duplicate) throw new ConflictException('Đã có thư mục cùng tên ở cấp này');
    try {
      return await this.prisma.questionFolder.update({
        where: { id },
        data: { name, nameKey },
      });
    } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2002') {
        throw new ConflictException('Đã có thư mục cùng tên ở cấp này');
      }
      throw error;
    }
  }

  async deleteQuestionFolder(id: string, teacherId: string) {
    await this.requireQuestionFolder(id, teacherId);
    const [childCount, questionCount] = await Promise.all([
      this.prisma.questionFolder.count({ where: { teacherId, parentId: id } }),
      this.prisma.question.count({ where: { teacherId, folderId: id, ...QUESTION_NOT_DELETED } }),
    ]);
    if (childCount || questionCount) {
      throw new BadRequestException(
        'Hãy chuyển hoặc xóa hết thư mục con và câu hỏi trước khi xóa thư mục',
      );
    }
    await this.prisma.questionFolder.delete({ where: { id } });
    return {};
  }

  async bulkMoveQuestionsToFolder(dto: BulkMoveQuestionsToFolderDto, teacherId: string) {
    const questionIds = [...new Set(dto.questionIds)];
    if (questionIds.length !== dto.questionIds.length) {
      throw new BadRequestException('Danh sách câu hỏi không được trùng lặp');
    }
    if (dto.folderId) await this.requireQuestionFolder(dto.folderId, teacherId);
    const questions = await this.prisma.question.findMany({
      where: { id: { in: questionIds }, teacherId, ...QUESTION_NOT_DELETED },
      select: { id: true },
    });
    if (questions.length !== questionIds.length) {
      throw new NotFoundException('Một hoặc nhiều câu hỏi không còn tồn tại');
    }
    await this.prisma.question.updateMany({
      where: { id: { in: questionIds }, teacherId, ...QUESTION_NOT_DELETED },
      data: { folderId: dto.folderId ?? null },
    });
    return { movedCount: questionIds.length, folderId: dto.folderId ?? null };
  }

  private async requireQuestionFolder(id: string, teacherId: string) {
    if (!/^[a-f\d]{24}$/i.test(id)) throw new BadRequestException('Mã thư mục không hợp lệ');
    const folder = await this.prisma.questionFolder.findFirst({ where: { id, teacherId } });
    if (!folder) throw new NotFoundException('Không tìm thấy thư mục');
    return folder;
  }

  async createQuestion(dto: CreateQuestionDto, teacherId: string) {
    const [assignment, topic] = await Promise.all([
      this.requireTeacherSubjectAccess(teacherId, dto.subjectId),
      dto.topicId ? this.requireTopicForSubject(dto.topicId, dto.subjectId) : Promise.resolve(null),
      dto.folderId ? this.requireQuestionFolder(dto.folderId, teacherId) : Promise.resolve(null),
    ]);
    const subjectName = assignment.subject.vietnameseName || assignment.subject.name;
    this.validateQuestionDefinition({ ...dto, defaultPoints: dto.defaultPoints ?? 1 });
    const question = await this.prisma.question.create({
      data: {
        teacherId,
        folderId: dto.folderId ?? null,
        origin: QuestionOrigin.MANUAL,
        subjectId: dto.subjectId,
        subjectName,
        topicId: topic?.id ?? null,
        topicName: topic?.name ?? '',
        content: dto.content.trim(),
        type: dto.type,
        difficulty: dto.difficulty,
        options: dto.options as unknown as Prisma.InputJsonValue,
        correctOptionIds: dto.correctOptionIds,
        defaultPoints: dto.defaultPoints ?? 1,
        explanation: dto.explanation ?? '',
        disabled: dto.disabled ?? false,
        keyword: normalizeSearchKeyword(dto.content, subjectName, topic?.name, dto.explanation),
        deletedAt: null,
      },
    });
    return this.serializeQuestion(question);
  }

  async updateQuestion(id: string, dto: UpdateQuestionDto, teacherId: string) {
    const current = await this.requireQuestion(id, teacherId);
    if (dto.folderId) await this.requireQuestionFolder(dto.folderId, teacherId);
    const onlyUpdatesStatus =
      dto.disabled !== undefined &&
      Object.entries(dto).every(([field, value]) => field === 'disabled' || value === undefined);
    if (onlyUpdatesStatus) {
      const question = await this.prisma.question.update({
        where: { id },
        data: { disabled: dto.disabled },
      });
      return this.serializeQuestion(question);
    }

    await this.ensureQuestionEditable(id, teacherId);
    const categorizationChanged =
      (dto.subjectId !== undefined && dto.subjectId !== current.subjectId) ||
      (dto.topicId !== undefined && dto.topicId !== current.topicId);
    if (categorizationChanged) {
      await this.snapshotQuestionTopicsInExistingExams([current], teacherId);
    }
    const subjectId = dto.subjectId ?? current.subjectId;
    const topicId = dto.topicId === undefined ? current.topicId : dto.topicId;
    const [assignment, topic] = await Promise.all([
      this.requireTeacherSubjectAccess(teacherId, subjectId),
      topicId ? this.requireTopicForSubject(topicId, subjectId) : Promise.resolve(null),
    ]);
    const subjectName = assignment.subject.vietnameseName || assignment.subject.name;
    this.validateQuestionDefinition({
      content: dto.content ?? current.content,
      type: dto.type ?? current.type,
      options: dto.options ?? asArray<QuestionOptionDto>(current.options),
      correctOptionIds: dto.correctOptionIds ?? asArray<string>(current.correctOptionIds),
      defaultPoints: dto.defaultPoints ?? current.defaultPoints,
    });
    const question = await this.prisma.question.update({
      where: { id },
      data: {
        folderId: dto.folderId,
        subjectId: dto.subjectId,
        subjectName,
        topicId: dto.topicId === undefined ? undefined : (topic?.id ?? null),
        topicName: topic?.name ?? '',
        content: dto.content?.trim(),
        type: dto.type,
        difficulty: dto.difficulty,
        options: dto.options as unknown as Prisma.InputJsonValue | undefined,
        correctOptionIds: dto.correctOptionIds,
        defaultPoints: dto.defaultPoints,
        explanation: dto.explanation,
        disabled: dto.disabled,
        keyword: normalizeSearchKeyword(
          dto.content ?? current.content,
          subjectName,
          topic?.name,
          dto.explanation ?? current.explanation,
        ),
      },
    });
    return this.serializeQuestion(question);
  }

  async deleteQuestion(id: string, teacherId: string) {
    await this.requireQuestion(id, teacherId);
    await this.ensureQuestionEditable(id, teacherId);
    await this.prisma.question.update({ where: { id }, data: { deletedAt: new Date() } });
    return {};
  }

  async uploadQuestionImage(id: string, teacherId: string, file?: Express.Multer.File) {
    if (!file) throw new BadRequestException('Vui lòng chọn ảnh câu hỏi');
    if (file.mimetype !== 'image/png' || file.size > 5 * 1024 * 1024) {
      throw new BadRequestException('Ảnh câu hỏi phải là PNG và không vượt quá 5 MB');
    }
    const question = await this.requireQuestion(id, teacherId);
    await this.ensureQuestionEditable(id, teacherId);
    const storage = this.requireStorage();
    const key = storage.buildQuestionImageKey({ teacherId, questionId: id });
    await storage.putObject(key, file.buffer, 'image/png');
    if (question.imageKey) await this.deleteUnreferencedQuestionImage(question.imageKey);
    const updated = await this.prisma.question.update({
      where: { id },
      data: { imageKey: key, imageMimeType: 'image/png', imageEnabled: true },
    });
    return {
      ...this.serializeQuestion(updated),
      imageUrl: await storage.createPreviewUrl(key, `question-${id}.png`, 'image/png'),
    };
  }

  private async deleteUnreferencedQuestionImage(key: string) {
    // A frozen question may still need this object after the original exam is archived/deleted.
    // Keep it on audit failure as well; a later storage cleanup can reconcile unreferenced files.
    try {
      const result = await this.prisma.$runCommandRaw({
        count: 'exam_attempts',
        query: { 'question_snapshot.imageKey': key },
      });
      if (typeof result.n !== 'number' || result.n > 0) return;
      await this.requireStorage().deleteObject(key);
    } catch {
      this.logger.warn('Không xóa ảnh câu hỏi khi chưa xác nhận được tham chiếu snapshot');
    }
  }

  async getQuestionImage(id: string, teacherId: string) {
    const question = await this.requireQuestion(id, teacherId);
    if (!question.imageKey || !question.imageEnabled)
      throw new NotFoundException('Câu hỏi chưa có ảnh');
    return {
      url: await this.requireStorage().createPreviewUrl(
        question.imageKey,
        `question-${id}.png`,
        question.imageMimeType ?? 'image/png',
      ),
    };
  }

  async removeQuestionImage(id: string, teacherId: string) {
    const question = await this.requireQuestion(id, teacherId);
    await this.ensureQuestionEditable(id, teacherId);
    await this.prisma.question.update({
      where: { id },
      data: { imageKey: null, imageMimeType: null, imageEnabled: false },
    });
    if (question.imageKey) await this.deleteUnreferencedQuestionImage(question.imageKey);
    return {};
  }

  async bulkMoveQuestions(dto: BulkMoveQuestionsDto, teacherId: string) {
    const questionIds = [...new Set(dto.questionIds)];
    if (questionIds.length !== dto.questionIds.length) {
      throw new BadRequestException('Danh sách câu hỏi không được trùng lặp');
    }
    const newTopicName = dto.newTopicName?.trim();
    if (dto.topicId && newTopicName) {
      throw new BadRequestException('Chỉ được chọn chủ đề có sẵn hoặc tạo chủ đề mới');
    }

    const questions = await this.prisma.question.findMany({
      where: { id: { in: questionIds }, teacherId, ...QUESTION_NOT_DELETED },
    });
    if (questions.length !== questionIds.length) {
      throw new NotFoundException('Một hoặc nhiều câu hỏi không còn tồn tại');
    }
    const subject = await this.requireActiveSubject(dto.subjectId);
    const subjectName = subject.vietnameseName || subject.name;

    let topic: { id: string; name: string } | null = null;
    if (dto.topicId) {
      topic = await this.requireTopicForSubject(dto.topicId, dto.subjectId);
    } else if (newTopicName) {
      const existingTopic = await this.prisma.topic.findFirst({
        where: { subjectId: dto.subjectId, name: newTopicName, isActive: true },
        select: { id: true, name: true },
      });
      topic =
        existingTopic ??
        (await this.prisma.topic.create({
          data: {
            subjectId: dto.subjectId,
            name: newTopicName,
            description: '',
            keyword: normalizeSearchKeyword(newTopicName),
          },
          select: { id: true, name: true },
        }));
    }

    await this.snapshotQuestionTopicsInExistingExams(questions, teacherId);
    const updatedQuestions = await Promise.all(
      questions.map((question) =>
        this.prisma.question.update({
          where: { id: question.id },
          data: {
            subjectId: dto.subjectId,
            subjectName,
            topicId: topic?.id ?? null,
            topicName: topic?.name ?? '',
            keyword: normalizeSearchKeyword(
              question.content,
              subjectName,
              topic?.name,
              question.explanation,
            ),
          },
        }),
      ),
    );
    const updatedById = new Map(
      updatedQuestions.map((question) => [question.id, this.serializeQuestion(question)]),
    );
    return {
      topic,
      questions: questionIds.map((id) => updatedById.get(id)),
    };
  }

  async listExams(user: AuthenticatedUser) {
    const teaching = user.permissions?.includes('exams.read') === true;
    let classIds: string[] | undefined;
    let recipientExamIds: string[] = [];
    let ownedAttempts: ExamAttemptRecord[] = [];
    const personalOverrides = new Map<string, unknown>();
    const teachingAssignments = teaching ? await this.prisma.subjectTeacherAssignment.findMany({
      where: { teacherId: user.id, isActive: true, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
        schoolClass: { isActive: true, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] },
        subject: { isActive: true, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] } },
      select: { classId: true, subjectId: true },
    }) : [];
    if (teaching && !teachingAssignments.length) return [];
    if (!teaching) {
      const enrollments = await this.prisma.classStudentEnrollment.findMany({
        where: { studentId: user.id, isActive: true, ...ENROLLMENT_NOT_DELETED },
        select: { classId: true },
      });
      classIds = enrollments.map((enrollment) => enrollment.classId);
      const personalRecipients = await this.prisma.examRecipient.findMany({
        where: { studentId: user.id }, select: { examId: true, learningOverride: true },
      });
      recipientExamIds = personalRecipients.map((recipient) => recipient.examId);
      for (const recipient of personalRecipients) personalOverrides.set(recipient.examId, recipient.learningOverride);
      ownedAttempts = await this.prisma.examAttempt.findMany({ where: { studentId: user.id }, orderBy: { startedAt: 'desc' } });
      if (!classIds.length && !recipientExamIds.length && !ownedAttempts.length) return [];
    }

    const examRows = await this.prisma.exam.findMany({
      where:
        teaching
          ? { AND: [ASSIGNED_EXAM_NOT_DELETED, { OR: [
            ...teachingAssignments.map((assignment) => ({ classId: assignment.classId, subjectId: assignment.subjectId })),
          ] }] }
          : { AND: [ASSIGNED_EXAM_WHERE, { OR: [
            { classId: { in: classIds }, published: true, ...EXAM_NOT_DELETED },
            { id: { in: [...new Set([...recipientExamIds, ...ownedAttempts.map((row) => row.examId)])] } },
          ] }] },
      orderBy: { updatedAt: 'desc' },
    });
    const recipientSet = new Set(recipientExamIds);
    const exams = examRows.filter(isAssignedExamRecord).filter((exam) => teaching ||
      (ownedAttempts.some((row) => row.examId === exam.id) || recipientSet.has(exam.id) ||
        (exam.audienceProvenance !== 'SNAPSHOT' && classIds!.includes(exam.classId))));
    if (!exams.length) return [];

    if (teaching) {
      const attempts = await this.prisma.examAttempt.findMany({
        where: { examId: { in: exams.map((exam) => exam.id) } },
        select: { examId: true, studentId: true },
      });
      const attemptedStudents = new Map<string, Set<string>>();
      for (const attempt of attempts) {
        const students = attemptedStudents.get(attempt.examId) ?? new Set<string>();
        students.add(attempt.studentId);
        attemptedStudents.set(attempt.examId, students);
      }
      return exams.map((exam) =>
        this.serializeExam(exam, {
          attemptedCount: attemptedStudents.get(exam.id)?.size ?? 0,
        }),
      );
    }

    const [attempts, teachers] = await Promise.all([
      Promise.resolve(ownedAttempts),
      this.prisma.user.findMany({
        where: { id: { in: [...new Set(exams.map((exam) => exam.teacherId))] } },
        select: { id: true, fullName: true },
      }),
    ]);
    const teacherNames = new Map(teachers.map((teacher) => [teacher.id, teacher.fullName]));
    const attemptsByExam = new Map<string, ExamAttemptRecord[]>();
    for (const attempt of attempts) {
      const examAttempts = attemptsByExam.get(attempt.examId) ?? [];
      examAttempts.push(attempt);
      attemptsByExam.set(attempt.examId, examAttempts);
    }

    return Promise.all(exams.map(async (original) => {
      const exam = effectiveExam(original, personalOverrides.get(original.id));
      const own = attemptsByExam.get(exam.id) ?? [];
      let current = await currentExamLearning(this.prisma, exam, user.id);
      if (current) {
        try { await this.requireExamAudience(user.id, original); }
        catch (error) { if (error instanceof ForbiddenException) current = false; else throw error; }
      }
      const state = this.getStudentExamState(exam, own);
      const active = own.find((row) => row.id === state.currentAttempt?.id && row.status === 'IN_PROGRESS' &&
        Date.now() < this.getAttemptExpiration(row, asObject(exam.settings)).getTime() &&
        (current || hasExamContinuationProof(row)));
      return this.serializeExam(exam, {
        teacherName: teacherNames.get(exam.teacherId),
        ...state, canStart: current && state.canStart, historyOnly: !current,
        canResume: !!active && !exam.archivedAt && !exam.deletedAt && exam.status !== 'ARCHIVED' &&
          await this.continuationTermOpen(exam.termId),
      }, true);
    }));
  }

  async getExam(id: string, user: AuthenticatedUser) {
    const teaching = user.permissions?.includes('exams.read') === true;
    const exam = await this.prisma.exam.findFirst({
      where: {
        id,
        ...(teaching ? ASSIGNED_EXAM_NOT_DELETED : ASSIGNED_EXAM_WHERE),
      },
    });
    if (!exam || !isAssignedExamRecord(exam)) throw new NotFoundException('Không tìm thấy bài kiểm tra');
    if (teaching)
      await this.requireTeachingAssignment(user.id, exam.classId, exam.subjectId);
    if (!teaching) {
      const attempts = await this.prisma.examAttempt.findMany({
          where: { examId: exam.id, studentId: user.id },
          orderBy: { startedAt: 'desc' },
        });
      const effective = effectiveExam(exam, (await this.prisma.examRecipient.findUnique({
        where: { examId_studentId: { examId: id, studentId: user.id } },
      }))?.learningOverride);
      const recipient = await this.prisma.examRecipient.findUnique({ where: {
        examId_studentId: { examId: id, studentId: user.id },
      } });
      let current = await currentExamLearning(this.prisma, effective, user.id);
      if (current) {
        try { await this.requireExamAudience(user.id, exam); }
        catch (error) { if (error instanceof ForbiddenException) current = false; else throw error; }
      }
      if (!current && !attempts.length && !recipient) throw new ForbiddenException('Không có quyền học hoặc lịch sử bài kiểm tra');
      const teacher = await this.prisma.user.findUnique({ where: { id: exam.teacherId }, select: { fullName: true } });
      const state = this.getStudentExamState(effective, attempts);
      const active = attempts.find((attempt) => attempt.id === state.currentAttempt?.id && attempt.status === AttemptStatus.IN_PROGRESS &&
        Date.now() < this.getAttemptExpiration(attempt, asObject(effective.settings)).getTime() &&
        (current || hasExamContinuationProof(attempt)));
      let canResume = false;
      if (active && !exam.archivedAt && !exam.deletedAt && exam.status !== 'ARCHIVED' && !exam.courseOfferingId) {
        try { await requireWritableExamTerm(this.prisma, exam.termId); canResume = true; }
        catch (error) { if (!(error instanceof ConflictException)) throw error; }
      }
      return this.serializeExam(effective, {
        teacherName: teacher?.fullName,
        ...state, canStart: current && state.canStart, canResume, historyOnly: !current,
      }, true);
    }

    const attempts = await this.prisma.examAttempt.findMany({
      where: { examId: exam.id },
      select: { studentId: true },
    });
    return this.serializeExam(exam, {
      attemptedCount: new Set(attempts.map((attempt) => attempt.studentId)).size,
    });
  }

  async createExam(dto: CreateExamDto, teacherId: string) {
    const assignment = await this.validateExamInput(dto, teacherId);
    await this.validateExamLesson(dto.lessonId, dto.classId, dto.subjectId, false);
    if (dto.completionRule === 'PASSED' && dto.settings.passingScore === undefined)
      throw new BadRequestException('Exam yêu cầu đạt cần cấu hình passingScore');
    const subjectName = assignment.subject.vietnameseName || assignment.subject.name;
    const settings = this.normalizeSettings(dto.settings);
    const questions = await this.snapshotExamQuestions(
      dto.questions,
      teacherId,
      dto.subjectId,
      subjectName,
    );
    if (dto.requiresAccessCode && !dto.accessCode?.trim()) {
      throw new BadRequestException('Vui lòng nhập mật khẩu hoặc mã PIN của bài kiểm tra');
    }
    const accessCodeHash = dto.requiresAccessCode
      ? await this.requirePasswordHasher().hash(dto.accessCode!.trim())
      : null;
    const exam = await this.prisma.exam.create({
      data: {
        kind: ExamKind.ASSIGNED_EXAM,
        assessmentPurpose: dto.assessmentPurpose ?? 'REGULAR',
        teacherId,
        title: dto.title.trim(),
        subjectId: dto.subjectId,
        termId: dto.termId ?? null,
        subjectName,
        classId: dto.classId,
        lessonId: dto.lessonId ?? null,
        requiredForCompletion: dto.requiredForCompletion ?? true,
        completionRule: dto.completionRule ?? 'FINALIZED',
        className: assignment.schoolClass.name,
        topicName: dto.topicName?.trim() ?? '',
        description: dto.description?.trim() ?? '',
        keyword: normalizeSearchKeyword(
          dto.title,
          subjectName,
          assignment.schoolClass.name,
          dto.topicName,
          dto.description,
        ),
        questions: questions as unknown as Prisma.InputJsonValue,
        totalPoints: roundScore(questions.reduce((total, item) => total + item.points, 0)),
        settings: settings as unknown as Prisma.InputJsonValue,
        requiresAccessCode: dto.requiresAccessCode === true,
        accessCodeHash,
        status: ExamStatus.DRAFT,
        published: false,
        resultStatus: ExamResultStatus.UNPUBLISHED,
        deletedAt: null,
      },
    });
    return this.serializeExam(exam);
  }

  async createMakeupExam(sourceId: string, dto: CreateMakeupExamDto, teacherId: string) {
    const source = await this.requireExam(sourceId, teacherId);
    if (source.makeupOfExamId || !source.published || !source.termId || source.archivedAt || source.courseOfferingId ||
      this.calculateStatus(source.settings, true) !== ExamStatus.ENDED)
      throw new ConflictException('Chỉ tạo đề thi bù cho bài gốc đã kết thúc, có học kỳ hợp lệ và chưa lưu trữ');
    if (dto.classId !== source.classId || dto.subjectId !== source.subjectId ||
      (dto.termId && dto.termId !== source.termId) || (dto.lessonId && dto.lessonId !== source.lessonId))
      throw new BadRequestException('Đề thi bù phải giữ lớp, môn, học kỳ và bài học của bài gốc');
    const students = [...new Set(dto.studentIds)];
    if (!students.length || students.length !== dto.studentIds.length || students.length > 1000 || !dto.reason.trim())
      throw new BadRequestException('Chọn danh sách học sinh không trùng và ghi lý do thi bù');
    const originalIds = new Set(asArray<JsonObject>(source.questions).map((q) => q.questionId));
    if (dto.questions.some((q) => originalIds.has(q.questionId)))
      throw new BadRequestException('Đề thi bù riêng phải dùng câu hỏi khác bài gốc đã phát');
    const assignment = await this.validateExamInput(dto, teacherId);
    await this.validateExamLesson(source.lessonId ?? undefined, source.classId, source.subjectId, false);
    const settings = this.normalizeSettings(dto.settings);
    if (requiredInstant(settings.startsAt) <= new Date() || requiredInstant(settings.endsAt) <= new Date())
      throw new BadRequestException('Lịch thi bù phải ở tương lai');
    await this.resolveExamTerm(source.classId, settings.startsAt, source.termId);
    await this.resolveExamTerm(source.classId, settings.endsAt, source.termId);
    const questions = await this.snapshotExamQuestions(dto.questions, teacherId, source.subjectId, source.subjectName);
    if (dto.requiresAccessCode && !dto.accessCode?.trim()) throw new BadRequestException('Cần nhập mã vào thi');
    const hash = dto.requiresAccessCode ? await this.requirePasswordHasher().hash(dto.accessCode!.trim()) : null;
    const payloadHash = createHash('sha256').update(JSON.stringify({ ...dto, studentIds: students.sort() })).digest('hex');
    const id = createHash('sha256').update(`makeup:${source.id}:${teacherId}:${dto.requestKey}`).digest('hex').slice(0, 24);
    const created = await this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, source);
      await requireWritableExamTerm(tx, source.termId, true);
      const fresh = await tx.exam.findUnique({ where: { id: source.id } });
      if (!fresh || fresh.updatedAt.getTime() !== source.updatedAt.getTime() || fresh.archivedAt || fresh.deletedAt)
        throw new ConflictException('Bài gốc vừa thay đổi; tải lại trước khi tạo đề thi bù');
      const existing = await tx.exam.findUnique({ where: { id } });
      if (existing) {
        if (asObject(existing.makeupContext ?? null).payloadHash !== payloadHash)
          throw new ConflictException('Yêu cầu tạo đề đã được dùng với nội dung khác');
        return existing;
      }
      const enrollments = await tx.classStudentEnrollment.findMany({ where: { classId: source.classId,
        studentId: { in: students }, isActive: true, ...ENROLLMENT_NOT_DELETED,
        student: { role: 'STUDENT', status: 'ACTIVE' } } });
      if (enrollments.length !== students.length) throw new ConflictException('Một học sinh đã rời lớp; chọn lại danh sách');
      const item = await tx.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', source.id) } });
      if (!item || item.status === 'ARCHIVED') throw new ConflictException('Bài gốc chưa có cột điểm hợp lệ');
      const result = await tx.exam.create({ data: {
        id, kind: ExamKind.ASSIGNED_EXAM, assessmentPurpose: source.assessmentPurpose, teacherId, title: dto.title.trim(),
        classId: source.classId, subjectId: source.subjectId, termId: source.termId,
        lessonId: source.lessonId, requiredForCompletion: false, completionRule: source.completionRule,
        className: assignment.schoolClass.name, subjectName: assignment.subject.vietnameseName || assignment.subject.name,
        topicName: source.topicName, description: dto.description?.trim() ?? '',
        keyword: normalizeSearchKeyword(dto.title, source.className, source.subjectName),
        questions: questions as unknown as Prisma.InputJsonValue,
        totalPoints: roundScore(questions.reduce((sum, q) => sum + q.points, 0)),
        settings: settings as unknown as Prisma.InputJsonValue, requiresAccessCode: dto.requiresAccessCode === true, accessCodeHash: hash,
        published: false, status: ExamStatus.DRAFT, resultStatus: ExamResultStatus.UNPUBLISHED,
        makeupOfExamId: source.id, makeupContext: { studentIds: students, reason: dto.reason.trim(), payloadHash },
      } });
      await tx.gradeRecordAudit.create({ data: { examId: result.id, sourceType: 'EXAM', actorId: teacherId,
        action: 'EXAM_MAKEUP_CREATED', reason: dto.reason.trim(), before: {},
        after: { makeupOfExamId: source.id, studentIds: students, gradeItemId: item.id } } });
      return result;
    });
    return this.serializeExam(created);
  }

  async updateExam(id: string, dto: UpdateExamDto, teacherId: string) {
    const current = await this.requireExam(id, teacherId);
    if (current.makeupOfExamId) {
      const root = await this.requireExam(current.makeupOfExamId, teacherId);
      if (dto.classId !== root.classId || dto.subjectId !== root.subjectId ||
        (dto.termId && dto.termId !== root.termId) || (dto.lessonId && dto.lessonId !== root.lessonId) ||
        dto.requiredForCompletion === true || dto.questions.some((q) => asArray<JsonObject>(root.questions).some((old) => old.questionId === q.questionId)))
        throw new BadRequestException('Đề thi bù phải giữ context bài gốc và dùng câu hỏi riêng');
    }
    if (current.archivedAt) throw new ConflictException('Exam đã lưu trữ; không thể chỉnh sửa');
    const currentStatus = this.calculateStatus(current.settings, current.published);
    if (current.published && currentStatus !== ExamStatus.SCHEDULED) {
      throw new BadRequestException('Chỉ có thể chỉnh sửa bài kiểm tra chưa bắt đầu');
    }
    const attemptCount = await this.prisma.examAttempt.count({ where: { examId: id } });
    if (attemptCount > 0) {
      throw new BadRequestException('Không thể sửa bài kiểm tra sau khi học sinh đã bắt đầu làm');
    }
    const assignment = await this.validateExamInput(
      dto,
      teacherId,
      current.published,
      asArray<JsonObject>(current.questions),
    );
    const subjectName = assignment.subject.vietnameseName || assignment.subject.name;
    const settings = this.normalizeSettings(dto.settings);
    if (current.published && Date.parse(settings.startsAt) <= Date.now()) {
      throw new BadRequestException(
        'Thời gian bắt đầu của bài kiểm tra đã công bố phải ở tương lai',
      );
    }
    const questions = await this.snapshotExamQuestions(
      dto.questions,
      teacherId,
      dto.subjectId,
      subjectName,
      asArray<JsonObject>(current.questions),
    );
    await this.validateExamLesson(dto.lessonId ?? current.lessonId, dto.classId, dto.subjectId, current.published);
    if ((dto.completionRule ?? current.completionRule) === 'PASSED' && dto.settings.passingScore === undefined)
      throw new BadRequestException('Exam yêu cầu đạt cần cấu hình passingScore');
    const nextTotalPoints = roundScore(questions.reduce((total, item) => total + item.points, 0));
    if (current.published && ((dto.assessmentPurpose !== undefined && dto.assessmentPurpose !== current.assessmentPurpose) || current.classId !== dto.classId || current.subjectId !== dto.subjectId ||
      current.lessonId !== (dto.lessonId ?? current.lessonId) ||
      (dto.termId !== undefined && current.termId !== dto.termId) || current.totalPoints !== nextTotalPoints)) {
      throw new BadRequestException('Không đổi lớp, môn, học kỳ hoặc thang điểm sau khi công bố bài kiểm tra');
    }
    const requiresAccessCode =
      dto.requiresAccessCode ?? current.requiresAccessCode;
    if (requiresAccessCode && !dto.accessCode?.trim() && !current.accessCodeHash) {
      throw new BadRequestException('Vui lòng nhập mật khẩu hoặc mã PIN của bài kiểm tra');
    }
    const accessCodeHash = requiresAccessCode
      ? dto.accessCode?.trim()
        ? await this.requirePasswordHasher().hash(dto.accessCode.trim())
        : current.accessCodeHash
      : null;
    const exam = this.requireAssignedExamContext(await this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, current);
      if (current.classId !== dto.classId || current.subjectId !== dto.subjectId)
        await this.touchExamTeacher(tx, teacherId, dto);
      if (current.published || current.makeupOfExamId) await requireWritableExamTerm(tx, current.termId, true, 'PLAN');
      const changed = await tx.exam.update({ where: { id }, data: {
        title: dto.title.trim(),
        assessmentPurpose: dto.assessmentPurpose ?? current.assessmentPurpose,
        subjectId: dto.subjectId,
        termId: current.published || current.makeupOfExamId ? undefined : (dto.termId ?? null),
        subjectName,
        classId: dto.classId,
        lessonId: current.published ? undefined : (dto.lessonId ?? current.lessonId),
        requiredForCompletion: dto.requiredForCompletion ?? current.requiredForCompletion,
        completionRule: dto.completionRule ?? current.completionRule,
        className: assignment.schoolClass.name,
        topicName: dto.topicName?.trim() ?? '',
        description: dto.description?.trim() ?? '',
        keyword: normalizeSearchKeyword(
          dto.title,
          subjectName,
          assignment.schoolClass.name,
          dto.topicName,
          dto.description,
        ),
        questions: questions as unknown as Prisma.InputJsonValue,
        totalPoints: nextTotalPoints,
        settings: settings as unknown as Prisma.InputJsonValue,
        requiresAccessCode,
        accessCodeHash,
        status: this.calculateStatus(settings as unknown as Prisma.JsonValue, current.published),
      } });
      if (current.published && current.lessonId && (changed.requiredForCompletion !== current.requiredForCompletion ||
        changed.completionRule !== current.completionRule ||
        asObject(changed.settings).passingScore !== asObject(current.settings).passingScore))
        await tx.lesson.update({ where: { id: current.lessonId }, data: { requirementRevision: { increment: 1 } } });
      if (current.published && current.termId && this.grades && !current.makeupOfExamId) {
        const term = await tx.term.findUniqueOrThrow({ where: { id: current.termId } });
        await this.grades.ensureSourceItem(tx, {
        sourceType: 'EXAM', sourceId: id, classId: dto.classId, subjectId: dto.subjectId,
        academicYearId: term.academicYearId, termId: current.termId,
        assessmentPurpose: changed.assessmentPurpose, title: changed.title, maxScore: changed.totalPoints, createdById: teacherId,
        publishedAt: changed.createdAt,
      });
      }
      return changed;
    }));
    if (current.published && this.hasExamNotificationChange(current, exam)) {
      if (current.classId !== exam.classId || current.subjectId !== exam.subjectId) {
        await this.notifyExamChange(current, teacherId, 'REMOVED');
      }
      await this.notifyExamChange(exam, teacherId, 'UPDATED');
    }
    return this.serializeExam(exam);
  }

  async deleteExam(id: string, teacherId: string) {
    const exam = await this.requireExam(id, teacherId);
    const attemptCount = await this.prisma.examAttempt.count({ where: { examId: id } });
    if (attemptCount > 0) {
      throw new BadRequestException('Không thể xóa bài kiểm tra đã có học sinh làm bài');
    }
    await this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, exam);
      if (!exam.makeupOfExamId && (await tx.exam.findMany({ where: { makeupOfExamId: id, ...EXAM_NOT_DELETED }, select: { id: true } })).length)
        throw new ConflictException('Bài gốc còn đề thi bù; không được xóa context điểm chung');
      if (exam.termId) await tx.term.update({ where: { id: exam.termId }, data: { gradeRevision: { increment: 1 } } });
      if (await tx.examAttempt.count({ where: { examId: id } }))
        throw new ConflictException('Bài kiểm tra vừa có học sinh làm bài; không thể xóa');
      await tx.exam.update({ where: { id }, data: { deletedAt: new Date() } });
      if (this.grades) await this.grades.archiveSourceItem(tx, 'EXAM', id);
    });
    if (exam.published) {
      await this.notifyExamChange(exam, teacherId, 'CANCELLED');
    }
    return {};
  }

  async archiveExam(id: string, teacherId: string) {
    const exam = await this.requireExam(id, teacherId);
    if (exam.archivedAt) return this.serializeExam(exam);
    if (this.calculateStatus(exam.settings, exam.published) !== ExamStatus.ENDED)
      throw new BadRequestException('Chỉ lưu trữ Exam sau khi đã đóng');
    const openAttempts = await this.prisma.examAttempt.count({ where: { examId: id, status: AttemptStatus.IN_PROGRESS } });
    if (openAttempts) throw new ConflictException('Cần hoàn tất các lượt làm hết giờ trước khi lưu trữ');
    const archived = await this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, exam);
      if (!exam.makeupOfExamId && (await tx.exam.findMany({ where: { makeupOfExamId: id, AND: [EXAM_NOT_DELETED,
        { OR: [{ archivedAt: null }, { archivedAt: { isSet: false } }] }] }, select: { id: true } })).length)
        throw new ConflictException('Cần hoàn tất và lưu trữ đề thi bù trước bài gốc');
      if (exam.termId) await tx.term.update({ where: { id: exam.termId }, data: { gradeRevision: { increment: 1 } } });
      const recipients = await tx.examRecipient.findMany({ where: { examId: id }, select: { learningOverride: true } });
      if (recipients.some((row) => row.learningOverride &&
        !(Date.parse(String(exceptionObject(row.learningOverride).endsAt)) <= Date.now())))
        throw new ConflictException('Còn lịch kiểm tra riêng chưa kết thúc; không thể lưu trữ');
      if (await tx.examAttempt.count({ where: { examId: id, status: AttemptStatus.IN_PROGRESS } }))
        throw new ConflictException('Còn lượt làm bài chưa hoàn tất; không thể lưu trữ');
      if (await tx.examAttempt.count({ where: { examId: id, status: 'SUBMITTED', OR: [
        { gradingStatus: { not: 'FINALIZED' } }, { gradingStatus: null }, { gradingStatus: { isSet: false } },
      ] } })) throw new ConflictException('Cần chấm xong bài kiểm tra trước khi lưu trữ');
      if (exam.resultStatus !== 'PUBLISHED' && await tx.examAttempt.count({ where: { examId: id, status: 'SUBMITTED' } }))
        throw new ConflictException('Cần trả kết quả trước khi lưu trữ bài kiểm tra');
      if (await tx.examStudentTeacherReview.count({ where: { examId: id, status: 'DRAFT' } }))
        throw new ConflictException('Cần trả nhận xét trước khi lưu trữ bài kiểm tra');
      const sourceItem = await tx.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', gradeExamId(exam)) } });
      if (sourceItem && await tx.studentGrade.count({ where: { gradeItemId: sourceItem.id, publicationStatus: { not: 'PUBLISHED' } } }))
        throw new ConflictException('Còn điểm điều chỉnh chưa trả; không thể lưu trữ');
      const changed = await tx.exam.update({ where: { id }, data: {
        archivedAt: new Date(), status: ExamStatus.ARCHIVED,
      } });
      if (exam.lessonId && exam.requiredForCompletion !== false)
        await tx.lesson.update({ where: { id: exam.lessonId }, data: { requirementRevision: { increment: 1 } } });
      if (this.grades) await this.grades.archiveSourceItem(tx, 'EXAM', id);
      await tx.gradeRecordAudit.create({ data: {
        examId: id, sourceType: 'EXAM', actorId: teacherId, action: 'EXAM_ARCHIVED',
        before: { archivedAt: null }, after: { archivedAt: changed.archivedAt?.toISOString() ?? null },
      } });
      return changed;
    });
    return this.serializeExam(archived);
  }

  async publishExam(id: string, teacherId: string) {
    const exam = await this.requireExam(id, teacherId);
    if (exam.archivedAt) throw new ConflictException('Exam đã lưu trữ; không thể công bố lại');
    if (exam.published) return this.serializeExam(exam);
    const questions = asArray<{ questionId: string; points: number; order: number }>(
      exam.questions,
    );
    const settings = asObject(exam.settings);
    const makeupStudents = exam.makeupOfExamId ? asStringArray(asObject(exam.makeupContext ?? null).studentIds) : null;
    if (makeupStudents && !makeupStudents.length) throw new ConflictException('Đề thi bù thiếu danh sách học sinh được duyệt');
    await this.validateExamLesson(exam.lessonId, exam.classId, exam.subjectId, true);
    await this.validateExamInput(
      {
        title: exam.title,
        subjectId: exam.subjectId,
        subjectName: exam.subjectName,
        classId: exam.classId,
        className: exam.className,
        topicName: exam.topicName,
        description: exam.description,
        questions,
        settings: settings as unknown as CreateExamDto['settings'],
      },
      teacherId,
      true,
      asArray<JsonObject>(exam.questions),
    );
    const frozenQuestions = await this.snapshotExamQuestions(
      questions, teacherId, exam.subjectId, exam.subjectName, asArray<JsonObject>(exam.questions),
    );
    if (frozenQuestions.some((question) => typeof question.content !== 'string' ||
      !Array.isArray(question.options) || !Array.isArray(question.correctOptionIds)))
      throw new ConflictException('Không thể chụp đầy đủ câu hỏi trước khi công bố');
    const termContext = await this.resolveExamTerm(exam.classId, settings.startsAt, exam.termId ?? undefined);
    await this.resolveExamTerm(exam.classId, settings.endsAt, exam.termId ?? undefined);
    const updated = this.requireAssignedExamContext(await this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, exam);
      await requireWritableExamTerm(tx, termContext.term.id, true, 'PLAN');
      if (exam.makeupOfExamId) {
        const freshChild = await tx.exam.findUnique({ where: { id: exam.id } });
        if (!freshChild || freshChild.updatedAt.getTime() !== exam.updatedAt.getTime() || freshChild.deletedAt || freshChild.archivedAt)
          throw new ConflictException('Đề thi bù vừa thay đổi; tải lại trước khi phát đề');
        const root = await tx.exam.findUnique({ where: { id: exam.makeupOfExamId } });
        const rootItem = await tx.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', exam.makeupOfExamId) } });
        if (!root || root.archivedAt || root.deletedAt || root.teacherId !== teacherId || root.termId !== termContext.term.id ||
          root.classId !== exam.classId || root.subjectId !== exam.subjectId || root.lessonId !== exam.lessonId || !root.published ||
          !rootItem || rootItem.status === 'ARCHIVED' || frozenQuestions.some((q) => asArray<JsonObject>(root.questions).some((old) => old.questionId === q.questionId)))
          throw new ConflictException('Bài gốc/cột điểm hoặc câu hỏi thi bù không còn hợp lệ');
      }
      const enrollments = await tx.classStudentEnrollment.findMany({ where: {
        classId: exam.classId, isActive: true, ...ENROLLMENT_NOT_DELETED,
        ...(makeupStudents ? { studentId: { in: makeupStudents } } : {}),
        student: { role: 'STUDENT', status: 'ACTIVE' },
      }, select: { id: true, studentId: true } });
      if (makeupStudents && enrollments.length !== makeupStudents.length)
        throw new ConflictException('Danh sách thi bù đã có học sinh rời lớp; không phát đề cho cả lớp');
      const changed = await tx.exam.update({ where: { id }, data: {
        termId: termContext.term.id, published: true,
        questions: frozenQuestions as unknown as Prisma.InputJsonValue,
        status: this.calculateStatus(exam.settings, true),
        resultStatus: ExamResultStatus.UNPUBLISHED,
        audienceProvenance: 'SNAPSHOT',
      } });
      if (exam.lessonId && exam.requiredForCompletion !== false)
        await tx.lesson.update({ where: { id: exam.lessonId }, data: { requirementRevision: { increment: 1 } } });
      for (const enrollment of enrollments) await tx.examRecipient.create({ data: {
        examId: id, studentId: enrollment.studentId, enrollmentId: enrollment.id,
      } });
      if (this.grades && !exam.makeupOfExamId) await this.grades.ensureSourceItem(tx, {
        sourceType: 'EXAM', sourceId: id, classId: exam.classId, subjectId: exam.subjectId,
        academicYearId: termContext.academicYearId, termId: termContext.term.id,
        assessmentPurpose: exam.assessmentPurpose, title: exam.title, maxScore: exam.totalPoints, createdById: teacherId,
        publishedAt: new Date(),
      });
      await tx.gradeRecordAudit.create({ data: {
        examId: id, sourceType: 'EXAM', actorId: teacherId, action: 'EXAM_PUBLISHED',
        before: { published: false }, after: { published: true, termId: termContext.term.id,
          audienceCount: enrollments.length },
      } });
      return changed;
    }));
    await this.notifyExamChange(updated, teacherId, 'PUBLISHED');
    return this.serializeExam(updated);
  }

  async startAttempt(examId: string, student: AuthenticatedUser, accessCode?: string) {
    const original = await this.requireExamRecord(examId);
    await this.requireExamAudience(student.id, original);
    await requireWritableExamTerm(this.prisma, original.termId);
    const personal = await this.prisma.examRecipient.findUnique({ where: {
      examId_studentId: { examId, studentId: student.id },
    } });
    const examRecord = effectiveExam(original, personal?.learningOverride);
    if (!await currentExamLearning(this.prisma, examRecord, student.id))
      throw new ForbiddenException('Không còn quyền bắt đầu bài kiểm tra; chỉ có thể xem lịch sử hoặc tiếp tục lượt cũ');
    if (examRecord.archivedAt) throw new ConflictException('Exam đã lưu trữ; không thể bắt đầu lượt làm mới');
    if (
      examRecord.requiresAccessCode &&
      (!accessCode ||
        !examRecord.accessCodeHash ||
        !(await this.requirePasswordHasher().verify(examRecord.accessCodeHash, accessCode)))
    ) {
      throw new ForbiddenException('Mật khẩu hoặc mã PIN bài kiểm tra không đúng');
    }
    const settings = this.normalizeStoredExamSettings(asObject(examRecord.settings));
    const now = Date.now();
    const startsAt = Date.parse(typeof settings.startsAt === 'string' ? settings.startsAt : '');
    const endsAt = Date.parse(typeof settings.endsAt === 'string' ? settings.endsAt : '');
    if (!Number.isFinite(startsAt) || !Number.isFinite(endsAt)) {
      throw new BadRequestException('Cấu hình thời gian bài kiểm tra không hợp lệ');
    }
    if (Number.isFinite(startsAt) && now < startsAt)
      throw new BadRequestException('Bài kiểm tra chưa mở');
    if (Number.isFinite(endsAt) && now >= endsAt)
      throw new BadRequestException('Bài kiểm tra đã kết thúc');
    await requireWritableExamTerm(this.prisma, examRecord.termId);

    const previousAttempts = await this.prisma.examAttempt.findMany({
      where: { examId, studentId: student.id },
      orderBy: { startedAt: 'desc' },
    });
    const attemptsAllowed = Number(settings.attemptsAllowed ?? 1);
    const inProgress = previousAttempts.find(
      (attempt) => attempt.status === AttemptStatus.IN_PROGRESS,
    );
    if (inProgress) {
      const expiration = this.getAttemptExpiration(inProgress, settings);
      if (now < expiration.getTime()) {
        return this.serializeAttempt(inProgress, expiration);
      }
      if (inProgress.autoSubmitEligible !== true)
        throw new ConflictException('Bài làm lịch sử quá hạn cần được rà soát trước khi bắt đầu lượt mới');
      await this.finalizeAttempt(inProgress, await this.requireExamRecord(examId));
    }
    if (previousAttempts.length >= attemptsAllowed)
      throw new BadRequestException('Bạn đã hết số lần làm bài');

    const user = await this.prisma.user.findUnique({ where: { id: student.id } });
    const attemptId = createHash('sha256')
      .update(`${examId}:${student.id}:${previousAttempts.length + 1}`)
      .digest('hex')
      .slice(0, 24);
    const examQuestions = asArray<{ questionId: string; points: number; order: number }>(
      examRecord.questions,
    );
    const questionRecords = examQuestions.length
      ? await this.prisma.question.findMany({
          where: { id: { in: examQuestions.map((item) => item.questionId) } },
        })
      : [];
    const questionsById = new Map(questionRecords.map((question) => [question.id, question]));
    const questionSnapshot: AttemptQuestionSnapshot[] = examQuestions.map((item) => {
      const question = questionsById.get(item.questionId);
      const embedded = item as AttemptQuestionSnapshot;
      if (!question && !embedded.type) {
        throw new BadRequestException('Câu hỏi trong bài kiểm tra không còn hợp lệ');
      }
      return {
        ...item,
        type: embedded.type ?? question!.type,
        options: embedded.options ?? asArray<QuestionOptionDto>(question?.options ?? null),
        correctOptionIds: embedded.correctOptionIds ?? asStringArray(question?.correctOptionIds),
        content: embedded.content ?? question?.content,
        explanation: embedded.explanation ?? question?.explanation,
        topicName: embedded.topicName ?? question?.topicName,
        topicId: embedded.topicId ?? question?.topicId ?? '',
        difficulty: embedded.difficulty ?? question?.difficulty,
        objectiveId: embedded.objectiveId ?? objectiveIdentity(examRecord, {
          questionId: item.questionId,
          topicId: embedded.topicId ?? question?.topicId,
          topicName: embedded.topicName ?? question?.topicName,
        }).id,
        snapshotVersion: embedded.snapshotVersion ?? 1,
        imageKey: embedded.imageKey ?? question?.imageKey ?? null,
        imageMimeType: embedded.imageMimeType ?? question?.imageMimeType ?? null,
        imageEnabled: embedded.imageEnabled ?? question?.imageEnabled ?? false,
      };
    });
    let attempt: ExamAttemptRecord;
    try {
      attempt = await this.attemptTransaction(async (tx) => {
        await requireWritableExamTerm(tx, examRecord.termId, true);
        const current = await tx.exam.findFirst({ where: { id: examId, ...ASSIGNED_EXAM_NOT_DELETED } });
        if (!current || !current.published || current.archivedAt || current.status === 'ARCHIVED')
          throw new ConflictException('Bài kiểm tra không còn mở lượt làm');
        if (current.updatedAt.getTime() !== examRecord.updatedAt.getTime())
          throw new ConflictException('Bài kiểm tra vừa thay đổi; vui lòng tải lại trước khi làm');
        if (!await currentExamLearning(tx, this.requireAssignedExamContext(current), student.id, new Date(), true))
          throw new ConflictException('Quyền học hoặc nội dung vừa thay đổi');
        await this.requireExamAudience(student.id, this.requireAssignedExamContext(current), tx);
        const finalNow = new Date();
        if (finalNow.getTime() < startsAt || finalNow.getTime() >= endsAt)
          throw new ConflictException('Bài kiểm tra không còn trong thời gian làm bài');
        const membership = await tx.classStudentEnrollment.updateMany({ where: {
          studentId: student.id, classId: current.classId!, isActive: true, ...ENROLLMENT_NOT_DELETED,
        }, data: { updatedAt: finalNow } });
        if (membership.count !== 1) throw new ConflictException('Học sinh vừa rời lớp');
        if (personal?.learningOverride) {
          const boundary = await tx.examRecipient.updateMany({ where: { id: personal.id, revision: personal.revision },
            data: { revision: { increment: 1 } } });
          if (boundary.count !== 1) throw new ConflictException('Lịch riêng vừa thay đổi; tải lại trước khi làm');
        }
        return tx.examAttempt.create({
          data: {
            id: attemptId,
            examId,
            studentId: student.id,
            studentName: user?.fullName ?? student.accountName,
            startedAt: finalNow,
            expiresAt: new Date(Math.min(finalNow.getTime() + Number(settings.durationMinutes) * 60_000, endsAt)),
            autoSubmitEligible: true,
            answers: [],
            manualGrades: [],
            revision: 0,
            questionSnapshot: questionSnapshot as unknown as Prisma.InputJsonValue,
            questionCount: questionSnapshot.length,
            maxScore: examRecord.totalPoints,
            analyticsVersion: 1,
          },
        });
      });
    } catch (cause) {
      if (cause instanceof Prisma.PrismaClientKnownRequestError && cause.code === 'P2034')
        throw new ConflictException('Học kỳ hoặc bài kiểm tra vừa thay đổi; vui lòng thử lại');
      if (!(cause instanceof Prisma.PrismaClientKnownRequestError) || cause.code !== 'P2002') {
        throw cause;
      }
      const concurrentAttempt = await this.prisma.examAttempt.findUnique({
        where: { id: attemptId },
      });
      if (
        !concurrentAttempt ||
        concurrentAttempt.examId !== examId ||
        concurrentAttempt.studentId !== student.id
      ) {
        throw cause;
      }
      attempt = concurrentAttempt;
    }
    return this.serializeAttempt(attempt, this.getAttemptExpiration(attempt, settings));
  }

  async getAttempt(id: string, user: AuthenticatedUser) {
    let attempt = await this.prisma.examAttempt.findUnique({ where: { id } });
    if (!attempt) throw new NotFoundException('Không tìm thấy bài làm');
    const exam = this.requireAssignedExamContext(await this.prisma.exam.findUnique({ where: { id: attempt.examId } }));
    let teaching = false;
    if (user.permissions?.includes('exams.submissions') === true) {
      try {
        await this.requireTeachingAssignment(user.id, exam.classId, exam.subjectId);
        teaching = true;
      } catch { /* No current teaching assignment: the attempt remains private. */ }
    }
    if (!teaching && attempt.studentId !== user.id)
      throw new ForbiddenException('Bạn không có quyền truy cập bài làm này');
    // Ownership grants only this attempt's evidence, never the current lesson tree.
    const currentLearning = teaching || await currentExamLearning(this.prisma, exam, user.id);
    const expiration = this.getAttemptExpiration(attempt, asObject(exam.settings));
    if (attempt.status === AttemptStatus.IN_PROGRESS && attempt.autoSubmitEligible === true &&
      Date.now() >= expiration.getTime()) {
      try { attempt = await this.finalizeAttempt(attempt, exam); }
      catch (error) {
        // A read of owned evidence must survive a pre-existing locked/archived
        // legacy source. Do not repair or finalize it through a closed boundary.
        if (!(error instanceof ConflictException) && !(error instanceof ForbiddenException)) throw error;
      }
    }
    const serializedExam = this.serializeExam(exam, {}, !teaching);
    const questionIds = serializedExam.questions.map((item) => String(item.questionId));
    const questions = currentLearning ? await this.prisma.question.findMany({ where: { id: { in: questionIds } } }) : [];
    const questionsById = new Map(questions.map((question) => [question.id, question]));
    const historicalSnapshots = asAttemptQuestionSnapshots(attempt.questionSnapshot);
    for (const snapshot of historicalSnapshots) {
      const bank = questionsById.get(snapshot.questionId);
      questionsById.set(snapshot.questionId, {
        ...(bank ?? {}),
        id: snapshot.questionId,
        subjectId: exam.subjectId,
        subjectName: exam.subjectName,
        topicId: snapshot.topicId ?? null,
        topicName: snapshot.topicName ?? '',
        content: snapshot.content ?? '',
        explanation: snapshot.explanation ?? '',
        type: snapshot.type,
        difficulty: snapshot.difficulty ?? bank?.difficulty ?? 'EASY',
        options: snapshot.options as unknown as Prisma.JsonValue,
        correctOptionIds: snapshot.correctOptionIds,
        imageEnabled:
          snapshot.imageEnabled ??
          (snapshot.content === bank?.content && bank?.imageEnabled === true),
        imageKey:
          snapshot.imageKey ??
          (snapshot.imageEnabled === undefined && snapshot.content === bank?.content
            ? (bank?.imageKey ?? null)
            : null),
        imageMimeType: snapshot.imageMimeType ?? bank?.imageMimeType ?? null,
      } as Prisma.QuestionGetPayload<object>);
    }
    const serializedAttempt = this.serializeAttempt(attempt, expiration);
    const settings = this.normalizeStoredExamSettings(asObject(exam.settings));
    const examVersionCount = this.getExamVersionCount(settings);
    const examVersionNumber = this.getExamVersionNumber(
      exam.id,
      attempt.studentId,
      examVersionCount,
    );
    const presentationSeed =
      examVersionCount > 1
        ? `${exam.id}:version:${examVersionNumber}`
        : `${exam.id}:student:${attempt.studentId}`;
    const shouldShuffleQuestions =
      examVersionCount > 1 || settings.shuffleQuestions === true;
    const shouldShuffleAnswers =
      examVersionCount > 1 || settings.shuffleAnswers === true;
    const snapshots = asAttemptQuestionSnapshots(attempt.questionSnapshot);
    const safeQuestions = snapshots.length ? snapshots.map((row) => ({ questionId: row.questionId,
      points: row.points, order: row.order, ...(row.faultPolicy ? { faultPolicy: row.faultPolicy } : {}) })) : currentLearning ? serializedExam.questions : [];
    const presentedExamQuestions = (
      shouldShuffleQuestions
        ? deterministicShuffle(
            safeQuestions,
            `${presentationSeed}:questions`,
          )
        : safeQuestions
    ).map(
      (question, order): JsonObject & { order: number } => ({
        ...question,
        order,
      }),
    );
    const hasEssay = snapshots.some((item) => item.type === QuestionType.ESSAY);
    const policy = settings.answerReleasePolicy ??
      (settings.showCorrectAnswers === true ? 'AFTER_EXAM_END' : 'NEVER');
    const gradeItem = !teaching && attempt.status === AttemptStatus.SUBMITTED && this.grades
      ? await this.prisma.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', gradeExamId(exam)) } })
      : null;
    const publishedGrade = gradeItem
      ? await this.prisma.studentGrade.findFirst({ where: {
          gradeItemId: gradeItem.id,
          studentId: user.id,
          publishedAt: { not: null },
          publishedSourceAttemptId: attempt.id,
        } })
      : null;
    const teacherReview = teaching ? null : await this.prisma.examStudentTeacherReview?.findUnique({
      where: { examId_studentId: { examId: exam.id, studentId: user.id } },
    });
    const pendingRepublish = publishedGrade?.publicationStatus === 'DRAFT';
    const recovered = asArray<JsonObject>(exam.questions).some((q) => q.questionResolution);
    const canShowScore = teaching || (attempt.status === AttemptStatus.SUBMITTED &&
      (hasEssay ? publishedGrade !== null : (currentLearning && settings.showScoreImmediately === true && !recovered) || publishedGrade !== null));
    const canShowCorrectAnswers = teaching || (attempt.status === AttemptStatus.SUBMITTED && !pendingRepublish && (
      policy === 'AFTER_SUBMIT' ||
      (policy === 'AFTER_EXAM_END' && Date.now() >= Date.parse(String(settings.endsAt))) ||
      (policy === 'AFTER_RESULT_PUBLISHED' && publishedGrade?.publicationStatus === 'PUBLISHED' &&
        Date.now() >= Date.parse(String(settings.endsAt)))
    ));
    // Canonical grade is on the original scale; attempt details stay on the paper's own scale.
    const returnedScore = publishedGrade?.publishedRawScore != null && gradeItem && attempt.maxScore
      ? roundScore(publishedGrade.publishedRawScore / gradeItem.maxScore * attempt.maxScore) : null;
    const visibleScore = canShowScore ? (returnedScore ?? serializedAttempt.score) : null;
    const canResume = attempt.status === AttemptStatus.IN_PROGRESS &&
      (currentLearning || hasExamContinuationProof(attempt)) && Date.now() < expiration.getTime() &&
      !exam.archivedAt && !exam.deletedAt && exam.status !== 'ARCHIVED' && !exam.courseOfferingId &&
      await this.continuationTermOpen(exam.termId);
    return {
      ...serializedAttempt,
      historyOnly: !currentLearning,
      canResume,
      reviewRequired: attempt.status === AttemptStatus.IN_PROGRESS && !canResume,
      ...(teaching ? { manualGrades: asArray<ManualEssayGrade>(attempt.manualGrades) } : {}),
      ...(!teaching && publishedGrade?.publicationStatus === 'PUBLISHED' &&
        attempt.gradingStatus === ExamAttemptGradingStatus.FINALIZED ? { essayFeedback: asArray<ManualEssayGrade>(attempt.manualGrades)
        .filter((grade) => grade.feedback).map((grade) => ({ questionId: grade.questionId, feedback: grade.feedback })) } : {}),
      ...(!teaching && teacherReview?.status === 'PUBLISHED' ? { teacherReview: {
        comment: teacherReview.comment, status: teacherReview.status,
        publishedAt: teacherReview.publishedAt,
      } } : {}),
      examCode:
        examVersionCount > 1
          ? String(examVersionNumber).padStart(3, '0')
          : null,
      score: visibleScore,
      ...(recovered ? { questionRecoveryApplied: true } : {}),
      correctCount: canShowScore && !pendingRepublish ? serializedAttempt.correctCount : null,
      officialResultPublished: publishedGrade !== null,
      passed: visibleScore !== null && typeof settings.passingScore === 'number'
        ? visibleScore >= settings.passingScore : null,
      exam: {
        ...serializedExam,
        ...(!currentLearning ? { description: '', topicName: '' } : {}),
        questions: await Promise.all(presentedExamQuestions.map(async (item) => {
          const itemObject = item;
          const snapshot = snapshots.find((row) => row.questionId === itemObject.questionId);
          const question = questionsById.get(String(itemObject.questionId));
          const options = snapshot?.options ?? (question ? asArray<QuestionOptionDto>(question.options) : []);
          const presentedOptions = (
            shouldShuffleAnswers
              ? deterministicShuffle(
                  options,
                  `${presentationSeed}:question:${String(itemObject.questionId)}:answers`,
                )
              : options
          ).map((option, index) => ({
            ...option,
            label: optionLabel(index),
          }));
          return {
            ...itemObject,
            question: snapshot || question
              ? {
                  id: String(itemObject.questionId),
                  subjectId:
                    typeof itemObject.subjectId === 'string'
                      ? itemObject.subjectId
                      : question?.subjectId,
                  subjectName:
                    typeof itemObject.subjectName === 'string'
                      ? itemObject.subjectName
                      : question?.subjectName,
                  topicId:
                    typeof itemObject.topicId === 'string'
                      ? itemObject.topicId
                      : (question?.topicId ?? ''),
                  topicName:
                    typeof itemObject.topicName === 'string'
                      ? itemObject.topicName
                      : (snapshot?.topicName ?? question?.topicName),
                  content: (snapshot?.imageEnabled ?? question?.imageEnabled) && !teaching ? '' : (snapshot?.content ?? question?.content),
                  imageEnabled: snapshot?.imageEnabled ?? question?.imageEnabled,
                  imageUrl:
                    (snapshot?.imageEnabled ?? question?.imageEnabled) && (snapshot?.imageKey ?? question?.imageKey)
                      ? await this.requireStorage().createPreviewUrl(
                          (snapshot?.imageKey ?? question?.imageKey)!,
                          `question-${String(itemObject.questionId)}.png`,
                          snapshot?.imageMimeType ?? question?.imageMimeType ?? 'image/png',
                        )
                      : null,
                  type: snapshot?.type ?? question?.type,
                  options: presentedOptions,
                  ...(canShowCorrectAnswers
                    ? {
                        correctOptionIds: snapshot?.correctOptionIds ?? asStringArray(question?.correctOptionIds),
                        explanation: snapshot?.explanation ?? question?.explanation,
                      }
                    : {}),
                }
              : null,
          };
        })),
      },
    };
  }

  async saveAnswer(id: string, dto: SaveAnswerDto, studentId: string) {
    let attempt = await this.requireStudentAttempt(id, studentId);
    if (attempt.status === AttemptStatus.SUBMITTED)
      throw new BadRequestException('Bài làm đã được nộp');
    const exam = this.requireAssignedExamContext(
      await this.prisma.exam.findUnique({ where: { id: attempt.examId } }),
    );
    const expiration = this.getAttemptExpiration(attempt, asObject(exam.settings));
    if (Date.now() >= expiration.getTime()) {
      if (attempt.autoSubmitEligible === true) await this.finalizeAttempt(attempt, exam);
      throw new BadRequestException('Đã hết thời gian làm bài');
    }
    await this.requireAttemptContinuation(this.prisma, attempt, exam);
    const questionSnapshot = asAttemptQuestionSnapshots(attempt.questionSnapshot);
    const examQuestions = questionSnapshot.length
      ? questionSnapshot
      : asArray<{ questionId: string }>(exam.questions);
    if (!examQuestions.some((item) => item.questionId === dto.questionId))
      throw new BadRequestException('Câu hỏi không thuộc bài kiểm tra');
    const question =
      questionSnapshot.find((item) => item.questionId === dto.questionId) ??
      (await this.prisma.question.findFirst({
        where: { id: dto.questionId, ...QUESTION_NOT_DELETED },
      }));
    if (!question) throw new NotFoundException('Không tìm thấy câu hỏi trong bài kiểm tra');
    this.validateStudentAnswer(dto, question);
    for (let retry = 0; retry < 5; retry++) {
      if (Date.now() >= expiration.getTime()) throw new BadRequestException('Đã hết thời gian làm bài');
      if (attempt.status !== AttemptStatus.IN_PROGRESS)
        throw new BadRequestException('Bài làm đã được nộp');
      const stored = asArray<JsonObject>(attempt.answers);
      const previous = stored.find((answer) => answer.questionId === dto.questionId);
      if (dto.clientSequence !== undefined && typeof previous?.clientSequence === 'number' &&
        previous.clientSequence >= dto.clientSequence) return this.serializeAttempt(attempt, expiration);
      const answers = stored.filter((answer) => answer.questionId !== dto.questionId);
      answers.push({
        questionId: dto.questionId,
        selectedOptionIds: [...new Set(dto.selectedOptionIds)],
        essayText: question.type === QuestionType.ESSAY ? (dto.essayText ?? '') : '',
        flagged: dto.flagged,
        ...(dto.responseTimeMs !== undefined ? { responseTimeMs: dto.responseTimeMs } : {}),
        ...(dto.firstViewedAt ? { firstViewedAt: dto.firstViewedAt } : {}),
        ...(dto.answeredAt ? { answeredAt: dto.answeredAt } : {}),
        ...(dto.changeCount !== undefined ? { changeCount: dto.changeCount } : {}),
        ...(dto.clientEventId ? { clientEventId: dto.clientEventId } : {}),
        ...(dto.clientSequence !== undefined ? { clientSequence: dto.clientSequence } : {}),
      });
      const changed = await this.attemptTransaction(async (tx) => {
        await this.requireAttemptContinuation(tx, attempt, exam, true);
        if (Date.now() >= expiration.getTime()) throw new BadRequestException('Đã hết thời gian làm bài');
        return tx.examAttempt.updateMany({ where: {
          id, status: AttemptStatus.IN_PROGRESS,
          ...(attempt.revision == null ? { updatedAt: attempt.updatedAt } : { revision: attempt.revision }),
        }, data: { answers: answers as Prisma.InputJsonValue, revision: { increment: 1 } } });
      });
      if (changed.count === 1) {
        const updated = await this.prisma.examAttempt.findUniqueOrThrow({ where: { id } });
        return this.serializeAttempt(updated, expiration);
      }
      attempt = await this.requireStudentAttempt(id, studentId);
    }
    throw new ConflictException('Bài làm vừa được cập nhật; vui lòng thử lưu lại');
  }

  async submitAttempt(id: string, studentId: string, dto: SubmitAttemptDto) {
    const attempt = await this.requireStudentAttempt(id, studentId);
    const exam = this.requireAssignedExamContext(await this.prisma.exam.findUnique({ where: { id: attempt.examId } }));
    const settings = asObject(exam.settings);
    if (attempt.status === AttemptStatus.SUBMITTED) {
      const serialized = this.serializeAttempt(
        attempt,
        this.getAttemptExpiration(attempt, settings),
      );
      return settings.showScoreImmediately === true &&
        !asAttemptQuestionSnapshots(attempt.questionSnapshot).some((question) => question.type === QuestionType.ESSAY)
        ? serialized
        : { ...serialized, score: null, correctCount: null };
    }

    await this.requireAttemptContinuation(this.prisma, attempt, exam);

    const expiration = this.getAttemptExpiration(attempt, settings);
    if (Date.now() >= expiration.getTime()) {
      if (attempt.autoSubmitEligible !== true)
        throw new ConflictException('Bài làm lịch sử quá hạn cần được rà soát trước khi nộp');
      // Never accept answers carried by a request that arrived after the server deadline.
      const timedOut = await this.finalizeAttempt(attempt, exam);
      const serialized = this.serializeAttempt(timedOut, expiration);
      return settings.showScoreImmediately === true &&
        !asAttemptQuestionSnapshots(timedOut.questionSnapshot).some((question) => question.type === QuestionType.ESSAY)
        ? serialized : { ...serialized, score: null, correctCount: null };
    }

    const questionSnapshot = asAttemptQuestionSnapshots(attempt.questionSnapshot);
    const attemptQuestions = questionSnapshot.length
      ? questionSnapshot
      : asArray<{ questionId: string }>(exam.questions);
    const examQuestionIds = new Set(attemptQuestions.map((item) => item.questionId));
    const submittedQuestionIds = dto.answers.map((answer) => answer.questionId);
    if (
      new Set(submittedQuestionIds).size !== submittedQuestionIds.length ||
      submittedQuestionIds.some((questionId) => !examQuestionIds.has(questionId))
    ) {
      throw new BadRequestException('Danh sách câu trả lời không hợp lệ');
    }

    const questions = questionSnapshot.length
      ? questionSnapshot.filter((item) => submittedQuestionIds.includes(item.questionId))
      : await this.prisma.question.findMany({
          where: { id: { in: submittedQuestionIds }, ...QUESTION_NOT_DELETED },
        });
    if (questions.length !== submittedQuestionIds.length) {
      throw new BadRequestException('Câu hỏi trong bài nộp không còn hợp lệ');
    }

    const normalizedAnswers = dto.answers.map((answer) => {
      const question = questions.find(
        (item) => ('id' in item ? item.id : item.questionId) === answer.questionId,
      )!;
      this.validateStudentAnswer(answer, question);
      return {
        questionId: answer.questionId,
        selectedOptionIds: [...new Set(answer.selectedOptionIds)],
        essayText: question.type === QuestionType.ESSAY ? (answer.essayText ?? '') : '',
        flagged: answer.flagged,
        ...(answer.responseTimeMs !== undefined ? { responseTimeMs: answer.responseTimeMs } : {}),
        ...(answer.firstViewedAt ? { firstViewedAt: answer.firstViewedAt } : {}),
        ...(answer.answeredAt ? { answeredAt: answer.answeredAt } : {}),
        ...(answer.changeCount !== undefined ? { changeCount: answer.changeCount } : {}),
        ...(answer.clientEventId ? { clientEventId: answer.clientEventId } : {}),
      };
    });
    this.validateStoredAnswers(normalizedAnswers, attemptQuestions);
    // Keep persisted answers separate from the submission payload: the request
    // can cross the deadline while waiting for academic locks.
    const submitted = await this.finalizeAttempt(attempt, exam, normalizedAnswers);
    const serialized = this.serializeAttempt(
      submitted,
      this.getAttemptExpiration(attempt, settings),
    );
    return settings.showScoreImmediately === true &&
      !questionSnapshot.some((question) => question.type === QuestionType.ESSAY)
      ? serialized
      : { ...serialized, score: null, correctCount: null };
  }

  private async finalizeAttempt(
    attempt: Prisma.ExamAttemptGetPayload<object>,
    exam: Prisma.ExamGetPayload<object>,
    submittedAnswers?: JsonObject[],
  ) {
    const examQuestions = asArray<{ questionId: string; points: number; order: number }>(
      exam.questions,
    );
    const questionSnapshot = asAttemptQuestionSnapshots(attempt.questionSnapshot);
    let scoringQuestions = questionSnapshot;
    if (!scoringQuestions.length) {
      const questions = await this.prisma.question.findMany({
        where: { id: { in: examQuestions.map((item) => item.questionId) } },
      });
      const questionsById = new Map(questions.map((question) => [question.id, question]));
      scoringQuestions = examQuestions.flatMap((item) => {
        const question = questionsById.get(item.questionId);
        return question
          ? [
              {
                ...item,
                type: question.type,
                options: asArray<QuestionOptionDto>(question.options),
                correctOptionIds: asStringArray(question.correctOptionIds),
              },
            ]
          : [];
      });
    }
    const expiration = this.getAttemptExpiration(attempt, asObject(exam.settings));
    const gradingStatus = scoringQuestions.length !== examQuestions.length ||
      scoringQuestions.some((question) => question.type === QuestionType.ESSAY && !question.faultPolicy)
      ? ExamAttemptGradingStatus.PARTIAL : ExamAttemptGradingStatus.FINALIZED;
    const submitted = await this.attemptTransaction(async (tx) => {
      await this.requireAttemptContinuation(tx, attempt, this.requireAssignedExamContext(exam), true);
      const fresh = await tx.examAttempt.findUniqueOrThrow({ where: { id: attempt.id } });
      if (fresh.status === AttemptStatus.SUBMITTED) return fresh;
      if (fresh.status !== AttemptStatus.IN_PROGRESS)
        throw new ConflictException('Trạng thái bài làm đã thay đổi');
      const now = Date.now();
      const timedOut = now >= expiration.getTime();
      if (timedOut && fresh.autoSubmitEligible !== true)
        throw new ConflictException('Bài làm lịch sử quá hạn cần được rà soát trước khi nộp');
      // Timeout seals the latest persisted snapshot; never accept late payload
      // or leave a score calculated from an older autosave version in storage.
      // A manual submission before expiry still rejects a stale revision.
      if (!timedOut && (attempt.revision == null
        ? fresh.updatedAt.getTime() !== attempt.updatedAt.getTime()
        : fresh.revision !== attempt.revision))
        throw new ConflictException('Câu trả lời vừa thay đổi; vui lòng nộp lại');
      const acceptedAnswers = timedOut ? undefined : submittedAnswers;
      const answers = acceptedAnswers ?? asArray<JsonObject>(fresh.answers);
      const { score, correctCount } = recoveredScore(scoringQuestions, answers);
      const submittedAt = new Date(Math.min(now, expiration.getTime()));
      const submissionData = {
        status: AttemptStatus.SUBMITTED, submittedAt,
        durationSeconds: Math.max(0, Math.floor((submittedAt.getTime() - fresh.startedAt.getTime()) / 1000)),
        autoSubmitEligible: false, score, correctCount, gradingStatus,
        finalizedAt: gradingStatus === ExamAttemptGradingStatus.FINALIZED ? submittedAt : null,
        ...(acceptedAnswers ? { answers: acceptedAnswers as Prisma.InputJsonValue } : {}),
        revision: { increment: 1 },
      };
      const changed = await tx.examAttempt.updateMany({
        where: { id: attempt.id, status: AttemptStatus.IN_PROGRESS,
          ...(fresh.revision == null ? { updatedAt: fresh.updatedAt } : { revision: fresh.revision }) },
        data: submissionData,
      });
      const updated = await tx.examAttempt.findUniqueOrThrow({ where: { id: attempt.id } });
      if (changed.count !== 1 && updated.status === AttemptStatus.IN_PROGRESS)
        throw new ConflictException('Câu trả lời vừa thay đổi; vui lòng nộp lại');
      if (changed.count !== 1 || !this.grades || exam.kind !== ExamKind.ASSIGNED_EXAM || !exam.termId)
        return updated;
      const item = await tx.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', gradeExamId(exam)) } });
      if (!item) return updated; // Legacy/quarantined Exam is never inferred here.
      await this.grades.touchOpenTerm(tx, exam.termId);
      if (gradingStatus === ExamAttemptGradingStatus.PARTIAL) {
        // A pending later attempt must not erase the latest *finalized* draft.
        const priorFinalized = await tx.examAttempt.findFirst({ where: {
          ...await this.gradeFamily(tx, exam), studentId: attempt.studentId,
          status: AttemptStatus.SUBMITTED, gradingStatus: ExamAttemptGradingStatus.FINALIZED,
        }, orderBy: [{ submittedAt: 'desc' }, { id: 'desc' }] });
        if (priorFinalized) return updated;
        await this.grades.setGrade(tx, {
          item, studentId: attempt.studentId, evaluationStatus: GradeEvaluationStatus.NOT_GRADED,
          rawScore: null, sourceAttemptId: attempt.id, actorId: null, actorKind: 'SYSTEM',
          gradedById: null, publish: false, reason: 'EXAM_ESSAY_PENDING',
        });
        return updated;
      }
      const latest = highestFinalized(await tx.examAttempt.findMany({ where: {
        ...await this.gradeFamily(tx, exam), studentId: attempt.studentId,
        status: AttemptStatus.SUBMITTED, gradingStatus: ExamAttemptGradingStatus.FINALIZED,
      }, orderBy: [{ submittedAt: 'desc' }, { id: 'desc' }] }));
      if (latest) await this.grades.setGrade(tx, {
        item, studentId: attempt.studentId, evaluationStatus: GradeEvaluationStatus.GRADED,
        rawScore: selectedGradeScore(latest, item.maxScore), sourceAttemptId: latest.id, actorId: null, actorKind: 'SYSTEM',
        gradedById: latest.finalizedBy, gradedAt: latest.finalizedAt ?? latest.submittedAt, publish: false, reason: 'AUTO_OBJECTIVE_FINALIZED',
      });
      if (exam.lessonId && gradingStatus === ExamAttemptGradingStatus.FINALIZED)
        await this.progress?.reconcileLesson(attempt.studentId, exam.lessonId, tx);
      return updated;
    });
    if (this.studyEvidence && isAssignedExamRecord(exam)) {
      try {
        await this.studyEvidence.captureExam(submitted, exam);
      } catch (error) {
        this.logger.warn(`Chưa lưu được bằng chứng bài làm ${submitted.id}: ${error instanceof Error ? error.message : String(error)}`);
      }
    }
    return submitted;
  }

  async gradeEssayAttempt(attemptId: string, questionId: string, teacherId: string, dto: GradeEssayDto) {
    if (!dto.reason?.trim()) throw new BadRequestException('Cần ghi lý do chấm hoặc chấm lại');
    const attempt = await this.prisma.examAttempt.findUnique({ where: { id: attemptId } });
    if (!attempt) throw new NotFoundException('Không tìm thấy bài làm');
    const exam = await this.requireExam(attempt.examId, teacherId);
    if (exam.archivedAt) throw new ConflictException('Exam đã lưu trữ; không thể chấm mới');
    if (attempt.status !== AttemptStatus.SUBMITTED) throw new BadRequestException('Bài làm chưa được nộp');
    if (!exam.termId || !this.grades) throw new ConflictException('Exam chưa có Gradebook context hợp lệ');
    const snapshots = asAttemptQuestionSnapshots(attempt.questionSnapshot);
    const question = snapshots.find((item) => item.questionId === questionId && item.type === QuestionType.ESSAY);
    if (!question) throw new BadRequestException('Câu tự luận không có snapshot hợp lệ trong bài làm');
    if (question.faultPolicy) throw new ConflictException('Câu này đã xử lý lỗi; không chấm thủ công đè lên quyết định chung');
    if (!Number.isFinite(dto.score) || dto.score < 0 || dto.score > question.points)
      throw new BadRequestException('Điểm tự luận ngoài thang điểm câu hỏi');
    const before = asArray<ManualEssayGrade>(attempt.manualGrades).find((item) => item.questionId === questionId);
    const feedback = dto.feedback?.trim() ?? '';
    if (before?.score === dto.score && before.feedback === feedback) return this.getAttempt(attemptId, {
      id: teacherId, permissions: ['exams.submissions'],
    } as AuthenticatedUser);
    await this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, exam);
      await this.grades!.touchOpenTerm(tx, exam.termId!);
      const item = await tx.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', gradeExamId(exam)) } });
      if (!item || item.status === 'ARCHIVED') throw new ConflictException('Exam chưa có GradeItem hợp lệ');
      const fresh = await tx.examAttempt.findUniqueOrThrow({ where: { id: attemptId } });
      if (fresh.updatedAt.getTime() !== attempt.updatedAt.getTime())
        throw new ConflictException('Bài làm đã được cập nhật; tải lại trước khi chấm');
      const manualGrades = asArray<ManualEssayGrade>(fresh.manualGrades).filter((item) => item.questionId !== questionId);
      const next = { questionId, score: roundScore(dto.score), feedback, gradedBy: teacherId, gradedAt: new Date().toISOString() };
      manualGrades.push(next);
      const objective = objectiveSubtotal(snapshots, asArray<JsonObject>(fresh.answers));
      const subtotal = recoveredScore(snapshots, asArray<JsonObject>(fresh.answers), manualGrades).score;
      const changed = await tx.examAttempt.updateMany({ where: { id: attemptId, status: AttemptStatus.SUBMITTED,
        updatedAt: fresh.updatedAt }, data: {
        manualGrades,
        gradingStatus: ExamAttemptGradingStatus.PARTIAL, finalizedAt: null, finalizedBy: null,
        score: subtotal, correctCount: objective.correctCount, revision: { increment: 1 },
      } });
      if (changed.count !== 1) throw new ConflictException('Bài làm đã được cập nhật; tải lại trước khi chấm');
      await tx.gradeRecordAudit.create({ data: {
        examId: exam.id, examAttemptId: attemptId, sourceType: 'EXAM', studentId: attempt.studentId,
        actorId: teacherId, action: before ? 'ESSAY_REGRADED' : 'ESSAY_GRADED', reason: dto.reason.trim(),
        before: before ? { questionId, score: before.score, feedback: before.feedback } : {},
        after: { questionId, score: next.score, feedback },
      } });
    });
    return this.getAttempt(attemptId, { id: teacherId, permissions: ['exams.submissions'] } as AuthenticatedUser);
  }

  async finalizeManualAttempt(attemptId: string, teacherId: string, dto: FinalizeManualAttemptDto) {
    if (!dto.reason?.trim()) throw new BadRequestException('Cần ghi lý do hoàn tất chấm bài');
    const attempt = await this.prisma.examAttempt.findUnique({ where: { id: attemptId } });
    if (!attempt) throw new NotFoundException('Không tìm thấy bài làm');
    const exam = await this.requireExam(attempt.examId, teacherId);
    if (exam.archivedAt) throw new ConflictException('Exam đã lưu trữ; không thể hoàn tất chấm mới');
    if (attempt.status !== AttemptStatus.SUBMITTED) throw new BadRequestException('Bài làm chưa được nộp');
    if (attempt.gradingStatus === ExamAttemptGradingStatus.FINALIZED) return this.getAttempt(attemptId,
      { id: teacherId, permissions: ['exams.submissions'] } as AuthenticatedUser);
    if (!exam.termId || !this.grades) throw new ConflictException('Exam chưa có Gradebook context hợp lệ');
    const snapshots = asAttemptQuestionSnapshots(attempt.questionSnapshot);
    if (!snapshots.length || snapshots.length !== asArray<JsonObject>(exam.questions).length)
      throw new ConflictException('Bài làm thiếu snapshot câu hỏi; không thể hoàn tất chấm an toàn');
    const essayQuestions = snapshots.filter((item) => item.type === QuestionType.ESSAY && !item.faultPolicy);
    const manualGrades = asArray<ManualEssayGrade>(attempt.manualGrades);
    if (!essayQuestions.length || essayQuestions.some((question) => !manualGrades.some((grade) =>
      grade.questionId === question.questionId && Number.isFinite(grade.score) && grade.score >= 0 && grade.score <= question.points)))
      throw new BadRequestException('Cần chấm đủ tất cả câu tự luận trước khi hoàn tất');
    const objective = objectiveSubtotal(snapshots, asArray<JsonObject>(attempt.answers));
    const finalScore = recoveredScore(snapshots, asArray<JsonObject>(attempt.answers), manualGrades).score;
    await this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, exam);
      await this.grades!.touchOpenTerm(tx, exam.termId!);
      const item = await tx.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', gradeExamId(exam)) } });
      if (!item || item.status === 'ARCHIVED') throw new ConflictException('Exam chưa có GradeItem hợp lệ');
      const changed = await tx.examAttempt.updateMany({ where: { id: attemptId,
        status: AttemptStatus.SUBMITTED, gradingStatus: ExamAttemptGradingStatus.PARTIAL,
        updatedAt: attempt.updatedAt }, data: {
        score: finalScore, correctCount: objective.correctCount,
        gradingStatus: ExamAttemptGradingStatus.FINALIZED,
        finalizedAt: new Date(), finalizedBy: teacherId, revision: { increment: 1 },
      } });
      if (changed.count !== 1) throw new ConflictException('Bài làm đã thay đổi; tải lại trước khi hoàn tất');
      const latest = highestFinalized(await tx.examAttempt.findMany({ where: { ...await this.gradeFamily(tx, exam), studentId: attempt.studentId,
        status: AttemptStatus.SUBMITTED, gradingStatus: ExamAttemptGradingStatus.FINALIZED },
        orderBy: [{ submittedAt: 'desc' }, { id: 'desc' }] }));
      if (latest) await this.grades!.setGrade(tx, {
        item, studentId: attempt.studentId, evaluationStatus: GradeEvaluationStatus.GRADED,
        rawScore: selectedGradeScore(latest, item.maxScore), sourceAttemptId: latest.id, actorId: teacherId,
        gradedById: latest.finalizedBy, gradedAt: latest.finalizedAt ?? latest.submittedAt, publish: false, reason: 'ESSAY_FINALIZED',
      });
      await tx.gradeRecordAudit.create({ data: {
        examId: exam.id, examAttemptId: attemptId, sourceType: 'EXAM', studentId: attempt.studentId,
        actorId: teacherId, action: 'EXAM_ATTEMPT_FINALIZED', reason: dto.reason.trim(),
        before: { gradingStatus: attempt.gradingStatus, score: attempt.score },
        after: { gradingStatus: 'FINALIZED', score: finalScore },
      } });
      if (exam.lessonId) await this.progress?.reconcileLesson(attempt.studentId, exam.lessonId, tx);
    });
    return this.getAttempt(attemptId, { id: teacherId, permissions: ['exams.submissions'] } as AuthenticatedUser);
  }

  async regradeAnswerKey(examId: string, teacherId: string, dto: RegradeExamQuestionDto) {
    const exam = await this.requireExam(examId, teacherId);
    return this.resolveFaultyQuestion(examId, teacherId, { ...dto, mode: 'CORRECT_KEY',
      expectedUpdatedAt: exam.updatedAt.toISOString() });
  }

  async resolveFaultyQuestion(examId: string, teacherId: string, dto: ResolveExamQuestionDto) {
    const exam = await this.requireExam(examId, teacherId);
    if (!exam.termId || !this.grades || !exam.published || exam.deletedAt || exam.archivedAt)
      throw new ConflictException('Bài kiểm tra chưa có context chấm lại hợp lệ');
    if (this.calculateStatus(exam.settings, true) !== ExamStatus.ENDED)
      throw new BadRequestException('Chỉ xử lý câu hỏi sau khi bài kiểm tra kết thúc');
    if (Date.parse(dto.expectedUpdatedAt) !== exam.updatedAt.getTime())
      throw new ConflictException('Đề vừa thay đổi; tải lại trước khi xử lý câu hỏi');
    if (!dto.reason.trim()) throw new BadRequestException('Cần ghi lý do xử lý câu hỏi');
    const embedded = asArray<JsonObject>(exam.questions);
    const target = embedded.find((q) => q.questionId === dto.questionId);
    if (!target || !Object.values(QuestionType).includes(target.type as QuestionType) ||
      !Array.isArray(target.options) || !Array.isArray(target.correctOptionIds))
      throw new ConflictException('Câu hỏi thiếu snapshot; không tự suy đoán câu hỏi lịch sử');
    const oldKey = asStringArray(target.correctOptionIds).sort();
    const nextKey = dto.mode === 'CORRECT_KEY' ? [...new Set(dto.correctOptionIds ?? [])].sort() : oldKey;
    if (dto.mode === 'CORRECT_KEY') {
      const allowed = new Set((target.options as QuestionOptionDto[]).map((o) => o.id));
      if (target.type === QuestionType.ESSAY || target.type === QuestionType.FILL_BLANK || !nextKey.length ||
        nextKey.length !== dto.correctOptionIds?.length || nextKey.some((id) => !allowed.has(id)) ||
        ((target.type === QuestionType.SINGLE_CHOICE || target.type === QuestionType.TRUE_FALSE) && nextKey.length !== 1))
        throw new BadRequestException('Đáp án mới không hợp lệ với loại câu hỏi');
    }
    const policy = dto.mode === 'CORRECT_KEY' ? undefined : dto.mode;
    const revise = <T extends { questionId: string; correctOptionIds?: unknown; faultPolicy?: unknown }>(q: T) => {
      if (q.questionId !== dto.questionId) return q;
      const { faultPolicy: _priorPolicy, ...rest } = q;
      return { ...rest, correctOptionIds: nextKey, questionResolution: dto.mode, ...(policy ? { faultPolicy: policy } : {}) };
    };
    const revisedSource = embedded.map((q) => revise(q as JsonObject & { questionId: string }));
    if (revisedSource.every((q) => q.faultPolicy === 'EXCLUDE'))
      throw new BadRequestException('Không thể loại toàn bộ câu hỏi; cần hủy bài kiểm tra theo quy trình riêng');
    return this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, exam);
      await this.grades!.touchOpenTerm(tx, exam.termId!);
      const fresh = await tx.exam.findUnique({ where: { id: examId } });
      if (!fresh || fresh.updatedAt.getTime() !== exam.updatedAt.getTime() || fresh.archivedAt || fresh.deletedAt)
        throw new ConflictException('Đề vừa thay đổi; tải lại trước khi chấm lại');
      const recipients = await tx.examRecipient.findMany({ where: { examId } });
      if (recipients.some((r) => {
        const ends = asObject(r.learningOverride ?? null).endsAt;
        return typeof ends === 'string' && Date.parse(ends) > Date.now();
      }) || await tx.examAttempt.count({ where: { examId, status: AttemptStatus.IN_PROGRESS } }))
        throw new ConflictException('Còn lịch riêng hoặc học sinh đang làm bài; chưa được chấm lại');
      const item = await tx.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', gradeExamId(exam)) } });
      if (!item || item.status === 'ARCHIVED') throw new ConflictException('Không có cột điểm hợp lệ');
      const attempts = await tx.examAttempt.findMany({ where: { examId, status: AttemptStatus.SUBMITTED } });
      const rescored: typeof attempts = [];
      for (const attempt of attempts) {
        const snapshots = asAttemptQuestionSnapshots(attempt.questionSnapshot);
        const prior = snapshots.find((q) => q.questionId === dto.questionId);
        if (!prior || snapshots.length !== embedded.length || prior.points !== target.points || prior.type !== target.type ||
          prior.faultPolicy !== target.faultPolicy || oldKey.join('|') !== [...prior.correctOptionIds].sort().join('|') ||
          attempt.maxScore !== exam.totalPoints)
          throw new ConflictException('Một bài làm thiếu snapshot/thang điểm nhất quán; dừng toàn bộ để rà soát');
        const revised = snapshots.map((q) => revise(q)) as AttemptQuestionSnapshot[];
        const manual = asArray<ManualEssayGrade>(attempt.manualGrades);
        const { score, correctCount } = recoveredScore(revised, asArray<JsonObject>(attempt.answers), manual);
        const pending = revised.some((q) => q.type === QuestionType.ESSAY && !q.faultPolicy &&
          !manual.some((g) => g.questionId === q.questionId && Number.isFinite(g.score) && g.score >= 0 && g.score <= q.points));
        const gradingStatus = pending ? ExamAttemptGradingStatus.PARTIAL : ExamAttemptGradingStatus.FINALIZED;
        const changed = await tx.examAttempt.updateMany({ where: { id: attempt.id, updatedAt: attempt.updatedAt,
          status: AttemptStatus.SUBMITTED }, data: {
          questionSnapshot: revised as unknown as Prisma.InputJsonValue, score, correctCount, gradingStatus,
          finalizedAt: pending ? null : new Date(), finalizedBy: pending ? null : teacherId,
          revision: { increment: 1 },
        } });
        if (changed.count !== 1) throw new ConflictException('Bài làm vừa thay đổi; tải lại trước khi chấm lại');
        await tx.gradeRecordAudit.create({ data: {
          examId, examAttemptId: attempt.id, sourceType: 'EXAM', studentId: attempt.studentId,
          actorId: teacherId, action: 'EXAM_QUESTION_RESCORED', reason: dto.reason.trim(),
          before: { score: attempt.score, correctCount: attempt.correctCount, question: prior as unknown as Prisma.InputJsonValue },
          after: { score, correctCount, mode: dto.mode, questionId: dto.questionId, gradingStatus },
        } });
        rescored.push({ ...attempt, score, correctCount, gradingStatus });
      }
      const family = await tx.examAttempt.findMany({ where: { ...await this.gradeFamily(tx, exam), status: AttemptStatus.SUBMITTED,
        gradingStatus: ExamAttemptGradingStatus.FINALIZED } });
      const candidates = [...family.filter((a) => !rescored.some((r) => r.id === a.id)), ...rescored];
      let changedGrades = 0;
      for (const studentId of new Set(rescored.map((a) => a.studentId))) {
        const best = highestFinalized(candidates.filter((a) => a.studentId === studentId));
        await this.grades!.setGrade(tx, { item, studentId,
          evaluationStatus: best ? GradeEvaluationStatus.GRADED : GradeEvaluationStatus.NOT_GRADED,
          rawScore: best ? selectedGradeScore(best, item.maxScore) : null, sourceAttemptId: best?.id ?? null,
          actorId: teacherId, gradedById: teacherId, publish: false, reason: 'EXAM_QUESTION_RECOVERY' });
        changedGrades++;
        if (exam.lessonId) await this.progress?.reconcileLesson(studentId, exam.lessonId, tx);
      }
      const changed = await tx.exam.updateMany({ where: { id: examId, updatedAt: exam.updatedAt },
        data: { questions: revisedSource as Prisma.InputJsonValue,
          updatedAt: new Date(Math.max(Date.now(), exam.updatedAt.getTime() + 1)) } });
      if (changed.count !== 1) throw new ConflictException('Đề vừa thay đổi; dừng chấm lại');
      await tx.gradeRecordAudit.create({ data: {
        examId, sourceType: 'EXAM', actorId: teacherId, action: 'EXAM_QUESTION_RESOLVED', reason: dto.reason.trim(),
        before: { question: target } as Prisma.InputJsonValue, after: { questionId: dto.questionId, mode: dto.mode,
          correctOptionIds: nextKey, regradedAttempts: attempts.length },
      } });
      return { regradedAttempts: attempts.length, changedGrades, requiresResultPublication: true };
    });
  }

  async publishExamResults(id: string, teacherId: string) {
    const exam = await this.requireExam(id, teacherId);
    if (exam.archivedAt) throw new ConflictException('Exam đã lưu trữ; không thể công bố điểm mới');
    if (!exam.termId || !exam.subjectId || !exam.classId || !this.grades)
      throw new BadRequestException('Bài kiểm tra chưa có context Gradebook hợp lệ');
    const examStatus = this.calculateStatus(exam.settings, exam.published);
    if (!exam.published || examStatus === ExamStatus.DRAFT || examStatus === ExamStatus.SCHEDULED)
      throw new BadRequestException('Chỉ công bố kết quả khi bài kiểm tra đã mở');
    const subject = await this.prisma.subject.findUnique({ where: { id: exam.subjectId } });
    if (!subject) throw new ConflictException('Môn học của bài kiểm tra không tồn tại; cần cách ly');
    return this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, exam);
      const item = await tx.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', gradeExamId(exam)) } });
      if (!item) throw new ConflictException('Bài kiểm tra chưa có GradeItem; không tự suy đoán dữ liệu lịch sử');
      if (item.status === 'ARCHIVED') throw new ConflictException('Bài kiểm tra đã lưu trữ; không thể công bố điểm mới');
      const attempts = await tx.examAttempt.findMany({ where: {
        ...await this.gradeFamily(tx, exam), status: AttemptStatus.SUBMITTED,
        gradingStatus: ExamAttemptGradingStatus.FINALIZED,
      }, orderBy: [{ score: 'desc' }, { submittedAt: 'desc' }, { id: 'desc' }] });
      const selected = new Map<string, (typeof attempts)[number]>();
      for (const studentId of new Set(attempts.map((attempt) => attempt.studentId))) {
        const best = highestFinalized(attempts.filter((attempt) => attempt.studentId === studentId));
        if (best) selected.set(studentId, best);
      }
      if (exam.resultStatus === ExamResultStatus.PUBLISHED) {
        const existing = await tx.studentGrade.findMany({ where: { gradeItemId: item.id } });
        if ([...selected.values()].every((attempt) => existing.some((grade) =>
          grade.studentId === attempt.studentId && grade.publicationStatus === 'PUBLISHED' &&
          grade.publishedSourceAttemptId === attempt.id && grade.publishedRawScore === selectedGradeScore(attempt, item.maxScore))))
          return { publishedStudents: 0, resultStatus: ExamResultStatus.PUBLISHED };
      }
      await this.grades!.touchOpenTerm(tx, exam.termId!);
      const publishedAt = new Date();
      let count = 0;
      for (const attempt of selected.values()) {
        if (attempt.score === null) continue;
        const review = await tx.examStudentTeacherReview.findUnique({ where: { examId_studentId: { examId: id, studentId: attempt.studentId } } });
        await this.grades!.setGrade(tx, {
          item, studentId: attempt.studentId, evaluationStatus: GradeEvaluationStatus.GRADED,
          rawScore: selectedGradeScore(attempt, item.maxScore), sourceAttemptId: attempt.id, actorId: teacherId,
          gradedById: attempt.finalizedBy, gradedAt: attempt.finalizedAt ?? attempt.submittedAt,
          publish: true, publishedAt, feedback: review?.publishedComment ?? (review?.status === 'PUBLISHED' ? review.comment : undefined), reason: 'EXAM_RESULT_PUBLISHED',
        });
        count++;
      }
      await tx.exam.update({ where: { id }, data: {
        resultStatus: ExamResultStatus.PUBLISHED, resultPublishedAt: publishedAt,
        resultPublishedBy: teacherId,
      } });
      await tx.gradeRecordAudit.create({ data: {
        examId: id, sourceType: 'EXAM', actorId: teacherId, action: 'EXAM_RESULTS_PUBLISHED',
        before: { resultStatus: exam.resultStatus ?? 'UNPUBLISHED' },
        after: { resultStatus: 'PUBLISHED', publishedStudents: count },
      } });
      return { publishedStudents: count, resultStatus: ExamResultStatus.PUBLISHED };
    });
  }

  async listSubmissions(examId: string, teacherId: string) {
    const exam = await this.requireExam(examId, teacherId);
    const settings = this.normalizeStoredExamSettings(asObject(exam.settings));
    const examVersionCount = this.getExamVersionCount(settings);
    const attempts = await this.prisma.examAttempt.findMany({
      where: { examId },
      orderBy: { updatedAt: 'desc' },
    });
    const students = await this.prisma.user.findMany({
      where: { id: { in: attempts.map((attempt) => attempt.studentId) } },
      select: { id: true, accountName: true },
    });
    const studentCodeById = new Map(students.map((student) => [student.id, student.accountName]));
    return Promise.all(
      attempts.map(async (attempt) => {
        const expiration = this.getAttemptExpiration(attempt, asObject(exam.settings));
        const current =
          attempt.status === AttemptStatus.IN_PROGRESS && attempt.autoSubmitEligible === true &&
          Date.now() >= expiration.getTime()
            ? await this.finalizeAttempt(attempt, exam)
            : attempt;
        const examVersionNumber = this.getExamVersionNumber(
          exam.id,
          current.studentId,
          examVersionCount,
        );
        return {
          ...this.serializeAttempt(current, expiration),
          examCode: examVersionCount > 1 ? String(examVersionNumber).padStart(3, '0') : null,
          studentCode: studentCodeById.get(current.studentId) ?? null,
        };
      }),
    );
  }

  async getClassReport(examId: string, teacherId: string) {
    const exam = await this.requireExam(examId, teacherId);
    const canonicalItem = this.grades && exam.termId
      ? await this.prisma.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', gradeExamId(exam)) } }) : null;
    const publishedGrades = canonicalItem ? await this.prisma.studentGrade.findMany({ where: {
      gradeItemId: canonicalItem.id, publishedAt: { not: null },
    }, select: { studentId: true } }) : [];
    const audienceIds = exam.audienceProvenance === 'SNAPSHOT'
      ? (await this.prisma.examRecipient.findMany({ where: { examId }, select: { studentId: true } }))
        .map((recipient) => recipient.studentId)
      : null;
    const [enrollments, attemptRows, questionRows, reviews] = await Promise.all([
      this.prisma.classStudentEnrollment.findMany({
        where: audienceIds === null
          ? { classId: exam.classId, isActive: true, ...ENROLLMENT_NOT_DELETED }
          : { classId: exam.classId, studentId: { in: audienceIds } },
        include: {
          student: {
            select: {
              id: true,
              fullName: true,
              accountName: true,
              avatarUrl: true,
              deletedAt: true,
            },
          },
        },
        orderBy: { student: { fullName: 'asc' } },
      }),
      this.prisma.examAttempt.findMany({
        where: { examId },
        orderBy: { startedAt: 'desc' },
      }),
      this.prisma.question.findMany({
        where: {
          id: {
            in: asArray<{ questionId: string }>(exam.questions).map((item) => item.questionId),
          },
        },
      }),
      this.prisma.examStudentTeacherReview.findMany({ where: { examId } }),
    ]);

    const attempts = await Promise.all(
      attemptRows.map(async (attempt) => {
        const expiration = this.getAttemptExpiration(attempt, asObject(exam.settings));
        return attempt.status === AttemptStatus.IN_PROGRESS && attempt.autoSubmitEligible === true &&
          Date.now() >= expiration.getTime()
          ? this.finalizeAttempt(attempt, exam)
          : attempt;
      }),
    );
    const activeEnrollments = enrollments.filter((enrollment) => !enrollment.student.deletedAt);
    const roster = audienceIds === null ? activeEnrollments.map((enrollment) => ({
      studentId: enrollment.studentId, student: enrollment.student,
    })) : (await this.prisma.user.findMany({ where: { id: { in: audienceIds } },
      select: { id: true, fullName: true, accountName: true, avatarUrl: true, deletedAt: true },
      orderBy: { fullName: 'asc' },
    })).map((student) => ({ studentId: student.id, student }));
    const enrolledIds = new Set(roster.map((entry) => entry.studentId));
    const attemptsByStudent = new Map<string, ExamAttemptRecord[]>();
    for (const attempt of attempts) {
      if (!enrolledIds.has(attempt.studentId)) continue;
      const current = attemptsByStudent.get(attempt.studentId) ?? [];
      current.push(attempt);
      attemptsByStudent.set(attempt.studentId, current);
    }

    const examQuestions = asArray<JsonObject>(exam.questions)
      .map((item) => ({
        questionId: typeof item.questionId === 'string' ? item.questionId : '',
        order: Number(item.order ?? 0),
        points: Number(item.points ?? 0),
        type: questionRows.find((row) => row.id === item.questionId)?.type ?? null,
        topicId:
          typeof item.topicId === 'string' && item.topicId
            ? item.topicId
            : (questionRows.find((row) => row.id === item.questionId)?.topicId ?? ''),
        topicName:
          typeof item.topicName === 'string' && item.topicName.trim()
            ? item.topicName.trim()
            : questionRows.find((row) => row.id === item.questionId)?.topicName ||
              'Chưa gắn chủ đề',
      }))
      .filter((item) => item.questionId);
    const questionsById = new Map(questionRows.map((question) => [question.id, question]));
    const reviewsByStudent = new Map(reviews.map((review) => [review.studentId, review]));
    const selectedAttempts: Array<{
      studentId: string;
      answers: JsonObject[];
      snapshots: AttemptQuestionSnapshot[];
    }> = [];

    const students = roster.map((enrollment) => {
      const studentAttempts = [...(attemptsByStudent.get(enrollment.studentId) ?? [])].sort(
        (left, right) => right.startedAt.getTime() - left.startedAt.getTime(),
      );
      const submittedAttempts = studentAttempts.filter(
        (attempt) => attempt.status === AttemptStatus.SUBMITTED,
      );
      const bestFinalized = highestFinalized(submittedAttempts);
      const selectedAttempt = bestFinalized ?? [...submittedAttempts].sort(
        (left, right) =>
          (right.submittedAt?.getTime() ?? right.startedAt.getTime()) -
          (left.submittedAt?.getTime() ?? left.startedAt.getTime()),
      )[0];
      const activeAttempt = studentAttempts.find(
        (attempt) => attempt.status === AttemptStatus.IN_PROGRESS,
      );
      const reportAttempt = selectedAttempt ?? activeAttempt ?? null;
      const topicPerformance = selectedAttempt
        ? this.buildStudentTopicPerformance(selectedAttempt, examQuestions)
        : [];
      const selectedSnapshots = bestFinalized
        ? asAttemptQuestionSnapshots(bestFinalized.questionSnapshot)
        : [];
      if (bestFinalized) {
        selectedAttempts.push({
          studentId: enrollment.studentId,
          answers: asArray<JsonObject>(bestFinalized.answers),
          snapshots: selectedSnapshots,
        });
      }
      const maxScore = selectedAttempt?.maxScore ?? exam.totalPoints;
      const partial = !!selectedAttempt && !bestFinalized;
      const snapshots = selectedAttempt ? asAttemptQuestionSnapshots(selectedAttempt.questionSnapshot) : [];
      const gradedEssayIds = new Set(asArray<ManualEssayGrade>(selectedAttempt?.manualGrades ?? null)
        .map((grade) => grade.questionId));
      const ungradedPointsPossible = snapshots.filter((question) => question.type === QuestionType.ESSAY && !question.faultPolicy &&
        !gradedEssayIds.has(question.questionId)).reduce((sum, question) => sum + question.points, 0);
      const percentage =
        !partial &&
        selectedAttempt?.score !== null &&
        selectedAttempt?.score !== undefined &&
        maxScore > 0
          ? roundScore((selectedAttempt.score / maxScore) * 100)
          : null;
      const supportTopicNames = topicPerformance
        .filter((topic) => topic.accuracy < 60)
        .map((topic) => topic.topicName);
      const review = reviewsByStudent.get(enrollment.studentId);
      return {
        id: enrollment.student.id,
        fullName: enrollment.student.fullName,
        studentCode: enrollment.student.accountName,
        avatarUrl: enrollment.student.avatarUrl,
        participationStatus: selectedAttempt
          ? ('SUBMITTED' as const)
          : activeAttempt
            ? ('IN_PROGRESS' as const)
            : ('NOT_STARTED' as const),
        attemptCount: studentAttempts.length,
        submittedAttemptCount: submittedAttempts.length,
        selectedAttempt: reportAttempt
          ? {
              id: reportAttempt.id,
              status: reportAttempt.status,
              startedAt: reportAttempt.startedAt,
              submittedAt: reportAttempt.submittedAt,
              score: partial || reportAttempt.score === null ? null : roundScore(reportAttempt.score),
              autoScoredSubtotal: partial ? reportAttempt.score : null,
              maxScore,
              percentage,
              gradingStatus: partial ? 'PARTIAL' as const : 'COMPLETE' as const,
              published: publishedGrades.some((grade) => grade.studentId === enrollment.studentId),
              scoredPointsPossible: partial ? roundScore(maxScore - ungradedPointsPossible) : maxScore,
              ungradedPointsPossible: partial ? roundScore(ungradedPointsPossible) : 0,
              durationSeconds: reportAttempt.durationSeconds,
            }
          : null,
        topicPerformance,
        needsSupport:
          selectedAttempt !== undefined &&
          ((percentage !== null && percentage < 60) || supportTopicNames.length > 0),
        supportTopicNames,
        review: review
          ? {
              comment: review.comment,
              status: review.status,
              publishedAt: review.publishedAt,
              updatedAt: review.updatedAt,
            }
          : null,
      };
    });

    const questionPerformance = [...examQuestions].sort((left, right) => left.order - right.order).map((examQuestion, index) => {
      const question = questionsById.get(examQuestion.questionId);
      const original = selectedAttempts.flatMap((selected) => selected.snapshots).find((snapshot) => snapshot.questionId === examQuestion.questionId);
      const type = original?.type ?? question?.type ?? null;
      const scorable = type !== null && type !== QuestionType.ESSAY && !original?.faultPolicy;
      let opportunityCount = 0;
      let answeredCount = 0;
      let correctCount = 0;
      const supportStudentIds: string[] = [];
      const optionCounts = new Map<string, number>();
      let snapshotOptions: QuestionOptionDto[] = [];
      for (const selected of selectedAttempts) {
        const snapshot = selected.snapshots.find(
          (item) => item.questionId === examQuestion.questionId,
        );
        if (!snapshot) continue;
        opportunityCount += 1;
        snapshotOptions = snapshotOptions.length ? snapshotOptions : snapshot.options;
        const answer = selected.answers.find(
          (item) => item.questionId === examQuestion.questionId,
        );
        const selectedIds = asStringArray(answer?.selectedOptionIds);
        if (selectedIds.length || (typeof answer?.essayText === 'string' && answer.essayText.trim())) {
          answeredCount += 1;
        }
        for (const optionId of selectedIds) {
          optionCounts.set(optionId, (optionCounts.get(optionId) ?? 0) + 1);
        }
        if (!scorable) continue;
        const expected = [...snapshot.correctOptionIds].sort();
        const actual = [...selectedIds].sort();
        const correct = expected.length > 0 && expected.length === actual.length &&
          expected.every((value, answerIndex) => value === actual[answerIndex]);
        if (correct) correctCount += 1;
        else supportStudentIds.push(selected.studentId);
      }
      const unansweredCount = opportunityCount - answeredCount;
        const incorrectCount = scorable ? opportunityCount - correctCount - unansweredCount : null;
        const accuracy =
          scorable && opportunityCount ? roundScore((correctCount / opportunityCount) * 100) : null;
        const correctOptionIds =
          original?.correctOptionIds ?? asStringArray(question?.correctOptionIds);
        const analysisOptions = snapshotOptions.length
          ? snapshotOptions
          : (original?.options ?? asArray<QuestionOptionDto>(question?.options ?? null));
        const correctedResponses = scorable
          ? selectedAttempts.flatMap((selected) => {
              const snapshot = selected.snapshots.find(
                (item) => item.questionId === examQuestion.questionId,
              );
              if (!snapshot) return [];
              const answer = selected.answers.find(
                (item) => item.questionId === examQuestion.questionId,
              );
              const expected = [...snapshot.correctOptionIds].sort();
              const actual = [...asStringArray(answer?.selectedOptionIds)].sort();
              let restPoints = 0;
              let restPointsPossible = 0;
              for (const otherSnapshot of selected.snapshots) {
                if (
                  otherSnapshot.questionId === examQuestion.questionId ||
                  otherSnapshot.type === QuestionType.ESSAY
                ) {
                  continue;
                }
                restPointsPossible += otherSnapshot.points;
                const otherAnswer = selected.answers.find(
                  (item) => item.questionId === otherSnapshot.questionId,
                );
                const otherExpected = [...otherSnapshot.correctOptionIds].sort();
                const otherActual = [...asStringArray(otherAnswer?.selectedOptionIds)].sort();
                if (
                  otherExpected.length === otherActual.length &&
                  otherExpected.every((value, answerIndex) => value === otherActual[answerIndex])
                ) {
                  restPoints += otherSnapshot.points;
                }
              }
              if (restPointsPossible <= 0) return [];
              return [
                {
                  itemScore:
                    expected.length > 0 &&
                    expected.length === actual.length &&
                    expected.every((value, answerIndex) => value === actual[answerIndex])
                      ? 1
                      : 0,
                  restScore: restPoints / restPointsPossible,
                },
              ];
            })
          : [];
        const discriminationIndex = pearsonCorrelation(correctedResponses);
        const difficultyLevel =
          accuracy === null
            ? ('NOT_APPLICABLE' as const)
            : accuracy < 30
              ? ('VERY_DIFFICULT' as const)
              : accuracy < 50
                ? ('DIFFICULT' as const)
                : accuracy <= 80
                  ? ('MODERATE' as const)
                  : accuracy <= 90
                    ? ('EASY' as const)
                    : ('VERY_EASY' as const);
        const discriminationLevel =
          discriminationIndex === null
            ? ('INSUFFICIENT_DATA' as const)
            : discriminationIndex < 0
              ? ('NEGATIVE' as const)
              : discriminationIndex < 0.2
                ? ('POOR' as const)
                : discriminationIndex < 0.3
                  ? ('ACCEPTABLE' as const)
                  : discriminationIndex < 0.4
                    ? ('GOOD' as const)
                    : ('EXCELLENT' as const);
        const optionDistribution = analysisOptions.map((option, optionIndex) => {
          const selectedCount = optionCounts.get(option.id) ?? 0;
          const isCorrect = correctOptionIds.includes(option.id);
          return {
            optionId: option.id,
            label: option.label || optionLabel(optionIndex),
            text: option.text,
            selectedCount,
            selectedRate: opportunityCount
              ? roundScore((selectedCount / opportunityCount) * 100)
              : 0,
            isCorrect,
            functioningDistractor:
              !scorable || isCorrect || opportunityCount < MIN_ITEM_ANALYSIS_SAMPLE
                ? null
                : selectedCount / opportunityCount >= MIN_DISTRACTOR_SELECTION_RATE,
          };
        });
        const flags: string[] = [];
        if (scorable && opportunityCount < MIN_ITEM_ANALYSIS_SAMPLE) {
          flags.push('LOW_SAMPLE');
        } else {
          if (accuracy !== null && accuracy < 30) flags.push('TOO_DIFFICULT');
          if (accuracy !== null && accuracy > 90) flags.push('TOO_EASY');
          if (discriminationIndex !== null && discriminationIndex < 0)
            flags.push('NEGATIVE_DISCRIMINATION');
          else if (discriminationIndex !== null && discriminationIndex < 0.2)
            flags.push('LOW_DISCRIMINATION');
          if (optionDistribution.some((option) => option.functioningDistractor === false))
            flags.push('NON_FUNCTIONING_DISTRACTOR');
        }
        return {
          questionId: examQuestion.questionId,
          order: index + 1,
          content: original?.content ?? question?.content ?? 'Câu hỏi không còn trong ngân hàng',
          explanation: original?.explanation ?? question?.explanation ?? '',
          correctAnswers: (
            original?.options ?? asArray<QuestionOptionDto>(question?.options ?? null)
          )
            .filter((option) =>
              (original?.correctOptionIds ?? asStringArray(question?.correctOptionIds)).includes(
                option.id,
              ),
            )
            .map((option) => ({ label: option.label, text: option.text })),
          type,
          topicId: examQuestion.topicId,
          topicName: original?.topicName || examQuestion.topicName,
          opportunityCount,
          answeredCount,
          correctCount: scorable ? correctCount : null,
          incorrectCount,
          unansweredCount,
          accuracy,
          supportStudentCount: scorable ? supportStudentIds.length : null,
          supportStudentIds: scorable ? supportStudentIds : [],
          optionDistribution,
          itemAnalysis: {
            sampleSize: opportunityCount,
            discriminationSampleSize: correctedResponses.length,
            discriminationMethod: 'CORRECTED_ITEM_TOTAL_CORRELATION' as const,
            evidenceLevel:
              opportunityCount < MIN_ITEM_ANALYSIS_SAMPLE
                ? ('LIMITED' as const)
                : opportunityCount < ESTABLISHED_ITEM_ANALYSIS_SAMPLE
                  ? ('DEVELOPING' as const)
                  : ('ESTABLISHED' as const),
            difficultyLevel,
            discriminationIndex,
            discriminationLevel,
            flags,
          },
        };
      });

    const topicMap = new Map<
      string,
      {
        topicId: string;
        topicName: string;
        questionIds: Set<string>;
        opportunityCount: number;
        answeredCount: number;
        correctCount: number;
        incorrectCount: number;
        unansweredCount: number;
      }
    >();
    for (const question of questionPerformance) {
      if (question.accuracy === null) continue;
      const key = question.topicId || question.topicName;
      const topic = topicMap.get(key) ?? {
        topicId: question.topicId,
        topicName: question.topicName,
        questionIds: new Set<string>(),
        opportunityCount: 0,
        answeredCount: 0,
        correctCount: 0,
        incorrectCount: 0,
        unansweredCount: 0,
      };
      topic.questionIds.add(question.questionId);
      topic.opportunityCount += question.opportunityCount;
      topic.answeredCount += question.answeredCount;
      topic.correctCount += question.correctCount ?? 0;
      topic.incorrectCount += question.incorrectCount ?? 0;
      topic.unansweredCount += question.unansweredCount;
      topicMap.set(key, topic);
    }
    const topicPerformance = [...topicMap.values()]
      .map((topic) => {
        const supportStudentIds = students
          .filter((student) =>
            student.topicPerformance.some(
              (performance) =>
                (performance.topicId || performance.topicName) ===
                  (topic.topicId || topic.topicName) && performance.accuracy < 60,
            ),
          )
          .map((student) => student.id);
        return {
          topicId: topic.topicId,
          topicName: topic.topicName,
          questionCount: topic.questionIds.size,
          opportunityCount: topic.opportunityCount,
          answeredCount: topic.answeredCount,
          correctCount: topic.correctCount,
          incorrectCount: topic.incorrectCount,
          unansweredCount: topic.unansweredCount,
          accuracy: topic.opportunityCount
            ? roundScore((topic.correctCount / topic.opportunityCount) * 100)
            : null,
          supportStudentCount: supportStudentIds.length,
          supportStudentIds,
        };
      })
      .sort(
        (left, right) =>
          (left.accuracy ?? 101) - (right.accuracy ?? 101) ||
          left.topicName.localeCompare(right.topicName, 'vi'),
      );

    const selectedSubmitted = students.flatMap((student) =>
      student.participationStatus === 'SUBMITTED' && student.selectedAttempt
        ? [student.selectedAttempt]
        : [],
    );
    const scores = selectedSubmitted.flatMap((attempt) =>
      attempt.score === null || attempt.gradingStatus === 'PARTIAL' ? [] : [attempt.score],
    );
    const percentages = selectedSubmitted.flatMap((attempt) =>
      attempt.percentage === null ? [] : [attempt.percentage],
    );
    const durations = selectedSubmitted.flatMap((attempt) =>
      attempt.durationSeconds === null ? [] : [attempt.durationSeconds],
    );
    return {
      generatedAt: new Date(),
      policy: {
        enrollmentScope: audienceIds === null ? 'CURRENT_ACTIVE_ENROLLMENTS' : 'PUBLISHED_AUDIENCE_SNAPSHOT',
        audienceProvenance: audienceIds === null ? 'LEGACY_UNKNOWN' : 'SNAPSHOT',
        selectedAttemptRule: 'HIGHEST_FINALIZED',
        activeAttemptFallback: 'LATEST_IN_PROGRESS_FOR_DISPLAY_ONLY',
        supportThresholdPercent: 60,
        note:
          'Mỗi học sinh đóng góp lượt có điểm cao nhất đã chấm xong vào thống kê. Lượt chưa chấm xong/đang làm chỉ dùng để theo dõi.',
      },
      summary: {
        enrolledStudentCount: students.length,
        uniqueAttemptedStudentCount: students.filter((student) => student.attemptCount > 0).length,
        totalAttemptCount: attempts.filter((attempt) => enrolledIds.has(attempt.studentId)).length,
        notStartedCount: students.filter((student) => student.participationStatus === 'NOT_STARTED')
          .length,
        inProgressStudentCount: students.filter(
          (student) => student.participationStatus === 'IN_PROGRESS',
        ).length,
        submittedStudentCount: students.filter(
          (student) => student.participationStatus === 'SUBMITTED',
        ).length,
        finalizedStudentCount: students.filter((student) =>
          (attemptsByStudent.get(student.id) ?? []).some((attempt) =>
            attempt.gradingStatus === ExamAttemptGradingStatus.FINALIZED)).length,
        publishedStudentCount: students.filter((student) =>
          publishedGrades.some((grade) => grade.studentId === student.id)).length,
        selectedSubmittedAttemptCount: selectedSubmitted.length,
        ungradedSubmittedAttemptCount: selectedSubmitted.filter(
          (attempt) => attempt.gradingStatus === 'PARTIAL',
        ).length,
        averageScore: average(scores),
        medianScore: median(scores),
        averagePercentage: average(percentages),
        medianPercentage: median(percentages),
        averageDurationSeconds: average(durations),
        medianDurationSeconds: median(durations),
      },
      students,
      questionPerformance,
      topicPerformance,
    };
  }

  async assertTeacherExam(examId: string, teacherId: string): Promise<void> {
    await this.requireExam(examId, teacherId);
  }

  async prepareClassReportAnalysis(examId: string, teacherId: string) {
    const exam = await this.requireExam(examId, teacherId);
    const [report, classTopics] = await Promise.all([
      this.getClassReport(examId, teacherId),
      this.prisma.classTopic.findMany({
        where: {
          teacherId,
          classId: exam.classId,
          subjectId: exam.subjectId,
          OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
        },
        include: {
          materials: true,
          materialAssignments: { include: { material: true } },
        },
      }),
    ]);
    const readyMaterials = classTopics
      .flatMap((topic) => [
        ...topic.materials,
        ...topic.materialAssignments.map((assignment) => assignment.material),
      ])
      .filter(
        (material, index, all) =>
          material.status === LearningMaterialStatus.READY &&
          !material.deletedAt &&
          all.findIndex((item) => item.id === material.id) === index,
      );
    const evaluatedStudents = report.students.filter(
      (student) =>
        student.participationStatus === 'SUBMITTED' &&
        student.selectedAttempt?.percentage !== null &&
        student.selectedAttempt?.percentage !== undefined,
    );
    const atRiskStudentCount = evaluatedStudents.filter((student) => student.needsSupport).length;

    const scoreDistribution = [
      { range: '0-39%', count: 0 },
      { range: '40-59%', count: 0 },
      { range: '60-79%', count: 0 },
      { range: '80-100%', count: 0 },
    ];
    for (const student of report.students) {
      const value =
        student.participationStatus === 'SUBMITTED' ? student.selectedAttempt?.percentage : null;
      if (value === null || value === undefined) continue;
      const bucket =
        value < 40
          ? scoreDistribution[0]
          : value < 60
            ? scoreDistribution[1]
            : value < 80
              ? scoreDistribution[2]
              : scoreDistribution[3];
      bucket.count += 1;
    }

    const input: ClassReportAiInput = {
      exam: {
        title: exam.title,
        className: exam.className,
        subjectName: exam.subjectName,
        totalPoints: exam.totalPoints,
      },
      policy: { supportThresholdPercent: report.policy.supportThresholdPercent },
      summary: {
        enrolledStudentCount: report.summary.enrolledStudentCount,
        uniqueAttemptedStudentCount: report.summary.uniqueAttemptedStudentCount,
        totalAttemptCount: report.summary.totalAttemptCount,
        notStartedCount: report.summary.notStartedCount,
        inProgressStudentCount: report.summary.inProgressStudentCount,
        submittedStudentCount: report.summary.submittedStudentCount,
        averagePercentage: report.summary.averagePercentage,
        medianPercentage: report.summary.medianPercentage,
        averageDurationSeconds: report.summary.averageDurationSeconds,
      },
      supportStudentCount: report.students.filter((student) => student.needsSupport).length,
      materialContext: {
        available: readyMaterials.length > 0,
        readyMaterialCount: readyMaterials.length,
      },
      riskSummary: {
        basis: 'EXAM_RESULTS_ONLY',
        atRiskStudentCount,
        evaluatedStudentCount: evaluatedStudents.length,
        atRiskPercentage: evaluatedStudents.length
          ? Math.round((atRiskStudentCount / evaluatedStudents.length) * 1_000) / 10
          : null,
      },
      scoreDistribution,
      topics: report.topicPerformance.map((topic) => ({
        name: topic.topicName,
        questionCount: topic.questionCount,
        opportunityCount: topic.opportunityCount,
        accuracy: topic.accuracy,
        supportStudentCount: topic.supportStudentCount,
      })),
      questions: report.questionPerformance.map((question) => ({
        order: question.order,
        content: question.content,
        explanation: question.explanation,
        correctAnswers: question.correctAnswers,
        incorrectCount: question.incorrectCount,
        options: question.optionDistribution,
        topicName: question.topicName,
        opportunityCount: question.opportunityCount,
        accuracy: question.accuracy,
        unansweredCount: question.unansweredCount,
        itemAnalysis: question.itemAnalysis,
      })),
    };
    // Ignore request timestamps; include selected attempt identities to detect replaced submissions.
    const version = createHash('sha256')
      .update(
        JSON.stringify({
          schema: 2,
          input,
          students: report.students
            .map((student) => ({
              id: student.id,
              status: student.participationStatus,
              attempt: student.selectedAttempt?.id,
              submittedAt: student.selectedAttempt?.submittedAt,
            }))
            .sort((left, right) => left.id.localeCompare(right.id)),
        }),
      )
      .digest('hex');
    return { input, version, canAnalyze: report.summary.selectedSubmittedAttemptCount > 0 };
  }

  async analyzeClassReport(examId: string, teacherId: string) {
    const { input, canAnalyze } = await this.prepareClassReportAnalysis(examId, teacherId);
    if (!canAnalyze)
      throw new BadRequestException('Cần ít nhất một bài đã nộp để AI phân tích kết quả lớp');
    if (!this.classReportAi)
      throw new ServiceUnavailableException('Dịch vụ phân tích lớp chưa sẵn sàng');
    return this.classReportAi.analyze(input);
  }

  async analyzeExamList(teacherId: string, dto: AnalyzeExamListDto) {
    if (!this.classReportAi) {
      throw new ServiceUnavailableException('Dịch vụ phân tích lớp chưa sẵn sàng');
    }

    const examIds = [...new Set(dto.examIds)];
    const exams = await this.prisma.exam.findMany({
      where: {
        id: { in: examIds },
        teacherId,
        classId: dto.classId,
        ...ASSIGNED_EXAM_NOT_DELETED,
      },
      orderBy: { updatedAt: 'asc' },
    });
    if (exams.length !== examIds.length || !exams.every(isAssignedExamRecord)) {
      throw new BadRequestException(
        'Danh sách bài kiểm tra không hợp lệ hoặc không thuộc lớp đã chọn',
      );
    }

    const reports = await Promise.all(
      exams.map(async (exam) => ({ exam, report: await this.getClassReport(exam.id, teacherId) })),
    );
    const analyzable = reports.filter(
      ({ report }) => report.summary.selectedSubmittedAttemptCount > 0,
    );
    if (!analyzable.length) {
      throw new BadRequestException('Cần ít nhất một bài kiểm tra có bài đã nộp để AI phân tích');
    }

    const topicMap = new Map<
      string,
      { name: string; examIds: Set<string>; opportunityCount: number; correctCount: number }
    >();
    for (const { exam, report } of analyzable) {
      for (const topic of report.topicPerformance) {
        const key = topic.topicId || topic.topicName;
        const current = topicMap.get(key) ?? {
          name: topic.topicName,
          examIds: new Set<string>(),
          opportunityCount: 0,
          correctCount: 0,
        };
        current.examIds.add(exam.id);
        current.opportunityCount += topic.opportunityCount;
        current.correctCount += topic.correctCount;
        topicMap.set(key, current);
      }
    }

    return this.classReportAi.analyzeExamList({
      class: { id: dto.classId, name: exams[0].className },
      filters: { status: 'SELECTED', keyword: null },
      examCount: exams.length,
      analyzedExamCount: analyzable.length,
      exams: analyzable.map(({ exam, report }) => {
        const settings = asObject(exam.settings);
        const endedAt =
          typeof settings.endsAt === 'string' ? settings.endsAt : exam.updatedAt.toISOString();
        const enrolled = report.summary.enrolledStudentCount;
        return {
          title: exam.title,
          subjectName: exam.subjectName,
          status: exam.status,
          endedAt,
          enrolledStudentCount: enrolled,
          submittedStudentCount: report.summary.submittedStudentCount,
          completionRate: enrolled
            ? roundScore((report.summary.submittedStudentCount / enrolled) * 100)
            : 0,
          averagePercentage: report.summary.averagePercentage,
          medianPercentage: report.summary.medianPercentage,
          supportStudentCount: report.students.filter((student) => student.needsSupport).length,
          topics: report.topicPerformance.map((topic) => ({
            name: topic.topicName,
            accuracy: topic.accuracy,
            opportunityCount: topic.opportunityCount,
          })),
        };
      }),
      topicTrends: [...topicMap.values()]
        .map((topic) => ({
          name: topic.name,
          examCount: topic.examIds.size,
          opportunityCount: topic.opportunityCount,
          weightedAccuracy: topic.opportunityCount
            ? roundScore((topic.correctCount / topic.opportunityCount) * 100)
            : null,
        }))
        .sort(
          (left, right) =>
            (left.weightedAccuracy ?? 101) - (right.weightedAccuracy ?? 101) ||
            left.name.localeCompare(right.name, 'vi'),
        ),
    });
  }

  async createInsightAction(
    examId: string,
    sender: AuthenticatedUser,
    dto: CreateExamInsightActionDto,
  ) {
    const exam = await this.requireExam(examId, sender.id);
    const report = await this.getClassReport(examId, sender.id);
    const enrolledIds = new Set(report.students.map((student) => student.id));
    const recipientIds = [...new Set(dto.studentIds)].filter((studentId) =>
      enrolledIds.has(studentId),
    );
    if (recipientIds.length !== dto.studentIds.length) {
      throw new BadRequestException('Nhóm nhận có học sinh không còn thuộc lớp');
    }
    const dueAt = dto.dueAt ? new Date(dto.dueAt) : null;
    if (dueAt && dueAt.getTime() <= Date.now()) {
      throw new BadRequestException('Hạn hoàn thành phải ở tương lai');
    }
    const title = dto.title.trim();
    const message = dto.message.trim();
    const groupLabel = dto.groupLabel.trim();
    if (!title || !message || !groupLabel) {
      throw new BadRequestException('Vui lòng nhập đầy đủ tiêu đề, nội dung và tên nhóm');
    }
    const content = [
      `Nhóm học sinh: ${groupLabel}`,
      message,
      dueAt ? `Hạn hoàn thành: ${dueAt.toLocaleString('vi-VN')}` : null,
    ]
      .filter((value): value is string => Boolean(value))
      .join('\n\n');
    const id = createHash('sha256')
      .update(
        JSON.stringify([sender.id, examId, dto.kind, [...recipientIds].sort(), title, content]),
      )
      .digest('hex')
      .slice(0, 24);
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
          kind: NotificationKind.CLASS_STUDENTS,
          classId: exam.classId,
          subjectId: exam.subjectId,
          examId,
          targetRole: UserRole.STUDENT,
          actionUrl:
            dto.kind === 'ASSIGNMENT'
              ? `/student/courses/${exam.classId}/${exam.subjectId}`
              : `/student/exams/${examId}`,
          title: dto.kind === 'ASSIGNMENT' ? `Bài ôn tập: ${title}` : title,
          message: content,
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

  async updateStudentReview(
    examId: string,
    studentId: string,
    teacherId: string,
    dto: UpdateExamStudentReviewDto,
  ) {
    const exam = await this.requireExam(examId, teacherId);
    const enrollment = await this.prisma.classStudentEnrollment.findFirst({
      where: {
        classId: exam.classId,
        studentId,
        isActive: true,
        ...ENROLLMENT_NOT_DELETED,
      },
      select: { id: true },
    });
    if (!enrollment && !await this.prisma.examAttempt.count({ where: { examId, studentId } }))
      throw new NotFoundException('Học sinh không có bài làm thuộc bài kiểm tra này');
    if (exam.archivedAt || exam.status === 'ARCHIVED') throw new ConflictException('Bài kiểm tra đã lưu trữ; không thể tạo công việc trả kết quả mới');
    const comment = dto.comment.trim();
    if (dto.status === TeacherReviewStatus.PUBLISHED && !comment) {
      throw new BadRequestException('Cần nhập nhận xét trước khi công bố');
    }
    const review = await this.attemptTransaction(async (tx) => {
      await requireWritableExamTerm(tx, exam.termId, true, 'GRADE');
      await this.touchExamTeacher(tx, teacherId, exam);
      const result = await tx.examStudentTeacherReview.upsert({
      where: { examId_studentId: { examId, studentId } },
      create: {
        examId,
        studentId,
        teacherId,
        comment,
        ...(dto.status === TeacherReviewStatus.PUBLISHED ? { publishedComment: comment } : {}),
        status: dto.status,
        publishedAt: dto.status === TeacherReviewStatus.PUBLISHED ? new Date() : null,
      },
      update: {
        teacherId,
        comment,
        ...(dto.status === TeacherReviewStatus.PUBLISHED ? { publishedComment: comment } : {}),
        status: dto.status,
        publishedAt: dto.status === TeacherReviewStatus.PUBLISHED ? new Date() : null,
      },
      });
      if (this.grades) {
        const item = await tx.gradeItem.findUnique({ where: { sourceKey: sourceKey('EXAM', gradeExamId(exam)) } });
        if (item) await tx.studentGrade.updateMany({ where: { gradeItemId: item.id, studentId }, data: {
          feedback: comment, ...(dto.status === TeacherReviewStatus.PUBLISHED ? { publishedFeedback: comment } : {}), revision: { increment: 1 },
        } });
        await tx.gradeRecordAudit.create({ data: { examId, studentId, actorId: teacherId, sourceType: 'EXAM',
          action: dto.status === TeacherReviewStatus.PUBLISHED ? 'REVIEW_PUBLISHED' : 'REVIEW_DRAFT_SAVED', before: {}, after: { status: dto.status, comment } } });
      }
      return result;
    });
    if (dto.status === TeacherReviewStatus.PUBLISHED) {
      await this.publishStudentReviewNotification(exam, studentId, teacherId, comment);
    }
    return {
      comment: review.comment,
      status: review.status,
      publishedAt: review.publishedAt,
      updatedAt: review.updatedAt,
    };
  }

  private async publishStudentReviewNotification(
    exam: AssignedExamRecord,
    studentId: string,
    teacherId: string,
    comment: string,
  ): Promise<void> {
    if (!this.prisma.notification || !this.prisma.notificationRecipient) return;
    const [teacher, latestAttempt] = await Promise.all([
      this.prisma.user.findUnique({
        where: { id: teacherId },
        select: { fullName: true, accountName: true },
      }),
      this.prisma.examAttempt.findFirst({
        where: { examId: exam.id, studentId, status: AttemptStatus.SUBMITTED },
        orderBy: [{ submittedAt: 'desc' }, { startedAt: 'desc' }],
        select: { id: true },
      }),
    ]);
    const notificationId = createHash('sha256')
      .update(`exam-review:${exam.id}:${studentId}`)
      .digest('hex')
      .slice(0, 24);
    const now = new Date();
    const notification = {
      senderId: teacherId,
      senderName: teacher?.fullName ?? teacher?.accountName ?? 'Giáo viên',
      kind: NotificationKind.CLASS_STUDENTS,
      classId: exam.classId,
      subjectId: exam.subjectId,
      examId: exam.id,
      studentId,
      actionUrl: latestAttempt
        ? `/student/attempts/${latestAttempt.id}/result`
        : `/student/exams/${exam.id}`,
      targetRole: UserRole.STUDENT,
      title: `Nhận xét bài kiểm tra: ${exam.title}`,
      message: comment,
      createdAt: now,
    };
    await this.prisma.notification.upsert({
      where: { id: notificationId },
      create: { id: notificationId, ...notification },
      update: notification,
    });
    await this.prisma.notificationRecipient.upsert({
      where: { notificationId_userId: { notificationId, userId: studentId } },
      create: { notificationId, userId: studentId },
      update: { readAt: null, createdAt: now },
    });
  }

  private buildStudentTopicPerformance(
    attempt: ExamAttemptRecord,
    examQuestions: Array<{
      questionId: string;
      topicId: string;
      topicName: string;
    }>,
  ) {
    const answers = asArray<JsonObject>(attempt.answers);
    const snapshots = asAttemptQuestionSnapshots(attempt.questionSnapshot);
    const topics = new Map<
      string,
      {
        topicId: string;
        topicName: string;
        opportunityCount: number;
        correctCount: number;
      }
    >();
    for (const snapshot of snapshots) {
      if (snapshot.type === QuestionType.ESSAY || snapshot.faultPolicy) continue;
      const examQuestion = examQuestions.find((item) => item.questionId === snapshot.questionId);
      const topicId = examQuestion?.topicId ?? '';
      const topicName = examQuestion?.topicName ?? 'Kiến thức tổng hợp';
      const key = topicId || topicName;
      const topic = topics.get(key) ?? {
        topicId,
        topicName,
        opportunityCount: 0,
        correctCount: 0,
      };
      topic.opportunityCount += 1;
      const selectedIds = asStringArray(
        answers.find((answer) => answer.questionId === snapshot.questionId)?.selectedOptionIds,
      ).sort();
      const expectedIds = [...snapshot.correctOptionIds].sort();
      if (
        expectedIds.length > 0 &&
        expectedIds.length === selectedIds.length &&
        expectedIds.every((value, index) => value === selectedIds[index])
      ) {
        topic.correctCount += 1;
      }
      topics.set(key, topic);
    }
    return [...topics.values()]
      .map((topic) => ({
        ...topic,
        accuracy: topic.opportunityCount
          ? roundScore((topic.correctCount / topic.opportunityCount) * 100)
          : 0,
      }))
      .sort((left, right) => left.accuracy - right.accuracy);
  }

  private async validateExamLesson(lessonId: string | null | undefined,
    classId: string, subjectId: string, requirePublished: boolean) {
    if (!lessonId) return;
    const lesson = await this.prisma.lesson.findUnique({ where: { id: lessonId }, include: { topic: true } });
    if (!lesson || lesson.deletedAt || lesson.topic.deletedAt || lesson.topic.classId !== classId ||
      lesson.topic.subjectId !== subjectId || lesson.status === 'ARCHIVED' || lesson.topic.status === 'ARCHIVED')
      throw new BadRequestException('Lesson gắn với Exam không thuộc lớp/môn hợp lệ');
    if (requirePublished && (lesson.status !== 'PUBLISHED' ||
      (lesson.topic.status !== 'PUBLISHED' && lesson.topic.status !== null)))
      throw new BadRequestException('Cần công bố Lesson và Topic trước khi gắn Exam đã công bố');
  }

  private async validateExamInput(
    dto: CreateExamDto,
    teacherId: string,
    publishing = false,
    trustedItems: JsonObject[] = [],
  ) {
    if (!dto.title.trim()) throw new BadRequestException('Tên bài kiểm tra không được để trống');
    const assignment = await this.requireTeachingAssignment(teacherId, dto.classId, dto.subjectId);
    this.validateExamSettings(dto.settings, publishing);
    if (publishing && !dto.questions.length) {
      throw new BadRequestException('Bài kiểm tra phải có ít nhất một câu hỏi');
    }
    if (
      dto.questions.some((question) => !Number.isFinite(question.points) || question.points <= 0)
    ) {
      throw new BadRequestException('Điểm của mỗi câu hỏi phải lớn hơn 0');
    }
    const totalPoints = dto.questions.reduce((total, question) => total + question.points, 0);
    if (totalPoints > 10.000001) {
      throw new BadRequestException('Tổng điểm bài kiểm tra không được vượt quá 10');
    }
    if (dto.settings.passingScore !== undefined &&
      (!Number.isFinite(dto.settings.passingScore) || dto.settings.passingScore < 0 ||
        dto.settings.passingScore > totalPoints))
      throw new BadRequestException('Điểm đạt phải nằm trong thang điểm Exam');
    await this.validateExamQuestions(dto.questions, teacherId, dto.subjectId, trustedItems);
    return assignment;
  }

  private validateExamSettings(settings: CreateExamDto['settings'], publishing: boolean) {
    const startsAt = Date.parse(settings.startsAt);
    const endsAt = Date.parse(settings.endsAt);
    if (!Number.isFinite(startsAt) || !Number.isFinite(endsAt)) {
      throw new BadRequestException('Thời gian mở hoặc đóng bài không hợp lệ');
    }
    if (startsAt >= endsAt) {
      throw new BadRequestException('Thời gian bắt đầu phải trước thời gian kết thúc');
    }
    if (!Number.isFinite(settings.durationMinutes) || settings.durationMinutes <= 0) {
      throw new BadRequestException('Thời lượng làm bài phải lớn hơn 0');
    }
    if (!Number.isFinite(settings.attemptsAllowed) || settings.attemptsAllowed <= 0) {
      throw new BadRequestException('Số lần làm bài phải lớn hơn 0');
    }
    const examVersionCount = settings.examVersionCount ?? 1;
    if (
      !Number.isInteger(examVersionCount) ||
      examVersionCount < 1 ||
      examVersionCount > MAX_EXAM_VERSIONS
    ) {
      throw new BadRequestException(`Số lượng mã đề phải từ 1 đến ${MAX_EXAM_VERSIONS}`);
    }
    if (publishing && endsAt <= Date.now()) {
      throw new BadRequestException('Không thể công bố bài kiểm tra đã hết thời gian mở');
    }
  }

  private normalizeSettings(settings: CreateExamDto['settings']): CreateExamDto['settings'] {
    const examVersionCount = settings.examVersionCount ?? 1;
    return {
      ...settings,
      startsAt: new Date(settings.startsAt).toISOString(),
      endsAt: new Date(settings.endsAt).toISOString(),
      examVersionCount,
      shuffleQuestions: examVersionCount > 1 ? true : settings.shuffleQuestions,
      shuffleAnswers: examVersionCount > 1 ? true : settings.shuffleAnswers,
    };
  }

  private async validateExamQuestions(
    items: { questionId: string }[],
    teacherId: string,
    subjectId: string,
    trustedItems: JsonObject[] = [],
  ) {
    const ids = items.map((item) => item.questionId);
    if (new Set(ids).size !== ids.length)
      throw new BadRequestException('Không được chọn trùng câu hỏi');
    const questions = await this.prisma.question.findMany({
      where: { id: { in: ids }, teacherId, ...QUESTION_NOT_DELETED },
    });
    const trustedQuestionIds = new Set(
      trustedItems
        .filter((item) => item.subjectId === subjectId)
        .map((item) => String(item.questionId)),
    );
    if (
      questions.length !== ids.length ||
      questions.some(
        (question) =>
          Boolean(question.subjectId) &&
          question.subjectId !== subjectId &&
          !trustedQuestionIds.has(question.id),
      )
    ) {
      throw new BadRequestException(
        'Câu hỏi phải tồn tại, thuộc giáo viên, chưa gắn môn hoặc đúng môn đã chọn',
      );
    }
    for (const question of questions) {
      this.validateQuestionDefinition({
        content: question.content,
        type: question.type,
        options: asArray<QuestionOptionDto>(question.options),
        correctOptionIds: asArray<string>(question.correctOptionIds),
        defaultPoints: question.defaultPoints,
      });
    }
  }

  private validateQuestionDefinition(input: {
    content: string;
    type: QuestionType;
    options: QuestionOptionDto[];
    correctOptionIds: string[];
    defaultPoints: number;
  }) {
    if (!input.content.trim())
      throw new BadRequestException('Nội dung câu hỏi không được để trống');
    if (!Number.isFinite(input.defaultPoints) || input.defaultPoints < 0) {
      throw new BadRequestException('Điểm câu hỏi không hợp lệ');
    }
    if (input.type === QuestionType.FILL_BLANK) {
      throw new BadRequestException(
        'Câu điền vào chỗ trống hiện chỉ được hỗ trợ trong Study Coach',
      );
    }
    if (input.type === QuestionType.ESSAY) return;
    if (input.options.length < 2) {
      throw new BadRequestException('Câu hỏi trắc nghiệm phải có ít nhất hai đáp án');
    }
    const optionIds = input.options.map((option) => option.id);
    if (
      new Set(optionIds).size !== optionIds.length ||
      input.options.some((option) => !option.text.trim())
    ) {
      throw new BadRequestException('Danh sách đáp án không hợp lệ hoặc bị trùng');
    }
    if (
      !input.correctOptionIds.length ||
      input.correctOptionIds.some((id) => !optionIds.includes(id))
    ) {
      throw new BadRequestException('Đáp án đúng không thuộc danh sách đáp án');
    }
    if (
      (input.type === QuestionType.SINGLE_CHOICE || input.type === QuestionType.TRUE_FALSE) &&
      input.correctOptionIds.length !== 1
    ) {
      throw new BadRequestException('Loại câu hỏi này chỉ được có một đáp án đúng');
    }
  }

  private validateStudentAnswer(
    dto: SaveAnswerDto,
    question: { type: QuestionType; options: Prisma.JsonValue | QuestionOptionDto[] },
  ) {
    if (new Set(dto.selectedOptionIds).size !== dto.selectedOptionIds.length) {
      throw new BadRequestException('Danh sách đáp án được chọn không được trùng lặp');
    }
    if (question.type === QuestionType.ESSAY) {
      if (dto.selectedOptionIds.length > 0) {
        throw new BadRequestException('Câu hỏi tự luận không nhận đáp án lựa chọn');
      }
      return;
    }
    if (question.type === QuestionType.FILL_BLANK) {
      throw new BadRequestException(
        'Câu điền vào chỗ trống hiện chỉ được hỗ trợ trong Study Coach',
      );
    }

    const optionIds = new Set(
      asArray<QuestionOptionDto>(question.options as Prisma.JsonValue).map((option) => option.id),
    );
    if (dto.selectedOptionIds.some((optionId) => !optionIds.has(optionId))) {
      throw new BadRequestException('Đáp án được chọn không thuộc câu hỏi');
    }
    if (
      (question.type === QuestionType.SINGLE_CHOICE || question.type === QuestionType.TRUE_FALSE) &&
      dto.selectedOptionIds.length > 1
    ) {
      throw new BadRequestException('Câu hỏi này chỉ được chọn tối đa một đáp án');
    }
  }

  private validateStoredAnswers(
    answersValue: Prisma.JsonValue,
    examQuestionsValue: Prisma.JsonValue,
  ) {
    const questionIds = new Set(
      asArray<{ questionId: string }>(examQuestionsValue).map((item) => item.questionId),
    );
    const answers = asArray<JsonObject>(answersValue);
    const answeredQuestionIds = answers.map((answer) =>
      typeof answer.questionId === 'string' ? answer.questionId : '',
    );
    if (
      new Set(answeredQuestionIds).size !== answeredQuestionIds.length ||
      answeredQuestionIds.some((questionId) => !questionIds.has(questionId))
    ) {
      throw new BadRequestException('Bài làm chứa câu trả lời không thuộc bài kiểm tra');
    }
  }

  private requirePasswordHasher(): PasswordHasher {
    if (!this.passwordHasher) {
      throw new Error('PasswordHasher is required for protected exams');
    }
    return this.passwordHasher;
  }

  private requireStorage(): S3StorageService {
    if (!this.storage) throw new Error('S3StorageService is required for question images');
    return this.storage;
  }

  private async requireTeachingAssignment(teacherId: string, classId: string, subjectId: string) {
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const [schoolClass, subject, assignment] = await Promise.all([
      this.prisma.schoolClass.findFirst({
        where: { id: classId, isActive: true, ...notDeleted },
        select: { id: true },
      }),
      this.prisma.subject.findFirst({
        where: { id: subjectId, isActive: true, ...notDeleted },
        select: { id: true },
      }),
      this.prisma.subjectTeacherAssignment.findFirst({
        where: { teacherId, classId, subjectId, isActive: true, ...notDeleted },
        include: {
          schoolClass: { select: { id: true, code: true, name: true } },
          subject: { select: { id: true, code: true, name: true, vietnameseName: true } },
        },
      }),
    ]);
    if (!schoolClass) throw new NotFoundException('Không tìm thấy lớp học đang hoạt động');
    if (!subject) throw new NotFoundException('Không tìm thấy môn học đang hoạt động');
    if (!assignment) {
      throw new ForbiddenException('Giáo viên chưa được phân công dạy môn này tại lớp đã chọn');
    }
    return assignment;
  }

  private async touchExamTeacher(db: Prisma.TransactionClient, teacherId: string,
    exam: { classId: string; subjectId: string }) {
    const live = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const changed = await db.subjectTeacherAssignment.updateMany({ where: {
      teacherId, classId: exam.classId, subjectId: exam.subjectId, isActive: true, ...live,
      schoolClass: { isActive: true, ...live }, subject: { isActive: true, ...live },
    }, data: { updatedAt: new Date() } });
    if (changed.count !== 1) throw new ForbiddenException('Phân công giảng dạy đã thay đổi; không thể quản lý bài kiểm tra');
  }

  private async requireTeacherSubjectAccess(teacherId: string, subjectId: string) {
    const assignment = await this.prisma.subjectTeacherAssignment.findFirst({
      where: {
        teacherId,
        subjectId,
        isActive: true,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
      include: { subject: { select: { id: true, name: true, vietnameseName: true } } },
    });
    if (!assignment) {
      throw new ForbiddenException('Giáo viên chưa được phân công giảng dạy môn học này');
    }
    return assignment;
  }

  private async requireActiveSubject(subjectId: string) {
    const subject = await this.prisma.subject.findFirst({
      where: {
        id: subjectId,
        isActive: true,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
      select: { id: true, name: true, vietnameseName: true },
    });
    if (!subject) throw new NotFoundException('Không tìm thấy môn học đang hoạt động');
    return subject;
  }

  private async requireTopicForSubject(topicId: string, subjectId: string) {
    const topic = await this.prisma.topic.findFirst({
      where: { id: topicId, subjectId, isActive: true },
      select: { id: true, name: true },
    });
    if (!topic) throw new NotFoundException('Không tìm thấy chủ đề thuộc môn học đã chọn');
    return topic;
  }

  private async snapshotQuestionTopicsInExistingExams(
    questions: Prisma.QuestionGetPayload<object>[],
    teacherId: string,
  ) {
    const snapshots = new Map(
      questions.map((question) => [
        question.id,
        {
          subjectId: question.subjectId,
          subjectName: question.subjectName,
          topicId: question.topicId ?? '',
          topicName: question.topicName ?? '',
        },
      ]),
    );
    const exams = await this.prisma.exam.findMany({
      where: { teacherId, ...EXAM_NOT_DELETED },
      select: { id: true, questions: true },
    });
    await Promise.all(
      exams.map(async (exam) => {
        let changed = false;
        const examQuestions = asArray<JsonObject>(exam.questions).map((item) => {
          const snapshot = snapshots.get(String(item.questionId));
          if (!snapshot) return item;
          const hasTopicId = Object.prototype.hasOwnProperty.call(item, 'topicId');
          const hasTopicName = Object.prototype.hasOwnProperty.call(item, 'topicName');
          const hasSubjectId = Object.prototype.hasOwnProperty.call(item, 'subjectId');
          const hasSubjectName = Object.prototype.hasOwnProperty.call(item, 'subjectName');
          if (hasTopicId && hasTopicName && hasSubjectId && hasSubjectName) return item;
          changed = true;
          return {
            ...item,
            subjectId: hasSubjectId ? item.subjectId : snapshot.subjectId,
            subjectName: hasSubjectName ? item.subjectName : snapshot.subjectName,
            topicId: hasTopicId ? item.topicId : snapshot.topicId,
            topicName: hasTopicName ? item.topicName : snapshot.topicName,
          };
        });
        if (!changed) return;
        await this.prisma.exam.update({
          where: { id: exam.id },
          data: { questions: examQuestions as Prisma.InputJsonValue },
        });
      }),
    );
  }

  private async snapshotExamQuestions(
    items: Array<{ questionId: string; points: number; order: number }>,
    teacherId: string,
    subjectId: string,
    subjectName: string,
    preservedItems: JsonObject[] = [],
  ) {
    const preservedById = new Map(preservedItems.map((item) => [String(item.questionId), item]));
    const questions = await this.prisma.question.findMany({
      where: {
        id: { in: items.map((item) => item.questionId) },
        teacherId,
        ...QUESTION_NOT_DELETED,
      },
      select: {
        id: true,
        subjectId: true,
        subjectName: true,
        topicId: true,
        topicName: true,
        content: true,
        type: true,
        options: true,
        correctOptionIds: true,
        explanation: true,
        imageKey: true,
        imageMimeType: true,
        imageEnabled: true,
      },
    });
    const questionsById = new Map(questions.map((question) => [question.id, question]));
    return items.map((item) => {
      const preserved = preservedById.get(item.questionId);
      const question = questionsById.get(item.questionId);
      const hasPreservedTopicId =
        preserved && Object.prototype.hasOwnProperty.call(preserved, 'topicId');
      const hasPreservedTopicName =
        preserved && Object.prototype.hasOwnProperty.call(preserved, 'topicName');
      const preservedTopicId =
        preserved && typeof preserved.topicId === 'string' ? preserved.topicId : '';
      const preservedTopicName =
        preserved && typeof preserved.topicName === 'string' ? preserved.topicName : '';
      const hasPreservedSubjectId =
        preserved && Object.prototype.hasOwnProperty.call(preserved, 'subjectId');
      const hasPreservedSubjectName =
        preserved && Object.prototype.hasOwnProperty.call(preserved, 'subjectName');
      const preservedSubjectId =
        preserved && typeof preserved.subjectId === 'string' ? preserved.subjectId : '';
      const preservedSubjectName =
        preserved && typeof preserved.subjectName === 'string' ? preserved.subjectName : '';
      return {
        questionId: item.questionId,
        points: roundScore(item.points),
        order: item.order,
        subjectId: hasPreservedSubjectId ? preservedSubjectId : question?.subjectId || subjectId,
        subjectName: hasPreservedSubjectName
          ? preservedSubjectName
          : question?.subjectName || subjectName,
        topicId: hasPreservedTopicId ? preservedTopicId : (question?.topicId ?? ''),
        topicName: hasPreservedTopicName ? preservedTopicName : (question?.topicName ?? ''),
        ...(question ? {
          content: question.content,
          type: question.type,
          options: asArray<QuestionOptionDto>(question.options),
          correctOptionIds: asStringArray(question.correctOptionIds),
          explanation: question.explanation,
          imageKey: question.imageKey,
          imageMimeType: question.imageMimeType,
          imageEnabled: question.imageEnabled,
        } : {
          content: preserved?.content,
          type: preserved?.type,
          options: preserved?.options,
          correctOptionIds: preserved?.correctOptionIds,
          explanation: preserved?.explanation,
          imageKey: preserved?.imageKey,
          imageMimeType: preserved?.imageMimeType,
          imageEnabled: preserved?.imageEnabled,
        }),
      };
    });
  }

  private async ensureQuestionEditable(questionId: string, teacherId: string) {
    const exams = await this.prisma.exam.findMany({
      where: { teacherId, ...EXAM_NOT_DELETED },
      select: { id: true, questions: true },
    });
    const examIds = exams
      .filter((exam) =>
        asArray<JsonObject>(exam.questions).some((item) => item.questionId === questionId),
      )
      .map((exam) => exam.id);
    if (!examIds.length) return;
    const published = await this.prisma.exam.findFirst({
      where: { id: { in: examIds }, published: true, ...EXAM_NOT_DELETED },
      select: { id: true },
    });
    if (published) throw new BadRequestException('Không thể sửa câu hỏi đã công bố trong bài kiểm tra');
    const attemptCount = await this.prisma.examAttempt.count({
      where: { examId: { in: examIds } },
    });
    if (attemptCount > 0) {
      throw new BadRequestException(
        'Không thể sửa hoặc xóa câu hỏi đã có trong bài kiểm tra có bài làm',
      );
    }
  }

  private async requireQuestion(id: string, teacherId: string) {
    const question = await this.prisma.question.findFirst({
      where: { id, teacherId, ...QUESTION_NOT_DELETED },
    });
    if (!question) throw new NotFoundException('Không tìm thấy câu hỏi');
    return question;
  }

  private async requireExam(id: string, teacherId: string) {
    const exam = await this.prisma.exam.findFirst({
      where: { id, ...ASSIGNED_EXAM_NOT_DELETED },
    });
    const assigned = this.requireAssignedExamContext(exam);
    await this.requireTeachingAssignment(teacherId, assigned.classId, assigned.subjectId);
    return assigned;
  }

  private async requireExamRecord(id: string) {
    const exam = await this.prisma.exam.findFirst({ where: { id, ...ASSIGNED_EXAM_NOT_DELETED } });
    return this.requireAssignedExamContext(exam);
  }

  private requireAssignedExamContext(
    exam: Prisma.ExamGetPayload<object> | null,
  ): AssignedExamRecord {
    if (!exam || !isAssignedExamRecord(exam))
      throw new NotFoundException('Không tìm thấy bài kiểm tra');
    return exam;
  }

  async grantExamException(id: string, studentId: string, teacherId: string, dto: ExamExceptionDto) {
    const exam = await this.requireExam(id, teacherId);
    if (exam.makeupOfExamId && !asStringArray(asObject(exam.makeupContext ?? null).studentIds).includes(studentId))
      throw new ForbiddenException('Học sinh không thuộc danh sách thi bù được duyệt');
    if (asArray<JsonObject>(exam.questions).some((q) => q.faultPolicy || q.questionResolution))
      throw new ConflictException('Đề đã xử lý câu hỏi lỗi; hãy tạo đề thi bù riêng');
    if (!exam.published || exam.archivedAt || exam.status === 'ARCHIVED' || exam.courseOfferingId)
      throw new ConflictException('Ngoại lệ chỉ áp dụng Exam đang dùng, chưa lưu trữ và chưa cutover Course');
    const startsAt = requiredInstant(dto.startsAt), endsAt = requiredInstant(dto.endsAt);
    if (dto.reason.trim().length < 3 || startsAt >= endsAt || endsAt.getTime() <= Date.now() ||
      !Number.isInteger(dto.durationMinutes) || dto.durationMinutes < 1 || dto.durationMinutes > 1440 ||
      !Number.isInteger(dto.attemptsAllowed) || dto.attemptsAllowed < 1 || dto.attemptsAllowed > 1000)
      throw new BadRequestException('Lịch riêng, số lượt hoặc lý do không hợp lệ');
    const base = asObject(exam.settings);
    const kind = dto.kind ?? 'EXTENSION';
    const release = base.answerReleasePolicy ?? (base.showCorrectAnswers === true ? 'AFTER_EXAM_END' : 'NEVER');
    if (!['EXTENSION', 'MAKEUP', 'LATE_ENROLLMENT'].includes(kind)) throw new BadRequestException('Loại ngoại lệ không hợp lệ');
    if (release !== 'NEVER' || exam.resultStatus === 'PUBLISHED')
      throw new ConflictException('Đề có chính sách mở đáp án: hãy tạo đề thi bù riêng, không dùng lại đề cũ');
    try { return await this.attemptTransaction(async (tx) => {
      await this.touchExamTeacher(tx, teacherId, exam);
      await requireWritableExamTerm(tx, exam.termId, true);
      const term = await tx.term.findUniqueOrThrow({ where: { id: exam.termId! } });
      if (calendarDay(startsAt) < calendarDay(term.startsAt) || calendarDay(endsAt) > calendarDay(new Date(exclusiveEnd(term).getTime() - 1)))
        throw new ConflictException('Lịch riêng phải nằm trong học kỳ đã xác nhận');
      const enrollment = await tx.classStudentEnrollment.findFirst({ where: {
        classId: exam.classId, studentId, isActive: true, ...ENROLLMENT_NOT_DELETED,
        student: { role: 'STUDENT', status: 'ACTIVE', deletedAt: null },
      } });
      if (!enrollment) throw new NotFoundException('Học sinh không còn thuộc lớp đang học');
      if (await tx.examAttempt.count({ where: { examId: id, studentId, status: 'IN_PROGRESS' } }))
        throw new ConflictException('Không đổi lịch cá nhân trong khi học sinh đang làm; xử lý lượt cũ trước');
      const previous = await tx.examRecipient.findUnique({ where: { examId_studentId: { examId: id, studentId } } });
      if ((previous?.revision ?? 0) !== dto.revision) throw new ConflictException('Lịch riêng vừa thay đổi; tải lại');
      const old = effectiveExam(exam, previous?.learningOverride);
      const oldSettings = exceptionObject(old.settings);
      if (kind === 'EXTENSION' && (endsAt.getTime() < Date.parse(String(oldSettings.endsAt)) ||
        startsAt.getTime() > Date.parse(String(oldSettings.startsAt)) ||
        dto.durationMinutes < Number(oldSettings.durationMinutes) || dto.attemptsAllowed < Number(oldSettings.attemptsAllowed)))
        throw new ConflictException('Gia hạn không được giảm thời gian hoặc số lượt đã cấp');
      const attempts = await tx.examAttempt.count({ where: { examId: id, studentId } });
      if (dto.attemptsAllowed <= attempts) throw new ConflictException('Cần cấp tổng số lượt lớn hơn số lượt đã dùng');
      const locked = await tx.exam.updateMany({ where: { id, updatedAt: exam.updatedAt, published: true, archivedAt: null, ...ASSIGNED_EXAM_NOT_DELETED },
        data: { updatedAt: new Date(Math.max(Date.now(), exam.updatedAt.getTime() + 1)) } });
      const membership = await tx.classStudentEnrollment.updateMany({ where: { id: enrollment.id, isActive: true, ...ENROLLMENT_NOT_DELETED },
        data: { updatedAt: new Date() } });
      if (locked.count !== 1 || membership.count !== 1) throw new ConflictException('Bài kiểm tra hoặc quyền vừa thay đổi');
      const learningOverride = { startsAt: startsAt.toISOString(), endsAt: endsAt.toISOString(), durationMinutes: dto.durationMinutes,
        attemptsAllowed: dto.attemptsAllowed, kind, reason: dto.reason.trim(), grantedBy: teacherId, grantedAt: new Date().toISOString() };
      const recipient = previous ? await tx.examRecipient.update({ where: { id: previous.id },
        data: { learningOverride, enrollmentId: enrollment.id, revision: { increment: 1 } } }) : await tx.examRecipient.create({ data: {
        examId: id, studentId, enrollmentId: enrollment.id, learningOverride,
      } });
      await tx.gradeRecordAudit.create({ data: { examId: id, studentId, actorId: teacherId, sourceType: 'EXAM',
        action: previous ? `EXAM_${kind}` : 'EXAM_LATE_ENROLLMENT_ASSIGNED', reason: dto.reason.trim(),
        before: { learningOverride: previous?.learningOverride ?? null }, after: { learningOverride } } });
      return recipient;
    }); } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && ['P2034', 'P2002'].includes(error.code))
        throw new ConflictException('Lịch, lượt làm bài hoặc quyền vừa thay đổi; tải lại trước khi cập nhật');
      throw error;
    }
  }

  async examExceptions(id: string, teacherId: string) {
    await this.requireExam(id, teacherId);
    return this.prisma.examRecipient.findMany({ where: { examId: id },
      select: { studentId: true, revision: true, learningOverride: true } });
  }

  private async requireStudentEnrollment(studentId: string, classId: string) {
    const enrollment = await this.prisma.classStudentEnrollment.findFirst({
      where: { studentId, classId, isActive: true, ...ENROLLMENT_NOT_DELETED },
      select: { id: true },
    });
    if (!enrollment) {
      throw new ForbiddenException('Học sinh không thuộc lớp được giao bài kiểm tra');
    }
    return enrollment;
  }

  private async requireExamAudience(studentId: string, exam: AssignedExamRecord, db: Prisma.TransactionClient = this.prisma) {
    const recipient = await db.examRecipient.findUnique({
      where: { examId_studentId: { examId: exam.id, studentId } },
    });
    if (exam.audienceProvenance !== 'SNAPSHOT' && !recipient?.learningOverride)
      return db.classStudentEnrollment.findFirst({ where: { studentId, classId: exam.classId, isActive: true,
        ...ENROLLMENT_NOT_DELETED } }).then((row) => {
        if (!row) throw new ForbiddenException('Học sinh không thuộc lớp được giao bài kiểm tra');
        return row;
      });
    if (!recipient) throw new ForbiddenException('Học sinh không thuộc danh sách được giao bài kiểm tra');
    const assignedAt = recipient.learningOverride ? exceptionObject(recipient.learningOverride).grantedAt : null;
    const membership = await db.classStudentEnrollment.findFirst({ where: {
      studentId, classId: exam.classId, isActive: true, ...ENROLLMENT_NOT_DELETED,
      ...(recipient.enrollmentId ? { id: recipient.enrollmentId } : {}),
      joinedAt: { lte: typeof assignedAt === 'string' ? requiredInstant(assignedAt) : recipient.assignedAt },
    } });
    if (!membership) throw new ForbiddenException('Đã rời lớp hoặc ghi danh lại; cần được giao bổ sung để mở lượt mới');
    return recipient;
  }

  private async continuationTermOpen(termId: string | null) {
    try { await requireWritableExamTerm(this.prisma, termId); return true; }
    catch (error) { if (error instanceof ConflictException) return false; throw error; }
  }

  private async attemptTransaction<T>(work: (tx: Prisma.TransactionClient) => Promise<T>) {
    try { return await this.prisma.$transaction(work); }
    catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2034')
        throw new ConflictException('Quyền học, học kỳ hoặc bài làm vừa thay đổi; vui lòng tải lại');
      throw error;
    }
  }

  private async requireAttemptContinuation(db: Prisma.TransactionClient, attempt: ExamAttemptRecord,
    exam: AssignedExamRecord, touch = false) {
    if (exam.courseOfferingId || exam.archivedAt || exam.status === 'ARCHIVED' || exam.deletedAt)
      throw new ConflictException('Nguồn đã lưu trữ/xóa; cần rà soát lượt chưa hoàn tất');
    await requireWritableExamTerm(db, exam.termId, touch);
    const proof = hasExamContinuationProof(attempt);
    if (!proof) {
      // Legacy rows without server-issued expiry/snapshot never gain a new
      // post-withdrawal exception based on today's roster or source questions.
      if (!await currentExamLearning(db, exam, attempt.studentId, new Date(), touch))
        throw new ForbiddenException('Lượt cũ thiếu bằng chứng để tiếp tục sau khi mất quyền học; cần rà soát');
      await this.requireExamAudience(attempt.studentId, exam, db);
    }
  }

  private async requireStudentAttempt(id: string, studentId: string) {
    const attempt = await this.prisma.examAttempt.findUnique({ where: { id } });
    if (!attempt) throw new NotFoundException('Không tìm thấy bài làm');
    if (attempt.studentId !== studentId) {
      throw new ForbiddenException('Bạn không có quyền thay đổi bài làm này');
    }
    return attempt;
  }

  private async notifyExamChange(
    exam: Pick<
      AssignedExamRecord,
      'id' | 'title' | 'classId' | 'subjectId' | 'subjectName' | 'settings'
    > & { makeupOfExamId?: string | null },
    teacherId: string,
    action: 'PUBLISHED' | 'UPDATED' | 'REMOVED' | 'CANCELLED',
  ): Promise<void> {
    // Existing notification helper targets the whole class. A restricted makeup
    // paper is discovered by its recipients through Exam/Calendar, not broadcast.
    if (!this.engagementService || exam.makeupOfExamId) return;
    const settings = asObject(exam.settings);
    const startsAt = typeof settings.startsAt === 'string' ? new Date(settings.startsAt) : null;
    const schedule =
      startsAt && Number.isFinite(startsAt.getTime())
        ? new Intl.DateTimeFormat('vi-VN', {
            dateStyle: 'medium',
            timeStyle: 'short',
          }).format(startsAt)
        : 'thời gian sẽ được cập nhật sau';
    const content = {
      PUBLISHED: {
        title: `Bài kiểm tra mới: ${exam.title}`,
        message: `Giáo viên đã công bố bài kiểm tra môn ${exam.subjectName}, bắt đầu lúc ${schedule}.`,
      },
      UPDATED: {
        title: `Bài kiểm tra đã cập nhật: ${exam.title}`,
        message: `Nội dung hoặc lịch bài kiểm tra môn ${exam.subjectName} vừa thay đổi. Thời gian hiện tại: ${schedule}.`,
      },
      REMOVED: {
        title: `Thay đổi lớp của bài kiểm tra: ${exam.title}`,
        message: `Bài kiểm tra môn ${exam.subjectName} không còn áp dụng cho lớp này.`,
      },
      CANCELLED: {
        title: `Bài kiểm tra đã hủy: ${exam.title}`,
        message: `Giáo viên đã hủy bài kiểm tra môn ${exam.subjectName}.`,
      },
    }[action];
    try {
      await this.engagementService.sendAutomaticClassNotification(
        teacherId,
        exam.classId,
        exam.subjectId,
        content.title,
        content.message,
        {
          examId: exam.id,
          studentActionUrl:
            action === 'PUBLISHED' || action === 'UPDATED'
              ? `/student/exams/${exam.id}`
              : undefined,
        },
      );
    } catch (error) {
      this.logger.warn(
        `Exam change saved but automatic notification failed: ${error instanceof Error ? error.message : 'unknown error'}`,
      );
    }
  }

  private hasExamNotificationChange(
    previous: Prisma.ExamGetPayload<object>,
    next: Prisma.ExamGetPayload<object>,
  ): boolean {
    return (
      previous.title !== next.title ||
      previous.subjectId !== next.subjectId ||
      previous.classId !== next.classId ||
      previous.topicName !== next.topicName ||
      previous.description !== next.description ||
      previous.totalPoints !== next.totalPoints ||
      previous.requiresAccessCode !== next.requiresAccessCode ||
      previous.accessCodeHash !== next.accessCodeHash ||
      JSON.stringify(previous.questions) !== JSON.stringify(next.questions) ||
      JSON.stringify(previous.settings) !== JSON.stringify(next.settings)
    );
  }

  private serializeQuestion(question: Prisma.QuestionGetPayload<object>) {
    return {
      ...question,
      disabled: question.disabled ?? false,
      topicId: question.topicId ?? '',
      options: asArray(question.options),
      correctOptionIds: asArray<string>(question.correctOptionIds),
    };
  }

  private serializeExam(exam: Prisma.ExamGetPayload<object>, extra: ExamResponseExtra = {}, studentView = false) {
    const { accessCodeHash: _accessCodeHash, makeupContext, ...safeExam } = exam;
    return {
      ...safeExam,
      ...(!studentView ? { makeupContext } : {}),
      ...extra,
      ...(studentView && extra.historyOnly ? { description: '', topicName: '' } : {}),
      status: exam.archivedAt ? ExamStatus.ARCHIVED : this.calculateStatus(exam.settings, exam.published),
      totalPoints: roundScore(exam.totalPoints),
      questions: (studentView && extra.historyOnly ? [] : asArray<JsonObject>(exam.questions)).map((question) => {
        const safe = { ...question };
        if (studentView) {
          delete safe.correctOptionIds;
          delete safe.explanation;
          delete safe.content;
          delete safe.type;
          delete safe.options;
          delete safe.imageKey;
          delete safe.imageMimeType;
          delete safe.imageEnabled;
        }
        return typeof safe.points === 'number' ? { ...safe, points: roundScore(safe.points) } : safe;
      }),
      settings: this.normalizeStoredExamSettings(asObject(exam.settings)),
    };
  }

  private normalizeStoredExamSettings(settings: JsonObject): JsonObject {
    const examVersionCount = this.getExamVersionCount(settings);
    return {
      ...settings,
      examVersionCount,
      shuffleQuestions: examVersionCount > 1 || settings.shuffleQuestions === true,
      shuffleAnswers: examVersionCount > 1 || settings.shuffleAnswers === true,
    };
  }

  private getExamVersionCount(settings: JsonObject): number {
    const value = Number(settings.examVersionCount ?? 1);
    return Number.isInteger(value) && value >= 1 && value <= MAX_EXAM_VERSIONS ? value : 1;
  }

  private getExamVersionNumber(
    examId: string,
    studentId: string,
    examVersionCount: number,
  ): number {
    if (examVersionCount <= 1) return 1;
    const value = createHash('sha256')
      .update(`${examId}:${studentId}:exam-version`)
      .digest()
      .readUInt32BE(0);
    return (value % examVersionCount) + 1;
  }

  private getStudentExamState(
    exam: Prisma.ExamGetPayload<object>,
    attempts: StudentExamAttempt[],
  ): ExamResponseExtra {
    const settings = asObject(exam.settings);
    const startsAt = Date.parse(typeof settings.startsAt === 'string' ? settings.startsAt : '');
    const endsAt = Date.parse(typeof settings.endsAt === 'string' ? settings.endsAt : '');
    const attemptsAllowed = Math.max(1, Number(settings.attemptsAllowed ?? 1));
    const now = Date.now();
    const orderedAttempts = [...attempts].sort(
      (left, right) => right.startedAt.getTime() - left.startedAt.getTime(),
    );
    const activeAttempt = orderedAttempts.find(
      (attempt) =>
        attempt.status === AttemptStatus.IN_PROGRESS &&
        now < this.getAttemptExpiration(attempt, settings).getTime(),
    );
    const latestAttempt = activeAttempt ?? orderedAttempts[0];
    const attemptsRemaining = Math.max(0, attemptsAllowed - orderedAttempts.length);
    const canStart =
      Number.isFinite(startsAt) &&
      Number.isFinite(endsAt) &&
      now >= startsAt &&
      now < endsAt &&
      !activeAttempt &&
      attemptsRemaining > 0;

    let studentStatus: StudentExamStatus;
    if (activeAttempt) studentStatus = 'IN_PROGRESS';
    else if (latestAttempt) studentStatus = 'SUBMITTED';
    else if (Number.isFinite(startsAt) && now < startsAt) studentStatus = 'UPCOMING';
    else if (Number.isFinite(endsAt) && now >= endsAt) studentStatus = 'ENDED';
    else studentStatus = 'AVAILABLE';

    return {
      studentStatus,
      currentAttempt: latestAttempt
        ? {
            id: latestAttempt.id,
            status: activeAttempt ? AttemptStatus.IN_PROGRESS : AttemptStatus.SUBMITTED,
            startedAt: latestAttempt.startedAt,
            expiresAt: this.getAttemptExpiration(latestAttempt, settings),
            submittedAt: latestAttempt.submittedAt,
          }
        : null,
      attemptsUsed: orderedAttempts.length,
      hasFinalizedAttempt: orderedAttempts.some((attempt) => attempt.gradingStatus === ExamAttemptGradingStatus.FINALIZED),
      attemptsRemaining,
      canStart,
    };
  }

  private serializeAttempt(attempt: ExamAttemptRecord, calculatedExpiration?: Date) {
    const { questionSnapshot: _questionSnapshot, manualGrades: _manualGrades, ...safeAttempt } = attempt;
    return {
      ...safeAttempt,
      score: attempt.score === null ? null : roundScore(attempt.score),
      expiresAt: attempt.expiresAt ?? calculatedExpiration ?? null,
      answers: asArray(attempt.answers),
    };
  }

  private getAttemptExpiration(
    attempt: Pick<ExamAttemptRecord, 'startedAt' | 'expiresAt'>,
    settings: JsonObject,
  ) {
    if (attempt.expiresAt) return attempt.expiresAt;
    const endsAt = Date.parse(typeof settings.endsAt === 'string' ? settings.endsAt : '');
    const durationMinutes = Number(settings.durationMinutes);
    const durationEnd = attempt.startedAt.getTime() + durationMinutes * 60_000;
    if (!Number.isFinite(endsAt) || !Number.isFinite(durationEnd)) {
      throw new BadRequestException('Cấu hình thời gian bài làm không hợp lệ');
    }
    return new Date(Math.min(durationEnd, endsAt));
  }

  private calculateStatus(settings: Prisma.JsonValue, published: boolean): ExamStatus {
    if (!published) return ExamStatus.DRAFT;
    const config = asObject(settings);
    const now = Date.now();
    const startsAt = Date.parse(typeof config.startsAt === 'string' ? config.startsAt : '');
    const endsAt = Date.parse(typeof config.endsAt === 'string' ? config.endsAt : '');
    if (Number.isFinite(endsAt) && now >= endsAt) return ExamStatus.ENDED;
    if (Number.isFinite(startsAt) && now < startsAt) return ExamStatus.SCHEDULED;
    return ExamStatus.ONGOING;
  }
}
