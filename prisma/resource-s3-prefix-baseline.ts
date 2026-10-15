import { createHash } from 'node:crypto';
import { ListObjectsV2Command, S3Client } from '@aws-sdk/client-s3';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';

const bucket = process.env.S3_BUCKET_NAME?.trim();
const region = process.env.AWS_REGION?.trim();
const accessKeyId = process.env.AWS_ACCESS_KEY_ID?.trim();
const secretAccessKey = process.env.AWS_SECRET_ACCESS_KEY?.trim();
if (!bucket || !region || !accessKeyId || !secretAccessKey) throw new Error('Missing S3 configuration');
const client = new S3Client({ region, credentials: { accessKeyId, secretAccessKey } });
const storage = new S3StorageService();

async function main() {
  const checks = [];
  for (const prefix of ['avatars/', 'study-coach/', 'teacher-materials/', 'class-materials/']) {
    const page = await client.send(new ListObjectsV2Command({ Bucket: bucket, Prefix: prefix, MaxKeys: 1 }));
    const key = page.Contents?.[0]?.Key;
    if (!key) { checks.push({ prefix, found: false }); continue; }
    let status: number | string;
    let signedStatus: number | string;
    let anonymousNoCacheStatus: number | string;
    let hostname: string | undefined;
    try {
      const url = new URL(await storage.createDownloadUrl(key, 'prefix-baseline', 60));
      hostname = url.hostname;
      const signed = await fetch(url, { headers: { Range: 'bytes=0-0' }, redirect: 'error', signal: AbortSignal.timeout(10000) });
      signedStatus = signed.status;
      await signed.body?.cancel();
      url.search = '';
      const response = await fetch(url, { headers: { Range: 'bytes=0-0' }, redirect: 'error', signal: AbortSignal.timeout(10000) });
      status = response.status;
      await response.body?.cancel();
      url.searchParams.set('privacy-nonce', Date.now().toString());
      const noCache = await fetch(url, { headers: { Range: 'bytes=0-0', 'Cache-Control': 'no-cache' }, redirect: 'error', signal: AbortSignal.timeout(10000) });
      anonymousNoCacheStatus = noCache.status;
      await noCache.body?.cancel();
    } catch (error) { status = error instanceof Error ? error.name : 'UnknownError'; signedStatus = 'UNKNOWN'; anonymousNoCacheStatus = 'UNKNOWN'; }
    checks.push({ prefix, found: true, keySha256: createHash('sha256').update(key).digest('hex'), hostname, signedStatus, anonymousStatus: status, anonymousNoCacheStatus });
  }
  process.stdout.write(JSON.stringify({ mode: 'READ_ONLY', runAt: new Date().toISOString(), bucket, checks }) + '\n');
}

main().catch((error: unknown) => {
  process.stderr.write(`${error instanceof Error ? error.message : 'Baseline failed'}\n`);
  process.exitCode = 1;
}).finally(() => client.destroy());
