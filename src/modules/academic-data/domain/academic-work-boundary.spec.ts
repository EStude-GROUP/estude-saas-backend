import { Prisma } from '@prisma/client';
import { assertAcademicWorkSettled } from './academic-work-boundary';
import { assertLessonActivitiesArchivable } from './activity-archive-boundary';
import { recipientCoversMembership } from './learning-membership';

describe('Academic closure includes all unfinished work', () => {
  const now = new Date('2026-10-03T09:00:00Z');
  function setup() {
    const db = {
      schoolClass: { findMany: jest.fn().mockResolvedValue([{ id: 'class' }]) },
      exam: { findMany: jest.fn().mockResolvedValue([]) },
      examAttempt: { count: jest.fn().mockResolvedValue(0) },
      examStudentTeacherReview: { count: jest.fn().mockResolvedValue(0) },
      assignment: { findMany: jest.fn().mockResolvedValue([]) },
      submission: { count: jest.fn().mockResolvedValue(0) },
      classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([
        { id: 'enrollment', classId: 'class', studentId: 'student', joinedAt: new Date('2026-09-01') },
      ]) },
      attendanceSession: { count: jest.fn().mockResolvedValue(0) },
      gradeItem: { findMany: jest.fn().mockResolvedValue([]) },
      studentGrade: { count: jest.fn().mockResolvedValue(0) },
    };
    const tx = db as unknown as Prisma.TransactionClient;
    return { db, close: (year = false) => assertAcademicWorkSettled(tx, ['term'], ['year'], year),
      archive: () => assertLessonActivitiesArchivable(tx, ['lesson']) };
  }
  const recipient = { studentId: 'student', enrollmentId: 'enrollment', assignedAt: new Date('2026-09-02'),
    excusedAt: null, lastAttemptNumber: 0, learningOverride: null };
  const assignment = { id: 'assignment', status: 'PUBLISHED', lesson: { topic: { classId: 'class' } },
    recipients: [recipient], dueAt: new Date('2026-10-02'), cutoffAt: null, allowLateSubmission: false,
    allowResubmit: true, maxAttempts: 3 };
  beforeEach(() => jest.useFakeTimers().setSystemTime(now));
  afterEach(() => jest.useRealTimers());

  it('allows settled work and checks Term and whole-Year scopes', async () => {
    const { db, close } = setup();
    await expect(close(true)).resolves.toBeUndefined();
    expect(db.assignment.findMany).toHaveBeenCalledWith(expect.objectContaining({ where: { OR: [
      { termId: { in: ['term'] } }, { lesson: { topic: { schoolClass: { academicYearId: { in: ['year'] } } } } },
    ] } }));
    expect(db.attendanceSession.count).toHaveBeenCalledWith({ where: {
      OR: [{ termId: { in: ['term'] } }, { classId: { in: ['class'] } }], status: { not: 'FINALIZED' },
    } });
  });
  it.each(['WAITING_FOR_GRADING', 'GRADED_DRAFT'])('blocks %s work even on archived/deleted sources', async () => {
    const { db, close } = setup();
    db.assignment.findMany.mockResolvedValue([{ ...assignment, status: 'ARCHIVED', deletedAt: now }]);
    db.submission.count.mockResolvedValue(1);
    await expect(close()).rejects.toThrow('chưa chấm hoặc chưa trả');
    expect(db.submission.count).toHaveBeenCalledWith({ where: { assignmentId: { in: ['assignment'] }, status: { not: 'RETURNED' } } });
  });
  it.each([
    { dueAt: new Date('2026-10-04') },
    { allowLateSubmission: true, cutoffAt: null },
    { allowLateSubmission: true, cutoffAt: new Date('2026-10-04') },
    { recipients: [{ ...recipient, learningOverride: { dueAt: '2026-10-04T00:00:00Z', cutoffAt: '2026-10-05T00:00:00Z' } }] },
  ])('blocks receiving work or a future personal deadline: %j', async (change) => {
    const { db, close } = setup(); db.assignment.findMany.mockResolvedValue([{ ...assignment, ...change }]);
    await expect(close()).rejects.toThrow('đang/sắp nhận bài');
  });
  it.each([
    {}, { status: 'DRAFT' }, { status: 'ARCHIVED' },
    { dueAt: new Date('2026-10-04'), recipients: [{ ...recipient, excusedAt: now }] },
    { dueAt: new Date('2026-10-04'), recipients: [{ ...recipient, lastAttemptNumber: 3 }] },
    { dueAt: new Date('2026-10-04'), allowResubmit: false, recipients: [{ ...recipient, lastAttemptNumber: 1 }] },
  ])('does not require new work from expired/excused/exhausted sources: %j', async (change) => {
    const { db, close } = setup(); db.assignment.findMany.mockResolvedValue([{ ...assignment, ...change }]);
    await expect(close()).resolves.toBeUndefined();
  });
  it('does not restore old obligations after withdrawal or re-enrollment', async () => {
    const { db, close } = setup(); db.assignment.findMany.mockResolvedValue([{ ...assignment, dueAt: new Date('2026-10-04') }]);
    db.classStudentEnrollment.findMany.mockResolvedValue([]);
    await expect(close()).resolves.toBeUndefined();
    db.classStudentEnrollment.findMany.mockResolvedValue([{ id: 'enrollment', classId: 'class', studentId: 'student', joinedAt: now }]);
    await expect(close()).resolves.toBeUndefined();
  });
  it.each(['DRAFT', 'OPEN', 'REOPENED'])('blocks an unfinalized Attendance session (%s)', async () => {
    const { db, close } = setup(); db.attendanceSession.count.mockResolvedValue(1);
    await expect(close()).rejects.toThrow('điểm danh chưa chốt');
  });
  it('blocks pending/republication grades, including zero scores and archived items', async () => {
    const { db, close } = setup(); db.gradeItem.findMany.mockResolvedValue([{ id: 'grade' }]);
    db.studentGrade.count.mockResolvedValue(1);
    await expect(close()).rejects.toThrow('kết quả điều chỉnh chưa trả');
    expect(db.studentGrade.count).toHaveBeenCalledWith({ where: { gradeItemId: { in: ['grade'] }, OR: [
      { publicationStatus: { not: 'PUBLISHED' } }, { publishedAt: null }, { publishedAt: { isSet: false } },
    ] } });
  });
  it('blocks unreturned Exam results independently of grading completion', async () => {
    const { db, close } = setup(); db.exam.findMany.mockResolvedValue([{ id: 'exam', published: false, resultStatus: 'UNPUBLISHED' }]);
    db.examAttempt.count.mockResolvedValueOnce(0).mockResolvedValueOnce(1);
    await expect(close()).rejects.toThrow('kết quả bài kiểm tra chưa trả');
  });
  it('blocks unpublished teacher feedback', async () => {
    const { db, close } = setup(); db.exam.findMany.mockResolvedValue([{ id: 'exam', published: false, resultStatus: 'PUBLISHED' }]);
    db.examStudentTeacherReview.count.mockResolvedValue(1);
    await expect(close()).rejects.toThrow('nhận xét bài kiểm tra chưa trả');
  });
  it('parent archive cannot conceal unfinished submissions', async () => {
    const { db, archive } = setup(); db.assignment.findMany.mockResolvedValue([{ id: 'assignment' }]);
    db.submission.count.mockResolvedValue(1);
    await expect(archive()).rejects.toThrow('trả bài tập');
  });
  it('parent archive cannot conceal unfinished Exam attempts/results', async () => {
    const { db, archive } = setup(); db.exam.findMany.mockResolvedValue([{ id: 'exam', resultStatus: 'UNPUBLISHED' }]);
    db.examAttempt.count.mockResolvedValueOnce(0).mockResolvedValueOnce(1);
    await expect(archive()).rejects.toThrow('trả kết quả');
  });
  it('membership interval requires an explicit grant after rejoining', () => {
    const rejoined = { id: 'enrollment', joinedAt: now };
    expect(recipientCoversMembership(recipient, rejoined)).toBe(false);
    expect(recipientCoversMembership({ ...recipient, learningOverride: { grantedAt: now.toISOString() } }, rejoined)).toBe(true);
    expect(recipientCoversMembership({ ...recipient, enrollmentId: null }, rejoined)).toBe(false);
    expect(recipientCoversMembership(recipient, null)).toBe(false);
  });
});
