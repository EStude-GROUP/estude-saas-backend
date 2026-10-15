import { createHash } from 'node:crypto';
import { createReadStream, existsSync } from 'node:fs';
import { resolve } from 'node:path';
import { PrismaClient, type Prisma } from '@prisma/client';

// Preview by default. Apply requires an independently verified full backup and exact plan hash.
const prisma = new PrismaClient();
const arg = (name: string) => {
  const index = process.argv.indexOf(name);
  return index < 0 ? null : process.argv[index + 1] ?? null;
};
const isApply = process.argv.includes('--apply');
const finite = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value);
const jsonObject = (value: unknown): Record<string, unknown> | null =>
  value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : null;
const jsonArray = (value: unknown): unknown[] => Array.isArray(value) ? value : [];
const stringValue = (value: unknown): string => typeof value === 'string' ? value : '';
const hashOf = (value: unknown) => createHash('sha256').update(JSON.stringify(value)).digest('hex');
type ExamRow = Awaited<ReturnType<typeof prisma.exam.findMany>>[number];
type AttemptRow = Awaited<ReturnType<typeof prisma.examAttempt.findMany>>[number];
type PlanRow = {
  exam: ExamRow; termId: string; academicYearId: string;
  attempts: AttemptRow[]; gradeAttemptIds: string[]; questionTypeUnknown: boolean;
};

async function backupVerified() {
  const path = resolve(arg('--backup') ?? '');
  const expected = arg('--backup-sha');
  if (!path.startsWith(resolve(process.cwd(), '..', 'backups') + '\\') ||
    !path.endsWith('.archive.gz') || !existsSync(path) || !expected || !/^[a-f0-9]{64}$/.test(expected))
    throw new Error('VERIFIED_BACKUP_REQUIRED');
  const digest = createHash('sha256');
  for await (const chunk of createReadStream(path)) digest.update(chunk as Buffer);
  if (digest.digest('hex') !== expected) throw new Error('BACKUP_HASH_MISMATCH');
}

async function createIndexes() {
  const specs = [
    ['grade_items', 'source_key_unique', { source_key: 1 }],
    ['student_grades', 'grade_item_student_unique', { grade_item_id: 1, student_id: 1 }],
    ['exam_recipients', 'exam_student_unique', { exam_id: 1, student_id: 1 }],
    ['grade_slot_mappings', 'gradebook_slot_unique', { gradebook_id: 1, slot_key: 1 }],
    ['grade_slot_mappings', 'grade_item_unique', { grade_item_id: 1 }],
    ['gradebook_student_comments', 'gradebook_student_unique', { gradebook_id: 1, student_id: 1 }],
  ] as const;
  for (const [collection, name, key] of specs)
    await prisma.$runCommandRaw({ createIndexes: collection, indexes: [{ key, name, unique: true }] });
}

async function main() {
  const database = new URL(process.env.DATABASE_URL ?? '').pathname;
  if (database !== '/estude') throw new Error('UNEXPECTED_DATABASE');
  const [books, records, assignments, submissions, exams, attempts, classes, subjects, terms, questions,
    existingItems, existingGrades] = await Promise.all([
    prisma.gradebook.findMany(), prisma.studentGradeRecord.findMany(),
    prisma.assignment.findMany(), prisma.submission.findMany(),
    prisma.exam.findMany(), prisma.examAttempt.findMany(),
    prisma.schoolClass.findMany(), prisma.subject.findMany(), prisma.term.findMany(),
    prisma.question.findMany({ select: { id: true, type: true } }),
    prisma.gradeItem.findMany(), prisma.studentGrade.findMany(),
  ]);
  const baseline = { gradebooks: books.length, legacyRecords: records.length,
    exams: exams.length, attempts: attempts.length, assignments: assignments.length, submissions: submissions.length };
  if (JSON.stringify(baseline) !== JSON.stringify({ gradebooks: 1, legacyRecords: 0,
    exams: 24, attempts: 27, assignments: 0, submissions: 0 }))
    throw new Error(`BASELINE_CHANGED:${JSON.stringify(baseline)}`);
  const classMap = new Map(classes.map((row) => [row.id, row]));
  const subjectSet = new Set(subjects.map((row) => row.id));
  const questionType = new Map(questions.map((row) => [row.id, row.type]));
  const valid: PlanRow[] = [];
  const quarantined: { examId: string; reason: string; affectedScoredAttempts: number }[] = [];
  const preview: { examId: string; candidateTermId: string | null; reason: string; confidence: string }[] = [];
  for (const exam of exams.filter((row) => row.kind === 'ASSIGNED_EXAM' ||
    (row.kind === null && !!row.classId && !!row.subjectId))) {
    const schoolClass = classMap.get(exam.classId ?? '');
    const rawStart = jsonObject(exam.settings)?.startsAt;
    const startsAt = typeof rawStart === 'string' ? new Date(rawStart) : null;
    const candidates = schoolClass && startsAt && Number.isFinite(startsAt.getTime()) ?
      terms.filter((term) => term.academicYearId === schoolClass.academicYearId &&
        term.startsAt <= startsAt && startsAt <= term.endsAt) : [];
    const examAttempts = attempts.filter((row) => row.examId === exam.id);
    const reason = !schoolClass ? 'CLASS_NOT_FOUND' : !subjectSet.has(exam.subjectId ?? '') ?
      'SUBJECT_NOT_FOUND' : candidates.length !== 1 ? 'TERM_NOT_UNIQUE' :
      !finite(exam.totalPoints) || exam.totalPoints <= 0 ? 'INVALID_MAX_SCORE' :
      !exam.teacherId ? 'TEACHER_UNKNOWN' : null;
    preview.push({ examId: exam.id, candidateTermId: candidates.length === 1 ? candidates[0].id : null,
      reason: reason ?? 'SCHEDULE_START_WITHIN_UNIQUE_CLASS_YEAR_TERM', confidence: reason ? 'QUARANTINED' : 'HIGH_INFERRED' });
    if (reason || !schoolClass || candidates.length !== 1) {
      quarantined.push({ examId: exam.id, reason: reason ?? 'TERM_NOT_UNIQUE',
        affectedScoredAttempts: examAttempts.filter((row) => row.status === 'SUBMITTED' && finite(row.score)).length });
      continue;
    }
    const types = jsonArray(exam.questions).map((raw) => questionType.get(stringValue(jsonObject(raw)?.questionId)));
    const unknown = types.some((type) => !type);
    const essay = types.includes('ESSAY');
    const finalized = examAttempts.filter((row) => row.status === 'SUBMITTED' && finite(row.score) &&
      !unknown && !essay && finite(row.maxScore) && row.maxScore > 0 && row.score >= 0 && row.score <= row.maxScore);
    const selected = new Map<string, AttemptRow>();
    for (const attempt of [...finalized].sort((a, b) =>
      (a.submittedAt?.getTime() ?? 0) - (b.submittedAt?.getTime() ?? 0) || a.id.localeCompare(b.id)))
      selected.set(attempt.studentId, attempt);
    valid.push({ exam, termId: candidates[0].id, academicYearId: schoolClass.academicYearId,
      attempts: examAttempts, gradeAttemptIds: [...selected.values()].map((row) => row.id), questionTypeUnknown: unknown });
  }
  const plan = valid.map((row) => ({ examId: row.exam.id, termId: row.termId,
    gradeAttemptIds: row.gradeAttemptIds.sort() })).sort((a, b) => a.examId.localeCompare(b.examId));
  const planSha = hashOf({ baseline, plan, quarantined });
  const attemptExclusions: Record<string, number> = {};
  let missingSnapshotWithinExamMax = 0;
  const missingSnapshotAttemptIds: string[] = [];
  for (const row of valid) for (const attempt of row.attempts) {
    if (attempt.status === 'SUBMITTED' && finite(attempt.score) &&
      (!finite(attempt.maxScore) || attempt.maxScore <= 0) &&
      attempt.score >= 0 && attempt.score <= row.exam.totalPoints) {
      missingSnapshotWithinExamMax++;
      missingSnapshotAttemptIds.push(attempt.id);
    }
    const reason = attempt.status !== 'SUBMITTED' ? 'NOT_SUBMITTED' : !finite(attempt.score) ?
      'NO_NUMERIC_SCORE' : row.questionTypeUnknown ? 'UNKNOWN_QUESTION_TYPE' :
      jsonArray(row.exam.questions).some((raw) => questionType.get(stringValue(jsonObject(raw)?.questionId)) === 'ESSAY') ?
        'ESSAY' : !finite(attempt.maxScore) || attempt.maxScore <= 0 ? 'NO_VALID_MAX_SCORE_SNAPSHOT' :
        attempt.score < 0 || attempt.score > attempt.maxScore ? 'SCORE_OUTSIDE_SNAPSHOT' : 'ELIGIBLE';
    attemptExclusions[reason] = (attemptExclusions[reason] ?? 0) + 1;
  }
  const result = { mode: isApply ? 'APPLY' : 'PREVIEW', baseline,
    candidateExams: valid.length, candidateDraftGrades: valid.reduce((sum, row) => sum + row.gradeAttemptIds.length, 0),
    attemptExclusions, missingSnapshotWithinExamMax,
    missingSnapshotAttemptIds: missingSnapshotAttemptIds.sort(),
    quarantined, termPreview: preview, existingItems: existingItems.length, existingGrades: existingGrades.length,
    planSha, audiencePolicy: 'LEGACY_UNKNOWN; no recipient rows reconstructed',
    publicationPolicy: 'UNPUBLISHED; historical numeric scores become DRAFT only',
    multipleAttemptPolicy: 'LATEST_FINALIZED_ATTEMPT by submittedAt then id' };
  if (!isApply) { process.stdout.write(`${JSON.stringify(result, null, 2)}\n`); return; }
  await backupVerified();
  if (arg('--plan-sha') !== planSha) throw new Error('PLAN_HASH_MISMATCH');
  if (quarantined.length !== 2 || quarantined.some((row) => row.reason !== 'SUBJECT_NOT_FOUND') || valid.length !== 15)
    throw new Error('QUARANTINE_OR_CANDIDATE_COUNT_CHANGED');
  if (valid.some((row) => !['ACTIVE', 'UPCOMING'].includes(terms.find((term) => term.id === row.termId)?.status ?? '')))
    throw new Error('MIGRATION_TERM_LOCKED');
  if (records.length || assignments.length || submissions.length) throw new Error('NONEMPTY_LEGACY_OR_ASSIGNMENT');
  if (existingItems.some((row) => row.sourceType !== 'EXAM') ||
    existingItems.some((row) => quarantined.some((q) => row.sourceId === q.examId)))
    throw new Error('UNEXPECTED_EXISTING_GRADE_ITEM');
  await createIndexes();
  const counts = { examContexts: 0, gradeItems: 0, draftGrades: 0, finalizedAttempts: 0, noops: 0 };
  for (const row of valid) {
    const exam = row.exam;
    const book = books.find((item) => item.classId === exam.classId &&
      item.subjectId === exam.subjectId && item.termId === row.termId);
    await prisma.$transaction(async (tx: Prisma.TransactionClient) => {
      const current = await tx.exam.findUniqueOrThrow({ where: { id: exam.id } });
      if (current.termId && current.termId !== row.termId) throw new Error('EXAM_TERM_CONFLICT');
      if (current.resultStatus === 'PUBLISHED' || current.audienceProvenance === 'SNAPSHOT')
        throw new Error('EXAM_PUBLICATION_OR_AUDIENCE_CONFLICT');
      if (current.termId !== row.termId || current.resultStatus !== 'UNPUBLISHED' ||
        current.audienceProvenance !== 'LEGACY_UNKNOWN') {
        await tx.exam.update({ where: { id: exam.id }, data: {
          termId: row.termId, resultStatus: 'UNPUBLISHED', audienceProvenance: 'LEGACY_UNKNOWN',
        } });
        counts.examContexts++;
      }
      let item = await tx.gradeItem.findUnique({ where: { sourceKey: `EXAM:${exam.id}` } });
      if (item && (item.classId !== exam.classId || item.subjectId !== exam.subjectId ||
        item.termId !== row.termId || item.maxScore !== exam.totalPoints))
        throw new Error('GRADE_ITEM_CONTEXT_CONFLICT');
      if (!item) {
        item = await tx.gradeItem.create({ data: {
          gradebookId: book?.id ?? null, classId: exam.classId!, subjectId: exam.subjectId!,
          academicYearId: row.academicYearId, termId: row.termId,
          sourceType: 'EXAM', sourceId: exam.id, sourceKey: `EXAM:${exam.id}`,
          title: exam.title, maxScore: exam.totalPoints,
          status: exam.deletedAt ? 'ARCHIVED' : book ? 'ACTIVE' : 'PENDING_GRADEBOOK_CONFIGURATION',
          createdById: exam.teacherId!, publishedAt: null,
        } });
        await tx.gradeRecordAudit.create({ data: {
          gradebookId: book?.id ?? null, gradeItemId: item.id, examId: exam.id,
          sourceType: 'EXAM', action: 'MIGRATION_EXAM_ITEM_CREATED', actorKind: 'SYSTEM',
          reason: 'UNIFIED_GRADEBOOK_MIGRATION', before: {}, after: { status: item.status, termId: row.termId },
        } });
        counts.gradeItems++;
      }
      const selectedIds = new Set(row.gradeAttemptIds);
      for (const attempt of row.attempts) {
        const eligible = attempt.status === 'SUBMITTED' && finite(attempt.score) &&
          !row.questionTypeUnknown && !jsonArray(exam.questions).some((raw) =>
            questionType.get(stringValue(jsonObject(raw)?.questionId)) === 'ESSAY') &&
          finite(attempt.maxScore) && attempt.maxScore > 0 && attempt.score >= 0 && attempt.score <= attempt.maxScore;
        if (eligible && attempt.gradingStatus !== 'FINALIZED') {
          await tx.examAttempt.update({ where: { id: attempt.id }, data: { gradingStatus: 'FINALIZED' } });
          counts.finalizedAttempts++;
        }
        if (!selectedIds.has(attempt.id)) continue;
        const key = { gradeItemId_studentId: { gradeItemId: item.id, studentId: attempt.studentId } };
        const prior = await tx.studentGrade.findUnique({ where: key });
        if (prior) {
          if (prior.sourceAttemptId !== attempt.id || prior.rawScore !== attempt.score ||
            prior.publicationStatus !== 'DRAFT' || prior.publishedAt)
            throw new Error('EXISTING_GRADE_CONFLICT');
          counts.noops++;
          continue;
        }
        const grade = await tx.studentGrade.create({ data: {
          gradeItemId: item.id, studentId: attempt.studentId,
          evaluationStatus: 'GRADED', publicationStatus: 'DRAFT', rawScore: attempt.score,
          maxScoreSnapshot: item.maxScore, sourceAttemptId: attempt.id, gradedAt: attempt.submittedAt,
        } });
        await tx.gradeRecordAudit.create({ data: {
          gradebookId: book?.id ?? null, gradeItemId: item.id, studentGradeId: grade.id,
          examId: exam.id, examAttemptId: attempt.id, sourceType: 'EXAM', studentId: attempt.studentId,
          action: 'MIGRATION_EXAM_DRAFT_GRADE', actorKind: 'SYSTEM', reason: 'HISTORICAL_SCORE_NOT_PUBLISHED',
          before: {}, after: { evaluationStatus: 'GRADED', publicationStatus: 'DRAFT', rawScore: attempt.score,
            sourceAttemptId: attempt.id },
        } });
        counts.draftGrades++;
      }
    });
  }
  process.stdout.write(`${JSON.stringify({ ...result, writes: counts }, null, 2)}\n`);
}

void main().catch((error: unknown) => {
  process.stderr.write(`${error instanceof Error ? error.message : 'MIGRATION_FAILED'}\n`);
  process.exitCode = 1;
}).finally(async () => prisma.$disconnect());
