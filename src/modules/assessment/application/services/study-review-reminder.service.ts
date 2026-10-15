import { createHash } from 'node:crypto';
import { Cron } from '@nestjs/schedule';
import { Injectable, Logger } from '@nestjs/common';
import { NotificationKind, Prisma, UserRole, UserStatus } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';

type ReminderLevel = 'HIGH' | 'MEDIUM' | 'LOW';

type ReminderCandidate = {
  id: string;
  attemptId: string | null;
  examId: string | null;
  studentId: string;
  classId: string | null;
  subjectId: string | null;
  report: unknown;
  generatedAt: Date;
};

const ACTIVE_ENROLLMENT = {
  isActive: true,
  OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
};

function performanceAccuracy(report: unknown): number | null {
  if (!report || typeof report !== 'object' || Array.isArray(report)) return null;
  const performance = (report as Record<string, unknown>).performance;
  if (!performance || typeof performance !== 'object' || Array.isArray(performance)) return null;
  const values = performance as Record<string, unknown>;
  if (typeof values.accuracy === 'number') return values.accuracy;
  if (
    typeof values.score === 'number' &&
    typeof values.totalPoints === 'number' &&
    values.totalPoints > 0
  ) return Math.round((values.score / values.totalPoints) * 100);
  return null;
}

function policyFor(accuracy: number): { level: ReminderLevel; idleDays: number; label: string } {
  if (accuracy < 50) return { level: 'LOW', idleDays: 1, label: 'cần ưu tiên ôn lại' };
  if (accuracy < 80) return { level: 'MEDIUM', idleDays: 3, label: 'cần duy trì ôn tập' };
  return { level: 'HIGH', idleDays: 7, label: 'nên ôn lại định kỳ' };
}

@Injectable()
export class StudyReviewReminderService {
  private readonly logger = new Logger(StudyReviewReminderService.name);

  constructor(private readonly prisma: PrismaService) {}

  @Cron('0 0 18 * * *', { timeZone: 'Asia/Ho_Chi_Minh' })
  async sendDailyReminders() {
    const result = await this.runNow();
    this.logger.log(`Đã gửi ${result.sent} nhắc ôn tập; bỏ qua ${result.skipped} học sinh.`);
  }

  async runNow(now = new Date()) {
    const analyses = await this.prisma.studyAnalysis.findMany({
      where: {
        attemptId: { not: null },
        examId: { not: null },
        classId: { not: null },
        subjectId: { not: null },
      },
      select: {
        id: true,
        attemptId: true,
        examId: true,
        studentId: true,
        classId: true,
        subjectId: true,
        report: true,
        generatedAt: true,
      },
      orderBy: { generatedAt: 'desc' },
      take: 1_000,
    }) as ReminderCandidate[];

    const latestByStudentSubject = new Map<string, ReminderCandidate>();
    for (const analysis of analyses) {
      const key = `${analysis.studentId}:${analysis.classId}:${analysis.subjectId}`;
      if (!latestByStudentSubject.has(key)) latestByStudentSubject.set(key, analysis);
    }
    const candidates = [...latestByStudentSubject.values()];
    if (!candidates.length) return { sent: 0, skipped: 0 };

    const [exams, enrollments, students] = await Promise.all([
      this.prisma.exam.findMany({
        where: { id: { in: candidates.flatMap((item) => item.examId ? [item.examId] : []) }, teacherId: { not: null }, deletedAt: null },
        select: { id: true, teacherId: true, title: true, subjectName: true, className: true },
      }),
      this.prisma.classStudentEnrollment.findMany({
        where: {
          ...ACTIVE_ENROLLMENT,
          classId: { in: candidates.flatMap((item) => item.classId ? [item.classId] : []) },
          studentId: { in: candidates.map((item) => item.studentId) },
        },
        select: { classId: true, studentId: true },
      }),
      this.prisma.user.findMany({
        where: { id: { in: candidates.map((item) => item.studentId) }, role: UserRole.STUDENT, status: UserStatus.ACTIVE },
        select: { id: true },
      }),
    ]);
    const byExam = new Map(exams.map((exam) => [exam.id, exam]));
    const activeEnrollment = new Set(enrollments.map((item) => `${item.classId}:${item.studentId}`));
    const activeStudentIds = new Set(students.map((student) => student.id));
    let sent = 0;
    let skipped = 0;

    for (const analysis of candidates) {
      const exam = analysis.examId ? byExam.get(analysis.examId) : null;
      const accuracy = performanceAccuracy(analysis.report);
      if (
        !exam || !exam.teacherId || accuracy === null || !analysis.attemptId ||
        !analysis.classId || !analysis.subjectId ||
        !activeStudentIds.has(analysis.studentId) ||
        !activeEnrollment.has(`${analysis.classId}:${analysis.studentId}`)
      ) {
        skipped++;
        continue;
      }
      const policy = policyFor(accuracy);
      const [latestView, practiceSet] = await Promise.all([
        this.prisma.studyMaterialView.findFirst({
          where: { analysisId: analysis.id, studentId: analysis.studentId },
          select: { lastActiveAt: true },
          orderBy: { lastActiveAt: 'desc' },
        }),
        this.prisma.studyPracticeSet.findUnique({
          where: { analysisId: analysis.id },
          select: { id: true },
        }),
      ]);
      const latestPractice = practiceSet
        ? await this.prisma.studyPracticeAttempt.findFirst({
            where: { practiceSetId: practiceSet.id, studentId: analysis.studentId },
            select: { createdAt: true, submittedAt: true },
            orderBy: { createdAt: 'desc' },
          })
        : null;
      const lastActivityAt = [
        analysis.generatedAt,
        latestView?.lastActiveAt,
        latestPractice?.createdAt,
        latestPractice?.submittedAt,
      ].filter((value): value is Date => value instanceof Date)
        .reduce((latest, value) => value > latest ? value : latest, analysis.generatedAt);
      const idleMilliseconds = now.getTime() - lastActivityAt.getTime();
      const intervalMilliseconds = policy.idleDays * 24 * 60 * 60 * 1_000;
      if (idleMilliseconds < intervalMilliseconds) {
        skipped++;
        continue;
      }
      const title = `Nhắc ôn tập: ${exam.subjectName?.trim() || 'môn học'}`;
      const latestReminder = await this.prisma.notification.findFirst({
        where: {
          studentId: analysis.studentId,
          classId: analysis.classId,
          subjectId: analysis.subjectId,
          title,
        },
        select: { createdAt: true },
        orderBy: { createdAt: 'desc' },
      });
      if (latestReminder && now.getTime() - latestReminder.createdAt.getTime() < intervalMilliseconds) {
        skipped++;
        continue;
      }
      const dateKey = now.toLocaleDateString('en-CA', { timeZone: 'Asia/Ho_Chi_Minh' });
      const id = createHash('sha256')
        .update(`study-review-reminder:${analysis.id}:${dateKey}`)
        .digest('hex')
        .slice(0, 24);
      const subject = exam.subjectName?.trim() || 'môn học này';
      const message = policy.level === 'LOW'
        ? `Kết quả gần nhất của bạn là ${accuracy}%. Bạn chưa có hoạt động ôn ${subject} trong ${policy.idleDays} ngày qua. Hãy mở phần ôn tập để đọc lại tài liệu và làm một lượt luyện ngắn.`
        : `Bạn ${policy.label} cho ${subject}. Bạn chưa có hoạt động ôn tập trong ${policy.idleDays} ngày qua. Dành ít phút xem lại tài liệu hoặc làm một lượt luyện.`;
      try {
        await this.prisma.notification.create({
          data: {
            id,
            senderId: exam.teacherId,
            senderName: 'EStude',
            kind: NotificationKind.CLASS_STUDENTS,
            classId: analysis.classId,
            subjectId: analysis.subjectId,
            examId: analysis.examId,
            studentId: analysis.studentId,
            targetRole: UserRole.STUDENT,
            actionUrl: `/student/attempts/${analysis.attemptId}/study`,
            title,
            message,
            recipients: { create: [{ userId: analysis.studentId }] },
          },
        });
        sent++;
      } catch (error) {
        // The id is deterministic for a day, so concurrent workers can safely race.
        if (!(error instanceof Prisma.PrismaClientKnownRequestError) || error.code !== 'P2002') throw error;
        skipped++;
      }
    }
    return { sent, skipped };
  }
}
