import { PrismaClient } from '@prisma/client';

// Read-only aggregate verifier; intentionally has no apply/write mode.
const db = new PrismaClient();
const counts = (values: Iterable<string>) => {
  const result: Record<string, number> = {};
  for (const value of values) result[value] = (result[value] ?? 0) + 1;
  return result;
};
const key = (...values: string[]) => values.join(':');

async function main() {
  const [items, grades, mappings, books, exams, attempts, classes, subjects, terms, records,
    assignments, recipients, examRecipients, audits] = await Promise.all([
    db.gradeItem.findMany(), db.studentGrade.findMany(), db.gradeSlotMapping.findMany(),
    db.gradebook.findMany(), db.exam.findMany(), db.examAttempt.findMany(),
    db.schoolClass.findMany(), db.subject.findMany(), db.term.findMany(),
    db.studentGradeRecord.findMany(), db.assignment.findMany(),
    db.assignmentRecipient.findMany(), db.examRecipient.findMany(),
    db.gradeRecordAudit.findMany(),
  ]);
  const itemById = new Map(items.map((row) => [row.id, row]));
  const examById = new Map(exams.map((row) => [row.id, row]));
  const attemptById = new Map(attempts.map((row) => [row.id, row]));
  const classById = new Map(classes.map((row) => [row.id, row]));
  const termById = new Map(terms.map((row) => [row.id, row]));
  const bookById = new Map(books.map((row) => [row.id, row]));
  const subjectSet = new Set(subjects.map((row) => row.id));
  const assignmentSet = new Set(assignments.map((row) => row.id));
  const quarantine = exams.filter((row) => row.kind === 'ASSIGNED_EXAM' &&
    !subjectSet.has(row.subjectId ?? ''));
  const result = {
    databaseAccess: 'POST_AUDIT_READ_ONLY',
    baselinePreserved: { gradebooks: books.length, studentGradeRecords: records.length,
      exams: exams.length, examAttempts: attempts.length, assignments: assignments.length },
    gradeItems: { total: items.length, bySource: counts(items.map((row) => row.sourceType)),
      byStatus: counts(items.map((row) => row.status)),
      pendingConfiguration: items.filter((row) => row.status === 'PENDING_GRADEBOOK_CONFIGURATION').length,
      duplicateSourceKey: items.length - new Set(items.map((row) => row.sourceKey)).size,
      orphanGradebook: items.filter((row) => row.gradebookId && !bookById.has(row.gradebookId)).length,
      invalidScope: items.filter((row) => !classById.has(row.classId) || !subjectSet.has(row.subjectId) ||
        !termById.has(row.termId) || classById.get(row.classId)?.academicYearId !== row.academicYearId ||
        termById.get(row.termId)?.academicYearId !== row.academicYearId ||
        (row.gradebookId && (bookById.get(row.gradebookId)?.classId !== row.classId ||
          bookById.get(row.gradebookId)?.subjectId !== row.subjectId ||
          bookById.get(row.gradebookId)?.termId !== row.termId))).length,
      orphanSource: items.filter((row) => row.sourceType === 'EXAM' ? !examById.has(row.sourceId ?? '') :
        row.sourceType === 'ASSIGNMENT' ? !assignmentSet.has(row.sourceId ?? '') : false).length,
      studyCoachItems: items.filter((row) => row.sourceType === 'EXAM' &&
        examById.get(row.sourceId ?? '')?.kind === 'STUDY_COACH').length,
    },
    studentGrades: { total: grades.length, publication: counts(grades.map((row) => row.publicationStatus)),
      evaluation: counts(grades.map((row) => row.evaluationStatus)),
      scoreZero: grades.filter((row) => row.rawScore === 0).length,
      scoreNull: grades.filter((row) => row.rawScore === null).length,
      orphanItem: grades.filter((row) => !itemById.has(row.gradeItemId)).length,
      duplicateItemStudent: grades.length - new Set(grades.map((row) => key(row.gradeItemId, row.studentId))).size,
      invalidScore: grades.filter((row) => row.rawScore !== null &&
        (row.rawScore < 0 || row.rawScore > row.maxScoreSnapshot)).length,
      publishedWithoutEvidence: grades.filter((row) => row.publicationStatus === 'PUBLISHED' && !row.publishedAt).length,
      draftWithPublishedSnapshot: grades.filter((row) => row.publicationStatus === 'DRAFT' && !!row.publishedAt).length,
      invalidSourceAttempt: grades.filter((row) => {
        const item = itemById.get(row.gradeItemId);
        if (item?.sourceType !== 'EXAM') return false;
        const attempt = attemptById.get(row.sourceAttemptId ?? '');
        return !attempt || attempt.examId !== item.sourceId || attempt.studentId !== row.studentId;
      }).length,
    },
    mapping: { total: mappings.length,
      duplicateSlot: mappings.length - new Set(mappings.map((row) => key(row.gradebookId, row.slotKey))).size,
      duplicateItem: mappings.length - new Set(mappings.map((row) => row.gradeItemId)).size,
      invalidScope: mappings.filter((row) => itemById.get(row.gradeItemId)?.gradebookId !== row.gradebookId).length },
    exams: { withTerm: exams.filter((row) => !!row.termId).length,
      audience: counts(exams.map((row) => row.audienceProvenance ?? 'UNSET')),
      resultPublication: counts(exams.map((row) => row.resultStatus ?? 'UNSET')),
      finalizedAttempts: attempts.filter((row) => row.gradingStatus === 'FINALIZED').length,
      recipientRows: examRecipients.length,
      duplicateRecipients: examRecipients.length - new Set(examRecipients.map((row) => key(row.examId, row.studentId))).size },
    quarantinedExams: { count: quarantine.length,
      scoredAttempts: attempts.filter((row) => quarantine.some((exam) => exam.id === row.examId) &&
        row.status === 'SUBMITTED' && row.score !== null).length,
      gradeItems: items.filter((row) => quarantine.some((exam) => exam.id === row.sourceId)).length,
      alteredContext: quarantine.filter((row) => !!row.termId || !!row.resultStatus || !!row.audienceProvenance).length },
    assignmentRecipientRows: recipients.length,
    gradeAuditRows: audits.length,
    notes: ['No StudentGradeRecord was deleted or rewritten.',
      'LEGACY_UNKNOWN does not imply a reconstructed audience.',
      'Draft grade scores are not official report scores.',
      'Historical attempts without maxScore snapshot require separate review.'],
  };
  process.stdout.write(`${JSON.stringify(result, null, 2)}\n`);
}

void main().catch(() => {
  process.stderr.write('POST_AUDIT_FAILED\n');
  process.exitCode = 1;
}).finally(async () => db.$disconnect());
