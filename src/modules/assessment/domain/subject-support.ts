export interface SupportExamEvidence {
  id: string;
  title: string;
  startsAt: string;
  endsAt: string;
  students: Array<{
    id: string;
    selectedAttempt: { id: string; status: string; percentage: number | null } | null;
  }>;
  questions: Array<{
    questionId: string; order: number; content: string; topicName: string;
    accuracy: number | null; supportStudentIds: string[];
  }>;
  hasUnscoredQuestions: boolean;
}

export function buildSubjectSupport(
  roster: Array<{ id: string; fullName: string; studentCode: string; joinedAt: Date; parentCount: number }>,
  exams: SupportExamEvidence[],
  now: Date,
) {
  return roster.map((student) => {
    const history = exams.flatMap((exam) => {
      const attempt = exam.students.find((entry) => entry.id === student.id)?.selectedAttempt;
      if (new Date(exam.startsAt) > now) return [];
      const submitted = attempt?.status === 'SUBMITTED';
      if (new Date(exam.endsAt) < student.joinedAt && !submitted) return [];
      return [{
        examId: exam.id, title: exam.title, endsAt: exam.endsAt,
        attemptId: submitted ? attempt.id : null,
        status: submitted ? 'SUBMITTED' : new Date(exam.endsAt) <= now ? 'OVERDUE' : 'OPEN',
        percentage: submitted && !exam.hasUnscoredQuestions ? attempt.percentage : null,
        awaitingGrading: submitted && exam.hasUnscoredQuestions,
      }];
    }).sort((left, right) => Date.parse(left.endsAt) - Date.parse(right.endsAt));
    const scored = history.filter((item) => item.percentage !== null);
    const mean = (values: number[]) => values.reduce((sum, value) => sum + value, 0) / values.length;
    const round = (value: number) => Math.round(value * 10) / 10;
    const average = scored.length ? round(mean(scored.map((item) => item.percentage!))) : null;
    const recent = scored.slice(-3);
    const recentAverage = recent.length ? round(mean(recent.map((item) => item.percentage!))) : null;
    const trend = scored.length >= 3 ? round(scored.at(-1)!.percentage! - mean(scored.slice(-3, -1).map((item) => item.percentage!))) : null;
    const overdue = history.filter((item) => item.status === 'OVERDUE').length;
    const lowCount = scored.filter((item) => item.percentage! < 50).length;
    // A single fully graded result below 50% is already a direct support signal.
    // Two results are required only for broader status/trend conclusions.
    const level = recentAverage !== null && recentAverage < 50
      ? 'HIGH'
      : scored.length < 2
        ? 'INSUFFICIENT'
        : recentAverage! < 60 || (trend !== null && trend <= -15)
          ? 'WATCH'
          : 'STABLE';
    const reasons: string[] = [];
    if (scored.length < 2) reasons.push(`Mới có ${scored.length} bài có điểm đầy đủ; chưa đủ dữ liệu kết luận xu hướng dài hạn.`);
    if (recentAverage !== null) reasons.push(`Trung bình ${recent.length} bài gần nhất: ${recentAverage}% (${round(recentAverage / 10)}/10).`);
    if (lowCount) reasons.push(`${lowCount}/${scored.length} bài có điểm dưới 50%.`);
    if (trend !== null && trend <= -15) reasons.push(`Bài gần nhất giảm ${Math.abs(trend)} điểm phần trăm so với trung bình hai bài trước.`);
    if (overdue) reasons.push(`${overdue} bài đã hết hạn chưa nộp; cần nhắc hoàn thành, không quy đổi thành điểm 0.`);
    const gaps = exams.flatMap((exam) => {
      if (!history.some((item) => item.examId === exam.id && item.status === 'SUBMITTED')) return [];
      return exam.questions.filter((question) => question.accuracy !== null && question.supportStudentIds.includes(student.id)).map((question) => ({
        examId: exam.id, examTitle: exam.title, questionId: question.questionId,
        questionNumber: question.order, content: question.content, topicName: question.topicName,
      }));
    });
    return {
      id: student.id, fullName: student.fullName, studentCode: student.studentCode, parentCount: student.parentCount,
      level, needsFollowUp: level === 'HIGH' || level === 'WATCH' || overdue > 0 || (recentAverage !== null && recentAverage < 60),
      averagePercentage: average, recentAveragePercentage: recentAverage, trendPercentagePoints: trend,
      scoredExamCount: scored.length, submittedExamCount: history.filter((item) => item.status === 'SUBMITTED').length,
      overdueExamCount: overdue, reasons, history, gaps,
    };
  }).sort((left, right) => Number(right.needsFollowUp) - Number(left.needsFollowUp)
    || (({ HIGH: 0, WATCH: 1, INSUFFICIENT: 2, STABLE: 3 }[left.level] ?? 4) - ({ HIGH: 0, WATCH: 1, INSUFFICIENT: 2, STABLE: 3 }[right.level] ?? 4))
    || left.fullName.localeCompare(right.fullName, 'vi'));
}
