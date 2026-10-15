import { z } from 'zod';
import { hasDuplicateQuestion, normalizeQuestionText } from './generated-question.validator';

export const STUDY_PRACTICE_QUESTIONS_PER_AREA = 5;

export const studySupportSchema = z
  .object({
    analysisSummary: z.string().trim().min(10).max(3000),
    areas: z
      .array(
        z.object({
          areaId: z.string().min(1),
          diagnosis: z.string().trim().min(10).max(2000),
          reviewSummary: z.string().trim().min(10).max(5000),
          keyPoints: z.array(z.string().trim().min(1).max(1000)).min(1).max(8),
          practiceQuestions: z
            .array(
              z
                .object({
                  content: z.string().trim().min(8).max(3000),
                  options: z
                    .array(
                      z.object({
                        key: z.enum(['A', 'B', 'C', 'D']),
                        text: z.string().trim().min(1).max(1500),
                      }),
                    )
                    .length(4),
                  correctAnswer: z.enum(['A', 'B', 'C', 'D']),
                  explanation: z.string().trim().min(10).max(3000),
                })
                .superRefine((question, ctx) => {
                  if (
                    new Set(question.options.map((option) => option.key)).size !== 4 ||
                    new Set(question.options.map((option) => normalizeQuestionText(option.text)))
                      .size !== 4
                  ) {
                    ctx.addIssue({
                      code: 'custom',
                      message: 'Câu ôn tập phải có bốn lựa chọn khác nhau với khóa A/B/C/D.',
                    });
                  }
                }),
            )
            .length(STUDY_PRACTICE_QUESTIONS_PER_AREA),
        }),
      )
      .min(1)
      .max(100),
  })
  .superRefine((report, ctx) => {
    if (new Set(report.areas.map((area) => area.areaId)).size !== report.areas.length) {
      ctx.addIssue({ code: 'custom', message: 'Chủ đề phân tích bị trùng.' });
    }
    const seen: string[] = [];
    for (const area of report.areas) {
      for (const question of area.practiceQuestions) {
        if (hasDuplicateQuestion(question.content, seen)) {
          ctx.addIssue({ code: 'custom', message: 'Câu ôn tập bị trùng.' });
        }
        seen.push(question.content);
      }
    }
  });
