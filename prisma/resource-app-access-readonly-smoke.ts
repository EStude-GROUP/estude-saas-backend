import { randomUUID } from 'node:crypto';
import { PrismaClient } from '@prisma/client';
import { ContentService } from '../src/modules/academic-data/application/services/content.service';
import { S3StorageService } from '../src/modules/academic-data/infrastructure/s3-storage.service';
import { PrismaService } from '../src/database/prisma.service';

const prisma = new PrismaClient();
const storage = new S3StorageService();
const service = new ContentService(prisma as unknown as PrismaService, storage);

async function status(url: string) {
  const response = await fetch(url, { headers: { Range: 'bytes=0-0' }, signal: AbortSignal.timeout(10000) });
  await response.body?.cancel();
  return response.status;
}

async function main() {
  const resources = await prisma.lessonResource.findMany({
    where: { materialId: { not: null } },
    include: { material: true, lesson: { include: { topic: true } } },
  });
  const result = { mode: 'READ_ONLY_APP_ACCESS', resourceCandidates: resources.length,
    teacherAuthorizedSignedGet: 'NOT_TESTED', teacherUnauthorized: 'NOT_TESTED',
    studentAuthorizedSignedGet: 'NOT_TESTED', studentUnauthorized: 'NOT_TESTED',
    teacherCandidatesFailed: 0, databaseWrites: 0 };
  for (const resource of resources) {
    const topic = resource.lesson.topic;
    const assignment = await prisma.subjectTeacherAssignment.findFirst({
      where: { classId: topic.classId, subjectId: topic.subjectId, isActive: true },
      select: { teacherId: true },
    });
    if (assignment && result.teacherAuthorizedSignedGet !== '206') {
      try {
        const access = await service.teacherResourceAccess({ id: assignment.teacherId, role: 'TEACHER' }, resource.id);
        if (access.kind === 'FILE') result.teacherAuthorizedSignedGet = String(await status(access.url));
      } catch (error) {
        result.teacherCandidatesFailed++;
        result.teacherAuthorizedSignedGet = error instanceof Error ? error.name : 'ERROR';
      }
    }
    if (result.teacherUnauthorized === 'NOT_TESTED') {
      try {
        await service.teacherResourceAccess({ id: randomUUID(), role: 'TEACHER' }, resource.id);
        result.teacherUnauthorized = 'UNEXPECTED_ALLOWED';
      } catch (error) { result.teacherUnauthorized = error instanceof Error ? error.name : 'ERROR'; }
    }
    if (result.studentUnauthorized === 'NOT_TESTED') {
      const active = await prisma.classStudentEnrollment.findMany({
        where: { classId: topic.classId, isActive: true }, select: { studentId: true },
      });
      const outsider = await prisma.user.findFirst({
        where: { role: 'STUDENT', id: { notIn: active.map((row) => row.studentId) } }, select: { id: true },
      });
      if (outsider) {
        try {
          await service.studentResourceAccess(outsider.id, resource.id);
          result.studentUnauthorized = 'UNEXPECTED_ALLOWED';
        } catch (error) { result.studentUnauthorized = error instanceof Error ? error.name : 'ERROR'; }
      }
    }
    if (result.studentAuthorizedSignedGet === 'NOT_TESTED') {
      const enrollments = await prisma.classStudentEnrollment.findMany({
        where: { classId: topic.classId, isActive: true }, select: { studentId: true }, take: 100,
      });
      for (const enrollment of enrollments) {
        try {
          const access = await service.studentResourceAccess(enrollment.studentId, resource.id);
          if (access.kind === 'FILE') { result.studentAuthorizedSignedGet = String(await status(access.url)); break; }
        } catch { /* This student may not be in the published audience. */ }
      }
    }
  }
  process.stdout.write(JSON.stringify(result) + '\n');
}

main().catch((error: unknown) => {
  process.stderr.write(`${error instanceof Error ? error.message : 'Resource app access smoke failed'}\n`);
  process.exitCode = 1;
}).finally(() => prisma.$disconnect());
