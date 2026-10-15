import { Prisma, PrismaClient } from '@prisma/client';
import { remapPracticeQuestions } from '../src/modules/assessment/domain/study-topic-mapping';

async function main() {
  const apply = process.argv.includes('--apply');
  if (process.argv.slice(2).some((argument) => argument !== '--apply'))
    throw new Error('Only --apply is supported; default is a read-only audit.');

  const prisma = new PrismaClient();
  try {
    const sets = await prisma.studyPracticeSet.findMany();
    let analysesChecked = 0;
    let setsChanged = 0;
    let questionsChanged = 0;

    for (const set of sets) {
      const analysis = await prisma.studyAnalysis.findUnique({
        where: { id: set.analysisId },
      });
      if (!analysis?.classId || !analysis.subjectId) continue;
      analysesChecked++;
      const reviews = await prisma.studyAiReview.findMany({
        where: {
          analysisId: analysis.id,
          targetKey: { startsWith: 'TOPIC:' },
        },
      });
      if (!reviews.length) continue;
      const mapped = remapPracticeQuestions(
        set.questions,
        { classId: analysis.classId, subjectId: analysis.subjectId },
        analysis.report,
        reviews,
      );
      if (!mapped.changed) continue;
      const before = Array.isArray(set.questions) ? set.questions : [];
      const changed = mapped.questions.filter(
        (question, index) =>
          question.objectiveId !==
            (before[index] as Record<string, unknown> | undefined)?.objectiveId ||
          question.topicName !== (before[index] as Record<string, unknown> | undefined)?.topicName,
      ).length;
      setsChanged++;
      questionsChanged += changed;
      if (apply) {
        await prisma.studyPracticeSet.update({
          where: { id: set.id },
          data: {
            questions: JSON.parse(JSON.stringify(mapped.questions)) as Prisma.InputJsonValue,
          },
        });
      }
    }

    console.log(
      JSON.stringify(
        {
          mode: apply ? 'APPLY' : 'AUDIT',
          analysesChecked,
          setsChanged,
          questionsChanged,
        },
        null,
        2,
      ),
    );
  } finally {
    await prisma.$disconnect();
  }
}

void main().catch((error: unknown) => {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
});
