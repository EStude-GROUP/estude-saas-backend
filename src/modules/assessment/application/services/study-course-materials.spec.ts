import { Prisma } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { listStudyCourseMaterials } from './study-course-materials';

describe('study course material scope', () => {
  it('includes owned subject library PDFs without class attachment and excludes unusable or foreign materials', async () => {
    const material = {
      id: 'library',
      teacherId: 'teacher',
      subjectId: 'subject',
      purpose: 'COURSE_MATERIAL',
      status: 'READY',
      deletedAt: null,
      mimeType: 'application/pdf',
      originalName: 'History.pdf',
    };
    const library = jest
      .fn()
      .mockResolvedValue([
        material,
        { ...material, id: 'foreign-teacher', teacherId: 'other' },
        { ...material, id: 'foreign-subject', subjectId: 'other' },
        { ...material, id: 'pending', status: 'PENDING' },
        { ...material, id: 'deleted', deletedAt: new Date() },
        { ...material, id: 'private', purpose: 'STUDY_COACH' },
        { ...material, id: 'image', mimeType: 'image/png', originalName: 'image.png' },
      ]);
    const attached = { ...material, id: 'attached', subjectId: null, purpose: null };
    const prisma = {
      learningMaterial: { findMany: library },
      classTopic: {
        findMany: jest.fn<Promise<unknown[]>, [Prisma.ClassTopicFindManyArgs]>().mockResolvedValue([
          {
            name: 'Chủ đề chương I',
            materials: [attached, material],
            materialAssignments: [{ material: attached }],
          },
        ]),
      },
    };
    const scope = {
      classId: 'class',
      subjectId: 'subject',
      teacherId: 'teacher',
      title: 'Exam title',
      id: 'exam',
    };
    const result = await listStudyCourseMaterials(prisma as unknown as PrismaService, scope);
    expect(result.map((item) => item.id)).toEqual(['attached', 'library']);
    expect(result).toEqual([
      expect.objectContaining({ id: 'attached', topicNames: ['Chủ đề chương I'] }),
      expect.objectContaining({ id: 'library', topicNames: ['Chủ đề chương I'] }),
    ]);
    expect(library).toHaveBeenCalledWith(
      expect.objectContaining({
        where: expect.objectContaining({
          teacherId: 'teacher',
          subjectId: 'subject',
          status: 'READY',
        }) as unknown,
      }),
    );
    expect(prisma.classTopic.findMany).toHaveBeenCalledWith(
      expect.objectContaining({
        where: expect.objectContaining({
          classId: 'class',
          subjectId: 'subject',
          teacherId: 'teacher',
        }) as unknown,
      }),
    );
    expect(prisma.classTopic.findMany.mock.calls[0][0].where).not.toHaveProperty('title');
    expect(prisma.classTopic.findMany.mock.calls[0][0].where).not.toHaveProperty('id');
  });
});
