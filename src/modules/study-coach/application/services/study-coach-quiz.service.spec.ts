import {
  AttemptStatus,
  Difficulty,
  ExamKind,
  ExamStatus,
  LearningEventType,
  LearningMaterialPurpose,
  Prisma,
  QuestionOrigin,
  QuestionType,
  StudyCoachContentStatus,
  StudyCoachProcessingStatus,
  UserRole,
} from '@prisma/client';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { UserRole as AppUserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { PrismaService } from '../../../../database/prisma.service';
import { StudyCoachOwnershipService } from './study-coach-ownership.service';
import { StudyCoachQuizService } from './study-coach-quiz.service';

const studentId = '507f1f77bcf86cd799439001';
const otherStudentId = '507f1f77bcf86cd799439002';
const examId = '507f1f77bcf86cd799439003';
const documentId = '507f1f77bcf86cd799439004';
const conceptId = '507f1f77bcf86cd799439005';
const jobId = '507f1f77bcf86cd799439006';
const questionIds = Array.from({ length: 35 }, (_, index) =>
  (index + 100).toString(16).padStart(24, '0'),
);
const student: AuthenticatedUser = {
  id: studentId,
  sessionId: 'session-a',
  role: AppUserRole.STUDENT,
  status: UserStatus.ACTIVE,
  accountName: 'student-a',
  permissions: ['study.read', 'study.create', 'study.submit'],
};
const otherStudent: AuthenticatedUser = { ...student, id: otherStudentId };

function cloneJson<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

function setup(questionCount = 3) {
  const exam = {
    id: examId,
    kind: ExamKind.STUDY_COACH,
    teacherId: null,
    ownerStudentId: studentId,
    sourceMaterialId: documentId,
    title: 'Biology Quiz',
    subjectId: 'subject-1',
    subjectName: 'Biology',
    classId: null,
    className: null,
    topicName: 'Cells',
    description: 'Review cells',
    keyword: '',
    status: ExamStatus.DRAFT,
    published: false,
    questions: questionIds.slice(0, questionCount).map((questionId, order) => ({ questionId, order, points: 1 })),
    questionBankSize: questionCount,
    generationVersion: 1,
    totalPoints: questionCount,
    settings: {},
    accessCodeHash: null,
    requiresAccessCode: false,
    createdAt: new Date('2026-01-01T00:00:00.000Z'),
    updatedAt: new Date('2026-01-01T00:00:00.000Z'),
    deletedAt: null,
  };
  const material = {
    id: documentId,
    ownerId: studentId,
    ownerRole: UserRole.STUDENT,
    purpose: LearningMaterialPurpose.STUDY_COACH,
    processingStatus: StudyCoachProcessingStatus.COMPLETED,
    deletedAt: null,
    originalName: 'biology.pdf',
  };
  const questions = questionIds.slice(0, questionCount).map((id, index) => ({
    id,
    teacherId: null,
    ownerStudentId: studentId,
    origin: QuestionOrigin.STUDY_COACH_AI,
    subjectId: 'subject-1',
    subjectName: 'Biology',
    topicId: null,
    topicName: 'Cells',
    content: `Question ${index + 1}`,
    type: index === 1 ? QuestionType.MULTIPLE_CHOICE : index === 2 ? QuestionType.TRUE_FALSE : QuestionType.SINGLE_CHOICE,
    difficulty: Difficulty.MEDIUM,
    options: [
      { id: 'option-1', label: 'A', text: 'A' },
      { id: 'option-2', label: 'B', text: 'B' },
      { id: 'option-3', label: 'C', text: 'C' },
    ],
    correctOptionIds: index === 1 ? ['option-1', 'option-3'] : ['option-2'],
    defaultPoints: 1,
    explanation: '',
    disabled: false,
    keyword: '',
    generatedQuestionId: null,
    generatedByAi: true,
    sourceMaterialId: documentId,
    source: {},
    sourceReferences: [{ documentId, sourceText: 'source' }],
    conceptIds: [conceptId],
    misconceptionTag: null,
    generationVersion: 1,
    generationJobId: jobId,
    imageKey: null,
    imageMimeType: null,
    imageEnabled: false,
    createdAt: new Date(),
    updatedAt: new Date(),
    deletedAt: null,
  }));
  let attempts = new Map<string, Record<string, unknown>>();
  let events = new Map<string, Record<string, unknown>>();
  let lock = Promise.resolve();
  let failAttemptUpdate = false;

  const client = (workingAttempts: typeof attempts, workingEvents: typeof events) => ({
    exam: {
      findMany: jest.fn().mockResolvedValue([exam]),
      findFirst: jest.fn(({ where }: { where: { id?: string; ownerStudentId?: string } }) =>
        Promise.resolve(
          (!where.id || where.id === exam.id) && where.ownerStudentId === exam.ownerStudentId ? exam : null,
        ),
      ),
    },
    learningMaterial: {
      findMany: jest.fn().mockResolvedValue([material]),
      findFirst: jest.fn(({ where }: { where: { id: string; ownerId: string } }) =>
        Promise.resolve(where.id === documentId && where.ownerId === studentId ? material : null),
      ),
    },
    question: {
      findMany: jest.fn().mockImplementation(({ where }: { where: { id: { in: string[] } } }) =>
        Promise.resolve(questions.filter((question) => where.id.in.includes(question.id))),
      ),
    },
    knowledgeConcept: {
      findMany: jest.fn().mockResolvedValue([
        { id: conceptId, documentId, status: StudyCoachContentStatus.ACTIVE },
      ]),
    },
    aiGenerationJob: {
      findMany: jest.fn().mockResolvedValue([
        {
          id: jobId,
          documentId,
          ownerStudentId: studentId,
          generationVersion: 1,
          kind: 'CONTENT_BUNDLE',
          status: StudyCoachProcessingStatus.COMPLETED,
        },
      ]),
    },
    conceptMastery: { findMany: jest.fn().mockResolvedValue([]) },
    user: { findUnique: jest.fn().mockResolvedValue({ id: studentId, fullName: 'Student A' }) },
    examAttempt: {
      findMany: jest.fn().mockImplementation(({ where }: { where?: { status?: AttemptStatus } } = {}) =>
        Promise.resolve(
          [...workingAttempts.values()].filter(
            (attempt) => !where?.status || attempt.status === where.status,
          ),
        ),
      ),
      findFirst: jest.fn(({ where }: { where: { id?: string; examId?: string; studentId: string; status?: AttemptStatus } }) =>
        Promise.resolve(
          [...workingAttempts.values()].find(
            (attempt) =>
              (!where.id || attempt.id === where.id) &&
              (!where.examId || attempt.examId === where.examId) &&
              attempt.studentId === where.studentId &&
              (!where.status || attempt.status === where.status),
          ) ?? null,
        ),
      ),
      count: jest.fn().mockImplementation(() => Promise.resolve(workingAttempts.size)),
      create: jest.fn(({ data }: { data: Record<string, unknown> }) => {
        if (workingAttempts.has(String(data.id))) throw duplicateError();
        const created = { ...data, submittedAt: null, score: null, correctCount: null, durationSeconds: null, createdAt: new Date(), updatedAt: new Date() };
        workingAttempts.set(String(data.id), created);
        return Promise.resolve(created);
      }),
      update: jest.fn(({ where, data }: { where: { id: string }; data: Record<string, unknown> }) => {
        if (failAttemptUpdate) throw new Error('attempt update failed');
        const current = workingAttempts.get(where.id);
        if (!current) throw new Error('missing attempt');
        const updated = { ...current, ...data, updatedAt: new Date() };
        workingAttempts.set(where.id, updated);
        return Promise.resolve(updated);
      }),
    },
    learningEvent: {
      findUnique: jest.fn(({ where }: { where: { studentId_clientEventId?: { studentId: string; clientEventId: string } } }) => {
        const key = where.studentId_clientEventId;
        return Promise.resolve(
          key
            ? [...workingEvents.values()].find(
                (event) => event.studentId === key.studentId && event.clientEventId === key.clientEventId,
              ) ?? null
            : null,
        );
      }),
      create: jest.fn(({ data }: { data: Record<string, unknown> }) => {
        if (
          workingEvents.has(String(data.id)) ||
          [...workingEvents.values()].some(
            (event) => event.studentId === data.studentId && event.clientEventId === data.clientEventId,
          )
        ) {
          throw duplicateError();
        }
        workingEvents.set(String(data.id), { ...data });
        return Promise.resolve(data);
      }),
    },
  });

  const root = client(attempts, events);
  root.examAttempt.findMany = jest.fn(
    ({ where }: { where?: { status?: AttemptStatus } } = {}) =>
      Promise.resolve(
        [...attempts.values()].filter(
          (attempt) => !where?.status || attempt.status === where.status,
        ),
      ),
  );
  const prisma = {
    ...root,
    $transaction: jest.fn((callback: (transaction: ReturnType<typeof client>) => Promise<unknown>) => {
      const execution = lock.then(async () => {
        const workingAttempts = new Map(
          [...attempts].map(([id, attempt]) => [id, { ...attempt, answers: cloneJson(attempt.answers), questionSnapshot: cloneJson(attempt.questionSnapshot) }]),
        );
        const workingEvents = new Map([...events].map(([id, event]) => [id, { ...event, metadata: cloneJson(event.metadata) }]));
        const result = await callback(client(workingAttempts, workingEvents));
        attempts = workingAttempts;
        events = workingEvents;
        return result;
      });
      lock = execution.then(() => undefined, () => undefined);
      return execution;
    }),
  };
  const masteryApply = jest.fn().mockResolvedValue({
    eventId: 'event',
    applied: true,
    invalidConceptIds: [],
    updatedConceptIds: [conceptId],
  });
  const service = new StudyCoachQuizService(
    prisma as unknown as PrismaService,
    new StudyCoachOwnershipService(),
    {
      applyQuestionAnswered: masteryApply,
    } as never,
  );
  return {
    service,
    exam,
    questions,
    attempts: () => [...attempts.values()],
    events: () => [...events.values()],
    masteryApply,
    failNextAttemptUpdate: () => { failAttemptUpdate = true; },
  };
}

function duplicateError() {
  return new Prisma.PrismaClientKnownRequestError('duplicate', {
    code: 'P2002',
    clientVersion: 'test',
  });
}

async function start(setupResult: ReturnType<typeof setup>, clientEventId = 'start-1') {
  return setupResult.service.start(student, examId, { clientEventId });
}

function correctIndexes(state: ReturnType<typeof setup>, questionId: string): number[] {
  const snapshot = state.attempts()[0].questionSnapshot as Array<{
    questionId: string;
    correctOptionIndexes: number[];
  }>;
  return snapshot.find((question) => question.questionId === questionId)!.correctOptionIndexes;
}

describe('StudyCoachQuizService', () => {
  it('uses all available questions up to the server limit, stores a fixed snapshot, and never leaks the answer key', async () => {
    const state = setup();
    const result = await start(state);
    expect(result).toMatchObject({ status: AttemptStatus.IN_PROGRESS, totalQuestions: 3 });
    expect(result.questions).toHaveLength(3);
    for (const question of result.questions) {
      expect(question).not.toHaveProperty('correctOptionIndexes');
      expect(question).not.toHaveProperty('correctOptionIds');
    }
    const stored = state.attempts()[0];
    expect(stored.questionSnapshot).toHaveLength(3);
    expect(state.events().filter((event) => event.eventType === LearningEventType.QUIZ_STARTED)).toHaveLength(1);
  });

  it('caps an automatically sized quiz at 30 questions', async () => {
    const state = setup(35);

    const result = await start(state);

    expect(result.totalQuestions).toBe(30);
    expect(result.questions).toHaveLength(30);
    expect(state.attempts()[0].questionSnapshot).toHaveLength(30);
  });

  it('resumes an active attempt and does not create another start event', async () => {
    const state = setup();
    const first = await start(state);
    const resumed = await state.service.start(student, examId, { clientEventId: 'start-2' });
    expect(resumed.attemptId).toBe(first.attemptId);
    expect(state.attempts()).toHaveLength(1);
    expect(state.events()).toHaveLength(1);
  });

  it('returns a business error instead of creating an empty quiz', async () => {
    const state = setup(0);
    await expect(start(state)).rejects.toMatchObject({ response: { errorCode: 'QUIZ_QUESTION_BANK_EMPTY' } });
    expect(state.attempts()).toHaveLength(0);
  });

  it('scores from the immutable attempt snapshot after the live question changes', async () => {
    const state = setup();
    const attempt = await start(state);
    const first = attempt.questions[0];
    const storedSnapshot = state.attempts()[0].questionSnapshot as Array<Record<string, unknown>>;
    const snapshot = storedSnapshot.find((item) => item.questionId === first.questionId)!;
    const correct = snapshot.correctOptionIndexes as number[];
    const live = state.questions.find((question) => question.id === first.questionId)!;
    live.content = 'Changed live question';
    live.correctOptionIds = ['option-3'];
    live.disabled = true;
    Object.assign(live, { deletedAt: new Date() });
    const result = await state.service.answer(student, attempt.attemptId, {
      questionId: first.questionId,
      selectedOptionIndexes: correct,
      clientEventId: 'answer-snapshot',
    });
    expect(result).not.toHaveProperty('isCorrect');
    expect(result).not.toHaveProperty('score');
    const inProgress = await state.service.start(student, examId, { clientEventId: 'resume-redacted' });
    if (!('answers' in inProgress)) throw new Error('Expected an in-progress attempt');
    expect(inProgress.answers[0]).not.toHaveProperty('isCorrect');
    expect(inProgress.answers[0]).not.toHaveProperty('score');
    const final = await state.service.submit(student, attempt.attemptId, {
      clientEventId: 'submit-snapshot',
    });
    expect(final).toMatchObject({ correctCount: 1, status: AttemptStatus.SUBMITTED });
    const answerEvent = state.events().find(
      (event) => event.eventType === LearningEventType.QUESTION_ANSWERED,
    )!;
    expect(answerEvent.metadata).not.toHaveProperty('correctOptionIndexes');
    expect(answerEvent.metadata).not.toHaveProperty('correctOptionIds');
    expect(state.masteryApply).toHaveBeenCalledTimes(1);
    const masteryCalls = state.masteryApply.mock.calls as unknown as Array<
      [unknown, Record<string, unknown>, unknown]
    >;
    expect(masteryCalls[0][1]).toMatchObject({
      eventType: LearningEventType.QUESTION_ANSWERED,
      attemptId: attempt.attemptId,
    });
    expect(masteryCalls[0][2]).toEqual(state.attempts()[0].questionSnapshot);
  });

  it('persists one answer/event for concurrent identical retries', async () => {
    const state = setup();
    const attempt = await start(state);
    const question = attempt.questions[0];
    const request = {
      questionId: question.questionId,
      selectedOptionIndexes: correctIndexes(state, question.questionId),
      clientEventId: 'answer-concurrent',
    };
    const [left, right] = await Promise.all([
      state.service.answer(student, attempt.attemptId, request),
      state.service.answer(student, attempt.attemptId, request),
    ]);
    expect([left.idempotentReplay, right.idempotentReplay].sort()).toEqual([false, true]);
    expect((state.attempts()[0].answers as unknown[])).toHaveLength(1);
    expect(state.events().filter((event) => event.eventType === LearningEventType.QUESTION_ANSWERED)).toHaveLength(1);
  });

  it('locks a submitted question even when a different client event is used', async () => {
    const state = setup();
    const attempt = await start(state);
    const questionId = attempt.questions[0].questionId;
    await state.service.answer(student, attempt.attemptId, { questionId, selectedOptionIndexes: [1], clientEventId: 'answer-a' });
    await expect(
      state.service.answer(student, attempt.attemptId, { questionId, selectedOptionIndexes: [0], clientEventId: 'answer-b' }),
    ).rejects.toMatchObject({ response: { errorCode: 'QUESTION_ALREADY_ANSWERED' } });
  });

  it('rolls back the learning event when answer persistence fails', async () => {
    const state = setup();
    const attempt = await start(state);
    state.failNextAttemptUpdate();
    await expect(
      state.service.answer(student, attempt.attemptId, {
        questionId: attempt.questions[0].questionId,
        selectedOptionIndexes: [1],
        clientEventId: 'answer-fails',
      }),
    ).rejects.toThrow('attempt update failed');
    expect(state.events().filter((event) => event.eventType === LearningEventType.QUESTION_ANSWERED)).toHaveLength(0);
  });

  it('rolls back the answer event when concept mastery processing fails', async () => {
    const state = setup();
    const attempt = await start(state);
    state.masteryApply.mockRejectedValueOnce(new Error('mastery update failed'));
    await expect(
      state.service.answer(student, attempt.attemptId, {
        questionId: attempt.questions[0].questionId,
        selectedOptionIndexes: [1],
        clientEventId: 'mastery-fails',
      }),
    ).rejects.toThrow('mastery update failed');
    expect(state.events().filter((event) => event.eventType === LearningEventType.QUESTION_ANSWERED)).toHaveLength(0);
    expect(state.attempts()[0].answers).toEqual([]);
  });

  it('submits atomically, counts unanswered separately, and is concurrent retry safe', async () => {
    const state = setup();
    const attempt = await start(state);
    await state.service.answer(student, attempt.attemptId, {
      questionId: attempt.questions[0].questionId,
      selectedOptionIndexes: correctIndexes(state, attempt.questions[0].questionId),
      clientEventId: 'answer-final',
    });
    const request = { clientEventId: 'submit-concurrent' };
    const [left, right] = await Promise.all([
      state.service.submit(student, attempt.attemptId, request),
      state.service.submit(student, attempt.attemptId, request),
    ]);
    expect(left).toMatchObject({ correctCount: 1, incorrectCount: 0, unansweredCount: 2, percentage: 33.33 });
    expect(right).toMatchObject({ correctCount: 1, unansweredCount: 2 });
    expect(state.events().filter((event) => event.eventType === LearningEventType.QUIZ_SUBMITTED)).toHaveLength(1);
  });

  it('exports an answer-safe worksheet and scores fill-blank answers from the immutable snapshot', async () => {
    const state = setup(1);
    (state.questions[0] as { type: QuestionType }).type = QuestionType.FILL_BLANK;
    state.questions[0].content = 'Vật chất di truyền là ___.';
    state.questions[0].options = [
      { id: 'option-1', label: 'A', text: 'ADN' },
      { id: 'option-2', label: 'B', text: 'DNA' },
    ];
    state.questions[0].correctOptionIds = ['option-1', 'option-2'];

    const exported = await state.service.exportQuestions(student, examId);
    expect(exported.questions).toEqual([
      expect.objectContaining({ type: QuestionType.FILL_BLANK, options: [] }),
    ]);
    expect(JSON.stringify(exported)).not.toContain('ADN');

    const attempt = await start(state);
    expect(attempt.questions[0]).toMatchObject({ type: QuestionType.FILL_BLANK, options: [] });
    const answer = await state.service.answer(student, attempt.attemptId, {
      questionId: attempt.questions[0].questionId,
      textAnswer: '  adn. ',
      clientEventId: 'fill-answer',
    });
    expect(answer).toMatchObject({ textAnswer: 'adn.' });
    expect(answer).not.toHaveProperty('isCorrect');

    const result = await state.service.submit(student, attempt.attemptId, {
      clientEventId: 'fill-submit',
    });
    expect(result).toMatchObject({ correctCount: 1, totalQuestions: 1 });
    expect(result.questions[0]).toMatchObject({
      textAnswer: 'adn.',
      correctAnswers: ['ADN', 'DNA'],
    });
  });

  it('lists only completed attempts in document-scoped quiz history', async () => {
    const state = setup();
    const attempt = await start(state);
    await state.service.answer(student, attempt.attemptId, {
      questionId: attempt.questions[0].questionId,
      selectedOptionIndexes: correctIndexes(state, attempt.questions[0].questionId),
      clientEventId: 'history-answer',
    });
    await state.service.submit(student, attempt.attemptId, {
      clientEventId: 'history-submit',
    });

    const history = await state.service.history(student, { documentId });

    expect(history).toMatchObject({ total: 1 });
    expect(history.items[0]).toMatchObject({
      attemptId: attempt.attemptId,
      examId,
      title: 'Biology Quiz',
      document: { id: documentId, name: 'biology.pdf' },
      totalQuestions: 3,
      answeredCount: 1,
      correctCount: 1,
      incorrectCount: 0,
      unansweredCount: 2,
      percentage: 33.33,
    });
  });

  it('does not create mastery evidence for unanswered questions', async () => {
    const state = setup();
    const attempt = await start(state);
    const result = await state.service.submit(student, attempt.attemptId, {
      clientEventId: 'submit-unanswered',
    });
    expect(result).toMatchObject({ correctCount: 0, incorrectCount: 0, unansweredCount: 3 });
    expect(state.masteryApply).not.toHaveBeenCalled();
    expect(state.events().filter((event) => event.eventType === LearningEventType.QUESTION_ANSWERED)).toHaveLength(0);
  });

  it('keeps answer versus final-submit race in a valid terminal state', async () => {
    const state = setup();
    const attempt = await start(state);
    const answerPromise = state.service.answer(student, attempt.attemptId, {
      questionId: attempt.questions[0].questionId,
      selectedOptionIndexes: correctIndexes(state, attempt.questions[0].questionId),
      clientEventId: 'race-answer',
    });
    const submitPromise = state.service.submit(student, attempt.attemptId, { clientEventId: 'race-submit' });
    await Promise.all([answerPromise, submitPromise]);
    expect(state.attempts()[0]).toMatchObject({ status: AttemptStatus.SUBMITTED, correctCount: 1 });
    expect(state.events().filter((event) => event.eventType === LearningEventType.QUESTION_ANSWERED)).toHaveLength(1);
    expect(state.events().filter((event) => event.eventType === LearningEventType.QUIZ_SUBMITTED)).toHaveLength(1);
  });

  it.each(['start', 'attempt', 'answer', 'submit', 'result'])('returns not found for cross-student %s access', async (operation) => {
    const state = setup();
    const attempt = await start(state);
    if (operation === 'start') {
      await expect(
        state.service.start(otherStudent, examId, {
          clientEventId: 'idor-start',
        }),
      ).rejects.toMatchObject({ status: 404 });
      return;
    }
    const action = operation === 'attempt'
      ? state.service.getAttempt(otherStudent, attempt.attemptId)
      : operation === 'answer'
        ? state.service.answer(otherStudent, attempt.attemptId, { questionId: attempt.questions[0].questionId, selectedOptionIndexes: [1], clientEventId: 'idor-answer' })
        : operation === 'submit'
          ? state.service.submit(otherStudent, attempt.attemptId, { clientEventId: 'idor-submit' })
          : state.service.result(otherStudent, attempt.attemptId);
    await expect(action).rejects.toMatchObject({ status: 404 });
  });
});
