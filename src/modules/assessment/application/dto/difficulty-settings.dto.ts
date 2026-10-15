import { Type } from 'class-transformer';
import {
  ArrayMaxSize,
  ArrayMinSize,
  IsArray,
  IsEnum,
  IsInt,
  IsOptional,
  IsString,
  MaxLength,
  Max,
  Min,
  ValidateNested,
} from 'class-validator';
import { Difficulty } from '@prisma/client';

export class DifficultyLevelDto {
  @IsEnum(Difficulty)
  code!: Difficulty;

  @IsString()
  @MaxLength(60)
  @IsOptional()
  label?: string;

  @IsString()
  @MaxLength(600)
  @IsOptional()
  description?: string;
}

export class UpdateDifficultyLevelsDto {
  @IsArray()
  @ArrayMinSize(3)
  @ArrayMaxSize(4)
  @ValidateNested({ each: true })
  @Type(() => DifficultyLevelDto)
  levels!: DifficultyLevelDto[];
}

export class UpdateSystemAiQuestionSettingsDto extends UpdateDifficultyLevelsDto {
  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(100)
  maxQuestionsPerGeneration!: number;
}

export class UpdateTeacherAiQuestionSettingsDto {
  @IsArray()
  @ArrayMinSize(3)
  @ArrayMaxSize(4)
  @ValidateNested({ each: true })
  @Type(() => DifficultyLevelDto)
  @IsOptional()
  levels?: DifficultyLevelDto[];

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(100)
  @IsOptional()
  defaultQuantity?: number;
}
