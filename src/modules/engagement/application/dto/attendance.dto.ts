import { Type } from 'class-transformer';
import { ArrayMaxSize, IsArray, IsEnum, IsISO8601, IsInt, IsMongoId, IsOptional, IsString,
  Matches, Max, MaxLength, Min, MinLength, ValidateNested } from 'class-validator';
import { AttendanceSessionStatus, AttendanceStatus } from '@prisma/client';

export class AttendanceSessionsQueryDto {
  @IsMongoId() subjectId!: string;
  @IsOptional() @Matches(/^\d{4}-\d{2}-\d{2}$/) date?: string;
}

export class CreateAttendanceSessionDto {
  @IsMongoId() subjectId!: string;
  @IsOptional() @IsMongoId() termId?: string;
  @Matches(/^\d{4}-\d{2}-\d{2}$/) date!: string;
  @IsOptional() @Matches(/^([01]\d|2[0-3]):[0-5]\d$/) startTime?: string;
  @IsOptional() @Matches(/^([01]\d|2[0-3]):[0-5]\d$/) endTime?: string;
  @IsOptional() @IsString() @MaxLength(60) period?: string;
  @IsOptional() @IsString() @MaxLength(80) label?: string;
  @IsOptional() @IsEnum(AttendanceSessionStatus) status?: AttendanceSessionStatus;
}

export class AttendanceMarkDto {
  @IsMongoId() studentId!: string;
  @IsEnum(AttendanceStatus) status!: AttendanceStatus;
  @IsOptional() @IsString() @MaxLength(500) note?: string;
}

export class AttendanceVersionDto {
  @IsISO8601({ strict: true }) expectedUpdatedAt!: string;
  @IsInt() @Min(0) expectedReopenedCount!: number;
}

export class SaveAttendanceMarksDto extends AttendanceVersionDto {
  @IsArray() @ArrayMaxSize(200) @ValidateNested({ each: true })
  @Type(() => AttendanceMarkDto) records!: AttendanceMarkDto[];
  @IsOptional() @IsString() @MaxLength(500) reason?: string;
}

export class ReopenAttendanceDto extends AttendanceVersionDto {
  @IsString() @MinLength(3) @MaxLength(500) reason!: string;
}

export class AttendanceHistoryQueryDto {
  @IsOptional() @IsMongoId() termId?: string;
  @IsOptional() @IsMongoId() subjectId?: string;
  @IsOptional() @Type(() => Number) @Min(1) @Max(100) limit?: number;
}
