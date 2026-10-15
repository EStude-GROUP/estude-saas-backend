import { BadRequestException, ConflictException, ForbiddenException } from '@nestjs/common';
import { AttemptStatus, Difficulty, ExamKind, ExamStatus, Prisma, QuestionType, TeacherReviewStatus } from '@prisma/client';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { PrismaService } from '../../../../database/prisma.service';
import { CreateExamDto } from '../dto/exam.dto';
import { EngagementService } from '../../../engagement/application/services/engagement.service';
import { S3StorageService } from '../../../academic-data/infrastructure/s3-storage.service';
import { AssessmentService } from './assessment.service';
import { UnifiedGradebookService } from '../../../academic-data/application/services/unified-gradebook.service';

const classId = '66c9f848f3512d670b292001';
const subjectId = '66c9f848f3512d670b292002';
const teacherId = '66c9f848f3512d670b292003';
const studentId = '66c9f848f3512d670b292004';
const topicId = '66c9f848f3512d670b292007';
const examId = '66c9f848f3512d670b292005';
const attemptId = '66c9f848f3512d670b292006';
const termId = '66c9f848f3512d670b292010';

function teachingScope() {
  return {
    schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: classId }) },
    subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
    subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ teacherId, classId, subjectId }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
  };
}
function withAudienceMocks(prisma: PrismaService): PrismaService {
  const mock = prisma as unknown as Record<string, Record<string, jest.Mock>>;
  mock.exam ??= {};
  mock.exam.findMany ??= jest.fn().mockResolvedValue([]);
  mock.examRecipient ??= { findUnique: jest.fn().mockResolvedValue(null), findMany: jest.fn().mockResolvedValue([]) };
  mock.examRecipient.findUnique ??= jest.fn().mockResolvedValue(null);
  mock.examRecipient.findMany ??= jest.fn().mockResolvedValue([]);
  mock.examAttempt ??= { findMany: jest.fn().mockResolvedValue([]) };
  mock.examAttempt.findMany ??= jest.fn().mockResolvedValue([]);
  mock.examAttempt.count ??= jest.fn().mockResolvedValue(0);
  mock.examAttempt.findUniqueOrThrow ??= mock.examAttempt.findUnique;
  mock.gradeItem ??= { findUnique: jest.fn().mockResolvedValue(null) };
  mock.studentGrade ??= { count: jest.fn().mockResolvedValue(0) };
  mock.examStudentTeacherReview ??= {};
  mock.examStudentTeacherReview.count ??= jest.fn().mockResolvedValue(0);
  mock.examStudentTeacherReview.findUnique ??= jest.fn().mockResolvedValue(null);
  mock.classStudentEnrollment ??= {};
  mock.classStudentEnrollment.findFirst ??= jest.fn().mockResolvedValue({ id: 'enrollment' });
  mock.classStudentEnrollment.updateMany ??= jest.fn().mockResolvedValue({ count: 1 });
  mock.subjectTeacherAssignment ??= teachingScope().subjectTeacherAssignment;
  mock.subjectTeacherAssignment.findFirst ??= teachingScope().subjectTeacherAssignment.findFirst;
  mock.subjectTeacherAssignment.updateMany ??= jest.fn().mockResolvedValue({ count: 1 });
  mock.term ??= academicScope().term;
  mock.academicYear ??= academicScope().academicYear;
  const transaction = prisma as unknown as { $transaction?: jest.Mock };
  transaction.$transaction ??= jest.fn().mockImplementation((work: (tx: PrismaService) => Promise<unknown>) => work(prisma));
  return prisma;
}
function academicScope() {
  return {
    term: { findUnique: jest.fn().mockResolvedValue({ id: termId, academicYearId: 'year', status: 'ACTIVE' }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    academicYear: { findUnique: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
  };
}

describe('Existing attempt remains independent of new learning access', () => {
  const now = new Date('2026-08-23T08:40:00Z');
  function setup(proof = true) {
    let stored = { id: attemptId, examId, studentId, status: AttemptStatus.IN_PROGRESS,
      startedAt: new Date('2026-08-23T08:30:00Z'), expiresAt: new Date('2026-08-23T09:15:00Z'),
      autoSubmitEligible: proof, revision: 0, updatedAt: now, answers: [],
      questionSnapshot: proof ? [{ questionId: topicId, points: 1, order: 0, type: QuestionType.SINGLE_CHOICE,
        content: 'Original question', options: [{ id: 'a', label: 'A', text: 'Answer' }], correctOptionIds: ['a'] }] : [] };
    const db = {
      ...academicScope(), ...teachingScope(),
      exam: { findUnique: jest.fn().mockResolvedValue({ ...examRecord(), published: false, status: ExamStatus.DRAFT,
        description: 'Hidden new instructions', questions: [{ questionId: topicId, points: 9, order: 0 }] }) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue(null) },
      examAttempt: { findUnique: jest.fn().mockImplementation(() => Promise.resolve(stored)),
        findUniqueOrThrow: jest.fn().mockImplementation(() => Promise.resolve(stored)),
        updateMany: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => { stored = { ...stored, ...data }; return Promise.resolve({ count: 1 }); }) },
      question: { findMany: jest.fn().mockResolvedValue([]) },
    };
    const service = new AssessmentService(withAudienceMocks(db as unknown as PrismaService));
    return { db, service };
  }
  beforeEach(() => jest.useFakeTimers().setSystemTime(now));
  afterEach(() => jest.useRealTimers());
  it('saves after withdrawal and source hide using only the issued attempt', async () => {
    const { db, service } = setup();
    await expect(service.saveAnswer(attemptId, { questionId: topicId, selectedOptionIds: ['a'], flagged: false }, studentId)).resolves.toBeDefined();
    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment -- Jest asymmetric matcher.
    expect(db.examAttempt.updateMany).toHaveBeenCalledWith(expect.objectContaining({ where: expect.objectContaining({ revision: 0 }) }));
  });
  it('submits after withdrawal and hide using the original score snapshot', async () => {
    const { service } = setup();
    await expect(service.submitAttempt(attemptId, studentId, { answers: [{ questionId: topicId, selectedOptionIds: ['a'], essayText: '', flagged: false }] }))
      .resolves.toMatchObject({ status: 'SUBMITTED', score: 1 });
  });
  it('owned history masks new source instructions and uses only original questions', async () => {
    const { service } = setup(); const result = await service.getAttempt(attemptId, studentUser());
    expect(result).toMatchObject({ historyOnly: true, canResume: true, score: null,
      exam: { description: '', questions: [expect.objectContaining({ points: 1 })] } });
  });
  it('legacy without snapshot is not assigned post-withdrawal rights', async () => {
    const { db, service } = setup(false);
    await expect(service.saveAnswer(attemptId, { questionId: topicId, selectedOptionIds: [], flagged: false }, studentId)).rejects.toBeInstanceOf(ForbiddenException);
    expect(db.examAttempt.updateMany).not.toHaveBeenCalled();
    expect(await service.getAttempt(attemptId, studentUser())).toMatchObject({ historyOnly: true, canResume: false, exam: { questions: [] } });
  });
  it.each(['LOCKED', 'UPCOMING'])('even a proven continuation cannot write through %s', async (status) => {
    const { db, service } = setup(); db.term.findUnique.mockResolvedValue({ academicYearId: 'year', status });
    await expect(service.saveAnswer(attemptId, { questionId: topicId, selectedOptionIds: [], flagged: false }, studentId)).rejects.toThrow('đã khóa/kết thúc');
    await expect(service.submitAttempt(attemptId, studentId, { answers: [] })).rejects.toThrow('đã khóa/kết thúc');
    expect(db.examAttempt.updateMany).not.toHaveBeenCalled();
  });
  it('an unrelated student cannot access or continue the attempt', async () => {
    const { db, service } = setup();
    await expect(service.saveAnswer(attemptId, { questionId: topicId, selectedOptionIds: [], flagged: false }, 'outsider')).rejects.toBeInstanceOf(ForbiddenException);
    await expect(service.getAttempt(attemptId, { ...studentUser(), id: 'outsider' })).rejects.toBeInstanceOf(ForbiddenException);
    expect(db.examAttempt.updateMany).not.toHaveBeenCalled();
  });
  it('locked legacy expiry still permits reading owned evidence without finalization', async () => {
    const { db, service } = setup();
    jest.setSystemTime(new Date('2026-08-23T09:20:00Z'));
    db.term.findUnique.mockResolvedValue({ academicYearId: 'year', status: 'LOCKED' });
    await expect(service.getAttempt(attemptId, studentUser())).resolves.toMatchObject({
      status: 'IN_PROGRESS', reviewRequired: true, canResume: false, historyOnly: true,
    });
    expect(db.examAttempt.updateMany).not.toHaveBeenCalled();
  });
  it('a stale scoring version cannot seal an attempt after a concurrent autosave', async () => {
    const { db, service } = setup(); db.examAttempt.updateMany.mockResolvedValue({ count: 0 });
    await expect(service.submitAttempt(attemptId, studentId, { answers: [] })).rejects.toThrow('Câu trả lời vừa thay đổi');
  });
});

describe('Exam deadline and concurrent seal schedules (unit, not Mongo isolation)', () => {
  const deadline = new Date('2026-08-23T09:15:00Z');
  const answer = { questionId: topicId, selectedOptionIds: ['a'], essayText: '', flagged: false };
  function setup() {
    let stored = { id: attemptId, examId, studentId, status: AttemptStatus.IN_PROGRESS,
      startedAt: new Date('2026-08-23T08:30:00Z'), expiresAt: deadline,
      autoSubmitEligible: true, revision: 0, maxScore: 1, updatedAt: new Date(deadline.getTime() - 1000), answers: [],
      questionSnapshot: [{ questionId: topicId, points: 1, order: 0, type: QuestionType.SINGLE_CHOICE,
        options: [{ id: 'a', label: 'A', text: 'Answer' }], correctOptionIds: ['a'] }],
    } as unknown as Prisma.ExamAttemptGetPayload<object>;
    const db = {
      ...academicScope(), ...teachingScope(),
      exam: { findUnique: jest.fn().mockResolvedValue({ ...examRecord(), kind: ExamKind.ASSIGNED_EXAM,
        questions: [{ questionId: topicId, points: 1, order: 0 }] }) },
      examAttempt: {
        findUnique: jest.fn().mockImplementation(() => Promise.resolve({ ...stored })),
        findUniqueOrThrow: jest.fn().mockImplementation(() => Promise.resolve({ ...stored })),
        findMany: jest.fn().mockImplementation(() => Promise.resolve([stored])),
        updateMany: jest.fn().mockImplementation(({ where, data }: { where: { revision: number }; data: Record<string, unknown> }) => {
          if (stored.status !== 'IN_PROGRESS' || stored.revision !== where.revision) return Promise.resolve({ count: 0 });
          stored = { ...stored, ...data, revision: (stored.revision ?? 0) + 1 };
          return Promise.resolve({ count: 1 });
        }),
      },
      gradeItem: { findUnique: jest.fn().mockResolvedValue({ id: 'item', maxScore: 10 }) },
      question: { findMany: jest.fn().mockResolvedValue([]) },
    };
    const grades = { touchOpenTerm: jest.fn().mockResolvedValue(undefined), setGrade: jest.fn().mockResolvedValue({}) };
    const service = new AssessmentService(withAudienceMocks(db as unknown as PrismaService), undefined, undefined, undefined, undefined,
      grades as unknown as UnifiedGradebookService);
    return { db, service, grades, read: () => stored,
      autosave: () => { stored = { ...stored, answers: [answer], revision: (stored.revision ?? 0) + 1 }; } };
  }
  beforeEach(() => jest.useFakeTimers().setSystemTime(new Date(deadline.getTime() - 1)));
  afterEach(() => jest.useRealTimers());

  it.each([0, 1])('at deadline +%i ms ignores unsaved payload and seals only stored answers', async (offset) => {
    const { service, read, grades } = setup(); jest.setSystemTime(new Date(deadline.getTime() + offset));
    await service.submitAttempt(attemptId, studentId, { answers: [answer] });
    expect(read()).toMatchObject({ status: 'SUBMITTED', score: 0, answers: [], submittedAt: deadline, autoSubmitEligible: false });
    expect(grades.setGrade).toHaveBeenCalledTimes(1);
  });
  it('a payload crossing expiry while acquiring the Term lock cannot leak into the stored score', async () => {
    const { service, db, read } = setup();
    db.term.updateMany.mockImplementation(() => { jest.setSystemTime(deadline); return Promise.resolve({ count: 1 }); });
    await service.submitAttempt(attemptId, studentId, { answers: [answer] });
    expect(read()).toMatchObject({ status: 'SUBMITTED', score: 0, answers: [], revision: 1 });
  });
  it('timeout seals the latest autosave, not the snapshot read before waiting for academic locks', async () => {
    const { service, db, read, autosave } = setup();
    db.term.updateMany.mockImplementation(() => { autosave(); jest.setSystemTime(deadline); return Promise.resolve({ count: 1 }); });
    await service.submitAttempt(attemptId, studentId, { answers: [] });
    expect(read()).toMatchObject({ status: 'SUBMITTED', score: 1, answers: [answer], revision: 2 });
    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment -- Jest asymmetric matcher.
    expect(db.examAttempt.updateMany).toHaveBeenCalledWith(expect.objectContaining({ where: expect.objectContaining({ revision: 1 }) }));
  });
  it('before expiry a newer autosave causes conflict instead of accepting a stale manual payload', async () => {
    const { service, db, grades, read, autosave } = setup();
    db.term.updateMany.mockImplementation(() => { autosave(); return Promise.resolve({ count: 1 }); });
    await expect(service.submitAttempt(attemptId, studentId, { answers: [] })).rejects.toThrow('Câu trả lời vừa thay đổi');
    expect(read()).toMatchObject({ status: 'IN_PROGRESS', answers: [answer] });
    expect(db.examAttempt.updateMany).not.toHaveBeenCalled(); expect(grades.setGrade).not.toHaveBeenCalled();
  });
  it('two submissions seal one revision and produce one grade write; terminal replay is read-only', async () => {
    const { service, db, grades, read } = setup();
    let release!: () => void; let readers = 0;
    const barrier = new Promise<void>((resolve) => { release = resolve; });
    db.examAttempt.findUniqueOrThrow.mockImplementation(async () => {
      const snapshot = { ...read() };
      if (++readers <= 2) { if (readers === 2) release(); await barrier; }
      return snapshot;
    });
    const results = await Promise.all([service.submitAttempt(attemptId, studentId, { answers: [answer] }),
      service.submitAttempt(attemptId, studentId, { answers: [answer] })]);
    expect(results.map((row) => row.status)).toEqual(['SUBMITTED', 'SUBMITTED']);
    expect(read().revision).toBe(1); expect(grades.setGrade).toHaveBeenCalledTimes(1);
    const writes = db.term.updateMany.mock.calls.length;
    await service.submitAttempt(attemptId, studentId, { answers: [] });
    expect(db.term.updateMany).toHaveBeenCalledTimes(writes); expect(grades.setGrade).toHaveBeenCalledTimes(1);
  });
  it('save waiting across expiry cannot write an answer', async () => {
    const { service, db, read } = setup();
    db.term.updateMany.mockImplementation(() => { jest.setSystemTime(deadline); return Promise.resolve({ count: 1 }); });
    await expect(service.saveAnswer(attemptId, answer, studentId)).rejects.toThrow('Đã hết thời gian');
    expect(db.examAttempt.updateMany).not.toHaveBeenCalled(); expect(read().answers).toEqual([]);
  });
  it.each(['save', 'submit'] as const)('%s lost to Term closure performs no attempt or grade write', async (operation) => {
    const { service, db, grades } = setup(); db.term.updateMany.mockResolvedValue({ count: 0 });
    await expect(operation === 'save' ? service.saveAnswer(attemptId, answer, studentId)
      : service.submitAttempt(attemptId, studentId, { answers: [answer] })).rejects.toThrow('Học kỳ vừa khóa');
    expect(db.examAttempt.updateMany).not.toHaveBeenCalled(); expect(grades.setGrade).not.toHaveBeenCalled();
  });
});

describe('Returning teacher feedback shares the academic boundary', () => {
  function setup() {
    const db = { ...academicScope(), ...teachingScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(examRecord()) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue(null) },
      examAttempt: { count: jest.fn().mockResolvedValue(1) },
      examStudentTeacherReview: { upsert: jest.fn().mockResolvedValue({ comment: 'Returned feedback', status: 'PUBLISHED' }) },
    };
    return { db, service: new AssessmentService(withAudienceMocks(db as unknown as PrismaService)) };
  }
  it('returns feedback on owned work after the learner has left the class', async () => {
    const { db, service } = setup();
    await expect(service.updateStudentReview(examId, studentId, teacherId, { comment: 'Returned feedback', status: 'PUBLISHED' }))
      .resolves.toMatchObject({ comment: 'Returned feedback', status: 'PUBLISHED' });
    expect(db.term.updateMany).toHaveBeenCalledTimes(1);
    expect(db.academicYear.updateMany).toHaveBeenCalledTimes(1);
  });
  it.each(['LOCKED', 'UPCOMING'])('cannot create/return review work in a %s Term', async (status) => {
    const { db, service } = setup(); db.term.findUnique.mockResolvedValue({ id: termId, academicYearId: 'year', status });
    await expect(service.updateStudentReview(examId, studentId, teacherId, { comment: 'Feedback', status: 'PUBLISHED' })).rejects.toThrow('đã khóa/kết thúc');
    expect(db.examStudentTeacherReview.upsert).not.toHaveBeenCalled();
  });
});

describe('Exam canonical result publication', () => {
  const item = { id: 'item', gradebookId: 'book', sourceType: 'EXAM', sourceId: examId,
    maxScore: 10, status: 'ACTIVE' };
  const attempt = { id: attemptId, examId, studentId, status: AttemptStatus.SUBMITTED,
    gradingStatus: 'FINALIZED', score: 0, maxScore: 10, submittedAt: new Date('2026-08-23T09:00:00Z') };
  type MockDatabase = {
    exam: { findFirst: jest.Mock; findMany: jest.Mock; update: jest.Mock };
    subject: { findUnique: jest.Mock; findFirst: jest.Mock };
    schoolClass: ReturnType<typeof teachingScope>['schoolClass'];
    subjectTeacherAssignment: ReturnType<typeof teachingScope>['subjectTeacherAssignment'];
    gradeItem: { findUnique: jest.Mock };
    examAttempt: { findMany: jest.Mock };
    studentGrade: { findMany: jest.Mock };
    examStudentTeacherReview: { findUnique: jest.Mock };
    gradeRecordAudit: { create: jest.Mock };
    $transaction: jest.Mock;
  };
  let exam: Record<string, unknown>;
  let db: MockDatabase;
  let grades: { touchOpenTerm: jest.Mock; setGrade: jest.Mock };
  let service: AssessmentService;
  beforeEach(() => {
    exam = { ...examRecord(), kind: ExamKind.ASSIGNED_EXAM,
      termId: '66c9f848f3512d670b292010', resultStatus: 'UNPUBLISHED' };
    db = {
      ...teachingScope(),
      exam: { findFirst: jest.fn().mockImplementation(() => Promise.resolve(exam)),
        findMany: jest.fn().mockResolvedValue([]),
        update: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => {
          exam = { ...exam, ...data }; return Promise.resolve(exam);
        }) },
      subject: { findUnique: jest.fn().mockResolvedValue({ id: subjectId }),
        findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      gradeItem: { findUnique: jest.fn().mockResolvedValue(item) },
      examAttempt: { findMany: jest.fn().mockResolvedValue([attempt]) },
      studentGrade: { findMany: jest.fn().mockResolvedValue([]) },
      examStudentTeacherReview: { findUnique: jest.fn().mockResolvedValue(null) },
      gradeRecordAudit: { create: jest.fn().mockResolvedValue({}) },
      $transaction: jest.fn(),
    };
    db.$transaction.mockImplementation((work: (tx: MockDatabase) => Promise<unknown>) => work(db));
    grades = { touchOpenTerm: jest.fn().mockResolvedValue(undefined), setGrade: jest.fn().mockResolvedValue({}) };
    service = new AssessmentService(db as unknown as PrismaService, undefined, undefined, undefined, undefined,
      grades as unknown as UnifiedGradebookService);
  });

  it('publishes a finalized zero only after an explicit teacher action', async () => {
    expect(grades.setGrade).not.toHaveBeenCalled();
    await expect(service.publishExamResults(examId, teacherId)).resolves.toMatchObject({
      publishedStudents: 1, resultStatus: 'PUBLISHED',
    });
    expect(grades.setGrade).toHaveBeenCalledWith(db, expect.objectContaining({
      rawScore: 0, sourceAttemptId: attemptId, publish: true,
    }));
    expect(exam).toMatchObject({ resultStatus: 'PUBLISHED', resultPublishedBy: teacherId });
  });
  it('result return lost to concurrent academic closure returns 409, not an internal error or partial publication', async () => {
    db.$transaction.mockRejectedValue(new Prisma.PrismaClientKnownRequestError('Write conflict', { code: 'P2034', clientVersion: 'test' }));
    await expect(service.publishExamResults(examId, teacherId)).rejects.toBeInstanceOf(ConflictException);
    expect(grades.setGrade).not.toHaveBeenCalled(); expect(db.exam.update).not.toHaveBeenCalled();
  });

  it('does not publish a quarantined exam whose Subject is missing', async () => {
    db.subject.findUnique.mockResolvedValue(null);
    await expect(service.publishExamResults(examId, teacherId)).rejects.toThrow();
    expect(db.$transaction).not.toHaveBeenCalled();
    expect(grades.setGrade).not.toHaveBeenCalled();
  });
  it('publishes the highest finalized score rather than a later lower or incomplete attempt', async () => {
    db.examAttempt.findMany.mockResolvedValue([
      { ...attempt, id: 'best', score: 9 },
      { ...attempt, id: 'later', score: 3, submittedAt: new Date('2026-08-24') },
      { ...attempt, id: 'pending', score: 10, gradingStatus: 'PARTIAL' },
    ]);
    await service.publishExamResults(examId, teacherId);
    expect(grades.setGrade).toHaveBeenCalledWith(db, expect.objectContaining({ rawScore: 9, sourceAttemptId: 'best' }));
  });
  it('does not publish a canonical grade when the Term is locked', async () => {
    grades.touchOpenTerm.mockRejectedValue(new BadRequestException('Term locked'));
    await expect(service.publishExamResults(examId, teacherId)).rejects.toBeInstanceOf(BadRequestException);
    expect(grades.setGrade).not.toHaveBeenCalled();
    expect(db.exam.update).not.toHaveBeenCalled();
  });
  it('does not write grades if the teacher assignment was revoked after the initial authorization', async () => {
    db.subjectTeacherAssignment.updateMany.mockResolvedValue({ count: 0 });
    await expect(service.publishExamResults(examId, teacherId)).rejects.toBeInstanceOf(ForbiddenException);
    expect(grades.setGrade).not.toHaveBeenCalled();
    expect(db.exam.update).not.toHaveBeenCalled();
  });
});

function studentUser() {
  return {
    id: studentId,
    sessionId: 'session-id',
    accountName: 'student',
    role: UserRole.STUDENT,
    status: UserStatus.ACTIVE,
  };
}

function examRecord(settings: Record<string, unknown> = {}) {
  return {
    id: examId,
    termId,
    teacherId,
    title: 'Kiểm tra',
    subjectId,
    subjectName: 'Toán',
    classId,
    className: '12A1',
    topicName: '',
    description: '',
    status: ExamStatus.ONGOING,
    published: true,
    questions: [],
    totalPoints: 0,
    settings: {
      startsAt: '2026-08-23T08:00:00.000Z',
      endsAt: '2026-08-23T10:00:00.000Z',
      durationMinutes: 45,
      attemptsAllowed: 1,
      showScoreImmediately: true,
      ...settings,
    },
    createdAt: new Date(),
    updatedAt: new Date(),
    deletedAt: null,
  };
}

function examInput(overrides: Partial<CreateExamDto> = {}): CreateExamDto {
  return {
    title: 'Kiểm tra chương 1',
    classId,
    className: 'Tên từ client không được tin cậy',
    subjectId,
    subjectName: 'Tên từ client không được tin cậy',
    topicName: '',
    description: '',
    questions: [],
    settings: {
      startsAt: '2026-08-23T01:00:00.000Z',
      endsAt: '2026-08-23T04:00:00.000Z',
      durationMinutes: 45,
      attemptsAllowed: 1,
      shuffleQuestions: false,
      shuffleAnswers: false,
      showScoreImmediately: true,
      showCorrectAnswers: true,
    },
    ...overrides,
  };
}

describe('Exam individual exception safety', () => {
  const dto = { revision: 0, startsAt: '2026-10-04T01:00:00Z', endsAt: '2026-10-04T03:00:00Z', durationMinutes: 60,
    attemptsAllowed: 2, kind: 'MAKEUP' as const, reason: 'Medical makeup' };
  function setup() {
    const exam = { ...examRecord({ answerReleasePolicy: 'NEVER' }), updatedAt: new Date('2026-10-01'),
      resultStatus: 'UNPUBLISHED', archivedAt: null, courseOfferingId: null };
    const recipient = { id: 'recipient', studentId, revision: 0, learningOverride: null };
    const db = { ...teachingScope(), ...academicScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(exam), updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
      examRecipient: { findUnique: jest.fn().mockResolvedValue(recipient),
        update: jest.fn().mockImplementation(({ data }: { data: object }) => Promise.resolve({ ...recipient, ...data })), create: jest.fn(),
        findMany: jest.fn().mockResolvedValue([]) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }), updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
      examAttempt: { count: jest.fn().mockResolvedValue(0) }, gradeRecordAudit: { create: jest.fn() }, $transaction: jest.fn(),
    };
    Object.assign(db.term, { findUniqueOrThrow: jest.fn().mockResolvedValue({ startsAt: new Date('2026-09-01'), endsAt: new Date('2026-12-31') }) });
    db.$transaction.mockImplementation((work: (tx: typeof db) => Promise<unknown>) => work(db));
    return { db, exam, service: new AssessmentService(db as unknown as PrismaService) };
  }
  beforeEach(() => { jest.useFakeTimers(); jest.setSystemTime(new Date('2026-10-03T00:00:00Z')); });
  afterEach(() => jest.useRealTimers());
  it('grants an audited makeup without changing the class window or frozen questions', async () => {
    const { db, exam, service } = setup();
    await service.grantExamException(examId, studentId, teacherId, dto);
    expect(db.examRecipient.update).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({
      learningOverride: expect.objectContaining({ kind: 'MAKEUP', attemptsAllowed: 2, grantedBy: teacherId }) as unknown }) as unknown }));
    expect(db.exam.updateMany).toHaveBeenCalledWith(expect.objectContaining({ data: { updatedAt: expect.any(Date) as unknown } }));
    expect(exam.settings.startsAt).toBe('2026-08-23T08:00:00.000Z');
    expect(db.gradeRecordAudit.create).toHaveBeenCalled();
  });
  it('adds only a selected late enrollee to a snapshot audience', async () => {
    const { db, service } = setup(); db.examRecipient.findUnique.mockResolvedValue(null);
    await service.grantExamException(examId, studentId, teacherId, { ...dto, kind: 'LATE_ENROLLMENT' });
    expect(db.examRecipient.create).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({ studentId, examId, enrollmentId: 'enrollment' }) as unknown }));
  });
  it.each(['LOCKED', 'UPCOMING'])('denies a makeup in a %s term', async (status) => {
    const { db, service } = setup(); db.term.findUnique.mockResolvedValue({ id: termId, academicYearId: 'year', status });
    await expect(service.grantExamException(examId, studentId, teacherId, dto)).rejects.toThrow();
    expect(db.examRecipient.update).not.toHaveBeenCalled();
  });
  it('denies released answers, published results and archived sources before opening a transaction', async () => {
    const { db, exam, service } = setup();
    Object.assign(exam.settings, { answerReleasePolicy: 'AFTER_EXAM_END' });
    await expect(service.grantExamException(examId, studentId, teacherId, dto)).rejects.toThrow();
    Object.assign(exam.settings, { answerReleasePolicy: 'NEVER' }); exam.resultStatus = 'PUBLISHED';
    await expect(service.grantExamException(examId, studentId, teacherId, dto)).rejects.toThrow();
    exam.resultStatus = 'UNPUBLISHED'; Object.assign(exam, { archivedAt: new Date() });
    await expect(service.grantExamException(examId, studentId, teacherId, dto)).rejects.toThrow();
    expect(db.$transaction).not.toHaveBeenCalled();
  });
  it('denies departed students, running attempts, stale versions and exhausted totals', async () => {
    const { db, service } = setup();
    db.classStudentEnrollment.findFirst.mockResolvedValue(null);
    await expect(service.grantExamException(examId, studentId, teacherId, dto)).rejects.toThrow();
    db.classStudentEnrollment.findFirst.mockResolvedValue({ id: 'enrollment' });
    db.examAttempt.count.mockResolvedValue(1);
    await expect(service.grantExamException(examId, studentId, teacherId, dto)).rejects.toThrow();
    db.examAttempt.count.mockResolvedValue(0);
    await expect(service.grantExamException(examId, studentId, teacherId, { ...dto, revision: 9 })).rejects.toThrow();
    db.examAttempt.count.mockReset().mockResolvedValueOnce(0).mockResolvedValueOnce(2);
    await expect(service.grantExamException(examId, studentId, teacherId, dto)).rejects.toThrow();
    expect(db.examRecipient.update).not.toHaveBeenCalled();
  });
  it('does not shorten an extension and rejects updates lost to concurrent changes', async () => {
    const { db, service } = setup();
    await expect(service.grantExamException(examId, studentId, teacherId, { ...dto, kind: 'EXTENSION', durationMinutes: 10 })).rejects.toThrow();
    db.exam.updateMany.mockResolvedValue({ count: 0 });
    await expect(service.grantExamException(examId, studentId, teacherId, dto)).rejects.toThrow();
    expect(db.examRecipient.update).not.toHaveBeenCalled();
  });
});

describe('Exam current-assignment and academic lock regressions', () => {
  function setup() {
    const db = {
      ...teachingScope(), ...academicScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(examRecord()), findUnique: jest.fn().mockResolvedValue(examRecord()),
        findMany: jest.fn().mockResolvedValue([]) },
      examAttempt: { findUnique: jest.fn().mockResolvedValue({ id: attemptId, examId, studentId }),
        findMany: jest.fn().mockResolvedValue([]), create: jest.fn() },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Teacher' }) },
      question: { findMany: jest.fn().mockResolvedValue([]) },
      $transaction: jest.fn(),
    };
    db.$transaction.mockImplementation((work: (tx: typeof db) => Promise<unknown>) => work(db));
    return { db, service: new AssessmentService(withAudienceMocks(db as unknown as PrismaService)) };
  }
  const teacher = { ...studentUser(), id: teacherId, role: UserRole.TEACHER,
    permissions: ['exams.read', 'exams.submissions'] };
  const actions: Array<[string, (service: AssessmentService) => Promise<unknown>]> = [
    ['read', (s) => s.getExam(examId, teacher)],
    ['attempt read', (s) => s.getAttempt(attemptId, teacher)],
    ['update', (s) => s.updateExam(examId, examInput(), teacherId)],
    ['delete', (s) => s.deleteExam(examId, teacherId)],
    ['archive', (s) => s.archiveExam(examId, teacherId)],
    ['publish', (s) => s.publishExam(examId, teacherId)],
    ['publish results', (s) => s.publishExamResults(examId, teacherId)],
    ['submissions', (s) => s.listSubmissions(examId, teacherId)],
    ['report', (s) => s.getClassReport(examId, teacherId)],
    ['essay grading', (s) => s.gradeEssayAttempt(attemptId, topicId, teacherId, { score: 1, reason: 'Review' })],
    ['finalize grading', (s) => s.finalizeManualAttempt(attemptId, teacherId, { reason: 'Review' })],
    ['regrade', (s) => s.regradeAnswerKey(examId, teacherId, { questionId: topicId, correctOptionIds: ['a'], reason: 'Review' })],
  ];
  it.each(actions)('denies the original creator after assignment removal: %s', async (_label, action) => {
    const { db, service } = setup();
    db.subjectTeacherAssignment.findFirst.mockResolvedValue(null);
    await expect(action(service)).rejects.toBeInstanceOf(ForbiddenException);
    expect(db.$transaction).not.toHaveBeenCalled();
  });
  it('does not list exams by creator when no active assignment remains', async () => {
    const { db, service } = setup();
    const findMany = jest.fn().mockResolvedValue([]);
    Object.assign(db.subjectTeacherAssignment, { findMany });
    await expect(service.listExams(teacher)).resolves.toEqual([]);
    expect(db.exam.findMany).not.toHaveBeenCalled();
  });
  it('lets the replacement teacher read an exam while preserving its creator', async () => {
    const { db, service } = setup();
    const replacement = 'replacement';
    await expect(service.getExam(examId, { ...teacher, id: replacement })).resolves.toMatchObject({ id: examId });
    expect(db.subjectTeacherAssignment.findFirst).toHaveBeenCalledWith(expect.objectContaining({
      where: expect.objectContaining({ teacherId: replacement, classId, subjectId, isActive: true }) as unknown,
    }));
  });
  it.each(['LOCKED', 'UPCOMING'])('does not start in a %s Term even if the exam window is still open', async (status) => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T08:30:00Z'));
    try {
      const { db, service } = setup();
      db.term.findUnique.mockResolvedValue({ id: termId, academicYearId: 'year', status });
      await expect(service.startAttempt(examId, studentUser())).rejects.toThrow('đã khóa/kết thúc');
      expect(db.examAttempt.create).not.toHaveBeenCalled();
    } finally { jest.useRealTimers(); }
  });
  it('rechecks the Term inside attempt creation instead of trusting the initial read', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T08:30:00Z'));
    try {
      const { db, service } = setup();
      db.$transaction.mockImplementation((work: (tx: typeof db) => Promise<unknown>) => {
        db.term.findUnique.mockResolvedValue({ id: termId, academicYearId: 'year', status: 'LOCKED' });
        return work(db);
      });
      await expect(service.startAttempt(examId, studentUser())).rejects.toThrow('đã khóa/kết thúc');
      expect(db.$transaction).toHaveBeenCalledTimes(1);
      expect(db.examAttempt.create).not.toHaveBeenCalled();
    } finally { jest.useRealTimers(); }
  });
  it('never infers a missing legacy Term when starting an exam', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T08:30:00Z'));
    try {
      const { db, service } = setup();
      const legacy = { ...examRecord(), termId: null };
      db.exam.findFirst.mockResolvedValue(legacy);
      await expect(service.startAttempt(examId, studentUser())).rejects.toThrow('chưa xác định học kỳ');
      expect(db.$transaction).not.toHaveBeenCalled();
      expect(db.examAttempt.create).not.toHaveBeenCalled();
    } finally { jest.useRealTimers(); }
  });
  it('rejects a rescheduled exam between initial read and attempt creation', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T08:30:00Z'));
    try {
      const { db, service } = setup();
      const initial = examRecord();
      db.exam.findFirst.mockResolvedValueOnce(initial)
        .mockResolvedValueOnce({ ...initial, updatedAt: new Date(initial.updatedAt.getTime() + 1) });
      await expect(service.startAttempt(examId, studentUser())).rejects.toThrow('vừa thay đổi');
      expect(db.examAttempt.create).not.toHaveBeenCalled();
    } finally { jest.useRealTimers(); }
  });
  it('rechecks the exam end after the academic lock and never creates an expired attempt', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T09:59:59Z'));
    try {
      const { db, service } = setup();
      db.term.updateMany.mockImplementation(() => {
        jest.setSystemTime(new Date('2026-08-23T10:00:00Z'));
        return Promise.resolve({ count: 1 });
      });
      await expect(service.startAttempt(examId, studentUser())).rejects.toThrow('không còn trong thời gian');
      expect(db.examAttempt.create).not.toHaveBeenCalled();
    } finally { jest.useRealTimers(); }
  });
});

describe('Dynamic permissions data boundaries', () => {
  it.each([UserRole.ADMIN, UserRole.PARENT, UserRole.TEACHER])('does not expose another teacher\'s attempts to a %s with delegated submission access', async (role) => {
    const prisma = {
      examAttempt: { findUnique: jest.fn().mockResolvedValue({ id: attemptId, examId, studentId }) },
      exam: { findUnique: jest.fn().mockResolvedValue(examRecord()) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));
    await expect(service.getAttempt(attemptId, {
      ...studentUser(), id: '66c9f848f3512d670b292099', role, permissions: ['exams.submissions'],
    })).rejects.toBeInstanceOf(ForbiddenException);
  });

  it('applies enrollment filtering to a non-student granted learner access', async () => {
    const findMany = jest.fn().mockResolvedValue([]);
    const prisma = {
      classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([{ classId }]) },
      examRecipient: { findMany: jest.fn().mockResolvedValue([]) },
      exam: { findMany },
    } as unknown as PrismaService;
    await new AssessmentService(withAudienceMocks(prisma)).listExams({ ...studentUser(), role: UserRole.PARENT, permissions: ['learning.read'] });
    expect(findMany).toHaveBeenCalledWith({
      where: { AND: [
        { NOT: { kind: ExamKind.STUDY_COACH } },
        { OR: [{ classId: { in: [classId] }, published: true, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] }, { id: { in: [] } }] },
      ] },
      orderBy: { updatedAt: 'desc' },
    });
  });
});

describe('AssessmentService question bank', () => {
  const questionFindMany = jest.fn();
  const prisma = {
    question: { findMany: questionFindMany },
  } as unknown as PrismaService;
  const service = new AssessmentService(withAudienceMocks(prisma));

  beforeEach(() => {
    jest.clearAllMocks();
    questionFindMany.mockResolvedValue([]);
  });

  it('includes MongoDB documents where deleted_at is missing', async () => {
    await service.listQuestions('teacher-id', {});

    expect(questionFindMany).toHaveBeenCalledWith({
      where: {
        teacherId: 'teacher-id',
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
        subjectId: undefined,
        topicId: undefined,
        difficulty: undefined,
        type: undefined,
      },
      orderBy: { updatedAt: 'desc' },
    });
  });

  it('keeps legacy questions without a topic readable', async () => {
    questionFindMany.mockResolvedValue([{ topicId: null, options: [], correctOptionIds: [] }]);

    const [question] = await service.listQuestions('teacher-id', {});

    expect(question.topicId).toBe('');
  });

  it('updates question status without resolving legacy subject relations', async () => {
    const current = {
      id: topicId,
      teacherId,
      subjectId,
      subjectName: 'Lịch sử',
      topicId: null,
      topicName: '',
      content: 'Câu hỏi lịch sử',
      type: QuestionType.SINGLE_CHOICE,
      difficulty: Difficulty.MEDIUM,
      options: [],
      correctOptionIds: [],
      defaultPoints: 1,
      explanation: '',
      disabled: false,
    };
    const update = jest.fn().mockResolvedValue({ ...current, disabled: true });
    const assignmentFindFirst = jest.fn();
    const statusService = new AssessmentService({
      question: {
        findFirst: jest.fn().mockResolvedValue(current),
        update,
      },
      subjectTeacherAssignment: { findFirst: assignmentFindFirst },
    } as unknown as PrismaService);

    const updated = await statusService.updateQuestion(current.id, { disabled: true }, teacherId);

    expect(update).toHaveBeenCalledWith({
      where: { id: current.id },
      data: { disabled: true },
    });
    expect(assignmentFindFirst).not.toHaveBeenCalled();
    expect(updated.disabled).toBe(true);
  });

  it('creates a question without requiring a topic', async () => {
    const create = jest.fn((input: unknown) => {
      void input;
      return Promise.resolve({
        id: topicId,
        topicId: null,
        topicName: '',
        options: [],
        correctOptionIds: [],
      });
    });
    const topicFindFirst = jest.fn();
    const topiclessService = new AssessmentService({
      question: { create },
      subjectTeacherAssignment: {
        findFirst: jest.fn().mockResolvedValue({
          subject: { id: subjectId, name: 'History' },
        }),
      },
      topic: { findFirst: topicFindFirst },
    } as unknown as PrismaService);

    await topiclessService.createQuestion(
      {
        subjectId,
        subjectName: 'History',
        content: 'Trình bày một sự kiện lịch sử.',
        type: QuestionType.ESSAY,
        difficulty: Difficulty.MEDIUM,
        options: [],
        correctOptionIds: [],
      },
      teacherId,
    );

    expect(topicFindFirst).not.toHaveBeenCalled();
    expect(create.mock.calls[0]?.[0]).toMatchObject({
      data: { topicId: null, topicName: '', defaultPoints: 1 },
    });
  });

  it('authorizes the subject and applies server-side filters and pagination', async () => {
    const findMany = jest.fn().mockResolvedValue([]);
    const assignmentFindFirst = jest.fn().mockResolvedValue({
      subject: { id: subjectId, name: 'Toán' },
    });
    const filteredPrisma = {
      question: { findMany },
      subjectTeacherAssignment: { findFirst: assignmentFindFirst },
    } as unknown as PrismaService;
    const filteredService = new AssessmentService(filteredPrisma);

    await filteredService.listQuestions(teacherId, {
      subjectId,
      topicId,
      search: 'đạo hàm',
      page: 2,
      limit: 10,
    });

    expect(assignmentFindFirst).toHaveBeenCalledWith({
      where: {
        teacherId,
        subjectId,
        isActive: true,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
      include: {
        subject: {
          select: { id: true, name: true, vietnameseName: true },
        },
      },
    });
    expect(findMany).toHaveBeenCalledWith({
      where: {
        teacherId,
        subjectId,
        topicId,
        difficulty: undefined,
        type: undefined,
        keyword: { contains: 'dao ham' },
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
      orderBy: { updatedAt: 'desc' },
      skip: 10,
      take: 10,
    });
  });

  it('rejects an invalid manually created multiple-choice question', async () => {
    const create = jest.fn();
    const invalidPrisma = {
      question: { create },
      subjectTeacherAssignment: {
        findFirst: jest.fn().mockResolvedValue({ subject: { id: subjectId, name: 'Toán' } }),
      },
      topic: { findFirst: jest.fn().mockResolvedValue({ id: topicId, name: 'Đạo hàm' }) },
    } as unknown as PrismaService;
    const invalidService = new AssessmentService(invalidPrisma);

    await expect(
      invalidService.createQuestion(
        {
          subjectId,
          subjectName: 'Không tin dữ liệu client',
          topicId,
          topicName: 'Không tin dữ liệu client',
          content: 'Đạo hàm của x² là gì?',
          type: QuestionType.SINGLE_CHOICE,
          difficulty: Difficulty.MEDIUM,
          options: [
            { id: 'a', label: 'A', text: '2x' },
            { id: 'b', label: 'B', text: 'x' },
          ],
          correctOptionIds: [],
          defaultPoints: 1,
          explanation: '',
        },
        teacherId,
      ),
    ).rejects.toBeInstanceOf(BadRequestException);
    expect(create).not.toHaveBeenCalled();
  });

  it('moves selected questions and snapshots their old topic in existing exams', async () => {
    const questionId = '66c9f848f3512d670b292008';
    const targetTopicId = '66c9f848f3512d670b292009';
    const targetSubjectId = '66c9f848f3512d670b292010';
    const currentQuestion = {
      id: questionId,
      teacherId,
      subjectId,
      subjectName: 'Toán',
      topicId,
      topicName: 'Chủ đề cũ',
      content: 'Đạo hàm của x² là gì?',
      type: QuestionType.SINGLE_CHOICE,
      difficulty: Difficulty.MEDIUM,
      options: [
        { id: 'a', label: 'A', text: '2x' },
        { id: 'b', label: 'B', text: 'x' },
      ],
      correctOptionIds: ['a'],
      defaultPoints: 1,
      explanation: '',
      disabled: false,
    };
    const examUpdate = jest.fn().mockResolvedValue({});
    const questionUpdate = jest
      .fn()
      .mockImplementation(({ data }) => Promise.resolve({ ...currentQuestion, ...data }));
    const moveService = new AssessmentService({
      question: {
        findMany: jest.fn().mockResolvedValue([currentQuestion]),
        update: questionUpdate,
      },
      subject: {
        findFirst: jest.fn().mockResolvedValue({
          id: targetSubjectId,
          name: 'Civil law',
          vietnameseName: 'Luật dân sự',
        }),
      },
      topic: {
        findFirst: jest.fn().mockResolvedValue({
          id: targetTopicId,
          name: 'Chủ đề mới',
        }),
      },
      exam: {
        findMany: jest.fn().mockResolvedValue([
          {
            id: examId,
            questions: [{ questionId, points: 1, order: 0 }],
          },
        ]),
        update: examUpdate,
      },
    } as unknown as PrismaService);

    const result = await moveService.bulkMoveQuestions(
      {
        questionIds: [questionId],
        subjectId: targetSubjectId,
        topicId: targetTopicId,
      },
      teacherId,
    );

    expect(examUpdate).toHaveBeenCalledWith({
      where: { id: examId },
      data: {
        questions: [
          {
            questionId,
            points: 1,
            order: 0,
            subjectId,
            subjectName: 'Toán',
            topicId,
            topicName: 'Chủ đề cũ',
          },
        ],
      },
    });
    const [questionUpdateCall] = questionUpdate.mock.calls as unknown as Array<
      [{ where: { id: string }; data: Record<string, unknown> }]
    >;
    expect(questionUpdateCall[0]).toMatchObject({
      where: { id: questionId },
      data: {
        subjectId: targetSubjectId,
        subjectName: 'Luật dân sự',
        topicId: targetTopicId,
        topicName: 'Chủ đề mới',
      },
    });
    expect(result.questions[0]).toMatchObject({
      id: questionId,
      subjectId: targetSubjectId,
      subjectName: 'Luật dân sự',
      topicId: targetTopicId,
      topicName: 'Chủ đề mới',
    });
  });

  it('moves selected questions to a subject without requiring a topic', async () => {
    const questionId = '66c9f848f3512d670b292008';
    const targetSubjectId = '66c9f848f3512d670b292010';
    const currentQuestion = {
      id: questionId,
      teacherId,
      subjectId,
      subjectName: 'Toán',
      topicId,
      topicName: 'Chủ đề cũ',
      content: 'Đạo hàm của x² là gì?',
      type: QuestionType.SINGLE_CHOICE,
      difficulty: Difficulty.MEDIUM,
      options: [
        { id: 'a', label: 'A', text: '2x' },
        { id: 'b', label: 'B', text: 'x' },
      ],
      correctOptionIds: ['a'],
      defaultPoints: 1,
      explanation: '',
      disabled: false,
    };
    const questionUpdate = jest
      .fn()
      .mockImplementation(({ data }) => Promise.resolve({ ...currentQuestion, ...data }));
    const topicFindFirst = jest.fn();
    const topicCreate = jest.fn();
    const moveService = new AssessmentService({
      question: {
        findMany: jest.fn().mockResolvedValue([currentQuestion]),
        update: questionUpdate,
      },
      subject: {
        findFirst: jest.fn().mockResolvedValue({
          id: targetSubjectId,
          name: 'History',
          vietnameseName: 'Lịch sử',
        }),
      },
      topic: { findFirst: topicFindFirst, create: topicCreate },
      exam: { findMany: jest.fn().mockResolvedValue([]) },
    } as unknown as PrismaService);

    const result = await moveService.bulkMoveQuestions(
      { questionIds: [questionId], subjectId: targetSubjectId },
      teacherId,
    );

    expect(topicFindFirst).not.toHaveBeenCalled();
    expect(topicCreate).not.toHaveBeenCalled();
    const [questionUpdateCall] = questionUpdate.mock.calls as unknown as Array<
      [{ where: { id: string }; data: Record<string, unknown> }]
    >;
    expect(questionUpdateCall[0]).toMatchObject({
      where: { id: questionId },
      data: {
        subjectId: targetSubjectId,
        subjectName: 'Lịch sử',
        topicId: null,
        topicName: '',
      },
    });
    expect(result.topic).toBeNull();
    expect(result.questions[0]).toMatchObject({
      subjectId: targetSubjectId,
      topicId: '',
      topicName: '',
    });
  });
});

describe('AssessmentService class report', () => {
  const secondStudentId = '66c9f848f3512d670b292014';
  const thirdStudentId = '66c9f848f3512d670b292024';
  const firstQuestionId = '66c9f848f3512d670b292031';
  const secondQuestionId = '66c9f848f3512d670b292032';
  const future = new Date(Date.now() + 60_000);

  it('uses the frozen ExamRecipient audience after a student leaves the class', async () => {
    const db = {
      ...teachingScope(),
      exam: { findFirst: jest.fn().mockResolvedValue({ ...examRecord(), kind: ExamKind.ASSIGNED_EXAM,
        audienceProvenance: 'SNAPSHOT', totalPoints: 10 }) },
      examRecipient: { findMany: jest.fn().mockResolvedValue([{ studentId }]) },
      classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([]) },
      user: { findMany: jest.fn().mockResolvedValue([{ id: studentId, fullName: 'An',
        accountName: 'HS001', avatarUrl: null, deletedAt: null }]) },
      examAttempt: { findMany: jest.fn().mockResolvedValue([]) },
      question: { findMany: jest.fn().mockResolvedValue([]) },
      examStudentTeacherReview: { findMany: jest.fn().mockResolvedValue([]) },
    };
    const report = await new AssessmentService(db as unknown as PrismaService).getClassReport(examId, teacherId);
    expect(report.summary.enrolledStudentCount).toBe(1);
    expect(report.students).toMatchObject([{ id: studentId, participationStatus: 'NOT_STARTED' }]);
    expect(report.policy.audienceProvenance).toBe('SNAPSHOT');
  });

  function attempt(overrides: Record<string, unknown>) {
    return {
      id: '66c9f848f3512d670b292041',
      examId,
      studentId,
      studentName: 'An',
      status: AttemptStatus.SUBMITTED,
      startedAt: new Date('2026-09-01T08:00:00.000Z'),
      expiresAt: future,
      submittedAt: new Date('2026-09-01T08:20:00.000Z'),
      answers: [],
      questionSnapshot: [],
      questionCount: 2,
      maxScore: 10,
      score: 0,
      correctCount: 0,
      durationSeconds: 1200,
      createdAt: new Date(),
      updatedAt: new Date(),
      ...overrides,
    };
  }

  it('counts enrolled students separately from attempts and uses the highest finalized attempt', async () => {
    const snapshot = [
      {
        questionId: firstQuestionId,
        points: 5,
        order: 1,
        type: QuestionType.SINGLE_CHOICE,
        options: [
          { id: 'a', label: 'A', text: 'Đúng' },
          { id: 'b', label: 'B', text: 'Sai' },
        ],
        correctOptionIds: ['a'],
      },
      {
        questionId: secondQuestionId,
        points: 5,
        order: 2,
        type: QuestionType.SINGLE_CHOICE,
        options: [
          { id: 'c', label: 'A', text: 'Đúng' },
          { id: 'd', label: 'B', text: 'Sai' },
        ],
        correctOptionIds: ['c'],
      },
    ];
    const latest = attempt({
      id: '66c9f848f3512d670b292042',
      score: 5,
      gradingStatus: 'FINALIZED',
      correctCount: 1,
      startedAt: new Date('2026-09-02T08:00:00.000Z'),
      submittedAt: new Date('2026-09-02T08:20:00.000Z'),
      answers: [
        { questionId: firstQuestionId, selectedOptionIds: ['a'] },
        { questionId: secondQuestionId, selectedOptionIds: ['d'] },
      ],
      questionSnapshot: snapshot,
    });
    const older = attempt({
      score: 3,
      gradingStatus: 'FINALIZED',
      correctCount: 2,
      questionSnapshot: snapshot,
      answers: [
        { questionId: firstQuestionId, selectedOptionIds: ['a'] },
        { questionId: secondQuestionId, selectedOptionIds: ['c'] },
      ],
    });
    const active = attempt({
      id: '66c9f848f3512d670b292043',
      studentId: secondStudentId,
      studentName: 'Bình',
      status: AttemptStatus.IN_PROGRESS,
      submittedAt: null,
      score: null,
      correctCount: null,
      durationSeconds: null,
      questionSnapshot: snapshot,
    });
    const reportExam = {
      ...examRecord({
        endsAt: new Date(Date.now() + 3_600_000).toISOString(),
        examVersionCount: 1,
        shuffleQuestions: false,
        shuffleAnswers: false,
        showCorrectAnswers: true,
      }),
      questions: [
        {
          questionId: firstQuestionId,
          points: 5,
          order: 1,
          topicId: 'topic-a',
          topicName: 'Đại số',
        },
        {
          questionId: secondQuestionId,
          points: 5,
          order: 2,
          topicId: 'topic-b',
          topicName: 'Hình học',
        },
      ],
      totalPoints: 10,
    };
    const service = new AssessmentService({
      ...teachingScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(reportExam) },
      classStudentEnrollment: {
        findMany: jest.fn().mockResolvedValue([
          {
            studentId,
            student: {
              id: studentId,
              fullName: 'An',
              accountName: 'HS001',
              avatarUrl: null,
              deletedAt: null,
            },
          },
          {
            studentId: secondStudentId,
            student: {
              id: secondStudentId,
              fullName: 'Bình',
              accountName: 'HS002',
              avatarUrl: null,
              deletedAt: null,
            },
          },
          {
            studentId: thirdStudentId,
            student: {
              id: thirdStudentId,
              fullName: 'Chi',
              accountName: 'HS003',
              avatarUrl: null,
              deletedAt: null,
            },
          },
        ]),
      },
      examAttempt: { findMany: jest.fn().mockResolvedValue([latest, older, active]) },
      question: {
        findMany: jest.fn().mockResolvedValue([
          { id: firstQuestionId, content: 'Câu đại số', type: QuestionType.SINGLE_CHOICE },
          { id: secondQuestionId, content: 'Câu hình học', type: QuestionType.SINGLE_CHOICE },
        ]),
      },
      examStudentTeacherReview: { findMany: jest.fn().mockResolvedValue([]) },
      classTopic: { findMany: jest.fn().mockResolvedValue([]) },
    } as unknown as PrismaService);

    const report = await service.getClassReport(examId, teacherId);

    expect(report.policy.selectedAttemptRule).toBe('HIGHEST_FINALIZED');
    expect(report.summary).toMatchObject({
      enrolledStudentCount: 3,
      uniqueAttemptedStudentCount: 2,
      totalAttemptCount: 3,
      submittedStudentCount: 1,
      inProgressStudentCount: 1,
      notStartedCount: 1,
      selectedSubmittedAttemptCount: 1,
      averageScore: 5,
    });
    expect(report.students.map((item) => item.participationStatus)).toEqual([
      'SUBMITTED',
      'IN_PROGRESS',
      'NOT_STARTED',
    ]);
    expect(report.students[0]).toMatchObject({
      attemptCount: 2,
      selectedAttempt: { id: latest.id, score: 5, percentage: 50 },
      needsSupport: true,
      supportTopicNames: ['Hình học'],
    });
    expect(report.questionPerformance).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ questionId: firstQuestionId, accuracy: 100 }),
        expect.objectContaining({
          questionId: secondQuestionId,
          accuracy: 0,
          supportStudentIds: [studentId],
        }),
      ]),
    );
    expect(report.topicPerformance[0]).toMatchObject({
      topicName: 'Hình học',
      accuracy: 0,
      supportStudentCount: 1,
    });

    const prepared = await service.prepareClassReportAnalysis(examId, teacherId);
    const reopened = await service.prepareClassReportAnalysis(examId, teacherId);
    expect(reopened.version).toBe(prepared.version);
    expect(prepared.canAnalyze).toBe(true);
    expect(JSON.stringify(prepared.input)).not.toMatch(/studentId|studentName|accountName/);
    // Replacing a selected submission with the same score is still new source data.
    latest.id = '66c9f848f3512d670b292099';
    const changed = await service.prepareClassReportAnalysis(examId, teacherId);
    expect(changed.version).not.toBe(prepared.version);
  });

  it('excludes partially graded essay submissions from score aggregates and support thresholds', async () => {
    const objectiveQuestionId = firstQuestionId;
    const essayQuestionId = secondQuestionId;
    const submitted = attempt({
      score: 4,
      correctCount: 1,
      maxScore: 10,
      answers: [
        { questionId: objectiveQuestionId, selectedOptionIds: ['a'], essayText: '' },
        { questionId: essayQuestionId, selectedOptionIds: [], essayText: 'Bài làm tự luận' },
      ],
      questionSnapshot: [
        {
          questionId: objectiveQuestionId,
          points: 4,
          order: 1,
          type: QuestionType.SINGLE_CHOICE,
          options: [{ id: 'a', label: 'A', text: 'Đúng' }],
          correctOptionIds: ['a'],
          topicName: 'Đại số',
        },
        {
          questionId: essayQuestionId,
          points: 6,
          order: 2,
          type: QuestionType.ESSAY,
          options: [],
          correctOptionIds: [],
          topicName: 'Tự luận',
        },
      ],
    });
    const reportExam = {
      ...examRecord(),
      questions: [
        {
          questionId: objectiveQuestionId,
          points: 4,
          order: 1,
          topicId: 'topic-a',
          topicName: 'Đại số',
        },
        {
          questionId: essayQuestionId,
          points: 6,
          order: 2,
          topicId: 'topic-b',
          topicName: 'Tự luận',
        },
      ],
      totalPoints: 10,
    };
    const service = new AssessmentService({
      ...teachingScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(reportExam) },
      classStudentEnrollment: {
        findMany: jest.fn().mockResolvedValue([
          {
            studentId,
            student: {
              id: studentId,
              fullName: 'An',
              accountName: 'HS001',
              avatarUrl: null,
              deletedAt: null,
            },
          },
        ]),
      },
      examAttempt: { findMany: jest.fn().mockResolvedValue([submitted]) },
      question: {
        findMany: jest.fn().mockResolvedValue([
          { id: objectiveQuestionId, content: 'Câu trắc nghiệm', type: QuestionType.SINGLE_CHOICE },
          { id: essayQuestionId, content: 'Câu tự luận', type: QuestionType.ESSAY },
        ]),
      },
      examStudentTeacherReview: { findMany: jest.fn().mockResolvedValue([]) },
    } as unknown as PrismaService);

    const report = await service.getClassReport(examId, teacherId);

    expect(report.students[0]).toMatchObject({
      needsSupport: false,
      selectedAttempt: {
        gradingStatus: 'PARTIAL',
        percentage: null,
        scoredPointsPossible: 4,
        ungradedPointsPossible: 6,
      },
    });
    expect(report.summary).toMatchObject({
      ungradedSubmittedAttemptCount: 1,
      averageScore: null,
      averagePercentage: null,
    });
  });

  it('uses corrected item-total correlation and reliable samples for item analysis', async () => {
    const studentIds = Array.from(
      { length: 10 },
      (_, index) => `66c9f848f3512d670b2921${String(index).padStart(2, '0')}`,
    );
    const snapshot = [
      {
        questionId: firstQuestionId,
        points: 9,
        order: 1,
        type: QuestionType.SINGLE_CHOICE,
        options: [
          { id: 'a', label: 'A', text: 'Đúng' },
          { id: 'b', label: 'B', text: 'Nhiễu' },
        ],
        correctOptionIds: ['a'],
        topicName: 'Đại số',
      },
      {
        questionId: secondQuestionId,
        points: 1,
        order: 2,
        type: QuestionType.SINGLE_CHOICE,
        options: [
          { id: 'c', label: 'A', text: 'Đúng' },
          { id: 'd', label: 'B', text: 'Nhiễu' },
        ],
        correctOptionIds: ['c'],
        topicName: 'Đại số',
      },
    ];
    const attempts = studentIds.map((currentStudentId, index) =>
      attempt({
        id: `66c9f848f3512d670b2922${String(index).padStart(2, '0')}`,
        studentId: currentStudentId,
        score: index < 5 ? 9 : 1,
        maxScore: 10,
        gradingStatus: 'FINALIZED',
        answers: [
          { questionId: firstQuestionId, selectedOptionIds: [index < 5 ? 'a' : 'b'] },
          { questionId: secondQuestionId, selectedOptionIds: [index < 5 ? 'd' : 'c'] },
        ],
        questionSnapshot: snapshot,
      }),
    );
    const service = new AssessmentService({
      ...teachingScope(),
      exam: {
        findFirst: jest.fn().mockResolvedValue({
          ...examRecord(),
          questions: [
            {
              questionId: firstQuestionId,
              points: 9,
              order: 1,
              topicId,
              topicName: 'Đại số',
            },
            {
              questionId: secondQuestionId,
              points: 1,
              order: 2,
              topicId,
              topicName: 'Đại số',
            },
          ],
          totalPoints: 10,
        }),
      },
      classStudentEnrollment: {
        findMany: jest.fn().mockResolvedValue(
          studentIds.map((currentStudentId, index) => ({
            studentId: currentStudentId,
            student: {
              id: currentStudentId,
              fullName: `Học sinh ${index + 1}`,
              accountName: `HS${index + 1}`,
              avatarUrl: null,
              deletedAt: null,
            },
          })),
        ),
      },
      examAttempt: { findMany: jest.fn().mockResolvedValue(attempts) },
      question: {
        findMany: jest.fn().mockResolvedValue([
          { id: firstQuestionId, content: 'Câu phân hóa', type: QuestionType.SINGLE_CHOICE },
          { id: secondQuestionId, content: 'Câu đối chiếu', type: QuestionType.SINGLE_CHOICE },
        ]),
      },
      examStudentTeacherReview: { findMany: jest.fn().mockResolvedValue([]) },
    } as unknown as PrismaService);

    const report = await service.getClassReport(examId, teacherId);

    expect(report.questionPerformance[0]).toMatchObject({
      accuracy: 50,
      itemAnalysis: {
        sampleSize: 10,
        discriminationSampleSize: 10,
        discriminationMethod: 'CORRECTED_ITEM_TOTAL_CORRELATION',
        evidenceLevel: 'DEVELOPING',
        difficultyLevel: 'MODERATE',
        discriminationIndex: -1,
        discriminationLevel: 'NEGATIVE',
        flags: ['NEGATIVE_DISCRIMINATION'],
      },
      optionDistribution: [
        expect.objectContaining({ optionId: 'a', selectedRate: 50, isCorrect: true }),
        expect.objectContaining({ optionId: 'b', selectedRate: 50, functioningDistractor: true }),
      ],
    });
  });

  it('turns an insight group into one notification with the selected students as recipients', async () => {
    const notificationCreate = jest.fn((input: unknown) => {
      void input;
      return { id: 'notification' };
    });
    const service = new AssessmentService({
      ...teachingScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(examRecord()) },
      user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Giáo viên A' }) },
      notification: { create: notificationCreate },
    } as unknown as PrismaService);
    jest.spyOn(service, 'getClassReport').mockResolvedValue({
      students: [{ id: studentId }, { id: secondStudentId }],
    } as never);

    const result = await service.createInsightAction(
      examId,
      {
        id: teacherId,
        sessionId: 'session-id',
        accountName: 'teacher',
        role: UserRole.TEACHER,
        status: UserStatus.ACTIVE,
      },
      {
        kind: 'ASSIGNMENT',
        studentIds: [studentId, secondStudentId],
        groupLabel: 'Nhóm Đại số',
        title: 'Luyện tập phương trình',
        message: 'Hoàn thành tài liệu ôn tập đã giao.',
        dueAt: new Date(Date.now() + 86_400_000).toISOString(),
      },
    );

    expect(result).toMatchObject({ recipientCount: 2, alreadySent: false });
    const input = notificationCreate.mock.calls[0]?.[0] as {
      data: {
        title: string;
        actionUrl: string;
        recipients: { create: Array<{ userId: string }> };
      };
    };
    expect(input.data.title).toBe('Bài ôn tập: Luyện tập phương trình');
    expect(input.data.actionUrl).toBe(`/student/courses/${classId}/${subjectId}`);
    expect(input.data.recipients.create).toEqual([
      { userId: studentId },
      { userId: secondStudentId },
    ]);
  });

  it('requires a comment before publishing a teacher review', async () => {
    const upsert = jest.fn();
    const service = new AssessmentService({
      ...teachingScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(examRecord()) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      examStudentTeacherReview: { upsert },
    } as unknown as PrismaService);

    await expect(
      service.updateStudentReview(examId, studentId, teacherId, {
        comment: '   ',
        status: 'PUBLISHED',
      }),
    ).rejects.toBeInstanceOf(BadRequestException);
    expect(upsert).not.toHaveBeenCalled();
  });

  it('notifies only the reviewed student when a teacher publishes feedback', async () => {
    const publishedAt = new Date();
    const reviewUpsert = jest.fn().mockResolvedValue({
      comment: 'Em cần ôn lại phần Hình học.',
      status: TeacherReviewStatus.PUBLISHED,
      publishedAt,
      updatedAt: publishedAt,
    });
    const notificationUpsert = jest.fn((input: unknown) => {
      void input;
      return { id: 'notification' };
    });
    const recipientUpsert = jest.fn((input: unknown) => {
      void input;
      return { id: 'recipient' };
    });
    const db = {
      ...teachingScope(),
      ...academicScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(examRecord()) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      examStudentTeacherReview: { upsert: reviewUpsert },
      notification: { upsert: notificationUpsert },
      notificationRecipient: { upsert: recipientUpsert },
      user: {
        findUnique: jest
          .fn()
          .mockResolvedValue({ fullName: 'Giáo viên A', accountName: 'teacher' }),
      },
      examAttempt: { findFirst: jest.fn().mockResolvedValue({ id: attemptId }) },
      $transaction: jest.fn(),
    };
    db.$transaction.mockImplementation((work: (tx: PrismaService) => Promise<unknown>) => work(db as unknown as PrismaService));
    const service = new AssessmentService(db as unknown as PrismaService);

    await service.updateStudentReview(examId, studentId, teacherId, {
      comment: 'Em cần ôn lại phần Hình học.',
      status: TeacherReviewStatus.PUBLISHED,
    });

    expect(notificationUpsert).toHaveBeenCalledWith(
      expect.objectContaining({
        // Jest asymmetric matchers are intentionally dynamic in this mock assertion.
        // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
        create: expect.objectContaining({
          studentId,
          message: 'Em cần ôn lại phần Hình học.',
          actionUrl: `/student/attempts/${attemptId}/result`,
        }),
      }),
    );
    expect(recipientUpsert).toHaveBeenCalledWith(
      expect.objectContaining({
        // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
        create: { notificationId: expect.any(String), userId: studentId },
      }),
    );
  });
});

describe('AssessmentService exam authorization and timing', () => {
  afterEach(() => {
    jest.useRealTimers();
  });

  it('returns forbidden when a teacher creates an exam outside their assignment', async () => {
    const prisma = {
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: classId }) },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue(null) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(service.createExam(examInput(), teacherId)).rejects.toBeInstanceOf(
      ForbiddenException,
    );
  });

  it('rejects a selected exam question without a positive score', async () => {
    const prisma = {
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: classId }) },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      subjectTeacherAssignment: {
        findFirst: jest.fn().mockResolvedValue({
          schoolClass: { id: classId, code: '12A1', name: '12A1' },
          subject: { id: subjectId, code: 'MATH', name: 'Mathematics' },
        }),
      },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(
      service.createExam(
        examInput({
          questions: [{ questionId: topicId, points: 0, order: 0 }],
        }),
        teacherId,
      ),
    ).rejects.toThrow('Điểm của mỗi câu hỏi phải lớn hơn 0');
  });

  it('rejects an exam whose total score exceeds 10', async () => {
    const prisma = {
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: classId }) },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      subjectTeacherAssignment: {
        findFirst: jest.fn().mockResolvedValue({
          schoolClass: { id: classId, code: '12A1', name: '12A1' },
          subject: { id: subjectId, code: 'MATH', name: 'Mathematics' },
        }),
      },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(
      service.createExam(
        examInput({
          questions: [
            { questionId: topicId, points: 6, order: 0 },
            { questionId: examId, points: 5, order: 1 },
          ],
        }),
        teacherId,
      ),
    ).rejects.toThrow('Tổng điểm bài kiểm tra không được vượt quá 10');
  });

  it('forces question and answer shuffling when creating multiple exam versions', async () => {
    const examCreate = jest.fn(({ data }) =>
      Promise.resolve({
        ...examRecord(),
        ...data,
      }),
    );
    const prisma = {
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: classId }) },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      subjectTeacherAssignment: {
        findFirst: jest.fn().mockResolvedValue({
          schoolClass: { id: classId, code: '12A1', name: '12A1' },
          subject: { id: subjectId, code: 'MATH', name: 'Mathematics' },
        }),
      },
      question: { findMany: jest.fn().mockResolvedValue([]) },
      exam: { create: examCreate },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await service.createExam(
      examInput({
        settings: {
          ...examInput().settings,
          examVersionCount: 3,
          shuffleQuestions: false,
          shuffleAnswers: false,
        },
      }),
      teacherId,
    );

    expect(examCreate.mock.calls[0]?.[0]).toMatchObject({
      data: {
        settings: {
          examVersionCount: 3,
          shuffleQuestions: true,
          shuffleAnswers: true,
        },
      },
    });
  });

  it('stores a topic snapshot for every question when an exam is created', async () => {
    const questionId = '66c9f848f3512d670b292008';
    const question = {
      id: questionId,
      teacherId,
      subjectId,
      topicId,
      topicName: 'Đạo hàm',
      content: 'Đạo hàm của x² là gì?',
      type: QuestionType.SINGLE_CHOICE,
      options: [
        { id: 'a', label: 'A', text: '2x' },
        { id: 'b', label: 'B', text: 'x' },
      ],
      correctOptionIds: ['a'],
      defaultPoints: 1,
    };
    const examCreate = jest.fn().mockImplementation(({ data }) =>
      Promise.resolve({
        id: examId,
        teacherId,
        createdAt: new Date(),
        updatedAt: new Date(),
        ...data,
      }),
    );
    const prisma = {
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: classId }) },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      subjectTeacherAssignment: {
        findFirst: jest.fn().mockResolvedValue({
          schoolClass: { id: classId, code: '12A1', name: '12A1' },
          subject: {
            id: subjectId,
            code: 'MATH',
            name: 'Mathematics',
            vietnameseName: 'Toán',
          },
        }),
      },
      question: { findMany: jest.fn().mockResolvedValue([question]) },
      exam: { create: examCreate },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await service.createExam(
      examInput({
        questions: [{ questionId, points: 1, order: 0 }],
      }),
      teacherId,
    );

    const [examCreateCall] = examCreate.mock.calls as unknown as Array<
      [{ data: Record<string, unknown> }]
    >;
    expect(examCreateCall[0]).toMatchObject({
      data: {
        kind: ExamKind.ASSIGNED_EXAM,
        questions: [
          {
            questionId,
            points: 1,
            order: 0,
            subjectId,
            subjectName: 'Toán',
            topicId,
            topicName: 'Đạo hàm',
          },
        ],
      },
    });
  });

  it('allows an unassigned teacher question and snapshots the exam subject without changing the bank question', async () => {
    const questionId = '66c9f848f3512d670b292008';
    const question = {
      id: questionId,
      teacherId,
      subjectId: undefined,
      subjectName: '',
      topicId: null,
      topicName: '',
      content: 'Câu hỏi chưa gắn môn',
      type: QuestionType.SINGLE_CHOICE,
      options: [
        { id: 'a', label: 'A', text: 'Đúng' },
        { id: 'b', label: 'B', text: 'Sai' },
      ],
      correctOptionIds: ['a'],
      defaultPoints: 1,
    };
    const examCreate = jest
      .fn()
      .mockImplementation(({ data }) => Promise.resolve({ id: examId, teacherId, ...data }));
    const questionFindMany = jest.fn().mockResolvedValue([question]);
    const prisma = {
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: classId }) },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      subjectTeacherAssignment: {
        findFirst: jest.fn().mockResolvedValue({
          schoolClass: { id: classId, code: '12A1', name: '12A1' },
          subject: { id: subjectId, code: 'BIO', name: 'Biology', vietnameseName: 'Sinh học' },
        }),
      },
      question: { findMany: questionFindMany },
      exam: { create: examCreate },
    } as unknown as PrismaService;
    const service = new AssessmentService(prisma);

    await service.createExam(
      examInput({ questions: [{ questionId, points: 1, order: 0 }] }),
      teacherId,
    );

    const createdCalls = examCreate.mock.calls as unknown as Array<
      [{ data: { questions: Array<Record<string, unknown>> } }]
    >;
    expect(createdCalls[0]?.[0].data.questions[0]).toMatchObject({
      questionId,
      subjectId,
      subjectName: 'Sinh học',
    });
    expect(questionFindMany).toHaveBeenCalledTimes(2);
    const findCalls = questionFindMany.mock.calls as unknown as Array<
      [{ where: Record<string, unknown> }]
    >;
    expect(findCalls[1]?.[0]).toMatchObject({ where: { teacherId, id: { in: [questionId] } } });
    expect(question.subjectId).toBeUndefined();
  });

  it('continues to reject a question explicitly assigned to a different subject', async () => {
    const questionId = '66c9f848f3512d670b292008';
    const prisma = {
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: classId }) },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      subjectTeacherAssignment: {
        findFirst: jest.fn().mockResolvedValue({
          schoolClass: { id: classId, code: '12A1', name: '12A1' },
          subject: { id: subjectId, code: 'BIO', name: 'Biology' },
        }),
      },
      question: {
        findMany: jest
          .fn()
          .mockResolvedValue([{ id: questionId, teacherId, subjectId: 'another-subject' }]),
      },
    } as unknown as PrismaService;
    const service = new AssessmentService(prisma);

    await expect(
      service.createExam(
        examInput({ questions: [{ questionId, points: 1, order: 0 }] }),
        teacherId,
      ),
    ).rejects.toThrow('chưa gắn môn hoặc đúng môn');
  });

  it('rejects editing a published exam after it has started', async () => {
    const attemptCount = jest.fn();
    const prisma = {
      ...teachingScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(examRecord()) },
      examAttempt: { count: attemptCount },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(service.updateExam(examId, examInput(), teacherId)).rejects.toThrow(
      'Chỉ có thể chỉnh sửa bài kiểm tra chưa bắt đầu',
    );
    expect(attemptCount).not.toHaveBeenCalled();
  });

  it('allows editing a published exam before it starts', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T08:00:00.000Z'));
    const settings = {
      startsAt: '2026-08-24T08:00:00.000Z',
      endsAt: '2026-08-24T10:00:00.000Z',
      durationMinutes: 45,
      attemptsAllowed: 1,
      shuffleQuestions: false,
      shuffleAnswers: false,
      showScoreImmediately: true,
      showCorrectAnswers: true,
    };
    const scheduledExam = { ...examRecord(settings), totalPoints: 1 };
    const update = jest.fn(({ data }: { data: Record<string, unknown> }) =>
      Promise.resolve({ ...scheduledExam, ...data }),
    );
    const prisma = {
      exam: {
        findFirst: jest.fn().mockResolvedValue(scheduledExam),
        update,
      },
      $transaction: jest.fn(),
      examAttempt: { count: jest.fn().mockResolvedValue(0) },
      ...academicScope(),
      schoolClass: { findFirst: jest.fn().mockResolvedValue({ id: classId }) },
      subject: { findFirst: jest.fn().mockResolvedValue({ id: subjectId }) },
      subjectTeacherAssignment: {
        updateMany: jest.fn().mockResolvedValue({ count: 1 }),
        findFirst: jest.fn().mockResolvedValue({
          schoolClass: { id: classId, code: '12A1', name: '12A1' },
          subject: { id: subjectId, code: 'TOAN', name: 'Toán' },
        }),
      },
      question: {
        findMany: jest.fn().mockResolvedValue([
          {
            id: topicId,
            subjectId,
            subjectName: 'Toán',
            topicId: null,
            topicName: '',
            content: '2 + 2 bằng bao nhiêu?',
            type: QuestionType.SINGLE_CHOICE,
            options: [
              { id: 'a', label: 'A', text: '4' },
              { id: 'b', label: 'B', text: '5' },
            ],
            correctOptionIds: ['a'],
            defaultPoints: 1,
          },
        ]),
      },
    } as unknown as PrismaService;
    (prisma.$transaction as jest.Mock).mockImplementation((work: (tx: PrismaService) => Promise<unknown>) => work(prisma));
    const sendAutomaticClassNotification = jest
      .fn()
      .mockResolvedValue({ recipientCount: 1 });
    const service = new AssessmentService(
      prisma,
      undefined,
      undefined,
      { sendAutomaticClassNotification } as unknown as EngagementService,
    );

    const result = await service.updateExam(
      examId,
      examInput({
        questions: [{ questionId: topicId, points: 1, order: 0 }],
        settings,
      }),
      teacherId,
    );

    expect(update).toHaveBeenCalledTimes(1);
    expect(result.published).toBe(true);
    expect(result.status).toBe(ExamStatus.SCHEDULED);
    expect(sendAutomaticClassNotification).toHaveBeenCalledWith(
      teacherId,
      classId,
      subjectId,
      expect.stringContaining('Bài kiểm tra đã cập nhật'),
      expect.stringContaining('lịch bài kiểm tra'),
      {
        examId,
        studentActionUrl: `/student/exams/${examId}`,
      },
    );
  });

  it('filters student exams by active class enrollments', async () => {
    const examFindMany = jest.fn().mockResolvedValue([]);
    const prisma = {
      classStudentEnrollment: {
        findMany: jest.fn().mockResolvedValue([{ classId }]),
      },
      examRecipient: { findMany: jest.fn().mockResolvedValue([]) },
      exam: { findMany: examFindMany },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await service.listExams({
      id: studentId,
      sessionId: 'session-id',
      accountName: 'student',
      role: UserRole.STUDENT,
      status: UserStatus.ACTIVE,
    });

    expect(examFindMany).toHaveBeenCalledWith({
      where: {
        AND: [
          { NOT: { kind: ExamKind.STUDY_COACH } },
          { OR: [{ classId: { in: [classId] }, published: true, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] }, { id: { in: [] } }] },
        ],
      },
      orderBy: { updatedAt: 'desc' },
    });
  });

  it('returns the current student attempt state in the assigned exam list', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T08:55:00.000Z'));
    const exam = examRecord();
    const prisma = {
      classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([{ classId }]) },
      examRecipient: { findMany: jest.fn().mockResolvedValue([]) },
      exam: { findMany: jest.fn().mockResolvedValue([exam]) },
      examAttempt: {
        findMany: jest.fn().mockResolvedValue([
          {
            id: attemptId,
            examId,
            studentId,
            status: AttemptStatus.IN_PROGRESS,
            startedAt: new Date('2026-08-23T08:30:00.000Z'),
            expiresAt: new Date('2026-08-23T09:15:00.000Z'),
            submittedAt: null,
          },
        ]),
      },
      user: { findMany: jest.fn().mockResolvedValue([{ id: teacherId, fullName: 'Giáo viên A' }]) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    const [assignedExam] = await service.listExams(studentUser());

    expect(assignedExam.studentStatus).toBe('IN_PROGRESS');
    expect(assignedExam.currentAttempt?.id).toBe(attemptId);
    expect(assignedExam.currentAttempt?.expiresAt).toEqual(new Date('2026-08-23T09:15:00.000Z'));
    expect(assignedExam.canStart).toBe(false);
  });

  it('returns forbidden when a student requests an exam from another class', async () => {
    const prisma = {
      exam: { findFirst: jest.fn().mockResolvedValue(examRecord()) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue(null) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(service.getExam(examId, studentUser())).rejects.toBeInstanceOf(ForbiddenException);
  });

  it('sets attempt expiration from duration when it occurs before exam end', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T08:30:00.000Z'));
    const exam = {
      ...examRecord(),
      questions: [{ questionId: topicId, points: 1, order: 0 }],
      totalPoints: 1,
    };
    const create = jest.fn().mockImplementation(({ data }) =>
      Promise.resolve({
        id: attemptId,
        ...data,
        status: AttemptStatus.IN_PROGRESS,
        submittedAt: null,
        score: null,
        correctCount: null,
        durationSeconds: null,
        createdAt: new Date(),
        updatedAt: new Date(),
      }),
    );
    const prisma = {
      ...academicScope(),
      $transaction: jest.fn((work: (tx: Prisma.TransactionClient) => Promise<unknown>) => work(prisma)),
      exam: { findFirst: jest.fn().mockResolvedValue(exam) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      examAttempt: { findMany: jest.fn().mockResolvedValue([]), create },
      question: {
        findMany: jest.fn().mockResolvedValue([
          {
            id: topicId,
            type: QuestionType.SINGLE_CHOICE,
            options: [
              { id: 'a', label: 'A', text: '4' },
              { id: 'b', label: 'B', text: '5' },
            ],
            correctOptionIds: ['a'],
          },
        ]),
      },
      user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Học sinh A' }) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    const attempt = await service.startAttempt(exam.id, studentUser());

    expect(attempt.expiresAt).toEqual(new Date('2026-08-23T09:15:00.000Z'));
    const [createCall] = create.mock.calls as unknown as Array<[{ data: Record<string, unknown> }]>;
    expect(createCall[0].data).toMatchObject({
      questionSnapshot: [
        {
          questionId: topicId,
          points: 1,
          order: 0,
          type: QuestionType.SINGLE_CHOICE,
          correctOptionIds: ['a'],
        },
      ],
      questionCount: 1,
      maxScore: 1,
      analyticsVersion: 1,
    });
  });

  it('refuses to create an attempt when a protected exam access code is wrong', async () => {
    const exam = { ...examRecord(), requiresAccessCode: true, accessCodeHash: 'argon-hash' };
    const findMany = jest.fn().mockResolvedValue([]);
    const create = jest.fn();
    const prisma = {
      exam: { findFirst: jest.fn().mockResolvedValue(exam) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      examAttempt: { findMany, create },
      user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Học sinh A' }) },
    } as unknown as PrismaService;
    const passwordHasher = {
      hash: jest.fn(),
      verify: jest.fn().mockResolvedValue(false),
    };
    const service = new AssessmentService(withAudienceMocks(prisma), passwordHasher);

    await expect(service.startAttempt(exam.id, studentUser(), 'wrong-code')).rejects.toBeInstanceOf(
      ForbiddenException,
    );
    expect(passwordHasher.verify).toHaveBeenCalledWith('argon-hash', 'wrong-code');
    expect(create).not.toHaveBeenCalled();
  });

  it('reuses the active attempt when the student refreshes or starts again', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T08:55:00.000Z'));
    const exam = examRecord();
    const activeAttempt = {
      id: attemptId,
      examId,
      studentId,
      studentName: 'Học sinh A',
      status: AttemptStatus.IN_PROGRESS,
      startedAt: new Date('2026-08-23T08:30:00.000Z'),
      expiresAt: new Date('2026-08-23T09:15:00.000Z'),
      autoSubmitEligible: true,
      submittedAt: null,
      answers: [],
      score: null,
      correctCount: null,
      durationSeconds: null,
      createdAt: new Date(),
      updatedAt: new Date(),
    };
    const create = jest.fn();
    const prisma = {
      ...academicScope(),
      exam: { findFirst: jest.fn().mockResolvedValue(exam) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      examAttempt: { findMany: jest.fn().mockResolvedValue([activeAttempt]), create },
      user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Giáo viên A' }) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    const attempt = await service.startAttempt(exam.id, studentUser());

    expect(attempt.id).toBe(attemptId);
    expect(attempt.expiresAt).toEqual(new Date('2026-08-23T09:15:00.000Z'));
    if (!attempt.expiresAt) throw new Error('Expected the existing attempt expiration');
    expect(attempt.expiresAt.getTime() - Date.now()).toBe(20 * 60_000);
    expect(create).not.toHaveBeenCalled();
  });

  it('sets attempt expiration to the earlier of duration and exam end time', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T09:40:00.000Z'));
    const exam = {
      termId,
      id: '66c9f848f3512d670b292005',
      teacherId,
      title: 'Kiểm tra',
      subjectId,
      subjectName: 'Toán',
      classId,
      className: '12A1',
      topicName: '',
      description: '',
      status: ExamStatus.ONGOING,
      published: true,
      questions: [],
      totalPoints: 0,
      settings: {
        startsAt: '2026-08-23T08:00:00.000Z',
        endsAt: '2026-08-23T10:00:00.000Z',
        durationMinutes: 45,
        attemptsAllowed: 1,
      },
      createdAt: new Date(),
      updatedAt: new Date(),
      deletedAt: null,
    };
    const attemptFindMany = jest.fn().mockResolvedValueOnce([]).mockResolvedValueOnce([]);
    const attemptCreate = jest.fn().mockImplementation(({ data }) =>
      Promise.resolve({
        id: '66c9f848f3512d670b292006',
        ...data,
        status: AttemptStatus.IN_PROGRESS,
        submittedAt: null,
        score: null,
        correctCount: null,
        durationSeconds: null,
        createdAt: new Date(),
        updatedAt: new Date(),
      }),
    );
    const prisma = {
      ...academicScope(),
      $transaction: jest.fn((work: (tx: Prisma.TransactionClient) => Promise<unknown>) => work(prisma)),
      exam: { findFirst: jest.fn().mockResolvedValue(exam) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      examAttempt: { findMany: attemptFindMany, create: attemptCreate },
      user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Học sinh A' }) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    const attempt = await service.startAttempt(exam.id, {
      id: studentId,
      sessionId: 'session-id',
      accountName: 'student',
      role: UserRole.STUDENT,
      status: UserStatus.ACTIVE,
    });

    expect(attempt.expiresAt).toEqual(new Date('2026-08-23T10:00:00.000Z'));
    const [createCall] = attemptCreate.mock.calls as unknown as Array<
      [{ data: { studentId: string; expiresAt: Date } }]
    >;
    expect(createCall[0].data.studentId).toBe(studentId);
    expect(createCall[0].data.expiresAt).toEqual(new Date('2026-08-23T10:00:00.000Z'));
  });

  it('returns forbidden when a student reads another student attempt', async () => {
    const prisma = {
      examAttempt: {
        findUnique: jest.fn().mockResolvedValue({
          id: attemptId,
          examId,
          studentId: '66c9f848f3512d670b292099',
        }),
      },
      exam: { findUnique: jest.fn().mockResolvedValue(examRecord()) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(service.getAttempt(attemptId, studentUser())).rejects.toBeInstanceOf(
      ForbiddenException,
    );
  });

  it('returns forbidden when a student updates another student attempt', async () => {
    const prisma = {
      examAttempt: {
        findUnique: jest.fn().mockResolvedValue({
          id: attemptId,
          examId,
          studentId: '66c9f848f3512d670b292099',
        }),
      },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(
      service.saveAnswer(
        attemptId,
        {
          questionId: topicId,
          selectedOptionIds: [],
          flagged: false,
        },
        studentId,
      ),
    ).rejects.toBeInstanceOf(ForbiddenException);
  });

  it('rejects answer updates after an attempt was submitted', async () => {
    const prisma = {
      examAttempt: {
        findUnique: jest.fn().mockResolvedValue({
          id: attemptId,
          examId,
          studentId,
          status: AttemptStatus.SUBMITTED,
        }),
      },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(
      service.saveAnswer(
        attemptId,
        {
          questionId: topicId,
          selectedOptionIds: ['a'],
          flagged: false,
        },
        studentId,
      ),
    ).rejects.toBeInstanceOf(BadRequestException);
  });

  it('does not expose answer keys and hides score when result display is disabled', async () => {
    const questionId = topicId;
    const exam = {
      ...examRecord({ showScoreImmediately: false }),
      questions: [{ questionId, points: 1, order: 0 }],
      totalPoints: 1,
    };
    const attempt = {
      id: attemptId,
      examId,
      studentId,
      studentName: 'Học sinh A',
      status: AttemptStatus.SUBMITTED,
      startedAt: new Date('2026-08-23T08:30:00.000Z'),
      expiresAt: new Date('2026-08-23T09:15:00.000Z'),
      submittedAt: new Date('2026-08-23T08:40:00.000Z'),
      answers: [{ questionId, selectedOptionIds: ['a'], essayText: '', flagged: false }],
      questionSnapshot: [
        {
          questionId,
          points: 1,
          order: 0,
          type: QuestionType.SINGLE_CHOICE,
          content: '2 + 2 bằng bao nhiêu?',
          options: [{ id: 'a', label: 'A', text: '4' }],
          correctOptionIds: ['a'],
          explanation: 'Vì 2 + 2 = 4',
        },
      ],
      score: 1,
      correctCount: 1,
      durationSeconds: 600,
      createdAt: new Date(),
      updatedAt: new Date(),
    };
    const prisma = {
      examAttempt: { findUnique: jest.fn().mockResolvedValue(attempt) },
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      question: {
        findMany: jest.fn().mockResolvedValue([
          {
            id: questionId,
            content: '2 + 2 bằng bao nhiêu?',
            type: QuestionType.SINGLE_CHOICE,
            options: [{ id: 'a', label: 'A', text: '4' }],
            correctOptionIds: ['a'],
            explanation: 'Vì 2 + 2 = 4',
          },
        ]),
      },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    const response = await service.getAttempt(attemptId, studentUser());
    const question = response.exam.questions[0]?.question as Record<string, unknown>;

    expect(response.score).toBeNull();
    expect(response.correctCount).toBeNull();
    expect(question).not.toHaveProperty('correctOptionIds');
    expect(question).not.toHaveProperty('explanation');
    expect(response.exam.questions[0]).not.toHaveProperty('correctOptionIds');
    expect(response.exam.questions[0]).not.toHaveProperty('explanation');
    expect(response).not.toHaveProperty('questionSnapshot');

    (exam.settings as Record<string, unknown>).showCorrectAnswers = true;
    const reviewResponse = await service.getAttempt(attemptId, studentUser());
    const reviewQuestion = reviewResponse.exam.questions[0]?.question as Record<string, unknown>;
    expect(reviewQuestion.correctOptionIds).toEqual(['a']);
    expect(reviewQuestion.explanation).toBe('Vì 2 + 2 = 4');
  });

  it('returns a stable exam code and presentation order for multiple versions', async () => {
    const questionIds = [topicId, classId, subjectId];
    const exam = {
      ...examRecord({
        examVersionCount: 3,
        shuffleQuestions: false,
        shuffleAnswers: false,
      }),
      questions: questionIds.map((questionId, order) => ({
        questionId,
        points: 1,
        order,
      })),
      totalPoints: 3,
    };
    const attempt = {
      id: attemptId,
      examId,
      studentId,
      studentName: 'Học sinh A',
      status: AttemptStatus.SUBMITTED,
      startedAt: new Date('2026-08-23T08:30:00.000Z'),
      expiresAt: new Date('2026-08-23T09:15:00.000Z'),
      submittedAt: new Date('2026-08-23T08:40:00.000Z'),
      answers: [],
      score: 0,
      correctCount: 0,
      durationSeconds: 600,
      createdAt: new Date(),
      updatedAt: new Date(),
    };
    const questions = questionIds.map((id, index) => ({
      id,
      content: `Câu hỏi ${index + 1}`,
      type: QuestionType.SINGLE_CHOICE,
      options: [
        { id: `${id}-a`, label: 'A', text: 'Đáp án 1' },
        { id: `${id}-b`, label: 'B', text: 'Đáp án 2' },
        { id: `${id}-c`, label: 'C', text: 'Đáp án 3' },
      ],
      correctOptionIds: [`${id}-a`],
      explanation: '',
    }));
    const prisma = {
      examAttempt: { findUnique: jest.fn().mockResolvedValue(attempt) },
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      classStudentEnrollment: {
        findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }),
      },
      question: { findMany: jest.fn().mockResolvedValue(questions) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    const first = await service.getAttempt(attemptId, studentUser());
    const second = await service.getAttempt(attemptId, studentUser());

    expect(first.examCode).toMatch(/^00[1-3]$/);
    expect(second.examCode).toBe(first.examCode);
    expect(second.exam.questions).toEqual(first.exam.questions);
    expect(first.exam.settings).toMatchObject({
      examVersionCount: 3,
      shuffleQuestions: true,
      shuffleAnswers: true,
    });
    expect(first.exam.questions.map((question) => question.order)).toEqual([0, 1, 2]);
    for (const examQuestion of first.exam.questions) {
      const question = examQuestion.question as {
        options: Array<{ label: string }>;
      };
      expect(question.options.map((option) => option.label)).toEqual(['A', 'B', 'C']);
    }
  });

  it('rejects answer updates after server-side attempt expiration', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T09:20:00.000Z'));
    const exam = examRecord();
    const attempt = {
      id: attemptId,
      examId,
      studentId,
      studentName: 'Học sinh A',
      status: AttemptStatus.IN_PROGRESS,
      startedAt: new Date('2026-08-23T08:30:00.000Z'),
      expiresAt: new Date('2026-08-23T09:15:00.000Z'),
      autoSubmitEligible: true,
      submittedAt: null,
      answers: [],
      score: null,
      correctCount: null,
      durationSeconds: null,
      createdAt: new Date(),
      updatedAt: new Date(),
    };
    const updateMany = jest.fn().mockResolvedValue({ count: 1 });
    const prisma = {
      examAttempt: { findUnique: jest.fn().mockResolvedValue(attempt), updateMany,
        findUniqueOrThrow: jest.fn().mockResolvedValueOnce(attempt).mockResolvedValue({ ...attempt, status: AttemptStatus.SUBMITTED }) },
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      question: { findMany: jest.fn().mockResolvedValue([]) },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(
      service.saveAnswer(
        attemptId,
        {
          questionId: topicId,
          selectedOptionIds: [],
          flagged: false,
        },
        studentId,
      ),
    ).rejects.toBeInstanceOf(BadRequestException);
    expect(updateMany).toHaveBeenCalledTimes(1);
  });

  it('does not auto-finalize a historical attempt without opt-in', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T09:20:00.000Z'));
    const attempt = {
      id: attemptId, examId, studentId, status: AttemptStatus.IN_PROGRESS,
      startedAt: new Date('2026-08-23T08:30:00.000Z'),
      expiresAt: new Date('2026-08-23T09:15:00.000Z'),
      autoSubmitEligible: null, answers: [],
    };
    const updateMany = jest.fn();
    const prisma = {
      examAttempt: { findUnique: jest.fn().mockResolvedValue(attempt), updateMany },
      exam: { findUnique: jest.fn().mockResolvedValue(examRecord()) },
    } as unknown as PrismaService;
    await expect(new AssessmentService(withAudienceMocks(prisma)).saveAnswer(attemptId, {
      questionId: topicId, selectedOptionIds: [], flagged: false,
    }, studentId)).rejects.toBeInstanceOf(BadRequestException);
    expect(updateMany).not.toHaveBeenCalled();
  });

  it('rejects an option that does not belong to the exam question', async () => {
    jest.useFakeTimers().setSystemTime(new Date('2026-08-23T08:40:00.000Z'));
    const questionId = topicId;
    const exam = {
      ...examRecord(),
      questions: [{ questionId, points: 1, order: 0 }],
    };
    const attempt = {
      id: attemptId,
      examId,
      studentId,
      status: AttemptStatus.IN_PROGRESS,
      startedAt: new Date('2026-08-23T08:30:00.000Z'),
      expiresAt: new Date('2026-08-23T09:15:00.000Z'),
      answers: [],
    };
    const update = jest.fn();
    const prisma = {
      examAttempt: { findUnique: jest.fn().mockResolvedValue(attempt), update },
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      question: {
        findFirst: jest.fn().mockResolvedValue({
          id: questionId,
          type: QuestionType.SINGLE_CHOICE,
          options: [{ id: 'a', label: 'A', text: '4' }],
        }),
      },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    await expect(
      service.saveAnswer(
        attemptId,
        {
          questionId,
          selectedOptionIds: ['hacked-option'],
          flagged: false,
        },
        studentId,
      ),
    ).rejects.toBeInstanceOf(BadRequestException);
    expect(update).not.toHaveBeenCalled();
  });

  it('scores multiple-choice answers on the backend when submitting', async () => {
    const questionId = topicId;
    const exam = {
      ...examRecord(),
      questions: [{ questionId, points: 1.005, order: 0 }],
      totalPoints: 1.005,
    };
    const attempt = {
      id: attemptId,
      examId,
      studentId,
      studentName: 'Học sinh A',
      status: AttemptStatus.IN_PROGRESS,
      startedAt: new Date(),
      expiresAt: new Date(Date.now() + 45 * 60_000),
      submittedAt: null,
      answers: [{ questionId, selectedOptionIds: ['a'], essayText: '', flagged: false }],
      questionSnapshot: [
        {
          questionId,
          points: 1.005,
          order: 0,
          type: QuestionType.SINGLE_CHOICE,
          options: [
            { id: 'a', label: 'A', text: '4' },
            { id: 'b', label: 'B', text: '5' },
          ],
          correctOptionIds: ['a'],
        },
      ],
      score: null,
      correctCount: null,
      durationSeconds: null,
      createdAt: new Date(),
      updatedAt: new Date(),
    };
    let storedAttempt = { ...attempt };
    const updateMany = jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => {
      storedAttempt = { ...storedAttempt, ...data };
      return Promise.resolve({ count: 1 });
    });
    const findMany = jest.fn().mockResolvedValue([
      {
        id: questionId,
        type: QuestionType.SINGLE_CHOICE,
        options: [
          { id: 'a', label: 'A', text: '4' },
          { id: 'b', label: 'B', text: '5' },
        ],
        correctOptionIds: ['b'],
      },
    ]);
    const prisma = {
      examAttempt: { findUnique: jest.fn().mockResolvedValue(attempt), updateMany,
        findUniqueOrThrow: jest.fn().mockImplementation(() => Promise.resolve(storedAttempt)) },
      exam: { findUnique: jest.fn().mockResolvedValue(exam) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      question: { findMany },
    } as unknown as PrismaService;
    const service = new AssessmentService(withAudienceMocks(prisma));

    const result = await service.submitAttempt(attemptId, studentId, {
      answers: [
        {
          questionId,
          selectedOptionIds: ['a'],
          essayText: '',
          flagged: false,
        },
      ],
    });

    expect(result.score).toBe(1.01);
    expect(result.correctCount).toBe(1);
    expect(findMany).not.toHaveBeenCalled();
    const updateCalls = updateMany.mock.calls as unknown as Array<
      [
        {
          where: { id: string; status: AttemptStatus };
          data: { status: AttemptStatus; score: number; correctCount: number };
        },
      ]
    >;
    const updateCall = updateCalls.at(-1)!;
    expect(updateCall[0].where).toEqual(expect.objectContaining({ id: attemptId, status: AttemptStatus.IN_PROGRESS }));
    expect(updateCall[0].data).toMatchObject({
      status: AttemptStatus.SUBMITTED,
      score: 1.01,
      correctCount: 1,
    });
  });
});

describe('frozen question image retention', () => {
  it.each([1, 0])(
    'keeps referenced images and removes unused images (references=%i)',
    async (references) => {
      const deletion = jest.fn().mockResolvedValue(undefined);
      const prisma = {
        question: {
          findFirst: jest.fn().mockResolvedValue({ id: topicId, imageKey: 'old-image.png' }),
          update: jest.fn(),
        },
        exam: { findMany: jest.fn().mockResolvedValue([]) },
        $runCommandRaw: jest.fn().mockResolvedValue({ n: references }),
      } as unknown as PrismaService;
      const storage = { deleteObject: deletion } as unknown as S3StorageService;
      await new AssessmentService(prisma, undefined, storage).removeQuestionImage(
        topicId,
        teacherId,
      );
      if (references) expect(deletion).not.toHaveBeenCalled();
      else expect(deletion).toHaveBeenCalledWith('old-image.png');
    },
  );
});
