import {
  AiGenerationJobKind,
  LearningMaterialStatus,
  StudyCoachProcessingStatus,
} from '@prisma/client';
import { ConflictException, ServiceUnavailableException } from '@nestjs/common';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { PrismaService } from '../../../../database/prisma.service';
import {
  ListStudyCoachMaterialsDto,
  StudyCoachMaterialLifecycle,
} from '../dto/study-coach-read.dto';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';
import { StudyCoachReadService } from './study-coach-read.service';

const studentA = {
  id: '507f1f77bcf86cd799439011',
  sessionId: 'session-a',
  accountName: 'student-a',
  role: UserRole.STUDENT,
  status: UserStatus.ACTIVE,
};
const studentB = { ...studentA, id: '507f1f77bcf86cd799439012', accountName: 'student-b' };
const materialId = '507f1f77bcf86cd799439021';
const jobId = '507f1f77bcf86cd799439031';
const mapId = '507f1f77bcf86cd799439041';
const topicId = '507f1f77bcf86cd799439051';
const conceptA = '507f1f77bcf86cd799439061';
const conceptB = '507f1f77bcf86cd799439062';
const now = new Date('2026-09-13T00:00:00.000Z');

function material(overrides: Record<string, unknown> = {}) {
  return {
    id: materialId,
    originalName: 'physics.pdf',
    mimeType: 'application/pdf',
    size: 2048,
    status: LearningMaterialStatus.READY,
    processingStatus: StudyCoachProcessingStatus.COMPLETED,
    processingErrorCode: null,
    contentHash: 'content-hash',
    pageCount: 8,
    contentVersion: 1,
    processedAt: now,
    createdAt: now,
    updatedAt: now,
    ...overrides,
  };
}

function job(overrides: Record<string, unknown> = {}) {
  return {
    id: jobId,
    documentId: materialId,
    contentVersion: 1,
    generationVersion: 2,
    status: StudyCoachProcessingStatus.COMPLETED,
    createdAt: now,
    updatedAt: now,
    ...overrides,
  };
}

function setup(
  input: {
    materials?: ReturnType<typeof material>[];
    ownedMaterial?: ReturnType<typeof material> | null;
    jobs?: ReturnType<typeof job>[];
    currentJob?: ReturnType<typeof job> | null;
    maps?: Array<Record<string, unknown>>;
    currentMap?: Record<string, unknown> | null;
    exams?: Array<Record<string, unknown>>;
    topics?: Array<Record<string, unknown>>;
    concepts?: Array<Record<string, unknown>>;
    relations?: Array<Record<string, unknown>>;
  } = {},
) {
  const materials = input.materials ?? [material()];
  const learningMaterial = {
    findMany: jest.fn().mockResolvedValue(materials),
    count: jest.fn().mockResolvedValue(materials.length),
    findFirst: jest
      .fn()
      .mockResolvedValue(
        input.ownedMaterial === undefined ? (materials[0] ?? null) : input.ownedMaterial,
      ),
  };
  const aiGenerationJob = {
    findMany: jest.fn().mockResolvedValue(input.jobs ?? [job()]),
    findFirst: jest
      .fn()
      .mockResolvedValue(
        input.currentJob === undefined ? (input.jobs?.[0] ?? job()) : input.currentJob,
      ),
  };
  const knowledgeMap = {
    findMany: jest.fn().mockResolvedValue(
      input.maps ?? [
        {
          documentId: materialId,
          version: 2,
          contentHash: 'content-hash',
          generationJobId: jobId,
          status: StudyCoachProcessingStatus.COMPLETED,
        },
      ],
    ),
    findFirst: jest.fn().mockResolvedValue(
      input.currentMap === undefined
        ? {
            id: mapId,
            documentId: materialId,
            generationJobId: jobId,
            version: 2,
            title: 'Mechanics',
            summary: 'Core mechanics mechanics concepts',
            status: StudyCoachProcessingStatus.COMPLETED,
            updatedAt: now,
          }
        : input.currentMap,
    ),
  };
  const exam = {
    findMany: jest
      .fn()
      .mockResolvedValue(
        input.exams ?? [
          { sourceMaterialId: materialId, generationVersion: 2, questionBankSize: 20 },
        ],
      ),
  };
  const knowledgeTopic = {
    findMany: jest.fn().mockResolvedValue(
      input.topics ?? [
        {
          id: topicId,
          stableKey: 'mechanics',
          parentTopicId: null,
          name: 'Mechanics',
          summary: 'Topic',
          order: 1,
        },
      ],
    ),
  };
  const knowledgeConcept = {
    findMany: jest.fn().mockResolvedValue(
      input.concepts ?? [
        {
          id: conceptA,
          topicId,
          stableKey: 'force',
          name: 'Force',
          definition: 'A push or pull',
          importance: 'CORE',
        },
        {
          id: conceptB,
          topicId,
          stableKey: 'mass',
          name: 'Mass',
          definition: 'Amount of matter',
          importance: 'SUPPORTING',
        },
      ],
    ),
  };
  const knowledgeConceptRelation = {
    findMany: jest.fn().mockResolvedValue(
      input.relations ?? [
        {
          id: '507f1f77bcf86cd799439071',
          fromConceptId: conceptA,
          toConceptId: conceptB,
          type: 'RELATED_TO',
        },
      ],
    ),
  };
  const prisma = {
    learningMaterial,
    aiGenerationJob,
    knowledgeMap,
    exam,
    knowledgeTopic,
    knowledgeConcept,
    knowledgeConceptRelation,
  } as unknown as PrismaService;
  return {
    service: new StudyCoachReadService(prisma, new StudyCoachOwnershipService()),
    mocks: {
      learningMaterial,
      aiGenerationJob,
      knowledgeMap,
      exam,
      knowledgeTopic,
      knowledgeConcept,
      knowledgeConceptRelation,
    },
  };
}

describe('StudyCoachReadService material contract', () => {
  it('lists only the authenticated student scope with pagination and an allow-listed ready view', async () => {
    const { service, mocks } = setup();
    const query = Object.assign(new ListStudyCoachMaterialsDto(), {
      page: 2,
      limit: 10,
      uploadStatus: LearningMaterialStatus.READY,
      processingStatus: StudyCoachProcessingStatus.COMPLETED,
    });

    const result = await service.listMaterials(studentA, query);

    const [[findManyInput]] = mocks.learningMaterial.findMany.mock.calls as unknown as Array<
      [{ where: Record<string, unknown>; skip: number; take: number }]
    >;
    expect(findManyInput.where).toMatchObject({
      ownerId: studentA.id,
      ownerRole: 'STUDENT',
      purpose: 'STUDY_COACH',
      status: LearningMaterialStatus.READY,
      processingStatus: StudyCoachProcessingStatus.COMPLETED,
    });
    expect(findManyInput).toMatchObject({ skip: 10, take: 10 });
    expect(result.meta).toEqual({ page: 2, limit: 10, total: 1, totalPages: 1 });
    expect(result.items[0]).toEqual({
      id: materialId,
      title: 'physics.pdf',
      mimeType: 'application/pdf',
      size: 2048,
      uploadStatus: LearningMaterialStatus.READY,
      processingStatus: StudyCoachProcessingStatus.COMPLETED,
      lifecycle: StudyCoachMaterialLifecycle.READY,
      version: 1,
      pageCount: 8,
      readyForStudy: true,
      generation: {
        jobId,
        status: StudyCoachProcessingStatus.COMPLETED,
        version: 2,
        updatedAt: now,
      },
      failureCode: null,
      processedAt: now,
      createdAt: now,
      updatedAt: now,
    });
    expect(JSON.stringify(result)).not.toMatch(
      /s3Key|contentHash|provider|correctOption|rawPrompt/,
    );
  });

  it('returns an empty page without artifact or AI work', async () => {
    const { service, mocks } = setup({ materials: [] });
    await expect(
      service.listMaterials(studentA, new ListStudyCoachMaterialsDto()),
    ).resolves.toEqual({
      items: [],
      meta: { page: 1, limit: 20, total: 0, totalPages: 0 },
    });
    expect(mocks.aiGenerationJob.findMany).not.toHaveBeenCalled();
    expect(mocks.knowledgeMap.findMany).not.toHaveBeenCalled();
    expect(mocks.exam.findMany).not.toHaveBeenCalled();
  });

  it('returns multiple owned materials without an unbounded query', async () => {
    const secondId = '507f1f77bcf86cd799439022';
    const { service, mocks } = setup({
      materials: [material(), material({ id: secondId, originalName: 'chemistry.pdf' })],
    });
    const result = await service.listMaterials(studentA, new ListStudyCoachMaterialsDto());
    expect(result.items.map((item) => item.id)).toEqual([materialId, secondId]);
    expect(result.meta.total).toBe(2);
    const [[input]] = mocks.learningMaterial.findMany.mock.calls as unknown as Array<
      [{ take: number }]
    >;
    expect(input.take).toBe(20);
  });

  it.each([
    [
      material({
        status: LearningMaterialStatus.PENDING,
        processingStatus: StudyCoachProcessingStatus.PENDING,
      }),
      undefined,
      StudyCoachMaterialLifecycle.UPLOAD_PENDING,
    ],
    [
      material({ processingStatus: StudyCoachProcessingStatus.PENDING }),
      undefined,
      StudyCoachMaterialLifecycle.READY_TO_PROCESS,
    ],
    [
      material({ processingStatus: StudyCoachProcessingStatus.PROCESSING }),
      job({ status: StudyCoachProcessingStatus.PROCESSING }),
      StudyCoachMaterialLifecycle.PROCESSING,
    ],
    [
      material({
        processingStatus: StudyCoachProcessingStatus.CANCELLED,
        processingErrorCode: 'USER_CANCELLED',
      }),
      job({ status: StudyCoachProcessingStatus.CANCELLED, errorCode: 'USER_CANCELLED' }),
      StudyCoachMaterialLifecycle.CANCELLED,
    ],
    [
      material({
        processingStatus: StudyCoachProcessingStatus.FAILED,
        processingErrorCode: 'INVALID_PDF',
      }),
      job({ status: StudyCoachProcessingStatus.FAILED }),
      StudyCoachMaterialLifecycle.FAILED,
    ],
    [material(), undefined, StudyCoachMaterialLifecycle.UNAVAILABLE],
  ])(
    'derives lifecycle %s without storing another state machine',
    async (record, currentJob, expected) => {
      const jobs = currentJob ? [currentJob] : [];
      const { service } = setup({ materials: [record], jobs, maps: [], exams: [] });
      const result = await service.listMaterials(studentA, new ListStudyCoachMaterialsDto());
      expect(result.items[0].lifecycle).toBe(expected);
      expect(result.items[0].readyForStudy).toBe(false);
    },
  );

  it('returns own material detail without exposing persistence or storage internals', async () => {
    const { service, mocks } = setup();
    const result = await service.getMaterial(studentA, materialId);
    const [[findFirstInput]] = mocks.learningMaterial.findFirst.mock.calls as unknown as Array<
      [{ where: Record<string, unknown> }]
    >;
    expect(findFirstInput.where).toMatchObject({ id: materialId, ownerId: studentA.id });
    expect(result.id).toBe(materialId);
    expect(Object.keys(result).sort()).toEqual([
      'createdAt',
      'failureCode',
      'generation',
      'id',
      'lifecycle',
      'mimeType',
      'pageCount',
      'processedAt',
      'processingStatus',
      'readyForStudy',
      'size',
      'title',
      'updatedAt',
      'uploadStatus',
      'version',
    ]);
  });

  it.each([studentA, studentB])(
    'returns the same not-found behavior for unknown or foreign material',
    async (viewer) => {
      const { service } = setup({ ownedMaterial: null });
      await expect(service.getMaterial(viewer, materialId)).rejects.toMatchObject({ status: 404 });
    },
  );
});

describe('StudyCoachReadService Knowledge Map contract', () => {
  it('returns one coherent current version with nested concepts and safe relations', async () => {
    const { service, mocks } = setup();
    const result = await service.getKnowledgeMap(studentA, materialId);

    const [[jobInput]] = mocks.aiGenerationJob.findFirst.mock.calls as unknown as Array<
      [{ where: Record<string, unknown> }]
    >;
    expect(jobInput.where).toMatchObject({
      documentId: materialId,
      ownerStudentId: studentA.id,
      kind: AiGenerationJobKind.CONTENT_BUNDLE,
      contentVersion: 1,
    });
    const [[mapInput]] = mocks.knowledgeMap.findFirst.mock.calls as unknown as Array<
      [{ where: Record<string, unknown> }]
    >;
    expect(mapInput.where).toEqual({
      documentId: materialId,
      generationJobId: jobId,
      version: 2,
      contentHash: 'content-hash',
      status: StudyCoachProcessingStatus.COMPLETED,
    });
    const [[topicInput]] = mocks.knowledgeTopic.findMany.mock.calls as unknown as Array<
      [{ where: Record<string, unknown> }]
    >;
    const [[conceptInput]] = mocks.knowledgeConcept.findMany.mock.calls as unknown as Array<
      [{ where: Record<string, unknown> }]
    >;
    const [[relationInput]] = mocks.knowledgeConceptRelation.findMany.mock
      .calls as unknown as Array<[{ where: Record<string, unknown> }]>;
    expect(topicInput.where).toMatchObject({
      knowledgeMapId: mapId,
      documentId: materialId,
      generationJobId: jobId,
      version: 2,
    });
    expect(conceptInput.where).toMatchObject({
      documentId: materialId,
      generationJobId: jobId,
      version: 2,
      status: 'ACTIVE',
    });
    expect(relationInput.where).toMatchObject({
      documentId: materialId,
      generationJobId: jobId,
      generationVersion: 2,
    });
    expect(result).toMatchObject({ materialId, mapId, version: 2, status: 'COMPLETED' });
    expect(result.topics[0].concepts).toHaveLength(2);
    expect(result.relations).toEqual([
      {
        id: '507f1f77bcf86cd799439071',
        fromConceptId: conceptA,
        toConceptId: conceptB,
        type: 'RELATED_TO',
      },
    ]);
    expect(JSON.stringify(result)).not.toMatch(
      /sourceReferences|sourceText|generationJobId|provider|prompt|s3Key|correctOption|alpha|beta/,
    );
  });

  it('returns 409 with explicit persisted lifecycle when material is still processing', async () => {
    const current = material({ processingStatus: StudyCoachProcessingStatus.PROCESSING });
    const processingJob = job({ status: StudyCoachProcessingStatus.PROCESSING });
    const { service, mocks } = setup({ ownedMaterial: current, currentJob: processingJob });
    const cause = await capture(service.getKnowledgeMap(studentA, materialId));
    expect(cause).toBeInstanceOf(ConflictException);
    if (!(cause instanceof ConflictException)) throw cause;
    expect(cause.getResponse()).toMatchObject({
      errorCode: 'KNOWLEDGE_MAP_NOT_READY',
      processingStatus: StudyCoachProcessingStatus.PROCESSING,
      generationStatus: StudyCoachProcessingStatus.PROCESSING,
    });
    expect(mocks.knowledgeTopic.findMany).not.toHaveBeenCalled();
  });

  it('returns a completed but genuinely empty map as 200', async () => {
    const { service } = setup({ topics: [], concepts: [], relations: [] });
    const result = await service.getKnowledgeMap(studentA, materialId);
    expect(result.topics).toEqual([]);
    expect(result.relations).toEqual([]);
  });

  it('distinguishes a missing completed artifact from a map that exists but is empty', async () => {
    const { service, mocks } = setup({ currentMap: null });
    const cause = await capture(service.getKnowledgeMap(studentA, materialId));
    expect(cause).toBeInstanceOf(ServiceUnavailableException);
    if (!(cause instanceof ServiceUnavailableException)) throw cause;
    expect(cause.getResponse()).toMatchObject({ errorCode: 'KNOWLEDGE_MAP_INCOHERENT' });
    expect(mocks.knowledgeTopic.findMany).not.toHaveBeenCalled();
  });

  it('rejects dangling topic, concept or relation data instead of leaking mixed hierarchy', async () => {
    const { service } = setup({
      topics: [
        {
          id: topicId,
          stableKey: 'bad',
          parentTopicId: '507f1f77bcf86cd799439099',
          name: 'Bad',
          summary: '',
          order: 1,
        },
      ],
      concepts: [
        {
          id: conceptA,
          topicId,
          stableKey: 'force',
          name: 'Force',
          definition: 'Definition',
          importance: 'CORE',
        },
      ],
      relations: [
        {
          id: '507f1f77bcf86cd799439071',
          fromConceptId: conceptA,
          toConceptId: conceptB,
          type: 'RELATED_TO',
        },
      ],
    });
    const cause = await capture(service.getKnowledgeMap(studentA, materialId));
    expect(cause).toBeInstanceOf(ServiceUnavailableException);
    if (!(cause instanceof ServiceUnavailableException)) throw cause;
    expect(cause.getResponse()).toMatchObject({ errorCode: 'KNOWLEDGE_MAP_INCOHERENT' });
  });

  it('does not reveal a foreign material or its Knowledge Map', async () => {
    const { service, mocks } = setup({ ownedMaterial: null });
    await expect(service.getKnowledgeMap(studentB, materialId)).rejects.toMatchObject({
      status: 404,
    });
    expect(mocks.aiGenerationJob.findFirst).not.toHaveBeenCalled();
    expect(mocks.knowledgeMap.findFirst).not.toHaveBeenCalled();
  });
});

async function capture(promise: Promise<unknown>): Promise<unknown> {
  try {
    await promise;
  } catch (cause) {
    return cause;
  }
  throw new Error('Expected request to fail');
}
