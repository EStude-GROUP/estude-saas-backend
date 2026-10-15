import { PrismaClient } from '@prisma/client';
import { regularCount, semesterOutcome, validateMarks, type GradeMarks, type GradePolicy } from '../src/modules/academic-data/domain/grade-calculation';

// Database operations in this file are exclusively findMany. The script prints
// aggregate JSON to stdout; it never prints IDs, names, marks per student, or
// connection details. It has no mutation mode or flags.
const prisma = new PrismaClient();

type Bag = Record<string, number>;
const increment = (bag: Bag, key: string, amount = 1) => { bag[key] = (bag[key] ?? 0) + amount; };
const frequency = (values: Iterable<string>): Bag => {
  const result: Bag = {};
  for (const value of values) increment(result, value);
  return result;
};
const groupSizes = (values: Iterable<string>): Bag => frequency(Object.values(frequency(values)).map(String));
const object = (value: unknown): Record<string, unknown> | null =>
  value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : null;
const stringValue = (value: unknown): string => typeof value === 'string' ? value : '';
const array = (value: unknown): unknown[] => Array.isArray(value) ? value : [];
const finite = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value);
const date = (value: unknown): Date | null => {
  const parsed = typeof value === 'string' ? new Date(value) : null;
  return parsed && Number.isFinite(parsed.getTime()) ? parsed : null;
};
const markKind = (value: unknown): string => value === null ? 'null' : value === 0 ? 'zero' :
  typeof value === 'number' ? 'number' : value === 'PASS' || value === 'FAIL' ? value : 'invalid';
const knownAuditActions = new Set([
  'ASSIGNMENT_CREATED', 'ASSIGNMENT_UPDATED', 'ASSIGNMENT_LIFECYCLE',
  'GRADE_SAVED', 'GRADE_RETURNED', 'EXCUSED', 'EXCUSE_REMOVED',
]);
const safeAuditAction = (value: string | null) =>
  !value ? 'UNSET' : knownAuditActions.has(value) ? value : 'OTHER_OR_LEGACY';
const addMark = (stats: Bag, value: unknown) => increment(stats, markKind(value));
const toPolicy = (row: { assessmentMode: string; annualPeriods: number; specialized: boolean }): GradePolicy => ({
  assessmentMode: row.assessmentMode as GradePolicy['assessmentMode'],
  annualPeriods: row.annualPeriods,
  specialized: row.specialized,
});
const key = (...parts: Array<string | number | null | undefined>) => parts.map((part) => part ?? '').join(':');

async function audit() {
  // Select only fields needed for aggregate checks. No identifying profile fields are read.
  const [years, terms, classes, subjects, users, enrollments, books, records, audits,
    topics, lessons, assignments, recipients, submissions, exams, attempts, questions] = await Promise.all([
    prisma.academicYear.findMany({ select: { id: true, status: true } }),
    prisma.term.findMany({ select: { id: true, academicYearId: true, startsAt: true, endsAt: true, status: true } }),
    prisma.schoolClass.findMany({ select: { id: true, academicYearId: true, isActive: true } }),
    prisma.subject.findMany({ select: { id: true } }),
    prisma.user.findMany({ select: { id: true, role: true } }),
    prisma.classStudentEnrollment.findMany({ select: { id: true, classId: true, studentId: true, isActive: true, deletedAt: true } }),
    prisma.gradebook.findMany({ select: { id: true, classId: true, subjectId: true, termId: true, assessmentMode: true, annualPeriods: true, specialized: true } }),
    prisma.studentGradeRecord.findMany({ select: { id: true, gradebookId: true, studentId: true, marks: true, comment: true, updatedById: true, updatedAt: true } }),
    prisma.gradeRecordAudit.findMany({ select: { gradebookId: true, assignmentId: true, submissionId: true, sourceType: true, action: true, studentId: true, actorId: true, before: true, after: true } }),
    prisma.classTopic.findMany({ select: { id: true, classId: true, subjectId: true } }),
    prisma.lesson.findMany({ select: { id: true, topicId: true } }),
    prisma.assignment.findMany({ select: { id: true, lessonId: true, termId: true, status: true, publishedAt: true, maxScore: true, deletedAt: true } }),
    prisma.assignmentRecipient.findMany({ select: { assignmentId: true, studentId: true, enrollmentId: true, excusedAt: true } }),
    prisma.submission.findMany({ select: { id: true, assignmentId: true, studentId: true, attemptNumber: true, status: true, isLate: true, score: true, returnedScore: true, maxScore: true, returnedAt: true } }),
    prisma.exam.findMany({ select: { id: true, kind: true, classId: true, subjectId: true, termId: true, published: true, deletedAt: true, questions: true, settings: true, totalPoints: true } }),
    prisma.examAttempt.findMany({ select: { examId: true, studentId: true, status: true, score: true, maxScore: true, questionSnapshot: true, submittedAt: true, startedAt: true } }),
    prisma.question.findMany({ select: { id: true, type: true } }),
  ]);

  const yearById = new Map(years.map((row) => [row.id, row]));
  const termById = new Map(terms.map((row) => [row.id, row]));
  const classById = new Map(classes.map((row) => [row.id, row]));
  const subjectIds = new Set(subjects.map((row) => row.id));
  const userById = new Map(users.map((row) => [row.id, row]));
  const bookById = new Map(books.map((row) => [row.id, row]));
  const topicById = new Map(topics.map((row) => [row.id, row]));
  const lessonById = new Map(lessons.map((row) => [row.id, row]));
  const assignmentById = new Map(assignments.map((row) => [row.id, row]));
  const submissionIds = new Set(submissions.map((row) => row.id));
  const examById = new Map(exams.map((row) => [row.id, row]));
  const questionTypeById = new Map(questions.map((row) => [row.id, row.type]));
  const enrollmentById = new Map(enrollments.map((row) => [row.id, row]));
  const recordKeys = new Set(records.map((row) => key(row.gradebookId, row.studentId)));
  const auditRecordKeys = new Set(audits.filter((row) => row.gradebookId && row.studentId).map((row) => key(row.gradebookId, row.studentId)));
  const yearForBook = (book: typeof books[number]) => classById.get(book.classId)?.academicYearId;

  const gradebook = {
    total: books.length, academicYears: years.length, terms: terms.length, classes: classes.length, subjects: subjects.length,
    termStatuses: frequency(terms.map((row) => row.status)),
    academicYearStatuses: frequency(years.map((row) => row.status)),
    perYearGroupSizes: groupSizes(books.map((row) => yearForBook(row) ?? 'ORPHAN')),
    perTermGroupSizes: groupSizes(books.map((row) => row.termId)),
    perClassGroupSizes: groupSizes(books.map((row) => row.classId)),
    perSubjectGroupSizes: groupSizes(books.map((row) => row.subjectId)),
    duplicateScopeRows: books.length - new Set(books.map((row) => key(row.classId, row.subjectId, row.termId))).size,
    orphanClass: books.filter((row) => !classById.has(row.classId)).length,
    orphanSubject: books.filter((row) => !subjectIds.has(row.subjectId)).length,
    orphanTerm: books.filter((row) => !termById.has(row.termId)).length,
    termYearMismatch: books.filter((row) => {
      const classYear = yearForBook(row);
      const termYear = termById.get(row.termId)?.academicYearId;
      return !!classYear && !!termYear && classYear !== termYear;
    }).length,
    orphanAcademicYear: classes.filter((row) => !yearById.has(row.academicYearId)).length,
  };

  const marksStats = {
    regular: {} as Bag, midterm: {} as Bag, final: {} as Bag,
    regularLengths: {} as Bag, numericMin: null as number | null, numericMax: null as number | null,
    negative: 0, aboveTen: 0, nonTenth: 0, abnormalShape: 0,
    slotUsage: { regular: 0, midterm: 0, final: 0 },
  };
  let validRecords = 0;
  let safeLegacyGrades = 0;
  let reviewRecords = 0;
  let noSourceAttribution = 0;
  let partialAttribution = 0;
  let completeOutcomes = 0;
  let incompleteOutcomes = 0;
  let projectionMatches = 0;
  let projectionMismatches = 0;
  const legacyScopes = new Set<string>();
  const inspectNumeric = (value: unknown) => {
    if (!finite(value)) return;
    marksStats.numericMin = marksStats.numericMin === null ? value : Math.min(marksStats.numericMin, value);
    marksStats.numericMax = marksStats.numericMax === null ? value : Math.max(marksStats.numericMax, value);
    if (value < 0) marksStats.negative++;
    if (value > 10) marksStats.aboveTen++;
    if (Math.abs(value * 10 - Math.round(value * 10)) > 1e-8) marksStats.nonTenth++;
  };
  for (const row of records) {
    const book = bookById.get(row.gradebookId);
    const marks = object(row.marks);
    const regular = marks?.regular;
    const midterm = marks?.midterm;
    const final = marks?.final;
    const length = Array.isArray(regular) ? regular.length : -1;
    increment(marksStats.regularLengths, String(length));
    if (!marks || !Array.isArray(regular) || !Object.hasOwn(marks, 'midterm') || !Object.hasOwn(marks, 'final'))
      marksStats.abnormalShape++;
    for (const value of array(regular)) {
      addMark(marksStats.regular, value); inspectNumeric(value);
      if (value !== null) marksStats.slotUsage.regular++;
    }
    addMark(marksStats.midterm, midterm); addMark(marksStats.final, final);
    inspectNumeric(midterm); inspectNumeric(final);
    if (midterm !== null && midterm !== undefined) marksStats.slotUsage.midterm++;
    if (final !== null && final !== undefined) marksStats.slotUsage.final++;
    let valid = !!book && !!classById.get(book.classId) && !!termById.get(book.termId) &&
      subjectIds.has(book.subjectId) && userById.get(row.studentId)?.role === 'STUDENT' &&
      classById.get(book.classId)?.academicYearId === termById.get(book.termId)?.academicYearId;
    if (valid) {
      try {
        validateMarks(toPolicy(book!), row.marks as unknown as GradeMarks);
      } catch { valid = false; }
    }
    if (!valid) {
      reviewRecords++;
    } else {
      validRecords++;
      const scope = key(book!.classId, book!.subjectId, book!.termId, row.studentId);
      legacyScopes.add(scope);
      const values = [...(regular as unknown[]), midterm, final];
      safeLegacyGrades += values.filter((value) => value !== null).length;
      const oldOutcome = semesterOutcome(toPolicy(book!), row.marks as unknown as GradeMarks);
      const projected = { regular: [...(regular as GradeMarks['regular'])], midterm, final } as GradeMarks;
      const newOutcome = semesterOutcome(toPolicy(book!), projected);
      if (oldOutcome.complete) completeOutcomes++; else incompleteOutcomes++;
      if (JSON.stringify(oldOutcome) === JSON.stringify(newOutcome)) projectionMatches++;
      else projectionMismatches++;
    }
    const attributed = !!row.updatedById && !!row.updatedAt && userById.has(row.updatedById);
    if (attributed || auditRecordKeys.has(key(row.gradebookId, row.studentId))) partialAttribution++;
    else noSourceAttribution++;
  }
  const legacy = {
    total: records.length,
    duplicateBookStudentRows: records.length - recordKeys.size,
    orphanGradebook: records.filter((row) => !bookById.has(row.gradebookId)).length,
    orphanStudent: records.filter((row) => userById.get(row.studentId)?.role !== 'STUDENT').length,
    withRegularArray: records.filter((row) => Array.isArray(object(row.marks)?.regular)).length,
    withMidtermValue: records.filter((row) => object(row.marks)?.midterm !== null && object(row.marks)?.midterm !== undefined).length,
    withFinalValue: records.filter((row) => object(row.marks)?.final !== null && object(row.marks)?.final !== undefined).length,
    withComment: records.filter((row) => !!row.comment?.trim()).length,
    withAnyNull: records.filter((row) => {
      const marks = object(row.marks);
      return array(marks?.regular).some((value) => value === null) || marks?.midterm === null || marks?.final === null;
    }).length,
    withAnyZero: records.filter((row) => {
      const marks = object(row.marks);
      return array(marks?.regular).some((value) => value === 0) || marks?.midterm === 0 || marks?.final === 0;
    }).length,
    sourceCertain: 0, partialAttribution, noSourceAttribution,
    withGradebookAudit: records.filter((row) => auditRecordKeys.has(key(row.gradebookId, row.studentId))).length,
    safeRecords: validRecords, reviewRecords, safeStudentGrades: safeLegacyGrades,
  };

  const auditCoverage = {
    total: audits.length,
    actions: frequency(audits.map((row) => safeAuditAction(row.action))),
    actorPresent: audits.filter((row) => !!row.actorId && userById.has(row.actorId)).length,
    beforePresent: audits.filter((row) => row.before !== null).length,
    afterPresent: audits.filter((row) => row.after !== null).length,
    gradebook: audits.filter((row) => !!row.gradebookId).length,
    assignment: audits.filter((row) => !!row.assignmentId).length,
    other: audits.filter((row) => !row.gradebookId && !row.assignmentId).length,
    orphanGradebook: audits.filter((row) => !!row.gradebookId && !bookById.has(row.gradebookId)).length,
    orphanAssignment: audits.filter((row) => !!row.assignmentId && !assignmentById.has(row.assignmentId)).length,
    orphanSubmission: audits.filter((row) => !!row.submissionId && !submissionIds.has(row.submissionId)).length,
    explicitSourceType: audits.filter((row) => !!row.sourceType).length,
  };

  const assignmentContext = (row: typeof assignments[number]) => {
    const topic = topicById.get(lessonById.get(row.lessonId)?.topicId ?? '');
    const schoolClass = classById.get(topic?.classId ?? '');
    const term = termById.get(row.termId);
    return { topic, schoolClass, term, valid: !!topic && !!schoolClass && !!term &&
      subjectIds.has(topic.subjectId) && schoolClass.academicYearId === term.academicYearId };
  };
  const recipientsByAssignment = frequency(recipients.map((row) => row.assignmentId));
  const submissionsByAssignment = frequency(submissions.map((row) => row.assignmentId));
  const returnedAssignments = new Set(submissions.filter((row) => row.status === 'RETURNED').map((row) => row.assignmentId));
  const draftAssignments = new Set(submissions.filter((row) => row.status === 'GRADED_DRAFT').map((row) => row.assignmentId));
  const publishedAssignments = assignments.filter((row) => row.publishedAt !== null || row.status === 'PUBLISHED' || row.status === 'ARCHIVED');
  const assignmentSummary = {
    total: assignments.length, status: frequency(assignments.map((row) => row.status)),
    published: publishedAssignments.length, archived: assignments.filter((row) => row.status === 'ARCHIVED' || row.deletedAt !== null).length,
    withRecipientSnapshot: assignments.filter((row) => (recipientsByAssignment[row.id] ?? 0) > 0).length,
    publishedWithoutRecipient: publishedAssignments.filter((row) => !(recipientsByAssignment[row.id] ?? 0)).length,
    withReturnedSubmission: returnedAssignments.size,
    withGradedDraftSubmission: draftAssignments.size,
    withMaxScore: assignments.filter((row) => finite(row.maxScore) && row.maxScore > 0).length,
    withValidTerm: assignments.filter((row) => termById.has(row.termId)).length,
    orphanLesson: assignments.filter((row) => !lessonById.has(row.lessonId)).length,
    validPublishedContext: publishedAssignments.filter((row) => assignmentContext(row).valid).length,
  };
  const recipientSummary = {
    total: recipients.length,
    duplicateAssignmentStudentRows: recipients.length - new Set(recipients.map((row) => key(row.assignmentId, row.studentId))).size,
    orphanAssignment: recipients.filter((row) => !assignmentById.has(row.assignmentId)).length,
    orphanStudent: recipients.filter((row) => userById.get(row.studentId)?.role !== 'STUDENT').length,
    orphanEnrollment: recipients.filter((row) => !enrollmentById.has(row.enrollmentId)).length,
    enrollmentMismatch: recipients.filter((row) => {
      const enrollment = enrollmentById.get(row.enrollmentId);
      return !!enrollment && enrollment.studentId !== row.studentId;
    }).length,
    excused: recipients.filter((row) => row.excusedAt !== null).length,
    historicalInactiveEnrollment: recipients.filter((row) => {
      const enrollment = enrollmentById.get(row.enrollmentId);
      return !!enrollment && (!enrollment.isActive || enrollment.deletedAt !== null);
    }).length,
  };

  const submissionSummary = {
    total: submissions.length, status: frequency(submissions.map((row) => row.status)),
    assignmentsWithAttempts: Object.keys(submissionsByAssignment).length,
    multipleAttemptStudentPairs: Object.values(frequency(submissions.map((row) => key(row.assignmentId, row.studentId)))).filter((count) => count > 1).length,
    returned: submissions.filter((row) => row.status === 'RETURNED').length,
    gradedDraft: submissions.filter((row) => row.status === 'GRADED_DRAFT').length,
    late: submissions.filter((row) => row.isLate).length,
    scoreZero: submissions.filter((row) => row.score === 0).length,
    scoreNull: submissions.filter((row) => row.score === null).length,
    returnedScoreZero: submissions.filter((row) => row.returnedScore === 0).length,
    returnedScoreNull: submissions.filter((row) => row.returnedScore === null).length,
    orphanAssignment: submissions.filter((row) => !assignmentById.has(row.assignmentId)).length,
    orphanStudent: submissions.filter((row) => userById.get(row.studentId)?.role !== 'STUDENT').length,
    invalidMaxScoreSnapshot: submissions.filter((row) => !finite(row.maxScore) || row.maxScore <= 0).length,
    duplicateAttemptNumber: submissions.length - new Set(submissions.map((row) => key(row.assignmentId, row.studentId, row.attemptNumber))).size,
    returnedWithoutUsableScore: submissions.filter((row) => row.status === 'RETURNED' &&
      (!finite(row.returnedScore) || !row.returnedAt || !finite(row.maxScore) || row.returnedScore > row.maxScore || row.returnedScore < 0)).length,
  };

  const examTerm = new Map<string, 'CERTAIN' | 'AMBIGUOUS' | 'UNKNOWN'>();
  const examResolvedTerm = new Map<string, string>();
  const examEssay = new Map<string, boolean>();
  const examEssayUnknown = new Set<string>();
  for (const row of exams) {
    const config = object(row.settings);
    const start = date(config?.startsAt);
    const yearId = classById.get(row.classId ?? '')?.academicYearId;
    const candidates = start && yearId ? terms.filter((term) => term.academicYearId === yearId &&
      term.startsAt <= start && start <= term.endsAt) : [];
    const classification = candidates.length === 1 ? 'CERTAIN' : candidates.length > 1 ? 'AMBIGUOUS' : 'UNKNOWN';
    examTerm.set(row.id, classification);
    if (classification === 'CERTAIN') examResolvedTerm.set(row.id, candidates[0].id);
    const items = array(row.questions).map(object);
    const types = items.map((item) => questionTypeById.get(stringValue(item?.questionId)));
    if (types.some((type) => !type)) examEssayUnknown.add(row.id);
    examEssay.set(row.id, types.some((type) => type === 'ESSAY'));
  }
  const assignedExams = exams.filter((row) => row.kind === 'ASSIGNED_EXAM' ||
    (row.kind === null && !!row.classId && !!row.subjectId));
  const publishedExams = assignedExams.filter((row) => row.published);
  const examSummary = {
    total: exams.length,
    kind: frequency(exams.map((row) => row.kind ?? 'UNSET')),
    assigned: assignedExams.length, studyCoach: exams.filter((row) => row.kind === 'STUDY_COACH').length,
    published: exams.filter((row) => row.published).length,
    archivedSoftDeleted: exams.filter((row) => row.deletedAt !== null).length,
    withClass: exams.filter((row) => !!row.classId).length,
    withSubject: exams.filter((row) => !!row.subjectId).length,
    withPersistedTermId: exams.filter((row) => !!row.termId).length,
    withAttempt: new Set(attempts.map((row) => row.examId)).size,
    assignedWithEssay: assignedExams.filter((row) => examEssay.get(row.id)).length,
    assignedUnknownQuestionType: assignedExams.filter((row) => examEssayUnknown.has(row.id)).length,
    invalidClassOrSubject: assignedExams.filter((row) => !classById.has(row.classId ?? '') || !subjectIds.has(row.subjectId ?? '')).length,
    invalidClass: assignedExams.filter((row) => !classById.has(row.classId ?? '')).length,
    invalidSubject: assignedExams.filter((row) => !subjectIds.has(row.subjectId ?? '')).length,
    invalidSubjectWithSubmittedScoredAttempt: assignedExams.filter((row) =>
      !subjectIds.has(row.subjectId ?? '') && attempts.some((attempt) =>
        attempt.examId === row.id && attempt.status === 'SUBMITTED' && finite(attempt.score))).length,
  };
  const attemptPairs = frequency(attempts.map((row) => key(row.examId, row.studentId)));
  let essayScored = 0;
  let objectiveOnlySubmittedScored = 0;
  let unknownTypeSubmitted = 0;
  for (const row of attempts) {
    const snapshots = array(row.questionSnapshot).map(object);
    const snapshotTypes = snapshots.map((item) => item?.type);
    const hasEssay = snapshotTypes.includes('ESSAY') || examEssay.get(row.examId) === true;
    const unknown = snapshots.length ? snapshotTypes.some((type) => typeof type !== 'string') : examEssayUnknown.has(row.examId);
    if (row.status === 'SUBMITTED' && finite(row.score)) {
      if (hasEssay) essayScored++;
      else if (unknown) unknownTypeSubmitted++;
      else objectiveOnlySubmittedScored++;
    }
  }
  const attemptSummary = {
    total: attempts.length, status: frequency(attempts.map((row) => row.status)),
    scoreNull: attempts.filter((row) => row.score === null).length,
    scoreZero: attempts.filter((row) => row.score === 0).length,
    multipleAttemptStudentPairs: Object.values(attemptPairs).filter((count) => count > 1).length,
    essaySubmittedWithNumericScore: essayScored,
    objectiveOnlySubmittedWithNumericScore: objectiveOnlySubmittedScored,
    submittedWithUnknownQuestionType: unknownTypeSubmitted,
    orphanExam: attempts.filter((row) => !examById.has(row.examId)).length,
    orphanStudent: attempts.filter((row) => userById.get(row.studentId)?.role !== 'STUDENT').length,
    submittedScoredOnInvalidSubjectExam: attempts.filter((row) => row.status === 'SUBMITTED' && finite(row.score) &&
      !!examById.get(row.examId) && !subjectIds.has(examById.get(row.examId)?.subjectId ?? '')).length,
    invalidMaxScoreSnapshot: attempts.filter((row) => row.maxScore !== null && (!finite(row.maxScore) || row.maxScore <= 0)).length,
  };

  const certainAssignments = publishedAssignments.filter((row) => assignmentContext(row).valid);
  const certainExams = publishedExams.filter((row) => examTerm.get(row.id) === 'CERTAIN' &&
    classById.has(row.classId ?? '') && subjectIds.has(row.subjectId ?? '') && !examEssayUnknown.has(row.id));
  const assignmentOverlapScopes = new Set<string>();
  for (const row of submissions.filter((item) => item.status === 'RETURNED' && finite(item.returnedScore))) {
    const source = assignmentById.get(row.assignmentId);
    if (!source) continue;
    const topic = assignmentContext(source).topic;
    if (topic) assignmentOverlapScopes.add(key(topic.classId, topic.subjectId, source.termId, row.studentId));
  }
  const examOverlapScopes = new Set<string>();
  for (const row of attempts.filter((item) => item.status === 'SUBMITTED' && finite(item.score))) {
    const source = examById.get(row.examId);
    const termId = examResolvedTerm.get(row.examId);
    if (source?.classId && source.subjectId && termId)
      examOverlapScopes.add(key(source.classId, source.subjectId, termId, row.studentId));
  }
  const overlapAssignment = [...legacyScopes].filter((scope) => assignmentOverlapScopes.has(scope)).length;
  const overlapExam = [...legacyScopes].filter((scope) => examOverlapScopes.has(scope)).length;
  const overlapBoth = [...legacyScopes].filter((scope) => assignmentOverlapScopes.has(scope) && examOverlapScopes.has(scope)).length;
  const validBooks = books.filter((row) => classById.has(row.classId) && subjectIds.has(row.subjectId) &&
    termById.has(row.termId) && classById.get(row.classId)?.academicYearId === termById.get(row.termId)?.academicYearId);
  const estimatedLegacySlotDefinitions = validBooks.reduce((sum, row) => sum + regularCount(toPolicy(row)) + 2, 0);
  const booksWithValidRecords = new Set(records.filter((row) => {
    const book = bookById.get(row.gradebookId);
    if (!book) return false;
    try { validateMarks(toPolicy(book), row.marks as unknown as GradeMarks); return true; }
    catch { return false; }
  }).map((row) => row.gradebookId));
  const estimatedLegacyItems = validBooks.filter((row) => booksWithValidRecords.has(row.id))
    .reduce((sum, row) => sum + regularCount(toPolicy(row)) + 2, 0);
  const validAssignmentRecipients = recipients.filter((row) => certainAssignments.some((source) => source.id === row.assignmentId) &&
    userById.get(row.studentId)?.role === 'STUDENT');
  const eligibleExamGrades = new Set(attempts.filter((row) => row.status === 'SUBMITTED' && finite(row.score) &&
    certainExams.some((exam) => exam.id === row.examId && !examEssay.get(exam.id)) &&
    userById.get(row.studentId)?.role === 'STUDENT').map((row) => key(row.examId, row.studentId)));
  const termResolution = {
    assignedCertain: assignedExams.filter((row) => examTerm.get(row.id) === 'CERTAIN').length,
    assignedAmbiguous: assignedExams.filter((row) => examTerm.get(row.id) === 'AMBIGUOUS').length,
    assignedUnknown: assignedExams.filter((row) => examTerm.get(row.id) === 'UNKNOWN').length,
    rule: 'Exam settings.startsAt must fall in exactly one Term of the exam Class academic year; current active Term is ignored.',
  };
  const estimates = {
    legacyManualGradeItemsNeededForExistingRecords: estimatedLegacyItems,
    legacySlotDefinitionsIfPreservingAllConfiguredColumns: estimatedLegacySlotDefinitions,
    legacyManualGradeItemsQuarantinedBooks: books.length - validBooks.length,
    assignmentGradeItemsCertain: certainAssignments.length,
    assignmentGradeItemsQuarantined: publishedAssignments.length - certainAssignments.length,
    examGradeItemsCertain: certainExams.length,
    examGradeItemsAmbiguousTerm: publishedExams.filter((row) => examTerm.get(row.id) === 'AMBIGUOUS').length,
    examGradeItemsQuarantined: publishedExams.length - certainExams.length,
    legacyStudentGradesCertain: safeLegacyGrades,
    legacyStudentGradeRecordsNeedsReview: reviewRecords,
    assignmentAudienceStudentGradesCertain: validAssignmentRecipients.length,
    assignmentReturnedSourceGrades: submissions.filter((row) => row.status === 'RETURNED' && finite(row.returnedScore)).length,
    examObjectiveScoredStudentPairsPotential: eligibleExamGrades.size,
    examEssayNumericAttemptsQuarantined: essayScored,
  };
  const hardIssues = gradebook.orphanClass + gradebook.orphanSubject + gradebook.orphanTerm +
    gradebook.termYearMismatch + legacy.orphanGradebook + legacy.orphanStudent +
    legacy.duplicateBookStudentRows + reviewRecords + submissionSummary.returnedWithoutUsableScore;
  const readiness = hardIssues > 0 ? 'NOT READY' :
    termResolution.assignedAmbiguous + termResolution.assignedUnknown + essayScored +
    estimates.assignmentGradeItemsQuarantined + estimates.examGradeItemsQuarantined > 0 ? 'READY WITH QUARANTINE' : 'READY';

  return {
    databaseAccess: 'AUDIT_EXECUTED_READ_ONLY',
    gradebook, legacy, marks: marksStats, audit: auditCoverage,
    assignment: assignmentSummary, recipient: recipientSummary, submission: submissionSummary,
    exam: examSummary, examAttempt: attemptSummary, termResolution,
    migration: {
      safeLegacyRecords: validRecords, reviewLegacyRecords: reviewRecords,
      sourceCertainLegacyRecords: 0,
      projectionCompared: projectionMatches + projectionMismatches,
      currentCompleteOutcomes: completeOutcomes, currentIncompleteOutcomes: incompleteOutcomes,
      currentVsSlotPreservingProjectionMatches: projectionMatches,
      currentVsSlotPreservingProjectionMismatches: projectionMismatches,
      note: 'Projection copies the exact legacy slots. It does not map equal source scores to legacy cells.',
    },
    overlaps: { legacyWithReturnedAssignment: overlapAssignment, legacyWithSubmittedScoredExam: overlapExam, legacyWithBoth: overlapBoth,
      warning: 'Potential overlap only; equal scores do not establish identity or justify a merge.' },
    estimates,
    readiness,
    limitations: [
      'This script does not inspect canonical GradeItem/StudentGrade; use unified-gradebook-post-audit.ts for post-migration facts.',
      'Exam term candidate counts use scheduled startsAt; persisted termId is counted separately.',
      'Exam has no recipient snapshot; non-participants cannot be reconstructed reliably.',
      'Exam ESSAY scores are partial until manual grading exists.',
      'Legacy actor is row-level only; original source and per-slot grader cannot be inferred.',
      'Collection reads are not a cross-collection snapshot; concurrent writes can affect aggregates.',
    ],
  };
}

void audit().then((result) => {
  process.stdout.write(`${JSON.stringify(result, null, 2)}\n`);
}).catch(() => {
  // Do not print connector errors: connection strings or identifying metadata
  // must never be copied into audit artifacts.
  process.stdout.write(`${JSON.stringify({ databaseAccess: 'DB_AUDIT_NOT_EXECUTED', reason: 'DATABASE_QUERY_FAILED' })}\n`);
  process.exitCode = 1;
}).finally(async () => {
  await prisma.$disconnect();
});
