import { buildLearningProfile, buildPracticeFeedback } from './learning-profile';

const topic = (correctCount: number, totalQuestions: number) => ({
  topicName: 'Đại số',
  correctCount,
  totalQuestions,
});

describe('learning profile', () => {
  it('does not merge equal topic labels when objective ids differ or history lacks a mapping', () => {
    const [profile] = buildLearningProfile(
      [{ ...topic(1, 2), objectiveId: 'a' }],
      [
        [{ ...topic(0, 20), objectiveId: 'b' }],
        [topic(0, 20)],
        [{ ...topic(2, 2), objectiveId: 'a' }],
      ],
    );
    expect(profile.sampleSize).toBe(4);
    expect(profile.objectiveId).toBe('a');
    const feedback = buildPracticeFeedback(
      [
        { id: 'q1', topicName: 'Đại số', objectiveId: 'a', correctOptionIds: ['a'] },
        { id: 'q2', topicName: 'Đại số', objectiveId: 'b', correctOptionIds: ['b'] },
      ],
      [],
      new Date(),
    );
    expect(feedback).toHaveLength(2);
  });
  it('does not infer mastery or a trend from one correct response', () => {
    const [profile] = buildLearningProfile([topic(1, 1)], []);
    expect(profile).toMatchObject({
      sampleSize: 1,
      masteryEstimate: 75,
      evidenceLevel: 'LIMITED',
      trend: 'INSUFFICIENT_DATA',
      recommendedDifficulty: 'EASY',
    });
  });

  it('identifies repeated errors and a declining trend', () => {
    const [profile] = buildLearningProfile([topic(1, 5)], [[topic(4, 5)], [topic(3, 5)]]);
    expect(profile).toMatchObject({ sampleSize: 15, trend: 'DECLINING', recurringMistakes: 2 });
    expect(profile.recommendation).toContain('giáo viên');
  });

  it('does not mix unrelated subjects and ignores invalid historic counts', () => {
    const [profile] = buildLearningProfile(
      [topic(2, 3)],
      [[{ topicName: 'Hình học', correctCount: 0, totalQuestions: 100 }, topic(8, 3)]],
    );
    expect(profile.sampleSize).toBe(3);
    expect(profile.previousAccuracy).toBeNull();
  });

  it('schedules weak topics sooner and counts unanswered questions as incorrect', () => {
    const questions = [
      { id: 'q1', topicName: 'Đại số', correctOptionIds: ['a'] },
      { id: 'q2', topicName: 'Hình học', correctOptionIds: ['b'] },
    ];
    const feedback = buildPracticeFeedback(
      questions,
      [{ questionId: 'q2', selectedOptionIds: ['b'] }],
      new Date('2026-09-05T00:00:00Z'),
    );
    expect(feedback[0]).toMatchObject({
      accuracy: 0,
      reviewAfterDays: 1,
      reviewAt: '2026-09-06T00:00:00.000Z',
    });
    expect(feedback[1]).toMatchObject({ accuracy: 100, reviewAfterDays: 7 });
  });
});
