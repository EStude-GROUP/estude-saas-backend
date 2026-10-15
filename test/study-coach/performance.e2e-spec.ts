import request, { Response } from 'supertest';
import { authorization, createStagingHarness, StagingHarness } from './staging-harness';
import { describeStaging } from './staging-environment';

interface Measurement {
  label: string;
  concurrency: number;
  requests: number;
  p50Ms: number;
  p95Ms: number;
  p99Ms: number;
  errorRate: number;
  throughputPerSecond: number;
}

function percentile(sorted: number[], quantile: number): number {
  return sorted[Math.max(0, Math.ceil(sorted.length * quantile) - 1)] ?? 0;
}

async function measure(
  label: string,
  concurrency: number,
  operation: () => Promise<Response>,
): Promise<{ responses: Response[]; measurement: Measurement }> {
  const batchStarted = performance.now();
  const samples = await Promise.all(
    Array.from({ length: concurrency }, async () => {
      const started = performance.now();
      const response = await operation();
      return { response, latency: performance.now() - started };
    }),
  );
  const elapsedMs = performance.now() - batchStarted;
  const latencies = samples.map(({ latency }) => latency).sort((left, right) => left - right);
  const errors = samples.filter(({ response }) => response.status < 200 || response.status >= 300);
  const measurement: Measurement = {
    label,
    concurrency,
    requests: samples.length,
    p50Ms: Number(percentile(latencies, 0.5).toFixed(2)),
    p95Ms: Number(percentile(latencies, 0.95).toFixed(2)),
    p99Ms: Number(percentile(latencies, 0.99).toFixed(2)),
    errorRate: Number((errors.length / samples.length).toFixed(4)),
    throughputPerSecond: Number(((samples.length * 1_000) / elapsedMs).toFixed(2)),
  };
  // Safe structured metrics only: no URL query values, tokens, payloads, or response bodies.
  console.info(JSON.stringify({ event: 'study_coach_staging_performance', ...measurement }));
  return { responses: samples.map(({ response }) => response), measurement };
}

describeStaging('Study Coach staging performance smoke', () => {
  let harness: StagingHarness;

  beforeAll(async () => {
    harness = await createStagingHarness();
  });

  afterAll(async () => {
    await harness?.close();
  });

  it('measures read endpoints at concurrency 10, 20, and 50', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    const endpoints = [
      ['materials', '/api/v1/study-coach/materials'],
      ['material_detail', `/api/v1/study-coach/materials/${harness.fixture.materialId}`],
      [
        'knowledge_map',
        `/api/v1/study-coach/materials/${harness.fixture.materialId}/knowledge-map`,
      ],
      ['flashcards', '/api/v1/study-coach/flashcards'],
      ['flashcards_due', '/api/v1/study-coach/flashcards/due?size=10'],
      ['mastery', '/api/v1/study-coach/mastery'],
      ['insights', '/api/v1/study-coach/insights?scope=STUDENT'],
    ] as const;

    for (const concurrency of [10, 20, 50]) {
      for (const [label, path] of endpoints) {
        const result = await measure(label, concurrency, () =>
          request(harness.app.getHttpServer()).get(path).set('Authorization', token),
        );
        expect(result.measurement.errorRate).toBe(0);
      }
    }
  }, 300_000);

  it('measures idempotent quiz mutations at concurrency 10, 20, and 50', async () => {
    const token = authorization.bearer(harness.fixture.studentA);
    for (const concurrency of [10, 20, 50]) {
      const run = `${concurrency}-${Date.now()}`;
      const started = await measure('quiz_start', concurrency, () =>
        request(harness.app.getHttpServer())
          .post(`/api/v1/study-coach/quizzes/${harness.fixture.examId}/start`)
          .set('Authorization', token)
          .send({ clientEventId: `performance-start-${run}` }),
      );
      expect(started.measurement.errorRate).toBe(0);
      const attemptId = started.responses[0].body.data.attemptId as string;

      const answered = await measure('quiz_answer', concurrency, () =>
        request(harness.app.getHttpServer())
          .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/answers`)
          .set('Authorization', token)
          .send({
            questionId: harness.fixture.questionId,
            selectedOptionIndexes: [0],
            clientEventId: `performance-answer-${run}`,
          }),
      );
      expect(answered.measurement.errorRate).toBe(0);

      const submitted = await measure('quiz_submit', concurrency, () =>
        request(harness.app.getHttpServer())
          .post(`/api/v1/study-coach/quizzes/attempts/${attemptId}/submit`)
          .set('Authorization', token)
          .send({ clientEventId: `performance-submit-${run}` }),
      );
      expect(submitted.measurement.errorRate).toBe(0);
    }
  }, 300_000);
});
