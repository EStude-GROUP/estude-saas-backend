import {
  ConflictException,
  Injectable,
  NotFoundException,
  ServiceUnavailableException,
} from '@nestjs/common';
import {
  AiGenerationJobKind,
  ExamKind,
  LearningMaterialPurpose,
  LearningMaterialStatus,
  Prisma,
  StudyCoachContentStatus,
  StudyCoachProcessingStatus,
  UserRole,
} from '@prisma/client';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../../database/prisma.service';
import {
  ListStudyCoachMaterialsDto,
  StudyCoachKnowledgeMapResponseDto,
  StudyCoachMaterialLifecycle,
  StudyCoachMaterialPageResponseDto,
  StudyCoachMaterialResponseDto,
} from '../dto/study-coach-read.dto';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

const NOT_DELETED = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const MATERIAL_SELECT = {
  id: true,
  originalName: true,
  mimeType: true,
  size: true,
  status: true,
  processingStatus: true,
  processingErrorCode: true,
  contentHash: true,
  pageCount: true,
  contentVersion: true,
  processedAt: true,
  createdAt: true,
  updatedAt: true,
} satisfies Prisma.LearningMaterialSelect;

type MaterialRecord = Prisma.LearningMaterialGetPayload<{ select: typeof MATERIAL_SELECT }>;

@Injectable()
export class StudyCoachReadService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly ownership: StudyCoachOwnershipService,
  ) {}

  async listMaterials(
    user: AuthenticatedUser,
    query: ListStudyCoachMaterialsDto,
  ): Promise<StudyCoachMaterialPageResponseDto> {
    this.ownership.assertStudent(user);
    const where: Prisma.LearningMaterialWhereInput = {
      ownerId: user.id,
      ownerRole: UserRole.STUDENT,
      purpose: LearningMaterialPurpose.STUDY_COACH,
      ...NOT_DELETED,
      ...(query.uploadStatus ? { status: query.uploadStatus } : {}),
      ...(query.processingStatus ? { processingStatus: query.processingStatus } : {}),
    };
    const [materials, total] = await Promise.all([
      this.prisma.learningMaterial.findMany({
        where,
        select: MATERIAL_SELECT,
        orderBy: [{ updatedAt: 'desc' }, { id: 'asc' }],
        skip: (query.page - 1) * query.limit,
        take: query.limit,
      }),
      this.prisma.learningMaterial.count({ where }),
    ]);
    return {
      items: await this.materialViews(user.id, materials),
      meta: {
        page: query.page,
        limit: query.limit,
        total,
        totalPages: Math.ceil(total / query.limit),
      },
    };
  }

  async getMaterial(
    user: AuthenticatedUser,
    materialId: string,
  ): Promise<StudyCoachMaterialResponseDto> {
    const material = await this.ownedMaterial(user, materialId);
    return (await this.materialViews(user.id, [material]))[0];
  }

  async getKnowledgeMap(
    user: AuthenticatedUser,
    materialId: string,
  ): Promise<StudyCoachKnowledgeMapResponseDto> {
    const material = await this.ownedMaterial(user, materialId);
    const processingStatus = material.processingStatus ?? StudyCoachProcessingStatus.PENDING;
    const job = await this.currentJob(user.id, material);

    if (
      material.status !== LearningMaterialStatus.READY ||
      processingStatus !== StudyCoachProcessingStatus.COMPLETED
    ) {
      throw new ConflictException({
        message: 'Knowledge Map is not ready for this material.',
        errorCode: 'KNOWLEDGE_MAP_NOT_READY',
        uploadStatus: material.status,
        processingStatus,
        generationStatus: job?.status ?? null,
      });
    }
    if (!job || job.status !== StudyCoachProcessingStatus.COMPLETED || !material.contentHash) {
      this.incoherent();
    }

    const map = await this.prisma.knowledgeMap.findFirst({
      where: {
        documentId: material.id,
        generationJobId: job.id,
        version: job.generationVersion,
        contentHash: material.contentHash,
        status: StudyCoachProcessingStatus.COMPLETED,
      },
      select: {
        id: true,
        documentId: true,
        generationJobId: true,
        version: true,
        title: true,
        summary: true,
        status: true,
        updatedAt: true,
      },
    });
    if (!map) this.incoherent();

    const [topics, concepts, relations] = await Promise.all([
      this.prisma.knowledgeTopic.findMany({
        where: {
          knowledgeMapId: map.id,
          documentId: material.id,
          generationJobId: job.id,
          version: map.version,
        },
        select: {
          id: true,
          stableKey: true,
          parentTopicId: true,
          name: true,
          summary: true,
          order: true,
        },
        orderBy: [{ order: 'asc' }, { id: 'asc' }],
      }),
      this.prisma.knowledgeConcept.findMany({
        where: {
          documentId: material.id,
          generationJobId: job.id,
          version: map.version,
          status: StudyCoachContentStatus.ACTIVE,
        },
        select: {
          id: true,
          topicId: true,
          stableKey: true,
          name: true,
          definition: true,
          importance: true,
        },
        orderBy: [{ stableKey: 'asc' }, { id: 'asc' }],
      }),
      this.prisma.knowledgeConceptRelation.findMany({
        where: {
          documentId: material.id,
          generationJobId: job.id,
          generationVersion: map.version,
        },
        select: { id: true, fromConceptId: true, toConceptId: true, type: true },
        orderBy: [{ id: 'asc' }],
      }),
    ]);

    const topicIds = new Set(topics.map((topic) => topic.id));
    const conceptIds = new Set(concepts.map((concept) => concept.id));
    if (
      topics.some((topic) => topic.parentTopicId && !topicIds.has(topic.parentTopicId)) ||
      concepts.some((concept) => !topicIds.has(concept.topicId)) ||
      relations.some(
        (relation) =>
          !conceptIds.has(relation.fromConceptId) || !conceptIds.has(relation.toConceptId),
      )
    ) {
      this.incoherent();
    }

    return {
      materialId: material.id,
      materialTitle: material.originalName,
      mapId: map.id,
      title: map.title,
      summary: map.summary,
      version: map.version,
      status: map.status,
      topics: topics.map((topic) => ({
        id: topic.id,
        stableKey: topic.stableKey,
        parentTopicId: topic.parentTopicId,
        title: topic.name,
        summary: topic.summary,
        order: topic.order,
        concepts: concepts
          .filter((concept) => concept.topicId === topic.id)
          .map((concept) => ({
            id: concept.id,
            stableKey: concept.stableKey,
            title: concept.name,
            definition: concept.definition,
            importance: concept.importance,
          })),
      })),
      relations,
      updatedAt: map.updatedAt,
    };
  }

  private async ownedMaterial(user: AuthenticatedUser, materialId: string) {
    this.ownership.assertStudent(user);
    const material = await this.prisma.learningMaterial.findFirst({
      where: {
        id: materialId,
        ownerId: user.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        ...NOT_DELETED,
      },
      select: MATERIAL_SELECT,
    });
    if (!material) throw new NotFoundException('Không tìm thấy tài liệu Study Coach.');
    return material;
  }

  private async currentJob(studentId: string, material: MaterialRecord) {
    return this.prisma.aiGenerationJob.findFirst({
      where: {
        documentId: material.id,
        ownerStudentId: studentId,
        kind: AiGenerationJobKind.CONTENT_BUNDLE,
        contentVersion: material.contentVersion ?? 1,
      },
      select: {
        id: true,
        documentId: true,
        contentVersion: true,
        generationVersion: true,
        status: true,
        retryable: true,
        errorCode: true,
        updatedAt: true,
      },
      orderBy: [{ generationVersion: 'desc' }, { createdAt: 'desc' }, { id: 'asc' }],
    });
  }

  private async materialViews(
    studentId: string,
    materials: MaterialRecord[],
  ): Promise<StudyCoachMaterialResponseDto[]> {
    if (!materials.length) return [];
    const documentIds = materials.map((material) => material.id);
    const [jobs, maps, exams] = await Promise.all([
      this.prisma.aiGenerationJob.findMany({
        where: {
          documentId: { in: documentIds },
          ownerStudentId: studentId,
          kind: AiGenerationJobKind.CONTENT_BUNDLE,
        },
        select: {
          id: true,
          documentId: true,
          contentVersion: true,
          generationVersion: true,
          status: true,
          retryable: true,
          errorCode: true,
          updatedAt: true,
          createdAt: true,
        },
        orderBy: [{ generationVersion: 'desc' }, { createdAt: 'desc' }, { id: 'asc' }],
      }),
      this.prisma.knowledgeMap.findMany({
        where: { documentId: { in: documentIds }, status: StudyCoachProcessingStatus.COMPLETED },
        select: {
          documentId: true,
          version: true,
          contentHash: true,
          generationJobId: true,
          status: true,
        },
      }),
      this.prisma.exam.findMany({
        where: {
          sourceMaterialId: { in: documentIds },
          ownerStudentId: studentId,
          kind: ExamKind.STUDY_COACH,
          ...NOT_DELETED,
        },
        select: {
          sourceMaterialId: true,
          generationVersion: true,
          questionBankSize: true,
        },
      }),
    ]);

    return materials.map((material) => {
      const contentVersion = material.contentVersion ?? 1;
      const job = jobs.find(
        (candidate) =>
          candidate.documentId === material.id && candidate.contentVersion === contentVersion,
      );
      const coherentMap = job
        ? maps.find(
            (map) =>
              map.documentId === material.id &&
              map.generationJobId === job.id &&
              map.version === job.generationVersion &&
              map.contentHash === material.contentHash,
          )
        : undefined;
      const coherentQuiz = job
        ? exams.find(
            (exam) =>
              exam.sourceMaterialId === material.id &&
              exam.generationVersion === job.generationVersion &&
              (exam.questionBankSize ?? 0) > 0,
          )
        : undefined;
      const processingStatus = material.processingStatus ?? StudyCoachProcessingStatus.PENDING;
      const readyForStudy = Boolean(
        material.status === LearningMaterialStatus.READY &&
        processingStatus === StudyCoachProcessingStatus.COMPLETED &&
        job?.status === StudyCoachProcessingStatus.COMPLETED &&
        coherentMap &&
        coherentQuiz,
      );
      return {
        id: material.id,
        title: material.originalName,
        mimeType: material.mimeType,
        size: material.size,
        uploadStatus: material.status,
        processingStatus,
        lifecycle: this.lifecycle(
          material.status,
          processingStatus,
          job?.status,
          readyForStudy,
          job?.retryable,
        ),
        version: contentVersion,
        pageCount: material.pageCount,
        readyForStudy,
        generation: job
          ? {
              jobId: job.id,
              status: job.status,
              version: job.generationVersion,
              updatedAt: job.updatedAt,
            }
          : null,
        failureCode:
          processingStatus === StudyCoachProcessingStatus.FAILED ||
          processingStatus === StudyCoachProcessingStatus.CANCELLED
            ? material.processingErrorCode
            : (job?.status === StudyCoachProcessingStatus.FAILED && !job.retryable) ||
                job?.status === StudyCoachProcessingStatus.CANCELLED
              ? job.errorCode
              : null,
        processedAt: material.processedAt,
        createdAt: material.createdAt,
        updatedAt: material.updatedAt,
      };
    });
  }

  private lifecycle(
    uploadStatus: LearningMaterialStatus,
    processingStatus: StudyCoachProcessingStatus,
    generationStatus: StudyCoachProcessingStatus | undefined,
    readyForStudy: boolean,
    generationRetryable = false,
  ): StudyCoachMaterialLifecycle {
    if (uploadStatus === LearningMaterialStatus.PENDING) {
      return StudyCoachMaterialLifecycle.UPLOAD_PENDING;
    }
    if (
      processingStatus === StudyCoachProcessingStatus.CANCELLED ||
      generationStatus === StudyCoachProcessingStatus.CANCELLED
    ) {
      return StudyCoachMaterialLifecycle.CANCELLED;
    }
    if (
      processingStatus === StudyCoachProcessingStatus.FAILED ||
      (generationStatus === StudyCoachProcessingStatus.FAILED && !generationRetryable)
    ) {
      return StudyCoachMaterialLifecycle.FAILED;
    }
    if (
      processingStatus === StudyCoachProcessingStatus.PROCESSING ||
      generationStatus === StudyCoachProcessingStatus.PENDING ||
      generationStatus === StudyCoachProcessingStatus.PROCESSING ||
      (generationStatus === StudyCoachProcessingStatus.FAILED && generationRetryable)
    ) {
      return StudyCoachMaterialLifecycle.PROCESSING;
    }
    if (readyForStudy) return StudyCoachMaterialLifecycle.READY;
    if (processingStatus === StudyCoachProcessingStatus.PENDING) {
      return StudyCoachMaterialLifecycle.READY_TO_PROCESS;
    }
    return StudyCoachMaterialLifecycle.UNAVAILABLE;
  }

  private incoherent(): never {
    throw new ServiceUnavailableException({
      message: 'Knowledge Map artifacts are unavailable or inconsistent.',
      errorCode: 'KNOWLEDGE_MAP_INCOHERENT',
    });
  }
}
