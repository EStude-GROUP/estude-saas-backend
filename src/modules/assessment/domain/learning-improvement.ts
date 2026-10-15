import { baselineIneligibility, jsonObject } from './learning-evidence';

export type ImprovementEvidence = {
  id: string; studentId: string; classId: string; subjectId: string; objectiveId: string;
  examId: string; sourceAttemptId: string; source: string; snapshotOrigin: string;
  assistance: string; gradingVersion: string; gradingStatus: string;
  scorableCount: number; correctCount: number; accuracy: number | null;
  observedAt: Date; questionSnapshot: unknown;
};

export type ImprovementStatus = 'INSUFFICIENT_EVIDENCE' | 'IMPROVED_NOT_MET' | 'ACHIEVED_TARGET' | 'NO_IMPROVEMENT';

export function questionIds(evidence: ImprovementEvidence): string[] {
  return Array.isArray(evidence.questionSnapshot)
    ? evidence.questionSnapshot.map(jsonObject).map((item) => typeof item.questionId === 'string' ? item.questionId : '').filter(Boolean)
    : [];
}

export function difficultyCounts(evidence: ImprovementEvidence): Record<string, number> {
  const counts: Record<string, number> = {};
  if (Array.isArray(evidence.questionSnapshot)) for (const item of evidence.questionSnapshot) {
    const difficulty = jsonObject(item).difficulty;
    const key = typeof difficulty === 'string' ? difficulty : 'UNKNOWN';
    counts[key] = (counts[key] ?? 0) + 1;
  }
  return counts;
}

export function evaluateImprovement(input: {
  baseline: ImprovementEvidence | null;
  after: ImprovementEvidence | null;
  minimumQuestions: number;
  targetAccuracyPercent: number | null;
  assignedAt: Date;
  equivalenceConfirmed: boolean;
}) {
  const { baseline, after } = input;
  const reasons: string[] = [];
  if (!baseline) reasons.push('Thiếu bằng chứng ban đầu đã được chọn');
  if (!after) reasons.push('Chưa có bài đánh giá lại đã nộp');
  if (input.targetAccuracyPercent === null || !Number.isFinite(input.targetAccuracyPercent))
    reasons.push('Chưa đặt ngưỡng đạt trước đánh giá lại');
  if (baseline) {
    const invalid = baselineIneligibility(baseline);
    if (invalid) reasons.push(`Mốc ban đầu: ${invalid}`);
    if (baseline.scorableCount < input.minimumQuestions) reasons.push('Mốc ban đầu có quá ít câu chấm được');
    if (!questionIds(baseline).length) reasons.push('Mốc ban đầu thiếu snapshot câu hỏi');
  }
  if (after) {
    if (after.source !== 'ASSIGNED_EXAM' || after.assistance !== 'NO_SYSTEM_HINTS') reasons.push('Bài sau không phải bài kiểm tra tự làm');
    if (after.snapshotOrigin !== 'ORIGINAL' || !questionIds(after).length) reasons.push('Bài sau thiếu snapshot gốc');
    if (after.gradingStatus !== 'COMPLETE' || after.accuracy === null) reasons.push('Bài sau chưa chấm đầy đủ');
    if (after.scorableCount < input.minimumQuestions) reasons.push('Bài sau có quá ít câu chấm được');
    if (after.observedAt.getTime() < input.assignedAt.getTime()) reasons.push('Bài sau được nộp trước khi giao đánh giá lại');
  }
  if (baseline && after) {
    if (baseline.studentId !== after.studentId || baseline.classId !== after.classId || baseline.subjectId !== after.subjectId || baseline.objectiveId !== after.objectiveId)
      reasons.push('Hai bài không cùng học sinh, lớp, môn và mục tiêu');
    if (baseline.examId === after.examId || baseline.sourceAttemptId === after.sourceAttemptId)
      reasons.push('Bài sau phải là đề/lượt mới');
    if (baseline.gradingVersion !== after.gradingVersion) reasons.push('Quy tắc chấm giữa hai bài khác nhau');
    const original = new Set(questionIds(baseline));
    if (questionIds(after).some((id) => original.has(id))) reasons.push('Bài sau lặp lại câu hỏi ban đầu');
  }
  if (!input.equivalenceConfirmed) reasons.push('Giáo viên chưa xác nhận phạm vi/độ khó tương đương');
  const baselineAccuracy = baseline?.accuracy ?? null;
  const afterAccuracy = after?.accuracy ?? null;
  const deltaPercentagePoints = baselineAccuracy === null || afterAccuracy === null
    ? null : Math.round((afterAccuracy - baselineAccuracy) * 100) / 100;
  const status: ImprovementStatus = reasons.length ? 'INSUFFICIENT_EVIDENCE'
    : deltaPercentagePoints === null || deltaPercentagePoints <= 0 ? 'NO_IMPROVEMENT'
      : afterAccuracy !== null && afterAccuracy >= input.targetAccuracyPercent! ? 'ACHIEVED_TARGET' : 'IMPROVED_NOT_MET';
  return {
    status, reasons, baselineAccuracy, afterAccuracy, deltaPercentagePoints,
    baselineQuestions: baseline?.scorableCount ?? 0, afterQuestions: after?.scorableCount ?? 0,
    baselineDifficulty: baseline ? difficultyCounts(baseline) : {},
    afterDifficulty: after ? difficultyCounts(after) : {},
    targetAccuracyPercent: input.targetAccuracyPercent,
    baselineEvidenceId: baseline?.id ?? null, afterEvidenceId: after?.id ?? null,
  };
}

export interface ImprovementReportRow {
  status: string;
  paired: boolean;
  deltaPercentagePoints: number | null;
  overdue: boolean;
  hasSubmittedReassessment: boolean;
  awaitingTeacher: boolean;
}

export function aggregateImprovementRows(rows: ImprovementReportRow[]) {
  const paired = rows.filter((row) => row.paired && row.deltaPercentagePoints !== null);
  const achieved = paired.filter((row) => row.status === 'ACHIEVED').length;
  return {
    denominator: { assignedPlans: rows.length, pairedStudents: paired.length },
    counts: {
      assigned: rows.length,
      inProgress: rows.filter((row) => row.status === 'IN_PROGRESS').length,
      waitingReassessment: rows.filter((row) => row.status === 'WAITING_REASSESSMENT').length,
      overdue: rows.filter((row) => row.overdue).length,
      achieved,
      needsAdjustment: rows.filter((row) => row.status === 'NEEDS_ADJUSTMENT').length,
      insufficientEvidence: rows.filter((row) => !row.paired).length,
      awaitingTeacher: rows.filter((row) => row.awaitingTeacher).length,
    },
    achievedRateAmongPaired: paired.length ? Math.round((achieved / paired.length) * 1000) / 10 : null,
    reassessmentCoverage: rows.length ? Math.round((paired.length / rows.length) * 1000) / 10 : null,
    averagePairedChange: paired.length
      ? Math.round((paired.reduce((sum, row) => sum + row.deltaPercentagePoints!, 0) / paired.length) * 100) / 100
      : null,
  };
}
