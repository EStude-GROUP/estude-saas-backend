import { BadRequestException } from '@nestjs/common';
import { QuestionType } from '@prisma/client';

export const STUDY_COACH_SCORING_VERSION = 'OBJECTIVE_SCORING_V1';
export const STUDY_COACH_QUIZ_ALGORITHM_VERSION = 'DETERMINISTIC_SNAPSHOT_V1';

export interface ObjectiveQuestionSnapshot {
  questionId: string;
  order: number;
  type: QuestionType;
  content: string;
  options: Array<{ id: string; label: string; text: string }>;
  correctOptionIndexes: number[];
  score: 1;
  maxScore: 1;
  conceptIds: string[];
  sourceReferences: unknown[];
  difficulty: string;
}

export interface StudyCoachQuizAnswer {
  questionId: string;
  selectedOptionIndexes: number[];
  textAnswer: string | null;
  isCorrect: boolean;
  score: 0 | 1;
  answeredAt: string;
  responseTimeMs: number;
  clientEventId: string;
}

export function normalizeFillBlankAnswer(value: string): string {
  return value
    .normalize('NFKC')
    .toLocaleLowerCase('vi')
    .replace(/\s+/g, ' ')
    .trim()
    .replace(/[.,;:!?]+$/g, '')
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .replace(/đ/g, 'd');
}

export function scoreFillBlankAnswer(
  question: ObjectiveQuestionSnapshot,
  textAnswer: string,
): boolean {
  if (question.type !== QuestionType.FILL_BLANK) {
    throw new BadRequestException('Câu hỏi không phải dạng điền vào chỗ trống.');
  }
  const selected = normalizeFillBlankAnswer(textAnswer);
  if (!selected) throw new BadRequestException('Câu trả lời không được để trống.');
  const accepted = question.correctOptionIndexes.map((index) =>
    normalizeFillBlankAnswer(question.options[index]?.text ?? ''),
  );
  return accepted.includes(selected);
}

export function validateSelectedOptionIndexes(
  question: ObjectiveQuestionSnapshot,
  selectedOptionIndexes: number[],
): number[] {
  if (question.type === QuestionType.FILL_BLANK) {
    throw new BadRequestException('Câu hỏi điền vào chỗ trống cần câu trả lời bằng văn bản.');
  }
  if (!Array.isArray(selectedOptionIndexes) || !selectedOptionIndexes.length) {
    throw new BadRequestException('Phải chọn ít nhất một đáp án.');
  }
  if (
    selectedOptionIndexes.some(
      (index) => !Number.isInteger(index) || index < 0 || index >= question.options.length,
    )
  ) {
    throw new BadRequestException('Chỉ số đáp án không hợp lệ.');
  }
  if (new Set(selectedOptionIndexes).size !== selectedOptionIndexes.length) {
    throw new BadRequestException('Danh sách đáp án không được trùng lặp.');
  }
  if (
    (question.type === QuestionType.SINGLE_CHOICE ||
      question.type === QuestionType.TRUE_FALSE) &&
    selectedOptionIndexes.length !== 1
  ) {
    throw new BadRequestException('Câu hỏi này chỉ chấp nhận một đáp án.');
  }
  return [...selectedOptionIndexes].sort((left, right) => left - right);
}

export function scoreObjectiveAnswer(
  question: ObjectiveQuestionSnapshot,
  selectedOptionIndexes: number[],
): boolean {
  const selected = validateSelectedOptionIndexes(question, selectedOptionIndexes);
  const expected = [...question.correctOptionIndexes].sort((left, right) => left - right);
  return (
    selected.length === expected.length &&
    selected.every((optionIndex, index) => optionIndex === expected[index])
  );
}

export function calculateStudyCoachQuizResult(
  questions: ObjectiveQuestionSnapshot[],
  answers: StudyCoachQuizAnswer[],
) {
  const answersByQuestion = new Map(answers.map((answer) => [answer.questionId, answer]));
  let correctCount = 0;
  let incorrectCount = 0;
  let unansweredCount = 0;
  const questionResults = questions.map((question) => {
    const answer = answersByQuestion.get(question.questionId);
    if (!answer) {
      unansweredCount += 1;
      return {
        questionId: question.questionId,
        order: question.order,
        isCorrect: false,
        selectedOptionIndexes: [] as number[],
        textAnswer: null,
        score: 0,
        maxScore: 1,
      };
    }
    if (answer.isCorrect) correctCount += 1;
    else incorrectCount += 1;
    return {
      questionId: question.questionId,
      order: question.order,
      isCorrect: answer.isCorrect,
      selectedOptionIndexes: [...answer.selectedOptionIndexes],
      textAnswer: answer.textAnswer,
      score: answer.isCorrect ? 1 : 0,
      maxScore: 1,
    };
  });
  const totalQuestions = questions.length;
  const percentage = totalQuestions
    ? Math.round((correctCount / totalQuestions) * 10_000) / 100
    : 0;
  return {
    totalQuestions,
    correctCount,
    incorrectCount,
    unansweredCount,
    percentage,
    score: correctCount,
    maxScore: totalQuestions,
    questions: questionResults,
  };
}
