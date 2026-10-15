import {
  BadRequestException,
  ConflictException,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import {
  AiGenerationJobKind,
  AttemptStatus,
  ExamKind,
  LearningEventType,
  LearningMaterialPurpose,
  Prisma,
  QuestionOrigin,
  QuestionType,
  StudyCoachContentStatus,
  StudyCoachProcessingStatus,
  UserRole,
} from '@prisma/client';
import { createHash } from 'node:crypto';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../../database/prisma.service';
import {
  ListStudyCoachQuizzesDto,
  StudyCoachQuizConfigurationDto,
  SubmitStudyCoachQuizAnswerDto,
  SubmitStudyCoachQuizDto,
} from '../dto/study-coach.dto';
import {
  calculateStudyCoachQuizResult,
  normalizeFillBlankAnswer,
  ObjectiveQuestionSnapshot,
  scoreFillBlankAnswer,
  scoreObjectiveAnswer,
  STUDY_COACH_QUIZ_ALGORITHM_VERSION,
  STUDY_COACH_SCORING_VERSION,
  StudyCoachQuizAnswer,
} from '../../domain/study-coach-quiz';
import {
  ADAPTIVE_DIFFICULTY_VERSION,
  ADAPTIVE_SELECTION_VERSION,
  MASTERY_ALGORITHM_VERSION,
  MASTERY_POLICY_VERSION,
  selectAdaptiveQuestions,
} from '../../domain/study-coach-mastery';
import { STUDY_COACH_MAX_QUESTIONS } from '../../domain/study-coach-processing';
import { ConceptMasteryService } from './concept-mastery.service';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

const NOT_DELETED = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const OBJECTIVE_TYPES: QuestionType[] = [
  QuestionType.SINGLE_CHOICE,
  QuestionType.MULTIPLE_CHOICE,
  QuestionType.TRUE_FALSE,
  QuestionType.FILL_BLANK,
];
const TRANSACTION_ATTEMPTS = 8;

type DbClient = Pick<
  Prisma.TransactionClient,
  | 'exam'
  | 'examAttempt'
  | 'learningMaterial'
  | 'question'
  | 'knowledgeConcept'
  | 'knowledgeTopic'
  | 'knowledgeMap'
  | 'conceptMastery'
  | 'aiGenerationJob'
  | 'learningEvent'
  | 'user'
>;
type ExamRecord = Prisma.ExamGetPayload<object>;
type AttemptRecord = Prisma.ExamAttemptGetPayload<object>;
type QuestionRecord = Prisma.QuestionGetPayload<object>;
type JsonObject = Record<string, unknown>;

@Injectable()
export class StudyCoachQuizService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly ownership: StudyCoachOwnershipService,
    private readonly mastery: ConceptMasteryService,
  ) {}

  async list(user: AuthenticatedUser, query: ListStudyCoachQuizzesDto) {
    this.ownership.assertStudent(user);
    const exams = await this.prisma.exam.findMany({
      where: {
        kind: ExamKind.STUDY_COACH,
        ownerStudentId: user.id,
        ...(query.documentId ? { sourceMaterialId: query.documentId } : {}),
        ...NOT_DELETED,
      },
      orderBy: [{ createdAt: 'desc' }, { id: 'asc' }],
    });
    if (!exams.length) return { items: [], total: 0 };

    const materials = await this.prisma.learningMaterial.findMany({
      where: {
        id: { in: exams.flatMap((exam) => (exam.sourceMaterialId ? [exam.sourceMaterialId] : [])) },
        ownerId: user.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        processingStatus: StudyCoachProcessingStatus.COMPLETED,
        ...NOT_DELETED,
      },
      select: { id: true, originalName: true },
    });
    const materialNames = new Map(materials.map((material) => [material.id, material.originalName]));
    const validExams = exams.filter(
      (exam) => exam.sourceMaterialId && materialNames.has(exam.sourceMaterialId),
    );
    const banks = await this.loadEligibleBanks(this.prisma, validExams);
    const activeAttempts = await this.prisma.examAttempt.findMany({
      where: {
        examId: { in: validExams.map((exam) => exam.id) },
        studentId: user.id,
        status: AttemptStatus.IN_PROGRESS,
      },
      orderBy: [{ startedAt: 'desc' }, { id: 'asc' }],
    });
    const activeByExam = new Map<string, AttemptRecord>();
    for (const attempt of activeAttempts) {
      if (!activeByExam.has(attempt.examId)) activeByExam.set(attempt.examId, attempt);
    }
    const items = validExams.map((exam) => ({
      id: exam.id,
      title: exam.title,
      description: exam.description,
      subject: { id: exam.subjectId ?? '', name: exam.subjectName ?? '' },
      document: {
        id: exam.sourceMaterialId!,
        name: materialNames.get(exam.sourceMaterialId!) ?? '',
      },
      availableQuestionCount: banks.get(exam.id)?.length ?? 0,
      activeAttemptId: activeByExam.get(exam.id)?.id ?? null,
    }));
    return { items, total: items.length };
  }

  async history(user: AuthenticatedUser, query: ListStudyCoachQuizzesDto) {
    this.ownership.assertStudent(user);
    const materials = await this.prisma.learningMaterial.findMany({
      where: {
        ownerId: user.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        processingStatus: StudyCoachProcessingStatus.COMPLETED,
        ...(query.documentId ? { id: query.documentId } : {}),
        ...NOT_DELETED,
      },
      select: { id: true, originalName: true },
    });
    if (!materials.length) return { items: [], total: 0 };
    const materialNames = new Map(materials.map((material) => [material.id, material.originalName]));
    const exams = await this.prisma.exam.findMany({
      where: {
        kind: ExamKind.STUDY_COACH,
        ownerStudentId: user.id,
        sourceMaterialId: { in: materials.map((material) => material.id) },
        ...NOT_DELETED,
      },
    });
    if (!exams.length) return { items: [], total: 0 };
    const examById = new Map(exams.map((exam) => [exam.id, exam]));
    const attempts = await this.prisma.examAttempt.findMany({
      where: {
        examId: { in: exams.map((exam) => exam.id) },
        studentId: user.id,
        status: AttemptStatus.SUBMITTED,
      },
      orderBy: [{ submittedAt: 'desc' }, { id: 'desc' }],
      take: 50,
    });
    const items = attempts.flatMap((attempt) => {
      const exam = examById.get(attempt.examId);
      if (!exam?.sourceMaterialId) return [];
      const totalQuestions = attempt.questionCount ?? readQuestionSnapshot(attempt.questionSnapshot).length;
      const answers = readAnswers(attempt.answers);
      const correctCount = attempt.correctCount ?? answers.filter((answer) => answer.isCorrect).length;
      const score = attempt.score ?? correctCount;
      return [{
        attemptId: attempt.id,
        examId: attempt.examId,
        title: exam.title,
        document: {
          id: exam.sourceMaterialId,
          name: materialNames.get(exam.sourceMaterialId) ?? '',
        },
        submittedAt: attempt.submittedAt,
        totalQuestions,
        answeredCount: answers.length,
        correctCount,
        incorrectCount: Math.max(0, answers.length - correctCount),
        unansweredCount: Math.max(0, totalQuestions - answers.length),
        percentage: totalQuestions ? Math.round((score / totalQuestions) * 10_000) / 100 : 0,
        durationSeconds: attempt.durationSeconds ?? 0,
      }];
    });
    return { items, total: items.length };
  }

  async exportQuestions(user: AuthenticatedUser, examId: string) {
    const exam = await this.requireOwnedExam(this.prisma, user, examId);
    const bank = await this.loadEligibleBank(this.prisma, exam);
    const orderedIds = questionIds(exam.questions);
    const orderById = new Map(orderedIds.map((id, index) => [id, index]));
    const questions = [...bank]
      .sort((left, right) => (orderById.get(left.id) ?? 0) - (orderById.get(right.id) ?? 0))
      .slice(0, STUDY_COACH_MAX_QUESTIONS)
      .map((question, index) => this.publicQuestion(this.snapshotQuestion(question, index + 1)));
    return {
      examId: exam.id,
      title: exam.title,
      documentId: exam.sourceMaterialId,
      exportedAt: new Date(),
      questions,
    };
  }

  start(user: AuthenticatedUser, examId: string, dto: StudyCoachQuizConfigurationDto) {
    return this.withTransactionRetry(async (transaction) => {
      const exam = await this.requireOwnedExam(transaction, user, examId);
      const replay = await transaction.learningEvent.findUnique({
        where: { studentId_clientEventId: { studentId: user.id, clientEventId: dto.clientEventId } },
      });
      if (replay) {
        this.assertEvent(replay, LearningEventType.QUIZ_STARTED, { examId });
        if (!replay.attemptId) this.conflict('QUIZ_START_CONFLICT');
        const replayAttempt = await this.requireOwnedAttempt(transaction, user, replay.attemptId);
        return this.serializeAttempt(exam, replayAttempt);
      }

      const active = await transaction.examAttempt.findFirst({
        where: { examId, studentId: user.id, status: AttemptStatus.IN_PROGRESS },
        orderBy: [{ startedAt: 'desc' }, { id: 'asc' }],
      });
      if (active) return this.serializeAttempt(exam, active);

      const previousCount = await transaction.examAttempt.count({
        where: { examId, studentId: user.id },
      });
      const bank = await this.loadEligibleBank(transaction, exam);
      if (!bank.length) {
        throw new BadRequestException({
          message: 'Ngân hàng câu hỏi Study Coach chưa có câu hỏi hợp lệ.',
          errorCode: 'QUIZ_QUESTION_BANK_EMPTY',
        });
      }
      const attemptNumber = previousCount + 1;
      const attemptId = deterministicObjectId(`${examId}:${user.id}:${attemptNumber}`, 'attempt');
      const effectiveQuestionCount = Math.min(bank.length, STUDY_COACH_MAX_QUESTIONS);
      const bankConceptIds = [...new Set(bank.flatMap((question) => question.conceptIds))];
      const masteries = await transaction.conceptMastery.findMany({
        where: { studentId: user.id, conceptId: { in: bankConceptIds } },
      });
      const selection = selectAdaptiveQuestions(
        bank,
        masteries.map((mastery) => ({
          conceptId: mastery.conceptId,
          masteryScore: mastery.masteryScore,
          evidenceCount: mastery.evidenceCount,
          updatedAt: mastery.updatedAt,
        })),
        effectiveQuestionCount,
        `${attemptId}:questions`,
      );
      const selected = selection.questions;
      const snapshot = selected.map((question, index) => this.snapshotQuestion(question, index + 1));
      const student = await transaction.user.findUnique({ where: { id: user.id } });
      const startedAt = new Date();
      const attempt = await transaction.examAttempt.create({
        data: {
          id: attemptId,
          examId,
          studentId: user.id,
          studentName: student?.fullName ?? user.accountName,
          status: AttemptStatus.IN_PROGRESS,
          startedAt,
          answers: [],
          questionSnapshot: snapshot as unknown as Prisma.InputJsonValue,
          questionCount: snapshot.length,
          maxScore: snapshot.length,
          analyticsVersion: 1,
        },
      });
      await transaction.learningEvent.create({
        data: {
          id: deterministicObjectId(attemptId, 'quiz-started'),
          studentId: user.id,
          eventType: LearningEventType.QUIZ_STARTED,
          documentId: exam.sourceMaterialId,
          examId,
          attemptId,
          clientEventId: dto.clientEventId,
          metadata: {
            requestedQuestionCount: effectiveQuestionCount,
            actualQuestionCount: snapshot.length,
            quizAlgorithmVersion: STUDY_COACH_QUIZ_ALGORITHM_VERSION,
            scoringVersion: STUDY_COACH_SCORING_VERSION,
            adaptive: selection.adaptive,
            masteryAlgorithmVersion: MASTERY_ALGORITHM_VERSION,
            masteryPolicyVersion: MASTERY_POLICY_VERSION,
            adaptiveDifficultyVersion: ADAPTIVE_DIFFICULTY_VERSION,
            adaptiveSelectionVersion: ADAPTIVE_SELECTION_VERSION,
          },
          createdAt: startedAt,
        },
      });
      return this.serializeAttempt(exam, attempt);
    });
  }

  async getAttempt(user: AuthenticatedUser, attemptId: string) {
    const attempt = await this.requireOwnedAttempt(this.prisma, user, attemptId);
    const exam = await this.requireOwnedExam(this.prisma, user, attempt.examId);
    return this.serializeAttempt(exam, attempt);
  }

  answer(
    user: AuthenticatedUser,
    attemptId: string,
    dto: SubmitStudyCoachQuizAnswerDto,
  ) {
    return this.withTransactionRetry(async (transaction) => {
      const replay = await transaction.learningEvent.findUnique({
        where: { studentId_clientEventId: { studentId: user.id, clientEventId: dto.clientEventId } },
      });
      if (replay) {
        this.assertAnswerEvent(replay, attemptId, dto);
        const replayAttempt = await this.requireOwnedAttempt(transaction, user, attemptId);
        const replayExam = await this.requireOwnedExam(transaction, user, replayAttempt.examId);
        await this.mastery.applyQuestionAnswered(
          transaction,
          replay,
          replayAttempt.questionSnapshot,
        );
        return this.serializeAnswer(replayExam, replayAttempt, dto.questionId, true);
      }

      const attempt = await this.requireOwnedAttempt(transaction, user, attemptId);
      const exam = await this.requireOwnedExam(transaction, user, attempt.examId);
      if (attempt.status !== AttemptStatus.IN_PROGRESS) {
        throw new ConflictException({
          message: 'Quiz đã được nộp và không thể nhận thêm câu trả lời.',
          errorCode: 'QUIZ_ALREADY_SUBMITTED',
        });
      }
      const questions = readQuestionSnapshot(attempt.questionSnapshot);
      const question = questions.find((item) => item.questionId === dto.questionId);
      if (!question) {
        throw new BadRequestException({
          message: 'Câu hỏi không thuộc snapshot của attempt.',
          errorCode: 'QUESTION_NOT_IN_ATTEMPT',
        });
      }
      const answers = readAnswers(attempt.answers);
      if (answers.some((answer) => answer.questionId === dto.questionId)) {
        throw new ConflictException({
          message: 'Câu hỏi đã được trả lời và đã bị khóa.',
          errorCode: 'QUESTION_ALREADY_ANSWERED',
        });
      }
      const selectedOptionIndexes = [...(dto.selectedOptionIndexes ?? [])];
      const textAnswer = dto.textAnswer?.trim() ?? '';
      const isFillBlank = question.type === QuestionType.FILL_BLANK;
      if (isFillBlank && selectedOptionIndexes.length) {
        throw new BadRequestException('Câu điền vào chỗ trống không nhận đáp án lựa chọn.');
      }
      if (!isFillBlank && textAnswer) {
        throw new BadRequestException('Câu hỏi lựa chọn không nhận câu trả lời bằng văn bản.');
      }
      const isCorrect = isFillBlank
        ? scoreFillBlankAnswer(question, textAnswer)
        : scoreObjectiveAnswer(question, selectedOptionIndexes);
      const answeredAt = new Date();
      const previousTimestamp = answers.reduce(
        (latest, answer) => Math.max(latest, Date.parse(answer.answeredAt)),
        attempt.startedAt.getTime(),
      );
      const answer: StudyCoachQuizAnswer = {
        questionId: dto.questionId,
        selectedOptionIndexes: [...selectedOptionIndexes].sort((left, right) => left - right),
        textAnswer: isFillBlank ? textAnswer : null,
        isCorrect,
        score: isCorrect ? 1 : 0,
        answeredAt: answeredAt.toISOString(),
        responseTimeMs: Math.max(0, answeredAt.getTime() - previousTimestamp),
        clientEventId: dto.clientEventId,
      };
      const learningEvent = await transaction.learningEvent.create({
        data: {
          id: deterministicObjectId(attemptId, `question:${dto.questionId}`),
          studentId: user.id,
          eventType: LearningEventType.QUESTION_ANSWERED,
          conceptId: question.conceptIds[0] ?? null,
          documentId: exam.sourceMaterialId,
          examId: exam.id,
          attemptId,
          clientEventId: dto.clientEventId,
          metadata: {
            questionId: dto.questionId,
            selectedOptionIndexes: answer.selectedOptionIndexes,
            textAnswer: answer.textAnswer,
            conceptIds: question.conceptIds,
            isCorrect,
            responseTimeMs: answer.responseTimeMs,
            questionDifficulty: question.difficulty,
            quizAlgorithmVersion: STUDY_COACH_QUIZ_ALGORITHM_VERSION,
            scoringVersion: STUDY_COACH_SCORING_VERSION,
            masteryAlgorithmVersion: MASTERY_ALGORITHM_VERSION,
            masteryPolicyVersion: MASTERY_POLICY_VERSION,
            adaptiveDifficultyVersion: ADAPTIVE_DIFFICULTY_VERSION,
          },
          createdAt: answeredAt,
        },
      });
      await this.mastery.applyQuestionAnswered(
        transaction,
        learningEvent,
        attempt.questionSnapshot,
      );
      const updated = await transaction.examAttempt.update({
        where: { id: attemptId },
        data: { answers: [...answers, answer] as unknown as Prisma.InputJsonValue },
      });
      return this.serializeAnswer(exam, updated, dto.questionId, false);
    });
  }

  submit(user: AuthenticatedUser, attemptId: string, dto: SubmitStudyCoachQuizDto) {
    return this.withTransactionRetry(async (transaction) => {
      const replay = await transaction.learningEvent.findUnique({
        where: { studentId_clientEventId: { studentId: user.id, clientEventId: dto.clientEventId } },
      });
      if (replay) {
        this.assertEvent(replay, LearningEventType.QUIZ_SUBMITTED, { attemptId });
        const replayAttempt = await this.requireOwnedAttempt(transaction, user, attemptId);
        const replayExam = await this.requireOwnedExam(transaction, user, replayAttempt.examId);
        return this.serializeResult(replayExam, replayAttempt, true);
      }
      const attempt = await this.requireOwnedAttempt(transaction, user, attemptId);
      const exam = await this.requireOwnedExam(transaction, user, attempt.examId);
      if (attempt.status === AttemptStatus.SUBMITTED) {
        return this.serializeResult(exam, attempt, true);
      }
      const questions = readQuestionSnapshot(attempt.questionSnapshot);
      const answers = readAnswers(attempt.answers);
      const result = calculateStudyCoachQuizResult(questions, answers);
      const submittedAt = new Date();
      const durationSeconds = Math.max(
        0,
        Math.floor((submittedAt.getTime() - attempt.startedAt.getTime()) / 1000),
      );
      await transaction.learningEvent.create({
        data: {
          id: deterministicObjectId(attemptId, 'quiz-submitted'),
          studentId: user.id,
          eventType: LearningEventType.QUIZ_SUBMITTED,
          documentId: exam.sourceMaterialId,
          examId: exam.id,
          attemptId,
          clientEventId: dto.clientEventId,
          metadata: {
            totalQuestions: result.totalQuestions,
            correctCount: result.correctCount,
            incorrectCount: result.incorrectCount,
            unansweredCount: result.unansweredCount,
            percentage: result.percentage,
            quizAlgorithmVersion: STUDY_COACH_QUIZ_ALGORITHM_VERSION,
            scoringVersion: STUDY_COACH_SCORING_VERSION,
          },
          createdAt: submittedAt,
        },
      });
      const updated = await transaction.examAttempt.update({
        where: { id: attemptId },
        data: {
          status: AttemptStatus.SUBMITTED,
          submittedAt,
          durationSeconds,
          score: result.score,
          correctCount: result.correctCount,
        },
      });
      return this.serializeResult(exam, updated, false);
    });
  }

  async result(user: AuthenticatedUser, attemptId: string) {
    const attempt = await this.requireOwnedAttempt(this.prisma, user, attemptId);
    const exam = await this.requireOwnedExam(this.prisma, user, attempt.examId);
    if (attempt.status !== AttemptStatus.SUBMITTED) {
      throw new ConflictException({
        message: 'Quiz chưa được nộp.',
        errorCode: 'QUIZ_NOT_SUBMITTED',
      });
    }
    return this.serializeResult(exam, attempt, true);
  }

  private async requireOwnedExam(db: DbClient, user: AuthenticatedUser, examId: string) {
    this.ownership.assertStudent(user);
    const exam = await db.exam.findFirst({
      where: {
        id: examId,
        kind: ExamKind.STUDY_COACH,
        ownerStudentId: user.id,
        sourceMaterialId: { not: null },
        ...NOT_DELETED,
      },
    });
    if (!exam?.sourceMaterialId) this.notFound('QUIZ_NOT_FOUND');
    const material = await db.learningMaterial.findFirst({
      where: {
        id: exam.sourceMaterialId,
        ownerId: user.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        processingStatus: StudyCoachProcessingStatus.COMPLETED,
        ...NOT_DELETED,
      },
    });
    if (!material) this.notFound('QUIZ_NOT_FOUND');
    return exam;
  }

  private async requireOwnedAttempt(db: DbClient, user: AuthenticatedUser, attemptId: string) {
    this.ownership.assertStudent(user);
    const attempt = await db.examAttempt.findFirst({
      where: { id: attemptId, studentId: user.id },
    });
    if (!attempt) this.notFound('QUIZ_ATTEMPT_NOT_FOUND');
    return attempt;
  }

  private async loadEligibleBanks(db: DbClient, exams: ExamRecord[]) {
    const allIds = [...new Set(exams.flatMap((exam) => questionIds(exam.questions)))];
    if (!allIds.length) return new Map<string, QuestionRecord[]>();
    const questions = await db.question.findMany({
      where: {
        id: { in: allIds },
        origin: QuestionOrigin.STUDY_COACH_AI,
        type: { in: OBJECTIVE_TYPES },
        disabled: false,
        generationJobId: { not: null },
        ...NOT_DELETED,
      },
    });
    const conceptIds = [...new Set(questions.flatMap((question) => question.conceptIds))];
    const jobIds = [
      ...new Set(questions.flatMap((question) => (question.generationJobId ? [question.generationJobId] : []))),
    ];
    const [concepts, jobs] = await Promise.all([
      conceptIds.length
        ? db.knowledgeConcept.findMany({
            where: { id: { in: conceptIds }, status: StudyCoachContentStatus.ACTIVE },
          })
        : [],
      jobIds.length
        ? db.aiGenerationJob.findMany({
            where: {
              id: { in: jobIds },
              kind: AiGenerationJobKind.CONTENT_BUNDLE,
              status: StudyCoachProcessingStatus.COMPLETED,
            },
          })
        : [],
    ]);
    const conceptsById = new Map(concepts.map((concept) => [concept.id, concept]));
    const jobsById = new Map(jobs.map((job) => [job.id, job]));
    const result = new Map<string, QuestionRecord[]>();
    for (const exam of exams) {
      const ids = new Set(questionIds(exam.questions));
      result.set(
        exam.id,
        questions.filter((question) =>
          this.isEligibleQuestion(question, exam, ids, conceptsById, jobsById),
        ),
      );
    }
    return result;
  }

  private async loadEligibleBank(db: DbClient, exam: ExamRecord) {
    return (await this.loadEligibleBanks(db, [exam])).get(exam.id) ?? [];
  }

  private isEligibleQuestion(
    question: QuestionRecord,
    exam: ExamRecord,
    examQuestionIds: Set<string>,
    concepts: Map<string, Prisma.KnowledgeConceptGetPayload<object>>,
    jobs: Map<string, Prisma.AiGenerationJobGetPayload<object>>,
  ) {
    if (
      !examQuestionIds.has(question.id) ||
      question.ownerStudentId !== exam.ownerStudentId ||
      question.sourceMaterialId !== exam.sourceMaterialId ||
      question.generationVersion !== exam.generationVersion ||
      !question.generationJobId ||
      jobs.get(question.generationJobId)?.documentId !== exam.sourceMaterialId ||
      jobs.get(question.generationJobId)?.ownerStudentId !== exam.ownerStudentId ||
      jobs.get(question.generationJobId)?.generationVersion !== exam.generationVersion ||
      !question.conceptIds.length ||
      question.conceptIds.some((id) => concepts.get(id)?.documentId !== exam.sourceMaterialId)
    ) {
      return false;
    }
    const options = readOptions(question.options);
    const correctOptionIds = stringArray(question.correctOptionIds);
    const optionIds = new Set(options.map((option) => option.id));
    const sources = objectArray(question.sourceReferences);
    return (
      options.length >= (question.type === QuestionType.FILL_BLANK ? 1 : 2) &&
      optionIds.size === options.length &&
      correctOptionIds.length >= 1 &&
      new Set(correctOptionIds).size === correctOptionIds.length &&
      correctOptionIds.every((id) => optionIds.has(id)) &&
      sources.length >= 1 &&
      sources.every((source) => source.documentId === exam.sourceMaterialId) &&
      (question.type !== QuestionType.FILL_BLANK ||
        ((question.content.match(/___/g)?.length ?? 0) === 1 &&
          correctOptionIds.length === options.length)) &&
      (question.type === QuestionType.MULTIPLE_CHOICE ||
        question.type === QuestionType.FILL_BLANK ||
        correctOptionIds.length === 1)
    );
  }

  private snapshotQuestion(question: QuestionRecord, order: number): ObjectiveQuestionSnapshot {
    const options = readOptions(question.options);
    const correctIds = new Set(stringArray(question.correctOptionIds));
    return {
      questionId: question.id,
      order,
      type: question.type,
      content: question.content,
      options,
      correctOptionIndexes: options.flatMap((option, index) => (correctIds.has(option.id) ? [index] : [])),
      score: 1,
      maxScore: 1,
      conceptIds: [...question.conceptIds],
      sourceReferences: objectArray(question.sourceReferences),
      difficulty: question.difficulty,
    };
  }

  private publicQuestion(question: ObjectiveQuestionSnapshot) {
    const { correctOptionIndexes: _correct, ...safe } = question;
    return {
      ...safe,
      options: question.type === QuestionType.FILL_BLANK ? [] : question.options,
    };
  }

  private serializeAttempt(exam: ExamRecord, attempt: AttemptRecord) {
    const questions = readQuestionSnapshot(attempt.questionSnapshot);
    const answers = readAnswers(attempt.answers);
    if (attempt.status === AttemptStatus.SUBMITTED) return this.serializeResult(exam, attempt, true);
    const answered = new Set(answers.map((answer) => answer.questionId));
    return {
      attemptId: attempt.id,
      examId: exam.id,
      status: attempt.status,
      title: exam.title,
      documentId: exam.sourceMaterialId,
      startedAt: attempt.startedAt,
      totalQuestions: questions.length,
      answeredCount: answers.length,
      unansweredCount: questions.length - answers.length,
      currentQuestionIndex: Math.max(0, questions.findIndex((question) => !answered.has(question.questionId))),
      questions: questions.map((question) => ({
        ...this.publicQuestion(question),
        answerState: answered.has(question.questionId) ? 'ANSWERED' : 'UNANSWERED',
      })),
      answers: answers.map(({ clientEventId: _clientEventId, isCorrect: _isCorrect, score: _score, ...answer }) => answer),
    };
  }

  private serializeAnswer(
    exam: ExamRecord,
    attempt: AttemptRecord,
    questionId: string,
    idempotentReplay: boolean,
  ) {
    const answers = readAnswers(attempt.answers);
    const answer = answers.find((item) => item.questionId === questionId);
    if (!answer) this.conflict('QUIZ_ANSWER_REPLAY_MISSING');
    return {
      attemptId: attempt.id,
      questionId,
      selectedOptionIndexes: answer.selectedOptionIndexes,
      textAnswer: answer.textAnswer,
      answeredAt: answer.answeredAt,
      responseTimeMs: answer.responseTimeMs,
      idempotentReplay,
      progress: {
        answeredCount: answers.length,
        totalQuestions: readQuestionSnapshot(attempt.questionSnapshot).length,
      },
      examId: exam.id,
    };
  }

  private serializeResult(exam: ExamRecord, attempt: AttemptRecord, idempotentReplay: boolean) {
    if (attempt.status !== AttemptStatus.SUBMITTED) this.conflict('QUIZ_NOT_SUBMITTED');
    const questions = readQuestionSnapshot(attempt.questionSnapshot);
    const answers = readAnswers(attempt.answers);
    const result = calculateStudyCoachQuizResult(questions, answers);
    return {
      attemptId: attempt.id,
      examId: exam.id,
      status: AttemptStatus.SUBMITTED,
      title: exam.title,
      submittedAt: attempt.submittedAt,
      durationSeconds: attempt.durationSeconds,
      idempotentReplay,
      ...result,
      questions: result.questions.map((questionResult) => {
        const snapshot = questions.find((question) => question.questionId === questionResult.questionId)!;
        return {
          ...questionResult,
          type: snapshot.type,
          content: snapshot.content,
          options: snapshot.options,
          textAnswer: questionResult.textAnswer,
          correctAnswers: snapshot.correctOptionIndexes
            .map((index) => snapshot.options[index]?.text)
            .filter((answer): answer is string => Boolean(answer)),
          conceptIds: snapshot.conceptIds,
        };
      }),
    };
  }

  private assertAnswerEvent(
    event: Prisma.LearningEventGetPayload<object>,
    attemptId: string,
    dto: SubmitStudyCoachQuizAnswerDto,
  ) {
    this.assertEvent(event, LearningEventType.QUESTION_ANSWERED, { attemptId });
    const metadata = objectValue(event.metadata);
    const indexes = numberArray(metadata.selectedOptionIndexes);
    const dtoIndexes = dto.selectedOptionIndexes ?? [];
    const eventText = typeof metadata.textAnswer === 'string' ? metadata.textAnswer : '';
    const dtoText = dto.textAnswer ?? '';
    if (
      metadata.questionId !== dto.questionId ||
      indexes.length !== dtoIndexes.length ||
      [...indexes].sort().some((value, index) => value !== [...dtoIndexes].sort()[index]) ||
      normalizeFillBlankAnswer(eventText) !== normalizeFillBlankAnswer(dtoText)
    ) {
      this.conflict('CLIENT_EVENT_REUSED');
    }
  }

  private assertEvent(
    event: Prisma.LearningEventGetPayload<object>,
    eventType: LearningEventType,
    expected: { examId?: string; attemptId?: string },
  ) {
    if (
      event.eventType !== eventType ||
      (expected.examId && event.examId !== expected.examId) ||
      (expected.attemptId && event.attemptId !== expected.attemptId)
    ) {
      this.conflict('CLIENT_EVENT_REUSED');
    }
  }

  private async withTransactionRetry<T>(callback: (transaction: Prisma.TransactionClient) => Promise<T>) {
    let lastError: unknown;
    for (let attempt = 0; attempt < TRANSACTION_ATTEMPTS; attempt += 1) {
      try {
        return await this.prisma.$transaction(callback);
      } catch (cause) {
        lastError = cause;
        if (!isRetryableTransactionError(cause) || attempt === TRANSACTION_ATTEMPTS - 1) throw cause;
        await transactionRetryDelay(attempt);
      }
    }
    throw lastError;
  }

  private notFound(errorCode: string): never {
    throw new NotFoundException({ message: 'Không tìm thấy Study Coach Quiz.', errorCode });
  }

  private conflict(errorCode: string): never {
    throw new ConflictException({ message: 'Quiz đang có trạng thái xung đột.', errorCode });
  }
}

function questionIds(value: Prisma.JsonValue): string[] {
  return objectArray(value).flatMap((item) =>
    typeof item.questionId === 'string' ? [item.questionId] : [],
  );
}

function readOptions(value: Prisma.JsonValue): Array<{ id: string; label: string; text: string }> {
  return objectArray(value).flatMap((option) =>
    typeof option.id === 'string' &&
    typeof option.label === 'string' &&
    typeof option.text === 'string'
      ? [{ id: option.id, label: option.label, text: option.text }]
      : [],
  );
}

function readQuestionSnapshot(value: Prisma.JsonValue | null): ObjectiveQuestionSnapshot[] {
  const questions = objectArray(value).flatMap((item) => {
    const options = readOptions(item.options as Prisma.JsonValue);
    const type = item.type as QuestionType;
    if (
      typeof item.questionId !== 'string' ||
      typeof item.order !== 'number' ||
      !OBJECTIVE_TYPES.includes(type) ||
      typeof item.content !== 'string' ||
      !options.length ||
      typeof item.difficulty !== 'string'
    ) {
      return [];
    }
    return [{
      questionId: item.questionId,
      order: item.order,
      type,
      content: item.content,
      options,
      correctOptionIndexes: numberArray(item.correctOptionIndexes),
      score: 1 as const,
      maxScore: 1 as const,
      conceptIds: stringArray(item.conceptIds),
      sourceReferences: Array.isArray(item.sourceReferences) ? item.sourceReferences : [],
      difficulty: item.difficulty,
    }];
  });
  if (!questions.length) {
    throw new BadRequestException({
      message: 'Question snapshot của Study Coach Quiz không hợp lệ.',
      errorCode: 'QUIZ_SNAPSHOT_INVALID',
    });
  }
  return questions.sort((left, right) => left.order - right.order);
}

function readAnswers(value: Prisma.JsonValue): StudyCoachQuizAnswer[] {
  return objectArray(value).flatMap((item) =>
    typeof item.questionId === 'string' &&
    typeof item.isCorrect === 'boolean' &&
    typeof item.answeredAt === 'string' &&
    typeof item.responseTimeMs === 'number' &&
    typeof item.clientEventId === 'string'
      ? [{
          questionId: item.questionId,
          selectedOptionIndexes: numberArray(item.selectedOptionIndexes),
          textAnswer: typeof item.textAnswer === 'string' ? item.textAnswer : null,
          isCorrect: item.isCorrect,
          score: item.isCorrect ? 1 as const : 0 as const,
          answeredAt: item.answeredAt,
          responseTimeMs: item.responseTimeMs,
          clientEventId: item.clientEventId,
        }]
      : [],
  );
}

function objectArray(value: unknown): JsonObject[] {
  return Array.isArray(value)
    ? value.filter((item): item is JsonObject => Boolean(item) && typeof item === 'object' && !Array.isArray(item))
    : [];
}

function objectValue(value: Prisma.JsonValue): JsonObject {
  return value && typeof value === 'object' && !Array.isArray(value) ? value : {};
}

function stringArray(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];
}

function numberArray(value: unknown): number[] {
  return Array.isArray(value) ? value.filter((item): item is number => Number.isInteger(item)) : [];
}

function deterministicObjectId(seed: string, scope: string): string {
  return createHash('sha256').update(`${seed}:${scope}`).digest('hex').slice(0, 24);
}

function isRetryableTransactionError(cause: unknown): boolean {
  if (cause instanceof Prisma.PrismaClientKnownRequestError) {
    return cause.code === 'P2002' || cause.code === 'P2034';
  }
  const message = cause instanceof Error ? cause.message : '';
  return /WriteConflict|TransientTransactionError/i.test(message);
}

function transactionRetryDelay(attempt: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, Math.min(5 * 2 ** attempt, 250)));
}
