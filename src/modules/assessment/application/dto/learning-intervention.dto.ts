import { Type } from 'class-transformer';
import { LearningSupportStatus } from '@prisma/client';
import {
  ArrayMinSize,
  ArrayMaxSize,
  ArrayUnique,
  IsArray,
  IsIn,
  IsInt,
  IsISO8601,
  IsBoolean,
  Max,
  IsMongoId,
  IsOptional,
  IsObject,
  IsString,
  MaxLength,
  Min,
  MinLength,
  ValidateNested,
} from 'class-validator';

export class StudyAiFeedbackDto {
  @IsString() @MinLength(1) @MaxLength(100) targetKey!: string;
  @IsIn(['WRONG_KNOWLEDGE', 'OUT_OF_SCOPE', 'INSUFFICIENT_EVIDENCE', 'UNCLEAR']) reason!: string;
  @IsOptional() @IsString() @MaxLength(2000) comment?: string;
}

export class ReviewStudyAiDto {
  @IsIn(['CONFIRMED', 'EDITED', 'REJECTED']) decision!: string;
  @IsOptional() @IsString() @MaxLength(4000) effectiveText?: string;
  @IsString() @MinLength(1) @MaxLength(2000) reason!: string;
  @IsInt() @Min(0) expectedVersion!: number;
}

export class ReviewStudyAiRequestDto extends ReviewStudyAiDto {
  @IsString() @MinLength(1) @MaxLength(100) targetKey!: string;
}

export class LearningTaskDraftDto {
  @IsIn(['MATERIAL', 'PRACTICE']) kind!: 'MATERIAL' | 'PRACTICE';
  @IsString() @MinLength(1) @MaxLength(200) title!: string;
  @IsString() @MaxLength(4000) description!: string;
  @IsOptional() @IsMongoId() materialId?: string;
  @IsOptional() @IsMongoId() practiceSetId?: string;
  @IsOptional() @IsISO8601() dueAt?: string;
}

export class CreateLearningPlansDto {
  @IsArray()
  @ArrayMinSize(1)
  @ArrayMaxSize(100)
  @ArrayUnique()
  @IsMongoId({ each: true })
  studentIds!: string[];
  @IsMongoId() objectiveId!: string;
  @IsOptional() @IsObject() materialPreparationIds?: Record<string, string>;
  @IsString() @MinLength(1) @MaxLength(200) title!: string;
  @IsString() @MaxLength(4000) summary!: string;
  @IsString() @MinLength(1) @MaxLength(2000) successCriteria!: string;
  @IsOptional() @IsInt() @Min(0) @Max(100) targetAccuracyPercent?: number;
  @IsOptional() @IsISO8601() dueAt?: string;
  @IsArray()
  @ArrayMinSize(1)
  @ValidateNested({ each: true })
  @Type(() => LearningTaskDraftDto)
  tasks!: LearningTaskDraftDto[];
}

export class PlanVersionDto {
  @IsInt() @Min(1) expectedVersion!: number;
}

export class CancelLearningPlanDto extends PlanVersionDto {
  @IsString() @MinLength(1) @MaxLength(2000) reason!: string;
}

export class UpdateLearningPlanDto {
  @IsInt() @Min(1) expectedVersion!: number;
  @IsString() @MinLength(1) @MaxLength(2000) reason!: string;
  @IsOptional() @IsString() @MinLength(1) @MaxLength(200) title?: string;
  @IsOptional() @IsString() @MaxLength(4000) summary?: string;
  @IsOptional() @IsString() @MinLength(1) @MaxLength(2000) successCriteria?: string;
  @IsOptional() @IsInt() @Min(0) @Max(100) targetAccuracyPercent?: number;
  @IsOptional() @IsISO8601() dueAt?: string;
}

export class AssignReassessmentDto {
  @IsMongoId() examId!: string;
  @IsInt() @Min(2) @Max(50) minimumQuestions!: number;
  @IsString() @MinLength(1) @MaxLength(2000) equivalenceRationale!: string;
  @IsOptional() @IsISO8601() scheduledFor?: string;
  @IsOptional() @IsISO8601() dueAt?: string;
  @IsInt() @Min(1) expectedPlanVersion!: number;
  @IsOptional() @IsInt() @Min(0) expectedVersion?: number;
}

export class ReviewReassessmentDto {
  @IsMongoId() evidenceId!: string;
  @IsBoolean() equivalenceConfirmed!: boolean;
  @IsIn(['CONFIRMED', 'NEEDS_ADJUSTMENT']) decision!: 'CONFIRMED' | 'NEEDS_ADJUSTMENT';
  @IsString() @MinLength(1) @MaxLength(2000) reason!: string;
  @IsInt() @Min(1) expectedVersion!: number;
}

export class ImprovementReportQueryDto {
  @IsString() @MinLength(1) classId!: string;
  @IsString() @MinLength(1) subjectId!: string;
  @IsOptional() @IsISO8601() from?: string;
  @IsOptional() @IsISO8601() to?: string;
  @IsOptional() @IsMongoId() objectiveId?: string;
  @IsOptional() @IsMongoId() cohortId?: string;
}

export class UpdateLearningTaskDto {
  @IsInt() @Min(1) expectedVersion!: number;
  @IsString() @MinLength(1) @MaxLength(2000) reason!: string;
  @IsOptional() @IsString() @MinLength(1) @MaxLength(200) title?: string;
  @IsOptional() @IsString() @MaxLength(4000) description?: string;
  @IsOptional() @IsISO8601() dueAt?: string;
  @IsOptional() @IsIn(['ASSIGNED', 'CANCELLED']) status?: string;
}

export class TaskDifficultyDto {
  @IsString() @MinLength(1) @MaxLength(2000) note!: string;
}

export class LearningSupportReplyDto {
  @IsString() @MinLength(1) @MaxLength(2000) content!: string;
}

export class UpdateLearningSupportStatusDto {
  @IsIn(['OPEN', 'IN_PROGRESS', 'RESOLVED'])
  status!: LearningSupportStatus;
}

export class SuggestLearningPlanDto {
  @IsMongoId() studentId!: string;
  @IsMongoId() objectiveId!: string;
}

export class PrepareMaterialPlanDto {
  @IsMongoId() studentId!: string;
  @IsMongoId() materialId!: string;
}
