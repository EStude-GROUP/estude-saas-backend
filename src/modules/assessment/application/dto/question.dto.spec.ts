import 'reflect-metadata';
import { plainToInstance } from 'class-transformer';
import { validate } from 'class-validator';
import { Difficulty, QuestionType } from '@prisma/client';
import { CreateQuestionDto } from './question.dto';

describe('CreateQuestionDto', () => {
  it('accepts an empty topic selection', async () => {
    const dto = plainToInstance(CreateQuestionDto, {
      subjectId: '507f1f77bcf86cd799439011',
      subjectName: 'Biology',
      topicId: '',
      topicName: '',
      content: 'Nội dung câu hỏi',
      type: QuestionType.SINGLE_CHOICE,
      difficulty: Difficulty.MEDIUM,
      options: [
        { id: 'a', label: 'A', text: 'Đáp án đúng' },
        { id: 'b', label: 'B', text: 'Đáp án sai' },
      ],
      correctOptionIds: ['a'],
      explanation: '',
    });

    expect(await validate(dto)).toHaveLength(0);
    expect(dto.topicId).toBeNull();
    expect(dto.defaultPoints).toBeUndefined();
  });
});
