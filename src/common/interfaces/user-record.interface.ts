import { UserRole } from '../enums/user-role.enum';
import { UserStatus } from '../enums/user-status.enum';

export interface AssignedClassRecord {
  id: string;
  code: string;
  name: string;
}

export interface UserRecord {
  id: string;
  fullName: string;
  accountName: string;
  passwordHash: string;
  role: UserRole;
  status: UserStatus;
  avatarUrl: string | null;
  avatarKey?: string | null;
  phoneNumber?: string | null;
  email?: string | null;
  gender?: string | null;
  birthday?: Date | null;
  provinceCity?: string | null;
  specificAddress?: string | null;
  cccd?: string | null;
  degree?: string | null;
  issueDate?: Date | null;
  joinDate?: Date | null;
  course?: string | null;
  grade?: string | null;
  keyword?: string | null;
  mustChangePassword?: boolean | null;
  emailVerifiedAt?: Date | null;
  firstLoginCompletedAt?: Date | null;
  lastLoginAt: Date | null;
  createdAt: Date;
  updatedAt: Date;
  updatedById?: string | null;
  updatedByAccountName?: string | null;
  updatedByAt?: Date | null;
  updatedByFullName?: string | null;
  updatedByAvatarUrl?: string | null;
  assignedClass?: AssignedClassRecord | null;
  assignedClasses?: AssignedClassRecord[];
  deletedAt: Date | null;
}

export type SafeUserRecord = Omit<UserRecord, 'passwordHash' | 'updatedAt' | 'deletedAt'>;
