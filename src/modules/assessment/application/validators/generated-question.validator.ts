import { z } from 'zod';

const optionKeySchema = z.enum(['A', 'B', 'C', 'D']);

export function normalizeQuestionText(text: string): string {
  return text
    .normalize('NFKC')
    .toLocaleLowerCase('vi')
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim();
}

export function hasDuplicateQuestion(content: string, existing: string[]): boolean {
  const normalized = normalizeQuestionText(content);
  const tokens = new Set(normalized.split(' '));
  return existing.some((other) => {
    const value = normalizeQuestionText(other);
    if (normalized === value) return true;
    const otherTokens = new Set(value.split(' '));
    const intersection = [...tokens].filter((token) => otherTokens.has(token)).length;
    return tokens.size >= 8 && intersection / new Set([...tokens, ...otherTokens]).size >= 0.9;
  });
}

export const aiQuestionSchema = z
  .object({
    content: z.string().trim().min(8),
    type: z.enum(['SINGLE_CHOICE', 'TRUE_FALSE']),
    difficulty: z.enum(['EASY', 'MEDIUM', 'HARD', 'VERY_HARD']),
    options: z
      .array(
        z.object({
          key: optionKeySchema,
          text: z.string().trim().min(1),
        }),
      )
      .min(2)
      .max(4),
    correctAnswer: optionKeySchema,
    explanation: z.string(),
    source: z.object({
      documentName: z.string().trim().min(1),
      page: z.number().int().positive(),
      excerpt: z.string().trim().min(20).max(1200).optional(),
      learningObjective: z.string().trim().max(500).optional(),
      verification: z.enum(['AI_REVIEWED', 'TEACHER_EDITED']).optional(),
    }),
  })
  .superRefine((question, context) => {
    const expected = question.type === 'SINGLE_CHOICE' ? 4 : 2;
    if (question.options.length !== expected) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['options'],
        message: `Cần đúng ${expected} lựa chọn.`,
      });
    }
    const keys = question.options.map((option) => option.key);
    if (
      new Set(question.options.map((option) => normalizeQuestionText(option.text))).size !==
      expected
    ) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['options'],
        message: 'Các lựa chọn không được trùng nội dung.',
      });
    }
    if (
      question.type === 'TRUE_FALSE' &&
      (question.options[0]?.key !== 'A' ||
        question.options[0]?.text !== 'Đúng' ||
        question.options[1]?.key !== 'B' ||
        question.options[1]?.text !== 'Sai')
    ) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['options'],
        message: 'Đúng/Sai phải theo thứ tự A=Đúng, B=Sai.',
      });
    }
    if (new Set(keys).size !== keys.length || !keys.includes(question.correctAnswer)) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['correctAnswer'],
        message: 'Đáp án phải trỏ tới một lựa chọn duy nhất.',
      });
    }
  });

export const aiQuestionsResponseSchema = z.object({
  questions: z.array(aiQuestionSchema).min(1).max(100),
});

export type AiQuestion = z.infer<typeof aiQuestionSchema>;

const storedOptionSchema = z.object({
  id: z.string().trim().min(1),
  label: z.string().trim().min(1),
  text: z.string().trim().min(1),
});

export const storedGeneratedQuestionSchema = z
  .object({
    content: z.string().trim().min(8),
    type: z.enum(['SINGLE_CHOICE', 'TRUE_FALSE']),
    difficulty: z.enum(['EASY', 'MEDIUM', 'HARD', 'VERY_HARD']),
    options: z.array(storedOptionSchema).min(2).max(4),
    correctOptionIds: z.array(z.string().trim().min(1)).length(1),
    explanation: z.string(),
  })
  .superRefine((question, context) => {
    const expected = question.type === 'SINGLE_CHOICE' ? 4 : 2;
    if (question.options.length !== expected) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['options'],
        message: `Cần đúng ${expected} lựa chọn.`,
      });
    }
    const optionIds = question.options.map((option) => option.id);
    if (
      new Set(question.options.map((option) => normalizeQuestionText(option.text))).size !==
      expected
    ) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['options'],
        message: 'Các lựa chọn không được trùng nội dung.',
      });
    }
    if (
      new Set(optionIds).size !== optionIds.length ||
      !optionIds.includes(question.correctOptionIds[0])
    ) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['correctOptionIds'],
        message: 'Đáp án đúng phải trỏ tới một lựa chọn duy nhất.',
      });
    }
  });
