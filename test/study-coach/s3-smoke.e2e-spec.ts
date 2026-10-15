import { S3StorageService } from '../../src/modules/academic-data/infrastructure/s3-storage.service';
import request from 'supertest';
import { authorization, createStagingHarness, StagingHarness } from './staging-harness';
import { stagingEnvironment } from './staging-environment';
import { syntheticPdf } from './synthetic-pdf';

const describeS3 =
  stagingEnvironment.enabled &&
  process.env.STUDY_COACH_S3_SMOKE === 'true' &&
  process.env.STUDY_COACH_STAGING_S3_ISOLATION_CONFIRMED === 'true' &&
  process.env.STUDY_COACH_STAGING_S3_BUCKET === process.env.S3_BUCKET_NAME
    ? describe
    : describe.skip;

describeS3('Study Coach real S3 smoke', () => {
  let harness: StagingHarness;
  let createdMaterialId: string | undefined;
  let createdKey: string | undefined;

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    const storage = harness?.app.get(S3StorageService);
    if (createdKey && storage) await storage.deleteObject(createdKey);
    if (createdMaterialId) {
      await harness.prisma.learningMaterial.deleteMany({ where: { id: createdMaterialId } });
    }
    await harness?.close();
  });

  it('uploads, confirms, privately downloads, and cleans up a tiny synthetic PDF', async () => {
    const pdf = syntheticPdf('Synthetic staging document for Study Coach S3 verification.');
    const token = authorization.bearer(harness.fixture.studentA);
    const init = await request(harness.app.getHttpServer())
      .post('/api/v1/study-coach/materials/upload-url')
      .set('Authorization', token)
      .send({
        fileName: `${stagingEnvironment.runId}.pdf`,
        contentType: 'application/pdf',
        fileSize: pdf.length,
        subjectId: harness.fixture.subjectId,
      })
      .expect(201);
    createdMaterialId = init.body.data.material.id as string;
    const uploadUrl = init.body.data.uploadUrl as string;
    const material = await harness.prisma.learningMaterial.findUniqueOrThrow({
      where: { id: createdMaterialId },
    });
    createdKey = material.s3Key;

    const upload = await fetch(uploadUrl, {
      method: 'PUT',
      headers: { 'content-type': 'application/pdf' },
      body: new Uint8Array(pdf),
    });
    expect(upload.ok).toBe(true);
    await request(harness.app.getHttpServer())
      .post(`/api/v1/study-coach/materials/${createdMaterialId}/confirm`)
      .set('Authorization', token)
      .expect(201);
    await request(harness.app.getHttpServer())
      .get(`/api/v1/study-coach/materials/${createdMaterialId}`)
      .set('Authorization', authorization.bearer(harness.fixture.studentB))
      .expect(404);

    const storage = harness.app.get(S3StorageService);
    expect(await storage.getObjectMetadata(createdKey)).toMatchObject({
      size: pdf.length,
      contentType: 'application/pdf',
    });
    const downloadUrl = await storage.createDownloadUrl(createdKey, 'synthetic.pdf');
    expect(new URL(downloadUrl).searchParams.get('X-Amz-Expires')).toBeTruthy();
    const unsigned = new URL(downloadUrl);
    unsigned.search = '';
    expect((await fetch(unsigned)).ok).toBe(false);
    const downloaded = await fetch(downloadUrl);
    expect(Buffer.from(await downloaded.arrayBuffer())).toEqual(pdf);
  }, 120_000);
});
