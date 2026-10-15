import { BadRequestException, NotFoundException } from '@nestjs/common';
import { PrismaService } from '../../../../database/prisma.service';
import { AssessmentService } from './assessment.service';

const teacherId = '66c9f848f3512d670b292003';
const folderId = '66c9f848f3512d670b292008';
const questionId = '66c9f848f3512d670b292009';

describe('Question bank folders', () => {
  it('limits nesting to three levels on the server', async () => {
    const findFirst = jest.fn().mockResolvedValue({ id: folderId, teacherId, depth: 3 });
    const create = jest.fn();
    const service = new AssessmentService({ questionFolder: { findFirst, create } } as unknown as PrismaService);

    await expect(service.createQuestionFolder({ name: 'Cấp bốn', parentId: folderId }, teacherId))
      .rejects.toBeInstanceOf(BadRequestException);
    expect(findFirst).toHaveBeenCalledWith({ where: { id: folderId, teacherId } });
    expect(create).not.toHaveBeenCalled();
  });

  it('rejects folders owned by another teacher', async () => {
    const findFirst = jest.fn().mockResolvedValue(null);
    const service = new AssessmentService({ questionFolder: { findFirst } } as unknown as PrismaService);

    await expect(service.createQuestionFolder({ name: 'Mới', parentId: folderId }, teacherId))
      .rejects.toBeInstanceOf(NotFoundException);
    expect(findFirst).toHaveBeenCalledWith({ where: { id: folderId, teacherId } });
  });

  it('moves a selection with one bulk write after checking ownership', async () => {
    const findFirst = jest.fn().mockResolvedValue({ id: folderId, teacherId, depth: 1 });
    const findMany = jest.fn().mockResolvedValue([{ id: questionId }]);
    const updateMany = jest.fn().mockResolvedValue({ count: 1 });
    const service = new AssessmentService({
      questionFolder: { findFirst },
      question: { findMany, updateMany },
    } as unknown as PrismaService);

    await expect(service.bulkMoveQuestionsToFolder({ questionIds: [questionId], folderId }, teacherId))
      .resolves.toEqual({ movedCount: 1, folderId });
    expect(findMany).toHaveBeenCalledWith({
      where: {
        id: { in: [questionId] },
        teacherId,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
      select: { id: true },
    });
    expect(updateMany).toHaveBeenCalledTimes(1);
    expect(updateMany).toHaveBeenCalledWith(expect.objectContaining({ data: { folderId } }));
  });

  it('keeps folders with questions or children from being deleted', async () => {
    const remove = jest.fn();
    const service = new AssessmentService({
      questionFolder: {
        findFirst: jest.fn().mockResolvedValue({ id: folderId, teacherId, depth: 1 }),
        count: jest.fn().mockResolvedValue(0),
        delete: remove,
      },
      question: { count: jest.fn().mockResolvedValue(2) },
    } as unknown as PrismaService);

    await expect(service.deleteQuestionFolder(folderId, teacherId))
      .rejects.toBeInstanceOf(BadRequestException);
    expect(remove).not.toHaveBeenCalled();
  });
});
