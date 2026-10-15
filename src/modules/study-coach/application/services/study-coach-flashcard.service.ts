import { ConflictException, Injectable, NotFoundException } from '@nestjs/common';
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
import {
  CompleteFlashcardSessionDto,
  FlashcardReviewFoundationDto,
  ListStudyCoachFlashcardsDto,
  StudyCoachFlashcardQueueDto,
} from '../dto/study-coach.dto';
import { calculateNextReview, ReviewState } from '../../domain/study-coach-domain';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';
import { STUDY_COACH_MAX_FLASHCARDS } from '../../domain/study-coach-processing';

const NOT_DELETED = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
const INITIAL_REVIEW_STATE: ReviewState = {
  intervalDays: 0,
  easeFactor: 2.5,
  repetitions: 0,
  lapses: 0,
};
const REVIEW_ALGORITHM_VERSION = 'SM2_RATING_1_4_V1';
const TRANSACTION_ATTEMPTS = 8;

interface ReviewScheduleView {
  intervalDays: number;
  easeFactor: number;
  repetitions: number;
  lapses: number;
  lastRating: number | null;
  lastReviewedAt: Date | null;
  nextReviewAt: Date;
}

@Injectable()
export class StudyCoachFlashcardService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly ownership: StudyCoachOwnershipService,
  ) {}

  async list(user: AuthenticatedUser, query: ListStudyCoachFlashcardsDto, now = new Date()) {
    const documents = await this.ownedDocuments(user, query.documentId);
    if (!documents.size) return { items: [], total: 0 };

    const cards = await this.prisma.flashcard.findMany({
      where: {
        documentId: { in: [...documents.keys()] },
        ...(query.conceptId ? { conceptId: query.conceptId } : {}),
        status: query.status,
      },
      orderBy: [{ createdAt: 'asc' }, { id: 'asc' }],
    });
    const schedules = await this.schedulesFor(
      user.id,
      cards.map((card) => card.id),
    );
    const filtered = cards.filter((card) => {
      if (query.due === undefined) return true;
      const schedule = schedules.get(card.id);
      const isDue = Boolean(schedule && schedule.nextReviewAt.getTime() <= now.getTime());
      return query.due ? isDue : !isDue;
    });
    const selected = filtered.slice(0, query.limit);
    return {
      items: await this.serializeCards(selected, schedules, documents),
      total: filtered.length,
    };
  }

  async dueQueue(user: AuthenticatedUser, query: StudyCoachFlashcardQueueDto, now = new Date()) {
    const snapshot = await this.queueSnapshot(user, query.documentId, now);
    const mode = query.mode ?? 'DUE';
    const scheduled = snapshot.scheduled;
    const available = [...snapshot.due, ...snapshot.newCards];
    const candidates = mode === 'ALL' ? [...available, ...scheduled] : available;
    const cards = candidates.slice(0, STUDY_COACH_MAX_FLASHCARDS);
    return {
      cards: await this.serializeCards(cards, snapshot.schedules, snapshot.documents, (cardId) =>
        snapshot.dueIds.has(cardId)
          ? 'DUE'
          : snapshot.newIds.has(cardId)
            ? 'NEW'
            : 'PRACTICE',
      ),
      actualSize: cards.length,
      dueCount: snapshot.due.length,
      newCount: snapshot.newCards.length,
      scheduledCount: scheduled.length,
      totalAvailable: available.length,
      totalCards: available.length + scheduled.length,
      mode,
      asOf: now,
    };
  }

  async getOne(user: AuthenticatedUser, flashcardId: string) {
    const card = await this.requireOwnedCard(user, flashcardId);
    const documents = await this.ownedDocuments(user, card.documentId);
    const schedules = await this.schedulesFor(user.id, [card.id]);
    const [serialized] = await this.serializeCards([card], schedules, documents);
    return serialized;
  }

  async review(
    user: AuthenticatedUser,
    flashcardId: string,
    dto: FlashcardReviewFoundationDto,
    reviewedAt = new Date(),
  ) {
    const card = await this.requireOwnedCard(user, flashcardId);
    let transition;
    try {
      transition = await this.withTransactionRetry(async (transaction) => {
        const existingEvent = await transaction.learningEvent.findUnique({
          where: {
            studentId_clientEventId: { studentId: user.id, clientEventId: dto.clientEventId },
          },
        });
        if (existingEvent) {
          this.assertSameReview(existingEvent, flashcardId);
          const schedule = await transaction.reviewSchedule.findUniqueOrThrow({
            where: { studentId_flashcardId: { studentId: user.id, flashcardId } },
          });
          return { eventId: existingEvent.id, idempotentReplay: true, schedule };
        }

        const current = await transaction.reviewSchedule.findUnique({
          where: { studentId_flashcardId: { studentId: user.id, flashcardId } },
        });
        const before = current ? this.reviewState(current) : INITIAL_REVIEW_STATE;
        const next = calculateNextReview(before, dto.rating, reviewedAt);
        const event = await transaction.learningEvent.create({
          data: {
            studentId: user.id,
            eventType: LearningEventType.FLASHCARD_REVIEWED,
            conceptId: card.conceptId,
            documentId: card.documentId,
            flashcardId: card.id,
            clientEventId: dto.clientEventId,
            metadata: {
              rating: dto.rating,
              algorithm: REVIEW_ALGORITHM_VERSION,
              scheduleBefore: {
                intervalDays: before.intervalDays,
                easeFactor: before.easeFactor,
                repetitions: before.repetitions,
                lapses: before.lapses,
              },
              scheduleAfter: {
                ...next,
                nextReviewAt: next.nextReviewAt.toISOString(),
              },
            },
            createdAt: reviewedAt,
          },
        });
        const schedule = await transaction.reviewSchedule.upsert({
          where: { studentId_flashcardId: { studentId: user.id, flashcardId } },
          update: {
            ...next,
            lastRating: dto.rating,
            lastReviewedAt: reviewedAt,
          },
          create: {
            studentId: user.id,
            flashcardId,
            ...next,
            lastRating: dto.rating,
            lastReviewedAt: reviewedAt,
          },
        });
        return { eventId: event.id, idempotentReplay: false, schedule };
      });
    } catch (cause) {
      if (!(cause instanceof Prisma.PrismaClientKnownRequestError) || cause.code !== 'P2002') {
        throw cause;
      }
      const replay = await this.loadIdempotentReplay(user.id, flashcardId, dto.clientEventId);
      if (!replay) {
        throw new ConflictException({
          message: 'Review đang xung đột với một cập nhật đồng thời. Vui lòng thử lại.',
          errorCode: 'REVIEW_CONFLICT',
        });
      }
      transition = replay;
    }

    const remaining = await this.queueSnapshot(user, card.documentId, reviewedAt);
    return {
      flashcardId,
      conceptId: card.conceptId,
      eventId: transition.eventId,
      idempotentReplay: transition.idempotentReplay,
      reviewedAt: transition.schedule.lastReviewedAt,
      schedule: this.scheduleView(transition.schedule),
      remaining: {
        due: remaining.due.length,
        new: remaining.newCards.length,
        total: remaining.due.length + remaining.newCards.length,
      },
    };
  }

  async completeSession(
    user: AuthenticatedUser,
    dto: CompleteFlashcardSessionDto,
    completedAt = new Date(),
  ) {
    await this.ownedDocuments(user, dto.documentId);
    const existing = await this.prisma.learningEvent.findUnique({
      where: {
        studentId_clientEventId: { studentId: user.id, clientEventId: dto.clientEventId },
      },
    });
    if (existing) {
      this.assertSameCompletedSession(existing, dto.documentId);
      return { eventId: existing.id, completedAt: existing.createdAt, idempotentReplay: true };
    }
    try {
      const event = await this.prisma.learningEvent.create({
        data: {
          studentId: user.id,
          eventType: LearningEventType.FLASHCARD_SESSION_COMPLETED,
          documentId: dto.documentId,
          clientEventId: dto.clientEventId,
          metadata: { reviewedCardCount: dto.reviewedCardCount, mode: dto.mode },
          createdAt: completedAt,
        },
      });
      return { eventId: event.id, completedAt: event.createdAt, idempotentReplay: false };
    } catch (cause) {
      if (!(cause instanceof Prisma.PrismaClientKnownRequestError) || cause.code !== 'P2002') throw cause;
      const replay = await this.prisma.learningEvent.findUniqueOrThrow({
        where: {
          studentId_clientEventId: { studentId: user.id, clientEventId: dto.clientEventId },
        },
      });
      this.assertSameCompletedSession(replay, dto.documentId);
      return { eventId: replay.id, completedAt: replay.createdAt, idempotentReplay: true };
    }
  }

  private async withTransactionRetry<T>(
    callback: (transaction: Prisma.TransactionClient) => Promise<T>,
  ): Promise<T> {
    let lastError: unknown;
    for (let attempt = 0; attempt < TRANSACTION_ATTEMPTS; attempt += 1) {
      try {
        return await this.prisma.$transaction(callback);
      } catch (cause) {
        lastError = cause;
        if (!isRetryableTransactionError(cause) || attempt === TRANSACTION_ATTEMPTS - 1) {
          throw cause;
        }
        await transactionRetryDelay(attempt);
      }
    }
    throw lastError;
  }

  private async requireOwnedCard(user: AuthenticatedUser, flashcardId: string) {
    this.ownership.assertStudent(user);
    const card = await this.prisma.flashcard.findFirst({
      where: { id: flashcardId, status: StudyCoachContentStatus.ACTIVE },
    });
    if (!card) this.notFound();
    const documents = await this.ownedDocuments(user, card.documentId);
    if (!documents.has(card.documentId)) this.notFound();
    return card;
  }

  private async ownedDocuments(user: AuthenticatedUser, documentId?: string) {
    this.ownership.assertStudent(user);
    const documents = await this.prisma.learningMaterial.findMany({
      where: {
        ...(documentId ? { id: documentId } : {}),
        ownerId: user.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        processingStatus: StudyCoachProcessingStatus.COMPLETED,
        ...NOT_DELETED,
      },
      select: { id: true, originalName: true },
    });
    if (documentId && !documents.length) this.notFound();
    return new Map(documents.map((document) => [document.id, document.originalName]));
  }

  private async queueSnapshot(user: AuthenticatedUser, documentId: string | undefined, now: Date) {
    const documents = await this.ownedDocuments(user, documentId);
    if (!documents.size) {
      return {
        documents,
        due: [],
        newCards: [],
        scheduled: [],
        dueIds: new Set<string>(),
        newIds: new Set<string>(),
        schedules: new Map<string, ReviewScheduleView>(),
      };
    }
    const cards = await this.prisma.flashcard.findMany({
      where: {
        documentId: { in: [...documents.keys()] },
        status: StudyCoachContentStatus.ACTIVE,
      },
      orderBy: [{ createdAt: 'asc' }, { id: 'asc' }],
    });
    const schedules = await this.schedulesFor(
      user.id,
      cards.map((card) => card.id),
    );
    const due = cards
      .filter((card) => {
        const schedule = schedules.get(card.id);
        return Boolean(schedule && schedule.nextReviewAt.getTime() <= now.getTime());
      })
      .sort((left, right) => {
        const leftDue = schedules.get(left.id)!.nextReviewAt.getTime();
        const rightDue = schedules.get(right.id)!.nextReviewAt.getTime();
        return leftDue - rightDue || left.id.localeCompare(right.id);
      });
    const newCards = cards.filter((card) => !schedules.has(card.id));
    const scheduled = cards
      .filter((card) => {
        const schedule = schedules.get(card.id);
        return Boolean(schedule && schedule.nextReviewAt.getTime() > now.getTime());
      })
      .sort((left, right) => {
        const leftDue = schedules.get(left.id)!.nextReviewAt.getTime();
        const rightDue = schedules.get(right.id)!.nextReviewAt.getTime();
        return leftDue - rightDue || left.id.localeCompare(right.id);
      });
    return {
      documents,
      due,
      newCards,
      scheduled,
      dueIds: new Set(due.map((card) => card.id)),
      newIds: new Set(newCards.map((card) => card.id)),
      schedules,
    };
  }

  private async schedulesFor(studentId: string, flashcardIds: string[]) {
    if (!flashcardIds.length) return new Map<string, ReviewScheduleView>();
    const schedules = await this.prisma.reviewSchedule.findMany({
      where: { studentId, flashcardId: { in: flashcardIds } },
    });
    return new Map(schedules.map((schedule) => [schedule.flashcardId, schedule]));
  }

  private async serializeCards<
    T extends {
      id: string;
      documentId: string;
      conceptId: string;
      front: string;
      back: string;
      difficulty: string;
      sourceReferences: Prisma.JsonValue;
      generationVersion: number;
    },
  >(
    cards: T[],
    schedules: Map<string, ReviewScheduleView>,
    documents: Map<string, string>,
    queueKind?: (cardId: string) => 'DUE' | 'NEW' | 'PRACTICE',
  ) {
    const conceptIds = [...new Set(cards.map((card) => card.conceptId))];
    const concepts = conceptIds.length
      ? await this.prisma.knowledgeConcept.findMany({
          where: { id: { in: conceptIds }, status: StudyCoachContentStatus.ACTIVE },
          select: { id: true, name: true },
        })
      : [];
    const conceptNames = new Map(concepts.map((concept) => [concept.id, concept.name]));
    return cards.map((card) => ({
      id: card.id,
      document: { id: card.documentId, name: documents.get(card.documentId) ?? '' },
      concept: { id: card.conceptId, title: conceptNames.get(card.conceptId) ?? '' },
      front: card.front,
      back: card.back,
      difficulty: card.difficulty,
      sourceReferences: this.sourceReferences(card.sourceReferences),
      generationVersion: card.generationVersion,
      ...(queueKind ? { queueKind: queueKind(card.id) } : {}),
      review: schedules.has(card.id) ? this.scheduleView(schedules.get(card.id)!) : null,
    }));
  }

  private sourceReferences(value: Prisma.JsonValue) {
    if (!Array.isArray(value)) return [];
    return value.flatMap((item) => {
      if (!item || typeof item !== 'object' || Array.isArray(item)) return [];
      const reference = item;
      return [
        {
          pageNumber: typeof reference.pageNumber === 'number' ? reference.pageNumber : null,
          section: typeof reference.section === 'string' ? reference.section : null,
          excerpt: typeof reference.sourceText === 'string' ? reference.sourceText : '',
        },
      ];
    });
  }

  private reviewState(schedule: ReviewScheduleView): ReviewState {
    return {
      intervalDays: schedule.intervalDays,
      easeFactor: schedule.easeFactor,
      repetitions: schedule.repetitions,
      lapses: schedule.lapses,
    };
  }

  private scheduleView(schedule: ReviewScheduleView) {
    return {
      intervalDays: schedule.intervalDays,
      easeFactor: schedule.easeFactor,
      repetitions: schedule.repetitions,
      lapses: schedule.lapses,
      lastRating: schedule.lastRating,
      lastReviewedAt: schedule.lastReviewedAt,
      nextReviewAt: schedule.nextReviewAt,
    };
  }

  private async loadIdempotentReplay(
    studentId: string,
    flashcardId: string,
    clientEventId: string,
  ) {
    const event = await this.prisma.learningEvent.findUnique({
      where: { studentId_clientEventId: { studentId, clientEventId } },
    });
    if (!event) return null;
    this.assertSameReview(event, flashcardId);
    const schedule = await this.prisma.reviewSchedule.findUniqueOrThrow({
      where: { studentId_flashcardId: { studentId, flashcardId } },
    });
    return { eventId: event.id, idempotentReplay: true, schedule };
  }

  private assertSameReview(
    event: { eventType: LearningEventType; flashcardId: string | null },
    flashcardId: string,
  ): void {
    if (
      event.eventType !== LearningEventType.FLASHCARD_REVIEWED ||
      event.flashcardId !== flashcardId
    ) {
      throw new ConflictException({
        message: 'clientEventId đã được sử dụng cho một learning event khác.',
        errorCode: 'REVIEW_CONFLICT',
      });
    }
  }

  private assertSameCompletedSession(
    event: { eventType: LearningEventType; documentId: string | null },
    documentId: string,
  ): void {
    if (
      event.eventType !== LearningEventType.FLASHCARD_SESSION_COMPLETED ||
      event.documentId !== documentId
    ) {
      throw new ConflictException({
        message: 'clientEventId đã được sử dụng cho một learning event khác.',
        errorCode: 'FLASHCARD_SESSION_CONFLICT',
      });
    }
  }

  private notFound(): never {
    throw new NotFoundException({
      message: 'Không tìm thấy flashcard Study Coach.',
      errorCode: 'FLASHCARD_NOT_FOUND',
    });
  }
}

function isRetryableTransactionError(cause: unknown): boolean {
  if (cause instanceof Prisma.PrismaClientKnownRequestError) {
    return cause.code === 'P2002' || cause.code === 'P2034';
  }
  const message = cause instanceof Error ? cause.message : '';
  return /WriteConflict|TransientTransactionError/i.test(message);
}

function transactionRetryDelay(attempt: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, Math.min(5 * 2 ** attempt, 250)));
}
