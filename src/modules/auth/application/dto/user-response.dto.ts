import { ApiProperty, ApiPropertyOptional } from '@nestjs/swagger';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';
import {
  AssignedClassRecord,
  UserRecord,
} from '../../../../common/interfaces/user-record.interface';

export class AssignedClassResponseDto implements AssignedClassRecord {
  @ApiProperty()
  id!: string;

  @ApiProperty()
  code!: string;

  @ApiProperty()
  name!: string;
}

export class UserResponseDto {
  @ApiProperty({ format: 'uuid' })
  id!: string;

  @ApiProperty()
  fullName!: string;

  @ApiProperty()
  accountName!: string;

  @ApiProperty({ enum: UserRole })
  role!: UserRole;

  @ApiProperty({ enum: UserStatus })
  status!: UserStatus;

  @ApiProperty({ type: String, nullable: true })
  avatarUrl!: string | null;

  @ApiPropertyOptional({ nullable: true })
  phoneNumber!: string | null;

  @ApiPropertyOptional({ nullable: true })
  email!: string | null;

  @ApiPropertyOptional({ enum: ['M', 'F'], nullable: true })
  gender!: string | null;

  @ApiPropertyOptional({ type: String, format: 'date-time', nullable: true })
  birthday!: Date | null;

  @ApiPropertyOptional({ nullable: true })
  provinceCity!: string | null;

  @ApiPropertyOptional({ nullable: true })
  specificAddress!: string | null;

  @ApiPropertyOptional({ nullable: true })
  cccd!: string | null;

  @ApiPropertyOptional({ nullable: true })
  degree!: string | null;

  @ApiPropertyOptional({ type: String, format: 'date-time', nullable: true })
  issueDate!: Date | null;

  @ApiPropertyOptional({ type: String, format: 'date-time', nullable: true })
  joinDate!: Date | null;

  @ApiPropertyOptional({ nullable: true })
  course!: string | null;

  @ApiPropertyOptional({ nullable: true })
  grade!: string | null;

  @ApiPropertyOptional({ type: AssignedClassResponseDto, nullable: true })
  assignedClass!: AssignedClassResponseDto | null;

  @ApiProperty({ type: [AssignedClassResponseDto] })
  assignedClasses!: AssignedClassResponseDto[];

  @ApiProperty({ type: String, format: 'date-time' })
  createdAt!: Date;

  @ApiProperty({ type: String, format: 'date-time' })
  updatedAt!: Date;

  @ApiPropertyOptional({ type: String, nullable: true })
  updatedById!: string | null;

  @ApiPropertyOptional({ nullable: true })
  updatedByAccountName!: string | null;

  @ApiPropertyOptional({ type: String, format: 'date-time', nullable: true })
  updatedByAt!: Date | null;

  @ApiPropertyOptional({ nullable: true })
  updatedByFullName!: string | null;

  @ApiPropertyOptional({ nullable: true })
  updatedByAvatarUrl!: string | null;

  @ApiProperty({ type: String, format: 'date-time', nullable: true })
  lastLoginAt!: Date | null;

  @ApiProperty()
  requiresFirstLoginSetup!: boolean;

  @ApiPropertyOptional({ type: String, format: 'date-time', nullable: true })
  emailVerifiedAt!: Date | null;

  static fromRecord(user: UserRecord): UserResponseDto {
    return {
      requiresFirstLoginSetup:
        user.role === UserRole.STUDENT &&
        (user.mustChangePassword === true ||
          (user.mustChangePassword == null && !user.lastLoginAt)),
      emailVerifiedAt: user.emailVerifiedAt ?? null,
      id: user.id,
      fullName: user.fullName,
      accountName: user.accountName,
      role: user.role,
      status: user.status,
      avatarUrl: user.avatarUrl,
      phoneNumber: user.phoneNumber ?? null,
      email: user.email ?? null,
      gender: user.gender ?? null,
      birthday: user.birthday ?? null,
      provinceCity: user.provinceCity ?? null,
      specificAddress: user.specificAddress ?? null,
      cccd: user.cccd ?? null,
      degree: user.degree ?? null,
      issueDate: user.issueDate ?? null,
      joinDate: user.joinDate ?? null,
      course: user.course ?? null,
      grade: user.grade ?? null,
      assignedClass: user.assignedClass ?? null,
      assignedClasses: user.assignedClasses ?? [],
      createdAt: user.createdAt,
      updatedAt: user.updatedAt,
      updatedById: user.updatedById ?? null,
      updatedByAccountName: user.updatedByAccountName ?? null,
      updatedByAt: user.updatedByAt ?? null,
      updatedByFullName: user.updatedByFullName ?? null,
      updatedByAvatarUrl: user.updatedByAvatarUrl ?? null,
      lastLoginAt: user.lastLoginAt,
    };
  }

  static forTeacherStudentView(user: UserResponseDto): UserResponseDto {
    return {
      ...user,
      phoneNumber: null,
      email: null,
      emailVerifiedAt: null,
      birthday: null,
      provinceCity: null,
      specificAddress: null,
      cccd: null,
      lastLoginAt: null,
      updatedById: null,
      updatedByAccountName: null,
      updatedByAt: null,
      updatedByFullName: null,
      updatedByAvatarUrl: null,
    };
  }
}
