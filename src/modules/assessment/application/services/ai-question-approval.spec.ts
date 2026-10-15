import { BadRequestException, ConflictException, NotFoundException } from '@nestjs/common';
import { Prisma } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { AiQuestionGenerationService } from './ai-question-generation.service';
import { MaterialRagService } from './material-rag.service';
import { GeminiQuestionService } from './gemini-question.service';
import { DifficultySettingsService } from './difficulty-settings.service';

function setup(quantity = 20) {
  const records = Array.from({ length: quantity }, (_, index) => ({
    id: `q${index}`,
    teacherId: 'teacher',
    materialId: 'material',
    content: `Câu hỏi minh họa ${index}`,
    type: 'SINGLE_CHOICE',
    difficulty: 'MEDIUM',
    subjectId: '',
    subjectName: '',
    topicId: '',
    topicName: '',
    options: ['a', 'b', 'c', 'd'].map((id) => ({ id, label: id, text: `Lựa chọn ${id}` })),
    correctOptionIds: ['a'],
    explanation: 'Giải thích',
    defaultPoints: 1,
    source: { page: 1 },
    status: 'PENDING',
    updatedAt: new Date(),
  }));
  const bank: Array<Record<string, unknown>> = [];
  const findMany = jest
    .fn()
    .mockImplementation(({ where }: { where: { id: { in: string[] } } }) =>
      records.filter((record) => where.id.in.includes(record.id)),
    );
  const updateMany = jest
    .fn<Promise<{ count: number }>, [Prisma.GeneratedQuestionUpdateManyArgs]>()
    .mockImplementation(() => {
      records.forEach((record) => {
        record.status = 'APPROVED';
      });
      return Promise.resolve({ count: records.length });
    });
  const createMany = jest
    .fn<Promise<{ count: number }>, [{ data: Prisma.QuestionCreateManyInput[] }]>()
    .mockImplementation(({ data }) => {
      bank.push(...data.map((record, index) => ({ ...record, id: `bank${index}` })));
      return Promise.resolve({ count: data.length });
    });
  const tx = {
    generatedQuestion: { findMany, updateMany },
    question: { findMany: jest.fn().mockImplementation(() => bank), createMany },
    questionFolder: { findFirst: jest.fn().mockResolvedValue({ id: 'folder' }) },
  };
  const transaction = jest
    .fn()
    .mockImplementation((action: (client: Prisma.TransactionClient) => unknown) =>
      action(tx as unknown as Prisma.TransactionClient),
    );
  const service = new AiQuestionGenerationService(
    { $transaction: transaction } as unknown as PrismaService,
    {} as MaterialRagService,
    {} as GeminiQuestionService,
    {} as DifficultySettingsService,
  );
  return { service, records, bank, findMany, updateMany, createMany, transaction, folderFindFirst: tx.questionFolder.findFirst };
}

describe('atomic AI question bulk approval', () => {
  it('inserts twenty questions with one createMany and updates statuses with one updateMany', async () => {
    const { service, records, createMany, updateMany, transaction } = setup();
    const ids = records.map((record) => record.id).reverse();
    const result = await service.approveMany(ids, 'teacher');
    expect(transaction).toHaveBeenCalledTimes(1);
    expect(createMany).toHaveBeenCalledTimes(1);
    expect(updateMany).toHaveBeenCalledTimes(1);
    expect(createMany.mock.calls[0][0].data).toHaveLength(20);
    expect(updateMany.mock.calls[0][0].where).toMatchObject({
      teacherId: 'teacher',
      id: { in: ids },
    });
    expect(result.map((item) => item.generatedQuestion.id)).toEqual(ids);
    expect(result.every((item) => item.generatedQuestion.status === 'APPROVED')).toBe(true);
    expect(createMany.mock.calls[0][0].data[0]).toMatchObject({
      generatedQuestionId: ids[0],
      sourceMaterialId: 'material',
      origin: 'TEACHER_AI',
    });
  });

  it('reuses the bank entries after a repeated bulk request or individual approval', async () => {
    const { service, records, createMany, bank } = setup(2);
    await service.approveMany(
      records.map((record) => record.id),
      'teacher',
    );
    const single = await service.approve(records[0].id, 'teacher');
    expect(single.question.id).toBe('bank0');
    expect(bank).toHaveLength(2);
    expect(createMany).toHaveBeenCalledTimes(1);
  });

  it('files approved questions in the selected teacher folder inside the approval transaction', async () => {
    const { service, createMany, folderFindFirst } = setup(2);
    await service.approveMany(['q0', 'q1'], 'teacher', 'folder');
    expect(folderFindFirst).toHaveBeenCalledWith({
      where: { id: 'folder', teacherId: 'teacher' }, select: { id: true },
    });
    expect(createMany.mock.calls[0][0].data).toEqual(expect.arrayContaining([
      expect.objectContaining({ folderId: 'folder' }),
    ]));
  });

  it('uses the selected folder for individual approval as well', async () => {
    const { service, createMany } = setup(1);
    await service.approve('q0', 'teacher', 'folder');
    expect(createMany.mock.calls[0][0].data[0]).toMatchObject({ folderId: 'folder' });
  });

  it('rejects a folder outside the teacher account before approving', async () => {
    const { service, folderFindFirst, createMany, updateMany } = setup(1);
    folderFindFirst.mockResolvedValue(null);
    await expect(service.approveMany(['q0'], 'teacher', 'foreign-folder'))
      .rejects.toBeInstanceOf(NotFoundException);
    expect(createMany).not.toHaveBeenCalled();
    expect(updateMany).not.toHaveBeenCalled();
  });

  it('refuses missing/foreign ids before any write', async () => {
    const { service, createMany, updateMany } = setup(1);
    await expect(service.approveMany(['q0', 'foreign'], 'teacher')).rejects.toBeInstanceOf(
      NotFoundException,
    );
    expect(createMany).not.toHaveBeenCalled();
    expect(updateMany).not.toHaveBeenCalled();
  });

  it('validates the complete batch before claiming or inserting anything', async () => {
    const { service, records, createMany, updateMany } = setup(2);
    records[1].status = 'REJECTED';
    await expect(service.approveMany(['q0', 'q1'], 'teacher')).rejects.toBeInstanceOf(
      ConflictException,
    );
    records[1].status = 'PENDING';
    records[1].correctOptionIds = ['unknown'];
    await expect(service.approveMany(['q0', 'q1'], 'teacher')).rejects.toBeInstanceOf(
      BadRequestException,
    );
    expect(createMany).not.toHaveBeenCalled();
    expect(updateMany).not.toHaveBeenCalled();
  });

  it('retries a Mongo write conflict and rejects an empty or duplicated selection', async () => {
    const { service, transaction, createMany } = setup(1);
    transaction.mockRejectedValueOnce(
      new Prisma.PrismaClientKnownRequestError('Write conflict', {
        code: 'P2034',
        clientVersion: 'test',
      }),
    );
    await service.approveMany(['q0'], 'teacher');
    expect(transaction).toHaveBeenCalledTimes(2);
    expect(createMany).toHaveBeenCalledTimes(1);
    await expect(service.approveMany([], 'teacher')).rejects.toBeInstanceOf(BadRequestException);
    await expect(service.approveMany(['q0', 'q0'], 'teacher')).rejects.toBeInstanceOf(
      BadRequestException,
    );
  });
});
