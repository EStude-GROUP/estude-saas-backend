import { Type } from 'class-transformer';
import { IsInt, IsISO8601, IsMongoId, IsOptional, IsString, Max, MaxLength, Min } from 'class-validator';

export class ListClassChatMessagesDto {
  @IsOptional()
  @IsISO8601()
  before?: string;

  @IsOptional()
  @IsMongoId()
  beforeId?: string;

  @IsOptional()
  @IsISO8601()
  after?: string;

  @IsOptional()
  @IsMongoId()
  afterId?: string;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(100)
  @IsOptional()
  limit?: number;
}

export class CreateClassChatUploadUrlDto {
  @IsString()
  @MaxLength(180)
  fileName!: string;

  @IsString()
  @MaxLength(120)
  contentType!: string;

  @Type(() => Number)
  @IsInt()
  @Min(1)
  @Max(10 * 1024 * 1024)
  size!: number;
}
