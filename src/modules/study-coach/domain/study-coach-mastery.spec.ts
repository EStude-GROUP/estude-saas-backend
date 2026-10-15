import { Difficulty, QuestionType } from '@prisma/client';
import {
  classifyMastery,
  conceptEvidenceWeight,
  ConceptMasteryState,
  selectAdaptiveQuestions,
  targetDifficulty,
} from './study-coach-mastery';

describe('Concept mastery policy V1', () => {
  it('splits one evidence mass across every canonical concept without rounding', () => {
    expect(conceptEvidenceWeight(2)).toBe(0.5);
    expect(conceptEvidenceWeight(3) * 3).toBeCloseTo(1);
    expect(() => conceptEvidenceWeight(0)).toThrow();
  });

  it.each([
    [0.99, 2.9999, ConceptMasteryState.NEW],
    [0.5999, 3, ConceptMasteryState.NEEDS_SUPPORT],
    [0.6, 3, ConceptMasteryState.DEVELOPING],
    [0.7499, 3, ConceptMasteryState.DEVELOPING],
    [0.75, 3, ConceptMasteryState.PROFICIENT],
    [0.8999, 3, ConceptMasteryState.PROFICIENT],
    [0.9, 3, ConceptMasteryState.STRONG],
  ])('classifies score %s and evidence %s as %s', (score, evidence, expected) => {
    expect(classifyMastery(score, evidence)).toBe(expected);
  });

  it.each([
    [ConceptMasteryState.NEW, Difficulty.EASY],
    [ConceptMasteryState.NEEDS_SUPPORT, Difficulty.EASY],
    [ConceptMasteryState.DEVELOPING, Difficulty.MEDIUM],
    [ConceptMasteryState.PROFICIENT, Difficulty.MEDIUM],
    [ConceptMasteryState.STRONG, Difficulty.HARD],
  ])('maps %s to %s deterministically', (state, expected) => {
    expect(targetDifficulty(state)).toBe(expected);
  });

  it('keeps a single correct answer behind the minimum-evidence difficulty gate', () => {
    const state = classifyMastery(2 / 3, 1);
    expect(state).toBe(ConceptMasteryState.NEW);
    expect(targetDifficulty(state)).toBe(Difficulty.EASY);
  });
});

describe('Adaptive selection V1', () => {
  it('keeps the existing deterministic selection when no mastery exists', () => {
    const bank = [
      { id: 'a', type: QuestionType.SINGLE_CHOICE, difficulty: Difficulty.EASY, conceptIds: ['a'] },
      { id: 'b', type: QuestionType.MULTIPLE_CHOICE, difficulty: Difficulty.MEDIUM, conceptIds: ['b'] },
      { id: 'c', type: QuestionType.TRUE_FALSE, difficulty: Difficulty.HARD, conceptIds: ['c'] },
    ];
    const first = selectAdaptiveQuestions(bank, [], 3, 'same-seed');
    const second = selectAdaptiveQuestions(bank, [], 3, 'same-seed');
    expect(first).toEqual(second);
    expect(first.adaptive).toBe(false);
  });

  it('prioritizes weaker concepts, remains deterministic, and never repeats a question', () => {
    const bank = [
      { id: 'easy-a', type: QuestionType.SINGLE_CHOICE, difficulty: Difficulty.EASY, conceptIds: ['weak'] },
      { id: 'hard-a', type: QuestionType.SINGLE_CHOICE, difficulty: Difficulty.HARD, conceptIds: ['strong'] },
      { id: 'easy-b', type: QuestionType.SINGLE_CHOICE, difficulty: Difficulty.EASY, conceptIds: ['weak'] },
    ];
    const masteries = [
      { conceptId: 'weak', masteryScore: 0.4, evidenceCount: 4, updatedAt: new Date('2026-01-01') },
      { conceptId: 'strong', masteryScore: 0.95, evidenceCount: 8, updatedAt: new Date('2026-01-01') },
    ];
    const first = selectAdaptiveQuestions(bank, masteries, 2, 'attempt-a');
    const second = selectAdaptiveQuestions(bank, masteries, 2, 'attempt-a');
    expect(first).toEqual(second);
    expect(first.questions.every((question) => question.conceptIds.includes('weak'))).toBe(true);
    expect(new Set(first.questions.map((question) => question.id)).size).toBe(2);
  });
});
