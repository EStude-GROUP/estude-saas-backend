import { BadRequestException, ConflictException } from '@nestjs/common';
import { PrismaService } from '../../../../database/prisma.service';
import { SaveAiQuestionDraftDto } from '../dto/ai-question.dto';
import { AiQuestionGenerationService } from './ai-question-generation.service';
import { MaterialRagService } from './material-rag.service';
import { GeminiQuestionService } from './gemini-question.service';
import { DifficultySettingsService } from './difficulty-settings.service';

const input: SaveAiQuestionDraftDto = {
  form: {
    materialId: '',
    sourceFocus: 'Phân số',
    quantity: 0,
    questionType: 'SINGLE_CHOICE',
    difficulty: 'MEDIUM',
    includeExplanation: true,
  },
  questionIds: ['q1'],
  edits: [
    {
      questionId: 'q1',
      content: '',
      difficulty: 'MEDIUM',
      options: [],
      correctOptionIds: [],
      explanation: '',
    },
  ],
  expectedVersion: 0,
};
function setup() {
  const savedAt = new Date();
  const findMany = jest.fn().mockResolvedValue([{ id: 'q1' }]);
  const create = jest.fn().mockResolvedValue({ version: 1, savedAt });
  const updateMany = jest.fn().mockResolvedValue({ count: 1 });
  const findUnique = jest.fn().mockResolvedValue(null);
  const service = new AiQuestionGenerationService(
    {
      generatedQuestion: { findMany },
      aiQuestionDraft: { create, updateMany, findUnique },
    } as unknown as PrismaService,
    {} as MaterialRagService,
    {} as GeminiQuestionService,
    {} as DifficultySettingsService,
  );
  return { service, findMany, create, updateMany, findUnique, savedAt };
}
describe('teacher AI question workspace drafts', () => {
  it('saves unfinished work separately from the question bank', async () => {
    const { service, create, findMany, savedAt } = setup();
    expect(await service.saveDraft('teacher', input)).toEqual({ version: 1, savedAt });
    expect(findMany).toHaveBeenCalledWith({
      where: { teacherId: 'teacher', id: { in: ['q1'] } },
      select: { id: true },
    });
    expect(create).toHaveBeenCalledWith({
      data: {
        teacherId: 'teacher',
        payload: { form: input.form, questionIds: ['q1'], edits: input.edits },
      },
    });
  });
  it('rejects foreign questions and edits outside the workspace', async () => {
    const { service, findMany, create } = setup();
    findMany.mockResolvedValue([]);
    await expect(service.saveDraft('teacher', input)).rejects.toBeInstanceOf(BadRequestException);
    findMany.mockResolvedValue([{ id: 'q1' }]);
    await expect(
      service.saveDraft('teacher', { ...input, edits: [{ ...input.edits[0], questionId: 'q2' }] }),
    ).rejects.toBeInstanceOf(BadRequestException);
    expect(create).not.toHaveBeenCalled();
  });
  it('uses the saved version to prevent overwriting another tab', async () => {
    const { service, updateMany } = setup();
    expect(await service.saveDraft('teacher', { ...input, expectedVersion: 3 })).toMatchObject({
      version: 4,
    });
    expect(updateMany).toHaveBeenCalledWith(
      expect.objectContaining({ where: { teacherId: 'teacher', version: 3 } }),
    );
    updateMany.mockResolvedValue({ count: 0 });
    await expect(
      service.saveDraft('teacher', { ...input, expectedVersion: 3 }),
    ).rejects.toBeInstanceOf(ConflictException);
  });
  it('restores ordered questions from their current server status and reports missing ids', async () => {
    const { service, findUnique, findMany } = setup();
    findUnique.mockResolvedValue({
      payload: { form: input.form, questionIds: ['missing', 'q1'], edits: input.edits },
      version: 2,
      savedAt: new Date(),
    });
    findMany.mockResolvedValue([
      { id: 'q1', status: 'APPROVED', options: [], correctOptionIds: [], source: {} },
    ]);
    expect(await service.getDraft('teacher')).toMatchObject({
      version: 2,
      missingQuestionIds: ['missing'],
      questions: [{ id: 'q1', status: 'APPROVED' }],
    });
    expect(findMany).toHaveBeenCalledWith({
      where: { teacherId: 'teacher', id: { in: ['missing', 'q1'] } },
    });
  });
});
