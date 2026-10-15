import { QuestionType } from '@prisma/client';
import {
  calculateStudyCoachQuizResult,
  scoreFillBlankAnswer,
  ObjectiveQuestionSnapshot,
  scoreObjectiveAnswer,
  StudyCoachQuizAnswer,
  validateSelectedOptionIndexes,
} from './study-coach-quiz';

function question(
  type: QuestionType,
  correctOptionIndexes: number[],
  questionId = '507f1f77bcf86cd799439011',
): ObjectiveQuestionSnapshot {
  return {
    questionId,
    order: 1,
    type,
    content: 'Question',
    options: [
      { id: 'a', label: 'A', text: 'A' },
      { id: 'b', label: 'B', text: 'B' },
      { id: 'c', label: 'C', text: 'C' },
      { id: 'd', label: 'D', text: 'D' },
    ],
    correctOptionIndexes,
    score: 1,
    maxScore: 1,
    conceptIds: ['507f1f77bcf86cd799439012'],
    sourceReferences: [],
    difficulty: 'MEDIUM',
  };
}

function answer(questionId: string, isCorrect: boolean): StudyCoachQuizAnswer {
  return {
    questionId,
    selectedOptionIndexes: [0],
    textAnswer: null,
    isCorrect,
    score: isCorrect ? 1 : 0,
    answeredAt: new Date().toISOString(),
    responseTimeMs: 1000,
    clientEventId: `event-${questionId}`,
  };
}

describe('Study Coach objective scoring', () => {
  it.each([
    ['single correct', QuestionType.SINGLE_CHOICE, [1], [1], true],
    ['single wrong', QuestionType.SINGLE_CHOICE, [1], [0], false],
    ['multiple exact', QuestionType.MULTIPLE_CHOICE, [0, 2], [0, 2], true],
    ['multiple reordered', QuestionType.MULTIPLE_CHOICE, [0, 2], [2, 0], true],
    ['multiple partial', QuestionType.MULTIPLE_CHOICE, [0, 2], [0], false],
    ['multiple superset', QuestionType.MULTIPLE_CHOICE, [0, 2], [0, 2, 3], false],
    ['multiple wrong set', QuestionType.MULTIPLE_CHOICE, [0, 2], [0, 1], false],
    ['true correct', QuestionType.TRUE_FALSE, [0], [0], true],
    ['true wrong', QuestionType.TRUE_FALSE, [0], [1], false],
    ['false correct', QuestionType.TRUE_FALSE, [1], [1], true],
    ['false wrong', QuestionType.TRUE_FALSE, [1], [0], false],
  ])('%s', (_name, type, expected, selected, result) => {
    expect(scoreObjectiveAnswer(question(type, expected), selected)).toBe(result);
  });

  it.each([QuestionType.SINGLE_CHOICE, QuestionType.TRUE_FALSE])(
    'rejects multiple selections for %s',
    (type) => {
      expect(() => scoreObjectiveAnswer(question(type, [0]), [0, 1])).toThrow(
        'chỉ chấp nhận một đáp án',
      );
    },
  );

  it('rejects unanswered, duplicate, fractional, negative, and out-of-range indexes', () => {
    const multiple = question(QuestionType.MULTIPLE_CHOICE, [0, 2]);
    for (const invalid of [[], [0, 0], [0.5], [-1], [4]]) {
      expect(() => validateSelectedOptionIndexes(multiple, invalid)).toThrow();
    }
  });

  it('scores fill-blank answers deterministically after normalizing case, spacing and punctuation', () => {
    const fillBlank = question(QuestionType.FILL_BLANK, [0, 1]);
    fillBlank.content = 'Vật chất di truyền là ___.';
    fillBlank.options = [
      { id: 'a', label: 'A', text: 'ADN' },
      { id: 'b', label: 'B', text: 'DNA' },
    ];
    expect(scoreFillBlankAnswer(fillBlank, '  adn. ')).toBe(true);
    expect(scoreFillBlankAnswer(fillBlank, 'RNA')).toBe(false);
    expect(() => scoreObjectiveAnswer(fillBlank, [0])).toThrow();
  });

  it('accepts Vietnamese fill-blank answers with or without diacritics', () => {
    const fillBlank = question(QuestionType.FILL_BLANK, [0]);
    fillBlank.content = 'Từ có thể dùng ___ để cấu tạo câu.';
    fillBlank.options = [{ id: 'a', label: 'A', text: 'độc lập' }];

    expect(scoreFillBlankAnswer(fillBlank, 'độc lập')).toBe(true);
    expect(scoreFillBlankAnswer(fillBlank, 'doc lap')).toBe(true);
    expect(scoreFillBlankAnswer(fillBlank, '  ĐỘC   LẬP. ')).toBe(true);
  });

  it.each([
    [0, 10, 0],
    [5, 10, 50],
    [10, 10, 100],
    [17, 20, 85],
    [30, 30, 100],
  ])('calculates %i/%i as %i percent', (correct, total, percentage) => {
    const questions = Array.from({ length: total }, (_, index) =>
      question(QuestionType.SINGLE_CHOICE, [0], String(index).padStart(24, '0')),
    );
    const answers = questions.slice(0, correct).map((item) => answer(item.questionId, true));
    const result = calculateStudyCoachQuizResult(questions, answers);
    expect(result).toMatchObject({
      correctCount: correct,
      unansweredCount: total - correct,
      totalQuestions: total,
      percentage,
    });
  });

  it('keeps answered-wrong and unanswered counts separate', () => {
    const questions = [
      question(QuestionType.SINGLE_CHOICE, [0], '000000000000000000000001'),
      question(QuestionType.SINGLE_CHOICE, [0], '000000000000000000000002'),
      question(QuestionType.SINGLE_CHOICE, [0], '000000000000000000000003'),
    ];
    const result = calculateStudyCoachQuizResult(questions, [
      answer(questions[0].questionId, true),
      answer(questions[1].questionId, false),
    ]);
    expect(result).toMatchObject({
      correctCount: 1,
      incorrectCount: 1,
      unansweredCount: 1,
      score: 1,
      maxScore: 3,
    });
  });
});
