import 'reflect-metadata';
import { plainToInstance } from 'class-transformer';
import { validate } from 'class-validator';
import { Difficulty, QuestionType } from '@prisma/client';
import {
  ApproveAiQuestionsDto,
  GenerateAiQuestionsDto,
  SaveAiQuestionDraftDto,
} from './ai-question.dto';

describe('ApproveAiQuestionsDto', () => {
  const id = '507f1f77bcf86cd799439011';
  it('requires 1–100 unique MongoDB question ids', async () => {
    expect(
      await validate(plainToInstance(ApproveAiQuestionsDto, { questionIds: [id] })),
    ).toHaveLength(0);
    for (const questionIds of [
      [],
      [id, id],
      ['bad-id'],
      Array.from({ length: 101 }, (_, index) => index.toString(16).padStart(24, '0')),
    ]) {
      expect(
        await validate(plainToInstance(ApproveAiQuestionsDto, { questionIds })),
      ).not.toHaveLength(0);
    }
  });
});

describe('GenerateAiQuestionsDto', () => {
  it('cho phép bỏ trống môn học và chủ đề gợi ý', async () => {
    const dto = plainToInstance(GenerateAiQuestionsDto, {
      materialId: '507f1f77bcf86cd799439011',
      subjectId: '',
      topicId: '',
      sourceFocus: '  Chuong 3: Linked List  ',
      questionType: QuestionType.SINGLE_CHOICE,
      difficulty: Difficulty.MEDIUM,
      quantity: 5,
      includeExplanation: true,
    });

    expect(await validate(dto)).toHaveLength(0);
    expect(dto.subjectId).toBeUndefined();
    expect(dto.topicId).toBeUndefined();
    expect(dto.sourceFocus).toBe('Chuong 3: Linked List');
  });

  it('cho phép tối đa 100 câu hỏi và từ chối giá trị lớn hơn', async () => {
    const base = {
      materialId: '507f1f77bcf86cd799439011',
      questionType: QuestionType.SINGLE_CHOICE,
      difficulty: Difficulty.MEDIUM,
      includeExplanation: true,
    };

    expect(
      await validate(plainToInstance(GenerateAiQuestionsDto, { ...base, quantity: 100 })),
    ).toHaveLength(0);
    expect(
      await validate(plainToInstance(GenerateAiQuestionsDto, { ...base, quantity: 101 })),
    ).not.toHaveLength(0);
  });
});

describe('SaveAiQuestionDraftDto', () => {
  const base = {
    form: {
      materialId: '',
      questionType: 'SINGLE_CHOICE',
      difficulty: 'MEDIUM',
      quantity: 0,
      includeExplanation: true,
    },
    questionIds: ['507f1f77bcf86cd799439011'],
    edits: [
      {
        questionId: '507f1f77bcf86cd799439011',
        content: '',
        difficulty: 'MEDIUM',
        options: [],
        correctOptionIds: [],
        explanation: '',
      },
    ],
    expectedVersion: 0,
  };
  it('accepts unfinished text and empty choices while requiring a valid payload structure', async () => {
    expect(await validate(plainToInstance(SaveAiQuestionDraftDto, base))).toHaveLength(0);
    expect(
      await validate(plainToInstance(SaveAiQuestionDraftDto, { ...base, form: undefined })),
    ).not.toHaveLength(0);
    expect(
      await validate(plainToInstance(SaveAiQuestionDraftDto, { ...base, questionIds: ['bad-id'] })),
    ).not.toHaveLength(0);
    expect(
      await validate(plainToInstance(SaveAiQuestionDraftDto, { ...base, expectedVersion: -1 })),
    ).not.toHaveLength(0);
  });
  it('rejects duplicate question ids and duplicate editing entries', async () => {
    expect(
      await validate(
        plainToInstance(SaveAiQuestionDraftDto, {
          ...base,
          questionIds: [...base.questionIds, ...base.questionIds],
        }),
      ),
    ).not.toHaveLength(0);
    expect(
      await validate(
        plainToInstance(SaveAiQuestionDraftDto, { ...base, edits: [...base.edits, ...base.edits] }),
      ),
    ).not.toHaveLength(0);
  });
});
