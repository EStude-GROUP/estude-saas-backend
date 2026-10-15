import { PrismaClient } from '@prisma/client';

// Add only this feature's index; never push or alter unrelated application indexes.
async function main() {
  const prisma = new PrismaClient();
  try {
    await prisma.$runCommandRaw({
      createIndexes: 'exam_class_analyses',
      indexes: [{ key: { status: 1, lease_expires_at: 1 }, name: 'exam_class_analyses_status_lease_expires_at_idx' }],
    });
    console.log('Exam analysis queue index is ready.');
  } finally {
    await prisma.$disconnect();
  }
}

void main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
});
