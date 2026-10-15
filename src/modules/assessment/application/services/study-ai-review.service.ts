import {
  BadRequestException,
  ConflictException,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import { Prisma, AttemptStatus } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { objectIdFor, jsonObject } from '../../domain/learning-evidence';
import { StudyEvidenceService } from './study-evidence.service';
import { StudyAnalysisService } from './study-analysis.service';
import { ReviewStudyAiDto, StudyAiFeedbackDto } from '../dto/learning-intervention.dto';
import { listStudyCourseMaterials } from './study-course-materials';

const areasOf = (report: Prisma.JsonValue) => {
  const value = jsonObject(report).weakAreas;
  return Array.isArray(value) ? value.map(jsonObject) : [];
};

@Injectable()
export class StudyAiReviewService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly evidence: StudyEvidenceService,
    private readonly analyses: StudyAnalysisService,
  ) {}

  private async teacherAnalysis(
    examId: string,
    attemptId: string,
    studentId: string,
    teacherId: string,
    create = false,
  ) {
    const attempt = await this.prisma.examAttempt.findUnique({ where: { id: attemptId } });
    if (
      !attempt ||
      attempt.examId !== examId ||
      attempt.studentId !== studentId ||
      attempt.status !== AttemptStatus.SUBMITTED
    )
      throw new NotFoundException('Không tìm thấy bài nộp của học sinh');
    await this.evidence.requireTeacherScope(examId, studentId, teacherId);
    const view = create
      ? await this.analyses.getOrCreate(attemptId, studentId)
      : await this.analyses.get(attemptId, studentId);
    const analysis = await this.prisma.studyAnalysis.findFirst({ where: { attemptId } });
    if (!analysis) throw new NotFoundException('Chưa có báo cáo AI cá nhân');
    return { analysis, view };
  }

  private async studentAnalysis(attemptId: string, studentId: string) {
    await this.analyses.get(attemptId, studentId);
    const analysis = await this.prisma.studyAnalysis.findFirst({ where: { attemptId } });
    if (!analysis) throw new NotFoundException('Chưa có báo cáo AI cá nhân');
    return analysis;
  }

  private async targetText(analysis: Prisma.StudyAnalysisGetPayload<object>, key: string) {
    const report = jsonObject(analysis.report);
    const topicMatch = /^TOPIC:([a-f0-9]{24})$/.exec(key);
    if (topicMatch && Array.isArray(report.topicSuggestions)) {
      const suggestion = report.topicSuggestions
        .map(jsonObject)
        .find((item) => item.questionId === topicMatch[1]);
      if (typeof suggestion?.topicName === 'string') return suggestion.topicName;
    }
    if (key === 'SUMMARY' && typeof report.summary === 'string') return report.summary;
    const match = /^AREA:([^:]+):(DIAGNOSIS|REVIEW)$/.exec(key);
    if (match) {
      const area = areasOf(analysis.report).find((item) => item.id === match[1]);
      const value = area?.[match[2] === 'DIAGNOSIS' ? 'diagnosis' : 'reviewSummary'];
      if (typeof value === 'string') return value;
    }
    const questionMatch = /^QUESTION:([a-f0-9]{24})$/.exec(key);
    if (questionMatch) {
      const set = await this.prisma.studyPracticeSet.findUnique({
        where: { analysisId: analysis.id },
      });
      const question = (Array.isArray(set?.questions) ? set.questions : [])
        .map(jsonObject)
        .find((item) => item.id === questionMatch[1]);
      if (typeof question?.content === 'string') return question.content;
    }
    throw new BadRequestException('Nhận định hoặc câu luyện không thuộc báo cáo này');
  }

  async getForTeacher(
    examId: string,
    attemptId: string,
    studentId: string,
    teacherId: string,
    create = false,
  ) {
    const { analysis, view } = await this.teacherAnalysis(
      examId,
      attemptId,
      studentId,
      teacherId,
      create,
    );
    const reviews = await this.prisma.studyAiReview.findMany({
      where: { analysisId: analysis.id },
    });
    const [history, feedback, practiceSet] = await Promise.all([
      this.prisma.studyAiReviewHistory.findMany({
        where: { reviewId: { in: reviews.map((item) => item.id) } },
        orderBy: { reviewedAt: 'desc' },
      }),
      this.prisma.studyAiFeedback.findMany({
        where: { analysisId: analysis.id },
        orderBy: { createdAt: 'desc' },
      }),
      this.prisma.studyPracticeSet.findUnique({ where: { analysisId: analysis.id } }),
    ]);
    return {
      ...(view as Record<string, unknown>),
      rawReport: analysis.report,
      rawPracticeQuestions: Array.isArray(practiceSet?.questions) ? practiceSet.questions : [],
      reviews,
      reviewHistory: history,
      feedback,
    };
  }

  async suggestTopics(examId: string, attemptId: string, studentId: string, teacherId: string) {
    const attempt = await this.prisma.examAttempt.findUnique({ where: { id: attemptId } });
    if (
      !attempt ||
      attempt.examId !== examId ||
      attempt.studentId !== studentId ||
      attempt.status !== AttemptStatus.SUBMITTED
    )
      throw new NotFoundException('Không tìm thấy bài nộp của học sinh');
    await this.evidence.requireTeacherScope(examId, studentId, teacherId);
    await this.analyses.suggestTopics(attemptId, studentId);
    return this.getForTeacher(examId, attemptId, studentId, teacherId);
  }

  async submitStudentFeedback(attemptId: string, studentId: string, input: StudyAiFeedbackDto) {
    const analysis = await this.studentAnalysis(attemptId, studentId);
    await this.targetText(analysis, input.targetKey);
    return this.prisma.studyAiFeedback.create({
      data: {
        analysisId: analysis.id,
        targetKey: input.targetKey,
        reporterId: studentId,
        reason: input.reason,
        comment: input.comment?.trim() ?? '',
      },
    });
  }

  async submitTeacherFeedback(
    examId: string,
    attemptId: string,
    studentId: string,
    teacherId: string,
    input: StudyAiFeedbackDto,
  ) {
    const { analysis } = await this.teacherAnalysis(examId, attemptId, studentId, teacherId);
    await this.targetText(analysis, input.targetKey);
    return this.prisma.studyAiFeedback.create({
      data: {
        analysisId: analysis.id,
        targetKey: input.targetKey,
        reporterId: teacherId,
        reason: input.reason,
        comment: input.comment?.trim() ?? '',
      },
    });
  }

  async review(
    examId: string,
    attemptId: string,
    studentId: string,
    teacherId: string,
    targetKey: string,
    input: ReviewStudyAiDto,
  ) {
    const attempt = await this.prisma.examAttempt.findUnique({ where: { id: attemptId } });
    if (
      !attempt ||
      attempt.examId !== examId ||
      attempt.studentId !== studentId ||
      attempt.status !== AttemptStatus.SUBMITTED
    )
      throw new NotFoundException('Không tìm thấy bài nộp của học sinh');
    const exam = await this.evidence.requireTeacherScope(examId, studentId, teacherId);
    const analysis = await this.prisma.studyAnalysis.findFirst({ where: { attemptId } });
    if (!analysis) throw new NotFoundException('Chưa có báo cáo AI cá nhân');
    const originalText = await this.targetText(analysis, targetKey);
    const reason = input.reason.trim();
    if (!reason) throw new BadRequestException('Cần nêu lý do xử lý nhận định AI');
    const effectiveText =
      input.decision === 'REJECTED'
        ? null
        : input.decision === 'CONFIRMED'
          ? originalText
          : input.effectiveText?.trim();
    if (input.decision === 'EDITED' && !effectiveText)
      throw new BadRequestException('Cần nhập nội dung đã sửa');
    const isTopic = targetKey.startsWith('TOPIC:');
    if (isTopic && input.decision !== 'REJECTED') {
      if (!effectiveText || effectiveText.length > 160)
        throw new BadRequestException('Tên chủ đề phải có từ 1 đến 160 ký tự');
      const materials = await listStudyCourseMaterials(this.prisma, exam);
      const suggestion = (jsonObject(analysis.report).topicSuggestions as Prisma.JsonArray)
        .map(jsonObject)
        .find((item) => `TOPIC:${String(item.questionId)}` === targetKey);
      const references = Array.isArray(suggestion?.sourceReferences)
        ? suggestion.sourceReferences.map(jsonObject)
        : [];
      if (!references.some((ref) => materials.some((material) => material.id === ref.materialId)))
        throw new BadRequestException(
          'Tài liệu nguồn không còn sẵn sàng trong môn học. Hãy kiểm tra lại trước khi xác nhận.',
        );
    }
    const id = objectIdFor(['study-ai-review', analysis.id, targetKey]);
    try {
      return await this.prisma.$transaction(async (db) => {
        const current = await db.studyAiReview.findUnique({ where: { id } });
        if ((current?.version ?? 0) !== input.expectedVersion)
          throw new ConflictException('Nhận định đã được xử lý ở nơi khác; hãy tải lại');
        if (isTopic) {
          const latest = await db.studyAnalysis.findFirstOrThrow({ where: { id: analysis.id } });
          if ((await this.targetText(latest, targetKey)) !== originalText)
            throw new ConflictException(
              'Đề xuất chủ đề đã thay đổi; hãy tải lại trước khi xác nhận',
            );
        }
        const version = (current?.version ?? 0) + 1;
        const reviewedAt = new Date();
        let storedText = effectiveText ?? null;
        if (isTopic && effectiveText) {
          const topic = await db.topic.upsert({
            where: { subjectId_name: { subjectId: analysis.subjectId!, name: effectiveText } },
            create: { subjectId: analysis.subjectId!, name: effectiveText },
            update: {},
          });
          if (!topic.isActive)
            throw new BadRequestException('Chủ đề này đã ngừng sử dụng. Hãy chọn tên chủ đề khác.');
          storedText = JSON.stringify({ topicId: topic.id, topicName: topic.name });
        }
        const data = {
          analysisId: analysis.id,
          targetKey,
          teacherId,
          originalText,
          effectiveText: storedText,
          decision: input.decision,
          reason,
          version,
          reviewedAt,
        };
        const review = await db.studyAiReview.upsert({
          where: { id },
          create: { id, ...data },
          update: data,
        });
        await db.studyAiReviewHistory.create({
          data: {
            reviewId: id,
            teacherId,
            originalText,
            effectiveText: storedText,
            decision: input.decision,
            reason,
            version,
            reviewedAt,
          },
        });
        return review;
      });
    } catch (error) {
      if (
        error instanceof Prisma.PrismaClientKnownRequestError &&
        ['P2002', 'P2034'].includes(error.code)
      )
        throw new ConflictException('Nhận định đang được cập nhật; hãy tải lại');
      throw error;
    }
  }
}
