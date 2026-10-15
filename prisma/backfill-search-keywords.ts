import { PrismaClient } from '@prisma/client';
import { normalizeSearchKeyword } from '../src/common/utils/search-keyword.util';

const prisma = new PrismaClient();
const BATCH_SIZE = 100;

const VIETNAMESE_SUBJECT_NAMES = new Map<string, string>([
  ['biology', 'Sinh học'],
  ['chemistry', 'Hóa học'],
  ['civic education', 'Giáo dục công dân'],
  ['civics', 'Giáo dục công dân'],
  ['fine arts', 'Mỹ thuật'],
  ['foreign language', 'Ngoại ngữ'],
  ['foreign language 1', 'Ngoại ngữ 1'],
  ['foreign language 2', 'Ngoại ngữ 2'],
  ['geography', 'Địa lý'],
  ['history', 'Lịch sử'],
  ['informatics', 'Tin học'],
  ['information technology', 'Tin học'],
  ['literature', 'Ngữ văn'],
  ['mathematics', 'Toán học'],
  ['music', 'Âm nhạc'],
  ['national defense and security education', 'Giáo dục quốc phòng và an ninh'],
  ['natural sciences', 'Khoa học tự nhiên'],
  ['physical education', 'Giáo dục thể chất'],
  ['physics', 'Vật lý'],
  ['social sciences', 'Khoa học xã hội'],
  ['technology', 'Công nghệ'],
]);

function resolveVietnameseSubjectName(name: string, current?: string | null): string {
  return current?.trim() || VIETNAMESE_SUBJECT_NAMES.get(name.trim().toLowerCase()) || name;
}

async function updateInBatches<T>(
  items: T[],
  update: (item: T) => Promise<unknown>,
): Promise<number> {
  for (let offset = 0; offset < items.length; offset += BATCH_SIZE) {
    await Promise.all(items.slice(offset, offset + BATCH_SIZE).map(update));
  }
  return items.length;
}

async function main(): Promise<void> {
  const counts: Record<string, number> = {};

  const users = await prisma.user.findMany({
    select: { id: true, fullName: true, accountName: true },
  });
  counts.users = await updateInBatches(users, (user) =>
    prisma.user.update({
      where: { id: user.id },
      data: { keyword: normalizeSearchKeyword(user.fullName, user.accountName) },
    }),
  );

  const subjects = await prisma.subject.findMany({
    select: { id: true, code: true, name: true, vietnameseName: true, description: true },
  });
  counts.subjects = await updateInBatches(subjects, (subject) =>
    {
      const vietnameseName = resolveVietnameseSubjectName(
        subject.name,
        subject.vietnameseName,
      );
      return prisma.subject.update({
        where: { id: subject.id },
        data: {
          vietnameseName,
          keyword: normalizeSearchKeyword(
            subject.code,
            subject.name,
            vietnameseName,
            subject.description,
          ),
        },
      });
    },
  );

  const classes = await prisma.schoolClass.findMany({
    select: { id: true, code: true, name: true },
  });
  counts.schoolClasses = await updateInBatches(classes, (schoolClass) =>
    prisma.schoolClass.update({
      where: { id: schoolClass.id },
      data: { keyword: normalizeSearchKeyword(schoolClass.code, schoolClass.name) },
    }),
  );

  const topics = await prisma.topic.findMany({
    select: { id: true, name: true, description: true },
  });
  counts.topics = await updateInBatches(topics, (topic) =>
    prisma.topic.update({
      where: { id: topic.id },
      data: { keyword: normalizeSearchKeyword(topic.name, topic.description) },
    }),
  );

  const classTopics = await prisma.classTopic.findMany({
    select: {
      id: true,
      classId: true,
      subjectId: true,
      name: true,
      description: true,
    },
  });
  counts.classTopics = await updateInBatches(classTopics, (topic) =>
    prisma.classTopic.update({
      where: { id: topic.id },
      data: { keyword: normalizeSearchKeyword(topic.name, topic.description) },
    }),
  );

  const questions = await prisma.question.findMany({
    select: {
      id: true,
      content: true,
      subjectName: true,
      topicName: true,
      explanation: true,
    },
  });
  counts.questions = await updateInBatches(questions, (question) =>
    prisma.question.update({
      where: { id: question.id },
      data: {
        keyword: normalizeSearchKeyword(
          question.content,
          question.subjectName,
          question.topicName,
          question.explanation,
        ),
      },
    }),
  );

  const exams = await prisma.exam.findMany({
    select: {
      id: true,
      title: true,
      subjectName: true,
      className: true,
      topicName: true,
      description: true,
    },
  });
  counts.exams = await updateInBatches(exams, (exam) =>
    prisma.exam.update({
      where: { id: exam.id },
      data: {
        keyword: normalizeSearchKeyword(
          exam.title,
          exam.subjectName,
          exam.className,
          exam.topicName,
          exam.description,
        ),
      },
    }),
  );

  const assignments = await prisma.subjectTeacherAssignment.findMany({
    select: { id: true, teacherId: true, subjectId: true, classId: true },
  });
  const usersById = new Map(users.map((user) => [user.id, user]));
  const subjectsById = new Map(subjects.map((subject) => [subject.id, subject]));
  const classesById = new Map(classes.map((schoolClass) => [schoolClass.id, schoolClass]));
  counts.subjectTeacherAssignments = await updateInBatches(assignments, (assignment) => {
    const teacher = usersById.get(assignment.teacherId);
    const subject = subjectsById.get(assignment.subjectId);
    const schoolClass = classesById.get(assignment.classId);
    return prisma.subjectTeacherAssignment.update({
      where: { id: assignment.id },
      data: {
        keyword: normalizeSearchKeyword(
          teacher?.fullName,
          teacher?.accountName,
          subject?.code,
          subject?.name,
          schoolClass?.code,
          schoolClass?.name,
        ),
      },
    });
  });

  const materials = await prisma.learningMaterial.findMany({
    select: {
      id: true,
      originalName: true,
      mimeType: true,
      topicId: true,
    },
  });
  const materialAssignments = await prisma.learningMaterialAssignment.findMany({
    select: { materialId: true, topicId: true },
  });
  const classTopicsById = new Map(classTopics.map((topic) => [topic.id, topic]));
  const topicIdsByMaterialId = new Map<string, string[]>();
  materialAssignments.forEach((assignment) => {
    const topicIds = topicIdsByMaterialId.get(assignment.materialId) ?? [];
    topicIds.push(assignment.topicId);
    topicIdsByMaterialId.set(assignment.materialId, topicIds);
  });
  counts.learningMaterials = await updateInBatches(materials, (material) => {
    const topicIds = [
      material.topicId,
      ...(topicIdsByMaterialId.get(material.id) ?? []),
    ].filter((id): id is string => Boolean(id));
    const assignedTopics = [...new Set(topicIds)]
      .map((id) => classTopicsById.get(id))
      .filter((topic): topic is NonNullable<typeof topic> => Boolean(topic));
    return prisma.learningMaterial.update({
      where: { id: material.id },
      data: {
        keyword: normalizeSearchKeyword(
          material.originalName,
          material.mimeType,
          assignedTopics.flatMap((topic) => {
            const schoolClass = classesById.get(topic.classId);
            const subject = subjectsById.get(topic.subjectId);
            return [
              topic.name,
              topic.description,
              schoolClass?.code,
              schoolClass?.name,
              subject?.code,
              subject?.name,
            ];
          }),
        ),
      },
    });
  });

  console.log('Đã backfill keyword:', counts);
}

main()
  .catch((error: unknown) => {
    console.error('Backfill keyword thất bại', error);
    process.exitCode = 1;
  })
  .finally(async () => {
    await prisma.$disconnect();
  });
