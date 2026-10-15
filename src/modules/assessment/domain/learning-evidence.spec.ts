import { QuestionType } from '@prisma/client';
import {
  baselineIneligibility,
  EvidenceQuestion,
  objectiveIdentity,
  readEvidenceSnapshot,
  summarizeEvidence,
} from './learning-evidence';

const question: EvidenceQuestion = {
  questionId: 'q1',
  objectiveId: 'objective',
  topicName: 'Đại số',
  content: 'Nội dung đã chốt',
  explanation: 'Giải thích',
  type: QuestionType.MULTIPLE_CHOICE,
  difficulty: 'EASY',
  points: 2,
  order: 1,
  options: [
    { id: 'a', label: 'A', text: 'A' },
    { id: 'b', label: 'B', text: 'B' },
  ],
  correctOptionIds: ['a', 'b'],
};
describe('learning evidence rules', () => {
  it('identifies objectives by scope and ids rather than display labels', () => {
    const scope = { classId: 'class1', subjectId: 'math' };
    const a = objectiveIdentity(scope, {
      questionId: 'q1',
      topicId: 'topic1',
      topicName: 'Đại số',
    });
    expect(
      objectiveIdentity(scope, { questionId: 'q2', topicId: 'topic1', topicName: 'Đổi tên' }).id,
    ).toBe(a.id);
    expect(
      new Set([
        a.id,
        objectiveIdentity(scope, { questionId: 'q1', topicId: 'topic2', topicName: 'Đại số' }).id,
        objectiveIdentity({ ...scope, subjectId: 'other' }, { questionId: 'q1', topicId: 'topic1' })
          .id,
        objectiveIdentity({ ...scope, classId: 'class2' }, { questionId: 'q1', topicId: 'topic1' })
          .id,
      ]).size,
    ).toBe(4);
    expect(objectiveIdentity(scope, { questionId: 'q1' }).id).not.toBe(
      objectiveIdentity(scope, { questionId: 'q2' }).id,
    );
  });
  it('scores from exact frozen answers, independent of option order, with blanks incorrect', () => {
    expect(
      summarizeEvidence([question], [{ questionId: 'q1', selectedOptionIds: ['b', 'a'] }]),
    ).toMatchObject({ correctCount: 1, pointsEarned: 2 });
    expect(summarizeEvidence([question], [])).toMatchObject({ correctCount: 0, accuracy: 0 });
    expect(
      summarizeEvidence([question], [{ questionId: 'q1', selectedOptionIds: ['a'] }]).correctCount,
    ).toBe(0);
  });
  it('rejects the entire damaged snapshot rather than shrinking its denominator', () => {
    expect(readEvidenceSnapshot([question, { ...question, questionId: 'q2', points: 0 }])).toEqual(
      [],
    );
    expect(readEvidenceSnapshot([question, { ...question }])).toEqual([]);
    expect(readEvidenceSnapshot([{ ...question, correctOptionIds: ['unknown'] }])).toEqual([]);
    expect(readEvidenceSnapshot([{ ...question, correctOptionIds: ['a', 4] }])).toEqual([]);
    expect(
      readEvidenceSnapshot([{ ...question, options: [question.options[0], question.options[0]] }]),
    ).toEqual([]);
  });
  it('blocks incomplete grading, practice, old provenance and unknown support as baselines', () => {
    const valid = {
      source: 'ASSIGNED_EXAM',
      gradingStatus: 'COMPLETE',
      snapshotOrigin: 'ORIGINAL',
      assistance: 'NO_SYSTEM_HINTS',
      scorableCount: 1,
    };
    expect(baselineIneligibility(valid)).toBeNull();
    for (const patch of [
      { gradingStatus: 'PARTIAL' },
      { snapshotOrigin: 'LEGACY_INCOMPLETE' },
      { source: 'STUDY_PRACTICE' },
      { assistance: 'UNKNOWN' },
      { assistance: 'SYSTEM_HINTS_USED' },
      { scorableCount: 0 },
    ]) {
      expect(baselineIneligibility({ ...valid, ...patch })).not.toBeNull();
    }
    expect(
      summarizeEvidence(
        [question, { ...question, questionId: 'q2', type: QuestionType.ESSAY }],
        [],
      ),
    ).toMatchObject({ gradingStatus: 'PARTIAL', totalQuestions: 2, scorableCount: 1 });
  });
});
