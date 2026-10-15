import { ListObjectsV2Command, S3Client } from '@aws-sdk/client-s3';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';

async function main() {
  const bucket = process.env.S3_BUCKET_NAME?.trim();
  const region = process.env.AWS_REGION?.trim();
  const accessKeyId = process.env.AWS_ACCESS_KEY_ID?.trim();
  const secretAccessKey = process.env.AWS_SECRET_ACCESS_KEY?.trim();
  if (!bucket || !region || !accessKeyId || !secretAccessKey) throw new Error('Missing S3 config');
  const client = new S3Client({ region, credentials: { accessKeyId, secretAccessKey } });
  try {
    const key = (await client.send(new ListObjectsV2Command({ Bucket: bucket, Prefix: 'teacher-materials/', MaxKeys: 1 }))).Contents?.[0]?.Key;
    if (!key) throw new Error('No Resource object exists for expiry test');
    const url = await new S3StorageService().createDownloadUrl(key, 'expiry-check', 1);
    await new Promise((done) => setTimeout(done, 3000));
    const response = await fetch(url, { headers: { Range: 'bytes=0-0' }, signal: AbortSignal.timeout(10000) });
    await response.body?.cancel();
    process.stdout.write(JSON.stringify({ mode: 'READ_ONLY', expiresInSeconds: 1, waitedMs: 3000, expiredSignedGet: response.status }) + '\n');
    if (response.status !== 403) throw new Error('Expired URL did not fail as expected');
  } finally { client.destroy(); }
}

main().catch((error: unknown) => {
  process.stderr.write(`${error instanceof Error ? error.message : 'Expiry test failed'}\n`);
  process.exitCode = 1;
});
