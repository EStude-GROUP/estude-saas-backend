import { Prisma, StudyCoachProcessingStatus } from '@prisma/client';
import { ConfigService } from '@nestjs/config';
import { PrismaService } from '../../../../database/prisma.service';
import { GeminiLearningInsightService } from '../../infrastructure/gemini-learning-insight.service';
import {
  insightDocumentId,
  insightOutputFixture,
  insightStudent,
  insightSummaryFixture,
} from '../../learning-insight-test.fixture';
import { LearningInsightQueryDto } from '../dto/learning-insight.dto';
import { ContentHashService } from './content-hash.service';
import { classifyInsightFailure, LearningInsightService } from './learning-insight.service';
import { LearningSummaryService } from './learning-summary.service';
import { fallbackInsight } from '../validation/learning-insight.schema';
import { ConceptMasteryState } from '../../domain/study-coach-mastery';

function setup(enabled = true) {
  const summary = insightSummaryFixture();
  const query = Object.assign(new LearningInsightQueryDto(), {
    scope: 'DOCUMENT',
    documentId: insightDocumentId,
  });
  const records = new Map<string, Prisma.StudyAnalysisGetPayload<object>>();
  const clone = (value: unknown) => JSON.parse(JSON.stringify(value)) as Prisma.JsonValue;
  const persistence = {
    findUnique: jest.fn(({ where }: { where: { id: string } }) =>
      Promise.resolve(records.get(where.id) ?? null),
    ),
    findUniqueOrThrow: jest.fn(({ where }: { where: { id: string } }) =>
      Promise.resolve(records.get(where.id)!),
    ),
    findFirst: jest.fn(({ where }: { where: { id: string; studentId: string } }) => {
      const record = records.get(where.id);
      return Promise.resolve(record?.studentId === where.studentId ? record : null);
    }),
    findMany: jest.fn().mockImplementation(() => Promise.resolve([...records.values()])),
    create: jest.fn(({ data }: { data: Prisma.StudyAnalysisUncheckedCreateInput }) => {
      if (!data.id) throw new Error('missing deterministic ID');
      if (records.has(data.id))
        throw new Prisma.PrismaClientKnownRequestError('duplicate', {
          code: 'P2002',
          clientVersion: 'test',
        });
      const record = {
        attemptId: null,
        examId: null,
        classId: null,
        subjectId: null,
        usage: null,
        latencyMs: null,
        errorCode: null,
        retryable: false,
        generatedAt: new Date(),
        updatedAt: new Date(),
        ...data,
        report: clone(data.report),
      } as Prisma.StudyAnalysisGetPayload<object>;
      records.set(data.id, record);
      return Promise.resolve(record);
    }),
    update: jest.fn(
      ({
        where,
        data,
      }: {
        where: { id: string };
        data: Prisma.StudyAnalysisUncheckedUpdateInput;
      }) => {
        const record = {
          ...records.get(where.id),
          ...data,
          report: clone(data.report),
          updatedAt: new Date(),
        } as Prisma.StudyAnalysisGetPayload<object>;
        records.set(where.id, record);
        return Promise.resolve(record);
      },
    ),
  };
  const summaries = {
    build: jest.fn().mockImplementation(() => Promise.resolve(summary)),
    ownedDocuments: jest
      .fn()
      .mockResolvedValue([{ id: insightDocumentId, originalName: 'Biology' }]),
  };
  const generator = {
    getProfile: jest.fn().mockReturnValue({ provider: 'gemini', model: 'test' }),
    generate: jest.fn().mockResolvedValue({
      data: insightOutputFixture(),
      provider: 'gemini',
      model: 'test',
      usage: { totalTokenCount: 100 },
      latencyMs: 5,
    }),
  };
  const service = new LearningInsightService(
    { studyAnalysis: persistence } as unknown as PrismaService,
    summaries as unknown as LearningSummaryService,
    generator as unknown as GeminiLearningInsightService,
    new ContentHashService(),
    { get: () => enabled } as unknown as ConfigService,
  );
  return { summary, query, records, persistence, summaries, generator, service };
}

describe('LearningInsightService persistence, caching and isolation', () => {
  it('blocks generation until the rollout flag is enabled without reading or writing learning data', async () => {
    const s = setup(false);
    await expect(s.service.generate(insightStudent, s.query)).rejects.toMatchObject({
      response: { code: 'INSIGHTS_DISABLED' },
    });
    expect(s.summaries.build).not.toHaveBeenCalled();
    expect(s.persistence.create).not.toHaveBeenCalled();
    expect(s.generator.generate).not.toHaveBeenCalled();
  });
  it('persists one interpretation and avoids a second Gemini call for identical input', async () => {
    const s = setup();
    const first = await s.service.generate(insightStudent, s.query);
    const second = await s.service.generate(insightStudent, s.query);
    expect(second.id).toBe(first.id);
    expect(s.generator.generate).toHaveBeenCalledTimes(1);
    expect(s.records.size).toBe(1);
    expect(first).toMatchObject({ status: 'COMPLETED', source: 'AI', isFresh: true });
    expect(s.records.get(first.id)?.inputHash).toMatch(/^[a-f0-9]{64}$/);
    expect(s.records.get(first.id)).toMatchObject({
      schemaVersion: 'LEARNING_INSIGHT_OUTPUT_V1',
      promptVersion: 'LEARNING_INSIGHT_PROMPT_V2_VI_NATURAL',
      analyticsVersion: 1,
    });
    for (const secret of [
      'report',
      'inputHash',
      'provider',
      'model',
      'usage',
      'questionSnapshot',
      'studentId',
    ])
      expect(first).not.toHaveProperty(secret);
  });
  it('claims a unique persisted analysis before calling AI across concurrent requests', async () => {
    const s = setup();
    const [a, b] = await Promise.all([
      s.service.generate(insightStudent, s.query),
      s.service.generate(insightStudent, s.query),
    ]);
    expect(a.id).toBe(b.id);
    expect(s.generator.generate).toHaveBeenCalledTimes(1);
    expect(s.records.size).toBe(1);
  });
  it.each(['mastery', 'event', 'language', 'profile'])(
    'generates new analysis when %s changes',
    async (change) => {
      const s = setup();
      const first = await s.service.generate(insightStudent, s.query);
      if (change === 'mastery') s.summary.input.concepts[0].masteryScore = 0.45;
      if (change === 'event') s.summary.evidence.quizEventIds.push('new-event-same-timestamp');
      if (change === 'language') {
        s.query.language = 'en';
        s.summary.input.language = 'en';
      }
      if (change === 'profile')
        s.generator.getProfile.mockReturnValue({ provider: 'gemini', model: 'other-model' });
      const next = await s.service.generate(insightStudent, s.query);
      expect(next.id).not.toBe(first.id);
      expect(s.generator.generate).toHaveBeenCalledTimes(2);
      expect(
        (await s.service.list(insightStudent, s.query)).items.find((a) => a.id === first.id)
          ?.isFresh,
      ).toBe(false);
    },
  );
  it.each([new Error('timeout'), new SyntaxError('malformed JSON')])(
    'returns safe cached fallback on AI failure without writing learning data',
    async (failure) => {
      const s = setup();
      const original = JSON.stringify(s.summary);
      s.generator.generate.mockRejectedValue(failure);
      const result = await s.service.generate(insightStudent, s.query);
      expect(result).toMatchObject({
        status: 'FAILED',
        source: 'FALLBACK',
        canRegenerateSameInput: false,
      });
      expect(result.nextActions[0]).toMatchObject({ actionType: 'PRACTICE', priority: 1 });
      expect(JSON.stringify(s.summary)).toBe(original);
      await s.service.generate(insightStudent, s.query);
      expect(s.generator.generate).toHaveBeenCalledTimes(1);
    },
  );
  it('rejects semantic hallucinations permanently and persists provider usage', async () => {
    const s = setup();
    s.generator.generate.mockResolvedValue({
      data: { ...insightOutputFixture(), summary: 'You answered 200 questions correctly.' },
      provider: 'gemini',
      model: 'test',
      usage: { totalTokenCount: 100 },
      latencyMs: 5,
    });
    const result = await s.service.generate(insightStudent, s.query);
    expect(result).toMatchObject({
      errorCode: 'INVALID_AI_OUTPUT',
      providerFailureRetryable: false,
      source: 'FALLBACK',
    });
    expect(s.records.get(result.id)?.usage).toEqual({ totalTokenCount: 100 });
  });
  it('returns an insufficient-data result without AI for a new learner', async () => {
    const s = setup();
    const c = s.summary.input.concepts[0];
    Object.assign(c, {
      evidenceCount: 0,
      masteryScore: 0.5,
      correctEvidence: 0,
      incorrectEvidence: 0,
      state: ConceptMasteryState.NEW,
    });
    s.summary.input.quiz.answeredCount = 0;
    s.summary.input.flashcards.reviewCount = 0;
    s.summary.input.candidates.weakAreas = [];
    s.summary.input.candidates.nextActions[0].actionType = 'LEARN';
    const result = await s.service.generate(insightStudent, s.query);
    expect(result).toMatchObject({ source: 'INSUFFICIENT_DATA', weakAreas: [] });
    expect(s.generator.generate).not.toHaveBeenCalled();
  });
  it('leaves an ambiguous reservation after persistence failure and never re-calls Gemini', async () => {
    const s = setup();
    s.persistence.update.mockRejectedValueOnce(new Error('database unavailable'));
    await expect(s.service.generate(insightStudent, s.query)).rejects.toThrow(
      'database unavailable',
    );
    const reserved = [...s.records.values()][0];
    reserved.generatedAt = new Date(Date.now() - 180_000);
    const result = await s.service.generate(insightStudent, s.query);
    expect(result).toMatchObject({ status: 'FAILED', errorCode: 'GENERATION_OUTCOME_UNKNOWN' });
    expect(s.generator.generate).toHaveBeenCalledTimes(1);
    expect(reserved.insightStatus).toBe(StudyCoachProcessingStatus.PROCESSING);
  });
  it('rejects cross-student detail and hides analyses referencing deleted documents', async () => {
    const s = setup();
    const result = await s.service.generate(insightStudent, s.query);
    await expect(
      s.service.getOne({ ...insightStudent, id: 'other-student' }, result.id),
    ).rejects.toMatchObject({ status: 404 });
    s.summaries.ownedDocuments.mockResolvedValue([]);
    await expect(s.service.getOne(insightStudent, result.id)).rejects.toMatchObject({
      status: 404,
    });
    s.summary.documentIds = [];
    expect((await s.service.list(insightStudent, s.query)).items).toEqual([]);
  });
  it('does not invent weaknesses when all concepts are strong', async () => {
    const s = setup();
    s.summary.input.concepts[0].state = ConceptMasteryState.STRONG;
    s.summary.input.candidates.weakAreas = [];
    s.summary.input.candidates.strengths = ['c1'];
    s.summary.input.candidates.nextActions[0].actionType = 'CHALLENGE';
    s.generator.generate.mockResolvedValue({
      data: fallbackInsight(s.summary.input),
      provider: 'gemini',
      model: 'test',
      usage: { totalTokenCount: 100 },
      latencyMs: 5,
    });
    const result = await s.service.generate(insightStudent, s.query);
    expect(result.weakAreas).toEqual([]);
    expect(result.nextActions[0].actionType).toBe('CHALLENGE');
  });
  it('classifies permanent and transient provider errors', () => {
    expect(classifyInsightFailure(new Error('429 rate limit'))).toMatchObject({ retryable: true });
    expect(classifyInsightFailure(new Error('401 bad API key'))).toMatchObject({
      retryable: false,
    });
  });
});
