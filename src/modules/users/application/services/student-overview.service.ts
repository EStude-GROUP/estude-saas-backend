import { readInternalResults, InternalResultsService } from '../../../academic-data/application/services/internal-results.service';
import { summarizePublishedResults } from '../../../academic-data/domain/internal-results';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { ForbiddenException, Injectable } from '@nestjs/common';
import { PrismaService } from '../../../../database/prisma.service';
import { ASSIGNED_EXAM_WHERE } from '../../../assessment/domain/assigned-exam';

const MAX_SUBJECT_RESULTS = 14;

export interface SubjectResult {
  subjectId: string;
  subjectCode: string;
  subjectName: string;
  examCount: number;
  averagePercentage: number | null;
  classAveragePercentage: number | null;
}

@Injectable()
export class StudentOverviewService {
  constructor(private readonly prisma: PrismaService, private readonly internal: InternalResultsService = new InternalResultsService(prisma)) {}

  async assertTeacherCanViewStudent(teacherId: string, studentId: string): Promise<void> {
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };
    const enrollments = await this.prisma.classStudentEnrollment.findMany({
      where: {
        studentId,
        isActive: true,
        ...notDeleted,
      },
      select: { classId: true },
    });
    const classIds = [...new Set(enrollments.map((enrollment) => enrollment.classId))];
    const assignment = classIds.length > 0
      ? await this.prisma.subjectTeacherAssignment.findFirst({
          where: {
            teacherId,
            classId: { in: classIds },
            isActive: true,
            ...notDeleted,
          },
          select: { id: true },
        })
      : null;
    const homeroomAssignment = !assignment && classIds.length > 0
      ? await this.prisma.classTeacherAssignment.findFirst({
          where: {
            teacherId,
            classId: { in: classIds },
            isActive: true,
            ...notDeleted,
          },
          select: { id: true },
        })
      : null;

    if (!assignment && !homeroomAssignment) {
      throw new ForbiddenException('Bạn không được phân công phụ trách học sinh này');
    }
  }

  async getOverview(studentId: string, _respectScoreVisibility = false, actor?: AuthenticatedUser) {
    void _respectScoreVisibility; // Compatibility argument; all report paths now respect publication.
    const report = actor ? await this.internal.report(actor, studentId, { pageSize: Number.MAX_SAFE_INTEGER }) :
      await readInternalResults(this.prisma, studentId, { pageSize: Number.MAX_SAFE_INTEGER });
    const classIds = report.classes.map((c) => c.id);
    const [enrollments, assignmentRows, attempts, exams] = await Promise.all([
      this.prisma.classStudentEnrollment.findMany({ where: { studentId }, include: { schoolClass: true }, orderBy: { joinedAt: 'desc' } }),
      this.prisma.subjectTeacherAssignment.findMany({ where: { classId: { in: classIds } } }),
      this.prisma.examAttempt.findMany({ where: { studentId }, orderBy: { startedAt: 'desc' } }),
      this.prisma.exam.findMany({ where: { classId: { in: classIds }, ...ASSIGNED_EXAM_WHERE } }),
    ]);
    const [subjects, teachers] = await Promise.all([
      this.prisma.subject.findMany({ where: { id: { in: report.subjects.map((s) => s.id) } } }),
      this.prisma.user.findMany({ where: { id: { in: [...new Set(assignmentRows.map((a) => a.teacherId))] } }, select: { id: true, fullName: true, accountName: true } }),
    ]);
    const assignments = assignmentRows.flatMap((a) => {
      const subject = subjects.find((s) => s.id === a.subjectId), teacher = teachers.find((t) => t.id === a.teacherId);
      return subject && teacher ? [{ ...a, subject, teacher }] : [];
    });
    const regular = report.items.filter((i) => i.assessmentPurpose === 'REGULAR');
    const percentage = (items: typeof report.items) => {
      const average = summarizePublishedResults(items.map((i) => i.assessmentMode === 'COMMENT' ? { ...i, score: null } : i)).find((g) => g.purpose === 'REGULAR')?.average;
      return average === undefined || average === null ? null : Math.round(average * 100) / 10;
    };
    const resultForSubject = (subject: typeof report.subjects[number], items: typeof report.items) => ({
      subjectId: subject.id, subjectCode: assignments.find((a) => a.subjectId === subject.id)?.subject?.code ?? '',
      subjectName: subject.name, examCount: items.filter((i) => i.subjectId === subject.id && i.assessmentPurpose === 'REGULAR' && i.normalizedScore !== null).length,
      averagePercentage: percentage(items.filter((i) => i.subjectId === subject.id)), classAveragePercentage: null,
    });
    const subjectResults = report.subjects.slice(0, MAX_SUBJECT_RESULTS).map((s) => resultForSubject(s, report.items));
    const semesterResults = report.terms.map((term) => ({
      id: term.id, name: term.name, status: term.status, startsAt: term.startsAt,
      endsAt: term.endsAt, academicYearId: term.academicYearId, academicYearName: report.years.find((y) => y.id === term.academicYearId)?.name ?? '--',
      examCount: regular.filter((r) => r.termId === term.id && r.normalizedScore !== null).length,
      averagePercentage: percentage(report.items.filter((r) => r.termId === term.id)),
    }));
    const termSubjectResults = report.terms.map((term) => ({ termId: term.id,
      subjectResults: report.subjects.slice(0, MAX_SUBJECT_RESULTS).map((s) => resultForSubject(s, report.items.filter((r) => r.termId === term.id))) }));
    const enrollmentItems = enrollments.filter((e) => classIds.includes(e.classId)).map((e) => ({
      id: e.id, joinedAt: e.joinedAt, isActive: e.isActive,
      class: { id: e.schoolClass.id, code: e.schoolClass.code, name: e.schoolClass.name },
      academicYear: report.years.find((y) => y.id === e.schoolClass.academicYearId) ?? null,
      subjects: assignments.filter((a) => a.classId === e.classId).map((a) => ({ id: a.subjectId,
        code: a.subject.code, name: a.subject.vietnameseName || a.subject.name, isActive: a.isActive, teacher: a.teacher })),
    }));
    const warnings = subjectResults.filter((s) => s.averagePercentage !== null && s.averagePercentage < 50).map((s) => ({
      id: `low-score-${s.subjectId}`, level: s.averagePercentage! < 30 ? 'HIGH' : 'MEDIUM', type: 'LOW_SCORE',
      title: `Kết quả ${s.subjectName} cần cải thiện`, description: `Trung bình các bài đánh giá đã công bố là ${s.averagePercentage!.toFixed(1)}%.`, subjectId: s.subjectId,
    }));
    for (const item of report.items.filter((i) => i.evaluationStatus === 'MISSING' && !i.excused)) warnings.push({
      id: `missed-activity-${item.id}`, level: 'MEDIUM', type: 'MISSED_EXAM', title: `Chưa hoàn thành ${item.title}`,
      description: report.subjects.find((s) => s.id === item.subjectId)?.name ?? 'Môn học', subjectId: item.subjectId,
    });
    const examResults = attempts.flatMap((attempt) => {
      const exam = exams.find((e) => e.id === attempt.examId);
      if (!exam) return [];
      const item = report.items.find((i) => i.sourceType === 'EXAM' && i.sourceAttemptId === attempt.id && i.publishedAt);
      const term = report.terms.find((t) => t.id === exam.termId);
      return [{ id: attempt.id, examId: exam.id, title: item?.title ?? exam.title, subjectId: exam.subjectId,
        subjectName: exam.subjectName, classId: exam.classId, className: exam.className,
        status: attempt.status, score: item?.score ?? null, totalPoints: item?.maxScore ?? attempt.maxScore ?? null,
        percentage: item?.normalizedScore === null || item?.normalizedScore === undefined ? null : Math.round(item.normalizedScore * 100) / 10,
        correctCount: null, startedAt: attempt.startedAt, submittedAt: attempt.submittedAt, durationSeconds: attempt.durationSeconds,
        termId: term?.id ?? null, termName: term?.name ?? null,
        academicYearName: report.years.find((y) => y.id === term?.academicYearId)?.name ?? null }];
    });
    return { summary: { classCount: enrollmentItems.length, subjectCount: report.subjects.length,
      completedExamCount: report.items.filter((i) => i.sourceType === 'EXAM' && i.completed).length,
      averagePercentage: percentage(report.items), warningCount: warnings.length },
      enrollments: enrollmentItems, subjectResults, semesterResults, termSubjectResults, examResults, warnings };
  }
}
