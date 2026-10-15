import { Prisma, PrismaClient } from '@prisma/client';
import { PrismaService } from '../src/database/prisma.service';
import { prepareStudyEvidenceIndexes } from '../src/database/migrations/study-evidence-indexes';
import { readExamEvidenceSnapshot } from '../src/modules/assessment/domain/learning-evidence';
import { isAssignedExamRecord } from '../src/modules/assessment/domain/assigned-exam';
import { StudyEvidenceService } from '../src/modules/assessment/application/services/study-evidence.service';
import { StudyPracticeAttemptService } from '../src/modules/assessment/application/services/study-practice-attempt.service';

async function main() {
  const apply = process.argv.includes('--apply');
  if (process.argv.slice(2).some((arg) => arg !== '--apply'))
    throw new Error('Only --apply is supported; default is a read-only audit.');
  const prisma = new PrismaClient();
  try {
    const indexes = await prepareStudyEvidenceIndexes(prisma, apply);
    const service = new StudyEvidenceService(prisma as PrismaService);
    const practice = new StudyPracticeAttemptService(prisma as PrismaService, service);
    const stats = {
      pendingPracticeSets: 0,
      preservedPracticeSets: 0,
      skippedPracticeSets: 0,
      submittedExamAttempts: 0,
      capturedExamAttempts: 0,
      attemptsWithoutSnapshot: 0,
      invalidSnapshots: 0,
    };
    let cursor: string | undefined;
    while (true) {
      const sets = await prisma.studyPracticeSet.findMany({
        where: {
          OR: [{ activeAttemptId: null }, { activeAttemptId: { isSet: false } }],
        },
        orderBy: { id: 'asc' },
        take: 100,
        ...(cursor ? { cursor: { id: cursor }, skip: 1 } : {}),
      });
      if (!sets.length) break;
      for (const set of sets) {
        stats.pendingPracticeSets++;
        if (!apply) continue;
        const analysis = await prisma.studyAnalysis.findUnique({ where: { id: set.analysisId } });
        const exam = analysis?.examId
          ? await prisma.exam.findUnique({ where: { id: analysis.examId } })
          : null;
        if (!exam || !isAssignedExamRecord(exam) || analysis?.studentId !== set.studentId) {
          stats.skippedPracticeSets++;
          continue;
        }
        await practice.preserveRemainingResult(set, exam);
        stats.preservedPracticeSets++;
      }
      cursor = sets.at(-1)!.id;
    }
    cursor = undefined;
    while (true) {
      const attempts: Prisma.ExamAttemptGetPayload<object>[] = await prisma.examAttempt.findMany({
        where: { status: 'SUBMITTED' },
        orderBy: { id: 'asc' },
        take: 100,
        ...(cursor ? { cursor: { id: cursor }, skip: 1 } : {}),
      });
      if (!attempts.length) break;
      for (const attempt of attempts) {
        const exam = await prisma.exam.findUnique({ where: { id: attempt.examId } });
        if (!exam || !isAssignedExamRecord(exam)) continue;
        stats.submittedExamAttempts++;
        if (!Array.isArray(attempt.questionSnapshot) || !attempt.questionSnapshot.length) {
          stats.attemptsWithoutSnapshot++;
          continue;
        }
        if (!readExamEvidenceSnapshot(exam, attempt.questionSnapshot).questions.length) {
          stats.invalidSnapshots++;
          continue;
        }
        if (apply && (await service.captureExam(attempt, exam))) stats.capturedExamAttempts++;
      }
      cursor = attempts.at(-1)!.id;
    }
    console.log(
      JSON.stringify(
        {
          mode: apply ? 'APPLY' : 'AUDIT',
          indexes,
          stats,
          note: 'Only the remaining legacy result can be preserved. Overwritten attempts cannot be recovered. Legacy snapshots remain ineligible as trusted baselines.',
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
