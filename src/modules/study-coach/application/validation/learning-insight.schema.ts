import { z } from 'zod';
import { ConceptMasteryState } from '../../domain/study-coach-mastery';

export const INSIGHT_ANALYSIS_VERSION = 1;
export const INSIGHT_PROMPT_VERSION = 'LEARNING_INSIGHT_PROMPT_V2_VI_NATURAL';
export const INSIGHT_INPUT_VERSION = 'LEARNING_INSIGHT_INPUT_V1';
export const INSIGHT_OUTPUT_VERSION = 'LEARNING_INSIGHT_OUTPUT_V1';
export const INSIGHT_PROFILE = 'EXPLANATION_ONLY_V1';
export const INSIGHT_WINDOW = 100;
export const INSIGHT_CONCEPT_LIMIT = 200;
export const INSIGHT_MAX_INPUT_CHARACTERS = 180_000;
export const insightScopes = ['DOCUMENT', 'STUDENT'] as const;
export const insightActions = ['LEARN', 'PRACTICE', 'REVIEW', 'CHALLENGE'] as const;
export const insightTrends = ['IMPROVING', 'STABLE', 'DECLINING', 'INSUFFICIENT_DATA'] as const;
const ref = z.string().regex(/^[cdt][1-9]\d*$/);
const count = z.number().int().nonnegative();
const ratio = z.number().finite().min(0).max(1);
const timestamp = z.string().datetime().nullable();
const concept = z
  .object({
    conceptRef: ref,
    documentRef: ref,
    topicRef: ref,
    name: z.string().max(200),
    masteryScore: ratio,
    evidenceCount: z.number().finite().nonnegative(),
    correctEvidence: z.number().finite().nonnegative(),
    incorrectEvidence: z.number().finite().nonnegative(),
    state: z.nativeEnum(ConceptMasteryState),
    targetDifficulty: z.enum(['EASY', 'MEDIUM', 'HARD']),
    masteryAlgorithmVersion: z.string(),
    masteryPolicyVersion: z.string(),
    updatedAt: timestamp,
    trend: z.enum(insightTrends),
    olderAccuracy: ratio.nullable(),
    recentAccuracy: ratio.nullable(),
  })
  .strict();
const nextAction = z
  .object({
    conceptRef: ref,
    actionType: z.enum(insightActions),
    priority: count,
  })
  .strict();

export const learningInsightInputSchema = z
  .object({
    schemaVersion: z.literal(INSIGHT_INPUT_VERSION),
    scope: z.enum(insightScopes),
    language: z.enum(['vi', 'en']),
    documents: z.array(z.object({ documentRef: ref, title: z.string().max(200) }).strict()),
    topics: z.array(
      z
        .object({
          topicRef: ref,
          documentRef: ref,
          name: z.string().max(200),
        })
        .strict(),
    ),
    concepts: z.array(concept).max(INSIGHT_CONCEPT_LIMIT),
    relations: z
      .array(
        z
          .object({
            fromConceptRef: ref,
            toConceptRef: ref,
            type: z.enum(['PREREQUISITE', 'PART_OF', 'RELATED_TO', 'CAUSES', 'CONTRASTS']),
          })
          .strict(),
      )
      .max(400),
    quiz: z
      .object({
        attemptCount: count,
        completedAttempts: count,
        questionCount: count,
        score: z.number().finite().nonnegative(),
        answeredCount: count,
        correctCount: count,
        incorrectCount: count,
        accuracy: ratio.nullable(),
        meanResponseTimeMs: z.number().finite().nonnegative().nullable(),
      })
      .strict(),
    flashcards: z
      .object({
        reviewCount: count,
        againCount: count,
        hardCount: count,
        goodCount: count,
        easyCount: count,
      })
      .strict(),
    window: z
      .object({
        quizEventLimit: count,
        flashcardEventLimit: count,
        attemptLimit: count,
        quizLatestAt: timestamp,
        flashcardLatestAt: timestamp,
        omittedConceptCount: count,
        invalidQuizSignals: count,
      })
      .strict(),
    candidates: z
      .object({
        strengths: z.array(ref).max(5),
        weakAreas: z.array(ref).max(5),
        progress: z.array(ref).max(5),
        nextActions: z.array(nextAction).max(3),
      })
      .strict(),
  })
  .strict();

const explanation = z
  .object({
    conceptRef: ref,
    reason: z.string().trim().min(1).max(300),
  })
  .strict();
export const learningInsightOutputSchema = z
  .object({
    summary: z.string().trim().min(1).max(500),
    strengths: z.array(explanation).max(5),
    weakAreas: z.array(explanation).max(5),
    progress: z
      .array(
        explanation
          .extend({
            direction: z.enum(['IMPROVING', 'STABLE', 'DECLINING']),
          })
          .strict(),
      )
      .max(5),
    nextActions: z
      .array(
        explanation
          .extend({
            actionType: z.enum(insightActions),
          })
          .strict(),
      )
      .max(3),
  })
  .strict();

export type LearningInsightInput = z.infer<typeof learningInsightInputSchema>;
export type LearningInsightOutput = z.infer<typeof learningInsightOutputSchema>;
export type InsightConcept = LearningInsightInput['concepts'][number];

export class InvalidLearningInsightError extends Error {
  constructor() {
    super('INVALID_LEARNING_INSIGHT');
  }
}

export function validateLearningInsight(candidate: unknown, input: LearningInsightInput) {
  const parsed = learningInsightOutputSchema.safeParse(candidate);
  if (!parsed.success) throw new InvalidLearningInsightError();
  const result = parsed.data;
  for (const category of ['strengths', 'weakAreas', 'progress'] as const) {
    const seen = new Set<string>();
    for (const item of result[category]) {
      if (seen.has(item.conceptRef) || !input.candidates[category].includes(item.conceptRef)) {
        throw new InvalidLearningInsightError();
      }
      const fact = input.concepts.find((c) => c.conceptRef === item.conceptRef);
      if (
        !fact ||
        (category === 'strengths' &&
          fact.state !== ConceptMasteryState.PROFICIENT &&
          fact.state !== ConceptMasteryState.STRONG) ||
        (category === 'weakAreas' &&
          fact.state !== ConceptMasteryState.NEEDS_SUPPORT &&
          fact.state !== ConceptMasteryState.DEVELOPING)
      ) {
        throw new InvalidLearningInsightError();
      }
      seen.add(item.conceptRef);
    }
  }
  for (const progress of result.progress) {
    if (
      input.concepts.find((item) => item.conceptRef === progress.conceptRef)?.trend !==
      progress.direction
    ) {
      throw new InvalidLearningInsightError();
    }
  }
  // AI supplies wording for exactly the backend-selected actions, in backend order.
  if (
    result.nextActions.length !== input.candidates.nextActions.length ||
    result.nextActions.some(
      (item, index) =>
        item.conceptRef !== input.candidates.nextActions[index].conceptRef ||
        item.actionType !== input.candidates.nextActions[index].actionType,
    )
  ) {
    throw new InvalidLearningInsightError();
  }
  // Numerical facts are rendered separately from the persisted backend summary.
  // Explanations are qualitative; reject numerical/absolute claims, URLs and
  // English product jargon in Vietnamese student-facing prose.
  const texts = [
    result.summary,
    ...result.strengths.map((x) => x.reason),
    ...result.weakAreas.map((x) => x.reason),
    ...result.progress.map((x) => x.reason),
    ...result.nextActions.map((x) => x.reason),
  ];
  for (let text of texts) {
    for (const c of input.concepts) text = text.replaceAll(c.name, '');
    if (
      (input.language === 'vi' &&
        /\b(concepts?|quizzes?|flashcards?|mastery|insights?|progress)\b/i.test(text)) ||
      /[\d%]|https?:|www\.|percent|phần trăm|always|never|chắc chắn|tuyệt đối|diagnos|chẩn đoán|ADHD|\bIQ\b/i.test(
        text,
      )
    ) {
      throw new InvalidLearningInsightError();
    }
  }
  return result;
}

export function fallbackInsight(input: LearningInsightInput): LearningInsightOutput {
  const vi = input.language === 'vi';
  return {
    summary: vi
      ? 'Những gợi ý dưới đây dựa trên kết quả học hiện có. Các khái niệm mới cần thêm kết quả bài luyện trước khi có thể đánh giá.'
      : 'These suggestions use your current learning data. New concepts need more practice evidence before assessment.',
    strengths: input.candidates.strengths.map((conceptRef) => ({
      conceptRef,
      reason: vi
        ? 'Kết quả hiện có cho thấy bạn đang nắm vững nội dung này.'
        : 'Your evidence supports proficiency in this concept.',
    })),
    weakAreas: input.candidates.weakAreas.map((conceptRef) => ({
      conceptRef,
      reason: vi
        ? 'Bạn nên ôn lại nội dung này và làm thêm bài luyện để củng cố kiến thức.'
        : 'This concept would benefit from further practice.',
    })),
    progress: [],
    nextActions: input.candidates.nextActions.map(({ conceptRef, actionType }) => ({
      conceptRef,
      actionType,
      reason: fallbackActionReason(actionType, vi),
    })),
  };
}

function fallbackActionReason(actionType: LearningInsightInput['candidates']['nextActions'][number]['actionType'], vi: boolean): string {
  if (!vi) return 'This activity matches the current learning state of this concept.';
  if (actionType === 'LEARN') return 'Hãy xem lại phần kiến thức nền trước khi bắt đầu luyện tập.';
  if (actionType === 'REVIEW') return 'Hãy ôn thẻ ghi nhớ theo lịch để ghi nhớ nội dung này bền hơn.';
  if (actionType === 'CHALLENGE') return 'Bạn đã có nền tảng tốt; hãy thử bài luyện khó hơn để hiểu sâu hơn.';
  return 'Hãy làm thêm bài luyện để kiểm tra và củng cố mức độ hiểu nội dung này.';
}
