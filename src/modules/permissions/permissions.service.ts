import {
  BadRequestException,
  ConflictException,
  ForbiddenException,
  Injectable,
  Logger,
  NotFoundException,
  Optional,
} from '@nestjs/common';
import { randomUUID } from 'crypto';
import { Prisma, UserStatus } from '@prisma/client';
import { PrismaService } from '../../database/prisma.service';
import { AuthenticatedUser } from '../../common/interfaces/authenticated-user.interface';
import {
  defaultPolicy,
  PermissionPolicy,
  PERMISSION_KEYS,
  resolvePermissions,
} from './permission-catalog';
import { AssignPermissionGroupsDto, SavePermissionGroupDto } from './permissions.dto';
import { EngagementService } from '../engagement/application/services/engagement.service';

const CONFIG_ID = '000000000000000000000001';
const NEW_DEFAULT_ROLE_PERMISSIONS: Record<string, string[]> = {
  ADMIN: ['notifications.read', 'notifications.send', 'notifications.broadcast',
    'course_offerings.read', 'course_offerings.create', 'course_offerings.update',
    'course_offerings.assign', 'course_offerings.enroll', 'course_offerings.lifecycle'],
  TEACHER: ['attendance.read', 'attendance.update', 'notifications.read', 'notifications.send',
    'course_offerings.read'],
  STUDENT: ['reference.read', 'attendance.read', 'notifications.read', 'course_offerings.read'],
  PARENT: ['attendance.read', 'notifications.read'],
};

@Injectable()
export class PermissionsService {
  private readonly logger = new Logger(PermissionsService.name);

  constructor(
    private readonly prisma: PrismaService,
    @Optional() private readonly engagementService?: EngagementService,
  ) {}

  async snapshot() {
    const record = await this.prisma.permissionConfiguration.findUnique({
      where: { id: CONFIG_ID },
    });
    const policy = record
      ? (structuredClone(record.policy) as unknown as PermissionPolicy)
      : defaultPolicy();
    // New feature permissions are added to matching default role groups without
    // overwriting custom groups or explicit per-user assignments.
    for (const group of policy.groups) {
      if (!group.defaultFor) continue;
      const additions = NEW_DEFAULT_ROLE_PERMISSIONS[group.defaultFor] ?? [];
      group.permissions = [...new Set([...group.permissions, ...additions])];
    }
    return {
      revision: record?.revision ?? 0,
      policy,
    };
  }

  async effective(user: { id: string; role: string }) {
    const { policy, revision } = await this.snapshot();
    return { ...resolvePermissions(policy, user), revision };
  }

  async users(search = '') {
    const users = await this.prisma.user.findMany({
      where: {
        deletedAt: null,
        ...(search.trim()
          ? {
              OR: [
                { fullName: { contains: search.trim(), mode: 'insensitive' } },
                { accountName: { contains: search.trim(), mode: 'insensitive' } },
              ],
            }
          : {}),
      },
      select: { id: true, fullName: true, accountName: true, role: true, status: true },
      orderBy: { fullName: 'asc' },
      take: 50,
    });
    const { policy } = await this.snapshot();
    return users.map((user) => ({
      ...user,
      ...resolvePermissions(policy, user),
      custom: policy.assignments[user.id] !== undefined,
    }));
  }

  async assertCanEditAccount(targetId: string) {
    if (!/^[a-f\d]{24}$/i.test(targetId))
      throw new BadRequestException('ID tài khoản không hợp lệ');
    const target = await this.prisma.user.findFirst({ where: { id: targetId, deletedAt: null } });
    if (!target) throw new NotFoundException('Không tìm thấy tài khoản');
    if ((await this.effective(target)).permissions.includes('authorization.manage')) {
      throw new ForbiddenException('Cần quyền quản lý phân quyền để sửa tài khoản quản lý quyền');
    }
  }

  async assertCanCreateRole(role: string, actor: AuthenticatedUser) {
    if (!actor.permissions?.includes('authorization.manage') &&
      (await this.effective({ id: 'new-account', role })).permissions.includes('authorization.manage')) {
      throw new ForbiddenException('Cần quyền quản lý phân quyền để tạo tài khoản có quyền quản lý quyền');
    }
  }

  async saveGroup(dto: SavePermissionGroupDto, actor: AuthenticatedUser) {
    return this.mutate(dto.revision, actor, `Lưu nhóm: ${dto.name.trim()}`, (policy) => {
      if (dto.permissions.some((key) => !PERMISSION_KEYS.has(key)))
        throw new BadRequestException('Quyền không tồn tại');
      const name = dto.name.trim();
      const category = dto.category.trim();
      if (name.length < 2 || !category)
        throw new BadRequestException('Tên nhóm và phân loại không hợp lệ');
      const existing = dto.id ? policy.groups.find((group) => group.id === dto.id) : undefined;
      if (dto.id && !existing) throw new NotFoundException('Không tìm thấy nhóm quyền');
      if (
        policy.groups.some(
          (group) => group.id !== dto.id && group.name.toLowerCase() === name.toLowerCase(),
        )
      )
        throw new ConflictException('Tên nhóm quyền đã tồn tại');
      if (!existing && policy.groups.length >= 200)
        throw new BadRequestException('Tối đa 200 nhóm quyền');
      const permissions = [...dto.permissions];
      // A write grant includes access to that feature; scopes never imply access by themselves.
      for (const key of dto.permissions) {
        const read = `${key.split('.')[0]}.read`;
        if (PERMISSION_KEYS.has(read) && !permissions.includes(read)) permissions.push(read);
      }
      const group = {
        id: existing?.id ?? randomUUID(),
        name,
        category,
        permissions,
        ...(existing?.defaultFor ? { defaultFor: existing.defaultFor } : {}),
      };
      policy.groups = existing
        ? policy.groups.map((item) => (item.id === group.id ? group : item))
        : [...policy.groups, group];
    });
  }

  async removeGroup(id: string, revision: number, actor: AuthenticatedUser) {
    return this.mutate(revision, actor, `Xóa nhóm: ${id}`, (policy) => {
      const group = policy.groups.find((item) => item.id === id);
      if (!group) throw new NotFoundException('Không tìm thấy nhóm quyền');
      if (group.defaultFor)
        throw new BadRequestException('Nhóm mặc định có thể sửa quyền nhưng không thể xóa');
      if (Object.values(policy.assignments).some((ids) => ids.includes(id)))
        throw new BadRequestException('Hãy gỡ nhóm khỏi các tài khoản trước khi xóa');
      policy.groups = policy.groups.filter((item) => item.id !== id);
    });
  }

  async assign(userId: string, dto: AssignPermissionGroupsDto, actor: AuthenticatedUser) {
    const user = await this.prisma.user.findFirst({ where: { id: userId, deletedAt: null } });
    if (!user) throw new NotFoundException('Không tìm thấy tài khoản');
    return this.mutate(dto.revision, actor, `Gán nhóm cho: ${user.accountName}`, (policy) => {
      if (dto.groupIds?.some((id) => !policy.groups.some((group) => group.id === id)))
        throw new BadRequestException('Nhóm quyền không tồn tại');
      if (dto.groupIds == null) delete policy.assignments[userId];
      else policy.assignments[userId] = dto.groupIds;
    });
  }

  private async mutate(
    revision: number,
    actor: AuthenticatedUser,
    action: string,
    change: (policy: PermissionPolicy) => void,
  ) {
    const snapshot = await this.snapshot();
    if (snapshot.revision !== revision)
      throw new ConflictException('Cấu hình đã thay đổi. Hãy tải lại trước khi lưu.');
    if (!resolvePermissions(snapshot.policy, actor).permissions.includes('authorization.manage'))
      throw new ForbiddenException('Bạn không còn quyền quản lý phân quyền');
    const previousPolicy = structuredClone(snapshot.policy);
    change(snapshot.policy);
    // Every mutation retains at least the current active manager, including concurrent edits (CAS).
    if (!resolvePermissions(snapshot.policy, actor).permissions.includes('authorization.manage'))
      throw new BadRequestException(
        'Không thể tự gỡ quyền quản lý phân quyền của phiên đang thao tác',
      );
    snapshot.policy.history = [
      ...snapshot.policy.history,
      { at: new Date().toISOString(), actorId: actor.id, actorName: actor.accountName, action },
    ].slice(-100);
    const data = {
      policy: snapshot.policy as unknown as Prisma.InputJsonValue,
      revision: revision + 1,
    };
    if (revision === 0) {
      try {
        await this.prisma.permissionConfiguration.create({ data: { id: CONFIG_ID, ...data } });
      } catch (error) {
        if (error instanceof Prisma.PrismaClientKnownRequestError && error.code === 'P2002')
          throw new ConflictException('Cấu hình đã thay đổi. Hãy tải lại trước khi lưu.');
        throw error;
      }
    } else {
      const result = await this.prisma.permissionConfiguration.updateMany({
        where: { id: CONFIG_ID, revision },
        data,
      });
      if (result.count !== 1)
        throw new ConflictException('Cấu hình đã thay đổi. Hãy tải lại trước khi lưu.');
    }
    let automaticNotification = { recipientCount: 0, delivered: true };
    try {
      automaticNotification = await this.notifyAffectedUsers(
        previousPolicy,
        snapshot.policy,
        actor,
      );
    } catch (error) {
      automaticNotification = { recipientCount: 0, delivered: false };
      this.logger.warn(
        `Permission change saved but automatic notification failed: ${error instanceof Error ? error.message : 'unknown error'}`,
      );
    }
    return {
      revision: revision + 1,
      policy: snapshot.policy,
      automaticNotification,
    };
  }

  private async notifyAffectedUsers(
    previousPolicy: PermissionPolicy,
    nextPolicy: PermissionPolicy,
    actor: AuthenticatedUser,
  ): Promise<{ recipientCount: number; delivered: boolean }> {
    if (!this.engagementService) {
      return { recipientCount: 0, delivered: true };
    }
    const users = await this.prisma.user.findMany({
      where: {
        status: UserStatus.ACTIVE,
        deletedAt: null,
        id: { not: actor.id },
      },
      select: { id: true, role: true },
    });
    const recipientIds = users
      .filter((user) => {
        const previous = resolvePermissions(previousPolicy, user).permissions;
        const next = resolvePermissions(nextPolicy, user).permissions;
        if (previous.length !== next.length) return true;
        const previousSet = new Set(previous);
        return next.some((permission) => !previousSet.has(permission));
      })
      .map((user) => user.id);

    if (!recipientIds.length) {
      return { recipientCount: 0, delivered: true };
    }
    const notification =
      await this.engagementService.sendAutomaticSystemNotification(
        recipientIds,
        'Tính năng tài khoản đã được cập nhật',
        'Quản trị viên vừa thay đổi các tính năng bạn được phép sử dụng. Thay đổi đã có hiệu lực; vui lòng tải lại ứng dụng để cập nhật giao diện.',
        actor,
      );
    return { recipientCount: notification.recipientCount, delivered: true };
  }
}
