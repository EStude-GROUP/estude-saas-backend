import { PrismaClient } from '@prisma/client';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';

const prisma = new PrismaClient();
const storage = new S3StorageService();

async function main() {
  const rows = await prisma.learningMaterial.findMany({ select: { s3Key: true } });
  const keys = rows.map((row) => row.s3Key).filter((key) =>
    key.startsWith('teacher-materials/') || key.startsWith('class-materials/'));
  const result = { mode: 'READ_ONLY', checked: 0, signedPresent: 0, signedMissing: 0, signedUnknown: 0,
    anonymousPublic: 0, anonymousForbidden: 0, anonymousNotFound: 0, unknown: 0,
    byPrefix: { 'teacher-materials': { checked: 0, signedPresent: 0, signedMissing: 0, signedUnknown: 0,
        anonymousPublic: 0, anonymousForbidden: 0, anonymousNotFound: 0, unknown: 0 },
      'class-materials': { checked: 0, signedPresent: 0, signedMissing: 0, signedUnknown: 0,
        anonymousPublic: 0, anonymousForbidden: 0, anonymousNotFound: 0, unknown: 0 } } };
  for (const key of keys) {
    const prefix = key.startsWith('teacher-materials/') ? 'teacher-materials' : 'class-materials';
    result.checked++;
    result.byPrefix[prefix].checked++;
    try {
      await storage.getObjectMetadata(key);
      result.signedPresent++; result.byPrefix[prefix].signedPresent++;
    } catch (error) {
      if (error instanceof Error && error.name === 'NotFound') {
        result.signedMissing++; result.byPrefix[prefix].signedMissing++;
      } else { result.signedUnknown++; result.byPrefix[prefix].signedUnknown++; }
    }
    try {
      const url = new URL(await storage.createDownloadUrl(key, 'privacy-audit', 60));
      url.search = '';
      const response = await fetch(url, { headers: { Range: 'bytes=0-0' },
        signal: AbortSignal.timeout(10000), redirect: 'error' });
      await response.body?.cancel();
      if ([200, 206].includes(response.status)) { result.anonymousPublic++; result.byPrefix[prefix].anonymousPublic++; }
      else if (response.status === 403) { result.anonymousForbidden++; result.byPrefix[prefix].anonymousForbidden++; }
      else if (response.status === 404) { result.anonymousNotFound++; result.byPrefix[prefix].anonymousNotFound++; }
      else { result.unknown++; result.byPrefix[prefix].unknown++; }
    } catch { result.unknown++; result.byPrefix[prefix].unknown++; }
  }
  process.stdout.write(`${JSON.stringify(result)}\n`);
}

main().catch((error: unknown) => {
  process.stderr.write(`${error instanceof Error ? error.message : 'Readonly storage audit failed'}\n`);
  process.exitCode = 1;
}).finally(() => prisma.$disconnect());
