import { Type } from 'class-transformer';
import { IsEnum, IsInt, IsOptional, Max, Min } from 'class-validator';
import {
  KnowledgeConceptImportance,
  KnowledgeConceptRelationType,
  LearningMaterialStatus,
  StudyCoachProcessingStatus,
} from '@prisma/client';
import { ApiProperty, ApiPropertyOptional } from '@nestjs/swagger';

export enum StudyCoachMaterialLifecycle {
  UPLOAD_PENDING = 'UPLOAD_PENDING',
  READY_TO_PROCESS = 'READY_TO_PROCESS',
  PROCESSING = 'PROCESSING',
  CANCELLED = 'CANCELLED',
  READY = 'READY',
  FAILED = 'FAILED',
  UNAVAILABLE = 'UNAVAILABLE',
}

export class ListStudyCoachMaterialsDto {
  @ApiPropertyOptional({ default: 1, minimum: 1 })
  @Type(() => Number)
  @IsInt()
  @Min(1)
  page = 1;

  @ApiPropertyOptional({ default: 20, minimum: 1, maximum: 100 })
  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(100)
  limit = 20;

  @ApiPropertyOptional({ enum: LearningMaterialStatus })
  @IsOptional()
  @IsEnum(LearningMaterialStatus)
  uploadStatus?: LearningMaterialStatus;

  @ApiPropertyOptional({ enum: StudyCoachProcessingStatus })
  @IsOptional()
  @IsEnum(StudyCoachProcessingStatus)
  processingStatus?: StudyCoachProcessingStatus;
}

export class StudyCoachPaginationMetaDto {
  @ApiProperty()
  page!: number;

  @ApiProperty()
  limit!: number;

  @ApiProperty()
  total!: number;

  @ApiProperty()
  totalPages!: number;
}

export class StudyCoachGenerationStateDto {
  @ApiProperty()
  jobId!: string;

  @ApiProperty({ enum: StudyCoachProcessingStatus })
  status!: StudyCoachProcessingStatus;

  @ApiProperty()
  version!: number;

  @ApiProperty({ type: String, format: 'date-time' })
  updatedAt!: Date;
}

export class StudyCoachMaterialResponseDto {
  @ApiProperty()
  id!: string;

  @ApiProperty()
  title!: string;

  @ApiProperty()
  mimeType!: string;

  @ApiProperty()
  size!: number;

  @ApiProperty({ enum: LearningMaterialStatus })
  uploadStatus!: LearningMaterialStatus;

  @ApiProperty({ enum: StudyCoachProcessingStatus })
  processingStatus!: StudyCoachProcessingStatus;

  @ApiProperty({ enum: StudyCoachMaterialLifecycle })
  lifecycle!: StudyCoachMaterialLifecycle;

  @ApiProperty()
  version!: number;

  @ApiProperty({ type: Number, nullable: true })
  pageCount!: number | null;

  @ApiProperty()
  readyForStudy!: boolean;

  @ApiProperty({ type: StudyCoachGenerationStateDto, nullable: true })
  generation!: StudyCoachGenerationStateDto | null;

  @ApiProperty({ type: String, nullable: true })
  failureCode!: string | null;

  @ApiProperty({ type: String, format: 'date-time', nullable: true })
  processedAt!: Date | null;

  @ApiProperty({ type: String, format: 'date-time' })
  createdAt!: Date;

  @ApiProperty({ type: String, format: 'date-time' })
  updatedAt!: Date;
}

export class StudyCoachMaterialPageResponseDto {
  @ApiProperty({ type: [StudyCoachMaterialResponseDto] })
  items!: StudyCoachMaterialResponseDto[];

  @ApiProperty({ type: StudyCoachPaginationMetaDto })
  meta!: StudyCoachPaginationMetaDto;
}

export class KnowledgeConceptResponseDto {
  @ApiProperty()
  id!: string;

  @ApiProperty()
  stableKey!: string;

  @ApiProperty()
  title!: string;

  @ApiProperty()
  definition!: string;

  @ApiProperty({ enum: KnowledgeConceptImportance })
  importance!: KnowledgeConceptImportance;
}

export class KnowledgeTopicResponseDto {
  @ApiProperty()
  id!: string;

  @ApiProperty()
  stableKey!: string;

  @ApiProperty({ type: String, nullable: true })
  parentTopicId!: string | null;

  @ApiProperty()
  title!: string;

  @ApiProperty()
  summary!: string;

  @ApiProperty()
  order!: number;

  @ApiProperty({ type: [KnowledgeConceptResponseDto] })
  concepts!: KnowledgeConceptResponseDto[];
}

export class KnowledgeRelationResponseDto {
  @ApiProperty()
  id!: string;

  @ApiProperty()
  fromConceptId!: string;

  @ApiProperty()
  toConceptId!: string;

  @ApiProperty({ enum: KnowledgeConceptRelationType })
  type!: KnowledgeConceptRelationType;
}

export class StudyCoachKnowledgeMapResponseDto {
  @ApiProperty()
  materialId!: string;

  @ApiProperty()
  materialTitle!: string;

  @ApiProperty()
  mapId!: string;

  @ApiProperty()
  title!: string;

  @ApiProperty()
  summary!: string;

  @ApiProperty()
  version!: number;

  @ApiProperty({ enum: StudyCoachProcessingStatus })
  status!: StudyCoachProcessingStatus;

  @ApiProperty({ type: [KnowledgeTopicResponseDto] })
  topics!: KnowledgeTopicResponseDto[];

  @ApiProperty({ type: [KnowledgeRelationResponseDto] })
  relations!: KnowledgeRelationResponseDto[];

  @ApiProperty({ type: String, format: 'date-time' })
  updatedAt!: Date;
}

export class StudyCoachCapabilityStateDto {
  @ApiProperty()
  enabled!: boolean;
}

export class StudyCoachCapabilitiesResponseDto {
  @ApiProperty({ type: StudyCoachCapabilityStateDto })
  processing!: StudyCoachCapabilityStateDto;

  @ApiProperty({ type: StudyCoachCapabilityStateDto })
  materials!: StudyCoachCapabilityStateDto;

  @ApiProperty({ type: StudyCoachCapabilityStateDto })
  knowledgeMap!: StudyCoachCapabilityStateDto;

  @ApiProperty({ type: StudyCoachCapabilityStateDto })
  flashcards!: StudyCoachCapabilityStateDto;

  @ApiProperty({ type: StudyCoachCapabilityStateDto })
  quiz!: StudyCoachCapabilityStateDto;

  @ApiProperty({ type: StudyCoachCapabilityStateDto })
  mastery!: StudyCoachCapabilityStateDto;

  @ApiProperty({ type: StudyCoachCapabilityStateDto })
  adaptiveLearning!: StudyCoachCapabilityStateDto;

  @ApiProperty({ type: StudyCoachCapabilityStateDto })
  insights!: StudyCoachCapabilityStateDto;
}
