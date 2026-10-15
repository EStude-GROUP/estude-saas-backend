import { Injectable, Logger, NotFoundException, ServiceUnavailableException } from '@nestjs/common';
import { ConfigService } from '@nestjs/config';
import { Prisma, StudyAnalysisScopeType, StudyCoachProcessingStatus } from '@prisma/client';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { PrismaService } from '../../../../database/prisma.service';
import { GeminiLearningInsightService } from '../../infrastructure/gemini-learning-insight.service';
import { LearningInsightQueryDto } from '../dto/learning-insight.dto';
import {
  fallbackInsight,
  INSIGHT_ANALYSIS_VERSION,
  INSIGHT_OUTPUT_VERSION,
  INSIGHT_PROFILE,
  INSIGHT_PROMPT_VERSION,
  InvalidLearningInsightError,
  LearningInsightOutput,
  learningInsightInputSchema,
  validateLearningInsight,
} from '../validation/learning-insight.schema';
import { stableSerialize } from './ai-generation-job.service';
import { ContentHashService } from './content-hash.service';
import { LearningSummary, LearningSummaryService } from './learning-summary.service';

type Analysis = Prisma.StudyAnalysisGetPayload<object>;
interface StoredInsight {
  summary: LearningSummary;
  insight: LearningInsightOutput;
  source: 'AI' | 'FALLBACK' | 'INSUFFICIENT_DATA';
}

@Injectable()
export class LearningInsightService {
  private readonly logger = new Logger(LearningInsightService.name);
  constructor(
    private readonly prisma: PrismaService,
    private readonly summaries: LearningSummaryService,
    private readonly generator: GeminiLearningInsightService,
    private readonly hashes: ContentHashService,
    private readonly config: ConfigService,
  ) {}

  private inputHash(summary: LearningSummary) {
    return this.hashes.calculate(
      stableSerialize({
        ...summary,
        analysisVersion: INSIGHT_ANALYSIS_VERSION,
        promptVersion: INSIGHT_PROMPT_VERSION,
        schemaVersion: INSIGHT_OUTPUT_VERSION,
        profile: INSIGHT_PROFILE,
        ...this.generator.getProfile(),
      }),
    );
  }

  async generate(user: AuthenticatedUser, query: LearningInsightQueryDto) {
    if (this.config.get<boolean>('STUDY_COACH_INSIGHTS_ENABLED', false) !== true) {
      throw new ServiceUnavailableException({
        code: 'INSIGHTS_DISABLED',
        message: 'Learning insight generation is not enabled',
      });
    }
    const summary = await this.summaries.build(user, query);
    const inputHash = this.inputHash(summary);
    const id = this.hashes
      .calculate(stableSerialize({ studentId: user.id, inputHash }))
      .slice(0, 24);
    const existing = await this.prisma.studyAnalysis.findUnique({ where: { id } });
    if (existing) return this.existing(existing, user, query, inputHash);
    const profile = this.generator.getProfile();
    const insufficient =
      summary.input.quiz.answeredCount === 0 &&
      summary.input.flashcards.reviewCount === 0 &&
      summary.input.concepts.every((c) => c.evidenceCount === 0);
    const report: StoredInsight = {
      summary,
      insight: fallbackInsight(summary.input),
      source: insufficient ? 'INSUFFICIENT_DATA' : 'FALLBACK',
    };
    let reserved: Analysis;
    try {
      // The unique _id is the cross-process claim. Only its creator may call Gemini.
      // No lease stealing: an ambiguous provider outcome must never trigger a second charge.
      reserved = await this.prisma.studyAnalysis.create({
        data: {
          id,
          studentId: user.id,
          scopeType: query.scope,
          documentId: query.documentId ?? null,
          inputHash,
          analyticsVersion: INSIGHT_ANALYSIS_VERSION,
          promptVersion: INSIGHT_PROMPT_VERSION,
          schemaVersion: INSIGHT_OUTPUT_VERSION,
          language: query.language,
          provider: profile.provider,
          model: profile.model,
          insightStatus: insufficient
            ? StudyCoachProcessingStatus.COMPLETED
            : StudyCoachProcessingStatus.PROCESSING,
          report: report as unknown as Prisma.InputJsonValue,
        },
      });
    } catch (cause) {
      if (!(cause instanceof Prisma.PrismaClientKnownRequestError) || cause.code !== 'P2002')
        throw cause;
      const winner = await this.prisma.studyAnalysis.findUniqueOrThrow({ where: { id } });
      return this.existing(winner, user, query, inputHash);
    }
    if (insufficient) return this.serialize(reserved, true);
    let result: Awaited<ReturnType<GeminiLearningInsightService['generate']>> | undefined;
    let errorCode: string | null = null;
    let retryable = false;
    const started = Date.now();
    try {
      result = await this.generator.generate(summary.input);
      report.insight = validateLearningInsight(result.data, summary.input);
      report.source = 'AI';
    } catch (cause) {
      const failure = classifyInsightFailure(cause);
      errorCode = failure.errorCode;
      retryable = failure.retryable;
    }
    // Persistence errors propagate; retries find the reservation and never call AI again.
    const analysis = await this.prisma.studyAnalysis.update({
      where: { id },
      data: {
        report: report as unknown as Prisma.InputJsonValue,
        insightStatus: errorCode
          ? StudyCoachProcessingStatus.FAILED
          : StudyCoachProcessingStatus.COMPLETED,
        errorCode,
        retryable,
        latencyMs: result?.latencyMs ?? Date.now() - started,
        usage: result?.usage ? (result.usage as Prisma.InputJsonValue) : null,
      },
    });
    this.logger.log(
      'insight=' +
        id +
        ' scope=' +
        query.scope +
        ' hash=' +
        inputHash.slice(0, 12) +
        ' status=' +
        analysis.insightStatus +
        ' latencyMs=' +
        analysis.latencyMs,
    );
    return this.serialize(analysis, true);
  }

  async list(user: AuthenticatedUser, query: LearningInsightQueryDto) {
    const summary = await this.summaries.build(user, query);
    const inputHash = this.inputHash(summary);
    const records = await this.prisma.studyAnalysis.findMany({
      where: {
        studentId: user.id,
        scopeType: query.scope,
        language: query.language,
        ...(query.scope === 'DOCUMENT' ? { documentId: query.documentId } : {}),
      },
      orderBy: [{ generatedAt: 'desc' }, { id: 'desc' }],
      take: 20,
    });
    const items = records
      .filter((a) => this.canRead(a, summary.documentIds))
      .map((a) => this.serialize(a, a.inputHash === inputHash));
    return { items, total: items.length };
  }

  async getOne(user: AuthenticatedUser, id: string) {
    const documents = await this.summaries.ownedDocuments(user, new LearningInsightQueryDto());
    const analysis = await this.prisma.studyAnalysis.findFirst({
      where: {
        id,
        studentId: user.id,
        scopeType: { in: [StudyAnalysisScopeType.DOCUMENT, StudyAnalysisScopeType.STUDENT] },
      },
    });
    if (
      !analysis ||
      !this.canRead(
        analysis,
        documents.map((d) => d.id),
      )
    )
      throw new NotFoundException('Study Coach insight not found');
    const query = Object.assign(new LearningInsightQueryDto(), {
      scope: analysis.scopeType,
      documentId: analysis.documentId ?? undefined,
      language: analysis.language,
    });
    const current = await this.summaries.build(user, query);
    return this.serialize(analysis, analysis.inputHash === this.inputHash(current));
  }

  private existing(
    analysis: Analysis,
    user: AuthenticatedUser,
    query: LearningInsightQueryDto,
    hash: string,
  ) {
    if (
      analysis.studentId !== user.id ||
      analysis.inputHash !== hash ||
      analysis.scopeType !== query.scope ||
      analysis.documentId !== (query.documentId ?? null)
    ) {
      throw new ServiceUnavailableException('Insight identity conflict');
    }
    return this.serialize(analysis, true);
  }

  private canRead(analysis: Analysis, ownedIds: string[]) {
    const report = analysis.report as unknown as StoredInsight;
    return (
      Array.isArray(report?.summary?.documentIds) &&
      report.summary.documentIds.every((id) => ownedIds.includes(id))
    );
  }

  private serialize(analysis: Analysis, isFresh: boolean) {
    const report = analysis.report as unknown as StoredInsight;
    const input = learningInsightInputSchema.parse(report.summary.input);
    const insight = validateLearningInsight(report.insight, input);
    const concept = (ref: string) => {
      const mapping = report.summary.conceptMapping[ref];
      const facts = input.concepts.find((c) => c.conceptRef === ref);
      if (!mapping || !facts) throw new ServiceUnavailableException('Invalid stored insight');
      return {
        conceptId: mapping.conceptId,
        documentId: mapping.documentId,
        topicId: mapping.topicId,
        conceptName: facts.name,
        masteryScore: facts.masteryScore,
        evidenceCount: facts.evidenceCount,
        correctEvidence: facts.correctEvidence,
        incorrectEvidence: facts.incorrectEvidence,
        state: facts.state,
        targetDifficulty: facts.targetDifficulty,
        masteryAlgorithmVersion: facts.masteryAlgorithmVersion,
        masteryPolicyVersion: facts.masteryPolicyVersion,
      };
    };
    const stalled =
      analysis.insightStatus === StudyCoachProcessingStatus.PROCESSING &&
      Date.now() - analysis.generatedAt.getTime() > 120_000;
    return {
      id: analysis.id,
      scope: analysis.scopeType,
      documentId: analysis.documentId,
      language: analysis.language,
      status: stalled ? 'FAILED' : analysis.insightStatus,
      source: report.source,
      isFresh,
      generatedAt: analysis.generatedAt,
      errorCode: stalled ? 'GENERATION_OUTCOME_UNKNOWN' : analysis.errorCode,
      providerFailureRetryable: analysis.retryable ?? false,
      canRegenerateSameInput: false,
      summary: insight.summary,
      strengths: insight.strengths.map((x) => ({ ...concept(x.conceptRef), reason: x.reason })),
      weakAreas: insight.weakAreas.map((x) => ({ ...concept(x.conceptRef), reason: x.reason })),
      progress: insight.progress.map((x) => ({
        ...concept(x.conceptRef),
        direction: x.direction,
        reason: x.reason,
      })),
      nextActions: insight.nextActions.map((x, i) => ({
        ...concept(x.conceptRef),
        actionType: x.actionType,
        reason: x.reason,
        priority: input.candidates.nextActions[i].priority,
      })),
      mastery: input.concepts.map((c) => concept(c.conceptRef)),
      quiz: input.quiz,
      flashcards: input.flashcards,
      window: input.window,
    };
  }
}

export function classifyInsightFailure(cause: unknown) {
  if (cause instanceof InvalidLearningInsightError || cause instanceof SyntaxError) {
    return { errorCode: 'INVALID_AI_OUTPUT', retryable: false };
  }
  const message = cause instanceof Error ? cause.message.toLowerCase() : '';
  if (/timeout|deadline|abort/.test(message)) return { errorCode: 'AI_TIMEOUT', retryable: true };
  if (/429|rate.limit/.test(message)) return { errorCode: 'AI_RATE_LIMIT', retryable: true };
  if (/400|401|403|api.key|configuration/.test(message))
    return { errorCode: 'AI_CONFIGURATION_ERROR', retryable: false };
  return { errorCode: 'TEMPORARY_PROVIDER_ERROR', retryable: true };
}
