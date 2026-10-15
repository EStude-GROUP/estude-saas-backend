/* eslint-disable @typescript-eslint/no-unsafe-assignment -- Jest asymmetric matchers in assertions. */
import { BadRequestException, ConflictException, ForbiddenException } from '@nestjs/common';
import { Prisma, QuestionType } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { UnifiedGradebookService } from '../../../academic-data/application/services/unified-gradebook.service';
import { CreateMakeupExamDto } from '../dto/exam.dto';
import { AssessmentService } from './assessment.service';

const rootId = '000000000000000000000001', teacherId = '000000000000000000000002';
const studentId = '000000000000000000000003', childId = '000000000000000000000004';
const q = (id: string, type: QuestionType = QuestionType.SINGLE_CHOICE) => ({ questionId: id, points: 5, order: 0,
  type, content: 'Câu hỏi', options: [{ id: 'a', label: 'A', text: 'Một' }, { id: 'b', label: 'B', text: 'Hai' }], correctOptionIds: ['a'] });
const source = () => ({ id: rootId, teacherId, classId: 'class', subjectId: 'subject', termId: 'term',
  kind: 'ASSIGNED_EXAM', published: true, deletedAt: null, archivedAt: null, makeupOfExamId: null, lessonId: null,
  totalPoints: 10, title: 'Bài gốc', className: 'Lớp kiểm thử', subjectName: 'Môn kiểm thử',
  topicName: '', description: '', questions: [q('q1'), { ...q('q2'), order: 1 }],
  settings: { startsAt: '2026-10-01T01:00:00Z', endsAt: '2026-10-01T02:00:00Z', answerReleasePolicy: 'NEVER' },
  updatedAt: new Date('2026-10-02T00:00:00Z'), resultStatus: 'UNPUBLISHED', status: 'ENDED' } as unknown as Prisma.ExamGetPayload<object>);

function setup() {
  const exam = source();
  let stored = { id: 'attempt', examId: rootId, studentId, score: 5, maxScore: 10,
    status: 'SUBMITTED', gradingStatus: 'FINALIZED', questionSnapshot: exam.questions, manualGrades: [],
    answers: [{ questionId: 'q1', selectedOptionIds: ['b'] }, { questionId: 'q2', selectedOptionIds: ['a'] }],
    submittedAt: new Date('2026-10-01T01:15:00Z'), updatedAt: new Date('2026-10-01T01:15:00Z') };
  const db = {
    exam: { findUnique: jest.fn().mockResolvedValue(exam), findMany: jest.fn().mockResolvedValue([]),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }), update: jest.fn().mockResolvedValue(exam), create: jest.fn() },
    examAttempt: { count: jest.fn().mockResolvedValue(0), findMany: jest.fn().mockImplementation(() => Promise.resolve([stored])),
      updateMany: jest.fn().mockImplementation(({ data }: { data: Record<string, unknown> }) => {
        stored = { ...stored, ...data }; return Promise.resolve({ count: 1 });
      }) },
    examRecipient: { findMany: jest.fn().mockResolvedValue([]), create: jest.fn().mockResolvedValue({}) },
    classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([{ id: 'enrollment', studentId }]) },
    term: { findUnique: jest.fn().mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'ACTIVE' }),
      updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    academicYear: { findUnique: jest.fn().mockResolvedValue({ id: 'year', status: 'ACTIVE' }), updateMany: jest.fn().mockResolvedValue({ count: 1 }) },
    gradeItem: { findUnique: jest.fn().mockResolvedValue({ id: 'item', sourceKey: `EXAM:${rootId}`, maxScore: 10, status: 'ACTIVE' }) },
    examStudentTeacherReview: { findUnique: jest.fn().mockResolvedValue(null) },
    gradeRecordAudit: { create: jest.fn().mockResolvedValue({}) },
    subject: { findUnique: jest.fn().mockResolvedValue({ id: 'subject' }) },
    $transaction: jest.fn(),
  };
  db.$transaction.mockImplementation((work: (tx: typeof db) => Promise<unknown>) => work(db));
  const grades = { touchOpenTerm: jest.fn().mockResolvedValue(undefined), setGrade: jest.fn().mockResolvedValue({}), ensureSourceItem: jest.fn() };
  const service = new AssessmentService(db as unknown as PrismaService, undefined, undefined, undefined, undefined,
    grades as unknown as UnifiedGradebookService);
  const internals = service as unknown as { requireExam: () => Promise<Prisma.ExamGetPayload<object>>;
    touchExamTeacher: () => Promise<void>; validateExamInput: () => Promise<unknown>; validateExamLesson: () => Promise<void>;
    resolveExamTerm: () => Promise<unknown>; snapshotExamQuestions: () => Promise<unknown> };
  jest.spyOn(internals, 'requireExam').mockResolvedValue(exam);
  jest.spyOn(internals, 'touchExamTeacher').mockResolvedValue(undefined);
  jest.spyOn(internals, 'validateExamInput').mockResolvedValue({ schoolClass: { name: 'Lớp' }, subject: { name: 'Môn' } });
  jest.spyOn(internals, 'validateExamLesson').mockResolvedValue(undefined);
  jest.spyOn(internals, 'resolveExamTerm').mockResolvedValue({ term: { id: 'term' }, academicYearId: 'year' });
  jest.spyOn(internals, 'snapshotExamQuestions').mockResolvedValue([q('new')]);
  return { exam, db, grades, service, internals, getStored: () => stored };
}
const decision = (mode: 'FULL_CREDIT' | 'EXCLUDE' | 'CORRECT_KEY' = 'FULL_CREDIT') => ({ questionId: 'q1', mode,
  reason: 'Câu hỏi bị lỗi trong đề', expectedUpdatedAt: source().updatedAt.toISOString(), correctOptionIds: ['b'] });
const makeupDto = () => ({ title: 'Thi bù', classId: 'class', subjectId: 'subject', studentIds: [studentId],
  questions: [q('new')], settings: { startsAt: '2026-10-04T01:00:00Z', endsAt: '2026-10-04T02:00:00Z', durationMinutes: 30,
    attemptsAllowed: 1, shuffleQuestions: false, shuffleAnswers: false, showScoreImmediately: false, showCorrectAnswers: false },
  requestKey: 'makeup-unique-request', reason: 'Nghỉ ốm có xác nhận' } as unknown as CreateMakeupExamDto);

describe('Separate makeup paper and faulty-question recovery (transaction mocks)', () => {
  beforeEach(() => jest.useFakeTimers().setSystemTime(new Date('2026-10-03T00:00:00Z')));
  afterEach(() => jest.useRealTimers());

  it.each(['FULL_CREDIT', 'EXCLUDE', 'CORRECT_KEY'] as const)('%s rescoring keeps original maximum, history and published grades', async (mode) => {
    const { db, service, grades, getStored } = setup();
    await expect(service.resolveFaultyQuestion(rootId, teacherId, decision(mode))).resolves.toMatchObject({ regradedAttempts: 1, changedGrades: 1 });
    expect(getStored().score).toBe(10); expect(getStored().maxScore).toBe(10);
    expect(grades.setGrade).toHaveBeenCalledWith(db, expect.objectContaining({ rawScore: 10, publish: false }));
    expect(db.gradeRecordAudit.create).toHaveBeenCalledTimes(2);
    expect(db.exam.updateMany).toHaveBeenCalledWith(expect.objectContaining({ where: { id: rootId, updatedAt: source().updatedAt } }));
  });
  it('awards credit for an unanswered faulty essay and finalizes without inventing a manual grade', async () => {
    const { db, service, getStored } = setup();
    const questions = [q('q1', QuestionType.ESSAY), { ...q('q2'), order: 1 }];
    const fixture = { ...source(), questions }; db.exam.findUnique.mockResolvedValue(fixture);
    const ctx = service as unknown as { requireExam: () => Promise<Prisma.ExamGetPayload<object>> };
    jest.spyOn(ctx, 'requireExam').mockResolvedValue(fixture);
    await db.examAttempt.updateMany({ data: { questionSnapshot: questions, gradingStatus: 'PARTIAL' } });
    await service.resolveFaultyQuestion(rootId, teacherId, decision());
    expect(getStored()).toMatchObject({ score: 10, gradingStatus: 'FINALIZED', manualGrades: [] });
  });
  it.each(['running', 'personal', 'stale', 'locked', 'snapshot', 'source-cas'] as const)('fails closed for %s', async (caseName) => {
    const { db, grades, service } = setup();
    const dto = decision();
    if (caseName === 'running') db.examAttempt.count.mockResolvedValue(1);
    if (caseName === 'personal') db.examRecipient.findMany.mockResolvedValue([{ learningOverride: { endsAt: '2026-10-04T02:00:00Z' } }]);
    if (caseName === 'stale') dto.expectedUpdatedAt = '2026-10-01T00:00:00Z';
    if (caseName === 'locked') grades.touchOpenTerm.mockRejectedValue(new ConflictException('Học kỳ đã khóa'));
    if (caseName === 'snapshot') await db.examAttempt.updateMany({ data: { questionSnapshot: [] } });
    if (caseName === 'source-cas') db.exam.updateMany.mockResolvedValue({ count: 0 });
    await expect(service.resolveFaultyQuestion(rootId, teacherId, dto)).rejects.toBeInstanceOf(ConflictException);
    // The source CAS is last; a real transaction rolls all prior writes back.
    if (caseName !== 'source-cas') expect(grades.setGrade).not.toHaveBeenCalled();
  });
  it('rejects excluding all remaining points', async () => {
    const { service, internals, exam } = setup();
    jest.spyOn(internals, 'requireExam').mockResolvedValue({ ...exam, questions: [q('q1')] });
    await expect(service.resolveFaultyQuestion(rootId, teacherId, decision('EXCLUDE'))).rejects.toBeInstanceOf(BadRequestException);
  });
  it('creates only a DRAFT with selected audience and one original grade column', async () => {
    const { db, grades, service } = setup();
    db.exam.findUnique.mockImplementation(({ where }: { where: { id: string } }) => Promise.resolve(where.id === rootId ? source() : null));
    db.exam.create.mockImplementation(({ data }: { data: Record<string, unknown> }) => Promise.resolve({ ...source(), ...data }));
    await expect(service.createMakeupExam(rootId, makeupDto(), teacherId)).resolves.toMatchObject({ published: false, makeupOfExamId: rootId });
    expect(db.exam.create).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({
      requiredForCompletion: false, termId: 'term', makeupContext: expect.objectContaining({ studentIds: [studentId] }),
    }) }));
    expect(grades.ensureSourceItem).not.toHaveBeenCalled();
    expect(db.examRecipient.create).not.toHaveBeenCalled();
  });
  it.each(['reused-question', 'departed', 'context', 'locked'] as const)('denies unsafe makeup: %s', async (caseName) => {
    const { db, service } = setup(); const dto = makeupDto();
    db.exam.findUnique.mockImplementation(({ where }: { where: { id: string } }) => Promise.resolve(where.id === rootId ? source() : null));
    if (caseName === 'reused-question') dto.questions = [q('q1')];
    if (caseName === 'departed') db.classStudentEnrollment.findMany.mockResolvedValue([]);
    if (caseName === 'context') dto.classId = 'other';
    if (caseName === 'locked') db.term.findUnique.mockResolvedValue({ id: 'term', academicYearId: 'year', status: 'LOCKED' });
    await expect(service.createMakeupExam(rootId, dto, teacherId)).rejects.toThrow();
    expect(db.exam.create).not.toHaveBeenCalled();
  });
  it('publishes only selected recipients, without creating another grade item', async () => {
    const { db, exam, internals, service, grades } = setup();
    const child = { ...exam, id: childId, published: false, makeupOfExamId: rootId,
      makeupContext: { studentIds: [studentId] }, questions: [q('new')], requiredForCompletion: false,
      settings: { ...makeupDto().settings } } as unknown as Prisma.ExamGetPayload<object>;
    jest.spyOn(internals, 'requireExam').mockResolvedValue(child);
    db.exam.findUnique.mockImplementation(({ where }: { where: { id: string } }) => Promise.resolve(where.id === childId ? child : exam));
    db.exam.update.mockImplementation(({ data }: { data: Record<string, unknown> }) => Promise.resolve({ ...child, ...data }));
    await service.publishExam(childId, teacherId);
    expect(db.classStudentEnrollment.findMany).toHaveBeenCalledWith(expect.objectContaining({ where: expect.objectContaining({ studentId: { in: [studentId] } }) }));
    expect(db.examRecipient.create).toHaveBeenCalledTimes(1);
    expect(grades.ensureSourceItem).not.toHaveBeenCalled();
  });
  it('cannot expand a makeup audience through a late-enrolment exception', async () => {
    const { internals, exam, service } = setup();
    jest.spyOn(internals, 'requireExam').mockResolvedValue({ ...exam, makeupOfExamId: rootId, makeupContext: { studentIds: [studentId] } });
    await expect(service.grantExamException(childId, 'other', teacherId, {} as never)).rejects.toBeInstanceOf(ForbiddenException);
  });
  it('publishes highest normalized finalized score across original and makeup into original column', async () => {
    const { db, grades, service, internals, exam, getStored } = setup();
    const child = { ...exam, id: childId, makeupOfExamId: rootId };
    jest.spyOn(internals, 'requireExam').mockResolvedValue(child);
    db.exam.findMany.mockResolvedValue([{ id: childId }]);
    db.examAttempt.findMany.mockResolvedValue([{ ...getStored(), id: 'original', score: 8 },
      { ...getStored(), id: 'makeup', examId: childId, score: 3, maxScore: 5 }]);
    await service.publishExamResults(childId, teacherId);
    expect(db.gradeItem.findUnique).toHaveBeenCalledWith({ where: { sourceKey: `EXAM:${rootId}` } });
    expect(db.examAttempt.findMany).toHaveBeenCalledWith(expect.objectContaining({ where: expect.objectContaining({ examId: { in: [rootId, childId] } }) }));
    expect(grades.setGrade).toHaveBeenCalledWith(db, expect.objectContaining({ rawScore: 8, sourceAttemptId: 'original', publish: true }));
  });
});
