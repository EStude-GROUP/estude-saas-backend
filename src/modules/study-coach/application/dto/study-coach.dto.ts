import { Transform, Type } from 'class-transformer';
import {
  ArrayMinSize,
  ArrayUnique,
  Equals,
  IsArray,
  IsBoolean,
  IsEnum,
  IsIn,
  IsInt,
  IsMongoId,
  IsObject,
  IsOptional,
  IsString,
  Max,
  MaxLength,
  Min,
  MinLength,
  ValidateNested,
  ValidateIf,
} from 'class-validator';
import { LearningEventType, QuestionOrigin, StudyCoachContentStatus } from '@prisma/client';
import { CreateMaterialUploadDto } from '../../../academic-data/application/dto/academic-data.dto';
import { ConceptMasteryState } from '../../domain/study-coach-mastery';

export class ListConceptMasteryDto {
  @IsMongoId()
  @IsOptional()
  documentId?: string;

  @IsMongoId()
  @IsOptional()
  topicId?: string;

  @IsMongoId()
  @IsOptional()
  conceptId?: string;

  @IsEnum(ConceptMasteryState)
  @IsOptional()
  state?: ConceptMasteryState;
}

export class StudyCoachQuizConfigurationDto {
  @IsString()
  @MinLength(1)
  @MaxLength(128)
  clientEventId!: string;
}

export class ListStudyCoachQuizzesDto {
  @IsMongoId()
  @IsOptional()
  documentId?: string;
}

export class SubmitStudyCoachQuizAnswerDto {
  @IsMongoId()
  questionId!: string;

  @IsArray()
  @ArrayMinSize(1)
  @ArrayUnique()
  @IsInt({ each: true })
  @Min(0, { each: true })
  @ValidateIf((object: SubmitStudyCoachQuizAnswerDto, value) =>
    value !== undefined && object.textAnswer === undefined,
  )
  selectedOptionIndexes?: number[];

  @IsString()
  @MinLength(1)
  @MaxLength(500)
  @ValidateIf((_object, value) => value !== undefined)
  textAnswer?: string;

  @IsString()
  @MinLength(1)
  @MaxLength(128)
  clientEventId!: string;
}

export class SubmitStudyCoachQuizDto {
  @IsString()
  @MinLength(1)
  @MaxLength(128)
  clientEventId!: string;
}

export class CreateStudyCoachMaterialUploadDto extends CreateMaterialUploadDto {
  @IsMongoId()
  subjectId!: string;
}

export class SourceReferenceDto {
  @IsMongoId()
  documentId!: string;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @IsOptional()
  pageNumber?: number;

  @IsString()
  @MinLength(1)
  @MaxLength(300)
  @IsOptional()
  section?: string;

  @IsString()
  @MinLength(1)
  @MaxLength(4_000)
  sourceText!: string;

  @IsMongoId()
  @IsOptional()
  sourceChunkId?: string;
}

export class StudyCoachQuestionMetadataDto {
  @Equals(QuestionOrigin.STUDY_COACH_AI)
  @IsEnum(QuestionOrigin)
  origin!: QuestionOrigin;

  @IsArray()
  @ArrayMinSize(1)
  @ArrayUnique()
  @IsMongoId({ each: true })
  conceptIds!: string[];

  @IsArray()
  @ArrayMinSize(1)
  @ValidateNested({ each: true })
  @Type(() => SourceReferenceDto)
  sourceReferences!: SourceReferenceDto[];

  @IsString()
  @MaxLength(200)
  @IsOptional()
  misconceptionTag?: string;
}

export class RecordLearningEventDto {
  @IsEnum(LearningEventType)
  eventType!: LearningEventType;

  @IsString()
  @MinLength(1)
  @MaxLength(128)
  clientEventId!: string;

  @IsMongoId()
  @IsOptional()
  conceptId?: string;

  @IsMongoId()
  @IsOptional()
  documentId?: string;

  @IsMongoId()
  @IsOptional()
  flashcardId?: string;

  @IsMongoId()
  @IsOptional()
  examId?: string;

  @IsMongoId()
  @IsOptional()
  attemptId?: string;

  @IsObject()
  metadata!: Record<string, unknown>;
}

export class FlashcardReviewFoundationDto {
  @IsInt()
  @Min(1)
  @Max(4)
  rating!: number;

  @IsString()
  @MinLength(1)
  @MaxLength(128)
  clientEventId!: string;
}

export class CompleteFlashcardSessionDto {
  @IsMongoId()
  documentId!: string;

  @IsInt()
  @Min(1)
  @Max(30)
  reviewedCardCount!: number;

  @IsIn(['DUE', 'ALL'])
  mode!: 'DUE' | 'ALL';

  @IsString()
  @MinLength(1)
  @MaxLength(128)
  clientEventId!: string;
}

export class ListStudyCoachFlashcardsDto {
  @IsMongoId()
  @IsOptional()
  documentId?: string;

  @IsMongoId()
  @IsOptional()
  conceptId?: string;

  @IsEnum(StudyCoachContentStatus)
  @IsOptional()
  status: StudyCoachContentStatus = StudyCoachContentStatus.ACTIVE;

  @Transform(({ value }: { value: unknown }) => {
    if (value === 'true') return true;
    if (value === 'false') return false;
    return value;
  })
  @IsBoolean()
  @IsOptional()
  due?: boolean;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(100)
  @IsOptional()
  limit = 20;
}

export class StudyCoachFlashcardQueueDto {
  @IsMongoId()
  @IsOptional()
  documentId?: string;

  @IsIn(['DUE', 'ALL'])
  @IsOptional()
  mode?: 'DUE' | 'ALL';
}
