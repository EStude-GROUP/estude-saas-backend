import {
  ExamKind,
  LearningMaterialPurpose,
  QuestionOrigin,
  StudyAnalysisScopeType,
  UserRole,
} from '@prisma/client';
import { PrismaClient } from '@prisma/client';

const prisma = new PrismaClient();
const apply = process.argv.includes('--apply');

async function main(): Promise<void> {
  const [materials, examCount, manualQuestionCount, aiQuestionCount, attemptCount, analysisCount] =
    await Promise.all([
      prisma.learningMaterial.findMany({
        where: {
          OR: [
            { ownerId: null },
            { ownerId: { isSet: false } },
            { ownerRole: null },
            { ownerRole: { isSet: false } },
            { purpose: null },
            { purpose: { isSet: false } },
            { contentVersion: null },
            { contentVersion: { isSet: false } },
          ],
        },
        select: {
          id: true,
          teacherId: true,
          ownerId: true,
          ownerRole: true,
          purpose: true,
          contentVersion: true,
        },
      }),
      prisma.exam.count({ where: { OR: [{ kind: null }, { kind: { isSet: false } }] } }),
      prisma.question.count({
        where: {
          generatedByAi: { not: true },
          OR: [{ origin: null }, { origin: { isSet: false } }],
        },
      }),
      prisma.question.count({
        where: {
          generatedByAi: true,
          OR: [{ origin: null }, { origin: { isSet: false } }],
        },
      }),
      prisma.examAttempt.count({
        where: { OR: [{ analyticsVersion: null }, { analyticsVersion: { isSet: false } }] },
      }),
      prisma.studyAnalysis.count({
        where: {
          OR: [
            { scopeType: null },
            { scopeType: { isSet: false } },
            { analyticsVersion: null },
            { analyticsVersion: { isSet: false } },
          ],
        },
      }),
    ]);

  const report = {
    mode: apply ? 'APPLY' : 'DRY_RUN',
    learningMaterials: materials.length,
    exams: examCount,
    manualQuestions: manualQuestionCount,
    teacherAiQuestions: aiQuestionCount,
    examAttempts: attemptCount,
    studyAnalyses: analysisCount,
  };
  console.log(JSON.stringify(report, null, 2));
  if (!apply) return;

  for (const material of materials) {
    if (!material.teacherId && !material.ownerId) {
      throw new Error(`LearningMaterial ${material.id} has no legacy or generic owner`);
    }
    if (!material.ownerRole && material.ownerId && material.ownerId !== material.teacherId) {
      throw new Error(`LearningMaterial ${material.id} has an owner whose role cannot be inferred`);
    }
    await prisma.learningMaterial.update({
      where: { id: material.id },
      data: {
        ownerId: material.ownerId ?? material.teacherId,
        ownerRole: material.ownerRole ?? UserRole.TEACHER,
        purpose: material.purpose ?? LearningMaterialPurpose.COURSE_MATERIAL,
        contentVersion: material.contentVersion ?? 1,
      },
    });
  }

  await Promise.all([
    prisma.exam.updateMany({
      where: { OR: [{ kind: null }, { kind: { isSet: false } }] },
      data: { kind: ExamKind.ASSIGNED_EXAM },
    }),
    prisma.question.updateMany({
      where: {
        generatedByAi: { not: true },
        OR: [{ origin: null }, { origin: { isSet: false } }],
      },
      data: { origin: QuestionOrigin.MANUAL },
    }),
    prisma.question.updateMany({
      where: {
        generatedByAi: true,
        OR: [{ origin: null }, { origin: { isSet: false } }],
      },
      data: { origin: QuestionOrigin.TEACHER_AI },
    }),
    prisma.examAttempt.updateMany({
      where: { OR: [{ analyticsVersion: null }, { analyticsVersion: { isSet: false } }] },
      data: { analyticsVersion: 1 },
    }),
    prisma.studyAnalysis.updateMany({
      where: { OR: [{ scopeType: null }, { scopeType: { isSet: false } }] },
      data: { scopeType: StudyAnalysisScopeType.EXAM_ATTEMPT },
    }),
    prisma.studyAnalysis.updateMany({
      where: { OR: [{ analyticsVersion: null }, { analyticsVersion: { isSet: false } }] },
      data: { analyticsVersion: 1 },
    }),
  ]);
}

main()
  .catch((error: unknown) => {
    console.error(error instanceof Error ? error.message : 'Study Coach backfill failed');
    process.exitCode = 1;
  })
  .finally(async () => {
    await prisma.$disconnect();
  });
