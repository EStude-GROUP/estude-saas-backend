import { Transform, Type } from 'class-transformer';
import { ApiPropertyOptional } from '@nestjs/swagger';
import { IsDateString, IsEnum, IsInt, IsMongoId, IsOptional, IsString, Max, MaxLength, Min } from 'class-validator';

enum ParentStudentLinkStatusFilter { PENDING = 'PENDING', ACTIVE = 'ACTIVE', REJECTED = 'REJECTED', REVOKED = 'REVOKED' }

export class ListParentStudentLinksQueryDto {
  @ApiPropertyOptional({ default: 1, minimum: 1 })
  @Type(() => Number)
  @IsInt()
  @Min(1)
  page = 1;

  @ApiPropertyOptional({ default: 20, minimum: 1, maximum: 100 })
  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(100)
  limit = 20;

  @ApiPropertyOptional({ description: 'Tìm theo họ tên hoặc tên tài khoản của phụ huynh, học sinh' })
  @IsOptional()
  @Transform(({ value }: { value: unknown }) => (typeof value === 'string' ? value.trim() : value))
  @IsString()
  @MaxLength(100)
  search?: string;

  @IsOptional() @IsEnum(ParentStudentLinkStatusFilter)
  status?: ParentStudentLinkStatusFilter;

  @IsOptional() @IsMongoId()
  classId?: string;

  @IsOptional() @IsDateString({ strict: true })
  createdFrom?: string;

  @IsOptional() @IsDateString({ strict: true })
  createdTo?: string;
}
