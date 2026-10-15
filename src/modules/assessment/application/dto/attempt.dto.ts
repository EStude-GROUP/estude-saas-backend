import {
  ArrayUnique,
  IsArray,
  IsBoolean,
  IsDateString,
  IsInt,
  IsMongoId,
  IsOptional,
  IsString,
  Max,
  MaxLength,
  MinLength,
  Min,
  IsNumber,
  ValidateNested,
} from 'class-validator';
import { Type } from 'class-transformer';

export class SaveAnswerDto {
  @IsMongoId()
  questionId!: string;

  @IsArray()
  @ArrayUnique()
  @IsString({ each: true })
  selectedOptionIds!: string[];

  @IsString()
  @MaxLength(20_000)
  @IsOptional()
  essayText?: string;

  @IsBoolean()
  flagged!: boolean;

  @Type(() => Number)
  @IsInt()
  @Min(0)
  @Max(86_400_000)
  @IsOptional()
  responseTimeMs?: number;

  @IsDateString()
  @IsOptional()
  firstViewedAt?: string;

  @IsDateString()
  @IsOptional()
  answeredAt?: string;

  @Type(() => Number)
  @IsInt()
  @Min(0)
  @Max(10_000)
  @IsOptional()
  changeCount?: number;

  @IsString()
  @MaxLength(128)
  @IsOptional()
  clientEventId?: string;

  @Type(() => Number)
  @IsInt()
  @Min(0)
  @IsOptional()
  clientSequence?: number;
}

export class SubmitAttemptDto {
  @IsArray()
  @ValidateNested({ each: true })
  @Type(() => SaveAnswerDto)
  answers!: SaveAnswerDto[];
}

export class StartAttemptDto {
  @IsString()
  @MaxLength(64)
  @IsOptional()
  accessCode?: string;
}

export class GradeEssayDto {
  @Type(() => Number)
  @IsNumber()
  @Min(0)
  score!: number;

  @IsString()
  @MaxLength(4000)
  @IsOptional()
  feedback?: string;

  @IsString()
  @MinLength(1)
  @MaxLength(1000)
  reason!: string;
}

export class FinalizeManualAttemptDto {
  @IsString()
  @MinLength(1)
  @MaxLength(1000)
  reason!: string;
}
