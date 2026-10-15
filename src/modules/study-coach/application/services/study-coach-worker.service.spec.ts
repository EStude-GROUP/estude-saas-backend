import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import {
  StudyCoachContentGenerator,
  StudyCoachProcessingError,
} from '../../domain/study-coach-processing';
import { validStudyCoachBundle } from '../../study-coach-test.fixture';
import { AiGenerationJobService, ClaimedAiGenerationJob } from './ai-generation-job.service';
import { ContentHashService } from './content-hash.service';
import { DocumentChunkingService } from './document-chunking.service';
import { DocumentExtractionService } from './document-extraction.service';
import { DocumentNormalizationService } from './document-normalization.service';
import { StudyCoachBundlePersistenceService } from './study-coach-bundle-persistence.service';
import { StudyCoachMaterialService } from './study-coach-material.service';
import { StudyCoachOutputValidator } from './study-coach-output-validator.service';
import { StudyCoachWorkerService, classifyProviderError } from './study-coach-worker.service';

const claimedJob: ClaimedAiGenerationJob = {
  id: '507f1f77bcf86cd799439010',
  documentId: '507f1f77bcf86cd799439011',
  ownerStudentId: '507f1f77bcf86cd799439012',
  contentVersion: 1,
  generationVersion: 1,
  attempts: 1,
  leaseToken: 'lease-token',
  leaseOwner: 'worker-a',
};

function setup(
  options: {
    providerError?: Error;
    validationError?: StudyCoachProcessingError;
    bind?: boolean;
    materialBind?: boolean;
  } = {},
) {
  const material = {
    id: claimedJob.documentId,
    ownerId: claimedJob.ownerStudentId,
    subjectId: '507f1f77bcf86cd799439013',
    s3Key: `study-coach/${claimedJob.ownerStudentId}/lesson.pdf`,
    mimeType: 'application/pdf',
    originalName: 'lesson.pdf',
    size: 100,
    contentHash: null,
    contentVersion: 1,
  };
  const prisma = {
    learningMaterial: {
      findFirst: jest.fn().mockResolvedValue(material),
      update: jest.fn().mockResolvedValue(material),
      updateMany: jest.fn().mockResolvedValue({ count: options.materialBind === false ? 0 : 1 }),
    },
    subject: {
      findFirst: jest.fn().mockResolvedValue({ id: material.subjectId, name: 'Sinh học' }),
    },
  } as unknown as PrismaService;
  const storage = {
    getObjectBuffer: jest.fn().mockResolvedValue(Buffer.from('pdf')),
  } as unknown as S3StorageService;
  const materials = {
    validateProcessingObject: jest.fn().mockResolvedValue({ size: 100 }),
  } as unknown as StudyCoachMaterialService;
  const extraction = {
    extract: jest.fn().mockResolvedValue([{ pageNumber: 1, text: 'Năng lượng ánh sáng.' }]),
  } as unknown as DocumentExtractionService;
  const normalization = {
    normalize: jest.fn().mockReturnValue({
      text: 'Năng lượng ánh sáng.',
      pages: [{ pageNumber: 1, text: 'Năng lượng ánh sáng.', startCharacter: 0, endCharacter: 20 }],
    }),
  } as unknown as DocumentNormalizationService;
  const chunks = [
    {
      chunkIndex: 0,
      pageNumber: 1,
      content: 'Năng lượng ánh sáng.',
      startCharacter: 0,
      endCharacter: 20,
    },
  ];
  const chunking = {
    chunk: jest.fn().mockReturnValue(chunks),
  } as unknown as DocumentChunkingService;
  const bindContent = jest.fn().mockResolvedValue(options.bind ?? true);
  const markFailed = jest.fn().mockResolvedValue({ updated: true, terminal: false });
  const jobs = {
    bindContent,
    heartbeat: jest.fn().mockResolvedValue(true),
    markFailed,
  } as unknown as AiGenerationJobService;
  const generate = options.providerError
    ? jest.fn().mockRejectedValue(options.providerError)
    : jest.fn().mockResolvedValue({
        candidate: {},
        provider: 'gemini',
        model: 'test',
        usage: null,
        latencyMs: 2,
      });
  const generator = { generate, getProfile: jest.fn() } as unknown as StudyCoachContentGenerator;
  const validator = {
    validate: options.validationError
      ? jest.fn(() => {
          throw options.validationError!;
        })
      : jest.fn().mockReturnValue(validStudyCoachBundle()),
  } as unknown as StudyCoachOutputValidator;
  const persist = jest.fn().mockResolvedValue({ jobId: claimedJob.id });
  const persistence = {
    persist,
  } as unknown as StudyCoachBundlePersistenceService;
  const worker = new StudyCoachWorkerService(
    prisma,
    storage,
    materials,
    extraction,
    normalization,
    chunking,
    new ContentHashService(),
    jobs,
    generator,
    validator,
    persistence,
  );
  return {
    worker,
    generate,
    markFailed,
    persist,
    bindContent,
  };
}

describe('StudyCoachWorkerService', () => {
  it('runs one AI call and one fenced bundle transaction', async () => {
    const { worker, generate, persist } = setup();
    await worker.processClaimedJob(claimedJob);
    expect(generate).toHaveBeenCalledTimes(1);
    expect(persist).toHaveBeenCalledWith(expect.objectContaining({ leaseToken: 'lease-token' }));
  });

  it('classifies Gemini 429 as retryable and persists no partial bundle', async () => {
    const { worker, markFailed, persist } = setup({
      providerError: new Error('HTTP 429 rate limit'),
    });
    await worker.processClaimedJob(claimedJob);
    expect(markFailed).toHaveBeenCalledWith(
      claimedJob.id,
      claimedJob.leaseToken,
      'AI_RATE_LIMIT',
      true,
      1,
      expect.objectContaining({ failedStage: 'gemini' }),
    );
    expect(persist).not.toHaveBeenCalled();
  });

  it('allows two controlled 429 attempts followed by one successful third attempt', async () => {
    const { worker, markFailed, generate, persist } = setup();
    generate
      .mockRejectedValueOnce(new Error('HTTP 429'))
      .mockRejectedValueOnce(new Error('HTTP 429'));

    await worker.processClaimedJob({ ...claimedJob, attempts: 1, leaseToken: 'token-1' });
    await worker.processClaimedJob({ ...claimedJob, attempts: 2, leaseToken: 'token-2' });
    await worker.processClaimedJob({ ...claimedJob, attempts: 3, leaseToken: 'token-3' });

    expect(generate).toHaveBeenCalledTimes(3);
    expect(markFailed).toHaveBeenCalledTimes(2);
    expect(persist).toHaveBeenCalledTimes(1);
  });

  it('does not retry invalid structured output and persists nothing', async () => {
    const invalid = new StudyCoachProcessingError('INVALID_AI_OUTPUT', 'invalid');
    const { worker, markFailed, persist } = setup({ validationError: invalid });
    await worker.processClaimedJob(claimedJob);
    expect(markFailed).toHaveBeenCalledWith(
      claimedJob.id,
      claimedJob.leaseToken,
      'INVALID_AI_OUTPUT',
      false,
      1,
      expect.objectContaining({ failedStage: 'validation' }),
    );
    expect(persist).not.toHaveBeenCalled();
  });

  it('stops before Gemini when cancellation wins after content binding', async () => {
    const { worker, generate, markFailed, persist } = setup({ materialBind: false });

    await worker.processClaimedJob(claimedJob);

    expect(generate).not.toHaveBeenCalled();
    expect(markFailed).not.toHaveBeenCalled();
    expect(persist).not.toHaveBeenCalled();
  });

  it('lets lease recovery win and prevents the stale worker from finalizing', async () => {
    const { worker, markFailed, generate, persist } = setup({ bind: false });
    await worker.processClaimedJob(claimedJob);
    expect(generate).not.toHaveBeenCalled();
    expect(persist).not.toHaveBeenCalled();
    expect(markFailed).not.toHaveBeenCalled();
  });
});

describe('Study Coach provider failure mapping', () => {
  it.each([
    ['HTTP 429', 'AI_RATE_LIMIT', true],
    ['HTTP 503', 'TEMPORARY_PROVIDER_ERROR', true],
    ['deadline exceeded', 'AI_TIMEOUT', true],
    ['empty structured response', 'INVALID_AI_OUTPUT', false],
  ])('maps %s without a repair call', (message, code, retryable) => {
    expect(classifyProviderError(new Error(message))).toMatchObject({ code, retryable });
  });

  it('does not report a malformed provider request as a credential error', () => {
    const cause = Object.assign(new Error('Request contains an invalid argument.'), { status: 400 });
    expect(classifyProviderError(cause)).toMatchObject({
      code: 'AI_REQUEST_INVALID',
      retryable: false,
    });
  });
});
