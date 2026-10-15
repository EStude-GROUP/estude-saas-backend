import {
  LearningSupportAuthorRole,
  LearningSupportStatus,
} from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { LearningSupportRequestService } from './learning-support-request.service';

describe('LearningSupportRequestService', () => {
  it('creates a support thread, keeps the legacy note and notifies the teacher', async () => {
    const now = new Date('2026-09-30T08:00:00.000Z');
    const plan = {
      id: 'plan',
      studentId: 'student',
      teacherId: 'teacher',
      classId: 'class',
      subjectId: 'subject',
      examId: 'exam',
      title: 'Ôn chương I',
      status: 'ASSIGNED',
    };
    const task = {
      id: 'task',
      planId: 'plan',
      title: 'Đọc tài liệu',
      order: 1,
      kind: 'MATERIAL',
      status: 'ASSIGNED',
    };
    const request = {
      id: 'request',
      planId: 'plan',
      taskId: 'task',
      studentId: 'student',
      teacherId: 'teacher',
      status: LearningSupportStatus.OPEN,
      teacherReadAt: null,
      studentReadAt: now,
      resolvedAt: null,
      createdAt: now,
      updatedAt: now,
    };
    const message = {
      id: 'message',
      requestId: 'request',
      authorId: 'student',
      authorRole: LearningSupportAuthorRole.STUDENT,
      content: 'Em chưa hiểu phần này',
      createdAt: now,
    };
    const db = {
      learningSupportRequest: {
        create: jest.fn().mockResolvedValue(request),
        update: jest.fn(),
      },
      learningSupportMessage: { create: jest.fn().mockResolvedValue(message) },
      taskProgress: { update: jest.fn() },
      notification: { create: jest.fn().mockResolvedValue({ id: 'notification' }) },
      notificationRecipient: { create: jest.fn() },
    };
    const prisma = {
      learningPlan: { findUnique: jest.fn().mockResolvedValue(plan) },
      classStudentEnrollment: { findFirst: jest.fn().mockResolvedValue({ id: 'enrollment' }) },
      learningTask: { findUnique: jest.fn().mockResolvedValue(task) },
      taskProgress: {
        findUnique: jest.fn().mockResolvedValue({ taskId: 'task', studentId: 'student' }),
      },
      user: {
        findUnique: jest.fn().mockResolvedValue({ fullName: 'Nguyễn An', accountName: 'HS01' }),
        findMany: jest.fn().mockResolvedValue([
          { id: 'student', fullName: 'Nguyễn An', accountName: 'HS01' },
          { id: 'teacher', fullName: 'Cô Bình', accountName: 'GV01' },
        ]),
      },
      learningSupportRequest: { findUnique: jest.fn().mockResolvedValue(null) },
      learningSupportMessage: { findMany: jest.fn().mockResolvedValue([message]) },
      $transaction: jest.fn((callback: (client: typeof db) => unknown) => callback(db)),
    };
    const service = new LearningSupportRequestService(
      prisma as unknown as PrismaService,
    );

    const result = await service.sendFromStudent(
      'plan',
      'task',
      'student',
      '  Em chưa hiểu phần này  ',
    );

    expect(result.messages).toHaveLength(1);
    expect(result.unreadForTeacher).toBe(true);
    expect(db.taskProgress.update).toHaveBeenCalledWith({
      where: { taskId: 'task' },
      data: { difficultyNote: 'Em chưa hiểu phần này' },
    });
    expect(db.notificationRecipient.create).toHaveBeenCalledWith({
      data: { notificationId: 'notification', userId: 'teacher' },
    });
  });

  it('returns the teacher unread badge count', async () => {
    const prisma = {
      learningSupportRequest: { count: jest.fn().mockResolvedValue(3) },
    };
    const service = new LearningSupportRequestService(
      prisma as unknown as PrismaService,
    );

    await expect(service.unreadCount('teacher')).resolves.toEqual({ count: 3 });
    expect(prisma.learningSupportRequest.count).toHaveBeenCalledWith({
      where: { teacherId: 'teacher', teacherReadAt: null },
    });
  });
});
