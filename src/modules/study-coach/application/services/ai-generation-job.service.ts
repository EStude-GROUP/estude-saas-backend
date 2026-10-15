import { Injectable } from '@nestjs/common';
import { AiGenerationJobKind, StudyCoachProcessingStatus } from '@prisma/client';
import { createHash, randomUUID } from 'node:crypto';
import { PrismaService } from '../../../../database/prisma.service';
import {
  studyCoachJobLeaseMs,
  studyCoachMaxJobAttempts,
  studyCoachRetryDelayMs,
  StudyCoachProcessingError,
} from '../../domain/study-coach-processing';

export interface CreateAiGenerationJobInput {
  kind: AiGenerationJobKind;
  documentId: string;
  ownerStudentId: string;
  contentHash: string;
  sourceFingerprint?: string;
  contentVersion: number;
  generationVersion: number;
  promptVersion: string;
  schemaVersion: string;
  provider: string;
  model: string;
  generationProfile: unknown;
}

export interface ClaimedAiGenerationJob {
  id: string;
  documentId: string;
  ownerStudentId: string | null;
  contentVersion: number;
  generationVersion: number;
  attempts: number;
  leaseToken: string;
  leaseOwner: string;
}

export function stableSerialize(value: unknown): string {
  if (Array.isArray(value)) return `[${value.map(stableSerialize).join(',')}]`;
  if (value && typeof value === 'object') {
    const record = value as Record<string, unknown>;
    return `{${Object.keys(record)
      .sort()
      .map((key) => `${JSON.stringify(key)}:${stableSerialize(record[key])}`)
      .join(',')}}`;
  }
  return JSON.stringify(value) ?? 'null';
}

@Injectable()
export class AiGenerationJobService {
  constructor(private readonly prisma: PrismaService) {}

  buildIdempotencyKey(input: CreateAiGenerationJobInput): string {
    return createHash('sha256')
      .update(
        JSON.stringify({
          kind: input.kind,
          documentId: input.documentId,
          contentHash: input.contentHash,
          sourceFingerprint: input.sourceFingerprint ?? input.contentHash,
          contentVersion: input.contentVersion,
          promptVersion: input.promptVersion,
          schemaVersion: input.schemaVersion,
          provider: input.provider,
          model: input.model,
          generationProfile: stableSerialize(input.generationProfile),
        }),
      )
      .digest('hex');
  }

  createOrGetPending(input: CreateAiGenerationJobInput) {
    const idempotencyKey = this.buildIdempotencyKey(input);
    const generationProfileHash = createHash('sha256')
      .update(stableSerialize(input.generationProfile))
      .digest('hex');
    return this.prisma.aiGenerationJob.upsert({
      where: { idempotencyKey },
      update: {},
      create: {
        kind: input.kind,
        documentId: input.documentId,
        ownerStudentId: input.ownerStudentId,
        contentHash: input.contentHash,
        sourceFingerprint: input.sourceFingerprint ?? input.contentHash,
        contentVersion: input.contentVersion,
        generationVersion: input.generationVersion,
        promptVersion: input.promptVersion,
        schemaVersion: input.schemaVersion,
        provider: input.provider,
        model: input.model,
        generationProfileHash,
        idempotencyKey,
        status: StudyCoachProcessingStatus.PENDING,
        nextAttemptAt: new Date(),
      },
    });
  }

  async claim(id: string, workerId = 'inline-test-worker', now = new Date()) {
    const leaseToken = randomUUID();
    const leaseUntil = new Date(now.getTime() + studyCoachJobLeaseMs());
    const claimed = await this.prisma.aiGenerationJob.updateMany({
      where: {
        id,
        kind: AiGenerationJobKind.CONTENT_BUNDLE,
        attempts: { lt: studyCoachMaxJobAttempts() },
        OR: [
          { status: StudyCoachProcessingStatus.PENDING },
          {
            status: StudyCoachProcessingStatus.FAILED,
            retryable: true,
            OR: [
              { nextAttemptAt: null },
              { nextAttemptAt: { isSet: false } },
              { nextAttemptAt: { lte: now } },
            ],
          },
          { status: StudyCoachProcessingStatus.PROCESSING, leaseUntil: { lt: now } },
        ],
      },
      data: {
        status: StudyCoachProcessingStatus.PROCESSING,
        attempts: { increment: 1 },
        startedAt: now,
        leaseUntil,
        leaseOwner: workerId,
        leaseToken,
        heartbeatAt: now,
        nextAttemptAt: null,
        retryable: false,
        errorCode: null,
      },
    });
    const job = await this.prisma.aiGenerationJob.findUnique({ where: { id } });
    if (!job) throw new StudyCoachProcessingError('INVALID_DOCUMENT', 'AI job không tồn tại.');
    return { claimed: claimed.count === 1, job };
  }

  async claimNext(workerId: string, now = new Date()): Promise<ClaimedAiGenerationJob | null> {
    for (let scan = 0; scan < 10; scan += 1) {
      const candidate = await this.prisma.aiGenerationJob.findFirst({
        where: {
          kind: AiGenerationJobKind.CONTENT_BUNDLE,
          attempts: { lt: studyCoachMaxJobAttempts() },
          OR: [
            { status: StudyCoachProcessingStatus.PENDING },
            {
              status: StudyCoachProcessingStatus.FAILED,
              retryable: true,
              OR: [
                { nextAttemptAt: null },
                { nextAttemptAt: { isSet: false } },
                { nextAttemptAt: { lte: now } },
              ],
            },
            { status: StudyCoachProcessingStatus.PROCESSING, leaseUntil: { lt: now } },
          ],
        },
        orderBy: [{ nextAttemptAt: 'asc' }, { createdAt: 'asc' }],
        select: { id: true },
      });
      if (!candidate) return null;
      const result = await this.claim(candidate.id, workerId, now);
      if (result.claimed && result.job.leaseToken && result.job.leaseOwner) {
        return result.job as ClaimedAiGenerationJob;
      }
    }
    return null;
  }

  async heartbeat(id: string, leaseToken: string, workerId: string, now = new Date()) {
    const result = await this.prisma.aiGenerationJob.updateMany({
      where: {
        id,
        status: StudyCoachProcessingStatus.PROCESSING,
        leaseToken,
        leaseOwner: workerId,
        leaseUntil: { gt: now },
      },
      data: {
        heartbeatAt: now,
        leaseUntil: new Date(now.getTime() + studyCoachJobLeaseMs()),
      },
    });
    return result.count === 1;
  }

  async bindContent(id: string, leaseToken: string, contentHash: string, contentVersion: number) {
    const result = await this.prisma.aiGenerationJob.updateMany({
      where: { id, status: StudyCoachProcessingStatus.PROCESSING, leaseToken },
      data: { contentHash, contentVersion },
    });
    return result.count === 1;
  }

  async markFailed(
    id: string,
    leaseToken: string,
    errorCode: string,
    retryable: boolean,
    attempt: number,
    processingMetrics?: Record<string, number | string>,
    now = new Date(),
  ) {
    const willRetry = retryable && attempt < studyCoachMaxJobAttempts();
    const result = await this.prisma.aiGenerationJob.updateMany({
      where: { id, status: StudyCoachProcessingStatus.PROCESSING, leaseToken },
      data: {
        status: StudyCoachProcessingStatus.FAILED,
        errorCode,
        retryable: willRetry,
        ...(processingMetrics ? { processingMetrics } : {}),
        nextAttemptAt: willRetry ? new Date(now.getTime() + studyCoachRetryDelayMs(attempt)) : null,
        leaseUntil: null,
        leaseOwner: null,
        leaseToken: null,
        heartbeatAt: null,
      },
    });
    return { updated: result.count === 1, terminal: !willRetry };
  }

  findOwned(id: string, ownerStudentId: string) {
    return this.prisma.aiGenerationJob.findFirst({ where: { id, ownerStudentId } });
  }

  async restartTerminal(id: string, ownerStudentId: string, now = new Date()) {
    const result = await this.prisma.aiGenerationJob.updateMany({
      where: {
        id,
        ownerStudentId,
        OR: [
          { status: StudyCoachProcessingStatus.CANCELLED },
          { status: StudyCoachProcessingStatus.FAILED, retryable: false },
        ],
      },
      data: {
        status: StudyCoachProcessingStatus.PENDING,
        attempts: 0,
        startedAt: null,
        completedAt: null,
        leaseUntil: null,
        leaseOwner: null,
        leaseToken: null,
        heartbeatAt: null,
        nextAttemptAt: now,
        errorCode: null,
        retryable: false,
        usage: null,
        latencyMs: null,
        processingMetrics: null,
      },
    });
    return result.count === 1 ? this.findOwned(id, ownerStudentId) : null;
  }

  findForSource(input: CreateAiGenerationJobInput) {
    return this.prisma.aiGenerationJob.findFirst({
      where: {
        kind: input.kind,
        documentId: input.documentId,
        ownerStudentId: input.ownerStudentId,
        sourceFingerprint: input.sourceFingerprint ?? input.contentHash,
        contentVersion: input.contentVersion,
        promptVersion: input.promptVersion,
        schemaVersion: input.schemaVersion,
        provider: input.provider,
        model: input.model,
      },
      orderBy: { createdAt: 'desc' },
    });
  }

  findLegacyCompleted(input: CreateAiGenerationJobInput) {
    return this.prisma.aiGenerationJob.findFirst({
      where: {
        kind: input.kind,
        documentId: input.documentId,
        ownerStudentId: input.ownerStudentId,
        contentHash: input.contentHash,
        contentVersion: input.contentVersion,
        promptVersion: input.promptVersion,
        schemaVersion: input.schemaVersion,
        provider: input.provider,
        model: input.model,
        status: StudyCoachProcessingStatus.COMPLETED,
        OR: [{ sourceFingerprint: null }, { sourceFingerprint: { isSet: false } }],
      },
      orderBy: { createdAt: 'desc' },
    });
  }

  findReusableCompleted(input: Omit<CreateAiGenerationJobInput, 'generationVersion'>) {
    return this.prisma.aiGenerationJob.findUnique({
      where: { idempotencyKey: this.buildIdempotencyKey({ ...input, generationVersion: 0 }) },
    });
  }
}
