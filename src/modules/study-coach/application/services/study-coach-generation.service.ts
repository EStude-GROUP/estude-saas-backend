import {
  ConflictException,
  HttpException,
  Injectable,
  Logger,
  NotFoundException,
  ServiceUnavailableException,
  UnprocessableEntityException,
} from '@nestjs/common';
import { AiGenerationJobKind, StudyCoachProcessingStatus } from '@prisma/client';
import { ConfigService } from '@nestjs/config';
import { createHash } from 'node:crypto';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../../database/prisma.service';
import {
  STUDY_COACH_MAX_CONCEPTS,
  STUDY_COACH_MAX_FLASHCARDS,
  STUDY_COACH_MAX_QUESTIONS,
  STUDY_COACH_MAX_RELATIONS,
  STUDY_COACH_MAX_SOURCE_REFERENCES,
  STUDY_COACH_MAX_TOPICS,
  studyCoachOperationTimeoutMs,
  StudyCoachContentGenerator,
} from '../../domain/study-coach-processing';
import { AiGenerationJobService, CreateAiGenerationJobInput } from './ai-generation-job.service';
import { StudyCoachMaterialService } from './study-coach-material.service';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

const GENERATION_PROFILE = {
  language: 'vi',
  sizing: 'PAGE_AWARE_V1',
  maxTopics: STUDY_COACH_MAX_TOPICS,
  maxConcepts: STUDY_COACH_MAX_CONCEPTS,
  maxRelations: STUDY_COACH_MAX_RELATIONS,
  maxFlashcards: STUDY_COACH_MAX_FLASHCARDS,
  maxQuestions: STUDY_COACH_MAX_QUESTIONS,
  maxSourceReferences: STUDY_COACH_MAX_SOURCE_REFERENCES,
  theoreticalOnly: true,
};

@Injectable()
export class StudyCoachGenerationService {
  private readonly logger = new Logger(StudyCoachGenerationService.name);

  constructor(
    private readonly prisma: PrismaService,
    private readonly ownership: StudyCoachOwnershipService,
    private readonly materials: StudyCoachMaterialService,
    private readonly jobs: AiGenerationJobService,
    private readonly generator: StudyCoachContentGenerator,
    private readonly config: ConfigService,
  ) {}

  async process(user: AuthenticatedUser, materialId: string) {
    const startedAt = Date.now();
    if (!this.config.get<string>('GEMINI_API_KEY')?.trim()) {
      throw new ServiceUnavailableException({
        message: 'Dịch vụ AI Study Coach chưa được cấu hình.',
        errorCode: 'AI_CONFIGURATION_ERROR',
        retryable: false,
      });
    }
    const material = await this.materials.requireReady(user, materialId);
    const subject = material.subjectId
      ? await this.prisma.subject.findFirst({
          where: {
            id: material.subjectId,
            isActive: true,
            OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
          },
          select: { id: true },
        })
      : null;
    if (!subject) {
      throw new UnprocessableEntityException({
        message: 'Tài liệu Study Coach chưa có môn học hợp lệ.',
        errorCode: 'MISSING_SUBJECT',
        retryable: false,
      });
    }

    let metadata;
    try {
      metadata = await withTimeout(
        this.materials.validateProcessingObject(user.id, material),
        studyCoachOperationTimeoutMs('S3'),
      );
    } catch (cause) {
      if (cause instanceof HttpException && cause.getStatus() < 500) throw cause;
      throw new ServiceUnavailableException({
        message: 'Không thể xác minh tệp PDF trên S3 lúc này.',
        errorCode: 'TRANSIENT_STORAGE_ERROR',
        retryable: true,
      });
    }
    const sourceFingerprint = createHash('sha256')
      .update(
        JSON.stringify({
          key: material.s3Key,
          size: metadata.size,
          contentType: metadata.contentType,
          etag: metadata.etag,
          versionId: metadata.versionId,
          lastModified: metadata.lastModified?.toISOString() ?? null,
        }),
      )
      .digest('hex');
    const profile = this.generator.getProfile();
    const jobInput = this.jobInput({
      documentId: material.id,
      studentId: user.id,
      contentHash: material.contentHash ?? sourceFingerprint,
      sourceFingerprint,
      contentVersion: material.contentVersion ?? 1,
      generationVersion: 0,
      profile,
    });
    let current = await this.jobs.findForSource(jobInput);
    const objectPredatesCompletedMaterial =
      material.contentHash &&
      material.processedAt &&
      metadata.lastModified &&
      metadata.lastModified.getTime() <= material.processedAt.getTime();
    if (!current && objectPredatesCompletedMaterial) {
      current = await this.jobs.findLegacyCompleted(jobInput);
    }
    if (current) {
      if (
        current.status === StudyCoachProcessingStatus.CANCELLED ||
        (current.status === StudyCoachProcessingStatus.FAILED && !current.retryable)
      ) {
        const restarted = await this.jobs.restartTerminal(current.id, user.id);
        if (!restarted) {
          throw new ConflictException({
            message: 'Tráº¡ng thÃ¡i xá»­ lÃ½ tÃ i liá»‡u Ä‘Ã£ thay Ä‘á»•i.',
            errorCode: 'PROCESSING_STATE_CHANGED',
          });
        }
        await this.prisma.learningMaterial.update({
          where: { id: material.id },
          data: {
            processingStatus: StudyCoachProcessingStatus.PROCESSING,
            processingErrorCode: null,
          },
        });
        return this.jobResponse(restarted);
      }
      return this.jobResponse(current);
    }

    const latestMap = await this.prisma.knowledgeMap.findFirst({
      where: { documentId: material.id },
      orderBy: { version: 'desc' },
      select: { version: true },
    });
    const job = await this.jobs.createOrGetPending({
      ...jobInput,
      generationVersion: (latestMap?.version ?? 0) + 1,
    });
    if (job.status !== StudyCoachProcessingStatus.COMPLETED) {
      await this.prisma.learningMaterial.update({
        where: { id: material.id },
        data: {
          processingStatus: StudyCoachProcessingStatus.PROCESSING,
          processingErrorCode: null,
        },
      });
    }
    this.logger.log(
      `Study Coach job queued job=${job.id} material=${material.id} generationVersion=${job.generationVersion} enqueueMs=${Date.now() - startedAt}`,
    );
    return this.jobResponse(job);
  }

  async getJob(user: AuthenticatedUser, jobId: string) {
    this.ownership.assertStudent(user);
    const job = await this.jobs.findOwned(jobId, user.id);
    if (!job) throw new NotFoundException('Không tìm thấy AI generation job.');
    return this.jobResponse(job);
  }

  async cancel(user: AuthenticatedUser, materialId: string) {
    const material = await this.materials.requireOwned(user, materialId, true);
    const cancelled = await this.prisma.$transaction(async (tx) => {
      const active = await tx.aiGenerationJob.findFirst({
        where: {
          kind: AiGenerationJobKind.CONTENT_BUNDLE,
          documentId: material.id,
          ownerStudentId: user.id,
          OR: [
            { status: StudyCoachProcessingStatus.PENDING },
            { status: StudyCoachProcessingStatus.PROCESSING },
            { status: StudyCoachProcessingStatus.FAILED, retryable: true },
          ],
        },
        orderBy: { createdAt: 'desc' },
      });

      if (!active) {
        const latest = await tx.aiGenerationJob.findFirst({
          where: {
            kind: AiGenerationJobKind.CONTENT_BUNDLE,
            documentId: material.id,
            ownerStudentId: user.id,
          },
          orderBy: { createdAt: 'desc' },
        });
        if (latest?.status !== StudyCoachProcessingStatus.CANCELLED) return null;
        await tx.learningMaterial.updateMany({
          where: { id: material.id, ownerId: user.id },
          data: {
            processingStatus: StudyCoachProcessingStatus.CANCELLED,
            processingErrorCode: 'USER_CANCELLED',
          },
        });
        return latest;
      }

      const result = await tx.aiGenerationJob.updateMany({
        where: {
          id: active.id,
          ownerStudentId: user.id,
          OR: [
            { status: StudyCoachProcessingStatus.PENDING },
            { status: StudyCoachProcessingStatus.PROCESSING },
            { status: StudyCoachProcessingStatus.FAILED, retryable: true },
          ],
        },
        data: {
          status: StudyCoachProcessingStatus.CANCELLED,
          errorCode: 'USER_CANCELLED',
          retryable: false,
          nextAttemptAt: null,
          leaseUntil: null,
          leaseOwner: null,
          leaseToken: null,
          heartbeatAt: null,
        },
      });
      if (result.count !== 1) return null;

      await tx.learningMaterial.updateMany({
        where: { id: material.id, ownerId: user.id },
        data: {
          processingStatus: StudyCoachProcessingStatus.CANCELLED,
          processingErrorCode: 'USER_CANCELLED',
        },
      });
      return tx.aiGenerationJob.findUnique({ where: { id: active.id } });
    });

    if (!cancelled) {
      throw new ConflictException({
        message: 'TÃ i liá»‡u khÃ´ng cÃ²n á»Ÿ tráº¡ng thÃ¡i cÃ³ thá»ƒ há»§y.',
        errorCode: 'JOB_NOT_CANCELLABLE',
      });
    }
    this.logger.log(`Study Coach job cancelled job=${cancelled.id} material=${material.id}`);
    return this.jobResponse(cancelled);
  }

  private jobInput(input: {
    documentId: string;
    studentId: string;
    contentHash: string;
    sourceFingerprint: string;
    contentVersion: number;
    generationVersion: number;
    profile: ReturnType<StudyCoachContentGenerator['getProfile']>;
  }): CreateAiGenerationJobInput {
    return {
      kind: AiGenerationJobKind.CONTENT_BUNDLE,
      documentId: input.documentId,
      ownerStudentId: input.studentId,
      contentHash: input.contentHash,
      sourceFingerprint: input.sourceFingerprint,
      contentVersion: input.contentVersion,
      generationVersion: input.generationVersion,
      promptVersion: input.profile.promptVersion,
      schemaVersion: input.profile.schemaVersion,
      provider: input.profile.provider,
      model: input.profile.model,
      generationProfile: GENERATION_PROFILE,
    };
  }

  private jobResponse(job: {
    id: string;
    documentId: string;
    contentVersion: number;
    generationVersion: number;
    status: StudyCoachProcessingStatus;
    errorCode: string | null;
    retryable: boolean;
    attempts: number;
    createdAt: Date;
    startedAt: Date | null;
    completedAt: Date | null;
    updatedAt: Date;
  }) {
    return {
      jobId: job.id,
      status: job.status,
      documentId: job.documentId,
      contentVersion: job.contentVersion,
      generationVersion: job.generationVersion,
      attempts: job.attempts,
      errorCode: job.errorCode,
      retryable: job.retryable,
      createdAt: job.createdAt,
      startedAt: job.startedAt,
      completedAt: job.completedAt,
      updatedAt: job.updatedAt,
    };
  }
}

async function withTimeout<T>(promise: Promise<T>, timeoutMs: number): Promise<T> {
  let timer: NodeJS.Timeout | undefined;
  try {
    return await Promise.race([
      promise,
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new Error('S3 HEAD timeout')), timeoutMs);
        timer.unref();
      }),
    ]);
  } finally {
    if (timer) clearTimeout(timer);
  }
}
