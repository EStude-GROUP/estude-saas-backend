import { ExamKind, QuestionOrigin, StudyCoachProcessingStatus } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { validStudyCoachBundle } from '../../study-coach-test.fixture';
import { StudyCoachBundlePersistenceService } from './study-coach-bundle-persistence.service';

const input = {
  jobId: '507f1f77bcf86cd799439010',
  leaseToken: 'lease-token',
  studentId: '507f1f77bcf86cd799439011',
  documentId: '507f1f77bcf86cd799439012',
  documentName: 'lesson.pdf',
  subjectId: '507f1f77bcf86cd799439013',
  subjectName: 'Vật lý',
  contentHash: 'hash',
  contentVersion: 1,
  generationVersion: 1,
  provider: 'gemini',
  model: 'gemini-test',
  usage: { totalTokenCount: 100 },
  latencyMs: 20,
  pageCount: 1,
  processingMetrics: { s3Ms: 1, pdfMs: 1, geminiMs: 10, validationMs: 1, totalMs: 13 },
  bundle: validStudyCoachBundle(),
};

function transactionMock() {
  return {
    knowledgeMap: { create: jest.fn(), update: jest.fn() },
    knowledgeTopic: { createMany: jest.fn() },
    knowledgeConcept: { createMany: jest.fn() },
    knowledgeConceptRelation: { createMany: jest.fn() },
    flashcard: { createMany: jest.fn() },
    question: { createMany: jest.fn() },
    exam: { create: jest.fn().mockResolvedValue({ id: 'exam-id' }) },
    aiGenerationJob: { updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    learningMaterial: { update: jest.fn() },
  };
}

describe('StudyCoachBundlePersistenceService', () => {
  it('maps the validated bundle to shared Study Coach Exam and Question models', async () => {
    const transaction = transactionMock();
    const runTransaction = jest.fn((callback: (value: typeof transaction) => unknown) =>
      callback(transaction),
    );
    const prisma = {
      $transaction: runTransaction,
    } as unknown as PrismaService;
    const service = new StudyCoachBundlePersistenceService(prisma);

    await service.persist(input);

    const questionCalls = transaction.question.createMany.mock.calls as unknown as Array<
      [{ data: Array<Record<string, unknown>> }]
    >;
    const questionData = questionCalls[0][0].data[0];
    expect(questionData).toMatchObject({
      ownerStudentId: input.studentId,
      subjectId: input.subjectId,
      origin: QuestionOrigin.STUDY_COACH_AI,
      generationVersion: 1,
    });
    expect(questionData['subjectId']).not.toBeNull();
    const examCalls = transaction.exam.create.mock.calls as unknown as Array<
      [{ data: Record<string, unknown> }]
    >;
    expect(examCalls[0][0].data).toMatchObject({
      kind: ExamKind.STUDY_COACH,
      ownerStudentId: input.studentId,
      sourceMaterialId: input.documentId,
      questionBankSize: 1,
    });
    const jobCalls = transaction.aiGenerationJob.updateMany.mock.calls as unknown as Array<
      [{ where: { id: string }; data: Record<string, unknown> }]
    >;
    expect(jobCalls.at(-1)?.[0]).toMatchObject({
      where: { id: input.jobId, leaseToken: input.leaseToken },
      data: { status: StudyCoachProcessingStatus.COMPLETED },
    });
  });

  it('never marks a partial bundle completed when question persistence fails', async () => {
    const transaction = transactionMock();
    transaction.question.createMany.mockRejectedValue(new Error('question insert failed'));
    const runTransaction = jest.fn((callback: (value: typeof transaction) => unknown) =>
      callback(transaction),
    );
    const prisma = {
      $transaction: runTransaction,
    } as unknown as PrismaService;
    const service = new StudyCoachBundlePersistenceService(prisma);

    await expect(service.persist(input)).rejects.toThrow('question insert failed');

    expect(transaction.exam.create).not.toHaveBeenCalled();
    expect(transaction.knowledgeMap.update).not.toHaveBeenCalled();
    expect(transaction.aiGenerationJob.updateMany).toHaveBeenCalledTimes(1);
  });
});
