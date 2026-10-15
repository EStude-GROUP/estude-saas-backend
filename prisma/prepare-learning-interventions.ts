import { PrismaClient } from '@prisma/client';
import { prepareLearningInterventionIndexes } from '../src/database/migrations/learning-intervention-indexes';

async function main() {
  const apply = process.argv.includes('--apply');
  if (process.argv.slice(2).some((arg) => arg !== '--apply'))
    throw new Error('Only --apply is supported; default is a read-only audit.');
  const prisma = new PrismaClient();
  try {
    const indexes = await prepareLearningInterventionIndexes(prisma, apply);
    console.log(JSON.stringify({ mode: apply ? 'APPLY' : 'AUDIT', indexes }, null, 2));
  } finally {
    await prisma.$disconnect();
  }
}

void main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
});
