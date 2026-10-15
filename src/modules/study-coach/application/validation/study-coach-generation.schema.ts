import { z } from 'zod';
import {
  STUDY_COACH_MAX_CONCEPTS,
  STUDY_COACH_MAX_FLASHCARDS,
  STUDY_COACH_MAX_QUESTIONS,
  STUDY_COACH_MAX_RELATIONS,
  STUDY_COACH_MAX_SOURCE_REFERENCES,
  STUDY_COACH_MAX_TOPICS,
} from '../../domain/study-coach-processing';

const stableKeySchema = z
  .string()
  .trim()
  .min(2)
  .max(120)
  .regex(/^[a-z0-9]+(?:-[a-z0-9]+)*$/);

export const generatedSourceReferenceSchema = z
  .object({
    pageNumber: z.number().int().positive(),
    chunkIndex: z.number().int().nonnegative(),
    section: z.string().trim().min(1).max(300).nullable(),
    excerpt: z.string().trim().min(8).max(1_200),
  })
  .strict();

const sourceReferencesSchema = z
  .array(generatedSourceReferenceSchema)
  .min(1)
  .max(STUDY_COACH_MAX_SOURCE_REFERENCES);

const topicSchema = z
  .object({
    stableKey: stableKeySchema,
    parentTopicStableKey: stableKeySchema.nullable(),
    title: z.string().trim().min(2).max(200),
    description: z.string().trim().min(1).max(2_000),
    order: z.number().int().nonnegative(),
    sourceReferences: sourceReferencesSchema,
  })
  .strict();

const conceptSchema = z
  .object({
    stableKey: stableKeySchema,
    topicStableKey: stableKeySchema,
    title: z.string().trim().min(2).max(200),
    explanation: z.string().trim().min(8).max(4_000),
    importance: z.enum(['CORE', 'SUPPORTING']),
    sourceReferences: sourceReferencesSchema,
  })
  .strict();

const relationSchema = z
  .object({
    fromConceptStableKey: stableKeySchema,
    toConceptStableKey: stableKeySchema,
    type: z.enum(['PREREQUISITE', 'PART_OF', 'RELATED_TO', 'CAUSES', 'CONTRASTS']),
    sourceReferences: z.array(generatedSourceReferenceSchema).max(1),
  })
  .strict();

const flashcardSchema = z
  .object({
    conceptStableKey: stableKeySchema,
    front: z.string().trim().min(4).max(500),
    back: z.string().trim().min(2).max(2_000),
    difficulty: z.enum(['EASY', 'MEDIUM', 'HARD']),
    sourceReferences: sourceReferencesSchema,
  })
  .strict();

const questionSchema = z
  .object({
    type: z.enum(['SINGLE_CHOICE', 'MULTIPLE_CHOICE', 'TRUE_FALSE', 'FILL_BLANK']),
    stem: z.string().trim().min(8).max(2_000),
    options: z.array(z.string().trim().min(1).max(500)).min(1).max(6),
    correctOptionIndexes: z.array(z.number().int().nonnegative()).min(1).max(6),
    explanation: z.string().trim().min(4).max(4_000),
    difficulty: z.enum(['EASY', 'MEDIUM', 'HARD']),
    conceptStableKeys: z.array(stableKeySchema).min(1).max(8),
    misconceptionTag: z.string().trim().min(1).max(200).nullable(),
    sourceReferences: sourceReferencesSchema,
  })
  .strict()
  .superRefine((question, context) => {
    if (question.type !== 'FILL_BLANK' && question.options.length < 2) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['options'],
        message: 'Choice questions require at least two options',
      });
    }
    const normalizedOptions = question.options.map((option) => normalizeGeneratedText(option));
    if (new Set(normalizedOptions).size !== normalizedOptions.length) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['options'],
        message: 'Question options must be unique',
      });
    }
    if (new Set(question.correctOptionIndexes).size !== question.correctOptionIndexes.length) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['correctOptionIndexes'],
        message: 'Correct option indexes must be unique',
      });
    }
    if (question.correctOptionIndexes.some((index) => index >= question.options.length)) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['correctOptionIndexes'],
        message: 'Correct option index is outside the options array',
      });
    }
    if (question.type === 'SINGLE_CHOICE' && question.correctOptionIndexes.length !== 1) {
      context.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['correctOptionIndexes'],
        message: 'Single choice requires exactly one correct option',
      });
    }
    if (question.type === 'TRUE_FALSE') {
      if (
        question.options.length !== 2 ||
        normalizedOptions[0] !== 'đúng' ||
        normalizedOptions[1] !== 'sai' ||
        question.correctOptionIndexes.length !== 1
      ) {
        context.addIssue({
          code: z.ZodIssueCode.custom,
          path: ['options'],
          message: 'True/false requires exactly [Đúng, Sai] and one correct option',
        });
      }
    }
    if (question.type === 'FILL_BLANK') {
      if (
        (question.stem.match(/___/g)?.length ?? 0) !== 1 ||
        question.options.length > 4 ||
        question.correctOptionIndexes.length !== question.options.length ||
        question.correctOptionIndexes.some((index, position) => index !== position)
      ) {
        context.addIssue({
          code: z.ZodIssueCode.custom,
          path: ['options'],
          message: 'Fill blank requires ___ and 1-4 accepted answers, all marked correct',
        });
      }
    }
  });

export const studyCoachContentBundleSchema = z
  .object({
    knowledgeMap: z
      .object({
        title: z.string().trim().min(2).max(300),
        summary: z.string().trim().min(8).max(4_000),
      })
      .strict(),
    topics: z.array(topicSchema).min(1).max(STUDY_COACH_MAX_TOPICS),
    concepts: z.array(conceptSchema).min(1).max(STUDY_COACH_MAX_CONCEPTS),
    relations: z.array(relationSchema).max(STUDY_COACH_MAX_RELATIONS),
    flashcards: z.array(flashcardSchema).min(1).max(STUDY_COACH_MAX_FLASHCARDS),
    questions: z.array(questionSchema).min(1).max(STUDY_COACH_MAX_QUESTIONS),
  })
  .strict();

export type StudyCoachContentBundle = z.infer<typeof studyCoachContentBundleSchema>;
export type GeneratedSourceReference = z.infer<typeof generatedSourceReferenceSchema>;

export function normalizeGeneratedText(value: string): string {
  return value.normalize('NFKC').toLocaleLowerCase('vi').replace(/\s+/g, ' ').trim();
}
