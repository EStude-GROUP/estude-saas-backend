import { TeacherReviewStatus } from '@prisma/client';
import {
  ArrayMaxSize,
  ArrayMinSize,
  ArrayUnique,
  IsArray,
  IsBoolean,
  IsDateString,
  IsOptional,
  IsIn,
  Length,
  IsEnum,
  IsMongoId,
  IsString,
  MaxLength,
} from 'class-validator';

export class AnalyzeExamListDto {
  @IsMongoId()
  classId!: string;

  @IsArray()
  @ArrayMinSize(1)
  @ArrayMaxSize(30)
  @ArrayUnique()
  @IsMongoId({ each: true })
  examIds!: string[];
}

export class RequestClassAnalysisDto {
  @IsOptional()
  @IsBoolean()
  refresh?: boolean;
}

export class SendSupportAlertDto {
  @IsMongoId()
  studentId!: string;

  @IsIn(['STUDENT', 'PARENTS'])
  audience!: 'STUDENT' | 'PARENTS';

  @IsString()
  @Length(64, 64)
  version!: string;

  @IsString()
  @Length(1, 2000)
  message!: string;
}

export class UpdateExamStudentReviewDto {
  @IsString()
  @MaxLength(2_000)
  comment!: string;

  @IsEnum(TeacherReviewStatus)
  status!: TeacherReviewStatus;
}

export class CreateExamInsightActionDto {
  @IsIn(['ASSIGNMENT', 'NOTIFICATION'])
  kind!: 'ASSIGNMENT' | 'NOTIFICATION';

  @IsArray()
  @ArrayMinSize(1)
  @ArrayMaxSize(100)
  @ArrayUnique()
  @IsMongoId({ each: true })
  studentIds!: string[];

  @IsString()
  @Length(1, 160)
  title!: string;

  @IsString()
  @Length(1, 2_000)
  message!: string;

  @IsString()
  @Length(1, 160)
  groupLabel!: string;

  @IsOptional()
  @IsDateString()
  dueAt?: string;
}
