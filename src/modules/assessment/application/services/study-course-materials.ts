import { PrismaService } from '../../../../database/prisma.service';

const active = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };

/** Course documents owned by the teacher: attached to this class, or tagged with this subject. */
export async function listStudyCourseMaterials(
  prisma: PrismaService,
  scope: { classId: string; subjectId: string; teacherId: string },
) {
  const [topics, library] = await Promise.all([
    prisma.classTopic.findMany({
      where: {
        classId: scope.classId,
        subjectId: scope.subjectId,
        teacherId: scope.teacherId,
        ...active,
      },
      include: { materials: true, materialAssignments: { include: { material: true } } },
    }),
    prisma.learningMaterial.findMany({
      where: {
        teacherId: scope.teacherId,
        subjectId: scope.subjectId,
        status: 'READY',
        AND: [
          active,
          {
            OR: [{ purpose: 'COURSE_MATERIAL' }, { purpose: null }, { purpose: { isSet: false } }],
          },
        ],
      },
    }),
  ]);
  const candidates = [
    ...topics.flatMap((topic) => [
      ...topic.materials.map((material) => ({ material, topicName: topic.name })),
      ...topic.materialAssignments.map((assignment) => ({
        material: assignment.material,
        topicName: topic.name,
      })),
    ]),
    ...library.map((material) => ({ material, topicName: null })),
  ];
  const usable = candidates.filter(
    ({ material }) =>
      material.teacherId === scope.teacherId &&
      (!material.subjectId || material.subjectId === scope.subjectId) &&
      (!material.purpose || material.purpose === 'COURSE_MATERIAL') &&
      material.status === 'READY' &&
      !material.deletedAt &&
      (material.mimeType === 'application/pdf' ||
        material.originalName.toLowerCase().endsWith('.pdf')),
  );
  return [
    ...new Map(
      usable.map(({ material }) => [
        material.id,
        {
          id: material.id,
          originalName: material.originalName,
          mimeType: material.mimeType,
          topicNames: [
            ...new Set(
              usable
                .filter((item) => item.material.id === material.id)
                .map((item) => item.topicName)
                .filter((name): name is string => Boolean(name)),
            ),
          ],
        },
      ]),
    ).values(),
  ];
}
