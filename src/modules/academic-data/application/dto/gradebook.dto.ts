import {
  ArrayMaxSize,
  ArrayMinSize,
  IsArray,
  IsBoolean,
  IsIn,
  IsInt,
  IsMongoId,
  IsNumber,
  IsObject,
  IsOptional,
  IsString,
  Max,
  MaxLength,
  Min,
  ValidateNested,
} from 'class-validator';
import { Type } from 'class-transformer';
import { GradeMarks } from '../../domain/grade-calculation';

export class GradebookScopeDto {
  @IsMongoId() classId!: string;
  @IsMongoId() subjectId!: string;
  @IsMongoId() termId!: string;
}
export class ConfigureGradebookDto extends GradebookScopeDto {
  @IsOptional() @IsIn(['INTERNAL', 'LEGACY']) resultMode?: 'INTERNAL' | 'LEGACY';
  @IsIn(['NUMERIC', 'COMMENT']) assessmentMode!: 'NUMERIC' | 'COMMENT';
  @IsOptional() @IsInt() @Min(35) @Max(1000) annualPeriods?: number;
  @IsOptional() @IsBoolean() specialized?: boolean;
  @IsInt() @Min(0) revision!: number;
}
export class SaveGradeRecordDto {
  @IsMongoId() studentId!: string;
  @IsInt() @Min(0) revision!: number;
  @IsObject() marks!: GradeMarks;
  @IsString() @MaxLength(2000) comment!: string;
}

export class BulkGradeRecordDto {
  @IsMongoId() studentId!: string;
  @IsObject() marks!: GradeMarks;
  @IsString() @MaxLength(2000) comment!: string;
}

export class BulkSaveGradeRecordsDto {
  @IsInt() @Min(0) revision!: number;
  @IsArray() @ArrayMinSize(1) @ArrayMaxSize(500)
  @ValidateNested({ each: true }) @Type(() => BulkGradeRecordDto)
  records!: BulkGradeRecordDto[];
}

export class CreateManualGradeItemDto {
  @IsOptional() @IsIn(['REGULAR', 'PRACTICE', 'MOCK_MIDTERM', 'MOCK_FINAL']) assessmentPurpose?: 'REGULAR' | 'PRACTICE' | 'MOCK_MIDTERM' | 'MOCK_FINAL';
  @IsString() @MaxLength(160) title!: string;
  @IsNumber() @Min(0.01) @Max(1000) maxScore!: number;
}

export class SaveManualStudentGradeDto {
  @IsOptional() @IsString() @MaxLength(10000) feedback?: string;
  @IsMongoId() studentId!: string;
  @IsIn(['NOT_GRADED', 'GRADED', 'MISSING', 'EXCUSED']) evaluationStatus!: 'NOT_GRADED' | 'GRADED' | 'MISSING' | 'EXCUSED';
  @IsOptional() @IsNumber() score?: number | null;
  @IsOptional() @IsIn(['PASS', 'FAIL']) assessment?: 'PASS' | 'FAIL' | null;
  @IsBoolean() publish!: boolean;
  @IsString() @MaxLength(500) reason!: string;
}

export class MapGradeSlotDto {
  @IsOptional() @IsString() slotKey?: string | null;
  @IsString() @MaxLength(500) reason!: string;
}

export class InternalResultsQueryDto {
  @IsOptional() @IsMongoId() academicYearId?: string;
  @IsOptional() @IsMongoId() termId?: string;
  @IsOptional() @IsMongoId() classId?: string;
  @IsOptional() @IsMongoId() subjectId?: string;
  @IsOptional() @Type(() => Number) @IsInt() @Min(1) page?: number;
  @IsOptional() @Type(() => Number) @IsInt() @Min(1) @Max(100) pageSize?: number;
}

export class ReviewLegacyPurposeDto {
  @IsIn(['REGULAR', 'PRACTICE', 'MOCK_MIDTERM', 'MOCK_FINAL'])
  assessmentPurpose!: 'REGULAR' | 'PRACTICE' | 'MOCK_MIDTERM' | 'MOCK_FINAL';
  @IsInt() @Min(0) revision!: number;
  @IsString() @MaxLength(500) reason!: string;
}
