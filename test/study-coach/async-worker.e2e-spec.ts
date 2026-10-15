import { AiGenerationJobKind, StudyCoachProcessingStatus } from '@prisma/client';
import { createHash, randomBytes } from 'node:crypto';
import { AiGenerationJobService } from '../../src/modules/study-coach/application/services/ai-generation-job.service';
import { StudyCoachBundlePersistenceService } from '../../src/modules/study-coach/application/services/study-coach-bundle-persistence.service';
import { validStudyCoachBundle } from '../../src/modules/study-coach/study-coach-test.fixture';
import { createStagingHarness, StagingHarness } from './staging-harness';
import { describeStaging } from './staging-environment';

describeStaging('Study Coach durable worker queue on isolated MongoDB', () => {
  let harness: StagingHarness;
  const createdJobIds: string[] = [];
  const createdMapIds: string[] = [];

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    if (createdMapIds.length) {
      await harness.prisma.knowledgeConcept.deleteMany({
        where: { documentId: harness.fixture.materialId, generationJobId: { in: createdJobIds } },
      });
      await harness.prisma.knowledgeTopic.deleteMany({
        where: { documentId: harness.fixture.materialId, generationJobId: { in: createdJobIds } },
      });
      await harness.prisma.knowledgeMap.deleteMany({ where: { id: { in: createdMapIds } } });
    }
    if (createdJobIds.length) {
      await harness.prisma.aiGenerationJob.deleteMany({ where: { id: { in: createdJobIds } } });
    }
    await harness?.close();
  });

  async function createJob(
    status: StudyCoachProcessingStatus = StudyCoachProcessingStatus.PENDING,
  ) {
    const nonce = randomBytes(8).toString('hex');
    const job = await harness.prisma.aiGenerationJob.create({
      data: {
        kind: AiGenerationJobKind.CONTENT_BUNDLE,
        documentId: harness.fixture.materialId,
        ownerStudentId: harness.fixture.studentA.id,
        contentHash: createHash('sha256').update(nonce).digest('hex'),
        sourceFingerprint: nonce,
        contentVersion: 99,
        generationVersion: 99,
        promptVersion: 'integration-v1',
        schemaVersion: '1',
        provider: 'fake',
        model: 'fake',
        generationProfileHash: nonce,
        idempotencyKey: createHash('sha256').update(`job:${nonce}`).digest('hex'),
        status,
        attempts: status === StudyCoachProcessingStatus.PROCESSING ? 1 : 0,
        leaseOwner: status === StudyCoachProcessingStatus.PROCESSING ? 'worker-old' : null,
        leaseToken: status === StudyCoachProcessingStatus.PROCESSING ? 'old-token' : null,
        leaseUntil:
          status === StudyCoachProcessingStatus.PROCESSING ? new Date(Date.now() - 60_000) : null,
      },
    });
    createdJobIds.push(job.id);
    return job;
  }

  it('allows only one of workers A/B/C to claim one pending job', async () => {
    const pending = await createJob();
    const jobs = harness.app.get(AiGenerationJobService);
    const claims = await Promise.all([
      jobs.claim(pending.id, 'worker-a'),
      jobs.claim(pending.id, 'worker-b'),
      jobs.claim(pending.id, 'worker-c'),
    ]);
    expect(claims.filter(({ claimed }) => claimed)).toHaveLength(1);
    expect(
      (await harness.prisma.aiGenerationJob.findUniqueOrThrow({ where: { id: pending.id } }))
        .attempts,
    ).toBe(1);
  });

  it('reclaims an expired lease and fences the stale worker before any bundle write', async () => {
    const expired = await createJob(StudyCoachProcessingStatus.PROCESSING);
    const jobs = harness.app.get(AiGenerationJobService);
    const persistence = harness.app.get(StudyCoachBundlePersistenceService);
    const reclaimed = await jobs.claim(expired.id, 'worker-new');
    expect(reclaimed.claimed).toBe(true);
    expect(await jobs.heartbeat(expired.id, 'old-token', 'worker-old')).toBe(false);

    const before = await harness.prisma.knowledgeMap.count({
      where: { generationJobId: expired.id },
    });
    await expect(
      persistence.persist({
        jobId: expired.id,
        leaseToken: 'old-token',
        studentId: harness.fixture.studentA.id,
        documentId: harness.fixture.materialId,
        documentName: 'stale.pdf',
        subjectId: harness.fixture.subjectId,
        subjectName: 'Synthetic',
        contentHash: expired.contentHash,
        contentVersion: 99,
        generationVersion: 99,
        provider: 'fake',
        model: 'fake',
        usage: null,
        latencyMs: 1,
        pageCount: 1,
        processingMetrics: { totalMs: 1 },
        bundle: validStudyCoachBundle(),
      }),
    ).rejects.toMatchObject({ code: 'STALE_LEASE' });
    expect(
      await harness.prisma.knowledgeMap.count({ where: { generationJobId: expired.id } }),
    ).toBe(before);
  });

  it('rolls back map/topic/concept writes after a controlled middle failure', async () => {
    const documentId = harness.fixture.materialId;
    const mapId = randomBytes(12).toString('hex');
    const topicId = randomBytes(12).toString('hex');
    const conceptId = randomBytes(12).toString('hex');
    createdMapIds.push(mapId);
    await expect(
      harness.prisma.$transaction(async (transaction) => {
        await transaction.knowledgeMap.create({
          data: {
            id: mapId,
            documentId,
            version: 987654,
            status: StudyCoachProcessingStatus.PROCESSING,
          },
        });
        await transaction.knowledgeTopic.create({
          data: {
            id: topicId,
            knowledgeMapId: mapId,
            documentId,
            stableKey: `rollback-${mapId}`,
            name: 'Rollback',
            sourceReferences: [],
          },
        });
        await transaction.knowledgeConcept.create({
          data: {
            id: conceptId,
            topicId,
            documentId,
            stableKey: `rollback-${conceptId}`,
            name: 'Rollback',
            definition: 'Rollback',
            sourceReferences: [],
            version: 987654,
          },
        });
        throw new Error('STUDY_COACH_BUNDLE_MIDDLE_FAILURE');
      }),
    ).rejects.toThrow('STUDY_COACH_BUNDLE_MIDDLE_FAILURE');
    expect(await harness.prisma.knowledgeMap.findUnique({ where: { id: mapId } })).toBeNull();
    expect(await harness.prisma.knowledgeTopic.findUnique({ where: { id: topicId } })).toBeNull();
    expect(
      await harness.prisma.knowledgeConcept.findUnique({ where: { id: conceptId } }),
    ).toBeNull();
  });
});
