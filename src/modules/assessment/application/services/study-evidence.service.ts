import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Injectable,
  NotFoundException,
  Optional,
} from '@nestjs/common';
import { Prisma, AttemptStatus } from '@prisma/client';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { PrismaService } from '../../../../database/prisma.service';
import { AssignedExamRecord, isAssignedExamRecord } from '../../domain/assigned-exam';
import { applyConfirmedTopics } from '../../domain/study-topic-mapping';
import {
  baselineIneligibility,
  EVIDENCE_GRADING_VERSION,
  EvidenceAnswer,
  EvidenceQuestion,
  jsonObject,
  objectIdFor,
  objectiveIdentity,
  readEvidenceSnapshot,
  readExamEvidenceSnapshot,
  strings,
  summarizeEvidence,
} from '../../domain/learning-evidence';

const json = (value: unknown): Prisma.InputJsonValue =>
  JSON.parse(JSON.stringify(value)) as Prisma.InputJsonValue;
const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };

@Injectable()
export class StudyEvidenceService {
  constructor(
    private readonly prisma: PrismaService,
    @Optional() private readonly storage?: S3StorageService,
  ) {}

  async registerObjectives(
    scope: { classId: string; subjectId: string },
    questions: Array<{
      questionId: string;
      topicId?: string | null;
      topicName?: string;
    }>,
  ) {
    const identities = [
      ...new Map(
        questions.map((q) => {
          const identity = objectiveIdentity(scope, q);
          return [identity.id, identity] as const;
        }),
      ).values(),
    ];
    for (const identity of identities) {
      try {
        await this.prisma.learningObjective.upsert({
          where: { id: identity.id },
          create: identity,
          update: {},
        });
      } catch (error) {
        if (
          !(error instanceof Prisma.PrismaClientKnownRequestError) ||
          error.code !== 'P2002' ||
          !(await this.prisma.learningObjective.findUnique({ where: { id: identity.id } }))
        )
          throw error;
      }
    }
  }

  async captureExam(attempt: Prisma.ExamAttemptGetPayload<object>, exam: AssignedExamRecord) {
    if (attempt.status !== AttemptStatus.SUBMITTED || !attempt.submittedAt) return false;
    const { questions, snapshotOrigin } = readExamEvidenceSnapshot(exam, attempt.questionSnapshot);
    if (!questions.length) return false; // Never reconstruct historical evidence from today's bank.
    const answers = this.readAnswers(attempt.answers);
    const reviewedQuestions = await this.reviewedQuestions(attempt.id, exam, questions);
    for (let retry = 0; ; retry++) {
      try {
        await this.capture(this.prisma, {
          exam,
          questions: reviewedQuestions,
          answers,
          source: 'ASSIGNED_EXAM',
          sourceAttemptId: attempt.id,
          studentId: attempt.studentId,
          observedAt: attempt.submittedAt,
          snapshotOrigin,
          assistance: 'NO_SYSTEM_HINTS',
        });
        return true;
      } catch (error) {
        if (
          retry < 2 &&
          error instanceof Prisma.PrismaClientKnownRequestError &&
          ['P2002', 'P2034'].includes(error.code)
        )
          continue;
        throw error;
      }
    }
  }

  async reviewedQuestions(
    attemptId: string,
    scope: { classId: string; subjectId: string },
    questions: EvidenceQuestion[],
  ) {
    if (questions.every((question) => question.topicId?.trim())) return questions;
    const analysis = await this.prisma.studyAnalysis.findFirst({ where: { attemptId } });
    if (!analysis || !Array.isArray(jsonObject(analysis.report).topicSuggestions)) return questions;
    const reviews = await this.prisma.studyAiReview.findMany({
      where: { analysisId: analysis.id, targetKey: { startsWith: 'TOPIC:' } },
    });
    return applyConfirmedTopics(questions, scope, analysis.report, reviews);
  }

  async capturePractice(
    db: Prisma.TransactionClient,
    attempt: Prisma.StudyPracticeAttemptGetPayload<object>,
    exam: AssignedExamRecord,
  ) {
    if (attempt.status !== 'SUBMITTED' || !attempt.submittedAt) return;
    const questions = readEvidenceSnapshot(attempt.questionSnapshot);
    if (!questions.length) throw new BadRequestException('Snapshot lượt ôn tập không đầy đủ');
    await this.capture(db, {
      exam,
      questions,
      answers: this.readAnswers(attempt.answers),
      source: 'STUDY_PRACTICE',
      sourceAttemptId: attempt.id,
      studentId: attempt.studentId,
      observedAt: attempt.submittedAt,
      snapshotOrigin: attempt.legacy ? 'LEGACY_INCOMPLETE' : 'ORIGINAL',
      assistance: attempt.assistance,
      practiceSetId: attempt.practiceSetId,
    });
  }

  private async capture(
    db: Prisma.TransactionClient,
    input: {
      exam: AssignedExamRecord;
      questions: EvidenceQuestion[];
      answers: EvidenceAnswer[];
      source: string;
      sourceAttemptId: string;
      studentId: string;
      observedAt: Date;
      snapshotOrigin: string;
      assistance: string;
      practiceSetId?: string;
    },
  ) {
    const groups = new Map<string, EvidenceQuestion[]>();
    for (const question of input.questions) {
      const identity = objectiveIdentity(input.exam, question);
      // Generated practice questions inherit their objective from the source exam.
      if (question.objectiveId !== identity.id) {
        const known = await db.learningObjective.findUnique({
          where: { id: question.objectiveId },
        });
        if (
          !known ||
          known.classId !== input.exam.classId ||
          known.subjectId !== input.exam.subjectId
        )
          throw new BadRequestException('Mục tiêu kiến thức không thuộc phạm vi bài làm');
      } else {
        await db.learningObjective.upsert({
          where: { id: identity.id },
          create: identity,
          update: {},
        });
      }
      groups.set(question.objectiveId, [...(groups.get(question.objectiveId) ?? []), question]);
    }
    // A source containing ungraded essays must not masquerade as a fully scored assessment.
    const sourceComplete =
      summarizeEvidence(input.questions, input.answers).gradingStatus === 'COMPLETE';
    for (const [objectiveId, questions] of groups) {
      const ids = new Set(questions.map((q) => q.questionId));
      const answers = input.answers.filter((a) => ids.has(a.questionId));
      const summary = summarizeEvidence(questions, answers);
      const version = objectIdFor([
        questions,
        answers,
        EVIDENCE_GRADING_VERSION,
        input.snapshotOrigin,
        input.assistance,
      ]);
      const id = objectIdFor([
        'evidence',
        input.source,
        input.sourceAttemptId,
        objectiveId,
        version,
      ]);
      await db.assessmentEvidence.upsert({
        where: { id },
        update: {},
        create: {
          id,
          studentId: input.studentId,
          classId: input.exam.classId,
          subjectId: input.exam.subjectId,
          objectiveId,
          examId: input.exam.id,
          sourceAttemptId: input.sourceAttemptId,
          practiceSetId: input.practiceSetId ?? null,
          source: input.source,
          sourceTitle: input.exam.title,
          version,
          snapshotOrigin: input.snapshotOrigin,
          assistance: input.assistance,
          gradingVersion: EVIDENCE_GRADING_VERSION,
          ...summary,
          gradingStatus: sourceComplete ? summary.gradingStatus : 'PARTIAL',
          questionSnapshot: json(questions),
          answers: json(answers),
          observedAt: input.observedAt,
        },
      });
    }
  }

  private readAnswers(value: unknown): EvidenceAnswer[] {
    return (Array.isArray(value) ? value : []).map((item) => {
      const a = jsonObject(item);
      return {
        questionId: String(a.questionId),
        selectedOptionIds: strings(a.selectedOptionIds),
        ...(typeof a.essayText === 'string' ? { essayText: a.essayText } : {}),
      };
    });
  }

  async requireTeacherScope(examId: string, studentId: string, teacherId: string) {
    const exam = await this.prisma.exam.findUnique({ where: { id: examId } });
    if (!exam || !isAssignedExamRecord(exam) || exam.deletedAt || exam.teacherId !== teacherId)
      throw new NotFoundException('Không tìm thấy bài kiểm tra thuộc giáo viên');
    const [assignment, enrollment] = await Promise.all([
      this.prisma.subjectTeacherAssignment.findFirst({
        where: {
          teacherId,
          classId: exam.classId,
          subjectId: exam.subjectId,
          isActive: true,
          ...notDeleted,
          schoolClass: { isActive: true, ...notDeleted },
          subject: { isActive: true, ...notDeleted },
        },
      }),
      this.prisma.classStudentEnrollment.findFirst({
        where: {
          classId: exam.classId,
          studentId,
          isActive: true,
          ...notDeleted,
        },
      }),
    ]);
    if (!assignment) throw new ForbiddenException('Giáo viên không còn được phân công lớp/môn này');
    if (!enrollment) throw new NotFoundException('Học sinh không thuộc lớp được chọn');
    return exam;
  }

  async listForTeacher(examId: string, studentId: string, teacherId: string) {
    const exam = await this.requireTeacherScope(examId, studentId, teacherId);
    // Materialize source evidence independently of whether a student ever opened AI analysis.
    const attempts = await this.prisma.examAttempt.findMany({
      where: {
        examId,
        studentId,
        status: 'SUBMITTED',
      },
      orderBy: { submittedAt: 'asc' },
    });
    for (const attempt of attempts) await this.captureExam(attempt, exam);
    const ownedExams = await this.prisma.exam.findMany({
      where: {
        teacherId,
        classId: exam.classId,
        subjectId: exam.subjectId,
        ...notDeleted,
      },
      select: { id: true },
    });
    const items = await this.prisma.assessmentEvidence.findMany({
      where: {
        studentId,
        classId: exam.classId,
        subjectId: exam.subjectId,
        examId: { in: ownedExams.map((e) => e.id) },
      },
      orderBy: [{ observedAt: 'desc' }, { id: 'desc' }],
    });
    const objectiveIds = [...new Set(items.map((e) => e.objectiveId))];
    const [objectives, baselines] = await Promise.all([
      this.prisma.learningObjective.findMany({ where: { id: { in: objectiveIds } } }),
      this.prisma.baselineSelection.findMany({
        where: { studentId, objectiveId: { in: objectiveIds } },
      }),
    ]);
    const history = await this.prisma.baselineSelectionHistory.findMany({
      where: {
        selectionId: { in: baselines.map((b) => b.id) },
      },
      orderBy: { selectedAt: 'desc' },
    });
    // Preserve explicitly selected baselines, but hide superseded unselected question groups.
    // The source attempt and every historical evidence record remain immutable.
    const currentQuestions = new Map<string, EvidenceQuestion[]>();
    for (const attempt of attempts) {
      const snapshot = readExamEvidenceSnapshot(exam, attempt.questionSnapshot);
      currentQuestions.set(
        attempt.id,
        await this.reviewedQuestions(attempt.id, exam, snapshot.questions),
      );
    }
    const visibleItems = items.filter((item) => {
      if (
        item.source !== 'ASSIGNED_EXAM' ||
        baselines.some((baseline) => baseline.evidenceId === item.id)
      )
        return true;
      const current = currentQuestions.get(item.sourceAttemptId);
      if (!current?.length) return true;
      const expected = current
        .filter((question) => question.objectiveId === item.objectiveId)
        .map((question) => question.questionId)
        .sort();
      const actual = readEvidenceSnapshot(item.questionSnapshot)
        .map((question) => question.questionId)
        .sort();
      return (
        expected.length === actual.length && expected.every((id, index) => id === actual[index])
      );
    });
    return {
      items: await Promise.all(
        visibleItems.map(async (e) => ({
          ...e,
          objective: objectives.find((o) => o.id === e.objectiveId),
          questionSnapshot: await Promise.all(
            readEvidenceSnapshot(e.questionSnapshot).map(async (q) => ({
              ...q,
              imageUrl:
                q.imageEnabled && q.imageKey && this.storage
                  ? await this.storage
                      .createPreviewUrl(
                        q.imageKey,
                        `question-${q.questionId}.png`,
                        q.imageMimeType ?? 'image/png',
                      )
                      .catch(() => null)
                  : null,
            })),
          ),
          baselineEligible: baselineIneligibility(e) === null,
          ineligibleReason: baselineIneligibility(e),
        })),
      ),
      baselines,
      baselineHistory: history,
      missingSnapshotAttemptIds: attempts
        .filter((a) => !items.some((e) => e.sourceAttemptId === a.id))
        .map((a) => a.id),
    };
  }

  async selectBaseline(
    examId: string,
    studentId: string,
    teacherId: string,
    input: {
      evidenceId: string;
      reason: string;
      expectedVersion: number;
    },
  ) {
    const exam = await this.requireTeacherScope(examId, studentId, teacherId);
    const evidence = await this.prisma.assessmentEvidence.findUnique({
      where: { id: input.evidenceId },
    });
    if (
      !evidence ||
      evidence.studentId !== studentId ||
      evidence.classId !== exam.classId ||
      evidence.subjectId !== exam.subjectId
    )
      throw new BadRequestException('Bằng chứng không thuộc học sinh/lớp/môn được chọn');
    await this.requireTeacherScope(evidence.examId, studentId, teacherId);
    const invalid = baselineIneligibility(evidence);
    if (invalid) throw new BadRequestException(invalid);
    const reason = input.reason.trim();
    if (!reason) throw new BadRequestException('Cần nêu lý do chọn mốc ban đầu');
    try {
      return await this.prisma.$transaction(async (db) => {
        const id = objectIdFor(['baseline', studentId, evidence.objectiveId]);
        const current = await db.baselineSelection.findUnique({ where: { id } });
        if ((current?.version ?? 0) !== input.expectedVersion)
          throw new ConflictException('Mốc ban đầu đã thay đổi; tải lại trước khi xác nhận');
        const data = {
          studentId,
          objectiveId: evidence.objectiveId,
          evidenceId: evidence.id,
          teacherId,
          reason,
          selectedAt: new Date(),
          version: (current?.version ?? 0) + 1,
        };
        const selected = await db.baselineSelection.upsert({
          where: { id },
          create: { id, ...data },
          update: data,
        });
        await db.baselineSelectionHistory.create({
          data: {
            selectionId: id,
            evidenceId: evidence.id,
            teacherId,
            reason,
            version: data.version,
            selectedAt: data.selectedAt,
          },
        });
        return selected;
      });
    } catch (error) {
      if (
        error instanceof Prisma.PrismaClientKnownRequestError &&
        ['P2002', 'P2034'].includes(error.code)
      )
        throw new ConflictException('Mốc ban đầu đang được cập nhật; tải lại trước khi xác nhận');
      throw error;
    }
  }
}
