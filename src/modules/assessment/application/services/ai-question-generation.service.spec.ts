import { Difficulty, Prisma, QuestionType } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { GenerateAiQuestionsDto } from '../dto/ai-question.dto';
import { AiQuestionGenerationService } from './ai-question-generation.service';
import { DifficultySettingsService } from './difficulty-settings.service';
import { GeminiQuestionService } from './gemini-question.service';
import { MaterialRagService } from './material-rag.service';
import { AiQuestion } from '../validators/generated-question.validator';

const dto: GenerateAiQuestionsDto = {
  materialId: 'material-1',
  quantity: 21,
  questionType: QuestionType.SINGLE_CHOICE,
  difficulty: Difficulty.MEDIUM,
  includeExplanation: true,
  learningObjective: 'Áp dụng định nghĩa',
};
function setup() {
  const create = jest
    .fn()
    .mockImplementation(({ data }: { data: Record<string, unknown> }) => Promise.resolve(data));
  const generatedFindMany = jest
    .fn<Promise<Array<{ content: string }>>, [Prisma.GeneratedQuestionFindManyArgs]>()
    .mockResolvedValue([{ content: 'Câu hỏi bản nháp đã có' }]);
  const bankFindMany = jest
    .fn<Promise<Array<{ content: string }>>, [Prisma.QuestionFindManyArgs]>()
    .mockResolvedValue([{ content: 'Câu hỏi trong ngân hàng' }]);
  const generateQuestions = jest.fn<
    ReturnType<GeminiQuestionService['generateQuestions']>,
    Parameters<GeminiQuestionService['generateQuestions']>
  >();
  const retrieveContext = jest.fn().mockResolvedValue([]);
  const service = new AiQuestionGenerationService(
    {
      generatedQuestion: { findMany: generatedFindMany, create },
      question: { findMany: bankFindMany },
    } as unknown as PrismaService,
    { retrieveContext } as unknown as MaterialRagService,
    { generateQuestions } as unknown as GeminiQuestionService,
    {
      getTeacherSettings: jest.fn().mockResolvedValue({
        maxQuestionsPerGeneration: 100,
        effectiveLevels: [
          { code: Difficulty.MEDIUM, label: 'Trung bình', description: 'Vận dụng' },
        ],
      }),
    } as unknown as DifficultySettingsService,
  );
  return { service, create, generateQuestions, generatedFindMany, bankFindMany, retrieveContext };
}
const question = (index: number): AiQuestion => ({
  content: `Câu hỏi minh họa số ${index}`,
  type: QuestionType.SINGLE_CHOICE,
  difficulty: Difficulty.MEDIUM,
  options: (['A', 'B', 'C', 'D'] as const).map((key) => ({ key, text: key })),
  correctAnswer: 'A',
  explanation: 'Giải thích',
  source: { documentName: 'chapter.pdf', page: 1, excerpt: 'Đoạn trích được kiểm tra.' },
});

describe('AI generation orchestration', () => {
  it('passes existing drafts, bank questions and earlier batches to the duplicate gate', async () => {
    const { service, generateQuestions, generatedFindMany, bankFindMany, retrieveContext } =
      setup();
    generateQuestions
      .mockResolvedValueOnce(Array.from({ length: 20 }, (_, index) => question(index)))
      .mockResolvedValueOnce([question(20)]);
    const result = await service.generate(dto, 'teacher-1');
    expect(result).toHaveLength(21);
    expect(generateQuestions.mock.calls[1][0]).toMatchObject({
      quantity: 1,
      learningObjective: dto.learningObjective,
    });
    expect(generateQuestions.mock.calls[1][0].excludedQuestions).toEqual(
      expect.arrayContaining([
        'Câu hỏi bản nháp đã có',
        'Câu hỏi trong ngân hàng',
        'Câu hỏi minh họa số 0',
      ]),
    );
    expect(generatedFindMany.mock.calls[0][0].where).toMatchObject({
      teacherId: 'teacher-1',
      materialId: dto.materialId,
    });
    expect(bankFindMany.mock.calls[0][0].where).toMatchObject({
      teacherId: 'teacher-1',
      sourceMaterialId: dto.materialId,
    });
    expect(retrieveContext).toHaveBeenCalledWith(
      'teacher-1',
      dto.materialId,
      expect.stringContaining(dto.learningObjective!),
    );
  });

  it('does not persist an incomplete generation if a later batch fails quality checks', async () => {
    const { service, generateQuestions, create } = setup();
    generateQuestions
      .mockResolvedValueOnce(Array.from({ length: 20 }, (_, index) => question(index)))
      .mockRejectedValueOnce(new Error('Quality gate failed'));
    await expect(service.generate(dto, 'teacher-1')).rejects.toThrow('Quality gate');
    expect(create).not.toHaveBeenCalled();
  });
});
