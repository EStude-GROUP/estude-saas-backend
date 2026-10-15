import { IsBoolean, IsInt, Max, Min } from 'class-validator';

export class UpdateTeacherExamDefaultsDto {
  @IsInt()
  @Min(1)
  @Max(1440)
  durationMinutes!: number;

  @IsInt()
  @Min(1)
  @Max(20)
  attemptsAllowed!: number;

  @IsInt()
  @Min(1)
  @Max(365)
  availabilityDays!: number;

  @IsBoolean()
  shuffleQuestions!: boolean;

  @IsBoolean()
  shuffleAnswers!: boolean;

  @IsBoolean()
  showScoreImmediately!: boolean;

  @IsBoolean()
  showCorrectAnswers!: boolean;
}
