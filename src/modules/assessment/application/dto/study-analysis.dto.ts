import { Type } from 'class-transformer';
import {
  ArrayUnique,
  IsArray,
  IsIn,
  IsInt,
  IsMongoId,
  IsString,
  MaxLength,
  Min,
  MinLength,
  ValidateNested,
} from 'class-validator';

export class StudyPracticeAnswerDto {
  @IsMongoId()
  questionId!: string;

  @IsArray()
  @ArrayUnique()
  @IsString({ each: true })
  selectedOptionIds!: string[];
}

export class StudyPracticeAttemptDto {
  @IsMongoId()
  attemptId!: string;
}

export class RetryStudyPracticeDto extends StudyPracticeAttemptDto {
  @IsIn(['WRONG_QUESTIONS', 'SOURCE_REGION'])
  practiceType!: 'WRONG_QUESTIONS' | 'SOURCE_REGION';
}

export class StartStudyPracticeDto extends StudyPracticeAttemptDto {
  @IsIn(['EASY', 'HARD'])
  mode!: 'EASY' | 'HARD';
}

export class SelectBaselineDto {
  @IsMongoId()
  evidenceId!: string;

  @IsString()
  @MinLength(1)
  @MaxLength(2000)
  reason!: string;

  @IsInt()
  @Min(0)
  expectedVersion!: number;
}

export class SubmitStudyPracticeDto extends StudyPracticeAttemptDto {
  @IsArray()
  @ValidateNested({ each: true })
  @Type(() => StudyPracticeAnswerDto)
  answers!: StudyPracticeAnswerDto[];
}
