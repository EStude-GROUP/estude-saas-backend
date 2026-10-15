import { Type } from 'class-transformer';
import {
  IsArray,
  IsBoolean,
  IsDateString,
  IsInt,
  IsMongoId,
  IsNumber,
  IsOptional,
  IsString,
  IsIn,
  Max,
  MaxLength,
  Min,
  MinLength,
  ValidateNested,
} from 'class-validator';
import { ExamCompletionRule } from '@prisma/client';

export class ExamQuestionDto {
  @IsMongoId()
  questionId!: string;

  @IsNumber()
  @Min(0.01)
  points!: number;

  @IsNumber()
  @Min(0)
  order!: number;

  @IsString()
  @IsOptional()
  subjectId?: string;

  @IsString()
  @IsOptional()
  subjectName?: string;

  @IsString()
  @IsOptional()
  topicId?: string;

  @IsString()
  @IsOptional()
  topicName?: string;
}

export class ExamSettingsDto {
  @IsDateString()
  startsAt!: string;

  @IsDateString()
  endsAt!: string;

  @IsNumber()
  @Min(1)
  durationMinutes!: number;

  @IsNumber()
  @Min(1)
  attemptsAllowed!: number;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(10)
  @IsOptional()
  examVersionCount?: number;

  @IsBoolean()
  shuffleQuestions!: boolean;

  @IsBoolean()
  shuffleAnswers!: boolean;

  @IsBoolean()
  showScoreImmediately!: boolean;

  @IsBoolean()
  showCorrectAnswers!: boolean;

  @IsIn(['NEVER', 'AFTER_SUBMIT', 'AFTER_EXAM_END', 'AFTER_RESULT_PUBLISHED'])
  @IsOptional()
  answerReleasePolicy?: 'NEVER' | 'AFTER_SUBMIT' | 'AFTER_EXAM_END' | 'AFTER_RESULT_PUBLISHED';

  @IsNumber()
  @Min(0)
  @IsOptional()
  passingScore?: number;
}

export class CreateExamDto {
  @IsOptional() @IsIn(['REGULAR', 'PRACTICE', 'MOCK_MIDTERM', 'MOCK_FINAL'])
  assessmentPurpose?: 'REGULAR' | 'PRACTICE' | 'MOCK_MIDTERM' | 'MOCK_FINAL';
  @IsMongoId() @IsOptional() lessonId?: string;
  @IsBoolean() @IsOptional() requiredForCompletion?: boolean;
  @IsOptional() @IsIn(Object.values(ExamCompletionRule)) completionRule?: ExamCompletionRule;
  @IsString()
  @MinLength(1)
  @MaxLength(200)
  title!: string;

  @IsMongoId()
  subjectId!: string;

  @IsString()
  subjectName!: string;

  @IsMongoId()
  classId!: string;

  @IsMongoId()
  @IsOptional()
  termId?: string;

  @IsString()
  className!: string;

  @IsString()
  @MaxLength(120)
  @IsOptional()
  topicName?: string;

  @IsString()
  @MaxLength(2000)
  @IsOptional()
  description?: string;

  @IsBoolean()
  @IsOptional()
  requiresAccessCode?: boolean;

  @IsString()
  @MinLength(4)
  @MaxLength(64)
  @IsOptional()
  accessCode?: string;

  @IsArray()
  @ValidateNested({ each: true })
  @Type(() => ExamQuestionDto)
  questions!: ExamQuestionDto[];

  @ValidateNested()
  @Type(() => ExamSettingsDto)
  settings!: ExamSettingsDto;
}

export class UpdateExamDto extends CreateExamDto {}

export class CreateMakeupExamDto extends CreateExamDto {
  @IsArray()
  @IsMongoId({ each: true })
  studentIds!: string[];

  @IsString()
  @MinLength(3)
  @MaxLength(1000)
  reason!: string;

  @IsString()
  @MinLength(8)
  @MaxLength(100)
  requestKey!: string;
}

export class ResolveExamQuestionDto {
  @IsMongoId()
  questionId!: string;

  @IsIn(['CORRECT_KEY', 'FULL_CREDIT', 'EXCLUDE'])
  mode!: 'CORRECT_KEY' | 'FULL_CREDIT' | 'EXCLUDE';

  @IsOptional()
  @IsArray()
  @IsString({ each: true })
  correctOptionIds?: string[];

  @IsDateString()
  expectedUpdatedAt!: string;

  @IsString()
  @MinLength(3)
  @MaxLength(1000)
  reason!: string;
}

export class RegradeExamQuestionDto {
  @IsMongoId()
  questionId!: string;

  @IsArray()
  @IsString({ each: true })
  correctOptionIds!: string[];

  @IsString()
  @MinLength(1)
  @MaxLength(1000)
  reason!: string;
}
