import { BadRequestException, ConflictException, NotFoundException } from '@nestjs/common';
import { Assignment, AssignmentRecipient, Submission } from '@prisma/client';
import { createHash } from 'node:crypto';
import { PrismaService } from '../../../database/prisma.service';
import { UserRole } from '../../../common/enums/user-role.enum';
import { UserStatus } from '../../../common/enums/user-status.enum';
import { AuthenticatedUser } from '../../../common/interfaces/authenticated-user.interface';
import { ContentService } from '../../academic-data/application/services/content.service';
import { S3StorageService } from '../../academic-data/infrastructure/s3-storage.service';
import { AssignmentService } from './assignment.service';
import { UnifiedGradebookService } from '../../academic-data/application/services/unified-gradebook.service';

const actor = (role: UserRole, id: string): AuthenticatedUser => ({
  id,
  role,
  accountName: id,
  sessionId: 'session',
  status: UserStatus.ACTIVE,
});
const teacher = actor(UserRole.TEACHER, 'teacher-b');
const student = actor(UserRole.STUDENT, 'student');
function calledData(mock: jest.Mock) {
  return (mock.mock.calls as unknown as Array<[{ data: Record<string, unknown> }]>)[0][0].data;
}
function setup() {
  const now = new Date('2026-10-01T09:00:00Z');
  const row: Assignment = { assessmentPurpose: null,
    id: 'assignment',
    courseOfferingId: null,
    lessonId: 'lesson',
    termId: 'term',
    title: 'Homework',
    description: '',
    instructions: 'Answer',
    status: 'PUBLISHED',
    submissionType: 'TEXT_AND_FILE',
    maxScore: 10,
    requiredForCompletion: true,
    completionRule: 'SUBMITTED',
    passingScore: null,
    availableFrom: new Date('2026-10-01T08:00:00Z'),
    dueAt: new Date('2026-10-01T10:00:00Z'),
    cutoffAt: new Date('2026-10-01T11:00:00Z'),
    allowLateSubmission: true,
    allowResubmit: true,
    maxAttempts: 3,
    createdBy: 'teacher-a',
    publishedAt: now,
    publishedSnapshot: {
      title: 'Published homework',
      instructions: 'Published answer',
      maxScore: 10,
    },
    revision: 0,
    createdAt: now,
    updatedAt: now,
    deletedAt: null,
  };
  const recipient: AssignmentRecipient = {
    id: 'recipient',
    assignmentId: row.id,
    studentId: student.id,
    enrollmentId: 'enrollment',
    studentName: 'Student',
    studentAccount: 'student',
    assignedAt: now,
    lastAttemptNumber: 0,
    excusedAt: null,
    excusedBy: null,
    excuseReason: '',
    learningOverride: null,
    revision: 0,
  };
  const attempt: Submission & { files: [] } = {
    id: 'attempt',
    assignmentId: row.id,
    studentId: student.id,
    attemptNumber: 1,
    idempotencyKey: 'network_retry_key_1',
    payloadHash: '',
    status: 'WAITING_FOR_GRADING',
    submittedAt: now,
    isLate: false,
    textContent: 'Answer',
    maxScore: 10,
    assignmentSnapshot: {},
    score: null,
    feedback: '',
    gradedAt: null,
    gradedBy: null,
    returnedScore: null,
    returnedFeedback: null,
    returnedAt: null,
    returnedBy: null,
    revision: 0,
    createdAt: now,
    updatedAt: now,
    files: [],
  };
  const lesson = {
    id: 'lesson',
    topicId: 'topic',
    status: 'PUBLISHED',
    deletedAt: null,
    availableFrom: null,
    availableUntil: null,
    topic: {
      id: 'topic',
      classId: 'class',
      subjectId: 'subject',
      status: 'PUBLISHED',
      deletedAt: null,
      availableFrom: null,
      availableUntil: null,
    },
  };
  const content = {
    authorizeTeacherLesson: jest.fn().mockImplementation((user: AuthenticatedUser) => {
      if (![UserRole.TEACHER, UserRole.ADMIN].includes(user.role) || user.id === 'other')
        throw new NotFoundException();
      return Promise.resolve(lesson);
    }),
    authorizeStudentLesson: jest.fn().mockImplementation((id: string) => {
      if (id !== student.id || lesson.status !== 'PUBLISHED' || lesson.topic.status !== 'PUBLISHED')
        throw new NotFoundException();
      return Promise.resolve(lesson);
    }),
  };
  const db = {
    assignment: {
      findFirst: jest.fn().mockResolvedValue(row),
      findMany: jest.fn().mockResolvedValue([row]),
      create: jest.fn().mockImplementation(({ data }: { data: object }) => ({
        ...row,
        publishedAt: null,
        ...data,
      })),
      update: jest.fn().mockImplementation(({ data }: { data: object }) => ({ ...row, ...data })),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }),
    },
    assignmentRecipient: {
      findUnique: jest.fn().mockResolvedValue(recipient),
      findMany: jest.fn().mockResolvedValue([recipient]),
      create: jest.fn(),
      update: jest
        .fn()
        .mockImplementation(({ data }: { data: object }) => ({ ...recipient, ...data })),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }),
    },
    submission: {
      findUnique: jest.fn().mockResolvedValue(null),
      findUniqueOrThrow: jest.fn().mockResolvedValue(attempt),
      findMany: jest.fn().mockResolvedValue([]),
      create: jest
        .fn()
        .mockImplementation(({ data }: { data: object }) => ({ ...attempt, ...data })),
      update: jest
        .fn()
        .mockImplementation(({ data }: { data: object }) => ({ ...attempt, ...data })),
      count: jest.fn().mockResolvedValue(0),
    },
    submissionFile: {
      create: jest.fn(),
      findMany: jest.fn().mockResolvedValue([]),
      findUnique: jest.fn().mockResolvedValue(null),
      findFirst: jest.fn().mockResolvedValue(null),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }),
    },
    schoolClass: {
      findUnique: jest.fn().mockResolvedValue({
        id: 'class',
        academicYearId: 'year',
        isActive: true,
        deletedAt: null,
      }),
      findUniqueOrThrow: jest.fn().mockResolvedValue({ id: 'class', academicYearId: 'year' }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }),
    },
    term: {
      findFirst: jest
        .fn()
        .mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'ACTIVE' }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }),
      findMany: jest.fn().mockResolvedValue([]),
    },
    academicYear: {
      findFirst: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }),
    },
    lesson: { updateMany: jest.fn().mockResolvedValue({ count: 1 }), update: jest.fn().mockResolvedValue({}) },
    classTopic: { updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    classStudentEnrollment: {
      findFirst: jest.fn().mockResolvedValue({ id: 'enrollment', student: { fullName: 'Student', accountName: 'student' } }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }),
      findMany: jest.fn().mockResolvedValue([]),
      update: jest.fn(),
    },
    subjectTeacherAssignment: { updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    gradeRecordAudit: { create: jest.fn(), findMany: jest.fn().mockResolvedValue([]) },
    notification: { create: jest.fn() },
    user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Teacher B' }) },
    $transaction: jest.fn(),
  };
  db.$transaction.mockImplementation((work: (tx: typeof db) => Promise<unknown>) => work(db));
  const storage = {
    assertPrivateSubmissionStorage: jest.fn(),
    assertObjectPrivate: jest.fn(),
    createDownloadUrl: jest.fn().mockResolvedValue('private-download'),
    deleteObject: jest.fn(),
  };
  const clock = { now: () => now };
  const service = new AssignmentService(
    db as unknown as PrismaService,
    content as unknown as ContentService,
    storage as unknown as S3StorageService,
    clock,
  );
  return { service, db, row, recipient, attempt, lesson, content, storage, clock, now };
}

describe('Assignment service business safety', () => {
  const extension = { revision: 0, dueAt: '2026-10-02T10:00:00Z', cutoffAt: '2026-10-02T11:00:00Z', reason: 'Medical extension' };
  function extensionSetup() {
    const result = setup();
    result.db.term.findFirst.mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'ACTIVE',
      startsAt: new Date('2026-09-01'), endsAt: new Date('2026-12-31') });
    return result;
  }
  it('grants an audited personal extension without editing class deadlines', async () => {
    const { service, db, row } = extensionSetup();
    expect(await service.grantException(teacher, row.id, student.id, extension)).toMatchObject({ assignmentRevision: 1 });
    expect(db.assignmentRecipient.update).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({
      learningOverride: expect.objectContaining({ dueAt: new Date(extension.dueAt).toISOString(), grantedBy: teacher.id }) as unknown }) as unknown }));
    expect(row.dueAt?.toISOString()).toBe('2026-10-01T10:00:00.000Z');
    expect(db.gradeRecordAudit.create).toHaveBeenCalled();
  });
  it('accepts submission on the personal deadline while the class cutoff has already passed', async () => {
    const { service, db, row, recipient } = setup();
    row.availableFrom = new Date('2026-09-29T08:00:00Z'); row.dueAt = new Date('2026-09-30T08:00:00Z');
    row.cutoffAt = new Date('2026-09-30T09:00:00Z'); row.allowLateSubmission = false;
    recipient.learningOverride = { dueAt: '2026-10-02T10:00:00Z', cutoffAt: '2026-10-02T11:00:00Z' };
    expect((await service.studentDetail(student, row.id)).canSubmit).toBe(true);
    await service.submit(student, row.id, { idempotencyKey: 'individual_extension_1', textContent: 'My answer' });
    expect(db.submission.create).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({ isLate: false }) as unknown }));
    expect(row.cutoffAt.toISOString()).toBe('2026-09-30T09:00:00.000Z');
  });
  it('adds a late enrollee explicitly without rebuilding the snapshot audience', async () => {
    const { service, db, row } = extensionSetup(); db.assignmentRecipient.findUnique.mockResolvedValue(null);
    await service.grantException(teacher, row.id, student.id, extension);
    expect(db.assignmentRecipient.create).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({ studentId: student.id, enrollmentId: 'enrollment' }) as unknown }));
    expect(db.classStudentEnrollment.findMany).not.toHaveBeenCalled();
  });
  it.each(['LOCKED', 'COMPLETED'])('rejects personal extensions in %s terms', async (status) => {
    const { service, db, row } = extensionSetup(); db.term.findFirst.mockResolvedValue({ id: 'term', academicYearId: 'year', status });
    await expect(service.grantException(teacher, row.id, student.id, extension)).rejects.toThrow();
    expect(db.assignmentRecipient.update).not.toHaveBeenCalled();
  });
  it('rejects stale versions, withdrawn and excused students, and dates outside the term', async () => {
    const { service, db, row, recipient } = extensionSetup();
    await expect(service.grantException(teacher, row.id, student.id, { ...extension, revision: 9 })).rejects.toThrow();
    db.classStudentEnrollment.findFirst.mockResolvedValue(null);
    await expect(service.grantException(teacher, row.id, student.id, extension)).rejects.toThrow();
    db.classStudentEnrollment.findFirst.mockResolvedValue({ id: 'enrollment', student: { fullName: 'Student', accountName: 'student' } });
    recipient.excusedAt = new Date();
    await expect(service.grantException(teacher, row.id, student.id, extension)).rejects.toThrow();
    recipient.excusedAt = null;
    await expect(service.grantException(teacher, row.id, student.id, { ...extension, cutoffAt: '2027-01-02T11:00:00Z' })).rejects.toThrow();
    expect(db.assignmentRecipient.update).not.toHaveBeenCalled();
  });
  it('syncs draft and returned zero to the canonical grade inside the source transaction', async () => {
    const { db, content, storage, clock, attempt } = setup();
    const item = { id: 'item', gradebookId: 'book', sourceType: 'ASSIGNMENT',
      sourceId: 'assignment', maxScore: 10 };
    const grades = { ensureSourceItem: jest.fn().mockResolvedValue(item),
      setGrade: jest.fn().mockResolvedValue({}) };
    const service = new AssignmentService(db as unknown as PrismaService,
      content as unknown as ContentService, storage as unknown as S3StorageService,
      clock, grades as unknown as UnifiedGradebookService);
    db.submission.findUnique.mockResolvedValue(attempt);
    await service.grade(teacher, attempt.id, { score: 0, feedback: 'Zero', revision: 0 });
    expect(grades.setGrade).toHaveBeenCalledWith(db, expect.objectContaining({
      item, studentId: student.id, rawScore: 0, publish: false,
      sourceAttemptId: attempt.id,
    }));
    attempt.status = 'GRADED_DRAFT';
    attempt.score = 0;
    attempt.feedback = 'Zero';
    await service.returnGrade(teacher, attempt.id, { revision: 0 });
    expect(grades.setGrade).toHaveBeenCalledWith(db, expect.objectContaining({
      item, studentId: student.id, rawScore: 0, publish: true,
      sourceAttemptId: attempt.id,
    }));
    expect(db.$transaction).toHaveBeenCalledTimes(2);
  });
  it('creates only draft and records the current teacher without overwriting original content creator', async () => {
    const { service, row } = setup();
    expect(
      await service.create(teacher, 'lesson', { title: 'New homework', termId: 'term' }),
    ).toMatchObject({ status: 'DRAFT', createdBy: 'teacher-b', publishedAt: null });
    expect(row.createdBy).toBe('teacher-a');
  });
  it('student direct request cannot see a draft', async () => {
    const { service, row } = setup();
    row.status = 'DRAFT';
    await expect(service.studentDetail(student, row.id)).rejects.toBeInstanceOf(NotFoundException);
  });
  it('student sees published work but not an unreturned draft score', async () => {
    const { service, db, attempt } = setup();
    attempt.score = 8;
    attempt.feedback = 'Secret draft';
    attempt.status = 'GRADED_DRAFT';
    db.submission.findMany.mockResolvedValue([attempt]);
    const result = await service.studentDetail(student, 'assignment');
    expect(result.attempts[0]).toMatchObject({
      score: null,
      feedback: '',
      status: 'WAITING_FOR_GRADING',
    });
    expect(JSON.stringify(result)).not.toContain('Secret draft');
  });
  it('returned zero is a real score and is not confused with no submission', async () => {
    const { service, db, attempt } = setup();
    attempt.returnedAt = new Date();
    attempt.returnedScore = 0;
    attempt.returnedFeedback = 'Returned';
    db.submission.findMany.mockResolvedValue([attempt]);
    expect((await service.studentDetail(student, 'assignment')).attempts[0]).toMatchObject({
      score: 0,
      feedback: 'Returned',
      status: 'RETURNED',
    });
  });
  it('retains old returned result while a correction is still draft', async () => {
    const { service, db, attempt } = setup();
    Object.assign(attempt, {
      returnedAt: new Date(),
      returnedScore: 5,
      returnedFeedback: 'Old',
      score: 9,
      feedback: 'New draft',
      status: 'GRADED_DRAFT',
    });
    db.submission.findMany.mockResolvedValue([attempt]);
    expect((await service.studentDetail(student, 'assignment')).attempts[0]).toMatchObject({
      score: 5,
      feedback: 'Old',
    });
  });
  it('denies a teacher not currently assigned', async () => {
    const { service } = setup();
    await expect(
      service.teacherDetail(actor(UserRole.TEACHER, 'other'), 'assignment'),
    ).rejects.toBeInstanceOf(NotFoundException);
  });
  it('replacement teacher can grade without changing createdBy', async () => {
    const { service, db, attempt, row } = setup();
    db.submission.findUnique.mockResolvedValue(attempt);
    expect(
      await service.grade(teacher, attempt.id, { score: 7, feedback: 'Good', revision: 0 }),
    ).toMatchObject({ score: 7, status: 'GRADED_DRAFT', gradedBy: teacher.id });
    expect(row.createdBy).toBe('teacher-a');
    expect(calledData(db.gradeRecordAudit.create)).toMatchObject({
      sourceType: 'ASSIGNMENT',
      actorId: teacher.id,
      action: 'GRADE_SAVED',
      before: { score: null },
      after: { score: 7 },
    });
  });
  it.each([-1, 11])('backend rejects out-of-range grade %s', async (score) => {
    const { service, db, attempt } = setup();
    db.submission.findUnique.mockResolvedValue(attempt);
    await expect(service.grade(teacher, attempt.id, { score, revision: 0 })).rejects.toBeInstanceOf(
      BadRequestException,
    );
    expect(db.submission.update).not.toHaveBeenCalled();
  });
  it('grade revisions prevent silently overwriting another edit', async () => {
    const { service, db, attempt } = setup();
    db.submission.findUnique.mockResolvedValue(attempt);
    await expect(
      service.grade(teacher, attempt.id, { score: 5, revision: 2 }),
    ).rejects.toBeInstanceOf(ConflictException);
  });
  it('return publishes a separate snapshot and appends shared audit', async () => {
    const { service, db, attempt } = setup();
    attempt.status = 'GRADED_DRAFT';
    attempt.score = 0;
    attempt.feedback = 'Zero earned';
    db.submission.findUnique.mockResolvedValue(attempt);
    expect(await service.returnGrade(teacher, attempt.id, { revision: 0 })).toMatchObject({
      status: 'RETURNED',
      returnedScore: 0,
      returnedFeedback: 'Zero earned',
    });
    expect(calledData(db.gradeRecordAudit.create)).toMatchObject({
      action: 'GRADE_RETURNED',
      after: { score: 0, feedback: 'Zero earned' },
    });
    expect(db.notification.create).toHaveBeenCalled();
  });
  it('cannot return a waiting/ungraded attempt', async () => {
    const { service, db, attempt } = setup();
    db.submission.findUnique.mockResolvedValue(attempt);
    await expect(service.returnGrade(teacher, attempt.id, { revision: 0 })).rejects.toBeInstanceOf(
      ConflictException,
    );
  });
  it('archive keeps all attempts, recipients and files', async () => {
    const { service, db, storage } = setup();
    await service.lifecycle(teacher, 'assignment', { status: 'ARCHIVED', revision: 0 });
    expect(db.submission.update).not.toHaveBeenCalled();
    expect(db.assignmentRecipient.update).not.toHaveBeenCalled();
    expect(storage.deleteObject).not.toHaveBeenCalled();
  });
  it('cannot delete ever-published work', async () => {
    const { service } = setup();
    await expect(service.remove(teacher, 'assignment')).rejects.toBeInstanceOf(ConflictException);
  });
  it('preview does not write or publish', async () => {
    const { service, db, row } = setup();
    row.status = 'DRAFT';
    await service.teacherDetail(teacher, row.id);
    expect(db.assignment.update).not.toHaveBeenCalled();
    expect(db.notification.create).not.toHaveBeenCalled();
  });
  it('forbids cross-academic-year term', async () => {
    const { service, db } = setup();
    db.term.findFirst.mockResolvedValue({ academicYearId: 'other-year', status: 'ACTIVE' });
    await expect(
      service.create(teacher, 'lesson', { title: 'New work', termId: 'other-term' }),
    ).rejects.toBeInstanceOf(BadRequestException);
  });
  it('term lock prevents new work and grade mutation', async () => {
    const { service, db, attempt } = setup();
    db.term.findFirst.mockResolvedValue({ academicYearId: 'year', status: 'LOCKED' });
    db.submission.findUnique.mockResolvedValue(attempt);
    await expect(
      service.create(teacher, 'lesson', { title: 'New work', termId: 'term' }),
    ).rejects.toBeInstanceOf(ConflictException);
    await expect(
      service.grade(teacher, attempt.id, { score: 5, revision: 0 }),
    ).rejects.toBeInstanceOf(ConflictException);
  });
  it('keeps the frozen audience while excluding withdrawn students from new obligations', async () => {
    const { service } = setup();
    const result = await service.teacherDetail(teacher, 'assignment');
    expect(result.summary).toMatchObject({ assigned: 1, notSubmitted: 0, expected: 0, noCurrentAccess: 1, graded: 0 });
    expect(result.recipients[0].latest).toBeNull();
    expect(result.recipients[0].state).toBe('NO_CURRENT_ACCESS');
  });
  it('does not erase missing work already closed before a proven withdrawal', async () => {
    const { service, db, row } = setup();
    db.classStudentEnrollment.findMany.mockResolvedValue([{ id: 'enrollment', studentId: student.id,
      joinedAt: new Date('2026-09-01'), isActive: false, deletedAt: new Date('2026-10-01T12:00:00Z') }]);
    const result = await service.teacherDetail(teacher, row.id);
    expect(result.recipients[0].state).toBe('MISSING');
    expect(result.summary).toMatchObject({ assigned: 1, expected: 1, missing: 1 });
  });
  it('history survives removal/archive without bypassing active submission checks', async () => {
    const { service, content, db, attempt, row } = setup();
    db.submission.findMany.mockResolvedValue([attempt]);
    content.authorizeStudentLesson.mockRejectedValue(new NotFoundException());
    await expect(service.studentDetail(student, row.id)).rejects.toBeInstanceOf(NotFoundException);
    const history = await service.studentDetail(student, row.id, true);
    expect(history.assignment.title).toBe('Published homework');
    expect(history.attempts).toHaveLength(1);
    expect(history.canSubmit).toBe(false);
  });
  it('history cannot expose future or draft-parent work with no own attempt', async () => {
    const { service, content } = setup();
    content.authorizeStudentLesson.mockRejectedValue(new NotFoundException());
    await expect(service.studentDetail(student, 'assignment', true)).resolves.toMatchObject({
      state: 'NO_CURRENT_ACCESS', participationStatus: 'NO_CURRENT_ACCESS', canSubmit: false,
      assignment: { description: '', instructions: '', status: 'HISTORY' }, attempts: [],
    });
  });
  it('published upcoming work has metadata-only preview but cannot submit', async () => {
    const { service, clock, row } = setup();
    clock.now = () => new Date('2026-10-01T07:00:00Z');
    const view = await service.studentDetail(student, row.id);
    expect(view.assignment.title).toBe('Homework');
    expect(view.assignment.instructions).toBe('');
    expect(view.assignment.description).toBe('');
    expect(view.window).toBe('NOT_OPEN');
    expect(view.canSubmit).toBe(false);
    await expect(service.submit(student, row.id, {
      idempotencyKey: 'upcoming_preview_key', textContent: 'Too early',
    })).rejects.toBeInstanceOf(NotFoundException);
  });
  it('a later exemption never erases the fact that work was submitted or graded', async () => {
    const { service, db, recipient, attempt } = setup();
    recipient.excusedAt = new Date();
    attempt.status = 'RETURNED';
    attempt.score = 0;
    attempt.returnedAt = new Date();
    db.submission.findMany.mockResolvedValue([attempt]);
    expect((await service.teacherDetail(teacher, 'assignment')).summary).toMatchObject({
      assigned: 1,
      excused: 1,
      expected: 0,
      submitted: 1,
      expectedSubmitted: 0,
      graded: 1,
      missing: 0,
      notSubmitted: 0,
    });
  });
  it('excused is not missing, not score zero, and cannot submit', async () => {
    const { service, recipient, clock } = setup();
    recipient.excusedAt = new Date();
    clock.now = () => new Date('2026-10-01T12:00:00Z');
    const view = await service.studentDetail(student, 'assignment');
    expect(view.state).toBe('EXCUSED');
    expect(view.attempts).toEqual([]);
    expect(view.canSubmit).toBe(false);
    await expect(
      service.submit(student, 'assignment', {
        idempotencyKey: 'new_submission_key_1',
        textContent: 'Hello',
      }),
    ).rejects.toBeInstanceOf(ConflictException);
  });
  it('same-key network retry returns the existing attempt even after archive', async () => {
    const { service, db, attempt, row } = setup();
    row.status = 'ARCHIVED';
    attempt.payloadHash = createHash('sha256')
      .update(JSON.stringify({ textContent: 'Answer', fileIds: [] }))
      .digest('hex');
    db.submission.findUnique.mockResolvedValue(attempt);
    expect(
      (
        await service.submit(student, row.id, {
          idempotencyKey: attempt.idempotencyKey,
          textContent: 'Answer',
        })
      ).id,
    ).toBe(attempt.id);
    expect(db.submission.create).not.toHaveBeenCalled();
  });
  it('same key with changed content is not an accidental resubmission', async () => {
    const { service, db, attempt } = setup();
    db.submission.findUnique.mockResolvedValue(attempt);
    await expect(
      service.submit(student, 'assignment', {
        idempotencyKey: attempt.idempotencyKey,
        textContent: 'Different',
      }),
    ).rejects.toBeInstanceOf(ConflictException);
  });
  it('submission uses server clock and ignores upload initiation as submittedAt', async () => {
    const { service, db, clock, now } = setup();
    clock.now = () => new Date('2026-10-01T10:00:01Z');
    await service.submit(student, 'assignment', {
      idempotencyKey: 'new_submission_key_1',
      textContent: 'Hello',
    });
    expect(calledData(db.submission.create)).toMatchObject({
      submittedAt: clock.now(),
      isLate: true,
    });
    expect(clock.now()).not.toEqual(now);
  });
  it('archived parent prevents direct submit', async () => {
    const { service, lesson } = setup();
    lesson.topic.status = 'ARCHIVED';
    await expect(
      service.submit(student, 'assignment', {
        idempotencyKey: 'new_submission_key_1',
        textContent: 'Hello',
      }),
    ).rejects.toBeInstanceOf(NotFoundException);
  });
  it('rejects empty submission and attached/unconfirmed/foreign files', async () => {
    const { service } = setup();
    await expect(
      service.submit(student, 'assignment', { idempotencyKey: 'new_submission_key_1' }),
    ).rejects.toBeInstanceOf(BadRequestException);
    await expect(
      service.submit(student, 'assignment', {
        idempotencyKey: 'new_submission_key_1',
        fileIds: ['foreign-file'],
      }),
    ).rejects.toBeInstanceOf(BadRequestException);
  });
  it('another student cannot get private file URL', async () => {
    const { service, db, storage } = setup();
    db.submissionFile.findUnique.mockResolvedValue({
      id: 'file',
      status: 'READY',
      sealedKey: 'private',
      studentId: 'other',
      assignmentId: 'assignment',
    });
    await expect(service.fileAccess(student, 'file')).rejects.toBeInstanceOf(NotFoundException);
    expect(storage.createDownloadUrl).not.toHaveBeenCalled();
  });
  it('does not issue an upload session when storage permits anonymous access', async () => {
    const { service, db, storage } = setup();
    storage.assertPrivateSubmissionStorage.mockRejectedValue(new Error('Storage is public'));
    await expect(
      service.upload(student, 'assignment', {
        fileName: 'answer.pdf',
        contentType: 'application/pdf',
        fileSize: 4,
      }),
    ).rejects.toThrow('Storage is public');
    expect(db.submissionFile.create).not.toHaveBeenCalled();
    expect(db.submission.create).not.toHaveBeenCalled();
  });
  it.each(['TEXT', 'FILE'] as const)('accepts a %s-only submission', async (submissionType) => {
    const { service, db, row } = setup();
    row.submissionType = submissionType;
    const fileIds = submissionType === 'FILE' ? ['ready-file'] : [];
    if (fileIds.length) {
      db.submissionFile.findMany.mockResolvedValue([
        { id: 'ready-file', sealedKey: 'sealed-private-file', size: 4, revision: 0 },
      ]);
    }
    await service.submit(student, row.id, {
      idempotencyKey: 'typed_submission_key_01',
      textContent: submissionType === 'TEXT' ? 'Text answer' : undefined,
      fileIds,
    });
    expect(db.submission.create).toHaveBeenCalledTimes(1);
    expect(db.submissionFile.updateMany).toHaveBeenCalledTimes(fileIds.length);
  });
  it.each(['TEXT', 'FILE'] as const)(
    'rejects wrong content for %s-only work',
    async (submissionType) => {
      const { service, row } = setup();
      row.submissionType = submissionType;
      await expect(
        service.submit(student, row.id, {
          idempotencyKey: 'typed_submission_key_02',
          textContent: 'Text answer',
          fileIds: ['ready-file'],
        }),
      ).rejects.toBeInstanceOf(BadRequestException);
    },
  );
  it('owner can read historical sealed file independently of current enrollment', async () => {
    const { service, db, storage } = setup();
    db.submissionFile.findUnique.mockResolvedValue({
      id: 'file',
      status: 'READY',
      sealedKey: 'private',
      originalName: 'work.pdf',
      studentId: student.id,
      assignmentId: 'assignment',
    });
    expect(await service.fileAccess(student, 'file')).toEqual({
      url: 'private-download',
      expiresIn: 900,
    });
    expect(storage.createDownloadUrl).toHaveBeenCalledWith('private', 'work.pdf', 900);
  });
  it('published scale and attempt limits are immutable', async () => {
    const { service } = setup();
    await expect(
      service.update(teacher, 'assignment', { revision: 0, maxScore: 20 }),
    ).rejects.toBeInstanceOf(ConflictException);
    await expect(
      service.update(teacher, 'assignment', { revision: 0, maxAttempts: 5 }),
    ).rejects.toBeInstanceOf(ConflictException);
  });
});
