import { ApiProperty, ApiPropertyOptional } from '@nestjs/swagger';
import { IsOptional, IsString, MaxLength, MinLength } from 'class-validator';

export class UpdateDefaultPasswordSettingsDto {
  @ApiPropertyOptional()
  @IsOptional()
  @IsString()
  @MinLength(1, { message: 'Mật khẩu mặc định cho giáo viên không được để trống' })
  @MaxLength(128)
  teacherDefaultPassword?: string;

  @ApiPropertyOptional()
  @IsOptional()
  @IsString()
  @MinLength(1, { message: 'Mật khẩu mặc định cho học sinh không được để trống' })
  @MaxLength(128)
  studentDefaultPassword?: string;

  @ApiPropertyOptional()
  @IsOptional()
  @IsString()
  @MinLength(1, { message: 'Mật khẩu mặc định cho phụ huynh không được để trống' })
  @MaxLength(128)
  parentDefaultPassword?: string;
}

export class DefaultPasswordSettingsResponseDto {
  @ApiProperty()
  teacherConfigured!: boolean;

  @ApiProperty()
  studentConfigured!: boolean;

  @ApiProperty()
  parentConfigured!: boolean;

  @ApiProperty({ type: String, format: 'date-time', nullable: true })
  updatedAt!: Date | null;
}
