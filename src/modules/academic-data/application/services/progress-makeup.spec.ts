import { PrismaService } from '../../../../database/prisma.service';
import { ProgressService } from './progress.service';

describe('Makeup completion replaces the original requirement, not a second activity', () => {
  const studentId = 'student';
  function evaluate(includeRootAudience: boolean, score: number, maxScore: number) {
    const service = new ProgressService({} as PrismaService);
    const access = service as unknown as { evaluate: (id: string, data: unknown) => {
      topics: Array<{ lessons: Array<{ activities: Array<{ id: string; status: string; required: boolean }> }> }> } };
    return access.evaluate(studentId, {
      topics: [{ id: 'topic', name: 'Chủ đề' }], lessons: [{ id: 'lesson', topicId: 'topic', title: 'Bài', requirementRevision: 1 }],
      resources: [], assignments: [], views: [], assignmentRecipients: [], submissions: [], completions: [],
      exams: [{ id: 'root', lessonId: 'lesson', classId: 'class', subjectId: 'subject', termId: 'term', totalPoints: 10,
        completionRule: 'PASSED', requiredForCompletion: true, settings: { passingScore: 6 } },
      { id: 'makeup', makeupOfExamId: 'root', lessonId: 'lesson', classId: 'class', subjectId: 'subject', termId: 'term', requiredForCompletion: false }],
      examRecipients: [{ examId: 'makeup', studentId }, ...includeRootAudience ? [{ examId: 'root', studentId }] : []],
      attempts: [{ id: 'attempt', examId: 'makeup', studentId, gradingStatus: 'FINALIZED', score, maxScore, submittedAt: new Date() }],
    }).topics[0].lessons[0].activities;
  }
  it.each([true, false])('normalizes makeup score and satisfies one original activity (original audience=%s)', (originalAudience) => {
    expect(evaluate(originalAudience, 3, 5)).toEqual([expect.objectContaining({ id: 'root', required: true, status: 'COMPLETED' })]);
  });
  it('does not treat an insufficient normalized makeup score as passed', () => {
    expect(evaluate(true, 2, 5)[0].status).toBe('IN_PROGRESS');
  });
});
