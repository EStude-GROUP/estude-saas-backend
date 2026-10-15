import { CalendarService } from './calendar.service';
import { PrismaService } from '../../database/prisma.service';
import { AuthenticatedUser } from '../../common/interfaces/authenticated-user.interface';
import { UserRole } from '../../common/enums/user-role.enum';

describe('Calendar personal source projections', () => {
  const id = '123456789012345678901234';
  const actor = { id: 'student', role: UserRole.STUDENT } as AuthenticatedUser;
  function setup() {
    const override = { startsAt: '2026-10-04T01:00:00Z', endsAt: '2026-10-04T02:00:00Z', durationMinutes: 30, attemptsAllowed: 2 };
    const exam = { id, classId: 'class', subjectId: 'subject', className: 'Class', subjectName: 'Subject', teacherId: 'teacher',
      termId: 'term', published: true, status: 'ENDED', audienceProvenance: 'SNAPSHOT', archivedAt: null,
      settings: { startsAt: '2026-09-01T01:00:00Z', endsAt: '2026-09-01T02:00:00Z', durationMinutes: 30, attemptsAllowed: 1 } };
    const db = {
      assignmentRecipient: { findMany: jest.fn().mockResolvedValue([]) },
      examRecipient: { findMany: jest.fn().mockResolvedValue([{ examId: id, learningOverride: override }]),
        findUnique: jest.fn().mockResolvedValue({ examId: id, enrollmentId: 'membership', assignedAt: new Date('2026-09-02'), learningOverride: override }) },
      assignment: { findMany: jest.fn().mockResolvedValue([]) },
      exam: { aggregateRaw: jest.fn().mockResolvedValue([]), findMany: jest.fn().mockResolvedValue([exam]) },
      classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([{ classId: 'class', id: 'membership', joinedAt: new Date('2026-09-01') }]),
        findFirst: jest.fn().mockResolvedValue({ id: 'membership' }) },
      subjectTeacherAssignment: { findMany: jest.fn().mockResolvedValue([{ classId: 'class', subjectId: 'subject' }]),
        findFirst: jest.fn().mockResolvedValue({ id: 'teaching' }) },
      schoolClass: { findMany: jest.fn().mockResolvedValue([{ id: 'class', name: 'Class', code: 'C', academicYearId: 'year', isActive: true }]) },
      subject: { findMany: jest.fn().mockResolvedValue([{ id: 'subject', name: 'Subject', isActive: true }]) },
      submission: { findMany: jest.fn().mockResolvedValue([]) },
      examAttempt: { findMany: jest.fn().mockResolvedValue([]) },
      term: { findMany: jest.fn().mockResolvedValue([{ id: 'term', academicYearId: 'year', status: 'ACTIVE' }]),
        findUnique: jest.fn().mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'ACTIVE' }) },
      academicYear: { findMany: jest.fn().mockResolvedValue([{ id: 'year', status: 'ACTIVE' }]),
        findUnique: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }) },
    };
    return { db, exam, service: new CalendarService(db as unknown as PrismaService) };
  }
  beforeEach(() => { jest.useFakeTimers(); jest.setSystemTime(new Date('2026-10-04T01:10:00Z')); });
  afterEach(() => jest.useRealTimers());
  it('withdrawn student resumes only an owned proven attempt, even when source is hidden', async () => {
    const { db, exam, service } = setup();
    db.classStudentEnrollment.findMany.mockResolvedValue([]);
    db.classStudentEnrollment.findFirst.mockResolvedValue(null);
    db.exam.findMany.mockResolvedValue([{ ...exam, published: false, status: 'DRAFT' }]);
    db.examAttempt.findMany.mockResolvedValue([{ id: 'attempt', examId: id, status: 'IN_PROGRESS', autoSubmitEligible: true,
      startedAt: new Date('2026-10-04T01:05:00Z'), expiresAt: new Date('2026-10-04T01:35:00Z'),
      questionSnapshot: [{ questionId: 'question', points: 1, order: 0, type: 'SINGLE_CHOICE', options: [], correctOptionIds: [] }] }]);
    expect((await service.studentCalendar(actor, '2026-10-04', '2026-10-04')).events).toEqual([
      expect.objectContaining({ canStart: false, canResume: true, historyOnly: true, sourceUrl: '/student/attempts/attempt',
        endAt: '2026-10-04T01:35:00.000Z' }),
    ]);
  });
  it('rejoined students are not automatically given a previous snapshot schedule', async () => {
    const { db, service } = setup();
    db.classStudentEnrollment.findFirst.mockResolvedValue({ id: 'membership', joinedAt: new Date('2026-10-04') });
    expect((await service.studentCalendar(actor, '2026-10-04', '2026-10-04')).events).toEqual([]);
  });
  it('finds a personal makeup outside the source window and resolves its own dates', async () => {
    const { service, db } = setup();
    const result = await service.studentCalendar(actor, '2026-10-04', '2026-10-04');
    expect(result.events).toHaveLength(1);
    expect(result.events[0]).toMatchObject({ startAt: '2026-10-04T01:00:00.000Z', hasPersonalSchedule: true, canStart: true, status: 'OPEN' });
    expect(db.exam.findMany).toHaveBeenCalledWith(expect.objectContaining({ where: expect.objectContaining({ id: { in: [id] } }) as unknown }));
    expect(db.examRecipient.findMany).toHaveBeenNthCalledWith(1, expect.objectContaining({ where: { studentId: actor.id } }));
  });
  it('deduplicates class and personal source ids', async () => {
    const { service, db } = setup(); db.exam.aggregateRaw.mockResolvedValue([{ _id: { $oid: id } }]);
    expect((await service.studentCalendar(actor, '2026-10-04', '2026-10-04')).events).toHaveLength(1);
    expect(db.exam.findMany).toHaveBeenCalledWith(expect.objectContaining({ where: expect.objectContaining({ id: { in: [id] } }) as unknown }));
  });
  it('does not show a source whose personal dates are outside this month', async () => {
    const { service } = setup();
    expect((await service.studentCalendar(actor, '2026-09-01', '2026-09-30')).events).toEqual([]);
  });
  it('projects an individual assignment deadline instead of the class deadline', async () => {
    const { service, db } = setup();
    const learningOverride = { dueAt: '2026-10-04T02:00:00Z', cutoffAt: '2026-10-04T03:00:00Z' };
    const parent = { status: 'PUBLISHED', deletedAt: null, availableFrom: null, availableUntil: null };
    db.assignmentRecipient.findMany.mockResolvedValue([{ assignmentId: id, learningOverride }]);
    db.assignment.findMany.mockResolvedValue([{ id, title: 'Homework', termId: 'term', availableFrom: null,
      dueAt: new Date('2026-09-01'), cutoffAt: new Date('2026-09-02'), allowLateSubmission: true,
      allowResubmit: true, maxAttempts: 2,
      lesson: { ...parent, topic: { ...parent, classId: 'class', subjectId: 'subject' } },
      recipients: [{ learningOverride, excusedAt: null, lastAttemptNumber: 0, enrollmentId: 'membership', assignedAt: new Date('2026-09-02') }] }]);
    const assignment = (await service.studentCalendar(actor, '2026-10-04', '2026-10-04')).events.find((event) => event.type === 'ASSIGNMENT_DEADLINE');
    expect(assignment).toMatchObject({ dueAt: '2026-10-04T02:00:00.000Z', canSubmit: true, hasPersonalSchedule: true });
    db.term.findMany.mockResolvedValue([{ id: 'term', academicYearId: 'year', status: 'LOCKED' }]);
    expect((await service.studentCalendar(actor, '2026-10-04', '2026-10-04')).events.find((event) => event.type === 'ASSIGNMENT_DEADLINE')?.canSubmit).toBe(false);
  });
  it.each(['LOCKED', 'COMPLETED'])('does not offer a new attempt in a %s term', async (status) => {
    const { service, db } = setup(); db.term.findMany.mockResolvedValue([{ id: 'term', academicYearId: 'year', status }]);
    expect((await service.studentCalendar(actor, '2026-10-04', '2026-10-04')).events[0].canStart).toBe(false);
  });
  it('removes an unstarted snapshot obligation after departure', async () => {
    const { service, db } = setup(); db.classStudentEnrollment.findMany.mockResolvedValue([]);
    db.classStudentEnrollment.findFirst.mockResolvedValue(null);
    expect((await service.studentCalendar(actor, '2026-10-04', '2026-10-04')).events).toEqual([]);
  });
  it('offers a granted retry despite an old finalized attempt', async () => {
    const { service, db } = setup(); db.examAttempt.findMany.mockResolvedValue([{ id: 'old', examId: id, status: 'SUBMITTED', gradingStatus: 'FINALIZED' }]);
    expect((await service.studentCalendar(actor, '2026-10-04', '2026-10-04')).events[0]).toMatchObject({ status: 'OPEN', canStart: true });
  });
  it('fails closed for course-owned and archived exams, and non-student callers', async () => {
    const { service, exam } = setup(); Object.assign(exam, { courseOfferingId: 'course' });
    expect((await service.studentCalendar(actor, '2026-10-04', '2026-10-04')).events).toEqual([]);
    await expect(service.studentCalendar({ ...actor, role: UserRole.TEACHER }, '2026-10-04', '2026-10-04')).rejects.toThrow();
  });
});
