import { createHash } from 'node:crypto';
import { QuestionType } from '@prisma/client';

export const EVIDENCE_GRADING_VERSION = 'exact-options-v1';
export const objectIdFor = (value: unknown) =>
  createHash('sha256').update(JSON.stringify(value)).digest('hex').slice(0, 24);
export const jsonObject = (value: unknown): Record<string, unknown> =>
  value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};
export const strings = (value: unknown): string[] =>
  Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];

export interface EvidenceQuestion {
  questionId: string;
  objectiveId: string;
  topicId?: string;
  topicName: string;
  content: string;
  explanation: string;
  type: QuestionType;
  difficulty: string;
  points: number;
  order: number;
  options: Array<{ id: string; label: string; text: string }>;
  correctOptionIds: string[];
  sourceType?: string;
  imageEnabled?: boolean;
  imageKey?: string | null;
  imageMimeType?: string | null;
}
export interface EvidenceAnswer {
  questionId: string;
  selectedOptionIds: string[];
  essayText?: string;
}

export function objectiveIdentity(
  scope: { classId: string; subjectId: string },
  question: {
    questionId: string;
    topicId?: string | null;
    topicName?: string;
  },
) {
  const topicId = question.topicId?.trim() || null;
  const key = topicId ? `topic:${topicId}` : `question:${question.questionId}`;
  return {
    id: objectIdFor(['learning-objective', scope.classId, scope.subjectId, key, 1]),
    classId: scope.classId,
    subjectId: scope.subjectId,
    key,
    topicId,
    version: 1,
    title: question.topicName?.trim() || 'Câu hỏi chưa gắn chủ đề',
    granularity: topicId ? 'TOPIC' : 'QUESTION',
  };
}

// All-or-nothing parsing prevents a damaged snapshot from silently shrinking the denominator.
export function readEvidenceSnapshot(value: unknown): EvidenceQuestion[] {
  if (!Array.isArray(value) || !value.length) return [];
  const questions: EvidenceQuestion[] = [];
  for (const item of value) {
    const q = jsonObject(item);
    if (
      typeof q.questionId !== 'string' ||
      !q.questionId.trim() ||
      typeof q.objectiveId !== 'string' ||
      !q.objectiveId.trim() ||
      typeof q.content !== 'string' ||
      !Object.values(QuestionType).includes(q.type as QuestionType) ||
      typeof q.points !== 'number' ||
      !Number.isFinite(q.points) ||
      q.points <= 0 ||
      !Array.isArray(q.options) ||
      !Array.isArray(q.correctOptionIds)
    )
      return [];
    const options = q.options.map(jsonObject);
    if (
      options.some((o) => typeof o.id !== 'string' || typeof o.text !== 'string') ||
      new Set(options.map((o) => o.id)).size !== options.length ||
      q.correctOptionIds.some((id) => typeof id !== 'string')
    )
      return [];
    const correctOptionIds = strings(q.correctOptionIds);
    if (
      new Set(correctOptionIds).size !== correctOptionIds.length ||
      ((q.type === QuestionType.SINGLE_CHOICE || q.type === QuestionType.TRUE_FALSE) &&
        correctOptionIds.length !== 1)
    )
      return [];
    if (
      q.type !== QuestionType.ESSAY &&
      (!correctOptionIds.length || correctOptionIds.some((id) => !options.some((o) => o.id === id)))
    )
      return [];
    questions.push({
      questionId: q.questionId,
      objectiveId: q.objectiveId,
      ...(typeof q.topicId === 'string' ? { topicId: q.topicId } : {}),
      topicName: typeof q.topicName === 'string' ? q.topicName : '',
      content: q.content,
      explanation: typeof q.explanation === 'string' ? q.explanation : '',
      difficulty: typeof q.difficulty === 'string' ? q.difficulty : 'UNKNOWN',
      type: q.type as QuestionType,
      points: q.points,
      order: typeof q.order === 'number' ? q.order : questions.length + 1,
      options: options.map((o) => ({
        id: String(o.id),
        label: typeof o.label === 'string' ? o.label : '',
        text: String(o.text),
      })),
      correctOptionIds,
      ...(typeof q.sourceType === 'string' ? { sourceType: q.sourceType } : {}),
      ...(typeof q.imageEnabled === 'boolean' ? { imageEnabled: q.imageEnabled } : {}),
      ...(typeof q.imageKey === 'string' ? { imageKey: q.imageKey } : {}),
      ...(typeof q.imageMimeType === 'string' ? { imageMimeType: q.imageMimeType } : {}),
    });
  }
  return new Set(questions.map((q) => q.questionId)).size === questions.length ? questions : [];
}

export function isCorrect(question: EvidenceQuestion, answer?: EvidenceAnswer) {
  if (question.type === QuestionType.ESSAY || !question.correctOptionIds.length) return false;
  const actual = [...(answer?.selectedOptionIds ?? [])].sort();
  const expected = [...question.correctOptionIds].sort();
  return actual.length === expected.length && expected.every((id, i) => id === actual[i]);
}

export function summarizeEvidence(questions: EvidenceQuestion[], answers: EvidenceAnswer[]) {
  const scorable = questions.filter((q) => q.type !== QuestionType.ESSAY);
  const correct = scorable.filter((q) =>
    isCorrect(
      q,
      answers.find((a) => a.questionId === q.questionId),
    ),
  );
  const round = (n: number) => Math.round(n * 100) / 100;
  return {
    totalQuestions: questions.length,
    scorableCount: scorable.length,
    correctCount: correct.length,
    accuracy: scorable.length ? round((correct.length / scorable.length) * 100) : null,
    pointsEarned: round(correct.reduce((n, q) => n + q.points, 0)),
    pointsPossible: round(questions.reduce((n, q) => n + q.points, 0)),
    gradingStatus:
      scorable.length === questions.length && questions.length ? 'COMPLETE' : 'PARTIAL',
  };
}

export function baselineIneligibility(evidence: {
  source: string;
  gradingStatus: string;
  snapshotOrigin: string;
  assistance: string;
  scorableCount: number;
}) {
  if (evidence.gradingStatus !== 'COMPLETE' || !evidence.scorableCount)
    return 'Bằng chứng chưa được chấm đầy đủ';
  if (evidence.snapshotOrigin !== 'ORIGINAL')
    return 'Dữ liệu cũ thiếu snapshot đầy đủ để đối chiếu';
  if (evidence.source !== 'ASSIGNED_EXAM')
    return 'Lượt tự luyện chưa phải bài đánh giá ban đầu được giao';
  if (evidence.assistance !== 'NO_SYSTEM_HINTS')
    return 'Chưa xác định điều kiện hỗ trợ của lượt làm';
  return null;
}

// Normalize historical exam snapshots once for both read-only audits and evidence capture.
export function readExamEvidenceSnapshot(
  scope: { classId: string; subjectId: string },
  value: unknown,
) {
  const raw = Array.isArray(value) ? value : [];
  const normalized = raw.map((item) => {
    const q = jsonObject(item);
    return {
      ...q,
      objectiveId: objectiveIdentity(scope, {
        questionId: String(q.questionId),
        topicId: typeof q.topicId === 'string' ? q.topicId : null,
        topicName: typeof q.topicName === 'string' ? q.topicName : '',
      }).id,
    };
  });
  const questions = readEvidenceSnapshot(normalized);
  const original =
    questions.length > 0 &&
    raw.every((item, index) => {
      const q = jsonObject(item);
      return (
        q.snapshotVersion === 1 &&
        typeof q.difficulty === 'string' &&
        q.objectiveId === questions[index]?.objectiveId
      );
    });
  return { questions, snapshotOrigin: original ? 'ORIGINAL' : 'LEGACY_INCOMPLETE' };
}
