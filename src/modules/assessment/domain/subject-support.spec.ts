import { buildSubjectSupport, SupportExamEvidence } from './subject-support';

const now = new Date('2026-09-21T12:00:00Z');
const roster = [{ id: 'student', fullName: 'An', studentCode: 'HS01', joinedAt: new Date('2026-09-01'), parentCount: 1 }];
function exam(id: string, percentage: number | null, overrides: Partial<SupportExamEvidence> = {}): SupportExamEvidence {
  return { id, title: `Bài ${id}`, startsAt: '2026-09-02', endsAt: `2026-09-${id.padStart(2, '0')}`, students: [{ id: 'student', selectedAttempt: percentage === null ? null : { id: `attempt-${id}`, status: 'SUBMITTED', percentage } }], questions: [{ questionId: 'q', order: 1, content: 'Nguyên nhân Chiến tranh lạnh?', topicName: 'Chiến tranh lạnh', accuracy: 20, supportStudentIds: ['student'] }], hasUnscoredQuestions: false, ...overrides };
}

describe('Subject support indicators', () => {
  it('flags one fully graded result below 50% without equating non-submission to zero', () => {
    const [student] = buildSubjectSupport(roster, [exam('10', 30), exam('11', null)], now);
    expect(student).toMatchObject({ level: 'HIGH', averagePercentage: 30, scoredExamCount: 1, overdueExamCount: 1, needsFollowUp: true });
    expect(student.gaps).toHaveLength(1);
  });
  it('keeps one non-low result as insufficient for a trend conclusion', () => {
    const [student] = buildSubjectSupport(roster, [exam('10', 70)], now);
    expect(student).toMatchObject({ level: 'INSUFFICIENT', averagePercentage: 70, scoredExamCount: 1, needsFollowUp: false });
  });
  it('detects consistently low results across tests of different original score scales', () => {
    const [student] = buildSubjectSupport(roster, [exam('10', 20), exam('11', 40)], now);
    expect(student).toMatchObject({ level: 'HIGH', recentAveragePercentage: 30, scoredExamCount: 2 });
    expect(student.gaps.map((gap) => gap.examId)).toEqual(['10', '11']);
  });
  it('detects a decline against the preceding two tests without averaging in missing tests', () => {
    const [student] = buildSubjectSupport(roster, [exam('10', 90), exam('11', 80), exam('12', 60), exam('13', null)], now);
    expect(student).toMatchObject({ level: 'WATCH', trendPercentagePoints: -25, recentAveragePercentage: 76.7 });
  });
  it('excludes future tests and old tests predating enrollment; open tests are not overdue', () => {
    const [student] = buildSubjectSupport(roster, [exam('01', null, { endsAt: '2026-08-30' }), exam('25', null, { startsAt: '2026-09-24' }), exam('27', null)], now);
    expect(student.history).toHaveLength(1);
    expect(student).toMatchObject({ overdueExamCount: 0, needsFollowUp: false, level: 'INSUFFICIENT' });
  });
  it('excludes incompletely graded essay tests but keeps their submission history', () => {
    const [student] = buildSubjectSupport(roster, [exam('10', 0, { hasUnscoredQuestions: true }), exam('11', 90)], now);
    expect(student).toMatchObject({ submittedExamCount: 2, scoredExamCount: 1, averagePercentage: 90, level: 'INSUFFICIENT' });
    expect(student.history[0].awaitingGrading).toBe(true);
  });
  it('uses the latest three tests so historical weakness does not permanently label a recovered student', () => {
    const [student] = buildSubjectSupport(roster, [exam('03', 0), exam('04', 10), exam('10', 80), exam('11', 85), exam('12', 90)], now);
    expect(student).toMatchObject({ level: 'STABLE', recentAveragePercentage: 85, needsFollowUp: false });
  });
});
