import { normalizedPublishedScore, summarizePublishedResults } from './internal-results';
const at = new Date();
const grade = (id: string, score: number | null, purpose = 'REGULAR') => ({
  id,
  score,
  maxScore: 10,
  assessmentPurpose: purpose,
  evaluationStatus: 'GRADED',
  assessment: null,
  publishedAt: at,
});
describe('Internal LMS results', () => {
  it('averages regular assessments only and counts a source once', () => {
    const rows = [
      grade('a', 8),
      grade('b', 7),
      grade('c', 6),
      grade('p', 10, 'PRACTICE'),
      grade('m', 9, 'MOCK_FINAL'),
      grade('a', 8),
    ];
    const regular = summarizePublishedResults(rows)[0];
    expect(regular).toMatchObject({ average: 7, scoredCount: 3, publishedCount: 3 });
  });
  it('keeps zero, excludes unpublished, partial, missing and excused scores', () => {
    const rows = [
      grade('zero', 0),
      { ...grade('draft', 10), publishedAt: null },
      { ...grade('partial', 10), evaluationStatus: 'NOT_GRADED' },
      { ...grade('missing', null), evaluationStatus: 'MISSING' },
      { ...grade('excused', null), evaluationStatus: 'EXCUSED' },
    ];
    expect(summarizePublishedResults(rows)[0]).toMatchObject({ average: 0, scoredCount: 1 });
    expect(summarizePublishedResults([])[0].average).toBeNull();
  });
  it('uses historical scale, rounds only the final mean, rejects invalid values', () => {
    const rows = [
      { ...grade('a', 1), maxScore: 3 },
      { ...grade('b', 1), maxScore: 7 },
    ];
    expect(summarizePublishedResults(rows)[0].average).toBe(2.4);
    expect(normalizedPublishedScore({ ...grade('a', 10), maxScore: 20 })).toBe(5);
    expect(normalizedPublishedScore({ ...grade('a', 10), maxScore: 0 })).toBeNull();
    expect(normalizedPublishedScore(grade('a', 11))).toBeNull();
  });
  it('keeps legacy data and comment assessments separate from numeric averages', () => {
    const rows = [
      { ...grade('old', 10), assessmentPurpose: null },
      { ...grade('comment', null), assessment: 'PASS' },
    ];
    const groups = summarizePublishedResults(rows);
    expect(groups[0]).toMatchObject({ average: null, passCount: 1 });
    expect(groups.find((g) => g.purpose === 'LEGACY_REVIEW')?.average).toBe(10);
  });
});
