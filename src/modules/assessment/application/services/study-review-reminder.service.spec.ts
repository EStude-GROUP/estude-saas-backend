import { StudyReviewReminderService } from './study-review-reminder.service';
import { PrismaService } from '../../../../database/prisma.service';

const now = new Date('2026-09-30T11:00:00.000Z');

function analysis(id: string, studentId: string, accuracy: number, daysIdle: number) {
  return {
    id,
    attemptId: `attempt-${id}`,
    examId: `exam-${id}`,
    studentId,
    classId: 'class',
    subjectId: 'subject',
    report: { performance: { accuracy } },
    generatedAt: new Date(now.getTime() - daysIdle * 24 * 60 * 60 * 1_000),
  };
}

describe('StudyReviewReminderService', () => {
  it('reminds a weak inactive student daily while leaving a recently inactive strong student alone', async () => {
    const weak = analysis('weak', 'student-weak', 40, 2);
    const strong = analysis('strong', 'student-strong', 90, 2);
    const notificationCreate = jest.fn().mockResolvedValue({ id: 'reminder' });
    const prisma = {
      studyAnalysis: { findMany: jest.fn().mockResolvedValue([weak, strong]) },
      exam: { findMany: jest.fn().mockResolvedValue([
        { id: weak.examId, teacherId: 'teacher', title: 'Sử', subjectName: 'Lịch sử', className: '12A' },
        { id: strong.examId, teacherId: 'teacher', title: 'Sử', subjectName: 'Lịch sử', className: '12A' },
      ]) },
      classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([
        { classId: 'class', studentId: weak.studentId },
        { classId: 'class', studentId: strong.studentId },
      ]) },
      user: { findMany: jest.fn().mockResolvedValue([{ id: weak.studentId }, { id: strong.studentId }]) },
      studyMaterialView: { findFirst: jest.fn().mockResolvedValue(null) },
      studyPracticeSet: { findUnique: jest.fn().mockResolvedValue(null) },
      notification: { findFirst: jest.fn().mockResolvedValue(null), create: notificationCreate },
    };
    const service = new StudyReviewReminderService(prisma as unknown as PrismaService);

    await expect(service.runNow(now)).resolves.toEqual({ sent: 1, skipped: 1 });
    expect(notificationCreate).toHaveBeenCalledTimes(1);
  });

  it('does not send another reminder during the configured interval', async () => {
    const weak = analysis('weak', 'student-weak', 40, 3);
    const prisma = {
      studyAnalysis: { findMany: jest.fn().mockResolvedValue([weak]) },
      exam: { findMany: jest.fn().mockResolvedValue([{ id: weak.examId, teacherId: 'teacher', title: 'Sử', subjectName: 'Lịch sử', className: '12A' }]) },
      classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([{ classId: 'class', studentId: weak.studentId }]) },
      user: { findMany: jest.fn().mockResolvedValue([{ id: weak.studentId }]) },
      studyMaterialView: { findFirst: jest.fn().mockResolvedValue(null) },
      studyPracticeSet: { findUnique: jest.fn().mockResolvedValue(null) },
      notification: {
        findFirst: jest.fn().mockResolvedValue({ createdAt: new Date(now.getTime() - 12 * 60 * 60 * 1_000) }),
        create: jest.fn(),
      },
    };
    const service = new StudyReviewReminderService(prisma as unknown as PrismaService);

    await expect(service.runNow(now)).resolves.toEqual({ sent: 0, skipped: 1 });
    expect(prisma.notification.create).not.toHaveBeenCalled();
  });
});
