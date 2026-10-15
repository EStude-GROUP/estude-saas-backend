import { AiGenerationJobKind, StudyCoachProcessingStatus } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { AiGenerationJobService } from './ai-generation-job.service';

const input = {
  kind: AiGenerationJobKind.CONTENT_BUNDLE,
  documentId: '507f1f77bcf86cd799439011',
  ownerStudentId: '507f1f77bcf86cd799439012',
  contentHash: 'content-hash',
  contentVersion: 1,
  generationVersion: 1,
  promptVersion: 'content-v1',
  schemaVersion: '1',
  provider: 'gemini',
  model: 'gemini-test',
  generationProfile: { questionCount: 30, language: 'vi' },
};

describe('AiGenerationJobService foundation', () => {
  it('builds the same key for semantically identical generation profiles', () => {
    const service = new AiGenerationJobService({} as PrismaService);
    const first = service.buildIdempotencyKey(input);
    const second = service.buildIdempotencyKey({
      ...input,
      generationProfile: { language: 'vi', questionCount: 30 },
    });
    expect(second).toBe(first);
  });

  it('changes the key when the content version changes', () => {
    const service = new AiGenerationJobService({} as PrismaService);
    expect(service.buildIdempotencyKey({ ...input, contentVersion: 2 })).not.toBe(
      service.buildIdempotencyKey(input),
    );
  });

  it('does not include the allocated bundle version in input idempotency', () => {
    const service = new AiGenerationJobService({} as PrismaService);
    expect(service.buildIdempotencyKey({ ...input, generationVersion: 2 })).toBe(
      service.buildIdempotencyKey(input),
    );
  });

  it('uses an atomic upsert on the unique idempotency key', async () => {
    const upsert = jest.fn().mockResolvedValue({ id: 'job-id' });
    const service = new AiGenerationJobService({
      aiGenerationJob: { upsert },
    } as unknown as PrismaService);

    await service.createOrGetPending(input);

    const [upsertCall] = upsert.mock.calls as unknown as Array<
      [
        {
          where: { idempotencyKey: string };
          update: Record<string, never>;
          create: Record<string, unknown>;
        },
      ]
    >;
    expect(upsertCall[0].where).toEqual({
      idempotencyKey: service.buildIdempotencyKey(input),
    });
    expect(upsertCall[0].update).toEqual({});
    expect(upsertCall[0].create).toMatchObject({
      status: StudyCoachProcessingStatus.PENDING,
      documentId: input.documentId,
      contentVersion: 1,
      ownerStudentId: input.ownerStudentId,
      schemaVersion: '1',
      provider: 'gemini',
      model: 'gemini-test',
    });
  });

  it('uses an atomic state update so only one concurrent executor claims a job', async () => {
    const pending = {
      id: 'job-id',
      status: StudyCoachProcessingStatus.PENDING,
      retryable: false,
      attempts: 0,
    };
    const updateMany = jest
      .fn()
      .mockResolvedValueOnce({ count: 1 })
      .mockResolvedValueOnce({ count: 0 })
      .mockResolvedValueOnce({ count: 0 });
    const prisma = {
      aiGenerationJob: {
        findUnique: jest.fn().mockResolvedValue(pending),
        updateMany,
        findUniqueOrThrow: jest.fn().mockResolvedValue({
          ...pending,
          status: StudyCoachProcessingStatus.PROCESSING,
          attempts: 1,
        }),
      },
    } as unknown as PrismaService;
    const service = new AiGenerationJobService(prisma);

    const first = await service.claim('job-id');
    const second = await service.claim('job-id');
    const third = await service.claim('job-id');

    expect(first.claimed).toBe(true);
    expect(second.claimed).toBe(false);
    expect(third.claimed).toBe(false);
    expect(updateMany).toHaveBeenCalledTimes(3);
  });

  it('heartbeats only the current unexpired fencing token', async () => {
    const updateMany = jest.fn().mockResolvedValue({ count: 0 });
    const service = new AiGenerationJobService({
      aiGenerationJob: { updateMany },
    } as unknown as PrismaService);
    expect(await service.heartbeat('job-id', 'stale-token', 'worker-a')).toBe(false);
    const [[heartbeatCall]] = updateMany.mock.calls as unknown as Array<
      [
        {
          where: {
            leaseToken: string;
            leaseOwner: string;
            leaseUntil: { gt: Date };
          };
        },
      ]
    >;
    expect(heartbeatCall.where.leaseToken).toBe('stale-token');
    expect(heartbeatCall.where.leaseOwner).toBe('worker-a');
    expect(heartbeatCall.where.leaseUntil.gt).toBeInstanceOf(Date);
  });

  it('schedules transient attempts one and two but exhausts attempt three', async () => {
    const updateMany = jest.fn().mockResolvedValue({ count: 1 });
    const service = new AiGenerationJobService({
      aiGenerationJob: { updateMany },
    } as unknown as PrismaService);
    const first = await service.markFailed('job-id', 'token-1', 'AI_RATE_LIMIT', true, 1);
    const second = await service.markFailed('job-id', 'token-2', 'AI_RATE_LIMIT', true, 2);
    const third = await service.markFailed('job-id', 'token-3', 'AI_RATE_LIMIT', true, 3);

    expect(first.terminal).toBe(false);
    expect(second.terminal).toBe(false);
    expect(third.terminal).toBe(true);
    const calls = updateMany.mock.calls as unknown as Array<[{ data: Record<string, unknown> }]>;
    expect(calls[2][0].data).toMatchObject({
      errorCode: 'AI_RATE_LIMIT',
      retryable: false,
      nextAttemptAt: null,
    });
  });

  it('stops immediately after a permanent failure', async () => {
    const updateMany = jest.fn().mockResolvedValue({ count: 1 });
    const service = new AiGenerationJobService({
      aiGenerationJob: { updateMany },
    } as unknown as PrismaService);
    const failed = await service.markFailed('job-id', 'token', 'INVALID_AI_OUTPUT', false, 1);
    expect(failed.terminal).toBe(true);
    const calls = updateMany.mock.calls as unknown as Array<[{ data: Record<string, unknown> }]>;
    expect(calls[0][0].data).toMatchObject({
      errorCode: 'INVALID_AI_OUTPUT',
      retryable: false,
    });
  });

  it('restarts only a cancelled or terminal failed job and clears stale execution state', async () => {
    const updateMany = jest.fn().mockResolvedValue({ count: 1 });
    const findFirst = jest.fn().mockResolvedValue({
      id: 'job-id',
      status: StudyCoachProcessingStatus.PENDING,
    });
    const service = new AiGenerationJobService({
      aiGenerationJob: { updateMany, findFirst },
    } as unknown as PrismaService);

    const restarted = await service.restartTerminal('job-id', input.ownerStudentId);

    expect(restarted).toMatchObject({ status: StudyCoachProcessingStatus.PENDING });
    const [[restartCall]] = updateMany.mock.calls as unknown as Array<
      [{ where: { ownerStudentId: string }; data: Record<string, unknown> }]
    >;
    expect(restartCall.where.ownerStudentId).toBe(input.ownerStudentId);
    expect(restartCall.data).toMatchObject({
      status: StudyCoachProcessingStatus.PENDING,
      attempts: 0,
      leaseToken: null,
      errorCode: null,
    });
  });
});
