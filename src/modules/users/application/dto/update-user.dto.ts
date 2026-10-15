import { Transform } from 'class-transformer';
import { ApiPropertyOptional } from '@nestjs/swagger';
import {
  IsDateString,
  IsEmail,
  IsIn,
  IsOptional,
  IsString,
  IsUrl,
  Matches,
  MaxLength,
  MinLength,
} from 'class-validator';
import {
  ACCOUNT_NAME_MESSAGE,
  ACCOUNT_NAME_REGEX,
} from '../../../../common/constants/security.constants';

export class UpdateUserDto {
  @ApiPropertyOptional()
  @IsOptional()
  @Transform(({ value }: { value: unknown }) => (typeof value === 'string' ? value.trim() : value))
  @IsString()
  @MinLength(2)
  @MaxLength(150)
  fullName?: string;

  @ApiPropertyOptional()
  @IsOptional()
  @Transform(({ value }: { value: unknown }) =>
    typeof value === 'string' ? value.trim().toLowerCase() : value,
  )
  @IsString()
  @Matches(ACCOUNT_NAME_REGEX, { message: ACCOUNT_NAME_MESSAGE })
  accountName?: string;

  @ApiPropertyOptional({ nullable: true })
  @IsOptional()
  @IsUrl({ require_protocol: true })
  @MaxLength(2048)
  avatarUrl?: string;

  @ApiPropertyOptional({ nullable: true })
  @IsOptional()
  @Transform(({ value }: { value: unknown }) => nullableTrimmedText(value))
  @IsString()
  @MaxLength(20)
  @Matches(/^\+?[0-9 .()-]{8,20}$/, { message: 'Số điện thoại không hợp lệ' })
  phoneNumber?: string | null;

  @ApiPropertyOptional({ nullable: true })
  @IsOptional()
  @Transform(({ value }: { value: unknown }) => {
    const normalized = nullableTrimmedText(value);
    return typeof normalized === 'string' ? normalized.toLowerCase() : normalized;
  })
  @IsEmail({}, { message: 'Email không hợp lệ' })
  @MaxLength(254)
  email?: string | null;

  @ApiPropertyOptional({ enum: ['M', 'F'], nullable: true })
  @IsOptional()
  @IsIn(['M', 'F'], { message: 'Giới tính phải là M hoặc F' })
  gender?: string | null;

  @ApiPropertyOptional({ nullable: true })
  @IsOptional()
  @IsDateString({}, { message: 'Ngày sinh không hợp lệ' })
  birthday?: string | null;
}

function nullableTrimmedText(value: unknown): unknown {
  if (typeof value !== 'string') return value;
  const trimmed = value.trim();
  return trimmed || null;
}
