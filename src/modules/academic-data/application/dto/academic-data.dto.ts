import { Type } from 'class-transformer';
import { ContentWindowDto } from './content.dto';
import {
  ArrayMaxSize,
  ArrayMinSize,
  IsArray,
  IsBoolean,
  IsDateString,
  IsEnum,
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

export enum AcademicYearStatusDto {
  UPCOMING = 'UPCOMING',
  ACTIVE = 'ACTIVE',
  COMPLETED = 'COMPLETED',
}

export enum TermStatusDto {
  UPCOMING = 'UPCOMING',
  ACTIVE = 'ACTIVE',
  COMPLETED = 'COMPLETED',
  LOCKED = 'LOCKED',
}

export class AcademicTermDatesDto {
  @IsDateString() startsAt!: string;
  @IsDateString() endsAt!: string;
}

export class CreateAcademicYearDto {
  @IsArray() @ArrayMinSize(2) @ArrayMaxSize(2)
  @ValidateNested({ each: true }) @Type(() => AcademicTermDatesDto)
  terms!: AcademicTermDatesDto[];
  @IsString()
  @MinLength(4)
  name!: string;

  @IsDateString()
  startsAt!: string;

  @IsDateString()
  endsAt!: string;

  @IsBoolean()
  @IsOptional()
  isActive?: boolean;

  @IsEnum(AcademicYearStatusDto)
  @IsOptional()
  status?: AcademicYearStatusDto;
}

export class UpdateAcademicYearDto {
  @IsString()
  @MinLength(4)
  @IsOptional()
  name?: string;

  @IsDateString()
  @IsOptional()
  startsAt?: string;

  @IsDateString()
  @IsOptional()
  endsAt?: string;

  @IsBoolean()
  @IsOptional()
  isActive?: boolean;

  @IsEnum(AcademicYearStatusDto)
  @IsOptional()
  status?: AcademicYearStatusDto;
}

export class CreateTermDto {
  @IsMongoId()
  academicYearId!: string;

  @IsString()
  @MinLength(2)
  name!: string;

  @IsDateString()
  startsAt!: string;

  @IsDateString()
  endsAt!: string;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @IsOptional()
  displayOrder?: number;

  @IsBoolean()
  @IsOptional()
  isActive?: boolean;

  @IsEnum(TermStatusDto)
  @IsOptional()
  status?: TermStatusDto;
}

export class UpdateTermDto {
  @IsMongoId()
  @IsOptional()
  academicYearId?: string;

  @IsString()
  @MinLength(2)
  @IsOptional()
  name?: string;

  @IsDateString()
  @IsOptional()
  startsAt?: string;

  @IsDateString()
  @IsOptional()
  endsAt?: string;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @IsOptional()
  displayOrder?: number;

  @IsBoolean()
  @IsOptional()
  isActive?: boolean;

  @IsEnum(TermStatusDto)
  @IsOptional()
  status?: TermStatusDto;
}

export class CreateSubjectDto {
  @IsString()
  @MinLength(2)
  code!: string;

  @IsString()
  @MinLength(2)
  name!: string;

  @IsString()
  @MinLength(2)
  @IsOptional()
  vietnameseName?: string;

  @IsString()
  @IsOptional()
  description?: string;
}

export class UpdateSubjectDto {
  @IsString()
  @MinLength(2)
  @IsOptional()
  code?: string;

  @IsString()
  @MinLength(2)
  @IsOptional()
  name?: string;

  @IsString()
  @MinLength(2)
  @IsOptional()
  vietnameseName?: string;

  @IsString()
  @IsOptional()
  description?: string;

  @IsBoolean()
  @IsOptional()
  isActive?: boolean;
}

export class CreateGradeComponentDto {
  @IsMongoId()
  subjectId!: string;

  @IsString()
  @MinLength(1)
  code!: string;

  @IsString()
  @MinLength(2)
  name!: string;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(20)
  requiredColumns!: number;

  @Type(() => Number)
  @IsNumber()
  @Min(0.01)
  @Max(100)
  weight!: number;

  @IsBoolean()
  @IsOptional()
  teacherCanConfigureCalculation?: boolean;

  @Type(() => Number)
  @IsInt()
  @Min(0)
  @IsOptional()
  sortOrder?: number;
}

export class UpdateGradeComponentDto {
  @IsString()
  @MinLength(1)
  @IsOptional()
  code?: string;

  @IsString()
  @MinLength(2)
  @IsOptional()
  name?: string;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(20)
  @IsOptional()
  requiredColumns?: number;

  @Type(() => Number)
  @IsNumber()
  @Min(0.01)
  @Max(100)
  @IsOptional()
  weight?: number;

  @IsBoolean()
  @IsOptional()
  teacherCanConfigureCalculation?: boolean;

  @Type(() => Number)
  @IsInt()
  @Min(0)
  @IsOptional()
  sortOrder?: number;

  @IsBoolean()
  @IsOptional()
  isActive?: boolean;
}

export class ValidateGradeConfigurationDto {
  @IsMongoId()
  subjectId!: string;
}

export class CreateClassDto {
  @IsMongoId()
  academicYearId!: string;

  @IsString()
  @MinLength(2)
  code!: string;

  @IsString()
  @MinLength(2)
  name!: string;

  @IsBoolean()
  @IsOptional()
  isActive?: boolean;
}

export class AssignClassMemberDto {
  @IsMongoId()
  userId!: string;
}

export class CreateSubjectTeacherAssignmentDto {
  @IsMongoId()
  classId!: string;

  @IsMongoId()
  subjectId!: string;

  @IsMongoId()
  teacherId!: string;
}

export class UpdateSubjectTeacherAssignmentDto {
  @IsMongoId()
  @IsOptional()
  classId?: string;

  @IsMongoId()
  @IsOptional()
  subjectId?: string;

  @IsMongoId()
  @IsOptional()
  teacherId?: string;

  @IsBoolean()
  @IsOptional()
  isActive?: boolean;
}

export class UpdateClassDto {
  @IsMongoId()
  @IsOptional()
  academicYearId?: string;

  @IsString()
  @MinLength(2)
  @IsOptional()
  code?: string;

  @IsString()
  @MinLength(2)
  @IsOptional()
  name?: string;

  @IsBoolean()
  @IsOptional()
  isActive?: boolean;
}

export class CreateTopicDto {
  @IsMongoId()
  subjectId!: string;

  @IsString()
  @MinLength(2)
  name!: string;

  @IsString()
  @IsOptional()
  description?: string;
}

export class CreateClassTopicDto extends ContentWindowDto {
  @IsMongoId()
  subjectId!: string;

  @IsString()
  @MinLength(2)
  @MaxLength(120)
  name!: string;

  @IsString()
  @MaxLength(1000)
  @IsOptional()
  description?: string;

  @Type(() => Number)
  @IsInt()
  @Min(0)
  @IsOptional()
  sortOrder?: number;
}

export class UpdateClassTopicDto extends ContentWindowDto {
  @IsString()
  @MinLength(2)
  @MaxLength(120)
  @IsOptional()
  name?: string;

  @IsString()
  @MaxLength(1000)
  @IsOptional()
  description?: string;

  @Type(() => Number)
  @IsInt()
  @Min(0)
  @IsOptional()
  sortOrder?: number;
}

export class CreateMaterialUploadDto {
  @IsString()
  @MinLength(1)
  @MaxLength(255)
  fileName!: string;

  @IsString()
  @MinLength(3)
  @MaxLength(150)
  contentType!: string;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(50 * 1024 * 1024)
  fileSize!: number;
}

export class AssignMaterialTargetDto {
  @IsMongoId()
  @IsOptional()
  lessonId?: string;
  @IsMongoId()
  classId!: string;

  @IsMongoId()
  subjectId!: string;

  @IsMongoId()
  @IsOptional()
  topicId?: string;

  @IsString()
  @MinLength(2)
  @MaxLength(120)
  @IsOptional()
  topicName?: string;
}

export class BulkAssignMaterialsDto {
  @IsArray()
  @ArrayMinSize(1)
  @ArrayMaxSize(100)
  @IsMongoId({ each: true })
  materialIds!: string[];

  @IsArray()
  @ArrayMinSize(1)
  @ArrayMaxSize(50)
  @ValidateNested({ each: true })
  @Type(() => AssignMaterialTargetDto)
  targets!: AssignMaterialTargetDto[];
}
