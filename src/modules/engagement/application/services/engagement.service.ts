import {
  BadRequestException,
  ForbiddenException,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import {
  NotificationKind,
  Prisma,
  UserRole as PrismaUserRole,
  UserStatus,
} from '@prisma/client';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { PrismaService } from '../../../../database/prisma.service';
import { AuthenticatedUser } from '../../../../common/interfaces/authenticated-user.interface';
import { ASSIGNED_EXAM_WHERE } from '../../../assessment/domain/assigned-exam';
import {
  ClassNotificationAudience,
  SendClassNotificationDto,
  SendSystemNotificationDto,
} from '../dto/engagement.dto';

@Injectable()
export class EngagementService {
  constructor(private readonly prisma: PrismaService) {}

  async sendClassNotification(dto: SendClassNotificationDto, sender: AuthenticatedUser) {
    await this.requireTeachingAssignment(sender.id, dto.classId, dto.subjectId);
    const enrollmentRows = await this.prisma.classStudentEnrollment.findMany({
      where: {
        classId: dto.classId,
        isActive: true,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
      select: { studentId: true },
    });
    let recipientIds = enrollmentRows.map((item) => item.studentId);
    if (dto.audience === ClassNotificationAudience.PARENTS) {
      const links = await this.prisma.parentStudentLink.findMany({
        where: { studentId: { in: recipientIds }, status: 'ACTIVE' },
        select: { parentId: true },
      });
      recipientIds = links.map((item) => item.parentId);
    }
    return this.createNotification(
      sender,
      {
        kind:
          dto.audience === ClassNotificationAudience.STUDENTS
            ? NotificationKind.CLASS_STUDENTS
            : NotificationKind.CLASS_PARENTS,
        classId: dto.classId,
        subjectId: dto.subjectId,
        title: dto.title,
        message: dto.message,
      },
      recipientIds,
    );
  }

  async sendAutomaticClassNotification(
    teacherId: string,
    classId: string,
    subjectId: string,
    title: string,
    message: string,
    reference?: { examId?: string; studentActionUrl?: string },
  ) {
    await this.requireTeachingAssignment(teacherId, classId, subjectId);
    const [teacher, enrollmentRows] = await Promise.all([
      this.prisma.user.findUnique({
        where: { id: teacherId },
        select: { accountName: true },
      }),
      this.prisma.classStudentEnrollment.findMany({
        where: {
          classId,
          isActive: true,
          OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
        },
        select: { studentId: true },
      }),
    ]);
    if (!teacher) throw new NotFoundException('Không tìm thấy giáo viên');
    const sender = { id: teacherId, accountName: teacher.accountName };
    const studentIds = enrollmentRows.map((item) => item.studentId);
    if (!studentIds.length) return { recipientCount: 0 };

    const studentNotification = await this.createNotification(
      sender,
      {
        kind: NotificationKind.CLASS_STUDENTS,
        classId,
        subjectId,
        examId: reference?.examId,
        actionUrl: reference?.studentActionUrl,
        title,
        message,
      },
      studentIds,
    );
    const parentLinks = await this.prisma.parentStudentLink.findMany({
      where: { studentId: { in: studentIds }, status: 'ACTIVE' },
      select: { parentId: true },
    });
    const parentIds = [...new Set(parentLinks.map((item) => item.parentId))];
    if (!parentIds.length) return studentNotification;
    const parentNotification = await this.createNotification(
      sender,
      {
        kind: NotificationKind.CLASS_PARENTS,
        classId,
        subjectId,
        examId: reference?.examId,
        title,
        message,
      },
      parentIds,
    );
    return {
      recipientCount: studentNotification.recipientCount + parentNotification.recipientCount,
    };
  }

  async sendSystemNotification(dto: SendSystemNotificationDto, sender: AuthenticatedUser) {
    if (sender.role !== UserRole.ADMIN)
      throw new ForbiddenException('Chỉ quản trị viên có thể gửi thông báo toàn hệ thống');
    const users = await this.prisma.user.findMany({
      where: {
        status: UserStatus.ACTIVE,
        deletedAt: null,
        ...(dto.targetRole ? { role: dto.targetRole } : {}),
        id: { not: sender.id },
      },
      select: { id: true },
    });
    return this.createNotification(
      sender,
      {
        kind: NotificationKind.SYSTEM,
        targetRole: dto.targetRole,
        title: dto.title,
        message: dto.message,
      },
      users.map((user) => user.id),
    );
  }

  async sendAutomaticSystemNotification(
    recipientIds: string[],
    title: string,
    message: string,
    sender: AuthenticatedUser,
  ) {
    if (sender.role !== UserRole.ADMIN) {
      throw new ForbiddenException('Chỉ quản trị viên có thể phát thông báo tính năng tự động');
    }
    return this.createNotification(
      sender,
      { kind: NotificationKind.SYSTEM, title, message },
      recipientIds,
    );
  }

  async listMine(userId: string, limit = 50) {
    const rows = await this.prisma.notificationRecipient.findMany({
      where: { userId },
      include: { notification: true },
      orderBy: { createdAt: 'desc' },
      take: Math.min(limit, 100),
    });
    return rows.map((row) => ({ ...row.notification, recipientId: row.id, readAt: row.readAt }));
  }

  async markRead(notificationId: string, userId: string) {
    const result = await this.prisma.notificationRecipient.updateMany({
      where: { notificationId, userId },
      data: { readAt: new Date() },
    });
    if (!result.count) throw new NotFoundException('Không tìm thấy thông báo');
    return {};
  }

  async getParentOverview(parentId: string, selectedStudentId?: string) {
    const links = await this.prisma.parentStudentLink.findMany({
      where: {
        parentId,
        ...(selectedStudentId ? { studentId: selectedStudentId } : {}),
        status: 'ACTIVE',
        student: { role: 'STUDENT', OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] },
      },
      include: {
        student: {
          select: {
            id: true,
            fullName: true,
            accountName: true,
            avatarUrl: true,
            classStudentEnrollments: {
              where: { isActive: true, OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] },
              select: { classId: true },
            },
          },
        },
      },
    });
    if (selectedStudentId && !links.length)
      throw new ForbiddenException('Bạn không có liên kết đang hoạt động với học sinh này');
    const studentIds = links.map((link) => link.studentId);
    const classIds = [
      ...new Set(
        links.flatMap((link) => link.student.classStudentEnrollments.map((item) => item.classId)),
      ),
    ];
    const noStudent: Prisma.NotificationWhereInput = {
      OR: [{ studentId: null }, { studentId: { isSet: false } }],
    };
    const scopedNotifications: Prisma.NotificationWhereInput = selectedStudentId
      ? {
          OR: [
            { studentId: selectedStudentId },
            // Class-wide and school-wide notices apply to this child too. Legacy private
            // alerts without a student id must not leak between siblings in the same class.
            {
              AND: [
                noStudent,
                {
                  OR: [
                    { actionUrl: null },
                    { actionUrl: { isSet: false } },
                    {
                      AND: [
                        { actionUrl: { not: '/parent#learning-alerts' } },
                        { NOT: { actionUrl: { endsWith: '#learning-alerts' } } },
                      ],
                    },
                  ],
                },
                {
                  OR: [
                    { classId: { in: classIds } },
                    {
                      kind: NotificationKind.SYSTEM,
                      OR: [{ classId: null }, { classId: { isSet: false } }],
                    },
                  ],
                },
              ],
            },
          ],
        }
      : {};
    const [attendance, exams, notifications, learningAlertRows] = await Promise.all([
      this.prisma.attendanceRecord.findMany({
        where: { studentId: { in: studentIds },
          OR: [{ session: { is: { status: 'FINALIZED' } } },
            { sessionId: null }, { sessionId: { isSet: false } }],
        },
        orderBy: { sessionDate: 'desc' },
        take: 50,
      }),
      this.prisma.exam.findMany({
        where: {
          ...ASSIGNED_EXAM_WHERE,
          classId: { in: classIds },
          published: true,
          OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
        },
        orderBy: { createdAt: 'desc' },
      }),
      this.prisma.notificationRecipient.findMany({
        where: { userId: parentId, notification: scopedNotifications },
        include: { notification: true },
        orderBy: { createdAt: 'desc' },
        take: 25,
      }),
      this.prisma.notificationRecipient.findMany({
        where: {
          userId: parentId,
          notification: {
            AND: [scopedNotifications, { actionUrl: { endsWith: '#learning-alerts' } }],
          },
        },
        include: { notification: true },
        orderBy: { createdAt: 'desc' },
        take: 20,
      }),
    ]);
    const now = Date.now();
    const studentNameById = new Map(links.map((link) => [link.studentId, link.student.fullName]));
    const upcomingExams = exams
      .map((exam) => {
        const settings =
          exam.settings && typeof exam.settings === 'object' && !Array.isArray(exam.settings)
            ? (exam.settings as Record<string, unknown>)
            : {};
        const startsAt = typeof settings.startsAt === 'string' ? settings.startsAt : '';
        const endsAt = typeof settings.endsAt === 'string' ? settings.endsAt : '';
        return {
          id: exam.id,
          title: exam.title,
          subjectName: exam.subjectName,
          classId: exam.classId,
          className: exam.className,
          startsAt,
          endsAt,
        };
      })
      .filter((exam) => Date.parse(exam.endsAt) > now)
      .sort((left, right) => Date.parse(left.startsAt) - Date.parse(right.startsAt))
      .slice(0, 12);
    return {
      children: links.map((link) => link.student),
      attendance: attendance.map((record) => ({
        ...record,
        studentName: studentNameById.get(record.studentId) ?? '',
      })),
      upcomingExams,
      notifications: notifications.map((row) => ({
        ...row.notification,
        recipientId: row.id,
        readAt: row.readAt,
      })),
      learningAlerts: learningAlertRows.map((row) => ({
        ...row.notification,
        recipientId: row.id,
        readAt: row.readAt,
      })),
    };
  }

  private async requireTeachingAssignment(teacherId: string, classId: string, subjectId: string) {
    const assignment = await this.prisma.subjectTeacherAssignment.findFirst({
      where: {
        teacherId,
        classId,
        subjectId,
        isActive: true,
        OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
      },
      select: { id: true },
    });
    if (!assignment) throw new ForbiddenException('Bạn không được phân công môn học này trong lớp');
  }

  private async createNotification(
    sender: Pick<AuthenticatedUser, 'id' | 'accountName'>,
    payload: {
      kind: NotificationKind;
      classId?: string;
      subjectId?: string;
      examId?: string;
      actionUrl?: string;
      targetRole?: PrismaUserRole;
      title: string;
      message: string;
    },
    rawRecipientIds: string[],
  ) {
    const recipientIds = [...new Set(rawRecipientIds)].filter((id) => id !== sender.id);
    if (!recipientIds.length) throw new BadRequestException('Nhóm nhận chưa có người dùng phù hợp');
    const senderRecord = await this.prisma.user.findUnique({
      where: { id: sender.id },
      select: { fullName: true },
    });
    const notification = await this.prisma.notification.create({
      data: {
        senderId: sender.id,
        senderName: senderRecord?.fullName ?? sender.accountName,
        kind: payload.kind,
        classId: payload.classId,
        subjectId: payload.subjectId,
        examId: payload.examId,
        actionUrl: payload.actionUrl,
        targetRole: payload.targetRole,
        title: payload.title.trim(),
        message: payload.message.trim(),
      },
    });
    await this.prisma.notificationRecipient.createMany({
      data: recipientIds.map((userId) => ({ notificationId: notification.id, userId })),
    });
    return { ...notification, recipientCount: recipientIds.length };
  }
}
