import { QuestionType } from '@prisma/client';
import {
  applyConfirmedTopics,
  remapPracticeQuestions,
  remapTopicPerformance,
} from './study-topic-mapping';
import { objectiveIdentity, summarizeEvidence } from './learning-evidence';

const scope = { classId: 'class', subjectId: 'subject' };
const topicId = '507f1f77bcf86cd799439011';
const questions = Array.from({ length: 5 }, (_, index) => ({
  questionId: `question-${index}`,
  topicId: '',
  topicName: '',
  objectiveId: objectiveIdentity(scope, { questionId: `question-${index}` }).id,
  content: `Question ${index}`,
  explanation: '',
  type: QuestionType.SINGLE_CHOICE,
  difficulty: 'EASY',
  points: 2,
  order: index,
  options: [
    { id: 'a', label: 'A', text: 'Correct' },
    { id: 'b', label: 'B', text: 'Wrong' },
  ],
  correctOptionIds: ['a'],
}));
const answers = questions.map((question, index) => ({
  questionId: question.questionId,
  selectedOptionIds: [index === 0 ? 'a' : 'b'],
}));
const report = {
  topicSuggestions: questions.map((question) => ({
    questionId: question.questionId,
    topicName: 'Trật tự thế giới',
  })),
  topicPerformance: questions.map((question, index) => ({
    objectiveId: question.objectiveId,
    topicName: 'Kiến thức tổng hợp',
    totalQuestions: 1,
    correctCount: index === 0 ? 1 : 0,
    missedCount: index === 0 ? 0 : 1,
    pointsEarned: index === 0 ? 2 : 0,
    pointsPossible: 2,
  })),
};
const reviews = questions.map((question) => ({
  targetKey: `TOPIC:${question.questionId}`,
  decision: 'CONFIRMED',
  originalText: 'Trật tự thế giới',
  effectiveText: JSON.stringify({ topicId, topicName: 'Trật tự thế giới' }),
}));

describe('confirmed study topic mapping', () => {
  it('groups five untagged questions without changing the 1/5 score or source snapshot', () => {
    const original = JSON.stringify(questions);
    const mapped = applyConfirmedTopics(questions, scope, report, reviews);
    expect(new Set(mapped.map((question) => question.objectiveId)).size).toBe(1);
    expect(summarizeEvidence(mapped, answers)).toMatchObject({
      totalQuestions: 5,
      correctCount: 1,
      accuracy: 20,
      pointsEarned: 2,
      pointsPossible: 10,
    });
    expect(JSON.stringify(questions)).toBe(original);
    expect(remapTopicPerformance(report, scope, reviews).performance).toEqual([
      expect.objectContaining({
        totalQuestions: 5,
        correctCount: 1,
        accuracy: 20,
        pointsEarned: 2,
        pointsPossible: 10,
      }),
    ]);
  });
  it('does not group unreviewed, rejected, stale or malformed proposals', () => {
    expect(applyConfirmedTopics(questions, scope, report, [])).toEqual(questions);
    for (const changes of [
      { decision: 'REJECTED' },
      { originalText: 'Old suggestion' },
      { effectiveText: '{broken' },
      { effectiveText: '{"topicId":"bad","topicName":"name"}' },
    ]) {
      expect(
        applyConfirmedTopics(
          questions,
          scope,
          report,
          reviews.map((review) => ({ ...review, ...changes })),
        ),
      ).toEqual(questions);
    }
  });
  it('keeps originally assigned topics and supports partial teacher confirmation', () => {
    const tagged = { ...questions[0], topicId: 'existing', topicName: 'Original topic' };
    expect(applyConfirmedTopics([tagged], scope, report, reviews)[0]).toEqual(tagged);
    const mapped = remapTopicPerformance(report, scope, reviews.slice(0, 2)).performance;
    expect(mapped).toHaveLength(4);
    expect(mapped.find((item) => item.topicName === 'Trật tự thế giới')).toMatchObject({
      totalQuestions: 2,
      correctCount: 1,
      accuracy: 50,
    });
  });
  it('updates generated practice questions to the confirmed topic objective', () => {
    const practice = questions.slice(0, 2).map((question, index) => ({
      id: `practice-${index}`,
      objectiveId: question.objectiveId,
      topicName: 'Kiến thức tổng hợp',
      content: `Practice ${index}`,
    }));
    const mapped = remapPracticeQuestions(practice, scope, report, reviews);
    expect(mapped.changed).toBe(true);
    expect(new Set(mapped.questions.map((question) => question.objectiveId))).toEqual(
      new Set([objectiveIdentity(scope, { questionId: 'ignored', topicId }).id]),
    );
    expect(mapped.questions.every((question) => question.topicName === 'Trật tự thế giới')).toBe(
      true,
    );
    expect(practice.every((question) => question.topicName === 'Kiến thức tổng hợp')).toBe(true);
    expect(remapPracticeQuestions(mapped.questions, scope, report, reviews).changed).toBe(false);
  });
});
