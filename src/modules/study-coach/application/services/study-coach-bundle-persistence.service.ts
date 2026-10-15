import { Injectable } from '@nestjs/common';
import {
  ExamKind,
  ExamStatus,
  QuestionOrigin,
  StudyCoachContentStatus,
  StudyCoachProcessingStatus,
  Prisma,
} from '@prisma/client';
import { createHash } from 'node:crypto';
import { normalizeSearchKeyword } from '../../../../common/utils/search-keyword.util';
import { PrismaService } from '../../../../database/prisma.service';
import { StudyCoachContentBundle } from '../validation/study-coach-generation.schema';
import {
  studyCoachJobLeaseMs,
  studyCoachOperationTimeoutMs,
  StudyCoachProcessingError,
} from '../../domain/study-coach-processing';

export interface PersistStudyCoachBundleInput {
  jobId: string;
  leaseToken: string;
  studentId: string;
  documentId: string;
  documentName: string;
  subjectId: string;
  subjectName: string;
  contentHash: string;
  contentVersion: number;
  generationVersion: number;
  provider: string;
  model: string;
  usage: Record<string, number> | null;
  latencyMs: number;
  pageCount: number;
  processingMetrics: Record<string, number>;
  bundle: StudyCoachContentBundle;
}

@Injectable()
export class StudyCoachBundlePersistenceService {
  constructor(private readonly prisma: PrismaService) {}

  async persist(input: PersistStudyCoachBundleInput) {
    for (let attempt = 0; attempt < 3; attempt += 1) {
      try {
        return await this.persistOnce(input);
      } catch (cause) {
        if (
          cause instanceof StudyCoachProcessingError ||
          !isRetryableTransactionError(cause) ||
          attempt === 2
        ) {
          throw cause;
        }
        await new Promise((resolve) => setTimeout(resolve, 25 * 2 ** attempt));
      }
    }
    throw new StudyCoachProcessingError('PERSISTENCE_ERROR', 'Không thể lưu nội dung học tập.');
  }

  private persistOnce(input: PersistStudyCoachBundleInput) {
    const transactionStartedAt = Date.now();
    return this.prisma.$transaction(
      async (transaction) => {
        const fence = await transaction.aiGenerationJob.updateMany({
          where: {
            id: input.jobId,
            status: StudyCoachProcessingStatus.PROCESSING,
            leaseToken: input.leaseToken,
            leaseUntil: { gt: new Date() },
          },
          data: { leaseUntil: new Date(Date.now() + studyCoachJobLeaseMs()) },
        });
        if (fence.count !== 1) {
          throw new StudyCoachProcessingError('STALE_LEASE', 'Worker không còn sở hữu lease.');
        }
        const mapId = deterministicObjectId(input.jobId, 'map');
        const topicIds = new Map(
          input.bundle.topics.map((topic) => [
            topic.stableKey,
            deterministicObjectId(input.jobId, `topic:${topic.stableKey}`),
          ]),
        );
        const conceptIds = new Map(
          input.bundle.concepts.map((concept) => [
            concept.stableKey,
            deterministicObjectId(input.jobId, `concept:${concept.stableKey}`),
          ]),
        );
        const questionIds = input.bundle.questions.map((_, index) =>
          deterministicObjectId(input.jobId, `question:${index}`),
        );

        await transaction.knowledgeMap.create({
          data: {
            id: mapId,
            documentId: input.documentId,
            version: input.generationVersion,
            title: input.bundle.knowledgeMap.title,
            summary: input.bundle.knowledgeMap.summary,
            contentHash: input.contentHash,
            status: StudyCoachProcessingStatus.PROCESSING,
            generationJobId: input.jobId,
          },
        });
        await transaction.knowledgeTopic.createMany({
          data: input.bundle.topics.map((topic) => ({
            id: topicIds.get(topic.stableKey)!,
            knowledgeMapId: mapId,
            documentId: input.documentId,
            generationJobId: input.jobId,
            version: input.generationVersion,
            stableKey: topic.stableKey,
            parentTopicId: topic.parentTopicStableKey
              ? topicIds.get(topic.parentTopicStableKey)
              : null,
            name: topic.title,
            summary: topic.description,
            order: topic.order,
            sourceReferences: this.references(input.documentId, topic.sourceReferences),
          })),
        });
        await transaction.knowledgeConcept.createMany({
          data: input.bundle.concepts.map((concept) => ({
            id: conceptIds.get(concept.stableKey)!,
            topicId: topicIds.get(concept.topicStableKey)!,
            documentId: input.documentId,
            generationJobId: input.jobId,
            stableKey: concept.stableKey,
            name: concept.title,
            definition: concept.explanation,
            importance: concept.importance,
            sourceReferences: this.references(input.documentId, concept.sourceReferences),
            version: input.generationVersion,
            status: StudyCoachContentStatus.ACTIVE,
          })),
        });
        if (input.bundle.relations.length) {
          await transaction.knowledgeConceptRelation.createMany({
            data: input.bundle.relations.map((relation, index) => ({
              id: deterministicObjectId(input.jobId, `relation:${index}`),
              documentId: input.documentId,
              generationJobId: input.jobId,
              generationVersion: input.generationVersion,
              fromConceptId: conceptIds.get(relation.fromConceptStableKey)!,
              toConceptId: conceptIds.get(relation.toConceptStableKey)!,
              type: relation.type,
              sourceReferences: this.references(input.documentId, relation.sourceReferences),
            })),
          });
        }
        await transaction.flashcard.createMany({
          data: input.bundle.flashcards.map((flashcard, index) => ({
            id: deterministicObjectId(input.jobId, `flashcard:${index}`),
            documentId: input.documentId,
            conceptId: conceptIds.get(flashcard.conceptStableKey)!,
            generationJobId: input.jobId,
            front: flashcard.front,
            back: flashcard.back,
            difficulty: flashcard.difficulty,
            sourceReferences: this.references(input.documentId, flashcard.sourceReferences),
            generationVersion: input.generationVersion,
            status: StudyCoachContentStatus.ACTIVE,
          })),
        });

        await transaction.question.createMany({
          data: input.bundle.questions.map((question, index) => {
            const concepts = question.conceptStableKeys.map((key) => conceptIds.get(key)!);
            const primaryConcept = input.bundle.concepts.find(
              (concept) => concept.stableKey === question.conceptStableKeys[0],
            )!;
            const primaryTopic = input.bundle.topics.find(
              (topic) => topic.stableKey === primaryConcept.topicStableKey,
            )!;
            const options = question.options.map((text, optionIndex) => ({
              id: `option-${optionIndex + 1}`,
              label: String.fromCharCode(65 + optionIndex),
              text,
            }));
            return {
              id: questionIds[index],
              teacherId: null,
              ownerStudentId: input.studentId,
              origin: QuestionOrigin.STUDY_COACH_AI,
              subjectId: input.subjectId,
              subjectName: input.subjectName,
              topicId: topicIds.get(primaryConcept.topicStableKey),
              topicName: primaryTopic.title,
              content: question.stem,
              type: question.type,
              difficulty: question.difficulty,
              options,
              correctOptionIds: question.correctOptionIndexes.map(
                (optionIndex) => options[optionIndex].id,
              ),
              defaultPoints: 1,
              explanation: question.explanation,
              disabled: false,
              keyword: normalizeSearchKeyword(question.stem, primaryTopic.title),
              generatedByAi: true,
              sourceMaterialId: input.documentId,
              source: this.references(input.documentId, question.sourceReferences)[0],
              sourceReferences: this.references(input.documentId, question.sourceReferences),
              conceptIds: concepts,
              misconceptionTag: question.misconceptionTag,
              generationVersion: input.generationVersion,
              generationJobId: input.jobId,
            };
          }),
        });

        const exam = await transaction.exam.create({
          data: {
            id: deterministicObjectId(input.jobId, 'exam'),
            kind: ExamKind.STUDY_COACH,
            teacherId: null,
            ownerStudentId: input.studentId,
            sourceMaterialId: input.documentId,
            title: input.bundle.knowledgeMap.title,
            subjectId: input.subjectId,
            subjectName: input.subjectName,
            classId: null,
            className: null,
            topicName: input.bundle.topics[0]?.title ?? '',
            description: input.bundle.knowledgeMap.summary,
            status: ExamStatus.DRAFT,
            published: false,
            questions: questionIds.map((questionId, order) => ({
              questionId,
              points: 1,
              order,
            })),
            questionBankSize: questionIds.length,
            generationVersion: input.generationVersion,
            totalPoints: questionIds.length,
            settings: {
              questionSelection: 'ALL_AVAILABLE_UP_TO_30',
              theoreticalOnly: true,
            },
            requiresAccessCode: false,
            deletedAt: null,
          },
        });

        await transaction.knowledgeMap.update({
          where: { id: mapId },
          data: { status: StudyCoachProcessingStatus.COMPLETED },
        });
        const completion = await transaction.aiGenerationJob.updateMany({
          where: {
            id: input.jobId,
            status: StudyCoachProcessingStatus.PROCESSING,
            leaseToken: input.leaseToken,
          },
          data: {
            status: StudyCoachProcessingStatus.COMPLETED,
            provider: input.provider,
            model: input.model,
            usage: input.usage ?? undefined,
            latencyMs: input.latencyMs,
            processingMetrics: {
              ...input.processingMetrics,
              transactionMs: Date.now() - transactionStartedAt,
              totalMs:
                (input.processingMetrics['totalMs'] ?? 0) + (Date.now() - transactionStartedAt),
            },
            completedAt: new Date(),
            leaseUntil: null,
            leaseOwner: null,
            leaseToken: null,
            heartbeatAt: null,
            retryable: false,
            errorCode: null,
          },
        });
        if (completion.count !== 1) {
          throw new StudyCoachProcessingError('STALE_LEASE', 'Worker không còn sở hữu lease.');
        }
        await transaction.learningMaterial.update({
          where: { id: input.documentId },
          data: {
            contentHash: input.contentHash,
            contentVersion: input.contentVersion,
            pageCount: input.pageCount,
            processingStatus: StudyCoachProcessingStatus.COMPLETED,
            processingErrorCode: null,
            processedAt: new Date(),
          },
        });
        return {
          jobId: input.jobId,
          documentId: input.documentId,
          contentVersion: input.contentVersion,
          generationVersion: input.generationVersion,
          knowledgeMapId: mapId,
          examId: exam.id,
          counts: {
            topics: input.bundle.topics.length,
            concepts: input.bundle.concepts.length,
            relations: input.bundle.relations.length,
            flashcards: input.bundle.flashcards.length,
            questions: input.bundle.questions.length,
          },
        };
      },
      { timeout: studyCoachOperationTimeoutMs('TRANSACTION') },
    );
  }

  private references(
    documentId: string,
    references: StudyCoachContentBundle['concepts'][number]['sourceReferences'],
  ) {
    return references.map((reference) => ({
      documentId,
      pageNumber: reference.pageNumber,
      chunkIndex: reference.chunkIndex,
      section: reference.section,
      sourceText: reference.excerpt,
    }));
  }
}

function isRetryableTransactionError(cause: unknown): boolean {
  if (cause instanceof Prisma.PrismaClientKnownRequestError) {
    return cause.code === 'P2034';
  }
  const message = cause instanceof Error ? cause.message : '';
  return /WriteConflict|TransientTransactionError|UnknownTransactionCommitResult/i.test(message);
}

function deterministicObjectId(jobId: string, scope: string): string {
  return createHash('sha256').update(`${jobId}:${scope}`).digest('hex').slice(0, 24);
}
