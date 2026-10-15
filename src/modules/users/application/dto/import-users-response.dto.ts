import { ApiProperty, ApiPropertyOptional } from '@nestjs/swagger';

export class ImportUserErrorDto {
  @ApiProperty()
  row!: number;

  @ApiPropertyOptional()
  accountName?: string;

  @ApiProperty()
  message!: string;
}

export class ImportUsersResponseDto {
  @ApiProperty()
  totalRows!: number;

  @ApiProperty()
  createdCount!: number;

  @ApiProperty()
  failedCount!: number;

  @ApiProperty({ type: [ImportUserErrorDto] })
  errors!: ImportUserErrorDto[];
}
