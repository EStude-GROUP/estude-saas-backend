import { Type } from 'class-transformer';
import {
  ArrayMaxSize,
  ArrayUnique,
  IsArray,
  IsBoolean,
  IsDateString,
  IsEnum,
  IsInt,
  IsIn,
  IsMongoId,
  IsNumber,
  IsOptional,
  IsString,
  Matches,
  Max,
  MaxLength,
  Min,
  MinLength,
  ValidateIf,
} from 'class-validator';
import { AssignmentCompletionRule, AssignmentSubmissionType, ContentStatus } from '@prisma/client';

export class AssignmentSettingsDto {
  @IsOptional() @IsDateString() availableFrom?: string | null;
  @IsOptional() @IsDateString() dueAt?: string | null;
  @IsOptional() @IsDateString() cutoffAt?: string | null;
  @IsOptional() @IsBoolean() allowLateSubmission?: boolean;
  @IsOptional() @IsBoolean() allowResubmit?: boolean;
  @ValidateIf((_object, value: unknown) => value !== undefined && value !== null)
  @IsInt()
  @Min(1)
  @Max(1000)
  maxAttempts?: number | null;
  @IsOptional() @IsEnum(AssignmentSubmissionType) submissionType?: AssignmentSubmissionType;
}
export class CreateAssignmentDto extends AssignmentSettingsDto {
  @IsOptional() @IsIn(['REGULAR', 'PRACTICE', 'MOCK_MIDTERM', 'MOCK_FINAL'])
  assessmentPurpose?: 'REGULAR' | 'PRACTICE' | 'MOCK_MIDTERM' | 'MOCK_FINAL';
  @IsString() @MinLength(2) @MaxLength(160) title!: string;
  @IsMongoId() termId!: string;
  @IsOptional() @IsString() @MaxLength(2000) description?: string;
  @IsOptional() @IsString() @MaxLength(50000) instructions?: string;
  @IsOptional()
  @IsNumber({ allowNaN: false, allowInfinity: false })
  @Min(0.01)
  @Max(10000)
  maxScore?: number;
  @IsOptional() @IsBoolean() requiredForCompletion?: boolean;
  @IsOptional() @IsEnum(AssignmentCompletionRule) completionRule?: AssignmentCompletionRule;
  @IsOptional() @IsNumber() @Min(0) passingScore?: number;
}
export class UpdateAssignmentDto extends AssignmentSettingsDto {
  @IsOptional() @IsIn(['REGULAR', 'PRACTICE', 'MOCK_MIDTERM', 'MOCK_FINAL'])
  assessmentPurpose?: 'REGULAR' | 'PRACTICE' | 'MOCK_MIDTERM' | 'MOCK_FINAL';
  @IsInt() @Min(0) revision!: number;
  @IsOptional() @IsString() @MinLength(2) @MaxLength(160) title?: string;
  @IsOptional() @IsMongoId() termId?: string;
  @IsOptional() @IsString() @MaxLength(2000) description?: string;
  @IsOptional() @IsString() @MaxLength(50000) instructions?: string;
  @IsOptional()
  @IsNumber({ allowNaN: false, allowInfinity: false })
  @Min(0.01)
  @Max(10000)
  maxScore?: number;
  @IsOptional() @IsBoolean() requiredForCompletion?: boolean;
  @IsOptional() @IsEnum(AssignmentCompletionRule) completionRule?: AssignmentCompletionRule;
  @IsOptional() @IsNumber() @Min(0) passingScore?: number;
}
export class AssignmentLifecycleDto {
  @IsEnum(ContentStatus) status!: ContentStatus;
  @IsInt() @Min(0) revision!: number;
}
export class SubmitAssignmentDto {
  @IsString() @Matches(/^[a-zA-Z0-9_-]{16,100}$/) idempotencyKey!: string;
  @IsOptional() @IsString() @MaxLength(50000) textContent?: string;
  @IsOptional()
  @IsArray()
  @ArrayMaxSize(5)
  @ArrayUnique()
  @IsMongoId({ each: true })
  fileIds?: string[];
}
export class SubmissionUploadDto {
  @IsString() @MinLength(1) @MaxLength(255) fileName!: string;
  @IsString() @MaxLength(160) contentType!: string;
  @Type(() => Number) @IsInt() @Min(1) @Max(10 * 1024 * 1024) fileSize!: number;
}
export class GradeSubmissionDto {
  @IsNumber({ allowNaN: false, allowInfinity: false }) @Min(0) score!: number;
  @IsOptional() @IsString() @MaxLength(10000) feedback?: string;
  @IsOptional() @IsString() @MaxLength(1000) reason?: string;
  @IsInt() @Min(0) revision!: number;
}
export class ReturnSubmissionDto {
  @IsInt() @Min(0) revision!: number;
  @IsOptional() @IsString() @MaxLength(1000) reason?: string;
}
export class ExcuseRecipientDto {
  @IsBoolean() excused!: boolean;
  @IsString() @MinLength(2) @MaxLength(1000) reason!: string;
  @IsInt() @Min(0) revision!: number;
}
