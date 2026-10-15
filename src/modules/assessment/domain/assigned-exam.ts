import { ExamKind, Prisma } from '@prisma/client';

type ExamRecord = Prisma.ExamGetPayload<object>;

export type AssignedExamRecord = ExamRecord & {
  teacherId: string;
  subjectId: string;
  subjectName: string;
  classId: string;
  className: string;
};

// Legacy MongoDB records may not contain `kind` until the additive backfill runs.
// Anything not explicitly marked STUDY_COACH remains an assigned exam.
export const ASSIGNED_EXAM_WHERE: Prisma.ExamWhereInput = {
  NOT: { kind: ExamKind.STUDY_COACH },
};

export function isAssignedExamRecord(exam: ExamRecord): exam is AssignedExamRecord {
  return (
    exam.kind !== ExamKind.STUDY_COACH &&
    typeof exam.teacherId === 'string' &&
    typeof exam.subjectId === 'string' &&
    typeof exam.subjectName === 'string' &&
    typeof exam.classId === 'string' &&
    typeof exam.className === 'string'
  );
}
