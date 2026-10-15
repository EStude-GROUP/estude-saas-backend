import { BadRequestException, ConflictException, ForbiddenException } from '@nestjs/common';
import { PrismaService } from '../../../../database/prisma.service';
import { LearningPlanService } from './learning-plan.service';
import { StudyAiReviewService } from './study-ai-review.service';
import { StudyAnalysisService } from './study-analysis.service';
import { StudyEvidenceService } from './study-evidence.service';

const id = '507f1f77bcf86cd799439011';
const studentId = '507f1f77bcf86cd799439012';
const teacherId = '507f1f77bcf86cd799439013';
const examId = '507f1f77bcf86cd799439014';
const attemptId = '507f1f77bcf86cd799439015';

describe('AI review and learning intervention boundaries', () => {
  it('shows a teacher the raw practice answer key only after scope validation', async () => {
    const scope = jest.fn().mockResolvedValue({ id: examId });
    const prisma = {
      examAttempt: {
        findUnique: jest.fn().mockResolvedValue({ examId, studentId, status: 'SUBMITTED' }),
      },
      studyAnalysis: {
        findFirst: jest.fn().mockResolvedValue({ id, attemptId, report: { summary: 'AI raw' } }),
      },
      studyAiReview: { findMany: jest.fn().mockResolvedValue([]) },
      studyAiReviewHistory: { findMany: jest.fn().mockResolvedValue([]) },
      studyAiFeedback: { findMany: jest.fn().mockResolvedValue([]) },
      studyPracticeSet: {
        findUnique: jest
          .fn()
          .mockResolvedValue({ questions: [{ id, content: 'Question', correctOptionIds: ['a'] }] }),
      },
    };
    const views = { get: jest.fn().mockResolvedValue({ id, report: { summary: 'AI raw' } }) };
    const service = new StudyAiReviewService(
      prisma as unknown as PrismaService,
      { requireTeacherScope: scope } as unknown as StudyEvidenceService,
      views as unknown as StudyAnalysisService,
    );
    await expect(
      service.getForTeacher(examId, attemptId, studentId, teacherId),
    ).resolves.toMatchObject({
      rawPracticeQuestions: [{ content: 'Question', correctOptionIds: ['a'] }],
    });
    expect(scope).toHaveBeenCalledWith(examId, studentId, teacherId);
    scope.mockRejectedValueOnce(new ForbiddenException());
    await expect(
      service.getForTeacher(examId, attemptId, studentId, teacherId),
    ).rejects.toBeInstanceOf(ForbiddenException);
  });

  it('requires teacher scope and preserves original AI text with versioned review history', async () => {
    const analysis = { id, attemptId, report: { summary: 'AI raw', weakAreas: [] } };
    const historyCreate = jest.fn<Promise<unknown>, [unknown]>().mockResolvedValue({});
    const reviewUpsert = jest
      .fn()
      .mockImplementation((input: { create: unknown }) => Promise.resolve(input.create));
    const prisma = {
      examAttempt: {
        findUnique: jest.fn().mockResolvedValue({ examId, studentId, status: 'SUBMITTED' }),
      },
      studyAnalysis: { findFirst: jest.fn().mockResolvedValue(analysis) },
      studyAiReview: { findUnique: jest.fn().mockResolvedValue(null), upsert: reviewUpsert },
      studyAiReviewHistory: { create: historyCreate },
      $transaction: async (operation: (db: unknown) => Promise<unknown>) => operation(prisma),
    };
    const evidence = { requireTeacherScope: jest.fn().mockResolvedValue({ id: examId }) };
    const views = { get: jest.fn().mockResolvedValue({ id }) };
    const service = new StudyAiReviewService(
      prisma as unknown as PrismaService,
      evidence as unknown as StudyEvidenceService,
      views as unknown as StudyAnalysisService,
    );
    await expect(
      service.review(examId, attemptId, studentId, teacherId, 'SUMMARY', {
        decision: 'EDITED',
        effectiveText: 'Teacher correction',
        reason: 'Wrong explanation',
        expectedVersion: 0,
      }),
    ).resolves.toMatchObject({
      originalText: 'AI raw',
      effectiveText: 'Teacher correction',
      version: 1,
    });
    expect(evidence.requireTeacherScope).toHaveBeenCalledWith(examId, studentId, teacherId);
    expect(views.get).not.toHaveBeenCalled();
    const historyArgument: unknown = historyCreate.mock.calls[0]?.[0];
    expect(historyArgument).toMatchObject({
      data: { originalText: 'AI raw', effectiveText: 'Teacher correction', version: 1 },
    });
    await expect(
      service.review(examId, attemptId, studentId, teacherId, 'SUMMARY', {
        decision: 'CONFIRMED',
        reason: 'Checked',
        expectedVersion: 1,
      }),
    ).rejects.toBeInstanceOf(ConflictException);
    evidence.requireTeacherScope.mockRejectedValueOnce(new ForbiddenException());
    await expect(
      service.review(examId, attemptId, studentId, teacherId, 'SUMMARY', {
        decision: 'CONFIRMED',
        reason: 'Checked',
        expectedVersion: 0,
      }),
    ).rejects.toBeInstanceOf(ForbiddenException);
  });

  it('automatically uses the current exam result as the baseline when the teacher approves', async () => {
    const plan = {
      id,
      examId,
      studentId,
      teacherId,
      classId: 'class',
      subjectId: 'subject',
      objectiveId: id,
      status: 'DRAFT',
      version: 1,
      targetAccuracyPercent: 70,
      dueAt: null,
    };
    const exam = {
      id: examId,
      teacherId,
      classId: 'class',
      className: 'Class',
      subjectId: 'subject',
      subjectName: 'Subject',
    };
    const candidate = { id: attemptId };
    const selected = {
      id,
      studentId,
      objectiveId: id,
      evidenceId: attemptId,
      version: 1,
    };
    const prisma = {
      assessmentEvidence: { findFirst: jest.fn().mockResolvedValue(candidate) },
      baselineSelection: { findFirst: jest.fn().mockResolvedValue(null) },
      examAttempt: { findFirst: jest.fn() },
    };
    const evidence = {
      selectBaseline: jest.fn().mockResolvedValue(selected),
      captureExam: jest.fn(),
    };
    const service = new LearningPlanService(
      prisma as unknown as PrismaService,
      evidence as unknown as StudyEvidenceService,
    );
    await expect(service['baselineFor'](plan as never, exam as never, teacherId)).resolves.toBe(
      selected,
    );
    expect(evidence.selectBaseline).toHaveBeenCalledWith(examId, studentId, teacherId, {
      evidenceId: attemptId,
      reason: 'Tự động dùng kết quả bài kiểm tra nguồn khi giáo viên duyệt lộ trình',
      expectedVersion: 0,
    });
    expect(prisma.examAttempt.findFirst).not.toHaveBeenCalled();
  });

  it('explains when the source exam has no eligible result for automatic baseline', async () => {
    const service = new LearningPlanService(
      {
        assessmentEvidence: { findFirst: jest.fn().mockResolvedValue(null) },
        examAttempt: { findFirst: jest.fn().mockResolvedValue(null) },
      } as unknown as PrismaService,
      {} as StudyEvidenceService,
    );
    await expect(
      service['baselineFor'](
        {
          examId,
          studentId,
          objectiveId: id,
        } as never,
        { id: examId } as never,
        teacherId,
      ),
    ).rejects.toThrow('chưa có kết quả hợp lệ để làm mốc trước khi ôn tập');
  });

  it('rejects a group plan targeting an unclassified single question', async () => {
    const prisma = {
      exam: {
        findUnique: jest.fn().mockResolvedValue({
          id: examId,
          teacherId,
          classId: 'class',
          className: 'Class',
          subjectId: 'subject',
          subjectName: 'Subject',
        }),
      },
      subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ id }) },
      classTopic: { findMany: jest.fn().mockResolvedValue([{ name: 'Chủ đề', materials: [{ id, teacherId, subjectId: 'subject', originalName: 'Bài học.pdf', mimeType: 'application/pdf', status: 'READY', deletedAt: null }], materialAssignments: [] }]) },
      learningMaterial: { findMany: jest.fn().mockResolvedValue([]) },
      learningObjective: {
        findUnique: jest.fn().mockResolvedValue({
          id,
          classId: 'class',
          subjectId: 'subject',
          granularity: 'QUESTION',
        }),
      },
    };
    const service = new LearningPlanService(
      prisma as unknown as PrismaService,
      {} as StudyEvidenceService,
    );
    await expect(
      service.createDrafts(examId, teacherId, {
        studentIds: [studentId, '507f1f77bcf86cd799439016'],
        objectiveId: id,
        title: 'Ôn tập',
        summary: '',
        successCriteria: 'Đạt 70%',
        targetAccuracyPercent: 70,
        tasks: [],
      }),
    ).rejects.toThrow('Lộ trình nhóm cần mục tiêu theo chủ đề hoặc tài liệu');
  });

  it('does not suggest a learning plan when the subject has no ready attached material', async () => {
    const exam = { id: examId, teacherId, classId: 'class', subjectId: 'subject' };
    const prisma = {
      classTopic: { findMany: jest.fn().mockResolvedValue([]) },
      learningMaterial: { findMany: jest.fn().mockResolvedValue([]) },
    };
    const evidence = { requireTeacherScope: jest.fn().mockResolvedValue(exam) };
    const service = new LearningPlanService(
      prisma as unknown as PrismaService,
      evidence as unknown as StudyEvidenceService,
    );

    await expect(service.suggest(examId, studentId, teacherId, id)).rejects.toThrow(
      'chưa có tài liệu',
    );
  });

  it('accepts a ready legacy material without subjectId when attached to the exact class and subject', async () => {
    const findMany = jest.fn().mockResolvedValue([{ name: 'Chủ đề', materials: [{ id, teacherId, subjectId: null, originalName: 'Bài học.pdf', mimeType: 'application/pdf', status: 'READY', deletedAt: null }], materialAssignments: [] }]);
    const service = new LearningPlanService(
      { classTopic: { findMany }, learningMaterial: { findMany: jest.fn().mockResolvedValue([]) } } as unknown as PrismaService,
      {} as StudyEvidenceService,
    );
    await expect(service['checkMaterial'](id, {
      teacherId,
      classId: 'class',
      subjectId: 'subject',
    } as never)).resolves.toMatchObject({ id });
    const attachmentCalls = findMany.mock.calls as unknown as Array<[unknown]>;
    const attachmentScope = JSON.stringify(attachmentCalls[0]?.[0]);
    expect(attachmentScope).toContain('"classId":"class"');
    expect(attachmentScope).toContain('"subjectId":"subject"');
    expect(attachmentScope).toContain(`"teacherId":"${teacherId}"`);
  });

  it('offers subject documents and creates a cohort with individual practice sets', async () => {
    const exam = { id: examId, teacherId, classId: 'class', className: 'Class', subjectId: 'subject', subjectName: 'Subject' };
    const material = { id, teacherId, subjectId: 'subject', originalName: 'Chương I.pdf', mimeType: 'application/pdf', status: 'READY', purpose: 'COURSE_MATERIAL', deletedAt: null };
    const createPlan = jest.fn().mockImplementation(({ data }) => Promise.resolve(data));
    const createTask = jest.fn().mockResolvedValue({});
    const upsertObjective = jest.fn().mockResolvedValue({});
    const prisma = {
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ id }) },
      classTopic: { findMany: jest.fn().mockResolvedValue([]) },
      learningMaterial: { findMany: jest.fn().mockResolvedValue([material]) },
      learningObjective: { findMany: jest.fn().mockResolvedValue([]), findUnique: jest.fn().mockResolvedValue(null), upsert: upsertObjective },
      studyAnalysis: { findFirst: jest.fn().mockImplementation(({ where }: { where: { studentId: string } }) => Promise.resolve({
        id: where.studentId, studentId: where.studentId, examId, documentId: id,
        scopeType: 'DOCUMENT', report: { sections: [{ title: 'Mục 1', page: 2, theory: 'Lý thuyết' }] },
      })) },
      studyPracticeSet: { findUnique: jest.fn().mockImplementation(({ where }: { where: { analysisId: string } }) => Promise.resolve({ id: where.analysisId, questions: [{ id: 'q', objectiveId: objectives[0]?.id }] })) },
      learningPlan: { create: createPlan },
      learningTask: { create: createTask },
      $transaction: async (run: (db: unknown) => Promise<unknown>) => run(prisma),
    };
    const evidence = { requireTeacherScope: jest.fn().mockResolvedValue(exam) };
    const service = new LearningPlanService(prisma as unknown as PrismaService, evidence as unknown as StudyEvidenceService);
    const objectives = await service.listObjectives(examId, teacherId);
    expect(objectives).toEqual([expect.objectContaining({ granularity: 'MATERIAL', materialId: id, title: 'Chương I.pdf' })]);
    const objectiveId = objectives[0].id;
    const result = await service.createDrafts(examId, teacherId, {
      studentIds: [studentId, '507f1f77bcf86cd799439016'],
      objectiveId,
      title: 'Đọc Chương I',
      summary: 'Củng cố kiến thức trong tài liệu',
      successCriteria: 'Đọc và đạt 70% ở bài luyện',
      targetAccuracyPercent: 70,
      tasks: [{ kind: 'MATERIAL', title: 'Đọc Chương I', description: '', materialId: id },
        { kind: 'PRACTICE', title: 'Luyện Chương I', description: '' }],
    });
    expect(result.plans).toHaveLength(2);
    const objectiveCalls = upsertObjective.mock.calls as unknown as Array<[{ create: { granularity: string } }]>;
    expect(objectiveCalls[0]?.[0].create.granularity).toBe('MATERIAL');
    expect(createTask).toHaveBeenCalledTimes(4);
    const planCalls = createPlan.mock.calls as unknown as Array<[{ data: { objectiveId: string; targetAccuracyPercent: number | null } }]>;
    expect(planCalls[0]?.[0].data).toMatchObject({ objectiveId, targetAccuracyPercent: 70 });
  });

  it('publishes a material plan with its own practice set without claiming equivalent baseline evidence', async () => {
    const exam = { id: examId, teacherId, classId: 'class', className: 'Class', subjectId: 'subject', subjectName: 'Subject', published: true };
    const material = { id, teacherId, subjectId: 'subject', originalName: 'Chương I.pdf', mimeType: 'application/pdf', status: 'READY', purpose: 'COURSE_MATERIAL', deletedAt: null };
    const plan = { id: attemptId, examId, studentId, teacherId, classId: 'class', subjectId: 'subject', objectiveId: id, status: 'DRAFT', version: 1, targetAccuracyPercent: 70, dueAt: null };
    const task = { id: 'task', planId: plan.id, kind: 'MATERIAL', status: 'DRAFT', materialId: material.id, dueAt: null, title: 'Đọc tài liệu', description: '' };
    const practiceTask = { id: 'practice-task', planId: plan.id, kind: 'PRACTICE', status: 'DRAFT', practiceSetId: 'practice-set', dueAt: null, title: 'Bài luyện', description: '' };
    const updateMany = jest.fn().mockResolvedValue({ count: 1 });
    const prisma = {
      learningPlan: { findUnique: jest.fn().mockResolvedValue(plan), findUniqueOrThrow: jest.fn().mockResolvedValue({ ...plan, status: 'ASSIGNED' }), updateMany },
      learningObjective: { findUnique: jest.fn().mockResolvedValue({ id, granularity: 'MATERIAL', key: `material:${material.id}` }) },
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ id }) },
      classTopic: { findMany: jest.fn().mockResolvedValue([]) },
      learningMaterial: { findMany: jest.fn().mockResolvedValue([material]) },
      studyAnalysis: { findUnique: jest.fn().mockResolvedValue({ id: 'analysis', attemptId: null,
        studentId, examId, documentId: material.id, scopeType: 'DOCUMENT' }) },
      studyPracticeSet: { findUnique: jest.fn().mockResolvedValue({ id: 'practice-set', analysisId: 'analysis', questions: [{ objectiveId: id }] }) },
      learningTask: { findMany: jest.fn().mockResolvedValue([task, practiceTask]), update: jest.fn().mockResolvedValue({}) },
      taskProgress: { create: jest.fn().mockResolvedValue({}) },
      learningPlanHistory: { create: jest.fn().mockResolvedValue({}) },
      notification: { create: jest.fn().mockResolvedValue({}) },
      user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Giáo viên' }) },
      $transaction: async (run: (db: unknown) => Promise<unknown>) => run(prisma),
    };
    const evidence = { requireTeacherScope: jest.fn().mockResolvedValue(exam) };
    const service = new LearningPlanService(prisma as unknown as PrismaService, evidence as unknown as StudyEvidenceService);
    const baseline = jest.spyOn(service as never, 'baselineFor');
    await expect(service.publish(plan.id, teacherId, 1)).resolves.toMatchObject({ status: 'ASSIGNED' });
    expect(baseline).not.toHaveBeenCalled();
    const updateCalls = updateMany.mock.calls as unknown as Array<[{ data: { baselineEvidenceId: string | null } }]>;
    expect(updateCalls[0]?.[0].data.baselineEvidenceId).toBeNull();
    const taskCalls = prisma.learningTask.update.mock.calls as unknown as Array<[{ data: { actionUrl: string } }]>;
    expect(taskCalls[0]?.[0].data.actionUrl).toBe(`/student/courses/class/subject?materialId=${material.id}`);
    expect(taskCalls[1]?.[0].data.actionUrl).toBe(`/student/learning-plans/${plan.id}/practice`);
  });

  it('marks a material-only plan complete after its reading task is complete', async () => {
    const update = jest.fn().mockResolvedValue({});
    const prisma = {
      learningPlan: { findUnique: jest.fn().mockResolvedValue({ id, objectiveId: id, status: 'IN_PROGRESS' }), update },
      learningTask: { findMany: jest.fn().mockResolvedValue([{ id: 'task', status: 'ASSIGNED' }]) },
      taskProgress: { findMany: jest.fn().mockResolvedValue([{ taskId: 'task', status: 'COMPLETED' }]) },
      learningObjective: { findUnique: jest.fn().mockResolvedValue({ granularity: 'MATERIAL' }) },
    };
    const service = new LearningPlanService(prisma as unknown as PrismaService, {} as StudyEvidenceService);
    await service['refreshPlanStatus'](prisma as never, id);
    expect(update).toHaveBeenCalledWith({ where: { id }, data: { status: 'COMPLETED' } });
  });

  it('keeps material practice open below the threshold and completes it after a passing retry', async () => {
    const update = jest.fn().mockResolvedValue({});
    const score = { value: 50 };
    const prisma = {
      taskProgress: {
        findMany: jest.fn().mockImplementation(() => Promise.resolve([{ id: 'progress', taskId: 'task', planId: id,
          studentId, status: score.value >= 70 ? 'COMPLETED' : 'IN_PROGRESS', startedAt: new Date() }])),
        update,
      },
      learningTask: {
        findUnique: jest.fn().mockResolvedValue({ id: 'task', status: 'ASSIGNED' }),
        findMany: jest.fn().mockResolvedValue([{ id: 'task', status: 'ASSIGNED' }]),
      },
      learningPlan: {
        findUnique: jest.fn().mockResolvedValue({ id, objectiveId: id, status: 'IN_PROGRESS', targetAccuracyPercent: 70 }),
        update: jest.fn().mockResolvedValue({}),
      },
      learningObjective: { findUnique: jest.fn().mockResolvedValue({ granularity: 'MATERIAL' }) },
      studyPracticeAttempt: { findUnique: jest.fn().mockImplementation(() => Promise.resolve({ score: score.value })) },
    };
    const service = new LearningPlanService(prisma as unknown as PrismaService, {} as StudyEvidenceService);
    await service.recordPracticeCompletion(prisma as never, attemptId, studentId, 'first-attempt');
    expect(update).toHaveBeenLastCalledWith(expect.objectContaining({ data: expect.objectContaining({ status: 'IN_PROGRESS' }) as unknown }));
    score.value = 80;
    await service.recordPracticeCompletion(prisma as never, attemptId, studentId, 'retry-attempt');
    expect(update).toHaveBeenLastCalledWith(expect.objectContaining({ data: expect.objectContaining({ status: 'COMPLETED' }) as unknown }));
    expect(prisma.learningPlan.update).toHaveBeenCalledWith({ where: { id }, data: { status: 'COMPLETED' } });
  });

  it('upgrades an already assigned reading-only material plan with a practice task', async () => {
    const plan = { id, examId, studentId, teacherId, classId: 'class', subjectId: 'subject',
      objectiveId: id, status: 'COMPLETED', version: 2, targetAccuracyPercent: null, dueAt: null };
    const createTask = jest.fn().mockResolvedValue({});
    const createProgress = jest.fn().mockResolvedValue({});
    const updateMany = jest.fn().mockResolvedValue({ count: 1 });
    const prisma = {
      learningPlan: { findUnique: jest.fn().mockResolvedValue(plan), updateMany },
      learningObjective: { findUnique: jest.fn().mockResolvedValue({ id, granularity: 'MATERIAL',
        title: 'Lịch sử.pdf', key: `material:${examId}` }) },
      learningTask: { findMany: jest.fn().mockResolvedValue([{ id: 'read', kind: 'MATERIAL' }]), create: createTask },
      studyPracticeSet: { findUnique: jest.fn().mockResolvedValue({ id: 'practice', studentId,
        analysisId: 'analysis', questions: [{ objectiveId: id }] }) },
      studyAnalysis: { findUnique: jest.fn().mockResolvedValue({ id: 'analysis', examId,
        documentId: examId }) },
      taskProgress: { create: createProgress },
      learningPlanHistory: { create: jest.fn().mockResolvedValue({}) },
      $transaction: async (run: (db: unknown) => Promise<unknown>) => run(prisma),
    };
    const service = new LearningPlanService(prisma as unknown as PrismaService,
      { requireTeacherScope: jest.fn().mockResolvedValue({}) } as unknown as StudyEvidenceService);
    jest.spyOn(service, 'getForTeacher').mockResolvedValue({ id } as never);
    await service.upgradeMaterialPlan(id, teacherId, 'practice');
    expect(updateMany).toHaveBeenCalledWith(expect.objectContaining({
      data: expect.objectContaining({ status: 'IN_PROGRESS', targetAccuracyPercent: 70 }) as unknown,
    }));
    expect(createTask).toHaveBeenCalledWith(expect.objectContaining({
      data: expect.objectContaining({ kind: 'PRACTICE', practiceSetId: 'practice', status: 'ASSIGNED' }) as unknown,
    }));
    expect(createProgress).toHaveBeenCalledTimes(1);
  });

  it('never exposes a draft or another student’s plan', async () => {
    const prisma = {
      learningPlan: { findUnique: jest.fn().mockResolvedValue({ id, studentId, status: 'DRAFT' }) },
    };
    const service = new LearningPlanService(
      prisma as unknown as PrismaService,
      {} as StudyEvidenceService,
    );
    await expect(service.getForStudent(id, studentId)).rejects.toThrow();
    prisma.learningPlan.findUnique.mockResolvedValueOnce({ id, studentId, status: 'ASSIGNED' });
    await expect(service.getForStudent(id, teacherId)).rejects.toThrow();
  });

  it('publishes a cohort per student and reports one delivery failure without hiding successful deliveries', async () => {
    const plans = [
      { id: 'plan-a', studentId: 'student-a', status: 'DRAFT', version: 1 },
      { id: 'plan-b', studentId: 'student-b', status: 'DRAFT', version: 1 },
    ];
    const service = new LearningPlanService(
      {
        learningPlan: { findMany: jest.fn().mockResolvedValue(plans) },
      } as unknown as PrismaService,
      {} as StudyEvidenceService,
    );
    const publish = jest
      .spyOn(service, 'publish')
      .mockResolvedValueOnce({} as never)
      .mockRejectedValueOnce(new BadRequestException('Cần xác nhận mốc ban đầu'));

    await expect(service.publishCohort('cohort', teacherId)).resolves.toEqual({
      cohortId: 'cohort',
      published: ['plan-a'],
      failed: [{ planId: 'plan-b', studentId: 'student-b', reason: 'Cần xác nhận mốc ban đầu' }],
    });
    expect(publish).toHaveBeenNthCalledWith(1, 'plan-a', teacherId, 1);
    expect(publish).toHaveBeenNthCalledWith(2, 'plan-b', teacherId, 1);
  });

  it('marks practice progress complete while leaving the plan waiting for reassessment', async () => {
    const task = { id, planId: examId, status: 'ASSIGNED' };
    const progress = {
      id: studentId,
      taskId: id,
      planId: examId,
      studentId,
      practiceSetId: attemptId,
      status: 'IN_PROGRESS',
      startedAt: new Date(),
    };
    const update = jest.fn<Promise<unknown>, [unknown]>().mockResolvedValue({});
    const prisma = {
      taskProgress: {
        findMany: jest
          .fn()
          .mockResolvedValueOnce([progress])
          .mockResolvedValueOnce([{ ...progress, status: 'COMPLETED' }]),
        update,
      },
      learningTask: {
        findUnique: jest.fn().mockResolvedValue(task),
        findMany: jest.fn().mockResolvedValue([task]),
      },
      learningPlan: {
        findUnique: jest.fn().mockResolvedValue({ id: examId, status: 'IN_PROGRESS' }),
        update: jest.fn().mockResolvedValue({}),
      },
      learningObjective: { findUnique: jest.fn().mockResolvedValue({ granularity: 'TOPIC' }) },
    };
    const service = new LearningPlanService(
      prisma as unknown as PrismaService,
      {} as StudyEvidenceService,
    );
    await service.recordPracticeCompletion(
      prisma as never,
      attemptId,
      studentId,
      '507f1f77bcf86cd799439016',
    );
    const updateArgument: unknown = update.mock.calls[0]?.[0];
    expect(updateArgument).toMatchObject({
      where: { id: studentId },
      data: { status: 'COMPLETED' },
    });
    expect(prisma.learningPlan.update).toHaveBeenCalledWith({
      where: { id: examId },
      data: { status: 'WAITING_REASSESSMENT' },
    });
  });
});
