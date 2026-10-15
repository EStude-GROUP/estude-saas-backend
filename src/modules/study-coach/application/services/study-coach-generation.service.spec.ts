import { AiGenerationJobKind, StudyCoachProcessingStatus } from '@prisma/client';
import { ConfigService } from '@nestjs/config';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { PrismaService } from '../../../../database/prisma.service';
import { StudyCoachContentGenerator } from '../../domain/study-coach-processing';
import { AiGenerationJobService } from './ai-generation-job.service';
import { StudyCoachGenerationService } from './study-coach-generation.service';
import { StudyCoachMaterialService } from './study-coach-material.service';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

const student = {
  id: '507f1f77bcf86cd799439011',
  sessionId: 'session',
  accountName: 'student',
  role: UserRole.STUDENT,
  status: UserStatus.ACTIVE,
};
const materialId = '507f1f77bcf86cd799439012';
const jobId = '507f1f77bcf86cd799439013';

function queuedJob(status: StudyCoachProcessingStatus = StudyCoachProcessingStatus.PENDING) {
  return {
    id: jobId,
    documentId: materialId,
    contentVersion: 1,
    generationVersion: 1,
    status,
    errorCode: null,
    retryable: false,
    attempts: 0,
    createdAt: new Date(),
    startedAt: null,
    completedAt: null,
    updatedAt: new Date(),
  };
}

function setup(existing: ReturnType<typeof queuedJob> | null = null) {
  const material = {
    id: materialId,
    ownerId: student.id,
    subjectId: '507f1f77bcf86cd799439014',
    s3Key: `study-coach/${student.id}/lesson.pdf`,
    mimeType: 'application/pdf',
    originalName: 'lesson.pdf',
    size: 100,
    contentHash: null,
    contentVersion: 1,
  };
  const materialUpdate = jest.fn().mockResolvedValue(material);
  const materialUpdateMany = jest.fn().mockResolvedValue({ count: 1 });
  const jobUpdateMany = jest.fn().mockResolvedValue({ count: 1 });
  const activeJob = {
    ...queuedJob(StudyCoachProcessingStatus.PROCESSING),
    kind: AiGenerationJobKind.CONTENT_BUNDLE,
    ownerStudentId: student.id,
  };
  const prismaDelegate = {
    subject: { findFirst: jest.fn().mockResolvedValue({ id: material.subjectId }) },
    knowledgeMap: { findFirst: jest.fn().mockResolvedValue(null) },
    learningMaterial: {
      update: materialUpdate,
      updateMany: materialUpdateMany,
    },
    aiGenerationJob: {
      findFirst: jest.fn().mockResolvedValue(activeJob),
      updateMany: jobUpdateMany,
      findUnique: jest
        .fn()
        .mockResolvedValue({ ...activeJob, status: StudyCoachProcessingStatus.CANCELLED }),
    },
  };
  const prisma = {
    ...prismaDelegate,
    $transaction: jest.fn((callback: (tx: typeof prismaDelegate) => unknown) =>
      Promise.resolve(callback(prismaDelegate)),
    ),
  } as unknown as PrismaService;
  const validateProcessingObject = jest.fn().mockResolvedValue({
    size: 100,
    contentType: 'application/pdf',
    etag: 'etag',
    versionId: null,
    lastModified: new Date('2026-01-01T00:00:00Z'),
  });
  const materials = {
    requireReady: jest.fn().mockResolvedValue(material),
    requireOwned: jest.fn().mockResolvedValue(material),
    validateProcessingObject,
  } as unknown as StudyCoachMaterialService;
  const createOrGetPending = jest.fn().mockResolvedValue(queuedJob());
  const findOwned = jest.fn();
  const restartTerminal = jest.fn().mockResolvedValue(queuedJob());
  const jobs = {
    findForSource: jest.fn().mockResolvedValue(existing),
    createOrGetPending,
    findOwned,
    restartTerminal,
  } as unknown as AiGenerationJobService;
  const generate = jest.fn();
  const generator = {
    getProfile: () => ({
      provider: 'gemini',
      model: 'gemini-test',
      promptVersion: 'prompt-v1',
      schemaVersion: '1',
    }),
    generate,
  } as unknown as StudyCoachContentGenerator;
  return {
    service: new StudyCoachGenerationService(
      prisma,
      new StudyCoachOwnershipService(),
      materials,
      jobs,
      generator,
      { get: () => 'configured-test-key' } as unknown as ConfigService,
    ),
    prisma,
    materials,
    jobs,
    generator,
    validateProcessingObject,
    createOrGetPending,
    findOwned,
    restartTerminal,
    generate,
    materialUpdate,
    materialUpdateMany,
    jobUpdateMany,
  };
}

describe('StudyCoachGenerationService async enqueue', () => {
  it('returns a durable queued job without downloading PDF or calling Gemini', async () => {
    const { service, validateProcessingObject, generate } = setup();
    const result = await service.process(student, materialId);

    expect(result).toMatchObject({ jobId, status: StudyCoachProcessingStatus.PENDING });
    expect(validateProcessingObject).toHaveBeenCalledTimes(1);
    expect(generate).not.toHaveBeenCalled();
  });

  it('reuses the current source job and creates no second logical generation', async () => {
    const current = queuedJob(StudyCoachProcessingStatus.PROCESSING);
    const { service, createOrGetPending, materialUpdate } = setup(current);

    const results = await Promise.all([
      service.process(student, materialId),
      service.process(student, materialId),
      service.process(student, materialId),
    ]);

    expect(results.every(({ jobId: id }) => id === jobId)).toBe(true);
    expect(createOrGetPending).not.toHaveBeenCalled();
    expect(materialUpdate).not.toHaveBeenCalled();
  });

  it('does not expose a job belonging to another student', async () => {
    const { service, findOwned } = setup();
    findOwned.mockResolvedValue(null);
    await expect(service.getJob(student, jobId)).rejects.toThrow(
      'Không tìm thấy AI generation job',
    );
  });

  it('cancels an owned active job and clears its worker lease atomically', async () => {
    const { service, jobUpdateMany, materialUpdateMany } = setup();

    const result = await service.cancel(student, materialId);

    expect(result).toMatchObject({ jobId, status: StudyCoachProcessingStatus.CANCELLED });
    const [[jobUpdate]] = jobUpdateMany.mock.calls as unknown as Array<
      [{ data: Record<string, unknown> }]
    >;
    expect(jobUpdate.data).toMatchObject({
      status: StudyCoachProcessingStatus.CANCELLED,
      errorCode: 'USER_CANCELLED',
      leaseToken: null,
    });
    const [[materialUpdate]] = materialUpdateMany.mock.calls as unknown as Array<
      [{ where: { ownerId: string }; data: Record<string, unknown> }]
    >;
    expect(materialUpdate.where.ownerId).toBe(student.id);
    expect(materialUpdate.data).toMatchObject({
      processingStatus: StudyCoachProcessingStatus.CANCELLED,
    });
  });

  it('requeues a cancelled source instead of returning a permanently cancelled job', async () => {
    const { service, restartTerminal, materialUpdate } = setup(
      queuedJob(StudyCoachProcessingStatus.CANCELLED),
    );

    const result = await service.process(student, materialId);

    expect(restartTerminal).toHaveBeenCalledWith(jobId, student.id);
    const [[update]] = materialUpdate.mock.calls as unknown as Array<
      [{ data: Record<string, unknown> }]
    >;
    expect(update.data).toMatchObject({ processingStatus: StudyCoachProcessingStatus.PROCESSING });
    expect(result.status).toBe(StudyCoachProcessingStatus.PENDING);
  });
});
