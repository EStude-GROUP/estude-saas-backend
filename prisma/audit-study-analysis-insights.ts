import { PrismaClient } from '@prisma/client';

// Read-only preflight. DDL is intentionally an operator-managed staged change.
async function main() {
  if (process.argv.includes('--apply')) throw new Error('This audit is read-only');
  const prisma = new PrismaClient();
  try {
    const indexes = await prisma.$runCommandRaw({
      listIndexes: 'study_analyses',
      cursor: { batchSize: 100 },
    });
    const duplicateCounts = await prisma.studyAnalysis.aggregateRaw({
      pipeline: [
        { $match: { attempt_id: { $type: 'objectId' } } },
        { $group: { _id: '$attempt_id', count: { $sum: 1 } } },
        { $match: { count: { $gt: 1 } } },
        { $count: 'duplicateAttemptGroups' },
      ],
    });
    const [total, withoutAttempt] = await Promise.all([
      prisma.studyAnalysis.count(),
      prisma.studyAnalysis.count({
        where: { OR: [{ attemptId: null }, { attemptId: { isSet: false } }] },
      }),
    ]);
    console.log(
      JSON.stringify(
        {
          mode: 'DRY_RUN',
          total,
          withoutAttempt,
          duplicateCounts,
          indexes,
          requiredPartialIndex: {
            name: 'study_analyses_attempt_id_present_unique',
            key: { attempt_id: 1 },
            unique: true,
            partialFilterExpression: { attempt_id: { $type: 'objectId' } },
          },
        },
        null,
        2,
      ),
    );
  } finally {
    await prisma.$disconnect();
  }
}
main().catch(() => {
  // Do not print database connection strings embedded in driver errors.
  console.error('StudyAnalysis read-only audit failed. Check connection and audit permissions.');
  process.exitCode = 1;
});
