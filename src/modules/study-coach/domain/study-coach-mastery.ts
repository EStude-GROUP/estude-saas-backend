import { Difficulty, QuestionType } from '@prisma/client';
import { createHash } from 'node:crypto';

export const MASTERY_ALGORITHM_VERSION = 'BETA_MASTERY_V1';
export const MASTERY_ALGORITHM_VERSION_NUMBER = 1;
export const MASTERY_POLICY_VERSION = 'MASTERY_POLICY_V1';
export const MASTERY_POLICY_VERSION_NUMBER = 1;
export const ADAPTIVE_DIFFICULTY_VERSION = 'ADAPTIVE_DIFFICULTY_V1';
export const ADAPTIVE_SELECTION_VERSION = 'ADAPTIVE_SELECTION_V1';
export const MINIMUM_MASTERY_EVIDENCE = 3;

export enum ConceptMasteryState {
  NEW = 'NEW',
  NEEDS_SUPPORT = 'NEEDS_SUPPORT',
  DEVELOPING = 'DEVELOPING',
  PROFICIENT = 'PROFICIENT',
  STRONG = 'STRONG',
}

export interface MasterySummary {
  conceptId: string;
  masteryScore: number;
  evidenceCount: number;
  updatedAt: Date;
}

export interface AdaptiveQuestionCandidate {
  id: string;
  type: QuestionType;
  difficulty: Difficulty;
  conceptIds: string[];
}

export function conceptEvidenceWeight(conceptCount: number): number {
  if (!Number.isInteger(conceptCount) || conceptCount < 1) {
    throw new Error('Concept evidence requires at least one canonical concept');
  }
  return 1 / conceptCount;
}

export function classifyMastery(
  masteryScore: number,
  evidenceCount: number,
): ConceptMasteryState {
  if (!Number.isFinite(masteryScore) || masteryScore < 0 || masteryScore > 1) {
    throw new Error('Mastery score must be between zero and one');
  }
  if (!Number.isFinite(evidenceCount) || evidenceCount < 0) {
    throw new Error('Mastery evidence count cannot be negative');
  }
  if (evidenceCount < MINIMUM_MASTERY_EVIDENCE) return ConceptMasteryState.NEW;
  if (masteryScore < 0.6) return ConceptMasteryState.NEEDS_SUPPORT;
  if (masteryScore < 0.75) return ConceptMasteryState.DEVELOPING;
  if (masteryScore < 0.9) return ConceptMasteryState.PROFICIENT;
  return ConceptMasteryState.STRONG;
}

export function targetDifficulty(state: ConceptMasteryState): Difficulty {
  if (state === ConceptMasteryState.STRONG) return Difficulty.HARD;
  if (
    state === ConceptMasteryState.DEVELOPING ||
    state === ConceptMasteryState.PROFICIENT
  ) {
    return Difficulty.MEDIUM;
  }
  return Difficulty.EASY;
}

export function selectAdaptiveQuestions<T extends AdaptiveQuestionCandidate>(
  bank: T[],
  masteries: MasterySummary[],
  count: number,
  seed: string,
): { questions: T[]; adaptive: boolean } {
  const baseline = deterministicOrder(bank, seed);
  const requested = Math.min(count, baseline.length);
  if (!masteries.length) {
    return { questions: baseline.slice(0, requested), adaptive: false };
  }

  const masteryByConcept = new Map(masteries.map((item) => [item.conceptId, item]));
  const selected: T[] = [];
  const used = new Set<string>();
  for (const slot of baseline.slice(0, requested)) {
    const sameType = bank.filter((question) => question.type === slot.type && !used.has(question.id));
    const candidates = sameType.length
      ? sameType
      : bank.filter((question) => !used.has(question.id));
    const [next] = [...candidates].sort((left, right) =>
      compareAdaptiveCandidates(left, right, masteryByConcept, seed),
    );
    if (!next) break;
    selected.push(next);
    used.add(next.id);
  }
  return { questions: selected, adaptive: true };
}

function compareAdaptiveCandidates<T extends AdaptiveQuestionCandidate>(
  left: T,
  right: T,
  masteryByConcept: Map<string, MasterySummary>,
  seed: string,
): number {
  const a = priorityForQuestion(left, masteryByConcept);
  const b = priorityForQuestion(right, masteryByConcept);
  return (
    a.statePriority - b.statePriority ||
    a.masteryScore - b.masteryScore ||
    a.updatedAt - b.updatedAt ||
    difficultyDistance(left.difficulty, a.target) - difficultyDistance(right.difficulty, b.target) ||
    stableHash(seed, left.id).localeCompare(stableHash(seed, right.id)) ||
    left.id.localeCompare(right.id)
  );
}

function priorityForQuestion(
  question: AdaptiveQuestionCandidate,
  masteryByConcept: Map<string, MasterySummary>,
) {
  const priorities = question.conceptIds.map((conceptId) => {
    const mastery = masteryByConcept.get(conceptId);
    const state = mastery
      ? classifyMastery(mastery.masteryScore, mastery.evidenceCount)
      : ConceptMasteryState.NEW;
    return {
      statePriority: MASTERY_STATE_PRIORITY[state],
      masteryScore: mastery?.masteryScore ?? 0.5,
      updatedAt: mastery?.updatedAt.getTime() ?? 0,
      target: targetDifficulty(state),
      conceptId,
    };
  });
  return priorities.sort(
    (left, right) =>
      left.statePriority - right.statePriority ||
      left.masteryScore - right.masteryScore ||
      left.updatedAt - right.updatedAt ||
      left.conceptId.localeCompare(right.conceptId),
  )[0] ?? {
    statePriority: MASTERY_STATE_PRIORITY[ConceptMasteryState.NEW],
    masteryScore: 0.5,
    updatedAt: 0,
    target: Difficulty.EASY,
    conceptId: '',
  };
}

const MASTERY_STATE_PRIORITY: Record<ConceptMasteryState, number> = {
  [ConceptMasteryState.NEEDS_SUPPORT]: 0,
  [ConceptMasteryState.DEVELOPING]: 1,
  [ConceptMasteryState.NEW]: 2,
  [ConceptMasteryState.PROFICIENT]: 3,
  [ConceptMasteryState.STRONG]: 4,
};

const DIFFICULTY_LEVEL: Record<Difficulty, number> = {
  [Difficulty.EASY]: 0,
  [Difficulty.MEDIUM]: 1,
  [Difficulty.HARD]: 2,
  [Difficulty.VERY_HARD]: 3,
};

function difficultyDistance(actual: Difficulty, target: Difficulty): number {
  return Math.abs(DIFFICULTY_LEVEL[actual] - DIFFICULTY_LEVEL[target]);
}

function deterministicOrder<T extends { id: string }>(items: T[], seed: string): T[] {
  return [...items].sort(
    (left, right) =>
      stableHash(seed, left.id).localeCompare(stableHash(seed, right.id)) ||
      left.id.localeCompare(right.id),
  );
}

function stableHash(seed: string, id: string): string {
  return createHash('sha256').update(`${seed}:${id}`).digest('hex');
}
