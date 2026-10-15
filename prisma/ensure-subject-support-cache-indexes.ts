import { PrismaClient } from '@prisma/client';

// Creates only the indexes required by the durable subject-support cache.
async function main() {
  const prisma = new PrismaClient();
  try {
    await prisma.$runCommandRaw({
      createIndexes: 'subject_support_report_caches',
      indexes: [
        {
          key: { refresh_after: 1, lease_expires_at: 1 },
          name: 'subject_support_cache_refresh_lease_idx',
        },
        {
          key: { teacher_id: 1, class_id: 1, subject_id: 1 },
          name: 'subject_support_cache_scope_idx',
        },
      ],
    });
    console.log('Subject support cache indexes are ready.');
  } finally {
    await prisma.$disconnect();
  }
}

void main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
});
