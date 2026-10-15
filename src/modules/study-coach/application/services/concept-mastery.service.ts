import { Injectable, NotFoundException } from '@nestjs/common';
import {
  LearningEventType,
  LearningMaterialPurpose,
  Prisma,
  StudyCoachContentStatus,
  StudyCoachProcessingStatus,
  UserRole,
} from '@prisma/client';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../../database/prisma.service';
import { applyMasteryEvidence } from '../../domain/study-coach-domain';
import {
  ADAPTIVE_DIFFICULTY_VERSION,
  classifyMastery,
  ConceptMasteryState,
  conceptEvidenceWeight,
  MASTERY_ALGORITHM_VERSION,
  MASTERY_ALGORITHM_VERSION_NUMBER,
  MASTERY_POLICY_VERSION,
  MASTERY_POLICY_VERSION_NUMBER,
  MINIMUM_MASTERY_EVIDENCE,
  targetDifficulty,
} from '../../domain/study-coach-mastery';
import { ListConceptMasteryDto } from '../dto/study-coach.dto';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

const NOT_DELETED = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };

type MasteryDbClient = Pick<
  Prisma.TransactionClient,
  | 'conceptMastery'
  | 'knowledgeConcept'
  | 'knowledgeTopic'
  | 'knowledgeMap'
  | 'examAttempt'
  | 'learningEvent'
  | 'learningMaterial'
>;
type LearningEventRecord = Prisma.LearningEventGetPayload<object>;
type JsonObject = Record<string, unknown>;

export interface QuestionAnsweredMasteryResult {
  eventId: string;
  applied: boolean;
  invalidConceptIds: string[];
  updatedConceptIds: string[];
}

export interface MasteryBackfillReport {
  mode: 'DRY_RUN' | 'APPLY';
  eventsScanned: number;
  eventsApplied: number;
  eventsSkipped: number;
  invalidEvents: number;
  conceptsUpdated: number;
}

@Injectable()
export class ConceptMasteryService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly ownership: StudyCoachOwnershipService,
  ) {}

  async list(user: AuthenticatedUser, query: ListConceptMasteryDto) {
    this.ownership.assertStudent(user);
    const documents = await this.prisma.learningMaterial.findMany({
      where: {
        ownerId: user.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        processingStatus: StudyCoachProcessingStatus.COMPLETED,
        ...(query.documentId ? { id: query.documentId } : {}),
        ...NOT_DELETED,
      },
      select: { id: true },
    });
    const documentIds = documents.map((document) => document.id);
    if (!documentIds.length) {
      return {
        items: [],
        total: 0,
        activity: this.emptyActivity(),
        policy: this.publicPolicy(),
      };
    }

    const activityWhere = {
      studentId: user.id,
      documentId: { in: documentIds },
    };
    const [concepts, flashcardReviewCount, quizAnswerCount, flashcardSessionCount, quizCompletionCount] = await Promise.all([
      this.prisma.knowledgeConcept.findMany({
        where: {
          documentId: { in: documentIds },
          status: StudyCoachContentStatus.ACTIVE,
          ...(query.topicId ? { topicId: query.topicId } : {}),
          ...(query.conceptId ? { id: query.conceptId } : {}),
        },
        orderBy: [{ topicId: 'asc' }, { name: 'asc' }, { id: 'asc' }],
      }),
      this.prisma.learningEvent.count({
        where: { ...activityWhere, eventType: LearningEventType.FLASHCARD_REVIEWED },
      }),
      this.prisma.learningEvent.count({
        where: { ...activityWhere, eventType: LearningEventType.QUESTION_ANSWERED },
      }),
      this.prisma.learningEvent.count({
        where: { ...activityWhere, eventType: LearningEventType.FLASHCARD_SESSION_COMPLETED },
      }),
      this.prisma.learningEvent.count({
        where: { ...activityWhere, eventType: LearningEventType.QUIZ_SUBMITTED },
      }),
    ]);
    const activity = {
      flashcardReviewCount,
      quizAnswerCount,
      flashcardSessionCount,
      quizCompletionCount,
      totalCompletedSessions: flashcardSessionCount + quizCompletionCount,
      totalActivityCount: flashcardSessionCount + quizCompletionCount,
    };
    if (!concepts.length) return { items: [], total: 0, activity, policy: this.publicPolicy() };
    const masteries = await this.prisma.conceptMastery.findMany({
      where: { studentId: user.id, conceptId: { in: concepts.map((concept) => concept.id) } },
    });
    const masteryByConceptId = new Map(masteries.map((mastery) => [mastery.conceptId, mastery]));
    const items = concepts
      .map((concept) => {
        const mastery = masteryByConceptId.get(concept.id);
        return mastery ? this.serialize(concept, mastery) : this.serializeNew(concept);
      })
      .filter((item) => !query.state || item.state === query.state)
      .sort(
        (left, right) =>
          left.conceptName.localeCompare(right.conceptName) || left.conceptId.localeCompare(right.conceptId),
      );
    return { items, total: items.length, activity, policy: this.publicPolicy() };
  }

  async getOne(user: AuthenticatedUser, conceptId: string) {
    const result = await this.list(user, { conceptId });
    const [item] = result.items;
    if (!item) {
      throw new NotFoundException({
        message: 'Không tìm thấy concept mastery.',
        errorCode: 'CONCEPT_MASTERY_NOT_FOUND',
      });
    }
    return item;
  }

  async backfill(apply: boolean): Promise<MasteryBackfillReport> {
    const report: MasteryBackfillReport = {
      mode: apply ? 'APPLY' : 'DRY_RUN',
      eventsScanned: 0,
      eventsApplied: 0,
      eventsSkipped: 0,
      invalidEvents: 0,
      conceptsUpdated: 0,
    };
    const updatedConceptIds = new Set<string>();
    const events = await this.prisma.learningEvent.findMany({
      where: {
        eventType: LearningEventType.QUESTION_ANSWERED,
        OR: [{ masteryProcessedAt: null }, { masteryProcessedAt: { isSet: false } }],
      },
      orderBy: [{ createdAt: 'asc' }, { id: 'asc' }],
    });
    report.eventsScanned = events.length;

    for (const candidate of events) {
      const attempt = candidate.attemptId
        ? await this.prisma.examAttempt.findFirst({
            where: { id: candidate.attemptId, studentId: candidate.studentId },
          })
        : null;
      if (!attempt) {
        report.invalidEvents += 1;
        continue;
      }
      try {
        const signal = readQuestionAnsweredSignal(candidate, attempt.questionSnapshot);
        const validConcepts = await this.validConcepts(
          this.prisma,
          candidate.studentId,
          candidate.documentId,
          signal.conceptIds,
        );
        if (validConcepts.length !== signal.conceptIds.length) report.invalidEvents += 1;
      } catch {
        report.invalidEvents += 1;
        continue;
      }
      if (!apply) continue;
      const result = await this.withTransactionRetry(async (transaction) => {
        const event = await transaction.learningEvent.findUnique({ where: { id: candidate.id } });
        const currentAttempt = candidate.attemptId
          ? await transaction.examAttempt.findFirst({
              where: { id: candidate.attemptId, studentId: candidate.studentId },
            })
          : null;
        if (!event || !currentAttempt) return null;
        return this.applyQuestionAnswered(transaction, event, currentAttempt.questionSnapshot);
      });
      if (!result || !result.applied) {
        report.eventsSkipped += 1;
        continue;
      }
      report.eventsApplied += 1;
      for (const conceptId of result.updatedConceptIds) updatedConceptIds.add(conceptId);
    }
    report.conceptsUpdated = updatedConceptIds.size;
    return report;
  }

  async applyQuestionAnswered(
    transaction: MasteryDbClient,
    event: LearningEventRecord,
    questionSnapshot: Prisma.JsonValue | null,
  ): Promise<QuestionAnsweredMasteryResult> {
    if (event.eventType !== LearningEventType.QUESTION_ANSWERED) {
      throw new Error('Only QUESTION_ANSWERED can update concept mastery');
    }
    if (event.masteryProcessedAt) {
      return {
        eventId: event.id,
        applied: false,
        invalidConceptIds: [],
        updatedConceptIds: [],
      };
    }

    const signal = readQuestionAnsweredSignal(event, questionSnapshot);
    const validConcepts = await this.validConcepts(
      transaction,
      event.studentId,
      event.documentId,
      signal.conceptIds,
    );
    const validIds = new Set(validConcepts.map((concept) => concept.id));
    const invalidConceptIds = signal.conceptIds.filter((id) => !validIds.has(id));
    const weight = conceptEvidenceWeight(signal.conceptIds.length);
    const updatedConceptIds: string[] = [];

    for (const concept of validConcepts) {
      const current = await transaction.conceptMastery.findUnique({
        where: {
          studentId_conceptId: { studentId: event.studentId, conceptId: concept.id },
        },
      });
      const next = applyMasteryEvidence(
        current ?? {
          alpha: 1,
          beta: 1,
          attemptCount: 0,
          correctCount: 0,
          incorrectCount: 0,
        },
        { outcome: signal.isCorrect ? 1 : 0, weight },
      );
      const accuracy = next.evidenceCount
        ? Math.max(0, next.alpha - 1) / next.evidenceCount
        : 0;
      const data = {
        alpha: next.alpha,
        beta: next.beta,
        masteryScore: next.masteryScore,
        evidenceCount: next.evidenceCount,
        attemptCount: next.attemptCount,
        correctCount: next.correctCount,
        incorrectCount: next.incorrectCount,
        accuracy,
        confidence: Math.min(1, next.evidenceCount / MINIMUM_MASTERY_EVIDENCE),
        lastObservedAt: event.createdAt,
        calculationVersion: MASTERY_ALGORITHM_VERSION_NUMBER,
        policyVersion: MASTERY_POLICY_VERSION_NUMBER,
      };
      if (current) {
        await transaction.conceptMastery.update({ where: { id: current.id }, data });
      } else {
        await transaction.conceptMastery.create({
          data: { studentId: event.studentId, conceptId: concept.id, ...data },
        });
      }
      updatedConceptIds.push(concept.id);
    }

    await transaction.learningEvent.update({
      where: { id: event.id },
      data: {
        masteryProcessedAt: new Date(),
        masteryAlgorithmVersion: MASTERY_ALGORITHM_VERSION_NUMBER,
        masteryPolicyVersion: MASTERY_POLICY_VERSION_NUMBER,
      },
    });
    return { eventId: event.id, applied: true, invalidConceptIds, updatedConceptIds };
  }

  private async validConcepts(
    transaction: MasteryDbClient,
    studentId: string,
    documentId: string | null,
    conceptIds: string[],
  ) {
    if (!documentId) return [];
    const document = await transaction.learningMaterial.findFirst({
      where: {
        id: documentId,
        ownerId: studentId,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        processingStatus: StudyCoachProcessingStatus.COMPLETED,
        ...NOT_DELETED,
      },
      select: { id: true },
    });
    if (!document) return [];
    const concepts = await transaction.knowledgeConcept.findMany({
      where: {
        id: { in: conceptIds },
        documentId,
        status: StudyCoachContentStatus.ACTIVE,
      },
    });
    const topics = await transaction.knowledgeTopic.findMany({
      where: { id: { in: [...new Set(concepts.map((concept) => concept.topicId))] }, documentId },
    });
    const maps = await transaction.knowledgeMap.findMany({
      where: {
        id: { in: [...new Set(topics.map((topic) => topic.knowledgeMapId))] },
        documentId,
        status: StudyCoachProcessingStatus.COMPLETED,
      },
    });
    const validMapIds = new Set(maps.map((map) => map.id));
    const validTopicIds = new Set(
      topics.filter((topic) => validMapIds.has(topic.knowledgeMapId)).map((topic) => topic.id),
    );
    return concepts.filter((concept) => validTopicIds.has(concept.topicId));
  }

  serialize(
    concept: Prisma.KnowledgeConceptGetPayload<object>,
    mastery: Prisma.ConceptMasteryGetPayload<object>,
  ) {
    const state = classifyMastery(mastery.masteryScore, mastery.evidenceCount);
    return {
      conceptId: concept.id,
      conceptName: concept.name,
      topicId: concept.topicId,
      documentId: concept.documentId,
      masteryScore: mastery.masteryScore,
      evidenceCount: mastery.evidenceCount,
      correctEvidence: Math.max(0, mastery.alpha - 1),
      incorrectEvidence: Math.max(0, mastery.beta - 1),
      state,
      targetDifficulty: targetDifficulty(state),
      masteryAlgorithmVersion: MASTERY_ALGORITHM_VERSION,
      masteryPolicyVersion: MASTERY_POLICY_VERSION,
      adaptiveDifficultyVersion: ADAPTIVE_DIFFICULTY_VERSION,
      updatedAt: mastery.updatedAt,
    };
  }

  private serializeNew(concept: Prisma.KnowledgeConceptGetPayload<object>) {
    const state = ConceptMasteryState.NEW;
    return {
      conceptId: concept.id,
      conceptName: concept.name,
      topicId: concept.topicId,
      documentId: concept.documentId,
      masteryScore: 0.5,
      evidenceCount: 0,
      correctEvidence: 0,
      incorrectEvidence: 0,
      state,
      targetDifficulty: targetDifficulty(state),
      masteryAlgorithmVersion: MASTERY_ALGORITHM_VERSION,
      masteryPolicyVersion: MASTERY_POLICY_VERSION,
      adaptiveDifficultyVersion: ADAPTIVE_DIFFICULTY_VERSION,
      updatedAt: concept.updatedAt,
    };
  }

  private emptyActivity() {
    return {
      flashcardReviewCount: 0,
      quizAnswerCount: 0,
      flashcardSessionCount: 0,
      quizCompletionCount: 0,
      totalCompletedSessions: 0,
      totalActivityCount: 0,
    };
  }

  private publicPolicy() {
    return { minimumEvidenceRequired: MINIMUM_MASTERY_EVIDENCE };
  }

  private async withTransactionRetry<T>(
    callback: (transaction: Prisma.TransactionClient) => Promise<T>,
  ): Promise<T> {
    let lastError: unknown;
    for (let attempt = 0; attempt < 3; attempt += 1) {
      try {
        return await this.prisma.$transaction(callback);
      } catch (cause) {
        lastError = cause;
        if (!isRetryableTransactionError(cause) || attempt === 2) throw cause;
      }
    }
    throw lastError;
  }
}

function readQuestionAnsweredSignal(
  event: LearningEventRecord,
  questionSnapshot: Prisma.JsonValue | null,
): { conceptIds: string[]; isCorrect: boolean } {
  const metadata = objectValue(event.metadata);
  if (typeof metadata.questionId !== 'string' || typeof metadata.isCorrect !== 'boolean') {
    throw new Error('QUESTION_ANSWERED metadata is invalid');
  }
  const question = objectArray(questionSnapshot).find(
    (item) => item.questionId === metadata.questionId,
  );
  if (!question) throw new Error('QUESTION_ANSWERED is not present in the attempt snapshot');
  const conceptIds = [
    ...new Set(
      Array.isArray(question.conceptIds)
        ? question.conceptIds.filter((id): id is string => typeof id === 'string')
        : [],
    ),
  ];
  if (!conceptIds.length) throw new Error('Snapshot question has no canonical concept IDs');
  return { conceptIds, isCorrect: metadata.isCorrect };
}

function objectArray(value: unknown): JsonObject[] {
  return Array.isArray(value)
    ? value.filter(
        (item): item is JsonObject => Boolean(item) && typeof item === 'object' && !Array.isArray(item),
      )
    : [];
}

function objectValue(value: unknown): JsonObject {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as JsonObject : {};
}

function isRetryableTransactionError(cause: unknown): boolean {
  if (cause instanceof Prisma.PrismaClientKnownRequestError) {
    return cause.code === 'P2002' || cause.code === 'P2034';
  }
  return /WriteConflict|TransientTransactionError/i.test(
    cause instanceof Error ? cause.message : '',
  );
}
