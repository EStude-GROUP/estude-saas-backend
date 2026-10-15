import { aiQuestionSchema, storedGeneratedQuestionSchema } from './generated-question.validator';

const baseQuestion = {
  content: 'Đặc điểm nào đúng với danh sách liên kết đơn?',
  type: 'SINGLE_CHOICE' as const,
  difficulty: 'MEDIUM' as const,
  options: ['A', 'B', 'C', 'D'].map((key) => ({ key, text: `Phương án ${key}` })),
  correctAnswer: 'B',
  explanation: 'Nội dung giải thích.',
  source: { documentName: 'chapter.pdf', page: 10 },
};

describe('AI question validation', () => {
  it('rejects duplicate option texts', () => {
    expect(
      aiQuestionSchema.safeParse({
        ...baseQuestion,
        options: baseQuestion.options.map((option) => ({ ...option, text: 'Cùng một đáp án' })),
      }).success,
    ).toBe(false);
  });

  it('rejects swapped true/false labels that would reverse stored answer semantics', () => {
    expect(
      aiQuestionSchema.safeParse({
        ...baseQuestion,
        type: 'TRUE_FALSE',
        options: [
          { key: 'B', text: 'Sai' },
          { key: 'A', text: 'Đúng' },
        ],
      }).success,
    ).toBe(false);
  });
  it('chấp nhận câu trắc nghiệm một đáp án hợp lệ', () => {
    expect(aiQuestionSchema.parse(baseQuestion).correctAnswer).toBe('B');
  });

  it('accepts the optional fourth difficulty level', () => {
    expect(
      aiQuestionSchema.parse({
        ...baseQuestion,
        difficulty: 'VERY_HARD',
      }).difficulty,
    ).toBe('VERY_HARD');
  });

  it('từ chối câu trắc nghiệm không có đúng bốn lựa chọn', () => {
    expect(() =>
      aiQuestionSchema.parse({
        ...baseQuestion,
        options: baseQuestion.options.slice(0, 3),
      }),
    ).toThrow();
  });

  it('từ chối bản chỉnh sửa có đáp án không thuộc lựa chọn', () => {
    expect(() =>
      storedGeneratedQuestionSchema.parse({
        content: baseQuestion.content,
        type: baseQuestion.type,
        difficulty: baseQuestion.difficulty,
        options: baseQuestion.options.map((option) => ({
          id: option.key.toLowerCase(),
          label: option.key,
          text: option.text,
        })),
        correctOptionIds: ['missing'],
        explanation: baseQuestion.explanation,
      }),
    ).toThrow();
  });
});
