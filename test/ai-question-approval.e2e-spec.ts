import { randomBytes } from 'node:crypto';
import { BadRequestException, ConflictException, NotFoundException } from '@nestjs/common';
import { PrismaClient } from '@prisma/client';
import { PrismaService } from '../src/database/prisma.service';
import { AiQuestionGenerationService } from '../src/modules/assessment/application/services/ai-question-generation.service';
import { MaterialRagService } from '../src/modules/assessment/application/services/material-rag.service';
import { GeminiQuestionService } from '../src/modules/assessment/application/services/gemini-question.service';
import { DifficultySettingsService } from '../src/modules/assessment/application/services/difficulty-settings.service';

const supplied = process.env.AI_APPROVAL_TEST_URL;
const integration = supplied ? describe : describe.skip;
const oid = () => randomBytes(12).toString('hex');

integration('bulk approval on disposable MongoDB transactions', () => {
  let prisma: PrismaClient;
  let service: AiQuestionGenerationService;
  const teacherId = oid();
  const materialId = oid();
  async function seed(quantity = 20) {
    const ids = Array.from({ length: quantity }, oid);
    await prisma.generatedQuestion.createMany({
      data: ids.map((id, index) => ({
        id,
        teacherId,
        materialId,
        subjectId: '',
        subjectName: 'Sinh học',
        topicId: '',
        topicName: '',
        content: `Nội dung câu hỏi thử nghiệm số ${index}`,
        type: 'SINGLE_CHOICE',
        difficulty: 'MEDIUM',
        options: ['a', 'b', 'c', 'd'].map((key) => ({
          id: key,
          label: key.toUpperCase(),
          text: `Lựa chọn ${key}`,
        })),
        correctOptionIds: ['a'],
        explanation: 'Giải thích có căn cứ.',
        defaultPoints: 1,
        source: {
          documentName: 'biology.pdf',
          page: index + 1,
          excerpt: 'Nội dung trong tài liệu nguồn để đối chiếu.',
        },
      })),
    });
    return ids;
  }
  beforeAll(async () => {
    if (
      !/^mongodb:\/\/127\.0\.0\.1:27029\/estude_ai_approval_test_[a-f0-9]+\?replicaSet=estude-ai-approval$/.test(
        supplied!,
      )
    )
      throw new Error('Only an explicit disposable local approval test database is allowed');
    prisma = new PrismaClient({ datasources: { db: { url: supplied } } });
    await prisma.$connect();
    service = new AiQuestionGenerationService(
      prisma as PrismaService,
      {} as MaterialRagService,
      {} as GeminiQuestionService,
      {} as DifficultySettingsService,
    );
    await prisma.$runCommandRaw({ create: 'questions' });
    await prisma.$runCommandRaw({ create: 'generated_questions' });
    await prisma.$runCommandRaw({
      createIndexes: 'questions',
      indexes: [{ key: { generated_question_id: 1 }, name: 'generated_question_id_idx' }],
    });
  });
  afterEach(async () => {
    await prisma.generatedQuestion.deleteMany({});
    await prisma.question.deleteMany({});
  });
  afterAll(async () => {
    if (prisma) {
      await prisma.$runCommandRaw({ dropDatabase: 1 });
      await prisma.$disconnect();
    }
  });

  it('commits 20 bank records and statuses together, preserving request order and evidence', async () => {
    const ids = (await seed()).reverse();
    const result = await service.approveMany(ids, teacherId);
    expect(result.map((item) => item.generatedQuestion.id)).toEqual(ids);
    expect(await prisma.question.count({})).toBe(20);
    expect(await prisma.generatedQuestion.count({ where: { status: 'APPROVED' } })).toBe(20);
    expect(result[0].question.source).toMatchObject({ documentName: 'biology.pdf', page: 20 });
  });
  it('reuses records when the entire batch or a single approved question is submitted again', async () => {
    const ids = await seed(3);
    const first = await service.approveMany(ids, teacherId);
    const second = await service.approveMany(ids, teacherId);
    const single = await service.approve(ids[0], teacherId);
    expect(second.map((item) => item.question.id)).toEqual(first.map((item) => item.question.id));
    expect(single.question.id).toBe(first[0].question.id);
    expect(await prisma.question.count({})).toBe(3);
  });
  it('does not duplicate records when bulk and individual approvals overlap', async () => {
    const ids = await seed();
    await Promise.all([
      service.approveMany(ids, teacherId),
      service.approveMany(ids.slice().reverse(), teacherId),
      service.approve(ids[0], teacherId),
    ]);
    expect(await prisma.question.count({})).toBe(20);
    expect(await prisma.generatedQuestion.count({ where: { status: 'APPROVED' } })).toBe(20);
  });
  it('rejects a mixed owner selection with no partial approval', async () => {
    const ids = await seed(2);
    await prisma.generatedQuestion.update({ where: { id: ids[1] }, data: { teacherId: oid() } });
    await expect(service.approveMany(ids, teacherId)).rejects.toBeInstanceOf(NotFoundException);
    expect(await prisma.question.count({})).toBe(0);
    expect(await prisma.generatedQuestion.count({ where: { status: 'PENDING' } })).toBe(2);
  });
  it('refuses an invalid or rejected question without approving the valid sibling', async () => {
    const ids = await seed(2);
    await prisma.generatedQuestion.update({
      where: { id: ids[1] },
      data: { correctOptionIds: ['unknown'] },
    });
    await expect(service.approveMany(ids, teacherId)).rejects.toBeInstanceOf(BadRequestException);
    await prisma.generatedQuestion.update({ where: { id: ids[1] }, data: { status: 'REJECTED' } });
    await expect(service.approveMany(ids, teacherId)).rejects.toBeInstanceOf(ConflictException);
    expect(await prisma.question.count({})).toBe(0);
    expect(
      (await prisma.generatedQuestion.findUniqueOrThrow({ where: { id: ids[0] } })).status,
    ).toBe('PENDING');
  });
  it('rolls back every status and bank insertion if MongoDB rejects a write', async () => {
    const ids = await seed(2);
    const blocked = (await prisma.generatedQuestion.findUniqueOrThrow({ where: { id: ids[1] } }))
      .content;
    await prisma.$runCommandRaw({ collMod: 'questions', validator: { content: { $ne: blocked } } });
    try {
      await expect(service.approveMany(ids, teacherId)).rejects.toThrow();
      expect(await prisma.question.count({})).toBe(0);
      expect(await prisma.generatedQuestion.count({ where: { status: 'PENDING' } })).toBe(2);
    } finally {
      await prisma.$runCommandRaw({ collMod: 'questions', validator: {} });
    }
  });
  it('keeps the bank and final status consistent when rejection races with approval', async () => {
    const [id] = await seed(1);
    await Promise.allSettled([service.approveMany([id], teacherId), service.reject(id, teacherId)]);
    const record = await prisma.generatedQuestion.findUniqueOrThrow({ where: { id } });
    expect(['APPROVED', 'REJECTED']).toContain(record.status);
    expect(await prisma.question.count({})).toBe(record.status === 'APPROVED' ? 1 : 0);
  });
  it('never saves an edited approved source without the same content in the bank', async () => {
    const [id] = await seed(1);
    await Promise.allSettled([
      service.approveMany([id], teacherId),
      service.update(
        id,
        { content: 'Nội dung chỉnh sửa cần được đối chiếu vào ngân hàng.' },
        teacherId,
      ),
    ]);
    const record = await prisma.generatedQuestion.findUniqueOrThrow({ where: { id } });
    expect(record.status).toBe('APPROVED');
    expect(
      (await prisma.question.findFirstOrThrow({ where: { generatedQuestionId: id } })).content,
    ).toBe(record.content);
  });
});
