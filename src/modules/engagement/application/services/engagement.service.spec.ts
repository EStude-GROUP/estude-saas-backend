/* eslint-disable @typescript-eslint/no-unsafe-assignment */
import { NotificationKind } from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { EngagementService } from './engagement.service';

describe('EngagementService', () => {
  it('resolves parents from the linked students before sending a class notification', async () => {
    const create = jest.fn().mockResolvedValue({ id: 'notification-1', kind: NotificationKind.CLASS_PARENTS });
    const createMany = jest.fn().mockResolvedValue({ count: 1 });
    const prisma = {
      subjectTeacherAssignment: { findFirst: jest.fn().mockResolvedValue({ id: 'assignment-1' }) },
      classStudentEnrollment: { findMany: jest.fn().mockResolvedValue([{ studentId: 'student-1' }]) },
      parentStudentLink: { findMany: jest.fn().mockResolvedValue([{ parentId: 'parent-1' }]) },
      user: { findUnique: jest.fn().mockResolvedValue({ fullName: 'Giáo viên A' }) },
      notification: { create },
      notificationRecipient: { createMany },
    } as unknown as PrismaService;
    const service = new EngagementService(prisma);

    await service.sendClassNotification(
      {
        classId: '507f191e810c19729de860ea',
        subjectId: '507f191e810c19729de860eb',
        audience: 'PARENTS' as never,
        title: 'Nhắc lịch',
        message: 'Kiểm tra vào thứ Hai.',
      },
      { id: 'teacher-1', sessionId: 'session-1', accountName: 'gv01', role: UserRole.TEACHER, status: UserStatus.ACTIVE },
    );

    expect(create).toHaveBeenCalledWith(expect.objectContaining({ data: expect.objectContaining({ kind: NotificationKind.CLASS_PARENTS }) }));
    expect(createMany).toHaveBeenCalledWith({ data: [{ notificationId: 'notification-1', userId: 'parent-1' }] });
  });

  it('automatically notifies enrolled students and their parents about a teacher change', async () => {
    const create = jest
      .fn()
      .mockResolvedValueOnce({ id: 'student-notification', recipientCount: 0 })
      .mockResolvedValueOnce({ id: 'parent-notification', recipientCount: 0 });
    const createMany = jest.fn().mockResolvedValue({ count: 1 });
    const prisma = {
      subjectTeacherAssignment: {
        findFirst: jest.fn().mockResolvedValue({ id: 'assignment-1' }),
      },
      classStudentEnrollment: {
        findMany: jest
          .fn()
          .mockResolvedValue([{ studentId: 'student-1' }, { studentId: 'student-2' }]),
      },
      parentStudentLink: {
        findMany: jest.fn().mockResolvedValue([
          { parentId: 'parent-1' },
          { parentId: 'parent-1' },
        ]),
      },
      user: {
        findUnique: jest.fn().mockResolvedValue({
          accountName: 'gv01',
          fullName: 'Giáo viên A',
        }),
      },
      notification: { create },
      notificationRecipient: { createMany },
    } as unknown as PrismaService;
    const service = new EngagementService(prisma);

    const result = await service.sendAutomaticClassNotification(
      'teacher-1',
      '507f191e810c19729de860ea',
      '507f191e810c19729de860eb',
      'Bài kiểm tra mới',
      'Bắt đầu vào thứ Hai.',
      {
        examId: '507f191e810c19729de860ec',
        studentActionUrl: '/student/exams/507f191e810c19729de860ec',
      },
    );

    expect(create).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({
        data: expect.objectContaining({
          kind: NotificationKind.CLASS_STUDENTS,
          examId: '507f191e810c19729de860ec',
          actionUrl: '/student/exams/507f191e810c19729de860ec',
        }),
      }),
    );
    expect(create).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        data: expect.objectContaining({
          kind: NotificationKind.CLASS_PARENTS,
          examId: '507f191e810c19729de860ec',
          actionUrl: undefined,
        }),
      }),
    );
    expect(createMany).toHaveBeenNthCalledWith(1, {
      data: [
        { notificationId: 'student-notification', userId: 'student-1' },
        { notificationId: 'student-notification', userId: 'student-2' },
      ],
    });
    expect(createMany).toHaveBeenNthCalledWith(2, {
      data: [{ notificationId: 'parent-notification', userId: 'parent-1' }],
    });
    expect(result.recipientCount).toBe(3);
  });
});
