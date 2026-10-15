import { PrismaClient } from '@prisma/client';

// Inventory only: findMany, in-memory joins and aggregate JSON. No write path,
// no raw query, no IDs/names/individual scores in stdout.
const prisma = new PrismaClient();
type Counts = Record<string, number>;
const countBy = (values: Iterable<string>): Counts => {
  const counts: Counts = {};
  for (const value of values) counts[value] = (counts[value] ?? 0) + 1;
  return counts;
};
const pair = (classId: string, subjectId: string) => `${classId}:${subjectId}`;
const live = (deletedAt: Date | null) => !deletedAt;

async function main() {
  const [years, terms, classes, subjects, users, teaching, enrollments,
    topics, lessons, resources, assignments, assignmentRecipients, submissions,
    exams, examRecipients, attempts, books, items, grades, legacyGrades,
    resourceProgress, lessonCompletions, sessions, sessionRecipients, records] = await Promise.all([
    prisma.academicYear.findMany({ select: { id: true, status: true, deletedAt: true } }),
    prisma.term.findMany({ select: { id: true, academicYearId: true, status: true, startsAt: true, endsAt: true, deletedAt: true } }),
    prisma.schoolClass.findMany({ select: { id: true, academicYearId: true, isActive: true, deletedAt: true } }),
    prisma.subject.findMany({ select: { id: true, isActive: true, deletedAt: true } }),
    prisma.user.findMany({ select: { id: true, role: true, status: true, deletedAt: true } }),
    prisma.subjectTeacherAssignment.findMany({ select: { id: true, classId: true, subjectId: true, teacherId: true, isActive: true, deletedAt: true } }),
    prisma.classStudentEnrollment.findMany({ select: { id: true, classId: true, studentId: true, isActive: true, deletedAt: true } }),
    prisma.classTopic.findMany({ select: { id: true, classId: true, subjectId: true, status: true, deletedAt: true } }),
    prisma.lesson.findMany({ select: { id: true, topicId: true, deletedAt: true } }),
    prisma.lessonResource.findMany({ select: { id: true, lessonId: true, materialId: true, deletedAt: true } }),
    prisma.assignment.findMany({ select: { id: true, lessonId: true, termId: true, status: true, deletedAt: true } }),
    prisma.assignmentRecipient.findMany({ select: { assignmentId: true, studentId: true, enrollmentId: true } }),
    prisma.submission.findMany({ select: { assignmentId: true, studentId: true } }),
    prisma.exam.findMany({ select: { id: true, kind: true, classId: true, subjectId: true, lessonId: true, termId: true,
      settings: true, published: true, archivedAt: true, deletedAt: true } }),
    prisma.examRecipient.findMany({ select: { examId: true, studentId: true, enrollmentId: true } }),
    prisma.examAttempt.findMany({ select: { examId: true, studentId: true } }),
    prisma.gradebook.findMany({ select: { id: true, classId: true, subjectId: true, termId: true } }),
    prisma.gradeItem.findMany({ select: { id: true, gradebookId: true, classId: true, subjectId: true,
      termId: true, sourceType: true, sourceId: true } }),
    prisma.studentGrade.findMany({ select: { gradeItemId: true, studentId: true } }),
    prisma.studentGradeRecord.findMany({ select: { gradebookId: true, studentId: true } }),
    prisma.studentResourceProgress.findMany({ select: { resourceId: true, studentId: true } }),
    prisma.studentLessonCompletion.findMany({ select: { lessonId: true, studentId: true } }),
    prisma.attendanceSession.findMany({ select: { id: true, classId: true, subjectId: true, termId: true, status: true } }),
    prisma.attendanceSessionRecipient.findMany({ select: { sessionId: true, studentId: true } }),
    prisma.attendanceRecord.findMany({ select: { sessionId: true, classId: true, subjectId: true, studentId: true } }),
  ]);

  const yearById = new Map(years.map((row) => [row.id, row]));
  const termById = new Map(terms.map((row) => [row.id, row]));
  const classById = new Map(classes.map((row) => [row.id, row]));
  const subjectById = new Map(subjects.map((row) => [row.id, row]));
  const userById = new Map(users.map((row) => [row.id, row]));
  const topicById = new Map(topics.map((row) => [row.id, row]));
  const lessonById = new Map(lessons.map((row) => [row.id, row]));
  const resourceById = new Map(resources.map((row) => [row.id, row]));
  const assignmentById = new Map(assignments.map((row) => [row.id, row]));
  const examById = new Map(exams.map((row) => [row.id, row]));
  const bookById = new Map(books.map((row) => [row.id, row]));
  const itemById = new Map(items.map((row) => [row.id, row]));
  const sessionById = new Map(sessions.map((row) => [row.id, row]));
  const topicForLesson = (lessonId: string | null) => topicById.get(lessonById.get(lessonId ?? '')?.topicId ?? '');
  const contextValid = (classId: string | null, subjectId: string | null) =>
    !!classById.get(classId ?? '') && !!subjectById.get(subjectId ?? '');
  const termValid = (classId: string | null, subjectId: string | null, termId: string | null) => {
    const cls = classById.get(classId ?? '');
    const term = termById.get(termId ?? '');
    return !!cls && !!subjectById.get(subjectId ?? '') && !!term && cls.academicYearId === term.academicYearId;
  };
  const contextPairs = new Set<string>();
  const evidence = new Map<string, Set<string>>();
  const addPair = (classId: string | null, subjectId: string | null) => {
    if (classId && subjectId) contextPairs.add(pair(classId, subjectId));
  };
  const addTerm = (classId: string | null, subjectId: string | null, termId: string | null) => {
    addPair(classId, subjectId);
    if (!classId || !subjectId || !termId || !termValid(classId, subjectId, termId)) return;
    const key = pair(classId, subjectId);
    const found = evidence.get(key) ?? new Set<string>();
    found.add(termId);
    evidence.set(key, found);
  };
  for (const row of teaching) addPair(row.classId, row.subjectId);
  for (const row of topics) addPair(row.classId, row.subjectId);
  for (const row of assignments) {
    const topic = topicForLesson(row.lessonId);
    if (topic) addTerm(topic.classId, topic.subjectId, row.termId);
  }
  const assignedExams = exams.filter((row) => row.kind !== 'STUDY_COACH');
  for (const row of assignedExams) addTerm(row.classId, row.subjectId, row.termId);
  for (const row of books) addTerm(row.classId, row.subjectId, row.termId);
  for (const row of items) addTerm(row.classId, row.subjectId, row.termId);
  for (const row of sessions) addTerm(row.classId, row.subjectId, row.termId);
  for (const row of records) addPair(row.classId, row.subjectId);

  const activeTeaching = teaching.filter((row) => row.isActive && live(row.deletedAt));
  const validActiveTeaching = activeTeaching.filter((row) => contextValid(row.classId, row.subjectId) &&
    userById.get(row.teacherId)?.role === 'TEACHER');
  const activeTeacherPairCounts = countBy(validActiveTeaching.map((row) => pair(row.classId, row.subjectId)));
  const topicTermCandidates = (row: typeof topics[number]) => evidence.get(pair(row.classId, row.subjectId))?.size ?? 0;
  const topicWithOneCandidate = topics.filter((row) => topicTermCandidates(row) === 1).length;
  const topicWithNoCandidate = topics.filter((row) => topicTermCandidates(row) === 0).length;
  const topicWithMultipleCandidates = topics.filter((row) => topicTermCandidates(row) > 1).length;
  const examScheduleCandidates = (row: typeof exams[number]) => {
    const settings = row.settings && typeof row.settings === 'object' && !Array.isArray(row.settings)
      ? row.settings as Record<string, unknown> : {};
    const raw = settings.startsAt;
    const start = typeof raw === 'string' ? new Date(raw) : null;
    const cls = classById.get(row.classId ?? '');
    if (!cls || !start || !Number.isFinite(start.getTime())) return [];
    return terms.filter((term) => term.academicYearId === cls.academicYearId &&
      start >= term.startsAt && start <= term.endsAt).map((term) => term.id);
  };
  const examWithoutTerm = assignedExams.filter((row) => !row.termId);
  const assignmentContexts = assignments.map((row) => ({ row, topic: topicForLesson(row.lessonId) }));
  const invalidAssignments = assignmentContexts.filter(({ row, topic }) =>
    !topic || !termValid(topic.classId, topic.subjectId, row.termId));
  const invalidExams = assignedExams.filter((row) => !contextValid(row.classId, row.subjectId) ||
    (row.termId && !termValid(row.classId, row.subjectId, row.termId)));
  const examLessonMismatch = assignedExams.filter((row) => row.lessonId && (() => {
    const topic = topicForLesson(row.lessonId);
    return !topic || topic.classId !== row.classId || topic.subjectId !== row.subjectId;
  })()).length;
  const invalidBooks = books.filter((row) => !termValid(row.classId, row.subjectId, row.termId));
  const invalidSessions = sessions.filter((row) => !termValid(row.classId, row.subjectId, row.termId));
  const itemBookMismatch = items.filter((row) => row.gradebookId && (() => {
    const book = bookById.get(row.gradebookId);
    return !book || book.classId !== row.classId || book.subjectId !== row.subjectId || book.termId !== row.termId;
  })()).length;
  const itemSourceMismatch = items.filter((row) => {
    if (!row.sourceId) return false;
    if (row.sourceType === 'ASSIGNMENT') {
      const source = assignmentById.get(row.sourceId);
      const topic = source && topicForLesson(source.lessonId);
      return !source || !topic || topic.classId !== row.classId ||
        topic.subjectId !== row.subjectId || source.termId !== row.termId;
    }
    if (row.sourceType === 'EXAM') {
      const source = examById.get(row.sourceId);
      return !source || source.classId !== row.classId || source.subjectId !== row.subjectId ||
        (source.termId !== null && source.termId !== row.termId);
    }
    return false;
  }).length;
  const sessionRecordMismatch = records.filter((row) => row.sessionId && (() => {
    const session = sessionById.get(row.sessionId);
    return !session || session.classId !== row.classId || session.subjectId !== row.subjectId;
  })()).length;
  const contexts = [...contextPairs];
  const explicitScopes = [...evidence.values()].reduce((sum, values) => sum + values.size, 0);

  const report = {
    mode: 'READ_ONLY', snapshotWarning: 'Cross-collection reads are not a transactional snapshot',
    base: { academicYears: years.length, terms: terms.length, termStatuses: countBy(terms.map((row) => row.status)),
      classes: classes.length, activeClasses: classes.filter((row) => row.isActive && live(row.deletedAt)).length,
      subjects: subjects.length, activeSubjects: subjects.filter((row) => row.isActive && live(row.deletedAt)).length,
      orphanClassYear: classes.filter((row) => !yearById.has(row.academicYearId)).length,
      orphanTermYear: terms.filter((row) => !yearById.has(row.academicYearId)).length },
    contexts: { allDistinctPairs: contexts.length,
      validPairs: contexts.filter((key) => { const [classId, subjectId] = key.split(':'); return contextValid(classId, subjectId); }).length,
      withNoExplicitTerm: contexts.filter((key) => !evidence.get(key)?.size).length,
      withOneExplicitTerm: contexts.filter((key) => evidence.get(key)?.size === 1).length,
      withMultipleExplicitTerms: contexts.filter((key) => (evidence.get(key)?.size ?? 0) > 1).length,
      validExplicitPairTermScopes: explicitScopes },
    teacher: { totalAssignments: teaching.length, activeAssignments: activeTeaching.length,
      validActiveAssignments: validActiveTeaching.length,
      activePairsWithMoreThanOneTeacher: Object.values(activeTeacherPairCounts).filter((n) => n > 1).length,
      invalidActiveAssignmentContextOrTeacher: activeTeaching.length - validActiveTeaching.length,
      activeMissingClass: activeTeaching.filter((row) => !classById.has(row.classId)).length,
      activeMissingSubject: activeTeaching.filter((row) => !subjectById.has(row.subjectId)).length,
      activeMissingOrNonTeacherUser: activeTeaching.filter((row) => userById.get(row.teacherId)?.role !== 'TEACHER').length,
      activeWithInactiveOrDeletedClass: activeTeaching.filter((row) => {
        const cls = classById.get(row.classId);
        return !!cls && (!cls.isActive || !live(cls.deletedAt));
      }).length,
      activeWithInactiveOrDeletedSubject: activeTeaching.filter((row) => {
        const subject = subjectById.get(row.subjectId);
        return !!subject && (!subject.isActive || !live(subject.deletedAt));
      }).length,
      nonActiveOrDeletedRows: teaching.length - activeTeaching.length },
    enrollment: { classEnrollments: enrollments.length,
      activeClassEnrollments: enrollments.filter((row) => row.isActive && live(row.deletedAt)).length,
      activeEnrollmentWithInvalidClassOrStudent: enrollments.filter((row) => row.isActive && live(row.deletedAt) &&
        (!classById.has(row.classId) || userById.get(row.studentId)?.role !== 'STUDENT')).length },
    content: { topics: topics.length, activeTopics: topics.filter((row) => live(row.deletedAt)).length,
      topicsWithoutExplicitTermField: topics.length, topicsOnPairWithNoTermEvidence: topicWithNoCandidate,
      topicsOnPairWithOneTermCandidateStillUnconfirmed: topicWithOneCandidate,
      topicsOnPairWithMultipleTermCandidates: topicWithMultipleCandidates,
      invalidTopicContext: topics.filter((row) => !contextValid(row.classId, row.subjectId)).length,
      topicsMissingClass: topics.filter((row) => !classById.has(row.classId)).length,
      topicsMissingSubject: topics.filter((row) => !subjectById.has(row.subjectId)).length,
      lessons: lessons.length, orphanLessons: lessons.filter((row) => !topicById.has(row.topicId)).length,
      resources: resources.length, orphanResources: resources.filter((row) => !lessonById.has(row.lessonId)).length },
    assignment: { total: assignments.length, validExplicitScope: assignments.length - invalidAssignments.length,
      invalidOrOrphanScope: invalidAssignments.length, recipients: assignmentRecipients.length,
      submissions: submissions.length,
      orphanRecipients: assignmentRecipients.filter((row) => !assignmentById.has(row.assignmentId)).length,
      orphanSubmissions: submissions.filter((row) => !assignmentById.has(row.assignmentId)).length },
    exam: { total: exams.length, assigned: assignedExams.length,
      studyCoach: exams.length - assignedExams.length, withExplicitTerm: assignedExams.length - examWithoutTerm.length,
      missingTerm: examWithoutTerm.length,
      missingTermWithOneScheduleCandidate: examWithoutTerm.filter((row) => examScheduleCandidates(row).length === 1).length,
      missingTermWithNoScheduleCandidate: examWithoutTerm.filter((row) => examScheduleCandidates(row).length === 0).length,
      missingTermWithMultipleScheduleCandidates: examWithoutTerm.filter((row) => examScheduleCandidates(row).length > 1).length,
      explicitTermDisagreesWithSchedule: assignedExams.filter((row) => row.termId &&
        examScheduleCandidates(row).length > 0 && !examScheduleCandidates(row).includes(row.termId)).length,
      invalidClassSubjectOrExplicitTerm: invalidExams.length, lessonContextMismatch: examLessonMismatch,
      missingClass: assignedExams.filter((row) => !classById.has(row.classId ?? '')).length,
      missingSubject: assignedExams.filter((row) => !subjectById.has(row.subjectId ?? '')).length,
      missingTermOnInvalidContext: examWithoutTerm.filter((row) => !contextValid(row.classId, row.subjectId)).length,
      recipients: examRecipients.length, attempts: attempts.length,
      orphanRecipients: examRecipients.filter((row) => !examById.has(row.examId)).length,
      orphanAttempts: attempts.filter((row) => !examById.has(row.examId)).length },
    gradebook: { books: books.length, invalidBookScope: invalidBooks.length,
      gradeItems: items.length, itemSourceTypes: countBy(items.map((row) => row.sourceType)),
      invalidItemScope: items.filter((row) => !termValid(row.classId, row.subjectId, row.termId)).length,
      itemBookMismatch, itemSourceMismatch, studentGrades: grades.length,
      orphanStudentGrades: grades.filter((row) => !itemById.has(row.gradeItemId)).length,
      legacyStudentGradeRecords: legacyGrades.length,
      orphanLegacyGradebook: legacyGrades.filter((row) => !bookById.has(row.gradebookId)).length },
    progress: { resourceProgress: resourceProgress.length,
      orphanResourceProgress: resourceProgress.filter((row) => !resourceById.has(row.resourceId)).length,
      lessonCompletions: lessonCompletions.length,
      orphanLessonCompletions: lessonCompletions.filter((row) => !lessonById.has(row.lessonId)).length },
    attendance: { sessions: sessions.length, invalidSessionScope: invalidSessions.length,
      sessionRecipients: sessionRecipients.length,
      orphanSessionRecipients: sessionRecipients.filter((row) => !sessionById.has(row.sessionId)).length,
      records: records.length, sessionlessLegacyRecords: records.filter((row) => !row.sessionId).length,
      sessionRecordContextMismatch: sessionRecordMismatch },
  };
  process.stdout.write(JSON.stringify(report, null, 2) + '\n');
}

void main().catch((error: unknown) => {
  process.stderr.write(error instanceof Error ? error.message + '\n' : 'Course audit failed\n');
  process.exitCode = 1;
}).finally(() => prisma.$disconnect());
