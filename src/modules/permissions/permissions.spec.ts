import { BadRequestException, ConflictException, ForbiddenException } from '@nestjs/common';
import { ExecutionContext } from '@nestjs/common';
import { Reflector } from '@nestjs/core';
import { readFileSync, readdirSync } from 'fs';
import { join } from 'path';
import ts from 'typescript';
import { PrismaService } from '../../database/prisma.service';
import { UserRole } from '../../common/enums/user-role.enum';
import { UserStatus } from '../../common/enums/user-status.enum';
import { PermissionsGuard } from '../../common/guards/permissions.guard';
import {
  defaultPolicy,
  ENDPOINT_PERMISSIONS,
  PERMISSION_KEYS,
  resolvePermissions,
} from './permission-catalog';
import { PermissionsService } from './permissions.service';
import { EngagementService } from '../engagement/application/services/engagement.service';

const actor = {
  id: '507f1f77bcf86cd799439011',
  accountName: 'admin',
  role: UserRole.ADMIN,
  status: UserStatus.ACTIVE,
  sessionId: 'session',
};

describe('Dynamic permissions', () => {
  it('covers every business HTTP endpoint and references only declared permissions', () => {
    let endpoints = 0;
    const walk = (directory: string) => {
      for (const item of readdirSync(directory, { withFileTypes: true })) {
        const file = join(directory, item.name);
        if (item.isDirectory()) {
          walk(file);
          continue;
        }
        if (!file.endsWith('.controller.ts')) continue;
        const ast = ts.createSourceFile(
          file,
          readFileSync(file, 'utf8'),
          ts.ScriptTarget.Latest,
          true,
        );
        ast.forEachChild((node) => {
          if (!ts.isClassDeclaration(node) || !node.name || node.name.text === 'AuthController')
            return;
          for (const member of node.members) {
            if (!ts.isMethodDeclaration(member)) continue;
            const decorators = ts.getDecorators(member) ?? [];
            if (
              !decorators.some((decorator) =>
                /^@(Get|Post|Put|Patch|Delete)\(/.test(decorator.getText(ast)),
              )
            )
              continue;
            const required = ENDPOINT_PERMISSIONS[node.name.text]?.[member.name.getText(ast)];
            expect({
              controller: node.name.text,
              handler: member.name.getText(ast),
              covered: required !== undefined,
            }).toEqual(expect.objectContaining({ covered: true }));
            for (const key of required ?? []) expect(PERMISSION_KEYS.has(key)).toBe(true);
            endpoints++;
          }
        });
      }
    };
    walk(join(__dirname, '..'));
    expect(endpoints).toBeGreaterThan(80);
  });

  it('uses explicit groups instead of the role defaults, including an empty assignment', () => {
    const policy = defaultPolicy();
    expect(resolvePermissions(policy, actor).permissions).toContain('authorization.manage');
    policy.assignments[actor.id] = [];
    expect(resolvePermissions(policy, actor).permissions).toEqual([]);
    policy.assignments[actor.id] = ['default-teacher', 'default-parent'];
    const permissions = resolvePermissions(policy, actor).permissions;
    expect(permissions).toContain('questions.create');
    expect(permissions).toContain('children.read');
    expect(permissions).not.toContain('authorization.manage');
    const student = resolvePermissions(policy, {
      id: 'student',
      role: UserRole.STUDENT,
    }).permissions;
    expect(student).toContain('reference.read');
    expect(student).not.toContain('classes.read');
    expect(student).not.toContain('student_reports.view_all');
  });

  it('allows a Study Coach uploader to read the subject picker options', () => {
    expect(ENDPOINT_PERMISSIONS.AcademicDataController.subjects).toContain('study.create');
  });

  it('grants material-plan preparation and upgrade to teachers and practice reading to students', () => {
    const policy = defaultPolicy();
    const teacher = resolvePermissions(policy, { id: 'teacher', role: UserRole.TEACHER }).permissions;
    const student = resolvePermissions(policy, { id: 'student', role: UserRole.STUDENT }).permissions;
    for (const required of [
      ENDPOINT_PERMISSIONS.StudyAnalysisController.prepareMaterialPlan,
      ENDPOINT_PERMISSIONS.LearningPlansController.upgradeMaterial,
      ENDPOINT_PERMISSIONS.LearningPlansController.cohortProgress,
    ]) {
      expect(required.some((key) => teacher.includes(key))).toBe(true);
      expect(required.some((key) => student.includes(key))).toBe(false);
    }
    expect(ENDPOINT_PERMISSIONS.StudyAnalysisController.getPracticeSet.some((key) =>
      student.includes(key))).toBe(true);
  });

  it('protects support inbox endpoints with the permissions already used by each workspace', () => {
    const endpoints = ENDPOINT_PERMISSIONS.LearningPlansController;
    for (const handler of [
      'supportUnreadCount',
      'teacherSupportRequests',
      'teacherSupportRequest',
      'updateSupportStatus',
      'replySupportRequest',
    ]) {
      expect(endpoints[handler]).toEqual(['exams.submissions']);
    }
    expect(endpoints.mySupportRequests).toEqual(['study.read']);
    expect(endpoints.markMySupportRequestRead).toEqual(['study.read']);
  });

  function setup() {
    const findUnique = jest.fn().mockResolvedValue({ revision: 4, policy: defaultPolicy() });
    const updateMany = jest.fn().mockResolvedValue({ count: 1 });
    const prisma = {
      permissionConfiguration: { findUnique, updateMany },
      user: { findFirst: jest.fn().mockResolvedValue(actor) },
    } as unknown as PrismaService;
    return { service: new PermissionsService(prisma), findUnique, updateMany };
  }

  it('adds required reference access to a persisted legacy student default group', async () => {
    const policy = defaultPolicy();
    const studentGroup = policy.groups.find((group) => group.defaultFor === UserRole.STUDENT)!;
    studentGroup.permissions = studentGroup.permissions.filter(
      (permission) => permission !== 'reference.read',
    );
    const prisma = {
      permissionConfiguration: {
        findUnique: jest.fn().mockResolvedValue({ revision: 1, policy }),
      },
    } as unknown as PrismaService;
    const service = new PermissionsService(prisma);

    const effective = await service.effective({ id: 'legacy-student', role: UserRole.STUDENT });

    expect(effective.permissions).toContain('reference.read');
    expect(effective.permissions).toContain('study.read');
    expect(effective.permissions).toContain('study.create');
    expect(effective.permissions).toContain('study.submit');
  });

  it('rejects stale edits without writing', async () => {
    const { service, updateMany } = setup();
    await expect(
      service.saveGroup(
        { revision: 3, name: 'Học vụ', category: 'Nội bộ', permissions: ['classes.read'] },
        actor,
      ),
    ).rejects.toBeInstanceOf(ConflictException);
    expect(updateMany).not.toHaveBeenCalled();
  });

  it('rejects concurrent writes through revision compare-and-swap', async () => {
    const { service, updateMany } = setup();
    updateMany.mockResolvedValue({ count: 0 });
    await expect(
      service.saveGroup(
        { revision: 4, name: 'Học vụ', category: 'Nội bộ', permissions: ['classes.read'] },
        actor,
      ),
    ).rejects.toBeInstanceOf(ConflictException);
    expect(updateMany).toHaveBeenCalledWith(
      expect.objectContaining({ where: { id: '000000000000000000000001', revision: 4 } }),
    );
  });

  it('cannot remove the current manager through a group edit or assignment', async () => {
    const { service, updateMany } = setup();
    await expect(
      service.saveGroup(
        {
          revision: 4,
          id: 'default-admin',
          name: 'Admin',
          category: 'Nội bộ',
          permissions: ['accounts.read'],
        },
        actor,
      ),
    ).rejects.toBeInstanceOf(BadRequestException);
    await expect(
      service.assign(actor.id, { revision: 4, groupIds: [] }, actor),
    ).rejects.toBeInstanceOf(BadRequestException);
    expect(updateMany).not.toHaveBeenCalled();
  });

  it('does not accept invented permissions and records successful changes', async () => {
    const { service, updateMany } = setup();
    await expect(
      service.saveGroup(
        { revision: 4, name: 'Test', category: 'Nội bộ', permissions: ['*'] },
        actor,
      ),
    ).rejects.toBeInstanceOf(BadRequestException);
    const saved = await service.saveGroup(
      { revision: 4, name: 'Học vụ', category: 'Nội bộ', permissions: ['classes.update'] },
      actor,
    );
    expect(saved.policy.groups.at(-1)?.permissions).toEqual(['classes.update', 'classes.read']);
    expect(saved.policy.history.at(-1)?.actorId).toBe(actor.id);
    expect(updateMany).toHaveBeenCalledTimes(1);
  });

  it('automatically notifies only active accounts whose feature permissions changed', async () => {
    const policy = defaultPolicy();
    const studentGroup = policy.groups.find((group) => group.defaultFor === UserRole.STUDENT)!;
    const updateMany = jest.fn().mockResolvedValue({ count: 1 });
    const findMany = jest.fn().mockResolvedValue([
      { id: 'student-1', role: UserRole.STUDENT },
      { id: 'teacher-1', role: UserRole.TEACHER },
    ]);
    const prisma = {
      permissionConfiguration: {
        findUnique: jest.fn().mockResolvedValue({ revision: 4, policy }),
        updateMany,
      },
      user: { findMany },
    } as unknown as PrismaService;
    const sendAutomaticSystemNotification = jest
      .fn()
      .mockResolvedValue({ recipientCount: 1 });
    const engagement = {
      sendAutomaticSystemNotification,
    } as unknown as EngagementService;
    const service = new PermissionsService(prisma, engagement);

    const result = await service.saveGroup(
      {
        revision: 4,
        id: studentGroup.id,
        name: studentGroup.name,
        category: studentGroup.category,
        permissions: [...studentGroup.permissions, 'questions.read'],
      },
      actor,
    );

    expect(sendAutomaticSystemNotification).toHaveBeenCalledWith(
      ['student-1'],
      'Tính năng tài khoản đã được cập nhật',
      expect.stringContaining('Thay đổi đã có hiệu lực'),
      actor,
    );
    expect(result.automaticNotification).toEqual({ recipientCount: 1, delivered: true });
  });

  it('checks live grants and denies unlisted endpoints', async () => {
    const { service, findUnique } = setup();
    const guard = new PermissionsGuard(new Reflector(), service);
    class QuestionsController {
      create(this: void) {}
    }
    const request = { user: actor };
    const context = {
      getClass: () => QuestionsController,
      getHandler: () => QuestionsController.prototype.create,
      switchToHttp: () => ({ getRequest: () => request }),
    } as unknown as ExecutionContext;
    const policy = defaultPolicy();
    policy.assignments[actor.id] = ['default-teacher'];
    findUnique.mockResolvedValue({ revision: 5, policy });
    await expect(guard.canActivate(context)).resolves.toBe(true);
    policy.assignments[actor.id] = [];
    await expect(guard.canActivate(context)).rejects.toBeInstanceOf(ForbiddenException);
    class UnknownController {
      create() {}
    }
    const unknown = {
      ...context,
      getClass: () => UnknownController,
    } as unknown as ExecutionContext;
    await expect(guard.canActivate(unknown)).rejects.toBeInstanceOf(ForbiddenException);
  });
});
