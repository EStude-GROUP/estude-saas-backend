import { Prisma, StudyCoachProcessingStatus } from '@prisma/client';
import request from 'supertest';
import { S3StorageService } from '../../src/modules/academic-data/infrastructure/s3-storage.service';
import { StudyCoachWorkerService } from '../../src/modules/study-coach/application/services/study-coach-worker.service';
import { authorization, createStagingHarness, StagingHarness } from './staging-harness';
import { stagingEnvironment } from './staging-environment';
import { syntheticPdf } from './synthetic-pdf';

const describeGemini =
  stagingEnvironment.enabled &&
  process.env.STUDY_COACH_AI_SMOKE === 'true' &&
  process.env.STUDY_COACH_INSIGHTS_ENABLED === 'true'
    ? describe
    : describe.skip;

const describeGeminiGeneration =
  stagingEnvironment.enabled &&
  process.env.STUDY_COACH_AI_SMOKE === 'true' &&
  process.env.STUDY_COACH_S3_SMOKE === 'true' &&
  process.env.STUDY_COACH_STAGING_S3_ISOLATION_CONFIRMED === 'true' &&
  process.env.STUDY_COACH_STAGING_S3_BUCKET === process.env.S3_BUCKET_NAME
    ? describe
    : describe.skip;

describeGeminiGeneration('Study Coach real Gemini content-generation smoke', () => {
  let harness: StagingHarness;
  let materialId: string | undefined;
  let s3Key: string | undefined;

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    if (harness && materialId) {
      const generatedExamIds = (
        await harness.prisma.exam.findMany({
          where: { sourceMaterialId: materialId },
          select: { id: true },
        })
      ).map(({ id }) => id);
      if (generatedExamIds.length) {
        await harness.prisma.examAttempt.deleteMany({
          where: { examId: { in: generatedExamIds } },
        });
      }
      await harness.prisma.exam.deleteMany({ where: { sourceMaterialId: materialId } });
      await harness.prisma.question.deleteMany({ where: { sourceMaterialId: materialId } });
      await harness.prisma.flashcard.deleteMany({ where: { documentId: materialId } });
      await harness.prisma.knowledgeConceptRelation.deleteMany({
        where: { documentId: materialId },
      });
      await harness.prisma.knowledgeConcept.deleteMany({ where: { documentId: materialId } });
      await harness.prisma.knowledgeTopic.deleteMany({ where: { documentId: materialId } });
      await harness.prisma.knowledgeMap.deleteMany({ where: { documentId: materialId } });
      await harness.prisma.learningMaterialChunk.deleteMany({
        where: { learningMaterialId: materialId },
      });
      await harness.prisma.aiGenerationJob.deleteMany({ where: { documentId: materialId } });
      await harness.prisma.learningMaterial.deleteMany({ where: { id: materialId } });
    }
    if (harness && s3Key) await harness.app.get(S3StorageService).deleteObject(s3Key);
    await harness?.close();
  });

  it('processes one synthetic PDF into one validated persisted content bundle', async () => {
    const source = [
      'Photosynthesis converts light energy into chemical energy in plant cells.',
      'Chlorophyll absorbs light, while chloroplasts contain the structures used for photosynthesis.',
      'The light-dependent reactions produce ATP and NADPH.',
      'The Calvin cycle uses ATP and NADPH to build carbohydrates from carbon dioxide.',
      'Photosynthesis therefore connects light absorption, energy transfer, and carbon fixation.',
    ].join(' ');
    const pdf = syntheticPdf(source);
    const token = authorization.bearer(harness.fixture.studentA);
    const init = await request(harness.app.getHttpServer())
      .post('/api/v1/study-coach/materials/upload-url')
      .set('Authorization', token)
      .send({
        fileName: `${stagingEnvironment.runId}-gemini.pdf`,
        contentType: 'application/pdf',
        fileSize: pdf.length,
        subjectId: harness.fixture.subjectId,
      })
      .expect(201);
    materialId = init.body.data.material.id as string;
    const persistedMaterial = await harness.prisma.learningMaterial.findUniqueOrThrow({
      where: { id: materialId },
    });
    s3Key = persistedMaterial.s3Key;
    const upload = await fetch(init.body.data.uploadUrl as string, {
      method: 'PUT',
      headers: { 'content-type': 'application/pdf' },
      body: new Uint8Array(pdf),
    });
    expect(upload.ok).toBe(true);
    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/materials/${materialId}/confirm`)
      .set('Authorization', token)
      .expect(201);

    const processStartedAt = Date.now();
    const processResponses = await Promise.all(
      Array.from({ length: 3 }, () =>
        request(harness.app.getHttpServer())
          .post(`/api/v1/study-coach/materials/${materialId}/process`)
          .set('Authorization', token)
          .expect(201),
      ),
    );
    const processHttpMs = Date.now() - processStartedAt;
    const processBodies = processResponses.map(
      (response) =>
        response.body as {
          data: { jobId: string; documentId: string; status: StudyCoachProcessingStatus };
        },
    );
    expect(processBodies.map(({ data }) => data.jobId)).toEqual([
      processBodies[0].data.jobId,
      processBodies[0].data.jobId,
      processBodies[0].data.jobId,
    ]);
    expect(processBodies[0].data).toMatchObject({
      documentId: materialId,
      status: StudyCoachProcessingStatus.PENDING,
    });
    expect(processHttpMs).toBeLessThan(30_000);

    const worker = harness.app.get(StudyCoachWorkerService);
    expect(await worker.runOnce()).toBe(true);

    const [jobs, maps, topics, concepts, relations, flashcards, questions, material] =
      await Promise.all([
        harness.prisma.aiGenerationJob.findMany({ where: { documentId: materialId } }),
        harness.prisma.knowledgeMap.count({ where: { documentId: materialId } }),
        harness.prisma.knowledgeTopic.count({ where: { documentId: materialId } }),
        harness.prisma.knowledgeConcept.count({ where: { documentId: materialId } }),
        harness.prisma.knowledgeConceptRelation.count({ where: { documentId: materialId } }),
        harness.prisma.flashcard.count({ where: { documentId: materialId } }),
        harness.prisma.question.count({ where: { sourceMaterialId: materialId } }),
        harness.prisma.learningMaterial.findUniqueOrThrow({ where: { id: materialId } }),
      ]);
    expect(jobs).toHaveLength(1);
    expect(jobs[0].status).toBe(StudyCoachProcessingStatus.COMPLETED);
    expect(maps).toBe(1);
    expect(topics).toBeGreaterThan(0);
    expect(concepts).toBeGreaterThan(0);
    expect(relations).toBeGreaterThanOrEqual(0);
    expect(flashcards).toBeGreaterThan(0);
    expect(questions).toBeGreaterThan(0);
    expect(questions).toBeLessThanOrEqual(30);
    expect(material).toMatchObject({
      processingStatus: StudyCoachProcessingStatus.COMPLETED,
      contentHash: expect.stringMatching(/^[a-f0-9]{64}$/),
    });
  }, 180_000);
});

describeGemini('Study Coach real Gemini insight smoke', () => {
  let harness: StagingHarness;

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    await harness?.close();
  });

  it('reserves once and persists one validated insight for 10 and 20 concurrent requests', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/flashcards/${harness.fixture.flashcardId}/review`)
      .set('Authorization', token)
      .send({ rating: 2, clientEventId: `gemini-evidence-${Date.now()}` })
      .expect(201);

    for (const requestCount of [10, 20]) {
      const responses = await Promise.all(
        Array.from({ length: requestCount }, () =>
          request(harness.app.getHttpServer())
            .post('/api/v1/study-coach/insights/generate')
            .set('Authorization', token)
            .send({
              scope: 'DOCUMENT',
              documentId: harness.fixture.materialId,
              language: 'vi',
            }),
        ),
      );
      expect(responses.every(({ status }) => status === 201)).toBe(true);
    }

    const records = await harness.prisma.studyAnalysis.findMany({
      where: {
        studentId: harness.fixture.studentA.id,
        documentId: harness.fixture.materialId,
        scopeType: 'DOCUMENT',
      },
    });
    expect(records).toHaveLength(1);
    expect(records[0]).toMatchObject({
      insightStatus: StudyCoachProcessingStatus.COMPLETED,
      errorCode: null,
    });
    const storedReport = records[0].report as Prisma.JsonObject;
    expect(storedReport.source).toBe('AI');

    const generated = await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/insights/${records[0].id}`)
      .set('Authorization', token)
      .expect(200);
    expect(generated.body.data).toEqual(
      expect.objectContaining({
        id: records[0].id,
        status: StudyCoachProcessingStatus.COMPLETED,
        source: 'AI',
        summary: expect.any(String),
        strengths: expect.any(Array),
        weakAreas: expect.any(Array),
        progress: expect.any(Array),
        nextActions: expect.any(Array),
      }),
    );
    const validConceptIds = new Set([harness.fixture.conceptId]);
    const referenced = [
      ...generated.body.data.strengths,
      ...generated.body.data.weakAreas,
      ...generated.body.data.progress,
      ...generated.body.data.nextActions,
    ] as Array<{ conceptId: string; reason: string }>;
    expect(
      referenced.every(({ conceptId, reason }) => validConceptIds.has(conceptId) && reason),
    ).toBe(true);
  }, 120_000);
});
