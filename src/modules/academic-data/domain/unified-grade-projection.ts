import type { GradeItem, GradeSlotMapping, StudentGrade } from '@prisma/client';
import { regularCount, roundGrade, type Mark, type GradeMarks, type GradePolicy } from './grade-calculation';

export type SlotProjection = {
  marks: GradeMarks;
  hasGrade: boolean;
  includedItemIds: string[];
};

export function officialSlotKeys(policy: GradePolicy): string[] {
  return [...Array.from({ length: regularCount(policy) }, (_, index) => `TX${index + 1}`), 'GK', 'CK'];
}

export function publishedMark(grade: StudentGrade | undefined, item: GradeItem, policy: GradePolicy): Mark {
  if (!grade?.publishedAt || grade.publishedEvaluationStatus !== 'GRADED') return null;
  if (policy.assessmentMode === 'COMMENT') {
    return grade.publishedAssessmentValue === 'PASS' || grade.publishedAssessmentValue === 'FAIL'
      ? grade.publishedAssessmentValue : null;
  }
  const value = grade.publishedRawScore;
  const max = grade.maxScoreSnapshot;
  if (value === null || !Number.isFinite(value) || !Number.isFinite(max) || max <= 0 ||
    value < 0 || value > max || item.maxScore !== max) return null;
  return roundGrade((value / max) * 10);
}

export function projectOfficialSlots(
  policy: GradePolicy,
  mappings: GradeSlotMapping[],
  items: GradeItem[],
  grades: StudentGrade[],
  studentId: string,
): SlotProjection {
  const keys = officialSlotKeys(policy);
  const marks: GradeMarks = {
    regular: Array.from({ length: regularCount(policy) }, () => null),
    midterm: null,
    final: null,
  };
  const itemById = new Map(items.map((item) => [item.id, item]));
  const gradeByItemId = new Map(grades.filter((grade) => grade.studentId === studentId)
    .map((grade) => [grade.gradeItemId, grade]));
  const includedItemIds: string[] = [];
  let hasGrade = false;
  for (const mapping of mappings) {
    if (!keys.includes(mapping.slotKey)) continue;
    const item = itemById.get(mapping.gradeItemId);
    if (!item || mapping.gradebookId !== item.gradebookId) continue;
    includedItemIds.push(item.id);
    const grade = gradeByItemId.get(item.id);
    const mark = publishedMark(grade, item, policy);
    if (grade?.publishedAt) hasGrade = true;
    if (mapping.slotKey === 'GK') marks.midterm = mark;
    else if (mapping.slotKey === 'CK') marks.final = mark;
    else marks.regular[Number(mapping.slotKey.slice(2)) - 1] = mark;
  }
  return { marks, hasGrade, includedItemIds };
}
