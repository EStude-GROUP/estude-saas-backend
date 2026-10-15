import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import { UserRecord } from '../../../../common/interfaces/user-record.interface';

export interface CreateManagedUserInput {
  fullName: string;
  accountName: string;
  passwordHash: string;
  role: UserRole;
  status: UserStatus;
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
  updatedById: string;
  updatedByAccountName: string;
  updatedByAt: Date;
}

export interface UserListCriteria {
  page: number;
  limit: number;
  search?: string;
  role?: UserRole;
  excludeRole?: UserRole;
  status?: UserStatus;
  createdFrom?: string;
  createdTo?: string;
}

export interface UserListResult {
  items: UserRecord[];
  total: number;
}

export interface ParentStudentLinkListCriteria {
  page: number;
  limit: number;
  search?: string;
  status?: 'PENDING' | 'ACTIVE' | 'REJECTED' | 'REVOKED';
  classId?: string;
  createdFrom?: string;
  createdTo?: string;
}

export interface ParentStudentLinkRecord {
  id: string;
  parent: UserRecord;
  student: UserRecord;
  status: 'PENDING' | 'ACTIVE' | 'REJECTED' | 'REVOKED';
  relationshipType: 'FATHER' | 'MOTHER' | 'GUARDIAN' | 'OTHER';
  note: string | null;
  approvedAt: Date | null;
  revokedAt: Date | null;
  createdAt: Date;
}

export interface ParentStudentLinkListResult {
  items: ParentStudentLinkRecord[];
  total: number;
}

export interface ParentLinkSettingsRecord {
  requireApproval: boolean;
  updatedAt: Date | null;
}

export interface CreateParentStudentLinksInput {
  parentId: string;
  studentIds: string[];
  relationshipType: 'FATHER' | 'MOTHER' | 'GUARDIAN' | 'OTHER';
  note?: string;
  status: 'PENDING' | 'ACTIVE';
  actorId: string;
}

export interface CreateParentStudentLinksResult {
  createdStudentIds: string[];
  duplicateStudentIds: string[];
}

export interface DefaultPasswordSettingsRecord {
  teacherDefaultPasswordHash: string | null;
  studentDefaultPasswordHash: string | null;
  parentDefaultPasswordHash: string | null;
  updatedAt: Date;
}

export interface UpdateDefaultPasswordSettingsInput {
  teacherDefaultPasswordHash?: string;
  studentDefaultPasswordHash?: string;
  parentDefaultPasswordHash?: string;
  updatedById: string;
}

export interface UpdateManagedUserInput {
  fullName?: string;
  accountName?: string;
  avatarUrl?: string | null;
  phoneNumber?: string | null;
  email?: string | null;
  gender?: string | null;
  birthday?: Date | null;
  updatedById: string;
  updatedByAccountName: string;
  updatedByAt: Date;
}

export interface UserAuditActorInput {
  updatedById: string;
  updatedByAccountName: string;
  updatedByAt: Date;
}

export abstract class UsersRepository {
  abstract create(input: CreateManagedUserInput): Promise<UserRecord>;
  abstract findById(id: string): Promise<UserRecord | null>;
  abstract findByAccountName(accountName: string): Promise<UserRecord | null>;
  abstract findByAccountNames(accountNames: string[]): Promise<UserRecord[]>;
  abstract findPage(criteria: UserListCriteria): Promise<UserListResult>;
  abstract findForExport(criteria: UserListCriteria): Promise<UserRecord[]>;
  abstract findDefaultPasswordSettings(): Promise<DefaultPasswordSettingsRecord | null>;
  abstract upsertDefaultPasswordSettings(
    input: UpdateDefaultPasswordSettingsInput,
  ): Promise<DefaultPasswordSettingsRecord>;
  abstract update(id: string, input: UpdateManagedUserInput): Promise<UserRecord>;
  abstract updateStatusAndRevokeSessions(
    id: string,
    status: UserStatus,
    changedAt: Date,
    actor: UserAuditActorInput,
  ): Promise<UserRecord>;
  abstract updateRole(id: string, role: UserRole, actor: UserAuditActorInput): Promise<UserRecord>;
  abstract findChildrenByParentId(parentId: string): Promise<UserRecord[]>;
  abstract findParentStudentLinks(
    criteria: ParentStudentLinkListCriteria,
  ): Promise<ParentStudentLinkListResult>;
  abstract findParentLinkSettings(): Promise<ParentLinkSettingsRecord | null>;
  abstract upsertParentLinkSettings(
    requireApproval: boolean,
    updatedById: string,
  ): Promise<ParentLinkSettingsRecord>;
  abstract createParentStudentLinks(
    input: CreateParentStudentLinksInput,
  ): Promise<CreateParentStudentLinksResult>;
  abstract updateParentStudentLinkStatus(
    parentId: string,
    studentId: string,
    status: 'ACTIVE' | 'REJECTED' | 'REVOKED',
    actorId: string,
    note?: string,
  ): Promise<boolean>;
  abstract updateParentStudentLinkMetadata(
    parentId: string,
    studentId: string,
    relationshipType: 'FATHER' | 'MOTHER' | 'GUARDIAN' | 'OTHER',
    note: string | undefined,
    actorId: string,
  ): Promise<boolean>;
}
