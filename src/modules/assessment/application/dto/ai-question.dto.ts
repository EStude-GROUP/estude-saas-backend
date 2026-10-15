import { Transform, TransformFnParams, Type } from 'class-transformer';
import {
  ArrayMaxSize,
  ArrayUnique,
  ArrayMinSize,
  IsArray,
  IsBoolean,
  IsEnum,
  IsDefined,
  IsIn,
  IsInt,
  IsMongoId,
  IsNumber,
  IsOptional,
  IsString,
  Max,
  MaxLength,
  Min,
  MinLength,
  ValidateNested,
} from 'class-validator';
import { Difficulty, QuestionType } from '@prisma/client';

export class GenerateAiQuestionsDto {
  @IsMongoId()
  materialId!: string;

  @Transform(({ value }: TransformFnParams): unknown =>
    value === '' ? undefined : (value as unknown),
  )
  @IsMongoId()
  @IsOptional()
  subjectId?: string;

  @Transform(({ value }: TransformFnParams): unknown =>
    value === '' ? undefined : (value as unknown),
  )
  @IsMongoId()
  @IsOptional()
  topicId?: string;

  @Transform(({ value }: TransformFnParams): unknown =>
    typeof value === 'string' ? value.trim() || undefined : (value as unknown),
  )
  @IsString()
  @MaxLength(200)
  @IsOptional()
  sourceFocus?: string;

  @Transform(({ value }: TransformFnParams): unknown =>
    typeof value === 'string' ? value.trim() || undefined : (value as unknown),
  )
  @IsString()
  @MaxLength(500)
  @IsOptional()
  learningObjective?: string;

  @IsEnum(QuestionType)
  @IsIn([QuestionType.SINGLE_CHOICE, QuestionType.TRUE_FALSE])
  questionType!: QuestionType;

  @IsEnum(Difficulty)
  difficulty!: Difficulty;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(100)
  quantity!: number;

  @IsBoolean()
  includeExplanation!: boolean;

  @Type(() => Number)
  @IsNumber()
  @Min(0)
  @IsOptional()
  defaultPoints?: number;
}

export class GeneratedQuestionOptionDto {
  @IsString()
  @MinLength(1)
  id!: string;

  @IsString()
  @MinLength(1)
  label!: string;

  @IsString()
  @MinLength(1)
  text!: string;
}

export class ApproveAiQuestionsDto {
  @IsArray()
  @ArrayMinSize(1)
  @ArrayMaxSize(100)
  @ArrayUnique()
  @IsMongoId({ each: true })
  questionIds!: string[];

  @IsOptional()
  @IsMongoId()
  folderId?: string;
}

export class ApproveAiQuestionDto {
  @IsOptional()
  @IsMongoId()
  folderId?: string;
}

export class UpdateGeneratedQuestionDto {
  @IsString()
  @MinLength(8)
  @IsOptional()
  content?: string;

  @IsEnum(Difficulty)
  @IsOptional()
  difficulty?: Difficulty;

  @IsArray()
  @ArrayMinSize(2)
  @ArrayMaxSize(4)
  @ValidateNested({ each: true })
  @Type(() => GeneratedQuestionOptionDto)
  @IsOptional()
  options?: GeneratedQuestionOptionDto[];

  @IsArray()
  @ArrayMinSize(1)
  @ArrayMaxSize(1)
  @IsString({ each: true })
  @IsOptional()
  correctOptionIds?: string[];

  @IsString()
  @IsOptional()
  explanation?: string;
}

export class AiQuestionDraftFormDto {
  @IsString()
  @MaxLength(24)
  materialId!: string;
  @IsOptional()
  @IsMongoId()
  subjectId?: string;
  @IsOptional()
  @IsMongoId()
  topicId?: string;
  @IsOptional()
  @IsString()
  @MaxLength(200)
  sourceFocus?: string;
  @IsOptional()
  @IsString()
  @MaxLength(500)
  learningObjective?: string;
  @IsIn([QuestionType.SINGLE_CHOICE, QuestionType.TRUE_FALSE])
  questionType!: QuestionType;
  @IsEnum(Difficulty)
  difficulty!: Difficulty;
  @IsInt()
  @Min(0)
  @Max(100)
  quantity!: number;
  @IsBoolean()
  includeExplanation!: boolean;
}

export class AiQuestionDraftOptionDto {
  @IsString()
  @MaxLength(50)
  id!: string;
  @IsString()
  @MaxLength(50)
  label!: string;
  @IsString()
  @MaxLength(20000)
  text!: string;
}

// Drafts may be unfinished; approval/update apply their normal content validation later.
export class AiQuestionEditDraftDto {
  @IsMongoId()
  questionId!: string;
  @IsString()
  @MaxLength(20000)
  content!: string;
  @IsEnum(Difficulty)
  difficulty!: Difficulty;
  @IsArray()
  @ArrayMaxSize(4)
  @ValidateNested({ each: true })
  @Type(() => AiQuestionDraftOptionDto)
  options!: AiQuestionDraftOptionDto[];
  @IsArray()
  @ArrayMaxSize(1)
  @IsString({ each: true })
  correctOptionIds!: string[];
  @IsString()
  @MaxLength(20000)
  explanation!: string;
}

export class SaveAiQuestionDraftDto {
  @IsDefined()
  @ValidateNested()
  @Type(() => AiQuestionDraftFormDto)
  form!: AiQuestionDraftFormDto;
  @IsArray()
  @ArrayMaxSize(100)
  @ArrayUnique()
  @IsMongoId({ each: true })
  questionIds!: string[];
  @IsArray()
  @ArrayMaxSize(100)
  @ArrayUnique((edit: AiQuestionEditDraftDto) => edit.questionId)
  @ValidateNested({ each: true })
  @Type(() => AiQuestionEditDraftDto)
  edits!: AiQuestionEditDraftDto[];
  @IsInt()
  @Min(0)
  expectedVersion!: number;
}
