import { randomUUID } from 'node:crypto';
import { Prisma, PrismaClient, QuestionType } from '@prisma/client';
import { PrismaService } from '../src/database/prisma.service';
import { AssessmentService } from '../src/modules/assessment/application/services/assessment.service';
import { UnifiedGradebookService } from '../src/modules/academic-data/application/services/unified-gradebook.service';
import { ProgressService } from '../src/modules/academic-data/application/services/progress.service';
import { AuthenticatedUser } from '../src/common/interfaces/authenticated-user.interface';
import { UserRole } from '../src/common/enums/user-role.enum';
import { UserStatus } from '../src/common/enums/user-status.enum';

const integration = process.env.RUN_EXAM_COMPLETION_INTEGRATION === '1' ? describe : describe.skip;
integration('Exam completion with real MongoDB and rollback-only fixture', () => {
  const prisma = new PrismaClient();
  afterAll(async () => prisma.$disconnect());

  it('freezes questions, grades essay, preserves published score on regrade, and keeps history after archive', async () => {
    if (process.env.NODE_ENV === 'production') throw new Error('Never run Exam fixtures in production');
    const rollback = new Error('ROLLBACK_EXAM_COMPLETION_FIXTURE');
    const prefix = `exam_completion_${randomUUID().replace(/-/g, '').slice(0, 12)}`;
    let nowSpy: jest.SpyInstance | undefined;
    try {
      await prisma.$transaction(async (tx) => {
        const now = new Date();
        const startsAt = new Date(now.getTime() - 60_000);
        const endsAt = new Date(now.getTime() + 30 * 60_000);
        const year = await tx.academicYear.create({ data: {
          name: prefix, startsAt: new Date(now.getTime() - 86_400_000),
          endsAt: new Date(now.getTime() + 86_400_000), status: 'ACTIVE',
        } });
        const term = await tx.term.create({ data: {
          academicYearId: year.id, name: prefix, startsAt: year.startsAt,
          endsAt: year.endsAt, status: 'ACTIVE', deletedAt: null,
        } });
        const schoolClass = await tx.schoolClass.create({ data: {
          academicYearId: year.id, code: prefix, name: prefix,
        } });
        const subject = await tx.subject.create({ data: { code: prefix, name: prefix } });
        const teacher = await tx.user.create({ data: {
          accountName: `${prefix}_teacher`, fullName: prefix, passwordHash: 'no-login', role: 'TEACHER',
        } });
        const replacement = await tx.user.create({ data: {
          accountName: `${prefix}_replacement`, fullName: prefix, passwordHash: 'no-login', role: 'TEACHER',
        } });
        const student = await tx.user.create({ data: {
          accountName: `${prefix}_student`, fullName: prefix, passwordHash: 'no-login', role: 'STUDENT',
        } });
        await tx.classStudentEnrollment.create({ data: { classId: schoolClass.id, studentId: student.id } });
        await tx.subjectTeacherAssignment.create({ data: {
          classId: schoolClass.id, subjectId: subject.id, teacherId: teacher.id,
        } });
        const topic = await tx.classTopic.create({ data: { classId: schoolClass.id,
          subjectId: subject.id, teacherId: teacher.id, name: prefix,
          status: 'PUBLISHED', publishedAt: now } });
        const lesson = await tx.lesson.create({ data: { topicId: topic.id, title: prefix,
          createdBy: teacher.id, status: 'PUBLISHED', publishedAt: now } });
        const objective = await tx.question.create({ data: {
          teacherId: teacher.id, subjectId: subject.id, subjectName: prefix,
          content: 'Original objective question', type: QuestionType.SINGLE_CHOICE,
          difficulty: 'EASY', options: [{ id: 'a', text: 'Yes' }, { id: 'b', text: 'No' }],
          correctOptionIds: ['a'], defaultPoints: 8,
        } });
        const essay = await tx.question.create({ data: {
          teacherId: teacher.id, subjectId: subject.id, subjectName: prefix,
          content: 'Explain the answer', type: QuestionType.ESSAY,
          difficulty: 'EASY', options: [], correctOptionIds: [], defaultPoints: 2,
        } });
        const scoped = new Proxy(tx, { get(target, property) {
          if (property === '$transaction')
            return <T>(work: (client: Prisma.TransactionClient) => Promise<T>) => work(tx);
          return Reflect.get(target, property) as unknown;
        } });
        const db = scoped as unknown as PrismaService;
        const grades = new UnifiedGradebookService(db);
        const progress = new ProgressService(db);
        const service = new AssessmentService(db, undefined, undefined, undefined, undefined, grades, progress);
        const actor = (id: string, role: UserRole, permissions: string[]): AuthenticatedUser => ({
          id, role, permissions, accountName: prefix, status: UserStatus.ACTIVE, sessionId: 'fixture',
        });
        const teacherActor = actor(teacher.id, UserRole.TEACHER, ['exams.read', 'exams.submissions']);
        const studentActor = actor(student.id, UserRole.STUDENT, ['learning.read', 'learning.submit']);
        const input = {
          title: prefix, classId: schoolClass.id, className: prefix,
          subjectId: subject.id, subjectName: prefix, termId: term.id, lessonId: lesson.id,
          questions: [
            { questionId: objective.id, points: 8, order: 0 },
            { questionId: essay.id, points: 2, order: 1 },
          ],
          settings: { startsAt: startsAt.toISOString(), endsAt: endsAt.toISOString(),
            durationMinutes: 15, attemptsAllowed: 2, shuffleQuestions: false,
            shuffleAnswers: false, showScoreImmediately: true, showCorrectAnswers: true },
        };
        const created = await service.createExam(input, teacher.id);
        expect(created.published).toBe(false);
        await expect(service.getExam(created.id, studentActor)).rejects.toThrow();
        const published = await service.publishExam(created.id, teacher.id);
        expect(published.termId).toBe(term.id);
        expect(await tx.examRecipient.count({ where: { examId: created.id } })).toBe(1);
        expect(await tx.gradeItem.count({ where: { sourceKey: `EXAM:${created.id}` } })).toBe(1);
        nowSpy = jest.spyOn(Date, 'now').mockReturnValue(startsAt.getTime() - 1);
        await expect(service.startAttempt(created.id, studentActor)).rejects.toThrow();
        nowSpy.mockRestore();
        nowSpy = undefined;
        const started = await service.startAttempt(created.id, studentActor);
        expect((await service.startAttempt(created.id, studentActor)).id).toBe(started.id);
        expect(started.expiresAt?.getTime()).toBeLessThanOrEqual(endsAt.getTime());
        await tx.question.update({ where: { id: objective.id }, data: {
          content: 'Question Bank revised later', correctOptionIds: ['b'],
        } });
        expect((await service.getAttempt(started.id, studentActor)).exam.questions[0].question)
          .toMatchObject({ content: 'Original objective question' });
        await service.saveAnswer(started.id, { questionId: objective.id, selectedOptionIds: ['a'],
          flagged: false, clientSequence: 2 }, student.id);
        await service.saveAnswer(started.id, { questionId: objective.id, selectedOptionIds: ['b'],
          flagged: false, clientSequence: 1 }, student.id);
        const afterStale = await tx.examAttempt.findUniqueOrThrow({ where: { id: started.id } });
        expect(afterStale.answers).toEqual(expect.arrayContaining([expect.objectContaining({
          questionId: objective.id, selectedOptionIds: ['a'], clientSequence: 2,
        })]));
        const submitted = await service.submitAttempt(started.id, student.id, { answers: [
          { questionId: objective.id, selectedOptionIds: ['a'], flagged: false },
          { questionId: essay.id, selectedOptionIds: [], essayText: 'Reasoned answer', flagged: false },
        ] });
        expect(submitted.gradingStatus).toBe('PARTIAL');
        expect((await progress.studentCourse(student.id, schoolClass.id, subject.id)).completedLessons).toBe(0);
        expect(submitted.score).toBeNull();
        expect((await service.submitAttempt(started.id, student.id, { answers: [] })).id).toBe(started.id);
        expect(await tx.examAttempt.count({ where: { examId: created.id, studentId: student.id } })).toBe(1);
        expect((await service.getAttempt(started.id, studentActor)).score).toBeNull();
        await expect(service.getAttempt(started.id, actor(teacher.id, UserRole.STUDENT,
          ['learning.read']))).rejects.toThrow();
        const item = await tx.gradeItem.findUniqueOrThrow({ where: { sourceKey: `EXAM:${created.id}` } });
        expect(await tx.studentGrade.findUnique({ where: { gradeItemId_studentId: {
          gradeItemId: item.id, studentId: student.id,
        } } })).toMatchObject({ evaluationStatus: 'NOT_GRADED', publishedAt: null });
        await expect(service.gradeEssayAttempt(started.id, essay.id, replacement.id,
          { score: 1, reason: 'Not assigned yet' })).rejects.toThrow();
        await tx.subjectTeacherAssignment.update({ where: { classId_subjectId: {
          classId: schoolClass.id, subjectId: subject.id,
        } }, data: { teacherId: replacement.id } });
        await expect(service.gradeEssayAttempt(started.id, essay.id, replacement.id,
          { score: 3, reason: 'Invalid score' })).rejects.toThrow();
        await service.gradeEssayAttempt(started.id, essay.id, replacement.id,
          { score: 1, feedback: 'Clear explanation', reason: 'Initial essay grading' });
        const finalized = await service.finalizeManualAttempt(started.id, replacement.id,
          { reason: 'All essay questions graded' });
        expect(finalized.gradingStatus).toBe('FINALIZED');
        expect(finalized.score).toBe(9);
        expect((await progress.studentCourse(student.id, schoolClass.id, subject.id)).completedLessons).toBe(1);
        expect(await tx.studentLessonCompletion.count({ where: { studentId: student.id,
          lessonId: lesson.id } })).toBe(1);
        expect((await tx.studentGrade.findUniqueOrThrow({ where: { gradeItemId_studentId: {
          gradeItemId: item.id, studentId: student.id,
        } } })).publicationStatus).toBe('DRAFT');
        nowSpy = jest.spyOn(Date, 'now').mockReturnValue(endsAt.getTime() + 1);
        await expect(service.startAttempt(created.id, studentActor)).rejects.toThrow();
        await service.publishExamResults(created.id, replacement.id);
        expect((await service.getAttempt(started.id, studentActor)).score).toBe(9);
        const revised = await service.regradeAnswerKey(created.id, replacement.id, {
          questionId: objective.id, correctOptionIds: ['b'], reason: 'Correct answer corrected',
        });
        expect(revised.regradedAttempts).toBe(1);
        const draft = await tx.studentGrade.findUniqueOrThrow({ where: { gradeItemId_studentId: {
          gradeItemId: item.id, studentId: student.id,
        } } });
        expect(draft).toMatchObject({ rawScore: 1, publishedRawScore: 9,
          publicationStatus: 'DRAFT', publishedSourceAttemptId: started.id });
        const pendingResult = await service.getAttempt(started.id, studentActor);
        expect(pendingResult.score).toBe(9);
        expect(pendingResult.correctCount).toBeNull();
        expect(pendingResult).not.toHaveProperty('essayFeedback');
        expect(pendingResult.exam.questions[0].question).not.toHaveProperty('correctOptionIds');
        await service.publishExamResults(created.id, replacement.id);
        const republishedResult = await service.getAttempt(started.id, studentActor);
        expect(republishedResult.score).toBe(1);
        expect(republishedResult).toHaveProperty('essayFeedback');
        const report = await service.getClassReport(created.id, replacement.id);
        expect(report.summary).toMatchObject({ enrolledStudentCount: 1, submittedStudentCount: 1,
          finalizedStudentCount: 1, publishedStudentCount: 1, ungradedSubmittedAttemptCount: 0 });
        await service.archiveExam(created.id, replacement.id);
        expect(await tx.examAttempt.count({ where: { examId: created.id } })).toBe(1);
        expect(await tx.studentGrade.count({ where: { gradeItemId: item.id } })).toBe(1);
        nowSpy.mockRestore();
        nowSpy = undefined;
        const objectiveOnly = await tx.question.create({ data: {
          teacherId: replacement.id, subjectId: subject.id, subjectName: prefix,
          content: 'Objective-only question', type: QuestionType.TRUE_FALSE,
          difficulty: 'EASY', options: [{ id: 'yes', text: 'True' }, { id: 'no', text: 'False' }],
          correctOptionIds: ['yes'], defaultPoints: 10,
        } });
        const objectiveEndsAt = new Date(Date.now() + 30 * 60_000);
        const objectiveExam = await service.createExam({ ...input, title: `${prefix}_objective`,
          lessonId: undefined,
          questions: [{ questionId: objectiveOnly.id, points: 10, order: 0 }],
          settings: { ...input.settings, startsAt: new Date(Date.now() - 60_000).toISOString(),
            endsAt: objectiveEndsAt.toISOString(), showScoreImmediately: false, passingScore: 5,
            answerReleasePolicy: 'AFTER_RESULT_PUBLISHED' as const },
        }, replacement.id);
        await service.publishExam(objectiveExam.id, replacement.id);
        const objectiveAttempt = await service.startAttempt(objectiveExam.id, studentActor);
        const objectiveSubmitted = await service.submitAttempt(objectiveAttempt.id, student.id, { answers: [
          { questionId: objectiveOnly.id, selectedOptionIds: ['no'], flagged: false },
        ] });
        expect(objectiveSubmitted).toMatchObject({ gradingStatus: 'FINALIZED', score: null });
        const objectiveItem = await tx.gradeItem.findUniqueOrThrow({ where: {
          sourceKey: `EXAM:${objectiveExam.id}`,
        } });
        expect(await tx.studentGrade.findUniqueOrThrow({ where: { gradeItemId_studentId: {
          gradeItemId: objectiveItem.id, studentId: student.id,
        } } })).toMatchObject({ rawScore: 0, publicationStatus: 'DRAFT' });
        await service.publishExamResults(objectiveExam.id, replacement.id);
        const firstPublished = await service.getAttempt(objectiveAttempt.id, studentActor);
        expect(firstPublished).toMatchObject({ score: 0, passed: false, officialResultPublished: true });
        expect(firstPublished.exam.questions[0].question).not.toHaveProperty('correctOptionIds');
        const secondObjectiveAttempt = await service.startAttempt(objectiveExam.id, studentActor);
        expect(secondObjectiveAttempt.id).not.toBe(objectiveAttempt.id);
        await service.saveAnswer(secondObjectiveAttempt.id, { questionId: objectiveOnly.id,
          selectedOptionIds: ['yes'], flagged: false, clientSequence: 1 }, student.id);
        nowSpy = jest.spyOn(Date, 'now').mockReturnValue(objectiveEndsAt.getTime() + 1);
        // This late payload must not replace the previously saved correct answer.
        await service.submitAttempt(secondObjectiveAttempt.id, student.id, { answers: [
          { questionId: objectiveOnly.id, selectedOptionIds: ['no'], flagged: false },
        ] });
        expect(await tx.studentGrade.findUniqueOrThrow({ where: { gradeItemId_studentId: {
          gradeItemId: objectiveItem.id, studentId: student.id,
        } } })).toMatchObject({ rawScore: 10, sourceAttemptId: secondObjectiveAttempt.id,
          publishedRawScore: 0, publishedSourceAttemptId: objectiveAttempt.id,
          publicationStatus: 'DRAFT' });
        expect((await service.getAttempt(objectiveAttempt.id, studentActor)).score).toBe(0);
        await service.publishExamResults(objectiveExam.id, replacement.id);
        expect((await service.getAttempt(secondObjectiveAttempt.id, studentActor)).score).toBe(10);
        expect((await service.getAttempt(secondObjectiveAttempt.id, studentActor)).passed).toBe(true);
        expect(await tx.studentGrade.findUniqueOrThrow({ where: { gradeItemId_studentId: {
          gradeItemId: objectiveItem.id, studentId: student.id,
        } } })).toMatchObject({ publishedRawScore: 10, publishedSourceAttemptId: secondObjectiveAttempt.id });
        await tx.term.update({ where: { id: term.id }, data: { status: 'LOCKED' } });
        await expect(service.regradeAnswerKey(objectiveExam.id, replacement.id, {
          questionId: objectiveOnly.id, correctOptionIds: ['no'], reason: 'Locked Term should reject',
        })).rejects.toThrow();
        await tx.classStudentEnrollment.updateMany({ where: { classId: schoolClass.id,
          studentId: student.id }, data: { isActive: false } });
        expect((await service.getAttempt(started.id, studentActor)).score).toBe(1);
        expect((await service.getExam(created.id, studentActor)).id).toBe(created.id);
        expect((await service.getAttempt(started.id, teacherActor)).manualGrades).toHaveLength(1);
        throw rollback;
      }, { timeout: 180000, maxWait: 10000 });
    } catch (error) {
      if (error !== rollback) throw error;
    } finally {
      nowSpy?.mockRestore();
    }
    expect(await prisma.academicYear.count({ where: { name: prefix } })).toBe(0);
  }, 200000);
});
