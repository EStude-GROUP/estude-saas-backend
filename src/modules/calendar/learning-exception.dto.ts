import { IsDateString, IsIn, IsInt, IsOptional, IsString, Max, MaxLength, Min, MinLength } from 'class-validator';

export class AssignmentExceptionDto {
  @IsInt() @Min(0) revision!: number;
  @IsString() @MinLength(3) @MaxLength(1000) reason!: string;
  @IsDateString() dueAt!: string;
  @IsDateString() cutoffAt!: string;
}
export class ExamExceptionDto {
  @IsInt() @Min(0) revision!: number;
  @IsString() @MinLength(3) @MaxLength(1000) reason!: string;
  @IsDateString() startsAt!: string;
  @IsDateString() endsAt!: string;
  @IsInt() @Min(1) @Max(1440) durationMinutes!: number;
  @IsInt() @Min(1) @Max(1000) attemptsAllowed!: number;
  @IsOptional() @IsIn(['EXTENSION', 'MAKEUP', 'LATE_ENROLLMENT']) kind?: 'EXTENSION' | 'MAKEUP' | 'LATE_ENROLLMENT';
}
