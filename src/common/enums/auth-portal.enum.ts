import { UserRole } from './user-role.enum';

export enum AuthPortal {
  ADMIN = 'admin',
  TEACHER = 'teacher',
  STUDENT = 'student',
  PARENT = 'parent',
}

export const AUTH_PORTAL_ROLES: Record<AuthPortal, UserRole> = {
  [AuthPortal.ADMIN]: UserRole.ADMIN,
  [AuthPortal.TEACHER]: UserRole.TEACHER,
  [AuthPortal.STUDENT]: UserRole.STUDENT,
  [AuthPortal.PARENT]: UserRole.PARENT,
};
