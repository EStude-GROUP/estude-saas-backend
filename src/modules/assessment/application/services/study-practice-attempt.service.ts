import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Injectable,
  NotFoundException,
  Optional,
} from '@nestjs/common';
import { Prisma, QuestionType } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { isAssignedExamRecord, AssignedExamRecord } from '../../domain/assigned-exam';
import {
  EVIDENCE_GRADING_VERSION,
  jsonObject,
  objectIdFor,
  objectiveIdentity,
  readExamEvidenceSnapshot,
  readEvidenceSnapshot,
  strings,
  summarizeEvidence,
  isCorrect,
} from '../../domain/learning-evidence';
import { buildPracticeFeedback } from './learning-profile';
import { StudyEvidenceService } from './study-evidence.service';
import { LearningPlanService } from './learning-plan.service';

type SetRecord = Prisma.StudyPracticeSetGetPayload<object>;
type AttemptRecord = Prisma.StudyPracticeAttemptGetPayload<object>;
const json = (value: unknown): Prisma.InputJsonValue =>
  JSON.parse(JSON.stringify(value)) as Prisma.InputJsonValue;

@Injectable()
export class StudyPracticeAttemptService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly evidence: StudyEvidenceService,
    @Optional() private readonly plans?: LearningPlanService,
  ) {}

  private async context(set: SetRecord, studentId: string) {
    if (set.studentId !== studentId)
      throw new ForbiddenException('Bạn không có quyền truy cập bộ ôn tập này');
    const analysis = await this.prisma.studyAnalysis.findUnique({ where: { id: set.analysisId } });
    const exam = analysis?.examId
      ? await this.prisma.exam.findUnique({ where: { id: analysis.examId } })
      : null;
    if (
      !analysis ||
      analysis.studentId !== studentId ||
      !exam ||
      !isAssignedExamRecord(exam) ||
      exam.deletedAt ||
      !exam.published
    )
      throw new NotFoundException('Không tìm thấy bài kiểm tra của bộ ôn tập');
    const enrollment = await this.prisma.classStudentEnrollment.findFirst({
      where: {
        classId: exam.classId,
        studentId,
        isActive: true,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
    });
    if (!enrollment) throw new ForbiddenException('Bạn không còn thuộc lớp được giao bài');
    if (analysis.scopeType === 'DOCUMENT' && jsonObject(analysis.report).kind === 'MATERIAL_PLAN') {
      const tasks = await this.prisma.learningTask.findMany({
        where: { practiceSetId: set.id, status: 'ASSIGNED' },
      });
      const plans = await Promise.all(tasks.map((task) => this.prisma.learningPlan.findUnique({
        where: { id: task.planId },
      })));
      if (!plans.some((plan) => plan?.studentId === studentId && !['DRAFT', 'CANCELLED'].includes(plan.status)))
        throw new NotFoundException('Bài luyện chưa được giao cho học sinh');
    }
    return exam;
  }

  private async load(practiceSetId: string, studentId: string) {
    const set = await this.prisma.studyPracticeSet.findUnique({ where: { id: practiceSetId } });
    if (!set) throw new NotFoundException('Không tìm thấy bộ câu hỏi ôn tập');
    return { set, exam: await this.context(set, studentId) };
  }

  private async requireMaterialReading(set: SetRecord, studentId: string) {
    const analysis = await this.prisma.studyAnalysis.findUnique({ where: { id: set.analysisId } });
    if (analysis?.scopeType !== 'DOCUMENT' || jsonObject(analysis.report).kind !== 'MATERIAL_PLAN') return;
    const practiceTasks = await this.prisma.learningTask.findMany({
      where: { practiceSetId: set.id, status: 'ASSIGNED' },
    });
    for (const practiceTask of practiceTasks) {
      const plan = await this.prisma.learningPlan.findUnique({ where: { id: practiceTask.planId } });
      if (!plan || plan.studentId !== studentId || !['ASSIGNED', 'IN_PROGRESS', 'COMPLETED'].includes(plan.status))
        continue;
      const readingTask = await this.prisma.learningTask.findFirst({
        where: { planId: plan.id, kind: 'MATERIAL', status: 'ASSIGNED' },
      });
      const progress = readingTask ? await this.prisma.taskProgress.findUnique({
        where: { taskId: readingTask.id },
      }) : null;
      if (progress?.studentId === studentId && progress.status === 'COMPLETED') return;
    }
    throw new BadRequestException('Cần hoàn thành bước đọc tài liệu trong lộ trình trước khi làm bài luyện');
  }

  private snapshot(set: SetRecord, exam: AssignedExamRecord) {
    const raw = Array.isArray(set.questions) ? set.questions : [];
    const normalized = raw.map((item, i) => {
      const q = jsonObject(item);
      const objective = objectiveIdentity(exam, {
        questionId: String(q.id),
        topicId: typeof q.topicId === 'string' ? q.topicId : null,
        topicName: typeof q.topicName === 'string' ? q.topicName : '',
      });
      return {
        ...q,
        questionId: q.id,
        objectiveId: typeof q.objectiveId === 'string' ? q.objectiveId : objective.id,
        type: 'SINGLE_CHOICE',
        difficulty: typeof q.difficulty === 'string' ? q.difficulty : 'UNKNOWN',
        points: 1,
        order: i + 1,
      };
    });
    const questions = readEvidenceSnapshot(normalized);
    if (!questions.length) throw new BadRequestException('Bộ ôn tập chưa có snapshot hợp lệ');
    return questions;
  }

  private async wrongQuestionSnapshot(set: SetRecord, exam: AssignedExamRecord) {
    const analysis = await this.prisma.studyAnalysis.findUnique({
      where: { id: set.analysisId },
      select: { attemptId: true },
    });
    const sourceAttempt = analysis?.attemptId
      ? await this.prisma.examAttempt.findUnique({ where: { id: analysis.attemptId } })
      : null;
    if (!sourceAttempt)
      throw new NotFoundException('Không tìm thấy bài làm gốc để lấy lại câu sai');

    const questions = readEvidenceSnapshot(
      readExamEvidenceSnapshot(exam, sourceAttempt.questionSnapshot).questions,
    );
    const answers = (Array.isArray(sourceAttempt.answers) ? sourceAttempt.answers : []).map(
      (item) => {
        const answer = jsonObject(item);
        return {
          questionId: String(answer.questionId),
          selectedOptionIds: strings(answer.selectedOptionIds),
        };
      },
    );
    const wrongQuestions = questions
      .filter(
        (question) =>
          (question.type === QuestionType.SINGLE_CHOICE ||
            question.type === QuestionType.MULTIPLE_CHOICE ||
            question.type === QuestionType.TRUE_FALSE) &&
          !isCorrect(
            question,
            answers.find((answer) => answer.questionId === question.questionId),
          ),
      )
      .map((question, index) => ({
        ...question,
        order: index + 1,
        sourceType: question.sourceType ?? 'SOURCE_UNAVAILABLE',
      }));
    if (!wrongQuestions.length)
      throw new BadRequestException('Bài kiểm tra không có câu sai phù hợp để tạo bài luyện');
    return wrongQuestions;
  }

  private async transaction<T>(
    operation: (db: Prisma.TransactionClient) => Promise<T>,
  ): Promise<T> {
    // MongoDB write conflicts are retried; deterministic ids and unique attempt numbers prevent duplicates.
    for (let attempt = 0; ; attempt++) {
      try {
        return await this.prisma.$transaction(operation, { maxWait: 5_000, timeout: 30_000 });
      } catch (error) {
        if (
          attempt < 2 &&
          error instanceof Prisma.PrismaClientKnownRequestError &&
          ['P2034', 'P2002'].includes(error.code)
        )
          continue;
        throw error;
      }
    }
  }

  private async ensure(set: SetRecord, exam: AssignedExamRecord) {
    return this.transaction(async (db) => {
      const currentSet = await db.studyPracticeSet.findUniqueOrThrow({ where: { id: set.id } });
      if (currentSet.activeAttemptId) {
        const current = await db.studyPracticeAttempt.findUniqueOrThrow({
          where: { id: currentSet.activeAttemptId },
        });
        if (current.studentId !== set.studentId || current.practiceSetId !== set.id)
          throw new ConflictException('Liên kết lượt ôn tập không hợp lệ');
        return current;
      }
      const questions = this.snapshot(currentSet, exam);
      // Existing sets have no storageVersion. Preserve exactly their remaining result as legacy attempt 1.
      const legacy = currentSet.attemptStorageVersion !== 1;
      const current = await db.studyPracticeAttempt.create({
        data: {
          id: objectIdFor(['study-practice-attempt', set.id, 1]),
          practiceSetId: set.id,
          studentId: set.studentId,
          attemptNumber: 1,
          questionSnapshot: json(questions),
          snapshotVersion: objectIdFor(questions),
          gradingVersion: EVIDENCE_GRADING_VERSION,
          answers: legacy ? json(Array.isArray(currentSet.answers) ? currentSet.answers : []) : [],
          status: legacy ? currentSet.status : 'READY',
          score: legacy ? currentSet.score : null,
          correctCount: legacy ? currentSet.correctCount : null,
          submittedAt: legacy ? currentSet.submittedAt : null,
          legacy,
          assistance: legacy ? 'UNKNOWN' : 'NO_SYSTEM_HINTS',
          mode: 'UNSPECIFIED',
          practiceType: 'SOURCE_REGION',
        },
      });
      await db.studyPracticeSet.update({
        where: { id: set.id },
        data: { activeAttemptId: current.id, attemptStorageVersion: 1 },
      });
      await this.evidence.capturePractice(db, current, exam);
      return current;
    });
  }

  private async requireApprovedQuestionSet(set: SetRecord) {
    if (!this.prisma.studyAiReview) return;
    const rejected = await this.prisma.studyAiReview.findFirst({
      where: { analysisId: set.analysisId, targetKey: { startsWith: 'QUESTION:' }, decision: 'REJECTED' },
    });
    if (rejected) throw new ConflictException('Bộ câu luyện có câu đã bị giáo viên bác bỏ; cần tạo bộ câu mới');
  }

  async present(set: SetRecord) {
    const exam = await this.context(set, set.studentId);
    const current = await this.ensure(set, exam);
    return this.serialize(set, current);
  }

  // Maintenance-only entry point: preserve historical records even after the student leaves the class.
  async preserveRemainingResult(set: SetRecord, exam: AssignedExamRecord) {
    return this.ensure(set, exam);
  }

  async start(practiceSetId: string, studentId: string, attemptId: string, mode: 'EASY' | 'HARD') {
    const { set, exam } = await this.load(practiceSetId, studentId);
    await this.requireMaterialReading(set, studentId);
    const ensured = await this.ensure(set, exam);
    if (ensured.practiceType !== 'WRONG_QUESTIONS') await this.requireApprovedQuestionSet(set);
    const current = await this.transaction(async (db) => {
      const attempt = await this.active(db, set, attemptId);
      if (attempt.status === 'SUBMITTED') throw new ConflictException('Lượt ôn tập đã nộp');
      if (attempt.startedAt) {
        if (attempt.mode !== mode)
          throw new ConflictException('Không thể đổi chế độ của lượt đã bắt đầu');
        return attempt;
      }
      return db.studyPracticeAttempt.update({
        where: { id: attempt.id },
        data: {
          startedAt: new Date(),
          mode,
        },
      });
    });
    return this.serialize(set, current);
  }

  private async active(db: Prisma.TransactionClient, set: SetRecord, attemptId: string) {
    const stored = await db.studyPracticeSet.findUniqueOrThrow({ where: { id: set.id } });
    if (stored.activeAttemptId !== attemptId)
      throw new ConflictException('Lượt ôn tập đã thay đổi; tải lại trước khi tiếp tục');
    const attempt = await db.studyPracticeAttempt.findUniqueOrThrow({ where: { id: attemptId } });
    if (attempt.studentId !== set.studentId || attempt.practiceSetId !== set.id)
      throw new ForbiddenException('Lượt ôn tập không thuộc bộ câu hỏi này');
    return attempt;
  }

  async submit(
    practiceSetId: string,
    studentId: string,
    input: {
      attemptId: string;
      answers: Array<{ questionId: string; selectedOptionIds: string[] }>;
    },
  ) {
    const { set, exam } = await this.load(practiceSetId, studentId);
    const ensured = await this.ensure(set, exam);
    if (ensured.practiceType !== 'WRONG_QUESTIONS') await this.requireApprovedQuestionSet(set);
    const submitted = await this.transaction(async (db) => {
      const attempt = await this.active(db, set, input.attemptId);
      if (attempt.status === 'SUBMITTED') return attempt; // First successful submission is immutable.
      if (!attempt.startedAt)
        throw new BadRequestException('Cần bắt đầu lượt ôn tập trước khi nộp');
      const questions = readEvidenceSnapshot(attempt.questionSnapshot);
      const ids = input.answers.map((a) => a.questionId);
      if (
        new Set(ids).size !== ids.length ||
        !questions.length ||
        input.answers.some((answer) => {
          const q = questions.find((question) => question.questionId === answer.questionId);
          return (
            !q ||
            new Set(answer.selectedOptionIds).size !== answer.selectedOptionIds.length ||
            (q.type !== QuestionType.MULTIPLE_CHOICE && answer.selectedOptionIds.length > 1) ||
            answer.selectedOptionIds.some((id) => !q.options.some((o) => o.id === id))
          );
        })
      )
        throw new BadRequestException('Danh sách câu trả lời ôn tập không hợp lệ');
      const summary = summarizeEvidence(questions, input.answers);
      const now = new Date();
      const updated = await db.studyPracticeAttempt.update({
        where: { id: attempt.id },
        data: {
          answers: json(input.answers),
          status: 'SUBMITTED',
          score: summary.accuracy,
          correctCount: summary.correctCount,
          submittedAt: now,
          durationSeconds: Math.max(
            0,
            Math.floor((now.getTime() - attempt.startedAt.getTime()) / 1000),
          ),
        },
      });
      await this.evidence.capturePractice(db, updated, exam);
      await this.plans?.recordPracticeCompletion(db, practiceSetId, studentId, updated.id);
      return updated;
    });
    return this.serialize(set, submitted);
  }

  async retry(
    practiceSetId: string,
    studentId: string,
    attemptId: string,
    practiceType: 'WRONG_QUESTIONS' | 'SOURCE_REGION',
  ) {
    const { set, exam } = await this.load(practiceSetId, studentId);
    await this.ensure(set, exam);
    if (practiceType === 'SOURCE_REGION') await this.requireApprovedQuestionSet(set);
    const selectedQuestions =
      practiceType === 'WRONG_QUESTIONS'
        ? await this.wrongQuestionSnapshot(set, exam)
        : this.snapshot(set, exam);
    const current = await this.transaction(async (db) => {
      const stored = await db.studyPracticeSet.findUniqueOrThrow({ where: { id: set.id } });
      const previous = await db.studyPracticeAttempt.findUnique({ where: { id: attemptId } });
      if (!previous || previous.practiceSetId !== set.id || previous.studentId !== studentId)
        throw new ForbiddenException('Lượt ôn tập không thuộc bộ câu hỏi này');
      // A replay of retry returns the already-created next attempt, even if it has since been submitted.
      if (stored.activeAttemptId !== previous.id) {
        const next = await db.studyPracticeAttempt.findUnique({
          where: {
            practiceSetId_attemptNumber: {
              practiceSetId: set.id,
              attemptNumber: previous.attemptNumber + 1,
            },
          },
        });
        if (!next || stored.activeAttemptId !== next.id)
          throw new ConflictException('Lượt ôn tập đã thay đổi; tải lại trước khi làm lại');
        return next;
      }
      if (previous.status !== 'SUBMITTED')
        throw new BadRequestException('Chỉ tạo lượt làm lại sau khi đã nộp');
      const next = await db.studyPracticeAttempt.create({
        data: {
          id: objectIdFor(['study-practice-attempt', set.id, previous.attemptNumber + 1]),
          practiceSetId: set.id,
          studentId,
          attemptNumber: previous.attemptNumber + 1,
          questionSnapshot: json(selectedQuestions),
          snapshotVersion: objectIdFor(selectedQuestions),
          gradingVersion: EVIDENCE_GRADING_VERSION,
          answers: [],
          assistance: 'NO_SYSTEM_HINTS',
          practiceType,
        },
      });
      await db.studyPracticeSet.update({
        where: { id: set.id },
        data: { activeAttemptId: next.id },
      });
      return next;
    });
    return this.serialize(set, current);
  }

  async hint(practiceSetId: string, studentId: string, questionId: string, attemptId: string) {
    const { set, exam } = await this.load(practiceSetId, studentId);
    await this.ensure(set, exam);
    const question = await this.transaction(async (db) => {
      const attempt = await this.active(db, set, attemptId);
      if (attempt.status !== 'READY' || !attempt.startedAt || attempt.mode !== 'EASY')
        throw new BadRequestException('Gợi ý chỉ khả dụng ở lượt dễ đang thực hiện');
      const q = readEvidenceSnapshot(attempt.questionSnapshot).find(
        (item) => item.questionId === questionId,
      );
      if (!q) throw new NotFoundException('Không tìm thấy câu hỏi ôn tập');
      await db.studyPracticeAttempt.update({
        where: { id: attempt.id },
        data: {
          hintQuestionIds: [...new Set([...attempt.hintQuestionIds, questionId])],
          assistance: 'SYSTEM_HINTS_USED',
        },
      });
      return q;
    });
    return {
      questionId,
      message: `Hãy xác định khái niệm hoặc điều kiện đang được hỏi trong chủ đề ${question.topicName}. Tự trả lời trước khi nhìn lựa chọn, rồi đối chiếu từng phương án với định nghĩa và ví dụ trong tài liệu. Loại phương án vi phạm điều kiện; kiểm tra các từ “luôn”, “chỉ”, “không” trước khi chọn.`,
    };
  }

  async getAttempt(practiceSetId: string, studentId: string, attemptId: string) {
    const { set, exam } = await this.load(practiceSetId, studentId);
    await this.ensure(set, exam);
    const attempt = await this.prisma.studyPracticeAttempt.findUnique({ where: { id: attemptId } });
    if (!attempt || attempt.practiceSetId !== set.id || attempt.studentId !== studentId)
      throw new NotFoundException('Không tìm thấy lượt ôn tập');
    return this.serializeAttempt(attempt);
  }

  async getAttemptById(studentId: string, attemptId: string) {
    const attempt = await this.prisma.studyPracticeAttempt.findUnique({
      where: { id: attemptId },
    });
    if (!attempt || attempt.studentId !== studentId)
      throw new NotFoundException('Không tìm thấy lượt ôn tập');
    return this.getAttempt(attempt.practiceSetId, studentId, attemptId);
  }

  async getAttemptForTeacher(
    examId: string,
    studentId: string,
    examAttemptId: string,
    teacherId: string,
    practiceAttemptId: string,
  ) {
    await this.evidence.requireTeacherScope(examId, studentId, teacherId);
    const analysis = await this.prisma.studyAnalysis.findFirst({
      where: { attemptId: examAttemptId, examId, studentId },
      select: { id: true },
    });
    if (!analysis)
      throw new NotFoundException('Không tìm thấy phân tích của bài làm này');
    const set = await this.prisma.studyPracticeSet.findUnique({
      where: { analysisId: analysis.id },
      select: { id: true },
    });
    if (!set) throw new NotFoundException('Không tìm thấy bộ câu hỏi ôn tập');
    const attempt = await this.prisma.studyPracticeAttempt.findUnique({
      where: { id: practiceAttemptId },
    });
    if (
      !attempt ||
      attempt.practiceSetId !== set.id ||
      attempt.studentId !== studentId
    )
      throw new NotFoundException('Không tìm thấy lượt ôn tập');
    return this.serializeAttempt(attempt);
  }

  private serializeAttempt(attempt: AttemptRecord) {
    const submitted = attempt.status === 'SUBMITTED';
    const questions = readEvidenceSnapshot(attempt.questionSnapshot);
    const answers = (Array.isArray(attempt.answers) ? attempt.answers : []).map((item) => {
      const a = jsonObject(item);
      return { questionId: String(a.questionId), selectedOptionIds: strings(a.selectedOptionIds) };
    });
    return {
      id: attempt.id,
      attemptNumber: attempt.attemptNumber,
      status: attempt.status,
      score: attempt.score,
      correctCount: attempt.correctCount,
      startedAt: attempt.startedAt,
      submittedAt: attempt.submittedAt,
      durationSeconds: attempt.durationSeconds,
      snapshotVersion: attempt.snapshotVersion,
      gradingVersion: attempt.gradingVersion,
      assistance: attempt.assistance,
      mode: attempt.mode,
      practiceType:
        attempt.practiceType === 'WRONG_QUESTIONS' ? 'WRONG_QUESTIONS' : 'SOURCE_REGION',
      legacy: attempt.legacy,
      hintQuestionIds: attempt.hintQuestionIds,
      totalQuestions: questions.length,
      questions: questions.map(({ correctOptionIds, explanation, ...q }) => ({
        ...q,
        id: q.questionId,
        sourceType: this.sourceType(attempt, q.questionId),
        ...(submitted
          ? {
              correctOptionIds,
              explanation,
              selectedOptionIds:
                answers.find((a) => a.questionId === q.questionId)?.selectedOptionIds ?? [],
              correct: isCorrect(
                { ...q, correctOptionIds, explanation },
                answers.find((a) => a.questionId === q.questionId),
              ),
            }
          : {}),
      })),
      feedback:
        submitted && attempt.submittedAt
          ? buildPracticeFeedback(
              questions.map((q) => ({ ...q, id: q.questionId })),
              answers,
              attempt.submittedAt,
            )
          : [],
    };
  }

  private sourceType(attempt: AttemptRecord, questionId: string) {
    const raw = (Array.isArray(attempt.questionSnapshot) ? attempt.questionSnapshot : [])
      .map(jsonObject)
      .find((q) => q.questionId === questionId);
    return typeof raw?.sourceType === 'string' ? raw.sourceType : 'SOURCE_UNAVAILABLE';
  }

  private async serialize(set: SetRecord, current: AttemptRecord) {
    const history = await this.prisma.studyPracticeAttempt.findMany({
      where: { practiceSetId: set.id, studentId: set.studentId },
      orderBy: { attemptNumber: 'desc' },
    });
    const result = this.serializeAttempt(current);
    return {
      ...result,
      id: set.id,
      analysisId: set.analysisId,
      attemptId: current.id,
      attemptHistory: history.map((attempt) => {
        const {
          questions: _questions,
          feedback: _feedback,
          ...summary
        } = this.serializeAttempt(attempt);
        return summary;
      }),
    };
  }
}
