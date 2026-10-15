import { BadRequestException, ForbiddenException } from '@nestjs/common';
import { ExamKind } from '@prisma/client';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { UserRole } from '../../../common/enums/user-role.enum';
import { MASTERY_ALGORITHM_VERSION_NUMBER } from './study-coach-mastery';

export const MASTERY_CALCULATION_VERSION = MASTERY_ALGORITHM_VERSION_NUMBER;

export interface ExamContext {
  kind?: ExamKind | null;
  teacherId?: string | null;
  classId?: string | null;
  subjectId?: string | null;
  ownerStudentId?: string | null;
  sourceMaterialId?: string | null;
}

export interface MasteryEvidenceState {
  alpha: number;
  beta: number;
  correctCount: number;
  incorrectCount: number;
  attemptCount: number;
}

export interface MasteryEvidence {
  outcome: number;
  weight: number;
}

export interface ReviewState {
  intervalDays: number;
  easeFactor: number;
  repetitions: number;
  lapses: number;
}

export function assertStudyCoachStudent(user: AuthenticatedUser): void {
  if (user.role !== UserRole.STUDENT) {
    throw new ForbiddenException('AI Study Coach is only available to authenticated students');
  }
}

export function assertResourceOwner(user: AuthenticatedUser, ownerId: string): void {
  assertStudyCoachStudent(user);
  if (ownerId !== user.id) {
    throw new ForbiddenException('The requested Study Coach resource is not owned by this student');
  }
}

export function assertValidExamContext(context: ExamContext): void {
  const kind = context.kind ?? ExamKind.ASSIGNED_EXAM;
  if (kind === ExamKind.ASSIGNED_EXAM) {
    if (!context.teacherId || !context.classId || !context.subjectId) {
      throw new BadRequestException('ASSIGNED_EXAM requires teacher, class, and subject context');
    }
    return;
  }

  if (!context.ownerStudentId || !context.sourceMaterialId) {
    throw new BadRequestException(
      'STUDY_COACH exam requires student owner and source material context',
    );
  }
}

export function assertKnowledgeHierarchy(input: {
  mapDocumentId: string;
  topicDocumentId: string;
  topicKnowledgeMapId: string;
  knowledgeMapId: string;
  conceptDocumentId?: string;
}): void {
  if (
    input.mapDocumentId !== input.topicDocumentId ||
    input.topicKnowledgeMapId !== input.knowledgeMapId ||
    (input.conceptDocumentId !== undefined && input.conceptDocumentId !== input.topicDocumentId)
  ) {
    throw new BadRequestException('Knowledge hierarchy references different documents or maps');
  }
}

export function assertFlashcardContext(input: {
  flashcardDocumentId: string;
  conceptDocumentId: string;
}): void {
  if (input.flashcardDocumentId !== input.conceptDocumentId) {
    throw new BadRequestException('Flashcard and concept must belong to the same document');
  }
}

export function applyMasteryEvidence(state: MasteryEvidenceState, evidence: MasteryEvidence) {
  if (
    !Number.isFinite(state.alpha) ||
    !Number.isFinite(state.beta) ||
    state.alpha <= 0 ||
    state.beta <= 0
  ) {
    throw new BadRequestException('Mastery alpha and beta must be positive finite values');
  }
  if (
    !Number.isFinite(evidence.outcome) ||
    evidence.outcome < 0 ||
    evidence.outcome > 1 ||
    !Number.isFinite(evidence.weight) ||
    evidence.weight <= 0
  ) {
    throw new BadRequestException('Mastery evidence outcome or weight is invalid');
  }

  const alpha = state.alpha + evidence.outcome * evidence.weight;
  const beta = state.beta + (1 - evidence.outcome) * evidence.weight;
  const correct = evidence.outcome === 1;
  const incorrect = evidence.outcome === 0;
  return {
    alpha,
    beta,
    masteryScore: alpha / (alpha + beta),
    evidenceCount: Math.max(0, alpha + beta - 2),
    attemptCount: state.attemptCount + 1,
    correctCount: state.correctCount + (correct ? 1 : 0),
    incorrectCount: state.incorrectCount + (incorrect ? 1 : 0),
    calculationVersion: MASTERY_CALCULATION_VERSION,
  };
}

export function calculateNextReview(state: ReviewState, rating: number, reviewedAt: Date) {
  if (!Number.isInteger(rating) || rating < 1 || rating > 4) {
    throw new BadRequestException('Flashcard rating must be an integer from 1 to 4');
  }
  if (Number.isNaN(reviewedAt.getTime())) {
    throw new BadRequestException('Review timestamp is invalid');
  }

  let repetitions = state.repetitions;
  let lapses = state.lapses;
  let easeFactor = Math.max(1.3, state.easeFactor || 2.5);
  let intervalDays: number;

  if (rating <= 2) {
    repetitions = 0;
    lapses += 1;
    intervalDays = 1;
    easeFactor = Math.max(1.3, easeFactor - (rating === 1 ? 0.2 : 0.15));
  } else {
    repetitions += 1;
    easeFactor = Math.max(1.3, easeFactor + (rating === 4 ? 0.1 : 0));
    if (repetitions === 1) intervalDays = 1;
    else if (repetitions === 2) intervalDays = 6;
    else intervalDays = Math.max(1, Math.round(state.intervalDays * easeFactor));
  }

  const nextReviewAt = new Date(reviewedAt.getTime() + intervalDays * 86_400_000);
  return { intervalDays, easeFactor, repetitions, lapses, nextReviewAt };
}
