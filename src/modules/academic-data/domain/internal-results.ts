export const PURPOSES = [
  'REGULAR',
  'PRACTICE',
  'MOCK_MIDTERM',
  'MOCK_FINAL',
  'LEGACY_REVIEW',
] as const;
export type AssessmentPurposeValue = (typeof PURPOSES)[number];
export const purposeOf = (value?: string | null): AssessmentPurposeValue =>
  PURPOSES.includes(value as AssessmentPurposeValue)
    ? (value as AssessmentPurposeValue)
    : 'LEGACY_REVIEW';

export type PublishedResult = {
  id: string;
  assessmentPurpose?: string | null;
  evaluationStatus: string;
  score: number | null;
  maxScore: number;
  assessment: string | null;
  publishedAt: Date | string | null;
};

export function normalizedPublishedScore(result: PublishedResult): number | null {
  const { score, maxScore } = result;
  return result.publishedAt &&
    result.evaluationStatus === 'GRADED' &&
    score !== null &&
    Number.isFinite(score) &&
    Number.isFinite(maxScore) &&
    maxScore > 0 &&
    score >= 0 &&
    score <= maxScore
    ? (score / maxScore) * 10
    : null;
}

export function summarizePublishedResults(results: PublishedResult[]) {
  return PURPOSES.map((purpose) => {
    // One grade item contributes once, independent of attempts and source visibility.
    const rows = [
      ...new Map(
        results.filter((r) => purposeOf(r.assessmentPurpose) === purpose).map((r) => [r.id, r]),
      ).values(),
    ];
    const scored = rows.flatMap((row) => {
      const score = normalizedPublishedScore(row);
      return score === null ? [] : [score];
    });
    return {
      purpose,
      publishedCount: rows.filter((row) => !!row.publishedAt).length,
      scoredCount: scored.length,
      average: scored.length
        ? Math.round(
            (scored.reduce((sum, score) => sum + score, 0) / scored.length + Number.EPSILON) * 10,
          ) / 10
        : null,
      passCount: rows.filter(
        (r) => r.publishedAt && r.evaluationStatus === 'GRADED' && r.assessment === 'PASS',
      ).length,
      failCount: rows.filter(
        (r) => r.publishedAt && r.evaluationStatus === 'GRADED' && r.assessment === 'FAIL',
      ).length,
    };
  });
}
