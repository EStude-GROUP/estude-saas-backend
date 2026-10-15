export interface TopicEvidence {
  objectiveId?: string;
  topicName: string;
  correctCount: number;
  totalQuestions: number;
}

/** A descriptive estimate, not a psychometric ability score. History is newest first. */
export function buildLearningProfile(current: TopicEvidence[], history: TopicEvidence[][]) {
  return current
    .map((topic) => {
      const previous = history.flatMap((topics, index) =>
        topics
          .filter(
            (item) =>
              (topic.objectiveId
                ? item.objectiveId === topic.objectiveId
                : item.topicName === topic.topicName) &&
              item.totalQuestions > 0 &&
              Number.isFinite(item.correctCount) &&
              Number.isFinite(item.totalQuestions) &&
              item.correctCount >= 0 &&
              item.correctCount <= item.totalQuestions,
          )
          .map((item) => ({ ...item, weight: 0.85 ** index })),
      );
      const sampleSize =
        topic.totalQuestions + previous.reduce((sum, item) => sum + item.totalQuestions, 0);
      const weightedCorrect =
        topic.correctCount * 2 +
        previous.reduce((sum, item) => sum + item.correctCount * item.weight, 0);
      const weightedTotal =
        topic.totalQuestions * 2 +
        previous.reduce((sum, item) => sum + item.totalQuestions * item.weight, 0);
      const masteryEstimate = Math.round(((weightedCorrect + 1) / (weightedTotal + 2)) * 100);
      const previousTotal = previous.reduce((sum, item) => sum + item.totalQuestions, 0);
      const previousAccuracy = previousTotal
        ? Math.round(
            (previous.reduce((sum, item) => sum + item.correctCount, 0) / previousTotal) * 100,
          )
        : null;
      const accuracy = topic.totalQuestions
        ? Math.round((topic.correctCount / topic.totalQuestions) * 100)
        : 0;
      const trend =
        previousAccuracy === null || previousTotal < 3 || topic.totalQuestions < 3
          ? 'INSUFFICIENT_DATA'
          : accuracy - previousAccuracy >= 15
            ? 'IMPROVING'
            : accuracy - previousAccuracy <= -15
              ? 'DECLINING'
              : 'STABLE';
      const recurringMistakes = previous.filter(
        (item) => item.correctCount < item.totalQuestions,
      ).length;
      const recommendedDifficulty =
        sampleSize < 5 || masteryEstimate < 50 ? 'EASY' : masteryEstimate < 80 ? 'MEDIUM' : 'HARD';
      return {
        ...(topic.objectiveId ? { objectiveId: topic.objectiveId } : {}),
        topicName: topic.topicName,
        accuracy,
        masteryEstimate,
        sampleSize,
        previousAccuracy,
        trend,
        evidenceLevel: sampleSize < 5 ? 'LIMITED' : sampleSize < 15 ? 'DEVELOPING' : 'ESTABLISHED',
        recurringMistakes,
        recommendedDifficulty,
        priority: Math.min(
          100,
          100 -
            masteryEstimate +
            Math.min(20, recurringMistakes * 5) +
            (trend === 'DECLINING' ? 10 : 0),
        ),
        recommendation:
          sampleSize < 5
            ? 'Dữ liệu còn ít; luyện thêm câu nền tảng để xác định phần cần củng cố.'
            : recurringMistakes >= 2 && accuracy < 80
              ? 'Lỗi xuất hiện ở nhiều bài; ôn lại kiến thức nền và trao đổi với giáo viên nếu vẫn chưa hiểu.'
              : masteryEstimate < 50
                ? 'Ôn khái niệm và ví dụ mẫu trước khi luyện vận dụng.'
                : masteryEstimate < 80
                  ? 'Luyện vận dụng, giải thích vì sao các phương án còn lại sai.'
                  : 'Thử câu vận dụng mới và ôn lại sau một tuần để kiểm tra khả năng ghi nhớ.',
      };
    })
    .sort((left, right) => right.priority - left.priority);
}

export function buildPracticeFeedback(
  questions: Array<{
    id: string;
    objectiveId?: string;
    topicName: string;
    correctOptionIds: string[];
  }>,
  answers: Array<{ questionId: string; selectedOptionIds: string[] }>,
  submittedAt: Date,
) {
  const topics = new Map<
    string,
    { total: number; correct: number; topicName: string; objectiveId?: string }
  >();
  for (const question of questions) {
    const key = question.objectiveId ?? question.topicName;
    const topic = topics.get(key) ?? {
      total: 0,
      correct: 0,
      topicName: question.topicName,
      objectiveId: question.objectiveId,
    };
    topic.total += 1;
    if (
      answers.find((answer) => answer.questionId === question.id)?.selectedOptionIds[0] ===
      question.correctOptionIds[0]
    )
      topic.correct += 1;
    topics.set(key, topic);
  }
  return [...topics.values()].map((result) => {
    const accuracy = Math.round((result.correct / result.total) * 100);
    const reviewAfterDays = accuracy < 50 ? 1 : accuracy < 80 ? 3 : 7;
    return {
      topicName: result.topicName,
      ...(result.objectiveId ? { objectiveId: result.objectiveId } : {}),
      accuracy,
      correctCount: result.correct,
      totalQuestions: result.total,
      reviewAfterDays,
      reviewAt: new Date(submittedAt.getTime() + reviewAfterDays * 86400000).toISOString(),
      recommendation:
        accuracy < 50
          ? 'Đọc lại ví dụ trong tài liệu, giải thích lỗi sai rồi luyện lại câu nền tảng.'
          : accuracy < 80
            ? 'Ôn các câu chưa đúng và tự giải thích cách loại trừ từng phương án.'
            : 'Bạn làm tốt lượt này. Hãy ôn lại bằng câu hỏi mới để kiểm tra ghi nhớ, tránh chỉ nhớ đáp án.',
    };
  });
}
