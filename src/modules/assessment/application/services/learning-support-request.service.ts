import {
  BadRequestException,
  ForbiddenException,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import {
  LearningSupportAuthorRole,
  LearningSupportStatus,
  NotificationKind,
  Prisma,
  UserRole,
} from '@prisma/client';
import { PrismaService } from '../../../../database/prisma.service';

const active = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };

@Injectable()
export class LearningSupportRequestService {
  constructor(private readonly prisma: PrismaService) {}

  private async requireStudentPlan(planId: string, studentId: string) {
    const plan = await this.prisma.learningPlan.findUnique({ where: { id: planId } });
    if (!plan || plan.studentId !== studentId || plan.status === 'DRAFT')
      throw new NotFoundException('Không tìm thấy lộ trình đã giao');
    const enrollment = await this.prisma.classStudentEnrollment.findFirst({
      where: { classId: plan.classId, studentId, isActive: true, ...active },
      select: { id: true },
    });
    if (!enrollment) throw new ForbiddenException('Học sinh không còn thuộc lớp được giao');
    return plan;
  }

  private async requireTeacherRequest(requestId: string, teacherId: string) {
    const request = await this.prisma.learningSupportRequest.findUnique({
      where: { id: requestId },
    });
    if (!request || request.teacherId !== teacherId)
      throw new NotFoundException('Không tìm thấy yêu cầu hỗ trợ');
    return request;
  }

  private async serialize(
    request: Prisma.LearningSupportRequestGetPayload<object>,
    includeMessages = true,
  ) {
    const [plan, task, users, messages] = await Promise.all([
      this.prisma.learningPlan.findUnique({
        where: { id: request.planId },
        select: { id: true, title: true, classId: true, subjectId: true },
      }),
      this.prisma.learningTask.findUnique({
        where: { id: request.taskId },
        select: { id: true, title: true, order: true, kind: true },
      }),
      this.prisma.user.findMany({
        where: { id: { in: [request.studentId, request.teacherId] } },
        select: { id: true, fullName: true, accountName: true },
      }),
      this.prisma.learningSupportMessage.findMany({
        where: { requestId: request.id },
        orderBy: { createdAt: 'asc' },
      }),
    ]);
    const names = new Map(
      users.map((user) => [user.id, user.fullName || user.accountName]),
    );
    const visibleMessages = includeMessages ? messages : messages.slice(-1);
    return {
      ...request,
      planTitle: plan?.title ?? 'Lộ trình học',
      classId: plan?.classId ?? null,
      subjectId: plan?.subjectId ?? null,
      taskTitle: task?.title ?? 'Nhiệm vụ học tập',
      taskOrder: task?.order ?? null,
      taskKind: task?.kind ?? null,
      studentName: names.get(request.studentId) ?? request.studentId,
      teacherName: names.get(request.teacherId) ?? request.teacherId,
      unreadForTeacher: request.teacherReadAt === null,
      unreadForStudent: request.studentReadAt === null,
      messages: visibleMessages.map((message) => ({
        ...message,
        authorName: names.get(message.authorId) ?? message.authorId,
      })),
      latestMessage: visibleMessages.at(-1)
        ? {
            ...visibleMessages.at(-1),
            authorName:
              names.get(visibleMessages.at(-1)!.authorId) ??
              visibleMessages.at(-1)!.authorId,
          }
        : null,
    };
  }

  async sendFromStudent(
    planId: string,
    taskId: string,
    studentId: string,
    note: string,
  ) {
    const content = note.trim();
    if (!content) throw new BadRequestException('Cần mô tả khó khăn');
    const plan = await this.requireStudentPlan(planId, studentId);
    const [task, progress, student] = await Promise.all([
      this.prisma.learningTask.findUnique({ where: { id: taskId } }),
      this.prisma.taskProgress.findUnique({ where: { taskId } }),
      this.prisma.user.findUnique({
        where: { id: studentId },
        select: { fullName: true, accountName: true },
      }),
    ]);
    if (!task || task.planId !== planId || task.status !== 'ASSIGNED')
      throw new NotFoundException('Nhiệm vụ không còn hiệu lực');
    if (!progress || progress.studentId !== studentId)
      throw new ForbiddenException('Nhiệm vụ không thuộc học sinh');

    const existing = await this.prisma.learningSupportRequest.findUnique({
      where: { taskId },
    });
    const senderName = student?.fullName || student?.accountName || 'Học sinh';
    const request = await this.prisma.$transaction(async (db) => {
      const thread = existing
        ? await db.learningSupportRequest.update({
            where: { id: existing.id },
            data: {
              status: LearningSupportStatus.OPEN,
              teacherReadAt: null,
              studentReadAt: new Date(),
              resolvedAt: null,
            },
          })
        : await db.learningSupportRequest.create({
            data: {
              planId,
              taskId,
              studentId,
              teacherId: plan.teacherId,
              studentReadAt: new Date(),
            },
          });
      await db.learningSupportMessage.create({
        data: {
          requestId: thread.id,
          authorId: studentId,
          authorRole: LearningSupportAuthorRole.STUDENT,
          content,
        },
      });
      await db.taskProgress.update({
        where: { taskId },
        data: { difficultyNote: content },
      });
      const notification = await db.notification.create({
        data: {
          senderId: studentId,
          senderName,
          kind: NotificationKind.SYSTEM,
          classId: plan.classId,
          subjectId: plan.subjectId,
          examId: plan.examId,
          studentId,
          targetRole: UserRole.TEACHER,
          title: 'Học sinh cần hỗ trợ',
          message: `${senderName}: ${content}`,
          actionUrl: `/teacher/support-requests?request=${thread.id}`,
        },
      });
      await db.notificationRecipient.create({
        data: { notificationId: notification.id, userId: plan.teacherId },
      });
      return thread;
    });
    return this.serialize(request);
  }

  async listForTeacher(
    teacherId: string,
    status?: LearningSupportStatus,
  ) {
    const where: Prisma.LearningSupportRequestWhereInput = {
      teacherId,
      ...(status ? { status } : {}),
    };
    const [requests, unreadCount, openCount, inProgressCount, resolvedCount] =
      await Promise.all([
        this.prisma.learningSupportRequest.findMany({
          where,
          orderBy: { updatedAt: 'desc' },
          take: 200,
        }),
        this.prisma.learningSupportRequest.count({
          where: { teacherId, teacherReadAt: null },
        }),
        this.prisma.learningSupportRequest.count({
          where: { teacherId, status: LearningSupportStatus.OPEN },
        }),
        this.prisma.learningSupportRequest.count({
          where: { teacherId, status: LearningSupportStatus.IN_PROGRESS },
        }),
        this.prisma.learningSupportRequest.count({
          where: { teacherId, status: LearningSupportStatus.RESOLVED },
        }),
      ]);
    return {
      items: await Promise.all(
        requests.map((request) => this.serialize(request, false)),
      ),
      unreadCount,
      counts: {
        all: openCount + inProgressCount + resolvedCount,
        open: openCount,
        inProgress: inProgressCount,
        resolved: resolvedCount,
      },
    };
  }

  async unreadCount(teacherId: string) {
    return {
      count: await this.prisma.learningSupportRequest.count({
        where: { teacherId, teacherReadAt: null },
      }),
    };
  }

  async getForTeacher(requestId: string, teacherId: string) {
    const request = await this.requireTeacherRequest(requestId, teacherId);
    const read = request.teacherReadAt
      ? request
      : await this.prisma.learningSupportRequest.update({
          where: { id: request.id },
          data: { teacherReadAt: new Date() },
        });
    return this.serialize(read);
  }

  async updateStatus(
    requestId: string,
    teacherId: string,
    status: LearningSupportStatus,
  ) {
    const request = await this.requireTeacherRequest(requestId, teacherId);
    const updated = await this.prisma.learningSupportRequest.update({
      where: { id: request.id },
      data: {
        status,
        teacherReadAt: request.teacherReadAt ?? new Date(),
        resolvedAt: status === LearningSupportStatus.RESOLVED ? new Date() : null,
      },
    });
    return this.serialize(updated);
  }

  async reply(requestId: string, teacherId: string, value: string) {
    const content = value.trim();
    if (!content) throw new BadRequestException('Cần nhập nội dung phản hồi');
    const request = await this.requireTeacherRequest(requestId, teacherId);
    const teacher = await this.prisma.user.findUnique({
      where: { id: teacherId },
      select: { fullName: true, accountName: true },
    });
    const senderName = teacher?.fullName || teacher?.accountName || 'Giáo viên';
    const updated = await this.prisma.$transaction(async (db) => {
      await db.learningSupportMessage.create({
        data: {
          requestId,
          authorId: teacherId,
          authorRole: LearningSupportAuthorRole.TEACHER,
          content,
        },
      });
      const thread = await db.learningSupportRequest.update({
        where: { id: requestId },
        data: {
          status:
            request.status === LearningSupportStatus.OPEN
              ? LearningSupportStatus.IN_PROGRESS
              : request.status,
          teacherReadAt: new Date(),
          studentReadAt: null,
        },
      });
      const notification = await db.notification.create({
        data: {
          senderId: teacherId,
          senderName,
          kind: NotificationKind.SYSTEM,
          studentId: request.studentId,
          targetRole: UserRole.STUDENT,
          title: 'Giáo viên đã phản hồi yêu cầu hỗ trợ',
          message: `${senderName}: ${content}`,
          actionUrl: `/student/learning-plans/${request.planId}`,
        },
      });
      await db.notificationRecipient.create({
        data: { notificationId: notification.id, userId: request.studentId },
      });
      return thread;
    });
    return this.serialize(updated);
  }

  async listForStudent(planId: string, studentId: string) {
    await this.requireStudentPlan(planId, studentId);
    const requests = await this.prisma.learningSupportRequest.findMany({
      where: { planId, studentId },
      orderBy: { updatedAt: 'desc' },
    });
    return Promise.all(requests.map((request) => this.serialize(request)));
  }

  async markStudentRead(
    planId: string,
    requestId: string,
    studentId: string,
  ) {
    await this.requireStudentPlan(planId, studentId);
    const request = await this.prisma.learningSupportRequest.findUnique({
      where: { id: requestId },
    });
    if (!request || request.planId !== planId || request.studentId !== studentId)
      throw new NotFoundException('Không tìm thấy yêu cầu hỗ trợ');
    const updated = await this.prisma.learningSupportRequest.update({
      where: { id: requestId },
      data: { studentReadAt: new Date() },
    });
    return this.serialize(updated);
  }
}
