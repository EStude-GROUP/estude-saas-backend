import { HttpException, Injectable, Logger } from '@nestjs/common';
import {
  LearningMaterialPurpose,
  LearningMaterialStatus,
  StudyCoachProcessingStatus,
  UserRole,
} from '@prisma/client';
import { hostname } from 'node:os';
import { randomUUID } from 'node:crypto';
import { setTimeout as delay } from 'node:timers/promises';
import { PrismaService } from '../../../../database/prisma.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import {
  STUDY_COACH_MAX_SOURCE_CHARACTERS,
  studyCoachHeartbeatMs,
  studyCoachOperationTimeoutMs,
  studyCoachWorkerPollMs,
  StudyCoachContentGenerator,
  StudyCoachProcessingError,
} from '../../domain/study-coach-processing';
import { AiGenerationJobService, ClaimedAiGenerationJob } from './ai-generation-job.service';
import { ContentHashService } from './content-hash.service';
import { DocumentChunkingService } from './document-chunking.service';
import { DocumentExtractionService } from './document-extraction.service';
import { DocumentNormalizationService } from './document-normalization.service';
import { StudyCoachBundlePersistenceService } from './study-coach-bundle-persistence.service';
import { StudyCoachMaterialService } from './study-coach-material.service';
import { StudyCoachOutputValidator } from './study-coach-output-validator.service';

type ProcessingMetric = 's3Ms' | 'pdfMs' | 'geminiMs' | 'validationMs' | 'transactionMs';

@Injectable()
export class StudyCoachWorkerService {
  private readonly logger = new Logger(StudyCoachWorkerService.name);
  private readonly workerId = `${hostname()}:${process.pid}:${randomUUID()}`;
  private stopping = false;

  constructor(
    private readonly prisma: PrismaService,
    private readonly storage: S3StorageService,
    private readonly materials: StudyCoachMaterialService,
    private readonly extraction: DocumentExtractionService,
    private readonly normalization: DocumentNormalizationService,
    private readonly chunking: DocumentChunkingService,
    private readonly hashing: ContentHashService,
    private readonly jobs: AiGenerationJobService,
    private readonly generator: StudyCoachContentGenerator,
    private readonly validator: StudyCoachOutputValidator,
    private readonly persistence: StudyCoachBundlePersistenceService,
  ) {}

  requestStop(): void {
    this.stopping = true;
    this.logger.log(`Study Coach worker stopping worker=${this.workerId}`);
  }

  async run(): Promise<void> {
    this.logger.log(`Study Coach worker started worker=${this.workerId}`);
    while (!this.stopping) {
      try {
        const processed = await this.runOnce();
        if (!processed && !this.stopping) await delay(studyCoachWorkerPollMs());
      } catch (cause) {
        this.logger.error(
          `Study Coach worker polling failed worker=${this.workerId} error=${safeErrorName(cause)}`,
        );
        if (!this.stopping) await delay(Math.max(5_000, studyCoachWorkerPollMs()));
      }
    }
    this.logger.log(`Study Coach worker stopped worker=${this.workerId}`);
  }

  async runOnce(): Promise<boolean> {
    const job = await this.jobs.claimNext(this.workerId);
    if (!job) return false;
    await this.processClaimedJob(job);
    return true;
  }

  async processClaimedJob(job: ClaimedAiGenerationJob): Promise<void> {
    const totalStartedAt = Date.now();
    const metrics: Partial<Record<ProcessingMetric, number>> = {};
    let stage = 'material';
    let leaseLost = false;
    const abortController = new AbortController();
    const heartbeat = setInterval(() => {
      void this.jobs
        .heartbeat(job.id, job.leaseToken, job.leaseOwner)
        .then((owned) => {
          if (!owned) leaseLost = true;
          if (!owned) abortController.abort('Study Coach lease lost');
        })
        .catch(() => {
          leaseLost = true;
          abortController.abort('Study Coach heartbeat failed');
        });
    }, studyCoachHeartbeatMs());
    heartbeat.unref();
    this.logger.log(
      `Study Coach job claimed worker=${job.leaseOwner} job=${job.id} material=${job.documentId} attempt=${job.attempts}`,
    );

    try {
      const material = await this.prisma.learningMaterial.findFirst({
        where: {
          id: job.documentId,
          ownerId: job.ownerStudentId,
          ownerRole: UserRole.STUDENT,
          purpose: LearningMaterialPurpose.STUDY_COACH,
          status: LearningMaterialStatus.READY,
          OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
        },
      });
      if (!material || !job.ownerStudentId) {
        throw new StudyCoachProcessingError('INVALID_DOCUMENT', 'Tài liệu không còn khả dụng.');
      }
      const subject = material.subjectId
        ? await this.prisma.subject.findFirst({
            where: {
              id: material.subjectId,
              isActive: true,
              OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
            },
            select: { id: true, name: true },
          })
        : null;
      if (!subject) {
        throw new StudyCoachProcessingError('MISSING_SUBJECT', 'Tài liệu chưa có môn học hợp lệ.');
      }

      stage = 's3';
      const s3StartedAt = Date.now();
      let buffer: Buffer;
      try {
        await withTimeout(
          this.materials.validateProcessingObject(job.ownerStudentId, material),
          studyCoachOperationTimeoutMs('S3'),
          new StudyCoachProcessingError('TRANSIENT_STORAGE_ERROR', 'S3 HEAD quá thời gian.', true),
        );
        buffer = await withTimeout(
          this.storage.getObjectBuffer(material.s3Key, abortController.signal),
          studyCoachOperationTimeoutMs('S3'),
          new StudyCoachProcessingError(
            'TRANSIENT_STORAGE_ERROR',
            'S3 download quá thời gian.',
            true,
          ),
        );
      } catch (cause) {
        throw classifyStorageError(cause);
      }
      metrics.s3Ms = Date.now() - s3StartedAt;
      this.ensureLease(leaseLost);
      this.logger.log(`Study Coach S3 loaded job=${job.id} durationMs=${metrics.s3Ms}`);

      stage = 'pdf';
      const pdfStartedAt = Date.now();
      const extracted = await withTimeout(
        this.extraction.extract(material, buffer),
        studyCoachOperationTimeoutMs('PDF'),
        new StudyCoachProcessingError('INVALID_DOCUMENT', 'PDF processing quá thời gian.'),
      );
      const normalized = this.normalization.normalize(extracted);
      if (!normalized.text) {
        throw new StudyCoachProcessingError('EMPTY_DOCUMENT', 'Tài liệu không có nội dung text.');
      }
      if (normalized.text.length > STUDY_COACH_MAX_SOURCE_CHARACTERS) {
        throw new StudyCoachProcessingError(
          'DOCUMENT_TOO_LARGE',
          `Tài liệu vượt giới hạn ${STUDY_COACH_MAX_SOURCE_CHARACTERS} ký tự.`,
        );
      }
      const contentHash = this.hashing.calculate(normalized.text);
      const contentVersion =
        material.contentHash && material.contentHash !== contentHash
          ? (material.contentVersion ?? 1) + 1
          : (material.contentVersion ?? 1);
      const bound = await this.jobs.bindContent(
        job.id,
        job.leaseToken,
        contentHash,
        contentVersion,
      );
      if (!bound) throw this.staleLease();
      const materialBound = await this.prisma.learningMaterial.updateMany({
        where: {
          id: material.id,
          processingStatus: StudyCoachProcessingStatus.PROCESSING,
        },
        data: {
          contentHash,
          contentVersion,
          processingStatus: StudyCoachProcessingStatus.PROCESSING,
          processingErrorCode: null,
        },
      });
      if (materialBound.count !== 1) throw this.staleLease();
      const chunks = this.chunking.chunk(normalized.pages);
      metrics.pdfMs = Date.now() - pdfStartedAt;
      this.logger.log(
        `Study Coach PDF extracted job=${job.id} hash=${contentHash.slice(0, 12)} durationMs=${metrics.pdfMs}`,
      );

      this.ensureLease(leaseLost);
      stage = 'gemini';
      const geminiStartedAt = Date.now();
      this.logger.log(`Study Coach Gemini started job=${job.id}`);
      let generated;
      try {
        generated = await this.generator.generate({
          documentId: material.id,
          documentName: material.originalName,
          subjectName: subject.name,
          contentVersion,
          chunks,
          abortSignal: abortController.signal,
        });
      } catch (cause) {
        if (leaseLost || abortController.signal.aborted) throw this.staleLease();
        throw classifyProviderError(cause);
      }
      metrics.geminiMs = Date.now() - geminiStartedAt;
      this.logger.log(`Study Coach Gemini completed job=${job.id} durationMs=${metrics.geminiMs}`);

      this.ensureLease(leaseLost);
      stage = 'validation';
      const validationStartedAt = Date.now();
      const bundle = this.validator.validate(generated.candidate, chunks);
      metrics.validationMs = Date.now() - validationStartedAt;
      this.logger.log(`Study Coach validation completed job=${job.id}`);

      stage = 'transaction';
      const transactionStartedAt = Date.now();
      await this.persistence.persist({
        jobId: job.id,
        leaseToken: job.leaseToken,
        studentId: job.ownerStudentId,
        documentId: material.id,
        documentName: material.originalName,
        subjectId: subject.id,
        subjectName: subject.name,
        contentHash,
        contentVersion,
        generationVersion: job.generationVersion,
        provider: generated.provider,
        model: generated.model,
        usage: generated.usage,
        latencyMs: generated.latencyMs,
        pageCount: normalized.pages.length,
        processingMetrics: { ...metrics, totalMs: Date.now() - totalStartedAt },
        bundle,
      });
      metrics.transactionMs = Date.now() - transactionStartedAt;
      this.logger.log(
        `Study Coach job completed worker=${job.leaseOwner} job=${job.id} material=${material.id} attempt=${job.attempts} totalMs=${Date.now() - totalStartedAt} transactionMs=${metrics.transactionMs}`,
      );
    } catch (cause) {
      const error = classifyProcessingError(cause);
      if (error.code !== 'STALE_LEASE') {
        const failed = await this.jobs.markFailed(
          job.id,
          job.leaseToken,
          error.code,
          error.retryable,
          job.attempts,
          {
            ...metrics,
            failedStage: stage,
            totalMs: Date.now() - totalStartedAt,
          },
        );
        if (failed.updated && failed.terminal) {
          await this.prisma.learningMaterial.updateMany({
            where: { id: job.documentId, processingStatus: StudyCoachProcessingStatus.PROCESSING },
            data: {
              processingStatus: StudyCoachProcessingStatus.FAILED,
              processingErrorCode: error.code,
            },
          });
        }
      }
      this.logger.warn(
        `Study Coach job failed worker=${job.leaseOwner} job=${job.id} material=${job.documentId} attempt=${job.attempts} code=${error.code} retryable=${error.retryable} totalMs=${Date.now() - totalStartedAt}`,
      );
    } finally {
      clearInterval(heartbeat);
    }
  }

  private ensureLease(lost: boolean): void {
    if (lost) throw this.staleLease();
  }

  private staleLease(): StudyCoachProcessingError {
    return new StudyCoachProcessingError('STALE_LEASE', 'Worker không còn sở hữu lease.');
  }
}

async function withTimeout<T>(promise: Promise<T>, timeoutMs: number, error: Error): Promise<T> {
  let timer: NodeJS.Timeout | undefined;
  try {
    return await Promise.race([
      promise,
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(error), timeoutMs);
        timer.unref();
      }),
    ]);
  } finally {
    if (timer) clearTimeout(timer);
  }
}

export function classifyProviderError(cause: unknown): StudyCoachProcessingError {
  if (cause instanceof StudyCoachProcessingError) return cause;
  if (cause instanceof SyntaxError) {
    return new StudyCoachProcessingError('INVALID_AI_OUTPUT', 'AI trả về JSON không hợp lệ.');
  }
  const message = cause instanceof Error ? cause.message.toLowerCase() : '';
  const status = errorStatus(cause);
  if (
    [401, 403, 404].includes(status ?? 0) ||
    /api.?key|unauthori[sz]ed|permission denied|forbidden|model.+not found|invalid model/.test(message)
  ) {
    return new StudyCoachProcessingError(
      'AI_CONFIGURATION_ERROR',
      'Cấu hình hoặc quyền truy cập dịch vụ AI không hợp lệ.',
    );
  }
  if (status === 400) {
    return new StudyCoachProcessingError(
      'AI_REQUEST_INVALID',
      'Yêu cầu phân tích không tương thích với dịch vụ AI.',
    );
  }
  if (message.includes('empty structured response') || message.includes('empty response')) {
    return new StudyCoachProcessingError('INVALID_AI_OUTPUT', 'AI trả về dữ liệu rỗng.');
  }
  if (status === 429 || message.includes('429') || message.includes('rate limit')) {
    return new StudyCoachProcessingError('AI_RATE_LIMIT', 'AI đang giới hạn request.', true);
  }
  if (message.includes('timeout') || message.includes('deadline') || message.includes('aborted')) {
    return new StudyCoachProcessingError('AI_TIMEOUT', 'AI xử lý quá thời gian.', true);
  }
  if ((status !== undefined && status >= 500) || /\b5\d\d\b/.test(message) || message.includes('network') || message.includes('fetch')) {
    return new StudyCoachProcessingError(
      'TEMPORARY_PROVIDER_ERROR',
      'AI tạm thời không khả dụng.',
      true,
    );
  }
  return new StudyCoachProcessingError(
    'TEMPORARY_PROVIDER_ERROR',
    'AI tạm thời không khả dụng.',
    true,
  );
}

function classifyProcessingError(cause: unknown): StudyCoachProcessingError {
  if (cause instanceof StudyCoachProcessingError) return cause;
  if (cause instanceof HttpException && cause.getStatus() < 500) {
    return new StudyCoachProcessingError('INVALID_DOCUMENT', 'Tệp PDF trên S3 không hợp lệ.');
  }
  const status =
    typeof cause === 'object' && cause && '$metadata' in cause
      ? (cause as { $metadata?: { httpStatusCode?: number } }).$metadata?.httpStatusCode
      : undefined;
  if (status === 404) {
    return new StudyCoachProcessingError('INVALID_DOCUMENT', 'Không tìm thấy tệp PDF trên S3.');
  }
  return new StudyCoachProcessingError(
    'PERSISTENCE_ERROR',
    'Không thể hoàn tất xử lý dữ liệu.',
    false,
    { cause },
  );
}

function classifyStorageError(cause: unknown): StudyCoachProcessingError {
  if (cause instanceof StudyCoachProcessingError) return cause;
  if (cause instanceof HttpException && cause.getStatus() < 500) {
    return new StudyCoachProcessingError('INVALID_DOCUMENT', 'Tệp PDF trên S3 không hợp lệ.');
  }
  const status = errorStatus(cause);
  if (status === 401 || status === 403) {
    return new StudyCoachProcessingError(
      'STORAGE_CONFIGURATION_ERROR',
      'Cấu hình hoặc quyền truy cập kho tài liệu không hợp lệ.',
    );
  }
  if (status === 404) {
    return new StudyCoachProcessingError('INVALID_DOCUMENT', 'Không tìm thấy tệp PDF trên S3.');
  }
  return new StudyCoachProcessingError(
    'TRANSIENT_STORAGE_ERROR',
    'Không thể đọc tệp PDF private từ S3.',
    true,
    { cause },
  );
}

function errorStatus(cause: unknown): number | undefined {
  if (cause instanceof HttpException) return cause.getStatus();
  if (!cause || typeof cause !== 'object') return undefined;
  const value = cause as {
    status?: unknown;
    statusCode?: unknown;
    $metadata?: { httpStatusCode?: unknown };
  };
  for (const candidate of [value.status, value.statusCode, value.$metadata?.httpStatusCode]) {
    const parsed = typeof candidate === 'number' ? candidate : Number.parseInt(String(candidate), 10);
    if (Number.isInteger(parsed) && parsed >= 100 && parsed <= 599) return parsed;
  }
  return undefined;
}

function safeErrorName(cause: unknown): string {
  return cause instanceof Error ? cause.name : 'UnknownError';
}
