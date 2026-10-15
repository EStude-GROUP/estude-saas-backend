import { UserRole } from '../../common/enums/user-role.enum';
import { UserStatus } from '../../common/enums/user-status.enum';
import { ConceptMasteryState } from './domain/study-coach-mastery';
import { LearningSummary } from './application/services/learning-summary.service';
import {
  fallbackInsight,
  INSIGHT_INPUT_VERSION,
  LearningInsightInput,
} from './application/validation/learning-insight.schema';

export const insightStudent = {
  id: '507f1f77bcf86cd799439001',
  accountName: 'learner',
  sessionId: 'session',
  role: UserRole.STUDENT,
  status: UserStatus.ACTIVE,
};
export const insightDocumentId = '507f1f77bcf86cd799439002';
export const insightConceptId = '507f1f77bcf86cd799439003';
export const insightTopicId = '507f1f77bcf86cd799439004';

export function insightSummaryFixture(): LearningSummary {
  const input: LearningInsightInput = {
    schemaVersion: INSIGHT_INPUT_VERSION,
    scope: 'DOCUMENT',
    language: 'vi',
    documents: [{ documentRef: 'd1', title: 'Biology' }],
    topics: [{ topicRef: 't1', documentRef: 'd1', name: 'Cells' }],
    concepts: [
      {
        conceptRef: 'c1',
        documentRef: 'd1',
        topicRef: 't1',
        name: 'Cell',
        masteryScore: 0.4,
        evidenceCount: 3,
        correctEvidence: 1,
        incorrectEvidence: 2,
        state: ConceptMasteryState.NEEDS_SUPPORT,
        targetDifficulty: 'EASY',
        masteryAlgorithmVersion: 'BETA_MASTERY_V1',
        masteryPolicyVersion: 'MASTERY_POLICY_V1',
        updatedAt: '2026-09-12T00:00:00.000Z',
        trend: 'INSUFFICIENT_DATA',
        olderAccuracy: null,
        recentAccuracy: null,
      },
    ],
    relations: [],
    quiz: {
      attemptCount: 1,
      completedAttempts: 1,
      questionCount: 10,
      score: 9,
      answeredCount: 10,
      correctCount: 9,
      incorrectCount: 1,
      accuracy: 0.9,
      meanResponseTimeMs: 2000,
    },
    flashcards: { reviewCount: 4, againCount: 1, hardCount: 1, goodCount: 1, easyCount: 1 },
    window: {
      quizEventLimit: 100,
      flashcardEventLimit: 100,
      attemptLimit: 100,
      quizLatestAt: '2026-09-12T00:00:00.000Z',
      flashcardLatestAt: '2026-09-12T00:00:00.000Z',
      omittedConceptCount: 0,
      invalidQuizSignals: 0,
    },
    candidates: {
      strengths: [],
      weakAreas: ['c1'],
      progress: [],
      nextActions: [{ conceptRef: 'c1', actionType: 'PRACTICE', priority: 1 }],
    },
  };
  return {
    input,
    documentIds: [insightDocumentId],
    conceptMapping: {
      c1: { conceptId: insightConceptId, documentId: insightDocumentId, topicId: insightTopicId },
    },
    evidence: { quizEventIds: ['event1'], flashcardEventIds: ['event2'], attemptIds: ['attempt1'] },
    stateFingerprint: 'state-a',
  };
}
export function insightOutputFixture() {
  return fallbackInsight(insightSummaryFixture().input);
}
