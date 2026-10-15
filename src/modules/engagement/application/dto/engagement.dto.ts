import { Type } from 'class-transformer';
import {
  ArrayMaxSize,
  IsArray,
  IsDateString,
  IsEnum,
  IsMongoId,
  IsOptional,
  IsString,
  Max,
  MaxLength,
  Min,
  MinLength,
  ValidateNested,
} from 'class-validator';
import { AttendanceStatus, UserRole } from '@prisma/client';

export class AttendanceQueryDto {
  @IsMongoId()
  subjectId!: string;

  @IsDateString()
  date!: string;
}

export class AttendanceHistoryQueryDto {
  @Type(() => Number)
  @Min(1)
  @Max(100)
  @IsOptional()
  limit?: number;
}

export class AttendanceEntryDto {
  @IsMongoId()
  studentId!: string;

  @IsEnum(AttendanceStatus)
  status!: AttendanceStatus;
}

export class SaveAttendanceDto extends AttendanceQueryDto {
  @IsArray()
  @ArrayMaxSize(200)
  @ValidateNested({ each: true })
  @Type(() => AttendanceEntryDto)
  records!: AttendanceEntryDto[];
}

export enum ClassNotificationAudience {
  STUDENTS = 'STUDENTS',
  PARENTS = 'PARENTS',
}

export class SendClassNotificationDto {
  @IsMongoId()
  classId!: string;

  @IsMongoId()
  subjectId!: string;

  @IsEnum(ClassNotificationAudience)
  audience!: ClassNotificationAudience;

  @IsString()
  @MinLength(1)
  @MaxLength(160)
  title!: string;

  @IsString()
  @MinLength(1)
  @MaxLength(5000)
  message!: string;
}

export class SendSystemNotificationDto {
  @IsEnum(UserRole)
  @IsOptional()
  targetRole?: UserRole;

  @IsString()
  @MinLength(1)
  @MaxLength(160)
  title!: string;

  @IsString()
  @MinLength(1)
  @MaxLength(5000)
  message!: string;
}
