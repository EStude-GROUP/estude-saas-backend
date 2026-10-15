import { Injectable } from '@nestjs/common';
import {
  ParentStudentLinkAuditAction,
  ParentStudentLinkStatus,
  Prisma,
  User as PrismaUser,
} from '@prisma/client';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { UserRecord } from '../../../../common/interfaces/user-record.interface';
import { normalizeSearchKeyword } from '../../../../common/utils/search-keyword.util';
import { PrismaService } from '../../../../database/prisma.service';
import {
  CreateManagedUserInput,
  CreateParentStudentLinksInput,
  CreateParentStudentLinksResult,
  DefaultPasswordSettingsRecord,
  ParentLinkSettingsRecord,
  ParentStudentLinkListCriteria,
  ParentStudentLinkListResult,
  UpdateDefaultPasswordSettingsInput,
  UpdateManagedUserInput,
  UserAuditActorInput,
  UserListCriteria,
  UserListResult,
  UsersRepository,
} from '../../domain/repositories/users.repository';

@Injectable()
export class PrismaUsersRepository extends UsersRepository {
  constructor(private readonly prisma: PrismaService) {
    super();
  }

  async create(input: CreateManagedUserInput): Promise<UserRecord> {
    const user = await this.prisma.user.create({
      data: {
        ...input,
        keyword: normalizeSearchKeyword(input.fullName, input.accountName),
        role: input.role,
        status: input.status,
        mustChangePassword: input.role === UserRole.STUDENT,
        avatarUrl: null,
        lastLoginAt: null,
        deletedAt: null,
      },
    });
    return this.mapUser(user);
  }

  async findById(id: string): Promise<UserRecord | null> {
    const user = await this.prisma.user.findFirst({
      where: { id, ...this.notDeletedFilter() },
    });
    return user ? (await this.mapUsersWithAuditActors([user]))[0] : null;
  }

  async findByAccountName(accountName: string): Promise<UserRecord | null> {
    const user = await this.prisma.user.findUnique({ where: { accountName } });
    return user ? this.mapUser(user) : null;
  }

  async findByAccountNames(accountNames: string[]): Promise<UserRecord[]> {
    if (accountNames.length === 0) return [];
    const users = await this.prisma.user.findMany({
      where: { accountName: { in: accountNames } },
    });
    return users.map((user) => this.mapUser(user));
  }

  async findPage(criteria: UserListCriteria): Promise<UserListResult> {
    const where = this.buildListFilter(criteria);
    const [items, total] = await this.prisma.$transaction([
      this.prisma.user.findMany({
        where,
        orderBy: { createdAt: 'desc' },
        skip: (criteria.page - 1) * criteria.limit,
        take: criteria.limit,
      }),
      this.prisma.user.count({ where }),
    ]);
    const usersWithAuditActors = await this.mapUsersWithAuditActors(items);
    return {
      items: await this.attachAssignedClasses(usersWithAuditActors),
      total,
    };
  }

  async findForExport(criteria: UserListCriteria): Promise<UserRecord[]> {
    const users = await this.prisma.user.findMany({
      where: this.buildListFilter(criteria),
      orderBy: { createdAt: 'desc' },
      take: 10_000,
    });
    return users.map((user) => this.mapUser(user));
  }

  async findDefaultPasswordSettings(): Promise<DefaultPasswordSettingsRecord | null> {
    const settings = await this.prisma.systemAccountSettings.findUnique({
      where: { key: 'default' },
    });
    return settings
      ? {
          teacherDefaultPasswordHash: settings.teacherDefaultPasswordHash,
          studentDefaultPasswordHash: settings.studentDefaultPasswordHash,
          parentDefaultPasswordHash: settings.parentDefaultPasswordHash,
          updatedAt: settings.updatedAt,
        }
      : null;
  }

  async upsertDefaultPasswordSettings(
    input: UpdateDefaultPasswordSettingsInput,
  ): Promise<DefaultPasswordSettingsRecord> {
    const settings = await this.prisma.systemAccountSettings.upsert({
      where: { key: 'default' },
      create: { key: 'default', ...input },
      update: input,
    });
    return {
      teacherDefaultPasswordHash: settings.teacherDefaultPasswordHash,
      studentDefaultPasswordHash: settings.studentDefaultPasswordHash,
      parentDefaultPasswordHash: settings.parentDefaultPasswordHash,
      updatedAt: settings.updatedAt,
    };
  }

  async update(id: string, input: UpdateManagedUserInput): Promise<UserRecord> {
    const searchableFieldsChanged = input.fullName !== undefined || input.accountName !== undefined;
    const current = searchableFieldsChanged
      ? await this.prisma.user.findUnique({
          where: { id },
          select: { fullName: true, accountName: true },
        })
      : null;
    const user = await this.prisma.user.update({
      where: { id },
      data: {
        ...input,
        ...(current
          ? {
              keyword: normalizeSearchKeyword(
                input.fullName ?? current.fullName,
                input.accountName ?? current.accountName,
              ),
            }
          : {}),
      },
    });
    if (searchableFieldsChanged) await this.refreshAssignmentKeywords(user.id);
    return this.mapUser(user);
  }

  async updateStatusAndRevokeSessions(
    id: string,
    status: UserStatus,
    changedAt: Date,
    actor: UserAuditActorInput,
  ): Promise<UserRecord> {
    return this.prisma.$transaction(async (transaction) => {
      const user = await transaction.user.update({
        where: { id },
        data: { status, ...actor },
      });
      if (status !== UserStatus.ACTIVE) {
        await transaction.refreshSession.updateMany({
          where: {
            userId: id,
            OR: [{ revokedAt: null }, { revokedAt: { isSet: false } }],
          },
          data: { revokedAt: changedAt },
        });
      }
      return this.mapUser(user);
    });
  }

  async updateRole(id: string, role: UserRole, actor: UserAuditActorInput): Promise<UserRecord> {
    const user = await this.prisma.user.update({
      where: { id },
      data: { role, ...actor },
    });
    return this.mapUser(user);
  }

  async findChildrenByParentId(parentId: string): Promise<UserRecord[]> {
    const students = await this.prisma.user.findMany({
      where: {
        role: UserRole.STUDENT,
        studentParentLinks: {
          some: {
            parentId,
            status: ParentStudentLinkStatus.ACTIVE,
          },
        },
        ...this.notDeletedFilter(),
      },
      orderBy: { fullName: 'asc' },
    });
    return this.attachAssignedClasses(students.map((student) => this.mapUser(student)));
  }

  async findParentStudentLinks(
    criteria: ParentStudentLinkListCriteria,
  ): Promise<ParentStudentLinkListResult> {
    const userFilter = {
      ...this.notDeletedFilter(),
      ...(criteria.search
        ? { keyword: { contains: normalizeSearchKeyword(criteria.search) } }
        : {}),
    };
    const baseWhere: Prisma.ParentStudentLinkWhereInput = criteria.search
      ? { OR: [{ parent: userFilter }, { student: userFilter }] }
      : { parent: { ...this.notDeletedFilter() }, student: { ...this.notDeletedFilter() } };
    const where: Prisma.ParentStudentLinkWhereInput = {
      ...baseWhere,
      ...(criteria.status === 'PENDING' ? { AND: [{ OR: [{ status: 'PENDING' }, { status: null }, { status: { isSet: false } }] }] } : criteria.status ? { status: criteria.status } : {}),
      ...(criteria.classId ? { student: { classStudentEnrollments: { some: { classId: criteria.classId, isActive: true } } } } : {}),
      ...(criteria.createdFrom || criteria.createdTo ? { createdAt: { ...(criteria.createdFrom ? { gte: new Date(`${criteria.createdFrom}T00:00:00.000Z`) } : {}), ...(criteria.createdTo ? { lte: new Date(`${criteria.createdTo}T23:59:59.999Z`) } : {}) } } : {}),
    };
    const [links, total] = await this.prisma.$transaction([
      this.prisma.parentStudentLink.findMany({
        where,
        include: { parent: true, student: true },
        orderBy: { createdAt: 'desc' },
        skip: (criteria.page - 1) * criteria.limit,
        take: criteria.limit,
      }),
      this.prisma.parentStudentLink.count({ where }),
    ]);
    const users = await this.attachAssignedClasses(
      links.flatMap((link) => [this.mapUser(link.parent), this.mapUser(link.student)]),
    );
    const usersById = new Map(users.map((user) => [user.id, user]));
    return {
      items: links.map((link) => ({
        id: link.id,
        parent: usersById.get(link.parentId)!,
        student: usersById.get(link.studentId)!,
        status: link.status ?? ParentStudentLinkStatus.PENDING,
        relationshipType: link.relationshipType ?? 'GUARDIAN',
        note: link.note,
        approvedAt: link.approvedAt,
        revokedAt: link.revokedAt,
        createdAt: link.createdAt,
      })),
      total,
    };
  }

  async findParentLinkSettings(): Promise<ParentLinkSettingsRecord | null> {
    const settings = await this.prisma.systemParentLinkSettings.findUnique({
      where: { key: 'default' },
    });
    return settings
      ? { requireApproval: settings.requireApproval, updatedAt: settings.updatedAt }
      : null;
  }

  async upsertParentLinkSettings(
    requireApproval: boolean,
    updatedById: string,
  ): Promise<ParentLinkSettingsRecord> {
    const settings = await this.prisma.systemParentLinkSettings.upsert({
      where: { key: 'default' },
      create: { key: 'default', requireApproval, updatedById },
      update: { requireApproval, updatedById },
    });
    return { requireApproval: settings.requireApproval, updatedAt: settings.updatedAt };
  }

  async createParentStudentLinks(
    input: CreateParentStudentLinksInput,
  ): Promise<CreateParentStudentLinksResult> {
    return this.prisma.$transaction(async (transaction) => {
      const createdStudentIds: string[] = [];
      const duplicateStudentIds: string[] = [];
      for (const studentId of input.studentIds) {
        const current = await transaction.parentStudentLink.findUnique({
          where: { parentId_studentId: { parentId: input.parentId, studentId } },
        });
        const currentStatus = current?.status ?? ParentStudentLinkStatus.PENDING;
        if (current && (currentStatus === ParentStudentLinkStatus.ACTIVE || currentStatus === ParentStudentLinkStatus.PENDING)) {
          duplicateStudentIds.push(studentId);
          continue;
        }

        const isReactivation = Boolean(current);
        const link = current
          ? await transaction.parentStudentLink.update({
              where: { id: current.id },
              data: {
                status: input.status,
                relationshipType: input.relationshipType,
                note: input.note,
                createdById: input.actorId,
                approvedById: input.status === 'ACTIVE' ? input.actorId : null,
                approvedAt: input.status === 'ACTIVE' ? new Date() : null,
                revokedById: null,
                revokedAt: null,
                rejectedById: null,
                rejectedAt: null,
              },
            })
          : await transaction.parentStudentLink.create({
              data: {
                parentId: input.parentId,
                studentId,
                status: input.status,
                relationshipType: input.relationshipType,
                note: input.note,
                createdById: input.actorId,
                approvedById: input.status === 'ACTIVE' ? input.actorId : null,
                approvedAt: input.status === 'ACTIVE' ? new Date() : null,
              },
            });
        await transaction.parentStudentLinkAudit.create({
          data: {
            linkId: link.id,
            parentId: input.parentId,
            studentId,
            actorId: input.actorId,
            note: input.note,
            action: isReactivation
              ? ParentStudentLinkAuditAction.REACTIVATED
              : input.status === 'PENDING'
                ? ParentStudentLinkAuditAction.REQUESTED
                : ParentStudentLinkAuditAction.CREATED,
          },
        });
        createdStudentIds.push(studentId);
      }
      return { createdStudentIds, duplicateStudentIds };
    });
  }

  async updateParentStudentLinkStatus(
    parentId: string,
    studentId: string,
    status: 'ACTIVE' | 'REJECTED' | 'REVOKED',
    actorId: string,
    note?: string,
  ): Promise<boolean> {
    return this.prisma.$transaction(async (transaction) => {
      const current = await transaction.parentStudentLink.findUnique({
        where: { parentId_studentId: { parentId, studentId } },
      });
      if (!current) return false;
      const currentStatus = current.status ?? ParentStudentLinkStatus.PENDING;
      const canChange = status === 'REVOKED'
        ? currentStatus === ParentStudentLinkStatus.ACTIVE || currentStatus === ParentStudentLinkStatus.PENDING
        : currentStatus === ParentStudentLinkStatus.PENDING;
      if (!canChange) return false;
      const now = new Date();
      await transaction.parentStudentLink.update({
        where: { id: current.id },
        data: {
          status,
          note: note ?? current.note,
          ...(status === 'ACTIVE' ? { approvedById: actorId, approvedAt: now } : {}),
          ...(status === 'REJECTED' ? { rejectedById: actorId, rejectedAt: now } : {}),
          ...(status === 'REVOKED' ? { revokedById: actorId, revokedAt: now } : {}),
        },
      });
      await transaction.parentStudentLinkAudit.create({
        data: {
          linkId: current.id,
          parentId,
          studentId,
          actorId,
          note,
          action: status === 'ACTIVE'
            ? ParentStudentLinkAuditAction.APPROVED
            : status === 'REJECTED'
              ? ParentStudentLinkAuditAction.REJECTED
              : ParentStudentLinkAuditAction.REVOKED,
        },
      });
      return true;
    });
  }

  async updateParentStudentLinkMetadata(
    parentId: string,
    studentId: string,
    relationshipType: 'FATHER' | 'MOTHER' | 'GUARDIAN' | 'OTHER',
    note: string | undefined,
    actorId: string,
  ): Promise<boolean> {
    return this.prisma.$transaction(async (transaction) => {
      const current = await transaction.parentStudentLink.findUnique({ where: { parentId_studentId: { parentId, studentId } } });
      if (!current) return false;
      await transaction.parentStudentLink.update({ where: { id: current.id }, data: { relationshipType, note: note ?? null } });
      await transaction.parentStudentLinkAudit.create({ data: { linkId: current.id, parentId, studentId, actorId, note, action: ParentStudentLinkAuditAction.UPDATED_METADATA } });
      return true;
    });
  }

  private mapUser(
    user: PrismaUser,
    actor?: { fullName: string; avatarUrl: string | null },
  ): UserRecord {
    return {
      ...user,
      role: user.role as UserRole,
      status: user.status as UserStatus,
      updatedByFullName: actor?.fullName ?? null,
      updatedByAvatarUrl: actor?.avatarUrl ?? null,
    };
  }

  private async mapUsersWithAuditActors(users: PrismaUser[]): Promise<UserRecord[]> {
    const actorIds = [
      ...new Set(users.map((user) => user.updatedById).filter((id): id is string => Boolean(id))),
    ];
    if (actorIds.length === 0) return users.map((user) => this.mapUser(user));

    const actors = await this.prisma.user.findMany({
      where: { id: { in: actorIds } },
      select: { id: true, fullName: true, avatarUrl: true },
    });
    const actorsById = new Map(actors.map((actor) => [actor.id, actor]));
    return users.map((user) =>
      this.mapUser(user, user.updatedById ? actorsById.get(user.updatedById) : undefined),
    );
  }

  private async attachAssignedClasses(users: UserRecord[]): Promise<UserRecord[]> {
    const teacherIds = users
      .filter((user) => user.role === UserRole.TEACHER)
      .map((user) => user.id);
    const studentIds = users
      .filter((user) => user.role === UserRole.STUDENT)
      .map((user) => user.id);
    const notDeleted = { OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }] };

    const [teacherAssignments, studentEnrollments] = await Promise.all([
      teacherIds.length > 0
        ? this.prisma.subjectTeacherAssignment.findMany({
            where: {
              teacherId: { in: teacherIds },
              isActive: true,
              ...notDeleted,
            },
            select: { teacherId: true, classId: true },
          })
        : [],
      studentIds.length > 0
        ? this.prisma.classStudentEnrollment.findMany({
            where: {
              studentId: { in: studentIds },
              isActive: true,
              ...notDeleted,
            },
            select: { studentId: true, classId: true, joinedAt: true },
            orderBy: { joinedAt: 'desc' },
          })
        : [],
    ]);

    const classIds = [
      ...new Set([
        ...teacherAssignments.map((assignment) => assignment.classId),
        ...studentEnrollments.map((enrollment) => enrollment.classId),
      ]),
    ];
    const schoolClasses = classIds.length > 0
      ? await this.prisma.schoolClass.findMany({
          where: {
            id: { in: classIds },
            isActive: true,
            ...notDeleted,
          },
          select: { id: true, code: true, name: true },
        })
      : [];
    const classesById = new Map(schoolClasses.map((schoolClass) => [schoolClass.id, schoolClass]));
    const teacherClassIds = new Map<string, Set<string>>();
    const studentClassIds = new Map<string, string>();

    for (const assignment of teacherAssignments) {
      const assignedClassIds = teacherClassIds.get(assignment.teacherId) ?? new Set<string>();
      assignedClassIds.add(assignment.classId);
      teacherClassIds.set(assignment.teacherId, assignedClassIds);
    }
    for (const enrollment of studentEnrollments) {
      if (!studentClassIds.has(enrollment.studentId)) {
        studentClassIds.set(enrollment.studentId, enrollment.classId);
      }
    }

    return users.map((user) => {
      if (user.role === UserRole.TEACHER) {
        const assignedClasses = [...(teacherClassIds.get(user.id) ?? [])]
          .map((classId) => classesById.get(classId))
          .filter((schoolClass): schoolClass is NonNullable<typeof schoolClass> => Boolean(schoolClass))
          .sort((left, right) => left.code.localeCompare(right.code, 'vi'));
        return { ...user, assignedClasses, assignedClass: null };
      }
      if (user.role === UserRole.STUDENT) {
        const classId = studentClassIds.get(user.id);
        return {
          ...user,
          assignedClass: classId ? (classesById.get(classId) ?? null) : null,
          assignedClasses: [],
        };
      }
      return { ...user, assignedClass: null, assignedClasses: [] };
    });
  }

  private notDeletedFilter(): Prisma.UserWhereInput {
    return {
      OR: [{ deletedAt: null }, { deletedAt: { isSet: false } }],
    };
  }

  private async refreshAssignmentKeywords(teacherId: string): Promise<void> {
    const assignments = await this.prisma.subjectTeacherAssignment.findMany({
      where: { teacherId },
      select: { id: true, teacherId: true, subjectId: true, classId: true },
    });
    const [teachers, subjects, classes] = await Promise.all([
      this.prisma.user.findMany({
        where: { id: { in: [...new Set(assignments.map((item) => item.teacherId))] } },
        select: { id: true, fullName: true, accountName: true },
      }),
      this.prisma.subject.findMany({
        where: { id: { in: [...new Set(assignments.map((item) => item.subjectId))] } },
        select: { id: true, code: true, name: true, vietnameseName: true },
      }),
      this.prisma.schoolClass.findMany({
        where: { id: { in: [...new Set(assignments.map((item) => item.classId))] } },
        select: { id: true, code: true, name: true },
      }),
    ]);
    const teachersById = new Map(teachers.map((teacher) => [teacher.id, teacher]));
    const subjectsById = new Map(subjects.map((subject) => [subject.id, subject]));
    const classesById = new Map(classes.map((schoolClass) => [schoolClass.id, schoolClass]));
    await Promise.all(
      assignments.map((assignment) => {
        const teacher = teachersById.get(assignment.teacherId);
        const subject = subjectsById.get(assignment.subjectId);
        const schoolClass = classesById.get(assignment.classId);
        return this.prisma.subjectTeacherAssignment.update({
          where: { id: assignment.id },
          data: {
            keyword: normalizeSearchKeyword(
              teacher?.fullName,
              teacher?.accountName,
              subject?.code,
              subject?.name,
              schoolClass?.code,
              schoolClass?.name,
            ),
          },
        });
      }),
    );
  }

  private buildListFilter(criteria: UserListCriteria): Prisma.UserWhereInput {
    return {
      ...this.notDeletedFilter(),
      role: criteria.role,
      ...(criteria.excludeRole ? { role: { not: criteria.excludeRole } } : {}),
      status: criteria.status,
      ...(criteria.search
        ? {
            keyword: { contains: normalizeSearchKeyword(criteria.search) },
          }
        : {}),
      ...(criteria.createdFrom || criteria.createdTo
        ? {
            createdAt: {
              ...(criteria.createdFrom
                ? { gte: new Date(`${criteria.createdFrom}T00:00:00.000Z`) }
                : {}),
              ...(criteria.createdTo
                ? { lte: new Date(`${criteria.createdTo}T23:59:59.999Z`) }
                : {}),
            },
          }
        : {}),
    };
  }
}
