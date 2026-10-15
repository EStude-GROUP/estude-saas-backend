import { Transform } from 'class-transformer';
import { ApiProperty, ApiPropertyOptional } from '@nestjs/swagger';
import { IsIn, IsOptional, IsString, Matches, MaxLength, MinLength } from 'class-validator';
import {
  ACCOUNT_NAME_MESSAGE,
  ACCOUNT_NAME_REGEX,
} from '../../../../common/constants/security.constants';
import { UserRole } from '../../../../common/enums/user-role.enum';
import { UserStatus } from '../../../../common/enums/user-status.enum';

export class CreateUserDto {
  @ApiProperty()
  @Transform(({ value }: { value: unknown }) => (typeof value === 'string' ? value.trim() : value))
  @IsString()
  @MinLength(2)
  @MaxLength(150)
  fullName!: string;

  @ApiProperty()
  @Transform(({ value }: { value: unknown }) =>
    typeof value === 'string' ? value.trim().toLowerCase() : value,
  )
  @IsString()
  @Matches(ACCOUNT_NAME_REGEX, { message: ACCOUNT_NAME_MESSAGE })
  accountName!: string;

  @ApiProperty({ enum: [UserRole.TEACHER, UserRole.STUDENT, UserRole.PARENT] })
  @IsIn([UserRole.TEACHER, UserRole.STUDENT, UserRole.PARENT])
  role!: UserRole.TEACHER | UserRole.STUDENT | UserRole.PARENT;

  @ApiPropertyOptional({ enum: UserStatus, default: UserStatus.ACTIVE })
  @IsOptional()
  @IsIn(Object.values(UserStatus))
  status?: UserStatus;
}
