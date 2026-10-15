import { randomUUID } from 'node:crypto';
import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import { NotificationKind, Prisma, UserRole } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { AssignedExamRecord, isAssignedExamRecord } from '../../domain/assigned-exam';
import { jsonObject, objectIdFor } from '../../domain/learning-evidence';
import { remapPracticeQuestions } from '../../domain/study-topic-mapping';
import { formatStudyMaterialSection } from '../../domain/study-material-section';
import {
  CancelLearningPlanDto,
  CreateLearningPlansDto,
  UpdateLearningPlanDto,
  UpdateLearningTaskDto,
} from '../dto/learning-intervention.dto';
import { StudyEvidenceService } from './study-evidence.service';
import { listStudyCourseMaterials } from './study-course-materials';

const active = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const asJson = (value: unknown): Prisma.InputJsonValue =>
  JSON.parse(JSON.stringify(value)) as Prisma.InputJsonValue;
const materialObjective = (exam: AssignedExamRecord, material: { id: string; originalName: string; topicNames?: string[] }) => ({
  id: objectIdFor(['learning-objective', exam.classId, exam.subjectId, `material:${material.id}`, 1]),
  classId: exam.classId,
  subjectId: exam.subjectId,
  topicId: null,
  key: `material:${material.id}`,
  title: material.originalName,
  granularity: 'MATERIAL',
  version: 1,
  materialId: material.id,
  topicNames: material.topicNames ?? [],
});

@Injectable()
export class LearningPlanService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly evidence: StudyEvidenceService,
  ) {}

  private due(value?: string | null) {
    if (!value) return null;
    const due = new Date(value);
    if (!Number.isFinite(due.getTime()) || due.getTime() <= Date.now())
      throw new BadRequestException('Hạn hoàn thành phải ở tương lai');
    return due;
  }

  private async teacherExam(examId: string, teacherId: string) {
    const exam = await this.prisma.exam.findUnique({ where: { id: examId } });
    if (!exam || !isAssignedExamRecord(exam) || exam.deletedAt || exam.teacherId !== teacherId)
      throw new NotFoundException('Không tìm thấy bài kiểm tra thuộc giáo viên');
    const assignment = await this.prisma.subjectTeacherAssignment.findFirst({
      where: {
        teacherId,
        classId: exam.classId,
        subjectId: exam.subjectId,
        isActive: true,
        ...active,
      },
    });
    if (!assignment) throw new ForbiddenException('Giáo viên không còn được phân công lớp/môn này');
    return exam;
  }

  private async teacherPlan(planId: string, teacherId: string) {
    const plan = await this.prisma.learningPlan.findUnique({ where: { id: planId } });
    if (!plan || plan.teacherId !== teacherId)
      throw new NotFoundException('Không tìm thấy lộ trình');
    await this.evidence.requireTeacherScope(plan.examId, plan.studentId, teacherId);
    return plan;
  }

  private async studentPlan(planId: string, studentId: string) {
    const plan = await this.prisma.learningPlan.findUnique({ where: { id: planId } });
    if (!plan || plan.studentId !== studentId || plan.status === 'DRAFT')
      throw new NotFoundException('Không tìm thấy lộ trình đã giao');
    const enrollment = await this.prisma.classStudentEnrollment.findFirst({
      where: { classId: plan.classId, studentId, isActive: true, ...active },
    });
    if (!enrollment) throw new ForbiddenException('Học sinh không còn thuộc lớp được giao');
    return plan;
  }

  private async checkMaterial(materialId: string, exam: AssignedExamRecord) {
    const courseMaterials = await listStudyCourseMaterials(this.prisma, exam);
    const material = courseMaterials.find((item) => item.id === materialId);
    if (!material)
      throw new BadRequestException('Tài liệu chưa được duyệt/gán cho lớp và môn này');
    return material;
  }

  private async requireCourseMaterial(exam: AssignedExamRecord) {
    const materials = await listStudyCourseMaterials(this.prisma, exam);
    if (!materials.length)
      throw new BadRequestException(
        'Môn học chưa có tài liệu được gắn và xử lý sẵn sàng; chưa thể tạo lộ trình',
      );
  }

  private async objectiveFor(exam: AssignedExamRecord, objectiveId: string) {
    const existing = await this.prisma.learningObjective.findUnique({ where: { id: objectiveId } });
    if (existing && existing.granularity !== 'MATERIAL') return existing;
    const materials = await listStudyCourseMaterials(this.prisma, exam);
    const material = materials.find((item) => materialObjective(exam, item).id === objectiveId);
    if (!material) return null;
    return materialObjective(exam, material);
  }

  private async baselineFor(
    plan: Prisma.LearningPlanGetPayload<object>,
    exam: AssignedExamRecord,
    teacherId: string,
  ) {
    const where = {
      examId: plan.examId,
      studentId: plan.studentId,
      objectiveId: plan.objectiveId,
      source: 'ASSIGNED_EXAM',
      gradingStatus: 'COMPLETE',
      snapshotOrigin: 'ORIGINAL',
      assistance: 'NO_SYSTEM_HINTS',
      scorableCount: { gt: 0 },
    };
    let candidate = await this.prisma.assessmentEvidence.findFirst({
      where,
      orderBy: [{ observedAt: 'desc' }, { scorableCount: 'desc' }],
    });
    if (!candidate) {
      const attempt = await this.prisma.examAttempt.findFirst({
        where: {
          examId: plan.examId,
          studentId: plan.studentId,
          status: 'SUBMITTED',
        },
        orderBy: { submittedAt: 'desc' },
      });
      if (attempt) {
        await this.evidence.captureExam(attempt, exam);
        candidate = await this.prisma.assessmentEvidence.findFirst({
          where,
          orderBy: [{ observedAt: 'desc' }, { scorableCount: 'desc' }],
        });
      }
    }
    if (!candidate)
      throw new BadRequestException(
        'Bài kiểm tra hiện tại chưa có kết quả hợp lệ để làm mốc trước khi ôn tập',
      );

    const current = await this.prisma.baselineSelection.findFirst({
      where: { studentId: plan.studentId, objectiveId: plan.objectiveId },
    });
    if (current?.evidenceId === candidate.id) return current;
    try {
      return await this.evidence.selectBaseline(plan.examId, plan.studentId, teacherId, {
        evidenceId: candidate.id,
        reason: 'Tự động dùng kết quả bài kiểm tra nguồn khi giáo viên duyệt lộ trình',
        expectedVersion: current?.version ?? 0,
      });
    } catch (error) {
      if (error instanceof ConflictException) {
        const selected = await this.prisma.baselineSelection.findFirst({
          where: { studentId: plan.studentId, objectiveId: plan.objectiveId },
        });
        if (selected?.evidenceId === candidate.id) return selected;
      }
      throw error;
    }
  }

  private async practiceFor(
    plan: Prisma.LearningPlanGetPayload<object>,
    requestedId?: string | null,
  ) {
    const objective = await this.prisma.learningObjective.findUnique({ where: { id: plan.objectiveId } });
    if (objective?.granularity === 'MATERIAL') {
      const requestedSet = requestedId
        ? await this.prisma.studyPracticeSet.findUnique({ where: { id: requestedId } }) : null;
      const analysis = requestedSet
        ? await this.prisma.studyAnalysis.findUnique({ where: { id: requestedSet.analysisId } })
        : await this.prisma.studyAnalysis.findFirst({
            where: { studentId: plan.studentId, examId: plan.examId,
              documentId: objective.key.slice('material:'.length), scopeType: 'DOCUMENT' },
            orderBy: { generatedAt: 'desc' },
          });
      const set = requestedSet ?? (analysis
        ? await this.prisma.studyPracticeSet.findUnique({ where: { analysisId: analysis.id } }) : null);
      if (!analysis || analysis.studentId !== plan.studentId || analysis.examId !== plan.examId ||
          analysis.documentId !== objective.key.slice('material:'.length) ||
          analysis.scopeType !== 'DOCUMENT' ||
          !set || (requestedId && set.id !== requestedId) ||
          !Array.isArray(set.questions) ||
          !set.questions.some((question) => jsonObject(question).objectiveId === plan.objectiveId))
        throw new BadRequestException('Chưa có bộ câu luyện riêng từ tài liệu cho học sinh');
      return { set, attemptId: analysis?.attemptId };
    }
    const analyses = await this.prisma.studyAnalysis.findMany({
      where: {
        studentId: plan.studentId,
        classId: plan.classId,
        subjectId: plan.subjectId,
        attemptId: { not: null },
      },
      orderBy: { generatedAt: 'desc' },
      take: 30,
    });
    for (const analysis of analyses) {
      const set = await this.prisma.studyPracticeSet.findUnique({
        where: { analysisId: analysis.id },
      });
      if (!set || (requestedId && set.id !== requestedId)) continue;
      const rejected = await this.prisma.studyAiReview.findFirst({
        where: {
          analysisId: analysis.id,
          targetKey: { startsWith: 'QUESTION:' },
          decision: 'REJECTED',
        },
      });
      if (rejected) continue;
      const topicReviews = await this.prisma.studyAiReview.findMany({
        where: {
          analysisId: analysis.id,
          targetKey: { startsWith: 'TOPIC:' },
        },
      });
      const mapped = remapPracticeQuestions(
        set.questions,
        { classId: plan.classId, subjectId: plan.subjectId },
        analysis.report,
        topicReviews,
      );
      if (mapped.changed) {
        await this.prisma.studyPracticeSet.update({
          where: { id: set.id },
          data: { questions: asJson(mapped.questions) },
        });
      }
      const questions = mapped.questions;
      if (questions.some((question) => question.objectiveId === plan.objectiveId))
        return { set, attemptId: analysis.attemptId };
    }
    throw new BadRequestException('Học sinh chưa có bộ câu luyện đúng mục tiêu kiến thức');
  }

  private async serialize(plan: Prisma.LearningPlanGetPayload<object>) {
    const [tasks, progress, objective, history] = await Promise.all([
      this.prisma.learningTask.findMany({ where: { planId: plan.id }, orderBy: { order: 'asc' } }),
      this.prisma.taskProgress.findMany({ where: { planId: plan.id, studentId: plan.studentId } }),
      this.prisma.learningObjective.findUnique({ where: { id: plan.objectiveId } }),
      this.prisma.learningPlanHistory.findMany({
        where: { planId: plan.id },
        orderBy: { version: 'desc' },
      }),
    ]);
    const materialId = objective?.granularity === 'MATERIAL' ? objective.key.slice('material:'.length) : null;
    const practiceTask = tasks.find((task) => task.kind === 'PRACTICE');
    const planPracticeSet = practiceTask?.practiceSetId
      ? await this.prisma.studyPracticeSet.findUnique({ where: { id: practiceTask.practiceSetId } }) : null;
    const materialAnalysis = materialId && planPracticeSet
      ? await this.prisma.studyAnalysis.findUnique({ where: { id: planPracticeSet.analysisId } })
      : materialId ? await this.prisma.studyAnalysis.findFirst({
          where: { studentId: plan.studentId, examId: plan.examId, documentId: materialId, scopeType: 'DOCUMENT' },
          orderBy: { generatedAt: 'desc' },
        }) : null;
    const attempts = practiceTask?.practiceSetId ? await this.prisma.studyPracticeAttempt.findMany({
      where: { practiceSetId: practiceTask.practiceSetId, studentId: plan.studentId, status: 'SUBMITTED' },
      orderBy: { attemptNumber: 'asc' },
      select: { id: true, attemptNumber: true, score: true, submittedAt: true },
    }) : [];
    const storedMaterialReport = jsonObject(materialAnalysis?.report);
    const materialReport = storedMaterialReport.kind === 'MATERIAL_PLAN' ? storedMaterialReport : {};
    return {
      ...plan,
      objective,
      ...(materialId ? { materialStudy: {
        materialId,
        materialName: objective?.title ?? 'Tài liệu',
        missedCount: 0,
        matchedCount: 0,
        baselineExamAccuracy: null,
        ...materialReport,
        sections: Array.isArray(materialReport.sections) ? materialReport.sections : [],
        attempts,
        latestScore: attempts.at(-1)?.score ?? null,
        bestScore: attempts.length ? Math.max(...attempts.map((item) => item.score ?? 0)) : null,
        practiceScoreChange: attempts.length >= 2 && attempts[0].score !== null && attempts.at(-1)?.score !== null
          ? (attempts.at(-1)?.score ?? 0) - (attempts[0].score ?? 0) : null,
        passed: attempts.some((item) => (item.score ?? -1) >= (plan.targetAccuracyPercent ?? 100)),
      } } : {}),
      tasks: tasks.map((task) => ({
        ...task,
        progress: progress.find((item) => item.taskId === task.id) ?? null,
        overdue: Boolean(
          task.dueAt &&
          task.dueAt.getTime() < Date.now() &&
          task.status !== 'CANCELLED' &&
          progress.find((item) => item.taskId === task.id)?.status !== 'COMPLETED',
        ),
      })),
      history,
    };
  }

  async suggest(examId: string, studentId: string, teacherId: string, objectiveId: string) {
    const exam = await this.evidence.requireTeacherScope(examId, studentId, teacherId);
    await this.requireCourseMaterial(exam);
    const objective = await this.objectiveFor(exam, objectiveId);
    if (!objective || objective.classId !== exam.classId || objective.subjectId !== exam.subjectId)
      throw new BadRequestException('Mục tiêu không thuộc lớp/môn này');
    const analyses = await this.prisma.studyAnalysis.findMany({
      where: {
        studentId,
        classId: exam.classId,
        subjectId: exam.subjectId,
        attemptId: { not: null },
      },
      orderBy: { generatedAt: 'desc' },
      take: 10,
    });
    const area = analyses
      .flatMap((analysis) => {
        const value = jsonObject(analysis.report).weakAreas;
        return Array.isArray(value) ? value.map(jsonObject) : [];
      })
      .find((item) => item.objectiveId === objectiveId);
    const materialAnalysis = objective.granularity === 'MATERIAL'
      ? await this.prisma.studyAnalysis.findFirst({
          where: { studentId, examId, documentId: objective.key.slice('material:'.length), scopeType: 'DOCUMENT' },
          orderBy: { generatedAt: 'desc' },
        }) : null;
    const materialReport = jsonObject(materialAnalysis?.report);
    const sections = Array.isArray(materialReport.sections) ? materialReport.sections.map(jsonObject) : [];
    const draft = {
      objectiveId,
      title: `Ôn tập ${objective.title}`,
      summary:
        objective.granularity === 'MATERIAL'
          ? typeof materialReport.summary === 'string' ? materialReport.summary : `Đọc và ôn tài liệu ${objective.title}`
          : typeof area?.reviewSummary === 'string'
          ? area.reviewSummary
          : `Củng cố mục tiêu ${objective.title}`,
      successCriteria: '',
      tasks: objective.granularity === 'MATERIAL'
        ? [
            { kind: 'MATERIAL', title: `Đọc các mục cần ôn trong ${objective.title}`,
              description: sections.map((section) => formatStudyMaterialSection(section, 'theory')).join('\n'),
              materialId: objective.key.slice('material:'.length) },
            { kind: 'PRACTICE', title: `Luyện tập ${objective.title}`,
              description: 'Làm bộ câu luyện riêng và đạt ngưỡng điểm đã đặt.' },
          ]
        : [{
            kind: 'PRACTICE',
            title: `Luyện tập ${objective.title}`,
            description: 'Hoàn thành bộ câu đúng mục tiêu; giáo viên sẽ đánh giá lại bằng câu mới.',
          }],
      source: area ? 'AI_PROPOSAL' : 'TEMPLATE',
      evidence: objective.granularity === 'MATERIAL'
        ? sections.map((section) => formatStudyMaterialSection(section, 'diagnosis')).join(' ') || null
        : area?.diagnosis ?? null,
      ...(objective.granularity === 'MATERIAL' ? { sections,
        baselineExamAccuracy: materialReport.baselineExamAccuracy ?? null,
        matchedCount: materialReport.matchedCount ?? 0 } : {}),
    };
    return draft;
  }

  async createDrafts(examId: string, teacherId: string, input: CreateLearningPlansDto) {
    const exam = await this.teacherExam(examId, teacherId);
    await this.requireCourseMaterial(exam);
    const objective = await this.objectiveFor(exam, input.objectiveId);
    if (!objective || objective.classId !== exam.classId || objective.subjectId !== exam.subjectId)
      throw new BadRequestException('Mục tiêu không thuộc lớp/môn này');
    if (input.studentIds.length > 1 && !['TOPIC', 'MATERIAL'].includes(objective.granularity))
      throw new BadRequestException(
        'Lộ trình nhóm cần mục tiêu theo chủ đề hoặc tài liệu của môn',
      );
    if (objective.granularity === 'MATERIAL') {
      const materialId = objective.key.slice('material:'.length);
      if (input.targetAccuracyPercent === undefined ||
          input.tasks.length !== 2 || input.tasks[0].kind !== 'MATERIAL' ||
          input.tasks[0].materialId !== materialId || input.tasks[1].kind !== 'PRACTICE')
        throw new BadRequestException('Lộ trình theo tài liệu cần bước đọc, bài luyện và ngưỡng đạt');
    }
    const dueAt = this.due(input.dueAt);
    if (!input.title.trim() || !input.successCriteria.trim())
      throw new BadRequestException('Cần nhập tên và tiêu chí đạt');
    if (
      input.targetAccuracyPercent !== undefined &&
      (!Number.isInteger(input.targetAccuracyPercent) ||
        input.targetAccuracyPercent < 0 ||
        input.targetAccuracyPercent > 100)
    )
      throw new BadRequestException('Ngưỡng đạt cần nằm trong khoảng 0-100%');
    if (input.studentIds.length > 1 && input.tasks.some((task) => task.practiceSetId))
      throw new BadRequestException('Không thể dùng cùng một bộ câu cá nhân cho cả nhóm');
    for (const studentId of input.studentIds)
      await this.evidence.requireTeacherScope(examId, studentId, teacherId);
    const materialPractice = new Map<string, string>();
    const materialSections = new Map<string, Array<Record<string, unknown>>>();
    if (objective.granularity === 'MATERIAL') {
      if (input.materialPreparationIds &&
          Object.keys(input.materialPreparationIds).some((studentId) => !input.studentIds.includes(studentId)))
        throw new BadRequestException('Danh sách phân tích tài liệu không khớp học sinh đã chọn');
      for (const studentId of input.studentIds) {
        const requestedAnalysisId = input.materialPreparationIds?.[studentId];
        if (input.materialPreparationIds && !requestedAnalysisId)
          throw new BadRequestException(`Thiếu bản phân tích tài liệu của học sinh ${studentId}`);
        if (requestedAnalysisId && !/^[a-f\d]{24}$/i.test(requestedAnalysisId))
          throw new BadRequestException('Mã phân tích tài liệu không hợp lệ');
        const analysis = requestedAnalysisId
          ? await this.prisma.studyAnalysis.findUnique({ where: { id: requestedAnalysisId } })
          : await this.prisma.studyAnalysis.findFirst({
              where: { studentId, examId, documentId: objective.key.slice('material:'.length), scopeType: 'DOCUMENT' },
              orderBy: { generatedAt: 'desc' },
            });
        if (!analysis || analysis.studentId !== studentId || analysis.examId !== examId ||
            analysis.documentId !== objective.key.slice('material:'.length) || analysis.scopeType !== 'DOCUMENT')
          throw new BadRequestException(`Bản phân tích tài liệu không khớp học sinh ${studentId}`);
        const set = analysis ? await this.prisma.studyPracticeSet.findUnique({ where: { analysisId: analysis.id } }) : null;
        if (!set || !Array.isArray(set.questions) || !set.questions.length ||
            !set.questions.some((question) => jsonObject(question).objectiveId === objective.id))
          throw new BadRequestException(`Chưa chuẩn bị được bài luyện theo tài liệu cho học sinh ${studentId}`);
        materialPractice.set(studentId, set.id);
        const report = jsonObject(analysis?.report);
        materialSections.set(studentId, Array.isArray(report.sections) ? report.sections.map(jsonObject) : []);
      }
    }
    for (const task of input.tasks) {
      this.due(task.dueAt);
      if (!task.title.trim()) throw new BadRequestException('Nhiệm vụ cần có tên');
      if (task.kind === 'MATERIAL') {
        if (!task.materialId) throw new BadRequestException('Nhiệm vụ tài liệu cần mã tài liệu');
        await this.checkMaterial(task.materialId, exam);
      } else if (task.materialId) throw new BadRequestException('Bộ luyện không dùng mã tài liệu');
    }
    const cohortId = objectIdFor(['learning-plan-cohort', randomUUID()]);
    return this.prisma.$transaction(async (db) => {
      if (objective.granularity === 'MATERIAL') {
        await db.learningObjective.upsert({
          where: { id: objective.id },
          create: {
            id: objective.id,
            classId: objective.classId,
            subjectId: objective.subjectId,
            topicId: null,
            key: objective.key,
            title: objective.title,
            granularity: 'MATERIAL',
            version: 1,
          },
          update: { title: objective.title },
        });
      }
      const plans = [];
      for (const studentId of input.studentIds) {
        const id = objectIdFor(['learning-plan', cohortId, studentId]);
        const plan = await db.learningPlan.create({
          data: {
            id,
            cohortId,
            examId,
            studentId,
            teacherId,
            classId: exam.classId,
            subjectId: exam.subjectId,
            objectiveId: input.objectiveId,
            title: input.title.trim(),
            summary: input.summary.trim(),
            successCriteria: input.successCriteria.trim(),
            targetAccuracyPercent: input.targetAccuracyPercent ?? null,
            dueAt,
          },
        });
        for (const [index, task] of input.tasks.entries()) {
          await db.learningTask.create({
            data: {
              id: objectIdFor(['learning-task', id, index + 1]),
              planId: id,
              order: index + 1,
              kind: task.kind,
              title: task.title.trim(),
              description: task.kind === 'MATERIAL' && objective.granularity === 'MATERIAL'
                ? (materialSections.get(studentId) ?? []).map((section) =>
                    formatStudyMaterialSection(section, 'theory', true)).join('\n')
                : task.description.trim(),
              materialId: task.materialId ?? null,
              practiceSetId: task.kind === 'PRACTICE' && objective.granularity === 'MATERIAL'
                ? materialPractice.get(studentId) : task.practiceSetId ?? null,
              dueAt: task.dueAt ? new Date(task.dueAt) : dueAt,
            },
          });
        }
        plans.push(plan);
      }
      return { cohortId, plans };
    });
  }

  async listObjectives(examId: string, teacherId: string) {
    const exam = await this.teacherExam(examId, teacherId);
    const [objectives, materials] = await Promise.all([
      this.prisma.learningObjective.findMany({
        where: { classId: exam.classId, subjectId: exam.subjectId, granularity: { not: 'MATERIAL' } },
        orderBy: { title: 'asc' },
      }),
      listStudyCourseMaterials(this.prisma, exam),
    ]);
    return [...objectives, ...materials.map((material) => materialObjective(exam, material))];
  }

  async publishCohort(cohortId: string, teacherId: string) {
    const plans = await this.prisma.learningPlan.findMany({
      where: { cohortId, teacherId },
      orderBy: { createdAt: 'asc' },
    });
    if (!plans.length) throw new NotFoundException('Không tìm thấy nhóm lộ trình');
    const published: string[] = [];
    const failed: Array<{ planId: string; studentId: string; reason: string }> = [];
    for (let offset = 0; offset < plans.length; offset += 4) {
      const outcomes = await Promise.all(
        plans.slice(offset, offset + 4).map(async (plan) => {
          if (plan.status !== 'DRAFT') {
            return plan.status === 'CANCELLED' ? null : { publishedId: plan.id };
          }
          try {
            await this.publish(plan.id, teacherId, plan.version);
            return { publishedId: plan.id };
          } catch (cause) {
            return {
              failure: {
                planId: plan.id,
                studentId: plan.studentId,
                reason: cause instanceof Error ? cause.message : 'Không thể giao lộ trình',
              },
            };
          }
        }),
      );
      for (const outcome of outcomes) {
        if (outcome?.publishedId) published.push(outcome.publishedId);
        if (outcome?.failure) failed.push(outcome.failure);
      }
    }
    return { cohortId, published, failed };
  }

  async listForTeacher(examId: string, teacherId: string) {
    await this.teacherExam(examId, teacherId);
    const plans = await this.prisma.learningPlan.findMany({
      where: { examId, teacherId },
      orderBy: { createdAt: 'desc' },
    });
    return Promise.all(plans.map((plan) => this.serialize(plan)));
  }

  async listForScope(classId: string, subjectId: string, teacherId: string) {
    const assignment = await this.prisma.subjectTeacherAssignment.findFirst({
      where: { teacherId, classId, subjectId, isActive: true, ...active },
      select: { id: true },
    });
    if (!assignment) throw new ForbiddenException('Giáo viên không còn được phân công lớp/môn này');
    return this.prisma.learningPlan.findMany({
      where: { teacherId, classId, subjectId },
      orderBy: { createdAt: 'desc' },
      take: 200,
      select: {
        id: true,
        cohortId: true,
        studentId: true,
        title: true,
        status: true,
        createdAt: true,
      },
    });
  }

  async cohortProgress(cohortId: string, teacherId: string) {
    const plans = await this.prisma.learningPlan.findMany({
      where: { cohortId, teacherId }, orderBy: { createdAt: 'asc' },
    });
    if (!plans.length) throw new NotFoundException('Không tìm thấy nhóm lộ trình');
    await this.teacherExam(plans[0].examId, teacherId);
    const users = await this.prisma.user.findMany({
      where: { id: { in: plans.map((plan) => plan.studentId) } },
      select: { id: true, fullName: true, accountName: true },
    });
    const rows = await Promise.all(plans.map(async (plan) => {
      const detail = await this.serialize(plan);
      const student = users.find((item) => item.id === plan.studentId);
      return {
        planId: plan.id, studentId: plan.studentId,
        studentName: student?.fullName ?? student?.accountName ?? plan.studentId,
        studentCode: student?.accountName ?? '',
        status: plan.status, target: plan.targetAccuracyPercent,
        materialStudy: detail.materialStudy ?? null,
        completedTasks: detail.tasks.filter((task) => task.progress?.status === 'COMPLETED').length,
        totalTasks: detail.tasks.length,
      };
    }));
    return {
      cohortId,
      title: plans[0].title,
      classId: plans[0].classId,
      subjectId: plans[0].subjectId,
      createdAt: plans[0].createdAt,
      rows,
      completed: rows.filter((row) => row.materialStudy
        ? row.materialStudy.passed && row.totalTasks > 1 && row.completedTasks === row.totalTasks
        : row.status === 'ACHIEVED').length,
      total: rows.length,
    };
  }

  async upgradeMaterialPlan(planId: string, teacherId: string, practiceSetId: string) {
    const plan = await this.teacherPlan(planId, teacherId);
    const objective = await this.prisma.learningObjective.findUnique({ where: { id: plan.objectiveId } });
    if (objective?.granularity !== 'MATERIAL' || plan.status === 'CANCELLED')
      throw new BadRequestException('Lộ trình không thể nâng cấp theo tài liệu');
    const tasks = await this.prisma.learningTask.findMany({ where: { planId }, orderBy: { order: 'asc' } });
    if (tasks.some((task) => task.kind === 'PRACTICE')) return this.serialize(plan);
    const set = await this.prisma.studyPracticeSet.findUnique({ where: { id: practiceSetId } });
    const analysis = set ? await this.prisma.studyAnalysis.findUnique({ where: { id: set.analysisId } }) : null;
    if (!set || !analysis || set.studentId !== plan.studentId || analysis.examId !== plan.examId ||
        !Array.isArray(set.questions) ||
        !set.questions.some((question) => jsonObject(question).objectiveId === plan.objectiveId) ||
        analysis.documentId !== objective.key.slice('material:'.length))
      throw new BadRequestException('Bộ luyện không khớp học sinh, bài kiểm tra hoặc tài liệu');
    const taskId = objectIdFor(['learning-task', planId, tasks.length + 1]);
    await this.prisma.$transaction(async (db) => {
      const changed = await db.learningPlan.updateMany({
        where: { id: planId, version: plan.version },
        data: { targetAccuracyPercent: plan.targetAccuracyPercent ?? 70,
          successCriteria: `Hoàn thành phần đọc và đạt ít nhất ${plan.targetAccuracyPercent ?? 70}% ở bài luyện riêng.`,
          status: plan.status === 'COMPLETED' ? 'IN_PROGRESS' : plan.status,
          version: { increment: 1 } },
      });
      if (changed.count !== 1) throw new ConflictException('Lộ trình đã thay đổi; hãy tải lại');
      await db.learningTask.create({ data: {
        id: taskId, planId, order: tasks.length + 1, kind: 'PRACTICE',
        title: `Luyện tập ${objective.title}`,
        description: 'Làm bộ câu luyện riêng từ các mục đã khoanh vùng trong tài liệu.',
        practiceSetId: set.id,
        actionUrl: plan.status === 'DRAFT' ? null : `/student/learning-plans/${planId}/practice`,
        status: plan.status === 'DRAFT' ? 'DRAFT' : 'ASSIGNED', dueAt: plan.dueAt,
      } });
      if (plan.status !== 'DRAFT') await db.taskProgress.create({ data: {
        id: objectIdFor(['task-progress', taskId]), taskId, planId,
        studentId: plan.studentId, practiceSetId: set.id,
      } });
      await db.learningPlanHistory.create({ data: {
        planId, teacherId, version: plan.version + 1,
        reason: 'Bổ sung bài luyện và ngưỡng hoàn thành cho lộ trình tài liệu',
        snapshot: asJson({ plan, practiceSetId: set.id }),
      } });
    });
    return this.getForTeacher(planId, teacherId);
  }

  async getForTeacher(planId: string, teacherId: string) {
    return this.serialize(await this.teacherPlan(planId, teacherId));
  }

  async practicePreview(planId: string, teacherId: string) {
    const plan = await this.teacherPlan(planId, teacherId);
    const task = await this.prisma.learningTask.findFirst({
      where: { planId, kind: 'PRACTICE', status: { not: 'CANCELLED' } },
      orderBy: { order: 'asc' },
    });
    if (!task) throw new NotFoundException('Lộ trình chưa có nhiệm vụ bài luyện');
    if (!task.practiceSetId) {
      return {
        planId,
        taskId: task.id,
        practiceSetId: null,
        totalQuestions: 0,
        questions: [],
      };
    }
    const set = await this.prisma.studyPracticeSet.findUnique({
      where: { id: task.practiceSetId },
    });
    if (!set || set.studentId !== plan.studentId)
      throw new NotFoundException('Không tìm thấy bộ câu luyện của học sinh');
    const questions = Array.isArray(set.questions)
      ? set.questions.map((item, index) => {
          const question = jsonObject(item);
          const options = Array.isArray(question.options)
            ? question.options.map((option, optionIndex) => {
                const value = jsonObject(option);
                return {
                  id: typeof value.id === 'string' ? value.id : `option-${optionIndex + 1}`,
                  label: typeof value.label === 'string' ? value.label : '',
                  text: typeof value.text === 'string' ? value.text : '',
                };
              })
            : [];
          return {
            id: typeof question.id === 'string' ? question.id : `question-${index + 1}`,
            ...(typeof question.type === 'string' ? { type: question.type } : {}),
            ...(typeof question.objectiveId === 'string'
              ? { objectiveId: question.objectiveId }
              : {}),
            topicName: typeof question.topicName === 'string' ? question.topicName : '',
            sourceType:
              typeof question.sourceType === 'string'
                ? question.sourceType
                : 'SOURCE_UNAVAILABLE',
            content: typeof question.content === 'string' ? question.content : '',
            options,
            correctOptionIds: Array.isArray(question.correctOptionIds)
              ? question.correctOptionIds.filter(
                  (optionId): optionId is string => typeof optionId === 'string',
                )
              : [],
            explanation:
              typeof question.explanation === 'string' ? question.explanation : '',
          };
        })
      : [];
    return {
      planId,
      taskId: task.id,
      practiceSetId: set.id,
      totalQuestions: questions.length,
      questions,
    };
  }

  async listForStudent(studentId: string) {
    const enrollments = await this.prisma.classStudentEnrollment.findMany({
      where: { studentId, isActive: true, ...active },
      select: { classId: true },
    });
    const plans = await this.prisma.learningPlan.findMany({
      where: {
        studentId,
        classId: { in: enrollments.map((entry) => entry.classId) },
        status: { not: 'DRAFT' },
      },
      orderBy: { createdAt: 'desc' },
    });
    return Promise.all(plans.map((plan) => this.serialize(plan)));
  }

  async getForStudent(planId: string, studentId: string) {
    return this.serialize(await this.studentPlan(planId, studentId));
  }

  async publish(planId: string, teacherId: string, expectedVersion: number) {
    const plan = await this.teacherPlan(planId, teacherId);
    if (plan.status !== 'DRAFT' || plan.version !== expectedVersion)
      throw new ConflictException('Lộ trình đã thay đổi; hãy tải lại');
    const objective = await this.prisma.learningObjective.findUnique({ where: { id: plan.objectiveId } });
    if (!objective) throw new BadRequestException('Không tìm thấy mục tiêu học tập');
    const materialOnly = objective.granularity === 'MATERIAL';
    if (plan.targetAccuracyPercent === null)
      throw new BadRequestException('Cần đặt ngưỡng đạt (%) trước khi giao lộ trình');
    const exam = await this.teacherExam(plan.examId, teacherId);
    if (materialOnly && !exam.published)
      throw new BadRequestException('Bài kiểm tra nguồn cần được công bố trước khi giao lộ trình');
    await this.requireCourseMaterial(exam);
    const baseline = materialOnly ? null : await this.baselineFor(plan, exam, teacherId);
    this.due(plan.dueAt?.toISOString());
    const tasks = await this.prisma.learningTask.findMany({
      where: { planId, status: 'DRAFT' },
      orderBy: { order: 'asc' },
    });
    if (!tasks.length) throw new BadRequestException('Lộ trình chưa có nhiệm vụ');
    if (materialOnly && (tasks.length !== 2 || tasks[0].kind !== 'MATERIAL' ||
        tasks[0].materialId !== objective.key.slice('material:'.length) || tasks[1].kind !== 'PRACTICE'))
      throw new BadRequestException('Lộ trình theo tài liệu cần đủ bước đọc và bài luyện');
    const resolved: Array<{
      task: Prisma.LearningTaskGetPayload<object>;
      practiceSetId: string | null;
      actionUrl: string;
    }> = [];
    for (const task of tasks) {
      this.due(task.dueAt?.toISOString());
      if (task.kind === 'MATERIAL') {
        if (!task.materialId) throw new BadRequestException('Nhiệm vụ thiếu tài liệu');
        await this.checkMaterial(task.materialId, exam);
        resolved.push({
          task,
          practiceSetId: null,
          actionUrl: `/student/courses/${plan.classId}/${plan.subjectId}?materialId=${task.materialId}`,
        });
      } else {
        const practice = await this.practiceFor(plan, task.practiceSetId);
        if (!materialOnly && !practice.attemptId)
          throw new BadRequestException('Bộ luyện chưa có bài kiểm tra nguồn');
        resolved.push({
          task,
          practiceSetId: practice.set.id,
          actionUrl: materialOnly
            ? `/student/learning-plans/${plan.id}/practice`
            : `/student/attempts/${practice.attemptId}/study?tab=practice`,
        });
      }
    }
    const teacher = await this.prisma.user.findUnique({
      where: { id: teacherId },
      select: { fullName: true, accountName: true },
    });
    return this.prisma.$transaction(async (db) => {
      const updated = await db.learningPlan.updateMany({
        where: { id: planId, teacherId, status: 'DRAFT', version: expectedVersion },
        data: {
          status: 'ASSIGNED',
          approvedAt: new Date(),
          baselineEvidenceId: baseline?.evidenceId ?? null,
          version: { increment: 1 },
        },
      });
      if (updated.count !== 1) throw new ConflictException('Lộ trình đã được giao hoặc chỉnh sửa');
      for (const item of resolved) {
        await db.learningTask.update({
          where: { id: item.task.id },
          data: {
            status: 'ASSIGNED',
            practiceSetId: item.practiceSetId,
            actionUrl: item.actionUrl,
          },
        });
        await db.taskProgress.create({
          data: {
            id: objectIdFor(['task-progress', item.task.id]),
            taskId: item.task.id,
            planId,
            studentId: plan.studentId,
            practiceSetId: item.practiceSetId,
          },
        });
      }
      await db.learningPlanHistory.create({
        data: {
          planId,
          teacherId,
          version: expectedVersion + 1,
          reason: 'Giao lộ trình',
          snapshot: asJson({
            ...plan,
            status: 'ASSIGNED',
            baselineEvidenceId: baseline?.evidenceId ?? null,
            tasks: resolved.map((item) => item.task),
          }),
        },
      });
      await db.notification.create({
        data: {
          id: objectIdFor(['learning-plan-notification', planId]),
          senderId: teacherId,
          senderName: teacher?.fullName ?? teacher?.accountName ?? 'Giáo viên',
          kind: NotificationKind.CLASS_STUDENTS,
          classId: plan.classId,
          subjectId: plan.subjectId,
          examId: plan.examId,
          studentId: plan.studentId,
          targetRole: UserRole.STUDENT,
          actionUrl: `/student/learning-plans/${planId}`,
          title: `Lộ trình học: ${plan.title}`,
          message: `Bạn có lộ trình ôn tập mới gồm ${resolved.length} bước và cần đạt tối thiểu ${plan.targetAccuracyPercent}% ở bài luyện. Mở lộ trình để xem chi tiết.`,
          recipients: { create: [{ userId: plan.studentId }] },
        },
      });
      return db.learningPlan.findUniqueOrThrow({ where: { id: planId } });
    });
  }

  async updatePlan(planId: string, teacherId: string, input: UpdateLearningPlanDto) {
    const plan = await this.teacherPlan(planId, teacherId);
    if (
      !input.reason.trim() ||
      (input.title !== undefined && !input.title.trim()) ||
      (input.successCriteria !== undefined && !input.successCriteria.trim())
    )
      throw new BadRequestException('Cần nhập lý do, tên và tiêu chí đạt hợp lệ');
    if (
      input.targetAccuracyPercent !== undefined &&
      (!Number.isInteger(input.targetAccuracyPercent) ||
        input.targetAccuracyPercent < 0 ||
        input.targetAccuracyPercent > 100)
    )
      throw new BadRequestException('Ngưỡng đạt cần nằm trong khoảng 0-100%');
    if (
      plan.status !== 'DRAFT' &&
      input.targetAccuracyPercent !== undefined &&
      input.targetAccuracyPercent !== plan.targetAccuracyPercent
    )
      throw new BadRequestException('Ngưỡng đạt đã chốt khi giao lộ trình');
    if (plan.version !== input.expectedVersion || plan.status === 'CANCELLED')
      throw new ConflictException('Lộ trình đã thay đổi; hãy tải lại');
    if (
      plan.status !== 'DRAFT' &&
      input.successCriteria &&
      input.successCriteria.trim() !== plan.successCriteria
    )
      throw new BadRequestException('Tiêu chí đạt đã chốt khi giao lộ trình');
    const tasks = await this.prisma.learningTask.findMany({
      where: { planId },
      orderBy: { order: 'asc' },
    });
    const dueAt = input.dueAt === undefined ? plan.dueAt : this.due(input.dueAt);
    return this.prisma.$transaction(async (db) => {
      const result = await db.learningPlan.updateMany({
        where: { id: planId, version: input.expectedVersion },
        data: {
          title: input.title?.trim() ?? plan.title,
          summary: input.summary?.trim() ?? plan.summary,
          successCriteria: input.successCriteria?.trim() ?? plan.successCriteria,
          dueAt,
          targetAccuracyPercent: input.targetAccuracyPercent ?? plan.targetAccuracyPercent,
          version: { increment: 1 },
        },
      });
      if (result.count !== 1) throw new ConflictException('Lộ trình đã thay đổi; hãy tải lại');
      await db.learningPlanHistory.create({
        data: {
          planId,
          teacherId,
          version: plan.version + 1,
          reason: input.reason.trim(),
          snapshot: asJson({ ...plan, tasks }),
        },
      });
      return db.learningPlan.findUniqueOrThrow({ where: { id: planId } });
    });
  }

  async updateTask(taskId: string, teacherId: string, input: UpdateLearningTaskDto) {
    const task = await this.prisma.learningTask.findUnique({ where: { id: taskId } });
    if (!task) throw new NotFoundException('Không tìm thấy nhiệm vụ');
    const plan = await this.teacherPlan(task.planId, teacherId);
    if (!input.reason.trim() || (input.title !== undefined && !input.title.trim()))
      throw new BadRequestException('Cần nhập lý do và tên nhiệm vụ hợp lệ');
    if (plan.status === 'DRAFT' && input.status === 'ASSIGNED')
      throw new BadRequestException('Cần duyệt lộ trình trước khi giao nhiệm vụ');
    if (
      input.status === 'CANCELLED' &&
      (await this.prisma.learningTask.count({
        where: { planId: plan.id, status: { not: 'CANCELLED' } },
      })) <= 1
    )
      throw new BadRequestException('Nhiệm vụ cuối cùng cần hủy cả lộ trình');
    if (
      task.version !== input.expectedVersion ||
      task.status === 'CANCELLED' ||
      ['CANCELLED', 'COMPLETED', 'ACHIEVED', 'NEEDS_ADJUSTMENT'].includes(plan.status)
    )
      throw new ConflictException('Nhiệm vụ đã thay đổi; hãy tải lại');
    const dueAt = input.dueAt === undefined ? task.dueAt : this.due(input.dueAt);
    return this.prisma.$transaction(async (db) => {
      const result = await db.learningTask.updateMany({
        where: { id: taskId, version: input.expectedVersion },
        data: {
          title: input.title?.trim() ?? task.title,
          description: input.description?.trim() ?? task.description,
          dueAt,
          status: input.status ?? task.status,
          version: { increment: 1 },
        },
      });
      if (result.count !== 1) throw new ConflictException('Nhiệm vụ đã thay đổi; hãy tải lại');
      await db.learningTaskHistory.create({
        data: {
          taskId,
          teacherId,
          version: task.version + 1,
          reason: input.reason.trim(),
          snapshot: asJson(task),
        },
      });
      if (input.status === 'CANCELLED')
        await db.taskProgress.updateMany({
          where: { taskId },
          data: { status: 'CANCELLED' },
        });
      await db.learningPlan.update({ where: { id: plan.id }, data: { version: { increment: 1 } } });
      await this.refreshPlanStatus(db, plan.id);
      return db.learningTask.findUniqueOrThrow({ where: { id: taskId } });
    });
  }

  async cancelPlan(planId: string, teacherId: string, input: CancelLearningPlanDto) {
    const plan = await this.teacherPlan(planId, teacherId);
    if (!input.reason.trim()) throw new BadRequestException('Cần nêu lý do hủy');
    if (plan.version !== input.expectedVersion || plan.status === 'CANCELLED')
      throw new ConflictException('Lộ trình đã thay đổi; hãy tải lại');
    return this.prisma.$transaction(async (db) => {
      const tasks = await db.learningTask.findMany({ where: { planId } });
      const result = await db.learningPlan.updateMany({
        where: { id: planId, version: input.expectedVersion },
        data: { status: 'CANCELLED', version: { increment: 1 } },
      });
      if (result.count !== 1) throw new ConflictException('Lộ trình đã thay đổi; hãy tải lại');
      await db.learningTask.updateMany({ where: { planId }, data: { status: 'CANCELLED' } });
      await db.taskProgress.updateMany({ where: { planId }, data: { status: 'CANCELLED' } });
      await db.learningPlanHistory.create({
        data: {
          planId,
          teacherId,
          version: plan.version + 1,
          reason: input.reason.trim(),
          snapshot: asJson({ ...plan, tasks }),
        },
      });
      return db.learningPlan.findUniqueOrThrow({ where: { id: planId } });
    });
  }

  private async refreshPlanStatus(db: Prisma.TransactionClient, planId: string) {
    const plan = await db.learningPlan.findUnique({ where: { id: planId } });
    if (
      !plan ||
      ['DRAFT', 'CANCELLED', 'COMPLETED', 'WAITING_REASSESSMENT', 'ACHIEVED', 'NEEDS_ADJUSTMENT'].includes(
        plan.status,
      )
    )
      return;
    const tasks = await db.learningTask.findMany({
      where: { planId, status: { not: 'CANCELLED' } },
    });
    const progress = await db.taskProgress.findMany({
      where: { planId, taskId: { in: tasks.map((task) => task.id) } },
    });
    const allCompleted = Boolean(tasks.length && tasks.every(
      (task) => progress.find((item) => item.taskId === task.id)?.status === 'COMPLETED',
    ));
    const objective = allCompleted
      ? await db.learningObjective.findUnique({ where: { id: plan.objectiveId } })
      : null;
    const next =
      allCompleted
        ? objective?.granularity === 'MATERIAL' ? 'COMPLETED' : 'WAITING_REASSESSMENT'
        : progress.some((item) => ['IN_PROGRESS', 'COMPLETED'].includes(item.status))
          ? 'IN_PROGRESS'
          : 'ASSIGNED';
    if (next !== plan.status)
      await db.learningPlan.update({ where: { id: planId }, data: { status: next } });
  }

  async startTask(planId: string, taskId: string, studentId: string) {
    const plan = await this.studentPlan(planId, studentId);
    if (!['ASSIGNED', 'IN_PROGRESS'].includes(plan.status))
      throw new ConflictException('Lộ trình không còn nhận bài làm');
    const task = await this.prisma.learningTask.findUnique({ where: { id: taskId } });
    if (!task || task.planId !== planId || task.status !== 'ASSIGNED')
      throw new NotFoundException('Nhiệm vụ không còn hiệu lực');
    return this.prisma.$transaction(async (db) => {
      const progress = await db.taskProgress.findUniqueOrThrow({ where: { taskId } });
      if (progress.studentId !== studentId)
        throw new ForbiddenException('Nhiệm vụ không thuộc học sinh');
      if (progress.status === 'NOT_STARTED')
        await db.taskProgress.update({
          where: { taskId },
          data: { status: 'IN_PROGRESS', startedAt: new Date() },
        });
      await this.refreshPlanStatus(db, planId);
      return { actionUrl: task.actionUrl, taskId };
    });
  }

  async completeMaterialTask(planId: string, taskId: string, studentId: string) {
    const plan = await this.studentPlan(planId, studentId);
    if (!['ASSIGNED', 'IN_PROGRESS'].includes(plan.status))
      throw new ConflictException('Lộ trình không còn nhận bài làm');
    const task = await this.prisma.learningTask.findUnique({ where: { id: taskId } });
    if (!task || task.planId !== planId || task.status !== 'ASSIGNED' || task.kind !== 'MATERIAL')
      throw new BadRequestException('Chỉ nhiệm vụ đọc tài liệu được tự xác nhận hoàn thành');
    return this.prisma.$transaction(async (db) => {
      const progress = await db.taskProgress.findUniqueOrThrow({ where: { taskId } });
      if (progress.studentId !== studentId)
        throw new ForbiddenException('Nhiệm vụ không thuộc học sinh');
      if (progress.status === 'NOT_STARTED')
        throw new BadRequestException('Cần mở tài liệu trước khi xác nhận hoàn thành');
      const updated =
        progress.status === 'COMPLETED'
          ? progress
          : await db.taskProgress.update({
              where: { taskId },
              data: {
                status: 'COMPLETED',
                startedAt: progress.startedAt ?? new Date(),
                completedAt: new Date(),
              },
            });
      await this.refreshPlanStatus(db, planId);
      return updated;
    });
  }

  async recordDifficulty(planId: string, taskId: string, studentId: string, note: string) {
    if (!note.trim()) throw new BadRequestException('Cần mô tả khó khăn');
    await this.studentPlan(planId, studentId);
    const task = await this.prisma.learningTask.findUnique({ where: { id: taskId } });
    if (!task || task.planId !== planId || task.status !== 'ASSIGNED')
      throw new NotFoundException('Nhiệm vụ không còn hiệu lực');
    const progress = await this.prisma.taskProgress.findUniqueOrThrow({ where: { taskId } });
    if (progress.studentId !== studentId)
      throw new ForbiddenException('Nhiệm vụ không thuộc học sinh');
    return this.prisma.taskProgress.update({
      where: { taskId },
      data: { difficultyNote: note.trim() },
    });
  }

  async recordPracticeCompletion(
    db: Prisma.TransactionClient,
    practiceSetId: string,
    studentId: string,
    attemptId: string,
  ) {
    const progress = await db.taskProgress.findMany({
      where: { practiceSetId, studentId, status: { in: ['NOT_STARTED', 'IN_PROGRESS'] } },
    });
    for (const item of progress) {
      const task = await db.learningTask.findUnique({ where: { id: item.taskId } });
      if (!task || task.status !== 'ASSIGNED') continue;
      const plan = await db.learningPlan.findUnique({ where: { id: item.planId } });
      const objective = plan ? await db.learningObjective.findUnique({ where: { id: plan.objectiveId } }) : null;
      const practiceAttempt = objective?.granularity === 'MATERIAL'
        ? await db.studyPracticeAttempt.findUnique({ where: { id: attemptId } }) : null;
      const passed = objective?.granularity !== 'MATERIAL' ||
        (practiceAttempt?.score !== null && practiceAttempt?.score !== undefined &&
          practiceAttempt.score >= (plan?.targetAccuracyPercent ?? 100));
      await db.taskProgress.update({
        where: { id: item.id },
        data: {
          status: passed ? 'COMPLETED' : 'IN_PROGRESS',
          startedAt: item.startedAt ?? new Date(),
          completedAt: passed ? new Date() : null,
          sourceAttemptId: attemptId,
        },
      });
      await this.refreshPlanStatus(db, item.planId);
    }
  }
}
