import { IsEnum, IsMongoId, IsOptional, IsString, Length, Matches } from 'class-validator';
import { CourseEnrollmentMode, CourseTeacherRole } from '@prisma/client';

export class CreateCourseOfferingDto {
  @IsMongoId()
  termId!: string;

  @IsMongoId()
  primaryClassId!: string;

  @IsMongoId()
  subjectId!: string;

  @IsEnum(CourseEnrollmentMode)
  enrollmentMode!: CourseEnrollmentMode;

  @IsOptional()
  @IsString()
  @Matches(/^[A-Z0-9_-]{1,24}$/)
  sectionKey?: string;

  @IsOptional()
  @IsString()
  @Length(1, 120)
  displayNameOverride?: string;
}

export class UpdateCourseOfferingDto {
  @IsOptional()
  @IsString()
  @Length(1, 120)
  displayNameOverride?: string;
}

export class AssignCourseTeacherDto {
  @IsMongoId()
  teacherId!: string;

  @IsEnum(CourseTeacherRole)
  role!: CourseTeacherRole;
}

export class ReplacePrimaryTeacherDto {
  @IsMongoId()
  teacherId!: string;
}

export class EnrollCourseStudentDto {
  @IsMongoId()
  studentId!: string;
}

export class CourseTransitionDto {
  @IsOptional()
  @IsString()
  @Length(3, 500)
  reason?: string;
}
