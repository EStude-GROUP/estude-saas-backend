import { randomBytes } from 'node:crypto';
import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  NotFoundException,
} from '@nestjs/common';
import { Prisma, PrismaClient } from '@prisma/client';
import { PrismaService } from '../src/database/prisma.service';
import { prepareStudyEvidenceIndexes } from '../src/database/migrations/study-evidence-indexes';
import { StudyEvidenceService } from '../src/modules/assessment/application/services/study-evidence.service';
import { StudyPracticeAttemptService } from '../src/modules/assessment/application/services/study-practice-attempt.service';
import { AssignedExamRecord } from '../src/modules/assessment/domain/assigned-exam';
import { objectIdFor, objectiveIdentity } from '../src/modules/assessment/domain/learning-evidence';

// Require an explicit disposable LOCAL replica set. Never connect to the app's DATABASE_URL.
const supplied = process.env.STUDY_EVIDENCE_TEST_URL;
const integration = supplied ? describe : describe.skip;
const oid = () => randomBytes(12).toString('hex');
const asJson = (value: unknown) => JSON.parse(JSON.stringify(value)) as Prisma.InputJsonValue;

integration('Update 01 evidence on MongoDB transactions', () => {
  let prisma: PrismaClient;
  let evidence: StudyEvidenceService;
  let practice: StudyPracticeAttemptService;
  let exam: AssignedExamRecord;
  let set: Prisma.StudyPracticeSetGetPayload<object>;
  const studentId = oid();
  const teacherId = oid();
  const classId = oid();
  const subjectId = oid();
  const questionId = oid();
  const topicId = oid();
  const objective = objectiveIdentity(
    { classId, subjectId },
    { questionId, topicId, topicName: 'Phân số' },
  );
  const question = {
    questionId,
    objectiveId: objective.id,
    topicId,
    topicName: 'Phân số',
    content: 'Nội dung gốc',
    explanation: 'Giải thích gốc',
    type: 'SINGLE_CHOICE',
    difficulty: 'EASY',
    points: 1,
    order: 1,
    snapshotVersion: 1,
    options: [
      { id: 'a', label: 'A', text: 'Đúng' },
      { id: 'b', label: 'B', text: 'Sai' },
    ],
    correctOptionIds: ['a'],
  };

  beforeAll(async () => {
    const url = new URL(supplied!);
    if (!['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname))
      throw new Error('Integration tests require a local disposable MongoDB');
    url.pathname = `/estude_evidence_test_${randomBytes(8).toString('hex')}`;
    prisma = new PrismaClient({ datasourceUrl: url.toString() });
    await prisma.$connect();
    expect((await prepareStudyEvidenceIndexes(prisma)).every((i) => i.status === 'MISSING')).toBe(
      true,
    );
    await prepareStudyEvidenceIndexes(prisma, true);
    expect(
      (await prepareStudyEvidenceIndexes(prisma, true)).every((i) => i.status === 'READY'),
    ).toBe(true);
    // Source collections must exist before the first multi-document MongoDB transaction.
    for (const collection of ['study_practice_sets', 'study_analyses', 'exam_attempts']) {
      await prisma.$runCommandRaw({ create: collection });
    }
    await prisma.schoolClass.create({
      data: { id: classId, academicYearId: oid(), code: 'T', name: 'Lớp T' },
    });
    await prisma.subject.create({ data: { id: subjectId, code: 'M', name: 'Toán' } });
    await prisma.subjectTeacherAssignment.create({ data: { teacherId, classId, subjectId } });
    await prisma.classStudentEnrollment.create({ data: { studentId, classId } });
    exam = (await prisma.exam.create({
      data: {
        teacherId,
        subjectId,
        subjectName: 'Toán',
        classId,
        className: 'Lớp T',
        title: 'Kiểm tra gốc',
        published: true,
        status: 'ENDED',
        questions: [],
        settings: {},
        totalPoints: 1,
      },
    })) as AssignedExamRecord;
    evidence = new StudyEvidenceService(prisma as PrismaService);
    practice = new StudyPracticeAttemptService(prisma as PrismaService, evidence);
    await prisma.learningObjective.create({ data: objective });
    const analysis = await prisma.studyAnalysis.create({
      data: { examId: exam.id, studentId, report: {} },
    });
    set = await prisma.studyPracticeSet.create({
      data: {
        analysisId: analysis.id,
        studentId,
        answers: [],
        attemptStorageVersion: 1,
        questions: asJson([{ ...question, id: questionId, sourceType: 'TEACHER_MATERIAL' }]),
      },
    });
  });
  afterAll(async () => {
    if (prisma) {
      await prisma.$runCommandRaw({ dropDatabase: 1 });
      await prisma.$disconnect();
    }
  });

  it('freezes submissions, persists hint usage and makes concurrent retry idempotent', async () => {
    const initial = await practice.present(set);
    expect(initial.questions[0]).not.toHaveProperty('correctOptionIds');
    expect(initial.questions[0]).not.toHaveProperty('explanation');
    await expect(
      practice.submit(set.id, studentId, { attemptId: initial.attemptId, answers: [] }),
    ).rejects.toBeInstanceOf(BadRequestException);
    await practice.start(set.id, studentId, initial.attemptId, 'EASY');
    await expect(practice.getAttempt(set.id, oid(), initial.attemptId)).rejects.toBeInstanceOf(
      ForbiddenException,
    );
    const hint = await practice.hint(set.id, studentId, questionId, initial.attemptId);
    expect(hint).not.toHaveProperty('correctOptionIds');
    const [first, replay] = await Promise.all([
      practice.submit(set.id, studentId, {
        attemptId: initial.attemptId,
        answers: [{ questionId, selectedOptionIds: ['b'] }],
      }),
      practice.submit(set.id, studentId, {
        attemptId: initial.attemptId,
        answers: [{ questionId, selectedOptionIds: ['b'] }],
      }),
    ]);
    expect(first.score).toBe(0);
    expect(replay.score).toBe(0);
    expect(first.assistance).toBe('SYSTEM_HINTS_USED');
    expect(
      (
        await practice.submit(set.id, studentId, {
          attemptId: initial.attemptId,
          answers: [{ questionId, selectedOptionIds: ['a'] }],
        })
      ).score,
    ).toBe(0);
    await prisma.studyPracticeSet.update({
      where: { id: set.id },
      data: {
        questions: asJson([
          { ...question, id: questionId, content: 'Nội dung đã đổi', correctOptionIds: ['b'] },
        ]),
      },
    });
    const [next, nextReplay] = await Promise.all([
      practice.retry(set.id, studentId, initial.attemptId),
      practice.retry(set.id, studentId, initial.attemptId),
    ]);
    expect(next.attemptId).toBe(nextReplay.attemptId);
    expect(next.attemptNumber).toBe(2);
    expect(await prisma.studyPracticeAttempt.count({ where: { practiceSetId: set.id } })).toBe(2);
    await expect(
      practice.submit(set.id, studentId, { attemptId: initial.attemptId, answers: [] }),
    ).rejects.toBeInstanceOf(ConflictException);
    const historical = await practice.getAttempt(set.id, studentId, initial.attemptId);
    expect(historical.questions[0].content).toBe('Nội dung gốc');
    expect(historical.questions[0].correctOptionIds).toEqual(['a']);
    expect(historical.score).toBe(0);
    expect(historical.questions[0].sourceType).toBe('TEACHER_MATERIAL');
    await practice.start(set.id, studentId, next.attemptId, 'HARD');
    await expect(
      practice.hint(set.id, studentId, questionId, next.attemptId),
    ).rejects.toBeInstanceOf(BadRequestException);
    const second = await practice.submit(set.id, studentId, {
      attemptId: next.attemptId,
      answers: [{ questionId, selectedOptionIds: ['b'] }],
    });
    expect(second.score).toBe(100);
    expect(second.attemptHistory).toHaveLength(2);
    expect((await practice.retry(set.id, studentId, initial.attemptId)).status).toBe('SUBMITTED');
  });

  it('registers scoped objectives for new practice derived from legacy exams without historical snapshots', async () => {
    const sourceQuestionId = oid();
    const identity = objectiveIdentity(exam, {
      questionId: sourceQuestionId,
      topicName: 'Chưa có chủ đề',
    });
    await evidence.registerObjectives(exam, [
      { questionId: sourceQuestionId, topicName: 'Chưa có chủ đề' },
    ]);
    const analysis = await prisma.studyAnalysis.create({
      data: { examId: exam.id, studentId, report: {} },
    });
    const generatedId = oid();
    const generated = await prisma.studyPracticeSet.create({
      data: {
        analysisId: analysis.id,
        studentId,
        answers: [],
        attemptStorageVersion: 1,
        questions: asJson([
          { ...question, id: generatedId, objectiveId: identity.id, topicId: undefined },
        ]),
      },
    });
    const initial = await practice.present(generated);
    await practice.start(generated.id, studentId, initial.attemptId, 'EASY');
    const submitted = await practice.submit(generated.id, studentId, {
      attemptId: initial.attemptId,
      answers: [{ questionId: generatedId, selectedOptionIds: ['a'] }],
    });
    expect(submitted.score).toBe(100);
    expect(
      (
        await prisma.assessmentEvidence.findFirstOrThrow({
          where: { sourceAttemptId: initial.attemptId },
        })
      ).objectiveId,
    ).toBe(identity.id);
  });

  it('preserves the remaining legacy result once without inventing older attempts', async () => {
    const analysis = await prisma.studyAnalysis.create({
      data: { examId: exam.id, studentId, report: {} },
    });
    const legacy = await prisma.studyPracticeSet.create({
      data: {
        analysisId: analysis.id,
        studentId,
        questions: asJson([{ ...question, id: questionId }]),
        answers: asJson([{ questionId, selectedOptionIds: ['a'] }]),
        status: 'SUBMITTED',
        score: 100,
        correctCount: 1,
        submittedAt: new Date(),
      },
    });
    const a = await practice.preserveRemainingResult(legacy, exam);
    const b = await practice.preserveRemainingResult(legacy, exam);
    expect(a.id).toBe(b.id);
    expect(a.legacy).toBe(true);
    expect(a.assistance).toBe('UNKNOWN');
    expect(a.score).toBe(100);
    expect(await prisma.studyPracticeAttempt.count({ where: { practiceSetId: legacy.id } })).toBe(
      1,
    );
    expect(
      (await prisma.studyPracticeSet.findUniqueOrThrow({ where: { id: legacy.id } })).answers,
    ).toEqual(legacy.answers);
  });

  async function examAttempt(snapshot: unknown = [question], selected = 'b') {
    return prisma.examAttempt.create({
      data: {
        examId: exam.id,
        studentId,
        studentName: 'Học sinh',
        status: 'SUBMITTED',
        submittedAt: new Date(),
        answers: asJson([{ questionId, selectedOptionIds: [selected] }]),
        questionSnapshot: asJson(snapshot),
      },
    });
  }

  it('teacher captures evidence without AI, pins a baseline and records explicit changes', async () => {
    const source = await examAttempt();
    const [list, parallel] = await Promise.all([
      evidence.listForTeacher(exam.id, studentId, teacherId),
      evidence.listForTeacher(exam.id, studentId, teacherId),
    ]);
    expect(parallel.items.length).toBe(list.items.length);
    const original = list.items.find((e) => e.sourceAttemptId === source.id)!;
    expect(original.baselineEligible).toBe(true);
    expect(original.accuracy).toBe(0);
    const baseline = await evidence.selectBaseline(exam.id, studentId, teacherId, {
      evidenceId: original.id,
      reason: 'Trước hỗ trợ',
      expectedVersion: 0,
    });
    expect(baseline.version).toBe(1);
    const newer = await examAttempt([question], 'a');
    const after = await evidence.listForTeacher(exam.id, studentId, teacherId);
    expect(after.baselines.find((b) => b.id === baseline.id)?.evidenceId).toBe(original.id);
    const nextEvidence = after.items.find((e) => e.sourceAttemptId === newer.id)!;
    await expect(
      evidence.selectBaseline(exam.id, studentId, teacherId, {
        evidenceId: nextEvidence.id,
        reason: 'Đổi mốc',
        expectedVersion: 0,
      }),
    ).rejects.toBeInstanceOf(ConflictException);
    const changed = await evidence.selectBaseline(exam.id, studentId, teacherId, {
      evidenceId: nextEvidence.id,
      reason: 'Đổi mốc có lý do',
      expectedVersion: 1,
    });
    expect(changed.version).toBe(2);
    expect(
      await prisma.baselineSelectionHistory.count({ where: { selectionId: baseline.id } }),
    ).toBe(2);
    await expect(evidence.listForTeacher(exam.id, studentId, oid())).rejects.toBeInstanceOf(
      NotFoundException,
    );
    await prisma.subjectTeacherAssignment.updateMany({
      where: { teacherId },
      data: { isActive: false },
    });
    await expect(evidence.listForTeacher(exam.id, studentId, teacherId)).rejects.toBeInstanceOf(
      ForbiddenException,
    );
    await prisma.subjectTeacherAssignment.updateMany({
      where: { teacherId },
      data: { isActive: true },
    });
  });

  it('rejects partial grading, damaged/legacy snapshots and practice as trusted baselines', async () => {
    const legacy = await examAttempt([
      { ...question, snapshotVersion: undefined, objectiveId: undefined, topicId: undefined },
    ]);
    const partial = await examAttempt([
      question,
      { ...question, questionId: oid(), type: 'ESSAY', correctOptionIds: [], options: [] },
    ]);
    const damaged = await examAttempt([{ ...question, correctOptionIds: ['unknown'] }]);
    const list = await evidence.listForTeacher(exam.id, studentId, teacherId);
    expect(list.missingSnapshotAttemptIds).toContain(damaged.id);
    for (const item of list.items.filter(
      (e) => [legacy.id, partial.id].includes(e.sourceAttemptId) || e.source === 'STUDY_PRACTICE',
    )) {
      expect(item.baselineEligible).toBe(false);
      await expect(
        evidence.selectBaseline(exam.id, studentId, teacherId, {
          evidenceId: item.id,
          reason: 'Không hợp lệ',
          expectedVersion: 0,
        }),
      ).rejects.toBeInstanceOf(BadRequestException);
    }
    const count = await prisma.assessmentEvidence.count();
    await evidence.listForTeacher(exam.id, studentId, teacherId);
    expect(await prisma.assessmentEvidence.count()).toBe(count);
    expect(objectIdFor(['baseline', studentId, objective.id])).toHaveLength(24);
  });
});
