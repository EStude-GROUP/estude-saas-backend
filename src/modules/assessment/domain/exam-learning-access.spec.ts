import { Prisma } from '@prisma/client';
import { currentExamLearning, hasExamContinuationProof } from './exam-learning-access';

describe('Exam current learning versus continuation evidence', () => {
  const now = new Date('2026-10-03T09:00:00Z');
  const exam = { id: 'exam', classId: 'class', subjectId: 'subject', termId: 'term',
    published: true, status: 'ONGOING', audienceProvenance: 'SNAPSHOT' };
  function setup() {
    const db = {
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment', joinedAt: new Date('2026-09-01') }),
        updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
      subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ id: 'teaching' }), updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
      examRecipient: { findUnique: jest.fn().mockResolvedValue({ enrollmentId: 'enrollment', assignedAt: new Date('2026-09-02') }) },
      term: { findUnique: jest.fn().mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'ACTIVE' }), updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
      academicYear: { findUnique: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }), updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
      lesson: { findUnique: jest.fn().mockResolvedValue({ id: 'lesson', topicId: 'topic', status: 'PUBLISHED',
        topic: { id: 'topic', classId: 'class', subjectId: 'subject', status: 'PUBLISHED' } }), update: jest.fn() },
      classTopic: { update: jest.fn() },
    };
    const tx = db as unknown as Prisma.TransactionClient;
    return { db, learn: (change = {}, touch = false) => currentExamLearning(tx, { ...exam, ...change }, 'student', now, touch) };
  }
  it('checks current context and touches shared academic/membership/content locks on start', async () => {
    const { db, learn } = setup(); await expect(learn({ lessonId: 'lesson' }, true)).resolves.toBe(true);
    for (const table of [db.term, db.academicYear, db.classStudentEnrollment, db.subjectTeacherAssignment])
      expect(table.updateMany).toHaveBeenCalledTimes(1);
    expect(db.lesson.update).toHaveBeenCalledTimes(1);
    expect(db.classTopic.update).toHaveBeenCalledTimes(1);
  });
  it.each([{ published: false }, { status: 'DRAFT' }, { status: 'ARCHIVED' }, { archivedAt: now },
    { deletedAt: now }, { courseOfferingId: 'course' }])('denies new learning for unavailable source: %j', async (change) => {
    await expect(setup().learn(change)).resolves.toBe(false);
  });
  it('recipient alone is never current membership, including a snapshot audience', async () => {
    const { db, learn } = setup(); db.classStudentEnrollment.findFirst.mockResolvedValue(null);
    await expect(learn()).resolves.toBe(false);
  });
  it('a missing recipient is not reconstructed from the current roster', async () => {
    const { db, learn } = setup(); db.examRecipient.findUnique.mockResolvedValue(null);
    await expect(learn()).resolves.toBe(false);
  });
  it('reactivating the same enrollment does not restore an old grant; explicit makeup does', async () => {
    const { db, learn } = setup(); db.classStudentEnrollment.findFirst.mockResolvedValue({ id: 'enrollment', joinedAt: now });
    await expect(learn()).resolves.toBe(false);
    db.examRecipient.findUnique.mockResolvedValue({ enrollmentId: 'enrollment', assignedAt: new Date('2026-09-02'), learningOverride: { grantedAt: now.toISOString() } });
    await expect(learn()).resolves.toBe(true);
  });
  it.each(['DRAFT', 'ARCHIVED'])('hidden parent (%s) blocks new learning', async (status) => {
    const { db, learn } = setup(); db.lesson.findUnique.mockResolvedValue({ id: 'lesson', status: 'PUBLISHED',
      topic: { classId: 'class', subjectId: 'subject', status } });
    await expect(learn({ lessonId: 'lesson' })).resolves.toBe(false);
  });
  it('future opening and an expired parent window block new learning', async () => {
    const { db, learn } = setup(); db.lesson.findUnique.mockResolvedValue({ id: 'lesson', status: 'PUBLISHED', availableFrom: new Date(now.getTime() + 1),
      topic: { classId: 'class', subjectId: 'subject', status: 'PUBLISHED' } });
    await expect(learn({ lessonId: 'lesson' })).resolves.toBe(false);
  });
  it('lost membership lock aborts before touching parent content', async () => {
    const { db, learn } = setup(); db.classStudentEnrollment.updateMany.mockResolvedValue({ count: 0 });
    await expect(learn({ lessonId: 'lesson' }, true)).rejects.toThrow('Quyền học');
    expect(db.classTopic.update).not.toHaveBeenCalled();
  });
  it.each(['LOCKED', 'COMPLETED'])('Term %s blocks new learning without granting historical permissions', async (status) => {
    const { db, learn } = setup(); db.term.findUnique.mockResolvedValue({ academicYearId: 'year', status });
    await expect(learn()).resolves.toBe(false);
    await expect(learn({}, true)).rejects.toThrow('đã khóa/kết thúc');
  });
  it('continuation requires server expiry AND a complete grading snapshot, independent of current membership', () => {
    const proof = { autoSubmitEligible: true, startedAt: now, expiresAt: new Date(now.getTime() + 60000),
      questionSnapshot: [{ questionId: 'question', points: 1, order: 0, type: 'SINGLE_CHOICE', options: [], correctOptionIds: [] }] };
    expect(hasExamContinuationProof(proof)).toBe(true);
    for (const change of [{ autoSubmitEligible: null }, { expiresAt: null }, { expiresAt: now },
      { questionSnapshot: [] }, { questionSnapshot: [{ questionId: 'question' }] }])
      expect(hasExamContinuationProof({ ...proof, ...change })).toBe(false);
  });
});
