import { Transform, Type } from 'class-transformer';
import {
  ArrayMinSize,
  IsArray,
  IsBoolean,
  IsEnum,
  IsInt,
  IsMongoId,
  IsNumber,
  IsOptional,
  IsString,
  Max,
  Min,
  MinLength,
  MaxLength,
  ValidateNested,
} from 'class-validator';
import { Difficulty, QuestionType } from '@prisma/client';

export class QuestionOptionDto {
  @IsString()
  id!: string;

  @IsString()
  label!: string;

  @IsString()
  @MinLength(1)
  text!: string;
}

export class ListQuestionsQueryDto {
  @IsString()
  @IsOptional()
  search?: string;

  @IsMongoId()
  @IsOptional()
  subjectId?: string;

  @IsMongoId()
  @IsOptional()
  topicId?: string;

  @IsEnum(Difficulty)
  @IsOptional()
  difficulty?: Difficulty;

  @IsEnum(QuestionType)
  @IsOptional()
  type?: QuestionType;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @IsOptional()
  page?: number;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(100)
  @IsOptional()
  limit?: number;
}

export class CreateQuestionDto {
  @Transform(({ value }: { value: unknown }) => (value === '' ? null : value))
  @IsMongoId()
  @IsOptional()
  folderId?: string | null;

  @IsMongoId()
  subjectId!: string;

  @IsString()
  subjectName!: string;

  @Transform(({ value }: { value: unknown }) => (value === '' ? null : value))
  @IsOptional()
  @IsMongoId()
  topicId?: string | null;

  @IsString()
  @IsOptional()
  topicName?: string;

  @IsString()
  @MinLength(1)
  content!: string;

  @IsEnum(QuestionType)
  type!: QuestionType;

  @IsEnum(Difficulty)
  difficulty!: Difficulty;

  @IsArray()
  @ValidateNested({ each: true })
  @Type(() => QuestionOptionDto)
  options!: QuestionOptionDto[];

  @IsArray()
  @IsString({ each: true })
  correctOptionIds!: string[];

  @IsNumber()
  @Min(0)
  @IsOptional()
  defaultPoints?: number;

  @IsString()
  @IsOptional()
  explanation?: string;

  @IsBoolean()
  @IsOptional()
  disabled?: boolean;
}

export class UpdateQuestionDto {
  @Transform(({ value }: { value: unknown }) => (value === '' ? null : value))
  @IsMongoId()
  @IsOptional()
  folderId?: string | null;

  @IsMongoId()
  @IsOptional()
  subjectId?: string;

  @IsString()
  @IsOptional()
  subjectName?: string;

  @Transform(({ value }: { value: unknown }) => (value === '' ? null : value))
  @IsMongoId()
  @IsOptional()
  topicId?: string | null;

  @IsString()
  @IsOptional()
  topicName?: string;

  @IsString()
  @IsOptional()
  content?: string;

  @IsEnum(QuestionType)
  @IsOptional()
  type?: QuestionType;

  @IsEnum(Difficulty)
  @IsOptional()
  difficulty?: Difficulty;

  @IsArray()
  @ValidateNested({ each: true })
  @Type(() => QuestionOptionDto)
  @IsOptional()
  options?: QuestionOptionDto[];

  @IsArray()
  @IsString({ each: true })
  @IsOptional()
  correctOptionIds?: string[];

  @IsNumber()
  @Min(0)
  @IsOptional()
  defaultPoints?: number;

  @IsString()
  @IsOptional()
  explanation?: string;

  @IsBoolean()
  @IsOptional()
  disabled?: boolean;
}

export class BulkMoveQuestionsDto {
  @IsArray()
  @ArrayMinSize(1)
  @IsMongoId({ each: true })
  questionIds!: string[];

  @IsMongoId()
  subjectId!: string;

  @IsMongoId()
  @IsOptional()
  topicId?: string;

  @IsString()
  @MinLength(2)
  @MaxLength(120)
  @IsOptional()
  newTopicName?: string;
}

export class CreateQuestionFolderDto {
  @IsString()
  @MinLength(1)
  @MaxLength(80)
  name!: string;

  @IsMongoId()
  @IsOptional()
  parentId?: string;
}

export class RenameQuestionFolderDto {
  @IsString()
  @MinLength(1)
  @MaxLength(80)
  name!: string;
}

export class BulkMoveQuestionsToFolderDto {
  @IsArray()
  @ArrayMinSize(1)
  @IsMongoId({ each: true })
  questionIds!: string[];

  @IsMongoId()
  @IsOptional()
  folderId?: string | null;
}
