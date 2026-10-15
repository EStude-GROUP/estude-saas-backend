import { PrismaClient } from '@prisma/client';

const prisma = new PrismaClient();

async function main() {
  const [courses, teachers, enrollments, topics, lessons, resources, materials, progress, resourceDescriptions] = await Promise.all([
    prisma.courseOffering.count(),
    prisma.courseTeacherAssignment.count(),
    prisma.courseEnrollment.count(),
    prisma.classTopic.count(),
    prisma.lesson.count(),
    prisma.lessonResource.count(),
    prisma.learningMaterial.count(),
    prisma.studentResourceProgress.count(),
    prisma.lessonResource.findMany({ select: { description: true } }),
  ]);
  process.stdout.write(`${JSON.stringify({ mode: 'READ_ONLY', courses, teachers, enrollments,
    topics, lessons, resources, materials, progress,
    descriptionRead: { rows: resourceDescriptions.length,
      missingOrNull: resourceDescriptions.filter((row) => row.description === null).length,
      populated: resourceDescriptions.filter((row) => row.description !== null).length } })}\n`);
}

main().catch((error: unknown) => {
  process.stderr.write(`${error instanceof Error ? error.message : 'Readonly audit failed'}\n`);
  process.exitCode = 1;
}).finally(() => prisma.$disconnect());
