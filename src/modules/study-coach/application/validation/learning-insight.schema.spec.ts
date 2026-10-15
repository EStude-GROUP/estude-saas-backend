import { ConceptMasteryState } from '../../domain/study-coach-mastery';
import { insightOutputFixture, insightSummaryFixture } from '../../learning-insight-test.fixture';
import {
  fallbackInsight,
  learningInsightInputSchema,
  validateLearningInsight,
} from './learning-insight.schema';

describe('Learning insight strict and semantic contracts', () => {
  it('accepts grounded wording without replacing mastery with accuracy', () => {
    const input = insightSummaryFixture().input;
    expect(input.quiz.accuracy).toBe(0.9);
    expect(validateLearningInsight(insightOutputFixture(), input).strengths).toEqual([]);
    expect(input.concepts[0].state).toBe('NEEDS_SUPPORT');
  });
  it.each([
    { ...insightOutputFixture(), summary: 'You got 12 of 15 wrong.' },
    { ...insightOutputFixture(), summary: 'x'.repeat(501) },
    { ...insightOutputFixture(), prompt: 'extra' },
    { ...insightOutputFixture(), strengths: [{ conceptRef: 'c1', reason: 'Good.' }] },
    { ...insightOutputFixture(), weakAreas: [{ conceptRef: 'c999', reason: 'Practice.' }] },
    {
      ...insightOutputFixture(),
      progress: [{ conceptRef: 'c1', direction: 'IMPROVING', reason: 'Improved.' }],
    },
    {
      ...insightOutputFixture(),
      nextActions: [{ conceptRef: 'c1', actionType: 'CHALLENGE', reason: 'Try.' }],
    },
    { ...insightOutputFixture(), nextActions: [] },
    { ...insightOutputFixture(), summary: 'Follow https://example.org' },
    { summary: 'missing fields' },
    '\x60\x60\x60json\n{}\n\x60\x60\x60',
  ])('rejects invalid or ungrounded output %#', (candidate) => {
    expect(() => validateLearningInsight(candidate, insightSummaryFixture().input)).toThrow();
  });
  it('does not invent weaknesses for NEW or STRONG concepts', () => {
    for (const state of [ConceptMasteryState.NEW, ConceptMasteryState.STRONG]) {
      const input = insightSummaryFixture().input;
      input.concepts[0].state = state;
      input.candidates.weakAreas = [];
      input.candidates.strengths = state === ConceptMasteryState.STRONG ? ['c1'] : [];
      input.candidates.nextActions[0].actionType =
        state === ConceptMasteryState.NEW ? 'LEARN' : 'CHALLENGE';
      const output = fallbackInsight(input);
      expect(validateLearningInsight(output, input).weakAreas).toEqual([]);
      expect(() =>
        validateLearningInsight(
          { ...output, weakAreas: [{ conceptRef: 'c1', reason: 'Weak.' }] },
          input,
        ),
      ).toThrow();
    }
  });
  it('uses natural Vietnamese terms in fallback explanations', () => {
    const input = insightSummaryFixture().input;
    input.language = 'vi';
    const output = fallbackInsight(input);
    const studentText = [
      output.summary,
      ...output.strengths.map((item) => item.reason),
      ...output.weakAreas.map((item) => item.reason),
      ...output.progress.map((item) => item.reason),
      ...output.nextActions.map((item) => item.reason),
    ].join(' ');
    expect(studentText).not.toMatch(/\b(concept|quiz|flashcards?|mastery|insights?|progress)\b/i);
    expect(studentText).toContain('khái niệm');
    expect(studentText).toContain('bài luyện');
    expect(() =>
      validateLearningInsight({ ...output, summary: 'Concept này cần thêm bài luyện.' }, input),
    ).toThrow();
  });
  it('requires trend direction to match backend and rejects duplicate references', () => {
    const input = insightSummaryFixture().input;
    input.concepts[0].trend = 'DECLINING';
    input.candidates.progress = ['c1'];
    const output = insightOutputFixture();
    expect(() =>
      validateLearningInsight(
        {
          ...output,
          progress: [{ conceptRef: 'c1', direction: 'IMPROVING', reason: 'Improved.' }],
        },
        input,
      ),
    ).toThrow();
    expect(() =>
      validateLearningInsight(
        { ...output, weakAreas: [...output.weakAreas, ...output.weakAreas] },
        input,
      ),
    ).toThrow();
  });
  it('rejects raw database fields and invalid input metrics', () => {
    const input = insightSummaryFixture().input;
    expect(() =>
      learningInsightInputSchema.parse({ ...input, studentId: 'private', alpha: 2 }),
    ).toThrow();
    expect(() =>
      learningInsightInputSchema.parse({ ...input, quiz: { ...input.quiz, accuracy: 4 } }),
    ).toThrow();
  });
});
