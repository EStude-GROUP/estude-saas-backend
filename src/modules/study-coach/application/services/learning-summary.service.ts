import {
  BadRequestException,
  Injectable,
  NotFoundException,
  PayloadTooLargeException,
} from '@nestjs/common';
import {
  AttemptStatus,
  ExamKind,
  LearningEventType,
  LearningMaterialPurpose,
  StudyCoachContentStatus,
  StudyCoachProcessingStatus,
  UserRole,
} from '@prisma/client';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../../database/prisma.service';
import {
  classifyMastery,
  ConceptMasteryState,
  MASTERY_ALGORITHM_VERSION,
  MASTERY_POLICY_VERSION,
  targetDifficulty,
} from '../../domain/study-coach-mastery';
import { LearningInsightQueryDto } from '../dto/learning-insight.dto';
import {
  INSIGHT_CONCEPT_LIMIT,
  INSIGHT_INPUT_VERSION,
  INSIGHT_MAX_INPUT_CHARACTERS,
  INSIGHT_WINDOW,
  InsightConcept,
  LearningInsightInput,
  learningInsightInputSchema,
} from '../validation/learning-insight.schema';
import { ContentHashService } from './content-hash.service';
import { stableSerialize } from './ai-generation-job.service';
import { ConceptMasteryService } from './concept-mastery.service';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';

const NOT_DELETED = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
export interface LearningSummary {
  input: LearningInsightInput;
  conceptMapping: Record<string, { conceptId: string; documentId: string; topicId: string }>;
  documentIds: string[];
  // Auditable evidence references remain on the server, never in the AI payload.
  evidence: { quizEventIds: string[]; flashcardEventIds: string[]; attemptIds: string[] };
  stateFingerprint: string;
}

@Injectable()
export class LearningSummaryService {
  constructor(
    private readonly prisma: PrismaService,
    private readonly ownership: StudyCoachOwnershipService,
    private readonly mastery: ConceptMasteryService,
    private readonly hashes: ContentHashService,
  ) {}

  async ownedDocuments(user: AuthenticatedUser, query: LearningInsightQueryDto) {
    this.ownership.assertStudent(user);
    if (query.scope === 'STUDENT' && query.documentId) {
      throw new BadRequestException('STUDENT scope does not accept documentId');
    }
    if (query.scope === 'DOCUMENT' && !query.documentId) {
      throw new BadRequestException('DOCUMENT scope requires documentId');
    }
    const documents = await this.prisma.learningMaterial.findMany({
      where: {
        ownerId: user.id,
        ownerRole: UserRole.STUDENT,
        purpose: LearningMaterialPurpose.STUDY_COACH,
        processingStatus: StudyCoachProcessingStatus.COMPLETED,
        ...(query.documentId ? { id: query.documentId } : {}),
        ...NOT_DELETED,
      },
      select: { id: true, originalName: true },
      orderBy: { id: 'asc' },
    });
    if (query.scope === 'DOCUMENT' && !documents.length)
      throw new NotFoundException('Study Coach document not found');
    return documents;
  }

  async build(user: AuthenticatedUser, query: LearningInsightQueryDto): Promise<LearningSummary> {
    await this.ownedDocuments(user, query);
    // Read mastery and its learning events from a consistent MongoDB snapshot.
    return this.prisma.$transaction(
      async (db) => {
        const documents = await db.learningMaterial.findMany({
          where: {
            ownerId: user.id,
            ownerRole: UserRole.STUDENT,
            purpose: LearningMaterialPurpose.STUDY_COACH,
            processingStatus: StudyCoachProcessingStatus.COMPLETED,
            ...(query.documentId ? { id: query.documentId } : {}),
            ...NOT_DELETED,
          },
          select: { id: true, originalName: true },
          orderBy: { id: 'asc' },
        });
        if (query.scope === 'DOCUMENT' && !documents.length)
          throw new NotFoundException('Study Coach document not found');
        const documentIds = documents.map((d) => d.id);
        const maps = await db.knowledgeMap.findMany({
          where: { documentId: { in: documentIds }, status: StudyCoachProcessingStatus.COMPLETED },
          select: { id: true, documentId: true },
        });
        const topics = await db.knowledgeTopic.findMany({
          where: { documentId: { in: documentIds }, knowledgeMapId: { in: maps.map((m) => m.id) } },
          orderBy: { id: 'asc' },
        });
        const validTopics = topics.filter((t) =>
          maps.some((m) => m.id === t.knowledgeMapId && m.documentId === t.documentId),
        );
        const concepts = await db.knowledgeConcept.findMany({
          where: {
            documentId: { in: documentIds },
            topicId: { in: validTopics.map((t) => t.id) },
            status: StudyCoachContentStatus.ACTIVE,
          },
          orderBy: { id: 'asc' },
        });
        const validConcepts = concepts.filter((c) =>
          validTopics.some((t) => t.id === c.topicId && t.documentId === c.documentId),
        );
        const conceptIds = validConcepts.map((c) => c.id);
        const [masteries, quizEvents, flashcardEvents, exams, relations] = await Promise.all([
          db.conceptMastery.findMany({
            where: { studentId: user.id, conceptId: { in: conceptIds } },
          }),
          db.learningEvent.findMany({
            where: {
              studentId: user.id,
              documentId: { in: documentIds },
              eventType: LearningEventType.QUESTION_ANSWERED,
            },
            orderBy: [{ createdAt: 'desc' }, { id: 'desc' }],
            take: INSIGHT_WINDOW,
          }),
          db.learningEvent.findMany({
            where: {
              studentId: user.id,
              documentId: { in: documentIds },
              eventType: LearningEventType.FLASHCARD_REVIEWED,
            },
            orderBy: [{ createdAt: 'desc' }, { id: 'desc' }],
            take: INSIGHT_WINDOW,
          }),
          db.exam.findMany({
            where: {
              ownerStudentId: user.id,
              kind: ExamKind.STUDY_COACH,
              sourceMaterialId: { in: documentIds },
              ...NOT_DELETED,
            },
            select: { id: true, sourceMaterialId: true },
          }),
          db.knowledgeConceptRelation.findMany({
            where: {
              documentId: { in: documentIds },
              fromConceptId: { in: conceptIds },
              toConceptId: { in: conceptIds },
            },
            orderBy: [{ fromConceptId: 'asc' }, { toConceptId: 'asc' }, { type: 'asc' }],
            take: 400,
          }),
        ]);
        const examIds = exams.map((e) => e.id);
        const recentAttempts = await db.examAttempt.findMany({
          where: { studentId: user.id, examId: { in: examIds } },
          orderBy: [{ startedAt: 'desc' }, { id: 'desc' }],
          take: INSIGHT_WINDOW,
        });
        const missingAttemptIds = quizEvents.flatMap((e) =>
          e.attemptId && !recentAttempts.some((a) => a.id === e.attemptId) ? [e.attemptId] : [],
        );
        const evidenceAttempts = missingAttemptIds.length
          ? await db.examAttempt.findMany({
              where: { id: { in: missingAttemptIds }, studentId: user.id, examId: { in: examIds } },
            })
          : [];
        const attempts = [...recentAttempts, ...evidenceAttempts];
        const cards = await db.flashcard.findMany({
          where: {
            id: { in: flashcardEvents.flatMap((e) => (e.flashcardId ? [e.flashcardId] : [])) },
            documentId: { in: documentIds },
            conceptId: { in: conceptIds },
          },
          select: { id: true, conceptId: true, documentId: true },
        });
        const signals: Array<{ correct: boolean; conceptIds: string[]; responseTimeMs: number }> =
          [];
        const used = new Set<string>();
        const acceptedQuizEvents: typeof quizEvents = [];
        for (const event of quizEvents) {
          const metadata = object(event.metadata);
          const attempt = attempts.find(
            (a) => a.id === event.attemptId && a.examId === event.examId,
          );
          const exam = exams.find(
            (e) => e.id === event.examId && e.sourceMaterialId === event.documentId,
          );
          const snapshot = objects(attempt?.questionSnapshot).find(
            (q) => q.questionId === metadata.questionId,
          );
          const answer = objects(attempt?.answers).find(
            (a) => a.questionId === metadata.questionId,
          );
          const ids = strings(snapshot?.conceptIds);
          const key = String(event.attemptId) + ':' + String(metadata.questionId);
          if (
            !attempt ||
            !exam ||
            !snapshot ||
            !answer ||
            used.has(key) ||
            typeof metadata.isCorrect !== 'boolean' ||
            answer.isCorrect !== metadata.isCorrect ||
            !ids.length ||
            ids.some(
              (id) => !validConcepts.some((c) => c.id === id && c.documentId === event.documentId),
            ) ||
            typeof metadata.responseTimeMs !== 'number' ||
            !Number.isFinite(metadata.responseTimeMs) ||
            metadata.responseTimeMs < 0
          )
            continue;
          used.add(key);
          signals.push({
            correct: metadata.isCorrect,
            conceptIds: [...new Set(ids)],
            responseTimeMs: metadata.responseTimeMs,
          });
          acceptedQuizEvents.push(event);
        }
        const acceptedFlashcards = flashcardEvents.filter((event) => {
          const rating = object(event.metadata).rating;
          return (
            cards.some(
              (c) =>
                c.id === event.flashcardId &&
                c.documentId === event.documentId &&
                c.conceptId === event.conceptId,
            ) &&
            typeof rating === 'number' &&
            Number.isInteger(rating) &&
            rating >= 1 &&
            rating <= 4
          );
        });
        const byId = new Map(masteries.map((m) => [m.conceptId, m]));
        const documentRefs = new Map(documentIds.map((id, i) => [id, 'd' + (i + 1)]));
        const topicRefs = new Map(validTopics.map((t, i) => [t.id, 't' + (i + 1)]));
        const ranked = validConcepts
          .map((c) => {
            const stored = byId.get(c.id);
            const view = stored
              ? this.mastery.serialize(c, stored)
              : {
                  masteryScore: 0.5,
                  evidenceCount: 0,
                  correctEvidence: 0,
                  incorrectEvidence: 0,
                  state: classifyMastery(0.5, 0),
                  targetDifficulty: targetDifficulty(classifyMastery(0.5, 0)),
                  masteryAlgorithmVersion: MASTERY_ALGORITHM_VERSION,
                  masteryPolicyVersion: MASTERY_POLICY_VERSION,
                  updatedAt: null,
                };
            return { c, view };
          })
          .sort(
            (a, b) =>
              stateOrder[a.view.state] - stateOrder[b.view.state] ||
              (a.view.updatedAt?.getTime() ?? 0) - (b.view.updatedAt?.getTime() ?? 0) ||
              a.view.masteryScore - b.view.masteryScore ||
              a.c.id.localeCompare(b.c.id),
          );
        const weakCount = ranked.filter(({ view }) => isWeak(view.state)).length;
        if (
          weakCount > INSIGHT_CONCEPT_LIMIT ||
          (query.scope === 'DOCUMENT' && ranked.length > INSIGHT_CONCEPT_LIMIT)
        ) {
          throw new PayloadTooLargeException(
            'Insight scope is too large; request a smaller document scope',
          );
        }
        const selected = ranked.slice(0, INSIGHT_CONCEPT_LIMIT);
        const conceptMapping: LearningSummary['conceptMapping'] = {};
        const inputConcepts: InsightConcept[] = selected.map(({ c, view }, i) => {
          const conceptRef = 'c' + (i + 1);
          conceptMapping[conceptRef] = {
            conceptId: c.id,
            documentId: c.documentId,
            topicId: c.topicId,
          };
          const trend = correctnessTrend(
            signals.filter((s) => s.conceptIds.includes(c.id)).map((s) => s.correct),
          );
          return {
            conceptRef,
            documentRef: documentRefs.get(c.documentId)!,
            topicRef: topicRefs.get(c.topicId)!,
            name: c.name.slice(0, 200),
            masteryScore: view.masteryScore,
            evidenceCount: view.evidenceCount,
            correctEvidence: view.correctEvidence,
            incorrectEvidence: view.incorrectEvidence,
            state: view.state,
            targetDifficulty: view.targetDifficulty as InsightConcept['targetDifficulty'],
            masteryAlgorithmVersion: view.masteryAlgorithmVersion,
            masteryPolicyVersion: view.masteryPolicyVersion,
            updatedAt: view.updatedAt?.toISOString() ?? null,
            ...trend,
          };
        });
        const refFor = new Map(
          Object.entries(conceptMapping).map(([ref, c]) => [c.conceptId, ref]),
        );
        const correctCount = signals.filter((s) => s.correct).length;
        const ratings = acceptedFlashcards.map((e) => object(e.metadata).rating);
        const input = learningInsightInputSchema.parse({
          schemaVersion: INSIGHT_INPUT_VERSION,
          scope: query.scope,
          language: query.language,
          documents: documents
            .filter((d) => inputConcepts.some((c) => c.documentRef === documentRefs.get(d.id)))
            .map((d) => ({
              documentRef: documentRefs.get(d.id),
              title: d.originalName.slice(0, 200),
            })),
          topics: validTopics
            .filter((t) => inputConcepts.some((c) => c.topicRef === topicRefs.get(t.id)))
            .map((t) => ({
              topicRef: topicRefs.get(t.id),
              documentRef: documentRefs.get(t.documentId),
              name: t.name.slice(0, 200),
            })),
          concepts: inputConcepts,
          relations: relations
            .filter(
              (r) =>
                refFor.has(r.fromConceptId) &&
                refFor.has(r.toConceptId) &&
                validConcepts.some(
                  (c) => c.id === r.fromConceptId && c.documentId === r.documentId,
                ) &&
                validConcepts.some((c) => c.id === r.toConceptId && c.documentId === r.documentId),
            )
            .map((r) => ({
              fromConceptRef: refFor.get(r.fromConceptId),
              toConceptRef: refFor.get(r.toConceptId),
              type: r.type,
            })),
          quiz: {
            attemptCount: recentAttempts.length,
            completedAttempts: recentAttempts.filter((a) => a.status === AttemptStatus.SUBMITTED)
              .length,
            questionCount: recentAttempts.reduce(
              (n, a) => n + objects(a.questionSnapshot).length,
              0,
            ),
            score: recentAttempts
              .filter((a) => a.status === AttemptStatus.SUBMITTED)
              .reduce((n, a) => n + (a.score ?? 0), 0),
            answeredCount: signals.length,
            correctCount,
            incorrectCount: signals.length - correctCount,
            accuracy: signals.length ? correctCount / signals.length : null,
            meanResponseTimeMs: signals.length
              ? signals.reduce((n, s) => n + s.responseTimeMs, 0) / signals.length
              : null,
          },
          flashcards: {
            reviewCount: ratings.length,
            againCount: ratings.filter((r) => r === 1).length,
            hardCount: ratings.filter((r) => r === 2).length,
            goodCount: ratings.filter((r) => r === 3).length,
            easyCount: ratings.filter((r) => r === 4).length,
          },
          window: {
            quizEventLimit: INSIGHT_WINDOW,
            flashcardEventLimit: INSIGHT_WINDOW,
            attemptLimit: INSIGHT_WINDOW,
            quizLatestAt: quizEvents[0]?.createdAt.toISOString() ?? null,
            flashcardLatestAt: flashcardEvents[0]?.createdAt.toISOString() ?? null,
            omittedConceptCount: ranked.length - selected.length,
            invalidQuizSignals: quizEvents.length - signals.length,
          },
          candidates: {
            strengths: inputConcepts
              .filter(
                (c) =>
                  c.state === ConceptMasteryState.PROFICIENT ||
                  c.state === ConceptMasteryState.STRONG,
              )
              .slice(0, 5)
              .map((c) => c.conceptRef),
            weakAreas: inputConcepts
              .filter((c) => isWeak(c.state))
              .slice(0, 5)
              .map((c) => c.conceptRef),
            progress: inputConcepts
              .filter((c) => c.trend !== 'INSUFFICIENT_DATA')
              .slice(0, 5)
              .map((c) => c.conceptRef),
            nextActions: inputConcepts.slice(0, 3).map((c, index) => ({
              conceptRef: c.conceptRef,
              actionType: actionForState[c.state],
              priority: index + 1,
            })),
          },
        });
        if (JSON.stringify(input).length > INSIGHT_MAX_INPUT_CHARACTERS)
          throw new PayloadTooLargeException('Insight input exceeds size budget');
        return {
          input,
          conceptMapping,
          documentIds,
          evidence: {
            quizEventIds: acceptedQuizEvents.map((e) => e.id),
            flashcardEventIds: acceptedFlashcards.map((e) => e.id),
            attemptIds: attempts.map((a) => a.id).sort(),
          },
          stateFingerprint: this.hashes.calculate(
            stableSerialize({
              // Includes omitted concepts and event IDs, including equal-timestamp events.
              masteries: masteries
                .sort((a, b) => a.conceptId.localeCompare(b.conceptId))
                .map((m) => ({
                  conceptId: m.conceptId,
                  masteryScore: m.masteryScore,
                  evidenceCount: m.evidenceCount,
                  alpha: m.alpha,
                  beta: m.beta,
                  calculationVersion: m.calculationVersion,
                  policyVersion: m.policyVersion,
                  updatedAt: m.updatedAt.toISOString(),
                })),
              concepts: validConcepts.map((c) => ({
                id: c.id,
                updatedAt: c.updatedAt.toISOString(),
              })),
              documentIds,
              quizEvents: quizEvents.map((e) => e.id),
              flashcardEvents: flashcardEvents.map((e) => e.id),
              attempts: recentAttempts.map((a) => ({
                id: a.id,
                status: a.status,
                updatedAt: a.updatedAt.toISOString(),
              })),
            }),
          ),
        };
      },
      { timeout: 30_000 },
    );
  }
}

const stateOrder: Record<ConceptMasteryState, number> = {
  NEW: 2,
  NEEDS_SUPPORT: 0,
  DEVELOPING: 1,
  PROFICIENT: 3,
  STRONG: 4,
};
const actionForState: Record<
  ConceptMasteryState,
  LearningInsightInput['candidates']['nextActions'][number]['actionType']
> = {
  NEW: 'LEARN',
  NEEDS_SUPPORT: 'PRACTICE',
  DEVELOPING: 'PRACTICE',
  PROFICIENT: 'REVIEW',
  STRONG: 'CHALLENGE',
};
function isWeak(state: ConceptMasteryState) {
  return state === ConceptMasteryState.NEEDS_SUPPORT || state === ConceptMasteryState.DEVELOPING;
}
export function correctnessTrend(
  newestFirst: boolean[],
): Pick<InsightConcept, 'trend' | 'olderAccuracy' | 'recentAccuracy'> {
  // Two disjoint five-answer windows; this is correctness trend, not historical mastery.
  if (newestFirst.length < 10)
    return { trend: 'INSUFFICIENT_DATA', olderAccuracy: null, recentAccuracy: null };
  const recentAccuracy = newestFirst.slice(0, 5).filter(Boolean).length / 5;
  const olderAccuracy = newestFirst.slice(5, 10).filter(Boolean).length / 5;
  const delta = recentAccuracy - olderAccuracy;
  return {
    trend:
      delta >= 0.2 - Number.EPSILON
        ? 'IMPROVING'
        : delta <= -0.2 + Number.EPSILON
          ? 'DECLINING'
          : 'STABLE',
    olderAccuracy,
    recentAccuracy,
  };
}
function object(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};
}
function objects(value: unknown) {
  return Array.isArray(value) ? value.map(object) : [];
}
function strings(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((x): x is string => typeof x === 'string') : [];
}
