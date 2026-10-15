import { EvidenceQuestion, jsonObject, objectiveIdentity } from './learning-evidence';

export interface StudyTopicSuggestion {
  questionId: string;
  order: number;
  content: string;
  topicName: string;
  sourceReferences: Array<{
    materialId: string;
    documentName: string;
    page: number;
    excerpt: string;
  }>;
}

export function applyConfirmedTopics(
  questions: EvidenceQuestion[],
  scope: { classId: string; subjectId: string },
  report: unknown,
  reviews: Array<{
    targetKey: string;
    decision: string;
    originalText: string;
    effectiveText: string | null;
  }>,
) {
  const suggestions = jsonObject(report).topicSuggestions;
  if (!Array.isArray(suggestions)) return questions;
  return questions.map((question) => {
    if (question.topicId?.trim()) return question;
    const suggestion = suggestions
      .map(jsonObject)
      .find((item) => item.questionId === question.questionId);
    const review = reviews.find((item) => item.targetKey === `TOPIC:${question.questionId}`);
    if (
      !suggestion ||
      !review ||
      !['CONFIRMED', 'EDITED'].includes(review.decision) ||
      review.originalText !== suggestion.topicName ||
      !review.effectiveText
    )
      return question;
    let topic: Record<string, unknown>;
    try {
      topic = jsonObject(JSON.parse(review.effectiveText));
    } catch {
      return question;
    }
    if (
      typeof topic.topicId !== 'string' ||
      !/^[a-f0-9]{24}$/.test(topic.topicId) ||
      typeof topic.topicName !== 'string'
    )
      return question;
    const identity = objectiveIdentity(scope, {
      questionId: question.questionId,
      topicId: topic.topicId,
      topicName: topic.topicName,
    });
    return {
      ...question,
      topicId: topic.topicId,
      topicName: topic.topicName,
      objectiveId: identity.id,
    };
  });
}

export function remapTopicPerformance(
  report: unknown,
  scope: { classId: string; subjectId: string },
  reviews: Parameters<typeof applyConfirmedTopics>[3],
) {
  const raw = jsonObject(report);
  const suggestions = Array.isArray(raw.topicSuggestions)
    ? raw.topicSuggestions.map(jsonObject)
    : [];
  const placeholders = suggestions.map((suggestion) => ({
    questionId: String(suggestion.questionId),
    topicId: '',
    topicName: '',
    objectiveId: objectiveIdentity(scope, { questionId: String(suggestion.questionId) }).id,
  })) as EvidenceQuestion[];
  const mapped = applyConfirmedTopics(placeholders, scope, report, reviews);
  const replacements = new Map(
    placeholders.flatMap((question, index) =>
      mapped[index].objectiveId !== question.objectiveId
        ? [[question.objectiveId, mapped[index]] as const]
        : [],
    ),
  );
  const groups = new Map<
    string,
    {
      objectiveId: string;
      topicName: string;
      totalQuestions: number;
      correctCount: number;
      missedCount: number;
      accuracy: number;
      pointsEarned: number;
      pointsPossible: number;
    }
  >();
  for (const value of Array.isArray(raw.topicPerformance) ? raw.topicPerformance : []) {
    const original = jsonObject(value);
    const replacement = replacements.get(String(original.objectiveId));
    const key = replacement?.objectiveId ?? String(original.objectiveId ?? original.topicName);
    const group = groups.get(key) ?? {
      objectiveId: key,
      topicName: replacement?.topicName ?? String(original.topicName),
      totalQuestions: 0,
      correctCount: 0,
      missedCount: 0,
      accuracy: 0,
      pointsEarned: 0,
      pointsPossible: 0,
    };
    group.totalQuestions += Number(original.totalQuestions ?? 0);
    group.correctCount += Number(original.correctCount ?? 0);
    group.pointsEarned += Number(original.pointsEarned ?? 0);
    group.pointsPossible += Number(original.pointsPossible ?? 0);
    group.missedCount = group.totalQuestions - group.correctCount;
    group.accuracy = group.totalQuestions
      ? Math.round((group.correctCount / group.totalQuestions) * 100)
      : 0;
    groups.set(key, group);
  }
  return {
    performance: [...groups.values()].sort((left, right) => left.accuracy - right.accuracy),
    replacements,
  };
}

export function remapPracticeQuestions(
  value: unknown,
  scope: { classId: string; subjectId: string },
  report: unknown,
  reviews: Parameters<typeof applyConfirmedTopics>[3],
) {
  const questions = Array.isArray(value) ? value.map(jsonObject) : [];
  const replacements = remapTopicPerformance(report, scope, reviews).replacements;
  let changed = false;
  const remapped = questions.map((question) => {
    const replacement = replacements.get(String(question.objectiveId));
    if (
      !replacement ||
      (question.objectiveId === replacement.objectiveId &&
        question.topicName === replacement.topicName)
    )
      return question;
    changed = true;
    return {
      ...question,
      objectiveId: replacement.objectiveId,
      topicName: replacement.topicName,
    };
  });
  return { questions: remapped, changed };
}
