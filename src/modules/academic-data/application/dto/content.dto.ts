import { Type } from 'class-transformer';
import {
  ArrayMaxSize,
  ArrayMinSize,
  ArrayUnique,
  IsBoolean,
  IsArray,
  IsDateString,
  IsEnum,
  IsInt,
  IsMongoId,
  IsOptional,
  IsString,
  IsUrl,
  MaxLength,
  Min,
  MinLength,
} from 'class-validator';
import { ContentStatus, LessonResourceType } from '@prisma/client';

export class ContentWindowDto {
  @IsOptional() @IsDateString() availableFrom?: string | null;
  @IsOptional() @IsDateString() availableUntil?: string | null;
}

export class ContentLifecycleDto extends ContentWindowDto {
  @IsEnum(ContentStatus) status!: ContentStatus;
}

export class CreateLessonDto extends ContentWindowDto {
  @IsString() @MinLength(2) @MaxLength(120) title!: string;
  @IsOptional() @IsString() @MaxLength(1000) description?: string;
  @IsOptional() @IsString() @MaxLength(100000) content?: string;
  @IsOptional() @Type(() => Number) @IsInt() @Min(0) sortOrder?: number;
  @IsOptional() @IsBoolean() requiredForCompletion?: boolean;
}

export class UpdateLessonDto extends ContentWindowDto {
  @IsOptional() @IsString() @MinLength(2) @MaxLength(120) title?: string;
  @IsOptional() @IsString() @MaxLength(1000) description?: string;
  @IsOptional() @IsString() @MaxLength(100000) content?: string;
  @IsOptional() @Type(() => Number) @IsInt() @Min(0) sortOrder?: number;
  @IsOptional() @IsBoolean() requiredForCompletion?: boolean;
}

export class ReorderContentDto {
  @IsArray()
  @ArrayMinSize(1)
  @ArrayMaxSize(1000)
  @ArrayUnique()
  @IsMongoId({ each: true })
  ids!: string[];
}

export class CreateLessonResourceDto extends ContentWindowDto {
    @IsString() @MinLength(1) @MaxLength(255) title!: string;
    @IsOptional() @IsString() @MaxLength(1000) description?: string;
  @IsEnum(LessonResourceType) type!: LessonResourceType;
  @IsOptional() @IsMongoId() materialId?: string;
  @IsOptional()
    @IsUrl({ protocols: ['https'], require_protocol: true })
  @MaxLength(2048)
  linkUrl?: string;
  @IsOptional() @Type(() => Number) @IsInt() @Min(0) sortOrder?: number;
  @IsOptional() @IsBoolean() requiredForCompletion?: boolean;
}

export class UpdateLessonResourceDto extends ContentWindowDto {
    @IsOptional() @IsString() @MinLength(1) @MaxLength(255) title?: string;
    @IsOptional() @IsString() @MaxLength(1000) description?: string;
  @IsOptional() @Type(() => Number) @IsInt() @Min(0) sortOrder?: number;
  @IsOptional() @IsBoolean() requiredForCompletion?: boolean;
}
