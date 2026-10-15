import { BadRequestException, ConflictException, Injectable } from '@nestjs/common';
import {
  GradeEvaluationStatus, GradeItemStatus, GradePublicationStatus, GradeSourceType,
  Prisma, type GradeItem, type StudentGrade,
} from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { requireWritableExamTerm } from '../../domain/exam-academic-boundary';

type Db = Prisma.TransactionClient;
export type SourceContext = {
  sourceType: 'ASSIGNMENT' | 'EXAM';
  sourceId: string;
  classId: string;
  subjectId: string;
  academicYearId: string;
  termId: string;
  title: string;
  maxScore: number;
  createdById: string;
  publishedAt: Date;
  assessmentPurpose?: import('@prisma/client').AssessmentPurpose | null;
  archived?: boolean;
};
export type GradeChange = {
  item: GradeItem;
  studentId: string;
  evaluationStatus: GradeEvaluationStatus;
  rawScore: number | null;
  assessmentValue?: 'PASS' | 'FAIL' | null;
  sourceAttemptId?: string | null;
  actorId: string | null;
  actorKind?: 'USER' | 'SYSTEM';
  gradedById?: string | null;
  gradedAt?: Date | null;
  publish: boolean;
  publishedAt?: Date;
  reason: string;
  feedback?: string;
};

export const sourceKey = (kind: GradeSourceType, id: string) => `${kind}:${id}`;
const snapshot = (grade: StudentGrade | null) => grade ? ({
  evaluationStatus: grade.evaluationStatus,
  publicationStatus: grade.publicationStatus,
  rawScore: grade.rawScore,
  assessmentValue: grade.assessmentValue,
  sourceAttemptId: grade.sourceAttemptId,
  feedback: grade.feedback, publishedFeedback: grade.publishedFeedback,
  publishedRawScore: grade.publishedRawScore,
  publishedAssessmentValue: grade.publishedAssessmentValue,
  publishedEvaluationStatus: grade.publishedEvaluationStatus,
  publishedSourceAttemptId: grade.publishedSourceAttemptId,
  publishedAt: grade.publishedAt?.toISOString() ?? null,
}) : null;

@Injectable()
export class UnifiedGradebookService {
  constructor(private readonly prisma: PrismaService) {}

  async touchOpenTerm(db: Db, termId: string) {
    await requireWritableExamTerm(db, termId, true, 'GRADE');
  }

  async ensureSourceItem(db: Db, input: SourceContext): Promise<GradeItem> {
    if (!Number.isFinite(input.maxScore) || input.maxScore <= 0)
      throw new BadRequestException('Thang điểm nguồn không hợp lệ');
    const key = sourceKey(input.sourceType, input.sourceId);
    let book = await db.gradebook.findUnique({
      where: { classId_subjectId_termId: {
        classId: input.classId, subjectId: input.subjectId, termId: input.termId,
      } },
    });
    if (book?.courseOfferingId) throw new ConflictException('Nguồn thuộc lớp môn học chưa được chuyển đổi');
    if (!book && input.assessmentPurpose && input.assessmentPurpose !== 'LEGACY_REVIEW') {
      book = await db.gradebook.upsert({ where: { classId_subjectId_termId: {
        classId: input.classId, subjectId: input.subjectId, termId: input.termId,
      } }, create: { classId: input.classId, subjectId: input.subjectId, termId: input.termId,
        assessmentMode: 'NUMERIC', annualPeriods: 35, specialized: false,
        resultMode: 'INTERNAL', policyVersion: 1, updatedById: input.createdById }, update: {} });
    }
    const existing = await db.gradeItem.findUnique({ where: { sourceKey: key } });
    const status = input.archived ? GradeItemStatus.ARCHIVED :
      book ? GradeItemStatus.ACTIVE : GradeItemStatus.PENDING_GRADEBOOK_CONFIGURATION;
    if (existing) {
      if (existing.classId !== input.classId || existing.subjectId !== input.subjectId ||
        existing.academicYearId !== input.academicYearId || existing.termId !== input.termId ||
        existing.maxScore !== input.maxScore || existing.sourceId !== input.sourceId ||
        existing.sourceType !== input.sourceType ||
        (existing.assessmentPurpose ?? 'LEGACY_REVIEW') !== (input.assessmentPurpose ?? 'LEGACY_REVIEW')) {
        throw new ConflictException('Nguồn điểm đã tồn tại với context hoặc thang điểm khác');
      }
      if (existing.gradebookId === book?.id && existing.status === status && existing.title === input.title)
        return existing;
      const updated = await db.gradeItem.update({ where: { id: existing.id }, data: {
        gradebookId: book?.id ?? null, status, title: input.title, revision: { increment: 1 },
      } });
      await db.gradeRecordAudit.create({ data: {
        gradeItemId: updated.id, sourceType: input.sourceType, action: 'GRADE_ITEM_SYNC',
        actorId: input.createdById, before: { title: existing.title, status: existing.status, gradebookId: existing.gradebookId },
        after: { title: updated.title, status: updated.status, gradebookId: updated.gradebookId },
      } });
      return updated;
    }
    const item = await db.gradeItem.create({ data: {
      gradebookId: book?.id ?? null,
      classId: input.classId, subjectId: input.subjectId, academicYearId: input.academicYearId,
      termId: input.termId, sourceType: input.sourceType, sourceId: input.sourceId,
      sourceKey: key, assessmentPurpose: input.assessmentPurpose ?? 'LEGACY_REVIEW',
      attemptPolicy: 'HIGHEST_FINALIZED', policyVersion: 1, title: input.title, maxScore: input.maxScore, status,
      createdById: input.createdById, publishedAt: input.publishedAt,
    } });
    await db.gradeRecordAudit.create({ data: {
      gradeItemId: item.id, sourceType: input.sourceType, action: 'GRADE_ITEM_CREATED',
      actorId: input.createdById, before: {},
      after: { sourceKey: key, gradebookId: item.gradebookId, status: item.status, maxScore: item.maxScore },
    } });
    return item;
  }

  async reconcileConfiguredBook(db: Db, book: { id: string; classId: string; subjectId: string; termId: string }) {
    const pending = await db.gradeItem.findMany({ where: {
      classId: book.classId, subjectId: book.subjectId, termId: book.termId,
      gradebookId: null,
    } });
    for (const item of pending) {
      await db.gradeItem.update({ where: { id: item.id }, data: {
        gradebookId: book.id,
        status: item.status === GradeItemStatus.ARCHIVED ? GradeItemStatus.ARCHIVED : GradeItemStatus.ACTIVE,
        revision: { increment: 1 },
      } });
    }
    return pending.length;
  }

  async archiveSourceItem(db: Db, kind: 'ASSIGNMENT' | 'EXAM', id: string) {
    const item = await db.gradeItem.findUnique({ where: { sourceKey: sourceKey(kind, id) } });
    if (!item || item.status === GradeItemStatus.ARCHIVED) return;
    await db.gradeItem.update({ where: { id: item.id }, data: {
      status: GradeItemStatus.ARCHIVED, revision: { increment: 1 },
    } });
  }

  async setGrade(db: Db, input: GradeChange): Promise<StudentGrade> {
    const { item, evaluationStatus, rawScore, assessmentValue = null, publish } = input;
    if (evaluationStatus === GradeEvaluationStatus.GRADED) {
      if (rawScore === null && !assessmentValue) throw new BadRequestException('Điểm đã chấm phải có giá trị');
      if (rawScore !== null && (!Number.isFinite(rawScore) || rawScore < 0 || rawScore > item.maxScore))
        throw new BadRequestException('Điểm ngoài thang điểm hoạt động');
    } else if (rawScore !== null || assessmentValue !== null) {
      throw new BadRequestException('Chưa chấm, thiếu bài hoặc miễn phải có điểm null');
    }
    const where = { gradeItemId_studentId: { gradeItemId: item.id, studentId: input.studentId } };
    const before = await db.studentGrade.findUnique({ where });
    const at = input.gradedAt ?? new Date();
    const desired = {
      evaluationStatus, publicationStatus: publish ? GradePublicationStatus.PUBLISHED : GradePublicationStatus.DRAFT,
      rawScore, assessmentValue, ...(input.feedback === undefined ? {} : { feedback: input.feedback }), maxScoreSnapshot: item.maxScore,
      sourceAttemptId: input.sourceAttemptId ?? null,
      gradedById: input.gradedById === undefined ?
        evaluationStatus === GradeEvaluationStatus.GRADED ? input.actorId : null : input.gradedById,
      gradedAt: evaluationStatus === GradeEvaluationStatus.GRADED ? at : null,
      ...(publish ? {
        publishedRawScore: rawScore, publishedAssessmentValue: assessmentValue,
        ...(input.feedback === undefined ? {} : { publishedFeedback: input.feedback }),
        publishedEvaluationStatus: evaluationStatus,
        publishedSourceAttemptId: input.sourceAttemptId ?? null,
        publishedById: input.actorId, publishedAt: input.publishedAt ?? at,
      } : {}),
    };
    // Ignore actor/timestamp in no-op comparison. Retries must not generate audit rows.
    if (before && before.evaluationStatus === evaluationStatus && before.rawScore === rawScore &&
      before.assessmentValue === assessmentValue && before.sourceAttemptId === (input.sourceAttemptId ?? null) &&
      before.publicationStatus === desired.publicationStatus &&
      (input.feedback === undefined || (before.feedback === input.feedback && (!publish || before.publishedFeedback === input.feedback))) &&
      (!publish || (before.publishedRawScore === rawScore &&
        before.publishedAssessmentValue === assessmentValue &&
        before.publishedEvaluationStatus === evaluationStatus &&
        before.publishedSourceAttemptId === (input.sourceAttemptId ?? null)))) return before;
    const grade = await db.studentGrade.upsert({ where,
      create: { gradeItemId: item.id, studentId: input.studentId, ...desired },
      update: { ...desired, revision: { increment: 1 } },
    });
    await db.gradeRecordAudit.create({ data: {
      gradebookId: item.gradebookId, gradeItemId: item.id, studentGradeId: grade.id,
      assignmentId: item.sourceType === GradeSourceType.ASSIGNMENT ? item.sourceId : null,
      submissionId: item.sourceType === GradeSourceType.ASSIGNMENT ? input.sourceAttemptId : null,
      examId: item.sourceType === GradeSourceType.EXAM ? item.sourceId : null,
      examAttemptId: item.sourceType === GradeSourceType.EXAM ? input.sourceAttemptId : null,
      sourceType: item.sourceType, studentId: input.studentId, actorId: input.actorId,
      actorKind: input.actorKind ?? (input.actorId ? 'USER' : 'SYSTEM'),
      action: publish ? 'GRADE_PUBLISHED' : 'GRADE_DRAFT_SAVED', reason: input.reason,
      before: snapshot(before) ?? {}, after: snapshot(grade) ?? {},
    } });
    return grade;
  }
}
